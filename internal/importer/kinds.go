package importer

import (
	"context"
	"database/sql"
	"io"
	"sort"
	"strings"

	"posmekar/internal/domain"
)

// UnitRow adalah satu satuan barang dari file.
type UnitRow struct {
	Name        string
	Factor      int64
	Price       int64
	MemberPrice *int64
	Barcodes    []string
}

// ProductRow adalah satu barang (gabungan baris dengan kode sama).
type ProductRow struct {
	ExistingID int64
	Code       string
	Name       string
	Category   string
	Open       bool
	Kind       string   // goods/recipe/coin; kosong = tidak diubah (barang lama) atau goods (baru)
	VatTaxable *bool    // kolom Kena PPN; nil = kosong (barang baru: Y, barang lama: tidak diubah)
	RefCost    *float64 // nil = tidak diubah
	MinStock   *int64
	Units      []UnitRow
}

// OpeningItem adalah satu baris stok awal.
type OpeningItem struct {
	ProductID int64
	UnitID    int64
	Qty       int64
	UnitPrice int64
	Expiry    string
}

// MemberRow adalah satu member baru.
type MemberRow struct{ Name, Phone string }

// SupplierRow adalah satu supplier (baru atau diperbarui).
type SupplierRow struct {
	ExistingID                 int64
	Name, Phone, Address, Note string
}

// Check membaca file dan memvalidasi semua baris sesuai jenis.
func Check(ctx context.Context, q domain.Q, kind string, r io.Reader, userID int64) (*Import, error) {
	spec, ok := Specs[kind]
	if !ok {
		return nil, domain.NotFound("Jenis impor tidak dikenal")
	}
	s, err := readSheet(r, spec)
	if err != nil {
		return nil, err
	}
	im := newImport(kind, userID, s)
	switch kind {
	case "products":
		err = checkProducts(ctx, q, s, im)
	case "opening-stock":
		err = checkOpening(ctx, q, s, im)
	case "members":
		err = checkMembers(ctx, q, s, im)
	case "suppliers":
		err = checkSuppliers(ctx, q, s, im)
	}
	if err != nil {
		return nil, err
	}
	sort.SliceStable(im.Errors, func(i, j int) bool { return im.Errors[i].Row < im.Errors[j].Row })
	if len(im.Preview) > 30 {
		im.Preview = im.Preview[:30]
	}
	return im, nil
}

// ---------- Barang ----------

type prodGroup struct {
	rows []int
	prod ProductRow
	bad  bool
}

func checkProducts(ctx context.Context, q domain.Q, s *sheet, im *Import) error {
	groups := map[string]*prodGroup{}
	order := []string{}
	fileBarcodes := map[string]string{} // barcode -> kode barang
	for i, row := range s.rows {
		rn := s.nums[i]
		code := s.get(row, "Kode barang")
		name := s.get(row, "Nama")
		if code == "" {
			im.fail(rn, "Kode barang wajib diisi")
			continue
		}
		key := strings.ToLower(code)
		g := groups[key]
		if g == nil {
			g = &prodGroup{prod: ProductRow{Code: code}}
			groups[key] = g
			order = append(order, key)
		}
		g.rows = append(g.rows, rn)
		bad := false
		bad1 := func(format string, a ...any) { im.fail(rn, format, a...); bad = true }
		if g.prod.Name == "" {
			g.prod.Name = name
		}
		if name == "" && len(g.rows) == 1 {
			bad1("Nama wajib diisi")
		}
		if v := s.get(row, "Kategori"); v != "" && g.prod.Category == "" {
			g.prod.Category = v
		}
		if v := strings.ToUpper(s.get(row, "Harga diisi kasir")); v == "Y" || v == "YA" {
			g.prod.Open = true
		}
		if v := strings.ToLower(s.get(row, "Jenis")); v != "" {
			k := map[string]string{"barang": domain.KindGoods, "racikan": domain.KindRecipe, "koin": domain.KindCoin}[v]
			if k == "" {
				bad1("Jenis harus Barang, Racikan, atau Koin")
			} else if g.prod.Kind != "" && g.prod.Kind != k {
				bad1("Jenis barang %s berbeda di baris lain", code)
			} else {
				g.prod.Kind = k
			}
		}
		if v := strings.ToUpper(s.get(row, "Kena PPN")); v != "" {
			var t bool
			switch v {
			case "Y", "YA":
				t = true
			case "T", "TIDAK", "N":
				t = false
			default:
				bad1("Kena PPN diisi Y atau T")
			}
			g.prod.VatTaxable = &t
		}
		u := UnitRow{Name: s.get(row, "Satuan")}
		if u.Name == "" {
			bad1("Satuan wajib diisi")
		}
		if f, ok := ParseInt(s.get(row, "Isi")); !ok || f < 1 {
			bad1("Isi harus angka 1 atau lebih")
		} else {
			u.Factor = f
		}
		priceS := s.get(row, "Harga jual")
		if p, ok := ParseInt(priceS); ok && p >= 0 {
			u.Price = p
		} else if !g.prod.Open {
			bad1("Harga jual harus diisi angka")
		}
		if v := s.get(row, "Harga member"); v != "" {
			if p, ok := ParseInt(v); ok && p >= 0 {
				u.MemberPrice = &p
			} else {
				bad1("Harga member harus angka")
			}
		}
		if v := s.get(row, "Harga beli acuan"); v != "" {
			if c, ok := ParseDecimal(v); ok && c >= 0 {
				// Harga beli acuan per satuan dasar: hanya dari baris satuan dasar,
				// atau dibagi isi bila hanya ditulis di satuan besar.
				if u.Factor > 1 {
					c = c / float64(u.Factor)
				}
				if g.prod.RefCost == nil || u.Factor == 1 {
					g.prod.RefCost = &c
				}
			} else {
				bad1("Harga beli acuan harus angka")
			}
		}
		if v := s.get(row, "Batas stok"); v != "" {
			if m, ok := ParseInt(v); ok && m >= 0 {
				g.prod.MinStock = &m
			} else {
				bad1("Batas stok harus angka")
			}
		}
		for _, bc := range splitBarcodes(s.get(row, "Barcode")) {
			if sciRe.MatchString(bc) {
				bad1("Format kolom Barcode harus Teks (tertulis %s)", bc)
				continue
			}
			if other, dup := fileBarcodes[bc]; dup && !strings.EqualFold(other, code) {
				bad1("Barcode %s juga dipakai barang %s di file ini", bc, other)
				continue
			} else if dup {
				bad1("Barcode %s ditulis dua kali", bc)
				continue
			}
			fileBarcodes[bc] = code
			u.Barcodes = append(u.Barcodes, bc)
		}
		for _, o := range g.prod.Units {
			if strings.EqualFold(o.Name, u.Name) && u.Name != "" {
				bad1("Satuan %s untuk barang %s ditulis dua kali", u.Name, code)
			}
		}
		if bad {
			g.bad = true
			continue
		}
		g.prod.Units = append(g.prod.Units, u)
	}

	var out []ProductRow
	for _, key := range order {
		g := groups[key]
		p := &g.prod
		first := g.rows[0]
		// Barang sudah ada?
		var exID int64
		var exKind string
		err := q.QueryRowContext(ctx, `SELECT id, kind FROM products WHERE code = ?`, p.Code).Scan(&exID, &exKind)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		p.ExistingID = exID
		if !g.bad {
			if p.Open && p.Kind != "" && p.Kind != domain.KindGoods {
				im.fail(first, "Harga diisi kasir hanya untuk jenis Barang (%s)", p.Code)
				g.bad = true
			}
			if exID != 0 && p.Kind != "" && p.Kind != exKind {
				if domain.CanChangeKind(ctx, q, exID) != nil {
					im.fail(first, "Jenis barang %s tidak bisa diubah karena sudah ada transaksi", p.Code)
					g.bad = true
				}
			}
		}
		if !g.bad {
			base := 0
			for _, u := range p.Units {
				if u.Factor == 1 {
					base++
				}
			}
			if base != 1 && exID == 0 {
				im.fail(first, "Barang %s harus punya tepat satu satuan dengan Isi 1", p.Code)
				g.bad = true
			} else if base > 1 {
				im.fail(first, "Barang %s punya lebih dari satu satuan dengan Isi 1", p.Code)
				g.bad = true
			}
			if p.Open {
				for _, u := range p.Units {
					if u.Price <= 0 {
						im.fail(first, "Barang harga diisi kasir %s wajib punya harga jual per %s", p.Code, u.Name)
						g.bad = true
						break
					}
				}
			}
			if p.Name == "" {
				g.bad = true
			}
		}
		// Barcode milik barang lain di database.
		if !g.bad {
			for _, u := range p.Units {
				for _, bc := range u.Barcodes {
					var owner string
					var ownerPID sql.NullInt64
					err := q.QueryRowContext(ctx, `SELECT COALESCE(p.name || ' (' || u.name || ')', 'paket ' || b.name), u.product_id FROM barcodes bc
						LEFT JOIN product_units u ON u.id = bc.unit_id LEFT JOIN products p ON p.id = u.product_id
						LEFT JOIN bundles b ON b.id = bc.bundle_id WHERE bc.code = ?`, bc).Scan(&owner, &ownerPID)
					if err == sql.ErrNoRows {
						continue
					}
					if err != nil {
						return err
					}
					if exID != 0 && ownerPID.Valid && ownerPID.Int64 == exID {
						continue
					}
					im.fail(first, "Barcode %s sudah dipakai %s", bc, owner)
					g.bad = true
				}
			}
		}
		if g.bad {
			// Baris lain dari barang yang sama ikut tidak disimpan.
			for _, rn := range g.rows {
				has := false
				for _, e := range im.Errors {
					if e.Row == rn {
						has = true
						break
					}
				}
				if !has {
					im.fail(rn, "Barang %s punya baris lain yang salah", p.Code)
				}
			}
			continue
		}
		out = append(out, *p)
		im.OKRows += len(g.rows)
		if exID != 0 {
			im.Updates++
		} else {
			im.Creates++
		}
		units := []string{}
		for _, u := range p.Units {
			units = append(units, u.Name+" "+domain.Rupiah(u.Price))
		}
		im.Preview = append(im.Preview, map[string]any{"code": p.Code, "name": p.Name, "category": p.Category,
			"units": strings.Join(units, ", "), "action": map[bool]string{true: "perbarui", false: "baru"}[exID != 0]})
	}
	im.Data = out
	return nil
}

// ---------- Stok awal ----------

func checkOpening(ctx context.Context, q domain.Q, s *sheet, im *Import) error {
	var items []OpeningItem
	for i, row := range s.rows {
		rn := s.nums[i]
		code, bc := s.get(row, "Kode barang"), s.get(row, "Barcode")
		var pid, bcUnit int64
		var name, pkind string
		var track bool
		var err error
		switch {
		case code != "":
			err = q.QueryRowContext(ctx, `SELECT id, name, track_stock, kind FROM products WHERE code = ?`, code).Scan(&pid, &name, &track, &pkind)
		case bc != "":
			if sciRe.MatchString(bc) {
				im.fail(rn, "Format kolom Barcode harus Teks (tertulis %s)", bc)
				continue
			}
			err = q.QueryRowContext(ctx, `SELECT p.id, p.name, p.track_stock, u.id, p.kind FROM barcodes b JOIN product_units u ON u.id = b.unit_id
				JOIN products p ON p.id = u.product_id WHERE b.code = ?`, bc).Scan(&pid, &name, &track, &bcUnit, &pkind)
		default:
			im.fail(rn, "Isi Kode barang atau Barcode")
			continue
		}
		if err == sql.ErrNoRows {
			im.fail(rn, "Barang %s%s belum ada. Impor Barang dulu.", code, bc)
			continue
		}
		if err != nil {
			return err
		}
		if pkind == domain.KindRecipe {
			im.fail(rn, "%s: Racikan tidak punya stok", name)
			continue
		}
		if !track && pkind != domain.KindCoin {
			im.fail(rn, "%s adalah barang harga diisi kasir, stoknya tidak dihitung", name)
			continue
		}
		it := OpeningItem{ProductID: pid}
		unit := s.get(row, "Satuan")
		var factor int64
		if unit != "" {
			err = q.QueryRowContext(ctx, `SELECT id, factor FROM product_units WHERE product_id = ? AND active = 1 AND name = ? COLLATE NOCASE`, pid, unit).Scan(&it.UnitID, &factor)
		} else if bcUnit != 0 {
			err = q.QueryRowContext(ctx, `SELECT id, factor FROM product_units WHERE id = ?`, bcUnit).Scan(&it.UnitID, &factor)
		} else {
			im.fail(rn, "Satuan wajib diisi")
			continue
		}
		if err == sql.ErrNoRows {
			im.fail(rn, "Satuan %s tidak ada untuk %s", unit, name)
			continue
		}
		if err != nil {
			return err
		}
		ok := true
		if n, good := ParseInt(s.get(row, "Jumlah")); !good || n <= 0 {
			im.fail(rn, "Jumlah harus angka lebih dari 0")
			ok = false
		} else {
			it.Qty = n
		}
		if pkind == domain.KindCoin {
			it.UnitPrice = 0 // koin: hanya jumlah, harga beli diabaikan (SA 08 §3.3)
		} else if p, good := ParseInt(s.get(row, "Harga beli per satuan itu")); !good || p < 0 {
			im.fail(rn, "Harga beli harus diisi angka")
			ok = false
		} else {
			it.UnitPrice = p
		}
		if v := s.get(row, "Tanggal kedaluwarsa"); v != "" {
			if d, good := ParseDate(v); good {
				it.Expiry = d
			} else {
				im.fail(rn, "Tanggal kedaluwarsa tidak dikenali (pakai 2027-06-30)")
				ok = false
			}
		}
		if !ok {
			continue
		}
		items = append(items, it)
		im.OKRows++
		im.Creates++
		im.Preview = append(im.Preview, map[string]any{"name": name, "qty": it.Qty, "unit": unit, "unit_price": it.UnitPrice,
			"total": it.Qty * it.UnitPrice, "base_qty": it.Qty * factor, "expiry": it.Expiry})
	}
	im.Data = items
	return nil
}

// ---------- Member ----------

func checkMembers(ctx context.Context, q domain.Q, s *sheet, im *Import) error {
	var out []MemberRow
	seen := map[string]int{}
	for i, row := range s.rows {
		rn := s.nums[i]
		name, rawPhone := s.get(row, "Nama"), s.get(row, "Nomor HP")
		phone := domain.NormalizePhone(rawPhone)
		if name == "" {
			im.fail(rn, "Nama wajib diisi")
			continue
		}
		if strings.TrimSpace(rawPhone) == "" {
			im.fail(rn, "Nomor HP wajib diisi")
			continue
		}
		if sciRe.MatchString(rawPhone) {
			im.fail(rn, "Format kolom Nomor HP harus Teks")
			continue
		}
		if len(phone) < 8 {
			im.fail(rn, "Nomor HP tidak valid")
			continue
		}
		if prev, dup := seen[phone]; dup {
			im.fail(rn, "Nomor HP %s sama dengan baris %d", phone, prev)
			continue
		}
		seen[phone] = rn
		var other string
		err := q.QueryRowContext(ctx, `SELECT name FROM members WHERE phone = ?`, phone).Scan(&other)
		if err == nil {
			im.fail(rn, "Nomor HP %s sudah terdaftar atas nama %s", phone, other)
			continue
		}
		if err != sql.ErrNoRows {
			return err
		}
		out = append(out, MemberRow{Name: name, Phone: phone})
		im.OKRows++
		im.Creates++
		im.Preview = append(im.Preview, map[string]any{"name": name, "phone": phone})
	}
	im.Data = out
	return nil
}

// ---------- Supplier ----------

func checkSuppliers(ctx context.Context, q domain.Q, s *sheet, im *Import) error {
	var out []SupplierRow
	seen := map[string]int{}
	for i, row := range s.rows {
		rn := s.nums[i]
		sp := SupplierRow{Name: s.get(row, "Nama"), Phone: s.get(row, "Telepon"), Address: s.get(row, "Alamat"), Note: s.get(row, "Catatan")}
		if sp.Name == "" {
			im.fail(rn, "Nama wajib diisi")
			continue
		}
		key := strings.ToLower(sp.Name)
		if prev, dup := seen[key]; dup {
			im.fail(rn, "Nama supplier sama dengan baris %d", prev)
			continue
		}
		seen[key] = rn
		err := q.QueryRowContext(ctx, `SELECT id FROM suppliers WHERE name = ?`, sp.Name).Scan(&sp.ExistingID)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		out = append(out, sp)
		im.OKRows++
		action := "baru"
		if sp.ExistingID != 0 {
			im.Updates++
			action = "perbarui"
		} else {
			im.Creates++
		}
		im.Preview = append(im.Preview, map[string]any{"name": sp.Name, "phone": sp.Phone, "address": sp.Address, "action": action})
	}
	im.Data = out
	return nil
}
