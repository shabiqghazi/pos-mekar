// posmekar-printer: printer helper lokal untuk stasiun kasir (docs/02-system/01 §7).
// Mendengarkan hanya 127.0.0.1:9123, menerima JSON struk dari browser kasir,
// merendernya ke ESC/POS, lalu mengirim RAW ke printer Windows lewat spooler.
package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/png"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"posmekar/internal/domain"
	"posmekar/internal/escpos"
)

var version = "dev"

type printReq struct {
	Printer       string          `json:"printer"`
	PaperMM       int             `json:"paper_mm"`
	Copies        int             `json:"copies"` // kelipatan seluruh struk (default 1)
	Receipt       *domain.Receipt `json:"receipt"`
	LogoPNGBase64 string          `json:"logo_png_base64"`
}

type helper struct {
	dir     string
	mu      sync.Mutex
	logos   map[string]image.Image // logo_hash -> gambar
	origins []string               // Origin yang diizinkan (kosong = semua alamat jaringan lokal)
	simMode bool                   // -simulate: printer kosong/bawaan diarahkan ke simulator
	jobs    []simJob               // struk simulator terbaru
	simSeq  int
}

func main() {
	addr := flag.String("addr", "127.0.0.1:9123", "alamat dengar (jangan diubah)")
	sim := flag.Bool("simulate", false, "mode simulator: tanpa printer, struk tampil di http://127.0.0.1:9123/preview")
	flag.Parse()
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	h := &helper{dir: dir, logos: map[string]image.Image{}, simMode: *sim}
	h.loadConfig()
	h.loadLogos()
	if f, err := os.OpenFile(filepath.Join(dir, "posmekar-printer.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		if st, _ := f.Stat(); st != nil && st.Size() > 2<<20 {
			_ = f.Truncate(0)
		}
		log.SetOutput(f)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/status", h.cors(h.status))
	mux.HandleFunc("/print", h.cors(h.print))
	mux.HandleFunc("/test", h.cors(h.test))
	mux.HandleFunc("/preview", h.cors(h.preview))
	mux.HandleFunc("/preview/seq", h.cors(h.previewSeq))
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Printf("tidak bisa membuka %s (helper sudah berjalan?): %v", *addr, err)
		fatalBox("POS Mekar Printer sudah berjalan atau port 9123 dipakai program lain.")
		os.Exit(1)
	}
	log.Printf("POS Mekar Printer %s siap di %s (simulator: %v)", version, *addr, h.simMode)
	if h.simMode {
		go func() { time.Sleep(500 * time.Millisecond); openURL("http://" + *addr + "/preview") }()
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.Serve(ln))
}

// loadConfig membaca posmekar-printer.ini: baris "origin=http://192.168.1.10:8080" (boleh beberapa, dipisah koma).
func (h *helper) loadConfig() {
	data, err := os.ReadFile(filepath.Join(h.dir, "posmekar-printer.ini"))
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if k, v, ok := strings.Cut(line, "="); ok && strings.EqualFold(strings.TrimSpace(k), "origin") {
			for _, o := range strings.Split(v, ",") {
				if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
					h.origins = append(h.origins, o)
				}
			}
		}
	}
}

// allowed: Origin di ini, atau (jika ini kosong) halaman dari alamat jaringan lokal.
func (h *helper) allowed(origin string) bool {
	if origin == "" {
		return true // bukan dari browser (mis. curl di komputer ini)
	}
	if len(h.origins) > 0 {
		for _, o := range h.origins {
			if strings.EqualFold(o, origin) {
				return true
			}
		}
		return false
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	if ip != nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	// Nama komputer satu kata (http://posmekar) dan *.local. Tanpa resolve DNS;
	// situs internet selalu punya titik di host-nya (selain .local) sehingga ditolak.
	if host != "" && !strings.Contains(host, ".") {
		return true
	}
	return strings.HasSuffix(host, ".local") && strings.Count(host, ".") == 1
}

func (h *helper) cors(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if !h.allowed(origin) {
			log.Printf("ditolak dari origin %s", origin)
			http.Error(w, "origin tidak diizinkan", http.StatusForbidden)
			return
		}
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.Header().Set("Access-Control-Allow-Private-Network", "true")
			w.Header().Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *helper) status(w http.ResponseWriter, r *http.Request) {
	printers, err := listPrinters()
	printers = append(printers, simName)
	out := map[string]any{"ok": true, "version": version, "printers": printers, "default": h.defaultName(), "simulator": simName, "preview": "http://127.0.0.1:9123/preview"}
	if err != nil {
		out["error"] = err.Error()
	}
	h.mu.Lock()
	hashes := []string{}
	for k := range h.logos {
		hashes = append(hashes, k)
	}
	h.mu.Unlock()
	out["logo_hashes"] = hashes
	writeJSON(w, 200, out)
}

func (h *helper) print(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "pakai POST"})
		return
	}
	var in printReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&in); err != nil || in.Receipt == nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "data struk tidak valid"})
		return
	}
	var logo image.Image
	if hash := in.Receipt.Store.LogoHash; hash != "" {
		if in.LogoPNGBase64 != "" {
			if img, err := h.saveLogo(hash, in.LogoPNGBase64); err == nil {
				logo = img
			} else {
				log.Printf("logo tidak valid: %v", err)
			}
		} else {
			h.mu.Lock()
			logo = h.logos[hash]
			h.mu.Unlock()
			if logo == nil {
				writeJSON(w, 409, map[string]any{"ok": false, "code": "need_logo", "error": "kirim ulang dengan logo"})
				return
			}
		}
	}
	data := escpos.Render(in.Receipt, in.PaperMM, logo)
	n := in.Copies
	if n < 1 {
		n = 1
	}
	if n > 1 {
		data = bytes.Repeat(data, n)
	}
	if err := h.send(in.Printer, "Struk "+in.Receipt.Number, in.PaperMM, data); err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (h *helper) test(w http.ResponseWriter, r *http.Request) {
	var in printReq
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in)
	if in.PaperMM != 80 {
		in.PaperMM = 58
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	cols := escpos.Columns(in.PaperMM)
	rec := &domain.Receipt{Kind: "test", Marks: []string{"CETAK UJI"}, Copies: []domain.ReceiptCopy{{}},
		Store:  domain.ReceiptStore{Name: "POS Mekar", Footer: "Printer siap dipakai"},
		Number: "Uji printer", Time: now, Cashier: "-", Station: in.Printer,
		Rows: []domain.ReceiptRow{{Label: "Lebar kertas", Value: itoa(in.PaperMM) + " mm"},
			{Label: "Kolom", Value: itoa(cols)}, {Label: strings.Repeat("1234567890", 5)[:cols], Value: ""}}}
	if err := h.send(in.Printer, "Cetak uji POS Mekar", in.PaperMM, escpos.Render(rec, in.PaperMM, nil)); err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func itoa(n int) string { return escpos.Num(int64(n)) }

func (h *helper) defaultName() string {
	if h.simMode {
		return simName
	}
	return defaultPrinter()
}

func (h *helper) send(printer, doc string, paper int, data []byte) error {
	fromDefault := false
	if strings.TrimSpace(printer) == "" {
		printer, fromDefault = h.defaultName(), true
	}
	if printer == "" {
		return errNoPrinter
	}
	if isSimulator(printer) {
		return h.simulate(doc, paper, data)
	}
	if notRawPrinter(printer) {
		where := fmt.Sprintf("Printer %q", printer)
		if fromDefault {
			where = fmt.Sprintf("Printer bawaan Windows (%q)", printer)
		}
		err := fmt.Errorf("%s bukan printer struk dan tidak bisa mencetak struk. Pilih printer thermal di Admin > Meja kasir, atau pilih %q untuk mencoba tanpa printer", where, simName)
		log.Print(err)
		return err
	}
	err := sendRaw(printer, doc, data)
	if err != nil {
		log.Printf("cetak ke %q gagal: %v", printer, err)
	}
	return err
}

func (h *helper) logoDir() string { return filepath.Join(h.dir, "logo-cache") }

func (h *helper) saveLogo(hash, b64 string) (image.Image, error) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	h.logos = map[string]image.Image{hash: img} // simpan satu logo terbaru saja
	h.mu.Unlock()
	_ = os.MkdirAll(h.logoDir(), 0o755)
	old, _ := filepath.Glob(filepath.Join(h.logoDir(), "*.png"))
	for _, o := range old {
		_ = os.Remove(o)
	}
	_ = os.WriteFile(filepath.Join(h.logoDir(), safeName(hash)+".png"), raw, 0o644)
	return img, nil
}

func (h *helper) loadLogos() {
	files, _ := filepath.Glob(filepath.Join(h.logoDir(), "*.png"))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			continue
		}
		h.logos[strings.TrimSuffix(filepath.Base(f), ".png")] = img
	}
}

func safeName(s string) string {
	sum := sha1.Sum([]byte(s))
	if len(s) <= 40 && strings.Trim(s, "0123456789abcdef") == "" {
		return s
	}
	return hex.EncodeToString(sum[:8])
}
