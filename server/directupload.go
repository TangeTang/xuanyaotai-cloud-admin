package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ---------- 新节点直传上传：一次性票据 + 内部登记 ----------

type uploadTicket struct {
	Actor string `json:"actor"`
	Exp   int64  `json:"exp"`
	Nonce string `json:"nonce"`
}

func signUploadTicket(t uploadTicket) string {
	b, _ := json.Marshal(t)
	payload := base64.RawURLEncoding.EncodeToString(b)
	mac := hmac.New(sha256.New, []byte(fileNodeSecret()))
	mac.Write([]byte(payload))
	return payload + "." + hex.EncodeToString(mac.Sum(nil))
}

func verifyUploadTicket(tok string) (*uploadTicket, error) {
	tok = strings.TrimSpace(tok)
	parts := strings.SplitN(tok, ".", 2)
	if len(parts) != 2 {
		return nil, errors.New("上传票据无效")
	}
	mac := hmac.New(sha256.New, []byte(fileNodeSecret()))
	mac.Write([]byte(parts[0]))
	if !hmac.Equal([]byte(strings.ToLower(parts[1])), []byte(hex.EncodeToString(mac.Sum(nil)))) {
		return nil, errors.New("上传票据签名校验失败")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("上传票据格式错误")
	}
	var t uploadTicket
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, errors.New("上传票据内容错误")
	}
	if t.Exp <= 0 || nowUnix() > t.Exp {
		return nil, errors.New("上传链接已过期，请回到后台重新点击「直传上传」")
	}
	if strings.TrimSpace(t.Actor) == "" {
		return nil, errors.New("上传票据缺少操作人")
	}
	return &t, nil
}

// 后台签发直传上传票据
func (s *Server) apiFileUploadTicket(w http.ResponseWriter, r *http.Request) {
	actor := s.authAdmin(w, r, "ops")
	if actor == nil {
		return
	}
	if !fileNodeEnabled() {
		fail(w, 503, "node_disabled", "文件节点未启用，无法直传")
		return
	}
	t := uploadTicket{Actor: actor.Name, Exp: nowUnix() + 1800, Nonce: randHex(8)}
	tok := signUploadTicket(t)
	u := fileNodePublicBase() + "/upload?t=" + url.QueryEscape(tok)
	ok(w, map[string]any{"url": u, "expires_in": 1800, "message": "已生成直传上传链接"})
}

type fileRegisterReq struct {
	Ticket      string `json:"ticket"`
	Storage     string `json:"storage"`
	Original    string `json:"original_name"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
	Mime        string `json:"mime"`
	Category    string `json:"category"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Description string `json:"description"`
	AllowDL     bool   `json:"allow_download"`
}

// 文件节点上传完成后回调后台登记文件记录
func (s *Server) apiInternalFileRegister(w http.ResponseWriter, r *http.Request) {
	secret := fileNodeSecret()
	if secret == "" || !hmac.Equal([]byte(r.Header.Get("X-File-Node-Token")), []byte(secret)) {
		fail(w, 403, "forbidden", "无权访问")
		return
	}
	var req fileRegisterReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		fail(w, 400, "bad_request", "参数格式错误")
		return
	}
	t, err := verifyUploadTicket(req.Ticket)
	if err != nil {
		fail(w, 400, "bad_ticket", err.Error())
		return
	}
	storage := filepath.Base(strings.TrimSpace(req.Storage))
	if storage == "" || storage == "." || storage == string(filepath.Separator) {
		fail(w, 400, "bad_storage", "存储文件名非法")
		return
	}
	ext := strings.ToLower(filepath.Ext(storage))
	slug := strings.TrimSuffix(storage, ext)
	if len(slug) != 12 {
		fail(w, 400, "bad_storage", "文件标识格式异常")
		return
	}
	for _, c := range slug {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			fail(w, 400, "bad_storage", "文件标识格式异常")
			return
		}
	}
	if req.Size <= 0 || req.Size > maxFileUpload {
		fail(w, 400, "too_large", fmt.Sprintf("文件大小超过限制（最大 %d MB）", maxFileUpload>>20))
		return
	}
	sha := strings.ToLower(strings.TrimSpace(req.SHA256))
	if !isHexSHA(sha) {
		fail(w, 400, "bad_sha", "文件哈希格式异常")
		return
	}
	orig := strings.ToValidUTF8(filepath.Base(strings.TrimSpace(req.Original)), "_")
	if orig == "" || orig == "." {
		orig = "file.bin"
	}
	category := cleanFileCategory(req.Category)
	allowDownload := req.AllowDL
	if category == "video" || category == "docs" {
		allowDownload = false
	}
	name := truncate(strings.TrimSpace(strings.ToValidUTF8(req.Name, "")), 120)
	if name == "" {
		name = truncate(orig, 120)
	}
	displayName := truncate(strings.TrimSpace(strings.ToValidUTF8(req.DisplayName, "")), 120)
	desc := truncate(strings.TrimSpace(strings.ToValidUTF8(req.Description, "")), 500)
	mimeType := strings.TrimSpace(req.Mime)
	if mimeType == "" || mimeType == "application/octet-stream" || strings.HasPrefix(mimeType, "multipart/") {
		mimeType = mime.TypeByExtension(ext)
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	ctx := r.Context()
	var exists int
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM files WHERE slug=$1`, slug).Scan(&exists)
	if exists > 0 {
		fail(w, 409, "duplicate", "文件标识冲突，请重试")
		return
	}
	now := nowUnix()
	var id int64
	err = s.db.QueryRow(ctx, `INSERT INTO files(slug,name,display_name,original_name,ext,mime,size,sha256,storage_name,category,description,downloads,enabled,allow_download,created_by,created_at,node_ready)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,0,TRUE,$12,$13,$14,TRUE) RETURNING id`,
		slug, name, displayName, truncate(orig, 200), ext, truncate(mimeType, 100), req.Size, sha, storage,
		category, desc, allowDownload, t.Actor, now).Scan(&id)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[files] register failed: %v\n", err)
		fail(w, 500, "server_error", "保存文件记录失败")
		return
	}
	s.addLog(ctx, "default", "file_upload", "", "", clientIP(r), "上传文件 "+name+"（新节点直传）", t.Actor)
	ok(w, map[string]any{"message": "文件已上传", "item": map[string]any{
		"id": id, "slug": slug, "name": name, "display_name": displayName, "original_name": orig, "ext": ext,
		"mime": mimeType, "size": req.Size, "sha256": sha, "category": category, "description": desc,
		"downloads": 0, "enabled": true, "allow_download": allowDownload, "created_by": t.Actor, "created_at": now,
	}})
}

// ---------- 文件节点上的直传页面与上传接口 ----------

func controlAPIBase() string {
	b := strings.TrimRight(strings.TrimSpace(os.Getenv("QIZHI_CONTROL_API_BASE")), "/")
	if b == "" {
		b = "https://q.vbitai.com/huhu_api"
	}
	return b
}

func registerUploadedFile(req fileRegisterReq) error {
	body, _ := json.Marshal(req)
	u := controlAPIBase() + "/api/v1/internal/file-register"
	hreq, err := http.NewRequest(http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("X-File-Node-Token", fileNodeSecret())
	resp, err := fileNodeClient.Do(hreq)
	if err != nil {
		return fmt.Errorf("回源登记失败: %w", err)
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var m map[string]any
		_ = json.Unmarshal(rb, &m)
		if msg, _ := m["message"].(string); msg != "" {
			return errors.New(msg)
		}
		return fmt.Errorf("回源登记失败（HTTP %d）", resp.StatusCode)
	}
	return nil
}

const directUploadPage = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>直传上传 · 玄钥台云管理系统</title>
<style>
  *{box-sizing:border-box}
  body{margin:0;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif;background:#f4f6fb;color:#0f172a;padding:28px 14px}
  .card{max-width:640px;margin:0 auto;background:#fff;border:1px solid #e2e8f0;border-radius:14px;padding:24px;box-shadow:0 8px 30px rgba(15,23,42,.06)}
  h1{font-size:18px;margin:0 0 6px}
  .sub{font-size:13px;color:#64748b;margin-bottom:18px;line-height:1.6}
  label{display:block;font-size:13px;color:#334155;margin:12px 0 6px;font-weight:600}
  input[type=text],select,textarea{width:100%;padding:10px 12px;border:1px solid #cbd5e1;border-radius:8px;font-size:14px;outline:none;background:#fff}
  input[type=text]:focus,select:focus,textarea:focus{border-color:#0f766e;box-shadow:0 0 0 3px rgba(15,118,110,.12)}
  textarea{min-height:76px;resize:vertical}
  .row{display:flex;gap:12px}.row>div{flex:1}
  .check{display:flex;align-items:center;gap:8px;margin-top:14px;font-size:13px;color:#334155}
  .bar{height:10px;background:#e2e8f0;border-radius:99px;overflow:hidden;margin-top:14px;display:none}
  .bar>i{display:block;height:100%;width:0;background:linear-gradient(90deg,#0f766e,#14b8a6);transition:width .15s}
  .status{font-size:13px;color:#475569;margin-top:8px;min-height:20px}
  .err{color:#b91c1c}
  .ok{color:#0f766e}
  .btn{display:inline-flex;align-items:center;justify-content:center;padding:10px 18px;border-radius:8px;border:none;font-size:14px;font-weight:600;cursor:pointer;background:#0f766e;color:#fff;margin-top:16px}
  .btn:disabled{opacity:.55;cursor:not-allowed}
  .tip{font-size:12px;color:#94a3b8;margin-top:14px;line-height:1.6}
  .hidden{display:none}
</style>
</head>
<body>
<div class="card">
  <h1>新节点直传上传</h1>
  <div class="sub">文件直接上传到下载节点（不再经过旧服务器，速度更快）。上传完成后自动出现在后台「文件与更新 → 文件下载」列表。</div>
  <div class="row">
    <div>
      <label>分类</label>
      <select id="category">
        <option value="file">文件资料</option>
        <option value="apk">安装包（APK）</option>
        <option value="docs">文档资料（仅在线浏览）</option>
        <option value="video">视频（仅在线观看）</option>
      </select>
    </div>
    <div>
      <label>文件名称</label>
      <input type="text" id="name" placeholder="留空则使用原文件名">
    </div>
  </div>
  <label>显示名称（可选）</label>
  <input type="text" id="display_name" placeholder="客户下载页显示的名称">
  <label>描述（可选）</label>
  <textarea id="description" placeholder="补充说明"></textarea>
  <div class="check" id="allowWrap"><input type="checkbox" id="allow_download" checked><span>允许下载（文档/视频分类强制仅在线浏览）</span></div>
  <label>选择文件（最大 200MB）</label>
  <input type="file" id="file">
  <div class="bar" id="bar"><i></i></div>
  <div class="status" id="status"></div>
  <button class="btn" id="submit">开始上传</button>
  <div class="tip">上传完成后请回到后台刷新文件列表；如需添加到下载空间，请在后台「客户下载」里添加。</div>
</div>
<script>
var TICKET = "__TICKET__";
var cat = document.getElementById('category'), allow = document.getElementById('allow_download'), allowWrap = document.getElementById('allowWrap');
function syncAllow(){ var noDL = (cat.value === 'docs' || cat.value === 'video'); allow.disabled = noDL; if(noDL) allow.checked = false; }
cat.addEventListener('change', syncAllow); syncAllow();
var btn = document.getElementById('submit'), statusEl = document.getElementById('status'), bar = document.getElementById('bar'), barIn = bar.querySelector('i');
btn.addEventListener('click', function(){
  var f = document.getElementById('file').files[0];
  if(!f){ statusEl.className='status err'; statusEl.textContent='请选择文件'; return; }
  if(f.size > 200*1024*1024){ statusEl.className='status err'; statusEl.textContent='文件不能超过 200MB'; return; }
  var fd = new FormData();
  fd.append('ticket', TICKET);
  fd.append('category', cat.value);
  fd.append('name', document.getElementById('name').value.trim());
  fd.append('display_name', document.getElementById('display_name').value.trim());
  fd.append('description', document.getElementById('description').value.trim());
  fd.append('allow_download', allow.checked ? '1' : '0');
  fd.append('file', f, f.name);
  var xhr = new XMLHttpRequest();
  xhr.open('POST', '/upload');
  xhr.upload.onprogress = function(e){
    if(e.lengthComputable){
      var pct = Math.floor(e.loaded / e.total * 100);
      bar.style.display='block'; barIn.style.width = pct + '%';
      statusEl.className='status'; statusEl.textContent = '正在上传 ' + (e.loaded/1048576).toFixed(1) + ' MB / ' + (e.total/1048576).toFixed(1) + ' MB（' + pct + '%）';
    }
  };
  xhr.onload = function(){
    var r = {};
    try { r = JSON.parse(xhr.responseText || '{}'); } catch(e){}
    if(xhr.status >= 200 && xhr.status < 300 && r.ok){
      bar.style.display='block'; barIn.style.width='100%';
      statusEl.className='status ok';
      var it = r.item || {};
      statusEl.innerHTML = '上传成功：' + (it.display_name || it.name || '') + '（' + ((it.size||0)/1048576).toFixed(1) + ' MB）<br>可以回到后台刷新文件列表查看。';
      btn.disabled = true;
    } else {
      statusEl.className='status err';
      statusEl.textContent = (r && r.message) ? r.message : ('上传失败（HTTP ' + xhr.status + '）');
      btn.disabled = false;
    }
  };
  xhr.onerror = function(){ statusEl.className='status err'; statusEl.textContent='网络错误，上传失败'; btn.disabled=false; };
  statusEl.className='status'; statusEl.textContent='准备上传…'; btn.disabled = true;
  xhr.send(fd);
});
</script>
</body>
</html>`

func renderDirectUploadPage(w http.ResponseWriter, r *http.Request) {
	tok := strings.TrimSpace(r.URL.Query().Get("t"))
	if _, err := verifyUploadTicket(tok); err != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "<!DOCTYPE html><meta charset='utf-8'><body style='font-family:sans-serif;padding:40px;text-align:center'><h2>上传链接无效或已过期</h2><p>"+err.Error()+"</p><p>请回到后台重新点击「直传上传」。</p></body>")
		return
	}
	page := strings.Replace(directUploadPage, "__TICKET__", tok, 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, page)
}

func handleDirectUploadPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 220<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		fail(w, 400, "bad_request", "上传失败，请确认文件大小不超过 200MB")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	t, err := verifyUploadTicket(r.FormValue("ticket"))
	if err != nil {
		fail(w, 400, "bad_ticket", err.Error())
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		fail(w, 400, "bad_request", "请选择要上传的文件")
		return
	}
	defer file.Close()
	if hdr.Size > 220<<20 {
		fail(w, 400, "too_large", "文件大小超过限制（最大 200MB）")
		return
	}
	orig := strings.ToValidUTF8(filepath.Base(strings.TrimSpace(hdr.Filename)), "_")
	if orig == "" || orig == "." {
		orig = "file.bin"
	}
	ext := strings.ToLower(filepath.Ext(orig))
	if len(ext) > 12 {
		ext = ext[:12]
	}
	dir := fileNodeStorageDir()
	storage := randHex(6) + ext
	finalPath := filepath.Join(dir, storage)
	tmpPath := finalPath + ".uploading"
	f, err := os.Create(tmpPath)
	if err != nil {
		fail(w, 500, "server_error", "无法保存文件")
		return
	}
	h := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(file, maxFileUpload+1))
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		fail(w, 500, "server_error", "读取上传文件失败")
		return
	}
	if size > maxFileUpload {
		_ = os.Remove(tmpPath)
		fail(w, 400, "too_large", fmt.Sprintf("文件大小超过限制（最大 %d MB）", maxFileUpload>>20))
		return
	}
	if size == 0 {
		_ = os.Remove(tmpPath)
		fail(w, 400, "empty", "不能上传空文件")
		return
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		fail(w, 500, "server_error", "保存文件失败")
		return
	}
	_ = os.Chmod(finalPath, 0o644)
	mimeType := strings.TrimSpace(hdr.Header.Get("Content-Type"))
	if mimeType == "" || mimeType == "application/octet-stream" || strings.HasPrefix(mimeType, "multipart/") {
		mimeType = mime.TypeByExtension(ext)
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	req := fileRegisterReq{
		Ticket:      r.FormValue("ticket"),
		Storage:     storage,
		Original:    orig,
		Size:        size,
		SHA256:      hex.EncodeToString(h.Sum(nil)),
		Mime:        mimeType,
		Category:    r.FormValue("category"),
		Name:        r.FormValue("name"),
		DisplayName: r.FormValue("display_name"),
		Description: r.FormValue("description"),
		AllowDL:     r.FormValue("allow_download") != "0",
	}
	if err := registerUploadedFile(req); err != nil {
		_ = os.Remove(finalPath)
		fail(w, 502, "register_failed", err.Error())
		return
	}
	// 回读登记后的文件信息（名称可能被回填）
	item := map[string]any{
		"name": req.Name, "display_name": req.DisplayName, "size": size, "sha256": req.SHA256,
		"category": cleanFileCategory(req.Category), "actor": t.Actor,
	}
	if strings.TrimSpace(req.Name) == "" {
		item["name"] = orig
	}
	ok(w, map[string]any{"message": "文件已上传", "item": item})
}

func fileNodeStorageDir() string {
	dir := strings.TrimSpace(os.Getenv("QIZHI_FILE_NODE_DIR"))
	if dir == "" {
		dir = "/var/lib/xuanyao-files"
	}
	return dir
}

// 避免未使用导入报错（multipart 在 ParseMultipartForm 中隐式使用）
var _ multipart.File
var _ = strconv.Itoa
var _ = time.Second
