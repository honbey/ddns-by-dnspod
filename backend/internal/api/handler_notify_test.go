package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"ddns-by-dnspod/internal/config"
	"ddns-by-dnspod/internal/model"
	"ddns-by-dnspod/internal/notifier"
)

// createNtfyChannel posts an ntfy channel and returns its stored id
func createNtfyChannel(t *testing.T, srv *Server, cfg *config.Config, password string) uint {
	t.Helper()

	rec := do(t, srv, cfg, http.MethodPost, "/api/notify/channels", gin.H{
		"name":    "ntfy",
		"type":    model.ChannelNtfy,
		"enabled": true,
		"config": gin.H{
			"server":   "https://ntfy.example.com",
			"topic":    "ddns",
			"username": "user",
			"password": password,
			"priority": 3,
			"tags":     "ddns",
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create channel: want 201, got %d (%s)", rec.Code, rec.Body.String())
	}

	var created struct {
		Data model.NotifyChannel `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	return created.Data.ID
}

// storedNtfyPassword reads the password field straight out of the stored config
func storedNtfyPassword(t *testing.T, srv *Server, id uint) string {

	t.Helper()

	var ch model.NotifyChannel
	if err := srv.store.DB().First(&ch, id).Error; err != nil {
		t.Fatalf("load channel: %v", err)
	}
	var cfg notifier.NtfyConfig
	if err := json.Unmarshal([]byte(ch.Config), &cfg); err != nil {
		t.Fatalf("decode stored config: %v", err)
	}
	return cfg.Password
}

// channelConfigs reads the configs as the API returns them
func channelConfigs(t *testing.T, srv *Server, cfg *config.Config) []notifier.NtfyConfig {
	t.Helper()

	rec := do(t, srv, cfg, http.MethodGet, "/api/notify/channels", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list channels: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	listed := decodeList[model.NotifyChannel](t, rec.Body.Bytes())

	configs := make([]notifier.NtfyConfig, 0, len(listed))
	for _, ch := range listed {
		var parsed notifier.NtfyConfig
		if err := json.Unmarshal([]byte(ch.Config), &parsed); err != nil {
			t.Fatalf("decode channel config: %v", err)
		}
		configs = append(configs, parsed)
	}
	return configs
}

// Editing a channel without restating the password used to wipe it, because the
// stored config is replaced wholesale. The frontend relies on "leave it blank to
// keep it", so this is the behaviour to pin.
func TestUpdateChannelKeepsTheStoredPassword(t *testing.T) {
	srv, cfg := newTestServer(t)
	id := createNtfyChannel(t, srv, cfg, "first-password")

	rec := do(t, srv, cfg, http.MethodPut, "/api/notify/channels/"+itoa(id), gin.H{
		"name": "ntfy",
		"type": model.ChannelNtfy,
		// No password: the stored one must survive an edit that only moves the priority
		"config": gin.H{
			"server":   "https://ntfy.example.com",
			"topic":    "ddns",
			"username": "user",
			"priority": 5,
			"tags":     "ddns",
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("update channel: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}

	stored := storedNtfyPassword(t, srv, id)
	if stored == "" {
		t.Fatal("the stored password must survive an edit that does not restate it")
	}
	plain, err := srv.store.Encryptor().Decrypt(stored)
	if err != nil {
		t.Fatalf("the surviving password must still decrypt: %v", err)
	}
	if plain != "first-password" {
		t.Fatalf("password = %q, want first-password", plain)
	}
}

// A password that is supplied replaces the old one, and is stored encrypted
func TestUpdateChannelReplacesThePasswordWhenGiven(t *testing.T) {
	srv, cfg := newTestServer(t)
	id := createNtfyChannel(t, srv, cfg, "first-password")

	rec := do(t, srv, cfg, http.MethodPut, "/api/notify/channels/"+itoa(id), gin.H{
		"name": "ntfy",
		"type": model.ChannelNtfy,
		"config": gin.H{
			"server":   "https://ntfy.example.com",
			"topic":    "ddns",
			"password": "second-password",
			"priority": 3,
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("update channel: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}

	plain, err := srv.store.Encryptor().Decrypt(storedNtfyPassword(t, srv, id))
	if err != nil {
		t.Fatalf("the new password must be stored encrypted: %v", err)
	}
	if plain != "second-password" {
		t.Fatalf("password = %q, want second-password", plain)
	}
}

// The stored ciphertext has no business being handed out, and sending it back
// would have it encrypted a second time
func TestChannelResponsesNeverCarryThePassword(t *testing.T) {
	srv, cfg := newTestServer(t)
	createNtfyChannel(t, srv, cfg, "a-password")

	for i, parsed := range channelConfigs(t, srv, cfg) {
		if parsed.Password != "" {
			t.Fatalf("channel %d exposes the password: %q", i, parsed.Password)
		}
	}
}

// The default bindings are a third owner of channels and templates. Deleting
// one they name would silently stop every notification that falls back to
// them, so the same 409 the task and certificate references raise applies.
func TestDeletingAChannelUsedByTheDefaultsIsRefused(t *testing.T) {
	srv, cfg := newTestServer(t)

	created := do(t, srv, cfg, http.MethodPost, "/api/notify/channels", map[string]any{
		"name": "hook", "type": "webhook", "config": map[string]any{"url": "https://example.com/hook"},
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create channel: want 201, got %d (%s)", created.Code, created.Body.String())
	}
	var channel struct {
		Data model.NotifyChannel `json:"data"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &channel); err != nil {
		t.Fatalf("decode channel: %v", err)
	}

	saved := do(t, srv, cfg, http.MethodPut, "/api/notify/defaults", map[string]any{
		"notifications": []map[string]any{{"channel_id": channel.Data.ID, "template_id": 0}},
	})
	if saved.Code != http.StatusOK {
		t.Fatalf("save defaults: want 200, got %d (%s)", saved.Code, saved.Body.String())
	}

	rec := do(t, srv, cfg, http.MethodDelete, "/api/notify/channels/"+itoa(channel.Data.ID), nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("delete: want 409, got %d (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), CodeChannelInUse) {
		t.Fatalf("delete: the answer must name the code, got %s", rec.Body.String())
	}
}

func TestDeletingATemplateUsedByTheDefaultsIsRefused(t *testing.T) {
	srv, cfg := newTestServer(t)

	createdChannel := do(t, srv, cfg, http.MethodPost, "/api/notify/channels", map[string]any{
		"name": "hook", "type": "webhook", "config": map[string]any{"url": "https://example.com/hook"},
	})
	if createdChannel.Code != http.StatusCreated {
		t.Fatalf("create channel: want 201, got %d (%s)", createdChannel.Code, createdChannel.Body.String())
	}
	var channel struct {
		Data model.NotifyChannel `json:"data"`
	}
	if err := json.Unmarshal(createdChannel.Body.Bytes(), &channel); err != nil {
		t.Fatalf("decode channel: %v", err)
	}

	createdTemplate := do(t, srv, cfg, http.MethodPost, "/api/notify/templates", map[string]any{
		"name": "body", "event": model.NotifyEventDDNS, "body": "{{.Domain}}",
	})
	if createdTemplate.Code != http.StatusCreated {
		t.Fatalf("create template: want 201, got %d (%s)", createdTemplate.Code, createdTemplate.Body.String())
	}
	var template struct {
		Data model.NotifyTemplate `json:"data"`
	}
	if err := json.Unmarshal(createdTemplate.Body.Bytes(), &template); err != nil {
		t.Fatalf("decode template: %v", err)
	}

	saved := do(t, srv, cfg, http.MethodPut, "/api/notify/defaults", map[string]any{
		"notifications": []map[string]any{{
			"channel_id": channel.Data.ID, "template_id": template.Data.ID,
		}},
	})
	if saved.Code != http.StatusOK {
		t.Fatalf("save defaults: want 200, got %d (%s)", saved.Code, saved.Body.String())
	}

	rec := do(t, srv, cfg, http.MethodDelete, "/api/notify/templates/"+itoa(template.Data.ID), nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("delete: want 409, got %d (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), CodeTemplateInUse) {
		t.Fatalf("delete: the answer must name the code, got %s", rec.Body.String())
	}
}
