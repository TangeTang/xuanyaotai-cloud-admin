package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// ---------- overview ----------

func (s *Server) apiOverview(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	ctx := r.Context()
	appID := queryStr(r, "app_id")
	now := nowUnix()
	today := dayStart(now)

	var total, revoked, expired, used, unused, todayCreated, todayActivated, expiring7 int64
	err := s.db.QueryRow(ctx, `SELECT COUNT(*),
		COALESCE(SUM(CASE WHEN revoked<>0 THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN revoked=0 AND expire_at>0 AND expire_at<$1 THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN revoked=0 AND NOT(expire_at>0 AND expire_at<$1) AND bound_device<>'' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN revoked=0 AND NOT(expire_at>0 AND expire_at<$1) AND bound_device='' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN created_at>=$2 THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN activated_at>=$2 THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN revoked=0 AND bound_device<>'' AND expire_at>$1 AND expire_at<=$3 THEN 1 ELSE 0 END),0)
		FROM cards WHERE ($4='' OR app_id=$4)`, now, today, now+7*86400, appID).
		Scan(&total, &revoked, &expired, &used, &unused, &todayCreated, &todayActivated, &expiring7)
	if err != nil {
		fail(w, 500, "server_error", "统计查询失败")
		return
	}
	var todayVerified int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM logs WHERE action='verify' AND ts>=$1 AND ($2='' OR app_id=$2)`, today, appID).Scan(&todayVerified)
	var devicesTotal, devicesOnline, devicesBlocked int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(CASE WHEN last_seen>=$1 THEN 1 ELSE 0 END),0) FROM devices WHERE ($2='' OR app_id=$2)`, now-900, appID).Scan(&devicesTotal, &devicesOnline)
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM device_blocks WHERE ($1='' OR app_id=$1)`, appID).Scan(&devicesBlocked)
	var appCount, planCount, batchCount int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM apps`).Scan(&appCount)
	if appID != "" {
		_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM plans WHERE app_id=$1`, appID).Scan(&planCount)
	} else {
		_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM plans`).Scan(&planCount)
	}
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM batches WHERE ($1='' OR app_id=$1)`, appID).Scan(&batchCount)

	// 14-day trends
	startDay := dayIndex(now) - 13
	startTs := startDay*86400 - 8*3600
	createdMap := s.dailyCounts(ctx, `SELECT (created_at+28800)/86400 d, COUNT(*) FROM cards WHERE created_at>=$1 AND ($2='' OR app_id=$2) GROUP BY d`, startTs, appID)
	actMap := s.dailyCounts(ctx, `SELECT (activated_at+28800)/86400 d, COUNT(*) FROM cards WHERE activated_at>=$1 AND ($2='' OR app_id=$2) GROUP BY d`, startTs, appID)
	verMap := s.dailyCounts(ctx, `SELECT (ts+28800)/86400 d, COUNT(*) FROM logs WHERE action='verify' AND ts>=$1 AND ($2='' OR app_id=$2) GROUP BY d`, startTs, appID)
	trends := make([]map[string]any, 0, 14)
	for i := 0; i < 14; i++ {
		d := startDay + int64(i)
		ts := d*86400 - 8*3600
		label := time.Unix(ts, 0).In(cst).Format("01-02")
		trends = append(trends, map[string]any{"date": label, "created": createdMap[d], "activated": actMap[d], "verified": verMap[d]})
	}

	// plan distribution
	planStats := []map[string]any{}
	prows, err := s.db.Query(ctx, `SELECT COALESCE(NULLIF(plan_name,''),'未分类') pn, COUNT(*) total,
		COALESCE(SUM(CASE WHEN bound_device<>'' THEN 1 ELSE 0 END),0) used,
		COALESCE(SUM(CASE WHEN revoked<>0 THEN 1 ELSE 0 END),0) revoked,
		COALESCE(SUM(CASE WHEN revoked=0 AND expire_at>0 AND expire_at<$1 THEN 1 ELSE 0 END),0) expired
		FROM cards WHERE ($2='' OR app_id=$2) GROUP BY 1 ORDER BY total DESC LIMIT 12`, now, appID)
	if err == nil {
		for prows.Next() {
			var pn string
			var t, u, rv, ex int64
			if err := prows.Scan(&pn, &t, &u, &rv, &ex); err == nil {
				planStats = append(planStats, map[string]any{"plan_name": pn, "total": t, "used": u, "revoked": rv, "expired": ex})
			}
		}
		prows.Close()
	}

	// app distribution
	appStats := []map[string]any{}
	arows, err := s.db.Query(ctx, `SELECT c.app_id, COALESCE(a.name,c.app_id) name, COUNT(*) total,
		COALESCE(SUM(CASE WHEN c.bound_device<>'' AND c.revoked=0 THEN 1 ELSE 0 END),0) active
		FROM cards c LEFT JOIN apps a ON a.app_id=c.app_id GROUP BY c.app_id, a.name ORDER BY total DESC LIMIT 12`)
	if err == nil {
		for arows.Next() {
			var aid, name string
			var t, act int64
			if err := arows.Scan(&aid, &name, &t, &act); err == nil {
				appStats = append(appStats, map[string]any{"app_id": aid, "name": name, "total": t, "active": act})
			}
		}
		arows.Close()
	}

	recent := []map[string]any{}
	lrows, err := s.db.Query(ctx, `SELECT id,ts,app_id,action,card_key,device,ip,detail,actor FROM logs
		WHERE ($1='' OR app_id=$1) ORDER BY id DESC LIMIT 12`, appID)
	if err == nil {
		for lrows.Next() {
			var id, ts int64
			var aid, action, ck, dev, ip, detail, actorName string
			if err := lrows.Scan(&id, &ts, &aid, &action, &ck, &dev, &ip, &detail, &actorName); err == nil {
				recent = append(recent, map[string]any{"id": id, "ts": ts, "app_id": aid, "action": action,
					"card_key": ck, "device": dev, "ip": ip, "detail": detail, "actor": actorName})
			}
		}
		lrows.Close()
	}

	stats := map[string]any{
		"total": total, "unused": unused, "used": used, "expired": expired, "revoked": revoked,
		"today_created": todayCreated, "today_activated": todayActivated, "today_verified": todayVerified,
		"expiring_7d": expiring7, "devices_total": devicesTotal, "devices_online": devicesOnline,
		"devices_blocked": devicesBlocked, "apps": appCount, "plans": planCount, "batches": batchCount,
	}
	ok(w, map[string]any{
		"stats": stats, "trends": trends, "plan_stats": planStats, "app_stats": appStats, "recent_logs": recent,
		"system": map[string]any{"version": appVersion, "key_id": s.keyID, "lease_ttl_hours": s.settingInt(ctx, "lease_ttl_hours", 72),
			"maintenance": s.getSetting(ctx, "maintenance_mode", "0") == "1", "server_time": now},
	})
}

func (s *Server) dailyCounts(ctx context.Context, sql string, args ...any) map[int64]int64 {
	out := map[int64]int64{}
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var d, c int64
		if err := rows.Scan(&d, &c); err == nil {
			out[d] = c
		}
	}
	return out
}

func (s *Server) apiSystem(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	ctx := r.Context()
	ok(w, map[string]any{
		"version": appVersion, "engine": "Go + PostgreSQL", "key_id": s.keyID,
		"public_key": base64RawStd(s.edPub), "public_key_pem": s.publicKeyPEM(),
		"lease_ttl_hours": s.settingInt(ctx, "lease_ttl_hours", 72),
		"legacy_admin_user": s.legacyUser, "legacy_admin_token_masked": maskSecret(s.adminToken),
		"server_time": nowUnix(),
	})
}

func base64RawStd(b []byte) string {
	return base64.RawStdEncoding.EncodeToString(b)
}

// ---------- apps ----------

func (s *Server) apiAppsList(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	rows, err := s.db.Query(r.Context(), `SELECT a.id,a.app_id,a.name,a.platform,a.package_name,a.description,a.status,a.version,a.min_version,
		a.download_url,a.notice,a.created_at,a.updated_at,COALESCE(a.license_crypto,'standard'),COALESCE(a.license_key,''),
		(SELECT COUNT(*) FROM cards c WHERE c.app_id=a.app_id) card_total,
		(SELECT COUNT(*) FROM cards c WHERE c.app_id=a.app_id AND c.bound_device<>'' AND c.revoked=0) active_cards,
		(SELECT COUNT(*) FROM devices d WHERE d.app_id=a.app_id) devices
		FROM apps a ORDER BY a.id ASC`)
	if err != nil {
		fail(w, 500, "server_error", "查询失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, created, updated, cardTotal, activeCards, devices int64
		var appID, name, platform, pkgName, desc, ver, minVer, dlURL, notice, cryptoMode, licenseKey string
		var status int
		if err := rows.Scan(&id, &appID, &name, &platform, &pkgName, &desc, &status, &ver, &minVer, &dlURL, &notice,
			&created, &updated, &cryptoMode, &licenseKey, &cardTotal, &activeCards, &devices); err != nil {
			continue
		}
		if normalizeLicenseCryptoMode(cryptoMode) != licenseCryptoAES256 {
			cryptoMode = licenseCryptoStandard
		} else {
			cryptoMode = licenseCryptoAES256
		}
		items = append(items, map[string]any{"id": id, "app_id": appID, "name": name, "platform": platform,
			"package_name": pkgName, "description": desc, "status": status, "version": ver, "min_version": minVer,
			"download_url": dlURL, "notice": notice, "created_at": created, "updated_at": updated,
			"license_crypto": cryptoMode, "has_license_key": licenseKey != "", "license_key_masked": maskSecret(licenseKey),
			"card_total": cardTotal, "active_cards": activeCards, "devices": devices})
	}
	ok(w, map[string]any{"items": items})
}

var appIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,31}$`)
var pkgNameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)

func (s *Server) apiAppSave(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "config")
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
	appID := strings.ToLower(strings.TrimSpace(m.Str("app_id")))
	name := strings.TrimSpace(m.Str("name"))
	platform := strings.TrimSpace(m.Str("platform"))
	pkgName := strings.TrimSpace(m.Str("package_name"))
	desc := strings.TrimSpace(m.Str("description"))
	ver := strings.TrimSpace(m.Str("version"))
	minVer := strings.TrimSpace(m.Str("min_version"))
	dlURL := strings.TrimSpace(m.Str("download_url"))
	notice := strings.TrimSpace(m.Str("notice"))
	status := int(clamp(m.Int("status"), 0, 1))
	cryptoProvided := false
	cryptoMode := licenseCryptoStandard
	if v, has := firstPresent(m, "license_crypto"); has {
		cryptoProvided = true
		cryptoMode = normalizeLicenseCryptoMode(v)
		if cryptoMode == "" {
			fail(w, 400, "bad_crypto", "不支持的授权加密方式，可选 standard 或 aes256")
			return
		}
	}
	keyIn := strings.TrimSpace(m.Str("license_key"))
	if keyIn != "" {
		nk, okKey := normalizeLicenseKeyHex(keyIn)
		if !okKey {
			fail(w, 400, "bad_license_key", "应用加密密钥需为 64 位十六进制（32 字节）")
			return
		}
		keyIn = nk
	}
	now := nowUnix()
	if id == 0 {
		if !appIDRe.MatchString(appID) {
			fail(w, 400, "bad_app_id", "应用标识需为 2-32 位小写字母、数字、下划线或中划线")
			return
		}
		if name == "" {
			fail(w, 400, "bad_name", "应用名称不能为空")
			return
		}
		if pkgName != "" && !pkgNameRe.MatchString(pkgName) {
			fail(w, 400, "bad_package", "应用包名格式不正确，例如 com.example.app")
			return
		}
		if cryptoMode == licenseCryptoAES256 && keyIn == "" {
			keyIn = randHex(32)
		}
		_, err := s.db.Exec(ctx, `INSERT INTO apps(app_id,name,platform,package_name,description,status,version,min_version,download_url,notice,created_at,updated_at,license_crypto,license_key)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$11,$12,$13)`, appID, truncate(name, 60), truncate(platform, 30), truncate(pkgName, 120),
			truncate(desc, 300), status, truncate(ver, 30), truncate(minVer, 30), truncate(dlURL, 300), truncate(notice, 300), now, cryptoMode, keyIn)
		if err != nil {
			fail(w, 409, "exists", "应用标识已存在")
			return
		}
		s.addLog(ctx, appID, "app_save", "", "", clientIP(r), "新增应用 "+name, actor.Name)
		ok(w, map[string]any{"message": "应用已创建"})
		return
	}
	if name == "" {
		fail(w, 400, "bad_name", "应用名称不能为空")
		return
	}
	if pkgName != "" && !pkgNameRe.MatchString(pkgName) {
		fail(w, 400, "bad_package", "应用包名格式不正确，例如 com.example.app")
		return
	}
	var oldAppID, oldCrypto, oldKey string
	if err := s.db.QueryRow(ctx, `SELECT app_id,COALESCE(license_crypto,'standard'),COALESCE(license_key,'') FROM apps WHERE id=$1`, id).
		Scan(&oldAppID, &oldCrypto, &oldKey); err != nil {
		fail(w, 404, "not_found", "应用不存在")
		return
	}
	if !cryptoProvided {
		cryptoMode = normalizeLicenseCryptoMode(oldCrypto)
		if cryptoMode == "" {
			cryptoMode = licenseCryptoStandard
		}
	}
	newKey := oldKey
	if keyIn != "" {
		newKey = keyIn
	}
	if cryptoMode == licenseCryptoAES256 {
		if _, okKey := decodeLicenseKey(newKey); !okKey {
			newKey = randHex(32)
		}
	}
	_, _ = s.db.Exec(ctx, `UPDATE apps SET name=$1,platform=$2,package_name=$3,description=$4,status=$5,version=$6,min_version=$7,download_url=$8,notice=$9,updated_at=$10,license_crypto=$11,license_key=$12 WHERE id=$13`,
		truncate(name, 60), truncate(platform, 30), truncate(pkgName, 120), truncate(desc, 300), status, truncate(ver, 30),
		truncate(minVer, 30), truncate(dlURL, 300), truncate(notice, 300), now, cryptoMode, newKey, id)
	detail := "修改应用 " + name
	if cryptoMode == licenseCryptoAES256 {
		detail += "（授权加密：AES-256-GCM）"
	}
	s.addLog(ctx, oldAppID, "app_save", "", "", clientIP(r), detail, actor.Name)
	ok(w, map[string]any{"message": "应用已更新", "license_crypto": cryptoMode})
}

func firstPresent(m M, key string) (string, bool) {
	if _, ok := m[key]; !ok {
		return "", false
	}
	return m.Str(key), true
}

func (s *Server) apiAppCryptoGet(w http.ResponseWriter, r *http.Request) {
	if actor := s.authAdmin(w, r, "config"); actor == nil {
		return
	}
	id := queryInt(r, "id", 0)
	appID := strings.TrimSpace(queryStr(r, "app_id"))
	if id <= 0 && appID == "" {
		fail(w, 400, "bad_request", "缺少应用 ID")
		return
	}
	var rowID int64
	var rowAppID, mode, keyHex string
	var err error
	if id > 0 {
		err = s.db.QueryRow(r.Context(), `SELECT id,app_id,COALESCE(license_crypto,'standard'),COALESCE(license_key,'') FROM apps WHERE id=$1`, id).Scan(&rowID, &rowAppID, &mode, &keyHex)
	} else {
		err = s.db.QueryRow(r.Context(), `SELECT id,app_id,COALESCE(license_crypto,'standard'),COALESCE(license_key,'') FROM apps WHERE app_id=$1`, appID).Scan(&rowID, &rowAppID, &mode, &keyHex)
	}
	if err != nil {
		fail(w, 404, "not_found", "应用不存在")
		return
	}
	mode = normalizeLicenseCryptoMode(mode)
	if mode == "" {
		mode = licenseCryptoStandard
	}
	kid := ""
	if kb, okKey := decodeLicenseKey(keyHex); okKey {
		kid = licenseKeyID(kb)
	}
	ok(w, map[string]any{"id": rowID, "app_id": rowAppID, "license_crypto": mode, "license_key": keyHex, "key_id": kid})
}

func (s *Server) apiAppCryptoRotate(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "config")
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
		fail(w, 400, "bad_request", "缺少应用 ID")
		return
	}
	var appID, mode string
	if err := s.db.QueryRow(ctx, `SELECT app_id,COALESCE(license_crypto,'standard') FROM apps WHERE id=$1`, id).Scan(&appID, &mode); err != nil {
		fail(w, 404, "not_found", "应用不存在")
		return
	}
	newKey := randHex(32)
	if _, err := s.db.Exec(ctx, `UPDATE apps SET license_key=$1,updated_at=$2 WHERE id=$3`, newKey, nowUnix(), id); err != nil {
		fail(w, 500, "server_error", "生成密钥失败")
		return
	}
	kb, _ := decodeLicenseKey(newKey)
	s.addLog(ctx, appID, "app_crypto_rotate", "", "", clientIP(r), "重新生成应用授权加密密钥", actor.Name)
	ok(w, map[string]any{"id": id, "app_id": appID, "license_crypto": normalizeLicenseCryptoMode(mode), "license_key": newKey, "key_id": licenseKeyID(kb), "message": "已生成新密钥，请同步更新客户端配置"})
}

func (s *Server) apiAppDelete(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "config")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, _ := readMap(r)
	id := m.Int("id")
	if id <= 0 {
		id = queryInt(r, "id", 0)
	}
	var appID, name string
	if err := s.db.QueryRow(ctx, `SELECT app_id,name FROM apps WHERE id=$1`, id).Scan(&appID, &name); err != nil {
		fail(w, 404, "not_found", "应用不存在")
		return
	}
	if appID == "default" {
		fail(w, 400, "protected", "默认应用不可删除")
		return
	}
	var cards int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM cards WHERE app_id=$1`, appID).Scan(&cards)
	if cards > 0 {
		fail(w, 400, "in_use", "该应用下仍有卡密，请先处理后再删除")
		return
	}
	_, _ = s.db.Exec(ctx, `DELETE FROM apps WHERE id=$1`, id)
	s.addLog(ctx, "default", "app_delete", "", "", clientIP(r), "删除应用 "+name+" ("+appID+")", actor.Name)
	ok(w, map[string]any{"message": "应用已删除"})
}

// ---------- plans ----------

func (s *Server) apiPlansList(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	appID := queryStr(r, "app_id")
	rows, err := s.db.Query(r.Context(), `SELECT id,app_id,name,days,price,remark,status,created_at,max_devices,max_concurrent FROM plans
		WHERE ($1='' OR app_id=$1) ORDER BY app_id ASC, id ASC`, appID)
	if err != nil {
		fail(w, 500, "server_error", "查询失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, created int64
		var aid, name, remark string
		var days, status, maxDevices, maxConcurrent int
		var price float64
		if err := rows.Scan(&id, &aid, &name, &days, &price, &remark, &status, &created, &maxDevices, &maxConcurrent); err != nil {
			continue
		}
		items = append(items, map[string]any{"id": id, "app_id": aid, "name": name, "days": days,
			"price": price, "remark": remark, "status": status, "created_at": created,
			"max_devices": maxDevices, "max_concurrent": maxConcurrent})
	}
	ok(w, map[string]any{"items": items})
}

func (s *Server) apiPlanSave(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "config")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	name := strings.TrimSpace(m.Str("name"))
	if name == "" {
		fail(w, 400, "bad_name", "套餐名称不能为空")
		return
	}
	appID := strings.TrimSpace(m.Str("app_id"))
	if appID == "" {
		appID = "default"
	}
	days := m.Int("days")
	if _, has := m["days"]; !has {
		days = 30
	}
	if days < 0 || days > 36500 {
		fail(w, 400, "bad_days", "有效天数需在 0-36500 之间")
		return
	}
	price := m.Float("price")
	if price < 0 {
		fail(w, 400, "bad_price", "价格不能小于 0")
		return
	}
	remark := strings.TrimSpace(m.Str("remark"))
	status := 1
	if _, has := m["status"]; has {
		status = int(clamp(m.Int("status"), 0, 1))
	}
	id := m.Int("id")
	maxDevices := 1
	maxConcurrent := 0
	if _, has := m["max_devices"]; has {
		maxDevices = int(clamp(m.Int("max_devices"), 1, 100))
	} else if id > 0 {
		_ = s.db.QueryRow(ctx, `SELECT max_devices FROM plans WHERE id=$1`, id).Scan(&maxDevices)
	}
	if _, has := m["max_concurrent"]; has {
		maxConcurrent = int(clamp(m.Int("max_concurrent"), 0, 100))
	} else if id > 0 {
		_ = s.db.QueryRow(ctx, `SELECT max_concurrent FROM plans WHERE id=$1`, id).Scan(&maxConcurrent)
	}
	if maxDevices < 1 {
		maxDevices = 1
	}
	now := nowUnix()
	if id > 0 {
		res, _ := s.db.Exec(ctx, `UPDATE plans SET app_id=$1,name=$2,days=$3,price=$4,remark=$5,status=$6,max_devices=$7,max_concurrent=$8 WHERE id=$9`,
			appID, truncate(name, 40), days, price, truncate(remark, 120), status, maxDevices, maxConcurrent, id)
		if res.RowsAffected() == 0 {
			fail(w, 404, "not_found", "套餐不存在")
			return
		}
		s.addLog(ctx, appID, "plan_save", "", "", clientIP(r), fmt.Sprintf("修改套餐 %s (%d天, 设备%d台, 并发%d)", name, days, maxDevices, maxConcurrent), actor.Name)
		ok(w, map[string]any{"id": id})
		return
	}
	var newID int64
	err = s.db.QueryRow(ctx, `INSERT INTO plans(app_id,name,days,price,remark,status,created_at,max_devices,max_concurrent) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
		appID, truncate(name, 40), days, price, truncate(remark, 120), status, now, maxDevices, maxConcurrent).Scan(&newID)
	if err != nil {
		fail(w, 500, "server_error", "保存失败")
		return
	}
	s.addLog(ctx, appID, "plan_save", "", "", clientIP(r), fmt.Sprintf("新增套餐 %s (%d天)", name, days), actor.Name)
	ok(w, map[string]any{"id": newID})
}

func (s *Server) apiPlanDelete(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "config")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, _ := readMap(r)
	id := m.Int("id")
	if id <= 0 {
		id = queryInt(r, "id", 0)
	}
	var name string
	if err := s.db.QueryRow(ctx, `SELECT name FROM plans WHERE id=$1`, id).Scan(&name); err != nil {
		fail(w, 404, "not_found", "套餐不存在")
		return
	}
	_, _ = s.db.Exec(ctx, `DELETE FROM plans WHERE id=$1`, id)
	s.addLog(ctx, "default", "plan_delete", "", "", clientIP(r), "删除套餐 "+name, actor.Name)
	ok(w, map[string]any{"message": "套餐已删除"})
}

// ---------- cards ----------

type cardFilter struct {
	AppID    string
	Status   string
	BatchNo  string
	PlanID   int64
	Q        string
	Sort     string
	Page     int64
	PageSize int64
}

func buildCardWhere(f cardFilter, now int64) (string, []any) {
	var clauses []string
	var args []any
	add := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	switch f.Status {
	case "unused":
		p := add(now)
		clauses = append(clauses, "revoked=0 AND NOT(expire_at>0 AND expire_at<"+p+") AND bound_device=''")
	case "used":
		p := add(now)
		clauses = append(clauses, "revoked=0 AND NOT(expire_at>0 AND expire_at<"+p+") AND bound_device<>''")
	case "expired":
		p := add(now)
		clauses = append(clauses, "revoked=0 AND expire_at>0 AND expire_at<"+p)
	case "revoked":
		clauses = append(clauses, "revoked=1")
	}
	if f.AppID != "" {
		clauses = append(clauses, "app_id="+add(f.AppID))
	}
	if f.BatchNo != "" {
		clauses = append(clauses, "batch_no="+add(f.BatchNo))
	}
	if f.PlanID > 0 {
		clauses = append(clauses, "plan_id="+add(f.PlanID))
	}
	if f.Q != "" {
		like := "%" + f.Q + "%"
		p := add(like)
		clauses = append(clauses, "(key_fmt ILIKE "+p+" OR note ILIKE "+p+" OR batch_no ILIKE "+p+" OR plan_name ILIKE "+p+" OR bound_device ILIKE "+p+" OR device_name ILIKE "+p+")")
	}
	if len(clauses) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

func (s *Server) queryCards(ctx context.Context, f cardFilter) ([]map[string]any, int64, error) {
	now := nowUnix()
	where, args := buildCardWhere(f, now)
	var total int64
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM cards`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := "created_at DESC, id DESC"
	switch f.Sort {
	case "expire_asc":
		order = "CASE WHEN expire_at=0 THEN 1 ELSE 0 END ASC, expire_at ASC, id DESC"
	case "last_verify_desc":
		order = "last_verify_at DESC, id DESC"
	case "activated_desc":
		order = "activated_at DESC, id DESC"
	case "created_asc":
		order = "created_at ASC, id ASC"
	}
	page := f.Page
	if page < 1 {
		page = 1
	}
	ps := f.PageSize
	if ps < 1 {
		ps = 20
	}
	qargs := append(append([]any{}, args...), ps, (page-1)*ps)
	sql := `SELECT ` + cardCols + ` FROM cards` + where + ` ORDER BY ` + order +
		` LIMIT $` + strconv.Itoa(len(args)+1) + ` OFFSET $` + strconv.Itoa(len(args)+2)
	rows, err := s.db.Query(ctx, sql, qargs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		c, err := scanCard(rows)
		if err != nil {
			continue
		}
		items = append(items, c.public(now))
	}
	return items, total, nil
}

func (s *Server) apiCardsList(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	f := cardFilter{
		AppID: queryStr(r, "app_id"), Status: queryStr(r, "status"), BatchNo: queryStr(r, "batch_no"),
		PlanID: queryInt(r, "plan_id", 0), Q: queryStr(r, "q"), Sort: queryStr(r, "sort"),
		Page: clamp(queryInt(r, "page", 1), 1, 1000000), PageSize: clamp(queryInt(r, "page_size", 20), 1, 200),
	}
	items, total, err := s.queryCards(r.Context(), f)
	if err != nil {
		fail(w, 500, "server_error", "查询失败")
		return
	}
	ok(w, map[string]any{
		"items": items, "keys": items, "total": total, "page": f.Page, "page_size": f.PageSize,
		"has_more": f.Page*f.PageSize < total,
	})
}

func (s *Server) apiCardDetail(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	ctx := r.Context()
	card, err := s.findCard(ctx, queryStr(r, "key"))
	if err != nil {
		fail(w, 404, "not_found", "授权码不存在")
		return
	}
	if card.BoundDevice != "" {
		s.backfillCardDevice(ctx, card)
	}
	now := nowUnix()
	items := []map[string]any{}
	rows, err := s.db.Query(ctx, `SELECT id,ts,app_id,action,card_key,device,ip,detail,actor FROM logs
		WHERE card_key=$1 OR device IN (SELECT device FROM card_devices WHERE nkey=$2) ORDER BY id DESC LIMIT 50`, card.KeyFmt, card.NKey)
	if err == nil {
		for rows.Next() {
			var id, ts int64
			var aid, action, ck, dev, ip, detail, actorName string
			if err := rows.Scan(&id, &ts, &aid, &action, &ck, &dev, &ip, &detail, &actorName); err == nil {
				items = append(items, map[string]any{"id": id, "ts": ts, "app_id": aid, "action": action,
					"card_key": ck, "device": dev, "ip": ip, "detail": detail, "actor": actorName})
			}
		}
		rows.Close()
	}
	win := s.sessionWindowSec(ctx)
	devices := []map[string]any{}
	drows, derr := s.db.Query(ctx, `SELECT cd.device, COALESCE(NULLIF(cd.device_name,''), COALESCE(d.name,'')), COALESCE(d.model,''), COALESCE(d.os,''), COALESCE(d.version,''),
		COALESCE(d.last_ip, cd.ip), cd.bound_at, GREATEST(cd.last_seen, COALESCE(d.last_seen,0)),
		COALESCE(d.first_seen,0), COALESCE(d.verify_count,0),
		EXISTS(SELECT 1 FROM device_blocks b WHERE b.app_id=$1 AND b.device=cd.device AND (b.expires_at=0 OR b.expires_at>$2)),
		EXISTS(SELECT 1 FROM card_sessions cs WHERE cs.nkey=$3 AND cs.device=cd.device AND cs.last_active>=$4)
		FROM card_devices cd LEFT JOIN devices d ON d.app_id=$1 AND d.device=cd.device
		WHERE cd.nkey=$3 ORDER BY cd.bound_at ASC, cd.id ASC`, card.AppID, now, card.NKey, now-win)
	if derr == nil {
		for drows.Next() {
			var dev, name, model, osName, version, lastIP string
			var boundAt, lastSeen, firstSeen, verifyCount int64
			var blocked, online bool
			if err := drows.Scan(&dev, &name, &model, &osName, &version, &lastIP, &boundAt, &lastSeen, &firstSeen, &verifyCount, &blocked, &online); err == nil {
				devices = append(devices, map[string]any{
					"device": dev, "name": name, "device_name": name, "model": model, "os": osName, "version": version,
					"last_ip": lastIP, "bound_at": boundAt, "last_seen": lastSeen, "first_seen": firstSeen,
					"verify_count": verifyCount, "blocked": blocked, "online": online,
				})
			}
		}
		drows.Close()
	}
	var device map[string]any
	if len(devices) > 0 {
		device = devices[0]
	}
	ok(w, map[string]any{"card": card.public(now), "logs": items, "device": device, "devices": devices,
		"session_window_sec": win, "server_time": now})
}

func (s *Server) resolvePlanInfo(ctx context.Context, m M) (appID string, planID int64, planName string, days int64, ecode, emsg string) {
	appID = strings.TrimSpace(m.Str("app_id"))
	if appID == "" {
		appID = "default"
	}
	planID = m.Int("plan_id")
	if planID > 0 {
		var pApp string
		var pDays int64
		err := s.db.QueryRow(ctx, `SELECT app_id,name,days FROM plans WHERE id=$1`, planID).Scan(&pApp, &planName, &pDays)
		if err != nil {
			return "", 0, "", 0, "not_found", "套餐不存在"
		}
		if strings.TrimSpace(m.Str("app_id")) != "" && appID != pApp {
			return "", 0, "", 0, "bad_app", "套餐不属于所选应用"
		}
		appID = pApp
		days = pDays
	} else {
		planName = "自定义"
		if _, has := m["days"]; has {
			days = m.Int("days")
		} else {
			days = 30
		}
		if days < 0 || days > 36500 {
			return "", 0, "", 0, "bad_days", "天数错误"
		}
	}
	return appID, planID, planName, days, "", ""
}

func (s *Server) resolveDeviceLimits(ctx context.Context, m M, planID int64) (int, int) {
	md, mc := 1, 0
	if planID > 0 {
		_ = s.db.QueryRow(ctx, `SELECT max_devices, max_concurrent FROM plans WHERE id=$1`, planID).Scan(&md, &mc)
	}
	if _, has := m["max_devices"]; has {
		md = int(m.Int("max_devices"))
	}
	if _, has := m["max_concurrent"]; has {
		mc = int(m.Int("max_concurrent"))
	}
	if md < 1 {
		md = 1
	}
	if md > 100 {
		md = 100
	}
	if mc < 0 {
		mc = 0
	}
	if mc > 100 {
		mc = 100
	}
	return md, mc
}

func v64(v any) int64 {
	switch t := v.(type) {
	case float64:
		return int64(t)
	case int64:
		return t
	case int:
		return int64(t)
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
		return n
	}
	return 0
}

func (s *Server) apiCardsGenerate(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "card")
	if actor == nil {
		return
	}
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	res, ecode, emsg, status := s.generateCards(r.Context(), actor, clientIP(r), m, 1000)
	if res == nil {
		fail(w, status, ecode, emsg)
		return
	}
	res["ok"] = true
	writeJSON(w, 200, res)
}

func (s *Server) generateCards(ctx context.Context, actor *Actor, ip string, m M, maxCount int64) (map[string]any, string, string, int) {
	count := m.Int("count")
	if count <= 0 {
		count = 1
	}
	if count > maxCount {
		return nil, "too_many", fmt.Sprintf("单批次最多生成 %d 张，请分批操作", maxCount), 400
	}
	appID, planID, planName, days, ecode, emsg := s.resolvePlanInfo(ctx, m)
	if ecode != "" {
		return nil, ecode, emsg, 400
	}
	maxDevices, maxConcurrent := s.resolveDeviceLimits(ctx, m, planID)
	note := truncate(strings.TrimSpace(m.Str("note")), 120)
	batchNote := truncate(strings.TrimSpace(m.Str("batch_note")), 120)
	if batchNote == "" {
		batchNote = note
	}
	now := nowUnix()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, "server_error", "服务处理异常", 500
	}
	defer tx.Rollback(ctx)
	var batchNo string
	for i := 0; i < 8; i++ {
		cand := newBatchNo("B")
		var one int
		err = tx.QueryRow(ctx, `INSERT INTO batches(batch_no,app_id,plan_id,plan_name,days,count,note,created_by,created_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (batch_no) DO NOTHING RETURNING 1`,
			cand, appID, planID, planName, days, count, batchNote, actor.Name, now).Scan(&one)
		if err == nil {
			batchNo = cand
			break
		}
	}
	if batchNo == "" {
		return nil, "server_error", "批次号生成失败", 500
	}
	out := make([]map[string]any, 0, count)
	for i := int64(0); i < count; i++ {
		for attempt := 0; attempt < 12; attempt++ {
			nk := newCardKey()
			keyFmt := fmtKey(nk)
			tag, ierr := tx.Exec(ctx, `INSERT INTO cards(nkey,key_fmt,app_id,days,plan_id,plan_name,batch_no,note,created_at,max_devices,max_concurrent)
				VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT (nkey) DO NOTHING`,
				nk, keyFmt, appID, days, planID, planName, batchNo, note, now, maxDevices, maxConcurrent)
			if ierr == nil {
				if tag.RowsAffected() > 0 {
					out = append(out, map[string]any{"key": keyFmt, "expire_at": 0, "days": days, "note": note,
						"plan_name": planName, "batch_no": batchNo})
					break
				}
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, "server_error", "生成失败，请重试", 500
	}
	batch := map[string]any{"batch_no": batchNo, "app_id": appID, "plan_id": planID, "plan_name": planName,
		"days": days, "count": len(out), "note": batchNote, "created_by": actor.Name, "created_at": now,
		"max_devices": maxDevices, "max_concurrent": maxConcurrent}
	detail := fmt.Sprintf("生成 %d 张 | %s | %d天 | 设备%d台 | 批次 %s", len(out), planName, days, maxDevices, batchNo)
	if note != "" {
		detail += " | " + note
	}
	s.addLog(ctx, appID, "gen", "", "", ip, detail, actor.Name)
	s.emitEvent(ctx, "batch.generated", map[string]any{"batch_no": batchNo, "app_id": appID, "plan_name": planName,
		"days": days, "count": len(out), "by": actor.Name})
	return map[string]any{"count": len(out), "keys": out, "batch": batch}, "", "", 200
}

func parseImportKeys(v any) []string {
	var raw []string
	addText := func(s string) {
		fields := strings.FieldsFunc(s, func(r rune) bool {
			return r == '\n' || r == '\r' || r == ',' || r == ';' || r == '\t' || r == ' ' || r == '，' || r == '；' || r == '、'
		})
		raw = append(raw, fields...)
	}
	switch t := v.(type) {
	case string:
		addText(t)
	case []any:
		for _, x := range t {
			if s, ok := x.(string); ok {
				addText(s)
			}
		}
	case []string:
		for _, s := range t {
			addText(s)
		}
	}
	return raw
}

func (s *Server) apiCardsImport(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "card")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	var rawList []string
	if v, has := m["keys"]; has {
		rawList = parseImportKeys(v)
	}
	if v, has := m["keys_text"]; has {
		rawList = append(rawList, parseImportKeys(v)...)
	}
	if len(rawList) == 0 {
		fail(w, 400, "empty_keys", "请粘贴或上传需要导入的卡密")
		return
	}
	if len(rawList) > 10000 {
		fail(w, 400, "too_many", "单次最多导入 10000 行")
		return
	}
	appID, planID, planName, days, ecode, emsg := s.resolvePlanInfo(ctx, m)
	if ecode != "" {
		fail(w, 400, ecode, emsg)
		return
	}
	maxDevices, maxConcurrent := s.resolveDeviceLimits(ctx, m, planID)
	note := truncate(strings.TrimSpace(m.Str("note")), 120)
	type cand struct {
		nkey   string
		keyFmt string
	}
	seen := map[string]bool{}
	var candidates []cand
	var invalid []string
	dupInInput := 0
	for _, line := range rawList {
		clean := strings.TrimSpace(line)
		if clean == "" {
			continue
		}
		nk := normKey(clean)
		if len(nk) < 4 || len(nk) > 64 {
			if len(invalid) < 100 {
				invalid = append(invalid, truncate(clean, 48))
			}
			continue
		}
		if seen[nk] {
			dupInInput++
			continue
		}
		seen[nk] = true
		keyFmt := fmtKey(nk)
		if strings.Contains(clean, "-") && len(clean) <= 64 {
			keyFmt = clean
		}
		candidates = append(candidates, cand{nkey: nk, keyFmt: keyFmt})
	}
	if len(candidates) == 0 {
		ok(w, map[string]any{"added": 0, "skipped": dupInInput, "invalid": invalid, "keys": []string{}, "batch_no": ""})
		return
	}
	nkeys := make([]string, 0, len(candidates))
	for _, c := range candidates {
		nkeys = append(nkeys, c.nkey)
	}
	existing := map[string]bool{}
	rows, err := s.db.Query(ctx, `SELECT nkey FROM cards WHERE nkey = ANY($1)`, nkeys)
	if err == nil {
		for rows.Next() {
			var k string
			if err := rows.Scan(&k); err == nil {
				existing[k] = true
			}
		}
		rows.Close()
	}
	now := nowUnix()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		fail(w, 500, "server_error", "服务处理异常")
		return
	}
	defer tx.Rollback(ctx)
	batchNo := newBatchNo("I")
	for i := 0; i < 8; i++ {
		var one int
		err = tx.QueryRow(ctx, `INSERT INTO batches(batch_no,app_id,plan_id,plan_name,days,count,note,created_by,created_at)
			VALUES($1,$2,$3,$4,$5,0,$6,$7,$8) ON CONFLICT (batch_no) DO NOTHING RETURNING 1`,
			batchNo, appID, planID, planName, days, "导入", actor.Name, now).Scan(&one)
		if err == nil {
			break
		}
		batchNo = newBatchNo("I")
	}
	var addedKeys []string
	skipped := dupInInput
	for _, c := range candidates {
		if existing[c.nkey] {
			skipped++
			continue
		}
		tag, ierr := tx.Exec(ctx, `INSERT INTO cards(nkey,key_fmt,app_id,days,plan_id,plan_name,batch_no,note,created_at,max_devices,max_concurrent)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT (nkey) DO NOTHING`,
			c.nkey, c.keyFmt, appID, days, planID, planName, batchNo, note, now, maxDevices, maxConcurrent)
		if ierr == nil {
			if tag.RowsAffected() > 0 {
				addedKeys = append(addedKeys, c.keyFmt)
			} else {
				skipped++
			}
		}
	}
	if len(addedKeys) == 0 {
		_ = tx.Rollback(ctx)
		ok(w, map[string]any{"added": 0, "skipped": skipped, "invalid": invalid, "keys": []string{}, "batch_no": ""})
		return
	}
	_, _ = tx.Exec(ctx, `UPDATE batches SET count=$1 WHERE batch_no=$2`, len(addedKeys), batchNo)
	if err := tx.Commit(ctx); err != nil {
		fail(w, 500, "server_error", "导入失败，请重试")
		return
	}
	s.addLog(ctx, appID, "import", "", "", clientIP(r),
		fmt.Sprintf("导入 %d 张卡密（跳过 %d，无效 %d）| %s | %d天 | 批次 %s", len(addedKeys), skipped, len(invalid), planName, days, batchNo), actor.Name)
	s.emitEvent(ctx, "card.imported", map[string]any{"batch_no": batchNo, "app_id": appID, "plan_name": planName,
		"days": days, "count": len(addedKeys), "by": actor.Name})
	ok(w, map[string]any{"added": len(addedKeys), "skipped": skipped, "invalid": invalid, "keys": addedKeys, "batch_no": batchNo})
}

func (s *Server) doCardAction(ctx context.Context, actor *Actor, ip, action, rawKey string, m M) (map[string]any, string, string, int) {
	days := m.Int("days")
	card, err := s.findCard(ctx, rawKey)
	if err != nil {
		return nil, "not_found", "授权码不存在", 404
	}
	now := nowUnix()
	switch action {
	case "revoke":
		_, _ = s.db.Exec(ctx, `UPDATE cards SET revoked=1 WHERE id=$1`, card.ID)
		s.addLog(ctx, card.AppID, "revoke", card.KeyFmt, card.BoundDevice, ip, "停用卡密", actor.Name)
		s.emitEvent(ctx, "card.revoked", map[string]any{"key": card.KeyFmt, "app_id": card.AppID, "by": actor.Name})
		return map[string]any{"key": card.KeyFmt, "action": action, "message": "已停用"}, "", "", 200
	case "enable":
		_, _ = s.db.Exec(ctx, `UPDATE cards SET revoked=0 WHERE id=$1`, card.ID)
		s.addLog(ctx, card.AppID, "enable", card.KeyFmt, card.BoundDevice, ip, "启用卡密", actor.Name)
		s.emitEvent(ctx, "card.enabled", map[string]any{"key": card.KeyFmt, "app_id": card.AppID, "by": actor.Name})
		return map[string]any{"key": card.KeyFmt, "action": action, "message": "已启用"}, "", "", 200
	case "reset":
		oldDevice := card.BoundDevice
		devCount := s.cardDeviceCount(ctx, card.NKey)
		if devCount == 0 && oldDevice != "" {
			devCount = 1
		}
		_, _ = s.db.Exec(ctx, `UPDATE cards SET bound_device='', device_name='', activated_at=0 WHERE id=$1`, card.ID)
		_, _ = s.db.Exec(ctx, `DELETE FROM card_devices WHERE nkey=$1`, card.NKey)
		_, _ = s.db.Exec(ctx, `DELETE FROM card_sessions WHERE nkey=$1`, card.NKey)
		_, _ = s.db.Exec(ctx, `UPDATE devices SET card_nkey='' WHERE app_id=$1 AND card_nkey=$2`, card.AppID, card.NKey)
		msg := "已解除全部设备绑定"
		if devCount > 0 {
			msg = fmt.Sprintf("已解除 %d 台设备绑定", devCount)
		}
		s.addLog(ctx, card.AppID, "reset", card.KeyFmt, oldDevice, ip, msg, actor.Name)
		s.emitEvent(ctx, "card.reset", map[string]any{"key": card.KeyFmt, "app_id": card.AppID, "device": oldDevice, "devices": devCount, "by": actor.Name})
		return map[string]any{"key": card.KeyFmt, "action": action, "message": msg}, "", "", 200
	case "set_devices":
		maxDev := int(clamp(m.Int("max_devices"), 1, 100))
		maxConc := int(clamp(m.Int("max_concurrent"), 0, 100))
		if _, has := m["max_devices"]; !has {
			maxDev = card.MaxDevices
		}
		if _, has := m["max_concurrent"]; !has {
			maxConc = card.MaxConcurrent
		}
		cnt := s.cardDeviceCount(ctx, card.NKey)
		if maxDev < int(cnt) {
			return nil, "device_limit", fmt.Sprintf("当前已绑定 %d 台设备，设备上限不能小于 %d", cnt, cnt), 400
		}
		_, _ = s.db.Exec(ctx, `UPDATE cards SET max_devices=$1, max_concurrent=$2 WHERE id=$3`, maxDev, maxConc, card.ID)
		concLabel := "不限"
		if maxConc > 0 {
			concLabel = fmt.Sprintf("%d 台", maxConc)
		}
		msg := fmt.Sprintf("已调整：设备上限 %d 台，并发上限 %s（当前已绑 %d 台）", maxDev, concLabel, cnt)
		s.addLog(ctx, card.AppID, "card_limits", card.KeyFmt, card.BoundDevice, ip, msg, actor.Name)
		return map[string]any{"key": card.KeyFmt, "action": action, "message": msg, "max_devices": maxDev, "max_concurrent": maxConc}, "", "", 200
	case "delete":
		_, _ = s.db.Exec(ctx, `DELETE FROM card_devices WHERE nkey=$1`, card.NKey)
		_, _ = s.db.Exec(ctx, `DELETE FROM card_sessions WHERE nkey=$1`, card.NKey)
		_, _ = s.db.Exec(ctx, `DELETE FROM cards WHERE id=$1`, card.ID)
		_, _ = s.db.Exec(ctx, `UPDATE devices SET card_nkey='' WHERE app_id=$1 AND card_nkey=$2`, card.AppID, card.NKey)
		s.addLog(ctx, card.AppID, "delete", card.KeyFmt, card.BoundDevice, ip, "删除卡密（备注："+card.Note+"）", actor.Name)
		s.emitEvent(ctx, "card.deleted", map[string]any{"key": card.KeyFmt, "app_id": card.AppID, "by": actor.Name})
		return map[string]any{"key": card.KeyFmt, "action": action, "message": "已删除"}, "", "", 200
	case "renew":
		if days <= 0 || days > 36500 {
			return nil, "bad_days", "续期天数必须大于 0", 400
		}
		if card.ExpireAt == 0 && card.BoundDevice == "" {
			newDays := card.Days + days
			_, _ = s.db.Exec(ctx, `UPDATE cards SET days=$1 WHERE id=$2`, newDays, card.ID)
			s.addLog(ctx, card.AppID, "renew", card.KeyFmt, "", ip, fmt.Sprintf("未激活续期 +%d 天（共 %d 天）", days, newDays), actor.Name)
			s.emitEvent(ctx, "card.renewed", map[string]any{"key": card.KeyFmt, "app_id": card.AppID, "days": newDays, "expire_at": 0, "by": actor.Name})
			return map[string]any{"key": card.KeyFmt, "action": action, "days": newDays, "expire_at": int64(0), "message": fmt.Sprintf("已增加 %d 天有效时长", days)}, "", "", 200
		}
		if card.ExpireAt == 0 && card.Days == 0 {
			return nil, "permanent", "该卡密为长期有效，无需续期", 400
		}
		base := now
		if card.ExpireAt > base {
			base = card.ExpireAt
		}
		newExp := base + days*86400
		_, _ = s.db.Exec(ctx, `UPDATE cards SET expire_at=$1 WHERE id=$2`, newExp, card.ID)
		s.addLog(ctx, card.AppID, "renew", card.KeyFmt, card.BoundDevice, ip, fmt.Sprintf("续期 +%d 天，有效期至 %s", days, fmtTS(newExp)), actor.Name)
		s.emitEvent(ctx, "card.renewed", map[string]any{"key": card.KeyFmt, "app_id": card.AppID, "days": card.Days, "expire_at": newExp, "by": actor.Name})
		return map[string]any{"key": card.KeyFmt, "action": action, "days": card.Days, "expire_at": newExp, "message": fmt.Sprintf("已续期 %d 天", days)}, "", "", 200
	default:
		return nil, "bad_action", "未知操作", 400
	}
}

func (s *Server) apiCardsAction(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "card")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	action := strings.TrimSpace(m.Str("action"))
	rawKey := strings.TrimSpace(m.Str("key"))
	keys := m.Strings("keys")
	if rawKey != "" && len(keys) == 0 {
		res, ecode, emsg, status := s.doCardAction(ctx, actor, clientIP(r), action, rawKey, m)
		if res == nil {
			fail(w, status, ecode, emsg)
			return
		}
		res["ok"] = true
		writeJSON(w, 200, res)
		return
	}
	if len(keys) == 0 {
		fail(w, 400, "bad_request", "缺少卡密参数")
		return
	}
	if len(keys) > 2000 {
		fail(w, 400, "too_many", "单次批量操作最多 2000 张")
		return
	}
	results := make([]map[string]any, 0, len(keys))
	affected := 0
	for _, k := range keys {
		res, ecode, emsg, _ := s.doCardAction(ctx, actor, clientIP(r), action, k, m)
		if res == nil {
			results = append(results, map[string]any{"key": k, "ok": false, "message": emsg, "code": ecode})
			continue
		}
		affected++
		results = append(results, map[string]any{"key": res["key"], "ok": true, "message": res["message"]})
	}
	ok(w, map[string]any{"affected": affected, "results": results})
}

func (s *Server) apiCardsExport(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	ctx := r.Context()
	f := cardFilter{
		AppID: queryStr(r, "app_id"), Status: queryStr(r, "status"), BatchNo: queryStr(r, "batch_no"),
		PlanID: queryInt(r, "plan_id", 0), Q: queryStr(r, "q"), Sort: queryStr(r, "sort"),
		Page: 1, PageSize: 50000,
	}
	items, _, err := s.queryCards(ctx, f)
	if err != nil {
		fail(w, 500, "server_error", "导出失败")
		return
	}
	labels := map[string]string{"unused": "未激活", "used": "已激活", "expired": "已过期", "revoked": "已停用"}
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	cw := csv.NewWriter(&buf)
	_ = cw.Write([]string{"卡密", "状态", "套餐", "时长(天)", "有效期至", "绑定设备", "激活时间", "最后校验时间", "备注", "批次号", "创建时间"})
	for _, it := range items {
		expireAt := toInt64(it["expire_at"])
		days := toInt64(it["days"])
		expireTxt := ""
		if expireAt > 0 {
			expireTxt = fmtTS(expireAt)
		} else if days == 0 {
			expireTxt = "长期有效"
		} else {
			expireTxt = fmt.Sprintf("激活后%d天", days)
		}
		_ = cw.Write([]string{
			toString(it["key"]), labels[toString(it["status"])], toString(it["plan_name"]), strconv.FormatInt(days, 10),
			expireTxt, toString(it["bound_device"]), fmtTS(toInt64(it["activated_at"])),
			fmtTS(toInt64(it["last_verify_at"])), toString(it["note"]), toString(it["batch_no"]), fmtTS(toInt64(it["created_at"])),
		})
	}
	cw.Flush()
	s.addLog(ctx, "default", "export", "", "", clientIP(r), fmt.Sprintf("导出 %d 条卡密", len(items)), actor.Name)
	fn := "cards_" + time.Now().In(cst).Format("20060102_150405") + ".csv"
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+fn+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	_, _ = w.Write(buf.Bytes())
}

func toInt64(v any) int64 {
	switch t := v.(type) {
	case int64:
		return t
	case int:
		return int64(t)
	case float64:
		return int64(t)
	}
	return 0
}

func toString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

// ---------- batches ----------

func (s *Server) apiBatchesList(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	appID := queryStr(r, "app_id")
	now := nowUnix()
	rows, err := s.db.Query(r.Context(), `SELECT b.id,b.batch_no,b.app_id,b.plan_id,b.plan_name,b.days,b.count,b.note,b.created_by,b.created_at,
		(SELECT COUNT(*) FROM cards c WHERE c.batch_no=b.batch_no) AS total,
		(SELECT COUNT(*) FROM cards c WHERE c.batch_no=b.batch_no AND c.bound_device<>'') AS used,
		(SELECT COUNT(*) FROM cards c WHERE c.batch_no=b.batch_no AND c.revoked=1) AS revoked,
		(SELECT COUNT(*) FROM cards c WHERE c.batch_no=b.batch_no AND c.revoked=0 AND c.expire_at>0 AND c.expire_at<$1) AS expired
		FROM batches b WHERE ($2='' OR b.app_id=$2) ORDER BY b.created_at DESC, b.id DESC LIMIT 300`, now, appID)
	if err != nil {
		fail(w, 500, "server_error", "查询失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, planID, days, planned, created, total, used, revoked, expired int64
		var batchNo, aid, planName, note, createdBy string
		if err := rows.Scan(&id, &batchNo, &aid, &planID, &planName, &days, &planned, &note, &createdBy, &created,
			&total, &used, &revoked, &expired); err != nil {
			continue
		}
		items = append(items, map[string]any{"id": id, "batch_no": batchNo, "app_id": aid, "plan_id": planID,
			"plan_name": planName, "days": days, "count": planned, "note": note, "created_by": createdBy,
			"created_at": created, "total": total, "used": used, "revoked": revoked, "expired": expired})
	}
	ok(w, map[string]any{"items": items, "batches": items, "count": len(items)})
}

// ---------- devices ----------

func (s *Server) apiDevicesList(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	ctx := r.Context()
	appID := queryStr(r, "app_id")
	q := queryStr(r, "q")
	like := "%" + q + "%"
	page := clamp(queryInt(r, "page", 1), 1, 1000000)
	pageSize := clamp(queryInt(r, "page_size", 20), 1, 200)
	now := nowUnix()
	where := ` WHERE ($1='' OR d.app_id=$1) AND ($2='' OR d.device ILIKE $3 OR COALESCE(c.key_fmt,'') ILIKE $3 OR d.last_ip ILIKE $3 OR d.name ILIKE $3)`
	var total int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM devices d LEFT JOIN cards c ON c.nkey=d.card_nkey`+where, appID, q, like).Scan(&total)
	rows, err := s.db.Query(ctx, `SELECT d.id,d.app_id,d.device,d.card_nkey,COALESCE(c.key_fmt,''),COALESCE(c.plan_name,''),COALESCE(c.days,0),
		COALESCE(c.expire_at,0),COALESCE(c.revoked,0),d.name,d.model,d.os,d.version,d.first_ip,d.last_ip,d.first_seen,d.last_seen,d.verify_count,
		EXISTS(SELECT 1 FROM device_blocks b WHERE b.app_id=d.app_id AND b.device=d.device AND (b.expires_at=0 OR b.expires_at>$6)) AS blocked,
		COALESCE((SELECT b.expires_at FROM device_blocks b WHERE b.app_id=d.app_id AND b.device=d.device AND (b.expires_at=0 OR b.expires_at>$6)),0) AS block_expires,
		COALESCE((SELECT b.source FROM device_blocks b WHERE b.app_id=d.app_id AND b.device=d.device AND (b.expires_at=0 OR b.expires_at>$6)),'') AS block_source
		FROM devices d LEFT JOIN cards c ON c.nkey=d.card_nkey`+where+`
		ORDER BY d.last_seen DESC, d.id DESC LIMIT $4 OFFSET $5`, appID, q, like, pageSize, (page-1)*pageSize, now)
	if err != nil {
		fail(w, 500, "server_error", "查询失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, days, expireAt, revoked, firstSeen, lastSeen, verifyCount int64
		var aid, device, cardNKey, cardKey, planName, name, model, osName, version, firstIP, lastIP, blockSource string
		var blocked bool
		var blockExpires int64
		if err := rows.Scan(&id, &aid, &device, &cardNKey, &cardKey, &planName, &days, &expireAt, &revoked,
			&name, &model, &osName, &version, &firstIP, &lastIP, &firstSeen, &lastSeen, &verifyCount, &blocked, &blockExpires, &blockSource); err != nil {
			continue
		}
		status, expired := cardStatusOf(revoked != 0, cardKey, expireAt, now)
		if cardKey == "" {
			status = "unbound"
		}
		items = append(items, map[string]any{
			"id": id, "app_id": aid, "device": device, "card_nkey": cardNKey, "card_key": cardKey,
			"plan_name": planName, "days": days, "expire_at": expireAt, "revoked": revoked != 0,
			"expired": expired, "status": status, "name": name, "model": model, "os": osName, "version": version,
			"first_ip": firstIP, "last_ip": lastIP, "first_seen": firstSeen, "last_seen": lastSeen,
			"verify_count": verifyCount, "blocked": blocked, "block_expires_at": blockExpires, "block_source": blockSource,
			"online": lastSeen >= now-900,
		})
	}
	ok(w, map[string]any{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func (s *Server) apiDevicesAction(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "card")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	action := strings.TrimSpace(m.Str("action"))
	device := strings.TrimSpace(m.Str("device"))
	appID := strings.TrimSpace(m.Str("app_id"))
	ip := clientIP(r)
	if device == "" {
		fail(w, 400, "bad_request", "设备标识不能为空")
		return
	}
	switch action {
	case "unbind":
		rows, err := s.db.Query(ctx, `SELECT `+cardCols+` FROM cards WHERE id IN (
			SELECT card_id FROM card_devices WHERE device=$1 AND ($2='' OR app_id=$2)
			UNION SELECT id FROM cards WHERE bound_device=$1 AND ($2='' OR app_id=$2))`, device, appID)
		if err != nil {
			fail(w, 500, "server_error", "查询失败")
			return
		}
		var list []*Card
		for rows.Next() {
			if c, err := scanCard(rows); err == nil {
				list = append(list, c)
			}
		}
		rows.Close()
		for _, c := range list {
			_, _ = s.db.Exec(ctx, `DELETE FROM card_devices WHERE nkey=$1 AND device=$2`, c.NKey, device)
			_, _ = s.db.Exec(ctx, `DELETE FROM card_sessions WHERE nkey=$1 AND device=$2`, c.NKey, device)
			_, _ = s.db.Exec(ctx, `DELETE FROM card_sessions WHERE app_id=$1 AND device=$2`, c.AppID, device)
			_, _ = s.db.Exec(ctx, `UPDATE devices SET card_nkey='' WHERE app_id=$1 AND device=$2`, c.AppID, device)
			remaining := s.cardDeviceCount(ctx, c.NKey)
			if c.BoundDevice == device {
				if remaining > 0 {
					var nextDev, nextName string
					if err := s.db.QueryRow(ctx, `SELECT cd.device, COALESCE(NULLIF(cd.device_name,''), (SELECT name FROM devices d WHERE d.app_id=cd.app_id AND d.device=cd.device), '')
						FROM card_devices cd WHERE cd.nkey=$1 ORDER BY cd.bound_at ASC, cd.id ASC LIMIT 1`, c.NKey).Scan(&nextDev, &nextName); err == nil {
						_, _ = s.db.Exec(ctx, `UPDATE cards SET bound_device=$1, device_name=$2 WHERE id=$3`, nextDev, nextName, c.ID)
					}
				} else {
					_, _ = s.db.Exec(ctx, `UPDATE cards SET bound_device='', device_name='', activated_at=0 WHERE id=$1`, c.ID)
				}
			}
			if remaining == 0 {
				s.addLog(ctx, c.AppID, "reset", c.KeyFmt, device, ip, "设备管理解除绑定（无剩余设备）", actor.Name)
				s.emitEvent(ctx, "card.reset", map[string]any{"key": c.KeyFmt, "app_id": c.AppID, "device": device, "by": actor.Name})
			} else {
				s.addLog(ctx, c.AppID, "device_unbind", c.KeyFmt, device, ip, fmt.Sprintf("设备管理解除绑定，剩余 %d 台", remaining), actor.Name)
				s.emitEvent(ctx, "card.device_unbound", map[string]any{"key": c.KeyFmt, "app_id": c.AppID, "device": device, "devices": remaining, "by": actor.Name})
			}
		}
		ok(w, map[string]any{"affected": len(list), "message": fmt.Sprintf("已解除 %d 张卡密的设备绑定", len(list))})
	case "block":
		if appID == "" {
			appID = "default"
		}
		reason := truncate(strings.TrimSpace(m.Str("reason")), 200)
		minutes := int(clamp(m.Int("minutes"), 0, 525600))
		now := nowUnix()
		expiresAt := int64(0)
		if minutes > 0 {
			expiresAt = now + int64(minutes)*60
		}
		_, _ = s.db.Exec(ctx, `INSERT INTO device_blocks(app_id,device,reason,created_by,created_at,expires_at,source) VALUES($1,$2,$3,$4,$5,$6,'manual')
			ON CONFLICT (app_id,device) DO UPDATE SET reason=EXCLUDED.reason, created_by=EXCLUDED.created_by, created_at=EXCLUDED.created_at, expires_at=EXCLUDED.expires_at, source='manual'`,
			appID, device, reason, actor.Name, now, expiresAt)
		detail := "封禁设备（永久）"
		if minutes > 0 {
			detail = fmt.Sprintf("封禁设备 %d 分钟（至 %s）", minutes, fmtTS(expiresAt))
		}
		s.addLog(ctx, appID, "device_block", "", device, ip, detail+" "+reason, actor.Name)
		s.emitEvent(ctx, "device.blocked", map[string]any{"device": device, "app_id": appID, "reason": reason, "expires_at": expiresAt, "by": actor.Name})
		msg := "设备已封禁（永久）"
		if minutes > 0 {
			msg = fmt.Sprintf("设备已封禁 %d 分钟", minutes)
		}
		ok(w, map[string]any{"message": msg, "expires_at": expiresAt})
	case "unblock":
		_, _ = s.db.Exec(ctx, `DELETE FROM device_blocks WHERE device=$1 AND ($2='' OR app_id=$2)`, device, appID)
		s.addLog(ctx, "default", "device_unblock", "", device, ip, "解除设备封禁", actor.Name)
		s.emitEvent(ctx, "device.unblocked", map[string]any{"device": device, "app_id": appID, "by": actor.Name})
		ok(w, map[string]any{"message": "设备已解封"})
	default:
		fail(w, 400, "bad_action", "未知操作")
	}
}

// ---------- logs ----------

func (s *Server) apiLogsList(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	ctx := r.Context()
	action := queryStr(r, "action")
	q := queryStr(r, "q")
	appID := queryStr(r, "app_id")
	from := queryInt(r, "from", 0)
	to := queryInt(r, "to", 0)
	page := clamp(queryInt(r, "page", 1), 1, 1000000)
	pageSize := clamp(queryInt(r, "page_size", 30), 1, 200)
	var clauses []string
	var args []any
	add := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if action != "" {
		clauses = append(clauses, "action="+add(action))
	}
	if appID != "" {
		clauses = append(clauses, "app_id="+add(appID))
	}
	if q != "" {
		like := "%" + q + "%"
		p := add(like)
		clauses = append(clauses, "(card_key ILIKE "+p+" OR device ILIKE "+p+" OR ip ILIKE "+p+" OR detail ILIKE "+p+" OR actor ILIKE "+p+")")
	}
	if from > 0 {
		clauses = append(clauses, "ts>="+add(from))
	}
	if to > 0 {
		clauses = append(clauses, "ts<="+add(to))
	}
	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}
	var total int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM logs`+where, args...).Scan(&total)
	qargs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)
	rows, err := s.db.Query(ctx, `SELECT id,ts,app_id,action,card_key,device,ip,detail,actor FROM logs`+where+
		` ORDER BY id DESC LIMIT $`+strconv.Itoa(len(args)+1)+` OFFSET $`+strconv.Itoa(len(args)+2), qargs...)
	if err != nil {
		fail(w, 500, "server_error", "查询失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, ts int64
		var aid, act, ck, dev, ip, detail, actorName string
		if err := rows.Scan(&id, &ts, &aid, &act, &ck, &dev, &ip, &detail, &actorName); err != nil {
			continue
		}
		items = append(items, map[string]any{"id": id, "ts": ts, "app_id": aid, "action": act, "card_key": ck,
			"device": dev, "ip": ip, "detail": detail, "actor": actorName})
	}
	actions := []string{}
	arows, err := s.db.Query(ctx, `SELECT DISTINCT action FROM logs ORDER BY action`)
	if err == nil {
		for arows.Next() {
			var a string
			if err := arows.Scan(&a); err == nil {
				actions = append(actions, a)
			}
		}
		arows.Close()
	}
	ok(w, map[string]any{"items": items, "logs": items, "count": len(items), "total": total, "page": page, "page_size": pageSize, "actions": actions})
}

// ---------- settings ----------

func (s *Server) apiSettingsGet(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "settings")
	if actor == nil {
		return
	}
	ctx := r.Context()
	var pay any
	_ = json.Unmarshal([]byte(s.getSetting(ctx, "payment_channels", defaultPaymentChannels)), &pay)
	ok(w, map[string]any{
		"values": map[string]any{
			"site_name":                   s.getSetting(ctx, "site_name", "玄钥台"),
			"site_subtitle":               s.getSetting(ctx, "site_subtitle", "云授权与安全中心"),
			"support_contact":             s.getSetting(ctx, "support_contact", ""),
			"lease_ttl_hours":             s.settingInt(ctx, "lease_ttl_hours", 72),
			"rate_limit_client_per_min":   s.settingInt(ctx, "rate_limit_client_per_min", 180),
			"rate_limit_activate_per_min": s.settingInt(ctx, "rate_limit_activate_per_min", 30),
			"maintenance_mode":            s.getSetting(ctx, "maintenance_mode", "0") == "1",
			"maintenance_message":         s.getSetting(ctx, "maintenance_message", ""),
			"legacy_admin_user":           s.legacyUser,
			"legacy_admin_token_masked":   maskSecret(s.adminToken),
			"key_id":                      s.keyID,
			"public_key":                  base64RawStd(s.edPub),
			"public_key_pem":              s.publicKeyPEM(),
		},
		"payment_channels": pay,
		"payment_note":     "支付渠道为预留能力，当前未启用，配置留空。",
	})
}

func (s *Server) apiSettingsSave(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "settings")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	vals, okv := m["values"].(map[string]any)
	if !okv {
		fail(w, 400, "bad_request", "缺少配置内容")
		return
	}
	changed := []string{}
	setStr := func(key string, maxLen int) {
		if v, has := vals[key]; has {
			_ = s.setSetting(ctx, key, truncate(strings.TrimSpace(toString(v)), maxLen))
			changed = append(changed, key)
		}
	}
	setStr("site_name", 60)
	setStr("site_subtitle", 120)
	setStr("support_contact", 120)
	setStr("maintenance_message", 200)
	if v, has := vals["maintenance_mode"]; has {
		on := false
		switch t := v.(type) {
		case bool:
			on = t
		case string:
			on = t == "1" || t == "true" || t == "on"
		}
		val := "0"
		if on {
			val = "1"
		}
		_ = s.setSetting(ctx, "maintenance_mode", val)
		changed = append(changed, "maintenance_mode")
	}
	numRange := func(key string, lo, hi int) {
		if v, has := vals[key]; has {
			n := int(M{"v": v}.Int("v"))
			if n < lo {
				n = lo
			}
			if n > hi {
				n = hi
			}
			_ = s.setSetting(ctx, key, strconv.Itoa(n))
			changed = append(changed, key)
		}
	}
	numRange("lease_ttl_hours", 1, 720)
	numRange("rate_limit_client_per_min", 10, 5000)
	numRange("rate_limit_activate_per_min", 1, 1000)
	s.addLog(ctx, "default", "settings_save", "", "", clientIP(r), "更新系统设置: "+strings.Join(changed, ","), actor.Name)
	ok(w, map[string]any{"message": "设置已保存"})
}

var _ = unicode.IsLetter
