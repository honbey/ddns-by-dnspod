// Package notify resolves the channels and templates a task or certificate
// sends through.
package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"ddns-by-dnspod/internal/model"
	"ddns-by-dnspod/internal/notifier"
)

// ValidationError is a rejection the caller's own payload caused: a missing
// id, a binding that names a channel that is not there. Its message may be
// answered verbatim. It is the whitelist: any other error a resolve returns
// is internal and callers must answer generically, so new failure sources
// default to silence rather than to leaking err.Error().
type ValidationError struct {
	msg string
}

func (e *ValidationError) Error() string { return e.msg }

func invalidf(format string, args ...any) error {
	return &ValidationError{msg: fmt.Sprintf(format, args...)}
}

// MaxBindings caps how many channels one owner may address. Several are normal
// (a phone and a chat room); twenty is already more than anyone reads.
const MaxBindings = 20

// MaxTextLength is the limit for the title and tags a notification carries.
const MaxTextLength = 128

// BindingInput is one channel + template selection from an API payload.
type BindingInput struct {
	ChannelID  uint              `json:"channel_id"`
	TemplateID uint              `json:"template_id"`
	Title      string            `json:"title"`
	Tags       string            `json:"tags"`
	Headers    map[string]string `json:"headers"`
}

// Loaded is one notification with the rows it points at, ready to send.
type Loaded struct {
	Ref      model.NotificationRef
	Channel  model.NotifyChannel
	Template model.NotifyTemplate
}

// Resolve validates the selections and turns them into the stored JSON list.
// It does not write anything; the caller saves the list inside the same
// transaction as the task or certificate.
func Resolve(db *gorm.DB, ownerType string, inputs []BindingInput) (model.NotificationList, error) {
	event, ok := model.NotifyEventForOwner(ownerType)
	if !ok {
		return nil, fmt.Errorf("unknown notification owner type %q", ownerType)
	}
	return resolve(db, event, true, inputs)
}

// ResolveDefaults validates the deployment defaults: the channels every owner
// without a list of its own announces through.
//
// A default has no single event, so its template may name either one and may
// also be left out entirely (0), which sends the built-in message. The event
// is judged when the message is sent, not when the default is saved.
func ResolveDefaults(db *gorm.DB, inputs []BindingInput) (model.NotificationList, error) {
	return resolve(db, "", false, inputs)
}

// resolve is the shared validation of both lists. requireEvent makes the
// template mandatory and bound to event; without it a template is optional
// and may be for any event.
func resolve(db *gorm.DB, event string, requireEvent bool, inputs []BindingInput) (model.NotificationList, error) {
	if len(inputs) > MaxBindings {
		return nil, invalidf("at most %d notification channels are allowed", MaxBindings)
	}
	if len(inputs) == 0 {
		return model.NotificationList{}, nil
	}

	channelIDs := make([]uint, 0, len(inputs))
	templateIDs := make([]uint, 0, len(inputs))
	seenChannels := make(map[uint]bool, len(inputs))
	for _, input := range inputs {
		if input.ChannelID == 0 {
			return nil, &ValidationError{"channel_id is required"}
		}
		if requireEvent && input.TemplateID == 0 {
			return nil, &ValidationError{"template_id is required"}
		}
		if seenChannels[input.ChannelID] {
			return nil, &ValidationError{"each channel may be bound once"}
		}
		seenChannels[input.ChannelID] = true
		if len(input.Title) > MaxTextLength || len(input.Tags) > MaxTextLength {
			return nil, invalidf("title and tags may be at most %d characters", MaxTextLength)
		}
		if err := notifier.ValidateHeaders(input.Headers); err != nil {
			return nil, &ValidationError{msg: err.Error()}
		}
		channelIDs = append(channelIDs, input.ChannelID)
		if input.TemplateID != 0 {
			templateIDs = append(templateIDs, input.TemplateID)
		}
	}

	var channels []model.NotifyChannel
	if err := db.Where("id IN ?", channelIDs).Find(&channels).Error; err != nil {
		return nil, fmt.Errorf("read notification channels: %w", err)
	}
	var templates []model.NotifyTemplate
	if len(templateIDs) > 0 {
		if err := db.Where("id IN ?", templateIDs).Find(&templates).Error; err != nil {
			return nil, fmt.Errorf("read notification templates: %w", err)
		}
	}

	byChannel := make(map[uint]model.NotifyChannel, len(channels))
	for _, channel := range channels {
		byChannel[channel.ID] = channel
	}
	byTemplate := make(map[uint]model.NotifyTemplate, len(templates))
	for _, template := range templates {
		byTemplate[template.ID] = template
	}

	refs := make(model.NotificationList, 0, len(inputs))
	for _, input := range inputs {
		if _, exists := byChannel[input.ChannelID]; !exists {
			return nil, invalidf("notification channel %d does not exist", input.ChannelID)
		}
		if input.TemplateID != 0 {
			template, exists := byTemplate[input.TemplateID]
			if !exists {
				return nil, invalidf("notification template %d does not exist", input.TemplateID)
			}
			if requireEvent && template.Event != event {
				return nil, invalidf("template %q is for %s events, not %s", template.Name, template.Event, event)
			}
		}
		refs = append(refs, model.NotificationRef{
			ChannelID:  input.ChannelID,
			TemplateID: input.TemplateID,
			Title:      strings.TrimSpace(input.Title),
			Tags:       strings.TrimSpace(input.Tags),
			Headers:    model.HeaderMap(input.Headers),
		})
	}
	return refs, nil
}

// Load resolves the notification lists of several owners at once, which is
// what keeps a list endpoint from issuing a query per row. References whose
// channel or template has disappeared are skipped and logged: one dangling
// reference must not take down the page that shows it.
//
// TemplateID 0 is not dangling: it is a reference that names no template and
// sends the built-in message, which is how a default binding may be written.
func Load(db *gorm.DB, lists map[uint]model.NotificationList) (map[uint][]Loaded, error) {
	out := make(map[uint][]Loaded, len(lists))
	channelIDs := make([]uint, 0, len(lists))
	templateIDs := make([]uint, 0, len(lists))
	seenChannels := make(map[uint]bool, len(lists))
	seenTemplates := make(map[uint]bool, len(lists))
	for _, refs := range lists {
		for _, ref := range refs {
			if !seenChannels[ref.ChannelID] {
				seenChannels[ref.ChannelID] = true
				channelIDs = append(channelIDs, ref.ChannelID)
			}
			if ref.TemplateID != 0 && !seenTemplates[ref.TemplateID] {
				seenTemplates[ref.TemplateID] = true
				templateIDs = append(templateIDs, ref.TemplateID)
			}
		}
	}
	if len(channelIDs) == 0 {
		return out, nil
	}

	var channels []model.NotifyChannel
	if err := db.Where("id IN ?", channelIDs).Find(&channels).Error; err != nil {
		return nil, fmt.Errorf("read notification channels: %w", err)
	}
	var templates []model.NotifyTemplate
	if len(templateIDs) > 0 {
		if err := db.Where("id IN ?", templateIDs).Find(&templates).Error; err != nil {
			return nil, fmt.Errorf("read notification templates: %w", err)
		}
	}
	byChannel := make(map[uint]model.NotifyChannel, len(channels))
	for _, channel := range channels {
		byChannel[channel.ID] = channel
	}
	byTemplate := make(map[uint]model.NotifyTemplate, len(templates))
	for _, template := range templates {
		byTemplate[template.ID] = template
	}

	for ownerID, refs := range lists {
		for _, ref := range refs {
			channel, hasChannel := byChannel[ref.ChannelID]
			if !hasChannel {
				slog.Warn("notification reference points at a missing channel",
					"owner", ownerID,
					"channel", ref.ChannelID,
				)
				continue
			}
			loaded := Loaded{Ref: ref, Channel: channel}
			if ref.TemplateID != 0 {
				template, hasTemplate := byTemplate[ref.TemplateID]
				if !hasTemplate {
					slog.Warn("notification reference points at a missing template",
						"owner", ownerID,
						"channel", ref.ChannelID,
						"template", ref.TemplateID,
					)
					continue
				}
				loaded.Template = template
			}
			out[ownerID] = append(out[ownerID], loaded)
		}
	}
	return out, nil
}

// Usage counts how many tasks, certificates and default bindings still
// reference each of the given channel or template ids. Deleting a row that is
// still addressed would silently stop notifications that were explicitly
// configured.
//
// Unreadable rows are skipped as in Load.
func Usage(db *gorm.DB, channelIDs, templateIDs []uint) (map[uint]int, map[uint]int, error) {
	usedChannels := make(map[uint]int)
	usedTemplates := make(map[uint]int)
	if len(channelIDs) == 0 && len(templateIDs) == 0 {
		return usedChannels, usedTemplates, nil
	}

	count := func(refs []model.NotificationRef) {
		for _, ref := range refs {
			for _, id := range channelIDs {
				if ref.ChannelID == id {
					usedChannels[id]++
				}
			}
			for _, id := range templateIDs {
				if ref.TemplateID == id {
					usedTemplates[id]++
				}
			}
		}
	}

	for _, table := range []string{"ddns_tasks", "certificates"} {
		var rows []struct {
			ID            uint
			Notifications string
		}
		if err := db.Table(table).Select("id, notifications").Find(&rows).Error; err != nil {
			return nil, nil, fmt.Errorf("read the notifications of %s: %w", table, err)
		}
		for _, row := range rows {
			if strings.TrimSpace(row.Notifications) == "" {
				continue
			}
			var refs []model.NotificationRef
			if err := json.Unmarshal([]byte(row.Notifications), &refs); err != nil {
				slog.Warn("a stored notification list cannot be read, skipping it",
					"table", table, "row", row.ID, "error", err)
				continue
			}
			count(refs)
		}
	}

	// The default bindings are a third owner. Deleting a channel or template
	// they name would stop every notification that falls back to them, with
	// no row left to explain why.
	var setting model.Setting
	switch err := db.Where("key = ?", DefaultsSettingKey).Take(&setting).Error; {
	case errors.Is(err, gorm.ErrRecordNotFound):
		// No defaults configured.
	case err != nil:
		return nil, nil, fmt.Errorf("read the default notification bindings: %w", err)
	case strings.TrimSpace(setting.Value) != "":
		var refs []model.NotificationRef
		if err := json.Unmarshal([]byte(setting.Value), &refs); err != nil {
			slog.Warn("the stored default notification list cannot be read, skipping it", "error", err)
		} else {
			count(refs)
		}
	}
	return usedChannels, usedTemplates, nil
}

// Send delivers one notification and reports what happened, so the caller can
// put it in the delivery log. reason is the text for that log: a SKIPPED row
// needs one just as much as a failed row, or the delivery page cannot answer
// why a configured notification never went out.
//
// Disabled channels and a template for another event are skipped with a
// warning: both are states the configuration allows, but silently dropping an
// explicitly configured notification hides the reason. A reference with no
// template (ID 0) sends the built-in message.
func (b Loaded) Send(sender *notifier.Sender, msg notifier.Message) (status, reason string, err error) {
	if !b.Channel.Enabled {
		reason = "the channel is disabled"
		slog.Warn("skipping a notification bound to a disabled channel",
			"channel", b.Channel.ID, "template", b.Template.ID, "event", msg.Event)
		return model.NotifyLogSkipped, reason, nil
	}
	if b.Template.ID != 0 && b.Template.Event != msg.Event {
		reason = fmt.Sprintf("the template is for the %q event, not %q", b.Template.Event, msg.Event)
		slog.Warn("skipping a notification whose template is for another event",
			"channel", b.Channel.ID, "template", b.Template.ID,
			"template_event", b.Template.Event, "event", msg.Event, "reason", reason)
		return model.NotifyLogSkipped, reason, nil
	}

	if b.Ref.Title != "" {
		msg.Title = b.Ref.Title
	}
	msg.Tags = b.Ref.Tags

	extra := notifier.Extras{
		Title:   b.Ref.Title,
		Tags:    b.Ref.Tags,
		Headers: b.Ref.Headers,
	}
	if b.Template.ID != 0 && strings.TrimSpace(b.Template.Body) != "" {
		body, err := notifier.Render(b.Template.Body, msg)
		if err != nil {
			return model.NotifyLogFailed, err.Error(), err
		}
		extra.Body = body
	}
	if err := sender.Dispatch(b.Channel.Type, b.Channel.Config, msg, extra); err != nil {
		return model.NotifyLogFailed, err.Error(), err
	}
	return model.NotifyLogSent, "", nil
}

// DefaultsSettingKey is the settings row holding the default bindings: the
// channels every owner that configured none of its own announces through.
const DefaultsSettingKey = "notify.defaults"

// LoadDefaults reads the deployment default bindings, resolved against the
// rows they point at. A missing setting is an empty list, not an error.
func LoadDefaults(db *gorm.DB) ([]Loaded, error) {
	var row model.Setting
	err := db.Where("key = ?", DefaultsSettingKey).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the default notification bindings: %w", err)
	}

	var refs model.NotificationList
	if strings.TrimSpace(row.Value) != "" {
		if err := json.Unmarshal([]byte(row.Value), &refs); err != nil {
			slog.Warn("the stored default notification list cannot be read, treating it as empty", "error", err)
			return nil, nil
		}
	}
	if len(refs) == 0 {
		return nil, nil
	}

	loaded, err := Load(db, map[uint]model.NotificationList{0: refs})
	if err != nil {
		return nil, err
	}
	return loaded[0], nil
}

// SaveDefaults replaces the deployment default bindings.
func SaveDefaults(db *gorm.DB, list model.NotificationList) error {
	encoded, err := json.Marshal(list)
	if err != nil {
		return fmt.Errorf("encode the default notification bindings: %w", err)
	}
	row := model.Setting{Key: DefaultsSettingKey, Value: string(encoded)}
	if err := db.Save(&row).Error; err != nil {
		return fmt.Errorf("save the default notification bindings: %w", err)
	}
	return nil
}

// LogDelivery appends one delivery attempt to the notification log.
//
// A failure to write the log is not reported to the caller: the message has
// already been sent, and losing its record is worth less than failing a run
// over it. Errors are truncated to the column size.
func LogDelivery(db *gorm.DB, entry model.NotificationLog) {
	if len(entry.Error) > 512 {
		entry.Error = entry.Error[:512]
	}
	if err := db.Create(&entry).Error; err != nil {
		slog.Error("could not write the notification log", "error", err)
	}
}

// maxConcurrentSends bounds the fan-out of one delivery.
//
// A bulk run can announce to many channels at once, and several tasks at the
// same time; an unbounded burst is how a provider decides to rate-limit the
// run and turn "delivered" into "failed". Four is enough to hide one slow
// channel behind the others without looking like a flood to anything.
const maxConcurrentSends = 4

// Deliver sends one message through every binding, at most maxConcurrentSends
// at a time, and records each attempt.
//
// Both the DDNS executor and the certificate manager send through here: the
// resolution differs (they load their own owner lists) but the sending, the
// error logging and the log row are the same, and duplicating them is how the
// two paths would slowly disagree.
//
// deadline, when non-zero, caps how long new sends may be started. A bounded
// fan-out of four with a 15s per-send timeout would otherwise stretch twenty
// bindings to 75s, far past a run's budget. A send already in flight is
// allowed to finish: what is skipped is the ones not yet started, each with a
// SKIPPED row saying why. A caller without a deadline passes time.Time{}.
func Deliver(db *gorm.DB, sender *notifier.Sender, ownerType string, ownerID uint, bindings []Loaded, msg notifier.Message, deadline time.Time) {
	if len(bindings) == 0 {
		return
	}
	var wg sync.WaitGroup
	limit := make(chan struct{}, maxConcurrentSends)
	for _, binding := range bindings {
		limit <- struct{}{}
		// Checked after acquiring a slot: waiting for one can itself spend
		// the last of the budget.
		if !deadline.IsZero() && time.Now().After(deadline) {
			<-limit
			owner := ownerID
			LogDelivery(db, model.NotificationLog{
				OwnerType:   ownerType,
				OwnerID:     &owner,
				Event:       msg.Event,
				ChannelID:   binding.Channel.ID,
				ChannelName: binding.Channel.Name,
				ChannelType: binding.Channel.Type,
				TemplateID:  binding.Template.ID,
				Status:      model.NotifyLogSkipped,
				Error:       "the notification budget for this run ran out",
			})
			continue
		}
		wg.Add(1)
		go func(binding Loaded) {
			defer wg.Done()
			defer func() { <-limit }()
			status, reason, sendErr := binding.Send(sender, msg)
			if sendErr != nil {
				slog.Error("could not send the notification",
					"owner_type", ownerType,
					"owner", ownerID,
					"channel", binding.Channel.Name,
					"type", binding.Channel.Type,
					"error", sendErr,
				)
			}
			// A copy per send: sharing the address of the parameter would
			// make every row point at the same mutable value.
			owner := ownerID
			LogDelivery(db, model.NotificationLog{
				OwnerType:   ownerType,
				OwnerID:     &owner,
				Event:       msg.Event,
				ChannelID:   binding.Channel.ID,
				ChannelName: binding.Channel.Name,
				ChannelType: binding.Channel.Type,
				TemplateID:  binding.Template.ID,
				Status:      status,
				Error:       reason,
			})
		}(binding)
	}
	wg.Wait()
}
