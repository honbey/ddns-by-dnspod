package store

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"ddns-by-dnspod/internal/model"
)

// AcmeAccountSettingKey is the settings row holding this deployment's ACME
// account keys: one entry per directory, with the encrypted key and where the
// CA registered it. The account is deployment state, not a resource with a
// lifecycle of its own, so a key-value row carries it fine.
const AcmeAccountSettingKey = "acme.account"

// Setting reads one deployment setting. The boolean reports whether the key
// exists, so callers can tell "not saved yet" from an empty value.
func (s *Store) Setting(ctx context.Context, key string) (string, bool, error) {
	var row model.Setting
	err := s.db.WithContext(ctx).Where("key = ?", key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read setting %q: %w", key, err)
	}
	return row.Value, true, nil
}

// SaveSetting inserts or replaces one deployment setting.
func (s *Store) SaveSetting(ctx context.Context, key, value string) error {
	row := model.Setting{Key: key, Value: value}
	if err := s.db.WithContext(ctx).Save(&row).Error; err != nil {
		return fmt.Errorf("save setting %q: %w", key, err)
	}
	return nil
}
