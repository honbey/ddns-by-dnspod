package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"

	"ddns-by-dnspod/internal/model"
	"ddns-by-dnspod/internal/notify"
)

func seedChannelTemplate(t *testing.T, srv *Server, event string) (model.NotifyChannel, model.NotifyTemplate) {
	t.Helper()
	channel := model.NotifyChannel{Name: "hook", Type: model.ChannelWebhook, Enabled: true, Config: `{"url":"https://example.com"}`}
	if err := srv.store.DB().Create(&channel).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}
	template := model.NotifyTemplate{Name: "body", Event: event, Body: "{{.Content}}"}
	if err := srv.store.DB().Create(&template).Error; err != nil {
		t.Fatalf("create template: %v", err)
	}
	return channel, template
}

func decodeTask(t *testing.T, body []byte) taskView {
	t.Helper()
	var answer struct {
		Data taskView `json:"data"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		t.Fatalf("decode task: %v", err)
	}
	return answer.Data
}

func TestTaskCarriesItsNotificationBindings(t *testing.T) {
	srv, cfg := newTestServer(t)
	newTestAccount(t, srv)
	channel, template := seedChannelTemplate(t, srv, model.NotifyEventDDNS)

	rec := do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks", taskPayload(map[string]any{
		"notifications": []gin.H{{
			"channel_id":  channel.ID,
			"template_id": template.ID,
			"title":       "Address moved",
			"tags":        "house",
			"headers":     gin.H{"X-Trace": "abc"},
		}},
	}))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: want 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	created := decodeTask(t, rec.Body.Bytes())
	if len(created.Notifications) != 1 {
		t.Fatalf("bindings = %d, want 1", len(created.Notifications))
	}
	binding := created.Notifications[0]
	if binding.ChannelName != "hook" || binding.TemplateName != "body" || binding.Title != "Address moved" || binding.Headers["X-Trace"] != "abc" {
		t.Fatalf("unexpected binding: %+v", binding)
	}

	// A certificate template cannot be bound to a DDNS task.
	rec = do(t, srv, cfg, http.MethodPut, "/api/ddns/tasks/"+itoa(created.ID), taskPayload(map[string]any{
		"notifications": []gin.H{{"channel_id": channel.ID, "template_id": template.ID + 100}},
	}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown template: want 400, got %d (%s)", rec.Code, rec.Body.String())
	}

	// An update without the field keeps the bindings it already has.
	rec = do(t, srv, cfg, http.MethodPut, "/api/ddns/tasks/"+itoa(created.ID), map[string]any{
		"cron_expr": "*/10 * * * *",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("update without notifications: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	if got := decodeTask(t, rec.Body.Bytes()); len(got.Notifications) != 1 {
		t.Fatalf("bindings = %d, want 1 kept", len(got.Notifications))
	}

	// An explicit empty list clears them.
	rec = do(t, srv, cfg, http.MethodPut, "/api/ddns/tasks/"+itoa(created.ID), map[string]any{
		"cron_expr":     "*/20 * * * *",
		"notifications": []gin.H{},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("clear bindings: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	if got := decodeTask(t, rec.Body.Bytes()); len(got.Notifications) != 0 {
		t.Fatalf("bindings = %d, want 0", len(got.Notifications))
	}

	// The bindings live on the task row, so clearing them leaves no references
	// in the stored JSON column.
	var task model.DDNSTask
	if err := srv.store.DB().First(&task, created.ID).Error; err != nil {
		t.Fatalf("reload task: %v", err)
	}
	if len(task.Notifications) != 0 {
		t.Fatalf("stored notifications = %+v, want empty", task.Notifications)
	}
}

func TestCertificateCarriesItsNotificationBindings(t *testing.T) {
	srv, cfg := newTestServer(t)
	newTestAccount(t, srv)
	channel, template := seedChannelTemplate(t, srv, model.NotifyEventCertificate)

	rec := do(t, srv, cfg, http.MethodPost, "/api/certificates", gin.H{
		"name":       "site",
		"account_id": 1,
		"domains":    []string{"example.com"},
		"key_type":   "ec256",
		"notifications": []gin.H{{
			"channel_id":  channel.ID,
			"template_id": template.ID,
			"title":       "Certificate issued",
		}},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: want 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	var created struct {
		Data struct {
			ID            uint          `json:"id"`
			Notifications []bindingView `json:"notifications"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(created.Data.Notifications) != 1 || created.Data.Notifications[0].Title != "Certificate issued" {
		t.Fatalf("unexpected bindings: %+v", created.Data.Notifications)
	}

	// Deleting the certificate removes the row that carried the bindings; the
	// channel it referenced is free to delete again.
	rec = do(t, srv, cfg, http.MethodDelete, "/api/certificates/"+itoa(created.Data.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	used, _, err := notify.Usage(srv.store.DB(), []uint{channel.ID}, nil)
	if err != nil {
		t.Fatalf("check channel usage: %v", err)
	}
	if used[channel.ID] != 0 {
		t.Fatalf("channel still referenced %d times after the delete", used[channel.ID])
	}
}

// A task whose stored notification list cannot be read still has to be
// listed and still has to be found: the broken cell belongs to the
// notifications, not to the task.
func TestTaskWithBrokenNotificationsIsStillReadable(t *testing.T) {
	srv, cfg := newTestServer(t)
	newTestAccount(t, srv)

	rec := do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks", taskPayload(map[string]any{
		"domain": "example.com", "hosts": []string{"@"},
	}))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: want 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	created := decodeTask(t, rec.Body.Bytes())

	if err := srv.store.DB().Exec(
		"UPDATE ddns_tasks SET notifications = ? WHERE id = ?", "{not json", created.ID,
	).Error; err != nil {
		t.Fatalf("break the stored list: %v", err)
	}

	rec = do(t, srv, cfg, http.MethodGet, "/api/ddns/tasks", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	rec = do(t, srv, cfg, http.MethodGet, "/api/ddns/tasks/"+itoa(created.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	if got := decodeTask(t, rec.Body.Bytes()); len(got.Notifications) != 0 {
		t.Fatalf("notifications = %+v, want none", got.Notifications)
	}
}
