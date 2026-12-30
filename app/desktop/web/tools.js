// The tools' windows: exchange prices, what a copied item is worth, builds (tools.go). One page for all, the window says
// which (?w=). Like the app page it talks only to the app itself; the app fetches what comes from outside.
'use strict';

const SECRET = location.hash.slice(1); // handed over by the app when it opened this window
const TOOL = new URLSearchParams(location.search).get('w') || 'prices';
const S = { lang: 'en', dict: {}, fallback: {}, mac: false, n: -1 };

function t(key, vars) {
  let s = S.dict[key] ?? S.fallback[key] ?? key;
  if (vars) for (const [k, v] of Object.entries(vars)) s = s.split('{' + k + '}').join(String(v));
  return s.split('{pc}').join(S.mac ? 'Mac' : 'PC');
}

function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith('on') || k === 'value' || k === 'selected') el[k] = v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  for (const kid of kids.flat(Infinity)) if (kid !== null && kid !== undefined && kid !== false && kid !== '') el.append(kid);
  return el;
}

function ic(name, cls) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('class', 'i' + (cls ? ' ' + cls : ''));
  const use = document.createElementNS('http://www.w3.org/2000/svg', 'use');
  use.setAttribute('href', '#i-' + name);
  svg.appendChild(use);
  return svg;
}

async function api(method, path, body) {
  const opt = { method, headers: { 'X-PoeCrew-UI': SECRET } };
  if (body !== undefined) { opt.body = JSON.stringify(body); opt.headers['Content-Type'] = 'application/json'; }
  try { const r = await fetch(path, opt); return await r.json(); } catch (e) { return { error: 'app.unreachable' }; }
}

async function loadLang(code) {
  const get = async (c) => { try { const r = await fetch('lang/' + c + '.json'); return r.ok ? await r.json() : {}; } catch (e) { return {}; } };
  if (!Object.keys(S.fallback).length) S.fallback = await get('en');
  S.dict = code === 'en' ? S.fallback : await get(code);
  S.lang = code;
  document.documentElement.lang = code;
}

// msg is the message at the top, as on the app page; it goes by itself.
function msg(text, bad) {
  const el = document.getElementById('ban');
  clearTimeout(msg.timer);
  el.replaceChildren(h('span', { class: 'mk' }, ic(bad ? 'warn' : 'check')), h('div', {}, h('b', {}, text)),
    h('button', { class: 'close', 'aria-label': t('ui.close'), onclick: () => el.classList.remove('on') }, ic('x')));
  el.dataset.kind = bad ? 'err' : 'ok';
  el.classList.add('on');
  msg.timer = setTimeout(() => el.classList.remove('on'), bad ? 8000 : 4000);
  crewKlick.play(bad ? 'bad' : 'ok'); // heard as well (klick.js), as on the app page
}

const time = (unix) => new Date(unix * 1000).toLocaleTimeString(S.lang === 'de' ? 'de-DE' : 'en-GB', { hour: '2-digit', minute: '2-digit' });
const card = (icon, title, ...kids) => h('section', { class: 'card' }, h('p', { class: 'ch' }, ic(icon, 's'), title), ...kids);
// head: the tool's sign and name, one line about it, and on the right what holds for the whole window.
const SIGN = { prices: 'muenzen', item: 'suche', builds: 'plan' };
const head = (sub, warn, ...right) => h('div', { class: 'thead' }, h('span', { class: 'marke' }, h('img', { src: 'logo.svg', alt: 'Crew', 'data-cw-target': true })), h('span', { class: 'mk' }, ic(SIGN[TOOL])),
  h('div', {}, h('h2', {}, t('tools.' + TOOL)), sub ? h('p', { class: 'sub' + (warn ? ' warnt' : '') }, sub) : ''), ...right);
const foot = (text) => h('p', { class: 'fuss' }, text ? text + ' ' : '', t('tools.ggg'));
const local = () => (S.lang === 'de' ? 'de-DE' : 'en-US');

// draw puts the page up anew. What had the focus has it again after that, with the cursor where it was.
function draw(...nodes) {
  const main = document.getElementById('main'), had = document.activeElement;
  const key = (el) => el.tagName + '|' + (el.id || el.getAttribute('data-k') || el.getAttribute('aria-label') || el.textContent);
  const was = had && had !== main && main.contains(had) ? key(had) : '', field = was && /^(TEXTAREA|INPUT)$/.test(had.tagName);
  const at = field ? [had.selectionStart, had.selectionEnd] : null;
  main.className = 'wrap tools w-' + TOOL;
  const page = main.querySelector(':scope > .ap'), next = h('div', { class: 'ap' }, ...nodes);
  if (page) page.replaceChildren(...next.childNodes); else main.replaceChildren(next); // the same element: it fades in only once
  const now = was && [...main.querySelectorAll('button,input,select,textarea,a')].find((el) => key(el) === was);
  if (!now) return;
  now.focus({ preventScroll: true });
  if (at && at[0] !== null) now.setSelectionRange(...at);
}

// keyLabel shows a key as this system does: ⌃⌥W on a Mac.
function keyLabel(v) {
  const sym = { Ctrl: '⌃', Alt: '⌥', Shift: '⇧', Cmd: '⌘' };
  return (v || '').split('+').map((p) => (S.mac && sym[p]) || keyWord(p, S.lang)).join(S.mac ? '' : '+');
}

// ── Exchange prices ──

const CATS = ['currency', 'essence', 'rune', 'omen', 'gem', 'fragment', 'delirium', 'breach', 'abyss'];
const P = { data: null, cat: '', find: '', sort: 'ex', back: false, body: null };

async function loadPrices(league) {
  const d = await api('GET', '/api/prices' + (league ? '?league=' + encodeURIComponent(league) : ''));
  if (d.error) { if (P.data) msg(t('err.' + d.error), true); else P.failed = d.error; } else { P.data = d; P.failed = ''; }
  P.at = Date.now();
  drawPrices();
}

// itemPic is the place of an item's picture. It is there without one too, so no name moves. The pictures of a long list
// come when their row is in sight, two at a time, the row looked at now before those scrolled past.
const L = { eye: null, wait: [], loads: 0 };
function itemPic(pic, cls) {
  const box = h('span', { class: 'wpic' + (cls ? ' ' + cls : '') });
  if (!pic) return box;
  if (cls || !L.eye || V.pics[pic]) box.append(art(pic)); // had already: no blink while the player types
  else { box.pic = pic; L.eye.observe(box); }
  return box;
}
function picsStart() {
  if (L.eye) L.eye.disconnect();
  L.wait = [];
  L.eye = new IntersectionObserver((seen) => {
    for (const e of seen) {
      e.target.near = e.isIntersecting;
      if (e.isIntersecting && !e.target.firstChild && !L.wait.includes(e.target)) L.wait.push(e.target);
    }
    picsNext();
  });
}
function picsNext() {
  while (L.loads < 2 && L.wait.length) {
    const box = L.wait.pop();
    if (!box.near || !box.isConnected || box.firstChild) continue;
    L.loads++;
    box.append(art(box.pic));
    V.pics[box.pic].then((url) => { L.loads--; if (!url) box.replaceChildren(); picsNext(); });
  }
}

// moved: the change since yesterday, if it says anything: a price of a handful of trades jumps by itself.
const moved = (x) => (x.thin ? undefined : x.change);

function priceRows() {
  const d = P.data, find = P.find.trim().toLowerCase();
  const rows = d.items.filter((x) => (!P.cat || x.cat === P.cat) && (!find || x.name.toLowerCase().includes(find)));
  const by = { name: (a, b) => a.name.localeCompare(b.name, S.lang), ex: (a, b) => b.ex - a.ex, change: (a, b) => moved(b) - moved(a), units: (a, b) => b.units - a.units }[P.sort];
  const has = (x) => P.sort !== 'change' || moved(x) !== undefined;
  const known = rows.filter(has).sort(by);
  return [...(P.back ? known.reverse() : known), ...rows.filter((x) => !has(x))]; // what has no change stands at the end
}

function changeCell(x) {
  const c = moved(x);
  if (c === undefined) return h('td', { class: 'r' }, '–');
  return h('td', { class: 'r' }, h('span', { class: trendCls(c) || null }, signedPct(c, S.lang)));
}

function fillPrices() {
  picsStart();
  const d = P.data, rows = priceRows();
  P.body.replaceChildren(...rows.map((x) => h('tr', { class: x.thin ? 'aus' : null },
    h('th', { scope: 'row', title: x.name }, itemPic(x.pic), x.name, x.thin ? h('small', {}, t('prices.thin')) : ''),
    h('td', { class: 'r j' }, itemWorth({ ...d, ex: x.ex }, 1, S.lang)), changeCell(x), h('td', { class: 'r' }, Math.round(x.units).toLocaleString(local())))));
  if (!rows.length) P.body.append(h('tr', {}, h('td', { colspan: 4 }, t('prices.none'))));
}

function drawPrices() {
  const d = P.data;
  if (!d) {
    return draw(head(P.failed ? '' : t('prices.loading')), P.failed ? card('warn', t('prices.failed_title'), h('p', {}, t('err.' + P.failed)),
      h('div', { class: 'arow' }, h('button', { class: 'btn pri', onclick: () => { P.failed = ''; drawPrices(); loadPrices(); } }, t('prices.again')))) : '');
  }
  const cats = CATS.filter((c) => d.items.some((x) => x.cat === c));
  if (P.cat && !cats.includes(P.cat)) P.cat = ''; // none of it was traded in this league
  // A click sorts by that column, a second one the other way round.
  const sortable = (key, label, cls) => h('th', { class: cls, scope: 'col', 'aria-sort': P.sort !== key ? 'none' : (key === 'name') !== P.back ? 'ascending' : 'descending' },
    h('button', { class: 'sortb', type: 'button', onclick: () => { P.back = P.sort === key && !P.back; P.sort = key; drawPrices(); } }, label));
  P.body = h('tbody', {});
  const rate = (one, ex) => (ex > 0 ? h('b', {}, t('prices.rate', { one, ex: worthNum(ex, S.lang) })) : '');
  draw(head(d.old ? t('prices.old') : t('prices.lead', { from: time(d.hour), to: time(d.hour + 3600) }), d.old,
    h('div', { class: 'fld' }, h('select', { 'aria-label': t('prices.league'), onchange: (e) => loadPrices(e.target.value) }, d.leagues.map((l) => h('option', { value: l, selected: l === d.league }, l))))),
  h('div', { class: 'tbar' },
    h('input', { id: 'find', class: 'inp', type: 'search', autocomplete: 'off', placeholder: t('prices.find'), 'aria-label': t('prices.find'), value: P.find, oninput: (e) => { P.find = e.target.value; fillPrices(); } }),
    h('div', { class: 'rates' }, rate('1 Div', d.div), rate('1 Chaos', d.chaos))),
  h('div', { class: 'seg', role: 'group', 'aria-label': t('prices.kind') }, ['', ...cats].map((c) =>
    h('button', { type: 'button', 'aria-pressed': String(P.cat === c), onclick: () => { P.cat = c; drawPrices(); } }, t(c ? 'prices.c_' + c : 'prices.all')))),
  h('section', { class: 'card liste' }, h('div', { class: 'rolle' },
    h('table', { class: 'pf' }, h('colgroup', {}, h('col', {}), h('col', { class: 'n' }), h('col', { class: 'n' }), h('col', { class: 'n' })),
      h('thead', {}, h('tr', {}, sortable('name', t('prices.item')), sortable('ex', t('prices.price'), 'r j'), sortable('change', t('prices.change'), 'r'), sortable('units', t('prices.units'), 'r'))),
      P.body),
    foot(t('prices.hint')))));
  fillPrices();
}

// ── What a copied item is worth ──

const I = { last: null, key: '', overlay: false, text: '', busy: false, names: [], at: 0, asked: 0, warm: false }; // names: suggestions for what is typed

async function loadItem() {
  const d = await api('GET', '/api/item');
  if (d.error) return;
  Object.assign(I, d);
  drawItem();
}

// The example is a text as the game copies it, for everyone who wants to see an answer before playing.
function sampleItem() {
  document.getElementById('itemtext').value = S.sample;
  checkItem();
}

// askNames: which items does the player mean while typing? The app knows the names itself (itemfind.go).
async function askNames(again) {
  const q = I.text.trim(), n = ++I.asked;
  if (!q) return showNames([]);
  if (q.includes('\n')) return checkItem(); // a whole item was pasted: nothing to choose
  const d = await api('GET', '/api/item/names?q=' + encodeURIComponent(q));
  if (d.error || n !== I.asked) return;
  I.money = d;
  I.nothing = !d.names.length && !d.late;
  I.namesFor = q;
  const at = again && I.at ? d.names.findIndex((x) => x.en === I.names[I.at].en) : 0; // the player's choice stays marked
  showNames(d.names, Math.max(0, at));
  if (d.late && !again) setTimeout(() => { if (n === I.asked) askNames(true); }, 1500); // the prices were not there yet
}

function showNames(names, at = 0) {
  I.names = names;
  I.at = at;
  if (names.length || !I.text.trim()) I.nothing = false;
  fillNames();
}

function closeNames() { I.asked++; I.nothing = false; showNames([]); }

function fillNames() {
  const list = document.getElementById('names'), field = document.getElementById('itemtext');
  if (!list) return;
  list.hidden = !I.names.length && !I.nothing;
  if (I.nothing) return list.replaceChildren(h('li', { class: 'leer', role: 'option', 'aria-disabled': 'true' }, t('item.unnamed')));
  list.replaceChildren(...I.names.map((x, i) => h('li', { id: 'name' + i, role: 'option', 'aria-selected': String(i === I.at), onpointerdown: (e) => e.preventDefault(), onclick: () => takeName(x) }, // the field keeps the focus
    itemPic(x.pic, 'kl'), h('span', {}, h('b', {}, x.name), x.also ? h('small', {}, x.also) : ''), x.ex ? h('em', {}, itemWorth({ ...I.money, ex: x.ex }, 1, S.lang)) : '')));
  if (I.names.length) field.setAttribute('aria-activedescendant', 'name' + I.at); else field.removeAttribute('aria-activedescendant');
}

function takeName(x) {
  document.getElementById('itemtext').value = x.name;
  checkItem(x.en);
}

function nameKeys(e) {
  const n = I.names.length;
  if (e.isComposing) return;
  if (n && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) { I.at = (I.at + (e.key === 'ArrowDown' ? 1 : n - 1)) % n; fillNames(); }
  else if (n && e.key === 'Escape') closeNames();
  else if (e.key === 'Enter' && !e.shiftKey && !I.text.trim().includes('\n')) { if (n && I.namesFor === I.text.trim()) takeName(I.names[I.at]); else checkItem(); } // a list for fewer letters does not count
  else return;
  e.preventDefault();
}

async function checkItem(en) {
  const field = document.getElementById('itemtext');
  closeNames();
  I.text = field.value;
  if (!I.text.trim()) return;
  if (I.busy) { I.next = [I.text, en]; return; } // its turn comes when the answer is here
  const sent = I.text;
  I.busy = true;
  const slow = setTimeout(() => { I.slow = true; drawItem(); }, 300); // most answers are there at once: no flicker
  const d = await api('POST', '/api/item', { text: sent, en: en || '' });
  clearTimeout(slow);
  I.busy = I.slow = false;
  if (d.error) msg(t('err.' + d.error), true); else I.last = d.last;
  if (I.text === sent && !d.error && !['empty', 'unnamed', 'offline'].includes(d.last.how)) I.text = ''; // the answer names it, the field is free for the next one
  const next = I.next;
  I.next = null;
  if (next) I.text = next[0];
  drawItem();
  const again = document.getElementById('itemtext');
  if (!next && again && I.text && I.text === sent) again.select(); // no item: what is pasted next takes its place
  if (next) checkItem(next[1]);
}

// trendView is the line of the last days across the free width, with its first and last day.
function trendView(x) {
  const tr = x.trend;
  const day = (i) => new Date((tr.from + i * 86400) * 1000).toLocaleDateString(S.lang === 'de' ? 'de-DE' : 'en-GB', { day: 'numeric', month: 'long', timeZone: 'UTC' });
  return h('div', { class: ('verl kurs ' + trendCls(tr.change)).trim() }, trendLine(tr, 480, 88, (p, i) => day(i) + ': ' + trendWorth(p, x, S.lang)),
    h('p', {}, h('span', {}, day(0)), h('span', {}, day(tr.points.length - 1))));
}

function itemResult(x) {
  const priced = x.how === 'exchange' || x.how === 'unique', tr = priced && x.trend;
  const top = h('div', { class: 'itop' }, x.pic ? itemPic(x.pic, 'big') : '', h('div', {}, x.name ? h('h3', {}, x.name) : '', h('p', { class: 'sub' }, [x.base, x.league].filter(Boolean).join(' · '))),
    ['unique', 'rare', 'none'].includes(x.how) ? h('button', { class: 'btn ter', onclick: () => api('POST', '/api/item/trade', {}) }, ic('pfeil', 's'), t('item.trade')) : '');
  if (!priced) return h('section', { class: 'card buehne' }, x.name ? top : '', h('p', { class: x.how === 'offline' ? 'hlp warnt' : 'grund' }, x.how === 'offline' ? ic('warn', 's') : '', t('item.' + x.how)));
  const known = tr ? tr.points.filter((p) => p !== null) : [];
  const worth = (p) => trendWorth(p, x, S.lang); // each day in the money of today, so the numbers fit the price
  return h('section', { class: 'card buehne' }, top,
    h('div', { class: 'wert' }, h('div', {}, h('p', { class: 'worth' }, itemWorth(x, x.stack, S.lang)),
      x.stack > 1 ? h('p', { class: 'sub' }, t('item.each', { n: x.stack.toLocaleString(local()), worth: itemWorth(x, 1, S.lang) })) : '',
      tr ? [h('p', { class: ('kurs ' + trendCls(tr.change)).trim() }, t(tr.in === 'ex' ? 'trend.in_ex' : 'trend.days', { change: signedPct(tr.change, S.lang, true), n: tr.points.length })),
        h('p', { class: 'sub' }, t('trend.range', { low: worth(Math.min(...known)), high: worth(Math.max(...known)) }))] : ''),
    tr ? trendView(x) : ''),
    x.thin ? h('p', { class: 'hlp warnt' }, ic('warn', 's'), t('item.thin')) : '',
    x.old ? h('p', { class: 'hlp warnt' }, ic('warn', 's'), t('prices.old')) : '',
    h('p', { class: 'hlp' }, t(x.how === 'unique' ? 'item.from_scout' : 'item.from_exchange', { time: (x.old ? new Date(x.hour * 1000).toLocaleDateString(local(), { day: 'numeric', month: 'long' }) + ', ' : '') + time(x.hour) }), tr ? ' ' + t(tr.in === 'ex' ? 'trend.from_ex' : 'trend.from') : ''));
}

// The way to a price has one place: first how it goes, later the answer. So nothing jumps with the first one.
function itemWay() {
  const step = (sign, name, text) => h('li', {}, h('span', { class: 'wt' }, sign), h('b', {}, name), h('small', {}, text));
  return h('section', { class: 'card buehne' }, h('ol', { class: 'wege' },
    step(h('kbd', {}, t('item.copy_key')), t('item.way1'), t('item.way1_text')), step(h('kbd', {}, keyLabel(I.key).replace(/ /g, '\u00a0').replace(/\+/g, '+\u200b') || '–'), t('item.way2'), t('item.way2_text')),
    step(ic('muenzen'), t('item.way3'), t(I.overlay ? 'item.step3' : 'item.step3_off'))), S.mac ? h('p', { class: 'hlp' }, t('item.mac')) : '');
}

function drawItem() {
  draw(head(t('item.lead'), false, I.last ? h('div', { class: 'tasten' }, h('kbd', {}, t('item.copy_key')), ic('pfeil', 's'), h('kbd', {}, keyLabel(I.key) || '–')) : ''),
    I.slow ? h('section', { class: 'card buehne' }, h('p', { class: 'grund', role: 'status' }, t('prices.loading'))) : I.last ? itemResult(I.last) : itemWay(),
    h('section', { class: 'card einf' }, h('p', { class: 'ch' }, ic('kopie', 's'), t('item.paste'), h('button', { id: 'sample', type: 'button', class: 'lnk', onclick: sampleItem }, t('item.try'))), h('div', { class: 'tbar' },
      h('div', { class: 'feld' }, h('ul', { id: 'names', role: 'listbox', 'aria-label': t('item.names'), hidden: true }),
        h('textarea', { id: 'itemtext', class: 'inp', rows: 1, spellcheck: 'false', autocomplete: 'off', 'aria-autocomplete': 'list', 'aria-controls': 'names', 'aria-label': t('item.paste'), placeholder: t('item.paste_hint', { name: S.items === 'de' ? 'Göttliche' : 'Divine' }), value: I.text,
          onfocus: () => { if (!I.warm) { I.warm = true; api('GET', '/api/item/names?q='); } }, // the prices, for the first letter
          oninput: (e) => { I.text = e.target.value; askNames(); }, onkeydown: nameKeys, onblur: closeNames })))),
    foot(t('item.once')));
  fillNames();
}

// ── Builds ──

const modLine = (line) => modParts(line).map(([text, cls, num]) => (cls ? h(num ? 'b' : 'span', { class: cls }, text) : text)); // worth.js
const B = { list: null, one: null, code: '', dir: null, shown: '', add: false }; // add: the card to add one is open

async function loadBuilds(open) {
  V.parts = {}; // the files may be others now
  const d = await api('GET', '/api/builds');
  if (d.error) return msg(t('err.' + d.error), true);
  B.list = d;
  // The one that was open, else the one looked at last, else the first: the right side is never empty while there is a build.
  const good = d.builds.filter((b) => !b.broken), next = good.find((b) => b.file === open) || good.find((b) => b.file === d.open) || good[0];
  if (next) return openBuild(next.file);
  B.one = null;
  drawBuilds();
}

async function openBuild(file) {
  const other = !B.one || B.one.file !== file, d = await api('GET', '/api/builds/one?file=' + encodeURIComponent(file));
  if (d.error) msg(t('err.' + d.error), true);
  B.one = d.error ? null : d;
  drawBuilds();
  if (other && scrollY > 0) document.querySelector('.two').scrollIntoView(); // from its top, however far the last one was read
}

// The folder is read again when the window is looked at again: a build saved meanwhile is simply there.
async function lookBuilds() {
  const d = await api('GET', '/api/builds');
  if (!d.error && B.list && JSON.stringify([d.builds, d.chars, d.of]) !== JSON.stringify([B.list.builds, B.list.chars, B.list.of])) loadBuilds(B.one && B.one.file);
}

// importBuilds adds what was typed or chosen: each is { text } or { zip }, a package in base64.
async function importBuilds(what) {
  const n = { added: 0, had: 0, bad: 0 };
  const files = [], fresh = [];
  let error = '';
  for (const one of what) {
    const d = one.error ? one : await api('POST', '/api/builds/import', one);
    if (d.error) { error = d.error; n.bad++; continue; }
    files.push(...d.files);
    fresh.push(...d.fresh);
    for (const k in n) n[k] += d[k];
  }
  if (!files.length) return msg(t('err.' + error), true);
  // Several characters: to the one of its class. One that was there already stays with whom the player gave it.
  const char = fresh.length ? ((await api('POST', '/api/builds/give', { files: fresh })).chars || [])[0] : '';
  B.code = '';
  B.add = false;
  await loadBuilds(files[0]);
  const all = n.added + n.had + n.bad;
  msg(all === 1 ? t(n.had ? 'builds.had' : char ? 'builds.added_for' : 'builds.added', { name: char }) : [n.added && t('builds.many', n), n.had && t('builds.many_had', n), n.bad && t('builds.many_bad', n)].filter(Boolean).join(' '), !!n.bad);
}

async function copyCode() {
  try { await navigator.clipboard.writeText(B.one.code); msg(t('builds.copied')); } catch (e) { msg(t('err.unknown'), true); }
}

async function setBuildDir(dir) {
  const d = await api('POST', '/api/builds/dir', { dir });
  if (d.error) return msg(t('err.' + d.error), true);
  B.one = B.dir = null;
  loadBuilds();
}

// buildGroups: builds that are called the same after the first " - " are parts of one, as the acts of a campaign: its name
// is said once, the parts below it are short.
function buildGroups(list) {
  const cut = (b) => (b.broken ? null : /^(.+?) - (.+)$/.exec(b.name)), n = new Map(), asc = new Map(), out = []; // by names others gave: a Map, no object, that has names of its own
  for (const b of list) { const m = cut(b); if (m && b.ascendancy) asc.set(m[2], (asc.get(m[2]) || new Set()).add(b.ascendancy)); }
  // Two classes under one name are two builds. A part that names none (the first acts) belongs to the only one there is.
  const of = (b, name) => name + '\n' + (b.ascendancy || ((asc.get(name) || {}).size === 1 ? [...asc.get(name)][0] : ''));
  for (const b of list) { const m = cut(b); if (m) n.set(of(b, m[2]), (n.get(of(b, m[2])) || 0) + 1); }
  for (const b of list) {
    const m = cut(b), key = m ? of(b, m[2]) : '', name = m && n.get(key) > 1 ? m[2] : '';
    let g = name ? out.find((x) => x.key === key) : null;
    if (!g) out.push(g = { key: name && key, name, asc: name && key.split('\n')[1], list: [] });
    g.list.push({ b, part: name && partName(m[1]) });
  }
  for (const g of out) g.list.sort((x, y) => x.part.localeCompare(y.part, S.lang, { numeric: true }));
  return out;
}

// buildOwners are the characters a build belongs to. The file kept for one can be any act of it: the overview changes over
// to the one that is played. Of other parts ("Endgame - …") it shows just the one it was given; whole: any part counts.
function buildOwners(file, whole) {
  const g = buildGroups(B.list.builds).find((x) => x.list.some((y) => y.b.file === file)), of = B.list.of || {};
  const act = (name) => /^(act|akt) \d+ - /i.test(name), open = g && act(g.list.find((x) => x.b.file === file).b.name);
  return g ? (B.list.chars || []).filter((c) => g.list.some((x) => x.b.file === of[c] && (whole || x.b.file === file || open && act(x.b.name)))) : [];
}

// giveBuild gives the open build to a character, or takes it back.
async function giveBuild(char, file) {
  const d = await api('POST', '/api/builds/for', { char, file });
  if (d.error) return msg(t('err.' + d.error), true);
  loadBuilds(B.one && B.one.file);
}

// partBefore is the part of the same build that comes before this one: act 3 before act 4. Only a number says so: which
// of "Leveling" and "Endgame" comes first, nobody told the app. Of several copies of that part the newest counts.
function partBefore(b) {
  const step = (name) => { const m = /^(\D*)(\d+)/.exec(name); return m && [m[1].trim().toLowerCase(), +m[2]]; };
  const copy = (file) => +(/ \((\d+)\)\.build$/i.exec(file) || [0, 1])[1]; // putBuild (builds.go) numbers them
  for (const g of buildGroups(B.list.builds)) {
    const me = g.name && g.list.find((x) => x.b.file === b.file), at = me && step(me.part);
    if (!me) continue;
    let best = null;
    for (const x of at ? g.list : []) {
      const s = step(x.part);
      if (!s || s[0] !== at[0] || s[1] >= at[1]) continue;
      if (!best || s[1] > best.n || s[1] === best.n && copy(x.b.file) > copy(best.file)) best = { file: x.b.file, name: x.part, n: s[1] };
    }
    return best;
  }
  return null;
}

function drawBuilds() {
  const d = B.list;
  if (!d) return draw(head());
  const pick = h('input', { type: 'file', multiple: true, accept: BUILD_FILES, hidden: true, onchange: async (e) => {
    const what = await Promise.all([...e.target.files].map(buildFrom));
    e.target.value = ''; // the same file can be chosen again
    if (what.length) importBuilds(what);
  } });
  const take = () => { if (B.code.trim()) importBuilds([{ text: B.code }]); };
  const list = document.querySelector('.wahl1'), top = list ? list.scrollTop : 0, has = d.builds.length > 0, none = !d.builds.some((b) => !b.broken);
  const row = (b, name) => h('button', { type: 'button', 'data-k': b.file, title: b.name, 'aria-pressed': String(!!B.one && B.one.file === b.file), class: [name && 'kurz', B.one && B.one.file === b.file && 'on'].filter(Boolean).join(' ') || null, disabled: b.broken, onclick: () => openBuild(b.file) },
    h('b', {}, name || partName(b.name)), h('small', {}, b.broken ? t('builds.broken') : [!name && b.ascendancy, !name && buildOwners(b.file).join(', ') || t(name ? 'builds.n_points' : 'builds.n_passives', { n: b.passives })].filter(Boolean).join(' · ')));
  draw(head(has ? t(d.game ? 'builds.lead' : d.own_dir ? 'builds.lead_own' : 'builds.lead_nogame') : '', has && !d.game,
    !none ? h('button', { id: 'add', class: 'btn ter', 'aria-expanded': String(B.add), onclick: () => { B.add = !B.add; drawBuilds(); } }, ic(B.add ? 'x' : 'upload', 's'), t(B.add ? 'ui.close' : 'builds.add')) : ''),
    none ? h('div', { class: 'modrow warn', role: 'status' }, h('span', { class: 'mk f' }, ic('warn')), h('div', {}, h('b', {}, t(has ? 'builds.bad_title' : 'builds.none_title')), h('span', {}, t(has ? 'builds.bad_text' : 'builds.none_text', { n: d.builds.length })))) : '',
    B.add || none ? h('section', { class: 'card neu' }, h('p', { class: 'ch' }, ic('upload', 's'), t('builds.add')),
      // The same way and words as the assistant's page (app.js wizBuild): the file first, then a friend's code. One line is
      // enough for it: the code has none of its own, and in the text of a file, which goes as well, they mean nothing.
      h('button', { class: 'btn pri breit', onclick: () => pick.click() }, ic('upload', 's'), t('wiz.addon_file')), pick,
      h('div', { class: 'tbar' }, h('input', { class: 'inp', autocomplete: 'off', spellcheck: 'false', 'aria-label': t('builds.k_code'), placeholder: t('wiz.addon_code'), value: B.code, oninput: (e) => { B.code = e.target.value; }, onkeydown: (e) => { if (e.key === 'Enter') take(); } }),
        h('button', { class: 'btn ter', onclick: take }, t('builds.take'))),
      buildKinds(h, ic, BUILD_SITES.map(([id, name], i) => [i ? ', ' : '', h('button', { type: 'button', class: 'lnk', onclick: () => api('POST', '/api/builds/site', { site: id }) }, name)]).concat(' ' + t('builds.k_ninja'))),
      h('div', { class: 'setrow' }, h('div', {}, h('b', {}, t('builds.dir')), h('small', { class: 'pfad', title: d.dir }, h('bdi', {}, d.dir))),
        d.own_dir ? h('button', { class: 'lnk', onclick: () => setBuildDir('') }, t('builds.reset_dir')) : '',
        h('button', { class: 'lnk', onclick: () => { B.dir = B.dir === null ? d.dir : null; drawBuilds(); } }, t('builds.other_dir')),
        h('button', { class: 'btn ter', onclick: async () => { const r = await api('POST', '/api/builds/folder', {}); if (r.error) msg(t('err.' + r.error), true); } }, t('builds.show_dir'))),
      B.dir !== null ? h('div', { class: 'tbar' }, h('input', { class: 'inp', autocomplete: 'off', spellcheck: 'false', 'aria-label': t('builds.dir'), value: B.dir, oninput: (e) => { B.dir = e.target.value; } }),
        h('button', { class: 'btn ter', onclick: () => setBuildDir(B.dir) }, t('builds.use_dir'))) : '') : '',
    has ? h('div', { class: 'two' },
      h('section', { class: 'card wahl1' }, h('p', { class: 'ch' }, ic('plan', 's'), t('builds.yours')),
        h('div', { class: 'blist' }, buildGroups(d.builds).map((g) => (g.name ? h('div', { class: 'bgrp', role: 'group', 'aria-label': g.name }, h('p', { class: 'bname' }, h('b', {}, g.name), g.asc || buildOwners(g.list[0].b.file, true).length ? h('small', {}, [g.asc, ...buildOwners(g.list[0].b.file, true)].filter(Boolean).join(' · ')) : ''), g.list.map((x) => row(x.b, x.part))) : row(g.list[0].b)))),
        d.more ? h('p', { class: 'hlp' }, t('builds.more')) : ''),
      B.one ? buildView(B.one) : '') : '',
    foot());
  // The list scrolls by itself: it stays where it was, and the open one is in sight.
  const now = document.querySelector('.wahl1'), on = now && now.querySelector('.on');
  if (!now) return;
  now.scrollTop = top;
  if (!on || B.shown === B.one.file) return;
  B.shown = B.one.file;
  const a = now.getBoundingClientRect(), b = on.getBoundingClientRect();
  if (b.top < a.top) now.scrollTop -= a.top - b.top + 8; else if (b.bottom > a.bottom) now.scrollTop += b.bottom - a.bottom + 8;
}

// ── Start ──

const TOOLS = { prices: [loadPrices, drawPrices], item: [loadItem, drawItem], builds: [() => loadBuilds(B.one && B.one.file), drawBuilds] };

// welcome runs the welcome animation once for each window that opens, as in the dashboard (nixny, 29.12.); loaded anew, the
// window shows itself at once. What it shows is fetched behind the animation; a click or a key ends it.
function welcome(st) {
  let been = false;
  try { been = !!sessionStorage.getItem('opened'); sessionStorage.setItem('opened', '1'); } catch (e) { /* no storage */ }
  if (been) document.documentElement.classList.remove('cw-wait');
  else crewWelcome({ target: '.marke img', skipText: t('welcome.skip'), sound: st.sound, volume: st.volume / 100 });
}

// look follows the app: another language, a new answer for the item key.
async function look() {
  if (document.hidden) return;
  const c = await api('GET', '/api/changes');
  if (c.error || c.n === S.n) return;
  const st = await api('GET', '/api/tools');
  if (st.error) return;
  const first = S.n < 0;
  S.n = c.n;
  S.mac = st.platform === 'darwin';
  crewKlick.set({ sound: st.ui_sound, haptic: false, volume: st.volume / 100 });
  // The game's names have a language of their own (itemlang.go): what shows them is fetched anew when it changes.
  const lang = st.lang || 'en', words = first || lang !== S.lang, other = words || st.items !== S.items;
  S.items = st.items;
  S.sample = st.sample;
  if (words) {
    await loadLang(lang);
    document.title = 'Crew – ' + t('tools.' + TOOL);
  }
  if (first) { TOOLS[TOOL][1](); welcome(st); }
  if (first || other) TOOLS[TOOL][0](); // names come from the app in its language
  else if (TOOL === 'item' && !I.busy) {
    const d = await api('GET', '/api/item');
    if (!d.error && JSON.stringify([d.last, d.key, d.overlay]) !== JSON.stringify([I.last, I.key, I.overlay])) { Object.assign(I, d); drawItem(); }
  }
}

// Prices: a new hour is fetched when the window is looked at again, never in the background.
for (const [on, ev] of [[document, 'visibilitychange'], [window, 'focus']]) on.addEventListener(ev, () => {
  if (document.hidden) return;
  look();
  if (TOOL === 'prices' && P.data && Date.now() / 1000 > P.data.hour + 7200 && Date.now() - P.at > 60000) loadPrices();
  if (TOOL === 'builds') lookBuilds();
});

if (TOOLS[TOOL]) { look(); setInterval(look, 2000); }
