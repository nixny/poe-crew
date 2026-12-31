// Crew app page (version 2 prototype). The same small helpers as the dashboard, no frameworks, no styling.
// The page talks only to the app itself (127.0.0.1); the app talks to the crew's server.
'use strict';

const SECRET = location.hash.slice(1); // handed over by the app when it opened this page
const S = { state: null, lang: 'en', dict: {}, fallback: {} };

// t is a text in the player's language. A text may have its own wording for the Mac (key@mac: other keys, the
// menu bar instead of the tray), and {pc} names the computer the way its owner does ("PC" or "Mac").
function t(key, vars) {
  const mac = (S.state || {}).platform === 'darwin';
  let s;
  if (vars && Number(vars.n) === 1) s = S.dict[key + '#one'] ?? S.fallback[key + '#one'];
  // Playing alone there is no crew to speak of: a text that names it has a second wording (design §88).
  if (((S.state || {}).solo || {}).on) s = s ?? S.dict[key + '@solo'] ?? S.fallback[key + '@solo'];
  if (mac) s = s ?? S.dict[key + '@mac'] ?? S.fallback[key + '@mac'];
  s = s ?? S.dict[key] ?? S.fallback[key] ?? key;
  if (vars) for (const [k, v] of Object.entries(vars)) s = s.split('{' + k + '}').join(String(v));
  return s.includes('{pc}') ? s.split('{pc}').join(mac ? 'Mac' : 'PC') : s;
}

// One click, one action: while what a control started still runs, more clicks on it do nothing, also when the
// page was drawn again meanwhile (the control is known by its kind and its words). A double or triple click, or
// hammering a button, starts things once (found by clicking through like an impatient user, 22.12.).
const clicksRunning = new Set();
const pause = (ms) => new Promise((r) => setTimeout(r, ms));
// opened: for buttons that open something outside this window (the dashboard, Discord, a test card): the system
// needs a moment to show it, and a second click in that moment would open it twice.
const opened = (p) => Promise.all([p, pause(1200)]).then(([r]) => r);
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

function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === 'onclick' && typeof v === 'function') el.onclick = oneAtATime(el, v);
    else if (k.startsWith('on') || k === 'value' || k === 'checked' || k === 'selected') el[k] = v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  // Text fields hold names, codes and addresses: no suggestions, corrections or capitals from the system (macOS showed
  // an old name under one, Mac test 22.12.).
  if (tag === 'input' && (!attrs || !attrs.type || attrs.type === 'text')) {
    if (!(attrs && attrs.autocomplete)) el.setAttribute('autocomplete', 'off');
    el.setAttribute('autocorrect', 'off');
    el.setAttribute('autocapitalize', 'off');
    el.spellcheck = false;
  }
  for (const kid of kids.flat(Infinity)) if (kid !== null && kid !== undefined && kid !== false) el.append(kid);
  return el;
}

async function api(method, path, body) {
  const opt = { method, headers: { 'X-PoeCrew-UI': SECRET } };
  if (body !== undefined) { opt.body = JSON.stringify(body); opt.headers['Content-Type'] = 'application/json'; }
  try {
    const r = await fetch(path, opt);
    return await r.json();
  } catch (e) { return { error: 'app.unreachable' }; }
}

async function loadLang(code) {
  const get = async (c) => { try { const r = await fetch('lang/' + c + '.json'); return r.ok ? await r.json() : {}; } catch (e) { return {}; } };
  if (!Object.keys(S.fallback).length) S.fallback = await get('en');
  S.dict = code === 'en' ? S.fallback : await get(code);
  S.lang = code;
  document.documentElement.lang = code;
}

// msg shows a result, an error (isError true) or, with isError 'busy', something still in progress, as the design's
// banner (.ban) with an icon. 'danger' is in progress too, but red like the question before it (dialog's danger):
// for what is gone for good afterwards (nixny, 25.12.).
function msg(text, isError) {
  const el = document.getElementById('ban');
  if (!el) return;
  clearTimeout(msg.timer);
  msgHold.sync = null;
  el.classList.remove('hold');
  if (!text) { banOff(el); return; }
  const danger = isError === 'danger', busy = danger || isError === 'busy';
  el.classList.toggle('endgueltig', danger);
  el.replaceChildren(h('span', { class: 'mk' }, ic(busy ? 'zeit' : isError ? 'warn' : 'check')), h('div', {}, h('b', {}, text)),
    h('button', { class: 'close', 'aria-label': t('ui.close'), onclick: () => banOff(el) }, ic('x')),
    busy ? '' : h('i', { class: 'bant' }));
  el.dataset.kind = busy ? 'busy' : isError ? 'err' : 'ok'; // the design colours the three apart
  el.classList.add('on');
  if (window.crewKlick && !busy) crewKlick.play(isError ? 'bad' : 'ok'); // heard and felt as well (klick.js)
  if (!busy) msgTime(el, isError ? 8000 : 4000);
  standShow(); // those that stand make room
}

// banOff puts a message away; those that stand (standShow) move up again. The orange one of the log comes back after it.
function banOff(el) {
  el.classList.remove('on', 'hold');
  standShow();
}

// msgTime lets a message stand for ms and shows how long with the bar (.bant runs in --ms, the design's). While the
// pointer or the focus is on the message, the time stands still and so does the bar (.hold); after that the rest
// runs on (nixny, 23.12.: "meldungen sollen eine Ablaufbar bekommen die stehen bleibt wenn man drüber bleibt").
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
  const run = () => { since = Date.now(); msg.timer = setTimeout(() => { msgHold.sync = null; banOff(el); }, left); };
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

// skel is the design's loading placeholder (.skel) instead of "Loading …": calm blocks in the shape of what
// comes, shown only when loading takes longer than 200 ms.
function skel(label) {
  const el = h('div', { class: 'skel', hidden: true, role: 'status', 'aria-label': label || t('crew.loading') }, h('i', { class: 's' }), h('i', {}), h('i', {}));
  setTimeout(() => { el.hidden = false; }, 200);
  return el;
}

// saved shows on a button that what it started worked (design §37, .btn.saved): a short pulse, green, with a word
// ("Saved", "Copied") for 1.2 s, then the button as before.
function saved(btn, word) {
  if (!btn || btn.classList.contains('saved')) return;
  const was = [...btn.childNodes];
  btn.classList.add('saved');
  btn.replaceChildren(ic('check', 's'), word);
  setTimeout(() => { if (btn.isConnected) { btn.classList.remove('saved'); btn.replaceChildren(...was); } }, 1200);
}
// copyBtn copies a text and says so on the button itself.
function copyBtn(text, cls) {
  const b = h('button', { type: 'button', class: cls === 'lnk' ? cls : 'btn ' + (cls || 'ter'), onclick: async () => {
    if (!navigator.clipboard) return msg(t('err.unknown'), true);
    await navigator.clipboard.writeText(typeof text === 'function' ? text() : text);
    saved(b, t('p2p.copied'));
  } }, t('admin.copy'));
  return b;
}

// ic is an icon from the design's sprite (in the page).
function ic(name, cls) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('class', 'i' + (cls ? ' ' + cls : ''));
  const use = document.createElementNS('http://www.w3.org/2000/svg', 'use');
  use.setAttribute('href', '#i-' + name);
  svg.appendChild(use);
  return svg;
}

// tgl is the design's switch (no check boxes); label may be text or nodes, big for the main switch of a page.
function tgl(label, checked, onchange, opts = {}) {
  const inp = h('input', { type: 'checkbox', role: 'switch', checked, 'aria-label': opts.solo ? label : null });
  if (onchange) inp.onchange = (e) => { glide = Date.now() + 110; onchange(e.target.checked); };
  return h('label', { class: 'tgl' + (opts.big ? ' big' : '') + (opts.solo ? ' solo' : '') }, opts.solo ? '' : h('span', {}, label), inp, h('i', { 'aria-hidden': 'true' }));
}

// dialog is the design's dialog (.dlg + .scrim) instead of confirm()/alert(); resolves true for the main button.
// With tick, the main button stays off until the box is switched on. The box stands in the foot, right above the
// button it frees, and the foot never scrolls away: in a low window it lay hidden (the Mac session, 25.12.).
// With input ({label, match}) it shows a field and resolves to its text; the main button waits until it matches.
// first: a notice above everything else, built with the function that closes the dialog (its button leads away).
// danger: red, for what is gone for good afterwards (nixny, 25.12.): uninstalling, deleting the crew or the account.
// Resetting too, by his word ("das zurück setzen poup auch rot"), though its old data stays in a folder of its own.
// hold: the question "are you sure" is asked once, and its main button must be held for a moment; a plain click or a
// short key press does nothing (nixny, 28.12.: "das nachfrage menü ist immer mit halten"; before, some asked twice).
// While it is held the button carries .drueckt and fills in --ms (the design's); letting go, leaving it or losing the
// focus starts over. Without hold: what asks for a consent or a text, or only informs.
const HOLD = 1200;
function dialog({ title, text, ok, cancel, list, tick, input, first, danger, hold }) {
  return new Promise((resolve) => {
    const scrim = h('div', { class: 'scrim on' });
    const okBtn = h('button', { class: 'btn pri' }, ok || t('ui.ok'));
    const opener = document.activeElement;
    // After a held yes the focus does not go back to the button that opened the dialog: the key is still down, and its
    // repeat pressed that button again, so the first question came up once more (found by the Mac session, 25.12.).
    const close = (v) => { dlg.classList.remove('on'); scrim.classList.remove('on'); pageStill(); setTimeout(() => { dlg.remove(); scrim.remove(); }, 250); if (!(hold && v)) focusBack(opener); resolve(v); };
    let sw = '';
    if (tick) { sw = tgl(tick, false, (on) => { okBtn.disabled = !on; }); okBtn.disabled = true; }
    let field = null;
    if (input) {
      // With match the text must be typed exactly (deleting); without, it is free (a reason).
      field = h('input', { id: 'dlgin', class: 'inp', autocomplete: 'off', oninput: () => { okBtn.disabled = input.match != null && field.value.trim() !== input.match; } });
      sw = h('div', { class: 'fld' }, h('label', { for: 'dlgin' }, input.label), field);
      okBtn.disabled = input.match != null;
    }
    const dlg = h('div', { class: danger ? 'dlg endgueltig' : 'dlg', role: 'dialog', 'aria-modal': 'true', 'aria-label': title, tabindex: '-1' },
      h('div', { class: 'dh' }, danger ? h('span', { class: 'mk' }, ic('warn')) : '', h('div', {}, h('h3', {}, title)), h('button', { class: 'close', 'aria-label': t('ui.close'), onclick: () => close(false) }, ic('x'))),
      h('div', { class: 'db' }, first ? first(() => close(false)) : '', h('p', {}, text), list ? h('ul', {}, ...list.map((x) => h('li', {}, x))) : '', tick ? '' : sw),
      h('div', { class: 'df' }, tick ? sw : '', hold ? h('p', { class: 'halt' }, t('ui.hold')) : '', okBtn, cancel === false ? '' : h('button', { class: 'btn ter', 'data-klick': 'back', onclick: () => close(false) }, cancel || t('ui.cancel'))));
    if (hold) {
      let held = 0;
      const press = () => { if (held || okBtn.disabled) return; okBtn.classList.add('drueckt'); held = setTimeout(() => { held = 0; close(field ? field.value.trim() : true); }, HOLD); };
      const release = () => { clearTimeout(held); held = 0; okBtn.classList.remove('drueckt'); };
      okBtn.classList.add('halten');
      okBtn.style.setProperty('--ms', HOLD + 'ms');
      okBtn.addEventListener('pointerdown', (e) => { if (e.button === 0) press(); });
      for (const ev of ['pointerup', 'pointerleave', 'pointercancel', 'blur', 'keyup']) okBtn.addEventListener(ev, release);
      okBtn.addEventListener('keydown', (e) => { if (e.key === ' ' || e.key === 'Enter') { e.preventDefault(); if (!e.repeat) press(); } });
    } else okBtn.onclick = () => close(field ? field.value.trim() : true);
    scrim.onclick = () => close(false);
    dlgKeys(dlg, () => close(false));
    document.body.append(scrim, dlg);
  pageStill();
    // The focus goes to the field, else to the dialog itself: Enter right after it opened must not confirm
    // (these dialogs ask before something is removed).
    requestAnimationFrame(() => { dlg.classList.add('on'); (field || dlg).focus(); });
  });
}

// pageStill holds the page still while a dialog lies over it (nixny, 22.12.: the dashboard scrolled on behind a
// popup; the same rule here). It looks at what is open, so it cannot get out of step.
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

// dlgKeys gives a dialog its keys: shut closes it. They are taken at the document, wherever the focus is: a click on a
// heading, or in the Mac's window one Tab (it goes past every button), left it on the page behind, and Esc closed
// nothing any more (found by the Mac session, 28.12.). Only the dialog on top answers, and a held Esc closes one.
function dlgKeys(dlg, shut) { dlg.setAttribute('tabindex', '-1'); dlg.shut = shut; }
document.addEventListener('keydown', (e) => {
  const dlg = [...document.querySelectorAll('.dlg.on, .panel.on')].filter((x) => x.shut).pop(), at = document.activeElement;
  if (!dlg || e.defaultPrevented || e.ctrlKey || e.metaKey) return;
  if (e.key === 'Escape') { if (!e.repeat) dlg.shut(); return; }
  if (e.key === 'Tab') return tabInside(dlg, e);
  // The arrow keys and the like scroll the dialog, not the page behind it.
  if ((at === document.body || at === dlg) && /^(Arrow|Page|Home|End| )/.test(e.key)) (dlg.querySelector('.db[tabindex]') || dlg).focus({ preventScroll: true });
});
// tabInside takes Tab through a dialog, button by button and round again.
function tabInside(dlg, e) {
  const f = [...dlg.querySelectorAll('button, input, textarea, select, a[href], [tabindex="0"]')].filter((x) => !x.disabled && x.offsetParent !== null);
  e.preventDefault();
  if (!f.length) return dlg.focus();
  const i = f.indexOf(document.activeElement), to = f[e.shiftKey ? (i > 0 ? i : f.length) - 1 : (i + 1) % f.length];
  to.focus();
  if (to.tagName === 'INPUT') to.select(); // as the browser's own Tab does
}
// focusBack returns the focus to what opened the dialog (or to its like after the window was drawn again).
function focusBack(el) {
  if (!el || el === document.body) return;
  if (document.contains(el)) return el.focus({ preventScroll: true });
  const like = el.id ? document.getElementById(el.id) : [...document.querySelectorAll(el.tagName)].find((x) => x.className === el.className && x.textContent === el.textContent && x.getAttribute('aria-label') === el.getAttribute('aria-label'));
  if (like) like.focus({ preventScroll: true });
}

function errText(code) { return t('err.' + code); }
// joinErr is errText for creating or joining a crew without a server. "Discord does not answer, the app keeps trying"
// is true for the running sync; after a join that failed the app does not try again by itself, the player has to (the
// infrastructure session, 23.12.).
function joinErr(code) { return code === 'p2p.meet_failed' ? t('err.p2p.meet_failed_now') : errText(code); }

function form(fn, ...kids) {
  const f = h('form', {}, ...kids);
  f.onsubmit = async (e) => {
    e.preventDefault();
    const v = {};
    if (f.sending) return; // Enter twice: one answer at a time (a code counts once, the second was refused)
    f.sending = true;
    for (const el of f.elements) if (el.name) v[el.name] = el.value;
    uiSent(...f.elements);
    try { await fn(v, f); } finally { f.sending = false; }
  };
  return f;
}

// initialsAv is a player without a picture, as in the dashboard: the initials on the player's own colour.
// lvTier is the level tier of a frame (design §12/§13), as in the dashboard.
const lvTier = (l) => (l >= 100 ? 100 : l >= 95 ? 95 : l >= 90 ? 90 : l >= 85 ? 85 : l >= 80 ? 80 : l >= 75 ? 75 : l >= 70 ? 70 : l >= 65 ? 65 : l >= 60 ? 60 : l >= 50 ? 50 : l >= 40 ? 40 : l >= 30 ? 30 : l >= 20 ? 20 : l >= 10 ? 10 : 0);

// Nobody known yet, or a name without a letter: the player sign on a quiet ground, not an empty circle.
function initialsAv(name) {
  const two = (name || '').replace(/[^\p{L}\p{N}]/gu, '').slice(0, 2).toUpperCase();
  if (!two) return h('span', { class: 'av blank' }, ic('spieler'));
  const a = h('span', { class: 'av' }, two);
  let hue = 0;
  for (const c of name || '') hue = (hue * 31 + c.codePointAt(0)) % 360;
  a.style.background = 'hsl(' + hue + ' 55% 72%)'; // data: the player's own colour (allowed exception)
  return a;
}

// picImg shows a crew picture (fetched with the page secret, so it never leaves the app's own address).
function picImg(sum) {
  if (!sum) return '';
  const img = h('img', { class: 'av', alt: '', width: 32, height: 32 });
  S.pics = S.pics || {};
  if (S.pics[sum]) img.src = S.pics[sum];
  else fetch('/api/p2p-blob/' + encodeURIComponent(sum), { headers: { 'X-PoeCrew-UI': SECRET } })
    .then((r) => (r.ok ? r.blob() : null)).then((b) => { if (b) { S.pics[sum] = URL.createObjectURL(b); img.src = S.pics[sum]; } }).catch(() => {});
  return img;
}

// ── First-start assistant (design „Einstieg“ §4b, .wiz): language, way to play, who you are, crew, characters,
// quick test, done. It fills the whole window until done. "Next" is never disabled outright: aria-disabled, and on
// hover, focus or click it marks what is missing (.whint) and says why (.wwhy).

const WIZ_STEPS = 7;

function wizard(st) {
  const w = S.wiz = S.wiz || { active: true, step: 1, mode: '' };
  // Who only watches keeps it when the assistant runs again (design's find, 25.12.): it starts with what the app
  // holds, wherever it was started from, and not with "I play too", which made a watcher a player at the end.
  if (w.watcher === undefined) w.watcher = !!st.watcher;
  // The server address the app has, unless it is the solo server on this PC (never offered as "your server").
  const srvKnown = (st.solo || {}).on ? '' : (st.server || '');
  // Nothing the assistant does is for good before its last step: the app notes where it stood (wizardtx.go).
  if (!w.began) { w.began = true; api('POST', '/api/wizard/begin', {}); }
  const step = w.step;
  const p2p = st.p2p || {};
  const solo = st.solo || {};
  const disc = st.discord || {};
  const srvMe = w.mode === 'server' && st.logged_in && !solo.on ? st.me : null; // the player's profile at the server: it goes before the app's own Discord sign-in
  const body = [];
  let missing = ''; // the reason "Next" waits, '' = may go on
  let tester = ''; // the quick test's own button beside or instead of "Next"
  let target = null; // the element that is missing
  let nextLabel = t('wiz.next');
  const choice = (label, sub, on, click, mark) => h('button', { type: 'button', class: 'choice' + (on ? ' on' : ''), 'aria-pressed': String(on), onclick: click },
    h('span', { class: 'mk big' + (typeof mark === 'string' && mark.length === 2 ? ' code' : '') }, typeof mark === 'string' && mark.length === 2 ? mark : ic(mark)), h('b', {}, label), h('span', {}, sub));
  const toField = (id) => { const el = document.getElementById(id); if (el) { el.scrollIntoView({ block: 'nearest' }); el.focus(); } };
  // Done, to be seen at a glance (nixny, 23.12.: a big animated check instead of the small line): the design's big
  // check of the last step. It pops once, not at every redraw of the step.
  const bigOk = (text, ...under) => { // what belongs to it stands centred under it, not at the edge
    const mk = h('div', { class: 'donemk' + (S.wizOk === step ? ' still' : '') }, ic('check'));
    S.wizOk = step;
    return h('div', { class: 'done' }, mk, h('h3', {}, text), ...under);
  };
  // Steps with nothing to do are left out (nixny, 23.12.: "leere unnütze slides"): alone there is no crew to choose
  // (step 4), and who only watches has no character to switch on (step 5). Where none was found that step stays and says
  // why, with the way to choose the game's log: left out, it looked as if the app had forgotten to ask (nixny, 31.12.:
  // "character auswählen soll vor dem build auswählen im assistenten sein").
  // Who is in a crew already has none to choose either: the step only said "In der Crew …" (nixny, 23.12.: "eine
  // tote seite... die mir nichts sagt"). The crew stands under the sign-in and in the summary instead. A crew made
  // or joined on the step itself keeps the step, as its confirmation (w.crewHere).
  const loadChars = () => {
    const from = w.mode + '|' + (w.mode === 'server' ? st.server || '' : '');
    if (w.charsLoad && w.charsFor !== from) { w.charsLoad = null; w.charsLoaded = false; w.have = undefined; } // another server: another profile
    if (!w.charsLoad) {
      w.chars = [];
      // The characters the profile has already (taken over from version 1, or from an earlier setup) stay: the list
      // only ever grows here (nixny, 22.12.: "maximal zusätzlich adden, niemals ersetzen").
      // Only the profile the chosen way goes on with counts as "has already". Who played alone and now sets up a
      // crew is still on the solo server until "Yes": its characters were taken for the crew's, shown as staying,
      // and never saved there; the crew's profile began empty (found by the Mac session, 24.12.). They come from
      // the game log as a normal suggestion then.
      const mine = w.mode === 'solo' ? solo.running : w.mode === 'p2p' ? p2p.on : st.logged_in && !solo.on;
      const have = mine ? crewApi('GET', '/api/v2/me') : Promise.resolve(null);
      w.charsFor = from;
      w.charsLoad = Promise.all([api('GET', '/api/log/characters'), have]).then(([r, me]) => {
        if (w.charsFor !== from) return;
        w.log = !!r.log; // the game's log was found
        w.have = ((me && me.ok && me.data.characters) || []).filter((c) => c.name);
        const known = new Set(w.have.map((c) => c.name.toLowerCase()));
        w.chars = (r.characters || []).filter((c) => !known.has(c.name.toLowerCase())).map((c, i) => ({ ...c, on: i === 0 && !w.have.length, build: '' }));
        if (w.wants) { for (const c of w.chars) c.on = w.wants.includes(c.name); w.wants = null; } // the page was loaded anew (wizKeep)
        w.charsLoaded = true;
        // A link chosen before this profile was known does not take the place of the one it has.
        for (const c of w.have) if (c.build_url) delete ((w.per || {})[c.name.toLowerCase()] || {}).link;
      });
    }
    return w.charsLoad;
  };
  const watching = !!w.watcher && w.mode !== 'solo';
  if (w.wants && step > 5 && !w.charsLoad) loadChars().then(() => refresh());
  const inCrewAlready = !w.crewHere && ((w.mode === 'server' && st.logged_in && !!((st.me || {}).crew)) || (w.mode === 'p2p' && !!(st.p2p || {}).on));
  // Where the system has no overlay window (Windows without WebView2, Linux) there is nothing to test (step 6).
  const gone = (n) => (n === 4 && (w.mode === 'solo' || inCrewAlready)) || (n === 5 && watching) || (n === 6 && !st.webview2);
  const fld = (id, label, input, hint) => h('div', { class: 'fld' }, h('label', { for: id }, label), input, hint || '');
  // overDiscord: the crew about to be created or joined meets over Discord only (chosen, or the code has nothing else).
  const overDiscord = () => {
    if (w.crewPick !== 'join') return w.way === 'dc';
    const i = w.codeInfo && w.codeInfo.code === (w.code || '').trim() ? w.codeInfo : null;
    return !!i && !i.error && i.discord && (!i.tailscale || w.joinWay === 'dc');
  };
  // checkCode asks the app what the join code in the field needs: Tailscale, Discord or either. Nothing is joined by it.
  const checkCode = async () => {
    const code = (w.code || '').trim();
    if (!code) return null;
    if (w.codeInfo && w.codeInfo.code === code) return w.codeInfo;
    const r = await api('POST', '/api/p2p/code', { code });
    w.codeInfo = { code, tailscale: !!r.tailscale, tailnet: !!r.tailnet, discord: !!r.discord, error: r.error || '' };
    w.dcJoin = false; w.joinWay = ''; // another code: what was said and chosen for the one before does not count
    return w.codeInfo;
  };
  // live keeps a field's text; when it turns empty or filled, the step is drawn again (so "Next" knows), with the
  // cursor kept in the field.
  const live = (key) => (e) => {
    const was = !!(w[key] || '').trim();
    w[key] = e.target.value;
    if (was === !!w[key].trim()) return;
    const id = e.target.id;
    refresh().then(() => { const el = document.getElementById(id); if (el) { el.focus(); el.setSelectionRange(el.value.length, el.value.length); } });
  };

  // Windows without WebView2: one step more right after the language, a switch already on (decided 21.12.): "Next"
  // installs Microsoft's runtime, needed for the overlay, sound and the dashboard window. Switched off, the app runs
  // with the browser and without sound before a click; the install button stays in the settings.
  if (st.platform === 'windows' && !st.webview2 && !w.wvSeen) w.wvShown = true;
  const showWV = step === 2 && w.wvShown && !w.wvSeen;
  let net = null; // a guide, when one is on the screen: the crew's network, or the way to a Discord webhook
  let netTitle = t('wiz.ts_title'), netLeave = [t('wiz.ts_later'), () => { w.tsLater = true; refresh(); }];
  // "How do you connect?" is a page of the crew step and counts as a step of its own (design §63).
  const wayStep = w.mode === 'p2p' && w.crewPick === 'new' && !gone(4) ? 1 : 0;
  // The overlay's keys are a page of their own after the card, and count as well.
  const menuStep = st.webview2 && !gone(6) ? 1 : 0;
  // The tools' own page comes before both (nixny, 29.12.: "einrichtungsassisten soll eine lila seite bekommen die dem
  // gewidmet ist. vllt nach charakter auswahl"): which build the overlay shows. Who only watches has none, and with no character known
  // there is nobody a build could belong to (nixny, 31.12.): the profile takes one later.
  const addonStep = st.webview2 && !gone(6) && !watching && !(w.charsLoaded && !wizChars(w).length) ? 1 : 0, onAddon = step === 6 && !!addonStep && !w.addonDone;
  const total = WIZ_STEPS + (w.wvShown ? 1 : 0) + wayStep + menuStep + addonStep - [4, 5, 6].filter(gone).length;
  const shownStep = (showWV || step < 2 || !w.wvShown ? step : step + 1) + (wayStep && (step > 4 || (step === 4 && (w.wayPage || w.dcGuide))) ? 1 : 0) + (menuStep && (step > 6 || (step === 6 && w.menuPage)) ? 1 : 0) + (addonStep && (step > 6 || (step === 6 && !onAddon)) ? 1 : 0) - [4, 5, 6].filter((n) => n < step && gone(n)).length;
  if (showWV) {
    if (w.wvOn === undefined) w.wvOn = true;
    body.push(h('h2', {}, t('wiz.wv_title')), h('p', { class: 'lead' }, t('wiz.wv_lead')),
      tgl(t('wiz.wv_install'), w.wvOn, (on) => { w.wvOn = on; refresh(); }),
      h('p', { class: 'hlp' }, t(w.wvOn ? 'wiz.wv_on_hint' : 'wiz.wv_off_hint')));
    nextLabel = w.wvOn ? t('wiz.wv_next') : t('wiz.next');
  } else if (step === 1) {
    body.push(h('h2', {}, t('wiz.welcome')), h('p', { class: 'lead' }, 'Choose your language. · Wähle deine Sprache.'),
      h('div', { class: 'choices two' }, choice('English', 'Default · also for the announcements', S.lang === 'en', () => setLang('en'), 'EN'),
        choice('Deutsch', 'Alles auf Deutsch, auch die Ansagen', S.lang === 'de', () => setLang('de'), 'DE')),
      // Before anything is signed in; to read, not to agree to (design §157).
      h('p', { class: 'hlp dsgz' }, t('privacy.wiz'), ' ', h('button', { type: 'button', class: 'lnk', onclick: privacyDialog }, t('privacy.link')), '.'));
  } else if (step === 2) {
    body.push(h('h2', {}, t('wiz.mode_title')), h('p', { class: 'lead' }, t('wiz.mode_lead')));
    const pick = (m) => { w.mode = m; refresh(); };
    body.push(h('div', { class: 'choices', id: 'wtarget' }, choice(t('wiz.mode_p2p'), t('wiz.mode_p2p_sub'), w.mode === 'p2p', () => pick('p2p'), 'crew'),
      choice(t('wiz.mode_server'), t('wiz.mode_server_sub'), w.mode === 'server', () => pick('server'), 'verteilen'),
      choice(t('wiz.mode_solo'), t('wiz.mode_solo_sub'), w.mode === 'solo', () => pick('solo'), 'spieler')));
    // Only watching (wish from the Mac test, 21.12.): right here, not hidden in the settings. Not for solo. Two buttons
    // instead of a switch (nixny, 25.12.: "schöner und sichtbarer"): what is chosen and what else there is, at a
    // glance. Before the server's address (nixny, 26.12.: "zuschauer modus auch das erste bei server und darunter
    // die adresse").
    if (w.mode && w.mode !== 'solo') {
      const you = (watch) => { w.watcher = watch; refresh(); };
      body.push(h('h3', { class: 'youh' }, t('wiz.you')), h('div', { class: 'choices two you', role: 'group', 'aria-label': t('wiz.you') },
        choice(t('wiz.play'), t('wiz.play_sub'), !w.watcher, () => you(false), 'schwerter'),
        choice(t('wiz.watch'), t('wiz.watch_sub'), !!w.watcher, () => you(true), 'auge')));
    }
    if (w.mode === 'server') {
      body.push(fld('wserver', t('wiz.server_addr'), h('input', { id: 'wserver', class: 'inp', value: w.server || srvKnown || '', placeholder: 'https://… / POECREWSRV1.…', oninput: live('server') }),
        h('small', { class: 'hlp' }, t('wiz.server_hint'))));
      if (!(w.server || srvKnown)) { missing = t('wiz.need_server'); target = 'wserver'; }
    }
    if (!w.mode) { missing = t('wiz.need_mode'); target = 'wtarget'; }
    // In a crew without a server no other way can be set up (nor can the same one, if that crew has removed the player):
    // the steps went on to "all ready", and nothing had changed. Leaving the crew stays the player's own doing.
    else if (p2p.on && (w.mode !== 'p2p' || p2pRefused(p2p))) { missing = t('err.p2p.already_in_crew'); target = 'wtarget'; }
  } else if (step === 3) {
    body.push(h('h2', {}, t('wiz.discord_title')));
    // Solo too (wish from the Mac test, 21.12.): the picture and name come from Discord through the app itself.
    if (w.mode === 'p2p' || w.mode === 'solo') {
      const waits = !disc.id && disc.state === 'waiting'; // then only that stands here: what to do is in the browser
      // Alone already: name and picture are in the profile and are changed there. Asked for here, both were dropped.
      const known = w.mode === 'solo' && solo.on;
      if (!disc.id && !waits) body.push(h('p', { class: 'lead' }, t(known ? 'solo.discord_hint' : w.mode === 'solo' ? 'discord.why_solo' : 'discord.why')));
      const box = h('div', { id: 'wtarget' });
      if (disc.id) box.append(bigOk(t('discord.as', { name: disc.name }), h('p', { class: 'alt' }, h('button', { type: 'button', class: 'lnk', 'data-klick': 'back', onclick: async () => { await api('POST', '/api/discord/logout', {}); refresh(); } }, t('discord.logout')))));
      else {
        S.wizOk = 0;
        if (disc.state === 'waiting') box.append(waitBig('/api/discord/cancel', S.discordURL));
        else box.append(h('button', { type: 'button', class: 'btn sec big', onclick: async () => {
          const r = await api('POST', '/api/discord/login', {});
          if (r.error) return msg(errText(r.error), true);
          S.discordURL = r.url;
          refresh();
        } }, ic('spieler'), t('discord.login')));
        // A crew without a server needs Discord (wish from the Mac test, 22.12.): the crew knows each other by it, and
        // the name comes from there by itself. Playing solo, a name is enough.
        // Without Discord there is no picture: one of the player's own, if they like (nixny, 26.12.: "wenn man sich solo
        // ohne dc anmeldet, sollte man die möglichkeit haben profilbild hochzuladen"). It waits in the page and goes
        // to the solo server when that runs (apply); the profile page changes it later. Name and picture share a row; the
        // chosen picture shows in the button too, because a small window has no room for the big circle.
        if (waits || known) { /* no name, no hint beside it */ } else if (w.mode === 'solo') {
          const pick = h('input', { type: 'file', hidden: true, accept: 'image/png,image/jpeg,image/webp', onchange: async () => {
            const f = pick.files[0] && await fitPic(pick.files[0]);
            if (!pick.files[0]) return;
            if (!f) return msg(errText('file.type'), true);
            wizPic(w, f);
            refresh();
          } });
          box.append(fld('wname', t('wiz.or_name'), h('div', { class: 'npic' }, h('input', { id: 'wname', class: 'inp', maxlength: 32, value: w.name || '', placeholder: t('p2p.your_name'), oninput: live('name') }),
            pick, h('button', { type: 'button', class: 'btn ter', onclick: () => pick.click() }, w.picURL ? h('img', { alt: '', src: w.picURL }) : ic('upload', 's'), t(w.picFile ? 'wiz.pic_other' : 'wiz.pic_btn'))),
          h('small', { class: 'hlp' }, t('wiz.pic_hint'), w.picFile ? h('button', { type: 'button', class: 'lnk', 'data-klick': 'back', onclick: () => { wizPic(w, null); refresh(); } }, t('wiz.pic_remove')) : '')));
        }
        else box.append(h('p', { class: 'hlp' }, t('wiz.discord_needed')));
      }
      body.push(box);
      if (waits && w.mode === 'solo') { missing = t('discord.waiting'); target = 'wtarget'; }
      else if (!(disc.id || known || (w.mode === 'solo' && (w.name || '').trim()))) { missing = t(w.mode === 'solo' ? 'wiz.need_discord' : 'wiz.need_discord_only'); target = 'wtarget'; }
    } else {
      // A server without Discord never gets here: its address does not pass step 2, and the button asks once more.
      if (!st.logged_in && !st.logging_in) body.push(h('p', { class: 'lead' }, t('wiz.server_login'))); // signed in: nothing left to say about how
      if (!st.logged_in) S.wizOk = 0;
      const myCrew = ((st.me || {}).crew || {}).name;
      body.push(h('div', { id: 'wtarget' }, st.logged_in ? bigOk(t('wiz.logged_in'), myCrew ? h('p', { class: 'alt' }, t('wiz.in_crew', { crew: myCrew })) : '')
        : st.logging_in ? waitBig('/api/login/cancel')
          : h('button', { type: 'button', class: 'btn sec big', onclick: async () => {
            if (w.applying || (w.server && w.server !== st.server && !(await wizHold(w, () => useServer(w.server))))) return;
            const r = await api('POST', '/api/login', {});
            if (r.error) msg(errText(r.error), true);
            refresh();
          } }, ic('spieler'), t('discord.login'))));
      if (!st.logged_in) { missing = t('wiz.need_login'); target = 'wtarget'; }
    }
  } else if (step === 4) {
    if (w.mode === 'server' ? st.me && !st.me.crew : !p2p.on) w.crewHere = true; // chosen on this step: it stays, as its confirmation
    const sub = w.mode === 'p2p' && !p2p.on && ((w.crewPick === 'new' && (w.wayPage || w.dcGuide)) || (w.crewPick === 'join' && w.dcJoin));
    if (!sub) body.push(h('h2', {}, t(w.mode === 'solo' ? 'solo.title' : 'wiz.crew_title'))); // a page within the step has its own heading
    if (w.mode === 'solo') { // set up only after "Yes" on the last step
      if (!solo.on) body.push(h('p', { class: 'lead' }, t('solo.intro')), h('p', { class: 'hlp' }, t('wiz.at_end')));
      else body.push(h('div', { id: 'wtarget' }, solo.running ? bigOk(t('solo.done'), h('p', { class: 'alt' }, t('solo.done_text'))) : bigWait('spieler', t('solo.starting'))));
    } else if (w.mode === 'p2p') {
      if (p2p.on) body.push(h('div', { id: 'wtarget' }, bigOk(t('wiz.in_crew', { crew: p2p.crew || '' }))));
      else if (w.crewPick === 'new' && w.dcGuide && w.way === 'dc') {
        // The way to the webhook's address stands in the step's place, its path where the steps were and its buttons
        // in the foot (as the network guide after the setup). The address is kept only here, in the page, until
        // the crew is created with it at the end. Discord as the only way has its warning as the first page;
        // beside Tailscale there is nothing to warn of. The way out leads back to the choice (design §63).
        net = meetGuide('dcw', true, async (v) => { w.hook = v; w.dcGuide = false; (S.guide || {}).dcw = null; refresh(); }, t('meet.take'), true);
        netTitle = t('meet.guide_title');
        netLeave = [t('meet.guide_leave'), () => { w.dcGuide = false; (S.guide || {}).dcw = null; refresh(); }];
        body.push(h('div', { class: 'guide' }, ...net.body));
      } else if (w.crewPick === 'new' && w.wayPage) {
        // "How do you connect?" (nixny, 23.12.: "bei crew ohne server erstellen schon gerne die auswahl haben, nur
        // tailscale, nur dc oder beides mit tailscale recommended als beste lösung mit dc als backup"). A page of
        // its own after the crew's name; the markup is the design's (§63).
        const mk = (n) => h('span', { class: 'mk big' }, ic(n));
        const way = (v, cls, marks, tag, k) => h('button', { type: 'button', class: 'choice' + cls + (w.way === v ? ' on' : ''), 'aria-pressed': String(w.way === v), onclick: () => { w.way = v; refresh(); } },
          marks, tag && cls ? '' : tag, h('b', {}, t('wiz.way_' + k)), cls ? tag : '', h('span', { class: 'txt' }, t('wiz.way_' + k + '_sub')), h('small', {}, ic('zahnrad'), t('wiz.way_' + k + '_setup')));
        body.push(h('h2', {}, t('wiz.way_title')), h('p', { class: 'lead' }, t('wiz.way_lead')),
          h('div', { class: 'choices two way', id: 'wtarget' },
            way('both', ' empf', h('span', { class: 'mks' }, mk('verteilen'), mk('chat')), h('span', { class: 'wtag' }, t('wiz.way_best')), 'both'),
            way('ts', '', mk('verteilen'), '', 'ts'),
            way('dc', '', mk('chat'), h('span', { class: 'wtag not' }, t('wiz.way_makeshift')), 'dc')),
          w.hook && w.way === 'dc'
            ? h('p', { class: 'hlp da' }, ic('check'), t('wiz.way_hook_in'), h('button', { type: 'button', class: 'lnk', onclick: () => { w.dcGuide = true; (S.guide = S.guide || {}).dcw = { n: 1 }; refresh(); } }, t('meet.hook_change')))
            : h('p', { class: 'hlp' }, t('wiz.way_' + w.way + '_hint')));
      } else if (w.crewPick === 'join' && w.dcJoin) {
        // A code that leads in over Discord: a page of its own says what that means before the assistant goes on
        // (the warning alone on its page, as the design wants it). With a code that has both, the player chooses.
        const i = w.codeInfo || {};
        const dc = !i.tailscale || w.joinWay === 'dc';
        const by = (v) => () => { w.joinWay = v; refresh(); };
        if (!i.tailscale) body.push(...meetWarn(true)); // the warning is this page's heading (design §54)
        else body.push(h('h2', {}, t('meet.join_both')),
          h('div', { class: 'choices two' }, choice(t('meet.way_ts'), t('meet.way_ts_sub'), !dc, by('ts'), 'verteilen'), choice(t('meet.way_dc'), t('meet.way_dc_sub'), dc, by('dc'), 'chat')),
          dc ? alarm(t('meet.warn_title'), t('meet.warn_both')) : h('p', { class: 'hlp' }, t(i.tailnet ? 'meet.join_both_hint' : 'meet.join_own_hint')));
      } else {
        // What a join code needs is asked of the app before the player agrees to anything (/api/p2p/code).
        const info = w.crewPick === 'join' && w.codeInfo && w.codeInfo.code === (w.code || '').trim() ? w.codeInfo : null;
        // A crew deleted before is still being passed on to its members; a new crew ends that. Said before, not after:
        // the note stands in the place of the introduction (which says what the two cards say), with the warning
        // sign (the design, 23.12.).
        // passing: a crew this player deleted; leaving: one they left while nobody was there to hear it. The app still
        // tells either, and a new crew ends that.
        const told = p2p.passing ? 'wiz.crew_passing' : p2p.leaving ? 'wiz.crew_leaving' : '';
        body.push(told ? alarm(t(told + '_title'), t(told)) : h('p', { class: 'lead' }, t('wiz.crew_lead')),
          // After the choice its field is brought into view with the cursor in it: in the narrow window it lay below
          // the edge, and the foot asked for a name with no field in sight (found by the Mac session).
          h('div', { class: 'choices two', id: 'wtarget' }, choice(t('p2p.create'), t('wiz.crew_new_sub'), w.crewPick === 'new', () => { w.crewPick = 'new'; refresh().then(() => toField('wcrew')); }, 'crew'),
            choice(t('wiz.crew_join'), t('wiz.crew_join_sub'), w.crewPick === 'join', () => { w.crewPick = 'join'; refresh().then(() => toField('wcode')); }, 'pfeil')));
        if (w.crewPick === 'new') {
          body.push(fld('wcrew', t('p2p.crew_name'), h('input', { id: 'wcrew', class: 'inp', maxlength: 40, value: w.crew || '', placeholder: t('wiz.crew_name_ex'), oninput: live('crew') })));
        }
        if (w.crewPick === 'join') {
          // The code is looked at a moment after it was typed or pasted, so the step says at once what it needs.
          const typed = live('code');
          body.push(fld('wcode', t('p2p.code'), h('input', { id: 'wcode', class: 'inp', autocomplete: 'off', value: w.code || '', placeholder: 'POECREW1.…', oninput: (e) => {
            typed(e);
            clearTimeout(w.codeT);
            w.codeT = setTimeout(async () => {
              const was = w.codeInfo, i = await checkCode();
              if (i === was || S.wiz !== w || w.step !== 4 || w.dcJoin) return;
              const at = document.activeElement && document.activeElement.id;
              refresh().then(() => { const el = at && document.getElementById(at); if (el) { el.focus(); if (el.setSelectionRange) el.setSelectionRange(el.value.length, el.value.length); } });
            }, 500);
          } }), info && info.error ? h('small', { class: 'hlp warnt' }, ic('warn', 's'), errText(info.error)) : info && info.discord ? h('small', { class: 'hlp' }, t(info.tailscale ? 'meet.code_both' : 'meet.code_dc')) : ''));
        }
        if (!w.crewPick) { missing = t('wiz.need_crew'); target = 'wtarget'; }
        else if (w.crewPick === 'new' && !(w.crew || '').trim()) { missing = t('wiz.need_crew_name'); target = 'wcrew'; }
        else if (w.crewPick === 'join' && !(w.code || '').trim()) { missing = t('wiz.need_code'); target = 'wcode'; }
        else if (info && info.error) { missing = t('wiz.need_code_ok'); target = 'wcode'; }
        // How the crew connects is the next page (for a new crew); nothing is set up before the end.
        if (w.crewPick) body.push(h('p', { class: 'hlp' }, t('wiz.at_end')));
      }
    } else {
      const crew = (st.me || {}).crew;
      if (crew) body.push(h('div', { id: 'wtarget' }, bigOk(t('wiz.in_crew', { crew: crew.name || '' }))));
      else if (!st.logged_in) { // the sign-in ran out meanwhile: "Back" leads to it
        body.push(h('p', { class: 'lead', id: 'wtarget' }, t('wiz.need_login')));
        missing = t('wiz.need_login'); target = 'wtarget';
      } else if (!st.me) { // the profile has not come yet: whether there is a crew nobody knows
        body.push(h('div', { id: 'wtarget' }, st.error ? bigWait('verteilen', t('crew.load_server')) : skel()));
        missing = t(st.error ? 'crew.load_server' : 'crew.loading'); target = 'wtarget';
      } else { // creating or joining right here (wish 22.12.: everything in the app, nothing through the dashboard)
        body.push(h('p', { class: 'lead' }, t(crewClosed(st) ? 'start.intro_closed' : 'start.intro')), h('div', { id: 'wtarget' }, ...serverCrewJoin(st, w, 'sec')));
        missing = t(crewClosed(st) ? 'wiz.need_join' : 'wiz.need_crew'); target = 'wtarget';
      }
    }
  } else if (step === 5) {
    const none = !!w.charsLoaded && !w.chars.length && !(w.have || []).length;
    body.push(h('h2', {}, t('wiz.chars_title')), h('p', { class: 'lead' }, t(none ? 'wiz.chars_lead_none' : 'wiz.chars_lead')));
    if (!w.charsLoaded) loadChars().then(() => refresh());
    if (!w.charsLoaded) body.push(skel());
    else if (none) {
      const anew = async () => {
        w.charsLoad = null; w.charsLoaded = false; refresh();
        await loadChars();
        if (S.wiz === w && w.step === 5 && !w.chars.length && !(w.have || []).length) msg(t('wiz.chars_still'), true); // the page looks as before: without a word nobody knows it has searched
      };
      const pick = (first) => h('button', { type: 'button', class: first ? 'btn sec' : 'btn ter', onclick: async () => {
        const r = await api('POST', '/api/pick-log', {});
        if (r.error) return msg(errText(r.error), true);
        if (r.path) anew();
      } }, t('wiz.chars_pick'));
      const again = (first) => h('button', { type: 'button', class: first ? 'btn sec' : 'btn ter', onclick: anew }, t('wiz.chars_again'));
      body.push(h('div', { class: 'empty' }, h('span', { class: 'mk' }, ic('spieler')), h('div', {}, h('b', {}, t(w.log ? 'wiz.chars_none_title' : 'alarm.log')), h('p', {}, t(w.log ? 'wiz.chars_none' : 'wiz.chars_nolog')))),
        h('div', { class: 'arow' }, ...(w.log ? [again(true), pick(false)] : [pick(true), again(false)])));
    }
    const list = h('div', { class: 'chars', id: 'wtarget' });
    for (const c of w.have || []) { // already in the profile: they stay, whatever is picked below
      list.append(h('label', { class: 'charrow' }, h('span', { class: 'mk' }, ic('spieler')), h('b', {}, c.name),
        h('span', {}, [c.class, c.level ? t('p2p.level', { n: c.level }) : ''].filter(Boolean).join(' · ')), h('em', {}, t('wiz.char_stays')),
        h('input', { type: 'checkbox', role: 'switch', checked: true, disabled: true, 'aria-label': c.name }), h('i', { 'aria-hidden': 'true' })));
    }
    // Only who plays: the build has a page of its own right after this one. A link asked for here, and refused there, was
    // two answers to one question (nixny, 29.12.); links to show the crew are entered in the profile.
    w.chars.forEach((c) => {
      list.append(h('label', { class: 'charrow' }, h('span', { class: 'mk' }, ic('spieler')), h('b', {}, c.name),
        h('span', {}, [c.class, c.level ? t('p2p.level', { n: c.level }) : ''].filter(Boolean).join(' · ')), h('em', {}, ''),
        h('input', { type: 'checkbox', role: 'switch', checked: c.on, 'aria-label': c.name, onchange: (e) => { c.on = e.target.checked; refresh(); } }), h('i', { 'aria-hidden': 'true' })));
    });
    body.push(list, w.chars.length ? h('p', { class: 'hlp' }, t('wiz.chars_main')) : '');
  } else if (onAddon) {
    body.push(...wizBuild(w));
  } else if (step === 6) {
    // Two pages, one thing on each (nixny, 28.12., of the page that had it all at once: "das ui ist hässlich
    // unverständlich"): first where the cards come and whose sounds
    // to hear, then the key of the menu, pressed once.
    const look = st.overlay_look || {};
    if (!st.webview2) { // no overlay window on this system (Windows without WebView2, Linux); the Mac has one
      body.push(h('h2', {}, t('wiz.test_title')), h('p', { class: 'lead' }, t('wiz.test_none')));
    } else if (!w.menuPage) {
      // The test's button stands where "Next" will be; once a card was shown it moves aside for it (testMoves).
      const showCards = async () => {
        if (w.testRun) return; // one test at a time, however often it is clicked
        w.testRun = true; refresh();
        await api('POST', '/api/overlay/test', { kind: 'death' });
        setTimeout(() => api('POST', '/api/overlay/test', { kind: 'level' }), 2500);
        setTimeout(async () => { const first = !w.testDone; w.testRun = false; w.testDone = true; await refresh(); if (first) testMoves(); }, 5000);
      };
      const where = t('overlay.corner_' + (look.corner || 'tr')), alone = w.mode === 'solo' || (st.solo || {}).on, one = Object.values(look.for || {}), scope = one.some((v) => v !== one[0]) ? '' : one[0] || look.scope || 'all';
      tester = h('button', { type: 'button', id: 'wtest', class: w.testDone ? 'btn sec' : 'btn pri', 'aria-disabled': w.testRun ? 'true' : null, onclick: showCards }, t(w.testDone ? 'wiz.card_again' : 'wiz.card_show'));
      body.push(h('h2', {}, t('wiz.card_title')), h('p', { class: 'lead', id: 'wplace' }, t(w.testRun ? 'wiz.card_look' : w.testDone ? 'wiz.card_after' : 'wiz.card_lead', { where })),
        placePick(look, w.testRun),
        // Playing alone, all cards are one's own.
        alone ? '' : h('div', { class: 'swen' }, h('p', { class: 'sfrage', id: 'wscope' }, t('wiz.card_scope')), h('div', { class: 'seg', role: 'group', 'aria-labelledby': 'wscope' }, ...['all', 'me', 'others'].map((v) =>
          h('button', { type: 'button', 'aria-pressed': String(scope === v), onclick: () => setSetting({ sound_scope: v }) }, ic('check', 's'), t('ovt.scope_' + v)))),
        h('p', { class: 'hlp' }, t(['all', 'me', 'others'].includes(scope) ? 'wiz.scope_' + scope : scope ? 'ovt.scope_hint_off' : 'wiz.scope_mixed'))),
        h('div', { class: 'slaut' }, lookSlider(t('overlay.volume'), 'overlay_volume', look.volume || 80, 1, 100, 1), tgl(t('overlay.sounds'), !look.muted, (on) => setSetting({ overlay_muted: !on }), { solo: true })));
      if (w.testRun) missing = t('wiz.test_running');
    } else {
      // The app holds these keys for the whole computer, so this page never sees them: the app says which were pressed
      // (menuWatch), and the line gets its check then. While this page is open they change nothing (windows.go trying);
      // how the menu is used, the open menu says itself, and it goes by itself. Each of the keys is pressed once before "Next"
      // (nixny, 31.12.; for two days the menu's alone was enough).
      const line = (k) => { const rec = S.recKey === k; return h('li', { 'data-lern': k }, h('span', { class: 'tstate' }), h('span', { class: 'kaps' }, ...keyCaps(k).map((c) => h('kbd', {}, c))),
        h('span', { class: 'lwas' }, h('b', {}, t('wiz.key_' + k)), h('small', rec ? { role: 'status' } : {}, t(rec ? 'wiz.key_how' : 'wiz.key_' + k + '_sub'))),
        h('button', { type: 'button', id: 'key-' + k, class: 'keyf' + (rec ? ' rec' : ''), 'aria-pressed': String(rec), 'aria-label': t('wiz.key_other') + ': ' + t('wiz.key_' + k), onclick: () => recSet(rec ? '' : k) }, t(rec ? 'wiz.key_rec' : 'wiz.key_other'))); };
      body.push(h('h2', {}, t('wiz.keys_title')), h('p', { class: 'lead', id: 'lernlead' }, t('wiz.keys_lead')),
        h('ol', { class: 'lern still keys', id: 'wlern' }, line('menu'), line('sound'), line('show')), h('p', { class: 'hlp' }, t('wiz.keys_more')));
      if (!keysDone(w)) { missing = t('wiz.need_keys'); target = 'wlern'; }
    }
  } else if (!w.setupDone) {
    // The summary (wish from the Mac test, 21.12.): nothing is set up before the player says yes here.
    nextLabel = t('wiz.confirm_yes');
    // The summary (design §64; the user to the tiles before: "finde ich noch nicht ganz sexy"): the crew big on a
    // card, below it who plays and with which characters. "Ändern" opens the step where that is chosen, and
    // "Next" there leads straight back here. Where there is no such step the link is missing; for the crew it is
    // the crew step, and the way to play where that one is left out. From the way to play the steps after it are
    // gone through again: another way needs other answers.
    const change = (k) => {
      const to = k === 'you' ? 3 : k === 'chars' ? (gone(5) ? 0 : 5) : k === 'build' ? 6 : gone(4) ? 2 : 4;
      if (!to) return null;
      return () => { if (w.applying) return; w.backTo = to > 2 ? WIZ_STEPS : 0; w.step = to; w.wayPage = false; w.dcGuide = false; if (k === 'build') w.addonDone = w.menuPage = false; refresh(); };
    };
    // The characters the profile has already stay (the list only ever grows here), so they count as well: with
    // none switched on from the log the row said "Später im Profil" although there were some (seen by the design).
    const on = [...(w.have || []), ...(w.chars || []).filter((c) => c.on)].map((c) => c.name);
    const link = (to, k) => to ? h('button', { type: 'button', class: 'lnk', 'aria-label': t('wiz.sum_change_' + k), onclick: to }, t('wiz.sum_change')) : '';
    const kind = w.mode === 'solo' ? 'solo' : w.mode === 'server' || p2p.on ? 'crew' : w.crewPick === 'join' ? 'join' : 'new';
    const name = { solo: () => t('wiz.mode_solo'), join: () => t('wiz.sum_join'), new: () => (w.crew || '').trim(),
      crew: () => (w.mode === 'server' ? ((st.me || {}).crew || {}).name : p2p.crew) || t('wiz.sum_no_crew') }[kind]();
    const via = kind === 'solo' ? t('wiz.sum_solo') : w.mode === 'server' ? t('wiz.mode_server')
      : [t('wiz.mode_p2p'), kind === 'new' ? t('wiz.way_' + w.way) : kind === 'join' && overDiscord() ? t('meet.via') : ''].filter(Boolean).join(' \u00b7 ');
    const you = [(srvMe || {}).name || disc.name || (st.me || {}).name || (w.name || '').trim() || '\u2013', (srvMe ? srvMe.discord : disc.name) ? 'Discord' : '', w.watcher && w.mode !== 'solo' ? t('wiz.sum_watcher') : ''].filter(Boolean).join(' \u00b7 ');
    const row = (mark, label, value, to, k) => h('div', { class: 'wrow' }, h('span', { class: 'mk' }, ic(mark)), h('div', {}, h('span', { class: 'l' }, label), h('b', {}, value)), link(to, k));
    // A new crew: the line says what follows "Yes", so that the guides after it surprise nobody (design §75).
    const lead = kind === 'new' && w.way === 'both' ? 'wiz.confirm_lead_both' : kind === 'new' && w.way === 'ts' ? 'wiz.confirm_lead_ts' : 'wiz.confirm_lead';
    body.push(h('h2', {}, t('wiz.confirm_title')), h('p', { class: 'lead' }, t(lead)),
      h('div', { class: 'wsum' }, h('div', { class: 'o' }, h('span', { class: 'k' }, t('wiz.sum_k_' + kind)), h('b', { class: 'n' + (name.length > 24 ? ' lang' : '') }, name),
        h('div', { class: 'u' }, h('span', {}, ic(kind === 'solo' ? 'spieler' : 'verteilen'), via), link(change('crew'), 'crew')))),
      h('div', { class: 'wrows' }, row('spieler', t('wiz.sum_you'), you, change('you'), 'you'),
        row('schwerter', t('wiz.sum_chars'), on.length ? on.join(', ') : t(watching ? 'wiz.sum_watch' : 'wiz.sum_none'), change('chars'), 'chars'),
        addonStep ? row('plan', t('wiz.sum_build'), wizSum(w), change('build'), 'build') : ''));
  } else if (w.mode === 'p2p' && w.crewPick === 'new' && p2p.on && p2p.creator && !p2p.builtin_tailscale && !p2p.meet_only && !w.tsLater) {
    // A new crew without a server: its network right away (the setup guide of the crew tab), or later. The guide's
    // path stands where the assistant's steps were (they are done), its buttons in the assistant's foot.
    net = p2pSetupGuide(true);
    if (w.way === 'both') netTitle = t('wiz.part_ts'); // the head says that something follows (design §75)
    body.push(h('div', { class: 'guide' }, ...net.body));
  } else if (w.mode === 'p2p' && w.crewPick === 'new' && w.way === 'both' && p2p.on && p2p.creator && !p2p.meet && !p2p.meet_only && !w.dcLater) {
    // Tailscale and Discord: after the crew's network its channel on Discord, at the same place and in that order
    // (nixny, 24.12.). The crew stands and runs over Tailscale by now; the channel is entered as it would be under
    // "Verbindung" later, and "Später" leaves it for there. One way that stands is better than none.
    net = meetGuide('dcw', true, async (v) => {
      // The crew's way is open first (the infrastructure session). Asked of the app without drawing the page anew:
      // the guide's line for what went wrong would be gone with the page it stood on.
      for (let i = 0; i < 38; i++) {
        const now = (await api('GET', '/api/state')).p2p || {};
        if (now.on && !now.resting) break;
        await pause(400);
      }
      const r = await api('POST', '/api/p2p/meet', { channel: v });
      // An address Discord does not know: the reader is the creator and has most likely copied it wrong.
      if (r.error) return r.error === 'p2p.meet_gone' ? 'p2p.meet_unknown' : r.error;
      (S.guide || {}).dcw = null;
      await refresh(); // the crew has its channel: "all ready" follows
    }, t('meet.take'), false);
    netTitle = t('wiz.part_dc');
    netLeave = [t('wiz.ts_later'), () => { w.dcLater = true; (S.guide || {}).dcw = null; refresh(); }];
    body.push(h('div', { class: 'guide' }, w.tsOK && !((S.guide || {}).dcw || {}).n ? h('p', { class: 'gok' }, ic('check'), t('wiz.ts_ok')) : '', ...net.body));
  } else {
    if (!w.rang && window.crewKlick) { w.rang = true; crewKlick.play('done'); } // all ready: heard once
    body.push(h('div', { class: 'done' }, h('div', { class: 'donemk' }, ic('check')), h('h2', {}, t('wiz.done_title')), h('p', { class: 'lead' }, t((w.mode === 'solo' ? 'wiz.done_solo' : w.watcher ? 'wiz.done_watch' : 'wiz.done_lead') + (st.platform === 'darwin' ? '_mac' : ''))),
      // Who made the crew is alone in it at first: where the code for the friends is (found by the Mac session).
      // Not solo: there is a crew of one behind it and its player is its creator, but there is no code and nobody to invite.
      !(st.solo || {}).on && w.mode !== 'solo' && ((p2p.on && p2p.creator) || ((st.me || {}).crew || {}).role === 'creator') ? h('p', { class: 'hlp' }, t('wiz.done_invite')) : '',
      ...(w.tsNotes || []).map((x) => h('p', { class: 'hlp' }, x)), // what the setup changed or could not do at Tailscale
      // One way on, into the app (nixny, 28.12.: "dashbaord würde ich da uach gar nicht mehr anbieten").
      h('button', { type: 'button', class: 'btn pri big', id: 'wdone', onclick: () => finish() }, ic('pfeil'), t('wiz.finish'))));
  }

  // Picture side (design .wizart): the logo, or once known the player's Discord picture and name.
  const meName = (srvMe || {}).name || disc.name || (st.me || {}).name || ((st.p2p || {}).profile || {}).name || (w.name || '').trim();
  const art = h('div', { class: 'wizart' + (meName ? ' me' : ''), 'aria-hidden': 'true' }, h('img', { src: 'logo.svg', alt: '' }));
  if (meName) {
    art.append(h('div', { class: 'wizme' }, h('span', { class: 'wzav' }, srvMe && srvMe.avatar ? crewPic(srvMe.avatar, meName) : disc.pic ? picImg(disc.pic) : w.picURL && w.mode === 'solo' ? h('img', { class: 'av', alt: '', src: w.picURL }) : crewPic((st.me || {}).avatar, meName)),
      h('b', {}, meName), h('small', {}, t((srvMe ? srvMe.discord : disc.id || (w.mode === 'server' && st.logged_in && !st.me)) ? 'wiz.me_discord'
        : w.mode === 'server' && st.logged_in ? 'wiz.me_server' : w.mode === 'solo' ? 'wiz.me_solo' : 'wiz.me_name'))));
  }

  // Step bar and buttons.
  const prog = h('div', { class: 'wprog' }, ...Array.from({ length: total }, (_, i) => h('i', { class: i + 1 < shownStep ? 'd' : i + 1 === shownStep ? 'c' : null })));
  const why = h('span', { class: 'wwhy', id: 'wwhy', role: 'status' }, missing);
  // What is missing is said when the player goes to "Next", not because the last click left the pointer or the focus on it:
  // the next page then began in red (found by the Mac session, 28.12.).
  const here = step + (onAddon ? 'c' : w.menuPage ? 'b' : 'a');
  const left = (e) => w.hinted !== here && (S.refocus || (e && e.type === 'mouseenter' && w.clickAt === e.clientX + ',' + e.clientY));
  const hint = (pulse) => {
    unhint();
    if (!missing) return;
    w.hinted = here;
    why.classList.add('on');
    const el = target && document.getElementById(target);
    if (!el) return;
    el.classList.add('whint');
    if (pulse) { if (/INPUT/.test(el.tagName)) el.focus(); else el.scrollIntoView({ block: 'center', behavior: 'smooth' }); }
  };
  // apply sets up what the player chose, after "Yes" on the last step: the solo server, the crew without a server
  // (with the Tailscale question), the characters. Until here nothing was created.
  const waitFor = async (ok, ms) => { for (let i = 0; i < ms / 400; i++) { await refresh(); if (ok(S.state || {})) return true; await new Promise((r) => setTimeout(r, 400)); } return false; };
  const apply = async () => {
    const nm = disc.name || (w.name || '').trim();
    let lateErr = ''; // said after everything is kept
    // kept: from here the assistant's work stays, also if the window is closed now. Told to the app the moment a crew or
    // solo stands, before anything that can take long: the channel on Discord may take half a minute to give up, and
    // who closed the window in that time found the crew gone after the next start (found by the Mac session, 23.12.).
    let isKept = false;
    const kept = async () => {
      if (isKept) return;
      isKept = true;
      await api('POST', '/api/wizard/done', {});
      await api('POST', '/api/onboarded', { done: true });
    };
    // A new crew or a join asks first ("Crew-Netz einschalten?"): the message comes after the answer there. It lay
    // over the question's title for its whole ten seconds (found by the Mac session, 24.12.).
    if (!(w.mode === 'p2p' && !p2p.on)) msg(t('wiz.applying'), 'busy');
    if (w.mode === 'solo' && !solo.running) { // on, but its server does not run: started again
      const r = await api('POST', '/api/solo', { on: true, name: nm });
      if (r.error) return msg(errText(r.error), true);
      if (!(await waitFor((s) => (s.solo || {}).running && s.logged_in, 30000))) return msg(errText((S.state || {}).error || 'solo.start'), true);
      await kept();
      if (w.picFile && !disc.id) { // the picture chosen in the assistant; without it the profile keeps the initials
        const r = await crewApi('POST', '/api/v2/me/avatar', undefined, w.picFile, w.picFile.type);
        if (!r.ok) lateErr = crewErr(r);
        else { S.pics = {}; S.bannerAt = 0; }
        wizPic(w, null);
      }
    }
    if (w.mode === 'p2p' && !p2p.on) {
      // The question before: Tailscale switches the app's built-in one on; Discord only is a makeshift and says so.
      let r;
      if (w.crewPick === 'join') {
        const i = await checkCode();
        if (!i || i.error) return msg(errText(i ? i.error : 'p2p.invite_bad'), true);
        const dc = overDiscord();
        if (!(await (dc ? confirmDiscord(true) : confirmTailnet(!i.tailnet)))) return msg('');
        msg(t('wiz.applying'), 'busy');
        r = await api('POST', '/api/p2p/join', { code: i.code, name: nm, consent: true, way: dc && i.tailscale ? 'discord' : undefined });
      } else {
        const dc = overDiscord();
        if (!(await (dc ? confirmDiscord(false) : confirmTailnet()))) return msg('');
        msg(t('wiz.applying'), 'busy');
        r = await api('POST', '/api/p2p/create', { crew: w.crew.trim(), name: nm, consent: true, channel: dc ? w.hook : undefined });
        if (!r.error && dc) w.hook = ''; // the address is the app's now; the page forgets it
        else if (dc && (r.error === 'p2p.meet_gone' || r.error === 'p2p.meet_address')) {
          // Discord does not know the address (copied wrong, most likely): nothing was created. Back at the crew
          // step the row says the channel is missing, with the button to enter it again (found by the Mac session:
          // the text spoke of "the creator" to the creator).
          w.hook = ''; w.step = 4;
          await refresh();
          return msg(errText('p2p.meet_unknown'), true);
        }
      }
      if (r.error) return msg(joinErr(r.error), true);
      await waitFor((s) => (s.p2p || {}).on, 10000);
      await kept();
    }
    // From here the crew (or solo) stands. Whatever goes wrong below is said at the end, after everything is kept:
    // the dialog about Discord used to wait here, before the characters, "done" and "onboarded", and who closed the
    // window at it found the crew gone after the next start of the app (found by the Mac session, 23.12.).
    const watch = !!w.watcher && w.mode !== 'solo';
    if (watch !== !!st.watcher) {
      const r = await api('POST', '/api/settings', { watcher: watch });
      if (r.error) lateErr = errText(r.error);
    }
    if (!watch && ((w.chars || []).some((c) => c.on) || wizPers(w).some(([c, p]) => wizLinkNew(c, p)))) {
      // The first one switched on is the main character (if the profile has none); the profile changes that later. The level the game log
      // shows goes along as a quiet start value: the server and the crew take it only while they know none, with no
      // card and no feed entry (wish 22.12.: everything right after the assistant).
      // Saving replaces the whole list: the characters the profile already has stay (taken over from version 1 with
      // their deaths and history, or set up before), the picked ones are added (nixny, 22.12.: only ever add, never
      // replace). The profile's main character stays the main one; without one, the first picked becomes it.
      const cur = await crewApi('GET', '/api/v2/me');
      const had = ((cur.ok ? cur.data.characters : w.have) || []).map((c) => ({ id: c.id, name: c.name, class: c.class || '', main: !!c.main, hidden: !!c.hidden, build_url: c.build_url || '' }));
      const hadMain = had.some((c) => c.main);
      const chars = [...had];
      (w.chars || []).filter((c) => c.on).forEach((c, i) => {
        if (chars.some((x) => x.name.toLowerCase() === c.name.toLowerCase())) return; // there already: its own values stay
        chars.push({ name: c.name, class: c.class || '', main: i === 0 && !hadMain, build_url: '',
          level: c.level >= 1 && c.level <= 100 ? c.level : undefined });
      });
      for (const [c, p] of wizPers(w)) { // from the tools' page
        const to = wizLinkNew(c, p) && chars.find((x) => x.name.toLowerCase() === c.name.toLowerCase());
        if (to && (p.link !== undefined || !to.build_url)) to.build_url = wizLink(c, p); // the file's own link never replaces one the profile has
      }
      const save = (list) => (w.mode === 'p2p'
        ? api('POST', '/api/p2p/profile', { name: (((S.state || {}).p2p || {}).profile || {}).name || nm, characters: list })
        : api('POST', '/api/server/characters', { characters: list }));
      let r = await save(chars);
      // A server older than the quiet start level refuses the unknown field: then the list without levels.
      if (r && r.error === 'input.invalid') r = await save(chars.map(({ level, ...c }) => c));
      if (r && r.error) lateErr = errText(r.error); // the profile takes the characters later; the crew is not lost for it
      else { S.prof = null; S.bannerAt = 0; } // the profile page reads it anew: its old list would undo this one
    }
    if (!watch) for (const [c, p] of wizPers(w)) { // chosen on the tools' page; until here it was only looked at
      if (!p.build || c && !p.on) continue;
      const r = await addBuilds(p.build.what, c ? c.name : '', !!c);
      if (r.error) lateErr = errText(r.error); else delete p.build;
    }
    // Whom the player left off here is no news on the overview right after ("4 neue Charaktere entdeckt").
    if (!watch) for (const c of (w.chars || []).filter((x) => !x.on)) await api('POST', '/api/chars/seen', { name: c.name });
    msg('');
    // "Yes" has set everything up, so from here it is kept and live. It used to count only with "Fertig" on the
    // last page: who closed the window at the Tailscale step (where one goes to the browser) found the crew gone
    // after the next start of the app, the unfinished assistant was undone (found by the Mac session, 23.12.).
    // The pages after this are guidance; the overview leads to the crew's network as well.
    await kept(); // with a server nothing was made here: now
    w.setupDone = true;
    await refresh();
    if (lateErr) msg(lateErr, true);
  };
  // finish keeps what the assistant made (last step); skipped undoes all of it first.
  const finish = async (skipped) => {
    await api('POST', skipped ? '/api/wizard/undo' : '/api/wizard/done', {});
    if (skipped) S.accessDone = null;
    await api('POST', '/api/onboarded', { done: true });
    S.wiz = { active: false };
    wizKeep(S.wiz);
    if (!skipped) S.ap = 'ueb'; // set up: the overview, not the page the assistant was started from (after a reset that was "Settings")
    // Set up: the log is read once from its start, and the app says so at the top (logNote). Without a log or for a
    // spectator the app answers with an error; the overview says what is missing.
    if (!skipped && !(S.state || {}).watcher) await api('POST', '/api/log/read', {});
    await refresh();
    // Cancelled after another language was chosen in step 1: the app is back in the old one, and so is this page.
    const lang = (S.state || {}).lang;
    if (skipped && lang && lang !== S.lang) { await loadLang(lang); await refresh(); }
  };
  const next = h('button', { type: 'button', class: 'btn pri', id: 'wnext', 'aria-disabled': String(!!missing),
    onmouseenter: (e) => { if (!left(e)) hint(false); }, onfocus: (e) => { if (!left(e)) hint(false); }, onmouseleave: unhint, onblur: unhint,
    onclick: async (e) => {
      if (missing) return hint(true);
      w.clickAt = e ? e.clientX + ',' + e.clientY : '';
      if (showWV) {
        if (w.wvOn) {
          msg(t('wiz.wv_busy'), 'busy');
          const r = await api('POST', '/api/webview2/install', {});
          if (r.error) msg(errText(r.error), true); else msg(t('webview2.started'));
        }
        w.wvSeen = true;
        return refresh();
      }
      // Another way to play than before: what the assistant set up for the old one goes (solo server, crew,
      // sign-in), so nothing of it is left behind.
      if (step === 2) {
        w.addonDone = w.menuPage = false; // who only watched has seen neither page of step 6
        if (w.applied && w.applied !== w.mode) {
          msg(t('wiz.undoing'), 'busy');
          await api('POST', '/api/wizard/undo', { keep_identity: true });
          S.accessDone = null;
          msg('');
        }
        // The characters were read for another way to play: its profile is not this one's.
        if (w.charsFor && w.charsFor.split('|')[0] !== w.mode) { w.charsLoad = null; w.charsLoaded = false; w.chars = undefined; w.have = undefined; w.wants = null; w.charsFor = ''; }
        w.applied = w.mode;
      }
      // An access code is redeemed by the button of the next step. Signed in already (at another server, or alone) that
      // step has no button: "signed in" stood there, and the code was never used.
      if (step === 2 && w.mode === 'server' && (!/^POECREW/i.test((w.server || srvKnown || '').trim()) || st.logged_in || st.logging_in)) {
        if (w.applying) return;
        const r = await wizHold(w, () => useServer(w.server || srvKnown));
        if (!r) return;
        if (r.discord === false) return msg(errText('login.no_discord'), true); // nobody can sign in there: said here, where the address can be changed
      }
      if (step === 4 && w.mode === 'p2p' && !p2p.on && w.crewPick === 'new') {
        if (!w.wayPage) { w.wayPage = true; if (!w.way) w.way = 'both'; return refresh(); } // the recommended way is preselected
        // Discord as the only way: its channel is needed to create the crew, so its guide comes here. Beside
        // Tailscale it comes after the crew's network, where that is set up (nixny, 24.12.: "Discord Einrichtung
        // in der app soll dort kommen, wo man gerade auch Tailscale macht und in der Reihenfolge erst tailscale
        // dann dc wenn man beides nutzen möchte").
        if (w.way === 'dc' && !w.hook) { w.dcGuide = true; (S.guide || {}).dcw = null; return refresh(); }
      }
      if (step === 4 && w.mode === 'p2p' && !p2p.on && w.crewPick === 'join') {
        const i = await checkCode();
        if (!i || i.error) return refresh(); // a code the app cannot read: the step says why
        // One that leads in over Discord: a page of its own says what that means, or lets the player choose.
        if (i.discord && !w.dcJoin) { w.dcJoin = true; return refresh(); }
      }
      if (onAddon) {
        if (!(await wizBuildDone(w))) return refresh();
        w.addonDone = true;
        if (w.backTo) { w.step = w.backTo; w.backTo = 0; w.menuPage = true; } // the keys were pressed already
        return refresh();
      }
      if (step === 6 && st.webview2 && !w.menuPage) { w.menuPage = true; w.menuFrom = null; w.menuDone = {}; return refresh(); }
      if (step === WIZ_STEPS) return wizHold(w, async () => { if (w.wants) await loadChars(); return apply(); }); // "Yes, set it up"
      let n = step + 1;
      if (n === 4 && gone(4)) n = 5;
      if (n === 5) { // before the characters' step: is there anything to show?
        if (!watching) await loadChars();
        if (gone(5)) n = 6;
      }
      if (n === 6 && gone(6)) n = 7;
      if (w.backTo) { n = w.backTo; w.backTo = 0; } // the step was opened from the summary ("Ändern"): straight back
      w.step = n;
      refresh();
    } }, nextLabel);
  // Every "Back" takes back what the step it leaves holds (nixny, 23.12.: "hab wieder ganz zurück geklickt aber die
  // sachen bleiben eingeloggt obwohl wir das ja nicht wollen. jedes zurück resetten das wovon es zurück geht"). The
  // sign-in step holds the sign-ins: leaving it backwards ends the one at the server and the one at Discord and
  // puts the app back where it stood when the assistant began; only the language stays, it belongs to step 1
  // (/api/wizard/undo, wizardtx.go). What was there before the assistant began is not the assistant's to take.
  const leave = {
    2: () => { w.mode = ''; w.server = ''; w.watcher = undefined; }, // watcher: back to what the app holds (wizard)
    3: async () => {
      w.name = ''; wizPic(w, null);
      w.charsLoad = null; w.charsLoaded = false; w.chars = undefined; w.have = undefined; w.wants = null; // they come from the profile of who is signed in
      msg(t('wiz.undoing'), 'busy');
      if (disc.state === 'waiting') await api('POST', '/api/discord/cancel', {});
      await api('POST', '/api/wizard/undo', { keep_lang: true });
      S.accessDone = null; // the access that code gave is taken back too: it has to be taken again
      msg('');
      w.applied = '';
      S.discordURL = '';
    },
    4: () => { w.crew = ''; w.code = ''; w.crewPick = ''; w.way = ''; w.wayPage = false; w.hook = ''; w.dcGuide = false; w.dcJoin = false; w.codeInfo = null; w.joinWay = '';
      w.jpick = w.jname = w.jcode = w.v1name = w.v1pin = w.v1code = ''; }, // typed for this server, not for the next one
    // The characters' choices go back to how the step begins. Which characters there are is no choice: it stays
    // known, so the count of steps does not jump while going back (seen by the design: "4 von 6" became "4 von 7").
    5: () => { (w.chars || []).forEach((c, i) => { c.on = i === 0 && !(w.have || []).length; }); },
    6: () => { w.testRun = w.testDone = w.menuPage = w.addonDone = false; w.per = {}; },
  };
  const back = h('button', { type: 'button', class: 'btn ter', id: 'wback', hidden: step === 1 || !!w.setupDone, disabled: w.applying || null, onclick: async (e) => {
    if (w.applying) return; // "Yes" is being carried out: no way back into a step meanwhile (the Mac session, 26.12.)
    if (step === 4 && w.dcJoin) { w.dcJoin = false; return refresh(); }
    if (step === 4 && w.wayPage) { w.wayPage = false; return refresh(); } // from the choice back to the crew's name
    if (step === 6 && w.menuPage) { w.menuPage = false; return refresh(); }
    if (step === 6 && addonStep && !onAddon) { w.addonDone = false; w.testRun = w.testDone = false; return refresh(); }
    const b = e.currentTarget;
    if (b.disabled) return;
    w.backTo = 0; // going back from a step opened from the summary: the usual way again
    b.disabled = true; // the sign-ins end at the server too: no second "Back" meanwhile
    let n = step - 1;
    while (n > 2 && gone(n)) n--; // the steps left out on the way here are left out on the way back
    for (let k = step; k > n; k--) if (leave[k]) await leave[k](); // also what the steps left out on the way hold
    w.step = n;
    refresh();
  } }, t('wiz.back'));
  // No way around the first setup (nixny, 26.12.: "in der einrichtung skip möglichkeit. rausmachen!"). Who runs the
  // assistant again later can cancel: what this run made is undone and the app is as it was before (w.again). The
  // button stands first in every step: away from "Next", and never where "Back" was a moment ago.
  const cancel = w.again ? h('button', { type: 'button', class: 'btn ter wcancel', 'data-klick': 'back', disabled: w.applying || null, onclick: () => (w.applying ? null : finish(true)) }, ic('x', 's'), t('ui.cancel')) : '';
  // The step slides in when it changes, not each time the window is drawn again (every change, every 30 s).
  const pane = h('div', { class: 'wpane' }, ...body);
  const page = onAddon ? 'addon' : step === 6 && w.menuPage ? 'menu' : step;
  if (S.wizDrawn === page) pane.style.animation = 'none';
  S.wizDrawn = page;
  wizKeep(w);
  // "All ready" is no step: no counter (it jumped from 7 of 7 to 5 of 5, the steps left out for an existing crew do not
  // count) and no foot, only the success and what follows (design §75).
  if (step === WIZ_STEPS && w.setupDone && !net) return [h('div', { class: 'wiz' }, art, h('div', { class: 'wizmain fertig' }, pane))];
  return [h('div', { class: onAddon ? 'wiz addon' : 'wiz' }, art, h('div', { class: 'wizmain' },
    h('div', { class: 'wtop' }, h('span', {}, net ? netTitle : t('wiz.step', { n: shownStep, of: total })), net ? net.path : prog),
    pane,
    net ? h('div', { class: 'wfoot' }, ...net.acts, h('button', { type: 'button', class: 'lnk wcancel', onclick: netLeave[1] }, netLeave[0]))
    : h('div', { class: 'wfoot' }, cancel, back, why, tester, tester && !w.testDone ? '' : next)))];
}

// wizBuild is the assistant's page about the tools: the characters in a list, each with a switch "Build" that folds out
// the place to add theirs (nixny, 30.12.: "in einer liste und man kann haken machen für build ... gleiches system wie in
// der app direkt", charbuild.js). What is chosen is only looked at; "Yes" on the last step puts it away (apply).
function wizBuild(w) {
  loadBuilds();
  const rows = wizPers(w), alone = !rows[0][0];
  return [h('h2', {}, t('wiz.addon_title')), h('p', { class: 'lead' }, t(keyName('glance') === '–' ? 'wiz.addon_lead_nokey' : 'wiz.addon_lead', { key: keyName('glance') })),
    h('div', { class: 'charlist bauten' }, ...rows.map(([c, p], i) => wizBuildRow(w, c, p, alone ? '' : i))), rows.some(([c, p]) => wizAdds(w, c, p)) ? buildKinds(h, ic) : ''];
}
// wizAdds: a build can be added there now. With one it is asked for only after "Choose another".
const wizAdds = (w, c, p) => (!c || !!p.on) && (!wizBuildName(w, c) || !!p.more);
function wizBuildRow(w, c, p, i) {
  p.i = i;
  const has = wizBuildName(w, c), old = !p.build && has, open = !c || p.on;
  const sub = p.build && p.on ? t('wiz.addon_ok') : old ? t('wiz.addon_here') : '';
  const name = has ? h('div', { class: 'bda' }, h('span', { class: 'mk' }, ic('check', 's')), h('div', {}, h('b', {}, has), h('small', {}, sub)),
    h('button', { type: 'button', id: 'wbmore' + i, class: 'lnk', 'aria-expanded': String(wizAdds(w, c, p)), onclick: () => { p.more = !wizAdds(w, c, p); p.on = p.more || !!p.build || wizLink(c, p) !== ((c || {}).build_url || ''); if (!p.more) wizCode(p, ''); refresh(); } }, t(wizAdds(w, c, p) ? 'ui.cancel' : 'wiz.addon_other'))) : '';
  const sw = !c ? '' : h('label', { class: 'charrow' }, h('span', { class: 'mk' }, ic(clsIcon(c.class))), h('b', {}, c.name),
    h('span', {}, [c.class, c.level ? t('p2p.level', { n: c.level }) : ''].filter(Boolean).join(' · ')), h('em', {}, t('wiz.addon_switch')),
    h('input', { type: 'checkbox', role: 'switch', id: 'wbon' + i, checked: !!(p.on || has), 'aria-label': t('wiz.addon_switch') + ': ' + c.name, onchange: (e) => {
      p.on = e.target.checked;
      if (!p.on) { delete p.build; delete p.link; p.more = false; wizCode(p, ''); if (wizHere(w, c)) msg(t('wiz.addon_stays', { name: c.name })); }
      refresh();
    } }), h('i', { 'aria-hidden': 'true' }));
  const mine = wizHere(w, c);
  const add = !open ? '' : h('div', { class: 'chbn' }, wizAdds(w, c, p) ? buildAdd(i, { code: () => p.code, typed: (v) => { p.code = v; }, take: (what) => wizTake(w, c, p, what),
    lying: buildGood().filter((g) => !g.list.some((x) => x.b.file === mine)), pick: (file) => { p.build = { what: [{ file }], builds: groupOf(file).list.map((x) => x.b) }; wizTaken(c, p); refresh(); } }) : '',
    // The link to where the build comes from (nixny, 29.12.: "zum verlinken zur quelle"): the same one the profile has at
    // the character. The overview cannot read it, so it stands apart from the file and the code.
    // While a build is being chosen it says itself what it is, so that the list of what works is seen under it.
    c ? h('div', { class: 'fld' }, wizAdds(w, c, p) ? '' : h('label', { for: 'wblink' + i }, t('profile.char_build')), h('input', { id: 'wblink' + i, class: 'inp', type: 'text', inputmode: 'url', autocomplete: 'off', spellcheck: 'false', 'aria-label': t('profile.char_build'), placeholder: wizAdds(w, c, p) ? t('wiz.addon_link') : 'https://…', value: wizLink(c, p), oninput: (e) => { p.link = e.target.value; } }),
      wizAdds(w, c, p) ? '' : h('small', { class: 'hlp' }, t('wiz.addon_link_hint', { name: c.name }))) : '');
  return h('div', { class: 'bchr' + (open || has ? ' auf' : '') }, sw, name, add);
}
// wizChars are the characters the profile has after "Yes".
const wizChars = (w) => { const have = w.have || []; return [...have, ...(w.chars || []).filter((c) => c.on && !have.some((x) => x.name.toLowerCase() === c.name.toLowerCase()))]; };
// wizPers are these characters, each with what was chosen for them: { on, build, link, code }. Without one there is a
// single place (no character); what was chosen there goes to the main one as soon as somebody is known.
function wizPers(w) {
  const per = w.per = w.per || {}, all = wizChars(w), key = (c) => c.name.toLowerCase();
  if (!all.length) return [[null, per[''] = per[''] || {}]];
  if ((per[''] || {}).build) {
    const k = key((w.have || []).find((c) => c.main) || (w.chars || []).find((c) => c.on) || all[0]);
    if (!(per[k] || {}).build) per[k] = { ...per[k], ...per[''], on: true };
  }
  delete per[''];
  return all.map((c) => [c, per[key(c)] = per[key(c)] || {}]);
}
// wizHere is the file the overview shows of a character already ('' or undefined: none).
const wizHere = (w, c) => (B.list ? B.list.shown[c ? c.name : ''] : '');
// wizLink is the build link of a character after "Yes": typed here, else the profile's, else the one the file names.
const wizLink = (c, p) => (p.link !== undefined ? p.link : c.build_url || (((p.build || {}).builds || []).find((b) => b.link) || {}).link || '');
const wizLinkNew = (c, p) => !!c && !!p.on && wizLink(c, p) !== (c.build_url || '');
const wizSite = (link) => { try { return new URL(link).hostname.replace(/^www\./, ''); } catch (e) { return link; } };
const wizTitle = (b) => b.name.replace(/^(act|akt) \d+ - /i, '');
// wizBuildName: the build a character has after "Yes"; the acts of one build count as one.
function wizBuildName(w, c) {
  const p = (w.per || {})[c ? c.name.toLowerCase() : ''] || {}, g = groupOf(wizHere(w, c));
  if (!p.build) return g ? groupName(g) : '';
  const names = [...new Set(p.build.builds.map(wizTitle))];
  return names.length > 1 ? t('wiz.addon_more', { name: names[0], n: names.length - 1 }) : names[0];
}
// wizSum is the summary's line: with several characters each by their name.
function wizSum(w) {
  const rows = wizPers(w);
  return rows.map(([c, p]) => {
    const name = wizBuildName(w, c), link = wizLinkNew(c, p) && wizLink(c, p) ? t('wiz.sum_link', { site: wizSite(wizLink(c, p)) }) : '';
    if (rows.length < 2) return [name, link].filter(Boolean).join(' · ');
    return name || link ? c.name + ': ' + (name && link ? name + ' (' + link + ')' : name || link) : '';
  }).filter(Boolean).join(' · ') || t('wiz.sum_build_none');
}
// wizTake looks at what was chosen or typed and keeps it for "Yes".
async function wizTake(w, c, p, what) {
  const text = what.length === 1 ? (what[0].text || '').trim() : '';
  if (c && /^https?:\/\/\S+$/i.test(text)) { // a link in the field of the code goes where links belong, and the message says what the overview needs
    p.link = text;
    wizCode(p, '');
    const link = document.getElementById('wblink' + p.i);
    if (link) link.value = text;
    msg(t('wiz.addon_link_moved'));
    await refresh();
    return false;
  }
  const builds = [], good = [];
  let error = '', bad = 0;
  for (const one of what) {
    const r = one.error ? one : await api('POST', '/api/builds/import', { ...one, look: true });
    if (r.error) { error = r.error; continue; }
    builds.push(...r.builds);
    bad += r.bad || 0;
    good.push(one);
  }
  if (error) msg(errText(error), true); else if (bad) msg(t('builds.many_bad', { bad }), true); else msg('');
  if (!good.length) return false;
  p.build = { what: good, builds };
  wizTaken(c, p);
  await refresh();
  return true;
}
// wizTaken: a build is chosen, the place to add one closes. A link emptied for the file before: another file, another link.
function wizTaken(c, p) {
  p.on = true;
  p.more = false;
  if (p.link === '' && !(c || {}).build_url) delete p.link;
  wizCode(p, '');
}
// wizCode sets the code of a character's field: used or put away, it is drawn empty again (uiKeep).
function wizCode(p, code) {
  p.code = code;
  const field = document.getElementById('wbcode' + p.i);
  if (field) field.value = code;
}
// wizBuildDone: a code still in a field is looked at, and what was typed as a link becomes a full address. false: it
// does not go on, the message says why.
async function wizBuildDone(w) {
  for (const [c, p] of wizPers(w)) {
    if (c && !p.on) continue;
    if ((p.code || '').trim() && !(await wizTake(w, c, p, [{ text: p.code }]))) return false;
    if (!c || p.link === undefined) continue; // only what was typed: the file's goes with the file
    const typed = p.link.trim(), link = !typed ? typed : 'https://' + typed.replace(/^https?:\/\//i, '');
    if (link && (link.length > 300 || !/^https:\/\/[^\s/<>"]+\.[^\s<>"]+$/.test(link))) { msg(t('err.character.build_url'), true); return false; }
    p.link = link;
  }
  return true;
}

// testMoves: the first card was shown. The test's button moves from the place of "Next" to its left and turns from red to
// white, and "Next" pops up where it stood (nixny, 28.12.).
function testMoves() {
  const test = document.getElementById('wtest'), next = document.getElementById('wnext');
  if (!test || !next || !test.animate || matchMedia('(prefers-reduced-motion: reduce)').matches) return;
  const red = getComputedStyle(next).backgroundColor;
  test.animate([{ transform: `translateX(${next.getBoundingClientRect().right - test.getBoundingClientRect().right}px)`, backgroundColor: red, color: '#fff' }, { transform: 'none' }], { duration: 420, easing: 'cubic-bezier(.2,.7,.3,1)' });
  next.animate([{ transform: 'scale(0)', opacity: 0 }, { transform: 'scale(1.14)', opacity: 1, offset: 0.65 }, { transform: 'none', opacity: 1 }], { duration: 380, delay: 280, fill: 'backwards', easing: 'ease-out' });
}

// unhint takes the markings of what is missing away again.
function unhint() {
  document.querySelectorAll('.whint').forEach((x) => x.classList.remove('whint'));
  const why = document.getElementById('wwhy');
  if (why) why.classList.remove('on');
}

// loginBtn signs in at the crew's server that is set. While the browser is open for it, it is the way to stop waiting.
const loginBtn = (st) => (st.logging_in ? stopBtn('/api/login/cancel') : h('button', { type: 'button', class: 'btn pri', onclick: async () => {
  const r = await api('POST', '/api/login', {});
  if (r.error) return msg(errText(r.error), true);
  refresh();
} }, t('ap.login_btn')));

// stopBtn is the "Cancel" next to every wait for the browser (Discord), so the app never hangs on it.
function stopBtn(path) {
  return h('button', { type: 'button', class: 'btn ter', 'data-klick': 'back', onclick: async () => { await api('POST', path, {}); refresh(); } }, t('ui.cancel'));
}

// waitBig: waiting for the sign-in in the browser, as large as the check that comes after it and in the same place
// (design §153; nixny, 28.12.: "auch hier ist das alte hässliche ui. das musst du überall durchgehen und fixen").
function waitBig(path, url) {
  return bigWait('spieler', t('discord.wait_title'), h('p', { class: 'alt' }, t('discord.wait_text')),
    h('div', { class: 'arow' }, url ? h('a', { class: 'btn sec', href: url, target: '_blank', rel: 'noopener' }, t('discord.reopen')) : '', stopBtn(path)));
}
// bigWait: the ring itself, for everything the player only has to wait for.
// wizHold: no "Back" and no "Cancel" while fn runs. What is half made cannot be told apart from what is done, and the
// message of the setup stood on after it (found by the Mac session, 26.12.); an access code being tried works in the
// folder that going back would restore, and threw the assistant forward again.
async function wizHold(w, fn) {
  const set = (on) => { w.applying = on; document.querySelectorAll('.wfoot .wcancel, #wback, .wpane button.lnk').forEach((x) => { x.disabled = on; }); };
  set(true);
  try { return await fn(); } finally { set(false); }
}

function bigWait(icon, title, ...under) {
  return h('div', { class: 'done', role: 'status' }, h('div', { class: 'wartemk' }, ic(icon), h('span', { class: 'spin' })), h('h3', {}, title), ...under);
}

// bugDialog reports a problem right in the app window (wish from the Mac test, 21.12.): text and the two
// logs, without a name (report.go), then to the developer's Discord. A build without the Discord way prepares a GitHub issue.
async function bugDialog() {
  const opener = document.activeElement;
  const info = await api('GET', '/api/report');
  const viaDiscord = !!info.discord;
  const text = h('textarea', { id: 'bugtext', class: 'inp', rows: 4, maxlength: 1500, placeholder: t('bug.text_hint') });
  const opts = { log: true, game: true };
  const send = h('button', { class: 'btn pri' }, ic(viaDiscord ? 'meldung' : 'pfeil', 's'), t(viaDiscord ? 'bug.send' : 'bug.prepare'));
  const scrim = h('div', { class: 'scrim on' });
  const close = () => { dlg.classList.remove('on'); scrim.classList.remove('on'); pageStill(); setTimeout(() => { dlg.remove(); scrim.remove(); }, 250); focusBack(opener); };
  const github = (url) => { const a = h('a', { href: url, target: '_blank', rel: 'noopener' }); document.body.append(a); a.click(); a.remove(); };
  // With Discord the public GitHub issue stays a second way (wish from the Mac test, 22.12.): prepared, without logs.
  const viaGithub = viaDiscord ? h('button', { class: 'btn sec', title: t('bug.github') }, ic('pfeil', 's'), t('bug.github_open')) : '';
  const go = async (toGithub) => {
    send.disabled = true;
    if (viaGithub) viaGithub.disabled = true;
    const r = await api('POST', '/api/report', { text: text.value, with_log: opts.log, with_game_log: opts.game, github: toGithub });
    send.disabled = false;
    if (viaGithub) viaGithub.disabled = false;
    if (r.sent) { close(); return msg(t('bug.sent')); }
    if (r.error && !r.issue_url) return msg(errText(r.error), true);
    if (r.error) msg(errText(r.error) + ' ' + t('bug.not_sent_hint'), true);
    close();
    github(r.issue_url);
  };
  send.onclick = () => go(false);
  if (viaGithub) viaGithub.onclick = () => go(true);
  const dlg = h('div', { class: 'dlg', role: 'dialog', 'aria-modal': 'true', 'aria-label': t('bug.title') },
    h('div', { class: 'dh' }, h('div', {}, h('h3', {}, t('bug.title'))), h('button', { class: 'close', 'aria-label': t('ui.close'), onclick: close }, ic('x'))),
    h('div', { class: 'db' }, h('p', {}, t(viaDiscord ? 'bug.intro_short' : 'bug.intro_github')),
      h('div', { class: 'fld' }, h('label', { for: 'bugtext' }, t('bug.text_label')), text, h('small', { class: 'hlp' }, t('bug.no_names'))),
      viaDiscord ? [tgl(t('bug.with_log'), true, (on) => { opts.log = on; }), tgl(t('bug.with_game_log'), true, (on) => { opts.game = on; })] : '',
      h('p', { class: 'hlp' }, t(viaDiscord ? 'bug.privacy_both' : 'bug.privacy_github')),
      // The report names nobody, so who wants an answer writes themself (nixny, 28.12.: "mit uns in verbindung setzen").
      S.state.support ? h('button', { type: 'button', class: 'btn ter breit', title: t('ap.discord_join'), onclick: () => opened(api('POST', '/api/open-support', {})) }, ic('chat', 's'), t('bug.contact')) : ''),
    // Two ways fit the footer only without "Cancel"; the dialog still closes with ✕, Esc and a click beside it.
    h('div', { class: 'df' }, send, viaGithub || h('button', { class: 'btn ter', 'data-klick': 'back', onclick: close }, t('ui.cancel'))));
  scrim.onclick = close;
  dlgKeys(dlg, close);
  document.body.append(scrim, dlg);
  pageStill();
  requestAnimationFrame(() => { dlg.classList.add('on'); text.focus(); });
}

// numbersDialog shows who is behind the app and how much work is in it (design §100, §114). On the left nixny's part,
// said large (nixny, 25.12.: "habe ideen, strukturelle planung, ux design etc gemacht ... denke das geht unter"); on
// the right the numbers, the hours first, each with its share of 1.0 and 2.0. They are counted elsewhere and come with
// the app (aufwand.json); a number the file does not have yet has no row.
async function numbersDialog() {
  if (document.querySelector('.azl')) return;
  const opener = document.activeElement;
  let d = S.numbers;
  if (!d) {
    try { const r = await fetch('aufwand.json'); if (r.ok) d = S.numbers = await r.json(); } catch (e) { /* said below */ }
    if (!d) return msg(t('num.failed'), true);
  }
  const n = (x) => Number(x).toLocaleString(S.lang);
  const day = (iso, o) => new Date(iso + 'T12:00:00').toLocaleDateString(S.lang, { day: 'numeric', month: 'long', ...o });
  const about = ['hours', 'wishes', 'decisions', 'corrections']; // estimates or sorted by hand: said as such
  const val = (key, x) => (about.includes(key) ? t('num.about', { n: n(x) }) : n(x));
  const share = (key) => h('span', { class: 'stk', 'aria-hidden': 'true' }, ...[d.v1[key], d.v2[key]].map((x, i) => {
    const el = h('i', { class: 'z' + (i + 1) });
    el.style.setProperty('flex-grow', x);
    return el;
  }));
  const part = (icon, key) => h('li', {}, h('span', { class: 'mk' }, ic(icon)), h('b', {}, t('num.r_' + key)), h('small', {}, t('num.r_' + key + '_sub')));
  const row = ([icon, key]) => h('tr', {}, h('th', { scope: 'row' }, ic(icon), t('num.' + key)), h('td', { class: 'e' }, val(key, d.v1[key])),
    h('td', { 'aria-hidden': 'true' }, share(key)), h('td', {}, val(key, d.v2[key])),
    h('td', { class: 'g' }, about.includes(key) ? h('small', {}, t('num.ca')) : '', n(d.total[key])));
  // All three alike: what it is, the number, one short line on it.
  const fact = (icon, key, v, text) => h('div', {}, h('span', {}, ic(icon), t('num.f_' + key)), h('b', {}, v), h('small', {}, text));
  const rows = [['idee', 'wishes'], ['check', 'decisions'], ['hammer', 'corrections'], ['chat', 'prompts'], ['text', 'words'], ['bild', 'images']].filter(([, key]) => d.total[key] != null);
  const scrim = h('div', { class: 'scrim on' });
  const close = () => { dlg.classList.remove('on'); scrim.classList.remove('on'); pageStill(); setTimeout(() => { dlg.remove(); scrim.remove(); }, 250); focusBack(opener); };
  const dlg = h('div', { class: 'dlg azl', role: 'dialog', 'aria-modal': 'true', 'aria-label': t('num.title'), tabindex: '-1' },
    h('div', { class: 'azp' }, h('span', { class: 'azv' }, t('num.by')), h('b', { class: 'azn' }, 'nixny'), h('p', { class: 'azb' }, t('num.it'), h('br'), t('num.design')),
      h('ul', { class: 'azu' }, part('idee', 'ideas'), part('plan', 'plan'), part('stift', 'ux'), part('controller', 'test'), part('check', 'decide'), part('play', 'trailer')),
      h('p', { class: 'azc' }, t('num.code'))),
    h('div', { class: 'dh' }, h('div', {}, h('h3', {}, t('num.title')), h('p', {}, t('num.intro'))),
      h('button', { class: 'close', 'data-klick': 'back', 'aria-label': t('ui.close'), title: t('ui.close'), onclick: close }, ic('x'))),
    h('div', { class: 'db' },
      h('div', { class: 'azs' }, h('b', {}, h('small', {}, t('num.ca')), n(d.total.hours), h('small', {}, t('num.h'))), share('hours'),
        h('small', {}, t('num.days', { n: n(d.days) })), h('span', { class: 'p' }, h('span', {}, h('b', {}, '1.0'), val('hours', d.v1.hours)), h('span', {}, h('b', {}, '2.0'), val('hours', d.v2.hours)))),
      h('table', { class: 'azt' }, h('thead', {}, h('tr', {}, h('th', {}), h('th', { class: 'e', scope: 'col' }, '1.0'), h('th', { 'aria-hidden': 'true' }), h('th', { scope: 'col' }, '2.0'), h('th', { class: 'g', scope: 'col' }, t('num.all')))),
        h('tbody', {}, ...rows.map(row))),
      h('div', { class: 'az3' }, fact('mond', 'night', t('num.prompts_n', { n: n(d.night) }), t('num.night')),
        fact('kalender', 'day', t('num.prompts_n', { n: n(d.longestDay.prompts) }), t('num.day', { day: day(d.longestDay.date, { month: 'short' }), h: n(d.longestDay.hours) })),
        fact('chat', 'long', t('num.words_n', { n: n(d.longestPrompt) }), t('num.longest', { n: n(Math.round(d.total.words / d.total.prompts)) })))),
    h('p', { class: 'hlp' }, t('num.how', { day: day(d.asOf, { year: 'numeric' }) })));
  scrim.onclick = close;
  dlgKeys(dlg, close);
  document.body.append(scrim, dlg);
  pageStill();
  requestAnimationFrame(() => { dlg.classList.add('on'); dlg.focus({ preventScroll: true }); });
}

// privacyDialog shows the privacy policy (design §157): from the setup's first page and from the settings. The text comes
// with the app, so it is there without a network: privacy.h1 and privacy.p1, h2 and p2, ... as far as they go; an empty
// line starts a new paragraph, an address becomes a link.
function privacyDialog() {
  if (document.querySelector('.dsg')) return;
  const opener = document.activeElement, has = (k) => k in S.dict || k in S.fallback;
  const para = (x) => h('p', {}, ...x.split(/(https:\/\/[^\s]*[^\s.,;:)])/).map((y, i) => (i % 2 ? h('a', { class: 'lnk', href: y, target: '_blank', rel: 'noopener noreferrer' }, y.slice(8)) : y)));
  const parts = [];
  for (let i = 1; has('privacy.h' + i); i++) parts.push(h('section', {}, h('h4', {}, t('privacy.h' + i)), ...t('privacy.p' + i).split('\n\n').map(para)));
  const scrim = h('div', { class: 'scrim' });
  const close = () => { dlg.classList.remove('on'); scrim.classList.remove('on'); pageStill(); setTimeout(() => { dlg.remove(); scrim.remove(); }, 250); focusBack(opener); };
  const body = h('div', { class: 'db', tabindex: '0', role: 'region', 'aria-label': t('privacy.title') }, ...parts); // the arrow keys scroll it
  const dlg = h('div', { class: 'dlg dsg', role: 'dialog', 'aria-modal': 'true', 'aria-label': t('privacy.title') },
    h('div', { class: 'dh' }, h('div', {}, h('h3', {}, t('privacy.title')), h('p', {}, t('privacy.asof'))),
      h('button', { class: 'close', 'data-klick': 'back', 'aria-label': t('ui.close'), title: t('ui.close'), onclick: close }, ic('x'))), body);
  scrim.onclick = close;
  dlgKeys(dlg, close);
  document.body.append(scrim, dlg);
  requestAnimationFrame(() => { scrim.classList.add('on'); dlg.classList.add('on'); pageStill(); body.focus({ preventScroll: true }); });
}

// keyLabel writes a key as the app keeps it ("Ctrl+Alt+Shift+Cmd+K", hotkeys.go) the way this system shows keys:
// ⌃⌥⇧⌘K on a Mac. keyName is the overlay key in use for show, sound or menu (the player's choice or the default).
function keyLabel(v) {
  if (!v) return '';
  if ((S.state || {}).platform !== 'darwin') return v.split('+').map((p) => keyWord(p, S.lang)).join('+');
  const sym = { Ctrl: '⌃', Alt: '⌥', Shift: '⇧', Cmd: '⌘' };
  return v.split('+').map((p) => sym[p] || keyWord(p, S.lang)).join('');
}
// keyCaps is that key as single caps, one per key to hold.
const keyCaps = (which) => { const v = (((S.state || {}).overlay_look || {}).keys || {})[which] || ''; return v.split('+').filter(Boolean).map(keyLabel); };
function keyName(which) { return keyLabel((((S.state || {}).overlay_look || {}).keys || {})[which]) || '–'; }

// Choosing an overlay key ends by itself when the player turns to something else: a click anywhere but on a key
// field, another window. Otherwise the next key typed on any page would be taken as the overlay key.
// Meanwhile the app gives its own keys back (hotkeys.go handleKeysFree): this page would not see one of them otherwise.
let recEnd = 0;
const recSet = (k) => {
  clearTimeout(recEnd);
  if (k) recEnd = setTimeout(recStop, 25000); // before the app takes them again by itself
  S.recKey = k;
  const said = api('POST', '/api/overlay/keys', { on: !!k });
  refresh();
  return said;
};
const recStop = () => { if (S.recKey) recSet(''); };
document.addEventListener('click', (e) => { if (S.recKey && !(e.target.closest && e.target.closest('.keys'))) recStop(); }, true);
window.addEventListener('blur', recStop);

// Choosing an overlay key: the field waits for a key with its modifiers (Esc stops), then the app takes it.
const recTake = async (e) => {
  if (!S.recKey || e.type === 'mousedown' && !keyOf(e)) return; // left and right: a click as ever
  e.preventDefault();
  e.stopPropagation();
  if (e.key === 'Escape') { recStop(); return; }
  const key = keyOf(e);
  if (!key && /^(Control|Alt|AltGraph|Shift|Meta|OS|CapsLock|Fn)$/.test(e.key)) return; // a modifier alone: wait for the key itself
  if (!key) return msg(t('err.hotkey.unknown'), true); // Space, ö, an arrow: it said nothing before, and the field seemed broken
  const v = [e.ctrlKey && 'Ctrl', e.altKey && 'Alt', e.shiftKey && 'Shift', e.metaKey && 'Cmd'].filter(Boolean).concat(key).join('+');
  const which = S.recKey;
  recTake.button = e.type === 'mousedown' ? e.button : -1;
  clearTimeout(recEnd);
  S.recKey = ''; // the app takes its keys again with the choice
  const r = await api('POST', '/api/settings', { hotkeys: { [which]: v } });
  if (r.error) { msg(errText(r.error), true); return recSet(which); } // it goes on waiting: the next try needs no click
  msg('');
  refresh();
};
document.addEventListener('keydown', recTake, true);
document.addEventListener('mousedown', recTake, true);
// The button just chosen does not leaf back in the app as well when it is let go.
document.addEventListener('mouseup', (e) => { if (recTake.button === e.button) { e.preventDefault(); recTake.button = -1; } }, true);

// useServer saves a server's address or access code (an access code first asks about Tailscale) and returns what
// the server offers ({discord}), or null after showing the error. Every way to sign in calls it first,
// so the login code works with a newly typed address too.
async function useServer(v) {
  v = (v || '').trim();
  if (!v) { msg(t('wiz.need_server'), true); return null; }
  const code = /^POECREW/i.test(v), at = (S.state || {}).server, had = S.accessDone || {};
  // Taken already, and the app is still at that server: nothing to redo. Every new try to sign in asked about Tailscale
  // once more and entered another device there.
  if (code && at && had.code === v && had.server === at) return {};
  if (code && !(await confirmTailnet())) return null;
  msg(t('server.checking'), 'busy');
  const r = await api('POST', '/api/server', { server: v, consent: code });
  if (r.error) { msg(errText(r.error), true); return null; }
  msg('');
  if (code) {
    const now = await api('GET', '/api/state');
    if (now.version) S.state = now; // the address behind the code is known only now
    S.accessDone = { code: v, server: now.server };
  }
  return r;
}

// confirmTailnet asks before the app switches on its built-in Tailscale (creating or joining a crew, a server's
// access code): what it is and what it is not, then a checkbox and a button, so nobody does it by accident.
// Resolves to true only when both were used.
// own: the code brings addresses only, so the crew runs over a Tailscale the players installed themselves. The app
// switches nothing on then, and the question says that instead, without the checkbox (design §74).
function confirmTailnet(own) {
  if (own) return dialog({ title: t('tailnet.own_title'), text: t('tailnet.own_what'), list: [t('tailnet.own_1'), t('tailnet.own_2')], ok: t('tailnet.own_ok'), cancel: t('tailnet.consent_cancel') });
  return dialog({ title: t('tailnet.consent_title'), text: t('tailnet.consent_what'),
    list: [t('tailnet.consent_not1'), t('tailnet.consent_not2'), t('tailnet.consent_not3')],
    tick: t('tailnet.consent_tick'), ok: t('tailnet.consent_ok'), cancel: t('tailnet.consent_cancel') });
}

// ── Pages: the app window (design .appwin): side bar with Übersicht · Crew · Overlay & Töne · Einstellungen ──

// The app's pages in the side bar. The crew's parts (profile, media, the stream view) were sub-tabs of "Crew"
// before; nobody finds the profile there (nixny, 23.12.), so each is a page of its own (design §44). A crew's
// connection without a server is the last part of the crew page: rarely needed, and looked for there first.
const AP = [['ueb', 'haus', 'ap.overview'], ['prof', 'spieler', 'crew.tab_profile'], ['crew', 'crew', 'ap.crew'], ['med', 'bild', 'crew.tab_media'],
  ['ovt', 'ton', 'ap.overlay'], ['teil', 'stream', 'ap.stream'], ['werk', 'hammer', 'ap.tools'], ['ein', 'zahnrad', 'ap.settings'], ['perf', 'tacho', 'ap.perf']];
// ownsCrew: the media are the creator's (nixny, 31.12.: "Nur Ersteller"), and one's own playing alone. While the server
// does not answer, what was known last holds: the creator is not taken off the page.
function ownsCrew(st) {
  const p2p = st.p2p || {}, crew = (st.me || {}).crew;
  if ((st.solo || {}).on) return true;
  if (p2p.on) return !!p2p.creator;
  if (crew) S.owns = { at: st.server, is: crew.role === 'creator' };
  return !!S.owns && S.owns.at === st.server && S.owns.is;
}
// apPages: the pages this player has. Profile, media and stream need a way to play (a crew, or alone).
function apPages(st) {
  const p2p = st.p2p || {}, solo = st.solo || {};
  const playing = solo.on || (!solo.busy && (p2p.on || (st.logged_in && !(st.me && !st.me.crew))));
  return AP.filter(([id]) => (playing || !['prof', 'med', 'teil'].includes(id)) && (id !== 'med' || ownsCrew(st)));
}

// resumeWizard is the assistant's place after the window was closed in the middle of it. What is set up already
// (a crew without a server, the solo server) was made by "Yes" on the last step: the assistant goes on behind it,
// with the network guide if that is still owed. Signed in to a server and no more: at the sign-in step.
// fitPic makes a picture fit for a profile: the servers take 512 KB, a photo from a phone has several MB. Every picture is
// drawn anew, a square of at most 512 pixels cut from its middle, also a small one: what a camera wrote into the file
// beside the picture, the place it was taken above all, stays behind that way, for the whole crew gets this file (found
// by the Mac session, 26.12.). A PNG stays one and keeps what is transparent, if it is small enough so; everything else
// becomes a JPEG. null: not a picture this can read.
async function fitPic(file) {
  if (!/^image\/(png|jpeg|webp)$/.test(file.type)) return null;
  const url = URL.createObjectURL(file), img = new Image();
  try {
    img.src = url;
    await img.decode();
    const side = Math.min(img.naturalWidth, img.naturalHeight), out = Math.min(side, 512), c = h('canvas', { width: out, height: out }), x = c.getContext('2d');
    const draw = (type, q) => {
      x.clearRect(0, 0, out, out);
      if (type === 'image/jpeg') { // behind a transparent picture: JPEG knows no transparency
        x.fillStyle = '#04061A';
        x.fillRect(0, 0, out, out);
      }
      x.imageSmoothingQuality = 'high';
      x.drawImage(img, (img.naturalWidth - side) / 2, (img.naturalHeight - side) / 2, side, side, 0, 0, out, out);
      return new Promise((ok) => c.toBlob(ok, type, q));
    };
    let b = file.type === 'image/png' ? await draw('image/png') : null;
    if (!b || b.size > 512 * 1024) b = await draw('image/jpeg', 0.9);
    if (b) b.name = file.name; // the profile page shows it
    return b;
  } catch (e) { return null; } finally { URL.revokeObjectURL(url); }
}

// wizPic keeps the picture chosen in the assistant (or none): the file for the upload, and an address of it for the
// preview, which is given back when the picture changes or goes.
function wizPic(w, file) {
  if (w.picURL) URL.revokeObjectURL(w.picURL);
  w.picFile = file || null;
  w.picURL = file ? URL.createObjectURL(file) : '';
}

// wizKeep notes where the assistant stands, for the page being loaded anew: F5, or the window closed and opened again.
// It began at the sign-in again then, and one "Back" from there gave up the server as well (a friend's setup, 31.12.).
// What only this page holds is not written down: codes, a webhook, a PIN, a picture, a chosen build. Whoever had one goes
// on at the step where it is asked for. The browser's storage belongs to the app's address, which is new at every start.
const WIZ_KEEP = ['step', 'mode', 'applied', 'watcher', 'again', 'name', 'crew', 'crewPick', 'way', 'crewHere', 'backTo', 'addonDone', 'menuPage', 'menuFrom', 'menuDone', 'testDone', 'wvSeen', 'wvShown'];
function wizKeep(w) {
  try {
    if (!w.active || w.setupDone) return localStorage.removeItem('wiz');
    const k = {}, code = /^POECREW/i.test((w.server || '').trim()), signed = !!(S.state || {}).logged_in;
    for (const x of WIZ_KEEP) if (w[x] !== undefined) k[x] = w[x];
    if (!code) k.server = w.server || '';
    k.wants = w.charsLoaded ? (w.chars || []).filter((c) => c.on).map((c) => c.name) : w.wants || null;
    if (Object.values(w.per || {}).some((p) => p.build || p.link || p.code) && k.step > 6) k.step = 6;
    if (k.step === 6 && Object.values(w.per || {}).some((p) => p.build || p.link || p.code)) k.addonDone = k.menuPage = false;
    if (w.mode === 'p2p' && (w.code || w.hook)) k.step = Math.min(k.step, 4);
    if (w.picFile) k.step = Math.min(k.step, 3);
    if (w.mode === 'server' && !signed) k.step = Math.min(k.step, code ? 2 : 3);
    localStorage.setItem('wiz', JSON.stringify(k));
  } catch (e) { /* no storage: it begins where the app's state tells */ }
}
function wizKept(st) {
  let k = null;
  try { k = JSON.parse(localStorage.getItem('wiz')); } catch (e) { /* none */ }
  if (!k || !(k.step >= 1 && k.step <= WIZ_STEPS) || !!k.again !== !!st.onboarded) return null;
  if (k.mode === 'server' && !st.logged_in) k.step = Math.min(k.step, 3); // signed out meanwhile
  return { ...k, active: true, began: true };
}

function resumeWizard(st) {
  const p2p = st.p2p || {}, solo = st.solo || {};
  const kept = !st.onboarded && (p2p.on || solo.on) ? null : wizKept(st);
  if (kept) return kept;
  // Run once more, the crew or solo there is may be the one from before: only the player knows how far they were.
  // What stands there counts as this run's: another way chosen now takes it back.
  if (st.onboarded) return { active: true, step: 1, mode: '', applied: p2p.on ? 'p2p' : solo.on ? 'solo' : st.server ? 'server' : '', began: true, again: true };
  const mode = p2p.on ? 'p2p' : solo.on ? 'solo' : st.logged_in ? 'server' : '';
  const w = { active: true, step: 1, mode, applied: mode, began: true };
  if (p2p.on || solo.on) { w.step = WIZ_STEPS; w.setupDone = true; w.crewHere = true; w.crewPick = p2p.on ? (p2p.creator ? 'new' : 'join') : ''; }
  else if (mode === 'server') w.step = 3; // the address is the app's, not typed: after "Back" the one behind an access code leads nowhere
  return w;
}

// The narrow layout (crew.css: up to 900 px the menu lies above the page). The window is dragged freely (nixny,
// 24.12.), so the page is drawn again when it crosses that line: the overview shows fewer rows there.
const NARROW = window.matchMedia('(max-width:900px)');
NARROW.addEventListener('change', () => { if (S.state && S.ap === 'ueb' && !(S.wiz && S.wiz.active)) refresh(); });

function render() {
  const st = S.state;
  // First start: the assistant (design „Einstieg“) until it is done or skipped.
  const setUp = (st.p2p || {}).on || st.logged_in || (st.solo || {}).on;
  // The window was closed in the middle of the assistant and the app went on in the tray: the page comes back
  // without its notes, and the app still waits for the assistant's end (nothing is read, sent or shown before).
  // It showed the overview then, "PoE2 läuft · Verbunden · Overlay läuft", and did nothing (found by the Mac
  // session, 23.12.). So the assistant goes on, at the place the app's state tells.
  if (!S.wiz && st.wizard_open) S.wiz = resumeWizard(st);
  if ((S.wiz && S.wiz.active) || (!st.onboarded && !setUp)) {
    document.getElementById('main').className = 'wrap';
    return wizard(st);
  }
  document.getElementById('main').className = 'wrap';
  const pages = apPages(st);
  if (!pages.some((a) => a[0] === S.ap)) S.ap = 'ueb';
  if (S.ap !== 'crew' && S.crewData) S.crewData.showCode = false; // the join code is shown only while one looks at its page
  // Another page than the one drawn before: heard as in the dashboard (klick.js plays it only right after a press).
  if (S.apShown !== undefined && S.apShown !== S.ap && window.crewKlick) crewKlick.play('wave');
  if (S.apShown !== S.ap && (S.ap === 'crew' || S.ap === 'teil')) S.crewStale = true; // the crew page was opened: its list is fetched again
  if (S.apShown !== S.ap && S.ap === 'med') S.medStale = true; // and so is the media page's
  if (S.apShown !== S.ap) medFold();
  S.apShown = S.ap;
  const p2p = st.p2p || {};
  const crewName = p2p.on ? p2p.crew : st.me && st.me.crew ? st.me.crew.name : '';
  const who = myName(st);
  const up = st.update || {};
  const hasDash = p2p.on || st.logged_in || (st.solo || {}).running;
  const leaf = (id) => { S.ap = id; S.jump = ''; S.ownWant = true; refresh(); };
  const aside = h('aside', { class: 'aside' },
    // The logo shows how much work is in the app (nixny, 25.12.; design §100). In the dashboard it shows the trailer.
    h('div', { class: 'abrand' },
    h('button', { class: 'brand', type: 'button', 'aria-label': t('num.open'), title: t('num.open'), onclick: numbersDialog },
      h('img', { src: 'logo.svg', alt: 'Crew' }), h('span', { class: 'tr', 'aria-hidden': 'true' }, t('num.short'))), h('div', {}, h('span', {}, [crewName ? t('ap.crew_named', { crew: crewName }) : '', who].filter(Boolean).join(' · ')))),
    // Two units (nixny, 23.12.; design §44): the buttons, which do something, and under them the tabs, which lead
    // somewhere. The dashboard is what the player opens most (wish from the Mac test, 21.12.): the one main button
    // of every page, over the whole width; the bug report and the developer's Discord server (talk, ask, meet other
    // players; wish 22.12.) as two small ones under it, the latter with its short name and the sentence as its title.
    h('div', { class: 'aact' },
      hasDash ? dashBtn(t('crew.dashboard'), '', 'pri') : '',
      // The tools right under it, in their violet and quieter than the red (nixny, 30.12.: "als pinker button unter dashboard?
      // der aber die prio vom dashboard nicht wegnimmt").
      h('button', { type: 'button', class: 'btn wkz addon' + (S.ap === 'werk' ? ' on' : ''), 'aria-current': S.ap === 'werk' ? 'page' : null, onclick: () => leaf('werk') }, ic('hammer', 's'), t('ap.tools')),
      h('button', { type: 'button', class: 'btn ter', title: t('ap.bug'), onclick: bugDialog }, ic('kaefer', 's'), t('ap.bug')),
      st.support ? h('button', { type: 'button', class: 'btn ter', title: t('ap.discord_join'), onclick: () => opened(api('POST', '/api/open-support', {})) }, ic('chat', 's'), t('ap.discord_short')) : ''),
    h('nav', { class: 'anav' }, ...pages.filter(([id]) => id !== 'werk').map(([id, icon, key]) => h('button', { class: S.ap === id ? 'on' : null, onclick: () => leaf(id) }, ic(icon), t(key)))),
    h('div', { class: 'aver' }, t('ap.version', { v: st.version }), up.ready || up.available ? [' · ', h('button', { class: 'lnk', onclick: () => { S.ap = 'ein'; refresh(); } }, t('ap.update_waiting'))] : ''));
  const page = { ueb: apOverview, prof: apProfile, crew: apCrew, med: apMedia, ovt: apOverlay, teil: apStream, werk: apTools, ein: apSettings, perf: apPerf }[S.ap](st);
  return [h('div', { class: 'appwin' }, aside, h('section', { class: 'amain' }, h('div', { class: 'ap' }, ...page)))];
}

// The app has one kind of message, the one at the top of the window (nixny, 28.12.: "warum gibt es 2 meldung systeme", "wir
// wollten doch nur die oben haben"; design §149). What only informs goes by itself (msg). What the player has to solve or
// decide stands there until then (standShow): the same shape, no running bar, with the button that leads on. It stands on
// every page but the one where it is solved. Several stand one under the other (nixny, 28.12.: "meldungen können und dürfen
// sich ja stacken"), the most important first, in a place of their own (#bans) under what only informs (#ban).
// X puts one away until the app starts again; how things stand is in the line on the overview anyway. The button puts it
// away as long as the player is on the page it leads to.

// outOf: signed out at the crew's server.
const outOf = (st) => !!st.server && !st.logged_in && !(st.p2p || {}).on && !(st.solo || {}).on && !(st.solo || {}).busy;

// standNotes: all there is to say, the most important first. on: the pages that solve it. close: what X does, if more than
// putting it away.
function standNotes(st) {
  const p2p = st.p2p || {}, solo = st.solo || {}, fault = p2pFault(p2p), out = [];
  if (!st.version || (S.wiz && S.wiz.active)) return out;
  const add = (key, title, text, label, go, more) => out.push({ key, title, text, label, go, kind: 'warn', icon: 'warn', on: [], ...more });
  const page = (id, jump) => () => { S.ap = id; S.jump = jump || ''; refresh(); };
  const toConn = () => {
    S.ap = 'crew'; S.jump = 'crew-conn';
    if (fault === 'meet' && p2p.creator) { S.jump = 'crew-meet'; (S.fold = S.fold || {}).dc = true; }
    if (p2pRefused(p2p) && !p2p.creator) S.jump = 'crew-rejoin';
    refresh();
  };
  if (fault && fault !== 'unreachable') add('fault:' + fault, ...faultText(fault, p2p), faultGo(fault, toConn), { on: tooOld(fault) ? ['crew', 'ein'] : ['crew'] });
  // Only once the app has looked: it finds the log about a second after its start, and the warning flashed up at
  // every start until then (found by the Mac session, 24.12.).
  if (st.log_looked && !st.watcher && !st.log_file) add('log', t('alarm.log'), t('alarm.log_text'), t('ap.set'), page('ein'), { on: ['ein'] });
  // The creator's app is newer than this one: what they change in the crew does not arrive here until the update.
  if (p2p.outdated && !tooOld(fault)) add('outdated', t('alarm.outdated'), t('alarm.outdated_text'), t('alarm.outdated_btn'), toUpdate, { on: ['ein'] });
  if (fault === 'unreachable') add('unreachable', t('crew.problem_unreachable'), t('p2p.not_reachable'), t('crew.to_connection'), toConn, { on: ['crew'] });
  if (!fault && p2p.heard === 'no') add('heard', t('heard.title'), t(p2p.creator ? 'heard.late_creator' : 'heard.late'), t('crew.to_connection'), page('crew'), { on: ['crew'] });
  // Out of the last crew without having left it (the server says why until the player has seen it: removed or deleted by
  // the creator, or the crew ended because nobody played). Without it the page only said "in no crew yet" to someone who
  // was in one yesterday (found by the Mac session, 23.12.). "Verstanden" and X tell the server that it was read.
  const o = (st.me || {}).crew_out;
  // Playing elsewhere meanwhile it is no news, and "Verstanden" does not reach that server.
  if (o && !p2p.on && !solo.on && ['removed', 'deleted', 'inactive'].includes(o.why)) {
    const seen = async () => { await crewApi('POST', '/api/v2/me', { crew_out_seen: true }); refresh(); };
    add('out:' + (o.name || ''), t('crew.out_title', { crew: o.name || '' }), t('crew.out_' + o.why), t('crew.out_ok'), seen, { close: seen });
  }
  // The player's own server does not answer: said as the crew pages say it ("under this address no crew server answers"
  // fits typing an address in); alone with the local server not running, that is the reason (found by the Mac session).
  // A sign-in that ended at Discord is no standing problem: the page said it once (loginEnded), and "not signed in" is on
  // the overview. Nor is a sign-in that ran out: the app has forgotten it by then, and the card there says so.
  if (st.error && !solo.busy && !/^auth\.(cancelled|discord|expired)$/.test(st.error) && !(outOf(st) && st.error === 'auth.required') && !(fault === 'stopped' && ['p2p.start', 'p2p.outdated'].includes(st.error))) {
    add('err:' + st.error, solo.on && !solo.running ? t('solo.stopped') : st.error === 'server.unreachable' ? t('crew.load_server') : errText(st.error), '');
  }
  // A Mac app still where it was unpacked runs from a read-only copy macOS makes (app_copy, macapp_darwin.go): it
  // cannot update itself, and said nothing about it. Most start it exactly so (found by the Mac session, 26.12.).
  // One press moves it there and starts it anew (nixny, 26.12.: "beides, knopf direkt in test.6 mit rein"); the way
  // by hand is named only when that did not work, in the error's text.
  const move = async () => {
    msg(t('ap.n_copy_busy'), 'busy');
    const r = await api('POST', '/api/app-move', {});
    if (r.error) msg(errText(r.error), true);
  };
  if (st.app_copy) add('copy', t('ap.n_copy'), t('ap.n_copy_text'), t('ap.n_copy_btn'), move);
  // Dragged from the disk image into "Downloads" or onto the desktop it works there (app_loose names the folder), but
  // who tidies up that folder deletes the app with it. nixny expected a word there (26.12.: "ich bekomme keine
  // meldung das ich es unter downloads gestartet habe"). The same button.
  else if (st.app_loose) add('loose', t('ap.n_loose_' + (st.app_loose === 'desktop' ? 'desktop' : 'downloads')), t('ap.n_loose_text'), t('ap.n_copy_btn'), move, { icon: 'haus' });
  if (st.platform === 'windows' && !st.webview2) {
    add('webview2', t('webview2.none'), t('webview2.none_text'), t('webview2.get'), async () => {
      const r = await api('POST', '/api/webview2/install', {});
      msg(r.error ? errText(r.error) : t('webview2.started'), !!r.error);
    });
  }
  // Nobody plays here yet, though the game log names characters: none is added by itself (nixny, 23.12.), they wait in the
  // profile. Without a log, or with none in it, there is nothing to press: the log has its message, and the first
  // level-up brings its own (nixny, 28.12.: "der text ist veraltet").
  const seen = st.last_char && (st.char_seen || []).includes((st.last_char.name || '').toLowerCase()); // put away as "found": no second message for it
  if (S.bannerMe && !(S.bannerMe.characters || []).length && st.log_file && st.last_char && !seen && !st.watcher && !unknownMe(st) && !newChars(st).length && apPages(st).some(([id]) => id === 'prof')) {
    add('nochar', t('ap.nochar'), t('ap.nochar_text'), t('ap.nochar_btn'), page('prof', 'prof-found'), { icon: 'schwerter', on: ['prof'] });
  }
  // After an update: stays until the player confirms it (decision B), at the top like every message (nixny, 28.12.).
  const done = (st.update || {}).just_updated;
  if (done) {
    const seen = async () => { await api('POST', '/api/update/seen', {}); refresh(); };
    add('updated:' + done, t('update.done_title', { v: done }), t('update.done_text'), t('update.done_ok'), seen, { kind: 'neu', icon: 'check', close: seen });
  }
  // Windows: the downloaded file has set itself up (install.go) and is of no more use.
  if (st.installed_from) {
    const seen = async () => { await api('POST', '/api/install/seen', {}); refresh(); };
    add('installed', t('install.done_title'), t('install.done_text', { file: st.installed_from.split(/[\\/]/).pop() }), t('update.done_ok'), seen, { kind: 'neu', icon: 'check', close: seen });
  }
  // A new character is only suggested (nixny, 23.12.: "diese meldung bleibt in der app oben bis diese eigenhändig
  // weggeklickt wurde und dann kommt diese meldung nicht mehr wieder für diesen cha"), several share one message. It is a
  // hint and no warning: blue, and last. The app keeps the names of those the player put away. The button leads to the
  // finds in the profile, where another one adds it.
  const f = newChars(st), c = f[0];
  if (f.length) {
    add('chars:' + f.map((x) => x.name).join(','), f.length === 1 ? t('char.new_title', { name: c.name }) : t('char.new_many', { n: f.length }),
      f.length === 1 ? [c.class, t('char.new_text')].filter(Boolean).join(' · ') : f.slice(0, 3).map((x) => x.name).join(', ') + (f.length > 3 ? ' +' + (f.length - 3) : '') + ' · ' + t('char.new_many_text'),
      t('char.new_open'), page('prof', 'prof-found'), { kind: 'neu', icon: f.length === 1 ? clsIcon(c.class) : 'schwerter', on: ['prof'],
        close: async () => { for (const x of f) await api('POST', '/api/chars/seen', { name: x.name }); refresh(); } });
  }
  return out;
}

// standNow: those that are to be seen on this page. S.standOff: put away for good (true), or as long as the player is on the
// page the button led to (its name).
function standNow(st) {
  const off = S.standOff = S.standOff || {};
  const all = standNotes(st), again = (st.solo || {}).busy; // solo is tried once more: its error is only away for that moment
  for (const k of Object.keys(off)) if ((off[k] !== true && off[k] !== S.ap) || (!all.some((n) => n.key === k) && !(again && k.startsWith('err:')))) delete off[k]; // solved: the next time it is news again
  return all.filter((n) => !off[n.key] && !n.on.includes(S.ap));
}

// standRoom moves the page down by the height of the messages that stay, so that they cover nothing (#main.steht, --bh):
// those that stand, and the orange one while the log is read (it lay over the tabs of the media page; found by the
// Windows session, 28.12.). What only informs for a moment pushes them down and covers what is under them meanwhile.
function standRoom(px) {
  const main = document.getElementById('main'), was = S.room || 0, ap = main.querySelector('.ap');
  main.classList.toggle('steht', px > 0);
  if (px) main.style.setProperty('--bh', px + 'px'); // data: how high it is (allowed exception)
  S.room = px;
  if (was === px || !ap || S.jump || matchMedia('(prefers-reduced-motion:reduce)').matches) return; // S.jump: showPart scrolls right after this
  ap.animate([{ paddingTop: (was ? was + 8 : 0) + 'px' }, {}], { duration: 260, easing: 'ease-out' }); // it glides, it does not jump
}

// standShow puts them into their place, as many as the window has room for; the last one says how many more there are.
function standShow() {
  const ban = document.getElementById('ban'), box = document.getElementById('bans'), main = document.getElementById('main');
  if (!ban || !box || !main || !S.state) return;
  const all = standNow(S.state), max = innerHeight < 600 ? 2 : 3, list = all.slice(0, max), more = all.length - list.length;
  const sig = (n, i) => [n.key, n.title, n.text, n.label, i === max - 1 ? more : 0, S.lang].join('|');
  const old = [...box.children];
  const cards = list.map((n, i) => {
    const s = sig(n, i), was = old.find((x) => x.dataset.sig === s);
    if (was) return was; // it stays as it is: no new animation, and the focus on its button is kept
    const away = (how) => { S.standOff[n.key] = how; standShow(); };
    return h('div', { class: 'ban on', 'data-kind': n.kind, 'data-sig': s }, h('span', { class: 'mk' }, ic(n.icon)), h('div', {}, h('b', {}, n.title), n.text ? h('span', {}, n.text) : ''),
      n.label ? h('button', { type: 'button', class: 'btn ter', onclick: () => { const at = S.ap; n.go(); if (S.ap !== at) away(S.ap); } }, n.label) : '',
      i === max - 1 && more ? h('small', { class: 'vn' }, t('ui.more', { n: more })) : '',
      h('button', { type: 'button', class: 'close', 'aria-label': t('ui.close'), onclick: () => { if (n.close) n.close(); away(true); } }, ic('x')));
  });
  if (cards.length !== old.length || cards.some((c, i) => c !== old[i])) box.replaceChildren(...cards);
  const top = ban.classList.contains('on') ? ban.offsetHeight + 8 : 0;
  box.style.setProperty('--ab', top + 'px'); // data: how high the message above is (allowed exception)
  const stays = ban.dataset.kind === 'log' ? top : 0;
  standRoom(cards.length ? stays + box.offsetHeight : Math.max(0, stays - 8));
}

// newChars: the characters the game log found that are not in the profile yet (the server's or the crew's list of
// suggestions, never the app's own reading of the log, which also holds old names and those of fellow players), and
// whose notice the player has not closed.
function newChars(st) {
  // Signed in to a server but in no crew, the profile page does not exist (apPages): the notice's button led
  // nowhere (found by the Mac session, 23.12.). Nothing counts there anyway; the notice comes with the crew.
  if (st.watcher || !apPages(st).some(([id]) => id === 'prof')) return [];
  const seen = new Set((st.char_seen || []).map((x) => x.toLowerCase()));
  const found = ((st.p2p || {}).on ? st.p2p : st.me || {}).suggested || []; // without a server there is no st.me
  return found.filter((c) => c.name && !seen.has(c.name.toLowerCase()));
}

// bannerMe is the player's crew profile for the banner, fetched in the background at most once a minute (none
// without a crew).
function bannerMe(st) {
  const crew = (st.p2p || {}).on || (st.solo || {}).running || st.logged_in;
  if (!crew) return null;
  // By the same rule as the numbers below (ownStats): every question here wakes the app, and with one a minute the open
  // overview never let it rest.
  if (!S.bannerAt || (Date.now() - S.bannerAt > 60000 && (liveNow(st) || S.ownWant))) {
    const own = S.owner;
    S.bannerAt = Date.now();
    const words = (c) => fetch('lang/titles/' + c + '.json').then((r) => (r.ok ? r.json() : {})).catch(() => ({}));
    Promise.all([crewApi('GET', '/api/v2/me'), S.bannerCat ? null : crewApi('GET', '/api/v2/titles'), words('en'), S.lang === 'en' ? {} : words(S.lang)]).then(([r, cat, en, tw]) => {
      if (cat && cat.ok) S.bannerCat = Object.fromEntries((cat.data.titles || []).map((x) => [x.id, x]));
      S.bannerWords = { ...en, ...tw };
      if (r.ok && S.owner === own) { S.bannerMe = r.data; if (S.ap === 'ueb') refresh(true); }
    });
  }
  return S.bannerMe || null;
}
const fmtHM = (secs) => { const m = Math.round(secs / 60); return Math.floor(m / 60) + ':' + String(m % 60).padStart(2, '0') + ' h'; };
function placeName(rank) {
  return rank >= 1000 ? t('place.endgame') : rank > 200 ? t('place.cruel', { n: rank - 200 }) : rank > 100 ? t('place.interlude', { n: rank - 100 }) : rank ? t('place.act', { n: rank }) : '';
}

// clsIcon is the sign of a character's class. The game log names the ascendancy once a character has one, so each
// ascendancy leads to its base class (names of 1.0, 23.12.2026); an unknown one gets the helmet.
const CLS = { warrior: 'Titan|Warbringer|Smith of Kitava', ranger: 'Deadeye|Pathfinder', huntress: 'Amazon|Ritualist|Spirit Walker',
  witch: 'Infernalist|Blood Mage|Lich|Abyssal Lich', sorceress: 'Stormweaver|Chronomancer|Disciple of Varashta',
  mercenary: 'Witchhunter|Gemling Legionnaire|Tactician', monk: 'Invoker|Acolyte of Chayula|Martial Artist', druid: 'Shaman|Oracle',
  duelist: 'Master at Arms|Knight', shadow: 'Assassin|Infiltrator', marauder: '', templar: '' };
const CLS_OF = Object.fromEntries(Object.entries(CLS).flatMap(([k, v]) => [k, ...v.toLowerCase().split('|')].filter(Boolean).map((n) => [n, k])));
const clsIcon = (cls) => 'kl-' + (CLS_OF[(cls || '').toLowerCase()] || 'held');

// liveNow: the app is awake anyway, for the game or the overlay started by hand (live.go).
const liveNow = (st) => st.game.running || !st.game.known || (st.overlay && (st.any_time || st.watcher));

// ownStats is the crew's statistics for the player's own numbers and places, fetched in the background at most once a
// minute, like bannerMe (none without a crew).
// They belong to one way to play, one account and one crew (key): when any of these changes (leaving the crew,
// another account, another crew) the old numbers go at once, and so they do when the crew's API says no (4xx).
// A network error leaves them: they are still the player's. (Found by the Mac session: after leaving the crew the
// start page kept "your place among 8 players" next to "you play alone".)
function ownStats(st) {
  const p2p = st.p2p || {}, me = st.me || {};
  const key = p2p.on ? 'p2p|' + (p2p.crew || '') + '|' + (p2p.me || '') : (st.solo || {}).running ? 'solo' : st.logged_in && me.crew ? 'server|' + (me.name || '') + '|' + (me.crew.name || '') : '';
  if (key !== S.ownKey) { S.ownKey = key; S.ownStats = null; S.ownAt = 0; }
  if (!key) return null;
  // Asked when the page is shown (opened, come back to, gone to), and every minute only while the game runs or the
  // overlay was started by hand: an open window alone must not keep the app connected (it rests until the game
  // starts, and every question here wakes it for two minutes).
  if (!S.ownAt || (Date.now() - S.ownAt > 60000 && (liveNow(st) || S.ownWant))) {
    S.ownAt = Date.now();
    S.ownWant = false;
    crewApi('GET', '/api/v2/crew/stats').then((r) => {
      if (S.ownKey !== key) return; // an answer for what the player has left meanwhile
      const had = S.ownStats;
      if (r.ok) S.ownStats = r.data; else if (r.status >= 400 && r.status < 500) S.ownStats = null;
      if (S.ownStats !== had && S.ap === 'ueb') refresh(true);
    });
  }
  return S.ownStats || null;
}
const OWN_MAPS = 25; // as RATED_MAPS in the dashboard
// Rounded first, then split: an average of 239.5 s read "3:60" (found by the Mac session in the dashboard, 24.12.).
const fmtMS = (secs) => { const s = Math.round(secs || 0); return Math.floor(s / 60) + ':' + String(s % 60).padStart(2, '0'); };
const agoShort = (unix) => {
  const s = Math.max(0, Date.now() / 1000 - unix);
  return s < 3600 ? t('ap.t_min', { n: Math.max(1, Math.floor(s / 60)) }) : s < 86400 ? t('ap.t_h', { n: Math.floor(s / 3600) }) : t('ap.t_d', { n: Math.floor(s / 86400) });
};

// ownPlaces is the player's place in the crew's lists, by the rules of the profile (profileData in the dashboard):
// 1 + how many are better, ties share the place, who never played counts nowhere. Best place first.
function ownPlaces(d, id) {
  const lv = {}, camp = {}, fast = {};
  for (const c of d.characters || []) {
    lv[c.account] = Math.max(lv[c.account] || 0, c.level || 0);
    for (const [k, n] of Object.entries(c.deaths_by || {})) if (k[0] === 'a' || k[0] === 'c') camp[c.account] = (camp[c.account] || 0) + n;
  }
  // Each player's fastest map as [map, secs], by the rule of the dashboard (stats.js, fastestMap): their own best times and
  // the crew's they hold (by is a name); of equally fast ones the first by name, so the same one is named everywhere.
  for (const p of d.players || []) {
    fast[p.account] = [...Object.entries(p.map_best_mine || {}), ...(d.map_best || []).filter((b) => b.by === p.name).map((b) => [b.map, b.secs])]
      .sort((a, b) => a[1] - b[1] || (a[0] < b[0] ? -1 : 1))[0];
  }
  const all = (d.players || []).filter((p) => p.has_played !== false), me = all.find((p) => p.account === id);
  if (!me || all.length < 2) return { n: all.length, rows: [], fast: fast[id] };
  const m = (p) => p.maps || {}, done = (p) => p.camp && p.camp.done && lv[p.account];
  const share = (p) => ((m(p).total || 0) >= OWN_MAPS ? Math.round((m(p).clean_runs || 0) / m(p).total * 1000) / 1000 + 1 : 0); // +1: 0 is a value too
  const rows = [
    ['level', 'ap.pl_level', (p) => lv[p.account] || 0, true, (v) => t('ap.v_level', { n: v })],
    ['akt', 'ap.pl_camp', (p) => p.rank || 0, true, (v) => placeName(v)],
    ['map', 'ap.pl_maps', (p) => m(p).total || 0, true, (v) => t(v === 1 ? 'ap.v_map' : 'ap.v_maps', { n: v })],
    ['schild', 'ap.pl_clean', share, true, (v) => t('ap.v_clean', { n: Math.round((v - 1) * 100) })],
    ['tod', 'ap.pl_fewest', (p) => (done(p) ? (camp[p.account] || 0) / lv[p.account] + 1 : 0), false, () => t('ap.v_camp', { n: camp[id] || 0 })],
    ['zeit', 'ap.pl_fast', (p) => (fast[p.account] || [])[1] || 0, false, (v) => fmtMS(v) + ' · ' + fast[id][0]],
  ].map(([icon, key, val, more, say]) => {
    const v = val(me);
    if (!v) return null;
    const vals = all.map(val).filter(Boolean), tie = vals.filter((x) => x === v).length;
    if (tie > 1 && tie === vals.length) return null; // everyone has the same: no place to show
    return { icon, key, sub: say(v), tie, n: 1 + vals.filter((x) => (more ? x > v : x < v)).length };
  }).filter(Boolean);
  return { n: all.length, rows: rows.sort((a, b) => a.n - b.n || a.tie - b.tie), fast: fast[id] }; // a place of one's own before a shared one
}

// showPart scrolls to a part of the page. With the network guide on it, the guide's buttons have to be in the picture:
// in the narrow window the part's start left "Tailscale öffnen" below the edge, and one saw the list and the picture
// but not what to press (found by the Mac session). So the end of the guide's card is brought into view instead.
function showPart(id) {
  const at = document.getElementById(id);
  // A build is shown with its whole character: scrolled to the build alone, the name was above the edge and one saw
  // only the next character's (found by the Windows session, 30.12.).
  const el = (at && id.startsWith('bau-') && at.closest('.chr')) || at;
  // The messages that stand lie over the page's top edge ("Crew ist jetzt installiert" over "Build-Datei wählen").
  if (el) {
    const main = document.getElementById('main'), over = S.room ? document.getElementById('bans').getBoundingClientRect().bottom - Math.max(0, (main.querySelector('.amain') || main).getBoundingClientRect().top) : 0;
    el.style.scrollMarginTop = Math.max(12, Math.round(over) + 12) + 'px';
  }
  const foot = id === 'crew-conn' ? [...document.querySelectorAll('.guide .gfoot')].find((x) => !x.closest('details:not([open])')) : null; // folded away it cannot be scrolled to
  if (foot) foot.scrollIntoView({ block: 'end' });
  // The field for a new code stands right under its warning, the members under the crew's state: the page moves only
  // as far as it must, so both are seen.
  else if (el) el.scrollIntoView({ block: id === 'crew-rejoin' || id === 'fold-members' ? 'nearest' : 'start' });
}

// stillIn: the players of a crew without a server who are in it now. Who left or was removed stays in the list,
// since their numbers keep counting, marked as removed (the infrastructure session, 23.12.).
const stillIn = (p) => (p.players || []).filter((x) => !x.removed);

// p2pFault names what is wrong with the connection of a crew without a server, the worst first; '' when nothing is.
// The crew's network counts as missing only while nobody can reach this app or the creator is still alone: a crew
// that runs on its members' own Tailscale has an address and members and lacks nothing (asked by the design,
// 23.12.: "erreicht dich niemand" would be wrong there). Alone with an own address it still counts, for friends
// outside that Tailscale cannot join (the case nixny hit: "sollte eine riesen warnung geben").
// An app that meets the crew over Discord only (meet_only) has no address and no network to set up, by design: what
// can be wrong there is that the crew moved on without this player (the app says "refused" then) or that the webhook
// is gone ('meet'). Discord not answering for a while is no fault, the app keeps trying.
function p2pFault(p) {
  if (!p.on) return '';
  if (!p.running) return 'stopped';
  const refused = p2pRefused(p);
  if (p.meet_only) return refused ? 'refused' : p.meet_error === 'p2p.meet_gone' ? 'meet' : '';
  if (p.creator && !p.builtin_tailscale && (!p.addr || stillIn(p).length <= 1)) return 'setup';
  if (!p.addr) return 'unreachable';
  return refused ? 'refused' : '';
}

// p2pRefused: everybody this app asks turns it away, so the creator has most likely removed this player.
const p2pRefused = (p) => p.tried > 0 && p.refused === p.tried;

// tooOld: the crew does not start because a newer version of the app was here before. Only the update helps, so the big
// warning says that and leads there, and the reason needs no row of its own (design §89).
const tooOld = (fault) => fault === 'stopped' && (S.state || {}).error === 'p2p.outdated';
const toUpdate = () => { S.ap = 'ein'; S.jump = 'set-upd'; refresh(); };
// faultGo is what the big warning's button does. Stopped means that the app could not open its own crew files when it
// started (resumeP2P): nothing under "Connection" helps then, so it leads to the report with the app's log (design §93).
const faultGo = (fault, other) => (tooOld(fault) ? toUpdate : fault === 'stopped' ? () => bugDialog() : other);

// faultText: heading, text and button of the big warning for a fault. Who created the crew is told what to do, not
// what "the creator" has to do.
function faultText(fault, p) {
  if (tooOld(fault)) return [t('alarm.outdated_stop'), t('alarm.outdated_stop_text'), t('alarm.outdated_btn')];
  if (fault === 'stopped') return [t('alarm.stopped'), t('alarm.stopped_text'), t('bug.title')];
  const own = fault === 'meet' && p.creator;
  // The crew's network is missing, but the crew also meets over Discord: then nobody is cut off, news only comes late
  // (found by the Mac session, 23.12.: "Solange erreicht dich niemand" was not true there).
  const text = fault === 'setup' && p.meet ? 'alarm.setup_meet' : 'alarm.' + fault + (own ? '_own' : '_text');
  // Removed from the crew: a new invitation code is the way back, and a member has the field for it on the crew page.
  return [t('alarm.' + fault), t(text), fault === 'refused' ? (p.creator ? '' : t('alarm.refused_btn')) : t(own ? 'alarm.meet_btn' : fault === 'setup' ? 'alarm.setup_btn' : 'crew.to_connection')];
}

// alarm is the design's big warning (§49), in the setup and its guides: what a choice would mean.
function alarm(title, text, label, go) {
  return h('section', { class: 'alarm' }, h('span', { class: 'mk' }, ic('warn')), h('div', {}, h('h2', {}, title), h('p', {}, text)), label ? h('button', { class: 'btn', onclick: go }, label) : '');
}

// note is a row with a button inside a question (uninstalling).
const note = (title, text, action) => h('div', { class: 'modrow warn' }, h('span', { class: 'mk f' }, ic('warn')), h('div', {}, h('b', {}, title), text ? h('span', {}, text) : ''), h('span', {}), action || '');

// prob is something wrong, said where it is solved: a row like every other in its card, in gold (nixny, 28.12.: one kind of
// message only, the one at the top; standShow). The page it stands on does not get the message as well.
const prob = (title, text, action) => h('div', { class: 'setrow probl' }, h('div', {}, h('b', {}, ic('warn', 's'), title), text ? h('small', {}, text) : ''), action || '');

// heardProb: this app reaches the others, but nobody ever reached it (p2p.heard "no", p2pheard.go; design §99). One can
// play on, only the others' news comes late. It goes once somebody got through. A crew over Discord only and the built-in
// Tailscale never have it. The button opens Windows' list of the apps its firewall lets through (/api/open-firewall,
// firewall_windows.go); the app changes nothing there itself. Other systems have no such place to open: their text names
// the way.
const heardProb = (p) => prob(t('heard.title'), t(p.creator ? 'heard.late_creator' : 'heard.late') + ' ' + t('heard.fix'),
  (S.state || {}).platform === 'windows' ? h('button', { class: 'btn ter', onclick: async () => {
    const r = await opened(api('POST', '/api/open-firewall', {})); // Windows needs a moment to show it
    if (r.error) msg(t('heard.failed'), true);
  } }, t('heard.firewall')) : '');

// A page whose data did not come says so itself, and keeps saying it (design §93). Until 24.12. "saving did not work" came
// up at every redraw, over grey bars that never ended (found by the Mac session). lost notes what is missing: the crew's
// list ('crew'), the media ('med') or the profile ('prof').
const LOST_ON = { crew: ['crew', 'teil'], med: ['med'], prof: ['prof'] };
const lostKey = (st) => [crewMode(st), (st.p2p || {}).running, (st.solo || {}).running, st.logged_in, st.error].join('|');
function lost(what, r) {
  S.lost = { ...S.lost, [what]: { key: lostKey(S.state || {}), at: Date.now(), code: (r.data || {}).error || '' } };
  if (LOST_ON[what].includes(S.ap)) refresh(true);
}

// waiting stands where the data will be: the skeleton while it loads, else why there is none. It is fetched again at the
// button, when the app's state says something changed, and at a redraw half a minute later; no timer.
function waiting(st, what, busy, load) {
  const f = (S.lost || {})[what], same = f && f.key === lostKey(st);
  if (!busy && (!same || Date.now() - f.at > 30000)) load(st);
  const p2p = st.p2p || {}, solo = st.solo || {}, fault = p2pFault(p2p);
  if (!same) return [skel()];
  const card = (...x) => [h('section', { class: 'card' }, prob(...x))];
  if (fault === 'stopped') { const f = faultText(fault, p2p); return card(f[0], f[1], h('button', { class: 'btn ter', onclick: faultGo(fault) }, f[2])); }
  const k = 'err.' + f.code, why = solo.on && !solo.running ? 'solo.stopped' : f.code === 'server.unreachable' ? 'crew.load_server' : S.dict[k] || S.fallback[k] ? k : '';
  return card(t('crew.load_failed'), why ? t(why) : '', h('button', { class: 'btn ter', onclick: () => { delete S.lost[what]; refresh(); } }, t('crew.load_again')));
}

// myName: what the player is called in the profile of the place they play at; the name from the app's own Discord sign-in
// where there is none yet. The other way round a name typed into the profile never showed in the app.
const myName = (st) => ((st.p2p || {}).on ? (st.p2p.profile || {}).name || st.p2p_name : (st.me || {}).name) || (st.discord || {}).name || '';

// unknownMe: signed in to a crew server, but the app has no profile of the player: the server has not answered since
// the app started and nothing was kept from last time. (With a crew without a server, or alone, the app knows.)
const unknownMe = (st) => !!st.logged_in && !st.me && !(st.p2p || {}).on && !(st.solo || {}).on;

// apOverview is the start page (design §46): the player's own character, does everything run, the overlay's button.
function apOverview(st) {
  const out = [];
  const p2p = st.p2p || {}, solo = st.solo || {}, disc = st.discord || {};
  // Who: picture in the level tier's frame, name in the worn title's colour, the title, the character with its class sign.
  // The character of the last level-up, if it is one of the player's own; else the main character from the profile.
  // The log also names fellow players, and a character that was only found is not the player's yet: the head showed
  // it with level and class while the notice above still asked whose it is (found by the Mac session, 23.12.).
  // st.p2p_name: a crew without a server that does not start (the app is too old for it) has no profile to read the
  // name from; the head said "Hallo" with an empty picture (found by the Mac session, 24.12.).
  const name = myName(st);
  const bm = bannerMe(st), own = ((bm || {}).characters || []).filter((c) => !c.hidden);
  const last = st.last_char;
  const lastProf = last && ((bm || {}).characters || []).find((c) => (c.name || '').toLowerCase() === (last.name || '').toLowerCase());
  let ch = lastProf ? last : null;
  // The profile can know a higher level than this computer saw: played on another one, or read from another log file
  // (found by the Windows session, 28.12.: level 2 at the picture of a character of level 41).
  if (ch && (lastProf.level || 0) > (last.level || 0)) ch = { ...last, level: lastProf.level, class: lastProf.class || last.class };
  if (!ch) {
    const main = own.find((c) => c.main) || own[0];
    if (main) ch = { name: main.name, class: main.class || '', level: main.level || 0 };
  }
  const tier = lvTier(ch ? ch.level : 0);
  const pic = bm && bm.own_avatar && bm.avatar ? crewPic(bm.avatar, name) : disc.pic ? picImg(disc.pic) : bm && bm.avatar ? crewPic(bm.avatar, name) : initialsAv(name);
  const same = (c) => ch && (c.name || '').toLowerCase() === ch.name.toLowerCase();
  const prof = ch && bm ? (bm.characters || []).find(same) : null;
  const wt = bm && bm.title && S.bannerCat ? S.bannerCat[bm.title] : null;
  const ww = S.bannerWords || {};
  const build = (c) => (c && /^https:\/\//.test(c.build_url || '') ? h('a', { class: 'lnk', href: c.build_url, target: '_blank', rel: 'noopener noreferrer' }, t('ap.build')) : '');
  const link = build(prof);
  // What the app does not know it does not claim (design, 24.12.): signed in to a server that has not answered since
  // the app started, and no kept profile either. Then there is no head, no "you play alone" and no "your character is
  // missing"; the note above says that the server does not answer.
  const blind = unknownMe(st);
  if (!blind) out.push(h('div', { class: 'banner gross', 'data-lf': String(tier) },
    h('div', { class: 'frame lf' + tier }, pic, ch && ch.level ? h('span', { class: 'lv' }, String(ch.level)) : ''),
    h('div', { class: 'nm' }, h('h1', { class: 'rt r-' + (wt ? wt.rarity : 'G') }, name || t('ap.hello')),
      wt ? h('div', { class: 'tt r-' + wt.rarity }, ic('titel'), h('span', { class: 'rt r-' + wt.rarity }, (ww['titles.quote'] || '“{t}”').replace('{t}', ww['title.' + wt.id] || wt.v1 || wt.id))) : '',
      h('div', { class: 'meta' }, h('span', {}, ch ? [ch.name, ch.class, bm && bm.rank ? placeName(bm.rank) : ''].filter(Boolean).join(' · ') : t(st.watcher ? 'ap.watching' : 'ap.none')), link)),
    ch ? h('span', { class: 'kz', title: ch.class || null }, ic(clsIcon(ch.class))) : ''));

  // How things stand, in one line: the game, the connection, the overlay. The overlay without the game is the one
  // thing to press here; while the game runs it is there anyway, so there is nothing to press. Without a crew there
  // are no cards to show without the game, so no button either.
  const inCrew = p2p.on || !!(st.logged_in && st.me && st.me.crew);
  const seg = (cls, text, title) => h('span', { class: 'sg' + (cls ? ' ' + cls : ''), title: title || null }, h('b', {}, text));
  const line = [st.watcher ? seg('', t('ap.s_watch')) : seg(st.game.running ? 'ok' : '', t(!st.game.known ? 'ap.s_unknown' : st.game.running ? 'ap.s_game' : 'ap.s_nogame'))];
  // At rest (the app connects only for the game, the overlay started by hand, or when the dashboard or a page here
  // asks for the crew) the line says so; that is how it should be, so it is not shown as a fault.
  const rest = () => seg('', t('ap.s_rest'), t('ap.rest_hint'));
  // A crew without a server stands or falls with its connection. What is wrong with it (the same list as on the
  // crew page, p2pOverview) is never "connected" here: the line names it in gold, and a notice at the top leads to
  // where it is solved (nixny, 23.12.: the crew's network was not set up and the page said "Verbunden").
  const fault = p2pFault(p2p);
  if (p2p.on) {
    // Nobody else there is not a fault: only a connection that is not up is shown in gold.
    if (fault) line.push(seg('w', t(fault === 'setup' ? 'ap.s_setup' : 'crew.problem_' + fault)));
    else if (p2p.running && p2p.resting && st.resting) line.push(rest());
    // One way only (the message says it, standNotes): green would say that all is well (found by the 2.0 session, 25.12.).
    else line.push(p2p.running && !p2p.resting ? seg(p2p.heard === 'no' ? 'w' : 'ok', t(p2p.heard === 'no' ? 'heard.conn' : 'ap.s_conn'), p2p.meet_only ? t('meet.via') : p2p.tried > 0 ? t('ap.conn_peers', { n: p2p.reached, of: p2p.tried }) : t('ap.conn_alone')) : seg('w', t('ap.s_wait')));
  } else if (!solo.on && (st.logged_in || st.server)) {
    const ok = st.logged_in && !st.error && !!st.last_beat;
    if (st.logged_in && st.resting && !st.error) line.push(rest());
    else line.push(seg(ok ? 'ok' : 'w', t(!st.logged_in ? 'ap.s_login' : ok ? 'ap.s_conn' : 'ap.conn_none'), st.server || ''));
  }
  if (st.overlay) {
    const free = (on) => () => setSetting({ overlay_any_time: on });
    if (st.watcher || st.game.running || !st.game.known) line.push(seg('ok', t('ap.o_on')));
    else if (st.any_time) line.push(h('span', { class: 'sg akt ok' }, h('b', {}, t('ap.o_on')), h('button', { class: 'btn ter', 'data-klick': 'back', onclick: free(false) }, t('ap.free_stop'))));
    else if (inCrew) line.push(h('span', { class: 'sg akt' }, h('button', { class: 'btn sec', title: t('ap.free_off'), onclick: free(true) }, ic('play', 's'), t('ap.o_start'))));
  }
  out.push(h('div', { class: 'stand' }, ...line));

  // Up to four numbers; what there is nothing of yet is left out.
  const d = ownStats(st), me = d && bm ? (d.players || []).find((p) => p.account === bm.id) : null;
  const num = (icon, label, value, unit, sub) => h('div', {}, h('span', {}, ic(icon, 's'), label), h('b', {}, value, unit ? h('small', {}, unit) : ''), sub ? h('em', { title: sub }, sub) : '');
  const nums = [];
  if (prof) {
    // All characters together, as the maps beside them and by the rules of the profile in the dashboard (stats.js: played,
    // allDeaths). Time per level only makes sense for one.
    const all = (val) => own.reduce((n, c) => n + (val(c) || 0), 0), part = (me || {}).deaths_part || {};
    const played = me && me.play_secs ? me.play_secs + (me.afk_secs || 0) : all((c) => c.played);
    const deaths = Math.max(all((c) => c.deaths), (part.campaign || 0) + (part.endgame || 0)), end = part.endgame || all((c) => (c.deaths_by || {}).maps);
    const per = played / prof.level, sub = own.length > 1 ? t('ap.f_chars', { n: own.length })
      : prof.level > 1 ? t('ap.f_per_level', { time: per < 3600 ? Math.round(per / 60) + ' min' : fmtHM(per) }) : '';
    if (played) nums.push(played >= 3600 ? num('zeit', t('ap.f_played'), String(Math.floor(played / 3600)), 'h', sub) : num('zeit', t('ap.f_played'), String(Math.floor(played / 60)), 'min'));
    nums.push(num('tod', t('ap.f_deaths'), String(deaths), '', !deaths ? t('ap.f_none') : end ? t('ap.f_end', { n: end }) : (bm.rank || 0) >= 1000 ? t('ap.f_camp') : ''));
  }
  const pl = d && bm ? ownPlaces(d, bm.id) : { n: 0, rows: [] };
  const maps = (me || {}).maps || {}, best = pl.fast; // the same map as in the place below
  if (maps.total) nums.push(num('map', t('ap.f_maps'), String(maps.total), '', t('ap.f_clean', { n: maps.clean_runs || 0 })));
  if (best) nums.push(num('blitz', t('ap.f_fast'), fmtMS(best[1]), 'min', best[0]));
  else if (me && me.last_death && prof) nums.push(num('grab', t('ap.f_last'), agoShort(me.last_death.ts), '', me.last_death.area));
  // The player's best places in the crew, and the other characters. Few rows, so the page fits.
  // Three in the narrow window (its menu lies above the page) and when a notice takes the room, so nothing scrolls.
  const narrow = NARROW.matches, notice = standNow(st).length > 0, rows = narrow || notice ? 3 : 4;
  // The places alone (no other characters) have the card's whole width but not more height. In the narrow window they
  // stand in two columns: four are two rows, and with a notice above only one row fits, so two (three would need the
  // second row all the same; measured by the Mac session). Six where there is room, four with a notice.
  const alone = narrow ? (notice ? 2 : 4) : notice ? 4 : 6;
  const card = (icon, title, ...kids) => h('section', { class: 'card' }, h('p', { class: 'ch' }, ic(icon, 's'), title), ...kids);
  const others = own.filter((c) => !same(c)).sort((a, b) => (b.level || 0) - (a.level || 0));
  const cards = [];
  if (pl.rows.length) {
    cards.push(card('pokal', t('ap.places', { n: pl.n }), ...pl.rows.slice(0, others.length ? rows : alone).map((r) => h('div', { class: 'wr' + (r.n === 1 ? ' eins' : '') }, h('span', { class: 'mk' }, ic(r.icon)),
      h('div', {}, h('b', {}, t(r.key)), h('small', {}, r.sub)), h('em', {}, r.n === 1 ? ic('krone', 's') : '', r.n + '.')))));
  }
  if (others.length) {
    cards.push(card('schwerter', t('ap.others'), ...others.slice(0, rows).map((c) => { const b = build(c); return h('div', { class: 'wr' }, h('span', { class: 'mk' }, ic(clsIcon(c.class))),
      h('div', {}, h('b', {}, c.name), h('small', {}, c.class || '', c.class && b ? ' · ' : '', b)), c.level ? h('em', {}, h('small', {}, t('ap.lv')), String(c.level)) : ''); }),
      others.length > rows ? h('div', { class: 'mehr' }, h('button', { class: 'lnk', onclick: () => { S.ap = 'prof'; refresh(); } }, t('ap.others_all', { n: others.length }))) : ''));
  }
  if (nums.length) out.push(h('div', { class: 'zahlen' }, ...nums));
  if (cards.length) out.push(h('div', { class: 'duo' }, ...cards));
  // Instead of empty cards: what would stand here, and the way there.
  const invite = (icon, key, page) => h('section', { class: 'card einl' }, h('span', { class: 'mk' }, ic(icon)), h('div', {}, h('b', {}, t(key)), h('span', {}, t(key + '_text'))),
    h('button', { class: 'btn sec', onclick: () => { S.ap = page; refresh(); } }, t(key + '_btn')));
  if (blind) return out;
  // Signed out at the crew's server: neither "you watch the crew" nor "you play alone" is true then. What is missing
  // is the sign-in, so it stands here, with its button.
  if (outOf(st)) {
    out.push(h('section', { class: 'card einl' }, h('span', { class: 'mk' }, ic('spieler')),
      h('div', {}, h('b', {}, t('ap.login')), h('span', {}, t(st.logging_in ? 'login.waiting' : 'ap.login_text'))), loginBtn(st)));
    return out;
  }
  if (st.watcher) { if (!ch) out.push(invite('auge', 'ap.view', 'crew')); }
  if (!inCrew) out.push(invite('crew', 'ap.alone', 'crew'));
  return out;
}

// Crew (design §4c): without a way to play yet, three choices; with a crew, the crew at a glance and its members.
// Profile, media, the stream view and (without a server) the connection are pages of their own in the side bar.
function apCrew(st) {
  const p2p = st.p2p || {}, solo = st.solo || {};
  if (!p2p.on && !solo.on && !solo.busy && !st.logged_in) return crewChoose(st);
  if (!p2p.on && !solo.on && !solo.busy && st.me && !st.me.crew) { // signed in to a crew server, in no crew yet
    S.join = S.join || {};
    return [h('h2', {}, t('start.title', { name: st.me.name || '' })), h('p', { class: 'lead' }, t(crewClosed(st) ? 'start.intro_closed' : 'start.intro')), ...serverCrewJoin(st, S.join, 'pri')];
  }
  const title = p2p.on ? p2p.crew || t('p2p.title') : solo.on || solo.busy ? t('solo.title') : (st.me && st.me.crew ? st.me.crew.name : t('ap.crew'));
  const out = [h('h2', {}, title)];
  // Alone there is no one to list, invite or remove (nixny, 22.12.).
  if (solo.on || solo.busy) return out.concat(soloPage(st));
  if (p2pFault(p2p) === 'stopped') return out.concat(p2pStopped());
  // One page in the design's order (§44): how things stand, the members (once, the list to manage them), the join
  // code, what happened lately, app versions, the crew's name; without a server the connection as the last part;
  // at the very bottom what ends something (signing out, leaving, deleting).
  const D = crewLoaded(st);
  const M = D ? crewMembers(st, D, p2p.on) : { list: waiting(st, 'crew', S.crewLoading, loadCrew), code: [], diag: [], name: [], del: [] };
  if (p2p.on) {
    const O = p2pOverview(p2p), C = p2pConnection(p2p);
    return out.concat(O.top, M.list, M.code, O.feed, M.diag, M.name, h('h3', { class: 'h3', id: 'crew-conn' }, t('crew.tab_connection')), C.conn, C.end);
  }
  const P = serverPage(st);
  return out.concat(P.top, M.list, M.code, M.diag, M.name, P.end, M.del);
}

// fold is a card that folds out. Its head is the design's fold (§46: the whole head is the click area, the arrow at
// the right). What folds out follows the head as the card's own children and is drawn only while open, so every rule
// for a card's rows, fields and paragraphs (.card > …) holds for it as in any other card. (Inside the <details> they
// did not: the member rows lost their grid and lines, found by the Mac session.) The long parts of a page stand
// closed, so the page is an overview first (nixny, 23.12.); what the player opened stays open while the app runs
// (S.fold), through every redraw and after coming back to the page.
// The head (design §45): the card's sign at the left, its name, a number at the right in grey ('' = none).
function fold(id, icon, title, count, ...kids) {
  S.fold = S.fold || {};
  const open = !!S.fold[id];
  return h('section', { class: 'card', id: 'fold-' + id },
    h('details', { class: 'adv', open: open || null, ontoggle: (e) => { if (e.target.open !== open) { S.fold[id] = e.target.open; refresh(); } } },
      h('summary', {}, ic(icon, 's'), title, count ? h('em', {}, count) : '')),
    ...(open ? kids : []));
}

// A card that is opened by hand lights up once, as on the media page (nixny, 28.12.: "generell über app mal schauen, wo
// man das anpassen wie hier und bei medien"; design §146). fold() draws the page anew right after the click, and the new
// card says "toggle" again: it takes the light over where it was (--seit).
const lit = { id: '', at: 0 };
document.addEventListener('click', (e) => {
  const s = e.target.closest && e.target.closest('.card[id]>details.adv:first-child>summary');
  if (s) { lit.id = s.closest('.card').id; lit.at = Date.now(); }
}, true);
document.addEventListener('toggle', (e) => {
  const c = e.target.open && e.target.parentElement, ago = Date.now() - lit.at;
  if (!c || !c.id || c.id !== lit.id || ago > 1300) return;
  c.style.setProperty('--seit', -ago + 'ms'); // data: how long it has been shining (allowed exception)
  c.classList.add('auflicht');
}, true);

// crewLoaded: the crew's data for the member list and the stream page, fetched once per way to play; null while there is
// none (the page shows waiting, which fetches it).
function crewLoaded(st) {
  const D = S.crewData;
  if (D && D.mode === crewMode(st)) {
    // The list was fetched once and stayed until the window closed: after someone else removed a player, handed
    // the crew over or renamed it, an open window showed the old state, and a new creator never saw their buttons
    // (found by the Mac session, 23.12.). It is fetched again when the page is opened and when the app's state
    // says something about the crew changed; what is shown stays until the new list is there. No timer: an open
    // window alone asks the server for nothing (live.go).
    if ((S.crewStale || D.sig !== crewSig(st)) && !S.crewLoading) { S.crewStale = false; loadCrew(st); }
    return D;
  }
  return null;
}
// crewSig is what the app's state knows about the crew: with a server the crew and the own role (the profile is
// fetched once a minute while the app is awake), without one the players, the crew's version and the last exchange
// (the crew's copy is on this PC, asking it costs nothing). The version is in the state the moment a change
// arrives; the last exchange only when the round with everybody is over, and nothing wakes the page then: about
// every tenth change by the creator showed after up to 30 seconds (found by the Mac session, 28.12.).
function crewSig(st) {
  const p = st.p2p || {}, c = (st.me || {}).crew || {};
  return p.on ? [p.crew, p.creator ? 1 : 0, p.rev || 0, p.last_sync || '', (p.players || []).map((x) => x.id + ':' + (x.name || '') + (x.removed ? ':x' : '')).join(',')].join('|') : [c.id, c.role, c.name, c.rev || ''].join('|');
}

// The crew's other parts, each a page of its own.
const apProfile = (st) => [h('h2', {}, t('crew.tab_profile')), ...crewProfile(st)];
const apMedia = (st) => [h('h2', {}, t('crew.tab_media')), ...crewMedia(st)];
function apStream(st) {
  const D = crewLoaded(st);
  return [h('h2', {}, t('ap.stream')), ...(D ? crewShare(st, D) : waiting(st, 'crew', S.crewLoading, loadCrew))];
}

// crewApi calls the dashboard's crew API through the app (crewbridge.go): the same answers as in the dashboard,
// {ok, status, data}, for every kind of crew.
async function crewApi(method, path, body, raw, type) {
  const opt = { method, headers: { 'X-PoeCrew-UI': SECRET } };
  if (raw !== undefined) { opt.body = raw; if (type) opt.headers['Content-Type'] = type; }
  else if (body !== undefined) { opt.body = JSON.stringify(body); opt.headers['Content-Type'] = 'application/json'; }
  try {
    const r = await fetch('/api/crew' + path.replace(/^\/api/, ''), opt);
    let data = {};
    try { data = await r.json(); } catch (e) { /* not JSON */ }
    return { ok: r.ok, status: r.status, data };
  } catch (e) { return { ok: false, status: 0, data: { error: 'app.unreachable' } }; }
}
const crewErr = (r) => { const k = 'err.' + ((r.data || {}).error || ''); return t(S.dict[k] || S.fallback[k] ? k : 'crew.save_failed'); }; // t: also the wording for who plays alone

// crewPic shows a member's picture: one the crew server serves (its own address, fetched through the app) or the
// member's Discord picture. Any other address stays out of the app window: then the initials.
const DISCORD_PICS = 'https://cdn.discordapp.com/avatars/';
// One that did not come is tried again half a minute later, three times in all: a server away for a moment left the
// initials until the app was started anew. Not for ever, every try keeps the app awake (live.go).
function crewPic(url, name) {
  S.pics = S.pics || {};
  const no = (S.pics[url] || {}).no || 0;
  if (!url || no >= 3 || (no && Date.now() - S.pics[url].at < 30000)) return initialsAv(name);
  const failed = () => { if (!(S.pics[url] || {}).no || Date.now() - S.pics[url].at > 5000) S.pics[url] = { no: no + 1, at: Date.now() }; };
  // A member without a picture of their own has the one from Discord, which the server names by its address there
  // (server/crew.go, avatarURL). It is loaded straight from Discord, as the dashboard does.
  if (url.startsWith(DISCORD_PICS)) {
    const pic = h('img', { class: 'av', alt: '', referrerpolicy: 'no-referrer', src: url });
    pic.onerror = () => { failed(); if (pic.isConnected) pic.replaceWith(initialsAv(name)); };
    return pic;
  }
  if (!url.startsWith('/')) return initialsAv(name);
  const img = h('img', { class: 'av', alt: '' });
  if (S.pics[url] && !no) img.src = S.pics[url];
  else {
    // A picture that cannot be fetched (deleted, the server away) leaves no empty disc: the initials take its place.
    const none = () => { failed(); if (img.isConnected) img.replaceWith(initialsAv(name)); };
    fetch('/api/crew' + url, { headers: { 'X-PoeCrew-UI': SECRET } }).then((r) => (r.ok ? r.blob() : null))
      .then((b) => { if (b) { S.pics[url] = URL.createObjectURL(b); img.src = S.pics[url]; } else none(); }).catch(none);
  }
  return img;
}

// charsMove draws the characters anew after "Haupt" was switched and lets the rows glide from where they stood to where
// they now are, the page scrolling along in the same movement, so the eye keeps the one that moved (nixny, 28.12.:
// "kannst du das verschiebe animieren? sonst verliert man das aus den augen"). There it lights up. Who scrolls
// on the way has the page at once, only the rows go on to their places ("wenn man anfängt zu scrollen bugged es").
// With reduced motion nothing glides.
async function charsMove(ch, i, lights) {
  const rows = () => new Map([...document.querySelectorAll('.chr')].map((el) => [el.querySelector('input').name, el]));
  const top = (el) => el.getBoundingClientRect().top;
  if (glide > Date.now()) await pause(glide - Date.now()); // the switch's knob first
  const from = new Map([...rows()].map(([k, el]) => [k, top(el)]));
  await refresh();
  const now = rows(), el = now.get('cn-' + (ch.id || i)), box = el && el.closest('.amain');
  if (!box) return;
  el.querySelector('.cs input').focus({ preventScroll: true }); // the focus goes with it
  const way = [...now].map(([k, x]) => [x, from.has(k) ? from.get(k) - top(x) : 0]).filter(([, d]) => d);
  const s0 = box.scrollTop, b = box.getBoundingClientRect();
  const s1 = Math.max(0, Math.min(box.scrollHeight - box.clientHeight, s0 + top(el) - b.top - Math.max(24, (b.height - el.offsetHeight) / 2 - 40)));
  const ms = matchMedia('(prefers-reduced-motion:reduce)').matches ? 0 : Math.min(420, 280 + Math.abs(from.get('cn-' + (ch.id || i)) - top(el)) * .2);
  let mine = true; // the page is ours to scroll until the player does
  const at = (p) => { // p: how much of the way is done
    for (const [x, d] of way) x.style.translate = p < 1 ? '0 ' + d * (1 - p) + 'px' : ''; // data: where the row is just now (allowed exception)
    if (mine) box.scrollTop = s0 + (s1 - s0) * p;
  };
  if (ms) {
    const free = () => { mine = false; }, on = ['wheel', 'pointerdown', 'keydown'];
    on.forEach((e) => addEventListener(e, free, { capture: true, passive: true }));
    glide = Date.now() + ms + 40; // nothing is drawn anew on the way
    el.classList.add('gleitet');
    at(0);
    const t0 = performance.now();
    for (let p = 0; p < 1;) {
      await new Promise((done) => { requestAnimationFrame(done); setTimeout(done, 100); }); // a hidden window has no frames
      p = Math.min(1, (performance.now() - t0) / ms);
      at(1 - (1 - p) ** 3);
    }
    on.forEach((e) => removeEventListener(e, free, { capture: true }));
    el.classList.remove('gleitet');
    glide = 0;
  } else at(1);
  if (lights) { S.lit = { name: ch.name, at: Date.now() }; el.classList.add('auflicht'); }
}

// crewProfile: name, picture and characters with one Save, as the dashboard had them (it now only shows them). The
// fields live in S.prof, so the app's own refresh never loses what was typed.
function crewProfile(st) {
  const P = S.prof;
  if (!P || P.mode !== crewMode(st)) {
    return waiting(st, 'prof', S.profLoading, loadProfile);
  }
  const me = P.me;
  const field = (obj, key, attrs) => h('input', { class: 'inp', value: obj[key] || '', oninput: (e) => { obj[key] = e.target.value; profDirty(); }, ...attrs });
  const pic = h('input', { type: 'file', hidden: true, accept: 'image/png,image/jpeg,image/webp', onchange: async () => {
    if (!pic.files[0]) return;
    const f = await fitPic(pic.files[0]);
    if (!f) return msg(errText('file.type'), true);
    P.picFile = f;
    P.dirty = true;
    refresh();
  } });
  const out = [h('div', { class: 'cards' },
    ...myTitle(P), // first on the page (nixny, 23.12.)
    h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('spieler', 's'), t('profile.name_title')),
      h('div', { class: 'fld' }, h('label', { for: 'pname' }, t('profile.name_label')), field(P, 'name', { id: 'pname', maxlength: 32 }),
        h('small', { class: 'hlp' }, me.name_change_from ? t('profile.name_next', { date: medDay(me.name_change_from) }) : t('profile.name_rule')))),
    h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('bild', 's'), t('profile.picture_title')),
      h('p', {}, t(me.own_avatar ? 'profile.picture_own' : me.discord ? 'profile.picture_discord' : 'profile.picture_none')),
      h('div', { class: 'arow' }, crewPic(me.avatar, me.name), pic, h('button', { class: 'btn ter', onclick: () => pic.click() }, ic('upload', 's'), t('profile.picture_button')),
        me.own_avatar ? h('button', { class: 'lnk', onclick: async () => {
          const r = await crewApi('POST', '/api/v2/me/avatar/delete', {});
          if (!r.ok) return msg(crewErr(r), true);
          msg(t('profile.picture_removed'));
          S.pics = {};
          profAnew(st);
        } }, t('profile.picture_remove')) : '',
        h('small', { class: 'hlp' }, P.picFile ? t('profile.picture_chosen', { name: P.picFile.name }) : t('profile.picture_label_any')))))];

  // Characters: main and hidden are switches. New ones are not typed in: the page shows what the game log on this PC
  // names, with a button each (nixny, 28.12.: "charakter hinzufügen würde ich nur auto machen mit was ies wiklich im pc
  // gibt. das es angezeigt wird und man klicken kann auf hinzufügen").
  const chars = h('section', { class: 'card', id: 'prof-chars' }, h('p', { class: 'ch' }, ic('schwerter', 's'), t('profile.chars_title')), h('p', {}, t('profile.chars_intro')));
  const taken = new Set([...P.theirs, ...P.chars.map((c) => (c.name || '').toLowerCase())]);
  const sugg = [...P.log, ...(((st.p2p || {}).on ? st.p2p : st.me || {}).suggested || [])].filter((sg) => {
    const k = (sg.name || '').toLowerCase();
    return k && !taken.has(k) && taken.add(k);
  });
  // Added, it is in the profile and saved at once, with what else is open in the list (no extra "save").
  const take = async (sg) => {
    const row = { name: sg.name, class: sg.class || '', main: !P.chars.some((c) => c.main) };
    if (P.taking) return;
    P.taking = sg.name; // no second one while this one is being saved (a double click would add it twice)
    P.chars.push(row);
    refresh();
    const ok = await saveChars(st);
    P.taking = '';
    if (ok && S.prof) { // a name, picture or title not saved yet stays typed, and stays unsaved
      const keep = { name: P.name, picFile: P.picFile, title: P.title };
      if (keep.picFile || keep.name.trim() !== P.me.name || keep.title !== (P.me.title_chosen || '')) Object.assign(S.prof, keep, { dirty: true });
    }
    if (ok) { S.lit = { name: sg.name, at: Date.now() }; msg(t('profile.suggest_added', { name: sg.name })); }
    else P.chars.splice(P.chars.indexOf(row), 1); // refused: it is found again, the message says why
    refresh();
  };
  const found = (sg) => h('div', { class: 'charrow' }, h('span', { class: 'mk' }, ic(clsIcon(sg.class))), h('b', {}, sg.name),
    h('span', {}, [sg.class, sg.level ? t('char.new_level', { level: sg.level }) : ''].filter(Boolean).join(' · ')),
    h('button', { type: 'button', class: 'btn ter', disabled: !!P.taking, 'aria-label': t('profile.suggest_take', { name: sg.name }), onclick: () => take(sg) }, t('profile.suggest_add')));
  // The four played last; the others stand in a fold.
  const first4 = sugg.slice(0, 4), rest = sugg.slice(4);
  // One row per character (design §30 .chl/.chr): the list fits its own width, in one, two or four lines.
  const cf = (cls, label, inp) => h('label', { class: 'cf ' + cls }, h('span', {}, label), inp);
  // Each field is named after its character: the rows change places (below), and what was typed must not come back in the
  // row of another (uiRestore).
  const own = (ch) => ch.id && (me.characters || []).find((c) => c.id === ch.id); // only a saved one can have a build over the game
  const rows = P.chars.map((ch, i) => h('div', { class: 'chr' + (ch.main ? ' main' : '') + (ch.hidden ? ' hid' : '') },
    cf('cn', t('profile.char_name'), field(ch, 'name', { name: 'cn-' + (ch.id || i), maxlength: 32 })),
    cf('cc', t('profile.char_class'), field(ch, 'class', { name: 'cc-' + (ch.id || i), maxlength: 32 })),
    cf('cb', t('profile.char_build'), field(ch, 'build_url', { name: 'cb-' + (ch.id || i), placeholder: 'https://…' })),
    h('div', { class: 'cs' }, tgl(t('profile.char_main'), !!ch.main, (on) => { P.chars.forEach((c) => { c.main = false; }); ch.main = on; P.dirty = true; charsMove(ch, i, on); }),
      tgl(t('profile.char_hidden'), !!ch.hidden, (on) => { ch.hidden = on; P.dirty = true; refresh(); })),
    h('button', { type: 'button', class: 'del', 'aria-label': t('profile.char_remove_named', { name: ch.name || '…' }), title: t('profile.char_remove'), onclick: async () => {
      if (!ch.id) { P.chars.splice(i, 1); refresh(); return; } // not saved yet: just the row
      // A saved character goes only on purpose, with its own call: saving never removes one (nixny, 22.12.: only
      // ever add, never replace), and its level, deaths and play time go with it.
      if (!await dialog({ title: t('profile.char_remove'), text: t('profile.char_remove_confirm', { name: ch.name || '…' }), ok: t('profile.char_remove'), hold: true })) return;
      await api('POST', '/api/chars/seen', { name: ch.name }); // found again at once, but no news: no notice on the overview
      const r = await crewApi('POST', '/api/v2/me/characters/remove', { id: ch.id });
      if (!r.ok) return msg(crewErr(r), true);
      msg(t('profile.char_removed', { name: ch.name || '' }));
      S.bannerAt = 0;
      profAnew(st);
    } }, ic('papierkorb', 's')),
    own(ch) ? buildPart(own(ch).name) : ''));
  // The main character stands first, apart from the others (nixny, 28.12.: "den haupt immer nach oben und eine kleine
  // trennlinie"). Only on the page: the order that is saved stays.
  const mainAt = P.chars.findIndex((c) => c.main);
  if (mainAt > 0) rows.unshift(...rows.splice(mainAt, 1));
  // The light of a row just added or moved goes on where it was when the page is drawn anew (--seit).
  const ago = Date.now() - ((S.lit || {}).at || 0), lit = ago < 1300 ? P.chars.findIndex((c) => c.name === S.lit.name) : -1;
  if (lit >= 0) {
    const el = rows.find((x) => x.querySelector('input').name === 'cn-' + (P.chars[lit].id || lit));
    el.style.setProperty('--seit', -ago + 'ms'); // data: how long it has been shining (allowed exception)
    el.classList.add('auflicht');
  }
  if (rows.length) chars.append(h('div', { class: 'chl' }, ...rows));
  chars.append(h('div', { class: 'funde', id: 'prof-found' }, h('p', { class: 'sub' }, t('profile.suggested')),
    h('p', { class: 'hlp' }, t(sugg.length ? 'profile.suggested_text' : P.noLog ? 'profile.suggested_nolog' : 'profile.suggested_none')), ...first4.map(found)));
  if (rest.length) {
    chars.append(h('details', { class: 'adv', open: (S.fold || {}).found || null, ontoggle: (e) => { S.fold = S.fold || {}; S.fold.found = e.target.open; } },
      h('summary', {}, t('profile.suggested_more', { n: rest.length })), h('div', { class: 'funde' }, ...rest.map(found))));
  }
  out.push(chars);
  // Konto, with a crew server (without one: Verbindung; solo has neither): leaving the crew, deleting the account.
  if (P.mode === 'server') {
    const c = me.crew;
    const sole = c && c.role === 'creator' && (P.members || 0) > 1;
    const setrow = (title, sub, action) => h('div', { class: 'setrow' }, h('div', {}, h('b', {}, title), sub ? h('small', {}, sub) : ''), action);
    out.push(h('h3', { class: 'h3' }, t('profile.account')), h('section', { class: 'card' },
      c ? setrow(t('crew.leave_title'), sole ? t('crew.leave_creator_app') : c.role === 'creator' ? t('crew.leave_last') : t('crew.leave_intro'),
        sole ? '' : h('button', { class: 'btn ter dangerbtn', onclick: async () => {
          if (!await dialog({ title: t('crew.leave_title'), text: t('crew.leave_confirm', { crew: c.name }), ok: t('crew.leave_button'), hold: true })) return;
          const r = await crewApi('POST', '/api/v2/crew/leave', {});
          if (!r.ok) return msg(crewErr(r), true);
          msg(t('crew.left'));
          S.prof = null; S.crewData = null; S.ap = 'crew';
          refresh();
        } }, t('crew.leave_button'))) : '',
      setrow(t('profile.delete_title'), t('profile.delete_intro'), h('button', { class: 'btn ter dangerbtn', onclick: async () => {
        const v = await dialog({ danger: true, title: t('profile.delete_title'), text: t('profile.delete_intro'), ok: t('profile.delete_button'), hold: true,
          input: { label: t('profile.delete_label', { name: me.name }), match: me.name } });
        if (!v) return;
        const r = await crewApi('POST', '/api/v2/me/delete', { confirm: v });
        if (!r.ok) return msg(crewErr(r), true);
        await api('POST', '/api/logout', {}); // the account is gone: the app's login with it
        S.prof = null; S.crewData = null; S.ap = 'crew';
        refresh();
      } }, t('profile.delete_button')))));
  }
  // The page's one main button, in the save bar at the bottom (design §30): off until something changed.
  const justSaved = !P.dirty && S.savedAt && Date.now() - S.savedAt < 1200;
  if (justSaved) setTimeout(() => { if (S.ap === 'prof') refresh(); }, 1250 - (Date.now() - S.savedAt));
  out.push(h('div', { class: 'savebar' + (P.dirty ? ' dirty' : '') }, h('span', {}, t(P.dirty ? 'profile.unsaved' : 'profile.all_saved')),
    h('button', { class: 'btn pri' + (justSaved ? ' saved' : ''), disabled: !P.dirty, onclick: () => saveProfile(st) }, justSaved ? [ic('check', 's'), t('profile.saved')] : t('profile.save'))));
  return out;
}

// profDirty marks the profile changed while typing, without drawing the page anew (the field keeps its focus).
function profDirty() {
  if (!S.prof || S.prof.dirty) return;
  S.prof.dirty = true;
  const bar = document.querySelector('.savebar');
  if (!bar) return;
  bar.classList.add('dirty');
  bar.querySelector('span').textContent = t('profile.unsaved');
  bar.querySelector('button').disabled = false;
}

// loadCrew fetches the crew, its join code and its OBS links (the Mitglieder and Teilen tabs) through the app.
async function loadCrew(st) {
  const own = S.owner;
  S.crewLoading = true;
  const [r, mr] = await Promise.all([crewApi('GET', '/api/v2/crew'), crewApi('GET', '/api/v2/me')]);
  const c = r.ok && r.data && r.data.crew;
  const adm = c && c.my_role === 'creator';
  const [code, obs] = await Promise.all([adm ? crewApi('GET', '/api/v2/crew/code') : null, c && !c.blocked ? crewApi('GET', '/api/v2/crew/obs') : null]);
  S.crewLoading = false;
  if (S.owner !== own) { if (S.ap === 'crew' || S.ap === 'teil') refresh(true); return; } // of the account before
  if (!r.ok) { // what is shown stays, it is fetched again at the next change
    if (!S.crewData || S.crewData.mode !== crewMode(st)) { S.crewData = null; lost('crew', r); }
    return;
  }
  S.lost = { ...S.lost, crew: null };
  if (!c) { S.crewData = null; return; } // in no crew (just left it): nothing went wrong
  const was = S.crewData, now = { mode: crewMode(st), c, adm, me: (mr.ok && mr.data.id) || '', code: (code && code.ok && code.data.code) || '', links: (obs && obs.ok && obs.data.links) || [], made: (was || {}).made || {} };
  const same = was && JSON.stringify([was.mode, was.c, was.adm, was.me, was.code, was.links]) === JSON.stringify([now.mode, now.c, now.adm, now.me, now.code, now.links]);
  // Fetched again and nothing new: the page is left alone, and so is the object its buttons hold. A new object here
  // left the drawn buttons with the old one, and "Einblenden" at the join code did nothing at the first press (found
  // by the Mac session, 24.12.).
  if (same) { was.sig = crewSig(S.state || st); return; }
  // A shown code stays shown when the crew changes under it (a friend joins while the creator reads it out).
  S.crewData = { ...now, showCode: !!(was && was.showCode), sig: crewSig(S.state || st) };
  if (S.ap === 'crew' || S.ap === 'teil') refresh(true);
}

// crewAct runs a change through the app, says how it went and fetches the crew anew.
async function crewAct(st, path, body, ok) {
  const r = await crewApi('POST', path, body);
  if (!r.ok) { msg(crewErr(r), true); return null; }
  if (ok) msg(ok);
  await loadCrew(st);
  return r;
}
const fmtWhen = (unix) => (unix ? new Date(unix * 1000).toLocaleString(S.lang, { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' }) : '–');

// crewMembers (Crew › Mitglieder, from the dashboard's Verwaltung): the members; for the creator also the crew's
// name, removing and handing over, the join code, the app versions (Diagnose) and deleting the crew.
function crewMembers(st, D, p2p) {
  const c = D.c, adm = D.adm, me = D.me;
  const out = { list: [], code: [], diag: [], name: [], del: [] }; // the crew page puts the parts in its order
  const rows = c.members.map((m) => {
    const btns = [];
    if (adm && m.id !== me && m.role !== 'creator') {
      // Without a server the app's own way: it also says what happened in Tailscale.
      btns.push(h('button', { class: 'lnk', onclick: async () => {
        // With a server the member's stream and viewer links end with it (decided by nixny, c02c816); without one they
        // lie on the member's own PC only.
        // A crew without a server that meets on Discord moves to a new place there by itself after a removal; the
        // one removed still knows the webhook's address, and the dialog says what that means.
        // Removing makes the invitation code new on a server and takes back the old ones without one: said here, so
        // the creator knows that the one removed comes back only with a new code (and that the others' old codes are void).
        const then = ['admin.kick_code', ...(!p2p ? ['admin.kick_links'] : (st.p2p || {}).meet ? ['admin.kick_meet', 'admin.kick_meet_sure'] : [])].map((k) => t(k, { name: m.name }));
        // What follows from it stands as a list, a single point in the sentence (design: with Discord it was one block of text).
        const one = then.length === 1;
        if (!await dialog({ title: t('admin.kick'), text: t('admin.kick_confirm', { name: m.name }) + (one ? ' ' + then[0] : ''), list: one ? null : then, ok: t('admin.kick'), hold: true })) return;
        if (p2p) {
          const r = await api('POST', '/api/p2p/remove', { id: m.id });
          if (r.error) msg(errText(r.error), true); else if (r.warning) msg(errText(r.warning), true); else msg(r.tailnet_removed ? t('p2p.tailnet_removed') : t('admin.kicked'));
          loadCrew(st);
        } else crewAct(st, '/api/v2/crew/kick', { account: m.id }, t('admin.kicked'));
      } }, t('admin.kick')),
      // Not to a player from version 1 nobody has taken over yet: they cannot sign in, the crew would be without anyone to manage it.
      m.unclaimed ? '' : h('button', { class: 'lnk', onclick: async () => {
        if (await dialog({ title: t('admin.transfer'), text: t('admin.transfer_confirm', { name: m.name }), ok: t('admin.transfer'), hold: true })) crewAct(st, '/api/v2/crew/transfer', { account: m.id }, t('admin.transferred'));
      } }, t('admin.transfer')));
    }
    const main = (m.characters || []).find((x) => x.main) || (m.characters || [])[0];
    return h('div', { class: 'pr ' + (m.status || '') }, crewPic(m.avatar, m.name),
      h('div', {}, h('b', {}, m.name), h('span', {}, [t('role.' + m.role), main ? main.name + (main.class ? ' (' + main.class + ')' : '') : ''].filter(Boolean).join(' · '))),
      h('em', {}, m.level ? t('p2p.level', { n: m.level }) : ''), btns.length ? h('span', { class: 'acts' }, ...btns) : '');
  });
  out.list.push(fold('members', 'spieler', t('crew.members_short'), t('crew.count_of', { n: c.members.length, max: c.max_members }), ...rows));
  if (adm && D.code) { // the join code, hidden until shown
    const hidden = '••••-••••-••••-••••', shown = !!D.showCode, long = D.code.length > hidden.length;
    const val = shown ? D.code : hidden;
    // Without a server the friend's app has to reach a member's: showing or copying the code keeps this one
    // connected for a quarter of an hour (the app rests otherwise).
    const stay = () => { if (p2p) api('POST', '/api/p2p/reachable', {}); };
    const copy = copyBtn(D.code);
    copy.addEventListener('click', stay);
    out.code.push(fold('code', 'schluessel', t('admin.joincode_title'), '', h('p', {}, t('admin.joincode_intro')),
      p2p ? h('p', { class: 'hlp' }, t('admin.joincode_p2p')) : null,
      long ? h('input', { class: 'inp', value: val, readonly: true, 'aria-label': t('admin.joincode_title'), onclick: (e) => e.target.select() }) : h('b', { class: 'code' }, val),
      h('div', { class: 'arow' }, h('button', { class: 'btn ter', onclick: () => { D.showCode = !shown; if (!shown) stay(); refresh(); } }, t(shown ? 'admin.joincode_hide' : 'admin.joincode_show')),
        copy,
        h('button', { class: 'lnk', onclick: async () => {
          if (await dialog({ title: t('admin.joincode_renew'), text: t('admin.joincode_renew_confirm'), ok: t('admin.joincode_renew'), hold: true })) crewAct(st, '/api/v2/crew/code/renew', {}, t('admin.joincode_renewed'));
        } }, t('admin.joincode_renew')))));
  }
  if (adm) { // Diagnose: which app version each member runs and when they were last seen
    out.diag.push(fold('diag', 'zahnrad', t('manage.diag_title'), '', h('p', {}, t('manage.diag_intro')),
      h('table', {}, h('thead', {}, h('tr', {}, h('th', {}, t('manage.diag_player')), h('th', {}, t('manage.diag_app')), h('th', {}, t('manage.diag_seen')))),
        h('tbody', {}, ...c.members.map((m) => h('tr', {}, h('td', {}, m.name), h('td', {}, m.app_version || '–'), h('td', {}, fmtWhen(m.last_seen))))))));
    // The creator's changes at the bottom (design §30): the crew's name, then deleting it.
    const nm = { v: c.name };
    out.name.push(fold('name', 'crew', t('admin.rename_title'), '',
      h('div', { class: 'fld' }, h('label', { for: 'crewname' }, t('admin.rename_label')), h('div', { class: 'linkz' }, h('input', { id: 'crewname', class: 'inp', value: c.name, maxlength: 40, oninput: (e) => { nm.v = e.target.value; } }),
        h('button', { class: 'btn sec', onclick: () => nm.v.trim() && crewAct(st, '/api/v2/crew/rename', { name: nm.v.trim() }, t('profile.saved')) }, t('profile.save'))))));
    // Without a server the crew is left and deleted in the connection's last card (it also tidies up Tailscale).
    if (!p2p) out.del.push(h('div', { class: 'danger' }, h('div', {}, h('b', {}, t('admin.delete_title')), h('span', {}, t('admin.delete_intro'))),
      h('button', { class: 'btn ter dangerbtn', onclick: async () => {
        const v = await dialog({ danger: true, title: t('admin.delete_title'), text: t('admin.delete_intro'), ok: t('admin.delete_button'), hold: true, input: { label: t('admin.delete_label', { crew: c.name }), match: c.name } });
        if (!v) return;
        const r = await crewApi('POST', '/api/v2/crew/delete', { confirm: v });
        if (!r.ok) return msg(crewErr(r), true);
        msg(t('admin.deleted'));
        S.crewData = null;
        refresh();
      } }, t('admin.delete_button'))));
  }
  return out;
}

// crewShare (Crew › Teilen): an OBS link (the crew's stats and cards as a browser source; OBS on this PC opens it
// on the local dashboard's address), a viewer link for other devices (crews with a server) and the links made.
function crewShare(st, D) {
  const c = D.c;
  if (c.blocked) return [h('section', { class: 'card' }, prob(t('err.crew.blocked')))]; // an empty page said nothing
  const made = D.made;
  const blocks = ['stats', 'feed', 'last_death', 'deaths', 'levels'];
  made.pick = made.pick || { stats: true, feed: true };
  made.sek = made.sek || 10;
  const local = (url) => { try { return (st.dash_url || '') + new URL(url).pathname; } catch (e) { return url; } };
  const linkBox = (url, label) => (url ? [h('div', { class: 'fld' }, h('label', {}, label), h('div', { class: 'linkz' }, h('input', { class: 'inp', value: url, readonly: true, onclick: (e) => e.target.select() }), copyBtn(url)))] : []);
  // keep: the app keeps the link just made, to copy it again from the list. The answer does not name it, so it is the
  // one the list did not have before.
  const kept = Object.fromEntries((st.obs_links || []).map((l) => [l.id, l.url]));
  const keep = async (url) => {
    const had = new Set(D.links.map((l) => l.id));
    await loadCrew(st);
    const l = ((S.crewData || {}).links || []).filter((x) => !had.has(x.id)).sort((a, b) => b.created - a.created)[0];
    if (l) { await api('POST', '/api/obs-links', { id: l.id, url }); await refresh(); }
  };
  const revoke = async (l) => { if (await crewAct(st, '/api/v2/crew/obs/revoke', { id: l.id }, t('obs.revoked_ok')) && kept[l.id]) { await api('POST', '/api/obs-links', { id: l.id }); refresh(); } };
  const viewer = !(st.p2p || {}).on && !(st.solo || {}).on;
  // Whom the link shows (nixny, 23.12.): the whole crew, or only the player who makes it, for who streams and wants
  // only themselves in the picture. The server filters (only_me), so such a link gives away nothing about the others.
  // Not when playing alone: there is no one else, and the link is always the one for one player. The crew's view
  // said "Spieler 1" and "Ø Level" there (seen by the design, 23.12.).
  const only = !!made.only || !!(st.solo || {}).on;
  const who = (st.solo || {}).on ? '' : h('div', { class: 'fld' }, h('label', {}, t('obs.who')), h('div', { class: 'seg' }, ...[[false, 'obs.who_crew'], [true, 'obs.who_me']].map(([v, key]) =>
    // The link shown below was made for the other choice: it goes from the page (it stays valid and listed under "Deine
    // Links"), or one would copy a crew link with "only me" marked above it (found by the Mac session).
    h('button', { 'aria-pressed': String(!!made.only === v), onclick: () => { if (!!made.only !== v) made.obs = ''; made.only = v; refresh(); } }, ic('check', 's'), t(key)))));
  return [h('div', { class: 'cards2' },
    h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('stream', 's'), t('obs.title')), h('p', {}, t('obs.intro')), who,
      // For one player three of them are their own numbers instead of the crew's lists, and are named so (design §45).
      ...blocks.map((b) => tgl(t(only && ['stats', 'deaths', 'levels'].includes(b) ? 'obs.block_me_' + b : 'obs.block_' + b), !!made.pick[b], (on) => { made.pick[b] = on; if (b === 'stats') refresh(); })),
      // The seconds are the last row of the list, with the field where the others have their switch, and the button stands
      // at the right as well (nixny, 28.12.). They only say how fast the stats change: without them the field is off.
      h('label', { class: 'tgl zahl' }, h('span', {}, t('obs.sek')), h('input', { id: 'obssek', class: 'inp', type: 'number', disabled: !made.pick.stats, min: 4, max: 60, step: 1, value: made.sek, oninput: (e) => { made.sek = e.target.value; },
        onchange: (e) => { made.sek = String(Math.min(60, Math.max(4, Math.round(+e.target.value) || 10))); e.target.value = made.sek; } })),
      ...linkBox(made.obs, t('obs.made')),
      h('p', { class: 'hlp' }, t('obs.empty_hint')),
      h('div', { class: 'arow rechts' }, h('button', { class: 'btn sec', onclick: async () => {
        // only_me goes along only when chosen: a crew server from before it refuses fields it does not know.
        const r = await crewApi('POST', '/api/v2/crew/obs', only ? { only_me: true } : {});
        if (!r.ok) return msg(only && (r.data || {}).error === 'input.invalid' ? t('obs.only_old') : crewErr(r), true);
        const chosen = blocks.filter((b) => made.pick[b]);
        const secs = Math.min(60, Math.max(4, Math.round(+made.sek) || 10));
        made.obs = local(r.data.url) + '?show=' + chosen.join(',') + (chosen.includes('stats') ? '&sek=' + secs : '') + '&lang=' + S.lang;
        await keep(made.obs);
      } }, t('obs.create')))),
    viewer ? h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('auge', 's'), t('viewer.title')), h('p', {}, t('viewer.intro')), ...linkBox(made.viewer, t('viewer.made')),
      h('div', { class: 'arow rechts' }, h('button', { class: 'btn sec', onclick: async () => {
        const r = await crewApi('POST', '/api/v2/crew/obs', { kind: 'viewer' });
        if (!r.ok) return msg(crewErr(r), true);
        made.viewer = r.data.url;
        await keep(made.viewer);
      } }, t('viewer.create')))) : '',
    h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('kette', 's'), t('obs.links_title')),
      // The design's person row (.pr: mark, two lines, actions): the sound row used here before squeezed the text into
      // one word per line.
      ...(D.links.length ? D.links.map((l) => h('div', { class: 'pr' }, h('span', { class: 'mk' }, ic(l.kind === 'viewer' ? 'auge' : 'stream', 's')),
        h('div', {}, h('b', {}, t(l.kind === 'viewer' ? 'obs.kind_viewer' : 'obs.kind_obs'), l.only_me ? ' · ' + t('obs.who_me') : ''),
          h('span', {}, t('obs.link_line', { by: l.by, date: fmtWhen(l.created) }), l.last_used ? ' · ' + t('obs.used', { date: fmtWhen(l.last_used) }) : '')),
        h('span', { class: 'acts' }, kept[l.id] ? copyBtn(kept[l.id], 'lnk') : '', h('button', { class: 'lnk', onclick: () => revoke(l) }, t('obs.revoke')))))
        : [h('p', {}, t('manage.no_links'))])))];
}

// ── Crew › Medien (nixny, 24.12.: eight places to upload instead of thirty-seven, and no switches for the whole
// crew). Two halves, deaths and successes, each a sub-page (25.12.). Each pool is a card that folds out; when it plays and how likely stands
// in its head, always visible. Pools are reused by every occasion of their kind (one pot of death songs, one of
// positive songs, one of GIFs each); only the song of the 69th death has a place of its own. The structure comes
// from the crew's server or app (media.Themes); every change counts at once for the whole crew, only the creator
// changes. Files come through the app (crewbridge.go), fetched with the page secret.
const MED_ICON = { streak: 'tod', death_random: 'wuerfel', song_death: 'musik', song_milestone: 'siegel', gif_bad: 'bild',
  mapserie: 'map', song_good: 'musik', gif_good: 'bild' };
// The sayings of each half (the groups of triggers/lines.go).
const MED_LINES = { deaths: ['roast', 'death', 'gen', 'fix', 'crew', 'streak'], good: ['level'] };

// medCrew: whose media the page holds (the crew's name without a server, its id with one).
const medCrew = (st) => ((st.p2p || {}).on ? st.p2p.crew : ((st.me || {}).crew || {}).id) || '';
// medHeld: the page holds the media of this way to play, this crew and this language.
const medHeld = (st) => { const M = S.med; return !!M && M.mode === crewMode(st) && M.crew === medCrew(st) && M.lang === S.lang; };

async function loadMedia(st) {
  S.medLoading = true;
  S.medStale = false;
  const lang = S.lang, sig = crewSig(st);
  const [r, lr, cr] = await Promise.all([crewApi('GET', '/api/v2/crew/media'), crewApi('GET', '/api/v2/crew/lines?lang=' + lang), crewApi('GET', '/api/v2/crew')]);
  S.medLoading = false;
  const held = medHeld(st);
  if (!r.ok) {
    if (held) { S.med.sig = sig; return; } // fetched again and no answer: what is shown stays until the next change
    S.med = null; lost('med', r); return;
  }
  S.lost = { ...S.lost, med: null };
  const c = cr.ok && cr.data && cr.data.crew;
  // std: which of the app's own things the crew switched off (stdOff); undefined where the server does not know it.
  const was = S.med, now = { mode: crewMode(st), crew: medCrew(st), lang, d: r.data, lines: Object.values((lr.ok && lr.data.themes) || {}).flat(), adm: !!c && c.my_role === 'creator', std: stdOff(c) };
  // Fetched again and nothing new: the page is left alone (as loadCrew does).
  if (held && JSON.stringify([was.d, was.lines, was.adm, was.std]) === JSON.stringify([now.d, now.lines, now.adm, now.std])) { was.sig = sig; return; }
  S.med = { ...now, sig, newList: (was || {}).newList || '', lim: held ? was.lim : undefined };
  S.std = (now.std || {}).sounds; S.stdSig = sig; // the overlay page reads it too (stdAsk)
  if (S.ap === 'med') refresh(true);
}

async function medAct(st, path, body, ok) {
  const r = await crewApi('POST', path, body);
  if (!r.ok) { msg(crewErr(r), true); return null; }
  if (ok) msg(ok);
  await loadMedia(st);
  return r;
}

// medBlob fetches a crew file through the app once (an object URL for img/audio in this window).
async function medBlob(url) {
  S.blobs = S.blobs || {};
  if (!S.blobs[url]) {
    const r = await fetch('/api/crew' + url, { headers: { 'X-PoeCrew-UI': SECRET } });
    if (!r.ok) throw new Error(String(r.status));
    S.blobs[url] = URL.createObjectURL(await r.blob());
  }
  return S.blobs[url];
}

// Listening to a file: one player for the whole page, and S knows which file it plays. Each row had a player of its
// own, made anew with every drawing: after a change of tab or page, or another card folded out, the song went on
// with no button to stop it, and a second press played it twice (found by the Mac session, 25.12.). Now the button
// reads from S whether it is on, another file takes the first one's place, and the song stops when its button is no
// longer on the page (medSeen, after every drawing) or the window is hidden.
function medMark() {
  const id = (S.medPlay || {}).id;
  let seen = false;
  for (const b of document.querySelectorAll('.clip .play[data-clip]')) {
    const on = !!id && b.dataset.clip === id;
    b.classList.toggle('on', on);
    seen = seen || on;
  }
  return seen;
}
function medStop() {
  const P = S.medPlay;
  if (!P || !P.id) return;
  P.id = '';
  P.run++;
  P.audio.pause();
  medMark();
}
// loudness is the volume of everything, 0 to 1.
const loudness = () => (((S.state || {}).overlay_look || {}).volume || 80) / 100;
const medSeen = () => { if ((S.medPlay || {}).id && !medMark()) medStop(); };
async function medPlay(m, next) {
  const P = S.medPlay = S.medPlay || { audio: new Audio(), id: '', run: 0 };
  const again = P.id === m.id;
  medStop();
  if (again) return; // the second press stops
  const run = ++P.run;
  P.id = m.id;
  medMark();
  try {
    const src = m.src || await medBlob(m.url); // src: a file of the starter pack, straight from the app
    if (P.run !== run) return; // stopped, or another file chosen, while this one was fetched
    P.audio.onended = () => { if (P.run === run) { medStop(); if (next) next(); } };
    P.audio.src = src;
    P.audio.volume = loudness();
    await P.audio.play();
  } catch (e) {
    if (P.run !== run) return;
    medStop();
    msg(t('media.play_failed'), true);
  }
}
// medPlayAll plays a playlist's clips one after the other; a press on any play button ends it.
function medPlayAll(list, i = 0) { if (i < list.length) medPlay(list[i], () => medPlayAll(list, i + 1)); }
document.addEventListener('visibilitychange', () => { if (document.hidden) medStop(); });

const medNum = (x, digits) => Number(x).toLocaleString(S.lang, { minimumFractionDigits: digits, maximumFractionDigits: digits });
const medBytes = (n) => (n < 1024 ? n + ' B' : n < 1048576 ? medNum(n / 1024, 1) + ' KB' : medNum(n / 1048576, 1) + ' MB');
const medDay = (unix) => (unix ? new Date(unix * 1000).toLocaleDateString(S.lang) : '–');

function crewMedia(st) {
  const M = S.med;
  if (!medHeld(st)) {
    return waiting(st, 'med', S.medLoading, loadMedia);
  }
  // The list was fetched once and stayed until the window was loaded anew: what the creator added never showed at a
  // member's open page, nor after coming back to it (found by the Mac session, 25.12.). As with the crew's list
  // (crewLoaded): fetched again when the page is opened and when the app's state says something about the crew
  // changed (without a server: every exchange); what is shown stays until the new list is there. No timer.
  if ((S.medStale || M.sig !== crewSig(st)) && !S.medLoading) loadMedia(st);
  if (!S.medTips) { // what the first crew uses, as names and links only (mediatips.json); fetched once
    S.medTips = {};
    fetch('mediatips.json').then((r) => (r.ok ? r.json() : {})).then((j) => { S.medTips = j || {}; if (S.ap === 'med') refresh(true); }).catch(() => {});
  }
  if (!S.std0) { // the starter pack's list (titles, authors, licences), from the app itself; fetched once
    S.std0 = {};
    api('GET', '/api/std').then((j) => { S.std0 = j && j.lists ? j : {}; if (S.ap === 'med') refresh(true); });
  }
  const d = M.d, out = [], X = medStd(M);
  // Three tabs (design 154; nixny, 27.12.: sounds and GIFs apart): sounds, GIFs, sayings. Sounds and GIFs have the two
  // halves under each other; in every tab at most one card is open, and in it one playlist or stage.
  S.fold = S.fold || {};
  S.medOpen = S.medOpen || { sounds: '', gifs: '', lines: '' };
  S.medIn = S.medIn || {};
  S.medOut = S.medOut || new Set();
  const tab = MED_TABS.some((x) => x[0] === S.medTab) ? S.medTab : 'sounds';
  out.push(h('div', { class: 'tabkopf' }, h('div', { class: 'subtabs', role: 'tablist' }, ...MED_TABS.map(([k, name]) => h('button', { type: 'button', role: 'tab', class: k === tab ? 'on' : null,
    'aria-selected': String(k === tab), onclick: async () => {
      if (k === tab) return;
      S.medTab = k;
      medFold();
      medStop();
      await refresh();
      const am = document.querySelector('.amain');
      if (am) am.scrollTop = 0;
      const on = document.querySelector('.subtabs .on'); // the page was drawn anew: the keyboard stays on the tab
      if (on) on.focus({ preventScroll: true });
    } }, t(name))))));
  // Under the tabs two fields of one size: the switch for what the app brings to this tab, and the space the crew's own
  // files take (nixny, 28.12.: both got lost in the corner beside the heading and the tabs).
  out.push(h('div', { class: 'medfeld' }, medStandard(st, M, tab), medSpace(d)));
  const off = M.std || {};
  // A crew server from before the starter pack: said once, so nobody looks for what it cannot show yet.
  if (d.standard === undefined && crewMode(st) === 'server') out.push(h('p', { class: 'stdaus' }, ic('warn', 's'), h('span', {}, t('media.server_old'))));
  const themes = d.themes || [];
  if (tab === 'lines') {
    for (const th of themes) {
      const groups = M.lines.filter((g) => (MED_LINES[th.group] || []).includes(g.group));
      if (groups.length) out.push(medLines(st, th.group, groups, M.adm, off.lines));
    }
    return out;
  }
  const staged = themes.some((th) => (th.lists || []).some((l) => l.id.startsWith('gif:'))); // false: a crew server from before the stages
  if (tab === 'gifs' && staged && M.adm) out.push(h('p', { class: 'hlp gifrat' }, h('b', {}, t('media.own_best') + ' '), t('media.own_best_text', { max: GIF_MAX })));
  for (const th of themes) {
    out.push(h('h3', { class: 'h3 halb' }, t('theme.group.' + th.group)));
    const lists = th.lists || [];
    if (tab === 'sounds') {
      if (th.prefix) out.push(medPlaylistCard(st, M, th, X));
      for (const l of lists) if (l.kind !== 'gif') out.push(medSoundCard(st, M, l, X));
    } else if (staged) {
      for (const g of GIF_GROUPS.filter((x) => x.half === th.group)) {
        const stages = g.stages.filter((y) => lists.some((l) => l.id === 'gif:' + y));
        if (stages.length) out.push(medGifCard(st, M, g, stages, X));
      }
    } else {
      for (const l of lists) if (l.kind === 'gif') out.push(medSoundCard(st, M, l, X));
    }
  }
  if (tab === 'gifs' && staged && M.adm) out.push(medNoPlace(st, M, X));
  // The licences ask to say that a work was changed (CC BY): once per tab, under everything.
  if (X.on[tab]) out.push(h('p', { class: 'hlp' }, t('media.std_changed')));
  return out;
}

// stdOff reads which of the app's own things a crew switched off: {sounds, gifs, lines}, true for off (nixny, 28.12.: a
// switch for each tab). undefined: no crew, or a server that does not know the setting. A server that knows only the
// one switch for all of it says no_standard; one says so (one) then, and no switch is shown: it would take the switch of
// one tab for all three.
function stdOff(c) {
  if (!c || (!c.std_off && c.no_standard === undefined)) return undefined;
  const off = (k) => (c.std_off ? c.std_off.includes(k) : !!c.no_standard);
  return { sounds: off('sounds'), gifs: off('gifs'), lines: off('lines'), one: !c.std_off };
}

// medStandard is a tab's field for what the app brings along to it (nixny, 27.12.: "alle standartsachen auszumachen …
// aus und an beides mit doppelter bestätigung", for the whole crew; 28.12.: each tab its own): sounds and songs with the
// app's built-in tones; GIFs with its animation; the reading of standard lines. The creator switches, asked either way
// (once, the answer held); members see how it stands. The click itself changes nothing: the switch moves when the
// crew's setting did.
function medStandard(st, M, part) {
  if (!M.std || M.std.one) return '';
  const isOff = M.std[part], way = isOff ? 'on' : 'off', alone = crewMode(st) === 'solo', what = t('std.' + part);
  const text = h('span', {}, h('b', {}, what), h('small', {}, t('std.' + part + (isOff ? '_off' : '_on')) + (M.adm ? '' : ' ' + t('std.member'))));
  const state = h('em', {}, t(isOff ? 'std.state_off' : 'std.state_on'));
  if (!M.adm) return h('div', { class: 'tgl' + (isOff ? ' aus' : '') }, text, state);
  const inp = h('input', { type: 'checkbox', role: 'switch', checked: !isOff, id: 'medstd', 'aria-label': what }); // its id: the dialog gives the focus back to it, also when the page was drawn anew
  let busy = false;
  inp.onclick = async (e) => {
    e.preventDefault();
    if (busy) return;
    busy = true;
    const list = isOff ? null : ['std.' + part + '_l1', alone ? '' : 'std.off_l2', 'std.off_l3'].filter(Boolean).map((k) => t(k));
    if (await dialog({ title: t('std.' + way + '_title', { what }), text: t('std.' + part + '_' + way + '_text'), list, ok: t('std.' + way + '_btn'), hold: true })) await medAct(st, '/api/v2/crew/standard', { part, off: !isOff }, t('std.now_' + way, { what }));
    busy = false;
  };
  return h('label', { class: 'tgl' + (isOff ? ' aus' : '') }, text, state, inp, h('i', { 'aria-hidden': 'true' }));
}

// medSpace is the field beside it: how much of the crew's space its own files take.
function medSpace(d) {
  const bar = h('i');
  bar.style.width = (d.quota ? Math.min(100, Math.round(d.used / d.quota * 100)) : 0) + '%'; // data: how full the storage is (allowed exception)
  return h('div', { class: 'platzda' }, h('b', {}, t('media.space')), h('em', {}, t('media.space_used', { used: medBytes(d.used), quota: medBytes(d.quota) })),
    h('span', { class: 'bar' }, bar), h('small', {}, t('media.space_own')));
}

// ── The media page's cards (design 154) ──
const MED_TABS = [['sounds', 'media.tab.sounds'], ['gifs', 'media.tab.gifs'], ['lines', 'lines.title']];
const GIF_MAX = 3; // places of a stage, the crew's own and the standard ones together (nixny, 27.12.: "Ja, überall 3")
// The occasions a GIF comes with (those with a song), two of them in stages as version 1 had them.
const GIF_GROUPS = [
  { id: 'tod100', half: 'deaths', icon: 'tod', stages: ['tod100', 'tod400', 'tod700'] },
  { id: 'tod69', half: 'deaths', icon: 'siegel', stages: ['tod69'] },
  { id: 'tod35', half: 'deaths', icon: 'tod', stages: ['tod35'], some: true },
  { id: 'crew250', half: 'deaths', icon: 'crew', stages: ['crew250'] },
  { id: 'level', half: 'good', icon: 'level', stages: ['level15', 'level60', 'level85', 'level95'] },
  { id: 'akt', half: 'good', icon: 'akt', stages: ['akt'] },
  { id: 'serie', half: 'good', icon: 'map', stages: ['serie'] },
];
const LICENCE = { 'CC0-1.0': 'CC0', 'CC-BY-4.0': 'CC BY 4.0', 'CC-BY-3.0': 'CC BY 3.0' };
const medLang = () => (S.lang === 'de' ? 'de' : 'en');
const stdFile = (id) => ((S.std0 || {}).files || {})[id] || { title: {} };
const stdTitle = (id) => stdFile(id).title[medLang()] || stdFile(id).title.en || id;
const stdBy = (id) => t('media.by_std', { author: stdFile(id).author || '', licence: LICENCE[stdFile(id).licence] || t('media.public_domain') });
const stdSound = (id) => ({ id: 'std:' + id, name: stdTitle(id), src: '/std/' + encodeURIComponent(id) + '.mp3' });
const hasText = (k) => !!(S.dict[k] || S.fallback[k]);
const gifStageName = (y) => (hasText('gifs.stage.' + y) ? t('gifs.stage.' + y) : t('gifs.' + ((GIF_GROUPS.find((g) => g.stages.includes(y)) || {}).id || y)));

// medStd sorts the starter pack for this crew: at[list] are the standard files that play in a list, out[list] those
// the crew took out of it, names[list] a standard playlist's name. The crew's changes come with its media
// (d.standard: id → "" for taken out, or the stage a GIF was put into); without that field the server is from before
// the pack. What the crew switched off does not show.
function medStd(M) {
  const at = {}, out = {}, names = {}, lists = (S.std0 || {}).lists || [], changed = M.d.standard;
  const has = !!changed && lists.length > 0, off = M.std || {}, on = { sounds: has && !off.sounds, gifs: has && !off.gifs };
  for (const L of lists) {
    if (L.name) names[L.slot] = L.name[medLang()] || L.name.en;
    if (!on[L.slot.startsWith('gif:') ? 'gifs' : 'sounds']) continue;
    for (const id of L.items) {
      const place = id in changed ? changed[id] : L.slot;
      if (place) (at[place] = at[place] || []).push(id); else (out[L.slot] = out[L.slot] || []).push(id);
    }
  }
  return { on, at, out, names };
}

// medFold folds the media page's cards, and everything in them: whenever one leaves the page or changes its tab, so it
// always starts folded, as after the app's start (nixny, 28.12.).
function medFold() {
  S.medOpen = S.medIn = S.medOut = S.linesOpen = null;
  for (const k of Object.keys(S.fold || {})) if (k.startsWith('tips-')) delete S.fold[k];
}

// medKlapp: only one open. What is opened stays under the mouse though something above it folds (design: klapp()).
const medKlapp = (key, act) => async (e) => {
  e.preventDefault();
  const y = e.currentTarget.getBoundingClientRect().top;
  act();
  medStop();
  await refresh();
  const am = document.querySelector('.amain'), n = document.querySelector('[data-k="' + key + '"]');
  if (!am || !n) return;
  am.scrollTop += n.getBoundingClientRect().top - y;
  const up = n.getBoundingClientRect().top - am.getBoundingClientRect().top;
  if (up < 0) am.scrollTop += up - 12;
  n.focus({ preventScroll: true });
  // What was just opened lights up once, like the dashboard's cards when a page changes (nixny, 28.12.). The class goes
  // with the next drawing.
  if (n.getAttribute('aria-expanded') === 'true') n.closest('.zu').classList.add('auflicht');
  else if (n.matches('details[open]>summary')) n.closest('.pool').classList.add('auflicht');
};
// medCard is a card of a tab: its head opens it and closes the tab's other one; under the head stands when it plays
// and how likely, also while it is closed (nixny, 24.12.). ontoggle marks it as keeping its own state (uiKeep).
const medCard = (tab, id, icon, title, count, when, odds) => h('section', { class: 'card pool' },
  h('details', { class: 'adv', open: S.medOpen[tab] === id || null, ontoggle: () => {} },
    h('summary', { 'data-k': id, onclick: medKlapp(id, () => { S.medOpen[tab] = S.medOpen[tab] === id ? '' : id; }) }, ic(icon, 's'), h('span', {}, title), h('em', {}, count),
      h('dl', { class: 'wann' }, h('dt', {}, t('media.when')), h('dd', {}, when), h('dt', {}, t('media.odds')), h('dd', {}, odds)))));
// medHead is the head of a playlist or stage inside a card: one of them is open.
const medHead = (card, id, name, count) => {
  const open = S.medIn[card] === id;
  return h('button', { class: 'zkopf', type: 'button', 'aria-expanded': String(open), 'data-k': card + '/' + id, onclick: medKlapp(card + '/' + id, () => { S.medIn[card] = open ? '' : id; }) }, h('b', {}, name), h('em', {}, count));
};

// medStdRow is a clip of the starter pack in a list: who made it and under which licence, as a link to where it is
// from (that is the credit the licences ask for, in the app itself). The bin takes it out, it is not deleted.
function medStdRow(st, M, id, label) {
  const f = stdFile(id), m = stdSound(id);
  return h('div', { class: 'clip' }, label ? h('span', { class: 'pos' }, label) : '',
    h('button', { class: 'play' + ((S.medPlay || {}).id === m.id ? ' on' : ''), 'data-clip': m.id, 'aria-label': t('media.listen', { name: m.name }), onclick: () => medPlay(m) }, ic('play', 's')),
    h('div', { class: 'cf' }, h('b', {}, m.name), h('span', {}, f.secs ? medNum(f.secs, 1) + ' s · ' : '', h('a', { class: 'lnk', href: f.source || null, target: '_blank', rel: 'noopener noreferrer' }, stdBy(id)))),
    h('div', { class: 'ca' }, ...(M.adm ? [h('button', { class: 'btn ter', onclick: () => medAct(st, '/api/v2/crew/media/test', { id: m.id }, t('media.tested')) }, t('media.test')),
      h('button', { class: 'del', 'aria-label': t('media.delete_named', { name: m.name }), onclick: () => medAct(st, '/api/v2/crew/media/standard', { ids: [id], out: true }) }, ic('papierkorb', 's'))] : [])));
}

// medTaken: what the crew took out of a list, folded at its end; back one by one or all at once, into the old order.
function medTaken(st, M, key, ids, one) {
  if (!ids.length || !M.adm) return '';
  const open = S.medOut.has(key), back = (list) => medAct(st, '/api/v2/crew/media/standard', { ids: list });
  return h('div', { class: 'heraus' }, h('button', { class: 'kopf', type: 'button', 'aria-expanded': String(open), onclick: () => { if (open) S.medOut.delete(key); else S.medOut.add(key); refresh(); } }, t(open ? 'media.taken_hide' : 'media.taken_show', { n: ids.length })),
    open ? h('section', { class: 'plst' }, !one && ids.length > 1 ? h('div', { class: 'vorzeile' }, h('button', { class: 'btn ter', onclick: () => back(ids) }, t('media.restore_all'))) : '',
      ...ids.map((id) => { const m = stdSound(id); return h('div', { class: 'clip' }, h('button', { class: 'play' + ((S.medPlay || {}).id === m.id ? ' on' : ''), 'data-clip': m.id, 'aria-label': t('media.listen', { name: m.name }), onclick: () => medPlay(m) }, ic('play', 's')),
        h('div', { class: 'cf' }, h('b', {}, m.name), h('span', {}, stdBy(id))), h('div', { class: 'ca' }, h('button', { class: 'btn ter', onclick: () => back([id]) }, t('lines.restore')))); })) : '');
}

// medSoundCard is a list of sounds or songs: the pack's clips the crew kept, then its own, then what it took out.
// The song for the 69th death is one: the crew's own stands for the standard one, which comes back by itself when
// the own one goes (the infrastructure session's rule). Also a pool of GIFs on a crew server from before the stages.
function medSoundCard(st, M, l, X) {
  const gif = l.kind === 'gif', one = l.mode === 'one', tab = gif ? 'gifs' : 'sounds';
  const files = M.d.media.filter((m) => m.slot === l.id).sort((a, b) => b.created - a.created);
  const std = one && files.length ? [] : X.at[l.id] || [], n = std.length + files.length;
  const card = medCard(tab, l.id, MED_ICON[l.id] || 'ton', t('slot.' + l.id), n ? t(gif ? 'media.n_gifs' : 'media.n_files', { n }) : t('media.none'), t('slot.' + l.id + '.when'), t('slot.' + l.id + '.odds'));
  if (S.medOpen[tab] !== l.id) return card;
  if (!n && !one) card.append(h('p', { class: 'leer' }, t(gif ? 'media.empty_gif' : (M.std || {}).sounds ? 'media.empty_off' : 'media.empty_sound')));
  const sec = medList(st, l, files, M.adm);
  sec.prepend(...std.map((id) => medStdRow(st, M, id)));
  card.append(sec, medTaken(st, M, l.id, one && files.length ? [] : X.out[l.id] || [], one), ...(M.adm && !gif ? medTips(l.id) : []));
  return card;
}

// medDropList deletes a whole playlist at once (nixny, 31.12.): the crew's own files for good, so it asks first; what the
// app brings is only taken out of it and can come back. One file after the other, as a server from before knows no more.
async function medDropList(st, name, files, std) {
  if (!await dialog({ danger: true, title: t('media.drop_title', { name }), text: t('media.drop_text', { n: files.length }) + (std.length ? ' ' + t('media.drop_std', { n: std.length }) : ''), ok: t('media.drop_list') })) return;
  if (S.med) S.med.newList = ''; // one that was just made goes with its files
  msg(t('media.dropping'), 'busy');
  let r = null, n = 0;
  for (const m of files) {
    r = await crewApi('POST', '/api/v2/crew/media/delete', { id: m.id });
    if (!r.ok && (r.data || {}).error !== 'not_found') break; // somebody else took it away meanwhile: gone is gone
    n++;
  }
  if (n === files.length && std.length) r = await crewApi('POST', '/api/v2/crew/media/standard', { ids: std, out: true });
  await loadMedia(st);
  if (n < files.length || (std.length && !r.ok)) msg(t('media.drop_partly', { n, of: files.length }) + ' ' + crewErr(r), true);
  else msg(t('media.drop_done', { name }));
}

// medPlaylistCard is a half's playlists ("streak:<name>", "mapserie:<name>"): the pack's, with the crew's own clips
// after the standard ones, then the crew's own playlists, and the field for a new one. One of them is open.
function medPlaylistCard(st, M, th, X) {
  const pre = th.prefix, d = M.d;
  const stdSlots = Object.keys(X.names).filter((x) => x.startsWith(pre + ':'));
  const own = [...new Set(d.media.filter((m) => m.slot.startsWith(pre + ':')).map((m) => m.slot))];
  if (M.newList && M.newList.startsWith(pre + ':') && !own.includes(M.newList)) own.push(M.newList);
  const slots = [...stdSlots.filter((x) => X.on.sounds || own.includes(x)), ...own.filter((x) => !stdSlots.includes(x)).sort()];
  const filesOf = (x) => d.media.filter((m) => m.slot === x).sort((a, b) => a.name.localeCompare(b.name));
  const live = slots.filter((x) => (X.at[x] || []).length + filesOf(x).length).length;
  const card = medCard('sounds', pre, MED_ICON[pre], t('slot.' + pre), live ? t('media.n_playlists', { n: live }) : t('media.none'), t('slot.' + pre + '.when'), t('slot.' + pre + '.odds'));
  if (S.medOpen.sounds !== pre) return card;
  if (!slots.length) card.append(h('p', { class: 'leer' }, t((M.std || {}).sounds ? 'media.empty_off' : 'media.empty_sound')));
  const first = pre === 'mapserie' ? 10 : 2, what = t(first === 10 ? 'media.step_map' : 'media.step_death');
  for (const x of slots) {
    const std = X.at[x] || [], files = filesOf(x), n = std.length + files.length;
    const sec = h('section', { class: 'plst zu' }, medHead(pre, x, X.names[x] || x.split(':')[1], n ? t('media.n_files', { n }) : t((X.out[x] || []).length ? 'media.taken_out' : 'media.none')));
    if (S.medIn[pre] === x) {
      const label = (i) => t(n > 1 && i === n - 1 ? 'media.step_last' : 'media.step', { n: first + i, what });
      if (n) sec.append(h('div', { class: 'vorzeile' }, n > 1 ? h('button', { class: 'btn ter', onclick: () => medPlayAll([...std.map(stdSound), ...files]) }, t('media.listen_all')) : '',
        M.adm && std.length ? h('button', { class: 'btn ter', onclick: () => medAct(st, '/api/v2/crew/media/standard', { ids: std, out: true }) }, t('media.all_out')) : '',
        M.adm && files.length ? h('button', { class: 'btn ter', onclick: () => medDropList(st, X.names[x] || x.split(':')[1], files, std) }, ic('papierkorb', 's'), t('media.drop_list')) : ''));
      sec.append(...std.map((id, i) => medStdRow(st, M, id, label(i))));
      sec.append(...medList(st, { id: x, kind: 'sound', mode: 'playlist' }, files, M.adm, '', std.length).childNodes, medTaken(st, M, x, X.out[x] || []));
    }
    card.append(sec);
  }
  if (M.adm) {
    const nl = { v: '' };
    card.append(h('div', { class: 'thfoot' }, h('div', { class: 'fld' }, h('label', { for: 'newpl-' + pre }, t('media.new_playlist')),
      h('input', { id: 'newpl-' + pre, class: 'inp', maxlength: 30, oninput: (e) => { nl.v = e.target.value; } })),
    h('button', { class: 'btn sec', onclick: () => {
      const name = nl.v.trim();
      if (!/^[\p{L}\p{N} _.\-]{1,30}$/u.test(name)) return msg(t('media.playlist_name'), true);
      M.newList = pre + ':' + name;
      S.medIn[pre] = M.newList;
      document.getElementById('newpl-' + pre).value = ''; // used: the field is drawn empty again (uiKeep)
      refresh();
    } }, ic('musik', 's'), t('media.add_playlist')), h('p', {}, t('media.order_hint'))), ...medTips(pre));
  }
  return card;
}

// medPic is a GIF's picture in its field: of the pack from the app, of the crew from its files, or from Giphy.
function medPic(ref, m) {
  const img = new Image(); // .film fills its field (crew.css), also while the window is dragged
  img.className = 'film';
  img.alt = '';
  const field = h('div', { class: 'feld' }, img), gone = () => { img.replaceWith(ic('bild')); };
  if (ref) img.src = '/std/' + encodeURIComponent(ref) + '.webp';
  else (m.giphy ? giphyPic(m.giphy, ['200.gif', '200w.gif']) : medBlob(m.url)).then((u) => { img.src = u; }).catch(gone); // data: the GIF itself
  img.onerror = gone;
  return field;
}
const medTile = (field, name, info, title, ...tools) => h('div', { class: 'pbild' }, field, h('b', {}, name), h('span', { class: 'qz', title: title || null }, info), tools.length ? h('div', { class: 'ca' }, ...tools) : '');

// medPlaces are the three places of a stage: the crew's own GIFs, then the pack's, then the ways into a free place,
// a file of one's own first (nixny, 27.12.: own uploads are better, they lie with every player beforehand). The bin
// takes a GIF out of the stage, it then lies in "without a place"; nothing is deleted here.
function medPlaces(st, M, stage, X) {
  const slot = 'gif:' + stage, own = M.d.media.filter((m) => m.slot === slot).sort((a, b) => a.created - b.created), std = X.at[slot] || [];
  const test = (id, name) => h('button', { class: 'btn ter', 'aria-label': name + ': ' + t('media.test'), onclick: () => medAct(st, '/api/v2/crew/media/test', { id }, t('media.tested')) }, t('media.test_gif'));
  const bin = (name, act) => h('button', { class: 'del', 'aria-label': t('media.delete_named', { name }), onclick: act }, ic('papierkorb', 's'));
  const p = h('div', { class: 'platz' },
    ...own.map((m) => medTile(medPic('', m), m.name, m.giphy ? t('giphy.from') : m.by ? t('media.by', { name: m.by, date: medDay(m.created) }) : medDay(m.created), '',
      ...(M.adm ? [test(m.id, m.name), bin(m.name, () => medAct(st, '/api/v2/crew/media/update', { id: m.id, slot: 'gif:none' }))] : []))),
    ...std.map((id) => medTile(medPic(id), stdTitle(id), h('a', { class: 'lnk', href: stdFile(id).source || null, target: '_blank', rel: 'noopener noreferrer' }, stdBy(id)), stdBy(id),
      ...(M.adm ? [test('std:' + id, stdTitle(id)), bin(stdTitle(id), () => medAct(st, '/api/v2/crew/media/standard', { ids: [id], out: true }))] : []))));
  if (M.adm && own.length + std.length < GIF_MAX) {
    const l = { id: slot, kind: 'gif', mode: 'gifs' }, add = medFile(st, l, '');
    p.append(h('div', { class: 'pbild frei' }, h('div', { class: 'addclip', role: 'button', tabindex: '0', onclick: () => add.querySelector('input').click(),
      onkeydown: (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); add.querySelector('input').click(); } } }, ic('upload', 's'), h('span', {}, h('b', {}, t('media.add_gif')), ' ' + t('media.limits_gif')), add),
    medLinkWay(st, l, own)));
  }
  return p;
}

// medGifCard is an occasion's GIFs: one stage, or several of which one is open.
function medGifCard(st, M, g, stages, X) {
  const n = (y) => M.d.media.filter((m) => m.slot === 'gif:' + y).length + (X.at['gif:' + y] || []).length;
  const many = stages.length > 1, first = n(stages[0]);
  const odds = many ? t('media.odds_stage') : first ? t(g.some ? 'media.odds12_n' : 'media.odds_n', { n: first }) : t('media.empty_gif');
  const card = medCard('gifs', g.id, g.icon, t('gifs.' + g.id), many ? t('media.n_stages', { n: stages.length }) : first ? t('media.n_of', { n: first, of: GIF_MAX }) : t('media.stage_empty'), t('gifs.' + g.id + '.when'), odds);
  if (S.medOpen.gifs !== g.id) return card;
  if (!many) { card.append(h('div', { class: 'einzeln' }, medPlaces(st, M, stages[0], X))); return card; }
  for (const y of stages) card.append(h('section', { class: 'plst zu' }, medHead(g.id, y, gifStageName(y), n(y) ? t('media.n_of', { n: n(y), of: GIF_MAX }) : t('media.stage_empty')), S.medIn[g.id] === y ? medPlaces(st, M, y, X) : ''));
  return card;
}

// medNoPlace is what has no place: GIFs taken out of a stage, and what found none when the crew moved to stages.
// They do not play and never go by themselves. The creator puts one into a stage with room, and deletes an own one
// here and only here. The crew's own on top, the pack's folded below.
function medNoPlace(st, M, X) {
  const own = M.d.media.filter((m) => m.slot === 'gif:none').sort((a, b) => a.created - b.created);
  const std = Object.entries(X.out).filter(([slot]) => slot.startsWith('gif:')).flatMap(([, ids]) => ids);
  if (!own.length && !std.length) return '';
  const stages = (M.d.themes || []).flatMap((th) => th.lists || []).filter((l) => l.id.startsWith('gif:')).map((l) => l.id.slice(4));
  const free = stages.filter((y) => M.d.media.filter((m) => m.slot === 'gif:' + y).length + (X.at['gif:' + y] || []).length < GIF_MAX);
  const into = (name, act) => (M.adm ? [h('select', { 'aria-label': name + ': ' + t('media.place_in'), disabled: !free.length, onchange: (e) => { if (e.target.value) act('gif:' + e.target.value); } },
    h('option', { value: '' }, t(free.length ? 'media.place_in' : 'media.place_none')), ...free.map((y) => h('option', { value: y }, gifStageName(y))))] : []);
  const fld = (tile) => { const ca = tile.querySelector('.ca'); if (ca) ca.classList.add('fld'); return tile; };
  const show = S.medOut.has('gif:none');
  return h('section', { class: 'card pool', id: 'ohneplatz' }, h('div', { class: 'skopf' }, ic('bild', 's'), h('b', {}, t('media.no_place')), h('em', {}, t('media.n_gifs', { n: own.length + std.length }))),
    h('p', { class: 'hlp' }, t('media.no_place_text')),
    own.length ? h('div', { class: 'platz' }, ...own.map((m) => fld(medTile(medPic('', m), m.name, m.giphy ? t('giphy.from') : m.by ? t('media.by', { name: m.by, date: medDay(m.created) }) : medDay(m.created), '',
      ...into(m.name, (slot) => medAct(st, '/api/v2/crew/media/update', { id: m.id, slot })),
      ...(M.adm ? [h('button', { class: 'del', 'aria-label': t('media.delete_named', { name: m.name }), onclick: () => medAct(st, '/api/v2/crew/media/delete', { id: m.id }, t('media.deleted')) }, ic('papierkorb', 's'))] : []))))) : '',
    std.length ? h('div', { class: 'heraus' }, h('button', { class: 'kopf', type: 'button', 'aria-expanded': String(show), onclick: () => { if (show) S.medOut.delete('gif:none'); else S.medOut.add('gif:none'); refresh(); } }, t(show ? 'media.no_place_std_hide' : 'media.no_place_std', { n: std.length })),
      show ? h('div', { class: 'platz' }, ...std.map((id) => fld(medTile(medPic(id), stdTitle(id), stdBy(id), stdBy(id), ...into(stdTitle(id), (slot) => medAct(st, '/api/v2/crew/media/standard', { ids: [id], slot })))))) : '') : '');
}

// medRule says in two short rows when a pool plays and how likely (texts <key>.when and <key>.odds). It is part of the
// card's head, so the light under the mouse covers it too and a press on it opens the card (nixny, 26.12.: "hier das
// hover sieht bugged aus").
const medRule = (key) => h('dl', { class: 'wann' }, h('dt', {}, t('media.when')), h('dd', {}, t(key + '.when')), h('dt', {}, t('media.odds')), h('dd', {}, t(key + '.odds')));

// medTips: what the first crew puts into this pool, each as a link the system's browser opens (nixny, 25.12.:
// "vorschläge als link zu youtube oder zu giphy je nach dem"): a GIF to its page on Giphy, a song or sound to a search
// on YouTube for its name, or for the entry's own term (q) where the name describes rather than names. A search
// cannot lead nowhere when a video goes. The app itself fetches nothing of it and nothing ships with the app: every
// crew gets its own files (nixny, 24.12.). It folds out as the card's own children, like the card itself (fold): the
// rules for a card's rows hold for it.
function medTips(key) {
  const tips = (S.medTips || {})[key] || [];
  if (!tips.length) return [];
  const lang = S.lang === 'de' ? 'de' : 'en';
  const gif = tips.some((x) => x.id);
  if (gif) return []; // the first crew's GIFs on Giphy: no longer offered, the pack brings free ones (design 154)
  const id = 'tips-' + key, open = !!S.fold[id];
  const head = h('details', { class: 'adv', open: open || null, ontoggle: (e) => { if (e.target.open !== open) { S.fold[id] = e.target.open; refresh(); } } },
    h('summary', {}, t(gif ? 'giphy.tips' : 'media.tips', { n: tips.length })));
  if (!open) return [head];
  return [head, h('p', { class: 'hlp' }, t(gif ? 'media.tips_gif' : 'media.tips_how')), gif ? '' : h('p', { class: 'hlp' }, t('media.tips_times')),
    h('ul', { class: 'tips' + (gif ? ' gifs' : '') }, ...tips.map((x) => {
      const o = typeof x === 'string' ? { de: x, en: x } : x, name = o[lang] || o.en || '';
      const href = o.id ? 'https://giphy.com/gifs/' + encodeURIComponent(o.id) : 'https://www.youtube.com/results?search_query=' + encodeURIComponent(o.q || name);
      return h('li', {}, h('a', { class: 'lnk', href, target: '_blank', rel: 'noopener noreferrer', title: t(o.id ? 'media.tips_open' : 'media.tips_search') }, name));
    }))];
}

// medList is one list (design .plst): its clips with play, test, remove, and the add field. A playlist has a head
// with its name and says at each clip when it comes ("2. Tod"; the last one repeats); a pool's list stands under the
// pool's own head.
function medList(st, l, files, adm, title, off = 0) {
  const gif = l.kind === 'gif';
  const sec = h('section', { class: 'plst' + (l.mode === 'playlist' ? '' : ' nolab') },
    title ? h('div', { class: 'plh' }, h('b', {}, title), h('span', {}, t('media.n_files', { n: files.length }))) : '');
  const first = l.id.startsWith('mapserie:') ? 10 : 2; // the step of clip 1 (triggers: clip n for the n-th step)
  const all = off + files.length; // off: the standard clips before them (medPlaylistCard)
  const step = (i) => t(all > 1 && off + i === all - 1 ? 'media.step_last' : 'media.step', { n: first + off + i, what: t(first === 10 ? 'media.step_map' : 'media.step_death') });
  files.forEach((m, i) => {
    let play;
    let gone = null; // a GIF on Giphy that does not load (design: the row is .fehlt and says so)
    if (gif && m.giphy) {
      // The crew keeps this GIF by its id on Giphy; the picture comes from there (nixny, 27.12.: "wie in 1.0").
      play = h('button', { class: 'gthumb', 'aria-label': m.name });
      gone = h('span');
      giphyPic(m.giphy, ['200w.gif']).then((u) => { play.style.backgroundImage = 'url("' + u + '")'; }) // data: the GIF itself
        .catch(() => { play.append(ic('bild')); gone.textContent = ' · ' + t('giphy.gone'); const row = play.closest('.clip'); if (row) row.classList.add('fehlt'); });
    } else if (gif) {
      play = h('button', { class: 'gthumb', 'aria-label': m.name });
      medBlob(m.url).then((u) => { play.style.backgroundImage = 'url("' + u + '")'; }).catch(() => {}); // data: the GIF itself
    } else {
      play = h('button', { class: 'play' + ((S.medPlay || {}).id === m.id ? ' on' : ''), 'data-clip': m.id, 'aria-label': t('media.listen', { name: m.name }), onclick: () => medPlay(m) }, ic('play', 's'));
    }
    const info = [m.giphy ? t('giphy.from') + ' · ' : '', m.seconds ? medNum(m.seconds, 1) + ' s · ' : '', m.by ? t('media.by', { name: m.by, date: medDay(m.created) }) : medDay(m.created), m.blocked ? ' · ' + t('media.blocked') : '', gone || ''];
    const tools = [];
    if (adm) {
      tools.push(
        h('button', { class: 'btn ter', onclick: () => medAct(st, '/api/v2/crew/media/test', { id: m.id }, t('media.tested')) }, t('media.test')),
        h('button', { class: 'del', 'aria-label': t('media.delete_named', { name: m.name }), onclick: () => medAct(st, '/api/v2/crew/media/delete', { id: m.id }, t('media.deleted')) }, ic('papierkorb', 's')));
    }
    if (crewMode(st) === 'server' && !m.giphy) tools.push(h('button', { class: 'btn ter', onclick: async () => { // reports go to the server's operator (a GIF on Giphy is no file of the server's)
      const reason = await dialog({ title: t('media.report'), text: t('media.report_prompt'), ok: t('media.report'), input: { label: t('media.report_reason'), match: null } });
      if (reason === false) return;
      const res = await crewApi('POST', '/api/v2/media/report', { id: m.id, reason });
      msg(res.ok ? t('media.reported') : crewErr(res), !res.ok);
    } }, t('media.report')));
    sec.append(h('div', { class: 'clip' }, l.mode === 'playlist' ? h('span', { class: 'pos' }, step(i)) : '', play,
      h('div', { class: 'cf' }, h('b', {}, m.name), h('span', {}, ...info)), h('div', { class: 'ca' }, ...tools)));
  });
  if (adm) {
    const add = medFile(st, l, l.mode === 'one' && files.length ? files[0].id : '');
    const file = h('div', { class: 'addclip', role: 'button', tabindex: '0', onclick: () => add.querySelector('input').click(),
      onkeydown: (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); add.querySelector('input').click(); } } },
    ic('upload', 's'), h('span', {}, h('b', {}, l.mode === 'one' && files.length ? t('media.replace_one') : gif ? t('media.add_gif') : l.mode === 'playlist' ? t('media.add_clip') : t(l.kind === 'song' ? 'media.add_song' : 'media.add')),
      t(gif ? 'media.limits_gif' : 'media.limits_sound')), add);
    if (gif) sec.append(h('div', { class: 'gwege' }, file, medLinkWay(st, l, files))); // a crew server from before the stages: its two pools
    else sec.append(file);
  }
  return sec;
}

// ── GIFs on Giphy (nixny, 27.12.) ──
// A crew may keep GIFs that lie on Giphy, by their id only; every app shows the picture from Giphy itself, as version
// 1 did. The app does not search Giphy and uses none of its interfaces ("wir machen das per link ohne api"): the
// player finds a GIF in the browser and puts its link in.

// giphyPic fetches a GIF from Giphy by its id, in the first of the given versions Giphy has, and resolves to an address
// for this window. It is fetched and not named as a picture's address: for a GIF that is gone Giphy answers "not
// found" with a picture of its own, and that would be shown as if it were the GIF. The window keeps what it fetched
// for as long as Giphy says (a week), so only the first time needs the network. It rejects after ten seconds at most.
async function giphyPic(id, versions) {
  S.blobs = S.blobs || {};
  for (const v of versions) {
    const url = 'https://media.giphy.com/media/' + encodeURIComponent(id) + '/' + v;
    if (S.blobs[url]) return S.blobs[url];
    try {
      const r = await fetch(url, { signal: AbortSignal.timeout(10000), credentials: 'omit', referrerPolicy: 'no-referrer' });
      if (r.ok) return (S.blobs[url] = URL.createObjectURL(await r.blob()));
    } catch (e) { /* the next version, or none */ }
  }
  throw new Error('giphy.gone');
}

// medLinkWay is the way "paste a Giphy link" into a list of GIFs.
const medLinkWay = (st, l, files) => h('button', { type: 'button', class: 'addclip', id: 'glink-' + l.id, onclick: () => medGiphyLink(st, l, new Set(files.filter((m) => m.giphy).map((m) => m.giphy))) },
  ic('kette', 's'), h('span', {}, h('b', {}, t('giphy.link')), ' ' + t('giphy.link_sub')));

// medGiphyAdd puts GIFs into a pool by their ids on Giphy; the crew takes them or says why not.
async function medGiphyAdd(st, l, items, done) {
  const r = await crewApi('POST', '/api/v2/crew/media/giphy', { slot: l.id, items });
  // A crew server from before this could be done answers that it knows no such address: said as what it is.
  if (!r.ok) { msg(r.status === 404 || r.status === 405 ? t('giphy.server_old') : crewErr(r), true); await loadMedia(st); return false; }
  msg(r.data.added ? done : t('giphy.there'));
  await loadMedia(st);
  return true;
}

// medGiphyLink asks for a link to a GIF on Giphy and shows the GIF before it is added (design 154, .dlg.glink), as high
// as it stands on the overlay's card: a wrong link or a GIF that is gone is seen at once. The app reads the id from the
// link alone (core.GiphyID). The main button waits for the picture; what it waits for stands in the picture's place.
function medGiphyLink(st, l, has) {
  let found = null, turn = 0, timer = 0;
  const opener = document.activeElement;
  const scrim = h('div', { class: 'scrim on' });
  const close = () => { turn++; clearTimeout(timer); dlg.classList.remove('on'); scrim.classList.remove('on'); pageStill(); setTimeout(() => { dlg.remove(); scrim.remove(); }, 250); focusBack(opener); };
  const line = h('p', { class: 'hlp', role: 'status' });
  const say = (text) => { line.className = 'hlp' + (text ? ' gfehl' : ''); line.textContent = text || t('giphy.direct'); };
  const pic = h('div', { class: 'gbild' });
  const show = (cls, ...kids) => { pic.className = 'gbild' + cls; pic.replaceChildren(...kids); };
  const blank = () => show('', ic('bild'), h('span', {}, t('giphy.look')));
  const add = h('button', { class: 'btn pri', disabled: true, onclick: async () => {
    if (!found) return;
    add.disabled = true;
    if (await medGiphyAdd(st, l, [found], t('giphy.added'))) close(); else add.disabled = !found;
  } }, t('giphy.link_ok'));
  const bad = (text) => { field.setAttribute('aria-invalid', 'true'); say(text); };
  const look = async () => {
    clearTimeout(timer);
    const link = field.value.trim(), n = ++turn;
    found = null; add.disabled = true;
    field.removeAttribute('aria-invalid'); say('');
    if (!link) return blank();
    show(' gwart', h('span', {}, t('giphy.looking')));
    const r = await api('POST', '/api/giphy/id', { link });
    if (n !== turn) return; // the link was changed meanwhile, or the window closed
    if (r.error) { blank(); return bad(errText(r.error)); }
    const u = await giphyPic(r.id, ['200.gif', '200w.gif']).catch(() => '');
    if (n !== turn) return;
    if (!u) return show(' gfehl', ic('warn'), h('span', {}, errText('giphy.none'))); // a page without a GIF reads like a link with an id
    show('', h('img', { src: u, alt: r.name || t('giphy.from') }));
    if (has.has(r.id)) return bad(t('giphy.there'));
    found = { giphy: r.id, name: r.name || '' }; add.disabled = false;
  };
  const field = h('input', { id: 'glink', class: 'inp', inputmode: 'url', placeholder: 'https://giphy.com/gifs/…',
    oninput: (e) => { clearTimeout(timer); timer = setTimeout(look, e.inputType === 'insertFromPaste' ? 0 : 500); },
    onkeydown: (e) => { if (e.key === 'Enter') { e.preventDefault(); if (found) add.click(); else look(); } } });
  const dlg = h('div', { class: 'dlg glink', role: 'dialog', 'aria-modal': 'true', 'aria-label': t('giphy.link'), tabindex: '-1' },
    h('div', { class: 'dh' }, h('div', {}, h('h3', {}, t('giphy.link'))), h('button', { class: 'close', 'aria-label': t('ui.close'), onclick: close }, ic('x'))),
    h('div', { class: 'db' },
      h('div', { class: 'gz' }, h('p', {}, t('giphy.link_text')), h('a', { class: 'btn sec', href: 'https://giphy.com/', target: '_blank', rel: 'noopener noreferrer' }, t('giphy.browse'))),
      h('div', { class: 'fld' }, h('label', { for: 'glink' }, t('giphy.link_label')), field), line, pic),
    h('div', { class: 'df' }, add, h('button', { class: 'btn ter', 'data-klick': 'back', onclick: close }, t('ui.cancel'))));
  scrim.onclick = close;
  dlgKeys(dlg, close);
  say(''); blank();
  document.body.append(scrim, dlg);
  pageStill();
  requestAnimationFrame(() => { dlg.classList.add('on'); field.focus(); });
}

// ── Cutting a song before it is uploaded (nixny, 27.12.; the app's side: songcut.go) ──
// A chosen MP3 goes to the app first. For a download the first crew used, the app knows the times it took from it; a
// file that is too long or too big has to be cut anyway. Then a dialog shows the pieces, each with its start and end
// to listen to and to move, and what is uploaded are the pieces. Any other file is uploaded as it is, as before.

// medClock writes seconds as minutes:seconds ("1:28", "0:47,5"), as video players show them; medClockRead reads it
// back, also plain seconds. NaN for anything else.
const medClock = (s) => { const z = Math.round(s * 10), m = Math.floor(z / 600), r = (z - m * 600) / 10; return m + ':' + (r < 10 ? '0' : '') + String(r).replace('.', S.lang === 'de' ? ',' : '.'); };
const medClockRead = (v) => {
  const p = String(v).trim().replace(',', '.').split(':');
  if (p.length > 2 || p.some((x) => !/^\d+(\.\d+)?$/.test(x))) return NaN;
  return p.length === 2 ? Number(p[0]) * 60 + Number(p[1]) : Number(p[0]);
};

// medLimits: how long and how big a file of this list may be (the crew's limits, asked once).
async function medLimits(l) {
  const M = S.med;
  if (!M.lim) { const r = await crewApi('GET', '/api/v2/info'); M.lim = (r.ok && r.data.limits) || {}; }
  const song = l.kind === 'song';
  return { secs: M.lim[song ? 'song_seconds' : 'sound_seconds'] || 45, bytes: M.lim[song ? 'song_bytes' : 'sound_bytes'] || (song ? 4 : 2) * 1048576 };
}

// medCutDialog asks which pieces of the file to take: p is the app's answer about it (its length, the known times),
// one says the list holds a single file. It resolves to [[from, to, place], …] or to false.
function medCutDialog(file, p, lim, one) {
  return new Promise((resolve) => {
    const known = p.known, len = p.seconds;
    let rows = known ? known.clips.map((c, i) => ({ from: c[0], to: c[1], place: (known.order || [])[i] || 0 })) : [{ from: 0, to: Math.min(len, lim.secs, 30), place: 0 }];
    if (one) rows = rows.slice(0, 1);
    const url = URL.createObjectURL(file);
    const P = S.medCut = { audio: new Audio(url), row: -1 }; // one player for the dialog; S knows it
    const opener = document.activeElement;
    const scrim = h('div', { class: 'scrim on' });
    const okBtn = h('button', { class: 'btn pri' }, t('media.cut_ok'));
    const bad = h('p', { class: 'hlp err', role: 'status' });
    const noTime = (r) => Number.isNaN(r.from) || Number.isNaN(r.to);
    const why = (r) => (noTime(r) ? t('media.cut_bad_time') : !(r.to > r.from) ? t('media.cut_bad_order') : r.to - r.from > lim.secs + 0.05 ? t('media.cut_bad_long', { max: lim.secs }) : r.from >= len || r.to > len + 1 ? t('media.cut_bad_end', { len: medClock(len) }) : '');
    const stop = () => { P.audio.pause(); P.row = -1; mark(); };
    const mark = () => rows.forEach((r, i) => r.btn.classList.toggle('on', P.row === i));
    // check follows the typing: the lengths and the button at once. What is wrong is said when the field is left (say),
    // not at every half-typed number; a mistake that is gone takes its words along at once.
    const check = (say) => {
      const n = rows.findIndex((r) => why(r)), first = n < 0 ? '' : why(rows[n]);
      if (say || !first) bad.textContent = first && rows.length > 1 ? t('media.cut_clip', { n: n + 1 }) + ': ' + first : first;
      okBtn.disabled = !!first;
      rows.forEach((r) => {
        const x = why(r);
        r.len.textContent = x ? '–' : t('media.cut_secs', { s: (Math.round((r.to - r.from) * 10) / 10).toLocaleString(S.lang) });
        if (say || !x) r.inputs.forEach((f, k) => f.setAttribute('aria-invalid', String(!!x && (!noTime(r) || Number.isNaN([r.from, r.to][k])))));
      });
    };
    const play = (i) => {
      const again = P.row === i, r = rows[i];
      stop();
      if (again || why(r)) return;
      P.row = i;
      mark();
      P.audio.currentTime = r.from;
      P.audio.volume = loudness();
      P.audio.play().catch(() => { if (P.row === i) { stop(); msg(t('media.play_failed'), true); } });
    };
    P.audio.ontimeupdate = () => { if (P.row >= 0 && P.audio.currentTime >= rows[P.row].to) stop(); };
    P.audio.onended = stop;
    const close = (v) => {
      stop();
      P.audio.removeAttribute('src');
      URL.revokeObjectURL(url);
      S.medCut = null;
      dlg.classList.remove('on'); scrim.classList.remove('on'); pageStill();
      setTimeout(() => { dlg.remove(); scrim.remove(); }, 250);
      focusBack(opener);
      resolve(v);
    };
    const field = (r, key, word, label) => {
      const f = h('input', { class: 'inp', size: 6, inputmode: 'decimal', autocomplete: 'off', 'aria-label': label, value: medClock(r[key]),
        oninput: () => { r[key] = medClockRead(f.value); if (P.row >= 0) stop(); check(); },
        onchange: () => { if (r[key] >= 0) f.value = medClock(r[key]); check(true); } }); // "88" becomes "1:28"
      r.inputs.push(f);
      return h('label', {}, word, f);
    };
    const list = h('section', { class: 'plst nolab' }, ...rows.map((r, i) => {
      r.btn = h('button', { class: 'play', 'aria-label': t('media.cut_listen', { n: i + 1 }), onclick: () => play(i) }, ic('play', 's'));
      r.len = h('span');
      r.inputs = [];
      return h('div', { class: 'clip' }, r.btn, h('div', { class: 'cf' }, h('b', {}, rows.length > 1 ? t('media.cut_clip', { n: i + 1 }) : t('media.cut_one')), r.len),
        h('div', { class: 'ca' }, field(r, 'from', t('media.cut_start'), t('media.cut_from', { n: i + 1 })), field(r, 'to', t('media.cut_end'), t('media.cut_to', { n: i + 1 }))));
    }));
    const dlg = h('div', { class: 'dlg schnitt', role: 'dialog', 'aria-modal': 'true', 'aria-label': t('media.cut_title'), tabindex: '-1' },
      h('div', { class: 'dh' }, h('div', {}, h('h3', {}, t('media.cut_title')), h('p', { title: file.name }, file.name)), h('button', { class: 'close', 'aria-label': t('ui.close'), onclick: () => close(false) }, ic('x'))),
      h('div', { class: 'db' }, h('p', {}, t(!known ? 'media.cut_long' : rows.length > 1 ? 'media.cut_known_n' : 'media.cut_known', { max: lim.secs, n: rows.length })),
        known && known.note ? h('p', { class: 'hlp' }, ic('warn'), t('media.cut_note_' + known.note)) : '', list),
      h('div', { class: 'df' }, bad, okBtn, h('button', { class: 'btn ter', 'data-klick': 'back', onclick: () => close(false) }, t('ui.cancel'))));
    okBtn.onclick = () => close(rows.map((r) => [r.from, r.to, r.place]));
    scrim.onclick = () => close(false);
    dlgKeys(dlg, () => close(false));
    document.body.append(scrim, dlg);
    pageStill();
    check();
    requestAnimationFrame(() => { dlg.classList.add('on'); dlg.focus(); });
  });
}

// medPieces turns a chosen file into what is uploaded: the file itself, or the pieces cut from it. null: the player
// closed the dialog, or cutting failed (said in a message).
async function medPieces(st, l, file, one) {
  const whole = [{ body: file, name: file.name.replace(/\.[^.]+$/, ''), type: file.type || 'application/octet-stream', file: file.name }];
  if (l.kind === 'gif' || (!/\.mp3$/i.test(file.name) && file.type !== 'audio/mpeg')) return whole;
  const head = { 'X-PoeCrew-UI': SECRET };
  let p = null;
  try { p = await (await fetch('/api/media/probe?name=' + encodeURIComponent(file.name), { method: 'POST', headers: head, body: file })).json(); } catch (e) { /* the upload says what is wrong with it */ }
  if (!p || !p.mp3) return whole;
  const lim = await medLimits(l);
  if (!p.known && p.seconds <= lim.secs + 0.5 && file.size <= lim.bytes) return whole;
  const cuts = await medCutDialog(file, p, lim, one);
  if (!cuts) return null;
  const base = ((p.known || {}).title || whole[0].name).slice(0, 56), out = [];
  for (const [i, c] of cuts.entries()) {
    msg(t('media.cutting'), 'busy');
    let r = null;
    try { r = await fetch('/api/media/cut?' + new URLSearchParams({ from: c[0], to: c[1], fade: l.kind === 'song' ? '1' : '0' }), { method: 'POST', headers: head, body: file }); } catch (e) { /* said below */ }
    if (!r || !r.ok) { msg(t('err.media.cut_times'), true); return null; }
    // A place in a playlist shared with other downloads goes in front, so the names put the clips in order.
    const nn = String(c[2] || i + 1).padStart(2, '0');
    out.push({ body: await r.blob(), name: c[2] ? nn + ' ' + base : cuts.length > 1 ? base + ' ' + nn : base, type: 'audio/mpeg', file: file.name });
  }
  return out;
}

const BAD_FILE = ['file.too_big', 'file.type', 'file.empty', 'media.too_long', 'media.unreadable']; // the file's own fault, the next one may fit

// medFile is the hidden file field of a list: it uploads one or more files (several keep the order of their names);
// with replaces, the file takes the place of that one.
function medFile(st, l, replaces) {
  const input = h('input', { type: 'file', multiple: l.mode !== 'one', hidden: true, accept: l.kind === 'gif' ? '.gif,.webp,image/gif,image/webp' : '.mp3,.ogg,.opus,audio/*' });
  input.onclick = (e) => e.stopPropagation();
  input.onchange = async () => {
    const chosen = [...input.files].sort((a, b) => a.name.localeCompare(b.name));
    input.value = ''; // the same file can be chosen again (after a closed dialog)
    // What is uploaded: each file as it is, or the pieces cut from it (medPieces). The dialogs come first, one after
    // the other; closing one leaves everything as it was.
    const files = [];
    for (const f of chosen) {
      const pieces = await medPieces(st, l, f, l.mode === 'one');
      if (!pieces) return;
      files.push(...pieces);
    }
    // Several at once (design §91): a file that is there already is no fault, so all can be chosen again after a stop. A
    // file that does not fit is left out and the others go on; anything else stops the rest. The message names what is
    // missing. (24 files chosen, 20 arrived, and the list still said "empty"; found by the Mac session, 24.12.)
    const several = files.length > 1;
    let missing = [], done = 0, why = '';
    for (const [i, file] of files.entries()) {
      const q = new URLSearchParams({ kind: l.kind, slot: l.id, name: file.name.slice(0, 60) });
      if (replaces) q.set('replaces', replaces);
      msg(several ? t('media.uploading_n', { i: i + 1, of: files.length }) : t('media.uploading'), 'busy'); // still at it: no "done" sound before it is (found by the Mac session)
      const res = await crewApi('POST', '/api/v2/crew/media?' + q, undefined, file.body, file.type);
      if (res.ok) { done++; continue; }
      if (!several) return msg(crewErr(res), true);
      const code = (res.data || {}).error;
      if (code === 'media.duplicate') continue;
      if (BAD_FILE.includes(code)) { missing.push(file); why = why || crewErr(res); continue; }
      missing = files.slice(i).concat(missing);
      why = crewErr(res);
      break;
    }
    await loadMedia(st);
    if (missing.length) {
      const name = missing[0].name, k = missing.length - 1;
      return msg(t(k ? 'media.partly_more' : 'media.partly', { n: files.length - missing.length, of: files.length, k, file: name.length > 32 ? name.slice(0, 30) + '…' : name, why }), true);
    }
    if (!done) return msg(t('media.all_there'));
    msg(t('media.uploaded'));
  };
  return h('span', {}, input);
}

// medLines is a half's sayings (design .plst.sprs), as a card that folds out: the built-in ones in the app's language
// and the crew's own, by group. The creator switches built-in lines off and on and adds or removes own ones; ▶ speaks
// one with an example name.
// stdOff: the crew plays only its own (medStandard). The standard lines stay listed, but dimmed, and are not counted.
function medLines(st, half, groups, adm, stdOff) {
  const n0 = groups.reduce((a, g) => a + g.items.filter((x) => x.std && !x.off).length, 0);
  const n1 = groups.reduce((a, g) => a + g.items.filter((x) => x.own).length, 0);
  const id = 'lines-' + half, shown = S.medOpen.lines === id;
  const card = medCard('lines', id, 'meldung', t('theme.group.' + half), t(stdOff ? 'lines.count_off' : 'lines.count', { std: n0, own: n1 }), t('lines.' + half + '.when'), t('lines.' + half + '.odds'));
  if (!shown) return card;
  const sec = h('section', { class: 'plst sprs' + (stdOff ? ' nureigen' : '') });
  card.append(h('p', { class: 'leer' }, stdOff ? t('lines.intro_off') + ' ' : '', ...phText(t('lines.intro')), adm && !stdOff ? ' ' + t('lines.intro_adm') : ''), sec);
  S.linesOpen = S.linesOpen || new Set();
  groups.forEach((g) => {
    const key = half + '/' + g.group;
    const open = S.linesOpen.has(key);
    const used = new Set(g.used || []);
    const grp = h('div', { class: 'spg' }, h('div', { class: 'sgh' }, h('b', {}, t('lines.group.' + g.group)),
      h('span', {}, ...phText(t('lines.how.' + g.group)), g.group === 'roast' ? ' · ' + t('lines.used', { n: used.size, of: g.items.filter((x) => x.std).length }) : '')));
    const items = stdOff ? [...g.items].sort((a, b) => !!b.own - !!a.own) : g.items; // what is spoken stands first
    for (const x of (open ? items : items.slice(0, 5))) {
      const play = h('button', { class: 'play', 'aria-label': t('lines.listen'), onclick: () => sayLine(x, play) }, ic('play', 's'));
      const tag = x.off ? [t('lines.off'), adm ? [' · ', h('button', { class: 'lnk', onclick: () => medAct(st, '/api/v2/crew/lines/off', { id: x.id, off: false }, t('lines.restored')) }, t('lines.restore'))] : '']
        : x.own ? h('span', { class: 'ptag eigen' }, t('lines.own')) : used.has(x.id) ? h('span', { class: 'ptag dim' }, t('lines.fallen')) : '';
      const del = adm && !x.off ? h('button', { class: 'del', 'aria-label': t('lines.delete'), onclick: () => (x.own
        ? medAct(st, '/api/v2/crew/lines/delete', { id: x.id }, t('media.deleted'))
        : medAct(st, '/api/v2/crew/lines/off', { id: x.id, off: true }, t('lines.switched_off'))) }, ic('papierkorb', 's')) : '';
      grp.append(h('div', { class: 'srow' + (x.off ? ' del' : '') }, play, h('span', { class: 'sz' }, x.mark ? medNum(x.mark, 0) : ''),
        h('p', {}, ...phText(x.text)), h('span', { class: 'stg' }, tag), del));
    }
    if (g.items.length > 5) {
      grp.append(h('button', { class: 'lnk smore', onclick: () => { if (open) S.linesOpen.delete(key); else S.linesOpen.add(key); refresh(); } },
        open ? t('lines.less') : t('lines.all', { n: g.items.length })));
    }
    if (adm && g.own) {
      // Its own id: the rows above it change ("Alle n zeigen"), and typed text finds the field again (uiKeep).
      const inp = h('input', { id: 'sadd-' + half + '-' + g.group, class: 'inp', maxlength: 160, placeholder: t('lines.add_hint'), 'aria-label': t('lines.add_label', { group: t('lines.group.' + g.group) }) });
      const add = async () => {
        const v = inp.value.trim();
        if (!v) return inp.focus();
        // The group opens: a new saying stands last, behind "Alle n zeigen", and "Hinzugefügt" showed nothing of it
        // (found by the Mac session, 24.12.).
        S.linesOpen.add(key);
        uiSent(inp);
        if (await medAct(st, '/api/v2/crew/lines/add', { group: g.group, text: v }, t('lines.added'))) inp.value = ''; else uiTyped(inp);
      };
      inp.onkeydown = (e) => { if (e.key === 'Enter') { e.preventDefault(); add(); } };
      grp.append(h('div', { class: 'sadd' }, inp, h('button', { class: 'btn ter', onclick: add }, t('lines.add'))));
    }
    sec.append(grp);
  });
  return card;
}

// phText shows {Name}, {Zahl} and {Grund} as small marks (design .ph), the rest as plain text.
function phText(text) {
  return String(text || '').split(/(\{(?:Name|Zahl|Grund)\})/).map((p) => (/^\{(Name|Zahl|Grund)\}$/.test(p) ? h('span', { class: 'ph' }, t('lines.ph.' + p.slice(1, -1))) : p));
}

// lineVoice is the sample's voice, one on this computer as in the overlay (overlay.js, voiceFor): a browser's online
// voice would send the line to Google or Microsoft. Without one nothing is heard.
function lineVoice(lang) {
  const own = speechSynthesis.getVoices().filter((v) => v.localService !== false && String(v.lang || '').toLowerCase().startsWith(lang));
  return own.find((v) => v.default) || own.find((v) => /^(Samantha|Anna|Microsoft)\b/.test(v.name)) || own[0];
}
if (window.speechSynthesis) speechSynthesis.getVoices(); // the first question comes back empty

// sayLine speaks a line with the system's voice (example name, its mark as the number); ▶ glows while it speaks.
function sayLine(x, btn) {
  const sy = window.speechSynthesis;
  if (!sy) return;
  if (sy.speaking) { sy.cancel(); document.querySelectorAll('.sprs .play.on').forEach((b) => b.classList.remove('on')); return; }
  const n = medNum(x.mark || 35, 0), v = lineVoice(S.lang === 'de' ? 'de' : 'en');
  if (!v) return;
  const u = new SpeechSynthesisUtterance(String(x.text).split('{Name}').join(t('lines.example_name')).split('{Zahl}').join(n));
  u.lang = S.lang === 'de' ? 'de-DE' : 'en-US';
  u.voice = v;
  btn.classList.add('on');
  u.onend = u.onerror = () => btn.classList.remove('on');
  sy.speak(u);
}

// serverCrewJoin: no crew yet on a crew server: create one, join one with its code, or take over the own player of a
// crew that moved from version 1 (as the dashboard's start page had it). X keeps the choice and the fields (the
// wizard's state or S.join); cls is the action button's kind (the wizard has its own main button).
function serverCrewJoin(st, X, cls) {
  const me = st.me || {};
  // A closed server (only its operator creates crews) does not offer "create" at all (his word 28.12.: an option
  // that cannot work is left out). With joining as the only way its field stands there at once, without a choice.
  const closed = crewClosed(st);
  const picks = [['join', 'pfeil', 'start.join_title', 'start.join_intro']];
  if (!closed) picks.unshift(['new', 'crew', 'start.create_title', 'start.create_intro']);
  if (me.v1_open) picks.push(['v1', 'schluessel', 'v1.title', 'v1.intro']);
  const pick = picks.length === 1 ? 'join' : picks.some((p) => p[0] === X.jpick) ? X.jpick : '';
  const out = picks.length === 1 ? [] : [h('div', { class: 'choices' + (picks.length === 2 ? ' two' : '') }, ...picks.map(([id, icon, title, sub]) =>
    h('button', { type: 'button', class: 'choice' + (pick === id ? ' on' : ''), 'aria-pressed': String(pick === id), onclick: () => { X.jpick = id; refresh(); } },
      h('span', { class: 'mk big' }, ic(icon)), h('b', {}, t(title)), h('span', {}, t(sub)))))];
  const inp = (id, key, attrs) => h('input', { id, class: 'inp', value: X[key] || '', autocomplete: 'off', oninput: (e) => { X[key] = e.target.value; }, ...attrs });
  // In the assistant the step's big check says it (bigOk), a message with the same words is not needed. The button
  // turns until the app has fetched the profile anew (crewbridge.go): then the crew is there.
  const inCrew = (crew) => (X === S.wiz ? '' : t('wiz.in_crew', { crew }));
  const done = async (r, text) => {
    if (!r.ok) return msg(crewErr(r), true);
    msg(text);
    if (!text && window.crewKlick) crewKlick.play('ok');
    X.jpick = X.jcode = X.v1pin = X.v1code = ''; S.crewData = null; S.prof = null;
    // Sent with Enter the field kept the focus, and a page somebody types on is not drawn anew: "in no crew" stood there.
    const at = document.activeElement;
    if (at && at.matches && at.matches(TEXT_FIELD)) { uiSent(at); at.blur(); }
    await new Promise((ok) => setTimeout(ok, 800));
    return refresh();
  };
  const go = (label, fn) => h('div', { class: 'arow' }, h('button', { type: 'button', class: 'btn ' + cls, onclick: fn }, label));
  // A single field has its button beside it (design §152); Enter presses it.
  const row = (label, field, button, fn, kind) => {
    const b = h('button', { type: 'button', class: 'btn ' + (kind || cls), onclick: fn }, button);
    field.onkeydown = (e) => { if (e.key === 'Enter' && !e.repeat) { e.preventDefault(); b.click(); } };
    return h('div', { class: 'fld' }, h('label', { for: field.id }, label), h('div', { class: 'linkz' }, field, b));
  };
  if (pick === 'new') {
    out.push(row(t('start.create_label'), inp('jcname', 'jname', { maxlength: 40 }),
      t('start.create_button'), async () => {
        const name = (X.jname || '').trim();
        if (!name) return document.getElementById('jcname').focus();
        return done(await crewApi('POST', '/api/v2/crews', { name }), inCrew(name));
      }));
  } else if (pick === 'join') {
    out.push(row(t('start.join_label'), inp('jccode', 'jcode', { placeholder: 'XXXX-XXXX-XXXX-XXXX' }),
      t('start.join_button'), async () => {
        const code = (X.jcode || '').trim();
        if (!code) return document.getElementById('jccode').focus();
        // A one-time code from version 1 (three groups, a join code has four) belongs to taking over the old player.
        if (me.v1_open && /^[A-Za-z0-9]{4}-[A-Za-z0-9]{4}-[A-Za-z0-9]{4}$/.test(code)) {
          X.jpick = 'v1'; X.v1code = code;
          msg(t('start.v1_code_hint'));
          return refresh();
        }
        const r = await crewApi('POST', '/api/v2/crew/join', { code });
        return done(r, inCrew((r.data && r.data.crew) || ''));
      }));
  } else if (pick === 'v1') {
    const claimed = async (body) => { const r = await crewApi('POST', '/api/v2/me/claim-v1', body); return done(r, t('v1.claimed', { crew: (r.data || {}).crew || '' })); };
    out.push(h('div', { class: 'fld' }, h('label', { for: 'jv1n' }, t('v1.name')), inp('jv1n', 'v1name', { maxlength: 40 })),
      h('div', { class: 'fld' }, h('label', { for: 'jv1p' }, t('v1.pin')), inp('jv1p', 'v1pin', { type: 'password', maxlength: 20 })),
      go(t('v1.button'), () => claimed({ name: (X.v1name || '').trim(), pin: X.v1pin || '' })),
      h('p', { class: 'alt' }, t('v1.or_code')),
      row(t('v1.code'), inp('jv1c', 'v1code', { placeholder: 'XXXX-XXXX-XXXX' }), t('v1.button'), () => claimed({ code: (X.v1code || '').trim() }), 'ter'));
  }
  if (closed) {
    out.push(h('p', { class: 'hlp' }, t('start.create_closed')));
    // Whoever set this server up is no operator yet and needs this number for POECREW_OPERATORS. It stands here,
    // folded, because the setup guide ends on this step for them: the profile would be out of reach.
    if (me.discord_id) out.push(h('details', { class: 'adv', open: (S.fold || {}).operator || null, ontoggle: (e) => {
      const f = S.fold = S.fold || {}, el = e.target;
      if (el.open && !f.operator) el.scrollIntoView({ block: 'nearest', behavior: 'smooth' }); // in the small window it opened below the edge
      f.operator = el.open;
    } },
      h('summary', {}, t('start.operator')),
      h('div', { class: 'fld' }, h('label', { for: 'jcdid' }, t('start.operator_id')),
        h('div', { class: 'linkz' }, h('input', { id: 'jcdid', class: 'inp', value: me.discord_id, readonly: true, onclick: (e) => e.target.select() }), copyBtn(me.discord_id)),
        h('small', { class: 'hlp' }, t('start.operator_hint')))));
  }
  return out;
}
// crewClosed: this server lets only its operator create crews, and the player is not one.
function crewClosed(st) { return ((st || {}).me || {}).can_create_crew === false; }

// myTitle (design §34, Mein Titel): the title worn under the name, in the banner and on the own overlay card; the
// player's reached titles to choose from, rarest first, newest first within; secret ones are never worn. Saved with
// the profile's save bar.
const TITLE_ICON = { arrow: 'pfeil', blob: 'geheim', bolt: 'blitz', calendar: 'kalender', camera: 'bild', castle: 'burg', chain: 'kette', check: 'check', clock: 'zeit',
  cloud: 'wolke', coffee: 'kaffee', coins: 'muenzen', comet: 'komet', compass: 'kompass', cross: 'kreuz', crown: 'krone', eye: 'auge', flame: 'flamme', gear: 'zahnrad',
  gem: 'edelstein', ghost: 'geist', hammer: 'hammer', house: 'haus', key: 'schluessel', map: 'map', meteor: 'meteor', moon: 'mond', mountain: 'berg', music: 'musik',
  pad: 'controller', pin: 'nadel', power: 'energie', question: 'suche', rocket: 'rakete', shield: 'schild', skull: 'tod', snail: 'schnecke', sparkle: 'funkeln',
  spk: 'ton', star: 'stern', stop: 'stopp', sun: 'sonne', swords: 'schwerter', tomb: 'grab', trophy: 'pokal', up: 'level', users: 'crew', warn: 'warn', wings: 'fluegel' };
function myTitle(P) {
  const cat = P.titleCat;
  if (!cat) return [];
  const have = P.me.titles || {};
  const rank = { G: 1, S: 2, E: 3, L: 4, M: 5 };
  const word = (key) => P.titleWords[key] || key;
  const name = (x) => P.titleWords['title.' + x.id] || x.v1 || x.id;
  const mine = (cat.titles || []).filter((x) => !x.secret && have[x.id] !== undefined)
    .sort((a, b) => rank[b.rarity] - rank[a.rarity] || Math.abs(have[b.id]) - Math.abs(have[a.id]));
  // Shown now: none, the one picked here, or what the server shows without a choice (the rarest).
  const auto = (cat.titles || []).filter((x) => !x.secret && have[x.id] !== undefined).sort((a, b) => rank[b.rarity] - rank[a.rarity])[0]; // as the server: rarest, list order among equals
  const shown = P.title === 'none' ? null : P.title ? (cat.titles || []).find((x) => x.id === P.title) : auto;
  const mk = (x) => h('span', { class: 'mk' }, ic(TITLE_ICON[x.icon] || 'titel'), h('span', { class: 'rbadge r-' + x.rarity }, ic('r-' + x.rarity, 'rsym r-' + x.rarity)));
  const rw = (r) => h('span', { class: 'rword' }, ic('r-' + r, 'rsym r-' + r), h('span', { class: r === 'M' ? 'rt r-M' : null }, word('rarity.' + r)));
  const pick = (id) => { P.title = id; P.dirty = true; refresh(); };
  const row = (x) => h('label', { class: 'tpr r-' + x.rarity }, h('input', { type: 'radio', name: 'mytitle', checked: P.title === x.id, onchange: () => pick(x.id) }), mk(x),
    h('span', {}, h('b', { class: 'rt r-' + x.rarity }, name(x)), h('small', {}, word('title.group.' + x.group))), rw(x.rarity));
  return [h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('titel', 's'), t('profile.my_title')),
    shown ? h('div', { class: 'tnow r-' + shown.rarity }, mk(shown), h('div', {}, h('b', { class: 'rt r-' + shown.rarity }, (P.titleWords['titles.quote'] || '“{t}”').replace('{t}', name(shown))), h('small', {}, t('profile.title_where'))))
      : h('p', { class: 'hlp' }, t(mine.length ? 'profile.title_none_worn' : 'profile.title_none_yet')),
    // The list of all reached titles (dozens of rows) folds out; the worn one above stays in sight (nixny, 23.12.).
    mine.length ? h('details', { class: 'adv', open: (S.fold || {}).titles || null, ontoggle: (e) => { S.fold = S.fold || {}; S.fold.titles = e.target.open; } },
      h('summary', {}, t('profile.title_pick'), h('em', {}, String(mine.length))),
      h('div', { class: 'tpl', role: 'radiogroup', 'aria-label': t('profile.my_title') },
      h('label', { class: 'tpr none' }, h('input', { type: 'radio', name: 'mytitle', checked: P.title === 'none', onchange: () => pick('none') }), h('span', {}), h('span', {}, h('b', {}, t('profile.no_title'))), h('span', {})),
      h('label', { class: 'tpr none' }, h('input', { type: 'radio', name: 'mytitle', checked: !P.title, onchange: () => pick('') }), h('span', {}), h('span', {}, h('b', {}, t('profile.auto_title'))), h('span', {})),
        ...mine.map(row)),
      h('small', { class: 'hlp' }, t('profile.title_hint'))) : '')];
}

const crewMode = (st) => ((st.p2p || {}).on ? 'p2p' : (st.solo || {}).on ? 'solo' : 'server');

async function loadProfile(st, quiet) { // quiet: nobody asked, so what was typed meanwhile stays
  const own = S.owner;
  S.profLoading = true;
  const words = async (c) => { try { const r = await fetch('lang/titles/' + c + '.json'); return r.ok ? await r.json() : {}; } catch (e) { return {}; } };
  const [me, info, crew, cat, tw, twEn, log] = await Promise.all([crewApi('GET', '/api/v2/me'), crewApi('GET', '/api/v2/info'), crewApi('GET', '/api/v2/crew'),
    crewApi('GET', '/api/v2/titles'), words(S.lang), S.lang === 'en' ? {} : words('en'), api('GET', '/api/log/characters'), B.list ? null : loadBuilds(true)]);
  S.profLoading = false;
  if (S.owner !== own) { if (S.ap === 'prof') refresh(true); return; } // of the account before
  if (quiet && (!me.ok || (S.prof || {}).dirty)) return;
  if (!me.ok) { S.prof = null; lost('prof', me); return; }
  S.lost = { ...S.lost, prof: null };
  const m = me.data;
  // What can be added: everyone the game log on this PC names, the one played last first (nixny, 28.12.: nothing is typed
  // in any more, so old characters have to be there too), then the finds of the server or the crew. Those a crew mate
  // lists are left out, and the app leaves out whoever only stood nearby (it saw them join the area). The log's list
  // stays up to date by itself (scanChars).
  const mates = ((crew.data && crew.data.crew && crew.data.crew.members) || []).filter((x) => x.id !== m.id).flatMap((x) => x.characters || []);
  S.prof = { mode: crewMode(st), me: m, name: m.name || '', limits: (info.data || {}).limits || {}, picFile: null,
    members: ((crew.data && crew.data.crew && crew.data.crew.members) || []).length,
    chars: (m.characters || []).map((c) => ({ id: c.id, name: c.name || '', class: c.class || '', main: !!c.main, hidden: !!c.hidden, build_url: c.build_url || '' })),
    theirs: mates.map((c) => (c.name || '').toLowerCase()), log: (log || {}).characters || [], noLog: (log || {}).log === false,
    titleCat: (cat.ok && cat.data) || null, titleWords: { ...twEn, ...tw }, title: m.title_chosen || '' };
  if (S.ap === 'prof') refresh(true);
}

// profAnew fetches the profile anew after something in it was removed. What is typed and not saved yet stays typed, and
// stays unsaved.
async function profAnew(st) {
  const P = S.prof;
  const flat = (c) => JSON.stringify([c.name || '', c.class || '', !!c.main, !!c.hidden, c.build_url || '']);
  const had = new Map((P.me.characters || []).map((c) => [c.id, flat(c)]));
  const typed = P.chars.filter((c) => !c.id || flat(c) !== had.get(c.id));
  await loadProfile(st);
  const N = S.prof;
  if (!N || N === P) return;
  const name = P.name !== (P.me.name || ''), title = P.title !== (P.me.title_chosen || '');
  if (name) N.name = P.name;
  if (title) N.title = P.title;
  N.picFile = P.picFile;
  const main = N.chars.find((c) => c.main) || {}; // the server's, unless another one was switched on here
  N.chars = N.chars.map((c) => typed.find((x) => x.id === c.id) || c).concat(typed.filter((c) => !c.id));
  const one = N.chars.find((c) => c.main && typed.includes(c)) || N.chars.find((c) => c.id === main.id);
  if (one) N.chars.forEach((c) => { c.main = c === one; });
  N.dirty = name || title || !!P.picFile || N.chars.some((c) => typed.includes(c));
  if (N.dirty && S.ap === 'prof') refresh(true);
}

// scanChars keeps "found on this PC" up to date by itself while the profile is open (nixny, 28.12.: "wenn es sich selbst
// erneuert brauchen wir den knopf nicht"): a new character stands there seconds after its first level-up. The app only
// reads what the log got since the last time, and the page is drawn anew only when the list changed.
async function scanChars() {
  const P = S.prof;
  if (!P) return;
  const r = await api('GET', '/api/log/characters');
  if (!r.characters || JSON.stringify([r.characters, r.log === false]) === JSON.stringify([P.log, P.noLog])) return;
  P.log = r.characters;
  P.noLog = r.log === false;
  refresh(true);
}

// saveProfile: name, picture, characters, in that order, each only when it changed; then the profile anew.
async function saveProfile(st) {
  const P = S.prof;
  if (!P.name.trim()) { msg(t('profile.name_missing'), true); const el = document.getElementById('pname'); if (el) el.focus(); return; }
  if (P.name.trim() !== P.me.name) {
    const r = await crewApi('POST', '/api/v2/me', { name: P.name.trim() });
    if (!r.ok) return msg(crewErr(r), true);
  }
  if (P.picFile) {
    const r = await crewApi('POST', '/api/v2/me/avatar', undefined, P.picFile, P.picFile.type);
    if (!r.ok) return msg(crewErr(r), true);
    S.pics = {};
  }
  if (P.title !== (P.me.title_chosen || '')) { // the worn title (Mein Titel; "" = the rarest, "none" = no title)
    const r = await crewApi('POST', '/api/v2/me', { title: P.title });
    if (!r.ok) return msg(crewErr(r), true);
  }
  if (await saveChars(st)) S.savedAt = Date.now(); // the save bar's button says it (crewProfile); no banner on top of it
}

// saveChars saves the profile's list of characters and loads the profile anew; false if the server refused.
async function saveChars(st) {
  const P = S.prof;
  const list = P.chars.filter((c) => c.name.trim()).map((c) => ({ id: c.id, name: c.name.trim(), class: c.class.trim(), main: !!c.main, hidden: !!c.hidden, build_url: (c.build_url || '').trim() }));
  const r = await crewApi('POST', '/api/v2/me/characters', { characters: list });
  if (!r.ok) { msg(crewErr(r), true); return false; } // what the player typed stays as it is
  S.bannerAt = 0; // the overview has the character at once, not after its minute
  if (S.bannerMe && !(S.bannerMe.characters || []).length) S.bannerMe.characters = list; // and "still missing" goes on every page
  const own = ((P.me || {}).characters || []).find((c) => c.name === B.open), now = own && list.find((c) => c.id === own.id);
  if (now) B.open = now.name; // still being chosen for, under its new name
  await loadProfile(st);
  return true;
}

// dashBtn opens the dashboard (on a page: verwaltung/medien, verwaltung/einladungen, verwaltung/mitglieder,
// profile/edit).
function dashBtn(label, page, cls) {
  return h('button', { class: 'btn ' + (cls || 'ter'), onclick: async () => {
    soloLang(S.lang);
    const r = await opened(api('POST', '/api/open-dashboard', page ? { page } : {}));
    if (r.error) msg(errText(r.error), true);
  } },
    ic('pfeil', 's'), label);
}

// loginEnded says once why a sign-in that waited for the browser ended without one: the server sends the browser back
// to the app with the reason (cancelled at Discord, or Discord did not confirm), and the button is simply there again
// (found by the Mac session, 26.12.). "Cancel" in the app itself leaves no reason and says nothing.
function loginEnded(st) {
  // The app's own sign-in at Discord says why it ended in the same way (design §153; it was a small red line under the button).
  const disc = st.discord || {};
  // A new try starts clean: how the one before ended is no news beside it (found by the Mac session, 28.12.: the red
  // "cancelled" still stood next to the big check).
  if ((disc.state === 'waiting' && !S.discordRan) || (st.logging_in && !S.loginRan)) {
    const ban = document.getElementById('ban');
    if (ban && ban.classList.contains('on') && ban.dataset.kind === 'err') msg('');
  }
  if (disc.state === 'waiting') S.discordRan = true;
  else if (S.discordRan) {
    S.discordRan = false;
    if (disc.state === 'error' && disc.error) msg(errText(disc.error), true);
  }
  if (st.logging_in) { S.loginRan = true; return; }
  if (!S.loginRan) return;
  S.loginRan = false;
  // In the assistant no other place says what went wrong: there every reason is said.
  const why = S.wiz && S.wiz.active ? /^(?!auth\.required$|settings\.|p2p\.|solo\.)./.test(st.error || '') : /^auth\.(cancelled|discord|expired)$/.test(st.error || '');
  if (!st.logged_in && why) msg(errText(st.error), true); // nothing else: an older "sign in again" is not this sign-in's news
}

// crewChoose: no way to play yet. Alone and the crew without a server go through the assistant's steps; a crew
// server is set here: address or access code, then the Discord sign-in.
function crewChoose(st) {
  // Where the browser does not find its way back to the app its code goes in here: also, and above all, while the app waits.
  const adv = (where) => h('details', { class: 'adv', open: (S.fold || {}).srvcode || null, ontoggle: (e) => { (S.fold = S.fold || {}).srvcode = e.target.open; } }, h('summary', {}, t('crew.advanced')),
    h('p', { class: 'hlp' }, t('login.code_intro')),
    form(async (v) => {
      if (!(await useServer(where()))) return;
      const r = await api('POST', '/api/code', { code: v.code });
      if (r.error) return msg(errText(r.error), true);
      refresh();
    }, h('div', { class: 'fld' }, h('label', { for: 'lcode' }, t('login.code_label')), h('div', { class: 'linkz' }, h('input', { id: 'lcode', class: 'inp', name: 'code', required: true, autocomplete: 'off' }),
      h('button', { class: 'btn sec' }, t('login.code_button'))))));
  if (st.logging_in) return [h('h2', {}, t('ap.crew')), waitBig('/api/login/cancel'), adv(() => st.server || '')]; // the choice is made: it comes back with "Cancel"
  const out = [h('h2', {}, t('ap.crew')), h('p', { class: 'lead' }, t('crew.choose_lead'))];
  const pick = S.crewPick || '';
  const choice = (id, icon, title, sub) => h('button', { type: 'button', class: 'choice' + (pick === id ? ' on' : ''), 'aria-pressed': String(pick === id), onclick: () => { S.crewPick = id; refresh(); } },
    h('span', { class: 'mk big' }, ic(icon)), h('b', {}, title), h('span', {}, sub));
  out.push(h('div', { class: 'choices' }, choice('solo', 'spieler', t('wiz.mode_solo'), t('wiz.mode_solo_sub')),
    choice('p2p', 'crew', t('wiz.mode_p2p'), t('wiz.mode_p2p_sub')), choice('server', 'verteilen', t('wiz.mode_server'), t('wiz.mode_server_sub'))));
  if (pick === 'solo') {
    out.push(h('p', {}, t('solo.intro')), h('div', { class: 'arow' }, h('button', { class: 'btn pri', onclick: async () => {
      await api('POST', '/api/solo', { on: true, name: (st.discord || {}).name || '' });
      S.state.solo = { busy: true };
      refresh();
    } }, ic('play', 's'), t('solo.start'))));
  } else if (pick === 'p2p') {
    out.push(h('p', {}, t('crew.p2p_setup')), h('div', { class: 'arow' }, h('button', { class: 'btn pri', onclick: () => { S.wiz = { active: true, step: 3, mode: 'p2p', again: true }; refresh(); } },
      ic('pfeil', 's'), t('crew.p2p_start'))));
  } else if (pick === 'server') {
    const addr = h('input', { id: 'srvaddr', class: 'inp', value: st.server || '', placeholder: 'https://crew.example.org / POECREWSRV1.…' });
    out.push(h('div', { class: 'fld' }, h('label', { for: 'srvaddr' }, t('server.label_or_code')), addr, h('small', { class: 'hlp' }, t('wiz.server_hint'))),
      h('div', { class: 'arow' }, h('button', { class: 'btn pri', onclick: async () => {
          if (!addr.value.trim()) addr.focus();
          if (!(await useServer(addr.value))) return;
          const r = await api('POST', '/api/login', {});
          if (r.error) return msg(errText(r.error), true);
          refresh();
        } }, ic('spieler', 's'), t('login.discord'))),
      adv(() => addr.value));
  }
  return out;
}

// soloPage: playing alone, the app's own server on this PC.
function soloPage(st) {
  const solo = st.solo || {};
  const out = [];
  const soloRow = h('div', { class: 'setrow' }, h('div', {}, h('b', {}, t('solo.title')), h('small', {}, solo.busy ? t('solo.starting') : solo.running ? t('solo.running') : t('solo.stopped'))),
    solo.busy && !solo.running ? h('span', { class: 'spin' }) : h('span', { class: 'state' + (solo.running ? ' ok' : '') }, solo.running ? t('ap.connected') : t('ap.stopped')));
  // Discord for the picture and name in the solo profile (the app hands them to its solo server).
  const disc = st.discord || {};
  const discAct = disc.id ? h('button', { class: 'btn ter', 'data-klick': 'back', onclick: async () => { await api('POST', '/api/discord/logout', {}); refresh(); } }, t('discord.logout'))
    : disc.state === 'waiting' ? [h('span', { class: 'spin' }), stopBtn('/api/discord/cancel')]
      : h('button', { class: 'btn sec', onclick: async () => {
        const r = await api('POST', '/api/discord/login', {});
        if (r.error) return msg(errText(r.error), true);
        S.discordURL = r.url;
        refresh();
      } }, ic('spieler', 's'), t('discord.login'));
  out.push(h('section', { class: 'card' }, soloRow, h('div', { class: 'setrow' }, h('div', {}, h('b', {}, 'Discord'),
    h('small', {}, disc.id ? t('discord.as', { name: disc.name }) : t(disc.state === 'waiting' ? 'discord.waiting' : 'solo.discord_hint'))), discAct)));
  // No "end solo" here (wish from the Mac test, 22.12.): another way to play goes through "Set up again".
  return out;
}

// serverPage: a crew server, signed in: the crew and the own characters; everything else is in the dashboard.
function serverPage(st) {
  const me = st.me || {}, blind = unknownMe(st);
  const out = [], end = [];
  const logout = () => end.push(h('section', { class: 'card' }, h('div', { class: 'setrow' }, h('div', {}, h('b', {}, t('login.logout')), h('small', {}, t('crew.logout_hint'))),
    h('button', { class: 'btn ter', 'data-klick': 'back', onclick: async () => { await api('POST', '/api/logout', {}); refresh(); } }, t('login.logout')))));
  if (blind) { // the server has not answered yet: its address and the way out, nothing about name, role or characters
    out.push(h('div', { class: 'live3' }, h('div', { class: 'lv' }, ic('verteilen', 's'), h('span', {}, t('crew.server')), h('b', {}, (st.server || '–').replace(/^https?:\/\//, '')))));
    logout();
    return { top: out, end };
  }
  out.push(h('div', { class: 'live3' },
    h('div', { class: 'lv' }, ic('verteilen', 's'), h('span', {}, t('crew.server')), h('b', {}, (st.server || '–').replace(/^https?:\/\//, ''))),
    h('div', { class: 'lv' }, ic('spieler', 's'), h('span', {}, t('crew.signed_in')), h('b', {}, me.name || '…')),
    // The role from the crew's list where it is there: it is fetched when the page opens, the profile only while
    // the app is awake (a new creator read "Mitglied" above their own buttons; found by the Mac session).
    h('div', { class: 'lv' }, ic('crew', 's'), h('span', {}, t('p2p.role')), h('b', {}, me.crew ? t('role.' + ((S.crewData && S.crewData.c && S.crewData.c.id === me.crew.id && S.crewData.c.my_role) || me.crew.role)) : t('crew.none')))));
  const chars = (me.characters || []).filter((c) => !c.hidden);
  out.push(fold('chars', 'schwerter', t('crew.characters'), chars.length ? String(chars.length) : '',
    ...(chars.length ? chars.map((c) => h('div', { class: 'pl' }, c.name, c.class ? ' · ' + c.class : '', c.level ? ' · ' + t('p2p.level', { n: c.level }) : '', c.main ? [' ', h('span', { class: 'ptag' }, t('p2p.main'))] : ''))
      : [h('p', { class: 'hlp' }, t('crew.no_characters'))])));
  logout();
  return { top: out, end }; // signing out stands at the very bottom of the crew page (design §44)
}

// lookHeard: a volume is heard while it is dragged, in the ticks of its own slider and in what is just played.
function lookHeard(key, v) {
  const which = { overlay_volume: 'volume', ui_sound_volume: 'own' }[key];
  if (which && window.crewKlick) crewKlick.set({ [which]: v });
  if (which === 'volume' && S.medPlay) S.medPlay.audio.volume = v;
}
// The overlay's controls that the assistant's short test offers too: a slider that saves when let go, and the corner.
function lookSlider(label, key, val, min, max, step) {
  const id = 'sl-' + key;
  const outp = h('output', { for: id }, val + ' %');
  // --p fills the track up to the knob (design §21); a data value, set per property.
  const fill = (el, v) => el.style.setProperty('--p', ((v - min) / (max - min) * 100) + '%');
  const input = h('input', { id, type: 'range', min, max, step, value: val,
    oninput: (e) => { const v = Number(e.target.value); outp.textContent = v + ' %'; fill(e.target, v); lookHeard(key, v / 100); }, onchange: (e) => setSetting({ [key]: Number(e.target.value) }) });
  fill(input, val);
  return h('div', { class: 'sl' }, h('label', { for: id }, label), input, outp);
}
// placePick is the player's screen in small, in the assistant and in the settings (nixny, 28.12.): the card lies where it
// comes, the other places say that they can be chosen.
function placePick(o, runs) {
  return h('div', { class: 'schirm' + (runs ? ' laeuft' : ''), role: 'group', 'aria-label': t('overlay.corner') }, ...['tl', 'tc', 'tr', 'bl', 'bc', 'br'].map((c) => {
    const on = (o.corner || 'tr') === c, name = t('overlay.corner_' + c);
    return h('button', { type: 'button', class: 'sort', 'aria-pressed': String(on), 'aria-label': name, onclick: () => setSetting({ overlay_corner: c }) }, on ? h('span', { class: 'skarte', 'aria-hidden': 'true' }, h('i', {}), h('b', {}), h('u', {})) : h('span', { class: 'sfrei' }, name));
  }));
}

// S.std says whether the crew plays only its own sounds (true), also the app's standard ones (false), or that it is not
// known (undefined: no crew, or a server that does not know the setting). The media page learns it with its list;
// the page "Overlay & sounds" asks for it when it is opened and when the app says the crew changed, since its hint
// about switched-off sounds differs (design 154). No timer.
function stdAsk(st) {
  const sig = crewSig(st);
  if (S.stdSig === sig || S.stdBusy) return;
  S.stdBusy = true;
  crewApi('GET', '/api/v2/crew').then((r) => {
    S.stdBusy = false;
    if (!r.ok && (S.stdFail = (S.stdFail || 0) + 1) < 3) return; // not known: asked again when the page is drawn anew
    S.stdFail = 0;
    S.stdSig = sig;
    const c = r.ok && r.data && r.data.crew, std = (stdOff(c) || {}).sounds;
    if (std !== S.std) { S.std = std; if (S.ap === 'ovt') refresh(true); }
  });
}

// keyField is one of the overlay's keys: a click, then the new key (wish from the Mac test, 21.12., as in version 1).
const keyField = ([k, label]) => h('div', { class: 'fld' }, h('label', { for: 'key-' + k }, t(label)),
  h('button', { type: 'button', id: 'key-' + k, class: 'keyf' + (S.recKey === k ? ' rec' : ''), 'aria-pressed': String(S.recKey === k), onclick: () => recSet(S.recKey === k ? '' : k) },
    S.recKey === k ? t('overlay.key_press') : keyName(k)));
// noBuild: the overview has nothing to show without a build. Whoever opens it from the app gets to the place to add one,
// which says which builds work (nixny, 29.12.; no dialog before it: Design). In the game the overview says it itself
// (glance.js).
async function noBuild() {
  await loadBuilds(true);
  if (!B.list || buildGood().length) return false;
  await goBuilds();
  return true;
}
// tryBtn shows something in the overlay now; what has rows is opened as its key does it.
const tryBtn = (kind, label) => h('button', { class: 'btn ter', 'data-k': 'try ' + kind, onclick: async () => { if (kind === 'glance' && (await noBuild())) return; await opened(api('POST', '/api/overlay/test', { kind })); } }, ic('play', 's'),
  h('span', {}, label.split(/ · | \(|\)$/)[0], label.split(/ · | \(|\)$/)[1] ? h('small', {}, label.split(/ · | \(|\)$/)[1]) : ''));

function apOverlay(st) {
  stdAsk(st);
  const o = st.overlay_look || {};
  const out = [h('h2', {}, t('ap.overlay'))];
  // Five groups, each a card with its heading (design §37): overlay and sound, what the player hears, look, keys,
  // trying it out. In the wide window they stand in two columns (.cards2, §38).
  const card = (icon, key, ...kids) => h('section', { class: 'card' }, h('p', { class: 'ch' }, ic(icon, 's'), t(key)), ...kids);
  const main = tgl([h('b', {}, t('ap.overlay_on')), h('small', {}, t('settings.overlay_hint'))], st.overlay, (on) => setSetting({ overlay: on }), { big: true });
  const slider = lookSlider;
  // How loud: the first is for everything the app lets hear, the second for the click sounds alone (nixny, 30.12.). Both stay
  // without the overlay, for the click sounds do.
  const loud = [h('div', { class: 'sliders' }, slider(t('overlay.volume'), 'overlay_volume', o.volume || 80, 1, 100, 1), st.ui_sound ? slider(t('settings.klick'), 'ui_sound_volume', o.ui_volume || 70, 1, 100, 1) : ''),
    h('p', { class: 'hlp' }, t(st.ui_sound ? 'overlay.volume_hint' : 'overlay.volume_only'))];
  if (!st.overlay) return out.concat(h('div', { class: 'cards2' }, card('ton', 'ovt.g_sound', main, ...loud)));
  const sound = card('ton', 'ovt.g_sound', main,
    tgl([h('b', {}, t('overlay.sounds')), h('small', {}, t('overlay.sounds_hint'))], !o.muted, (on) => setSetting({ overlay_muted: !on })), tgl([h('b', {}, t('overlay.shown'))], !o.hidden, (on) => setSetting({ overlay_hidden: !on })),
    ...loud);
  // What the player hears, for themselves only: for each occasion and each kind of sound from everyone, only their own,
  // only the others' or not at all (nixny, 28.12.). A card without its sound still shows. Playing alone all cards are
  // one's own: there it is on or off.
  const whose = o.for || {}, solo = (st.solo || {}).on, events = ['death', 'level', 'progress', 'map', 'record'], kinds = ['music', 'lines', 'fun', 'streak'];
  const seg = (now, vals, label, set, big) => h('div', { class: big ? 'seg' : 'seg sm', role: 'group', 'aria-label': label }, ...vals.map((v) =>
    h('button', { type: 'button', 'aria-pressed': String(now === v), onclick: () => set(v) }, ic('check', 's'), t('ovt.scope_' + v))));
  const hrow = (k) => {
    const name = t('ovt.k_' + k), hint = h('small', {}, t('ovt.k_' + k + '_hint')), set = (v) => setSetting({ sound_for: { [k]: v } });
    if (solo) return tgl([h('b', {}, name), hint], whose[k] !== 'off', (on) => set(on ? o.scope || 'all' : 'off')); // on again: as chosen for everything, for the next crew
    return h('div', { class: 'hoer' }, h('span', {}, h('b', {}, name), hint), seg(whose[k] || 'all', ['all', 'me', 'others', 'off'], name, set));
  };
  const same = [...events, ...kinds].every((k) => whose[k] === whose.death) ? whose.death || 'all' : '';
  const hear = card('musik', 'ovt.g_hear',
    solo ? '' : h('div', { class: 'hoer alles' }, h('span', {}, h('b', {}, t('ovt.scope')), h('small', {}, t(same ? 'ovt.scope_hint_' + same : 'ovt.scope_hint_mixed'))),
      seg(same, ['all', 'me', 'others'], t('ovt.scope'), (v) => setSetting({ sound_scope: v }), true)),
    h('h3', { class: 'tsub' }, t('ovt.events')), ...events.map(hrow),
    h('h3', { class: 'tsub' }, t('ovt.single')), ...kinds.map(hrow),
    S.std ? h('p', { class: 'hlp' }, t('ovt.hear_hint_off')) : '');
  if (o.muted) hear.classList.add('stumm'); // all sound off: the card pales but can still be used
  const look = card('auge', 'ovt.g_look',
    h('div', { class: 'sliders' }, slider(t('overlay.size'), 'overlay_size', o.size || 100, 50, 200, 10), slider(t('overlay.opacity'), 'overlay_opacity', o.opacity || 100, 30, 100, 5)),
    h('div', { class: 'fld' }, h('p', { class: 'sfrage' }, t('ovt.place')), placePick(o)),
    // The window variant is a tool for Windows (how the overlay lets clicks through); hidden behind "Advanced".
    // Without a choice the app takes variant 3 (webwin_windows.go).
    st.platform === 'windows' ? h('details', { class: 'adv' }, h('summary', {}, t('crew.advanced')), h('p', { class: 'hlp' }, t('overlay.style_hint')),
      h('div', { class: 'fld' }, h('label', {}, t('overlay.style')), h('div', { class: 'seg' }, ...[1, 2, 3].map((n) =>
        h('button', { 'aria-pressed': String((st.overlay_style || 3) === n), onclick: () => setSetting({ overlay_style: n }) }, ic('check', 's'), t('overlay.style_n', { n })))))) : '');
  const keys = card('schluessel', 'ovt.g_keys', h('div', { class: 'keys' }, ...[['show', 'ap.key_overlay'], ['sound', 'ap.key_sound'], ['menu', 'ap.key_menu']].map(keyField)),
    h('p', { class: 'hlp' }, t('overlay.keys_hint')));
  // Everything the overlay can show, over whatever is on the screen now: without the game nixny could try only a death and
  // a level (29.12.: "brauche aber möglichkeiten das overlay zu testen"). What belongs to the tools is on their page.
  const demo = (k) => tryBtn(k, t('overlay.demo.k_' + k));
  const group = (key, ...kids) => [h('h3', { class: 'tsub' }, t(key)), h('div', { class: 'proben' }, ...kids)];
  const tryit = card('play', 'ovt.g_try', h('p', { class: 'hlp' }, t(o.hidden ? 'ovt.try_hidden' : o.muted ? 'ovt.try_muted' : 'ovt.try_hint')),
    h('h3', { class: 'tsub' }, t('ovt.try_windows')), h('div', { class: 'proben' }, tryBtn('menu', t('ovt.try_menu'))),
    group('ovt.try_cards', ...['death', 'streak', 'level', 'level70', 'map1', 'mapstreak', 'record', 'crash', 'info', 'error'].map(demo)),
    group('ovt.try_titles', ...['G', 'S', 'E', 'L', 'M'].map((r) => tryBtn('title-' + r, t('rarity.' + r)))),
    group('ovt.try_songs', ...['m35', 's69', 's100', 'slevel', 'sact', 'screw'].map(demo)),
    // Every kind of overlay card with its sound, in its own window (works without the game and on every system).
    h('div', { class: 'arow' }, h('a', { class: 'lnk', href: 'overlay-demo.html?lang=' + encodeURIComponent(S.lang || 'en'), target: '_blank', rel: 'noopener' }, t('overlay.examples'))));
  tryit.classList.add('wide');
  // It resets the look, the sounds and the keys, so it stands by itself and says so.
  const reset = h('section', { class: 'card wide' }, h('div', { class: 'setrow' }, h('div', {}, h('b', {}, t('ovt.reset')), h('small', {}, t('ovt.reset_hint'))),
    h('button', { class: 'btn pri', onclick: () => setSetting({ overlay_reset: true }) }, t('overlay.reset'))));
  // What is heard needs the whole width for its four choices; it follows the sound it belongs to.
  return out.concat(sound, hear, h('div', { class: 'cards2' }, look, keys, tryit, reset));
}

// apTools is the page "Tools" (nixny, 29.12.): exchange prices, what a copied item is worth and builds, each in a window
// of its own (tools.js), and the status in Discord.
function apTools(st) {
  loadDcStatus();
  const card = (icon, key, ...kids) => h('section', { class: 'card' }, h('p', { class: 'ch' }, ic(icon, 's'), t(key)), ...kids);
  loadBuilds();
  const has = !B.list || buildGood().length > 0; // not known yet: most have one, and the window can add one as well
  const over = st.overlay && !(st.overlay_look || {}).hidden, auto = st.copy_card && over; // copying an item in the game is enough
  const tool = (id, icon, vars) => h('section', { class: 'card einl' }, h('span', { class: 'mk' }, ic(icon)), h('div', {}, h('b', {}, t('tools.' + id)), h('span', {}, t('tools.' + id + (id === 'builds' && B.list && !has ? '_none' : vars && vars.auto ? '_auto' : vars && 'over' in vars && !vars.over ? '_noover' : vars && vars.key === '–' ? '_nokey' : '_text'), vars))),
    h('button', { class: 'btn ter', 'aria-label': t(id === 'builds' && !has ? 'builds.add' : 'tools.open') + ': ' + t('tools.' + id), onclick: () => (id === 'builds' ? (has ? openBuild('') : goBuilds()) : opened(api('POST', '/api/tools/open', { tool: id }))) }, t(id === 'builds' && !has ? 'builds.add' : 'tools.open')));
  // The language of the names from the game (itemlang.go): English, or German for who plays in it (nixny, 29.12.).
  const names = h('section', { class: 'card wide' }, h('div', { class: 'setrow' },
    h('div', {}, h('b', {}, t('tools.names')), h('small', {}, t('tools.names_hint'))),
    h('div', { class: 'seg', role: 'group', 'aria-label': t('tools.names') }, ...[['en', 'English'], ['de', 'Deutsch']].map(([v, txt]) =>
      h('button', { type: 'button', 'data-k': 'names ' + v, 'aria-pressed': String(st.items === v), onclick: () => setSetting({ item_lang: v }) }, ic('check', 's'), txt)))));
  return [h('h2', {}, t('ap.tools')), h('p', { class: 'lead' }, t('tools.lead')),
    // In nixny's order (30.12.): crafting, build, check an item, exchange, Discord.
    h('div', { class: 'cards2 addon' }, tool('craft', 'amboss', { key: keyName('craft'), auto, over }),
      // A build stands at its character in the profile. Who has none there (no crew, no character yet) has it here.
      buildAtChar(st) || !B.list ? tool('builds', 'plan') : h('section', { class: 'card wide' }, buildPart('')),
      tool('item', 'suche', { key: keyName('item'), auto, over }), tool('prices', 'muenzen'),
      h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('chat', 's'), t('tools.status')),
        tgl([h('b', {}, t('tools.status_on')), h('small', {}, t('tools.status_hint'))], st.discord_status, async (on) => { await setSetting({ discord_status: on }); loadDcStatus(); }),
        // Always there, also while it is off: the card does not grow with the switch and nothing moves (nixny, 29.12.).
        h('p', { class: 'hlp zustand' }, dcLine(st))),
      names,
      // Their keys and what they show in the overlay stand here, not among the overlay's own (nixny, 29.12.).
      ...(st.overlay ? [
        card('schluessel', 'ovt.g_keys', tgl([h('b', {}, t('tools.copy_on')), h('small', {}, t('tools.copy_hint'))], st.copy_card, (on) => setSetting({ copy_card: on })),
          h('div', { class: 'keys addon' }, keyField(['glance', 'ap.key_glance'])), h('p', { class: 'hlp' }, t('tools.keys_hint')),
          // The card needs no key (nixny, 30.12.: "strg c als only shortcut"); who wants one finds it here.
          h('details', { class: 'adv', open: (S.fold || {}).cardkeys || null, ontoggle: (e) => { (S.fold = S.fold || {}).cardkeys = e.target.open; } }, h('summary', {}, t('crew.advanced')), h('p', { class: 'hlp' }, t('tools.keys_front')),
            h('div', { class: 'keys addon' }, ...[['item', 'ap.key_item'], ['craft', 'ap.key_craft']].map((f) => {
              const field = keyField(f);
              if (((st.overlay_look || {}).keys || {})[f[0]]) field.append(h('button', { class: 'lnk', 'aria-label': t('tools.key_none') + ': ' + t(f[1]), onclick: () => setSetting({ hotkeys: { [f[0]]: '' } }) }, t('tools.key_none')));
              return field;
            })))),
        card('play', 'ovt.g_try', h('div', { class: 'proben' }, ...[['glance', 'ovt.try_glance'], ['item', 'ovt.try_item']].map(([k, label]) => h('div', { class: 'addon' }, tryBtn(k, t(label))))),
          h('p', { class: 'hlp' }, t((st.overlay_look || {}).hidden ? 'tools.try_hidden' : 'ovt.try_hint')))]
        : [card('schluessel', 'ovt.g_keys', h('p', { class: 'hlp' }, t('tools.over_off')))])),
    h('p', { class: 'hlp' }, t('tools.ggg'))];
}

// dcLine says what Discord shows of it.
function dcLine(st) {
  if (!st.discord_status) return t('tools.status_off');
  if (st.watcher) return t('tools.status_watch');
  const d = (S.dcStatus || {}).d || {}, lines = (d.lines || []).filter(Boolean);
  const more = d.game && !(d.lines || [])[0] ? t('tools.status_char') : lines.length ? t('tools.status_lines', { lines: lines.join(' · ') }) : '';
  return t(d.conn === 'on' ? 'tools.status_shown' : d.conn === 'none' ? 'tools.status_nodc' : d.game ? 'tools.status_conn' : 'tools.status_wait') + (more ? ' ' + more : '');
}
// loadDcStatus asks what Discord shows: at once, or a little later if the last answer is still fresh (each answer
// draws the page again, which asks again).
async function loadDcStatus() {
  if (S.dcBusy) return;
  S.dcBusy = true;
  await pause(Math.max(0, 1500 - (Date.now() - (S.dcStatus || { at: 0 }).at)));
  const d = S.ap === 'werk' ? await api('GET', '/api/status') : null;
  S.dcBusy = false;
  if (!d || d.error) return;
  const news = JSON.stringify(d) !== JSON.stringify((S.dcStatus || {}).d);
  S.dcStatus = { at: Date.now(), d };
  if (news && S.ap === 'werk') refresh(true);
}

// apPerf is the page "Performance" (design §73): what the app needs now, as a whole (four tiles), per part, and the
// traffic per way. The page is built once; perfPaint then only changes the texts that differ, so a selection and the
// focus stay. perfShape says when a row comes or goes: then, and only then, the page is built anew.
let perfLive = [];
const perfShape = (d) => [...(d.parts || []).map((p) => p.id + (p.on ? 1 : 0)), ...(d.ways || []).map((w) => w.id)].join();
function perfPaint() { for (const f of perfLive) f(); }
function apPerf() {
  perfLive = [];
  const live = (e, f) => { const put = () => { const v = f(); if (e.textContent !== v) e.textContent = v; }; put(); perfLive.push(put); return e; };
  const D = () => S.perf || {};
  const tot = () => D().total || {};
  const net = () => D().net || {};
  const part = (id) => (D().parts || []).find((p) => p.id === id) || {};
  const way = (id) => (D().ways || []).find((w) => w.id === id) || {};
  const has = (id) => (D().ways || []).some((w) => w.id === id);
  // Whole numbers from ten on, one decimal below: that is as much as anybody reads, and the columns stay narrow.
  const num = (v) => medNum(v, v < 9.95 ? 1 : 0);
  const size = (b) => (b == null ? ['–', ''] : b > 0 && b < 1024 ? ['< 1', 'KB'] : b < 1048576 ? [medNum(b / 1024, 0), 'KB'] : b < 1073741824 ? [num(b / 1048576), 'MB'] : [num(b / 1073741824), 'GB']);
  const sz = (b) => size(b).filter(Boolean).join(' ');
  // Shares are of the whole computer, so most are far below one percent: two decimals there, else nearly all read 0,0.
  const fine = (v) => (v < 0.995 ? medNum(v, 2) : num(v));
  const pct = (v) => (v == null ? '–' : medNum(v, v < 0.995 ? 2 : 1) + ' %');
  const tile = (icon, key, val, unit, sub) => h('div', {}, h('span', {}, ic(icon, 's'), t(key)), h('b', {}, live(document.createTextNode(''), val), live(h('small', {}), unit)), live(h('em', {}), sub));
  const cell = (cls, f) => live(h('td', { class: 'r' + (cls ? ' ' + cls : '') }), f);
  const head = (cols) => [h('colgroup', {}, h('col', {}), ...cols.map(() => h('col', { class: 'n' }))),
    h('thead', {}, h('tr', {}, h('td', {}), ...cols.map(([text, now, say]) => h('th', { class: 'r' + (now ? ' j' : ''), scope: 'col', 'aria-label': say || null }, text))))];
  const name = (key, sub) => h('th', { scope: 'row' }, t(key), sub ? h('small', {}, sub) : '');
  // A part that is not open keeps its average and peak: the row turns grey and says so beside the name.
  const parts = (D().parts || []).map(({ id, on }) => h('tr', { class: on ? null : 'aus' }, name('perf.p_' + id, on ? '' : t('perf.off')),
    cell('j', () => pct(part(id).cpu)), cell('', () => pct(part(id).avg)), cell('', () => pct(part(id).max)), cell('j', () => sz(part(id).ram)), cell('', () => sz(part(id).ram_max))));
  const ways = (D().ways || []).map(({ id }) => h('tr', {}, name('perf.w_' + id, ['crew', 'tailscale', 'other'].includes(id) ? t('perf.w_' + id + '_sub') : ''),
    cell('j', () => sz(way(id).in_min)), cell('j', () => sz(way(id).out_min)), cell('', () => sz(way(id).in)), cell('', () => sz(way(id).out))));
  return [h('h2', {}, t('ap.perf')), h('p', { class: 'lead' }, t('perf.lead')),
    h('div', { class: 'zahlen fest' },
      tile('chip', 'perf.cpu', () => (tot().cpu == null ? '–' : fine(tot().cpu)), () => (tot().cpu == null ? '' : '%'), () => (tot().cpu == null ? ' ' : t('perf.avg_max', { avg: fine(tot().avg), max: fine(tot().max) }))),
      tile('speicher', 'perf.ram', () => size(tot().ram)[0], () => size(tot().ram)[1], () => (tot().ram == null ? ' ' : t('perf.max', { max: sz(tot().ram_max) }))),
      tile('download', 'perf.in', () => size(net().in_min)[0], () => (net().in_min == null ? '' : t('perf.per_min', { unit: size(net().in_min)[1] })), () => (net().in == null ? ' ' : t('perf.total', { total: sz(net().in) }))),
      tile('upload', 'perf.out', () => size(net().out_min)[0], () => (net().out_min == null ? '' : t('perf.per_min', { unit: size(net().out_min)[1] })), () => (net().out == null ? ' ' : t('perf.total', { total: sz(net().out) })))),
    h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('tacho', 's'), t('perf.parts'), h('span', { class: 'nb' }, t('perf.whole'))),
      h('table', { class: 'pf' }, ...head([[t('perf.cpu'), 1], ['Ø'], ['max'], [t('perf.ram'), 1], ['max']]), h('tbody', {}, ...parts)),
      // Windows, several windows open: one row stands for all of them (perf.go), and a line says why.
      (D().parts || []).some((p) => p.id === 'shared') ? h('p', { class: 'hlp' }, t('perf.shared_hint')) : ''),
    h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('verteilen', 's'), t('perf.net'), h('span', { class: 'nb' }, t('perf.since'))),
      h('table', { class: 'pf' }, ...head([['↓ ' + t('perf.min'), 1, t('perf.in_min_say')], ['↑ ' + t('perf.min'), 1, t('perf.out_min_say')], ['↓ ' + t('perf.all'), 0, t('perf.in_say')], ['↑ ' + t('perf.all'), 0, t('perf.out_say')]]), h('tbody', {}, ...ways)),
      // What Tailscale needs for itself has its row where the app can ask its built-in one; an installed one tells nothing.
      h('p', { class: 'hlp' }, t(has('crew') && !has('tailscale') ? 'perf.net_hint_own' : 'perf.net_hint')))];
}

// perfWatch keeps the page "Performance" supplied (the design's rules, §73): one reading every two seconds while the
// page is in the document and the window can be seen. The app measures only when it is asked (perf.go), so this page
// is the only thing that makes it look, and it stops by itself. Leaving the page drops the readings: the next visit
// starts with dashes, as its first line says ("measured since you opened this page").
function perfWatch() {
  const here = !!document.querySelector('table.pf');
  if (!here) S.perf = null;
  const run = here && !document.hidden;
  if (run === !!S.perfTimer) return;
  if (run) { S.perfTimer = setInterval(perfTick, 2000); perfTick(); } else { clearInterval(S.perfTimer); S.perfTimer = 0; }
}
// perfTick takes one reading. The same rows as before: only the texts change (perfPaint), a selection and the focus
// stay. A row came or went (a window was opened, the first reading): the page is built anew.
async function perfTick() {
  const d = await api('GET', '/api/perf');
  if (!S.perfTimer || !d || d.error || !d.parts) return; // the page was left meanwhile
  const was = S.perf;
  S.perf = d;
  if (was && perfShape(was) === perfShape(d)) perfPaint(); else refresh(true);
}

// spinOn keeps the waiting signs turning over a redraw: a new element starts its turn at the top, so a page drawn every
// two seconds showed a wheel that jumps back each time (nixny, 28.12.: "die lade aniamtion ... ist bugged"). They all
// follow the page's one clock instead.
function spinOn(box) {
  for (const s of box.querySelectorAll('.spin')) for (const a of s.getAnimations()) a.startTime = 0;
}
// logWatch: while the log is being read, only the line and the bar move on (in the settings' card, in the message at the
// top); the page is drawn anew when it is done.
function logWatch() {
  const run = !!((S.state || {}).log_read || {}).busy && !document.hidden;
  if (run === !!S.logTimer) return;
  if (run) S.logTimer = setInterval(logTick, 500); else { clearInterval(S.logTimer); S.logTimer = 0; }
}
// menuWatch: on the assistant's page about the overlay's keys, the lines get their checks as the keys are used. The app
// counts them; what counted before the page came does not matter. Asking keeps the overlay's window ready as well, so
// the menu is there at once. The page is not drawn anew for it.
function menuWatch() {
  const w = S.wiz || {}, run = !!(w.active && w.step === 6 && w.menuPage && (S.state || {}).webview2) && !document.hidden;
  if (run) menuPaint(true);
  if (run === !!S.menuTimer) return;
  if (run) { S.menuTimer = setInterval(menuTick, 300); menuTick(); } else { clearInterval(S.menuTimer); S.menuTimer = 0; }
}
// keysLeft: which of them are still to be pressed. One that was taken away in the settings cannot be, and is not waited for.
const keysLeft = (w) => ['menu', 'sound', 'show'].filter((k) => keyCaps(k).length && !(w.menuDone || {})[k]);
const keysDone = (w) => !!w.menuDone && !keysLeft(w).length;
async function menuTick() {
  if (S.menuAsk) return; // the last question is still on its way
  S.menuAsk = true;
  let d = null;
  try { d = await api('GET', '/api/overlay/menu' + (document.hasFocus() ? '' : '?away=1')); } catch (e) { /* the app is restarting */ }
  S.menuAsk = false;
  const w = S.wiz || {};
  if (!d || !d.used || !w.menuPage) return;
  if (!w.menuFrom) { w.menuFrom = d.used; w.menuDone = {}; }
  const before = keysDone(w);
  for (const k of ['menu', 'sound', 'show']) if (d.used[k] > (w.menuFrom[k] || 0)) w.menuDone[k] = true;
  menuPaint();
  wizKeep(w);
  if (!before && keysDone(w)) setTimeout(refresh, 400); // "Next" is free, after the last check has popped up
}
function menuPaint(still) {
  const list = document.querySelector('.lern'), done = (S.wiz || {}).menuDone || {};
  if (!list) return;
  const lines = [...list.querySelectorAll('li')], next = lines.find((x) => x.dataset.lern === keysLeft(S.wiz || {})[0]);
  if (!still) list.classList.remove('still'); // a check that comes now jumps in, one drawn again does not
  for (const x of lines) { x.classList.toggle('ok', !!done[x.dataset.lern]); x.classList.toggle('dran', x === next); }
  const lead = document.getElementById('lernlead'), text = t(next ? 'wiz.keys_lead' : 'wiz.keys_done');
  if (lead && lead.textContent !== text) { lead.textContent = text; if (!next && !still && window.crewKlick) crewKlick.play('done'); }
}
async function logTick() {
  if (S.logAsk) return; // the last question is still on its way
  S.logAsk = true;
  let st = null;
  try { st = await api('GET', '/api/state'); } catch (e) { /* the app is restarting */ }
  S.logAsk = false;
  if (!S.logTimer || !st || !st.version) return; // no answer; st.error is only what the app has to say, and the bar stood still with it
  const L = st.log_read || {}, box = document.querySelector('[data-log]'); // the settings' card
  if (!L.busy) { clearInterval(S.logTimer); S.logTimer = 0; return refresh(true); }
  S.state.log_read = L;
  logNote(L);
  if (!box) return;
  box.querySelector('.zahl').textContent = logDone(L);
  box.querySelector('.bar i').style.width = logPart(L); // data: how far it is (allowed exception)
}
// logBar is the bar of both places.
const logBar = (L) => {
  const bar = h('i');
  bar.style.width = logPart(L); // data: how far it is (allowed exception)
  return h('span', { class: 'bar' }, bar);
};
// logNote: while the log is read, after the setup above all, a message at the top says so, in the same place and shape
// as every other one, but orange, with the turning ring and a bar that shows how far it is (nixny, 28.12.: "soll oben
// eine meldung sein in orange log wird gelesen mit auch dem lade kreis und balken", "wie eine richtige meldung"). It
// stands on every page until all is read ("die bleibt ... bis es fertig ist"); only X puts it away. Another message goes
// first, then this one comes back. Who pressed the button in the settings sees it in the card there, not twice.
function logNote(L) {
  const el = document.getElementById('ban');
  if (!el) return;
  const mine = el.dataset.kind === 'log', on = el.classList.contains('on');
  if (!L.busy || S.logShut || (S.logHere && S.ap === 'ein') || (S.wiz && S.wiz.active)) { if (mine && on) banOff(el); return; }
  if (on && !mine) return;
  if (!on || !el.querySelector('.bar i')) {
    clearTimeout(msg.timer);
    msgHold.sync = null;
    el.classList.remove('hold', 'endgueltig');
    // "mit zahlen wie viel von wie viel" (nixny). The number runs on twice a second: it is not read out, the title is.
    el.replaceChildren(h('span', { class: 'mk' }, ic('zeit')), h('div', {}, h('b', {}, t('settings.read_row')), h('span', { class: 'zahl', 'aria-live': 'off' })),
      h('button', { class: 'close', 'aria-label': t('ui.close'), onclick: () => { S.logShut = true; banOff(el); } }, ic('x')), logBar(L));
    el.dataset.kind = 'log';
    el.classList.add('on');
    standShow(); // the page makes room
  }
  el.querySelector('.zahl').textContent = L.total ? logDone(L) : '';
  el.querySelector('.bar i').style.width = logPart(L); // data: how far it is (allowed exception)
}
// logGot says what the last reading added; nothing where it added nothing.
const logGot = (L) => ['deaths', 'levels'].filter((k) => L[k] > 0).map((k) => t('settings.read_' + k, { n: L[k] })).join(t('settings.read_and'));
// logOver: did a reading end since the page last looked? It may be over before the page saw it begin: the page looks every
// two seconds, and not at all while somebody types or the window is hidden (found by the Mac session, 28.12.: 140 MB were
// read in between, and nothing said so). So it goes by when the last one ended, not by having seen it run.
function logOver(L) {
  const was = S.logSeen, now = L.busy ? 'busy' : L.at || L.error ? (L.at || 0) + ' ' + (L.error || '') : '';
  S.logSeen = now;
  return was !== undefined && !L.busy && !!now && now !== was;
}
// logEnded: a message says what came of it, in the place of the orange one. Read by the button in the settings, the card there says it.
function logEnded(L) {
  const here = S.logHere && S.ap === 'ein';
  S.logShut = S.logHere = false;
  if (here || (S.wiz && S.wiz.active)) return;
  if (['log.none', 'log.no_crew'].includes(L.error)) return; // the overview says so itself, with the way to solve it
  if (L.error) return msg(errText(L.error), true);
  const got = logGot(L);
  msg(got ? t('settings.read_added', { what: got }) : t('settings.read_none'));
}
const logDone = (L) => (L.total ? t('settings.read_of', { done: logBytes(L.done), total: logBytes(L.total) }) : t('settings.read_hint'));
const logPart = (L) => (L.total ? Math.min(100, L.done / L.total * 100).toFixed(1) : 0) + '%';

// gameRows is the settings' card "game" (design §144): one row for each thing to do, a name, one line that says how it
// stands, the button at the right. Everything longer comes only when it is needed.
function gameRows(st) {
  const L = st.log_read || {}, none = !!st.log_looked && !st.watcher && !st.log_file && !st.log_path;
  const row = (title, line, ...right) => h('div', { class: 'setrow' }, h('div', {}, h('b', {}, title), line), ...right);
  const warn = (text) => h('small', { class: 'warnt' }, ic('warn', 's'), text);
  // 1. The log: found by itself, or picked with the system's file dialog (wish from the Mac test, 21.12.). Only where
  // that cannot open is there a field to type into.
  const setLog = async (path) => {
    const r = await api('POST', '/api/settings', { log_path: path });
    if (r.error) return msg(errText(r.error), true);
    S.logField = false;
    await refresh();
    msg(t(path.trim() ? 'settings.saved' : 'settings.log_auto_on'));
  };
  const pick = h('button', { type: 'button', class: 'btn ter', onclick: async () => {
    const r = await api('POST', '/api/pick-log', {});
    if (r.error) { S.logField = true; refresh(); return msg(errText(r.error), true); }
    if (r.path) { await refresh(); msg(t('settings.saved')); }
  } }, t('settings.log_pick'));
  const where = st.log_path || st.log_file;
  const log = row(t('settings.log_path'), S.logField ? h('input', { id: 'logp', class: 'inp', value: st.log_path || '', placeholder: st.log_file || t('settings.log_auto'), 'aria-label': t('settings.log_path'), onchange: (e) => setLog(e.target.value) })
    : none ? warn(t('settings.log_none')) : h('small', { class: 'pfad', title: where || null }, h('bdi', {}, where || t('settings.log_auto'))), pick);
  if (st.log_path) log.firstChild.append(h('button', { type: 'button', class: 'lnk', onclick: () => setLog('') }, t('settings.log_auto_btn')));
  // 2. Reading it again (nixny, 28.12.: "einen button der heisst log neu einlesen? und während das passiert so ein warte
  // icon"). st.log_read: {busy, done, total} in bytes while it reads, by this button or by itself; {at, deaths, levels}
  // of the last time; error where it failed.
  let line = h('small', {}, t('settings.read_hint'));
  if (L.busy) line = h('small', { class: 'zahl' }, logDone(L));
  else if (L.error && !none) line = warn(errText(L.error));
  else if (L.at) {
    const got = logGot(L);
    line = h('small', {}, got ? [ic('check', 's'), h('strong', {}, t('settings.read_added', { what: got }))] : t('settings.read_nothing'), ' · ' + logWhen(L.at));
  }
  const again = h('button', { type: 'button', class: 'btn ter', id: 'logread', disabled: L.busy || none, onclick: async () => {
    again.disabled = S.logHere = true;
    const r = await api('POST', '/api/log/read', {});
    if (r.error) { again.disabled = S.logHere = false; return msg(errText(r.error), true); }
    refresh();
  } }, ...(L.busy ? [h('span', { class: 'spin' }), t('settings.read_busy')] : [t('settings.read_btn')]));
  const read = row(t('settings.read_title'), line, again);
  if (!L.busy) read.firstChild.setAttribute('role', 'status'); // not while the number runs: it would be read out twice a second
  if (L.busy) { read.setAttribute('data-log', '1'); read.firstChild.append(logBar(L)); }
  // 3. The two commands of the game whose answers the app reads: a click copies one, and only then comes when to use it.
  // They stood in the dashboard's profile; nixny, 28.12.: "die buttons würde ich bei einstellungen bei spiellog machen.
  // und dashbaord rausnehmen".
  const cmd = (c) => {
    const b = h('button', { type: 'button', class: 'btn ter', 'aria-label': t('settings.cmd_copy', { cmd: c }), onclick: async () => {
      try { await navigator.clipboard.writeText(c); } catch (e) { return msg(t('err.unknown'), true); }
      saved(b, t('p2p.copied'));
      msg(t('settings.cmd_when', { cmd: c }));
    } }, h('code', {}, c), ic('kopie', 's'));
    return b;
  };
  return [log, read, row(t('settings.cmd_title'), h('small', {}, t('settings.cmd_text')), h('div', { class: 'befpaar' }, cmd('/deaths'), cmd('/played')))];
}
// The time of today, else the day: with both the line did not fit in one.
const logWhen = (unix) => {
  const d = new Date(unix * 1000);
  return d.toDateString() === new Date().toDateString() ? d.toLocaleTimeString(S.lang, { hour: '2-digit', minute: '2-digit' }) : d.toLocaleDateString(S.lang, { day: '2-digit', month: '2-digit' });
};
const logBytes = (n) => (n < 1073741824 ? medNum(n / 1048576, 0) + ' MB' : medNum(n / 1073741824, 1) + ' GB');

// uninstallAsk asks whether to uninstall and does it: the button in the settings, and Windows' list of installed apps
// (st.uninstall_asked, app/desktop/install.go).
async function uninstallAsk(st) {
  const dev = st.platform === 'darwin' ? 'Mac' : 'PC';
  // The creator of a crew without a server is the only one who can manage it; leaving asks to hand it over,
  // and uninstalling said nothing (the Mac session's question, 25.12.). Said first, with the way to the
  // members, and only to them while others are in the crew. The list names only what applies to this player:
  // a crew without a server, one on a server, or solo. On a Mac all goes to the Trash (uninstall.l2@mac).
  // On Windows a rule in the firewall may stay (only an administrator can delete it; the Windows session, 25.12.).
  const p = st.p2p || {}, others = stillIn(p).length > 1;
  const stays = p.on ? t(p.creator && !others ? 'uninstall.l3_alone' : 'uninstall.l3') : st.logged_in && !(st.solo || {}).on ? t('uninstall.l3_server') : '';
  const first = p.on && p.creator && others ? (shut) => note(t('uninstall.give'), t('uninstall.give_sub', { crew: p.crew || '' }),
    h('button', { class: 'btn ter', onclick: () => { shut(); S.ap = 'crew'; (S.fold = S.fold || {}).members = true; S.jump = 'fold-members'; refresh(); } }, t('uninstall.give_btn'))) : null;
  if (!await dialog({ danger: true, title: t('uninstall.title'), text: t('uninstall.confirm', { device: dev }), first,
    list: [t('uninstall.l1'), t('uninstall.l2', { device: dev }), st.platform === 'windows' && t('uninstall.l_firewall'), stays].filter(Boolean), ok: t('uninstall.btn'), hold: true })) return;
  // One run: leaving the crew's network can take up to 20 seconds, and the button must not start a second one.
  if (S.uninstalling) return;
  S.uninstalling = true;
  msg(t('uninstall.busy'), 'danger');
  const r = await api('POST', '/api/uninstall', {});
  if (r.error) { S.uninstalling = false; return msg(errText(r.error), true); }
}

function apSettings(st) {
  const up = st.update || {};
  const out = [h('h2', {}, t('settings.title'))];
  // Four groups, each a card with its heading (design §37): the app, updates, the game, setting up again; two columns
  // in the wide window (.cards2, §38), the game (a long path) and the last one over the whole width. Language and game log were one group
  // "general" before, which had nothing to do with each other (nixny, 23.12.).
  const gen = [], game = [], upd = [];
  const seg = (label, cur, opts, set) => h('div', { class: 'fld' }, h('label', {}, label), h('div', { class: 'seg' }, ...opts.map(([v, txt]) =>
    h('button', { 'aria-pressed': String(cur === v), onclick: () => set(v) }, ic('check', 's'), txt))));
  const lang = seg(t('lang'), S.lang, [['de', 'Deutsch'], ['en', 'English']], setLang);
  lang.append(h('small', { class: 'hlp' }, t('lang.hint')));
  gen.push(lang);
  game.push(...gameRows(st));
  // How the app runs: closing the window keeps it in the menu bar or tray, and starting with the system. They stood
  // on the overview before (nixny, 23.12.: settings belong here).
  // Each a row with a short name, a small line under it and the switch at the right (the long texts in brackets are gone).
  const sw = (name, hint, on, set) => h('div', { class: 'setrow' }, h('div', {}, h('b', {}, name), hint ? h('small', {}, hint) : ''), tgl(name, on, set, { solo: true }));
  if (st.tray) gen.push(sw(t('settings.bg'), t('settings.bg_hint'), !st.quit_on_close, (on) => setSetting({ quit_on_close: !on })));
  if (st.autostart_ok) gen.push(sw(t('settings.auto'), st.platform === 'darwin' ? '' : t('settings.auto_hint'), st.autostart, (on) => setSetting({ autostart: on })));
  // The app's own feedback for ears and hands (klick.js): quiet click sounds, and on the Mac a pulse on the trackpad.
  // Switching one on is its own sample (found by the Mac session: it stayed silent, where one expects to hear it).
  const K = window.crewKlick, loud = !(st.overlay_look || {}).muted;
  gen.push(sw(t('settings.klick'), t('settings.klick_hint'), st.ui_sound, (on) => { if (on && K) { K.set({ sound: loud }); K.play('on'); } setSetting({ ui_sound: on }); }));
  if (st.platform === 'darwin') gen.push(sw(t('settings.haptic'), t('settings.haptic_hint'), st.ui_haptic, (on) => { if (on && K) { K.set({ haptic: true }); K.pulse('level'); } setSetting({ ui_haptic: on }); }));
  gen.push(h('div', { class: 'setrow' }, h('div', {}, h('b', {}, t('privacy.title')), h('small', {}, t('privacy.hint'))),
    h('button', { type: 'button', class: 'btn ter', onclick: privacyDialog }, t('privacy.open'))));
  // WebView2 (decision B, point H): needed for the app window and the overlay on Windows.
  if (st.platform === 'windows') gen.push(h('p', { class: 'hlp' }, st.webview2 ? t('webview2.ok', { v: st.webview2 }) : t('webview2.missing')));
  if (!st.self_update) upd.push(h('p', { class: 'hlp' }, t('settings.update_none'))); // no self-update on this platform (yet)
  else {
    upd.push(seg(t('settings.update_when'), st.update_mode, [['auto', t('settings.update_auto')], ['notify', t('settings.update_notify')]], (v) => setSetting({ update_mode: v })));
  }
  // Looking now: an app that stays open looks by itself only every few hours (nixny, 28.12.: "der aufm mac hat sich gar nicht geupdatet").
  if (st.self_update && !up.ready && !up.available) {
    const look = h('button', { type: 'button', class: 'btn ter', onclick: async () => {
      look.disabled = true;
      const r = await api('POST', '/api/update/look', { now: true });
      look.disabled = false;
      if (r.error) msg(errText(r.error), true); else if (!r.found) msg(t('update.newest', { v: st.version }));
      refresh();
    } }, t('update.look'));
    upd.push(h('div', { class: 'arow' }, look));
  }
  if (up.ready) upd.push(h('p', {}, t('update.ready', { v: up.ready })));
  else if (up.available) {
    upd.push(h('div', { class: 'arow' }, h('span', {}, t('update.available', { v: up.available })),
      up.busy ? h('progress', { value: up.done, max: up.total || 1 }) : st.update_mode === 'notify'
        ? h('button', { class: 'btn sec', onclick: async () => { await api('POST', '/api/update/download', {}); refresh(); } }, t('update.download')) : ''));
  } else if (st.self_update && ((st.p2p || {}).outdated || st.error === 'p2p.outdated')) upd.push(h('p', { class: 'hlp' }, t('update.none_yet'))); // sent here for an update that is not there yet
  if (up.error) upd.push(h('p', { class: 'hlp warnt' }, ic('warn', 's'), errText(up.error)));
  // Set up again (wish from the Mac test, 21.12.): run the assistant once more, or start from scratch.
  const again = (later) => { S.wiz = { active: true, step: 1, mode: '', again: !!later }; S.wizDrawn = 0; refresh(); }; // later: not after a reset
  const dev = st.platform === 'darwin' ? 'Mac' : 'PC';
  const card = (icon, key, cls, ...kids) => h('section', { class: 'card' + (cls ? ' ' + cls : ''), id: key === 'ap.update' ? 'set-upd' : null }, h('p', { class: 'ch' }, ic(icon, 's'), t(key)), ...kids);
  out.push(h('div', { class: 'cards2' }, card('zahnrad', 'set.g_app', '', ...gen), card('upload', 'ap.update', '', ...upd), card('akt', 'set.g_game', 'wide', ...game), card('pfeil', 'reset.title', 'wide',
    h('div', { class: 'setrow' }, h('div', {}, h('b', {}, t('reset.wizard')), h('small', {}, t('reset.wizard_hint'))),
      h('button', { class: 'btn ter', onclick: () => again(true) }, t('reset.wizard_btn'))),
    h('div', { class: 'setrow' }, h('div', {}, h('b', {}, t('reset.all')), h('small', {}, t('reset.all_hint'))),
      h('button', { class: 'btn ter dangerbtn', onclick: async () => {
        if (!await dialog({ danger: true, title: t('reset.sure'), text: t('reset.all_confirm'), list: [t('reset.all_l1'), t('reset.all_l2'), t('reset.all_l3')], ok: t('reset.all_btn'), hold: true })) return;
        const r = await api('POST', '/api/reset', {});
        if (r.error) return msg(errText(r.error), true);
        again();
      } }, t('reset.all_btn'))),
    // Uninstall (wish from the Mac test, 22.12.): the app removes its data and itself; nothing is left behind.
    h('div', { class: 'setrow' }, h('div', {}, h('b', {}, t('uninstall.title')), h('small', {}, t('uninstall.hint', { device: dev }))),
      h('button', { class: 'btn ter dangerbtn', onclick: () => uninstallAsk(st) }, t('uninstall.btn'))))));
  // Grinding Gear Games asks apps for its game to say so where people see it; the dashboard's foot and the README do,
  // the app window did not (found by the infrastructure session, 27.12.).
  out.push(h('p', { class: 'hlp' }, t('ap.notice')));
  return out;
}

const FEED_EV = { death: ['tod', 'tod'], level: ['lvl', 'level'], act: ['lvl', 'akt'], map: ['map', 'map'], crash: ['crash', 'absturz'] };

function p2pOverview(p) {
  const out = [];
  const hm = (at) => new Date(at).toLocaleTimeString(S.lang, { hour: '2-digit', minute: '2-digit' });
  const own = p2pFault(p) === 'setup' && !!p.addr;
  const role = p.creator ? t('role.creator') : t('role.member');
  out.push(h('div', { class: 'live3' },
    p.resting && (S.state || {}).resting
      ? h('div', { class: 'lv', title: t('ap.rest_hint') }, ic('mond', 's'), h('span', {}, t('crew.reachable')), h('b', {}, t('ap.s_rest')))
      // The crew's network is missing but this PC has a Tailscale of its own: only who is in that one reaches the
      // app, so no green "reachable" under the warning that says nobody does (found by the Mac session).
      : own ? h('div', { class: 'lv' }, ic('warn', 's'), h('span', {}, t('crew.reachable')), h('b', {}, t('crew.reach_own')))
        // Over Discord only: there is no address; the app looks there every few seconds while it is awake.
        : p.meet_only ? h('div', { class: 'lv' }, p.meet_error ? ic('warn', 's') : h('span', { class: 'pulse' }), h('span', {}, t('crew.reachable')), h('b', {}, t('meet.via')))
          // Green only once somebody got through (p.heard "yes"); until then the address alone proves nothing (design §99).
          : !p.addr || p.resting ? h('div', { class: 'lv' }, ic('warn', 's'), h('span', {}, t('crew.reachable')), h('b', {}, t('crew.not_reachable_short')))
            : h('div', { class: 'lv' }, p.heard === 'yes' ? h('span', { class: 'pulse' }) : ic(p.heard === 'no' ? 'warn' : 'zeit', 's'), h('span', {}, t('crew.reachable')), h('b', {}, p.heard === 'no' ? t('heard.short') : p.addr.replace(/^https?:\/\//, ''))),
    h('div', { class: 'lv' }, ic('verteilen', 's'), h('span', {}, t('crew.sync')), h('b', {}, p.meet_only ? (p.meet_at ? t('meet.sync_val', { time: hm(p.meet_at) }) : '–')
      : p.last_sync ? t('crew.sync_val', { n: p.reached, of: p.tried, time: hm(p.last_sync) }) : '–')),
    h('div', { class: 'lv' }, ic('crew', 's'), h('span', {}, t('p2p.role')), h('b', {}, role))));
  out.push(h('div', { class: 'arow' }, h('button', { class: 'btn ter', onclick: async () => { await api('POST', '/api/p2p/sync', {}); setTimeout(refresh, 2000); } }, ic('verteilen', 's'), t('p2p.sync_now'))));
  // Problems, each with the way to solve it.
  const toConn = (label) => h('button', { class: 'btn ter', onclick: () => showPart('crew-conn') }, label);
  if (!p.addr && !p.meet_only) out.push(prob(t('crew.problem_unreachable'), t('p2p.not_reachable'), toConn(t('crew.to_connection'))));
  if (p2pRefused(p)) out.push(prob(t('crew.problem_refused'), t('p2p.refused')));
  if (p.heard === 'no') out.push(heardProb(p));
  if (p.creator && p.tailnet_lent) out.push(prob(t('crew.problem_setup_title'), t(p.meet ? 'p2p.tailnet_lent_meet' : 'p2p.tailnet_lent'), toConn(t('crew.setup_now'))));
  // Over Discord only is a makeshift, and the page keeps saying so (nixny: "eindringlich"), with the way out of it.
  if (p.meet_only) out.push(prob(t('meet.only_title'), t(p.creator ? 'meet.only_text' : 'meet.only_text_member'),
    // A member changes over with a code that brings Tailscale: the button leads to the field for it.
    p.creator ? toConn(t('meet.to_tailscale')) : h('button', { class: 'btn ter', onclick: () => { (S.fold = S.fold || {}).rejoin = true; refresh().then(() => showPart('crew-rejoin')); } }, t('alarm.refused_btn'))));
  // What the meeting point last said, if it went wrong (the crew moving on without this player is "refused" above).
  if (p.meet_error && p.meet_error !== 'p2p.meet_out') out.push(prob(t('meet.problem'), errText(p.meet_error), toConn(t('crew.to_connection'))));
  // What happened lately. (The members are listed once on the crew page, in the list that manages them.)
  const top = out.splice(0);
  const fault = p2pFault(p);
  // What is wrong, and the makeshift, stand above the numbers: the one thing that stops everything alone, or else all.
  const rows = top.filter((x) => x.classList.contains('probl')), rest = top.filter((x) => !rows.includes(x));
  // Removed: the field for the new code stands open right under the warning, which then needs no button of its own
  // (it was folded away at the end of the page, below the window's edge; found by the Mac session, 23.12.).
  const back = p2pRefused(p) && !p.creator ? p2pRejoinPart(p) : [];
  const text = fault ? faultText(fault, p) : [];
  if (fault === 'refused') text[2] = '';
  const solve = () => {
    if (fault !== 'meet' || !p.creator) return showPart('crew-conn');
    (S.fold = S.fold || {}).dc = true;
    refresh().then(() => showPart('crew-meet'));
  };
  const probs = fault && fault !== 'unreachable' ? [prob(text[0], text[1], text[2] ? h('button', { class: 'btn ter', onclick: solve }, text[2]) : '')] : rows;
  top.splice(0, top.length, ...(probs.length ? [h('section', { class: 'card' }, ...probs)] : []), ...back, ...rest);
  const feed = (p.feed || []).slice(0, 12).map((f) => {
    const ev = FEED_EV[f.type] || ['', 'meldung'];
    return h('div', { class: 'fe ' + ev[0] }, h('span', { class: 'mk' }, ic(ev[1])), h('div', {}, feedLine(f), h('time', {}, new Date(f.at * 1000).toLocaleString(S.lang, { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' }))));
  });
  out.push(fold('feed', 'meldung', t('p2p.feed_title'), feed.length ? String(feed.length) : '', feed.length ? h('div', { class: 'feed' }, ...feed) : h('p', { class: 'hlp' }, t('p2p.feed_empty'))));
  return { top, feed: out };
}

// leaveP2P is the button that leaves a crew without a server, after a question (text).
const leaveP2P = (text) => h('button', { class: 'btn ter dangerbtn', onclick: async () => {
  if (!await dialog({ title: t('crew.leave'), text: t(text), ok: t('crew.leave'), hold: true })) return;
  const r = await api('POST', '/api/p2p/leave', {});
  if (r.error) return msg(errText(r.error), true);
  await refresh();
  // untold: nobody was there to hear it; the app tells the crew later, by itself.
  if (r.warning) msg(errText(r.warning), true); else if (r.untold) msg(t('p2p.left_untold'));
} }, t('crew.leave'));

// p2pStopped is the crew page while the crew does not run (design §94). The app could not open its copy of the crew, so it
// knows no name, no role, no address and no way in; until 24.12. the page showed all of that anyway, empty or wrong, and
// "Sync now" (found by the Mac session). What still works is leaving. The app cannot tell whether this is the creator, who
// otherwise hands the crew over first, so the question says what that would mean.
const p2pStopped = () => [
  h('section', { class: 'card' }, prob(...faultText('stopped', {}).slice(0, 2), h('button', { class: 'btn ter', onclick: faultGo('stopped') }, faultText('stopped', {})[2])), h('div', { class: 'setrow' }, h('div', {}, h('b', {}, t('crew.leave')), h('small', {}, t('p2p.leave_stopped'))), leaveP2P('p2p.leave_stopped')))];

// p2pConnection: Tailscale, the meeting point on Discord, the player's key, leaving and (creator) deleting the crew;
// the setup guide.
function p2pConnection(p) {
  const out = [];
  // Also after a crew was handed over: it still runs over the former creator's Tailscale access, and this app
  // cannot let anyone in until it has its own (tailnet_lent).
  if (p.creator && (!p.builtin_tailscale || p.tailnet_lent)) {
    const g = p2pSetupGuide();
    // A crew that began over Discord only gets Tailscale the same way; its members then need a new code.
    out.push(h('section', { class: 'card' }, h('p', { class: 'ch', id: 'setup-title' }, ic('schluessel', 's'), t(p.meet_only ? 'meet.to_tailscale_title' : 'p2p.setup_title')),
      p.meet_only ? h('p', { class: 'hlp' }, t('meet.to_tailscale_hint')) : p.tailnet_lent ? h('p', { class: 'hlp' }, t(p.meet ? 'p2p.tailnet_lent_meet' : 'p2p.tailnet_lent') + ' ' + t('p2p.tailnet_lent_next')) : '',
      h('div', { class: 'guide' }, g.path, ...g.body, h('div', { class: 'gfoot' }, ...g.acts))));
  }
  const row = (title, sub, action) => h('div', { class: 'setrow' }, h('div', {}, h('b', {}, title), h('small', {}, sub)), action || '');
  out.push(h('section', { class: 'card' },
    row(t('p2p.tailnet_title'), p.meet_only ? t('meet.tailnet_none') : p.builtin_tailscale ? t('p2p.tailnet_builtin') : t('p2p.tailnet_installed') + (p.tailnet_auto ? ' ' + t('p2p.tailnet_auto_on') : '')),
    row(t('meet.title'), (p.meet || p.meet_only ? t(p.meet_only ? 'meet.on_only' : 'meet.on') : t('meet.off')) + (p.meet_at && (p.meet || p.meet_only) ? ' ' + t('meet.at', { time: new Date(p.meet_at).toLocaleTimeString(S.lang) }) : '') + (p.meet_error ? ' · ' + errText(p.meet_error) : '')),
    row(t('p2p.key_title'), t('p2p.key_intro'))));
  // The creator hands the crew over or deletes it first, as on a server: left just like that, nobody could remove,
  // invite or delete any more (found by the Mac session, 23.12.). The row says so instead of a button that only
  // refuses (design); the app refuses it as well (crew.creator_must_transfer).
  const sole = p.creator && stillIn(p).length > 1;
  const end = [h('section', { class: 'card' },
    row(t('crew.leave'), t(sole ? 'crew.leave_creator_app' : 'p2p.leave_confirm'), sole ? '' : leaveP2P('p2p.leave_confirm')),
    // A deleted crew that meets on Discord is passed on there as well, to those who play again later: its webhook
    // has to stay that long, and the question says so (the infrastructure session, 23.12.).
    p.creator ? row(t('crew.delete'), t('crew.delete_sub'), h('button', { class: 'btn ter dangerbtn', onclick: async () => {
      const v = await dialog({ danger: true, title: t('crew.delete'), text: t('crew.delete_sub'), list: [t('crew.delete_pass'), p.meet && t('meet.delete_hint')].filter(Boolean), ok: t('crew.delete'), hold: true, input: { label: t('crew.delete_label', { crew: p.crew }), match: p.crew } });
      if (!v) return;
      const r = await api('POST', '/api/p2p/end', { name: v });
      if (r.error) return msg(errText(r.error), true);
      await refresh();
      msg(t('crew.deleted'));
    } }, t('crew.delete'))) : '')];
  if (p.creator) out.push(...p2pTailnetPart(p), ...p2pMeetPart(p));
  else if (!p2pRefused(p)) out.push(...p2pRejoinPart(p)); // else it stands at the top of the page
  return { conn: out, end };
}

// Setup guide for the crew's creator (TECHNIK-PLAN.md §5d): a Tailscale account and a one-time access token are
// all they do by hand; the app adds the crew rule and makes its own lasting access. Friends then need nothing.
// guide leads through a setup one step at a time (nixny, 23.12.: "schrittweise durch führen: mach das, dann button
// habe ich, dann mach das"; look and rules: design §51). steps: [{ short: its name in the path, title, lead, list: what
// to do by hand (the same numbers stand in the picture), pic: file in hilfe/, open: [label, fn], done: label, body: nodes
// below the picture, acts: its own buttons, help: [texts] }]; the last step has no "done", its own buttons finish the
// guide. One filled button at any time (red in the assistant), for what is next: first the one that opens the page, then the one that says
// "done". Its place is kept in S.guide[id], so drawing the page again does not start it over.
// Returns { path, body, acts }: the assistant puts the path in its head and the buttons in its foot.
function guide(id, steps, main) {
  const G = (S.guide = S.guide || {}), g = (G[id] = G[id] || { n: 0 });
  g.n = Math.min(Math.max(g.n, 0), steps.length - 1);
  const s = steps[g.n], red = main ? 'btn pri' : 'btn sec';
  // A step back or forth empties the line, but not while its check runs: back at the step the field would be free
  // again and "Einfügen" would send the key a second time (found by the Mac session, 25.12.).
  const go = (n) => { g.n = n; g.help = false; g.opened = false; if ((g.line || [])[1] !== 'busy') g.line = null; refresh(); };
  const openIt = () => { s.open[1](); g.opened = true; refresh(); };
  // A text with several sentences reads line by line. [[Words]] in it name the page the step opens and are a link
  // that does what its "open" button does (nixny, 23.12.: "öffne die seite so und so und das unterstreichst du rot
  // als link. zusätzlich zum button seite öffnen"); in a step that opens nothing they are plain words.
  // The link is a button, one box in the line; the design keeps its words on one line (.gl button.lnk): WebKit rounds
  // a button's width down, and a name of two words once stood on two lines and tore the sentence apart (seen 23.12.).
  const words = (l) => l.split(/\[\[(.+?)\]\]/).map((x, i) => (i % 2 && s.open ? h('button', { type: 'button', class: 'lnk', onclick: openIt }, x) : x));
  const lines = (text) => text.split('\n').flatMap((l, i) => (i ? [h('br'), ...words(l)] : words(l)));
  const path = h('ol', { class: 'gpath', 'aria-label': t('guide.step', { n: g.n + 1, of: steps.length }) },
    ...steps.map((x, i) => h('li', { class: i < g.n ? 'd' : i === g.n ? 'c' : null, 'aria-current': i === g.n ? 'step' : null },
      h('i', { 'aria-hidden': 'true' }, i < g.n ? ic('check') : String(i + 1)), x.short)));
  const body = [s.title ? h(main ? 'h2' : 'h3', {}, s.title) : '', s.lead ? h('p', { class: main ? 'lead' : 'hlp' }, s.lead) : '',
    (s.list || []).length ? h('ol', { class: 'gl' }, ...s.list.map((x) => h('li', {}, h('span', {}, ...lines(x))))) : '',
    s.pic ? h('picture', { class: 'gpic' }, h('source', { media: '(prefers-reduced-motion: reduce)', srcset: 'hilfe/' + s.pic + '.svg#still' }), h('img', { src: 'hilfe/' + s.pic + '.svg', alt: '', width: 600, height: 176 })) : '',
    ...(s.body || []),
    s.help ? h('details', { class: 'adv', open: g.help || null, ontoggle: (e) => { g.help = e.target.open; } },
      h('summary', {}, t('guide.help')), ...s.help.map((x) => h('p', { class: 'hlp' }, x))) : ''];
  const back = g.n > 0 ? h('button', { type: 'button', class: 'btn ter', 'data-klick': 'back', onclick: () => go(g.n - 1) }, t('wiz.back')) : '';
  const open = s.open && h('button', { type: 'button', class: g.opened ? 'btn ter' : red, onclick: openIt }, g.opened ? t('guide.again') : s.open[0]);
  const done = s.done && h('button', { type: 'button', class: s.open && !g.opened ? 'btn ter' : red, onclick: () => go(g.n + 1) }, s.done);
  const acts = [back, h('span', { class: 'sp' }), ...(s.acts || []), ...(g.opened ? [open, done] : [done, open]).filter(Boolean)];
  return { path, body, acts };
}

// guideLine writes into a guide's status line: what went well, what runs ("busy") or what is wrong (true). In the
// assistant the last two stand out (.gwart, .gfehl), they are all that says it there.
// The line is kept in S.guide[id].line: a page drawn anew while a key was being checked put an empty line in its
// place, and the "no" that came then was written into the old one, which nobody saw (found by the Mac session,
// 25.12.: in 6 of 12 tries with a check of 12 s). Now the new line says what the old one said, and a word that
// comes for a line no longer on the page draws the page anew. What it said in another view is not carried over,
// but "busy" is, wherever one comes back from. say.busy(): the check still runs, the guide locks its field and
// buttons (a key in the clipboard would start a second setup with "Einfügen").
function guideLine(el, id) {
  const put = (text, kind) => {
    el.className = 'hlp' + (text && kind ? (kind === 'busy' ? ' gwart' : ' gfehl') : '');
    el.replaceChildren(...(text ? [ic(kind === 'busy' ? 'zeit' : kind ? 'warn' : 'check', 's'), ' ', text] : []));
  };
  const g = () => (S.guide || {})[id];
  const held = (g() || {}).line;
  el.dataset.gline = id;
  if (held && (held[1] === 'busy' || held[2] === S.view)) put(held[0], held[1]); else if (held) g().line = null;
  const say = (text, kind) => {
    put(text, kind);
    if (g()) g().line = text ? [text, kind, S.view] : null;
    if (el.isConnected) return;
    // The line is not on the page: drawn anew meanwhile, another step of the guide, or the guide left ("Später" in the
    // assistant). A no is said at the top then, unless the new page shows the line.
    const lost = () => { if (text && kind === true && !document.querySelector('[data-gline="' + id + '"]')) msg(text, true); };
    if (g()) refresh().then(lost); else lost();
  };
  say.busy = () => ((g() || {}).line || [])[1] === 'busy';
  return say;
}

// p2pSetupGuide is the guide to the crew's network: a Tailscale account, the keys page, the access token, pasting it.
// main: it stands alone on its page (the assistant), so its "done" button is the page's main one and the heading
// and introduction are the page's own. again: the crew has its network, only the access is made anew.
// In the assistant nothing is said in the message at the top: it covered the head and the heading of what comes next
// (seen by the Mac session, 24.12.). There the line in the guide says it, and the page that follows shows the success.
function p2pSetupGuide(main, again) {
  const open = (page) => [t('p2p.setup_open_' + page), () => api('POST', '/api/open-tailscale', { page })];
  const token = h('input', { type: 'password', class: 'inp', autocomplete: 'off', placeholder: 'tskey-api-…', 'aria-label': t('p2p.setup_token') });
  const red = main ? 'btn pri' : 'btn sec';
  const run = h('button', { type: 'button', class: red, hidden: true }, t('p2p.setup_run')); // only once the right key is in the field
  const status = h('p', { role: 'status', class: 'hlp' }); // right under the button: the page top is out of sight here
  const show = guideLine(status, 'ts');
  const say = (text, kind) => { if (!main) msg(text, kind); else if (kind === true && window.crewKlick) crewKlick.play('bad'); show(text, kind); };
  const setup = async () => {
    const v = token.value.trim();
    if (!v.startsWith('tskey-api-')) return say(t(v.startsWith('tskey-') ? 'p2p.setup_wrong_kind' : 'p2p.setup_paste'), true);
    run.disabled = true;
    uiSent(token);
    say(t('p2p.setup_busy'), 'busy');
    const r = await api('POST', '/api/p2p/tailnet', { token: v });
    run.disabled = false;
    if (r.error) { uiTyped(token); return say(errText(r.error), true); }
    token.value = '';
    (S.guide || {}).ts = null; // done: a later setup begins at its first step
    tailnetShut();
    const notes = [r.restricted ? t('p2p.setup_restricted') : '', r.token_deleted ? '' : t('p2p.setup_token_left')].filter(Boolean);
    if (main && S.wiz) { S.wiz.tsOK = true; S.wiz.tsNotes = notes; if (S.wiz.way === 'both' && window.crewKlick) crewKlick.play('ok'); }
    await refresh();
    if (r.open_rules) await dialog({ title: t('p2p.setup_title'), text: t('p2p.setup_open_rules'), cancel: false }); // stays until read: the crew can reach more than it should
    if (!main) msg([t('p2p.setup_done'), ...notes].join(' '));
  };
  run.onclick = setup;
  // The key is judged the moment it is in the field, not only after the button (for whoever does this the first time).
  // quiet: the text was put back after a drawing (uiRestore), the line says what it said before.
  const judge = (quiet) => {
    const v = token.value.trim();
    if (quiet) return v.startsWith('tskey-api-');
    if (v.startsWith('tskey-api-')) show(t('p2p.setup_right_kind'));
    else if (v.startsWith('tskey-')) show(t('p2p.setup_wrong_kind'), true);
    else show('');
    return v.startsWith('tskey-api-');
  };
  // With the right key in the field the button sets up; otherwise it pastes.
  token.oninput = (e) => { run.hidden = !judge(e && e.restored); paste.hidden = !run.hidden; };
  // "Einfügen" reads the clipboard, and only on this click (never by itself). With the right key in it the app goes
  // on at once; where the system does not let a page read the clipboard, the field takes it with the paste keys.
  const paste = h('button', { type: 'button', class: red, onclick: async () => {
    let v = '';
    try { v = (await navigator.clipboard.readText()).trim(); } catch (e) { /* not allowed here */ }
    if (!v) return say(t('ts.paste_none'), true);
    token.value = v;
    if (v.startsWith('tskey-api-')) return setup(); // goes on by itself: no "now press Einrichten" in between
    token.oninput();
  } }, t('ts.paste'));
  if (show.busy()) token.disabled = run.disabled = paste.disabled = true;
  const list = (n, of) => Array.from({ length: of }, (_, i) => t('ts.s' + n + '_l' + (i + 1)));
  const steps = [
    { short: t('ts.p1'), title: t('ts.s1'), lead: again ? '' : t('ts.s1_lead'), list: again ? [t('ts.s1_again'), t('ts.s1_l2')] : list(1, 2), pic: 'netz-1', open: open('start'), done: t('ts.s1_done'), help: again ? [t('ts.s1_h1')] : [t('ts.s1_h1'), t('ts.s1_h2')] },
    { short: t('ts.p2'), title: t('ts.s2'), list: list(2, 3), pic: 'netz-2', open: open('keys'), done: t('ts.s2_done'), help: [t('ts.s2_h1'), t('ts.s2_h2'), t('ts.s2_h3')] },
    { short: t('ts.p3'), title: t('ts.s3'), list: list(3, 2), pic: 'netz-3', acts: [paste, run], help: [t('ts.s3_h1'), t('ts.s3_h2')],
      body: [h('div', { class: 'fld' }, token, h('small', { class: 'hlp' }, t('p2p.setup_step3_hint'))), status] }];
  return guide('ts', steps, main);
}

// What the crew needs in the policy file, for whoever sets up the tailnet by hand: who may give the tag, what crew
// devices may reach, and whom the open rule is left to, so that crew devices are out of it (as tailnet.Setup does it).
const CREW_TAG = '"tagOwners": { "tag:poecrew": ["autogroup:admin"] },';
const CREW_RULE = '{"src": ["tag:poecrew"], "dst": ["tag:poecrew"], "ip": ["tcp:47821"]},';
const CREW_REST = '"autogroup:member", "autogroup:shared"';

// p2pHandGuide is the same way by hand (nixny, 24.12.: "zugang ändern und die rechte einstellen würde ich direkt auch
// mit gifs machen"; design §75): the rule into the policy, an OAuth client, its secret into the app. The app ends up
// with what the setup guide makes by itself (tailnet.Setup). A one-time access token is taken here as well.
function p2pHandGuide() {
  const open = (page, key) => [t(key), () => api('POST', '/api/open-tailscale', { page })];
  const secret = h('input', { type: 'password', class: 'inp', autocomplete: 'off', placeholder: 'tskey-client-…', 'aria-label': t('hand.secret') });
  const run = h('button', { type: 'button', class: 'btn sec', hidden: true }, t('p2p.setup_run'));
  const status = h('p', { role: 'status', class: 'hlp' });
  const show = guideLine(status, 'hand');
  const say = (text, kind) => { msg(text, kind); show(text, kind); };
  const right = (v) => /^tskey-(client|api)-/.test(v);
  const save = async () => {
    const v = secret.value.trim();
    if (!right(v)) return say(t(v.startsWith('tskey-') ? 'hand.wrong_kind' : 'p2p.setup_paste'), true);
    run.disabled = true;
    uiSent(secret);
    say(t('p2p.tailnet_starting'), 'busy');
    const r = await api('POST', '/api/p2p/tailnet', { token: v });
    run.disabled = false;
    if (r.error) { uiTyped(secret); return say(errText(r.error), true); }
    secret.value = '';
    (S.guide || {}).hand = null;
    tailnetShut();
    await refresh();
    msg(t('p2p.setup_done'));
  };
  run.onclick = save;
  secret.oninput = (e) => {
    const v = secret.value.trim();
    if (e && e.restored) { /* put back after a drawing: the line says what it said before */ }
    else if (right(v)) show(t('p2p.setup_right_kind'));
    else if (v.startsWith('tskey-')) show(t('hand.wrong_kind'), true);
    else show('');
    run.hidden = !right(v);
    paste.hidden = !run.hidden;
  };
  // As in the setup guide: the clipboard is read on this click only, and with the right key in it the app goes on.
  const paste = h('button', { type: 'button', class: 'btn sec', onclick: async () => {
    let v = '';
    try { v = (await navigator.clipboard.readText()).trim(); } catch (e) { /* not allowed here */ }
    if (!v) return say(t('ts.paste_none'), true);
    secret.value = v;
    if (right(v)) return save();
    secret.oninput();
  } }, t('ts.paste'));
  if (show.busy()) secret.disabled = run.disabled = paste.disabled = true;
  const list = (n, of) => Array.from({ length: of }, (_, i) => t('hand.s' + n + '_l' + (i + 1)));
  const line = (n, text) => h('div', {}, h('i', { 'aria-hidden': 'true' }, String(n)), h('code', {}, text), copyBtn(text));
  return guide('hand', [
    { short: t('hand.p1'), title: t('hand.s1'), list: list(1, 4), pic: 'hand-1', open: open('acl', 'p2p.setup_open_acl'), done: t('ts.s2_done'),
      body: [h('div', { class: 'crow' }, line(1, CREW_TAG), line(2, CREW_RULE), line(3, CREW_REST))], help: [t('hand.s1_h1'), t('hand.s1_h2'), t('hand.s1_h3')] },
    { short: t('hand.p2'), title: t('hand.s2'), list: list(2, 3), pic: 'hand-2', open: open('oauth', 'hand.open_client'), done: t('ts.s2_done'), help: [t('hand.s2_h1'), t('hand.s2_h2')] },
    { short: t('ts.p3'), title: t('hand.s3'), list: list(3, 2), pic: 'hand-3', acts: [paste, run], help: [t('hand.s3_h1')],
      body: [h('div', { class: 'fld' }, secret, h('small', { class: 'hlp' }, t('hand.s3_hint'))), status] }]);
}

// tailnetShut folds the access part up once a new access is in, in the page first: the page drawn next keeps what is open.
function tailnetShut() {
  (S.fold = S.fold || {}).tn = false;
  const d = document.querySelector('#crew-tailnet details');
  if (d) { d.ontoggle = null; d.open = false; }
}

// Tailscale's access (creator), behind a fold, in up to three ways: the setup guide once more (not where it stands in
// its own card above), the same by hand, or another key: an auth key, Headscale, back to the installed Tailscale. The
// state itself is a line of the connection card.
function p2pTailnetPart(p) {
  const auto = p.builtin_tailscale && !p.tailnet_lent;
  const ways = [...(auto ? ['auto'] : []), 'hand', 'key'];
  const way = ways.includes(S.tnWay) ? S.tnWay : ways[0];
  const f = way !== 'key' ? '' : form(async (v) => {
    msg(t(v.key.trim().startsWith('tskey-api-') ? 'p2p.setup_busy' : 'p2p.tailnet_starting'), 'busy');
    const r = await api('POST', '/api/p2p/tailnet', { token: v.key, channel: v.control });
    if (r.error) return msg(errText(r.error), true);
    tailnetShut();
    await refresh();
    // Another key was taken as well: the part folded up and nothing said so (found by the Mac session, 24.12.).
    msg(t(r.setup ? 'p2p.setup_done' : 'settings.saved'));
  }, h('div', { class: 'fld' }, h('label', { for: 'tnkey' }, t('p2p.tailnet_key')), h('input', { id: 'tnkey', class: 'inp', name: 'key', type: 'password', autocomplete: 'off', placeholder: 'tskey-…' })),
  h('div', { class: 'fld' }, h('label', { for: 'tnctl' }, t('p2p.tailnet_control')), h('input', { id: 'tnctl', class: 'inp', name: 'control', placeholder: 'https://…' })),
  h('button', { class: 'btn sec' }, t('p2p.tailnet_save')));
  const g = way === 'auto' ? p2pSetupGuide(false, true) : way === 'hand' ? p2pHandGuide() : null;
  S.fold = S.fold || {};
  return [h('section', { class: 'card', id: 'crew-tailnet' }, h('details', { class: 'adv', open: S.fold.tn || null, ontoggle: (e) => { S.fold.tn = e.target.open; } },
    h('summary', {}, t(auto ? 'p2p.tailnet_change' : 'p2p.tailnet_manual')),
    h('div', { class: 'seg' }, ...ways.map((v) => h('button', { type: 'button', 'aria-pressed': String(v === way), onclick: () => { S.tnWay = v; refresh(); } }, ic('check', 's'), t('hand.way_' + v)))),
    h('p', { class: 'hlp' }, t(way === 'key' ? 'p2p.tailnet_intro' : 'hand.way_' + way + '_hint')),
    g ? h('div', { class: 'guide' }, g.path, ...g.body, h('div', { class: 'gfoot' }, ...g.acts)) : f))];
}

// feedLine is one line of the crew's history in this page.
function feedLine(f) {
  const v = { name: f.name, character: f.character || '?', area: f.area || '?', level: f.level, n: f.n, reason: f.reason || '' };
  switch (f.type) {
    case 'death': return t('p2p.feed_death', v);
    case 'level': return t('p2p.feed_level', v);
    case 'act': return t('p2p.feed_act_' + (f.part || 'act'), v);
    case 'map': return t('p2p.feed_map', { name: f.name, area: f.area || '?', time: Math.floor((f.value || 0) / 60) + ':' + String((f.value || 0) % 60).padStart(2, '0'), deaths: f.deaths || 0 });
    case 'crash': return t('p2p.feed_crash', v);
  }
  return f.type;
}

// ── The crew's meeting point on Discord (package p2p, meet.go; p2pmeet.go): a webhook's address in a channel of the
// creator's own. Beside Tailscale it is an extra: nobody has to be online together with anyone. Without Tailscale it
// is the way itself, and only a makeshift (nixny, 23.12.: "als notlösung mit eindringlichen aufmerksam machen").
// The address is a secret like a password: typed or pasted by the player into a hidden field, sent to the app once,
// never shown again and never written anywhere by this page. ──

// What the app takes as a webhook's address (p2p.ParseHook); judged here only to say so before anything is sent.
const HOOK = /^https:\/\/(?:(?:ptb|canary)\.)?discord(?:app)?\.com\/api\/(?:v\d+\/)?webhooks\/\d{5,25}\/[A-Za-z0-9_-]{20,200}\/?$/;

// meetWarn is the warning where a crew is about to meet over Discord only: the design's big warning, first on its
// page and its heading, and below it what that means, one thing a line (design §54). join: the player is joining
// somebody else's crew.
function meetWarn(join) {
  const fact = (icon, n) => h('li', {}, h('span', { class: 'mk' }, ic(icon)), h('b', {}, t('meet.fact' + n)), h('span', {}, t('meet.fact' + n + (join && n > 1 ? '_join' : '_sub'))));
  return [alarm(t(join ? 'meet.join_dc' : 'meet.warn_title'), t(join ? 'meet.warn_text_join' : 'meet.warn_text')),
    h('ul', { class: 'facts' }, fact('zeit', 1), fact('schluessel', 2), fact('geheim', 3))];
}

// confirmDiscord asks before a crew is created or joined over Discord only, as confirmTailnet does for Tailscale:
// what it means, then a switch and a button.
function confirmDiscord(join) {
  return dialog({ title: t('meet.consent_title'), text: t(join ? 'meet.consent_text_join' : 'meet.consent_text'),
    list: [t('meet.consent_1'), t('meet.consent_2')], tick: t('meet.consent_tick'), ok: t('meet.consent_ok'), cancel: t('tailnet.consent_cancel') });
}

// meetGuide leads to the webhook's address step by step, as the guide to the crew's network does (guide()): a
// channel, a webhook, its address (before them the warning, where the crew will have no other way). take(address) gets an address that looks right and gives an error code if the app
// did not take it. The names of Discord's buttons are the English ones, as the infrastructure session saw them.
function meetGuide(id, main, take, takeLabel, warn) {
  const hook = h('input', { type: 'password', class: 'inp', autocomplete: 'off', placeholder: 'https://discord.com/api/webhooks/…', 'aria-label': t('meet.hook') });
  const red = main ? 'btn pri' : 'btn sec';
  const run = h('button', { type: 'button', class: red, hidden: true }, takeLabel); // only once an address is in the field
  const status = h('p', { role: 'status', class: 'hlp' });
  const say = guideLine(status, id);
  const go = async () => {
    const v = hook.value.trim();
    if (!HOOK.test(v)) return say(errText('p2p.meet_address'), true);
    run.disabled = true;
    uiSent(hook);
    say(t('meet.busy'), 'busy');
    const err = await take(v);
    run.disabled = false;
    if (err) { uiTyped(hook); return say(errText(err), true); }
    hook.value = '';
    say('');
  };
  run.onclick = go;
  hook.oninput = (e) => {
    const v = hook.value.trim(), ok = HOOK.test(v);
    if (e && e.restored) { /* put back after a drawing: the line says what it said before */ }
    else if (!v) say(''); else if (ok) say(t('meet.hook_right')); else say(errText('p2p.meet_address'), true);
    run.hidden = !ok;
    paste.hidden = ok;
  };
  // "Einfügen" reads the clipboard, and only on this click. With an address in it the app goes on at once.
  const paste = h('button', { type: 'button', class: red, onclick: async () => {
    let v = '';
    try { v = (await navigator.clipboard.readText()).trim(); } catch (e) { /* not allowed here */ }
    if (!v) return say(t('meet.paste_none'), true);
    hook.value = v;
    if (HOOK.test(v)) return go();
    hook.oninput();
  } }, t('ts.paste'));
  if (say.busy()) hook.disabled = run.disabled = paste.disabled = true;
  const list = (n, of) => Array.from({ length: of }, (_, i) => t('meet.s' + n + '_l' + (i + 1)));
  // warn: this crew will have no other way. The warning is the guide's first page, alone on it, and has to be passed.
  return guide(id, [...(warn ? [{ short: t('meet.p0'), body: meetWarn(false), done: t('meet.s0_done') }] : []),
    { short: t('meet.p1'), title: t('meet.s1'), list: list(1, 3), pic: 'dc-1', done: t('meet.have'), help: [t('meet.s1_h1'), t('meet.lang_h')] },
    { short: t('meet.p2'), title: t('meet.s2'), list: list(2, 3), pic: 'dc-2', done: t('meet.have'), help: [t('meet.s2_h2'), t('meet.s2_h1'), t('meet.lang_h')] },
    { short: t('meet.p3'), title: t('meet.s3'), list: list(3, 2), pic: 'dc-3', acts: [paste, run], help: [t('meet.s3_h2'), t('meet.s3_h1')],
      body: [h('div', { class: 'fld' }, hook, h('small', { class: 'hlp' }, t('meet.s3_hint'))), status] }], main);
}

// The creator's part: add the meeting point to a crew that has none, replace its webhook, or switch it off. Behind a
// fold; its state is a line of the connection card. The fold stays open while the guide is walked through.
function p2pMeetPart(p) {
  S.fold = S.fold || {};
  const g = meetGuide('dc', false, async (v) => {
    const r = await api('POST', '/api/p2p/meet', { channel: v });
    // An address Discord does not know: the app calls that "the webhook is gone, the creator has to ...". Here
    // the reader is the creator and has most likely copied it wrong (found by the Mac session).
    if (r.error) return r.error === 'p2p.meet_gone' ? 'p2p.meet_unknown' : r.error;
    (S.guide || {}).dc = null; // done: the next time begins at the first step
    // The fold closes. refresh() opens again whatever stood open when it draws the page anew, so the fold is closed
    // in the page first (found by the Mac session: it stayed open, now reading "replace or switch off").
    S.fold.dc = false;
    const fold = document.querySelector('#crew-meet details');
    if (fold) { fold.ontoggle = null; fold.open = false; }
    await refresh();
    // The note that says where the crew moved to stands at the old webhook. If that one was gone already, nobody
    // follows by themselves: who has only Discord needs the new join code, and this stays on the screen until read
    // (the infrastructure session, 23.12.).
    if (p.meet && p.meet_error === 'p2p.meet_gone') await dialog({ title: t(p.meet_only ? 'meet.change_only_title' : 'meet.change_title'), text: t('meet.replaced_gone'), cancel: false });
    else msg(t(p.meet ? 'meet.replaced' : 'meet.saved'));
  }, t(p.meet ? 'meet.replace' : 'meet.save'));
  const off = async () => {
    if (!await dialog({ title: t('meet.off_btn'), text: t('meet.off_confirm'), ok: t('meet.off_btn'), hold: true })) return;
    const r = await api('POST', '/api/p2p/meet_off', {});
    if (r.error) return msg(errText(r.error), true);
    await refresh();
    msg(t('meet.off_done'));
  };
  return [h('section', { class: 'card', id: 'crew-meet' }, h('details', { class: 'adv', open: S.fold.dc || null, ontoggle: (e) => { S.fold.dc = e.target.open; } },
    h('summary', {}, t(p.meet_only ? 'meet.change_only_title' : p.meet ? 'meet.change_title' : 'meet.add_title')),
    h('p', {}, t(p.meet ? 'meet.change_intro' : 'meet.add_intro')),
    h('div', { class: 'guide' }, g.path, ...g.body, h('div', { class: 'gfoot' }, ...g.acts)),
    // Where Discord is the app's only way it cannot be switched off (the app would refuse), only replaced.
    p.meet && !p.meet_only ? h('div', { class: 'arow' }, h('button', { type: 'button', class: 'btn ter', onclick: off }, t('meet.off_btn'))) : ''))];
}

// A member's part: a new code of the own crew. The creator hands one out after a new webhook (who has only Discord
// follows it with that), after the crew got Tailscale (the app then asks before it switches its own on) or after a
// new creator set up their own access. Who uses the app's Tailscale already said yes to it: the crew only moves.
function p2pRejoinPart(p) {
  const f = form(async (v) => {
    const code = (v.code || '').trim();
    // A new try: what the last one said goes. "Invalid or damaged" from a wrong code still stood at the top while
    // the question for the right one was open (found by the Mac session, 23.12.).
    msg('');
    const i = await api('POST', '/api/p2p/code', { code });
    if (i.error) return msg(errText(i.error), true);
    let consent = !!p.builtin_tailscale, way;
    // The app's own Tailscale is switched on only with the player's yes. Asked of someone who met the crew over
    // Discord only (the crew has Tailscale now: with the yes this app changes over), and of someone on a Tailscale
    // they installed when the code brings the crew's own network: the creator set the app's up, and the member's app
    // moves into it (the infrastructure session, 23.12.; without the yes the app refuses with "tailnet.consent").
    // And of someone the creator removed (i.out): with the new code they join anew, which needs the yes for any
    // Tailscale. They were not asked, and the app refused at once (found by the Mac session, 23.12.).
    if (!p.builtin_tailscale && (p.meet_only || i.out ? i.tailscale : i.tailnet)) {
      if (await confirmTailnet(!i.tailnet)) consent = true; else if (i.discord) way = 'discord'; else return;
    }
    S.rejoinNote = '';
    msg(t('meet.rejoin_busy'), 'busy');
    const r = await api('POST', '/api/p2p/join', { code, name: (p.profile || {}).name || '', consent, way });
    if (r.error) {
      // The answer can take half a minute (the app tries the new place and comes back), and the message at the top is
      // gone after eight seconds: who looked away saw only that nothing had happened (found by the Mac session,
      // 23.12.). So it also stays under the field until the next try.
      S.rejoinNote = joinErr(r.error);
      await refresh();
      return msg(S.rejoinNote, true);
    }
    (S.fold = S.fold || {}).rejoin = false; // done: the fold closes, in the page first (as for the channel on Discord)
    const fold = document.querySelector('#crew-rejoin details');
    if (fold) { fold.ontoggle = null; fold.open = false; }
    await refresh();
    msg(t('meet.rejoin_done'));
  }, h('div', { class: 'fld' }, h('label', { for: 'rjcode' }, t('p2p.code')), h('div', { class: 'linkz' }, h('input', { id: 'rjcode', class: 'inp', name: 'code', required: true, autocomplete: 'off', placeholder: 'POECREW1.…' }),
    h('button', { class: 'btn sec' }, t('meet.rejoin_btn')))),
  S.rejoinNote ? h('p', { role: 'status', class: 'hlp warnt' }, ic('warn', 's'), S.rejoinNote) : '');
  if (p2pRefused(p)) return [h('section', { class: 'card', id: 'crew-rejoin' }, h('p', { class: 'ch' }, ic('schluessel', 's'), t('meet.rejoin_title')), h('p', {}, t('meet.rejoin_out')), f)];
  S.fold = S.fold || {};
  return [h('section', { class: 'card', id: 'crew-rejoin' }, h('details', { class: 'adv', open: !!S.rejoinNote || S.fold.rejoin || null, ontoggle: (e) => { S.fold.rejoin = e.target.open; } }, h('summary', {}, t('meet.rejoin_title')), h('p', {}, t('meet.rejoin_intro')), f))];
}

// Overlay & sounds: corner, size, opacity, volume, sound and visibility (also Shift+F9 / Shift+F8 in the game).
// setSetting saves; say confirms it (forms with a "Save" button). A switch or a slider shows its change itself.
async function setSetting(v, say) {
  const r = await api('POST', '/api/settings', v);
  if (r.error) return msg(errText(r.error), true);
  await refresh();
  if (say) msg(t('settings.saved'));
}

async function setLang(code) {
  await api('POST', '/api/settings', { lang: code });
  soloLang(code);
  await loadLang(code);
  // The titles' names come from their own files: the banner and the profile fetch them anew in the new language
  // (the profile only when nothing unsaved would be lost; it then follows with the next loading).
  S.bannerAt = 0;
  S.bannerWords = null;
  if (S.prof && !S.prof.dirty) S.prof = null;
  refresh();
}

// soloLang hands the app's language to the solo server's profile: its dashboard is the solo server's own page (not
// the app's local address), so it takes the language from there (wish 22.12.: the dashboard speaks the app's).
function soloLang(code) {
  if (((S.state || {}).solo || {}).running) crewApi('POST', '/api/v2/me', { lang: code || 'en' });
}

// playWelcome runs the design's welcome animation, with sound only when the overlay's sounds are on, at the
// overlay's volume.
function playWelcome(st) {
  const o = (st && st.overlay_look) || {};
  crewWelcome({ target: '.abrand img, .wizart img', skipText: t('welcome.skip'), sound: !o.muted, volume: (o.volume || 80) / 100 });
}

// refresh fetches the app's state and draws the window. The window is drawn again on every change and at least
// every 30 s; the same view drawn again must not be felt: where the player scrolled to, what has the focus and what
// is folded open stay, and the page does not slide in again (only a change of page does that). Of two answers the
// later asked one wins, so hammering a switch never ends on an old state.
//
// A redraw nobody asked for (the 2 s look for changes, the 30 s tick) must not take a control away under the mouse:
// a click is "down, then up on the same control", and a window drawn anew in between lost it (found in the
// dashboard by the Mac session, 22.12.; the same holds here). Such a redraw waits until no mouse button is held.
let ptrDown = false, ptrUpAt = 0;
addEventListener('pointerdown', () => { ptrDown = true; }, true);
for (const ev of ['pointerup', 'pointercancel']) addEventListener(ev, () => { ptrDown = false; ptrUpAt = Date.now(); }, true);
addEventListener('blur', () => { ptrDown = false; }); // released outside the window
async function handsOff() { while (ptrDown || Date.now() - ptrUpAt < 350) await pause(80); }
// A switch's knob takes 90 ms to glide over (crew.css §53): the page is drawn again only then,
// or the new switch would stand there finished and the movement be cut off.
let glide = 0;

// What the page holds of the player (profile, crew, pictures, banner) belongs to one account at one place. ownerCheck lets
// it go when the state names another one: after signing out and in as somebody else, the profile page showed the first
// account and saved its name and characters into the second. An id the app does not know yet (the profile is on its way)
// tells nothing. S.owner is the same object as long as the owner is: an answer that comes too late is known by it.
function ownerCheck(st) {
  const p2p = st.p2p || {}, me = st.me || {};
  const at = p2p.on ? 'p2p' : (st.solo || {}).on ? 'solo' : st.logged_in ? 'server|' + (st.server || '') : '', id = p2p.on ? p2p.me || '' : me.id || '';
  const was = S.owner, sig = JSON.stringify([me.name, me.avatar]);
  if (!was || was.at !== at || (was.id && id && was.id !== id)) {
    S.owner = { at, id, sig };
    S.prof = S.crewData = S.bannerMe = null;
    S.bannerAt = 0;
    S.pics = {};
    return;
  }
  was.id = id || was.id;
  if (p2p.on || !st.me || sig === was.sig) return;
  // The name or the picture changed (Discord's, taken over by the app): what shows them is fetched anew.
  was.sig = sig;
  S.bannerAt = 0;
  const P = S.prof;
  if (!P || P.dirty || (P.me.name === me.name && P.me.avatar === me.avatar)) return;
  if (S.ap !== 'prof') S.prof = null; else if (!S.profLoading) loadProfile(st, true);
}

let asked = 0, drawn = 0;
async function refresh(quietly) {
  const n = ++asked;
  const st = await api('GET', '/api/state');
  if (quietly === true) await handsOff();
  if (glide > Date.now()) await pause(glide - Date.now());
  if (n < drawn) return; // an answer asked for later is on the screen already
  drawn = n;
  const was = S.state;
  S.state = st;
  if (st.version) ownerCheck(st);
  if ((was || {}).error && !st.error && !S.bannerMe) S.bannerAt = 0; // it did not answer then: asked once more
  if (was && was.game && was.game.running && st.game && !st.game.running) S.bannerAt = S.ownAt = 0; // the game has ended: its last deaths and levels are asked for once
  loginEnded(st); // wherever the sign-in was started: the setup, the crew page, the overview
  // The click sounds and trackpad pulses (klick.js) follow their own switches, the overlay's sound switch and its volume.
  if (window.crewKlick && st.overlay_look) {
    crewKlick.set({ sound: !!st.ui_sound && !st.overlay_look.muted, haptic: !!st.ui_haptic, volume: loudness(), own: (st.overlay_look.ui_volume || 70) / 100 });
    // Something got set up just now: it is heard (nixny, 23.12.: sounds for "erfolgreich dc verbunden, erfolgreich
    // sachen eingerichtet wie tailscale"). Signed in, Discord connected, a crew made or joined, its network set up,
    // the solo server started. Several at once are one success (klick.js).
    const up = (s) => { const p = (s || {}).p2p || {}; return [!!(s || {}).logged_in, !!(((s || {}).discord || {}).id), !!p.on, !!p.builtin_tailscale, !!(((s || {}).solo || {}).running), !!(((s || {}).me || {}).crew)]; };
    if (was && was.version && st.version && up(st).some((x, i) => x && !up(was)[i])) crewKlick.play('done');
  }
  const main = document.getElementById('main');
  if (st.error === 'app.unreachable') {
    main.replaceChildren(h('p', {}, 'The Crew app is not running.'));
    S.view = '';
    return;
  }
  const read = logOver(st.log_read || {});
  if (read) S.ownAt = S.bannerAt = 0; // the overview's numbers and characters are asked for anew
  if (st.builds_asked && Date.now() - (S.buildsAt || 0) > 3000) { // asked for in the overlay's menu or in the window "Builds"
    S.buildsAt = Date.now();
    api('POST', '/api/builds/asked', {});
    if (st.onboarded && !(S.wiz && S.wiz.active)) return goBuilds(true, st.builds_for);
  }
  const seen = uiKeep(main), nodes = render(); // noted first: a part that stays the same element (buildPart) moves over while drawing
  const first = nodes[0] || {};
  // A sub-page of the media is a view of its own: what was open on the other one is not carried over to it.
  const view = first.className === 'wiz' ? 'wiz:' + (S.wiz || {}).step : 'ap:' + S.ap + (S.ap === 'med' ? ':' + (S.medTab || '') : '');
  const keep = view === S.view ? seen : null;
  if (!keep) {
    S.viewAt = Date.now();
    // Into a media theme the page comes from the right, back to the list from the left (design §37).
    const was = (S.view || '').split(':'), now = view.split(':');
    S.viewDir = was[0] === 'ap' && now[0] === 'ap' && was[1] === now[1] && was[2] === now[2] ? (now[3] ? 'fwd' : 'back') : '';
  }
  // A change of page or tab fades in shortly (the design's .ap.enter); a page that fetches its data draws twice
  // within a moment and may start that over. Later the same view stands still.
  for (const ap of nodes.flatMap((x) => (x.querySelectorAll ? [...x.querySelectorAll('.ap')] : []))) {
    if (!keep || Date.now() - S.viewAt <= 400) { ap.classList.add('enter'); if (S.viewDir) ap.classList.add(S.viewDir); } else ap.style.animation = 'none';
  }
  main.replaceChildren(...nodes);
  if (!keep && view === 'ap:prof') scanChars();
  uiStamp(main);
  medSeen();
  perfWatch();
  logWatch();
  menuWatch();
  logNote(st.log_read || {});
  standShow();
  spinOn(main);
  if (read) logEnded(st.log_read || {});
  if (keep) uiRestore(main, keep);
  S.view = view;
  // A notice's button leads to a part of another page: scroll there once that page has its data and stands.
  if (S.jump && (S.ap !== 'crew' || S.crewData) && (S.ap !== 'prof' || S.prof)) {
    const id = S.jump;
    S.jump = '';
    showPart(id);
  }
  if (st.uninstall_asked && !S.uninstallAsked) { // chosen in Windows' list of installed apps
    S.uninstallAsked = true; // one question, though the page is drawn anew behind it
    api('POST', '/api/uninstall/asked', {});
    uninstallAsk(st).finally(() => { S.uninstallAsked = false; });
  }
}

// uiKeep notes what the player sees of a view before it is drawn again: scroll positions, the control with the
// focus (and the cursor in a field), open folds; places are the way down from the root, so they fit the new nodes.
function uiKeep(root) {
  const path = (el) => { const p = []; for (let x = el; x && x !== root; x = x.parentElement) p.unshift([...x.parentElement.children].indexOf(x)); return p; };
  const a = document.activeElement;
  let focus = null;
  if (a && a !== document.body && root.contains(a)) {
    focus = { path: path(a), tag: a.tagName, id: a.id };
    try { focus.sel = [a.selectionStart, a.selectionEnd]; } catch (e) { /* not a text field */ }
  }
  return { focus, scroll: [...root.querySelectorAll('*')].filter((e) => e.scrollTop > 0).map((e) => [path(e), e.scrollTop]),
    // Only those that do not keep their own state: a card that folds (medFold, fold) knows from S.fold whether it is
    // open and is drawn so. Kept by its place, a row more or less above it (the line "standard things are off")
    // opened its neighbour instead, whose ontoggle then wrote that into S.fold (found by the Mac session, 27.12.).
    open: [...root.querySelectorAll('details[open]')].filter((e) => !e.ontoggle).map(path),
    typed: [...root.querySelectorAll(TEXT_FIELD)].filter((e) => e.drawnValue !== undefined && e.value !== e.drawnValue)
      .map((e) => ({ path: path(e), id: e.id, key: fieldKey(e), value: e.value, drawn: e.drawnValue })) };
}
// What was typed into a field and not sent yet stands only in the field: a page drawn anew behind it (someone died,
// the half minute was over) emptied the field once the cursor had left it (found by the Mac session, 25.12.: an own
// saying, typed and gone 5 s after a click elsewhere). So each text field notes the value it was drawn with
// (uiStamp); what differs from it was typed, is kept over the drawing and put back, with an input event for the
// handlers that listen. Only into the same field (id, kind, hint and label), and only if the page drew it as before:
// a handler that has used the text empties the field itself, and a new value from the app wins.
const TEXT_FIELD = 'input:not([type=checkbox]):not([type=radio]):not([type=range]):not([type=file]):not([type=hidden]):not([readonly]), textarea:not([readonly])';
const fieldKey = (e) => [e.tagName, e.type, e.id, e.name, e.placeholder, e.getAttribute('aria-label') || ''].join('|');
function uiStamp(root) { for (const e of root.querySelectorAll(TEXT_FIELD)) e.drawnValue = e.value; }
// uiSent: a button took these fields' text and the answer is awaited: it is typed no more. A page drawn anew in the
// meantime leaves the field empty, and with it the button that needs the text: put back, "Einrichten" could be
// pressed a second time while the first setup still ran, and after a saved key the fields still showed it (found
// by the Mac session, 25.12.). uiTyped: the answer was a no, the text in the field counts as typed again.
function uiSent(...fields) { for (const e of fields) if (e.matches && e.matches(TEXT_FIELD)) e.drawnValue = e.value; }
function uiTyped(e) { if (e.value) e.drawnValue = ''; }
function uiRestore(root, keep) {
  const at = (p) => p.reduce((x, i) => x && x.children[i], root);
  for (const p of keep.open) { const e = at(p); if (e && e.tagName === 'DETAILS') e.open = true; }
  for (const [p, top] of keep.scroll) { const e = at(p); if (e) e.scrollTop = top; }
  for (const k of keep.typed) {
    const e = k.id ? document.getElementById(k.id) : at(k.path);
    if (!e || !root.contains(e) || !e.matches(TEXT_FIELD) || fieldKey(e) !== k.key || e.value !== k.drawn) continue;
    e.value = k.value;
    const ev = new Event('input', { bubbles: true });
    ev.restored = true; // not typed just now: a handler leaves alone what it said about the text before
    e.dispatchEvent(ev);
  }
  const f = keep.focus;
  if (!f) return;
  const e = (f.id && document.getElementById(f.id)) || at(f.path);
  if (!e || e.tagName !== f.tag || e === document.activeElement) return;
  S.refocus = true; // the focus comes back by itself, nobody went there (the assistant's "Next")
  try { e.focus({ preventScroll: true }); } finally { S.refocus = false; }
  if (f.sel && f.sel[0] != null) { try { e.setSelectionRange(f.sel[0], f.sel[1]); } catch (err) { /* not a text field */ } }
}

// crewReopened: the window was closed and opened again (the Mac keeps its window and calls this when it shows it
// anew; elsewhere the page loads fresh). The app always starts on Übersicht (wish 22.12.).
window.crewReopened = () => { if (Date.now() - (S.buildsAt || 0) > 3000) S.ap = 'ueb'; // not when it was opened for a build
  S.ownWant = true; api('POST', '/api/update/look', {}); refresh(); };
// Coming back to the window is the player's doing: the start page may ask for its numbers once more.
document.addEventListener('visibilitychange', () => { if (!document.hidden && S.state) { S.ownWant = true; refresh(true); } });
document.addEventListener('visibilitychange', menuWatch);
document.addEventListener('visibilitychange', perfWatch); // a window nobody sees takes no readings

(async function start() {
  // The counter of changes is read before the first state: what changes between that state and the loop's first
  // question below would be missed until the full reload after 30 s. (The game log, found one second after the start,
  // left "your game log is missing" standing that long; found by the Mac session, 24.12.)
  let seen = null;
  try { seen = (await api('GET', '/api/changes')).n; } catch (e) { /* the loop asks again */ }
  if (seen === undefined) seen = null;
  const st = await api('GET', '/api/state');
  // English until the player chooses (decision 21.12.: most fellow players are randoms, not the system language).
  await loadLang(st.lang || 'en');
  // The design's welcome animation (welcome.js) plays by itself only once (wish 22.12.): at the very first start, in
  // the setup, and never again in the app (the logo shows the numbers instead, design §100).
  if (window.crewWelcome && st.version && !st.onboarded && !st.welcome_seen) {
    api('POST', '/api/settings', { welcome_seen: true });
    playWelcome(st);
  }
  await refresh();
  api('POST', '/api/update/look', {}); // the window opens: is there a new version? (the app looks at most every ten minutes)
  // The dark cover from the first picture on (index.html: <html class="cw-wait">, design §48) goes now that the page
  // stands; when the animation plays it has taken the cover off itself and its own curtain is up.
  document.documentElement.classList.remove('cw-wait');
  // Live: every 2 s ask whether anything changed (a tiny request) and reload only then; quickly while a login runs;
  // at least every 30 s (times like "last synced"). Never while the user is typing in a field, so no input is lost:
  // the change waits until the field is left.
  let tick = 0, pending = false;
  setInterval(async () => {
    tick++;
    if (!S.state || document.hidden) return;
    // Typing: in a text field, choosing from a list, or holding a slider. A switch just pressed or a read-only field keeps
    // the focus too, and held every change back until it was lost.
    const at = document.activeElement, typing = !!at && !!at.matches && at.matches(TEXT_FIELD + ', select, input:active');
    const waiting = S.state.logging_in || (S.state.solo && S.state.solo.busy);
    try {
      const c = await api('GET', '/api/changes');
      if (seen !== null && c.n !== seen) pending = true;
      seen = c.n;
      if (c.builds) { pending = false; return refresh(); } // the player asked for it in the game just now: also out of a field
    } catch (e) { /* the app is restarting */ }
    if (waiting || ((pending || tick % 15 === 0) && !typing)) {
      pending = false;
      refresh(true);
    }
    if (S.view === 'ap:prof' && tick % 2 === 0 && !typing) scanChars();
  }, 2000);
})();
