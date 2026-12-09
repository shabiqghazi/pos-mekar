package domain

import (
	"database/sql"
	"testing"
)

// Buku kas (SA 17): kasus uji KS1–KS6.

func (f *fx) cat(name string) int64 {
	return f.val(`SELECT id FROM cash_categories WHERE name = ?`, name)
}

func (f *fx) cash(in CashTxnInput) (*CashTxnResult, error) {
	var out *CashTxnResult
	err := f.txErr(func(tx *sql.Tx) error {
		var err error
		out, err = CreateCashTxn(f.ctx, tx, in)
		return err
	})
	return out, err
}

// KS1: kas keluar dari kasir mengurangi uang seharusnya di laci, kas masuk menambah.
func TestKS1DrawerCashOutAffectsShift(t *testing.T) {
	f := setup(t)
	_, u := f.product("Barang", 10000)
	f.openShift(100000)
	f.sell("cash", CartLine{UnitID: u, Qty: 3})
	r, err := f.cash(CashTxnInput{App: "kasir", UserID: 1, StationID: 1, Direction: "out", CategoryID: f.cat("Plastik & kemasan"), Amount: 15000, Note: "kantong"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Number == "" || r.Number[:3] != "KK-" {
		t.Fatalf("KS1 nomor=%q", r.Number)
	}
	if _, err := f.cash(CashTxnInput{App: "kasir", UserID: 1, StationID: 1, Direction: "in", CategoryID: f.cat("Setoran modal"), Amount: 50000}); err != nil {
		t.Fatal(err)
	}
	shiftID := f.val(`SELECT id FROM shifts WHERE status = 'open'`)
	var s *ShiftSummary
	f.tx(func(tx *sql.Tx) error { var e error; s, e = CountShift(f.ctx, tx, shiftID, 165000, 1, 1); return e })
	if s.CashOut != 15000 || s.CashIn != 50000 || s.CashSales != 30000 || s.CashRefunds != 0 {
		t.Fatalf("KS1 rekap %+v", s)
	}
	if s.ExpectedCash != 100000+30000-15000+50000 || s.CashDiff != 0 {
		t.Fatalf("KS1 seharusnya=%d selisih=%d", s.ExpectedCash, s.CashDiff)
	}
	if src := f.val(`SELECT COUNT(*) FROM cash_txns WHERE source = 'drawer' AND shift_id = ?`, shiftID); src != 2 {
		t.Fatalf("KS1 sumber laci=%d", src)
	}
}

// KS2: validasi arah/kategori, Lain-lain wajib catatan, tanggal masa depan ditolak, tanpa shift ditolak.
func TestKS2Validation(t *testing.T) {
	f := setup(t)
	base := CashTxnInput{App: "admin", UserID: 1, Direction: "out", CategoryID: f.cat("Listrik"), Amount: 250000, Source: "bank"}
	bad := []CashTxnInput{
		func() CashTxnInput { x := base; x.Direction = "in"; return x }(),
		func() CashTxnInput { x := base; x.Amount = 0; return x }(),
		func() CashTxnInput { x := base; x.CategoryID = f.cat("Lain-lain"); return x }(),
		func() CashTxnInput { x := base; x.Date = "2999-01-01"; return x }(),
		func() CashTxnInput { x := base; x.Source = "drawer"; return x }(), // laci tanpa shift
		func() CashTxnInput { x := base; x.Source = "dompet"; return x }(),
	}
	for i, in := range bad {
		if _, err := f.cash(in); err == nil {
			t.Fatalf("KS2 kasus %d seharusnya ditolak", i)
		}
	}
	if _, err := f.cash(CashTxnInput{App: "kasir", UserID: 1, StationID: 1, Direction: "out", CategoryID: f.cat("Listrik"), Amount: 1000}); err == nil {
		t.Fatal("KS2 kasir tanpa shift seharusnya ditolak")
	}
	ok := base
	ok.Date = Now().AddDate(0, 0, -3).Format("2006-01-02")
	if _, err := f.cash(ok); err != nil {
		t.Fatal(err)
	}
	x := base
	x.CategoryID = f.cat("Lain-lain")
	x.Note = "beli lampu"
	if _, err := f.cash(x); err != nil {
		t.Fatal(err)
	}
	if n := f.val(`SELECT COUNT(*) FROM cash_entries`); n != 0 {
		t.Fatalf("KS2 bukan laci tidak boleh masuk cash_entries (%d)", n)
	}
}

// KS3: batal catatan laci selama shift berjalan mengembalikan hitungan; setelah tutup ditolak.
func TestKS3CancelDrawer(t *testing.T) {
	f := setup(t)
	f.openShift(100000)
	shiftID := f.val(`SELECT id FROM shifts WHERE status = 'open'`)
	r, err := f.cash(CashTxnInput{App: "admin", UserID: 1, Direction: "out", CategoryID: f.cat("Transportasi"), Amount: 20000, Source: "drawer", ShiftID: shiftID})
	if err != nil {
		t.Fatal(err)
	}
	f.tx(func(tx *sql.Tx) error { return CancelCashTxn(f.ctx, tx, r.ID, 1, "salah catat") })
	if err := f.txErr(func(tx *sql.Tx) error { return CancelCashTxn(f.ctx, tx, r.ID, 1, "lagi") }); err == nil {
		t.Fatal("KS3 batal dua kali seharusnya ditolak")
	}
	r2, err := f.cash(CashTxnInput{App: "admin", UserID: 1, Direction: "out", CategoryID: f.cat("Transportasi"), Amount: 5000, Source: "drawer", ShiftID: shiftID})
	if err != nil {
		t.Fatal(err)
	}
	var s *ShiftSummary
	f.tx(func(tx *sql.Tx) error { var e error; s, e = CountShift(f.ctx, tx, shiftID, 95000, 1, 1); return e })
	if s.CashOut != 5000 || s.ExpectedCash != 95000 {
		t.Fatalf("KS3 rekap %+v", s)
	}
	// shift sedang ditutup: catat & batal laci ditolak
	if _, err := f.cash(CashTxnInput{App: "admin", UserID: 1, Direction: "out", CategoryID: f.cat("Transportasi"), Amount: 1, Source: "drawer", ShiftID: shiftID}); err == nil {
		t.Fatal("KS3 catat ke shift closing seharusnya ditolak")
	}
	f.tx(func(tx *sql.Tx) error { _, e := CloseShift(f.ctx, tx, shiftID, 95000, 1, false, ""); return e })
	if err := f.txErr(func(tx *sql.Tx) error { return CancelCashTxn(f.ctx, tx, r2.ID, 1, "x") }); err == nil {
		t.Fatal("KS3 batal setelah shift tutup seharusnya ditolak")
	}
}
