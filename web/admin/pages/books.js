// Keuangan (v1.3.0, docs/02-system/18): saldo awal, aset tetap, jurnal umum, bagan akun, tutup buku.
import { useState } from 'preact/hooks';
import { html, Button, Segmented, toast, rupiah, PageHead, LinkButton, DataTable, useLoad, Badge, MoneyInput, FormDialog, PeriodNav, FieldErr, failMsg, Tip } from '../ui.js';
import { api, iso, periodRange } from '../lib.js';
import { dateShort, dateTime } from '../../shared/format.js';
import { confirmBox } from '../../shared/ui/index.js';

const GROUP_LABEL = { asset: 'Aset', liability: 'Liabilitas', equity: 'Ekuitas', revenue: 'Pendapatan', cogs: 'Harga pokok penjualan', expense: 'Beban operasional', other: 'Pendapatan (beban) lain-lain' };
const SRC = { opening: 'Saldo awal', safe: 'Kas toko / brankas', bank: 'Rekening' };
const ASSET_ST = { active: ['ok', 'DIPAKAI'], disposed: ['muted', 'DILEPAS'], cancelled: ['err', 'DIBATALKAN'] };

// Baris ala laporan keuangan: judul tebal, akun menjorok, subtotal bergaris.
function Line({ label, value, kind, neg }) {
  const v = value == null ? '' : neg ? '(' + rupiah(value) + ')' : rupiah(value);
  if (kind === 'h') return html`<tr><td colspan="2" class="pt-3 font-bold">${label}</td></tr>`;
  const strong = kind === 't' || kind === 'g';
  return html`<tr class=${kind === 'g' ? 'border-y-[3px] border-double border-ink' : kind === 't' ? 'border-t border-ink' : ''}>
    <td class=${'py-1.5 ' + (strong ? 'font-bold' : 'pl-6')}>${label}</td><td class=${'py-1.5 text-right tabular-nums ' + (strong ? 'font-bold' : '')}>${v}</td></tr>`;
}

function blankAsset() { return { name: '', acquired_date: '', cost: null, useful_months: '48', salvage: null, opening_accum: null }; }

// ---------------- Saldo awal ----------------
function OpeningForm({ st, onDone }) {
  const auto = st.auto || {};
  const [f, setF] = useState({ cash_drawer: null, cash_safe: null, bank: null, other_liab: null, donations: null, note: '' });
  const [assets, setAssets] = useState([]);
  const [err, setErr] = useState({});
  const [busy, setBusy] = useState(false);
  const set = (p) => setF((x) => ({ ...x, ...p }));
  const setA = (i, p) => setAssets((l) => l.map((a, j) => (j === i ? { ...a, ...p } : a)));
  const n = (v) => v || 0;
  const equip = assets.reduce((s, a) => s + n(a.cost), 0);
  const accum = assets.reduce((s, a) => s + n(a.opening_accum), 0);
  const cur = n(f.cash_drawer) + n(f.cash_safe) + n(f.bank) + auto.receivable + auto.inventory;
  const totalAset = cur + equip - accum;
  const liab = auto.payable + n(f.other_liab) + n(f.donations);
  const equity = totalAset - liab;
  const save = async () => {
    if (!(await confirmBox('Simpan saldo awal?', html`<div>Modal awal toko <b>${rupiah(equity)}</b>. Saldo awal hanya disimpan sekali dan tidak bisa diubah; kesalahan dibetulkan lewat Jurnal umum. Persediaan, piutang, dan utang supplier diambil dari data saat tombol ini ditekan.</div>`, 'Simpan saldo awal'))) return;
    setBusy(true);
    try {
      const req = { cash_drawer: n(f.cash_drawer), cash_safe: n(f.cash_safe), bank: n(f.bank), other_liab: n(f.other_liab), donations: n(f.donations), note: f.note.trim(),
        assets: assets.filter((a) => a.name.trim() || a.cost).map((a) => ({ name: a.name, acquired_date: a.acquired_date || '', cost: n(a.cost), useful_months: parseInt(a.useful_months, 10) || 0, salvage: n(a.salvage), opening_accum: n(a.opening_accum) })) };
      await api.post('/admin/books/opening', req);
      toast('Saldo awal tersimpan. Neraca dan Laba rugi sudah bisa dibuka.', 'ok');
      onDone();
    } catch (e) { setErr(failMsg(e)); setBusy(false); }
  };
  const money = (k, label, tip) => html`<label class="field"><span>${label}${tip && html` <${Tip} text=${tip} label=${label} />`}</span><${MoneyInput} name=${k} placeholder="0" value=${f[k]} onValue=${(v) => set({ [k]: v })} /><${FieldErr} msg=${err[k]} /></label>`;
  return html`<div class="grid gap-4 xl:grid-cols-[1fr_420px]" id="opening-form">
    <div class="grid gap-4">
      <div class="msg msg-info">Isi sekali saja saat mulai memakai pembukuan. Tanggal mulai = saat tombol Simpan ditekan (${dateShort(st.today)}). Sebaiknya diisi setelah toko tutup dan semua shift kasir ditutup, saat uang sudah dihitung.</div>
      ${auto.open_shifts > 0 && html`<div class="msg msg-warn" id="openshift">Masih ada ${auto.open_shifts} shift kasir yang belum ditutup. Uang di laci yang sedang dipakai ikut dihitung di "Kas laci", jadi lebih aman isi saldo awal setelah semua shift ditutup.</div>`}
      <div class="card p-4"><h2 class="mb-3 text-base font-bold">Kas dan bank (dihitung sendiri)</h2>
        <div class="grid gap-4 sm:grid-cols-3">${money('cash_drawer', 'Kas laci kasir', 'Uang di semua laci kasir saat ini.')}${money('cash_safe', 'Kas toko / brankas', 'Uang tunai toko di luar laci.')}${money('bank', 'Saldo rekening', 'Saldo rekening bank / e-wallet toko (termasuk QRIS yang sudah masuk).')}</div></div>
      <div class="card p-4"><h2 class="mb-1 text-base font-bold">Diambil otomatis dari data</h2>
        <div class="mb-2 text-sm text-ink-3">Angka ini dihitung ulang saat disimpan.</div>
        <table class="w-full text-sm"><tbody>
          <tr class="border-b border-line"><td class="py-2">Piutang usaha (utang pembeli yang belum lunas)</td><td class="py-2 text-right font-semibold tabular-nums" id="auto-rec">${rupiah(auto.receivable)}</td></tr>
          <tr class="border-b border-line"><td class="py-2">Persediaan barang (stok × harga beli)</td><td class="py-2 text-right font-semibold tabular-nums" id="auto-inv">${rupiah(auto.inventory)}</td></tr>
          <tr><td class="py-2">Utang usaha (utang ke supplier yang belum dibayar)</td><td class="py-2 text-right font-semibold tabular-nums" id="auto-pay">${rupiah(auto.payable)}</td></tr></tbody></table></div>
      <div class="card p-4"><div class="mb-3 flex items-center justify-between gap-3"><h2 class="text-base font-bold">Peralatan toko yang sudah dimiliki</h2><${Button} size="sm" id="addasset" onClick=${() => setAssets((l) => l.concat([blankAsset()]))}>+ Peralatan<//></div>
        <div class="mb-3 text-sm text-ink-3">Mis. rak, kulkas, etalase, komputer kasir, printer. Boleh dikosongkan. Akumulasi penyusutan = bagian harga yang sudah "terpakai" sampai hari ini; kosongkan jika tidak tahu.</div>
        ${assets.map((a, i) => html`<div class="mb-3 grid gap-3 rounded-lg border border-line p-3 sm:grid-cols-3" data-asset=${i}>
          <label class="field sm:col-span-3"><span>Nama</span><input name="aname" class="input" placeholder="mis. Kulkas 2 pintu" value=${a.name} onInput=${(e) => setA(i, { name: e.target.value })} /></label>
          <label class="field"><span>Tanggal beli</span><input type="date" name="adate" class="input" max=${st.today} value=${a.acquired_date} onChange=${(e) => setA(i, { acquired_date: e.target.value })} /></label>
          <label class="field"><span>Harga beli</span><${MoneyInput} name="acost" placeholder="0" value=${a.cost} onValue=${(v) => setA(i, { cost: v })} /></label>
          <label class="field"><span>Umur (bulan)</span><input name="amonths" class="input" inputmode="numeric" value=${a.useful_months} onInput=${(e) => setA(i, { useful_months: e.target.value.replace(/\D/g, '') })} /></label>
          <label class="field"><span>Akumulasi s.d. kini</span><${MoneyInput} name="aaccum" placeholder="0" value=${a.opening_accum} onValue=${(v) => setA(i, { opening_accum: v })} /></label>
          <div class="text-right sm:col-span-2 sm:self-end sm:pb-2"><button type="button" class="text-sm text-danger" onClick=${() => setAssets((l) => l.filter((_, j) => j !== i))}>Hapus baris</button></div></div>`)}</div>
      <div class="card p-4"><h2 class="mb-3 text-base font-bold">Kewajiban lain</h2>
        <div class="grid gap-4 sm:grid-cols-2">${money('other_liab', 'Utang lain-lain', 'Pinjaman atau utang toko selain ke supplier barang, mis. pinjaman bank.')}${money('donations', 'Titipan donasi', 'Uang donasi/kotak amal dari pembeli yang belum disalurkan.')}</div>
        <label class="field mt-4"><span>Catatan (boleh kosong)</span><input name="note" class="input" value=${f.note} onInput=${(e) => set({ note: e.target.value })} /></label></div>
    </div>
    <div><div class="card sticky top-4 p-4" id="preview"><h2 class="mb-1 text-base font-bold">Neraca awal</h2><div class="mb-2 text-sm text-ink-3">Per ${dateShort(st.today)}</div>
      <table class="w-full text-sm"><tbody>
        <${Line} kind="h" label="ASET" />
        <${Line} label="Kas" value=${n(f.cash_drawer) + n(f.cash_safe)} /><${Line} label="Bank" value=${n(f.bank)} />
        <${Line} label="Piutang usaha" value=${auto.receivable} /><${Line} label="Persediaan barang dagang" value=${auto.inventory} />
        <${Line} label="Peralatan toko" value=${equip} /><${Line} label="Akumulasi penyusutan" value=${accum} neg />
        <${Line} kind="t" label="Total Aset" value=${totalAset} />
        <${Line} kind="h" label="LIABILITAS" />
        <${Line} label="Utang usaha" value=${auto.payable} /><${Line} label="Utang lain-lain" value=${n(f.other_liab)} /><${Line} label="Titipan donasi" value=${n(f.donations)} />
        <${Line} kind="t" label="Total Liabilitas" value=${liab} />
        <${Line} kind="h" label="EKUITAS" />
        <${Line} label="Modal awal" value=${equity} />
        <${Line} kind="g" label="Total Liabilitas dan Ekuitas" value=${liab + equity} /></tbody></table>
      ${equity < 0 && html`<div class="msg msg-warn mt-3">Modal awal minus: utang lebih besar dari aset. Periksa lagi isian.</div>`}
      <${Button} variant="primary" class="mt-4 w-full" id="saveopen" disabled=${busy} onClick=${save}>${busy ? 'Menyimpan…' : 'Simpan saldo awal'}<//></div></div>
  </div>`;
}

function OpeningView({ op }) {
  const cur = op.cash + op.bank + op.receivable + op.inventory;
  const aset = cur + op.equipment - op.accum_dep;
  const liab = op.payable + op.other_liab + op.donations;
  return html`<div class="grid gap-4 lg:grid-cols-[minmax(0,560px)_1fr]" id="opening-view">
    <div class="card p-5"><div class="mb-1 flex items-center gap-2"><h2 class="text-base font-bold">Neraca awal</h2><${Badge} kind="ok">TERKUNCI<//></div>
      <div class="mb-3 text-sm text-ink-3">Per ${dateTime(op.opened_at)}${op.user_name ? ' · disimpan oleh ' + op.user_name : ''}</div>
      <table class="w-full text-sm"><tbody>
        <${Line} kind="h" label="ASET" />
        <${Line} label="Kas laci kasir" value=${op.cash_drawer} /><${Line} label="Kas toko / brankas" value=${op.cash_safe} /><${Line} label="Bank" value=${op.bank} />
        <${Line} label="Piutang usaha" value=${op.receivable} /><${Line} label="Persediaan barang dagang" value=${op.inventory} />
        <${Line} label="Peralatan toko" value=${op.equipment} /><${Line} label="Akumulasi penyusutan" value=${op.accum_dep} neg />
        <${Line} kind="t" label="Total Aset" value=${aset} />
        <${Line} kind="h" label="LIABILITAS" />
        <${Line} label="Utang usaha" value=${op.payable} /><${Line} label="Utang lain-lain" value=${op.other_liab} /><${Line} label="Titipan donasi" value=${op.donations} />
        <${Line} kind="t" label="Total Liabilitas" value=${liab} />
        <${Line} kind="h" label="EKUITAS" /><${Line} label="Modal awal" value=${op.equity} />
        <${Line} kind="g" label="Total Liabilitas dan Ekuitas" value=${liab + op.equity} /></tbody></table>
      ${op.note && html`<div class="mt-3 text-sm text-ink-3">Catatan: ${op.note}</div>`}</div>
    <div class="grid content-start gap-3 text-sm text-ink-2">
      <div class="card p-4">Saldo awal sudah terkunci. Jika ada angka yang salah, buat <a class="text-primary" href="#/books/journals">Jurnal umum</a> koreksi, mis. kas kurang Rp50.000: debit Modal pemilik, kredit Kas.</div>
      <div class="card p-4">Setoran modal dan prive dicatat di <a class="text-primary" href="#/cash">Kas & Pengeluaran</a>. Penjualan, pembelian barang, dan pembayaran supplier masuk pembukuan otomatis.</div></div></div>`;
}

// ---------------- Aset tetap ----------------
function AssetDialog({ onClose, onDone }) {
  const [f, setF] = useState({ name: '', acquired_date: iso(new Date()), cost: null, useful_months: '48', salvage: null, source: 'safe', note: '' });
  const [err, setErr] = useState({});
  const [busy, setBusy] = useState(false);
  const set = (p) => setF((x) => ({ ...x, ...p }));
  const months = parseInt(f.useful_months, 10) || 0;
  const monthly = months ? Math.round(((f.cost || 0) - (f.salvage || 0)) / months) : 0;
  const save = async () => {
    setBusy(true);
    try {
      await api.post('/admin/books/assets', { name: f.name, acquired_date: f.acquired_date, cost: f.cost || 0, useful_months: months, salvage: f.salvage || 0, source: f.source, note: f.note.trim() });
      toast('Aset tetap dicatat', 'ok'); onDone();
    } catch (e) { setErr(failMsg(e)); setBusy(false); }
  };
  return html`<${FormDialog} title="Beli peralatan / aset tetap" width=${620} onClose=${onClose} onOk=${save} busy=${busy}><div class="grid gap-4">
    <label class="field"><span>Nama</span><input name="name" class="input" placeholder="mis. Kulkas minuman, Rak besi 5 susun" value=${f.name} onInput=${(e) => set({ name: e.target.value })} /><${FieldErr} msg=${err.name} /></label>
    <div class="grid gap-4 sm:grid-cols-2">
      <label class="field"><span>Harga beli</span><${MoneyInput} name="cost" placeholder="0" value=${f.cost} onValue=${(v) => set({ cost: v })} /><${FieldErr} msg=${err.cost} /></label>
      <label class="field"><span>Tanggal beli</span><input type="date" name="acquired_date" class="input" max=${iso(new Date())} value=${f.acquired_date} onChange=${(e) => set({ acquired_date: e.target.value })} /><${FieldErr} msg=${err.acquired_date} /></label>
      <label class="field"><span>Umur pakai (bulan)</span><input name="useful_months" class="input" inputmode="numeric" value=${f.useful_months} onInput=${(e) => set({ useful_months: e.target.value.replace(/\D/g, '') })} /><${FieldErr} msg=${err.useful_months} />
        <small class="text-sm text-ink-3">Umumnya 48 bulan (4 tahun) untuk peralatan toko.</small></label>
      <label class="field"><span>Nilai sisa di akhir umur (boleh 0)</span><${MoneyInput} name="salvage" placeholder="0" value=${f.salvage} onValue=${(v) => set({ salvage: v })} /><${FieldErr} msg=${err.salvage} /></label></div>
    <div class="field"><span>Dibayar dari</span><div><${Segmented} items=${[['safe', 'Kas toko / brankas'], ['bank', 'Rekening']]} value=${f.source} onChange=${(v) => set({ source: v })} /></div><${FieldErr} msg=${err.source} /></div>
    <label class="field"><span>Catatan (boleh kosong)</span><input name="note" class="input" value=${f.note} onInput=${(e) => set({ note: e.target.value })} /></label>
    ${monthly > 0 && html`<div class="text-sm text-ink-3" id="monthly">Penyusutan garis lurus ${rupiah(monthly)} per bulan, dicatat otomatis tiap akhir bulan sebagai beban.</div>`}</div><//>`;
}

function DisposeDialog({ a, onClose, onDone }) {
  const [f, setF] = useState({ date: iso(new Date()), value: null, source: 'safe', note: '' });
  const [err, setErr] = useState({});
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    try { await api.post(`/admin/books/assets/${a.id}/dispose`, { date: f.date, value: f.value || 0, source: f.source, note: f.note.trim() }); toast(a.name + ' dilepas', 'ok'); onDone(); } catch (e) { setErr(failMsg(e)); setBusy(false); }
  };
  return html`<${FormDialog} title=${'Jual / buang ' + a.name} width=${560} onClose=${onClose} onOk=${save} busy=${busy}><div class="grid gap-4">
    <div class="text-sm text-ink-3">Nilai buku saat ini ${rupiah(a.book_value)}. Selisih dengan harga jual dicatat sebagai laba/rugi pelepasan aset.</div>
    <div class="grid gap-4 sm:grid-cols-2">
      <label class="field"><span>Tanggal</span><input type="date" name="date" class="input" max=${iso(new Date())} value=${f.date} onChange=${(e) => setF({ ...f, date: e.target.value })} /><${FieldErr} msg=${err.date} /></label>
      <label class="field"><span>Uang hasil jual (0 jika dibuang)</span><${MoneyInput} name="value" placeholder="0" value=${f.value} onValue=${(v) => setF({ ...f, value: v })} /><${FieldErr} msg=${err.value} /></label></div>
    ${f.value > 0 && html`<div class="field"><span>Uang masuk ke</span><div><${Segmented} items=${[['safe', 'Kas toko / brankas'], ['bank', 'Rekening']]} value=${f.source} onChange=${(v) => setF({ ...f, source: v })} /></div></div>`}
    <label class="field"><span>Catatan (boleh kosong)</span><input name="note" class="input" value=${f.note} onInput=${(e) => setF({ ...f, note: e.target.value })} /></label></div><//>`;
}

function Assets({ ver, bump, opened }) {
  const [st] = useLoad(() => api.get('/admin/books/assets'), [ver]);
  const [dlg, setDlg] = useState(null);
  const cancel = async (a) => {
    if (!(await confirmBox('Batalkan ' + a.number + '?', 'Untuk catatan yang salah input. Pembelian dan penyusutannya dihapus dari laporan.', 'Batalkan aset', true))) return;
    try { await api.post(`/admin/books/assets/${a.id}/cancel`, {}); toast(a.number + ' dibatalkan', 'ok'); bump(); } catch (e) { failMsg(e); }
  };
  const acts = (a) => (a.status === 'active' ? [['Jual / buang', () => setDlg({ dispose: a })], a.source !== 'opening' && ['Batalkan (salah input)', () => cancel(a), true]] : []);
  const cols = [
    { key: 'number', label: 'No.', nowrap: 1, render: (a) => html`<b>${a.number}</b>` },
    { key: 'name', label: 'Nama', render: (a) => html`<b>${a.name}</b><div class="text-sm text-ink-3">${SRC[a.source]}${a.note ? ' · ' + a.note : ''}</div>` },
    { key: 'acquired_date', label: 'Tgl beli', nowrap: 1, render: (a) => dateShort(a.acquired_date) },
    { key: 'cost', label: 'Harga beli', money: true },
    { key: 'useful_months', label: 'Umur', nowrap: 1, render: (a) => a.useful_months + ' bln' },
    { key: 'monthly', label: 'Susut/bulan', money: true },
    { key: 'accum', label: 'Akumulasi', money: true },
    { key: 'book_value', label: 'Nilai buku', money: true },
    { key: 'status', label: 'Status', render: (a) => html`<${Badge} kind=${ASSET_ST[a.status][0]}>${ASSET_ST[a.status][1]}<//>${a.status === 'disposed' ? html`<div class="text-sm text-ink-3">${dateShort(a.disposed_date)} · ${a.disposed_value ? 'dijual ' + rupiah(a.disposed_value) : 'dibuang'}</div>` : ''}` }];
  const list = st.data || [];
  const live = list.filter((a) => a.status === 'active');
  return html`<div>
    <div class="mb-4 flex flex-wrap items-center justify-between gap-3"><div class="text-sm text-ink-3">Barang tahan lama yang dipakai toko (bukan untuk dijual). Harganya dibebankan sedikit demi sedikit tiap bulan (penyusutan garis lurus).</div>
      <${Button} variant="primary" id="addasset" disabled=${!opened} onClick=${() => setDlg({ add: 1 })}>+ Beli aset<//></div>
    ${!opened && html`<div class="msg msg-warn mb-4">Isi <a class="text-primary" href="#/books">Saldo awal</a> dulu. Peralatan yang sudah dimiliki dimasukkan di sana.</div>`}
    ${st.err ? html`<div class="msg msg-err">${st.err}</div>` : st.data && html`<${DataTable} id="ta" cols=${cols} rows=${list} actions=${acts} rowClass=${(a) => (a.status === 'active' ? '' : 'text-ink-3')}
      total=${{ number: 'Total dipakai', cost: live.reduce((s, a) => s + a.cost, 0), monthly: live.reduce((s, a) => s + a.monthly, 0), accum: live.reduce((s, a) => s + a.accum, 0), book_value: live.reduce((s, a) => s + a.book_value, 0) }}
      empty="Belum ada aset tetap." />`}
    ${dlg && dlg.add && html`<${AssetDialog} onClose=${() => setDlg(null)} onDone=${() => { setDlg(null); bump(); }} />`}
    ${dlg && dlg.dispose && html`<${DisposeDialog} a=${dlg.dispose} onClose=${() => setDlg(null)} onDone=${() => { setDlg(null); bump(); }} />`}
  </div>`;
}

// ---------------- Jurnal umum ----------------
function JournalDialog({ accounts, onClose, onDone }) {
  const blank = () => ({ account: '', debit: null, credit: null, note: '' });
  const [f, setF] = useState({ date: iso(new Date()), memo: '' });
  const [lines, setLines] = useState([blank(), blank()]);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState({});
  const setL = (i, p) => setLines((l) => l.map((x, j) => (j === i ? { ...x, ...p } : x)));
  const dr = lines.reduce((s, l) => s + (l.debit || 0), 0);
  const cr = lines.reduce((s, l) => s + (l.credit || 0), 0);
  const usable = accounts.filter((a) => a.code !== '3-9000' && a.code !== '9-9999');
  const groups = Object.keys(GROUP_LABEL).filter((g) => usable.some((a) => a.group === g));
  const save = async () => {
    setBusy(true);
    try {
      const r = await api.post('/admin/books/journals', { date: f.date, memo: f.memo.trim(), lines: lines.filter((l) => l.account || l.debit || l.credit).map((l) => ({ account: l.account, debit: l.debit || 0, credit: l.credit || 0, note: l.note.trim() })) });
      toast('Jurnal ' + r.number + ' disimpan', 'ok'); onDone();
    } catch (e) { setErr(failMsg(e)); setBusy(false); }
  };
  return html`<${FormDialog} title="Jurnal umum baru" width=${880} onClose=${onClose} onOk=${save} busy=${busy}><div class="grid gap-4">
    <div class="grid gap-4 sm:grid-cols-[180px_1fr]">
      <label class="field"><span>Tanggal</span><input type="date" name="date" class="input" max=${iso(new Date())} value=${f.date} onChange=${(e) => setF({ ...f, date: e.target.value })} /><${FieldErr} msg=${err.date} /></label>
      <label class="field"><span>Keterangan</span><input name="memo" class="input" placeholder="mis. Koreksi kas awal, Setor PPN, Salurkan donasi" value=${f.memo} onInput=${(e) => setF({ ...f, memo: e.target.value })} /><${FieldErr} msg=${err.memo} /></label></div>
    <table class="w-full text-sm" id="jl"><thead><tr class="text-left text-ink-3"><th class="pb-1">Akun</th><th class="w-[150px] pb-1 pr-3 text-right">Debit</th><th class="w-[150px] pb-1 pr-3 text-right">Kredit</th><th class="pb-1 pl-1">Catatan</th><th></th></tr></thead>
      <tbody>${lines.map((l, i) => html`<tr data-line=${i}>
        <td class="py-1 pr-2"><select name="account" class="input" value=${l.account} onChange=${(e) => setL(i, { account: e.target.value })}><option value="">Pilih akun…</option>
          ${groups.map((g) => html`<optgroup label=${GROUP_LABEL[g]}>${usable.filter((a) => a.group === g).map((a) => html`<option value=${a.code}>${a.code} ${a.name}</option>`)}</optgroup>`)}</select></td>
        <td class="py-1 pr-2"><${MoneyInput} name="debit" placeholder="0" value=${l.debit} onValue=${(v) => setL(i, { debit: v, credit: v ? null : l.credit })} /></td>
        <td class="py-1 pr-2"><${MoneyInput} name="credit" placeholder="0" value=${l.credit} onValue=${(v) => setL(i, { credit: v, debit: v ? null : l.debit })} /></td>
        <td class="py-1 pr-2"><input name="lnote" class="input" value=${l.note} onInput=${(e) => setL(i, { note: e.target.value })} /></td>
        <td class="py-1">${lines.length > 2 && html`<button type="button" class="text-danger" title="Hapus baris" onClick=${() => setLines((x) => x.filter((_, j) => j !== i))}>✕</button>`}</td></tr>`)}
        <tr class="border-t border-ink font-bold"><td class="py-2"><button type="button" class="text-sm font-normal text-primary" id="addline" onClick=${() => setLines((x) => x.concat([blank()]))}>+ Baris</button></td>
          <td class="py-2 pr-2 text-right tabular-nums" id="jdr">${rupiah(dr)}</td><td class="py-2 pr-2 text-right tabular-nums" id="jcr">${rupiah(cr)}</td>
          <td colspan="2" class="py-2">${dr === cr && dr > 0 ? html`<${Badge} kind="ok">SEIMBANG<//>` : html`<span class="text-danger">Selisih ${rupiah(Math.abs(dr - cr))}</span>`}</td></tr></tbody></table>
    <${FieldErr} msg=${err.lines} />
    <div class="text-sm text-ink-3">Total debit harus sama dengan total kredit. Contoh setor PPN: debit 2-1200 PPN keluaran, kredit 1-1200 Bank.</div></div><//>`;
}

const jState = { period: 'month', date: iso(new Date()) };
function Journals({ ver, bump, opened }) {
  const [per, setPer] = useState(jState);
  const [acc] = useLoad(() => api.get('/admin/books/accounts'), []);
  const [st] = useLoad(() => { const r = periodRange(per.period, per.date); return api.get(`/admin/books/journals?from=${r.from}&to=${r.to}`); }, [per, ver]);
  const [dlg, setDlg] = useState(null);
  const cancel = async (j) => {
    const ok = await confirmBox('Batalkan ' + j.number + '?', 'Jurnal yang dibatalkan tidak dihitung di laporan.', 'Batalkan jurnal', true);
    if (!ok) return;
    try { await api.post(`/admin/books/journals/${j.id}/cancel`, { reason: 'Dibatalkan' }); toast(j.number + ' dibatalkan', 'ok'); bump(); } catch (e) { failMsg(e); }
  };
  const items = (st.data && st.data.items) || [];
  return html`<div>
    <div class="mb-4 flex flex-wrap items-center justify-between gap-3"><div class="text-sm text-ink-3">Untuk koreksi dan transaksi di luar menu lain: setor PPN, salurkan donasi, koreksi saldo awal, terima pinjaman.</div>
      <${Button} variant="primary" id="addjournal" disabled=${!opened || !acc.data} onClick=${() => setDlg({ add: 1 })}>+ Jurnal<//></div>
    ${!opened && html`<div class="msg msg-warn mb-4">Isi <a class="text-primary" href="#/books">Saldo awal</a> dulu.</div>`}
    <${PeriodNav} value=${per} onChange=${(v) => { Object.assign(jState, v); setPer({ ...jState }); }} range />
    ${st.err ? html`<div class="msg msg-err">${st.err}</div>` : html`<div class="tbl-wrap overflow-auto rounded-lg border border-line bg-paper shadow-1"><table class="tbl" id="tj">
      <thead class="bg-canvas/60"><tr><th>Tanggal</th><th>No. bukti</th><th>Akun</th><th class="text-right">Debit</th><th class="text-right">Kredit</th><th></th></tr></thead>
      <tbody>${items.length ? items.map((j) => {
        const off = j.status === 'cancelled';
        return html`<tr class=${'bg-canvas/40 ' + (off ? 'text-ink-3' : '')}><td class="whitespace-nowrap">${dateShort(j.date)}</td><td class="whitespace-nowrap"><b>${j.number}</b></td>
          <td colspan="3"><b>${j.memo}</b> <span class="text-sm text-ink-3">· ${j.user}</span>${off && html` <${Badge} kind="err">DIBATALKAN<//>`}</td>
          <td class="whitespace-nowrap text-right">${!off && html`<${Button} size="sm" data-cancel=${j.id} onClick=${() => cancel(j)}>Batalkan<//>`}</td></tr>
          ${j.lines.map((l) => html`<tr class=${off ? 'text-ink-3 line-through' : ''}><td></td><td></td><td class=${l.credit ? 'pl-8' : ''}>${l.account} ${l.name}${l.note && html`<div class="text-sm text-ink-3">${l.note}</div>`}</td>
            <td class="whitespace-nowrap text-right tabular-nums">${l.debit ? rupiah(l.debit) : ''}</td><td class="whitespace-nowrap text-right tabular-nums">${l.credit ? rupiah(l.credit) : ''}</td><td></td></tr>`)}`;
      }) : html`<tr><td colspan="6" class="py-12 text-center text-ink-3">${st.data ? 'Belum ada jurnal pada periode ini.' : 'Memuat…'}</td></tr>`}</tbody></table></div>`}
    ${dlg && html`<${JournalDialog} accounts=${acc.data || []} onClose=${() => setDlg(null)} onDone=${() => { setDlg(null); bump(); }} />`}
  </div>`;
}

// ---------------- Bagan akun ----------------
function Accounts() {
  const [st] = useLoad(() => api.get('/admin/books/accounts'), []);
  const list = st.data || [];
  return html`<div>
    <div class="mb-4 text-sm text-ink-3">Daftar akun yang dipakai laporan keuangan. Akun beban dan pendapatan lain dibuat otomatis dari <a class="text-primary" href="#/cash/categories">kategori kas</a>.</div>
    ${st.err ? html`<div class="msg msg-err">${st.err}</div>` : html`<div class="tbl-wrap overflow-auto rounded-lg border border-line bg-paper shadow-1"><table class="tbl" id="tacc">
      <thead class="bg-canvas/60"><tr><th class="w-[120px]">Kode</th><th>Nama akun</th><th>Kelompok</th></tr></thead>
      <tbody>${Object.keys(GROUP_LABEL).map((g) => list.some((a) => a.group === g) && html`<tr class="bg-canvas/40"><td colspan="3" class="font-bold">${GROUP_LABEL[g].toUpperCase()}</td></tr>
        ${list.filter((a) => a.group === g).map((a) => html`<tr><td class="tabular-nums">${a.code}</td><td>${a.name}${!a.fixed && html` <span class="text-sm text-ink-3">(kategori kas)</span>`}</td><td class="text-ink-3">${a.sub}</td></tr>`)}`)}</tbody></table></div>`}
  </div>`;
}

// ---------------- Tutup buku ----------------
function Lock({ st, bump }) {
  const [date, setDate] = useState(st.locked_until || '');
  const [busy, setBusy] = useState(false);
  const yesterday = (() => { const d = new Date(); d.setDate(d.getDate() - 1); return iso(d); })();
  const save = async () => {
    if (!date) { toast('Pilih tanggal', 'err'); return; }
    if (!(await confirmBox('Tutup buku sampai ' + dateShort(date) + '?', 'Setelah ditutup, catatan kas, jurnal, dan aset bertanggal sampai hari itu tidak bisa ditambah atau dibatalkan, supaya laporan bulan yang sudah selesai tidak berubah.', 'Tutup buku'))) return;
    setBusy(true);
    try { await api.post('/admin/books/lock', { date }); toast('Buku ditutup sampai ' + dateShort(date), 'ok'); bump(); } catch (e) { failMsg(e); }
    setBusy(false);
  };
  return html`<div class="grid max-w-[640px] gap-4" id="lock">
    <div class="card p-5"><div class="mb-2 text-sm text-ink-3">Status saat ini</div>
      <div class="text-lg font-bold" id="lockstate">${st.locked_until ? 'Buku tertutup sampai ' + dateShort(st.locked_until) : 'Belum ada periode yang ditutup'}</div>
      <div class="mt-4 grid gap-3 sm:grid-cols-[200px_auto] sm:items-end">
        <label class="field"><span>Tutup sampai tanggal</span><input type="date" name="lockdate" class="input" max=${yesterday} value=${date} onChange=${(e) => setDate(e.target.value)} /></label>
        <div><${Button} variant="primary" id="dolock" disabled=${busy || !st.opening} onClick=${save}>Tutup buku<//></div></div>
      <div class="mt-3 text-sm text-ink-3">Tutup buku hanya <b>mengunci</b> catatan, tidak menyembunyikan apa pun: laporan periode yang sudah ditutup tetap bisa dibuka dengan angka yang sama. Biasanya ditutup tiap awal bulan untuk bulan sebelumnya, setelah laporan dicek. Tanggal boleh dimundurkan lagi jika perlu membetulkan catatan lama.</div></div>
    <div class="card p-5 text-sm text-ink-2"><b>Tutup tahun otomatis.</b> Tahun buku = tahun kalender. Saat tahun berganti, laba tahun lalu dan prive otomatis dipindah ke Modal pemilik di Neraca; tidak perlu jurnal penutup.</div></div>`;
}

// ---------------- Halaman ----------------
const TABS = [['opening', 'Saldo awal'], ['assets', 'Aset tetap'], ['journals', 'Jurnal umum'], ['accounts', 'Bagan akun'], ['lock', 'Tutup buku']];
export function BooksPage({ args = [] }) {
  const tab = TABS.some((t) => t[0] === args[0]) ? args[0] : 'opening';
  const [ver, setVer] = useState(0);
  const bump = () => setVer((v) => v + 1);
  const [st] = useLoad(() => api.get('/admin/books'), [ver]);
  const s = st.data;
  const opened = !!(s && s.opening);
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Keuangan" tip="Pembukuan toko: saldo awal, aset tetap, jurnal umum, dan tutup buku. Laporan Laba rugi, Perubahan ekuitas, Neraca, dan Neraca saldo ada di menu Laporan > Keuangan.">
      <${LinkButton} href="#/reports/income-statement">Laba rugi<//><${LinkButton} href="#/reports/balance-sheet">Neraca<//><//>
    <div class="mb-4" id="tabs"><${Segmented} items=${TABS} value=${tab} onChange=${(v) => { location.hash = v === 'opening' ? '#/books' : '#/books/' + v; }} /></div>
    ${st.err ? html`<div class="msg msg-err">${st.err}</div>` : !s ? html`<div class="text-ink-3">Memuat…</div>`
      : tab === 'assets' ? html`<${Assets} ver=${ver} bump=${bump} opened=${opened} />`
      : tab === 'journals' ? html`<${Journals} ver=${ver} bump=${bump} opened=${opened} />`
      : tab === 'accounts' ? html`<${Accounts} />`
      : tab === 'lock' ? html`<${Lock} st=${s} bump=${bump} key=${s.locked_until} />`
      : opened ? html`<${OpeningView} op=${s.opening} />` : html`<${OpeningForm} st=${s} onDone=${bump} />`}
  </div>`;
}


