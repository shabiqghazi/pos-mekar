// Impor Excel: unduh contoh, periksa file, impor (03-layar-admin §10). Versi Preact.
import { useState } from 'preact/hooks';
import { Tip, html, Button, Segmented, toast, num, PageHead, DataTable, Card, failMsg } from '../ui.js';
import { api } from '../lib.js';

const KINDS = [['products', 'Barang'], ['opening-stock', 'Stok awal + harga beli'], ['members', 'Member'], ['suppliers', 'Supplier']];
const LABEL = { code: 'Kode', name: 'Nama', category: 'Kategori', units: 'Satuan & harga', action: 'Tindakan', qty: 'Jumlah', unit: 'Satuan', unit_price: 'Harga beli', total: 'Total', base_qty: 'Satuan terkecil', expiry: 'Kedaluwarsa', phone: 'HP', address: 'Alamat' };

function Step({ n, off, title, children }) {
  return html`<div class=${'grid grid-cols-[48px_1fr] items-start gap-3 ' + (off ? 'step off' : 'step')}>
    <span class=${'flex h-11 w-11 items-center justify-center rounded-full text-xl font-bold text-white ' + (off ? 'bg-line-2' : 'bg-primary')}>${n}</span>
    <div class="min-w-0"><b>${title}</b>${children}</div></div>`;
}

function CheckResult({ r, onCommitted }) {
  const [busy, setBusy] = useState(false);
  const [out, setOut] = useState(null);
  const prev = r.preview || [];
  const cols = prev.length ? Object.keys(prev[0]).map((k) => ({ key: k, label: LABEL[k] || k, money: k === 'unit_price' || k === 'total', int: k === 'qty' || k === 'base_qty' })) : [];
  const commit = async () => {
    setBusy(true);
    try { setOut(await api.post(`/admin/import/${r.import_id}/commit`)); onCommitted(); } catch (e) { failMsg(e); setBusy(false); }
  };
  if (out) return html`<div class="msg msg-ok mt-2">Selesai: ${num(out.saved)} baris diimpor (${num(out.creates)} baru, ${num(out.updates)} diperbarui).</div>`;
  return html`<div class="mt-2 grid gap-3">
    <div class=${'msg ' + (r.error_rows ? 'msg-warn' : 'msg-ok')} id="chk">${num(r.ok_rows)} baris benar${r.creates || r.updates ? ` (${num(r.creates)} baru, ${num(r.updates)} diperbarui)` : ''}${r.error_rows ? ` · ${num(r.error_rows)} baris bermasalah` : ''}</div>
    ${r.errors.length > 0 && html`<${DataTable} id="errt" cols=${[{ key: 'row', label: 'Baris', w: 80, render: (e) => e.row || '-' }, { key: 'message', label: 'Masalah' }]} rows=${r.errors.slice(0, 100)} rowClass=${() => 'bad'} />
      ${r.errors.length > 100 && html`<div class="text-sm text-ink-3">… dan ${num(r.errors.length - 100)} masalah lain. Unduh daftar lengkapnya.</div>`}`}
    ${prev.length > 0 && html`<div><b class="text-sm">Pratinjau (30 baris pertama yang benar)</b><div id="pv" class="mt-2"><${DataTable} cols=${cols} rows=${prev} /></div></div>`}
    <div class="flex flex-wrap gap-2">
      ${r.ok_rows > 0 && html`<${Button} variant="primary" id="commit" disabled=${busy} onClick=${commit}>Impor ${num(r.ok_rows)} baris yang benar<//>`}
      ${r.error_rows > 0 && html`<${Button} id="errs" onClick=${() => api.download(`/admin/import/${r.import_id}/errors.xlsx`, 'baris-bermasalah.xlsx').catch(failMsg)}>Unduh daftar baris bermasalah<//>`}</div></div>`;
}

export function ImportPage({ args = [] }) {
  const [kind, setKind] = useState(KINDS.some((k) => k[0] === args[0]) ? args[0] : 'products');
  const [res, setRes] = useState(null); // {busy}|{r}|{err}
  const [fileKey, setFileKey] = useState(0);
  const label = KINDS.find((k) => k[0] === kind)[1];
  const pick = (v) => { setKind(v); setRes(null); setFileKey((k) => k + 1); history.replaceState(null, '', '#/import/' + v); };
  const onFile = async (e) => {
    const f = e.target.files[0];
    if (!f) return;
    const fd = new FormData(); fd.append('file', f);
    setRes({ busy: true });
    try { setRes({ r: await api.upload(`/admin/import/${kind}/check`, fd) }); } catch (err) { setRes({ err: err.message }); }
  };
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Impor Excel" />
    <div class="mb-4" id="kinds"><${Segmented} items=${KINDS} value=${kind} onChange=${pick} /></div>
    <${Card} class="max-w-[980px]">
      <${Step} n="1" title="Unduh contoh file"><div class="mt-2 flex items-center gap-2"><${Button} id="tpl" onClick=${() => api.download(`/admin/import/${kind}/template`, `contoh-${kind}.xlsx`).catch(failMsg)}>Unduh contoh ${label}<//><${Tip} text=${'File Excel berisi nama kolom dan satu baris contoh untuk ' + label.toLowerCase() + '.'} label="Unduh contoh" /></div><//>
      <${Step} n="2" title="Pilih file yang sudah diisi"><div class="text-sm text-ink-3">Format .xlsx, maksimal 5.000 baris.</div>
        <input key=${fileKey} type="file" id="file" accept=".xlsx" class="mt-2 block text-sm" onChange=${onFile} /><//>
      <${Step} n="3" off=${!res || !res.r} title="Periksa">
        ${!res ? html`<div id="res" class="text-sm text-ink-3">Hasil pemeriksaan muncul di sini.</div>`
          : res.busy ? html`<div id="res" class="text-sm text-ink-3">Memeriksa…</div>`
          : res.err ? html`<div id="res" class="msg msg-err">${res.err}</div>`
          : html`<div id="res"><${CheckResult} r=${res.r} key=${res.r.import_id} onCommitted=${() => setFileKey((k) => k + 1)} /></div>`}<//>
    <//>
  </div>`;
}
