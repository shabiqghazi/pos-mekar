// Supplier: daftar, utang supplier, form supplier (03-layar-admin §8e). Versi Preact.
import { useEffect, useRef, useState } from 'preact/hooks';
import { html, Button, Segmented, toast, num, rupiah, PageHead, LinkButton, DataTable, TA, useLoad, Badge, FormDialog, Check, FieldErr, failMsg } from '../ui.js';
import { PayDialog } from './receipts.js';
import { api, can, go } from '../lib.js';
import { dateShort } from '../../shared/format.js';

function SupplierDialog({ s, onClose, onDone }) {
  const [f, setF] = useState({ name: s ? s.name : '', phone: (s && s.phone) || '', address: (s && s.address) || '', note: (s && s.note) || '', active: s ? !!s.active : true });
  const [err, setErr] = useState({});
  const [busy, setBusy] = useState(false);
  const ref = useRef();
  useEffect(() => { setTimeout(() => ref.current && ref.current.focus(), 0); }, []);
  const set = (k) => (e) => setF({ ...f, [k]: e.target.value });
  const save = async () => {
    const req = { name: f.name.trim(), phone: f.phone.trim(), address: f.address.trim(), note: f.note.trim(), active: s ? f.active : true };
    setBusy(true);
    try { if (s) await api.put('/admin/suppliers/' + s.id, req); else await api.post('/admin/suppliers', req); toast('Supplier disimpan', 'ok'); onDone(); } catch (e) { setErr(failMsg(e)); setBusy(false); }
  };
  return html`<${FormDialog} title=${s ? 'Ubah supplier' : 'Tambah supplier'} width=${560} onClose=${onClose} onOk=${save} busy=${busy}><div class="grid gap-4">
    <label class="field"><span>Nama</span><input ref=${ref} name="name" class="input" value=${f.name} onInput=${set('name')} /><${FieldErr} msg=${err.name} /></label>
    <label class="field"><span>Telepon</span><input name="phone" class="input" value=${f.phone} onInput=${set('phone')} /></label>
    <label class="field"><span>Alamat</span><input name="address" class="input" value=${f.address} onInput=${set('address')} /></label>
    <label class="field"><span>Catatan</span><input name="note" class="input" value=${f.note} onInput=${set('note')} /></label>
    ${s && html`<${Check} name="active" checked=${f.active} onChange=${(v) => setF({ ...f, active: v })}>Aktif<//>`}</div><//>`;
}

function SupList({ ver, onEdit }) {
  const [st] = useLoad(() => api.get('/admin/suppliers'), [ver]);
  const cols = [{ key: 'name', label: 'Nama', render: (x) => html`<b>${x.name}</b>` }, { key: 'phone', label: 'Telepon', nowrap: 1 }, { key: 'address', label: 'Alamat' }];
  if (can('supplier.debt')) cols.push({ key: 'debt_total', label: 'Utang', money: true });
  cols.push({ key: 'status', label: 'Status', render: (x) => (x.active ? html`<${Badge} kind="ok">AKTIF<//>` : html`<${Badge}>NONAKTIF<//>`) });
  return st.err ? html`<div class="msg msg-err">${st.err}</div>` : st.data ? html`<${DataTable} id="t" cols=${cols} rows=${st.data} onRow=${can('supplier.manage') ? onEdit : null} actions=${(x) => [can('supplier.manage') && ['Ubah', () => onEdit(x)]]} empty="Belum ada supplier." />` : null;
}

function SupDebts() {
  const [ver, setVer] = useState(0);
  const [pay, setPay] = useState(null);
  const [st] = useLoad(() => api.get('/admin/supplier-debts'), [ver]);
  if (st.err) return html`<div class="msg msg-err">${st.err}</div>`;
  if (!st.data) return null;
  const rows = st.data;
  const cols = [{ key: 'supplier', label: 'Supplier' }, { key: 'invoice_no', label: 'No. nota', nowrap: 1, render: (x) => x.invoice_no || x.number }, { key: 'invoice_date', label: 'Tanggal nota', nowrap: 1, render: (x) => dateShort(x.invoice_date) },
    { key: 'total', label: 'Total', money: true }, { key: 'rest', label: 'Sisa', money: true },
    { key: 'due_date', label: 'Jatuh tempo', nowrap: 1, render: (x) => (x.due_date ? html`${dateShort(x.due_date)}${x.days_overdue > 0 && html` <${Badge} kind="err">Lewat ${x.days_overdue} hari<//>`}` : '-') },
    { key: 'act', label: '', render: (x) => html`<${Button} size="sm" data-pay="1" onClick=${() => setPay(x)}>Catat pembayaran<//>` }];
  return html`<${DataTable} id="t" cols=${cols} rows=${rows} total=${{ supplier: 'Total', rest: rows.reduce((a, r) => a + r.rest, 0) }}
    rowClass=${(x) => (x.days_overdue > 0 ? 'bad' : x.days_overdue > -7 && x.due_date ? 'warn' : '')} onRow=${can('stock.receive') ? (x) => go('#/receipts/' + x.id) : null} empty="Tidak ada utang supplier." />
    ${pay && html`<${PayDialog} r=${pay} onClose=${() => setPay(null)} onDone=${() => { setPay(null); setVer((v) => v + 1); }} />`}`;
}

let supTab = 'list';
export function SuppliersPage({ args = [] }) {
  const [tab, setTab] = useState(args[0] === 'debts' ? 'debts' : supTab);
  const [dlg, setDlg] = useState(null);
  const [ver, setVer] = useState(0);
  const pick = (v) => { supTab = v; setTab(v); };
  const t = tab === 'debts' && can('supplier.debt') ? 'debts' : 'list';
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Supplier">${can('import.run') && html`<${LinkButton} href="#/import/suppliers">Impor Excel<//>`}
      ${can('supplier.manage') && html`<${Button} variant="primary" id="add" onClick=${() => setDlg({ s: null })}>+ Tambah supplier<//>`}<//>
    ${can('supplier.debt') && html`<div class="mb-4" id="tabs"><${Segmented} items=${[['list', 'Daftar supplier'], ['debts', 'Utang supplier']]} value=${t} onChange=${pick} /></div>`}
    ${t === 'debts' ? html`<${SupDebts} />` : html`<${SupList} ver=${ver} onEdit=${(s) => setDlg({ s })} />`}
    ${dlg && html`<${SupplierDialog} s=${dlg.s} onClose=${() => setDlg(null)} onDone=${() => { setDlg(null); setVer((v) => v + 1); }} />`}</div>`;
}
