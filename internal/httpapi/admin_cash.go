package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"posmekar/internal/domain"
)

// Buku kas, kategori kas, biaya rutin (SA 17).

func (s *Server) adminCashRoutes(r chi.Router) {
	r.With(need("cash.manage")).Get("/cash", s.listCash)
	r.With(need("cash.manage")).Post("/cash", s.createCash)
	r.With(need("cash.manage")).Post("/cash/{id}/cancel", s.cancelCash)
	r.With(need("cash.manage")).Post("/cash/{id}/photo", s.putCashPhoto)
	r.With(need("cash.manage")).Get("/cash/{id}/photo", s.getCashPhoto)
	r.With(need("cash.manage")).Get("/cash/open-shifts", s.cashOpenShifts)
	r.With(need("cash.manage")).Get("/cash/categories", s.cashCategories)
	r.With(need("cash.manage")).Post("/cash/categories", s.saveCashCategory)
	r.With(need("cash.manage")).Put("/cash/categories/{id}", s.saveCashCategory)
	r.With(need("cash.manage")).Get("/cash/recurring", s.listRecurring)
	r.With(need("cash.manage")).Post("/cash/recurring", s.saveRecurring)
	r.With(need("cash.manage")).Put("/cash/recurring/{id}", s.saveRecurring)
}

const cashListSQL = `SELECT t.id, t.number, t.txn_date, t.direction, t.amount, t.source, t.note, t.photo IS NOT NULL AS has_photo,
	t.app, t.status, t.cancel_reason, t.created_at, t.shift_id, t.recurring_id,
	c.id AS category_id, c.name AS category, c.kind AS category_kind, u.full_name AS user, st.name AS station, cu.full_name AS cancelled_by
	FROM cash_txns t JOIN cash_categories c ON c.id = t.category_id JOIN users u ON u.id = t.user_id
	LEFT JOIN stations st ON st.id = t.station_id LEFT JOIN users cu ON cu.id = t.cancelled_by`

func (s *Server) listCash(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to := dateRange(r)
	where := []string{"t.txn_date BETWEEN ? AND ?"}
	args := []any{from, to}
	if d := q.Get("direction"); d == "in" || d == "out" {
		where = append(where, "t.direction = ?")
		args = append(args, d)
	}
	if c := qInt(r, "category_id", 0); c > 0 {
		where = append(where, "t.category_id = ?")
		args = append(args, c)
	}
	if src := q.Get("source"); src != "" {
		where = append(where, "t.source = ?")
		args = append(args, src)
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		where = append(where, "(t.note LIKE ? OR t.number = ?)")
		args = append(args, "%"+v+"%", v)
	}
	wh := " WHERE " + strings.Join(where, " AND ")
	var tin, tout int64
	if err := s.DB.QueryRowContext(r.Context(), `SELECT COALESCE(SUM(CASE WHEN direction = 'in' THEN amount END),0), COALESCE(SUM(CASE WHEN direction = 'out' THEN amount END),0)
		FROM cash_txns t`+wh+` AND t.status = 'posted'`, args...).Scan(&tin, &tout); err != nil {
		fail(w, err)
		return
	}
	query := cashListSQL + wh + ` ORDER BY t.txn_date DESC, t.id DESC`
	var total int64
	if err := s.DB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM ("+query+")", args...).Scan(&total); err != nil {
		fail(w, err)
		return
	}
	limit, offset := page(r)
	items, err := queryMaps(r.Context(), s.DB, query+" LIMIT ? OFFSET ?", append(append([]any{}, args...), limit, offset)...)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total, "page": offset/limit + 1, "per_page": limit, "total_in": tin, "total_out": tout})
}

func (s *Server) createCash(w http.ResponseWriter, r *http.Request) {
	var in domain.CashTxnInput
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	sess := sessionOf(r)
	in.App, in.UserID, in.StationID = "admin", sess.UserID, 0
	var res *domain.CashTxnResult
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var e error
		res, e = domain.CreateCashTxn(r.Context(), tx, in)
		return e
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, res)
}

func (s *Server) cancelCash(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		return domain.CancelCashTxn(r.Context(), tx, idParam(r, "id"), sessionOf(r).UserID, in.Reason)
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// attachDir adalah folder lampiran foto nota (data/lampiran).
func (s *Server) attachDir() string {
	dir := s.DataDir
	if dir == "" {
		dir = "data"
	}
	return filepath.Join(dir, "lampiran")
}

// putCashPhoto menyimpan foto nota (JPEG/PNG) dari formulir unggah (kolom "file").
// Browser sudah mengecilkan foto sebelum mengirim; batas di server 8 MB.
func (s *Server) putCashPhoto(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	var number string
	var old *string
	if err := s.DB.QueryRowContext(r.Context(), `SELECT number, photo FROM cash_txns WHERE id = ?`, id).Scan(&number, &old); err != nil {
		fail(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 9<<20)
	file, _, err := r.FormFile("file")
	if err != nil {
		fail(w, domain.Bad("Pilih foto nota (JPG/PNG, maksimal 8 MB)"))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		fail(w, domain.Bad("Foto terlalu besar (maksimal 8 MB)"))
		return
	}
	ext := ""
	switch {
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}):
		ext = ".jpg"
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		ext = ".png"
	default:
		fail(w, domain.Bad("File harus foto JPG atau PNG"))
		return
	}
	dir := s.attachDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fail(w, err)
		return
	}
	name := "kas-" + strconv.FormatInt(id, 10) + "-" + time.Now().Format("20060102150405") + ext
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		fail(w, err)
		return
	}
	if _, err := s.DB.ExecContext(r.Context(), `UPDATE cash_txns SET photo = ? WHERE id = ?`, name, id); err != nil {
		fail(w, err)
		return
	}
	_ = domain.Audit(r.Context(), s.DB, sessionOf(r).UserID, 0, "cash.photo", "cash_txns", id, map[string]any{"number": number, "file": name})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) getCashPhoto(w http.ResponseWriter, r *http.Request) {
	var name *string
	if err := s.DB.QueryRowContext(r.Context(), `SELECT photo FROM cash_txns WHERE id = ?`, idParam(r, "id")).Scan(&name); err != nil {
		fail(w, err)
		return
	}
	if name == nil || strings.ContainsAny(*name, `/\`) {
		fail(w, domain.NotFound("Belum ada foto nota"))
		return
	}
	data, err := os.ReadFile(filepath.Join(s.attachDir(), *name))
	if err != nil {
		fail(w, domain.NotFound("File foto tidak ditemukan di server"))
		return
	}
	ct := "image/jpeg"
	if strings.HasSuffix(*name, ".png") {
		ct = "image/png"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(data)
}

func (s *Server) cashOpenShifts(w http.ResponseWriter, r *http.Request) {
	items, err := queryMaps(r.Context(), s.DB, `SELECT s.id, st.name AS station, u.full_name AS cashier, s.opened_at FROM shifts s
		JOIN stations st ON st.id = s.station_id JOIN users u ON u.id = s.user_id WHERE s.status = 'open' ORDER BY st.name`)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

// ---------- Kategori ----------

func (s *Server) cashCategories(w http.ResponseWriter, r *http.Request) {
	all := r.URL.Query().Get("all") == "1"
	q := `SELECT c.id, c.name, c.kind, c.active, (SELECT COUNT(*) FROM cash_txns WHERE category_id = c.id) AS used FROM cash_categories c`
	if !all {
		q += ` WHERE c.active = 1`
	}
	items, err := queryMaps(r.Context(), s.DB, q+` ORDER BY c.sort, c.name`)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) saveCashCategory(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string `json:"name"`
		Kind   string `json:"kind"`
		Active *bool  `json:"active"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 60 {
		fail(w, &domain.Error{Status: 400, Msg: "Isi nama kategori", Fields: map[string]string{"name": "Isi nama kategori (maks. 60 huruf)"}})
		return
	}
	if domain.CashKindDir(in.Kind) == "" {
		fail(w, &domain.Error{Status: 400, Msg: "Pilih jenis kategori", Fields: map[string]string{"kind": "Pilih jenis"}})
		return
	}
	id := idParam(r, "id")
	ctx := r.Context()
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if id == 0 {
			res, err := tx.ExecContext(ctx, `INSERT INTO cash_categories (name, kind) VALUES (?, ?)`, in.Name, in.Kind)
			if err != nil {
				return dupName(err)
			}
			id, _ = res.LastInsertId()
			return domain.Audit(ctx, tx, sessionOf(r).UserID, 0, "cash_category.create", "cash_categories", id, in)
		}
		var oldKind string
		if err := tx.QueryRowContext(ctx, `SELECT kind FROM cash_categories WHERE id = ?`, id).Scan(&oldKind); err != nil {
			return err
		}
		if oldKind != in.Kind {
			var used int
			_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM cash_txns WHERE category_id = ?`, id).Scan(&used)
			if used > 0 {
				return &domain.Error{Status: 409, Msg: "Jenis kategori yang sudah dipakai tidak bisa diubah. Buat kategori baru.", Fields: map[string]string{"kind": "Sudah dipakai, tidak bisa diubah"}}
			}
		}
		active := 1
		if in.Active != nil && !*in.Active {
			active = 0
		}
		if _, err := tx.ExecContext(ctx, `UPDATE cash_categories SET name = ?, kind = ?, active = ? WHERE id = ?`, in.Name, in.Kind, active, id); err != nil {
			return dupName(err)
		}
		return domain.Audit(ctx, tx, sessionOf(r).UserID, 0, "cash_category.update", "cash_categories", id, in)
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"id": id})
}

func dupName(err error) error {
	if isUniqueErr(err) {
		return &domain.Error{Status: 409, Msg: "Nama sudah dipakai", Fields: map[string]string{"name": "Nama sudah dipakai"}}
	}
	return err
}

// ---------- Biaya rutin ----------

// recurringList mengembalikan biaya rutin aktif beserta status bulan ini:
// done (sudah dicatat bulan ini), due (sudah lewat tanggal dan belum dicatat).
func recurringList(ctx context.Context, q domain.Q, all bool) ([]map[string]any, error) {
	now := domain.Now()
	month := now.Format("2006-01")
	query := `SELECT r.id, r.name, r.category_id, c.name AS category, c.kind AS category_kind, r.amount, r.source, r.due_day, r.note, r.active,
		(SELECT t.id FROM cash_txns t WHERE t.recurring_id = r.id AND t.status = 'posted' AND substr(t.txn_date,1,7) = ? ORDER BY t.id DESC LIMIT 1) AS done_id,
		(SELECT t.amount FROM cash_txns t WHERE t.recurring_id = r.id AND t.status = 'posted' AND substr(t.txn_date,1,7) = ? ORDER BY t.id DESC LIMIT 1) AS done_amount,
		(SELECT t.txn_date FROM cash_txns t WHERE t.recurring_id = r.id AND t.status = 'posted' AND substr(t.txn_date,1,7) = ? ORDER BY t.id DESC LIMIT 1) AS done_date
		FROM cash_recurring r JOIN cash_categories c ON c.id = r.category_id`
	if !all {
		query += ` WHERE r.active = 1`
	}
	items, err := queryMaps(ctx, q, query+` ORDER BY r.due_day, r.name`, month, month, month)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		day, _ := it["due_day"].(int64)
		it["due_date"] = month + "-" + twoDigits(day)
		it["due"] = it["done_id"] == nil && it["active"] == int64(1) && int64(now.Day()) >= day
	}
	return items, nil
}

func twoDigits(n int64) string {
	if n < 10 {
		return "0" + strconv.FormatInt(n, 10)
	}
	return strconv.FormatInt(n, 10)
}

func (s *Server) listRecurring(w http.ResponseWriter, r *http.Request) {
	items, err := recurringList(r.Context(), s.DB, r.URL.Query().Get("all") == "1")
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) saveRecurring(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name       string `json:"name"`
		CategoryID int64  `json:"category_id"`
		Amount     int64  `json:"amount"`
		Source     string `json:"source"`
		DueDay     int64  `json:"due_day"`
		Note       string `json:"note"`
		Active     *bool  `json:"active"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	in.Name, in.Note = strings.TrimSpace(in.Name), strings.TrimSpace(in.Note)
	fields := map[string]string{}
	if in.Name == "" {
		fields["name"] = "Isi nama, mis. Listrik PLN"
	}
	if in.Amount < 0 {
		fields["amount"] = "Tidak boleh minus"
	}
	if in.DueDay < 1 || in.DueDay > 28 {
		fields["due_day"] = "Tanggal 1 sampai 28"
	}
	if in.Source != "safe" && in.Source != "bank" {
		fields["source"] = "Pilih kas toko atau rekening"
	}
	var kind string
	if err := s.DB.QueryRowContext(r.Context(), `SELECT kind FROM cash_categories WHERE id = ? AND active = 1`, in.CategoryID).Scan(&kind); err != nil {
		fields["category_id"] = "Pilih kategori"
	} else if domain.CashKindDir(kind) != "out" {
		fields["category_id"] = "Biaya rutin harus kategori uang keluar"
	}
	if len(fields) > 0 {
		fail(w, &domain.Error{Status: 400, Msg: "Periksa isian yang ditandai", Fields: fields})
		return
	}
	active := 1
	if in.Active != nil && !*in.Active {
		active = 0
	}
	id := idParam(r, "id")
	ctx := r.Context()
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if id == 0 {
			res, err := tx.ExecContext(ctx, `INSERT INTO cash_recurring (name, category_id, amount, source, due_day, note, active) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				in.Name, in.CategoryID, in.Amount, in.Source, in.DueDay, in.Note, active)
			if err != nil {
				return err
			}
			id, _ = res.LastInsertId()
		} else if _, err := tx.ExecContext(ctx, `UPDATE cash_recurring SET name = ?, category_id = ?, amount = ?, source = ?, due_day = ?, note = ?, active = ? WHERE id = ?`,
			in.Name, in.CategoryID, in.Amount, in.Source, in.DueDay, in.Note, active, id); err != nil {
			return err
		}
		return domain.Audit(ctx, tx, sessionOf(r).UserID, 0, "cash_recurring.save", "cash_recurring", id, in)
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"id": id})
}

// ---------- Kasir: kas keluar/masuk laci ----------

func (s *Server) kasirCashCategories(w http.ResponseWriter, r *http.Request) {
	items, err := queryMaps(r.Context(), s.DB, `SELECT id, name, kind FROM cash_categories WHERE active = 1 AND kind IN ('expense','income','capital') ORDER BY sort, name`)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) kasirCreateCash(w http.ResponseWriter, r *http.Request) {
	var in domain.CashTxnInput
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	sess := sessionOf(r)
	in.App, in.UserID, in.StationID, in.Date, in.Source, in.RecurringID = "kasir", sess.UserID, sess.StationID, "", "drawer", 0
	ctx := r.Context()
	var res *domain.CashTxnResult
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var kind string
		if err := tx.QueryRowContext(ctx, `SELECT kind FROM cash_categories WHERE id = ?`, in.CategoryID).Scan(&kind); err == nil && kind == "drawing" {
			return domain.Bad("Prive dicatat dari admin")
		}
		var e error
		res, e = domain.CreateCashTxn(ctx, tx, in)
		return e
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, res)
}

// kasirCashList: catatan kas laci di shift kasir yang sedang berjalan.
func (s *Server) kasirCashList(w http.ResponseWriter, r *http.Request) {
	sess := sessionOf(r)
	sh, err := domain.OpenShiftOf(r.Context(), s.DB, sess.UserID)
	if err != nil {
		fail(w, err)
		return
	}
	if sh == nil {
		writeJSON(w, 200, map[string]any{"items": []any{}})
		return
	}
	items, err := queryMaps(r.Context(), s.DB, cashListSQL+` WHERE t.shift_id = ? ORDER BY t.id DESC`, sh.ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}
