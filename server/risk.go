package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type riskConfig struct {
	Enabled         bool
	FailThreshold   int
	FailWindowMin   int
	SwitchThreshold int
	SwitchWindowMin int
	IPThreshold     int
	IPWindowMin     int
	AutoBlockMin    int
	AlertChannel    string
	AlertURL        string
	AlertTGToken    string
	AlertTGChat     string
	ServerChanKey   string
	PushPlusToken   string
	PushPlusTopic   string
	WxPusherToken   string
	WxPusherUIDs    string
}

func (s *Server) loadRiskConfig(ctx context.Context) riskConfig {
	return riskConfig{
		Enabled:         s.getSetting(ctx, "risk_enabled", "1") == "1",
		FailThreshold:   s.settingInt(ctx, "risk_fail_threshold", 10),
		FailWindowMin:   s.settingInt(ctx, "risk_fail_window_min", 10),
		SwitchThreshold: s.settingInt(ctx, "risk_switch_threshold", 4),
		SwitchWindowMin: s.settingInt(ctx, "risk_switch_window_min", 10),
		IPThreshold:     s.settingInt(ctx, "risk_ip_threshold", 15),
		IPWindowMin:     s.settingInt(ctx, "risk_ip_window_min", 5),
		AutoBlockMin:    s.settingInt(ctx, "risk_auto_block_min", 30),
		AlertChannel:    strings.ToLower(strings.TrimSpace(s.getSetting(ctx, "alert_channel", "none"))),
		AlertURL:        strings.TrimSpace(s.getSetting(ctx, "alert_url", "")),
		AlertTGToken:    strings.TrimSpace(s.getSetting(ctx, "alert_tg_token", "")),
		AlertTGChat:     strings.TrimSpace(s.getSetting(ctx, "alert_tg_chat", "")),
		ServerChanKey:   strings.TrimSpace(s.getSetting(ctx, "alert_sc_key", "")),
		PushPlusToken:   strings.TrimSpace(s.getSetting(ctx, "alert_pp_token", "")),
		PushPlusTopic:   strings.TrimSpace(s.getSetting(ctx, "alert_pp_topic", "")),
		WxPusherToken:   strings.TrimSpace(s.getSetting(ctx, "alert_wx_token", "")),
		WxPusherUIDs:    strings.TrimSpace(s.getSetting(ctx, "alert_wx_uids", "")),
	}
}

func (s *Server) recentAlertExists(ctx context.Context, kind, appID, field, value string, since int64) bool {
	if field != "device" && field != "card_key" && field != "ip" {
		field = "device"
	}
	var n int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM alerts WHERE kind=$1 AND app_id=$2 AND `+field+`=$3 AND created_at>=$4`,
		kind, appID, value, since).Scan(&n)
	return n > 0
}

func (s *Server) createAlert(ctx context.Context, appID, kind, level, title, detail, device, cardKey, ip string, meta map[string]any) {
	if appID == "" {
		appID = "default"
	}
	if meta == nil {
		meta = map[string]any{}
	}
	now := nowUnix()
	var id int64
	err := s.db.QueryRow(ctx, `INSERT INTO alerts(app_id,kind,level,title,detail,device,card_key,ip,meta,status,created_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'open',$10) RETURNING id`,
		appID, kind, level, truncate(title, 160), truncate(detail, 600), device, cardKey, ip, jsonStr(meta), now).Scan(&id)
	if err != nil {
		log.Printf("[risk] insert alert failed: %v", err)
		return
	}
	s.emitEvent(ctx, "risk.alert", map[string]any{
		"id": id, "app_id": appID, "kind": kind, "level": level, "title": title, "detail": detail,
		"device": device, "card_key": cardKey, "ip": ip, "created_at": now,
	})
	rec := map[string]any{"id": id, "app_id": appID, "kind": kind, "level": level, "title": title, "detail": detail,
		"device": device, "card_key": cardKey, "ip": ip, "created_at": now, "meta": meta}
	go s.notifyAlert(rec)
}

func (s *Server) notifyAlert(rec map[string]any) {
	cfg := s.loadRiskConfig(context.Background())
	if cfg.AlertChannel == "" || cfg.AlertChannel == "none" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var b strings.Builder
	fmt.Fprintf(&b, "应用：%s\n", toString(rec["app_id"]))
	if d := toString(rec["device"]); d != "" {
		fmt.Fprintf(&b, "设备：%s\n", d)
	}
	if k := toString(rec["card_key"]); k != "" {
		fmt.Fprintf(&b, "卡密：%s\n", k)
	}
	if ip := toString(rec["ip"]); ip != "" {
		fmt.Fprintf(&b, "IP：%s\n", ip)
	}
	if d := toString(rec["detail"]); d != "" {
		fmt.Fprintf(&b, "详情：%s\n", d)
	}
	fmt.Fprintf(&b, "时间：%s", fmtTS(toInt64(rec["created_at"])))
	if err := s.sendAlertChannel(ctx, cfg, toString(rec["title"]), b.String(), rec); err != nil {
		log.Printf("[risk] alert notify failed: %v", err)
	}
}

func alertErrText(body []byte) string {
	var m map[string]any
	if json.Unmarshal(body, &m) == nil {
		for _, k := range []string{"message", "msg", "info", "errmsg", "error"} {
			if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
				t := strings.TrimSpace(v)
				if strings.HasPrefix(t, "[") {
					if i := strings.Index(t, "]"); i > 0 && i < 12 {
						t = strings.TrimSpace(t[i+1:])
					}
				}
				return t
			}
		}
	}
	return strings.TrimSpace(string(body))
}

func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func splitList(raw string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, f := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ';' || r == '\t' || r == ' ' || r == '，' || r == '；'
	}) {
		f = strings.TrimSpace(f)
		if f != "" && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

func (s *Server) sendAlertChannel(ctx context.Context, cfg riskConfig, title, text string, data map[string]any) error {
	ch := strings.ToLower(strings.TrimSpace(cfg.AlertChannel))
	if ch == "" || ch == "none" {
		return nil
	}
	var endpoint string
	var payload []byte
	ctype := "application/json"
	md := "### " + title + "\n" + strings.ReplaceAll(text, "\n", "\n> ")
	switch ch {
	case "wecom":
		endpoint = cfg.AlertURL
		payload = []byte(jsonStr(map[string]any{"msgtype": "markdown", "markdown": map[string]any{"content": "### " + title + "\n" + text}}))
	case "dingtalk":
		endpoint = cfg.AlertURL
		payload = []byte(jsonStr(map[string]any{"msgtype": "markdown", "markdown": map[string]any{"title": title, "text": md}}))
	case "feishu":
		endpoint = cfg.AlertURL
		payload = []byte(jsonStr(map[string]any{"msg_type": "text", "content": map[string]any{"text": title + "\n" + text}}))
	case "telegram":
		if cfg.AlertTGToken == "" || cfg.AlertTGChat == "" {
			return fmt.Errorf("Telegram Bot Token 或 Chat ID 未配置")
		}
		endpoint = "https://api.telegram.org/bot" + cfg.AlertTGToken + "/sendMessage"
		payload = []byte(jsonStr(map[string]any{"chat_id": cfg.AlertTGChat, "text": title + "\n" + text, "disable_web_page_preview": true}))
	case "serverchan":
		if cfg.ServerChanKey == "" {
			return fmt.Errorf("Server酱 SendKey 未配置")
		}
		endpoint = "https://sctapi.ftqq.com/" + cfg.ServerChanKey + ".send"
		form := url.Values{}
		form.Set("title", truncRunes(title, 32))
		form.Set("desp", "### "+title+"\n\n"+text)
		payload = []byte(form.Encode())
		ctype = "application/x-www-form-urlencoded"
	case "pushplus":
		if cfg.PushPlusToken == "" {
			return fmt.Errorf("PushPlus Token 未配置")
		}
		endpoint = "https://www.pushplus.plus/send"
		body := map[string]any{"token": cfg.PushPlusToken, "title": title, "content": "### " + title + "\n\n" + text, "template": "markdown"}
		if cfg.PushPlusTopic != "" {
			body["topic"] = cfg.PushPlusTopic
		}
		payload = []byte(jsonStr(body))
	case "wxpusher":
		uids := splitList(cfg.WxPusherUIDs)
		if cfg.WxPusherToken == "" || len(uids) == 0 {
			return fmt.Errorf("WxPusher appToken 或 UID 未配置")
		}
		endpoint = "https://wxpusher.zjiecode.com/api/send/message"
		payload = []byte(jsonStr(map[string]any{
			"appToken": cfg.WxPusherToken, "content": "### " + title + "\n\n" + text, "summary": truncRunes(title, 20),
			"contentType": 3, "uids": uids,
		}))
	case "generic":
		endpoint = cfg.AlertURL
		payload = []byte(jsonStr(map[string]any{"event": "risk.alert", "ts": nowUnix(), "data": map[string]any{"title": title, "text": text, "meta": data}}))
	default:
		return fmt.Errorf("未知告警通道：%s", ch)
	}
	if endpoint == "" || (!strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://")) {
		return fmt.Errorf("告警地址未配置或格式不正确")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("User-Agent", "QizhiCards/"+appVersion)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 600))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		txt := alertErrText(body)
		if txt == "" {
			return fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		if ch == "serverchan" {
			if strings.Contains(txt, "次数") {
				return fmt.Errorf("Server酱：%s（免费版每日 5 条，次日 0 点重置；可在 Server酱后台升级额度，或改用 PushPlus / WxPusher 通道）", truncRunes(txt, 120))
			}
			return fmt.Errorf("Server酱：%s", truncRunes(txt, 160))
		}
		return fmt.Errorf("%s", truncRunes(txt, 160))
	}
	switch ch {
	case "serverchan":
		var r struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Msg     string `json:"msg"`
		}
		if json.Unmarshal(body, &r) == nil && r.Code != 0 {
			msg := r.Message
			if msg == "" {
				msg = r.Msg
			}
			return fmt.Errorf("Server酱返回错误：%s", msg)
		}
	case "pushplus":
		var r struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		}
		if json.Unmarshal(body, &r) == nil && r.Code != 200 {
			return fmt.Errorf("PushPlus 返回错误：%s", r.Msg)
		}
	case "wxpusher":
		var r struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		}
		if json.Unmarshal(body, &r) == nil && r.Code != 1000 {
			return fmt.Errorf("WxPusher 返回错误：%s", r.Msg)
		}
	}
	return nil
}

// onClientFailure evaluates automatic risk rules after a failed activation/verification.
func (s *Server) onClientFailure(ctx context.Context, appID, cardKeyFmt, device, ip, reason string) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("[risk] panic ignored: %v", rec)
		}
	}()
	if appID == "" {
		appID = "default"
	}
	cfg := s.loadRiskConfig(ctx)
	if !cfg.Enabled {
		return
	}
	now := nowUnix()
	autoBlocked := false
	// Rule 1: one device failing repeatedly (invalid / bound / token mismatch / limit ...)
	if device != "" && cfg.FailThreshold > 0 && cfg.FailWindowMin > 0 {
		since := now - int64(cfg.FailWindowMin)*60
		var cnt int64
		_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM logs WHERE app_id=$1 AND device=$2 AND action IN ('verify_fail','activate_fail') AND ts>=$3`,
			appID, device, since).Scan(&cnt)
		if cnt >= int64(cfg.FailThreshold) && !s.recentAlertExists(ctx, "device_fail_burst", appID, "device", device, now-int64(cfg.FailWindowMin)*120) {
			blockMinutes := 0
			if cfg.AutoBlockMin > 0 {
				var existing bool
				var src string
				var expires int64
				err := s.db.QueryRow(ctx, `SELECT source, expires_at FROM device_blocks WHERE app_id=$1 AND device=$2`, appID, device).Scan(&src, &expires)
				existing = err == nil
				activeExisting := existing && (expires == 0 || expires > now)
				if !activeExisting {
					blockMinutes = cfg.AutoBlockMin
					exp := now + int64(blockMinutes)*60
					_, _ = s.db.Exec(ctx, `INSERT INTO device_blocks(app_id,device,reason,created_by,created_at,expires_at,source)
						VALUES($1,$2,$3,'risk',$4,$5,'auto')
						ON CONFLICT (app_id,device) DO UPDATE SET reason=EXCLUDED.reason, created_by='risk', created_at=EXCLUDED.created_at, expires_at=EXCLUDED.expires_at, source='auto'`,
						appID, device, fmt.Sprintf("自动风控：%d 分钟内失败 %d 次（最近原因：%s）", cfg.FailWindowMin, cnt, reason), now, exp)
					autoBlocked = true
				}
			}
			detail := fmt.Sprintf("%d 分钟内激活/校验失败 %d 次，最近原因：%s", cfg.FailWindowMin, cnt, reason)
			if autoBlocked {
				detail += fmt.Sprintf("；已自动封禁该设备 %d 分钟", blockMinutes)
			}
			s.createAlert(ctx, appID, "device_fail_burst", "warning", "设备高频失败", detail, device, cardKeyFmt, ip,
				map[string]any{"count": cnt, "window_min": cfg.FailWindowMin, "reason": reason, "auto_blocked": autoBlocked, "block_minutes": blockMinutes})
		}
	}
	// Rule 2: one card trying too many distinct devices
	if cardKeyFmt != "" && cfg.SwitchThreshold > 0 && cfg.SwitchWindowMin > 0 {
		since := now - int64(cfg.SwitchWindowMin)*60
		var d int64
		_ = s.db.QueryRow(ctx, `SELECT COUNT(DISTINCT device) FROM logs WHERE app_id=$1 AND card_key=$2 AND device<>'' AND ts>=$3
			AND action IN ('activate','activate_fail','verify_fail','verify')`, appID, cardKeyFmt, since).Scan(&d)
		if d >= int64(cfg.SwitchThreshold) && !s.recentAlertExists(ctx, "card_device_burst", appID, "card_key", cardKeyFmt, now-int64(cfg.SwitchWindowMin)*120) {
			s.createAlert(ctx, appID, "card_device_burst", "warning", "卡密短期内尝试多台设备",
				fmt.Sprintf("%d 分钟内该卡密出现 %d 台不同设备，最近原因：%s", cfg.SwitchWindowMin, d, reason),
				device, cardKeyFmt, ip, map[string]any{"devices": d, "window_min": cfg.SwitchWindowMin, "reason": reason})
		}
	}
	// Rule 3: one IP touching too many cards
	if ip != "" && cfg.IPThreshold > 0 && cfg.IPWindowMin > 0 {
		since := now - int64(cfg.IPWindowMin)*60
		var c int64
		_ = s.db.QueryRow(ctx, `SELECT COUNT(DISTINCT card_key) FROM logs WHERE ip=$1 AND card_key<>'' AND ts>=$2
			AND action IN ('activate','activate_fail','verify_fail','verify')`, ip, since).Scan(&c)
		if c >= int64(cfg.IPThreshold) && !s.recentAlertExists(ctx, "ip_burst", appID, "ip", ip, now-int64(cfg.IPWindowMin)*120) {
			s.createAlert(ctx, appID, "ip_burst", "warning", "IP 高频尝试不同卡密",
				fmt.Sprintf("%d 分钟内同一 IP 尝试了 %d 张不同卡密，最近原因：%s", cfg.IPWindowMin, c, reason),
				device, "", ip, map[string]any{"cards": c, "window_min": cfg.IPWindowMin, "reason": reason})
		}
	}
}

// ---------- admin APIs ----------

func (s *Server) apiRiskGet(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	ctx := r.Context()
	cfg := s.loadRiskConfig(ctx)
	appID := queryStr(r, "app_id")
	status := queryStr(r, "status")
	limit := clamp(queryInt(r, "limit", 100), 1, 300)
	rows, err := s.db.Query(ctx, `SELECT id,app_id,kind,level,title,detail,device,card_key,ip,meta,status,created_at,handled_by,handled_at
		FROM alerts WHERE ($1='' OR app_id=$1) AND ($2='' OR status=$2) ORDER BY id DESC LIMIT $3`, appID, status, limit)
	if err != nil {
		fail(w, 500, "server_error", "查询告警失败")
		return
	}
	defer rows.Close()
	alerts := []map[string]any{}
	for rows.Next() {
		var id, created, handledAt int64
		var aid, kind, level, title, detail, device, cardKey, ip, meta, st, handledBy string
		if err := rows.Scan(&id, &aid, &kind, &level, &title, &detail, &device, &cardKey, &ip, &meta, &st, &created, &handledBy, &handledAt); err != nil {
			continue
		}
		alerts = append(alerts, map[string]any{
			"id": id, "app_id": aid, "kind": kind, "level": level, "title": title, "detail": detail,
			"device": device, "card_key": cardKey, "ip": ip, "meta": meta, "status": st,
			"created_at": created, "handled_by": handledBy, "handled_at": handledAt,
		})
	}
	now := nowUnix()
	var openCnt, todayCnt, autoBlocks int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM alerts WHERE status='open' AND ($1='' OR app_id=$1)`, appID).Scan(&openCnt)
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM alerts WHERE created_at>=$1 AND ($2='' OR app_id=$2)`, dayStart(now), appID).Scan(&todayCnt)
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM device_blocks WHERE source='auto' AND expires_at>$1`, now).Scan(&autoBlocks)
	settings := map[string]any{
		"enabled": cfg.Enabled, "fail_threshold": cfg.FailThreshold, "fail_window_min": cfg.FailWindowMin,
		"switch_threshold": cfg.SwitchThreshold, "switch_window_min": cfg.SwitchWindowMin,
		"ip_threshold": cfg.IPThreshold, "ip_window_min": cfg.IPWindowMin, "auto_block_min": cfg.AutoBlockMin,
		"alert_channel": cfg.AlertChannel,
		"has_alert_url": cfg.AlertURL != "", "alert_url_masked": maskSecret(cfg.AlertURL),
		"has_alert_tg_token": cfg.AlertTGToken != "", "alert_tg_token_masked": maskSecret(cfg.AlertTGToken),
		"alert_tg_chat": cfg.AlertTGChat,
		"has_alert_sc_key": cfg.ServerChanKey != "", "alert_sc_key_masked": maskSecret(cfg.ServerChanKey),
		"has_alert_pp_token": cfg.PushPlusToken != "", "alert_pp_token_masked": maskSecret(cfg.PushPlusToken),
		"alert_pp_topic": cfg.PushPlusTopic,
		"has_alert_wx_token": cfg.WxPusherToken != "", "alert_wx_token_masked": maskSecret(cfg.WxPusherToken),
		"alert_wx_uids": cfg.WxPusherUIDs,
	}
	ok(w, map[string]any{
		"settings": settings, "alerts": alerts,
		"stats": map[string]any{"open": openCnt, "today": todayCnt, "auto_blocks": autoBlocks},
		"server_time": now,
	})
}

func (s *Server) apiRiskSettingsSave(w http.ResponseWriter, r *http.Request) {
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
	num := func(key string, lo, hi, def int) {
		if _, has := m[key]; !has {
			return
		}
		v := int(clamp(m.Int(key), int64(lo), int64(hi)))
		_ = s.setSetting(ctx, key, strconv.Itoa(v))
	}
	_ = num
	if _, has := m["enabled"]; has {
		v := "0"
		if m.Bool("enabled") {
			v = "1"
		}
		_ = s.setSetting(ctx, "risk_enabled", v)
	}
	setNum := func(key string, lo, hi int) {
		if _, has := m[key]; !has {
			return
		}
		v := m.Int(key)
		if v < int64(lo) {
			v = int64(lo)
		}
		if v > int64(hi) {
			v = int64(hi)
		}
		_ = s.setSetting(ctx, key, strconv.FormatInt(v, 10))
	}
	setNum("fail_threshold", 1, 1000)
	setNum("fail_window_min", 1, 1440)
	setNum("switch_threshold", 1, 100)
	setNum("switch_window_min", 1, 1440)
	setNum("ip_threshold", 1, 1000)
	setNum("ip_window_min", 1, 1440)
	setNum("auto_block_min", 0, 525600)
	ch := strings.ToLower(strings.TrimSpace(m.Str("alert_channel")))
	validCh := map[string]bool{"none": true, "wecom": true, "dingtalk": true, "feishu": true, "telegram": true, "generic": true, "serverchan": true, "pushplus": true, "wxpusher": true}
	if !validCh[ch] {
		fail(w, 400, "bad_channel", "不支持的告警通道")
		return
	}
	_ = s.setSetting(ctx, "alert_channel", ch)
	if m.Bool("clear_alert_url") {
		_ = s.setSetting(ctx, "alert_url", "")
	} else if v := strings.TrimSpace(m.Str("alert_url")); v != "" {
		if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
			fail(w, 400, "bad_url", "Webhook 地址必须以 http:// 或 https:// 开头")
			return
		}
		_ = s.setSetting(ctx, "alert_url", truncate(v, 500))
	}
	if m.Bool("clear_alert_tg_token") {
		_ = s.setSetting(ctx, "alert_tg_token", "")
	} else if v := strings.TrimSpace(m.Str("alert_tg_token")); v != "" {
		_ = s.setSetting(ctx, "alert_tg_token", truncate(v, 200))
	}
	if _, has := m["alert_tg_chat"]; has {
		_ = s.setSetting(ctx, "alert_tg_chat", truncate(strings.TrimSpace(m.Str("alert_tg_chat")), 100))
	}
	if m.Bool("clear_alert_sc_key") {
		_ = s.setSetting(ctx, "alert_sc_key", "")
	} else if v := strings.TrimSpace(m.Str("alert_sc_key")); v != "" {
		_ = s.setSetting(ctx, "alert_sc_key", truncate(v, 200))
	}
	if m.Bool("clear_alert_pp_token") {
		_ = s.setSetting(ctx, "alert_pp_token", "")
	} else if v := strings.TrimSpace(m.Str("alert_pp_token")); v != "" {
		_ = s.setSetting(ctx, "alert_pp_token", truncate(v, 200))
	}
	if _, has := m["alert_pp_topic"]; has {
		_ = s.setSetting(ctx, "alert_pp_topic", truncate(strings.TrimSpace(m.Str("alert_pp_topic")), 100))
	}
	if m.Bool("clear_alert_wx_token") {
		_ = s.setSetting(ctx, "alert_wx_token", "")
	} else if v := strings.TrimSpace(m.Str("alert_wx_token")); v != "" {
		_ = s.setSetting(ctx, "alert_wx_token", truncate(v, 200))
	}
	if _, has := m["alert_wx_uids"]; has {
		_ = s.setSetting(ctx, "alert_wx_uids", truncate(strings.TrimSpace(m.Str("alert_wx_uids")), 1000))
	}
	s.addLog(ctx, "default", "risk_settings_save", "", "", clientIP(r), "更新风控与告警配置（通道："+ch+"）", actor.Name)
	ok(w, map[string]any{"message": "风控配置已保存"})
}

func (s *Server) apiRiskTest(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "config")
	if actor == nil {
		return
	}
	ctx := r.Context()
	cfg := s.loadRiskConfig(ctx)
	if cfg.AlertChannel == "" || cfg.AlertChannel == "none" {
		fail(w, 400, "no_channel", "请先选择并保存告警通道")
		return
	}
	text := fmt.Sprintf("应用：default\n详情：这是一条告警通道测试消息（由 %s 触发）\n时间：%s", actor.Name, fmtTS(nowUnix()))
	tctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := s.sendAlertChannel(tctx, cfg, "玄钥台风控告警测试", text, map[string]any{"test": true}); err != nil {
		fail(w, 400, "test_failed", "测试发送失败："+err.Error())
		return
	}
	s.addLog(ctx, "default", "risk_test", "", "", clientIP(r), "测试告警通道："+cfg.AlertChannel, actor.Name)
	ok(w, map[string]any{"message": "测试消息已发送，请检查接收端"})
}

func (s *Server) apiRiskAlertAction(w http.ResponseWriter, r *http.Request) {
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
	action := strings.TrimSpace(m.Str("action"))
	all := m.Bool("all")
	id := m.Int("id")
	now := nowUnix()
	var res interface{ RowsAffected() int64 }
	switch action {
	case "handle":
		if all {
			res, err = s.db.Exec(ctx, `UPDATE alerts SET status='handled', handled_by=$1, handled_at=$2 WHERE status='open'`, actor.Name, now)
		} else {
			res, err = s.db.Exec(ctx, `UPDATE alerts SET status='handled', handled_by=$1, handled_at=$2 WHERE id=$3`, actor.Name, now, id)
		}
	case "reopen":
		res, err = s.db.Exec(ctx, `UPDATE alerts SET status='open', handled_by='', handled_at=0 WHERE id=$1`, id)
	case "delete":
		res, err = s.db.Exec(ctx, `DELETE FROM alerts WHERE id=$1`, id)
	default:
		fail(w, 400, "bad_action", "未知操作")
		return
	}
	if err != nil {
		fail(w, 500, "server_error", "操作失败")
		return
	}
	s.addLog(ctx, "default", "risk_alert_"+action, "", "", clientIP(r), fmt.Sprintf("处理风控告警 id=%d all=%v", id, all), actor.Name)
	ok(w, map[string]any{"message": "已处理", "affected": res.RowsAffected()})
}

var _ = json.Marshal
