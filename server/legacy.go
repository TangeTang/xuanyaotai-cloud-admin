package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

func legacyForbidden(w http.ResponseWriter) {
	writeJSON(w, 403, map[string]any{"ok": false, "code": "forbidden", "message": "无管理权限"})
}

func (s *Server) legacyAuth(w http.ResponseWriter, r *http.Request, need string) *Actor {
	actor := s.authenticate(r)
	if actor == nil {
		legacyForbidden(w)
		return nil
	}
	if !hasPerm(actor.Role, need) {
		legacyForbidden(w)
		return nil
	}
	return actor
}

// handleLegacyAdmin keeps the original /admin/<action>?token= API used by the CLI and old integrations.
func (s *Server) handleLegacyAdmin(w http.ResponseWriter, r *http.Request, action string) {
	ctx := r.Context()
	q := r.URL.Query()
	ip := clientIP(r)

	if action == "login" {
		username := strings.TrimSpace(q.Get("username"))
		if username == "" {
			username = s.legacyUser
		}
		password := q.Get("password")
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
			fail(w, 401, "totp_required", "该账号已启用两步验证，请使用新版管理后台登录")
			return
		}
		s.logins.Reset(ip, username)
		now := nowUnix()
		token := randHex(24)
		expires := now + 7*86400
		_, _ = s.db.Exec(ctx, `DELETE FROM sessions WHERE expires_at<$1`, now)
		_, err = s.db.Exec(ctx, `INSERT INTO sessions(token,username,admin_id,created_at,expires_at,ip,ua) VALUES($1,$2,$3,$4,$5,$6,$7)`,
			token, username, admin.ID, now, expires, ip, truncate(r.UserAgent(), 200))
		if err != nil {
			fail(w, 500, "server_error", "登录失败")
			return
		}
		_, _ = s.db.Exec(ctx, `UPDATE admins SET last_login_at=$1 WHERE id=$2`, now, admin.ID)
		s.addLog(ctx, "default", "login", "", "", ip, "管理员登录", username)
		ok(w, map[string]any{"token": token, "username": username, "expires_at": expires})
		return
	}

	need := "read"
	switch action {
	case "gen", "revoke", "enable", "reset", "renew", "delete":
		need = "card"
	case "plan_save", "plan_delete":
		need = "config"
	}
	actor := s.legacyAuth(w, r, need)
	if actor == nil {
		return
	}

	switch action {
	case "logout":
		for _, tok := range requestTokens(r) {
			if tok == "" || (s.adminToken != "" && safeEqual(tok, s.adminToken)) {
				continue
			}
			_, _ = s.db.Exec(ctx, `DELETE FROM sessions WHERE token=$1`, tok)
		}
		ok(w, nil)
	case "password":
		oldPw := q.Get("old_password")
		newPw := q.Get("new_password")
		admin, err := s.findAdminByUsername(ctx, actor.Name)
		if err != nil {
			fail(w, 404, "not_found", "账号不存在")
			return
		}
		valid := verifyPasswordHash(oldPw, admin.Salt, admin.PasswordHash, admin.Iters)
		if !valid {
			fail(w, 400, "bad_password", "当前密码不正确")
			return
		}
		if msg := validateAdminPassword(admin.Username, newPw); msg != "" {
			fail(w, 400, "weak_password", msg)
			return
		}
		salt := randHex(16)
		hash := hashPassword(newPw, salt, pbkdf2Iters)
		_, _ = s.db.Exec(ctx, `UPDATE admins SET password_hash=$1,salt=$2,iters=$3 WHERE id=$4`, hash, salt, pbkdf2Iters, admin.ID)
		_, _ = s.db.Exec(ctx, `DELETE FROM sessions WHERE username=$1`, admin.Username)
		s.addLog(ctx, "default", "password_change", "", "", ip, "管理员修改密码", actor.Name)
		ok(w, map[string]any{"message": "密码已修改，请重新登录"})
	case "stats":
		s.apiOverview(w, r)
	case "plans":
		rows, err := s.db.Query(ctx, `SELECT id,app_id,name,days,price,remark,status,created_at FROM plans ORDER BY id ASC`)
		if err != nil {
			fail(w, 500, "server_error", "查询失败")
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id, created int64
			var aid, name, remark string
			var days, status int
			var price float64
			if err := rows.Scan(&id, &aid, &name, &days, &price, &remark, &status, &created); err == nil {
				items = append(items, map[string]any{"id": id, "app_id": aid, "name": name, "days": days,
					"price": price, "remark": remark, "status": status, "created_at": created})
			}
		}
		ok(w, map[string]any{"plans": items})
	case "plan_save":
		name := truncate(strings.TrimSpace(q.Get("name")), 40)
		if name == "" {
			fail(w, 400, "bad_name", "套餐名称不能为空")
			return
		}
		days := int64(30)
		if raw := strings.TrimSpace(q.Get("days")); raw != "" {
			v, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || v < 0 {
				fail(w, 400, "bad_days", "有效天数不能小于 0")
				return
			}
			days = v
		}
		priceRaw := strings.TrimSpace(q.Get("price"))
		price := 0.0
		if priceRaw != "" {
			v, err := strconv.ParseFloat(priceRaw, 64)
			if err != nil {
				fail(w, 400, "bad_price", "价格格式错误")
				return
			}
			if v < 0 {
				fail(w, 400, "bad_price", "价格不能小于 0")
				return
			}
			price = v
		}
		remark := truncate(strings.TrimSpace(q.Get("remark")), 120)
		now := nowUnix()
		if raw := strings.TrimSpace(q.Get("id")); raw != "" {
			pid, _ := strconv.ParseInt(raw, 10, 64)
			if pid > 0 {
				var one int
				if err := s.db.QueryRow(ctx, `SELECT 1 FROM plans WHERE id=$1`, pid).Scan(&one); err != nil {
					fail(w, 404, "not_found", "套餐不存在")
					return
				}
				_, _ = s.db.Exec(ctx, `UPDATE plans SET name=$1,days=$2,price=$3,remark=$4 WHERE id=$5`, name, days, price, remark, pid)
				s.addLog(ctx, "default", "plan_save", "", "", ip, "修改套餐 "+name+" ("+strconv.FormatInt(days, 10)+"天)", actor.Name)
				ok(w, map[string]any{"id": pid})
				return
			}
		}
		var newID int64
		err := s.db.QueryRow(ctx, `INSERT INTO plans(name,days,price,remark,created_at) VALUES($1,$2,$3,$4,$5) RETURNING id`,
			name, days, price, remark, now).Scan(&newID)
		if err != nil {
			fail(w, 500, "server_error", "保存失败")
			return
		}
		s.addLog(ctx, "default", "plan_save", "", "", ip, "新增套餐 "+name+" ("+strconv.FormatInt(days, 10)+"天)", actor.Name)
		ok(w, map[string]any{"id": newID})
	case "plan_delete":
		pid, _ := strconv.ParseInt(strings.TrimSpace(q.Get("id")), 10, 64)
		if pid <= 0 {
			fail(w, 400, "bad_request", "参数错误")
			return
		}
		var name string
		if err := s.db.QueryRow(ctx, `SELECT name FROM plans WHERE id=$1`, pid).Scan(&name); err != nil {
			fail(w, 404, "not_found", "套餐不存在")
			return
		}
		_, _ = s.db.Exec(ctx, `DELETE FROM plans WHERE id=$1`, pid)
		s.addLog(ctx, "default", "plan_delete", "", "", ip, "删除套餐 "+name, actor.Name)
		ok(w, nil)
	case "gen":
		count := int64(1)
		if raw := strings.TrimSpace(q.Get("count")); raw != "" {
			if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
				count = v
			}
		}
		count = clamp(count, 1, 500)
		params := M{"count": count, "app_id": "default"}
		if raw := strings.TrimSpace(q.Get("plan_id")); raw != "" {
			if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v > 0 {
				params["plan_id"] = v
			}
		} else if raw := strings.TrimSpace(q.Get("days")); raw != "" {
			if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
				params["days"] = v
			}
		}
		if note := q.Get("note"); note != "" {
			params["note"] = note
		}
		res, ecode, emsg, status := s.generateCards(ctx, actor, ip, params, 500)
		if res == nil {
			fail(w, status, ecode, emsg)
			return
		}
		res["ok"] = true
		writeJSON(w, 200, res)
	case "list":
		f := cardFilter{
			AppID: queryStr(r, "app_id"), Status: queryStr(r, "status"), BatchNo: queryStr(r, "batch_no"),
			PlanID: queryInt(r, "plan_id", 0), Q: queryStr(r, "q"), Sort: queryStr(r, "sort"),
		}
		if _, hasPage := q["page"]; hasPage {
			f.Page = clamp(queryInt(r, "page", 1), 1, 1000000)
			f.PageSize = clamp(queryInt(r, "page_size", 20), 1, 200)
		} else if _, hasSize := q["page_size"]; hasSize {
			f.Page = 1
			f.PageSize = clamp(queryInt(r, "page_size", 20), 1, 200)
		} else {
			f.Page = 1
			f.PageSize = 5000
		}
		items, total, err := s.queryCards(ctx, f)
		if err != nil {
			fail(w, 500, "server_error", "查询失败")
			return
		}
		ok(w, map[string]any{"count": len(items), "total": total, "page": f.Page, "page_size": f.PageSize,
			"has_more": f.Page*f.PageSize < total, "keys": items})
	case "revoke", "enable", "reset", "renew", "delete":
		rawKey := q.Get("key")
		var days int64
		if action == "renew" {
			days, _ = strconv.ParseInt(strings.TrimSpace(q.Get("days")), 10, 64)
		}
		res, ecode, emsg, status := s.doCardAction(ctx, actor, ip, action, rawKey, M{"days": days})
		if res == nil {
			fail(w, status, ecode, emsg)
			return
		}
		res["ok"] = true
		writeJSON(w, 200, res)
	case "batches":
		s.apiBatchesList(w, r)
	case "logs":
		if q.Get("limit") != "" && q.Get("page_size") == "" {
			r2 := r.Clone(ctx)
			u := *r.URL
			vals := u.Query()
			vals.Set("page_size", vals.Get("limit"))
			u.RawQuery = vals.Encode()
			r2.URL = &u
			s.apiLogsList(w, r2)
			return
		}
		s.apiLogsList(w, r)
	case "export":
		s.apiCardsExport(w, r)
	default:
		writeJSON(w, 404, map[string]any{"ok": false, "message": "未知管理操作"})
	}
}

var _ = json.Valid
