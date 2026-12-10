// Komponen halaman admin (Preact). Dipakai halaman yang sudah dipindah dari versi lama.
import { html, render } from '../shared/html.js';
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { Button, Icon, Segmented, toast, Dialog, MoneyInput, confirmBox } from '../shared/ui/index.js';
import { num, rupiah } from '../shared/format.js';
import { api, periodRange, iso } from './lib.js';

export { html, Button, Icon, Segmented, toast, num, rupiah, Dialog, MoneyInput };

// Judul halaman + keterangan + tombol kanan.
export const crumb = { v: [] };
export const TA = typeof document !== 'undefined' && document.body && document.body.dataset.ui === 'ta';

// Tip: ikon ⓘ kecil; penjelasan tampil saat diklik/Enter atau diarahkan kursor, tutup dengan Esc/klik luar.
export function Tip({ text, label = 'Keterangan', class: cls = '' }) {
  const [pos, setPos] = useState(null);
  const ref = useRef();
  const pop = useRef();
  // Ukur popup sebenarnya lalu geser/balik agar selalu di dalam layar (juga di dalam dialog yang bergeser).
  // position:fixed ikut bergeser bila ada leluhur ber-transform/animasi (mis. animasi masuk halaman atau dialog):
  // selisih posisi sebenarnya dengan yang diminta dikoreksi dulu, baru dijepit ke tepi layar.
  useLayoutEffect(() => {
    const el = pop.current;
    if (!pos || !el) return;
    el.style.transform = '';
    const r = el.getBoundingClientRect();
    const ox = pos.left - r.left, oy = pos.top - r.top;
    const vw = document.documentElement.clientWidth || window.innerWidth, vh = window.innerHeight;
    let left = pos.left, top = pos.top;
    if (left + r.width > vw - 8) left = vw - 8 - r.width;
    if (left < 8) left = 8;
    if (top + r.height > vh - 8) top = pos.above - r.height;
    if (top < 8) top = 8;
    const dx = ox + left - pos.left, dy = oy + top - pos.top;
    if (dx || dy) el.style.transform = `translate(${Math.round(dx)}px,${Math.round(dy)}px)`;
    el.style.visibility = '';
  }, [pos]);
  useEffect(() => {
    if (!pos) return undefined;
    const f = (e) => { if (ref.current && !ref.current.contains(e.target)) setPos(null); };
    const k = (e) => { if (e.key === 'Escape') { setPos(null); e.stopPropagation(); } };
    const sc = () => setPos(null);
    document.addEventListener('mousedown', f); document.addEventListener('keydown', k, true); window.addEventListener('scroll', sc, true);
    return () => { document.removeEventListener('mousedown', f); document.removeEventListener('keydown', k, true); window.removeEventListener('scroll', sc, true); };
  }, [pos]);
  if (!text) return null;
  const show = (e, byClick) => {
    const r = e.currentTarget.getBoundingClientRect();
    const vw = document.documentElement.clientWidth || window.innerWidth;
    const w = Math.min(320, vw - 16);
    const left = Math.max(8, Math.min(r.left + r.width / 2 - w / 2, vw - w - 8));
    setPos({ left, w, top: r.bottom + 6, above: r.top - 6, byClick: !!byClick });
  };
  return html`<span class=${'tip inline-block align-middle ' + cls} ref=${ref}><button type="button" class="tip-btn inline-grid h-5 w-5 cursor-help place-items-center rounded-full border border-line-2 bg-paper text-[12px] font-semibold leading-none text-ink-3 hover:text-ink" aria-label=${label + ': ' + text} aria-expanded=${pos ? 'true' : 'false'}
    onClick=${(e) => { e.stopPropagation(); if (pos && pos.byClick) setPos(null); else show(e, true); }} onMouseEnter=${(e) => { if (!pos) show(e, false); }} onMouseLeave=${() => setPos((q) => (q && q.byClick ? q : null))}>i</button>
    ${pos && html`<div role="tooltip" ref=${pop} style=${`position:fixed;left:${pos.left}px;top:${pos.top}px;width:${pos.w}px;visibility:hidden`} class="tip-pop z-[60] rounded-lg border border-line bg-paper p-3 text-left text-sm font-normal leading-snug text-ink-2 shadow-2">${text}</div>`}</span>`;
}

export function PageHead({ title, sub, tip, children }) {
  const ti = tip && html` <${Tip} text=${tip} label=${'Tentang ' + (typeof title === 'string' ? title : 'halaman ini')} />`;
  if (TA) return html`<div class="mb-6 flex flex-wrap items-center gap-4">
    <div class="min-w-[240px] flex-1"><h1 class="text-[24px] font-bold leading-tight">${title}${ti}</h1>${crumb.v.length > 1 && html`<div class="mt-1 flex items-center gap-2 text-sm text-ink-3">${crumb.v.map((c, i) => html`${i > 0 && html`<span>›</span>`}${c.href && i < crumb.v.length - 1 ? html`<a href=${c.href} class="text-ink-3 no-underline hover:text-ink">${c.label}</a>` : html`<span class=${i === crumb.v.length - 1 ? 'font-medium text-ink' : ''}>${c.label}</span>`}`)}</div>`}${sub && html`<p class="mt-1 text-sm text-ink-3">${sub}</p>`}</div>
    <div class="flex flex-wrap items-center gap-2">${children}</div></div>`;
  return html`<div class="mb-4 flex flex-wrap items-center gap-2">
    <div class="min-w-[240px] flex-1"><h1 class="text-xl font-bold">${title}${ti}</h1>${sub && html`<p class="mt-1 text-sm text-ink-3">${sub}</p>`}</div>
    ${children}</div>`;
}

// Tautan berbentuk tombol.
export function LinkButton({ href, variant, size, icon, children, ...rest }) {
  const c = ['btn', variant ? 'btn-' + variant : '', size === 'sm' ? 'btn-sm' : ''].join(' ');
  return html`<a href=${href} class=${c} ...${rest}>${icon && html`<${Icon} name=${icon} />`}${children}</a>`;
}

// Tabel data. cols: [{key, label, num, money, int, render(row), w}]
// opsi: onRow, empty, rowClass, total (objek nilai baris total), sortable.
function cellVal(c, r) {
  if (c.render) return c.render(r);
  const v = r[c.key];
  if (c.money) return v == null ? '-' : rupiah(v);
  if (c.int) return v == null ? '-' : num(v);
  return v;
}
export function RowMenu({ items }) {
  const [pos, setPos] = useState(null);
  const ref = useRef();
  useEffect(() => {
    if (!pos) return undefined;
    const f = (e) => { if (ref.current && !ref.current.contains(e.target)) setPos(null); };
    const k = (e) => { if (e.key === 'Escape') setPos(null); };
    const sc = () => setPos(null);
    document.addEventListener('mousedown', f); document.addEventListener('keydown', k); window.addEventListener('scroll', sc, true);
    return () => { document.removeEventListener('mousedown', f); document.removeEventListener('keydown', k); window.removeEventListener('scroll', sc, true); };
  }, [pos]);
  const list = items.filter(Boolean);
  const openMenu = (e) => {
    e.stopPropagation();
    if (pos) { setPos(null); return; }
    const r = e.currentTarget.getBoundingClientRect();
    const h = list.length * 38 + 12;
    setPos({ right: Math.max(8, window.innerWidth - r.right), top: r.bottom + h > window.innerHeight ? Math.max(8, r.top - h) : r.bottom + 2 });
  };
  return html`<span class="kebab inline-block" ref=${ref}><button type="button" class="grid h-9 w-9 place-items-center rounded-sm border-0 bg-transparent text-[20px] text-ink-3 hover:bg-canvas" aria-label="Aksi lain" aria-haspopup="menu" onClick=${openMenu}>⋮</button>
    ${pos && html`<div role="menu" style=${`position:fixed;right:${pos.right}px;top:${pos.top}px`} class="z-40 grid min-w-[190px] gap-px rounded-lg border border-line bg-paper p-1 text-left shadow-2">${list.map(([label, fn, danger]) => html`<button type="button" role="menuitem" class=${'rounded-sm border-0 bg-transparent px-3 py-2 text-left hover:bg-canvas ' + (danger ? 'text-danger' : 'text-ink')} onClick=${(e) => { e.stopPropagation(); setPos(null); fn(); }}>${label}</button>`)}</div>`}</span>`;
}

// Kolom aksi tabel (TA): aksi pertama jadi tombol kecil, sisanya di menu ⋮.
export function RowActions({ items }) {
  const list = items.filter(Boolean);
  if (!list.length) return null;
  return html`<span class="whitespace-nowrap"><button type="button" class="btn btn-sm mr-1" onClick=${(e) => { e.stopPropagation(); list[0][1](); }}>${list[0][0]}</button>${list.length > 1 && html`<${RowMenu} items=${list.slice(1)} />`}</span>`;
}

// Kotak galat memuat dengan tombol coba lagi (TA); versi lama tetap msg-err biasa.
export function ErrBox({ msg, onRetry }) {
  return html`<div class="msg msg-err mb-4 flex items-center justify-between gap-3"><span>Data belum bisa dimuat. ${msg}</span>${onRetry && html`<button type="button" class="btn btn-sm" onClick=${onRetry}>Coba lagi</button>`}</div>`;
}

export function DataTable({ cols, rows, onRow, empty = 'Belum ada data.', rowClass, id, total, sortable, pageSize = 50, actions }) {
  const [sort, setSort] = useState({ key: null, dir: 1 });
  const [pg, setPg] = useState(1);
  useEffect(() => { setPg(1); }, [rows]);
  let list = rows;
  if (sortable && sort.key) {
    list = rows.slice().sort((a, b) => {
      const x = a[sort.key]; const y = b[sort.key];
      if (typeof x === 'number' && typeof y === 'number') return (x - y) * sort.dir;
      return String(x == null ? '' : x).localeCompare(String(y == null ? '' : y), 'id') * sort.dir;
    });
  }
  const all = list.length;
  if (pageSize && all > pageSize) list = list.slice((pg - 1) * pageSize, pg * pageSize);
  if (TA && actions && !cols.some((c) => c.key === '_act')) cols = cols.concat([{ key: '_act', label: '', render: (r) => html`<${RowActions} items=${actions(r)} />` }]);
  const loading = TA && !list.length && empty === 'Memuat…';
  const isNum = (c) => c.num || c.money || c.int;
  const tdc = (c) => (isNum(c) ? 'whitespace-nowrap text-right tabular-nums' : c.nowrap ? 'whitespace-nowrap' : '');
  const click = (k) => sortable && setSort((s) => (s.key === k ? { key: k, dir: -s.dir } : { key: k, dir: 1 }));
  return html`<div><div class="tbl-wrap overflow-auto rounded-lg border border-line bg-paper shadow-1">
    <table class="tbl" id=${id}><thead class="bg-canvas/60"><tr>${cols.map((c) => html`<th class=${(isNum(c) ? 'text-right ' : '') + (sortable ? 'cursor-pointer select-none hover:text-ink' : '')}
      style=${c.w ? `width:${c.w}px` : ''} onClick=${() => click(c.key)}>${c.label}${sortable && sort.key === c.key ? (sort.dir > 0 ? ' ▲' : ' ▼') : ''}</th>`)}</tr></thead>
    <tbody>${list.length ? list.map((r) => html`<tr class=${(onRow ? 'cursor-pointer transition-colors duration-fast hover:bg-select/60 ' : '') + (rowClass ? rowClass(r) || '' : '')}
        onClick=${onRow && ((e) => { if (!e.target.closest('button,a,input,select')) onRow(r); })}>
        ${cols.map((c) => html`<td class=${tdc(c)}>${cellVal(c, r)}</td>`)}</tr>`)
      : loading ? [0, 1, 2, 3, 4].map(() => html`<tr>${cols.map(() => html`<td><span class="skel"></span></td>`)}</tr>`)
      : html`<tr><td colspan=${cols.length} class="py-12 text-center text-ink-3">${TA && html`<div class="mx-auto mb-2 grid h-12 w-12 place-items-center rounded-full bg-canvas text-ink-3"><${Icon} name="i-box" size=${24} /></div>`}${empty}</td></tr>`}
    ${total && html`<tr class="bg-canvas/60 font-bold">${cols.map((c) => html`<td class=${'border-t-2 border-ink ' + tdc(c)}>${c.key in total ? (c.money ? rupiah(total[c.key]) : c.int ? num(total[c.key]) : total[c.key]) : ''}</td>`)}</tr>`}
    </tbody></table></div>${pageSize > 0 && all > pageSize && html`<${Pager} total=${all} page=${pg} per=${pageSize} onPage=${setPg} />`}</div>`;
}

// Daftar keterangan: [[label, nilai], ...]
export function KV({ rows }) {
  return html`<dl class="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2">${rows.filter(Boolean).map(([a, b]) => html`<dt class="text-ink-3">${a}</dt><dd class="font-semibold">${b}</dd>`)}</dl>`;
}

// Baris nilai sederhana (label kiri, angka kanan).
export function Rows({ rows }) {
  return html`<table class="w-full">${rows.filter(Boolean).map(([a, b, strong]) => html`<tr class="border-b border-line last:border-0"><td class=${'py-2 ' + (strong ? 'font-bold' : '')}>${a}</td><td class=${'py-2 text-right tabular-nums ' + (strong ? 'font-bold' : '')}>${b}</td></tr>`)}</table>`;
}

// Kolom cari dengan ikon.
export function SearchBox({ value, onInput, placeholder, inputRef, class: cls = '' }) {
  return html`<div class=${'relative max-w-[420px] flex-1 ' + cls}><span class="pointer-events-none absolute left-3 top-0 flex h-ctl items-center text-ink-3"><${Icon} name="i-search" /></span>
    <input ref=${inputRef} class="input q pl-[40px]" type="search" placeholder=${placeholder} value=${value} onInput=${(e) => onInput(e.target.value)} /></div>`;
}

// Halaman dengan dialog sederhana: Dialog dengan Batal + tombol utama.
export function FormDialog({ title, width = 520, onClose, okLabel = 'Simpan', danger, onOk, busy, children, okId = 'ok' }) {
  const dirty = useRef(false);
  const close = async () => {
    if (TA && dirty.current && !(await confirmBox('Buang perubahan?', 'Isian yang sudah diubah belum disimpan.', 'Buang', true))) return;
    onClose();
  };
  return html`<${Dialog} title=${title} width=${width} onClose=${close}
    actions=${html`<${Button} onClick=${close}>Batal<//><${Button} variant=${danger ? 'danger' : 'primary'} data-primary id=${okId} disabled=${busy} onClick=${onOk}>${busy && TA ? 'Menyimpan…' : okLabel}<//>`}><div onInput=${() => { dirty.current = true; }} onChange=${() => { dirty.current = true; }}>${children}</div><//>`;
}

export function Pager({ total, page, per, onPage }) {
  const pages = Math.max(1, Math.ceil(total / per));
  if (!total) return null;
  if (TA) {
    const nums = [];
    const add = (n) => { if (!nums.includes(n) && n >= 1 && n <= pages) nums.push(n); };
    [1, page - 1, page, page + 1, pages].forEach(add);
    nums.sort((a, b) => a - b);
    const items = [];
    nums.forEach((n, i) => { if (i && n - nums[i - 1] > 1) items.push(html`<span class="px-1 text-ink-3">…</span>`); items.push(html`<button type="button" class=${n === page ? 'on' : ''} onClick=${() => onPage(n)}>${num(n)}</button>`); });
    const lo = (page - 1) * per + 1; const hi = Math.min(total, page * per);
    return html`<div class="flex flex-wrap items-center justify-between gap-3 px-2 py-4 text-sm text-ink-3"><span>Menampilkan <b class="text-ink">${num(lo)}–${num(hi)}</b> dari <b class="text-ink">${num(total)}</b></span>
      ${pages > 1 && html`<div class="pgn flex items-center gap-1"><button type="button" disabled=${page <= 1} onClick=${() => onPage(page - 1)}>‹</button>${items}<button type="button" disabled=${page >= pages} onClick=${() => onPage(page + 1)}>›</button></div>`}
      <span>${num(per)} baris per halaman</span></div>`;
  }
  return html`<div class="mt-2 flex items-center justify-end gap-2 text-sm text-ink-3">${num(total)} data
    ${pages > 1 && html`<span>· halaman ${page} dari ${pages}</span>
      <${Button} size="sm" disabled=${page <= 1} onClick=${() => onPage(page - 1)}>◀<//><${Button} size="sm" disabled=${page >= pages} onClick=${() => onPage(page + 1)}>▶<//>`}</div>`;
}

export function Card({ title, tip, children, class: cls = '', right }) {
  return html`<section class=${'card grid gap-4 ' + cls}>${(title || right) && html`<div class="flex items-center justify-between gap-2"><h2 class="text-base font-bold">${title}${tip && html` <${Tip} text=${tip} label=${'Tentang ' + title} />`}</h2>${right}</div>`}${children}</section>`;
}

// Bungkus fungsi DOM lama (mis. editor bahan racikan) di dalam komponen.
export function LegacyBlock({ mount, deps = [], class: cls = '' }) {
  const ref = useRef();
  useEffect(() => { ref.current.innerHTML = ''; return mount(ref.current); }, deps);
  return html`<div ref=${ref} class=${'legacy ' + cls}></div>`;
}

// Nilai yang ikut berubah setelah jeda (kolom cari).
export function useDebounced(v, ms = 250) {
  const [d, setD] = useState(v);
  useEffect(() => { const t = setTimeout(() => setD(v), ms); return () => clearTimeout(t); }, [v]);
  return d;
}

// Muat data async; reload() memuat ulang.
export function useLoad(fn, deps) {
  const [st, setSt] = useState({ data: null, err: '', busy: true });
  const [k, setK] = useState(0);
  useEffect(() => {
    let live = true;
    setSt((s) => ({ ...s, busy: true }));
    fn().then((data) => live && setSt({ data, err: '', busy: false }), (e) => live && setSt((s) => ({ ...s, err: e.message || String(e), busy: false })));
    return () => { live = false; };
  }, deps.concat([k]));
  return [st, () => setK((x) => x + 1)];
}

// Pesan galat API ke toast; kembalikan peta galat per kolom.
export function failMsg(e) {
  toast(e.message || String(e), 'err');
  const fields = (e && e.fields) || {};
  if (TA) {
    setTimeout(() => {
      let first = null;
      Object.keys(fields).forEach((k) => {
        const el = document.querySelector(`dialog[open] [name="${k}"], #main [name="${k}"]`);
        if (!el) return;
        el.classList.add('is-invalid');
        el.addEventListener('input', () => el.classList.remove('is-invalid'), { once: true });
        if (!first) first = el;
      });
      if (first) first.focus();
    }, 60);
  }
  return fields;
}

export function FieldErr({ msg }) { return msg ? html`<small class="text-sm text-danger">${msg}</small>` : null; }

export function Badge({ kind = 'muted', children }) { return html`<span class=${'badge badge-' + kind + ' text-xs tracking-wide'}>${children}</span>`; }

// ---------- Periode laporan ----------

function shiftDate(period, date, dir) {
  const [y, m, d0] = date.split('-').map(Number);
  const d = new Date(y, m - 1, d0);
  if (period === 'week') d.setDate(d.getDate() + 7 * dir);
  else if (period === 'month') d.setMonth(d.getMonth() + dir, 1);
  else if (period === 'year') d.setFullYear(d.getFullYear() + dir);
  else d.setDate(d.getDate() + dir);
  return iso(d);
}

// PeriodNav: value {period, date, from, to}; onChange(nilai baru). range = tampilkan pilihan "Rentang tanggal".
export function PeriodNav({ value, onChange, range }) {
  const isRange = value.period === 'range';
  const r = isRange ? null : periodRange(value.period, value.date);
  const set = (p) => onChange({ ...value, ...p });
  const items = [['day', 'Harian'], ['week', 'Mingguan'], ['month', 'Bulanan'], ['year', 'Tahunan']].concat(range ? [['range', 'Rentang tanggal']] : []);
  const today = iso(new Date());
  return html`<div class="mb-4 flex flex-wrap items-center gap-2" id="pn">
    <span class="text-ink-3">Periode:</span>
    <span class="pseg"><${Segmented} items=${items} value=${value.period} onChange=${(v) => set(v === 'range' ? { period: v, from: value.from || value.date, to: value.to || value.date } : { period: v })} /></span>
    ${isRange ? html`<input type="date" name="from" class="input h-ctl-sm w-auto" value=${value.from} max=${value.to} onChange=${(e) => e.target.value && set({ from: e.target.value })} />
      <span class="text-ink-3">sampai</span>
      <input type="date" name="to" class="input h-ctl-sm w-auto" value=${value.to} min=${value.from} max=${today} onChange=${(e) => e.target.value && set({ to: e.target.value })} />`
    : html`<${Button} size="sm" data-d="-1" onClick=${() => set({ date: shiftDate(value.period, value.date, -1) })}>◀<//>
    <b class="min-w-[200px] text-center">${r.label}</b>
    <${Button} size="sm" data-d="1" disabled=${r.to >= today} onClick=${() => set({ date: shiftDate(value.period, value.date, 1) })}>▶<//>
    <input type="date" class="input h-ctl-sm w-auto" value=${value.date} title="Pilih tanggal" onChange=${(e) => e.target.value && set({ date: e.target.value })} />`}
  </div>`;
}

// Tombol Unduh Excel/PDF laporan.
export function DownloadButtons({ kind, query, rows }) {
  const [busy, setBusy] = useState('');
  const get = async (f) => {
    // PDF ribuan baris: tawarkan mempersempit filter dulu (PDF hanya mengikuti filter yang sedang aktif).
    if (f === 'pdf' && rows > 500 && !(await confirmBox('PDF sangat panjang', html`<div>Laporan ini <b>${num(rows)} baris</b> (sekitar ${num(Math.ceil(rows / 45))} halaman). Persempit dulu lewat kategori atau filter di atas halaman, atau pakai Excel. PDF mengikuti filter yang sedang aktif.</div>`, 'Tetap unduh PDF'))) return;
    setBusy(f);
    try { await api.download(`/admin/reports/${kind}?${query}&format=${f}`, kind + '.' + f); } catch (e) { toast(e.message, 'err'); }
    setBusy('');
  };
  return html`<span class="inline-flex gap-2">
    <${Button} icon="i-file" data-f="xlsx" disabled=${!!busy} onClick=${() => get('xlsx')}>Unduh Excel<//>
    <${Button} icon="i-file" data-f="pdf" disabled=${!!busy} onClick=${() => get('pdf')}>Unduh PDF<//></span>`;
}

// ---------- Kolom cari barang (nama/kode/scan) ----------
// onPick(produk lengkap, unit_id|null). kinds: jenis yang boleh dipilih.
export function ProductPicker({ onPick, kinds, kindMsg, placeholder, name = 'pick', inputRef }) {
  const [items, setItems] = useState([]);
  const [sel, setSel] = useState(0);
  const [q, setQ] = useState('');
  const own = useRef();
  const ref = inputRef || own;
  const allowed = (k) => !kinds || kinds.includes(k || 'goods');
  const pick = (full, uid) => {
    if (!allowed(full.kind)) { toast(`${full.name}: ${kindMsg || 'jenis barang ini tidak bisa dipilih di sini'}`, 'err'); return; }
    onPick(full, uid);
  };
  const dq = useDebounced(q.trim(), 200);
  useEffect(() => {
    if (dq.length < 2) { setItems([]); return undefined; }
    let live = true;
    api.get('/admin/products?per_page=10&q=' + encodeURIComponent(dq)).then((r) => { if (live) { setItems(r.items.filter((p) => allowed(p.kind))); setSel(0); } }, () => live && setItems([]));
    return () => { live = false; };
  }, [dq]);
  const clear = () => { setQ(''); setItems([]); if (ref.current) ref.current.value = ''; };
  const choose = async (p) => {
    clear();
    try { pick(await api.get('/admin/products/' + p.id), null); } catch (e) { toast(e.message, 'err'); }
  };
  const onKey = async (e) => {
    if (e.key === 'ArrowDown') { e.preventDefault(); setSel((s) => Math.min(items.length - 1, s + 1)); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setSel((s) => Math.max(0, s - 1)); }
    else if (e.key === 'Escape' && items.length) { e.stopPropagation(); setItems([]); }
    else if (e.key === 'Enter') {
      e.preventDefault();
      const v = e.target.value.trim();
      if (!v) return;
      let list = items;
      if (/^\d{6,}$/.test(v) || !list.length) {
        try {
          const r = await api.get('/admin/lookup/' + encodeURIComponent(v));
          if (r.type === 'unit') { clear(); pick(await api.get('/admin/products/' + r.unit.product_id), r.unit.unit_id); return; }
        } catch (err) { /* cari dengan nama */ }
        if (!list.length && v !== dq) {
          try { list = (await api.get('/admin/products?per_page=10&q=' + encodeURIComponent(v))).items.filter((p) => allowed(p.kind)); } catch (err) { list = []; }
        }
        if (!list.length) { toast('Barang ' + v + ' tidak ditemukan', 'err'); return; }
      }
      choose(list[Math.min(sel, list.length - 1)]);
    }
  };
  const stockOf = (p) => (p.kind === 'recipe' ? 'tanpa stok' : p.kind === 'coin' ? num(p.stock_qty) + ' koin' : 'stok ' + num(p.stock_qty) + ' ' + p.base_unit);
  return html`<div class="relative">
    <span class="pointer-events-none absolute left-3 top-0 flex h-ctl items-center text-ink-3"><${Icon} name="i-search" /></span>
    <input ref=${ref} name=${name} class="input pl-[40px]" autocomplete="off" placeholder=${placeholder || 'Cari nama atau scan barcode'} onInput=${(e) => setQ(e.target.value)} onKeyDown=${onKey}
      onBlur=${() => setTimeout(() => setItems([]), 200)} />
    ${items.length > 0 && html`<div class="suggest absolute left-0 right-0 top-full z-30 mt-1 max-h-[320px] overflow-auto rounded-lg border border-line-2 bg-paper p-1 shadow-2 motion-safe:animate-fade-in">
      ${items.map((p, i) => html`<div data-i=${i} class=${'flex cursor-pointer items-center justify-between gap-3 rounded px-3 py-2 ' + (i === sel ? 'sel bg-select' : 'hover:bg-canvas')} onMouseDown=${(e) => { e.preventDefault(); choose(p); }}>
        <span><b>${p.name}</b>${p.kind === 'recipe' ? html` <${Badge}>RACIKAN<//>` : p.kind === 'coin' ? html` <${Badge}>KOIN<//>` : ''} <span class="text-sm text-ink-3">${p.code || ''}</span></span>
        <span class="text-sm text-ink-3">${p.price_mode === 'open' ? 'harga diisi · ' : ''}${stockOf(p)}</span></div>`)}</div>`}
  </div>`;
}

// ---------- Dialog lepas (dibuka dari mana saja) ----------
const openDlgs = new Set();
// showDialog((close) => html`<${Dialog} ...>`) ; kembalikan fungsi tutup.
export function showDialog(make) {
  const host = document.createElement('div');
  document.body.appendChild(host);
  const close = () => { if (!openDlgs.has(close)) return; openDlgs.delete(close); render(null, host); host.remove(); };
  openDlgs.add(close);
  render(make(close), host);
  return close;
}
export function closeAllDialogs() { Array.from(openDlgs).forEach((c) => c()); }

// Pilih satuan barang (langsung jika uid diberikan atau hanya satu satuan aktif). Promise<unit|null>.
export function chooseUnit(p, uid) {
  const units = p.units.filter((u) => u.active !== 0);
  if (uid || units.length === 1) return Promise.resolve(units.find((u) => u.id === uid) || units[0]);
  return new Promise((res) => {
    const close = showDialog((c) => html`<${Dialog} title=${p.name + ' · pilih satuan'} width=${420} onClose=${() => { c(); res(null); }}>
      <div class="grid gap-2">${units.map((u, i) => html`<${Button} class="w-full justify-between" data-i=${i} onClick=${() => { close(); res(u); }}>
        <span>${u.name}${u.factor > 1 ? ' isi ' + num(u.factor) : ''}</span><span class="tabular-nums text-ink-3">${rupiah(u.price)}</span><//>`)}</div><//>`);
  });
}

// Kotak centang dengan teks.
export function Check({ name, checked, onChange, children, id }) {
  return html`<label class="inline-flex cursor-pointer items-center gap-2"><input type="checkbox" id=${id} name=${name} class="h-5 w-5 accent-primary" checked=${checked} onChange=${(e) => onChange(e.target.checked)} /><span>${children}</span></label>`;
}

// Tombol kembali kecil.
export function BackLink({ href }) { return html`<a href=${href} class="btn btn-sm">← Kembali</a>`; }

// Jumlah stok: "120 pcs (5 dus + 0)".
export function StockText({ qty, base, bigFactor, bigUnit }) {
  let rest = '';
  if (bigFactor > 1 && Math.abs(qty) >= bigFactor) {
    const big = Math.trunc(qty / bigFactor); const r = qty - big * bigFactor;
    rest = html` <span class="text-sm text-ink-3">(${num(big)} ${bigUnit}${r ? ' + ' + num(r) : ''})</span>`;
  }
  return html`${num(qty)} ${base || ''}${rest}`;
}
export const stockPlain = (qty, base) => `${num(qty)} ${base || ''}`;

// Pilihan satuan <option> untuk barang.
export const UnitOptions = ({ p }) => p.units.filter((u) => u.active !== 0).map((u) => html`<option value=${String(u.id)}>${u.name}${u.factor > 1 ? ' isi ' + u.factor : ''}</option>`);
export const baseCost = (p) => (p.last_cost_c != null ? p.last_cost_c : p.ref_cost_c || 0);
export const unitFactor = (p, uid) => (p.units.find((u) => u.id === uid) || { factor: 1 }).factor;

// Form halaman penuh (TA): bila ada isian diubah lalu klik tautan keluar, tanya "Buang perubahan?".
export function useLeaveGuard() {
  useEffect(() => {
    if (!TA) return undefined;
    let dirty = false;
    const inp = (e) => { if (e.target.closest && e.target.closest('#main') && !e.target.closest('dialog')) dirty = true; };
    const clk = async (e) => {
      if (!dirty) return;
      const a = e.target.closest && e.target.closest('a[href^="#/"]');
      if (!a || a.getAttribute('href') === location.hash) return;
      e.preventDefault(); e.stopPropagation();
      const href = a.getAttribute('href');
      if (await confirmBox('Buang perubahan?', 'Isian yang sudah diubah belum disimpan.', 'Buang', true)) { dirty = false; location.hash = href; }
    };
    const unload = (e) => { if (dirty) { e.preventDefault(); e.returnValue = ''; } };
    document.addEventListener('input', inp, true);
    document.addEventListener('click', clk, true);
    window.addEventListener('beforeunload', unload);
    return () => { document.removeEventListener('input', inp, true); document.removeEventListener('click', clk, true); window.removeEventListener('beforeunload', unload); };
  }, []);
}

// Tandai satu kolom bermasalah (TA): garis merah + pesan di bawahnya, hilang saat diubah.
export function flagField(name, msg) {
  const el = document.querySelector(`#main [name="${name}"]`);
  if (!el) return false;
  el.classList.add('is-invalid');
  const m = document.createElement('small');
  m.className = 'fld-msg block text-sm text-danger';
  m.textContent = msg;
  el.insertAdjacentElement('afterend', m);
  const clear = () => { el.classList.remove('is-invalid'); m.remove(); };
  el.addEventListener('input', clear, { once: true }); el.addEventListener('change', clear, { once: true });
  el.focus(); el.scrollIntoView({ block: 'center' });
  return true;
}
