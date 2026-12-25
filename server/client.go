package main

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Card struct {
	ID           int64
	NKey         string
	KeyFmt       string
	AppID        string
	Days         int64
	PlanID       int64
	PlanName     string
	BatchNo      string
	Note         string
	CreatedAt    int64
	BoundDevice  string
	DeviceName   string
	ActivatedAt  int64
	ExpireAt     int64
	Revoked      bool
	LastVerifyAt  int64
	LastIP        string
	MaxDevices    int
	MaxConcurrent int
	DeviceCount   int64
}

type rowScanner interface {
	Scan(dest ...any) error
}

const cardCols = `id,nkey,key_fmt,app_id,days,plan_id,plan_name,batch_no,note,created_at,bound_device,device_name,activated_at,expire_at,revoked,last_verify_at,last_ip,max_devices,max_concurrent,(SELECT COUNT(*) FROM card_devices cd WHERE cd.nkey=cards.nkey) AS device_count`

func scanCard(sc rowScanner) (*Card, error) {
	c := &Card{}
	var revoked int
	err := sc.Scan(&c.ID, &c.NKey, &c.KeyFmt, &c.AppID, &c.Days, &c.PlanID, &c.PlanName, &c.BatchNo, &c.Note,
		&c.CreatedAt, &c.BoundDevice, &c.DeviceName, &c.ActivatedAt, &c.ExpireAt, &revoked, &c.LastVerifyAt, &c.LastIP,
		&c.MaxDevices, &c.MaxConcurrent, &c.DeviceCount)
	if err != nil {
		return nil, err
	}
	c.Revoked = revoked != 0
	if c.MaxDevices <= 0 {
		c.MaxDevices = 1
	}
	return c, nil
}

func (c *Card) public(now int64) map[string]any {
	status, expired := cardStatusOf(c.Revoked, c.BoundDevice, c.ExpireAt, now)
	return map[string]any{
		"id": c.ID, "key": c.KeyFmt, "key_fmt": c.KeyFmt, "app_id": c.AppID, "days": c.Days,
		"plan_id": c.PlanID, "plan_name": c.PlanName, "batch_no": c.BatchNo, "note": c.Note,
		"created_at": c.CreatedAt, "activated_at": c.ActivatedAt, "expire_at": c.ExpireAt,
		"bound_device": c.BoundDevice, "device_name": c.DeviceName, "revoked": c.Revoked,
		"expired": expired, "status": status, "last_verify_at": c.LastVerifyAt, "last_ip": c.LastIP,
		"max_devices": c.MaxDevices, "max_concurrent": c.MaxConcurrent, "device_count": c.DeviceCount,
	}
}

func (s *Server) findCard(ctx context.Context, raw string) (*Card, error) {
	nk := normKey(raw)
	if nk == "" {
		return nil, errNotFound
	}
	c, err := scanCard(s.db.QueryRow(ctx, `SELECT `+cardCols+` FROM cards WHERE nkey=$1`, nk))
	if err == nil {
		return c, nil
	}
	if !isNoRows(err) {
		return nil, err
	}
	up := strings.ToUpper(nk)
	if up != nk {
		c2, err2 := scanCard(s.db.QueryRow(ctx, `SELECT `+cardCols+` FROM cards WHERE nkey=$1`, up))
		if err2 == nil {
			return c2, nil
		}
		if !isNoRows(err2) {
			return nil, err2
		}
	}
	return nil, errNotFound
}

func (s *Server) isDeviceBlocked(ctx context.Context, appID, device string) bool {
	if device == "" {
		return false
	}
	var one int
	now := nowUnix()
	err := s.db.QueryRow(ctx, `SELECT 1 FROM device_blocks WHERE app_id=$1 AND device=$2 AND (expires_at=0 OR expires_at>$3)`, appID, device, now).Scan(&one)
	return err == nil
}

func (s *Server) touchDevice(ctx context.Context, appID, device, cardNKey, name, model, osName, version, ip string, now int64) {
	if device == "" || device == "unknown-device" {
		return
	}
	_, _ = s.db.Exec(ctx, `INSERT INTO devices(app_id,device,card_nkey,name,model,os,version,first_ip,last_ip,first_seen,last_seen,verify_count)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$8,$9,$9,1)
		ON CONFLICT (app_id,device) DO UPDATE SET
		  card_nkey=EXCLUDED.card_nkey,
		  name=CASE WHEN EXCLUDED.name<>'' THEN EXCLUDED.name ELSE devices.name END,
		  model=CASE WHEN EXCLUDED.model<>'' THEN EXCLUDED.model ELSE devices.model END,
		  os=CASE WHEN EXCLUDED.os<>'' THEN EXCLUDED.os ELSE devices.os END,
		  version=CASE WHEN EXCLUDED.version<>'' THEN EXCLUDED.version ELSE devices.version END,
		  last_ip=EXCLUDED.last_ip, last_seen=EXCLUDED.last_seen, verify_count=devices.verify_count+1`,
		appID, device, cardNKey, name, model, osName, version, ip, now)
}

func (s *Server) settingInt(ctx context.Context, k string, def int) int {
	raw := strings.TrimSpace(s.getSetting(ctx, k, ""))
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return v
}

type clientReq struct {
	AppID      string
	Key        string
	Device     string
	DeviceName string
	Model      string
	OS         string
	Version    string
	Token      string
	IP         string
}

func reqFromMap(m M, r *http.Request) clientReq {
	devName := m.Str("device_name")
	if devName == "" {
		devName = m.Str("name")
	}
	return clientReq{
		AppID: strings.TrimSpace(m.Str("app_id")), Key: m.Str("key"), Device: strings.TrimSpace(m.Str("device")),
		DeviceName: devName, Model: m.Str("model"), OS: m.Str("os"), Version: m.Str("version"),
		Token: strings.TrimSpace(m.Str("token")), IP: clientIP(r),
	}
}

func bizFail(code, msg string) map[string]any {
	return map[string]any{"ok": false, "code": code, "message": msg}
}

func (s *Server) doActivate(ctx context.Context, req clientReq) (map[string]any, int) {
	now := nowUnix()
	card, err := s.findCard(ctx, req.Key)
	if err != nil {
		s.addLog(ctx, "default", "activate_fail", truncate(req.Key, 24), req.Device, req.IP, "invalid", "")
		s.onClientFailure(ctx, req.AppID, truncate(req.Key, 24), req.Device, req.IP, "invalid")
		return bizFail("invalid", "授权码无效"), 200
	}
	if req.AppID != "" && req.AppID != card.AppID {
		s.addLog(ctx, card.AppID, "activate_fail", card.KeyFmt, req.Device, req.IP, "app mismatch", "")
		return bizFail("invalid", "授权码无效"), 200
	}
	if s.isDeviceBlocked(ctx, card.AppID, req.Device) {
		s.addLog(ctx, card.AppID, "activate_fail", card.KeyFmt, req.Device, req.IP, "device blocked", "")
		return bizFail("blocked", "该设备已被限制使用，请联系管理员"), 200
	}
	if card.Revoked {
		s.addLog(ctx, card.AppID, "activate_fail", card.KeyFmt, req.Device, req.IP, "revoked", "")
		return bizFail("revoked", "授权码已被停用"), 200
	}
	if card.ExpireAt > 0 && now > card.ExpireAt {
		s.addLog(ctx, card.AppID, "activate_fail", card.KeyFmt, req.Device, req.IP, "expired", "")
		return bizFail("expired", "授权码已过期"), 200
	}
	if req.Device == "" {
		return bizFail("invalid", "设备信息异常，请重试"), 200
	}
	maxDev := card.MaxDevices
	if maxDev <= 0 {
		maxDev = 1
	}
	if card.BoundDevice != "" {
		s.backfillCardDevice(ctx, card)
	}
	alreadyBound := card.BoundDevice == req.Device || s.cardDevicePresent(ctx, card.NKey, req.Device)
	if !alreadyBound && card.BoundDevice != "" {
		cnt := s.cardDeviceCount(ctx, card.NKey)
		if cnt >= int64(maxDev) {
			s.addLog(ctx, card.AppID, "activate_fail", card.KeyFmt, req.Device, req.IP, "device limit reached", "")
			s.onClientFailure(ctx, card.AppID, card.KeyFmt, req.Device, req.IP, "device_limit")
			return bizFail("device_limit", fmt.Sprintf("授权码最多绑定 %d 台设备，如需更换设备请先在后台解绑", maxDev)), 200
		}
	}
	expireAt := card.ExpireAt
	var detail string
	isFirst := card.BoundDevice == ""
	if isFirst {
		if expireAt == 0 {
			if card.Days == 0 {
				expireAt = 0
			} else {
				expireAt = now + card.Days*86400
			}
		}
		_, err = s.db.Exec(ctx, `UPDATE cards SET bound_device=$1, device_name=$2, activated_at=$3, expire_at=$4, last_verify_at=$5, last_ip=$6 WHERE id=$7`,
			req.Device, req.DeviceName, now, expireAt, now, req.IP, card.ID)
		if err != nil {
			return bizFail("server_error", "服务处理异常，请稍后重试"), 500
		}
		detail = "activated"
	} else if alreadyBound {
		if req.DeviceName != "" {
			_, err = s.db.Exec(ctx, `UPDATE cards SET device_name=$1, last_verify_at=$2, last_ip=$3 WHERE id=$4`, req.DeviceName, now, req.IP, card.ID)
		} else {
			_, err = s.db.Exec(ctx, `UPDATE cards SET last_verify_at=$1, last_ip=$2 WHERE id=$3`, now, req.IP, card.ID)
		}
		if err != nil {
			return bizFail("server_error", "服务处理异常，请稍后重试"), 500
		}
		detail = "rebind same device"
	} else {
		_, err = s.db.Exec(ctx, `UPDATE cards SET last_verify_at=$1, last_ip=$2 WHERE id=$3`, now, req.IP, card.ID)
		if err != nil {
			return bizFail("server_error", "服务处理异常，请稍后重试"), 500
		}
		detail = "bind new device"
	}
	boundAt := card.ActivatedAt
	if boundAt == 0 {
		boundAt = now
	}
	if !isFirst && !alreadyBound {
		boundAt = now
	}
	s.upsertCardDevice(ctx, card, req.Device, req.DeviceName, req.Model, req.OS, req.Version, req.IP, boundAt, now)
	s.touchDevice(ctx, card.AppID, req.Device, card.NKey, req.DeviceName, req.Model, req.OS, req.Version, req.IP, now)
	if okConc, _ := s.checkConcurrency(ctx, card, req.Device, now); okConc {
		s.touchCardSession(ctx, card.AppID, card.NKey, req.Device, now)
	}
	s.addLog(ctx, card.AppID, "activate", card.KeyFmt, req.Device, req.IP, detail, "")
	devCount := s.cardDeviceCount(ctx, card.NKey)
	if isFirst {
		card.ExpireAt = expireAt
		card.BoundDevice = req.Device
		card.ActivatedAt = now
		s.emitEvent(ctx, "card.activated", map[string]any{
			"key": card.KeyFmt, "app_id": card.AppID, "plan_name": card.PlanName, "device": req.Device,
			"expire_at": expireAt, "activated_at": now, "ip": req.IP,
		})
	} else if !alreadyBound {
		s.emitEvent(ctx, "card.device_bound", map[string]any{
			"key": card.KeyFmt, "app_id": card.AppID, "device": req.Device, "devices": devCount,
			"max_devices": maxDev, "ip": req.IP,
		})
	}
	token := makeToken(s.secret, card.NKey, req.Device, expireAt)
	msg := "授权成功"
	if !isFirst && !alreadyBound {
		msg = fmt.Sprintf("授权成功（已绑定 %d/%d 台设备）", devCount, maxDev)
	}
	res := map[string]any{
		"ok": true, "key": card.KeyFmt, "token": token, "expire_at": expireAt, "message": msg,
		"app_id": card.AppID, "plan_name": card.PlanName, "days": card.Days, "activated_at": card.ActivatedAt,
		"server_time": now, "lease_ttl_hours": s.settingInt(ctx, "lease_ttl_hours", 72),
		"max_devices": maxDev, "max_concurrent": card.MaxConcurrent, "device_count": devCount,
	}
	s.attachLicenseEnc(ctx, card.AppID, "activate", res, map[string]any{
		"key": card.KeyFmt, "device": req.Device, "token": token, "expire_at": expireAt, "activated_at": card.ActivatedAt,
		"plan_name": card.PlanName, "days": card.Days, "max_devices": maxDev, "max_concurrent": card.MaxConcurrent, "device_count": devCount,
	})
	return res, 200
}

// checkLicense validates key/device/token and returns the card or a failure payload.
func (s *Server) checkLicense(ctx context.Context, req clientReq, logAction string) (*Card, map[string]any) {
	now := nowUnix()
	card, err := s.findCard(ctx, req.Key)
	if err != nil {
		if logAction != "" {
			s.addLog(ctx, "default", logAction, truncate(req.Key, 24), req.Device, req.IP, "invalid", "")
		}
		s.onClientFailure(ctx, req.AppID, truncate(req.Key, 24), req.Device, req.IP, "invalid")
		return nil, bizFail("invalid", "授权已失效，请重新激活")
	}
	if req.AppID != "" && req.AppID != card.AppID {
		if logAction != "" {
			s.addLog(ctx, card.AppID, logAction, card.KeyFmt, req.Device, req.IP, "app mismatch", "")
		}
		return nil, bizFail("invalid", "授权已失效，请重新激活")
	}
	if s.isDeviceBlocked(ctx, card.AppID, req.Device) {
		if logAction != "" {
			s.addLog(ctx, card.AppID, logAction, card.KeyFmt, req.Device, req.IP, "device blocked", "")
		}
		return nil, bizFail("blocked", "该设备已被限制使用，请联系管理员")
	}
	if card.Revoked {
		if logAction != "" {
			s.addLog(ctx, card.AppID, logAction, card.KeyFmt, req.Device, req.IP, "revoked", "")
		}
		return nil, bizFail("revoked", "授权已失效，请重新激活")
	}
	if card.ExpireAt > 0 && now > card.ExpireAt {
		if logAction != "" {
			s.addLog(ctx, card.AppID, logAction, card.KeyFmt, req.Device, req.IP, "expired", "")
		}
		return nil, bizFail("expired", "授权已过期，请重新激活")
	}
	if card.BoundDevice != "" {
		s.backfillCardDevice(ctx, card)
	}
	bound := card.BoundDevice == req.Device || s.cardDevicePresent(ctx, card.NKey, req.Device)
	if card.BoundDevice == "" || !bound {
		if logAction != "" {
			s.addLog(ctx, card.AppID, logAction, card.KeyFmt, req.Device, req.IP, "device mismatch", "")
		}
		s.onClientFailure(ctx, card.AppID, card.KeyFmt, req.Device, req.IP, "device_mismatch")
		return nil, bizFail("bound", "授权已失效，请重新激活")
	}
	expected := makeToken(s.secret, card.NKey, req.Device, card.ExpireAt)
	if req.Token == "" || !safeEqual(req.Token, expected) {
		if logAction != "" {
			s.addLog(ctx, card.AppID, logAction, card.KeyFmt, req.Device, req.IP, "token mismatch", "")
		}
		s.onClientFailure(ctx, card.AppID, card.KeyFmt, req.Device, req.IP, "token_mismatch")
		return nil, bizFail("invalid", "授权已失效，请重新激活")
	}
	if okConc, limit := s.checkConcurrency(ctx, card, req.Device, now); !okConc {
		if logAction != "" {
			s.addLog(ctx, card.AppID, logAction, card.KeyFmt, req.Device, req.IP, "concurrency limit", "")
		}
		s.onClientFailure(ctx, card.AppID, card.KeyFmt, req.Device, req.IP, "concurrency_limit")
		return nil, bizFail("concurrency_limit", fmt.Sprintf("同时在线设备数已达上限（%d 台），请先退出其他设备", limit))
	}
	s.touchCardSession(ctx, card.AppID, card.NKey, req.Device, now)
	return card, nil
}

func (s *Server) doVerify(ctx context.Context, req clientReq, logAction string) (map[string]any, int) {
	card, failPayload := s.checkLicense(ctx, req, logAction)
	if card == nil {
		return failPayload, 200
	}
	now := nowUnix()
	_, _ = s.db.Exec(ctx, `UPDATE cards SET last_verify_at=$1, last_ip=$2 WHERE id=$3`, now, req.IP, card.ID)
	s.touchDevice(ctx, card.AppID, req.Device, card.NKey, req.DeviceName, req.Model, req.OS, req.Version, req.IP, now)
	s.upsertCardDevice(ctx, card, req.Device, req.DeviceName, req.Model, req.OS, req.Version, req.IP, card.ActivatedAt, now)
	if logAction != "" {
		s.addLog(ctx, card.AppID, "verify", card.KeyFmt, req.Device, req.IP, "ok", "")
	}
	res := map[string]any{
		"ok": true, "key": card.KeyFmt, "expire_at": card.ExpireAt, "message": "授权有效",
		"app_id": card.AppID, "plan_name": card.PlanName, "days": card.Days, "server_time": now,
	}
	s.attachLicenseEnc(ctx, card.AppID, "verify", res, map[string]any{
		"key": card.KeyFmt, "device": req.Device, "expire_at": card.ExpireAt, "plan_name": card.PlanName, "days": card.Days,
	})
	return res, 200
}

// ---------- legacy endpoints ----------

func (s *Server) httpActivateLegacy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	limit := s.settingInt(ctx, "rate_limit_activate_per_min", 30)
	if !s.clientLimit(w, r, "activate", limit, time.Minute) {
		return
	}
	req := clientReq{Key: r.URL.Query().Get("key"), Device: strings.TrimSpace(r.URL.Query().Get("device")),
		IP: clientIP(r)}
	res, _ := s.doActivate(ctx, req)
	writeJSON(w, 200, res)
}

func (s *Server) httpVerifyLegacy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	limit := s.settingInt(ctx, "rate_limit_client_per_min", 180)
	if !s.clientLimit(w, r, "verify", limit, time.Minute) {
		return
	}
	req := clientReq{Key: r.URL.Query().Get("key"), Device: strings.TrimSpace(r.URL.Query().Get("device")),
		Token: strings.TrimSpace(r.URL.Query().Get("token")), IP: clientIP(r)}
	res, _ := s.doVerify(ctx, req, "verify_fail")
	writeJSON(w, 200, res)
}

// ---------- v2 client endpoints ----------

func (s *Server) httpClientActivate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	limit := s.settingInt(ctx, "rate_limit_activate_per_min", 30)
	if !s.clientLimit(w, r, "activate", limit, time.Minute) {
		return
	}
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	res, status := s.doActivate(ctx, reqFromMap(m, r))
	writeJSON(w, status, res)
}

func (s *Server) httpClientVerify(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	limit := s.settingInt(ctx, "rate_limit_client_per_min", 180)
	if !s.clientLimit(w, r, "client", limit, time.Minute) {
		return
	}
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	res, status := s.doVerify(ctx, reqFromMap(m, r), "verify_fail")
	writeJSON(w, status, res)
}

func (s *Server) publishedAnnouncements(ctx context.Context, appID string, limit int) []map[string]any {
	if appID == "" {
		appID = "default"
	}
	now := nowUnix()
	rows, err := s.db.Query(ctx, `SELECT id,app_id,title,content,level,pinned,published,starts_at,expires_at,created_at
		FROM announcements WHERE published=TRUE AND (app_id=$1 OR app_id='*')
		AND (starts_at=0 OR starts_at<=$2) AND (expires_at=0 OR expires_at>$2)
		ORDER BY pinned DESC, id DESC LIMIT $3`, appID, now, limit)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, starts, expires, created int64
		var app, title, content, level string
		var pinned, pub bool
		if err := rows.Scan(&id, &app, &title, &content, &level, &pinned, &pub, &starts, &expires, &created); err != nil {
			continue
		}
		items = append(items, map[string]any{"id": id, "app_id": app, "title": title, "content": content,
			"level": level, "pinned": pinned, "starts_at": starts, "expires_at": expires, "created_at": created})
	}
	return items
}

func (s *Server) httpClientAnnouncements(w http.ResponseWriter, r *http.Request) {
	appID := queryStr(r, "app_id")
	if appID == "" {
		appID = "default"
	}
	ok(w, map[string]any{"items": s.publishedAnnouncements(r.Context(), appID, 20), "server_time": nowUnix()})
}

func (s *Server) httpClientHeartbeat(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	limit := s.settingInt(ctx, "rate_limit_client_per_min", 180)
	if !s.clientLimit(w, r, "client", limit, time.Minute) {
		return
	}
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	req := reqFromMap(m, r)
	card, failPayload := s.checkLicense(ctx, req, "verify_fail")
	if card == nil {
		writeJSON(w, 200, failPayload)
		return
	}
	now := nowUnix()
	_, _ = s.db.Exec(ctx, `UPDATE cards SET last_verify_at=$1, last_ip=$2 WHERE id=$3`, now, req.IP, card.ID)
	s.touchDevice(ctx, card.AppID, req.Device, card.NKey, req.DeviceName, req.Model, req.OS, req.Version, req.IP, now)
	s.upsertCardDevice(ctx, card, req.Device, req.DeviceName, req.Model, req.OS, req.Version, req.IP, card.ActivatedAt, now)

	var appName, ver, minVer, dlURL, notice string
	_ = s.db.QueryRow(ctx, `SELECT name,version,min_version,download_url,notice FROM apps WHERE app_id=$1`, card.AppID).
		Scan(&appName, &ver, &minVer, &dlURL, &notice)
	maintenance := s.getSetting(ctx, "maintenance_mode", "0") == "1"
	res := map[string]any{
		"ok": true, "key": card.KeyFmt, "expire_at": card.ExpireAt, "server_time": now,
		"app_id": card.AppID, "plan_name": card.PlanName, "days": card.Days,
		"maintenance": maintenance, "maintenance_message": s.getSetting(ctx, "maintenance_message", ""),
		"config": map[string]any{"app_name": appName, "version": ver, "min_version": minVer,
			"download_url": dlURL, "notice": notice},
		"announcements": s.publishedAnnouncements(ctx, card.AppID, 10),
	}
	s.attachLicenseEnc(ctx, card.AppID, "heartbeat", res, map[string]any{
		"key": card.KeyFmt, "device": req.Device, "expire_at": card.ExpireAt, "plan_name": card.PlanName, "days": card.Days,
	})
	writeJSON(w, 200, res)
}

type LeasePayload struct {
	V              int    `json:"v"`
	Key            string `json:"key"`
	AppID          string `json:"app_id"`
	Device         string `json:"device"`
	Plan           string `json:"plan"`
	IssuedAt       int64  `json:"issued_at"`
	LeaseExpiresAt int64  `json:"lease_expires_at"`
	CardExpiresAt  int64  `json:"card_expires_at"`
	Nonce          string `json:"nonce"`
}

func (s *Server) publicKeyPEM() string {
	der, err := x509.MarshalPKIXPublicKey(s.edPub)
	if err != nil {
		return ""
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

func (s *Server) httpClientPublicKey(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{
		"algorithm": "Ed25519", "key_id": s.keyID,
		"public_key": base64.RawStdEncoding.EncodeToString(s.edPub),
		"public_key_pem": s.publicKeyPEM(),
		"server_time": nowUnix(),
	})
}

func (s *Server) httpClientLease(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	limit := s.settingInt(ctx, "rate_limit_client_per_min", 180)
	if !s.clientLimit(w, r, "client", limit, time.Minute) {
		return
	}
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	req := reqFromMap(m, r)
	card, failPayload := s.checkLicense(ctx, req, "verify_fail")
	if card == nil {
		writeJSON(w, 200, failPayload)
		return
	}
	now := nowUnix()
	ttlHours := int64(s.settingInt(ctx, "lease_ttl_hours", 72))
	if ttlHours <= 0 {
		ttlHours = 72
	}
	if ttlHours > 720 {
		ttlHours = 720
	}
	if reqTTL := m.Int("ttl_hours"); reqTTL > 0 && reqTTL < ttlHours {
		ttlHours = reqTTL
	}
	leaseExp := now + ttlHours*3600
	if card.ExpireAt > 0 && leaseExp > card.ExpireAt {
		leaseExp = card.ExpireAt
	}
	if leaseExp <= now {
		writeJSON(w, 200, bizFail("expired", "授权已过期，请重新激活"))
		return
	}
	payload := LeasePayload{
		V: 1, Key: card.NKey, AppID: card.AppID, Device: req.Device, Plan: card.PlanName,
		IssuedAt: now, LeaseExpiresAt: leaseExp, CardExpiresAt: card.ExpireAt, Nonce: randHex(8),
	}
	payloadBytes, _ := json.Marshal(payload)
	sig := ed25519.Sign(s.edPriv, payloadBytes)
	_, _ = s.db.Exec(ctx, `UPDATE cards SET last_verify_at=$1, last_ip=$2 WHERE id=$3`, now, req.IP, card.ID)
	s.touchDevice(ctx, card.AppID, req.Device, card.NKey, req.DeviceName, req.Model, req.OS, req.Version, req.IP, now)
	s.upsertCardDevice(ctx, card, req.Device, req.DeviceName, req.Model, req.OS, req.Version, req.IP, card.ActivatedAt, now)
	s.addLog(ctx, card.AppID, "lease", card.KeyFmt, req.Device, req.IP, "offline lease "+strconv.FormatInt(ttlHours, 10)+"h", "")
	leaseRes := map[string]any{
		"ok": true, "algorithm": "Ed25519", "key_id": s.keyID,
		"payload": base64.RawURLEncoding.EncodeToString(payloadBytes),
		"signature": base64.RawURLEncoding.EncodeToString(sig),
		"public_key": base64.RawStdEncoding.EncodeToString(s.edPub),
		"public_key_pem": s.publicKeyPEM(),
		"lease_expires_at": leaseExp, "card_expires_at": card.ExpireAt, "server_time": now,
	}
	s.attachLicenseEnc(ctx, card.AppID, "lease", leaseRes, map[string]any{
		"key": card.KeyFmt, "device": req.Device, "plan_name": card.PlanName,
		"lease_expires_at": leaseExp, "card_expires_at": card.ExpireAt,
		"payload": leaseRes["payload"], "signature": leaseRes["signature"], "algorithm": "Ed25519", "key_id": s.keyID,
	})
	writeJSON(w, 200, leaseRes)
}

type remoteCommand struct {
	ID        int64
	Action    string
	Payload   map[string]any
	CreatedAt int64
}

func (s *Server) pendingCommands(ctx context.Context, appID, device string) []remoteCommand {
	now := nowUnix()
	rows, err := s.db.Query(ctx, `SELECT c.id,c.action,c.payload,c.created_at FROM commands c
		WHERE c.app_id=$1 AND c.status IN ('pending','active') AND (c.device=$2 OR c.device='*')
		AND c.created_at > $3
		AND NOT EXISTS (SELECT 1 FROM command_receipts r WHERE r.command_id=c.id AND r.device=$2)
		ORDER BY c.id ASC LIMIT 20`, appID, device, now-7*86400)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []remoteCommand
	for rows.Next() {
		var id, created int64
		var action, payload string
		if err := rows.Scan(&id, &action, &payload, &created); err != nil {
			continue
		}
		pm := map[string]any{}
		_ = json.Unmarshal([]byte(payload), &pm)
		out = append(out, remoteCommand{ID: id, Action: action, Payload: pm, CreatedAt: created})
	}
	return out
}

func (s *Server) httpClientControlPoll(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	limit := s.settingInt(ctx, "rate_limit_client_per_min", 180)
	if !s.clientLimit(w, r, "client", limit, time.Minute) {
		return
	}
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	req := reqFromMap(m, r)
	card, failPayload := s.checkLicense(ctx, req, "")
	if card == nil {
		writeJSON(w, 200, failPayload)
		return
	}
	now := nowUnix()
	cmds := s.pendingCommands(ctx, card.AppID, req.Device)
	items := []map[string]any{}
	for _, c := range cmds {
		_, _ = s.db.Exec(ctx, `INSERT INTO command_receipts(command_id,device,delivered_at) VALUES($1,$2,$3)
			ON CONFLICT (command_id,device) DO NOTHING`, c.ID, req.Device, now)
		_, _ = s.db.Exec(ctx, `UPDATE commands SET status=CASE WHEN status='pending' THEN 'delivered' ELSE status END,
			delivered_at=CASE WHEN delivered_at=0 THEN $1 ELSE delivered_at END WHERE id=$2 AND device<>'*'`, now, c.ID)
		items = append(items, map[string]any{"id": c.ID, "action": c.Action, "payload": c.Payload, "created_at": c.CreatedAt})
	}
	ok(w, map[string]any{"commands": items, "server_time": now})
}

func (s *Server) httpClientControlAck(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	limit := s.settingInt(ctx, "rate_limit_client_per_min", 180)
	if !s.clientLimit(w, r, "client", limit, time.Minute) {
		return
	}
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	req := reqFromMap(m, r)
	card, failPayload := s.checkLicense(ctx, req, "")
	if card == nil {
		writeJSON(w, 200, failPayload)
		return
	}
	id := m.Int("id")
	status := m.Str("status")
	if status == "" {
		status = "ok"
	}
	result := truncate(m.Str("result"), 500)
	now := nowUnix()
	var cDevice, cApp string
	var cID int64
	err = s.db.QueryRow(ctx, `SELECT id,app_id,device FROM commands WHERE id=$1`, id).Scan(&cID, &cApp, &cDevice)
	if err != nil || cApp != card.AppID || (cDevice != "*" && cDevice != req.Device) {
		fail(w, 404, "not_found", "指令不存在")
		return
	}
	_, _ = s.db.Exec(ctx, `INSERT INTO command_receipts(command_id,device,delivered_at,acked_at,status,result)
		VALUES($1,$2,$3,$3,$4,$5)
		ON CONFLICT (command_id,device) DO UPDATE SET acked_at=EXCLUDED.acked_at, status=EXCLUDED.status, result=EXCLUDED.result`,
		cID, req.Device, now, status, result)
	if cDevice != "*" {
		cmdStatus := "acked"
		if status != "ok" {
			cmdStatus = "failed"
		}
		_, _ = s.db.Exec(ctx, `UPDATE commands SET status=$1,result=$2,acked_at=$3 WHERE id=$4`, cmdStatus, result, now, cID)
	}
	s.addLog(ctx, card.AppID, "command_ack", card.KeyFmt, req.Device, req.IP, "cmd#"+strconv.FormatInt(cID, 10)+" "+status+" "+result, "")
	ok(w, map[string]any{"server_time": now})
}
