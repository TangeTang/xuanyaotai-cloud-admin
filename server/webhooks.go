package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var webhookEvents = []string{
	"*", "card.activated", "card.renewed", "card.revoked", "card.enabled",
	"card.deleted", "card.reset", "batch.generated", "card.imported",
	"card.device_bound", "card.device_unbound", "device.blocked", "device.unblocked", "risk.alert", "command.created", "test",
}

func (s *Server) emitEvent(ctx context.Context, event string, data map[string]any) {
	rows, err := s.db.Query(ctx, `SELECT id,events FROM webhooks WHERE enabled=TRUE`)
	if err != nil {
		return
	}
	type wh struct {
		id     int64
		events []string
	}
	var list []wh
	for rows.Next() {
		var id int64
		var raw string
		if err := rows.Scan(&id, &raw); err != nil {
			continue
		}
		var evs []string
		_ = json.Unmarshal([]byte(raw), &evs)
		list = append(list, wh{id: id, events: evs})
	}
	rows.Close()
	if len(list) == 0 {
		return
	}
	now := nowUnix()
	payload := jsonStr(map[string]any{"event": event, "ts": now, "data": data})
	for _, w := range list {
		matched := false
		for _, e := range w.events {
			if e == "*" || e == event {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		_, _ = s.db.Exec(ctx, `INSERT INTO webhook_deliveries(webhook_id,event,payload,status,created_at,next_attempt_at)
			VALUES($1,$2,$3,'pending',$4,$4)`, w.id, event, payload, now)
	}
}

func webhookSignature(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) webhookWorker(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.dispatchWebhooks(ctx)
		}
	}
}

func (s *Server) dispatchWebhooks(ctx context.Context) {
	now := nowUnix()
	rows, err := s.db.Query(ctx, `SELECT id,webhook_id,event,payload,attempts FROM webhook_deliveries
		WHERE status='pending' AND attempts<5 AND next_attempt_at<=$1 ORDER BY id ASC LIMIT 20`, now)
	if err != nil {
		return
	}
	type delivery struct {
		id        int64
		webhookID int64
		event     string
		payload   string
		attempts  int
	}
	var list []delivery
	for rows.Next() {
		var d delivery
		if err := rows.Scan(&d.id, &d.webhookID, &d.event, &d.payload, &d.attempts); err == nil {
			list = append(list, d)
		}
	}
	rows.Close()
	for _, d := range list {
		if ctx.Err() != nil {
			return
		}
		var url, secret string
		var enabled bool
		err := s.db.QueryRow(ctx, `SELECT url,secret,enabled FROM webhooks WHERE id=$1`, d.webhookID).Scan(&url, &secret, &enabled)
		if err != nil || !enabled {
			_, _ = s.db.Exec(ctx, `UPDATE webhook_deliveries SET status='failed', last_error='webhook disabled or deleted' WHERE id=$1`, d.id)
			continue
		}
		body := []byte(d.payload)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			s.failDelivery(ctx, d.id, d.attempts, 0, err.Error())
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "QizhiCards/"+appVersion)
		req.Header.Set("X-Qizhi-Event", d.event)
		req.Header.Set("X-Qizhi-Delivery", strconv.FormatInt(d.id, 10))
		req.Header.Set("X-Qizhi-Signature", webhookSignature(secret, body))
		resp, err := s.httpClient.Do(req)
		if err != nil {
			s.failDelivery(ctx, d.id, d.attempts, 0, err.Error())
			continue
		}
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			_, _ = s.db.Exec(ctx, `UPDATE webhook_deliveries SET status='delivered', attempts=attempts+1, last_code=$1, last_error='', delivered_at=$2 WHERE id=$3`,
				resp.StatusCode, nowUnix(), d.id)
		} else {
			s.failDelivery(ctx, d.id, d.attempts, resp.StatusCode, "http "+strconv.Itoa(resp.StatusCode)+" "+string(respBody))
		}
	}
}

func (s *Server) failDelivery(ctx context.Context, id int64, attempts, code int, errMsg string) {
	attempts++
	status := "pending"
	if attempts >= 5 {
		status = "failed"
	}
	next := nowUnix() + int64(15*attempts)
	_, _ = s.db.Exec(ctx, `UPDATE webhook_deliveries SET status=$1, attempts=$2, last_code=$3, last_error=$4, next_attempt_at=$5 WHERE id=$6`,
		status, attempts, code, truncate(errMsg, 300), next, id)
}

func (s *Server) maintenanceWorker(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	run := func() {
		now := nowUnix()
		_, _ = s.db.Exec(ctx, `DELETE FROM sessions WHERE expires_at<$1`, now)
		_, _ = s.db.Exec(ctx, `DELETE FROM webhook_deliveries WHERE created_at<$1`, now-30*86400)
		_, _ = s.db.Exec(ctx, `DELETE FROM command_receipts WHERE delivered_at<$1 AND acked_at<$1`, now-30*86400)
		_, _ = s.db.Exec(ctx, `DELETE FROM card_sessions WHERE last_active<$1`, now-7*86400)
		_, _ = s.db.Exec(ctx, `DELETE FROM download_events WHERE created_at<$1`, now-90*86400)
		_, _ = s.db.Exec(ctx, `DELETE FROM alerts WHERE created_at<$1 AND status='handled'`, now-180*86400)
		_, _ = s.db.Exec(ctx, `DELETE FROM device_blocks WHERE source='auto' AND expires_at>0 AND expires_at<$1`, now-86400)
		s.csCleanupAnonymous(ctx, now)
	}
	run()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}

func (s *Server) apiWebhooksList(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "config")
	if actor == nil {
		return
	}
	rows, err := s.db.Query(r.Context(), `SELECT id,name,url,secret,events,enabled,created_by,created_at,updated_at FROM webhooks ORDER BY id DESC`)
	if err != nil {
		fail(w, 500, "server_error", "查询失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, created, updated int64
		var name, url, secret, events, createdBy string
		var enabled bool
		if err := rows.Scan(&id, &name, &url, &secret, &events, &enabled, &createdBy, &created, &updated); err != nil {
			continue
		}
		var evs []string
		_ = json.Unmarshal([]byte(events), &evs)
		items = append(items, map[string]any{"id": id, "name": name, "url": url, "secret_masked": maskSecret(secret),
			"events": evs, "enabled": enabled, "created_by": createdBy, "created_at": created, "updated_at": updated})
	}
	ok(w, map[string]any{"items": items, "events": webhookEvents})
}

func (s *Server) apiWebhooksSave(w http.ResponseWriter, r *http.Request) {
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
	name := strings.TrimSpace(m.Str("name"))
	url := strings.TrimSpace(m.Str("url"))
	events := m.Strings("events")
	enabled := m.Bool("enabled")
	secret := strings.TrimSpace(m.Str("secret"))
	if name == "" {
		name = "Webhook"
	}
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		fail(w, 400, "bad_url", "回调地址必须以 http:// 或 https:// 开头")
		return
	}
	valid := map[string]bool{}
	for _, e := range webhookEvents {
		valid[e] = true
	}
	clean := []string{}
	for _, e := range events {
		if valid[e] {
			clean = append(clean, e)
		}
	}
	if len(clean) == 0 {
		clean = []string{"*"}
	}
	evJSON := jsonStr(clean)
	now := nowUnix()
	if id > 0 {
		var oldSecret string
		if err := s.db.QueryRow(ctx, `SELECT secret FROM webhooks WHERE id=$1`, id).Scan(&oldSecret); err != nil {
			fail(w, 404, "not_found", "Webhook 不存在")
			return
		}
		if secret == "" {
			secret = oldSecret
		}
		_, _ = s.db.Exec(ctx, `UPDATE webhooks SET name=$1,url=$2,secret=$3,events=$4,enabled=$5,updated_at=$6 WHERE id=$7`,
			truncate(name, 60), url, secret, evJSON, enabled, now, id)
		s.addLog(ctx, "default", "webhook_save", "", "", clientIP(r), "修改 Webhook "+name, actor.Name)
		ok(w, map[string]any{"id": id, "secret": secret})
		return
	}
	if secret == "" {
		secret = randHex(16)
	}
	var newID int64
	err = s.db.QueryRow(ctx, `INSERT INTO webhooks(name,url,secret,events,enabled,created_by,created_at,updated_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$7) RETURNING id`, truncate(name, 60), url, secret, evJSON, enabled, actor.Name, now).Scan(&newID)
	if err != nil {
		fail(w, 500, "server_error", "保存失败")
		return
	}
	s.addLog(ctx, "default", "webhook_save", "", "", clientIP(r), "新增 Webhook "+name, actor.Name)
	ok(w, map[string]any{"id": newID, "secret": secret})
}

func (s *Server) apiWebhooksDelete(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "config")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, _ := readMap(r)
	id := m.Int("id")
	res, _ := s.db.Exec(ctx, `DELETE FROM webhooks WHERE id=$1`, id)
	if res.RowsAffected() == 0 {
		fail(w, 404, "not_found", "Webhook 不存在")
		return
	}
	s.addLog(ctx, "default", "webhook_delete", "", "", clientIP(r), "删除 Webhook #"+strconv.FormatInt(id, 10), actor.Name)
	ok(w, nil)
}

func (s *Server) apiWebhooksTest(w http.ResponseWriter, r *http.Request) {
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
	var exists int64
	if err := s.db.QueryRow(ctx, `SELECT id FROM webhooks WHERE id=$1`, id).Scan(&exists); err != nil {
		fail(w, 404, "not_found", "Webhook 不存在")
		return
	}
	now := nowUnix()
	payload := jsonStr(map[string]any{"event": "test", "ts": now, "data": map[string]any{"message": "这是一条测试推送", "by": actor.Name}})
	_, _ = s.db.Exec(ctx, `INSERT INTO webhook_deliveries(webhook_id,event,payload,status,created_at,next_attempt_at) VALUES($1,'test',$2,'pending',$3,$3)`, id, payload, now)
	s.addLog(ctx, "default", "webhook_test", "", "", clientIP(r), "测试 Webhook #"+strconv.FormatInt(id, 10), actor.Name)
	ok(w, map[string]any{"message": "测试推送已入队"})
}

func (s *Server) apiWebhooksDeliveries(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "config")
	if actor == nil {
		return
	}
	wid := queryInt(r, "webhook_id", 0)
	limit := clamp(queryInt(r, "limit", 50), 1, 200)
	rows, err := s.db.Query(r.Context(), `SELECT d.id,d.webhook_id,COALESCE(w.name,''),d.event,d.payload,d.status,d.attempts,d.last_code,d.last_error,d.created_at,d.delivered_at
		FROM webhook_deliveries d LEFT JOIN webhooks w ON w.id=d.webhook_id
		WHERE ($1=0 OR d.webhook_id=$1) ORDER BY d.id DESC LIMIT $2`, wid, limit)
	if err != nil {
		fail(w, 500, "server_error", "查询失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, webhookID, attempts, lastCode, created, delivered int64
		var whName, event, payload, status, lastErr string
		if err := rows.Scan(&id, &webhookID, &whName, &event, &payload, &status, &attempts, &lastCode, &lastErr, &created, &delivered); err != nil {
			continue
		}
		items = append(items, map[string]any{"id": id, "webhook_id": webhookID, "webhook_name": whName, "event": event,
			"payload": payload, "status": status, "attempts": attempts, "last_code": lastCode, "last_error": lastErr,
			"created_at": created, "delivered_at": delivered})
	}
	ok(w, map[string]any{"items": items})
}

var _ = log.Printf
