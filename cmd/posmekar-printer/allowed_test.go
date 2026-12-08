package main

import "testing"

func TestAllowedNamaKomputer(t *testing.T) {
	h := &helper{}
	ok := []string{"", "http://posmekar", "http://posmekar:8080", "http://toko2.local", "http://192.168.1.10:8080", "http://localhost:8080"}
	no := []string{"http://contoh.com", "http://posmekar.evil.com", "http://8.8.8.8", "https://a.b.local"}
	for _, o := range ok {
		if !h.allowed(o) {
			t.Errorf("harus diterima: %q", o)
		}
	}
	for _, o := range no {
		if h.allowed(o) {
			t.Errorf("harus ditolak: %q", o)
		}
	}
}
