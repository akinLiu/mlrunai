package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

// taskQuery describes filters for select-only admin task queries.
type taskQuery struct {
	Status   string
	Modality string
	Q        string
	UserID   string
	Limit    int
	Offset   int
}

func buildTaskWhere(q taskQuery) (string, []any) {
	var conds []string
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if q.UserID != "" {
		conds = append(conds, "t.user_id = "+arg(q.UserID))
	}
	if q.Status != "" {
		conds = append(conds, "t.status = "+arg(q.Status))
	}
	if q.Modality != "" {
		conds = append(conds, "t.modality = "+arg(q.Modality))
	}
	if q.Q != "" {
		esc := escapeLike(q.Q)
		idPh := arg(esc + "%")
		emailPh := arg("%" + esc + "%")
		conds = append(conds, fmt.Sprintf("(t.id::text ILIKE %s ESCAPE '\\' OR u.email ILIKE %s ESCAPE '\\')", idPh, emailPh))
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// queryTasks runs a SELECT-only admin task query ordered by newest first.
func (s *Server) queryTasks(ctx context.Context, q taskQuery) ([]TaskDTO, error) {
	where, args := buildTaskWhere(q)
	limit := q.Limit
	if limit <= 0 {
		limit = defaultPageSize
	}
	args = append(args, limit, q.Offset)
	limitPh := fmt.Sprintf("$%d", len(args)-1)
	offsetPh := fmt.Sprintf("$%d", len(args))

	rows, err := s.pool.Query(ctx,
		`SELECT `+taskSelectColumns+taskFrom+where+` ORDER BY t.created_at DESC, t.id DESC LIMIT `+limitPh+` OFFSET `+offsetPh,
		args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]TaskDTO, 0)
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *Server) queryTaskEvents(ctx context.Context, taskID string) ([]TaskEventDTO, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT status, message, created_at FROM task_events
		WHERE task_id = $1 ORDER BY id ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	events := make([]TaskEventDTO, 0)
	for rows.Next() {
		var ev TaskEventDTO
		if err := rows.Scan(&ev.Status, &ev.Message, &ev.CreatedAt); err != nil {
			return nil, err
		}
		ev.CreatedAt = utc(ev.CreatedAt)
		events = append(events, ev)
	}
	return events, rows.Err()
}

// handleListTasks implements GET /api/admin/tasks.
func (s *Server) handleListTasks(c *gin.Context) {
	ctx := c.Request.Context()
	p := parsePagination(c)
	q := taskQuery{
		Status:   strings.TrimSpace(c.Query("status")),
		Modality: strings.TrimSpace(c.Query("modality")),
		Q:        strings.TrimSpace(c.Query("q")),
	}
	if q.Status != "" && !validTaskStatuses[q.Status] {
		writeValidation(c, "status is invalid")
		return
	}
	if q.Modality != "" && !validModalities[q.Modality] {
		writeValidation(c, "modality must be one of image, video")
		return
	}

	where, args := buildTaskWhere(q)
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*)`+taskFrom+where, args...).Scan(&total); err != nil {
		writeInternal(c, err)
		return
	}
	q.Limit = p.PageSize
	q.Offset = p.Offset()
	items, err := s.queryTasks(ctx, q)
	if err != nil {
		writeInternal(c, err)
		return
	}
	writeData(c, http.StatusOK, newPage(items, total, p))
}

// handleGetTask implements GET /api/admin/tasks/:id.
func (s *Server) handleGetTask(c *gin.Context) {
	ctx := c.Request.Context()
	id := c.Param("id")
	if !isUUID(id) {
		writeNotFound(c, "task not found")
		return
	}

	query := `SELECT ` + taskSelectColumns + `, sup.name, ch.name` + taskFrom + `
		LEFT JOIN suppliers sup ON sup.id = t.supplier_id
		LEFT JOIN channels ch ON ch.id = t.channel_id
		WHERE t.id = $1`
	var supplierName, channelName *string
	task, err := scanTask(s.pool.QueryRow(ctx, query, id), &supplierName, &channelName)
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "task not found")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}
	events, err := s.queryTaskEvents(ctx, id)
	if err != nil {
		writeInternal(c, err)
		return
	}
	writeData(c, http.StatusOK, TaskDetailDTO{
		TaskDTO:      *task,
		Events:       events,
		SupplierName: supplierName,
		ChannelName:  channelName,
	})
}

type resolveInput struct {
	Action *string `json:"action"`
	Note   *string `json:"note"`
}

// handleResolveTask implements POST /api/admin/tasks/:id/resolve.
func (s *Server) handleResolveTask(c *gin.Context) {
	actor := currentAdmin(c)
	if actor == nil {
		writeError(c, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}
	var in resolveInput
	if !bindJSON(c, &in) {
		return
	}
	action := strings.TrimSpace(derefStr(in.Action))
	if action != "refund" && action != "write_off" {
		writeValidation(c, "action must be one of refund, write_off")
		return
	}
	note := strings.TrimSpace(derefStr(in.Note))
	if runeLen(note) > 1000 {
		writeValidation(c, "note must be at most 1000 characters")
		return
	}

	ctx := c.Request.Context()
	id := c.Param("id")
	if !isUUID(id) {
		writeNotFound(c, "task not found")
		return
	}
	var one int
	err := s.pool.QueryRow(ctx, `SELECT 1 FROM tasks WHERE id = $1`, id).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "task not found")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}

	payload := map[string]any{
		"action":   action,
		"note":     note,
		"actor_id": actor.ID,
	}
	resp, err := s.internal.PostJSON(ctx, "/internal/tasks/"+url.PathEscape(id)+"/resolve", payload)
	data, ok := s.callInternal(c, resp, err)
	if !ok {
		return
	}
	meta := map[string]any{"action": action}
	if note != "" {
		meta["note"] = note
	}
	s.writeAudit(ctx, actor, "task.resolve", "task", id, meta)
	writeRawData(c, http.StatusOK, data)
}

// handleDashboard implements GET /api/admin/dashboard.
func (s *Server) handleDashboard(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()

	d := DashboardDTO{
		TasksByStatus: make([]StatusCountDTO, 0),
		RecentTasks:   make([]TaskDTO, 0),
	}

	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE status = 'active') FROM users`).
		Scan(&d.UsersTotal, &d.ActiveUsers); err != nil {
		writeInternal(c, err)
		return
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*),
		       COUNT(*) FILTER (WHERE status IN ('pending', 'queued', 'running', 'storing', 'verifying')),
		       COUNT(*) FILTER (WHERE status = 'succeeded'),
		       COUNT(*) FILTER (WHERE status = 'failed'),
		       COALESCE(SUM(settled_micros), 0)
		FROM tasks`).
		Scan(&d.TasksTotal, &d.TasksInFlight, &d.TasksSucceeded, &d.TasksFailed, &d.SettledMicros); err != nil {
		writeInternal(c, err)
		return
	}

	rows, err := s.pool.Query(ctx, `
		SELECT status, COUNT(*) FROM tasks GROUP BY status ORDER BY COUNT(*) DESC, status ASC`)
	if err != nil {
		writeInternal(c, err)
		return
	}
	for rows.Next() {
		var sc StatusCountDTO
		if err := rows.Scan(&sc.Status, &sc.Count); err != nil {
			rows.Close()
			writeInternal(c, err)
			return
		}
		d.TasksByStatus = append(d.TasksByStatus, sc)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeInternal(c, err)
		return
	}
	rows.Close()

	recent, err := s.queryTasks(ctx, taskQuery{Limit: 10})
	if err != nil {
		writeInternal(c, err)
		return
	}
	d.RecentTasks = recent
	writeData(c, http.StatusOK, d)
}
