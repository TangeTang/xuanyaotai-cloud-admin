package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

// ---------- API keys ----------

func (s *Server) apiKeysList(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "config")
	if actor == nil {
		return
	}
	rows, err := s.db.Query(r.Context(), `SELECT id,name,key_prefix,role,created_by,created_at,last_used_at,revoked FROM api_keys ORDER BY id DESC`)
	if err != nil {
		fail(w, 500, "server_error", "查询失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, created, lastUsed int64
		var name, prefix, role, createdBy string
		var revoked bool
		if err := rows.Scan(&id, &name, &prefix, &role, &createdBy, &created, &lastUsed, &revoked); err != nil {
			continue
		}
		items = append(items, map[string]any{"id": id, "name": name, "key_prefix": prefix, "role": role,
			"created_by": createdBy, "created_at": created, "last_used_at": lastUsed, "revoked": revoked})
	}
	ok(w, map[string]any{"items": items})
}

func (s *Server) apiKeysCreate(w http.ResponseWriter, r *http.Request) {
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
		fail(w, 400, "bad_name", "请填写密钥名称")
		return
	}
	role := strings.TrimSpace(m.Str("role"))
	if role != "admin" && role != "operator" && role != "viewer" {
		fail(w, 400, "bad_role", "API 密钥角色仅支持 admin / operator / viewer")
		return
	}
	fullKey := "qk_" + randHex(4) + "_" + randHex(24)
	prefix := fullKey[:11]
	sum := sha256.Sum256([]byte(fullKey))
	now := nowUnix()
	var id int64
	err = s.db.QueryRow(ctx, `INSERT INTO api_keys(name,key_prefix,key_hash,role,created_by,created_at)
		VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, truncate(name, 40), prefix, hex.EncodeToString(sum[:]), role, actor.Name, now).Scan(&id)
	if err != nil {
		fail(w, 500, "server_error", "创建失败")
		return
	}
	s.addLog(ctx, "default", "apikey_create", "", "", clientIP(r), "创建 API 密钥 "+name+" ("+role+")", actor.Name)
	ok(w, map[string]any{"id": id, "key": fullKey, "warning": "密钥仅显示一次，请立即保存"})
}

func (s *Server) apiKeysRevoke(w http.ResponseWriter, r *http.Request) {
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
	res, _ := s.db.Exec(ctx, `UPDATE api_keys SET revoked=TRUE WHERE id=$1`, id)
	if res.RowsAffected() == 0 {
		fail(w, 404, "not_found", "密钥不存在")
		return
	}
	s.addLog(ctx, "default", "apikey_revoke", "", "", clientIP(r), "吊销 API 密钥 #"+strconv.FormatInt(id, 10), actor.Name)
	ok(w, map[string]any{"message": "密钥已吊销"})
}

func (s *Server) apiKeysDelete(w http.ResponseWriter, r *http.Request) {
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
	res, _ := s.db.Exec(ctx, `DELETE FROM api_keys WHERE id=$1`, id)
	if res.RowsAffected() == 0 {
		fail(w, 404, "not_found", "密钥不存在")
		return
	}
	s.addLog(ctx, "default", "apikey_delete", "", "", clientIP(r), "删除 API 密钥 #"+strconv.FormatInt(id, 10), actor.Name)
	ok(w, map[string]any{"message": "密钥已删除"})
}

// ---------- announcements ----------

func (s *Server) apiAnnouncementsList(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	rows, err := s.db.Query(r.Context(), `SELECT id,app_id,title,content,level,pinned,published,starts_at,expires_at,created_by,created_at,updated_at
		FROM announcements ORDER BY pinned DESC, id DESC LIMIT 200`)
	if err != nil {
		fail(w, 500, "server_error", "查询失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, starts, expires, created, updated int64
		var aid, title, content, level, createdBy string
		var pinned, published bool
		if err := rows.Scan(&id, &aid, &title, &content, &level, &pinned, &published, &starts, &expires, &createdBy, &created, &updated); err != nil {
			continue
		}
		items = append(items, map[string]any{"id": id, "app_id": aid, "title": title, "content": content,
			"level": level, "pinned": pinned, "published": published, "starts_at": starts, "expires_at": expires,
			"created_by": createdBy, "created_at": created, "updated_at": updated})
	}
	ok(w, map[string]any{"items": items})
}

func (s *Server) apiAnnouncementsSave(w http.ResponseWriter, r *http.Request) {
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
	appID := strings.TrimSpace(m.Str("app_id"))
	if appID == "" {
		appID = "*"
	}
	title := strings.TrimSpace(m.Str("title"))
	content := strings.TrimSpace(m.Str("content"))
	level := strings.TrimSpace(m.Str("level"))
	if level != "warning" && level != "important" {
		level = "info"
	}
	pinned := m.Bool("pinned")
	published := m.Bool("published")
	startsAt := m.Int("starts_at")
	expiresAt := m.Int("expires_at")
	now := nowUnix()
	if title == "" {
		fail(w, 400, "bad_title", "公告标题不能为空")
		return
	}
	if id > 0 {
		res, _ := s.db.Exec(ctx, `UPDATE announcements SET app_id=$1,title=$2,content=$3,level=$4,pinned=$5,published=$6,starts_at=$7,expires_at=$8,updated_at=$9 WHERE id=$10`,
			appID, truncate(title, 80), truncate(content, 2000), level, pinned, published, startsAt, expiresAt, now, id)
		if res.RowsAffected() == 0 {
			fail(w, 404, "not_found", "公告不存在")
			return
		}
		s.addLog(ctx, appID, "announcement_save", "", "", clientIP(r), "修改公告 "+truncate(title, 40), actor.Name)
		ok(w, map[string]any{"id": id})
		return
	}
	var newID int64
	err = s.db.QueryRow(ctx, `INSERT INTO announcements(app_id,title,content,level,pinned,published,starts_at,expires_at,created_by,created_at,updated_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$10) RETURNING id`,
		appID, truncate(title, 80), truncate(content, 2000), level, pinned, published, startsAt, expiresAt, actor.Name, now).Scan(&newID)
	if err != nil {
		fail(w, 500, "server_error", "保存失败")
		return
	}
	s.addLog(ctx, appID, "announcement_save", "", "", clientIP(r), "发布公告 "+truncate(title, 40), actor.Name)
	ok(w, map[string]any{"id": newID})
}

func (s *Server) apiAnnouncementsDelete(w http.ResponseWriter, r *http.Request) {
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
	res, _ := s.db.Exec(ctx, `DELETE FROM announcements WHERE id=$1`, id)
	if res.RowsAffected() == 0 {
		fail(w, 404, "not_found", "公告不存在")
		return
	}
	s.addLog(ctx, "default", "announcement_delete", "", "", clientIP(r), "删除公告 #"+strconv.FormatInt(id, 10), actor.Name)
	ok(w, map[string]any{"message": "公告已删除"})
}

// ---------- remote commands ----------

var commandActions = []string{"clear_auth", "logout", "restart_app", "refresh_config", "update_notice", "custom"}

func (s *Server) apiCommandsList(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	ctx := r.Context()
	appID := queryStr(r, "app_id")
	status := queryStr(r, "status")
	page := clamp(queryInt(r, "page", 1), 1, 1000000)
	pageSize := clamp(queryInt(r, "page_size", 20), 1, 200)
	var total int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM commands WHERE ($1='' OR app_id=$1) AND ($2='' OR status=$2)`, appID, status).Scan(&total)
	rows, err := s.db.Query(ctx, `SELECT c.id,c.app_id,c.device,c.action,c.payload,c.status,c.result,c.created_by,c.created_at,c.delivered_at,c.acked_at,
		(SELECT COUNT(*) FROM command_receipts r WHERE r.command_id=c.id) receipts,
		(SELECT COUNT(*) FROM command_receipts r WHERE r.command_id=c.id AND r.acked_at>0) acks
		FROM commands c WHERE ($1='' OR c.app_id=$1) AND ($2='' OR c.status=$2)
		ORDER BY c.id DESC LIMIT $3 OFFSET $4`, appID, status, pageSize, (page-1)*pageSize)
	if err != nil {
		fail(w, 500, "server_error", "查询失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, created, delivered, acked, receipts, acks int64
		var aid, device, action, payload, cmdStatus, result, createdBy string
		if err := rows.Scan(&id, &aid, &device, &action, &payload, &cmdStatus, &result, &createdBy, &created,
			&delivered, &acked, &receipts, &acks); err != nil {
			continue
		}
		var p any
		_ = json.Unmarshal([]byte(payload), &p)
		items = append(items, map[string]any{"id": id, "app_id": aid, "device": device, "action": action, "payload": p,
			"status": cmdStatus, "result": result, "created_by": createdBy, "created_at": created,
			"delivered_at": delivered, "acked_at": acked, "receipts": receipts, "acks": acks})
	}
	ok(w, map[string]any{"items": items, "total": total, "page": page, "page_size": pageSize, "actions": commandActions})
}

func (s *Server) apiCommandsCreate(w http.ResponseWriter, r *http.Request) {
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
	appID := strings.TrimSpace(m.Str("app_id"))
	if appID == "" {
		appID = "default"
	}
	device := strings.TrimSpace(m.Str("device"))
	if device == "" {
		device = "*"
	}
	action := strings.TrimSpace(m.Str("action"))
	validAction := false
	for _, a := range commandActions {
		if a == action {
			validAction = true
			break
		}
	}
	if !validAction {
		fail(w, 400, "bad_action", "不支持的远程指令")
		return
	}
	payload := "{}"
	if pv, has := m["payload"]; has && pv != nil {
		switch t := pv.(type) {
		case string:
			if strings.TrimSpace(t) != "" {
				if json.Valid([]byte(t)) {
					payload = t
				} else {
					payload = jsonStr(map[string]any{"text": t})
				}
			}
		default:
			payload = jsonStr(t)
		}
	}
	now := nowUnix()
	var id int64
	err = s.db.QueryRow(ctx, `INSERT INTO commands(app_id,device,action,payload,status,created_by,created_at)
		VALUES($1,$2,$3,$4,'pending',$5,$6) RETURNING id`, appID, device, action, payload, actor.Name, now).Scan(&id)
	if err != nil {
		fail(w, 500, "server_error", "创建失败")
		return
	}
	target := device
	if device == "*" {
		target = "全部设备"
	}
	s.addLog(ctx, appID, "command_create", "", device, clientIP(r), "创建远程指令 "+action+" -> "+target, actor.Name)
	s.emitEvent(ctx, "command.created", map[string]any{"id": id, "app_id": appID, "device": device, "action": action, "by": actor.Name})
	ok(w, map[string]any{"id": id, "message": "远程指令已下发"})
}

func (s *Server) apiCommandsCancel(w http.ResponseWriter, r *http.Request) {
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
	res, _ := s.db.Exec(ctx, `UPDATE commands SET status='cancelled' WHERE id=$1 AND status IN ('pending','active')`, id)
	if res.RowsAffected() == 0 {
		fail(w, 404, "not_found", "指令不存在或已结束")
		return
	}
	s.addLog(ctx, "default", "command_cancel", "", "", clientIP(r), "取消远程指令 #"+strconv.FormatInt(id, 10), actor.Name)
	ok(w, map[string]any{"message": "指令已取消"})
}
