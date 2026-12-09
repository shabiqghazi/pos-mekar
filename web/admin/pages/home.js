// Beranda (03-layar-admin §2). Versi Preact.
import { html, Icon, TA, num, rupiah, PageHead, LinkButton, DataTable, Card, useLoad, Badge, Tip } from '../ui.js';
import { api, can, go, S } from '../lib.js';
import { clock, dateTime } from '../../shared/format.js';

// Penanda jenis kejadian batal/retur/tukar.
export function KindBadge({ k }) {
  return k === 'void' ? html`<${Badge} kind="err">BATAL<//>` : k === 'return' ? html`<${Badge} kind="warn">RETUR<//>` : k === 'exchange' ? html`<${Badge} kind="promo">TUKAR<//>` : null;
}

function Stat({ icon, tone, label, value, note, tip }) {
  const lab = tip ? html`${label} <${Tip} text=${tip} label=${label} />` : label;
  if (TA) return html`<div class="ta-stat card"><div class="flex items-start justify-between gap-2"><span class="ico grid h-12 w-12 place-items-center rounded-lg text-ink-2"><${Icon} name=${icon} size=${24} /></span>${note && html`<span class="badge badge-muted">${note}</span>`}</div>
    <div class="mt-4 text-sm text-ink-3">${lab}</div><div class="mt-1 text-[26px] font-bold leading-tight tabular-nums">${value}</div></div>`;
  return html`<div class="card p-4"><div class="flex items-center gap-2 text-sm font-semibold text-ink-3"><span class=${'grid h-8 w-8 place-items-center rounded-sm ' + tone}><${Icon} name=${icon} /></span>${lab}</div>
    <div class="mt-2 text-[26px] leading-tight font-bold tabular-nums">${value}</div></div>`;
}

function HomeCharts() {
  const [h] = useLoad(() => api.get('/admin/reports/sales-by-hour?period=day'), []);
  const [t] = useLoad(() => api.get('/admin/reports/product-sales?period=day&sort=qty&dir=desc&unsold=0&per_page=5'), []);
  const ch = h.data && (h.data.charts || [])[0];
  const vals = (ch && ch.series[0] && ch.series[0].values) || [];
  const max = Math.max(1, ...vals);
  const top = ((t.data && t.data.tables[0] && t.data.tables[0].rows) || []).filter((r) => r.qty > 0).slice(0, 5);
  return html`<div class="mb-4 grid items-start gap-4 xl:grid-cols-[2fr_1fr]">
    <${Card} title="Transaksi per jam">${ch && vals.length ? html`<div class="flex h-[220px] items-end gap-3">${vals.map((v, i) => html`<div class="flex h-full flex-1 flex-col items-center justify-end gap-1 text-xs text-ink-3">${v}
      <span class=${'block w-full max-w-[34px] rounded-t-sm ' + (v === max && v > 0 ? 'bg-primary' : 'bg-primary-soft')} style=${'height:' + Math.round(v / max * 170) + 'px'}></span>${ch.labels[i]}</div>`)}</div>` : html`<div class="text-ink-3">Belum ada transaksi hari ini.</div>`}<//>
    <${Card} title="Terlaris hari ini">${top.length ? top.map((r) => html`<div class="flex items-center justify-between gap-2 border-b border-line py-3 last:border-0"><span><b class="font-semibold">${r.name}</b><small class="block text-ink-3">${r.category || ''}</small></span><span class="badge badge-promo">${r.qty_text} terjual</span></div>`) : html`<div class="text-ink-3">Belum ada penjualan hari ini.</div>`}<//></div>`;
}

export function HomePage() {
  const [st] = useLoad(() => api.get('/admin/dashboard'), []);
  const d = st.data;
  const sales = can('dashboard.sales');
  const head = html`<${PageHead} title=${TA ? 'Selamat datang, ' + (S.user ? S.user.full_name : '') : 'Beranda'}>${can('stock.receive') && !sales && html`<${LinkButton} href="#/receipts/new" variant="primary">+ Catat barang datang<//>`}<//>`;
  if (st.err) return html`${head}<div class="msg msg-err">${st.err}</div>`;
  if (!d) return html`${head}<div class="text-ink-3">Memuat…</div>`;
  const attn = [];
  if (d.low_stock) attn.push(html`<a href="#/stock" data-f="low">${num(d.low_stock)} barang stok menipis</a>`);
  if (d.negative_stock) attn.push(html`<a href="#/stock">${num(d.negative_stock)} barang stok minus</a>`);
  if (d.needs_price) attn.push(html`<a href="#/products">${num(d.needs_price)} barang belum punya harga jual</a>`);
  if (d.recipe_empty) attn.push(html`<a href="#/products/recipe-empty">${num(d.recipe_empty)} racikan belum punya bahan</a>`);
  if (d.supplier_due_soon) attn.push(html`<a href="#/suppliers/debts">${num(d.supplier_due_soon)} utang supplier jatuh tempo minggu ini</a>`);
  if (d.recurring_due) attn.push(html`<a href="#/cash/recurring">${num(d.recurring_due)} biaya rutin bulan ini belum dicatat</a>`);
  if (sales && d.customer_debt_total) attn.push(html`<a href="#/debts">Utang pembeli ${rupiah(d.customer_debt_total)}</a>`);
  return html`<div class="motion-safe:animate-page-in">${head}
    ${attn.length > 0 && html`<div class="attn mb-4 flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg border border-warn-line bg-warn-soft px-4 py-3 text-warn-ink">
      <${Icon} name="i-alert" /><b>Perlu perhatian:</b>${attn.map((a, i) => html`${i ? html`<span>·</span>` : ''}<span class="underline underline-offset-2">${a}</span>`)}</div>`}
    ${sales && d.sales && html`<div class="mb-4 grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <${Stat} icon="i-cash" tone="bg-primary-soft text-primary" label="Penjualan" value=${rupiah(d.sales.net_sales)} />
        <${Stat} icon="i-cart" tone="bg-info-soft text-info" label="Transaksi" value=${num(d.sales.count)} />
        <${Stat} icon="i-chart" tone="bg-success-soft text-success" label="Laba kotor" value=${rupiah(d.sales.gross_profit)} tip="Hari ini: penjualan bersih (setelah diskon, tanpa PPN) dikurangi harga pokok barang yang terjual. Belum dikurangi biaya toko lain." />
        <${Stat} icon="i-clock" tone="bg-warn-soft text-warn-ink" label="Shift terbuka" value=${num(d.sales.open_shifts)} note=${(d.running_shifts || []).map((x) => x.cashier).slice(0, 2).join(', ')} /></div>
      ${TA && can('report.view') && html`<${HomeCharts} />`}
      <div class="mb-4 grid items-start gap-4 xl:grid-cols-2">
        <${Card} title="Shift berjalan"><${DataTable} cols=${[{ key: 'cashier', label: 'Kasir' }, { key: 'station', label: 'Meja' }, { key: 'opened_at', label: 'Buka', render: (r) => clock(r.opened_at) },
          { key: 'status', label: '', render: (r) => (r.status === 'closing' ? html`<${Badge} kind="warn">SEDANG TUTUP<//>` : html`<${Badge} kind="ok">BERJALAN<//>`) },
          { key: 'sales_total', label: 'Penjualan', money: true }]} rows=${d.running_shifts || []} empty="Tidak ada shift berjalan." onRow=${() => go('#/shifts')} /><//>
        <${Card} title="Batal & retur terbaru"><${DataTable} cols=${[{ key: 'kind', label: '', render: (r) => html`<${KindBadge} k=${r.kind} />` }, { key: 'at', label: 'Waktu', render: (r) => clock(r.at) }, { key: 'number', label: 'Struk', nowrap: 1 },
          { key: 'amount', label: 'Nilai', money: true }, { key: 'reason', label: 'Alasan' }]} rows=${d.recent_voids_returns || []} empty="Belum ada batal atau retur hari ini." onRow=${() => go('#/voids')} /><//>
      </div>`}
    ${can('dashboard.stock') && html`<div class="grid items-start gap-4 xl:grid-cols-2">
      <${Card} title="Stok menipis"><${DataTable} cols=${[{ key: 'name', label: 'Barang' }, { key: 'stock_qty', label: 'Stok', num: true, render: (r) => `${num(r.stock_qty)} ${r.base_unit}` },
        { key: 'min_stock', label: 'Batas', int: true }]} rows=${d.low_stock_items || []} empty="Tidak ada stok menipis." onRow=${(r) => go('#/products/' + r.id)} /><//>
      <${Card} title="Barang datang terakhir"><${DataTable} cols=${[{ key: 'created_at', label: 'Waktu', render: (r) => dateTime(r.created_at) }, { key: 'number', label: 'Nomor', nowrap: 1 }, { key: 'supplier', label: 'Supplier' },
        { key: 'total', label: 'Total', money: true }]} rows=${d.recent_receipts || []} empty="Belum ada barang datang." onRow=${can('stock.receive') ? (r) => go('#/receipts/' + r.id) : null} /><//>
    </div>`}
  </div>`;
}
