// Overlay examples (overlay-demo.html): a button per kind of card; each shows the card and plays its built-in sound.
// The example cards themselves (demoEvents) live in overlay.js: the app's test button shows them in the real overlay.
'use strict';

// An act has no button of its own up here: in the game it always comes with its song and GIF (below, "sact").
const KEYS = ['death', 'streak', 'level', 'level70', 'map1', 'mapstreak', 'record', 'crash', 'info', 'error'];
const SONG_KEYS = ['m35', 's69', 's100', 'slevel', 'sact', 'screw']; // songs and lines, with the GIF of their occasion
const QUEUE_KEYS = ['q2songs', 'qsongtext', 'qstreak']; // the queue's rules: through the overlay's real queue
const COLOR = { death: '#FF3B4B', streak: '#FF3B4B', level: '#4CF29A', level70: '#4CF29A', map1: '#5AAEFF',
  mapstreak: '#5AAEFF', record: '#FFC23D', crash: '#AEB8DC', info: '#AEB8DC', error: '#F7C767',
  q2songs: '#F7C767', qsongtext: '#F7C767', qstreak: '#F7C767',
  m35: '#FF3B4B', s69: '#FF3B4B', s100: '#FF3B4B', slevel: '#4CF29A', sact: '#4CF29A', screw: '#FF3B4B' };

let timers = [];
function stopAll() { timers.forEach(clearTimeout); timers = []; Q.length = 0; }

// play shows the button's events, 1.9 s apart (a streak step needs that long to be heard).
function play(key, offset = 0) {
  const evs = demoEvents(key);
  evs.forEach((e, i) => timers.push(setTimeout(() => ovShow(e), offset + i * 1900)));
  return evs.length * 1900;
}

// playIcon is the design's play mark from the page's sprite (icons, no arrow characters).
function playIcon() {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('class', 'i');
  svg.setAttribute('aria-hidden', 'true');
  const use = document.createElementNS('http://www.w3.org/2000/svg', 'use');
  use.setAttribute('href', '#i-play');
  svg.appendChild(use);
  return svg;
}

function render() {
  document.documentElement.lang = langNow;
  document.title = 'Crew · ' + t('overlay.demo.title');
  document.getElementById('h').textContent = t('overlay.demo.title');
  document.getElementById('lead').textContent = t('overlay.demo.lead');
  document.getElementById('scene').textContent = t('overlay.demo.scene');
  document.getElementById('l_lang').textContent = t('overlay.demo.lang');
  document.getElementById('l_corner').textContent = t('overlay.demo.corner');
  document.getElementById('all').replaceChildren(playIcon(), t('overlay.demo.all'));
  document.querySelectorAll('#langs button').forEach((b) => b.setAttribute('aria-pressed', String(b.dataset.lang === langNow)));
  document.body.classList.toggle('pright', corner.endsWith('l'));
  // The design's position grid: six fields, top and bottom, each named for screen readers and as a tooltip.
  document.querySelectorAll('#corners button').forEach((b) => {
    b.setAttribute('aria-pressed', String(b.dataset.c === corner));
    b.setAttribute('aria-label', t('overlay.corner_' + b.dataset.c));
    b.title = t('overlay.corner_' + b.dataset.c);
  });
  const box = document.getElementById('kinds');
  box.textContent = '';
  const keyButton = (key) => {
    const b = document.createElement('button');
    b.style.setProperty('--ec', COLOR[key]);
    b.append(t('overlay.demo.k_' + key), playIcon());
    b.onclick = () => { stopAll(); play(key); };
    return b;
  };
  for (const key of KEYS) {
    const b = document.createElement('button');
    b.style.setProperty('--ec', COLOR[key]);
    b.append(t('overlay.demo.k_' + key), playIcon());
    b.onclick = () => { stopAll(); play(key); };
    box.appendChild(b);
    if (key === 'record') { // the title in each rarity, after the record
      const row = document.createElement('div');
      row.className = 'rar';
      for (const r of RARITIES) {
        const rb = document.createElement('button');
        rb.className = 'r-' + r;
        rb.style.color = 'var(--rc)';
        rb.textContent = t('rarity.' + r);
        rb.title = t('overlay.demo.k_title') + ' · ' + t('rarity.' + r);
        rb.onclick = () => { stopAll(); play('title-' + r); };
        row.appendChild(rb);
      }
      box.appendChild(row);
    }
  }
  const head = document.createElement('h2');
  head.textContent = t('overlay.demo.songs');
  box.appendChild(head);
  for (const key of SONG_KEYS) box.appendChild(keyButton(key));
  const qhead = document.createElement('h2');
  qhead.textContent = t('overlay.demo.queue');
  box.appendChild(qhead);
  for (const key of QUEUE_KEYS) {
    const b = keyButton(key);
    b.onclick = () => { stopAll(); showExample(key); };
    box.appendChild(b);
  }
}

document.getElementById('langs').onclick = async (ev) => {
  const b = ev.target.closest('button');
  if (!b) return;
  await loadLang(b.dataset.lang);
  try { localStorage.setItem('ovdemo.lang', b.dataset.lang); } catch (e) { /* private window */ }
  render();
};
document.getElementById('corners').onclick = (ev) => {
  const b = ev.target.closest('button');
  if (!b) return;
  setCorner(b.dataset.c);
  render();
};
document.getElementById('all').onclick = () => {
  stopAll();
  let off = 0;
  for (const key of [...KEYS, 'title-L', 'title-M', ...SONG_KEYS]) off += play(key, off) + (SONG_KEYS.includes(key) ? 11000 : 1200);
};

(async function start() {
  stack();
  let lang = new URLSearchParams(location.search).get('lang');
  try { lang = lang || localStorage.getItem('ovdemo.lang'); } catch (e) { /* private window */ }
  await loadLang(lang === 'de' ? 'de' : 'en');
  render();
})();
