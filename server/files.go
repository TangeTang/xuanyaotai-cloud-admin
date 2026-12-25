package main

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxFileUpload   int64 = 200 << 20
	maxHotfixUpload int64 = 60 << 20
)

var hotfixVersionRe = regexp.MustCompile(`^[0-9A-Za-z._-]{1,40}$`)

type storedFile struct {
	ID          int64
	Slug        string
	Name        string
	DisplayName string
	Original    string
	Ext        string
	Mime       string
	SHA256     string
	Storage    string
	Size       int64
	Category   string
	Desc       string
	Downloads     int64
	Enabled       bool
	AllowDownload bool
	CreatedBy     string
	CreatedAt     int64
}

func dataRootDir() string {
	if d := strings.TrimSpace(os.Getenv("QIZHI_DATA_DIR")); d != "" {
		return d
	}
	return "/var/lib/qizhi-cards"
}

func filesStoreDir() string {
	p := filepath.Join(dataRootDir(), "files")
	_ = os.MkdirAll(p, 0o755)
	return p
}

func hotfixStoreDir() string {
	p := filepath.Join(dataRootDir(), "hotfix")
	_ = os.MkdirAll(p, 0o755)
	return p
}

func hotfixPublishDir() string {
	if d := strings.TrimSpace(os.Getenv("QIZHI_HOTFIX_DIR")); d != "" {
		return d
	}
	return "/var/www/huhu_hotupdate"
}

func hotfixKeyPath() string {
	if d := strings.TrimSpace(os.Getenv("QIZHI_HOTFIX_KEY")); d != "" {
		return d
	}
	return "/etc/qizhi-cards/hotfix-signing-key.pem"
}

func publicOrigin(r *http.Request) string {
	scheme := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))
	if scheme == "" {
		if r.TLS != nil {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "q.vbitai.com"
	}
	return scheme + "://" + host
}

func publicFileURL(r *http.Request, slug string) string {
	return publicOrigin(r) + "/open/files/" + url.PathEscape(slug) + "?download=1"
}

func isHexSHA(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func asciiFallbackName(name string) string {
	var sb strings.Builder
	for _, ch := range name {
		if ch >= 32 && ch < 127 && ch != '"' && ch != '\\' && ch != ';' && ch != '\r' && ch != '\n' {
			sb.WriteRune(ch)
		}
	}
	out := strings.TrimSpace(sb.String())
	if out == "" {
		out = "download.bin"
	}
	return out
}

func attachmentDisposition(name string) string {
	name = strings.ReplaceAll(strings.ReplaceAll(name, "\r", ""), "\n", "")
	name = strings.TrimSpace(filepath.Base(name))
	if name == "" || name == "." || name == "/" {
		name = "download.bin"
	}
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, asciiFallbackName(name), url.PathEscape(name))
}

func cleanText(s string) string {
	return strings.TrimSpace(strings.ToValidUTF8(s, ""))
}

func cleanFileCategory(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "apk", "installer":
		return "apk"
	case "doc", "docs", "document":
		return "docs"
	case "video", "videos":
		return "video"
	default:
		return "file"
	}
}

// ---------- generic file library ----------

func (s *Server) storeUploadedFile(ctx context.Context, src io.Reader, hdr *multipart.FileHeader, category, name, displayName, desc string, allowDownload bool, actor string, maxSize int64) (*storedFile, error) {
	if category == "video" || category == "docs" {
		allowDownload = false
	}
	orig := strings.ToValidUTF8(filepath.Base(strings.TrimSpace(hdr.Filename)), "_")
	orig = strings.TrimSpace(orig)
	if orig == "" || orig == "." {
		orig = "file.bin"
	}
	name = strings.ToValidUTF8(name, "")
	displayName = strings.ToValidUTF8(displayName, "")
	desc = strings.ToValidUTF8(desc, "")
	actor = strings.ToValidUTF8(actor, "")
	name = strings.TrimSpace(name)
	displayName = strings.TrimSpace(displayName)
	desc = strings.TrimSpace(desc)
	ext := strings.ToLower(filepath.Ext(orig))
	if len(ext) > 12 {
		ext = ext[:12]
	}
	for i := 0; i < 12; i++ {
		slug := randHex(6)
		var exists int
		_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM files WHERE slug=$1`, slug).Scan(&exists)
		if exists == 0 {
			storage := slug + ext
			finalPath := filepath.Join(filesStoreDir(), storage)
			tmpPath := finalPath + ".part"
			f, err := os.Create(tmpPath)
			if err != nil {
				return nil, errors.New("无法保存文件，请检查存储目录权限")
			}
			h := sha256.New()
			size, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(src, maxSize+1))
			closeErr := f.Close()
			if copyErr != nil || closeErr != nil {
				_ = os.Remove(tmpPath)
				return nil, errors.New("读取上传文件失败")
			}
			if size > maxSize {
				_ = os.Remove(tmpPath)
				return nil, fmt.Errorf("文件大小超过限制（最大 %d MB）", maxSize>>20)
			}
			if size == 0 {
				_ = os.Remove(tmpPath)
				return nil, errors.New("不能上传空文件")
			}
			if err := os.Rename(tmpPath, finalPath); err != nil {
				_ = os.Remove(tmpPath)
				return nil, errors.New("保存文件失败")
			}
			_ = os.Chmod(finalPath, 0o644)
			sha := hex.EncodeToString(h.Sum(nil))
			mimeType := strings.TrimSpace(hdr.Header.Get("Content-Type"))
			if mimeType == "" || mimeType == "application/octet-stream" || strings.HasPrefix(mimeType, "multipart/") {
				mimeType = mime.TypeByExtension(ext)
			}
			if mimeType == "" {
				mimeType = "application/octet-stream"
			}
			if strings.TrimSpace(name) == "" {
				name = orig
			}
			now := nowUnix()
			var id int64
			err = s.db.QueryRow(ctx, `INSERT INTO files(slug,name,display_name,original_name,ext,mime,size,sha256,storage_name,category,description,downloads,enabled,allow_download,created_by,created_at)
				VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,0,TRUE,$12,$13,$14) RETURNING id`,
				slug, truncate(strings.TrimSpace(name), 120), truncate(displayName, 120), truncate(orig, 200), ext, truncate(mimeType, 100), size, sha, storage,
				category, truncate(strings.TrimSpace(desc), 500), allowDownload, actor, now).Scan(&id)
			if err != nil {
				_ = os.Remove(finalPath)
				fmt.Fprintf(os.Stderr, "[files] insert failed: %v\n", err)
				return nil, errors.New("保存文件记录失败")
			}
			s.syncFileToNodeAsync(id, finalPath, storage)
			return &storedFile{ID: id, Slug: slug, Name: strings.TrimSpace(name), DisplayName: displayName, Original: orig, Ext: ext, Mime: mimeType,
				SHA256: sha, Storage: storage, Size: size, Category: category, Desc: strings.TrimSpace(desc), Enabled: true, AllowDownload: allowDownload,
				CreatedBy: actor, CreatedAt: now}, nil
		}
	}
	return nil, errors.New("生成文件标识失败，请重试")
}

func (s *Server) apiFilesList(w http.ResponseWriter, r *http.Request) {
	if actor := s.authAdmin(w, r, "read"); actor == nil {
		return
	}
	ctx := r.Context()
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	category := strings.TrimSpace(r.URL.Query().Get("category"))
	rows, err := s.db.Query(ctx, `SELECT f.id,f.slug,f.name,COALESCE(f.display_name,''),f.original_name,f.ext,f.mime,f.size,f.sha256,f.storage_name,f.category,f.description,f.downloads,f.enabled,COALESCE(f.allow_download,TRUE),f.created_by,f.created_at
		FROM files f WHERE ($1='' OR f.category=$1) AND ($2='' OR f.name ILIKE '%'||$2||'%' OR f.display_name ILIKE '%'||$2||'%' OR f.original_name ILIKE '%'||$2||'%' OR f.description ILIKE '%'||$2||'%')
		AND NOT EXISTS (SELECT 1 FROM app_releases ar WHERE ar.file_id = f.id)
		ORDER BY f.id DESC LIMIT 500`, category, q)
	if err != nil {
		fail(w, 500, "server_error", "查询文件失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var f storedFile
		if err := rows.Scan(&f.ID, &f.Slug, &f.Name, &f.DisplayName, &f.Original, &f.Ext, &f.Mime, &f.Size, &f.SHA256, &f.Storage,
			&f.Category, &f.Desc, &f.Downloads, &f.Enabled, &f.AllowDownload, &f.CreatedBy, &f.CreatedAt); err != nil {
			continue
		}
		items = append(items, map[string]any{
			"id": f.ID, "slug": f.Slug, "name": f.Name, "display_name": f.DisplayName, "original_name": f.Original, "ext": f.Ext, "mime": f.Mime,
			"size": f.Size, "sha256": f.SHA256, "category": f.Category, "description": f.Desc, "downloads": f.Downloads,
			"enabled": f.Enabled, "allow_download": f.AllowDownload, "created_by": f.CreatedBy, "created_at": f.CreatedAt, "url": publicFileURL(r, f.Slug), "editable": isEditableTextFile(f.Ext, f.Mime),
		})
	}
	// 应用更新安装包独立成组，供客户下载空间单独勾选
	relRows, rerr := s.db.Query(ctx, `SELECT DISTINCT ON (f.id) f.id,f.slug,f.name,COALESCE(f.display_name,''),f.original_name,f.ext,f.mime,f.size,f.sha256,f.storage_name,f.category,f.description,f.downloads,f.enabled,COALESCE(f.allow_download,TRUE),f.created_by,f.created_at,
		r.id,r.app_id,COALESCE(a.name,''),r.version_name,r.version_code,r.package_name,r.published
		FROM app_releases r JOIN files f ON f.id=r.file_id LEFT JOIN apps a ON a.app_id=r.app_id
		WHERE f.enabled=TRUE
		ORDER BY f.id, r.version_code DESC, r.id DESC`)
	releaseFiles := []map[string]any{}
	if rerr == nil {
		defer relRows.Close()
		for relRows.Next() {
			var f storedFile
			var releaseID int64
			var appID, appName, verName, pkg string
			var verCode int
			var published bool
			if err := relRows.Scan(&f.ID, &f.Slug, &f.Name, &f.DisplayName, &f.Original, &f.Ext, &f.Mime, &f.Size, &f.SHA256, &f.Storage,
				&f.Category, &f.Desc, &f.Downloads, &f.Enabled, &f.AllowDownload, &f.CreatedBy, &f.CreatedAt,
				&releaseID, &appID, &appName, &verName, &verCode, &pkg, &published); err != nil {
				continue
			}
			releaseFiles = append(releaseFiles, map[string]any{
				"id": f.ID, "slug": f.Slug, "name": f.Name, "display_name": f.DisplayName, "original_name": f.Original, "ext": f.Ext, "mime": f.Mime,
				"size": f.Size, "sha256": f.SHA256, "category": f.Category, "description": f.Desc, "downloads": f.Downloads,
				"enabled": f.Enabled, "allow_download": f.AllowDownload, "created_by": f.CreatedBy, "created_at": f.CreatedAt, "url": publicFileURL(r, f.Slug),
				"release_id": releaseID, "app_id": appID, "app_name": appName, "version_name": verName, "version_code": verCode, "package_name": pkg, "published": published,
			})
		}
	}
	ok(w, map[string]any{"items": items, "release_files": releaseFiles})
}

func (s *Server) apiFileUpload(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	if err := r.ParseMultipartForm(maxFileUpload + (8 << 20)); err != nil {
		fail(w, 400, "bad_request", "上传失败，请确认文件大小不超过 200MB")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		fail(w, 400, "bad_request", "请选择要上传的文件")
		return
	}
	defer file.Close()
	category := cleanFileCategory(r.FormValue("category"))
	allowDownload := r.FormValue("allow_download") != "0"
	stored, err := s.storeUploadedFile(ctx, file, hdr, category, r.FormValue("name"), r.FormValue("display_name"), r.FormValue("description"), allowDownload, actor.Name, maxFileUpload)
	if err != nil {
		fail(w, 400, "upload_failed", err.Error())
		return
	}
	s.addLog(ctx, "default", "file_upload", "", "", clientIP(r), "上传文件 "+stored.Name, actor.Name)
	ok(w, map[string]any{"message": "文件已上传", "item": map[string]any{
		"id": stored.ID, "slug": stored.Slug, "name": stored.Name, "display_name": stored.DisplayName, "original_name": stored.Original, "ext": stored.Ext,
		"mime": stored.Mime, "size": stored.Size, "sha256": stored.SHA256, "category": stored.Category,
		"description": stored.Desc, "downloads": 0, "enabled": true, "allow_download": stored.AllowDownload, "created_by": stored.CreatedBy,
		"created_at": stored.CreatedAt, "url": publicFileURL(r, stored.Slug),
	}})
}

func (s *Server) apiFileUpdate(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	id := m.Int("id")
	if id <= 0 {
		fail(w, 400, "bad_request", "缺少文件 ID")
		return
	}
	name := strings.TrimSpace(m.Str("name"))
	if name == "" {
		fail(w, 400, "bad_name", "文件名称不能为空")
		return
	}
	category := cleanFileCategory(m.Str("category"))
	desc := strings.TrimSpace(m.Str("description"))
	displayName := strings.TrimSpace(cleanText(m.Str("display_name")))
	enabled := m.Bool("enabled")
	allowDownload := true
	if v, exists := m["allow_download"]; exists && v != nil {
		allowDownload = m.Bool("allow_download")
	}
	if category == "video" || category == "docs" {
		allowDownload = false
	}
	tag, err := s.db.Exec(ctx, `UPDATE files SET name=$1,category=$2,description=$3,display_name=$4,enabled=$5,allow_download=$6 WHERE id=$7`,
		truncate(name, 120), category, truncate(desc, 500), truncate(displayName, 120), enabled, allowDownload, id)
	if err != nil || tag.RowsAffected() == 0 {
		fail(w, 404, "not_found", "文件不存在")
		return
	}
	s.addLog(ctx, "default", "file_update", "", "", clientIP(r), "更新文件 "+name, actor.Name)
	ok(w, map[string]any{"message": "文件信息已更新"})
}

func (s *Server) apiFileDelete(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, _ := readMap(r)
	id := m.Int("id")
	if id <= 0 {
		id = queryInt(r, "id", 0)
	}
	var name, storage string
	if err := s.db.QueryRow(ctx, `SELECT name,storage_name FROM files WHERE id=$1`, id).Scan(&name, &storage); err != nil {
		fail(w, 404, "not_found", "文件不存在")
		return
	}
	var refs int
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM app_releases WHERE file_id=$1`, id).Scan(&refs)
	if refs > 0 {
		fail(w, 409, "in_use", "该文件正被应用更新版本引用，请先删除对应版本")
		return
	}
	_, _ = s.db.Exec(ctx, `DELETE FROM download_space_files WHERE file_id=$1`, id)
	_, _ = s.db.Exec(ctx, `DELETE FROM files WHERE id=$1`, id)
	if storage != "" {
		_ = os.Remove(filepath.Join(filesStoreDir(), filepath.Base(storage)))
		_ = fileNodeDelete(storage)
	}
	s.addLog(ctx, "default", "file_delete", "", "", clientIP(r), "删除文件 "+name, actor.Name)
	ok(w, map[string]any{"message": "文件已删除"})
}

func (s *Server) httpPublicFile(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	if slug == "" {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	var id int64
	var name, mimeType, storage string
	var size int64
	var allowDownload, nodeReady bool
	err := s.db.QueryRow(ctx, `SELECT id,name,mime,size,storage_name,COALESCE(allow_download,TRUE),COALESCE(node_ready,FALSE) FROM files WHERE slug=$1 AND enabled=TRUE`, slug).
		Scan(&id, &name, &mimeType, &size, &storage, &allowDownload, &nodeReady)
	if err != nil {
		fail(w, 404, "not_found", "文件不存在或已停用")
		return
	}
	if !allowDownload {
		fail(w, 403, "view_only", "该文件仅支持在线浏览，不提供下载")
		return
	}
	p := filepath.Join(filesStoreDir(), filepath.Base(storage))
	f, err := os.Open(p)
	if err != nil {
		fail(w, 404, "not_found", "文件不存在")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		fail(w, 500, "server_error", "读取文件失败")
		return
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Disposition", attachmentDisposition(name))
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Query().Get("inline") != "1" {
		w.Header().Set("X-Content-Type-Options", "nosniff")
	}
	_, _ = s.db.Exec(ctx, `UPDATE files SET downloads=downloads+1 WHERE id=$1`, id)
	_, _ = s.db.Exec(ctx, `UPDATE app_releases SET downloads=downloads+1 WHERE file_id=$1`, id)
	if fileNodeEnabled() && nodeReady {
		http.Redirect(w, r, fileNodeSignedURL(storage, name, r.URL.Query().Get("inline") == "1"), http.StatusFound)
		return
	}
	http.ServeContent(w, r, name, st.ModTime(), f)
}

// ---------- online text editing ----------

const maxEditableTextBytes = 512 * 1024

var editableTextExts = map[string]bool{
	".txt": true, ".md": true, ".markdown": true, ".json": true, ".csv": true, ".tsv": true, ".log": true,
	".ini": true, ".conf": true, ".cfg": true, ".properties": true, ".toml": true, ".yml": true, ".yaml": true,
	".xml": true, ".sql": true, ".srt": true, ".lrc": true, ".html": true, ".htm": true, ".css": true,
	".js": true, ".ts": true, ".py": true, ".sh": true, ".bat": true, ".env": true,
}

func isEditableTextFile(ext, mimeType string) bool {
	ext = strings.ToLower(strings.TrimSpace(ext))
	if editableTextExts[ext] {
		return true
	}
	m := strings.ToLower(strings.TrimSpace(mimeType))
	for _, pre := range []string{"text/plain", "text/markdown", "text/csv", "text/xml", "application/json", "application/xml", "application/x-yaml"} {
		if strings.HasPrefix(m, pre) {
			return true
		}
	}
	return false
}

func (s *Server) apiFileContentGet(w http.ResponseWriter, r *http.Request) {
	if actor := s.authAdmin(w, r, "read"); actor == nil {
		return
	}
	ctx := r.Context()
	id := queryInt(r, "id", 0)
	if id <= 0 {
		fail(w, 400, "bad_request", "缺少文件 ID")
		return
	}
	var name, displayName, ext, mimeType, sha, storage, category string
	var size int64
	err := s.db.QueryRow(ctx, `SELECT name,COALESCE(display_name,''),COALESCE(ext,''),COALESCE(mime,''),size,COALESCE(sha256,''),storage_name,COALESCE(category,'') FROM files WHERE id=$1`, id).
		Scan(&name, &displayName, &ext, &mimeType, &size, &sha, &storage, &category)
	if err != nil {
		fail(w, 404, "not_found", "文件不存在")
		return
	}
	if !isEditableTextFile(ext, mimeType) {
		fail(w, 400, "not_text", "该文件不是可在线编辑的文本类型")
		return
	}
	if size > maxEditableTextBytes {
		fail(w, 400, "too_large", "文本超过在线编辑大小限制（512 KB）")
		return
	}
	p := filepath.Join(filesStoreDir(), filepath.Base(storage))
	b, err := os.ReadFile(p)
	if err != nil {
		fail(w, 404, "not_found", "读取文件失败，原文件可能不存在")
		return
	}
	if !utf8.Valid(b) {
		fail(w, 400, "bad_encoding", "仅支持 UTF-8 编码的文本文件")
		return
	}
	content := strings.TrimPrefix(string(b), "\ufeff")
	ok(w, map[string]any{
		"id": id, "name": name, "display_name": displayName, "ext": ext, "mime": mimeType, "category": category,
		"size": int64(len(b)), "sha256": sha, "content": content, "max_bytes": maxEditableTextBytes, "editable": true,
	})
}

func (s *Server) apiFileContentSave(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	id := m.Int("id")
	if id <= 0 {
		fail(w, 400, "bad_request", "缺少文件 ID")
		return
	}
	if _, has := m["content"]; !has {
		fail(w, 400, "bad_request", "缺少文本内容")
		return
	}
	content := m.Str("content")
	var name, ext, mimeType, storage string
	var oldSize int64
	err = s.db.QueryRow(ctx, `SELECT name,COALESCE(ext,''),COALESCE(mime,''),size,storage_name FROM files WHERE id=$1`, id).
		Scan(&name, &ext, &mimeType, &oldSize, &storage)
	if err != nil {
		fail(w, 404, "not_found", "文件不存在")
		return
	}
	if !isEditableTextFile(ext, mimeType) {
		fail(w, 400, "not_text", "该文件不是可在线编辑的文本类型")
		return
	}
	b := []byte(content)
	if len(b) > maxEditableTextBytes {
		fail(w, 400, "too_large", "文本内容超过在线编辑大小限制（512 KB）")
		return
	}
	if !utf8.Valid(b) {
		fail(w, 400, "bad_encoding", "文本必须是有效的 UTF-8 编码")
		return
	}
	p := filepath.Join(filesStoreDir(), filepath.Base(storage))
	tmp := p + ".edit.tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		fail(w, 500, "server_error", "保存文件失败，请检查存储目录权限")
		return
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		fail(w, 500, "server_error", "保存文件失败")
		return
	}
	_ = os.Chmod(p, 0o644)
	sum := sha256.Sum256(b)
	newSHA := hex.EncodeToString(sum[:])
	if _, err := s.db.Exec(ctx, `UPDATE files SET size=$1, sha256=$2 WHERE id=$3`, int64(len(b)), newSHA, id); err != nil {
		fail(w, 500, "server_error", "文件已写入，但更新文件记录失败")
		return
	}
	if fileNodeEnabled() {
		if err := fileNodePut(p, storage); err != nil {
			fmt.Fprintf(os.Stderr, "[filenode] sync edited file %s failed: %v\n", storage, err)
			_, _ = s.db.Exec(ctx, `UPDATE files SET node_ready=FALSE WHERE id=$1`, id)
		} else {
			_, _ = s.db.Exec(ctx, `UPDATE files SET node_ready=TRUE WHERE id=$1`, id)
		}
	}
	detail := fmt.Sprintf("在线编辑文本 %s（%d 字节 → %d 字节）", name, oldSize, len(b))
	s.addLog(ctx, "default", "file_content_edit", "", "", clientIP(r), detail, actor.Name)
	ok(w, map[string]any{
		"id": id, "name": name, "size": int64(len(b)), "sha256": newSHA,
		"message": "文本已保存，在线阅读与下载链接已即时更新",
	})
}

// ---------- app releases / OTA ----------

func (s *Server) syncAppLatest(ctx context.Context, appID, origin string) {
	var ver, slug string
	err := s.db.QueryRow(ctx, `SELECT r.version_name, COALESCE(f.slug,'') FROM app_releases r LEFT JOIN files f ON f.id=r.file_id
		WHERE r.app_id=$1 AND r.published=TRUE ORDER BY r.version_code DESC, r.id DESC LIMIT 1`, appID).Scan(&ver, &slug)
	if err != nil || slug == "" {
		_, _ = s.db.Exec(ctx, `UPDATE apps SET version='', download_url='', notice='', updated_at=$1 WHERE app_id=$2`, nowUnix(), appID)
		return
	}
	dl := origin + "/open/files/" + url.PathEscape(slug) + "?download=1"
	_, _ = s.db.Exec(ctx, `UPDATE apps SET version=$1, download_url=$2, notice=(SELECT changelog FROM app_releases WHERE app_id=$3 AND published=TRUE ORDER BY version_code DESC, id DESC LIMIT 1), updated_at=$4 WHERE app_id=$3`,
		ver, dl, appID, nowUnix())
}

func (s *Server) apiReleasesList(w http.ResponseWriter, r *http.Request) {
	if actor := s.authAdmin(w, r, "read"); actor == nil {
		return
	}
	ctx := r.Context()
	appID := strings.TrimSpace(r.URL.Query().Get("app_id"))
	rows, err := s.db.Query(ctx, `SELECT r.id,r.app_id,r.package_name,r.version_name,r.version_code,r.file_id,r.changelog,r.force_update,
		r.min_supported_code,r.channel,r.published,r.downloads,r.created_by,r.created_at,r.updated_at,
		COALESCE(f.slug,''),COALESCE(f.name,''),COALESCE(f.size,0),COALESCE(f.sha256,''),COALESCE(f.enabled,FALSE),COALESCE(f.downloads,0),
		r.gray_percent,r.gray_devices
		FROM app_releases r LEFT JOIN files f ON f.id=r.file_id
		WHERE ($1='' OR r.app_id=$1) ORDER BY r.app_id ASC, r.version_code DESC, r.id DESC LIMIT 300`, appID)
	if err != nil {
		fail(w, 500, "server_error", "查询应用版本失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, fileID, versionCode, minCode, downloads, createdAt, updatedAt, fileSize, fileDownloads int64
		var app, pkg, verName, changelog, channel, createdBy, slug, fileName, fileSHA, grayDevices string
		var force, published, fileEnabled bool
		var grayPercent int
		if err := rows.Scan(&id, &app, &pkg, &verName, &versionCode, &fileID, &changelog, &force, &minCode, &channel,
			&published, &downloads, &createdBy, &createdAt, &updatedAt, &slug, &fileName, &fileSize, &fileSHA, &fileEnabled, &fileDownloads,
			&grayPercent, &grayDevices); err != nil {
			continue
		}
		dl := ""
		if slug != "" {
			dl = publicFileURL(r, slug)
		}
		items = append(items, map[string]any{
			"id": id, "app_id": app, "package_name": pkg, "version_name": verName, "version_code": versionCode,
			"file_id": fileID, "changelog": changelog, "force_update": force, "min_supported_code": minCode,
			"channel": channel, "published": published, "downloads": downloads, "created_by": createdBy,
			"created_at": createdAt, "updated_at": updatedAt, "file_slug": slug, "file_name": fileName,
			"file_size": fileSize, "file_sha256": fileSHA, "file_enabled": fileEnabled, "file_downloads": fileDownloads,
			"download_url": dl, "gray_percent": grayPercent, "gray_devices": grayDevices,
		})
	}
	ok(w, map[string]any{"items": items, "update_api": publicOrigin(r) + "/open/app/update"})
}

func (s *Server) apiReleaseUpload(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	if err := r.ParseMultipartForm(maxFileUpload + (8 << 20)); err != nil {
		fail(w, 400, "bad_request", "上传失败，请确认安装包不超过 200MB")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	appID := strings.ToLower(strings.TrimSpace(r.FormValue("app_id")))
	if appID == "" {
		appID = "default"
	}
	var appPkg, appName string
	if err := s.db.QueryRow(ctx, `SELECT COALESCE(package_name,''), COALESCE(name,'') FROM apps WHERE app_id=$1`, appID).Scan(&appPkg, &appName); err != nil {
		fail(w, 400, "bad_app", "应用不存在，请先在应用管理中创建")
		return
	}
	verName := cleanText(r.FormValue("version_name"))
	if verName == "" || len(verName) > 30 {
		fail(w, 400, "bad_version", "请填写版本名称（1-30 个字符）")
		return
	}
	verCode, err := strconv.ParseInt(strings.TrimSpace(r.FormValue("version_code")), 10, 64)
	if err != nil || verCode <= 0 {
		fail(w, 400, "bad_version_code", "版本代号需为正整数")
		return
	}
	var dup int
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM app_releases WHERE app_id=$1 AND version_code=$2`, appID, verCode).Scan(&dup)
	if dup > 0 {
		fail(w, 409, "duplicate_version", "该应用已存在相同的版本代号")
		return
	}
	pkg := cleanText(r.FormValue("package_name"))
	if pkg == "" {
		pkg = appPkg
	}
	if pkg == "" && appID == "default" {
		pkg = "com.hhsw.boot"
	}
	if pkg == "" {
		fail(w, 400, "bad_package", "请填写应用包名（可在应用管理中配置或在本次上传中填写）")
		return
	}
	if !pkgNameRe.MatchString(pkg) {
		fail(w, 400, "bad_package", "应用包名格式不正确，例如 com.example.app")
		return
	}
	if appPkg != "" && !strings.EqualFold(pkg, appPkg) {
		fail(w, 400, "bad_package", "安装包名与应用管理中配置的包名不一致（当前配置："+appPkg+"）")
		return
	}
	changelog := cleanText(r.FormValue("changelog"))
	force := parseBoolField(r.FormValue("force_update"))
	published := parseBoolField(r.FormValue("published"))
	minCode, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("min_supported_code")), 10, 64)
	if minCode < 0 {
		minCode = 0
	}
	channel := cleanText(r.FormValue("channel"))
	if channel == "" {
		channel = "stable"
	}
	grayPercent := 100
	if gv, gerr := strconv.Atoi(strings.TrimSpace(r.FormValue("gray_percent"))); gerr == nil && strings.TrimSpace(r.FormValue("gray_percent")) != "" {
		grayPercent = int(clamp(int64(gv), 0, 100))
	}
	grayDevices := truncate(cleanText(r.FormValue("gray_devices")), 2000)
	file, hdr, err := r.FormFile("file")
	if err != nil {
		fail(w, 400, "bad_request", "请选择 APK 安装包")
		return
	}
	defer file.Close()
	if !strings.EqualFold(filepath.Ext(hdr.Filename), ".apk") {
		fail(w, 400, "bad_file", "应用更新仅支持上传 .apk 文件")
		return
	}
	releaseDisplayName := ""
	if strings.TrimSpace(appName) != "" {
		releaseDisplayName = truncate(strings.TrimSpace(appName)+" v"+verName+" 安装包", 120)
	}
	stored, err := s.storeUploadedFile(ctx, file, hdr, "apk", strings.TrimSpace(r.FormValue("name")), releaseDisplayName, changelog, true, actor.Name, maxFileUpload)
	if err != nil {
		fail(w, 400, "upload_failed", err.Error())
		return
	}
	now := nowUnix()
	var rid int64
	err = s.db.QueryRow(ctx, `INSERT INTO app_releases(app_id,package_name,version_name,version_code,file_id,changelog,force_update,min_supported_code,channel,published,downloads,created_by,created_at,updated_at,gray_percent,gray_devices)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,0,$11,$12,$12,$13,$14) RETURNING id`,
		appID, truncate(pkg, 100), truncate(verName, 30), verCode, stored.ID, truncate(changelog, 2000), force, minCode,
		truncate(channel, 20), published, actor.Name, now, grayPercent, grayDevices).Scan(&rid)
	if err != nil {
		_ = os.Remove(filepath.Join(filesStoreDir(), stored.Storage))
		_, _ = s.db.Exec(ctx, `DELETE FROM files WHERE id=$1`, stored.ID)
		fmt.Fprintf(os.Stderr, "[releases] insert failed: %v\n", err)
		fail(w, 500, "server_error", "保存版本记录失败")
		return
	}
	if appPkg == "" {
		_, _ = s.db.Exec(ctx, `UPDATE apps SET package_name=$1, updated_at=$2 WHERE app_id=$3`, truncate(pkg, 120), now, appID)
	}
	if published {
		s.syncAppLatest(ctx, appID, publicOrigin(r))
	}
	s.addLog(ctx, appID, "release_upload", "", "", clientIP(r), "上传应用版本 "+verName+" ("+strconv.FormatInt(verCode, 10)+")", actor.Name)
	ok(w, map[string]any{"message": "应用版本已上传", "id": rid, "file_id": stored.ID, "slug": stored.Slug, "download_url": publicFileURL(r, stored.Slug)})
}

func (s *Server) apiReleaseSave(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	id := m.Int("id")
	if id <= 0 {
		fail(w, 400, "bad_request", "缺少版本 ID")
		return
	}
	var appID, oldVerName, oldPkg, oldChangelog, oldChannel, oldGrayDevices string
	var oldVerCode, oldMinCode, oldFileID int64
	var oldForce, oldPublished bool
	var oldGrayPercent int
	if err := s.db.QueryRow(ctx, `SELECT app_id,package_name,version_name,version_code,file_id,changelog,force_update,min_supported_code,channel,published,gray_percent,gray_devices FROM app_releases WHERE id=$1`, id).
		Scan(&appID, &oldPkg, &oldVerName, &oldVerCode, &oldFileID, &oldChangelog, &oldForce, &oldMinCode, &oldChannel, &oldPublished, &oldGrayPercent, &oldGrayDevices); err != nil {
		fail(w, 404, "not_found", "版本记录不存在")
		return
	}
	verName := strings.TrimSpace(m.Str("version_name"))
	if verName == "" {
		verName = oldVerName
	}
	verCode := m.Int("version_code")
	if verCode <= 0 {
		verCode = oldVerCode
	}
	var dup int
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM app_releases WHERE app_id=$1 AND version_code=$2 AND id<>$3`, appID, verCode, id).Scan(&dup)
	if dup > 0 {
		fail(w, 409, "duplicate_version", "该版本代号已存在")
		return
	}
	changelog := strings.TrimSpace(m.Str("changelog"))
	force := m.Bool("force_update")
	minCode := m.Int("min_supported_code")
	if minCode < 0 {
		minCode = 0
	}
	published := m.Bool("published")
	channel := strings.TrimSpace(m.Str("channel"))
	if channel == "" {
		channel = "stable"
	}
	grayPercent := oldGrayPercent
	if _, has := m["gray_percent"]; has {
		grayPercent = int(clamp(m.Int("gray_percent"), 0, 100))
	}
	grayDevices := oldGrayDevices
	if _, has := m["gray_devices"]; has {
		grayDevices = truncate(cleanText(m.Str("gray_devices")), 2000)
	}
	_, err = s.db.Exec(ctx, `UPDATE app_releases SET version_name=$1,version_code=$2,changelog=$3,force_update=$4,min_supported_code=$5,channel=$6,published=$7,updated_at=$8,gray_percent=$9,gray_devices=$10 WHERE id=$11`,
		truncate(verName, 30), verCode, truncate(changelog, 2000), force, minCode, truncate(channel, 20), published, nowUnix(), grayPercent, grayDevices, id)
	if err != nil {
		fail(w, 500, "server_error", "保存失败")
		return
	}
	if published || oldPublished {
		s.syncAppLatest(ctx, appID, publicOrigin(r))
	}
	s.addLog(ctx, appID, "release_save", "", "", clientIP(r), "更新应用版本 "+verName, actor.Name)
	ok(w, map[string]any{"message": "版本信息已更新"})
}

func (s *Server) apiReleaseDelete(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, _ := readMap(r)
	id := m.Int("id")
	if id <= 0 {
		id = queryInt(r, "id", 0)
	}
	var appID, verName string
	if err := s.db.QueryRow(ctx, `SELECT app_id,version_name FROM app_releases WHERE id=$1`, id).Scan(&appID, &verName); err != nil {
		fail(w, 404, "not_found", "版本记录不存在")
		return
	}
	_, _ = s.db.Exec(ctx, `DELETE FROM app_releases WHERE id=$1`, id)
	s.syncAppLatest(ctx, appID, publicOrigin(r))
	s.addLog(ctx, appID, "release_delete", "", "", clientIP(r), "删除应用版本 "+verName, actor.Name)
	ok(w, map[string]any{"message": "版本记录已删除"})
}

func releaseEligible(percent int, grayDevices, device string, releaseID int64) bool {
	wl := parseDeviceList(grayDevices)
	if device != "" && wl[device] {
		return true
	}
	if percent >= 100 {
		return true
	}
	if percent <= 0 || device == "" {
		return false
	}
	h := fnv.New32a()
	fmt.Fprintf(h, "%s:%d", device, releaseID)
	return int(h.Sum32()%100) < percent
}

func (s *Server) apiReleaseRollback(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, _ := readMap(r)
	id := m.Int("id")
	if id <= 0 {
		id = queryInt(r, "id", 0)
	}
	var appID, verName string
	if err := s.db.QueryRow(ctx, `SELECT app_id,version_name FROM app_releases WHERE id=$1`, id).Scan(&appID, &verName); err != nil {
		fail(w, 404, "not_found", "版本记录不存在")
		return
	}
	if _, err := s.db.Exec(ctx, `UPDATE app_releases SET published=FALSE, updated_at=$1 WHERE id=$2`, nowUnix(), id); err != nil {
		fail(w, 500, "server_error", "回滚失败")
		return
	}
	s.syncAppLatest(ctx, appID, publicOrigin(r))
	s.addLog(ctx, appID, "release_rollback", "", "", clientIP(r), "回滚下架版本 "+verName+" (id="+strconv.FormatInt(id, 10)+")", actor.Name)
	ok(w, map[string]any{"message": "已回滚：版本 " + verName + " 已下架，客户端不再收到此版本推送"})
}

func (s *Server) apiClientAppUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	appID := strings.TrimSpace(r.URL.Query().Get("app_id"))
	if appID == "" {
		appID = "default"
	}
	pkg := strings.TrimSpace(r.URL.Query().Get("package"))
	device := strings.TrimSpace(r.URL.Query().Get("device"))
	var appStatus int
	var appPkg string
	if err := s.db.QueryRow(ctx, `SELECT status, COALESCE(package_name,'') FROM apps WHERE app_id=$1`, appID).Scan(&appStatus, &appPkg); err != nil || appStatus == 0 {
		ok(w, map[string]any{"ok": true, "app_id": appID, "has_update": false, "latest": nil})
		return
	}
	if pkg != "" && appPkg != "" && !strings.EqualFold(pkg, appPkg) {
		ok(w, map[string]any{"ok": true, "app_id": appID, "has_update": false, "latest": nil})
		return
	}
	clientCode := queryInt(r, "version_code", 0)
	rows, err := s.db.Query(ctx, `SELECT r.id,r.app_id,r.package_name,r.version_name,r.version_code,r.file_id,r.changelog,r.force_update,
		r.min_supported_code,r.published,COALESCE(f.slug,''),COALESCE(f.name,''),COALESCE(f.size,0),COALESCE(f.sha256,''),r.gray_percent,r.gray_devices
		FROM app_releases r JOIN files f ON f.id=r.file_id
		WHERE r.app_id=$1 AND r.published=TRUE AND f.enabled=TRUE
		  AND ($2='' OR r.package_name='' OR r.package_name=$2)
		ORDER BY r.version_code DESC, r.id DESC LIMIT 50`, appID, pkg)
	if err != nil {
		ok(w, map[string]any{"ok": true, "app_id": appID, "has_update": false, "latest": nil})
		return
	}
	defer rows.Close()
	found := false
	var id, versionCode, minCode, fileSize int64
	var pkgName, verName, changelog, slug, fileName, fileSHA string
	var force, published bool
	var grayPercent int
	var grayDevices string
	for rows.Next() {
		var rid, rfileID, rversionCode, rminCode, rfileSize int64
		var rpkg, rverName, rchangelog, rslug, rfileName, rfileSHA, rgrayDevices string
		var rforce, rpublished bool
		var rgrayPercent int
		if err := rows.Scan(&rid, &appID, &rpkg, &rverName, &rversionCode, &rfileID, &rchangelog, &rforce, &rminCode, &rpublished,
			&rslug, &rfileName, &rfileSize, &rfileSHA, &rgrayPercent, &rgrayDevices); err != nil {
			continue
		}
		if rslug == "" {
			continue
		}
		if !releaseEligible(rgrayPercent, rgrayDevices, device, rid) {
			continue
		}
		id, versionCode, minCode, fileSize = rid, rversionCode, rminCode, rfileSize
		pkgName, verName, changelog, slug, fileName, fileSHA = rpkg, rverName, rchangelog, rslug, rfileName, rfileSHA
		force, published, grayPercent, grayDevices = rforce, rpublished, rgrayPercent, rgrayDevices
		found = true
		break
	}
	if !found {
		ok(w, map[string]any{"ok": true, "app_id": appID, "has_update": false, "latest": nil})
		return
	}
	_ = published
	hasUpdate := versionCode > clientCode
	forced := force || (clientCode > 0 && clientCode < minCode)
	ok(w, map[string]any{
		"ok": true, "app_id": appID, "has_update": hasUpdate, "force_update": forced,
		"latest": map[string]any{
			"id": id, "app_id": appID, "package_name": pkgName, "version_name": verName, "version_code": versionCode,
			"changelog": changelog, "force_update": forced, "min_supported_code": minCode,
			"download_url": publicFileURL(r, slug), "size": fileSize, "sha256": fileSHA, "file_name": fileName,
			"gray_percent": grayPercent, "gray_devices": grayDevices,
		},
	})
}

// ---------- hotfix releases ----------

func parseBoolField(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return s == "1" || s == "true" || s == "on" || s == "yes"
}

func parseManifestFields(text string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if i := strings.Index(line, "="); i > 0 {
			out[strings.TrimSpace(line[:i])] = strings.TrimSpace(line[i+1:])
		}
	}
	return out
}

func loadHotfixPrivateKey() (*rsa.PrivateKey, error) {
	raw, err := os.ReadFile(hotfixKeyPath())
	if err != nil {
		return nil, errors.New("未配置热更签名密钥，请在服务器部署签名私钥")
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, errors.New("热更签名密钥格式错误")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		if k1, e2 := x509.ParsePKCS1PrivateKey(block.Bytes); e2 == nil {
			return k1, nil
		}
		return nil, errors.New("解析热更签名密钥失败")
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("热更签名密钥类型错误")
	}
	return rk, nil
}

var hotfixAppIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

func normalizeHotfixAppID(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return "default"
	}
	return v
}

func hotfixPublishDirFor(appID string) string {
	if appID == "" || appID == "default" {
		return hotfixPublishDir()
	}
	return filepath.Join(hotfixPublishDir(), appID)
}

func hotfixPublicURLFor(r *http.Request, appID string) string {
	u := publicOrigin(r) + "/huhu_hotupdate"
	if appID == "" || appID == "default" {
		return u
	}
	return u + "/" + appID
}

func signHotfixManifest(key *rsa.PrivateKey, appID, version, targetSHA, patchSHA string) (string, string, error) {
	manifest := fmt.Sprintf("format=1\napp_id=%s\nversion=%s\ntarget_sha256=%s\npatch_sha256=%s\ncreated=%s\n",
		appID, version, targetSHA, patchSHA, time.Now().In(cst).Format("2006-01-02T15:04:05"))
	sum := sha256.Sum256([]byte(manifest))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", "", err
	}
	return manifest, hex.EncodeToString(sig) + "\n", nil
}

func currentHotfixTarget(ctx context.Context, s *Server, appID string) string {
	appID = normalizeHotfixAppID(appID)
	var target string
	if err := s.db.QueryRow(ctx, `SELECT target_sha256 FROM hotfix_releases WHERE app_id=$1 AND active=TRUE ORDER BY id DESC LIMIT 1`, appID).Scan(&target); err == nil && isHexSHA(target) {
		return target
	}
	if b, err := os.ReadFile(filepath.Join(hotfixPublishDirFor(appID), "manifest.txt")); err == nil {
		f := parseManifestFields(string(b))
		if isHexSHA(f["target_sha256"]) {
			return f["target_sha256"]
		}
	}
	return ""
}

func writeHotfixToPublishDir(appID string, script []byte, manifest, sig string) error {
	dir := hotfixPublishDirFor(appID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	items := []struct {
		name string
		data []byte
	}{{"script.lc", script}, {"manifest.sig", []byte(sig)}, {"manifest.txt", []byte(manifest)}}
	for _, it := range items {
		tmp := filepath.Join(dir, it.name+".uploading")
		if err := os.WriteFile(tmp, it.data, 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, filepath.Join(dir, it.name)); err != nil {
			return err
		}
	}
	if fileNodeEnabled() {
		for _, it := range items {
			if err := fileNodeHotfixPut(appID, it.name, it.data); err != nil {
				return fmt.Errorf("同步热更到文件节点失败: %w", err)
			}
		}
	}
	return nil
}

func (s *Server) seedHotfixFromDisk(ctx context.Context) {
	var count int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM hotfix_releases WHERE app_id='default'`).Scan(&count); err != nil || count > 0 {
		return
	}
	_, _ = s.importCurrentHotfix(ctx, "system", "default")
}

func (s *Server) importCurrentHotfix(ctx context.Context, actor, appID string) (int64, error) {
	appID = normalizeHotfixAppID(appID)
	if !hotfixAppIDRe.MatchString(appID) {
		return 0, errors.New("应用标识格式异常")
	}
	dir := hotfixPublishDirFor(appID)
	manifestB, err := os.ReadFile(filepath.Join(dir, "manifest.txt"))
	if err != nil {
		return 0, errors.New("未找到当前应用线上热更清单")
	}
	sigB, err := os.ReadFile(filepath.Join(dir, "manifest.sig"))
	if err != nil {
		return 0, errors.New("未找到当前应用线上热更签名")
	}
	script, err := os.ReadFile(filepath.Join(dir, "script.lc"))
	if err != nil {
		return 0, errors.New("未找到当前应用线上热更文件")
	}
	f := parseManifestFields(string(manifestB))
	version := f["version"]
	if !hotfixVersionRe.MatchString(version) {
		return 0, errors.New("线上热更版本号异常")
	}
	if mApp := normalizeHotfixAppID(f["app_id"]); f["app_id"] != "" && mApp != appID {
		return 0, errors.New("线上热更清单所属应用与同步目标不一致")
	}
	if h := sha256.Sum256(script); hex.EncodeToString(h[:]) != f["patch_sha256"] {
		return 0, errors.New("线上热更文件哈希与清单不一致")
	}
	storage := "import_" + appID + "_" + version + "_" + randHex(3) + ".lc"
	archivePath := filepath.Join(hotfixStoreDir(), storage)
	if err := os.WriteFile(archivePath, script, 0o644); err != nil {
		return 0, errors.New("保存热更归档失败")
	}
	if err := fileNodeHotfixArchivePut(storage, archivePath); err != nil {
		_ = os.Remove(archivePath)
		return 0, fmt.Errorf("同步热更归档到文件节点失败: %w", err)
	}
	now := nowUnix()
	var id int64
	err = s.db.QueryRow(ctx, `INSERT INTO hotfix_releases(app_id,version,target_sha256,patch_sha256,manifest_text,signature,storage_name,size,notes,active,created_by,created_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,'',$9,$10,$11)
		ON CONFLICT (app_id,version) DO UPDATE SET target_sha256=EXCLUDED.target_sha256,patch_sha256=EXCLUDED.patch_sha256,manifest_text=EXCLUDED.manifest_text,
			signature=EXCLUDED.signature,storage_name=EXCLUDED.storage_name,size=EXCLUDED.size,active=TRUE,created_at=EXCLUDED.created_at
		RETURNING id`,
		appID, version, f["target_sha256"], f["patch_sha256"], string(manifestB), string(sigB), storage, len(script), true, actor, now).Scan(&id)
	if err != nil {
		return 0, errors.New("导入热更记录失败")
	}
	_, _ = s.db.Exec(ctx, `UPDATE hotfix_releases SET active=(id=$1) WHERE app_id=$2`, id, appID)
	return id, nil
}

func (s *Server) apiHotfixList(w http.ResponseWriter, r *http.Request) {
	if actor := s.authAdmin(w, r, "read"); actor == nil {
		return
	}
	ctx := r.Context()
	appFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("app_id")))
	rows, err := s.db.Query(ctx, `SELECT id,app_id,version,target_sha256,patch_sha256,manifest_text,signature,storage_name,size,notes,active,created_by,created_at
		FROM hotfix_releases WHERE ($1='' OR app_id=$1) ORDER BY app_id ASC, id DESC LIMIT 100`, appFilter)
	if err != nil {
		fail(w, 500, "server_error", "查询热更记录失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, size, createdAt int64
		var appID, version, target, patch, manifest, sig, storage, notes, createdBy string
		var active bool
		if err := rows.Scan(&id, &appID, &version, &target, &patch, &manifest, &sig, &storage, &size, &notes, &active, &createdBy, &createdAt); err != nil {
			continue
		}
		items = append(items, map[string]any{
			"id": id, "app_id": appID, "version": version, "target_sha256": target, "patch_sha256": patch, "manifest_text": manifest,
			"size": size, "notes": notes, "active": active, "created_by": createdBy, "created_at": createdAt,
		})
	}
	curApp := normalizeHotfixAppID(appFilter)
	curTarget := currentHotfixTarget(ctx, s, curApp)
	shellVersions := map[string]any{}
	if srows, err := s.db.Query(ctx, `SELECT DISTINCT ON (app_id) app_id,version_name,version_code FROM app_releases WHERE published=TRUE ORDER BY app_id, version_code DESC, id DESC`); err == nil {
		defer srows.Close()
		for srows.Next() {
			var aid, vname string
			var vcode int64
			if srows.Scan(&aid, &vname, &vcode) == nil {
				shellVersions[aid] = map[string]any{"version_name": vname, "version_code": vcode}
			}
		}
	}
	appTargets := map[string]string{}
	publicURLs := map[string]string{}
	appIDs := []string{}
	if arows, err := s.db.Query(ctx, `SELECT app_id FROM apps ORDER BY id`); err == nil {
		for arows.Next() {
			var aid string
			if arows.Scan(&aid) == nil {
				appIDs = append(appIDs, aid)
			}
		}
		arows.Close()
	}
	hasDefault := false
	for _, aid := range appIDs {
		if aid == "default" {
			hasDefault = true
		}
		appTargets[aid] = currentHotfixTarget(ctx, s, aid)
		publicURLs[aid] = hotfixPublicURLFor(r, aid)
	}
	if !hasDefault {
		appTargets["default"] = curTarget
		publicURLs["default"] = hotfixPublicURLFor(r, "default")
	}
	ok(w, map[string]any{"items": items, "current_target": curTarget, "current_app": curApp,
		"public_url": hotfixPublicURLFor(r, curApp), "shell_versions": shellVersions,
		"app_targets": appTargets, "public_urls": publicURLs,
		"key_ready": func() bool { _, err := loadHotfixPrivateKey(); return err == nil }()})
}

func (s *Server) apiHotfixUpload(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	if err := r.ParseMultipartForm(maxHotfixUpload + (4 << 20)); err != nil {
		fail(w, 400, "bad_request", "上传失败，请确认热更文件不超过 60MB")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	appID := normalizeHotfixAppID(r.FormValue("app_id"))
	if !hotfixAppIDRe.MatchString(appID) {
		fail(w, 400, "bad_app", "应用标识格式异常")
		return
	}
	var appExists int
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM apps WHERE app_id=$1`, appID).Scan(&appExists)
	if appExists == 0 {
		fail(w, 400, "bad_app", "应用不存在，请先在应用管理中创建")
		return
	}
	version := strings.TrimSpace(r.FormValue("version"))
	if !hotfixVersionRe.MatchString(version) {
		fail(w, 400, "bad_version", "热更版本号仅支持字母、数字、点、下划线和短横线（1-40 位）")
		return
	}
	var exists int
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM hotfix_releases WHERE app_id=$1 AND version=$2`, appID, version).Scan(&exists)
	if exists > 0 {
		fail(w, 409, "duplicate_version", "该应用已存在相同的热更版本号")
		return
	}
	target := strings.ToLower(strings.TrimSpace(r.FormValue("target_sha256")))
	if target == "" {
		target = currentHotfixTarget(ctx, s, appID)
	}
	if !isHexSHA(target) {
		fail(w, 400, "bad_target", "请填写正确的目标脚本哈希（64 位 sha256），或等待线上清单初始化")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		fail(w, 400, "bad_request", "请选择热更脚本文件")
		return
	}
	defer file.Close()
	if hdr.Size > maxHotfixUpload {
		fail(w, 400, "too_large", "热更文件不能超过 60MB")
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, maxHotfixUpload+1))
	if err != nil || len(data) == 0 || int64(len(data)) > maxHotfixUpload {
		fail(w, 400, "bad_file", "读取热更文件失败或文件过大")
		return
	}
	key, err := loadHotfixPrivateKey()
	if err != nil {
		fail(w, 500, "key_missing", err.Error())
		return
	}
	sum := sha256.Sum256(data)
	patchSHA := hex.EncodeToString(sum[:])
	manifest, sig, err := signHotfixManifest(key, appID, version, target, patchSHA)
	if err != nil {
		fail(w, 500, "sign_failed", "生成热更签名失败")
		return
	}
	storage := "hotfix_" + appID + "_" + version + "_" + randHex(4) + ".lc"
	archivePath := filepath.Join(hotfixStoreDir(), storage)
	if err := os.WriteFile(archivePath, data, 0o644); err != nil {
		fail(w, 500, "server_error", "保存热更文件失败")
		return
	}
	if err := fileNodeHotfixArchivePut(storage, archivePath); err != nil {
		_ = os.Remove(archivePath)
		fail(w, 500, "server_error", "同步热更归档到文件节点失败："+err.Error())
		return
	}
	notes := cleanText(r.FormValue("notes"))
	publish := parseBoolFieldDefault(r.FormValue("publish"), true)
	now := nowUnix()
	var id int64
	err = s.db.QueryRow(ctx, `INSERT INTO hotfix_releases(app_id,version,target_sha256,patch_sha256,manifest_text,signature,storage_name,size,notes,active,created_by,created_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,FALSE,$10,$11) RETURNING id`,
		appID, version, target, patchSHA, manifest, sig, storage, len(data), truncate(notes, 300), actor.Name, now).Scan(&id)
	if err != nil {
		_ = os.Remove(filepath.Join(hotfixStoreDir(), storage))
		fail(w, 500, "server_error", "保存热更记录失败")
		return
	}
	if publish {
		if err := writeHotfixToPublishDir(appID, data, manifest, sig); err != nil {
			_ = os.Remove(filepath.Join(hotfixStoreDir(), storage))
			_, _ = s.db.Exec(ctx, `DELETE FROM hotfix_releases WHERE id=$1`, id)
			fail(w, 500, "publish_failed", "写入热更发布目录失败："+err.Error())
			return
		}
		_, _ = s.db.Exec(ctx, `UPDATE hotfix_releases SET active=(id=$1) WHERE app_id=$2`, id, appID)
	}
	s.addLog(ctx, appID, "hotfix_upload", "", "", clientIP(r), "发布热更 "+version, actor.Name)
	ok(w, map[string]any{"message": "热更版本已上传", "id": id, "app_id": appID, "version": version, "active": publish,
		"target_sha256": target, "patch_sha256": patchSHA})
}

func parseBoolFieldDefault(s string, def bool) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return def
	}
	return parseBoolField(s)
}

func (s *Server) apiHotfixActivate(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, _ := readMap(r)
	id := m.Int("id")
	var appID, version, storage, manifest, sig string
	if err := s.db.QueryRow(ctx, `SELECT app_id,version,storage_name,manifest_text,signature FROM hotfix_releases WHERE id=$1`, id).
		Scan(&appID, &version, &storage, &manifest, &sig); err != nil {
		fail(w, 404, "not_found", "热更版本不存在")
		return
	}
	script, err := os.ReadFile(filepath.Join(hotfixStoreDir(), filepath.Base(storage)))
	if err != nil {
		fail(w, 404, "file_missing", "热更归档文件不存在")
		return
	}
	if err := writeHotfixToPublishDir(appID, script, manifest, sig); err != nil {
		fail(w, 500, "publish_failed", "写入热更发布目录失败："+err.Error())
		return
	}
	_, _ = s.db.Exec(ctx, `UPDATE hotfix_releases SET active=(id=$1) WHERE app_id=$2`, id, appID)
	s.addLog(ctx, appID, "hotfix_activate", "", "", clientIP(r), "切换热更版本 "+version, actor.Name)
	ok(w, map[string]any{"message": "已切换到热更版本 " + version})
}

func (s *Server) apiHotfixDelete(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, _ := readMap(r)
	id := m.Int("id")
	var version, storage string
	var active bool
	if err := s.db.QueryRow(ctx, `SELECT version,storage_name,active FROM hotfix_releases WHERE id=$1`, id).Scan(&version, &storage, &active); err != nil {
		fail(w, 404, "not_found", "热更版本不存在")
		return
	}
	if active {
		fail(w, 409, "active_version", "当前使用中的热更版本不能删除，请先切换到其他版本")
		return
	}
	_, _ = s.db.Exec(ctx, `DELETE FROM hotfix_releases WHERE id=$1`, id)
	if storage != "" {
		_ = os.Remove(filepath.Join(hotfixStoreDir(), filepath.Base(storage)))
		_ = fileNodeHotfixArchiveDelete(storage)
	}
	s.addLog(ctx, "default", "hotfix_delete", "", "", clientIP(r), "删除热更版本 "+version, actor.Name)
	ok(w, map[string]any{"message": "热更版本已删除"})
}

func (s *Server) apiHotfixImportCurrent(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "ops")
	if actor == nil {
		return
	}
	appID := normalizeHotfixAppID(r.FormValue("app_id"))
	if m, err := readMap(r); err == nil {
		if v := strings.TrimSpace(m.Str("app_id")); v != "" {
			appID = normalizeHotfixAppID(v)
		}
	}
	if !hotfixAppIDRe.MatchString(appID) {
		fail(w, 400, "bad_app", "应用标识格式异常")
		return
	}
	id, err := s.importCurrentHotfix(r.Context(), actor.Name, appID)
	if err != nil {
		fail(w, 400, "import_failed", err.Error())
		return
	}
	ok(w, map[string]any{"message": "已同步当前应用线上热更版本", "id": id, "app_id": appID})
}
