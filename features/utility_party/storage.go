package utility_party

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"personal-discord-bot/internal/storage"
)

type Party struct {
	ID         int64
	GuildID    string
	ChannelID  string
	MessageID  string
	HostID     string
	Game       string
	MaxPlayers int
	TargetTime string
	Note       string
	CreatedAt  int64
	ExpiresAt  int64
	Status     string // 'open', 'full', 'expired', 'cancelled'
}

type PartyMember struct {
	PartyID  int64
	UserID   string
	Role     string // 'main', 'sub'
	JoinedAt int64
}

type repository struct {
	db    *sql.DB
	locks [64]sync.Mutex
}

func (r *repository) lockParty(id int64) func() {
	mu := &r.locks[uint64(id)%uint64(len(r.locks))]
	mu.Lock()
	return mu.Unlock
}

func (p Party) accepting(now int64) bool {
	return (p.Status == "open" || p.Status == "full") && (p.ExpiresAt == 0 || p.ExpiresAt > now)
}

const schemaV1 = `
CREATE TABLE IF NOT EXISTS utility_parties (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    guild_id TEXT NOT NULL,
    channel_id TEXT NOT NULL,
    message_id TEXT NOT NULL DEFAULT '',
    host_id TEXT NOT NULL,
    game TEXT NOT NULL,
    max_players INTEGER NOT NULL DEFAULT 5,
    target_time TEXT NOT NULL DEFAULT '',
    note TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    status TEXT NOT NULL DEFAULT 'open'
);
CREATE INDEX IF NOT EXISTS idx_utility_parties_msg ON utility_parties(message_id);
CREATE INDEX IF NOT EXISTS idx_utility_parties_status ON utility_parties(status, expires_at);

CREATE TABLE IF NOT EXISTS utility_party_members (
    party_id INTEGER NOT NULL,
    user_id TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'main',
    joined_at INTEGER NOT NULL,
    PRIMARY KEY (party_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_utility_party_members_party ON utility_party_members(party_id, role, joined_at);
CREATE TABLE IF NOT EXISTS utility_party_card_updates (party_id INTEGER PRIMARY KEY);
CREATE TRIGGER IF NOT EXISTS utility_party_queue_card AFTER UPDATE OF status,host_id ON utility_parties
WHEN NEW.message_id<>'' BEGIN
 INSERT OR IGNORE INTO utility_party_card_updates(party_id) VALUES (NEW.id);
END;`

func Migrations() storage.Migrations {
	return storage.Migrations{Module: moduleID, Steps: []string{schemaV1}}
}

func (r *repository) migrate(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, schemaV1+`
UPDATE utility_parties AS p SET host_id=COALESCE((SELECT m.user_id FROM utility_party_members m
 WHERE m.party_id=p.id ORDER BY m.role,m.joined_at,m.user_id LIMIT 1),p.host_id)
 WHERE p.status IN ('open','full') AND NOT EXISTS (SELECT 1 FROM utility_party_members m WHERE m.party_id=p.id AND m.user_id=p.host_id);
`)
	return err
}

func (r *repository) createParty(ctx context.Context, p *Party) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `
INSERT INTO utility_parties (guild_id, channel_id, message_id, host_id, game, max_players, target_time, note, created_at, expires_at, status)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.GuildID, p.ChannelID, p.MessageID, p.HostID, p.Game, p.MaxPlayers, p.TargetTime, p.Note, p.CreatedAt, p.ExpiresAt, p.Status)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	// Automatically add host as the first main player
	_, err = tx.ExecContext(ctx, `
INSERT INTO utility_party_members (party_id, user_id, role, joined_at)
VALUES (?, ?, 'main', ?)`, id, p.HostID, p.CreatedAt)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	p.ID = id
	return id, nil
}

func (r *repository) setMessageID(ctx context.Context, partyID int64, messageID string) error {
	res, err := r.db.ExecContext(ctx, "UPDATE utility_parties SET message_id=?,status='open' WHERE id=? AND status='publishing'", messageID, partyID)
	changed, err := partyChanged(res, err)
	if err == nil && !changed {
		return errors.New("party publication is no longer pending")
	}
	return err
}

func (r *repository) getParty(ctx context.Context, partyID int64) (*Party, error) {
	var p Party
	err := r.db.QueryRowContext(ctx, `
SELECT id, guild_id, channel_id, message_id, host_id, game, max_players, target_time, note, created_at, expires_at, status
FROM utility_parties WHERE id=?`, partyID).Scan(
		&p.ID, &p.GuildID, &p.ChannelID, &p.MessageID, &p.HostID, &p.Game, &p.MaxPlayers, &p.TargetTime, &p.Note, &p.CreatedAt, &p.ExpiresAt, &p.Status,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *repository) getPartyByMessageID(ctx context.Context, messageID string) (*Party, error) {
	var p Party
	err := r.db.QueryRowContext(ctx, `
SELECT id, guild_id, channel_id, message_id, host_id, game, max_players, target_time, note, created_at, expires_at, status
FROM utility_parties WHERE message_id=?`, messageID).Scan(
		&p.ID, &p.GuildID, &p.ChannelID, &p.MessageID, &p.HostID, &p.Game, &p.MaxPlayers, &p.TargetTime, &p.Note, &p.CreatedAt, &p.ExpiresAt, &p.Status,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *repository) getMembers(ctx context.Context, partyID int64) ([]PartyMember, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT party_id, user_id, role, joined_at
FROM utility_party_members
WHERE party_id=?
ORDER BY role ASC, joined_at ASC, user_id ASC`, partyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var members []PartyMember
	for rows.Next() {
		var m PartyMember
		if err := rows.Scan(&m.PartyID, &m.UserID, &m.Role, &m.JoinedAt); err != nil {
			return nil, err
		}
		members = append(members, m)
	}
	return members, nil
}

type JoinResult struct {
	ActionTaken string // "joined_main", "joined_sub", "switched_to_main", "switched_to_sub", "already_in_role", "main_full", "party_closed"
	IsNowFull   bool
}

func (r *repository) join(ctx context.Context, partyID int64, userID, targetRole string) (JoinResult, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return JoinResult{}, err
	}
	defer tx.Rollback()

	var p Party
	err = tx.QueryRowContext(ctx, `
SELECT id,max_players,status,expires_at FROM utility_parties WHERE id=?`, partyID).Scan(&p.ID, &p.MaxPlayers, &p.Status, &p.ExpiresAt)
	if err != nil {
		return JoinResult{}, err
	}

	now := time.Now().Unix()
	if !p.accepting(now) {
		return JoinResult{ActionTaken: "party_closed"}, nil
	}

	var currentRole string
	err = tx.QueryRowContext(ctx, `
SELECT role FROM utility_party_members WHERE party_id=? AND user_id=?`, partyID, userID).Scan(&currentRole)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return JoinResult{}, err
	}

	if currentRole == targetRole {
		return JoinResult{ActionTaken: "already_in_role"}, nil
	}

	var mainCount int
	err = tx.QueryRowContext(ctx, `
SELECT COUNT(*) FROM utility_party_members WHERE party_id=? AND role='main'`, partyID).Scan(&mainCount)
	if err != nil {
		return JoinResult{}, err
	}

	if targetRole == "main" {
		if mainCount >= p.MaxPlayers {
			return JoinResult{ActionTaken: "main_full"}, nil
		}

		if currentRole == "sub" {
			_, err = tx.ExecContext(ctx, "UPDATE utility_party_members SET role='main', joined_at=? WHERE party_id=? AND user_id=?", now, partyID, userID)
			if err != nil {
				return JoinResult{}, err
			}
		} else {
			_, err = tx.ExecContext(ctx, "INSERT INTO utility_party_members (party_id, user_id, role, joined_at) VALUES (?, ?, 'main', ?)", partyID, userID, now)
			if err != nil {
				return JoinResult{}, err
			}
		}
		mainCount++
	} else { // targetRole == "sub"
		if currentRole == "main" {
			_, err = tx.ExecContext(ctx, "UPDATE utility_party_members SET role='sub', joined_at=? WHERE party_id=? AND user_id=?", now, partyID, userID)
			if err != nil {
				return JoinResult{}, err
			}
			mainCount--
		} else {
			_, err = tx.ExecContext(ctx, "INSERT INTO utility_party_members (party_id, user_id, role, joined_at) VALUES (?, ?, 'sub', ?)", partyID, userID, now)
			if err != nil {
				return JoinResult{}, err
			}
		}
	}

	isNowFull := mainCount >= p.MaxPlayers
	newStatus := "open"
	if isNowFull {
		newStatus = "full"
	}

	_, err = tx.ExecContext(ctx, "UPDATE utility_parties SET status=? WHERE id=?", newStatus, partyID)
	if err != nil {
		return JoinResult{}, err
	}

	if err := tx.Commit(); err != nil {
		return JoinResult{}, err
	}

	action := "joined_" + targetRole
	if currentRole != "" {
		action = "switched_to_" + targetRole
	}

	return JoinResult{ActionTaken: action, IsNowFull: isNowFull && p.Status != "full"}, nil
}

type LeaveResult struct {
	WasMember      bool
	PromotedUserID string // If a sub member was automatically promoted to main
	IsNowOpen      bool
	PartyCancelled bool
	PartyClosed    bool
}

func (r *repository) leave(ctx context.Context, partyID int64, userID string) (LeaveResult, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return LeaveResult{}, err
	}
	defer tx.Rollback()

	var p Party
	err = tx.QueryRowContext(ctx, `
SELECT id,host_id,max_players,status,expires_at FROM utility_parties WHERE id=?`, partyID).Scan(&p.ID, &p.HostID, &p.MaxPlayers, &p.Status, &p.ExpiresAt)
	if err != nil {
		return LeaveResult{}, err
	}
	if !p.accepting(time.Now().Unix()) {
		return LeaveResult{PartyClosed: true}, nil
	}

	var currentRole string
	err = tx.QueryRowContext(ctx, `
SELECT role FROM utility_party_members WHERE party_id=? AND user_id=?`, partyID, userID).Scan(&currentRole)
	if errors.Is(err, sql.ErrNoRows) {
		return LeaveResult{WasMember: false}, nil
	}
	if err != nil {
		return LeaveResult{}, err
	}

	_, err = tx.ExecContext(ctx, "DELETE FROM utility_party_members WHERE party_id=? AND user_id=?", partyID, userID)
	if err != nil {
		return LeaveResult{}, err
	}

	promotedUser := ""
	if currentRole == "main" {
		// Try to promote the earliest sub member
		var subUserID string
		err = tx.QueryRowContext(ctx, `
SELECT user_id FROM utility_party_members WHERE party_id=? AND role='sub' ORDER BY joined_at,user_id LIMIT 1`, partyID).Scan(&subUserID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return LeaveResult{}, err
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, "UPDATE utility_party_members SET role='main' WHERE party_id=? AND user_id=?", partyID, subUserID)
			if err != nil {
				return LeaveResult{}, err
			}
			promotedUser = subUserID
		}
	}

	var remainingCount, mainCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(CASE WHEN role='main' THEN 1 END) FROM utility_party_members WHERE party_id=?`, partyID).Scan(&remainingCount, &mainCount); err != nil {
		return LeaveResult{}, err
	}

	if remainingCount == 0 {
		// All members left, cancel party
		if _, err := tx.ExecContext(ctx, "UPDATE utility_parties SET status='cancelled' WHERE id=?", partyID); err != nil {
			return LeaveResult{}, err
		}
		return LeaveResult{WasMember: true, PartyCancelled: true}, tx.Commit()
	}

	// Prefer the oldest main member, then the oldest reserve without changing their role.
	if userID == p.HostID {
		var newHostID string
		if err := tx.QueryRowContext(ctx, "SELECT user_id FROM utility_party_members WHERE party_id=? ORDER BY role,joined_at,user_id LIMIT 1", partyID).Scan(&newHostID); err != nil {
			return LeaveResult{}, err
		}
		p.HostID = newHostID
	}

	isNowOpen := mainCount < p.MaxPlayers
	newStatus := "open"
	if mainCount >= p.MaxPlayers {
		newStatus = "full"
	}
	if _, err := tx.ExecContext(ctx, "UPDATE utility_parties SET status=?,host_id=? WHERE id=?", newStatus, p.HostID, partyID); err != nil {
		return LeaveResult{}, err
	}

	if err := tx.Commit(); err != nil {
		return LeaveResult{}, err
	}

	return LeaveResult{
		WasMember:      true,
		PromotedUserID: promotedUser,
		IsNowOpen:      isNowOpen,
	}, nil
}

func (r *repository) cancel(ctx context.Context, partyID int64, userID string, admin bool) (bool, error) {
	return partyChanged(r.db.ExecContext(ctx, `UPDATE utility_parties SET status='cancelled' WHERE id=? AND status IN ('open','full')
		AND (expires_at=0 OR expires_at>?) AND (? OR (host_id=? AND EXISTS
		(SELECT 1 FROM utility_party_members WHERE party_id=utility_parties.id AND user_id=?)))`, partyID, time.Now().Unix(), admin, userID, userID))
}

func (r *repository) getExpiredParties(ctx context.Context, nowUnix int64) ([]Party, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT id, guild_id, channel_id, message_id, host_id, game, max_players, target_time, note, created_at, expires_at, status
FROM utility_parties
WHERE status IN ('open', 'full') AND expires_at > 0 AND expires_at <= ?`, nowUnix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var parties []Party
	for rows.Next() {
		var p Party
		if err := rows.Scan(
			&p.ID, &p.GuildID, &p.ChannelID, &p.MessageID, &p.HostID, &p.Game, &p.MaxPlayers, &p.TargetTime, &p.Note, &p.CreatedAt, &p.ExpiresAt, &p.Status,
		); err != nil {
			return nil, err
		}
		parties = append(parties, p)
	}
	return parties, rows.Err()
}

func (r *repository) markExpired(ctx context.Context, partyID, now int64) (bool, error) {
	return partyChanged(r.db.ExecContext(ctx, `UPDATE utility_parties SET status='expired' WHERE id=? AND status IN ('open','full') AND expires_at>0 AND expires_at<=?`, partyID, now))
}

func partyChanged(result sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func (r *repository) discardPublishing(ctx context.Context, id int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	deleted, err := partyChanged(tx.ExecContext(ctx, "DELETE FROM utility_parties WHERE id=? AND status='publishing'", id))
	if err != nil || !deleted {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM utility_party_members WHERE party_id=?", id); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *repository) workIDs(ctx context.Context, query string) ([]int64, error) {
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *repository) clearCardUpdate(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM utility_party_card_updates WHERE party_id=?", id)
	return err
}
