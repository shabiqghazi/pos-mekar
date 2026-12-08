// Promo & paket: daftar, form promo (potongan / beli X gratis Y), form paket bundle (03-layar-admin §4). Versi Preact.
import { useState } from 'preact/hooks';
import { useLeaveGuard } from '../ui.js';
import { html, Button, Icon, toast, num, rupiah, PageHead, LinkButton, BackLink, DataTable, Card, useLoad, Badge, ProductPicker, MoneyInput, Check, chooseUnit, failMsg, FieldErr } from '../ui.js';
import { api, go } from '../lib.js';
import { confirmBox } from '../../shared/ui/index.js';
import { dateShort } from '../../shared/format.js';

const STATUS = { running: ['ok', 'BERJALAN'], soon: ['promo', 'AKAN DATANG'], done: ['muted', 'SELESAI'], off: ['muted', 'NONAKTIF'] };
const TYPE = { period: 'Potongan harga', bxgy: 'Beli X gratis Y', bundle: 'Paket' };
const day = (s) => (s || '').slice(0, 10);
const Old = ({ v }) => html` <s class="text-sm text-ink-3">${rupiah(v)}</s>`;

function PromoList() {
  const [st] = useLoad(async () => {
    const [pr, bd] = await Promise.all([api.get('/admin/promotions'), api.get('/admin/bundles')]);
    const order = { running: 0, soon: 1, done: 2, off: 3 };
    return pr.filter((x) => x.type !== 'wholesale').map((x) => ({ ...x, k: 'p' }))
      .concat(bd.map((b) => ({ ...b, k: 'b', type: 'bundle' })))
      .sort((a, b) => order[a.status] - order[b.status]);
  }, []);
  const cols = [
    { key: 'status', label: 'Status', render: (x) => { const s = STATUS[x.status]; return s ? html`<${Badge} kind=${s[0]}>${s[1]}<//>` : ''; } },
    { key: 'name', label: 'Nama', render: (x) => html`<b>${x.name}</b>${!!x.overlap && html` <span title="Barang ini juga ada di promo lain. Kasir otomatis memakai harga termurah."><${Badge} kind="warn">ADA PROMO LAIN<//></span>`}` },
    { key: 'type', label: 'Jenis', render: (x) => TYPE[x.type] || x.type },
    { key: 'product', label: 'Barang', render: (x) => (x.k === 'b' ? `${num(x.item_count)} barang${x.codes ? ' · ' + x.codes : ''}` : html`${x.product} <span class="text-sm text-ink-3">${x.unit_name}</span>`) },
    { key: 'deal', label: 'Promo', nowrap: 1, render: (x) => (x.k === 'b' ? html`${rupiah(x.price)}<${Old} v=${x.normal_price} />` : x.type === 'bxgy' ? `Beli ${x.buy_qty} gratis ${x.free_qty}`
      : x.promo_price != null ? html`${rupiah(x.promo_price)}<${Old} v=${x.normal_price} />` : `− ${rupiah(x.discount_amount)}`) },
    { key: 'period', label: 'Periode', nowrap: 1, render: (x) => (x.starts_at || x.ends_at ? `${x.starts_at ? dateShort(x.starts_at) : '…'} – ${x.ends_at ? dateShort(x.ends_at) : '…'}` : 'tanpa batas') },
  ];
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Promo & paket" tip="Grosir dan harga member diatur di form Barang; diskon belanja member di halaman Member.">
      <${LinkButton} href="#/promos/new" variant="primary">+ Promo baru<//><//>
    ${st.err ? html`<div class="msg msg-err">${st.err}</div>` : st.data ? html`<${DataTable} id="t" cols=${cols} rows=${st.data} empty="Belum ada promo." onRow=${(x) => go(`#/promos/${x.k}/${x.id}`)} actions=${(x) => [['Ubah', () => go(`#/promos/${x.k}/${x.id}`)]]} />` : null}
  </div>`;
}

function TypeChooser() {
  const T = [['period', 'Potongan harga', 'Contoh: Sabun Rp6.000 jadi Rp4.000 selama Desember.', 'i-tag'],
    ['bxgy', 'Beli X gratis Y', 'Contoh: beli 2 gratis 1. Scan 3, bayar 2.', 'i-cart'],
    ['bundle', 'Paket bundle', 'Contoh: 2 Indomie + 1 Teh = Rp9.500. Kasir otomatis memasang paket.', 'i-box']];
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Promo baru" sub="Pilih jenis promo"><${BackLink} href="#/promos" /><//>
    <div class="grid gap-4 md:grid-cols-3">${T.map(([t, title, sub, ic]) => html`<button type="button" data-t=${t} onClick=${() => go(t === 'bundle' ? '#/promos/b/0' : '#/promos/new/' + t)}
      class="card grid gap-2 text-left transition-transform duration-fast hover:-translate-y-px hover:border-primary hover:shadow-2">
      <span class="flex h-10 w-10 items-center justify-center rounded-lg bg-primary-soft text-primary"><${Icon} name=${ic} /></span>
      <b class="text-lg">${title}</b><span class="text-sm text-ink-3">${sub}</span></button>`)}</div></div>`;
}

const Dates = ({ f, set }) => html`<div class="grid gap-4 sm:grid-cols-2">
  <label class="field"><span>Mulai (boleh kosong)</span><input type="date" name="starts_at" class="input" value=${f.starts_at} onChange=${(e) => set({ starts_at: e.target.value })} /></label>
  <label class="field"><span>Sampai (boleh kosong)</span><input type="date" name="ends_at" class="input" value=${f.ends_at} onChange=${(e) => set({ ends_at: e.target.value })} onInput=${(e) => set({ ends_at: e.target.value })} /></label></div>`;

function PromoForm({ type, id }) {
  const [st] = useLoad(async () => {
    if (!id) return null;
    const pr = (await api.get('/admin/promotions')).find((x) => x.id === id);
    if (!pr) throw new Error('Promo tidak ditemukan');
    return pr;
  }, [id]);
  if (st.err) return html`<div class="msg msg-err">${st.err}</div>`;
  if (id && !st.data) return null;
  return html`<${PromoEditor} pr=${st.data} type=${st.data ? st.data.type : type} key=${id} />`;
}

function PromoEditor({ pr, type }) {
  useLeaveGuard();
  const id = pr ? pr.id : 0;
  const [f, setF] = useState(() => ({ name: pr ? pr.name : '', starts_at: day(pr && pr.starts_at), ends_at: day(pr && pr.ends_at), active: pr ? !!pr.active : true,
    promo_price: pr ? pr.promo_price : null, discount_amount: pr ? pr.discount_amount : null, buy_qty: pr ? pr.buy_qty : 2, free_qty: pr ? pr.free_qty : 1 }));
  const [unit, setUnit] = useState(pr ? { id: pr.unit_id, name: pr.unit_name, price: pr.normal_price, product: pr.product, cost: pr.unit_cost || 0 } : null);
  const [err, setErr] = useState({});
  const [busy, setBusy] = useState(false);
  const set = (p) => setF((x) => ({ ...x, ...p }));
  const pick = async (p, uid) => {
    const u = await chooseUnit(p, uid); if (!u) return;
    setUnit({ id: u.id, name: u.name, price: u.price, product: p.name, cost: Math.round((p.last_cost_c != null ? p.last_cost_c : p.ref_cost_c || 0) * (u.factor || 1) / 100) });
    setF((x) => (x.name ? x : { ...x, name: 'Promo ' + p.name }));
  };
  let sum = 'Pilih barang dulu.';
  if (unit && type === 'period') {
    const np = f.promo_price != null ? f.promo_price : f.discount_amount != null ? unit.price - f.discount_amount : null;
    sum = np != null && np >= unit.price ? 'Harga promo harus lebih murah dari harga normal.' : np != null ? html`Harga di kasir <b>${rupiah(np)}</b><${Old} v=${unit.price} />, dengan lencana PROMO. Pembeli hemat <b class="text-primary">${rupiah(unit.price - np)}</b>.` : 'Isi harga promo atau potongan.';
  } else if (unit) sum = html`Scan <b>${num((f.buy_qty || 0) + (f.free_qty || 0))} ${unit.name}</b> → bayar ${num(f.buy_qty || 0)}, gratis ${num(f.free_qty || 0)}.`;
  // Perkiraan rugi: harga jual per satuan dibanding harga beli terakhir (belum memperhitungkan PPN).
  const loss = () => {
    if (!unit || !unit.cost) return null;
    if (type === 'period') {
      const np = f.promo_price != null ? f.promo_price : f.discount_amount != null ? unit.price - f.discount_amount : null;
      return np != null && np < unit.cost ? { sell: np, cost: unit.cost, per: 1 } : null;
    }
    const n = (f.buy_qty || 0) + (f.free_qty || 0);
    return n > 0 && (f.buy_qty || 0) * unit.price < n * unit.cost ? { sell: (f.buy_qty || 0) * unit.price, cost: n * unit.cost, per: n } : null;
  };
  const ls = loss();
  const save = async () => {
    if (!unit) { toast('Pilih barang dulu', 'err'); return; }
    if (ls && !(await confirmBox('Promo ini merugi', html`<div>Dengan promo ini, tiap ${ls.per > 1 ? 'paket ' + num(ls.per) + ' ' + unit.name : unit.name} terjual seharga <b>${rupiah(ls.sell)}</b>, padahal harga belinya <b>${rupiah(ls.cost)}</b>. Toko rugi sekitar <b>${rupiah(ls.cost - ls.sell)}</b> (${Math.round((ls.cost - ls.sell) * 100 / ls.cost)}%) setiap kali. Harga beli memakai pembelian terakhir, belum menghitung PPN.</div>`, 'TETAP SIMPAN'))) return;
    const req = { type, name: f.name.trim(), unit_id: unit.id, starts_at: f.starts_at, ends_at: f.ends_at, active: f.active };
    if (type === 'period') { req.promo_price = f.promo_price; req.discount_amount = f.promo_price == null ? f.discount_amount : null; } else { req.buy_qty = f.buy_qty || 0; req.free_qty = f.free_qty || 0; }
    setBusy(true);
    try { if (id) await api.put('/admin/promotions/' + id, req); else await api.post('/admin/promotions', req); toast('Promo disimpan', 'ok'); go('#/promos'); } catch (e) { setErr(failMsg(e)); setBusy(false); }
  };
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title=${(id ? 'Ubah ' : '') + TYPE[type]}><${BackLink} href="#/promos" /><//>
    <div class="grid items-start gap-4 lg:grid-cols-[1fr_360px]">
      <section class="card grid gap-4">
        <label class="field"><span>Nama promo</span><input name="name" class="input" value=${f.name} onInput=${(e) => set({ name: e.target.value })} /><${FieldErr} msg=${err.name} /></label>
        ${id ? html`<div class="field"><span>Barang</span><div class="msg msg-ok" id="pu">${unit.product} · ${unit.name} · harga normal ${rupiah(unit.price)}</div></div>`
          : html`<label class="field"><span>Barang (cari nama atau scan barcode)</span><${ProductPicker} onPick=${pick} /></label>
            ${unit && html`<div class="msg msg-ok" id="pu">${unit.product} · ${unit.name} · harga normal ${rupiah(unit.price)}</div>`}`}
        ${type === 'period' ? html`<div class="grid gap-4 sm:grid-cols-2">
            <label class="field"><span>Harga promo</span><${MoneyInput} name="promo_price" value=${f.promo_price} onValue=${(v) => set({ promo_price: v })} /><${FieldErr} msg=${err.promo_price} /></label>
            <label class="field"><span>atau potongan (Rp)</span><${MoneyInput} name="discount_amount" value=${f.discount_amount} onValue=${(v) => set({ discount_amount: v })} /></label></div>`
          : html`<div class="grid gap-4 sm:grid-cols-2">
            <label class="field"><span>Beli</span><${MoneyInput} name="buy_qty" placeholder="0" value=${f.buy_qty} onValue=${(v) => set({ buy_qty: v })} /></label>
            <label class="field"><span>Gratis</span><${MoneyInput} name="free_qty" placeholder="0" value=${f.free_qty} onValue=${(v) => set({ free_qty: v })} /></label></div>`}
        <${Dates} f=${f} set=${set} />
        <${Check} name="active" checked=${f.active} onChange=${(v) => set({ active: v })}>Aktif<//>
        ${!!(pr && pr.overlap) && html`<div class="msg msg-warn">Barang ini juga ada di promo lain. Kasir otomatis memakai harga termurah.</div>`}
      </section>
      <${Card} title="Ringkasan"><div id="sum" class="leading-relaxed">${sum}</div>${ls && html`<div class="msg msg-warn mt-3" id="loss">Promo ini merugi: harga jual ${rupiah(ls.sell)} di bawah harga beli ${rupiah(ls.cost)}${ls.per > 1 ? ' (per ' + num(ls.per) + ' ' + unit.name + ')' : ''}.</div>`}<//>
    </div>
    <div class="mt-4 flex gap-2"><${Button} variant="primary" id="save" disabled=${busy} onClick=${save}>Simpan<//><${LinkButton} href="#/promos">Batal<//></div>
  </div>`;
}

function BundleForm({ id }) {
  const [st] = useLoad(() => (id ? api.get('/admin/bundles/' + id) : Promise.resolve({ name: '', price: null, codes: [], items: [], starts_at: '', ends_at: '', active: 1 })), [id]);
  if (st.err) return html`<div class="msg msg-err">${st.err}</div>`;
  if (!st.data) return null;
  return html`<${BundleEditor} b=${st.data} id=${id} key=${id} />`;
}

function BundleEditor({ b, id }) {
  useLeaveGuard();
  const [f, setF] = useState(() => ({ name: b.name, codes: (b.codes || []).join(', '), price: b.price || null, starts_at: day(b.starts_at), ends_at: day(b.ends_at), active: !!b.active }));
  const [items, setItems] = useState(() => b.items.map((x) => ({ ...x })));
  const [err, setErr] = useState({});
  const [busy, setBusy] = useState(false);
  const set = (p) => setF((x) => ({ ...x, ...p }));
  const pick = async (p, uid) => {
    const u = await chooseUnit(p, uid); if (!u) return;
    setItems((xs) => (xs.some((x) => x.unit_id === u.id) ? xs.map((x) => (x.unit_id === u.id ? { ...x, qty: x.qty + 1 } : x)) : xs.concat([{ unit_id: u.id, qty: 1, name: p.name, unit_name: u.name, price: u.price, unit_cost: Math.round((p.last_cost_c != null ? p.last_cost_c : p.ref_cost_c || 0) * (u.factor || 1) / 100) }])));
  };
  const normal = items.reduce((a, x) => a + x.price * (x.qty || 0), 0);
  const price = f.price || 0;
  const cost = items.reduce((a, x) => a + (x.unit_cost || 0) * (x.qty || 0), 0);
  const bLoss = cost > 0 && price > 0 && price < cost;
  const save = async () => {
    if (bLoss && !(await confirmBox('Paket ini merugi', html`<div>Harga paket <b>${rupiah(price)}</b>, padahal modal isi paket <b>${rupiah(cost)}</b> (jumlah isi × harga beli terakhir). Toko rugi sekitar <b>${rupiah(cost - price)}</b> (${Math.round((cost - price) * 100 / cost)}%) setiap paket terjual. Belum menghitung PPN.</div>`, 'TETAP SIMPAN'))) return;
    const req = { name: f.name.trim(), price, codes: f.codes.split(',').map((x) => x.trim()).filter(Boolean), items: items.map((x) => ({ unit_id: x.unit_id, qty: x.qty || 0 })),
      starts_at: f.starts_at, ends_at: f.ends_at, active: f.active };
    setBusy(true);
    try { if (id) await api.put('/admin/bundles/' + id, req); else await api.post('/admin/bundles', req); toast('Paket disimpan', 'ok'); go('#/promos'); } catch (e) { setErr(failMsg(e)); setBusy(false); }
  };
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title=${id ? 'Ubah paket' : 'Paket bundle baru'}><${BackLink} href="#/promos" /><//>
    <div class="grid items-start gap-4 lg:grid-cols-[1fr_360px]">
      <section class="card grid gap-4">
        <div class="grid gap-4 sm:grid-cols-2">
          <label class="field"><span>Nama paket</span><input name="name" class="input" value=${f.name} onInput=${(e) => set({ name: e.target.value })} /><${FieldErr} msg=${err.name} /></label>
          <label class="field"><span>Kode/barcode paket (pisah koma)</span><input name="codes" class="input" value=${f.codes} onInput=${(e) => set({ codes: e.target.value })} /></label></div>
        <label class="field"><span>Isi paket: cari atau scan barang</span><${ProductPicker} onPick=${pick} /></label>
        <div class="overflow-auto rounded-lg border border-line"><table class="tbl"><thead class="bg-canvas/60"><tr><th>Barang</th><th style="width:120px" class="text-right">Jumlah</th><th class="text-right">Harga normal</th><th class="w-12"></th></tr></thead>
          <tbody id="ib">${items.length ? items.map((x, i) => html`<tr key=${x.unit_id}><td>${x.name} <span class="text-sm text-ink-3">${x.unit_name}</span></td>
            <td><${MoneyInput} class="h-ctl-sm" data-i=${i} placeholder="0" value=${x.qty} onValue=${(v) => setItems((xs) => xs.map((y, j) => (j === i ? { ...y, qty: v || 0 } : y)))} /></td>
            <td class="whitespace-nowrap text-right tabular-nums">${rupiah(x.price * (x.qty || 0))}</td>
            <td><button type="button" class="btn btn-sm btn-ghost" data-del=${i} title="Hapus" onClick=${() => setItems((xs) => xs.filter((_, j) => j !== i))}><${Icon} name="i-x" /></button></td></tr>`)
          : html`<tr><td colspan="4" class="text-sm text-ink-3">Belum ada barang.</td></tr>`}</tbody></table></div>
        <div class="grid gap-4 sm:grid-cols-3">
          <label class="field"><span>Harga paket</span><${MoneyInput} name="price" value=${f.price} onValue=${(v) => set({ price: v })} /><${FieldErr} msg=${err.price} /></label>
          <label class="field"><span>Mulai (boleh kosong)</span><input type="date" name="starts_at" class="input" value=${f.starts_at} onChange=${(e) => set({ starts_at: e.target.value })} /></label>
          <label class="field"><span>Sampai (boleh kosong)</span><input type="date" name="ends_at" class="input" value=${f.ends_at} onChange=${(e) => set({ ends_at: e.target.value })} /></label></div>
        <${Check} name="active" checked=${f.active} onChange=${(v) => set({ active: v })}>Aktif<//>
      </section>
      <${Card} title="Ringkasan"><div id="sum" class="grid gap-3">
        <table class="w-full"><tr class="border-b border-line"><td class="py-2">Harga normal</td><td class="py-2 text-right tabular-nums">${rupiah(normal)}</td></tr>
          <tr class="border-b border-line"><td class="py-2">Harga paket</td><td class="py-2 text-right font-bold tabular-nums">${rupiah(price)}</td></tr>
          <tr><td class="py-2">Pembeli hemat</td><td class="py-2 text-right font-bold tabular-nums text-primary">${rupiah(Math.max(0, normal - price))}</td></tr></table>
        ${bLoss && html`<div class="msg msg-warn" id="loss">Paket ini merugi: harga paket ${rupiah(price)} di bawah modal isi ${rupiah(cost)}.</div>`}
        <div class="text-sm text-ink-3">Di kasir: baris "PAKET ${f.name} ×1 −${num(Math.max(0, normal - price))}" muncul otomatis saat semua isi paket ada di keranjang.</div></div><//>
    </div>
    <div class="mt-4 flex gap-2"><${Button} variant="primary" id="save" disabled=${busy} onClick=${save}>Simpan<//><${LinkButton} href="#/promos">Batal<//></div>
  </div>`;
}

export function PromosPage({ args = [] }) {
  if (args[0] === 'new') return args[1] ? html`<${PromoForm} type=${args[1]} id=${0} key=${'n' + args[1]} />` : html`<${TypeChooser} />`;
  if (args[0] === 'p') return html`<${PromoForm} id=${+args[1]} key=${'p' + args[1]} />`;
  if (args[0] === 'b') return html`<${BundleForm} id=${+args[1]} key=${'b' + args[1]} />`;
  return html`<${PromoList} />`;
}
