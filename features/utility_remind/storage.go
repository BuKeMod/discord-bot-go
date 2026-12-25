package remind

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"personal-discord-bot/internal/storage"
)

type repository struct {
	db      *sql.DB
	allowed func(string, string) bool
}
type job struct {
	ID, Guild, User, Message, Status string
	Due, Next, Lease                 int64
	Attempts                         int
}

const schemaV1 = `CREATE TABLE IF NOT EXISTS utility_remind_jobs (
 id TEXT PRIMARY KEY, guild TEXT NOT NULL, user TEXT NOT NULL, message TEXT NOT NULL,
 due INTEGER NOT NULL, next_attempt INTEGER NOT NULL, attempts INTEGER NOT NULL DEFAULT 0,
 status TEXT NOT NULL DEFAULT 'pending', lease_until INTEGER NOT NULL DEFAULT 0);
 CREATE INDEX IF NOT EXISTS utility_remind_due ON utility_remind_jobs(guild,status,next_attempt);
 CREATE INDEX IF NOT EXISTS utility_remind_owner ON utility_remind_jobs(guild,user);`

func Migrations() storage.Migrations {
	return storage.Migrations{Module: moduleID, Steps: []string{schemaV1}}
}

func (r *repository) migrate(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, schemaV1)
	return err
}

var errLimit = errors.New("เก็บได้ไม่เกิน 20 รายการต่อคน และ 1000 รายการต่อเซิร์ฟเวอร์ กรุณาลบรายการเก่าก่อน")

func (r *repository) add(ctx context.Context, j job) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var own, total int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM utility_remind_jobs WHERE guild=? AND user=?", j.Guild, j.User).Scan(&own); err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM utility_remind_jobs WHERE guild=? AND status IN ('pending','preparing','sending','processing')`, j.Guild).Scan(&total); err != nil {
		return err
	}
	if own >= 20 || total >= 1000 {
		return errLimit
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO utility_remind_jobs(id,guild,user,message,due,next_attempt) VALUES(?,?,?,?,?,?)", j.ID, j.Guild, j.User, j.Message, j.Due, j.Due)
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (r *repository) list(ctx context.Context, guild, user string) ([]job, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT id,message,due,status,attempts FROM utility_remind_jobs WHERE guild=? AND user=? ORDER BY due LIMIT 20", guild, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := []job{}
	for rows.Next() {
		var j job
		if err = rows.Scan(&j.ID, &j.Message, &j.Due, &j.Status, &j.Attempts); err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}
func (r *repository) cancel(ctx context.Context, guild, user, id string) (bool, error) {
	result, err := r.db.ExecContext(ctx, "DELETE FROM utility_remind_jobs WHERE id=? AND guild=? AND user=? AND status IN ('pending','failed','delivery_unknown')", id, guild, user)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}
func (r *repository) claim(ctx context.Context, guild string, now int64) (*job, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// A process that stopped after entering sending may already have delivered the message.
	if _, err := tx.ExecContext(ctx, `UPDATE utility_remind_jobs SET status=CASE WHEN status='preparing' THEN 'failed' ELSE 'delivery_unknown' END, lease_until=0
		WHERE lease_until<=? AND (status IN ('sending','processing') OR (status='preparing' AND attempts>=5)) AND (?='' OR guild=?)`, now, guild, guild); err != nil {
		return nil, err
	}
	var j job
	// Skip restricted guilds without consuming retries or starving other jobs.
	query := `SELECT id,guild,user,message,due,next_attempt,attempts FROM utility_remind_jobs j
 WHERE attempts<5 AND ((status='pending' AND next_attempt<=?) OR (status='preparing' AND lease_until<=?))
 AND NOT EXISTS (SELECT 1 FROM guild_modules WHERE guild=j.guild AND module='utility' AND enabled=0)`
	args := []any{now, now}
	if guild != "" {
		query += " AND guild=?"
		args = append(args, guild)
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY due", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		if err := rows.Scan(&j.ID, &j.Guild, &j.User, &j.Message, &j.Due, &j.Next, &j.Attempts); err != nil {
			return nil, err
		}
		if r.allowed == nil || r.allowed(j.Guild, "utility") {
			found = true
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if !found {
		return nil, tx.Commit()
	}
	j.Lease, j.Status = now+60, "preparing"
	_, err = tx.ExecContext(ctx, "UPDATE utility_remind_jobs SET status='preparing',lease_until=?,attempts=attempts+1 WHERE id=?", j.Lease, j.ID)
	if err != nil {
		return nil, err
	}
	j.Attempts++
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &j, nil
}
func (r *repository) startSend(ctx context.Context, j *job, now int64) (bool, error) {
	if r.allowed != nil && !r.allowed(j.Guild, "utility") {
		return false, r.releasePreparation(ctx, *j)
	}
	res, err := r.db.ExecContext(ctx, `UPDATE utility_remind_jobs AS j SET status='sending'
		WHERE id=? AND guild=? AND status='preparing' AND lease_until=? AND lease_until>?
		AND NOT EXISTS (SELECT 1 FROM guild_modules WHERE guild=j.guild AND module='utility' AND enabled=0)`, j.ID, j.Guild, j.Lease, now)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if n == 1 {
		j.Status = "sending"
	} else if err == nil {
		err = r.releasePreparation(ctx, *j)
	}
	return n == 1, err
}

func (r *repository) releasePreparation(ctx context.Context, j job) error {
	_, err := r.db.ExecContext(ctx, `UPDATE utility_remind_jobs SET status='pending',lease_until=0,attempts=MAX(0,attempts-1)
		WHERE id=? AND guild=? AND status='preparing' AND lease_until=?`, j.ID, j.Guild, j.Lease)
	return err
}

func (r *repository) complete(ctx context.Context, j job) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM utility_remind_jobs WHERE id=? AND status='sending' AND lease_until=?", j.ID, j.Lease)
	return err
}

func (r *repository) markUnknown(ctx context.Context, j job) error {
	_, err := r.db.ExecContext(ctx, "UPDATE utility_remind_jobs SET status='delivery_unknown',lease_until=0 WHERE id=? AND status='sending' AND lease_until=?", j.ID, j.Lease)
	return err
}
func (r *repository) retry(ctx context.Context, j job, now int64, permanent bool) error {
	status := "pending"
	if permanent || j.Attempts >= 5 {
		status = "failed"
	}
	delay := int64(60)
	for k := 1; k < j.Attempts && k < 5; k++ {
		delay *= 2
	}
	_, err := r.db.ExecContext(ctx, "UPDATE utility_remind_jobs SET status=?,next_attempt=?,lease_until=0 WHERE id=? AND status=? AND lease_until=?", status, now+delay, j.ID, j.Status, j.Lease)
	if err != nil {
		return fmt.Errorf("persist retry: %w", err)
	}
	return nil
}
