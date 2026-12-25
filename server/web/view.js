// Crew viewer page. Reads the crew's data with the token from the URL every 15 seconds while the page is
// visible (a phone in the pocket polls nothing) and hands it to the view (view-ansicht.js, the design session's).
// Read-only; the link can be revoked in the dashboard.
'use strict';

const token = location.pathname.split('/').pop();
const q = new URLSearchParams(location.search);
const EVERY = 15000;
let dict = {};
let fallback = {};
let timer = 0;
let revoked = false;
let view = null;

function t(key, vars) {
  let s = dict[key] ?? fallback[key] ?? key;
  if (vars) for (const [k, v] of Object.entries(vars)) s = s.split('{' + k + '}').join(String(v));
  return s;
}

async function tick() {
  let d;
  try {
    const r = await fetch('/api/v2/obs/' + encodeURIComponent(token), { cache: 'no-store' });
    if (r.status === 404) { view.note('revoked'); revoked = true; stop(); return; }
    if (!r.ok) throw new Error(String(r.status));
    d = await r.json();
  } catch (e) {
    view.note('offline'); // the last data stays shown
    return;
  }
  view.note('');
  view.update(d);
  if (d.crew) document.title = d.crew + ' – Crew';
}

function stop() { clearInterval(timer); timer = 0; }
function go() { if (!timer && !revoked) { tick(); timer = setInterval(tick, EVERY); } }

(async function start() {
  const get = async (c) => { try { const r = await fetch('/lang/' + c + '.json'); return r.ok ? await r.json() : {}; } catch (e) { return {}; } };
  fallback = await get('en');
  const want = (q.get('lang') || navigator.language || 'en').slice(0, 2).toLowerCase().replace(/[^a-z]/g, '');
  dict = want === 'en' ? fallback : await get(want);
  document.documentElement.lang = want;
  view = crewView(document.getElementById('view'), { lang: want, t, logo: '/logo.svg' });
  document.addEventListener('visibilitychange', () => (document.hidden ? stop() : go()));
  if (!document.hidden) go();
})();
