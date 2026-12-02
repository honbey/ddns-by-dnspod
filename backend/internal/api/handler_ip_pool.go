package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"ddns-by-dnspod/internal/api/middleware"
	"ddns-by-dnspod/internal/ipdetect"
	"ddns-by-dnspod/internal/model"
)

// ipSourceInput is the payload for creating or updating one detection source.
type ipSourceInput struct {
	Name       string `json:"name"`
	URL        string `json:"url"`
	Family     string `json:"family"`
	Path       string `json:"path"`
	Enabled    *bool  `json:"enabled"`
	Comment    string `json:"comment"`
	TimeoutSec int    `json:"timeout_sec"`
}

const (
	maxIPSourceName    = 64
	maxIPSourceComment = 255
	maxIPSourcePath    = 255
	// maxIPSourceTimeout bounds one source: the pool walks sources in order,
	// so a single value that never answers should not be able to hold a run
	// for an hour. The limit is shared with the defaults file loader.
	maxIPSourceTimeout = ipdetect.MaxSourceTimeoutSec
)

// validateIPSource normalises and checks one source row, returning the values
// to store.
func validateIPSource(input ipSourceInput) (model.IPSource, error) {
	row := model.IPSource{
		Name:       strings.TrimSpace(input.Name),
		URL:        strings.TrimSpace(input.URL),
		Family:     strings.ToLower(strings.TrimSpace(input.Family)),
		Path:       strings.TrimSpace(input.Path),
		Comment:    strings.TrimSpace(input.Comment),
		Enabled:    true,
		TimeoutSec: input.TimeoutSec,
	}
	if input.Enabled != nil {
		row.Enabled = *input.Enabled
	}
	if row.Name == "" {
		return model.IPSource{}, fmt.Errorf("name is required")
	}
	if len(row.Name) > maxIPSourceName {
		return model.IPSource{}, fmt.Errorf("name may be at most %d characters", maxIPSourceName)
	}
	if row.Family != model.IPFamilyV4 && row.Family != model.IPFamilyV6 {
		return model.IPSource{}, fmt.Errorf("family must be v4 or v6")
	}
	if len(row.Path) > maxIPSourcePath {
		return model.IPSource{}, fmt.Errorf("path may be at most %d characters", maxIPSourcePath)
	}
	if len(row.Comment) > maxIPSourceComment {
		return model.IPSource{}, fmt.Errorf("comment may be at most %d characters", maxIPSourceComment)
	}
	if row.TimeoutSec < 0 || row.TimeoutSec > maxIPSourceTimeout {
		return model.IPSource{}, fmt.Errorf("timeout_sec must be between 0 and %d", maxIPSourceTimeout)
	}
	if err := ipdetect.ValidateSource(row.URL, row.Path); err != nil {
		return model.IPSource{}, err
	}
	return row, nil
}

// listIPSources answers one page of the source rows, in the order the detector
// walks them.
func (s *Server) listIPSources(c *gin.Context) {
	var rows []model.IPSource
	params, total, fine := pageRows(c, s.store.DB().Order("position"), &rows)
	if !fine {
		return
	}
	paged(c, rows, total, params)
}

// createIPSource adds one source and swaps it into the running detector, so the
// next task run uses it without a restart.
func (s *Server) createIPSource(c *gin.Context) {
	var input ipSourceInput
	if !bindJSON(c, &input) {
		return
	}
	row, err := validateIPSource(input)
	if err != nil {
		badRequest(c, err.Error())
		return
	}
	// A new source goes to the end of the walk: appending is the least
	// surprising placement, and moving it is one explicit action away.
	var maxPos struct{ Position int }
	if err := s.store.DB().Model(&model.IPSource{}).
		Select("COALESCE(MAX(position), 0) AS position").Scan(&maxPos).Error; err != nil {
		serverError(c, err)
		return
	}
	row.Position = maxPos.Position + 1

	if err := s.store.DB().Create(&row).Error; err != nil {
		serverError(c, err)
		return
	}
	s.reloadIPPool(c)
	slog.Info("created an IP source", "source", row.ID, "name", row.Name,
		"caller", middleware.CurrentUser(c), "rid", middleware.RequestIDFrom(c))
	created(c, row)
}

// updateIPSource edits one source row.
func (s *Server) updateIPSource(c *gin.Context) {
	id := parseID(c)
	if id == 0 {
		return
	}
	var input ipSourceInput
	if !bindJSON(c, &input) {
		return
	}
	row, err := validateIPSource(input)
	if err != nil {
		badRequest(c, err.Error())
		return
	}

	// The stored row is read first: a request that leaves the status out must
	// not switch a source back on, and the guard below needs to know whether it
	// was enabled to begin with.
	var existing model.IPSource
	if err := s.store.DB().First(&existing, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			notFound(c, "IP source not found")
			return
		}
		serverError(c, err)
		return
	}
	if input.Enabled == nil {
		row.Enabled = existing.Enabled
	}

	// Disabling a source, or moving it to the other family, takes it out of
	// the pool its family draws on. Refuse when enabled tasks of the matching
	// record type would be left without one - unless the defaults file already
	// covers that family, which is what makes an emptied table a safe state.
	if existing.Enabled && (!row.Enabled || row.Family != existing.Family) &&
		!s.defaultCovers(existing.Family) {
		msg, err := sourceRemovalGuard(s.store.DB(), existing.Family, id)
		if err != nil {
			serverError(c, err)
			return
		}
		if msg != "" {
			badRequest(c, msg)
			return
		}
	}
	// Switching the last enabled source off leaves the pool empty, which is the
	// state the delete refuses to reach; the same rule applies here.
	if existing.Enabled && !row.Enabled && !s.defaultCovers(existing.Family) {
		enabled, err := enabledSourceCount(s.store.DB(), id)
		if err != nil {
			serverError(c, err)
			return
		}
		if enabled == 0 {
			badRequest(c, "at least one enabled IP source is required")
			return
		}
	}

	tx := s.store.DB().Model(&model.IPSource{}).Where("id = ?", id).Updates(map[string]interface{}{
		"name":        row.Name,
		"url":         row.URL,
		"family":      row.Family,
		"path":        row.Path,
		"enabled":     row.Enabled,
		"comment":     row.Comment,
		"timeout_sec": row.TimeoutSec,
	})
	if tx.Error != nil {
		serverError(c, tx.Error)
		return
	}
	if tx.RowsAffected == 0 {
		notFound(c, "IP source not found")
		return
	}
	// Read the row back: the answer carries the stored timestamps, which the
	// values that were written do not have.
	if err := s.store.DB().First(&row, id).Error; err != nil {
		serverError(c, err)
		return
	}
	s.reloadIPPool(c)
	slog.Info("updated an IP source", "source", id, "name", row.Name,
		"caller", middleware.CurrentUser(c), "rid", middleware.RequestIDFrom(c))
	ok(c, row)
}

// enabledSourceCount counts the enabled sources, leaving one out when it is
// the row being changed.
func enabledSourceCount(db *gorm.DB, except uint) (int, error) {
	var count int64
	if err := db.Model(&model.IPSource{}).Where("enabled = ? AND id <> ?", true, except).
		Count(&count).Error; err != nil {
		return 0, fmt.Errorf("count the enabled IP sources: %w", err)
	}
	return int(count), nil
}

// enabledSourceFamilyCount counts the enabled sources of one family, leaving
// one out when it is the row being changed.
func enabledSourceFamilyCount(db *gorm.DB, family string, except uint) (int, error) {
	var count int64
	if err := db.Model(&model.IPSource{}).Where("family = ? AND enabled = ? AND id <> ?", family, true, except).
		Count(&count).Error; err != nil {
		return 0, fmt.Errorf("count the enabled IP sources: %w", err)
	}
	return int(count), nil
}

// sourceRemovalGuard reports why taking one source out of a family is
// refused: enabled tasks of the matching record type (A for v4, AAAA for v6)
// would be left without any enabled source. An empty message means the removal
// is allowed. The row with id except is treated as already gone.
func sourceRemovalGuard(db *gorm.DB, family string, except uint) (string, error) {
	recordType := "A"
	if family == model.IPFamilyV6 {
		recordType = "AAAA"
	}
	var tasks int64
	if err := db.Model(&model.DDNSTask{}).Where("enabled = ? AND record_type = ?", true, recordType).
		Count(&tasks).Error; err != nil {
		return "", fmt.Errorf("count the enabled tasks: %w", err)
	}
	if tasks == 0 {
		return "", nil
	}
	count, err := enabledSourceFamilyCount(db, family, except)
	if err != nil {
		return "", err
	}
	if count == 0 {
		return fmt.Sprintf("at least one enabled %s IP source is required while %s record tasks are enabled", family, recordType), nil
	}
	return "", nil
}

// deleteIPSource removes one source. Removing the last usable one is refused:
// an empty pool cannot answer anything, so every task would fail with no hint
// of why.
func (s *Server) deleteIPSource(c *gin.Context) {
	id := parseID(c)
	if id == 0 {
		return
	}

	var existing model.IPSource
	if err := s.store.DB().First(&existing, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			notFound(c, "IP source not found")
			return
		}
		serverError(c, err)
		return
	}
	if !s.defaultCovers(existing.Family) {
		// An enabled row takes its family's last source with it; a disabled
		// one only matters for the "something is still enabled" floor below.
		if existing.Enabled {
			msg, err := sourceRemovalGuard(s.store.DB(), existing.Family, id)
			if err != nil {
				serverError(c, err)
				return
			}
			if msg != "" {
				badRequest(c, msg)
				return
			}
		}

		enabled, err := enabledSourceCount(s.store.DB(), id)
		if err != nil {
			serverError(c, err)
			return
		}
		if enabled == 0 {
			badRequest(c, "at least one enabled IP source is required")
			return
		}
	}

	tx := s.store.DB().Delete(&model.IPSource{}, id)
	if tx.Error != nil {
		serverError(c, tx.Error)
		return
	}
	if tx.RowsAffected == 0 {
		notFound(c, "IP source not found")
		return
	}
	s.reloadIPPool(c)
	slog.Info("deleted an IP source", "source", id,
		"caller", middleware.CurrentUser(c), "rid", middleware.RequestIDFrom(c))
	ok(c, gin.H{"deleted": id})
}

// reloadIPPool rebuilds the detector's pool from the stored rows, with the
// defaults file under any family the table no longer covers. A failure is
// reported but does not fail the request: the write landed, and the next write
// or restart fixes the swap.
func (s *Server) reloadIPPool(c *gin.Context) {
	var rows []model.IPSource
	if err := s.store.DB().Order("position, id").Find(&rows).Error; err != nil {
		slog.Error("could not reload the IP address pool", "error", err)
		return
	}
	pool := ipdetect.FillDefaults(ipdetect.PoolFromSources(rows), s.cfg.IPDetect.Defaults)
	s.detector.SetPool(pool)
	slog.Info("updated the IP address pool",
		"rid", middleware.RequestIDFrom(c),
		"v4_sources", len(pool.V4),
		"v6_sources", len(pool.V6),
	)
}

// defaultCovers reports whether the defaults file can serve a family on its
// own, which is what lets the guards below allow an emptied table.
func (s *Server) defaultCovers(family string) bool {
	return ipdetect.HasDefault(s.cfg.IPDetect.Defaults, family)
}

// reorderInput is the payload for one pool reordering: every id, in walk order.
type reorderInput struct {
	IDs []uint `json:"ids"`
}

// reorderIPSources rewrites the walk order in one call, which is what the up
// and down buttons on the settings page send.
func (s *Server) reorderIPSources(c *gin.Context) {
	var input reorderInput
	if !bindJSON(c, &input) {
		return
	}
	if len(input.IDs) == 0 {
		badRequest(c, "ids is required")
		return
	}
	// The payload is the whole order, not a subset: a partial list would leave
	// the unnamed rows at their old positions, where they could collide with
	// the new ones and make the walk depend on the id tie-break.
	var total int64
	if err := s.store.DB().Model(&model.IPSource{}).Count(&total).Error; err != nil {
		serverError(c, err)
		return
	}
	seen := make(map[uint]bool, len(input.IDs))
	for _, id := range input.IDs {
		if id == 0 || seen[id] {
			badRequest(c, "ids must name every source exactly once")
			return
		}
		seen[id] = true
	}
	if int64(len(input.IDs)) != total {
		badRequest(c, "ids must name every source exactly once")
		return
	}

	err := s.store.DB().Transaction(func(tx *gorm.DB) error {
		for i, id := range input.IDs {
			res := tx.Model(&model.IPSource{}).Where("id = ?", id).Update("position", i+1)
			if res.Error != nil {
				return fmt.Errorf("reorder the IP sources: %w", res.Error)
			}
			if res.RowsAffected == 0 {
				return errSourceNotFound
			}
		}
		return nil
	})
	if errors.Is(err, errSourceNotFound) {
		notFound(c, "IP source not found")
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}
	s.reloadIPPool(c)
	slog.Info("reordered the IP sources", "sources", len(input.IDs),
		"caller", middleware.CurrentUser(c), "rid", middleware.RequestIDFrom(c))
	ok(c, gin.H{"reordered": len(input.IDs)})
}

var errSourceNotFound = errors.New("IP source not found")

// probeTimeout bounds one manual probe: a source that hangs must not hold the
// request open for the sender's default client timeout.
const probeTimeout = 60 * time.Second

// testIPSource asks one source once and reports what it answered, which is the
// only way to know a custom JSON path is right before the next run uses it.
func (s *Server) testIPSource(c *gin.Context) {
	id := parseID(c)
	if id == 0 {
		return
	}

	var row model.IPSource
	if err := s.store.DB().First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			notFound(c, "IP source not found")
			return
		}
		serverError(c, err)
		return
	}

	ep := ipdetect.Endpoint{ID: row.ID, URL: row.URL, TimeoutSec: row.TimeoutSec}
	if row.Path != "" {
		ep.Path = strings.Split(row.Path, ".")
	}
	family := ipdetect.V4
	if row.Family == model.IPFamilyV6 {
		family = ipdetect.V6
	}

	// The probe outlives the request on purpose: a browser that navigates away
	// must not be the reason a healthy source is recorded as broken.
	base := context.WithoutCancel(c.Request.Context())
	ctx, cancel := context.WithTimeout(base, probeTimeout)
	defer cancel()

	ip, err := s.detector.ProbeEndpoint(ctx, ep, family)
	if err != nil {
		// Every failure here belongs to the source: the context was detached
		// from the request above, so a browser going away cannot be the
		// cause, and a timeout means the source did not answer in time.
		if recErr := s.store.RecordIPSourceResult(row.ID, err); recErr != nil {
			slog.Error("could not record the IP source result", "source", row.ID, "error", recErr)
		}
		reason := err.Error()
		if len(reason) > 300 {
			reason = reason[:300]
		}
		// The upstream reason goes back on purpose: telling the page why a
		// custom JSON path is wrong is the whole point of this endpoint, and
		// the text names the source URL the operator already owns.
		badRequest(c, "the source did not answer with a usable address: "+reason)
		return
	}
	if recErr := s.store.RecordIPSourceResult(row.ID, nil); recErr != nil {
		slog.Error("could not record the IP source result", "source", row.ID, "error", recErr)
	}
	ok(c, gin.H{"ip": ip})
}
