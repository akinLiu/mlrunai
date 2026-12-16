package integration

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"mlrunai/user-api/internal/service"
)

type deletedResp struct {
	Deleted bool `json:"deleted"`
}

type projectListResp struct {
	Items    []service.Project `json:"items"`
	Total    int               `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
}

// TestProjectsFoldersTagsAssets covers scenario 8: project CRUD, folder and tag
// CRUD (uniqueness, cascade behavior), asset uploads (type sniffing, placement,
// size/quota limits, bad type rejection), asset updates/tagging, soft delete,
// and project deletion semantics (assets soft-deleted, folders/tags cascaded,
// tasks preserved with project_id NULL).
func TestProjectsFoldersTagsAssets(t *testing.T) {
	e := newTestEnv(t)
	token, user := e.signup("creator@example.com")
	bobToken, _ := e.signup("bob-proj@example.com")

	// Default project id via list.
	var pl projectListResp
	e.do(http.MethodGet, "/api/web/projects", token, nil, nil).expect(t, http.StatusOK).decode(t, &pl)
	if pl.Total != 1 || len(pl.Items) != 1 || !pl.Items[0].IsDefault {
		t.Fatalf("expected one default project, got %+v", pl)
	}
	defaultProjectID := pl.Items[0].ID

	// --- project CRUD ----------------------------------------------------------
	p1Resp := e.do(http.MethodPost, "/api/web/projects", token, map[string]any{
		"name": "Workspace", "description": "primary workspace",
	}, nil).expect(t, http.StatusCreated)
	var p1 service.Project
	p1Resp.decode(t, &p1)
	if p1.IsDefault || p1.Status != "active" || p1.Name != "Workspace" || p1.Description != "primary workspace" ||
		p1.AssetsCount != 0 || p1.TasksCount != 0 {
		t.Fatalf("unexpected created project: %+v", p1)
	}
	var p2, p3, pDel service.Project
	e.do(http.MethodPost, "/api/web/projects", token, map[string]any{"name": "Other"}, nil).
		expect(t, http.StatusCreated).decode(t, &p2)
	e.do(http.MethodPost, "/api/web/projects", token, map[string]any{"name": "Archive Me"}, nil).
		expect(t, http.StatusCreated).decode(t, &p3)
	e.do(http.MethodPost, "/api/web/projects", token, map[string]any{"name": "Doomed"}, nil).
		expect(t, http.StatusCreated).decode(t, &pDel)

	// Project validation.
	e.do(http.MethodPost, "/api/web/projects", token, map[string]any{"name": "  "}, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPost, "/api/web/projects", token, map[string]any{"name": strings.Repeat("x", 201)}, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPost, "/api/web/projects", token, map[string]any{
		"name": "ok", "description": strings.Repeat("d", 2001),
	}, nil).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPost, "/api/web/projects", token, "not-an-object", nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")

	// Project detail: empty folders/tags arrays.
	var detail service.ProjectDetail
	e.do(http.MethodGet, "/api/web/projects/"+p1.ID, token, nil, nil).expect(t, http.StatusOK).decode(t, &detail)
	if detail.ID != p1.ID || detail.Folders == nil || detail.Tags == nil || len(detail.Folders) != 0 || len(detail.Tags) != 0 {
		t.Fatalf("unexpected project detail: %+v", detail)
	}

	// Project PATCH.
	var patched service.Project
	e.do(http.MethodPatch, "/api/web/projects/"+p3.ID, token, map[string]any{
		"name": "Archive Me 2", "description": "later", "status": "archived",
	}, nil).expect(t, http.StatusOK).decode(t, &patched)
	if patched.Name != "Archive Me 2" || patched.Status != "archived" || patched.Description != "later" {
		t.Fatalf("unexpected patched project: %+v", patched)
	}
	e.do(http.MethodPatch, "/api/web/projects/"+p3.ID, token, map[string]any{"status": "bogus"}, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPatch, "/api/web/projects/"+p3.ID, token, map[string]any{"name": ""}, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPatch, "/api/web/projects/"+p3.ID, token, map[string]any{}, nil).
		expect(t, http.StatusOK)
	e.do(http.MethodPatch, "/api/web/projects/not-a-uuid", token, map[string]any{"name": "x"}, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodPatch, "/api/web/projects/"+p3.ID, bobToken, map[string]any{"name": "hijack"}, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodGet, "/api/web/projects/"+p1.ID, bobToken, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodDelete, "/api/web/projects/"+p1.ID, bobToken, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodGet, "/api/web/projects/not-a-uuid", token, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// --- folders ---------------------------------------------------------------
	var f1, f2 service.Folder
	e.do(http.MethodPost, "/api/web/projects/"+p1.ID+"/folders", token, map[string]any{"name": "Refs"}, nil).
		expect(t, http.StatusCreated).decode(t, &f1)
	if f1.ProjectID != p1.ID || f1.Name != "Refs" {
		t.Fatalf("unexpected folder: %+v", f1)
	}
	e.do(http.MethodPost, "/api/web/projects/"+p1.ID+"/folders", token, map[string]any{"name": "Outputs"}, nil).
		expect(t, http.StatusCreated).decode(t, &f2)
	// Duplicate name in the same project conflicts; same name in another project is fine.
	e.do(http.MethodPost, "/api/web/projects/"+p1.ID+"/folders", token, map[string]any{"name": "Refs"}, nil).
		expectErr(t, http.StatusConflict, "CONFLICT")
	var f2b service.Folder
	e.do(http.MethodPost, "/api/web/projects/"+p2.ID+"/folders", token, map[string]any{"name": "Refs"}, nil).
		expect(t, http.StatusCreated).decode(t, &f2b)
	e.do(http.MethodPost, "/api/web/projects/"+p1.ID+"/folders", token, map[string]any{"name": "  "}, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPost, "/api/web/projects/not-a-uuid/folders", token, map[string]any{"name": "x"}, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodPost, "/api/web/projects/"+p1.ID+"/folders", bobToken, map[string]any{"name": "x"}, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodGet, "/api/web/projects/"+p1.ID+"/folders", bobToken, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// Rename + rename conflict.
	var renamed service.Folder
	e.do(http.MethodPatch, "/api/web/folders/"+f1.ID, token, map[string]any{"name": "References"}, nil).
		expect(t, http.StatusOK).decode(t, &renamed)
	if renamed.Name != "References" || renamed.ID != f1.ID {
		t.Fatalf("unexpected renamed folder: %+v", renamed)
	}
	e.do(http.MethodPatch, "/api/web/folders/"+f1.ID, token, map[string]any{"name": "Outputs"}, nil).
		expectErr(t, http.StatusConflict, "CONFLICT")
	e.do(http.MethodPatch, "/api/web/folders/"+f1.ID, token, map[string]any{"name": " "}, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPatch, "/api/web/folders/"+f1.ID, bobToken, map[string]any{"name": "x"}, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodPatch, "/api/web/folders/not-a-uuid", token, map[string]any{"name": "x"}, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")

	var folderList struct {
		Items []service.Folder `json:"items"`
	}
	e.do(http.MethodGet, "/api/web/projects/"+p1.ID+"/folders", token, nil, nil).
		expect(t, http.StatusOK).decode(t, &folderList)
	if len(folderList.Items) != 2 {
		t.Fatalf("expected 2 folders in p1, got %+v", folderList.Items)
	}

	// --- tags ------------------------------------------------------------------
	var t1, t2, tOther service.Tag
	e.do(http.MethodPost, "/api/web/projects/"+p1.ID+"/tags", token, map[string]any{"name": "fav"}, nil).
		expect(t, http.StatusCreated).decode(t, &t1)
	if t1.Color != "#6366f1" || t1.ProjectID != p1.ID {
		t.Fatalf("expected default tag color #6366f1, got %+v", t1)
	}
	e.do(http.MethodPost, "/api/web/projects/"+p1.ID+"/tags", token, map[string]any{"name": "red", "color": "#ff0000"}, nil).
		expect(t, http.StatusCreated).decode(t, &t2)
	if t2.Color != "#ff0000" {
		t.Fatalf("custom tag color not preserved: %+v", t2)
	}
	e.do(http.MethodPost, "/api/web/projects/"+p1.ID+"/tags", token, map[string]any{"name": "bad", "color": "red"}, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPost, "/api/web/projects/"+p1.ID+"/tags", token, map[string]any{"name": ""}, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPost, "/api/web/projects/"+p1.ID+"/tags", token, map[string]any{"name": "fav"}, nil).
		expectErr(t, http.StatusConflict, "CONFLICT")
	e.do(http.MethodPost, "/api/web/projects/"+p2.ID+"/tags", token, map[string]any{"name": "other-tag"}, nil).
		expect(t, http.StatusCreated).decode(t, &tOther)
	e.do(http.MethodPost, "/api/web/projects/"+p1.ID+"/tags", bobToken, map[string]any{"name": "x"}, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodGet, "/api/web/projects/"+p1.ID+"/tags", bobToken, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")

	var tagList struct {
		Items []service.Tag `json:"items"`
	}
	e.do(http.MethodGet, "/api/web/projects/"+p1.ID+"/tags", token, nil, nil).
		expect(t, http.StatusOK).decode(t, &tagList)
	if len(tagList.Items) != 2 {
		t.Fatalf("expected 2 tags in p1, got %+v", tagList.Items)
	}
	e.do(http.MethodDelete, "/api/web/tags/not-a-uuid", token, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodDelete, "/api/web/tags/"+t1.ID, bobToken, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// Bob owns a project/folder/tag for ownership tests.
	var bobProject service.Project
	e.do(http.MethodPost, "/api/web/projects", bobToken, map[string]any{"name": "Bob Project"}, nil).
		expect(t, http.StatusCreated).decode(t, &bobProject)
	var bobFolder service.Folder
	e.do(http.MethodPost, "/api/web/projects/"+bobProject.ID+"/folders", bobToken, map[string]any{"name": "Bob Folder"}, nil).
		expect(t, http.StatusCreated).decode(t, &bobFolder)
	var bobTag service.Tag
	e.do(http.MethodPost, "/api/web/projects/"+bobProject.ID+"/tags", bobToken, map[string]any{"name": "bob-tag"}, nil).
		expect(t, http.StatusCreated).decode(t, &bobTag)

	// --- asset uploads ---------------------------------------------------------
	// PNG into p1/f1.
	assetA := e.uploadWebAsset(token, "pic.png", testPNG, map[string]string{
		"project_id": p1.ID, "folder_id": f1.ID,
	})
	if assetA.ProjectID == nil || *assetA.ProjectID != p1.ID || assetA.FolderID == nil || *assetA.FolderID != f1.ID {
		t.Fatalf("asset A placement wrong: %+v", assetA)
	}
	if assetA.Kind != "image" || assetA.ContentType != "image/png" || assetA.SizeBytes != int64(len(testPNG)) ||
		assetA.Source != "upload" || assetA.Filename != "pic.png" || assetA.TagIDs == nil || len(assetA.TagIDs) != 0 {
		t.Fatalf("unexpected asset A: %+v", assetA)
	}
	// Content URL download.
	code, body, hdr := e.rawGet(assetA.ContentURL)
	if code != http.StatusOK || !bytes.Equal(body, testPNG) {
		t.Fatalf("asset A download failed: code=%d len=%d", code, len(body))
	}
	if ct := hdr.Get("Content-Type"); ct != "image/png" {
		t.Fatalf("asset A content-type header = %q", ct)
	}
	if cd := hdr.Get("Content-Disposition"); !strings.HasPrefix(cd, "inline") || !strings.Contains(cd, "pic.png") {
		t.Fatalf("asset A content-disposition = %q", cd)
	}
	if hdr.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected nosniff header")
	}
	// Verify the signed URL points at the asset content endpoint.
	if !strings.Contains(assetA.ContentURL, "/api/files/"+assetA.ID+"?") || !strings.Contains(assetA.ContentURL, "sig=") {
		t.Fatalf("unexpected content_url: %s", assetA.ContentURL)
	}

	// MP4 into p1 root.
	assetB := e.uploadWebAsset(token, "clip.mp4", testMP4, map[string]string{"project_id": p1.ID})
	if assetB.Kind != "video" || assetB.ContentType != "video/mp4" || assetB.FolderID != nil ||
		assetB.ProjectID == nil || *assetB.ProjectID != p1.ID || assetB.Filename != "clip.mp4" {
		t.Fatalf("unexpected asset B: %+v", assetB)
	}
	// QuickTime sniffing special case.
	quicktime := append([]byte{0x00, 0x00, 0x00, 0x14, 'f', 't', 'y', 'p', 'q', 't', ' ', ' '}, bytes.Repeat([]byte{0x11}, 32)...)
	assetC := e.uploadWebAsset(token, "movie.mov", quicktime, map[string]string{"project_id": p1.ID, "folder_id": f2.ID})
	if assetC.Kind != "video" || assetC.ContentType != "video/quicktime" {
		t.Fatalf("expected quicktime sniffing, got %q/%q", assetC.Kind, assetC.ContentType)
	}
	// Folder-only upload derives the project from the folder.
	assetE := e.uploadWebAsset(token, "in-folder.png", testPNG, map[string]string{"folder_id": f1.ID})
	if assetE.ProjectID == nil || *assetE.ProjectID != p1.ID || assetE.FolderID == nil || *assetE.FolderID != f1.ID {
		t.Fatalf("folder-only upload should derive project: %+v", assetE)
	}
	// Filename sanitization.
	assetD := e.uploadWebAsset(token, "../../evil.png", testPNG, nil)
	if assetD.Filename != "evil.png" {
		t.Fatalf("filename not sanitized: %q", assetD.Filename)
	}
	// Raw control characters cannot be carried in a MIME header; the sanitizer
	// still strips them for names derived from other sources.
	if got := service.SanitizeFilename("../../evil\x01.png"); got != "evil.png" {
		t.Fatalf("control characters not stripped: %q", got)
	}
	if assetD.ProjectID != nil || assetD.FolderID != nil {
		t.Fatalf("upload without placement should have nil project/folder: %+v", assetD)
	}

	// Placement validation errors.
	e.upload("/api/web/assets", token, "file", "x.png", testPNG, map[string]string{
		"project_id": p1.ID, "folder_id": f2b.ID, // folder belongs to p2
	}).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.upload("/api/web/assets", token, "file", "x.png", testPNG, map[string]string{
		"project_id": bobProject.ID,
	}).expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.upload("/api/web/assets", token, "file", "x.png", testPNG, map[string]string{
		"folder_id": bobFolder.ID,
	}).expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.upload("/api/web/assets", token, "file", "x.png", testPNG, map[string]string{
		"project_id": "00000000-0000-0000-0000-000000000000",
	}).expectErr(t, http.StatusNotFound, "NOT_FOUND")
	// Missing file field.
	e.upload("/api/web/assets", token, "other", "x.png", testPNG, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	// Unsupported type.
	e.upload("/api/web/assets", token, "file", "notes.txt", []byte("hello, plain text"), nil).
		expectErr(t, http.StatusUnsupportedMediaType, "UNSUPPORTED_FILE_TYPE")
	e.upload("/api/web/assets", token, "file", "allowed.gif", []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), nil).
		expect(t, http.StatusCreated)

	// Size limit: max_upload_mb=1 rejects a ~1MB+ upload with 413.
	e.setSetting("max_upload_mb", "1")
	tooBig := append(append([]byte{}, testPNG...), bytes.Repeat([]byte{0x41}, (1<<20)+512-len(testPNG))...)
	e.upload("/api/web/assets", token, "file", "big.png", tooBig, nil).
		expectErr(t, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE")
	e.setSetting("max_upload_mb", "50")

	// Quota: default_storage_quota_mb=1 rejects the second ~600KB upload.
	e.setSetting("default_storage_quota_mb", "1")
	chunk := append(append([]byte{}, testPNG...), bytes.Repeat([]byte{0x42}, 600*1024-len(testPNG))...)
	big1 := e.uploadWebAsset(token, "big1.png", chunk, nil)
	if big1.SizeBytes != int64(len(chunk)) {
		t.Fatalf("unexpected big1 size: %d", big1.SizeBytes)
	}
	e.upload("/api/web/assets", token, "file", "big2.png", chunk, nil).
		expectErr(t, http.StatusForbidden, "STORAGE_QUOTA_EXCEEDED")
	e.setSetting("default_storage_quota_mb", "10240")
	// After restoring quota, a new upload succeeds; big2 was not persisted.
	big2 := e.uploadWebAsset(token, "big2.png", testPNG, nil)
	if big2.Filename != "big2.png" {
		t.Fatalf("unexpected big2: %+v", big2)
	}

	// --- asset listing/filtering ----------------------------------------------
	var al struct {
		Items []service.Asset `json:"items"`
		Total int             `json:"total"`
	}
	e.do(http.MethodGet, "/api/web/assets?project_id="+p1.ID, token, nil, nil).
		expect(t, http.StatusOK).decode(t, &al)
	// p1 assets: pic.png, clip.mp4, movie.mov, in-folder.png (assetA, B, C, E).
	if al.Total != 4 || len(al.Items) != 4 {
		t.Fatalf("expected 4 assets in p1, got total=%d len=%d", al.Total, len(al.Items))
	}
	for _, a := range al.Items {
		if a.ProjectID == nil || *a.ProjectID != p1.ID {
			t.Fatalf("project filter returned foreign asset: %+v", a)
		}
	}
	e.do(http.MethodGet, "/api/web/assets?folder_id="+f1.ID, token, nil, nil).
		expect(t, http.StatusOK).decode(t, &al)
	if al.Total != 2 {
		t.Fatalf("expected 2 assets in folder f1 (pic.png, in-folder.png), got %d", al.Total)
	}
	e.do(http.MethodGet, "/api/web/assets?project_id="+p1.ID+"&kind=video", token, nil, nil).
		expect(t, http.StatusOK).decode(t, &al)
	if al.Total != 2 {
		t.Fatalf("expected 2 video assets in p1, got %d", al.Total)
	}
	e.do(http.MethodGet, "/api/web/assets?source=generated", token, nil, nil).
		expect(t, http.StatusOK).decode(t, &al)
	if al.Total != 0 {
		t.Fatalf("expected no generated assets, got %d", al.Total)
	}
	e.do(http.MethodGet, "/api/web/assets?q=evil", token, nil, nil).
		expect(t, http.StatusOK).decode(t, &al)
	if al.Total != 1 || al.Items[0].Filename != "evil.png" {
		t.Fatalf("q filter expected sanitized asset, got %+v", al)
	}
	e.do(http.MethodGet, "/api/web/assets?kind=bogus", token, nil, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodGet, "/api/web/assets?source=bogus", token, nil, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodGet, "/api/web/assets?project_id=nope", token, nil, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodGet, "/api/web/assets?folder_id=nope", token, nil, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")

	// --- asset get/patch/tagging/ownership --------------------------------------
	// Cross-user access is 404 across the board.
	e.do(http.MethodGet, "/api/web/assets/"+assetA.ID, bobToken, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodPatch, "/api/web/assets/"+assetA.ID, bobToken, map[string]any{"filename": "x.png"}, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodDelete, "/api/web/assets/"+assetA.ID, bobToken, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodGet, "/api/web/assets/not-a-uuid", token, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodGet, "/api/web/assets/00000000-0000-0000-0000-000000000000", token, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// Rename + move + tag assetB.
	var upd service.Asset
	e.do(http.MethodPatch, "/api/web/assets/"+assetB.ID, token, map[string]any{"filename": "renamed.mp4"}, nil).
		expect(t, http.StatusOK).decode(t, &upd)
	if upd.Filename != "renamed.mp4" {
		t.Fatalf("rename failed: %+v", upd)
	}
	e.do(http.MethodPatch, "/api/web/assets/"+assetB.ID, token, map[string]any{"filename": "  "}, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPatch, "/api/web/assets/"+assetB.ID, token, map[string]any{"folder_id": f2.ID}, nil).
		expect(t, http.StatusOK).decode(t, &upd)
	if upd.FolderID == nil || *upd.FolderID != f2.ID || upd.ProjectID == nil || *upd.ProjectID != p1.ID {
		t.Fatalf("move into folder failed: %+v", upd)
	}
	// Folder from another project -> 400; foreign folder -> 404; unknown -> 404.
	e.do(http.MethodPatch, "/api/web/assets/"+assetB.ID, token, map[string]any{"folder_id": f2b.ID}, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPatch, "/api/web/assets/"+assetB.ID, token, map[string]any{"folder_id": bobFolder.ID}, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodPatch, "/api/web/assets/"+assetB.ID, token, map[string]any{"folder_id": "not-a-uuid"}, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodPatch, "/api/web/assets/"+assetB.ID, token, map[string]any{"folder_id": 123}, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	// Clear folder with null; project remains.
	e.do(http.MethodPatch, "/api/web/assets/"+assetB.ID, token, map[string]any{"folder_id": nil}, nil).
		expect(t, http.StatusOK).decode(t, &upd)
	if upd.FolderID != nil || upd.ProjectID == nil || *upd.ProjectID != p1.ID {
		t.Fatalf("clearing folder failed: %+v", upd)
	}
	// Tags: duplicates are de-duplicated and returned sorted by name.
	e.do(http.MethodPatch, "/api/web/assets/"+assetB.ID, token, map[string]any{
		"tag_ids": []string{t2.ID, t1.ID, t1.ID},
	}, nil).expect(t, http.StatusOK).decode(t, &upd)
	if len(upd.TagIDs) != 2 || upd.TagIDs[0] != t1.ID || upd.TagIDs[1] != t2.ID {
		t.Fatalf("expected [fav, red] tags (sorted by name), got %+v", upd.TagIDs)
	}
	// Tag from another project (same user) -> 400; foreign tag -> 404; bad ids.
	e.do(http.MethodPatch, "/api/web/assets/"+assetB.ID, token, map[string]any{
		"tag_ids": []string{tOther.ID},
	}, nil).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPatch, "/api/web/assets/"+assetB.ID, token, map[string]any{
		"tag_ids": []string{bobTag.ID},
	}, nil).expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodPatch, "/api/web/assets/"+assetB.ID, token, map[string]any{
		"tag_ids": []string{"not-a-uuid"},
	}, nil).expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodPatch, "/api/web/assets/"+assetB.ID, token, map[string]any{
		"tag_ids": nil,
	}, nil).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPatch, "/api/web/assets/"+assetB.ID, token, map[string]any{
		"tag_ids": "not-an-array",
	}, nil).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	// Clearing tags with an empty array.
	e.do(http.MethodPatch, "/api/web/assets/"+assetB.ID, token, map[string]any{
		"tag_ids": []string{},
	}, nil).expect(t, http.StatusOK).decode(t, &upd)
	if upd.TagIDs == nil || len(upd.TagIDs) != 0 {
		t.Fatalf("expected empty tag list, got %+v", upd.TagIDs)
	}
	// Asset updates on unknown asset -> 404.
	e.do(http.MethodPatch, "/api/web/assets/00000000-0000-0000-0000-000000000000", token, map[string]any{"filename": "x"}, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// --- tag deletion cascades asset_tags --------------------------------------
	e.do(http.MethodPatch, "/api/web/assets/"+assetA.ID, token, map[string]any{
		"tag_ids": []string{t1.ID, t2.ID},
	}, nil).expect(t, http.StatusOK)
	var gotA service.Asset
	e.do(http.MethodGet, "/api/web/assets/"+assetA.ID, token, nil, nil).expect(t, http.StatusOK).decode(t, &gotA)
	if len(gotA.TagIDs) != 2 {
		t.Fatalf("expected asset A to have 2 tags, got %+v", gotA.TagIDs)
	}
	e.do(http.MethodDelete, "/api/web/tags/"+t2.ID, token, nil, nil).expect(t, http.StatusOK)
	e.do(http.MethodDelete, "/api/web/tags/"+t2.ID, token, nil, nil).expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodGet, "/api/web/assets/"+assetA.ID, token, nil, nil).expect(t, http.StatusOK).decode(t, &gotA)
	if len(gotA.TagIDs) != 1 || gotA.TagIDs[0] != t1.ID {
		t.Fatalf("tag delete should cascade: %+v", gotA.TagIDs)
	}
	var leftover int
	if err := e.Pool.QueryRow(e.ctx(), `SELECT count(*) FROM asset_tags WHERE tag_id = $1`, t2.ID).Scan(&leftover); err != nil || leftover != 0 {
		t.Fatalf("expected 0 asset_tags rows for deleted tag, got %d (%v)", leftover, err)
	}

	// --- folder deletion clears folder_id on assets ----------------------------
	// assetC lives in f2; deleting f2 must keep assetC (project p1, folder NULL).
	e.do(http.MethodDelete, "/api/web/folders/"+f2.ID, token, nil, nil).expect(t, http.StatusOK)
	e.do(http.MethodDelete, "/api/web/folders/"+f2.ID, token, nil, nil).expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodDelete, "/api/web/folders/not-a-uuid", token, nil, nil).expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodDelete, "/api/web/folders/"+f1.ID, bobToken, nil, nil).expectErr(t, http.StatusNotFound, "NOT_FOUND")
	var gotC service.Asset
	e.do(http.MethodGet, "/api/web/assets/"+assetC.ID, token, nil, nil).expect(t, http.StatusOK).decode(t, &gotC)
	if gotC.FolderID != nil || gotC.ProjectID == nil || *gotC.ProjectID != p1.ID {
		t.Fatalf("folder deletion should null folder_id but keep project: %+v", gotC)
	}
	e.do(http.MethodGet, "/api/web/projects/"+p1.ID+"/folders", token, nil, nil).
		expect(t, http.StatusOK).decode(t, &folderList)
	if len(folderList.Items) != 1 || folderList.Items[0].ID != f1.ID {
		t.Fatalf("expected only f1 remaining, got %+v", folderList.Items)
	}

	// --- asset soft delete ------------------------------------------------------
	e.do(http.MethodDelete, "/api/web/assets/"+assetA.ID, token, nil, nil).
		expect(t, http.StatusOK)
	var del deletedResp
	// double delete -> 404
	e.do(http.MethodDelete, "/api/web/assets/"+assetA.ID, token, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodGet, "/api/web/assets/"+assetA.ID, token, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	// Signed URL no longer resolves after soft delete; row retained with deleted_at.
	if code, _, _ := e.rawGet(assetA.ContentURL); code != http.StatusNotFound {
		t.Fatalf("deleted asset content_url should 404, got %d", code)
	}
	var deletedAt *string
	if err := e.Pool.QueryRow(e.ctx(), `SELECT deleted_at::text FROM assets WHERE id = $1`, assetA.ID).Scan(&deletedAt); err != nil || deletedAt == nil {
		t.Fatalf("asset A should be soft-deleted (row kept): %v", err)
	}
	e.do(http.MethodDelete, "/api/web/assets/not-a-uuid", token, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// --- project deletion -------------------------------------------------------
	// Build pDel with assets, folder, tag and a queued task.
	var fDoom service.Folder
	e.do(http.MethodPost, "/api/web/projects/"+pDel.ID+"/folders", token, map[string]any{"name": "Inner"}, nil).
		expect(t, http.StatusCreated).decode(t, &fDoom)
	var tDel service.Tag
	e.do(http.MethodPost, "/api/web/projects/"+pDel.ID+"/tags", token, map[string]any{"name": "doom-tag"}, nil).
		expect(t, http.StatusCreated).decode(t, &tDel)

	e.mustGrant(user.ID, 100000, "grant-projects-1")
	gptVersion := e.versionID("gpt-image-1")
	e.bind(gptVersion, "openai_images", "http://unused.invalid", "k", nil, "gpt")
	var projTask service.Task
	e.createTask(token, map[string]any{
		"project_id": pDel.ID, "model_version_id": gptVersion, "prompt": "kept task", "idempotency_key": "del-proj-task",
	}).expect(t, http.StatusCreated).decode(t, &projTask)
	if projTask.ProjectID == nil || *projTask.ProjectID != pDel.ID {
		t.Fatalf("task should be placed in pDel: %+v", projTask)
	}

	assetDel := e.uploadWebAsset(token, "doomed.png", testPNG, map[string]string{
		"project_id": pDel.ID, "folder_id": fDoom.ID,
	})
	e.do(http.MethodPatch, "/api/web/assets/"+assetDel.ID, token, map[string]any{
		"tag_ids": []string{tDel.ID},
	}, nil).expect(t, http.StatusOK)

	// Counts on the project detail.
	e.do(http.MethodGet, "/api/web/projects/"+pDel.ID, token, nil, nil).expect(t, http.StatusOK).decode(t, &detail)
	if detail.AssetsCount != 1 || detail.TasksCount != 1 || len(detail.Folders) != 1 || len(detail.Tags) != 1 {
		t.Fatalf("unexpected pDel detail before delete: %+v", detail)
	}

	// Default project cannot be deleted.
	e.do(http.MethodDelete, "/api/web/projects/"+defaultProjectID, token, nil, nil).
		expectErr(t, http.StatusBadRequest, "DEFAULT_PROJECT")
	e.do(http.MethodDelete, "/api/web/projects/not-a-uuid", token, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodDelete, "/api/web/projects/00000000-0000-0000-0000-000000000000", token, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// Delete pDel.
	e.do(http.MethodDelete, "/api/web/projects/"+pDel.ID, token, nil, nil).
		expect(t, http.StatusOK).decode(t, &del)
	if !del.Deleted {
		t.Fatalf("expected deleted=true")
	}
	e.do(http.MethodDelete, "/api/web/projects/"+pDel.ID, token, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodGet, "/api/web/projects/"+pDel.ID, token, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// Asset soft-deleted and unreachable.
	e.do(http.MethodGet, "/api/web/assets/"+assetDel.ID, token, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodPatch, "/api/web/assets/"+assetDel.ID, token, map[string]any{"filename": "x.png"}, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	if code, _, _ := e.rawGet(assetDel.ContentURL); code != http.StatusNotFound {
		t.Fatalf("asset in deleted project should not download, got %d", code)
	}
	e.do(http.MethodGet, "/api/web/assets?project_id="+pDel.ID, token, nil, nil).
		expect(t, http.StatusOK).decode(t, &al)
	if al.Total != 0 {
		t.Fatalf("deleted project should have no listed assets, got %d", al.Total)
	}

	// Folders and tags cascaded; asset row retained with deleted_at.
	var folderCount, tagCount, assetTagCount int
	if err := e.Pool.QueryRow(e.ctx(), `SELECT count(*) FROM folders WHERE project_id = $1`, pDel.ID).Scan(&folderCount); err != nil || folderCount != 0 {
		t.Fatalf("folders should cascade: %d (%v)", folderCount, err)
	}
	if err := e.Pool.QueryRow(e.ctx(), `SELECT count(*) FROM tags WHERE project_id = $1`, pDel.ID).Scan(&tagCount); err != nil || tagCount != 0 {
		t.Fatalf("tags should cascade: %d (%v)", tagCount, err)
	}
	if err := e.Pool.QueryRow(e.ctx(), `SELECT count(*) FROM asset_tags WHERE tag_id = $1`, tDel.ID).Scan(&assetTagCount); err != nil || assetTagCount != 0 {
		t.Fatalf("asset_tags should cascade with deleted tag: %d (%v)", assetTagCount, err)
	}
	if err := e.Pool.QueryRow(e.ctx(), `SELECT deleted_at::text FROM assets WHERE id = $1`, assetDel.ID).Scan(&deletedAt); err != nil || deletedAt == nil {
		t.Fatalf("project asset should be soft-deleted: %v", err)
	}
	e.do(http.MethodPatch, "/api/web/folders/"+fDoom.ID, token, map[string]any{"name": "gone"}, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodDelete, "/api/web/tags/"+tDel.ID, token, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// Task preserved with project_id NULL; wallet/ledger untouched by deletion.
	var dbProjectID *string
	if err := e.Pool.QueryRow(e.ctx(), `SELECT project_id::text FROM tasks WHERE id = $1`, projTask.ID).Scan(&dbProjectID); err != nil {
		t.Fatalf("task should still exist: %v", err)
	}
	if dbProjectID != nil {
		t.Fatalf("task project_id should be NULL after project delete, got %v", *dbProjectID)
	}
	var gotTask service.Task
	e.do(http.MethodGet, "/api/web/tasks/"+projTask.ID, token, nil, nil).
		expect(t, http.StatusOK).decode(t, &gotTask)
	if gotTask.ProjectID != nil || gotTask.Status != "queued" || gotTask.PriceMicros != 40000 || gotTask.ID != projTask.ID {
		t.Fatalf("unexpected preserved task: %+v", gotTask)
	}
	w := e.wallet(token)
	if w.AvailableMicros != 60000 || w.FrozenMicros != 40000 {
		t.Fatalf("project deletion must not touch wallet: %+v", w)
	}
	entries := e.ledger(token)
	if len(entries) != 2 {
		t.Fatalf("expected grant + freeze ledger entries, got %d", len(entries))
	}

	// --- project listing filters/pagination -------------------------------------
	// Remaining projects: default(active), p1(active), p2(active), p3(archived).
	e.do(http.MethodGet, "/api/web/projects", token, nil, nil).expect(t, http.StatusOK).decode(t, &pl)
	if pl.Total != 4 {
		t.Fatalf("expected 4 remaining projects, got %d", pl.Total)
	}
	e.do(http.MethodGet, "/api/web/projects?status=archived", token, nil, nil).expect(t, http.StatusOK).decode(t, &pl)
	if pl.Total != 1 || pl.Items[0].ID != p3.ID {
		t.Fatalf("archived filter wrong: %+v", pl)
	}
	e.do(http.MethodGet, "/api/web/projects?status=active", token, nil, nil).expect(t, http.StatusOK).decode(t, &pl)
	if pl.Total != 3 {
		t.Fatalf("active filter expected 3, got %d", pl.Total)
	}
	e.do(http.MethodGet, "/api/web/projects?q=archive", token, nil, nil).expect(t, http.StatusOK).decode(t, &pl)
	if pl.Total != 1 || pl.Items[0].ID != p3.ID {
		t.Fatalf("q filter wrong: %+v", pl)
	}
	e.do(http.MethodGet, "/api/web/projects?q=primary", token, nil, nil).expect(t, http.StatusOK).decode(t, &pl)
	if pl.Total != 1 || pl.Items[0].ID != p1.ID {
		t.Fatalf("q filter by description wrong: %+v", pl)
	}
	e.do(http.MethodGet, "/api/web/projects?page=2&page_size=2", token, nil, nil).expect(t, http.StatusOK).decode(t, &pl)
	if pl.Total != 4 || len(pl.Items) != 2 || pl.Page != 2 || pl.PageSize != 2 {
		t.Fatalf("pagination wrong: %+v", pl)
	}
	e.do(http.MethodGet, "/api/web/projects?status=bogus", token, nil, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	// Bob only sees his own project.
	e.do(http.MethodGet, "/api/web/projects", bobToken, nil, nil).expect(t, http.StatusOK).decode(t, &pl)
	if pl.Total != 2 { // bob default + Bob Project
		t.Fatalf("bob should see 2 projects, got %d", pl.Total)
	}
}
