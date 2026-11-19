// Package notify resolves the channels and templates a task or certificate
// sends through.
package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"gorm.io/gorm"

	"ddns-by-dnspod/internal/model"
	"ddns-by-dnspod/internal/notifier"
)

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
	if len(inputs) > MaxBindings {
		return nil, fmt.Errorf("at most %d notification channels are allowed", MaxBindings)
	}
	if len(inputs) == 0 {
		return model.NotificationList{}, nil
	}

	channelIDs := make([]uint, 0, len(inputs))
	templateIDs := make([]uint, 0, len(inputs))
	seenChannels := make(map[uint]bool, len(inputs))
	for _, input := range inputs {
		if input.ChannelID == 0 || input.TemplateID == 0 {
			return nil, errors.New("channel_id and template_id are required")
		}
		if seenChannels[input.ChannelID] {
			return nil, errors.New("each channel may be bound once")
		}
		seenChannels[input.ChannelID] = true
		if len(input.Title) > MaxTextLength || len(input.Tags) > MaxTextLength {
			return nil, fmt.Errorf("title and tags may be at most %d characters", MaxTextLength)
		}
		if err := notifier.ValidateHeaders(input.Headers); err != nil {
			return nil, err
		}
		channelIDs = append(channelIDs, input.ChannelID)
		templateIDs = append(templateIDs, input.TemplateID)
	}

	var channels []model.NotifyChannel
	if err := db.Where("id IN ?", channelIDs).Find(&channels).Error; err != nil {
		return nil, fmt.Errorf("read notification channels: %w", err)
	}
	var templates []model.NotifyTemplate
	if err := db.Where("id IN ?", templateIDs).Find(&templates).Error; err != nil {
		return nil, fmt.Errorf("read notification templates: %w", err)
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
			return nil, fmt.Errorf("notification channel %d does not exist", input.ChannelID)
		}
		template, exists := byTemplate[input.TemplateID]
		if !exists {
			return nil, fmt.Errorf("notification template %d does not exist", input.TemplateID)
		}
		if template.Event != event {
			return nil, fmt.Errorf("template %q is for %s events, not %s", template.Name, template.Event, event)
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
			if !seenTemplates[ref.TemplateID] {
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
	if err := db.Where("id IN ?", templateIDs).Find(&templates).Error; err != nil {
		return nil, fmt.Errorf("read notification templates: %w", err)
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
			template, hasTemplate := byTemplate[ref.TemplateID]
			if !hasChannel || !hasTemplate {
				slog.Warn("notification reference points at a missing row",
					"owner", ownerID,
					"channel", ref.ChannelID,
					"template", ref.TemplateID,
				)
				continue
			}
			out[ownerID] = append(out[ownerID], Loaded{
				Ref:      ref,
				Channel:  channel,
				Template: template,
			})
		}
	}
	return out, nil
}

// Usage counts how many tasks and certificates still reference each of the
// given channel or template ids. Deleting a row that is still addressed would
// silently stop notifications that were explicitly configured.
//
// A row whose stored list cannot be read is skipped: one broken cell must not
// take down the delete of an unrelated channel.
func Usage(db *gorm.DB, channelIDs, templateIDs []uint) (map[uint]int, map[uint]int, error) {
	usedChannels := make(map[uint]int)
	usedTemplates := make(map[uint]int)
	if len(channelIDs) == 0 && len(templateIDs) == 0 {
		return usedChannels, usedTemplates, nil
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
	}
	return usedChannels, usedTemplates, nil
}

// Send delivers one notification. Disabled channels and a template for another
// event are skipped with a warning: both are states the configuration allows,
// but silently dropping an explicitly configured notification hides the reason.
func (b Loaded) Send(sender *notifier.Sender, msg notifier.Message) error {
	if !b.Channel.Enabled {
		slog.Warn("skipping a notification bound to a disabled channel",
			"channel", b.Channel.ID, "template", b.Template.ID, "event", msg.Event)
		return nil
	}
	if b.Template.Event != msg.Event {
		slog.Warn("skipping a notification whose template is for another event",
			"channel", b.Channel.ID, "template", b.Template.ID,
			"template_event", b.Template.Event, "event", msg.Event)
		return nil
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
	if strings.TrimSpace(b.Template.Body) != "" {
		body, err := notifier.Render(b.Template.Body, msg)
		if err != nil {
			return err
		}
		extra.Body = body
	}
	return sender.Dispatch(b.Channel.Type, b.Channel.Config, msg, extra)
}
