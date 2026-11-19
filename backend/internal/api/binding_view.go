package api

import (
	"gorm.io/gorm"

	"ddns-by-dnspod/internal/model"
	"ddns-by-dnspod/internal/notify"
)

// bindingView is one channel+template selection as the SPA edits it, with the
// names resolved so the dialog does not have to fetch them again.
type bindingView struct {
	ChannelID     uint              `json:"channel_id"`
	ChannelName   string            `json:"channel_name"`
	ChannelType   string            `json:"channel_type"`
	TemplateID    uint              `json:"template_id"`
	TemplateName  string            `json:"template_name"`
	TemplateEvent string            `json:"template_event"`
	Title         string            `json:"title"`
	Tags          string            `json:"tags"`
	Headers       map[string]string `json:"headers"`
}

func bindingViewOf(loaded notify.Loaded) bindingView {
	headers := map[string]string(loaded.Ref.Headers)
	if headers == nil {
		headers = map[string]string{}
	}
	return bindingView{
		ChannelID:     loaded.Channel.ID,
		ChannelName:   loaded.Channel.Name,
		ChannelType:   loaded.Channel.Type,
		TemplateID:    loaded.Template.ID,
		TemplateName:  loaded.Template.Name,
		TemplateEvent: loaded.Template.Event,
		Title:         loaded.Ref.Title,
		Tags:          loaded.Ref.Tags,
		Headers:       headers,
	}
}

// loadBindingViews resolves the notification lists of several owners in one
// query per table. A missing owner simply has no entry; callers turn that into
// an empty list.
func loadBindingViews(db *gorm.DB, lists map[uint]model.NotificationList) (map[uint][]bindingView, error) {
	loaded, err := notify.Load(db, lists)
	if err != nil {
		return nil, err
	}
	out := make(map[uint][]bindingView, len(loaded))
	for ownerID, refs := range loaded {
		views := make([]bindingView, 0, len(refs))
		for _, ref := range refs {
			views = append(views, bindingViewOf(ref))
		}
		out[ownerID] = views
	}
	return out, nil
}
