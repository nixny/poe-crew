// A build drawn (the window "Builds", tools.js): the gear as in the game's inventory, the passive tree, the skills with
// their supports. A level chosen above dims what does not hold yet or any more.
'use strict';

const V = { tab: 'gear', level: 0, set: 1, slot: '', file: '', trees: {}, parts: {}, pics: {}, eye: null, over: -1 };
// Where each slot stands in the grid (build.css); several of one kind are told apart by their number.
const DOLL = ['Weapon', 'Offhand', 'Helm1', 'Amulet1', 'Ring1', 'Ring2', 'BodyArmour1', 'Gloves1', 'Boots1', 'Belt1', 'Flask1:0', 'Flask1:1', 'Charm1:0', 'Charm1:1', 'Charm1:2'];

const holds = (x) => x.span[0] <= V.level && V.level <= x.span[1];
function spanText(x) {
  const [a, b] = x.span;
  return a <= 1 && b >= 100 ? '' : b >= 100 ? t('builds.from', { n: a }) : a <= 1 ? t('builds.until', { n: b }) : a === b ? t('builds.levels', { levels: a }) : t('builds.between', { a, b });
}
const slotName = (id) => { const k = 'builds.s_' + id.split(':')[0].toLowerCase(); return S.fallback[k] ? t(k) : id.split(':')[0]; };

// art is one of the game's pictures. Without it (no connection) the place stays as it is: every picture has its name beside it.
function art(pic, cls) {
  const img = h('img', { class: cls, alt: '', draggable: 'false' });
  if (!pic) return img;
  if (V.pics[pic] === undefined) {
    V.pics[pic] = fetch('/api/art?p=' + encodeURIComponent(pic), { headers: { 'X-PoeCrew-UI': SECRET } })
      .then((r) => (r.ok ? r.blob() : null)).then((b) => (b ? URL.createObjectURL(b) : null)).catch(() => null)
      .then((url) => { if (!url) delete V.pics[pic]; return url; }); // asked again the next time
  }
  V.pics[pic].then((url) => { if (url) img.src = url; });
  return img;
}

// ── The gear ──

// modLine sets off what a line of an item is about, as the game does: its numbers, and the kind of damage, resistance
// or resource in a colour of its own (build.css). The authors write English, some German.
const MODS = [['fire', /\b(fire|feuer)/i], ['cold', /\b(cold|kälte)/i], ['light', /\b(lightning|blitz)/i], ['chaos', /\bchaos/i], ['phys', /\b(physical|physisch|bleed|blut)/i],
  ['es', /\b(energy shield|energieschild)/i], ['mana', /\bmana/i], ['life', /\b(life|leben)/i]];
const MOD_WORDS = /([+\-−]?\d[\d.,]*\d%?|[+\-−]?\d%?)|\b(energy shield|energieschild\S*|(?:fire|cold|lightning|chaos|physical|life|mana|feuer|kälte|blitz|leben|physisch)[a-zäöüß]*(?: (?:damage|resistances?|regeneration|recovery|schaden[a-zäöüß]*))?)/gi;
function modLine(line) {
  const kinds = MODS.filter(([, re]) => re.test(line)).map(([k]) => k), out = [];
  let at = 0;
  for (const m of line.matchAll(MOD_WORDS)) {
    const kind = m[1] ? (kinds.length === 1 ? kinds[0] : '') : (MODS.find(([, re]) => re.test(m[0])) || [''])[0]; // two kinds in a line: a number alone does not say which
    if (m.index > at) out.push(line.slice(at, m.index));
    out.push(h(m[1] ? 'b' : 'span', { class: [m[1] && 'm-num', kind && 'm-' + kind].filter(Boolean).join(' ') }, m[0]));
    at = m.index + m[0].length;
  }
  if (at < line.length) out.push(line.slice(at));
  return out;
}

// inSlot is what a build plans for a slot, in the order of the levels.
const inSlot = (b, id) => b.gear.filter((g) => {
  const [slot, x] = id.split(':');
  return g.slot === (slot === 'Weapon' || slot === 'Offhand' ? slot + V.set : slot) && (x === undefined || g.x === +x);
}).sort((x, y) => x.span[0] - y.span[0]);
// The one that holds now, else the next to come, else the last.
const nowOf = (list) => list.filter(holds).pop() || list.find((g) => g.span[0] > V.level) || list[list.length - 1];

function gearView(b) {
  if (!b.gear.length) return h('p', {}, t('builds.no_gear'));
  const known = new Set(DOLL.flatMap((id) => (id === 'Weapon' || id === 'Offhand' ? [id + 1, id + 2] : [id])));
  const others = [...new Set(b.gear.map((g) => (known.has(g.slot) || known.has(g.slot + ':' + g.x) ? '' : g.slot + ':' + g.x)).filter(Boolean))];
  if (!V.slot || !inSlot(b, V.slot).length) V.slot = [...DOLL, ...others].find((id) => inSlot(b, id).length) || '';
  const chosen = slotName(V.slot === 'Weapon' || V.slot === 'Offhand' ? V.slot + V.set : V.slot);
  const place = (id) => {
    const list = inSlot(b, id), g = nowOf(list), what = slotName(id === 'Weapon' || id === 'Offhand' ? id + V.set : id);
    return h('button', { type: 'button', 'data-k': 'slot ' + id, class: ['b-slot', 'b-' + id.toLowerCase().replace(':', '-'), !g && 'none', g && !holds(g) && 'later', g && g.unique && 'uq', id === V.slot && 'on'].filter(Boolean).join(' '),
      disabled: !g, 'aria-pressed': String(id === V.slot), 'aria-label': what + ': ' + (g ? [g.name, spanText(g)].filter(Boolean).join(', ') : t('builds.free')),
      onclick: () => { V.slot = id; drawBuilds(); } }, g && g.pic ? art(g.pic, 'b-pic') : h('span', {}, what), g && !holds(g) && g.span[0] > V.level ? h('em', {}, g.span[0]) : '');
  };
  const sets = b.gear.some((g) => /^(Weapon|Offhand)2$/.test(g.slot));
  // As in the game: I and II beside the weapon, in the free place above the left ring.
  const swap = sets ? h('div', { class: 'b-set', role: 'group', 'aria-label': t('builds.sets') }, [1, 2].map((n) => h('button', { type: 'button', 'data-k': 'set ' + n, title: t('builds.set', { n }), 'aria-label': t('builds.set', { n }), 'aria-pressed': String(V.set === n), onclick: () => { V.set = n; drawBuilds(); } }, n === 1 ? 'I' : 'II'))) : '';
  return [h('div', { class: 'b-gear' },
      h('div', {}, h('div', { class: 'b-doll' }, DOLL.map(place), swap), others.length ? [h('h3', { class: 'tsub' }, t('builds.other_gear')), h('div', { class: 'b-more' }, others.map(place))] : ''),
      h('div', { class: 'b-info' }, inSlot(b, V.slot).map((g) => h('div', { class: holds(g) ? null : 'later' },
        h('p', { class: 'hlp' }, [chosen, spanText(g)].filter(Boolean).join(' · ')),
        h('h3', { class: g.unique ? 'uq' : null }, g.name || chosen),
        g.text ? h('ul', {}, g.text.split('\n').filter((l) => l.trim()).map((l) => h('li', {}, modLine(l.replace(/^\s*(\d+[.)]|[-•*])\s+/, ''))))) : ''))))];
}

// ── The skills ──

function skillView(b) {
  if (!b.skills.length) return h('p', {}, t('builds.no_skills'));
  const words = (g) => [h('b', {}, g.name), spanText(g) ? h('small', {}, spanText(g)) : '', g.text ? h('small', {}, g.text) : ''];
  return h('ul', { class: 'b-skills' }, b.skills.map((s) => h('li', { class: holds(s) ? null : 'later' },
    h('div', { class: 'b-skill' }, art(s.pic, 'b-gem'), h('span', {}, words(s))),
    s.supports ? h('ul', {}, s.supports.map((g) => h('li', { class: holds(g) ? null : 'later' }, art(g.pic, 'b-gem small'), h('span', {}, words(g))))) : h('p', { class: 'hlp' }, t('builds.no_supports')))));
}

// ── The passive tree ──

const treeKey = (b) => S.lang + ' ' + (b.asc || ''); // the names in it are in the page's language
const treeOf = (b) => V.trees[treeKey(b)];

async function loadTree(b) {
  const id = treeKey(b);
  if (V.trees[id]) return;
  const d = await api('GET', '/api/builds/tree?asc=' + encodeURIComponent(b.asc || ''));
  if (d.error) return msg(t('err.' + d.error), true);
  d.at = new Map(d.nodes.map((n, i) => [n[0], i]));
  V.trees[id] = d;
  if (B.one === b) drawBuilds();
}

// pointKey tells points apart by their weapon set too: one that moves to the other set is a new one.
const pointKey = (p) => p.id + ' ' + (p.set || 0);

// loadPart reads the points of another part of the build, without opening it.
async function loadPart(b, file) {
  const parts = V.parts;
  parts[file] = null; // on its way
  const d = await api('GET', '/api/builds/one?peek=1&file=' + encodeURIComponent(file));
  if (d.error) return;
  parts[file] = new Set(d.points.map(pointKey));
  if (B.one && B.one.file === b.file) drawBuilds(); // it may have been read again meanwhile
}

function treeView(b) {
  if (!b.points.length) return h('p', {}, t('builds.no_points'));
  const tree = treeOf(b);
  if (!tree) { loadTree(b); return h('p', {}, '…'); }
  const now = b.points.filter(holds), taken = new Set(now.map((p) => tree.at.get(p.id)).filter((i) => i !== undefined)), notes = new Map(b.points.map((p) => [p.id, p]));
  // What this part adds to the one before it: the points to take next, and those to take back.
  const last = partBefore(b), old = last && V.parts[last.file];
  if (last && old === undefined) loadPart(b, last.file);
  const node = (key) => tree.at.get(key.split(' ')[0]), all = new Set(b.points.map(pointKey)); // a point for a later level is not taken back
  const fresh = new Set(old ? now.map(pointKey).filter((k) => !old.has(k)).map(node).filter((i) => i !== undefined) : []);
  const gone = old ? [...old].filter((k) => !all.has(k) && node(k) !== undefined) : [];
  const cv = h('canvas', { class: 'b-tree', role: 'img', 'aria-label': t('builds.tree_label', { n: now.length }) }), tip = h('div', { class: 'b-tip', hidden: true });
  const paint = () => {
    if (!cv.clientWidth) return;
    if (!V.eye || V.eye.file !== V.file) { // the strip with the buttons stays free
      const e = fitTree(tree, taken, cv.clientWidth, cv.clientHeight - 56);
      V.eye = { ...e, y: e.y - 28 / e.z, file: V.file };
    }
    paintTree(cv, tree, taken, V.eye, V.over, 9, fresh);
  };
  treeSheet(tree, () => { if (cv.isConnected) paint(); });
  const zoom = (f, px, py) => { // the point under the mouse stays where it is
    const e = V.eye, z = Math.min(0.6, Math.max(0.012, e.z * f)), dx = (px === undefined ? 0 : px - cv.clientWidth / 2), dy = (py === undefined ? 0 : py - cv.clientHeight / 2);
    e.x += dx / e.z - dx / z; e.y += dy / e.z - dy / z; e.z = z;
    paint();
  };
  const spot = (ev) => { const r = cv.getBoundingClientRect(); return [ev.clientX - r.left, ev.clientY - r.top]; };
  const look = (px, py) => {
    const e = V.eye, x = e.x + (px - cv.clientWidth / 2) / e.z, y = e.y + (py - cv.clientHeight / 2) / e.z;
    let best = -1, near = Math.max(60, 9 / e.z);
    tree.nodes.forEach((n, i) => { const d = Math.hypot(n[1] - x, n[2] - y); if (d < near) { near = d; best = i; } });
    if (best !== V.over) { V.over = best; paint(); }
    tip.hidden = best < 0;
    cv.classList.toggle('hit', best >= 0);
    if (best < 0) return;
    const n = tree.nodes[best], p = notes.get(n[0]);
    tip.replaceChildren(h('b', {}, n[4]), ...[fresh.has(best) ? t('builds.new_point', { part: last.name }) : '', n[7], p && p.set ? t('builds.set', { n: p.set }) : '', p ? spanText(p) : '', p && p.text].filter(Boolean).map((s) => h('small', {}, s)));
    tip.style.left = Math.min(px + 14, cv.clientWidth - tip.offsetWidth - 8) + 'px';
    tip.style.top = Math.min(py + 14, cv.clientHeight - tip.offsetHeight - 8) + 'px';
  };
  const show = (n) => { V.eye = { ...V.eye, x: n[1], y: n[2], z: Math.max(V.eye.z, 0.16) }; V.over = tree.at.get(n[0]); paint(); };
  let drag = null, from = null;
  cv.onpointerdown = (e) => { drag = from = [e.clientX, e.clientY]; cv.setPointerCapture(e.pointerId); };
  cv.onpointercancel = () => { drag = from = null; };
  cv.onpointerup = (e) => { // a click on a point brings it closer, a drag moves the tree
    const still = from && Math.hypot(e.clientX - from[0], e.clientY - from[1]) < 4;
    drag = from = null;
    if (still && V.over >= 0) { tip.hidden = true; show(tree.nodes[V.over]); }
  };
  cv.onpointermove = (e) => {
    if (!drag) return look(...spot(e));
    V.eye.x -= (e.clientX - drag[0]) / V.eye.z; V.eye.y -= (e.clientY - drag[1]) / V.eye.z;
    drag = [e.clientX, e.clientY]; tip.hidden = true;
    paint();
  };
  cv.onpointerleave = () => { tip.hidden = true; if (V.over >= 0) { V.over = -1; paint(); } };
  cv.addEventListener('wheel', (e) => { e.preventDefault(); zoom(Math.exp(-Math.max(-60, Math.min(60, e.deltaY)) * 0.004), ...spot(e)); }, { passive: false });
  if (V.watch) V.watch.disconnect();
  V.watch = new ResizeObserver(paint); // also the first time: only then is its size known
  V.watch.observe(cv);
  const big = treeBig(tree, taken);
  const btn = (label, sign, go) => h('button', { type: 'button', class: 'btn ter', 'aria-label': label, title: label, onclick: go }, sign);
  return [b.lost ? h('p', { class: 'hlp warnt' }, ic('warn', 's'), t('builds.lost', { n: b.lost })) : '',
    fresh.size || gone.length ? h('p', { class: 'b-neu' }, h('i', { 'aria-hidden': 'true' }), t(gone.length ? 'builds.new_gone' : 'builds.new_points', { n: fresh.size, gone: gone.length, part: last.name })) : '',
    h('div', { class: 'b-treebox' }, cv, tip, h('div', { class: 'b-zoom' }, btn(t('builds.zoom_in'), '+', () => zoom(1.4)), btn(t('builds.zoom_out'), '−', () => zoom(1 / 1.4)),
    btn(t('builds.fit'), t('builds.fit'), () => { V.eye = null; paint(); }))),
  big.length ? [h('h3', { class: 'tsub' }, t('builds.big_points')), h('div', { class: 'b-big' }, big.map((n) => h('button', { type: 'button', class: 'b-node' + (fresh.has(tree.at.get(n[0])) ? ' neu' : ''), 'data-k': 'node ' + n[0],
    onclick: () => { show(n); cv.scrollIntoView({ block: 'nearest' }); } },
    treePic(tree, n, 40), h('span', {}, h('b', {}, n[4]), fresh.has(tree.at.get(n[0])) ? h('small', { class: 'b-seit' }, t('builds.new_point', { part: last.name })) : '', n[7] ? h('small', {}, n[7]) : ''))))] : ''];
}

// ── The whole ──

function buildView(b) {
  if (V.file !== b.file) { // another build: from its beginning
    Object.assign(V, { file: b.file, slot: '', set: 1, over: -1 });
    if (!V.level) V.level = b.level > 1 ? b.level : 100;
  }
  const notes = [...new Set(b.points.map((p) => p.text).filter(Boolean))];
  const tabs = [['gear', 'builds.tab_gear', gearView], ['skills', 'builds.tab_skills', skillView], ['tree', 'builds.tab_tree', treeView], ...(notes.length || b.description ? [['notes', 'builds.notes', () => [b.description ? h('p', { class: 'b-text' }, b.description) : '', notes.length ? h('ul', { class: 'gems' }, notes.map((n) => h('li', {}, n))) : '']]] : [])];
  const tab = tabs.find((x) => x[0] === V.tab) || tabs[0], says = h('b', {}, t('builds.at_level', { n: V.level }));
  // The level only where it says something: most builds give none for their points.
  const steps = ({ gear: b.gear, skills: [...b.skills, ...b.skills.flatMap((s) => s.supports || [])], tree: b.points }[tab[0]] || []).some((x) => x.span[0] > 1 || x.span[1] < 100);
  const hasOwn = b.level > 1, mine = h('button', { type: 'button', class: 'lnk', hidden: !hasOwn || b.level === V.level, onclick: () => { V.level = b.level; drawBuilds(); } }, t('builds.my_level'));
  const range = h('input', { type: 'range', min: 1, max: 100, 'data-k': 'level', 'aria-label': t('builds.at_level', { n: V.level }), value: V.level });
  range.style.setProperty('--p', (V.level - 1) / 99 * 100 + '%');
  range.oninput = () => { V.level = +range.value; range.style.setProperty('--p', (V.level - 1) / 99 * 100 + '%'); says.textContent = t('builds.at_level', { n: V.level }); range.setAttribute('aria-label', says.textContent); mine.hidden = !hasOwn || b.level === V.level; body.replaceChildren(...[tab[2](b)].flat(Infinity).filter(Boolean)); };
  const body = h('div', { class: 'b-body' }, tab[2](b));
  return h('section', { class: 'card b-view' },
    h('div', { class: 'b-head' }, h('div', { class: 'b-title' }, h('h3', {}, partName(b.name)), h('p', { class: 'hlp' }, [b.ascendancy, b.author && t('builds.by', { name: b.author }), t('builds.n_passives', { n: b.points.length })].filter(Boolean).join(' · '))),
      b.link ? h('a', { class: 'lnk', href: b.link, target: '_blank', rel: 'noopener noreferrer' }, t('builds.link')) : '', h('button', { class: 'btn ' + (B.add ? 'ter' : 'pri'), onclick: copyCode }, ic('kopie', 's'), t('builds.copy'))),
    h('div', { class: 'seg', role: 'group', 'aria-label': b.name }, tabs.map(([id, name]) => h('button', { type: 'button', class: tab[0] === id ? 'on' : null, 'aria-pressed': String(tab[0] === id), onclick: () => { V.tab = id; drawBuilds(); } }, t(name)))),
    steps ? h('div', { class: 'b-level' }, says, range, mine) : '',
    body, tab[0] === 'gear' || tab[0] === 'skills' ? h('p', { class: 'hlp' }, t('builds.pics')) : '');
}
