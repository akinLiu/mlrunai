package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"mlrunai/user-api/internal/apperr"
	"mlrunai/user-api/internal/database"
)

// Project is the JSON representation of a project.
type Project struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	IsDefault   bool      `json:"is_default"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	AssetsCount int       `json:"assets_count"`
	TasksCount  int       `json:"tasks_count"`
}

// ProjectDetail is a project with its folders and tags.
type ProjectDetail struct {
	Project
	Folders []Folder `json:"folders"`
	Tags    []Tag    `json:"tags"`
}

// Folder is the JSON representation of a folder.
type Folder struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

// Tag is the JSON representation of a tag.
type Tag struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	CreatedAt time.Time `json:"created_at"`
}

var (
	colorRe              = regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`)
	validProjectStatuses = map[string]bool{"active": true, "archived": true}
)

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

const projectSelect = `
	SELECT p.id::text, p.name, p.description, p.is_default, p.status, p.created_at, p.updated_at,
	       (SELECT count(*) FROM assets a WHERE a.project_id = p.id AND a.deleted_at IS NULL) AS assets_count,
	       (SELECT count(*) FROM tasks t WHERE t.project_id = p.id) AS tasks_count
	FROM projects p`

func scanProject(row pgx.Row) (Project, error) {
	var p Project
	err := row.Scan(&p.ID, &p.Name, &p.Description, &p.IsDefault, &p.Status, &p.CreatedAt, &p.UpdatedAt, &p.AssetsCount, &p.TasksCount)
	if err != nil {
		return Project{}, err
	}
	p.CreatedAt = utc(p.CreatedAt)
	p.UpdatedAt = utc(p.UpdatedAt)
	return p, nil
}

// ListProjects lists the user's projects with filters and pagination.
func (s *Service) ListProjects(ctx context.Context, userID string, page Page, q, status string) (Paginated[Project], error) {
	out := Paginated[Project]{Items: make([]Project, 0), Page: page.Page, PageSize: page.PageSize}
	where := []string{"p.user_id = $1"}
	args := []any{userID}
	if q = strings.TrimSpace(q); q != "" {
		args = append(args, "%"+escapeLike(q)+"%")
		where = append(where, fmt.Sprintf("(p.name ILIKE $%d ESCAPE '\\' OR p.description ILIKE $%d ESCAPE '\\')", len(args), len(args)))
	}
	if status = strings.TrimSpace(status); status != "" {
		if !validProjectStatuses[status] {
			return out, apperr.Validation("status must be active or archived")
		}
		args = append(args, status)
		where = append(where, fmt.Sprintf("p.status = $%d", len(args)))
	}
	whereSQL := strings.Join(where, " AND ")
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM projects p WHERE `+whereSQL, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	args = append(args, page.PageSize, page.Offset())
	query := projectSelect + ` WHERE ` + whereSQL +
		fmt.Sprintf(` ORDER BY p.created_at DESC, p.id DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args))
	rows, err := s.Pool.Query(ctx, query, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, p)
	}
	return out, rows.Err()
}

// CreateProject creates a new (non-default) project for the user.
func (s *Service) CreateProject(ctx context.Context, userID, name, description string) (Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Project{}, apperr.Validation("name is required")
	}
	if len(name) > 200 {
		return Project{}, apperr.Validation("name must be at most 200 characters")
	}
	if len(description) > 2000 {
		return Project{}, apperr.Validation("description must be at most 2000 characters")
	}
	var id string
	if err := s.Pool.QueryRow(ctx, `
		INSERT INTO projects (user_id, name, description, is_default, status)
		VALUES ($1, $2, $3, false, 'active')
		RETURNING id::text`, userID, name, description).Scan(&id); err != nil {
		return Project{}, err
	}
	return s.getProjectByID(ctx, s.Pool, id)
}

func (s *Service) getProjectByID(ctx context.Context, q database.DBTX, id string) (Project, error) {
	p, err := scanProject(q.QueryRow(ctx, projectSelect+` WHERE p.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Project{}, notFound("project")
	}
	return p, err
}

// GetProject loads a project owned by the user with folders, tags and counts.
func (s *Service) GetProject(ctx context.Context, userID, projectID string) (ProjectDetail, error) {
	if _, err := uuid.Parse(projectID); err != nil {
		return ProjectDetail{}, notFound("project")
	}
	p, err := scanProject(s.Pool.QueryRow(ctx, projectSelect+` WHERE p.id = $1 AND p.user_id = $2`, projectID, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return ProjectDetail{}, notFound("project")
	}
	if err != nil {
		return ProjectDetail{}, err
	}
	folders, err := s.listFoldersUnchecked(ctx, s.Pool, projectID)
	if err != nil {
		return ProjectDetail{}, err
	}
	tags, err := s.listTagsUnchecked(ctx, s.Pool, projectID)
	if err != nil {
		return ProjectDetail{}, err
	}
	return ProjectDetail{Project: p, Folders: folders, Tags: tags}, nil
}

// UpdateProjectInput carries optional project updates.
type UpdateProjectInput struct {
	Name        *string
	Description *string
	Status      *string
}

// UpdateProject updates a project owned by the user.
func (s *Service) UpdateProject(ctx context.Context, userID, projectID string, in UpdateProjectInput) (Project, error) {
	if _, err := uuid.Parse(projectID); err != nil {
		return Project{}, notFound("project")
	}
	sets := make([]string, 0, 4)
	args := make([]any, 0, 5)
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return Project{}, apperr.Validation("name cannot be empty")
		}
		if len(name) > 200 {
			return Project{}, apperr.Validation("name must be at most 200 characters")
		}
		sets = append(sets, "name = "+arg(name))
	}
	if in.Description != nil {
		if len(*in.Description) > 2000 {
			return Project{}, apperr.Validation("description must be at most 2000 characters")
		}
		sets = append(sets, "description = "+arg(*in.Description))
	}
	if in.Status != nil {
		st := strings.TrimSpace(*in.Status)
		if !validProjectStatuses[st] {
			return Project{}, apperr.Validation("status must be active or archived")
		}
		sets = append(sets, "status = "+arg(st))
	}
	if len(sets) == 0 {
		p, err := scanProject(s.Pool.QueryRow(ctx, projectSelect+` WHERE p.id = $1 AND p.user_id = $2`, projectID, userID))
		if errors.Is(err, pgx.ErrNoRows) {
			return Project{}, notFound("project")
		}
		return p, err
	}
	sets = append(sets, "updated_at = now()")
	whereUser := arg(userID)
	whereID := arg(projectID)
	res, err := s.Pool.Exec(ctx,
		`UPDATE projects SET `+strings.Join(sets, ", ")+` WHERE id = `+whereID+` AND user_id = `+whereUser, args...)
	if err != nil {
		return Project{}, err
	}
	if res.RowsAffected() == 0 {
		return Project{}, notFound("project")
	}
	return scanProject(s.Pool.QueryRow(ctx, projectSelect+` WHERE p.id = $1`, projectID))
}

// DeleteProject soft-deletes the project's assets and deletes the project row.
// Tasks are preserved with project_id set to NULL by the foreign key. The
// default project cannot be deleted.
func (s *Service) DeleteProject(ctx context.Context, userID, projectID string) error {
	if _, err := uuid.Parse(projectID); err != nil {
		return notFound("project")
	}
	return database.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var isDefault bool
		err := tx.QueryRow(ctx,
			`SELECT is_default FROM projects WHERE id = $1 AND user_id = $2 FOR UPDATE`, projectID, userID).Scan(&isDefault)
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound("project")
		}
		if err != nil {
			return err
		}
		if isDefault {
			return apperr.DefaultProject()
		}
		// Soft-delete all non-deleted assets belonging to the project.
		if _, err := tx.Exec(ctx,
			`UPDATE assets SET deleted_at = now() WHERE project_id = $1 AND deleted_at IS NULL`, projectID); err != nil {
			return err
		}
		// Deleting the project cascades folders/tags and sets tasks.project_id NULL.
		if _, err := tx.Exec(ctx, `DELETE FROM projects WHERE id = $1 AND user_id = $2`, projectID, userID); err != nil {
			return err
		}
		return nil
	})
}

// ---------------------------------------------------------------------------
// Folders
// ---------------------------------------------------------------------------

func (s *Service) verifyProjectOwnership(ctx context.Context, userID, projectID string) error {
	if _, err := uuid.Parse(projectID); err != nil {
		return notFound("project")
	}
	var ok bool
	if err := s.Pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM projects WHERE id = $1 AND user_id = $2)`, projectID, userID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return notFound("project")
	}
	return nil
}

func (s *Service) listFoldersUnchecked(ctx context.Context, q database.DBTX, projectID string) ([]Folder, error) {
	rows, err := q.Query(ctx, `
		SELECT id::text, project_id::text, name, created_at
		FROM folders WHERE project_id = $1
		ORDER BY created_at ASC, name ASC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Folder, 0)
	for rows.Next() {
		var f Folder
		if err := rows.Scan(&f.ID, &f.ProjectID, &f.Name, &f.CreatedAt); err != nil {
			return nil, err
		}
		f.CreatedAt = utc(f.CreatedAt)
		out = append(out, f)
	}
	return out, rows.Err()
}

// ListFolders lists folders in a project owned by the user.
func (s *Service) ListFolders(ctx context.Context, userID, projectID string) ([]Folder, error) {
	if err := s.verifyProjectOwnership(ctx, userID, projectID); err != nil {
		return nil, err
	}
	return s.listFoldersUnchecked(ctx, s.Pool, projectID)
}

// CreateFolder creates a folder inside a project owned by the user.
func (s *Service) CreateFolder(ctx context.Context, userID, projectID, name string) (Folder, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Folder{}, apperr.Validation("name is required")
	}
	if len(name) > 100 {
		return Folder{}, apperr.Validation("name must be at most 100 characters")
	}
	if err := s.verifyProjectOwnership(ctx, userID, projectID); err != nil {
		return Folder{}, err
	}
	var f Folder
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO folders (project_id, user_id, name)
		VALUES ($1, $2, $3)
		RETURNING id::text, project_id::text, name, created_at`, projectID, userID, name).
		Scan(&f.ID, &f.ProjectID, &f.Name, &f.CreatedAt)
	if err != nil {
		if database.IsUniqueViolation(err, "folders_project_id_name_key") {
			return Folder{}, apperr.Conflict("CONFLICT", "A folder with this name already exists in the project")
		}
		return Folder{}, err
	}
	f.CreatedAt = utc(f.CreatedAt)
	return f, nil
}

// UpdateFolder renames a folder owned by the user.
func (s *Service) UpdateFolder(ctx context.Context, userID, folderID, name string) (Folder, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Folder{}, apperr.Validation("name is required")
	}
	if len(name) > 100 {
		return Folder{}, apperr.Validation("name must be at most 100 characters")
	}
	if _, err := uuid.Parse(folderID); err != nil {
		return Folder{}, notFound("folder")
	}
	var f Folder
	err := s.Pool.QueryRow(ctx, `
		UPDATE folders SET name = $3
		WHERE id = $1 AND user_id = $2
		RETURNING id::text, project_id::text, name, created_at`, folderID, userID, name).
		Scan(&f.ID, &f.ProjectID, &f.Name, &f.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Folder{}, notFound("folder")
	}
	if err != nil {
		if database.IsUniqueViolation(err, "folders_project_id_name_key") {
			return Folder{}, apperr.Conflict("CONFLICT", "A folder with this name already exists in the project")
		}
		return Folder{}, err
	}
	f.CreatedAt = utc(f.CreatedAt)
	return f, nil
}

// DeleteFolder deletes a folder owned by the user. Assets in the folder have
// their folder_id set to NULL by the foreign key.
func (s *Service) DeleteFolder(ctx context.Context, userID, folderID string) error {
	if _, err := uuid.Parse(folderID); err != nil {
		return notFound("folder")
	}
	tag, err := s.Pool.Exec(ctx, `DELETE FROM folders WHERE id = $1 AND user_id = $2`, folderID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return notFound("folder")
	}
	return nil
}

// ---------------------------------------------------------------------------
// Tags
// ---------------------------------------------------------------------------

const defaultTagColor = "#6366f1"

func (s *Service) listTagsUnchecked(ctx context.Context, q database.DBTX, projectID string) ([]Tag, error) {
	rows, err := q.Query(ctx, `
		SELECT id::text, project_id::text, name, color, created_at
		FROM tags WHERE project_id = $1
		ORDER BY created_at ASC, name ASC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Tag, 0)
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.ID, &t.ProjectID, &t.Name, &t.Color, &t.CreatedAt); err != nil {
			return nil, err
		}
		t.CreatedAt = utc(t.CreatedAt)
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListTags lists tags in a project owned by the user.
func (s *Service) ListTags(ctx context.Context, userID, projectID string) ([]Tag, error) {
	if err := s.verifyProjectOwnership(ctx, userID, projectID); err != nil {
		return nil, err
	}
	return s.listTagsUnchecked(ctx, s.Pool, projectID)
}

// CreateTag creates a tag inside a project owned by the user.
func (s *Service) CreateTag(ctx context.Context, userID, projectID, name, color string) (Tag, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Tag{}, apperr.Validation("name is required")
	}
	if len(name) > 100 {
		return Tag{}, apperr.Validation("name must be at most 100 characters")
	}
	color = strings.TrimSpace(color)
	if color == "" {
		color = defaultTagColor
	}
	if !colorRe.MatchString(color) {
		return Tag{}, apperr.Validation("color must be a hex color such as #6366f1")
	}
	if err := s.verifyProjectOwnership(ctx, userID, projectID); err != nil {
		return Tag{}, err
	}
	var t Tag
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO tags (project_id, user_id, name, color)
		VALUES ($1, $2, $3, $4)
		RETURNING id::text, project_id::text, name, color, created_at`, projectID, userID, name, color).
		Scan(&t.ID, &t.ProjectID, &t.Name, &t.Color, &t.CreatedAt)
	if err != nil {
		if database.IsUniqueViolation(err, "tags_project_id_name_key") {
			return Tag{}, apperr.Conflict("CONFLICT", "A tag with this name already exists in the project")
		}
		return Tag{}, err
	}
	t.CreatedAt = utc(t.CreatedAt)
	return t, nil
}

// DeleteTag deletes a tag owned by the user. asset_tags rows cascade.
func (s *Service) DeleteTag(ctx context.Context, userID, tagID string) error {
	if _, err := uuid.Parse(tagID); err != nil {
		return notFound("tag")
	}
	tag, err := s.Pool.Exec(ctx, `DELETE FROM tags WHERE id = $1 AND user_id = $2`, tagID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return notFound("tag")
	}
	return nil
}
