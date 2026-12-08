package escpos

import (
	"bytes"
	"image"
	"image/color"
	"strings"
	"testing"

	"posmekar/internal/domain"
)

func TestRenderSale(t *testing.T) {
	r := &domain.Receipt{Kind: "sale", Marks: []string{"CETAK ULANG"}, Copies: []domain.ReceiptCopy{{}, {Label: "Lembar 2: Toko", Signature: true}},
		Store:  domain.ReceiptStore{Name: "Minimarket Mekar", Address: "Jl. Mawar No. 12", Footer: "Terima kasih"},
		Number: "K1-20261205-0042", Time: "2026-12-05 10:14:00", Cashier: "Sri", Station: "Kasir 1",
		Lines: []domain.ReceiptLine{{Name: "Indomie Goreng Rasa Ayam Bawang Ekstra Pedas 85g", Qty: 3, Price: 3500, Total: 10500},
			{Name: "Café Sabun", Qty: 1, Price: 4000, Total: 4000, Badge: "PROMO"}},
		Totals:  domain.ReceiptTotals{Saving: 500, Total: 14500},
		Payment: &domain.ReceiptPayment{Method: "Tunai", Received: 20000, Change: 5500}}
	img := image.NewGray(image.Rect(0, 0, 700, 40))
	for x := 0; x < 700; x++ {
		img.Set(x, x%40, color.Black)
	}
	for _, mm := range []int{58, 80} {
		out := Render(r, mm, img)
		if bytes.Count(out, cmdCut) != 2 {
			t.Fatalf("harus 2 potongan kertas")
		}
		text := string(out)
		if !strings.Contains(text, "Cafe Sabun [PROMO]") || !strings.Contains(text, "Rp14.500") {
			t.Fatalf("isi struk salah:\n%s", text)
		}
		for _, l := range strings.Split(text, "\n") {
			if !strings.ContainsRune(l, 0x1b) && !strings.ContainsRune(l, 0x1d) && len(l) > Columns(mm) {
				t.Fatalf("baris lebih dari %d kolom: %q", Columns(mm), l)
			}
		}
		if !bytes.Contains(out, []byte{0x1d, 0x76, 0x30, 0, byte(Dots(mm) / 8)}) {
			t.Fatalf("logo raster tidak ada / lebar salah untuk %d mm", mm)
		}
	}
}
