package notify

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"ddns-by-dnspod/internal/model"
	"ddns-by-dnspod/internal/notifier"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	if err := db.AutoMigrate(
		&model.NotifyChannel{}, &model.NotifyTemplate{}, &model.Setting{},
		&model.DDNSTask{}, &model.Certificate{}, &model.NotificationLog{},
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

// A default is shared by the DDNS and certificate paths, so it may name a
// template for either event, or none at all to send the built-in message.
func TestResolveDefaultsAcceptsEitherEventAndNoTemplate(t *testing.T) {
	db := testDB(t)
	channel, certificateTemplate := seedChannelAndTemplate(t, db, model.NotifyEventCertificate)

	refs, err := ResolveDefaults(db, []BindingInput{{ChannelID: channel.ID}})
	if err != nil {
		t.Fatalf("a default without a template was refused: %v", err)
	}
	if len(refs) != 1 || refs[0].TemplateID != 0 {
		t.Fatalf("refs = %+v, want the channel with no template", refs)
	}

	if _, err := ResolveDefaults(db, []BindingInput{{
		ChannelID:  channel.ID,
		TemplateID: certificateTemplate.ID,
	}}); err != nil {
		t.Fatalf("a certificate template was refused as a default: %v", err)
	}
}

// The defaults are a third owner: deleting a channel or template they name
// would stop every notification that falls back to them, with no row left to
// explain why.
func TestUsageCountsTheDefaultBindings(t *testing.T) {
	db := testDB(t)
	channel, template := seedChannelAndTemplate(t, db, model.NotifyEventDDNS)

	refs, err := ResolveDefaults(db, []BindingInput{{
		ChannelID:  channel.ID,
		TemplateID: template.ID,
	}})
	if err != nil {
		t.Fatalf("resolve defaults: %v", err)
	}
	if err := SaveDefaults(db, refs); err != nil {
		t.Fatalf("save defaults: %v", err)
	}

	channels, templates, err := Usage(db, []uint{channel.ID}, []uint{template.ID})
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if channels[channel.ID] != 1 || templates[template.ID] != 1 {
		t.Fatalf("usage = %v / %v, want the default binding counted", channels, templates)
	}
}

func TestSaveAndLoadDefaultsResolvesTheRows(t *testing.T) {
	db := testDB(t)
	channel, template := seedChannelAndTemplate(t, db, model.NotifyEventDDNS)

	refs, err := ResolveDefaults(db, []BindingInput{{
		ChannelID:  channel.ID,
		TemplateID: template.ID,
		Title:      "default title",
	}})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if err := SaveDefaults(db, refs); err != nil {
		t.Fatalf("save: %v", err)
	}

	loaded, err := LoadDefaults(db)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded) != 1 || loaded[0].Channel.ID != channel.ID ||
		loaded[0].Template.ID != template.ID || loaded[0].Ref.Title != "default title" {
		t.Fatalf("loaded = %+v", loaded)
	}

	// An empty list is stored as an empty array, which reads back as no
	// defaults rather than as an error.
	if err := SaveDefaults(db, model.NotificationList{}); err != nil {
		t.Fatalf("save empty: %v", err)
	}
	loaded, err = LoadDefaults(db)
	if err != nil || len(loaded) != 0 {
		t.Fatalf("loaded after clearing = %+v, %v", loaded, err)
	}
}

// A bounded fan-out must not turn into an unbounded duration: when the run's
// budget is already spent, no send is started and each skipped channel gets a
// row explaining why.
//
// The hook counts what actually reaches it, and the loopback address is
// allowed on purpose: without that the sender's private-address guard would
// reject a regression before it hit the counter, and the test would pass on an
// implementation that still tried to send.
func TestDeliverSkipsWhenTheBudgetIsSpent(t *testing.T) {
	db := testDB(t)

	var hits atomic.Int32
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer hook.Close()

	channel := model.NotifyChannel{
		Name: "hook", Type: model.ChannelWebhook, Enabled: true,
		Config: `{"url":"` + hook.URL + `"}`,
	}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}
	bindings := []Loaded{{
		Ref:     model.NotificationRef{ChannelID: channel.ID},
		Channel: channel,
	}}
	sender := notifier.New(nil, notifier.Config{AllowPrivate: []string{"127.0.0.0/8"}})
	msg := notifier.Message{Event: model.NotifyEventDDNS, Title: "test", Content: "test"}

	Deliver(db, sender, model.NotifyOwnerTask, 7, bindings, msg, time.Now().Add(-time.Second))

	if got := hits.Load(); got != 0 {
		t.Fatalf("a spent budget must not send, got %d request(s)", got)
	}
	var rows []model.NotificationLog
	if err := db.Find(&rows).Error; err != nil {
		t.Fatalf("read the log: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("log rows = %d, want one skipped row", len(rows))
	}
	if rows[0].Status != model.NotifyLogSkipped || !strings.Contains(rows[0].Error, "budget") {
		t.Fatalf("row = %+v, want SKIPPED with the budget reason", rows[0])
	}
	if rows[0].OwnerID == nil || *rows[0].OwnerID != 7 {
		t.Fatalf("owner = %v, want 7", rows[0].OwnerID)
	}
}

// A SKIPPED row has to say why: the delivery page exists to answer exactly
// that question, and a blank reason is indistinguishable from a lost write.
func TestDeliverRecordsWhyItSkipped(t *testing.T) {
	for _, tc := range []struct {
		name       string
		disabled   bool
		event      string
		wantReason string
	}{
		{name: "disabled channel", disabled: true, event: model.NotifyEventDDNS, wantReason: "the channel is disabled"},
		{name: "template for another event", event: model.NotifyEventCertificate, wantReason: "the template is for the"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testDB(t)
			channel, template := seedChannelAndTemplate(t, db, tc.event)
			if tc.disabled {
				channel.Enabled = false
				if err := db.Save(&channel).Error; err != nil {
					t.Fatalf("disable the channel: %v", err)
				}
			}
			bindings := []Loaded{{
				Ref:      model.NotificationRef{ChannelID: channel.ID, TemplateID: template.ID},
				Channel:  channel,
				Template: template,
			}}
			msg := notifier.Message{Event: model.NotifyEventDDNS, Title: "test", Content: "test"}
			Deliver(db, notifier.New(nil, notifier.Config{}), model.NotifyOwnerTask, 1,
				bindings, msg, time.Now().Add(time.Minute))

			var row model.NotificationLog
			if err := db.First(&row).Error; err != nil {
				t.Fatalf("read the log: %v", err)
			}
			if row.Status != model.NotifyLogSkipped || !strings.Contains(row.Error, tc.wantReason) {
				t.Fatalf("row = %+v, want SKIPPED with %q", row, tc.wantReason)
			}
		})
	}
}
