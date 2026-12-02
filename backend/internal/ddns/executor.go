// Package ddns implements the scheduling and execution of DDNS tasks.
package ddns

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"ddns-by-dnspod/internal/config"
	"ddns-by-dnspod/internal/dnspod"
	"ddns-by-dnspod/internal/ipdetect"
	"ddns-by-dnspod/internal/metrics"
	"ddns-by-dnspod/internal/model"
	"ddns-by-dnspod/internal/notifier"
	"ddns-by-dnspod/internal/notify"
	"ddns-by-dnspod/internal/store"
)

// Result is the outcome of a single host in a task run. Its fields match
// model.DDNSHistory: the same row is what the history stores.
//
// Result.Result is one of OK, FAIL or SKIP; keep that list in sync with the
// RunRecord.result enum in openapi.yml.
type Result struct {
	TaskID      uint    `json:"task_id"`
	Domain      string  `json:"domain"`
	Host        string  `json:"host"`
	RecordType  string  `json:"record_type"`
	RecordID    *uint64 `json:"record_id"`
	OldIP       string  `json:"old_ip"`
	NewIP       string  `json:"new_ip"`
	Result      string  `json:"result"`
	Message     string  `json:"message"`
	Changed     bool    `json:"changed"`
	DurationSec *int64  `json:"duration_sec"`

	// notify marks a row the task's run should announce. The decision is per
	// task - it opts in, a failure counts against its threshold - and the
	// sending happens once per task, so ten changed hosts are one message.
	notify bool
	// attempted separates "nothing was tried" (a cancelled run, or one still in
	// flight) from "tried and the address had not moved", which does update the
	// task's last run fields.
	attempted bool
}

// addressDetector is the part of ipdetect the executor needs.
//
// It is kept narrow so a test can stand in for the real thing and count how
// often a group probes, which is the whole point of running tasks in groups.
type addressDetector interface {
	Detect(ctx context.Context, family ipdetect.Family) (string, error)
}

// Executor runs DDNS tasks
//
// A single Executor instance is shared by the scheduler and the HTTP layer,
// so the in-flight guard below covers both cron triggered runs and manual ones.
type Executor struct {
	store    *store.Store
	detector addressDetector
	sender   *notifier.Sender
	dnspod   config.DNSPodConfig
	sched    config.SchedulerConfig
	cache    config.CacheConfig

	mu      sync.Mutex
	running map[uint]struct{}
}

// NewExecutor builds an executor
func NewExecutor(st *store.Store, det *ipdetect.Detector, snd *notifier.Sender, dnspodCfg config.DNSPodConfig, schedCfg config.SchedulerConfig, cacheCfg config.CacheConfig) *Executor {
	return &Executor{
		store:    st,
		detector: det,
		sender:   snd,
		dnspod:   dnspodCfg,
		sched:    schedCfg,
		cache:    cacheCfg,
		running:  make(map[uint]struct{}),
	}
}

// cacheTTL mirrors the lifetimes the HTTP layer gives its clients, so switching
// the read cache off in the configuration switches it off here too.
func (e *Executor) cacheTTL() dnspod.CacheTTL {
	if !e.cache.Enabled {
		return dnspod.CacheTTL{}
	}
	return dnspod.CacheTTL{
		Domains: time.Duration(e.cache.DomainsSec) * time.Second,
		Records: time.Duration(e.cache.RecordsSec) * time.Second,
		Lines:   time.Duration(e.cache.LinesSec) * time.Second,
	}
}

// tryStart marks a task as running. It reports false when a previous run of the
// same task is still in flight, which can happen when a manual trigger races a cron tick.
func (e *Executor) tryStart(id uint) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.running[id]; ok {
		return false
	}
	e.running[id] = struct{}{}
	return true
}

// finish releases the in-flight mark of a task
func (e *Executor) finish(id uint) {
	e.mu.Lock()
	delete(e.running, id)
	e.mu.Unlock()
}

// TaskRun is what one manual run answers: the task's aggregate state plus the
// per-host rows it produced.
type TaskRun struct {
	TaskID  uint      `json:"task_id"`
	Status  string    `json:"status"`
	Changed bool      `json:"changed"`
	Message string    `json:"message"`
	Records []*Result `json:"records"`
}

// Run executes a single task and folds its host rows into one answer.
func (e *Executor) Run(ctx context.Context, task *model.DDNSTask) *TaskRun {
	return summarizeTask(task, e.RunGroup(ctx, []*model.DDNSTask{task}))
}

// summarizeTask is the manual-run view of the same rows finalizeTask wrote.
func summarizeTask(task *model.DDNSTask, rows []*Result) *TaskRun {
	result := &TaskRun{TaskID: task.ID, Status: model.StatusSKIP, Records: rows}
	var attempted int
	for _, row := range rows {
		if row == nil || !row.attempted {
			continue
		}
		attempted++
		switch row.Result {
		case model.StatusFAIL:
			result.Status = model.StatusFAIL
			if result.Message == "" {
				result.Message = row.Message
			}
		case model.StatusOK:
			result.Changed = true
			if result.Status != model.StatusFAIL {
				result.Status = model.StatusOK
			}
		}
	}
	if attempted == 0 {
		result.Message = runEndedMessage
		return result
	}
	switch result.Status {
	case model.StatusFAIL:
		result.Message = fmt.Sprintf("%d of %d hosts failed: %s", countStatus(rows, model.StatusFAIL), attempted, result.Message)
	case model.StatusOK:
		result.Message = fmt.Sprintf("updated %d host(s)", countStatus(rows, model.StatusOK))
	default:
		result.Message = fmt.Sprintf("IP unchanged (%s)", task.CurrentIP)
	}
	return result
}

func countStatus(rows []*Result, status string) int {
	n := 0
	for _, row := range rows {
		if row != nil && row.Result == status {
			n++
		}
	}
	return n
}

// RunGroup executes every task that shares an account, a domain and an address
// family in one pass.
//
// This is what keeps a host with a dozen subdomains affordable: the public
// address is probed once instead of once per task, and the domain's records are
// listed once instead of once per host. What belongs to a single task stays per
// task - its status, history row, failure counter - while the announcement is
// made once for the pass (see notifyRun).
//
// Members are updated sequentially on purpose. They share one DNSPod client,
// and a parallel fan out would race that client's read cache, turning the
// single listing back into one call per record.
//
// What one pass changed is announced once, at the end (see notifyRun): a host
// whose address moved takes every record with it, and one alert per record is
// how a person learns to ignore alerts.
func (e *Executor) RunGroup(ctx context.Context, tasks []*model.DDNSTask) []*Result {
	results := e.runGroup(ctx, tasks)
	e.notifyRun(results)
	return results
}

// runGroup is RunGroup without the announcement, so that every exit path -
// including the ones that give up before touching a record - reports the same.
//
// One task now owns several hosts. The group still shares the account, the
// domain and the address family, so the address is detected once and the
// records are listed once per type and line; each task then walks its own hosts
// and updates its own state once, after the last one.
func (e *Executor) runGroup(ctx context.Context, tasks []*model.DDNSTask) []*Result {
	outcomes := make([][]*Result, len(tasks))
	finalized := make([]bool, len(tasks))
	var active []int

	for i, task := range tasks {
		if !e.tryStart(task.ID) {
			for _, host := range hostsOf(task) {
				outcomes[i] = append(outcomes[i], &Result{
					TaskID:     task.ID,
					Domain:     task.Domain,
					Host:       host,
					RecordType: task.RecordType,
					OldIP:      task.CurrentIP,
					Result:     model.StatusSKIP,
					Message:    "previous run still in flight, skipped",
				})
			}
			// Nothing to write: the run already in flight owns the task state.
			finalized[i] = true
			continue
		}
		active = append(active, i)
	}
	defer func() {
		for _, i := range active {
			e.finish(tasks[i].ID)
		}
	}()

	if len(active) == 0 {
		return flattenResults(outcomes)
	}

	// The group shares one account, so it is read and decrypted once.
	leader := tasks[active[0]]

	var account model.Account
	if err := e.store.DB().First(&account, leader.AccountID).Error; err != nil {
		e.failEach(outcomes, finalized, active, tasks, "", fmt.Sprintf("account not found (id=%d)", leader.AccountID))
		return flattenResults(outcomes)
	}

	secretKey, err := e.store.Encryptor().Decrypt(account.SecretKey)
	if err != nil {
		slog.Error("could not decrypt the account secret key", "domain", leader.Domain, "account", leader.AccountID, "error", err)
		e.failEach(outcomes, finalized, active, tasks, "", "the credentials of this account could not be read")
		return flattenResults(outcomes)
	}

	cli, err := dnspod.NewClientWithCache(account.SecretID, secretKey, e.dnspod.Endpoint, e.dnspod.Timeout, e.cacheTTL())
	if err != nil {
		slog.Error("could not create the DNSPod client", "domain", leader.Domain, "error", err)
		e.failEach(outcomes, finalized, active, tasks, "", "DNSPod could not be reached with this account")
		return flattenResults(outcomes)
	}

	// Pick the address family from the record type so an IPv4 never lands in an AAAA record
	family := ipdetect.FamilyOf(leader.RecordType)
	ip, err := e.detector.Detect(ctx, family)
	if err != nil {
		if ctx.Err() != nil {
			// The run gave up; the probe did not fail. Recorded as tasks that
			// were never reached, which write no history and send no alert.
			e.markUnreached(outcomes, tasks, "")
			return flattenResults(outcomes)
		}
		slog.Error("could not detect the public address", "domain", leader.Domain, "family", family, "error", err)
		e.failEach(outcomes, finalized, active, tasks, "", fmt.Sprintf("the public %s address could not be detected", family))
		return flattenResults(outcomes)
	}

	// The detected address belongs to this host, not to any one domain, so it is
	// tracked separately from the per-task history. It is recorded before the
	// DNS update: a failed update still leaves the egress address changed.
	if err := e.store.RecordPublicIPHistory(family.Key(), ip, time.Now()); err != nil {
		slog.Error("could not read the recorded public address", "family", family.Key(), "error", err)
		metrics.IncPublicIPChangeError()
	}

	stopped := false
	for _, members := range groupByRecordTypeAndLine(active, tasks) {
		if stopped {
			break
		}
		head := tasks[members[0]]
		page, err := cli.ListRecords(ctx, head.Domain, dnspod.RecordFilter{
			RecordType: head.RecordType,
			Line:       head.RecordLine,
		})
		if err != nil {
			if ctx.Err() != nil {
				// Not the API failing: this run gave up. The rest of the group is
				// in the same position, so it stops here and records nothing.
				e.markUnreached(outcomes, tasks, ip)
				return flattenResults(outcomes)
			}
			slog.Error("could not list the records", "domain", head.Domain, "error", err)
			for _, i := range members {
				e.failTask(outcomes, finalized, i, tasks[i], ip, "the records of this domain could not be listed")
			}
			continue
		}

		// Only the first record of a host is kept: DNSPod allows several records
		// with the same host, type and line, and a task has no way to tell which
		// one it owns. The extra ones keep their old value until they are
		// consolidated into a single record.
		records := make(map[string]dnspod.Record, len(page.Records))
		for _, r := range page.Records {
			if _, exists := records[r.SubDomain]; !exists {
				records[r.SubDomain] = r
			}
		}

		for _, i := range members {
			if ctx.Err() != nil {
				stopped = true
				break
			}
			task := tasks[i]
			hosts := hostsOf(task)
			for index, host := range hosts {
				if ctx.Err() != nil {
					// The remaining hosts of this task were not attempted; they
					// report that plainly and do not count as failures.
					for _, rest := range hosts[index:] {
						outcomes[i] = append(outcomes[i], e.untouched(task, rest, ip))
					}
					stopped = true
					break
				}
				rec, ok := records[host]
				if !ok {
					outcomes[i] = append(outcomes[i], failedResult(task, host, ip, "no matching record found, check the domain, host record and line"))
				} else {
					outcomes[i] = append(outcomes[i], e.applyHost(ctx, cli, task, host, ip, &rec))
				}
			}
			e.finalizeTask(task, outcomes[i], ip)
			finalized[i] = true
		}
	}

	if stopped {
		e.markUnreached(outcomes, tasks, ip)
	}
	return flattenResults(outcomes)
}

// hostsOf falls back to the apex for a legacy or hand-edited row with no
// hosts, so the task still runs instead of updating nothing.
func hostsOf(task *model.DDNSTask) []string {
	if len(task.Hosts) == 0 {
		return []string{"@"}
	}
	return task.Hosts
}

func flattenResults(outcomes [][]*Result) []*Result {
	var out []*Result
	for _, rows := range outcomes {
		out = append(out, rows...)
	}
	return out
}

// failEach records the same failure on every member of a group. It is used for
// the steps a group shares, where one failure means no member can go on.
func (e *Executor) failEach(outcomes [][]*Result, finalized []bool, members []int, tasks []*model.DDNSTask, ip, reason string) {
	for _, i := range members {
		e.failTask(outcomes, finalized, i, tasks[i], ip, reason)
	}
}

// failTask fills every host of one task with the same failure and writes the
// task state once.
func (e *Executor) failTask(outcomes [][]*Result, finalized []bool, i int, task *model.DDNSTask, ip, reason string) {
	if finalized[i] {
		return
	}
	for _, host := range hostsOf(task) {
		outcomes[i] = append(outcomes[i], failedResult(task, host, ip, reason))
	}
	e.finalizeTask(task, outcomes[i], ip)
	finalized[i] = true
}

// groupByRecordTypeAndLine buckets the members that can share one record listing.
// The order of the buckets follows the order of the members, so a run stays
// reproducible.
func groupByRecordTypeAndLine(members []int, tasks []*model.DDNSTask) [][]int {
	type key struct {
		recordType string
		line       string
	}

	buckets := make(map[key][]int)
	var order []key
	for _, i := range members {
		k := key{tasks[i].RecordType, tasks[i].RecordLine}
		if _, ok := buckets[k]; !ok {
			order = append(order, k)
		}
		buckets[k] = append(buckets[k], i)
	}

	out := make([][]int, 0, len(order))
	for _, k := range order {
		out = append(out, buckets[k])
	}
	return out
}

// applyHost compares one host's record against the detected address and updates
// it when they differ. Task state and history are written later, once per task.
//
// Key design: every run trusts the real record value on DNSPod instead of a local cache,
// so behaviour stays correct even if the local database is wiped or records are edited in the console.
// The old Python version relied on a local last_ip and misbehaved once that state was lost.
func (e *Executor) applyHost(ctx context.Context, cli *dnspod.Client, task *model.DDNSTask, host, ip string, rec *dnspod.Record) *Result {
	result := &Result{
		TaskID:     task.ID,
		Domain:     task.Domain,
		Host:       host,
		RecordType: task.RecordType,
		OldIP:      rec.Value,
		NewIP:      ip,
		RecordID:   &rec.RecordID,
		attempted:  true,
	}

	// IP unchanged: no history, so the table is not flooded
	if rec.Value == ip {
		result.Result = model.StatusSKIP
		result.Message = fmt.Sprintf("IP unchanged (%s)", ip)
		slog.Info("address unchanged", "task", task.ID, "name", host+"."+task.Domain, "address", ip)
		return result
	}

	// Compute how long the previous IP actually lived
	result.DurationSec = computeDuration(task)

	input := dnspod.ModifyRecordInput{
		SubDomain:  host,
		RecordType: task.RecordType,
		Line:       task.RecordLine,
		Value:      ip,
		// Keep the record status so a record paused in the console is not force-enabled
		Status: rec.Status,
	}
	// The task carries its own TTL, and every update is a chance to apply it,
	// so changing it takes effect on the next run rather than never. Zero or a
	// negative value leaves DNSPod's own value alone.
	if task.TTL > 0 {
		input.TTL = uint64(task.TTL)
	}

	if err := cli.ModifyRecord(ctx, task.Domain, rec.RecordID, input); err != nil {
		slog.Error("could not update the record", "task", task.ID, "name", host+"."+task.Domain, "error", err)
		result.Result = model.StatusFAIL
		result.Message = "the record could not be updated"
		return result
	}

	result.Result = model.StatusOK
	result.Changed = true
	result.Message = fmt.Sprintf("%s -> %s", rec.Value, ip)
	slog.Info("record updated", "task", task.ID, "name", host+"."+task.Domain, "from", rec.Value, "to", ip)
	return result
}

// runEndedMessage marks a host the run never reached. It is deliberately not a
// failure sentence: nothing was attempted, so nothing is known about it.
const runEndedMessage = "the run ended before this record was written"

// untouched records a host the run never reached, and records it nowhere else.
func (e *Executor) untouched(task *model.DDNSTask, host, ip string) *Result {
	return &Result{
		TaskID:     task.ID,
		Domain:     task.Domain,
		Host:       host,
		RecordType: task.RecordType,
		OldIP:      task.CurrentIP,
		NewIP:      ip,
		Result:     model.StatusSKIP,
		Message:    runEndedMessage,
	}
}

// failedResult is the per-host failure row. The task-level failure state is
// written once by finalizeTask.
func failedResult(task *model.DDNSTask, host, ip, reason string) *Result {
	return &Result{
		TaskID:     task.ID,
		Domain:     task.Domain,
		Host:       host,
		RecordType: task.RecordType,
		NewIP:      ip,
		Result:     model.StatusFAIL,
		Message:    reason,
		attempted:  true,
	}
}

// markUnreached answers for every task the run never got to: a run that ended
// early still reports on each of its hosts, and every one of those answers says
// plainly that nothing was attempted. A task that already has rows is left
// alone - it either ran or was already reported.
func (e *Executor) markUnreached(outcomes [][]*Result, tasks []*model.DDNSTask, ip string) {
	for i := range tasks {
		if len(outcomes[i]) > 0 {
			continue
		}
		for _, host := range hostsOf(tasks[i]) {
			outcomes[i] = append(outcomes[i], e.untouched(tasks[i], host, ip))
		}
	}
}

// finalizeTask writes the task's run state once, after every host has an
// answer: any failure makes the task failed and counts once against the alert
// threshold, no matter how many hosts failed.
func (e *Executor) finalizeTask(task *model.DDNSTask, rows []*Result, ip string) {
	var attempted, failed, changed []*Result
	for _, row := range rows {
		if row == nil || !row.attempted {
			continue
		}
		attempted = append(attempted, row)
		switch row.Result {
		case model.StatusFAIL:
			failed = append(failed, row)
		case model.StatusOK:
			changed = append(changed, row)
		}
	}
	if len(attempted) == 0 {
		return
	}

	now := time.Now()
	status := model.StatusSKIP
	message := fmt.Sprintf("IP unchanged (%s)", ip)
	failCount := 0

	if len(failed) > 0 {
		failCount = task.FailCount + 1
		status = model.StatusFAIL
		message = fmt.Sprintf("%d of %d hosts failed: %s", len(failed), len(attempted), failed[0].Message)
	} else if len(changed) > 0 {
		status = model.StatusOK
		message = fmt.Sprintf("updated %d host(s)", len(changed))
	}

	updates := map[string]interface{}{
		"last_run_at":  now,
		"last_status":  status,
		"last_message": message,
		"fail_count":   failCount,
	}
	// A partial success did move some records, so the detected address is the
	// task's current one even though the run is reported as failed.
	if len(failed) == 0 || len(changed) > 0 {
		updates["current_ip"] = ip
		if len(changed) > 0 || task.IPSince == nil {
			updates["ip_since"] = now
		}
	}
	if err := e.store.DB().Model(&model.DDNSTask{}).Where("id = ?", task.ID).Updates(updates).Error; err != nil {
		slog.Error("could not update the task state", "task", task.ID, "error", err)
	}

	// History is written per successful host, and for the failed hosts only on
	// the first failure: ongoing failure state lives in the task row.
	for _, row := range changed {
		e.writeHistory(task, row)
	}
	if failCount == 1 {
		for _, row := range failed {
			e.writeHistory(task, row)
		}
	}

	if len(failed) > 0 {
		slog.Error("task failed", "task", task.ID, "hosts", strings.Join(task.Hosts, ","), "reason", failed[0].Message)
		threshold := e.sched.FailThreshold
		if threshold <= 0 {
			threshold = 3
		}
		if failCount == 1 || failCount%threshold == 0 {
			for _, row := range attempted {
				row.notify = true
			}
		}
		return
	}

	if len(changed) > 0 && task.NotifyOnChange {
		for _, row := range changed {
			row.notify = true
		}
	}
}

// writeHistory appends a history row. SKIP is not recorded, to avoid flooding the table.
func (e *Executor) writeHistory(task *model.DDNSTask, r *Result) {
	entry := model.DDNSHistory{
		TaskID:      &task.ID,
		Domain:      r.Domain,
		Host:        r.Host,
		RecordType:  r.RecordType,
		RecordID:    r.RecordID,
		OldIP:       r.OldIP,
		NewIP:       r.NewIP,
		Result:      r.Result,
		Message:     r.Message,
		DurationSec: r.DurationSec,
	}
	if err := e.store.DB().Create(&entry).Error; err != nil {
		slog.Error("could not write the history", "task", task.ID, "error", err)
	}
}

// notifyBudget caps how long one run's announcements may take in total. Every
// send can block for the sender's HTTP timeout; without a ceiling, a pile of
// channels turns the end of a run into an unbounded wait.
const notifyBudget = 30 * time.Second

// notifyRun announces what one pass changed, one message per task.
//
// The decision to announce is per row (a task opts in, a failure counts against
// its threshold); the sending is per task, because an address change takes
// every record of that task with it and one alert per record trains people to
// ignore them. A task keeps its own bindings, so two tasks on the same domain
// may announce to different channels.
//
// A task with no bindings of its own announces through the deployment
// defaults, which is what makes "tell me about every change" one setting
// rather than one edit per task. The channels of one task are sent in
// parallel: a slow one otherwise spends the budget the others need.
func (e *Executor) notifyRun(results []*Result) {
	byTask := make(map[uint][]*Result)
	var taskIDs []uint
	for _, r := range results {
		if r == nil || !r.notify {
			continue
		}
		if _, seen := byTask[r.TaskID]; !seen {
			taskIDs = append(taskIDs, r.TaskID)
		}
		byTask[r.TaskID] = append(byTask[r.TaskID], r)
	}
	if len(taskIDs) == 0 {
		return
	}

	lists := make(map[uint]model.NotificationList, len(taskIDs))
	var tasks []model.DDNSTask
	if err := e.store.DB().Where("id IN ?", taskIDs).Find(&tasks).Error; err != nil {
		slog.Error("could not read the tasks to notify", "error", err)
		return
	}
	for _, task := range tasks {
		lists[task.ID] = task.Notifications
	}

	bindings, err := notify.Load(e.store.DB(), lists)
	if err != nil {
		slog.Error("could not resolve the notification channels", "error", err)
		return
	}
	// Read once for the whole pass: the defaults are the same for every task
	// that has none of its own.
	defaults, err := notify.LoadDefaults(e.store.DB())
	if err != nil {
		slog.Error("could not read the default notification bindings", "error", err)
	}

	deadline := time.Now().Add(notifyBudget)
	for _, taskID := range taskIDs {
		if time.Now().After(deadline) {
			// No delivery row is written for a task skipped here: the log's
			// silence means the message was never attempted. Bindings skipped
			// inside one task do get a SKIPPED row (notify.Deliver), which is
			// the difference between "reached too late" and "not reached".
			slog.Warn("the notification budget for this run ran out, skipping the remaining tasks",
				"task", taskID)
			break
		}
		msg, ok := buildRunMessage(byTask[taskID])
		if !ok {
			continue
		}
		effective := bindings[taskID]
		if len(effective) == 0 {
			effective = defaults
		}
		notify.Deliver(e.store.DB(), e.sender, model.NotifyOwnerTask, taskID, effective, msg, deadline)
	}
}

// buildRunMessage turns the rows a run wants to announce into one message.
//
// It answers false when no row asked to be announced, which is the ordinary
// case for a run where every record already pointed at the right address.
func buildRunMessage(results []*Result) (notifier.Message, bool) {
	var rows []*Result
	for _, r := range results {
		if r != nil && r.notify {
			rows = append(rows, r)
		}
	}
	if len(rows) == 0 {
		return notifier.Message{}, false
	}

	var changed, failed int
	lines := make([]string, 0, len(rows))
	records := make([]notifier.Record, 0, len(rows))
	for _, r := range rows {
		switch r.Result {
		case model.StatusFAIL:
			failed++
		case model.StatusOK:
			changed++
		}
		lines = append(lines, fmt.Sprintf("%s.%s (%s) %s", r.Host, r.Domain, r.RecordType, r.Message))
		// The notification context keeps SubDomain/Status: those are the
		// published template field names, and renaming them here would silently
		// break every template written against them.
		records = append(records, notifier.Record{
			SubDomain:  r.Host,
			RecordType: r.RecordType,
			OldIP:      r.OldIP,
			NewIP:      r.NewIP,
			Status:     r.Result,
			Message:    r.Message,
		})
	}

	// A run that failed anywhere reads as a failure: it is the half someone has
	// to act on, and the per-row statuses say which rows those were.
	status := model.StatusOK
	if failed > 0 {
		status = model.StatusFAIL
	}

	title := "DDNS update succeeded"
	switch {
	case len(rows) == 1 && failed == 1:
		title = "DDNS update failed"
	case len(rows) > 1 && failed == 0:
		title = fmt.Sprintf("DDNS update: %d records updated", changed)
	case len(rows) > 1 && changed == 0:
		title = fmt.Sprintf("DDNS update: %d records failed", failed)
	case len(rows) > 1:
		title = fmt.Sprintf("DDNS update: %d updated, %d failed", changed, failed)
	}

	// The scalar fields mirror the first row so a template written for a single
	// record still renders something true; Records carries all of them.
	first := rows[0]
	return notifier.Message{
		Title:      title,
		Content:    strings.Join(lines, "\n"),
		Status:     status,
		Event:      model.NotifyEventDDNS,
		Domain:     first.Domain,
		SubDomain:  first.Host,
		RecordType: first.RecordType,
		OldIP:      first.OldIP,
		NewIP:      first.NewIP,
		Time:       time.Now().Format("2006-01-02 15:04:05"),
		Records:    records,
	}, true
}

// computeDuration returns how many seconds the old IP lived, based on the task IP-since timestamp.
func computeDuration(task *model.DDNSTask) *int64 {
	if task.IPSince == nil {
		return nil
	}
	sec := int64(time.Since(*task.IPSince).Seconds())
	return &sec
}
