// Barang keluar dan Buka bahan (03-layar-admin §8b, §8c-2). Versi Preact.
import { useEffect, useRef, useState } from 'preact/hooks';
import { html, Button, Icon, toast, num, rupiah, PageHead, LinkButton, DataTable, Pager, useLoad, Badge, ProductPicker, MoneyInput, FormDialog, PeriodNav, FieldErr, failMsg, StockText, stockPlain, UnitOptions, baseCost, unitFactor } from '../ui.js';
import { Segmented } from '../../shared/ui/index.js';
import { api, can, iso, periodRange } from '../lib.js';
import { dateTime } from '../../shared/format.js';

// ---------------- Barang keluar ----------------
function OutDialog({ onClose, onDone }) {
  const [prod, setProd] = useState(null);
  const [unit, setUnit] = useState(0);
  const [qty, setQty] = useState(null);
  const [kind, setKind] = useState('rusak');
  const [note, setNote] = useState('');
  const [err, setErr] = useState({});
  const [busy, setBusy] = useState(false);
  const qtyRef = useRef();
  const pick = (p, uid) => { setProd(p); setUnit(uid || p.units[0].id); setTimeout(() => qtyRef.current && qtyRef.current.focus(), 0); };
  const loss = prod && qty ? Math.round(qty * unitFactor(prod, unit) * baseCost(prod) / 100) : 0;
  const save = async () => {
    if (!prod) { toast('Pilih barang', 'err'); return; }
    setBusy(true);
    try {
      const r = await api.post('/admin/stock/out', { product_id: prod.id, unit_id: unit, qty: qty || 0, reason_kind: kind, note: note.trim() });
      toast(`Tercatat. Kerugian ${rupiah(r.value)}`, 'ok'); onDone();
    } catch (e) { setErr(failMsg(e)); setBusy(false); }
  };
  return html`<${FormDialog} title="Catat barang keluar" width=${640} onClose=${onClose} onOk=${save} busy=${busy}>
    <div class="grid gap-4">
      <label class="field"><span>Barang: cari nama atau scan barcode</span><${ProductPicker} onPick=${pick} kinds=${['goods']} kindMsg="racikan dan koin tidak bisa dicatat barang keluar" /></label>
      ${prod && html`<div class="msg msg-ok" id="pp">${prod.name} · stok <${StockText} qty=${prod.stock_qty} base=${prod.base_unit} /></div>`}
      <div class="grid gap-4 sm:grid-cols-2">
        <label class="field"><span>Satuan</span><select name="unit_id" class="input" disabled=${!prod} value=${String(unit)} onChange=${(e) => setUnit(+e.target.value)}>${prod && html`<${UnitOptions} p=${prod} />`}</select></label>
        <label class="field"><span>Jumlah</span><${MoneyInput} name="qty" placeholder="0" inputRef=${qtyRef} value=${qty} onValue=${setQty} /><${FieldErr} msg=${err.qty} /></label></div>
      <div id="rk"><${Segmented} items=${[['rusak', 'Rusak'], ['hilang', 'Hilang'], ['kedaluwarsa', 'Kedaluwarsa']]} value=${kind} onChange=${setKind} /></div>
      <label class="field"><span>Catatan (wajib)</span><input name="note" class="input" value=${note} onInput=${(e) => setNote(e.target.value)} /><${FieldErr} msg=${err.note} /></label>
      ${loss > 0 && html`<div id="loss" class="msg msg-warn">Perkiraan kerugian ${rupiah(loss)} dicatat di laporan.</div>`}
    </div><//>`;
}

export function StockOutPage() {
  const [ver, setVer] = useState(0);
  const [dlg, setDlg] = useState(false);
  const [pg, setPg] = useState(1);
  const [st] = useLoad(() => api.get('/admin/stock/out?page=' + pg), [ver, pg]);
  const cols = [{ key: 'created_at', label: 'Waktu', nowrap: 1, render: (x) => dateTime(x.created_at) }, { key: 'name', label: 'Barang', render: (x) => html`<b>${x.name}</b>` },
    { key: 'qty', label: 'Jumlah', num: true, render: (x) => `${num(x.qty)} ${x.base_unit}` }, { key: 'value', label: 'Kerugian', money: true }, { key: 'reason', label: 'Alasan' }, { key: 'user', label: 'Oleh' }];
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Barang keluar" tip="Barang rusak, hilang, atau kedaluwarsa. Nilai kerugian masuk laporan.">${can('report.view') && html`<${LinkButton} href="#/reports/stock-out">Laporan<//>`}<${Button} variant="primary" id="new" onClick=${() => setDlg(true)}>+ Catat barang keluar<//><//>
    ${st.err ? html`<div class="msg msg-err">${st.err}</div>` : st.data && html`<${DataTable} id="t" pageSize=${0} cols=${cols} rows=${st.data.items} empty="Belum ada barang keluar." /><${Pager} total=${st.data.total} page=${pg} per=${50} onPage=${setPg} />`}
    ${dlg && html`<${OutDialog} onClose=${() => setDlg(false)} onDone=${() => { setDlg(false); setVer((v) => v + 1); }} />`}
  </div>`;
}

// ---------------- Buka bahan ----------------
function CancelOpening({ id, onClose, onDone }) {
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const ref = useRef();
  useEffect(() => { setTimeout(() => ref.current && ref.current.focus(), 0); }, []);
  const save = async () => {
    if (!reason.trim()) { toast('Alasan wajib diisi', 'err'); return; }
    setBusy(true);
    try { await api.post(`/admin/ingredient-openings/${id}/cancel`, { reason: reason.trim() }); toast('Buka bahan dibatalkan, stok kembali', 'ok'); onDone(); } catch (e) { failMsg(e); setBusy(false); }
  };
  return html`<${FormDialog} title="Batalkan buka bahan" onClose=${onClose} onOk=${save} okLabel="Batalkan buka bahan" danger busy=${busy}>
    <div class="grid gap-4"><div class="text-sm text-ink-3">Stok bahan dikembalikan dan catatan ini tidak dihitung di laporan.</div>
      <label class="field"><span>Alasan (wajib)</span><input ref=${ref} name="reason" class="input" placeholder="mis. salah pilih barang" value=${reason} onInput=${(e) => setReason(e.target.value)} /></label></div><//>`;
}

function OpenDialog({ onClose, onDone }) {
  const [st] = useLoad(() => api.get('/admin/ingredients'), []);
  const [sel, setSel] = useState(null);
  const [unit, setUnit] = useState(0);
  const [qty, setQty] = useState('1');
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const qRef = useRef();
  const choose = (p) => { setSel(p); setUnit(p.default_unit_id || (p.units[0] && p.units[0].id)); setTimeout(() => qRef.current && qRef.current.select(), 0); };
  const other = (p) => choose({ id: p.id, name: p.name, base_unit: p.base_unit, stock_qty: p.stock_qty, units: p.units.filter((u) => u.active !== 0).sort((a, b) => b.factor - a.factor).map((u) => ({ id: u.id, name: u.name, factor: u.factor })) });
  const save = async () => {
    const n = parseInt(qty, 10);
    if (!sel || !(n > 0)) { toast('Pilih barang dan isi jumlah', 'err'); return; }
    setBusy(true);
    try {
      const r = await api.post('/admin/ingredient-openings', { product_id: sel.id, unit_id: unit, qty: n, note: note.trim() });
      const u = sel.units.find((x) => x.id === unit);
      toast(`${sel.name} ${num(n)} ${u ? u.name : ''} dibuka (${r.number}), nilai ${rupiah(r.value)}.${r.negative ? ' Stok di aplikasi jadi minus.' : ''}`, 'ok'); onDone();
    } catch (e) { failMsg(e); setBusy(false); }
  };
  const list = (st.data && st.data.items) || [];
  return html`<${FormDialog} title="Buka bahan" width=${720} onClose=${onClose} onOk=${save} okLabel="Buka bahan" busy=${busy || !sel}>
    <div class="grid gap-4">
      <div><div class="mb-2 text-sm text-ink-3">Bahan</div><div class="flex flex-wrap gap-2" id="bl">
        ${st.busy ? html`<span class="text-ink-3">Memuat…</span>` : list.length ? list.map((p) => html`<button type="button" data-p=${p.id} class=${'btn ' + (sel && sel.id === p.id ? 'bg-select' : '')} onClick=${() => choose(p)}>${p.name}</button>`)
          : html`<span class="text-sm text-ink-3">Belum ada bahan "dibuka" di racikan. Cari barang lain di bawah.</span>`}</div></div>
      <label class="field"><span>Barang lain: cari nama atau scan barcode</span><${ProductPicker} name="other" onPick=${other} kinds=${['goods']} kindMsg="hanya barang biasa yang bisa dibuka" /></label>
      ${sel && html`<div class="grid gap-4">
        <div><div class="mb-2 text-sm text-ink-3">Satuan</div><div class="flex flex-wrap gap-2" id="bu">${sel.units.map((u) => html`<button type="button" data-u=${u.id} class=${'btn ' + (u.id === unit ? 'bg-select' : '')} onClick=${() => setUnit(u.id)}>${u.name}${u.factor > 1 ? html` <span class="text-sm text-ink-3">isi ${num(u.factor)}</span>` : ''}</button>`)}</div></div>
        <div class="grid gap-4 sm:grid-cols-2">
          <label class="field"><span>Jumlah</span><input ref=${qRef} name="qty" class="input" inputmode="numeric" value=${qty} onInput=${(e) => setQty(e.target.value)} /></label>
          <label class="field"><span>Catatan (boleh kosong)</span><input name="note" class="input" value=${note} onInput=${(e) => setNote(e.target.value)} /></label></div>
        <div id="bstock" class="text-sm text-ink-3">${sel.name}: stok sekarang ${num(sel.stock_qty)} ${sel.base_unit}</div></div>`}
    </div><//>`;
}

const opState = { period: 'day', date: iso(new Date()) };
export function OpeningsPage() {
  const [per, setPer] = useState(opState);
  const [ver, setVer] = useState(0);
  const [dlg, setDlg] = useState(null);
  const [pg, setPg] = useState(1);
  useEffect(() => { setPg(1); }, [per.period, per.date]);
  const [st] = useLoad(async () => {
    const r = periodRange(per.period, per.date);
    return api.get(`/admin/ingredient-openings?from=${r.from}&to=${r.to}&page=${pg}`);
  }, [per.period, per.date, ver, pg]);
  const done = () => { setDlg(null); setVer((v) => v + 1); };
  const cols = [
    { key: 'created_at', label: 'Waktu', nowrap: 1, render: (x) => dateTime(x.created_at) }, { key: 'number', label: 'No.', nowrap: 1 },
    { key: 'name', label: 'Barang', render: (x) => html`<b>${x.name}</b>${x.note && html`<div class="text-sm text-ink-3">${x.note}</div>`}` },
    { key: 'qty', label: 'Jumlah', nowrap: 1, render: (x) => `${num(x.qty)} ${x.unit_name}` }, { key: 'value', label: 'Nilai', money: true }, { key: 'user', label: 'Petugas' },
    { key: 'app', label: 'Dari', render: (x) => (x.app === 'kasir' ? 'Kasir ' + (x.station || '') : 'Admin') },
    { key: 'status', label: 'Status', render: (x) => (x.status === 'cancelled' ? html`<${Badge}>DIBATALKAN<//><div class="text-sm text-ink-3">${x.cancel_reason || ''}${x.cancelled_by ? ' · ' + x.cancelled_by : ''}</div>` : '') }];
  if (can('ingredient.cancel')) cols.push({ key: 'act', label: '', render: (x) => (x.status === 'posted' ? html`<${Button} size="sm" data-cancel=${x.id} onClick=${() => setDlg({ cancel: x.id })}>Batalkan<//>` : '') });
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Buka bahan" tip="Bahan racikan yang dibuka (galon, gula, kopi per renteng). Stok berkurang, nilainya menjadi biaya bahan racikan.">
      ${can('report.view') && html`<${LinkButton} href="#/reports/ingredient-openings">Laporan<//>`}<${Button} variant="primary" id="add" onClick=${() => setDlg({ open: 1 })}>+ Buka bahan<//><//>
    <${PeriodNav} value=${per} onChange=${(v) => { Object.assign(opState, v); setPer(v); }} />
    ${st.err ? html`<div class="msg msg-err">${st.err}</div>` : st.data && html`<div id="sum" class="mb-2 text-sm text-ink-3">Total nilai (tidak termasuk yang dibatalkan): <b class="text-ink">${rupiah(st.data.total_value)}</b></div>
      <${DataTable} id="t" pageSize=${0} cols=${cols} rows=${st.data.items} rowClass=${(x) => (x.status === 'cancelled' ? 'text-ink-3' : '')} empty="Belum ada buka bahan pada periode ini." /><${Pager} total=${st.data.total} page=${pg} per=${50} onPage=${setPg} />`}
    ${dlg && dlg.open && html`<${OpenDialog} onClose=${() => setDlg(null)} onDone=${done} />`}
    ${dlg && dlg.cancel && html`<${CancelOpening} id=${dlg.cancel} onClose=${() => setDlg(null)} onDone=${done} />`}
  </div>`;
}
