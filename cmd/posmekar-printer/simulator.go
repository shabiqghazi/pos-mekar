package main

// Simulator printer: printer virtual "Simulator (pratinjau)" untuk mencoba tanpa printer thermal.
// Data ESC/POS yang sama persis dengan yang dikirim ke printer asli diterjemahkan menjadi
// pratinjau struk di http://127.0.0.1:9123/preview dan disimpan sebagai .bin di folder print-out.

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const simName = "Simulator (pratinjau)"

type simJob struct {
	Seq   int
	Time  time.Time
	Doc   string
	Paper int
	HTML  string
	File  string
}

func isSimulator(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return n == strings.ToLower(simName) || n == "simulator"
}

// notRawPrinter: printer "dokumen" Windows yang tidak bisa menerima data RAW ESC/POS
// (hasilnya file PDF/XPS rusak), jadi ditolak dengan pesan yang jelas.
func notRawPrinter(name string) bool {
	n := strings.ToLower(name)
	for _, k := range []string{"pdf", "xps", "onenote", "fax", "document writer"} {
		if strings.Contains(n, k) {
			return true
		}
	}
	return false
}

func (h *helper) simulate(doc string, paper int, data []byte) error {
	if paper != 80 {
		paper = 58
	}
	dir := filepath.Join(h.dir, "print-out")
	file := ""
	if err := os.MkdirAll(dir, 0o755); err == nil {
		file = filepath.Join(dir, fmt.Sprintf("%s-%03d.bin", time.Now().Format("20060102-150405"), time.Now().Nanosecond()/1e6))
		_ = os.WriteFile(file, data, 0o644)
	}
	h.mu.Lock()
	h.simSeq++
	j := simJob{Seq: h.simSeq, Time: time.Now(), Doc: doc, Paper: paper, HTML: escposHTML(data, paper), File: file}
	h.jobs = append([]simJob{j}, h.jobs...)
	if len(h.jobs) > 20 {
		h.jobs = h.jobs[:20]
	}
	h.mu.Unlock()
	return nil
}

// escposHTML menerjemahkan perintah ESC/POS yang dipakai internal/escpos menjadi HTML.
func escposHTML(data []byte, paper int) string {
	cols, dots := 32, 384
	if paper == 80 {
		cols, dots = 48, 576
	}
	var out strings.Builder
	var line strings.Builder
	align, bold, size := "left", false, byte(0)
	lineAlign, lineHasText := "left", false
	style := func() (string, string) {
		cls := []string{}
		if bold {
			cls = append(cls, "b")
		}
		switch {
		case size&0x0f != 0 && size&0xf0 != 0:
			cls = append(cls, "big")
		case size&0x0f != 0:
			cls = append(cls, "tall")
		case size&0xf0 != 0:
			cls = append(cls, "wide")
		}
		return `<span class="` + strings.Join(cls, " ") + `">`, `</span>`
	}
	var run strings.Builder
	flushRun := func() {
		if run.Len() == 0 {
			return
		}
		o, c := style()
		line.WriteString(o + html.EscapeString(run.String()) + c)
		run.Reset()
	}
	endLine := func() {
		flushRun()
		cls := "l " + lineAlign
		if !lineHasText {
			out.WriteString(`<div class="l">&nbsp;</div>`)
		} else {
			out.WriteString(`<div class="` + cls + `">` + line.String() + `</div>`)
		}
		line.Reset()
		lineHasText = false
		lineAlign = align
	}
	for i := 0; i < len(data); i++ {
		b := data[i]
		switch {
		case b == 0x1b && i+1 < len(data):
			switch data[i+1] {
			case '@':
				flushRun()
				align, bold, size = "left", false, 0
				i++
			case 'a':
				if i+2 < len(data) {
					flushRun()
					align = map[byte]string{0: "left", 1: "center", 2: "right", '0': "left", '1': "center", '2': "right"}[data[i+2]]
					if !lineHasText {
						lineAlign = align
					}
				}
				i += 2
			case 'E':
				if i+2 < len(data) {
					flushRun()
					bold = data[i+2]&1 == 1
				}
				i += 2
			default:
				i += 2 // perintah ESC lain dengan 1 parameter: dilewati
			}
		case b == 0x1d && i+1 < len(data):
			switch data[i+1] {
			case '!':
				if i+2 < len(data) {
					flushRun()
					size = data[i+2]
				}
				i += 2
			case 'V':
				if lineHasText {
					endLine()
				}
				out.WriteString(`<div class="cut">✂ potong kertas</div>`)
				if i+2 < len(data) && (data[i+2] == 65 || data[i+2] == 66) {
					i += 3
				} else {
					i += 2
				}
			case 'v':
				// GS v 0 m xL xH yL yH d1..dk
				if i+7 < len(data) {
					wb := int(data[i+4]) | int(data[i+5])<<8
					hgt := int(data[i+6]) | int(data[i+7])<<8
					start, end := i+8, i+8+wb*hgt
					if end > len(data) {
						end = len(data)
					}
					if lineHasText {
						endLine()
					}
					out.WriteString(fmt.Sprintf(`<div class="l %s"><img src="data:image/png;base64,%s" style="width:%.2f%%"></div>`,
						align, rasterPNG(data[start:end], wb, hgt), float64(wb*8)*100/float64(dots)))
					i = end - 1
				} else {
					i = len(data)
				}
			default:
				i += 2
			}
		case b == '\n':
			endLine()
		case b == '\r':
		case b < 0x20:
		default:
			if !lineHasText {
				lineAlign = align
			}
			lineHasText = true
			if b < 0x80 {
				run.WriteByte(b)
			} else {
				run.WriteRune(rune(b))
			}
		}
	}
	if lineHasText {
		endLine()
	}
	return fmt.Sprintf(`<div class="paper" style="width:%dch">%s</div>`, cols, out.String())
}

func rasterPNG(bits []byte, wb, h int) string {
	img := image.NewGray(image.Rect(0, 0, wb*8, h))
	for y := 0; y < h; y++ {
		for x := 0; x < wb*8; x++ {
			k := y*wb + x/8
			on := k < len(bits) && bits[k]&(0x80>>(uint(x)%8)) != 0
			if on {
				img.SetGray(x, y, color.Gray{0})
			} else {
				img.SetGray(x, y, color.Gray{255})
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func (h *helper) previewSeq(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	n := h.simSeq
	h.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true, "seq": n})
}

func (h *helper) preview(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	jobs := append([]simJob(nil), h.jobs...)
	seq := h.simSeq
	h.mu.Unlock()
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="id"><head><meta charset="utf-8"><title>Simulator Printer POS Mekar</title>
<style>
body{margin:0;background:#e9ecef;font-family:Segoe UI,Arial,sans-serif;color:#1f2933}
header{background:#0f172a;color:#fff;padding:14px 24px}
header h1{margin:0;font-size:20px}header p{margin:4px 0 0;font-size:13px;color:#cbd5e1}
main{display:flex;flex-wrap:wrap;gap:28px;padding:24px;align-items:flex-start}
.job{display:flex;flex-direction:column;gap:6px}
.meta{font-size:12px;color:#52606d}.meta b{color:#1f2933}
.paper{background:#fff;padding:14px 10px;box-shadow:0 2px 8px rgba(0,0,0,.18);font-family:Consolas,"Courier New",monospace;font-size:14px;line-height:1.35;box-sizing:content-box}
.l{white-space:pre;overflow:hidden}.center{text-align:center}.right{text-align:right}
.b{font-weight:700}.tall{display:inline-block;transform:scaleY(2);margin:.35em 0}.big{font-size:2em}.wide{display:inline-block;transform:scaleX(2);transform-origin:left}
.l img{image-rendering:pixelated;display:inline-block}
.cut{border-top:2px dashed #9aa5b1;color:#9aa5b1;font:11px Segoe UI,Arial;text-align:center;margin-top:6px;padding-top:2px}
.empty{padding:40px;color:#52606d}
</style></head><body><header><h1>Simulator Printer POS Mekar</h1>
<p>Struk yang dicetak ke printer "` + simName + `" tampil di sini (terbaru di kiri). Halaman ini memperbarui sendiri. File asli ESC/POS disimpan di folder print-out.</p></header><main>`)
	if len(jobs) == 0 {
		b.WriteString(`<div class="empty">Belum ada struk. Cetak dari kasir (atau Cetak uji di Admin &gt; Meja kasir) dengan printer "` + simName + `".</div>`)
	}
	for _, j := range jobs {
		b.WriteString(fmt.Sprintf(`<div class="job"><div class="meta"><b>%s</b> · %s · %d mm · %s</div>%s</div>`,
			html.EscapeString(j.Doc), j.Time.Format("15:04:05"), j.Paper, html.EscapeString(filepath.Base(j.File)), j.HTML))
	}
	b.WriteString(fmt.Sprintf(`</main><script>var s=%d;setInterval(function(){fetch('/preview/seq').then(function(r){return r.json()}).then(function(d){if(d.seq!==s)location.reload()}).catch(function(){})},1500)</script></body></html>`, seq))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}
