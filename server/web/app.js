// Crew dashboard, version 2 prototype.
//
// One small single-page app without frameworks and without styling. Pages are chosen by the URL hash
// (#/crew, #/profile, …). Everything the user reads comes from the language files in lang/ through t(),
// so a new language is just a new JSON file. Content from users is always inserted as text, never as HTML.
'use strict';

// ── State ─────────────────────────────────────────────────────────────────────

const S = {
  info: null,     // /api/v2/info: version, login methods, links
  me: null,       // /api/v2/me, or null when logged out
  lang: 'en',
  dict: {},       // current language
  fallback: {},   // English, used for keys a language does not have yet
  langs: [],      // available languages [{code, name}]
  slots: {},      // media slots per kind
};

// ── Helpers ───────────────────────────────────────────────────────────────────

// t translates a key and fills {placeholders}. Missing keys fall back to English, then to the key itself.
// Singular: if vars.n is 1 and the language has "<key>#one", that text is used ("1 file" instead of "1 files").
function t(key, vars) {
  let s;
  if (vars && Number(vars.n) === 1) s = S.dict[key + '#one'] ?? S.fallback[key + '#one'];
  s = s ?? S.dict[key] ?? S.fallback[key] ?? key;
  if (vars) for (const [k, v] of Object.entries(vars)) s = s.split('{' + k + '}').join(String(v));
  return s;
}

// h builds an element. attrs may contain properties (onclick, value, …); kids are nodes or text.
// One click, one action (as in the app's window): while what a control started still runs, more clicks on it do
// nothing, also when the page was drawn again meanwhile (the control is known by its kind and its words).
const clicksRunning = new Set();
function oneAtATime(el, fn) {
  return (e) => {
    const key = el.tagName + '|' + el.className + '|' + (el.id || el.getAttribute('aria-label') || el.textContent);
    if (clicksRunning.has(key)) { if (e && e.preventDefault) e.preventDefault(); return undefined; }
    const r = fn(e);
    if (r && typeof r.then === 'function') {
      clicksRunning.add(key);
      el.setAttribute('aria-busy', 'true');
      const done = () => { clicksRunning.delete(key); el.removeAttribute('aria-busy'); };
      r.then(done, done);
    }
    return r;
  };
}

// LINK is what a link on these pages may point to: a place on this page, a path of this address, or a web page.
// Addresses come from players (build links) and from the server (source, support); nothing else is ever a link.
const LINK = /^(#|\/(?!\/)|https?:\/\/)/;
// webLink gives a player's own link only if it is a web page (https), as the server and the app check it on saving:
// in a crew without a server the link arrives from another player's app unchecked.
const webLink = (u) => (typeof u === 'string' && /^https:\/\//.test(u) ? u : '');
function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === 'onclick' && typeof v === 'function') el.onclick = oneAtATime(el, v);
    else if (k.startsWith('on') || k === 'value' || k === 'checked' || k === 'selected') el[k] = v;
    else if (k === 'href' && !LINK.test(v)) continue; // an address of another kind is no link at all
    else el.setAttribute(k, v === true ? '' : v);
  }
  for (const kid of kids.flat(Infinity)) if (kid !== null && kid !== undefined && kid !== false) el.append(kid);
  return el;
}

// api calls the server. Returns {ok, status, data}. Errors carry data.error (a code translated via err.*).
async function api(method, path, body, rawBody, contentType) {
  const opt = { method, headers: {} };
  if (method !== 'GET') opt.headers['X-PoeCrew'] = '1';
  if (rawBody !== undefined) {
    opt.body = rawBody;
    if (contentType) opt.headers['Content-Type'] = contentType;
  } else if (body !== undefined) {
    opt.body = JSON.stringify(body);
    opt.headers['Content-Type'] = 'application/json';
  }
  let res;
  try { res = await fetch(path, opt); } catch (e) { return { ok: false, status: 0, data: { error: 'network' } }; }
  if (method === 'GET' && path.startsWith('/api/')) noteCopy(res.headers.get('X-PoeCrew-Copy'));
  let data = {};
  try { data = await res.json(); } catch (e) { /* not JSON */ }
  // The sign-in ran out while the page was open: say so on the sign-in page instead of a head that still shows the
  // player and pages that stay empty.
  if (res.status === 401 && S.me && !path.startsWith('/auth/')) {
    S.me = null;
    S.expired = true;
    if (location.hash !== '#/login') location.hash = '#/login'; else render();
  }
  return { ok: res.ok, status: res.status, data };
}

// noteCopy follows whether the app's dashboard shows its kept copy because the server cannot be reached
// (X-PoeCrew-Copy: when it was fetched): then a quiet line under the header says so (design .offbar, §10); it goes
// as soon as fresh data comes.
function noteCopy(at) {
  if (at) { if (!S.offline || at < S.offline) S.offline = at; } else S.offline = null;
  offBar();
}
function offBar() {
  const top = document.getElementById('top');
  if (!top) return;
  const old = top.querySelector('.offbar');
  if (!S.offline) { if (old) old.remove(); return; }
  const d = new Date(S.offline);
  const today = d.toDateString() === new Date().toDateString();
  const when = today ? d.toLocaleTimeString(S.lang, { hour: '2-digit', minute: '2-digit' })
    : d.toLocaleString(S.lang, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
  const bar = h('div', { class: 'offbar', role: 'status' }, ic('offline', 's'),
    h('span', {}, h('b', {}, t('off.title')), ' · ', t('off.since', { t: when })),
    h('a', { class: 'lnk', href: '#', onclick: async (e) => {
      e.preventDefault();
      await fetch('/local/sync', { method: 'POST', headers: { 'X-PoeCrew': '1' } }).catch(() => {});
      render();
    } }, t('off.retry')));
  if (old && old.textContent === bar.textContent) return; // unchanged: no new slide-in
  if (old) old.replaceWith(bar); else top.append(bar);
}

// saved: a button says on itself that it worked, in green, for 1.2 s (as in the app).
function saved(btn, word) {
  if (btn.classList.contains('saved')) return;
  const was = [...btn.childNodes];
  btn.classList.add('saved');
  btn.replaceChildren(ic('check', 's'), word);
  setTimeout(() => { btn.classList.remove('saved'); btn.replaceChildren(...was); }, 1200);
}

// copyFrom copies the text of an element. A browser gives a page without https no clipboard: there the way from before
// it, a selection and "copy". Where that fails as well, the text stays selected and the player copies it by hand.
async function copyFrom(el) {
  try { await navigator.clipboard.writeText(el.textContent); return true; } catch (e) { /* none here, or not allowed */ }
  const sel = window.getSelection();
  sel.selectAllChildren(el);
  let ok = false;
  try { ok = document.execCommand('copy'); } catch (e) { /* not here either */ }
  if (ok) sel.removeAllRanges();
  return ok;
}

function errText(r) { return t('err.' + (r.data && r.data.error || 'unknown')); }

// msg shows a short result as the banner (design .ban, role=status), with an icon instead of a sign.
function msg(text, isError) {
  const el = document.getElementById('ban');
  if (!el) return;
  el.replaceChildren(h('span', { class: 'mk' }, ic(isError ? 'warn' : 'check')), h('div', {}, h('b', {}, text)),
    h('button', { class: 'close', 'aria-label': t('ui.close'), onclick: () => el.classList.remove('on') }, ic('x')),
    h('i', { class: 'bant' }));
  el.dataset.kind = isError ? 'err' : 'ok'; // the design colours the two apart, as in the app
  el.classList.add('on');
  if (window.crewKlick) crewKlick.play(isError ? 'bad' : 'ok'); // heard and felt as well (klick.js), where that is on
  clearTimeout(msg.timer);
  msgHold.sync = null;
  el.classList.remove('hold');
  msgTime(el, isError ? 8000 : 4000);
}

// msgTime lets a message stand for ms and shows how long with the bar (.bant runs in --ms, the design's). While the
// pointer or the focus is on the message, the time stands still and so does the bar (.hold); after that the rest
// runs on (nixny, 23.12., as in the app).
// The time is kept here, the bar is only its picture: with reduced motion the bar may stand, the message still goes.
// The banner listens once, its messages change: focusin and focusout exist only as events, not as properties, and a
// message that takes the place of another under a resting pointer gets no pointerenter, so it asks where the pointer
// is (both found by the design session).
const msgHold = { over: false, focus: false, sync: null };
function msgTime(el, ms) {
  if (!el.dataset.held) {
    el.dataset.held = '1';
    const on = (ev, key, val) => el.addEventListener(ev, () => { msgHold[key] = val; if (msgHold.sync) msgHold.sync(); });
    on('pointerenter', 'over', true); on('pointerleave', 'over', false);
    on('focusin', 'focus', true); on('focusout', 'focus', false);
  }
  el.style.setProperty('--ms', ms + 'ms');
  let left = ms, since = 0, held = false;
  const run = () => { since = Date.now(); msg.timer = setTimeout(() => { msgHold.sync = null; el.classList.remove('on', 'hold'); }, left); };
  msgHold.over = el.matches(':hover');
  msgHold.focus = el.contains(document.activeElement);
  msgHold.sync = () => {
    const hold = msgHold.over || msgHold.focus;
    if (hold === held) return;
    held = hold;
    el.classList.toggle('hold', hold);
    if (hold) { clearTimeout(msg.timer); left = Math.max(0, left - (Date.now() - since)); } else run();
  };
  run();
  msgHold.sync();
}

// ic is an icon from the design's sprite (design/icons/ui-icons.svg in the page).
function ic(name, cls) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('class', 'i' + (cls ? ' ' + cls : ''));
  const use = document.createElementNS('http://www.w3.org/2000/svg', 'use');
  use.setAttribute('href', '#i-' + name);
  svg.appendChild(use);
  return svg;
}

// lvTier is the level frame of a player picture (design: lf20 … lf100).
const lvTier = (l) => (l >= 100 ? 100 : l >= 95 ? 95 : l >= 90 ? 90 : l >= 85 ? 85 : l >= 80 ? 80 : l >= 75 ? 75 : l >= 70 ? 70 : l >= 65 ? 65 : l >= 60 ? 60 : l >= 50 ? 50 : l >= 40 ? 40 : l >= 30 ? 30 : l >= 20 ? 20 : l >= 10 ? 10 : 0);

// avatar is a player's picture (or initials on a colour of their own), with the level frame.
function avatar(m, status) {
  const a = h('span', { class: 'av' + (status && status !== 'off' ? ' ' + status : '') + (m.level ? ' lf' + lvTier(m.level) : '') });
  if (m.avatar) a.style.backgroundImage = 'url("' + m.avatar.replace(/["\\]/g, '') + '")'; // data; .av covers the circle with it (design §27)
  else if (!/[\p{L}\p{N}]/u.test(m.name || '')) { a.classList.add('blank'); a.append(ic('spieler')); } // no letter to show: the player sign, not an empty circle
  else {
    a.textContent = m.name.replace(/[^\p{L}\p{N}]/gu, '').slice(0, 2).toUpperCase();
    let hue = 0;
    for (const c of m.name) hue = (hue * 31 + c.codePointAt(0)) % 360;
    a.style.background = 'hsl(' + hue + ' 55% 72%)'; // data: the player's own colour (allowed exception)
  }
  return a;
}

// act runs an API call from a button or form and reports the outcome. On success it re-renders the page.
async function act(method, path, body, okText) {
  const r = await api(method, path, body);
  if (!r.ok) { msg(errText(r), true); return null; }
  await refreshMe();
  await render();
  if (okText) msg(okText);
  return r.data;
}

function fmtDate(unix) { return unix ? new Date(unix * 1000).toLocaleString(S.lang) : '–'; }
function fmtDay(unix) { return unix ? new Date(unix * 1000).toLocaleDateString(S.lang) : '–'; }
function fmtNum(x, digits) { return Number(x).toLocaleString(S.lang, { minimumFractionDigits: digits, maximumFractionDigits: digits }); }
function fmtBytes(n) {
  if (n < 1024) return n + ' B';
  if (n < 1024 * 1024) return fmtNum(n / 1024, 1) + ' KB';
  return fmtNum(n / 1024 / 1024, 1) + ' MB';
}
// Media kinds in a fixed, sensible order (the server sends them as an unordered map).
const KINDS = ['sound', 'song', 'gif'];
function roleName(r) { return t('role.' + r); }

// form builds a <form> whose submit runs fn(values) with all named fields.
function form(fn, ...kids) {
  const f = h('form', {}, ...kids);
  f.onsubmit = async (e) => {
    e.preventDefault();
    const v = {};
    for (const el of f.elements) if (el.name) v[el.name] = el.type === 'checkbox' ? el.checked : el.value;
    await fn(v, f);
  };
  return f;
}
function field(label, input) { return h('p', {}, h('label', {}, label, ' ', input)); }

// ── Language ──────────────────────────────────────────────────────────────────

async function loadLang(code) {
  const get = async (c) => { try { const r = await fetch('lang/' + c + '.json'); return r.ok ? await r.json() : {}; } catch (e) { return {}; } };
  if (!Object.keys(S.fallback).length) S.fallback = await get('en');
  S.dict = code === 'en' ? S.fallback : await get(code);
  S.lang = code;
  document.documentElement.lang = code;
}

// pickLang: the app's language (the dashboard on the PC of a player with the app), the account's choice, then this
// browser's last choice, then the browser language, then English.
function pickLang() {
  const ok = (c) => c && S.langs.some((l) => l.code === c);
  const browser = (navigator.language || 'en').slice(0, 2).toLowerCase();
  for (const c of [S.appLang, S.me && S.me.lang, localStorage.getItem('pc_lang'), browser]) if (ok(c)) return c;
  return 'en';
}

// appLang asks the app for its language (only the dashboard served by the app has /local/lang). It is the
// dashboard's language there and has no choice of its own: switched in the app, the dashboard follows when it is
// looked at again (focus) or within 10 s.
// inApp: the dashboard the app opens, on this PC (local) or its solo server (solo). It has no language choice and no
// signing out of its own: both belong to the app.
const inApp = () => !!(S.info && (S.info.local || S.info.solo));

async function appLang() {
  try { S.appLang = (await (await fetch('/local/lang')).json()).lang || ''; } catch (e) { /* the app is restarting */ }
}
// klickSet tells the click sounds and trackpad pulses (klick.js) what applies: on this PC the dashboard sounds like
// the app, with the app's switches, volume and set. A dashboard opened from a server in a browser stays silent, a
// website should not click.
function klickSet() {
  if (!window.crewKlick) return;
  const s = S.info.local && !S.kino ? S.sound : null; // the trailer has its own sound
  crewKlick.set(s ? { sound: !!(s.on && s.ui), haptic: !!s.haptic, volume: Math.max(0, Math.min(100, s.volume || 80)) / 100 } : { sound: false, haptic: false });
}
function followAppLang() {
  const check = async () => {
    if (document.hidden) return;
    // The app's sound switches too: switched off there, an open dashboard clicked on (found by the Mac session).
    if (S.info.local) { try { S.sound = await (await fetch('/local/sound')).json(); klickSet(); } catch (e) { /* the app is restarting */ } }
    if (S.info.local) await appLang(); else await refreshMe(); // solo: the app hands its language to the profile
    const l = pickLang();
    if (l !== S.lang) { await loadLang(l); render(); }
  };
  addEventListener('focus', check);
  document.addEventListener('visibilitychange', check);
  setInterval(check, 10000);
}

async function setLang(code) {
  localStorage.setItem('pc_lang', code);
  if (S.me) await api('POST', '/api/v2/me', { lang: code });
  await loadLang(code);
  await refreshMe();
  render();
}

// ── Session ───────────────────────────────────────────────────────────────────

async function refreshMe() {
  const r = await api('GET', '/api/v2/me');
  S.me = r.ok ? r.data : null;
}

async function logout() {
  await api('POST', '/auth/logout', {});
  S.me = null;
  location.hash = '#/login';
  render();
}

// ── Layout ────────────────────────────────────────────────────────────────────

// renderTop draws the design's header (design/UMSETZUNG.md §2): logo, tabs, own picture; below the crew bar with
// its chips. Before logging in only the language choice sits on the right.
async function renderTop(page, quietly) {
  const top = document.getElementById('top');
  top.className = 'top';
  const brand = h('button', { class: 'brand', type: 'button', 'aria-label': t('trailer.open'), title: t('trailer.open'), onclick: trailer },
    h('img', { src: 'logo.svg', alt: 'Crew' }), h('span', { class: 'tr', 'aria-hidden': 'true' }, ic('play'), t('trailer.title')));
  const me = h('div', { class: 'me' });
  const bar1 = h('div', { class: 'wrap bar1' }, brand);
  const crew = S.me && S.me.crew;
  if (S.me && crew) {
    const tab = (href, icon, label, key) => h('a', { href, 'aria-current': page === key ? 'page' : null }, ic(icon), h('span', {}, label));
    bar1.append(h('nav', { class: 'tabs', 'aria-label': t('nav.areas') },
      tab('#/', 'akt', t('nav.campaign'), ''), tab('#/endgame', 'map', t('nav.endgame'), 'endgame'), tab('#/kurioses', 'panne', t('stats.odd'), 'kurioses'),
      S.info.solo ? '' : tab('#/koenige', 'krone', t('nav.kings'), 'koenige'), tab('#/profile', 'spieler', t('nav.profile'), 'profile')));
  } else {
    bar1.append(h('span'));
  }
  if (S.me) {
    const lv = S.me.level || 0;
    if (crew) me.append(feedBell());
    me.append(meBadge(lv, crew));
  } else if (!inApp()) { // the app's dashboard speaks the app's language
    me.append(h('div', { class: 'seg', 'aria-label': t('nav.language') },
      ...S.langs.map((l) => h('button', { 'aria-pressed': String(l.code === S.lang), onclick: () => setLang(l.code) }, ic('check', 's'), l.name))));
  }
  bar1.append(me);
  const parts = [bar1];
  if (crew) {
    parts.push(await crewBar(crew));
    const sec = top.querySelector('.secnav'); // the page's topics stay while the same page is drawn again
    if (sec && page === S.lastName) parts[1].append(sec);
  }
  if (quietly) await handsOff(); // never swap the head under a click (see liveRedraw)
  top.replaceChildren(...parts);
  tabInd();
  offBar();
}

// trailer shows the teaser over the dashboard when the logo is clicked, instead of the welcome animation again (nixny,
// 24.12.; design §76). It comes from YouTube: nothing is asked of YouTube before that click, and closing takes the
// player away, so nothing plays on. The page cannot see into the player: a video YouTube refuses says so itself, and
// "Open in the browser" is always there. Without the internet, or when nothing came after 12 s, the layer says so.
const TRAILER = 'ClTa8K4Riq4';
function trailer(e) {
  if (S.kino) return;
  const keyed = !!e && e.detail === 0, scrim = h('div', { class: 'scrim dunkel' });
  let late = 0, byKey = false;
  const wait = h('div', { class: 'kw', role: 'status' }), stage = h('div', { class: 'kb' }, wait);
  const drop = () => { clearTimeout(late); box.classList.remove('da'); stage.querySelectorAll('iframe').forEach((f) => f.remove()); };
  const failed = () => {
    drop();
    wait.replaceChildren(h('span', { class: 'mk' }, ic('offline')), h('p', {}, t('trailer.failed')), h('button', { type: 'button', class: 'btn sec', onclick: () => { load(); box.focus(); } }, t('trailer.again')));
  };
  const load = () => {
    drop();
    if (navigator.onLine === false) return failed();
    wait.replaceChildren(h('span', { class: 'spin', 'aria-hidden': 'true' }), t('trailer.loading'));
    // YouTube wants to know which site shows the player (error 153 without); the page itself tells other sites nothing.
    const f = h('iframe', { title: t('trailer.title'), referrerpolicy: 'strict-origin-when-cross-origin', allow: 'autoplay; encrypted-media; picture-in-picture; fullscreen', allowfullscreen: '',
      // No full-screen button where the window cannot do it (the Mac's app window, 24.12.): it would do nothing there.
      src: 'https://www.youtube-nocookie.com/embed/' + TRAILER + '?autoplay=1&rel=0' + (document.fullscreenEnabled || document.webkitFullscreenEnabled ? '' : '&fs=0') });
    f.onload = () => { clearTimeout(late); box.classList.add('da'); };
    late = setTimeout(failed, 12000);
    stage.append(f);
  };
  const close = () => {
    if (S.kino !== close) return;
    S.kino = null;
    window.removeEventListener('blur', back);
    drop();
    box.classList.remove('on'); scrim.classList.remove('on'); pageStill();
    klickSet();
    setTimeout(() => { box.remove(); scrim.remove(); }, 250);
    const b = document.querySelector('.brand');
    if (b && keyed) b.focus({ preventScroll: true });
  };
  // A click into the player takes the keys with it, and Esc would do nothing any more: they come back to the layer.
  // Not for who went in with Tab (the player's own keys are wanted then) and not in full screen, where Esc leaves that.
  const back = () => { if (!byKey) setTimeout(() => { if (S.kino === close && !document.fullscreenElement && document.activeElement && document.activeElement.tagName === 'IFRAME') box.focus({ preventScroll: true }); }, 300); };
  const box = h('div', { class: 'kino', role: 'dialog', 'aria-modal': 'true', 'aria-label': t('trailer.title'), tabindex: '-1' },
    h('div', { class: 'kh' }, h('h3', {}, t('trailer.title')),
      h('a', { class: 'btn ter', href: 'https://youtu.be/' + TRAILER, target: '_blank', rel: 'noopener', onclick: () => close() }, t('trailer.browser')),
      h('button', { class: 'close', type: 'button', 'data-klick': 'back', 'aria-label': t('ui.close'), title: t('ui.close'), onclick: () => close() }, ic('x'))),
    stage, h('span', { tabindex: '0', onfocus: () => box.querySelector('.kh a').focus() })); // behind the player: round to the first button
  box.addEventListener('keydown', (e) => {
    byKey = e.key === 'Tab';
    if (e.key === 'Escape') close();
    else if (byKey && e.shiftKey && (e.target === box || e.target === box.querySelector('.kh a'))) { e.preventDefault(); (stage.querySelector('button, iframe') || box).focus(); }
  });
  box.addEventListener('pointerdown', () => { byKey = false; });
  stage.addEventListener('pointerenter', () => { byKey = false; });
  scrim.onclick = close;
  S.kino = close;
  klickSet(); // quiet while it runs
  window.addEventListener('blur', back);
  document.body.append(scrim, box);
  load();
  box.getBoundingClientRect();
  scrim.classList.add('on'); pageStill();
  requestAnimationFrame(() => { box.classList.add('on'); box.focus({ preventScroll: true }); });
}

// welcomeSound: on this PC (the app's own dashboard) the tune follows the app's sound switch and volume. The app's
// dashboard window plays it right at the start; in a normal browser it waits for the first click (autoplay rule).
function welcomeSound() {
  if (!S.info.local) return { sound: true, volume: 0.7 }; // the server's own dashboard: no sound setting to follow
  const s = S.sound;
  return s && s.on ? { sound: true, volume: Math.max(0, Math.min(100, s.volume || 80)) / 100 } : { sound: false };
}

// tabInd moves the red line under the active tab (design §8). The header is drawn anew on every page, so the line
// starts where the old one was and glides over; the first time and after resizing it is set without gliding.
function tabInd(still) {
  const nav = document.querySelector('nav.tabs');
  if (!nav) { S.ind = null; return; }
  const ind = h('i', { class: 'ind', 'aria-hidden': 'true' });
  nav.append(ind);
  nav.classList.add('has-ind');
  const a = nav.querySelector('a[aria-current=page]');
  if (!a) { ind.style.opacity = '0'; S.ind = null; return; }
  const at = () => { const n = nav.getBoundingClientRect(), r = a.getBoundingClientRect(), in2 = Math.min(14, r.width / 4); return { x: r.left - n.left + in2, w: r.width - 2 * in2 }; };
  const to = at();
  const put = (p) => { ind.style.opacity = '1'; ind.style.width = p.w + 'px'; ind.style.transform = 'translateX(' + p.x + 'px)'; };
  ind.style.transition = 'none';
  put(still || !S.ind ? to : S.ind);
  ind.getBoundingClientRect();
  ind.style.transition = '';
  if (!still && S.ind) requestAnimationFrame(() => put(S.ind));
  S.ind = to;
  // The header's other parts may still grow (picture, fonts), and in a narrow window the tabs give way: the line follows.
  new ResizeObserver(() => { if (nav.isConnected && ind.isConnected) { S.ind = at(); put(S.ind); } }).observe(a);
}
addEventListener('resize', () => { if (document.querySelector('nav.tabs .ind')) { document.querySelectorAll('nav.tabs .ind').forEach((i) => i.remove()); tabInd(true); } });

// meBadge is the own picture with its menu (design .memenu, UMSETZUNG.md §8): the profile; in a browser without the
// app also the language and logging out (everything else is changed in the app). Click, Enter or Space open it; Esc, a click outside or on an item close it.
function meBadge(lv, crew) {
  const item = (href, icon, label, extra, click) => h('a', { role: 'menuitem', href, onclick: click }, ic(icon, 's'), label, extra || '');
  const sub = [lv ? t('crew.lvl', { n: lv }) : '', crew ? (S.info.solo ? t('nav.solo') : t('nav.crew_named', { crew: crew.name || '' })) : ''].filter(Boolean).join(' · ');
  const menu = h('div', { class: 'memenu', role: 'menu', 'aria-label': t('nav.menu') },
    h('div', { class: 'mmh' }, h('b', {}, S.me.name), sub ? h('small', {}, sub) : ''),
    item('#/profile', 'spieler', t('nav.my_profile')),
    // Profile and account are edited in the app; a browser without the app keeps only the language here.
    inApp() ? '' : item('#/profile/edit', 'zahnrad', t('profile.lang_title')),
    // On this PC (the app's own dashboard) logging in and out belongs to the app.
    inApp() ? '' : [h('hr'), h('a', { role: 'menuitem', href: '#/login', 'data-klick': 'back', onclick: (e) => { e.preventDefault(); logout(); } }, ic('pfeil', 's'), t('nav.logout'))]);
  // In the app's own dashboard the menu would have one entry only (language and signing out belong to the app): the
  // picture is a link to the own profile there, with the name as a hint on hover (design §39).
  if (inApp()) {
    return h('a', { class: 'mebadge', href: '#/profile', 'aria-label': t('nav.my_profile') },
      h('span', { class: 'mfr' }, avatar({ name: S.me.name, avatar: S.me.avatar, level: lv }), lv ? h('i', { class: 'mlv' }, String(lv)) : ''),
      h('span', { class: 'mtx', role: 'tooltip' }, h('b', {}, S.me.name), sub ? h('small', {}, sub) : ''));
  }
  const badge = h('div', { class: 'mebadge', tabindex: '0', role: 'button', 'aria-haspopup': 'menu', 'aria-expanded': 'false',
    'aria-label': t('nav.signed_in', { name: S.me.name }) },
    h('span', { class: 'mfr' }, avatar({ name: S.me.name, avatar: S.me.avatar, level: lv }), lv ? h('i', { class: 'mlv' }, String(lv)) : ''),
    h('span', { class: 'mtx', role: 'tooltip' }, h('b', {}, S.me.name)), menu);
  const set = (open) => { badge.classList.toggle('open', open); badge.setAttribute('aria-expanded', String(open)); };
  badge.addEventListener('click', (e) => { if (e.target.closest('.memenu')) { set(false); return; } set(!badge.classList.contains('open')); });
  badge.addEventListener('keydown', (e) => {
    if ((e.key === 'Enter' || e.key === ' ') && e.target === badge) { e.preventDefault(); set(!badge.classList.contains('open')); }
    if (e.key === 'Escape') { set(false); badge.focus(); }
  });
  return badge;
}
// A click outside the own menu closes it.
document.addEventListener('click', (e) => {
  const b = document.querySelector('.mebadge.open');
  if (b && !b.contains(e.target)) { b.classList.remove('open'); b.setAttribute('aria-expanded', 'false'); }
});

// crewBar is the second header row: the crew's name and its members as a stack (design .chips.stack, §8): first who
// is online, then the others with their picture only. Hovering or focusing the stack fans it out.
async function crewBar(crew) {
  const r = await api('GET', '/api/v2/crew');
  const ms = ((r.ok && r.data.crew) || {}).members || [];
  S.members = ms;
  const place = (m) => (m.rank >= 1000 ? t('place.endgame') : m.rank > 200 ? t('place.cruel', { n: m.rank - 200 }) : m.rank > 100 ? t('place.interlude', { n: m.rank - 100 }) : m.rank ? t('place.act', { n: m.rank }) : '');
  const online = (m) => m.status === 'live' || m.status === 'afk';
  // Who plays comes first, then AFK, then offline; within each the higher level (design §41).
  const byLevel = (a, b) => (b.level || 0) - (a.level || 0) || a.name.localeCompare(b.name);
  const live = [...ms.filter((m) => m.status === 'live').sort(byLevel), ...ms.filter((m) => m.status === 'afk').sort(byLevel)];
  const off = ms.filter((m) => !online(m)).sort(byLevel);
  const chip = (m) => online(m)
    ? h('a', { class: 'chip ' + m.status, href: '#/profile/' + m.id, title: m.name + (m.area ? ' · ' + m.area : ''), 'data-lf': m.level ? String(lvTier(m.level)) : null },
      avatar(m, m.status), h('span', { class: 'cn' }, m.name), h('small', {}, m.status === 'afk' ? t('crew.afk') : m.area || place(m)))
    : h('a', { class: 'chip off', href: '#/profile/' + m.id, title: m.name, 'data-lf': m.level ? String(lvTier(m.level)) : null,
      'aria-label': m.last_seen ? t('crew.off_since', { name: m.name, ago: ago(m.last_seen) }) : t('crew.off', { name: m.name }) }, avatar(m, ''), h('span', { class: 'cn' }, m.name));
  const chips = h('div', { class: 'chips stack', tabindex: '0', 'aria-label': t('crew.stack') },
    ...live.map(chip), live.length && off.length ? h('span', { class: 'sepv', 'aria-hidden': 'true' }) : '', ...off.map(chip));
  // From 13 players on the closed stack shows the first ten and "+N"; fanned out it shows everybody (design §41).
  if (ms.length > 12) {
    let n = 0;
    for (const el of chips.children) { if (el.classList.contains('chip')) n++; if (n > 10 || (n === 10 && el.classList.contains('sepv'))) el.classList.add('rest'); }
    chips.append(h('span', { class: 'plusn', 'aria-hidden': 'true' }, '+' + (ms.length - 10)));
  }
  // The stack fans out only after the pointer rests on it for 50 ms ("kurz stehen bleiben"); focus opens it
  // at once (crew.css). Closing is handled once for the page below. The header is drawn anew on every page, so these
  // listeners come with every drawing.
  let rest;
  chips.addEventListener('pointermove', () => {
    clearTimeout(stackShut);
    stackShut = 0;
    if (chips.classList.contains('fan')) return;
    clearTimeout(rest);
    rest = setTimeout(() => chips.classList.add('fan'), 50);
  });
  chips.addEventListener('pointerleave', () => clearTimeout(rest));
  return h('div', { class: 'wrap bar2', 'aria-label': t('nav.crew') },
    h('span', { class: 'lbl crewn' }, ic(S.info.solo ? 'spieler' : 'crew', 's'), S.info.solo ? t('nav.solo') : crew.name || ''),
    h('span', { class: 'sepv', 'aria-hidden': 'true' }), chips);
}

// The open stack closes only once the pointer has been more than 28 px outside it for 250 ms, so a touchpad can
// overshoot a little (21.12.); coming back in time keeps it open. One listener for the page; the stack is
// looked up each time because the header is drawn anew.
let stackShut = 0;
document.addEventListener('pointermove', (e) => {
  const st = document.querySelector('.chips.stack.fan');
  if (!st) return;
  const r = st.getBoundingClientRect(), M = 28;
  if (e.clientX > r.left - M && e.clientX < r.right + M && e.clientY > r.top - M && e.clientY < r.bottom + M) {
    clearTimeout(stackShut);
    stackShut = 0;
  } else if (!stackShut) {
    stackShut = setTimeout(() => { const now = document.querySelector('.chips.stack'); if (now) now.classList.remove('fan'); stackShut = 0; }, 250);
  }
}, { passive: true });

// ── Meldungen (design: one place for the feed, KONZEPT-SEITEN.md): the bell in the header opens a side panel with
// what happened in the crew, newest first, searchable and filtered by kind. The dot says there is something new
// since the panel was last opened (kept in this browser). The feed is read when the panel opens and once a minute
// for the dot. ──

const FEED_KIND = { death: ['tod', 'tod', 'tod'], level: ['lvl', 'level', 'lvl'], act: ['lvl', 'akt', 'lvl'], map: ['map', 'map', 'map'], crash: ['crash', 'absturz', 'crash'] };
let feedAt = 0, feedSeen = 0;
try { feedSeen = Number(localStorage.getItem('pc_feed_seen')) || 0; } catch (e) { /* private window */ }

async function loadFeed(force) {
  if (!force && S.feed && Date.now() - feedAt < 60000) return S.feed;
  const r = await api('GET', '/api/v2/crew/feed');
  feedAt = Date.now();
  // Newest first; entries of the same second keep the server's order turned round (level 5 above 4 above 3).
  S.feed = r.ok ? (r.data.feed || []).slice().reverse().sort((a, b) => b.at - a.at) : (S.feed || []);
  return S.feed;
}

function feedBell() {
  const fresh = (S.feed || []).filter((f) => f.at > feedSeen).length;
  const b = h('button', { class: 'ib', type: 'button', 'aria-label': fresh ? t('feed.bell_new', { n: fresh }) : t('feed.title'), title: t('feed.title'), onclick: openFeed },
    ic('meldung'), fresh ? h('span', { class: 'dot' }) : '');
  if (!S.feed || Date.now() - feedAt > 60000) loadFeed().then(() => { if ((S.feed || []).some((f) => f.at > feedSeen) && !b.querySelector('.dot')) b.append(h('span', { class: 'dot' })); });
  return b;
}

// NEWS: what was new with an entry (server: FeedItem.news), the most special first: its icon, the look it gives the entry
// (design: tit, rec, lvl, tod), and whether the filter "highlights" shows it. A lost map says so in its sentence.
const NEWS = { title: ['titel', 'tit', true], best: ['zeit', 'rec', true], unique: ['funkeln', 'rec', true], mile: ['pokal', 'rec', true], overtook: ['level', 'lvl', true], ascend: ['schwerter', 'lvl', true],
  tier: ['stufe', 'lvl', true], clean: ['schild', 'lvl', true], crew: ['grab', 'tod', true], lost: ['tod', 'tod', false], boss: ['boss', '', false] };
const NEWS_ORDER = Object.keys(NEWS);
const newsOf = (f) => (f.news || []).filter((n) => NEWS[n.k]).sort((a, b) => NEWS_ORDER.indexOf(a.k) - NEWS_ORDER.indexOf(b.k));

function newsText(n) {
  if (n.k === 'title') {
    const x = titleByID(n.id), own = ((S.me && S.me.secret_titles) || []).find((y) => y.id === n.id); // a secret one comes only to its holder
    return t('feed.n_title', { t: own ? own.v1 || own.name || own.id : x ? titleName(x) : n.id });
  }
  if (n.k === 'overtook') return t('feed.n_overtook', { names: (n.who || []).map((id) => ((S.members || []).find((m) => m.id === id) || {}).name).filter(Boolean).join(', ') || '?' });
  if (n.k === 'best') return n.was ? tS('feed.n_best', { time: fmtMS(n.n), was: fmtMS(n.was) }) : tS('feed.n_best_first', { time: fmtMS(n.n) });
  if (n.k === 'mile') {
    const m = /^(maps|lvl)(\d+)$/.exec(n.id || '');
    return t('feed.n_mile', { m: m ? t('feed.mile_' + m[1], { n: fmtNum(Number(m[2]), 0) }) : t(n.id === 'endall' ? 'st.miles_all' : 'st.miles_clean') });
  }
  if (n.k === 'crew') return tS('feed.n_crew', { n: fmtNum(n.n || 0, 0) });
  return t('feed.n_' + n.k, { n: n.n || 0, c: n.id || '', b: n.id || '' });
}

// feedText is an entry as a sentence. Without a known area the sentence has none (no "moved on: ?"); own leaves
// the player's name out, for the list on that player's own profile.
function feedText(f, own) {
  const v = { name: f.name || '?', character: f.character || f.name || '?', area: f.area || '', level: f.level || 0, n: f.times || 0 };
  const lost = f.kind === 'map' && (f.news || []).some((n) => n.k === 'lost');
  const kind = f.times > 1 ? 'deaths' : lost ? 'lost' : FEED_KIND[f.kind] ? f.kind : f.kind === 'title' ? 'got' : 'other';
  const bare = !f.area && ['death', 'deaths', 'act', 'map', 'lost'].includes(kind) ? '_noarea' : '';
  return t('feed.' + (own ? 'me_' : '') + kind + bare, v);
}

// feedJoin makes one line of a player's deaths in a row, at most STREAK_GAP apart (package triggers: StreakWindow) and with
// nothing else of theirs in between. The list is the newest first, and so is the line's time.
const STREAK_GAP = 150;
function feedJoin(items) {
  const out = [], last = {};
  for (const f of items) {
    const p = last[f.account];
    if (f.kind === 'death' && p && p.kind === 'death' && p.from - f.at <= STREAK_GAP) {
      p.times++; p.from = f.at; p.news = [...(p.news || []), ...(f.news || [])];
    } else out.push(last[f.account] = f.kind === 'death' ? { ...f, times: 1, from: f.at } : f);
  }
  return out;
}

// feedRow is one entry: the sentence, what was new with it, and when. The most special news gives it its look.
function feedRow(f, own) {
  const k = FEED_KIND[f.kind] || ['', f.kind === 'title' ? 'titel' : 'meldung'], news = newsOf(f), first = news[0] && NEWS[news[0].k];
  const title = news[0] && news[0].k === 'title' && titleByID(news[0].id);
  const look = first && first[1] ? first[1] + (title ? ' r-' + title.rarity : '') : k[0];
  return h('div', { class: 'fe ' + look }, h('span', { class: 'mk' }, ic(k[1])), h('div', {}, feedText(f, own),
    news.some((n) => n.k !== 'lost') ? h('div', { class: 'neues' }, ...news.filter((n) => n.k !== 'lost').map((n) => h('span', {}, ic(NEWS[n.k][0], 's'), newsText(n)))) : '',
    h('time', {}, agoText(f.at))));
}

async function openFeed() {
  let scrim = document.getElementById('scrim'), panel = document.getElementById('feedp');
  if (!scrim) { scrim = h('div', { class: 'scrim', id: 'scrim' }); document.body.append(scrim); }
  if (!panel) { panel = h('aside', { class: 'panel', id: 'feedp', 'aria-label': t('feed.title'), tabindex: '-1' }); document.body.append(panel); }
  // Closed, the panel lies beside the window: nothing in it may keep or take the focus (inert), and the focus goes
  // back to the bell, which the page draws anew.
  const close = async () => { panel.classList.remove('on'); scrim.classList.remove('on'); pageStill(); panel.inert = true; await render(); const bell = document.querySelector('header .ib'); if (bell) bell.focus({ preventScroll: true }); };
  scrim.onclick = close;
  panel.onkeydown = (e) => { if (e.key === 'Escape') close(); else tabInside(panel, e); };
  panel.inert = false;
  const st = { q: '', kind: '', who: '' };
  const list = h('div', { class: 'feed' });
  const count = h('span', { class: 'cnt2' });
  const draw = () => {
    const q = st.q.trim().toLowerCase();
    const day = new Date(); day.setHours(0, 0, 0, 0);
    const special = (f) => (f.news || []).some((n) => (NEWS[n.k] || [])[2]);
    const items = feedJoin((S.feed || []).filter((f) => (!st.who || f.account === st.who) && (!st.kind || (st.kind === 'neu' ? special(f) : (FEED_KIND[f.kind] || [])[2] === st.kind))))
      .filter((f) => !q || [feedText(f), ...newsOf(f).map(newsText)].join(' ').toLowerCase().includes(q));
    count.textContent = t('feed.today', { n: (S.feed || []).filter((f) => f.at * 1000 >= day.getTime()).length });
    list.replaceChildren(...(items.length ? items.map((f) => feedRow(f)) : [h('p', { class: 'hlp' }, t(S.feed && S.feed.length ? 'feed.none_match' : 'feed.empty'))]));
    faces();
  };
  // The players, as pictures only: a tap shows one player's messages, a second one all again. Alone there is nobody to pick.
  const people = h('div', { class: 'wahlen bilder', role: 'group', 'aria-label': t('feed.by_player') });
  const faces = () => {
    const seen = new Set((S.feed || []).map((f) => f.account)), who = (S.members || []).filter((m) => seen.has(m.id));
    people.hidden = alone() || who.length < 2;
    people.replaceChildren(...who.map((m) => h('button', { type: 'button', class: 'wahl', 'aria-pressed': String(st.who === m.id), 'aria-label': m.name, title: m.name, 'data-acc': m.id,
      onclick: () => { st.who = st.who === m.id ? '' : m.id; draw(); const b = people.querySelector('[data-acc="' + CSS.escape(m.id) + '"]'); if (b) b.focus({ preventScroll: true }); } }, avatar(m))));
  };
  const kinds = [['', 'check', 'feed.all'], ['neu', 'stern', 'feed.k_news'], ['tod', 'tod', 'feed.k_death'], ['lvl', 'level', 'feed.k_progress'], ['map', 'map', 'feed.k_maps']];
  const seg = h('div', { class: 'seg', 'aria-label': t('feed.filter') }, ...kinds.map(([k, icon, key]) => h('button', { type: 'button', 'aria-pressed': String(st.kind === k),
    onclick: (e) => { st.kind = k; seg.querySelectorAll('button').forEach((x) => x.setAttribute('aria-pressed', String(x === e.currentTarget))); draw(); } }, ic(icon, 's'), t(key))));
  panel.replaceChildren(
    h('div', { class: 'hd' }, ic('meldung'), h('h3', {}, t('feed.title')), count, h('button', { class: 'close', type: 'button', 'aria-label': t('feed.close'), onclick: close }, ic('x'))),
    h('div', { class: 'ftools' }, h('label', { class: 'search' }, ic('suche', 's'), h('input', { placeholder: tS('feed.search'), 'aria-label': tS('feed.search'), oninput: (e) => { st.q = e.target.value; draw(); } })), seg, people),
    list);
  list.append(h('p', { class: 'hlp' }, '…'));
  // Opened for the first time, panel and shade were made a moment ago: the browser has to have seen them closed
  // once, or they simply stand there instead of sliding in (nixny, 23.12.: "erst beim 2. mal wird die coole
  // animation gespielt").
  panel.getBoundingClientRect();
  scrim.classList.add('on'); panel.classList.add('on'); pageStill(); panel.focus();
  await Promise.all([loadFeed(true), loadTitles()]); // the titles' names
  draw();
  feedSeen = Math.max(feedSeen, ...(S.feed || []).map((f) => f.at), 0);
  try { localStorage.setItem('pc_feed_seen', String(feedSeen)); } catch (e) { /* private window */ }
}

// ago: "5 min" style time since a moment.
function ago(unix) {
  if (!unix) return '–';
  const s = Math.max(0, Date.now() / 1000 - unix);
  return s < 3600 ? t('time.min', { n: Math.round(s / 60) }) : s < 86400 ? t('time.h', { n: Math.round(s / 3600) }) : t('time.d', { n: Math.round(s / 86400) });
}

// foot is the page's footer (design .foot): notice, source, licences, help, report a problem, operator.
function foot() {
  const i = S.info || {};
  return h('div', { class: 'foot' }, h('span', {}, t('footer.notice')),
    // Links that lead away open beside the page (target): in the app's window they then go to the default browser
    // instead of replacing the dashboard, which has no way back.
    h('a', { class: 'lnk', href: i.source_url || '#', target: i.source_url ? '_blank' : null, rel: 'noopener' }, t('footer.source')),
    h('a', { class: 'lnk', href: '#/licenses' }, t('footer.licenses')), // what is inside by others (pageLicenses)
    i.support_url ? h('a', { class: 'lnk', href: i.support_url, target: '_blank', rel: 'noopener' }, t('footer.support')) : '',
    S.me ? h('a', { class: 'lnk', href: '#/bug' }, t('nav.bug')) : '',
    S.me && S.me.operator ? h('a', { class: 'lnk', href: '#/operator' }, t('nav.operator')) : '',
    h('span', {}, t(i.p2p ? 'footer.version_app' : 'footer.version', { v: i.version || '?' })));
}

// pageLicenses shows the licence texts of what is inside by others (tools/licenses writes /licenses.txt). On a page of
// the dashboard, not as a link to the file: the app's own window showed the bare file black on its dark ground and
// had no way back from it (found by the Windows session, 26.12.).
async function pageLicenses() {
  let text = '';
  try {
    const r = await fetch('/licenses.txt');
    if (r.ok) text = await r.text();
  } catch (e) { /* said below */ }
  // Each part begins with a line of "=", its names and a line of "-": a row to open for each, because the whole text is
  // some fifty screens long. The first name stands in the row, further ones above their text.
  const [intro, ...parts] = text.split(/^={80}\n/m);
  const row = (part) => {
    const at = part.search(/^-{80}\n/m), names = part.slice(0, at).trim().split('\n');
    return h('details', {}, h('summary', {}, h('b', {}, names[0]), names.length > 1 ? h('em', {}, '+' + (names.length - 1)) : ''),
      h('pre', {}, names.length > 1 ? names.slice(1).join('\n') + '\n\n' : '', part.slice(at + 81).trim()));
  };
  return [h('div', { class: 'phead' }, h('div', {}, h('h1', {}, t('footer.licenses')), h('p', {}, t('licenses.lead')))),
    ...(text ? [h('section', { class: 'card' }, h('div', { class: 'lizenz' }, ...parts.map(row))),
      h('p', { class: 'hlp' }, (intro.split('\n\n')[1] || '').replace(/\n/g, ' '))] // Crew's own licence and the fonts', as the file says it
      : [h('p', { class: 'hlp err' }, ic('warn', 's'), ' ', t('err.network'))])];
}

// ── Router ────────────────────────────────────────────────────────────────────

const PAGES = {
  '': pageHome,
  endgame: pageEndgame,
  kurioses: pageOdd,
  koenige: () => { if (!alone()) return pageKings(); location.hash = '#/'; return []; }, // alone nobody to compare with (stats.js)
  login: pageLogin,
  'app-code': pageAppCode,
  // Verwaltung (media, members, invitations, sharing) moved into the app (wish 22.12.): old links land on the profile.
  verwaltung: () => { location.hash = '#/profile'; return []; },
  media: () => { location.hash = '#/profile'; return []; },
  compare: () => { location.hash = '#/'; return []; },
  admin: () => { location.hash = '#/profile'; return []; },
  profile: pageProfile,
  bug: pageBug,
  operator: pageOperator,
  licenses: pageLicenses,
};

// Of two renders the later asked one wins: a filter clicked twice in a row ("today", then "all") must not end on
// the answer that happened to come last (the Mac session's check, 22.12.: the page stayed on "today").
// rendering counts the renders on their way: a quiet one does not start while the player's own is still fetching.
// It would overtake it, and if it then gave up (the player folded a row open meanwhile) the old page stayed with
// the new filter already chosen (the Mac session's check, 22.12.).
let renders = 0, rendering = 0;
async function render(quietly) {
  rendering++;
  try { return await renderNow(quietly); } finally { rendering--; }
}
async function renderNow(quietly) {
  const mine = ++renders;
  const raw = location.hash.replace(/^#\/?/, '');
  const [pathPart, query] = raw.split('?');
  const [name, ...args] = pathPart.split('/');
  const params = new URLSearchParams(query || '');
  const page = PAGES[name] || pageHome;
  await renderTop(name, quietly);
  const main = document.getElementById('main');
  let nodes;
  try {
    nodes = await page(args, params);
  } catch (e) {
    nodes = [h('p', {}, t('err.unknown')), h('pre', {}, String(e))];
  }
  if (mine !== renders) return; // asked again meanwhile: that page is drawn
  if (quietly) { // not under a click, and not when the player did something with the page meanwhile
    await handsOff();
    if (mine !== renders || !quietOK()) return;
  }
  // Parts not rebuilt in the design yet sit in .roh (design/UMSETZUNG.md §5); rebuilt pages mark themselves.
  nodes = [nodes].flat();
  secNav(nodes);
  const built = nodes.length && nodes[0] && nodes[0].classList && ['phead', 'banner', 'empty', 'wiz'].some((c) => nodes[0].classList.contains(c));
  // Another page: a wave runs from the click across the page, behind it stands the new one (design §50, welle.js). With "reduce
  // motion" and in a hidden window the page simply changes.
  const changed = S.lastPage !== undefined && S.lastPage !== pathPart;
  const swap = () => {
    main.replaceChildren(...(built ? nodes : [h('div', { class: 'roh' }, ...nodes)]), foot());
    secSpy(main);
    // The same page drawn again (a filter, a sort order, the language): everything stands at once. Only a new page
    // reveals its parts while scrolling (design rule 6: filters change without animation).
    arm(main, !changed && S.lastPage !== undefined);
    // Another page or tab: start at the top (design: go()); re-renders of the same page keep their place.
    if (changed || S.lastPage === undefined) { S.lastPage = pathPart; S.lastName = name; scrollTo({ top: 0, behavior: 'instant' }); }
  };
  // Heard as well: the press was the wood, the turning page is the wave (klick.js; only right after a press).
  if (changed && window.crewKlick) crewKlick.play('wave');
  if (changed && window.crewTurn) crewTurn(main, swap); else swap();
}
// The dashboard keeps itself current (design §40: "crowns change live" was true only after a click): every 30 s and
// when the player comes back to its window the same page is drawn again, quietly. Only while it is visible, no
// popup is open, nothing is being typed and nothing was folded open or filtered by hand, so nothing the player set
// is lost. A number in the page's head that changed bumps once.
//
// A quiet redraw must not take a control away under the mouse: a click is "down, then up on the same control", and
// the page swapped in between lost it. The click that brings the window back to the front does exactly that (the
// Mac session's check, 22.12.: two of two clicks lost). So right before each swap a quiet redraw waits until no
// mouse button is held and the last release is a moment ago, and coming back to the window waits a second first.
let ptrDown = false, ptrUpAt = 0;
addEventListener('pointerdown', () => { ptrDown = true; }, true);
for (const ev of ['pointerup', 'pointercancel']) addEventListener(ev, () => { ptrDown = false; ptrUpAt = Date.now(); }, true);
addEventListener('blur', () => { ptrDown = false; }); // released outside the window
async function handsOff() {
  while (ptrDown || Date.now() - ptrUpAt < 350) await new Promise((r) => setTimeout(r, 80));
}
// quietOK tells whether the page may be drawn again without the player having asked.
function quietOK() {
  if (document.hidden || !S.me || !renders) return false;
  if (document.querySelector('.scrim.on, .mebadge.open, .chips.stack.fan')) return false;
  const a = document.activeElement;
  if (a && ['INPUT', 'TEXTAREA', 'SELECT'].includes(a.tagName)) return false;
  const main = document.getElementById('main');
  if (main.querySelector('[aria-expanded="true"], details[open]')) return false;
  if ([...main.querySelectorAll('input, textarea')].some((i) => i.type !== 'checkbox' && i.type !== 'radio' && i.value)) return false;
  const seg = main.querySelector('.ptitle .seg'); // the titles' filter on a profile: only its first choice is the plain page
  return !(seg && seg.querySelector('button[aria-pressed="true"]') !== seg.querySelector('button'));
}
async function liveRedraw() {
  if (rendering || !quietOK()) return;
  const head = () => [...document.querySelectorAll('#main .bento .tile .v')];
  const before = head().map((v) => v.textContent);
  const page = location.hash;
  await render(true);
  if (location.hash === page) head().forEach((v, i) => { if (before[i] !== undefined && before[i] !== v.textContent) v.classList.add('bump'); });
}
setInterval(liveRedraw, 30000);
addEventListener('focus', () => setTimeout(liveRedraw, 1000));

// Beside the game the dashboard does not move by itself (design §98): html.ruht while its window is not in front.
const ruht = () => document.documentElement.classList.toggle('ruht', document.hidden || !document.hasFocus());
addEventListener('focus', ruht);
addEventListener('blur', ruht);
document.addEventListener('visibilitychange', ruht);
ruht();

// secNav takes the page's topics (.secnav, stats.js) out of the page and puts them into the crew bar, right of the
// players (design §41); when the stack fans out they step back (crew.css). secSpy marks the topic in the middle of
// the window (of two in it, the lower one), and none above the first one.
function secNav(nodes) {
  const i = nodes.findIndex((n) => n && n.classList && n.classList.contains('secnav'));
  const old = document.querySelector('.bar2 .secnav');
  if (old) old.remove();
  if (i < 0) return;
  const [nav] = nodes.splice(i, 1);
  // Only topics this page really has: with a filter that finds nothing there is nothing to go to.
  nav.querySelectorAll('a').forEach((a) => { if (!nodes.some((n) => n.id === a.getAttribute('href').slice(1))) a.remove(); });
  if (!nav.firstChild) return;
  const bar = document.querySelector('.bar2');
  if (bar) bar.append(nav);
}
let spy = null, spyHeld = '';
let spyRule = () => {}; // marks the topic that counts now (set by secSpy for the page drawn)
function secSpy(main) {
  if (spy) spy.disconnect();
  if (!('IntersectionObserver' in window) || !document.querySelector('.secnav')) return;
  const topics = [...main.querySelectorAll('section.topic[id]')], seen = new Set();
  const mark = (id) => document.querySelectorAll('.secnav a').forEach((a) => {
    const on = Boolean(id) && a.getAttribute('href') === '#' + id;
    a.classList.toggle('on', on);
    if (on) a.setAttribute('aria-current', 'true'); else a.removeAttribute('aria-current');
  });
  if (!topics.some((x) => x.id === spyHeld)) spyHeld = ''; // another page
  spyRule = () => { const at = topics.filter((x) => seen.has(x)).pop(); mark(spyHeld || (at ? at.id : '')); };
  spy = new IntersectionObserver((es) => {
    es.forEach((e) => (e.isIntersecting ? seen.add(e.target) : seen.delete(e.target)));
    spyRule();
  }, { rootMargin: '-45% 0px -50% 0px' });
  topics.forEach((x) => spy.observe(x));
  // A click marks the topic it leads to, and that stays until the player scrolls: a short topic ends above the middle
  // of the window after the jump, and the last one of a page never gets that far up, so the rule above marked the
  // neighbour or nothing (alone at 1280 px; found by the Mac session, 24.12.).
  document.querySelectorAll('.secnav a').forEach((a) => a.addEventListener('click', () => { spyHeld = a.getAttribute('href').slice(1); spyRule(); }));
}
// The player scrolls by hand: the topic in the middle of the window counts again.
const spyFree = (e) => {
  if (!spyHeld || (e.type === 'keydown' && !['ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', 'Home', 'End', ' '].includes(e.key))) return;
  spyHeld = '';
  spyRule();
};
['wheel', 'touchmove', 'keydown'].forEach((ev) => window.addEventListener(ev, spyFree, { passive: true }));

// arm reveals topics, tiles and cards as they scroll into view (design: .rv-up, then .vis; bars and heat map
// cells grow in with it).
const reveal = 'IntersectionObserver' in window ? new IntersectionObserver((es) => es.forEach((e) => {
  if (!e.isIntersecting) return;
  e.target.classList.add('vis');
  reveal.unobserve(e.target);
}), { rootMargin: '0px 0px -8% 0px' }) : null; // as soon as a part enters: one taller than the window never shows a fifth of itself
function arm(root, still) {
  root.querySelectorAll('section.topic,.bento,.stats2 .sc,.kc,.tgroup,.kgroup,.ranks2,.frames').forEach((el) => {
    if (!reveal || still) { el.classList.add('vis'); return; }
    if (!el.classList.contains('sc') && !el.classList.contains('kc')) el.classList.add('rv-up');
    reveal.observe(el);
  });
}

window.addEventListener('hashchange', () => {
  // A dialog or the bell panel left open (the browser's "back") would lie over the new page and hold it still.
  if (S.kino) S.kino();
  document.querySelectorAll('.dlg').forEach((d) => d.remove());
  document.querySelectorAll('.scrim.on, .panel.on').forEach((x) => { x.classList.remove('on'); if (x.classList.contains('panel')) x.inert = true; });
  pageStill();
  render();
});

// empty is the design's empty block: an icon, what is missing and what to do.
function empty(icon, title, text) {
  return h('div', { class: 'empty' }, h('span', { class: 'mk' }, ic(icon)), h('div', {}, h('b', {}, title), h('p', {}, text)));
}

// ── Pages: logged out ─────────────────────────────────────────────────────────

// wizCard is the design's onboarding card without steps (.wiz: picture left, content right), for login and
// "no crew yet".
// wizCard is the design's first-start card. Once signed in, the own picture takes the logo's place on the left
// (design §9): the Discord picture, or the initials after signing in with an access code.
function wizCard(...kids) {
  const art = h('div', { class: 'wizart' + (S.me ? ' me' : ''), 'aria-hidden': 'true' }, h('img', { src: 'logo.svg', alt: '' }));
  if (S.me) {
    art.append(h('div', { class: 'wizme' },
      h('span', { class: 'wzav' }, S.me.avatar ? h('img', { src: S.me.avatar, alt: '' }) : avatar({ name: S.me.name })),
      h('b', {}, S.me.name), h('small', {}, t(S.me.discord ? 'wiz.me_discord' : 'wiz.me_code'))));
  }
  return h('div', { class: 'wiz' }, art, h('div', { class: 'wizmain' }, h('div', { class: 'wpane' }, ...kids)));
}

async function pageLogin(args, params) {
  if (S.me) { location.hash = '#/profile'; return []; }
  // The app's own dashboard has no login of its own: the app is logged in, or it is not.
  if (S.info.local) return [wizCard(h('h2', {}, t('login.title')), h('p', { class: 'lead' }, t('login.local')))];
  const kids = [h('h2', {}, t('login.title'))];
  if (S.info.discord) kids.push(h('p', { class: 'lead' }, t('login.intro'))); // without Discord the line below says all there is
  if (S.expired) kids.push(h('p', { class: 'hlp err' }, ic('warn', 's'), ' ', t('login.expired')));
  if (params.get('error')) kids.push(h('p', { class: 'hlp err' }, ic('warn', 's'), ' ', t('err.' + params.get('error'))));
  if (S.info.discord) kids.push(h('a', { class: 'btn pri big', href: '/auth/discord' }, ic('spieler'), t('login.discord_button')));
  else kids.push(h('p', {}, t('login.discord_off')));
  return [wizCard(...kids)];
}

async function afterLogin() {
  await refreshMe();
  const l = pickLang();
  if (l !== S.lang) await loadLang(l);
  location.hash = '#/profile'; // the own profile first (wish 22.12.)
  render();
}

// The app's login handoff when the local redirect did not work: show the code to type into the app.
async function pageAppCode(args) {
  return [h('h1', {}, t('appcode.title')), h('p', {}, t('appcode.intro')), h('p', {}, h('strong', {}, args[0] || ''))];
}

// ── Pages: start and crew ─────────────────────────────────────────────────────

async function pageHome(args, params) {
  if (!S.me) { location.hash = '#/login'; return []; }
  if (!S.me.crew) return pageNoCrew();
  return pageCampaign();
}

// dialog is the design's dialog (.dlg + .scrim) instead of confirm(): resolves true when the main button is
// pressed. With input, the main button stays off until the text matches.
function dialog({ title, text, ok, input }) {
  return new Promise((resolve) => {
    const scrim = h('div', { class: 'scrim on' });
    let field = null;
    const okBtn = h('button', { class: 'btn pri' }, ok);
    const close = (v) => { dlg.classList.remove('on'); scrim.classList.remove('on'); pageStill(); setTimeout(() => { dlg.remove(); scrim.remove(); }, 250); resolve(v); };
    if (input) {
      field = h('input', { class: 'inp', autocomplete: 'off', 'aria-label': input.label });
      okBtn.disabled = input.match != null;
      if (input.match != null) field.oninput = () => { okBtn.disabled = field.value.trim() !== input.match; };
    }
    const dlg = h('div', { class: 'dlg', role: 'dialog', 'aria-modal': 'true', 'aria-label': title },
      h('div', { class: 'dh' }, h('div', {}, h('h3', {}, title)), h('button', { class: 'close', 'aria-label': t('ui.close'), onclick: () => close(false) }, ic('x'))),
      h('div', { class: 'db' }, h('p', {}, text), field ? h('div', { class: 'fld' }, h('label', {}, input.label), field) : ''),
      h('div', { class: 'df' }, okBtn, h('button', { class: 'btn ter', 'data-klick': 'back', onclick: () => close(false) }, t('ui.cancel'))));
    okBtn.onclick = () => close(field ? field.value.trim() : true);
    scrim.onclick = () => close(false);
    dlg.addEventListener('keydown', (e) => { if (e.key === 'Escape') close(false); });
    document.body.append(scrim, dlg);
    pageStill();
    requestAnimationFrame(() => { dlg.classList.add('on'); (field || okBtn).focus(); });
  });
}

// tgl is the design's switch (no check boxes).
function tgl(label, checked, onchange, opts = {}) {
  const inp = h('input', { type: 'checkbox', role: 'switch', checked, disabled: opts.disabled, 'aria-label': opts.solo ? label : null, value: opts.value || '' });
  if (onchange) inp.onchange = (e) => onchange(e.target.checked);
  return h('label', { class: 'tgl' + (opts.solo ? ' solo' : ''), title: opts.title || null }, opts.solo ? '' : h('span', {}, label), inp, h('i', { 'aria-hidden': 'true' }));
}

// crewNotices: a blocked crew, or one that nobody played in for long, as cards with the warning icon (no emojis).
// Deleting is final and at once, so there is no "being deleted" state.
function crewNotices(c) {
  const out = [];
  const note = (text) => out.push(h('div', { class: 'empty' }, h('span', { class: 'mk' }, ic('warn')), h('div', {}, h('p', {}, text))));
  if (c.blocked) note(t('crew.blocked'));
  if (c.inactive_delete_at) note(t('crew.inactive_delete', { date: fmtDay(c.inactive_delete_at) }));
  return out;
}

// No crew yet: creating one, joining one or taking over the own player from version 1 happen in the app (wish
// 22.12.: the dashboard only shows). Here a note says so; a browser without the app can sign out.
async function pageNoCrew() {
  const kids = [h('h2', {}, t('start.title', { name: S.me.name })), h('p', { class: 'lead' }, t('start.in_app'))];
  if (!inApp()) kids.push(h('p', { class: 'alt' }, h('button', { class: 'lnk', 'data-klick': 'back', onclick: logout }, t('nav.logout'))));
  return [wizCard(...kids)];
}

// ── Page: own profile ─────────────────────────────────────────────────────────



async function pageProfile(args) {
  if (!S.me) { location.hash = '#/login'; return []; }
  const me = S.me;
  if (args[0] === 'edit') return profileEdit();
  if (args[0] && args[0] !== me.id) return profileOf(args[0]);
  const [pd] = await Promise.all([profileData(me.id), loadFeed(), loadTitles()]);
  return [profileBanner({ name: me.name, avatar: me.avatar, level: me.level, rank: me.rank, characters: me.characters || [], title: me.title }, true),
    ...bestTiles({ level: me.level, rank: me.rank }, pd), ...gameCommands(pd), ...profileRecent(me.id, pd), ...profilePlaces(me.id, pd), ...profileChars(pd, me.characters),
    ...profileTitles(me.id, true, pd, me), ...secretCards(me)];
}

// profileData: one player's numbers for the profile, from the pages' own (stats.js: crewStats), so that a place here and a
// crown on Könige cannot say different things. null: not in the crew, or no answer.
async function profileData(id) {
  const d = await crewStats(true);
  const x = d && d.byAcc[id];
  if (!x) return null;
  // Who never played counts in no list: not as a place, not in a title's "who has it" (d.all).
  return { ...x, d, titles: x.titles || {}, values: x.values || {}, title: x.title || '', best: fastestMap(x, d), deaths: allDeaths(x, d), active: !!x.has_played, crew: x.has_played ? d.all : [...d.all, x],
    chars: d.characters.filter((c) => c.account === id) };
}

// gameCommands (design §129): the two commands of the game whose answers the app reads, to copy, under the numbers they
// go to. Only in the own profile, from the first character on: without one an answer has nowhere to go.
function gameCommands(pd) {
  if (!pd || !pd.chars.length) return [];
  const line = (cmd, key) => {
    const code = h('code', { id: 'cmd-' + key }, cmd);
    const btn = h('button', { class: 'btn ter', type: 'button', 'aria-describedby': 'cmd-' + key, onclick: async () => { if (await copyFrom(code)) saved(btn, t('ui.copied')); else msg(t('ui.copy_by_hand'), true); } }, t('ui.copy'));
    return h('div', {}, code, h('span', {}, t('profile.cmd_' + key)), btn);
  };
  return [h('section', { class: 'befehle', 'aria-labelledby': 'cmd-t' }, h('h3', { id: 'cmd-t' }, ic('chat', 's'), t('profile.cmd_title')), h('p', {}, t('profile.cmd_text')),
    h('div', {}, line('/deaths', 'deaths'), line('/played', 'played')), h('p', { class: 'hlp' }, t('profile.cmd_note')))];
}

// profileRecent (design: Zuletzt passiert): what the player did today, and their last five entries of the crew's feed.
function profileRecent(id, pd) {
  const mine = feedJoin((S.feed || []).filter((f) => f.account === id)).slice(0, 5), today = profileToday(pd);
  if (!mine.length && !today) return [];
  return [h('div', { class: 'ptitle' }, h('h2', {}, t('profile.recent')), h('button', { class: 'lnk tool', type: 'button', onclick: openFeed }, t('profile.recent_all'), ic('pfeil', 's'))), today,
    mine.length ? h('div', { class: 'feed' }, ...mine.map((f) => feedRow(f, true))) : ''];
}

// profileToday: maps, deaths and levels since midnight; nothing on a day without any.
function profileToday(pd) {
  const d = (pd && pd.today) || {}, up = d.level_from > 0 && d.level_to > d.level_from;
  if (!d.maps && !d.deaths && !up) return '';
  return h('p', { class: 'heute' }, ic('kalender', 's'), h('span', {}, t('st.today')), d.maps ? h('b', {}, tn('st.n_maps', d.maps)) : '',
    d.maps || d.deaths ? h('b', {}, tn('st.n_deaths', d.deaths || 0)) : '', // no death on a day with maps is worth saying
   
    up ? h('b', { class: 'auf' }, t('profile.lvl_up', { a: d.level_from, b: d.level_to })) : '');
}

// profilePlaces (design: Platz in der Crew): the player's place at nine crowns (rules: stats.js, crownGroups), and as
// tags the other crowns they hold: each crown once. All nine always (design §43): where the player is not counted yet, the
// tile is grey and says what is missing. Who never played has no places and does not see the block.
const PLACES = [['level', 'level'], ['camp_fast', 'akt'], ['king', 'map'], ['tier', 'stufe'], ['clean', 'schild'], ['safe', 'tod'], ['careful', 'grab'], ['fast', 'tacho'], ['fastest_map', 'zeit']];
function profilePlaces(id, pd) {
  if (!pd || pd.d.all.length < 2 || !pd.active) return [];
  const rules = Object.fromEntries(crownGroups(pd.d).flatMap(([, , crowns]) => crowns).map((c) => [c.k, c]));
  const held = crownsOf(id, pd.d), has = new Set(held.map((c) => c.k)), more = held.filter((c) => !PLACES.some(([k]) => k === c.k));
  // The fastest map counts without a death only: with maps but none of those, it says so.
  const need = (k) => (k === 'camp_fast' ? t(campDone(pd) ? 'profile.no_time' : 'st.need_camp') : k === 'fastest_map' && pd.maps.total ? t('profile.no_best') : rules[k].need ? rules[k].need() : t('profile.no_map'));
  const tile = ([k, icon]) => {
    const list = ranked(rules[k], pd.d.all), me = list.find((s) => s.x.account === id);
    if (!me) return h('div', { class: 'rk3 nw' }, h('span', { class: 'mk f' }, ic(icon)), h('b', {}, need(k)), h('span', {}, t('profile.pl_' + k)));
    const n = 1 + list.findIndex((s) => s.v === me.v); // the same value shares the place
    return h('div', { class: 'rk3' + (has.has(k) ? ' gold' : '') }, h('span', { class: 'mk f' }, ic(icon), has.has(k) ? ic('krone', 'crown') : ''), h('b', {}, n + '.'), h('span', {}, t('profile.pl_' + k)));
  };
  return [h('div', { class: 'ptitle' }, h('h2', {}, t('profile.places')), held.length ? h('span', { class: 'chip2' }, tn('profile.n_crowns', held.length)) : '',
    h('a', { class: 'lnk tool', href: '#/koenige' }, t('profile.places_all'), ic('pfeil', 's'))),
  h('div', { class: 'ranks2 neun' }, ...PLACES.map(tile)),
  more.length ? h('div', { class: 'kronen' }, h('span', {}, t('profile.crowns_more')), ...more.map((c) => h('span', { class: 'kron' }, ic('krone', 's'), h('b', {}, t('crown.' + c.k)), c.text))) : ''];
}

// profileChars: deaths and play time of each character, from two on (of a single one the tiles say it).
function profileChars(pd, list) {
  if (!pd || pd.chars.length < 2) return [];
  const build = Object.fromEntries((list || []).map((c) => [c.name, webLink(c.build_url)]));
  return [h('div', { class: 'ptitle' }, h('h2', {}, t('profile.chars_title'))),
    h('div', { class: 'card flush' }, sideways(h('table', { class: 'chtab' }, h('thead', {}, h('tr', {}, h('th', {}, t('profile.char')), h('th', { class: 'r' }, t('profile.t_level')), h('th', { class: 'r' }, t('stats.deaths')), h('th', { class: 'r' }, t('profile.t_played')))),
      h('tbody', {}, ...pd.chars.slice().sort((a, b) => (b.level || 0) - (a.level || 0)).map((c) => h('tr', {}, h('td', {}, h('b', {}, c.name), h('small', {}, [c.class, c.main ? t('profile.char_main') : ''].filter(Boolean).join(' · '),
        build[c.name] ? [' · ', h('a', { class: 'lnk', href: build[c.name], rel: 'noopener noreferrer', target: '_blank' }, t('crew.build'))] : '')),
      h('td', { class: 'r' }, String(c.level || '–')), h('td', { class: 'r' }, fmtNum(c.deaths || 0, 0)), h('td', { class: 'r' }, c.played ? fmtHM(c.played) : '–')))))))];
}

// profileEdit (#/profile/edit): name, picture, characters and the account are edited in the app (wish 22.12.: the
// dashboard shows, the app changes). A browser without the app keeps its language and signing out here; the app's
// own dashboard has neither and shows the profile.
async function profileEdit() {
  if (inApp()) { location.hash = '#/profile'; return []; }
  const setrow = (title, sub, action) => h('div', { class: 'setrow' }, h('div', {}, h('b', {}, title), sub ? h('small', {}, sub) : ''), action);
  return [h('div', { class: 'phead' }, h('div', {}, h('h1', {}, t('profile.lang_title')), h('p', {}, h('a', { class: 'lnk', href: '#/profile' }, t('profile.back'))))),
    h('section', { class: 'card' },
      setrow(t('profile.lang_title'), t('profile.lang_intro'), h('div', { class: 'seg', 'aria-label': t('nav.language') },
        ...S.langs.map((l) => h('button', { 'aria-pressed': String(l.code === S.lang), onclick: () => setLang(l.code) }, ic('check', 's'), l.name)))),
      setrow(t('nav.logout'), '', h('button', { class: 'btn ter', 'data-klick': 'back', onclick: logout }, t('nav.logout')))),
    h('p', { class: 'hlp' }, t('profile.in_app'))];
}

// profileOf: another member's profile (from the crew bar), read-only.
async function profileOf(id) {
  if (!S.members) await crewBar(S.me.crew || {});
  const m = (S.members || []).find((x) => x.id === id);
  if (!m) return [empty('spieler', t('profile.gone_title'), t('profile.gone'))];
  const [pd] = await Promise.all([profileData(id), loadFeed(), loadTitles()]);
  return [profileBanner({ ...m, title: (pd && pd.title) || m.title }, false), ...bestTiles(m, pd), ...profileRecent(id, pd), ...profilePlaces(id, pd), ...profileChars(pd, m.characters),
    ...profileTitles(id, false, pd)];
}

// ── Titel (design §34): the collection by group with search, filter and progress, a dialog per card, the own
// secret cards. The catalog comes from the server (/api/v2/titles: secret titles only as id, group, rarity, icon),
// the texts from lang/titles/<lang>.json (only the visible titles: secret ones are named to their holder by the
// server). Chosen in the app; the dashboard only shows. ──

// TITLE_ICON maps version 1's title icons onto the sprite (design §34).
const TITLE_ICON = { arrow: 'pfeil', blob: 'geheim', bolt: 'blitz', calendar: 'kalender', camera: 'bild', castle: 'burg', chain: 'kette', check: 'check', clock: 'zeit',
  cloud: 'wolke', coffee: 'kaffee', coins: 'muenzen', comet: 'komet', compass: 'kompass', cross: 'kreuz', crown: 'krone', eye: 'auge', flame: 'flamme', gear: 'zahnrad',
  gem: 'edelstein', ghost: 'geist', hammer: 'hammer', house: 'haus', key: 'schluessel', map: 'map', meteor: 'meteor', moon: 'mond', mountain: 'berg', music: 'musik',
  pad: 'controller', pin: 'nadel', power: 'energie', question: 'suche', rocket: 'rakete', shield: 'schild', skull: 'tod', snail: 'schnecke', sparkle: 'funkeln',
  spk: 'ton', star: 'stern', stop: 'stopp', sun: 'sonne', swords: 'schwerter', tomb: 'grab', trophy: 'pokal', up: 'level', users: 'crew', warn: 'warn', wings: 'fluegel' };
const titleIcon = (x) => TITLE_ICON[x && x.icon] || 'titel';
const RANK = { G: 1, S: 2, E: 3, L: 4, M: 5 };

async function loadTitles() {
  if (S.titles && S.titlesLang === S.lang) return S.titles;
  const get = async (c) => { try { const r = await fetch('lang/titles/' + c + '.json'); return r.ok ? await r.json() : {}; } catch (e) { return {}; } };
  const [cat, words, en] = await Promise.all([S.titles ? { ok: true, data: S.titleCat } : api('GET', '/api/v2/titles'), get(S.lang), S.lang === 'en' ? null : get('en')]);
  if (!cat.ok) return null;
  S.titleCat = cat.data;
  S.titleWords = { ...(en || {}), ...words };
  S.titlesLang = S.lang;
  S.titles = Object.fromEntries((cat.data.titles || []).map((x) => [x.id, x]));
  return S.titles;
}
const tw = (key, vars) => { let s = (S.titleWords || {})[key]; if (s === undefined) return t(key, vars); for (const [k, v] of Object.entries(vars || {})) s = s.split('{' + k + '}').join(String(v)); return s; };
const titleByID = (id) => (id && S.titles ? S.titles[id] : null);
const titleName = (x) => (S.titleWords || {})['title.' + x.id] || x.name || x.v1 || x.id;
const titleText = (x) => (S.titleWords || {})['title.' + x.id + '.text'] || x.text || '';
const rsym = (r) => ic('r-' + r, 'rsym r-' + r);
const rbadge = (r) => h('span', { class: 'rbadge r-' + r, title: tw('rarity.' + r) }, rsym(r));
const rword = (r) => h('span', { class: 'rword' }, rsym(r), h('span', { class: r === 'M' ? 'rt r-M' : null }, tw('rarity.' + r)));
const titleDate = (at) => (at < 0 ? tw('titles.got_before', { date: fmtDay(-at) }) : tw('titles.got', { date: fmtDay(at) }));

// titleProgress: how far an open title is, 0–99 (null where 2.0 does not count it yet, or for a time).
function titleProgress(x, values) {
  if (!x.counted || !x.stat || !x.target || x.stat === 'map_fastest') return null;
  return Math.min(99, Math.floor(100 * Math.min(values[x.stat] || 0, x.target) / x.target));
}

function profileTitles(id, own, pd, me) {
  if (!S.titles || !pd) return [];
  const have = (own && me && me.titles) || pd.titles || {};
  const worn = (own && me ? me.title : pd.title) || '';
  // Alone the group "together" is out of reach: it shows only what someone has of it from version 1 (design §66).
  const list = (S.titleCat.titles || []).filter((x) => !x.secret && (!alone() || x.group !== 'together' || have[x.id] !== undefined));
  const st = S.titleView = S.titleView || { f: 'alle', q: '' };
  const groups = h('div', {}), count = h('b', {}), bar = h('i');
  const draw = () => {
    let got = 0;
    const q = st.q.trim().toLowerCase();
    const parts = [];
    for (const g of S.titleCat.groups || []) {
      const cards = [], inGroup = list.filter((y) => y.group === g.id);
      for (const x of inGroup) {
        const at = have[x.id], on = at !== undefined, p = on ? 100 : titleProgress(x, pd.values);
        if (on) got++;
        if ((st.f === 'ja' && !on) || (st.f === 'nein' && on) || (st.f === 'bald' && (on || p === null || p < 60))) continue;
        if (q && !(titleName(x) + ' ' + titleText(x)).toLowerCase().includes(q)) continue;
        const r = x.rarity, icn = titleIcon(x);
        let foot;
        if (on) foot = h('span', { class: 'got' }, ic('check'), titleDate(at));
        else if (own && p !== null) { const b = h('i'); b.style.setProperty('width', p + '%'); foot = [h('span', { class: 'bar' }, b), p + ' %']; }
        else foot = x.counted ? '' : tw('titles.not_counted');
        cards.push(h('button', { class: 'tc r-' + r + (on ? ' on' : ' locked') + (x.id === worn ? ' worn' : ''), type: 'button', onclick: () => titleDialog(x, pd) },
          x.id === worn ? h('span', { class: 'tag' }, tw('titles.worn')) : '', ic(icn, 'wm'),
          h('span', { class: 'top' }, h('span', { class: 'mk' }, ic(icn), rbadge(r)), h('span', { class: 'n' + (on ? ' rt r-' + r : '') }, titleName(x))),
          h('span', { class: 'cond' }, titleText(x)), h('span', { class: 'foot2' }, foot, rword(r))));
      }
      if (cards.length) parts.push(h('div', { class: 'tgroup' }, h('h3', {}, h('span', { class: 'mk' }, ic(TITLE_ICON[g.icon] || 'titel')), tw('title.group.' + g.id),
        h('span', { class: 'rarw' }, '· ' + tw('title.group.' + g.id + '.text')),
        h('span', { class: 'chip2' }, tw('titles.count', { n: inGroup.filter((x) => have[x.id] !== undefined).length, of: inGroup.length }))), h('div', { class: 'tgrid' }, ...cards)));
    }
    groups.replaceChildren(...(parts.length ? parts : [empty('suche', tw('titles.none_match'), tw('titles.none_match_text'))]));
    count.textContent = tw('titles.count', { n: got, of: list.length });
    bar.style.setProperty('width', (list.length ? got / list.length * 100 : 0) + '%');
  };
  const seg = h('div', { class: 'seg', 'aria-label': tw('titles.filter') }, ...[['alle', 'titles.f_all'], ['ja', 'titles.f_have'], ['nein', 'titles.f_open'], ['bald', 'titles.f_soon']]
    .filter(([f]) => own || f !== 'bald').map(([f, key]) => h('button', { type: 'button', 'aria-pressed': String(st.f === f),
      onclick: (e) => { st.f = f; seg.querySelectorAll('button').forEach((b) => b.setAttribute('aria-pressed', String(b === e.currentTarget))); draw(); } }, ic('check', 's'), tw(key))));
  draw();
  // The last three with a known day; a title from before the app counted has none (negative).
  const latest = list.filter((x) => have[x.id] > 0).sort((a, b) => have[b.id] - have[a.id]).slice(0, 3);
  const recent = latest.length ? h('div', { class: 'neulich' }, h('span', {}, t('profile.titles_last')), ...latest.map((x) => h('button', { type: 'button', class: 'r-' + x.rarity, onclick: () => titleDialog(x, pd) },
    ic(titleIcon(x), 's'), h('b', { class: 'rt r-' + x.rarity }, titleName(x)), h('time', {}, fmtDay(have[x.id]))))) : '';
  return [h('div', { class: 'ptitle', id: 'titel' }, h('h2', {}, t('profile.titles')),
    h('label', { class: 'search tool' }, ic('suche', 's'), h('input', { value: st.q, placeholder: tw('titles.search'), 'aria-label': tw('titles.search'), oninput: (e) => { st.q = e.target.value; draw(); } })), seg),
  h('div', { class: 'prog' }, count, h('span', { class: 'bar' }, bar), h('span', { class: 'phint' }, tw('titles.count_hint'))), recent, groups];
}

// titleDialog (design .dlg#tdlg): the title, its rarity and group, what it takes, when it was reached or how far,
// and who in the crew has it. No "wear" here: titles are chosen in the app.
// pageStill holds the page still while a dialog or panel lies over it (nixny, 22.12.: the page scrolled on behind a
// title's popup). It looks at what is open, so it cannot get out of step. Where the scroll bar takes room, its
// width stays free and nothing jumps sideways.
function pageStill() {
  const root = document.documentElement;
  const open = !!document.querySelector('.scrim.on');
  if (open === (root.dataset.still === '1')) return;
  if (open) {
    const gap = innerWidth - root.clientWidth;
    root.dataset.still = '1';
    root.style.setProperty('overflow', 'hidden');
    if (gap > 0) document.body.style.setProperty('padding-right', gap + 'px');
  } else {
    delete root.dataset.still;
    root.style.removeProperty('overflow');
    document.body.style.removeProperty('padding-right');
  }
}

// tabInside keeps Tab within a dialog or panel while it is open.
function tabInside(box, e) {
  if (e.key !== 'Tab') return;
  const f = [...box.querySelectorAll('button, input, textarea, select, a[href]')].filter((x) => !x.disabled && x.offsetParent !== null);
  if (!f.length) return;
  const first = f[0], last = f[f.length - 1];
  if (e.shiftKey && (document.activeElement === first || document.activeElement === box)) { e.preventDefault(); last.focus(); }
  else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
}

function titleDialog(x, pd) {
  const opener = document.activeElement;
  document.getElementById('tdlg')?.remove();
  let scrim = document.getElementById('scrim');
  if (!scrim) { scrim = h('div', { class: 'scrim', id: 'scrim' }); document.body.append(scrim); }
  const r = x.rarity, icn = titleIcon(x), at = pd.titles[x.id], on = at !== undefined;
  const p = on ? 100 : titleProgress(x, pd.values);
  const crew = (pd.crew || []).map((a) => ({ a, at: a.titles[x.id] }));
  const close = () => { dlg.classList.remove('on'); scrim.classList.remove('on'); pageStill(); setTimeout(() => dlg.remove(), 250); if (opener && document.contains(opener)) opener.focus({ preventScroll: true }); };
  let prog = '';
  if (on) prog = h('p', { class: 'hlp' }, ic('check', 's'), ' ', at < 0 ? tw('titles.reached_before', { date: fmtDay(-at) }) : tw('titles.reached_on', { date: fmtDay(at) }));
  else if (p !== null) { const b = h('i'); b.style.setProperty('width', p + '%'); prog = h('div', { class: 'prog mt12' }, h('span', { class: 'bar' }, b), h('b', {}, p + ' %')); }
  else if (!x.counted) prog = h('p', { class: 'hlp' }, tw('titles.not_counted'));
  const dlg = h('div', { class: 'dlg r-' + r + (on ? ' have' : ''), id: 'tdlg', role: 'dialog', 'aria-modal': 'true', 'aria-labelledby': 'tdn' }, ic(icn, 'wm'),
    h('div', { class: 'dh' }, h('span', { class: 'mk big', id: 'tdi' }, ic(icn), rbadge(r)), h('div', {}, h('h3', { id: 'tdn', class: 'rt r-' + r }, titleName(x)),
      h('div', { class: 'rar r-' + r }, rword(r), ' · ' + tw('title.group.' + x.group))), h('button', { class: 'close', type: 'button', 'aria-label': t('feed.close'), onclick: close }, ic('x'))),
    h('div', { class: 'db' }, h('p', { class: 'cond2' }, titleText(x)), prog,
      S.info.solo ? '' : h('h4', {}, tw('titles.in_crew', { n: crew.filter((c) => c.at !== undefined).length, of: crew.length })),
      S.info.solo ? '' : h('div', { class: 'crewlist' }, ...crew.map((c) => h('div', { class: c.at === undefined ? 'no' : null }, avatar(S.members && S.members.find((m) => m.id === c.a.account) || { name: c.a.name }), c.a.name,
        h('time', {}, c.at === undefined ? tw('titles.not_yet') : fmtDay(Math.abs(c.at))))))));
  dlg.addEventListener('keydown', (e) => { if (e.key === 'Escape') close(); else tabInside(dlg, e); });
  scrim.onclick = close;
  document.body.append(dlg);
  scrim.classList.add('on'); pageStill(); // at once, not with the next frame: a window in the background draws none
  requestAnimationFrame(() => { dlg.classList.add('on'); dlg.querySelector('.close').focus({ preventScroll: true }); });
}

// secretCards (design: Deine geheimen Karten): only on the own profile and only reached ones; the server names
// them to their holder only (me.secret_titles). Before one is reached, nothing at all.
function secretCards(me) {
  const held = (me.secret_titles || []).filter((x) => me.titles && me.titles[x.id] !== undefined);
  if (!held.length) return [];
  return [h('div', { class: 'secret' }, h('h3', {}, h('span', { class: 'mk' }, ic('geheim')), tw('titles.secret_title', { n: held.length })), h('p', {}, tw('titles.secret_intro')),
    h('div', { class: 'tgrid' }, ...held.map((x) => {
      const en = S.lang !== 'de'; // the server names them in German (version 1) and, where it has them, in English
      const name = (en && x.name_en) || x.v1 || x.name || x.id, how = (en && (x.hint_en || x.text_en)) || x.hint || x.text;
      return h('div', { class: 'tc on r-' + (x.rarity || 'G') }, h('div', { class: 'top' }, h('span', { class: 'mk' }, ic(titleIcon(x))), h('span', { class: 'n rt r-' + (x.rarity || 'G') }, name)),
        h('div', { class: 'cond' }, how ? tw('titles.secret_how', { how }) : titleDate(me.titles[x.id])));
    })))];
}

// placeName: where someone is in the campaign (package gameplay: rank).
function placeName(rank) {
  return rank >= 1000 ? t('place.endgame') : rank > 200 ? t('place.cruel', { n: rank - 200 }) : rank > 100 ? t('place.interlude', { n: rank - 100 }) : rank ? t('place.act', { n: rank }) : '';
}

// profileBanner is the design's .banner: picture with level, name, main character and build link.
function profileBanner(p, own) {
  const main = (p.characters || []).find((x) => x.main) || (p.characters || [])[0];
  const meta = [main ? main.name + (main.class ? ' (' + main.class + ')' : '') : '', placeName(p.rank), p.status === 'live' ? t('crew.st_live', { area: p.area || '' }) : ''].filter(Boolean);
  // The banner and the frame follow the level tier (design §12/§13); the name wears the colour of the worn title's
  // rarity (G, S, E, L, M; G until titles come with the data).
  const tier = lvTier(p.level || 0);
  const wt = titleByID(p.title); // the worn title (design §34): its rarity colours the name, its line stands under it
  const rar = wt ? wt.rarity : 'G';
  return h('div', { class: 'banner', 'data-lf': String(tier) },
    // The frame carries the level's ring; the picture inside is plain. With the level it drew a ring of its own, so
    // two rings lay in each other (nixny, 22.12.: "ringe sind verbuggt").
    h('div', { class: 'frame lf' + tier }, avatar({ ...p, level: 0 }), p.level ? h('span', { class: 'lv' }, String(p.level)) : ''),
    h('div', { class: 'nm' }, h('h1', { class: wt ? 'rt r-' + rar : null }, p.name),
      wt ? h('div', { class: 'tt r-' + rar }, ic('titel'), h('span', { class: 'rt r-' + rar }, tw('titles.quote', { t: titleName(wt) })), h('small', { class: 'rlab' }, rsym(rar), h('span', { class: rar === 'M' ? 'rt r-M' : null }, tw('rarity.' + rar)))) : '',
      h('div', { class: 'meta' }, meta.join(' · '),
      main && webLink(main.build_url) ? [meta.length ? ' · ' : '', h('a', { class: 'lnk', href: main.build_url, rel: 'noopener noreferrer', target: '_blank' }, t('profile.build_view'))] : '')),
    '');
}

// bestTiles (design: Bestwerte): the player's own values that have data yet, otherwise the empty block (the grid must not
// jump). Their places in the crew stand below (profilePlaces), the time away on Kurioses.
function bestTiles(p, pd) {
  const tiles = [];
  const tile = (icon, key, v, sub) => h('div', { class: 'tile' }, h('span', { class: 'k' }, ic(icon, 's'), t(key)), h('span', { class: 'v' }, v), sub ? h('span', { class: 's' }, sub) : '');
  const camp = (pd && pd.camp) || {};
  if (p.level) tiles.push(tile('level', 'profile.t_level', String(p.level), p.level < 100 ? t('profile.t_level_sub', { n: 100 - p.level }) : t('profile.t_level_max')));
  if (p.rank) tiles.push(tile('akt', 'profile.t_place', placeName(p.rank), camp.secs ? t(camp.done ? 'profile.t_place_done' : 'profile.t_place_sub', { time: fmtHM(camp.secs) }) : ''));
  if (pd && pd.maps.total) tiles.push(tile('map', 'profile.t_maps', String(pd.maps.total), t('profile.t_maps_clean', { n: pd.maps.clean_runs || 0 })));
  if (pd && pd.best) tiles.push(tile('zeit', 'profile.t_fast', fmtMS(pd.best[1]), pd.best[0]));
  if (pd && pd.deaths) { // where they were; with one part only its name, the number stands above
    const parts = [[pd.cd, 'nav.campaign'], [pd.endd, 'nav.endgame'], [pd.deaths - pd.cd - pd.endd, 'profile.d_nowhere']].filter(([n]) => n > 0);
    tiles.push(tile('tod', 'profile.t_deaths', fmtNum(pd.deaths, 0), parts.map(([n, key]) => ((parts.length > 1 ? fmtNum(n, 0) + ' ' : '') + t(key)).replaceAll(' ', '\u00a0')).join(' · ')));
  }
  if (pd && pd.worst_area) tiles.push(tile('grab', 'profile.t_worst', pd.worst_area.area, t('profile.t_worst_sub', { n: pd.worst_area.n })));
  if (pd && pd.played) tiles.push(tile('zeit', 'profile.t_played', fmtHM(pd.played), ''));
  // The kind of input comes from the app's counters; until there are any, the tile says so.
  if (pd && tiles.length) {
    const kbm = (pd.input || {}).kbm || 0, pad = (pd.input || {}).pad || 0;
    tiles.push(tile('controller', 'profile.t_input', kbm + pad ? t(pad > kbm ? 'profile.t_input_pad' : 'profile.t_input_kbm') : '–',
      kbm + pad ? t('profile.t_input_sub', { p: Math.round(Math.max(kbm, pad) / (kbm + pad) * 100) }) : t('st.collects')));
  }
  return [h('div', { class: 'ptitle' }, h('h2', {}, t('profile.best'))),
    tiles.length ? h('div', { class: 'best' }, ...tiles) : empty('level', t('profile.best_empty_title'), t('profile.best_empty'))];
}

// ── Page: report a problem ────────────────────────────────────────────────────

async function pageBug() {
  if (!S.me) { location.hash = '#/login'; return []; }
  // Reports go to the app's developer (decided 21.12.), sent by the app on this PC. A server's own dashboard has no
  // app behind it: there, the public GitHub issue only. The solo server's dashboard was opened by the app: its
  // player is sent to the app's own "Report a bug", not told to open the dashboard through the app.
  if (!S.info.local) {
    return [h('div', { class: 'phead' }, h('div', {}, h('h1', {}, t('bug.title')), h('p', {}, t(S.info.solo ? 'bug.intro_solo' : 'bug.intro_web')))),
      h('div', { class: 'arow' }, h('a', { class: 'btn ' + (S.info.solo ? 'ter' : 'pri'), href: S.info.issues_url + '/new', rel: 'noopener', target: '_blank' }, ic('pfeil', 's'), t('bug.github_open')))];
  }
  const out = [h('h1', {}, t('bug.title'))];
  const ri = await api('GET', '/local/report');
  const info = ri.ok ? ri.data : { discord: false, support_url: '', issues_url: S.info.issues_url };
  out.push(h('p', { class: 'lead' }, t(info.discord ? 'bug.intro' : 'bug.intro_github')));
  const result = h('div', {});
  const talk = () => info.support_url ? h('a', { class: 'lnk', href: info.support_url, rel: 'noopener', target: '_blank' }, t('bug.talk')) : '';
  const github = (url) => h('a', { class: info.discord ? 'lnk' : 'btn pri', href: url, rel: 'noopener', target: '_blank' }, t('bug.github_open'));
  // What goes out, shown before sending (design .preview): only what the player wrote or pasted, plus the app's
  // version, kind of crew and system.
  const item = (key) => h('li', {}, ic('check', 's'), t(key));
  const pv = h('ul', {});
  const text = h('textarea', { id: 'bugtext', class: 'inp', name: 'text', rows: 5, required: true, minlength: 10, maxlength: 1500 });
  const contact = h('input', { id: 'bugcontact', class: 'inp', name: 'contact', maxlength: 100, value: (info.contact || (S.me.discord ? S.me.name : '')).slice(0, 100) });
  // The app's own log and the game's log without any chat line go along unless switched off (decided 21.12.),
  // both cleaned by the app; the player sees exactly those texts before sending.
  const logView = (summary) => {
    const box = h('textarea', { class: 'inp', rows: 8, readonly: true, 'aria-label': summary });
    return { box, el: h('details', { class: 'adv' }, h('summary', {}, summary), box) };
  };
  const appView = logView(t('bug.log_show')), gameView = logView(t('bug.game_log_show'));
  let logs = null;
  const loadLogs = async (e) => {
    if (!e.target.open || logs) return;
    const r = await api('GET', '/local/report/log');
    logs = r.ok ? r.data : {};
    appView.box.value = logs.log || t('bug.log_empty');
    gameView.box.value = logs.game_log || t('bug.log_empty');
  };
  appView.el.ontoggle = loadLogs;
  gameView.el.ontoggle = loadLogs;
  const withLog = tgl(t('bug.with_log'), true, () => showPv());
  const withGame = tgl(t('bug.with_game_log'), true, () => showPv());
  const logOn = () => info.discord && withLog.querySelector('input').checked;
  const gameOn = () => info.discord && withGame.querySelector('input').checked;
  const showPv = () => {
    pv.replaceChildren(item('bug.pv_text'), contact.value.trim() ? item('bug.pv_contact') : '', logOn() ? item('bug.pv_log') : '',
      gameOn() ? item('bug.pv_game_log') : '', item('bug.pv_app'));
    appView.el.hidden = !logOn();
    gameView.el.hidden = !gameOn();
  };
  contact.oninput = showPv;
  showPv();
  out.push(h('section', { class: 'card' }, form(async (v) => {
    const r = await api('POST', '/api/v2/bug', { text: v.text, contact: v.contact, with_log: logOn(), with_game_log: gameOn() });
    const url = (r.data && r.data.issue_url) || info.issues_url + '/new';
    if (r.ok && r.data.sent) {
      text.value = ''; showPv();
      msg(t('bug.sent'));
      result.replaceChildren(h('div', { class: 'arow' }, h('span', {}, ic('check', 's'), ' ', t('bug.sent')), talk()));
      return;
    }
    if (r.ok) { // this build has no way to Discord: the prepared issue
      result.replaceChildren(h('div', { class: 'arow' }, h('span', {}, t('bug.github_ready')), github(url)));
      return;
    }
    msg(errText(r), true);
    result.replaceChildren(h('div', { class: 'arow' }, h('span', {}, t('bug.not_sent_hint')), github(url)));
  },
  h('div', { class: 'fld' }, h('label', { for: 'bugtext' }, t('bug.text_label')), text, h('small', { class: 'hlp' }, t('bug.text_hint'))),
  h('div', { class: 'fld' }, h('label', { for: 'bugcontact' }, t('bug.contact_label')), contact, h('small', { class: 'hlp' }, t(contact.value ? 'bug.contact_known' : 'bug.contact_hint'))),
  // The GitHub issue is public and goes without the log: the switch is only there when the report goes to Discord.
  info.discord ? [withLog, withGame] : '',
  h('div', { class: 'preview' }, h('p', { class: 'ch' }, ic('auge', 's'), t('bug.pv_title')), pv, appView.el, gameView.el, h('p', {}, t(info.discord ? 'bug.privacy' : 'bug.privacy_github'))),
  h('div', { class: 'arow' }, h('button', { class: 'btn pri' }, t(info.discord ? 'bug.send' : 'bug.prepare')),
    info.discord ? h('a', { class: 'lnk', href: info.issues_url + '/new', rel: 'noopener', target: '_blank' }, t('bug.github')) : '', talk())), result));
  return out;
}

// ── Page: operator backend ────────────────────────────────────────────────────

async function pageOperator() {
  if (!S.me || !S.me.operator) return [empty('geheim', t('op.title'), t('err.auth.forbidden'))];
  const r = await api('GET', '/api/v2/op/overview');
  if (!r.ok) return [h('p', {}, errText(r))];
  const d = r.data;
  const out = [h('h1', {}, t('op.title')), h('p', {}, t('op.counts', { accounts: d.accounts, crews: (d.crews || []).length }))];

  out.push(h('h2', {}, t('op.reports_title')));
  const rl = h('ul', {});
  for (const rp of d.reports || []) {
    rl.append(h('li', {}, fmtDate(rp.created), ' – ', rp.crew_name || rp.crew_id, ' – ', rp.media_name || rp.media_id, ' (', t('kind.' + rp.kind), ') – ',
      '„', rp.reason, '“ ', rp.url ? h('a', { href: rp.url, target: '_blank', rel: 'noopener' }, t('op.open')) : '', ' ',
      h('button', { onclick: () => act('POST', '/api/v2/op/media/block', { id: rp.media_id, blocked: !rp.blocked }, t('admin.saved')) }, rp.blocked ? t('op.unblock') : t('op.block')), ' ',
      h('button', { onclick: async () => (await dialog({ title: t('op.delete_media'), text: t('op.delete_media_confirm'), ok: t('op.delete_media') })) && act('POST', '/api/v2/op/media/block', { id: rp.media_id, delete: true }, t('admin.saved')) }, t('op.delete_media')), ' ',
      h('button', { onclick: () => act('POST', '/api/v2/op/report/done', { id: rp.id }, t('admin.saved')) }, t('op.done'))));
  }
  out.push(rl.children.length ? rl : h('p', {}, t('admin.none')));

  out.push(h('h2', {}, t('op.crews_title')));
  const cl = h('ul', {});
  for (const c of d.crews || []) {
    cl.append(h('li', {}, h('strong', {}, c.Name), ' – ', t('op.crew_line', { n: c.Members, media: fmtBytes(c.MediaBytes), date: fmtDate(c.LastActive) }),
      c.Blocked ? ' – ' + t('op.crew_blocked') : '', ' ',
      h('button', { onclick: () => act('POST', '/api/v2/op/crew/block', { id: c.ID, blocked: !c.Blocked }, t('admin.saved')) }, c.Blocked ? t('op.unblock') : t('op.block'))));
  }
  out.push(cl.children.length ? cl : h('p', {}, t('admin.none')));
  return out;
}

// ── Start ─────────────────────────────────────────────────────────────────────

// crewReopened: the dashboard window was closed and opened again (the Mac keeps its window and calls this when it
// shows it anew): back on the own profile.
window.crewReopened = () => { location.hash = S.me ? '#/profile' : '#/login'; };

// In the app's dashboard window (WebView2), links that open a new tab go to the default browser instead of a bare
// second window: the app opens them (/local/open, https only).
document.addEventListener('click', (e) => {
  const a = e.target.closest && e.target.closest('a[target=_blank]');
  if (!a || !S.info || !S.info.local || !(window.chrome && window.chrome.webview) || !/^https:\/\//.test(a.href)) return;
  e.preventDefault();
  api('POST', '/local/open', { url: a.href });
});

(async function start() {
  const [info, langs] = await Promise.all([api('GET', '/api/v2/info'), api('GET', '/api/v2/langs')]);
  S.info = info.data || {};
  S.langs = (langs.data && langs.data.langs) || [{ code: 'en', name: 'English' }];
  await refreshMe();
  if (S.info.local) {
    await appLang();
    followAppLang();
    try { S.sound = await (await fetch('/local/sound')).json(); } catch (e) { S.sound = null; }
  } else if (S.info.solo) followAppLang();
  klickSet();
  await loadLang(pickLang());
  // The dashboard starts on the player's own profile (wish 22.12.); a page named in the address stays. The solo
  // server's sign-in sends every new window to #/: there the first load of a window goes to the profile too.
  let fresh = !location.hash;
  if (S.info.solo) {
    try { fresh = fresh || (location.hash === '#/' && !sessionStorage.getItem('pc_opened')); sessionStorage.setItem('pc_opened', '1'); } catch (e) { /* no storage */ }
  }
  if (fresh) location.hash = S.me ? '#/profile' : '#/login';
  // The design's welcome animation (welcome.js): every time the dashboard opens (wish 22.12.), before the first page
  // is drawn. The pages change without loading anew, so it does not run again while the dashboard is open.
  if (window.crewWelcome) {
    crewWelcome({ target: '.brand img', skipText: t('welcome.skip'), ...welcomeSound() });
  } else document.documentElement.classList.remove('cw-wait'); // the dark cover of the first picture (index.html, design §48)
  render();
})();
