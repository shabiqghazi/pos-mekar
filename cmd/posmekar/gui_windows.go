//go:build windows

package main

import (
	"fmt"
	"image"
	"image/color"
	_ "image/png"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"

	"posmekar/internal/app"
	"posmekar/web"
)

// Tautan di jendela Tentang Aplikasi.
const (
	repoURL    = "https://github.com/shabiqghazi/pos-mekar"
	saweriaURL = "https://saweria.co/shabiqghazi"
)

// Warna tema "Hangat & Ramah" (docs/03-design/tema/hangat.css).
var (
	clrBar       = walk.RGB(0x3A, 0x2A, 0x1E) // pita atas cokelat tua
	clrBarSub    = walk.RGB(0xF2, 0xC7, 0xA8) // teks kecil di pita atas
	clrPaper     = walk.RGB(0xFF, 0xFD, 0xF9) // latar isi
	clrCanvas    = walk.RGB(0xF6, 0xEF, 0xE6) // latar bawah
	clrLine      = walk.RGB(0xEA, 0xDF, 0xD2) // garis pemisah
	clrInk       = walk.RGB(0x2B, 0x21, 0x18)
	clrInk3      = walk.RGB(0x7A, 0x67, 0x54) // teks keterangan
	clrPrimary   = walk.RGB(0xB4, 0x44, 0x0E) // oranye bata
	clrOK        = walk.RGB(0x0B, 0x6E, 0x4F)
	clrDanger    = walk.RGB(0xB4, 0x23, 0x18)
	clrWhite     = walk.RGB(0xFF, 0xFF, 0xFF)
	bulanSingkat = [...]string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}
)

// font Segoe UI (ada di Windows 7 ke atas). Family wajib diisi di tiap widget
// yang memakai Font sendiri; kalau kosong walk memakai font sistem lama.
func font(size int, bold bool) Font {
	return Font{Family: "Segoe UI", PointSize: size, Bold: bold}
}

// separator: garis tipis pemisah bagian.
func separator() Widget {
	return Composite{
		Background: SolidColorBrush{Color: clrLine},
		MinSize:    Size{Height: 1}, MaxSize: Size{Height: 1},
		Layout:     HBox{MarginsZero: true},
	}
}

// judulBagian: judul kecil berwarna untuk tiap bagian.
func judulBagian(s string) Widget {
	return Label{Text: s, Font: font(9, true), TextColor: clrPrimary}
}

// runGUI menampilkan jendela status server: nama toko, status, alamat kasir &
// admin (salin/buka), kasir aktif, backup, Tentang Aplikasi, dan hentikan
// server. Menutup jendela = hentikan server.
func runGUI(a *app.App) {
	var (
		mw                            *walk.MainWindow
		logoView                      *walk.ImageView
		dot, statusText, statusDetail *walk.Label
		kasirEdit, adminEdit          *walk.LineEdit
		kasirCopy, adminCopy          *walk.PushButton
		backupInfo                    *walk.Label
	)
	started := time.Now()

	// Alamat. Daftar alamat kasir disusun di satu tempat (alamatKasir) supaya
	// nanti alamat mudah seperti http://posmekar.local bisa ditaruh paling atas.
	kasir := alamatKasir(a)
	adminLokal := fmt.Sprintf("http://localhost:%d/admin/", a.Port())
	kasirLokal := fmt.Sprintf("http://localhost:%d/kasir/", a.Port())
	var lain string
	if len(kasir) > 1 {
		lain = "Cadangan (IP): " + strings.Join(kasir[1:], "   ")
	}
	if n := a.PortNote(); n != "" {
		lain = n + ". " + lain
	}
	if a.HostName() == "" {
		lain += "  Ganti nama komputer (maks 15 huruf/angka) agar kasir cukup membuka http://posmekar"
	}
	adminLAN := strings.TrimSuffix(kasir[0], "/kasir/") + "/admin/"

	store := namaToko(a)
	title := "POS Mekar " + version
	if store != "POS Mekar" {
		title = store + " · POS Mekar " + version
	}

	// Ikon dari resource .exe (rsrc: manifest = ID 1, grup ikon = ID 2).
	var icon interface{}
	if ic, err := walk.NewIconFromResourceId(2); err == nil {
		icon = ic
	} else {
		log.Printf("ikon jendela tidak dimuat: %v", err)
	}

	tombolSalin := func(btn **walk.PushButton, text string) PushButton {
		return PushButton{AssignTo: btn, Text: "Salin", MinSize: Size{Width: 70}, OnClicked: func() {
			salin(mw, *btn, text)
		}}
	}

	err := MainWindow{
		AssignTo:   &mw,
		Title:      title,
		Icon:       icon,
		Font:       font(9, false),
		Background: SolidColorBrush{Color: clrPaper},
		MinSize:    Size{Width: 560, Height: 500},
		Size:       Size{Width: 600, Height: 540},
		Layout:     VBox{MarginsZero: true, SpacingZero: true},
		Children: []Widget{
			// Pita atas: logo + nama toko + "powered by POS Mekar".
			Composite{
				Background: SolidColorBrush{Color: clrBar},
				Layout:     HBox{Margins: Margins{Left: 20, Top: 14, Right: 20, Bottom: 14}, Spacing: 14},
				Children: []Widget{
					ImageView{AssignTo: &logoView, Mode: ImageViewModeIdeal,
						MinSize: Size{Width: 48, Height: 48}, MaxSize: Size{Width: 48, Height: 48}},
					Composite{
						Layout: VBox{MarginsZero: true, Spacing: 0},
						Children: []Widget{
							VSpacer{},
							Label{Text: store, Font: font(16, true), TextColor: clrWhite},
							Label{Text: "powered by POS Mekar  ·  versi " + version, Font: font(9, false), TextColor: clrBarSub},
							VSpacer{},
						},
					},
					HSpacer{},
				},
			},

			// Isi.
			Composite{
				Layout: VBox{Margins: Margins{Left: 20, Top: 16, Right: 20, Bottom: 16}, Spacing: 8},
				Children: []Widget{
					// Status server.
					Composite{
						Layout: HBox{MarginsZero: true, Spacing: 6},
						Children: []Widget{
							Label{AssignTo: &dot, Text: "●", Font: font(14, false), TextColor: clrOK},
							Label{AssignTo: &statusText, Text: "Server berjalan", Font: font(13, true), TextColor: clrOK},
							HSpacer{},
							Label{AssignTo: &statusDetail, Text: " ", TextColor: clrInk3},
						},
					},
					separator(),
					VSpacer{Size: 4},

					judulBagian("ALAMAT UNTUK KOMPUTER KASIR"),
					Label{Text: "Ketik alamat ini di Chrome pada komputer kasir.", TextColor: clrInk3},
					Composite{
						Layout: HBox{MarginsZero: true, Spacing: 6},
						Children: []Widget{
							LineEdit{AssignTo: &kasirEdit, Text: kasir[0], ReadOnly: true, Font: font(12, true), TextColor: clrInk},
							tombolSalin(&kasirCopy, kasir[0]),
							PushButton{Text: "Buka Kasir", MinSize: Size{Width: 90}, OnClicked: func() { openURL(kasirLokal) }},
						},
					},
					Label{Text: lain, TextColor: clrInk3, Visible: lain != ""},
					VSpacer{Size: 6},

					judulBagian("ALAMAT ADMIN"),
					Label{Text: "Di komputer ini. Dari komputer lain: " + adminLAN, TextColor: clrInk3},
					Composite{
						Layout: HBox{MarginsZero: true, Spacing: 6},
						Children: []Widget{
							LineEdit{AssignTo: &adminEdit, Text: adminLokal, ReadOnly: true, Font: font(12, true), TextColor: clrInk},
							tombolSalin(&adminCopy, adminLokal),
							PushButton{Text: "Buka Admin", MinSize: Size{Width: 90}, OnClicked: func() { openURL(adminLokal) }},
						},
					},
					VSpacer{Size: 6},

					judulBagian("BACKUP DATA"),
					Composite{
						Layout: HBox{MarginsZero: true, Spacing: 6},
						Children: []Widget{
							Label{AssignTo: &backupInfo, Text: infoBackup(a), TextColor: clrInk3},
							HSpacer{},
							PushButton{Text: "Backup Sekarang", OnClicked: func() {
								if _, err := a.Backup(); err != nil {
									walk.MsgBox(mw, "Backup gagal", err.Error(), walk.MsgBoxIconError)
								}
								backupInfo.SetText(infoBackup(a))
							}},
							PushButton{Text: "Folder Backup", OnClicked: func() {
								_ = os.MkdirAll(a.BackupDir(), 0o755)
								_ = exec.Command("explorer", a.BackupDir()).Start()
							}},
						},
					},
					VSpacer{},
				},
			},

			// Bawah: Tentang Aplikasi + Hentikan Server.
			separator(),
			Composite{
				Background: SolidColorBrush{Color: clrCanvas},
				Layout:     HBox{Margins: Margins{Left: 20, Top: 10, Right: 20, Bottom: 10}},
				Children: []Widget{
					PushButton{Text: "Tentang Aplikasi", OnClicked: func() { tentang(mw, a) }},
					HSpacer{},
					PushButton{Text: "Hentikan Server", MinSize: Size{Width: 120}, OnClicked: func() { mw.Close() }},
				},
			},
		},
	}.Create()
	if err != nil {
		// Tanpa jendela (misalnya manifest hilang) tetap jalan sebagai konsol.
		log.Printf("jendela status gagal dibuat: %v", err)
		runConsole(a)
		return
	}

	if bmp := logoBitmap(48, mw.DPI()); bmp != nil {
		_ = logoView.SetImage(bmp)
	}
	// Teks alamat tidak terpilih semua saat jendela dibuka.
	kasirEdit.SetTextSelection(0, 0)
	adminEdit.SetTextSelection(0, 0)

	mw.Closing().Attach(func(canceled *bool, _ walk.CloseReason) {
		if walk.MsgBox(mw, "Hentikan server?",
			"Semua kasir tidak bisa bertransaksi sampai server dijalankan lagi.\nHentikan POS Mekar?",
			walk.MsgBoxYesNo|walk.MsgBoxIconWarning) != walk.DlgCmdYes {
			*canceled = true
		}
	})

	segarkan := func(n int) {
		statusDetail.SetText(fmt.Sprintf("Sejak %s  ·  %d kasir aktif", tanggalJam(started), n))
		backupInfo.SetText(infoBackup(a))
	}
	segarkan(a.ActiveStations())

	// Perbarui kasir aktif dan info backup tiap 5 detik.
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				n := a.ActiveStations()
				mw.Synchronize(func() { segarkan(n) })
			case err := <-a.Errc:
				mw.Synchronize(func() {
					dot.SetTextColor(clrDanger)
					statusText.SetTextColor(clrDanger)
					statusText.SetText("Server berhenti")
					statusDetail.SetText(err.Error())
				})
				return
			}
		}
	}()

	mw.Run()
}

// alamatKasir mengembalikan alamat kasir, yang utama paling depan.
func alamatKasir(a *app.App) []string {
	urls := a.URLs()
	out := make([]string, len(urls))
	for i, u := range urls {
		out[i] = u + "/kasir/"
	}
	return out
}

// namaToko dari Pengaturan toko; kosong = "POS Mekar".
func namaToko(a *app.App) string {
	var s string
	_ = a.DB.QueryRow(`SELECT value FROM settings WHERE key = 'store_name'`).Scan(&s)
	if s = strings.TrimSpace(s); s == "" {
		return "POS Mekar"
	}
	return s
}

func tanggalJam(t time.Time) string {
	return fmt.Sprintf("%d %s %02d.%02d", t.Day(), bulanSingkat[t.Month()-1], t.Hour(), t.Minute())
}

// infoBackup: satu baris ringkas tentang backup terakhir.
func infoBackup(a *app.App) string {
	st := a.BackupStatus()
	if e, _ := st["error"].(string); e != "" {
		return "Backup terakhir gagal. Coba Backup Sekarang."
	}
	last, _ := st["last_time"].(string)
	t, err := time.ParseInLocation("2006-01-02 15:04:05", last, time.Local)
	if err != nil {
		return fmt.Sprintf("Belum ada backup. Otomatis tiap %d jam.", int(app.BackupEvery.Hours()))
	}
	return fmt.Sprintf("Terakhir %s  ·  otomatis tiap %d jam", tanggalJam(t), int(app.BackupEvery.Hours()))
}

// salin menaruh teks ke clipboard lalu menandai tombol sebentar.
func salin(mw *walk.MainWindow, btn *walk.PushButton, text string) {
	if err := walk.Clipboard().SetText(text); err != nil {
		walk.MsgBox(mw, "Gagal menyalin", err.Error(), walk.MsgBoxIconError)
		return
	}
	btn.SetText("Tersalin")
	go func() {
		time.Sleep(1500 * time.Millisecond)
		mw.Synchronize(func() { btn.SetText("Salin") })
	}()
}

// tentang menampilkan jendela Tentang Aplikasi.
func tentang(owner walk.Form, a *app.App) {
	var (
		dlg      *walk.Dialog
		logoView *walk.ImageView
		tutup    *walk.PushButton
	)
	link := func(text string) LinkLabel {
		return LinkLabel{Text: text, OnLinkActivated: func(l *walk.LinkLabelLink) { openURL(l.URL()) }}
	}
	err := Dialog{
		AssignTo:      &dlg,
		Title:         "Tentang Aplikasi",
		Font:          font(9, false),
		Background:    SolidColorBrush{Color: clrPaper},
		DefaultButton: &tutup,
		CancelButton:  &tutup,
		FixedSize:     true,
		MinSize:       Size{Width: 400, Height: 420},
		Layout:        VBox{Margins: Margins{Left: 28, Top: 24, Right: 28, Bottom: 18}, Spacing: 6},
		Children: []Widget{
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					HSpacer{},
					ImageView{AssignTo: &logoView, Mode: ImageViewModeIdeal,
						MinSize: Size{Width: 80, Height: 80}, MaxSize: Size{Width: 80, Height: 80}},
					HSpacer{},
				},
			},
			Label{Text: "POS Mekar", Font: font(18, true), TextColor: clrInk, TextAlignment: AlignCenter},
			Label{Text: "Versi " + version, Font: font(10, false), TextColor: clrPrimary, TextAlignment: AlignCenter},
			Label{Text: "Aplikasi kasir untuk minimarket.\nServer toko, kasir, dan admin dalam satu aplikasi.",
				TextColor: clrInk3, TextAlignment: AlignCenter},
			VSpacer{Size: 8},
			separator(),
			VSpacer{Size: 4},
			Label{Text: "Perangkat lunak bebas dengan Lisensi MIT.\nHak cipta © 2026 POS Mekar contributors.", TextColor: clrInk},
			link(`Kode sumber: <a href="` + repoURL + `">github.com/shabiqghazi/pos-mekar</a>`),
			link(`Dukung pengembangan: <a href="` + saweriaURL + `">saweria.co/shabiqghazi</a>`),
			VSpacer{Size: 4},
			Label{Text: "Folder data: " + a.DataDir(), TextColor: clrInk3},
			VSpacer{},
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					PushButton{Text: "Buka Folder Data", OnClicked: func() {
						_ = exec.Command("explorer", a.DataDir()).Start()
					}},
					HSpacer{},
					PushButton{AssignTo: &tutup, Text: "Tutup", MinSize: Size{Width: 90}, OnClicked: func() { dlg.Accept() }},
				},
			},
		},
	}.Create(owner)
	if err != nil {
		log.Printf("jendela Tentang gagal dibuat: %v", err)
		walk.MsgBox(owner, "Tentang Aplikasi", "POS Mekar versi "+version+"\nLisensi MIT\n"+repoURL, walk.MsgBoxIconInformation)
		return
	}
	if bmp := logoBitmap(80, dlg.DPI()); bmp != nil {
		_ = logoView.SetImage(bmp)
	}
	dlg.Run()
}

// logoBitmap memuat logo bunga dari file web tertanam dan mengecilkannya
// sendiri (rata-rata area) supaya halus; size dalam piksel 96 DPI.
func logoBitmap(size, dpi int) *walk.Bitmap {
	f, err := web.Files.Open("shared/brand/logo.png")
	if err != nil {
		return nil
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		log.Printf("logo tidak dimuat: %v", err)
		return nil
	}
	bmp, err := walk.NewBitmapFromImageForDPI(kecilkan(src, size*dpi/96), dpi)
	if err != nil {
		log.Printf("logo tidak dimuat: %v", err)
		return nil
	}
	return bmp
}

// kecilkan memperkecil gambar ke n x n piksel dengan rata-rata area
// (premultiplied alpha supaya tepi transparan tidak bergaris gelap).
func kecilkan(src image.Image, n int) image.Image {
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		y0, y1 := b.Min.Y+y*b.Dy()/n, b.Min.Y+(y+1)*b.Dy()/n
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < n; x++ {
			x0, x1 := b.Min.X+x*b.Dx()/n, b.Min.X+(x+1)*b.Dx()/n
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, bl, al, cnt uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, ca := src.At(sx, sy).RGBA() // sudah premultiplied
					r, g, bl, al = r+uint64(cr), g+uint64(cg), bl+uint64(cb), al+uint64(ca)
					cnt++
				}
			}
			if al == 0 {
				continue
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(r * 255 / al), G: uint8(g * 255 / al), B: uint8(bl * 255 / al),
				A: uint8((al / cnt) >> 8),
			})
		}
	}
	return dst
}

func openURL(u string) {
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
}

func fatal(err error) {
	log.Printf("gagal start: %v", err)
	walk.MsgBox(nil, "POS Mekar gagal start", err.Error(), walk.MsgBoxIconError)
	os.Exit(1)
}
