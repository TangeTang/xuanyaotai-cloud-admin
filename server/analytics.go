package main

import (
	"context"
	"net/http"
	"time"
)

func (s *Server) apiAnalytics(w http.ResponseWriter, r *http.Request) {
	if s.authAdmin(w, r, "read") == nil {
		return
	}
	ctx := r.Context()
	now := nowUnix()
	days := int(clamp(queryInt(r, "days", 30), 7, 90))
	appID := queryStr(r, "app_id")
	startDay := dayStart(now) - int64(days-1)*86400
	endTs := now

	created := make([]int64, days)
	activated := make([]int64, days)
	verifies := make([]int64, days)
	activeDev := make([]int64, days)
	newDev := make([]int64, days)

	fill := func(sql string, dst []int64) {
		rows, err := s.db.Query(ctx, sql, startDay, appID)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var d int64
			var n int64
			if err := rows.Scan(&d, &n); err == nil && d >= 0 && d < int64(days) {
				dst[d] = n
			}
		}
	}
	fill(`SELECT (created_at-$1)/86400 AS d, COUNT(*) FROM cards WHERE created_at>=$1 AND ($2='' OR app_id=$2) GROUP BY 1`, created)
	fill(`SELECT (activated_at-$1)/86400 AS d, COUNT(*) FROM cards WHERE activated_at>=$1 AND ($2='' OR app_id=$2) GROUP BY 1`, activated)
	fill(`SELECT (ts-$1)/86400 AS d, COUNT(*) FROM logs WHERE action='verify' AND ts>=$1 AND ($2='' OR app_id=$2) GROUP BY 1`, verifies)
	fill(`SELECT (ts-$1)/86400 AS d, COUNT(DISTINCT device) FROM logs WHERE ts>=$1 AND ($2='' OR app_id=$2) AND action IN ('verify','lease','activate') AND device<>'' GROUP BY 1`, activeDev)
	fill(`SELECT (first_seen-$1)/86400 AS d, COUNT(*) FROM devices WHERE first_seen>=$1 AND ($2='' OR app_id=$2) GROUP BY 1`, newDev)

	daily := make([]map[string]any, 0, days)
	for i := 0; i < days; i++ {
		ts := startDay + int64(i)*86400
		t := time.Unix(ts, 0).In(cst)
		daily = append(daily, map[string]any{
			"date": t.Format("2006-01-02"), "label": t.Format("01-02"),
			"created": created[i], "activated": activated[i], "verifies": verifies[i],
			"active_devices": activeDev[i], "new_devices": newDev[i],
		})
	}

	var cardsTotal, cardsActivated, cardsRevoked, cardsExpiring int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(CASE WHEN bound_device<>'' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN revoked=1 THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN bound_device<>'' AND revoked=0 AND expire_at>0 AND expire_at<=$1 THEN 1 ELSE 0 END),0)
		FROM cards WHERE ($2='' OR app_id=$2)`, now+7*86400, appID).Scan(&cardsTotal, &cardsActivated, &cardsRevoked, &cardsExpiring)
	var verifiesPeriod, activeDevicesPeriod, activeCardsPeriod int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*), COUNT(DISTINCT device), COUNT(DISTINCT card_key) FROM logs
		WHERE action='verify' AND ts>=$1 AND ($2='' OR app_id=$2)`, startDay, appID).Scan(&verifiesPeriod, &activeDevicesPeriod, &activeCardsPeriod)
	var devicesTotal, devicesOnline, devicesNewPeriod int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(CASE WHEN last_seen>=$1 THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN first_seen>=$2 THEN 1 ELSE 0 END),0)
		FROM devices WHERE ($3='' OR app_id=$3)`, now-900, startDay, appID).Scan(&devicesTotal, &devicesOnline, &devicesNewPeriod)
	var alertsPeriod, alertsOpen int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(CASE WHEN status='open' THEN 1 ELSE 0 END),0) FROM alerts
		WHERE created_at>=$1 AND ($2='' OR app_id=$2)`, startDay, appID).Scan(&alertsPeriod, &alertsOpen)

	var newCardsP, newActivatedP, newDevicesP int64
	for i := 0; i < days; i++ {
		newCardsP += created[i]
		newActivatedP += activated[i]
		newDevicesP += newDev[i]
	}

	// Funnel in period: created -> activated (any card with activated_at in period) -> verified (distinct cards verified in period)
	var verifiedCardsP int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(DISTINCT card_key) FROM logs WHERE action='verify' AND ts>=$1 AND ($2='' OR app_id=$2) AND card_key<>''`, startDay, appID).Scan(&verifiedCardsP)

	// Retention approximations from devices.first_seen / last_seen
	var d1Eligible, d1Retained, d7Eligible, d7Retained int64
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(CASE WHEN last_seen>=first_seen+86400 THEN 1 ELSE 0 END),0)
		FROM devices WHERE ($1='' OR app_id=$1) AND first_seen>=$2 AND first_seen<=$3`, appID, startDay, endTs-86400).Scan(&d1Eligible, &d1Retained)
	_ = s.db.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(CASE WHEN last_seen>=first_seen+7*86400 THEN 1 ELSE 0 END),0)
		FROM devices WHERE ($1='' OR app_id=$1) AND first_seen>=$2 AND first_seen<=$3`, appID, startDay, endTs-7*86400).Scan(&d7Eligible, &d7Retained)

	versions := []map[string]any{}
	if rows, err := s.db.Query(ctx, `SELECT COALESCE(NULLIF(version,''),'未知') v, COUNT(*) total,
		COALESCE(SUM(CASE WHEN last_seen>=$1 THEN 1 ELSE 0 END),0) online
		FROM devices WHERE ($2='' OR app_id=$2) GROUP BY 1 ORDER BY total DESC, v ASC LIMIT 12`, now-900, appID); err == nil {
		defer rows.Close()
		for rows.Next() {
			var v string
			var total, online int64
			if err := rows.Scan(&v, &total, &online); err == nil {
				versions = append(versions, map[string]any{"version": v, "total": total, "online": online})
			}
		}
	}
	osList := []map[string]any{}
	if rows, err := s.db.Query(ctx, `SELECT COALESCE(NULLIF(os,''),'未知') o, COUNT(*) total,
		COALESCE(SUM(CASE WHEN last_seen>=$1 THEN 1 ELSE 0 END),0) online
		FROM devices WHERE ($2='' OR app_id=$2) GROUP BY 1 ORDER BY total DESC, o ASC LIMIT 8`, now-900, appID); err == nil {
		defer rows.Close()
		for rows.Next() {
			var o string
			var total, online int64
			if err := rows.Scan(&o, &total, &online); err == nil {
				osList = append(osList, map[string]any{"os": o, "total": total, "online": online})
			}
		}
	}
	plans := []map[string]any{}
	if rows, err := s.db.Query(ctx, `SELECT COALESCE(NULLIF(plan_name,''),'未分类') p, COUNT(*) total,
		COALESCE(SUM(CASE WHEN bound_device<>'' THEN 1 ELSE 0 END),0) used
		FROM cards WHERE ($1='' OR app_id=$1) GROUP BY 1 ORDER BY total DESC, p ASC LIMIT 8`, appID); err == nil {
		defer rows.Close()
		for rows.Next() {
			var p string
			var total, used int64
			if err := rows.Scan(&p, &total, &used); err == nil {
				plans = append(plans, map[string]any{"plan": p, "total": total, "used": used})
			}
		}
	}

	_ = context.Background()
	ok(w, map[string]any{
		"app_id": appID, "days": days, "start": startDay, "generated_at": now,
		"summary": map[string]any{
			"cards_total": cardsTotal, "cards_activated": cardsActivated, "cards_revoked": cardsRevoked,
			"cards_expiring_7d": cardsExpiring,
			"new_cards": newCardsP, "new_activated": newActivatedP, "new_devices": newDevicesP,
			"devices_total": devicesTotal, "devices_online": devicesOnline, "active_devices": activeDevicesPeriod,
			"verifies": verifiesPeriod, "active_cards": activeCardsPeriod,
			"alerts_period": alertsPeriod, "alerts_open": alertsOpen,
			"overall_activation_rate":  ratePct(cardsActivated, cardsTotal),
			"period_activation_rate":   ratePct(newActivatedP, newCardsP),
		},
		"daily": daily,
		"funnel": []map[string]any{
			{"key": "created", "label": "新增卡密", "value": newCardsP},
			{"key": "activated", "label": "完成激活", "value": newActivatedP},
			{"key": "verified", "label": "已校验卡密", "value": verifiedCardsP},
		},
		"retention": map[string]any{
			"d1_eligible": d1Eligible, "d1_retained": d1Retained, "d1_rate": ratePct(d1Retained, d1Eligible),
			"d7_eligible": d7Eligible, "d7_retained": d7Retained, "d7_rate": ratePct(d7Retained, d7Eligible),
		},
		"versions": versions, "os": osList, "plans": plans,
	})
}

func ratePct(part, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return float64(int64(float64(part)*1000/float64(total)+0.5)) / 10
}
