-- +goose Up
-- Pemilik membatalkan pembulatan otomatis ke Rp100 (6 Des 2026): nonaktifkan (satuan 0).
-- Kolom dan data pembulatan tetap ada; transaksi lama tidak diubah.
UPDATE settings SET value = '0' WHERE key = 'cash_rounding_unit';

-- +goose Down
UPDATE settings SET value = '100' WHERE key = 'cash_rounding_unit';
