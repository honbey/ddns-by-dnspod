package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"

	"ddns-by-dnspod/internal/api/middleware"
	"ddns-by-dnspod/internal/model"
	"ddns-by-dnspod/internal/notifier"
	"ddns-by-dnspod/internal/notify"
)

// errChannelConfigInternal marks failures that say something about the server,
// not about the channel config the caller sent.
var errChannelConfigInternal = errors.New("could not prepare channel configuration")

// notifyBindingsError answers the caller's own validation errors verbatim
// and keeps everything else out of the response body: validation is the
// whitelist, so a storage failure that resolve grows some day fails closed
// into a generic 500 instead of leaking err.Error().
func notifyBindingsError(c *gin.Context, err error) {
	var invalid *notify.ValidationError
	if errors.As(err, &invalid) {
		badRequest(c, invalid.Error())
		return
	}
	slog.Error("could not resolve notification bindings", "error", err)
	serverError(c, err)
}

// channelInput is the payload for creating or updating a channel. Config
// carries only the transport settings of its type.
type channelInput struct {
	Name    string          `json:"name"`
	Type    string          `json:"type"`
	Enabled *bool           `json:"enabled"`
	Config  json.RawMessage `json:"config"`
}

// channelConfigKeys is what each channel type may store. Anything else is
// dropped on the way in and out: an unknown key would be a setting nobody can
// see or edit, and older rows may still carry the removed template fields.
var channelConfigKeys = map[string]map[string]bool{
	model.ChannelNtfy: {
		"server":          true,
		"topic":           true,
		"username":        true,
		"password":        true,
		"priority":        true,
		"skip_tls_verify": true,
	},
	model.ChannelWebhook: {
		"url":             true,
		"method":          true,
		"skip_tls_verify": true,
	},
}

// listChannels lists channels, with the stored password removed from each config
func (s *Server) listChannels(c *gin.Context) {
	var channels []model.NotifyChannel
	params, total, fine := pageRows(c, s.store.DB(), &channels)
	if !fine {
		return
	}
	for i := range channels {
		channels[i] = maskedChannel(channels[i])
	}
	paged(c, channels, total, params)
}

func (s *Server) createChannel(c *gin.Context) {
	var input channelInput
	if !bindJSON(c, &input) {
		return
	}
	if input.Name == "" {
		badRequest(c, "name is required")
		return
	}
	if input.Type != model.ChannelNtfy && input.Type != model.ChannelWebhook {
		badRequest(c, "type must be ntfy or webhook")
		return
	}

	// On create there is no stored config to carry a password over from.
	storedConfig, err := s.mergeChannelConfig(input.Type, "", input.Config)
	if err != nil {
		if errors.Is(err, errChannelConfigInternal) {
			serverError(c, err)
		} else {
			badRequest(c, err.Error())
		}
		return
	}

	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}

	ch := model.NotifyChannel{
		Name:    input.Name,
		Type:    input.Type,
		Enabled: enabled,
		Config:  storedConfig,
	}
	if err := s.store.DB().Create(&ch).Error; err != nil {
		serverError(c, err)
		return
	}

	slog.Info("notification channel created", "channel", ch.Name,
		"caller", middleware.CurrentUser(c), "rid", middleware.RequestIDFrom(c))
	created(c, maskedChannel(ch))
}

func (s *Server) updateChannel(c *gin.Context) {
	id := parseID(c)
	if id == 0 {
		return
	}

	var ch model.NotifyChannel
	if err := s.store.DB().First(&ch, id).Error; err != nil {
		notFound(c, "channel not found")
		return
	}

	var input channelInput
	if !bindJSON(c, &input) {
		return
	}

	if input.Name != "" {
		ch.Name = input.Name
	}
	if input.Type != "" {
		if input.Type != model.ChannelNtfy && input.Type != model.ChannelWebhook {
			badRequest(c, "type must be ntfy or webhook")
			return
		}
		// The stored config describes the old type and cannot be read as the new
		// one, so switching type is only accepted together with a matching config
		if input.Type != ch.Type {
			if len(input.Config) == 0 {
				badRequest(c, "changing the channel type requires a config for the new type")
				return
			}
			ch.Config = ""
		}
		ch.Type = input.Type
	}
	if input.Enabled != nil {
		ch.Enabled = *input.Enabled
	}
	if len(input.Config) > 0 {
		storedConfig, err := s.mergeChannelConfig(ch.Type, ch.Config, input.Config)
		if err != nil {
			if errors.Is(err, errChannelConfigInternal) {
				serverError(c, err)
			} else {
				badRequest(c, err.Error())
			}
			return
		}
		ch.Config = storedConfig
	}

	if err := s.store.DB().Save(&ch).Error; err != nil {
		serverError(c, err)
		return
	}
	ok(c, maskedChannel(ch))
}

func (s *Server) deleteChannel(c *gin.Context) {
	id := parseID(c)
	if id == 0 {
		return
	}

	// A reference to a deleted channel would silently stop delivering, and the
	// task that owns it would look configured. Refusing the delete says which
	// page has to change first.
	usedChannels, _, err := notify.Usage(s.store.DB(), []uint{id}, nil)
	if err != nil {
		serverError(c, err)
		return
	}
	if used := usedChannels[id]; used > 0 {
		failWithCode(c, 409, CodeChannelInUse,
			fmt.Sprintf("this channel is used by %d notification binding(s)", used))
		return
	}

	tx := s.store.DB().Delete(&model.NotifyChannel{}, id)
	if tx.Error != nil {
		serverError(c, tx.Error)
		return
	}
	// A zero row count is how GORM reports a row that is already gone.
	if tx.RowsAffected == 0 {
		notFound(c, "channel not found")
		return
	}
	ok(c, gin.H{"deleted": id})
}

// testChannel sends a test message to verify the channel configuration.
//
// The outcome is stored on the row, not only returned: the list has to be able
// to say whether a channel worked the last time anyone asked, and the reason a
// send failed is exactly what someone debugging it needs to see.
func (s *Server) testChannel(c *gin.Context) {
	id := parseID(c)
	if id == 0 {
		return
	}

	var ch model.NotifyChannel
	if err := s.store.DB().First(&ch, id).Error; err != nil {
		notFound(c, "channel not found")
		return
	}

	msg := notifier.Message{
		Title:   "DDNS test notification",
		Content: "This is a test message from ddns-by-dnspod; receiving it means the channel is configured correctly.",
		Status:  "TEST",
		Event:   "test",
		Time:    time.Now().Format("2006-01-02 15:04:05"),
	}

	now := time.Now()
	if err := s.sender.Dispatch(ch.Type, ch.Config, msg, notifier.Extras{}); err != nil {
		// The reason names where the message was sent and what came back. It
		// stays out of the response (it can carry a URL the browser already
		// knows) and goes into the row the list shows.
		reason := err.Error()
		if len(reason) > 255 {
			reason = reason[:255]
		}
		if writeErr := s.store.DB().Model(&model.NotifyChannel{}).Where("id = ?", id).Updates(map[string]any{
			"last_test_at":     now,
			"last_test_status": model.ChannelTestFAIL,
			"last_test_error":  reason,
		}).Error; writeErr != nil {
			slog.Error("could not record the channel test", "channel", id, "error", writeErr)
		}
		slog.Error("test notification failed", "channel", id, "rid", middleware.RequestIDFrom(c), "error", err)
		badRequest(c, "send failed, check the channel configuration")
		return
	}

	if err := s.store.DB().Model(&model.NotifyChannel{}).Where("id = ?", id).Updates(map[string]any{
		"last_test_at":     now,
		"last_test_status": model.ChannelTestOK,
		"last_test_error":  "",
	}).Error; err != nil {
		slog.Error("could not record the channel test", "channel", id, "error", err)
	}
	ok(c, gin.H{"sent": true, "tested_at": now})
}

// defaultsInput is the payload for the deployment default bindings.
type defaultsInput struct {
	Notifications []notify.BindingInput `json:"notifications"`
}

// defaultViews resolves the stored defaults with the names the dialog shows.
func (s *Server) defaultViews() ([]bindingView, error) {
	loaded, err := notify.LoadDefaults(s.store.DB())
	if err != nil {
		return nil, err
	}
	views := make([]bindingView, 0, len(loaded))
	for _, item := range loaded {
		views = append(views, bindingViewOf(item))
	}
	return views, nil
}

// listNotifyDefaults answers the bindings every owner without its own list
// announces through.
func (s *Server) listNotifyDefaults(c *gin.Context) {
	views, err := s.defaultViews()
	if err != nil {
		serverError(c, err)
		return
	}
	ok(c, gin.H{"notifications": views})
}

// saveNotifyDefaults replaces the default bindings. They may name a template
// for either event, or none at all, because the default list is shared by the
// DDNS and certificate paths and the event is decided when a message is sent.
func (s *Server) saveNotifyDefaults(c *gin.Context) {
	var input defaultsInput
	if !bindJSON(c, &input) {
		return
	}
	refs, err := notify.ResolveDefaults(s.store.DB(), input.Notifications)
	if err != nil {
		notifyBindingsError(c, err)
		return
	}
	if err := notify.SaveDefaults(s.store.DB(), refs); err != nil {
		serverError(c, err)
		return
	}
	slog.Info("saved the default notification bindings",
		"bindings", len(refs),
		"caller", middleware.CurrentUser(c),
		"rid", middleware.RequestIDFrom(c),
	)

	views, err := s.defaultViews()
	if err != nil {
		serverError(c, err)
		return
	}
	ok(c, gin.H{"notifications": views})
}

// listNotificationLog answers one page of delivery attempts, newest first.
func (s *Server) listNotificationLog(c *gin.Context) {
	var rows []model.NotificationLog
	params, total, fine := pageRows(c, s.store.DB().Order("id DESC"), &rows)
	if !fine {
		return
	}
	paged(c, rows, total, params)
}

// mergeChannelConfig keeps only the transport keys of the type, encrypts a
// newly supplied ntfy password and preserves the stored one when the field is
// left blank. An edit that only touches the priority must not wipe the password.
//
// The old value is copied verbatim rather than encrypted again: it is already
// the stored ciphertext, and re-encrypting it would encrypt twice.
func (s *Server) mergeChannelConfig(chType, oldRaw string, newRaw json.RawMessage) (string, error) {
	allowed := channelConfigKeys[chType]
	if allowed == nil {
		return "", fmt.Errorf("unknown channel type %q", chType)
	}
	if len(newRaw) == 0 {
		return "", fmt.Errorf("config is required for a %s channel", chType)
	}

	incoming, err := filterChannelConfig(chType, newRaw)
	if err != nil {
		return "", fmt.Errorf("invalid channel config: %w", err)
	}

	if chType == model.ChannelNtfy {
		password, _ := incoming["password"].(string)
		switch password {
		case "":
			old, _ := filterChannelConfig(chType, []byte(oldRaw))
			if previous, ok := old["password"].(string); ok {
				incoming["password"] = previous
			}
		default:
			encrypted, err := s.store.Encryptor().Encrypt(password)
			if err != nil {
				return "", fmt.Errorf("%w: encrypt ntfy password: %w", errChannelConfigInternal, err)
			}
			incoming["password"] = encrypted
		}
	}

	encoded, err := json.Marshal(incoming)
	if err != nil {
		return "", fmt.Errorf("%w: encode channel config: %w", errChannelConfigInternal, err)
	}
	return string(encoded), nil
}

// filterChannelConfig parses a config object and keeps only the keys the type
// supports. An empty or malformed old value becomes an empty object so an edit
// remains possible; a malformed incoming value is reported.
func filterChannelConfig(chType string, raw []byte) (map[string]any, error) {
	allowed := channelConfigKeys[chType]
	out := map[string]any{}
	if len(raw) == 0 {
		return out, nil
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	for key, value := range parsed {
		if allowed[key] {
			out[key] = value
		}
	}
	return out, nil
}

// maskedChannel returns a copy of the channel whose config carries only the
// transport keys and no password. A malformed stored config is returned as an
// empty object: echoing it back could leak a password the parser never saw.
func maskedChannel(ch model.NotifyChannel) model.NotifyChannel {
	cfg, err := filterChannelConfig(ch.Type, []byte(ch.Config))
	if err != nil {
		cfg = map[string]any{}
	}
	delete(cfg, "password")
	if encoded, err := json.Marshal(cfg); err == nil {
		ch.Config = string(encoded)
	} else {
		ch.Config = "{}"
	}
	return ch
}
