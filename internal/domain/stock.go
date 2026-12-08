package domain

import (
	"context"
	"database/sql"
)

// ---- Stok FIFO (05 §3) ----
// Batch = barang masuk dengan harga pokok per satuan dasar (sen).
// Movement = ledger. Konsumsi = pemakaian batch oleh movement keluar;
// batch_id NULL + pending=1 berarti terjual saat stok minus.

// centsToRp membulatkan sen ke rupiah (setengah ke atas, simetris untuk negatif).
func centsToRp(c int64) int64 {
	if c >= 0 {
		return (c + 50) / 100
	}
	return -((-c + 50) / 100)
}

// StockOutParams adalah barang keluar.
type StockOutParams struct {
	ProductID   int64
	BaseQty     int64
	Type        string // sale, damage, supplier_return, opname
	RefTable    string
	RefID       int64
	Reason      string
	UserID      int64
	PreferBatch int64 // retur supplier: ambil dari batch nota asal dulu
}

// StockOut mengurangi stok FIFO. Mengembalikan id movement dan HPP dalam sen.
// Tidak pernah gagal karena stok kurang: kekurangan dicatat pending (stok minus).
func StockOut(ctx context.Context, tx *sql.Tx, p StockOutParams) (movID, costC int64, err error) {
	res, err := tx.ExecContext(ctx, `INSERT INTO stock_movements (product_id, type, qty_change, value, ref_table, ref_id, reason, user_id, created_at)
		VALUES (?, ?, ?, 0, ?, ?, ?, ?, ?)`, p.ProductID, p.Type, -p.BaseQty, p.RefTable, p.RefID, nullStr(p.Reason), nullID(p.UserID), nowStr())
	if err != nil {
		return 0, 0, err
	}
	movID, _ = res.LastInsertId()
	need := p.BaseQty

	take := func(batchID, remaining, cost int64) error {
		t := remaining
		if need < t {
			t = need
		}
		if t <= 0 {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE stock_batches SET qty_remaining = qty_remaining - ? WHERE id = ?`, t, batchID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO stock_consumptions (movement_id, product_id, batch_id, qty, unit_cost_c)
			VALUES (?, ?, ?, ?, ?)`, movID, p.ProductID, batchID, t, cost); err != nil {
			return err
		}
		need -= t
		costC += t * cost
		return nil
	}

	if p.PreferBatch > 0 {
		var rem, cost int64
		err := tx.QueryRowContext(ctx, `SELECT qty_remaining, unit_cost_c FROM stock_batches WHERE id = ? AND product_id = ?`,
			p.PreferBatch, p.ProductID).Scan(&rem, &cost)
		if err != nil && !isNoRows(err) {
			return 0, 0, err
		}
		if err == nil {
			if err := take(p.PreferBatch, rem, cost); err != nil {
				return 0, 0, err
			}
		}
	}
	if need > 0 {
		type b struct{ id, rem, cost int64 }
		var batches []b
		rows, err := tx.QueryContext(ctx, `SELECT id, qty_remaining, unit_cost_c FROM stock_batches
			WHERE product_id = ? AND qty_remaining > 0 ORDER BY received_at, id`, p.ProductID)
		if err != nil {
			return 0, 0, err
		}
		for rows.Next() {
			var x b
			if err := rows.Scan(&x.id, &x.rem, &x.cost); err != nil {
				rows.Close()
				return 0, 0, err
			}
			batches = append(batches, x)
		}
		rows.Close()
		for _, x := range batches {
			if need == 0 {
				break
			}
			if err := take(x.id, x.rem, x.cost); err != nil {
				return 0, 0, err
			}
		}
	}
	if need > 0 { // stok minus: harga beli terakhir, atau acuan
		var cost int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(last_cost_c, ref_cost_c) FROM products WHERE id = ?`, p.ProductID).Scan(&cost); err != nil {
			return 0, 0, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO stock_consumptions (movement_id, product_id, batch_id, qty, unit_cost_c, pending, original_cost_c)
			VALUES (?, ?, NULL, ?, ?, 1, ?)`, movID, p.ProductID, need, cost, cost); err != nil {
			return 0, 0, err
		}
		costC += need * cost
	}
	if _, err := tx.ExecContext(ctx, `UPDATE stock_movements SET value = ? WHERE id = ?`, -centsToRp(costC), movID); err != nil {
		return 0, 0, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE products SET stock_qty = stock_qty - ? WHERE id = ?`, p.BaseQty, p.ProductID)
	return movID, costC, err
}

// StockInParams adalah barang masuk (barang datang, stok awal, pengganti retur supplier).
type StockInParams struct {
	ProductID int64
	BaseQty   int64
	CostC     int64  // per satuan dasar, sen
	Source    string // receipt, opening, supplier_exchange, opname_surplus
	SourceID  int64
	Expiry    string
	MoveType  string // receipt, opening, supplier_exchange_in, opname
	RefTable  string
	RefID     int64
	UserID    int64
	NoCorrect bool // opname_surplus tidak mengoreksi stok minus
}

// StockIn membuat batch baru dan mengoreksi konsumsi pending (stok minus)
// ke harga beli batch ini. Mengembalikan id batch dan jumlah yang dikoreksi.
func StockIn(ctx context.Context, tx *sql.Tx, p StockInParams) (batchID, corrected int64, err error) {
	now := nowStr()
	if _, err = tx.ExecContext(ctx, `INSERT INTO stock_movements (product_id, type, qty_change, value, ref_table, ref_id, user_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, p.ProductID, p.MoveType, p.BaseQty, centsToRp(p.BaseQty*p.CostC), p.RefTable, p.RefID, nullID(p.UserID), now); err != nil {
		return 0, 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO stock_batches (product_id, source, source_id, received_at, qty_in, qty_remaining, unit_cost_c, expiry_date)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, p.ProductID, p.Source, nullID(p.SourceID), now, p.BaseQty, p.BaseQty, p.CostC, nullStr(p.Expiry))
	if err != nil {
		return 0, 0, err
	}
	batchID, _ = res.LastInsertId()
	remaining := p.BaseQty

	if !p.NoCorrect {
		type pend struct{ id, mov, qty, cost int64 }
		var pends []pend
		rows, err := tx.QueryContext(ctx, `SELECT id, movement_id, qty, unit_cost_c FROM stock_consumptions
			WHERE product_id = ? AND pending = 1 ORDER BY id`, p.ProductID)
		if err != nil {
			return 0, 0, err
		}
		for rows.Next() {
			var x pend
			if err := rows.Scan(&x.id, &x.mov, &x.qty, &x.cost); err != nil {
				rows.Close()
				return 0, 0, err
			}
			pends = append(pends, x)
		}
		rows.Close()
		affected := map[int64]bool{}
		for _, x := range pends {
			if remaining == 0 {
				break
			}
			c := x.qty
			if remaining < c {
				c = remaining
			}
			if c < x.qty { // pecah: sisa tetap pending
				if _, err := tx.ExecContext(ctx, `UPDATE stock_consumptions SET qty = qty - ? WHERE id = ?`, c, x.id); err != nil {
					return 0, 0, err
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO stock_consumptions (movement_id, product_id, batch_id, qty, unit_cost_c, pending, corrected_at, original_cost_c)
					VALUES (?, ?, ?, ?, ?, 0, ?, ?)`, x.mov, p.ProductID, batchID, c, p.CostC, now, x.cost); err != nil {
					return 0, 0, err
				}
			} else {
				if _, err := tx.ExecContext(ctx, `UPDATE stock_consumptions SET batch_id = ?, unit_cost_c = ?, pending = 0, corrected_at = ?
					WHERE id = ?`, batchID, p.CostC, now, x.id); err != nil {
					return 0, 0, err
				}
			}
			remaining -= c
			corrected += c
			affected[x.mov] = true
		}
		if corrected > 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE stock_batches SET qty_remaining = ? WHERE id = ?`, remaining, batchID); err != nil {
				return 0, 0, err
			}
			for mov := range affected {
				if err := recomputeMovement(ctx, tx, mov); err != nil {
					return 0, 0, err
				}
			}
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE products SET stock_qty = stock_qty + ?, updated_at = ? WHERE id = ?`, p.BaseQty, now, p.ProductID)
	return batchID, corrected, err
}

// recomputeMovement menghitung ulang nilai movement keluar dari konsumsinya,
// lalu memperbarui HPP baris penjualan pemiliknya.
func recomputeMovement(ctx context.Context, tx *sql.Tx, movID int64) error {
	var costC int64
	var refTable string
	var refID int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT SUM(qty * unit_cost_c) FROM stock_consumptions WHERE movement_id = m.id), 0),
		m.ref_table, m.ref_id FROM stock_movements m WHERE m.id = ?`, movID).Scan(&costC, &refTable, &refID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE stock_movements SET value = ? WHERE id = ?`, -centsToRp(costC), movID); err != nil {
		return err
	}
	switch refTable {
	case "sale_items":
		// Racikan punya beberapa movement 'sale' per baris (satu per bahan): HPP baris = jumlah semuanya.
		var all int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(c.qty * c.unit_cost_c), 0) FROM stock_consumptions c
			JOIN stock_movements m ON m.id = c.movement_id WHERE m.ref_table = 'sale_items' AND m.ref_id = ? AND m.type = 'sale'`, refID).Scan(&all); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE sale_items SET cogs = ? WHERE id = ?`, centsToRp(all), refID)
		return err
	case "ingredient_openings":
		_, err := tx.ExecContext(ctx, `UPDATE ingredient_openings SET value = ? WHERE id = ?`, centsToRp(costC), refID)
		return err
	}
	return nil
}

// StockReverseParams mengembalikan sebagian/seluruh barang keluar (pembatalan, retur pembeli).
type StockReverseParams struct {
	OrigMovementID int64
	BaseQty        int64
	Type           string // sale_void, customer_return
	RefTable       string
	RefID          int64
	UserID         int64
}

// StockReverse mengembalikan konsumsi movement asal dalam urutan terbalik:
// pending dulu, lalu batch terakhir yang dipakai. Mengembalikan HPP yang dibalik (sen).
func StockReverse(ctx context.Context, tx *sql.Tx, p StockReverseParams) (costC int64, err error) {
	var productID int64
	if err := tx.QueryRowContext(ctx, `SELECT product_id FROM stock_movements WHERE id = ?`, p.OrigMovementID).Scan(&productID); err != nil {
		return 0, err
	}
	type cons struct {
		id, batch, qty, rev, cost int64
		pending                   bool
		hasBatch                  bool
	}
	var list []cons
	rows, err := tx.QueryContext(ctx, `SELECT id, COALESCE(batch_id, 0), batch_id IS NOT NULL, qty, reversed_qty, unit_cost_c, pending
		FROM stock_consumptions WHERE movement_id = ? ORDER BY pending DESC, id DESC`, p.OrigMovementID)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var c cons
		if err := rows.Scan(&c.id, &c.batch, &c.hasBatch, &c.qty, &c.rev, &c.cost, &c.pending); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, c)
	}
	rows.Close()

	need := p.BaseQty
	now := nowStr()
	for _, c := range list {
		if need == 0 {
			break
		}
		avail := c.qty - c.rev
		if avail <= 0 || (!c.pending && !c.hasBatch) {
			continue
		}
		t := avail
		if need < t {
			t = need
		}
		if c.pending {
			if t == c.qty {
				_, err = tx.ExecContext(ctx, `UPDATE stock_consumptions SET pending = 0, reversed_qty = qty, corrected_at = ? WHERE id = ?`, now, c.id)
			} else {
				if _, err = tx.ExecContext(ctx, `UPDATE stock_consumptions SET qty = qty - ? WHERE id = ?`, t, c.id); err == nil {
					_, err = tx.ExecContext(ctx, `INSERT INTO stock_consumptions (movement_id, product_id, batch_id, qty, unit_cost_c, pending, corrected_at, original_cost_c, reversed_qty)
						VALUES (?, ?, NULL, ?, ?, 0, ?, ?, ?)`, p.OrigMovementID, productID, t, c.cost, now, c.cost, t)
				}
			}
		} else {
			if _, err = tx.ExecContext(ctx, `UPDATE stock_consumptions SET reversed_qty = reversed_qty + ? WHERE id = ?`, t, c.id); err == nil {
				_, err = tx.ExecContext(ctx, `UPDATE stock_batches SET qty_remaining = qty_remaining + ? WHERE id = ?`, t, c.batch)
			}
		}
		if err != nil {
			return 0, err
		}
		need -= t
		costC += t * c.cost
	}
	if need > 0 {
		return 0, Bad("Jumlah yang dikembalikan melebihi jumlah yang terjual")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO stock_movements (product_id, type, qty_change, value, ref_table, ref_id, user_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, productID, p.Type, p.BaseQty, centsToRp(costC), p.RefTable, p.RefID, nullID(p.UserID), now); err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE products SET stock_qty = stock_qty + ? WHERE id = ?`, p.BaseQty, productID)
	return costC, err
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}
