# POS Mekar

Aplikasi kasir untuk minimarket, gratis dan terbuka (lisensi MIT). Satu `posmekar.exe` dipasang di
komputer server toko, dan kasir cukup membuka browser ke alamat server. Berjalan di Windows 7
(32-bit maupun 64-bit).

## Fitur utama

- **Kasir**: scan barcode (scanner USB sebagai keyboard), barang timbang, racikan, promo, paket,
  diskon member bertingkat, pembayaran tunai/QRIS/transfer/utang, retur, tutup shift dengan hitung buta.
- **Admin**: barang, stok (FIFO), barang datang dan retur supplier, utang, member, promo, pengguna,
  meja kasir, pengaturan toko, backup.
- **Laporan**: penjualan per barang, per kasir, per jam, per transaksi, PPN; ekspor Excel dan PDF.
- **Cetak struk**: thermal printer USB lewat `posmekar-printer.exe` (ESC/POS 58 mm dan 80 mm).
- **Backup otomatis** tiap 4 jam ke folder `data\backups\`, dan bisa disalin ke folder kedua.

## Cara memasang

### Server (komputer yang selalu menyala)

1. Unduh `posmekar.exe` dari halaman [Releases](https://github.com/shabiqghazi/pos-mekar/releases).
2. Salin ke folder tetap, misalnya `C:\POSMekar\`, lalu jalankan.
3. Izinkan akses jaringan di Windows Firewall saat diminta.
4. Buka admin di `http://localhost/admin/` (jika port 80 dipakai program lain, POS Mekar memakai 8080: `http://localhost:8080/admin/`; alamat sebenarnya tampil di jendela status), masuk dengan **admin / admin**, dan segera ganti
   kata sandi.
5. Isi nama toko dan logo di Pengaturan, buat akun kasir, lalu atur meja kasir.

Data tersimpan di `C:\POSMekar\data\`. Jangan hapus folder itu kecuali ingin mengulang dari awal.

### Setiap komputer kasir

1. Pasang Google Chrome.
2. Unduh `posmekar-printer.exe` dari halaman Releases yang sama, lalu jalankan. Program ini tanpa
   jendela dan hanya mendengarkan di komputer itu sendiri.
3. Pasang driver printer thermal USB seperti printer Windows biasa, lalu pilih namanya di
   admin > Meja kasir.
4. Buka `http://<nama-komputer-server>/kasir/` di Chrome (alamat nama dan alamat IP tampil di jendela status server; tambahkan `:8080` bila server memakai 8080), pilih meja kasir, lalu masuk.

Menambah kasir cukup dengan langkah ini. Tidak perlu mengubah pengaturan lain.

## Cara memakai

- **Kasir**: scan barang, isi jumlah dengan angka lalu `*` atau `X`. **F2** cari barang, **F4** ubah jumlah,
  **F8** member, **F9** bayar, **F10** menu lainnya. Shift wajib dibuka sebelum transaksi pertama.
- **Admin**: menu di kiri. Tekan **Ctrl+K** untuk mencari menu atau barang.
- **Tutup shift**: hitung uang di laci, masukkan jumlahnya. Selisih ditampilkan sebelum shift ditutup.

## Menjalankan dari kode

Perlu Go 1.20 (versi terakhir yang mendukung Windows 7).

```
go run ./cmd/posmekar -nogui -demo    # coba dengan data contoh
go test ./internal/...                # jalankan uji
```

Build exe dan panduan teknis ada di [docs/PASANG-DAN-BUILD.md](docs/PASANG-DAN-BUILD.md).

## Struktur

```
cmd/posmekar/           server + jendela status Windows
cmd/posmekar-printer/   printer helper untuk komputer kasir
internal/               logika bisnis, database (SQLite), API, laporan, impor
web/                    antarmuka kasir dan admin (browser, tanpa internet)
docs/                   rancangan sistem, desain, dan panduan teknis build
```

## Dukung proyek ini

POS Mekar gratis. Kalau aplikasi ini membantu toko Anda, dukungan sukarela sangat berarti:

[![Dukung di Saweria](https://img.shields.io/badge/Dukung%20di%20Saweria-traktir%20kopi-F9A825?logo=ko-fi&logoColor=white)](https://saweria.co/shabiqghazi)

## Lisensi

MIT. Lihat [LICENSE](LICENSE).
