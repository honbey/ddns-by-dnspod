// Package backup takes a snapshot of the database on a schedule, checks that
// the snapshot is a database SQLite itself accepts, and retires the copies
// the retention policy no longer keeps.
package backup

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/robfig/cron/v3"

	"ddns-by-dnspod/internal/config"
	"ddns-by-dnspod/internal/model"
	"ddns-by-dnspod/internal/notifier"
	"ddns-by-dnspod/internal/notify"
	"ddns-by-dnspod/internal/store"
)

// sendDeadline bounds one failure announcement, the same shape the task
// announcements get.
const sendDeadline = 60 * time.Second

// backupTimeout bounds one tick: a VACUUM INTO blocked on a lock held by an
// external process must not hold the schedule - and Stop() - forever.
const backupTimeout = 5 * time.Minute

// Scheduler owns the backup schedule. It holds the live store only to read
// the deployment's default notification bindings when a run fails; the
// snapshot itself is taken from a separate connection that never migrates.
type Scheduler struct {
	dbPath string
	cfg    config.BackupConfig
	st     *store.Store
	sender *notifier.Sender
	cron   *cron.Cron
}

func New(st *store.Store, sender *notifier.Sender, dbPath string, cfg config.BackupConfig) *Scheduler {
	return &Scheduler{
		dbPath: dbPath,
		cfg:    cfg,
		st:     st,
		sender: sender,
		cron: cron.New(cron.WithChain(
			cron.SkipIfStillRunning(cron.DefaultLogger),
			cron.Recover(cron.DefaultLogger),
		)),
	}
}

// Start applies retention once - a deployment that was down longer than the
// window still comes up with a tidy directory - and then the schedule.
//
// An unparseable schedule with the switch on is a hard error, not a logged
// warning: the failure mode of a backup that silently never runs is exactly
// the one this feature exists to prevent, and a server that refuses to start
// at least says so.
func (s *Scheduler) Start() error {
	if !s.cfg.Enabled {
		slog.Info("the backup schedule is disabled: the database is not backed up automatically")
		return nil
	}
	if _, err := cron.ParseStandard(s.cfg.Schedule); err != nil {
		return fmt.Errorf("backup.schedule %q is not a valid cron expression", s.cfg.Schedule)
	}

	if removed, err := ApplyRetention(s.cfg.Dir, time.Now(), s.cfg.KeepDaily, s.cfg.KeepMonthly); err != nil {
		slog.Error("the start-up retention pass failed, the schedule will retry", "error", err)
	} else if len(removed) > 0 {
		slog.Info("retired old snapshots at start-up", "removed", removed)
	}

	if _, err := s.cron.AddFunc(s.cfg.Schedule, func() {
		ctx, cancel := context.WithTimeout(context.Background(), backupTimeout)
		defer cancel()
		s.Run(ctx)
	}); err != nil {
		return fmt.Errorf("add the backup schedule: %w", err)
	}
	s.cron.Start()
	slog.Info("the backup schedule started",
		"schedule", s.cfg.Schedule, "dir", s.cfg.Dir,
		"keep_daily", s.cfg.KeepDaily, "keep_monthly", s.cfg.KeepMonthly)
	return nil
}

// Stop halts the schedule and waits for a run that is in flight.
func (s *Scheduler) Stop() {
	ctx := s.cron.Stop()
	<-ctx.Done()
}

// Run takes one snapshot, checks it, and retires the old copies. It is the
// unit a test (and, later, a button) can drive without the clock.
func (s *Scheduler) Run(ctx context.Context) error {
	if err := s.run(ctx); err != nil {
		slog.Error("the scheduled backup failed", "error", err)
		s.notifyFailure(err)
		return err
	}
	return nil
}

func (s *Scheduler) run(ctx context.Context) error {
	db, err := store.OpenForBackup(s.dbPath)
	if err != nil {
		return fmt.Errorf("open the database for backup: %w", err)
	}
	defer func() { _ = db.Close() }()

	name := "ddns-" + time.Now().Format(snapshotNameLayout) + ".db"
	path := filepath.Join(s.cfg.Dir, name)
	if err := store.Backup(ctx, db, path); err != nil {
		return fmt.Errorf("write the snapshot: %w", err)
	}

	// A snapshot SQLite would not accept is not a backup. It is removed so a
	// later restore does not pick the one file that is broken.
	if err := store.IntegrityCheck(path); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("the snapshot did not pass the integrity check: %w", err)
	}

	if removed, err := ApplyRetention(s.cfg.Dir, time.Now(), s.cfg.KeepDaily, s.cfg.KeepMonthly); err != nil {
		return fmt.Errorf("apply the retention policy: %w", err)
	} else if len(removed) > 0 {
		slog.Info("retired old snapshots", "removed", removed)
	}
	slog.Info("backup complete", "path", path)
	return nil
}

// notifyFailure announces a failed run through the deployment's default
// bindings - the same route an owner that bound nothing of its own is
// announced on - and leaves the log row Deliver writes behind it. A
// deployment that configured no default gets the error log only.
func (s *Scheduler) notifyFailure(err error) {
	bindings, loadErr := notify.LoadDefaults(s.st.DB())
	if loadErr != nil {
		slog.Error("the backup failure cannot be announced: the default bindings do not read", "error", loadErr)
		return
	}
	// Templates only name the ddns/certificate events, and Loaded.Send skips
	// a template bound to another event. A default binding may well carry a
	// template; leaving it on would drop exactly the notification that
	// matters. Send the built-in message through the same channel instead,
	// keeping the binding's channel, title, tags and headers.
	builtins := make([]notify.Loaded, 0, len(bindings))
	for _, binding := range bindings {
		binding.Template = model.NotifyTemplate{}
		builtins = append(builtins, binding)
	}
	now := time.Now()
	notify.Deliver(s.st.DB(), s.sender, model.NotifyOwnerBackup, 0, builtins, notifier.Message{
		Title:   "Backup failed",
		Content: "The scheduled backup of the DDNS database failed; check the server log for details",
		// The full error stays in the log above: an external channel should
		// not receive host paths or database internals.
		Event: model.NotifyEventBackup,
		Time:  now.Format("2006-01-02 15:04:05"),
	}, now.Add(sendDeadline))
}
