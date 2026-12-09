// Harian: Shift & Kas, Batal & Retur, Utang pembeli (03-layar-admin §6–7). Versi Preact.
import { useEffect, useState } from 'preact/hooks';
import { html, TA, Button, Segmented, toast, num, rupiah, PageHead, LinkButton, DataTable, Pager, Card, useLoad, Badge, KV, Rows, SearchBox, FormDialog, PeriodNav, DownloadButtons, useDebounced, showDialog, Dialog, MoneyInput } from '../ui.js';
import { api, can, go, iso, periodRange } from '../lib.js';
import { clock, dateShort, dateTime, METHOD_LABEL } from '../../shared/format.js';
import * as printer from '../../shared/printer.js';
import { KindBadge } from './home.js';

const periodState = { shifts: { period: 'day', date: iso(new Date()) }, voids: { period: 'day', date: iso(new Date()) } };

function Diff({ v }) {
  if (v == null) return '-';
  if (v === 0) return html`<${Badge} kind="ok">PAS<//>`;
  return html`<b class="text-warn-ink">${v > 0 ? '+' : '−'}${rupiah(Math.abs(v))}</b>`;
}

// ---------------- Shift & Kas ----------------
function ShiftList() {
  const [p, setP] = useState(periodState.shifts);
  periodState.shifts = p;
  const r = periodRange(p.period, p.date);
  const [open] = useLoad(() => api.get('/admin/shifts?status=open'), []);
  const [pg, setPg] = useState(1);
  useEffect(() => { setPg(1); }, [r.from, r.to]);
  const [st] = useLoad(() => api.get(`/admin/shifts?status=closed&from=${r.from}&to=${r.to}&page=${pg}`), [r.from, r.to, pg]);
  const rows = (st.data && st.data.items) || [];
  const sm = (k) => (x) => rupiah(x.summary ? x.summary[k] : 0);
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Shift & Kas" tip="Rekap setiap shift kasir. Selisih kas berlatar kuning."><${DownloadButtons} kind="shifts" query=${`period=${p.period}&date=${p.date}`} /><//>
    <${PeriodNav} value=${p} onChange=${setP} />
    ${open.data && open.data.length > 0 && html`<${Card} title="Shift berjalan" class="mb-4"><${DataTable} cols=${[{ key: 'cashier', label: 'Kasir' }, { key: 'station', label: 'Meja' },
      { key: 'opened_at', label: 'Buka', render: (x) => dateTime(x.opened_at) },
      { key: 'status', label: 'Status', render: (x) => (x.status === 'closing' ? html`<${Badge} kind="warn">SEDANG MENGHITUNG<//>` : html`<${Badge} kind="ok">BERJALAN<//>`) },
      { key: 'opening_cash', label: 'Uang awal', money: true }]} rows=${open.data} onRow=${(x) => go('#/shifts/' + x.id)} /><//>`}
    ${st.err && html`<div class="msg msg-err mb-4">${st.err}</div>`}
    <div id="t"><${DataTable} pageSize=${0} rows=${rows} onRow=${(x) => go('#/shifts/' + x.id)} rowClass=${(x) => (x.cash_diff ? 'bg-warn-soft' : '')}
      empty=${st.busy ? 'Memuat…' : 'Tidak ada shift yang ditutup pada periode ini.'} cols=${[
        { key: 'opened_at', label: 'Tanggal', render: (x) => dateShort(x.opened_at) },
        { key: 'cashier', label: 'Kasir' }, { key: 'station', label: 'Meja' },
        { key: 'closed_at', label: 'Buka–tutup', render: (x) => html`${clock(x.opened_at)}–${x.closed_at ? clock(x.closed_at) : ''}${!!x.forced && html` <${Badge} kind="err">DITUTUP PAKSA<//>`}` },
        { key: 'opening_cash', label: 'Uang awal', money: true }, { key: 'counted_cash', label: 'Hasil hitung', money: true },
        { key: 'cash', label: 'Tunai', num: true, render: sm('cash_sales') }, { key: 'qris', label: 'QRIS', num: true, render: sm('qris') },
        { key: 'transfer', label: 'Transfer', num: true, render: sm('transfer') }, { key: 'debt', label: 'Utang baru', num: true, render: sm('new_debt') },
        { key: 'pay', label: 'Pelunasan', num: true, render: sm('debt_payments') },
        { key: 'cash_diff', label: 'Selisih', num: true, render: (x) => html`<${Diff} v=${x.cash_diff} />` }]} />
      ${st.data && html`<${Pager} total=${st.data.total} page=${pg} per=${50} onPage=${setPg} />`}</div>
  </div>`;
}

function ForceCloseDialog({ id, s, onClose }) {
  const [cash, setCash] = useState(null);
  const [note, setNote] = useState('');
  const [err, setErr] = useState('');
  const ok = async () => {
    if (!note.trim()) { setErr('Catatan wajib diisi'); return; }
    try {
      await api.post(`/admin/shifts/${id}/force-close`, { counted_cash: cash || 0, note: note.trim() });
      onClose(); toast('Shift ditutup', 'ok'); go('#/shifts/' + id);
    } catch (e) { setErr(e.message); }
  };
  return html`<${FormDialog} title="Tutup paksa shift" width=${560} onClose=${onClose} okLabel="Tutup paksa" danger onOk=${ok}>
    <div class="msg msg-warn">Gunakan jika kasir tidak bisa menutup shift (mis. komputer kasir rusak). Hitung uang di laci meja ${s.station} lebih dulu.</div>
    <label class="field"><span>Hasil hitung uang di laci</span><${MoneyInput} name="c" value=${cash} onValue=${setCash} /></label>
    <label class="field"><span>Catatan (wajib)</span><input name="n" class="input" value=${note} onInput=${(e) => setNote(e.target.value)} /></label>
    ${err && html`<div class="msg msg-err">${err}</div>`}<//>`;
}

function ShiftDetail({ id }) {
  const [st] = useLoad(() => api.get('/admin/shifts/' + id), [id]);
  const [force, setForce] = useState(false);
  if (st.err) return html`<div class="msg msg-err">${st.err}</div>`;
  const d = st.data;
  if (!d) return html`<div class="text-ink-3">Memuat…</div>`;
  const s = d.summary;
  const hist = [];
  if (s.first_counted_cash != null) hist.push(`${clock(s.counted_at)} hitung ${rupiah(s.first_counted_cash)}`);
  if (d.status === 'closed' && s.first_counted_cash != null && s.first_counted_cash !== s.counted_cash) hist.push(`${clock(s.closed_at)} diubah ${rupiah(s.counted_cash)}`);
  const rows = [['Uang modal awal', rupiah(s.opening_cash)], ['Penjualan tunai', '+ ' + rupiah(s.cash_sales)], ['Pelunasan utang tunai', '+ ' + rupiah(s.cash_debt_payment)],
    ...(s.donation ? [['Donasi di laci (untuk disisihkan)', (s.donation < 0 ? '− ' : '') + rupiah(Math.abs(s.donation))]] : []), ['Pengembalian tunai (batal/retur)', '− ' + rupiah(s.cash_refunds)],
    ...(s.cash_in ? [['Kas masuk lain ke laci', '+ ' + rupiah(s.cash_in)]] : []), ...(s.cash_out ? [['Kas keluar dari laci', html`− ${rupiah(s.cash_out)} <a href="#/cash" class="text-sm">lihat</a>`]] : []),
    ['Seharusnya di laci', rupiah(s.expected_cash), true]];
  if (d.status === 'closed') rows.push(['Hasil hitung', rupiah(s.counted_cash)], ['Selisih', html`<${Diff} v=${s.cash_diff} />`, true]);
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title=${`Shift ${s.cashier} · ${s.station}`} sub=${`${dateTime(s.opened_at)}${s.closed_at ? ' – ' + dateTime(s.closed_at) : ' · masih berjalan'}`}>
      <${LinkButton} href="#/shifts" size="sm">← Kembali<//>
      ${d.status !== 'closed' && can('shift.force_close') && html`<${Button} variant="danger" id="force" onClick=${() => setForce(true)}>Tutup paksa<//>`}<//>
    <div class="mb-4 grid items-start gap-4 xl:grid-cols-2">
      <${Card} title="Rekap kas"><${Rows} rows=${rows} />
        ${hist.length > 0 && html`<div class="msg msg-info">Riwayat hasil hitung: ${hist.join(' → ')}</div>`}
        ${!!s.forced && html`<div class="msg msg-warn">Ditutup paksa oleh ${s.closed_by || ''}${s.note ? ': ' + s.note : ''}</div>`}<//>
      <${Card} title="Non-tunai & lainnya"><${Rows} rows=${[['QRIS (cek mutasi)', rupiah(s.qris)], ['Transfer (cek mutasi)', rupiah(s.transfer)], ['Utang baru', rupiah(s.new_debt)],
        ['Pelunasan utang (semua cara)', rupiah(s.debt_payments)], ['Transaksi', `${num(s.sales_count)} · ${rupiah(s.sales_total)}`], ['Batal / retur', `${num(s.void_count)} / ${num(s.return_count)}`]]} /><//>
    </div>
    <${Card} title="Transaksi shift ini"><div id="st"><${DataTable} rows=${d.sales || []} onRow=${(r) => saleDialog(r.id)} empty="Belum ada transaksi." cols=${[
      { key: 'created_at', label: 'Jam', render: (r) => clock(r.created_at) }, { key: 'number', label: 'Struk', nowrap: 1 },
      { key: 'payment_method', label: 'Cara bayar', render: (r) => (METHOD_LABEL[r.payment_method] || r.payment_method) + (r.debt_customer ? ' · ' + r.debt_customer : '') },
      { key: 'total', label: 'Total', money: true },
      { key: 'status', label: 'Status', render: (r) => (r.status === 'void' ? html`<${Badge} kind="err">DIBATALKAN<//>` : r.return_count ? html`<${Badge} kind="warn">ADA RETUR<//>` : '') }]} /></div><//>
    ${force && html`<${ForceCloseDialog} id=${id} s=${s} onClose=${() => setForce(false)} />`}
  </div>`;
}

export function ShiftsPage({ args }) {
  return args[0] ? html`<${ShiftDetail} id=${+args[0]} key=${args[0]} />` : html`<${ShiftList} />`;
}

// ---------------- Detail struk (dialog) ----------------
const STATE_BADGE = { void: ['err', 'DIBATALKAN'], returned: ['warn', 'ADA RETUR'], exchange: ['warn', 'TUKAR BARANG'] };
const SETTLE_LABEL = { refund_cash: 'Uang kembali tunai', exchange: 'Tukar barang', reduce_debt: 'Potong utang' };

async function reprintSale(s, setMsg) {
  try {
    const helper = await printer.status();
    let name = '';
    try { name = localStorage.getItem('posmekar.admin.printer') || ''; } catch (e) { /* abaikan */ }
    if (helper.ok && name) {
      const rc = await api.get(`/admin/sales/${s.id}/receipt?reprint=1`);
      const r = await printer.print(rc, { printer: name, paper_mm: 58 });
      if (r.ok) { toast('Struk dicetak ulang', 'ok'); return; }
    }
    await api.download(`/admin/sales/${s.id}/receipt.pdf`, `Struk-${s.number}.pdf`);
    toast('Struk (PDF) diunduh, bertanda CETAK ULANG', 'ok');
  } catch (e) { setMsg(e.message); }
}

function SaleDialog({ id, onClose }) {
  const [st, reload] = useLoad(() => api.get('/admin/sales/' + id), [id]);
  const [msg, setMsg] = useState('');
  const s = st.data;
  const state = s && (s.status === 'void' ? 'void' : (s.returns || []).length ? 'returned' : s.payment_method === 'exchange' ? 'exchange' : '');
  return html`<${Dialog} title=${s ? 'Struk ' + s.number : 'Struk'} width=${TA ? 520 : 820} class=${TA ? 'drawer' : ''} onClose=${onClose}
    actions=${s && can('pos.reprint') && html`<${Button} id="reprint" onClick=${async () => { await reprintSale(s, setMsg); reload(); }}>Cetak ulang / Unduh PDF<//>`}>
    ${(st.err || msg) && html`<div class="msg msg-err">${st.err || msg}</div>`}
    ${!s && !st.err && html`<div class="text-ink-3">Memuat…</div>`}
    ${s && html`<${KV} rows=${[['Waktu', dateTime(s.created_at)], ['Kasir', `${s.cashier} · ${s.station}`],
      ['Cara bayar', (METHOD_LABEL[s.payment_method] || s.payment_method) + (s.debt_customer ? ' · ' + s.debt_customer : '')],
      s.member_name && ['Member', s.member_name + (s.member_phone ? ' · ' + s.member_phone : '')],
      state && ['Status', html`<${Badge} kind=${STATE_BADGE[state][0]}>${STATE_BADGE[state][1]}<//>`],
      s.void && ['Dibatalkan', `${s.void.reason || ''} · ${s.void.by || ''} · ${dateTime(s.void.at)}`],
      s.debt && ['Utang', html`${s.debt.customer_name} · ${rupiah(s.debt.amount)} <${Badge} kind=${s.debt.status === 'paid' ? 'ok' : 'warn'}>${s.debt.status === 'paid' ? 'LUNAS' : 'BELUM LUNAS'}<//>`],
      s.source_return && ['Tukar barang dari', html`<a class="text-primary underline" href="#" onClick=${(e) => { e.preventDefault(); onClose(); saleDialog(s.source_return.sale_id); }}>${s.source_return.sale_number}</a> (${s.source_return.number})`],
      s.gross_total !== s.total && ['Total harga normal', rupiah(s.gross_total)], s.promo_discount - (s.member_price_saving || 0) > 0 && ['Hemat promo', rupiah(s.promo_discount - (s.member_price_saving || 0))], s.member_price_saving > 0 && ['Harga member', rupiah(s.member_price_saving)],
      s.member_discount > 0 && ['Diskon member', rupiah(s.member_discount)], s.vat_amount > 0 && ['PPN', rupiah(s.vat_amount)],
      s.donation > 0 && ['Donasi', `${rupiah(s.donation)} (dibayar ${rupiah(s.total + s.donation)})`],
      s.cash_rounding > 0 && ['Pembulatan tunai', `+${rupiah(s.cash_rounding)} (dibayar ${rupiah(s.total + s.cash_rounding)})`],
      s.cash_received != null && ['Uang diterima', `${rupiah(s.cash_received)} · kembali ${rupiah(s.change_amount || 0)}`]]} />
      <div id="it"><${DataTable} pageSize=${0} rows=${s.items || []} total=${{ name: 'Total', net: s.total }} cols=${[
        { key: 'name', label: 'Barang', render: (r) => (r.name === undefined ? '' : html`${r.name}${r.factor > 1 && !r.open_price ? html` <span class="text-ink-3">${r.unit_name}</span>` : ''}${(r.badges || []).map((b) => html` <${Badge}>${b}<//>`)}`) },
        { key: 'qty', label: 'Jml', num: true, render: (r) => (r.open_price && r.price_per > 1 ? String(Math.round(r.qty / r.price_per * 1000) / 1000).replace('.', ',') + ' ' + r.unit_name : num(r.qty)) },
        { key: 'unit_price', label: 'Harga', money: true }, { key: 'net', label: 'Subtotal', money: true },
        { key: 'returned_qty', label: 'Diretur', num: true, render: (r) => (r.returned_qty ? num(r.returned_qty) : '') }]} /></div>
      ${(s.returns || []).length > 0 && html`<div class="grid gap-2"><h3 class="font-bold">Retur</h3>${s.returns.map((r) => html`<div class="rounded border border-line p-3 text-sm">
        <div><b>${r.number}</b> · ${dateTime(r.created_at)} · ${r.by} · ${SETTLE_LABEL[r.settlement] || r.settlement} · ${rupiah(r.total)}${r.exchange_sale ? html` · <a class="text-primary underline" href="#" onClick=${(e) => { e.preventDefault(); onClose(); saleDialog(r.exchange_sale.id); }}>${r.exchange_sale.number}</a>` : ''}</div>
        <div class="text-ink-3">${r.reason}</div>
        <div>${(r.items || []).map((i) => `${i.name} ×${num(i.qty)} (${i.condition === 'damaged' ? 'rusak' : 'layak jual'})`).join('; ')}</div></div>`)}</div>`}
      ${(s.reprints || []).length > 0 && html`<div class="max-w-text text-sm text-ink-3">Cetak ulang ${num(s.reprints.length)}×: ${s.reprints.slice(0, 5).map((r) => `${dateTime(r.at)} ${r.by} (${r.app})`).join('; ')}</div>`}`}
  <//>`;
}
export function saleDialog(id) { showDialog((close) => html`<${SaleDialog} id=${id} onClose=${close} />`); }

// ---------------- Batal & Retur ----------------
export function VoidsPage() {
  const [p, setP] = useState(periodState.voids);
  periodState.voids = p;
  const r = periodRange(p.period, p.date);
  const [pg, setPg] = useState(1);
  useEffect(() => { setPg(1); }, [r.from, r.to]);
  const [st] = useLoad(() => api.get(`/admin/audit/voids-returns?from=${r.from}&to=${r.to}&page=${pg}`), [r.from, r.to, pg]);
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Batal & Retur" tip="Jejak pembatalan, retur, dan tukar barang. Hanya bisa dilihat."><${DownloadButtons} kind="voids-returns" query=${`period=${p.period}&date=${p.date}`} /><//>
    <${PeriodNav} value=${p} onChange=${setP} />
    ${st.err && html`<div class="msg msg-err mb-4">${st.err}</div>`}
    <div id="t"><${DataTable} pageSize=${0} rows=${(st.data && st.data.items) || []} onRow=${(x) => saleDialog(x.sale_id)} empty=${st.busy ? 'Memuat…' : 'Tidak ada pembatalan atau retur pada periode ini.'} cols=${[
      { key: 'kind', label: '', render: (x) => html`<${KindBadge} k=${x.kind} />` }, { key: 'at', label: 'Waktu', render: (x) => dateTime(x.at) },
      { key: 'cashier', label: 'Kasir' }, { key: 'number', label: 'Struk', nowrap: 1 }, { key: 'items', label: 'Barang' },
      { key: 'amount', label: 'Nilai', money: true }, { key: 'reason', label: 'Alasan' },
      { key: 'conditions', label: 'Kondisi', render: (x) => (x.conditions || '').replace('sellable', 'layak jual').replace('damaged', 'rusak') }]} />
      ${st.data && html`<${Pager} total=${st.data.total} page=${pg} per=${50} onPage=${setPg} />`}</div>
  </div>`;
}

// ---------------- Utang pembeli ----------------
function DebtorDialog({ r, onClose }) {
  const [st] = useLoad(() => api.get('/admin/debtors/detail?key=' + encodeURIComponent(r.key)), [r.key]);
  return html`<${Dialog} title=${'Utang ' + r.name} width=${860} onClose=${onClose}>
    <div class="text-sm text-ink-2">Pelunasan dilakukan di kasir (Lainnya → Pelunasan utang).</div>
    ${st.err && html`<div class="msg msg-err">${st.err}</div>`}
    <${DataTable} rows=${(st.data && st.data.debts) || []} onRow=${(x) => saleDialog(x.sale_id)} empty=${st.busy ? 'Memuat…' : 'Tidak ada data.'} cols=${[
      { key: 'created_at', label: 'Tanggal', render: (x) => dateShort(x.created_at) }, { key: 'number', label: 'Struk', nowrap: 1 }, { key: 'amount', label: 'Nilai', money: true },
      { key: 'status', label: 'Status', render: (x) => (x.status === 'paid' ? html`<${Badge} kind="ok">LUNAS<//> <span class="text-sm text-ink-3">${dateShort(x.paid_at)} · ${METHOD_LABEL[x.paid_method] || ''} · ${x.payment_number || ''}</span>` : html`<${Badge} kind="warn">BELUM LUNAS<//>`) }]} />
  <//>`;
}

export function DebtsPage() {
  const [q, setQ] = useState('');
  const [status, setStatus] = useState('open');
  const dq = useDebounced(q.trim());
  const [st] = useLoad(() => api.get(`/admin/debts?status=${status}&q=${encodeURIComponent(dq)}`), [status, dq]);
  const rows = st.data || [];
  const tot = rows.reduce((a, r) => a + r.open_total, 0);
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Utang pembeli" tip="Pelunasan dilakukan di kasir: menu Lainnya, lalu Pelunasan utang." />
    <div class="mb-4 flex flex-wrap items-center gap-2"><${SearchBox} value=${q} onInput=${setQ} placeholder="Cari nama atau nomor HP" />
      <${Segmented} items=${[['open', 'Belum lunas'], ['all', 'Semua']]} value=${status} onChange=${setStatus} /></div>
    ${st.err && html`<div class="msg msg-err mb-4">${st.err}</div>`}
    <div id="t"><${DataTable} sortable rows=${rows} total=${{ name: 'Total', open_total: tot }} rowClass=${(r) => (r.oldest_days > 30 ? 'bg-warn-soft' : '')}
      onRow=${(r) => showDialog((close) => html`<${DebtorDialog} r=${r} onClose=${close} />`)} empty=${st.busy ? 'Memuat…' : 'Tidak ada utang.'} cols=${[
        { key: 'name', label: 'Nama' }, { key: 'phone', label: 'HP' }, { key: 'open_total', label: 'Belum lunas', money: true },
        { key: 'open_count', label: 'Transaksi', int: true }, { key: 'oldest_days', label: 'Utang tertua', num: true, render: (r) => (r.oldest_days == null ? '-' : num(r.oldest_days) + ' hari') }]} /></div>
  </div>`;
}
