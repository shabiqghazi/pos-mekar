package report

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/go-pdf/fpdf"
	"github.com/xuri/excelize/v2"
)

// XLSX menulis laporan sebagai file Excel: judul, periode, kartu ringkas,
// lalu tiap tabel dengan header tebal (tabel pertama dibekukan) dan baris total.
func (r *Report) XLSX() ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := "Laporan"
	_ = f.SetSheetName("Sheet1", sheet)
	numFmt := "#,##0"
	pctFmt := "0.0\"%\""
	stTitle, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 14}})
	stBold, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	stHead, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"E8EEF5"}},
		Border: []excelize.Border{{Type: "bottom", Color: "999999", Style: 1}}, Alignment: &excelize.Alignment{WrapText: true, Vertical: "center"}})
	stNum, _ := f.NewStyle(&excelize.Style{CustomNumFmt: &numFmt})
	stNumBold, _ := f.NewStyle(&excelize.Style{CustomNumFmt: &numFmt, Font: &excelize.Font{Bold: true}})
	stPct, _ := f.NewStyle(&excelize.Style{CustomNumFmt: &pctFmt})
	// Laporan keuangan (gaya MYOB/Accurate): angka minus dalam kurung, nol sebagai "-".
	acctFmt := "#,##0;(#,##0);\"-\""
	stAcct, _ := f.NewStyle(&excelize.Style{CustomNumFmt: &acctFmt})
	stAcctBold, _ := f.NewStyle(&excelize.Style{CustomNumFmt: &acctFmt, Font: &excelize.Font{Bold: true}, Border: []excelize.Border{{Type: "top", Color: "000000", Style: 1}}})
	acct := false
	stPctBold, _ := f.NewStyle(&excelize.Style{CustomNumFmt: &pctFmt, Font: &excelize.Font{Bold: true}})

	widths := map[int]int{}
	note := func(col, n int) {
		if n > widths[col] {
			widths[col] = n
		}
	}
	cell := func(col, row int) string { c, _ := excelize.CoordinatesToCellName(col, row); return c }
	setVal := func(col, row int, v any, kind string, bold bool) {
		c := cell(col, row)
		switch kind {
		case Money, Int:
			if n, ok := toInt(v); ok {
				_ = f.SetCellValue(sheet, c, n)
				if acct && bold {
					_ = f.SetCellStyle(sheet, c, c, stAcctBold)
				} else if acct {
					_ = f.SetCellStyle(sheet, c, c, stAcct)
				} else if bold {
					_ = f.SetCellStyle(sheet, c, c, stNumBold)
				} else {
					_ = f.SetCellStyle(sheet, c, c, stNum)
				}
				note(col, len(Thousands(n))+2)
				return
			}
		case Pct:
			if x, ok := toFloat(v); ok {
				_ = f.SetCellValue(sheet, c, x)
				if bold {
					_ = f.SetCellStyle(sheet, c, c, stPctBold)
				} else {
					_ = f.SetCellStyle(sheet, c, c, stPct)
				}
				note(col, 8)
				return
			}
		}
		s := fmt.Sprint(valueOrEmpty(v))
		_ = f.SetCellValue(sheet, c, s)
		if bold {
			_ = f.SetCellStyle(sheet, c, c, stBold)
		}
		note(col, utf8.RuneCountInString(s)+1)
	}

	row := 1
	_ = f.SetCellValue(sheet, cell(1, row), r.Title+" — "+r.Store)
	_ = f.SetCellStyle(sheet, cell(1, row), cell(1, row), stTitle)
	row++
	_ = f.SetCellValue(sheet, cell(1, row), "Periode: "+r.Period)
	row++
	if ft := r.filterText(); ft != "" {
		_ = f.SetCellValue(sheet, cell(1, row), "Filter: "+ft)
		row++
	}
	_ = f.SetCellValue(sheet, cell(1, row), "Dicetak: "+r.Generated)
	row += 2
	for _, c := range r.Cards {
		_ = f.SetCellValue(sheet, cell(1, row), c.Label)
		setVal(2, row, c.Value, c.Kind, true)
		if c.Note != "" {
			_ = f.SetCellValue(sheet, cell(3, row), c.Note)
		}
		row++
	}
	row++
	for ti, t := range r.Tables {
		if t.Title != "" {
			_ = f.SetCellValue(sheet, cell(1, row), t.Title)
			_ = f.SetCellStyle(sheet, cell(1, row), cell(1, row), stBold)
			row++
		}
		for ci, c := range t.Columns {
			_ = f.SetCellValue(sheet, cell(ci+1, row), c.Label)
			note(ci+1, min(utf8.RuneCountInString(c.Label)+2, 18))
		}
		_ = f.SetCellStyle(sheet, cell(1, row), cell(len(t.Columns), row), stHead)
		if ti == 0 {
			_ = f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: row, TopLeftCell: cell(1, row+1), ActivePane: "bottomLeft"})
		}
		row++
		acct = t.Style == Statement
		for _, rr := range t.Rows {
			st := str(rr["_s"])
			bold := st == RowHead || st == RowSub || st == RowGrand
			for ci, c := range t.Columns {
				v := rr[c.Key]
				if st == RowAcct && c.Key == "name" && t.Style == Statement {
					v = "    " + str(v)
				}
				setVal(ci+1, row, v, c.Kind, bold)
			}
			row++
		}
		acct = false
		if t.Total != nil {
			for ci, c := range t.Columns {
				if v, ok := t.Total[c.Key]; ok {
					setVal(ci+1, row, v, c.Kind, true)
				}
			}
			row++
		}
		row++
	}
	for _, n := range r.Notes {
		_ = f.SetCellValue(sheet, cell(1, row), n)
		row++
	}
	// Grafik: data di dua kolom, grafik batang bawaan Excel di sampingnya; jika gagal dibuat, tabel saja.
	for _, ch := range r.Charts {
		row++
		_ = f.SetCellValue(sheet, cell(1, row), ch.Title)
		_ = f.SetCellStyle(sheet, cell(1, row), cell(1, row), stBold)
		row++
		first := row
		for i, l := range ch.Labels {
			_ = f.SetCellValue(sheet, cell(1, row), l)
			if len(ch.Series) > 0 && i < len(ch.Series[0].Values) {
				_ = f.SetCellValue(sheet, cell(2, row), ch.Series[0].Values[i])
			}
			row++
		}
		if len(ch.Labels) > 0 && len(ch.Series) > 0 {
			q := "'" + sheet + "'!"
			_ = f.AddChart(sheet, cell(4, first), &excelize.Chart{Type: excelize.Col,
				Series:    []excelize.ChartSeries{{Name: ch.Series[0].Name, Categories: q + "$A$" + fmt.Sprint(first) + ":$A$" + fmt.Sprint(row-1), Values: q + "$B$" + fmt.Sprint(first) + ":$B$" + fmt.Sprint(row-1)}},
				Title:     []excelize.RichTextRun{{Text: ch.Title}},
				Dimension: excelize.ChartDimension{Width: 640, Height: 300}})
			if row-first < 16 {
				row = first + 16
			}
		}
	}
	for col, w := range widths {
		if w > 50 {
			w = 50
		}
		if w < 8 {
			w = 8
		}
		name, _ := excelize.ColumnNumberToName(col)
		_ = f.SetColWidth(sheet, name, name, float64(w))
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// PDF menulis laporan A4 (landscape bila kolom > 6) dengan kop nama toko,
// judul, periode, tanggal cetak, dan nomor halaman.
func (r *Report) PDF() ([]byte, error) {
	maxCols := 0
	for _, t := range r.Tables {
		if len(t.Columns) > maxCols {
			maxCols = len(t.Columns)
		}
	}
	orient := "P"
	if maxCols > 6 {
		orient = "L"
	}
	pdf := fpdf.New(orient, "mm", "A4", "")
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	clean := func(s string) string {
		s = strings.NewReplacer("—", "-", "–", "-", "×", "x", "−", "-").Replace(s)
		return tr(s)
	}
	pdf.SetMargins(10, 10, 10)
	pdf.SetAutoPageBreak(true, 14)
	pdf.AliasNbPages("{nb}")
	pdf.SetFooterFunc(func() {
		pdf.SetY(-10)
		pdf.SetFont("Helvetica", "", 8)
		pdf.CellFormat(0, 5, clean(r.Store+" - "+r.Title+" - "+r.Period), "", 0, "L", false, 0, "")
		pdf.CellFormat(0, 5, fmt.Sprintf("Halaman %d/{nb}", pdf.PageNo()), "", 0, "R", false, 0, "")
	})
	pdf.AddPage()
	pageW, _ := pdf.GetPageSize()
	usable := pageW - 20

	pdf.SetFont("Helvetica", "B", 13)
	pdf.CellFormat(0, 7, clean(r.Store), "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "B", 11)
	pdf.CellFormat(0, 6, clean(r.Title), "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(0, 5, clean("Periode: "+r.Period+"    Dicetak: "+r.Generated), "", 1, "L", false, 0, "")
	if ft := r.filterText(); ft != "" {
		pdf.CellFormat(0, 5, clean("Filter: "+ft), "", 1, "L", false, 0, "")
	}
	pdf.Ln(2)

	// Kartu ringkas: dua kolom label-nilai.
	if len(r.Cards) > 0 {
		cw := usable / 4
		for i, c := range r.Cards {
			if i > 0 && i%4 == 0 {
				pdf.Ln(12)
			}
			x, y := pdf.GetXY()
			pdf.SetFillColor(240, 243, 247)
			pdf.Rect(x, y, cw-2, 11, "F")
			pdf.SetFont("Helvetica", "", 7.5)
			pdf.CellFormat(cw-2, 4.5, clean(c.Label), "", 2, "L", false, 0, "")
			pdf.SetFont("Helvetica", "B", 10)
			v := FormatValue(c.Value, c.Kind)
			if c.Kind == Money {
				v = "Rp" + v
			}
			if c.Note != "" {
				v += "  (" + c.Note + ")"
			}
			pdf.CellFormat(cw-2, 6, clean(v), "", 0, "L", false, 0, "")
			pdf.SetXY(x+cw, y)
		}
		pdf.Ln(14)
	}

	for _, t := range r.Tables {
		tooLong := len(t.Rows) > 20000
		if tooLong {
			t.Rows = t.Rows[:20000:20000]
		}
		if t.Title != "" {
			pdf.SetFont("Helvetica", "B", 10)
			pdf.CellFormat(0, 6, clean(t.Title), "", 1, "L", false, 0, "")
		}
		// Lebar kolom sebanding panjang isi.
		pdf.SetFont("Helvetica", "", 8)
		want := make([]float64, len(t.Columns))
		for i, c := range t.Columns {
			want[i] = pdf.GetStringWidth(clean(c.Label))*0.7 + 3
			for _, rr := range append(t.Rows, t.Total) {
				if rr == nil {
					continue
				}
				w := pdf.GetStringWidth(clean(FormatValue(rr[c.Key], c.Kind))) + 3
				if w > want[i] {
					want[i] = w
				}
			}
			if want[i] > 70 {
				want[i] = 70
			}
		}
		var sum float64
		for _, w := range want {
			sum += w
		}
		widths := make([]float64, len(want))
		for i, w := range want {
			widths[i] = w * usable / sum
		}
		header := func() {
			pdf.SetFont("Helvetica", "B", 7.5)
			pdf.SetFillColor(232, 238, 245)
			for i, c := range t.Columns {
				align := "L"
				if c.Kind != Text {
					align = "R"
				}
				pdf.CellFormat(widths[i], 6, fit(pdf, clean(c.Label), widths[i]), "B", 0, align, true, 0, "")
			}
			pdf.Ln(-1)
		}
		header()
		_, pageH := pdf.GetPageSize()
		line := func(rr map[string]any, bold bool) {
			if pdf.GetY()+5 > pageH-14 {
				pdf.AddPage()
				header()
			}
			style := ""
			border := ""
			if bold {
				style = "B"
				border = "T"
			}
			pdf.SetFont("Helvetica", style, 8)
			for i, c := range t.Columns {
				align := "L"
				if c.Kind != Text {
					align = "R"
				}
				v, ok := rr[c.Key]
				s := ""
				if ok && t.Style == Statement && c.Kind == Money {
					s = AcctValue(v)
				} else if ok {
					s = clean(FormatValue(v, c.Kind))
				}
				pdf.CellFormat(widths[i], 5, fit(pdf, s, widths[i]), border, 0, align, false, 0, "")
			}
			pdf.Ln(-1)
		}
		for _, rr := range t.Rows {
			switch st := str(rr["_s"]); {
			case st == RowSub || st == RowGrand:
				line(rr, true)
			case st == RowHead:
				pdf.SetFont("Helvetica", "B", 8)
				if pdf.GetY()+5 > pageH-14 {
					pdf.AddPage()
					header()
				}
				pdf.CellFormat(0, 5, clean(str(rr["name"])), "", 1, "L", false, 0, "")
			case st == RowSpace:
				pdf.Ln(2)
			case st == RowAcct && t.Style == Statement:
				a := map[string]any{}
				for k, v := range rr {
					a[k] = v
				}
				a["name"] = "    " + str(rr["name"])
				line(a, false)
			default:
				line(rr, false)
			}
		}
		if len(t.Rows) == 0 {
			pdf.SetFont("Helvetica", "I", 8)
			pdf.CellFormat(0, 6, "Tidak ada data.", "", 1, "L", false, 0, "")
		}
		if t.Total != nil {
			line(t.Total, true)
		}
		if tooLong {
			pdf.SetFont("Helvetica", "I", 8)
			pdf.CellFormat(0, 6, "Terlalu panjang untuk PDF (20.000 baris pertama). Gunakan Excel untuk data lengkap.", "", 1, "L", false, 0, "")
		}
		pdf.Ln(4)
	}
	for _, ch := range r.Charts {
		if len(ch.Series) == 0 || len(ch.Labels) == 0 {
			continue
		}
		_, pageH := pdf.GetPageSize()
		if pdf.GetY()+70 > pageH-14 {
			pdf.AddPage()
		}
		pdf.SetFont("Helvetica", "B", 10)
		pdf.CellFormat(0, 6, clean(ch.Title), "", 1, "L", false, 0, "")
		vals := ch.Series[0].Values
		var max int64 = 1
		for _, v := range vals {
			if v > max {
				max = v
			}
		}
		x0, y0 := 10.0, pdf.GetY()+2
		const h = 50.0
		slot := usable / float64(len(ch.Labels))
		bw := slot * 0.7
		pdf.SetFillColor(194, 65, 12)
		pdf.SetFont("Helvetica", "", 7)
		for i, l := range ch.Labels {
			bh := h * float64(vals[i]) / float64(max)
			x := x0 + float64(i)*slot + (slot-bw)/2
			if bh > 0 {
				pdf.Rect(x, y0+h-bh, bw, bh, "F")
			}
			pdf.SetXY(x0+float64(i)*slot, y0+h-bh-4)
			pdf.CellFormat(slot, 4, Thousands(vals[i]), "", 0, "C", false, 0, "")
			pdf.SetXY(x0+float64(i)*slot, y0+h+1)
			pdf.CellFormat(slot, 4, clean(l), "", 0, "C", false, 0, "")
		}
		pdf.SetY(y0 + h + 8)
	}
	if len(r.Notes) > 0 {
		pdf.SetFont("Helvetica", "I", 8)
		for _, n := range r.Notes {
			pdf.MultiCell(0, 4.5, clean("* "+n), "", "L", false)
		}
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// fit memotong teks agar muat di lebar sel.
func fit(pdf *fpdf.Fpdf, s string, w float64) string {
	if pdf.GetStringWidth(s) <= w-1.5 {
		return s
	}
	for len(s) > 1 && pdf.GetStringWidth(s+"..") > w-1.5 {
		s = s[:len(s)-1]
	}
	return s + ".."
}

// filterText menulis filter aktif berurutan, mis. "Kategori: Mi instan; Pencarian: sabun".
func (r *Report) filterText() string {
	keys := make([]string, 0, len(r.Filters))
	for k := range r.Filters {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+": "+r.Filters[k])
	}
	return strings.Join(parts, "; ")
}
