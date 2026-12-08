// POS Mekar: server toko. Menjalankan backend Go, web app kasir & admin, dan
// SQLite dalam satu .exe. Di Windows menampilkan jendela status native.
package main

import (
	"flag"
	"io"
	"log"
	"os"

	"posmekar/internal/app"
	"posmekar/web"
)

var version = "dev" // diisi saat build: -ldflags "-X main.version=..."

func main() {
	cfg := app.Config{Version: version}
	flag.IntVar(&cfg.Port, "port", 0, "port HTTP (0 = otomatis: 80, bila dipakai program lain 8080)")
	flag.StringVar(&cfg.DataDir, "data", app.DefaultDataDir(), "folder data (database, backup, log)")
	flag.BoolVar(&cfg.Demo, "demo", false, "isi contoh barang jika database masih kosong")
	noGUI := flag.Bool("nogui", false, "jalan tanpa jendela status (mode konsol)")
	flag.Parse()

	setupLog(cfg.DataDir)

	a, err := app.Start(cfg, web.Files)
	if err != nil {
		fatal(err)
	}
	if *noGUI {
		runConsole(a)
	} else {
		runGUI(a)
	}
	a.Stop()
}

// setupLog menulis log ke data/posmekar.log (rotasi 5 MB x 5) dan stderr.
func setupLog(dir string) {
	l, err := app.OpenLog(dir)
	if err != nil {
		return
	}
	log.SetOutput(io.MultiWriter(l, stderrWriter{}))
}

// stderrWriter mengabaikan galat tulis (build GUI tidak punya konsol).
type stderrWriter struct{}

func (stderrWriter) Write(p []byte) (int, error) {
	_, _ = os.Stderr.Write(p)
	return len(p), nil
}
