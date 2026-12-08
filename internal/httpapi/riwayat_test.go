package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"posmekar/internal/auth"
	"posmekar/internal/db"
)

// Riwayat kasir (docs/02-system/12 §5): daftar pelunasan utang dipaginasi dan
// terfilter; ?cashier=mine membatasi ke pengguna sesi, tanpa itu semua kasir tampil.
func TestDebtPaymentListFilterPaging(t *testing.T) {
	conn, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := db.Migrate(conn); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, username, full_name, password_hash, role) VALUES (11,'ani','Ani','x','kasir'),(12,'budi','Budi','x','kasir')`,
		`INSERT INTO stations (id, code, name) VALUES (11,'T1','Tes 1'),(12,'T2','Tes 2')`,
		`INSERT INTO shifts (id, station_id, user_id, opening_cash) VALUES (11,11,11,0),(12,12,12,0)`,
	} {
		if _, err := conn.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 60; i++ {
		u, m := 11, "cash"
		if i%3 == 0 {
			u, m = 12, "qris"
		}
		if _, err := conn.Exec(`INSERT INTO debt_payments (number, shift_id, station_id, user_id, customer_name, total, method) VALUES (?,?,?,?,?,?,?)`,
			"LN-"+string(rune('A'+i/26))+string(rune('a'+i%26)), u, u, u, "Pak Joko", 1000, m); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{DB: conn}
	get := func(url string) (items []map[string]any, total float64) {
		r := httptest.NewRequest("GET", url, nil)
		r = r.WithContext(auth.With(r.Context(), &auth.Session{UserID: 11}))
		w := httptest.NewRecorder()
		s.debtPaymentList(w, r)
		var out struct {
			Items []map[string]any `json:"items"`
			Total float64          `json:"total"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
			t.Fatalf("%s: %d %s", url, w.Code, w.Body.String())
		}
		return out.Items, out.Total
	}
	if it, tot := get("/x"); tot != 60 || len(it) != 50 {
		t.Fatalf("semua kasir hal.1: total=%v n=%d", tot, len(it))
	}
	if it, _ := get("/x?page=2"); len(it) != 10 {
		t.Fatalf("hal.2: %d", len(it))
	}
	if _, tot := get("/x?cashier=mine"); tot != 40 {
		t.Fatalf("milik saya: %v", tot)
	}
	if _, tot := get("/x?method=qris"); tot != 20 {
		t.Fatalf("qris: %v", tot)
	}
	if _, tot := get("/x?q=joko"); tot != 60 {
		t.Fatalf("cari nama: %v", tot)
	}
	if _, tot := get("/x?from=2000-01-01&to=2000-01-02"); tot != 0 {
		t.Fatalf("periode lain: %v", tot)
	}
	if _, tot := get("/x?from=2000-01-01&to=2000-01-02&all_dates=1"); tot != 60 {
		t.Fatalf("all_dates: %v", tot)
	}
}
