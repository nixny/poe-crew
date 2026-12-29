// The glance, a card of its own over the game (glance.go): the build, prices, the item checked last. So the player
// never has to leave the game for a look. The app holds the keys and says which row is open and at which page.
'use strict';

const G = { data: {}, at: {}, busy: {}, pics: {}, wait: [], loads: 0, v: 0, n: {} }; // v goes up with everything new: only then the menu is drawn again
const GLANCE = { build: 'verteilen', prices: 'muenzen', item: 'suche' }; // the rows, with their sign
const GLANCE_FOR = { head: 3e4, build: 3e4, prices: 6e4, item: 2000 }; // how long an answer stands while the menu is open, in ms

const glanceAsk = (path) => fetch('/api/' + path, { headers: { 'X-PoeCrew-UI': SECRET } });

// glanceOf returns what is known for a row ("head": what stands on the closed rows), and asks the app for it.
function glanceOf(what) {
  if (!what) return null;
  if (!G.busy[what] && Date.now() - (G.at[what] || 0) > GLANCE_FOR[what]) {
    G.busy[what] = true;
    glanceAsk('glance?what=' + what).then((r) => r.json()).catch(() => ({ error: 'app.unreachable' })).then((d) => {
      G.at[what] = Date.now() - (what === 'head' && !d.div ? 27e3 : 0); G.busy[what] = false; // no rate yet: it is on its way, asked again in 3 s
      if (what === 'head' && !d.div && G.data.head) d.div = G.data.head.div; // just being fetched: the last known rate stays
      if (JSON.stringify(d) !== JSON.stringify(G.data[what])) { if (what === 'build') delete G.data.tree; G.data[what] = d; G.v++; G.n[what] = G.v; if (what === 'item' || what === 'prices') G.at.head = 0; }
    });
  }
  return G.data[what] || null;
}
function glanceOver() { G.data = {}; G.at = {}; G.box = null; for (const p in G.pics) if (G.pics[p].none) delete G.pics[p]; } // the menu is closed: the next time it shows what is so then

// glanceLoad gets a picture, two at a time: a browser has six lines to the app, and on a slow one to the pictures all
// would wait, the keys of this card with them. What failed is not asked for again until the card is opened anew.
function glanceLoad(pic) {
  if (G.pics[pic]) return G.pics[pic].url;
  const p = G.pics[pic] = { none: false };
  p.url = new Promise((done) => G.wait.push(() => glanceAsk('art?p=' + encodeURIComponent(pic)).then((r) => (r.ok ? r.blob() : null))
    .then((b) => (b ? URL.createObjectURL(b) : '')).catch(() => '').then((url) => { p.none = !url; if (!url && !document.getElementById('omenu')) delete G.pics[pic]; done(url); })));
  glanceNext();
  return p.url;
}
function glanceNext() {
  if (G.loads >= 2 || !G.wait.length) return;
  G.loads++;
  G.wait.shift()().then(() => { G.loads--; glanceNext(); });
}
function glancePic(pic, cls) {
  const box = el('span', 'qpic ' + (cls || ''));
  if (pic) glanceLoad(pic).then((url) => { if (!url) return; const img = el('img', ''); img.alt = ''; img.src = url; box.append(img); });
  return box;
}

const glanceHolds = (x, level) => !level || x.span[0] <= level && level <= x.span[1];

// ── The build: three pages ──

const GLANCE_PAGES = ['gear', 'skills', 'tree'];
const DOLL = ['Weapon1', 'Helm1', 'Amulet1', 'Offhand1', 'Ring1', 'BodyArmour1', 'Ring2', 'Gloves1', 'Belt1', 'Boots1'];

function glanceBuild(b, page) {
  const at = GLANCE_PAGES[page] || 'gear', tabs = el('div', 'qtabs');
  for (const p of GLANCE_PAGES) tabs.append(el('span', p === at ? 'on' : '', t('builds.tab_' + p)));
  return [el('p', 'qname', partName(b.name)), tabs, ...{ gear: glanceGear, skills: glanceSkills, tree: glanceTree }[at](b)];
}

function glanceGear(b) {
  if (!b.gear.length) return [el('p', 'qlater', t('builds.no_gear'))];
  const pieceName = (g) => { const k = 'builds.s_' + g.slot.toLowerCase(), s = t(k); return g.name || (s === k ? g.slot : s); };
  const doll = el('div', 'qdoll'), later = b.gear.filter((g) => b.level && g.span[0] > b.level && !/2$/.test(g.slot.replace(/^Ring2$/, ''))).sort((x, y) => x.span[0] - y.span[0]);
  const place = (id, all) => { // what holds now, else the next to come, else the last
    all.sort((x, y) => x.span[0] - y.span[0]);
    const now = all.filter((g) => glanceHolds(g, b.level)).pop(), g = now || all.find((x) => x.span[0] > b.level) || all[all.length - 1], box = glancePic(g && g.pic, 'q-' + id.toLowerCase() + (!g ? ' none' : now ? '' : ' later'));
    doll.append(box);
  };
  for (const id of DOLL) place(id, b.gear.filter((g) => g.slot === id));
  ['Flask1:0', 'Flask1:1', 'Charm1:0', 'Charm1:1', 'Charm1:2'].forEach((id, i) => place('small' + (i + 1), b.gear.filter((g) => g.slot + ':' + g.x === id)));
  const wrap = el('div', 'qgear'), side = el('div', 'qside');
  wrap.append(doll);
  const worn = b.gear.filter((g) => DOLL.includes(g.slot) && glanceHolds(g, b.level));
  if (later.length) side.append(el('h4', '', t('glance.next')));
  side.append(...glanceList('', (later.length ? later : worn).map((g) => {
    if (!later.length) return el('div', 'qnext one', pieceName(g));
    const row = el('div', 'qnext'); row.append(el('b', '', pieceName(g)), el('small', '', t('glance.from', { n: g.span[0] }))); return row;
  })));
  wrap.append(side);
  return [wrap];
}

function glanceSkills(b) {
  if (!b.skills.length) return [el('p', 'qlater', t('builds.no_skills'))];
  const level = b.level ? Math.min(b.level, Math.max(...b.skills.map((s) => s.span[1]))) : 0; // past the build's end: its last state
  const later = b.skills.filter((s) => b.level && s.span[0] > b.level).sort((x, y) => x.span[0] - y.span[0]);
  return [...glanceList('qskills', b.skills.filter((s) => glanceHolds(s, level)).map((s) => {
    const row = el('div', 'qskill'), say = el('div', '');
    say.append(el('b', '', s.name), el('small', '', (s.supports || []).filter((x) => glanceHolds(x, level)).map((x) => x.name).join(' · ')));
    row.append(glancePic(s.pic, 'gem'), say);
    return row;
  })), later.length ? el('p', 'qlater', t('glance.next') + ': ' + later.slice(0, 3).map((s) => s.name + ' ' + t('glance.from', { n: s.span[0] })).join(', ')) : ''];
}

// glanceList is a list that glanceFit may shorten, and the line that says how many more there are.
function glanceList(cls, rows) {
  const list = el('div', (cls + ' qlist').trim()), more = el('p', 'qlater qmore');
  list.append(...rows);
  list.all = rows.length;
  more.hidden = true;
  return [list, more];
}
// glanceFit: over the game nothing can be scrolled. What has no room is taken from the end of the list, and counted.
function glanceFit(box) {
  const list = box.querySelector('.qlist'), more = box.querySelector('.qmore');
  const side = box.querySelector('.qside');
  const tight = () => box.scrollHeight > box.clientHeight + 1 || side && side.scrollHeight > side.clientHeight + 1; // the gear's list ends where the inventory does
  while (list && list.children.length > 1 && tight()) {
    list.lastChild.remove();
    more.textContent = t('glance.more', { n: list.all - list.children.length });
    more.hidden = false;
  }
}

function glanceTree(b) {
  const lost = b.lost ? el('p', 'qlater', t('builds.lost', { n: b.lost })) : '';
  if (b.lost >= b.points.length) return [lost || el('p', 'qlater', t('builds.no_points'))];
  const tree = G.data.tree;
  if (!tree) { glanceNeedTree(b); return [el('div', 'qwait', '…')]; }
  const taken = new Set(b.points.filter((p) => glanceHolds(p, b.level)).map((p) => tree.at.get(p.id)).filter((i) => i !== undefined));
  const cv = el('canvas', 'qtree'), big = treeBig(tree, taken);
  const paint = () => { if (cv.clientWidth) paintTree(cv, tree, taken, fitTree(tree, taken, cv.clientWidth, cv.clientHeight, 700), -1, 9); };
  requestAnimationFrame(paint);
  treeSheet(tree, paint);
  return [cv, ...glanceList('qbig', big.map((n) => { const row = el('span', ''); row.append(treePic(tree, n, 26), el('b', '', n[4])); return row; })), lost];
}

// glanceNeedTree fetches the tree and the code that draws it: only for the one who looks at this page.
function glanceNeedTree(b) {
  if (G.busy.tree) return;
  G.busy.tree = true;
  const need = window.paintTree ? Promise.resolve() : new Promise((done, fail) => { const s = el('script'); s.src = 'buildtree.js'; s.onload = done; s.onerror = fail; document.head.append(s); });
  need.then(() => glanceAsk('builds/tree?asc=' + encodeURIComponent(b.asc || ''))).then((r) => r.json())
    .then((x) => { x.at = new Map(x.nodes.map((n, i) => [n[0], i])); G.data.tree = x; G.v++; }).catch(() => {}).then(() => { G.busy.tree = false; });
}

// ── Prices and the item ──

function glancePrices(d) {
  const table = el('div', 'qrates');
  for (const x of d.rows) { // what others are counted in stands in exalted orbs
    const worth = itemWorth({ ...d, ex: x.ex }, 1, langNow), c = x.change;
    const name = el('span', '');
    name.append(glancePic(x.pic, 'rate'), el('span', '', x.name));
    table.append(name, el('b', '', worth), el('small', ('kurs ' + (c > 0 ? 'up' : c < 0 ? 'down' : '')).trim(), c === undefined || c === null ? '–' : signedPct(c, langNow, true)));
  }
  return [table, el('p', 'qlater', t('glance.since'))];
}

function glanceItem(d) {
  const x = d.item, worth = x && x.ex > 0;
  if (!x || x.how === 'empty') return [el('p', 'qlater', look.keys && look.keys.item ? t('glance.no_item', { key: ovKey('item') }) : t('glance.no_key'))];
  const head = el('div', 'qitem'), say = el('div', ''), n = x.stack || 1;
  say.append(el('span', 'qiname', x.name + (n > 1 ? ' ×' + n : '')), worth ? el('b', 'qworth', itemWorth(x, n, langNow)) : el('span', 'qwhy', t('overlay.price.' + (/^(none|rare|hidden|offline)$/.test(x.how) ? x.how : 'none'))));
  if (x.pic) head.append(glancePic(x.pic, 'big'));
  head.append(say);
  if (worth && x.trend) {
    const way = el('div', ('kurs ' + trendCls(x.trend.change)).trim());
    way.append(trendLine(x.trend, 120, 36), el('b', '', t(x.trend.in === 'ex' ? 'trend.in_ex' : 'trend.days', { change: signedPct(x.trend.change, langNow, true), n: x.trend.points.length })));
    head.append(way);
  }
  return [head];
}

// glanceBox is what the open row folds out to.
function glanceBox(what, page) {
  const d = glanceOf(what), box = el('div', 'qfold');
  if (!d) box.append(el('div', 'qwait', '…'));
  else if (d.error) box.append(el('p', 'qlater', t(what === 'prices' ? 'glance.no_prices' : 'glance.error')));
  else if (what === 'build' && !d.name) box.append(el('p', 'qlater', t('glance.no_build')));
  else box.append(...{ build: () => glanceBuild(d, page), prices: () => glancePrices(d), item: () => glanceItem(d) }[what]().filter(Boolean));
  return box;
}

// drawGlance draws the card into the menu's box (overlay.js drawMenu). What is folded out stays the same element while
// only the choice moves: else its pictures and the tree were made again at every key, and it blinked.
function drawGlance(box, m) {
  const head = glanceOf('head') || {}, open = GLANCE_ROWS.includes(m.fold) ? m.fold : '';
  const item = ((open === 'item' && G.data.item) || head).item, div = ((open === 'prices' && G.data.prices) || head).div || head.div;
  const val = { build: head.level ? t('glance.level', { n: head.level }) : '', prices: div ? '1 Div = ' + worthNum(div, langNow) + ' Ex' : '',
    item: item && item.ex > 0 ? itemWorth(item, item.stack || 1, langNow) : '' };
  const place = JSON.stringify([open, m.page || 0]), is = JSON.stringify([place, langNow, G.n[open], !!G.data.tree, look.keys, innerWidth, innerHeight]);
  let fold = null;
  if (open && G.box && G.box.is === is) { fold = G.box; fold.classList.remove('new'); }
  else if (open) { fold = glanceBox(open, m.page || 0); fold.is = is; if (!G.box || G.box.place !== place) fold.classList.add('new'); fold.place = place; }
  G.box = fold;
  const rows = GLANCE_ROWS.map((r, i) => {
    const row = el('div', 'omr fold ad' + (i === m.row ? ' on' : '') + (r === open ? ' open' : ''));
    row.append(icon(GLANCE[r]), el('span', '', t('overlay.menu.' + r)), el('b', '', val[r]), icon('runter', 'chev'));
    return r === open ? [row, fold] : row;
  });
  const on = GLANCE_ROWS[m.row], help = open !== on ? 'keys_open' : on === 'build' ? 'keys_pages' : 'keys_shut';
  box.replaceChildren(el('div', 'omh', t('glance.title')), ...rows.flat(), el('div', 'omf', t('overlay.menu.' + help)));
  if (fold) glanceFit(fold); // also when it stayed the same: a row above may have grown by a line, with the rate that came
}
