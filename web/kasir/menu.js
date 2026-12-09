// Menu Lainnya (F10): riwayat & cetak ulang, pelunasan utang, retur/tukar, pembatalan,
// buka bahan, tutup shift, keluar (docs/03-design/02-layar-kasir.md §6).
import { html } from '../shared/html.js';
import { useEffect, useRef, useState } from 'preact/hooks';
import { Dialog, Button, Icon, Badge, MoneyInput, Spinner, confirmBox } from '../shared/ui/index.js';
import { num, rupiah, unitLabel, clock, dateShort, METHOD_LABEL } from '../shared/format.js';
import { beep } from '../shared/sound.js';
import { S, api, emit, can, openDialog, closeDialog, closeAll, showLast, printReceipt, openQtyText, focusScan, clearCart, cashRounding, cashDue, donationFor } from './store.js';
import { ChangeBox, MethodButtons } from './dialogs.js';
import { logout } from './app.js';

const Err = ({ msg }) => (msg ? html`<div class="msg msg-err motion-safe:animate-shake">${msg}</div>` : null);

function statusBadges(s) {
  if (s.status === 'void') return html`<${Badge} kind="err">DIBATALKAN<//>`;
  return html`${s.return_count > 0 && html`<${Badge} kind="promo">ADA RETUR<//> `}${s.debt_status === 'open' && html`<${Badge} kind="warn">UTANG<//> `}${s.debt_status === 'paid' && html`<${Badge} kind="ok">LUNAS<//>`}`;
}
const payLabel = (s) => (METHOD_LABEL[s.payment_method] || s.payment_method) + (s.debt_customer ? ' · ' + s.debt_customer : '');
function qtyOf(it, q) {
  if (it.open_price) return openQtyText(q, it.price_per || 1, it.unit_name);
  return num(q) + (it.factor > 1 ? ' ' + it.unit_name : '');
}

// ---------------- Menu ----------------
export function MenuDialog({ dlgId }) {
  const items = [
    [1, 'Riwayat & cetak ulang struk', 'i-clock', () => openDialog(HistoryDialog), true],
    [2, 'Pelunasan utang', 'i-cash', () => openDialog(DebtsDialog), can('pos.debt_settle')],
    [3, 'Retur / tukar barang', 'i-undo', () => openDialog(AskSaleDialog, { title: 'Retur / Tukar Barang', next: 'return' }), can('pos.return')],
    [4, 'Pembatalan transaksi', 'i-trash', () => openDialog(AskSaleDialog, { title: 'Pembatalan Transaksi', next: 'void' }), can('pos.void')],
    [5, 'Buka bahan (racikan)', 'i-cup', () => openDialog(IngredientDialog), can('ingredient.open')],
    [6, 'Kas keluar / masuk laci', 'i-cash', () => openDialog(CashDialog), can('pos.cash')],
    [7, 'Tutup shift', 'i-out', () => openDialog(CloseShiftDialog, {}), true],
    [8, 'Keluar', 'i-user', askLogout, true],
  ];
  const run = (n) => {
    const it = items.find((x) => x[0] === n);
    if (!it || !it[4]) return;
    closeDialog(dlgId);
    it[3]();
  };
  const onKey = (e) => { if (/^[1-8]$/.test(e.key)) { run(+e.key); return true; } return false; };
  return html`<${Dialog} title="Lainnya" width=${480} onClose=${() => closeDialog(dlgId)} onKey=${onKey} initialFocus="button[data-n]:not([disabled])" class="overlay menu">
    <div class="grid gap-2">${items.map(([n, label, ic, , ok]) => html`<button type="button" class="btn min-h-ctl-lg justify-start rounded" data-n=${n} disabled=${!ok} title=${ok ? '' : 'Tidak punya izin'} onClick=${() => run(n)}>
      <kbd>${n}</kbd><${Icon} name=${ic} />${label}</button>`)}</div><//>`;
}

async function askLogout() {
  if (S.lines.length && !(await confirmBox('Keluar', 'Keranjang masih berisi barang. Keranjang tetap tersimpan dan muncul lagi saat Anda masuk.', 'KELUAR'))) { focusScan(); return; }
  logout();
}

// ---------------- 6a Riwayat ----------------
function HistoryDialog({ dlgId }) {
  const [q, setQ] = useState('');
  const [tab, setTab] = useState('sales');
  const todayIso = new Date(Date.now() - new Date().getTimezoneOffset() * 60000).toISOString().slice(0, 10);
  const [from, setFrom] = useState(todayIso);
  const [to, setTo] = useState(todayIso);
  const [who, setWho] = useState('all'); // all = semua kasir, mine = hanya saya
  const [method, setMethod] = useState('');
  const [pg, setPg] = useState(1);
  const [tot, setTot] = useState(0);
  const [rows, setRows] = useState(null);
  const [sel, setSel] = useState(0);
  const [err, setErr] = useState('');
  const tb = useRef();
  const debt = tab === 'debt';
  const searching = q.trim() !== '';
  const pages = Math.max(1, Math.ceil(tot / 50));
  useEffect(() => {
    let live = true;
    const t = setTimeout(async () => {
      try {
        // Saat mengetik nomor/nama, pencarian meliputi semua tanggal.
        const p = new URLSearchParams({ page: pg, q: q.trim(), cashier: who === 'mine' ? 'mine' : '', method });
        if (searching) p.set('all_dates', '1'); else { p.set('from', from); p.set('to', to); }
        if (!debt) p.set('scope', 'all');
        const r = await api.get((debt ? '/kasir/debt-payments?' : '/kasir/sales?') + p.toString());
        if (!live) return;
        setRows(r.items); setTot(r.total); setSel(0); setErr('');
      } catch (e) { if (live) setErr(e.message); }
    }, searching ? 250 : 0);
    return () => { live = false; clearTimeout(t); };
  }, [q, tab, from, to, pg, who, method]);
  useEffect(() => { setPg(1); }, [q, from, to, tab, who, method]);
  useEffect(() => { const r = tb.current && tb.current.querySelector('tr.sel'); if (r) r.scrollIntoView({ block: 'nearest' }); }, [sel, rows]);
  const cur = () => rows && rows[sel];
  const reprint = async () => {
    const s = cur();
    if (!s || !can('pos.reprint')) return;
    try {
      const rc = await api.get(debt ? `/kasir/debt-payments/${s.id}/receipt?reprint=1` : `/kasir/sales/${s.id}/receipt?reprint=1`);
      if (await printReceipt(rc)) showLast('ok', 'Struk ' + s.number + ' dicetak ulang', null, 4000);
    } catch (e) { setErr(e.message); }
  };
  const go = (next) => { const s = cur(); if (s) { closeDialog(dlgId); openSale(next, s.id); } };
  const onKey = (e) => {
    if (e.key === 'ArrowDown') { setSel((x) => Math.min((rows || []).length - 1, x + 1)); return true; }
    if (e.key === 'ArrowUp') { setSel((x) => Math.max(0, x - 1)); return true; }
    if (e.key === 'Enter') { reprint(); return true; }
    return false;
  };
  const switchTab = (t) => { setTab(t); setRows(null); setMethod(''); };
  const today = todayIso;
  const colspan = 6;
  return html`<${Dialog} title="Riwayat Struk" width=${920} onClose=${() => closeDialog(dlgId)} onKey=${onKey} class="overlay"
    actions=${html`${!debt && can('pos.return') && html`<${Button} id="hret" onClick=${() => go('return')}>Retur / tukar<//>`}
      ${!debt && can('pos.void') && html`<${Button} id="hvoid" onClick=${() => go('void')}>Batalkan<//>`}
      <${Button} variant="primary" id="hprint" icon="i-print" disabled=${!can('pos.reprint')} onClick=${reprint}>CETAK ULANG <kbd>Enter</kbd><//>`}>
    <div class="flex gap-2"><button type="button" id="htab-sales" class=${'btn rounded ' + (!debt ? 'btn-primary' : '')} onClick=${() => switchTab('sales')}>Struk penjualan</button>
      <button type="button" id="htab-debt" class=${'btn rounded ' + (debt ? 'btn-primary' : '')} onClick=${() => switchTab('debt')}>Struk pelunasan utang</button></div>
    <div class="flex flex-wrap items-center gap-2 text-sm">Dari <input type="date" name="hfrom" class="input h-ctl-sm w-auto" value=${from} max=${to} disabled=${searching} onInput=${(e) => e.target.value && setFrom(e.target.value)} />
      sampai <input type="date" name="hto" class="input h-ctl-sm w-auto" value=${to} min=${from} disabled=${searching} onInput=${(e) => e.target.value && setTo(e.target.value)} />
      <select name="hwho" class="input h-ctl-sm w-auto" value=${who} onChange=${(e) => setWho(e.target.value)} aria-label="Kasir"><option value="all">Semua kasir</option><option value="mine">Hanya saya</option></select>
      <select name="hmethod" class="input h-ctl-sm w-auto" value=${method} onChange=${(e) => setMethod(e.target.value)} aria-label="Cara bayar"><option value="">Semua cara bayar</option><option value="cash">Tunai</option><option value="qris">QRIS</option><option value="transfer">Transfer</option>${!debt && html`<option value="debt">Utang</option>`}</select>
      <span class="ml-auto text-ink-3">${tot} struk · halaman ${pg} dari ${pages}</span>
      <button type="button" class="btn btn-sm" id="hprev" disabled=${pg <= 1} onClick=${() => setPg(pg - 1)}>◀</button>
      <button type="button" class="btn btn-sm" id="hnext" disabled=${pg >= pages} onClick=${() => setPg(pg + 1)}>▶</button></div>
    <input name="q" class="input input-lg" placeholder=${debt ? 'Ketik nomor pelunasan atau nama pengutang' : 'Ketik atau scan nomor struk, nama member atau pengutang'} autocomplete="off" data-noenter="1" value=${q} onInput=${(e) => setQ(e.target.value)} />
    ${searching && html`<div class="text-sm text-ink-3">Pencarian meliputi semua tanggal. Kosongkan kolom cari untuk kembali memakai tanggal di atas.</div>`}
    ${debt ? html`<div class="max-h-[52vh] overflow-auto rounded border border-line"><table class="tbl"><thead class="sticky top-0 bg-canvas"><tr><th>Waktu</th><th>Nomor</th><th>Pengutang</th><th>Cara bayar</th><th>Kasir</th><th class="num">Total</th></tr></thead>
      <tbody id="hrows" ref=${tb}>${rows == null ? html`<tr><td colspan=${colspan}><${Spinner} /></td></tr>` : rows.length ? rows.map((s, i) => html`<tr key=${s.id} data-i=${i}
        class=${'cursor-pointer ' + (i === sel ? 'sel bg-select' : 'hover:bg-canvas')} onClick=${() => setSel(i)} onDblClick=${reprint}>
        <td>${dateShort(s.created_at)} ${clock(s.created_at)}</td><td>${s.number}</td><td>${s.customer_name}</td><td>${s.method === 'cash' ? 'Tunai' : s.method === 'qris' ? 'QRIS' : 'Transfer'}</td><td>${s.cashier} · ${s.station}</td><td class="num">${rupiah(s.total)}</td></tr>`) : html`<tr><td colspan=${colspan} class="text-ink-3">Tidak ada pelunasan yang cocok.</td></tr>`}</tbody></table></div>` : html`
    <div class="max-h-[52vh] overflow-auto rounded border border-line"><table class="tbl"><thead class="sticky top-0 bg-canvas"><tr><th>Jam</th><th>Struk</th><th>Cara bayar</th><th>Kasir</th><th class="num">Total</th><th>Status</th></tr></thead>
      <tbody id="hrows" ref=${tb}>${rows == null ? html`<tr><td colspan=${colspan}><${Spinner} /></td></tr>` : rows.length ? rows.map((s, i) => html`<tr key=${s.id} data-i=${i}
        class=${'cursor-pointer ' + (i === sel ? 'sel bg-select' : 'hover:bg-canvas')} onClick=${() => setSel(i)} onDblClick=${reprint}>
        <td>${s.created_at.slice(0, 10) === today ? clock(s.created_at) : dateShort(s.created_at) + ' ' + clock(s.created_at)}</td><td>${s.number}</td><td>${payLabel(s)}</td><td>${s.cashier} · ${s.station}</td>
        <td class="num">${rupiah(s.total)}</td><td>${statusBadges(s)}</td></tr>`) : html`<tr><td colspan=${colspan} class="text-ink-3">Tidak ada transaksi yang cocok.</td></tr>`}</tbody></table></div>`}
    <${Err} msg=${err} /><//>`;
}

function openSale(next, id) { openDialog(next === 'void' ? VoidDialog : ReturnDialog, { saleId: id }); }

// Minta nomor struk lalu lanjut ke retur/pembatalan.
function AskSaleDialog({ dlgId, title, next }) {
  const [v, setV] = useState('');
  const [err, setErr] = useState('');
  const go = async () => {
    const n = v.trim();
    if (!n) { setErr('Ketik nomor struk'); return; }
    try {
      const list = await api.get('/kasir/sales?q=' + encodeURIComponent(n));
      const hit = list.find((s) => s.number === n) || (list.length === 1 ? list[0] : null);
      if (!hit) { setErr(list.length ? 'Ada beberapa struk yang cocok. Ketik nomor lengkap.' : /(^|-)LN-/i.test(n) ? n + ' adalah struk pelunasan utang. Batalkan lewat nomor struk utang asalnya (yang dilunasi), bukan nomor pelunasan.' : 'Struk ' + n + ' tidak ditemukan'); beep('error'); return; }
      closeDialog(dlgId);
      openSale(next, hit.id);
    } catch (e) { setErr(e.message); }
  };
  return html`<${Dialog} title=${title} onClose=${() => closeDialog(dlgId)} class="overlay"
    actions=${html`<${Button} variant="primary" data-primary id="sgo" onClick=${go}>LANJUT <kbd>Enter</kbd><//>`}>
    <label class="field"><span>Nomor struk asal (ketik atau scan)</span><input name="n" class="input input-lg" autocomplete="off" value=${v} onInput=${(e) => setV(e.target.value)} /></label>
    <${Err} msg=${err} /><//>`;
}

// Kolom alasan dengan pilihan cepat.
function ReasonField({ value, onChange, choices, inputRef }) {
  return html`<div class="grid gap-2"><div class="chips flex flex-wrap gap-2">${choices.map((r) => html`<button type="button" class=${'btn btn-sm ' + (value === r ? 'on' : '')} data-r=${r}
      onClick=${() => { onChange(r); if (inputRef && inputRef.current) inputRef.current.focus(); }}>${r}</button>`)}</div>
    <label class="field"><span>Alasan (wajib)</span><input ref=${inputRef} name="reason" class="input" autocomplete="off" value=${value} onInput=${(e) => onChange(e.target.value)} /></label></div>`;
}

// Cara bayar Tunai/QRIS/Transfer + uang diterima (pelunasan & tukar barang).
function PayBlock({ total, st, setSt, cashRef, donatable }) {
  const rd = cashRounding(total);
  const dn = donatable ? donationFor(total + rd) : 0;
  const don = st.donate ? dn : 0;
  return html`<div class="grid gap-3"><${MethodButtons} value=${st.method} only=${['cash', 'qris', 'transfer']} onChange=${(m) => { setSt({ ...st, method: m }); if (m === 'cash') setTimeout(() => cashRef.current && cashRef.current.focus(), 0); }} />
    ${st.method === 'cash' ? html`<div class="pb-cash grid gap-3"><label class="field"><span>Uang diterima</span><${MoneyInput} inputRef=${cashRef} name="pcash" size="lg" value=${st.cash} onValue=${(v) => setSt({ ...st, cash: v })} /></label>
      ${rd > 0 && html`<div class="text-sm text-ink-2 pb-round">Dibulatkan ke atas: <b>${rupiah(total + rd)}</b> (pembulatan +${rupiah(rd)})</div>`}
      ${dn > 0 && html`<button type="button" class=${'btn pb-donbtn ' + (st.donate ? 'on' : '')} aria-pressed=${!!st.donate} onClick=${() => { setSt({ ...st, donate: !st.donate }); if (cashRef.current) cashRef.current.focus(); }}>${st.donate ? '✓ ' : ''}Donasi ${rupiah(dn)}</button>`}
      ${don > 0 && html`<div class="pb-don text-sm text-ink-2">Dibayar: <b>${rupiah(total + rd + don)}</b> (termasuk donasi ${rupiah(don)})</div>`}
      <${ChangeBox} cash=${st.cash} total=${total + rd + don} /></div>` : html`<div class="msg msg-warn pb-non">Pastikan pembayaran sudah masuk sebelum lanjut.</div>`}</div>`;
}
const payOk = (st, total, donatable) => st.method !== 'cash' || (st.cash || 0) >= cashDue(total) + (donatable && st.donate ? donationFor(cashDue(total)) : 0);
const payValue = (st) => ({ method: st.method, cash_received: st.method === 'cash' ? st.cash || 0 : 0 });
const payKeys = (e, st, setSt) => {
  if (e.target.tagName === 'INPUT' && e.target.type !== 'checkbox' && !e.altKey) return false;
  const dk = e.altKey ? ({ Digit1: '1', Digit2: '2', Digit3: '3' }[e.code] || e.key) : e.key;
  const m = { 1: 'cash', 2: 'qris', 3: 'transfer' }[dk];
  if (m) { setSt({ ...st, method: m }); return true; }
  return false;
};

// ---------------- 6b Pelunasan utang ----------------
function DebtsDialog({ dlgId }) {
  const [q, setQ] = useState('');
  const [groups, setGroups] = useState(null);
  const [g, setG] = useState(null);
  const [on, setOn] = useState({});
  const [st, setSt] = useState({ method: 'cash', cash: null });
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const cashRef = useRef();
  const pick = (grp) => {
    const o = {}; grp.debts.forEach((x) => { o[x.id] = true; });
    setOn(o); setG(grp);
    setTimeout(() => cashRef.current && cashRef.current.focus(), 0);
  };
  useEffect(() => {
    const v = q.trim();
    setG(null);
    if (v.length < 2) { setGroups(null); return undefined; }
    const t = setTimeout(async () => {
      try {
        const list = await api.get('/kasir/debts?q=' + encodeURIComponent(v));
        setGroups(list);
        if (list.length === 1 && list[0].name.toLowerCase() === v.toLowerCase()) pick(list[0]);
      } catch (e) { setErr(e.message); }
    }, 250);
    return () => clearTimeout(t);
  }, [q]);
  const total = g ? g.debts.filter((x) => on[x.id]).reduce((a, x) => a + x.amount, 0) : 0;
  const settle = async () => {
    const ids = g ? g.debts.filter((x) => on[x.id]).map((x) => x.id) : [];
    if (!ids.length) { setErr('Pilih utang yang dilunasi'); return; }
    if (!payOk(st, total, true)) { setErr('Uang diterima kurang'); return; }
    setBusy(true);
    try {
      const v = payValue(st);
      const r = await api.post('/kasir/debts/settle', { debt_ids: ids, method: v.method, cash_received: v.cash_received, donation: v.method === 'cash' && !!st.donate && donationFor(cashDue(total)) > 0 });
      closeDialog(dlgId);
      beep('done');
      const change = r.payment.change || 0;
      showLast('ok', `Utang ${g.name} lunas ${rupiah(r.payment.total)}${change ? ' · kembalian ' + rupiah(change) : ''}`);
      await printReceipt(r.receipt);
    } catch (e) { setBusy(false); setErr(e.message); }
  };
  const onKey = (e) => {
    if (e.key === 'Enter' && !g && groups && groups.length && e.target.name === 'q') { pick(groups[0]); return true; }
    if (g && e.key === 'Enter' && e.target.name !== 'q') { settle(); return true; }
    return g ? payKeys(e, st, setSt) : false;
  };
  return html`<${Dialog} title="Pelunasan Utang" width=${720} onClose=${() => closeDialog(dlgId)} onKey=${onKey} class="overlay">
    <label class="field"><span>Nama atau nomor HP pengutang</span><input name="q" class="input" autocomplete="off" data-noenter="1" value=${q} onInput=${(e) => setQ(e.target.value)} /></label>
    ${!g && groups && html`<div id="dgroups" class="grid gap-2">${groups.length ? groups.map((x) => html`<button type="button" class="btn justify-between rounded" onClick=${() => pick(x)}>
      <span><b>${x.name}</b> ${x.phone || ''}</span><span>${x.debts.length} utang · <b>${rupiah(x.total)}</b></span></button>`) : html`<div class="text-ink-3">Tidak ada utang yang belum lunas atas nama itu.</div>`}</div>`}
    ${g && html`<div id="dsel" class="grid gap-3 motion-safe:animate-fade-in">
      <div class="msg msg-ok">${g.name}${g.phone ? ' · ' + g.phone : ''}</div>
      <table class="tbl"><thead><tr><th></th><th>Tanggal</th><th>Struk</th><th class="num">Nilai</th></tr></thead><tbody id="drows">
        ${g.debts.map((x) => html`<tr><td><input type="checkbox" class="h-5 w-5 accent-primary" checked=${!!on[x.id]} onChange=${(e) => setOn({ ...on, [x.id]: e.target.checked })} /></td>
          <td>${dateShort(x.created_at)}</td><td>${x.number}</td><td class="num">${rupiah(x.amount)}</td></tr>`)}</tbody></table>
      <div class="text-sm text-ink-2">Setiap utang dilunasi penuh, tidak bisa dicicil.</div>
      <div class="flex items-baseline justify-between"><span class="text-lg">Total dilunasi</span><b class="text-xl" id="dtotal">${rupiah(total)}</b></div>
      <${PayBlock} total=${total} st=${st} setSt=${setSt} cashRef=${cashRef} donatable=${true} />
      <button type="button" id="dgo" class="btn btn-primary min-h-pay w-full rounded-[18px] text-lg font-bold" disabled=${!total || !payOk(st, total, true) || busy} onClick=${settle}>LUNASI & CETAK STRUK <kbd>Enter</kbd></button>
    </div>`}
    <${Err} msg=${err} /><//>`;
}

// ---------------- 6c Retur / tukar ----------------
const RET_REASONS = ['Rusak/cacat', 'Kedaluwarsa', 'Salah beli'];
function ReturnDialog({ dlgId, saleId }) {
  const [sale, setSale] = useState(null);
  const [rows, setRows] = useState({}); // id -> {on, qty, cond}
  const [reason, setReason] = useState('');
  const [pv, setPv] = useState(null);
  const [err, setErr] = useState('');
  const reasonRef = useRef();
  useEffect(() => {
    api.get('/kasir/sales/' + saleId).then((s) => {
      if (s.status === 'void') { setErr('Transaksi ' + s.number + ' sudah dibatalkan'); return; }
      const items = (s.items || []).filter((it) => it.returnable > 0);
      if (!items.length) { setErr('Semua barang di struk ' + s.number + ' sudah diretur'); return; }
      const r = {}; items.forEach((it) => { r[it.id] = { on: false, qty: '', cond: it.product_kind === 'recipe' ? 'damaged' : 'sellable' }; });
      setRows(r); setSale({ ...s, items });
      setTimeout(() => { const c = document.querySelector('dialog .rc'); if (c) c.focus(); }, 0);
    }).catch((e) => setErr(e.message));
  }, []);
  const read = () => {
    if (!sale) return [];
    const out = [];
    for (const it of sale.items) {
      const r = rows[it.id];
      const per = it.open_price ? it.price_per || 1 : 1;
      const qty = Math.round((parseFloat(String(r.qty).replace(/\./g, '').replace(',', '.')) || 0) * per);
      if (r.on && qty > 0) out.push({ sale_item_id: it.id, qty: Math.min(qty, it.returnable), condition: r.cond, _over: qty > it.returnable });
    }
    return out;
  };
  const strip = (x) => ({ sale_item_id: x.sale_item_id, qty: x.qty, condition: x.condition });
  useEffect(() => {
    const its = read();
    if (!sale || !its.length) { setPv(null); return undefined; }
    const t = setTimeout(async () => {
      try { setPv(await api.post('/kasir/returns/preview', { sale_id: sale.id, reason: reason || '-', items: its.map(strip), settlement: 'refund_cash' })); setErr(''); } catch (e) { setErr(e.message); }
    }, 200);
    return () => clearTimeout(t);
  }, [rows]);
  const setRow = (it, patch) => {
    const cur = rows[it.id];
    const n = { ...cur, ...patch };
    if ('on' in patch) n.qty = patch.on ? (cur.qty || (it.open_price ? openQtyText(it.returnable, it.price_per || 1, '') : String(it.returnable))) : '';
    if ('qty' in patch) n.on = !!patch.qty;
    setRows({ ...rows, [it.id]: n });
  };
  const validate = () => {
    const its = read();
    if (!its.length) { setErr('Centang barang dan isi jumlah yang dikembalikan'); beep('error'); return null; }
    if (its.some((x) => x._over)) { setErr('Jumlah kembali melebihi sisa yang bisa diretur'); beep('error'); return null; }
    if (!reason.trim()) { setErr('Alasan retur wajib diisi'); beep('error'); reasonRef.current.focus(); return null; }
    return its.map(strip);
  };
  const refund = async () => {
    const its = validate();
    if (!its) return;
    try {
      const p = await api.post('/kasir/returns/preview', { sale_id: sale.id, reason: reason.trim(), items: its, settlement: 'refund_cash' });
      const msg = p.debt_open
        ? html`Utang berkurang <b>${rupiah(p.debt_reduce)}</b>.${p.store_refunds ? html` Kembalikan tunai <b>${rupiah(p.store_refunds + (p.refund_rounding || 0))}</b> ke pembeli.` : ''}`
        : html`Kembalikan <b>${rupiah(p.store_refunds + (p.refund_rounding || 0))}</b> tunai ke pembeli${p.refund_rounding ? ` (dibulatkan ke atas dari ${rupiah(p.store_refunds)})` : ''}.`;
      if (!(await confirmBox('Proses Retur', html`<div class="text-lg">${msg}</div>`, 'PROSES RETUR'))) return;
      const r = await api.post('/kasir/returns', { sale_id: sale.id, reason: reason.trim(), items: its, settlement: 'refund_cash' });
      closeDialog(dlgId);
      beep('done');
      showLast('ok', `Retur ${r.return.number}${r.cash_out ? ' · kembalikan tunai ' + rupiah(r.cash_out) : ''}`);
      await printReceipt(r.receipt);
    } catch (e) { setErr(e.message); }
  };
  const exchange = () => {
    const its = validate();
    if (!its) return;
    closeDialog(dlgId);
    openDialog(ExchangeDialog, { sale, retItems: its, reason: reason.trim() });
  };
  const onKey = (e) => {
    if (e.target.tagName === 'INPUT' && e.target.type !== 'checkbox') return false;
    if (e.key === '1') { refund(); return true; }
    if (e.key === '2') { exchange(); return true; }
    return false;
  };
  const rv = pv ? (pv.lines || []).reduce((a, l) => a + (l.vat_amount || 0), 0) : 0;
  return html`<${Dialog} title=${'Retur · Struk ' + (sale ? sale.number : '…')} width=${860} onClose=${() => closeDialog(dlgId)} onKey=${onKey} class="overlay">
    ${!sale && !err && html`<div class="flex items-center gap-2 text-ink-3"><${Spinner} /> Memuat struk…</div>`}
    ${sale && html`<div class="text-sm text-ink-2">Pilih barang yang dikembalikan</div>
    <div class="max-h-[34vh] overflow-auto rounded border border-line"><table class="tbl ret-table"><thead class="sticky top-0 bg-canvas"><tr><th></th><th>Barang</th><th class="num">Sisa</th><th class="num">Kembali</th><th>Kondisi</th></tr></thead><tbody>
      ${sale.items.map((it) => { const r = rows[it.id]; return html`<tr key=${it.id}>
        <td><input type="checkbox" class="rc h-5 w-5 accent-primary" checked=${r.on} onChange=${(e) => setRow(it, { on: e.target.checked })} /></td>
        <td>${it.name}${!it.open_price && it.factor > 1 ? html` <span class="text-ink-3">${it.unit_name}</span>` : ''}<br />
          <span class="text-sm text-ink-3">dibayar ${rupiah(it.net + (it.vat_amount || 0))} untuk ${qtyOf(it, it.qty)}${it.vat_amount ? ` (termasuk PPN ${rupiah(it.vat_amount)})` : ''}</span></td>
        <td class="num">${qtyOf(it, it.returnable)}</td>
        <td class="num"><input class="rq input h-ctl-sm w-20 text-right" inputmode="decimal" autocomplete="off" value=${r.qty} onInput=${(e) => setRow(it, { qty: e.target.value })} /></td>
        <td>${it.product_kind === 'recipe' ? html`<span class="text-sm text-ink-3">Racikan dicatat rusak</span>` : it.product_kind === 'coin' ? '-'
          : html`<select class="rk input h-ctl-sm" value=${r.cond} onChange=${(e) => setRow(it, { cond: e.target.value })}><option value="sellable">Layak jual</option><option value="damaged">Rusak</option></select>`}</td></tr>`; })}
    </tbody></table></div>
    <${ReasonField} value=${reason} onChange=${setReason} choices=${RET_REASONS} inputRef=${reasonRef} />
    <div class="flex items-baseline justify-between"><span class="text-lg">Nilai barang dikembalikan ${rv ? html`<span class="text-sm text-ink-3" id="rvat">termasuk PPN ${rupiah(rv)}</span>` : ''}</span><b class="text-xl" id="rtotal">${rupiah(pv ? pv.return_total : 0)}</b></div>
    ${pv && pv.debt_open && html`<div class="msg msg-warn" id="rdebt">Transaksi ini masih utang. Nilai retur mengurangi utang <b>${rupiah(pv.debt_reduce)}</b>${pv.store_refunds ? `, sisanya dikembalikan tunai ${rupiah(pv.store_refunds)}` : ''}.</div>`}
    <div class="grid grid-cols-2 gap-2">
      <${Button} id="rcash" class="min-h-act rounded" onClick=${refund}><kbd>1</kbd> ${pv && pv.debt_open ? 'KURANGI UTANG' : 'UANG KEMBALI (tunai)'}<//>
      <${Button} id="rex" class="min-h-act rounded" onClick=${exchange}><kbd>2</kbd> TUKAR BARANG<//></div>`}
    <${Err} msg=${err} /><//>`;
}

function ExchangeDialog({ dlgId, sale, retItems, reason }) {
  const [lines, setLines] = useState([]);
  const [pv, setPv] = useState(null);
  const [st, setSt] = useState({ method: 'cash', cash: null });
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const cashRef = useRef();
  const goRef = useRef();
  const justAdded = useRef(false);
  useEffect(() => {
    (async () => {
      try {
        setPv(await api.post('/kasir/returns/preview', { sale_id: sale.id, reason, items: retItems, settlement: 'exchange', exchange: { lines: lines.map((l) => ({ unit_id: l.unit_id, qty: l.qty })) } }));
        setErr('');
      } catch (e) { setErr(e.message); }
    })();
  }, [lines]);
  const [q, setQ] = useState('');
  const [items, setItems] = useState([]);
  const [sel, setSel] = useState(0);
  const touched = useRef(false);
  useEffect(() => {
    const v = q.trim();
    if (v.length < 2) { setItems([]); return undefined; }
    const t = setTimeout(async () => {
      try { setItems(await api.get('/kasir/products?q=' + encodeURIComponent(v))); } catch (e) { setItems([]); }
      setSel(0); touched.current = false;
    }, 150);
    return () => clearTimeout(t);
  }, [q]);
  const addResult = (r) => {
    const next = lines.map((l) => ({ ...l }));
    const add = (u, n) => {
      if (u.open) throw new Error(u.name + ' harga diisi kasir: jual lewat transaksi biasa');
      const l = next.find((x) => x.unit_id === u.unit_id);
      if (l) l.qty += n; else next.push({ unit_id: u.unit_id, qty: n, name: u.name, unit_name: u.unit_name, factor: u.factor });
    };
    if (r.type === 'bundle') r.bundle.items.forEach((it) => add(it, it.qty)); else add(r.unit, 1);
    justAdded.current = true;
    setLines(next);
  };
  const pick = async (it) => {
    try {
      addResult(it.type === 'bundle' ? { type: 'bundle', bundle: (await api.get('/kasir/bundles/' + it.bundle_id)).bundle } : { unit: await api.get('/kasir/units/' + it.unit_id) });
      setQ(''); setItems([]); setErr('');
    } catch (e) { beep('error'); setErr(e.message); }
  };
  // Enter: kode/barcode persis -> langsung masuk (scanner); bila tidak ada, pakai hasil cari yang disorot.
  const scan = async (code) => {
    if (touched.current && items[sel]) { await pick(items[sel]); return; }
    try {
      addResult(await api.get('/kasir/lookup/' + encodeURIComponent(code)));
      setQ(''); setItems([]); setErr('');
    } catch (e) {
      if (e.status === 404 && items.length) { await pick(items[sel] || items[0]); return; }
      beep('error'); setErr(e.status === 404 ? 'Barang tidak ditemukan. Ketik nama barang untuk mencari.' : e.message);
    }
  };
  const pays = pv && pv.customer_pays > 0;
  // Setelah barang pengganti masuk: fokus ke kolom uang bila ada selisih, atau ke tombol proses bila tidak.
  useEffect(() => {
    if (!justAdded.current || !pv || !lines.length) return;
    justAdded.current = false;
    setTimeout(() => { const r = pv.customer_pays > 0 ? cashRef : goRef; if (r.current) r.current.focus(); }, 0);
  }, [pv]);
  const go = async () => {
    if (!lines.length) { setErr('Pilih barang pengganti dulu'); return; }
    if (pays && !payOk(st, pv.customer_pays)) { setErr('Uang diterima kurang'); return; }
    setBusy(true);
    const ex = { lines: lines.map((l) => ({ unit_id: l.unit_id, qty: l.qty })) };
    if (pays) ex.payment = payValue(st);
    try {
      const r = await api.post('/kasir/returns', { sale_id: sale.id, reason, items: retItems, settlement: 'exchange', exchange: ex });
      closeDialog(dlgId);
      beep('done');
      showLast('ok', `Tukar barang ${r.return.number}${r.cash_out ? ' · kembalikan tunai ' + rupiah(r.cash_out) : ''}`);
      await printReceipt(r.receipt);
    } catch (e) { setBusy(false); setErr(e.message); }
  };
  const onKey = (e) => {
    if (e.target.name === 'scan' && items.length && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) { touched.current = true; setSel((i) => Math.max(0, Math.min(items.length - 1, i + (e.key === 'ArrowDown' ? 1 : -1)))); return true; }
    if (e.key === 'Enter' && e.target.name === 'scan') { const v = e.target.value.trim(); if (v) scan(v); return true; }
    if (e.key === 'Enter' && e.target.name === 'pcash') { go(); return true; }
    return pays ? payKeys(e, st, setSt) : false;
  };
  const pl = pv && pv.exchange ? pv.exchange.lines : [];
  return html`<${Dialog} title=${'Tukar Barang · Struk ' + sale.number} width=${860} onClose=${() => closeDialog(dlgId)} onKey=${onKey} class="overlay">
    <input name="scan" class="input input-lg" placeholder="Scan barcode atau ketik nama barang pengganti" autocomplete="off" data-noenter="1" value=${q} onInput=${(e) => setQ(e.target.value)} />
    ${items.length > 0 && html`<div id="xsug" class="list grid max-h-[26vh] gap-1 overflow-auto rounded border border-line p-1">${items.map((it, i) => html`<div key=${i} onClick=${() => pick(it)} onMouseMove=${() => { if (i !== sel) { setSel(i); touched.current = true; } }}
      class=${'flex min-h-ctl cursor-pointer items-center justify-between gap-3 rounded px-3 py-1 ' + (i === sel ? 'sel bg-select' : '')}><span>${it.type === 'bundle' ? html`<${Badge} kind="promo">PAKET<//> <b>${it.name}</b>` : html`<b>${it.name}</b> · ${unitLabel(it.unit_name, it.factor)}`}</span><span class="font-bold">${rupiah(it.price)}</span></div>`)}</div>`}
    <div class="max-h-[30vh] overflow-auto rounded border border-line"><table class="tbl"><thead><tr><th>Barang pengganti</th><th class="num">Jml</th><th class="num">Subtotal</th><th></th></tr></thead><tbody id="xrows">
      ${lines.length ? lines.map((l, i) => html`<tr key=${l.unit_id} class="motion-safe:animate-row-in"><td>${l.name}${l.factor > 1 ? html` <span class="text-ink-3">${l.unit_name}</span>` : ''}</td><td class="num">${num(l.qty)}</td>
        <td class="num">${pl[i] ? num(pl[i].net + (pl[i].vat_amount || 0)) : '…'}</td><td class="w-12"><button type="button" class="btn btn-sm px-2" title="Hapus" onClick=${() => setLines(lines.filter((_, j) => j !== i))}><${Icon} name="i-trash" /></button></td></tr>`)
        : html`<tr><td colspan="4" class="text-ink-3">Scan atau cari barang pengganti.</td></tr>`}</tbody></table></div>
    ${pv && pv.exchange && pv.exchange.vat_amount > 0 && html`<div class="text-sm text-ink-2" id="xvat">Subtotal sudah termasuk ${pv.exchange.vat_label || 'PPN'} ${rupiah(pv.exchange.vat_amount)}. Nilai barang dikembalikan juga sudah termasuk PPN.</div>`}
    <div class="grid gap-1">
      <div class="flex justify-between"><span>Nilai barang dikembalikan</span><span id="xret">${pv ? rupiah(pv.return_total) : '…'}</span></div>
      <div class="flex justify-between"><span>Nilai barang pengganti</span><span id="xnew">${rupiah(pv ? pv.exchange_total : 0)}</span></div>
      ${pv && !pays && !pv.debt_reduce && !(pv.store_refunds + (pv.refund_rounding || 0)) ? html`<div class="border-t border-line pt-2 text-lg font-bold" id="xlabel">Tidak ada selisih</div>` : html`<div class="flex items-baseline justify-between border-t border-line pt-2"><span class="text-lg font-bold" id="xlabel">${!pv || pays ? 'PEMBELI BAYAR' : pv.debt_reduce ? 'UTANG BERKURANG' : 'KEMBALIKAN TUNAI'}</span>
        <b class="text-xl" id="xdiff">${pv ? rupiah(pays ? pv.customer_pays : pv.debt_reduce || pv.store_refunds + (pv.refund_rounding || 0)) : '…'}</b></div>`}</div>
    ${pays && html`<div id="xpay"><${PayBlock} total=${pv.customer_pays} st=${st} setSt=${setSt} cashRef=${cashRef} /></div>`}
    <${Err} msg=${err} />
    <button ref=${goRef} type="button" id="xgo" class="btn btn-primary min-h-pay w-full rounded-[18px] text-lg font-bold" disabled=${busy} onClick=${go}>PROSES TUKAR & CETAK STRUK</button><//>`;
}

// ---------------- 6d Pembatalan ----------------
function VoidDialog({ dlgId, saleId }) {
  const [sale, setSale] = useState(null);
  const [reason, setReason] = useState('');
  const [err, setErr] = useState('');
  const ref = useRef();
  useEffect(() => {
    api.get('/kasir/sales/' + saleId).then((s) => { setSale(s); setTimeout(() => ref.current && ref.current.focus(), 0); }).catch((e) => setErr(e.message));
  }, []);
  const effect = !sale ? '' : sale.payment_method === 'cash' ? html`Kembalikan uang tunai <b>${rupiah(sale.void_refund != null ? sale.void_refund : sale.total)}</b> ke pembeli.`
    : sale.payment_method === 'debt' ? (sale.debt_status === 'paid' ? (sale.void_refund_method && sale.void_refund_method !== 'cash' ? html`Utang sudah lunas lewat ${METHOD_LABEL[sale.void_refund_method] || sale.void_refund_method}. Uang <b>${rupiah(sale.void_refund)}</b> dikembalikan di luar aplikasi ke ${sale.debt_customer || 'pembeli'}.` : html`Utang sudah lunas. Kembalikan uang tunai <b>${rupiah(sale.void_refund != null ? sale.void_refund : sale.total)}</b> ke ${sale.debt_customer || 'pembeli'}.`) : html`Utang ${sale.debt_customer || ''} <b>${rupiah(sale.total)}</b> dihapus.`)
      : html`Uang ${METHOD_LABEL[sale.payment_method] || ''} <b>${rupiah(sale.total)}</b> dikembalikan di luar aplikasi.`;
  const go = async () => {
    const why = reason.trim();
    if (!why) { setErr('Alasan pembatalan wajib diisi'); beep('error'); ref.current.focus(); return; }
    if (!(await confirmBox('Batalkan transaksi ' + sale.number + '?', html`<div class="text-lg">${effect}</div>`, 'YA, BATALKAN', true))) return;
    try {
      const r = await api.post(`/kasir/sales/${sale.id}/void`, { reason: why });
      closeDialog(dlgId);
      beep('done');
      showLast('ok', `Transaksi ${sale.number} dibatalkan${r.cash_out ? ' · kembalikan tunai ' + rupiah(r.cash_out) : ''}`);
      await printReceipt(r.receipt);
    } catch (e) { setErr(e.message); }
  };
  const blocked = sale && (sale.status === 'void' || sale.return_count > 0);
  return html`<${Dialog} title=${'Pembatalan · Struk ' + (sale ? sale.number : '…')} width=${640} onClose=${() => closeDialog(dlgId)} class="overlay">
    ${!sale && !err && html`<${Spinner} />`}
    ${sale && sale.status === 'void' && html`<div><${Badge} kind="err">DIBATALKAN<//> ${sale.void_reason || ''}</div>`}
    ${sale && sale.status !== 'void' && sale.return_count > 0 && html`<div class="msg msg-warn">Transaksi ini sudah ada retur, jadi tidak bisa dibatalkan. Gunakan Retur untuk barang yang tersisa.</div>`}
    ${sale && !blocked && html`<div class="grid gap-1">
      ${[['Waktu', `${dateShort(sale.created_at)} ${clock(sale.created_at)}`], ['Kasir', sale.cashier], ['Cara bayar', payLabel(sale)], ['Jumlah barang', `${(sale.items || []).length} baris`]].map(([k, v]) => html`<div class="flex justify-between"><span class="text-ink-2">${k}</span><span>${v}</span></div>`)}
      <div class="flex justify-between border-t border-line pt-2 text-lg font-bold"><span>Total</span><span>${rupiah(sale.total)}</span></div></div>
    <${ReasonField} value=${reason} onChange=${setReason} choices=${['Salah input', 'Pembeli batal', 'Salah cara bayar']} inputRef=${ref} />
    <button type="button" id="vgo" class="btn min-h-pay w-full rounded-[18px] border-danger bg-danger text-lg font-bold text-white hover:bg-danger" onClick=${go}>BATALKAN TRANSAKSI</button>`}
    <${Err} msg=${err} /><//>`;
}

// ---------------- 6e Tutup shift ----------------
// summary != null: shift sudah 'closing' (mis. setelah muat ulang) → langsung rekap.
export function CloseShiftDialog({ dlgId, summary }) {
  const [sum, setSum] = useState(summary || null);
  const [step, setStep] = useState(summary ? 2 : 1);
  const [closing, setClosing] = useState(!!summary);
  const [c, setC] = useState(null);
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const cRef = useRef(); const closeRef = useRef();
  const resume = async () => {
    if (closing) {
      try { await api.post('/kasir/shift/resume'); } catch (e) { setErr(e.message); return; }
      if (S.shift) S.shift.status = 'open';
    }
    closeDialog(dlgId);
    showLast('ok', 'Shift berjalan lagi. Silakan melayani.', null, 4000);
  };
  const count = async () => {
    if (c == null) { setErr('Ketik hasil hitung uang di laci (0 jika kosong)'); beep('error'); return; }
    try {
      const s = await api.post('/kasir/shift/count', { counted_cash: c });
      if (S.shift) S.shift.status = 'closing';
      s.counted_cash = c; s.cash_diff = c - s.expected_cash;
      setSum(s); setStep(2); setClosing(true); setErr(''); emit();
    } catch (e) { setErr(e.message); }
  };
  const close = async () => {
    if (!(await confirmBox('Tutup shift dan keluar?', html`<div class="text-lg">Hasil hitung <b>${rupiah(sum.counted_cash)}</b> akan dicatat dan Anda keluar. Ini tidak bisa diulang.</div>`, 'YA, TUTUP SHIFT', true))) return;
    setBusy(true);
    try {
      await api.post('/kasir/shift/close', { counted_cash: sum.counted_cash });
      closeAll();
      S.shift = null;
      clearCart();
      try { sessionStorage.removeItem('posmekar.kasir.cart.' + S.user.user_id); } catch (e) { /* abaikan */ }
      logout();
    } catch (e) { setBusy(false); setErr(e.message); }
  };
  const onKey = (e) => {
    if (e.key === 'Escape') { resume(); return true; }
    // Layar hasil: Enter tidak boleh menutup shift (scanner mengirim Enter); tutup hanya lewat tombol + konfirmasi.
    if (e.key === 'Enter') { if (step === 1) count(); return true; }
    return false;
  };
  if (step === 1) {
    return html`<${Dialog} key="s1" title="Tutup Shift · Langkah 1 dari 2" noClose onKey=${onKey} initialFocus=${cRef} class="overlay"
      actions=${html`<${Button} id="cback" onClick=${resume}>Kembali melayani <kbd>Esc</kbd><//><${Button} variant="primary" data-primary id="cgo" onClick=${count}>LIHAT HASIL <kbd>Enter</kbd><//>`}>
      <p>Hitung semua uang di laci, lalu ketik jumlahnya.</p>
      <label class="field"><span>Hasil hitung uang di laci</span><${MoneyInput} inputRef=${cRef} name="c" size="lg" value=${c} onValue=${setC} /></label>
      <${Err} msg=${err} /><//>`;
  }
  const diff = sum.cash_diff;
  const row = (k, v, cls = '') => html`<div class=${'flex justify-between ' + cls}><span>${k}</span><span>${v}</span></div>`;
  return html`<${Dialog} key="s2" title="Tutup Shift · Hasil" width=${640} noClose onKey=${onKey} initialFocus="#cback" class="overlay"
    actions=${html`<${Button} id="cback" onClick=${resume}>Kembali melayani <kbd>Esc</kbd><//><${Button} id="cedit" onClick=${() => { setC(sum.counted_cash); setStep(1); }}>Ubah hasil hitung<//>
      <button type="button" ref=${closeRef} id="cclose" class="btn btn-primary flex-1" disabled=${busy} onClick=${close}>TUTUP SHIFT & KELUAR</button>`}>
    <div class="grid gap-1">
      ${row('Uang modal awal', rupiah(sum.opening_cash))}${row('Penjualan tunai', '+ ' + rupiah(sum.cash_sales))}${row('Pelunasan utang tunai', '+ ' + rupiah(sum.cash_debt_payment))}
      ${sum.donation ? row('Donasi di laci (untuk disisihkan)', (sum.donation < 0 ? '− ' : '') + rupiah(Math.abs(sum.donation))) : ''}${row('Pengembalian tunai (batal/retur)', '− ' + rupiah(sum.cash_refunds))}
      ${sum.cash_in ? row('Kas masuk lain ke laci', '+ ' + rupiah(sum.cash_in)) : ''}${sum.cash_out ? row('Kas keluar dari laci', '− ' + rupiah(sum.cash_out)) : ''}${row('Seharusnya di laci', rupiah(sum.expected_cash))}${row('Hasil hitung', rupiah(sum.counted_cash))}
      <div class=${'flex justify-between rounded px-3 py-2 text-lg font-bold ' + (diff === 0 ? 'bg-success-soft text-success-ink' : 'bg-warn-soft text-warn-ink')}><span>SELISIH</span><span>${diff === 0 ? 'Pas' : diff < 0 ? 'Kurang ' + rupiah(-diff) : 'Lebih ' + rupiah(diff)}</span></div>
      ${row('QRIS (cek ke mutasi)', rupiah(sum.qris), 'text-ink-3')}${row('Transfer (cek ke mutasi)', rupiah(sum.transfer), 'text-ink-3')}${row('Utang baru', rupiah(sum.new_debt), 'text-ink-3')}
    </div>
    ${sum.first_counted_cash != null && sum.first_counted_cash !== sum.counted_cash && html`<div class="text-sm text-ink-2">Hitungan pertama ${rupiah(sum.first_counted_cash)} tetap tercatat di riwayat.</div>`}
    <${Err} msg=${err} /><//>`;
}

// ---------------- Kas keluar / masuk laci (SA 17 §4) ----------------
function CashDialog({ dlgId }) {
  const [cats, setCats] = useState(null);
  const [dir, setDir] = useState('out');
  const [cat, setCat] = useState(null);
  const [amt, setAmt] = useState(null);
  const [note, setNote] = useState('');
  const [list, setList] = useState([]);
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const amtRef = useRef();
  const load = () => api.get('/kasir/cash').then((r) => setList(r.items)).catch(() => {});
  useEffect(() => { api.get('/kasir/cash/categories').then(setCats).catch((e) => setErr(e.message)); load(); }, []);
  const shown = (cats || []).filter((c) => (dir === 'out' ? c.kind === 'expense' : c.kind === 'income' || c.kind === 'capital'));
  const choose = (c) => { setCat(c); setErr(''); setTimeout(() => amtRef.current && amtRef.current.focus(), 0); };
  const lain = cat && /^lain-lain$/i.test(cat.name);
  const save = async () => {
    if (busy) return;
    if (!cat) { setErr('Pilih untuk apa uangnya'); beep('error'); return; }
    if (!(amt > 0)) { setErr('Ketik jumlah uang'); beep('error'); if (amtRef.current) amtRef.current.focus(); return; }
    if (lain && !note.trim()) { setErr('Tulis catatan untuk Lain-lain'); beep('error'); return; }
    const word = dir === 'out' ? 'keluar dari' : 'masuk ke';
    if (!(await confirmBox(dir === 'out' ? 'Catat kas keluar?' : 'Catat kas masuk?', html`<div class="text-lg">Uang <b>${rupiah(amt)}</b> ${word} laci untuk <b>${cat.name}</b>${note.trim() ? ' (' + note.trim() + ')' : ''}.</div>`, dir === 'out' ? 'YA, KAS KELUAR' : 'YA, KAS MASUK'))) return;
    setBusy(true);
    try {
      const r = await api.post('/kasir/cash', { direction: dir, category_id: cat.id, amount: amt, note: note.trim() });
      showLast('ok', `${r.number}: ${rupiah(amt)} ${word} laci (${cat.name}). Ikut dihitung saat tutup shift.`, null, 5000);
      setAmt(null); setNote(''); setCat(null); setErr('');
      load();
    } catch (e) { setErr(e.message); } finally { setBusy(false); }
  };
  const onKey = (e) => {
    if (e.key === 'Enter' && e.target.tagName !== 'BUTTON' && cat) { save(); return true; }
    return false;
  };
  return html`<${Dialog} title="Kas Keluar / Masuk Laci" width=${720} onClose=${() => closeDialog(dlgId)} onKey=${onKey} class="overlay">
    <div class="grid grid-cols-2 gap-2" id="kas-dir">
      <button type="button" data-dir="out" class=${'btn btn-lg rounded ' + (dir === 'out' ? 'on' : '')} onClick=${() => { setDir('out'); setCat(null); }}>UANG KELUAR dari laci</button>
      <button type="button" data-dir="in" class=${'btn btn-lg rounded ' + (dir === 'in' ? 'on' : '')} onClick=${() => { setDir('in'); setCat(null); }}>UANG MASUK ke laci</button></div>
    <div class="text-sm text-ink-2">Untuk apa?</div>
    <div id="kas-cat" class="grid grid-cols-3 gap-2">${cats == null ? html`<${Spinner} />` : shown.map((c) => html`<button type="button" data-c=${c.id} class=${'btn min-h-14 rounded ' + (cat && cat.id === c.id ? 'on' : '')} onClick=${() => choose(c)}>${c.name}</button>`)}</div>
    ${cat && html`<div id="kas-form" class="grid gap-4 rounded border border-line p-4 motion-safe:animate-fade-in">
      <label class="field"><span>Jumlah uang</span><${MoneyInput} inputRef=${amtRef} name="amount" size="lg" value=${amt} onValue=${setAmt} /></label>
      <label class="field"><span>Catatan${lain ? ' (wajib)' : ' (boleh kosong)'}</span><input name="note" class="input" autocomplete="off" placeholder=${dir === 'out' ? 'mis. beli es batu, bayar tukang' : 'mis. tambahan uang kembalian'} value=${note} onInput=${(e) => setNote(e.target.value)} /></label>
      <button type="button" id="kas-save" class="btn btn-primary btn-lg w-full" disabled=${busy} onClick=${save}>${dir === 'out' ? 'CATAT KAS KELUAR' : 'CATAT KAS MASUK'} <kbd>Enter</kbd></button></div>`}
    <${Err} msg=${err} />
    <div class="grid gap-1"><div class="text-sm font-bold text-ink-2">Dicatat di shift ini</div>
      <table class="tbl text-sm"><tbody id="kas-list">${list.length ? list.map((x) => html`<tr><td>${clock(x.created_at)}</td><td>${x.category}${x.note ? ' · ' + x.note : ''}${x.status === 'cancelled' ? html` <${Badge} kind="err">DIBATALKAN<//>` : ''}</td>
        <td class="whitespace-nowrap text-right font-bold tabular-nums">${x.direction === 'out' ? '− ' : '+ '}${rupiah(x.amount)}</td></tr>`)
        : html`<tr><td class="text-ink-3">Belum ada.</td></tr>`}</tbody></table>
      <div class="text-sm text-ink-2">Salah catat? Minta Supervisi membatalkan dari admin (Kas & Pengeluaran).</div></div><//>`;
}

// ---------------- 6e Buka bahan ----------------
function IngredientDialog({ dlgId }) {
  const [list, setList] = useState(null);
  const [found, setFound] = useState(null);
  const [search, setSearch] = useState(false);
  const [q, setQ] = useState('');
  const [sel, setSel] = useState(null);
  const [unit, setUnit] = useState(null);
  const [qty, setQty] = useState('1');
  const [note, setNote] = useState('');
  const [today, setToday] = useState([]);
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const qtyRef = useRef(); const qRef = useRef();
  const loadToday = () => api.get('/kasir/ingredient-openings?scope=today').then((r) => setToday(r.items)).catch(() => {});
  useEffect(() => {
    api.get('/kasir/ingredients').then((r) => setList(r.items)).catch((e) => setErr(e.message));
    loadToday();
  }, []);
  useEffect(() => {
    const v = q.trim();
    if (v.length < 2) { setFound(null); return undefined; }
    const t = setTimeout(() => api.get('/kasir/ingredients?all=1&q=' + encodeURIComponent(v)).then((r) => setFound(r.items)).catch((e) => setErr(e.message)), 250);
    return () => clearTimeout(t);
  }, [q]);
  const pick = (p) => {
    setSel(p); setUnit(p.default_unit_id || (p.units[0] && p.units[0].id)); setQty('1'); setErr('');
    setTimeout(() => { if (qtyRef.current) { qtyRef.current.focus(); qtyRef.current.select(); } }, 0);
  };
  const save = async () => {
    if (!sel || busy) return;
    const n = parseInt(qty, 10);
    if (!(n > 0)) { setErr('Jumlah harus lebih dari 0'); return; }
    const un0 = sel.units.find((u) => u.id === unit);
    if (!(await confirmBox('Buka bahan?', html`<div class="text-lg">Catat buka <b>${num(n)} ${un0 ? un0.name : ''} ${sel.name}</b>. Stok berkurang.</div>`, 'YA, BUKA'))) return;
    setBusy(true);
    try {
      const r = await api.post('/kasir/ingredient-openings', { product_id: sel.id, unit_id: unit, qty: n, note });
      const un = sel.units.find((u) => u.id === unit);
      showLast('ok', `${sel.name} ${num(n)} ${un ? un.name : ''} dibuka. Stok berkurang.${r.negative ? ' Stok di aplikasi jadi minus, catat barang datang.' : ''}`, null, 5000);
      const upd = (arr) => arr && arr.map((p) => (p.id === sel.id ? { ...p, stock_qty: r.stock_qty } : p));
      setList(upd(list)); setFound(upd(found)); setSel({ ...sel, stock_qty: r.stock_qty });
      setNote(''); setQty('1'); setErr('');
      loadToday();
    } catch (e) { setErr(e.message); } finally { setBusy(false); }
  };
  const onKey = (e) => {
    if (e.key === 'Enter' && e.target.name !== 'q' && e.target.tagName !== 'BUTTON' && sel) { save(); return true; }
    return false;
  };
  const btns = (arr) => arr.map((p) => html`<button type="button" data-p=${p.id} class=${'btn min-h-14 flex-col gap-1 rounded ' + (sel && sel.id === p.id ? 'on' : '')} onClick=${() => pick(p)}>
    ${p.name}<span class="text-sm font-normal text-ink-2">stok ${num(p.stock_qty)} ${p.base_unit}</span></button>`);
  return html`<${Dialog} title="Buka Bahan" width=${720} onClose=${() => closeDialog(dlgId)} onKey=${onKey} class="overlay">
    <div class="text-sm text-ink-2">Bahan</div>
    <div id="bb-list" class="grid grid-cols-3 gap-2">${list == null ? html`<${Spinner} />` : list.length ? btns(list) : html`<div class="col-span-3 text-sm text-ink-3">Belum ada bahan "dibuka" di racikan. Pakai "Cari barang lain".</div>`}</div>
    ${!search ? html`<button type="button" id="bb-find" class="btn btn-ghost justify-self-start text-info" onClick=${() => { setSearch(true); setTimeout(() => qRef.current && qRef.current.focus(), 0); }}><${Icon} name="i-search" />Cari barang lain…</button>`
      : html`<div id="bb-search" class="grid gap-2"><input ref=${qRef} name="q" class="input input-lg" placeholder="Ketik nama atau scan barcode bahan" autocomplete="off" data-noenter="1" value=${q} onInput=${(e) => setQ(e.target.value)} />
        <div id="bb-found" class="grid grid-cols-3 gap-2">${found && (found.length ? btns(found) : html`<div class="text-sm text-ink-3">Tidak ditemukan.</div>`)}</div></div>`}
    ${sel && html`<div id="bb-form" class="grid gap-4 rounded border border-line p-4 motion-safe:animate-fade-in">
      <div class="grid grid-cols-2 items-end gap-4">
        <div class="grid gap-1"><span class="text-sm text-ink-2">Satuan</span><div id="bb-units" class="flex flex-wrap gap-2">${sel.units.map((u) => html`<button type="button" data-u=${u.id}
          class=${'btn rounded ' + (u.id === unit ? 'on' : '')} onClick=${() => { setUnit(u.id); qtyRef.current.focus(); }}>${u.name}${u.factor > 1 ? html` <span class="text-sm font-normal text-ink-2">isi ${num(u.factor)}</span>` : ''}</button>`)}</div></div>
        <div class="grid gap-1"><span class="text-sm text-ink-2">Jumlah</span><div class="flex items-center gap-2">
          <button type="button" id="bb-minus" class="btn h-ctl-lg w-[52px] px-0 text-xl" onClick=${() => setQty(String(Math.max(1, (parseInt(qty, 10) || 0) - 1)))}>−</button>
          <input ref=${qtyRef} name="qty" class="input h-ctl-lg w-[120px] text-center text-xl font-bold" inputmode="numeric" autocomplete="off" value=${qty} onInput=${(e) => setQty(e.target.value.replace(/\D/g, ''))} />
          <button type="button" id="bb-plus" class="btn h-ctl-lg w-[52px] px-0 text-xl" onClick=${() => setQty(String((parseInt(qty, 10) || 0) + 1))}>+</button></div></div>
      </div>
      <label class="field"><span>Catatan (boleh kosong)</span><input name="note" class="input" placeholder="mis. untuk kopi pagi" autocomplete="off" value=${note} onInput=${(e) => setNote(e.target.value)} /></label>
      <button type="button" id="bb-save" class="btn btn-primary btn-lg w-full" disabled=${busy} onClick=${save}>BUKA BAHAN <kbd>Enter</kbd></button></div>`}
    <${Err} msg=${err} />
    <div class="grid gap-1"><div class="text-sm font-bold text-ink-2">Dibuka hari ini di meja ini</div>
      <table class="tbl text-sm"><tbody id="bb-today">${today.length ? today.map((o) => html`<tr><td>${clock(o.created_at)}</td><td>${o.name} · <b>${num(o.qty)} ${o.unit_name}</b>${o.status === 'cancelled' ? html` <${Badge} kind="err">DIBATALKAN<//>` : ''}</td><td class="text-ink-3">${o.user || ''}</td></tr>`)
        : html`<tr><td class="text-ink-3">Belum ada.</td></tr>`}</tbody></table>
      <div class="text-sm text-ink-2">Salah input? Minta Supervisi membatalkan dari admin.</div></div><//>`;
}
