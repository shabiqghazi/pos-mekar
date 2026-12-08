package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"posmekar/internal/domain"
)

// Session adalah pengguna yang sedang login.
type Session struct {
	Token       string   `json:"-"`
	UserID      int64    `json:"user_id"`
	Username    string   `json:"username"`
	FullName    string   `json:"full_name"`
	Role        string   `json:"role"`
	RoleLabel   string   `json:"role_label"`
	App         string   `json:"app"`
	StationID   int64    `json:"station_id,omitempty"`
	StationCode string   `json:"station_code,omitempty"`
	StationName string   `json:"station_name,omitempty"`
	Permissions []string `json:"permissions"`
}

// Can memeriksa izin sesi.
func (s *Session) Can(perm string) bool { return Has(s.Role, perm) }

type ctxKey struct{}

// With menyimpan sesi di context.
func With(ctx context.Context, s *Session) context.Context {
	return context.WithValue(ctx, ctxKey{}, s)
}

// From mengambil sesi dari context.
func From(ctx context.Context) *Session { s, _ := ctx.Value(ctxKey{}).(*Session); return s }

// HashPassword membuat hash bcrypt.
func HashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	return string(b), err
}

// CheckPassword membandingkan password dengan hash.
func CheckPassword(hash, pw string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// LoginInput adalah permintaan login.
type LoginInput struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	App         string `json:"app"`
	StationCode string `json:"station_code"`
}

const (
	maxFailed = 5
	lockFor   = time.Minute
)

// Login memeriksa kredensial dan membuat sesi. Kunci 1 menit setelah 5 kali gagal.
func Login(ctx context.Context, db *sql.DB, in LoginInput) (string, *Session, error) {
	if in.App != "kasir" && in.App != "admin" {
		return "", nil, domain.Bad("Aplikasi tidak dikenal")
	}
	var (
		id          int64
		hash, role  string
		active      bool
		failed      int
		lockedUntil sql.NullString
	)
	err := db.QueryRowContext(ctx, `SELECT id, password_hash, role, active, failed_logins, locked_until FROM users WHERE username = ?`,
		strings.TrimSpace(in.Username)).Scan(&id, &hash, &role, &active, &failed, &lockedUntil)
	wrong := &domain.Error{Status: 401, Msg: "Nama pengguna atau kata sandi salah."}
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, wrong
	} else if err != nil {
		return "", nil, err
	}
	now := domain.Now()
	if lockedUntil.Valid && lockedUntil.String > now.Format(domain.TimeFormat) {
		return "", nil, &domain.Error{Status: 429, Code: "locked", Msg: "Terlalu banyak percobaan. Coba lagi 1 menit lagi."}
	}
	if !active {
		return "", nil, &domain.Error{Status: 403, Msg: "Akun ini sudah dinonaktifkan."}
	}
	if !CheckPassword(hash, in.Password) {
		failed++
		var lock any
		if failed >= maxFailed {
			lock = now.Add(lockFor).Format(domain.TimeFormat)
			failed = 0
		}
		_, _ = db.ExecContext(ctx, `UPDATE users SET failed_logins = ?, locked_until = ? WHERE id = ?`, failed, lock, id)
		return "", nil, wrong
	}
	_, _ = db.ExecContext(ctx, `UPDATE users SET failed_logins = 0, locked_until = NULL WHERE id = ?`, id)

	if in.App == "admin" && !Has(role, "admin.use") {
		return "", nil, &domain.Error{Status: 403, Msg: "Akun kasir hanya untuk aplikasi kasir."}
	}
	var stationID sql.NullInt64
	if in.App == "kasir" {
		if !Has(role, "pos.use") {
			return "", nil, &domain.Error{Status: 403, Msg: "Akun ini tidak untuk kasir."}
		}
		if err := db.QueryRowContext(ctx, `SELECT id FROM stations WHERE code = ? AND active = 1`, in.StationCode).Scan(&stationID); err != nil {
			return "", nil, domain.Bad("Meja kasir tidak terdaftar atau nonaktif")
		}
		// Satu pengguna satu shift terbuka; satu meja satu shift terbuka (SA 13 B.3). Tolak sebelum membuat sesi.
		hhmm := func(t string) string {
			if len(t) >= 16 {
				return strings.Replace(t[11:16], ":", ".", 1)
			}
			return t
		}
		var stName, openedAt string
		var otherStation int64
		if err := db.QueryRowContext(ctx, `SELECT s.station_id, st.name, s.opened_at FROM shifts s JOIN stations st ON st.id = s.station_id
			WHERE s.user_id = ? AND s.status <> 'closed'`, id).Scan(&otherStation, &stName, &openedAt); err == nil && otherStation != stationID.Int64 {
			return "", nil, &domain.Error{Status: 409, Code: "shift_elsewhere",
				Msg:    "Anda masih punya shift terbuka di " + stName + " (dibuka pukul " + hhmm(openedAt) + "). Tutup shift di " + stName + " dulu, atau minta Supervisi menutupnya dari admin.",
				Fields: map[string]string{"station": stName, "opened_at": hhmm(openedAt)}}
		}
		var who, stn string
		if err := db.QueryRowContext(ctx, `SELECT u.full_name, st.name, s.opened_at FROM shifts s JOIN users u ON u.id = s.user_id JOIN stations st ON st.id = s.station_id
			WHERE s.station_id = ? AND s.status <> 'closed' AND s.user_id <> ?`, stationID.Int64, id).Scan(&who, &stn, &openedAt); err == nil {
			return "", nil, &domain.Error{Status: 409, Code: "station_busy",
				Msg:    stn + " sedang dipakai " + who + " (shift dibuka pukul " + hhmm(openedAt) + "). Pilih meja lain atau minta " + who + " menutup shiftnya.",
				Fields: map[string]string{"user": who, "opened_at": hhmm(openedAt)}}
		}
	}
	token := newToken()
	ts := now.Format(domain.TimeFormat)
	if _, err := db.ExecContext(ctx, `INSERT INTO sessions (token, user_id, station_id, app, created_at, last_seen) VALUES (?, ?, ?, ?, ?, ?)`,
		token, id, stationID, in.App, ts, ts); err != nil {
		return "", nil, err
	}
	s, err := Lookup(ctx, db, token)
	return token, s, err
}

// Lookup mencari sesi aktif berdasarkan token.
func Lookup(ctx context.Context, db *sql.DB, token string) (*Session, error) {
	var s Session
	var stID sql.NullInt64
	var stCode, stName sql.NullString
	err := db.QueryRowContext(ctx, `SELECT s.token, u.id, u.username, u.full_name, u.role, s.app, s.station_id, st.code, st.name
		FROM sessions s JOIN users u ON u.id = s.user_id AND u.active = 1
		LEFT JOIN stations st ON st.id = s.station_id WHERE s.token = ?`, token).
		Scan(&s.Token, &s.UserID, &s.Username, &s.FullName, &s.Role, &s.App, &stID, &stCode, &stName)
	if err != nil {
		return nil, err
	}
	s.StationID, s.StationCode, s.StationName = stID.Int64, stCode.String, stName.String
	s.RoleLabel = RoleLabel(s.Role)
	s.Permissions = Permissions(s.Role)
	return &s, nil
}

// Touch memperbarui waktu terakhir sesi dipakai.
func Touch(ctx context.Context, db *sql.DB, token string) {
	_, _ = db.ExecContext(ctx, `UPDATE sessions SET last_seen = ? WHERE token = ?`, domain.Now().Format(domain.TimeFormat), token)
}

// Logout menghapus sesi.
func Logout(ctx context.Context, db *sql.DB, token string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM sessions WHERE token = ?`, token)
	return err
}

// KillUserSessions menghapus semua sesi pengguna (ganti peran / nonaktif / reset sandi).
func KillUserSessions(ctx context.Context, q domain.Q, userID int64) error {
	_, err := q.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
	return err
}
