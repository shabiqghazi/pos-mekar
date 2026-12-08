//go:build !windows

package main

import (
	"log"
	"os"

	"posmekar/internal/app"
)

// Di luar Windows tidak ada jendela status; jalan sebagai konsol.
func runGUI(a *app.App) { runConsole(a) }

func fatal(err error) {
	log.Printf("gagal start: %v", err)
	os.Exit(1)
}
