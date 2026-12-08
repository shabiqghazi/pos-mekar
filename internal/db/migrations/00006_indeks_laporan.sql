-- +goose Up
-- POS Mekar: indeks untuk laporan penjualan per barang & analisis (kebutuhan-bisnis.md 12b).
-- Rancangan System Analyst v1.8. Hanya indeks, tanpa perubahan data. Di atas 00001-00005.
CREATE INDEX IF NOT EXISTS idx_sales_status_created ON sales(status, created_at);
CREATE INDEX IF NOT EXISTS idx_sales_user_created   ON sales(user_id, created_at);
CREATE INDEX IF NOT EXISTS idx_sales_member_created ON sales(member_id, created_at) WHERE member_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_sales_voided_at      ON sales(voided_at) WHERE status = 'void';
CREATE INDEX IF NOT EXISTS idx_customer_returns_created ON customer_returns(created_at);
CREATE INDEX IF NOT EXISTS idx_return_items_sale_item   ON customer_return_items(sale_item_id);
CREATE INDEX IF NOT EXISTS idx_receipts_supplier_created ON receipts(supplier_id, created_at);
CREATE INDEX IF NOT EXISTS idx_receipt_items_product    ON receipt_items(product_id);
CREATE INDEX IF NOT EXISTS idx_products_category        ON products(category_id);
CREATE INDEX IF NOT EXISTS idx_debt_payments_created    ON debt_payments(created_at);

-- +goose Down
DROP INDEX IF EXISTS idx_debt_payments_created;
DROP INDEX IF EXISTS idx_products_category;
DROP INDEX IF EXISTS idx_receipt_items_product;
DROP INDEX IF EXISTS idx_receipts_supplier_created;
DROP INDEX IF EXISTS idx_return_items_sale_item;
DROP INDEX IF EXISTS idx_customer_returns_created;
DROP INDEX IF EXISTS idx_sales_voided_at;
DROP INDEX IF EXISTS idx_sales_member_created;
DROP INDEX IF EXISTS idx_sales_user_created;
DROP INDEX IF EXISTS idx_sales_status_created;
