#!/bin/sh
# Cross-build dari Linux/Mac untuk Windows 7+ 32-bit. Wajib Go 1.20.x.
set -e
cd "$(dirname "$0")/.."
go version | grep -q 'go1\.20' || { echo "Gunakan Go 1.20.x"; exit 1; }
VERSION=${VERSION:-dev}
# Resource .exe: manifest + ikon logo (sumber ikon: assets/logo, buat ulang dengan assets/logo/buat-ikon.py).
go run github.com/akavel/rsrc -manifest cmd/posmekar/posmekar.manifest -ico cmd/posmekar/posmekar.ico -arch 386 -o cmd/posmekar/rsrc_windows_386.syso
go run github.com/akavel/rsrc -ico cmd/posmekar-printer/posmekar-printer.ico -arch 386 -o cmd/posmekar-printer/rsrc_windows_386.syso
export GOOS=windows GOARCH=386 CGO_ENABLED=0
go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=$VERSION -X posmekar/internal/httpapi.AdminStyle=ta" -o dist/posmekar.exe ./cmd/posmekar
go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=$VERSION" -o dist/posmekar-printer.exe ./cmd/posmekar-printer
cp scripts/printer-simulator.bat dist/printer-simulator.bat
echo "Selesai: dist/posmekar.exe dan dist/posmekar-printer.exe"
