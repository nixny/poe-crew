// Crew overlay page. Asks the app every second for new cards and shows them in the design of the crew cards
// (../../../../design/DESIGNREGELN.md): one corner, at most 5 cards, older ones dimmed, a growing death streak updates
// its card instead of stacking a new one. Each card plays the crew's own file for its occasion if there is one, else a
// built-in sound made in the page (WebAudio, the sounds of version 1). Cards and sounds go through one queue with the
// rules of version 1 (see "The queue" below).
// overlay-demo.html loads this file with <html data-demo>: then nothing is polled and the demo calls ovShow().
'use strict';

const SECRET = location.hash.slice(1);
let lastID = 0;
let seen = ''; // the app's count of changes at its last answer: the next one waits for something newer
let dict = {};
let fallback = {};

function t(key, vars) {
  let s = dict[key] ?? fallback[key] ?? key;
  if (vars) for (const [k, v] of Object.entries(vars)) s = s.split('{' + k + '}').join(String(v));
  return s;
}

// langFor is the language the app page shows: the one chosen in the app, else English (like app.js).
function langFor(chosen) { return chosen || 'en'; }
let langNow = '';

let lines = null; // the crew lines in this language (served by the app; the examples page has none)
let titleWords = {}; // the titles' names in this language

// Version 1's title icons on the sprite (design §34; the dashboard has the same table).
const TITLE_ICON = { arrow: 'pfeil', blob: 'geheim', bolt: 'blitz', calendar: 'kalender', camera: 'bild', castle: 'burg', chain: 'kette', check: 'check', clock: 'zeit',
  cloud: 'wolke', coffee: 'kaffee', coins: 'muenzen', comet: 'komet', compass: 'kompass', cross: 'kreuz', crown: 'krone', eye: 'auge', flame: 'flamme', gear: 'zahnrad',
  gem: 'edelstein', ghost: 'geist', hammer: 'hammer', house: 'haus', key: 'schluessel', map: 'map', meteor: 'meteor', moon: 'mond', mountain: 'berg', music: 'musik',
  pad: 'controller', pin: 'nadel', power: 'energie', question: 'suche', rocket: 'rakete', shield: 'schild', skull: 'tod', snail: 'schnecke', sparkle: 'funkeln',
  spk: 'ton', star: 'stern', stop: 'stopp', sun: 'sonne', swords: 'schwerter', tomb: 'grab', trophy: 'pokal', up: 'level', users: 'crew', warn: 'warn', wings: 'fluegel' };

async function loadLang(code) {
  langNow = code;
  const get = async (c) => { try { const r = await fetch('lang/' + c + '.json'); return r.ok ? await r.json() : {}; } catch (e) { return {}; } };
  if (!Object.keys(fallback).length) fallback = await get('en');
  dict = code && code !== 'en' ? await get(code) : fallback;
  // The titles' names (lang/titles/<lang>.json, the visible ones; a secret one comes named by its card).
  const words = async (c) => { try { const r = await fetch('lang/titles/' + c + '.json'); return r.ok ? await r.json() : {}; } catch (e) { return {}; } };
  titleWords = { ...(await words('en')), ...(code && code !== 'en' ? await words(code) : {}) };
  try { const r = await fetch('lines/' + (code === 'de' ? 'de' : 'en') + '.json'); lines = r.ok ? await r.json() : null; } catch (e) { lines = null; }
}

// lineText fills in a line the app decided (package triggers: pot, key, index) in this overlay's language. A crew's
// own line carries its text (as it was typed, in any language); its index is not in the language files.
function lineText(l) {
  if (!l || (!lines && !l.text)) return '';
  const R = (lines && lines.regeln) || {};
  const pick = (v) => (Array.isArray(v) ? v[l.idx] : v) || '';
  let s = '';
  if (l.text) s = (l.pot === 'roast' && l.prefix ? (R.roast_prefix || '') + ' ' : '') + l.text;
  else switch (l.pot) {
    case 'roast': s = (l.prefix ? (R.roast_prefix || '') + ' ' : '') + pick(lines.roast); break;
    case 'death': s = pick((lines.death || {})[l.key]); break;
    case 'gen': s = pick(lines.gen); break;
    case 'fix': s = (lines.fix || {})[l.key] || ''; break;
    case 'crew': s = pick(lines.crew); break;
    case 'crew_solo': s = pick(lines.crew_solo); break; // solo mode: nobody else to congratulate (design §85)
    case 'level': s = l.idx >= 0 && l.key ? pick((lines.level || {})[l.key]) : R.level_generic || ''; break;
    case 'streak': s = l.idx >= 0 ? pick(lines.streak) : R.streak_generic || ''; break;
  }
  const n = Number(l.n || 0).toLocaleString(langNow === 'de' ? 'de-DE' : 'en-US');
  return s.split('{Name}').join(l.name || '').split('{Zahl}').join(n).trim();
}

// ── Built-in sounds (version 1's synthesizer: bell, brass, whoosh, drum, wah, all with a little reverb) ──────────

let ac = null, master = null, rev = null, dest = null;

function initAudio() {
  if (!ac) {
    const A = window.AudioContext || window.webkitAudioContext;
    if (!A) return false;
    ac = new A();
    const comp = ac.createDynamicsCompressor();
    master = ac.createGain();
    master.gain.value = look.volume / 100;
    master.connect(comp);
    comp.connect(ac.destination);
    rev = ac.createConvolver(); // reverb: impulse response from decaying noise
    const len = ac.sampleRate * 2.4 | 0, b = ac.createBuffer(2, len, ac.sampleRate);
    for (let c = 0; c < 2; c++) { const d = b.getChannelData(c); for (let i = 0; i < len; i++) d[i] = (Math.random() * 2 - 1) * Math.pow(1 - i / len, 3.2); }
    rev.buffer = b;
    const rg = ac.createGain();
    rg.gain.value = 0.4;
    rev.connect(rg);
    rg.connect(master);
  }
  if (ac.state === 'suspended') ac.resume();
  return true;
}

// audioIdle sends the sound engine to sleep a while after the last sound (its reverb tail included): a running
// AudioContext computes its reverb all the time, also in silence, over the game (Mac measurement 22.12.).
let idleTimer = 0;
function audioIdle(ms) {
  clearTimeout(idleTimer);
  idleTimer = setTimeout(() => { if (ac && ac.state === 'running') ac.suspend(); }, ms + 3000);
}
function out(n, wet) { n.connect(dest || master); if (wet) { const g = ac.createGain(); g.gain.value = wet; n.connect(g); g.connect(rev); } }
const at = (s) => ac.currentTime + 0.03 + s;
function bell(f, s, d = 1.6, v = 0.16, wet = 0.5) {
  const T = at(s), g = ac.createGain();
  g.gain.setValueAtTime(0.0001, T); g.gain.exponentialRampToValueAtTime(v, T + 0.005); g.gain.exponentialRampToValueAtTime(0.0001, T + d); out(g, wet);
  for (const [m, a] of [[1, 1], [2.76, 0.4], [5.4, 0.18], [8.93, 0.07]]) {
    const o = ac.createOscillator(), og = ac.createGain(); o.frequency.value = f * m; og.gain.value = a; o.connect(og); og.connect(g); o.start(T); o.stop(T + d + 0.1);
  }
}
function brass(f, s, d = 0.4, v = 0.1, wet = 0.3) {
  const T = at(s), g = ac.createGain(), lp = ac.createBiquadFilter();
  lp.type = 'lowpass'; lp.Q.value = 1.5;
  lp.frequency.setValueAtTime(f * 1.2, T); lp.frequency.exponentialRampToValueAtTime(f * 7, T + 0.07); lp.frequency.exponentialRampToValueAtTime(f * 2.5, T + d);
  g.gain.setValueAtTime(0.0001, T); g.gain.exponentialRampToValueAtTime(v, T + 0.04); g.gain.setValueAtTime(v, T + d * 0.75); g.gain.exponentialRampToValueAtTime(0.0001, T + d + 0.2);
  lp.connect(g); out(g, wet);
  for (const c of [-7, 7]) { const o = ac.createOscillator(); o.type = 'sawtooth'; o.frequency.value = f; o.detune.value = c; o.connect(lp); o.start(T); o.stop(T + d + 0.25); }
}
function whoosh(s, d, f1, f2, v = 0.25, wet = 0.3, q = 1.2) {
  const T = at(s), len = Math.ceil(ac.sampleRate * d), b = ac.createBuffer(1, len, ac.sampleRate), x = b.getChannelData(0);
  for (let i = 0; i < len; i++) x[i] = Math.random() * 2 - 1;
  const src = ac.createBufferSource(), bp = ac.createBiquadFilter(), g = ac.createGain();
  src.buffer = b; bp.type = 'bandpass'; bp.Q.value = q; bp.frequency.setValueAtTime(f1, T); bp.frequency.exponentialRampToValueAtTime(f2, T + d);
  g.gain.setValueAtTime(0.0001, T); g.gain.exponentialRampToValueAtTime(v, T + d * 0.45); g.gain.exponentialRampToValueAtTime(0.0001, T + d);
  src.connect(bp); bp.connect(g); out(g, wet); src.start(T);
}
function drum(f, s, v = 0.7, d = 0.6) {
  const T = at(s), o = ac.createOscillator(), g = ac.createGain();
  o.frequency.setValueAtTime(f * 2.5, T); o.frequency.exponentialRampToValueAtTime(f, T + 0.09);
  g.gain.setValueAtTime(0.0001, T); g.gain.exponentialRampToValueAtTime(v, T + 0.004); g.gain.exponentialRampToValueAtTime(0.0001, T + d);
  o.connect(g); out(g, 0.25); o.start(T); o.stop(T + d + 0.1); whoosh(s, 0.09, 2500, 900, 0.18, 0.1, 0.6);
}
function wah(f, s, d, v = 0.13) {
  const T = at(s), o = ac.createOscillator(), lfo = ac.createOscillator(), lg = ac.createGain(), lp = ac.createBiquadFilter(), g = ac.createGain();
  o.type = 'sawtooth'; o.frequency.value = f; lfo.frequency.value = 5.5; lg.gain.value = f * 0.025; lfo.connect(lg); lg.connect(o.frequency);
  lp.type = 'lowpass'; lp.Q.value = 5; lp.frequency.setValueAtTime(f * 5, T); lp.frequency.exponentialRampToValueAtTime(f * 1.2, T + d);
  g.gain.setValueAtTime(0.0001, T); g.gain.exponentialRampToValueAtTime(v, T + 0.05); g.gain.setValueAtTime(v, T + d * 0.7); g.gain.exponentialRampToValueAtTime(0.0001, T + d);
  o.connect(lp); lp.connect(g); out(g, 0.35); o.start(T); lfo.start(T); o.stop(T + d + 0.1); lfo.stop(T + d + 0.1);
}
// pad: a soft, shimmering chord voice (three detuned oscillators, slow swell, gentle vibrato).
function pad(f, s, d, v = 0.05, wet = 0.8) {
  const T = at(s), g = ac.createGain(), lp = ac.createBiquadFilter(), lfo = ac.createOscillator(), lg = ac.createGain();
  lp.type = 'lowpass'; lp.frequency.value = f * 4;
  g.gain.setValueAtTime(0.0001, T); g.gain.exponentialRampToValueAtTime(v, T + d * 0.35); g.gain.setValueAtTime(v, T + d * 0.7); g.gain.exponentialRampToValueAtTime(0.0001, T + d);
  lfo.frequency.value = 5; lg.gain.value = f * 0.006; lfo.connect(lg);
  lp.connect(g); out(g, wet);
  for (const [type, dt] of [['sine', 0], ['triangle', -9], ['triangle', 9]]) {
    const o = ac.createOscillator(); o.type = type; o.frequency.value = f; o.detune.value = dt; lg.connect(o.frequency); o.connect(lp); o.start(T); o.stop(T + d + 0.1);
  }
  lfo.start(T); lfo.stop(T + d + 0.1);
}
function blip(f, s, d, v) {
  const T = at(s), o = ac.createOscillator(), g = ac.createGain();
  o.type = 'square'; o.frequency.value = f;
  g.gain.setValueAtTime(0.0001, T); g.gain.exponentialRampToValueAtTime(v, T + 0.01); g.gain.exponentialRampToValueAtTime(0.0001, T + d);
  o.connect(g); out(g, 0.2); o.start(T); o.stop(T + d + 0.05);
}
const N = { G3: 196, B6: 1975.5, B5: 987.8, D3: 146.8, F3: 174.6, A3: 220, C4: 261.6, E4: 329.6, G4: 392, A4: 440, C5: 523.3, E5: 659.3, G5: 784, C6: 1046.5, E6: 1318.5, G6: 1568, C7: 2093, E7: 2637 };

// streakSound grows with the streak: more hits, higher, a bigger chord, bells from 5 on (version 1's streak sound).
function streakSound(n) {
  const k = Math.min(Math.max(n, 2), 20), semi = Math.min(k, 10) * 2 - 4 + Math.max(0, k - 10), base = 196 * Math.pow(2, semi / 12);
  const hits = Math.min(k, 8), gap = Math.max(0.06, 0.17 - 0.011 * Math.min(k, 10)), lv = Math.min(k, 14);
  if (k >= 4) whoosh(0, 0.3 + 0.04 * Math.min(k, 12), 300, 2500 + 300 * Math.min(k, 14), 0.1 + 0.015 * lv, 0.3);
  for (let i = 0; i < hits; i++) { drum(55 + i * 6 + Math.min(k, 12) * 3, i * gap, 0.42 + 0.03 * lv, 0.35); brass(base * (1 + i * 0.1), i * gap, 0.11, 0.045 + 0.004 * lv, 0.25); if (k >= 12) drum(110 + i * 8, i * gap + gap / 2, 0.3, 0.2); }
  const T = hits * gap + 0.05, ch = [1, 1.26, 1.5, 2, 2.52, 3].slice(0, Math.min(2 + Math.floor(k / 2), 6));
  ch.forEach((m) => brass(base * m, T, 0.45 + 0.05 * lv, 0.04 + 0.003 * lv, 0.4)); drum(40 + Math.min(k, 12) * 2, T, 0.75, 0.9 + 0.04 * lv);
  if (k >= 15) ch.forEach((m) => brass(base * m / 2, T, 0.8 + 0.04 * lv, 0.035, 0.5));
  if (k >= 5) for (let i = 0; i < Math.min(k, 14); i++) bell(base * 4 * (1 + i * 0.05), T + 0.05 + i * 0.045, 0.9, 0.033, 0.6);
}

// mapSound: a small chime for a single map without dying, from 5 in a row a glitter that grows, a fanfare at every
// 25th in a row (25, 50, 75 …; nixny, 22.12.: every 25 maps instead of every 10, as the server's song).
const MAP_FEAST = 25;
function mapSound(n) {
  if (n < 5) { bell(N.E6, 0, 0.45, 0.05, 0.6); bell(1760, 0.1, 0.55, 0.05, 0.6); bell(N.E7, 0.22, 0.35, 0.04, 0.35); return; }
  const k = Math.min(n, 10), base = N.C5 * Math.pow(2, (k - 5) / 12);
  for (let i = 0; i < k; i++) bell(base * [1, 1.26, 1.5, 2][i % 4] * (1 + Math.floor(i / 4)), i * 0.07, 1.2, 0.06, 0.7);
  if (n % MAP_FEAST === 0) { [N.C4, N.E4, N.G4, N.C5].forEach((f) => brass(f, k * 0.07, 1.3, 0.06, 0.5)); drum(55, k * 0.07, 0.8, 1); }
}

// titleSound grows with the rarity: one bell (common) up to drums, brass and a rain of bells (mythic).
function titleSound(r) {
  if (r <= 0) { bell(N.G5, 0, 1.1, 0.07, 0.5); return; }
  if (r === 1) { bell(N.E5, 0, 1.3, 0.08, 0.6); bell(N.B5, 0.14, 1.5, 0.08, 0.6); return; }
  if (r === 2) { [N.C5, N.E5, N.G5, N.C6].forEach((f, i) => bell(f, i * 0.11, 1.6, 0.08, 0.6)); whoosh(0, 0.8, 1500, 6000, 0.05, 0.8, 2); return; }
  if (r === 3) {
    brass(N.G4, 0, 0.14, 0.08); brass(N.G4, 0.16, 0.14, 0.08); [N.C5, N.E5, N.G5].forEach((f) => brass(f, 0.34, 0.9, 0.06, 0.45));
    [N.C6, N.E6, N.G6, N.C7].forEach((f, i) => bell(f, 0.4 + i * 0.1, 1.8, 0.07, 0.7)); return;
  }
  // mythic: a magic swell, a harp-like run over two octaves, then a shimmering major-seventh chord with a deep bell
  whoosh(0, 1.1, 200, 9000, 0.09, 0.9, 3);
  const run = [N.C5, N.E5, N.G5, N.B5, N.C6, N.E6, N.G6, N.B6, N.C7];
  run.forEach((f, i) => bell(f, 0.5 + i * 0.06, 1.4, 0.05, 0.9));
  [N.C4, N.E4, N.G4, N.B4, N.E5].forEach((f) => pad(f, 0.9, 2.6, 0.035, 0.9));
  bell(N.C4 / 2, 0.95, 4, 0.12, 0.9); bell(N.C7, 1.05, 2.5, 0.05, 0.9); bell(N.G6, 1.2, 2.5, 0.04, 0.9);
}

const SOUNDS = {
  death: () => { drum(45, 0, 0.45, 1.2); bell(N.A3, 0.05, 3.2, 0.11, 0.7); bell(N.F3, 0.75, 3.5, 0.11, 0.7); brass(N.D3, 0.1, 1.2, 0.028, 0.5); brass(N.F3, 0.1, 1.2, 0.022, 0.5); },
  streak: (e) => streakSound(e.count || 2),
  level: (e) => {
    if ((e.level || 0) < 70) { bell(N.E6, 0, 1.2, 0.09, 0.5); bell(1975.5, 0.09, 1, 0.05, 0.5); return; }
    // from 70 every level counts: a power chord with drums, a rising whoosh and bright bells on top
    drum(55, 0, 0.8, 0.8); drum(55, 0.18, 0.6, 0.6); whoosh(0, 0.45, 300, 4000, 0.12, 0.3);
    [N.G3, N.D4, N.G4, N.B4].forEach((f) => brass(f, 0.18, 0.9, 0.06, 0.4));
    [N.G5, N.B5, N.D6, N.G6].forEach((f, i) => bell(f, 0.3 + i * 0.07, 1.4, 0.07, 0.6));
  },
  act: () => { drum(60, 0, 0.8, 0.7); [N.D3, N.D3 * 1.5, N.D3 * 2].forEach((f) => brass(f, 0.03, 0.7, 0.06, 0.4)); [N.C5, N.E5, N.G5, N.C6].forEach((f, i) => bell(f, 0.5 + i * 0.12, 1.6, 0.1, 0.6)); },
  map: (e) => mapSound(e.count || 1),
  record: () => { drum(70, 0, 0.6, 0.4); drum(70, 0.14, 0.6, 0.4); [N.C5, N.E5, N.G5, N.C6].forEach((f, i) => brass(f, 0.28 + i * 0.1, 0.25, 0.07, 0.4)); [N.C5, N.E5, N.G5, N.C6].forEach((f) => brass(f, 0.75, 1.1, 0.05, 0.5)); bell(N.E7, 0.8, 1.6, 0.06, 0.8); },
  title: (e) => titleSound(RARITIES.indexOf(e.rarity)),
  gong: () => { drum(40, 0, 0.6, 1.4); bell(N.A3 / 2, 0, 4, 0.14, 0.9); bell(N.A3, 0.02, 3, 0.06, 0.9); },
  crash: () => { wah(392, 0, 0.38); wah(370, 0.4, 0.38); wah(349.2, 0.8, 0.38); wah(329.6, 1.2, 1.1); },
  info: () => { bell(N.G5, 0, 0.8, 0.05, 0.4); },
  // version 1's endgame sounds: tier = rising arpeggio, unique = shimmering bells, deadly = dull blows, mile = bell chord
  tier: () => { [N.C4, N.E4, N.G4, N.C5].forEach((f, i) => brass(f, i * 0.11, 0.22, 0.07, 0.35)); bell(N.C6, 0.48, 1.4, 0.08, 0.6); },
  unique: () => { whoosh(0, 0.9, 600, 4200, 0.12, 0.5, 2); [N.E6, N.G6, N.C7, N.E7].forEach((f, i) => bell(f, 0.15 + i * 0.12, 1.3, 0.05, 0.8)); },
  deadly: () => { drum(50, 0, 0.7, 0.7); drum(46, 0.28, 0.7, 0.7); drum(40, 0.56, 0.8, 1.1); wah(220, 0.7, 0.8, 0.1); },
  mile: () => { [N.C5, N.E5, N.G5].forEach((f) => bell(f, 0, 2, 0.08, 0.7)); brass(N.C4, 0.05, 1.2, 0.04, 0.5); bell(N.C6, 0.5, 1.8, 0.06, 0.8); },
  crashstreak: (e) => mapSound((e.count || 2) + 3),
  // version 1: ascendancy = glittering arpeggio, overtook = whoosh up and two triumphant notes, overtaken = sad wah
  progress: () => { [N.C6, N.E6, N.G6, N.C7, N.E7, 3136].forEach((f, i) => bell(f, i * 0.06, 1.4, 0.06, 0.9)); whoosh(0, 0.8, 3000, 9000, 0.06, 0.8, 2); },
  overtook: () => { whoosh(0, 0.45, 300, 3500, 0.3); brass(N.E5, 0.32, 0.12, 0.09); brass(N.A4 * 2, 0.45, 0.5, 0.09); bell(N.E6, 0.45, 1.4, 0.08, 0.6); },
  overtaken: () => { whoosh(0, 0.45, 3500, 250, 0.3); wah(N.G4, 0.4, 0.38); wah(370, 0.8, 0.38); wah(349.2, 1.2, 0.38); wah(329.6, 1.6, 1.1); },
  error: () => { blip(220, 0, 0.12, 0.05); blip(196, 0.15, 0.2, 0.05); },
  // a copied item's price: two coins; without one, a single low note
  price: (e) => { if (!((e.price || {}).ex > 0)) return void bell(N.G4, 0, 0.7, 0.06, 0.3); bell(N.B6, 0, 0.5, 0.05, 0.25); bell(N.E7, 0.08, 1.1, 0.06, 0.35); },
};

// melody plays [note, beat, length in beats] with a voice; beat in seconds.
function melody(notes, beat, voice, off = 0) {
  for (const [f, b, l] of notes) if (f) voice(f, off + b * beat, l * beat);
}
const lead = (v) => (f, s, d) => brass(f, s, d * 0.9, v, 0.35);
const chime = (v) => (f, s, d) => bell(f, s, Math.max(0.6, d * 2), v, 0.6);
function beat(n, every, s = 0, f = 60) { for (let i = 0; i < n; i++) drum(f, s + i * every, i % 2 ? 0.35 : 0.55, 0.35); }

// The app's own songs (a few seconds each), until a crew uploads its own. Composed here, free of anyone's rights.
const SONGS = {
  death: () => { // slow minor march: what a milestone death sounds like
    const b = 0.32; beat(16, b, 0, 50);
    melody([[N.A3, 0, 1], [N.C4, 1, 1], [N.E4, 2, 2], [N.D4, 4, 1], [N.C4, 5, 1], [N.B3, 6, 2], [N.A3, 8, 1], [N.C4, 9, 1], [N.E4, 10, 1], [N.A4, 11, 1], [N.G4, 12, 1.5], [N.E4, 13.5, 0.5], [N.A3, 14, 2]], b, lead(0.07));
    [N.A3 / 2, N.E4 / 2, N.A3].forEach((f) => brass(f, 14 * b, 1.6, 0.05, 0.5));
    return 16 * b + 1.2;
  },
  nice: () => { // tod 69: a cheeky swing with a wink at the end
    const b = 0.22; for (let i = 0; i < 12; i++) drum(i % 2 ? 90 : 60, i * b * 1.5, 0.4, 0.25);
    melody([[N.E5, 0, 1], [N.G5, 1.5, 0.5], [N.A5, 2, 1], [N.G5, 3, 1], [N.E5, 4.5, 0.5], [N.D5, 5, 1], [N.E5, 6, 2], [N.C6, 9, 0.5], [N.A5, 9.5, 0.5], [N.G5, 10, 2]], b, lead(0.06));
    bell(N.E7, 12.5 * b, 1, 0.08, 0.5); bell(N.G6, 12.8 * b, 1.2, 0.06, 0.5);
    return 18 * b + 0.6;
  },
  level: () => { // rising, heroic major
    const b = 0.24; beat(12, b * 2, 0, 65);
    melody([[N.C4, 0, 1], [N.E4, 1, 1], [N.G4, 2, 1], [N.C5, 3, 2], [N.D5, 5, 1], [N.E5, 6, 1], [N.G5, 7, 2], [N.E5, 9, 1], [N.G5, 10, 1], [N.C6, 11, 3]], b, lead(0.07));
    [N.C6, N.E6, N.G6, N.C7].forEach((f, i) => bell(f, 11 * b + i * 0.08, 1.6, 0.06, 0.7));
    return 14 * b + 1;
  },
  act: () => { // fanfare
    const b = 0.26; drum(60, 0, 0.8, 0.7);
    melody([[N.D4, 0, 0.5], [N.D4, 0.5, 0.5], [N.D4, 1, 0.5], [N.A4, 1.5, 2], [N.G4, 4, 0.5], [N.A4, 4.5, 0.5], [N.B4, 5, 0.5], [N.D5, 5.5, 2.5]], b, lead(0.08));
    [N.D4, N.A4, N.D5].forEach((f) => brass(f, 5.5 * b, 1.4, 0.05, 0.5)); beat(8, b, 4 * b, 70);
    [N.D6, N.A6].forEach((f, i) => bell(f, 5.6 * b + i * 0.1, 1.8, 0.07, 0.7));
    return 8 * b + 1.2;
  },
  map: () => { // upbeat arpeggio over a running beat
    const b = 0.16; beat(24, b * 2, 0, 75);
    const arp = [N.C5, N.E5, N.G5, N.C6, N.G5, N.E5];
    for (let i = 0; i < 24; i++) bell(arp[i % 6] * (i >= 12 ? 1.335 : 1), i * b, 0.5, 0.05, 0.4);
    [N.C5, N.E5, N.G5, N.C6].forEach((f) => brass(f, 24 * b, 1.4, 0.05, 0.5)); drum(55, 24 * b, 0.8, 1.1);
    return 24 * b + 1.2;
  },
  crew: () => { // anthem: C F G C in big chords
    const b = 0.4; beat(16, b / 2 * 2, 0, 55);
    [[N.C4, N.E4, N.G4], [N.F3 * 2, N.A4, N.C5], [N.G4, N.B4, N.D5], [N.C5, N.E5, N.G5]].forEach((ch, i) => ch.forEach((f) => brass(f, i * 2 * b, 2 * b * 0.95, 0.045, 0.5)));
    melody([[N.E5, 0, 1], [N.G5, 1, 1], [N.A5, 2, 1], [N.C6, 3, 1], [N.B5, 4, 1], [N.D6, 5, 1], [N.C6, 6, 2]], b, chime(0.07));
    [N.C6, N.E6, N.G6, N.C7, N.E7].forEach((f, i) => bell(f, 8 * b + i * 0.09, 2, 0.06, 0.8));
    return 8 * b + 1.4;
  },
};
N.A5 = 880; N.D4 = 293.7; N.B3 = 246.9; N.D5 = 587.3; N.D6 = 1174.7; N.A6 = 1760; N.B4 = 493.9;

// voiceFor picks the voice that reads a line: an ordinary voice of the system in that language. The first voice of
// the language is not it everywhere: a browser on a Mac lists the joke voices first in English ("Albert", "Bad
// News" …), so on the examples page the announcer had "Anna" in German and "Albert" in English, who is 10 dB
// quieter; after switching to English it was not heard any more (nixny, 25.12.; that Albert was the reason is
// likely, not proven). The Mac's overlay window lists Samantha first and was right before. Best: a voice known as
// the system's ordinary one, then the system's own default, the right country. Only a voice on this computer: a
// browser's online voice (localService false) would send the line to Google or Microsoft (28.12.).
const VOICE_GOOD = /^(Samantha|Alex|Ava|Allison|Daniel|Karen|Anna|Petra|Markus|Microsoft|Google)\b/;
const VOICE_JOKE = /^(Albert|Bad News|Bahh|Bells|Boing|Bubbles|Cellos|Wobble|Good News|Jester|Organ|Superstar|Trinoids|Whisper|Zarvox|Fred|Junior|Kathy|Ralph|Eddy|Flo|Grandma|Grandpa|Reed|Rocko|Sandy|Shelley)\b/;
function voiceFor(lang, voices = speechSynthesis.getVoices()) {
  const want = lang === 'de' ? 'de-de' : 'en-us';
  let best = null, top = -99;
  for (const v of voices) {
    const l = String(v.lang || '').toLowerCase().replace('_', '-');
    if (!l.startsWith(lang) || v.localService === false) continue;
    const s = (VOICE_GOOD.test(v.name) ? 4 : 0) - (VOICE_JOKE.test(v.name) ? 8 : 0) + (v.default ? 3 : 0) + (l === want ? 2 : 0);
    if (s > top) { best = v; top = s; }
  }
  return best;
}
// The first question for the voices comes back empty, they are there a moment later: asked once now, the first line
// after a start is read by the chosen voice too (found by the Mac session, 25.12.).
if (window.speechSynthesis) speechSynthesis.getVoices();

// sayThen reads a line aloud in the card's language after a pause, then calls done (also when there is nothing to
// read, the sound is off or the voice never ends: at most 3 s plus a little per letter).
function sayThen(text, after, done) {
  if (!text || !window.speechSynthesis || look.muted || look.volume <= 0) { done(); return; }
  setTimeout(() => {
    const v = voiceFor(langNow);
    if (!v) { done(); return; } // left to itself the browser may take an online one
    let over = false;
    const end = () => { if (!over) { over = true; clearTimeout(cap); done(); } };
    const cap = setTimeout(end, Math.min(20000, 3000 + text.length * 90));
    const u = new SpeechSynthesisUtterance(text);
    u.volume = look.volume / 100;
    u.lang = langNow === 'de' ? 'de-DE' : 'en-US';
    u.voice = v;
    u.onend = end;
    u.onerror = end;
    speechSynthesis.speak(u);
  }, after);
}

// Song and sound lengths of version 1: a song holds everything until it is over (its length + 0.8 s, at most 45 s),
// a built-in sound takes 1.8 s. A crew's own sound holds the queue until its file ends; FILE_MAX only stops one that
// hangs. The server takes sounds up to 45 s (streak playlists, raised for a 35 s clip from version 1, 22.12.), so a
// whole one always plays.
const SONG_MAX = 45000, SONG_TAIL = 800, SOUND_MS = 1800, FILE_MAX = 46000;
const NOOP = { start() {}, songEnd() {}, end() {} };

// playFor plays a card's sound: the crew's own file for the occasion if there is one, else the built-in one. on.start
// when a song is heard, on.songEnd when it is over, on.end once sound and line are both over (always called once).
function playFor(e, on) {
  on = Object.assign({}, NOOP, on);
  if (e.sound) playFile(e, on); else builtIn(e, on);
}

function builtIn(e, on) {
  // no_std: the crew switched the app's sounds off (its setting; the GIFs have their own, no_std_gif). The card keeps
  // its time, but no sound of the app's is heard,
  // also not in place of a file of the crew's that did not start.
  const fn = e.no_std ? null : e.song ? SONGS[e.song] : SOUNDS[e.tone || e.kind];
  let secs = 0;
  if (fn && initAudio()) {
    try { secs = fn(e) || 0; } catch (err) { /* no sound: the card still shows */ }
    audioIdle(Math.max(secs * 1000, SOUND_MS * 2));
  }
  if (e.song) {
    on.start();
    setTimeout(() => { on.songEnd(); sayThen(e.say, SONG_TAIL, on.end); }, Math.min((secs || (e.no_std ? 1 : 5)) * 1000, SONG_MAX));
    return;
  }
  let left = 2; // the sound's time and the line, side by side
  const half = () => { if (--left === 0) on.end(); };
  setTimeout(half, SOUND_MS);
  sayThen(e.say, 1200, half);
}

// playFile plays the crew's own file for the occasion; if it cannot start, the built-in sound.
async function playFile(e, on) {
  let started = false;
  try {
    const r = await fetch('/api/p2p-blob/' + encodeURIComponent(e.sound), { headers: { 'X-PoeCrew-UI': SECRET } });
    if (!r.ok) throw new Error(String(r.status));
    const url = URL.createObjectURL(await r.blob());
    const a = new Audio(url);
    a.volume = look.volume / 100;
    let over = false;
    const end = () => {
      if (over) return;
      over = true;
      clearTimeout(cap);
      a.pause();
      URL.revokeObjectURL(url);
      if (e.song) on.songEnd();
      sayThen(e.say, e.song ? SONG_TAIL : 200, on.end); // the line after the crew's own file
    };
    const cap = setTimeout(end, e.song ? SONG_MAX : FILE_MAX);
    a.onplaying = () => { if (!started) { started = true; if (e.song) on.start(); } }; // the GIF comes with the song
    a.onended = end;
    a.onerror = () => { if (started) end(); };
    await a.play();
    started = true;
  } catch (err) { if (!started) builtIn(e, on); }
}

// ── Cards ───────────────────────────────────────────────────────────────────────────────────────────────────────

// Per kind: CSS class, icon, how long the card stays (ms). Text cards 7 s (shorter than version 1's 9 s: the queue
// keeps them coming one by one, so the stack stayed longer, Mac test 22.12.).
const KINDS = {
  death: { cls: 'tod', icon: 'tod', ms: 7000 }, streak: { cls: 'ser', icon: 'tod', ms: 7000 },
  level: { cls: 'lvl', icon: 'level', ms: 7000 }, act: { cls: 'akt', icon: 'akt', ms: 7000 },
  map: { cls: 'map', icon: 'map', ms: 7000 }, record: { cls: 'rec', icon: 'map', ms: 7000 },
  title: { cls: 'tit', icon: 'titel', ms: 7000 }, crash: { cls: 'crash', icon: 'absturz', ms: 7000 },
  crew: { cls: 'crew', icon: 'crew', ms: 7000 },
  ascend: { cls: 'ascend', icon: 'fluegel', ms: 7000 }, test: { cls: 'test', icon: 'zahnrad', ms: 12000 }, overtake: { cls: 'overtake', icon: 'rakete', ms: 7000 },
  price: { cls: 'price', icon: 'muenzen', ms: 9000 },
  info: { cls: 'info', icon: 'ton', ms: 4000 }, error: { cls: 'err', icon: 'warn', ms: 10000 },
};
const GIF_MS = 18000, MAX_CARDS = 5, RARITIES = ['G', 'S', 'E', 'L', 'M'];

function el(tag, cls, text) {
  const n = document.createElement(tag);
  if (cls) n.className = cls;
  if (text !== undefined) n.textContent = text;
  return n;
}
function icon(name, cls) {
  const s = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  s.setAttribute('class', 'i' + (cls ? ' ' + cls : ''));
  const u = document.createElementNS('http://www.w3.org/2000/svg', 'use');
  u.setAttribute('href', '#i-' + name);
  s.appendChild(u);
  return s;
}

// avatar: the player's picture if the app has one, else the initials on a colour of their own.
function avatar(e) {
  const a = el('span', 'av');
  if (e.avatar) { a.style.backgroundImage = 'url("' + String(e.avatar).replace(/["\\]/g, '') + '")'; return a; }
  if (e.pic && /^[0-9a-f]{64}$/.test(e.pic)) picInto(a, e.pic);
  const name = e.name || '?';
  a.textContent = name.replace(/[^\p{L}\p{N}]/gu, '').slice(0, 2).toUpperCase() || '?';
  let h = 0;
  for (const c of name) h = (h * 31 + c.codePointAt(0)) % 360;
  a.style.backgroundColor = 'hsl(' + h + ' 55% 72%)';
  return a;
}

// picInto puts a player's picture (a crew file, fetched with the page secret) on an avatar; the initials stay
// underneath until it is there.
const pics = {};
function picInto(a, sum) {
  const set = (u) => { a.style.backgroundImage = 'url("' + u + '")'; a.textContent = ''; a.style.color = 'transparent'; };
  if (pics[sum]) return set(pics[sum]);
  fetch('/api/p2p-blob/' + sum, { headers: { 'X-PoeCrew-UI': SECRET } }).then((r) => (r.ok ? r.blob() : null))
    .then((b) => { if (b) { pics[sum] = URL.createObjectURL(b); set(pics[sum]); } }).catch(() => {});
}

// Solo mode (e.solo, on every card made there): the words that speak of a crew have a form without one (design §85).
// Only these milestones have one; "15 maps without dying" and "all in the endgame" do not come alone.
const SOLO_MILES = ['level', 'maps'];

// sentence is the card's one line; the app may send its own text (records), else it comes from the language file.
function sentence(e, p) {
  if (e.text) { p.textContent = e.text; return; }
  switch (e.kind) {
    case 'death': case 'streak': p.textContent = e.area ? t('overlay.c.death_in', { area: e.area }) : t('overlay.c.death'); break;
    case 'level': p.textContent = t('overlay.c.level', { level: e.level }); break;
    case 'act': p.textContent = t('overlay.c.act_' + (e.part || 'act'), { act: e.count }); break;
    case 'map':
      if (e.msg === 'mile') p.textContent = t('overlay.c.mile_' + e.part + (e.solo && SOLO_MILES.includes(e.part) ? '_solo' : ''), { n: e.num });
      else if (e.msg) p.textContent = t('overlay.c.map_' + e.msg, { n: e.num, tier: e.num, map: e.area || '' });
      else p.textContent = (e.count || 1) > 1 ? t('overlay.c.map', { n: e.count }) : t('overlay.c.map_one');
      break;
    case 'record':
      if (e.msg === 'best' || e.msg === 'best_tie') p.textContent = t('overlay.c.' + e.msg + (e.with ? '_with' : e.solo && e.msg === 'best' ? '_solo' : ''), { name: e.with || '', map: e.area || '', time: mmss(e.num) }); // equalled: with a name it is somebody else's time (design §92)
      else if (e.msg === 'crown' || e.msg === 'crown_tie') p.textContent = t('overlay.c.' + e.msg, { crown: t('overlay.crown.' + e.part), names: e.area || '' });
      break;
    case 'ascend': p.textContent = t('overlay.c.ascend', { class: e.area || '' }); break;
    case 'test': p.textContent = t('overlay.c.test', { file: e.area || '' }); break;
    case 'overtake': p.textContent = t('overlay.c.' + e.msg, { names: e.area || '' }); break;
    case 'crash': p.textContent = t('overlay.c.crash'); break;
    case 'crew': p.textContent = t(e.solo ? 'overlay.c.crew_solo' : 'overlay.c.crew', { n: e.count }); break;
    case 'title': {
      const [before, after] = t('overlay.c.title').split('{title}');
      const r = RARITIES.includes(e.rarity) ? e.rarity : 'G';
      // The name in the player's language (by its id); version 1's name for a secret one or an unknown id.
      p.append(before || '', el('span', 'rt r-' + r, titleWords['title.' + e.title_id] || e.title || '?'), after || '');
      break;
    }
  }
}

function mmss(s) { s = Math.max(0, s | 0); return Math.floor(s / 60) + ':' + String(s % 60).padStart(2, '0'); }

const GIF_FILE = /^([0-9a-f]{64}|std:[a-z0-9-]{1,60})$/;

// giphyPic fetches a GIF from Giphy by its id (the moving WebP, else the small GIF: version 1's choice) and resolves
// to an address for this window. It is fetched and not named as the picture's address: for a GIF that is gone Giphy
// answers "not found" with a picture of its own, and that would be shown as if it were the crew's GIF.
async function giphyPic(id) {
  for (const f of ['giphy.webp', '200w.gif']) {
    try {
      const r = await fetch('https://media.giphy.com/media/' + id + '/' + f, { signal: AbortSignal.timeout(8000), credentials: 'omit', referrerPolicy: 'no-referrer' });
      if (r.ok) return URL.createObjectURL(await r.blob());
    } catch (e) { /* the other version, or none */ }
  }
  throw new Error('gone');
}

// gifBox shows the crew's GIF, or the built-in animation when the occasion has none of the crew's own.
function gifBox(e) {
  const g = el('div', 'gifp');
  if (e.gif && e.gif !== 'builtin') {
    g.classList.add('load');
    const img = new Image();
    img.alt = '';
    img.onload = () => g.classList.remove('load');
    img.onerror = () => { img.remove(); g.classList.remove('load'); if (e.no_std_gif) g.hidden = true; else confetti(g, e); }; // no_std_gif: the crew switched the app's GIFs off, so no animation of the app's either
    const giphy = /^giphy:([A-Za-z0-9]{5,40})$/.exec(e.gif);
    // A file of the crew's (its fingerprint) or of the starter pack ("std:<id>"): fetched from the app with the page secret.
    const own = (ref) => fetch('/api/p2p-blob/' + encodeURIComponent(ref), { headers: { 'X-PoeCrew-UI': SECRET } }).then((r) => (r.ok ? r.blob() : Promise.reject()))
      .then((b) => { img.src = URL.createObjectURL(b); });
    if (GIF_FILE.test(e.gif)) {
      own(e.gif).catch(() => img.onerror());
    } else if (giphy) {
      // A GIF the crew keeps by its Giphy id: fetched from Giphy itself, as version 1 did (nixny, 27.12.). The window
      // keeps what it fetched, so only the first time needs the network. The card never waits for it: if no version
      // comes within eight seconds, or Giphy has none, the built-in animation stands there.
      // nixny, 27.12.: where a GIF from Giphy does not come, one of the free standard GIFs shows (gif_alt, chosen by
      // the app for the occasion); the built-in animation only if that fails too.
      giphyPic(giphy[1]).then((u) => { img.src = u; }).catch(() => (GIF_FILE.test(e.gif_alt || '') ? own(e.gif_alt) : Promise.reject())).catch(() => img.onerror());
    } else {
      img.src = e.gif;
    }
    g.appendChild(img);
  } else {
    confetti(g, e);
  }
  g.append(el('span', 'gtag', 'GIF'));
  // "the app's standard song" only where that plays: with the crew's own song (e.sound) the line said the wrong thing
  // at every 69th, 100th and song level (found by the Mac session, 24.12.).
  const name = e.gifName || (e.song && !e.sound ? '♪ ' + t('overlay.song_builtin') : '');
  if (name) g.append(el('span', 'gname', name));
  return g;
}
const GIF_LOOK = { // colours of the pieces; up: they rise instead of falling
  death: ['#FF5A4E', '#6b7287', '#9AA6C4', '#D20202'], streak: ['#FF5A4E', '#6b7287', '#9AA6C4', '#D20202'],
  crew: ['#FF5A4E', '#F7C767', '#75B7FF', '#7EE0A8'], level: ['#7EE0A8', '#F7C767', '#F7E0AF', '#7EE0A8'],
  act: ['#7EE0A8', '#F7C767', '#F7E0AF', '#75B7FF'], map: ['#75B7FF', '#F7C767', '#F7E0AF', '#4C7BD6'],
  record: ['#FF5A4E', '#F7C767', '#FFF0EA', '#D20202'],
};
function confetti(g, e) {
  const rc = { G: '#C9CED8', S: '#75B7FF', E: '#B98CFF', L: '#FFC23D', M: '#FF5A4E' }[e.rarity] || '#F7C767';
  const cols = e.kind === 'title' ? [rc, '#F7E0AF', rc, '#ffffff'] : GIF_LOOK[e.kind] || ['#FF5A4E', '#F7C767', '#75B7FF', '#F7E0AF'];
  if (e.kind === 'level' || e.kind === 'title') g.classList.add('up');
  for (let i = 0; i < 9; i++) {
    const c = el('i');
    c.style.cssText = '--x:' + (8 + i * 10) + '%;--c:' + cols[i % 4] + ';--d:' + (1.5 + (i * 7 % 6) / 10) + 's;--w:-' + (i * 0.17).toFixed(2) + 's';
    g.appendChild(c);
  }
  g.appendChild(icon(e.kind === 'record' ? 'krone' : (KINDS[e.kind] || KINDS.info).icon, 'gico'));
}

// priceCard is the card of a copied item (itemcheck.go): its name, below it large what it is worth, on the right the last
// days, below which league that is: hardcore has prices of its own. It is an add-on's card, so it has a look of its own (worth.css).
function priceCard(e, card) {
  const x = e.price || { how: 'empty' }, n = x.stack || 1, priced = x.how === 'exchange' || x.how === 'unique', tr = priced && x.trend;
  const mk = el('span', 'mk'), ob = el('div', 'ob');
  mk.appendChild(icon(KINDS.price.icon));
  if (x.name) ob.append(el('b', 'pn', x.name + (n > 1 ? ' ×' + n.toLocaleString(langNow === 'de' ? 'de-DE' : 'en-US') : '')));
  if (priced) {
    ob.append(el('b', 'pw', itemWorth(x, n, langNow)));
    const more = [n > 1 && t('overlay.price.each', { worth: itemWorth(x, 1, langNow) }), x.thin && t('prices.thin'), x.old && t('overlay.price.old')].filter(Boolean).join(' · ');
    for (const line of [more, x.league]) if (line) ob.append(el('span', 'ps', line));
  } else ob.append(el('p', '', t('overlay.price.' + x.how)));
  card.append(mk, ob);
  if (tr) {
    const way = el('div', ('kurs ' + trendCls(tr.change)).trim());
    way.append(trendLine(tr, 96, 28), el('b', '', t(tr.in === 'ex' ? 'trend.in_ex' : 'trend.days', { change: signedPct(tr.change, langNow, true), n: tr.points.length })));
    card.append(way);
  }
  // What goes on from here, only while the app has the key: Enter to the trade site, the crafting key to the helper.
  const foot = el('div', 'pk'), cap = (k, text, cls) => { const s = el('span', cls); s.append(el('kbd', '', k), text); foot.append(s); };
  if (e.enter) cap('Enter', t(x.offers ? 'overlay.price.offers' : 'overlay.price.trade'), 'ent');
  if (e.craft_key) cap(keyText(e.craft_key), t('overlay.price.craft'));
  if (foot.firstChild) card.append(foot);
  return card;
}

function buildCard(e, noGif) {
  const k = KINDS[e.kind] || KINDS.info;
  const card = el('div', 'oc2 ' + k.cls);
  card.dataset.kind = e.kind;
  card.dataset.who = e.name || '';
  if (e.kind === 'title') card.classList.add('r-' + (RARITIES.includes(e.rarity) ? e.rarity : 'G'));
  if (e.key) { // a notice of the app: its text from the language file
    e.head = t('overlay.info.' + e.key + '_head', { key: keyText(e.arg || '') });
    e.text = t('overlay.info.' + e.key + '_text', { key: keyText(e.arg || '') });
  }
  if (e.kind === 'price') return priceCard(e, card);
  if (e.kind === 'info' || e.kind === 'error') {
    const mk = el('span', 'mk');
    mk.appendChild(icon(k.icon));
    const ob = el('div', 'ob');
    if (e.kind === 'error') { const oh = el('div', 'oh'); oh.append(el('b', '', e.head || '')); ob.append(oh, el('p', '', e.text || '')); }
    else { const p = el('p'); if (e.head) p.append(el('b', '', e.head), ' · '); p.append(e.text || ''); ob.append(p); }
    card.append(mk, ob);
    return card;
  }
  const oav = el('span', 'oav');
  oav.appendChild(avatar(e));
  // The character's level, a small plate at the picture (nixny, 30.12.: "level passiv anzeigen ohne rahmen").
  if (e.level >= 1 && e.level <= 100) { oav.classList.add('mitlv'); oav.append(el('b', 'alv', String(Math.floor(e.level)))); }
  const ob = el('div', 'ob');
  const oh = el('div', 'oh');
  const mk = el('span', 'mk');
  const rar = RARITIES.includes(e.rarity) ? e.rarity : 'G';
  if (e.kind === 'title') { // the title's own icon; its rarity is the extra line
    const ti = TITLE_ICON[e.icon] || e.icon; // version 1's icon name from the card, or a sprite name (examples)
    mk.appendChild(icon(/^[a-z0-9-]{1,20}$/.test(ti || '') ? ti : k.icon));
  } else {
    mk.appendChild(icon(k.icon));
  }
  oh.append(mk, el('b', '', e.name || ''));
  const p = el('p');
  sentence(e, p);
  ob.append(oh, p);
  if (e.kind === 'title' && !e.note) ob.append(el('em', '', t('rarity.' + rar))); // as any extra line (design §69)
  else if (e.note) ob.append(el('em', '', e.note));
  card.append(oav, ob);
  const badge = badgeFor(e);
  if (badge) card.append(badge);
  if (e.gif && !noGif) { card.classList.add('gif'); card.append(gifBox(e)); }
  return card;
}

function badgeFor(e) {
  if (e.kind === 'record') { const b = el('span', 'obadge red'); b.appendChild(icon('krone')); return b; }
  if ((e.kind === 'streak' || e.kind === 'map' || e.kind === 'crash') && e.count > 1) return el('span', 'obadge', '×' + e.count);
  if ((e.kind === 'death' || e.kind === 'crew') && e.milestone) return el('span', 'obadge', '#' + e.milestone);
  return null;
}

let corner = 'tr';
function stack() {
  let s = document.getElementById('ovl');
  if (!s) { s = el('div', 'ovl ' + corner); s.id = 'ovl'; document.body.appendChild(s); }
  return s;
}
function setCorner(c) {
  if (!['tr', 'tl', 'br', 'bl', 'tc', 'bc'].includes(c)) c = 'tr';
  corner = c;
  stack().className = 'ovl ' + c;
}

const dropPrice = () => document.querySelectorAll('.oc2.price').forEach(drop);

function drop(card) {
  if (!card || card.classList.contains('out')) return;
  clearTimeout(card._timer);
  card.classList.add('out');
  setTimeout(() => card.remove(), 460);
}
function keep(card, ms) {
  clearTimeout(card._timer);
  card._timer = setTimeout(() => drop(card), ms);
}

// ovShow puts a card on the stack at once and plays its sound (the examples page, the app's notices).
function ovShow(e, silent) {
  const card = place(e, true);
  if (!silent && !look.muted && !e.silent) playFor(e);
  return card;
}

// place puts a card on the stack; a death streak of the same player updates the running card. force: room is made
// (the oldest card goes); else null when there is no room (5 cards, or the stack would be higher than 85 % of the
// window) and the card waits, and the GIF is left out (the queue adds it when the song is heard).
function place(e, force) {
  if (!e.note) { // the extra line of the found occasions
    if (e.kind === 'act' && e.first) e.note = t('overlay.c.act_first');
    else if (e.kind === 'act' && e.part === 'act' && e.count >= 2) e.note = t('overlay.c.act_boss', { act: e.count - 1 });
    else if (e.kind === 'record' && e.msg === 'best' && e.was) e.note = t('overlay.c.best_was', { time: mmss(e.was) });
    else if (e.kind === 'record' && e.msg === 'crown' && e.area) e.note = t('overlay.c.crown_was', { names: e.area });
    else if (e.kind === 'crash' && e.msg && e.msg !== 'error') e.note = t('overlay.c.crash_' + e.msg);
  }
  if (e.line && !e.say) { // a line decided by the app: shown as the extra line and read aloud
    const text = lineText(e.line);
    if (text) { if (!e.no_say) e.say = text; e.note = e.note || text; } // no_say: the player switched reading aloud off
  }
  const s = stack();
  const live = [...s.querySelectorAll('.oc2:not(.out):not(.fest)')];
  const k = KINDS[e.kind] || KINDS.info;
  const ms = e.gif && force ? GIF_MS : k.ms;
  if (e.kind === 'streak' || (e.kind === 'map' && e.count > 1)) {
    const same = e.kind === 'map' ? ['map'] : ['streak', 'death'];
    const run = live.find((c) => same.includes(c.dataset.kind) && c.dataset.who === (e.name || ''));
    if (run) { // renewed where it stands, and it moves to the bottom
      const fresh = buildCard(e, !force);
      fresh.style.animation = 'none';
      run.remove();
      live.filter((c) => c !== run).forEach((c) => c.classList.add('dim'));
      s.appendChild(fresh);
      void fresh.offsetWidth;
      fresh.classList.add('bump');
      keep(fresh, ms);
      return fresh;
    }
  }
  if (!force && live.length >= MAX_CARDS) return null;
  const card = buildCard(e, !force);
  s.appendChild(card);
  if (!force && live.length && s.getBoundingClientRect().height > window.innerHeight * 0.85) { card.remove(); return null; }
  live.forEach((c) => c.classList.add('dim'));
  if (force) {
    const all = [...s.querySelectorAll('.oc2:not(.out):not(.fest)')];
    if (all.length > MAX_CARDS) drop(all[0]);
    fit(s, card);
  }
  keep(card, ms);
  return card;
}
// fit takes the oldest cards away at once while the stack is taller than the overlay window (GIF cards are high),
// so the newest card is never cut off.
function fit(s, newest) {
  for (;;) {
    const live = [...s.querySelectorAll('.oc2:not(.fest)')].filter((c) => c !== newest);
    if (!live.length || s.getBoundingClientRect().height <= window.innerHeight - 32) return;
    clearTimeout(live[0]._timer);
    live[0].remove();
  }
}

// showNet shows that the crew's way over Tailscale is gone, as long as the app says so (overlaynet.go): 'gone' = no
// exchange is possible, 'slow' = the crew's meeting point on Discord carries it meanwhile, '' = all is well (nixny,
// 23.12.: a notice in the overlay "die auch bleibt", "das man bescheid weiß probleme tailscale läuft nicht und
// deswegen sync nicht möglich"). It is the error card with .fest: first in the stack, so it stands at the edge of
// the screen, and it is not one of the cards the stack counts, dims or drops. It sounds once, when it comes. When
// only the words change (the meeting point came or went) the card stays as it is: built anew it would come in and
// glow again (the design, §62).
let netCard = null, netShown = '';
function showNet(state) {
  if (state !== 'gone' && state !== 'slow') state = '';
  if (state === netShown) return;
  netShown = state;
  if (!state) { if (netCard) drop(netCard); netCard = null; return; }
  const e = { kind: 'error', head: t('overlay.net.head'), text: t('overlay.net.' + state) };
  if (netCard) { netCard.querySelector('.ob p').textContent = e.text; return; }
  netCard = buildCard(e);
  netCard.classList.add('fest');
  stack().prepend(netCard);
  if (!look.muted) playFor(e);
}

// ── The queue (version 1's rules) ───────────────────────────────────────────────────────────────────────────────
// One queue for every card: a card shows when its sound is due, so nothing sounds over anything else, with 0.4 s
// between two sounds (0.3 s between cards without sound). A song holds the queue until it is over, then its line.
// The GIF shows only once its song is heard (not with the sound off): then its card stands alone, nothing new comes
// until the song is over, and it leaves 1.5 s after. At most 12 cards wait: the oldest without a GIF go first. A new
// streak card takes the place of the player's waiting one. A card that waited longer than 150 s is skipped.
const Q = [], Q_MAX = 12, Q_GAP = 400, Q_QUICK = 300, Q_OLD = 150000, Q_STUCK = 150000, GIF_AFTER = 1500;
// A GIF stays at least this long (ms from when its song began), also with the short built-in songs (version 1's
// songs ran 30–45 s, so its GIF stood that long; Mac test 22.12.: "GIFs were longer").
const GIF_MIN = 12000;
let qBusy = false;

function enqueue(e) {
  e._at = Date.now();
  if (!e._keep && (e.kind === 'streak' || (e.kind === 'map' && e.count > 1))) {
    const same = e.kind === 'map' ? ['map'] : ['streak', 'death'];
    const i = Q.findIndex((w) => same.includes(w.kind) && (w.name || '') === (e.name || '') && !w.song && !w.milestone);
    if (i >= 0) { Q[i] = e; return; }
  }
  while (Q.length >= Q_MAX) {
    const i = Q.findIndex((w) => !w.gif);
    Q.splice(i >= 0 ? i : 0, 1);
  }
  Q.push(e);
  qRun();
}

function qRun() {
  if (qBusy || !Q.length) return;
  qBusy = true;
  const e = Q.shift();
  let done = false;
  const next = (gap) => {
    if (done) return;
    done = true;
    clearTimeout(stuck);
    setTimeout(() => { qBusy = false; qRun(); }, gap); // the gap belongs to the card before
  };
  const stuck = setTimeout(() => next(0), Q_STUCK); // never held for good
  present(e, next);
}

// present waits for room, shows the card and plays its sound; next goes on with the queue.
function present(e, next) {
  if (Date.now() - e._at > Q_OLD) { next(0); return; }
  const card = place(e, false);
  if (!card) { setTimeout(() => present(e, next), 250); return; }
  // A GIF without a song is the media page's "test" of a GIF: it shows at once, also while the sound is off. (It
  // waited for a song that never came, and the test showed a card without a picture; found by the Mac session, 24.12.)
  if (e.kind === 'test' && e.gif && !e.song && !card.classList.contains('gif')) {
    card.classList.add('gif');
    card.append(gifBox(e));
    keep(card, GIF_MS);
  }
  if (look.muted || look.volume <= 0 || e.silent) { next(Q_QUICK); return; }
  let gifUntil = 0, gifAt = 0;
  // A GIF whose card has no song (the crew emptied the song list, or switched the app's sounds off and has no song of
  // its own): it comes with the card and stays its time, the next card waits. Only while the overlay's sound is on:
  // without it no GIF shows, as with a song. (nixny, 28.12.: "wenn man jeden song gelöscht hat und der pool leer ist
  // soll das gif trotzdem kommen".)
  if (e.gif && !e.song && e.kind !== 'test' && card.isConnected && !card.classList.contains('gif')) {
    stack().querySelectorAll('.oc2:not(.out)').forEach((c) => { if (c !== card && c.dataset.kind !== 'price') drop(c); }); // it stands alone, but for what the player has just asked for
    card.classList.remove('dim');
    card.classList.add('gif');
    card.append(gifBox(e));
    keep(card, GIF_MIN);
    gifUntil = Date.now() + GIF_MIN + 460;
  }
  playFor(e, {
    start() {
      if (!e.gif || !card.isConnected || card.classList.contains('gif')) return;
      stack().querySelectorAll('.oc2:not(.out)').forEach((c) => { if (c !== card && c.dataset.kind !== 'price') drop(c); }); // it stands alone, but for what the player has just asked for
      card.classList.remove('dim');
      card.classList.add('gif');
      card.append(gifBox(e));
      keep(card, SONG_MAX + 10000);
      gifAt = Date.now();
    },
    songEnd() {
      if (!card.classList.contains('gif')) return;
      const stay = Math.max(GIF_AFTER, GIF_MIN - (Date.now() - gifAt));
      keep(card, stay);
      gifUntil = Date.now() + stay + 460;
    },
    end() { setTimeout(() => next(Q_GAP), Math.max(0, gifUntil - Date.now())); },
  });
}

// order puts the cards of one death in version 1's order: the player's own song, then the crew milestone, then
// the 35 announcement.
function order(evs) {
  for (let i = 0; i + 1 < evs.length; i++) {
    const a = evs[i], b = evs[i + 1];
    if (a.kind === 'death' && a.tone === 'gong' && b.kind === 'crew' && a.name === b.name) { evs[i] = b; evs[i + 1] = a; i++; }
  }
  return evs;
}

// ── Example cards (the examples page and the app's test button) ─────────────────────────────────────────────

// demoEvents returns the events behind one button; several events play one after the other (a streak grows).
const DEMO_LEVEL = { Kai: 24, Jonas: 38, Tim: 57, Mara: 72, Sven: 88, Ida: 96, Lena: 100 };
const demoEvents = (key) => demoOf(key).map((e) => ({ level: DEMO_LEVEL[e.name], ...e }));
function demoOf(key) {
  const area = t('overlay.demo.area');
  switch (key) {
    case 'death': return [{ kind: 'death', name: 'Jonas', area }];
    case 'streak': return [2, 3, 4, 5].map((n) => ({ kind: 'streak', name: 'Tim', area, count: n, note: t('overlay.demo.s' + n) }));
    case 'level': return [{ kind: 'level', name: 'Lena', level: 42 }];
    case 'level70': return [{ kind: 'level', name: 'Lena', level: 86 }];
    case 'map1': return [{ kind: 'map', name: 'Mara', count: 1 }];
    case 'mapstreak': return [21, 22, 23, 24, 25].map((n) => n < MAP_FEAST
      ? { kind: 'map', name: 'Mara', count: n, note: t('overlay.demo.n_map') }
      : { kind: 'map', name: 'Mara', count: n, note: t('overlay.demo.n_map'), song: 'map', gif: 'builtin' });
    case 'm35': return [{ kind: 'death', name: 'Jonas', area, milestone: 35, tone: 'gong', note: t('overlay.demo.line_m35'), say: t('overlay.demo.line_m35') }];
    case 's69': return [{ kind: 'death', name: 'Jonas', area, milestone: 69, song: 'nice', gif: 'builtin', note: t('overlay.demo.line_69'), say: t('overlay.demo.line_69') }];
    case 's100': return [{ kind: 'death', name: 'Sven', area, milestone: 100, song: 'death', gif: 'builtin', note: t('overlay.demo.line_100'), say: t('overlay.demo.line_100') }];
    case 'slevel': return [{ kind: 'level', name: 'Lena', level: 35, song: 'level', gif: 'builtin', note: t('overlay.demo.line_level'), say: t('overlay.demo.line_level') }];
    case 'sact': return [{ kind: 'act', name: 'Kai', count: 3, song: 'act', gif: 'builtin', note: t('overlay.demo.n_act') }];
    case 'screw': return [{ kind: 'crew', name: 'Ida', count: 250, milestone: 250, song: 'crew', gif: 'builtin', note: t('overlay.demo.line_crew'), say: t('overlay.demo.line_crew') }];
    case 'record': return [{ kind: 'record', name: 'Mara', text: t('overlay.demo.rec_text'), note: t('overlay.demo.rec_note') }];
    case 'crash': return [{ kind: 'crash', name: 'Jonas', note: t('overlay.demo.crash_note') }];
    case 'info': return [{ kind: 'info', head: t('overlay.demo.info_head'), text: t('overlay.demo.info_text') }];
    case 'error': return [{ kind: 'error', head: t('overlay.demo.err_head'), text: t('overlay.demo.err_text') }];
    // the queue: two songs right after each other; a song and three cards behind it; a streak growing during a song
    case 'q2songs': return [...demoEvents('s100'), ...demoEvents('slevel')];
    case 'qsongtext': return [...demoEvents('s69'), { kind: 'death', name: 'Jonas', area }, { kind: 'level', name: 'Lena', level: 42 }, { kind: 'map', name: 'Mara', count: 1 }];
    case 'qstreak': return [...demoEvents('screw'), ...[2, 3, 4].map((n) => ({ kind: 'streak', name: 'Tim', area, count: n, note: t('overlay.demo.s' + n), _delay: n * 1500 - 2000 }))];
  }
  if (key.startsWith('title-')) return [{ kind: 'title', name: 'Lena', title: t('overlay.demo.title_name'), rarity: key.slice(6), icon: 'zeit' }];
  return [];
}

// showExample puts the example cards of one key in the queue (a growing streak shows every step; the queue examples
// keep version 1's rules and arrive after their _delay).
function showExample(key) {
  // What was asked for last comes next: examples still waiting go, else the full queue drops cards and a song comes minutes later.
  if (!key.startsWith('q')) for (let i = Q.length - 1; i >= 0; i--) if (Q[i]._keep) Q.splice(i, 1);
  demoEvents(key).forEach((e) => {
    if (!key.startsWith('q')) e._keep = true;
    if (e._delay) setTimeout(() => enqueue(e), e._delay); else enqueue(e);
  });
}

// ovKey is an overlay key in use (the app sends them, the player may choose them), as this system shows keys: ⌥⌘O
// on a Mac, Shift+F8 elsewhere.
function ovKey(which) {
  const mac = /Mac/.test(navigator.platform || navigator.userAgent);
  const v = (look.keys || {})[which] || { show: mac ? 'Alt+Cmd+O' : 'Shift+F8', sound: mac ? 'Alt+Cmd+M' : 'Shift+F9', menu: mac ? 'Alt+Cmd+P' : 'Shift+F10' }[which];
  return v ? keyText(v, mac) : '';
}
function keyText(v, mac = /Mac/.test(navigator.platform || navigator.userAgent)) {
  if (!mac) return v.split('+').map((p) => keyWord(p, langNow)).join('+');
  const sym = { Ctrl: '⌃', Alt: '⌥', Shift: '⇧', Cmd: '⌘' };
  return v.split('+').map((p) => sym[p] || keyWord(p, langNow)).join('');
}

// ── Settings from the app (corner, size, opacity, volume; Shift+F8 hides, Shift+F9 mutes) ───────────────────────

const look = { corner: 'tr', size: 100, opacity: 100, volume: 80, muted: false, hidden: false, known: false };

function applyLook(d) {
  if (d.corner === undefined) return;
  const before = { ...look };
  Object.assign(look, { corner: d.corner, size: d.size || 100, opacity: d.opacity || 100, volume: d.volume || 80,
    muted: !!d.muted, hidden: !!d.hidden, keys: d.keys || look.keys, copies: !!d.copies });
  if (look.corner !== corner) setCorner(look.corner);
  const s = stack();
  // Set only on a change: the page asks every second, and a style written anew makes the page lay out again.
  if (look.size !== before.size || !before.known) {
    s.style.zoom = String(look.size / 100);
    s.style.setProperty('--pgross', String(Math.max(1, 85 / look.size))); // an item's card is there to be read: it stays large enough (worth.css)
    s.classList.toggle('eng', look.size < 85);
  }
  if (look.opacity !== before.opacity || !before.known) s.style.opacity = String(look.opacity / 100);
  if (master && look.volume !== before.volume) master.gain.value = look.volume / 100;
  if (window.crewKlick) crewKlick.set({ sound: !!d.ui_sound && !look.muted, haptic: false, volume: look.volume / 100 });
  if (!before.known) { // the first answer: no notices for how things already were
    look.known = true;
    s.style.display = look.hidden ? 'none' : '';
    drawMenu(d.menu || {}); drawCraft(d.craft); // its key may be what opened this window: there at once, not a second later
    return;
  }
  if (look.hidden !== before.hidden) {
    s.style.display = '';
    ovShow({ kind: 'info', key: look.hidden ? 'hidden' : 'shown', arg: ovKey('show') }, true);
    clearTimeout(applyLook.hideTimer);
    if (look.hidden) applyLook.hideTimer = setTimeout(() => { if (look.hidden) s.style.display = 'none'; }, 2500);
  }
  if (look.muted !== before.muted) ovShow({ kind: 'info', key: look.muted ? 'muted' : 'sound', arg: ovKey('sound') }, true);
  if (look.muted && window.speechSynthesis) speechSynthesis.cancel();
  drawMenu(d.menu || {});
  drawCraft(d.craft); // craftcard.js
}

// drawMenu shows the overlay menu (Shift+F10) over the stack: ↑↓ choose a row, ←→ change it, Enter, Esc closes. With
// m.glance it is the other card instead (Shift+F6): rows that fold out to a quick look, one at a time (glance.js).
const MENU_ROWS = ['volume', 'size', 'opacity', 'sounds', 'corner', 'defaults', 'dashboard', 'app'];
const GLANCE_ROWS = ['char', 'level', 'gear', 'skills', 'tree', 'item'];
// menuGuide says large how the menu's keys work: ↑ ↓, ← →, Enter and Esc, with these texts.
function menuGuide(texts) {
  const foot = el('div', 'omg');
  ['↑ ↓', '← →', 'Enter', 'Esc'].forEach((caps, i) => {
    const ks = el('span', 'omk');
    for (const k of caps.split(' ')) ks.append(el('kbd', '', k));
    foot.append(ks, el('span', '', t('overlay.menu.g_' + texts[i])));
  });
  return foot;
}
// menuSound lets both menus be heard (nixny, 30.12.: "die overlay menüs, beide brauchen vertonung") with the app's own
// sounds for a press (klick.js), so they follow its switch for them, the overlay's mute key and its volume. It goes by
// what has changed: a key that does nothing makes no sound.
function menuSound(m, v) {
  const now = { open: !!m.open, glance: !!m.glance, fold: m.fold || '', what: [m.who || '', m.act || 0, m.set || 0].join(), level: m.level || 0, page: (m.page || []).join(), row: m.row,
    values: [v.volume, v.size, v.opacity].join(), corner: v.corner, muted: !!v.muted };
  const was = menuSound.was || { open: false };
  menuSound.was = now;
  const other = (k) => now[k] !== was[k], defaults = !m.glance && MENU_ROWS[m.row] === 'defaults';
  const kind = !menuSound.on && now.open && m.sound ? m.sound // the window was made again for this key (windows.go menuKey)
    : m.sound && now.open && (other('values') || other('corner')) ? '' // the old window, about to go: the new one plays it
    : other('open') || now.open && other('glance') ? (now.open ? 'main' : 'back')
    : !now.open ? ''
    : now.glance ? (other('what') ? 'tap' : other('fold') ? (now.fold ? 'tap' : 'back') : other('level') ? 'step' : other('page') ? 'nav' : other('row') ? 'nav' : '')
    : other('values') || other('corner') || other('muted') ? (defaults ? 'ok' : other('muted') ? (now.muted ? 'off' : 'on') : other('corner') ? 'nav' : 'step')
    : other('row') ? 'nav' : '';
  menuSound.on = true;
  if (kind && window.crewKlick) crewKlick.play(kind);
}
function drawMenu(m) {
  drawMenu.m = m;
  menuSound(m, m.look || look);
  let box = document.getElementById('omenu');
  const s = stack();
  if (!m.open) {
    if (box) { box.remove(); glanceOver(); }
    drawMenu.was = '';
    s.classList.remove('menuopen');
    return;
  }
  if (!box) { box = el('div', 'omenu'); box.id = 'omenu'; document.body.appendChild(box); }
  if (!drawMenu.soon) drawMenu.soon = setTimeout(() => { drawMenu.soon = 0; poll(); }, m.glance && (GLANCE_ROWS[m.row] === 'char' || !m.none && GLANCE_ROWS[m.row] === 'level') ? 40 : 150); // open: its keys show at once, and levels that run by (glance.go holdLevel)
  const v = m.look || look; // tried out in the assistant (m.look): what the keys change is only shown
  if (m.glance) { G.want = '&level=' + (m.level || 0) + '&act=' + (m.act || 0) + '&who=' + encodeURIComponent(m.who || ''); glanceOf('head'); glanceOf('build'); if (m.fold === 'item') glanceOf('item'); }
  const now = JSON.stringify([m, v.corner, v.size, v.opacity, v.volume, v.muted, look.corner, look.keys, langNow, G.v, innerHeight]);
  if (now === drawMenu.was) return;
  box.className = 'omenu ' + look.corner + (m.glance ? ' addon' : '');
  box.lang = langNow; // long names break where the language allows it
  s.classList.add('menuopen');
  if (m.glance) { drawGlance(box, m); drawMenu.was = now; return; }
  G.box = null; // coming back, the glance is made anew: what was not on the page could not be painted
  const val = { volume: v.volume + ' %', size: v.size + ' %', opacity: v.opacity + ' %',
    sounds: t(v.muted ? 'overlay.menu.off' : 'overlay.menu.on'), corner: { tr: '↗', tl: '↖', br: '↘', bl: '↙', tc: '↑', bc: '↓' }[v.corner] || '↗' };
  const rows = MENU_ROWS.map((r, i) => {
    const row = el('div', 'omr' + (i === m.row ? ' on' : ''));
    row.append(el('span', '', t('overlay.menu.' + r)), el('b', '', val[r] !== undefined ? val[r] : 'Enter'));
    return row;
  });
  let foot = el('div', 'omf', t('overlay.menu.keys', { menu: ovKey('menu') }));
  if (m.look || m.guide) foot = menuGuide(['pick', 'change', 'enter', 'close']); // the first time it is opened, also in the assistant
  box.replaceChildren(el('div', 'omh', t('overlay.menu.title')), ...rows, foot);
  drawMenu.was = now; // drawn: only then
}

// ── Polling the app ─────────────────────────────────────────────────────────────────────────────────────────────

async function poll() {
  if (poll.busy) return; // the open menu asks more often: never two at once, or a card came twice
  poll.busy = true;
  try {
    const r = await fetch('/api/overlay/events?wait=' + seen + '&after=' + lastID, { headers: { 'X-PoeCrew-UI': SECRET } });
    const d = await r.json();
    if (d.lang !== undefined && langFor(d.lang) !== langNow) await loadLang(langFor(d.lang)); // follows a change in the app
    applyLook(d);
    if (!d.enter) document.querySelectorAll('.oc2.price .ent').forEach((n) => n.remove()); // the game has the key again
    showNet(d.net || '');
    for (const e of order(d.events || [])) {
      lastID = Math.max(lastID, e.id);
      if (e.kind === 'example') showExample(e.example);
      else if (e.kind === 'info' || e.kind === 'error' || e.kind === 'price') { // the app's notices and what a key asked for do not wait
        if (e.kind === 'price') dropPrice(); // the next item takes the place of the one before
        ovShow(e);
      }
      else enqueue(e);
    }
    lastID = Math.max(lastID, d.last || 0); // one left out because something newer has come counts too
    seen = d.seen ?? '';
  } catch (e) { /* the app is restarting: try again */ } finally { poll.busy = false; }
  if (!poll.soon && document.querySelector('.oc2.price:not(.out)')) poll.soon = setTimeout(() => { poll.soon = 0; poll(); }, 150); // who copies one item copies the next: its card should not wait for the next second
}

if (!document.documentElement.hasAttribute('data-demo')) {
  (async function start() {
    stack();
    // Skip cards that were queued before this window opened (e.g. after a restart by the watchdog).
    try {
      const r = await fetch('/api/overlay/events?after=0', { headers: { 'X-PoeCrew-UI': SECRET } });
      const d = await r.json();
      for (const e of d.events || []) lastID = Math.max(lastID, e.id);
      await loadLang(langFor(d.lang));
      applyLook(d);
    } catch (e) { await loadLang('en'); }
    setInterval(poll, 1000);
  })();
}
