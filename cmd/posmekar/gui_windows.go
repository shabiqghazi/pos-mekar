//go:build windows

package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"

	"posmekar/internal/app"
)

// runGUI menampilkan jendela status server: status, URL kasir, jumlah kasir
// aktif, tombol buka admin, backup, dan stop. Menutup jendela = stop server.
func runGUI(a *app.App) {
	var (
		mw       *walk.MainWindow
		status   *walk.Label
		active   *walk.Label
		lastInfo *walk.Label
	)
	urls := a.URLs()
	kasirURLs := make([]string, len(urls))
	for i, u := range urls {
		kasirURLs[i] = u + "/kasir/"
	}
	adminURL := fmt.Sprintf("http://localhost:%d/admin/", a.Port())

	// Judul jendela: nama toko di depan (sama seperti web kasir & admin).
	title := "POS Mekar Server " + version
	var store string
	_ = a.DB.QueryRow(`SELECT value FROM settings WHERE key = 'store_name'`).Scan(&store)
	if store = strings.TrimSpace(store); store != "" {
		title = store + " · POS Mekar Server " + version
	}
	// Ikon dari resource .exe (rsrc: manifest = ID 1, grup ikon = ID 2).
	var icon interface{} // tetap nil (ikon bawaan) bila resource tidak ada
	if ic, err := walk.NewIconFromResourceId(2); err == nil {
		icon = ic
	} else {
		log.Printf("ikon jendela tidak dimuat: %v", err)
	}

	err := MainWindow{
		AssignTo: &mw,
		Title:    title,
		Icon:     icon,
		MinSize:  Size{Width: 460, Height: 300},
		Size:     Size{Width: 520, Height: 320},
		Layout:   VBox{Margins: Margins{Left: 14, Top: 14, Right: 14, Bottom: 14}},
		Children: []Widget{
			Label{AssignTo: &status, Text: "Status: BERJALAN", Font: Font{PointSize: 12, Bold: true}, TextColor: walk.RGB(15, 123, 79)},
			Label{Text: "Alamat untuk komputer kasir (buka di Chrome):"},
			LineEdit{Text: strings.Join(kasirURLs, "   "), ReadOnly: true},
			Label{AssignTo: &active, Text: "Kasir aktif: 0"},
			Label{AssignTo: &lastInfo, Text: " ", TextColor: walk.RGB(90, 90, 90)},
			VSpacer{},
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					PushButton{Text: "Buka Admin", OnClicked: func() { openURL(adminURL) }},
					PushButton{Text: "Backup Sekarang", OnClicked: func() {
						path, err := a.Backup()
						if err != nil {
							walk.MsgBox(mw, "Backup gagal", err.Error(), walk.MsgBoxIconError)
							return
						}
						lastInfo.SetText("Backup terakhir: " + path)
					}},
					PushButton{Text: "Folder Backup", OnClicked: func() {
						_ = os.MkdirAll(a.BackupDir(), 0o755)
						_ = exec.Command("explorer", a.BackupDir()).Start()
					}},
					HSpacer{},
					PushButton{Text: "Stop Server", OnClicked: func() { mw.Close() }},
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

	mw.Closing().Attach(func(canceled *bool, _ walk.CloseReason) {
		if walk.MsgBox(mw, "Hentikan server?",
			"Semua kasir tidak bisa bertransaksi sampai server dijalankan lagi.\nHentikan POS Mekar?",
			walk.MsgBoxYesNo|walk.MsgBoxIconWarning) != walk.DlgCmdYes {
			*canceled = true
		}
	})

	// Perbarui jumlah kasir aktif tiap 5 detik.
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				n := a.ActiveStations()
				mw.Synchronize(func() { active.SetText(fmt.Sprintf("Kasir aktif: %d", n)) })
			case err := <-a.Errc:
				mw.Synchronize(func() {
					status.SetText("Status: ERROR - " + err.Error())
					status.SetTextColor(walk.RGB(180, 35, 24))
				})
				return
			}
		}
	}()

	mw.Run()
}

func openURL(u string) {
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
}

func fatal(err error) {
	log.Printf("gagal start: %v", err)
	walk.MsgBox(nil, "POS Mekar gagal start", err.Error(), walk.MsgBoxIconError)
	os.Exit(1)
}
