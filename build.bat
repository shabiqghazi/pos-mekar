@echo off
rem Build POS Mekar untuk Windows 7+ (32-bit, jalan juga di 64-bit). Wajib Go 1.20.x (versi terakhir yang mendukung Windows 7).
go version | findstr /C:"go1.20" >nul || (echo Gunakan Go 1.20.x & exit /b 1)
set GOOS=windows
set GOARCH=386
set CGO_ENABLED=0
if "%VERSION%"=="" set VERSION=1.3.3
rem Resource .exe: manifest + ikon logo (sumber ikon: assets\logo, buat ulang dengan assets\logo\buat-ikon.py).
go run github.com/akavel/rsrc -manifest cmd\posmekar\posmekar.manifest -ico cmd\posmekar\posmekar.ico -arch 386 -o cmd\posmekar\rsrc_windows_386.syso || exit /b 1
go run github.com/akavel/rsrc -ico cmd\posmekar-printer\posmekar-printer.ico -arch 386 -o cmd\posmekar-printer\rsrc_windows_386.syso || exit /b 1
go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=%VERSION% -X posmekar/internal/httpapi.AdminStyle=ta" -o dist\posmekar.exe .\cmd\posmekar || exit /b 1
rem Printer helper untuk tiap komputer kasir (tanpa jendela, jalan di latar belakang).
go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=%VERSION%" -o dist\posmekar-printer.exe .\cmd\posmekar-printer || exit /b 1
copy /Y scripts\printer-simulator.bat dist\printer-simulator.bat >nul
echo Selesai: dist\posmekar.exe dan dist\posmekar-printer.exe
