package model

import "time"

// Setting is one deployment setting stored in the database.
//
// A key/value row rather than a typed column per setting: deployment settings
// arrive one at a time, and each new one would otherwise be its own migration.
// Value holds JSON text; the package that owns a key defines its shape.
type Setting struct {
	Key       string    `json:"key" gorm:"primaryKey;size:64"`
	Value     string    `json:"value" gorm:"type:text;not null"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName specifies the table name
func (Setting) TableName() string { return "settings" }
