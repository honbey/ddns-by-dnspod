package model

import "testing"

// The table names are the baseline schema: the migration creates these exact
// tables and the store addresses them by name. Renaming a TableName method
// would compile and pass every test that goes through the ORM, so the names
// are pinned here where a schema change has to be a deliberate edit.
func TestTableNamesMatchTheBaselineSchema(t *testing.T) {
	cases := []struct {
		name  string
		model interface{ TableName() string }
		want  string
	}{
		{"accounts", Account{}, "accounts"},
		{"tasks", DDNSTask{}, "ddns_tasks"},
		{"history", DDNSHistory{}, "ddns_history"},
		{"public IP history", PublicIPHistory{}, "public_ip_history"},
		{"notification channels", NotifyChannel{}, "notify_channels"},
		{"notification log", NotificationLog{}, "notification_log"},
		{"notification templates", NotifyTemplate{}, "notify_templates"},
		{"IP sources", IPSource{}, "ip_pool"},
		{"API keys", APIKey{}, "api_keys"},
		{"certificates", Certificate{}, "certificates"},
		{"settings", Setting{}, "settings"},
	}
	for _, tc := range cases {
		if got := tc.model.TableName(); got != tc.want {
			t.Errorf("%s: TableName() = %q, want %q", tc.name, got, tc.want)
		}
	}
}
