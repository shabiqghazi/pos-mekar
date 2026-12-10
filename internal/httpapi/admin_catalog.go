package httpapi

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"

	"posmekar/internal/auth"
	"posmekar/internal/domain"
)

func (s *Server) adminRoutes(r chi.Router) {
	r.Use(s.authed("admin"))
	r.Use(need("admin.use"))
	r.Get("/dashboard", s.dashboard)
	r.With(need("product.view")).Get("/lookup/{code}", s.adminLookup)

	r.With(need("product.view")).Get("/products/pick", s.pickProducts)
	r.With(need("product.view")).Get("/products", s.listProducts)
	r.With(need("product.view")).Get("/products/{id}", s.getProduct)
	r.With(need("product.edit")).Post("/products", s.saveProduct)
	r.With(need("product.edit")).Put("/products/{id}", s.saveProduct)
	r.With(need("price.edit")).Put("/products/{id}/prices", s.saveProductPrices)
	r.With(need("product.view")).Get("/products/{id}/recipe", s.getRecipe)
	r.With(need("product.edit")).Put("/products/{id}/recipe", s.putRecipe)
	r.With(need("stock.receive")).Post("/products/quick", s.quickProduct)
	r.With(need("product.view")).Get("/categories", s.listCategories)
	r.With(need("product.edit")).Post("/categories", s.createCategory)
	r.With(need("product.view")).Get("/barcodes/check", s.checkBarcode)

	r.With(need("promo.manage")).Get("/promotions", s.listPromotions)
	r.With(need("promo.manage")).Post("/promotions", s.savePromotion)
	r.With(need("promo.manage")).Put("/promotions/{id}", s.savePromotion)
	r.With(need("promo.manage")).Get("/bundles", s.listBundles)
	r.With(need("promo.manage")).Get("/bundles/{id}", s.getBundle)
	r.With(need("promo.manage")).Post("/bundles", s.saveBundle)
	r.With(need("promo.manage")).Put("/bundles/{id}", s.saveBundle)

	r.With(need("member.manage")).Get("/members/pick", s.pickMembers)
	r.With(need("member.manage")).Get("/members", s.listMembers)
	r.With(need("member.create")).Post("/members", s.adminCreateMember)
	r.With(need("member.manage")).Put("/members/{id}", s.updateMember)
	r.With(need("member.manage")).Get("/member-tiers", s.getTiers)
	r.With(need("member.manage")).Put("/member-tiers", s.putTiers)

	s.adminRecipeCoinRoutes(r)
	s.adminOpsRoutes(r)
	s.adminSystemRoutes(r)
	s.adminReportRoutes(r)
	s.adminCashRoutes(r)
	s.adminBooksRoutes(r)
}

func (s *Server) adminLookup(w http.ResponseWriter, r *http.Request) {
	out, err := s.lookupCode(r, strings.TrimSpace(chi.URLParam(r, "code")))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, out)
}

// ---------- Barang ----------

func (s *Server) listProducts(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	where := []string{"1=1"}
	args := []any{}
	if q != "" {
		where = append(where, `(p.search_name LIKE ? OR p.code = ? OR p.id IN (SELECT u.product_id FROM barcodes b JOIN product_units u ON u.id = b.unit_id WHERE b.code = ?))`)
		args = append(args, "%"+q+"%", q, q)
	}
	switch r.URL.Query().Get("filter") {
	case "needs_price":
		where = append(where, `p.active = 1 AND p.price_mode = 'fixed' AND EXISTS (SELECT 1 FROM product_units WHERE product_id = p.id AND active = 1 AND price = 0)`)
	case "inactive":
		where = append(where, `p.active = 0`)
	case "recipe_empty":
		where = append(where, `p.active = 1 AND p.kind = 'recipe' AND NOT EXISTS (SELECT 1 FROM recipe_items WHERE recipe_id = p.id)`)
	case "all":
	default:
		where = append(where, `p.active = 1`)
	}
	if c := qInt(r, "category_id", 0); c > 0 {
		where = append(where, `p.category_id = ?`)
		args = append(args, c)
	}
	if k := r.URL.Query().Get("kind"); k != "" {
		where = append(where, `p.kind = ?`)
		args = append(args, k)
	}
	wh := strings.Join(where, " AND ")
	order := "p.search_name"
	if q != "" { // barcode/kode persis, lalu nama diawali q, lalu mengandung q
		lit := "'" + strings.ReplaceAll(q, "'", "''") + "'"
		lik := "'" + strings.ReplaceAll(strings.NewReplacer("%", "", "_", "").Replace(q), "'", "''") + "%'"
		order = `CASE WHEN p.code = ` + lit + ` OR p.id IN (SELECT u.product_id FROM barcodes b JOIN product_units u ON u.id = b.unit_id WHERE b.code = ` + lit + `) THEN 0
			WHEN p.search_name LIKE ` + lik + ` THEN 1 ELSE 2 END, p.search_name, p.id`
	}
	s.listJSON(w, r, `SELECT COUNT(*) FROM products p WHERE `+wh,
		`SELECT p.id, p.code, p.name, c.name AS category, p.base_unit, p.price_mode, p.track_stock, p.stock_qty, p.min_stock, p.active, p.kind, p.vat_taxable,
		(p.kind = 'recipe' AND NOT EXISTS (SELECT 1 FROM recipe_items WHERE recipe_id = p.id)) AS recipe_empty,
		bu.price AS base_price, bu.member_price,
		(SELECT COUNT(*) FROM product_units WHERE product_id = p.id AND active = 1) AS unit_count,
		(SELECT group_concat(code, ', ') FROM barcodes WHERE unit_id = bu.id) AS barcodes,
		(p.price_mode = 'fixed' AND EXISTS (SELECT 1 FROM product_units WHERE product_id = p.id AND active = 1 AND price = 0)) AS needs_price
		FROM products p LEFT JOIN categories c ON c.id = p.category_id
		LEFT JOIN product_units bu ON bu.product_id = p.id AND bu.is_base = 1
		WHERE `+wh+` ORDER BY `+order, args...)
}

func (s *Server) productUnits(ctx context.Context, q domain.Q, productID int64, includeInactive bool) ([]map[string]any, error) {
	cond := "AND active = 1"
	if includeInactive {
		cond = ""
	}
	units, err := queryMaps(ctx, q, `SELECT id, name, factor, price, member_price, is_base, active FROM product_units
		WHERE product_id = ? `+cond+` ORDER BY factor, id`, productID)
	if err != nil {
		return nil, err
	}
	for _, u := range units {
		codes, _ := queryMaps(ctx, q, `SELECT code FROM barcodes WHERE unit_id = ? ORDER BY code`, u["id"])
		list := []string{}
		for _, c := range codes {
			list = append(list, c["code"].(string))
		}
		u["barcodes"] = list
		ws, _ := queryMaps(ctx, q, `SELECT id, min_qty, promo_price AS price FROM promotions WHERE type = 'wholesale' AND active = 1 AND unit_id = ? ORDER BY min_qty`, u["id"])
		u["wholesale"] = ws
	}
	return units, nil
}

func (s *Server) getProduct(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	ctx := r.Context()
	p, err := queryMap(ctx, s.DB, `SELECT p.id, p.code, p.name, p.category_id, c.name AS category, p.base_unit, p.price_mode, p.track_stock,
		p.ref_cost_c, p.last_cost_c, p.stock_qty, p.min_stock, p.active, p.created_at, p.updated_at, p.kind, p.vat_taxable
		FROM products p LEFT JOIN categories c ON c.id = p.category_id WHERE p.id = ?`, id)
	if err != nil {
		fail(w, domain.NotFound("Barang tidak ditemukan"))
		return
	}
	if p["units"], err = s.productUnits(ctx, s.DB, id, false); err != nil {
		fail(w, err)
		return
	}
	p["price_history"], _ = queryMaps(ctx, s.DB, `SELECT a.at, u.full_name AS user, a.data FROM audit_log a LEFT JOIN users u ON u.id = a.user_id
		WHERE a.entity = 'products' AND a.entity_id = ? AND a.action = 'price.change' ORDER BY a.id DESC LIMIT 50`, id)
	p["batches"], _ = queryMaps(ctx, s.DB, `SELECT id, source, received_at, qty_in, qty_remaining, unit_cost_c, expiry_date FROM stock_batches
		WHERE product_id = ? AND qty_remaining > 0 ORDER BY received_at, id`, id)
	var pending int64
	_ = s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(qty),0) FROM stock_consumptions WHERE product_id = ? AND pending = 1`, id).Scan(&pending)
	p["pending_qty"] = pending
	if p["kind"] == domain.KindRecipe {
		p["recipe"], _ = domain.GetRecipe(ctx, s.DB, id)
	}
	p["kind_locked"] = domain.CanChangeKind(ctx, s.DB, id) != nil
	writeJSON(w, 200, p)
}

type unitReq struct {
	ID          int64          `json:"id"`
	Name        string         `json:"name"`
	Factor      int64          `json:"factor"`
	Price       int64          `json:"price"`
	MemberPrice *int64         `json:"member_price"`
	Barcodes    []string       `json:"barcodes"`
	Wholesale   []wholesaleReq `json:"wholesale"`
}

type wholesaleReq struct {
	MinQty int64 `json:"min_qty"`
	Price  int64 `json:"price"`
}

type productReq struct {
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	CategoryID *int64    `json:"category_id"`
	PriceMode  string    `json:"price_mode"`
	RefCost    float64   `json:"ref_cost"` // rupiah per satuan dasar (boleh pecahan)
	MinStock   *int64    `json:"min_stock"`
	Active     *bool     `json:"active"`
	Units      []unitReq `json:"units"`
	Kind       string    `json:"kind"`        // goods, recipe, coin; kosong = tetap (ubah) / goods (baru)
	VatTaxable *bool     `json:"vat_taxable"` // kena PPN penjualan; diubah hanya dengan izin price.edit (SA 09 §2.1)
	// Recipe opsional: daftar bahan racikan disimpan dalam transaksi yang sama.
	Recipe *[]domain.RecipeItem `json:"recipe"`
}

func fieldErr(field, msg string) error {
	return &domain.Error{Status: 400, Msg: msg, Fields: map[string]string{field: msg}}
}

// SaveProductTx menyimpan barang beserta satuan, barcode, harga, grosir. Dipakai juga oleh impor.
func SaveProductTx(ctx context.Context, tx *sql.Tx, sess *auth.Session, id int64, in productReq, canPrice bool) (int64, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Code = strings.TrimSpace(in.Code)
	if in.Name == "" {
		return 0, fieldErr("name", "Nama barang wajib diisi")
	}
	if in.PriceMode == "" {
		in.PriceMode = "fixed"
	}
	if in.PriceMode != "fixed" && in.PriceMode != "open" {
		return 0, domain.Bad("Cara harga tidak dikenal")
	}
	// Jenis produk (SA 08 §1).
	var oldKind string
	if id != 0 {
		if err := tx.QueryRowContext(ctx, `SELECT kind FROM products WHERE id = ?`, id).Scan(&oldKind); err != nil {
			return 0, domain.NotFound("Barang tidak ditemukan")
		}
	}
	if in.Kind == "" {
		in.Kind = oldKind
		if in.Kind == "" {
			in.Kind = domain.KindGoods
		}
	}
	switch in.Kind {
	case domain.KindGoods, domain.KindRecipe, domain.KindCoin:
	case domain.KindService:
		return 0, fieldErr("kind", "Jenis jasa belum tersedia")
	default:
		return 0, fieldErr("kind", "Jenis barang tidak dikenal")
	}
	if id != 0 && in.Kind != oldKind {
		if err := domain.CanChangeKind(ctx, tx, id); err != nil {
			return 0, err
		}
	}
	if in.Kind != domain.KindGoods && in.PriceMode == "open" {
		return 0, fieldErr("price_mode", "Harga diisi kasir hanya untuk barang biasa")
	}
	if len(in.Units) == 0 {
		return 0, domain.Bad("Isi minimal satu satuan")
	}
	var base *unitReq
	names := map[string]bool{}
	for i := range in.Units {
		u := &in.Units[i]
		u.Name = strings.TrimSpace(u.Name)
		if u.Name == "" || u.Factor < 1 {
			return 0, domain.Bad("Satuan baris %d: nama dan isi wajib diisi", i+1)
		}
		if names[strings.ToLower(u.Name)] {
			return 0, domain.Bad("Satuan %s ditulis dua kali", u.Name)
		}
		names[strings.ToLower(u.Name)] = true
		if u.Factor == 1 {
			if base != nil {
				return 0, domain.Bad("Hanya boleh satu satuan dengan isi 1 (satuan terkecil)")
			}
			base = u
		}
		if u.Price < 0 {
			return 0, domain.Bad("Harga tidak boleh minus")
		}
	}
	if base == nil {
		return 0, domain.Bad("Harus ada satu satuan terkecil dengan isi 1")
	}
	track := 1
	if in.PriceMode == "open" {
		// 05 §7: punya harga jual per satuan (mis. kg Rp25.000, dasar gram);
		// tidak ikut harga member/grosir.
		for i := range in.Units {
			if in.Units[i].Price <= 0 {
				return 0, domain.Bad("Barang harga diisi kasir wajib punya harga jual per %s", in.Units[i].Name)
			}
			in.Units[i].MemberPrice = nil
			in.Units[i].Wholesale = nil
		}
		if !domain.OpenPriceTracksStock {
			track = 0 // asumsi lama P1: stok tidak dilacak
		}
	}
	if in.Kind != domain.KindGoods {
		track = 0 // racikan & koin: stok tidak dilacak FIFO
		in.RefCost = 0
		if in.Kind == domain.KindRecipe {
			in.MinStock = nil
		}
	}
	active := in.Active == nil || *in.Active
	refC := int64(in.RefCost*100 + 0.5)
	now := domain.Now().Format(domain.TimeFormat)
	var code any
	if in.Code != "" {
		code = in.Code
	}
	if id == 0 {
		res, err := tx.ExecContext(ctx, `INSERT INTO products (code, name, search_name, category_id, base_unit, price_mode, track_stock, ref_cost_c, min_stock, active, created_at, updated_at, kind)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, code, in.Name, strings.ToLower(in.Name), in.CategoryID, base.Name, in.PriceMode, track, refC, in.MinStock, active, now, now, in.Kind)
		if isUniqueErr(err) {
			return 0, fieldErr("code", "Kode barang "+in.Code+" sudah dipakai")
		}
		if err != nil {
			return 0, err
		}
		id, _ = res.LastInsertId()
	} else {
		_, err := tx.ExecContext(ctx, `UPDATE products SET code = ?, name = ?, search_name = ?, category_id = ?, base_unit = ?, price_mode = ?,
			track_stock = CASE WHEN ? = 0 THEN 0 ELSE 1 END, ref_cost_c = ?, min_stock = ?, active = ?, updated_at = ?, kind = ? WHERE id = ?`,
			code, in.Name, strings.ToLower(in.Name), in.CategoryID, base.Name, in.PriceMode, track, refC, in.MinStock, active, now, in.Kind, id)
		if isUniqueErr(err) {
			return 0, fieldErr("code", "Kode barang "+in.Code+" sudah dipakai")
		}
		if err != nil {
			return 0, err
		}
		if in.PriceMode == "fixed" && in.Kind == domain.KindGoods {
			// Barang yang semula harga diisi kasir lalu jadi harga tetap mulai dilacak stoknya.
			_, _ = tx.ExecContext(ctx, `UPDATE products SET track_stock = 1 WHERE id = ? AND track_stock = 0 AND stock_qty = 0`, id)
		}
	}

	if in.VatTaxable != nil && canPrice {
		if _, err := tx.ExecContext(ctx, `UPDATE products SET vat_taxable = ? WHERE id = ?`, *in.VatTaxable, id); err != nil {
			return 0, err
		}
	}

	// Satuan lama.
	type oldUnit struct {
		name   string
		price  int64
		member sql.NullInt64
		factor int64
	}
	olds := map[int64]oldUnit{}
	rows, err := tx.QueryContext(ctx, `SELECT id, name, price, member_price, factor FROM product_units WHERE product_id = ?`, id)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var uid int64
		var o oldUnit
		if err := rows.Scan(&uid, &o.name, &o.price, &o.member, &o.factor); err != nil {
			rows.Close()
			return 0, err
		}
		olds[uid] = o
	}
	rows.Close()
	// Lepas semua barcode & status dasar barang ini, lalu pasang ulang.
	if _, err := tx.ExecContext(ctx, `DELETE FROM barcodes WHERE unit_id IN (SELECT id FROM product_units WHERE product_id = ?)`, id); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE product_units SET is_base = 0, active = 0, name = name || '#' || id WHERE product_id = ?`, id); err != nil {
		return 0, err
	}
	kept := map[int64]bool{}
	priceChanges := []map[string]any{}
	for _, u := range in.Units {
		isBase := u.Factor == 1
		o, exists := olds[u.ID]
		if u.ID != 0 && !exists {
			return 0, domain.Bad("Satuan tidak cocok dengan barang ini")
		}
		price, member := u.Price, u.MemberPrice
		if !canPrice {
			if exists {
				price = o.price
				member = nil
				if o.member.Valid {
					v := o.member.Int64
					member = &v
				}
			} else {
				price, member = 0, nil
			}
		}
		uid := u.ID
		if exists {
			if _, err := tx.ExecContext(ctx, `UPDATE product_units SET name = ?, factor = ?, price = ?, member_price = ?, is_base = ?, active = 1 WHERE id = ?`,
				u.Name, u.Factor, price, member, isBase, uid); err != nil {
				return 0, err
			}
			if o.price != price {
				priceChanges = append(priceChanges, map[string]any{"unit": u.Name, "field": "harga jual", "old": o.price, "new": price})
			}
			oldM := int64(-1)
			if o.member.Valid {
				oldM = o.member.Int64
			}
			newM := int64(-1)
			if member != nil {
				newM = *member
			}
			if oldM != newM {
				priceChanges = append(priceChanges, map[string]any{"unit": u.Name, "field": "harga member", "old": nullable(oldM), "new": nullable(newM)})
			}
		} else {
			res, err := tx.ExecContext(ctx, `INSERT INTO product_units (product_id, name, factor, price, member_price, is_base, active) VALUES (?, ?, ?, ?, ?, ?, 1)`,
				id, u.Name, u.Factor, price, member, isBase)
			if err != nil {
				return 0, err
			}
			uid, _ = res.LastInsertId()
			if price > 0 {
				priceChanges = append(priceChanges, map[string]any{"unit": u.Name, "field": "harga jual", "old": nil, "new": price})
			}
		}
		kept[uid] = true
		for _, bc := range u.Barcodes {
			bc = strings.TrimSpace(bc)
			if bc == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO barcodes (code, unit_id) VALUES (?, ?)`, bc, uid); err != nil {
				if isUniqueErr(err) {
					return 0, fieldErr("barcode", "Barcode "+bc+" sudah dipakai "+barcodeOwner(ctx, tx, bc))
				}
				return 0, err
			}
		}
		if canPrice {
			if ch, err := saveWholesale(ctx, tx, sess.UserID, uid, u.Wholesale); err != nil {
				return 0, err
			} else if ch != nil {
				ch["unit"] = u.Name
				priceChanges = append(priceChanges, ch)
			}
		}
	}
	// Satuan yang dihapus dari form: nonaktif (nama asli dikembalikan bila tidak bentrok).
	for uid, o := range olds {
		if !kept[uid] {
			_, _ = tx.ExecContext(ctx, `UPDATE product_units SET name = ? WHERE id = ? AND NOT EXISTS
				(SELECT 1 FROM product_units WHERE product_id = ? AND name = ? AND id <> ?)`, o.name, uid, id, o.name, uid)
		}
	}
	for _, ch := range priceChanges {
		if err := domain.Audit(ctx, tx, sess.UserID, 0, "price.change", "products", id, ch); err != nil {
			return 0, err
		}
	}
	if in.Kind == domain.KindRecipe && in.Recipe != nil {
		if err := domain.SaveRecipe(ctx, tx, id, *in.Recipe, sess.UserID); err != nil {
			return 0, err
		}
	}
	if in.Kind != domain.KindRecipe {
		if _, err := tx.ExecContext(ctx, `DELETE FROM recipe_items WHERE recipe_id = ?`, id); err != nil {
			return 0, err
		}
	}
	return id, nil
}

func nullable(v int64) any {
	if v < 0 {
		return nil
	}
	return v
}

func barcodeOwner(ctx context.Context, q domain.Q, code string) string {
	var name string
	err := q.QueryRowContext(ctx, `SELECT COALESCE(p.name || ' (' || u.name || ')', 'paket ' || b.name) FROM barcodes bc
		LEFT JOIN product_units u ON u.id = bc.unit_id LEFT JOIN products p ON p.id = u.product_id
		LEFT JOIN bundles b ON b.id = bc.bundle_id WHERE bc.code = ?`, code).Scan(&name)
	if err != nil {
		return "barang lain"
	}
	return name
}

// saveWholesale mengganti tingkat grosir satuan bila berubah. Mengembalikan catatan perubahan.
func saveWholesale(ctx context.Context, tx *sql.Tx, userID, unitID int64, list []wholesaleReq) (map[string]any, error) {
	clean := []wholesaleReq{}
	seen := map[int64]bool{}
	for _, w := range list {
		if w.MinQty <= 1 || w.Price <= 0 {
			if w.MinQty == 0 && w.Price == 0 {
				continue
			}
			return nil, domain.Bad("Grosir: mulai jumlah harus lebih dari 1 dan harga lebih dari 0")
		}
		if seen[w.MinQty] {
			return nil, domain.Bad("Grosir: jumlah %d ditulis dua kali", w.MinQty)
		}
		seen[w.MinQty] = true
		clean = append(clean, w)
	}
	sort.Slice(clean, func(i, j int) bool { return clean[i].MinQty < clean[j].MinQty })
	old, err := queryMaps(ctx, tx, `SELECT min_qty, promo_price FROM promotions WHERE type = 'wholesale' AND active = 1 AND unit_id = ? ORDER BY min_qty`, unitID)
	if err != nil {
		return nil, err
	}
	same := len(old) == len(clean)
	for i := 0; same && i < len(old); i++ {
		same = old[i]["min_qty"].(int64) == clean[i].MinQty && old[i]["promo_price"].(int64) == clean[i].Price
	}
	if same {
		return nil, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE promotions SET active = 0 WHERE type = 'wholesale' AND unit_id = ?`, unitID); err != nil {
		return nil, err
	}
	for _, w := range clean {
		if _, err := tx.ExecContext(ctx, `INSERT INTO promotions (type, name, unit_id, min_qty, promo_price, created_by, created_at) VALUES ('wholesale', ?, ?, ?, ?, ?, ?)`,
			fmt.Sprintf("Grosir ≥%d", w.MinQty), unitID, w.MinQty, w.Price, userID, domain.Now().Format(domain.TimeFormat)); err != nil {
			return nil, err
		}
	}
	return map[string]any{"field": "grosir", "old": old, "new": clean}, nil
}

func (s *Server) saveProduct(w http.ResponseWriter, r *http.Request) {
	var in productReq
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	sess := sessionOf(r)
	id := idParam(r, "id")
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		id, err = SaveProductTx(r.Context(), tx, sess, id, in, sess.Can("price.edit"))
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"id": id})
}

// saveProductPrices mengubah harga saja (harga jual, member, grosir per satuan).
func (s *Server) saveProductPrices(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Units      []unitReq `json:"units"`
		VatTaxable *bool     `json:"vat_taxable"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	sess := sessionOf(r)
	id := idParam(r, "id")
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		if in.VatTaxable != nil {
			if _, err := tx.ExecContext(r.Context(), `UPDATE products SET vat_taxable = ? WHERE id = ?`, *in.VatTaxable, id); err != nil {
				return err
			}
		}
		for _, u := range in.Units {
			var o struct {
				price  int64
				member sql.NullInt64
				name   string
			}
			if err := tx.QueryRowContext(r.Context(), `SELECT price, member_price, name FROM product_units WHERE id = ? AND product_id = ?`, u.ID, id).Scan(&o.price, &o.member, &o.name); err != nil {
				return domain.Bad("Satuan tidak cocok dengan barang ini")
			}
			if _, err := tx.ExecContext(r.Context(), `UPDATE product_units SET price = ?, member_price = ? WHERE id = ?`, u.Price, u.MemberPrice, u.ID); err != nil {
				return err
			}
			if o.price != u.Price {
				_ = domain.Audit(r.Context(), tx, sess.UserID, 0, "price.change", "products", id, map[string]any{"unit": o.name, "field": "harga jual", "old": o.price, "new": u.Price})
			}
			if ch, err := saveWholesale(r.Context(), tx, sess.UserID, u.ID, u.Wholesale); err != nil {
				return err
			} else if ch != nil {
				ch["unit"] = o.name
				_ = domain.Audit(r.Context(), tx, sess.UserID, 0, "price.change", "products", id, ch)
			}
		}
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// quickProduct: Admin Gudang membuat barang baru dari form barang datang, tanpa harga jual.
func (s *Server) quickProduct(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		BaseUnit string `json:"base_unit"`
		Barcode  string `json:"barcode"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	if strings.TrimSpace(in.BaseUnit) == "" {
		in.BaseUnit = "pcs"
	}
	req := productReq{Name: in.Name, Units: []unitReq{{Name: in.BaseUnit, Factor: 1, Barcodes: []string{in.Barcode}}}}
	sess := sessionOf(r)
	var id int64
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		id, err = SaveProductTx(r.Context(), tx, sess, 0, req, false)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	units, _ := s.productUnits(r.Context(), s.DB, id, false)
	writeJSON(w, 201, map[string]any{"id": id, "name": strings.TrimSpace(in.Name), "units": units})
}

func (s *Server) listCategories(w http.ResponseWriter, r *http.Request) {
	items, err := queryMaps(r.Context(), s.DB, `SELECT c.id, c.name, (SELECT COUNT(*) FROM products WHERE category_id = c.id AND active = 1) AS product_count FROM categories c ORDER BY c.name`)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) createCategory(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		fail(w, fieldErr("name", "Nama kategori wajib diisi"))
		return
	}
	res, err := s.DB.ExecContext(r.Context(), `INSERT INTO categories (name) VALUES (?)`, in.Name)
	if isUniqueErr(err) {
		fail(w, fieldErr("name", "Kategori sudah ada"))
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, 201, map[string]any{"id": id, "name": in.Name})
}

func (s *Server) checkBarcode(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	pid := qInt(r, "product_id", 0)
	bid := qInt(r, "bundle_id", 0)
	var unitOwner, bundleOwner sql.NullInt64
	err := s.DB.QueryRowContext(r.Context(), `SELECT (SELECT product_id FROM product_units WHERE id = b.unit_id), b.bundle_id FROM barcodes b WHERE b.code = ?`, code).Scan(&unitOwner, &bundleOwner)
	if err == sql.ErrNoRows || (unitOwner.Valid && int(unitOwner.Int64) == pid) || (bundleOwner.Valid && int(bundleOwner.Int64) == bid) {
		writeJSON(w, 200, map[string]any{"free": true})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"free": false, "used_by": barcodeOwner(r.Context(), s.DB, code)})
}

// ---------- Promo & paket ----------

const promoStatus = `CASE WHEN pr.active = 0 THEN 'off'
	WHEN pr.ends_at IS NOT NULL AND pr.ends_at <> '' AND pr.ends_at < date('now','localtime') THEN 'done'
	WHEN pr.starts_at IS NOT NULL AND pr.starts_at <> '' AND pr.starts_at > datetime('now','localtime') THEN 'soon'
	ELSE 'running' END`

func (s *Server) listPromotions(w http.ResponseWriter, r *http.Request) {
	items, err := queryMaps(r.Context(), s.DB, `SELECT pr.id, pr.type, pr.name, pr.unit_id, p.name AS product, u.name AS unit_name, u.price AS normal_price,
		CAST(ROUND(COALESCE(p.last_cost_c, p.ref_cost_c, 0) * u.factor / 100.0) AS INTEGER) AS unit_cost,
		pr.starts_at, pr.ends_at, pr.discount_amount, pr.promo_price, pr.buy_qty, pr.free_qty, pr.active, `+promoStatus+` AS status,
		(SELECT COUNT(*) FROM promotions o WHERE o.unit_id = pr.unit_id AND o.id <> pr.id AND o.active = 1 AND o.type IN ('period','bxgy')) AS overlap
		FROM promotions pr JOIN product_units u ON u.id = pr.unit_id JOIN products p ON p.id = u.product_id
		WHERE pr.type IN ('period','bxgy') ORDER BY pr.id DESC`)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

type promoReq struct {
	Type           string `json:"type"`
	Name           string `json:"name"`
	UnitID         int64  `json:"unit_id"`
	StartsAt       string `json:"starts_at"`
	EndsAt         string `json:"ends_at"`
	DiscountAmount *int64 `json:"discount_amount"`
	PromoPrice     *int64 `json:"promo_price"`
	BuyQty         *int64 `json:"buy_qty"`
	FreeQty        *int64 `json:"free_qty"`
	Active         *bool  `json:"active"`
}

func (s *Server) savePromotion(w http.ResponseWriter, r *http.Request) {
	var in promoReq
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	switch in.Type {
	case "period":
		if (in.DiscountAmount == nil || *in.DiscountAmount <= 0) && (in.PromoPrice == nil || *in.PromoPrice < 0) {
			fail(w, domain.Bad("Isi potongan atau harga promo"))
			return
		}
		in.BuyQty, in.FreeQty = nil, nil
		if in.DiscountAmount != nil && *in.DiscountAmount > 0 {
			in.PromoPrice = nil
		} else {
			in.DiscountAmount = nil
		}
	case "bxgy":
		if in.BuyQty == nil || in.FreeQty == nil || *in.BuyQty < 1 || *in.FreeQty < 1 {
			fail(w, domain.Bad("Isi jumlah beli dan jumlah gratis"))
			return
		}
		in.DiscountAmount, in.PromoPrice = nil, nil
	default:
		fail(w, domain.Bad("Jenis promo tidak dikenal"))
		return
	}
	if in.UnitID == 0 {
		fail(w, fieldErr("unit_id", "Pilih barang"))
		return
	}
	if in.Name == "" {
		fail(w, fieldErr("name", "Nama promo wajib diisi"))
		return
	}
	if in.StartsAt != "" && in.EndsAt != "" && in.EndsAt < in.StartsAt[:10] {
		fail(w, domain.Bad("Tanggal selesai sebelum tanggal mulai"))
		return
	}
	active := in.Active == nil || *in.Active
	sess := sessionOf(r)
	id := idParam(r, "id")
	var err error
	if id == 0 {
		var res sql.Result
		res, err = s.DB.ExecContext(r.Context(), `INSERT INTO promotions (type, name, unit_id, starts_at, ends_at, discount_amount, promo_price, buy_qty, free_qty, active, created_by, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, in.Type, in.Name, in.UnitID, nullS(in.StartsAt), nullS(in.EndsAt), in.DiscountAmount, in.PromoPrice, in.BuyQty, in.FreeQty,
			active, sess.UserID, domain.Now().Format(domain.TimeFormat))
		if err == nil {
			id, _ = res.LastInsertId()
		}
	} else {
		_, err = s.DB.ExecContext(r.Context(), `UPDATE promotions SET type = ?, name = ?, unit_id = ?, starts_at = ?, ends_at = ?, discount_amount = ?, promo_price = ?,
			buy_qty = ?, free_qty = ?, active = ? WHERE id = ? AND type IN ('period','bxgy')`, in.Type, in.Name, in.UnitID, nullS(in.StartsAt), nullS(in.EndsAt),
			in.DiscountAmount, in.PromoPrice, in.BuyQty, in.FreeQty, active, id)
	}
	if err != nil {
		fail(w, err)
		return
	}
	_ = domain.Audit(r.Context(), s.DB, sess.UserID, 0, "promo.save", "promotions", id, in)
	writeJSON(w, 200, map[string]any{"id": id})
}

func nullS(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.TrimSpace(s)
}

func (s *Server) listBundles(w http.ResponseWriter, r *http.Request) {
	items, err := queryMaps(r.Context(), s.DB, `SELECT pr.id, pr.name, pr.price, pr.starts_at, pr.ends_at, pr.active, `+promoStatus+` AS status,
		(SELECT group_concat(code, ', ') FROM barcodes WHERE bundle_id = pr.id) AS codes,
		(SELECT SUM(bi.qty * u.price) FROM bundle_items bi JOIN product_units u ON u.id = bi.unit_id WHERE bi.bundle_id = pr.id) AS normal_price,
		(SELECT COUNT(*) FROM bundle_items WHERE bundle_id = pr.id) AS item_count
		FROM bundles pr ORDER BY pr.id DESC`)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) getBundle(w http.ResponseWriter, r *http.Request) {
	b, err := s.bundleJSON(r, idParam(r, "id"))
	if err != nil {
		fail(w, domain.NotFound("Paket tidak ditemukan"))
		return
	}
	more, _ := queryMap(r.Context(), s.DB, `SELECT starts_at, ends_at FROM bundles WHERE id = ?`, b["id"])
	b["starts_at"], b["ends_at"] = more["starts_at"], more["ends_at"]
	codes, _ := queryMaps(r.Context(), s.DB, `SELECT code FROM barcodes WHERE bundle_id = ?`, b["id"])
	list := []string{}
	for _, c := range codes {
		list = append(list, c["code"].(string))
	}
	b["codes"] = list
	writeJSON(w, 200, b)
}

func (s *Server) saveBundle(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string              `json:"name"`
		Price    int64               `json:"price"`
		StartsAt string              `json:"starts_at"`
		EndsAt   string              `json:"ends_at"`
		Active   *bool               `json:"active"`
		Codes    []string            `json:"codes"`
		Items    []domain.BundleItem `json:"items"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		fail(w, fieldErr("name", "Nama paket wajib diisi"))
		return
	}
	if len(in.Items) < 2 && !(len(in.Items) == 1 && in.Items[0].Qty > 1) {
		fail(w, domain.Bad("Isi paket minimal 2 barang"))
		return
	}
	active := in.Active == nil || *in.Active
	sess := sessionOf(r)
	id := idParam(r, "id")
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		ctx := r.Context()
		var normal int64
		for _, it := range in.Items {
			var price int64
			var open bool
			if err := tx.QueryRowContext(ctx, `SELECT u.price, p.price_mode = 'open' FROM product_units u JOIN products p ON p.id = u.product_id WHERE u.id = ?`, it.UnitID).Scan(&price, &open); err != nil {
				return domain.Bad("Barang isi paket tidak ditemukan")
			}
			if open {
				return domain.Bad("Barang harga diisi kasir tidak bisa masuk paket")
			}
			if it.Qty < 1 {
				return domain.Bad("Jumlah isi paket minimal 1")
			}
			normal += price * it.Qty
		}
		if in.Price <= 0 || in.Price >= normal {
			return fieldErr("price", "Harga paket harus lebih murah dari harga normal "+domain.Rupiah(normal))
		}
		if id == 0 {
			res, err := tx.ExecContext(ctx, `INSERT INTO bundles (name, price, starts_at, ends_at, active, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
				in.Name, in.Price, nullS(in.StartsAt), nullS(in.EndsAt), active, domain.Now().Format(domain.TimeFormat))
			if err != nil {
				return err
			}
			id, _ = res.LastInsertId()
		} else {
			if _, err := tx.ExecContext(ctx, `UPDATE bundles SET name = ?, price = ?, starts_at = ?, ends_at = ?, active = ? WHERE id = ?`,
				in.Name, in.Price, nullS(in.StartsAt), nullS(in.EndsAt), active, id); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM bundle_items WHERE bundle_id = ?`, id); err != nil {
			return err
		}
		seen := map[int64]bool{}
		for _, it := range in.Items {
			if seen[it.UnitID] {
				return domain.Bad("Barang yang sama ditulis dua kali di paket")
			}
			seen[it.UnitID] = true
			if _, err := tx.ExecContext(ctx, `INSERT INTO bundle_items (bundle_id, unit_id, qty) VALUES (?, ?, ?)`, id, it.UnitID, it.Qty); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM barcodes WHERE bundle_id = ?`, id); err != nil {
			return err
		}
		for _, c := range in.Codes {
			c = strings.TrimSpace(c)
			if c == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO barcodes (code, bundle_id) VALUES (?, ?)`, c, id); err != nil {
				if isUniqueErr(err) {
					return fieldErr("codes", "Kode "+c+" sudah dipakai "+barcodeOwner(ctx, tx, c))
				}
				return err
			}
		}
		return domain.Audit(ctx, tx, sess.UserID, 0, "bundle.save", "bundles", id, in)
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"id": id})
}

// ---------- Member ----------

func (s *Server) listMembers(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	where, args := "1=1", []any{}
	if q != "" {
		where = "(lower(m.name) LIKE ? OR m.phone LIKE ?)"
		args = append(args, "%"+q+"%", "%"+domain.NormalizePhone(q)+"%")
		if domain.NormalizePhone(q) == "" {
			args[1] = "-"
		}
	}
	s.listJSON(w, r, `SELECT COUNT(*) FROM members m WHERE `+where,
		`SELECT m.id, m.name, m.phone, m.active, m.created_at,
		(SELECT COALESCE(SUM(total),0) FROM sales WHERE member_id = m.id AND status = 'completed') AS total_spent,
		(SELECT COUNT(*) FROM sales WHERE member_id = m.id AND status = 'completed') AS sales_count
		FROM members m WHERE `+where+` ORDER BY m.name`, args...)
}

func (s *Server) adminCreateMember(w http.ResponseWriter, r *http.Request) {
	s.kasirCreateMember(w, r)
}

func (s *Server) updateMember(w http.ResponseWriter, r *http.Request) {
	var in memberReq
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	phone := domain.NormalizePhone(in.Phone)
	if in.Name == "" || len(phone) < 8 {
		fail(w, domain.Bad("Nama dan nomor HP wajib diisi"))
		return
	}
	active := in.Active == nil || *in.Active
	id := idParam(r, "id")
	_, err := s.DB.ExecContext(r.Context(), `UPDATE members SET name = ?, phone = ?, active = ? WHERE id = ?`, in.Name, phone, active, id)
	if isUniqueErr(err) {
		fail(w, fieldErr("phone", "Nomor "+phone+" sudah dipakai member lain"))
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	_ = domain.Audit(r.Context(), s.DB, sessionOf(r).UserID, 0, "member.update", "members", id, map[string]any{"name": in.Name, "phone": phone, "active": active})
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) getTiers(w http.ResponseWriter, r *http.Request) {
	items, err := queryMaps(r.Context(), s.DB, `SELECT id, min_total, kind, value FROM member_tiers WHERE active = 1 ORDER BY min_total`)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) putTiers(w http.ResponseWriter, r *http.Request) {
	var in []struct {
		MinTotal int64  `json:"min_total"`
		Kind     string `json:"kind"`
		Value    int64  `json:"value"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		old, _ := queryMaps(r.Context(), tx, `SELECT min_total, kind, value FROM member_tiers WHERE active = 1 ORDER BY min_total`)
		if _, err := tx.ExecContext(r.Context(), `DELETE FROM member_tiers`); err != nil {
			return err
		}
		seen := map[int64]bool{}
		for _, t := range in {
			if t.MinTotal <= 0 || t.Value <= 0 || (t.Kind != "percent" && t.Kind != "amount") {
				return domain.Bad("Setiap tingkat butuh belanja minimal, jenis, dan nilai potongan")
			}
			if t.Kind == "percent" && t.Value > 10000 {
				return domain.Bad("Potongan persen maksimal 100%%")
			}
			if seen[t.MinTotal] {
				return domain.Bad("Belanja minimal %s ditulis dua kali", domain.Rupiah(t.MinTotal))
			}
			seen[t.MinTotal] = true
			if _, err := tx.ExecContext(r.Context(), `INSERT INTO member_tiers (min_total, kind, value) VALUES (?, ?, ?)`, t.MinTotal, t.Kind, t.Value); err != nil {
				return err
			}
		}
		return domain.Audit(r.Context(), tx, sessionOf(r).UserID, 0, "member_tiers.save", "member_tiers", 0, map[string]any{"old": old, "new": in})
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.getTiers(w, r)
}

// pickProducts: kotak cari pilihan barang di form. Maks. limit (10) baris,
// satu baris per satuan; urutan: barcode/kode persis, nama diawali q, nama
// mengandung q. Minimal 2 huruf atau barcode persis.
func (s *Server) pickProducts(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	limit := qInt(r, "limit", 10)
	if limit < 1 || limit > 20 {
		limit = 10
	}
	kindCond, args := "", []any{q, q, q + "%", "%" + q + "%", q, "%" + q + "%", q}
	if k := r.URL.Query().Get("kind"); k != "" {
		kindCond = " AND p.kind = ?"
		args = append(args, k)
	}
	if len(q) < 2 {
		writeJSON(w, 200, []any{})
		return
	}
	args = append(args, limit)
	items, err := queryMaps(r.Context(), s.DB, `SELECT p.id AS product_id, u.id AS unit_id, p.name, u.name AS unit_name, u.factor,
		COALESCE(b.code, '') AS barcode, p.stock_qty, p.last_cost_c AS last_cost, p.kind,
		CASE WHEN b.code = ? OR p.code = ? THEN 0 WHEN p.search_name LIKE ? THEN 1 WHEN p.search_name LIKE ? THEN 2 ELSE 3 END AS rank
		FROM products p JOIN product_units u ON u.product_id = p.id AND u.active = 1
		LEFT JOIN barcodes b ON b.unit_id = u.id AND b.code = ?
		WHERE p.active = 1 AND (p.search_name LIKE ? OR p.code = ? OR b.code IS NOT NULL)`+kindCond+`
		ORDER BY rank, p.search_name, u.factor LIMIT ?`, args...)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

// pickMembers: kotak cari member (nama atau nomor HP), maks. 10 baris aktif.
func (s *Server) pickMembers(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	ph := domain.NormalizePhone(q)
	if ph == "" {
		ph = "-"
	}
	items, err := queryMaps(r.Context(), s.DB, `SELECT id, name, phone FROM members WHERE active = 1 AND (lower(name) LIKE ? OR phone LIKE ?)
		ORDER BY CASE WHEN lower(name) LIKE ? THEN 0 ELSE 1 END, name LIMIT 10`, "%"+q+"%", "%"+ph+"%", q+"%")
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}
