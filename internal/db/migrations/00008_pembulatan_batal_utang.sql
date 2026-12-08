-- +goose Up
-- POS Mekar: bagian pembulatan pada uang kembali saat membatalkan transaksi utang
-- yang sudah dilunasi tunai (SA v1.11.1, 6 Des 2026). Di atas 00001-00007.
ALTER TABLE sales ADD COLUMN void_cash_rounding INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE sales DROP COLUMN void_cash_rounding;
