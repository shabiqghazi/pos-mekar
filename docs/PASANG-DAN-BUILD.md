# POS Mekar

Aplikasi kasir minimarket. Satu `posmekar.exe` di server toko menjalankan backend Go,
web app kasir, web app admin, dan database SQLite. Komputer kasir cukup membuka
Chrome ke alamat server dan menjalankan `posmekar-printer.exe` untuk printer struk.

Status: **Tahap 1 selesai dibangun** mengikuti `docs/01-business/` (final),
`docs/02-system/` (SA v1.3 final), dan `docs/03-design/` (desain v1.1, disetujui klien).

## Batasan platform

- Server dan kasir: Windows 7 ke atas, **32-bit maupun 64-bit**. Kedua .exe dibuild
  sebagai program 32-bit (windows/386) sehingga satu file jalan di keduanya.
- Driver SQLite dikunci di `modernc.org/sqlite v1.18.2`, versi terakhir yang mendukung
  Windows 32-bit. Build 32-bit ini membawa **SQLite 3.33.0** (build 64-bit/Linux membawa 3.39),
  jadi SQL tidak boleh memakai fitur setelah 3.33 seperti `RETURNING`, `->>`, `unixepoch()`,
  `STRICT`, atau `DROP COLUMN`. `go test ./internal/db` memeriksa ini.
- Build wajib **Go 1.20.x** (versi Go terakhir yang mendukung Windows 7).
  Semua dependency di `go.mod` sudah dikunci ke versi yang lolos build Go 1.20.
  Jangan `go get -u` tanpa cek ulang build Go 1.20 untuk windows/386.
- Web app: ES module biasa + Preact/htm (di `web/vendor`, tanpa bundler), target Chrome 109
  (Chrome terakhir di Windows 7). Satu-satunya build step adalah CSS Tailwind (lihat Build).
  Tidak memuat file dari internet.

## Pasang di toko

### Komputer server
1. Salin `dist\posmekar.exe` ke folder tetap, mis. `C:\POSMekar\`.
2. Jalankan. Jendela status menampilkan alamat kasir dan admin. Data tersimpan di
   `C:\POSMekar\data\` (`posmekar.db`, `backups\`, `posmekar.log`).
3. Server memakai port 80 (bila dipakai program lain, otomatis 8080). Izinkan port itu di Windows Firewall untuk jaringan lokal (Windows menanyakan saat pertama jalan).
4. Agar jalan otomatis: buat shortcut `posmekar.exe` di folder Startup (`shell:startup`).
5. Masuk admin di `http://localhost/admin/` (atau `:8080`, lihat jendela status) dengan **admin / admin**, lalu segera ganti kata sandi
   (tombol "Ganti kata sandi" di kanan atas). Buat akun kasir di menu Pengguna, atur meja kasir di
   menu Meja kasir, dan isi nama toko/logo di Pengaturan.

> Pernah menjalankan versi uji sebelumnya? Hapus `data\posmekar.db` uji lama sebelum memakai
> versi ini: struktur database tahap 1 diganti utuh (belum ada data toko).

### Komputer kasir
1. Pasang Google Chrome (Windows 7: Chrome 109).
2. Salin `dist\posmekar-printer.exe` ke mis. `C:\POSMekar\` dan buat shortcut di folder Startup.
   Program ini tanpa jendela; mendengarkan hanya di `127.0.0.1:9123` dan mencetak RAW (ESC/POS)
   ke printer Windows. Lognya di `posmekar-printer.log` di samping .exe.
3. Printer thermal USB dipasang seperti printer Windows biasa (driver "Generic / Text Only" atau
   driver pabrik). Nama printer diisi di admin → Meja kasir (kosong = printer bawaan Windows).
4. Opsional `posmekar-printer.ini` di samping .exe untuk membatasi alamat server yang boleh mencetak:
   ```
   origin=http://192.168.1.10
   ```
   Tanpa file ini, semua alamat jaringan lokal (192.168.x, 10.x, 172.16–31.x, localhost, dan nama komputer satu kata seperti `http://posmekar`) diizinkan.
5. Buka `http://<nama-komputer-server>/kasir/` (atau IP server; tambahkan `:8080` bila server memakai 8080) di Chrome, pilih meja kasir, masuk. Uji printer dari
   admin → Meja kasir → Cetak uji (buka admin di komputer kasir itu).

## Menjalankan (opsi)

```
posmekar.exe                 jendela status + server di port 80 (cadangan 8080)
posmekar.exe -demo           sama, plus data contoh jika database masih kosong
posmekar.exe -nogui          mode konsol (tanpa jendela)
posmekar.exe -port 9000 -data D:\posmekar-data
```

Mode `-demo` mengisi 16 barang contoh (termasuk barang harga diisi kasir "Sayur bayam",
barang timbang "Daging ayam" per kg, racikan "Kopi seduh Kapal Api" dengan bahannya, dan
"Koin permainan"), promo, paket, member, supplier, dan akun
`kasir1/kasir` serta `gudang/gudang`. Pakai hanya untuk mencoba.

## Jenis barang

- **Barang**: dijual dan punya stok (perilaku biasa).
- **Racikan** (mis. kopi seduh): tanpa stok sendiri. Bahan "per sajian" berkurang saat terjual;
  bahan "dibuka" (galon, gula) berkurang lewat menu **Buka bahan** di kasir/admin.
- **Koin permainan**: penjualan tidak mengurangi stok; pembelian koin dicatat sebagai biaya
  permainan; jumlah koin disesuaikan lewat **Stok → Koin permainan → Hitung koin**.

## Diskon nota dan PPN

- **Barang datang**: harga beli diketik sudah neto per barang; diskon nota (Rp/%) dan PPN (Rp sesuai nota)
  dibagi sebanding ke tiap barang, sehingga harga pokok = harga yang benar-benar dibayar.
- **Biaya lainnya** (ongkir, bongkar muat, maks 10 baris): "Ditagih supplier" menambah total tagihan/utang
  supplier; "Pihak lain" tidak. Semua biaya dibagi ke harga beli barang (setelah diskon dan PPN).
- **PPN penjualan**: nonaktif bawaan. Aktifkan di Admin › Pengaturan (tarif & label). Harga rak tetap
  sebelum PPN; centang "Kena PPN" per barang. Laporan PPN di menu Laporan › PPN.

## Mencoba cetak struk tanpa printer (simulator)

1. Tutup `posmekar-printer.exe` yang sedang berjalan (Task Manager), lalu jalankan
   `printer-simulator.bat` (sama dengan `posmekar-printer.exe -simulate`). Halaman
   pratinjau http://127.0.0.1:9123/preview terbuka otomatis.
2. Struk dari kasir tampil di halaman itu sesuai lebar kertas 58/80 mm, dan file ESC/POS
   aslinya disimpan di folder `print-out` di samping exe.
3. Tanpa mode simulator pun, printer "Simulator (pratinjau)" bisa dipilih di
   Admin > Meja kasir > Printer struk.

Printer PDF/XPS/OneNote/Fax ditolak dengan pesan jelas, karena tidak bisa menerima data struk
(RAW ESC/POS). Pilih printer thermal yang benar di Admin > Meja kasir.

## Nama toko dan logo

- Yang tampil besar di kasir, admin, judul tab, dan jendela status server adalah **nama toko**
  (Admin > Pengaturan > Nama toko), dengan tulisan kecil "powered by POS Mekar" di bawahnya.
  Exe yang sama dipakai semua toko; nama tidak ditanam di kode.
- Logo aplikasi: `assets/logo/logo-asli.png`. Turunannya (favicon, logo layar, ikon .exe) dibuat
  ulang dengan `python assets/logo/buat-ikon.py` (butuh Pillow), lalu jalankan `build.bat`
  (perintah `rsrc` di dalamnya menanam ikon ke .exe server dan printer helper).
- Logo struk tetap diatur terpisah di Pengaturan (logo hitam putih untuk printer).

## Build

Windows: `build.bat`  ·  Linux/Mac (cross-build): `scripts/build-windows.sh`
Hasil: `dist\posmekar.exe` dan `dist\posmekar-printer.exe` (32-bit).
Dev di Linux/Mac: `go run ./cmd/posmekar -nogui -demo` (printer helper di luar Windows
menulis struk ke folder `print-out\` sebagai file .bin).
Uji: `go test ./internal/...` (kasus uji wajib SA 07 §5: H1–H9, S1–S7, K1–K4).

### CSS (Tailwind)

`web/shared/app.css` dibuat dari `web/styles/input.css` + `web/tailwind.config.js` dan ikut
di-commit, jadi build .exe tidak butuh Node. Setelah mengubah kelas di file .js/.html, jalankan
ulang: `scripts\build-css.bat` (Windows) atau `scripts/build-css.sh`. Skrip memakai
Tailwind CLI standalone **v3.4.19** (satu file, tanpa Node) di folder `tools\`
(unduh dari rilis GitHub tailwindlabs/tailwindcss, simpan sebagai `tools\tailwindcss-v3.4.19.exe`).
Skrip menolak hasil yang memakai fitur CSS yang belum ada di Chrome 109 (oklch, color-mix,
@property, @starting-style, text-wrap, @container) atau lebih dari 60 KB.
Warna hanya dari token tema (`:root` di input.css); jangan tulis warna hex di kelas.

## Struktur

```
cmd/posmekar/          main, jendela status Windows (lxn/walk), manifest
cmd/posmekar-printer/  printer helper lokal (HTTP 127.0.0.1:9123 → spooler Windows RAW)
internal/app/          start/stop server, backup otomatis, log berputar, data awal
internal/db/           SQLite (WAL, busy_timeout, foreign_keys), migrasi goose
internal/domain/       aturan bisnis: harga & promo, penjualan, FIFO, shift, retur, utang, gudang, struk
internal/escpos/       render struk ke ESC/POS (58/80mm, logo raster)
internal/report/       laporan (JSON, Excel, PDF)
internal/importer/     impor Excel (barang, stok awal, member, supplier)
internal/httpapi/      HTTP API: auth, kasir, admin
web/kasir/             web app kasir (app.js = layar transaksi, dialogs.js = F2/F4/F8/F9,
                       menu.js = F10 Lainnya, store.js = state keranjang)
web/admin/             web app admin (app.js = kerangka & menu, pages/*.js = halaman)
web/shared/            app.css (hasil Tailwind), ui/ (komponen Preact + pengendali keyboard),
                       ikon, klien API, format, printer
web/styles/            sumber CSS Tailwind (token tema + komponen)
web/vendor/            Preact 10.29.8, htm 3.1.1 (lisensi MIT)
docs/                  dokumen BA (01), SA (02), desain (03)
```

## Asumsi yang mudah diubah

- `domain.OpenPriceTracksStock` (`internal/domain/errors.go`): barang harga diisi kasir ikut stok (P1, klien 5 Des 2026).
- Pembagian nilai retur supplier tukar barang: sebanding harga beli biasa (P2, SA v1.3) di `domain.SplitExchange`.
- Layar admin retur supplier menonaktifkan Simpan bila barang pengganti belum punya harga beli (desain 8c).
- Cadangan otomatis tiap 4 jam (`app.BackupEvery`), jumlah file disimpan dan folder salinan diatur di admin → Pengaturan.
