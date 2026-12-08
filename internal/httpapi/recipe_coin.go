package httpapi

// Racikan, Buka bahan, dan koin permainan (docs/02-system/08-racikan-koin.md §6).

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"posmekar/internal/domain"
)

func (s *Server) adminRecipeCoinRoutes(r chi.Router) {
	r.With(need("ingredient.open")).Get("/ingredients", s.ingredients)
	r.With(need("ingredient.open")).Get("/ingredient-openings", s.adminOpenings)
	r.With(need("ingredient.open")).Post("/ingredient-openings", s.adminOpenIngredient)
	r.With(need("ingredient.cancel")).Post("/ingredient-openings/{id}/cancel", s.cancelOpening)
	r.With(need("product.view")).Get("/coins", s.listCoins)
	r.With(need("product.view")).Get("/coin-counts", s.listCoinCounts)
	r.With(need("coin.count")).Post("/coin-counts", s.createCoinCount)
}

func (s *Server) getRecipe(w http.ResponseWriter, r *http.Request) {
	items, err := domain.GetRecipe(r.Context(), s.DB, idParam(r, "id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) putRecipe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []domain.RecipeItem `json:"items"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	id := idParam(r, "id")
	if err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		return domain.SaveRecipe(r.Context(), tx, id, in.Items, sessionOf(r).UserID)
	}); err != nil {
		fail(w, err)
		return
	}
	s.getRecipe(w, r)
}

// ingredients: bahan bermode "dibuka" di racikan aktif mana pun; all=1 = semua barang biasa yang stoknya dilacak.
func (s *Server) ingredients(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	where := []string{"p.active = 1", "p.kind = 'goods'", "p.track_stock = 1"}
	args := []any{}
	if r.URL.Query().Get("all") != "1" {
		where = append(where, `p.id IN (SELECT ri.ingredient_id FROM recipe_items ri JOIN products rp ON rp.id = ri.recipe_id
			WHERE ri.mode = 'opened' AND rp.active = 1)`)
	}
	if q != "" {
		where = append(where, `(p.search_name LIKE ? OR p.code = ? OR p.id IN (SELECT u.product_id FROM barcodes b JOIN product_units u ON u.id = b.unit_id WHERE b.code = ?))`)
		args = append(args, "%"+q+"%", q, q)
	}
	list, err := queryMaps(ctx, s.DB, `SELECT p.id, p.code, p.name, p.base_unit, p.stock_qty,
		(SELECT group_concat(rp.name, ', ') FROM recipe_items ri JOIN products rp ON rp.id = ri.recipe_id WHERE ri.ingredient_id = p.id AND rp.active = 1) AS used_in,
		(SELECT u.id FROM recipe_items ri JOIN product_units u ON u.id = ri.unit_id WHERE ri.ingredient_id = p.id AND ri.mode = 'opened' LIMIT 1) AS default_unit_id
		FROM products p WHERE `+strings.Join(where, " AND ")+` ORDER BY p.search_name LIMIT 50`, args...)
	if err != nil {
		fail(w, err)
		return
	}
	for _, p := range list {
		p["units"], _ = queryMaps(ctx, s.DB, `SELECT id, name, factor FROM product_units WHERE product_id = ? AND active = 1 ORDER BY factor DESC`, p["id"])
	}
	writeJSON(w, 200, map[string]any{"items": list})
}

func (s *Server) openIngredient(w http.ResponseWriter, r *http.Request, app string) {
	var in domain.OpeningInput
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	sess := sessionOf(r)
	in.App, in.UserID = app, sess.UserID
	var out *domain.OpeningResult
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		if app == "kasir" {
			in.StationID = sess.StationID
			// Tidak wajib shift (tidak menyentuh uang), tetapi dicatat jika ada.
			if sh, err := domain.OpenShiftOf(r.Context(), tx, sess.UserID); err == nil && sh != nil && sh.StationID == sess.StationID {
				in.ShiftID = sh.ID
			}
		}
		var err error
		out, err = domain.OpenIngredient(r.Context(), tx, in)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) kasirOpenIngredient(w http.ResponseWriter, r *http.Request) {
	s.openIngredient(w, r, "kasir")
}
func (s *Server) adminOpenIngredient(w http.ResponseWriter, r *http.Request) {
	s.openIngredient(w, r, "admin")
}

const openingSelect = `SELECT o.id, o.number, o.created_at, o.product_id, p.name, o.qty, u.name AS unit_name, o.base_qty, p.base_unit,
	o.value, o.note, o.app, st.code AS station, us.full_name AS user, o.status, o.cancel_reason, cu.full_name AS cancelled_by, o.cancelled_at
	FROM ingredient_openings o JOIN products p ON p.id = o.product_id JOIN product_units u ON u.id = o.unit_id
	LEFT JOIN stations st ON st.id = o.station_id LEFT JOIN users us ON us.id = o.user_id LEFT JOIN users cu ON cu.id = o.cancelled_by`

// kasirOpenings: riwayat Buka bahan hari ini di meja ini.
func (s *Server) kasirOpenings(w http.ResponseWriter, r *http.Request) {
	list, err := queryMaps(r.Context(), s.DB, openingSelect+` WHERE o.station_id = ? AND date(o.created_at) = ? ORDER BY o.id DESC`,
		sessionOf(r).StationID, domain.Now().Format("2006-01-02"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": list})
}

func (s *Server) adminOpenings(w http.ResponseWriter, r *http.Request) {
	from, to := dateRange(r)
	where := `date(o.created_at) BETWEEN ? AND ?`
	args := []any{from, to}
	if st := r.URL.Query().Get("status"); st != "" {
		where += ` AND o.status = ?`
		args = append(args, st)
	}
	list, err := queryMaps(r.Context(), s.DB, openingSelect+` WHERE `+where+` ORDER BY o.id DESC`, args...)
	if err != nil {
		fail(w, err)
		return
	}
	var total int64
	for _, o := range list {
		if o["status"] == "posted" {
			total += o["value"].(int64)
		}
	}
	count := len(list)
	if r.URL.Query().Get("page") != "" {
		limit, offset := page(r)
		if offset > len(list) {
			offset = len(list)
		}
		end := offset + limit
		if end > len(list) {
			end = len(list)
		}
		list = list[offset:end]
	}
	writeJSON(w, 200, map[string]any{"items": list, "total_value": total, "total": count, "from": from, "to": to})
}

func (s *Server) cancelOpening(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	id := idParam(r, "id")
	if err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		return domain.CancelOpening(r.Context(), tx, id, in.Reason, sessionOf(r).UserID)
	}); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) listCoins(w http.ResponseWriter, r *http.Request) {
	list, err := queryMaps(r.Context(), s.DB, `SELECT p.id, p.code, p.name, p.base_unit, p.stock_qty, p.active,
		bu.price AS price,
		(SELECT created_at FROM coin_counts WHERE product_id = p.id ORDER BY id DESC LIMIT 1) AS last_count_at,
		(SELECT counted_qty FROM coin_counts WHERE product_id = p.id ORDER BY id DESC LIMIT 1) AS last_counted,
		(SELECT lost_qty FROM coin_counts WHERE product_id = p.id ORDER BY id DESC LIMIT 1) AS last_lost
		FROM products p LEFT JOIN product_units bu ON bu.product_id = p.id AND bu.is_base = 1
		WHERE p.kind = 'coin' ORDER BY p.active DESC, p.search_name`)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": list})
}

func (s *Server) listCoinCounts(w http.ResponseWriter, r *http.Request) {
	where := []string{"1=1"}
	args := []any{}
	if pid := qInt(r, "product_id", 0); pid > 0 {
		where = append(where, "c.product_id = ?")
		args = append(args, pid)
	}
	if f := r.URL.Query().Get("from"); f != "" {
		where = append(where, "date(c.created_at) >= ?")
		args = append(args, f)
	}
	if t := r.URL.Query().Get("to"); t != "" {
		where = append(where, "date(c.created_at) <= ?")
		args = append(args, t)
	}
	cq := `SELECT c.id, c.created_at, c.product_id, p.name, c.system_qty, c.counted_qty, c.lost_qty, c.note, u.full_name AS user
		FROM coin_counts c JOIN products p ON p.id = c.product_id LEFT JOIN users u ON u.id = c.user_id
		WHERE ` + strings.Join(where, " AND ") + ` ORDER BY c.id DESC`
	if r.URL.Query().Get("page") != "" {
		s.listPaged(w, r, cq, args...)
		return
	}
	list, err := queryMaps(r.Context(), s.DB, cq+` LIMIT 200`, args...)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": list})
}

func (s *Server) createCoinCount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProductID  int64  `json:"product_id"`
		CountedQty *int64 `json:"counted_qty"`
		Note       string `json:"note"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	if in.CountedQty == nil {
		fail(w, fieldErr("counted_qty", "Isi jumlah koin hasil hitung"))
		return
	}
	var out *domain.CoinCountResult
	if err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		out, err = domain.CountCoins(r.Context(), tx, in.ProductID, *in.CountedQty, in.Note, sessionOf(r).UserID)
		return err
	}); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, out)
}
