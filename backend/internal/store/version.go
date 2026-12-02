package store

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
)

// AppVersionSettingKey is the settings row holding the version of the last
// build that ran the schema migrations against this database.
const AppVersionSettingKey = "app.version"

// semverParts splits a version into its numeric major.minor.patch. A build
// suffix after a dash is ignored: it names a pre-release, not a different
// order of the releases, and a version that has fewer than three numeric
// parts is not one this guard can compare.
func semverParts(version string) (major, minor, patch int, ok bool) {
	v := strings.TrimSpace(version)
	if i := strings.IndexByte(v, '-'); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return 0, 0, 0, false
	}
	nums := make([]int, 3)
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return 0, 0, 0, false
		}
		nums[i] = n
	}
	return nums[0], nums[1], nums[2], true
}

// compareVersions orders two parsed versions: -1 when a is older, 0 when they
// are the same release, 1 when a is newer.
func compareVersions(a, b [3]int) int {
	for i := range a {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// CheckAppVersion refuses to start when this database was migrated by a newer
// release than the one running, and otherwise records the running version in
// the settings table.
//
// The refusal is the downgrade protection: an older binary would open a
// schema it does not know, and the last thing a failed upgrade needs is a
// build that keeps writing to a database it cannot read fully. The record is
// what an operator uses to see, without opening the file, which build a
// backup was taken with.
//
// A build that cannot say its version in numbers (the dev default) never
// refuses and never stamps: it cannot compare, and stamping its name over
// the one a release left would destroy the record the guard reads.
func (s *Store) CheckAppVersion(ctx context.Context, version string) error {
	stored, found, err := s.Setting(ctx, AppVersionSettingKey)
	if err != nil {
		return err
	}

	curMajor, curMinor, curPatch, curOK := semverParts(version)
	if curOK && found {
		dbMajor, dbMinor, dbPatch, dbOK := semverParts(stored)
		if dbOK && compareVersions([3]int{dbMajor, dbMinor, dbPatch}, [3]int{curMajor, curMinor, curPatch}) > 0 {
			return fmt.Errorf(
				"the database was migrated by version %s, which is newer than this build's %s: upgrade the build, or restore a backup taken before that version",
				stored, version,
			)
		}
	}

	if found && stored != version {
		slog.Info("the database carries the version of another build", "database", stored, "build", version)
	}

	if !curOK {
		return nil
	}
	if !found || stored != version {
		return s.SaveSetting(ctx, AppVersionSettingKey, version)
	}
	return nil
}
