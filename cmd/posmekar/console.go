package main

import (
	"log"
	"os"
	"os/signal"

	"posmekar/internal/app"
)

// runConsole menunggu Ctrl+C. Dipakai dengan -nogui dan saat dev di Linux/Mac.
func runConsole(a *app.App) {
	for _, u := range a.URLs() {
		log.Printf("kasir: %s/kasir/   admin: %s/admin/", u, u)
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	select {
	case <-sig:
	case err := <-a.Errc:
		log.Printf("server berhenti: %v", err)
	}
	log.Printf("menghentikan server...")
}
