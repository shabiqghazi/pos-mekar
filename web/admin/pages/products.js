// Barang: daftar dan form barang (03-layar-admin §3). Versi Preact.
import { useEffect, useRef, useState } from 'preact/hooks';
import { useLeaveGuard } from '../ui.js';
import { Tip } from '../ui.js';
import { html, Button, Icon, Segmented, toast, num, rupiah, PageHead, LinkButton, DataTable, ErrBox, TA, FieldErr, Pager, Card, useDebounced, useLoad, Badge } from '../ui.js';
import { Dialog, MoneyInput } from '../../shared/ui/index.js';
import { api, can, go, urlGet, urlSet, stockText, costText, takeGlobalQ } from '../lib.js';
import { RecipeEditor, recipeRows, recipeReq } from './recipe.js';
import { dateTime } from '../../shared/format.js';

// ---------------- Daftar ----------------
const listState = { q: '', filter: 'active', page: 1 };
const FILTERS = [['active', 'Aktif'], ['needs_price', 'Belum ada harga'], ['recipe_empty', 'Racikan tanpa bahan'], ['inactive', 'Nonaktif'], ['all', 'Semua']];

function KindBadge({ k }) {
  return k === 'recipe' ? html` <${Badge}>RACIKAN<//>` : k === 'coin' ? html` <${Badge}>KOIN<//>` : null;
}

function ProductList() {
  const [q, setQ] = useState(() => { const g = takeGlobalQ(); if (g) { listState.page = 1; return g; } if (TA && urlGet('pq') != null) return urlGet('pq'); return listState.q; });
  const [filter, setFilter] = useState(() => (TA && urlGet('pf')) || listState.filter);
  const [page, setPage] = useState(() => (TA && +urlGet('pp')) || listState.page);
  useEffect(() => { if (TA) urlSet({ pq: q.trim(), pf: filter === 'active' ? '' : filter, pp: page > 1 ? page : '' }); }, [q, filter, page]);
  useEffect(() => () => { if (TA) urlSet({ pq: '', pf: '', pp: '' }); }, []);
  const dq = useDebounced(q.trim());
  Object.assign(listState, { q, filter, page });
  const [st, reload] = useLoad(() => api.get(`/admin/products?q=${encodeURIComponent(dq)}&filter=${filter}&page=${page}&per_page=50`), [dq, filter, page]);
  const r = st.data || { items: [], total: 0 };
  const qRef = useRef();
  useEffect(() => { qRef.current.focus(); }, []);
  const cols = [
    { key: 'barcodes', label: 'Barcode', render: (x) => html`<span class="text-sm text-ink-2">${(x.barcodes || '').split(',')[0] || ''}</span>` },
    { key: 'name', label: 'Nama', render: (x) => html`<b>${x.name}</b>${x.price_mode === 'open' && html` <${Badge} kind="warn">HARGA DIISI<//>`}<${KindBadge} k=${x.kind} />${!!x.recipe_empty && html` <${Badge} kind="err">BELUM ADA BAHAN<//>`}
      <div class="text-sm text-ink-3">${x.code || ''} ${x.category || ''}</div>` },
    { key: 'base_unit', label: 'Satuan', render: (x) => html`${x.base_unit}${x.unit_count > 1 && html` <span class="text-sm text-ink-3">+${x.unit_count - 1} satuan</span>`}` },
    { key: 'base_price', label: 'Harga jual', num: true, render: (x) => (x.needs_price ? html`<${Badge} kind="err">BELUM ADA<//>` : rupiah(x.base_price)) },
    { key: 'member_price', label: 'Harga member', num: true, render: (x) => (x.member_price == null ? '-' : rupiah(x.member_price)) },
    { key: 'stock_qty', label: 'Stok', num: true, render: (x) => (x.kind === 'coin' ? `${num(x.stock_qty)} koin` : x.track_stock ? html`<span class=${x.stock_qty < 0 ? 'font-bold text-danger' : ''}>${num(x.stock_qty)}</span>` : '-') },
    { key: 'active', label: 'Status', render: (x) => (x.active ? html`<${Badge} kind="ok">AKTIF<//>` : html`<${Badge}>NONAKTIF<//>`) },
  ];
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Barang">
      ${can('import.run') && html`<${LinkButton} href="#/import/products" icon="i-file">Impor Excel<//>`}
      ${can('product.edit') && html`<${LinkButton} href="#/products/new" variant="primary">+ Tambah barang<//>`}
    <//>
    <div class="mb-4 flex flex-wrap items-center gap-2">
      <div class="relative max-w-[420px] flex-1"><span class="pointer-events-none absolute left-3 top-0 flex h-ctl items-center text-ink-3"><${Icon} name="i-search" /></span>
        <input ref=${qRef} class="input q pl-[40px]" type="search" placeholder="Cari nama, kode, atau scan barcode" value=${q} onInput=${(e) => { setQ(e.target.value); setPage(1); }} /></div>
      <${Segmented} items=${FILTERS} value=${filter} onChange=${(v) => { setFilter(v); setPage(1); }} />
      ${st.busy && html`<span class="text-sm text-ink-3">Memuat…</span>`}
    </div>
    ${st.err && (TA ? html`<${ErrBox} msg=${st.err} onRetry=${reload} />` : html`<div class="msg msg-err mb-4">${st.err}</div>`)}
    ${TA && (q || filter !== 'active') && html`<div class="-mt-2 mb-3 text-right"><button type="button" class="btn btn-sm" id="clrf" onClick=${() => { setQ(''); setFilter('active'); setPage(1); }}>Hapus filter</button></div>`}
    <div id="t"><${DataTable} cols=${cols} rows=${r.items} onRow=${(x) => go('#/products/' + x.id)} actions=${(x) => [can('product.edit') ? ['Ubah', () => go('#/products/' + x.id)] : ['Lihat', () => go('#/products/' + x.id)], ['Lihat stok', () => go('#/stock/' + x.id)]]}
      empty=${st.busy ? 'Memuat…' : TA && (q || filter !== 'active') ? html`<b class="block text-ink">Tidak ada hasil untuk filter ini</b>` : TA ? html`<b class="block text-ink">Belum ada barang</b>Tambah barang pertama atau impor dari Excel.` : 'Tidak ada barang.'} /></div>
    <${Pager} total=${r.total} page=${page} per=${50} onPage=${setPage} />
  </div>`;
}

// ---------------- Form ----------------
const KINDS = [['goods', 'Barang', 'Dijual dan punya stok.'], ['recipe', 'Racikan', 'Dibuat dari bahan, mis. kopi seduh; tanpa stok.'], ['coin', 'Koin permainan', 'Koin mesin; penjualan tidak mengurangi stok, tanpa harga beli.']];

function newProduct() {
  return { name: '', code: '', kind: 'goods', price_mode: 'fixed', ref_cost_c: 0, min_stock: null, active: 1, vat_taxable: 1, base_unit: 'pcs', units: [{ name: 'pcs', factor: 1, price: 0, member_price: null, barcodes: [], wholesale: [] }] };
}

function CategoryDialog({ onDone, onClose }) {
  const ref = useRef();
  const [err, setErr] = useState('');
  const save = async () => {
    const name = ref.current.value.trim();
    if (!name) { setErr('Nama kategori wajib diisi'); return; }
    try { const c = await api.post('/admin/categories', { name }); onDone({ id: c.id, name }); } catch (e) { setErr(e.message); }
  };
  return html`<${Dialog} title="Kategori baru" width=${420} onClose=${onClose}
    actions=${html`<${Button} onClick=${onClose}>Batal<//><${Button} variant="primary" data-primary onClick=${save}>Simpan<//>`}>
    <label class="field"><span>Nama kategori</span><input ref=${ref} name="catname" class="input" /></label>
    ${err && html`<div class="msg msg-err">${err}</div>`}<//>`;
}

function PickUnitDialog({ units, onPick, onClose }) {
  return html`<${Dialog} title="Harga grosir untuk satuan" width=${420} onClose=${onClose}>
    ${units.map((u, i) => html`<${Button} class="w-full justify-start" data-i=${i} onClick=${() => onPick(i)}>${u.name || '(tanpa nama)'}<//>`)}<//>`;
}

function ProductForm({ id }) {
  const [st] = useLoad(async () => {
    const [p, cats] = await Promise.all([id ? api.get('/admin/products/' + id) : Promise.resolve(newProduct()), api.get('/admin/categories')]);
    return { p, cats };
  }, [id]);
  if (st.err) return html`<div class="msg msg-err">${st.err}</div>`;
  if (!st.data) return html`<div class="py-12 text-center text-ink-3">Memuat…</div>`;
  return html`<${ProductEditor} id=${id} p=${st.data.p} cats0=${st.data.cats} />`;
}

function ProductEditor({ id, p, cats0 }) {
  useLeaveGuard();
  const editable = can('product.edit');
  const priceOK = can('price.edit');
  const [cats, setCats] = useState(cats0);
  const [f, setF] = useState(() => ({
    kind: p.kind || 'goods', name: p.name, code: p.code || '', category_id: p.category_id ? String(p.category_id) : '',
    price_mode: p.price_mode || 'fixed', ref_cost: p.ref_cost_c ? String(p.ref_cost_c / 100).replace('.', ',') : '',
    min_stock: p.min_stock == null ? null : p.min_stock, vat_taxable: !(p.vat_taxable === 0 || p.vat_taxable === false), active: p.active ? '1' : '0',
  }));
  const [units, setUnits] = useState(() => p.units.map((u) => ({ id: u.id || 0, name: u.name, factor: u.factor, price: u.price || null, member_price: u.member_price, barcodes: (u.barcodes || []).join(', '), wholesale: (u.wholesale || []).map((w) => ({ min_qty: w.min_qty, price: w.price })) })));
  const [dlg, setDlg] = useState(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const [fe, setFe] = useState({});
  const setE = (k, m) => setFe((o) => { const n = { ...o }; if (m) n[k] = m; else delete n[k]; return n; });
  const [recipe, setRecipe] = useState(() => recipeRows(p.recipe));
  const nameRef = useRef();
  useEffect(() => { if (!id && nameRef.current) nameRef.current.focus(); }, []);

  const set = (k, v) => setF((o) => ({ ...o, [k]: v }));
  const open = f.kind === 'goods' && f.price_mode === 'open';
  const base = units.find((u) => +u.factor === 1);
  const setUnit = (i, k, v) => {
    setUnits((us) => us.map((u, j) => (j === i ? { ...u, [k]: v } : u)));
  };
  const setW = (i, j, k, v) => setUnits((us) => us.map((u, a) => (a === i ? { ...u, wholesale: u.wholesale.map((w, b) => (b === j ? { ...w, [k]: v } : w)) } : u)));
  const addW = (i) => { setUnits((us) => us.map((u, a) => (a === i ? { ...u, wholesale: u.wholesale.concat([{ min_qty: null, price: null }]) } : u))); setDlg(null); };
  const delW = (i, j) => setUnits((us) => us.map((u, a) => (a === i ? { ...u, wholesale: u.wholesale.filter((_, b) => b !== j) } : u)));

  const checkBarcodes = async (v, idx) => {
    setE('bc' + idx, '');
    for (const code of v.split(',').map((x) => x.trim()).filter(Boolean)) {
      try {
        const r = await api.get(`/admin/barcodes/check?code=${encodeURIComponent(code)}&product_id=${id}`);
        if (!r.free) { if (TA) setE('bc' + idx, `Barcode ${code} sudah dipakai ${r.used_by}`); else toast(`Barcode ${code} sudah dipakai ${r.used_by}`, 'err'); return; }
      } catch (e) { /* abaikan */ }
    }
  };

  const save = async () => {
    const ne = {};
    if (!f.name.trim()) ne.name = 'Nama barang wajib diisi';
    units.forEach((u, i) => { if (!String(u.name).trim()) ne['un' + i] = 'Nama satuan wajib diisi'; });
    Object.keys(fe).forEach((k) => { if (k.startsWith('bc') && fe[k]) ne[k] = fe[k]; });
    if (Object.keys(ne).length) {
      setFe(ne); setErr(`${Object.keys(ne).length} isian perlu diperbaiki`);
      setTimeout(() => { const el = document.querySelector('[data-invalid="1"]'); if (el) { el.focus(); el.scrollIntoView({ block: 'center' }); } }, 30);
      return;
    }
    const req = {
      name: f.name.trim(), code: f.code.trim(), kind: f.kind,
      category_id: f.category_id ? +f.category_id : null, price_mode: f.kind === 'goods' ? f.price_mode : 'fixed',
      ref_cost: parseFloat(String(f.ref_cost || '0').replace(/\./g, '').replace(',', '.')) || 0,
      min_stock: f.min_stock, active: f.active === '1',
      vat_taxable: priceOK ? f.vat_taxable : undefined,
      units: units.map((u) => ({ id: u.id, name: String(u.name).trim(), factor: +u.factor || 0, price: u.price || 0, member_price: open ? null : u.member_price,
        barcodes: String(u.barcodes).split(',').map((x) => x.trim()).filter(Boolean), wholesale: open ? [] : u.wholesale.filter((w) => w.min_qty > 0).map((w) => ({ min_qty: w.min_qty, price: w.price || 0 })) })),
    };
    if (f.kind === 'recipe') {
      req.recipe = recipeReq(recipe);
      if (!req.recipe.length) { toast('Racikan wajib punya minimal satu bahan', 'err'); return; }
    }
    setBusy(true); setErr('');
    try {
      const r = id ? await api.put('/admin/products/' + id, req) : await api.post('/admin/products', req);
      toast('Barang disimpan', 'ok');
      go('#/products/' + (r.id || id));
    } catch (e) { setErr(e.message); toast(e.message, 'err'); if (e.fields && e.fields.name) setE('name', e.fields.name); }
    setBusy(false);
  };

  const wRows = [];
  units.forEach((u, i) => u.wholesale.forEach((w, j) => wRows.push(html`<tr>
    <td>${u.name}</td>
    <td><${MoneyInput} class="h-ctl-sm" data-u=${i} data-w=${j} data-k="min_qty" placeholder="0" value=${w.min_qty} onValue=${(v) => setW(i, j, 'min_qty', v)} disabled=${!priceOK} /></td>
    <td><${MoneyInput} class="h-ctl-sm" data-u=${i} data-w=${j} data-k="price" value=${w.price} onValue=${(v) => setW(i, j, 'price', v)} disabled=${!priceOK} /></td>
    <td class="w-12">${priceOK && html`<button type="button" class="btn btn-sm btn-ghost" data-wdel=${i + ':' + j} title="Hapus" onClick=${() => delW(i, j)}><${Icon} name="i-x" /></button>`}</td></tr>`)));

  const per = units.filter((u) => +u.factor > 1 && u.price).map((u) => html`<span>Harga per ${base ? base.name : 'satuan'} jika beli ${u.name}: <b>${rupiah(Math.round(u.price / u.factor))}</b></span>`);

  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title=${id ? p.name : 'Tambah barang'} sub=${id ? p.code || '' : ''}>
      <${LinkButton} href="#/products" size="sm">← Kembali<//><//>
    <fieldset disabled=${!editable} class=${'m-0 min-w-0 border-0 p-0' + (TA ? ' pb-4' : '')}>
    <div class="grid items-start gap-4 xl:grid-cols-[1fr_340px]">
      <div class="grid gap-4">
        <${Card} title="Jenis barang">
          <div class="kinds grid grid-cols-3 gap-2">${KINDS.map(([k, l, d]) => html`<div class="relative"><button type="button" data-kind=${k} disabled=${!!p.kind_locked && k !== f.kind}
            class=${'btn kind w-full h-auto rounded-lg min-h-[72px] flex-col items-start justify-center gap-1 whitespace-normal py-3 text-left ' + (k === f.kind ? 'on border-2 border-primary bg-primary-soft text-primary-ink' : '')}
            onClick=${() => { set('kind', k); if (k !== 'goods') set('price_mode', 'fixed'); }}><b>${l}</b></button><span class="absolute right-2 top-2"><${Tip} text=${d} label=${'Jenis ' + l} /></span></div>`)}</div>
          ${!!p.kind_locked && html`<div class="text-sm text-ink-3">Jenis barang tidak bisa diubah karena sudah ada transaksi.</div>`}
        <//>
        <${Card} title="A. Data barang">
          <div class="grid gap-4 md:grid-cols-2">
            <label class="field"><span>Nama barang</span><input ref=${nameRef} name="name" class=${'input' + (fe.name ? ' is-invalid' : '')} data-invalid=${fe.name ? 1 : null} value=${f.name} onInput=${(e) => { set('name', e.target.value); if (fe.name) setE('name', ''); }} onBlur=${(e) => setE('name', e.target.value.trim() ? '' : 'Nama barang wajib diisi')} /><${FieldErr} msg=${fe.name} /></label>
            <label class="field"><span>Kode barang (boleh kosong)</span><input name="code" class="input" value=${f.code} onInput=${(e) => set('code', e.target.value)} /></label>
            <label class="field"><span>Kategori</span><select name="category_id" class="input" value=${f.category_id}
              onChange=${(e) => { if (e.target.value === 'new') { e.target.value = f.category_id; setDlg({ t: 'cat' }); } else set('category_id', e.target.value); }}>
              <option value="">(tanpa kategori)</option>${cats.map((c) => html`<option value=${String(c.id)}>${c.name}</option>`)}<option value="new">+ Kategori baru…</option></select></label>
            ${f.kind === 'goods' && html`<label class="field"><span>Cara harga</span><select name="price_mode" class="input" value=${f.price_mode} onChange=${(e) => set('price_mode', e.target.value)}>
              <option value="fixed">Harga tetap</option><option value="open">Harga diisi kasir (timbang/ikat)</option></select></label>`}
          </div>
          ${open && html`<div class="msg msg-info" id="openinfo">Kasir mengetik total harga atau berat; yang lain dihitung dari harga jual per satuan di bawah (wajib diisi, mis. Rp25.000 per kg). Untuk barang timbang pakai satuan terkecil <b>g</b> dan satuan jual <b>kg</b> isi 1000. Tidak ikut promo dan harga member.</div>`}
          <div class="grid gap-4 md:grid-cols-3">
            ${f.kind === 'goods' && html`<label class="field"><span>Harga beli acuan per satuan terkecil <${Tip} text="Dipakai jika barang terjual sebelum pernah dibeli." label="Harga beli acuan" /></span><input name="ref_cost" class="input money" inputmode="decimal" placeholder="Rp 0" value=${f.ref_cost} onInput=${(e) => set('ref_cost', e.target.value)} /></label>
              <label class="field"><span>Batas stok menipis</span><${MoneyInput} name="min_stock" placeholder="Tanpa peringatan" value=${f.min_stock} onValue=${(v) => set('min_stock', v)} /></label>`}
            <label class="field"><span>Status</span><select name="active" class="input" value=${f.active} onChange=${(e) => set('active', e.target.value)}><option value="1">Aktif dijual</option><option value="0">Nonaktif</option></select></label>
          </div>
          <label class="flex items-center gap-2"><input type="checkbox" name="vat_taxable" class="h-5 w-5 accent-primary" checked=${f.vat_taxable} disabled=${!priceOK} onChange=${(e) => set('vat_taxable', e.target.checked)} />
            <span class="font-semibold">Kena PPN penjualan</span>${!priceOK && html`<span class="text-sm text-ink-3">· hanya Admin/Supervisi yang bisa mengubah</span>`}</label>
        <//>
        <${Card} title="B. Satuan jual dan harga" tip="Satuan terkecil = satuan dengan isi 1 (mis. pcs). Satuan lebih besar (dus) diisi jumlah pcs di dalamnya. Scan barcode langsung ke kolom barcode.">
          ${!priceOK && html`<div class="msg msg-warn">Harga hanya bisa diubah Admin atau Supervisi.</div>`}
          <div class="overflow-auto"><table class="tbl"><thead><tr><th>Satuan</th><th style="width:110px">Isi (satuan terkecil)</th><th>Barcode (pisah koma)</th><th style="width:140px" class="text-right">Harga jual</th><th style="width:140px" class="text-right">Harga member</th><th class="w-12"></th></tr></thead>
            <tbody id="ub">${units.map((u, i) => html`<tr data-i=${i}>
              <td><input data-k="name" class=${'input h-ctl-sm' + (fe['un' + i] ? ' is-invalid' : '')} data-invalid=${fe['un' + i] ? 1 : null} value=${u.name} onInput=${(e) => { setUnit(i, 'name', e.target.value); if (fe['un' + i]) setE('un' + i, ''); }} onBlur=${(e) => setE('un' + i, e.target.value.trim() ? '' : 'Nama satuan wajib diisi')} /><${FieldErr} msg=${fe['un' + i]} /></td>
              <td><input data-k="factor" class="input money h-ctl-sm" inputmode="numeric" value=${u.factor} onInput=${(e) => setUnit(i, 'factor', e.target.value.replace(/\D/g, ''))} /></td>
              <td><input data-k="barcodes" class="input h-ctl-sm" value=${u.barcodes} onInput=${(e) => setUnit(i, 'barcodes', e.target.value)} onChange=${(e) => checkBarcodes(e.target.value, i)} /><${FieldErr} msg=${fe['bc' + i]} /></td>
              <td><${MoneyInput} class="h-ctl-sm" data-k="price" value=${u.price} onValue=${(v) => setUnit(i, 'price', v)} disabled=${!priceOK} /></td>
              <td><${MoneyInput} class="h-ctl-sm" data-k="member_price" placeholder="-" value=${u.member_price} onValue=${(v) => setUnit(i, 'member_price', v)} disabled=${!priceOK || open} /></td>
              <td>${units.length > 1 && html`<button type="button" class="btn btn-sm btn-ghost" data-del=${i} title="Hapus satuan" onClick=${() => setUnits((us) => us.filter((_, j) => j !== i))}><${Icon} name="i-x" /></button>`}</td></tr>`)}</tbody></table></div>
          <div><${Button} size="sm" id="addu" onClick=${() => { setUnits((us) => us.concat([{ id: 0, name: '', factor: '', price: null, member_price: null, barcodes: '', wholesale: [] }])); setTimeout(() => { const r = document.querySelectorAll('#ub tr'); r[r.length - 1].querySelector('input').focus(); }, 0); }}>+ Tambah satuan<//></div>
          ${per.length > 0 && html`<div id="uinfo" class="flex flex-wrap gap-x-4 text-sm text-ink-2">${per}</div>`}
        <//>
        ${!open && html`<${Card} title="C. Harga grosir (opsional)" tip="Grosir = lebih murah karena beli banyak. Berbeda dengan satuan dus di atas.">
          <table class="tbl"><thead><tr><th>Satuan</th><th class="text-right">Mulai jumlah</th><th class="text-right">Harga per satuan</th><th class="w-12"></th></tr></thead>
            <tbody id="wb">${wRows.length ? wRows : html`<tr><td colspan="4" class="text-sm text-ink-3">Belum ada harga grosir.</td></tr>`}</tbody></table>
          <div><${Button} size="sm" id="addw" disabled=${!priceOK} onClick=${() => (units.length === 1 ? addW(0) : setDlg({ t: 'w' }))}>+ Tambah harga grosir<//></div>
        <//>`}
        ${f.kind === 'recipe' && html`<${RecipeEditor} items=${recipe} onChange=${setRecipe} readonly=${!editable} selfId=${id} price=${base ? base.price || 0 : 0} />`}
      </div>
      <div class="grid gap-4">
        ${id ? html`<${Card} title="Stok">
            <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2"><dt class="text-ink-3">Stok</dt><dd class="font-semibold">${p.kind === 'recipe' ? 'tanpa stok (bahan berkurang saat terjual)' : p.kind === 'coin' ? num(p.stock_qty) + ' koin' : p.track_stock ? stockText(p.stock_qty, p.base_unit) : 'tidak dilacak'}</dd>
              <dt class="text-ink-3">Harga beli terakhir</dt><dd class="font-semibold">${costText(p.last_cost_c)} / ${p.base_unit}</dd>
              ${p.pending_qty ? html`<dt class="text-ink-3">Terjual saat stok kosong</dt><dd class="font-semibold">${num(p.pending_qty)} (HPP menunggu barang datang)</dd>` : ''}</dl>
            <a href=${'#/stock/' + p.id} class="text-sm font-semibold text-primary">Lihat riwayat stok →</a><//>
          <${Card} title="Riwayat perubahan harga"><${PriceHistory} list=${p.price_history || []} /><//>`
        : null}
      </div>
    </div>
    </fieldset>
    ${err && !TA && html`<div class="msg msg-err mt-4">${err}</div>`}
    <div class=${'mt-4 flex items-center gap-2 ' + (TA ? 'sticky z-10 -mx-8 -mb-8 border-t border-line bg-canvas px-8 py-3' : '')} style=${TA ? 'bottom:-2rem' : null}>${editable && html`<${Button} variant="primary" id="save" class="min-w-[160px]" disabled=${busy} onClick=${save}>${busy ? 'Menyimpan…' : 'Simpan barang'}<//>`}<${LinkButton} href="#/products">Batal<//>${TA && err && html`<span class="ml-2 font-semibold text-danger">${err}</span>`}</div>
    ${dlg && dlg.t === 'cat' && html`<${CategoryDialog} onClose=${() => setDlg(null)} onDone=${(c) => { setCats(cats.concat([c])); set('category_id', String(c.id)); setDlg(null); }} />`}
    ${dlg && dlg.t === 'w' && html`<${PickUnitDialog} units=${units} onClose=${() => setDlg(null)} onPick=${addW} />`}
  </div>`;
}

function PriceHistory({ list }) {
  if (!list.length) return html`<span class="text-sm text-ink-3">Belum ada perubahan harga.</span>`;
  const val = (v) => (Array.isArray(v) ? v.map((w) => `${num(w.min_qty)}+ @${rupiah(w.price)}`).join(', ') || '-' : v == null ? '-' : typeof v === 'number' ? rupiah(v) : String(v));
  return html`<div id="ph" class="grid text-sm">${list.map((h) => {
    let d = {}; try { d = JSON.parse(h.data || '{}'); } catch (e) { /* abaikan */ }
    return html`<div class="border-b border-line py-2 last:border-0"><span class="text-ink-3">${dateTime(h.at)} · ${h.user || ''}</span><br /><b>${d.unit || ''} ${d.field || 'harga'}</b>: ${val(d.old)} → ${val(d.new)}</div>`;
  })}</div>`;
}

// Halaman Barang: #/products, #/products/new, #/products/:id, #/products/recipe-empty
export function ProductsPage({ args }) {
  if (args[0] === 'recipe-empty') { listState.filter = 'recipe_empty'; listState.page = 1; return html`<${ProductList} />`; }
  if (args[0]) return html`<${ProductForm} id=${args[0] === 'new' ? 0 : +args[0]} key=${args[0]} />`;
  return html`<${ProductList} />`;
}
