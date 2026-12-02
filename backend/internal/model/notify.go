package model

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"
)

// Owner types a notification list can attach to.
const (
	NotifyOwnerTask        = "task"
	NotifyOwnerCertificate = "certificate"
	NotifyOwnerBackup      = "backup"
)

// HeaderMap is the extra headers one notification sends, stored as JSON text.
type HeaderMap map[string]string

func (h HeaderMap) Value() (driver.Value, error) {
	if len(h) == 0 {
		return "{}", nil
	}
	raw, err := json.Marshal(h)
	if err != nil {
		return nil, fmt.Errorf("encode headers: %w", err)
	}
	return string(raw), nil
}

func (h *HeaderMap) Scan(value any) error {
	var raw []byte
	switch v := value.(type) {
	case nil:
		*h = nil
		return nil
	case string:
		raw = []byte(v)
	case []byte:
		raw = v
	default:
		return fmt.Errorf("scan headers: unsupported value type %T", value)
	}
	if len(raw) == 0 || string(raw) == "null" {
		*h = nil
		return nil
	}
	var parsed map[string]string
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return fmt.Errorf("decode headers: %w", err)
	}
	*h = parsed
	return nil
}

// NotificationRef is one channel a task or certificate notifies, with the
// template and extras chosen for that owner. The list lives as a JSON column on
// the owner row: a notification setup is worthless once its task is gone, so it
// is stored with the task rather than in a table of its own.
type NotificationRef struct {
	ChannelID  uint      `json:"channel_id"`
	TemplateID uint      `json:"template_id"`
	Title      string    `json:"title,omitempty"`
	Tags       string    `json:"tags,omitempty"`
	Headers    HeaderMap `json:"headers,omitempty"`
}

// NotificationList is the stored JSON array of NotificationRef on a
// ddns_tasks or certificates row.
type NotificationList []NotificationRef

func (n NotificationList) Value() (driver.Value, error) {
	if len(n) == 0 {
		return "[]", nil
	}
	raw, err := json.Marshal(n)
	if err != nil {
		return nil, fmt.Errorf("encode notifications: %w", err)
	}
	return string(raw), nil
}

func (n *NotificationList) Scan(value any) error {
	var raw []byte
	switch v := value.(type) {
	case nil:
		*n = nil
		return nil
	case string:
		raw = []byte(v)
	case []byte:
		raw = v
	default:
		return fmt.Errorf("scan notifications: unsupported value type %T", value)
	}
	if len(raw) == 0 || string(raw) == "null" {
		*n = nil
		return nil
	}
	var parsed []NotificationRef
	if err := json.Unmarshal(raw, &parsed); err != nil {
		// A list that cannot be read is treated as no list at all: failing
		// here would take the whole row down with it, and a task that cannot be
		// read is a task that neither runs nor appears in the list.
		slog.Warn("a stored notification list cannot be read, treating it as empty", "error", err)
		*n = nil
		return nil
	}
	*n = parsed
	return nil
}

// Delivery statuses of one notification send.
const (
	NotifyLogSent    = "SENT"
	NotifyLogFailed  = "FAIL"
	NotifyLogSkipped = "SKIPPED"
)

// NotificationLog is one attempt to deliver one message to one channel.
//
// It exists because a failed send used to be only a log line: "my phone did
// not ring" is otherwise indistinguishable from "the address did not change".
// ChannelName is a snapshot taken at send time, so a row stays readable after
// the channel it names is deleted.
type NotificationLog struct {
	ID        uint   `json:"id" gorm:"primarykey"`
	OwnerType string `json:"owner_type" gorm:"size:16;not null;index"`
	OwnerID   *uint  `json:"owner_id" gorm:"index"`
	Event     string `json:"event" gorm:"size:32;not null"`
	// ChannelID is a historical reference, not a live link: the row keeps the
	// name and type it was sent through (see ChannelName), so this may name a
	// channel that has since been deleted. Nothing joins on it.
	ChannelID   uint      `json:"channel_id" gorm:"index"`
	ChannelName string    `json:"channel_name" gorm:"size:64"`
	ChannelType string    `json:"channel_type" gorm:"size:32"`
	TemplateID  uint      `json:"template_id"`
	Status      string    `json:"status" gorm:"size:16;not null"`
	Error       string    `json:"error" gorm:"size:512"`
	CreatedAt   time.Time `json:"created_at" gorm:"index"`
}

// TableName specifies the table name
func (NotificationLog) TableName() string { return "notification_log" }

// NotifyTemplate is a message body for one event. The title, tags and headers
// belong to the notification reference, not here: the same wording may be sent
// with different subjects and to different channels.
type NotifyTemplate struct {
	ID        uint      `json:"id" gorm:"primarykey"`
	Name      string    `json:"name" gorm:"size:64;not null;uniqueIndex"`
	Event     string    `json:"event" gorm:"size:32;not null;index"`
	Body      string    `json:"body" gorm:"type:text;not null"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName specifies the table name
func (NotifyTemplate) TableName() string { return "notify_templates" }

// NotifyEventForOwner returns the event notifications under this owner type send.
func NotifyEventForOwner(ownerType string) (string, bool) {
	switch ownerType {
	case NotifyOwnerTask:
		return NotifyEventDDNS, true
	case NotifyOwnerCertificate:
		return NotifyEventCertificate, true
	}
	// Backup intentionally has no case: it sends a built-in message and is
	// never resolved through template bindings.
	return "", false
}

// ValidateNotifyEvent reports whether a template event is one of the two
// templates may use. The backup log event is deliberately not valid here.
func ValidateNotifyEvent(event string) error {
	switch event {
	case NotifyEventDDNS, NotifyEventCertificate:
		return nil
	}
	return fmt.Errorf("unsupported notification event %q", event)
}
