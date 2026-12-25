package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ---------- 文件节点配置（主后端通过环境变量启用） ----------

func fileNodePublicBase() string {
	return strings.TrimRight(strings.TrimSpace(os.Getenv("QIZHI_FILE_NODE_PUBLIC_BASE")), "/")
}

func fileNodeInternalBase() string {
	b := strings.TrimRight(strings.TrimSpace(os.Getenv("QIZHI_FILE_NODE_INTERNAL")), "/")
	if b == "" {
		b = fileNodePublicBase()
	}
	return b
}

func fileNodeSecret() string {
	return strings.TrimSpace(os.Getenv("QIZHI_FILE_NODE_SECRET"))
}

func fileNodeEnabled() bool {
	return fileNodePublicBase() != "" && fileNodeSecret() != ""
}

func fileNodeSign(storage string, exp int64) string {
	mac := hmac.New(sha256.New, []byte(fileNodeSecret()))
	mac.Write([]byte(storage))
	mac.Write([]byte("\n"))
	mac.Write([]byte(strconv.FormatInt(exp, 10)))
	return hex.EncodeToString(mac.Sum(nil))
}

// fileNodeSignedURL 生成文件节点的临时直链（默认 1 小时有效）
func fileNodeSignedURL(storage, name string, inline bool) string {
	exp := nowUnix() + 3600
	u := fileNodePublicBase() + "/f/" + url.PathEscape(filepath.Base(storage)) +
		"?e=" + strconv.FormatInt(exp, 10) + "&s=" + fileNodeSign(storage, exp)
	if strings.TrimSpace(name) != "" {
		u += "&n=" + url.QueryEscape(name)
	}
	if inline {
		u += "&inline=1"
	}
	return u
}

// fileNodeSignedLandingURL 生成 HTTP 下载引导页链接（避免 HTTPS 页面直接触发 HTTP 下载被浏览器拦截）
func fileNodeSignedLandingURL(storage, name string) string {
	exp := nowUnix() + 3600
	u := fileNodePublicBase() + "/d/" + url.PathEscape(filepath.Base(storage)) +
		"?e=" + strconv.FormatInt(exp, 10) + "&s=" + fileNodeSign(storage, exp)
	if strings.TrimSpace(name) != "" {
		u += "&n=" + url.QueryEscape(name)
	}
	return u
}

func fileNodeRequest(method, storage string, body io.Reader, size int64) (*http.Request, error) {
	base := fileNodeInternalBase()
	if base == "" {
		return nil, fmt.Errorf("file node not configured")
	}
	req, err := http.NewRequest(method, base+"/__internal/file/"+url.PathEscape(filepath.Base(storage)), body)
	if err != nil {
		return nil, err
	}
	if host := strings.TrimSpace(os.Getenv("QIZHI_FILE_NODE_INTERNAL_HOST")); host != "" {
		req.Host = host
	}
	req.Header.Set("X-File-Node-Token", fileNodeSecret())
	if size >= 0 {
		req.ContentLength = size
	}
	return req, nil
}

var fileNodeClient = &http.Client{Timeout: 20 * time.Minute}

// fileNodePut 把本地文件同步到文件节点
func fileNodePut(localPath, storage string) error {
	if !fileNodeEnabled() {
		return nil
	}
	f, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	req, err := fileNodeRequest(http.MethodPut, storage, f, st.Size())
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := fileNodeClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("file node put status %d", resp.StatusCode)
	}
	return nil
}

func fileNodeDelete(storage string) error {
	if !fileNodeEnabled() {
		return nil
	}
	req, err := fileNodeRequest(http.MethodDelete, storage, nil, 0)
	if err != nil {
		return err
	}
	resp, err := fileNodeClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("file node delete status %d", resp.StatusCode)
	}
	return nil
}


// ---------- 热更文件同步（后台仍在旧服务器运行，文件落到下载节点） ----------

func fileNodeHotfixDir() string {
	if d := strings.TrimSpace(os.Getenv("QIZHI_FILE_NODE_HOTFIX_DIR")); d != "" {
		return d
	}
	return "/var/lib/xuanyao-hotfix"
}

func fileNodeHotfixArchiveDir() string {
	if d := strings.TrimSpace(os.Getenv("QIZHI_FILE_NODE_HOTFIX_ARCHIVE_DIR")); d != "" {
		return d
	}
	return "/var/lib/xuanyao-hotfix-archive"
}

func fileNodeHotfixPut(appID, name string, data []byte) error {
	if !fileNodeEnabled() {
		return nil
	}
	base := fileNodeInternalBase()
	if base == "" {
		return fmt.Errorf("file node not configured")
	}
	appID = normalizeHotfixAppID(appID)
	req, err := http.NewRequest(http.MethodPut, base+"/__internal/hotfix/"+url.PathEscape(appID)+"/"+url.PathEscape(name), bytes.NewReader(data))
	if err != nil {
		return err
	}
	if host := strings.TrimSpace(os.Getenv("QIZHI_FILE_NODE_INTERNAL_HOST")); host != "" {
		req.Host = host
	}
	req.Header.Set("X-File-Node-Token", fileNodeSecret())
	req.Header.Set("Content-Type", "application/octet-stream")
	req.ContentLength = int64(len(data))
	resp, err := fileNodeClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("file node hotfix put status %d", resp.StatusCode)
	}
	return nil
}

func fileNodeHotfixArchivePut(storage, localPath string) error {
	if !fileNodeEnabled() {
		return nil
	}
	base := fileNodeInternalBase()
	if base == "" {
		return fmt.Errorf("file node not configured")
	}
	f, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPut, base+"/__internal/hotfix_archive/"+url.PathEscape(filepath.Base(storage)), f)
	if err != nil {
		return err
	}
	if host := strings.TrimSpace(os.Getenv("QIZHI_FILE_NODE_INTERNAL_HOST")); host != "" {
		req.Host = host
	}
	req.Header.Set("X-File-Node-Token", fileNodeSecret())
	req.Header.Set("Content-Type", "application/octet-stream")
	req.ContentLength = st.Size()
	resp, err := fileNodeClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("file node hotfix archive put status %d", resp.StatusCode)
	}
	return nil
}

func fileNodeHotfixArchiveDelete(storage string) error {
	if !fileNodeEnabled() {
		return nil
	}
	base := fileNodeInternalBase()
	if base == "" {
		return nil
	}
	req, err := http.NewRequest(http.MethodDelete, base+"/__internal/hotfix_archive/"+url.PathEscape(filepath.Base(storage)), nil)
	if err != nil {
		return err
	}
	if host := strings.TrimSpace(os.Getenv("QIZHI_FILE_NODE_INTERNAL_HOST")); host != "" {
		req.Host = host
	}
	req.Header.Set("X-File-Node-Token", fileNodeSecret())
	resp, err := fileNodeClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("file node hotfix archive delete status %d", resp.StatusCode)
	}
	return nil
}

// syncFileToNodeAsync 上传完成后异步同步到文件节点
func (s *Server) syncFileToNodeAsync(id int64, localPath, storage string) {
	if !fileNodeEnabled() {
		return
	}
	go func() {
		if err := fileNodePut(localPath, storage); err != nil {
			log.Printf("[filenode] sync %s failed: %v", storage, err)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = s.db.Exec(ctx, `UPDATE files SET node_ready=TRUE WHERE id=$1`, id)
	}()
}

// fileNodeSyncWorker 定期重试尚未同步到文件节点的文件
func (s *Server) fileNodeSyncWorker(ctx context.Context) {
	if !fileNodeEnabled() {
		return
	}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rows, err := s.db.Query(ctx, `SELECT id, storage_name FROM files WHERE node_ready=FALSE ORDER BY id ASC LIMIT 5`)
			if err != nil {
				continue
			}
			type item struct {
				id      int64
				storage string
			}
			var pending []item
			for rows.Next() {
				var it item
				if rows.Scan(&it.id, &it.storage) == nil && it.storage != "" {
					pending = append(pending, it)
				}
			}
			rows.Close()
			for _, it := range pending {
				p := filepath.Join(filesStoreDir(), filepath.Base(it.storage))
				if err := fileNodePut(p, it.storage); err != nil {
					log.Printf("[filenode] retry sync %s failed: %v", it.storage, err)
					continue
				}
				_, _ = s.db.Exec(ctx, `UPDATE files SET node_ready=TRUE WHERE id=$1`, it.id)
			}
		}
	}
}

// ---------- 文件节点服务（在下载节点服务器上运行：qizhi-cards filenode） ----------

func fileNodeContentType(storage string, inline bool) string {
	ext := strings.ToLower(filepath.Ext(storage))
	switch ext {
	case ".txt", ".md", ".csv", ".log", ".json":
		return "text/plain; charset=utf-8"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mkv":
		return "video/x-matroska"
	case ".mp3":
		return "audio/mpeg"
	case ".apk":
		return "application/vnd.android.package-archive"
	case ".pdf":
		return "application/pdf"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".svg":
		return "image/svg+xml"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	if inline {
		return "application/octet-stream"
	}
	return "application/octet-stream"
}

func runFileNode() {
	listen := strings.TrimSpace(os.Getenv("QIZHI_FILE_NODE_LISTEN"))
	if listen == "" {
		listen = "127.0.0.1:8799"
	}
	dir := strings.TrimSpace(os.Getenv("QIZHI_FILE_NODE_DIR"))
	if dir == "" {
		dir = "/var/lib/xuanyao-files"
	}
	secret := fileNodeSecret()
	if secret == "" {
		log.Fatal("QIZHI_FILE_NODE_SECRET is required")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Fatalf("create storage dir: %v", err)
	}
	hotfixDir := fileNodeHotfixDir()
	hotfixArchiveDir := fileNodeHotfixArchiveDir()
	_ = os.MkdirAll(hotfixDir, 0o755)
	_ = os.MkdirAll(hotfixArchiveDir, 0o755)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /d/{storage}", func(w http.ResponseWriter, r *http.Request) {
		storage := filepath.Base(r.PathValue("storage"))
		exp, err := strconv.ParseInt(r.URL.Query().Get("e"), 10, 64)
		if err != nil || exp <= 0 {
			http.Error(w, "链接无效", http.StatusForbidden)
			return
		}
		sig := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("s")))
		if !hmac.Equal([]byte(sig), []byte(fileNodeSign(storage, exp))) || nowUnix() > exp {
			http.Error(w, "链接无效或已过期，请返回下载页重试", http.StatusForbidden)
			return
		}
		name := strings.TrimSpace(r.URL.Query().Get("n"))
		if name == "" {
			name = storage
		}
		fileURL := "/f/" + url.PathEscape(storage) + "?e=" + strconv.FormatInt(exp, 10) + "&s=" + sig + "&n=" + url.QueryEscape(name)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, "<!DOCTYPE html><html lang='zh-CN'><head><meta charset='utf-8'><meta name='viewport' content='width=device-width,initial-scale=1'><title>正在开始下载</title><style>body{font-family:-apple-system,BlinkMacSystemFont,'Segoe UI','PingFang SC','Microsoft YaHei',sans-serif;background:#f4f6fb;color:#0f172a;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0}.box{background:#fff;border:1px solid #e2e8f0;border-radius:14px;padding:28px 30px;max-width:460px;width:calc(100% - 32px);box-shadow:0 8px 30px rgba(15,23,42,.06);text-align:center}h2{font-size:17px;margin:0 0 8px}p{font-size:13px;color:#64748b;line-height:1.7;margin:0 0 16px}a.btn{display:inline-block;padding:10px 20px;border-radius:8px;background:#2563eb;color:#fff;text-decoration:none;font-weight:600;font-size:14px}</style></head><body><div class='box'><h2>正在开始下载…</h2><p>如果没有自动开始，请点击下面的按钮下载。</p><a class='btn' id='dl' href='"+fileURL+"'>立即下载</a><script>setTimeout(function(){location.href=document.getElementById('dl').getAttribute('href');},80);</script></div></body></html>")
	})
	mux.HandleFunc("GET /f/{storage}", func(w http.ResponseWriter, r *http.Request) {
		storage := filepath.Base(r.PathValue("storage"))
		if storage == "" || storage == "." || storage == string(filepath.Separator) {
			http.NotFound(w, r)
			return
		}
		exp, err := strconv.ParseInt(r.URL.Query().Get("e"), 10, 64)
		if err != nil || exp <= 0 {
			fail(w, 403, "forbidden", "链接无效")
			return
		}
		sig := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("s")))
		if !hmac.Equal([]byte(sig), []byte(fileNodeSign(storage, exp))) {
			fail(w, 403, "forbidden", "签名校验失败")
			return
		}
		if nowUnix() > exp {
			fail(w, 410, "expired", "下载链接已过期，请返回页面重新下载")
			return
		}
		f, err := os.Open(filepath.Join(dir, storage))
		if err != nil {
			fail(w, 404, "not_found", "文件不存在")
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			fail(w, 404, "not_found", "文件不存在")
			return
		}
		name := strings.TrimSpace(r.URL.Query().Get("n"))
		if name == "" {
			name = storage
		}
		inline := r.URL.Query().Get("inline") == "1"
		w.Header().Set("Content-Type", fileNodeContentType(storage, inline))
		if inline {
			w.Header().Set("Content-Disposition", inlineDisposition(name))
		} else {
			w.Header().Set("Content-Disposition", attachmentDisposition(name))
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, name, st.ModTime(), f)
	})
	authOK := func(r *http.Request) bool {
		tok := r.Header.Get("X-File-Node-Token")
		return tok != "" && hmac.Equal([]byte(tok), []byte(secret))
	}
	mux.HandleFunc("PUT /__internal/file/{storage}", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			fail(w, 403, "forbidden", "无权访问")
			return
		}
		storage := filepath.Base(r.PathValue("storage"))
		if storage == "" || storage == "." || storage == string(filepath.Separator) {
			fail(w, 400, "bad_request", "非法文件名")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 220<<20)
		tmp := filepath.Join(dir, "."+storage+".tmp-"+strconv.FormatInt(time.Now().UnixNano(), 10))
		out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			fail(w, 500, "server_error", "写入文件失败")
			return
		}
		n, err := io.Copy(out, r.Body)
		cerr := out.Close()
		if err != nil || cerr != nil {
			_ = os.Remove(tmp)
			fail(w, 500, "server_error", "保存文件失败")
			return
		}
		if err := os.Rename(tmp, filepath.Join(dir, storage)); err != nil {
			_ = os.Remove(tmp)
			fail(w, 500, "server_error", "保存文件失败")
			return
		}
		_ = os.Chmod(filepath.Join(dir, storage), 0o644)
		ok(w, map[string]any{"message": "ok", "size": n})
	})
	mux.HandleFunc("DELETE /__internal/file/{storage}", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			fail(w, 403, "forbidden", "无权访问")
			return
		}
		storage := filepath.Base(r.PathValue("storage"))
		if storage == "" || storage == "." || storage == string(filepath.Separator) {
			fail(w, 400, "bad_request", "非法文件名")
			return
		}
		_ = os.Remove(filepath.Join(dir, storage))
		ok(w, map[string]any{"message": "ok"})
	})
	mux.HandleFunc("PUT /__internal/hotfix/{app}/{name}", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			fail(w, 403, "forbidden", "无权访问")
			return
		}
		app := normalizeHotfixAppID(r.PathValue("app"))
		name := filepath.Base(r.PathValue("name"))
		if app == "" || !hotfixAppIDRe.MatchString(app) || (name != "script.lc" && name != "manifest.txt" && name != "manifest.sig") {
			fail(w, 400, "bad_request", "非法热更文件")
			return
		}
		targetDir := hotfixDir
		if app != "default" {
			targetDir = filepath.Join(hotfixDir, app)
		}
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			fail(w, 500, "server_error", "创建热更目录失败")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
		tmp := filepath.Join(targetDir, "."+name+".tmp-"+strconv.FormatInt(time.Now().UnixNano(), 10))
		out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			fail(w, 500, "server_error", "写入热更文件失败")
			return
		}
		n, err := io.Copy(out, r.Body)
		cerr := out.Close()
		if err != nil || cerr != nil {
			_ = os.Remove(tmp)
			fail(w, 500, "server_error", "保存热更文件失败")
			return
		}
		if err := os.Rename(tmp, filepath.Join(targetDir, name)); err != nil {
			_ = os.Remove(tmp)
			fail(w, 500, "server_error", "保存热更文件失败")
			return
		}
		_ = os.Chmod(filepath.Join(targetDir, name), 0o644)
		ok(w, map[string]any{"message": "ok", "size": n})
	})
	mux.HandleFunc("PUT /__internal/hotfix_archive/{storage}", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			fail(w, 403, "forbidden", "无权访问")
			return
		}
		storage := filepath.Base(r.PathValue("storage"))
		if storage == "" || storage == "." || storage == string(filepath.Separator) {
			fail(w, 400, "bad_request", "非法文件名")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
		tmp := filepath.Join(hotfixArchiveDir, "."+storage+".tmp-"+strconv.FormatInt(time.Now().UnixNano(), 10))
		out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			fail(w, 500, "server_error", "写入热更归档失败")
			return
		}
		n, err := io.Copy(out, r.Body)
		cerr := out.Close()
		if err != nil || cerr != nil {
			_ = os.Remove(tmp)
			fail(w, 500, "server_error", "保存热更归档失败")
			return
		}
		if err := os.Rename(tmp, filepath.Join(hotfixArchiveDir, storage)); err != nil {
			_ = os.Remove(tmp)
			fail(w, 500, "server_error", "保存热更归档失败")
			return
		}
		_ = os.Chmod(filepath.Join(hotfixArchiveDir, storage), 0o644)
		ok(w, map[string]any{"message": "ok", "size": n})
	})
	mux.HandleFunc("DELETE /__internal/hotfix_archive/{storage}", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			fail(w, 403, "forbidden", "无权访问")
			return
		}
		storage := filepath.Base(r.PathValue("storage"))
		if storage == "" || storage == "." || storage == string(filepath.Separator) {
			fail(w, 400, "bad_request", "非法文件名")
			return
		}
		_ = os.Remove(filepath.Join(hotfixArchiveDir, storage))
		ok(w, map[string]any{"message": "ok"})
	})
	mux.HandleFunc("GET /upload", renderDirectUploadPage)
	mux.HandleFunc("POST /upload", handleDirectUploadPost)
	mux.HandleFunc("GET /__internal/health", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			fail(w, 403, "forbidden", "无权访问")
			return
		}
		ok(w, map[string]any{"ok": true, "dir": dir})
	})
	srv := &http.Server{
		Addr:              listen,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Minute,
		WriteTimeout:      30 * time.Minute,
		IdleTimeout:       90 * time.Second,
	}
	log.Printf("file node listening on %s (dir=%s)", listen, dir)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("file node listen failed: %v", err)
	}
}
