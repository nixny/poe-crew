// A build drawn (the window "Builds", tools.js): the gear as in the game's inventory, the passive tree, the skills with
// their supports. A level chosen above dims what does not hold yet or any more.
'use strict';

const V = { tab: 'gear', level: 0, own: 0, set: 1, slot: '', file: '', trees: {}, parts: {}, pics: {}, eye: null, over: -1, pick: '' }; // pick: the point of the tree the player chose
// Where each slot stands in the grid (build.css); several of one kind are told apart by their number.
const DOLL = ['Weapon', 'Offhand', 'Helm1', 'Amulet1', 'Ring1', 'Ring2', 'BodyArmour1', 'Gloves1', 'Boots1', 'Belt1', 'Flask1:0', 'Flask1:1', 'Charm1:0', 'Charm1:1', 'Charm1:2'];

const holds = (x) => x.span[0] <= V.level && V.level <= x.span[1];
function spanText(x) {
  const [a, b] = x.span;
  return a <= 1 && b >= 100 ? '' : b >= 100 ? t('builds.from', { n: a }) : a <= 1 ? t('builds.until', { n: b }) : a === b ? t('builds.levels', { levels: a }) : t('builds.between', { a, b });
}
const slotName = (id) => { const k = 'builds.s_' + id.split(':')[0].toLowerCase(); return S.fallback[k] ? t(k) : id.split(':')[0]; };

// artTurn asks for two pictures at a time, the latest first: a browser has six lines to the app, and on a slow one to the
// pictures all would wait, the next click on a build with them.
const A = { wait: [], loads: 0 };
function artTurn(ask) {
  const url = new Promise((done) => A.wait.push(() => ask().then(done)));
  artNext();
  return url;
}
function artNext() {
  if (A.loads >= 2 || !A.wait.length) return;
  A.loads++;
  A.wait.pop()().then(() => { A.loads--; artNext(); });
}

// art is one of the game's pictures. Without it (no connection) the place stays as it is: every picture has its name beside it.
function art(pic, cls) {
  const img = h('img', { class: cls, alt: '', draggable: 'false' });
  if (!pic) return img;
  if (V.pics[pic] === undefined) {
    V.pics[pic] = artTurn(() => fetch('/api/art?p=' + encodeURIComponent(pic), { headers: { 'X-PoeCrew-UI': SECRET } })
      .then((r) => (r.ok ? r.blob() : null)).then((b) => (b ? URL.createObjectURL(b) : null)).catch(() => null))
      .then((url) => { if (!url) delete V.pics[pic]; return url; }); // asked again the next time
  }
  V.pics[pic].then((url) => { if (url) img.src = url; });
  return img;
}

// ── The gear ──

// inSlot is what a build plans for a slot, in the order of the levels.
const inSlot = (b, id) => b.gear.filter((g) => {
  const [slot, x] = id.split(':');
  return g.slot === (slot === 'Weapon' || slot === 'Offhand' ? slot + V.set : slot) && (x === undefined || g.x === +x);
}).sort((x, y) => x.span[0] - y.span[0]);
const hasSet = (b, n) => b.gear.some((g) => g.slot === 'Weapon' + n || g.slot === 'Offhand' + n);
// The one that holds now, else the next to come, else the last.
const nowOf = (list) => list.filter(holds).pop() || list.find((g) => g.span[0] > V.level) || list[list.length - 1];

// newest: what came last stays marked until something newer comes, so the player always sees what the last step brought.
// It gives the test for one of them and the line that names them all.
function newest(list, name) {
  const have = list.filter(holds), last = Math.max(1, ...have.map((g) => g.span[0])), isNew = (g) => last > 1 && holds(g) && g.span[0] === last;
  const names = [...new Set(have.filter(isNew).map(name))];
  return [isNew, names.length ? h('p', { class: 'b-neu' }, h('i', { 'aria-hidden': 'true' }), h('span', {}, t('builds.new_names', { n: last, names: names.join(', ') }))) : ''];
}

const newText = (g) => (g.span[1] >= 100 ? t('builds.new_from', { n: g.span[0] }) : t('builds.new_span', { span: spanText(g) }));

function gearView(b) {
  if (!b.gear.length) return h('p', {}, t('builds.no_gear'));
  const sets = hasSet(b, 2);
  if (!sets) V.set = 1; // the file may have been read again without it
  const [isNew, news] = newest(b.gear, (g) => g.name || slotName(g.slot));
  const known = new Set(DOLL.flatMap((id) => (id === 'Weapon' || id === 'Offhand' ? [id + 1, id + 2] : [id])));
  const others = [...new Set(b.gear.map((g) => (known.has(g.slot) || known.has(g.slot + ':' + g.x) ? '' : g.slot + ':' + g.x)).filter(Boolean))];
  if (!V.slot || !inSlot(b, V.slot).length) V.slot = [...DOLL, ...others].find((id) => inSlot(b, id).length) || '';
  const chosen = slotName(V.slot === 'Weapon' || V.slot === 'Offhand' ? V.slot + V.set : V.slot);
  const place = (id) => {
    const list = inSlot(b, id), g = nowOf(list), what = slotName(id === 'Weapon' || id === 'Offhand' ? id + V.set : id);
    return h('button', { type: 'button', 'data-k': 'slot ' + id, class: ['b-slot', 'b-' + id.toLowerCase().replace(':', '-'), !g && 'none', g && !holds(g) && 'later', g && g.unique && 'uq', g && isNew(g) && 'neu', id === V.slot && 'on'].filter(Boolean).join(' '),
      disabled: !g, 'aria-pressed': String(id === V.slot), 'aria-label': what + ': ' + (g ? [g.name, isNew(g) ? newText(g) : spanText(g)].filter(Boolean).join(', ') : t('builds.free')),
      onclick: () => { V.slot = id; drawBuilds(); } }, h('span', {}, what), g && g.pic ? art(g.pic, 'b-pic') : '', g && !holds(g) && g.span[0] > V.level ? h('em', {}, t('builds.from_n', { n: g.span[0] })) : g && isNew(g) ? h('em', { class: 'b-seit' }, t('builds.new_short')) : '');
  };
  const fromSet = (n) => ['Weapon', 'Offhand'].map((k) => nowOf(b.gear.filter((g) => g.slot === k + n).sort((x, y) => x.span[0] - y.span[0]))).filter(Boolean);
  // Both weapon sets stand above the weapons, each with the pictures of its own: what the other one holds is seen without choosing it.
  const swap = sets ? h('div', { class: 'b-sets', role: 'group', 'aria-label': t('builds.sets') }, [1, 2].map((n) => h('button', { type: 'button', 'data-k': 'set ' + n, class: fromSet(n).some(isNew) ? 'neu' : null, 'aria-pressed': String(V.set === n), onclick: () => { V.set = n; drawBuilds(); } },
    h('b', {}, t('builds.set', { n }), fromSet(n).some(isNew) ? h('small', { class: 'b-seit' }, t('builds.new_short')) : ''), h('span', {}, fromSet(n).filter((g) => g.pic).map((g) => art(g.pic)))))) : '';
  // Several for the same level are a choice: all of them are shown whole. The others are for other levels.
  const list = inSlot(b, V.slot), now = nowOf(list), same = list.filter((g) => g.span[0] === now.span[0] && holds(g) === holds(now)), rest = list.filter((g) => !same.includes(g));
  return [news, h('div', { class: 'b-gear' },
    h('div', { class: 'b-inv' }, swap, h('div', { class: 'b-doll' }, DOLL.map(place)), others.length ? [h('h3', { class: 'tsub' }, t('builds.other_gear')), h('div', { class: 'b-more' }, others.map(place))] : ''),
    h('div', { class: 'b-info' }, same.map((g) => itemCard(g, chosen, isNew(g))), rest.length ? [h('h3', { class: 'tsub' }, t('builds.steps')), h('div', { class: 'b-steps' }, rest.map((g) => stepRow(g, 'step ' + V.slot + g.span, chosen)))] : ''))];
}

// itemCard is one piece as the game shows it: a head with its name, below what it should have.
function itemCard(g, what, isNew) {
  const lines = (g.text || '').split('\n').filter((l) => l.trim()).map((l) => l.replace(/^\s*(\d+[.)]|[-•*])\s+/, ''));
  return h('section', { class: ['b-item', g.unique && 'uq', !holds(g) && 'later'].filter(Boolean).join(' ') },
    h('div', { class: 'b-ihead' }, h('h3', {}, g.name || what), h('p', {}, g.name && what, isNew ? [g.name ? ' · ' : '', h('span', { class: 'b-seit' }, newText(g))] : [g.name && what && spanText(g) && ' · ', spanText(g)])),
    lines.length ? h('ul', {}, lines.map((l) => h('li', {}, modLine(l)))) : h('p', { class: 'hlp' }, t('builds.no_props')));
}

// stepRow is what another level brings, small. A click goes to that level.
function stepRow(x, key, what) {
  const to = Math.max(1, x.span[0]); // its first level: later another one may already have taken its place
  return h('button', { type: 'button', class: 'b-step', 'data-k': key, title: t('builds.see_level', { n: to }), onclick: (e) => {
    const keys = document.activeElement === e.currentTarget;
    V.level = to; drawBuilds();
    if (keys && document.activeElement === document.body) document.querySelector('[data-k=level]').focus({ preventScroll: true }); // the row has become the large one
  } }, art(x.pic, 'b-gem small'), h('b', {}, x.name || what), h('small', {}, spanText(x) || t('builds.from', { n: to })));
}

// ── The skills ──

// What can be used now is large, with the gems that strengthen it. What comes later is only named, in the order of its level.
function skillView(b) {
  if (!b.skills.length) return h('p', {}, t('builds.no_skills'));
  const now = b.skills.filter(holds), [isNew, news] = newest(now.flatMap((s) => [s, ...(s.supports || [])]), (g) => g.name);
  const when = (g) => (isNew(g) ? h('small', { class: 'b-seit' }, newText(g)) : spanText(g) ? h('small', {}, spanText(g)) : '');
  const gem = (g) => h('li', { class: holds(g) ? isNew(g) ? 'neu' : null : 'later' }, art(g.pic, 'b-gem small'), h('span', {}, h('b', {}, g.name), when(g), g.text ? h('small', {}, g.text) : ''));
  const large = (s) => h('li', { class: isNew(s) ? 'neu' : null }, h('div', { class: 'b-skill' }, art(s.pic, 'b-gem'), h('span', {}, h('b', {}, s.name), when(s), s.text ? h('small', {}, s.text) : '')),
    s.supports ? h('ul', {}, [...s.supports].sort((x, y) => holds(y) - holds(x)).map(gem)) : h('p', { class: 'hlp' }, t('builds.no_supports')));
  const steps = b.skills.some((s) => spanText(s));
  const rest = (name, list) => (list.length ? [h('h3', { class: 'tsub' }, t(name)), h('div', { class: 'b-steps' }, list.map((s) => stepRow(s, name + s.name + s.span, s.name)))] : '');
  return [h('div', { class: 'b-how' }, steps ? h('h3', { class: 'tsub' }, t('builds.now')) : '', h('p', { class: 'hlp' }, t('builds.skills_how'))),
    news, now.length ? h('ul', { class: 'b-skills' }, now.map(large)) : h('p', {}, t('builds.none_here')),
    rest('builds.later', b.skills.filter((s) => s.span[0] > V.level).sort((x, y) => x.span[0] - y.span[0])), rest('builds.past', b.skills.filter((s) => s.span[1] < V.level))];
}

// ── The passive tree ──

const treeKey = (b) => S.items + ' ' + (b.asc || ''); // the names in it are in the game's language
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
    const pick = V.pick ? tree.at.get(V.pick) ?? -1 : -1;
    paintTree(cv, tree, taken, V.eye, V.over, 9, fresh, pick);
    if (pick >= 0 && V.over < 0 && !drag) tipOf(pick); else if (V.over < 0) tip.hidden = true;
  };
  treeSheet(tree, () => { if (cv.isConnected) paint(); });
  const zoom = (f, px, py) => { // the point under the mouse stays where it is
    const e = V.eye, z = Math.min(0.6, Math.max(0.012, e.z * f)), dx = (px === undefined ? 0 : px - cv.clientWidth / 2), dy = (py === undefined ? 0 : py - cv.clientHeight / 2);
    e.x += dx / e.z - dx / z; e.y += dy / e.z - dy / z; e.z = z;
    paint();
  };
  const spot = (ev) => { const r = cv.getBoundingClientRect(); return [ev.clientX - r.left, ev.clientY - r.top]; };
  const look = (px, py) => {
    just = false;
    const e = V.eye, x = e.x + (px - cv.clientWidth / 2) / e.z, y = e.y + (py - cv.clientHeight / 2) / e.z;
    let best = -1, near = Math.max(60, 9 / e.z);
    tree.nodes.forEach((n, i) => { const d = Math.hypot(n[1] - x, n[2] - y); if (d < near) { near = d; best = i; } });
    if (best !== V.over) { V.over = best; paint(); }
    cv.classList.toggle('hit', best >= 0);
    if (best < 0) return;
    say(best);
    putTip(px + 14, py + 14);
  };
  // say writes what a point does, putTip sets it down inside the picture.
  const say = (best) => {
    const n = tree.nodes[best], p = notes.get(n[0]);
    tip.hidden = false;
    tip.replaceChildren(h('b', {}, n[4]), ...[fresh.has(best) ? t('builds.new_point', { part: last.name }) : '', n[7], p && p.set ? t('builds.set', { n: p.set }) : '', p ? spanText(p) : '', p && p.text].filter(Boolean).map((s) => h('small', {}, s)));
  };
  const putTip = (left, top) => {
    tip.style.left = Math.max(8, Math.min(left, cv.clientWidth - tip.offsetWidth - 8)) + 'px';
    tip.style.top = Math.max(8, Math.min(top, cv.clientHeight - tip.offsetHeight - 8)) + 'px';
  };
  // The chosen point keeps its text while the mouse is elsewhere, as long as it is in sight.
  const tipOf = (i) => {
    const n = tree.nodes[i], px = (n[1] - V.eye.x) * V.eye.z + cv.clientWidth / 2, py = (n[2] - V.eye.y) * V.eye.z + cv.clientHeight / 2;
    if (px < 0 || py < 0 || px > cv.clientWidth || py > cv.clientHeight) { tip.hidden = true; return; }
    say(i);
    const r = pickSize(n, V.eye.z), gap = r + 16, w = tip.offsetWidth, high = tip.offsetHeight, below = py + gap;
    if (px + gap + w + 8 <= cv.clientWidth) putTip(px + gap, py - 24);
    else if (px - gap - w >= 8) putTip(px - gap - w, py - 24);
    else putTip(px - w / 2, below + high + 8 <= cv.clientHeight ? below : py - gap - high);
  };
  const mark = () => { for (const el of list.children) { const on = el.dataset.k === 'node ' + V.pick; el.classList.toggle('on', on); el.setAttribute('aria-pressed', String(on)); } };
  let just = false; // chosen, and the mouse has not moved since: a double click does not take it back
  const show = (n) => { just = true; V.pick = n[0]; V.over = -1; V.eye = { ...V.eye, x: n[1], y: n[2], z: Math.max(V.eye.z, 0.16) }; mark(); paint(); };
  const unpick = () => { V.pick = ''; mark(); paint(); };
  let drag = null, from = null;
  cv.onpointerdown = (e) => { drag = from = [e.clientX, e.clientY]; cv.setPointerCapture(e.pointerId); };
  cv.onpointercancel = () => { drag = from = null; };
  cv.onpointerup = (e) => { // a click on a point brings it closer, a drag moves the tree
    const still = from && Math.hypot(e.clientX - from[0], e.clientY - from[1]) < 4;
    drag = from = null;
    if (still && V.over >= 0) show(tree.nodes[V.over]); else if (still && V.pick && !just) unpick(); else paint();
  };
  cv.onpointermove = (e) => {
    if (!drag) return look(...spot(e));
    V.eye.x -= (e.clientX - drag[0]) / V.eye.z; V.eye.y -= (e.clientY - drag[1]) / V.eye.z;
    drag = [e.clientX, e.clientY]; tip.hidden = true;
    paint();
  };
  cv.onpointerleave = () => { V.over = -1; paint(); };
  cv.addEventListener('wheel', (e) => { e.preventDefault(); zoom(Math.exp(-Math.max(-60, Math.min(60, e.deltaY)) * 0.004), ...spot(e)); }, { passive: false });
  if (V.watch) V.watch.disconnect();
  V.watch = new ResizeObserver(paint); // also the first time: only then is its size known
  V.watch.observe(cv);
  const big = treeBig(tree, taken), list = h('div', { class: 'b-big' });
  list.append(...big.map((n) => h('button', { type: 'button', class: 'b-node' + (fresh.has(tree.at.get(n[0])) ? ' neu' : ''), 'data-k': 'node ' + n[0],
    onclick: () => { show(n); cv.scrollIntoView({ block: 'nearest' }); } },
    treePic(tree, n, 40), h('span', {}, h('b', {}, n[4]), fresh.has(tree.at.get(n[0])) ? h('small', { class: 'b-seit' }, t('builds.new_point', { part: last.name })) : '', n[7] ? h('small', {}, n[7]) : ''))));
  mark();
  const btn = (label, sign, go) => h('button', { type: 'button', class: 'btn ter', 'aria-label': label, title: label, onclick: go }, sign);
  return [b.lost ? h('p', { class: 'hlp warnt' }, ic('warn', 's'), t('builds.lost', { n: b.lost })) : '',
    fresh.size || gone.length ? h('p', { class: 'b-neu' }, h('i', { 'aria-hidden': 'true' }), t(gone.length ? 'builds.new_gone' : 'builds.new_points', { n: fresh.size, gone: gone.length, part: last.name })) : '',
    h('div', { class: 'b-treebox' }, cv, tip, h('div', { class: 'b-zoom' }, btn(t('builds.zoom_in'), '+', () => zoom(1.4)), btn(t('builds.zoom_out'), '−', () => zoom(1 / 1.4)),
    btn(t('builds.fit'), t('builds.fit'), () => { V.eye = null; unpick(); }))),
  big.length ? [h('h3', { class: 'tsub' }, t('builds.big_points')), list] : ''];
}

// ── The whole ──

// whose says which of the profile's characters the build is for, if there are several: the overlay shows each its own.
function whose(file) {
  const chars = B.list.chars || [], of = buildOwners(file);
  if (chars.length < 2) return '';
  return h('div', { class: 'b-wer' }, h('b', { id: 'bwer' }, t('builds.for')), h('div', { class: 'seg', role: 'group', 'aria-labelledby': 'bwer' }, chars.map((c) => { const has = of.includes(c); return h('button', { type: 'button', 'data-k': 'wer ' + c, class: has ? 'on' : null, 'aria-pressed': String(has), onclick: () => giveBuild(c, has ? '' : file) }, ic('check', 's'), c); })),
    h('small', {}, t(of.length ? 'builds.for_has' : 'builds.for_none')));
}

function buildView(b) {
  // At the level of the character it is for (own). One chosen by hand stays, until the build of another character opens.
  if (!V.level || b.level > 1 && b.level !== V.own && (V.file !== b.file || V.level === V.own)) V.level = b.level > 1 ? b.level : 100;
  V.own = b.level;
  if (V.file !== b.file) Object.assign(V, { file: b.file, slot: '', set: hasSet(b, 1) || !hasSet(b, 2) ? 1 : 2, over: -1, pick: '' }); // another build: from its beginning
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
      b.link ? h('a', { class: 'lnk', href: b.link, target: '_blank', rel: 'noopener noreferrer' }, t('builds.link')) : '', h('button', { class: 'btn ter', onclick: copyCode }, ic('kopie', 's'), t('builds.copy'))),
    whose(b.file),
    h('div', { class: 'seg', role: 'group', 'aria-label': b.name }, tabs.map(([id, name]) => h('button', { type: 'button', class: tab[0] === id ? 'on' : null, 'aria-pressed': String(tab[0] === id), onclick: () => { V.tab = id; drawBuilds(); } }, t(name)))),
    steps ? h('div', { class: 'b-level' }, says, range, mine) : '',
    body, tab[0] === 'gear' || tab[0] === 'skills' ? h('p', { class: 'hlp' }, t('builds.pics')) : '');
}
