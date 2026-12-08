//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

var errNoPrinter = errors.New("belum ada printer")

// Di luar Windows (pengembangan): "printer" adalah folder print-out, data ditulis ke file .bin.
func listPrinters() ([]string, error) { return []string{"print-out"}, nil }

func defaultPrinter() string { return "print-out" }

func sendRaw(printer, doc string, data []byte) error {
	exe, _ := os.Executable()
	dir := filepath.Join(filepath.Dir(exe), "print-out")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	name := fmt.Sprintf("%s-%d.bin", time.Now().Format("150405"), time.Now().UnixNano()%1000)
	return os.WriteFile(filepath.Join(dir, name), data, 0o644)
}

func fatalBox(msg string) { fmt.Fprintln(os.Stderr, msg) }

func openURL(u string) { fmt.Fprintln(os.Stderr, "buka:", u) }
