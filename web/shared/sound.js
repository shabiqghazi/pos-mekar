// Bunyi pendek (Web Audio) untuk kasir: 'error' dan 'done'. Bisa dimatikan per meja.
let audioCtx = null;
let soundOn = true;
export function setSound(on) { soundOn = !!on; }
function tone(freq, start, dur, type) {
  const ctx = audioCtx;
  const o = ctx.createOscillator();
  const g = ctx.createGain();
  o.type = type || 'square';
  o.frequency.value = freq;
  g.gain.setValueAtTime(0.0001, ctx.currentTime + start);
  g.gain.exponentialRampToValueAtTime(0.25, ctx.currentTime + start + 0.01);
  g.gain.exponentialRampToValueAtTime(0.0001, ctx.currentTime + start + dur);
  o.connect(g).connect(ctx.destination);
  o.start(ctx.currentTime + start);
  o.stop(ctx.currentTime + start + dur + 0.02);
}
export function beep(kind) {
  if (!soundOn) return;
  try {
    audioCtx = audioCtx || new (window.AudioContext || window.webkitAudioContext)();
    if (kind === 'error') { tone(330, 0, 0.18, 'square'); tone(220, 0.2, 0.28, 'square'); }
    else if (kind === 'done') { tone(660, 0, 0.12, 'sine'); tone(990, 0.12, 0.2, 'sine'); }
  } catch (e) { /* tanpa suara */ }
}
