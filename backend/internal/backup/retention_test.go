package backup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// testNow pins the clock the policy is judged against, in the local zone the
// snapshot names use.
var testNow = time.Date(2026, 12, 2, 12, 0, 0, 0, time.Local)

func nameAt(t time.Time) string {
	return "ddns-" + t.Format(snapshotNameLayout) + ".db"
}

func writeSnapshots(t *testing.T, dir string, times ...time.Time) {
	t.Helper()
	for _, tm := range times {
		if err := os.WriteFile(filepath.Join(dir, nameAt(tm)), []byte("not a database"), 0o600); err != nil {
			t.Fatalf("write a fake snapshot: %v", err)
		}
	}
}

func remaining(t *testing.T, dir string) map[string]bool {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read the directory: %v", err)
	}
	out := make(map[string]bool)
	for _, entry := range entries {
		out[entry.Name()] = true
	}
	return out
}

func wantExactly(t *testing.T, dir string, names ...string) {
	t.Helper()
	got := remaining(t, dir)
	if len(got) != len(names) {
		t.Fatalf("the directory holds %v, want %v", got, names)
	}
	for _, name := range names {
		if !got[name] {
			t.Fatalf("the directory is missing %s: %v", name, got)
		}
	}
}

// TestRetentionKeepsTheNewestOfEachDay is the daily half of the policy: one
// copy per recent day, the newest one, the rest of that day's runs retired.
func TestRetentionKeepsTheNewestOfEachDay(t *testing.T) {
	dir := t.TempDir()
	d0a := time.Date(2026, 12, 2, 9, 0, 0, 0, time.Local)
	d0b := time.Date(2026, 12, 2, 10, 0, 0, 0, time.Local)
	d0c := time.Date(2026, 12, 2, 11, 0, 0, 0, time.Local)
	d1a := time.Date(2026, 12, 1, 3, 0, 0, 0, time.Local)
	d1b := time.Date(2026, 12, 1, 15, 0, 0, 0, time.Local)
	d2 := time.Date(2026, 11, 30, 3, 0, 0, 0, time.Local)
	d3 := time.Date(2026, 11, 29, 3, 0, 0, 0, time.Local)

	writeSnapshots(t, dir, d0a, d0b, d0c, d1a, d1b, d2, d3)
	if _, err := ApplyRetention(dir, testNow, 3, 0); err != nil {
		t.Fatalf("ApplyRetention: %v", err)
	}
	// Three recent days: the newest of each, and the newest of all (d0c) is
	// one of them. d3 is the fourth day back, outside the window.
	wantExactly(t, dir, nameAt(d0c), nameAt(d1b), nameAt(d2))
}

// TestRetentionKeepsTheOldestOfEachMonth is the monthly half: the anchor a
// restore reaches for once the recent days are gone.
func TestRetentionKeepsTheOldestOfEachMonth(t *testing.T) {
	dir := t.TempDir()
	m10a := time.Date(2026, 10, 3, 3, 0, 0, 0, time.Local)
	m10b := time.Date(2026, 10, 15, 3, 0, 0, 0, time.Local)
	m10c := time.Date(2026, 10, 30, 3, 0, 0, 0, time.Local)
	m11a := time.Date(2026, 11, 1, 3, 0, 0, 0, time.Local)
	m11b := time.Date(2026, 11, 15, 3, 0, 0, 0, time.Local)
	m12 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.Local)
	m9 := time.Date(2026, 9, 15, 3, 0, 0, 0, time.Local)

	writeSnapshots(t, dir, m10a, m10b, m10c, m11a, m11b, m12, m9)
	if _, err := ApplyRetention(dir, testNow, 0, 3); err != nil {
		t.Fatalf("ApplyRetention: %v", err)
	}
	// Three recent months, the oldest copy of each. m9 is the fourth month
	// back, outside the window, even though it is also the oldest of its month.
	wantExactly(t, dir, nameAt(m10a), nameAt(m11a), nameAt(m12))
}

// TestRetentionAlwaysKeepsTheNewestOfAll covers the safety floor: a backup
// that failed for months leaves one file, and that file is the only copy of
// anything, so no window, however short, drops it.
func TestRetentionAlwaysKeepsTheNewestOfAll(t *testing.T) {
	dir := t.TempDir()
	old := time.Date(2025, 1, 1, 3, 0, 0, 0, time.Local)
	mid := time.Date(2025, 6, 15, 3, 0, 0, 0, time.Local)
	newest := time.Date(2025, 6, 16, 3, 0, 0, 0, time.Local)

	writeSnapshots(t, dir, old, mid, newest)
	if _, err := ApplyRetention(dir, testNow, 0, 0); err != nil {
		t.Fatalf("ApplyRetention: %v", err)
	}
	wantExactly(t, dir, nameAt(newest))
}

// TestRetentionLeavesForeignFilesAlone is the boundary of the authority: the
// policy may drop its own old copies, not files it did not write.
func TestRetentionLeavesForeignFilesAlone(t *testing.T) {
	dir := t.TempDir()
	foreign := []string{
		"notes.txt",
		"ddns.db",
		"ddns-20261201-030000",
		"backup-ddns-20261201-030000.db",
		// A snapshot-shaped name whose digits name no moment: month 13, hour 25.
		"ddns-20261301-030000.db",
		"ddns-20261201-250000.db",
	}
	for _, name := range foreign {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("not a snapshot"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o700); err != nil {
		t.Fatalf("make a subdirectory: %v", err)
	}

	if removed, err := ApplyRetention(dir, testNow, 7, 6); err != nil {
		t.Fatalf("ApplyRetention: %v", err)
	} else if len(removed) != 0 {
		t.Fatalf("retired files it did not write: %v", removed)
	}
	wantExactly(t, dir, append(foreign, "subdir")...)
}

// TestRetentionOnAnEmptyOrMissingDirectory is the fresh deployment: nothing to
// retire, nothing to fail over.
func TestRetentionOnAnEmptyOrMissingDirectory(t *testing.T) {
	empty := t.TempDir()
	if removed, err := ApplyRetention(empty, testNow, 7, 6); err != nil {
		t.Fatalf("ApplyRetention on an empty directory: %v", err)
	} else if len(removed) != 0 {
		t.Fatalf("retired %v from an empty directory", removed)
	}

	missing := filepath.Join(t.TempDir(), "does-not-exist")
	if removed, err := ApplyRetention(missing, testNow, 7, 6); err != nil {
		t.Fatalf("ApplyRetention on a missing directory: %v", err)
	} else if len(removed) != 0 {
		t.Fatalf("retired %v from a missing directory", removed)
	}
}

// TestApplyRetentionNamesWhatItDropped is what an operator reads back: the
// policy says what it removed, in a stable order.
func TestApplyRetentionNamesWhatItDropped(t *testing.T) {
	dir := t.TempDir()
	kept := time.Date(2026, 12, 2, 3, 0, 0, 0, time.Local)
	dropB := time.Date(2026, 11, 28, 3, 0, 0, 0, time.Local)
	dropA := time.Date(2026, 11, 27, 3, 0, 0, 0, time.Local)

	writeSnapshots(t, dir, kept, dropB, dropA)
	removed, err := ApplyRetention(dir, testNow, 3, 0)
	if err != nil {
		t.Fatalf("ApplyRetention: %v", err)
	}
	if len(removed) != 2 || removed[0] != nameAt(dropA) || removed[1] != nameAt(dropB) {
		t.Fatalf("removed = %v, want the two dropped names in order", removed)
	}
	wantExactly(t, dir, nameAt(kept))
}
