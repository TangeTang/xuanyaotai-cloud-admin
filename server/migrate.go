package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type legacyPlan struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	Days      int64   `json:"days"`
	Price     float64 `json:"price"`
	Remark    string  `json:"remark"`
	CreatedAt int64   `json:"created_at"`
}

type legacyBatch struct {
	ID        int64  `json:"id"`
	BatchNo   string `json:"batch_no"`
	PlanID    *int64 `json:"plan_id"`
	PlanName  string `json:"plan_name"`
	Days      int64  `json:"days"`
	Count     int64  `json:"count"`
	Note      string `json:"note"`
	CreatedBy string `json:"created_by"`
	CreatedAt int64  `json:"created_at"`
}

type legacyCard struct {
	NKey           string `json:"nkey"`
	KeyFmt         string `json:"key_fmt"`
	Days           int64  `json:"days"`
	PlanID         *int64 `json:"plan_id"`
	PlanName       string `json:"plan_name"`
	BatchNo        string `json:"batch_no"`
	Note           string `json:"note"`
	CreatedAt      int64  `json:"created_at"`
	BoundDevice    string `json:"bound_device"`
	ActivatedAt    int64  `json:"activated_at"`
	ExpireAt       int64  `json:"expire_at"`
	Revoked        int    `json:"revoked"`
	LastVerifyAt   int64  `json:"last_verify_at"`
	LastIP         string `json:"last_ip"`
	LastDeviceName string `json:"last_device_name"`
}

type legacyLog struct {
	ID      int64  `json:"id"`
	Ts      int64  `json:"ts"`
	Action  string `json:"action"`
	CardKey string `json:"card_key"`
	Device  string `json:"device"`
	IP      string `json:"ip"`
	Detail  string `json:"detail"`
	Actor   string `json:"actor"`
}

type legacyDump struct {
	Meta       map[string]string `json:"meta"`
	Secret     string            `json:"secret"`
	AdminToken string            `json:"admin_token"`
	Plans      []legacyPlan      `json:"plans"`
	Batches    []legacyBatch     `json:"batches"`
	Cards      []legacyCard      `json:"cards"`
	Logs       []legacyLog       `json:"logs"`
}

func runMigrate(args []string) {
	if len(args) < 1 {
		log.Fatal("usage: qizhi-cards migrate <legacy_dump.json>")
	}
	dsn := os.Getenv("QIZHI_DSN")
	if dsn == "" {
		log.Fatal("QIZHI_DSN is required")
	}
	raw, err := os.ReadFile(args[0])
	if err != nil {
		log.Fatalf("read dump: %v", err)
	}
	var dump legacyDump
	if err := json.Unmarshal(raw, &dump); err != nil {
		log.Fatalf("parse dump: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsnWithAppName(dsn))
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer pool.Close()
	s := &Server{db: pool}
	if err := s.ensureSchema(ctx); err != nil {
		log.Fatalf("schema: %v", err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		log.Fatalf("begin: %v", err)
	}
	defer tx.Rollback(ctx)
	now := nowUnix()

	if dump.Secret != "" {
		if _, err := tx.Exec(ctx, `INSERT INTO settings(k,v,updated_at) VALUES('hmac_secret',$1,$2)
			ON CONFLICT (k) DO UPDATE SET v=EXCLUDED.v, updated_at=EXCLUDED.updated_at`, dump.Secret, now); err != nil {
			log.Fatalf("settings secret: %v", err)
		}
	}
	if dump.AdminToken != "" {
		if _, err := tx.Exec(ctx, `INSERT INTO settings(k,v,updated_at) VALUES('admin_token',$1,$2)
			ON CONFLICT (k) DO UPDATE SET v=EXCLUDED.v, updated_at=EXCLUDED.updated_at`, dump.AdminToken, now); err != nil {
			log.Fatalf("settings admin_token: %v", err)
		}
	}
	adminUser := dump.Meta["admin_user"]
	if adminUser == "" {
		adminUser = "admin"
	}
	_, _ = tx.Exec(ctx, `INSERT INTO settings(k,v,updated_at) VALUES('legacy_admin_user',$1,$2)
		ON CONFLICT (k) DO UPDATE SET v=EXCLUDED.v, updated_at=EXCLUDED.updated_at`, adminUser, now)

	// owner admin with legacy password hash
	iters := 120000
	if v := dump.Meta["admin_pass_iters"]; v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			iters = n
		}
	}
	var adminExists int
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM admins WHERE username=$1`, adminUser).Scan(&adminExists)
	if adminExists == 0 && dump.Meta["admin_pass_hash"] != "" {
		if _, err := tx.Exec(ctx, `INSERT INTO admins(username,password_hash,salt,iters,role,created_at) VALUES($1,$2,$3,$4,'owner',$5)`,
			adminUser, dump.Meta["admin_pass_hash"], dump.Meta["admin_pass_salt"], iters, now); err != nil {
			log.Fatalf("admin: %v", err)
		}
	}

	for _, p := range dump.Plans {
		if _, err := tx.Exec(ctx, `INSERT INTO plans(id,app_id,name,days,price,remark,status,created_at)
			VALUES($1,'default',$2,$3,$4,$5,1,$6) ON CONFLICT DO NOTHING`,
			p.ID, p.Name, p.Days, p.Price, p.Remark, p.CreatedAt); err != nil {
			log.Fatalf("plan %d: %v", p.ID, err)
		}
	}
	_, _ = tx.Exec(ctx, `SELECT setval(pg_get_serial_sequence('plans','id'), GREATEST(COALESCE((SELECT MAX(id) FROM plans),1),1))`)

	for _, b := range dump.Batches {
		var pid int64
		if b.PlanID != nil {
			pid = *b.PlanID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO batches(id,batch_no,app_id,plan_id,plan_name,days,count,note,created_by,created_at)
			VALUES($1,$2,'default',$3,$4,$5,$6,$7,$8,$9) ON CONFLICT DO NOTHING`,
			b.ID, b.BatchNo, pid, b.PlanName, b.Days, b.Count, b.Note, b.CreatedBy, b.CreatedAt); err != nil {
			log.Fatalf("batch %s: %v", b.BatchNo, err)
		}
	}
	_, _ = tx.Exec(ctx, `SELECT setval(pg_get_serial_sequence('batches','id'), GREATEST(COALESCE((SELECT MAX(id) FROM batches),1),1))`)

	for _, c := range dump.Cards {
		var pid int64
		if c.PlanID != nil {
			pid = *c.PlanID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO cards(nkey,key_fmt,app_id,days,plan_id,plan_name,batch_no,note,created_at,
			bound_device,device_name,activated_at,expire_at,revoked,last_verify_at,last_ip)
			VALUES($1,$2,'default',$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) ON CONFLICT DO NOTHING`,
			c.NKey, c.KeyFmt, c.Days, pid, c.PlanName, c.BatchNo, c.Note, c.CreatedAt,
			c.BoundDevice, c.LastDeviceName, c.ActivatedAt, c.ExpireAt, c.Revoked, c.LastVerifyAt, c.LastIP); err != nil {
			log.Fatalf("card %s: %v", c.NKey, err)
		}
		if c.BoundDevice != "" {
			first := c.ActivatedAt
			if first == 0 {
				first = c.CreatedAt
			}
			last := c.LastVerifyAt
			if last == 0 {
				last = first
			}
			verifyCount := 0
			if c.LastVerifyAt > 0 {
				verifyCount = 1
			}
			_, _ = tx.Exec(ctx, `INSERT INTO devices(app_id,device,card_nkey,first_ip,last_ip,first_seen,last_seen,verify_count)
				VALUES('default',$1,$2,$3,$3,$4,$5,$6) ON CONFLICT (app_id,device) DO NOTHING`,
				c.BoundDevice, c.NKey, c.LastIP, first, last, verifyCount)
		}
	}

	for _, l := range dump.Logs {
		if _, err := tx.Exec(ctx, `INSERT INTO logs(id,ts,app_id,action,card_key,device,ip,detail,actor)
			VALUES($1,$2,'default',$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`,
			l.ID, l.Ts, l.Action, l.CardKey, l.Device, l.IP, l.Detail, l.Actor); err != nil {
			log.Fatalf("log %d: %v", l.ID, err)
		}
	}
	_, _ = tx.Exec(ctx, `SELECT setval(pg_get_serial_sequence('logs','id'), GREATEST(COALESCE((SELECT MAX(id) FROM logs),1),1))`)

	_, _ = tx.Exec(ctx, `INSERT INTO settings(k,v,updated_at) VALUES('migrated_from_sqlite_at',$1,$2)
		ON CONFLICT (k) DO UPDATE SET v=EXCLUDED.v, updated_at=EXCLUDED.updated_at`, fmt.Sprintf("%d", now), now)

	if err := tx.Commit(ctx); err != nil {
		log.Fatalf("commit: %v", err)
	}
	var cards, plans, batches, logs int64
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM cards`).Scan(&cards)
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM plans`).Scan(&plans)
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM batches`).Scan(&batches)
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM logs`).Scan(&logs)
	log.Printf("migration done: cards=%d plans=%d batches=%d logs=%d", cards, plans, batches, logs)
}
