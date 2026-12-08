package domain

import (
	"context"
	"database/sql"
	"strings"
)

// Q adalah *sql.DB atau *sql.Tx.
type Q interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// activeAt adalah syarat SQL periode promo/paket berlaku pada waktu now (param ? dua kali).
const activeAt = `(starts_at IS NULL OR starts_at = '' OR starts_at <= ?) AND (ends_at IS NULL OR ends_at = '' OR substr(ends_at,1,10) || ' 23:59:59' >= ?)`

// LoadCatalog memuat data harga untuk satuan yang diminta, semua paket aktif,
// dan tingkat member.
func LoadCatalog(ctx context.Context, q Q, unitIDs []int64) (*Catalog, error) {
	now := nowStr()
	cat := &Catalog{Units: map[int64]*UnitInfo{}, Promos: map[int64][]Promo{}}

	// Paket aktif dan isinya.
	rows, err := q.QueryContext(ctx, `SELECT b.id, b.name, b.price, bi.unit_id, bi.qty FROM bundles b
		JOIN bundle_items bi ON bi.bundle_id = b.id WHERE b.active = 1 AND `+activeAt+`
		ORDER BY b.id`, now, now)
	if err != nil {
		return nil, err
	}
	bidx := map[int64]int{}
	need := map[int64]bool{}
	for _, id := range unitIDs {
		need[id] = true
	}
	for rows.Next() {
		var b Bundle
		var it BundleItem
		if err := rows.Scan(&b.ID, &b.Name, &b.Price, &it.UnitID, &it.Qty); err != nil {
			rows.Close()
			return nil, err
		}
		i, ok := bidx[b.ID]
		if !ok {
			i = len(cat.Bundles)
			bidx[b.ID] = i
			cat.Bundles = append(cat.Bundles, b)
		}
		cat.Bundles[i].Items = append(cat.Bundles[i].Items, it)
		need[it.UnitID] = true
	}
	rows.Close()

	if len(need) > 0 {
		ids := make([]any, 0, len(need))
		ph := make([]string, 0, len(need))
		for id := range need {
			ids = append(ids, id)
			ph = append(ph, "?")
		}
		in := strings.Join(ph, ",")
		rows, err := q.QueryContext(ctx, `SELECT u.id, p.id, p.name, u.name, u.factor, u.is_base, u.price, u.member_price,
			p.price_mode = 'open', p.track_stock, (u.active = 1 AND p.active = 1), p.kind, p.vat_taxable
			FROM product_units u JOIN products p ON p.id = u.product_id WHERE u.id IN (`+in+`)`, ids...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			u := &UnitInfo{}
			var mp sql.NullInt64
			if err := rows.Scan(&u.UnitID, &u.ProductID, &u.Name, &u.UnitName, &u.Factor, &u.IsBase, &u.Price, &mp, &u.Open, &u.TrackStock, &u.Active, &u.Kind, &u.VatTaxable); err != nil {
				rows.Close()
				return nil, err
			}
			if mp.Valid {
				v := mp.Int64
				u.MemberPrice = &v
			}
			cat.Units[u.UnitID] = u
		}
		rows.Close()

		args := append(append([]any{}, ids...), now, now)
		rows, err = q.QueryContext(ctx, `SELECT id, unit_id, type, name, discount_amount, promo_price, min_qty, buy_qty, free_qty
			FROM promotions WHERE active = 1 AND unit_id IN (`+in+`) AND `+activeAt+` ORDER BY id`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var p Promo
			var unit int64
			var disc, price, minq, buy, free sql.NullInt64
			if err := rows.Scan(&p.ID, &unit, &p.Type, &p.Name, &disc, &price, &minq, &buy, &free); err != nil {
				rows.Close()
				return nil, err
			}
			p.Discount, p.MinQty, p.BuyQty, p.FreeQty = disc.Int64, minq.Int64, buy.Int64, free.Int64
			if price.Valid {
				v := price.Int64
				p.Price = &v
			}
			cat.Promos[unit] = append(cat.Promos[unit], p)
		}
		rows.Close()
	}

	// PPN penjualan (SA 09 §2.1): dibaca di awal transaksi.
	cat.VatRateBP, cat.VatLabel = VatSettings(ctx, q)
	rows, err = q.QueryContext(ctx, `SELECT min_total, kind, value FROM member_tiers WHERE active = 1 ORDER BY min_total`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t Tier
		if err := rows.Scan(&t.MinTotal, &t.Kind, &t.Value); err != nil {
			return nil, err
		}
		cat.Tiers = append(cat.Tiers, t)
	}
	return cat, rows.Err()
}

// PriceCart memuat katalog lalu menghitung keranjang.
func PriceCart(ctx context.Context, q Q, lines []CartLine, memberID *int64) (*PricedCart, error) {
	ids := make([]int64, 0, len(lines))
	for _, l := range lines {
		ids = append(ids, l.UnitID)
	}
	cat, err := LoadCatalog(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	member := false
	if memberID != nil && *memberID > 0 {
		var active bool
		if err := q.QueryRowContext(ctx, `SELECT active FROM members WHERE id = ?`, *memberID).Scan(&active); err != nil || !active {
			return nil, Bad("Member tidak ditemukan atau nonaktif")
		}
		member = true
	}
	pc, err := Price(cat, lines, member)
	if err != nil {
		return nil, err
	}
	pc.CashRounding = RoundUpBy(pc.Total, CashRoundUnit(ctx, q))
	pc.CashTotal = pc.Total + pc.CashRounding
	return pc, nil
}

// VatSettings mengembalikan tarif PPN penjualan (basis poin; 0 = nonaktif) dan labelnya.
func VatSettings(ctx context.Context, q Q) (rateBP int64, label string) {
	var en, rate, lbl sql.NullString
	_ = q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'vat_enabled'`).Scan(&en)
	_ = q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'vat_rate_bp'`).Scan(&rate)
	_ = q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'vat_label'`).Scan(&lbl)
	label = strings.TrimSpace(lbl.String)
	if label == "" {
		label = "PPN"
	}
	if en.String != "1" {
		return 0, label
	}
	var r int64
	for _, c := range strings.TrimSpace(rate.String) {
		if c < '0' || c > '9' {
			return 0, label
		}
		r = r*10 + int64(c-'0')
	}
	if r > 10000 {
		r = 0
	}
	return r, label
}
