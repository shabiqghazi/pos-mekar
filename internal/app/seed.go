package app

import (
	"context"
	"database/sql"
	"log"
	"strings"

	"posmekar/internal/auth"
	"posmekar/internal/domain"
)

// seed membuat akun admin awal jika belum ada pengguna sama sekali, dan
// data contoh (mode -demo) bila tabel barang masih kosong.
func seed(db *sql.DB, demo bool) error {
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		hash, err := auth.HashPassword("admin")
		if err != nil {
			return err
		}
		if _, err := db.Exec(`INSERT INTO users (username, full_name, role, password_hash) VALUES ('admin', 'Administrator', 'admin', ?)`, hash); err != nil {
			return err
		}
		log.Printf("akun awal dibuat: admin / admin (segera ganti kata sandi)")
	}
	if !demo {
		return nil
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM products`).Scan(&n); err != nil || n > 0 {
		return err
	}
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := seedDemo(ctx, tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	log.Printf("data contoh dibuat (mode demo): akun kasir1/kasir dan gudang/gudang")
	return tx.Commit()
}

type demoUnit struct {
	name     string
	factor   int64
	price    int64
	member   int64 // 0 = tanpa harga member
	barcodes string
}

type demoProduct struct {
	code, name, cat string
	open            bool
	refCost         int64 // rupiah per satuan dasar
	minStock        int64
	stock           int64 // stok awal satuan dasar
	units           []demoUnit
}

var demoProducts = []demoProduct{
	{"BRG001", "Indomie Goreng", "Mi instan", false, 2900, 20, 120, []demoUnit{{"pcs", 1, 3500, 3400, "089686010947"}, {"dus", 40, 135000, 0, "189686010944"}}},
	{"BRG002", "Indomie Soto", "Mi instan", false, 2800, 20, 80, []demoUnit{{"pcs", 1, 3300, 0, "089686010015"}, {"dus", 40, 128000, 0, ""}}},
	{"BRG003", "Aqua 600ml", "Minuman", false, 2600, 24, 48, []demoUnit{{"btl", 1, 3500, 0, "8886008101053"}, {"dus", 24, 78000, 0, "8886008101060"}}},
	{"BRG004", "Teh Pucuk 350ml", "Minuman", false, 2900, 12, 36, []demoUnit{{"btl", 1, 4000, 0, "8996001600146"}}},
	{"BRG005", "Gula Pasir 1kg", "Sembako", false, 15500, 5, 20, []demoUnit{{"pack", 1, 18000, 17500, "8992628020013"}}},
	{"BRG006", "Minyak Goreng 2L", "Sembako", false, 33000, 5, 12, []demoUnit{{"pouch", 1, 38000, 37000, "8993496105066"}}},
	{"BRG007", "Beras 5kg", "Sembako", false, 68000, 3, 10, []demoUnit{{"karung", 1, 76000, 0, "2000000000077"}}},
	{"BRG008", "Kopi Kapal Api Mix", "Minuman", false, 1300, 10, 100, []demoUnit{{"sachet", 1, 1500, 0, "8991002105430"}, {"renceng", 10, 14000, 0, "8991002105447"}}},
	{"BRG009", "Sabun Lifebuoy 75g", "Kebersihan", false, 3600, 6, 4, []demoUnit{{"pcs", 1, 4500, 0, "8999999007071"}}},
	{"BRG010", "Telur Ayam", "Sembako", false, 2000, 30, 0, []demoUnit{{"butir", 1, 2500, 0, "2000000000107"}, {"kg", 16, 30000, 0, ""}}},
	// Barang harga diisi kasir (05 §7): punya harga jual per satuan; kasir mengetik total atau jumlah.
	{"BRG011", "Sayur bayam", "Sayur", true, 1500, 0, 30, []demoUnit{{"ikat", 1, 2500, 0, "2000000000114"}}},
	{"BRG012", "Daging ayam", "Lauk", true, 32, 0, 10000, []demoUnit{{"g", 1, 38, 0, ""}, {"kg", 1000, 38000, 0, "2000000000121"}}},
	// Bahan racikan (SA 08): gelas per sajian, galon dibuka.
	{"BRG013", "Gelas plastik", "Perlengkapan", false, 300, 20, 100, []demoUnit{{"pcs", 1, 500, 0, ""}, {"slop", 50, 20000, 0, ""}}},
	{"BRG014", "Galon Aqua isi ulang", "Minuman", false, 18000, 1, 3, []demoUnit{{"galon", 1, 21000, 0, ""}}},
	// Racikan: kopi seduh. Koin permainan.
	{"BRG015", "Kopi seduh Kapal Api", "Racikan", false, 0, 0, 0, []demoUnit{{"gelas", 1, 5000, 0, "2000000000152"}}},
	{"BRG016", "Koin permainan", "Permainan", false, 0, 0, 200, []demoUnit{{"buah", 1, 2000, 0, "2000000000169"}}},
}

// demoKinds: jenis produk contoh selain barang biasa.
var demoKinds = map[string]string{"BRG015": domain.KindRecipe, "BRG016": domain.KindCoin}

func seedDemo(ctx context.Context, tx *sql.Tx) error {
	exec := func(q string, args ...any) (int64, error) {
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	for _, u := range []struct{ user, name, role, pw string }{{"kasir1", "Kasir Satu", "kasir", "kasir"}, {"gudang", "Petugas Gudang", "gudang", "gudang"}} {
		hash, err := auth.HashPassword(u.pw)
		if err != nil {
			return err
		}
		if _, err := exec(`INSERT OR IGNORE INTO users (username, full_name, role, password_hash) VALUES (?, ?, ?, ?)`, u.user, u.name, u.role, hash); err != nil {
			return err
		}
	}
	var adminID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE role = 'admin' ORDER BY id LIMIT 1`).Scan(&adminID); err != nil {
		return err
	}
	cats := map[string]int64{}
	units := map[string]int64{} // "BRG001/pcs" -> unit id
	var opening []domain.ReceiptItemInput
	for _, p := range demoProducts {
		cid, ok := cats[p.cat]
		if !ok {
			var err error
			if cid, err = exec(`INSERT INTO categories (name) VALUES (?)`, p.cat); err != nil {
				return err
			}
			cats[p.cat] = cid
		}
		mode, track := "fixed", 1
		if p.open {
			mode = "open"
			if !domain.OpenPriceTracksStock {
				track = 0
			}
		}
		var minStock any
		if p.minStock > 0 {
			minStock = p.minStock
		}
		kind := domain.KindGoods
		if k, ok := demoKinds[p.code]; ok {
			kind, track = k, 0
		}
		pid, err := exec(`INSERT INTO products (code, name, search_name, category_id, base_unit, price_mode, track_stock, ref_cost_c, min_stock, kind)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, p.code, p.name, strings.ToLower(p.name), cid, p.units[0].name, mode, track, p.refCost*100, minStock, kind)
		if err != nil {
			return err
		}
		for _, u := range p.units {
			var member any
			if u.member > 0 {
				member = u.member
			}
			uid, err := exec(`INSERT INTO product_units (product_id, name, factor, price, member_price, is_base) VALUES (?, ?, ?, ?, ?, ?)`,
				pid, u.name, u.factor, u.price, member, u.factor == 1)
			if err != nil {
				return err
			}
			units[p.code+"/"+u.name] = uid
			for _, bc := range strings.Split(u.barcodes, ",") {
				if bc = strings.TrimSpace(bc); bc != "" {
					if _, err := exec(`INSERT INTO barcodes (code, unit_id) VALUES (?, ?)`, bc, uid); err != nil {
						return err
					}
				}
			}
		}
		if p.stock > 0 {
			opening = append(opening, domain.ReceiptItemInput{ProductID: pid, UnitID: units[p.code+"/"+p.units[0].name], Qty: p.stock, UnitPrice: p.refCost})
		}
	}
	if _, err := domain.CreateReceipt(ctx, tx, domain.ReceiptInput{Kind: "opening", Note: "Stok awal contoh", Items: opening, UserID: adminID}); err != nil {
		return err
	}
	// Bahan kopi seduh: 1 sachet + 1 gelas per sajian; gula dan galon dibuka.
	var kopiID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM products WHERE code = 'BRG015'`).Scan(&kopiID); err != nil {
		return err
	}
	pidOf := func(code string) int64 {
		var id int64
		_ = tx.QueryRowContext(ctx, `SELECT id FROM products WHERE code = ?`, code).Scan(&id)
		return id
	}
	one := int64(1)
	if err := domain.SaveRecipe(ctx, tx, kopiID, []domain.RecipeItem{
		{IngredientID: pidOf("BRG008"), UnitID: units["BRG008/sachet"], Mode: "per_serving", Qty: &one},
		{IngredientID: pidOf("BRG013"), UnitID: units["BRG013/pcs"], Mode: "per_serving", Qty: &one},
		{IngredientID: pidOf("BRG005"), UnitID: units["BRG005/pack"], Mode: "opened"},
		{IngredientID: pidOf("BRG014"), UnitID: units["BRG014/galon"], Mode: "opened"},
	}, adminID); err != nil {
		return err
	}
	// Promo periode: Teh Pucuk Rp3.500 sepanjang tahun ini.
	year := domain.Now().Format("2006")
	if _, err := exec(`INSERT INTO promotions (type, name, unit_id, starts_at, ends_at, promo_price, created_by) VALUES ('period', 'Promo Teh Pucuk', ?, ?, ?, 3500, ?)`,
		units["BRG004/btl"], year+"-01-01", year+"-12-31", adminID); err != nil {
		return err
	}
	// Grosir: Indomie Goreng 5 pcs ke atas Rp3.300.
	if _, err := exec(`INSERT INTO promotions (type, name, unit_id, min_qty, promo_price, created_by) VALUES ('wholesale', 'Grosir', ?, 5, 3300, ?)`,
		units["BRG001/pcs"], adminID); err != nil {
		return err
	}
	// Beli 2 gratis 1: Sabun.
	if _, err := exec(`INSERT INTO promotions (type, name, unit_id, starts_at, ends_at, buy_qty, free_qty, created_by) VALUES ('bxgy', 'Beli 2 gratis 1 Sabun', ?, ?, ?, 2, 1, ?)`,
		units["BRG009/pcs"], year+"-01-01", year+"-12-31", adminID); err != nil {
		return err
	}
	// Paket sarapan: 2 Indomie Goreng + 1 Teh Pucuk = Rp9.500.
	bid, err := exec(`INSERT INTO bundles (name, price) VALUES ('Paket Sarapan', 9500)`)
	if err != nil {
		return err
	}
	for _, it := range []struct {
		unit string
		qty  int64
	}{{"BRG001/pcs", 2}, {"BRG004/btl", 1}} {
		if _, err := exec(`INSERT INTO bundle_items (bundle_id, unit_id, qty) VALUES (?, ?, ?)`, bid, units[it.unit], it.qty); err != nil {
			return err
		}
	}
	if _, err := exec(`INSERT INTO barcodes (code, bundle_id) VALUES ('PKT001', ?)`, bid); err != nil {
		return err
	}
	// Tingkat member: belanja ≥100rb diskon 2%, ≥250rb diskon Rp7.500.
	if _, err := exec(`INSERT INTO member_tiers (min_total, kind, value) VALUES (100000, 'percent', 200), (250000, 'amount', 7500)`); err != nil {
		return err
	}
	if _, err := exec(`INSERT INTO members (name, phone, created_by) VALUES ('Bu Sari', '081234567890', ?)`, adminID); err != nil {
		return err
	}
	_, err = exec(`INSERT INTO suppliers (name, phone, address) VALUES ('CV Sumber Rejeki', '0274123456', 'Jl. Kaliurang Km 5'), ('Toko Grosir Makmur', NULL, NULL)`)
	return err
}
