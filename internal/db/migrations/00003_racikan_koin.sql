-- +goose Up
-- POS Mekar: produk racikan dan koin permainan (kebutuhan-bisnis.md 10b, 5 Des 2026).
-- Rancangan System Analyst v1.4. Dijalankan di atas 00001_init.sql + 00002_developer.sql.

-- Jenis produk. 'service' (jasa tanpa stok) disiapkan untuk tahap berikutnya, belum dipakai UI.
--   goods  : barang dagangan biasa (FIFO)
--   recipe : racikan, tanpa stok sendiri; bahan "per sajian" keluar saat terjual
--   coin   : koin permainan; stock_qty = jumlah koin milik toko, penjualan tidak mengubahnya
ALTER TABLE products ADD COLUMN kind TEXT NOT NULL DEFAULT 'goods'
    CHECK (kind IN ('goods','recipe','coin','service'));

-- Snapshot jenis produk di baris penjualan agar laporan tidak bergantung data induk.
ALTER TABLE sale_items ADD COLUMN product_kind TEXT NOT NULL DEFAULT 'goods';

-- Daftar bahan racikan. qty dalam satuan bahan (unit_id) per 1 satuan dasar racikan.
-- mode per_serving: keluar otomatis saat racikan terjual (qty wajib).
-- mode opened     : bahan "dibuka" (galon, gula, kopi bubuk); dikeluarkan lewat Buka bahan (qty NULL).
CREATE TABLE recipe_items (
    recipe_id     INTEGER NOT NULL REFERENCES products(id),
    ingredient_id INTEGER NOT NULL REFERENCES products(id),
    unit_id       INTEGER NOT NULL REFERENCES product_units(id),
    mode          TEXT NOT NULL CHECK (mode IN ('per_serving','opened')),
    qty           INTEGER CHECK (qty >= 1),
    PRIMARY KEY (recipe_id, ingredient_id),
    CHECK ((mode = 'per_serving' AND qty IS NOT NULL) OR (mode = 'opened' AND qty IS NULL)),
    CHECK (recipe_id <> ingredient_id)
);
CREATE INDEX idx_recipe_items_ingredient ON recipe_items(ingredient_id);

-- "Buka bahan": bahan racikan yang dibuka/disiapkan, keluar dari stok (FIFO),
-- nilainya menjadi biaya bahan racikan periode itu.
CREATE TABLE ingredient_openings (
    id            INTEGER PRIMARY KEY,
    number        TEXT NOT NULL UNIQUE,          -- BB-20261205-001
    product_id    INTEGER NOT NULL REFERENCES products(id),
    unit_id       INTEGER NOT NULL REFERENCES product_units(id),
    qty           INTEGER NOT NULL CHECK (qty > 0),   -- satuan yang dipilih petugas
    base_qty      INTEGER NOT NULL,
    value         INTEGER NOT NULL DEFAULT 0,    -- rupiah, = nilai movement (ikut koreksi stok minus)
    note          TEXT,
    app           TEXT NOT NULL CHECK (app IN ('kasir','admin')),
    station_id    INTEGER REFERENCES stations(id),
    shift_id      INTEGER REFERENCES shifts(id),
    user_id       INTEGER NOT NULL REFERENCES users(id),
    status        TEXT NOT NULL DEFAULT 'posted' CHECK (status IN ('posted','cancelled')),
    cancel_reason TEXT,
    cancelled_by  INTEGER REFERENCES users(id),
    cancelled_at  TEXT,
    created_at    TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE INDEX idx_ingredient_openings_created ON ingredient_openings(created_at);

-- Hitung koin permainan (Supervisi / Admin Gudang / Admin).
CREATE TABLE coin_counts (
    id          INTEGER PRIMARY KEY,
    product_id  INTEGER NOT NULL REFERENCES products(id),
    system_qty  INTEGER NOT NULL,                -- jumlah koin di aplikasi sebelum hitung
    counted_qty INTEGER NOT NULL CHECK (counted_qty >= 0),
    lost_qty    INTEGER NOT NULL,                -- system_qty - counted_qty (negatif = koin lebih)
    note        TEXT,
    user_id     INTEGER NOT NULL REFERENCES users(id),
    created_at  TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE INDEX idx_coin_counts_product ON coin_counts(product_id, created_at);

-- +goose Down
DROP TABLE coin_counts;
DROP TABLE ingredient_openings;
DROP TABLE recipe_items;
ALTER TABLE sale_items DROP COLUMN product_kind;
ALTER TABLE products DROP COLUMN kind;
