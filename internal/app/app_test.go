package app

import (
	"net"
	"testing"
)

func TestValidHostName(t *testing.T) {
	for n, want := range map[string]bool{"posmekar": true, "shabiqghazi": true, "toko-2": true, "user-pc": true,
		"": false, "123456": false, "a.b": false, "a b": false, "abcdefghijklmnop": false} {
		if got := ValidHostName(n); got != want {
			t.Errorf("%q: %v, mau %v", n, got, want)
		}
	}
}

func TestListenFallback(t *testing.T) {
	ln, _, err := listen(0) // 80 atau 8080, tergantung hak/pemakaian
	if err != nil {
		t.Skip("80 dan 8080 tidak tersedia:", err)
	}
	defer ln.Close()
	p := ln.Addr().(*net.TCPAddr).Port
	if p != 80 && p != 8080 {
		t.Errorf("port %d", p)
	}
	ln2, note, err := listen(p) // port eksplisit yang sudah dipakai: gagal tanpa fallback
	if err == nil {
		ln2.Close()
		t.Errorf("seharusnya gagal")
	}
	_ = note
}
