package domain

import (
	"fmt"
	"sort"
)

// ---- Mesin harga (docs/02-system/05-logika-bisnis.md §1) ----
// Fungsi Price murni (tanpa database) agar mudah dites; data katalog dimuat
// lewat LoadCatalog.

// CartLine adalah baris keranjang mentah dari browser.
type CartLine struct {
	UnitID int64 `json:"unit_id"`
	Qty    int64 `json:"qty"`
	// Barang "harga diisi kasir" (05 §7): isi tepat satu dari OpenTotal (total
	// rupiah yang diketik) atau OpenBaseQty (jumlah/berat dalam satuan dasar).
	OpenTotal   int64 `json:"open_total,omitempty"`
	OpenBaseQty int64 `json:"open_base_qty,omitempty"`
}

// UnitInfo adalah data satuan jual yang dibutuhkan mesin harga.
type UnitInfo struct {
	UnitID      int64
	ProductID   int64
	Name        string // nama barang
	UnitName    string
	Factor      int64
	IsBase      bool
	Price       int64
	MemberPrice *int64
	Open        bool // price_mode = open
	TrackStock  bool
	Active      bool
	Kind        string // goods, recipe, coin
	VatTaxable  bool
}

// Promo adalah promo aktif untuk satu satuan.
type Promo struct {
	ID       int64
	Type     string // period, wholesale, bxgy
	Name     string
	Discount int64  // period: potongan
	Price    *int64 // period/wholesale: harga promo
	MinQty   int64
	BuyQty   int64
	FreeQty  int64
}

// Bundle adalah paket aktif.
type Bundle struct {
	ID    int64
	Name  string
	Price int64
	Items []BundleItem
}

// BundleItem adalah isi paket.
type BundleItem struct {
	UnitID int64 `json:"unit_id"`
	Qty    int64 `json:"qty"`
}

// Tier adalah tingkat diskon member.
type Tier struct {
	MinTotal int64
	Kind     string // percent (basis poin) / amount
	Value    int64
}

// Catalog adalah data yang dibutuhkan untuk menghargai satu keranjang.
type Catalog struct {
	Units   map[int64]*UnitInfo
	Promos  map[int64][]Promo // per unit
	Bundles []Bundle
	Tiers   []Tier
	// PPN penjualan: tarif basis poin (0 = nonaktif) dan label struk.
	VatRateBP int64
	VatLabel  string
}

// PricedLine adalah baris keranjang yang sudah dihargai.
type PricedLine struct {
	LineNo         int        `json:"line_no"`
	UnitID         int64      `json:"unit_id"`
	ProductID      int64      `json:"product_id"`
	Name           string     `json:"name"`
	UnitName       string     `json:"unit_name"`
	Factor         int64      `json:"factor"`
	IsBase         bool       `json:"is_base"`
	Qty            int64      `json:"qty"`
	BaseQty        int64      `json:"base_qty"`
	UnitPrice      int64      `json:"unit_price"`
	OpenPrice      bool       `json:"open_price"`
	OpenTotal      int64      `json:"open_total,omitempty"`
	OpenInput      string     `json:"open_input,omitempty"` // total | qty
	PricePer       int64      `json:"price_per,omitempty"`  // barang harga diisi: isi satuan jual (unit_price per PricePer satuan dasar)
	SaleUnitName   string     `json:"sale_unit_name,omitempty"`
	Gross          int64      `json:"gross"`
	PromoDiscount  int64      `json:"promo_discount"`
	MemberDiscount int64      `json:"member_discount"`
	Net            int64      `json:"net"`
	Badges         []string   `json:"badges"`
	FreeQty        int64      `json:"free_qty"`
	PromoHint      *PromoHint `json:"promo_hint,omitempty"`
	BundleID       *int64     `json:"bundle_id,omitempty"`
	BundleQty      int64      `json:"bundle_qty"`
	BundleSets     int64      `json:"bundle_sets"`
	BundleDiscount int64      `json:"bundle_discount"`
	Rule           string     `json:"rule"` // normal, period, wholesale, bxgy, member
	PromoID        int64      `json:"promo_id,omitempty"`
	TrackStock     bool       `json:"-"`
	Kind           string     `json:"kind"` // goods, recipe, coin
	VatTaxable     bool       `json:"vat_taxable"`
	VatRateBP      int64      `json:"vat_rate_bp"`
	VatAmount      int64      `json:"vat_amount"` // PPN baris; dibayar per baris = net + vat_amount
}

// PromoHint memberi tahu kasir bahwa barang ini ada promo beli X gratis Y
// dan berapa lagi yang perlu ditambahkan (AddQty) agar dapat/menghabiskan jatah gratis.
type PromoHint struct {
	Text   string `json:"text"`
	AddQty int64  `json:"add_qty"`
	Free   bool   `json:"free"` // true: tambahan ini gratis
}

func bxgyHint(r int64, pr Promo) *PromoHint {
	set := pr.BuyQty + pr.FreeQty
	rem := r % set
	switch {
	case rem == 0:
		return nil
	case rem >= pr.BuyQty:
		n := set - rem
		return &PromoHint{Text: fmt.Sprintf("Beli %d gratis %d: ambil %d lagi GRATIS", pr.BuyQty, pr.FreeQty, n), AddQty: n, Free: true}
	default:
		n := pr.BuyQty - rem
		return &PromoHint{Text: fmt.Sprintf("Promo beli %d gratis %d: beli %d lagi, dapat %d gratis", pr.BuyQty, pr.FreeQty, n, pr.FreeQty), AddQty: n + pr.FreeQty}
	}
}

// AppliedBundle adalah paket yang terpasang di keranjang.
type AppliedBundle struct {
	BundleID int64  `json:"bundle_id"`
	Name     string `json:"name"`
	Sets     int64  `json:"sets"`
	Discount int64  `json:"discount"`
}

// MemberHint adalah info tingkat diskon berikutnya untuk kasir.
type MemberHint struct {
	NeedMore    int64  `json:"need_more"`
	NextMin     int64  `json:"next_min_total"`
	NextBenefit string `json:"next_benefit"`
	Current     string `json:"current,omitempty"`
}

// PricedCart adalah hasil mesin harga.
type PricedCart struct {
	Lines             []PricedLine    `json:"lines"`
	Bundles           []AppliedBundle `json:"bundles"`
	GrossTotal        int64           `json:"gross_total"`
	PromoDiscount     int64           `json:"promo_discount"`
	MemberPriceSaving int64           `json:"member_price_saving"` // bagian PromoDiscount dari harga member (bukan promo)
	Subtotal          int64           `json:"subtotal"`            // setelah promo
	MemberDiscount    int64           `json:"member_discount"`
	VatBase           int64           `json:"vat_base"`
	VatRateBP         int64           `json:"vat_rate_bp"`
	VatAmount         int64           `json:"vat_amount"`
	VatLabel          string          `json:"vat_label"`
	Total             int64           `json:"total"`         // termasuk PPN
	CashRounding      int64           `json:"cash_rounding"` // pembulatan bila dibayar tunai (SA 13 A)
	CashTotal         int64           `json:"cash_total"`    // total + pembulatan
	ItemCount         int64           `json:"item_count"`
	MemberHint        *MemberHint     `json:"member_hint"`
}

// TierBenefit menulis manfaat tingkat dalam kalimat ("diskon 2%", "diskon Rp5.000").
func TierBenefit(t Tier) string {
	if t.Kind == "percent" {
		if t.Value%100 == 0 {
			return fmt.Sprintf("diskon %d%%", t.Value/100)
		}
		return fmt.Sprintf("diskon %d,%02d%%", t.Value/100, t.Value%100)
	}
	return "diskon " + Rupiah(t.Value)
}

// Rupiah memformat angka: Rp12.500.
func Rupiah(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	out := ""
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out += "."
		}
		out += string(c)
	}
	if neg {
		return "-Rp" + out
	}
	return "Rp" + out
}

// Price menghitung keranjang. member = true jika member dipilih.
func Price(cat *Catalog, raw []CartLine, member bool) (*PricedCart, error) {
	// 1. Gabung baris dengan satuan sama, urutan scan dipertahankan.
	// Barang harga diisi kasir tidak pernah digabung (tiap baris punya total sendiri).
	idx := map[int64]int{}
	var lines []PricedLine
	for _, rl := range raw {
		u := cat.Units[rl.UnitID]
		if u == nil || !u.Active {
			return nil, Bad("Barang tidak ditemukan atau sudah tidak dijual")
		}
		if u.Open {
			if u.Price <= 0 {
				return nil, Bad("Harga %s belum diatur. Panggil Supervisi.", u.Name)
			}
			if (rl.OpenTotal > 0) == (rl.OpenBaseQty > 0) {
				return nil, Bad("Isi total harga atau jumlah %s", u.Name)
			}
			var base, gross int64
			input := "total"
			if rl.OpenTotal > 0 {
				gross = rl.OpenTotal
				base = roundDiv(rl.OpenTotal*u.Factor, u.Price)
			} else {
				input = "qty"
				base = rl.OpenBaseQty
				gross = roundDiv(rl.OpenBaseQty*u.Price, u.Factor)
			}
			if base < 1 || gross < 1 {
				return nil, Bad("Jumlah terlalu kecil")
			}
			lines = append(lines, PricedLine{
				UnitID: u.UnitID, ProductID: u.ProductID, Name: u.Name, UnitName: u.UnitName, SaleUnitName: u.UnitName,
				Factor: 1, IsBase: u.IsBase, Qty: base, UnitPrice: u.Price, OpenPrice: true, PricePer: u.Factor,
				OpenTotal: gross, OpenInput: input, TrackStock: u.TrackStock, Kind: u.Kind, Rule: "normal", Badges: []string{},
			})
			continue
		}
		if rl.Qty <= 0 {
			return nil, Bad("Jumlah barang harus lebih dari 0")
		}
		if u.Price <= 0 {
			return nil, Bad("Harga %s belum diatur. Panggil Supervisi.", u.Name)
		}
		if i, ok := idx[rl.UnitID]; ok {
			lines[i].Qty += rl.Qty
			continue
		}
		idx[rl.UnitID] = len(lines)
		lines = append(lines, PricedLine{
			UnitID: u.UnitID, ProductID: u.ProductID, Name: u.Name, UnitName: u.UnitName,
			Factor: u.Factor, IsBase: u.IsBase, Qty: rl.Qty, UnitPrice: u.Price,
			TrackStock: u.TrackStock, Kind: u.Kind, Rule: "normal", Badges: []string{},
		})
	}
	for i := range lines {
		l := &lines[i]
		l.LineNo = i + 1
		l.BaseQty = l.Qty * l.Factor
		l.Gross = l.Qty * l.UnitPrice
		if l.OpenPrice {
			l.Gross = l.OpenTotal
		}
	}

	out := &PricedCart{Bundles: []AppliedBundle{}}

	// 2. Paket bundle: urut hemat per set terbesar.
	avail := map[int64]int64{}
	lineOf := map[int64]int{}
	for i, l := range lines {
		if !l.OpenPrice {
			avail[l.UnitID] = l.Qty
			lineOf[l.UnitID] = i
		}
	}
	type cand struct {
		b      Bundle
		normal int64
	}
	var cands []cand
	for _, b := range cat.Bundles {
		normal := int64(0)
		ok := len(b.Items) > 0
		for _, it := range b.Items {
			u := cat.Units[it.UnitID]
			if u == nil || !u.Active || u.Open {
				ok = false
				break
			}
			normal += u.Price * it.Qty
		}
		if ok && normal > b.Price {
			cands = append(cands, cand{b, normal})
		}
	}
	sort.SliceStable(cands, func(i, j int) bool {
		si, sj := cands[i].normal-cands[i].b.Price, cands[j].normal-cands[j].b.Price
		if si != sj {
			return si > sj
		}
		return cands[i].b.ID < cands[j].b.ID
	})
	for _, c := range cands {
		sets := int64(-1)
		for _, it := range c.b.Items {
			s := avail[it.UnitID] / it.Qty
			if sets < 0 || s < sets {
				sets = s
			}
		}
		if sets <= 0 {
			continue
		}
		disc := sets * (c.normal - c.b.Price)
		// Alokasi potongan sebanding harga normal, sisa ke baris terakhir.
		allocated := int64(0)
		for n, it := range c.b.Items {
			avail[it.UnitID] -= sets * it.Qty
			l := &lines[lineOf[it.UnitID]]
			part := disc * (cat.Units[it.UnitID].Price * it.Qty) / c.normal
			if n == len(c.b.Items)-1 {
				part = disc - allocated
			}
			allocated += part
			l.PromoDiscount += part
			l.BundleDiscount += part
			l.BundleQty += sets * it.Qty
			id := c.b.ID
			l.BundleID = &id
			l.BundleSets += sets
		}
		out.Bundles = append(out.Bundles, AppliedBundle{BundleID: c.b.ID, Name: c.b.Name, Sets: sets, Discount: disc})
	}

	// 3. Harga baris sisa: pilih kandidat termurah.
	for i := range lines {
		l := &lines[i]
		if l.BundleQty > 0 {
			l.Badges = append(l.Badges, "PAKET")
		}
		if l.OpenPrice {
			l.Badges = append(l.Badges, "HARGA DIISI")
			continue
		}
		r := l.Qty - l.BundleQty
		if r <= 0 {
			continue
		}
		p := l.UnitPrice
		best := r * p
		rule, badge, promoID, free := "normal", "", int64(0), int64(0)
		try := func(total int64, ru, ba string, pid, fr int64) {
			if total < best {
				best, rule, badge, promoID, free = total, ru, ba, pid, fr
			}
		}
		promos := cat.Promos[l.UnitID]
		for _, pr := range promos {
			if pr.Type != "period" {
				continue
			}
			if pr.Price != nil {
				try(r**pr.Price, "period", "PROMO", pr.ID, 0)
			} else {
				np := p - pr.Discount
				if np < 0 {
					np = 0
				}
				try(r*np, "period", "PROMO", pr.ID, 0)
			}
		}
		var ws *Promo
		for k := range promos {
			pr := promos[k]
			if pr.Type == "wholesale" && pr.Price != nil && pr.MinQty <= r && (ws == nil || pr.MinQty > ws.MinQty) {
				ws = &promos[k]
			}
		}
		if ws != nil {
			try(r**ws.Price, "wholesale", "GROSIR", ws.ID, 0)
		}
		for _, pr := range promos {
			if pr.Type == "bxgy" && pr.BuyQty > 0 && pr.FreeQty > 0 {
				fr := (r / (pr.BuyQty + pr.FreeQty)) * pr.FreeQty
				try((r-fr)*p, "bxgy", fmt.Sprintf("BELI %d GRATIS %d", pr.BuyQty, pr.FreeQty), pr.ID, fr)
			}
		}
		if member {
			if u := cat.Units[l.UnitID]; u.MemberPrice != nil {
				try(r**u.MemberPrice, "member", "HARGA MEMBER", 0, 0)
			}
		}
		l.PromoDiscount += r*p - best
		l.Rule, l.PromoID, l.FreeQty = rule, promoID, free
		if rule == "bxgy" || rule == "normal" {
			for _, pr := range promos {
				if pr.Type == "bxgy" && pr.BuyQty > 0 && pr.FreeQty > 0 {
					l.PromoHint = bxgyHint(r, pr)
					break
				}
			}
		}
		if badge != "" {
			l.Badges = append(l.Badges, badge)
		}
	}

	// 4. Subtotal setelah promo.
	for i := range lines {
		l := &lines[i]
		l.Net = l.Gross - l.PromoDiscount
		out.GrossTotal += l.Gross
		out.PromoDiscount += l.PromoDiscount
		if l.OpenPrice {
			out.ItemCount++
		} else {
			out.ItemCount += l.Qty
		}
	}
	S := out.GrossTotal - out.PromoDiscount
	out.Subtotal = S

	// 5–6. Diskon tingkat member + info.
	if member {
		tiers := append([]Tier(nil), cat.Tiers...)
		sort.Slice(tiers, func(i, j int) bool { return tiers[i].MinTotal < tiers[j].MinTotal })
		var cur *Tier
		var next *Tier
		for k := range tiers {
			if tiers[k].MinTotal <= S {
				cur = &tiers[k]
			} else if next == nil {
				next = &tiers[k]
			}
		}
		if cur != nil {
			d := cur.Value
			if cur.Kind == "percent" {
				d = S * cur.Value / 10000
			}
			if d > S {
				d = S
			}
			out.MemberDiscount = d
			allocate(lines, d)
		}
		if next != nil {
			out.MemberHint = &MemberHint{NeedMore: next.MinTotal - S, NextMin: next.MinTotal, NextBenefit: TierBenefit(*next)}
		} else if cur != nil {
			out.MemberHint = &MemberHint{Current: TierBenefit(*cur)}
		}
		if out.MemberHint != nil && cur != nil {
			out.MemberHint.Current = TierBenefit(*cur)
		}
	}
	for i := range lines {
		lines[i].Net = lines[i].Gross - lines[i].PromoDiscount - lines[i].MemberDiscount
		if lines[i].Rule == "member" && lines[i].BundleID == nil {
			out.MemberPriceSaving += lines[i].PromoDiscount
		}
	}
	out.Total = S - out.MemberDiscount
	// 6. PPN dari total baris kena PPN setelah diskon member (SA 09 §2.2).
	out.VatLabel = cat.VatLabel
	for i := range lines {
		if u := cat.Units[lines[i].UnitID]; u != nil {
			lines[i].VatTaxable = u.VatTaxable
		}
	}
	if cat.VatRateBP > 0 {
		w := make([]int64, len(lines))
		for i := range lines {
			if lines[i].VatTaxable && lines[i].Net > 0 {
				lines[i].VatRateBP = cat.VatRateBP
				w[i] = lines[i].Net
				out.VatBase += lines[i].Net
			}
		}
		q, r := mulDiv(out.VatBase, cat.VatRateBP, 10000)
		if r*2 >= 10000 {
			q++
		}
		out.VatRateBP, out.VatAmount = cat.VatRateBP, q
		for i, v := range SplitProportional(q, w) {
			lines[i].VatAmount = v
		}
		out.Total += out.VatAmount
	}
	out.Lines = lines
	return out, nil
}

// allocate membagi diskon ke baris sebanding net (metode sisa terbesar).
func allocate(lines []PricedLine, d int64) {
	var base int64
	for _, l := range lines {
		base += l.Gross - l.PromoDiscount
	}
	if base <= 0 || d <= 0 {
		return
	}
	type rem struct {
		i int
		r int64
	}
	var rems []rem
	var given int64
	for i := range lines {
		n := lines[i].Gross - lines[i].PromoDiscount
		part := d * n / base
		lines[i].MemberDiscount = part
		given += part
		rems = append(rems, rem{i, (d * n) % base})
	}
	sort.SliceStable(rems, func(a, b int) bool { return rems[a].r > rems[b].r })
	for k := 0; given < d; k++ {
		lines[rems[k%len(rems)].i].MemberDiscount++
		given++
	}
}

// roundDiv membagi bilangan positif dengan pembulatan setengah ke atas.
func roundDiv(a, b int64) int64 {
	if b <= 0 {
		return 0
	}
	return (a*2 + b) / (b * 2)
}
