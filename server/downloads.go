package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

//go:embed static/download.html
var downloadHTML string

var downloadSlugRe = regexp.MustCompile(`^[0-9A-Za-z_-]{2,24}$`)

type downloadSpace struct {
	ID           int64
	Slug         string
	Title        string
	Description  string
	PasswordHash       string
	Enabled            bool
	MaxDownloads       int
	LimitWindowMinutes int
	CreatedBy          string
	CreatedAt    int64
	UpdatedAt    int64
}

func hashDownloadPassword(pw string) string {
	h := sha256.Sum256([]byte("qizhi-download-space|" + pw))
	return hex.EncodeToString(h[:])
}

func downloadCookieName(slug string) string {
	return "qz_dl_" + slug
}

func downloadToken(secret, slug, passHash string, exp int64) string {
	if secret == "" {
		secret = "qizhi-download-space"
	}
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "dl|%s|%d|%s", slug, exp, passHash)
	return strconv.FormatInt(exp, 10) + "." + hex.EncodeToString(mac.Sum(nil))
}

func checkDownloadCookie(r *http.Request, secret, slug, passHash string) bool {
	c, err := r.Cookie(downloadCookieName(slug))
	if err != nil || c.Value == "" {
		return false
	}
	parts := strings.SplitN(c.Value, ".", 2)
	if len(parts) != 2 {
		return false
	}
	exp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || exp < time.Now().Unix() {
		return false
	}
	want := downloadToken(secret, slug, passHash, exp)
	return subtle.ConstantTimeCompare([]byte(want), []byte(c.Value)) == 1
}

func (s *Server) loadDownloadSpace(ctx context.Context, slug string) (*downloadSpace, error) {
	sp := &downloadSpace{}
	err := s.db.QueryRow(ctx, `SELECT id,slug,title,description,password_hash,enabled,max_downloads,limit_window_minutes,created_by,created_at,updated_at
		FROM download_spaces WHERE slug=$1 AND enabled=TRUE`, slug).
		Scan(&sp.ID, &sp.Slug, &sp.Title, &sp.Description, &sp.PasswordHash, &sp.Enabled, &sp.MaxDownloads, &sp.LimitWindowMinutes, &sp.CreatedBy, &sp.CreatedAt, &sp.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return sp, nil
}

// ---------- admin ----------

func (s *Server) apiDownloadSpacesList(w http.ResponseWriter, r *http.Request) {
	if actor := s.authAdmin(w, r, "read"); actor == nil {
		return
	}
	ctx := r.Context()
	rows, err := s.db.Query(ctx, `SELECT id,slug,title,description,password_hash,enabled,max_downloads,limit_window_minutes,created_by,created_at,updated_at
		FROM download_spaces ORDER BY id DESC LIMIT 200`)
	if err != nil {
		fail(w, 500, "server_error", "查询下载空间失败")
		return
	}
	spaces := []downloadSpace{}
	for rows.Next() {
		var sp downloadSpace
		if err := rows.Scan(&sp.ID, &sp.Slug, &sp.Title, &sp.Description, &sp.PasswordHash, &sp.Enabled, &sp.MaxDownloads, &sp.LimitWindowMinutes, &sp.CreatedBy, &sp.CreatedAt, &sp.UpdatedAt); err != nil {
			continue
		}
		spaces = append(spaces, sp)
	}
	rows.Close()

	items := make([]map[string]any, 0, len(spaces))
	origin := publicOrigin(r)
	for _, sp := range spaces {
		ids := []int64{}
		sections := map[string]string{}
		sectionList := []string{}
		seenSec := map[string]bool{}
		frows, ferr := s.db.Query(ctx, `SELECT file_id, COALESCE(section,'') FROM download_space_files WHERE space_id=$1 ORDER BY sort ASC, file_id ASC`, sp.ID)
		if ferr == nil {
			for frows.Next() {
				var id int64
				var sec string
				if err := frows.Scan(&id, &sec); err == nil {
					ids = append(ids, id)
					if sec != "" {
						sections[strconv.FormatInt(id, 10)] = sec
						if !seenSec[sec] {
							seenSec[sec] = true
							sectionList = append(sectionList, sec)
						}
					}
				}
			}
			frows.Close()
		}
		items = append(items, map[string]any{
			"id": sp.ID, "slug": sp.Slug, "title": sp.Title, "description": sp.Description,
			"enabled": sp.Enabled, "has_password": sp.PasswordHash != "", "max_downloads": sp.MaxDownloads, "limit_window_minutes": sp.LimitWindowMinutes, "file_ids": ids, "file_count": len(ids),
			"file_sections": sections, "sections": sectionList,
			"public_url": origin + "/dl/" + url.PathEscape(sp.Slug),
			"created_by": sp.CreatedBy, "created_at": sp.CreatedAt, "updated_at": sp.UpdatedAt,
		})
	}
	ok(w, map[string]any{"items": items})
}

func (s *Server) apiDownloadSpaceSave(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "ops")
	if actor == nil {
		return
	}
	var req struct {
		ID            int64   `json:"id"`
		Slug          string  `json:"slug"`
		Title         string  `json:"title"`
		Description   string  `json:"description"`
		Password      string  `json:"password"`
		ClearPassword bool    `json:"clear_password"`
		MaxDownloads       int `json:"max_downloads"`
		LimitWindowMinutes int `json:"limit_window_minutes"`
		Enabled       *bool             `json:"enabled"`
		FileIDs       []int64           `json:"file_ids"`
		Sections      map[string]string `json:"sections"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, 400, "bad_request", "请求参数格式错误")
		return
	}
	ctx := r.Context()
	slug := strings.TrimSpace(req.Slug)
	title := truncate(cleanText(req.Title), 120)
	desc := truncate(cleanText(req.Description), 1000)
	if !downloadSlugRe.MatchString(slug) {
		fail(w, 400, "invalid_slug", "访问码仅支持 2-24 位字母、数字、下划线或短横线")
		return
	}
	if title == "" {
		fail(w, 400, "invalid_title", "请填写下载空间标题")
		return
	}
	maxDownloads := int(clamp(int64(req.MaxDownloads), 0, 100000))
	limitWindow := int(clamp(int64(req.LimitWindowMinutes), 0, 525600))
	if maxDownloads > 0 && limitWindow <= 0 {
		fail(w, 400, "invalid_limit", "启用下载次数限制时，请填写时间窗口（分钟，例如 1440 = 24 小时）")
		return
	}
	if maxDownloads == 0 {
		limitWindow = 0
	}
	var dup int64
	_ = s.db.QueryRow(ctx, `SELECT id FROM download_spaces WHERE slug=$1 AND id<>$2 LIMIT 1`, slug, req.ID).Scan(&dup)
	if dup > 0 {
		fail(w, 409, "slug_taken", "该访问码已被其他下载空间使用")
		return
	}

	passHash := ""
	existing := false
	if req.ID > 0 {
		err := s.db.QueryRow(ctx, `SELECT password_hash FROM download_spaces WHERE id=$1`, req.ID).Scan(&passHash)
		if err != nil {
			fail(w, 404, "not_found", "下载空间不存在")
			return
		}
		existing = true
	}
	if req.ClearPassword {
		passHash = ""
	} else if strings.TrimSpace(req.Password) != "" {
		passHash = hashDownloadPassword(req.Password)
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	now := nowUnix()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		fail(w, 500, "server_error", "保存失败")
		return
	}
	defer tx.Rollback(ctx)

	spaceID := req.ID
	if existing {
		_, err = tx.Exec(ctx, `UPDATE download_spaces SET slug=$1,title=$2,description=$3,password_hash=$4,enabled=$5,updated_at=$6,max_downloads=$7,limit_window_minutes=$8 WHERE id=$9`,
			slug, title, desc, passHash, enabled, now, maxDownloads, limitWindow, spaceID)
	} else {
		err = tx.QueryRow(ctx, `INSERT INTO download_spaces(slug,title,description,password_hash,enabled,max_downloads,limit_window_minutes,created_by,created_at,updated_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$9) RETURNING id`,
			slug, title, desc, passHash, enabled, maxDownloads, limitWindow, actor.Name, now).Scan(&spaceID)
	}
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			fail(w, 409, "slug_taken", "该访问码已被其他下载空间使用")
			return
		}
		fail(w, 500, "server_error", "保存下载空间失败")
		return
	}
	if _, err = tx.Exec(ctx, `DELETE FROM download_space_files WHERE space_id=$1`, spaceID); err != nil {
		fail(w, 500, "server_error", "保存文件列表失败")
		return
	}
	seen := map[int64]bool{}
	order := 0
	for _, fid := range req.FileIDs {
		if fid <= 0 || seen[fid] {
			continue
		}
		seen[fid] = true
		sec := truncate(cleanText(req.Sections[strconv.FormatInt(fid, 10)]), 40)
		_, _ = tx.Exec(ctx, `INSERT INTO download_space_files(space_id,file_id,sort,section)
			SELECT $1, id, $2, $3 FROM files WHERE id=$4
			ON CONFLICT (space_id,file_id) DO UPDATE SET sort=EXCLUDED.sort, section=EXCLUDED.section`,
			spaceID, order, sec, fid)
		order++
	}
	if err = tx.Commit(ctx); err != nil {
		fail(w, 500, "server_error", "保存下载空间失败")
		return
	}
	action := "download_space_create"
	msg := "下载空间已创建"
	if existing {
		action = "download_space_update"
		msg = "下载空间已保存"
	}
	s.addLog(ctx, "default", action, "", "", clientIP(r), msg+"："+title, actor.Name)
	ok(w, map[string]any{"id": spaceID, "slug": slug, "public_url": publicOrigin(r) + "/dl/" + url.PathEscape(slug)})
}

func (s *Server) apiDownloadSpaceDelete(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "ops")
	if actor == nil {
		return
	}
	var req struct {
		ID int64 `json:"id"`
	}
	if err := readJSON(r, &req); err != nil || req.ID <= 0 {
		fail(w, 400, "bad_request", "参数错误")
		return
	}
	ctx := r.Context()
	var title string
	if err := s.db.QueryRow(ctx, `SELECT title FROM download_spaces WHERE id=$1`, req.ID).Scan(&title); err != nil {
		fail(w, 404, "not_found", "下载空间不存在")
		return
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		fail(w, 500, "server_error", "删除失败")
		return
	}
	defer tx.Rollback(ctx)
	_, _ = tx.Exec(ctx, `DELETE FROM download_space_files WHERE space_id=$1`, req.ID)
	_, _ = tx.Exec(ctx, `DELETE FROM download_events WHERE space_id=$1`, req.ID)
	if _, err := tx.Exec(ctx, `DELETE FROM download_spaces WHERE id=$1`, req.ID); err != nil {
		fail(w, 500, "server_error", "删除失败")
		return
	}
	_ = tx.Commit(ctx)
	s.addLog(ctx, "default", "download_space_delete", "", "", clientIP(r), "删除下载空间："+title, actor.Name)
	ok(w, map[string]any{"message": "下载空间已删除"})
}

// ---------- public ----------

func (s *Server) serveDownloadPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	_, _ = io.WriteString(w, downloadHTML)
}

func (s *Server) httpDownloadSpaceInfo(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	sp, err := s.loadDownloadSpace(r.Context(), slug)
	if err != nil {
		fail(w, 404, "not_found", "下载空间不存在或已关闭")
		return
	}
	out := map[string]any{
		"slug": sp.Slug, "title": sp.Title, "description": sp.Description,
		"updated_at": sp.UpdatedAt,
	}
	now := nowUnix()
	if sp.MaxDownloads > 0 && sp.LimitWindowMinutes > 0 {
		since := now - int64(sp.LimitWindowMinutes)*60
		ck := downloadClientKey(r)
		var used int64
		_ = s.db.QueryRow(r.Context(), `SELECT COUNT(*) FROM download_events WHERE space_id=$1 AND client_key=$2 AND created_at>=$3`, sp.ID, ck, since).Scan(&used)
		var oldest int64
		_ = s.db.QueryRow(r.Context(), `SELECT COALESCE(MIN(created_at),0) FROM download_events WHERE space_id=$1 AND client_key=$2 AND created_at>=$3`, sp.ID, ck, since).Scan(&oldest)
		remaining := int64(sp.MaxDownloads) - used
		if remaining < 0 {
			remaining = 0
		}
		resetAt := int64(0)
		if oldest > 0 {
			resetAt = oldest + int64(sp.LimitWindowMinutes)*60
		}
		out["limit"] = map[string]any{
			"max_downloads": sp.MaxDownloads, "window_minutes": sp.LimitWindowMinutes,
			"used": used, "remaining": remaining, "reset_at": resetAt,
		}
	}
	secret := s.getSetting(r.Context(), "hmac_secret", "")
	if sp.PasswordHash != "" && !checkDownloadCookie(r, secret, sp.Slug, sp.PasswordHash) {
		out["locked"] = true
		ok(w, out)
		return
	}
	out["locked"] = false
	rows, err := s.db.Query(r.Context(), `SELECT f.slug,f.name,COALESCE(f.display_name,''),f.description,f.size,f.category,f.downloads,f.created_at,f.ext,f.sha256,COALESCE(ds.section,''),COALESCE(f.allow_download,TRUE)
		FROM download_space_files ds JOIN files f ON f.id=ds.file_id
		WHERE ds.space_id=$1 AND f.enabled=TRUE
		ORDER BY ds.sort ASC, ds.file_id ASC`, sp.ID)
	if err != nil {
		fail(w, 500, "server_error", "读取文件列表失败")
		return
	}
	defer rows.Close()
	files := []map[string]any{}
	for rows.Next() {
		var fslug, name, displayName, desc, cat, ext, sha, section string
		var size, downloads, createdAt int64
		var allowDownload bool
		if err := rows.Scan(&fslug, &name, &displayName, &desc, &size, &cat, &downloads, &createdAt, &ext, &sha, &section, &allowDownload); err != nil {
			continue
		}
		item := map[string]any{
			"slug": fslug, "name": name, "display_name": displayName, "description": desc, "size": size, "category": cat,
			"downloads": downloads, "created_at": createdAt, "ext": ext, "sha256": sha, "section": section,
			"allow_download": allowDownload,
			"preview_url":    "/open/download/" + url.PathEscape(sp.Slug) + "/preview/" + url.PathEscape(fslug),
		}
		if allowDownload {
			item["download_url"] = "/open/download/" + url.PathEscape(sp.Slug) + "/file/" + url.PathEscape(fslug)
		}
		files = append(files, item)
	}
	out["files"] = files
	ok(w, out)
}

func (s *Server) httpDownloadSpaceUnlock(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	ctx := r.Context()
	sp, err := s.loadDownloadSpace(ctx, slug)
	if err != nil {
		fail(w, 404, "not_found", "下载空间不存在或已关闭")
		return
	}
	if sp.PasswordHash == "" {
		ok(w, map[string]any{"unlocked": true})
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, 400, "bad_request", "请求参数格式错误")
		return
	}
	got := hashDownloadPassword(req.Password)
	if subtle.ConstantTimeCompare([]byte(got), []byte(sp.PasswordHash)) != 1 {
		fail(w, 403, "invalid_password", "访问密码不正确，请重新输入")
		return
	}
	secret := s.getSetting(ctx, "hmac_secret", "")
	exp := time.Now().Add(7 * 24 * time.Hour).Unix()
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name: downloadCookieName(sp.Slug), Value: downloadToken(secret, sp.Slug, sp.PasswordHash, exp),
		Path: "/", Expires: time.Unix(exp, 0), MaxAge: 7 * 24 * 3600, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: secure,
	})
	ok(w, map[string]any{"unlocked": true})
}

func (s *Server) httpDownloadSpaceFile(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	fileSlug := strings.TrimSpace(r.PathValue("fileSlug"))
	if slug == "" || fileSlug == "" {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	sp, err := s.loadDownloadSpace(ctx, slug)
	if err != nil {
		fail(w, 404, "not_found", "下载空间不存在或已关闭")
		return
	}
	if sp.PasswordHash != "" {
		secret := s.getSetting(ctx, "hmac_secret", "")
		if !checkDownloadCookie(r, secret, sp.Slug, sp.PasswordHash) {
			fail(w, 403, "locked", "请先输入访问密码")
			return
		}
	}
	var id, size int64
	var name, mimeType, storage string
	var allowDownload, nodeReady bool
	err = s.db.QueryRow(ctx, `SELECT f.id,f.name,f.mime,f.size,f.storage_name,COALESCE(f.allow_download,TRUE),COALESCE(f.node_ready,FALSE)
		FROM download_space_files ds JOIN files f ON f.id=ds.file_id
		WHERE ds.space_id=$1 AND f.slug=$2 AND f.enabled=TRUE`, sp.ID, fileSlug).
		Scan(&id, &name, &mimeType, &size, &storage, &allowDownload, &nodeReady)
	if err != nil {
		fail(w, 404, "not_found", "文件不存在或已从下载空间移除")
		return
	}
	if !allowDownload {
		fail(w, 403, "view_only", "该文件仅支持在线浏览，不提供下载")
		return
	}
	if r.Method == http.MethodGet {
		now := nowUnix()
		if sp.MaxDownloads > 0 && sp.LimitWindowMinutes > 0 {
			ck := downloadClientKey(r)
			since := now - int64(sp.LimitWindowMinutes)*60
			var used int64
			_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM download_events WHERE space_id=$1 AND client_key=$2 AND created_at>=$3`, sp.ID, ck, since).Scan(&used)
			if used >= int64(sp.MaxDownloads) {
				var oldest int64
				_ = s.db.QueryRow(ctx, `SELECT COALESCE(MIN(created_at),0) FROM download_events WHERE space_id=$1 AND client_key=$2 AND created_at>=$3`, sp.ID, ck, since).Scan(&oldest)
				retry := int64(60)
				if oldest > 0 {
					retry = oldest + int64(sp.LimitWindowMinutes)*60 - now
					if retry < 1 {
						retry = 1
					}
				}
				w.Header().Set("Retry-After", strconv.FormatInt(retry, 10))
				fail(w, 429, "download_limit", fmt.Sprintf("下载次数已达上限（每 %s 最多 %d 次），请在 %s 后重试", humanWindow(sp.LimitWindowMinutes), sp.MaxDownloads, humanDuration(retry)))
				return
			}
			_, _ = s.db.Exec(ctx, `INSERT INTO download_events(space_id,file_id,client_key,ip,ua,created_at) VALUES($1,$2,$3,$4,$5,$6)`,
				sp.ID, id, ck, clientIP(r), truncate(r.UserAgent(), 200), now)
		}
	}
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("format")), "json") {
		if fileNodeEnabled() && nodeReady {
			_, _ = s.db.Exec(ctx, `UPDATE files SET downloads=downloads+1 WHERE id=$1`, id)
			ok(w, map[string]any{"url": fileNodeSignedLandingURL(storage, name)})
			return
		}
		ok(w, map[string]any{"url": r.URL.Path})
		return
	}
	p := filepath.Join(filesStoreDir(), filepath.Base(storage))
	f, err := os.Open(p)
	if err != nil {
		fail(w, 404, "not_found", "文件不存在")
		return
	}
	defer f.Close()
	st, statErr := f.Stat()
	if statErr != nil {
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
	if fileNodeEnabled() && nodeReady {
		http.Redirect(w, r, fileNodeSignedURL(storage, name, r.URL.Query().Get("inline") == "1"), http.StatusFound)
		return
	}
	http.ServeContent(w, r, name, st.ModTime(), f)
}

func downloadClientKey(r *http.Request) string {
	ip := clientIP(r)
	if ip == "" {
		ip = "unknown"
	}
	return ip
}

func humanWindow(minutes int) string {
	if minutes%1440 == 0 {
		return strconv.Itoa(minutes/1440) + " 天"
	}
	if minutes%60 == 0 {
		return strconv.Itoa(minutes/60) + " 小时"
	}
	return strconv.Itoa(minutes) + " 分钟"
}

func humanDuration(sec int64) string {
	if sec < 60 {
		return strconv.FormatInt(sec, 10) + " 秒"
	}
	if sec < 3600 {
		return strconv.FormatInt((sec+59)/60, 10) + " 分钟"
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	if m == 0 {
		return strconv.FormatInt(h, 10) + " 小时"
	}
	return fmt.Sprintf("%d 小时 %d 分钟", h, m)
}

func inlineDisposition(name string) string {
	name = strings.ReplaceAll(strings.ReplaceAll(name, "\r", ""), "\n", "")
	name = strings.TrimSpace(filepath.Base(name))
	if name == "" || name == "." || name == "/" {
		name = "preview.bin"
	}
	return fmt.Sprintf(`inline; filename="%s"; filename*=UTF-8''%s`, asciiFallbackName(name), url.PathEscape(name))
}

func (s *Server) httpDownloadSpacePreview(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	fileSlug := strings.TrimSpace(r.PathValue("fileSlug"))
	if slug == "" || fileSlug == "" {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	sp, err := s.loadDownloadSpace(ctx, slug)
	if err != nil {
		fail(w, 404, "not_found", "下载空间不存在或已关闭")
		return
	}
	if sp.PasswordHash != "" {
		secret := s.getSetting(ctx, "hmac_secret", "")
		if !checkDownloadCookie(r, secret, sp.Slug, sp.PasswordHash) {
			fail(w, 403, "locked", "请先输入访问密码")
			return
		}
	}
	var id int64
	var name, mimeType, storage, ext string
	var nodeReady bool
	err = s.db.QueryRow(ctx, `SELECT f.id,f.name,f.mime,f.storage_name,COALESCE(f.ext,''),COALESCE(f.node_ready,FALSE)
		FROM download_space_files ds JOIN files f ON f.id=ds.file_id
		WHERE ds.space_id=$1 AND f.slug=$2 AND f.enabled=TRUE`, sp.ID, fileSlug).
		Scan(&id, &name, &mimeType, &storage, &ext, &nodeReady)
	if err != nil {
		fail(w, 404, "not_found", "文件不存在或已从下载空间移除")
		return
	}
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("proxy")), "1") && fileNodeEnabled() && nodeReady {
		s.proxyNodePreview(w, r, storage, name)
		return
	}
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("format")), "json") {
		if fileNodeEnabled() && nodeReady {
			ok(w, map[string]any{"url": fileNodeSignedURL(storage, name, true)})
			return
		}
		ok(w, map[string]any{"url": r.URL.Path})
		return
	}
	if fileNodeEnabled() && nodeReady {
		http.Redirect(w, r, fileNodeSignedURL(storage, name, true), http.StatusFound)
		return
	}
	p := filepath.Join(filesStoreDir(), filepath.Base(storage))
	f, err := os.Open(p)
	if err != nil {
		fail(w, 404, "not_found", "文件不存在")
		return
	}
	defer f.Close()
	st, statErr := f.Stat()
	if statErr != nil {
		fail(w, 500, "server_error", "读取文件失败")
		return
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	if strings.EqualFold(ext, ".txt") || strings.HasPrefix(strings.ToLower(mimeType), "text/plain") {
		mimeType = "text/plain; charset=utf-8"
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Disposition", inlineDisposition(name))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, name, st.ModTime(), f)
}

// proxyNodePreview 通过旧服务器 HTTPS 转发文件节点预览（用于 HTTPS 页面内嵌播放/查看，避免混合内容拦截）
func (s *Server) proxyNodePreview(w http.ResponseWriter, r *http.Request, storage, name string) {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, fileNodeSignedURL(storage, name, true), nil)
	if err != nil {
		fail(w, 500, "server_error", "预览失败")
		return
	}
	if v := r.Header.Get("Range"); v != "" {
		req.Header.Set("Range", v)
	}
	if v := r.Header.Get("If-Range"); v != "" {
		req.Header.Set("If-Range", v)
	}
	client := &http.Client{Timeout: 0}
	resp, err := client.Do(req)
	if err != nil {
		fail(w, 502, "preview_failed", "文件节点暂时不可用")
		return
	}
	defer resp.Body.Close()
	for _, k := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := resp.Header.Get(k); v != "" {
			w.Header().Set(k, v)
		}
	}
	w.Header().Set("Content-Disposition", inlineDisposition(name))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
