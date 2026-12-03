package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"

	"ddns-by-dnspod/internal/config"
	"ddns-by-dnspod/internal/model"
)

func newMigrationStore(t *testing.T, dir, name string) *Store {
	t.Helper()
	cfg := &config.Config{
		Database: config.DatabaseConfig{Path: filepath.Join(dir, name)},
		Crypto:   config.CryptoConfig{KeyFile: filepath.Join(dir, "secret.key")},
	}
	st, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return st
}

// wantBaseline checks the version table holds exactly the shipped list: the
// baseline applied once, nothing else, and nothing duplicated.
func wantBaseline(t *testing.T, st *Store) {
	t.Helper()
	var rows []string
	if err := st.DB().Table("schema_migrations").Pluck("id", &rows).Error; err != nil {
		t.Fatalf("read the migration table: %v", err)
	}
	if len(rows) != 1 || rows[0] != "0001_baseline" {
		t.Fatalf("the migration table holds %v, want only 0001_baseline", rows)
	}
}

// A database this build creates for the first time arrives at the current
// schema in one baseline step, records it once, and records nothing new on a
// later start.
func TestMigrateFreshDatabase(t *testing.T) {
	dir := t.TempDir()
	st := newMigrationStore(t, dir, "fresh.db")
	t.Cleanup(func() { _ = st.Close() })

	tables := []string{
		"accounts", "ddns_tasks", "ddns_history", "public_ip_history",
		"notify_channels", "notify_templates", "notification_log",
		"ip_pool", "api_keys", "certificates", "settings", "schema_migrations",
	}
	for _, table := range tables {
		if !st.DB().Migrator().HasTable(table) {
			t.Errorf("table %s missing on a fresh database", table)
		}
	}
	if st.DB().Migrator().HasColumn(&model.DDNSTask{}, "sub_domain") {
		t.Error("the fresh database still has the dropped sub_domain column")
	}
	if !st.DB().Migrator().HasColumn(&model.DDNSTask{}, "hosts") {
		t.Error("the fresh database is missing the hosts column")
	}
	wantBaseline(t, st)

	// A later start applies nothing new.
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	again := newMigrationStore(t, dir, "fresh.db")
	t.Cleanup(func() { _ = again.Close() })
	wantBaseline(t, again)
}

// A database left by an intermediate build records versions this list no
// longer has. Startup must refuse with a message that says to rebuild, not
// just gormigrate's generic unknown-version error.
func TestMigrateRefusesAnIntermediateDatabase(t *testing.T) {
	dir := t.TempDir()
	st := newMigrationStore(t, dir, "intermediate.db")
	if err := st.DB().Exec("INSERT INTO schema_migrations (id) VALUES (?)", "0002_task_sub_domain_to_hosts").Error; err != nil {
		t.Fatalf("seed the old version row: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	_, err := New(&config.Config{
		Database: config.DatabaseConfig{Path: filepath.Join(dir, "intermediate.db")},
		Crypto:   config.CryptoConfig{KeyFile: filepath.Join(dir, "secret.key")},
	})
	if err == nil {
		t.Fatal("a database with a version this build never had was accepted")
	}
	if !strings.Contains(err.Error(), "recreate it (data is disposable)") {
		t.Fatalf("error = %q, want the rebuild hint", err)
	}
}

// The version list is the extension slot for future schema changes: a step
// appended to it is applied in order and recorded beside the baseline, with
// no other wiring needed at startup.
func TestMigrateFutureStep(t *testing.T) {
	st := newMigrationStore(t, t.TempDir(), "future.db")
	t.Cleanup(func() { _ = st.Close() })

	mig := gormigrate.New(st.DB(), &gormigrate.Options{
		TableName:                 "schema_migrations",
		ValidateUnknownMigrations: true,
	}, append(schemaMigrations(), &gormigrate.Migration{
		ID: "0002_future_step_probe",
		Migrate: func(db *gorm.DB) error {
			return db.Exec("CREATE TABLE future_step_probe (id integer primary key)").Error
		},
	}))
	if err := mig.Migrate(); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if !st.DB().Migrator().HasTable("future_step_probe") {
		t.Fatal("the appended step did not run")
	}
	var rows []string
	if err := st.DB().Table("schema_migrations").Order("id").Pluck("id", &rows).Error; err != nil {
		t.Fatalf("read the migration table: %v", err)
	}
	if len(rows) != 2 || rows[0] != "0001_baseline" || rows[1] != "0002_future_step_probe" {
		t.Fatalf("the migration table holds %v, want the baseline then the new step", rows)
	}
}

// Renamed columns are not migrated: AutoMigrate would add the new ones beside
// the old and leave a silently empty history. Startup must say to rebuild.
func TestMigrateRefusesLegacyColumns(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "legacy.db")
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := raw.Exec(`CREATE TABLE ddns_history (id integer primary key, domain text, sub_domain text, status text, created_at datetime, updated_at datetime)`); err != nil {
		t.Fatalf("seed the old table: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	_, err = New(&config.Config{
		Database: config.DatabaseConfig{Path: dbPath},
		Crypto:   config.CryptoConfig{KeyFile: filepath.Join(dir, "secret.key")},
	})
	if err == nil || !strings.Contains(err.Error(), "legacy columns") {
		t.Fatalf("New error = %v, want the rebuild hint for legacy columns", err)
	}
}
