package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
)

const (
	licenseCryptoStandard = "standard"
	licenseCryptoAES256   = "aes256"
)

// normalizeLicenseCryptoMode maps accepted aliases to the stored mode.
func normalizeLicenseCryptoMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "standard", "none", "off":
		return licenseCryptoStandard
	case "aes256", "aes256gcm", "aes-256-gcm", "aes_256_gcm":
		return licenseCryptoAES256
	default:
		return ""
	}
}

func decodeLicenseKey(raw string) ([]byte, bool) {
	raw = strings.TrimSpace(raw)
	if len(raw) != 64 {
		return nil, false
	}
	b, err := hex.DecodeString(raw)
	if err != nil || len(b) != 32 {
		return nil, false
	}
	return b, true
}

func normalizeLicenseKeyHex(raw string) (string, bool) {
	b, ok := decodeLicenseKey(raw)
	if !ok {
		return "", false
	}
	return hex.EncodeToString(b), true
}

// appLicenseCrypto returns the app's configured mode and decoded 32-byte key.
func (s *Server) appLicenseCrypto(ctx context.Context, appID string) (string, []byte) {
	var mode, keyHex string
	err := s.db.QueryRow(ctx, `SELECT COALESCE(license_crypto,'standard'),COALESCE(license_key,'') FROM apps WHERE app_id=$1`, appID).Scan(&mode, &keyHex)
	if err != nil {
		return licenseCryptoStandard, nil
	}
	mode = normalizeLicenseCryptoMode(mode)
	if mode != licenseCryptoAES256 {
		return licenseCryptoStandard, nil
	}
	key, ok := decodeLicenseKey(keyHex)
	if !ok {
		return licenseCryptoStandard, nil
	}
	return licenseCryptoAES256, key
}

func licenseKeyID(key []byte) string {
	sum := sha256.Sum256(append([]byte("qizhi-license-key-id:"), key...))
	return hex.EncodeToString(sum[:4])
}

// attachLicenseEnc adds the AES-256-GCM encrypted license envelope to a client
// response when the app enables aes256 mode. Existing plaintext fields are kept
// untouched so older clients keep working.
func (s *Server) attachLicenseEnc(ctx context.Context, appID, kind string, base map[string]any, fields map[string]any) {
	if base == nil {
		return
	}
	if okv, _ := base["ok"].(bool); !okv {
		return
	}
	mode, key := s.appLicenseCrypto(ctx, appID)
	if mode != licenseCryptoAES256 || len(key) != 32 {
		return
	}
	payload := map[string]any{
		"v": 1, "type": kind, "app_id": appID, "issued_at": nowUnix(), "nonce": randHex(8),
	}
	for k, v := range fields {
		payload[k] = v
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return
	}
	sealed := gcm.Seal(nil, nonce, raw, []byte(appID))
	base["license_enc"] = map[string]any{
		"alg":   "AES-256-GCM",
		"v":     1,
		"kid":   licenseKeyID(key),
		"nonce": base64.RawURLEncoding.EncodeToString(nonce),
		"data":  base64.RawURLEncoding.EncodeToString(sealed),
	}
}
