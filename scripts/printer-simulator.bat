@echo off
rem Jalankan POS Mekar Printer dalam mode simulator (tanpa printer thermal).
rem Struk tampil di http://127.0.0.1:9123/preview dan disimpan di folder print-out.
rem Tutup dulu posmekar-printer.exe biasa jika sedang berjalan.
cd /d "%~dp0"
start "" posmekar-printer.exe -simulate
