package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"

	"ddns-by-dnspod/internal/api/middleware"
	"ddns-by-dnspod/internal/dnspod"
	"ddns-by-dnspod/internal/model"
	"ddns-by-dnspod/internal/notify"
)

// taskInput is the payload for creating or updating a task.
// Enabled and NotifyOnChange are pointers to tell "not sent" apart from an explicit false.
type taskInput struct {
	AccountID      uint                  `json:"account_id"`
	Domain         string                `json:"domain"`
	Hosts          []string              `json:"hosts"`
	RecordType     string                `json:"record_type"`
	RecordLine     string                `json:"record_line"`
	TTL            int                   `json:"ttl"`
	Enabled        *bool                 `json:"enabled"`
	CronExpr       string                `json:"cron_expr"`
	NotifyOnChange *bool                 `json:"notify_on_change"`
	Notifications  []notify.BindingInput `json:"notifications"`
}

// taskView is the row plus the notification bindings the SPA edits.
type taskView struct {
	model.DDNSTask
	Notifications []bindingView `json:"notifications"`
}

// importInput is the payload for importing tasks from a record group
type importInput struct {
	GroupID    uint64 `json:"group_id"`
	AccountID  uint   `json:"account_id"`
	RecordType string `json:"record_type"`
	CronExpr   string `json:"cron_expr"`
	Enabled    *bool  `json:"enabled"`
}

// importResult reports what one import did
type importResult struct {
	CreatedHosts int    `json:"created_hosts"`
	SkippedHosts int    `json:"skipped_hosts"`
	TaskIDs      []uint `json:"task_ids"`
}

// hostsConflict reports whether another task already owns one of these hosts.
//
// The schedule, TTL and enabled flag are deliberately absent: changing how
// often, how long or whether a host is checked does not make it a second host.
// The account and the line are present because one account owns its own copy
// of a zone, and a line is a separate DNS record on that host.
// Pass the transaction's handle so a concurrent write is seen, and excludeID so
// an update does not collide with itself.
func hostsConflict(db *gorm.DB, task *model.DDNSTask, excludeID uint) (bool, error) {
	var rows []model.DDNSTask
	query := db.Select("id", "hosts").Where(
		"account_id = ? AND domain = ? AND record_type = ? AND record_line = ?",
		task.AccountID, task.Domain, task.RecordType, task.RecordLine,
	)
	if excludeID != 0 {
		query = query.Where("id <> ?", excludeID)
	}
	if err := query.Find(&rows).Error; err != nil {
		return false, err
	}

	mine := make(map[string]bool, len(task.Hosts))
	for _, host := range task.Hosts {
		mine[host] = true
	}
	for _, row := range rows {
		for _, host := range row.Hosts {
			if mine[host] {
				return true, nil
			}
		}
	}
	return false, nil
}

// tasksForDomain reads the tasks that may compete for a host, once, for an
// import that would otherwise ask per record.
func tasksForDomain(db *gorm.DB, accountID uint, domain, recordType string) ([]model.DDNSTask, error) {
	var rows []model.DDNSTask
	if err := db.Select("id", "hosts", "record_line").
		Where("account_id = ? AND domain = ? AND record_type = ?", accountID, domain, recordType).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// errDuplicateTask lets a transaction abort on a collision without turning it
// into a 500. The check is best effort only: there is no unique index on the
// table, so two concurrent writers can both read an empty set, and SQLite may
// answer the loser with a busy error rather than a duplicate. A unique index
// would close that window, but it needs a cleanup migration for existing
// duplicate rows first.
var errDuplicateTask = errors.New("duplicate task")

// errTaskMissing lets the delete transaction tell a missing row from a failed
// write, so the handler can answer 404 without treating it as a server error.
var errTaskMissing = errors.New("task missing")

// duplicateTask refuses a second row for the same host. The code, not the
// wording, is what lets the UI show the sentence in the reader's language.
func duplicateTask(c *gin.Context) {
	failWithCode(c, http.StatusConflict, CodeDuplicateTask, "a task for this host already exists")
}

// importTasksFromGroup turns every address record of one group into a DDNS task.
//
// Only A and AAAA records can be kept up to date, so other types are ignored.
// A host that already has a task is skipped rather than duplicated, which makes
// a repeated import a no-op instead of a pile of duplicate tasks.
//
// Imported tasks are disabled by default: the point is to let the operator look
// at what would be managed, run one by hand and confirm it reports SKIP, before
// handing the records over.
func (s *Server) importTasksFromGroup(c *gin.Context) {
	domain := c.Param("domain")
	if err := model.ValidateDomain(domain); err != nil {
		badRequest(c, err.Error())
		return
	}

	var input importInput
	if !bindJSON(c, &input) {
		return
	}

	recordType := input.RecordType
	if recordType == "" {
		recordType = "A"
	}
	if recordType != "A" && recordType != "AAAA" {
		badRequest(c, "record_type must be A or AAAA")
		return
	}

	accountID, valid := parseAccountID(c)
	if !valid {
		return
	}
	// The import dialog sends its choice in the body, not the query. A key-bound
	// call still cannot choose: parseAccountID pinned it to the key's account.
	if _, keyed := middleware.APIKeyFrom(c); !keyed && input.AccountID > 0 {
		accountID = input.AccountID
	}
	account, err := s.resolveAccount(accountID)
	if err != nil {
		badRequest(c, err.Error())
		return
	}
	// parseAccountID already pins the account to the key that authenticated the
	// call, so resolveAccount cannot hand back a different one
	cli, err := s.clientFor(account.ID)
	if err != nil {
		credentialError(c, err)
		return
	}

	page, err := cli.ListRecords(c.Request.Context(), domain, dnspod.RecordFilter{
		RecordType: recordType,
		GroupID:    input.GroupID,
	})
	if err != nil {
		upstreamError(c, err)
		return
	}

	cronExpr := input.CronExpr
	if cronExpr == "" {
		cronExpr = defaultCronExpr("")
	}
	if _, err := cron.ParseStandard(cronExpr); err != nil {
		badRequest(c, "invalid cron expression")
		return
	}

	// The whole group is capped like every other batch call: each task is a row,
	// and an unbounded listing would turn one request into minutes of writes.
	// The caller cannot know this size in advance - the group listing carries no
	// record count - so the refusal is the only place it can be said, and it says
	// what to do about it.
	if !batchSizeOK(c, len(page.Records), "narrow the group") {
		return
	}

	enabled := false
	if input.Enabled != nil {
		enabled = *input.Enabled
	}

	// One task per record line, carrying every host on that line. A line that
	// already has a task is skipped whole: splitting a line across two tasks
	// would make the same host editable from two places.
	lines := make([]string, 0)
	byLine := make(map[string][]dnspod.Record)
	for _, r := range page.Records {
		if r.RecordType != recordType {
			continue
		}
		line := defaultLine(r.Line)
		if _, seen := byLine[line]; !seen {
			lines = append(lines, line)
		}
		byLine[line] = append(byLine[line], r)
	}

	result := importResult{TaskIDs: []uint{}}
	if err := s.store.DB().Transaction(func(tx *gorm.DB) error {
		existing, err := tasksForDomain(tx, account.ID, domain, recordType)
		if err != nil {
			return err
		}
		taken := make(map[string]bool, len(existing))
		for _, task := range existing {
			taken[task.RecordLine] = true
		}

		for _, line := range lines {
			records := byLine[line]
			if taken[line] {
				result.SkippedHosts += len(records)
				continue
			}

			hosts := make(model.HostList, 0, len(records))
			seen := make(map[string]bool, len(records))
			for _, r := range records {
				host := normalizeSubDomain(strings.TrimSpace(r.SubDomain))
				// Values read back from DNSPod are held to the same rule as typed
				// ones: they reach the change history and the log, which is exactly
				// what the restriction exists to protect.
				if err := model.ValidateSubDomain(host); err != nil || seen[host] {
					result.SkippedHosts++
					continue
				}
				seen[host] = true
				hosts = append(hosts, host)
			}
			if len(hosts) == 0 {
				continue
			}

			ttl := int(records[0].TTL)
			if ttl <= 0 {
				ttl = 600
			}
			// Only claim an address when every record on the line agrees: the
			// column describes the task, and a split value would be a guess.
			currentIP := records[0].Value
			for _, r := range records[1:] {
				if r.Value != currentIP {
					currentIP = ""
					break
				}
			}

			task := model.DDNSTask{
				AccountID:      account.ID,
				Domain:         domain,
				Hosts:          hosts,
				RecordType:     recordType,
				RecordLine:     line,
				TTL:            ttl,
				Enabled:        enabled,
				CronExpr:       cronExpr,
				CurrentIP:      currentIP,
				NotifyOnChange: true,
			}
			if err := tx.Create(&task).Error; err != nil {
				return err
			}
			taken[line] = true
			result.CreatedHosts += len(hosts)
			result.TaskIDs = append(result.TaskIDs, task.ID)
		}
		return nil
	}); err != nil {
		serverError(c, err)
		return
	}

	if err := s.scheduler.Reload(); err != nil {
		slog.Error("could not reload the scheduler after the import", "rid", middleware.RequestIDFrom(c), "error", err)
	}

	slog.Info("tasks imported from a group", "domain", domain,
		"created_hosts", result.CreatedHosts, "skipped_hosts", result.SkippedHosts,
		"caller", middleware.CurrentUser(c), "rid", middleware.RequestIDFrom(c))
	ok(c, result)
}

// listTasks lists tasks together with their account info.
//
// status narrows the list to one outcome, which is how the dashboard counts the
// failing ones without reading every task that exists.
func (s *Server) listTasks(c *gin.Context) {
	params := parsePageParams(c)

	q := s.store.DB().Model(&model.DDNSTask{})
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		q = q.Where("last_status = ?", strings.ToUpper(status))
	}

	var total int64
	// Counted on a session of its own: the chain is reused for the page below,
	// and a query built on the same statement would carry the count's state over.
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		serverError(c, err)
		return
	}

	var tasks []model.DDNSTask
	err := q.Preload("Account").Order("id").
		Offset(params.offset()).
		Limit(params.PageSize).
		Find(&tasks).Error
	if err != nil {
		serverError(c, err)
		return
	}
	views, err := s.taskViews(tasks)
	if err != nil {
		serverError(c, err)
		return
	}
	paged(c, views, total, params)
}

// taskViews resolves the notifications of a page in one query, so the list
// stays one query per table rather than one per row.
func (s *Server) taskViews(tasks []model.DDNSTask) ([]taskView, error) {
	lists := make(map[uint]model.NotificationList, len(tasks))
	for _, task := range tasks {
		lists[task.ID] = task.Notifications
	}
	bindings, err := loadBindingViews(s.store.DB(), lists)
	if err != nil {
		return nil, err
	}
	views := make([]taskView, 0, len(tasks))
	for _, task := range tasks {
		rows := bindings[task.ID]
		if rows == nil {
			rows = []bindingView{}
		}
		views = append(views, taskView{DDNSTask: task, Notifications: rows})
	}
	return views, nil
}

func (s *Server) taskView(task *model.DDNSTask) (taskView, error) {
	views, err := s.taskViews([]model.DDNSTask{*task})
	if err != nil {
		return taskView{}, err
	}
	return views[0], nil
}

// getTask returns a single task
func (s *Server) getTask(c *gin.Context) {
	id := parseID(c)
	if id == 0 {
		return
	}
	var task model.DDNSTask
	if err := s.store.DB().Preload("Account").First(&task, id).Error; err != nil {
		notFound(c, "task not found")
		return
	}
	view, err := s.taskView(&task)
	if err != nil {
		serverError(c, err)
		return
	}
	ok(c, view)
}

// createTask creates a task
func (s *Server) createTask(c *gin.Context) {
	var input taskInput
	if !bindJSON(c, &input) {
		return
	}
	if input.Domain == "" {
		badRequest(c, "domain is required")
		return
	}
	if err := model.ValidateDomain(input.Domain); err != nil {
		badRequest(c, err.Error())
		return
	}
	// Normalised first: an empty host means the apex, which is exactly what the
	// form offers, and "@" passes the validator - whose real job is keeping a
	// name that could forge a log line out of the log and the history.
	hosts, err := normalizeHosts(input.Hosts)
	if err != nil {
		badRequest(c, err.Error())
		return
	}
	// Refused at creation rather than at run time: the address family is derived
	// from the record type, so any other type would end up with an IP written
	// into it by the executor
	recordType, err := normalizeRecordType(input.RecordType)
	if err != nil {
		badRequest(c, err.Error())
		return
	}

	// Fall back to the default account when none is given
	account, err := s.resolveAccount(input.AccountID)
	if err != nil {
		badRequest(c, err.Error())
		return
	}

	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	notifyOnChange := true
	if input.NotifyOnChange != nil {
		notifyOnChange = *input.NotifyOnChange
	}

	task := model.DDNSTask{
		AccountID:      account.ID,
		Domain:         input.Domain,
		Hosts:          hosts,
		RecordType:     recordType,
		RecordLine:     defaultLine(input.RecordLine),
		TTL:            input.TTL,
		Enabled:        enabled,
		CronExpr:       defaultCronExpr(input.CronExpr),
		NotifyOnChange: notifyOnChange,
	}
	// Same rule as the import path and the update below: a TTL that is not a
	// positive number means "not specified", never a value to hand DNSPod.
	if task.TTL <= 0 {
		task.TTL = 600
	}
	// Refused here rather than at reload time: an expression the scheduler cannot
	// parse would otherwise be accepted and then silently never run.
	if _, err := cron.ParseStandard(task.CronExpr); err != nil {
		badRequest(c, "invalid cron expression")
		return
	}
	bindings, err := notify.Resolve(s.store.DB(), model.NotifyOwnerTask, input.Notifications)
	if err != nil {
		badRequest(c, err.Error())
		return
	}
	task.Notifications = bindings

	err = s.store.DB().Transaction(func(tx *gorm.DB) error {
		duplicate, err := hostsConflict(tx, &task, 0)
		if err != nil {
			return err
		}
		if duplicate {
			return errDuplicateTask
		}
		return tx.Create(&task).Error
	})
	if errors.Is(err, errDuplicateTask) {
		duplicateTask(c)
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}

	if err := s.scheduler.Reload(); err != nil {
		slog.Error("could not reload the scheduler after creating the task", "rid", middleware.RequestIDFrom(c), "error", err)
	}

	slog.Info("task created", "task", task.ID, "name", strings.Join(task.Hosts, ",")+"."+task.Domain,
		"caller", middleware.CurrentUser(c), "rid", middleware.RequestIDFrom(c))
	view, err := s.taskView(&task)
	if err != nil {
		serverError(c, err)
		return
	}
	created(c, view)
}

// updateTask updates a task
func (s *Server) updateTask(c *gin.Context) {
	id := parseID(c)
	if id == 0 {
		return
	}

	var task model.DDNSTask
	if err := s.store.DB().First(&task, id).Error; err != nil {
		notFound(c, "task not found")
		return
	}

	var input taskInput
	if !bindJSON(c, &input) {
		return
	}

	// Moving a task to another account is checked here like it is on create:
	// writing the id straight through would leave the task pointing at a row
	// that does not exist, which the scheduler then fails forever.
	if input.AccountID > 0 && input.AccountID != task.AccountID {
		if err := s.store.DB().First(&model.Account{}, input.AccountID).Error; err != nil {
			badRequest(c, "account not found")
			return
		}
		task.AccountID = input.AccountID
	}
	if input.Domain != "" {
		if err := model.ValidateDomain(input.Domain); err != nil {
			badRequest(c, err.Error())
			return
		}
		task.Domain = input.Domain
	}
	if input.Hosts != nil {
		hosts, err := normalizeHosts(input.Hosts)
		if err != nil {
			badRequest(c, err.Error())
			return
		}
		task.Hosts = hosts
	}
	if input.RecordType != "" {
		recordType, err := normalizeRecordType(input.RecordType)
		if err != nil {
			badRequest(c, err.Error())
			return
		}
		task.RecordType = recordType
	}
	if input.RecordLine != "" {
		task.RecordLine = input.RecordLine
	}
	if input.TTL > 0 {
		task.TTL = input.TTL
	}
	if input.Enabled != nil {
		task.Enabled = *input.Enabled
	}
	if input.CronExpr != "" {
		task.CronExpr = input.CronExpr
	}
	if input.NotifyOnChange != nil {
		task.NotifyOnChange = *input.NotifyOnChange
	}
	// Refused here rather than at reload time, same reasoning as on create
	if _, err := cron.ParseStandard(task.CronExpr); err != nil {
		badRequest(c, "invalid cron expression")
		return
	}

	var bindings model.NotificationList
	if input.Notifications != nil {
		var err error
		bindings, err = notify.Resolve(s.store.DB(), model.NotifyOwnerTask, input.Notifications)
		if err != nil {
			badRequest(c, err.Error())
			return
		}
	}

	// Only user-editable columns are written. The scheduler and executor concurrently update
	// runtime fields such as last_run_at / fail_count / current_ip, which a full Save would overwrite.
	err := s.store.DB().Transaction(func(tx *gorm.DB) error {
		duplicate, err := hostsConflict(tx, &task, task.ID)
		if err != nil {
			return err
		}
		if duplicate {
			return errDuplicateTask
		}
		updates := map[string]interface{}{
			"account_id":       task.AccountID,
			"domain":           task.Domain,
			"hosts":            task.Hosts,
			"record_type":      task.RecordType,
			"record_line":      task.RecordLine,
			"ttl":              task.TTL,
			"enabled":          task.Enabled,
			"cron_expr":        task.CronExpr,
			"notify_on_change": task.NotifyOnChange,
		}
		if input.Notifications != nil {
			updates["notifications"] = bindings
		}
		return tx.Model(&model.DDNSTask{}).Where("id = ?", task.ID).Updates(updates).Error
	})
	if errors.Is(err, errDuplicateTask) {
		duplicateTask(c)
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}

	if err := s.scheduler.Reload(); err != nil {
		slog.Error("could not reload the scheduler after updating the task", "rid", middleware.RequestIDFrom(c), "error", err)
	}

	// Read the row back: the runtime columns are written by the scheduler and the
	// executor in parallel, so echoing the struct we started from reports stale values.
	var updated model.DDNSTask
	if err := s.store.DB().Preload("Account").First(&updated, task.ID).Error; err != nil {
		serverError(c, err)
		return
	}
	view, err := s.taskView(&updated)
	if err != nil {
		serverError(c, err)
		return
	}
	ok(c, view)
}

// deleteTask deletes a task
func (s *Server) deleteTask(c *gin.Context) {
	id := parseID(c)
	if id == 0 {
		return
	}

	err := s.store.DB().Transaction(func(tx *gorm.DB) error {
		result := tx.Delete(&model.DDNSTask{}, id)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return errTaskMissing
		}
		return nil
	})
	if errors.Is(err, errTaskMissing) {
		notFound(c, "task not found")
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}

	if err := s.scheduler.Reload(); err != nil {
		slog.Error("could not reload the scheduler after deleting the task", "rid", middleware.RequestIDFrom(c), "error", err)
	}

	slog.Info("task deleted", "task", id,
		"caller", middleware.CurrentUser(c), "rid", middleware.RequestIDFrom(c))
	ok(c, gin.H{"deleted": id})
}

// runTask triggers a task manually and returns the result synchronously
func (s *Server) runTask(c *gin.Context) {
	id := parseID(c)
	if id == 0 {
		return
	}

	slog.Info("task triggered by hand", "task", id,
		"caller", middleware.CurrentUser(c), "rid", middleware.RequestIDFrom(c))

	result, err := s.scheduler.RunNow(id)
	if err != nil {
		// A deleted task between the list and the click is a missing resource,
		// not a malformed request
		if errors.Is(err, gorm.ErrRecordNotFound) {
			notFound(c, "task not found")
			return
		}
		slog.Error("manual run failed", "task", id, "rid", middleware.RequestIDFrom(c), "error", err)
		serverError(c, err)
		return
	}
	ok(c, result)
}

// reloadScheduler reloads the schedule
func (s *Server) reloadScheduler(c *gin.Context) {
	if err := s.scheduler.Reload(); err != nil {
		serverError(c, err)
		return
	}
	ok(c, gin.H{"entries": s.scheduler.EntryCount()})
}

func normalizeSubDomain(sub string) string {
	if sub == "" {
		return "@"
	}
	return sub
}

// normalizeHosts trims, validates and deduplicates the hosts of one task. An
// empty list means the caller sent nothing; "@" is the apex and is spelled out
// because a blank host is not a valid DNS label on its own.
func normalizeHosts(raw []string) (model.HostList, error) {
	if len(raw) == 0 {
		return nil, errors.New("hosts is required")
	}
	if len(raw) > maxBatchItems {
		return nil, fmt.Errorf("at most %d hosts per task", maxBatchItems)
	}

	hosts := make(model.HostList, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, value := range raw {
		host := normalizeSubDomain(strings.TrimSpace(value))
		if err := model.ValidateSubDomain(host); err != nil {
			return nil, err
		}
		if seen[host] {
			continue
		}
		seen[host] = true
		hosts = append(hosts, host)
	}
	if len(hosts) == 0 {
		return nil, errors.New("hosts is required")
	}
	return hosts, nil
}

// normalizeRecordType accepts only the record types a DDNS task can keep up to
// date, upper cased so the value matches what DNSPod expects. An empty value
// falls back to A.
func normalizeRecordType(recordType string) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(recordType))
	switch normalized {
	case "", "A":
		return "A", nil
	case "AAAA":
		return "AAAA", nil
	default:
		return "", fmt.Errorf("record_type must be A or AAAA, got %s", recordType)
	}
}

func defaultCronExpr(expr string) string {
	if expr == "" {
		return "*/5 * * * *"
	}
	return expr
}
