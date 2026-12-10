// Kas & Pengeluaran: buku kas, biaya rutin bulanan, kategori kas (docs/02-system/17).
import { useEffect, useRef, useState } from 'preact/hooks';
import { html, Button, Icon, Segmented, toast, num, rupiah, PageHead, LinkButton, DataTable, Pager, useLoad, Badge, MoneyInput, FormDialog, PeriodNav, FieldErr, failMsg, Check, Dialog, Tip, TA, RowActions } from '../ui.js';
import { api, can, iso, periodRange } from '../lib.js';
import { dateShort, dateTime, clock } from '../../shared/format.js';

export const SOURCE_LABEL = { drawer: 'Kas laci', safe: 'Kas toko / brankas', bank: 'Rekening' };
export const KIND_LABEL = { expense: 'Biaya usaha', income: 'Pendapatan lain', capital: 'Setoran modal', drawing: 'Prive' };
const KIND_DIR = { expense: 'out', drawing: 'out', income: 'in', capital: 'in' };
const KIND_HINT = {
  expense: 'Uang keluar untuk menjalankan toko (listrik, gaji, plastik). Mengurangi laba.',
  income: 'Uang masuk di luar penjualan (mis. jual kardus bekas). Menambah laba.',
  capital: 'Pemilik menambah uang ke toko. Tidak dihitung laba.',
  drawing: 'Pemilik mengambil uang toko untuk pribadi. Tidak dihitung biaya.',
};

// Kecilkan foto (maks. 1600 px, JPEG) sebelum diunggah agar ringan di jaringan toko.
async function shrinkPhoto(file) {
  if (!/^image\//.test(file.type)) throw new Error('File harus foto (JPG atau PNG)');
  const url = URL.createObjectURL(file);
  try {
    const img = await new Promise((ok, bad) => { const i = new Image(); i.onload = () => ok(i); i.onerror = () => bad(new Error('Foto tidak bisa dibaca')); i.src = url; });
    const k = Math.min(1, 1600 / Math.max(img.width, img.height));
    const c = document.createElement('canvas');
    c.width = Math.round(img.width * k); c.height = Math.round(img.height * k);
    c.getContext('2d').drawImage(img, 0, 0, c.width, c.height);
    return await new Promise((ok) => c.toBlob(ok, 'image/jpeg', 0.82));
  } finally { URL.revokeObjectURL(url); }
}

async function uploadPhoto(id, file) {
  const blob = await shrinkPhoto(file);
  const fd = new FormData();
  fd.append('file', blob, 'nota.jpg');
  await api.upload(`/admin/cash/${id}/photo`, fd);
}

// Pilihan kategori sesuai arah, dikelompokkan per jenis.
function CategorySelect({ cats, dir, value, onChange }) {
  const groups = Object.keys(KIND_LABEL).filter((k) => KIND_DIR[k] === dir);
  return html`<select name="category_id" class="input" value=${String(value || '')} onChange=${(e) => onChange(+e.target.value)}>
    <option value="">Pilih kategori…</option>
    ${groups.map((g) => html`<optgroup label=${KIND_LABEL[g]}>${cats.filter((c) => c.kind === g).map((c) => html`<option value=${String(c.id)}>${c.name}</option>`)}</optgroup>`)}</select>`;
}

// ---------------- Catat kas ----------------
export function CashDialog({ dir: dir0 = 'out', preset, onClose, onDone }) {
  const [cats] = useLoad(() => api.get('/admin/cash/categories'), []);
  const [shifts] = useLoad(() => api.get('/admin/cash/open-shifts'), []);
  const [f, setF] = useState({ direction: dir0, date: iso(new Date()), amount: null, category_id: 0, source: 'safe', shift_id: 0, note: '', recurring_id: 0, ...(preset || {}) });
  const [file, setFile] = useState(null);
  const [err, setErr] = useState({});
  const [busy, setBusy] = useState(false);
  const amtRef = useRef();
  useEffect(() => { setTimeout(() => amtRef.current && amtRef.current.focus(), 0); }, []);
  const set = (p) => setF((x) => ({ ...x, ...p }));
  const list = cats.data || [];
  const cat = list.find((c) => c.id === f.category_id);
  const open = shifts.data || [];
  useEffect(() => { if (f.source === 'drawer' && !f.shift_id && open.length === 1) set({ shift_id: open[0].id }); }, [f.source, open.length]);
  const lain = cat && /^lain-lain$/i.test(cat.name);
  const save = async () => {
    setBusy(true);
    try {
      const req = { direction: f.direction, date: f.date, amount: f.amount || 0, category_id: f.category_id, source: f.source, shift_id: f.source === 'drawer' ? f.shift_id : 0, note: f.note.trim(), recurring_id: f.recurring_id || 0 };
      const r = await api.post('/admin/cash', req);
      if (file) {
        try { await uploadPhoto(r.id, file); } catch (e) { toast(`${r.number} tersimpan, tetapi foto gagal diunggah: ${e.message}`, 'err'); onDone(r); return; }
      }
      toast(`${f.direction === 'out' ? 'Kas keluar' : 'Kas masuk'} ${rupiah(req.amount)} tercatat (${r.number})`, 'ok');
      onDone(r);
    } catch (e) { setErr(failMsg(e)); setBusy(false); }
  };
  return html`<${FormDialog} title=${f.direction === 'out' ? 'Catat kas keluar' : 'Catat kas masuk'} width=${640} onClose=${onClose} onOk=${save} busy=${busy}>
    <div class="grid gap-4">
      <div id="dir"><${Segmented} items=${[['out', 'Kas keluar (pengeluaran)'], ['in', 'Kas masuk']]} value=${f.direction} onChange=${(v) => set({ direction: v, category_id: 0 })} /></div>
      <div class="grid gap-4 sm:grid-cols-2">
        <label class="field"><span>Jumlah</span><${MoneyInput} name="amount" inputRef=${amtRef} placeholder="0" value=${f.amount} onValue=${(v) => set({ amount: v })} /><${FieldErr} msg=${err.amount} /></label>
        <label class="field"><span>Tanggal</span><input type="date" name="date" class="input" max=${iso(new Date())} value=${f.date} disabled=${f.source === 'drawer'} onChange=${(e) => set({ date: e.target.value })} /><${FieldErr} msg=${err.date} /></label></div>
      <label class="field"><span>Kategori</span><${CategorySelect} cats=${list} dir=${f.direction} value=${f.category_id} onChange=${(v) => set({ category_id: v })} /><${FieldErr} msg=${err.category_id} />
        ${cat && html`<small class="text-sm text-ink-3">${KIND_HINT[cat.kind]}</small>`}</label>
      <div class="field"><span>Sumber uang <${Tip} text="Kas laci: uang di laci kasir yang sedang shift, ikut dihitung saat tutup shift. Kas toko / brankas: uang tunai toko di luar laci. Rekening: rekening bank / e-wallet toko." label="Sumber uang" /></span>
        <div id="src"><${Segmented} items=${[['drawer', 'Kas laci'], ['safe', 'Kas toko / brankas'], ['bank', 'Rekening']]} value=${f.source} onChange=${(v) => set({ source: v })} /></div><${FieldErr} msg=${err.source} /></div>
      ${f.source === 'drawer' && (open.length ? html`<label class="field"><span>Laci kasir (shift berjalan)</span><select name="shift_id" class="input" value=${String(f.shift_id || '')} onChange=${(e) => set({ shift_id: +e.target.value })}>
          <option value="">Pilih meja…</option>${open.map((s) => html`<option value=${String(s.id)}>${s.station} · ${s.cashier} (buka ${clock(s.opened_at)})</option>`)}</select><${FieldErr} msg=${err.shift_id} />
          <small class="text-sm text-ink-3">Tanggal mengikuti hari ini. Jumlah ini ikut mengubah uang seharusnya di laci saat kasir tutup shift.</small></label>`
        : html`<div class="msg msg-warn">Tidak ada shift kasir yang sedang berjalan. Pilih Kas toko / brankas atau Rekening.</div>`)}
      <label class="field"><span>Catatan${lain ? ' (wajib untuk Lain-lain)' : ' (boleh kosong)'}</span><input name="note" class="input" placeholder=${lain ? 'mis. beli lampu gudang' : 'mis. token listrik Desember'} value=${f.note} onInput=${(e) => set({ note: e.target.value })} /><${FieldErr} msg=${err.note} /></label>
      <label class="field"><span>Foto nota (boleh kosong)</span><input type="file" name="photo" accept="image/*" class="input py-2" onChange=${(e) => setFile(e.target.files[0] || null)} /></label>
    </div><//>`;
}

function CancelDialog({ x, onClose, onDone }) {
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const save = async () => {
    if (!reason.trim()) { toast('Alasan wajib diisi', 'err'); return; }
    setBusy(true);
    try { await api.post(`/admin/cash/${x.id}/cancel`, { reason: reason.trim() }); toast(`${x.number} dibatalkan`, 'ok'); onDone(); } catch (e) { failMsg(e); setBusy(false); }
  };
  return html`<${FormDialog} title=${'Batalkan ' + x.number} onClose=${onClose} onOk=${save} okLabel="Batalkan catatan" danger busy=${busy}>
    <div class="grid gap-4"><div class="text-sm text-ink-3">${x.category} ${rupiah(x.amount)}. Catatan yang dibatalkan tidak dihitung di laporan${x.source === 'drawer' ? ' dan uang seharusnya di laci kembali seperti semula' : ''}.</div>
      <label class="field"><span>Alasan (wajib)</span><input name="reason" class="input" placeholder="mis. salah ketik jumlah" value=${reason} onInput=${(e) => setReason(e.target.value)} /></label></div><//>`;
}

function PhotoDialog({ x, onClose, onDone }) {
  const [url, setUrl] = useState('');
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const [ver, setVer] = useState(0);
  useEffect(() => {
    let u = '';
    if (!x.has_photo && !ver) return undefined;
    api.blob(`/admin/cash/${x.id}/photo`).then((b) => { u = URL.createObjectURL(b); setUrl(u); }).catch((e) => setErr(e.message));
    return () => { if (u) URL.revokeObjectURL(u); };
  }, [ver]);
  const pick = async (e) => {
    const file = e.target.files[0];
    if (!file) return;
    setBusy(true);
    try { await uploadPhoto(x.id, file); toast('Foto nota disimpan', 'ok'); setVer((v) => v + 1); onDone(); } catch (er) { failMsg(er); }
    setBusy(false);
  };
  return html`<${Dialog} title=${'Foto nota ' + x.number} width=${720} onClose=${onClose}
    actions=${html`<label class=${'btn cursor-pointer ' + (busy ? 'opacity-50' : '')}>${url ? 'Ganti foto' : 'Unggah foto'}<input type="file" accept="image/*" class="hidden" disabled=${busy} onChange=${pick} /></label><${Button} variant="primary" onClick=${onClose}>Tutup<//>`}>
    ${err ? html`<div class="msg msg-err">${err}</div>` : url ? html`<img src=${url} alt="Foto nota" class="max-h-[65vh] w-full rounded border border-line object-contain" />`
      : html`<div class="py-10 text-center text-ink-3">${x.has_photo || ver ? 'Memuat…' : 'Belum ada foto nota.'}</div>`}<//>`;
}

// ---------------- Buku kas ----------------
const bookState = { period: 'month', date: iso(new Date()), dir: '', cat: '', src: '' };

function DueBanner({ ver, onRecord }) {
  const [st] = useLoad(() => api.get('/admin/cash/recurring'), [ver]);
  const due = (st.data || []).filter((r) => r.due);
  if (!due.length) return null;
  return html`<div id="due" class="mb-4 flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border border-warn-line bg-warn-soft px-4 py-3 text-warn-ink">
    <${Icon} name="i-alert" /><b>Biaya rutin bulan ini belum dicatat:</b>
    ${due.map((r) => html`<span class="inline-flex items-center gap-2">${r.name} (tgl ${r.due_day}${r.amount ? ', ± ' + rupiah(r.amount) : ''})<${Button} size="sm" data-due=${r.id} onClick=${() => onRecord(r)}>Catat<//></span>`)}</div>`;
}

function Book({ ver, bump, onRecord }) {
  const [per, setPer] = useState(bookState);
  const [pg, setPg] = useState(1);
  const [dlg, setDlg] = useState(null);
  const [cats] = useLoad(() => api.get('/admin/cash/categories?all=1'), []);
  useEffect(() => { setPg(1); }, [per]);
  const [st] = useLoad(async () => {
    const r = periodRange(per.period, per.date);
    const q = new URLSearchParams({ from: r.from, to: r.to, page: pg });
    if (per.dir) q.set('direction', per.dir);
    if (per.cat) q.set('category_id', per.cat);
    if (per.src) q.set('source', per.src);
    return api.get('/admin/cash?' + q);
  }, [per, pg, ver]);
  const upd = (p) => { Object.assign(bookState, p); setPer({ ...bookState }); };
  const cols = [
    { key: 'txn_date', label: 'Tanggal', nowrap: 1, render: (x) => html`${dateShort(x.txn_date)}<div class="text-sm text-ink-3">${x.number}</div>` },
    { key: 'category', label: 'Kategori', render: (x) => html`<b>${x.category}</b>${x.has_photo ? html` <span title="Ada foto nota">📷</span>` : ''}${x.note && html`<div class="text-sm text-ink-3">${x.note}</div>`}${x.category_kind === 'capital' || x.category_kind === 'drawing' ? html`<div class="text-sm text-ink-3">di luar laba rugi</div>` : ''}` },
    { key: 'source', label: 'Sumber', render: (x) => html`${SOURCE_LABEL[x.source]}${x.source === 'drawer' && x.station ? html`<div class="text-sm text-ink-3">${x.station}${x.app === 'kasir' ? ' · dari kasir' : ''}</div>` : ''}` },
    { key: 'in', label: 'Masuk', num: true, render: (x) => (x.direction === 'in' ? html`<span class=${x.status === 'posted' ? 'text-success' : 'line-through'}>${rupiah(x.amount)}</span>` : '') },
    { key: 'out', label: 'Keluar', num: true, render: (x) => (x.direction === 'out' ? html`<span class=${x.status === 'posted' ? '' : 'line-through'}>${rupiah(x.amount)}</span>` : '') },
    { key: 'user', label: 'Oleh', render: (x) => html`<span title=${'Dicatat ' + dateTime(x.created_at)}>${x.user}</span>${x.status === 'cancelled' ? html`<div class="mt-1"><${Badge} kind="err">DIBATALKAN<//></div><div class="text-sm text-ink-3">${x.cancel_reason || ''}${x.cancelled_by ? ' · ' + x.cancelled_by : ''}</div>` : ''}` }];
  const acts = (x) => [[x.has_photo ? 'Foto' : '+ Foto', () => setDlg({ photo: x })], x.status === 'posted' && ['Batalkan', () => setDlg({ cancel: x }), true]];
  if (!TA) cols.push({ key: '_act', label: '', render: (x) => html`<${RowActions} items=${acts(x)} />` });
  const done = () => { setDlg(null); bump(); };
  const d = st.data;
  const catList = cats.data || [];
  return html`<div>
    <${DueBanner} ver=${ver} onRecord=${onRecord} />
    <${PeriodNav} value=${per} onChange=${(v) => upd(v)} range />
    <div class="mb-4 flex flex-wrap items-center gap-3" id="flt">
      <${Segmented} items=${[['', 'Semua'], ['out', 'Keluar'], ['in', 'Masuk']]} value=${per.dir} onChange=${(v) => upd({ dir: v, cat: '' })} />
      <select name="fcat" class="input h-ctl-sm w-auto" value=${per.cat} onChange=${(e) => upd({ cat: e.target.value })}><option value="">Semua kategori</option>
        ${catList.filter((c) => !per.dir || KIND_DIR[c.kind] === per.dir).map((c) => html`<option value=${String(c.id)}>${c.name}</option>`)}</select>
      <select name="fsrc" class="input h-ctl-sm w-auto" value=${per.src} onChange=${(e) => upd({ src: e.target.value })}><option value="">Semua sumber</option>
        ${Object.keys(SOURCE_LABEL).map((k) => html`<option value=${k}>${SOURCE_LABEL[k]}</option>`)}</select></div>
    ${st.err ? html`<div class="msg msg-err">${st.err}</div>` : d && html`
      <div id="sum" class="mb-4 grid gap-4 sm:grid-cols-3">
        <div class="card p-4"><div class="text-sm text-ink-3">Kas masuk</div><div class="text-[22px] font-bold tabular-nums text-success">${rupiah(d.total_in)}</div></div>
        <div class="card p-4"><div class="text-sm text-ink-3">Kas keluar</div><div class="text-[22px] font-bold tabular-nums text-danger">${rupiah(d.total_out)}</div></div>
        <div class="card p-4"><div class="text-sm text-ink-3">Selisih (masuk − keluar)</div><div class="text-[22px] font-bold tabular-nums">${rupiah(d.total_in - d.total_out)}</div></div></div>
      <${DataTable} id="t" pageSize=${0} cols=${cols} actions=${acts} rows=${d.items} rowClass=${(x) => (x.status === 'cancelled' ? 'text-ink-3' : '')} empty="Belum ada catatan kas pada periode ini." />
      <${Pager} total=${d.total} page=${pg} per=${50} onPage=${setPg} />
      <div class="mt-2 text-sm text-ink-3">Penjualan, pembelian barang, dan pembayaran utang supplier tidak perlu dicatat di sini; semuanya otomatis masuk laporan Arus Kas.</div>`}
    ${dlg && dlg.cancel && html`<${CancelDialog} x=${dlg.cancel} onClose=${() => setDlg(null)} onDone=${done} />`}
    ${dlg && dlg.photo && html`<${PhotoDialog} x=${dlg.photo} onClose=${() => { setDlg(null); bump(); }} onDone=${() => {}} />`}
  </div>`;
}

// ---------------- Biaya rutin ----------------
function RecurringDialog({ r, onClose, onDone }) {
  const [cats] = useLoad(() => api.get('/admin/cash/categories'), []);
  const [f, setF] = useState({ name: r ? r.name : '', category_id: r ? r.category_id : 0, amount: r ? r.amount : null, due_day: r ? String(r.due_day) : '5', source: r ? r.source : 'bank', note: (r && r.note) || '', active: r ? !!r.active : true });
  const [err, setErr] = useState({});
  const [busy, setBusy] = useState(false);
  const set = (p) => setF((x) => ({ ...x, ...p }));
  const save = async () => {
    setBusy(true);
    const req = { name: f.name.trim(), category_id: f.category_id, amount: f.amount || 0, due_day: parseInt(f.due_day, 10) || 0, source: f.source, note: f.note.trim(), active: f.active };
    try { if (r) await api.put('/admin/cash/recurring/' + r.id, req); else await api.post('/admin/cash/recurring', req); toast('Biaya rutin disimpan', 'ok'); onDone(); } catch (e) { setErr(failMsg(e)); setBusy(false); }
  };
  return html`<${FormDialog} title=${r ? 'Ubah biaya rutin' : 'Tambah biaya rutin bulanan'} width=${600} onClose=${onClose} onOk=${save} busy=${busy}><div class="grid gap-4">
    <label class="field"><span>Nama</span><input name="name" class="input" placeholder="mis. Listrik PLN, Gaji Sri, Sewa ruko" value=${f.name} onInput=${(e) => set({ name: e.target.value })} /><${FieldErr} msg=${err.name} /></label>
    <label class="field"><span>Kategori</span><${CategorySelect} cats=${(cats.data || []).filter((c) => c.kind === 'expense')} dir="out" value=${f.category_id} onChange=${(v) => set({ category_id: v })} /><${FieldErr} msg=${err.category_id} /></label>
    <div class="grid gap-4 sm:grid-cols-2">
      <label class="field"><span>Perkiraan jumlah (boleh 0 jika berubah-ubah)</span><${MoneyInput} name="amount" placeholder="0" value=${f.amount} onValue=${(v) => set({ amount: v })} /><${FieldErr} msg=${err.amount} /></label>
      <label class="field"><span>Ingatkan mulai tanggal (1–28)</span><input name="due_day" class="input" inputmode="numeric" value=${f.due_day} onInput=${(e) => set({ due_day: e.target.value.replace(/\D/g, '') })} /><${FieldErr} msg=${err.due_day} /></label></div>
    <div class="field"><span>Biasanya dibayar dari</span><div><${Segmented} items=${[['safe', 'Kas toko / brankas'], ['bank', 'Rekening']]} value=${f.source} onChange=${(v) => set({ source: v })} /></div><${FieldErr} msg=${err.source} /></div>
    <label class="field"><span>Catatan (boleh kosong)</span><input name="note" class="input" value=${f.note} onInput=${(e) => set({ note: e.target.value })} /></label>
    ${r && html`<${Check} name="active" checked=${f.active} onChange=${(v) => set({ active: v })}>Aktif (munculkan pengingat tiap bulan)<//>`}</div><//>`;
}

function Recurring({ ver, bump, onRecord }) {
  const [st] = useLoad(() => api.get('/admin/cash/recurring?all=1'), [ver]);
  const [dlg, setDlg] = useState(null);
  const cols = [
    { key: 'name', label: 'Nama', render: (x) => html`<b>${x.name}</b>${x.note && html`<div class="text-sm text-ink-3">${x.note}</div>`}` },
    { key: 'category', label: 'Kategori' },
    { key: 'amount', label: 'Perkiraan', money: true },
    { key: 'due_day', label: 'Tanggal', nowrap: 1, render: (x) => 'tiap tgl ' + x.due_day },
    { key: 'source', label: 'Dari', render: (x) => SOURCE_LABEL[x.source] },
    { key: 'st', label: 'Bulan ini', render: (x) => (!x.active ? html`<${Badge}>NONAKTIF<//>` : x.done_id ? html`<${Badge} kind="ok">SUDAH ${rupiah(x.done_amount)}<//><div class="text-sm text-ink-3">${dateShort(x.done_date)}</div>`
      : x.due ? html`<${Badge} kind="warn">BELUM DICATAT<//>` : html`<span class="text-sm text-ink-3">mulai ${dateShort(x.due_date)}</span>`) },
    { key: 'act', label: '', render: (x) => html`<span class="inline-flex gap-2">${x.active && !x.done_id ? html`<${Button} size="sm" data-rec=${x.id} onClick=${() => onRecord(x)}>Catat<//>` : ''}<${Button} size="sm" data-edit=${x.id} onClick=${() => setDlg({ r: x })}>Ubah<//></span>` }];
  return html`<div>
    <div class="mb-4 flex flex-wrap items-center justify-between gap-3"><div class="text-sm text-ink-3">Tagihan yang datang tiap bulan. Setelah tanggalnya lewat dan belum dicatat, muncul pengingat di sini dan di Beranda. Jumlah bisa diubah saat mencatat.</div>
      <${Button} variant="primary" id="addrec" onClick=${() => setDlg({ r: null })}>+ Biaya rutin<//></div>
    ${st.err ? html`<div class="msg msg-err">${st.err}</div>` : st.data && html`<${DataTable} id="tr" cols=${cols} rows=${st.data} rowClass=${(x) => (x.active ? '' : 'text-ink-3')} empty="Belum ada biaya rutin. Contoh: listrik, gaji, sewa, internet." />`}
    ${dlg && html`<${RecurringDialog} r=${dlg.r} onClose=${() => setDlg(null)} onDone=${() => { setDlg(null); bump(); }} />`}
  </div>`;
}

// ---------------- Kategori ----------------
function CategoryDialog({ c, onClose, onDone }) {
  const [f, setF] = useState({ name: c ? c.name : '', kind: c ? c.kind : 'expense', active: c ? !!c.active : true });
  const [err, setErr] = useState({});
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    const req = { name: f.name.trim(), kind: f.kind, active: f.active };
    try { if (c) await api.put('/admin/cash/categories/' + c.id, req); else await api.post('/admin/cash/categories', req); toast('Kategori disimpan', 'ok'); onDone(); } catch (e) { setErr(failMsg(e)); setBusy(false); }
  };
  return html`<${FormDialog} title=${c ? 'Ubah kategori' : 'Tambah kategori'} width=${560} onClose=${onClose} onOk=${save} busy=${busy}><div class="grid gap-4">
    <label class="field"><span>Nama</span><input name="name" class="input" placeholder="mis. Air galon, Iuran keamanan" value=${f.name} onInput=${(e) => setF({ ...f, name: e.target.value })} /><${FieldErr} msg=${err.name} /></label>
    <label class="field"><span>Jenis</span><select name="kind" class="input" value=${f.kind} disabled=${c && c.used > 0} onChange=${(e) => setF({ ...f, kind: e.target.value })}>
      ${Object.keys(KIND_LABEL).map((k) => html`<option value=${k}>${KIND_LABEL[k]} (${KIND_DIR[k] === 'out' ? 'uang keluar' : 'uang masuk'})</option>`)}</select><${FieldErr} msg=${err.kind} />
      <small class="text-sm text-ink-3">${KIND_HINT[f.kind]}${c && c.used > 0 ? ' Jenis tidak bisa diubah karena kategori sudah dipakai.' : ''}</small></label>
    ${c && html`<${Check} name="active" checked=${f.active} onChange=${(v) => setF({ ...f, active: v })}>Aktif (muncul di pilihan)<//>`}</div><//>`;
}

function Categories({ ver, bump }) {
  const [st] = useLoad(() => api.get('/admin/cash/categories?all=1'), [ver]);
  const [dlg, setDlg] = useState(null);
  const cols = [
    { key: 'name', label: 'Nama', render: (x) => html`<b>${x.name}</b>` },
    { key: 'kind', label: 'Jenis', render: (x) => html`${KIND_LABEL[x.kind]} <span class="text-sm text-ink-3">(${KIND_DIR[x.kind] === 'out' ? 'keluar' : 'masuk'})</span>` },
    { key: 'pl', label: 'Laba rugi', render: (x) => (x.kind === 'capital' || x.kind === 'drawing' ? html`<span class="text-ink-3">tidak dihitung</span>` : x.kind === 'expense' ? 'mengurangi laba' : 'menambah laba') },
    { key: 'used', label: 'Dipakai', int: true },
    { key: 'active', label: 'Status', render: (x) => (x.active ? html`<${Badge} kind="ok">AKTIF<//>` : html`<${Badge}>NONAKTIF<//>`) }];
  return html`<div>
    <div class="mb-4 flex flex-wrap items-center justify-between gap-3"><div class="text-sm text-ink-3">Pengeluaran tak terduga cukup masuk "Lain-lain" dengan catatan. Buat kategori baru jika sering muncul.</div>
      <${Button} variant="primary" id="addcat" onClick=${() => setDlg({ c: null })}>+ Kategori<//></div>
    ${st.err ? html`<div class="msg msg-err">${st.err}</div>` : st.data && html`<${DataTable} id="tc" cols=${cols} rows=${st.data} onRow=${(c) => setDlg({ c })} actions=${(c) => [['Ubah', () => setDlg({ c })]]} empty="Belum ada kategori." />`}
    ${dlg && html`<${CategoryDialog} c=${dlg.c} onClose=${() => setDlg(null)} onDone=${() => { setDlg(null); bump(); }} />`}
  </div>`;
}

// ---------------- Halaman ----------------
export function CashPage({ args = [] }) {
  const tab = ['recurring', 'categories'].includes(args[0]) ? args[0] : 'book';
  const [ver, setVer] = useState(0);
  const [dlg, setDlg] = useState(null);
  const bump = () => setVer((v) => v + 1);
  const record = (r) => setDlg({ dir: 'out', preset: { category_id: r.category_id, amount: r.amount || null, source: r.source, note: r.name, recurring_id: r.id } });
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Kas & Pengeluaran" tip="Buku kas toko: semua uang keluar dan masuk di luar penjualan dan pembelian barang, misalnya listrik, gaji, plastik, setoran modal, dan prive.">
      ${can('finance.view') && html`<${LinkButton} href="#/reports/income-statement">Laba rugi<//><${LinkButton} href="#/reports/cash-flow">Arus kas<//>`}
      <${Button} id="addin" onClick=${() => setDlg({ dir: 'in' })}>+ Kas masuk<//>
      <${Button} variant="primary" id="addout" onClick=${() => setDlg({ dir: 'out' })}>+ Kas keluar<//><//>
    <div class="mb-4" id="tabs"><${Segmented} items=${[['book', 'Buku kas'], ['recurring', 'Biaya rutin'], ['categories', 'Kategori']]} value=${tab}
      onChange=${(v) => { location.hash = v === 'book' ? '#/cash' : '#/cash/' + v; }} /></div>
    ${tab === 'recurring' ? html`<${Recurring} ver=${ver} bump=${bump} onRecord=${record} />` : tab === 'categories' ? html`<${Categories} ver=${ver} bump=${bump} />` : html`<${Book} ver=${ver} bump=${bump} onRecord=${record} />`}
    ${dlg && html`<${CashDialog} dir=${dlg.dir} preset=${dlg.preset} onClose=${() => setDlg(null)} onDone=${() => { setDlg(null); bump(); }} />`}
  </div>`;
}
