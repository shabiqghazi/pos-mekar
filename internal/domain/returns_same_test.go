package domain

import "testing"

// Barang pengganti sama persis dengan yang dikembalikan: nilainya sama dengan yang dulu dibayar.
func TestMatchSameProducts(t *testing.T) {
	ret := []ReturnLine{{Amount: 3454, BaseQty: 1, productID: 7}}
	pc := &PricedCart{GrossTotal: 4000, Subtotal: 3500, PromoDiscount: 500, Total: 3500,
		Lines: []PricedLine{{ProductID: 7, BaseQty: 1, Gross: 4000, PromoDiscount: 500, Net: 3500}}}
	matchSameProducts(pc, ret)
	if pc.Total != 3454 || pc.Lines[0].Net != 3454 || pc.Lines[0].PromoDiscount != 546 {
		t.Fatalf("sama: total %d net %d promo %d", pc.Total, pc.Lines[0].Net, pc.Lines[0].PromoDiscount)
	}
	pc = &PricedCart{GrossTotal: 8000, Total: 7000, Lines: []PricedLine{{ProductID: 7, BaseQty: 2, Gross: 8000, Net: 7000, PromoDiscount: 1000}}}
	matchSameProducts(pc, ret)
	if pc.Total != 7000 {
		t.Fatalf("jumlah beda tidak boleh diubah: %d", pc.Total)
	}
	pc = &PricedCart{GrossTotal: 3500, Total: 3500, Lines: []PricedLine{{ProductID: 8, BaseQty: 1, Gross: 3500, Net: 3500}}}
	matchSameProducts(pc, ret)
	if pc.Total != 3500 {
		t.Fatalf("produk beda tidak boleh diubah: %d", pc.Total)
	}
}
