package store

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"

	"ddns-by-dnspod/internal/config"
	"ddns-by-dnspod/internal/model"
)

// schemaMigrations is the versioned list of schema changes, applied by
// gormigrate at startup. Every step runs at most once and records its id in
// the schema_migrations table, so a database can be told which steps it has
// been through and a build never re-runs one it already made.
//
// The rules for changing the schema:
//   - a change gets a new entry with a higher id; an entry that has been
//     applied to any database is never edited, only superseded;
//   - steps are one-way: there are no rollback functions, the same way the
//     guards they call are one-way. Reverting a released step is a new step;
//   - a step must stay a no-op on a database that already has its effect, so
//     a crash between the step and its record, or a step whose guard no longer
//     matches, cannot corrupt what it already did.
//
// 0001 is the baseline: it is the AutoMigrate this build started with, which
// makes a fresh database arrive at the current schema in one step. On a
// database that predates it, the same call only converges the schema - the
// data moves are 0002 through 0006, each guarded by the trace of the old
// shape it removes.
func schemaMigrations(legacy []config.LegacyIPSource) []*gormigrate.Migration {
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
		{
			// The old NOT NULL sub_domain would make every new task insert fail,
			// so it runs after the baseline has given the table its hosts column.
			ID: "0002_task_sub_domain_to_hosts",
			Migrate: func(db *gorm.DB) error {
				return migrateLegacyTaskHosts(db)
			},
		},
		{
			ID: "0003_ip_pool_to_ip_sources",
			Migrate: func(db *gorm.DB) error {
				return migrateIPPoolSetting(db, legacy)
			},
		},
		{
			ID: "0004_public_ip_changes_to_history",
			Migrate: func(db *gorm.DB) error {
				return migratePublicIPHistory(db)
			},
		},
		{
			ID: "0005_notify_bindings_to_json",
			Migrate: func(db *gorm.DB) error {
				return migrateNotifyBindings(db)
			},
		},
		{
			ID: "0006_acme_accounts_to_settings",
			Migrate: func(db *gorm.DB) error {
				return migrateACMEAccounts(db)
			},
		},
	}
}

// migrateDeploymentTables moves the data of the tables this build no longer
// has into their replacements, and drops the empty shells. Each step is
// guarded by what it reads, so a database already migrated runs none of them.
//
// The sources of a configuration file that still lists them are imported too,
// so an upgraded deployment keeps the sources it had instead of finding an
// empty pool.
func migrateDeploymentTables(db *gorm.DB, legacy []config.LegacyIPSource) error {
	if err := migrateIPPoolSetting(db, legacy); err != nil {
		return err
	}
	if err := migratePublicIPHistory(db); err != nil {
		return err
	}
	if err := migrateNotifyBindings(db); err != nil {
		return err
	}
	return migrateACMEAccounts(db)
}

// legacyIPPool is the stored ipdetect.pool value: one ordered list per family.
type legacyIPPool struct {
	V4 []struct {
		URL  string   `json:"url"`
		Path []string `json:"path"`
	} `json:"v4"`
	V6 []struct {
		URL  string   `json:"url"`
		Path []string `json:"path"`
	} `json:"v6"`
}

// migrateIPPoolSetting turns the ipdetect.pool deployment setting into ip_pool
// rows and removes the key. The pool is the only setting that ever lived there
// and the row list now carries what a source needs - a name to recognise it by,
// a state to switch it off - so the JSON blob has nothing left to hold.
//
// The rows and the removal of the key land together: a crash in between would
// leave the setting read but its sources already moved, and the next start
// would drop the rest of them.
//
// A configuration file that still lists its sources under ipdetect is imported
// when the table is empty, so an upgraded deployment keeps them. The file is
// read once: the rows are the only source afterwards.
func migrateIPPoolSetting(db *gorm.DB, legacy []config.LegacyIPSource) error {
	var row model.Setting
	err := db.Where("key = ?", "ipdetect.pool").Take(&row).Error
	if err == gorm.ErrRecordNotFound {
		return importLegacyIPSources(db, legacy)
	}
	if err != nil {
		return fmt.Errorf("read the stored IP pool: %w", err)
	}

	var pool legacyIPPool
	if err := json.Unmarshal([]byte(row.Value), &pool); err != nil {
		// The key is kept: the value may still be readable by a person, and
		// dropping it would throw away the only copy of the sources. The server
		// starts anyway - a pool that cannot be read leaves the sources empty,
		// and the page that repairs them has to be reachable for that to help.
		// A configuration file that still lists its sources fills the gap.
		slog.Error("the stored IP pool is not readable, keeping it for repair", "error", err)
		return importLegacyIPSources(db, legacy)
	}

	err = db.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&model.IPSource{}).Count(&count).Error; err != nil {
			return fmt.Errorf("count IP sources: %w", err)
		}
		// Sources already in the table mean the migration ran before and the
		// rows are there; only the key was left behind.
		if count == 0 {
			for _, family := range []struct {
				name string
				list []struct {
					URL  string   `json:"url"`
					Path []string `json:"path"`
				}
			}{{model.IPFamilyV4, pool.V4}, {model.IPFamilyV6, pool.V6}} {
				for _, src := range family.list {
					source := model.IPSource{
						Name:   sourceName(src.URL),
						URL:    src.URL,
						Family: family.name,
						Path:   strings.Join(src.Path, "."),
						Status: true,
					}
					if err := tx.Create(&source).Error; err != nil {
						return fmt.Errorf("migrate an IP source: %w", err)
					}
				}
			}
		}
		if err := tx.Where("key = ?", "ipdetect.pool").Delete(&model.Setting{}).Error; err != nil {
			return fmt.Errorf("drop the stored IP pool: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	slog.Info("migrated the stored IP address pool into the source table")
	return nil
}

// importLegacyIPSources writes the sources of a configuration file that still
// lists them, when the table has none. An empty table is what a deployment
// that never used the settings page looks like, and the file is the only place
// its sources are.
func importLegacyIPSources(db *gorm.DB, legacy []config.LegacyIPSource) error {
	if len(legacy) == 0 {
		return nil
	}

	var count int64
	if err := db.Model(&model.IPSource{}).Count(&count).Error; err != nil {
		return fmt.Errorf("count IP sources: %w", err)
	}
	if count > 0 {
		return nil
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		for _, src := range legacy {
			source := model.IPSource{
				Name:   sourceName(src.URL),
				URL:    src.URL,
				Family: src.Family,
				Path:   strings.Join(src.Path, "."),
				Status: true,
			}
			if err := tx.Create(&source).Error; err != nil {
				return fmt.Errorf("import an IP source: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	slog.Info("imported the configured IP address pool into the source table", "sources", len(legacy))
	return nil
}

// sourceName is what a source is called in the table: the host it lives on,
// which says more at a glance than the whole URL.
func sourceName(rawURL string) string {
	if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
		return u.Host
	}
	return rawURL
}

// legacyIPChange is the dropped public_ip_changes row: one change event, where
// duration_sec described the lifetime of old_ip.
type legacyIPChange struct {
	ID          uint
	Family      string
	OldIP       string
	NewIP       string
	DurationSec *int64
	CreatedAt   time.Time
}

// migratePublicIPHistory rebuilds the change-event rows into the address
// periods public_ip_history keeps: each row is one address and when it took
// effect, with the duration written into the row being replaced.
//
// Old rows chain through old_ip = previous new_ip. Walking them in order turns
// every new_ip into a period starting at the row's instant; a period ends when
// the next one starts. The address before the first row survives as a period
// too when the row still carries its lifetime.
func migratePublicIPHistory(db *gorm.DB) error {
	if !db.Migrator().HasTable("public_ip_changes") {
		return nil
	}

	var rows []legacyIPChange
	if err := db.Table("public_ip_changes").
		Order("family, created_at, id").
		Scan(&rows).Error; err != nil {
		return fmt.Errorf("read the legacy IP changes: %w", err)
	}

	byFamily := make(map[string][]legacyIPChange, 2)
	for _, row := range rows {
		byFamily[row.Family] = append(byFamily[row.Family], row)
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		for family, list := range byFamily {
			periods := make([]model.PublicIPHistory, 0, len(list)+1)
			for i, row := range list {
				if i == 0 && row.OldIP != "" && row.DurationSec != nil {
					// The address the first change replaced: its lifetime is
					// known, so its start is the change instant minus it.
					start := row.CreatedAt.Add(-time.Duration(*row.DurationSec) * time.Second)
					periods = append(periods, model.PublicIPHistory{
						Family: family, IP: row.OldIP, CreatedAt: start,
					})
				}
				periods = append(periods, model.PublicIPHistory{
					Family: family, IP: row.NewIP, CreatedAt: row.CreatedAt,
				})
			}
			// A period's lifetime is the gap to the next one; the newest
			// address is still in place and keeps no duration.
			for i := range periods {
				if i+1 < len(periods) {
					sec := int64(periods[i+1].CreatedAt.Sub(periods[i].CreatedAt).Seconds())
					periods[i].DurationSec = &sec
				}
			}
			if len(periods) > 0 {
				if err := tx.CreateInBatches(periods, 200).Error; err != nil {
					return fmt.Errorf("write the public %s history: %w", family, err)
				}
			}
		}
		if err := tx.Migrator().DropTable("public_ip_changes"); err != nil {
			return fmt.Errorf("drop the legacy IP changes: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	slog.Info("migrated the public IP history", "families", len(byFamily))
	return nil
}

// legacyNotifyBinding is the dropped notify_bindings row.
type legacyNotifyBinding struct {
	OwnerType  string
	OwnerID    uint
	ChannelID  uint
	TemplateID uint
	Title      string
	Tags       string
	Headers    string
}

// migrateNotifyBindings folds the binding rows into the notifications JSON
// column on their task or certificate. A binding was never worth a table of
// its own: it is worthless without its owner and is only ever read alongside
// it.
func migrateNotifyBindings(db *gorm.DB) error {
	if !db.Migrator().HasTable("notify_bindings") {
		return nil
	}

	var rows []legacyNotifyBinding
	if err := db.Table("notify_bindings").
		Order("owner_type, owner_id, id").
		Scan(&rows).Error; err != nil {
		return fmt.Errorf("read the legacy notification bindings: %w", err)
	}

	type ownerKey struct {
		ownerType string
		ownerID   uint
	}
	lists := make(map[ownerKey]model.NotificationList, 8)
	for _, row := range rows {
		key := ownerKey{row.OwnerType, row.OwnerID}
		ref := model.NotificationRef{
			ChannelID:  row.ChannelID,
			TemplateID: row.TemplateID,
			Title:      row.Title,
			Tags:       row.Tags,
		}
		if row.Headers != "" {
			_ = json.Unmarshal([]byte(row.Headers), &ref.Headers)
		}
		lists[key] = append(lists[key], ref)
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		for key, list := range lists {
			// Only the two owners that exist: a row of another kind would
			// otherwise be written onto a task that never had it.
			var table string
			switch key.ownerType {
			case model.NotifyOwnerTask:
				table = "ddns_tasks"
			case model.NotifyOwnerCertificate:
				table = "certificates"
			default:
				slog.Warn("a notification binding names an unknown owner, skipping it",
					"owner_type", key.ownerType, "owner_id", key.ownerID)
				continue
			}
			encoded, err := list.Value()
			if err != nil {
				return fmt.Errorf("encode the notifications of %s %d: %w", key.ownerType, key.ownerID, err)
			}
			if err := tx.Exec("UPDATE "+table+" SET notifications = ? WHERE id = ?", encoded, key.ownerID).Error; err != nil {
				return fmt.Errorf("write the notifications of %s %d: %w", key.ownerType, key.ownerID, err)
			}
		}
		if err := tx.Migrator().DropTable("notify_bindings"); err != nil {
			return fmt.Errorf("drop the legacy notification bindings: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	slog.Info("migrated the notification bindings", "owners", len(lists))
	return nil
}

// legacyACMEAccount is the dropped acme_accounts row.
//
// The Email column of that table is deliberately not carried over: the contact
// address a registration sends is the one in the configuration file
// (acme.email), and nothing reads the column this replaces.
type legacyACMEAccount struct {
	Directory  string
	Key        string
	KeyHint    string
	AccountURL string
}

// migrateACMEAccounts moves the stored ACME account keys into the settings
// table. The account is one key per directory - deployment state, not
// something with a lifecycle of its own - and the settings rows already carry
// exactly that.
func migrateACMEAccounts(db *gorm.DB) error {
	if !db.Migrator().HasTable("acme_accounts") {
		return nil
	}

	var rows []legacyACMEAccount
	if err := db.Table("acme_accounts").
		Order("id").
		Scan(&rows).Error; err != nil {
		return fmt.Errorf("read the legacy ACME accounts: %w", err)
	}

	// The store and the drop land together: a crash in between would leave the
	// table in place, and the next start would copy its rows over the setting
	// that already holds them.
	err := db.Transaction(func(tx *gorm.DB) error {
		if len(rows) > 0 {
			type accountEntry struct {
				Key        string `json:"key"`
				KeyHint    string `json:"key_hint"`
				AccountURL string `json:"account_url"`
			}
			accounts := make(map[string]accountEntry, len(rows))
			for _, row := range rows {
				accounts[row.Directory] = accountEntry{
					Key:        row.Key,
					KeyHint:    row.KeyHint,
					AccountURL: row.AccountURL,
				}
			}
			encoded, err := json.Marshal(accounts)
			if err != nil {
				return fmt.Errorf("encode the ACME accounts: %w", err)
			}
			if err := tx.Save(&model.Setting{Key: AcmeAccountSettingKey, Value: string(encoded)}).Error; err != nil {
				return fmt.Errorf("store the ACME accounts: %w", err)
			}
		}
		if err := tx.Migrator().DropTable("acme_accounts"); err != nil {
			return fmt.Errorf("drop the legacy ACME accounts: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	slog.Info("migrated the ACME accounts", "accounts", len(rows))
	return nil
}

// migrateLegacyTaskHosts moves the single sub_domain of an older task row into
// the hosts list, then drops the column.
//
// AutoMigrate only adds columns, so the old NOT NULL column would make every
// new task insert fail. The drop succeeds on modern SQLite; the rebuild is the
// fallback for a database where an index or view still references the column.
func migrateLegacyTaskHosts(db *gorm.DB) error {
	if !db.Migrator().HasColumn(&model.DDNSTask{}, "sub_domain") {
		return nil
	}
	// A table rebuild rewrites rows, and the foreign key would reject a copy
	// whose parent is being rebuilt alongside it.
	_ = db.Exec("PRAGMA foreign_keys=OFF").Error
	defer func() {
		_ = db.Exec("PRAGMA foreign_keys=ON").Error
	}()
	if !db.Migrator().HasColumn(&model.DDNSTask{}, "hosts") {
		if err := db.Exec("ALTER TABLE ddns_tasks ADD COLUMN hosts text").Error; err != nil {
			return fmt.Errorf("add the hosts column: %w", err)
		}
	}

	type legacyRow struct {
		ID        uint
		SubDomain string
	}
	var rows []legacyRow
	if err := db.Raw("SELECT id, sub_domain FROM ddns_tasks WHERE hosts IS NULL OR hosts = ''").
		Scan(&rows).Error; err != nil {
		return fmt.Errorf("read the legacy hosts: %w", err)
	}
	for _, row := range rows {
		host := strings.TrimSpace(row.SubDomain)
		if host == "" {
			host = "@"
		}
		encoded, err := json.Marshal(model.HostList{host})
		if err != nil {
			return fmt.Errorf("encode the host of task %d: %w", row.ID, err)
		}
		if err := db.Exec("UPDATE ddns_tasks SET hosts = ? WHERE id = ?", string(encoded), row.ID).Error; err != nil {
			return fmt.Errorf("backfill the hosts of task %d: %w", row.ID, err)
		}
	}
	// A row added between the two statements above would still have no hosts;
	// there is no writer before the server starts, but an empty list is a safer
	// leftover than NULL.
	if err := db.Exec("UPDATE ddns_tasks SET hosts = '[]' WHERE hosts IS NULL").Error; err != nil {
		return fmt.Errorf("normalise empty hosts: %w", err)
	}

	if err := db.Exec("ALTER TABLE ddns_tasks DROP COLUMN sub_domain").Error; err != nil {
		slog.Warn("could not drop ddns_tasks.sub_domain, rebuilding the table", "error", err)
		return rebuildTaskTable(db)
	}
	return nil
}

// rebuildTaskTable is the SQLite 12-step fallback for a column drop the engine
// refuses. Renaming the old table and asking AutoMigrate for a fresh one keeps
// the schema, foreign key and indexes exactly as the model declares them.
func rebuildTaskTable(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("ALTER TABLE ddns_tasks RENAME TO ddns_tasks_legacy").Error; err != nil {
			return fmt.Errorf("rename the old task table: %w", err)
		}
		if err := tx.AutoMigrate(&model.DDNSTask{}); err != nil {
			return fmt.Errorf("create the task table: %w", err)
		}
		columns := "id, account_id, domain, hosts, record_type, record_line, ttl, enabled, cron_expr, current_ip, ip_since, last_run_at, last_status, last_message, fail_count, notify_on_change, created_at, updated_at"
		if err := tx.Exec("INSERT INTO ddns_tasks (" + columns + ") SELECT " + columns + " FROM ddns_tasks_legacy").Error; err != nil {
			return fmt.Errorf("copy the task rows: %w", err)
		}
		if err := tx.Exec("DROP TABLE ddns_tasks_legacy").Error; err != nil {
			return fmt.Errorf("drop the old task table: %w", err)
		}
		return nil
	})
}
