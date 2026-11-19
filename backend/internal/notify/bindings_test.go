package notify

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"ddns-by-dnspod/internal/model"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	if err := db.AutoMigrate(
		&model.NotifyChannel{}, &model.NotifyTemplate{},
		&model.DDNSTask{}, &model.Certificate{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func seedChannelAndTemplate(t *testing.T, db *gorm.DB, event string) (model.NotifyChannel, model.NotifyTemplate) {
	t.Helper()
	channel := model.NotifyChannel{Name: "hook", Type: model.ChannelWebhook, Enabled: true, Config: `{"url":"https://example.com"}`}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}
	template := model.NotifyTemplate{Name: "body", Event: event, Body: "{{.Content}}"}
	if err := db.Create(&template).Error; err != nil {
		t.Fatalf("create template: %v", err)
	}
	return channel, template
}

func TestResolveRejectsAMismatchedTemplateEvent(t *testing.T) {
	db := testDB(t)
	channel, template := seedChannelAndTemplate(t, db, model.NotifyEventCertificate)

	_, err := Resolve(db, model.NotifyOwnerTask, []BindingInput{{
		ChannelID:  channel.ID,
		TemplateID: template.ID,
	}})
	if err == nil {
		t.Fatal("a certificate template must not be bound to a DDNS task")
	}
}

func TestResolveRejectsDuplicateChannelsAndReservedHeaders(t *testing.T) {
	db := testDB(t)
	channel, template := seedChannelAndTemplate(t, db, model.NotifyEventDDNS)

	if _, err := Resolve(db, model.NotifyOwnerTask, []BindingInput{
		{ChannelID: channel.ID, TemplateID: template.ID},
		{ChannelID: channel.ID, TemplateID: template.ID},
	}); err == nil {
		t.Fatal("the same channel twice must be refused")
	}

	if _, err := Resolve(db, model.NotifyOwnerTask, []BindingInput{{
		ChannelID:  channel.ID,
		TemplateID: template.ID,
		Headers:    map[string]string{"Authorization": "secret"},
	}}); err == nil {
		t.Fatal("a reserved header must be refused")
	}
}

func TestResolveAndLoadRoundTrip(t *testing.T) {
	db := testDB(t)
	channel, template := seedChannelAndTemplate(t, db, model.NotifyEventDDNS)

	refs, err := Resolve(db, model.NotifyOwnerTask, []BindingInput{{
		ChannelID:  channel.ID,
		TemplateID: template.ID,
		Title:      "Address changed",
		Tags:       "house",
		Headers:    map[string]string{"X-Trace": "abc"},
	}})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}

	// The resolved list is what an owner row stores; loading turns it back
	// into sendable references with the channel and template rows attached.
	loaded, err := Load(db, map[uint]model.NotificationList{7: refs})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded[7]) != 1 {
		t.Fatalf("references = %d, want 1", len(loaded[7]))
	}
	got := loaded[7][0]
	if got.Ref.Title != "Address changed" || got.Ref.Headers["X-Trace"] != "abc" {
		t.Fatalf("unexpected reference: %+v", got.Ref)
	}
	if got.Channel.ID != channel.ID || got.Template.ID != template.ID {
		t.Fatalf("reference did not load its rows: %+v", got)
	}

	// An empty list resolves to no references, so nothing is sent.
	empty, err := Resolve(db, model.NotifyOwnerTask, nil)
	if err != nil {
		t.Fatalf("resolve empty: %v", err)
	}
	loaded, err = Load(db, map[uint]model.NotificationList{7: empty})
	if err != nil {
		t.Fatalf("load empty: %v", err)
	}
	if len(loaded[7]) != 0 {
		t.Fatalf("references = %d, want 0", len(loaded[7]))
	}
}

// A row whose stored list cannot be read must not stop the scan: one broken
// cell would otherwise keep every channel from being deleted.
func TestUsageSkipsUnreadableRows(t *testing.T) {
	db := testDB(t)
	channel, template := seedChannelAndTemplate(t, db, model.NotifyEventDDNS)

	if err := db.Exec(
		"UPDATE ddns_tasks SET notifications = ? WHERE id = ?", "{not json", 1,
	).Error; err != nil {
		t.Fatalf("break the stored list: %v", err)
	}

	channels, templates, err := Usage(db, []uint{channel.ID}, []uint{template.ID})
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if channels[channel.ID] != 0 || templates[template.ID] != 0 {
		t.Fatalf("usage = %v / %v, want none", channels, templates)
	}
}
