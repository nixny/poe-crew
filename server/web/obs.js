// Crew OBS view. Polls the crew's data every 4 seconds with the token from the URL and hands it to the view
// (obs-ansicht.js, the design session's), which draws the chosen building blocks. Read-only; the token can be
// revoked in the dashboard at any time.
'use strict';

const token = location.pathname.split('/').pop();
const q = new URLSearchParams(location.search);
const show = (q.get('show') || 'stats,feed').split(',');
let dict = {};
let fallback = {};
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
    if (r.status === 404) { view.status(t('obs.revoked')); return; }
    if (!r.ok) return;
    d = await r.json();
  } catch (e) { return; } // network hiccup: keep what is shown
  view.status('');
  view.update(d);
}

(async function start() {
  const get = async (c) => { try { const r = await fetch('/lang/' + c + '.json'); return r.ok ? await r.json() : {}; } catch (e) { return {}; } };
  fallback = await get('en');
  const lang = (q.get('lang') || 'en').replace(/[^a-z]/g, '');
  dict = lang === 'en' ? fallback : await get(lang);
  view = crewObs(document.getElementById('obs'), { show, sek: +q.get('sek') || 10, lang, t });
  tick();
  setInterval(tick, 4000);
})();
