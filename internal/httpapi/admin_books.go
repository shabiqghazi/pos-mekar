package httpapi

// Keuangan v1.3.0 (docs/02-system/18 §5): saldo awal, aset tetap, jurnal umum, bagan akun, tutup buku.

import (
	"database/sql"
	"net/http"

	"github.com/go-chi/chi/v5"

	"posmekar/internal/domain"
)

func (s *Server) adminBooksRoutes(r chi.Router) {
	r.With(need("finance.manage")).Get("/books", s.booksState)
	r.With(need("finance.manage")).Post("/books/opening", s.saveOpening)
	r.With(need("finance.manage")).Get("/books/accounts", s.booksAccounts)
	r.With(need("finance.manage")).Get("/books/assets", s.listAssets)
	r.With(need("finance.manage")).Post("/books/assets", s.createAsset)
	r.With(need("finance.manage")).Post("/books/assets/{id}/dispose", s.disposeAsset)
	r.With(need("finance.manage")).Post("/books/assets/{id}/cancel", s.cancelAsset)
	r.With(need("finance.manage")).Get("/books/journals", s.listJournals)
	r.With(need("finance.manage")).Post("/books/journals", s.createJournal)
	r.With(need("finance.manage")).Post("/books/journals/{id}/cancel", s.cancelJournal)
	r.With(need("finance.manage")).Post("/books/lock", s.setLock)
}

// booksState: saldo awal (atau perkiraan isian otomatis jika belum ada) dan tanggal tutup buku.
func (s *Server) booksState(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	op, err := domain.GetOpening(ctx, s.DB)
	if err != nil {
		fail(w, err)
		return
	}
	out := map[string]any{"opening": op, "locked_until": domain.LockedUntil(ctx, s.DB), "today": domain.Now().Format("2006-01-02")}
	if op == nil {
		rec, inv, pay, err := domain.OpeningAuto(ctx, s.DB)
		if err != nil {
			fail(w, err)
			return
		}
		var drawer int64
		_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM shifts WHERE status <> 'closed'`).Scan(&drawer)
		out["auto"] = map[string]any{"receivable": rec, "inventory": inv, "payable": pay, "open_shifts": drawer}
	}
	writeJSON(w, 200, out)
}

func (s *Server) saveOpening(w http.ResponseWriter, r *http.Request) {
	var in domain.BooksOpeningInput
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	var op *domain.Opening
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		op, err = domain.SaveOpening(r.Context(), tx, in, sessionOf(r).UserID)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, op)
}

func (s *Server) booksAccounts(w http.ResponseWriter, r *http.Request) {
	list, err := domain.Chart(r.Context(), s.DB)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, list)
}

func (s *Server) listAssets(w http.ResponseWriter, r *http.Request) {
	list, err := domain.ListAssets(r.Context(), s.DB)
	if err != nil {
		fail(w, err)
		return
	}
	if list == nil {
		list = []domain.AssetRow{}
	}
	writeJSON(w, 200, list)
}

func (s *Server) createAsset(w http.ResponseWriter, r *http.Request) {
	var in domain.AssetInput
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	var id int64
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		id, err = domain.CreateAsset(r.Context(), tx, in, sessionOf(r).UserID)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{"id": id})
}

func (s *Server) disposeAsset(w http.ResponseWriter, r *http.Request) {
	var in domain.DisposeInput
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		return domain.DisposeAsset(r.Context(), tx, idParam(r, "id"), in, sessionOf(r).UserID)
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) cancelAsset(w http.ResponseWriter, r *http.Request) {
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		return domain.CancelAsset(r.Context(), tx, idParam(r, "id"), sessionOf(r).UserID)
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) listJournals(w http.ResponseWriter, r *http.Request) {
	from, to := dateRange(r)
	ctx := r.Context()
	rows, err := s.DB.QueryContext(ctx, `SELECT j.id, j.number, j.jdate, j.memo, j.status, COALESCE(j.cancel_reason,''), j.created_at, u.full_name
		FROM journals j JOIN users u ON u.id = j.user_id WHERE j.jdate BETWEEN ? AND ? ORDER BY j.jdate DESC, j.id DESC`, from, to)
	if err != nil {
		fail(w, err)
		return
	}
	type line struct {
		Account string `json:"account"`
		Name    string `json:"name"`
		Debit   int64  `json:"debit"`
		Credit  int64  `json:"credit"`
		Note    string `json:"note"`
	}
	type jr struct {
		ID        int64  `json:"id"`
		Number    string `json:"number"`
		Date      string `json:"date"`
		Memo      string `json:"memo"`
		Status    string `json:"status"`
		Reason    string `json:"cancel_reason"`
		CreatedAt string `json:"created_at"`
		User      string `json:"user"`
		Total     int64  `json:"total"`
		Lines     []line `json:"lines"`
	}
	var out []*jr
	idx := map[int64]*jr{}
	for rows.Next() {
		j := &jr{Lines: []line{}}
		if err := rows.Scan(&j.ID, &j.Number, &j.Date, &j.Memo, &j.Status, &j.Reason, &j.CreatedAt, &j.User); err != nil {
			rows.Close()
			fail(w, err)
			return
		}
		out = append(out, j)
		idx[j.ID] = j
	}
	rows.Close()
	chart, err := domain.ChartMap(ctx, s.DB)
	if err != nil {
		fail(w, err)
		return
	}
	lr, err := s.DB.QueryContext(ctx, `SELECT l.journal_id, l.account_code, l.debit, l.credit, COALESCE(l.note,'') FROM journal_lines l
		JOIN journals j ON j.id = l.journal_id WHERE j.jdate BETWEEN ? AND ? ORDER BY l.journal_id, l.line_no`, from, to)
	if err != nil {
		fail(w, err)
		return
	}
	defer lr.Close()
	for lr.Next() {
		var id int64
		var l line
		if err := lr.Scan(&id, &l.Account, &l.Debit, &l.Credit, &l.Note); err != nil {
			fail(w, err)
			return
		}
		l.Name = chart[l.Account].Name
		if j := idx[id]; j != nil {
			j.Lines = append(j.Lines, l)
			j.Total += l.Debit
		}
	}
	if out == nil {
		out = []*jr{}
	}
	writeJSON(w, 200, map[string]any{"items": out, "from": from, "to": to})
}

func (s *Server) createJournal(w http.ResponseWriter, r *http.Request) {
	var in domain.JournalInput
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	var id int64
	var number string
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		id, number, err = domain.CreateJournal(r.Context(), tx, in, sessionOf(r).UserID)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{"id": id, "number": number})
}

func (s *Server) cancelJournal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		return domain.CancelJournal(r.Context(), tx, idParam(r, "id"), in.Reason, sessionOf(r).UserID)
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) setLock(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Date string `json:"date"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		return domain.SetLock(r.Context(), tx, in.Date, sessionOf(r).UserID)
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "locked_until": in.Date})
}
