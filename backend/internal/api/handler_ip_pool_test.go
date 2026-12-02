package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"ddns-by-dnspod/internal/api/middleware"
	"ddns-by-dnspod/internal/config"
	"ddns-by-dnspod/internal/ipdetect"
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
	if got.ID == 0 || got.Name != "v4 plain" || got.Path != "data.ip" || !got.Enabled {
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

// A source created with enabled=false stays disabled. The model used to carry
// gorm:"default:true" here, which made GORM drop the zero value from the INSERT
// so the DB default won and the row came back enabled.
func TestCreateDisabledIPSourceStaysDisabled(t *testing.T) {
	srv, cfg := newTestServer(t)

	rec := do(t, srv, cfg, http.MethodPost, "/api/settings/ip-pool", map[string]any{
		"name": "v4", "url": "https://v4.example.com/ip", "family": "v4",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d (%s)", rec.Code, rec.Body.String())
	}

	rec = do(t, srv, cfg, http.MethodPost, "/api/settings/ip-pool", map[string]any{
		"name": "v4 spare", "url": "https://spare.example.com/ip", "family": "v4", "enabled": false,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	if got := decodeIPSource(t, rec.Body.Bytes()); got.Enabled {
		t.Fatalf("created source = %+v, want it disabled", got)
	}

	rec = do(t, srv, cfg, http.MethodGet, "/api/settings/ip-pool", nil)
	for _, source := range decodeIPSources(t, rec.Body.Bytes()) {
		if source.Name == "v4 spare" && source.Enabled {
			t.Fatalf("stored source = %+v, want it disabled", source)
		}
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
		"name": "v4", "url": "https://v4.example.com/ip", "family": "v4", "enabled": false,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	if running := srv.detector.Pool(); len(running.V4) != 0 {
		t.Fatalf("disabled source still in the detector: %+v", running)
	}

	// Switching off the last enabled one is refused, like deleting it.
	rec = do(t, srv, cfg, http.MethodPut, "/api/settings/ip-pool/"+itoa(id+1), map[string]any{
		"name": "v6", "url": "https://v6.example.com/ip", "family": "v6", "enabled": false,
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
		"name": "v4", "url": "https://v4.example.com/ip", "family": "v4", "enabled": false,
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

// The walk order is what the list and the detector both use; a reorder is one
// call and applies without a restart.
func TestReorderingIPPoolChangesWalkOrder(t *testing.T) {
	srv, cfg := newTestServer(t)

	var ids []uint
	for _, name := range []string{"first", "second", "third"} {
		rec := do(t, srv, cfg, http.MethodPost, "/api/settings/ip-pool", map[string]any{
			"name": name, "url": "https://" + name + ".example.com/ip", "family": "v4",
		})
		if rec.Code != http.StatusCreated {
			t.Fatalf("create %s: want 201, got %d (%s)", name, rec.Code, rec.Body.String())
		}
		ids = append(ids, decodeIPSource(t, rec.Body.Bytes()).ID)
	}

	want := []uint{ids[2], ids[0], ids[1]}
	rec := do(t, srv, cfg, http.MethodPost, "/api/settings/ip-pool/reorder", map[string]any{
		"ids": want,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("reorder: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}

	list := do(t, srv, cfg, http.MethodGet, "/api/settings/ip-pool?page_size=10", nil)
	got := decodeIPSources(t, list.Body.Bytes())
	if len(got) != 3 {
		t.Fatalf("sources = %+v, want three rows", got)
	}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("sources[%d] = %d, want %d (order %+v)", i, got[i].ID, id, got)
		}
	}
	pool := srv.detector.Pool()
	if len(pool.V4) != 3 || pool.V4[0].ID != ids[2] {
		t.Fatalf("detector order = %+v, want %d first", pool.V4, ids[2])
	}
}

// A family the defaults file covers may be emptied through the UI: the pool
// falls back to the default source instead of refusing the delete.
func TestDefaultPoolAllowsEmptyingTheTable(t *testing.T) {
	srv, cfg := newTestServer(t, func(c *config.Config) {
		c.IPDetect.Defaults = []ipdetect.DefaultSource{
			{URL: "https://default.example.com/ip", Family: model.IPFamilyV4},
		}
	})

	created := do(t, srv, cfg, http.MethodPost, "/api/settings/ip-pool", map[string]any{
		"name": "only", "url": "https://only.example.com/ip", "family": "v4",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create: want 201, got %d (%s)", created.Code, created.Body.String())
	}
	id := decodeIPSource(t, created.Body.Bytes()).ID

	rec := do(t, srv, cfg, http.MethodDelete, "/api/settings/ip-pool/"+itoa(id), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: want 200 with a default covering v4, got %d (%s)", rec.Code, rec.Body.String())
	}

	pool := srv.detector.Pool()
	if len(pool.V4) != 1 || pool.V4[0].URL != "https://default.example.com/ip" {
		t.Fatalf("detector pool = %+v, want the default source", pool.V4)
	}
}

// The test button probes the row once, answers the address, and records the
// outcome on the health columns.
func TestTestIPSourceProbesAndRecordsHealth(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"ip":"203.0.113.7"}}`))
	}))
	defer upstream.Close()

	srv, cfg := newTestServer(t)
	created := do(t, srv, cfg, http.MethodPost, "/api/settings/ip-pool", map[string]any{
		"name": "probe", "url": upstream.URL, "family": "v4", "path": "data.ip",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create: want 201, got %d (%s)", created.Code, created.Body.String())
	}
	id := decodeIPSource(t, created.Body.Bytes()).ID

	rec := do(t, srv, cfg, http.MethodPost, fmt.Sprintf("/api/settings/ip-pool/%d/test", id), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("probe: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var answer struct {
		Data struct {
			IP string `json:"ip"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
		t.Fatalf("decode answer: %v", err)
	}
	if answer.Data.IP != "203.0.113.7" {
		t.Fatalf("ip = %q, want 203.0.113.7", answer.Data.IP)
	}

	var row model.IPSource
	if err := srv.store.DB().First(&row, id).Error; err != nil {
		t.Fatalf("read the row: %v", err)
	}
	if row.LastSuccessAt == nil || row.FailCount != 0 || row.LastError != "" {
		t.Fatalf("health = %+v, want a recorded success", row)
	}
}

// The reorder payload is the whole walk order. A subset would leave the
// unnamed rows at their old positions, where they can collide with the new
// ones; a duplicate names one row twice.
func TestReorderingIPPoolRefusesAnIncompleteOrder(t *testing.T) {
	srv, cfg := newTestServer(t)

	var ids []uint
	for _, name := range []string{"first", "second"} {
		rec := do(t, srv, cfg, http.MethodPost, "/api/settings/ip-pool", map[string]any{
			"name": name, "url": "https://" + name + ".example.com/ip", "family": "v4",
		})
		if rec.Code != http.StatusCreated {
			t.Fatalf("create %s: want 201, got %d (%s)", name, rec.Code, rec.Body.String())
		}
		ids = append(ids, decodeIPSource(t, rec.Body.Bytes()).ID)
	}

	for name, order := range map[string][]uint{
		"partial":   {ids[0]},
		"duplicate": {ids[0], ids[0]},
	} {
		rec := do(t, srv, cfg, http.MethodPost, "/api/settings/ip-pool/reorder", map[string]any{
			"ids": order,
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: want 400, got %d (%s)", name, rec.Code, rec.Body.String())
		}
	}
}

// The probe context is detached from the request: a browser that goes away
// mid-probe must still produce a complete health record, not a half-written
// one blamed on "context canceled".
func TestTestIPSourceIgnoresAClientDisconnect(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("203.0.113.9"))
	}))
	defer upstream.Close()

	srv, cfg := newTestServer(t)
	created := do(t, srv, cfg, http.MethodPost, "/api/settings/ip-pool", map[string]any{
		"name": "detached", "url": upstream.URL, "family": "v4",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create: want 201, got %d (%s)", created.Code, created.Body.String())
	}
	id := decodeIPSource(t, created.Body.Bytes()).ID

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(middleware.MaxBody(middleware.DefaultMaxBody))
	srv.RegisterRoutes(router, *cfg)

	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/settings/ip-pool/%d/test", id), nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("probe: want 200 even after a client disconnect, got %d (%s)", rec.Code, rec.Body.String())
	}
	var row model.IPSource
	if err := srv.store.DB().First(&row, id).Error; err != nil {
		t.Fatalf("read the row: %v", err)
	}
	if row.LastSuccessAt == nil || row.FailCount != 0 || row.LastError != "" {
		t.Fatalf("health = %+v, want a recorded success", row)
	}
}
