// Tailwind CSS v3.4.19 (CLI standalone). Tema Hangat & Ramah: semua warna dari variabel CSS
// format "R G B" di web/styles/input.css (salinan docs/03-design/tema/hangat-rgb.css).
// Build: scripts/build-css.sh (atau build-css.bat). Hasil web/shared/app.css di-commit.
const c = (n) => `rgb(var(--${n}) / <alpha-value>)`;

module.exports = {
  content: ['./web/**/*.{html,js}', '!./web/vendor/**'],
  // kelas yang disusun dinamis ('badge-' + kind)
  safelist: ['badge-promo', 'badge-ok', 'badge-warn', 'badge-err', 'badge-muted', 'msg-ok', 'msg-warn', 'msg-err', 'msg-info'],
  theme: {
    // Hanya jarak 4/8/12/16/24/32 (+0, px, dan ukuran tata letak tertentu).
    spacing: {
      0: '0', px: '1px', 1: '4px', 2: '8px', 3: '12px', 4: '16px', 6: '24px', 8: '32px',
      12: '48px', 14: '56px', 15: '60px', 90: '360px', 140: '560px',
    },
    colors: {
      transparent: 'transparent', current: 'currentColor', white: '#fff',
      ink: { DEFAULT: c('ink'), 2: c('ink-2'), 3: c('ink-3') },
      paper: c('paper'), canvas: c('canvas'),
      line: { DEFAULT: c('line'), 2: c('line-2'), strong: c('line-strong') },
      primary: { DEFAULT: c('primary'), hover: c('primary-hover'), soft: c('primary-soft'), ink: c('primary-ink') },
      success: { DEFAULT: c('success'), soft: c('success-soft'), ink: c('success-ink') },
      danger: { DEFAULT: c('danger'), soft: c('danger-soft') },
      warn: { ink: c('warn-ink'), soft: c('warn-soft'), line: c('warn-line') },
      info: { DEFAULT: c('info'), soft: c('info-soft') },
      focus: c('focus'),
      bar: { DEFAULT: c('bar'), ink: c('bar-ink') },
      select: c('select'),
    },
    fontFamily: { sans: ['Poppins', '"Segoe UI"', 'Tahoma', 'Arial', 'sans-serif'] },
    fontSize: {
      sm: ['var(--fs-sm)', '1.45'], base: ['var(--fs-base)', '1.45'], lg: ['var(--fs-lg)', '1.45'],
      xl: ['var(--fs-xl)', '1.3'], total: ['var(--fs-total)', '1.1'], display: ['var(--fs-display)', '1.05'],
    },
    borderRadius: { none: '0', DEFAULT: 'var(--radius)', lg: 'var(--radius-lg)', card: '20px', sm: '8px', full: '9999px', pill: 'var(--radius-pill)' },
    boxShadow: {
      none: 'none',
      1: '0 1px 2px rgb(var(--bar) / .06), 0 2px 6px rgb(var(--bar) / .06)',
      2: '0 2px 4px rgb(var(--bar) / .08), 0 8px 20px rgb(var(--bar) / .08)',
      3: '0 8px 24px rgb(var(--bar) / .16), 0 24px 48px rgb(var(--bar) / .12)',
      press: '0 3px 0 rgb(var(--primary-ink))',
      focus: '0 0 0 3px rgb(var(--focus) / .55)',
    },
    extend: {
      // ukuran elemen (bukan jarak): ikon, avatar, kolom kecil
      width: { 5: '20px', 7: '28px', 9: '36px', 10: '40px', 11: '44px', 16: '64px', 20: '80px' },
      height: { 'ctl-sm': 'var(--h-sm)', ctl: 'var(--hit)', 'ctl-lg': 'var(--h-lg)', 5: '20px', 7: '28px', 9: '36px', 10: '40px', 11: '44px', 16: '64px', 20: '80px' },
      inset: { 10: '40px' },
      minHeight: { 'ctl-sm': 'var(--h-sm)', ctl: 'var(--hit)', 'ctl-lg': 'var(--h-lg)', pay: '56px', act: '60px' },
      transitionTimingFunction: { DEFAULT: 'var(--ease)', out: 'var(--ease)', in: 'ease-in' },
      transitionDuration: { fast: 'var(--dur-fast)', DEFAULT: 'var(--dur)', slow: 'var(--dur-slow)' },
      keyframes: {
        'dlg-in': { from: { opacity: '0', transform: 'translateY(8px) scale(.98)' }, to: { opacity: '1', transform: 'none' } },
        'dlg-out': { from: { opacity: '1', transform: 'none' }, to: { opacity: '0', transform: 'translateY(4px) scale(.98)' } },
        'fade-in': { from: { opacity: '0' }, to: { opacity: '1' } },
        'fade-out': { from: { opacity: '1' }, to: { opacity: '0' } },
        'row-in': { from: { opacity: '0', transform: 'translateY(-6px)' }, to: { opacity: '1', transform: 'none' } },
        pulse1: { '0%,100%': { transform: 'scale(1)' }, '50%': { transform: 'scale(1.15)' } },
        'roll-in': { from: { opacity: '0', transform: 'translateY(40%)' }, to: { opacity: '1', transform: 'none' } },
        shake: { '0%,100%': { transform: 'none' }, '25%,75%': { transform: 'translateX(-4px)' }, '50%': { transform: 'translateX(4px)' } },
        'toast-in': { from: { opacity: '0', transform: 'translate(12px, 12px)' }, to: { opacity: '1', transform: 'none' } },
        'pop-in': { from: { opacity: '0', transform: 'scale(.9)' }, to: { opacity: '1', transform: 'none' } },
        'page-in': { from: { opacity: '0', transform: 'translateY(4px)' }, to: { opacity: '1', transform: 'none' } },
      },
      animation: {
        'dlg-in': 'dlg-in 180ms var(--ease) both', 'dlg-out': 'dlg-out 120ms ease-in both',
        'fade-in': 'fade-in 180ms var(--ease) both', 'fade-out': 'fade-out 120ms ease-in both',
        'row-in': 'row-in 160ms var(--ease) both', pulse1: 'pulse1 200ms var(--ease)',
        'roll-in': 'roll-in 180ms var(--ease) both', shake: 'shake 240ms ease-in-out',
        'toast-in': 'toast-in 200ms var(--ease) both', 'pop-in': 'pop-in 300ms var(--ease) both',
        'page-in': 'page-in 150ms var(--ease) both',
      },
    },
  },
  corePlugins: { container: false },
  plugins: [],
};
