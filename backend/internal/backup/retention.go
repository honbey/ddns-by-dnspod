package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"
)

// snapshotName is the form a snapshot is written under, in the server's local
// time: ddns-YYYYMMDD-HHMMSS.db.
const snapshotNameLayout = "20060102-150405"

var snapshotPattern = regexp.MustCompile(`^ddns-\d{8}-\d{6}\.db$`)

type snapshot struct {
	name string
	when time.Time
}

// snapshotNames parses the directory into the snapshots it holds. Anything
// that does not spell ddns-YYYYMMDD-HHMMSS.db - including one whose digits do
// not name a real moment - is not a snapshot this feature wrote, and is left
// alone: retention may drop its own old copies, not someone else's files.
func snapshotNames(dir string) ([]snapshot, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read the backup directory: %w", err)
	}
	var out []snapshot
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !snapshotPattern.MatchString(name) {
			continue
		}
		digits := name[len("ddns-") : len(name)-len(".db")]
		when, err := time.ParseInLocation(snapshotNameLayout, digits, time.Local)
		if err != nil {
			continue
		}
		out = append(out, snapshot{name: name, when: when})
	}
	return out, nil
}

// retentionSet decides which snapshots survive: the newest of each of the
// last keepDaily days, the oldest of each of the last keepMonthly months -
// the anchor a restore reaches for once the recent days are gone - and the
// newest of all of them, whatever its age: a backup that failed for months
// leaves one file, and that file is the only copy of anything.
func retentionSet(all []snapshot, now time.Time, keepDaily, keepMonthly int) map[string]bool {
	keep := make(map[string]bool)
	if len(all) == 0 {
		return keep
	}

	newest := all[0]
	for _, s := range all[1:] {
		if s.when.After(newest.when) {
			newest = s
		}
	}
	keep[newest.name] = true

	newestByDay := make(map[string]snapshot)
	for _, s := range all {
		day := s.when.Format("2006-01-02")
		if older, ok := newestByDay[day]; !ok || s.when.After(older.when) {
			newestByDay[day] = s
		}
	}
	for i := 0; i < keepDaily; i++ {
		if s, ok := newestByDay[now.AddDate(0, 0, -i).Format("2006-01-02")]; ok {
			keep[s.name] = true
		}
	}

	oldestByMonth := make(map[string]snapshot)
	for _, s := range all {
		month := s.when.Format("2006-01")
		if older, ok := oldestByMonth[month]; !ok || s.when.Before(older.when) {
			oldestByMonth[month] = s
		}
	}
	for i := 0; i < keepMonthly; i++ {
		if s, ok := oldestByMonth[now.AddDate(0, -i, 0).Format("2006-01")]; ok {
			keep[s.name] = true
		}
	}

	return keep
}

// ApplyRetention drops the snapshots the policy does not keep, and returns
// their names.
func ApplyRetention(dir string, now time.Time, keepDaily, keepMonthly int) ([]string, error) {
	all, err := snapshotNames(dir)
	if err != nil {
		return nil, err
	}
	keep := retentionSet(all, now, keepDaily, keepMonthly)

	var removed []string
	for _, s := range all {
		if keep[s.name] {
			continue
		}
		if err := os.Remove(filepath.Join(dir, s.name)); err != nil {
			return removed, fmt.Errorf("remove %s: %w", s.name, err)
		}
		removed = append(removed, s.name)
	}
	sort.Strings(removed)
	return removed, nil
}
