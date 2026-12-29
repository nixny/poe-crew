// What the overlay menu's first rows fold out to (glance.go): the build, prices, the item checked last. So the player
// never has to leave the game for a look. The app holds the keys and says which row is open and at which page.
'use strict';

const G = { data: {}, at: {}, busy: {}, pics: {}, v: 0 }; // v goes up with everything new: only then the menu is drawn again
const GLANCE = { build: 'verteilen', prices: 'muenzen', item: 'suche', settings: 'zahnrad' }; // the rows that fold, with their sign
const GLANCE_FOR = { head: 3e4, build: 3e4, prices: 6e4, item: 2000 }; // how long an answer stands while the menu is open, in ms

const glanceAsk = (path) => fetch('/api/' + path, { headers: { 'X-PoeCrew-UI': SECRET } });

// glanceOf returns what is known for a row ("head": what stands on the closed rows), and asks the app for it.
function glanceOf(what) {
  if (!what || what === 'settings') return null;
  if (!G.busy[what] && Date.now() - (G.at[what] || 0) > GLANCE_FOR[what]) {
    G.busy[what] = true;
    glanceAsk('glance?what=' + what).then((r) => r.json()).catch(() => ({ error: 'app.unreachable' })).then((d) => {
      G.at[what] = Date.now(); G.busy[what] = false;
      if (JSON.stringify(d) !== JSON.stringify(G.data[what])) { if (what === 'build') delete G.data.tree; G.data[what] = d; G.v++; }
    });
  }
  return G.data[what] || null;
}
function glanceOver() { G.data = {}; G.at = {}; } // the menu is closed: the next time it shows what is so then

function glancePic(pic, cls) {
  const box = el('span', 'qpic ' + (cls || ''));
  if (!pic) return box;
  G.pics[pic] = G.pics[pic] || glanceAsk('art?p=' + encodeURIComponent(pic)).then((r) => (r.ok ? r.blob() : null)).then((b) => (b ? URL.createObjectURL(b) : '')).catch(() => '');
  G.pics[pic].then((url) => { if (!url) { delete G.pics[pic]; return; } const img = el('img', ''); img.alt = ''; img.src = url; box.append(img); });
  return box;
}

const glanceHolds = (x, level) => !level || x.span[0] <= level && level <= x.span[1];

// ── The build: three pages ──

const GLANCE_PAGES = ['gear', 'skills', 'tree'];
const DOLL = ['Weapon1', 'Helm1', 'Amulet1', 'Offhand1', 'Ring1', 'BodyArmour1', 'Ring2', 'Gloves1', 'Belt1', 'Boots1'];

function glanceBuild(b, page) {
  const at = GLANCE_PAGES[page] || 'gear', tabs = el('div', 'qtabs');
  for (const p of GLANCE_PAGES) tabs.append(el('span', p === at ? 'on' : '', t('builds.tab_' + p)));
  return [el('p', 'qname', b.name), tabs, ...{ gear: glanceGear, skills: glanceSkills, tree: glanceTree }[at](b)];
}

function glanceGear(b) {
  const doll = el('div', 'qdoll'), later = b.gear.filter((g) => b.level && g.span[0] > b.level && !/2$/.test(g.slot.replace(/^Ring2$/, ''))).sort((x, y) => x.span[0] - y.span[0]);
  const place = (id, all) => {
    const now = all.filter((g) => glanceHolds(g, b.level)).pop(), g = now || all[0], box = glancePic(g && g.pic, 'q-' + id.toLowerCase() + (!g ? ' none' : now ? '' : ' later'));
    doll.append(box);
  };
  for (const id of DOLL) place(id, b.gear.filter((g) => g.slot === id));
  const small = b.gear.filter((g) => /^(Flask|Charm)/.test(g.slot));
  for (let i = 0; i < 5; i++) place('small' + (i + 1), small[i] ? [small[i]] : []);
  const wrap = el('div', 'qgear'), side = el('div', 'qside');
  wrap.append(doll);
  if (later.length) {
    side.append(el('h4', '', t('glance.next')));
    for (const g of later.slice(0, 4)) { const row = el('div', 'qnext'); row.append(el('b', '', g.name), el('small', '', t('glance.from', { n: g.span[0] }))); side.append(row); }
  } else {
    side.append(el('h4', '', t('glance.wear')));
    for (const g of b.gear.filter((g) => DOLL.includes(g.slot) && glanceHolds(g, b.level)).slice(0, 7)) side.append(el('div', 'qnext one', g.name));
  }
  wrap.append(side);
  return [wrap];
}

function glanceSkills(b) {
  const list = el('div', 'qskills'), later = b.skills.filter((s) => b.level && s.span[0] > b.level).sort((x, y) => x.span[0] - y.span[0]);
  for (const s of b.skills.filter((s) => glanceHolds(s, b.level)).slice(0, 7)) {
    const row = el('div', 'qskill'), say = el('div', '');
    say.append(el('b', '', s.name), el('small', '', (s.supports || []).filter((x) => glanceHolds(x, b.level)).map((x) => x.name).join(' · ')));
    row.append(glancePic(s.pic, 'gem'), say);
    list.append(row);
  }
  return [list, later.length ? el('p', 'qlater', t('glance.next') + ': ' + later.slice(0, 3).map((s) => s.name + ' ' + t('glance.from', { n: s.span[0] })).join(', ')) : ''];
}

function glanceTree(b) {
  const tree = G.data.tree;
  if (!tree) { glanceNeedTree(b); return [el('div', 'qwait', '…')]; }
  const taken = new Set(b.points.filter((p) => glanceHolds(p, b.level)).map((p) => tree.at.get(p.id)).filter((i) => i !== undefined));
  const cv = el('canvas', 'qtree'), big = treeBig(tree, taken), list = el('div', 'qbig');
  const paint = () => { if (cv.clientWidth) paintTree(cv, tree, taken, fitTree(tree, taken, cv.clientWidth, cv.clientHeight, 700), -1, 9); };
  requestAnimationFrame(paint);
  treeSheet(tree, paint);
  for (const n of big.slice(0, 12)) { const row = el('span', ''); row.append(treePic(tree, n, 26), el('b', '', n[4])); list.append(row); }
  return [cv, list, big.length > 12 ? el('p', 'qlater', t('glance.more', { n: big.length - 12 })) : ''];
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
    const worth = /\/(CurrencyModValues|CurrencyRerollRare)$/.test(x.id) ? worthNum(x.ex, langNow) + ' Ex' : worthOf(x.ex, d, langNow), c = x.change;
    table.append(el('span', '', x.name), el('b', '', worth), el('small', ('kurs ' + (c > 0 ? 'up' : c < 0 ? 'down' : '')).trim(), c === undefined || c === null ? '–' : signedPct(c, langNow, true)));
  }
  return [table, el('p', 'qlater', t('glance.since'))];
}

function glanceItem(d) {
  const x = d.item, worth = x && x.ex > 0;
  if (!x || x.how === 'empty') return [el('p', 'qlater', look.keys && look.keys.item ? t('glance.no_item', { key: ovKey('item') }) : t('glance.no_key'))];
  const head = el('div', 'qitem'), say = el('div', ''), n = x.stack || 1;
  say.append(el('span', 'qiname', x.name + (n > 1 ? ' ×' + n : '')), worth ? el('b', 'qworth', worthOf(x.ex * n, x, langNow)) : el('span', 'qwhy', t('overlay.price.' + (/^(none|rare|hidden|offline)$/.test(x.how) ? x.how : 'none'))));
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
