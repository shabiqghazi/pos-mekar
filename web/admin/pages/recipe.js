// Editor bahan racikan di form Barang (03-layar-admin §3 bagian D). Versi Preact.
import { html, Button, Icon, Segmented, toast, num, rupiah, ProductPicker } from '../ui.js';

// Ubah data bahan dari server menjadi baris editor.
export const recipeRows = (list) => (list || []).map((x) => ({ ...x, units: x.units || [{ id: x.unit_id, name: x.unit_name, factor: x.factor }] }));
// Baris editor menjadi isi permintaan simpan.
export const recipeReq = (items) => items.map((x) => ({ ingredient_id: x.ingredient_id, unit_id: x.unit_id, mode: x.mode, qty: x.mode === 'per_serving' ? +x.qty || 0 : null }));

export function RecipeEditor({ items, onChange, price, readonly, selfId }) {
  const upd = (i, p) => onChange(items.map((x, j) => (j === i ? { ...x, ...p } : x)));
  const add = (p, uid) => {
    if (selfId && p.id === selfId) { toast('Racikan tidak bisa menjadi bahannya sendiri', 'err'); return; }
    if (items.some((x) => x.ingredient_id === p.id)) { toast(`${p.name} sudah ada di daftar bahan`, 'err'); return; }
    const units = p.units.filter((u) => u.active !== 0).map((u) => ({ id: u.id, name: u.name, factor: u.factor }));
    const base = units.find((u) => u.factor === 1) || units[0];
    onChange(items.concat([{ ingredient_id: p.id, name: p.name, unit_id: uid || base.id, units, mode: 'per_serving', qty: 1, last_cost_c: p.last_cost_c != null ? p.last_cost_c : p.ref_cost_c || null }]));
  };
  let c = 0; let unknown = false;
  for (const it of items) {
    if (it.mode !== 'per_serving') continue;
    const u = it.units.find((x) => x.id === it.unit_id) || { factor: 1 };
    if (it.last_cost_c == null) unknown = true;
    c += (it.last_cost_c || 0) * u.factor * (+it.qty || 0);
  }
  const perServing = items.some((x) => x.mode === 'per_serving');
  return html`<section class="card grid gap-4">
    <div class="flex flex-wrap items-center justify-between gap-3"><h2 class="text-lg font-bold">D. Bahan racikan</h2>
      ${!readonly && html`<div class="min-w-[320px]"><${ProductPicker} name="ingpick" onPick=${add} kinds=${['goods']} kindMsg="bahan harus barang biasa, bukan racikan atau koin" placeholder="+ Tambah bahan: cari nama atau scan barcode" /></div>`}</div>
    <div class="overflow-auto rounded-lg border border-line"><table class="tbl"><thead class="bg-canvas/60"><tr><th>Barang</th><th style="width:170px">Satuan</th><th style="width:230px">Cara pakai</th><th style="width:140px" class="text-right">Jumlah/sajian</th><th class="w-12"></th></tr></thead>
      <tbody id="rb">${items.length ? items.map((it, i) => html`<tr data-i=${i} key=${it.ingredient_id}><td><b>${it.name}</b></td>
        <td><select data-k="unit_id" class="input h-ctl-sm" disabled=${readonly} value=${String(it.unit_id)} onChange=${(e) => upd(i, { unit_id: +e.target.value })}>
          ${it.units.map((u) => html`<option value=${String(u.id)}>${u.name}${u.factor > 1 ? ' (isi ' + num(u.factor) + ')' : ''}</option>`)}</select></td>
        <td><${Segmented} items=${[['per_serving', 'Per sajian'], ['opened', 'Dibuka']]} value=${it.mode} onChange=${(m) => !readonly && upd(i, { mode: m, qty: m === 'per_serving' && !it.qty ? 1 : it.qty })} /></td>
        <td>${it.mode === 'per_serving' ? html`<input data-k="qty" class="input h-ctl-sm text-right" inputmode="numeric" disabled=${readonly} value=${it.qty || ''} onInput=${(e) => upd(i, { qty: parseInt(e.target.value, 10) || null })} />` : html`<span class="block text-right text-ink-3">—</span>`}</td>
        <td>${!readonly && html`<button type="button" class="btn btn-sm btn-ghost" data-del=${i} title="Hapus bahan" onClick=${() => onChange(items.filter((_, j) => j !== i))}><${Icon} name="i-x" /></button>`}</td></tr>`)
      : html`<tr><td colspan="5" class="text-sm text-ink-3">Belum ada bahan. Racikan wajib punya minimal satu bahan.</td></tr>`}</tbody></table></div>
    <div class="text-sm text-ink-3"><b>Per sajian</b>: stok berkurang otomatis tiap racikan terjual. <b>Dibuka</b>: stok berkurang saat petugas menekan "Buka bahan". Perubahan bahan berlaku untuk penjualan berikutnya.</div>
    ${perServing && html`<div id="rcost" class="text-sm">Perkiraan harga pokok per sajian: <b>${rupiah(Math.round(c / 100))}</b>${price ? ` · Harga jual ${rupiah(price)}` : ''}${unknown ? html` <span class="text-ink-3">(ada bahan yang belum punya harga beli)</span>` : ''}</div>`}
  </section>`;
}
