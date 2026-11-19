package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"

	"ddns-by-dnspod/internal/model"
)

func decodeTemplate(t *testing.T, body []byte) model.NotifyTemplate {
	t.Helper()
	var answer struct {
		Data model.NotifyTemplate `json:"data"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		t.Fatalf("decode template: %v", err)
	}
	return answer.Data
}

func TestTemplateCRUDAndValidation(t *testing.T) {
	srv, cfg := newTestServer(t)

	rec := do(t, srv, cfg, http.MethodPost, "/api/notify/templates", gin.H{
		"name":  "short",
		"event": model.NotifyEventDDNS,
		"body":  "{{.Content}}",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: want 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	created := decodeTemplate(t, rec.Body.Bytes())
	if created.Event != model.NotifyEventDDNS {
		t.Fatalf("event = %q", created.Event)
	}

	// A template that cannot parse must fail at save, not at every send.
	rec = do(t, srv, cfg, http.MethodPost, "/api/notify/templates", gin.H{
		"name":  "broken",
		"event": model.NotifyEventDDNS,
		"body":  "{{.Content",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("broken template: want 400, got %d (%s)", rec.Code, rec.Body.String())
	}

	// The name is the label used when picking a template.
	rec = do(t, srv, cfg, http.MethodPost, "/api/notify/templates", gin.H{
		"name":  "short",
		"event": model.NotifyEventCertificate,
		"body":  "x",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate name: want 409, got %d (%s)", rec.Code, rec.Body.String())
	}

	rec = do(t, srv, cfg, http.MethodPut, "/api/notify/templates/"+itoa(created.ID), gin.H{
		"name":  "long",
		"event": model.NotifyEventCertificate,
		"body":  "{{.Content}}!",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("update: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	if updated := decodeTemplate(t, rec.Body.Bytes()); updated.Name != "long" || updated.Event != model.NotifyEventCertificate {
		t.Fatalf("unexpected update: %+v", updated)
	}

	rec = do(t, srv, cfg, http.MethodGet, "/api/notify/templates?event=certificate", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: want 200, got %d", rec.Code)
	}
	if listed := decodeList[model.NotifyTemplate](t, rec.Body.Bytes()); len(listed) != 1 || listed[0].Name != "long" {
		t.Fatalf("filtered list = %+v", listed)
	}

	rec = do(t, srv, cfg, http.MethodDelete, "/api/notify/templates/"+itoa(created.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestTemplateAndChannelInUseCannotBeDeleted(t *testing.T) {
	srv, cfg := newTestServer(t)
	account := newTestAccount(t, srv)

	channel := model.NotifyChannel{Name: "hook", Type: model.ChannelWebhook, Enabled: true, Config: `{"url":"https://example.com"}`}
	if err := srv.store.DB().Create(&channel).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}
	template := model.NotifyTemplate{Name: "body", Event: model.NotifyEventDDNS, Body: "x"}
	if err := srv.store.DB().Create(&template).Error; err != nil {
		t.Fatalf("create template: %v", err)
	}
	// The reference lives on a task row now, as a JSON notifications column.
	task := model.DDNSTask{
		AccountID: account.ID, Domain: "example.com", Hosts: model.HostList{"@"},
		Notifications: model.NotificationList{{
			ChannelID: channel.ID, TemplateID: template.ID,
		}},
	}
	if err := srv.store.DB().Create(&task).Error; err != nil {
		t.Fatalf("create task with notification: %v", err)
	}

	for _, tc := range []struct {
		name string
		path string
		code string
	}{
		{name: "channel", path: "/api/notify/channels/" + itoa(channel.ID), code: CodeChannelInUse},
		{name: "template", path: "/api/notify/templates/" + itoa(template.ID), code: CodeTemplateInUse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, srv, cfg, http.MethodDelete, tc.path, nil)
			if rec.Code != http.StatusConflict {
				t.Fatalf("want 409, got %d (%s)", rec.Code, rec.Body.String())
			}
			var body struct {
				Code string `json:"code"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode error: %v", err)
			}
			if body.Code != tc.code {
				t.Fatalf("code = %q, want %q", body.Code, tc.code)
			}
		})
	}
}

// A template's event is fixed once something is bound to it: the binding
// validates the event at bind time, and changing it later would leave the
// binding pointing at an event it can never fire.
func TestTemplateEventCannotChangeWhileInUse(t *testing.T) {
	srv, cfg := newTestServer(t)
	account := newTestAccount(t, srv)

	channel := model.NotifyChannel{Name: "hook", Type: model.ChannelWebhook, Enabled: true, Config: `{"url":"https://example.com"}`}
	if err := srv.store.DB().Create(&channel).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}
	template := model.NotifyTemplate{Name: "body", Event: model.NotifyEventDDNS, Body: "x"}
	if err := srv.store.DB().Create(&template).Error; err != nil {
		t.Fatalf("create template: %v", err)
	}
	task := model.DDNSTask{
		AccountID: account.ID, Domain: "example.com", Hosts: model.HostList{"@"},
		Notifications: model.NotificationList{{
			ChannelID: channel.ID, TemplateID: template.ID,
		}},
	}
	if err := srv.store.DB().Create(&task).Error; err != nil {
		t.Fatalf("create task with notification: %v", err)
	}

	rec := do(t, srv, cfg, http.MethodPut, "/api/notify/templates/"+itoa(template.ID), gin.H{
		"name":  "body",
		"event": model.NotifyEventCertificate,
		"body":  "x",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("event change in use: want 409, got %d (%s)", rec.Code, rec.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if body.Code != CodeTemplateInUse {
		t.Fatalf("code = %q, want %q", body.Code, CodeTemplateInUse)
	}

	// Keeping the event leaves the rest editable, in use or not.
	rec = do(t, srv, cfg, http.MethodPut, "/api/notify/templates/"+itoa(template.ID), gin.H{
		"name":  "renamed",
		"event": model.NotifyEventDDNS,
		"body":  "y",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("same event: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
}
