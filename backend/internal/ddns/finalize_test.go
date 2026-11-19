package ddns

import (
	"testing"

	"ddns-by-dnspod/internal/config"
	"ddns-by-dnspod/internal/model"
	"ddns-by-dnspod/internal/store"
)

func seedTask(t *testing.T, st *store.Store) *model.DDNSTask {
	t.Helper()
	account := model.Account{Name: "acc", SecretID: "id", SecretKey: "key"}
	if err := st.DB().Create(&account).Error; err != nil {
		t.Fatalf("create account: %v", err)
	}
	task := &model.DDNSTask{
		AccountID:  account.ID,
		Domain:     "example.com",
		Hosts:      model.HostList{"@", "www"},
		RecordType: "A",
		RecordLine: "默认",
		CronExpr:   "*/5 * * * *",
	}
	if err := st.DB().Create(task).Error; err != nil {
		t.Fatalf("create task: %v", err)
	}
	return task
}

func historyCount(t *testing.T, st *store.Store) int64 {
	t.Helper()
	var count int64
	if err := st.DB().Model(&model.DDNSHistory{}).Count(&count).Error; err != nil {
		t.Fatalf("count history: %v", err)
	}
	return count
}

// One task, several hosts: the run is failed when any host fails, and the
// counter moves once per run, not once per host.
func TestFinalizeTaskCountsOneFailurePerRun(t *testing.T) {
	st := newTestStore(t)
	task := seedTask(t, st)
	e := &Executor{store: st, sched: config.SchedulerConfig{FailThreshold: 3}}

	rows := []*Result{
		{TaskID: task.ID, Domain: task.Domain, SubDomain: "@", Status: model.StatusOK, Changed: true, attempted: true},
		{TaskID: task.ID, Domain: task.Domain, SubDomain: "www", Status: model.StatusFAIL, Message: "no matching record", attempted: true},
	}
	e.finalizeTask(task, rows, "1.2.3.4")

	var stored model.DDNSTask
	if err := st.DB().First(&stored, task.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.LastStatus != model.StatusFAIL || stored.FailCount != 1 {
		t.Fatalf("status = %q fail_count = %d, want FAIL/1", stored.LastStatus, stored.FailCount)
	}
	// One host did change: the detected address is the task's current one even
	// though the run is reported as failed.
	if stored.CurrentIP != "1.2.3.4" {
		t.Fatalf("current_ip = %q, want 1.2.3.4", stored.CurrentIP)
	}
	if got := historyCount(t, st); got != 2 {
		t.Fatalf("history = %d, want the changed and the failed host", got)
	}
	if !rows[0].notify || !rows[1].notify {
		t.Fatal("the first failure must be announced")
	}

	// The next failure repeats the run-level count and adds no history.
	if err := st.DB().First(task, task.ID).Error; err != nil {
		t.Fatalf("reload between runs: %v", err)
	}
	e.finalizeTask(task, []*Result{
		{TaskID: task.ID, Domain: task.Domain, SubDomain: "www", Status: model.StatusFAIL, Message: "again", attempted: true},
	}, "1.2.3.4")
	if err := st.DB().First(&stored, task.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.FailCount != 2 {
		t.Fatalf("fail_count = %d, want 2", stored.FailCount)
	}
	if got := historyCount(t, st); got != 2 {
		t.Fatalf("history = %d, want no new rows on the second failure", got)
	}
}

// A task where nothing moved is skipped and resets the failure counter.
func TestFinalizeTaskTreatsAnUnchangedRunAsSkip(t *testing.T) {
	st := newTestStore(t)
	task := seedTask(t, st)
	task.FailCount = 2
	if err := st.DB().Save(task).Error; err != nil {
		t.Fatalf("seed fail count: %v", err)
	}
	e := &Executor{store: st, sched: config.SchedulerConfig{FailThreshold: 3}}

	e.finalizeTask(task, []*Result{
		{TaskID: task.ID, Domain: task.Domain, SubDomain: "@", Status: model.StatusSKIP, attempted: true},
		{TaskID: task.ID, Domain: task.Domain, SubDomain: "www", Status: model.StatusSKIP, attempted: true},
	}, "1.2.3.4")

	var stored model.DDNSTask
	if err := st.DB().First(&stored, task.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.LastStatus != model.StatusSKIP || stored.FailCount != 0 {
		t.Fatalf("status = %q fail_count = %d, want SKIP/0", stored.LastStatus, stored.FailCount)
	}
	if stored.CurrentIP != "1.2.3.4" || stored.IPSince == nil {
		t.Fatalf("current_ip = %q ip_since = %v, want the detected address recorded", stored.CurrentIP, stored.IPSince)
	}
	if got := historyCount(t, st); got != 0 {
		t.Fatalf("history = %d, want none for an unchanged run", got)
	}
}

// A cancelled run leaves rows the executor never reached; they are not
// failures and they are not announced.
func TestFinalizeTaskIgnoresUntouchedRows(t *testing.T) {
	st := newTestStore(t)
	task := seedTask(t, st)
	e := &Executor{store: st, sched: config.SchedulerConfig{FailThreshold: 3}}

	rows := []*Result{
		{TaskID: task.ID, Domain: task.Domain, SubDomain: "@", Status: model.StatusSKIP, Message: runEndedMessage},
		{TaskID: task.ID, Domain: task.Domain, SubDomain: "www", Status: model.StatusSKIP, Message: runEndedMessage},
	}
	e.finalizeTask(task, rows, "1.2.3.4")

	var stored model.DDNSTask
	if err := st.DB().First(&stored, task.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.LastStatus != "" || stored.FailCount != 0 {
		t.Fatalf("status = %q fail_count = %d, want untouched state", stored.LastStatus, stored.FailCount)
	}
	if rows[0].notify || rows[1].notify {
		t.Fatal("an untouched run must not be announced")
	}
}

func TestSummarizeTask(t *testing.T) {
	task := &model.DDNSTask{ID: 7, Domain: "example.com", Hosts: model.HostList{"@", "www"}}
	run := summarizeTask(task, []*Result{
		{Status: model.StatusOK, Changed: true, attempted: true},
		{Status: model.StatusFAIL, Message: "boom", attempted: true},
	})
	if run.Status != model.StatusFAIL || !run.Changed || run.TaskID != 7 {
		t.Fatalf("unexpected run: %+v", run)
	}
	if len(run.Records) != 2 {
		t.Fatalf("records = %d, want 2", len(run.Records))
	}
}
