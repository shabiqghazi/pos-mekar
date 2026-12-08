// Sistem: Pengguna, Meja kasir, Pengaturan toko & struk (03-layar-admin §11). Versi Preact.
import { useEffect, useRef, useState } from 'preact/hooks';
import { Tip, html, Button, toast, num, PageHead, DataTable, Card, useLoad, Badge, FormDialog, Check, FieldErr, failMsg, MoneyInput } from '../ui.js';
import { confirmBox } from '../../shared/ui/index.js';
import { api, S } from '../lib.js';
import { dateTime } from '../../shared/format.js';
import * as printer from '../../shared/printer.js';

const ROLE_DESC = {
  kasir: 'Hanya aplikasi kasir: jual, retur, batal, pelunasan utang, tutup shift.',
  gudang: 'Admin gudang: barang datang, barang keluar, retur supplier, stok. Melihat harga tanpa bisa mengubah.',
  supervisi: 'Semua pekerjaan harian, barang, harga, promo, laporan. Tidak mengatur pengguna dan pengaturan.',
  admin: 'Semua menu, termasuk pengguna, meja kasir, dan pengaturan toko.',
};
const ActiveBadge = ({ x }) => (x.active ? html`<${Badge} kind="ok">AKTIF<//>` : html`<${Badge}>NONAKTIF<//>`);
const focusOnce = (ref) => useEffect(() => { setTimeout(() => ref.current && ref.current.focus(), 0); }, []);

// ======================= PENGGUNA =======================
function ResetPassword({ u, onClose }) {
  const [pw, setPw] = useState('');
  const [err, setErr] = useState({});
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    try { await api.post(`/admin/users/${u.id}/reset-password`, { password: pw }); toast('Kata sandi diatur ulang', 'ok'); onClose(true); } catch (e) { setErr(failMsg(e)); setBusy(false); }
  };
  return html`<${FormDialog} title=${'Atur ulang kata sandi · ' + u.full_name} width=${480} okId="ok2" onClose=${() => onClose(false)} onOk=${save} busy=${busy}><div class="grid gap-3">
    <label class="field"><span>Kata sandi baru</span><input name="pw" type="text" autocomplete="off" class="input" value=${pw} onInput=${(e) => setPw(e.target.value)} /><${FieldErr} msg=${err.password} /></label>
    <div class="text-sm text-ink-3">Beri tahu pengguna kata sandi baru ini. Semua sesinya akan keluar.</div></div><//>`;
}

function UserDialog({ u, roles, onClose, onDone }) {
  const self = u && u.id === S.user.user_id;
  const [f, setF] = useState({ full_name: u ? u.full_name : '', username: u ? u.username : '', role: u ? u.role : 'kasir', active: u ? !!u.active : true, password: '' });
  const [err, setErr] = useState({});
  const [busy, setBusy] = useState(false);
  const [reset, setReset] = useState(false);
  const set = (k) => (e) => setF({ ...f, [k]: e.target.value });
  const save = async () => {
    const req = { full_name: f.full_name.trim(), username: f.username.trim(), role: f.role };
    if (u) req.active = f.active; else req.password = f.password;
    setBusy(true);
    try { if (u) await api.put('/admin/users/' + u.id, req); else await api.post('/admin/users', req); toast(u ? 'Pengguna ' + f.full_name + ' disimpan' : 'Pengguna ' + f.full_name + ' ditambahkan. Beri tahu nama pengguna dan kata sandinya.', 'ok'); onDone(); } catch (e) { setErr(failMsg(e)); setBusy(false); }
  };
  return html`<${FormDialog} title=${u ? 'Ubah pengguna' : 'Tambah pengguna'} width=${620} onClose=${onClose} onOk=${save} busy=${busy}><div class="grid gap-4">
    <div class="grid gap-4 sm:grid-cols-2">
      <label class="field"><span>Nama lengkap</span><input name="full_name" class="input" value=${f.full_name} onInput=${set('full_name')} /><${FieldErr} msg=${err.full_name} /></label>
      <label class="field"><span>Nama pengguna (untuk masuk)</span><input name="username" class="input" autocapitalize="off" value=${f.username} onInput=${set('username')} /><${FieldErr} msg=${err.username} /></label></div>
    <div class="grid gap-2">${roles.map((r) => html`<label class=${'flex cursor-pointer items-start gap-3 rounded-lg border p-3 ' + (f.role === r.value ? 'border-primary bg-primary-soft' : 'border-line')}>
      <input type="radio" name="role" value=${r.value} class="mt-1 h-5 w-5 accent-primary" checked=${f.role === r.value} disabled=${self} onChange=${() => setF({ ...f, role: r.value })} />
      <span><b class="block">${r.label}</b><span class="text-sm text-ink-3">${ROLE_DESC[r.value] || ''}</span></span></label>`)}</div>
    ${u ? html`<${Check} name="active" checked=${f.active} onChange=${(v) => !self && setF({ ...f, active: v })}>Aktif<//>`
      : html`<label class="field"><span>Kata sandi awal (minimal 4 huruf)</span><input name="password" type="password" class="input" value=${f.password} onInput=${set('password')} /><${FieldErr} msg=${err.password} /></label>`}
    ${self && html`<div class="text-sm text-ink-3">Anda tidak bisa mengubah peran atau menonaktifkan akun sendiri.</div>`}
    ${u && html`<div><${Button} id="reset" onClick=${() => setReset(true)}>Atur ulang kata sandi<//></div>`}</div>
    ${reset && html`<${ResetPassword} u=${u} onClose=${(ok) => { setReset(false); if (ok) onClose(); }} />`}<//>`;
}

export function UsersPage() {
  const [ver, setVer] = useState(0);
  const [dlg, setDlg] = useState(null);
  const [st] = useLoad(() => api.get('/admin/users'), [ver]);
  const roles = st.data ? st.data.roles : [];
  const cols = [{ key: 'full_name', label: 'Nama', render: (x) => html`<b>${x.full_name}</b>` }, { key: 'username', label: 'Nama pengguna' }, { key: 'role_label', label: 'Peran' },
    { key: 'last_seen', label: 'Terakhir aktif', nowrap: 1, render: (x) => (x.last_seen ? dateTime(x.last_seen) : '-') },
    { key: 'active', label: 'Status', render: (x) => html`<${ActiveBadge} x=${x} />${!!x.locked && html` <${Badge} kind="err">TERKUNCI<//>`}` }];
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Pengguna" tip="Akun tidak dihapus, hanya dinonaktifkan."><${Button} variant="primary" id="add" disabled=${!st.data} onClick=${() => setDlg({ u: null })}>+ Tambah pengguna<//><//>
    ${st.err ? html`<div class="msg msg-err">${st.err}</div>` : st.data && html`<${DataTable} id="t" cols=${cols} rows=${st.data.items} onRow=${(u) => setDlg({ u })} empty="Belum ada pengguna." />`}
    ${dlg && html`<${UserDialog} u=${dlg.u} roles=${roles} onClose=${() => setDlg(null)} onDone=${() => { setDlg(null); setVer((v) => v + 1); }} />`}</div>`;
}

// ======================= MEJA KASIR =======================
function StationDialog({ s, onClose, onDone }) {
  const [f, setF] = useState({ code: s ? s.code : '', name: s ? s.name : '', printer_name: (s && s.printer_name) || '', paper_mm: s ? s.paper_mm : 58, active: s ? !!s.active : true });
  const [ps, setPs] = useState(null); // status printer helper
  const [err, setErr] = useState({});
  const [busy, setBusy] = useState(false);
  const set = (k) => (e) => setF({ ...f, [k]: e.target.value });
  useEffect(() => { printer.status().then(setPs, () => setPs({ ok: false, error: 'Program printer tidak terhubung' })); }, []);
  const save = async () => {
    const req = { code: f.code.trim(), name: f.name.trim(), printer_name: f.printer_name.trim(), paper_mm: +f.paper_mm, active: s ? f.active : true };
    setBusy(true);
    try { if (s) await api.put('/admin/stations/' + s.id, req); else await api.post('/admin/stations', req); toast('Meja kasir disimpan', 'ok'); onDone(); } catch (e) { setErr(failMsg(e)); setBusy(false); }
  };
  const test = async () => {
    const r = await printer.test({ printer: f.printer_name.trim(), paper_mm: +f.paper_mm });
    toast(r.ok ? 'Cetak uji dikirim' : r.error, r.ok ? 'ok' : 'err');
  };
  let hint = ''; let bad = false;
  let opts = null;
  if (ps && !ps.ok) hint = (ps.error || '') + '. Nama printer bisa diketik manual.';
  else if (ps) {
    const cur = f.printer_name;
    opts = [['', `Ikuti printer bawaan (${ps.default || 'belum ada'})`]].concat(ps.printers.map((p) => [p, p]));
    if (cur && !ps.printers.includes(cur)) opts.push([cur, cur + ' (tidak ada di komputer ini)']);
    const v = cur || ps.default || '';
    bad = /pdf|xps|onenote|fax|document writer/i.test(v);
    hint = ps.simulator && v === ps.simulator ? html`Simulator: struk tidak dicetak, tetapi tampil di <a href=${ps.preview} target="_blank" class="font-semibold text-primary">halaman pratinjau</a>.`
      : bad ? `"${v}" bukan printer struk; struk akan ditolak. Pilih printer thermal atau ${ps.simulator || 'Simulator'}.` : 'Pilih printer thermal (struk) yang terpasang di komputer kasir ini.';
  }
  return html`<${FormDialog} title=${s ? 'Ubah meja kasir' : 'Tambah meja kasir'} width=${600} onClose=${onClose} onOk=${save} busy=${busy}><div class="grid gap-4">
    <div class="grid gap-4 sm:grid-cols-2">
      <label class="field"><span>Kode (mis. K3)</span><input name="code" class="input" value=${f.code} onInput=${set('code')} /><${FieldErr} msg=${err.code} /></label>
      <label class="field"><span>Nama</span><input name="name" class="input" value=${f.name} onInput=${set('name')} /><${FieldErr} msg=${err.name} /></label></div>
    <div class="grid gap-4 sm:grid-cols-2">
      <label class="field"><span>Printer struk</span>${opts ? html`<select name="printer_name" class="input" value=${f.printer_name} onChange=${set('printer_name')}>${opts.map(([v, l]) => html`<option value=${v}>${l}</option>`)}</select>`
        : html`<input name="printer_name" class="input" placeholder="kosong = printer bawaan Windows" value=${f.printer_name} onInput=${set('printer_name')} />`}</label>
      <label class="field"><span>Lebar kertas</span><select name="paper_mm" class="input" value=${String(f.paper_mm)} onChange=${set('paper_mm')}><option value="58">58 mm</option><option value="80">80 mm</option></select></label></div>
    ${s && html`<${Check} name="active" checked=${f.active} onChange=${(v) => setF({ ...f, active: v })}>Aktif<//>`}
    <div id="pst" class=${'text-sm ' + (bad ? 'text-danger' : 'text-ink-3')}>${hint}</div>
    <div><${Button} id="test" onClick=${test}>Cetak uji<//></div></div><//>`;
}

export function StationsPage() {
  const [ver, setVer] = useState(0);
  const [dlg, setDlg] = useState(null);
  const [st] = useLoad(() => api.get('/admin/stations'), [ver]);
  const cols = [{ key: 'code', label: 'Kode', render: (x) => html`<b>${x.code}</b>` }, { key: 'name', label: 'Nama' },
    { key: 'online', label: 'Terhubung', render: (x) => html`<span class=${'dot ' + (x.online ? 'on' : '')}></span>${x.online ? 'Terhubung' : x.last_seen ? 'Terakhir ' + dateTime(x.last_seen) : 'Belum pernah'}` },
    { key: 'cashier', label: 'Kasir aktif', render: (x) => (x.cashier ? html`${x.cashier} <span class="text-sm text-ink-3">sejak ${dateTime(x.shift_opened_at)}</span>` : '-') },
    { key: 'printer_name', label: 'Printer', render: (x) => `${x.printer_name || 'printer bawaan Windows'} · ${x.paper_mm}mm` },
    { key: 'active', label: 'Status', render: (x) => html`<${ActiveBadge} x=${x} />` }];
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Meja kasir" tip="Setiap komputer kasir memilih mejanya saat masuk. Tambah meja tanpa ubah program."><${Button} variant="primary" id="add" onClick=${() => setDlg({ s: null })}>+ Tambah meja kasir<//><//>
    ${st.err ? html`<div class="msg msg-err">${st.err}</div>` : st.data && html`<${DataTable} id="t" cols=${cols} rows=${st.data.items} onRow=${(s) => setDlg({ s })} empty="Belum ada meja kasir." />`}
    <div class="mt-3 text-sm text-ink-3">Cetak uji memakai printer di komputer yang sedang membuka halaman ini.</div>
    ${dlg && html`<${StationDialog} s=${dlg.s} onClose=${() => setDlg(null)} onDone=${() => { setDlg(null); setVer((v) => v + 1); }} />`}</div>`;
}

// ======================= PENGATURAN =======================
const parseRate = (v) => { const n = parseFloat(String(v).replace(',', '.')); return isNaN(n) ? -1 : Math.round(n * 100); };

function ReceiptPreview({ f, logo }) {
  const w = f.paper_mm_default === '80' ? 48 : 32;
  const center = (s) => { s = String(s || ''); return ' '.repeat(Math.max(0, Math.floor((w - s.length) / 2))) + s; };
  const lr = (a, b) => a + ' '.repeat(Math.max(1, w - a.length - b.length)) + b;
  const line = '-'.repeat(w);
  const on = f.vat_enabled === '1';
  const rate = parseRate(f.vat_rate);
  const bp = on && rate > 0 ? rate : 0;
  const lbl = (f.vat_label || '').trim() || 'PPN';
  const vat = Math.round(7000 * bp / 10000);
  const rows = [`Sabun Lifebuoy${bp ? ' *' : ''}`, lr('  2 x 3.500', '7.000'), 'Telur ayam [HARGA DIISI]', lr('  1,3 kg x 25.000', '32.500'), line];
  if (bp) rows.push('* kena ' + lbl, lr('Subtotal', '39.500'), lr(`${lbl} ${String(bp / 100).replace('.', ',')}%`, num(vat)));
  const tot = 39500 + vat;
  rows.push(lr('TOTAL', num(tot)), lr('Tunai', '50.000'), lr('Kembali', num(50000 - tot)));
  const txt = [center(f.store_name), center(f.store_address), center(f.store_phone), line, 'K1-20261205-0001', '05/12/2026 10:21  Kasir: Sari', line, ...rows, line, center(f.receipt_footer)].join('\n');
  return html`<div class="receipt-prev" id="rp" style=${`width:${w * 7.3 + 30}px`}>${logo && html`<img src=${logo} alt="logo" />`}${txt}</div>`;
}

export function SettingsPage() {
  const [st] = useLoad(() => Promise.all([api.get('/admin/settings'), api.get('/admin/backup/status')]), []);
  if (st.err) return html`<div class="msg msg-err">${st.err}</div>`;
  if (!st.data) return null;
  return html`<${SettingsForm} st=${st.data[0]} bk0=${st.data[1]} />`;
}

function SettingsForm({ st, bk0 }) {
  const [f, setF] = useState(() => ({ store_name: st.store_name || '', store_address: st.store_address || '', store_phone: st.store_phone || '', receipt_footer: st.receipt_footer || '',
    paper_mm_default: st.paper_mm_default || '58', kasir_sound: st.kasir_sound || '1', backup_keep: st.backup_keep || '', backup_extra_dir: st.backup_extra_dir || '',
    vat_enabled: st.vat_enabled === '1' ? '1' : '0', vat_label: st.vat_label || 'PPN', vat_rate: String((+st.vat_rate_bp || 1100) / 100).replace('.', ',') }));
  const [logo, setLogo] = useState(st.has_logo ? '/api/public/logo?t=' + Date.now() : '');
  const [bk, setBk] = useState(bk0);
  const [busy, setBusy] = useState('');
  const set = (k) => (e) => setF((x) => ({ ...x, [k]: e.target.value }));
  const bp = parseRate(f.vat_rate);
  const lbl = f.vat_label.trim() || 'PPN';
  const vatEx = f.vat_enabled !== '1' ? 'PPN nonaktif: total bayar sama dengan harga rak.' : bp < 0 || bp > 10000 ? 'Tarif tidak valid (0–100%).'
    : `Contoh: Sabun Rp10.000 → ${lbl} ${String(bp / 100).replace('.', ',')}% Rp${num(Math.round(10000 * bp / 10000))} → bayar Rp${num(10000 + Math.round(10000 * bp / 10000))}`;
  const save = async () => {
    if (bp < 0 || bp > 10000) { toast('Tarif PPN harus 0–100%', 'err'); return; }
    const req = {};
    ['store_name', 'store_address', 'store_phone', 'receipt_footer', 'paper_mm_default', 'kasir_sound', 'backup_keep', 'backup_extra_dir', 'vat_enabled', 'vat_label'].forEach((k) => { req[k] = f[k]; });
    req.vat_rate_bp = String(bp);
    setBusy('save');
    try {
      await api.put('/admin/settings', req); toast('Pengaturan disimpan', 'ok');
      // Nama toko tampil di menu samping & judul tab: perbarui tanpa muat ulang.
      if (S.info && S.info.store) { S.info.store.name = f.store_name.trim(); window.dispatchEvent(new Event('posmekar:info')); }
    } catch (e) { failMsg(e); }
    setBusy('');
  };
  const upload = async (e) => {
    const file = e.target.files[0]; if (!file) return;
    const fd = new FormData(); fd.append('file', file);
    try { const r = await api.upload('/admin/settings/logo', fd); setLogo('data:image/png;base64,' + r.png_base64); toast('Logo disimpan', 'ok'); } catch (err) { failMsg(err); }
    e.target.value = '';
  };
  const delLogo = async () => {
    if (!(await confirmBox('Hapus logo', 'Struk dicetak tanpa logo.', 'Hapus', true))) return;
    try { await api.del('/admin/settings/logo'); setLogo(''); } catch (e) { failMsg(e); }
  };
  const backup = async () => {
    setBusy('bk');
    try { await api.post('/admin/backup'); setBk(await api.get('/admin/backup/status')); toast('Backup selesai', 'ok'); } catch (e) { failMsg(e); }
    setBusy('');
  };
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Pengaturan toko & struk" />
    <div class="grid items-start gap-4 xl:grid-cols-[1fr_auto]">
      <div class="grid gap-4">
        <${Card} title="Toko & struk">
          <label class="field"><span>Nama toko <${Tip} text="Tampil besar di layar kasir, admin, judul tab browser, dan di struk. Di bawahnya tertulis kecil: powered by POS Mekar." label="Nama toko" /></span><input name="store_name" class="input" value=${f.store_name} onInput=${set('store_name')} placeholder="mis. SAFARI MART" /></label>
          <label class="field"><span>Alamat</span><input name="store_address" class="input" value=${f.store_address} onInput=${set('store_address')} /></label>
          <label class="field"><span>Telepon</span><input name="store_phone" class="input" value=${f.store_phone} onInput=${set('store_phone')} /></label>
          <label class="field"><span>Pesan penutup struk</span><input name="receipt_footer" class="input" value=${f.receipt_footer} onInput=${set('receipt_footer')} /></label>
          <div class="grid gap-4 sm:grid-cols-2">
            <label class="field"><span>Lebar kertas untuk meja baru <${Tip} text="Meja yang sudah ada diubah di halaman Meja kasir." label="Lebar kertas" /></span><select name="paper_mm_default" class="input" value=${f.paper_mm_default} onChange=${set('paper_mm_default')}><option value="58">58 mm</option><option value="80">80 mm</option></select></label>
            <label class="field"><span>Bunyi kasir</span><select name="kasir_sound" class="input" value=${f.kasir_sound} onChange=${set('kasir_sound')}><option value="1">Nyala</option><option value="0">Mati</option></select></label></div>
          <div><b class="text-sm">Logo struk (PNG/JPG) <${Tip} text="Dicetak hitam putih seperti di pratinjau. Lebar akan disesuaikan." label="Logo struk" /></b>
            <div class="mt-2 flex gap-2"><label class="btn cursor-pointer">Unggah logo<input type="file" id="logo" accept="image/png,image/jpeg" class="hidden" onChange=${upload} /></label>
              ${!!logo && html`<${Button} variant="danger" id="dellogo" onClick=${delLogo}>Hapus logo<//>`}</div></div>
        <//>
        <${Card} title="PPN penjualan">
          <div class="grid gap-4 sm:grid-cols-2">
            <label class="field"><span>PPN penjualan</span><select name="vat_enabled" class="input" value=${f.vat_enabled} onChange=${set('vat_enabled')}><option value="0">Nonaktif</option><option value="1">Aktif</option></select></label>
            <label class="field"><span>Tarif (%)</span><input name="vat_rate" class="input" inputmode="decimal" value=${f.vat_rate} onInput=${set('vat_rate')} /></label></div>
          <label class="field"><span>Label di struk</span><input name="vat_label" maxlength="12" class="input" value=${f.vat_label} onInput=${set('vat_label')} /></label>
          <div class="msg msg-info" id="vatex">${vatEx}</div>
          <div class="text-sm text-ink-3">Harga di rak tetap belum termasuk PPN. Perubahan berlaku untuk transaksi berikutnya; transaksi lama memakai tarif saat itu.</div>
        <//>
        <${Card} title="Cadangan database">
          <dl class="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2"><dt class="text-ink-3">Terakhir</dt><dd class="font-semibold" id="bklast">${bk.last_time ? dateTime(bk.last_time) + ' · ' + bk.last_file : 'belum ada'}</dd>
            <dt class="text-ink-3">Berikutnya</dt><dd class="font-semibold">${bk.next_time ? dateTime(bk.next_time) : '-'} (otomatis tiap ${bk.every_hours} jam)</dd>
            <dt class="text-ink-3">Folder</dt><dd class="text-sm">${bk.dir}</dd><dt class="text-ink-3">Jumlah file</dt><dd class="font-semibold">${num(bk.count)}</dd></dl>
          ${bk.error && html`<div class="msg msg-err">${bk.error}</div>`}
          <div class="grid gap-4 sm:grid-cols-2">
            <label class="field"><span>Simpan berapa file terakhir</span><input name="backup_keep" class="input" value=${f.backup_keep} onInput=${set('backup_keep')} /></label>
            <label class="field"><span>Salin juga ke folder <${Tip} text="Mis. flashdisk D:\\backup. Boleh kosong." label="Salin ke folder" /></span><input name="backup_extra_dir" class="input" placeholder="D:\\backup" value=${f.backup_extra_dir} onInput=${set('backup_extra_dir')} /></label></div>
          <div><${Button} id="bknow" disabled=${busy === 'bk'} onClick=${backup}>Backup sekarang<//></div>
        <//>
        <div><${Button} variant="primary" id="save" disabled=${busy === 'save'} onClick=${save}>Simpan<//></div>
      </div>
      <${Card} title="Pratinjau struk" class="xl:sticky xl:top-0"><${ReceiptPreview} f=${f} logo=${logo} /><//>
    </div>
  </div>`;
}
