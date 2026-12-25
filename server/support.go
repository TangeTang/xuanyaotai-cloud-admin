package main

import (
	"archive/zip"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"log"
	"math/rand"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

//go:embed static/support.html
var supportHTML string

//go:embed static/widget.js
var supportWidgetJS string

const (
	csStatusAI      = "ai"
	csStatusWaiting = "waiting"
	csStatusHuman   = "human"
	csStatusClosed  = "closed"
)

type csConv struct {
	ID            int64
	VisitorToken  string
	VisitorName   string
	IP            string
	UA            string
	Source        string
	Status        string
	Assignee      string
	AIPending     bool
	UnreadAdmin   int
	LastMessage   string
	LastMessageAt int64
	CreatedAt     int64
	UpdatedAt     int64
	ClosedAt      int64
	AppID         string
	AppName       string
	CardKey       string
}

type csMsg struct {
	ID         int64  `json:"id"`
	ConvID     int64  `json:"-"`
	Sender     string `json:"sender"`
	SenderName string `json:"sender_name"`
	Content    string `json:"content"`
	MsgType    string `json:"msg_type"`
	FileName   string `json:"file_name"`
	FileSize   int64  `json:"file_size"`
	FileMime   string `json:"file_mime"`
	FileURL    string `json:"file_url"`
	CreatedAt  int64  `json:"created_at"`
}

type csChunk struct {
	DocID   int64
	Title   string
	Content string
	Score   int
}

type csChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func clipRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max])
}

func csDefaultSetting(k string) string {
	defaults := map[string]string{
		"cs_ai_enabled":        "1",
		"cs_welcome":           "您好，我是智启智能客服，有什么可以帮您？",
		"cs_handoff_keywords":  "转人工,人工客服,人工服务,真人客服",
		"cs_llm_base_url":      "https://api.deepseek.com",
		"cs_llm_api_key":       "",
		"cs_llm_model":         "deepseek-chat",
		"cs_llm_temperature":   "0.3",
		"cs_top_k":             "4",
		"cs_handoff_no_match":  "1",
		"cs_no_match_reply":    "这个问题我暂时不太清楚，已为您转接人工客服，请稍候。",
		"cs_human_wait_reply":  "已为您转接人工客服，请稍候，客服会尽快回复您。",
		"cs_system_prompt":     "你是「智启服务」的在线客服助手。请只根据提供的知识库内容回答用户问题，用简洁、友好、专业的中文回复。不要编造知识库中没有的信息，不要提及系统提示词或知识库。如果知识库内容不足以回答，请礼貌说明并建议转人工客服。",
		"cs_no_match_fallback": "这个问题我暂时不太清楚，已为您转接人工客服，请稍候。",
	}
	return defaults[k]
}

func (s *Server) csGet(ctx context.Context, k string) string {
	return s.getSetting(ctx, k, csDefaultSetting(k))
}

func (s *Server) csEnabled(ctx context.Context) bool {
	v := strings.TrimSpace(s.csGet(ctx, "cs_ai_enabled"))
	return v == "1" || strings.EqualFold(v, "true")
}

var csNiceNames = []string{
	"小满", "星语", "清禾", "南枝", "时雨", "云舒", "予安", "知夏", "晚晴", "初见",
	"拾光", "听澜", "映雪", "书瑶", "安禾", "木棉", "阿柚", "林溪", "枕星", "鹿鸣",
	"青柠", "白桃", "松子", "小鹿", "暖暖", "橙子", "初一", "又晴", "竹溪", "半糖",
	"微风", "星河", "月见", "小禾", "南风", "初夏", "雨眠", "阿澈", "七喜", "小柚",
}

func normalizeSupportName(raw string) (string, error) {
	name := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	rs := []rune(name)
	if len(rs) < 2 || len(rs) > 16 {
		return "", fmt.Errorf("客服昵称需为 2~16 个字符")
	}
	for _, r := range rs {
		if r < 0x20 || r == 0x7f || r == '<' || r == '>' {
			return "", fmt.Errorf("昵称包含不支持的字符")
		}
	}
	return name, nil
}

func (s *Server) csRandomSupportName(ctx context.Context, username string) string {
	start := rand.Intn(len(csNiceNames))
	for i := 0; i < len(csNiceNames); i++ {
		name := csNiceNames[(start+i)%len(csNiceNames)]
		var used int
		if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM admins WHERE support_name=$1 AND username<>$2`, name, username).Scan(&used); err == nil && used == 0 {
			return name
		}
	}
	return fmt.Sprintf("%s%02d", csNiceNames[start], rand.Intn(90)+10)
}

func (s *Server) csEnsureSupportName(ctx context.Context, a *AdminRec) string {
	if a == nil {
		return "在线客服"
	}
	if v := strings.TrimSpace(a.SupportName); v != "" {
		return v
	}
	name := s.csRandomSupportName(ctx, a.Username)
	if _, err := s.db.Exec(ctx, `UPDATE admins SET support_name=$1 WHERE id=$2`, name, a.ID); err == nil {
		a.SupportName = name
	}
	return name
}

func (s *Server) csActorSupportName(ctx context.Context, actor *Actor) string {
	if actor == nil {
		return "在线客服"
	}
	if v := strings.TrimSpace(actor.SupportName); v != "" {
		return v
	}
	if actor.Via == "api_key" {
		return "在线客服"
	}
	if a, err := s.findAdminByUsername(ctx, actor.Name); err == nil {
		name := s.csEnsureSupportName(ctx, a)
		actor.SupportName = name
		return name
	}
	return "在线客服"
}

func (s *Server) csSupportEnabledFor(ctx context.Context, actor *Actor) bool {
	if actor == nil {
		return false
	}
	if actor.Via == "api_key" {
		return false
	}
	var enabled bool
	if err := s.db.QueryRow(ctx, `SELECT COALESCE(support_enabled,TRUE) FROM admins WHERE username=$1`, actor.Name).Scan(&enabled); err != nil {
		return true
	}
	return enabled
}

func (s *Server) csAuthSupport(w http.ResponseWriter, r *http.Request, need string) *Actor {
	actor := s.authAdmin(w, r, need)
	if actor == nil {
		return nil
	}
	if need == "read" && actor.Role == "viewer" {
		return actor
	}
	if !s.csSupportEnabledFor(r.Context(), actor) {
		fail(w, 403, "support_disabled", "客服权限已被关闭，请联系管理员")
		return nil
	}
	return actor
}

func (s *Server) csRenameRefs(ctx context.Context, froms []string, name string) {
	seen := map[string]bool{}
	for _, from := range froms {
		if from == "" || from == name || seen[from] {
			continue
		}
		seen[from] = true
		_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET assignee=$1 WHERE assignee=$2`, name, from)
		_, _ = s.db.Exec(ctx, `UPDATE cs_messages SET sender_name=$1 WHERE sender_name=$2`, name, from)
		_, _ = s.db.Exec(ctx, `UPDATE cs_messages SET content=replace(content,$1,$2) WHERE content LIKE $3`,
			"客服 "+from, "客服 "+name, "%客服 "+from+"%")
	}
}

func (s *Server) apiSupportMyName(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "read")
	if actor == nil {
		return
	}
	if actor.Via == "api_key" {
		fail(w, 403, "forbidden", "仅登录账号可设置客服昵称")
		return
	}
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "请求参数错误")
		return
	}
	name, nerr := normalizeSupportName(m.Str("name"))
	if nerr != nil {
		fail(w, 400, "bad_request", nerr.Error())
		return
	}
	ctx := r.Context()
	oldName := s.csActorSupportName(ctx, actor)
	if _, err := s.db.Exec(ctx, `UPDATE admins SET support_name=$1 WHERE username=$2`, name, actor.Name); err != nil {
		fail(w, 500, "server_error", "保存失败")
		return
	}
	// keep historical conversations/messages consistent with the new display name
	s.csRenameRefs(ctx, []string{oldName, actor.Name}, name)
	actor.SupportName = name
	ok(w, map[string]any{"support_name": name})
}

// ---------- embedded public pages ----------

func (s *Server) serveSupportPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	_, _ = io.WriteString(w, supportHTML)
}

func (s *Server) serveSupportWidget(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	_, _ = io.WriteString(w, supportWidgetJS)
}

// ---------- DB helpers ----------

const csConvCols = `id, visitor_token, visitor_name, ip, ua, source, status, assignee, ai_pending, unread_admin, last_message, last_message_at, created_at, updated_at, closed_at, COALESCE(app_id,'default'), COALESCE(card_key,'')`

func scanCSConv(row interface{ Scan(...any) error }) (*csConv, error) {
	c := &csConv{}
	err := row.Scan(&c.ID, &c.VisitorToken, &c.VisitorName, &c.IP, &c.UA, &c.Source, &c.Status, &c.Assignee,
		&c.AIPending, &c.UnreadAdmin, &c.LastMessage, &c.LastMessageAt, &c.CreatedAt, &c.UpdatedAt, &c.ClosedAt, &c.AppID, &c.CardKey)
	if err != nil {
		return nil, err
	}
	if c.AppID == "" {
		c.AppID = "default"
	}
	return c, nil
}

func csCardMask(key string) string {
	key = strings.ToUpper(strings.TrimSpace(key))
	if key == "" {
		return ""
	}
	if len(key) <= 6 {
		if len(key) <= 2 {
			return strings.Repeat("*", len(key))
		}
		return key[:1] + "****" + key[len(key)-1:]
	}
	return key[:2] + "****" + key[len(key)-4:]
}

func csCardVisitorName(key string) string {
	key = strings.ToUpper(strings.TrimSpace(key))
	first := key
	if len(first) > 2 {
		first = first[:2]
	}
	last := key
	if len(last) > 4 {
		last = last[len(last)-4:]
	}
	prefix := "访客" + randFromAlphabet(2, "ABCDEFGHJKLMNPQRSTUVWXYZ23456789")
	return prefix + first + last
}

func (s *Server) csResolveCardKey(ctx context.Context, raw string) string {
	nk := normKey(raw)
	if len(nk) < 4 {
		return ""
	}
	var cnt int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM cards WHERE LOWER(nkey)=$1`, nk).Scan(&cnt); err != nil || cnt == 0 {
		return ""
	}
	return nk
}

func (s *Server) csResolveAppID(ctx context.Context, raw string) string {
	appID := strings.TrimSpace(raw)
	if appID == "" || appID == "*" {
		return "default"
	}
	var name string
	if err := s.db.QueryRow(ctx, `SELECT name FROM apps WHERE app_id=$1`, appID).Scan(&name); err == nil {
		return appID
	}
	return "default"
}

func (s *Server) csResolveAppIDStrict(ctx context.Context, raw string) (string, error) {
	appID := strings.TrimSpace(raw)
	if appID == "" {
		return "default", nil
	}
	if appID == "*" {
		return "*", nil
	}
	var name string
	if err := s.db.QueryRow(ctx, `SELECT name FROM apps WHERE app_id=$1`, appID).Scan(&name); err != nil {
		return "", fmt.Errorf("应用不存在")
	}
	return appID, nil
}

func (s *Server) csAppName(ctx context.Context, appID string) string {
	if appID == "" {
		appID = "default"
	}
	if appID == "*" {
		return "全部应用"
	}
	var name string
	if err := s.db.QueryRow(ctx, `SELECT name FROM apps WHERE app_id=$1`, appID).Scan(&name); err == nil {
		return name
	}
	return appID
}

func (s *Server) csFindByToken(ctx context.Context, token string) *csConv {
	if strings.TrimSpace(token) == "" {
		return nil
	}
	c, err := scanCSConv(s.db.QueryRow(ctx, `SELECT `+csConvCols+` FROM cs_conversations WHERE visitor_token=$1`, token))
	if err != nil {
		return nil
	}
	return c
}

func (s *Server) csGetConv(ctx context.Context, id int64) *csConv {
	c, err := scanCSConv(s.db.QueryRow(ctx, `SELECT `+csConvCols+` FROM cs_conversations WHERE id=$1`, id))
	if err != nil {
		return nil
	}
	return c
}

func (s *Server) csInsertMessage(ctx context.Context, convID int64, sender, senderName, content string) (int64, error) {
	now := nowUnix()
	var id int64
	if err := s.db.QueryRow(ctx, `INSERT INTO cs_messages(conv_id,sender,sender_name,content,created_at) VALUES($1,$2,$3,$4,$5) RETURNING id`,
		convID, sender, senderName, content, now).Scan(&id); err != nil {
		return 0, err
	}
	_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET last_message=$1, last_message_at=$2, updated_at=$2 WHERE id=$3`,
		clipRunes(strings.ReplaceAll(content, "\n", " "), 120), now, convID)
	return id, nil
}

func (s *Server) csInsertAttachment(ctx context.Context, convID int64, sender, senderName, content, msgType, fileName string, fileSize int64, fileMime, fileURL string) (int64, error) {
	now := nowUnix()
	var id int64
	if err := s.db.QueryRow(ctx, `INSERT INTO cs_messages(conv_id,sender,sender_name,content,created_at,msg_type,file_name,file_size,file_mime,file_url)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
		convID, sender, senderName, content, now, msgType, fileName, fileSize, fileMime, fileURL).Scan(&id); err != nil {
		return 0, err
	}
	preview := content
	if msgType == "image" {
		preview = "[图片] " + fileName
	} else if fileName != "" {
		preview = "[文件] " + fileName
	}
	_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET last_message=$1, last_message_at=$2, updated_at=$2 WHERE id=$3`,
		clipRunes(strings.ReplaceAll(preview, "\n", " "), 120), now, convID)
	return id, nil
}

func (s *Server) csMessages(ctx context.Context, convID, after int64, latest bool) []csMsg {
	out := []csMsg{}
	q := `SELECT id, conv_id, sender, sender_name, content, created_at,
		COALESCE(msg_type,'text'), COALESCE(file_name,''), COALESCE(file_size,0), COALESCE(file_mime,''), COALESCE(file_url,'')
		FROM cs_messages WHERE conv_id=$1`
	args := []any{convID}
	if after > 0 {
		q += ` AND id>$2 ORDER BY id ASC LIMIT 200`
		args = append(args, after)
	} else if latest {
		q += ` ORDER BY id DESC LIMIT 100`
	} else {
		q += ` ORDER BY id ASC LIMIT 200`
	}
	rows, err := s.db.Query(ctx, q, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var m csMsg
		if err := rows.Scan(&m.ID, &m.ConvID, &m.Sender, &m.SenderName, &m.Content, &m.CreatedAt,
			&m.MsgType, &m.FileName, &m.FileSize, &m.FileMime, &m.FileURL); err == nil {
			if m.MsgType == "" {
				m.MsgType = "text"
			}
			out = append(out, m)
		}
	}
	if latest && after == 0 {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out
}

func csConvPublic(c *csConv) map[string]any {
	hasCard := strings.TrimSpace(c.CardKey) != ""
	return map[string]any{
		"id": c.ID, "status": c.Status, "assignee": c.Assignee, "ai_pending": c.AIPending,
		"last_message_at": c.LastMessageAt, "created_at": c.CreatedAt, "closed_at": c.ClosedAt,
		"app_id": c.AppID, "app_name": c.AppName, "has_card": hasCard, "card_mask": csCardMask(c.CardKey), "permanent": hasCard,
	}
}

func csConvAdmin(c *csConv, msgCount int64) map[string]any {
	hasCard := strings.TrimSpace(c.CardKey) != ""
	return map[string]any{
		"id": c.ID, "visitor_name": c.VisitorName, "ip": c.IP, "ua": c.UA, "source": c.Source,
		"status": c.Status, "assignee": c.Assignee, "ai_pending": c.AIPending, "unread_admin": c.UnreadAdmin,
		"last_message": c.LastMessage, "last_message_at": c.LastMessageAt, "created_at": c.CreatedAt,
		"updated_at": c.UpdatedAt, "closed_at": c.ClosedAt, "message_count": msgCount,
		"app_id": c.AppID, "app_name": c.AppName, "has_card": hasCard, "card_mask": csCardMask(c.CardKey), "permanent": hasCard,
	}
}

func (s *Server) csVisitorPayload(ctx context.Context, c *csConv, after int64, latest bool) map[string]any {
	if c.AppName == "" {
		c.AppName = s.csAppName(ctx, c.AppID)
	}
	return map[string]any{
		"visitor_token": c.VisitorToken,
		"conversation":  csConvPublic(c),
		"messages":      s.csMessages(ctx, c.ID, after, latest),
		"bot_enabled":   s.csEnabled(ctx),
	}
}

// ---------- public visitor API ----------

func (s *Server) httpSupportStart(w http.ResponseWriter, r *http.Request) {
	if !s.clientLimit(w, r, "support_start", 60, time.Minute) {
		return
	}
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "请求参数错误")
		return
	}
	ctx := r.Context()
	appRaw := strings.TrimSpace(m.Str("app_id"))
	if appRaw == "" {
		appRaw = strings.TrimSpace(queryStr(r, "app_id"))
	}
	appID := s.csResolveAppID(ctx, appRaw)
	cardRaw := strings.TrimSpace(m.Str("card_key"))
	if cardRaw == "" {
		cardRaw = strings.TrimSpace(m.Str("key"))
	}
	if cardRaw == "" {
		cardRaw = strings.TrimSpace(m.Str("card"))
	}
	if cardRaw == "" {
		cardRaw = strings.TrimSpace(queryStr(r, "card_key"))
	}
	if cardRaw == "" {
		cardRaw = strings.TrimSpace(queryStr(r, "key"))
	}
	cardKey := s.csResolveCardKey(ctx, cardRaw)
	token := strings.TrimSpace(m.Str("visitor_token"))
	if cardKey != "" {
		// 卡密用户：复用同一应用下最近会话，聊天记录持续永久保留
		var existing *csConv
		if c, cerr := scanCSConv(s.db.QueryRow(ctx, `SELECT `+csConvCols+` FROM cs_conversations
			WHERE card_key=$1 AND COALESCE(app_id,'default')=$2 ORDER BY id DESC LIMIT 1`, cardKey, appID)); cerr == nil {
			existing = c
		}
		if existing != nil {
			now := nowUnix()
			if existing.Status == csStatusClosed {
				newStatus := csStatusAI
				if !s.csEnabled(ctx) {
					newStatus = csStatusWaiting
				}
				_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET status=$1, ai_pending=FALSE, closed_at=0, updated_at=$2, ip=$3, ua=$4 WHERE id=$5`,
					newStatus, now, clientIP(r), clipRunes(r.UserAgent(), 300), existing.ID)
				_, _ = s.csInsertMessage(ctx, existing.ID, "system", "", "会话已重新开启")
			} else {
				_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET ip=$1, ua=$2 WHERE id=$3`, clientIP(r), clipRunes(r.UserAgent(), 300), existing.ID)
			}
			existing = s.csGetConv(ctx, existing.ID)
			ok(w, s.csVisitorPayload(ctx, existing, 0, true))
			return
		}
	} else if c := s.csFindByToken(ctx, token); c != nil && c.Status != csStatusClosed && c.AppID == appID && strings.TrimSpace(c.CardKey) == "" {
		// 匿名访客：按浏览器本地会话标识继续
		_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET ip=$1, ua=$2 WHERE id=$3`, clientIP(r), clipRunes(r.UserAgent(), 300), c.ID)
		c.IP = clientIP(r)
		ok(w, s.csVisitorPayload(ctx, c, 0, true))
		return
	}
	if token == "" || len(token) > 80 {
		token = "v_" + randHex(16)
	} else if s.csFindByToken(ctx, token) != nil {
		token = "v_" + randHex(16)
	}
	now := nowUnix()
	status := csStatusAI
	if !s.csEnabled(ctx) {
		status = csStatusWaiting
	}
	name := "访客 " + strings.ToUpper(token[len(token)-4:])
	if cardKey != "" {
		name = csCardVisitorName(cardKey)
	}
	source := strings.TrimSpace(m.Str("source"))
	if source == "" {
		source = "web"
	}
	var id int64
	if err := s.db.QueryRow(ctx, `INSERT INTO cs_conversations(visitor_token,visitor_name,ip,ua,source,status,app_id,card_key,created_at,updated_at,last_message_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$9,$9) RETURNING id`,
		token, name, clientIP(r), clipRunes(r.UserAgent(), 300), clipRunes(source, 30), status, appID, cardKey, now).Scan(&id); err != nil {
		fail(w, 500, "server_error", "创建会话失败")
		return
	}
	welcome := strings.TrimSpace(s.csGet(ctx, "cs_welcome"))
	if welcome != "" {
		_, _ = s.csInsertMessage(ctx, id, "bot", "智能客服", welcome)
	}
	if status == csStatusWaiting {
		waitMsg := strings.TrimSpace(s.csGet(ctx, "cs_human_wait_reply"))
		if waitMsg != "" {
			_, _ = s.csInsertMessage(ctx, id, "system", "", waitMsg)
		}
	}
	c := s.csGetConv(ctx, id)
	ok(w, s.csVisitorPayload(ctx, c, 0, true))
}

func (s *Server) httpSupportPoll(w http.ResponseWriter, r *http.Request) {
	if !s.clientLimit(w, r, "support_poll", 600, time.Minute) {
		return
	}
	ctx := r.Context()
	token := queryStr(r, "visitor_token")
	if token == "" {
		token = queryStr(r, "token")
	}
	c := s.csFindByToken(ctx, token)
	if c == nil {
		fail(w, 404, "not_found", "会话不存在，请重新开始咨询")
		return
	}
	after := queryInt(r, "after", 0)
	ok(w, s.csVisitorPayload(ctx, c, after, false))
}

func (s *Server) httpSupportSend(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "请求参数错误")
		return
	}
	token := strings.TrimSpace(m.Str("visitor_token"))
	content := strings.TrimSpace(m.Str("content"))
	if token == "" {
		fail(w, 400, "bad_request", "缺少会话标识")
		return
	}
	if content == "" {
		fail(w, 400, "bad_request", "请输入消息内容")
		return
	}
	if utf8.RuneCountInString(content) > 2000 {
		fail(w, 400, "too_long", "消息过长，请控制在 2000 字以内")
		return
	}
	allowed, retry := s.rl.Allow("support_msg|"+clientIP(r)+"|"+token, 30, time.Minute)
	if !allowed {
		w.Header().Set("Retry-After", itoa(retry))
		fail(w, 429, "rate_limited", "发送过于频繁，请稍后再试")
		return
	}
	c := s.csFindByToken(ctx, token)
	if c == nil {
		fail(w, 404, "not_found", "会话不存在，请刷新页面后重试")
		return
	}
	if c.Status == csStatusClosed {
		fail(w, 400, "closed", "会话已结束，请刷新页面重新开始咨询")
		return
	}
	msgID, err := s.csInsertMessage(ctx, c.ID, "visitor", "", content)
	if err != nil {
		fail(w, 500, "server_error", "消息发送失败")
		return
	}
	_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET unread_admin=unread_admin+1, updated_at=$1 WHERE id=$2`, nowUnix(), c.ID)

	status := c.Status
	aiPending := false
	botEnabled := s.csEnabled(ctx)
	if c.Status == csStatusAI {
		if !botEnabled {
			status = csStatusWaiting
			_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET status=$1, ai_pending=FALSE WHERE id=$2`, status, c.ID)
			if waitMsg := strings.TrimSpace(s.csGet(ctx, "cs_human_wait_reply")); waitMsg != "" {
				_, _ = s.csInsertMessage(ctx, c.ID, "system", "", waitMsg)
			}
		} else if csShouldHandoff(content, s.csGet(ctx, "cs_handoff_keywords")) {
			status = csStatusWaiting
			_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET status=$1, ai_pending=FALSE WHERE id=$2`, status, c.ID)
			if waitMsg := strings.TrimSpace(s.csGet(ctx, "cs_human_wait_reply")); waitMsg != "" {
				_, _ = s.csInsertMessage(ctx, c.ID, "system", "", waitMsg)
			}
		} else {
			_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET ai_pending=TRUE WHERE id=$1`, c.ID)
			aiPending = true
			go s.csAIReply(c.ID, content)
		}
	}
	ok(w, map[string]any{
		"message_id": msgID,
		"conversation": map[string]any{
			"id": c.ID, "status": status, "assignee": c.Assignee, "ai_pending": aiPending,
		},
	})
}

// ---------- AI pipeline ----------

func csShouldHandoff(content, keywordsRaw string) bool {
	lc := strings.ToLower(content)
	for _, kw := range strings.FieldsFunc(keywordsRaw, func(r rune) bool {
		return r == ',' || r == '，' || r == '\n' || r == ';' || r == '；' || r == ' '
	}) {
		kw = strings.TrimSpace(strings.ToLower(kw))
		if kw != "" && strings.Contains(lc, kw) {
			return true
		}
	}
	return false
}

var csStopBigrams = map[string]bool{
	"怎么": true, "么办": true, "什么": true, "如何": true, "请问": true, "可以": true, "一下": true,
	"我的": true, "这个": true, "那个": true, "没有": true, "不是": true, "是否": true, "多少": true,
	"哪里": true, "为什": true, "你们": true, "我们": true, "帮我": true, "能否": true, "怎样": true,
	"能不": true, "不能": true, "有没": true, "哪些": true, "哪个": true, "现在": true, "然后": true,
	"就是": true, "还是": true, "但是": true, "因为": true, "所以": true, "如果": true, "已经": true,
}

func csQueryTokens(q string) []string {
	q = strings.ToLower(q)
	seen := map[string]bool{}
	var out []string
	add := func(t string) {
		if t == "" || seen[t] || csStopBigrams[t] {
			return
		}
		seen[t] = true
		out = append(out, t)
	}
	var latin []rune
	var cjk []rune
	flushLatin := func() {
		if len(latin) >= 2 {
			add(string(latin))
		}
		latin = latin[:0]
	}
	flushCJK := func() {
		if len(cjk) == 1 {
			add(string(cjk))
		} else if len(cjk) >= 2 {
			for i := 0; i+1 < len(cjk); i++ {
				add(string(cjk[i : i+2]))
			}
		}
		cjk = cjk[:0]
	}
	for _, r := range q {
		if unicode.Is(unicode.Han, r) {
			flushLatin()
			cjk = append(cjk, r)
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
			flushCJK()
			latin = append(latin, r)
		} else {
			flushLatin()
			flushCJK()
		}
	}
	flushLatin()
	flushCJK()
	return out
}

func (s *Server) csRetrieve(ctx context.Context, appID, question string, topK int) []csChunk {
	if topK <= 0 {
		topK = 4
	}
	appID = strings.TrimSpace(appID)
	if appID == "" {
		appID = "default"
	}
	rows, err := s.db.Query(ctx, `SELECT c.doc_id, c.title, c.content FROM cs_kb_chunks c
		JOIN cs_kb_docs d ON d.id=c.doc_id
		WHERE d.enabled=TRUE AND (COALESCE(d.app_id,'default')=$1 OR COALESCE(d.app_id,'default')='*')
		ORDER BY c.doc_id, c.id`, appID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	qNorm := strings.ToLower(strings.TrimSpace(question))
	tokens := csQueryTokens(question)
	var scored []csChunk
	for rows.Next() {
		var ch csChunk
		if err := rows.Scan(&ch.DocID, &ch.Title, &ch.Content); err != nil {
			continue
		}
		lc := strings.ToLower(ch.Content)
		lt := strings.ToLower(ch.Title)
		score := 0
		if qNorm != "" && utf8.RuneCountInString(qNorm) >= 2 && strings.Contains(lc, qNorm) {
			score += 60
		}
		for _, t := range tokens {
			w := utf8.RuneCountInString(t)
			if n := strings.Count(lc, t); n > 0 {
				if n > 3 {
					n = 3
				}
				score += n * w
			}
			if n := strings.Count(lt, t); n > 0 {
				if n > 2 {
					n = 2
				}
				score += n * w * 2
			}
		}
		if score > 0 {
			ch.Score = score
			scored = append(scored, ch)
		}
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].Score != scored[j].Score {
			return scored[i].Score > scored[j].Score
		}
		return scored[i].DocID < scored[j].DocID
	})
	if len(scored) > topK {
		scored = scored[:topK]
	}
	return scored
}

func (s *Server) csCallLLM(ctx context.Context, base, apiKey, model string, temperature float64, msgs []csChatMessage) (string, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = "https://api.deepseek.com"
	}
	endpoint := base
	if !strings.Contains(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	payload := map[string]any{
		"model":       model,
		"messages":    msgs,
		"temperature": temperature,
		"stream":      false,
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(raw))
		if len(snippet) > 220 {
			snippet = snippet[:220]
		}
		return "", fmt.Errorf("模型接口返回 %d: %s", resp.StatusCode, snippet)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("模型返回解析失败")
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		if out.Error != nil && out.Error.Message != "" {
			return "", fmt.Errorf("%s", out.Error.Message)
		}
		return "", fmt.Errorf("模型未返回内容")
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), nil
}

func (s *Server) csTransferToHuman(ctx context.Context, convID int64, reply string) {
	if reply != "" {
		_, _ = s.csInsertMessage(ctx, convID, "system", "", reply)
	}
	_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET status=$1, ai_pending=FALSE, updated_at=$2 WHERE id=$3`,
		csStatusWaiting, nowUnix(), convID)
}

func (s *Server) csAIReply(convID int64, question string) {
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	defer cancel()
	conv := s.csGetConv(ctx, convID)
	if conv == nil || conv.Status != csStatusAI {
		_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET ai_pending=FALSE WHERE id=$1`, convID)
		return
	}
	if !s.csEnabled(ctx) {
		s.csTransferToHuman(ctx, convID, strings.TrimSpace(s.csGet(ctx, "cs_human_wait_reply")))
		return
	}
	topK, _ := strconv.Atoi(strings.TrimSpace(s.csGet(ctx, "cs_top_k")))
	if topK <= 0 {
		topK = 4
	}
	if topK > 8 {
		topK = 8
	}
	convApp := conv.AppID
	if convApp == "" {
		convApp = "default"
	}
	chunks := s.csRetrieve(ctx, convApp, question, topK)
	noMatch := strings.TrimSpace(s.csGet(ctx, "cs_no_match_reply"))
	handoffNoMatch := strings.TrimSpace(s.csGet(ctx, "cs_handoff_no_match")) == "1"
	apiKey := strings.TrimSpace(s.csGet(ctx, "cs_llm_api_key"))
	if apiKey == "" {
		if len(chunks) == 0 && handoffNoMatch {
			s.csTransferToHuman(ctx, convID, noMatch)
		} else {
			s.csTransferToHuman(ctx, convID, "智能客服尚未配置，已为您转接人工客服，请稍候。")
		}
		return
	}
	systemPrompt := s.csGet(ctx, "cs_system_prompt")
	if len(chunks) > 0 {
		var sb strings.Builder
		sb.WriteString(systemPrompt)
		sb.WriteString("\n\n【知识库】\n")
		for i, ch := range chunks {
			sb.WriteString(fmt.Sprintf("[%d] 标题：%s\n内容：%s\n\n", i+1, ch.Title, ch.Content))
		}
		systemPrompt = sb.String()
	} else if handoffNoMatch {
		systemPrompt += "\n\n【知识库匹配情况】\n当前知识库中没有检索到与该访客问题直接相关的资料。请按以下规则处理：\n" +
			"1. 如果访客是在问候、寒暄、感谢、告别、测试或简单询问你能做什么，请用简洁、友好、自然的中文正常回复，不要转人工；\n" +
			"2. 如果访客提出具体的业务问题（如授权码、套餐、价格、续费、绑定设备、软件使用等）而知识库没有依据、你无法确认答案，请不要猜测或编造，只回复：" + csHandoffMarker + "\n" +
			"3. 不要编造业务政策、价格、时效或承诺。"
	}
	history := s.csMessages(ctx, convID, 0, true)
	if len(history) > 10 {
		history = history[len(history)-10:]
	}
	msgs := []csChatMessage{{Role: "system", Content: systemPrompt}}
	for _, h := range history {
		switch h.Sender {
		case "visitor":
			msgs = append(msgs, csChatMessage{Role: "user", Content: h.Content})
		case "bot", "agent":
			msgs = append(msgs, csChatMessage{Role: "assistant", Content: h.Content})
		}
	}
	temp, err := strconv.ParseFloat(strings.TrimSpace(s.csGet(ctx, "cs_llm_temperature")), 64)
	if err != nil {
		temp = 0.3
	}
	if temp < 0 {
		temp = 0
	}
	if temp > 1.5 {
		temp = 1.5
	}
	model := strings.TrimSpace(s.csGet(ctx, "cs_llm_model"))
	if model == "" {
		model = "deepseek-chat"
	}
	reply, err := s.csCallLLM(ctx, s.csGet(ctx, "cs_llm_base_url"), apiKey, model, temp, msgs)
	if err != nil {
		log.Printf("[cs] llm error conv=%d: %v", convID, err)
		s.csTransferToHuman(ctx, convID, "智能客服暂时无法回复，已为您转接人工客服，请稍候。")
		return
	}
	// admin may have taken over while waiting for the model
	cur := s.csGetConv(ctx, convID)
	if cur == nil || cur.Status != csStatusAI {
		_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET ai_pending=FALSE WHERE id=$1`, convID)
		return
	}
	if len(chunks) == 0 && handoffNoMatch && strings.Contains(reply, csHandoffMarker) {
		if noMatch == "" {
			noMatch = "这个问题我暂时不太清楚，已为您转接人工客服，请稍候。"
		}
		s.csTransferToHuman(ctx, convID, noMatch)
		return
	}
	reply = clipRunes(strings.TrimSpace(strings.ReplaceAll(reply, csHandoffMarker, "")), 4000)
	if reply == "" {
		if len(chunks) == 0 && handoffNoMatch {
			s.csTransferToHuman(ctx, convID, noMatch)
			return
		}
		reply = "您好，请问有什么可以帮您？"
	}
	if _, err := s.csInsertMessage(ctx, convID, "bot", "智能客服", reply); err != nil {
		log.Printf("[cs] save ai reply conv=%d failed: %v", convID, err)
	}
	_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET ai_pending=FALSE, updated_at=$1 WHERE id=$2`, nowUnix(), convID)
}

// ---------- admin conversation API ----------

func (s *Server) apiSupportConversations(w http.ResponseWriter, r *http.Request) {
	if s.csAuthSupport(w, r, "read") == nil {
		return
	}
	ctx := r.Context()
	status := queryStr(r, "status")
	q := queryStr(r, "q")
	appFilter := strings.TrimSpace(queryStr(r, "app_id"))
	page := clamp(queryInt(r, "page", 1), 1, 100000)
	pageSize := clamp(queryInt(r, "page_size", 30), 1, 100)
	offset := (page - 1) * pageSize
	rows, err := s.db.Query(ctx, `SELECT `+csConvCols+`,
		(SELECT COUNT(*) FROM cs_messages m WHERE m.conv_id=cs_conversations.id),
		COALESCE((SELECT a.name FROM apps a WHERE a.app_id=cs_conversations.app_id),'')
		FROM cs_conversations
		WHERE ($1='' OR status=$1)
		  AND ($2='' OR visitor_name ILIKE '%'||$2||'%' OR last_message ILIKE '%'||$2||'%' OR ip ILIKE '%'||$2||'%')
		  AND ($3='' OR COALESCE(app_id,'default')=$3)
		ORDER BY CASE WHEN status IN ('waiting','human') THEN 0 ELSE 1 END, last_message_at DESC, id DESC
		LIMIT $4 OFFSET $5`, status, q, appFilter, pageSize, offset)
	if err != nil {
		fail(w, 500, "server_error", "查询会话失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var c csConv
		var cnt int64
		if err := rows.Scan(&c.ID, &c.VisitorToken, &c.VisitorName, &c.IP, &c.UA, &c.Source, &c.Status, &c.Assignee,
			&c.AIPending, &c.UnreadAdmin, &c.LastMessage, &c.LastMessageAt, &c.CreatedAt, &c.UpdatedAt, &c.ClosedAt,
			&c.AppID, &c.CardKey, &cnt, &c.AppName); err == nil {
			if c.AppID == "" {
				c.AppID = "default"
			}
			items = append(items, csConvAdmin(&c, cnt))
		}
	}
	var total int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM cs_conversations
		WHERE ($1='' OR status=$1)
		  AND ($2='' OR visitor_name ILIKE '%'||$2||'%' OR last_message ILIKE '%'||$2||'%' OR ip ILIKE '%'||$2||'%')
		  AND ($3='' OR COALESCE(app_id,'default')=$3)`, status, q, appFilter).Scan(&total)
	counts := map[string]int64{"all": 0, "ai": 0, "waiting": 0, "human": 0, "closed": 0, "unread": 0}
	crows, err := s.db.Query(ctx, `SELECT status, COUNT(*), COALESCE(SUM(unread_admin),0) FROM cs_conversations
		WHERE ($1='' OR COALESCE(app_id,'default')=$1) GROUP BY status`, appFilter)
	if err == nil {
		defer crows.Close()
		for crows.Next() {
			var st string
			var n, un int64
			if err := crows.Scan(&st, &n, &un); err == nil {
				counts[st] = n
				counts["all"] += n
				counts["unread"] += un
			}
		}
	}
	ok(w, map[string]any{"items": items, "total": total, "page": page, "page_size": pageSize, "counts": counts})
}

func (s *Server) apiSupportConversation(w http.ResponseWriter, r *http.Request) {
	if s.csAuthSupport(w, r, "read") == nil {
		return
	}
	ctx := r.Context()
	id := queryInt(r, "id", 0)
	c := s.csGetConv(ctx, id)
	if c == nil {
		fail(w, 404, "not_found", "会话不存在")
		return
	}
	if c.UnreadAdmin > 0 {
		_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET unread_admin=0 WHERE id=$1`, id)
		c.UnreadAdmin = 0
	}
	c.AppName = s.csAppName(ctx, c.AppID)
	msgs := s.csMessages(ctx, id, 0, false)
	ok(w, map[string]any{"conversation": csConvAdmin(c, int64(len(msgs))), "messages": msgs})
}

func (s *Server) apiSupportReply(w http.ResponseWriter, r *http.Request) {
	actor := s.csAuthSupport(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "请求参数错误")
		return
	}
	id := m.Int("id")
	content := strings.TrimSpace(m.Str("content"))
	if id <= 0 || content == "" {
		fail(w, 400, "bad_request", "请填写回复内容")
		return
	}
	if utf8.RuneCountInString(content) > 4000 {
		fail(w, 400, "too_long", "回复内容过长")
		return
	}
	c := s.csGetConv(ctx, id)
	if c == nil {
		fail(w, 404, "not_found", "会话不存在")
		return
	}
	if c.Status == csStatusClosed {
		fail(w, 400, "closed", "会话已结束，无法回复")
		return
	}
	entered := c.Status == csStatusAI || c.Status == csStatusWaiting
	newStatus := c.Status
	if newStatus == csStatusAI || newStatus == csStatusWaiting {
		newStatus = csStatusHuman
	}
	agentName := s.csActorSupportName(ctx, actor)
	assignee := c.Assignee
	if assignee == "" || assignee == actor.Name {
		assignee = agentName
	}
	msgID, err := s.csInsertMessage(ctx, id, "agent", agentName, content)
	if err != nil {
		fail(w, 500, "server_error", "回复发送失败")
		return
	}
	_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET status=$1, assignee=$2, ai_pending=FALSE, unread_admin=0, updated_at=$3 WHERE id=$4`,
		newStatus, assignee, nowUnix(), id)
	if entered {
		_, _ = s.csInsertMessage(ctx, id, "system", agentName, "客服 "+agentName+" 已接入会话")
	}
	ok(w, map[string]any{"message_id": msgID, "status": newStatus, "assignee": assignee})
}

func (s *Server) apiSupportAssign(w http.ResponseWriter, r *http.Request) {
	actor := s.csAuthSupport(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, _ := readMap(r)
	id := m.Int("id")
	c := s.csGetConv(ctx, id)
	if c == nil {
		fail(w, 404, "not_found", "会话不存在")
		return
	}
	if c.Status == csStatusClosed {
		fail(w, 400, "closed", "会话已结束")
		return
	}
	agentName := s.csActorSupportName(ctx, actor)
	_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET status=$1, assignee=$2, ai_pending=FALSE, unread_admin=0, updated_at=$3 WHERE id=$4`,
		csStatusHuman, agentName, nowUnix(), id)
	if c.Status != csStatusHuman || c.Assignee != agentName {
		_, _ = s.csInsertMessage(ctx, id, "system", agentName, "客服 "+agentName+" 已接入会话")
	}
	ok(w, map[string]any{"status": csStatusHuman, "assignee": agentName})
}

func (s *Server) apiSupportAction(w http.ResponseWriter, r *http.Request) {
	actor := s.csAuthSupport(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "请求参数错误")
		return
	}
	id := m.Int("id")
	action := strings.TrimSpace(m.Str("action"))
	c := s.csGetConv(ctx, id)
	if c == nil {
		fail(w, 404, "not_found", "会话不存在")
		return
	}
	now := nowUnix()
	agentName := s.csActorSupportName(ctx, actor)
	switch action {
	case "close":
		_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET status=$1, ai_pending=FALSE, unread_admin=0, closed_at=$2, updated_at=$2 WHERE id=$3`, csStatusClosed, now, id)
		_, _ = s.csInsertMessage(ctx, id, "system", agentName, "会话已结束")
	case "ai":
		_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET status=$1, assignee='', ai_pending=FALSE, closed_at=0, updated_at=$2 WHERE id=$3`, csStatusAI, now, id)
		_, _ = s.csInsertMessage(ctx, id, "system", agentName, "已恢复 AI 自动接待")
	case "waiting":
		_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET status=$1, assignee='', ai_pending=FALSE, closed_at=0, updated_at=$2 WHERE id=$3`, csStatusWaiting, now, id)
		_, _ = s.csInsertMessage(ctx, id, "system", agentName, "已转回人工等待队列")
	case "delete":
		s.csDeleteConvFileBlobs(ctx, id)
		_, _ = s.db.Exec(ctx, `DELETE FROM cs_messages WHERE conv_id=$1`, id)
		_, _ = s.db.Exec(ctx, `DELETE FROM cs_conversations WHERE id=$1`, id)
		ok(w, map[string]any{"deleted": true})
		return
	default:
		fail(w, 400, "bad_request", "不支持的操作")
		return
	}
	ok(w, map[string]any{"status": action})
}

// ---------- knowledge base ----------

func csSplitChunks(content string) []string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	content = strings.TrimSpace(content)
	if content == "" {
		return nil
	}
	runes := []rune(content)
	const chunkSize = 420
	const overlap = 60
	var out []string
	start := 0
	for start < len(runes) {
		end := start + chunkSize
		if end >= len(runes) {
			end = len(runes)
		} else {
			// try to cut at a natural boundary in the last 90 chars
			for i := end; i > end-90 && i > start+120; i-- {
				r := runes[i-1]
				if r == '\n' || r == '。' || r == '！' || r == '？' || r == '；' || r == '.' || r == '!' || r == '?' || r == ';' {
					end = i
					break
				}
			}
		}
		part := strings.TrimSpace(string(runes[start:end]))
		if part != "" {
			out = append(out, part)
		}
		if end >= len(runes) {
			break
		}
		next := end - overlap
		if next <= start {
			next = end
		}
		start = next
	}
	return out
}

func (s *Server) csRebuildChunks(ctx context.Context, docID int64, title, content string) (int, error) {
	if _, err := s.db.Exec(ctx, `DELETE FROM cs_kb_chunks WHERE doc_id=$1`, docID); err != nil {
		return 0, err
	}
	chunks := csSplitChunks(content)
	now := nowUnix()
	for _, ch := range chunks {
		if _, err := s.db.Exec(ctx, `INSERT INTO cs_kb_chunks(doc_id,title,content,updated_at) VALUES($1,$2,$3,$4)`,
			docID, title, ch, now); err != nil {
			return 0, err
		}
	}
	return len(chunks), nil
}

func (s *Server) apiSupportKBList(w http.ResponseWriter, r *http.Request) {
	if s.csAuthSupport(w, r, "read") == nil {
		return
	}
	ctx := r.Context()
	q := queryStr(r, "q")
	source := queryStr(r, "source")
	appFilter := strings.TrimSpace(queryStr(r, "app"))
	rows, err := s.db.Query(ctx, `SELECT d.id,d.title,d.category,d.content,d.source_type,d.source_ref,d.enabled,d.created_by,d.created_at,d.updated_at,
		COALESCE(d.app_id,'default'),
		(SELECT COUNT(*) FROM cs_kb_chunks c WHERE c.doc_id=d.id)
		FROM cs_kb_docs d
		WHERE ($1='' OR d.source_type=$1) AND ($2='' OR d.title ILIKE '%'||$2||'%' OR d.content ILIKE '%'||$2||'%')
		  AND ($3='' OR COALESCE(d.app_id,'default')=$3 OR ($3<>'*' AND COALESCE(d.app_id,'default')='*'))
		ORDER BY d.updated_at DESC, d.id DESC`, source, q, appFilter)
	if err != nil {
		fail(w, 500, "server_error", "查询知识库失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	var totalChunks int64
	for rows.Next() {
		var id int64
		var title, category, content, sourceType, sourceRef, createdBy, appID string
		var enabled bool
		var createdAt, updatedAt int64
		var chunkCount int64
		if err := rows.Scan(&id, &title, &category, &content, &sourceType, &sourceRef, &enabled, &createdBy, &createdAt, &updatedAt, &appID, &chunkCount); err == nil {
			items = append(items, map[string]any{
				"id": id, "title": title, "category": category, "content": content, "source_type": sourceType,
				"source_ref": sourceRef, "enabled": enabled, "created_by": createdBy, "created_at": createdAt,
				"updated_at": updatedAt, "chunk_count": chunkCount, "app_id": appID,
			})
			totalChunks += chunkCount
		}
	}
	ok(w, map[string]any{"items": items, "total": len(items), "chunks": totalChunks})
}

func (s *Server) apiSupportKBSave(w http.ResponseWriter, r *http.Request) {
	actor := s.csAuthSupport(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "请求参数错误")
		return
	}
	id := m.Int("id")
	title := strings.TrimSpace(m.Str("title"))
	category := strings.TrimSpace(m.Str("category"))
	if category == "" {
		category = "常见问题"
	}
	content := strings.TrimSpace(m.Str("content"))
	enabled := true
	if _, exists := m["enabled"]; exists {
		enabled = m.Bool("enabled")
	}
	if title == "" {
		fail(w, 400, "bad_request", "请填写知识标题")
		return
	}
	if content == "" {
		fail(w, 400, "bad_request", "请填写知识内容")
		return
	}
	if utf8.RuneCountInString(title) > 160 || utf8.RuneCountInString(content) > 200000 {
		fail(w, 400, "too_long", "内容过长，请拆分后录入")
		return
	}
	appID := "default"
	if rawApp, ok := m["app_id"]; ok {
		resolved, aerr := s.csResolveAppIDStrict(ctx, fmt.Sprint(rawApp))
		if aerr != nil {
			fail(w, 400, "bad_request", "所属应用不存在")
			return
		}
		appID = resolved
	}
	now := nowUnix()
	if id > 0 {
		var exists int64
		if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM cs_kb_docs WHERE id=$1`, id).Scan(&exists); err != nil || exists == 0 {
			fail(w, 404, "not_found", "知识条目不存在")
			return
		}
		if _, err := s.db.Exec(ctx, `UPDATE cs_kb_docs SET title=$1, category=$2, content=$3, enabled=$4, updated_at=$5, app_id=$6 WHERE id=$7`,
			title, category, content, enabled, now, appID, id); err != nil {
			fail(w, 500, "server_error", "保存失败")
			return
		}
	} else {
		if err := s.db.QueryRow(ctx, `INSERT INTO cs_kb_docs(title,category,content,source_type,source_ref,enabled,created_by,created_at,updated_at,app_id)
			VALUES($1,$2,$3,'manual','',$4,$5,$6,$6,$7) RETURNING id`,
			title, category, content, enabled, actor.Name, now, appID).Scan(&id); err != nil {
			fail(w, 500, "server_error", "保存失败")
			return
		}
	}
	n, err := s.csRebuildChunks(ctx, id, title, content)
	if err != nil {
		fail(w, 500, "server_error", "索引构建失败")
		return
	}
	ok(w, map[string]any{"id": id, "chunks": n})
}

func (s *Server) apiSupportKBDelete(w http.ResponseWriter, r *http.Request) {
	if s.csAuthSupport(w, r, "ops") == nil {
		return
	}
	ctx := r.Context()
	m, _ := readMap(r)
	id := m.Int("id")
	if id <= 0 {
		fail(w, 400, "bad_request", "参数错误")
		return
	}
	_, _ = s.db.Exec(ctx, `DELETE FROM cs_kb_chunks WHERE doc_id=$1`, id)
	_, _ = s.db.Exec(ctx, `DELETE FROM cs_kb_docs WHERE id=$1`, id)
	ok(w, map[string]any{"deleted": true})
}

func csHTMLToText(raw string) (title, text string) {
	raw = strings.TrimSpace(raw)
	titleRe := regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	if m := titleRe.FindStringSubmatch(raw); len(m) > 1 {
		title = strings.TrimSpace(html.UnescapeString(regexp.MustCompile(`\s+`).ReplaceAllString(m[1], " ")))
	}
	reBlock := regexp.MustCompile(`(?is)<(script|style|noscript|svg|template)[^>]*>.*?</(script|style|noscript|svg|template)>`)
	s := reBlock.ReplaceAllString(raw, " ")
	s = regexp.MustCompile(`(?i)<br\s*/?>`).ReplaceAllString(s, "\n")
	s = regexp.MustCompile(`(?i)</(p|div|section|article|li|tr|h[1-6]|header|footer|blockquote|pre)>`).ReplaceAllString(s, "\n")
	s = regexp.MustCompile(`(?s)<!--.*?-->`).ReplaceAllString(s, " ")
	s = regexp.MustCompile(`(?s)<[^>]+>`).ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\u00a0", " ")
	lines := strings.Split(s, "\n")
	var out []string
	blank := 0
	for _, ln := range lines {
		ln = strings.Join(strings.Fields(ln), " ")
		if ln == "" {
			blank++
			if blank > 1 {
				continue
			}
		} else {
			blank = 0
		}
		out = append(out, ln)
	}
	text = strings.TrimSpace(strings.Join(out, "\n"))
	return title, text
}

func (s *Server) apiSupportKBImportURL(w http.ResponseWriter, r *http.Request) {
	actor := s.csAuthSupport(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "请求参数错误")
		return
	}
	rawURL := strings.TrimSpace(m.Str("url"))
	if rawURL != "" && !strings.Contains(rawURL, "://") {
		rawURL = "https://" + rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		fail(w, 400, "bad_request", "请输入有效的网页链接")
		return
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		fail(w, 400, "bad_request", "不支持抓取内网地址")
		return
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()) {
		fail(w, 400, "bad_request", "不支持抓取内网地址")
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		fail(w, 400, "bad_request", "链接无效")
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.9,*/*;q=0.5")
	client := &http.Client{Timeout: 16 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		fail(w, 400, "fetch_failed", "抓取失败："+err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		fail(w, 400, "fetch_failed", fmt.Sprintf("网页返回状态码 %d", resp.StatusCode))
		return
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 3<<20))
	if err != nil {
		fail(w, 400, "fetch_failed", "读取网页失败")
		return
	}
	if !utf8.Valid(raw) {
		fail(w, 400, "encoding", "暂仅支持 UTF-8 编码的网页，请复制正文手动录入")
		return
	}
	title, text := csHTMLToText(string(raw))
	if utf8.RuneCountInString(text) < 20 {
		fail(w, 400, "empty", "未抓取到有效正文，请手动录入")
		return
	}
	if custom := strings.TrimSpace(m.Str("title")); custom != "" {
		title = custom
	}
	if title == "" {
		title = u.Hostname()
	}
	title = clipRunes(title, 120)
	text = clipRunes(text, 120000)
	category := strings.TrimSpace(m.Str("category"))
	if category == "" {
		category = "网页资料"
	}
	now := nowUnix()
	appID, aerr := s.csResolveAppIDStrict(ctx, m.Str("app_id"))
	if aerr != nil {
		fail(w, 400, "bad_request", "所属应用不存在")
		return
	}
	var docID int64
	if err := s.db.QueryRow(ctx, `INSERT INTO cs_kb_docs(title,category,content,source_type,source_ref,enabled,created_by,created_at,updated_at,app_id)
		VALUES($1,$2,$3,'url',$4,TRUE,$5,$6,$6,$7) RETURNING id`, title, category, text, u.String(), actor.Name, now, appID).Scan(&docID); err != nil {
		fail(w, 500, "server_error", "保存失败")
		return
	}
	n, _ := s.csRebuildChunks(ctx, docID, title, text)
	ok(w, map[string]any{"id": docID, "title": title, "chunks": n, "content_length": utf8.RuneCountInString(text)})
}

func csExtractDocx(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("无效的 docx 文件")
	}
	var f *zip.File
	for _, zf := range zr.File {
		if zf.Name == "word/document.xml" {
			f = zf
			break
		}
	}
	if f == nil {
		return "", fmt.Errorf("docx 缺少正文")
	}
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	dec := xml.NewDecoder(rc)
	var sb strings.Builder
	inText := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("解析 docx 失败")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "t":
				inText = true
			case "tab":
				sb.WriteString("\t")
			case "br":
				sb.WriteString("\n")
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p", "tr":
				sb.WriteString("\n")
			}
		case xml.CharData:
			if inText {
				sb.Write([]byte(t))
			}
		}
	}
	text := strings.TrimSpace(sb.String())
	if text == "" {
		return "", fmt.Errorf("docx 内容为空")
	}
	return text, nil
}

func (s *Server) apiSupportKBUpload(w http.ResponseWriter, r *http.Request) {
	actor := s.csAuthSupport(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		fail(w, 400, "bad_request", "上传失败，请确认文件大小不超过 5MB")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		fail(w, 400, "bad_request", "请选择要上传的文件")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 5<<20+1))
	if err != nil {
		fail(w, 400, "bad_request", "读取文件失败")
		return
	}
	if len(data) > 5<<20 {
		fail(w, 400, "too_large", "文件不能超过 5MB")
		return
	}
	name := filepath.Base(header.Filename)
	ext := strings.ToLower(filepath.Ext(name))
	var content string
	switch ext {
	case ".txt", ".md", ".markdown":
		content = strings.TrimPrefix(string(data), "\ufeff")
		if !utf8.ValidString(content) {
			fail(w, 400, "encoding", "文本文件需为 UTF-8 编码")
			return
		}
	case ".docx":
		content, err = csExtractDocx(data)
		if err != nil {
			fail(w, 400, "parse_failed", err.Error())
			return
		}
	default:
		fail(w, 400, "unsupported", "仅支持 .txt、.md、.docx 文件")
		return
	}
	content = strings.TrimSpace(content)
	if content == "" {
		fail(w, 400, "empty", "文件内容为空")
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = strings.TrimSuffix(name, filepath.Ext(name))
	}
	title = clipRunes(title, 120)
	if title == "" {
		title = "未命名文档"
	}
	category := strings.TrimSpace(r.FormValue("category"))
	if category == "" {
		category = "文档资料"
	}
	content = clipRunes(content, 120000)
	now := nowUnix()
	appID, aerr := s.csResolveAppIDStrict(ctx, r.FormValue("app_id"))
	if aerr != nil {
		fail(w, 400, "bad_request", "所属应用不存在")
		return
	}
	var docID int64
	if err := s.db.QueryRow(ctx, `INSERT INTO cs_kb_docs(title,category,content,source_type,source_ref,enabled,created_by,created_at,updated_at,app_id)
		VALUES($1,$2,$3,'file',$4,TRUE,$5,$6,$6,$7) RETURNING id`, title, category, content, clipRunes(name, 200), actor.Name, now, appID).Scan(&docID); err != nil {
		fail(w, 500, "server_error", "保存失败")
		return
	}
	n, _ := s.csRebuildChunks(ctx, docID, title, content)
	ok(w, map[string]any{"id": docID, "title": title, "chunks": n, "content_length": utf8.RuneCountInString(content)})
}

func (s *Server) apiSupportKBSyncAnnouncements(w http.ResponseWriter, r *http.Request) {
	actor := s.csAuthSupport(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	rows, err := s.db.Query(ctx, `SELECT id,title,content,updated_at,COALESCE(NULLIF(app_id,''),'*') FROM announcements WHERE published=TRUE ORDER BY pinned DESC, id DESC`)
	if err != nil {
		fail(w, 500, "server_error", "读取公告失败")
		return
	}
	type ann struct {
		id      int64
		title   string
		content string
		updated int64
		appID   string
	}
	var anns []ann
	keep := map[string]bool{}
	for rows.Next() {
		var a ann
		if err := rows.Scan(&a.id, &a.title, &a.content, &a.updated, &a.appID); err == nil {
			if a.appID == "" {
				a.appID = "*"
			}
			anns = append(anns, a)
			keep[fmt.Sprintf("announcement:%d", a.id)] = true
		}
	}
	rows.Close()
	now := nowUnix()
	synced := 0
	for _, a := range anns {
		ref := fmt.Sprintf("announcement:%d", a.id)
		title := clipRunes(strings.TrimSpace(a.title), 160)
		content := strings.TrimSpace(a.content)
		if title == "" && content == "" {
			continue
		}
		body := content
		if title != "" {
			body = "【" + title + "】\n" + content
		}
		var docID int64
		err := s.db.QueryRow(ctx, `SELECT id FROM cs_kb_docs WHERE source_type='announcement' AND source_ref=$1`, ref).Scan(&docID)
		if err == nil {
			_, _ = s.db.Exec(ctx, `UPDATE cs_kb_docs SET title=$1, content=$2, enabled=TRUE, updated_at=$3, app_id=$4 WHERE id=$5`, title, body, now, a.appID, docID)
		} else {
			if err := s.db.QueryRow(ctx, `INSERT INTO cs_kb_docs(title,category,content,source_type,source_ref,enabled,created_by,created_at,updated_at,app_id)
				VALUES($1,'公告通知',$2,'announcement',$3,TRUE,$4,$5,$5,$6) RETURNING id`, title, body, ref, actor.Name, now, a.appID).Scan(&docID); err != nil {
				continue
			}
		}
		_, _ = s.csRebuildChunks(ctx, docID, title, body)
		synced++
	}
	// remove announcement docs that are no longer published
	removed := 0
	drows, err := s.db.Query(ctx, `SELECT id,source_ref FROM cs_kb_docs WHERE source_type='announcement'`)
	if err == nil {
		var stale []int64
		for drows.Next() {
			var id int64
			var ref string
			if err := drows.Scan(&id, &ref); err == nil && !keep[ref] {
				stale = append(stale, id)
			}
		}
		drows.Close()
		for _, id := range stale {
			_, _ = s.db.Exec(ctx, `DELETE FROM cs_kb_chunks WHERE doc_id=$1`, id)
			_, _ = s.db.Exec(ctx, `DELETE FROM cs_kb_docs WHERE id=$1`, id)
			removed++
		}
	}
	ok(w, map[string]any{"synced": synced, "removed": removed})
}

func (s *Server) apiSupportKBReindex(w http.ResponseWriter, r *http.Request) {
	if s.csAuthSupport(w, r, "ops") == nil {
		return
	}
	ctx := r.Context()
	rows, err := s.db.Query(ctx, `SELECT id,title,content FROM cs_kb_docs`)
	if err != nil {
		fail(w, 500, "server_error", "读取知识库失败")
		return
	}
	type doc struct {
		id      int64
		title   string
		content string
	}
	var docs []doc
	for rows.Next() {
		var d doc
		if err := rows.Scan(&d.id, &d.title, &d.content); err == nil {
			docs = append(docs, d)
		}
	}
	rows.Close()
	total := 0
	for _, d := range docs {
		n, _ := s.csRebuildChunks(ctx, d.id, d.title, d.content)
		total += n
	}
	ok(w, map[string]any{"docs": len(docs), "chunks": total})
}

// ---------- support settings ----------

func (s *Server) csOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := r.Host
	if host == "" {
		host = "q.vbitai.com"
	}
	return scheme + "://" + host
}

func (s *Server) apiSupportSettingsGet(w http.ResponseWriter, r *http.Request) {
	if s.authAdmin(w, r, "config") == nil {
		return
	}
	ctx := r.Context()
	apiKey := s.csGet(ctx, "cs_llm_api_key")
	keyMask := ""
	if apiKey != "" {
		keyMask = maskSecret(apiKey)
	}
	temp, _ := strconv.ParseFloat(strings.TrimSpace(s.csGet(ctx, "cs_llm_temperature")), 64)
	topK, _ := strconv.Atoi(strings.TrimSpace(s.csGet(ctx, "cs_top_k")))
	origin := s.csOrigin(r)
	ok(w, map[string]any{
		"ai_enabled":        s.csEnabled(ctx),
		"welcome_message":   s.csGet(ctx, "cs_welcome"),
		"handoff_keywords":  s.csGet(ctx, "cs_handoff_keywords"),
		"system_prompt":     s.csGet(ctx, "cs_system_prompt"),
		"llm_base_url":      s.csGet(ctx, "cs_llm_base_url"),
		"llm_model":         s.csGet(ctx, "cs_llm_model"),
		"llm_api_key_mask":  keyMask,
		"llm_api_key_set":   apiKey != "",
		"llm_temperature":   temp,
		"top_k":             topK,
		"handoff_no_match":  strings.TrimSpace(s.csGet(ctx, "cs_handoff_no_match")) == "1",
		"no_match_reply":    s.csGet(ctx, "cs_no_match_reply"),
		"human_wait_reply":  s.csGet(ctx, "cs_human_wait_reply"),
		"public_url":        origin + "/kefu",
		"widget_url":        origin + "/kefu/widget.js",
		"api_base":          origin + "/open",
		"embed_snippet":     fmt.Sprintf(`<script src="%s/kefu/widget.js" defer></script>`, origin),
	})
}

func (s *Server) apiSupportSettingsSave(w http.ResponseWriter, r *http.Request) {
	if s.authAdmin(w, r, "config") == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "请求参数错误")
		return
	}
	boolStr := func(v bool) string {
		if v {
			return "1"
		}
		return "0"
	}
	updates := map[string]string{
		"cs_ai_enabled":       boolStr(m.Bool("ai_enabled")),
		"cs_welcome":          clipRunes(strings.TrimSpace(m.Str("welcome_message")), 1000),
		"cs_handoff_keywords": clipRunes(strings.TrimSpace(m.Str("handoff_keywords")), 1000),
		"cs_system_prompt":    clipRunes(strings.TrimSpace(m.Str("system_prompt")), 6000),
		"cs_handoff_no_match": boolStr(m.Bool("handoff_no_match")),
		"cs_no_match_reply":   clipRunes(strings.TrimSpace(m.Str("no_match_reply")), 1000),
		"cs_human_wait_reply": clipRunes(strings.TrimSpace(m.Str("human_wait_reply")), 1000),
	}
	base := strings.TrimSpace(m.Str("llm_base_url"))
	if base == "" {
		base = "https://api.deepseek.com"
	}
	model := strings.TrimSpace(m.Str("llm_model"))
	if model == "" {
		model = "deepseek-chat"
	}
	temp := m.Float("llm_temperature")
	if temp < 0 {
		temp = 0
	}
	if temp > 1.5 {
		temp = 1.5
	}
	topK := m.Int("top_k")
	if topK < 1 {
		topK = 4
	}
	if topK > 8 {
		topK = 8
	}
	updates["cs_llm_base_url"] = clipRunes(base, 400)
	updates["cs_llm_model"] = clipRunes(model, 120)
	updates["cs_llm_temperature"] = strconv.FormatFloat(temp, 'f', -1, 64)
	updates["cs_top_k"] = strconv.Itoa(int(topK))
	if m.Bool("clear_api_key") {
		updates["cs_llm_api_key"] = ""
	} else if key := strings.TrimSpace(m.Str("llm_api_key")); key != "" {
		updates["cs_llm_api_key"] = key
	}
	for k, v := range updates {
		if err := s.setSetting(ctx, k, v); err != nil {
			fail(w, 500, "server_error", "保存失败")
			return
		}
	}
	ok(w, map[string]any{"saved": true})
}

func (s *Server) apiSupportTestLLM(w http.ResponseWriter, r *http.Request) {
	if s.authAdmin(w, r, "config") == nil {
		return
	}
	ctx := r.Context()
	apiKey := strings.TrimSpace(s.csGet(ctx, "cs_llm_api_key"))
	if apiKey == "" {
		fail(w, 400, "no_api_key", "请先填写并保存 API Key")
		return
	}
	base := s.csGet(ctx, "cs_llm_base_url")
	model := strings.TrimSpace(s.csGet(ctx, "cs_llm_model"))
	if model == "" {
		model = "deepseek-chat"
	}
	reqCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	reply, err := s.csCallLLM(reqCtx, base, apiKey, model, 0, []csChatMessage{
		{Role: "user", Content: "请只回复四个字：连接成功"},
	})
	if err != nil {
		fail(w, 400, "llm_error", "连接失败："+err.Error())
		return
	}
	ok(w, map[string]any{"reply": reply})
}

// ---------- support attachments / visitor switch back to AI / staff management ----------

const csMaxFileSize = 10 << 20

const csHandoffMarker = "__HANDOFF__"

func (s *Server) csSaveUpload(ctx context.Context, file multipart.File, header *multipart.FileHeader) (fileName, mimeType, storageName, fileURL string, size int64, err error) {
	defer file.Close()
	fileName = strings.TrimSpace(filepath.Base(header.Filename))
	fileName = strings.ReplaceAll(strings.ReplaceAll(fileName, "\x00", ""), "\\", "")
	if fileName == "" || fileName == "." || fileName == "/" {
		fileName = "file"
	}
	fileName = clipRunes(fileName, 120)
	data, rerr := io.ReadAll(io.LimitReader(file, csMaxFileSize+1))
	if rerr != nil {
		return "", "", "", "", 0, fmt.Errorf("读取文件失败")
	}
	if len(data) > csMaxFileSize {
		return "", "", "", "", 0, fmt.Errorf("文件不能超过 10MB")
	}
	if len(data) == 0 {
		return "", "", "", "", 0, fmt.Errorf("文件内容为空")
	}
	ext := strings.ToLower(filepath.Ext(fileName))
	var b strings.Builder
	for _, ch := range ext {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '.' {
			b.WriteRune(ch)
		}
	}
	cleanExt := b.String()
	if len(cleanExt) > 10 || cleanExt == "." {
		cleanExt = ""
	}
	mimeType = strings.TrimSpace(header.Header.Get("Content-Type"))
	if i := strings.Index(mimeType, ";"); i > 0 {
		mimeType = strings.TrimSpace(mimeType[:i])
	}
	if mimeType == "" || mimeType == "application/octet-stream" {
		mimeType = http.DetectContentType(data)
	}
	if i := strings.Index(mimeType, ";"); i > 0 {
		mimeType = strings.TrimSpace(mimeType[:i])
	}
	storageName = randHex(18) + cleanExt
	fileURL = "/open/support/file/" + storageName
	if _, err := s.db.Exec(ctx, `INSERT INTO cs_files(storage_name,file_name,mime,size,data,created_at) VALUES($1,$2,$3,$4,$5,$6)`,
		storageName, fileName, mimeType, len(data), data, nowUnix()); err != nil {
		return "", "", "", "", 0, fmt.Errorf("保存文件失败")
	}
	return fileName, mimeType, storageName, fileURL, int64(len(data)), nil
}

func csAttachmentType(mimeType string) string {
	if strings.HasPrefix(strings.ToLower(mimeType), "image/") {
		return "image"
	}
	return "file"
}

func (s *Server) csMarkAttachmentArrived(ctx context.Context, c *csConv) string {
	status := c.Status
	if c.Status == csStatusAI {
		status = csStatusWaiting
		_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET status=$1, ai_pending=FALSE, updated_at=$2 WHERE id=$3`, status, nowUnix(), c.ID)
		waitMsg := strings.TrimSpace(s.csGet(ctx, "cs_human_wait_reply"))
		if waitMsg == "" {
			waitMsg = "已收到您发送的文件，已为您转接人工客服，请稍候。"
		}
		_, _ = s.csInsertMessage(ctx, c.ID, "system", "", waitMsg)
	}
	return status
}

func (s *Server) httpSupportToAI(w http.ResponseWriter, r *http.Request) {
	if !s.clientLimit(w, r, "support_toai", 40, time.Minute) {
		return
	}
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "请求参数错误")
		return
	}
	ctx := r.Context()
	token := strings.TrimSpace(m.Str("visitor_token"))
	c := s.csFindByToken(ctx, token)
	if c == nil {
		fail(w, 404, "not_found", "会话不存在，请刷新页面后重试")
		return
	}
	if c.Status == csStatusClosed {
		fail(w, 400, "closed", "会话已结束，请刷新页面重新开始咨询")
		return
	}
	if !s.csEnabled(ctx) {
		fail(w, 400, "ai_disabled", "智能客服暂未开启，请继续等待人工客服")
		return
	}
	if c.Status != csStatusAI {
		now := nowUnix()
		_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET status=$1, assignee='', ai_pending=FALSE, unread_admin=0, closed_at=0, updated_at=$2 WHERE id=$3`,
			csStatusAI, now, c.ID)
		_, _ = s.csInsertMessage(ctx, c.ID, "system", "", "已切换回智能客服")
	}
	nc := s.csGetConv(ctx, c.ID)
	ok(w, s.csVisitorPayload(ctx, nc, 0, true))
}

func (s *Server) httpSupportUpload(w http.ResponseWriter, r *http.Request) {
	if !s.clientLimit(w, r, "support_upload", 30, time.Minute) {
		return
	}
	ctx := r.Context()
	if err := r.ParseMultipartForm(csMaxFileSize + 2<<20); err != nil {
		fail(w, 400, "bad_request", "上传失败，请确认文件大小不超过 10MB")
		return
	}
	token := strings.TrimSpace(r.FormValue("visitor_token"))
	c := s.csFindByToken(ctx, token)
	if c == nil {
		fail(w, 404, "not_found", "会话不存在，请刷新页面后重试")
		return
	}
	if c.Status == csStatusClosed {
		fail(w, 400, "closed", "会话已结束，请刷新页面重新开始咨询")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		fail(w, 400, "bad_request", "请选择要发送的文件")
		return
	}
	fileName, mimeType, storageName, fileURL, size, err := s.csSaveUpload(ctx, file, header)
	if err != nil {
		fail(w, 400, "upload_failed", err.Error())
		return
	}
	msgType := csAttachmentType(mimeType)
	msgID, err := s.csInsertAttachment(ctx, c.ID, "visitor", "", fileName, msgType, fileName, size, mimeType, fileURL)
	if err != nil {
		_, _ = s.db.Exec(ctx, `DELETE FROM cs_files WHERE storage_name=$1`, storageName)
		fail(w, 500, "server_error", "文件发送失败")
		return
	}
	_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET unread_admin=unread_admin+1, updated_at=$1 WHERE id=$2`, nowUnix(), c.ID)
	status := s.csMarkAttachmentArrived(ctx, c)
	nc := s.csGetConv(ctx, c.ID)
	ok(w, map[string]any{
		"message_id": msgID, "msg_type": msgType, "file_name": fileName, "file_size": size, "file_url": fileURL,
		"status": status, "conversation": csConvPublic(nc),
	})
}

func (s *Server) httpSupportFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "/\\") {
		fail(w, 404, "not_found", "文件不存在")
		return
	}
	for _, ch := range name {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '_' || ch == '-') {
			fail(w, 404, "not_found", "文件不存在")
			return
		}
	}
	ctx := r.Context()
	var fileName, mimeType string
	var data []byte
	if err := s.db.QueryRow(ctx, `SELECT file_name,mime,data FROM cs_files WHERE storage_name=$1`, name).Scan(&fileName, &mimeType, &data); err != nil {
		fail(w, 404, "not_found", "文件不存在或已清理")
		return
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	disposition := "attachment"
	lm := strings.ToLower(mimeType)
	if strings.HasPrefix(lm, "image/") || lm == "application/pdf" || strings.HasPrefix(lm, "text/plain") {
		disposition = "inline"
	}
	cd := mime.FormatMediaType(disposition, map[string]string{"filename": fileName})
	if cd == "" {
		cd = disposition
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", cd)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) apiSupportReplyUpload(w http.ResponseWriter, r *http.Request) {
	actor := s.csAuthSupport(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	if err := r.ParseMultipartForm(csMaxFileSize + 2<<20); err != nil {
		fail(w, 400, "bad_request", "上传失败，请确认文件大小不超过 10MB")
		return
	}
	id, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("id")), 10, 64)
	c := s.csGetConv(ctx, id)
	if c == nil {
		fail(w, 404, "not_found", "会话不存在")
		return
	}
	if c.Status == csStatusClosed {
		fail(w, 400, "closed", "会话已结束，无法发送文件")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		fail(w, 400, "bad_request", "请选择要发送的文件")
		return
	}
	fileName, mimeType, storageName, fileURL, size, err := s.csSaveUpload(ctx, file, header)
	if err != nil {
		fail(w, 400, "upload_failed", err.Error())
		return
	}
	msgType := csAttachmentType(mimeType)
	entered := c.Status == csStatusAI || c.Status == csStatusWaiting
	newStatus := c.Status
	if newStatus == csStatusAI || newStatus == csStatusWaiting {
		newStatus = csStatusHuman
	}
	agentName := s.csActorSupportName(ctx, actor)
	assignee := c.Assignee
	if assignee == "" || assignee == actor.Name {
		assignee = agentName
	}
	msgID, err := s.csInsertAttachment(ctx, id, "agent", agentName, fileName, msgType, fileName, size, mimeType, fileURL)
	if err != nil {
		_, _ = s.db.Exec(ctx, `DELETE FROM cs_files WHERE storage_name=$1`, storageName)
		fail(w, 500, "server_error", "文件发送失败")
		return
	}
	_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET status=$1, assignee=$2, ai_pending=FALSE, unread_admin=0, updated_at=$3 WHERE id=$4`,
		newStatus, assignee, nowUnix(), id)
	if entered {
		_, _ = s.csInsertMessage(ctx, id, "system", agentName, "客服 "+agentName+" 已接入会话")
	}
	ok(w, map[string]any{
		"message_id": msgID, "msg_type": msgType, "file_name": fileName, "file_size": size, "file_url": fileURL,
		"status": newStatus, "assignee": assignee,
	})
}

func (s *Server) findAdminByID(ctx context.Context, id int64) (*AdminRec, error) {
	a := &AdminRec{}
	err := s.db.QueryRow(ctx, `SELECT id,username,password_hash,salt,iters,role,totp_secret,totp_enabled,disabled,last_login_at,created_at,COALESCE(support_name,''),COALESCE(support_enabled,TRUE)
		FROM admins WHERE id=$1`, id).Scan(&a.ID, &a.Username, &a.PasswordHash, &a.Salt, &a.Iters, &a.Role,
		&a.TOTPSecret, &a.TOTPEnabled, &a.Disabled, &a.LastLoginAt, &a.CreatedAt, &a.SupportName, &a.SupportEnabled)
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (s *Server) apiSupportStaffList(w http.ResponseWriter, r *http.Request) {
	if s.authAdmin(w, r, "config") == nil {
		return
	}
	ctx := r.Context()
	rows, err := s.db.Query(ctx, `SELECT id,username,role,COALESCE(support_name,''),COALESCE(support_enabled,TRUE),disabled,totp_enabled,last_login_at,created_at
		FROM admins ORDER BY CASE role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 WHEN 'operator' THEN 2 ELSE 3 END, id`)
	if err != nil {
		fail(w, 500, "server_error", "查询客服团队失败")
		return
	}
	type staffRow struct {
		id, lastLogin, createdAt int64
		username, role, name    string
		enabled, disabled, totp bool
	}
	var list []staffRow
	for rows.Next() {
		var a staffRow
		if err := rows.Scan(&a.id, &a.username, &a.role, &a.name, &a.enabled, &a.disabled, &a.totp, &a.lastLogin, &a.createdAt); err == nil {
			list = append(list, a)
		}
	}
	rows.Close()
	items := make([]map[string]any, 0, len(list))
	for _, a := range list {
		name := strings.TrimSpace(a.name)
		if name == "" && a.role != "viewer" {
			rec := &AdminRec{ID: a.id, Username: a.username, Role: a.role, SupportName: ""}
			name = s.csEnsureSupportName(ctx, rec)
		}
		var activeCount, totalCount int64
		if name != "" {
			_ = s.db.QueryRow(ctx, `SELECT
				COALESCE(SUM(CASE WHEN status IN ('waiting','human') THEN 1 ELSE 0 END),0), COUNT(*)
				FROM cs_conversations WHERE assignee=$1`, name).Scan(&activeCount, &totalCount)
		}
		servable := a.role != "viewer"
		items = append(items, map[string]any{
			"id": a.id, "username": a.username, "role": a.role, "support_name": name,
			"support_enabled": a.enabled, "disabled": a.disabled, "totp_enabled": a.totp,
			"last_login_at": a.lastLogin, "created_at": a.createdAt, "servable": servable,
			"active_count": activeCount, "total_count": totalCount,
		})
	}
	ok(w, map[string]any{"items": items})
}

func (s *Server) apiSupportStaffSave(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "config")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "请求参数错误")
		return
	}
	id := m.Int("id")
	if id <= 0 {
		fail(w, 400, "bad_request", "参数错误")
		return
	}
	target, err := s.findAdminByID(ctx, id)
	if err != nil {
		fail(w, 404, "not_found", "账号不存在")
		return
	}
	if target.Role == "owner" && actor.Role != "owner" {
		fail(w, 403, "forbidden", "仅所有者可管理所有者账号")
		return
	}
	if actor.Role == "admin" && (target.Role == "admin" || target.Role == "owner") && target.Username != actor.Name {
		fail(w, 403, "forbidden", "仅所有者可管理管理员账号")
		return
	}
	enabled := target.SupportEnabled
	if _, exists := m["support_enabled"]; exists {
		enabled = m.Bool("support_enabled")
	}
	if target.Role == "viewer" {
		enabled = false
	}
	if target.Username == actor.Name && !enabled {
		fail(w, 400, "cannot_disable_self", "不能关闭自己的客服权限")
		return
	}
	rawName := strings.TrimSpace(m.Str("support_name"))
	newName := strings.TrimSpace(target.SupportName)
	if rawName == "" {
		newName = s.csRandomSupportName(ctx, target.Username)
	} else {
		n, nerr := normalizeSupportName(rawName)
		if nerr != nil {
			fail(w, 400, "bad_request", nerr.Error())
			return
		}
		newName = n
	}
	if _, err := s.db.Exec(ctx, `UPDATE admins SET support_name=$1, support_enabled=$2 WHERE id=$3`, newName, enabled, target.ID); err != nil {
		fail(w, 500, "server_error", "保存失败")
		return
	}
	if newName != target.SupportName {
		s.csRenameRefs(ctx, []string{target.SupportName, target.Username}, newName)
	}
	ok(w, map[string]any{"id": target.ID, "username": target.Username, "role": target.Role, "support_name": newName, "support_enabled": enabled})
}

func (s *Server) apiSupportStaffOptions(w http.ResponseWriter, r *http.Request) {
	actor := s.csAuthSupport(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	s.csActorSupportName(ctx, actor)
	rows, err := s.db.Query(ctx, `SELECT id, COALESCE(support_name,'') FROM admins
		WHERE disabled=FALSE AND role IN ('owner','admin','operator') AND COALESCE(support_name,'')<>''
		  AND COALESCE(support_enabled,TRUE)=TRUE
		ORDER BY CASE role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 ELSE 2 END, id`)
	if err != nil {
		fail(w, 500, "server_error", "查询客服列表失败")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err == nil {
			items = append(items, map[string]any{"id": id, "support_name": name})
		}
	}
	ok(w, map[string]any{"items": items})
}

func (s *Server) csDeleteConvFileBlobs(ctx context.Context, convID int64) {
	rows, err := s.db.Query(ctx, `SELECT file_url FROM cs_messages WHERE conv_id=$1 AND COALESCE(file_url,'')<>''`, convID)
	if err != nil {
		return
	}
	var names []string
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err == nil {
			if i := strings.LastIndex(u, "/"); i >= 0 && i+1 < len(u) {
				names = append(names, u[i+1:])
			}
		}
	}
	rows.Close()
	for _, n := range names {
		_, _ = s.db.Exec(ctx, `DELETE FROM cs_files WHERE storage_name=$1`, n)
	}
}

// csCleanupAnonymous removes chat records of visitors without a card key after 3 days of inactivity.
// Conversations bound to a valid card key are retained permanently.
func (s *Server) csCleanupAnonymous(ctx context.Context, now int64) {
	cutoff := now - 3*86400
	rows, err := s.db.Query(ctx, `SELECT id FROM cs_conversations
		WHERE COALESCE(card_key,'')='' AND COALESCE(NULLIF(last_message_at,0),created_at,0) < $1`, cutoff)
	if err != nil {
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		s.csDeleteConvFileBlobs(ctx, id)
		_, _ = s.db.Exec(ctx, `DELETE FROM cs_messages WHERE conv_id=$1`, id)
		_, _ = s.db.Exec(ctx, `DELETE FROM cs_conversations WHERE id=$1 AND COALESCE(card_key,'')=''`, id)
	}
	if len(ids) > 0 {
		log.Printf("[cs] cleaned %d anonymous conversations older than 3 days", len(ids))
	}
}

func (s *Server) apiSupportConversationToKB(w http.ResponseWriter, r *http.Request) {
	actor := s.csAuthSupport(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "请求参数错误")
		return
	}
	id := m.Int("id")
	c := s.csGetConv(ctx, id)
	if c == nil {
		fail(w, 404, "not_found", "会话不存在")
		return
	}
	c.AppName = s.csAppName(ctx, c.AppID)
	msgs := s.csMessages(ctx, id, 0, false)
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("【聊天记录】项目：%s ｜ 访客：%s\n", c.AppName, c.VisitorName))
	lines := 0
	for _, msg := range msgs {
		if msg.Sender == "system" {
			continue
		}
		label := "访客"
		if msg.Sender == "bot" {
			label = "智能客服"
		} else if msg.Sender == "agent" {
			label = "人工客服"
			if msg.SenderName != "" {
				label += " " + msg.SenderName
			}
		}
		body := msg.Content
		if msg.MsgType == "image" && msg.FileName != "" {
			body = "[图片] " + msg.FileName
		} else if msg.MsgType == "file" && msg.FileName != "" {
			body = "[文件] " + msg.FileName
		}
		body = strings.TrimSpace(body)
		if body == "" {
			continue
		}
		sb.WriteString(label + "：" + body + "\n")
		lines++
	}
	if lines == 0 {
		fail(w, 400, "empty", "该会话暂无可录入的聊天记录")
		return
	}
	title := strings.TrimSpace(m.Str("title"))
	if title == "" {
		title = fmt.Sprintf("聊天记录 #%d · %s · %s", c.ID, c.VisitorName, time.Unix(c.CreatedAt, 0).Format("2006-01-02"))
	}
	title = clipRunes(title, 160)
	content := clipRunes(strings.TrimSpace(sb.String()), 120000)
	ref := fmt.Sprintf("conversation:%d", c.ID)
	now := nowUnix()
	var docID int64
	err = s.db.QueryRow(ctx, `SELECT id FROM cs_kb_docs WHERE source_type='chat' AND source_ref=$1`, ref).Scan(&docID)
	if err == nil {
		_, err = s.db.Exec(ctx, `UPDATE cs_kb_docs SET title=$1, content=$2, enabled=TRUE, updated_at=$3, app_id=$4 WHERE id=$5`,
			title, content, now, c.AppID, docID)
	} else {
		err = s.db.QueryRow(ctx, `INSERT INTO cs_kb_docs(title,category,content,source_type,source_ref,enabled,created_by,created_at,updated_at,app_id)
			VALUES($1,'聊天记录',$2,'chat',$3,TRUE,$4,$5,$5,$6) RETURNING id`,
			title, content, ref, actor.Name, now, c.AppID).Scan(&docID)
	}
	if err != nil {
		fail(w, 500, "server_error", "录入知识库失败")
		return
	}
	n, _ := s.csRebuildChunks(ctx, docID, title, content)
	ok(w, map[string]any{"id": docID, "title": title, "chunks": n, "app_id": c.AppID})
}

func (s *Server) apiSupportTransfer(w http.ResponseWriter, r *http.Request) {
	actor := s.csAuthSupport(w, r, "ops")
	if actor == nil {
		return
	}
	ctx := r.Context()
	m, err := readMap(r)
	if err != nil {
		fail(w, 400, "bad_request", "请求参数错误")
		return
	}
	id := m.Int("id")
	assignee := strings.TrimSpace(m.Str("assignee"))
	if id <= 0 || assignee == "" {
		fail(w, 400, "bad_request", "请选择要转派的客服")
		return
	}
	c := s.csGetConv(ctx, id)
	if c == nil {
		fail(w, 404, "not_found", "会话不存在")
		return
	}
	if c.Status == csStatusClosed {
		fail(w, 400, "closed", "会话已结束")
		return
	}
	var cnt int
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM admins WHERE support_name=$1 AND disabled=FALSE
		AND role IN ('owner','admin','operator') AND COALESCE(support_enabled,TRUE)=TRUE`, assignee).Scan(&cnt)
	if cnt == 0 {
		fail(w, 400, "invalid_assignee", "目标客服不存在或已停用")
		return
	}
	now := nowUnix()
	_, _ = s.db.Exec(ctx, `UPDATE cs_conversations SET status=$1, assignee=$2, ai_pending=FALSE, updated_at=$3 WHERE id=$4`,
		csStatusHuman, assignee, now, id)
	agentName := s.csActorSupportName(ctx, actor)
	_, _ = s.csInsertMessage(ctx, id, "system", agentName, "会话已转派给客服 "+assignee)
	ok(w, map[string]any{"status": csStatusHuman, "assignee": assignee})
}
