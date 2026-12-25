package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	keyAlphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	keyLen      = 8
	pwAlphabet  = "abcdefghjkmnpqrstuvwxyz23456789"
	pbkdf2Iters = 120000
)

var cst = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}()

func nowUnix() int64 { return time.Now().Unix() }

func randBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

func randHex(nBytes int) string { return hex.EncodeToString(randBytes(nBytes)) }

func randFromAlphabet(n int, alphabet string) string {
	b := make([]byte, n)
	max := byte(len(alphabet))
	// rejection-free: alphabet lengths divide 256 for 32/36? not exactly; use modulo bias negligible for card keys
	raw := randBytes(n)
	for i := range b {
		b[i] = alphabet[int(raw[i])%len(alphabet)]
	}
	_ = max
	return string(b)
}

func newCardKey() string { return randFromAlphabet(keyLen, keyAlphabet) }

func newBatchNo(prefix string) string {
	return prefix + time.Now().In(cst).Format("20060102-150405") + "-" + strings.ToUpper(randHex(2))
}

func normKey(raw string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(raw) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func fmtKey(nkey string) string {
	if isDigits(nkey) || len(nkey) <= 8 {
		return nkey
	}
	var parts []string
	for i := 0; i < len(nkey); i += 4 {
		end := i + 4
		if end > len(nkey) {
			end = len(nkey)
		}
		parts = append(parts, nkey[i:end])
	}
	return strings.Join(parts, "-")
}

func makeToken(secret []byte, nkey, device string, expireAt int64) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(fmt.Sprintf("%s|%s|%d", nkey, device, expireAt)))
	return hex.EncodeToString(mac.Sum(nil))
}

func safeEqual(a, b string) bool {
	return hmac.Equal([]byte(a), []byte(b))
}

func pbkdf2SHA256(password, salt []byte, iter, keyLen int) []byte {
	prf := hmac.New(sha256.New, password)
	hashLen := prf.Size()
	numBlocks := (keyLen + hashLen - 1) / hashLen
	var buf [4]byte
	dk := make([]byte, 0, numBlocks*hashLen)
	for block := 1; block <= numBlocks; block++ {
		prf.Reset()
		prf.Write(salt)
		buf[0] = byte(block >> 24)
		buf[1] = byte(block >> 16)
		buf[2] = byte(block >> 8)
		buf[3] = byte(block)
		prf.Write(buf[:])
		t := prf.Sum(nil)
		u := make([]byte, len(t))
		copy(u, t)
		for i := 2; i <= iter; i++ {
			prf.Reset()
			prf.Write(u)
			u = prf.Sum(u[:0])
			for j := range t {
				t[j] ^= u[j]
			}
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}

func hashPassword(password, saltHex string, iters int) string {
	salt, err := hex.DecodeString(saltHex)
	if err != nil {
		salt = []byte(saltHex)
	}
	if iters <= 0 {
		iters = pbkdf2Iters
	}
	return hex.EncodeToString(pbkdf2SHA256([]byte(password), salt, iters, 32))
}

func verifyPasswordHash(password, saltHex, hash string, iters int) bool {
	if saltHex == "" || hash == "" {
		return false
	}
	return safeEqual(hashPassword(password, saltHex, iters), hash)
}

func fmtTS(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.Unix(ts, 0).In(cst).Format("2006-01-02 15:04:05")
}

func dayIndex(ts int64) int64 { return (ts + 8*3600) / 86400 }

func dayStart(now int64) int64 {
	t := time.Unix(now, 0).In(cst)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, cst).Unix()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		body = []byte(`{"ok":false,"message":"response encode error"}`)
		status = 500
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func ok(w http.ResponseWriter, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	data["ok"] = true
	writeJSON(w, 200, data)
}

func fail(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "code": code, "message": msg})
}

func readJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 8<<20))
	dec.UseNumber()
	if err := dec.Decode(dst); err != nil {
		if err == io.EOF {
			return nil
		}
		return err
	}
	return nil
}

func readMap(r *http.Request) (M, error) {
	m := M{}
	if err := readJSON(r, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = M{}
	}
	return m, nil
}

// M is a generic JSON object helper.
type M map[string]any

func (m M) Str(k string) string {
	v, ok := m[k]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "1"
		}
		return "0"
	default:
		return fmt.Sprintf("%v", t)
	}
}

func (m M) Int(k string) int64 {
	v, ok := m[k]
	if !ok || v == nil {
		return 0
	}
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return i
		}
		if f, err := t.Float64(); err == nil {
			return int64(f)
		}
	case float64:
		return int64(t)
	case string:
		if i, err := strconv.ParseInt(strings.TrimSpace(t), 10, 64); err == nil {
			return i
		}
		if f, err := strconv.ParseFloat(strings.TrimSpace(t), 64); err == nil {
			return int64(f)
		}
	case bool:
		if t {
			return 1
		}
		return 0
	case int:
		return int64(t)
	case int64:
		return t
	}
	return 0
}

func (m M) Float(k string) float64 {
	v, ok := m[k]
	if !ok || v == nil {
		return 0
	}
	switch t := v.(type) {
	case json.Number:
		f, _ := t.Float64()
		return f
	case float64:
		return t
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f
	}
	return 0
}

func (m M) Bool(k string) bool {
	v, ok := m[k]
	if !ok || v == nil {
		return false
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return t == "1" || t == "true" || t == "on" || t == "yes"
	case json.Number:
		return t.String() != "0"
	case float64:
		return t != 0
	}
	return false
}

func (m M) Strings(k string) []string {
	v, ok := m[k]
	if !ok || v == nil {
		return nil
	}
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		if strings.TrimSpace(t) == "" {
			return nil
		}
		var out []string
		if err := json.Unmarshal([]byte(t), &out); err == nil {
			return out
		}
		return []string{t}
	}
	return nil
}

func clientIP(r *http.Request) string {
	if xr := strings.TrimSpace(r.Header.Get("X-Real-IP")); xr != "" {
		return xr
	}
	if xf := r.Header.Get("X-Forwarded-For"); xf != "" {
		parts := strings.Split(xf, ",")
		if len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
			return strings.TrimSpace(parts[0])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func queryInt(r *http.Request, key string, def int64) int64 {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return def
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return def
	}
	return v
}

func queryStr(r *http.Request, key string) string {
	return strings.TrimSpace(r.URL.Query().Get(key))
}

func clamp(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func cardStatusOf(revoked bool, bound string, expireAt, now int64) (status string, expired bool) {
	expired = expireAt > 0 && now > expireAt
	if revoked {
		return "revoked", expired
	}
	if expired {
		return "expired", expired
	}
	if bound != "" {
		return "used", expired
	}
	return "unused", expired
}

func jsonStr(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func maskSecret(s string) string {
	if len(s) <= 8 {
		return "********"
	}
	return s[:4] + "..." + s[len(s)-4:]
}
