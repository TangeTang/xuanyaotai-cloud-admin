package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	qrcode "github.com/skip2/go-qrcode"
)

type Actor struct {
	Name           string
	Role           string
	Via            string
	SupportName    string
	SupportEnabled bool
	TOTPEnabled    bool
}

type AdminRec struct {
	ID             int64
	Username       string
	PasswordHash   string
	Salt           string
	Iters          int
	Role           string
	TOTPSecret     string
	TOTPEnabled    bool
	Disabled       bool
	LastLoginAt    int64
	CreatedAt      int64
	SupportName    string
	SupportEnabled bool
}

func (s *Server) findAdminByUsername(ctx context.Context, username string) (*AdminRec, error) {
	a := &AdminRec{}
	err := s.db.QueryRow(ctx, `SELECT id,username,password_hash,salt,iters,role,totp_secret,totp_enabled,disabled,last_login_at,created_at,COALESCE(support_name,''),COALESCE(support_enabled,TRUE)
		FROM admins WHERE username=$1`, username).Scan(&a.ID, &a.Username, &a.PasswordHash, &a.Salt, &a.Iters, &a.Role,
		&a.TOTPSecret, &a.TOTPEnabled, &a.Disabled, &a.LastLoginAt, &a.CreatedAt, &a.SupportName, &a.SupportEnabled)
	if err != nil {
		return nil, err
	}
	return a, nil
}

func adminPublic(a *AdminRec) map[string]any {
	return map[string]any{
		"id": a.ID, "username": a.Username, "role": a.Role, "totp_enabled": a.TOTPEnabled,
		"disabled": a.Disabled, "last_login_at": a.LastLoginAt, "created_at": a.CreatedAt,
		"support_name": a.SupportName, "support_enabled": a.SupportEnabled,
	}
}

func requestTokens(r *http.Request) []string {
	var toks []string
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); auth != "" {
		if len(auth) > 7 && strings.EqualFold(auth[:7], "bearer ") {
			toks = append(toks, strings.TrimSpace(auth[7:]))
		} else {
			toks = append(toks, auth)
		}
	}
	if x := strings.TrimSpace(r.Header.Get("X-Admin-Token")); x != "" {
		toks = append(toks, x)
	}
	if x := strings.TrimSpace(r.Header.Get("X-API-Key")); x != "" {
		toks = append(toks, x)
	}
	if q := strings.TrimSpace(r.URL.Query().Get("token")); q != "" {
		toks = append(toks, q)
	}
	return toks
}

func (s *Server) authenticate(r *http.Request) *Actor {
	ctx := r.Context()
	for _, tok := range requestTokens(r) {
		if tok == "" {
			continue
		}
		if s.adminToken != "" && safeEqual(tok, s.adminToken) {
			// The legacy admin token is only honoured on the old /admin/<action> API
			// used by the CLI; it must never grant owner access to /api/v1/*.
			if !strings.HasPrefix(r.URL.Path, "/admin/") {
				continue
			}
			return &Actor{Name: s.legacyUser, Role: "owner", Via: "admin_token", SupportEnabled: true}
		}
		if strings.HasPrefix(tok, "qk_") {
			sum := sha256.Sum256([]byte(tok))
			var name, role string
			var id int64
			var lastUsed int64
			err := s.db.QueryRow(ctx, `SELECT id,name,role,last_used_at FROM api_keys WHERE key_hash=$1 AND revoked=FALSE`,
				hex.EncodeToString(sum[:])).Scan(&id, &name, &role, &lastUsed)
			if err == nil {
				if nowUnix()-lastUsed > 60 {
					_, _ = s.db.Exec(ctx, `UPDATE api_keys SET last_used_at=$1 WHERE id=$2`, nowUnix(), id)
				}
				return &Actor{Name: "apikey:" + name, Role: role, Via: "api_key"}
			}
			continue
		}
		var username, role, supportName string
		var supportEnabled, totpEnabled bool
		err := s.db.QueryRow(ctx, `SELECT a.username,a.role,COALESCE(a.support_name,''),COALESCE(a.support_enabled,TRUE),COALESCE(a.totp_enabled,FALSE) FROM sessions s JOIN admins a ON a.username=s.username
			WHERE s.token=$1 AND s.expires_at>$2 AND a.disabled=FALSE`, tok, nowUnix()).Scan(&username, &role, &supportName, &supportEnabled, &totpEnabled)
		if err == nil {
			return &Actor{Name: username, Role: role, Via: "session", SupportName: supportName, SupportEnabled: supportEnabled, TOTPEnabled: totpEnabled}
		}
	}
	return nil
}

func hasPerm(role, need string) bool {
	switch need {
	case "read":
		return role == "viewer" || role == "operator" || role == "admin" || role == "owner"
	case "card", "ops":
		return role == "operator" || role == "admin" || role == "owner"
	case "config":
		return role == "admin" || role == "owner"
	case "user", "settings":
		return role == "owner"
	}
	return false
}

func (s *Server) authAdmin(w http.ResponseWriter, r *http.Request, need string) *Actor {
	actor := s.authenticate(r)
	if actor == nil {
		fail(w, 401, "unauthorized", "登录已失效，请重新登录")
		return nil
	}
	if !hasPerm(actor.Role, need) {
		fail(w, 403, "forbidden", "无权限执行此操作")
		return nil
	}
	if actor.Via == "session" && (actor.Role == "owner" || actor.Role == "admin") && !actor.TOTPEnabled {
		path := r.URL.Path
		sensitive := need == "user" || need == "settings" || strings.Contains(path, "/apikeys")
		if sensitive {
			fail(w, 403, "totp_setup_required", "为保障后台安全，请先在右上角账号菜单开启两步验证（TOTP）后再操作")
			return nil
		}
	}
	return actor
}

// clientLimit applies an IP based sliding-window limit. It writes a 429 response when denied.
func (s *Server) clientLimit(w http.ResponseWriter, r *http.Request, bucket string, limit int, window time.Duration) bool {
	key := bucket + "|" + clientIP(r)
	allowed, retry := s.rl.Allow(key, limit, window)
	if allowed {
		return true
	}
	w.Header().Set("Retry-After", itoa(retry))
	fail(w, 429, "rate_limited", "请求过于频繁，请稍后再试")
	return false
}

func itoa(v int) string {
	if v <= 0 {
		return "1"
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

func (s *Server) addLog(ctx context.Context, appID, action, cardKey, device, ip, detail, actor string) {
	if appID == "" {
		appID = "default"
	}
	if len(cardKey) > 64 {
		cardKey = cardKey[:64]
	}
	_, _ = s.db.Exec(ctx, `INSERT INTO logs(ts,app_id,action,card_key,device,ip,detail,actor) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
		nowUnix(), appID, action, cardKey, device, ip, detail, actor)
}

// ---------- auth HTTP handlers ----------

func validateAdminPassword(username, pw string) string {
	if len(pw) < 10 {
		return "密码至少 10 位"
	}
	if len(pw) > 128 {
		return "密码过长（最多 128 位）"
	}
	low := strings.ToLower(strings.TrimSpace(pw))
	if low == strings.ToLower(strings.TrimSpace(username)) {
		return "密码不能与用户名相同"
	}
	hasLetter, hasDigit, hasSymbol := false, false, false
	for _, ch := range pw {
		switch {
		case ch >= '0' && ch <= '9':
			hasDigit = true
		case (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z'):
			hasLetter = true
		case ch > ' ' && ch < 127:
			hasSymbol = true
		}
	}
	classes := 0
	if hasLetter {
		classes++
	}
	if hasDigit {
		classes++
	}
	if hasSymbol {
		classes++
	}
	if classes < 2 {
		return "密码需包含字母、数字、符号中的至少两类"
	}
	weak := map[string]bool{
		"12345678": true, "123456789": true, "1234567890": true, "password": true, "password1": true,
		"password123": true, "admin123": true, "admin1234": true, "admin12345": true, "admin123456": true,
		"qwe12345": true, "qwe123456": true, "11111111": true, "88888888": true, "abc12345": true,
		"a1234567": true, "a12345678": true, "iloveyou": true, "woaini1314": true, "qizhi123456": true,
		"huhu123456": true, "admin888": true, "123123123": true,
	}
	if weak[low] {
		return "密码过于简单，请使用 10 位以上且包含字母、数字或符号的强密码"
	}
	return ""
}

// noteLoginBlocked records an audit log and raises a risk alert when an IP or
// account is locked after repeated admin login failures.
func (s *Server) noteLoginBlocked(ctx context.Context, ip, username string, recentCount, lockSec int) {
	if recentCount <= 0 {
		recentCount = loginFailLimit
	}
	lockText := fmt.Sprintf("%d 秒", lockSec)
	if lockSec >= 60 {
		lockText = fmt.Sprintf("%d 分钟", lockSec/60)
	}
	detail := fmt.Sprintf("账号 %s 短时间内登录失败 %d 次，已临时锁定 %s；来源 IP：%s", username, recentCount, lockText, ip)
	s.addLog(ctx, "default", "login_blocked", "", "", ip, detail, "")
	if !s.recentAlertExists(ctx, "admin_login_burst", "default", "ip", ip, nowUnix()-120) {
		s.createAlert(ctx, "default", "admin_login_burst", "danger", "后台登录遭暴力尝试", detail, "", "", ip, map[string]any{
			"username": username, "recent_failures": recentCount, "lock_seconds": lockSec,
		})
	}
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ip := clientIP(r)
	if allowed, retry := s.rl.Allow("login_req|"+ip, 30, time.Minute); !allowed {
		w.Header().Set("Retry-After", itoa(retry))
		fail(w, 429, "rate_limited", "请求过于频繁，请稍后再试")
		return
	}
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	username := strings.TrimSpace(m.Str("username"))
	password := m.Str("password")
	totp := strings.TrimSpace(m.Str("totp_code"))
	if username == "" {
		fail(w, 401, "bad_login", "用户名或密码错误")
		return
	}
	if blocked, retry := s.logins.Blocked(ip, username); blocked {
		if retry > 0 {
			w.Header().Set("Retry-After", itoa(retry))
		}
		fail(w, 429, "too_many_attempts", "尝试次数过多，请稍后再试")
		return
	}
	admin, err := s.findAdminByUsername(ctx, username)
	okCred := false
	if err == nil && !admin.Disabled {
		if verifyPasswordHash(password, admin.Salt, admin.PasswordHash, admin.Iters) {
			okCred = true
		} else if username == s.legacyUser && s.adminToken != "" && safeEqual(password, s.adminToken) {
			okCred = true
		}
	}
	if !okCred {
		triggered, lockSec, recentCount := s.logins.Fail(ip, username)
		s.addLog(ctx, "default", "login_fail", "", "", ip, "bad credentials for "+truncate(username, 30), "")
		if triggered {
			s.noteLoginBlocked(ctx, ip, username, recentCount, lockSec)
		}
		fail(w, 401, "bad_login", "用户名或密码错误")
		return
	}
	if admin.TOTPEnabled {
		if totp == "" {
			fail(w, 401, "totp_required", "请输入两步验证码")
			return
		}
		if !verifyTOTP(admin.TOTPSecret, totp) {
			triggered, lockSec, recentCount := s.logins.Fail(ip, username)
			s.addLog(ctx, "default", "login_fail", "", "", ip, "bad totp for "+truncate(username, 30), "")
			if triggered {
				s.noteLoginBlocked(ctx, ip, username, recentCount, lockSec)
			}
			fail(w, 401, "totp_invalid", "两步验证码不正确")
			return
		}
	}
	s.logins.Reset(ip, username)
	now := nowUnix()
	token := randHex(24)
	expires := now + 7*86400
	_, _ = s.db.Exec(ctx, `DELETE FROM sessions WHERE expires_at<$1`, now)
	_, err = s.db.Exec(ctx, `INSERT INTO sessions(token,username,admin_id,created_at,expires_at,ip,ua) VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (token) DO NOTHING`, token, username, admin.ID, now, expires, ip, truncate(r.UserAgent(), 200))
	if err != nil {
		fail(w, 500, "server_error", "登录失败，请稍后重试")
		return
	}
	_, _ = s.db.Exec(ctx, `UPDATE admins SET last_login_at=$1 WHERE id=$2`, now, admin.ID)
	s.addLog(ctx, "default", "login", "", "", ip, "管理员登录", username)
	supportName := s.csEnsureSupportName(ctx, admin)
	ok(w, map[string]any{
		"token": token, "username": username, "support_name": supportName, "support_enabled": admin.SupportEnabled, "expires_at": expires,
		"user": map[string]any{"id": admin.ID, "username": admin.Username, "role": admin.Role, "totp_enabled": admin.TOTPEnabled, "support_name": supportName, "support_enabled": admin.SupportEnabled},
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	for _, tok := range requestTokens(r) {
		if tok == "" || (s.adminToken != "" && safeEqual(tok, s.adminToken)) {
			continue
		}
		_, _ = s.db.Exec(ctx, `DELETE FROM sessions WHERE token=$1`, tok)
	}
	ok(w, nil)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	user := map[string]any{"username": actor.Name, "role": actor.Role, "via": actor.Via, "totp_enabled": false, "support_name": "", "support_enabled": true}
	if a, err := s.findAdminByUsername(r.Context(), actor.Name); err == nil {
		user["id"] = a.ID
		user["username"] = a.Username
		user["role"] = a.Role
		user["totp_enabled"] = a.TOTPEnabled
		user["last_login_at"] = a.LastLoginAt
		user["support_name"] = s.csEnsureSupportName(r.Context(), a)
		user["support_enabled"] = a.SupportEnabled
	} else {
		user["support_name"] = s.csActorSupportName(r.Context(), actor)
	}
	ok(w, map[string]any{"user": user, "server_time": nowUnix(), "app_version": appVersion})
}

func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	oldPw := m.Str("old_password")
	newPw := m.Str("new_password")
	admin, err := s.findAdminByUsername(ctx, actor.Name)
	if err != nil {
		fail(w, 404, "not_found", "账号不存在")
		return
	}
	validOld := verifyPasswordHash(oldPw, admin.Salt, admin.PasswordHash, admin.Iters)
	if !validOld {
		fail(w, 400, "bad_password", "当前密码不正确")
		return
	}
	if msg := validateAdminPassword(actor.Name, newPw); msg != "" {
		fail(w, 400, "weak_password", msg)
		return
	}
	salt := randHex(16)
	hash := hashPassword(newPw, salt, pbkdf2Iters)
	if _, err := s.db.Exec(ctx, `UPDATE admins SET password_hash=$1,salt=$2,iters=$3 WHERE id=$4`, hash, salt, pbkdf2Iters, admin.ID); err != nil {
		fail(w, 500, "server_error", "修改失败，请稍后重试")
		return
	}
	_, _ = s.db.Exec(ctx, `DELETE FROM sessions WHERE username=$1`, admin.Username)
	s.addLog(ctx, "default", "password_change", "", "", clientIP(r), "管理员修改密码", actor.Name)
	ok(w, map[string]any{"message": "密码已修改，请重新登录"})
}

func (s *Server) handle2FASetup(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	ctx := r.Context()
	admin, err := s.findAdminByUsername(ctx, actor.Name)
	if err != nil {
		fail(w, 404, "not_found", "账号不存在")
		return
	}
	if admin.TOTPEnabled {
		fail(w, 400, "already_enabled", "已开启两步验证，请先关闭")
		return
	}
	secret := generateTOTPSecret()
	uri := otpauthURL("QizhiAuth", admin.Username, secret)
	png, err := qrcode.Encode(uri, qrcode.Medium, 220)
	if err != nil {
		fail(w, 500, "server_error", "二维码生成失败")
		return
	}
	if _, err := s.db.Exec(ctx, `UPDATE admins SET totp_secret=$1, totp_enabled=FALSE WHERE id=$2`, secret, admin.ID); err != nil {
		fail(w, 500, "server_error", "保存失败")
		return
	}
	ok(w, map[string]any{
		"secret": secret,
		"otpauth": uri,
		"qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
	})
}

func (s *Server) handle2FAEnable(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, _ := readMap(r)
	admin, err := s.findAdminByUsername(ctx, actor.Name)
	if err != nil {
		fail(w, 404, "not_found", "账号不存在")
		return
	}
	if admin.TOTPSecret == "" {
		fail(w, 400, "not_setup", "请先生成两步验证密钥")
		return
	}
	if !verifyTOTP(admin.TOTPSecret, m.Str("code")) {
		fail(w, 400, "bad_code", "验证码不正确")
		return
	}
	_, _ = s.db.Exec(ctx, `UPDATE admins SET totp_enabled=TRUE WHERE id=$1`, admin.ID)
	s.addLog(ctx, "default", "2fa_enable", "", "", clientIP(r), "开启两步验证", actor.Name)
	ok(w, map[string]any{"message": "两步验证已开启"})
}

func (s *Server) handle2FADisable(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, _ := readMap(r)
	admin, err := s.findAdminByUsername(ctx, actor.Name)
	if err != nil {
		fail(w, 404, "not_found", "账号不存在")
		return
	}
	pw := m.Str("password")
	if !verifyPasswordHash(pw, admin.Salt, admin.PasswordHash, admin.Iters) {
		fail(w, 400, "bad_password", "密码不正确")
		return
	}
	_, _ = s.db.Exec(ctx, `UPDATE admins SET totp_enabled=FALSE, totp_secret='' WHERE id=$1`, admin.ID)
	s.addLog(ctx, "default", "2fa_disable", "", "", clientIP(r), "关闭两步验证", actor.Name)
	ok(w, map[string]any{"message": "两步验证已关闭"})
}

// ---------- users / RBAC ----------

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{2,32}$`)

func validRole(role string) bool {
	return role == "owner" || role == "admin" || role == "operator" || role == "viewer"
}

func (s *Server) apiUsersList(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "user")
	if actor == nil {
		return
	}
	rows, err := s.db.Query(r.Context(), `SELECT id,username,role,totp_enabled,disabled,last_login_at,created_at FROM admins ORDER BY id ASC`)
	if err != nil {
		fail(w, 500, "server_error", "查询失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, last, created int64
		var username, role string
		var totp, disabled bool
		if err := rows.Scan(&id, &username, &role, &totp, &disabled, &last, &created); err != nil {
			continue
		}
		items = append(items, map[string]any{"id": id, "username": username, "role": role, "totp_enabled": totp,
			"disabled": disabled, "last_login_at": last, "created_at": created})
	}
	ok(w, map[string]any{"items": items})
}

func (s *Server) apiUsersSave(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "user")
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
	username := strings.TrimSpace(m.Str("username"))
	role := strings.TrimSpace(m.Str("role"))
	password := m.Str("password")
	disabled := m.Bool("disabled")
	if !validRole(role) {
		fail(w, 400, "bad_role", "角色不合法")
		return
	}
	now := nowUnix()
	if id == 0 {
		if !usernameRe.MatchString(username) {
			fail(w, 400, "bad_username", "用户名需为 2-32 位字母、数字、下划线或点")
			return
		}
		if msg := validateAdminPassword(username, password); msg != "" {
			fail(w, 400, "weak_password", msg)
			return
		}
		salt := randHex(16)
		hash := hashPassword(password, salt, pbkdf2Iters)
		_, err := s.db.Exec(ctx, `INSERT INTO admins(username,password_hash,salt,iters,role,disabled,created_at) VALUES($1,$2,$3,$4,$5,$6,$7)`,
			username, hash, salt, pbkdf2Iters, role, disabled, now)
		if err != nil {
			fail(w, 409, "exists", "用户名已存在")
			return
		}
		s.addLog(ctx, "default", "user_save", "", "", clientIP(r), "新增团队成员 "+username+" ("+role+")", actor.Name)
		ok(w, map[string]any{"message": "成员已创建"})
		return
	}
	var targetName, targetRole string
	err = s.db.QueryRow(ctx, `SELECT username,role FROM admins WHERE id=$1`, id).Scan(&targetName, &targetRole)
	if err != nil {
		fail(w, 404, "not_found", "成员不存在")
		return
	}
	if actor.Via == "session" && targetName == actor.Name {
		if role != targetRole || disabled {
			fail(w, 400, "self_edit", "不能修改自己的角色或停用自己")
			return
		}
	}
	if targetRole == "owner" && (role != "owner" || disabled) {
		var owners int64
		_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM admins WHERE role='owner' AND disabled=FALSE`).Scan(&owners)
		if owners <= 1 {
			fail(w, 400, "last_owner", "至少需要保留一名可用的所有者")
			return
		}
	}
	if password != "" {
		if msg := validateAdminPassword(targetName, password); msg != "" {
			fail(w, 400, "weak_password", msg)
			return
		}
		salt := randHex(16)
		hash := hashPassword(password, salt, pbkdf2Iters)
		_, _ = s.db.Exec(ctx, `UPDATE admins SET role=$1,disabled=$2,password_hash=$3,salt=$4,iters=$5 WHERE id=$6`, role, disabled, hash, salt, pbkdf2Iters, id)
		_, _ = s.db.Exec(ctx, `DELETE FROM sessions WHERE username=$1`, targetName)
	} else {
		_, _ = s.db.Exec(ctx, `UPDATE admins SET role=$1,disabled=$2 WHERE id=$3`, role, disabled, id)
		if disabled {
			_, _ = s.db.Exec(ctx, `DELETE FROM sessions WHERE username=$1`, targetName)
		}
	}
	s.addLog(ctx, "default", "user_save", "", "", clientIP(r), "修改团队成员 "+targetName+" ("+role+")", actor.Name)
	ok(w, map[string]any{"message": "成员已更新"})
}

func (s *Server) apiUsersDelete(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "user")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, _ := readMap(r)
	id := m.Int("id")
	if id <= 0 {
		id = queryInt(r, "id", 0)
	}
	var targetName, role string
	err := s.db.QueryRow(ctx, `SELECT username,role FROM admins WHERE id=$1`, id).Scan(&targetName, &role)
	if err != nil {
		fail(w, 404, "not_found", "成员不存在")
		return
	}
	if targetName == actor.Name {
		fail(w, 400, "self_delete", "不能删除当前登录账号")
		return
	}
	if role == "owner" {
		var owners int64
		_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM admins WHERE role='owner' AND disabled=FALSE`).Scan(&owners)
		if owners <= 1 {
			fail(w, 400, "last_owner", "至少需要保留一名可用的所有者")
			return
		}
	}
	_, _ = s.db.Exec(ctx, `DELETE FROM admins WHERE id=$1`, id)
	_, _ = s.db.Exec(ctx, `DELETE FROM sessions WHERE username=$1`, targetName)
	s.addLog(ctx, "default", "user_delete", "", "", clientIP(r), "删除团队成员 "+targetName, actor.Name)
	ok(w, map[string]any{"message": "成员已删除"})
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

var errNotFound = errors.New("not found")

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }
