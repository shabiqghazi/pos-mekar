// Package app merangkai database, HTTP server, dan backup menjadi satu aplikasi.
package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"posmekar/internal/db"
	"posmekar/internal/httpapi"
	"posmekar/internal/importer"
)

// Config adalah pengaturan saat start.
type Config struct {
	Port    int
	DataDir string // berisi posmekar.db, backups/, logs
	Demo    bool   // isi contoh barang jika database baru
	Version string
}

// App adalah server POS Mekar yang sedang berjalan.
type App struct {
	cfg  Config
	DB   *sql.DB
	http *http.Server
	Errc chan error // error fatal dari HTTP server

	bmu        sync.Mutex
	lastBackup string // path backup terakhir yang berhasil
	lastTime   time.Time
	lastErr    string
	extraNote  string // status salinan ke folder kedua
	portNote   string // alasan memakai 8080 bila port 80 dipakai program lain
}

// BackupEvery adalah jarak backup otomatis.
const BackupEvery = 4 * time.Hour

// Start membuka database, menjalankan migrasi, lalu mulai melayani HTTP.
func Start(cfg Config, web fs.FS) (*App, error) {
	dbPath := filepath.Join(cfg.DataDir, "posmekar.db")
	conn, err := db.Open(dbPath)
	if err != nil {
		return nil, fmt.Errorf("buka database: %w", err)
	}
	if err := db.Migrate(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("migrasi database: %w", err)
	}
	if err := seed(conn, cfg.Demo); err != nil {
		conn.Close()
		return nil, fmt.Errorf("data awal: %w", err)
	}

	a := &App{cfg: cfg, DB: conn, Errc: make(chan error, 1)}
	api := &httpapi.Server{DB: conn, Version: cfg.Version, Backup: a.Backup, BackupStatus: a.BackupStatus, Imports: importer.NewStore(), DataDir: cfg.DataDir}

	ln, note, err := listen(cfg.Port)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("port sudah dipakai (apakah POS Mekar sudah berjalan?): %w", err)
	}
	a.cfg.Port = ln.Addr().(*net.TCPAddr).Port
	a.portNote = note
	a.http = &http.Server{Handler: api.Handler(web), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := a.http.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.Errc <- err
		}
	}()
	go a.cleanupLoop()
	go a.backupLoop()
	log.Printf("POS Mekar %s berjalan di port %d, data: %s", cfg.Version, a.cfg.Port, cfg.DataDir)
	if note != "" {
		log.Print(note)
	}
	return a, nil
}

// Stop menghentikan HTTP server dengan rapi lalu menutup database.
func (a *App) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = a.http.Shutdown(ctx)
	_ = a.DB.Close()
}

// Backup membuat salinan database di folder backups, menyalinnya ke folder
// kedua (Pengaturan toko) bila ada, lalu menghapus backup lama melebihi batas.
func (a *App) Backup() (string, error) {
	a.bmu.Lock()
	defer a.bmu.Unlock()
	path, err := db.Backup(a.DB, a.BackupDir())
	if err != nil {
		a.lastErr = err.Error()
		log.Printf("backup gagal: %v", err)
		return "", err
	}
	a.lastBackup, a.lastTime, a.lastErr = path, time.Now(), ""
	keep := 30
	var extra string
	_ = a.DB.QueryRow(`SELECT value FROM settings WHERE key = 'backup_keep'`).Scan(&keep)
	_ = a.DB.QueryRow(`SELECT value FROM settings WHERE key = 'backup_extra_dir'`).Scan(&extra)
	if keep < 1 {
		keep = 30
	}
	prune(a.BackupDir(), keep)
	a.extraNote = ""
	if extra = strings.TrimSpace(extra); extra != "" {
		if st, err := os.Stat(extra); err != nil || !st.IsDir() {
			a.extraNote = "Folder kedua tidak ditemukan: " + extra
		} else if err := copyFile(path, filepath.Join(extra, filepath.Base(path))); err != nil {
			a.extraNote = "Gagal menyalin ke folder kedua: " + err.Error()
		} else {
			a.extraNote = "Tersalin juga ke " + extra
			prune(extra, keep)
		}
		if a.extraNote != "" {
			log.Printf("backup: %s", a.extraNote)
		}
	}
	log.Printf("backup dibuat: %s", path)
	return path, nil
}

// BackupStatus untuk halaman Pengaturan.
func (a *App) BackupStatus() map[string]any {
	a.bmu.Lock()
	defer a.bmu.Unlock()
	files := listBackups(a.BackupDir())
	out := map[string]any{"dir": a.BackupDir(), "count": len(files), "every_hours": int(BackupEvery.Hours()), "error": a.lastErr, "extra": a.extraNote}
	if len(files) > 0 {
		last := files[len(files)-1]
		out["last_file"] = filepath.Base(last.path)
		out["last_time"] = last.mod.Format("2006-01-02 15:04:05")
		out["last_size"] = last.size
	}
	if !a.lastTime.IsZero() {
		out["next_time"] = a.lastTime.Add(BackupEvery).Format("2006-01-02 15:04:05")
	}
	return out
}

func (a *App) backupLoop() {
	if _, err := a.Backup(); err != nil {
		log.Printf("backup awal gagal: %v", err)
	}
	t := time.NewTicker(BackupEvery)
	defer t.Stop()
	for range t.C {
		_, _ = a.Backup()
	}
}

type backupFile struct {
	path string
	mod  time.Time
	size int64
}

// listBackups mengembalikan file posmekar-*.db terurut dari yang tertua.
func listBackups(dir string) []backupFile {
	entries, _ := os.ReadDir(dir)
	var out []backupFile
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, "posmekar-") || !strings.HasSuffix(name, ".db") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, backupFile{filepath.Join(dir, name), info.ModTime(), info.Size()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out
}

func prune(dir string, keep int) {
	files := listBackups(dir)
	for i := 0; i < len(files)-keep; i++ {
		if err := os.Remove(files[i].path); err != nil {
			log.Printf("hapus backup lama gagal: %v", err)
		}
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// BackupDir adalah folder tempat file backup.
func (a *App) BackupDir() string { return filepath.Join(a.cfg.DataDir, "backups") }

// ActiveStations menghitung kasir yang aktif saat ini.
func (a *App) ActiveStations() int {
	n, _ := httpapi.ActiveStations(context.Background(), a.DB)
	return n
}

// Port mengembalikan port HTTP yang benar-benar dipakai.
func (a *App) Port() int { return a.cfg.Port }

// PortNote berisi pesan bila port 80 dipakai program lain dan server mundur ke 8080.
func (a *App) PortNote() string { return a.portNote }

// listen: port 0 = coba 80, bila gagal 8080; port lain dipakai persis.
func listen(port int) (net.Listener, string, error) {
	if port != 0 {
		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
		return ln, "", err
	}
	ln, err := net.Listen("tcp", ":80")
	if err == nil {
		return ln, "", nil
	}
	ln, err2 := net.Listen("tcp", ":8080")
	if err2 != nil {
		return nil, "", err2
	}
	return ln, "Port 80 dipakai program lain, POS Mekar memakai 8080", nil
}

// ValidHostName: nama komputer sah sebagai nama NetBIOS (1-15 karakter huruf,
// angka, '-', bukan angka semua).
func ValidHostName(n string) bool {
	if n == "" || len(n) > 15 {
		return false
	}
	digits := true
	for _, c := range n {
		switch {
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c == '-':
			digits = false
		default:
			return false
		}
	}
	return !digits
}

// HostName mengembalikan nama komputer huruf kecil, atau "" bila tidak sah.
func (a *App) HostName() string {
	n, err := os.Hostname()
	if err != nil {
		return ""
	}
	n = strings.ToLower(strings.TrimSpace(n))
	if !ValidHostName(n) {
		return ""
	}
	return n
}

func (a *App) base(host string) string {
	if a.cfg.Port == 80 {
		return "http://" + host
	}
	return fmt.Sprintf("http://%s:%d", host, a.cfg.Port)
}

// URLs mengembalikan alamat yang bisa dibuka dari komputer kasir di LAN:
// alamat nama komputer lebih dulu (bila sah), lalu IP sebagai cadangan.
func (a *App) URLs() []string {
	var out []string
	if h := a.HostName(); h != "" {
		out = append(out, a.base(h))
	}
	for _, ip := range LANAddrs() {
		out = append(out, a.base(ip))
	}
	if len(out) == 0 {
		out = append(out, a.base("localhost"))
	}
	return out
}

// LANAddrs mengembalikan alamat IPv4 non-loopback komputer ini.
func LANAddrs() []string {
	var out []string
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, ad := range addrs {
			if n, ok := ad.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
				out = append(out, n.IP.String())
			}
		}
	}
	return out
}

// cleanupLoop menghapus sesi yang tidak dipakai lebih dari 7 hari.
func (a *App) cleanupLoop() {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		_, err := a.DB.Exec(`DELETE FROM sessions WHERE last_seen < datetime('now','localtime','-7 days')`)
		if err != nil && errors.Is(err, sql.ErrConnDone) {
			return
		}
		<-t.C
	}
}

// DefaultDataDir adalah folder "data" di samping file .exe.
func DefaultDataDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "data"
	}
	return filepath.Join(filepath.Dir(exe), "data")
}

// DataDir mengembalikan folder data (database, backup, log).
func (a *App) DataDir() string { return a.cfg.DataDir }
