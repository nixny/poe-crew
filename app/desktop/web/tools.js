// The tools' windows: exchange prices, what a copied item is worth, builds, crafting (tools.go). One page for all, the window says
// which (?w=). Like the app page it talks only to the app itself; the app fetches what comes from outside.
'use strict';

const SECRET = location.hash.slice(1); // handed over by the app when it opened this window
const TOOL = new URLSearchParams(location.search).get('w') || 'prices';
const S = { lang: 'en', dict: {}, fallback: {}, mac: false, n: -1 };

function t(key, vars) {
  const one = vars && Number(vars.n) === 1 ? key + '#one' : key;
  let s = S.dict[one] ?? S.fallback[one] ?? S.dict[key] ?? S.fallback[key] ?? key;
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
const SIGN = { prices: 'muenzen', item: 'suche', builds: 'plan', craft: 'amboss' };
const head = (sub, warn, ...right) => h('div', { class: 'thead' }, h('span', { class: 'marke' }, h('img', { src: 'logo.svg', alt: 'Crew', 'data-cw-target': true })), h('span', { class: 'mk' }, ic(SIGN[TOOL])),
  h('div', {}, h('h2', {}, t('tools.' + TOOL)), sub ? h('p', { class: 'sub' + (warn ? ' warnt' : '') }, sub) : ''), ...right);
const foot = (text) => h('p', { class: 'fuss' }, text ? text + ' ' : '', t('tools.ggg'));
const local = () => (S.lang === 'de' ? 'de-DE' : 'en-US');

// draw puts the page up anew. What had the focus has it again after that, with the cursor where it was.
function draw(...nodes) {
  const main = document.getElementById('main'), had = document.activeElement, down = window.scrollY;
  const key = (el) => el.tagName + '|' + (el.id || el.getAttribute('data-k') || el.getAttribute('aria-label') || el.textContent);
  const was = had && had !== main && main.contains(had) ? key(had) : '', field = was && /^(TEXTAREA|INPUT)$/.test(had.tagName);
  const at = field ? [had.selectionStart, had.selectionEnd] : null;
  main.className = 'wrap tools w-' + TOOL;
  const page = main.querySelector(':scope > .ap'), next = h('div', { class: 'ap' }, ...nodes);
  if (page) page.replaceChildren(...next.childNodes); else main.replaceChildren(next); // the same element: it fades in only once
  if (window.scrollY !== down) scrollTo({ top: down, behavior: 'instant' }); // the window on a Mac forgets it on a long page (nixny, 30.12.)
  const now = was && [...main.querySelectorAll('button,input,select,textarea,a,summary')].find((el) => key(el) === was);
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
  if (cls || !L.eye || A.pics[pic]) box.append(art(pic)); // had already: no blink while the player types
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
    A.pics[box.pic].then((url) => { L.loads--; if (!url) box.replaceChildren(); picsNext(); });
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
    ['unique', 'rare', 'none'].includes(x.how) || x.craft ? h('div', { class: 'itun' }, x.craft ? h('button', { class: 'btn sec', onclick: async () => { const r = await api('POST', '/api/item/craft'); if (r.error) msg(t('err.' + r.error), true); } }, ic('amboss', 's'), t('item.craft')) : '',
      h('button', { class: 'btn ter', onclick: () => api('POST', '/api/item/trade', {}) }, ic('pfeil', 's'), t(x.offers ? 'item.offers' : 'item.trade'))) : '');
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
  const wrap = (k) => keyLabel(k).replace(/ /g, '\u00a0').replace(/\+/g, '+\u200b');
  if (I.auto) return h('section', { class: 'card buehne' }, h('ol', { class: 'wege' },
    step(h('kbd', {}, t('item.copy_key')), t('item.way1'), t('item.way1_text')), step(ic('muenzen'), t('item.auto2'), t('item.auto2_text')),
    step(h('kbd', {}, '↑ ↓ Enter'), t('item.auto3'), t('item.auto3_text'))), S.mac ? h('p', { class: 'hlp' }, t('item.mac')) : '');
  return h('section', { class: 'card buehne' }, h('ol', { class: 'wege' },
    step(h('kbd', {}, t('item.copy_key')), t('item.way1'), t('item.way1_text')), step(h('kbd', {}, wrap(I.key) || '–'), t('item.way2'), t(I.key ? 'item.way2_text' : I.overlay ? 'item.card_off' : 'item.over_off')),
    step(ic('muenzen'), t('item.way3'), t(I.overlay ? 'item.step3' : 'item.step3_off'))), S.mac && I.key ? h('p', { class: 'hlp' }, t('item.mac')) : '');
}

function drawItem() {
  draw(head(t('item.lead'), false, I.last ? h('div', { class: 'tasten' }, h('kbd', {}, t('item.copy_key')), I.auto ? '' : [ic('pfeil', 's'), h('kbd', {}, keyLabel(I.key) || '–')]) : ''),
    I.slow ? h('section', { class: 'card buehne' }, h('p', { class: 'grund', role: 'status' }, t('prices.loading'))) : I.last ? itemResult(I.last) : itemWay(),
    h('section', { class: 'card einf' }, h('p', { class: 'ch' }, ic('kopie', 's'), t('item.paste'), h('button', { id: 'sample', type: 'button', class: 'lnk', onclick: sampleItem }, t('item.try'))), h('div', { class: 'tbar' },
      h('div', { class: 'feld' }, h('ul', { id: 'names', role: 'listbox', 'aria-label': t('item.names'), hidden: true }),
        h('textarea', { id: 'itemtext', class: 'inp', rows: 1, spellcheck: 'false', autocomplete: 'off', 'aria-autocomplete': 'list', 'aria-controls': 'names', 'aria-label': t('item.paste'), placeholder: t('item.paste_hint', { name: S.items === 'de' ? 'Göttliche' : 'Divine' }), value: I.text,
          onfocus: () => { if (!I.warm) { I.warm = true; api('GET', '/api/item/names?q='); } }, // the prices, for the first letter
          oninput: (e) => { I.text = e.target.value; askNames(); }, onkeydown: nameKeys, onblur: closeNames })))),
    foot(t(I.auto ? 'item.once_auto' : I.key ? 'item.once' : 'item.once_none')));
  fillNames();
}

// ── Builds ──

// What is in a build, one character at a time: the tabs at the very top go through them (nixny, 30.12.). It is added and
// changed in the app window, at the character (charbuild.js).
const B = { list: null, one: null, who: null, part: '', look: -1, n: 0, asked: 0, anew: false };

// loadBuilds asks what lies in the folder and whose is which; anew: the names from the game may be in another language now.
// That wish stays until an answer came: two of these can be on their way at once, and only the last one counts.
async function loadBuilds(anew) {
  B.anew = B.anew || !!anew;
  const n = ++B.n, d = await api('GET', '/api/builds');
  if (n !== B.n) return; // asked again meanwhile: that answer counts
  if (d.error) return msg(t('err.' + d.error), true);
  anew = B.anew;
  B.anew = false;
  const was = JSON.stringify(B.list), names = Object.keys(d.shown), wish = d.look.n !== B.look ? d.look.char || (B.look < 0 ? d.who : '') : '';
  B.look = d.look.n;
  const who = [wish, B.who, d.who, d.main].find((x) => names.includes(x)) ?? names[0] ?? '';
  if (!anew && was === JSON.stringify(d) && who === B.who) return;
  B.list = d;
  if (anew || JSON.stringify((JSON.parse(was) || {}).builds) !== JSON.stringify(d.builds)) V.parts = {}; // the files are others now
  const g = groupOf(d.shown[who]);
  return pickChar(who, who === B.who && g && g.list.some((x) => x.b.file === B.part) ? B.part : '');
}

// pickChar shows the build of a character, at their level: the act they are in, or the part they chose here.
async function pickChar(who, part = '') {
  if (who !== B.who) V.level = V.own = 0;
  B.who = who;
  B.part = part;
  const n = ++B.asked, file = part || B.list.shown[who];
  const d = file ? await api('GET', '/api/builds/one?peek=1&file=' + encodeURIComponent(file) + '&char=' + encodeURIComponent(who) + (part ? '' : '&now=1')) : null;
  if (n !== B.asked) return; // another one was chosen meanwhile
  if (d && d.error) msg(t('err.' + d.error), true);
  const other = !B.one || !d || B.one.file !== d.file;
  B.one = d && !d.error ? d : null;
  drawBuilds();
  if (other) scrollTo(0, 0); // from its top, however far the last one was read
}

// pickPart is another part of the build. Acts are only looked at: which one the overview shows, the game decides. Of parts
// that are no acts ("Endgame") the overview shows the one chosen here, there is no other place to choose it.
async function pickPart(x) {
  const who = B.who, act = (y) => y && /^(act|akt) \d+$/i.test(y.part), shown = B.list.shown[who], g = groupOf(shown);
  // The same act twice, or first acts that could belong to two classes: the game cannot tell which one, the click does.
  const open = g.list.filter((y) => y.part === x.part).length > 1 || !g.asc && B.list.builds.some((b) => b.ascendancy && b.name.endsWith(' - ' + g.name));
  if (open || !act(x) || !act(g.list.find((y) => y.b.file === shown))) {
    const r = await (who ? api('POST', '/api/builds/for', { char: who, file: x.b.file }) : api('GET', '/api/builds/one?file=' + encodeURIComponent(x.b.file)));
    if (r.error) msg(t('err.' + r.error), true);
    else if (who === B.who) B.part = x.b.file;
    await loadBuilds();
    if (r.error || who !== B.who || (B.one || {}).file === x.b.file) return; // else it was the overlay's already: nothing had changed there
  }
  return pickChar(who, x.b.file);
}

function drawBuilds() {
  const d = B.list;
  if (!d) return draw(head());
  const chars = d.chars, g = groupOf(d.shown[B.who]), at = (B.one || {}).file || B.part;
  const info = (c) => [c.class, c.level > 1 ? t('ap.v_level', { n: c.level }) : ''].filter(Boolean).join(' · ');
  const add = (cls, label) => h('button', { type: 'button', id: 'add', class: cls, onclick: () => api('POST', '/api/builds/add', { char: B.who }) }, ic('upload', 's'), t(label));
  const tabs = chars.length > 1 ? h('div', { class: 'wer', role: 'group', 'aria-label': t('builds.whose') }, chars.map((c) => h('button', { type: 'button', 'data-k': 'wer ' + c.name, 'aria-pressed': String(c.name === B.who), onclick: () => pickChar(c.name) }, h('b', {}, c.name), h('small', {}, info(c)))))
    : h('div', {}, h('h2', {}, B.who || t('tools.builds')), chars.length ? h('p', { class: 'sub' }, info(chars[0])) : '');
  draw(h('div', { class: 'thead' }, h('span', { class: 'marke' }, h('img', { src: 'logo.svg', alt: 'Crew', 'data-cw-target': true })), tabs, g ? add('btn ter', 'builds.other') : ''),
    g && g.list.length > 1 ? h('div', { class: 'seg', role: 'group', 'aria-label': groupName(g) }, g.list.map((x) => h('button', { type: 'button', 'data-k': 'teil ' + x.b.file, class: x.b.file === at ? 'on' : null, 'aria-pressed': String(x.b.file === at), onclick: () => pickPart(x) }, x.part))) : '',
    B.one ? buildView(B.one) : g ? '' : h('section', { class: 'card leer' }, h('span', { class: 'mk' }, ic('plan')), h('h3', {}, B.who ? t('builds.none_for', { name: B.who }) : t('profile.build_none')), B.who ? h('p', { class: 'hlp' }, t('builds.none_where')) : '', add('btn pri', 'builds.add')),
    foot());
}

// ── Start ──

const TOOLS = { prices: [loadPrices, drawPrices], item: [loadItem, drawItem], builds: [() => loadBuilds(true), drawBuilds], craft: [loadCrafting, drawCrafting] };

// welcome runs the welcome animation once for each window that opens, as in the dashboard (nixny, 29.12.); loaded anew, the
// window shows itself at once. What it shows is fetched behind the animation; a click or a key ends it.
function welcome(st) {
  let been = false;
  try { been = !!sessionStorage.getItem('opened'); sessionStorage.setItem('opened', '1'); } catch (e) { /* no storage */ }
  if (been) document.documentElement.classList.remove('cw-wait');
  else crewWelcome({ target: '.marke img', skipText: t('welcome.skip'), sound: st.sound, volume: st.volume / 100 });
}

// craftHere says that the player is at the window "Crafting": from here the pinned card has its keys at once in the game.
const craftHere = () => TOOL === 'craft' && !CRAFT_OVER && document.hasFocus() ? '?here=1' : '';
// look follows the app: another language, a new answer for the item key.
async function look() {
  if (document.hidden) return;
  const c = await api('GET', '/api/changes' + craftHere());
  if (c.error || c.n === S.n) return;
  const st = await api('GET', '/api/tools');
  if (st.error) return;
  const first = S.n < 0;
  S.n = c.n;
  S.mac = st.platform === 'darwin';
  crewKlick.set({ sound: st.ui_sound && !CRAFT_OVER, haptic: false, volume: st.volume / 100, own: st.ui_volume / 100 });
  // The game's names have a language of their own (itemlang.go): what shows them is fetched anew when it changes.
  const lang = st.lang || 'en', words = first || lang !== S.lang, other = words || st.items !== S.items;
  S.items = st.items;
  S.sample = st.sample;
  if (words) {
    await loadLang(lang);
    document.title = 'Crew – ' + t('tools.' + TOOL);
  }
  if (first) { TOOLS[TOOL][1](); if (CRAFT_OVER) overStart(); else welcome(st); }
  if (first || other || TOOL === 'craft') TOOLS[TOOL][0](); // names come from the app in its language
  else if (TOOL === 'builds') loadBuilds(); // given to somebody else, a level more, or another character asked for
  else if (TOOL === 'item' && !I.busy) {
    const d = await api('GET', '/api/item');
    if (!d.error && JSON.stringify([d.last, d.key, d.overlay, d.auto]) !== JSON.stringify([I.last, I.key, I.overlay, I.auto])) { Object.assign(I, d); drawItem(); }
  }
}

// Prices: a new hour is fetched when the window is looked at again, never in the background.
for (const [on, ev] of [[document, 'visibilitychange'], [window, 'focus']]) on.addEventListener(ev, () => {
  if (document.hidden) return;
  look();
  if (TOOL === 'prices' && P.data && Date.now() / 1000 > P.data.hour + 7200 && Date.now() - P.at > 60000) loadPrices();
  if (TOOL === 'builds' && B.list) loadBuilds(); // a build saved meanwhile is simply there
});

if (TOOLS[TOOL]) { look(); setInterval(look, 2000); }
