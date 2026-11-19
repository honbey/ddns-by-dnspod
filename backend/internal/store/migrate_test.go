package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"ddns-by-dnspod/internal/config"
	"ddns-by-dnspod/internal/model"
)

// A database from before tasks owned several hosts has one sub_domain column
// and no hosts one. AutoMigrate only adds columns, so the migration has to copy
// the value over and drop the old column before anything can insert again.
func TestMigrateLegacyTaskHosts(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		Database: config.DatabaseConfig{Path: filepath.Join(dir, "legacy.db")},
		Crypto:   config.CryptoConfig{KeyFile: filepath.Join(dir, "secret.key")},
	}

	// Build the schema the model knows, then put the legacy column back and
	// clear the new one, which is the state an upgrade finds.
	first, err := New(cfg)
	if err != nil {
		t.Fatalf("seed database: %v", err)
	}
	account := model.Account{Name: "acc", SecretID: "id", SecretKey: "key"}
	if err := first.DB().Create(&account).Error; err != nil {
		t.Fatalf("create account: %v", err)
	}
	task := model.DDNSTask{
		AccountID:  account.ID,
		Domain:     "example.com",
		Hosts:      model.HostList{"www"},
		RecordType: "A",
		RecordLine: "默认",
		CronExpr:   "*/5 * * * *",
	}
	if err := first.DB().Create(&task).Error; err != nil {
		t.Fatalf("create task: %v", err)
	}
	legacy := []string{
		`ALTER TABLE ddns_tasks ADD COLUMN sub_domain text NOT NULL DEFAULT "@"`,
		`UPDATE ddns_tasks SET sub_domain = "www", hosts = NULL`,
	}
	for _, stmt := range legacy {
		if err := first.DB().Exec(stmt).Error; err != nil {
			t.Fatalf("restore the legacy column: %v", err)
		}
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close the seeded database: %v", err)
	}

	st, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if st.DB().Migrator().HasColumn(&model.DDNSTask{}, "sub_domain") {
		t.Fatal("sub_domain still exists after the migration")
	}

	var migrated model.DDNSTask
	if err := st.DB().First(&migrated, task.ID).Error; err != nil {
		t.Fatalf("load the migrated task: %v", err)
	}
	if len(migrated.Hosts) != 1 || migrated.Hosts[0] != "www" {
		t.Fatalf("hosts = %v, want [www]", migrated.Hosts)
	}

	// The whole point of the migration: a new task can be inserted again.
	fresh := model.DDNSTask{
		AccountID:  account.ID,
		Domain:     "example.com",
		Hosts:      model.HostList{"api", "@"},
		RecordType: "A",
		RecordLine: "默认",
		CronExpr:   "*/5 * * * *",
	}
	if err := st.DB().Create(&fresh).Error; err != nil {
		t.Fatalf("insert after the migration: %v", err)
	}

	// Running it again must be a no-op.
	if err := migrateLegacyTaskHosts(st.DB()); err != nil {
		t.Fatalf("second migration: %v", err)
	}
	var count int64
	if err := st.DB().Model(&model.DDNSTask{}).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 2 {
		t.Fatalf("tasks = %d, want 2", count)
	}
}

// A deployment upgraded from the previous schema keeps its data: the settings
// pool becomes ip_pool rows, change events become address periods, binding rows
// become the task's JSON list and the ACME key moves into the settings row.
func TestMigrateDeploymentTables(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		Database: config.DatabaseConfig{Path: filepath.Join(dir, "legacy.db")},
		Crypto:   config.CryptoConfig{KeyFile: filepath.Join(dir, "secret.key")},
	}

	// Seed the modern schema and the rows the migration will move from, then
	// put back the tables an older build left on disk.
	first, err := New(cfg)
	if err != nil {
		t.Fatalf("seed database: %v", err)
	}
	account := model.Account{Name: "acc", SecretID: "id", SecretKey: "key"}
	if err := first.DB().Create(&account).Error; err != nil {
		t.Fatalf("create account: %v", err)
	}
	task := model.DDNSTask{
		AccountID: account.ID, Domain: "example.com", Hosts: model.HostList{"@"},
		RecordType: "A", RecordLine: "默认", CronExpr: "*/5 * * * *",
	}
	if err := first.DB().Create(&task).Error; err != nil {
		t.Fatalf("create task: %v", err)
	}
	if err := first.DB().Save(&model.Setting{Key: "ipdetect.pool", Value: `{"v4":[{"url":"https://v4.example.com/ip","path":["data","ip"]}],"v6":[]}`}).Error; err != nil {
		t.Fatalf("seed pool setting: %v", err)
	}
	legacy := []string{
		`CREATE TABLE public_ip_changes (id integer primary key, family text, old_ip text, new_ip text not null, duration_sec integer, created_at datetime)`,
		`INSERT INTO public_ip_changes (family, old_ip, new_ip, duration_sec, created_at) VALUES ('v4', '', '1.1.1.1', NULL, '2026-01-01T00:00:00Z'), ('v4', '1.1.1.1', '2.2.2.2', 3600, '2026-01-01T01:00:00Z')`,
		`CREATE TABLE notify_bindings (id integer primary key, owner_type text, owner_id integer, channel_id integer, template_id integer, title text, tags text, headers text)`,
		`INSERT INTO notify_bindings (owner_type, owner_id, channel_id, template_id, title, headers) VALUES ('task', ` + itoaU(task.ID) + `, 7, 9, 'Moved', '{"X-Trace":"abc"}')`,
		`CREATE TABLE acme_accounts (id integer primary key, directory text, email text, key text, key_hint text, account_url text)`,
		`INSERT INTO acme_accounts (directory, email, key, key_hint, account_url) VALUES ('https://ca.example/dir', 'ops@example.com', 'enc-key', 'hint', 'https://ca.example/acct/1')`,
	}
	for _, stmt := range legacy {
		if err := first.DB().Exec(stmt).Error; err != nil {
			t.Fatalf("restore a legacy table: %v", err)
		}
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close seeded database: %v", err)
	}

	st, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// The old tables are gone and the data landed in the replacements.
	for _, table := range []string{"public_ip_changes", "notify_bindings", "acme_accounts"} {
		if st.DB().Migrator().HasTable(table) {
			t.Errorf("legacy table %s survived the migration", table)
		}
	}
	if _, found, _ := st.Setting(t.Context(), "ipdetect.pool"); found {
		t.Error("the ipdetect.pool setting survived the migration")
	}

	var sources []model.IPSource
	if err := st.DB().Order("id").Find(&sources).Error; err != nil {
		t.Fatalf("read ip sources: %v", err)
	}
	if len(sources) != 1 || sources[0].URL != "https://v4.example.com/ip" || sources[0].Path != "data.ip" || !sources[0].Status {
		t.Fatalf("ip sources = %+v, want the migrated v4 source", sources)
	}

	var periods []model.PublicIPHistory
	if err := st.DB().Order("created_at").Find(&periods).Error; err != nil {
		t.Fatalf("read ip history: %v", err)
	}
	if len(periods) != 2 || periods[0].IP != "1.1.1.1" || periods[1].IP != "2.2.2.2" {
		t.Fatalf("ip history = %+v, want the two v4 periods", periods)
	}
	if periods[0].DurationSec == nil || *periods[0].DurationSec != 3600 {
		t.Fatalf("first period duration = %v, want 3600", periods[0].DurationSec)
	}

	var migrated model.DDNSTask
	if err := st.DB().First(&migrated, task.ID).Error; err != nil {
		t.Fatalf("reload the task: %v", err)
	}
	if len(migrated.Notifications) != 1 || migrated.Notifications[0].ChannelID != 7 ||
		migrated.Notifications[0].Headers["X-Trace"] != "abc" {
		t.Fatalf("task notifications = %+v, want the migrated binding", migrated.Notifications)
	}

	raw, found, err := st.Setting(t.Context(), AcmeAccountSettingKey)
	if err != nil || !found {
		t.Fatalf("ACME account setting: found=%v err=%v", found, err)
	}
	if !contains(raw, "enc-key") || !contains(raw, "https://ca.example/acct/1") {
		t.Fatalf("ACME account setting = %s, want the migrated key and URL", raw)
	}

	// Reopening must be a no-op: the legacy tables are already gone.
	if err := migrateDeploymentTables(st.DB(), nil); err != nil {
		t.Fatalf("second migration: %v", err)
	}
	var sourceCount int64
	if err := st.DB().Model(&model.IPSource{}).Count(&sourceCount).Error; err != nil {
		t.Fatalf("count sources: %v", err)
	}
	if sourceCount != 1 {
		t.Fatalf("sources after a second run = %d, want 1", sourceCount)
	}
}

func itoaU(n uint) string {
	return fmt.Sprintf("%d", n)
}

func contains(s, sub string) bool {
	return strings.Contains(s, sub)
}

// A deployment whose sources live in its configuration file keeps them: they
// are written into the table once, so an upgraded instance does not find an
// empty pool and fail every run with no hint of why.
func TestMigrateImportsConfiguredIPSources(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		Database: config.DatabaseConfig{Path: filepath.Join(dir, "legacy.db")},
		Crypto:   config.CryptoConfig{KeyFile: filepath.Join(dir, "secret.key")},
	}

	legacy := []config.LegacyIPSource{
		{URL: "https://v4.example.com/ip", Family: model.IPFamilyV4},
		{URL: "https://v6.example.com/ip", Path: []string{"data", "ip"}, Family: model.IPFamilyV6},
	}

	st, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := migrateDeploymentTables(st.DB(), legacy); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	var sources []model.IPSource
	if err := st.DB().Order("id").Find(&sources).Error; err != nil {
		t.Fatalf("read the sources: %v", err)
	}
	if len(sources) != 2 {
		t.Fatalf("sources = %+v, want the two configured ones", sources)
	}
	if sources[0].Name != "v4.example.com" || sources[0].URL != "https://v4.example.com/ip" ||
		!sources[0].Status || sources[0].Family != model.IPFamilyV4 {
		t.Errorf("first source = %+v", sources[0])
	}
	if sources[1].Path != "data.ip" || sources[1].Family != model.IPFamilyV6 {
		t.Errorf("second source = %+v", sources[1])
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// A second start must not add them again: the file is read once.
	again, err := New(cfg)
	if err != nil {
		t.Fatalf("the second New: %v", err)
	}
	t.Cleanup(func() { _ = again.Close() })
	if err := migrateDeploymentTables(again.DB(), legacy); err != nil {
		t.Fatalf("the second migration: %v", err)
	}
	var count int64
	if err := again.DB().Model(&model.IPSource{}).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 2 {
		t.Fatalf("sources after a second run = %d, want 2", count)
	}
}

// A stored pool that cannot be parsed must not swallow the sources the
// configuration file still lists. The unreadable key is kept for a person to
// repair; the table is what makes the server usable again.
func TestMigrateFallsBackToConfiguredIPSourcesOnCorruptPool(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		Database: config.DatabaseConfig{Path: filepath.Join(dir, "legacy.db")},
		Crypto:   config.CryptoConfig{KeyFile: filepath.Join(dir, "secret.key")},
	}
	st, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if err := st.DB().Create(&model.Setting{Key: "ipdetect.pool", Value: "{not json"}).Error; err != nil {
		t.Fatalf("seed the corrupt key: %v", err)
	}
	legacy := []config.LegacyIPSource{
		{URL: "https://v4.example.com/ip", Family: model.IPFamilyV4},
	}
	if err := migrateDeploymentTables(st.DB(), legacy); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	var sources []model.IPSource
	if err := st.DB().Find(&sources).Error; err != nil {
		t.Fatalf("read the sources: %v", err)
	}
	if len(sources) != 1 || sources[0].URL != "https://v4.example.com/ip" {
		t.Fatalf("sources = %+v, want the configured one imported", sources)
	}

	var row model.Setting
	if err := st.DB().Where("key = ?", "ipdetect.pool").First(&row).Error; err != nil {
		t.Fatalf("the corrupt key was dropped: %v", err)
	}
}
