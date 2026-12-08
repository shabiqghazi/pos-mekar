"""Membuat semua turunan logo dari assets/logo/logo-asli.png.

Jalankan dari folder proyek:  python assets/logo/buat-ikon.py   (butuh Pillow)
Hasil:
  assets/logo/logo.png                 logo transparan persegi 1024 px (sumber turunan)
  web/shared/brand/logo.png            256 px, dipakai di layar kasir & admin
  web/shared/brand/favicon.ico         16/32/48 px, ikon tab browser
  web/shared/brand/icon-192.png        192 px, ikon pintasan / layar beranda
  cmd/posmekar/posmekar.ico            16..256 px, ikon file .exe & jendela status
  (salin juga ke cmd/posmekar-printer/posmekar-printer.ico)
"""
from PIL import Image

SRC = 'assets/logo/logo-asli.png'


def square(pad):
    im = Image.open(SRC).convert('RGBA')
    # Bersihkan bayangan alpha tipis di luar bentuk bunga.
    a = im.getchannel('A').point(lambda v: 0 if v <= 24 else v)
    im.putalpha(a)
    box = a.point(lambda v: 255 if v > 60 else 0).getbbox()
    im = im.crop(box)
    side = int(max(im.size) * (1 + 2 * pad))
    out = Image.new('RGBA', (side, side), (0, 0, 0, 0))
    out.paste(im, ((side - im.width) // 2, (side - im.height) // 2), im)
    return out


big = square(0.06).resize((1024, 1024), Image.LANCZOS)
big.save('assets/logo/logo.png', optimize=True)
big.resize((256, 256), Image.LANCZOS).save('web/shared/brand/logo.png', optimize=True)
big.resize((192, 192), Image.LANCZOS).save('web/shared/brand/icon-192.png', optimize=True)

# Ukuran kecil: hampir tanpa tepi supaya bunga tetap terbaca di 16 px.
tight = square(0.02).resize((1024, 1024), Image.LANCZOS)
tight.save('web/shared/brand/favicon.ico', sizes=[(16, 16), (32, 32), (48, 48)])
tight.save('cmd/posmekar/posmekar.ico',
           sizes=[(16, 16), (20, 20), (24, 24), (32, 32), (40, 40), (48, 48), (64, 64), (128, 128), (256, 256)],
           bitmap_format='bmp')  # BMP: paling aman untuk Windows 7
import shutil
shutil.copy('cmd/posmekar/posmekar.ico', 'cmd/posmekar-printer/posmekar-printer.ico')
print('selesai')
