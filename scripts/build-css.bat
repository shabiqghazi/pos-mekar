@echo off
rem Build web\shared\app.css dengan Tailwind CSS v3.4.19 CLI standalone (Windows 10/11 x64).
rem Unduh sekali (jangan di-commit) ke tools\tailwindcss-v3.4.19.exe:
rem   https://github.com/tailwindlabs/tailwindcss/releases/download/v3.4.19/tailwindcss-windows-x64.exe
rem Di Windows 7 tidak perlu dijalankan: app.css hasil build sudah ada di repo.
cd /d "%~dp0\.."
tools\tailwindcss-v3.4.19.exe -c web\tailwind.config.js -i web\styles\input.css -o web\shared\app.css --minify > "%TEMP%\posmekar-css.log" 2>&1 || (type "%TEMP%\posmekar-css.log" & exit /b 1)
rem CLI tetap keluar 0 walau CSS salah, jadi cari kata "Error" di keluarannya.
findstr /C:"Error" "%TEMP%\posmekar-css.log" >nul && (type "%TEMP%\posmekar-css.log" & echo GAGAL: app.css tidak dibuat ulang & exit /b 1)
set BAD=0
for %%P in ("oklch(" "color-mix(" "@property" "@starting-style" "text-wrap" "@container" "backdrop-filter") do (
  findstr /C:%%P web\shared\app.css >nul && (echo TERLARANG di app.css: %%P & set BAD=1)
)
if %BAD%==1 exit /b 1
echo app.css OK
