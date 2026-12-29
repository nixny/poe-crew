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
const head = (title, ...right) => h('div', { class: 'thead' }, h('h2', {}, title), ...right);
const foreign = () => h('p', { class: 'hlp' }, t('tools.ggg'));

// draw puts the page up anew. What had the focus has it again after that, with the cursor where it was.
function draw(...nodes) {
  const main = document.getElementById('main'), had = document.activeElement;
  const key = (el) => el.tagName + '|' + (el.id || el.getAttribute('data-k') || el.getAttribute('aria-label') || el.textContent);
  const was = had && had !== main && main.contains(had) ? key(had) : '', field = was && /^(TEXTAREA|INPUT)$/.test(had.tagName);
  const at = field ? [had.selectionStart, had.selectionEnd] : null;
  main.className = 'wrap tools';
  main.replaceChildren(h('div', { class: 'ap' }, ...nodes));
  const now = was && [...main.querySelectorAll('button,input,select,textarea,a')].find((el) => key(el) === was);
  if (!now) return;
  now.focus({ preventScroll: true });
  if (at && at[0] !== null) now.setSelectionRange(...at);
}

// keyLabel shows a key as this system does: ⌥⌘K on a Mac.
function keyLabel(v) {
  const sym = { Ctrl: '⌃', Alt: '⌥', Shift: '⇧', Cmd: '⌘' };
  return S.mac ? (v || '').split('+').map((p) => sym[p] || p).join('') : v || '';
}

// ── Exchange prices ──

const CATS = ['currency', 'essence', 'rune', 'omen', 'gem', 'fragment', 'delirium', 'breach', 'abyss'];
const P = { data: null, cat: '', find: '', sort: 'ex', body: null };

async function loadPrices(league) {
  const d = await api('GET', '/api/prices' + (league ? '?league=' + encodeURIComponent(league) : ''));
  if (d.error) { if (P.data) msg(t('err.' + d.error), true); else P.failed = d.error; } else { P.data = d; P.failed = ''; }
  P.at = Date.now();
  drawPrices();
}

function priceRows() {
  const d = P.data, find = P.find.trim().toLowerCase();
  const rows = d.items.filter((x) => (!P.cat || x.cat === P.cat) && (!find || x.name.toLowerCase().includes(find)));
  if (P.sort === 'name') rows.sort((a, b) => a.name.localeCompare(b.name, S.lang));
  if (P.sort === 'change') rows.sort((a, b) => (b.change ?? -9) - (a.change ?? -9));
  return rows; // else as they came: the most valuable first
}

function changeCell(x) {
  if (x.change === undefined) return h('td', { class: 'r' }, '–');
  return h('td', { class: 'r' }, h('span', { class: x.thin ? null : trendCls(x.change) || null }, signedPct(x.change, S.lang)));
}

function fillPrices() {
  const d = P.data, rows = priceRows();
  P.body.replaceChildren(...rows.map((x) => h('tr', { class: x.thin ? 'aus' : null },
    h('th', { scope: 'row', title: x.name }, x.name, x.thin ? h('small', {}, t('prices.thin')) : ''),
    h('td', { class: 'r j' }, worthOf(x.ex, d, S.lang)), changeCell(x), h('td', { class: 'r' }, Math.round(x.units).toLocaleString(S.lang === 'de' ? 'de-DE' : 'en-US')))));
  if (!rows.length) P.body.append(h('tr', {}, h('td', { colspan: 4 }, t('prices.none'))));
}

function drawPrices() {
  const title = t('tools.prices'), d = P.data;
  if (!d) {
    return draw(head(title), P.failed ? card('warn', t('prices.failed_title'), h('p', {}, t('err.' + P.failed)),
      h('div', { class: 'arow' }, h('button', { class: 'btn pri', onclick: () => { P.failed = ''; drawPrices(); loadPrices(); } }, t('prices.again')))) : h('p', { class: 'lead', role: 'status' }, t('prices.loading')));
  }
  const cats = CATS.filter((c) => d.items.some((x) => x.cat === c));
  if (P.cat && !cats.includes(P.cat)) P.cat = ''; // none of it was traded in this league
  const sortable = (key, label, cls) => h('th', { class: cls, scope: 'col', 'aria-sort': P.sort === key ? (key === 'name' ? 'ascending' : 'descending') : null },
    h('button', { class: 'lnk', type: 'button', onclick: () => { P.sort = key; drawPrices(); } }, label));
  P.body = h('tbody', {});
  const rate = (one, ex) => (ex > 0 ? t('prices.rate', { one, ex: worthNum(ex, S.lang) }) : '');
  draw(head(title),
    h('p', { class: 'lead' }, t('prices.lead', { from: time(d.hour), to: time(d.hour + 3600) })),
    d.old ? h('p', { class: 'hlp', role: 'status' }, t('prices.old')) : '',
    h('div', { class: 'tbar' },
      h('input', { id: 'find', class: 'inp', type: 'search', autocomplete: 'off', placeholder: t('prices.find'), 'aria-label': t('prices.find'), value: P.find, oninput: (e) => { P.find = e.target.value; fillPrices(); } }),
      h('select', { class: 'inp', 'aria-label': t('prices.league'), onchange: (e) => loadPrices(e.target.value) }, d.leagues.map((l) => h('option', { value: l, selected: l === d.league }, l)))),
    h('div', { class: 'seg', role: 'group', 'aria-label': t('prices.kind') }, ['', ...cats].map((c) =>
      h('button', { type: 'button', 'aria-pressed': String(P.cat === c), onclick: () => { P.cat = c; drawPrices(); } }, t(c ? 'prices.c_' + c : 'prices.all')))),
    card('muenzen', [rate('1 Div', d.div), rate('1 Chaos', d.chaos)].filter(Boolean).join(' · ') || d.league,
      h('table', { class: 'pf' }, h('colgroup', {}, h('col', {}), h('col', { class: 'n' }), h('col', { class: 'n' }), h('col', { class: 'n' })),
        h('thead', {}, h('tr', {}, sortable('name', t('prices.item')), sortable('ex', t('prices.price'), 'r j'), sortable('change', t('prices.change'), 'r'), h('th', { class: 'r', scope: 'col' }, t('prices.units')))),
        P.body),
      h('p', { class: 'hlp' }, t('prices.hint'))),
    foreign());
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

// trendView is how the price moved in the last days: the change, the line, the lowest and the highest.
function trendView(x) {
  const tr = x.trend, known = tr.points.filter((p) => p !== null);
  // Each day in the money of today, so the numbers fit the price above.
  const worth = (p) => trendWorth(p, x, S.lang);
  const day = (i) => new Date((tr.from + i * 86400) * 1000).toLocaleDateString(S.lang === 'de' ? 'de-DE' : 'en-GB', { day: 'numeric', month: 'long', timeZone: 'UTC' });
  return [h('div', { class: ('trendrow ' + trendCls(tr.change)).trim() }, trendLine(tr, 280, 64, (p, i) => day(i) + ': ' + worth(p)),
    h('b', {}, t(tr.in === 'ex' ? 'trend.in_ex' : 'trend.days', { change: signedPct(tr.change, S.lang, true), n: tr.points.length }))),
  h('p', { class: 'hlp' }, t('trend.range', { low: worth(Math.min(...known)), high: worth(Math.max(...known)) }) + ' ' + t(tr.in === 'ex' ? 'trend.from_ex' : 'trend.from'))];
}

function itemResult(x) {
  const trade = () => h('div', { class: 'arow' }, h('button', { class: 'btn ter', onclick: () => api('POST', '/api/item/trade', {}) }, ic('pfeil', 's'), t('item.trade')));
  const name = [h('b', {}, x.name), x.base ? h('small', { class: 'hlp' }, ' ' + x.base) : ''];
  if (x.how === 'exchange' || x.how === 'unique') {
    return card('muenzen', x.league, h('p', {}, name), h('p', { class: 'worth' }, worthOf(x.ex * x.stack, x, S.lang)),
      x.stack > 1 ? h('p', {}, t('item.each', { n: x.stack.toLocaleString(S.lang === 'de' ? 'de-DE' : 'en-US'), worth: worthOf(x.ex, x, S.lang) })) : '',
      x.trend ? trendView(x) : '', x.thin ? h('p', { class: 'hlp' }, t('item.thin')) : '',
      h('p', { class: 'hlp' }, t(x.how === 'unique' ? 'item.from_scout' : 'item.from_exchange', { time: time(x.hour) })), x.how === 'unique' ? trade() : '');
  }
  return card(x.how === 'offline' ? 'warn' : 'suche', x.league || t('tools.item'), x.name ? h('p', {}, name) : '', h('p', {}, t('item.' + x.how)),
    x.how === 'rare' || x.how === 'none' ? trade() : '');
}

function drawItem() {
  draw(head(t('tools.item')),
    I.last ? itemResult(I.last) : '',
    card('schluessel', t('item.how'), h('ol', {}, h('li', {}, t('item.step1')), h('li', {}, t('item.step2') + ' ', h('kbd', {}, keyLabel(I.key) || '–')),
      h('li', {}, t(I.overlay ? 'item.step3' : 'item.step3_off'))), h('p', { class: 'hlp' }, t('item.once')),
      S.mac ? h('p', { class: 'hlp' }, t('item.mac')) : ''),
    card('kopie', t('item.paste'), h('div', { class: 'fld' }, h('textarea', { id: 'itemtext', class: 'inp', rows: 6, spellcheck: 'false', 'aria-label': t('item.paste'), placeholder: t('item.paste_hint'), value: I.text, oninput: (e) => { I.text = e.target.value; } })),
      h('button', { id: 'check', class: 'btn pri', 'aria-disabled': I.busy ? 'true' : null, onclick: checkItem }, t(I.busy ? 'prices.loading' : 'item.check'))),
    foreign());
}

// ── Builds ──

const B = { list: null, one: null, code: '', dir: null };

async function loadBuilds(open) {
  const d = await api('GET', '/api/builds');
  if (d.error) return msg(t('err.' + d.error), true);
  B.list = d;
  if (open && d.builds.some((b) => b.file === open && !b.broken)) return openBuild(open);
  B.one = null; // it is gone, or cannot be read any more
  drawBuilds();
}

async function openBuild(file) {
  const d = await api('GET', '/api/builds/one?file=' + encodeURIComponent(file));
  if (d.error) msg(t('err.' + d.error), true);
  B.one = d.error ? null : d;
  drawBuilds();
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

function buildPart(p) {
  return h('li', {}, h('b', {}, p.name), p.levels ? ' · ' + t('builds.levels', { levels: p.levels }) : '',
    p.supports ? h('small', {}, p.supports.map((s) => s.name + (s.levels ? ' (' + s.levels + ')' : '') + (s.text ? ': ' + s.text : '')).join(' · ')) : '', p.text ? h('small', {}, p.text) : '');
}

function buildView(b) {
  const part = (title, list, make) => (list.length ? [h('h3', { class: 'tsub' }, title), h('ul', { class: 'gems' }, list.map(make))] : '');
  const slot = (id) => { const k = 'builds.s_' + id.toLowerCase(); return S.fallback[k] ? t(k) : id; };
  return card('plan', [b.ascendancy, t('builds.n_passives', { n: b.passives })].filter(Boolean).join(' · '),
    h('h3', {}, b.name), b.author ? h('p', { class: 'hlp' }, t('builds.by', { name: b.author })) : '', b.description ? h('p', {}, b.description) : '',
    h('div', { class: 'arow' }, h('button', { class: 'btn pri', onclick: copyCode }, ic('kopie', 's'), t('builds.copy')),
      b.link ? h('a', { class: 'lnk', href: b.link, target: '_blank', rel: 'noopener noreferrer' }, t('builds.link')) : ''),
    part(t('builds.skills'), b.skills, buildPart), part(t('builds.gear'), b.slots, (s) => buildPart({ ...s, name: slot(s.name) })),
    part(t('builds.notes'), b.notes, (n) => h('li', {}, n.text)));
}

function drawBuilds() {
  const d = B.list;
  if (!d) return draw(head(t('tools.builds')));
  const pick = h('input', { type: 'file', multiple: true, accept: '.build,.zip,application/json,application/zip', hidden: true, onchange: async (e) => {
    const what = await Promise.all([...e.target.files].map(buildFrom));
    e.target.value = ''; // the same file can be chosen again
    if (what.length) importBuilds(what);
  } });
  const list = d.builds.length ? h('div', { class: 'blist' }, d.builds.map((b) => h('button', { type: 'button', 'data-k': b.file, class: B.one && B.one.file === b.file ? 'on' : null, disabled: b.broken, onclick: () => openBuild(b.file) },
    h('b', {}, b.name), h('small', {}, b.broken ? t('builds.broken') : [b.ascendancy, b.author].filter(Boolean).join(' · ')))), d.more ? h('p', { class: 'hlp' }, t('builds.more')) : '')
    : h('p', {}, t('builds.empty'));
  draw(head(t('tools.builds'), h('button', { class: 'btn ter', onclick: () => loadBuilds(B.one && B.one.file) }, t('builds.reload'))),
    h('p', { class: 'lead' }, t(d.game ? 'builds.lead' : d.own_dir ? 'builds.lead_own' : 'builds.lead_nogame')),
    h('div', { class: 'two' },
      h('div', { class: 'cards' }, card('plan', t('builds.yours'), list),
        card('download', t('builds.import'), h('div', { class: 'fld' }, h('textarea', { class: 'inp', rows: 3, spellcheck: 'false', 'aria-label': t('builds.code'), placeholder: t('builds.code'), value: B.code, oninput: (e) => { B.code = e.target.value; } })),
          h('div', { class: 'btns' }, h('button', { class: 'btn ter', onclick: () => { if (B.code.trim()) importBuilds([{ text: B.code }]); } }, t('builds.take')), h('button', { class: 'btn ter', onclick: () => pick.click() }, ic('upload', 's'), t('builds.file'))), pick)),
      B.one ? buildView(B.one) : card('idee', t('builds.share'), h('p', {}, t('builds.share_text')))),
    card('zahnrad', t('builds.dir'), h('p', { class: 'hlp path' }, d.dir),
      h('div', { class: 'arow' }, h('button', { class: 'btn ter', onclick: async () => { const r = await api('POST', '/api/builds/folder', {}); if (r.error) msg(t('err.' + r.error), true); } }, t('builds.show_dir')),
        h('button', { class: 'lnk', onclick: () => { B.dir = B.dir === null ? d.dir : null; drawBuilds(); } }, t('builds.other_dir')),
        d.own_dir ? h('button', { class: 'lnk', onclick: () => setBuildDir('') }, t('builds.reset_dir')) : ''),
      B.dir !== null ? h('div', { class: 'tbar' }, h('input', { class: 'inp', autocomplete: 'off', spellcheck: 'false', 'aria-label': t('builds.dir'), value: B.dir, oninput: (e) => { B.dir = e.target.value; } }),
        h('button', { class: 'btn ter', onclick: () => setBuildDir(B.dir) }, t('builds.use_dir'))) : ''),
    foreign());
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
});

if (TOOLS[TOOL]) { look(); setInterval(look, 2000); }
