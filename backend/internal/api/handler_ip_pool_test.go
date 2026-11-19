package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"ddns-by-dnspod/internal/config"
	"ddns-by-dnspod/internal/model"
)

func decodeIPSources(t *testing.T, body []byte) []model.IPSource {
	t.Helper()
	var answer struct {
		Data struct {
			Items []model.IPSource `json:"items"`
			Total int64            `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		t.Fatalf("decode ip sources: %v", err)
	}
	return answer.Data.Items
}

func decodeIPSource(t *testing.T, body []byte) model.IPSource {
	t.Helper()
	var answer struct {
		Data model.IPSource `json:"data"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		t.Fatalf("decode ip source: %v", err)
	}
	return answer.Data
}

// A fresh pool is empty: unlike the old key-value setting there is no
// configuration-file fallback to inherit any more.
func TestListIPSourcesStartsEmpty(t *testing.T) {
	srv, cfg := newTestServer(t)

	rec := do(t, srv, cfg, http.MethodGet, "/api/settings/ip-pool", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	if got := decodeIPSources(t, rec.Body.Bytes()); len(got) != 0 {
		t.Fatalf("sources = %+v, want an empty list", got)
	}
}

// Creating a source stores the row and swaps it into the running detector, so
// the next task run uses it without a restart.
func TestCreateIPSourceAppliesWithoutRestart(t *testing.T) {
	srv, cfg := newTestServer(t)

	rec := do(t, srv, cfg, http.MethodPost, "/api/settings/ip-pool", map[string]any{
		"name": "v4 plain", "url": "https://v4.example.com/ip",
		"family": "v4", "path": "data.ip",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	got := decodeIPSource(t, rec.Body.Bytes())
	if got.ID == 0 || got.Name != "v4 plain" || got.Path != "data.ip" || !got.Status {
		t.Fatalf("created source = %+v", got)
	}
	sourceID := got.ID

	running := srv.detector.Pool()
	if len(running.V4) != 1 || running.V4[0].URL != "https://v4.example.com/ip" ||
		len(running.V4[0].Path) != 2 || running.V4[0].Path[0] != "data" {
		t.Fatalf("detector did not pick up the new source: %+v", running)
	}

	again := do(t, srv, cfg, http.MethodGet, "/api/settings/ip-pool", nil)
	if got := decodeIPSources(t, again.Body.Bytes()); len(got) != 1 || got[0].ID != sourceID {
		t.Fatalf("reloaded sources = %+v, want the created row %d", got, sourceID)
	}
}

// Enabled is the switch: a disabled row stays on the page but is not walked.
// The last enabled one cannot be switched off, or the pool would be empty and
// every task would fail with no hint of why.
func TestDisabledSourceIsNotWalked(t *testing.T) {
	srv, cfg := newTestServer(t)

	rec := do(t, srv, cfg, http.MethodPost, "/api/settings/ip-pool", map[string]any{
		"name": "v4", "url": "https://v4.example.com/ip", "family": "v4",
	})
	id := decodeIPSource(t, rec.Body.Bytes()).ID
	rec = do(t, srv, cfg, http.MethodPost, "/api/settings/ip-pool", map[string]any{
		"name": "v6", "url": "https://v6.example.com/ip", "family": "v6",
	})
	decodeIPSource(t, rec.Body.Bytes())

	rec = do(t, srv, cfg, http.MethodPut, "/api/settings/ip-pool/"+itoa(id), map[string]any{
		"name": "v4", "url": "https://v4.example.com/ip", "family": "v4", "status": false,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	if running := srv.detector.Pool(); len(running.V4) != 0 {
		t.Fatalf("disabled source still in the detector: %+v", running)
	}

	// Switching off the last enabled one is refused, like deleting it.
	rec = do(t, srv, cfg, http.MethodPut, "/api/settings/ip-pool/"+itoa(id+1), map[string]any{
		"name": "v6", "url": "https://v6.example.com/ip", "family": "v6", "status": false,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d (%s)", rec.Code, rec.Body.String())
	}
}

// Deleting the last enabled source is refused, so every task does not fail at
// once with no hint of why.
func TestDeleteIPSourceRefusesTheLastOne(t *testing.T) {
	srv, cfg := newTestServer(t)

	rec := do(t, srv, cfg, http.MethodPost, "/api/settings/ip-pool", map[string]any{
		"name": "v4", "url": "https://v4.example.com/ip", "family": "v4",
	})
	id := decodeIPSource(t, rec.Body.Bytes()).ID

	rec = do(t, srv, cfg, http.MethodDelete, "/api/settings/ip-pool/"+itoa(id), nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d (%s)", rec.Code, rec.Body.String())
	}
	if got := decodeIPSources(t, mustGetIPPool(t, srv, cfg)); len(got) != 1 {
		t.Fatalf("source was deleted despite the refusal: %+v", got)
	}
}

func mustGetIPPool(t *testing.T, srv *Server, cfg *config.Config) []byte {
	t.Helper()
	rec := do(t, srv, cfg, http.MethodGet, "/api/settings/ip-pool", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	return rec.Body.Bytes()
}

// Bad input is refused before anything reaches the database or the detector.
func TestCreateIPSourceRefusesInvalidInput(t *testing.T) {
	srv, cfg := newTestServer(t)
	cases := []map[string]any{
		{"url": "https://v4.example.com/ip", "family": "v4"},                                // no name
		{"name": "bad", "url": "/ip", "family": "v4"},                                       // relative url
		{"name": "bad", "url": "https://v4.example.com/ip", "family": "v9"},                 // bad family
		{"name": "bad", "url": "https://v4.example.com/ip", "family": "v4", "path": "a..b"}, // empty segment
		{"name": "bad", "url": "https://user:pass@v4.example.com/ip", "family": "v4"},       // credentials in url
	}
	for _, body := range cases {
		rec := do(t, srv, cfg, http.MethodPost, "/api/settings/ip-pool", body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %v: want 400, got %d (%s)", body, rec.Code, rec.Body.String())
		}
	}
	if running := srv.detector.Pool(); !running.Empty() {
		t.Fatalf("a refused create changed the detector: %+v", running)
	}
}

// The guard is per family when an enabled task needs one: an A task can only
// be answered from the v4 pool, so the last v4 source cannot be switched off,
// moved to v6, or deleted. With no task of that record type the row is free
// to go, as long as some enabled source stays.
func TestIPSourceGuardKeepsTheFamilyAnEnabledTaskNeeds(t *testing.T) {
	srv, cfg := newTestServer(t)
	account := newTestAccount(t, srv)
	task := model.DDNSTask{
		AccountID: account.ID, Domain: "example.com", Hosts: model.HostList{"@"},
		RecordType: "A", Enabled: true,
	}
	if err := srv.store.DB().Create(&task).Error; err != nil {
		t.Fatalf("create task: %v", err)
	}

	v4Rec := do(t, srv, cfg, http.MethodPost, "/api/settings/ip-pool", map[string]any{
		"name": "v4", "url": "https://v4.example.com/ip", "family": "v4",
	})
	v4 := decodeIPSource(t, v4Rec.Body.Bytes())
	do(t, srv, cfg, http.MethodPost, "/api/settings/ip-pool", map[string]any{
		"name": "v6", "url": "https://v6.example.com/ip", "family": "v6",
	})

	rec := do(t, srv, cfg, http.MethodPut, "/api/settings/ip-pool/"+itoa(v4.ID), map[string]any{
		"name": "v4", "url": "https://v4.example.com/ip", "family": "v4", "status": false,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("disabling the last v4 source: want 400, got %d (%s)", rec.Code, rec.Body.String())
	}

	rec = do(t, srv, cfg, http.MethodPut, "/api/settings/ip-pool/"+itoa(v4.ID), map[string]any{
		"name": "v4", "url": "https://v4.example.com/ip", "family": "v6",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("moving the last v4 source to v6: want 400, got %d (%s)", rec.Code, rec.Body.String())
	}

	rec = do(t, srv, cfg, http.MethodDelete, "/api/settings/ip-pool/"+itoa(v4.ID), nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("deleting the last v4 source: want 400, got %d (%s)", rec.Code, rec.Body.String())
	}

	// No enabled task of that record type, no family rule; the v6 source keeps
	// the pool from going empty.
	if err := srv.store.DB().Model(&model.DDNSTask{}).Where("id = ?", task.ID).Update("enabled", false).Error; err != nil {
		t.Fatalf("disable the task: %v", err)
	}
	rec = do(t, srv, cfg, http.MethodDelete, "/api/settings/ip-pool/"+itoa(v4.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("deleting the v4 source with no A task: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
}
