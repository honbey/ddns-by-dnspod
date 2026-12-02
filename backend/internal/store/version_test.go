package store

import (
	"path/filepath"
	"testing"

	"ddns-by-dnspod/internal/config"
)

// openVersionedStore opens a store on a fresh database in a temp directory.
func openVersionedStore(t *testing.T) (*Store, *config.Config) {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{
		Database: config.DatabaseConfig{Path: filepath.Join(dir, "versioned.db")},
		Crypto:   config.CryptoConfig{KeyFile: filepath.Join(dir, "secret.key")},
	}
	st, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return st, cfg
}

// TestAppVersionStampAndGuard covers the record a build leaves behind and the
// refusal a build older than that record must give.
func TestAppVersionStampAndGuard(t *testing.T) {
	ctx := t.Context()

	st, cfg := openVersionedStore(t)
	if err := st.CheckAppVersion(ctx, "1.2.3"); err != nil {
		t.Fatalf("stamp: %v", err)
	}
	stored, found, err := st.Setting(ctx, AppVersionSettingKey)
	if err != nil || !found || stored != "1.2.3" {
		t.Fatalf("setting after stamp = %q found=%v, want 1.2.3", stored, found)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// The same version again: no error, no change.
	again, err := New(cfg)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if err := again.CheckAppVersion(ctx, "1.2.3"); err != nil {
		t.Fatalf("same version: %v", err)
	}
	if err := again.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Newer database, older build: refused, and the record is not touched.
	older, err := New(cfg)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if err := older.CheckAppVersion(ctx, "1.2.2"); err == nil {
		t.Fatal("a build older than the database's was not refused")
	}
	stored, _, _ = older.Setting(ctx, AppVersionSettingKey)
	if stored != "1.2.3" {
		t.Fatalf("the record was overwritten by the refused build: %q", stored)
	}
	if err := older.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// A newer build upgrades the record.
	newer, err := New(cfg)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if err := newer.CheckAppVersion(ctx, "1.3.0"); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	stored, _, _ = newer.Setting(ctx, AppVersionSettingKey)
	if stored != "1.3.0" {
		t.Fatalf("record after upgrade = %q, want 1.3.0", stored)
	}
	if err := newer.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// A dev build neither refuses nor overwrites the record it cannot compare.
	dev, err := New(cfg)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if err := dev.CheckAppVersion(ctx, "dev"); err != nil {
		t.Fatalf("dev build refused: %v", err)
	}
	stored, _, _ = dev.Setting(ctx, AppVersionSettingKey)
	if stored != "1.3.0" {
		t.Fatalf("the dev build overwrote the record: %q", stored)
	}
	if err := dev.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

// TestAppVersionDevBuildStampsNothing keeps a development build from writing
// its name into the record on a database it will be the first to touch.
func TestAppVersionDevBuildStampsNothing(t *testing.T) {
	ctx := t.Context()
	st, _ := openVersionedStore(t)
	defer func() { _ = st.Close() }()

	if err := st.CheckAppVersion(ctx, "dev"); err != nil {
		t.Fatalf("dev build refused: %v", err)
	}
	_, found, err := st.Setting(ctx, AppVersionSettingKey)
	if err != nil {
		t.Fatalf("read the setting: %v", err)
	}
	if found {
		t.Fatal("a dev build stamped a record where none existed")
	}
}

// TestAppVersionUnparseableRecord is not refused by a record it cannot read:
// the record is diagnostics, and a database that will not start because of
// its own diagnostics row is worse than one that overwrites it.
func TestAppVersionUnparseableRecord(t *testing.T) {
	ctx := t.Context()
	st, _ := openVersionedStore(t)
	defer func() { _ = st.Close() }()

	if err := st.SaveSetting(ctx, AppVersionSettingKey, "written-by-hand"); err != nil {
		t.Fatalf("seed the record: %v", err)
	}
	if err := st.CheckAppVersion(ctx, "1.0.0"); err != nil {
		t.Fatalf("an unreadable record refused the build: %v", err)
	}
	stored, _, _ := st.Setting(ctx, AppVersionSettingKey)
	if stored != "1.0.0" {
		t.Fatalf("record after the check = %q, want 1.0.0", stored)
	}
}

// TestSemverParts pins what the guard can and cannot compare.
func TestSemverParts(t *testing.T) {
	cases := []struct {
		version string
		major   int
		minor   int
		patch   int
		ok      bool
	}{
		{"1.2.3", 1, 2, 3, true},
		{"0.0.1", 0, 0, 1, true},
		{"1.2.3-rc1", 1, 2, 3, true},
		{"1.2.3-beta.1", 1, 2, 3, true},
		{"1.2", 0, 0, 0, false},
		{"1.2.3.4", 0, 0, 0, false},
		{"dev", 0, 0, 0, false},
		{"a.b.c", 0, 0, 0, false},
		{"1.2.x", 0, 0, 0, false},
		{"", 0, 0, 0, false},
	}
	for _, c := range cases {
		major, minor, patch, ok := semverParts(c.version)
		if ok != c.ok || major != c.major || minor != c.minor || patch != c.patch {
			t.Errorf("semverParts(%q) = %d.%d.%d ok=%v, want %d.%d.%d ok=%v",
				c.version, major, minor, patch, ok, c.major, c.minor, c.patch, c.ok)
		}
	}
}
