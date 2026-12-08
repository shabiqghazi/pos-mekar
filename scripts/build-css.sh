#!/usr/bin/env bash
# Build web/shared/app.css dengan Tailwind CSS v3.4.19 CLI standalone, lalu tolak fitur CSS
# yang tidak didukung Chrome 109 (Windows 7). Lihat docs/02-system/10-frontend.md §2.
# Unduh CLI (sekali, jangan di-commit):
#   https://github.com/tailwindlabs/tailwindcss/releases/download/v3.4.19/tailwindcss-linux-x64
#   simpan sebagai tools/tailwindcss-v3.4.19 (chmod +x)
set -euo pipefail
cd "$(dirname "$0")/.."
TW=${TAILWIND:-tools/tailwindcss-v3.4.19}
# CLI tetap keluar 0 walau CSS salah, jadi cari kata "Error" di keluarannya.
out=$("$TW" -c web/tailwind.config.js -i web/styles/input.css -o web/shared/app.css --minify 2>&1) || { echo "$out"; exit 1; }
if grep -q "Error" <<<"$out"; then echo "$out"; echo "GAGAL: app.css tidak dibuat ulang"; exit 1; fi
bad=0
for pat in 'oklch(' 'color-mix(' '@property' '@starting-style' 'text-wrap' '@container' 'backdrop-filter' 'text-balance' 'text-pretty'; do
  if grep -qF "$pat" web/shared/app.css; then echo "TERLARANG di app.css: $pat"; bad=1; fi
done
size=$(wc -c < web/shared/app.css)
echo "app.css: $size byte"
if [ "$size" -gt 61440 ]; then echo "app.css lebih dari 60 KB"; bad=1; fi
exit $bad
