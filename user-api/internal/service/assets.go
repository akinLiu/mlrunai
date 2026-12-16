package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"mlrunai/user-api/internal/apperr"
	"mlrunai/user-api/internal/database"
	"mlrunai/user-api/internal/secure"
)

// Asset is the public JSON representation of an asset.
type Asset struct {
	ID          string    `json:"id"`
	ProjectID   *string   `json:"project_id"`
	FolderID    *string   `json:"folder_id"`
	Kind        string    `json:"kind"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"content_type"`
	SizeBytes   int64     `json:"size_bytes"`
	Source      string    `json:"source"`
	ContentURL  string    `json:"content_url"`
	CreatedAt   time.Time `json:"created_at"`
	TagIDs      []string  `json:"tag_ids"`
}

// AssetFile is the metadata needed by the signed file download handler.
type AssetFile struct {
	ID          string
	UserID      string
	ContentType string
	SizeBytes   int64
	StorageKey  string
	Filename    string
}

// allowedContentTypes maps supported upload content types to file extensions.
var allowedContentTypes = map[string]string{
	"image/png":       ".png",
	"image/jpeg":      ".jpg",
	"image/webp":      ".webp",
	"image/gif":       ".gif",
	"video/mp4":       ".mp4",
	"video/webm":      ".webm",
	"video/quicktime": ".mov",
}

// ExtensionForContentType returns the canonical extension for a content type.
func ExtensionForContentType(ct string) string {
	if ext, ok := allowedContentTypes[strings.ToLower(ct)]; ok {
		return ext
	}
	return ".bin"
}

// KindForContentType derives the asset kind (image/video/other).
func KindForContentType(ct string) string {
	ct = strings.ToLower(ct)
	switch {
	case strings.HasPrefix(ct, "image/"):
		return "image"
	case strings.HasPrefix(ct, "video/"):
		return "video"
	default:
		return "other"
	}
}

// SniffContentType detects the actual content type from file bytes. ISO BMFF
// containers (MP4/QuickTime) are classified by ftyp major brand because
// http.DetectContentType only recognizes a narrow set of MP4 signatures.
func SniffContentType(data []byte) string {
	if len(data) >= 12 && string(data[4:8]) == "ftyp" {
		switch string(data[8:12]) {
		case "qt  ":
			return "video/quicktime"
		case "isom", "iso2", "iso3", "iso4", "iso5", "iso6", "mp41", "mp42", "mp71",
			"avc1", "M4V ", "M4VH", "M4VP", "M4A ", "M4B ", "M4P ", "f4v ", "mmp4",
			"dash", "3gp4", "3gp5", "MSNV":
			return "video/mp4"
		}
	}
	return http.DetectContentType(data)
}

// SanitizeFilename strips directory components and control characters from a
// user-supplied filename.
func SanitizeFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(strings.TrimSpace(name))
	if name == "." || name == "/" || name == "" {
		name = "file"
	}
	var b strings.Builder
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	name = b.String()
	if name == "" {
		name = "file"
	}
	if utf8.RuneCountInString(name) > 200 {
		runes := []rune(name)
		name = string(runes[:200])
	}
	return name
}

type assetRow struct {
	ID          string
	UserID      string
	ProjectID   *string
	FolderID    *string
	Kind        string
	Filename    string
	ContentType string
	SizeBytes   int64
	StorageKey  string
	Source      string
	CreatedAt   time.Time
}

const assetColumns = `id::text, user_id::text, project_id::text, folder_id::text, kind, filename,
	content_type, size_bytes, storage_key, source, created_at`

func scanAssetRow(row pgx.Row) (assetRow, error) {
	var a assetRow
	err := row.Scan(&a.ID, &a.UserID, &a.ProjectID, &a.FolderID, &a.Kind, &a.Filename,
		&a.ContentType, &a.SizeBytes, &a.StorageKey, &a.Source, &a.CreatedAt)
	if err != nil {
		return assetRow{}, err
	}
	a.CreatedAt = utc(a.CreatedAt)
	return a, nil
}

func (s *Service) assetJSON(a assetRow, tagIDs []string) Asset {
	if tagIDs == nil {
		tagIDs = []string{}
	}
	return Asset{
		ID:          a.ID,
		ProjectID:   a.ProjectID,
		FolderID:    a.FolderID,
		Kind:        a.Kind,
		Filename:    a.Filename,
		ContentType: a.ContentType,
		SizeBytes:   a.SizeBytes,
		Source:      a.Source,
		ContentURL:  s.SignedURL(a.ID, a.UserID),
		CreatedAt:   a.CreatedAt,
		TagIDs:      tagIDs,
	}
}

// SignedURL generates a fresh 24h signed content URL for an asset.
func (s *Service) SignedURL(assetID, userID string) string {
	return secure.SignedAssetURL(s.Cfg.PublicBaseURL, s.Cfg.AssetSigningSecret, assetID, userID, s.now())
}

func loadAssetTags(ctx context.Context, q database.DBTX, assetIDs []string) (map[string][]string, error) {
	out := make(map[string][]string, len(assetIDs))
	if len(assetIDs) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `
		SELECT at.asset_id::text, at.tag_id::text
		FROM asset_tags at
		JOIN tags t ON t.id = at.tag_id
		WHERE at.asset_id = ANY($1::uuid[])
		ORDER BY t.name ASC, t.id ASC`, assetIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var assetID, tagID string
		if err := rows.Scan(&assetID, &tagID); err != nil {
			return nil, err
		}
		out[assetID] = append(out[assetID], tagID)
	}
	return out, rows.Err()
}

// AssetListFilter holds asset list filters.
type AssetListFilter struct {
	ProjectID string
	FolderID  string
	Kind      string
	Source    string
	Query     string
}

// ListAssets lists the user's non-deleted assets, newest first.
func (s *Service) ListAssets(ctx context.Context, userID string, page Page, f AssetListFilter) (Paginated[Asset], error) {
	out := Paginated[Asset]{Items: make([]Asset, 0), Page: page.Page, PageSize: page.PageSize}
	where := []string{"user_id = $1", "deleted_at IS NULL"}
	args := []any{userID}
	if v := strings.TrimSpace(f.ProjectID); v != "" {
		if _, err := uuid.Parse(v); err != nil {
			return out, apperr.Validation("project_id must be a valid UUID")
		}
		args = append(args, v)
		where = append(where, fmt.Sprintf("project_id = $%d", len(args)))
	}
	if v := strings.TrimSpace(f.FolderID); v != "" {
		if _, err := uuid.Parse(v); err != nil {
			return out, apperr.Validation("folder_id must be a valid UUID")
		}
		args = append(args, v)
		where = append(where, fmt.Sprintf("folder_id = $%d", len(args)))
	}
	if v := strings.TrimSpace(f.Kind); v != "" {
		if v != "image" && v != "video" && v != "other" {
			return out, apperr.Validation("kind must be image, video or other")
		}
		args = append(args, v)
		where = append(where, fmt.Sprintf("kind = $%d", len(args)))
	}
	if v := strings.TrimSpace(f.Source); v != "" {
		if v != "upload" && v != "generated" {
			return out, apperr.Validation("source must be upload or generated")
		}
		args = append(args, v)
		where = append(where, fmt.Sprintf("source = $%d", len(args)))
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		args = append(args, "%"+escapeLike(q)+"%")
		where = append(where, fmt.Sprintf("filename ILIKE $%d ESCAPE '\\'", len(args)))
	}
	whereSQL := strings.Join(where, " AND ")
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM assets WHERE `+whereSQL, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	args = append(args, page.PageSize, page.Offset())
	rows, err := s.Pool.Query(ctx,
		`SELECT `+assetColumns+` FROM assets WHERE `+whereSQL+
			fmt.Sprintf(` ORDER BY created_at DESC, id DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)),
		args...)
	if err != nil {
		return out, err
	}
	rowsList := make([]assetRow, 0, page.PageSize)
	for rows.Next() {
		a, err := scanAssetRow(rows)
		if err != nil {
			rows.Close()
			return out, err
		}
		rowsList = append(rowsList, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	ids := make([]string, len(rowsList))
	for i, a := range rowsList {
		ids[i] = a.ID
	}
	tagMap, err := loadAssetTags(ctx, s.Pool, ids)
	if err != nil {
		return out, err
	}
	for _, a := range rowsList {
		out.Items = append(out.Items, s.assetJSON(a, tagMap[a.ID]))
	}
	return out, nil
}

func (s *Service) loadAsset(ctx context.Context, q database.DBTX, userID, assetID string) (assetRow, error) {
	if _, err := uuid.Parse(assetID); err != nil {
		return assetRow{}, notFound("asset")
	}
	a, err := scanAssetRow(q.QueryRow(ctx,
		`SELECT `+assetColumns+` FROM assets WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL`, assetID, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return assetRow{}, notFound("asset")
	}
	return a, err
}

// GetAsset returns one non-deleted asset owned by the user.
func (s *Service) GetAsset(ctx context.Context, userID, assetID string) (Asset, error) {
	a, err := s.loadAsset(ctx, s.Pool, userID, assetID)
	if err != nil {
		return Asset{}, err
	}
	tags, err := loadAssetTags(ctx, s.Pool, []string{a.ID})
	if err != nil {
		return Asset{}, err
	}
	return s.assetJSON(a, tags[a.ID]), nil
}

// resolveUploadFolder validates project/folder ownership for an upload. It
// returns the resolved project id (folder's project when project was omitted).
func (s *Service) resolveUploadPlacement(ctx context.Context, q database.DBTX, userID string, projectID, folderID *string) (*string, *string, error) {
	var proj, fold *string
	if folderID != nil && strings.TrimSpace(*folderID) != "" {
		fid := strings.TrimSpace(*folderID)
		if _, err := uuid.Parse(fid); err != nil {
			return nil, nil, notFound("folder")
		}
		var fProject string
		err := q.QueryRow(ctx, `SELECT project_id::text FROM folders WHERE id = $1 AND user_id = $2`, fid, userID).Scan(&fProject)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, notFound("folder")
		}
		if err != nil {
			return nil, nil, err
		}
		fold = &fid
		if projectID != nil && strings.TrimSpace(*projectID) != "" {
			pid := strings.TrimSpace(*projectID)
			if _, err := uuid.Parse(pid); err != nil {
				return nil, nil, notFound("project")
			}
			var ok bool
			if err := q.QueryRow(ctx,
				`SELECT EXISTS(SELECT 1 FROM projects WHERE id = $1 AND user_id = $2)`, pid, userID).Scan(&ok); err != nil {
				return nil, nil, err
			}
			if !ok {
				return nil, nil, notFound("project")
			}
			if pid != fProject {
				return nil, nil, apperr.Validation("folder does not belong to the specified project")
			}
			proj = &pid
		} else {
			proj = &fProject
		}
	} else if projectID != nil && strings.TrimSpace(*projectID) != "" {
		pid := strings.TrimSpace(*projectID)
		if _, err := uuid.Parse(pid); err != nil {
			return nil, nil, notFound("project")
		}
		var ok bool
		if err := q.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM projects WHERE id = $1 AND user_id = $2)`, pid, userID).Scan(&ok); err != nil {
			return nil, nil, err
		}
		if !ok {
			return nil, nil, notFound("project")
		}
		proj = &pid
	}
	return proj, fold, nil
}

// UploadAsset validates, sniffs, stores and records an uploaded file.
//
// size may be -1 when unknown (the stream is then buffered up to the limit).
func (s *Service) UploadAsset(ctx context.Context, userID string, projectID, folderID *string, filename string, size int64, r io.Reader) (Asset, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return Asset{}, err
	}
	maxBytes := int64(settings.MaxUploadMB) * 1024 * 1024
	quotaBytes := int64(settings.DefaultStorageQuotaMB) * 1024 * 1024

	if proj, fold, err := s.resolveUploadPlacement(ctx, s.Pool, userID, projectID, folderID); err != nil {
		return Asset{}, err
	} else {
		projectID, folderID = proj, fold
	}

	if size < 0 {
		buf, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
		if err != nil {
			return Asset{}, err
		}
		if int64(len(buf)) > maxBytes {
			return Asset{}, apperr.FileTooLarge()
		}
		size = int64(len(buf))
		r = bytes.NewReader(buf)
	}
	if size > maxBytes {
		return Asset{}, apperr.FileTooLarge()
	}

	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return Asset{}, err
	}
	head = head[:n]
	contentType := SniffContentType(head)
	if _, ok := allowedContentTypes[contentType]; !ok {
		return Asset{}, apperr.UnsupportedFileType()
	}

	filename = SanitizeFilename(filename)
	kind := KindForContentType(contentType)

	// Fast quota check before writing to storage.
	var used int64
	if err := s.Pool.QueryRow(ctx,
		`SELECT COALESCE(SUM(size_bytes), 0) FROM assets WHERE user_id = $1 AND deleted_at IS NULL`, userID).Scan(&used); err != nil {
		return Asset{}, err
	}
	if used+size > quotaBytes {
		return Asset{}, apperr.StorageQuotaExceeded()
	}

	assetID := uuid.NewString()
	ext := ExtensionForContentType(contentType)
	storageKey := fmt.Sprintf("assets/%s/%s%s", userID, assetID, ext)
	stream := io.MultiReader(bytes.NewReader(head), r)
	if err := s.Storage.Put(ctx, storageKey, stream, size, contentType); err != nil {
		return Asset{}, fmt.Errorf("store asset: %w", err)
	}
	stored := true
	defer func() {
		if stored {
			// Only reached when the DB transaction below failed.
			if delErr := s.Storage.Delete(context.WithoutCancel(ctx), storageKey); delErr != nil {
				s.Logger.Printf("failed to clean up orphan asset object %s: %v", storageKey, delErr)
			}
		}
	}()

	var row assetRow
	err = database.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		// Serialize per-user uploads through the wallet row lock so the quota
		// check and insert are atomic.
		if _, err := lockWalletRow(ctx, tx, userID); err != nil {
			return err
		}
		var usedNow int64
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(SUM(size_bytes), 0) FROM assets WHERE user_id = $1 AND deleted_at IS NULL`, userID).Scan(&usedNow); err != nil {
			return err
		}
		if usedNow+size > quotaBytes {
			return apperr.StorageQuotaExceeded()
		}
		row, err = scanAssetRow(tx.QueryRow(ctx, `
			INSERT INTO assets (id, user_id, project_id, folder_id, kind, filename, content_type, size_bytes, storage_key, source)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'upload')
			RETURNING `+assetColumns,
			assetID, userID, projectID, folderID, kind, filename, contentType, size, storageKey))
		return err
	})
	if err != nil {
		return Asset{}, err
	}
	stored = false
	return s.assetJSON(row, []string{}), nil
}

// UpdateAssetInput carries partial asset updates. RawMessage fields distinguish
// absent from explicit JSON null.
type UpdateAssetInput struct {
	Filename *string
	FolderID json.RawMessage
	TagIDs   json.RawMessage
}

// UpdateAsset renames, moves and/or re-tags an asset owned by the user.
func (s *Service) UpdateAsset(ctx context.Context, userID, assetID string, in UpdateAssetInput) (Asset, error) {
	current, err := s.loadAsset(ctx, s.Pool, userID, assetID)
	if err != nil {
		return Asset{}, err
	}
	err = database.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if in.Filename != nil {
			name := SanitizeFilename(*in.Filename)
			if strings.TrimSpace(*in.Filename) == "" {
				return apperr.Validation("filename cannot be empty")
			}
			if _, err := tx.Exec(ctx, `UPDATE assets SET filename = $2 WHERE id = $1`, assetID, name); err != nil {
				return err
			}
			current.Filename = name
		}
		if len(in.FolderID) > 0 {
			trimmed := bytes.TrimSpace(in.FolderID)
			if bytes.Equal(trimmed, []byte("null")) {
				if _, err := tx.Exec(ctx, `UPDATE assets SET folder_id = NULL WHERE id = $1`, assetID); err != nil {
					return err
				}
				current.FolderID = nil
			} else {
				var folderID string
				if err := json.Unmarshal(trimmed, &folderID); err != nil {
					return apperr.Validation("folder_id must be a folder id or null")
				}
				if _, err := uuid.Parse(folderID); err != nil {
					return notFound("folder")
				}
				var folderProject string
				err := tx.QueryRow(ctx,
					`SELECT project_id::text FROM folders WHERE id = $1 AND user_id = $2`, folderID, userID).Scan(&folderProject)
				if errors.Is(err, pgx.ErrNoRows) {
					return notFound("folder")
				}
				if err != nil {
					return err
				}
				if current.ProjectID != nil && *current.ProjectID != folderProject {
					return apperr.Validation("folder does not belong to the asset's project")
				}
				if current.ProjectID == nil {
					if _, err := tx.Exec(ctx,
						`UPDATE assets SET folder_id = $2, project_id = $3 WHERE id = $1`, assetID, folderID, folderProject); err != nil {
						return err
					}
					current.ProjectID = &folderProject
				} else {
					if _, err := tx.Exec(ctx, `UPDATE assets SET folder_id = $2 WHERE id = $1`, assetID, folderID); err != nil {
						return err
					}
				}
				current.FolderID = &folderID
			}
		}
		if len(in.TagIDs) > 0 {
			trimmed := bytes.TrimSpace(in.TagIDs)
			if bytes.Equal(trimmed, []byte("null")) {
				return apperr.Validation("tag_ids must be an array of tag ids")
			}
			var rawIDs []string
			if err := json.Unmarshal(trimmed, &rawIDs); err != nil {
				return apperr.Validation("tag_ids must be an array of tag ids")
			}
			ids := make([]string, 0, len(rawIDs))
			seen := make(map[string]struct{}, len(rawIDs))
			for _, raw := range rawIDs {
				id := strings.ToLower(strings.TrimSpace(raw))
				if _, err := uuid.Parse(id); err != nil {
					return notFound("tag")
				}
				if _, dup := seen[id]; dup {
					continue
				}
				seen[id] = struct{}{}
				ids = append(ids, id)
			}
			if len(ids) > 0 {
				rows, err := tx.Query(ctx,
					`SELECT id::text, project_id::text FROM tags WHERE id = ANY($1::uuid[]) AND user_id = $2`, ids, userID)
				if err != nil {
					return err
				}
				found := 0
				for rows.Next() {
					var tagID, tagProject string
					if err := rows.Scan(&tagID, &tagProject); err != nil {
						rows.Close()
						return err
					}
					found++
					if current.ProjectID != nil && *current.ProjectID != tagProject {
						rows.Close()
						return apperr.Validation("tag does not belong to the asset's project")
					}
				}
				rows.Close()
				if err := rows.Err(); err != nil {
					return err
				}
				if found != len(ids) {
					return notFound("tag")
				}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM asset_tags WHERE asset_id = $1`, assetID); err != nil {
				return err
			}
			if len(ids) > 0 {
				if _, err := tx.Exec(ctx,
					`INSERT INTO asset_tags (asset_id, tag_id) SELECT $1, unnest($2::uuid[])`, assetID, ids); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return Asset{}, err
	}
	return s.GetAsset(ctx, userID, assetID)
}

// DeleteAsset soft-deletes an asset owned by the user.
func (s *Service) DeleteAsset(ctx context.Context, userID, assetID string) error {
	if _, err := uuid.Parse(assetID); err != nil {
		return notFound("asset")
	}
	tag, err := s.Pool.Exec(ctx,
		`UPDATE assets SET deleted_at = now() WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL`, assetID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return notFound("asset")
	}
	return nil
}

// LookupAssetFile resolves non-deleted asset metadata for authorized download.
func (s *Service) LookupAssetFile(ctx context.Context, assetID string) (AssetFile, error) {
	if _, err := uuid.Parse(assetID); err != nil {
		return AssetFile{}, notFound("asset")
	}
	var f AssetFile
	err := s.Pool.QueryRow(ctx, `
		SELECT id::text, user_id::text, content_type, size_bytes, storage_key, filename
		FROM assets WHERE id = $1 AND deleted_at IS NULL`, assetID).
		Scan(&f.ID, &f.UserID, &f.ContentType, &f.SizeBytes, &f.StorageKey, &f.Filename)
	if errors.Is(err, pgx.ErrNoRows) {
		return AssetFile{}, notFound("asset")
	}
	return f, err
}
