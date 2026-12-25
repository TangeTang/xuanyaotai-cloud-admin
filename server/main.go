package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const appVersion = "3.0.0"

type Server struct {
	db         *pgxpool.Pool
	webDir     string
	secret     []byte // legacy HMAC key, ASCII bytes of the stored hex string
	adminToken string
	legacyUser string
	edPriv     ed25519.PrivateKey
	edPub      ed25519.PublicKey
	keyID      string
	rl         *RateLimiter
	logins     *LoginGuard
	httpClient *http.Client
}

func newServer(ctx context.Context, dsn, webDir string) (*Server, error) {
	cfg, err := pgxpool.ParseConfig(dsnWithAppName(dsn))
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 12
	cfg.MinConns = 1
	cfg.MaxConnIdleTime = 5 * time.Minute
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	s := &Server{
		db:         pool,
		webDir:     webDir,
		rl:         NewRateLimiter(),
		logins:     NewLoginGuard(),
		httpClient: &http.Client{Timeout: 6 * time.Second},
	}
	if err := s.ensureSchema(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	if err := s.seedDefaults(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	if err := s.loadRuntime(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	s.seedHotfixFromDisk(ctx)
	return s, nil
}

func (s *Server) loadRuntime(ctx context.Context) error {
	s.secret = []byte(s.getSetting(ctx, "hmac_secret", ""))
	s.adminToken = s.getSetting(ctx, "admin_token", "")
	s.legacyUser = s.getSetting(ctx, "legacy_admin_user", "admin")
	privRaw := s.getSetting(ctx, "lease_ed25519_priv", "")
	seed, err := base64.RawStdEncoding.DecodeString(privRaw)
	if err != nil || len(seed) != ed25519.SeedSize {
		return err
	}
	s.edPriv = ed25519.NewKeyFromSeed(seed)
	s.edPub = s.edPriv.Public().(ed25519.PublicKey)
	h := sha256.Sum256(s.edPub)
	s.keyID = hex.EncodeToString(h[:4])
	return nil
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	// --- client / legacy license API ---
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		ok(w, map[string]any{"service": "card-api"})
	})
	mux.HandleFunc("GET /activate", s.httpActivateLegacy)
	mux.HandleFunc("GET /verify", s.httpVerifyLegacy)
	mux.HandleFunc("POST /api/v1/client/activate", s.httpClientActivate)
	mux.HandleFunc("POST /api/v1/client/verify", s.httpClientVerify)
	mux.HandleFunc("POST /api/v1/client/heartbeat", s.httpClientHeartbeat)
	mux.HandleFunc("POST /api/v1/client/lease", s.httpClientLease)
	mux.HandleFunc("GET /api/v1/client/public-key", s.httpClientPublicKey)
	mux.HandleFunc("GET /api/v1/client/announcements", s.httpClientAnnouncements)
	mux.HandleFunc("GET /api/v1/client/app/update", s.apiClientAppUpdate)
	mux.HandleFunc("POST /api/v1/client/control/poll", s.httpClientControlPoll)
	mux.HandleFunc("POST /api/v1/client/control/ack", s.httpClientControlAck)
	// 对外公开接口统一走 /open/*（nginx 映射到 /api/v1/public/*），以下旧路径仅保留兼容旧客户端
	mux.HandleFunc("GET /api/v1/public/files/{slug}", s.httpPublicFile)
	mux.HandleFunc("GET /api/v1/public/app/update", s.apiClientAppUpdate)
	mux.HandleFunc("GET /api/v1/public/announcements", s.httpClientAnnouncements)
	mux.HandleFunc("GET /api/v1/public/activate", s.httpActivateLegacy)
	mux.HandleFunc("GET /api/v1/public/verify", s.httpVerifyLegacy)
	mux.HandleFunc("POST /api/v1/public/support/start", s.httpSupportStart)
	mux.HandleFunc("POST /api/v1/public/support/message", s.httpSupportSend)
	mux.HandleFunc("GET /api/v1/public/support/poll", s.httpSupportPoll)
	mux.HandleFunc("POST /api/v1/public/support/to-ai", s.httpSupportToAI)
	mux.HandleFunc("POST /api/v1/public/support/upload", s.httpSupportUpload)
	mux.HandleFunc("GET /api/v1/public/support/file/{name}", s.httpSupportFile)
	mux.HandleFunc("GET /api/v1/public/download/{slug}", s.httpDownloadSpaceInfo)
	mux.HandleFunc("POST /api/v1/public/download/{slug}/unlock", s.httpDownloadSpaceUnlock)
	mux.HandleFunc("GET /api/v1/public/download/{slug}/file/{fileSlug}", s.httpDownloadSpaceFile)
	mux.HandleFunc("GET /api/v1/public/download/{slug}/preview/{fileSlug}", s.httpDownloadSpacePreview)

	// --- auth ---
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/v1/auth/me", s.handleMe)
	mux.HandleFunc("POST /api/v1/auth/password", s.handlePassword)
	mux.HandleFunc("POST /api/v1/auth/2fa/setup", s.handle2FASetup)
	mux.HandleFunc("POST /api/v1/auth/2fa/enable", s.handle2FAEnable)
	mux.HandleFunc("POST /api/v1/auth/2fa/disable", s.handle2FADisable)

	// --- admin api ---
	mux.HandleFunc("GET /api/v1/overview", s.apiOverview)
	mux.HandleFunc("GET /api/v1/system", s.apiSystem)
	mux.HandleFunc("GET /api/v1/apps", s.apiAppsList)
	mux.HandleFunc("POST /api/v1/apps/save", s.apiAppSave)
	mux.HandleFunc("POST /api/v1/apps/delete", s.apiAppDelete)
	mux.HandleFunc("GET /api/v1/apps/crypto", s.apiAppCryptoGet)
	mux.HandleFunc("POST /api/v1/apps/crypto/rotate", s.apiAppCryptoRotate)
	mux.HandleFunc("GET /api/v1/plans", s.apiPlansList)
	mux.HandleFunc("POST /api/v1/plans/save", s.apiPlanSave)
	mux.HandleFunc("POST /api/v1/plans/delete", s.apiPlanDelete)
	mux.HandleFunc("GET /api/v1/cards", s.apiCardsList)
	mux.HandleFunc("GET /api/v1/cards/detail", s.apiCardDetail)
	mux.HandleFunc("POST /api/v1/cards/generate", s.apiCardsGenerate)
	mux.HandleFunc("POST /api/v1/cards/import", s.apiCardsImport)
	mux.HandleFunc("POST /api/v1/cards/action", s.apiCardsAction)
	mux.HandleFunc("GET /api/v1/cards/export", s.apiCardsExport)
	mux.HandleFunc("GET /api/v1/batches", s.apiBatchesList)
	mux.HandleFunc("GET /api/v1/devices", s.apiDevicesList)
	mux.HandleFunc("POST /api/v1/devices/action", s.apiDevicesAction)
	mux.HandleFunc("GET /api/v1/logs", s.apiLogsList)
	mux.HandleFunc("GET /api/v1/apikeys", s.apiKeysList)
	mux.HandleFunc("POST /api/v1/apikeys/create", s.apiKeysCreate)
	mux.HandleFunc("POST /api/v1/apikeys/revoke", s.apiKeysRevoke)
	mux.HandleFunc("POST /api/v1/apikeys/delete", s.apiKeysDelete)
	mux.HandleFunc("GET /api/v1/webhooks", s.apiWebhooksList)
	mux.HandleFunc("POST /api/v1/webhooks/save", s.apiWebhooksSave)
	mux.HandleFunc("POST /api/v1/webhooks/delete", s.apiWebhooksDelete)
	mux.HandleFunc("POST /api/v1/webhooks/test", s.apiWebhooksTest)
	mux.HandleFunc("GET /api/v1/webhooks/deliveries", s.apiWebhooksDeliveries)
	mux.HandleFunc("GET /api/v1/announcements", s.apiAnnouncementsList)
	mux.HandleFunc("POST /api/v1/announcements/save", s.apiAnnouncementsSave)
	mux.HandleFunc("POST /api/v1/announcements/delete", s.apiAnnouncementsDelete)
	mux.HandleFunc("GET /api/v1/commands", s.apiCommandsList)
	mux.HandleFunc("POST /api/v1/commands/create", s.apiCommandsCreate)
	mux.HandleFunc("POST /api/v1/commands/cancel", s.apiCommandsCancel)
	mux.HandleFunc("GET /api/v1/users", s.apiUsersList)
	mux.HandleFunc("POST /api/v1/users/save", s.apiUsersSave)
	mux.HandleFunc("POST /api/v1/users/delete", s.apiUsersDelete)
	mux.HandleFunc("GET /api/v1/settings", s.apiSettingsGet)
	mux.HandleFunc("POST /api/v1/settings/save", s.apiSettingsSave)

	// --- file library / app releases / hotfix ---
	mux.HandleFunc("GET /api/v1/files", s.apiFilesList)
	mux.HandleFunc("POST /api/v1/files/upload", s.apiFileUpload)
	mux.HandleFunc("POST /api/v1/files/upload-ticket", s.apiFileUploadTicket)
	mux.HandleFunc("POST /api/v1/internal/file-register", s.apiInternalFileRegister)
	mux.HandleFunc("POST /api/v1/files/update", s.apiFileUpdate)
	mux.HandleFunc("GET /api/v1/files/content", s.apiFileContentGet)
	mux.HandleFunc("POST /api/v1/files/content/save", s.apiFileContentSave)
	mux.HandleFunc("POST /api/v1/files/delete", s.apiFileDelete)
	mux.HandleFunc("GET /api/v1/releases", s.apiReleasesList)
	mux.HandleFunc("POST /api/v1/releases/upload", s.apiReleaseUpload)
	mux.HandleFunc("POST /api/v1/releases/save", s.apiReleaseSave)
	mux.HandleFunc("POST /api/v1/releases/delete", s.apiReleaseDelete)
	mux.HandleFunc("POST /api/v1/releases/rollback", s.apiReleaseRollback)
	mux.HandleFunc("GET /api/v1/hotfix", s.apiHotfixList)
	mux.HandleFunc("POST /api/v1/hotfix/upload", s.apiHotfixUpload)
	mux.HandleFunc("POST /api/v1/hotfix/activate", s.apiHotfixActivate)
	mux.HandleFunc("POST /api/v1/hotfix/delete", s.apiHotfixDelete)
	mux.HandleFunc("POST /api/v1/hotfix/import_current", s.apiHotfixImportCurrent)
	// --- risk & analytics ---
	mux.HandleFunc("GET /api/v1/risk", s.apiRiskGet)
	mux.HandleFunc("POST /api/v1/risk/settings/save", s.apiRiskSettingsSave)
	mux.HandleFunc("POST /api/v1/risk/test", s.apiRiskTest)
	mux.HandleFunc("POST /api/v1/risk/alerts/action", s.apiRiskAlertAction)
	mux.HandleFunc("GET /api/v1/analytics", s.apiAnalytics)
	mux.HandleFunc("GET /api/v1/downloads", s.apiDownloadSpacesList)
	mux.HandleFunc("POST /api/v1/downloads/save", s.apiDownloadSpaceSave)
	mux.HandleFunc("POST /api/v1/downloads/delete", s.apiDownloadSpaceDelete)
	mux.HandleFunc("GET /download", s.serveDownloadPage)
	mux.HandleFunc("GET /download/{slug}", s.serveDownloadPage)

	// --- customer service (public) ---
	mux.HandleFunc("GET /support", s.serveSupportPage)
	mux.HandleFunc("GET /support/widget.js", s.serveSupportWidget)
	mux.HandleFunc("POST /api/v1/support/start", s.httpSupportStart)
	mux.HandleFunc("POST /api/v1/support/message", s.httpSupportSend)
	mux.HandleFunc("GET /api/v1/support/poll", s.httpSupportPoll)
	mux.HandleFunc("POST /api/v1/support/to-ai", s.httpSupportToAI)
	mux.HandleFunc("POST /api/v1/support/upload", s.httpSupportUpload)
	mux.HandleFunc("GET /api/v1/support/file/{name}", s.httpSupportFile)

	// --- customer service (admin) ---
	mux.HandleFunc("GET /api/v1/support/conversations", s.apiSupportConversations)
	mux.HandleFunc("GET /api/v1/support/conversation", s.apiSupportConversation)
	mux.HandleFunc("POST /api/v1/support/reply", s.apiSupportReply)
	mux.HandleFunc("POST /api/v1/support/reply_upload", s.apiSupportReplyUpload)
	mux.HandleFunc("POST /api/v1/support/assign", s.apiSupportAssign)
	mux.HandleFunc("POST /api/v1/support/action", s.apiSupportAction)
	mux.HandleFunc("POST /api/v1/support/transfer", s.apiSupportTransfer)
	mux.HandleFunc("POST /api/v1/support/conversation/to_kb", s.apiSupportConversationToKB)
	mux.HandleFunc("GET /api/v1/support/staff", s.apiSupportStaffList)
	mux.HandleFunc("POST /api/v1/support/staff/save", s.apiSupportStaffSave)
	mux.HandleFunc("GET /api/v1/support/staff/options", s.apiSupportStaffOptions)
	mux.HandleFunc("GET /api/v1/support/kb", s.apiSupportKBList)
	mux.HandleFunc("POST /api/v1/support/kb/save", s.apiSupportKBSave)
	mux.HandleFunc("POST /api/v1/support/kb/delete", s.apiSupportKBDelete)
	mux.HandleFunc("POST /api/v1/support/kb/import_url", s.apiSupportKBImportURL)
	mux.HandleFunc("POST /api/v1/support/kb/upload", s.apiSupportKBUpload)
	mux.HandleFunc("POST /api/v1/support/kb/sync_announcements", s.apiSupportKBSyncAnnouncements)
	mux.HandleFunc("POST /api/v1/support/kb/reindex", s.apiSupportKBReindex)
	mux.HandleFunc("GET /api/v1/support/settings", s.apiSupportSettingsGet)
	mux.HandleFunc("POST /api/v1/support/settings/save", s.apiSupportSettingsSave)
	mux.HandleFunc("POST /api/v1/support/test_llm", s.apiSupportTestLLM)
	mux.HandleFunc("POST /api/v1/support/my-name", s.apiSupportMyName)

	// --- admin SPA + legacy admin API ---
	mux.HandleFunc("GET /admin", s.serveAdminPage)
	mux.HandleFunc("GET /admin/{path...}", s.serveAdminPath)

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fail(w, 404, "not_found", "接口不存在")
	})

	return s.withMiddleware(mux)
}

const adminCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"

// corsOriginAllowed only allows same-host origins (or extra origins configured
// through QIZHI_CORS_ORIGINS, comma separated). Wildcard CORS is intentionally
// not used so random websites cannot call the admin API from a browser.
func corsOriginAllowed(origin, host string) bool {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, host) {
		return true
	}
	for _, o := range strings.Split(os.Getenv("QIZHI_CORS_ORIGINS"), ",") {
		o = strings.TrimSpace(o)
		if o != "" && strings.EqualFold(o, origin) {
			return true
		}
	}
	return false
}

func (s *Server) withMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[panic] %s %s: %v", r.Method, r.URL.Path, rec)
				fail(w, 500, "server_error", "服务处理异常，请稍后重试")
			}
		}()
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && corsOriginAllowed(origin, r.Host) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-API-Key, X-Admin-Token")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		timeout := 20 * time.Second
		if r.Method == http.MethodPost && (strings.Contains(r.URL.Path, "/files/upload") || strings.Contains(r.URL.Path, "/releases/upload") || strings.Contains(r.URL.Path, "/hotfix/upload")) {
			timeout = 5 * time.Minute
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/public/files/") {
			timeout = 10 * time.Minute
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

var legacyAdminActions = map[string]bool{
	"login": true, "logout": true, "password": true, "stats": true, "plans": true,
	"plan_save": true, "plan_delete": true, "gen": true, "list": true, "revoke": true,
	"enable": true, "reset": true, "renew": true, "delete": true, "batches": true,
	"logs": true, "export": true,
}

func (s *Server) serveAdminPage(w http.ResponseWriter, r *http.Request) {
	page := filepath.Join(s.webDir, "index.html")
	body, err := os.ReadFile(page)
	if err != nil {
		fail(w, 404, "not_found", "管理页面缺失，请先构建前端")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", adminCSP)
	w.WriteHeader(200)
	_, _ = w.Write(body)
}

func (s *Server) serveAdminPath(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.PathValue("path"), "/")
	if p == "" || p == "index.html" {
		s.serveAdminPage(w, r)
		return
	}
	if strings.HasPrefix(p, "assets/") || strings.HasSuffix(p, ".ico") || strings.HasSuffix(p, ".svg") || strings.HasSuffix(p, ".png") {
		if strings.Contains(p, "..") {
			fail(w, 400, "bad_path", "非法路径")
			return
		}
		full := filepath.Join(s.webDir, filepath.FromSlash(p))
		body, err := os.ReadFile(full)
		if err != nil {
			fail(w, 404, "not_found", "资源不存在")
			return
		}
		ct := "application/octet-stream"
		switch {
		case strings.HasSuffix(p, ".js"):
			ct = "application/javascript; charset=utf-8"
		case strings.HasSuffix(p, ".css"):
			ct = "text/css; charset=utf-8"
		case strings.HasSuffix(p, ".svg"):
			ct = "image/svg+xml"
		case strings.HasSuffix(p, ".png"):
			ct = "image/png"
		case strings.HasSuffix(p, ".ico"):
			ct = "image/x-icon"
		case strings.HasSuffix(p, ".woff2"):
			ct = "font/woff2"
		}
		w.Header().Set("Content-Type", ct)
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-store")
		}
		w.WriteHeader(200)
		_, _ = w.Write(body)
		return
	}
	action := strings.Trim(p, "/")
	if legacyAdminActions[action] {
		s.handleLegacyAdmin(w, r, action)
		return
	}
	s.serveAdminPage(w, r)
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("[qizhi] ")

	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		runMigrate(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "filenode" {
		runFileNode()
		return
	}

	listen := os.Getenv("QIZHI_LISTEN")
	if listen == "" {
		listen = "127.0.0.1:8791"
	}
	dsn := os.Getenv("QIZHI_DSN")
	if dsn == "" {
		log.Fatal("QIZHI_DSN is required")
	}
	webDir := os.Getenv("QIZHI_WEB_DIR")
	if webDir == "" {
		webDir = "/opt/qizhi-cards/web"
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	s, err := newServer(ctx, dsn, webDir)
	if err != nil {
		log.Fatalf("init failed: %v", err)
	}
	defer s.db.Close()

	go s.webhookWorker(ctx)
	go s.maintenanceWorker(ctx)
	go s.fileNodeSyncWorker(ctx)

	srv := &http.Server{
		Addr:              listen,
		Handler:           s.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       5 * time.Minute,
		WriteTimeout:      10 * time.Minute,
		IdleTimeout:       90 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	log.Printf("qizhi-cards %s listening on %s (web=%s, lease_key=%s)", appVersion, listen, webDir, s.keyID)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("listen failed: %v", err)
	}
}
