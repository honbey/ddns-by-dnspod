package model

import "testing"

// A list that cannot be read must not take the row it belongs to down with
// it: a task whose notifications are unreadable still has to run and still has
// to appear in the list.
func TestNotificationListScanSurvivesBrokenJSON(t *testing.T) {
	var list NotificationList
	if err := list.Scan("{not json"); err != nil {
		t.Fatalf("a broken list must not fail the scan: %v", err)
	}
	if list != nil {
		t.Fatalf("list = %+v, want none", list)
	}
}

func TestNotificationListScanReadsTheStoredList(t *testing.T) {
	var list NotificationList
	if err := list.Scan(`[{"channel_id":1,"template_id":2,"title":"Moved"}]`); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(list) != 1 || list[0].ChannelID != 1 || list[0].Title != "Moved" {
		t.Fatalf("list = %+v", list)
	}
}

// Backup is a log event, not a template one. If it ever becomes valid here,
// default bindings could silently skip the failure message again.
func TestValidateNotifyEventRejectsBackup(t *testing.T) {
	if err := ValidateNotifyEvent(NotifyEventBackup); err == nil {
		t.Fatal("backup must not be accepted as a template event")
	}
	if _, ok := NotifyEventForOwner(NotifyOwnerBackup); ok {
		t.Fatal("backup must not be resolved through a template binding")
	}
}
