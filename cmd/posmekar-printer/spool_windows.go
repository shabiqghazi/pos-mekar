//go:build windows

package main

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var errNoPrinter = errors.New("belum ada printer: isi nama printer di Admin > Meja kasir atau jadikan printer struk sebagai printer default")

var (
	winspool            = windows.NewLazySystemDLL("winspool.drv")
	procOpenPrinter     = winspool.NewProc("OpenPrinterW")
	procClosePrinter    = winspool.NewProc("ClosePrinter")
	procStartDocPrinter = winspool.NewProc("StartDocPrinterW")
	procEndDocPrinter   = winspool.NewProc("EndDocPrinter")
	procStartPage       = winspool.NewProc("StartPagePrinter")
	procEndPage         = winspool.NewProc("EndPagePrinter")
	procWritePrinter    = winspool.NewProc("WritePrinter")
	procEnumPrinters    = winspool.NewProc("EnumPrintersW")
	procGetDefault      = winspool.NewProc("GetDefaultPrinterW")
	user32              = windows.NewLazySystemDLL("user32.dll")
	procMessageBox      = user32.NewProc("MessageBoxW")
)

type docInfo1 struct {
	docName    *uint16
	outputFile *uint16
	datatype   *uint16
}

type printerInfo4 struct {
	printerName *uint16
	serverName  *uint16
	attributes  uint32
}

const (
	printerEnumLocal       = 0x2
	printerEnumConnections = 0x4
)

func listPrinters() ([]string, error) {
	var needed, returned uint32
	flags := uintptr(printerEnumLocal | printerEnumConnections)
	procEnumPrinters.Call(flags, 0, 4, 0, 0, uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned)))
	if needed == 0 {
		return []string{}, nil
	}
	buf := make([]byte, needed)
	r, _, err := procEnumPrinters.Call(flags, 0, 4, uintptr(unsafe.Pointer(&buf[0])), uintptr(needed),
		uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned)))
	if r == 0 {
		return []string{}, fmt.Errorf("daftar printer: %v", err)
	}
	size := unsafe.Sizeof(printerInfo4{})
	out := make([]string, 0, returned)
	for i := uint32(0); i < returned; i++ {
		info := (*printerInfo4)(unsafe.Pointer(&buf[uintptr(i)*size]))
		out = append(out, windows.UTF16PtrToString(info.printerName))
	}
	return out, nil
}

func defaultPrinter() string {
	var n uint32
	procGetDefault.Call(0, uintptr(unsafe.Pointer(&n)))
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n)
	r, _, _ := procGetDefault.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

// sendRaw mengirim byte ESC/POS apa adanya (datatype RAW) ke spooler Windows.
func sendRaw(printer, doc string, data []byte) error {
	name, err := syscall.UTF16PtrFromString(printer)
	if err != nil {
		return err
	}
	var h syscall.Handle
	if r, _, e := procOpenPrinter.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&h)), 0); r == 0 {
		return fmt.Errorf("printer %q tidak ditemukan: %v", printer, e)
	}
	defer procClosePrinter.Call(uintptr(h))
	docName, _ := syscall.UTF16PtrFromString(doc)
	raw, _ := syscall.UTF16PtrFromString("RAW")
	di := docInfo1{docName: docName, datatype: raw}
	if r, _, e := procStartDocPrinter.Call(uintptr(h), 1, uintptr(unsafe.Pointer(&di))); r == 0 {
		return fmt.Errorf("mulai cetak gagal: %v", e)
	}
	defer procEndDocPrinter.Call(uintptr(h))
	if r, _, e := procStartPage.Call(uintptr(h)); r == 0 {
		return fmt.Errorf("mulai halaman gagal: %v", e)
	}
	defer procEndPage.Call(uintptr(h))
	var written uint32
	if r, _, e := procWritePrinter.Call(uintptr(h), uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&written))); r == 0 {
		return fmt.Errorf("kirim data ke printer gagal: %v", e)
	}
	if int(written) != len(data) {
		return fmt.Errorf("data terkirim sebagian (%d dari %d byte)", written, len(data))
	}
	return nil
}

func fatalBox(msg string) {
	t, _ := syscall.UTF16PtrFromString("POS Mekar Printer")
	m, _ := syscall.UTF16PtrFromString(msg)
	procMessageBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x30)
}

// openURL membuka alamat di browser bawaan (jalan di Windows 7).
func openURL(u string) { _ = exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start() }
