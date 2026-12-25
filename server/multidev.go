package main

import (
	"context"
	"strings"
)

func parseDeviceList(raw string) map[string]bool {
	out := map[string]bool{}
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ';' || r == '\t' || r == ' ' || r == '，' || r == '；'
	})
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f != "" {
			out[f] = true
		}
	}
	return out
}

func (s *Server) cardDevicePresent(ctx context.Context, nkey, device string) bool {
	if nkey == "" || device == "" {
		return false
	}
	var one int
	err := s.db.QueryRow(ctx, `SELECT 1 FROM card_devices WHERE nkey=$1 AND device=$2`, nkey, device).Scan(&one)
	return err == nil
}

func (s *Server) cardDeviceCount(ctx context.Context, nkey string) int64 {
	var n int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM card_devices WHERE nkey=$1`, nkey).Scan(&n)
	return n
}

func (s *Server) backfillCardDevice(ctx context.Context, c *Card) {
	if c == nil || c.BoundDevice == "" {
		return
	}
	_, _ = s.db.Exec(ctx, `INSERT INTO card_devices(card_id,nkey,app_id,device,device_name,bound_at,last_seen)
		VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (nkey,device) DO NOTHING`,
		c.ID, c.NKey, c.AppID, c.BoundDevice, c.DeviceName, c.ActivatedAt, c.LastVerifyAt)
}

func (s *Server) upsertCardDevice(ctx context.Context, c *Card, device, deviceName, model, osName, version, ip string, boundAt, lastSeen int64) {
	if c == nil || device == "" {
		return
	}
	_, _ = s.db.Exec(ctx, `INSERT INTO card_devices(card_id,nkey,app_id,device,device_name,model,os,version,ip,bound_at,last_seen)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (nkey,device) DO UPDATE SET
		  device_name=CASE WHEN EXCLUDED.device_name<>'' THEN EXCLUDED.device_name ELSE card_devices.device_name END,
		  model=CASE WHEN EXCLUDED.model<>'' THEN EXCLUDED.model ELSE card_devices.model END,
		  os=CASE WHEN EXCLUDED.os<>'' THEN EXCLUDED.os ELSE card_devices.os END,
		  version=CASE WHEN EXCLUDED.version<>'' THEN EXCLUDED.version ELSE card_devices.version END,
		  ip=EXCLUDED.ip, last_seen=EXCLUDED.last_seen`,
		c.ID, c.NKey, c.AppID, device, deviceName, model, osName, version, ip, boundAt, lastSeen)
}

func (s *Server) sessionWindowSec(ctx context.Context) int64 {
	w := int64(s.settingInt(ctx, "session_active_window_sec", 300))
	if w < 30 {
		w = 30
	}
	if w > 3600 {
		w = 3600
	}
	return w
}

func (s *Server) touchCardSession(ctx context.Context, appID, nkey, device string, now int64) {
	if nkey == "" || device == "" {
		return
	}
	_, _ = s.db.Exec(ctx, `INSERT INTO card_sessions(nkey,app_id,device,last_active,created_at)
		VALUES($1,$2,$3,$4,$4)
		ON CONFLICT (nkey,device) DO UPDATE SET last_active=EXCLUDED.last_active, app_id=EXCLUDED.app_id`,
		nkey, appID, device, now)
}

// checkConcurrency enforces optional concurrent-online limit. 0 = no extra limit beyond max_devices.
func (s *Server) checkConcurrency(ctx context.Context, card *Card, device string, now int64) (bool, int) {
	if card == nil || card.MaxConcurrent <= 0 {
		return true, 0
	}
	limit := card.MaxConcurrent
	if limit > 100 {
		limit = 100
	}
	since := now - s.sessionWindowSec(ctx)
	var others int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM card_sessions WHERE nkey=$1 AND device<>$2 AND last_active>=$3`,
		card.NKey, device, since).Scan(&others)
	if others >= int64(limit) {
		return false, limit
	}
	return true, limit
}
