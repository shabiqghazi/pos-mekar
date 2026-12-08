package escpos

import (
	"image"
)

// Raster mengubah gambar menjadi perintah GS v 0 (bitmap hitam-putih,
// dithering Floyd–Steinberg), dikecilkan bila lebih lebar dari maxDots.
func Raster(img image.Image, maxDots int) []byte {
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw == 0 || sh == 0 {
		return nil
	}
	dw, dh := sw, sh
	if dw > maxDots {
		dw = maxDots
		dh = sh * maxDots / sw
		if dh < 1 {
			dh = 1
		}
	}
	// Luminans 0..255 (putih = 255), transparan dianggap putih.
	lum := make([]float64, dw*dh)
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			r, g, bl, a := img.At(b.Min.X+x*sw/dw, b.Min.Y+y*sh/dh).RGBA()
			l := (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bl)) / 257
			af := float64(a) / 0xffff
			lum[y*dw+x] = l*af + 255*(1-af)
		}
	}
	widthBytes := (dw + 7) / 8
	data := make([]byte, widthBytes*dh)
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			i := y*dw + x
			old := lum[i]
			var nv float64
			if old < 128 {
				nv = 0
				data[y*widthBytes+x/8] |= 0x80 >> uint(x%8)
			} else {
				nv = 255
			}
			e := old - nv
			if x+1 < dw {
				lum[i+1] += e * 7 / 16
			}
			if y+1 < dh {
				if x > 0 {
					lum[i+dw-1] += e * 3 / 16
				}
				lum[i+dw] += e * 5 / 16
				if x+1 < dw {
					lum[i+dw+1] += e * 1 / 16
				}
			}
		}
	}
	out := []byte{0x1d, 0x76, 0x30, 0, byte(widthBytes), byte(widthBytes >> 8), byte(dh), byte(dh >> 8)}
	out = append(out, data...)
	return append(out, '\n')
}
