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
}

const time = (unix) => new Date(unix * 1000).toLocaleTimeString(S.lang === 'de' ? 'de-DE' : 'en-GB', { hour: '2-digit', minute: '2-digit' });
const card = (icon, title, ...kids) => h('section', { class: 'card' }, h('p', { class: 'ch' }, ic(icon, 's'), title), ...kids);
// head: the tool's sign and name, one line about it, and on the right what holds for the whole window.
const SIGN = { prices: 'muenzen', item: 'suche', builds: 'plan' };
const head = (sub, warn, ...right) => h('div', { class: 'thead' }, h('span', { class: 'mk' }, ic(SIGN[TOOL])),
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

// keyLabel shows a key as this system does: ⌥⌘K on a Mac.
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
  const d = P.data, rows = priceRows();
  P.body.replaceChildren(...rows.map((x) => h('tr', { class: x.thin ? 'aus' : null },
    h('th', { scope: 'row', title: x.name }, x.name, x.thin ? h('small', {}, t('prices.thin')) : ''),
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

const I = { last: null, key: '', overlay: false, text: '', busy: false };

async function loadItem() {
  const d = await api('GET', '/api/item');
  if (d.error) return;
  Object.assign(I, d);
  drawItem();
}

async function checkItem() {
  const field = document.getElementById('itemtext');
  I.text = field.value;
  if (!I.text.trim() || I.busy) return;
  I.busy = true;
  drawItem();
  const d = await api('POST', '/api/item', { text: I.text });
  I.busy = false;
  if (d.error) msg(t('err.' + d.error), true); else I.last = d.last;
  drawItem();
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
  const top = h('div', { class: 'itop' }, h('div', {}, x.name ? h('h3', {}, x.name) : '', h('p', { class: 'sub' }, [x.base, x.league].filter(Boolean).join(' · '))),
    ['unique', 'rare', 'none'].includes(x.how) ? h('button', { class: 'btn ter', onclick: () => api('POST', '/api/item/trade', {}) }, ic('pfeil', 's'), t('item.trade')) : '');
  if (!priced) return h('section', { class: 'card' }, x.name ? top : '', h('p', { class: x.how === 'offline' ? 'hlp warnt' : x.name ? 'grund' : null }, x.how === 'offline' ? ic('warn', 's') : '', t('item.' + x.how)));
  const known = tr ? tr.points.filter((p) => p !== null) : [];
  const worth = (p) => trendWorth(p, x, S.lang); // each day in the money of today, so the numbers fit the price
  return h('section', { class: 'card' }, top,
    h('div', { class: 'wert' }, h('div', {}, h('p', { class: 'worth' }, itemWorth(x, x.stack, S.lang)),
      x.stack > 1 ? h('p', { class: 'sub' }, t('item.each', { n: x.stack.toLocaleString(local()), worth: itemWorth(x, 1, S.lang) })) : '',
      tr ? [h('p', { class: ('kurs ' + trendCls(tr.change)).trim() }, t(tr.in === 'ex' ? 'trend.in_ex' : 'trend.days', { change: signedPct(tr.change, S.lang, true), n: tr.points.length })),
        h('p', { class: 'sub' }, t('trend.range', { low: worth(Math.min(...known)), high: worth(Math.max(...known)) }))] : ''),
    tr ? trendView(x) : ''),
    x.thin ? h('p', { class: 'hlp warnt' }, ic('warn', 's'), t('item.thin')) : '',
    h('p', { class: 'hlp' }, t(x.how === 'unique' ? 'item.from_scout' : 'item.from_exchange', { time: time(x.hour) }), tr ? ' ' + t(tr.in === 'ex' ? 'trend.from_ex' : 'trend.from') : ''));
}

function drawItem() {
  draw(head(t('item.lead')),
    I.last ? itemResult(I.last) : '',
    h('div', { class: 'zwei' },
      card('schluessel', t('item.how'), h('ol', {}, h('li', {}, t('item.step1')), h('li', {}, t('item.step2') + ' ', h('kbd', {}, keyLabel(I.key) || '–')),
        h('li', {}, t(I.overlay ? 'item.step3' : 'item.step3_off'))), S.mac && !I.last ? h('p', { class: 'hlp' }, t('item.mac')) : ''),
      card('kopie', t('item.paste'), h('textarea', { id: 'itemtext', class: 'inp', rows: 4, spellcheck: 'false', 'aria-label': t('item.paste'), placeholder: t('item.paste_hint'), value: I.text, oninput: (e) => { I.text = e.target.value; } }),
        h('button', { id: 'check', class: 'btn pri', 'aria-disabled': I.busy ? 'true' : null, onclick: checkItem }, t(I.busy ? 'prices.loading' : 'item.check')))),
    foot(t('item.once')));
}

// ── Builds ──

const SITES = [['mobalytics', 'Mobalytics'], ['maxroll', 'Maxroll'], ['ninja', 'poe.ninja']];
const B = { list: null, one: null, code: '', dir: null, shown: '' };

async function loadBuilds(open) {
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
  if (!d.error && B.list && JSON.stringify(d.builds) !== JSON.stringify(B.list.builds)) loadBuilds(B.one && B.one.file);
}

// importBuilds adds what was typed or chosen: each is { text } or { zip }, a package in base64.
async function importBuilds(what) {
  const n = { added: 0, had: 0, bad: 0 };
  let file = '', error = '';
  for (const one of what) {
    const d = one.error ? one : await api('POST', '/api/builds/import', one);
    if (d.error) { error = d.error; n.bad++; continue; }
    file = file || d.file;
    for (const k in n) n[k] += d[k];
  }
  if (!file) return msg(t('err.' + error), true);
  B.code = '';
  await loadBuilds(file);
  const all = n.added + n.had + n.bad;
  msg(all === 1 ? t(n.had ? 'builds.had' : 'builds.added') : [n.added && t('builds.many', n), n.had && t('builds.many_had', n), n.bad && t('builds.many_bad', n)].filter(Boolean).join(' '), !!n.bad);
}

// buildFrom reads a chosen file: a build, or a package of them ("PK" at its start).
async function buildFrom(f) {
  if (f.size > 1048576) return { error: 'build.big' };
  try {
    if (await f.slice(0, 2).text() !== 'PK') return { text: await f.text() };
    const url = await new Promise((done, fail) => { const r = new FileReader(); r.onload = () => done(r.result); r.onerror = fail; r.readAsDataURL(f); });
    return { zip: url.slice(url.indexOf(',') + 1) };
  } catch (e) { return { error: 'build.gone' }; }
}

async function copyCode() {
  try { await navigator.clipboard.writeText(B.one.code); msg(t('p2p.copied')); } catch (e) { msg(t('err.unknown'), true); }
}

async function setBuildDir(dir) {
  const d = await api('POST', '/api/builds/dir', { dir });
  if (d.error) return msg(t('err.' + d.error), true);
  B.one = B.dir = null;
  loadBuilds();
}

function drawBuilds() {
  const d = B.list;
  if (!d) return draw(head());
  const pick = h('input', { type: 'file', multiple: true, accept: '.build,.zip,application/json,application/zip', hidden: true, onchange: async (e) => {
    const what = await Promise.all([...e.target.files].map(buildFrom));
    e.target.value = ''; // the same file can be chosen again
    if (what.length) importBuilds(what);
  } });
  const take = () => { if (B.code.trim()) importBuilds([{ text: B.code }]); };
  const list = document.querySelector('.wahl1'), top = list ? list.scrollTop : 0;
  draw(head(t(d.game ? 'builds.lead' : d.own_dir ? 'builds.lead_own' : 'builds.lead_nogame'), !d.game),
    // One line is enough: the code has none of its own, and in the text of a file they mean nothing.
    h('div', { class: 'tbar' }, h('input', { class: 'inp', autocomplete: 'off', spellcheck: 'false', 'aria-label': t('builds.code'), placeholder: t('builds.code'), value: B.code, oninput: (e) => { B.code = e.target.value; }, onkeydown: (e) => { if (e.key === 'Enter') take(); } }),
      h('button', { class: 'btn ter', onclick: take }, t('builds.take')), h('button', { class: 'btn ter', onclick: () => pick.click() }, ic('upload', 's'), t('builds.file')), pick),
    h('p', { class: 'hlp' }, t('builds.sites'), SITES.map(([id, name], i) => [i ? ', ' : ' ', h('button', { type: 'button', class: 'lnk', onclick: () => api('POST', '/api/builds/site', { site: id }) }, name)]), '. ' + t('builds.sites_how')),
    d.builds.length ? h('div', { class: 'two' },
      h('section', { class: 'card wahl1' }, h('p', { class: 'ch' }, ic('plan', 's'), t('builds.yours')),
        h('div', { class: 'blist' }, d.builds.map((b) => h('button', { type: 'button', 'data-k': b.file, title: b.name, 'aria-pressed': String(!!B.one && B.one.file === b.file), class: B.one && B.one.file === b.file ? 'on' : null, disabled: b.broken, onclick: () => openBuild(b.file) },
          h('b', {}, b.name), h('small', {}, b.broken ? t('builds.broken') : [b.ascendancy, t('builds.n_passives', { n: b.passives })].filter(Boolean).join(' · '))))),
        d.more ? h('p', { class: 'hlp' }, t('builds.more')) : ''),
      B.one ? buildView(B.one) : '')
      : h('div', { class: 'empty' }, h('span', { class: 'mk' }, ic('plan')), h('div', {}, h('b', {}, t('builds.empty')), h('p', {}, t('builds.empty_text')))),
    h('section', { class: 'card ordn' }, h('div', { class: 'setrow' }, h('div', {}, h('b', {}, t('builds.dir')), h('small', { class: 'pfad', title: d.dir }, h('bdi', {}, d.dir))),
      d.own_dir ? h('button', { class: 'lnk', onclick: () => setBuildDir('') }, t('builds.reset_dir')) : '',
      h('button', { class: 'lnk', onclick: () => { B.dir = B.dir === null ? d.dir : null; drawBuilds(); } }, t('builds.other_dir')),
      h('button', { class: 'btn ter', onclick: async () => { const r = await api('POST', '/api/builds/folder', {}); if (r.error) msg(t('err.' + r.error), true); } }, t('builds.show_dir'))),
    B.dir !== null ? h('div', { class: 'tbar' }, h('input', { class: 'inp', autocomplete: 'off', spellcheck: 'false', 'aria-label': t('builds.dir'), value: B.dir, oninput: (e) => { B.dir = e.target.value; } }),
      h('button', { class: 'btn ter', onclick: () => setBuildDir(B.dir) }, t('builds.use_dir'))) : ''),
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
  const lang = st.lang || 'en', other = first || lang !== S.lang;
  if (other) {
    await loadLang(lang);
    document.title = 'Crew – ' + t('tools.' + TOOL);
  }
  if (first) TOOLS[TOOL][1]();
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
