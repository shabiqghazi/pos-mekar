-- +goose Up
-- POS Mekar: pembulatan otomatis dibatalkan pemilik (6 Des 2026); kelebihan bayar tunai dicatat sebagai
-- DONASI lewat tombol di kasir. Rancangan System Analyst v1.12. Di atas 00001-00009.
-- Kolom cash_rounding (00007) dan void_cash_rounding (00008) dibiarkan, isinya 0 untuk transaksi baru.

UPDATE settings SET value = '0' WHERE key = 'cash_rounding_unit';

CREATE TABLE donations (
    id          INTEGER PRIMARY KEY,
    shift_id    INTEGER NOT NULL REFERENCES shifts(id),
    station_id  INTEGER NOT NULL REFERENCES stations(id),
    user_id     INTEGER NOT NULL REFERENCES users(id),
    amount      INTEGER NOT NULL CHECK (amount > 0),
    ref_table   TEXT NOT NULL CHECK (ref_table IN ('sales','debt_payments')),
    ref_id      INTEGER NOT NULL,
    status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','void')),
    voided_at   TEXT,
    void_shift_id INTEGER REFERENCES shifts(id),
    created_at  TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE UNIQUE INDEX idx_donations_ref ON donations(ref_table, ref_id);
CREATE INDEX idx_donations_created ON donations(created_at);
CREATE INDEX idx_donations_shift ON donations(shift_id);

-- +goose Down
DROP TABLE donations;
UPDATE settings SET value = '100' WHERE key = 'cash_rounding_unit';
