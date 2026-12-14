package handler

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// PageAuditLog serves GET /admin/audit-log
func (h *Handler) PageAuditLog(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	page := 1
	if p := r.URL.Query().Get("page"); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n > 0 {
			page = n
		}
	}
	const perPage = 50

	filter := model.AuditFilter{
		Action:     r.URL.Query().Get("action"),
		TargetType: r.URL.Query().Get("target_type"),
		ActorName:  strings.TrimSpace(r.URL.Query().Get("actor")),
	}
	// An unparsable date leaves that end open rather than failing the page.
	filter.From, _ = time.Parse(time.DateOnly, r.URL.Query().Get("from"))
	filter.To, _ = time.Parse(time.DateOnly, r.URL.Query().Get("to"))

	filter.Sort, filter.Desc = model.AuditSort.Resolve(r.URL.Query().Get("sort"), r.URL.Query().Get("dir"))

	entries, total, err := h.Services.AuditLog.List(ctx, filter, page, perPage)
	if err != nil {
		slog.Error("failed to list audit log entries", "error", err)
		h.ServerError(w, r)
		return
	}

	data := view.AuditLogData{
		BasePage:   basePage(r, h.Services),
		Entries:    entries,
		Filter:     filter,
		TotalCount: total,
		Page:       page,
		PerPage:    perPage,
	}
	h.render(w, r, pages.AuditLog(data))
}
