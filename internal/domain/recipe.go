package domain

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// Jenis produk (SA 08 §1).
const (
	KindGoods   = "goods"
	KindRecipe  = "recipe"
	KindCoin    = "coin"
	KindService = "service" // disiapkan untuk tahap berikutnya
)

// KindLabel adalah nama jenis produk untuk pesan dan laporan.
func KindLabel(k string) string {
	switch k {
	case KindRecipe:
		return "Racikan"
	case KindCoin:
		return "Koin"
	case KindService:
		return "Jasa"
	}
	return "Barang"
}

// productKind membaca jenis dan nama produk.
func productKind(ctx context.Context, q Q, productID int64) (kind, name string, err error) {
	err = q.QueryRowContext(ctx, `SELECT kind, name FROM products WHERE id = ?`, productID).Scan(&kind, &name)
	if isNoRows(err) {
		return "", "", NotFound("Barang tidak ditemukan")
	}
	return
}

// requireGoods menolak racikan/koin untuk proses stok barang (barang keluar, retur supplier, buka bahan).
func requireGoods(ctx context.Context, q Q, productID int64, what string) (string, error) {
	kind, name, err := productKind(ctx, q, productID)
	if err != nil {
		return "", err
	}
	switch kind {
	case KindRecipe:
		return name, Bad("%s adalah racikan dan tidak punya stok, jadi tidak bisa %s", name, what)
	case KindCoin:
		return name, Bad("%s adalah koin permainan dan tidak bisa %s", name, what)
	case KindService:
		return name, Bad("%s adalah jasa dan tidak bisa %s", name, what)
	}
	return name, nil
}

// CanChangeKind memeriksa aturan ubah jenis produk: hanya jika belum ada transaksi,
// batch, atau hitung koin (SA 08 §1).
func CanChangeKind(ctx context.Context, q Q, productID int64) error {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM sale_items WHERE product_id = ?) +
		(SELECT COUNT(*) FROM stock_batches WHERE product_id = ?) +
		(SELECT COUNT(*) FROM stock_movements WHERE product_id = ?) +
		(SELECT COUNT(*) FROM receipt_items WHERE product_id = ?) +
		(SELECT COUNT(*) FROM coin_counts WHERE product_id = ?)`, productID, productID, productID, productID, productID).Scan(&n)
	if err != nil {
		return err
	}
	if n > 0 {
		return &Error{Status: 409, Code: "kind_locked", Msg: "Jenis barang tidak bisa diubah karena sudah ada transaksi",
			Fields: map[string]string{"kind": "Sudah ada transaksi"}}
	}
	return nil
}

type serving struct{ productID, basePer int64 }

// recipeServings mengembalikan bahan "per sajian" racikan dengan jumlah satuan dasar per 1 racikan.
func recipeServings(ctx context.Context, q Q, recipeID int64) ([]serving, error) {
	rows, err := q.QueryContext(ctx, `SELECT ri.ingredient_id, ri.qty * u.factor FROM recipe_items ri
		JOIN product_units u ON u.id = ri.unit_id WHERE ri.recipe_id = ? AND ri.mode = 'per_serving' ORDER BY ri.ingredient_id`, recipeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []serving
	for rows.Next() {
		var s serving
		if err := rows.Scan(&s.productID, &s.basePer); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// RecipeItem adalah satu bahan racikan.
type RecipeItem struct {
	IngredientID int64  `json:"ingredient_id"`
	UnitID       int64  `json:"unit_id"`
	Mode         string `json:"mode"` // per_serving / opened
	Qty          *int64 `json:"qty"`
	Name         string `json:"name,omitempty"`
	Code         string `json:"code,omitempty"`
	UnitName     string `json:"unit_name,omitempty"`
	Factor       int64  `json:"factor,omitempty"`
	LastCostC    *int64 `json:"last_cost_c,omitempty"`
}

// GetRecipe mengembalikan daftar bahan racikan.
func GetRecipe(ctx context.Context, q Q, recipeID int64) ([]RecipeItem, error) {
	rows, err := q.QueryContext(ctx, `SELECT ri.ingredient_id, ri.unit_id, ri.mode, ri.qty, p.name, p.code, u.name, u.factor,
		COALESCE(p.last_cost_c, p.ref_cost_c)
		FROM recipe_items ri JOIN products p ON p.id = ri.ingredient_id JOIN product_units u ON u.id = ri.unit_id
		WHERE ri.recipe_id = ? ORDER BY ri.mode DESC, p.name`, recipeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RecipeItem{}
	for rows.Next() {
		var it RecipeItem
		var qty, cost sql.NullInt64
		if err := rows.Scan(&it.IngredientID, &it.UnitID, &it.Mode, &qty, &it.Name, &it.Code, &it.UnitName, &it.Factor, &cost); err != nil {
			return nil, err
		}
		if qty.Valid {
			v := qty.Int64
			it.Qty = &v
		}
		if cost.Valid {
			v := cost.Int64
			it.LastCostC = &v
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SaveRecipe mengganti seluruh daftar bahan racikan (SA 08 §2.1).
func SaveRecipe(ctx context.Context, tx *sql.Tx, recipeID int64, items []RecipeItem, userID int64) error {
	kind, name, err := productKind(ctx, tx, recipeID)
	if err != nil {
		return err
	}
	if kind != KindRecipe {
		return Bad("%s bukan racikan", name)
	}
	if len(items) == 0 {
		return Bad("Racikan minimal punya satu bahan")
	}
	seen := map[int64]bool{}
	for i := range items {
		it := &items[i]
		if it.IngredientID == recipeID {
			return Bad("Racikan tidak bisa menjadi bahannya sendiri")
		}
		if seen[it.IngredientID] {
			return Bad("Bahan yang sama dipilih dua kali")
		}
		seen[it.IngredientID] = true
		ik, iname, err := productKind(ctx, tx, it.IngredientID)
		if err != nil {
			return err
		}
		if ik != KindGoods {
			return Bad("%s tidak bisa menjadi bahan: bahan harus barang biasa, bukan racikan atau koin", iname)
		}
		if _, err := unitOf(ctx, tx, it.IngredientID, it.UnitID); err != nil || it.UnitID == 0 {
			return Bad("%s: pilih satuan bahan", iname)
		}
		switch it.Mode {
		case "per_serving":
			if it.Qty == nil || *it.Qty < 1 {
				return Bad("%s: isi jumlah per sajian (bilangan bulat, minimal 1)", iname)
			}
		case "opened":
			it.Qty = nil
		default:
			return Bad("%s: pilih cara pakai per sajian atau dibuka", iname)
		}
	}
	before, _ := GetRecipe(ctx, tx, recipeID)
	if _, err := tx.ExecContext(ctx, `DELETE FROM recipe_items WHERE recipe_id = ?`, recipeID); err != nil {
		return err
	}
	for _, it := range items {
		var qty any
		if it.Qty != nil {
			qty = *it.Qty
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO recipe_items (recipe_id, ingredient_id, unit_id, mode, qty) VALUES (?, ?, ?, ?, ?)`,
			recipeID, it.IngredientID, it.UnitID, it.Mode, qty); err != nil {
			return err
		}
	}
	after, _ := GetRecipe(ctx, tx, recipeID)
	return Audit(ctx, tx, userID, 0, "recipe.change", "products", recipeID, map[string]any{"before": before, "after": after})
}

// OpeningInput adalah permintaan Buka bahan (SA 08 §2.4).
type OpeningInput struct {
	ProductID int64  `json:"product_id"`
	UnitID    int64  `json:"unit_id"`
	Qty       int64  `json:"qty"`
	Note      string `json:"note"`
	App       string `json:"-"` // kasir / admin
	StationID int64  `json:"-"`
	ShiftID   int64  `json:"-"`
	UserID    int64  `json:"-"`
}

// OpeningResult adalah hasil Buka bahan.
type OpeningResult struct {
	ID       int64  `json:"id"`
	Number   string `json:"number"`
	Value    int64  `json:"value"`
	StockQty int64  `json:"stock_qty"`
	Negative bool   `json:"negative"`
}

// OpenIngredient mengeluarkan bahan racikan yang dibuka dari stok (FIFO). Stok boleh minus.
func OpenIngredient(ctx context.Context, tx *sql.Tx, in OpeningInput) (*OpeningResult, error) {
	if in.ProductID == 0 {
		return nil, &Error{Status: 400, Msg: "Pilih barang yang dibuka", Fields: map[string]string{"product_id": "Wajib dipilih"}}
	}
	if in.Qty <= 0 {
		return nil, &Error{Status: 400, Msg: "Jumlah harus lebih dari 0", Fields: map[string]string{"qty": "Minimal 1"}}
	}
	name, err := requireGoods(ctx, tx, in.ProductID, "dibuka")
	if err != nil {
		return nil, err
	}
	var track bool
	_ = tx.QueryRowContext(ctx, `SELECT track_stock FROM products WHERE id = ?`, in.ProductID).Scan(&track)
	if !track {
		return nil, Bad("Stok %s tidak dilacak, jadi tidak perlu dicatat dibuka", name)
	}
	if in.UnitID == 0 {
		return nil, Bad("Pilih satuan")
	}
	factor, err := unitOf(ctx, tx, in.ProductID, in.UnitID)
	if err != nil {
		return nil, err
	}
	if in.App != "kasir" {
		in.App = "admin"
	}
	d := today()
	n, err := NextCounter(ctx, tx, "opening:"+d)
	if err != nil {
		return nil, err
	}
	number := "BB-" + d + "-" + pad3(n)
	base := in.Qty * factor
	res, err := tx.ExecContext(ctx, `INSERT INTO ingredient_openings (number, product_id, unit_id, qty, base_qty, value, note, app, station_id, shift_id, user_id, created_at)
		VALUES (?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?)`, number, in.ProductID, in.UnitID, in.Qty, base, nullStr(strings.TrimSpace(in.Note)), in.App,
		nullID(in.StationID), nullID(in.ShiftID), in.UserID, nowStr())
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	_, costC, err := StockOut(ctx, tx, StockOutParams{ProductID: in.ProductID, BaseQty: base, Type: "ingredient_open",
		RefTable: "ingredient_openings", RefID: id, Reason: "Buka bahan " + number, UserID: in.UserID})
	if err != nil {
		return nil, err
	}
	out := &OpeningResult{ID: id, Number: number, Value: centsToRp(costC)}
	if _, err := tx.ExecContext(ctx, `UPDATE ingredient_openings SET value = ? WHERE id = ?`, out.Value, id); err != nil {
		return nil, err
	}
	_ = tx.QueryRowContext(ctx, `SELECT stock_qty FROM products WHERE id = ?`, in.ProductID).Scan(&out.StockQty)
	out.Negative = out.StockQty < 0
	if err := Audit(ctx, tx, in.UserID, in.StationID, "ingredient.open", "ingredient_openings", id,
		map[string]any{"number": number, "product_id": in.ProductID, "qty": in.Qty, "unit_id": in.UnitID, "value": out.Value}); err != nil {
		return nil, err
	}
	return out, nil
}

// CancelOpening membatalkan Buka bahan yang salah input (SA 08 §2.4).
func CancelOpening(ctx context.Context, tx *sql.Tx, id int64, reason string, userID int64) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return &Error{Status: 400, Msg: "Alasan pembatalan wajib diisi", Fields: map[string]string{"reason": "Wajib diisi"}}
	}
	var status, number string
	var base int64
	if err := tx.QueryRowContext(ctx, `SELECT status, number, base_qty FROM ingredient_openings WHERE id = ?`, id).Scan(&status, &number, &base); err != nil {
		if isNoRows(err) {
			return NotFound("Buka bahan tidak ditemukan")
		}
		return err
	}
	if status != "posted" {
		return Conflict("cancelled", "Buka bahan %s sudah dibatalkan", number)
	}
	var mov int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM stock_movements WHERE type = 'ingredient_open' AND ref_table = 'ingredient_openings' AND ref_id = ?`, id).Scan(&mov); err != nil {
		return err
	}
	if _, err := StockReverse(ctx, tx, StockReverseParams{OrigMovementID: mov, BaseQty: base, Type: "ingredient_open_cancel",
		RefTable: "ingredient_openings", RefID: id, UserID: userID}); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ingredient_openings SET status = 'cancelled', cancel_reason = ?, cancelled_by = ?, cancelled_at = ? WHERE id = ?`,
		reason, userID, nowStr(), id); err != nil {
		return err
	}
	return Audit(ctx, tx, userID, 0, "ingredient.cancel", "ingredient_openings", id, map[string]any{"number": number, "reason": reason})
}

// CoinCountResult adalah hasil hitung koin.
type CoinCountResult struct {
	ID         int64 `json:"id"`
	SystemQty  int64 `json:"system_qty"`
	CountedQty int64 `json:"counted_qty"`
	LostQty    int64 `json:"lost_qty"`
}

// CountCoins mencatat hasil hitung koin: stock_qty = hasil hitung (SA 08 §3.4).
func CountCoins(ctx context.Context, tx *sql.Tx, productID, counted int64, note string, userID int64) (*CoinCountResult, error) {
	kind, name, err := productKind(ctx, tx, productID)
	if err != nil {
		return nil, err
	}
	if kind != KindCoin {
		return nil, Bad("%s bukan koin permainan", name)
	}
	if counted < 0 {
		return nil, &Error{Status: 400, Msg: "Jumlah koin tidak boleh minus", Fields: map[string]string{"counted_qty": "Minimal 0"}}
	}
	out := &CoinCountResult{CountedQty: counted}
	if err := tx.QueryRowContext(ctx, `SELECT stock_qty FROM products WHERE id = ?`, productID).Scan(&out.SystemQty); err != nil {
		return nil, err
	}
	out.LostQty = out.SystemQty - counted
	now := nowStr()
	res, err := tx.ExecContext(ctx, `INSERT INTO coin_counts (product_id, system_qty, counted_qty, lost_qty, note, user_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		productID, out.SystemQty, counted, out.LostQty, nullStr(strings.TrimSpace(note)), userID, now)
	if err != nil {
		return nil, err
	}
	out.ID, _ = res.LastInsertId()
	if _, err := tx.ExecContext(ctx, `INSERT INTO stock_movements (product_id, type, qty_change, value, ref_table, ref_id, reason, user_id, created_at)
		VALUES (?, 'coin_count', ?, 0, 'coin_counts', ?, ?, ?, ?)`, productID, counted-out.SystemQty, out.ID, nullStr(strings.TrimSpace(note)), userID, now); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE products SET stock_qty = ?, updated_at = ? WHERE id = ?`, counted, now, productID); err != nil {
		return nil, err
	}
	if err := Audit(ctx, tx, userID, 0, "coin.count", "coin_counts", out.ID, out); err != nil {
		return nil, err
	}
	return out, nil
}

func pad3(n int64) string { return fmt.Sprintf("%03d", n) }
