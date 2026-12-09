// Package httpapi berisi HTTP API untuk web app kasir dan admin (docs/02-system/03-api.md).
package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"posmekar/internal/auth"
	"posmekar/internal/domain"
	"posmekar/internal/importer"
)

// Server menyimpan dependensi bersama untuk semua handler.
type Server struct {
	DB           *sql.DB
	Version      string
	Backup       func() (string, error)
	BackupStatus func() map[string]any
	Imports      *importer.Store
	DataDir      string // folder data (lampiran foto nota di DataDir/lampiran)
}

// ActiveWindow adalah batas waktu heartbeat agar meja dihitung aktif.
const ActiveWindow = 45 * time.Second

// AdminStyle: gaya tampilan admin. Kosong = tampilan lama; "ta" = gaya TailAdmin
// (diisi saat build: -ldflags "-X posmekar/internal/httpapi.AdminStyle=ta").
var AdminStyle = ""

// Handler membangun router lengkap: API + file statis web kasir/admin.
func (s *Server) Handler(web fs.FS) http.Handler {
	if s.Imports == nil {
		s.Imports = importer.NewStore()
	}
	r := chi.NewRouter()
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)

	r.Route("/api", func(r chi.Router) {
		r.Use(middleware.Timeout(60 * time.Second))
		r.Get("/health", s.health)
		r.Get("/public/info", s.publicInfo)
		r.Get("/public/logo", s.publicLogo)
		r.Post("/auth/login", s.login)
		r.Group(func(r chi.Router) {
			r.Use(s.authed(""))
			r.Get("/auth/me", s.me)
			r.Post("/auth/logout", s.logout)
			r.Post("/auth/password", s.changePassword)
		})
		r.Route("/kasir", s.kasirRoutes)
		r.Route("/admin", s.adminRoutes)
	})

	static := http.FileServer(http.FS(web))
	r.Get("/", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/kasir/", http.StatusFound) })
	r.Get("/kasir", redirectSlash)
	r.Get("/admin", redirectSlash)
	r.Handle("/*", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.URL.Path == "/favicon.ico" {
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(faviconSVG))
			return
		}
		// Tipe file ditetapkan sendiri: di Windows Go membaca registry, dan registry bisa salah (mis. .js = text/plain).
		if ct, ok := contentTypes[strings.ToLower(path.Ext(r.URL.Path))]; ok {
			w.Header().Set("Content-Type", ct)
		}
		if AdminStyle != "" && (r.URL.Path == "/admin/" || r.URL.Path == "/admin/index.html") {
			if b, err := fs.ReadFile(web, "admin/index.html"); err == nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(strings.Replace(string(b), `<body class="admin">`, `<body class="admin" data-ui="`+AdminStyle+`">`, 1)))
				return
			}
		}
		static.ServeHTTP(w, r)
	}))
	return r
}

func redirectSlash(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"ok": true, "version": s.Version, "time": time.Now().Format(time.RFC3339)})
}

// ---- middleware ----

// authed memeriksa token Bearer. app kosong = app apa saja.
func (s *Server) authed(app string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if token == "" {
				writeJSON(w, 401, apiError{Error: "Silakan masuk dulu", Code: "login"})
				return
			}
			sess, err := auth.Lookup(r.Context(), s.DB, token)
			if err != nil {
				writeJSON(w, 401, apiError{Error: "Sesi berakhir, silakan masuk lagi", Code: "login"})
				return
			}
			if app != "" && sess.App != app {
				writeJSON(w, 403, apiError{Error: "Akses ditolak"})
				return
			}
			auth.Touch(r.Context(), s.DB, token)
			next.ServeHTTP(w, r.WithContext(auth.With(r.Context(), sess)))
		})
	}
}

// need memeriksa izin peran.
func need(perm string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !sessionOf(r).Can(perm) {
				writeJSON(w, 403, apiError{Error: "Anda tidak punya akses untuk ini"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func sessionOf(r *http.Request) *auth.Session { return auth.From(r.Context()) }

// inTx menjalankan fn dalam satu transaksi database.
func (s *Server) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// ---- helper JSON ----

type apiError struct {
	Error  string            `json:"error"`
	Code   string            `json:"code,omitempty"`
	Fields map[string]string `json:"fields,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// fail menulis galat: galat domain apa adanya, lainnya 500.
func fail(w http.ResponseWriter, err error) {
	if e, ok := domain.AsError(err); ok {
		writeJSON(w, e.Status, apiError{Error: e.Msg, Code: e.Code, Fields: e.Fields})
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, 404, apiError{Error: "Data tidak ditemukan"})
		return
	}
	if isUniqueErr(err) {
		writeJSON(w, 409, apiError{Error: "Data sudah dipakai (harus unik)"})
		return
	}
	log.Printf("error: %v", err)
	writeJSON(w, 500, apiError{Error: "Terjadi kesalahan di server. Coba lagi atau panggil Supervisi."})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 2<<20))
	if err := dec.Decode(v); err != nil {
		return domain.Bad("Data yang dikirim tidak valid")
	}
	return nil
}

func idParam(r *http.Request, name string) int64 {
	id, _ := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	return id
}

func qInt(r *http.Request, name string, def int) int {
	v, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return def
	}
	return v
}

func isUniqueErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// page mengembalikan LIMIT dan OFFSET dari ?page=&per_page=.
func page(r *http.Request) (limit, offset int) {
	per := qInt(r, "per_page", 50)
	if per <= 0 || per > 500 {
		per = 50
	}
	p := qInt(r, "page", 1)
	if p < 1 {
		p = 1
	}
	return per, (p - 1) * per
}

// queryMaps menjalankan query dan mengembalikan baris sebagai map.
func queryMaps(ctx context.Context, q domain.Q, query string, args ...any) ([]map[string]any, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				m[c] = string(b)
			} else {
				m[c] = vals[i]
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// queryMap mengembalikan satu baris sebagai map (sql.ErrNoRows jika kosong).
func queryMap(ctx context.Context, q domain.Q, query string, args ...any) (map[string]any, error) {
	list, err := queryMaps(ctx, q, query, args...)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, sql.ErrNoRows
	}
	return list[0], nil
}

// listJSON menulis {"items": [...], "total": n}.
func (s *Server) listJSON(w http.ResponseWriter, r *http.Request, countQ, listQ string, args ...any) {
	var total int64
	if err := s.DB.QueryRowContext(r.Context(), countQ, args...).Scan(&total); err != nil {
		fail(w, err)
		return
	}
	limit, offset := page(r)
	items, err := queryMaps(r.Context(), s.DB, listQ+" LIMIT ? OFFSET ?", append(args, limit, offset)...)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total})
}

func loadSettings(ctx context.Context, q domain.Q) (map[string]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

func activeModifier() string {
	return "-" + strconv.Itoa(int(ActiveWindow.Seconds())) + " seconds"
}

// ActiveStations menghitung meja kasir yang mengirim heartbeat baru-baru ini.
func ActiveStations(ctx context.Context, db *sql.DB) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM stations WHERE active = 1 AND last_seen >= datetime('now','localtime', ?)`, activeModifier()).Scan(&n)
	return n, err
}

// dateRange membaca ?from=&to= (default hari ini).
func dateRange(r *http.Request) (string, string) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	today := domain.Now().Format("2006-01-02")
	if from == "" {
		from = today
	}
	if to == "" {
		to = today
	}
	return from, to
}

// contentTypes: tipe isi file web yang ikut di .exe, tidak bergantung pada registry Windows.
var contentTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
	".css": "text/css; charset=utf-8", ".json": "application/json; charset=utf-8", ".svg": "image/svg+xml",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".ico": "image/x-icon", ".txt": "text/plain; charset=utf-8",
	".woff2": "font/woff2", ".woff": "font/woff",
}

const faviconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="8" fill="#c2410c"/><text x="16" y="23" font-family="Arial,sans-serif" font-size="20" font-weight="700" text-anchor="middle" fill="#fff">M</text></svg>`

// pagedAll: daftar tumbuh (shift, barang keluar, dll). Dengan ?page= → {items,
// total, page, per_page} dipaginasi di server (query harus berakhir ORDER BY,
// tanpa LIMIT). Tanpa page → larik lama (maks. 500 baris) untuk pemakai lama.
func (s *Server) pagedAll(w http.ResponseWriter, r *http.Request, query string, args ...any) {
	if r.URL.Query().Get("page") == "" {
		items, err := queryMaps(r.Context(), s.DB, query+" LIMIT 500", args...)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, items)
		return
	}
	s.listPaged(w, r, query, args...)
}

func (s *Server) listPaged(w http.ResponseWriter, r *http.Request, query string, args ...any) {
	var total int64
	if err := s.DB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM ("+query+")", args...).Scan(&total); err != nil {
		fail(w, err)
		return
	}
	limit, offset := page(r)
	items, err := queryMaps(r.Context(), s.DB, query+" LIMIT ? OFFSET ?", append(append([]any{}, args...), limit, offset)...)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total, "page": offset/limit + 1, "per_page": limit})
}
