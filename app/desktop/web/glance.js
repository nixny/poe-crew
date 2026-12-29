// The glance, a card of its own over the game (glance.go): the build's gear, skills and passive points, one at a time,
// and the item checked last. So the player never has to leave the game for a look. The app holds the keys and says
// which row is open and how often ← → were pressed in it.
'use strict';

const G = { data: {}, at: {}, busy: {}, pics: {}, wait: [], loads: 0, v: 0, n: {} }; // v goes up with everything new: only then the menu is drawn again
const GLANCE = { gear: 'schwerter', skills: 'edelstein', tree: 'verteilen', item: 'suche' }; // the rows, with their sign
const GLANCE_FOR = { head: 3e4, build: 3e4, item: 2000 }; // how long an answer stands while the menu is open, in ms
const glanceFrom = (row) => (row === 'item' ? 'item' : 'build'); // three rows show the build

const glanceAsk = (path) => fetch('/api/' + path, { headers: { 'X-PoeCrew-UI': SECRET } });

// glanceOf returns what is known ("build", "item", "head": what stands beside the rows), and asks the app for it.
function glanceOf(what) {
  if (!G.busy[what] && Date.now() - (G.at[what] || 0) > GLANCE_FOR[what]) {
    G.busy[what] = true;
    glanceAsk('glance?what=' + what).then((r) => r.json()).catch(() => ({ error: 'app.unreachable' })).then((d) => {
      G.at[what] = Date.now(); G.busy[what] = false;
      if (JSON.stringify(d) !== JSON.stringify(G.data[what])) { if (what === 'build') delete G.data.tree; G.data[what] = d; G.v++; G.n[what] = G.v; if (what === 'item') G.at.head = 0; }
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

// ── The build: one thing at a time, ← → turn to the next ──

const glanceHolds = (x, level) => !level || x.span[0] <= level && level <= x.span[1];

// glanceNow parts a list in what holds now and what comes later; what is over is left out. Past end, where the build
// stops, its last state holds.
function glanceNow(list, level, end) {
  const at = level && Math.min(level, end);
  return [list.filter((x) => glanceHolds(x, at)), level ? list.filter((x) => x.span[0] > at) : []];
}
const glanceEnd = (list) => Math.max(...list.map((x) => x.span[1]));
const glanceSoon = (x, y) => x.span[0] - y.span[0];
const glanceWhen = (x, level) => (x.span[0] > (level || 1) ? t('builds.from', { n: x.span[0] }) : '');

// glanceMod is a line of what a thing does, its numbers and kinds set off.
function glanceMod(line) {
  const row = el('div', 'qmod');
  row.append(...modParts(line).map(([text, cls, num]) => (cls ? el(num ? 'b' : 'span', cls, text) : text)));
  return row;
}

const GEAR = ['Weapon1', 'Offhand1', 'Weapon2', 'Offhand2', 'Helm1', 'BodyArmour1', 'Gloves1', 'Boots1', 'Belt1', 'Amulet1', 'Ring1', 'Ring2'];

// What is worn now, from the weapon down, then what the build puts on later.
function glanceGear(b) {
  const slots = new Map(GEAR.map((s) => [s + ':0', []]));
  for (const g of b.gear) { const id = g.slot + ':' + (g.x || 0); if (!slots.has(id)) slots.set(id, []); slots.get(id).push(g); }
  const now = [], later = [], end = glanceEnd(b.gear);
  for (const list of slots.values()) if (list.length) { const [n, l] = glanceNow(list.sort(glanceSoon), b.level, end); now.push(...n); later.push(...l); }
  const all = [...now, ...later.sort(glanceSoon)], is = (g) => JSON.stringify([g.name, g.text, g.span, g.pic]);
  // The same weapon in both hands is one thing to look at (nixny, 29.12.); two that differ stay two.
  const pair = (g, a, b) => all.find((x) => x !== g && g.slot.startsWith(a) && x.slot === g.slot.replace(a, b) && is(x) === is(g));
  return all.filter((g) => !pair(g, 'Offhand', 'Weapon')).map((g) => {
    const key = pair(g, 'Weapon', 'Offhand') ? 'glance.both' + g.slot.slice(-1) : 'builds.s_' + g.slot.toLowerCase(), s = t(key), slot = s === key ? g.slot : s;
    const lines = (g.text || '').split('\n').filter((l) => l.trim()).map((l) => l.replace(/^\s*(\d+[.)]|[-•*])\s+/, ''));
    return { pic: g.pic, w: g.w || 2, h: g.h || 2, what: g.name ? slot : '', name: g.name || slot, when: glanceWhen(g, b.level), uq: g.unique,
      rows: lines.map(glanceMod), none: 'builds.no_props' };
  });
}

function glanceSkills(b) {
  if (!b.skills.length) return [];
  const [now, later] = glanceNow(b.skills, b.level, glanceEnd(b.skills));
  return [...now, ...later.sort(glanceSoon)].map((s) => {
    const from = b.level ? Math.max(b.level, s.span[0]) : 0, all = s.supports || [], [n, l] = glanceNow(all, from, s.span[1]);
    return { pic: s.pic, w: 2, h: 2, gem: true, what: '', name: s.name, when: glanceWhen(s, b.level), text: s.text, none: 'builds.no_supports',
      rows: [...n, ...l.sort(glanceSoon)].map((x) => {
        const row = el('div', 'qsup'), when = glanceWhen(x, from);
        row.append(glancePic(x.pic, 'gem'), el('span', '', x.name));
        if (when) row.append(el('small', '', when));
        return row;
      }) };
  });
}

// The points with a name of their own, each lit up in the tree above.
function glancePoints(b, tree) {
  const had = new Set(), [now, later] = glanceNow(b.points, b.level, glanceEnd(b.points));
  return [...now, ...later.sort(glanceSoon)].filter((p) => {
    const n = tree.nodes[tree.at.get(p.id)];
    return n && (n[3] === 'n' || n[3] === 'k') && !had.has(p.id) && had.add(p.id);
  }).map((p) => {
    const at = tree.at.get(p.id), n = tree.nodes[at];
    return { at, sign: treePic(tree, n, 36), what: n[3] === 'k' ? t('glance.keystone') : '', name: n[4], when: glanceWhen(p, b.level), rows: (n[7] || '').split('\n').filter(Boolean).map(glanceMod) };
  });
}

// glanceTurn is what ← → go through: above, the pictures stand in a row that moves along, the chosen one large between
// its two neighbours; below, its text comes in from the side it was called from. All texts lie on top of each other, so
// the card is as high as the longest from the start and nothing jumps. show, if given, stands there instead of the pictures.
function glanceTurn(cards, show) {
  const box = el('div', 'qturn'), n = cards.length, texts = el('div', 'qcards'), calm = matchMedia('(prefers-reduced-motion: reduce)').matches;
  let pics = [], was = null;
  if (show) box.append(show.el);
  else {
    const stage = el('div', 'qstage');
    pics = cards.map((c) => {
      const p = glancePic(c.pic, c.gem ? 'gem' : ''), cell = Math.min(116 / c.h, 116 / c.w, 64);
      p.style.width = cell * c.w + 'px'; p.style.height = cell * c.h + 'px';
      return p;
    });
    stage.append(...pics);
    if (n > 1) stage.append(el('i', 'qgo l'), el('i', 'qgo r'));
    box.append(stage);
  }
  const all = cards.map((c, i) => {
    const card = el('div', 'qcard' + (c.uq ? ' uq' : '')), head = el('div', 'qhead'), say = el('div', ''), list = el('div', 'qlist'), more = el('p', 'qlater qmore');
    say.append(el('b', '', c.name), el('small', '', [c.what, c.when].filter(Boolean).join(' · ')));
    if (c.sign) head.append(c.sign);
    head.append(say, el('span', 'qnr', (i + 1) + ' / ' + n));
    list.append(...c.rows);
    list.all = c.rows.length;
    more.hidden = true;
    card.append(head, c.text ? el('p', 'qlater qsay', c.text) : '', c.rows.length || !c.none ? list : el('p', 'qlater', t(c.none)), more);
    return card;
  });
  texts.append(...all);
  box.append(texts);
  box.turn = (page) => {
    if (page === was) return;
    const i = ((page % n) + n) % n, old = was === null ? -1 : ((was % n) + n) % n, side = page > was ? 1 : -1;
    const time = { duration: 240, easing: 'cubic-bezier(.2,.7,.3,1)' }, moves = old >= 0 && old !== i && !calm;
    const place = (d) => ({ transform: 'translate(-50%,-50%) translateX(' + Math.max(-2, Math.min(2, d)) * 118 + 'px) scale(' + (d ? 0.55 : 1) + ')', opacity: d === 0 ? 1 : Math.abs(d) === 1 ? 0.4 : 0 });
    pics.forEach((p, k) => {
      const left = Math.floor((n - 1) / 2), d = ((k - i + left) % n + n) % n - left; // the short way round; of two the other stands on the right
      Object.assign(p.style, place(d));
      // Moved by hand, not by a CSS transition: the card is put into the page anew at every key, which stops those. All
      // come from the side that was called, also the one that goes round the back.
      if (moves && Math.abs(d) < 3) p.animate([place(d + Math.max(-2, Math.min(2, page - was))), place(d)], time);
    });
    all.forEach((c, k) => c.classList.toggle('on', k === i));
    if (moves) {
      all[old].animate([{ visibility: 'visible' }, { visibility: 'visible', transform: 'translateX(' + -60 * side + '%)', opacity: 0 }], time);
      all[i].animate([{ transform: 'translateX(' + 60 * side + '%)', opacity: 0 }, {}], time);
    }
    if (show) show.turn(cards[i]);
    was = page;
  };
  box.many = n > 1;
  return box;
}

// glanceFit: over the game nothing can be scrolled. What has no room is taken from the end of a list, and counted.
function glanceFit(box) {
  const texts = box.querySelector('.qcards');
  if (!texts || box.scrollHeight <= box.clientHeight + 1) return;
  const room = box.clientHeight - (box.scrollHeight - texts.offsetHeight);
  for (const card of texts.children) {
    const list = card.querySelector('.qlist'), more = card.querySelector('.qmore');
    while (list && list.children.length > 1 && card.offsetHeight > room) {
      list.lastChild.remove();
      more.textContent = t('glance.more', { n: list.all - list.children.length });
      more.hidden = false;
    }
  }
}

// glanceBuild returns what the row shows; what ← → turn has a turn(page).
function glanceBuild(b, row) {
  if (row !== 'tree') {
    const cards = row === 'gear' ? glanceGear(b) : glanceSkills(b);
    return cards.length ? glanceTurn(cards) : el('p', 'qlater', t('builds.no_' + row));
  }
  if (b.lost >= b.points.length) return el('p', 'qlater', b.lost ? t('builds.lost', { n: b.lost }) : t('builds.no_points'));
  const tree = G.data.tree;
  if (!tree) { glanceNeedTree(b); return el('div', 'qwait', '…'); }
  const cards = glancePoints(b, tree);
  const ids = (list) => new Set(list.map((p) => tree.at.get(p.id)).filter((i) => i !== undefined));
  const taken = ids(glanceNow(b.points, b.level, glanceEnd(b.points))[0]), all = ids(b.points), cv = el('canvas', 'qtree');
  let pick = -1;
  const paint = () => { if (cv.clientWidth) paintTree(cv, tree, taken, fitTree(tree, all, cv.clientWidth, cv.clientHeight, 700), -1, 9, null, pick); };
  treeSheet(tree, paint);
  requestAnimationFrame(paint);
  const box = el('div', '');
  box.append(cards.length ? glanceTurn(cards, { el: cv, turn: (c) => { pick = c.at; paint(); } }) : cv, b.lost ? el('p', 'qlater', t('builds.lost', { n: b.lost })) : '');
  return Object.assign(box, { turn: box.firstChild.turn, many: box.firstChild.many });
}

// glanceNeedTree fetches the tree and the code that draws it: only for the one who looks at this page.
function glanceNeedTree(b) {
  if (G.busy.tree) return;
  G.busy.tree = true;
  const need = window.paintTree ? Promise.resolve() : new Promise((done, fail) => { const s = el('script'); s.src = 'buildtree.js'; s.onload = done; s.onerror = fail; document.head.append(s); });
  need.then(() => glanceAsk('builds/tree?asc=' + encodeURIComponent(b.asc || ''))).then((r) => r.json())
    .then((x) => { x.at = new Map(x.nodes.map((n, i) => [n[0], i])); G.data.tree = x; G.v++; }).catch(() => {}).then(() => { G.busy.tree = false; });
}

// ── The item checked last ──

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
function glanceBox(row) {
  const d = glanceOf(glanceFrom(row)), box = el('div', 'qfold');
  if (!d) box.append(el('div', 'qwait', '…'));
  else if (d.error) box.append(el('p', 'qlater', t('glance.error')));
  else if (row === 'item') box.append(...glanceItem(d));
  else box.append(d.name ? glanceBuild(d, row) : el('p', 'qlater', t('glance.no_build')));
  return Object.assign(box, { turn: box.firstChild.turn, many: box.firstChild.many });
}

// drawGlance draws the card into the menu's box (overlay.js drawMenu). What is folded out stays the same element while
// only the choice moves or ← → turn it: else its pictures and the tree were made again at every key, and it blinked.
function drawGlance(box, m) {
  const head = glanceOf('head') || {}, build = glanceOf('build') || {}, open = GLANCE_ROWS.includes(m.fold) ? m.fold : '';
  const item = ((open === 'item' && G.data.item) || head).item, worth = item && item.ex > 0 ? itemWorth(item, item.stack || 1, langNow) : '';
  const is = JSON.stringify([open, langNow, G.n[glanceFrom(open)], !!G.data.tree, look.keys, innerWidth, innerHeight]);
  let fold = null;
  if (open && G.box && G.box.is === is) { fold = G.box; fold.classList.remove('new'); }
  else if (open) { fold = glanceBox(open); fold.is = is; fold.row = open; if (!G.box || G.box.row !== open) fold.classList.add('new'); }
  G.box = fold;
  const rows = GLANCE_ROWS.map((r, i) => {
    const row = el('div', 'omr fold ad' + (i === m.row ? ' on' : '') + (r === open ? ' open' : ''));
    row.append(icon(GLANCE[r]), el('span', '', t(r === 'item' ? 'overlay.menu.item' : 'builds.tab_' + r)), el('b', '', r === 'item' ? worth : ''), icon('runter', 'chev'));
    return r === open ? [row, fold] : row;
  });
  const title = el('div', 'omh qtop'), on = GLANCE_ROWS[m.row], help = open !== on ? 'keys_open' : fold.many ? 'keys_pages' : 'keys_shut';
  title.append(el('span', '', t('glance.title')), el('small', '', head.level ? t('glance.level', { n: head.level }) : ''));
  box.replaceChildren(title, el('p', 'qname', build.name ? partName(build.name) : '\u00a0'), ...rows.flat(), el('div', 'omf', t('overlay.menu.' + help)));
  if (!fold) return;
  if (fold.turn) fold.turn((m.page || [])[GLANCE_ROWS.indexOf(open)] || 0);
  glanceFit(fold); // also when it stayed the same: a row above may have grown by a line
}
