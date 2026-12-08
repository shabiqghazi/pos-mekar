package httpapi

import (
	"database/sql"
	"encoding/base64"
	"net/http"
	"strings"

	"posmekar/internal/auth"
	"posmekar/internal/domain"
)

func (s *Server) publicInfo(w http.ResponseWriter, r *http.Request) {
	st, err := domain.StoreInfo(r.Context(), s.DB)
	if err != nil {
		fail(w, err)
		return
	}
	stations, err := queryMaps(r.Context(), s.DB, `SELECT id, code, name FROM stations WHERE active = 1 ORDER BY code`)
	if err != nil {
		fail(w, err)
		return
	}
	logo := ""
	if st.LogoHash != "" {
		logo = "/api/public/logo?h=" + st.LogoHash
	}
	writeJSON(w, 200, map[string]any{"store": st, "logo": logo, "stations": stations, "version": s.Version})
}

func (s *Server) publicLogo(w http.ResponseWriter, r *http.Request) {
	var b64 string
	_ = s.DB.QueryRowContext(r.Context(), `SELECT value FROM settings WHERE key = 'receipt_logo_png'`).Scan(&b64)
	data, err := base64.StdEncoding.DecodeString(b64)
	if b64 == "" || err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "max-age=86400")
	_, _ = w.Write(data)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in auth.LoginInput
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	token, sess, err := auth.Login(r.Context(), s.DB, in)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"token": token, "session": s.meData(r, sess)})
}

func (s *Server) meData(r *http.Request, sess *auth.Session) map[string]any {
	out := map[string]any{"user": sess}
	if sess.App == "kasir" {
		sh, _ := domain.OpenShiftOf(r.Context(), s.DB, sess.UserID)
		if sh != nil && sh.StationID != sess.StationID {
			out["shift_elsewhere"] = sh.StationName
			sh = nil
		}
		out["shift"] = sh
	}
	return out
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.meData(r, sessionOf(r)))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	_ = auth.Logout(r.Context(), s.DB, sessionOf(r).Token)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct{ Old, New string }
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	sess := sessionOf(r)
	var hash string
	if err := s.DB.QueryRowContext(r.Context(), `SELECT password_hash FROM users WHERE id = ?`, sess.UserID).Scan(&hash); err != nil {
		fail(w, err)
		return
	}
	if !auth.CheckPassword(hash, in.Old) {
		fail(w, &domain.Error{Status: 400, Msg: "Kata sandi lama salah", Fields: map[string]string{"old": "Salah"}})
		return
	}
	if len(strings.TrimSpace(in.New)) < 4 {
		fail(w, &domain.Error{Status: 400, Msg: "Kata sandi baru minimal 4 karakter", Fields: map[string]string{"new": "Minimal 4 karakter"}})
		return
	}
	h, err := auth.HashPassword(in.New)
	if err == nil {
		_, err = s.DB.ExecContext(r.Context(), `UPDATE users SET password_hash = ? WHERE id = ?`, h, sess.UserID)
	}
	if err == nil {
		// Keluarkan sesi lain, sesi ini tetap.
		_, err = s.DB.ExecContext(r.Context(), `DELETE FROM sessions WHERE user_id = ? AND token <> ?`, sess.UserID, sess.Token)
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

var _ = sql.ErrNoRows
