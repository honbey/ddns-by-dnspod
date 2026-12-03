package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"ddns-by-dnspod/internal/model"
)

func taskPayload(overrides map[string]any) map[string]any {
	body := map[string]any{
		"account_id":       0, // default account
		"domain":           "example.com",
		"hosts":            []string{"ddns"},
		"record_type":      "A",
		"record_line":      "默认",
		"cron_expr":        "*/5 * * * *",
		"enabled":          true,
		"notify_on_change": true,
	}
	for k, v := range overrides {
		body[k] = v
	}
	return body
}

// A cron expression the scheduler cannot parse used to be stored silently, and
// the task then never ran because Reload dropped it. It must be rejected up front.
func TestCreateTaskRejectsInvalidCron(t *testing.T) {
	srv, cfg := newTestServer(t)
	newTestAccount(t, srv)

	rec := do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks", taskPayload(map[string]any{
		"cron_expr": "not a cron",
	}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d (%s)", rec.Code, rec.Body.String())
	}

	var left int64
	if err := srv.store.DB().Model(&model.DDNSTask{}).Count(&left).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if left != 0 {
		t.Fatalf("a rejected task must not be stored, got %d", left)
	}
}

func TestUpdateTaskRejectsInvalidCron(t *testing.T) {
	srv, cfg := newTestServer(t)
	task := newTestTask(t, srv)

	rec := do(t, srv, cfg, http.MethodPut, "/api/ddns/tasks/"+itoa(task.ID), taskPayload(map[string]any{
		"cron_expr": "not a cron",
	}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d (%s)", rec.Code, rec.Body.String())
	}
}

// Host names are stored in the change history, which the frontend renders as
// HTML, and they also land in the server log. Rejecting anything that is not a
// legitimate DNS name at the API boundary keeps both sinks inert, instead of
// trusting every consumer to escape.
func TestCreateTaskRejectsMalformedHostNames(t *testing.T) {
	cases := []struct {
		name  string
		field string
		value any
	}{
		{"script tag in domain", "domain", "<script>alert(1)</script>.com"},
		{"event handler in domain", "domain", "<img src=x onerror=alert(1)>.com"},
		{"newline in domain", "domain", "example\n.com"},
		{"space in domain", "domain", "exa mple.com"},
		{"script tag in host", "hosts", []string{"<script>alert(1)</script>"}},
		{"quote in host", "hosts", []string{`a"onmouseover="alert(1)`}},
		{"newline in host", "hosts", []string{"a\nb"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, cfg := newTestServer(t)
			newTestAccount(t, srv)

			rec := do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks", taskPayload(map[string]any{
				tc.field: tc.value,
			}))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("want 400, got %d (%s)", rec.Code, rec.Body.String())
			}

			// Nothing may be persisted, otherwise the payload still reaches the
			// history table and the log through the scheduler.
			var left int64
			if err := srv.store.DB().Model(&model.DDNSTask{}).Count(&left).Error; err != nil {
				t.Fatalf("count: %v", err)
			}
			if left != 0 {
				t.Fatalf("a rejected task must not be stored, got %d", left)
			}
		})
	}
}

// Updating must apply the same rules: a valid task is not a way to smuggle a
// payload past the create-time check.
func TestUpdateTaskRejectsMalformedHostNames(t *testing.T) {
	srv, cfg := newTestServer(t)
	task := newTestTask(t, srv)

	rec := do(t, srv, cfg, http.MethodPut, "/api/ddns/tasks/"+itoa(task.ID), taskPayload(map[string]any{
		"domain": "<script>alert(1)</script>.com",
	}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d (%s)", rec.Code, rec.Body.String())
	}

	var stored model.DDNSTask
	if err := srv.store.DB().First(&stored, task.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.Domain != task.Domain {
		t.Fatalf("domain = %q, the original %q must survive a rejected update", stored.Domain, task.Domain)
	}
}

// The stored row is where the truth lives; echoing the request input would hide
// whatever the scheduler wrote concurrently, so the response is read back.
func TestUpdateTaskReturnsTheFreshRow(t *testing.T) {
	srv, cfg := newTestServer(t)
	task := newTestTask(t, srv)

	rec := do(t, srv, cfg, http.MethodPut, "/api/ddns/tasks/"+itoa(task.ID), taskPayload(map[string]any{
		"domain": "changed.example.com",
	}))
	if rec.Code != http.StatusOK {
		t.Fatalf("update: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}

	var updated struct {
		Data model.DDNSTask `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if updated.Data.Domain != "changed.example.com" {
		t.Fatalf("domain = %q, want changed.example.com", updated.Data.Domain)
	}
}

// A task owns every host in its list, so a create stores the whole set once.
func TestCreateTaskStoresEveryHost(t *testing.T) {
	srv, cfg := newTestServer(t)
	newTestAccount(t, srv)

	rec := do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks", taskPayload(map[string]any{
		"hosts": []string{"@", "www", "git"},
	}))
	if rec.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d (%s)", rec.Code, rec.Body.String())
	}

	var stored model.DDNSTask
	if err := srv.store.DB().First(&stored).Error; err != nil {
		t.Fatalf("load the created task: %v", err)
	}
	if len(stored.Hosts) != 3 || stored.Hosts[0] != "@" || stored.Hosts[2] != "git" {
		t.Fatalf("hosts = %v, want @, www, git", stored.Hosts)
	}
}

// The apex is still spelled @ in the stored row, whichever way the form sends
// an empty host.
func TestCreateTaskTreatsAnEmptyHostAsTheApex(t *testing.T) {
	srv, cfg := newTestServer(t)
	newTestAccount(t, srv)

	rec := do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks", taskPayload(map[string]any{
		"hosts": []string{""},
	}))
	if rec.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d (%s)", rec.Code, rec.Body.String())
	}

	var stored model.DDNSTask
	if err := srv.store.DB().First(&stored).Error; err != nil {
		t.Fatalf("load the created task: %v", err)
	}
	if len(stored.Hosts) != 1 || stored.Hosts[0] != "@" {
		t.Fatalf("hosts = %v, want @", stored.Hosts)
	}
}

// to hand a negative one to DNSPod.
func TestCreateTaskRefusesANonPositiveTTL(t *testing.T) {
	srv, cfg := newTestServer(t)

	created := do(t, srv, cfg, http.MethodPost, "/api/accounts", map[string]any{
		"name": "a", "secret_id": "id", "secret_key": "key",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create account: want 201, got %d (%s)", created.Code, created.Body.String())
	}
	var account struct {
		Data model.Account `json:"data"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &account); err != nil {
		t.Fatalf("decode: %v", err)
	}

	// A distinct host per case: the same host twice is now a duplicate, and
	// this test is about TTL defaults, not about the conflict response.
	for i, ttl := range []int{-5, 0} {
		rec := do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks", map[string]any{
			"account_id": account.Data.ID,
			"domain":     "example.com",
			"hosts":      []string{"ttl" + itoa(uint(i))},
			"ttl":        ttl,
		})
		if rec.Code != http.StatusCreated {
			t.Fatalf("create with ttl %d: want 201, got %d (%s)", ttl, rec.Code, rec.Body.String())
		}
		var body struct {
			Data model.DDNSTask `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if body.Data.TTL != 600 {
			t.Fatalf("ttl %d stored as %d, want the default 600", ttl, body.Data.TTL)
		}
	}
}

// A different schedule is still the same host. Without this, clicking save
// twice with a new interval would leave two executors fighting over one record.
func TestCreateTaskRejectsADuplicateWithADifferentSchedule(t *testing.T) {
	srv, cfg := newTestServer(t)
	newTestAccount(t, srv)

	first := do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks", taskPayload(nil))
	if first.Code != http.StatusCreated {
		t.Fatalf("first create: want 201, got %d (%s)", first.Code, first.Body.String())
	}
	second := do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks", taskPayload(map[string]any{
		"cron_expr": "*/10 * * * *",
	}))
	if second.Code != http.StatusConflict {
		t.Fatalf("duplicate with another cron: want 409, got %d (%s)", second.Code, second.Body.String())
	}
	// The UI keys on this code to pick a translated sentence. Without it, a
	// Chinese page would print the server's English wording.
	var conflict struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(second.Body.Bytes(), &conflict); err != nil {
		t.Fatalf("decode conflict: %v", err)
	}
	if conflict.Code != CodeDuplicateTask {
		t.Fatalf("conflict code = %q, want %q", conflict.Code, CodeDuplicateTask)
	}

	var count int64
	if err := srv.store.DB().Model(&model.DDNSTask{}).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("duplicate was stored, got %d rows", count)
	}
}

// The dedup key is the host identity, not the whole row: an empty host and @
// are one host, while a different line or address family is a different record.
func TestCreateTaskDuplicateKeyBoundaries(t *testing.T) {
	srv, cfg := newTestServer(t)
	newTestAccount(t, srv)

	create := func(overrides map[string]any) int {
		return do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks", taskPayload(overrides)).Code
	}
	if got := create(map[string]any{"hosts": []string{""}}); got != http.StatusCreated {
		t.Fatalf("empty host: want 201, got %d", got)
	}
	if got := create(map[string]any{"hosts": []string{"@"}}); got != http.StatusConflict {
		t.Fatalf("apex after empty host: want 409, got %d", got)
	}
	if got := create(map[string]any{"record_line": "电信"}); got != http.StatusCreated {
		t.Fatalf("another line: want 201, got %d", got)
	}
	if got := create(map[string]any{"record_type": "AAAA"}); got != http.StatusCreated {
		t.Fatalf("another address family: want 201, got %d", got)
	}
}

// One overlapping host is enough to refuse the whole set: two tasks walking the
// same record would fight over it.
func TestCreateTaskRejectsAnyOverlappingHost(t *testing.T) {
	srv, cfg := newTestServer(t)
	newTestAccount(t, srv)

	first := do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks", taskPayload(map[string]any{
		"hosts": []string{"b", "c"},
	}))
	if first.Code != http.StatusCreated {
		t.Fatalf("first task: want 201, got %d (%s)", first.Code, first.Body.String())
	}
	overlap := do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks", taskPayload(map[string]any{
		"hosts": []string{"d", "c"},
	}))
	if overlap.Code != http.StatusConflict {
		t.Fatalf("overlapping host: want 409, got %d (%s)", overlap.Code, overlap.Body.String())
	}
	disjoint := do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks", taskPayload(map[string]any{
		"hosts": []string{"d", "e"},
	}))
	if disjoint.Code != http.StatusCreated {
		t.Fatalf("disjoint hosts: want 201, got %d (%s)", disjoint.Code, disjoint.Body.String())
	}
}

func TestUpdateTaskRejectsADuplicateButAcceptsItself(t *testing.T) {
	srv, cfg := newTestServer(t)
	newTestAccount(t, srv)

	created := do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks", taskPayload(map[string]any{
		"hosts": []string{"b"},
	}))
	if created.Code != http.StatusCreated {
		t.Fatalf("create b: want 201, got %d (%s)", created.Code, created.Body.String())
	}
	var body struct {
		Data model.DDNSTask `json:"data"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	path := "/api/ddns/tasks/" + itoa(body.Data.ID)

	if got := do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks", taskPayload(nil)).Code; got != http.StatusCreated {
		t.Fatalf("create ddns: want 201, got %d", got)
	}

	self := do(t, srv, cfg, http.MethodPut, path, taskPayload(map[string]any{
		"hosts": []string{"b"}, "cron_expr": "*/10 * * * *",
	}))
	if self.Code != http.StatusOK {
		t.Fatalf("updating only the schedule: want 200, got %d (%s)", self.Code, self.Body.String())
	}

	collision := do(t, srv, cfg, http.MethodPut, path, taskPayload(nil))
	if collision.Code != http.StatusConflict {
		t.Fatalf("renaming onto another task: want 409, got %d (%s)", collision.Code, collision.Body.String())
	}
}

// The old batch endpoint is gone; a whole host set is now one task.
func TestTaskBatchEndpointIsGone(t *testing.T) {
	srv, cfg := newTestServer(t)
	newTestAccount(t, srv)

	rec := do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks/batch", map[string]any{
		"domain":      "example.com",
		"sub_domains": []string{"a", "b"},
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("batch endpoint: want 404, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestCreateTaskRefusesAnUnusableHostList(t *testing.T) {
	srv, cfg := newTestServer(t)
	newTestAccount(t, srv)

	many := make([]string, 101)
	for i := range many {
		many[i] = "h" + itoa(uint(i))
	}
	cases := []struct {
		name string
		body map[string]any
	}{
		{name: "no hosts", body: taskPayload(map[string]any{"hosts": []string{}})},
		{name: "too many", body: taskPayload(map[string]any{"hosts": many})},
		{name: "malformed", body: taskPayload(map[string]any{"hosts": []string{"a b"}})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, srv, cfg, http.MethodPost, "/api/ddns/tasks", tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("want 400, got %d (%s)", rec.Code, rec.Body.String())
			}
		})
	}

	var count int64
	if err := srv.store.DB().Model(&model.DDNSTask{}).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Fatalf("a rejected task stored %d rows", count)
	}
}
