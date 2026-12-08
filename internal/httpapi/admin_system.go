package httpapi

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"image"
	"image/color"
	_ "image/jpeg" // dekoder JPG untuk logo
	"image/png"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"posmekar/internal/auth"
	"posmekar/internal/domain"
)

func (s *Server) adminSystemRoutes(r chi.Router) {
	r.With(need("user.manage")).Get("/users", s.listUsers)
	r.With(need("user.manage")).Post("/users", s.saveUser)
	r.With(need("user.manage")).Put("/users/{id}", s.saveUser)
	r.With(need("user.manage")).Post("/users/{id}/reset-password", s.resetPassword)

	r.With(need("station.manage")).Get("/stations", s.listStations)
	r.With(need("station.manage")).Post("/stations", s.saveStation)
	r.With(need("station.manage")).Put("/stations/{id}", s.saveStation)

	r.With(need("settings.manage")).Get("/settings", s.getSettings)
	r.With(need("settings.manage")).Put("/settings", s.putSettings)
	r.With(need("settings.manage")).Post("/settings/logo", s.uploadLogo)
	r.With(need("settings.manage")).Delete("/settings/logo", s.deleteLogo)
	r.With(need("settings.manage")).Post("/backup", s.runBackup)
	r.With(need("settings.manage")).Get("/backup/status", s.backupStatus)
	r.With(need("settings.manage")).Post("/maintenance/recalc-stock", s.recalcStock)
}

// ---------- Pengguna ----------

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	items, err := queryMaps(r.Context(), s.DB, `SELECT id, username, full_name, role, active, created_at,
		CASE WHEN locked_until > datetime('now','localtime') THEN 1 ELSE 0 END AS locked,
		(SELECT MAX(last_seen) FROM sessions WHERE user_id = users.id) AS last_seen
		FROM users ORDER BY active DESC, full_name`)
	if err != nil {
		fail(w, err)
		return
	}
	for _, it := range items {
		it["role_label"] = auth.RoleLabel(it["role"].(string))
	}
	writeJSON(w, 200, map[string]any{"items": items, "roles": []map[string]string{
		{"value": "kasir", "label": auth.RoleLabel("kasir")},
		{"value": "gudang", "label": auth.RoleLabel("gudang")},
		{"value": "supervisi", "label": auth.RoleLabel("supervisi")},
		{"value": "admin", "label": auth.RoleLabel("admin")},
	}})
}

// activeAdmins menghitung admin aktif selain excludeID.
func activeAdmins(r *http.Request, q domain.Q, excludeID int64) int {
	var n int
	_ = q.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM users WHERE role = 'admin' AND active = 1 AND id <> ?`, excludeID).Scan(&n)
	return n
}

func (s *Server) saveUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		FullName string `json:"full_name"`
		Role     string `json:"role"`
		Password string `json:"password"`
		Active   *bool  `json:"active"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	sess := sessionOf(r)
	in.Username = strings.TrimSpace(in.Username)
	in.FullName = strings.TrimSpace(in.FullName)
	id := idParam(r, "id")
	fields := map[string]string{}
	if in.Username == "" || strings.ContainsAny(in.Username, " \t") {
		fields["username"] = "Nama pengguna wajib diisi, tanpa spasi"
	}
	if in.FullName == "" {
		fields["full_name"] = "Nama lengkap wajib diisi"
	}
	if !auth.ValidRole(in.Role) {
		fields["role"] = "Pilih peran"
	}
	if id == 0 && len(in.Password) < 4 {
		fields["password"] = "Kata sandi minimal 4 karakter"
	}
	if len(fields) > 0 {
		fail(w, &domain.Error{Status: 400, Msg: "Periksa isian yang ditandai", Fields: fields})
		return
	}
	active := in.Active == nil || *in.Active
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		if id == 0 {
			hash, err := auth.HashPassword(in.Password)
			if err != nil {
				return err
			}
			res, err := tx.ExecContext(r.Context(), `INSERT INTO users (username, full_name, password_hash, role, active) VALUES (?, ?, ?, ?, ?)`,
				in.Username, in.FullName, hash, in.Role, active)
			if isUniqueErr(err) {
				return fieldErr("username", "Nama pengguna sudah dipakai")
			}
			if err != nil {
				return err
			}
			id, _ = res.LastInsertId()
			return domain.Audit(r.Context(), tx, sess.UserID, 0, "user.create", "users", id, map[string]any{"username": in.Username, "role": in.Role})
		}
		var oldRole string
		var oldActive bool
		if err := tx.QueryRowContext(r.Context(), `SELECT role, active FROM users WHERE id = ?`, id).Scan(&oldRole, &oldActive); err != nil {
			return err
		}
		if oldRole == "admin" && oldActive && (in.Role != "admin" || !active) && activeAdmins(r, tx, id) == 0 {
			return domain.Bad("Harus ada minimal satu Admin aktif")
		}
		if id == sess.UserID && (!active || in.Role != oldRole) {
			return domain.Bad("Anda tidak bisa menonaktifkan atau mengubah peran akun sendiri")
		}
		_, err := tx.ExecContext(r.Context(), `UPDATE users SET username = ?, full_name = ?, role = ?, active = ? WHERE id = ?`,
			in.Username, in.FullName, in.Role, active, id)
		if isUniqueErr(err) {
			return fieldErr("username", "Nama pengguna sudah dipakai")
		}
		if err != nil {
			return err
		}
		if oldRole != in.Role || oldActive != active {
			if err := auth.KillUserSessions(r.Context(), tx, id); err != nil {
				return err
			}
		}
		return domain.Audit(r.Context(), tx, sess.UserID, 0, "user.update", "users", id,
			map[string]any{"role": in.Role, "old_role": oldRole, "active": active})
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"id": id})
}

func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	if len(in.Password) < 4 {
		fail(w, fieldErr("password", "Kata sandi minimal 4 karakter"))
		return
	}
	id := idParam(r, "id")
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		fail(w, err)
		return
	}
	err = s.inTx(r.Context(), func(tx *sql.Tx) error {
		res, err := tx.ExecContext(r.Context(), `UPDATE users SET password_hash = ?, failed_logins = 0, locked_until = NULL WHERE id = ?`, hash, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return sql.ErrNoRows
		}
		if err := auth.KillUserSessions(r.Context(), tx, id); err != nil {
			return err
		}
		return domain.Audit(r.Context(), tx, sessionOf(r).UserID, 0, "user.reset_password", "users", id, nil)
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// ---------- Meja kasir ----------

func (s *Server) listStations(w http.ResponseWriter, r *http.Request) {
	items, err := queryMaps(r.Context(), s.DB, `SELECT st.id, st.code, st.name, st.printer_name, st.paper_mm, st.active, st.last_seen, st.last_ip,
		CASE WHEN st.last_seen >= datetime('now','localtime', ?) THEN 1 ELSE 0 END AS online,
		u.full_name AS cashier, sh.opened_at AS shift_opened_at
		FROM stations st
		LEFT JOIN shifts sh ON sh.station_id = st.id AND sh.status <> 'closed'
		LEFT JOIN users u ON u.id = sh.user_id
		ORDER BY st.active DESC, st.code`, activeModifier())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) saveStation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code        string `json:"code"`
		Name        string `json:"name"`
		PrinterName string `json:"printer_name"`
		PaperMM     int    `json:"paper_mm"`
		Active      *bool  `json:"active"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	fields := map[string]string{}
	if in.Code == "" || len(in.Code) > 6 || strings.ContainsAny(in.Code, " -/") {
		fields["code"] = "Kode meja wajib, maksimal 6 huruf/angka tanpa spasi (mis. K3)"
	}
	if in.Name == "" {
		fields["name"] = "Nama meja wajib diisi"
	}
	if in.PaperMM == 0 {
		in.PaperMM = 58
	}
	if in.PaperMM != 58 && in.PaperMM != 80 {
		fields["paper_mm"] = "Lebar kertas 58 atau 80 mm"
	}
	if len(fields) > 0 {
		fail(w, &domain.Error{Status: 400, Msg: "Periksa isian yang ditandai", Fields: fields})
		return
	}
	active := in.Active == nil || *in.Active
	id := idParam(r, "id")
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		if id == 0 {
			var res sql.Result
			res, err = tx.ExecContext(r.Context(), `INSERT INTO stations (code, name, printer_name, paper_mm, active) VALUES (?, ?, ?, ?, ?)`,
				in.Code, in.Name, nullS(in.PrinterName), in.PaperMM, active)
			if err == nil {
				id, _ = res.LastInsertId()
			}
		} else {
			if !active {
				var open int
				_ = tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM shifts WHERE station_id = ? AND status <> 'closed'`, id).Scan(&open)
				if open > 0 {
					return domain.Bad("Meja ini masih punya shift terbuka. Tutup shift dulu.")
				}
			}
			_, err = tx.ExecContext(r.Context(), `UPDATE stations SET code = ?, name = ?, printer_name = ?, paper_mm = ?, active = ? WHERE id = ?`,
				in.Code, in.Name, nullS(in.PrinterName), in.PaperMM, active, id)
		}
		if isUniqueErr(err) {
			return fieldErr("code", "Kode meja sudah dipakai")
		}
		if err != nil {
			return err
		}
		return domain.Audit(r.Context(), tx, sessionOf(r).UserID, 0, "station.save", "stations", id, in)
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"id": id})
}

// ---------- Pengaturan ----------

// editableSettings adalah kunci pengaturan yang boleh diubah lewat PUT /settings.
var editableSettings = map[string]bool{
	"store_name": true, "store_address": true, "store_phone": true, "receipt_footer": true,
	"backup_extra_dir": true, "backup_keep": true, "paper_mm_default": true, "kasir_sound": true,
	"vat_enabled": true, "vat_rate_bp": true, "vat_label": true, // PPN penjualan (SA 09 §2.1)
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	all, err := loadSettings(r.Context(), s.DB)
	if err != nil {
		fail(w, err)
		return
	}
	out := map[string]any{}
	for k := range editableSettings {
		out[k] = all[k]
	}
	out["has_logo"] = all["receipt_logo_png"] != ""
	writeJSON(w, 200, out)
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	fields := map[string]string{}
	for k, v := range in {
		if !editableSettings[k] {
			delete(in, k)
			continue
		}
		v = strings.TrimSpace(v)
		in[k] = v
		switch k {
		case "store_name":
			if v == "" {
				fields[k] = "Nama toko wajib diisi"
			}
		case "backup_keep":
			if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 365 {
				fields[k] = "Isi angka 1–365"
			}
		case "paper_mm_default":
			if v != "58" && v != "80" {
				fields[k] = "Lebar kertas 58 atau 80 mm"
			}
		case "kasir_sound":
			if v != "0" && v != "1" {
				in[k] = "1"
			}
		case "vat_enabled":
			if v != "1" {
				in[k] = "0"
			}
		case "vat_rate_bp":
			if n, err := strconv.Atoi(v); err != nil || n < 0 || n > 10000 {
				fields[k] = "Tarif 0–100%"
			}
		case "vat_label":
			if v == "" {
				in[k] = "PPN"
			} else if len([]rune(v)) > 12 {
				fields[k] = "Maksimal 12 huruf"
			}
		}
	}
	if len(fields) > 0 {
		fail(w, &domain.Error{Status: 400, Msg: "Periksa isian yang ditandai", Fields: fields})
		return
	}
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		for k, v := range in {
			if _, err := tx.ExecContext(r.Context(), `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
				return err
			}
		}
		return domain.Audit(r.Context(), tx, sessionOf(r).UserID, 0, "settings.update", "settings", 0, in)
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.getSettings(w, r)
}

// LogoMaxWidth adalah lebar maksimum logo struk (piksel). 384 px = lebar cetak printer 58 mm.
const LogoMaxWidth = 384

func (s *Server) uploadLogo(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 3<<20)
	file, _, err := r.FormFile("file")
	if err != nil {
		fail(w, domain.Bad("Pilih file gambar PNG atau JPG (maks. 3 MB)"))
		return
	}
	defer file.Close()
	img, _, err := image.Decode(file)
	if err != nil {
		fail(w, domain.Bad("File bukan gambar PNG/JPG yang valid"))
		return
	}
	bw := toMonochrome(img, LogoMaxWidth)
	var buf bytes.Buffer
	if err := png.Encode(&buf, bw); err != nil {
		fail(w, err)
		return
	}
	b64 := base64.StdEncoding.EncodeToString(buf.Bytes())
	err = s.inTx(r.Context(), func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO settings (key, value) VALUES ('receipt_logo_png', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, b64); err != nil {
			return err
		}
		return domain.Audit(r.Context(), tx, sessionOf(r).UserID, 0, "settings.logo", "settings", 0, map[string]any{"width": bw.Bounds().Dx(), "height": bw.Bounds().Dy()})
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "width": bw.Bounds().Dx(), "height": bw.Bounds().Dy(), "png_base64": b64})
}

func (s *Server) deleteLogo(w http.ResponseWriter, r *http.Request) {
	if _, err := s.DB.ExecContext(r.Context(), `UPDATE settings SET value = '' WHERE key = 'receipt_logo_png'`); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// toMonochrome mengecilkan gambar (rata-rata area) ke lebar maksimum dan
// mengubahnya jadi hitam-putih (ambang 50%). Piksel transparan jadi putih.
func toMonochrome(src image.Image, maxW int) *image.Paletted {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dw, dh := sw, sh
	if dw > maxW {
		dw = maxW
		dh = sh * maxW / sw
	}
	if dh > 256 { // logo jangan terlalu tinggi di struk
		dw = dw * 256 / dh
		dh = 256
	}
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	pal := color.Palette{color.White, color.Black}
	dst := image.NewPaletted(image.Rect(0, 0, dw, dh), pal)
	for y := 0; y < dh; y++ {
		y0, y1 := b.Min.Y+y*sh/dh, b.Min.Y+(y+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < dw; x++ {
			x0, x1 := b.Min.X+x*sw/dw, b.Min.X+(x+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sum, n uint64
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					r, g, bl, a := src.At(xx, yy).RGBA()
					// komposit di atas putih
					lum := (299*uint64(r) + 587*uint64(g) + 114*uint64(bl)) / 1000
					lum = (lum*uint64(a) + 0xffff*(0xffff-uint64(a))) / 0xffff
					sum += lum
					n++
				}
			}
			if sum/n < 0x8000 {
				dst.SetColorIndex(x, y, 1)
			}
		}
	}
	return dst
}

// ---------- Backup & perawatan ----------

func (s *Server) runBackup(w http.ResponseWriter, r *http.Request) {
	if s.Backup == nil {
		fail(w, domain.Bad("Backup tidak tersedia"))
		return
	}
	path, err := s.Backup()
	if err != nil {
		writeJSON(w, 500, apiError{Error: "Backup gagal: " + err.Error()})
		return
	}
	_ = domain.Audit(r.Context(), s.DB, sessionOf(r).UserID, 0, "backup.manual", "settings", 0, map[string]any{"file": path})
	writeJSON(w, 200, map[string]any{"ok": true, "file": path})
}

func (s *Server) backupStatus(w http.ResponseWriter, r *http.Request) {
	if s.BackupStatus == nil {
		writeJSON(w, 200, map[string]any{})
		return
	}
	writeJSON(w, 200, s.BackupStatus())
}

// recalcStock menyamakan cache products.stock_qty dengan jumlah ledger stock_movements.
func (s *Server) recalcStock(w http.ResponseWriter, r *http.Request) {
	var changed []map[string]any
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		changed, err = queryMaps(r.Context(), tx, `SELECT p.id, p.name, p.stock_qty AS old_qty, COALESCE(m.q,0) AS new_qty
			FROM products p LEFT JOIN (SELECT product_id, SUM(qty_change) AS q FROM stock_movements GROUP BY product_id) m ON m.product_id = p.id
			WHERE p.stock_qty <> COALESCE(m.q,0)`)
		if err != nil {
			return err
		}
		if len(changed) == 0 {
			return nil
		}
		if _, err := tx.ExecContext(r.Context(), `UPDATE products SET stock_qty = COALESCE((SELECT SUM(qty_change) FROM stock_movements WHERE product_id = products.id),0)`); err != nil {
			return err
		}
		return domain.Audit(r.Context(), tx, sessionOf(r).UserID, 0, "maintenance.recalc_stock", "products", 0, changed)
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"changed": changed, "count": len(changed)})
}
