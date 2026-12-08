// Komponen bersama POS Mekar (Preact + htm + Tailwind, tema Hangat). 10-frontend §3.
import { html, render } from '../html.js';
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { pushLayer } from './keys.js';
import { num, parseMoney, rupiah } from '../format.js';

export { html };

// ---------- Ikon (sprite dari shared/icons.js) ----------
export function Icon({ name, size = 18, class: cls = '' }) {
  return html`<svg class=${'i ' + cls} width=${size} height=${size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><use href=${'#' + name} /></svg>`;
}

export function Kbd({ children }) { return html`<kbd>${children}</kbd>`; }

// ---------- Button ----------
// variant: default | primary | danger | ghost; size: sm | md | lg
export function Button({ variant, size, icon, kbd, class: cls = '', children, ...rest }) {
  const c = ['btn', variant ? 'btn-' + variant : '', size === 'sm' ? 'btn-sm' : size === 'lg' ? 'btn-lg' : '', cls].join(' ');
  return html`<button type="button" class=${c} ...${rest}>${icon && html`<${Icon} name=${icon} />`}${children}${kbd && html` <kbd>${kbd}</kbd>`}</button>`;
}

export function Badge({ kind = 'muted', children }) { return html`<span class=${'badge badge-' + kind}>${children}</span>`; }

export function Spinner({ size = 18 }) {
  return html`<svg class="motion-safe:animate-spin" width=${size} height=${size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3"><path d="M12 3a9 9 0 1 1-9 9" /></svg>`;
}

// ---------- Input ----------
export function Field({ label, error, children, class: cls = '' }) {
  return html`<label class=${'field ' + cls}><span>${label}</span>${children}${error && html`<small class="text-sm text-danger">${error}</small>`}</label>`;
}

// MoneyInput: kosong dengan placeholder (bukan "0"), titik ribuan saat mengetik. value = angka|null.
export function MoneyInput({ value, onValue, size, class: cls = '', inputRef, ...rest }) {
  const ref = useRef();
  const r = inputRef || ref;
  const onInput = (e) => {
    const el = e.target;
    const v = parseMoney(el.value);
    const fromEnd = el.value.length - el.selectionStart;
    el.value = v == null ? '' : num(v);
    const p = Math.max(0, el.value.length - fromEnd);
    el.setSelectionRange(p, p);
    if (onValue) onValue(v);
  };
  useLayoutEffect(() => {
    const el = r.current;
    if (el && parseMoney(el.value) !== (value == null ? null : value)) el.value = value == null ? '' : num(value);
  }, [value]);
  return html`<input ref=${r} class=${'input money ' + (size === 'lg' ? 'input-lg ' : '') + cls} inputmode="numeric" autocomplete="off" placeholder="Rp 0" onInput=${onInput} ...${rest} />`;
}

// ---------- Segmented ----------
export function Segmented({ items, value, onChange }) {
  return html`<span class="seg">${items.map(([v, label]) => html`<button type="button" class=${v === value ? 'on' : ''} data-v=${v} onClick=${() => onChange(v)}>${label}</button>`)}</span>`;
}

// ---------- Card / EmptyState ----------
export function Card({ title, children, class: cls = '' }) {
  return html`<section class=${'card ' + cls}>${title && html`<h2 class="mb-4 text-lg font-bold">${title}</h2>`}${children}</section>`;
}
export function EmptyState({ icon = 'i-box', title, children }) {
  return html`<div class="grid place-items-center gap-2 py-8 text-center text-ink-3">
    <${Icon} name=${icon} size=${32} /><div class="font-semibold text-ink-2">${title}</div>${children}</div>`;
}

// ---------- NumberRoll: angka berganti dengan geser vertikal singkat ----------
export function NumberRoll({ value, format = rupiah, class: cls = '' }) {
  const [shown, setShown] = useState(value);
  const [k, setK] = useState(0);
  useEffect(() => { if (value !== shown) { setShown(value); setK((x) => x + 1); } }, [value]);
  return html`<span class=${'inline-block overflow-hidden align-bottom ' + cls}><span key=${k} class="inline-block motion-safe:animate-roll-in">${format(shown)}</span></span>`;
}

// ---------- useExit: tahan elemen terpasang selama animasi keluar ----------
export function useExit(open, ms = 120) {
  const [mounted, setMounted] = useState(open);
  const [closing, setClosing] = useState(false);
  useEffect(() => {
    if (open) { setMounted(true); setClosing(false); return undefined; }
    if (!mounted) return undefined;
    setClosing(true);
    const t = setTimeout(() => { setMounted(false); setClosing(false); }, ms);
    return () => clearTimeout(t);
  }, [open]);
  return [mounted, closing];
}

// ---------- Dialog (elemen <dialog> bawaan, dibuka sinkron) ----------
// Props: title, onClose, width, noClose, onKey(e) -> true bila ditangani, autoFocus (selector/ref).
export function Dialog({ title, onClose, width, noClose, onKey, initialFocus, children, actions, class: cls = '' }) {
  const ref = useRef();
  const latest = useRef();
  latest.current = { onKey, onClose, noClose };
  useLayoutEffect(() => {
    const d = ref.current;
    if (!d.open) d.showModal();
    const f = initialFocus ? (typeof initialFocus === 'string' ? d.querySelector(initialFocus) : initialFocus.current)
      : d.querySelector('[autofocus], input:not([type=checkbox]):not([disabled]), textarea, button[data-primary]');
    if (f) { f.focus(); if (f.select && f.tagName === 'INPUT') f.select(); }
    const pop = pushLayer({
      el: d,
      onKey: (e) => {
        const L = latest.current;
        if (L.onKey && L.onKey(e) === true) return true;
        if (e.key === 'Escape') { if (!L.noClose && L.onClose) L.onClose(); return true; }
        if (e.key === 'Enter' && e.target.tagName === 'INPUT' && !e.target.dataset.noenter) {
          const p = d.querySelector('[data-primary]:not([disabled])');
          if (p) { p.click(); return true; }
        }
        return false;
      },
    });
    return () => {
      pop();
      if (d.open) d.close();
      // Chrome kadang mengembalikan fokus ke elemen di belakang dialog tanpa bisa diketik:
      // fokus ulang supaya ketikan berikutnya masuk.
      setTimeout(() => { const a = document.activeElement; if (a && a !== document.body && !d.contains(a)) { a.blur(); a.focus(); } }, 0);
    };
  }, []);
  // Esc bawaan <dialog> (event cancel) dikendalikan pengendali keyboard.
  const onCancel = (e) => e.preventDefault();
  return html`<dialog ref=${ref} class=${'dlg ' + cls} style=${width ? `width:${width}px` : ''} onCancel=${onCancel}>
    ${title != null && html`<header class="mb-4 flex items-center justify-between gap-4">
      <h2 class="text-xl font-bold">${title}</h2>
      ${!noClose && html`<${Button} size="sm" onClick=${onClose}>Batal <kbd>Esc</kbd><//>`}</header>`}
    <div class="grid gap-4">${children}</div>
    ${actions && html`<footer class="mt-6 flex flex-wrap justify-end gap-2">${actions}</footer>`}
  </dialog>`;
}

// ---------- Toast (+ Urungkan) ----------
let toastHost = null;
let toastSeq = 0;
let toasts = [];
function drawToasts() {
  if (!toastHost) { toastHost = document.createElement('div'); document.body.appendChild(toastHost); }
  const ta = document.body.dataset.ui === 'ta';
  render(html`<div class=${'pointer-events-none fixed right-6 z-50 grid justify-items-end gap-2 ' + (ta ? 'top-[76px]' : 'bottom-6')}>
    ${toasts.map((t) => html`<div key=${t.id} class=${'pointer-events-auto flex items-center gap-3 rounded border px-4 py-3 shadow-2 motion-safe:animate-toast-in ' +
      (t.kind === 'err' ? 'border-danger/30 bg-danger-soft text-danger' : t.kind === 'ok' ? 'border-success/30 bg-success-soft text-success-ink' : 'border-line bg-paper text-ink')}>
      <span>${t.msg}</span>
      ${ta && t.kind === 'err' && html`<button type="button" class="border-0 bg-transparent px-1 text-[18px] leading-none text-danger" aria-label="Tutup" onClick=${() => dismiss(t.id)}>✕</button>`}
      ${t.undo && html`<${Button} size="sm" icon="i-undo" onClick=${() => { dismiss(t.id); t.undo(); }}>Urungkan<//>`}</div>`)}
  </div>`, toastHost);
}
function dismiss(id) { toasts = toasts.filter((t) => t.id !== id); drawToasts(); }
// toast('Barang disimpan', 'ok') · toast('Sabun dihapus', '', { undo: fn })
export function toast(msg, kind = '', opts = {}) {
  const id = ++toastSeq;
  toasts = toasts.concat([{ id, msg, kind, undo: opts.undo }]).slice(-4);
  drawToasts();
  const ta = document.body.dataset.ui === 'ta';
  if (!(ta && kind === 'err')) setTimeout(() => dismiss(id), opts.ms || (opts.undo ? (ta ? 8000 : 5000) : (ta ? 4000 : 3000)));
  return id;
}

// ---------- ConfirmDialog (dipasang sementara di body) ----------
export function confirmBox(title, body, okLabel = 'Ya', danger = false) {
  return new Promise((resolve) => {
    const host = document.createElement('div');
    document.body.appendChild(host);
    const done = (v) => { render(null, host); host.remove(); resolve(v); };
    render(html`<${Dialog} title=${title} onClose=${() => done(false)} actions=${html`
      <${Button} onClick=${() => done(false)}>Batal<//>
      <${Button} variant=${danger ? 'danger' : 'primary'} data-primary autofocus onClick=${() => done(true)}>${okLabel}<//>`}>
      <div>${body}</div><//>`, host);
  });
}

export { rupiah, num };

// ---------- Merek: nama toko di depan, "powered by POS Mekar" di bawahnya ----------
// Nama toko diambil dari Pengaturan toko (settings.store_name). Kosong = "POS Mekar" saja.
export const APP_NAME = 'POS Mekar';
export const LOGO_URL = '/shared/brand/logo.png';

export function brandTitle(storeName, part) {
  const n = (storeName || '').trim();
  return (n || APP_NAME) + (part ? ' · ' + part : '');
}

export function BrandLogo({ size = 36, class: cls = '' }) {
  return html`<img src=${LOGO_URL} alt="" width=${size} height=${size} class=${'flex-none select-none ' + cls} style=${`width:${size}px;height:${size}px`} draggable="false" />`;
}

// size: sm (bilah atas), md (menu samping), lg (layar masuk). subCls: warna baris kecil.
export function Brand({ name, size = 'md', collapsed, subCls = 'opacity-70', class: cls = '' }) {
  const n = (name || '').trim();
  const px = size === 'lg' ? 52 : size === 'sm' ? 32 : 38;
  const big = size === 'lg' ? 'text-[22px]' : size === 'sm' ? 'text-[15px]' : 'text-[17px]';
  return html`<span class=${'flex min-w-0 items-center gap-3 ' + cls} title=${n ? n + ' · powered by ' + APP_NAME : APP_NAME}>
    <${BrandLogo} size=${px} />
    ${!collapsed && html`<span class="min-w-0 leading-tight">
      <b class=${'block font-bold ' + (size === 'sm' ? 'truncate ' : 'break-words ') + big + (n ? ' uppercase tracking-[.04em]' : '')}>${n || APP_NAME}</b>
      ${n && html`<small class=${'block whitespace-nowrap text-[11px] font-medium ' + subCls}>powered by ${APP_NAME}</small>`}
    </span>`}
  </span>`;
}
