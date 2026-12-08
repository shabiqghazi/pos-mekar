package httpapi

// Rincian transaksi dan cetak ulang (docs/02-system/12 §2–§5).

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-pdf/fpdf"

	"posmekar/internal/domain"
	"posmekar/internal/escpos"
)

// saleDetailFull: saleDetail ditambah kasir, meja, member, lencana barang, batal,
// retur beserta barangnya, tautan tukar barang, dan riwayat cetak ulang.
func (s *Server) saleDetailFull(r *http.Request, id int64) (map[string]any, error) {
	d, err := s.saleDetail(r, id)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	if x, err := queryMap(ctx, s.DB, `SELECT u.full_name AS cashier, st.name AS station, s.reprint_count, s.user_id, s.cash_rounding,
		COALESCE(m.phone, '') AS member_phone FROM sales s JOIN users u ON u.id = s.user_id JOIN stations st ON st.id = s.station_id
		LEFT JOIN members m ON m.id = s.member_id WHERE s.id = ?`, id); err == nil {
		for k, v := range x {
			d[k] = v
		}
	}
	if dn := domain.SaleDonation(ctx, s.DB, "sales", id); dn > 0 {
		d["donation"] = dn
	}
	var memberSaving int64
	if items, ok := d["items"].([]map[string]any); ok {
		for _, it := range items {
			badges := []string{}
			if raw, _ := it["pricing_note"].(string); raw != "" {
				var n struct {
					Badges []string `json:"badges"`
					Rule   string   `json:"rule"`
				}
				if json.Unmarshal([]byte(raw), &n) == nil {
					badges = append(badges, n.Badges...)
					if n.Rule == "member" {
						if v, _ := it["promo_discount"].(int64); v > 0 {
							memberSaving += v
						}
					}
				}
			}
			if len(badges) == 0 {
				if v, _ := it["promo_discount"].(int64); v > 0 {
					badges = append(badges, "PROMO")
				}
			}
			if v, _ := it["member_discount"].(int64); v > 0 {
				badges = append(badges, "DISKON MEMBER")
			}
			it["badges"] = badges
		}
	}
	d["member_price_saving"] = memberSaving
	// bundle_id tidak ada di saleDetail; ambil terpisah.
	if rows, err := queryMaps(ctx, s.DB, `SELECT si.id, b.name FROM sale_items si JOIN bundles b ON b.id = si.bundle_id WHERE si.sale_id = ?`, id); err == nil && len(rows) > 0 {
		names := map[int64]string{}
		for _, x := range rows {
			names[x["id"].(int64)], _ = x["name"].(string)
		}
		if items, ok := d["items"].([]map[string]any); ok {
			for _, it := range items {
				if n := names[it["id"].(int64)]; n != "" {
					b, _ := it["badges"].([]string)
					it["badges"] = append(b, "PAKET "+n)
				}
			}
		}
	}
	if st, _ := d["status"].(string); st == "void" {
		v, _ := queryMap(ctx, s.DB, `SELECT s.void_reason AS reason, COALESCE(u.full_name, '') AS by, s.voided_at AS at FROM sales s LEFT JOIN users u ON u.id = s.voided_by WHERE s.id = ?`, id)
		d["void"] = v
	} else {
		d["void"] = nil
	}
	rets, _ := queryMaps(ctx, s.DB, `SELECT r.id, r.number, r.created_at, COALESCE(u.full_name, '') AS by, r.reason, r.settlement, r.total, r.cash_out, r.cash_rounding,
		es.id AS exchange_sale_id, es.number AS exchange_number FROM customer_returns r LEFT JOIN users u ON u.id = r.user_id
		LEFT JOIN sales es ON es.id = r.exchange_sale_id WHERE r.sale_id = ? ORDER BY r.id`, id)
	for _, rt := range rets {
		its, _ := queryMaps(ctx, s.DB, `SELECT si.name, i.qty, i.amount, i.condition FROM customer_return_items i JOIN sale_items si ON si.id = i.sale_item_id WHERE i.return_id = ? ORDER BY i.id`, rt["id"])
		rt["items"] = its
		if rt["exchange_sale_id"] != nil {
			rt["exchange_sale"] = map[string]any{"id": rt["exchange_sale_id"], "number": rt["exchange_number"]}
		} else {
			rt["exchange_sale"] = nil
		}
		delete(rt, "exchange_sale_id")
		delete(rt, "exchange_number")
	}
	if rets == nil {
		rets = []map[string]any{}
	}
	d["returns"] = rets
	if src, err := queryMap(ctx, s.DB, `SELECT r.number AS number, s.id AS sale_id, s.number AS sale_number FROM customer_returns r JOIN sales s ON s.id = r.sale_id
		WHERE r.id = (SELECT source_return_id FROM sales WHERE id = ?)`, id); err == nil {
		d["source_return"] = src
	} else {
		d["source_return"] = nil
	}
	rp, _ := queryMaps(ctx, s.DB, `SELECT a.at, COALESCE(u.full_name, '') AS by, CASE WHEN a.station_id IS NULL THEN 'admin' ELSE 'kasir' END AS app
		FROM audit_log a LEFT JOIN users u ON u.id = a.user_id WHERE a.entity = 'sales' AND a.entity_id = ? AND a.action = 'sale.reprint' ORDER BY a.id DESC LIMIT 50`, id)
	if rp == nil {
		rp = []map[string]any{}
	}
	d["reprints"] = rp
	return d, nil
}

// adminSaleReceipt: JSON struk untuk printer helper; reprint=1 mencatat cetak ulang.
func (s *Server) adminSaleReceipt(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	reprint := r.URL.Query().Get("reprint") == "1"
	if reprint {
		s.logReprint(r, id)
	}
	rc, err := domain.SaleReceipt(r.Context(), s.DB, id, reprint)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, rc)
}

func (s *Server) logReprint(r *http.Request, id int64) {
	sess := sessionOf(r)
	_, _ = s.DB.ExecContext(r.Context(), `UPDATE sales SET reprint_count = reprint_count + 1 WHERE id = ?`, id)
	_ = domain.Audit(r.Context(), s.DB, sess.UserID, sess.StationID, "sale.reprint", "sales", id, map[string]any{"app": sess.App})
}

// adminSaleReceiptPDF: struk bertanda CETAK ULANG sebagai PDF selebar kertas 58/80 mm.
func (s *Server) adminSaleReceiptPDF(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	rc, err := domain.SaleReceipt(r.Context(), s.DB, id, true)
	if err != nil {
		fail(w, err)
		return
	}
	paper := qInt(r, "paper", 0)
	if paper != 58 && paper != 80 {
		paper = 58
		var p int
		if s.DB.QueryRowContext(r.Context(), `SELECT paper_mm FROM stations WHERE active = 1 ORDER BY id LIMIT 1`).Scan(&p) == nil && (p == 58 || p == 80) {
			paper = p
		}
	}
	s.logReprint(r, id)
	data, err := receiptPDF(rc, paper)
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="Struk-`+rc.Number+`.pdf"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func receiptPDF(rc *domain.Receipt, paper int) ([]byte, error) {
	text := escpos.PlainText(rc, paper)
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	cols := escpos.Columns(paper)
	const margin = 3.0
	usable := float64(paper) - 2*margin
	// Courier: lebar huruf = 0,6 × ukuran font.
	fontPt := usable / float64(cols) / 0.6 / 0.3528
	lh := fontPt * 0.3528 * 1.25
	h := float64(len(lines))*lh + 2*margin + 4
	pdf := fpdf.NewCustom(&fpdf.InitType{UnitStr: "mm", Size: fpdf.SizeType{Wd: float64(paper), Ht: h}})
	pdf.SetMargins(margin, margin, margin)
	pdf.SetAutoPageBreak(false, 0)
	pdf.AddPage()
	pdf.SetFont("Courier", "", fontPt)
	for _, l := range lines {
		pdf.CellFormat(usable, lh, l, "", 1, "L", false, 0, "")
	}
	var buf strings.Builder
	if err := pdf.Output(&writerAdapter{&buf}); err != nil {
		return nil, err
	}
	return []byte(buf.String()), nil
}

type writerAdapter struct{ b *strings.Builder }

func (w *writerAdapter) Write(p []byte) (int, error) { return w.b.Write(p) }
