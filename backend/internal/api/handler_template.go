package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"ddns-by-dnspod/internal/model"
	"ddns-by-dnspod/internal/notifier"
	"ddns-by-dnspod/internal/notify"
)

// maxTemplateBody caps one template. A message body is a few lines; anything
// near this limit is a mistake, and the request body cap is the same order.
const maxTemplateBody = 64 << 10

type templateInput struct {
	Name  string `json:"name"`
	Event string `json:"event"`
	Body  string `json:"body"`
}

func validateTemplateInput(input *templateInput) error {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" {
		return errors.New("name is required")
	}
	if len(input.Name) > 64 {
		return errors.New("name may be at most 64 characters")
	}
	if err := model.ValidateNotifyEvent(input.Event); err != nil {
		return err
	}
	if strings.TrimSpace(input.Body) == "" {
		return errors.New("body is required")
	}
	if len(input.Body) > maxTemplateBody {
		return fmt.Errorf("body may be at most %d bytes", maxTemplateBody)
	}
	return notifier.ValidateBodyTemplate(input.Body)
}

// listTemplates lists templates, optionally narrowed to one event.
func (s *Server) listTemplates(c *gin.Context) {
	db := s.store.DB().Model(&model.NotifyTemplate{})
	if event := c.Query("event"); event != "" {
		if err := model.ValidateNotifyEvent(event); err != nil {
			badRequest(c, err.Error())
			return
		}
		db = db.Where("event = ?", event)
	}

	var templates []model.NotifyTemplate
	params, total, fine := pageRows(c, db, &templates)
	if !fine {
		return
	}
	paged(c, templates, total, params)
}

func (s *Server) createTemplate(c *gin.Context) {
	var input templateInput
	if !bindJSON(c, &input) {
		return
	}
	if err := validateTemplateInput(&input); err != nil {
		badRequest(c, err.Error())
		return
	}

	template := model.NotifyTemplate{Name: input.Name, Event: input.Event, Body: input.Body}
	if err := s.store.DB().Create(&template).Error; err != nil {
		if isUniqueViolation(err) {
			fail(c, http.StatusConflict, "a template with this name already exists")
			return
		}
		serverError(c, err)
		return
	}
	created(c, template)
}

func (s *Server) updateTemplate(c *gin.Context) {
	id := parseID(c)
	if id == 0 {
		return
	}

	var template model.NotifyTemplate
	if err := s.store.DB().First(&template, id).Error; err != nil {
		notFound(c, "template not found")
		return
	}

	var input templateInput
	if !bindJSON(c, &input) {
		return
	}
	if err := validateTemplateInput(&input); err != nil {
		badRequest(c, err.Error())
		return
	}

	// A binding validates its template's event at bind time. Changing the
	// event of a template that is already in use would leave those bindings
	// pointing at an event they can never fire.
	if input.Event != template.Event {
		_, usedTemplates, err := notify.Usage(s.store.DB(), nil, []uint{id})
		if err != nil {
			serverError(c, err)
			return
		}
		if used := usedTemplates[id]; used > 0 {
			failWithCode(c, 409, CodeTemplateInUse,
				fmt.Sprintf("cannot change the event of a template used by %d notification binding(s)", used))
			return
		}
	}

	template.Name = input.Name
	template.Event = input.Event
	template.Body = input.Body
	if err := s.store.DB().Save(&template).Error; err != nil {
		if isUniqueViolation(err) {
			fail(c, http.StatusConflict, "a template with this name already exists")
			return
		}
		serverError(c, err)
		return
	}
	ok(c, template)
}

func (s *Server) deleteTemplate(c *gin.Context) {
	id := parseID(c)
	if id == 0 {
		return
	}

	_, usedTemplates, err := notify.Usage(s.store.DB(), nil, []uint{id})
	if err != nil {
		serverError(c, err)
		return
	}
	if used := usedTemplates[id]; used > 0 {
		failWithCode(c, 409, CodeTemplateInUse,
			fmt.Sprintf("this template is used by %d notification binding(s)", used))
		return
	}

	tx := s.store.DB().Delete(&model.NotifyTemplate{}, id)
	if tx.Error != nil {
		serverError(c, tx.Error)
		return
	}
	if tx.RowsAffected == 0 {
		notFound(c, "template not found")
		return
	}
	ok(c, gin.H{"deleted": id})
}
