// Pencarian cepat (Ctrl K): hasil dikelompokkan Barang, Member, Struk, Halaman (spesifikasi 06 §5b).
import { html } from '../shared/html.js';
import { useEffect, useRef, useState } from 'preact/hooks';
import { Icon } from '../shared/ui/index.js';
import { api, can } from './lib.js';

const STRUK = /^[A-Za-z]{1,3}\d*-?\d{4,}/;

export function Palette({ pages, onOpenRef }) {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState('');
  const [res, setRes] = useState([]);
  const [sel, setSel] = useState(0);
  const inp = useRef();
  useEffect(() => {
    onOpenRef.current = () => { setOpen(true); setTimeout(() => inp.current && inp.current.focus(), 0); };
    const k = (e) => {
      const t = e.target && e.target.tagName;
      const typing = t === 'INPUT' || t === 'TEXTAREA' || t === 'SELECT';
      if (((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') || (e.key === '/' && !typing)) { e.preventDefault(); onOpenRef.current(); }
    };
    window.addEventListener('keydown', k);
    return () => window.removeEventListener('keydown', k);
  }, []);
  useEffect(() => {
    if (!open) return undefined;
    const v = q.trim();
    if (v.length < 2) { setRes([]); return undefined; }
    let live = true;
    const h = setTimeout(async () => {
      const out = [];
      const lc = v.toLowerCase();
      if (can('product.view')) {
        try { const r = await api.get('/admin/products?per_page=5&q=' + encodeURIComponent(v)); (r.items || []).slice(0, 5).forEach((p) => out.push({ g: 'Barang', t: p.name, s: [p.code, (p.barcodes || '').split(',')[0]].filter(Boolean).join(' · '), go: () => { location.hash = '#/products/' + p.id; }, exact: (p.barcodes || '').split(',').includes(v) })); } catch (e) { /* abaikan */ }
      }
      if (can('member.manage')) {
        try { const r = await api.get('/admin/members/pick?q=' + encodeURIComponent(v)); (r || []).slice(0, 5).forEach((m) => out.push({ g: 'Member', t: m.name, s: m.phone || '', go: () => { location.hash = '#/members'; } })); } catch (e) { /* abaikan */ }
      }
      if (can('report.view') && STRUK.test(v)) out.push({ g: 'Struk', t: `Cari struk "${v}"`, s: 'Buka laporan Transaksi', go: () => { try { sessionStorage.setItem('posmekar.admin.gq', v); } catch (e) { /* abaikan */ } location.hash = '#/reports/transactions'; location.reload(); } });
      pages.filter((p) => p.label.toLowerCase().includes(lc)).slice(0, 5).forEach((p) => out.push({ g: 'Halaman', t: p.label, s: p.group || '', go: () => { location.hash = p.href; } }));
      if (!live) return;
      const ex = out.findIndex((o) => o.exact);
      if (ex > 0) out.unshift(out.splice(ex, 1)[0]);
      setRes(out); setSel(0);
    }, 300);
    return () => { live = false; clearTimeout(h); };
  }, [q, open]);
  if (!open) return null;
  const close = () => { setOpen(false); setQ(''); setRes([]); };
  const run = (r) => { close(); r.go(); };
  const key = (e) => {
    if (e.key === 'Escape') { e.preventDefault(); close(); }
    else if (e.key === 'ArrowDown') { e.preventDefault(); setSel((sel + 1) % Math.max(1, res.length)); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setSel((sel + res.length - 1) % Math.max(1, res.length)); }
    else if (e.key === 'Enter' && res[sel]) { e.preventDefault(); run(res[sel]); }
  };
  let last = '';
  return html`<div class="fixed inset-0 z-50 bg-ink/30" onMouseDown=${(e) => { if (e.target === e.currentTarget) close(); }}>
    <div class="mx-auto mt-[72px] w-[560px] max-w-[92vw] overflow-hidden rounded-lg border border-line bg-paper shadow-2" role="dialog" aria-label="Pencarian cepat">
      <div class="relative border-b border-line"><span class="pointer-events-none absolute left-4 top-0 flex h-[52px] items-center text-ink-3"><${Icon} name="i-search" size=${20} /></span>
        <input ref=${inp} id="palq" class="h-[52px] w-full border-0 bg-transparent pl-[48px] pr-4 text-[16px] outline-none" placeholder="Cari barang, member, nomor struk, atau halaman…" value=${q} onInput=${(e) => setQ(e.target.value)} onKeyDown=${key} /></div>
      <div class="max-h-[360px] overflow-auto p-2">
        ${q.trim().length < 2 ? html`<div class="px-3 py-6 text-center text-ink-3">Ketik minimal 2 huruf. Scan barcode di sini untuk langsung membuka barangnya.</div>`
          : !res.length ? html`<div class="px-3 py-6 text-center text-ink-3">Tidak ada hasil untuk "${q.trim()}".</div>`
          : res.map((r, i) => { const head = r.g !== last; last = r.g; return html`${head && html`<div class="px-3 pb-1 pt-2 text-xs font-semibold uppercase tracking-wide text-ink-3">${r.g}</div>`}
            <button type="button" class=${'flex w-full items-center justify-between rounded-sm border-0 px-3 py-2 text-left ' + (i === sel ? 'bg-primary-soft' : 'bg-transparent hover:bg-canvas')} onMouseEnter=${() => setSel(i)} onClick=${() => run(r)}><b>${r.t}</b><span class="text-sm text-ink-3">${r.s}</span></button>`; })}
      </div>
      <div class="flex gap-4 border-t border-line px-4 py-2 text-xs text-ink-3"><span>↑↓ pilih</span><span>Enter buka</span><span>Esc tutup</span></div>
    </div></div>`;
}
