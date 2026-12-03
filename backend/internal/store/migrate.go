package store

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"

	"ddns-by-dnspod/internal/model"
)

// schemaMigrations is the versioned list of schema changes, applied by
// gormigrate at startup. Every step runs at most once and records its id in
// the schema_migrations table, so a database can be told which steps it has
// been through and a build never re-runs one it already made.
//
// The rules for changing the schema:
//   - a change gets a new entry with a higher, descriptive id; an entry that
//     has been applied to any database is never edited, only superseded;
//   - steps are one-way: there are no rollback functions. Reverting a
//     released step is a new step;
//   - a step must stay a no-op on a database that already has its effect, so
//     a crash between the step and its record cannot corrupt what it did.
//
// 0001 is the baseline: the AutoMigrate this build started with, which makes
// a fresh database arrive at the current schema in one step. Databases from
// before versioning are rebuilt rather than migrated - the data is small and
// disposable, so carrying old shapes forward is not worth the complexity.
//
// Future schema changes are appended below the baseline. Nothing else has to
// change: the startup wiring takes this list as-is.
func schemaMigrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		{
			ID: "0001_baseline",
			Migrate: func(db *gorm.DB) error {
				return db.AutoMigrate(
					&model.Account{},
					&model.DDNSTask{},
					&model.DDNSHistory{},
					&model.PublicIPHistory{},
					&model.NotifyChannel{},
					&model.NotifyTemplate{},
					&model.NotificationLog{},
					&model.IPSource{},
					&model.APIKey{},
					&model.Certificate{},
					&model.Setting{},
				)
			},
		},
		// New versions go here, with a higher descriptive ID.
	}
}
