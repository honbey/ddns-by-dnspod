package backup

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"ddns-by-dnspod/internal/config"
	"ddns-by-dnspod/internal/model"
	"ddns-by-dnspod/internal/notifier"
	"ddns-by-dnspod/internal/notify"
	"ddns-by-dnspod/internal/store"
)

// newBackupStore opens a store on a fresh database in a temp directory.
func newBackupStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{
		Database: config.DatabaseConfig{Path: filepath.Join(dir, "test.db")},
		Crypto:   config.CryptoConfig{KeyFile: filepath.Join(dir, "secret.key")},
	}
	st, err := store.New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, cfg.Database.Path
}

// anOldSnapshot writes a snapshot-shaped file as many months back as the
// policy's windows can reach, so a run's retention pass has something to
// retire.
func anOldSnapshot(t *testing.T, dir string, monthsBack int) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("create the backup directory: %v", err)
	}
	when := time.Now().AddDate(0, -monthsBack, 0)
	name := "ddns-" + when.Format(snapshotNameLayout) + ".db"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("not a database"), 0o600); err != nil {
		t.Fatalf("write an old snapshot: %v", err)
	}
	return name
}

// TestRunWritesAndVerifiesSnapshot is the happy path: one snapshot under the
// expected name, locked down, and a database SQLite accepts.
func TestRunWritesAndVerifiesSnapshot(t *testing.T) {
	st, dbPath := newBackupStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	s := New(st, notifier.New(nil, notifier.Config{}), dbPath, config.BackupConfig{Dir: dir})

	if err := s.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read the backup directory: %v", err)
	}
	var snapshot string
	for _, entry := range entries {
		if snapshotPattern.MatchString(entry.Name()) {
			snapshot = entry.Name()
		}
	}
	if snapshot == "" {
		t.Fatalf("no snapshot in %v", entries)
	}
	info, err := os.Stat(filepath.Join(dir, snapshot))
	if err != nil {
		t.Fatalf("stat the snapshot: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("snapshot permissions = %o, want 600", perm)
	}
	if err := store.IntegrityCheck(filepath.Join(dir, snapshot)); err != nil {
		t.Fatalf("the snapshot SQLite does not accept: %v", err)
	}
}

// TestRunRetiresOldSnapshots is the same run doing its second job: the copies
// older than the windows go, the fresh one stays.
func TestRunRetiresOldSnapshots(t *testing.T) {
	st, dbPath := newBackupStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	old := anOldSnapshot(t, dir, 14)
	s := New(st, notifier.New(nil, notifier.Config{}), dbPath,
		config.BackupConfig{Dir: dir, KeepDaily: 7, KeepMonthly: 6})

	if err := s.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, old)); !os.IsNotExist(err) {
		t.Fatalf("the old snapshot survived the run: %v", err)
	}
	if remaining := remaining(t, dir); len(remaining) != 1 {
		t.Fatalf("the directory holds %v, want only the fresh snapshot", remaining)
	}
}

// TestIntegrityCheckRefusesWhatIsNotADatabase is the check that turns a
// "the backup ran" log line into "the backup is good".
func TestIntegrityCheckRefusesWhatIsNotADatabase(t *testing.T) {
	junk := filepath.Join(t.TempDir(), "junk.db")
	if err := os.WriteFile(junk, []byte("this is not a database at all"), 0o600); err != nil {
		t.Fatalf("write the junk file: %v", err)
	}
	if err := store.IntegrityCheck(junk); err == nil {
		t.Fatal("a file that is not a database passed the integrity check")
	}

	// The positive side: a snapshot this feature wrote is accepted.
	st, dbPath := newBackupStore(t)
	dir := t.TempDir()
	s := New(st, notifier.New(nil, notifier.Config{}), dbPath, config.BackupConfig{Dir: dir})
	if err := s.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	for name := range remaining(t, dir) {
		if err := store.IntegrityCheck(filepath.Join(dir, name)); err != nil {
			t.Fatalf("a written snapshot failed its own check: %v", err)
		}
	}
}

// TestRunAnnouncesAFailureThroughTheDefaults is the failure route: a run that
// cannot back up announces itself through the deployment's default bindings,
// the same route an unbound task uses, and leaves a log row behind. The
// channel is disabled on purpose: the test proves the announcement was made
// by the log row, without a network in the picture.
func TestRunAnnouncesAFailureThroughTheDefaults(t *testing.T) {
	st, _ := newBackupStore(t)
	channel := model.NotifyChannel{Name: "off", Type: model.ChannelNtfy, Enabled: false, Config: `{}`}
	if err := st.DB().Create(&channel).Error; err != nil {
		t.Fatalf("create the channel: %v", err)
	}
	if err := notify.SaveDefaults(st.DB(), model.NotificationList{{ChannelID: channel.ID}}); err != nil {
		t.Fatalf("save the defaults: %v", err)
	}
	s := New(st, notifier.New(nil, notifier.Config{}), filepath.Join(t.TempDir(), "absent.db"),
		config.BackupConfig{Dir: t.TempDir()})

	if err := s.Run(context.Background()); err == nil {
		t.Fatal("a run without a database to back up must fail")
	}

	var rows []model.NotificationLog
	if err := st.DB().Where("owner_type = ?", "backup").Find(&rows).Error; err != nil {
		t.Fatalf("read the notification log: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("the failure left %d log rows, want one", len(rows))
	}
	if rows[0].Status != model.NotifyLogSkipped {
		t.Fatalf("log row = %+v, want the disabled channel's SKIPPED", rows[0])
	}
}

// TestFailureNotificationIgnoresTheTemplateEvent is the regression for a
// default binding that names a template: templates only name ddns/certificate
// events, and an event mismatch would otherwise skip the one notification that
// matters. The built-in message must go out through the same channel.
func TestFailureNotificationIgnoresTheTemplateEvent(t *testing.T) {
	var hits atomic.Int32
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer hook.Close()

	st, _ := newBackupStore(t)
	channel := model.NotifyChannel{
		Name:    "ntfy",
		Type:    model.ChannelNtfy,
		Enabled: true,
		Config:  fmt.Sprintf(`{"server":%q,"topic":"t"}`, hook.URL),
	}
	if err := st.DB().Create(&channel).Error; err != nil {
		t.Fatalf("create the channel: %v", err)
	}
	tmpl := model.NotifyTemplate{Name: "custom", Event: model.NotifyEventDDNS, Body: "custom body"}
	if err := st.DB().Create(&tmpl).Error; err != nil {
		t.Fatalf("create the template: %v", err)
	}
	if err := notify.SaveDefaults(st.DB(), model.NotificationList{{ChannelID: channel.ID, TemplateID: tmpl.ID}}); err != nil {
		t.Fatalf("save the defaults: %v", err)
	}

	s := New(st, notifier.New(nil, notifier.Config{AllowPrivate: []string{"127.0.0.0/8"}}),
		filepath.Join(t.TempDir(), "absent.db"), config.BackupConfig{Dir: t.TempDir()})
	if err := s.Run(context.Background()); err == nil {
		t.Fatal("a run without a database to back up must fail")
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("the failure reached the channel %d times, want once", got)
	}
	var rows []model.NotificationLog
	if err := st.DB().Where("owner_type = ?", "backup").Find(&rows).Error; err != nil {
		t.Fatalf("read the notification log: %v", err)
	}
	if len(rows) != 1 || rows[0].Status != model.NotifyLogSent {
		t.Fatalf("the delivery log = %+v, want one SENT row", rows)
	}
	if rows[0].OwnerType != model.NotifyOwnerBackup || rows[0].Event != model.NotifyEventBackup {
		t.Fatalf("log owner/event = %q/%q, want the declared backup values", rows[0].OwnerType, rows[0].Event)
	}
}

// TestRunStaysQuietWithoutDefaults is the other half: a deployment that bound
// nothing gets the error log, not a notification it never asked for.
func TestRunStaysQuietWithoutDefaults(t *testing.T) {
	st, _ := newBackupStore(t)
	s := New(st, notifier.New(nil, notifier.Config{}), filepath.Join(t.TempDir(), "absent.db"),
		config.BackupConfig{Dir: t.TempDir()})

	if err := s.Run(context.Background()); err == nil {
		t.Fatal("a run without a database to back up must fail")
	}
	var count int64
	if err := st.DB().Model(&model.NotificationLog{}).Count(&count).Error; err != nil {
		t.Fatalf("count the log: %v", err)
	}
	if count != 0 {
		t.Fatalf("a deployment without default bindings got %d log rows, want none", count)
	}
}

// TestStartRefusesAnInvalidSchedule is the hard refusal: enabled with a
// schedule that cannot be parsed, the server must not start, because the
// alternative is a backup that silently never runs.
func TestStartRefusesAnInvalidSchedule(t *testing.T) {
	st, dbPath := newBackupStore(t)
	s := New(st, notifier.New(nil, notifier.Config{}), dbPath,
		config.BackupConfig{Enabled: true, Schedule: "not a cron expression", Dir: t.TempDir()})
	if err := s.Start(); err == nil {
		t.Fatal("an invalid schedule with the switch on was accepted")
	}
}

// TestStartDisabledDoesNothing covers the default: disabled, the schedule is
// not parsed and no directory is touched.
func TestStartDisabledDoesNothing(t *testing.T) {
	st, dbPath := newBackupStore(t)
	s := New(st, notifier.New(nil, notifier.Config{}), dbPath,
		config.BackupConfig{Enabled: false, Schedule: "not parsed", Dir: t.TempDir()})
	if err := s.Start(); err != nil {
		t.Fatalf("a disabled schedule must start cleanly: %v", err)
	}
	s.Stop()
}

// TestStartAppliesRetentionOnce is the catch-up: a deployment that was down
// longer than the windows retires the backlog on the way up, before the
// schedule does its first real run. The newest of the backlog stays - it is
// the only copy of anything - and the older copies go.
func TestStartAppliesRetentionOnce(t *testing.T) {
	st, dbPath := newBackupStore(t)
	dir := t.TempDir()
	newestOld := anOldSnapshot(t, dir, 14)
	older := anOldSnapshot(t, dir, 15)
	// A schedule that will not fire during the test.
	s := New(st, notifier.New(nil, notifier.Config{}), dbPath,
		config.BackupConfig{Enabled: true, Schedule: "0 0 28 2 *", Dir: dir, KeepDaily: 7, KeepMonthly: 6})

	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer s.Stop()
	if _, err := os.Stat(filepath.Join(dir, older)); !os.IsNotExist(err) {
		t.Fatalf("the start-up pass left %s behind: %v", older, err)
	}
	if _, err := os.Stat(filepath.Join(dir, newestOld)); err != nil {
		t.Fatalf("the start-up pass dropped the newest of the backlog: %v", err)
	}
}
