// The window "Crafting" (crafthelp.go): which item, what is wanted on it, and the ways there with their costs. The key in
// the game brings its item here as well; pinned, the card in the overlay follows what is chosen here.
'use strict';

// One step at a time: which item, what is wanted on it and what that costs, what to buy, the plan. An item that is taken is asked
// about first, also where goals are known from before (nixny, 30.12.: "überspringt reiter 2"). It begins with the build: gear.go
// knows its pieces and what the player wears of them, and what each modifier more costs.
const K = { d: null, gear: null, slot: '', rungs: {}, less: [], lower: null, lessOf: '', asks: '', wants: 0, more: null, step: 0, choices: [], of: '', find: '', kind: '', base: '', bases: null, asked: 0, soon: 0, limit: null, undo: null, before: 0, sect: '', sub: '', price: null, paid: null, level: null, down: false, later: false };
// Filters by what a modifier is about, by the tags of the game's files.
// The elements are found by typing them.
const CRAFT_TAGS = { life: ['life'], resist: ['resistance'], defence: ['defences', 'armour', 'evasion', 'energy_shield'], damage: ['damage'], critical: ['critical'], speed: ['speed'],
  caster: ['caster'], minion: ['minion'], mana: ['mana'], attribute: ['attribute'] };
const craftFold = (s) => s.toLowerCase().replace(/ä/g, 'a').replace(/ö/g, 'o').replace(/ü/g, 'u').replace(/ß/g, 'ss').replace(/[^a-z0-9% ]+/g, ' ');
// Over the game (craftmenu.go) the page shows the plan alone, used with the keys of the overlay's menus.
const CRAFT_OVER = new URLSearchParams(location.search).get('over') === '1';
// Opened from the app it begins with the item (tools.go), whatever was crafted last.
let craftStart = new URLSearchParams(location.search).get('start') === '1';
const craftClass = (c) => S.dict['craft.c.' + c] || c;

async function loadCrafting() {
  if (!CRAFT_OVER && K.step < 3) loadGear();
  const d = await api('GET', '/api/craft' + craftHere());
  if (!d.error) craftGot(d);
  loadSim();
}
async function loadGear() {
  const g = await api('GET', '/api/craft/gear');
  if (!g.error && g.pieces) craftGear(g);
}
function craftGear(g) {
  if (JSON.stringify(g) === JSON.stringify(K.gear)) return;
  K.gear = g;
  if (K.d && K.step < 3) drawCrafting();
}
async function setGear(change) {
  const g = await api('POST', '/api/craft/gear', change);
  if (g.error) return msg(t('err.' + g.error), true);
  craftGear(g);
}

// craftGot takes an answer of the app; while it still works something out, it is asked again soon.
async function craftGot(d, anew) {
  if (d.div) K.div = d.div; else d.div = K.div || 0; // while it works something out the app has no prices at hand, and the amounts would change their unit (nixny, 30.12.)
  const same = JSON.stringify(d) === JSON.stringify(K.d);
  if (K.d && JSON.stringify((K.d.item || {}).lines) !== JSON.stringify((d.item || {}).lines)) K.before = 0; // another state of it: nothing to compare with
  const other = !K.d || (K.d.item || {}).base !== (d.item || {}).base;
  const plan = d.plan && (!K.d || K.d.go !== d.go); // "The whole plan" on the card
  if (K.d && K.d.go !== d.go) K.took = true; // from the key in the game or from the window "Check an item"
  K.d = d;
  if (other) { // the filters were for another kind of item
    K.find = K.kind = '';
    K.undo = K.more = null;
    K.before = 0;
    K.rungs = {};
    K.asks = '';
    if (!K.took) K.slot = '';
    K.sect = K.sub = '';
  }
  if (other || K.took) { // chosen: on to what is asked next, there is no button for it; the example shows its plan
    K.step = !d.item ? 1 : d.demo || plan ? 3 : 2;
    if (!CRAFT_OVER) scrollTo({ top: 0, behavior: 'instant' });
  }
  K.took = false;
  if (craftStart) {
    K.step = 1;
    history.replaceState(null, '', location.pathname + location.search.replace('&start=1', '') + location.hash); // loaded again it stays where it is
  }
  craftStart = false;
  if (K.step === 3 && !d.goals.length) K.step = 2; // the simulator goes without goals
  if (d.ways && d.ways.length) K.last = d;
  const of = d.item ? JSON.stringify([S.items, d.item.base, d.item.level, d.item.lines.filter((l) => l.fractured), craftIDs()]) : '';
  if (of !== K.of) {
    K.of = of;
    if (other) K.choices = [];
    if (of) {
      const c = await api('GET', '/api/craft/choices');
      if (K.of !== of) return;
      const rank = (x) => (x.build ? 0 : x.from === 'bone' ? 3 : x.from ? 2 : 1); // what the build has comes first
      K.choices = (c.choices || []).map((x) => ({ ...x, fold: craftFold(x.find) })).sort((a, b) => rank(a) - rank(b));
    }
  }
  loadLadder();
  loadLess();
  loadBought();
  if (!same || anew) drawCrafting(); // the window asks every two seconds: what is typed or open stays
  clearTimeout(K.soon);
  if (K.d.wait) K.soon = setTimeout(loadCrafting, 250);
}

async function setCraft(change) {
  const d = await api('POST', '/api/craft', change);
  if (d.error) { K.took = false; return msg(t('err.' + d.error), true); }
  craftGot(d, change.ticks !== undefined); // the box is drawn as it is, also where the tick was for a plan from before
}
const craftIDs = () => K.d.goals.map((g) => g.id);
const craftAny = (d) => [d.need, d.goals.filter((g) => g.any).map((g) => g.id)];

// craftPin puts the card of this item into the overlay, or takes it out (nixny, 30.12.): the crafting is to be seen in the game only
// where the player has asked for it here. It has one place in all steps, for he did not find it in the last one alone.
// craftPinOff is why the pinned card is not to be seen in the game, or does not go on there.
const craftPinOff = (d) => (!d.overlay ? 'item.over_off' : !d.auto && !d.key ? 'item.card_off' : '');
function craftPin(d) {
  if (!d.item) return '';
  if (d.demo) return h('p', { class: 'crmerk crbsp' }, ic('nadel'), h('span', {}, t('craft.pin_demo')));
  const off = craftPinOff(d), say = !d.pin ? (d.goals.length ? 'craft.pin_text' : 'craft.pin_goals') : !d.goals.length ? 'craft.pinned_goals' : d.auto || !d.key ? 'craft.pinned_text' : 'craft.pinned_key';
  return h('section', { class: 'card crmsg crpin' + (d.pin ? ' an' : '') }, ic('nadel'), h('div', {}, h('b', {}, t(d.pin ? 'craft.pinned' : 'craft.pin_ask', { name: craftCalled(d.item) })), h('span', {}, t(say, { key: keyLabel(d.key) })), off ? h('span', { class: 'warnt' }, ic('warn', 's'), t(off)) : ''),
    h('button', { type: 'button', class: 'btn ' + (d.pin || !d.goals.length || K.step === 1 && d.last ? 'ter' : 'pri'), 'data-k': 'pin', onclick: () => setCraft({ pin: !d.pin }) }, ic('nadel', 's'), t(d.pin ? 'craft.pin_off' : 'craft.pin'))); // choosing a goal and taking an item come first
}

function takeBase(base) {
  K.slot = '';
  K.base = '';
  K.bases = null;
  K.took = true;
  setCraft({ base, level: K.d && K.d.item && !K.d.demo ? K.d.item.level : 82 });
}

async function findBase(q) {
  K.base = q;
  const n = ++K.asked;
  const d = q.trim() ? await api('GET', '/api/craft/bases?q=' + encodeURIComponent(q)) : { bases: null };
  if (n !== K.asked) return;
  K.bases = d.bases;
  drawCrafting();
}

const craftFits = (c) => !K.find.trim() || craftFold(K.find).split(' ').filter(Boolean).every((w) => c.fold.includes(w));

// setGoals changes what is wanted; the one before can be had back, and what it cost stays to compare.
function setGoals(goals) {
  const w = K.last && K.d.item && K.last.item.base === K.d.item.base && craftWay(K.last);
  K.undo = craftIDs();
  K.before = w && !K.d.wait && !K.d.err ? w.mean[1] : 0;
  setCraft({ goals });
}
function goStep(n) {
  K.step = n;
  if (n < 3) loadGear();
  loadLadder();
  loadLess();
  loadBought();
  loadSim();
  drawCrafting();
  scrollTo({ top: 0, behavior: 'instant' });
}

// craftSteps is the bar at the top: where one is, what was said in each step, and the way from one to the other. None of
// them is ever finished, so none is ticked off (nixny, 30.12.).
function craftSteps(d) {
  const w = craftWay(d.wait && K.last && d.item && K.last.item.base === d.item.base ? { ...K.last, way: d.way } : d), n = (d.goals || []).length;
  const sum = w && t('craft.about', { cost: craftColumn(w.mean[1], d.div, S.lang)(w.mean[1]) }), err = n && d.err && d.err !== 'goals' ? t('craft.e_' + d.err) : '', wait = n && d.wait && !w ? t('craft.wait') : '';
  const steps = [['craft.s1', d.item ? craftCalled(d.item) + ' · ' + t('craft.level_short', { n: d.item.level }).replace(' ', '\u00a0') : t('craft.s1_none'), true],
    ['craft.s2', n ? [craftNeed(d).of < n ? t('craft.n_any', { n: craftNeed(d).of, all: n }) : t('craft.n_goals', { n }), d.done ? t('craft.done') : sum].filter(Boolean).join(' · ') : t('craft.s2_none'), !!d.item],
    ['craft.s3', d.done ? t('craft.done') : err || wait || t(!n ? 'craft.s3_none' : d.pin ? 'craft.s3_pin' : 'craft.s3_say'), n > 0],
    ['sim.s4', t('sim.s4_text'), !!d.item, 'wuerfel']];
  return h('nav', { class: 'crsteps', 'aria-label': t('craft.steps') }, steps.map(([name, say, can, icon], i) => h('button', { type: 'button', 'data-k': 'step ' + (i + 1), 'aria-current': K.step === i + 1 ? 'step' : null, disabled: !can, onclick: () => goStep(i + 1) },
    h('i', {}, icon ? ic(icon) : String(i + 1)), h('span', {}, h('b', {}, t(name)), h('small', {}, say)))));
}

// ── 1: which item ──

const craftPoints = (n, of) => h('span', { class: 'crpkt', 'aria-hidden': 'true' }, Array.from({ length: of }, (_, i) => h('i', { class: i < n ? 'an' : null })));
const craftUsable = (g) => !!g && g.pieces.some((p) => p.goals.length);

// takePiece begins with a piece of the build: the one that is worn, or a new one of its kind. Where nothing is wanted on that kind
// yet, the first of its modifiers are.
function takePiece(p) {
  K.slot = p.slot + ' ' + p.x;
  K.took = true;
  setCraft({ slot: p.slot, x: p.x, first: p.goals.slice(0, p.first).map((g) => g.id) });
}

// craftPieces: the build's pieces, how much of each the player's own has, and what its first modifiers cost.
function craftPieces(d) {
  const g = K.gear, some = g.pieces.filter((p) => p.worn).length, usual = Math.max(0, ...g.pieces.map((p) => p.first || 0)), most = g.pieces.filter((p) => p.cost).map((p) => p.cost.cost), cost = craftColumn(Math.max(0, ...most), d.div, S.lang);
  const row = (p) => {
    const w = p.worn, all = p.goals.length, name = h('span', { class: 'crwas' }, h('b', {}, slotName(p.slot)), h('small', {}, p.unique || p.kind));
    if (!all) return h('li', {}, h('div', { class: 'crteil' }, name, h('small', {}, t(p.unique ? 'craft.g_unique' : 'craft.g_text')), h('span')));
    const have = !w ? h('small', {}, t('craft.g_unread')) : h('small', {}, craftPoints(w.have, all), t(w.have === all ? 'craft.g_all' : 'craft.g_have', { n: w.have, of: all }));
    const sum = !p.cost ? h('span', { class: 'crmal' }, h('small', {}, t('craft.wait_short'))) : p.cost.err ? '' : h('span', { class: 'crmal' }, h('small', { class: p.first === usual ? 'crgl' : null }, t(p.first < all ? 'craft.g_first' : 'craft.g_every', { n: p.first })), h('b', {}, t('craft.about', { cost: cost(p.cost.cost) })));
    return h('li', {}, h('button', { type: 'button', class: 'crteil', 'data-k': 'piece ' + p.slot + ' ' + p.x, 'aria-pressed': String(!!d.item && K.slot === p.slot + ' ' + p.x), onclick: () => takePiece(p) }, name, have, sum));
  };
  const read = g.reading ? h('div', { class: 'crlies an', role: 'status' }, ic('kopie'), h('div', {}, h('b', {}, t('craft.r_on', { n: some, of: g.pieces.length })), h('span', {}, t(g.copies ? 'craft.r_how' : 'craft.r_off'))),
    some ? h('button', { type: 'button', class: 'btn ter', 'data-k': 'forget', onclick: () => setGear({ forget: '*' }) }, t('craft.r_forget')) : '', h('button', { type: 'button', class: 'btn pri', 'data-k': 'read', onclick: () => setGear({ read: false }) }, t('craft.r_end')))
    : h('div', { class: 'crlies' }, ic('kopie'), h('div', {}, h('b', {}, t(some ? 'craft.r_again' : 'craft.r_ask')), h('span', {}, t('craft.r_text'))), h('button', { type: 'button', class: 'btn ter', 'data-k': 'read', onclick: () => setGear({ read: true }) }, t('craft.r_start')));
  return h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('plan', 's'), t('craft.g_ask')), h('p', { class: 'crsay0' }, t('craft.g_from', { name: g.build })), read, h('div', { class: 'crteil crkopf', 'aria-hidden': 'true' }, h('span', {}, t('craft.s1')), h('span', {}, t('craft.on_it')), h('span', { class: 'crmal' }, usual ? t('craft.g_head', { n: usual }) : '')), h('ul', { class: 'crteile' }, [...g.pieces.filter((p) => p.goals.length), ...g.pieces.filter((p) => !p.goals.length)].map(row)), h('p', { class: 'hlp' }, t('craft.g_note')));
}

function craftItemPage(d) {
  const it = d.item, key = keyLabel(d.key), build = craftUsable(K.gear);
  const field = h('input', { id: 'crbase', class: 'inp', type: 'search', autocomplete: 'off', spellcheck: 'false', placeholder: t('craft.find_first'), 'aria-label': t('craft.find_first'), value: K.base,
    oninput: (e) => findBase(e.target.value),
    onkeydown: (e) => { if (e.key === 'Enter' && K.bases && K.bases.length) takeBase(K.bases[0].base); },
    onpaste: (e) => { const text = e.clipboardData.getData('text'); if (text.trim().includes('\n')) { e.preventDefault(); K.base = ''; K.bases = null; K.took = true; K.slot = ''; setCraft({ text }); } } }); // a whole item
  const row = (b, note, take) => h('button', { type: 'button', 'data-k': 'base ' + b.base, onclick: take }, h('span', {}, b.name), h('small', {}, note));
  const found = !K.bases ? '' : h('div', { class: 'crlist kurz' }, K.bases.length ? K.bases.map((b) => row(b, craftClass(b.class), () => takeBase(b.base))) : h('p', { class: 'hlp' }, t('item.unnamed')));
  const step = (sign, title, text) => h('li', {}, h('span', { class: 'wt' }, sign), h('b', {}, t(title)), h('small', {}, t(text)));
  const lately = (d.recent || []).filter((x) => !it || x.base !== it.base);
  const last = d.last && !(K.gear && K.gear.reading) && h('section', { class: 'card crmsg crpin' }, ic('kopie'), h('div', {}, h('b', { class: { magic: 'crr1', rare: 'crr2' }[d.last.rarity] || 'crr0' }, [d.last.base, d.last.name].filter(Boolean).join(' · ')), h('span', {}, t('craft.last'))),
    h('button', { type: 'button', class: 'btn pri', 'data-k': 'last', onclick: () => { K.took = true; K.slot = ''; setCraft({ last: true }); } }, t('craft.last_take')));
  return [h('section', { class: 'card crsuch' }, ic('suche'), field, found), last || '', build ? craftPieces(d) : '',
    it ? card('amboss', t('craft.item'), h('div', { class: 'critem' }, h('div', {}, h('b', { class: 'crr' + it.rarity }, craftCalled(it)), h('small', {}, [it.name !== craftCalled(it) && it.name, craftClass(it.class), t('craft.rarity' + it.rarity)].filter(Boolean).join(' · '))),
      h('label', {}, h('small', {}, t('craft.level_label')), h('input', { id: 'crlevel', class: 'inp', type: 'number', min: 1, max: 100, value: K.level ?? it.level, disabled: it.lines.length > 0, oninput: (e) => { K.level = e.target.value; }, onchange: (e) => { K.level = null; setCraft({ base: it.base, level: Math.max(1, Math.min(100, Math.round(+e.target.value) || 82)) }); } }))),
      h('p', { class: 'hlp' }, t(it.lines.length ? 'craft.level_what' : 'craft.level_ask')))
      : build ? '' : h('section', { class: 'card buehne' }, h('ol', { class: 'wege' }, step(ic('suche'), 'craft.way1', 'craft.way1_text'), d.auto || !key ? step(ic('amboss'), 'craft.way2', d.auto ? 'craft.way2_auto' : d.overlay ? 'item.card_off' : 'item.over_off') : step(h('kbd', {}, key), 'item.way2', 'item.way2_text'), step(ic('plan'), 'craft.way3', d.overlay ? 'craft.way3_text' : 'craft.way3_off')),
        h('p', { class: 'hlp' }, t(d.auto ? 'item.once_auto' : key ? 'item.once' : 'item.once_none') + (S.mac && (d.auto || key) ? ' ' + t('craft.mac') : ''))),
    lately.length ? card('zeit', t('craft.lately'), h('div', { class: 'crlist' }, lately.map((x) => row(x, t('craft.n_goals', { n: x.goals }), () => takeBase(x.base)))), h('p', { class: 'hlp' }, t('craft.lately_text'))) : ''];
}

// ── 2: what is wanted on it, and what that costs ──

// craftWishes are the modifiers the build has for this item, the most important first, each with its family among the choices.
// Without a piece for it they are what the choices know of the build.
function craftWishes(d) {
  const g = K.gear, it = d.item, piece = g && (g.pieces.find((p) => K.slot === p.slot + ' ' + p.x && p.base === it.base) || g.pieces.find((p) => p.base === it.base && p.goals.length));
  const of = (id) => K.choices.find((c) => c.tiers.some((y) => y.id === id)), known = (c) => c && !c.why;
  let list = piece ? piece.goals.map((x) => of(x.id)).filter(known).map((c) => [c, c.build || (piece.goals.find((x) => of(x.id) === c) || {}).id]) : [];
  if (!list.length) list = K.choices.filter((c) => c.build && known(c)).map((c) => [c, c.build]).sort((a, b) => a[0].tiers.findIndex((y) => y.id === a[1]) - b[0].tiers.findIndex((y) => y.id === b[1]));
  const chosen = craftIDs(), room = [0, 1].map((i) => it.slots[i] - craftTaken(d, !!i)); // what is chosen stays in the list, the rest gets what is left
  let spare = 6 - chosen.length;
  const own = chosen.filter((id) => !list.some(([c]) => c.tiers.some((y) => y.id === id)));
  const row = (c, id, mine) => { const on = chosen.find((x) => (c ? c.tiers.some((y) => y.id === x) : x === id)), at = on || id, i = c ? c.tiers.findIndex((y) => y.id === at) : -1, want = d.goals.find((x) => x.id === on);
    return { id: at, on: !!on, mine, tier: i + 1, of: c ? c.tiers.length : 0, text: want ? want.text : c.tiers[i].text, any: !!want && !!want.any, have: want ? want.have !== undefined : !!it.lines.find((l) => l.id && c.tiers.findIndex((y) => y.id === l.id) >= 0 && c.tiers.findIndex((y) => y.id === l.id) <= i) }; };
  const rows = [...own.map((id) => row(of(id), id, true)), ...list.filter(([c, id]) => chosen.some((x) => c.tiers.some((y) => y.id === x)) || spare > 0 && room[c.suffix ? 1 : 0]-- > 0 && spare-- > 0).map(([c, id]) => row(c, id, false))];
  const low = rows.reduce((n, x, i) => (x.on ? i : n), -1);
  return list.length ? rows.map((x, i) => ({ ...x, skip: !x.on && i < low })) : []; // left out by the player: neither asked for nor counted
}

// loadLadder asks what each of them costs together with those before it. The app works one out after the other.
async function loadLadder() {
  const d = K.d;
  if (CRAFT_OVER || K.step !== 2 || !d || !d.item) return;
  const ids = craftWishes(d).filter((x) => !x.skip).map((x) => x.id), asks = JSON.stringify([d.item.base, d.item.level, d.item.lines, ids, d.way, d.new, d.hour, craftAny(d)]);
  if (!ids.length || asks === K.asks) return;
  K.asks = asks;
  const n = ++K.wants, look = async () => {
    const x = await api('GET', '/api/craft/ladder?goals=' + ids.map(encodeURIComponent).join(','));
    if (n !== K.wants || x.error || !x.rungs) return;
    // What brings more brings this as well: a goal alone never costs more than together with the next one, only the way chosen for it may.
    // One more to choose from than are needed is the exception: that makes it cheaper.
    const any = craftAny(d)[1], more = x.rungs.map((y, i) => any.includes(y.id) && x.rungs.slice(0, i + 1).filter((z) => any.includes(z.id)).length > d.need);
    x.rungs.reduceRight((least, y, i) => { if (!y.wait && !y.err) y.cost = least = Math.min(y.cost, least); return more[i] ? Infinity : least; }, Infinity);
    const now = Object.fromEntries(x.rungs.map((y) => [y.id, y])), was = JSON.stringify(K.rungs);
    K.rungs = now;
    if (was !== JSON.stringify(now)) drawCrafting();
    if (x.wait) setTimeout(() => { if (n === K.wants) { if (K.step === 2) look(); else K.asks = ''; } }, 400);
  };
  look();
}

// loadLess asks what it costs if the goals may be a little lower.
async function loadLess() {
  const d = K.d;
  if (CRAFT_OVER || K.step !== 2 || !d || !d.item || d.wait) return;
  const of = d.goals.length && !d.done && !d.err ? JSON.stringify([d.item.base, d.item.level, d.item.lines, craftIDs(), d.way, d.new, d.hour, craftAny(d)]) : '';
  if (of === K.lessOf) return;
  K.lessOf = of;
  K.less = [];
  const look = async () => {
    const x = await api('GET', '/api/craft/less');
    if (of !== K.lessOf || x.error || !x.less) return;
    if (x.wait) setTimeout(() => { if (of === K.lessOf) { if (K.step === 2) look(); else K.lessOf = ''; } }, 600);
    else if (x.less.length) { K.less = x.less; drawCrafting(); }
  };
  if (of) look();
}

// craftLess: the same goals a tier or two lower, where that saves a fifth or more. It stands last, so that nothing moves when it
// comes.
function craftLess(d, w) {
  const back = K.lower && K.lower.now === craftIDs().join() && K.lower.was;
  let least = w ? w.mean[1] * 0.8 : 0;
  const list = !w || d.wait ? [] : K.less.filter((x) => !x.err && x.cost > 0 && x.cost <= least && x.works >= Math.min(w.works, 0.995) && (least = x.cost * 0.8));
  if (!list.length && !back) return '';
  const cost = craftColumn(w ? w.mean[1] : 0, d.div, S.lang);
  const take = (x) => { const now = x.goals.map((g) => g.id); K.lower = { now: now.join(), was: back || craftIDs() }; setGoals(now); };
  return h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('idee', 's'), t('craft.less_ask')), h('p', { class: 'crsay0' }, t(list.length ? 'craft.less_text' : 'craft.less_done')),
    // The way back stands above the offers: they come later, and a click meant for it must not lower the goals once more.
    back ? h('button', { type: 'button', class: 'btn ter crmore', 'data-k': 'more again', onclick: () => { K.lower = null; setGoals(back); } }, t('craft.less_back')) : '',
    list.length ? h('div', { class: 'crpick' }, list.map((x) => h('button', { type: 'button', 'data-k': 'less ' + x.lower, onclick: () => take(x) }, h('b', {}, t('craft.less_' + x.lower)), h('strong', {}, cost(x.cost)), h('small', {}, t('craft.n_clicks', { n: craftCount(x.steps, S.lang) })),
      h('small', {}, x.goals.filter((g) => g.have === undefined).map((g) => craftLeast(g.text)).join(', '))))) : '');
}

// craftReach: how many rows the limit pays for on average; null while that is not known.
function craftReach(d, rows, limit) {
  const list = rows.filter((x) => !x.skip), rest = limit - d.spent;
  let n = 0;
  for (const [i, x] of list.entries()) {
    const r = K.rungs[x.id];
    if (!r || r.wait) return null;
    if (!r.err && twoDigits(r.cost) <= twoDigits(Math.max(0, rest))) n = i + 1;
    else if (!d.need) break; // of a choice more of them can cost less
  }
  return n;
}

const craftBudgets = (d) => [100, 200, ...(d.div > 0 ? [1, 5, 20].map((n) => n * d.div) : d.wait ? [] : [500, 1000])].sort((a, b) => a - b);

// craftLadder: the modifiers from the build as steps. A row is "up to here"; each can be left out or taken along on its own.
function craftLadder(d, rows) {
  const asked = rows.filter((x) => !x.skip), chosen = rows.filter((x) => x.on), last = chosen[chosen.length - 1], w = craftWay(d);
  const rung = (x) => K.rungs[x.id];
  const cost = craftColumn(last && rung(last) && rung(last).cost || w && w.mean[1] || 0, d.div, S.lang), rest = Math.max(0, d.limit - d.spent);
  const dear = (x) => d.limit > 0 && rung(x) && rung(x).cost && twoDigits(rung(x).cost) > twoDigits(rest);
  const reach = d.limit > 0 ? craftReach(d, rows, d.limit) : null, line = reach !== null && reach < asked.length ? asked[reach] : null;
  const upTo = (x) => setGoals(rows.filter((y, i) => i <= rows.indexOf(x) && (y.on || y === x || !y.skip)).map((y) => y.id));
  const less = (x) => { const y = rung(asked[asked.indexOf(x) - 1] || {}); return d.need > 0 && x.any && !!y && twoDigits(y.cost) > twoDigits(rung(x).cost); }; // one more to choose from makes it cheaper
  const price = (x) => {
    const r = rung(x), first = asked[0] === x;
    if (x.skip) return h('span', { class: 'crmal' }, h('small', {}, t('craft.l_skip')));
    if (!r || r.wait) return h('span', { class: 'crmal' }, h('small', {}, t('craft.wait_short')));
    if (r.err) return h('span', { class: 'crmal' }, h('small', {}, t(r.err === 'prices' ? 'craft.no_price' : 'craft.e_' + r.err)));
    return h('span', { class: 'crmal' }, h('small', {}, t(first ? 'craft.l_only' : less(x) ? 'craft.l_less' : 'craft.l_upto')), h('b', { class: dear(x) ? 'warnt' : null }, r.cost > 0 ? cost(r.cost) : t('craft.l_free')));
  };
  const row = (x, i) => h('li', { class: 'crstufe' + (x.on ? ' an' : '') + (x.skip ? ' aus' : '') }, h('button', { type: 'button', 'data-k': 'upto ' + i, 'aria-pressed': String(x.on), onclick: () => upTo(x) }, x.have ? ic('check') : h('i', { class: 'crnr' }, String(i + 1)),
    h('span', { class: 'crwas' }, h('b', {}, modLine(craftLeast(x.text))), h('small', {}, [x.have && t('craft.is_there'), x.of > 1 && t('craft.rank_of', { n: x.tier, of: x.of }), x.any && t('craft.any'), x.mine && t('craft.l_mine')].filter(Boolean).join(' · '))), price(x)),
  h('button', { type: 'button', class: 'crx', 'data-k': 'one ' + i, disabled: !x.on && !x.skip, 'aria-label': t(x.on ? 'craft.l_leave' : 'craft.l_take', { name: craftText(x.text) }), onclick: () => setGoals(rows.filter((y) => (y === x ? !y.on : y.on)).map((y) => y.id)) }, x.on ? ic('x') : x.skip ? '+' : ''));
  const budgets = craftBudgets(d), same = (a, b) => Math.abs(a - b) <= Math.max(a, b) * 0.02;
  const say = (n) => n.toLocaleString(S.lang === 'de' ? 'de-DE' : 'en-US', { maximumFractionDigits: 1 });
  const money = (v) => (d.div > 0 && v >= d.div * 0.99 ? say(v / d.div) + '\u00a0Div' : say(Math.round(v)) + '\u00a0Ex');
  // An amount pressed sets the limit, and as much is chosen as it pays for on average.
  const set = (v) => { const n = v > 0 ? craftReach(d, rows, v) : null; if (n) { K.undo = craftIDs(); K.before = 0; } setCraft({ limit: v, ...(n ? { goals: asked.slice(0, n).map((x) => x.id) } : {}) }); };
  const chip = (v, text) => h('button', { type: 'button', 'data-k': 'budget ' + Math.round(v), 'aria-pressed': String(v ? same(v, d.limit) : !d.limit), onclick: () => set(v) }, text);
  const next = asked.slice(asked.indexOf(last) + 1).find((x) => rung(x) && !rung(x).wait && !rung(x).err);
  return h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('plan', 's'), t('craft.l_title')), h('p', { class: 'crsay0' }, t('craft.l_text')),
    h('div', { class: 'crbudget', role: 'group', 'aria-label': t('craft.budget') }, h('b', {}, t('craft.l_budget')), budgets.map((v) => chip(v, money(v))), d.limit > 0 && !budgets.some((v) => same(v, d.limit)) ? chip(d.limit, money(d.limit)) : '', chip(0, t('craft.none'))),
    d.spent > 0 && d.limit > 0 ? h('p', { class: 'hlp' }, t('craft.l_spent', { cost: craftMoney(d.spent, d.div, S.lang) })) : '',
    h('ol', { class: 'crtreppe' }, rows.map((x, i) => [x === line ? h('li', { class: 'crstrich' }, t(reach ? 'craft.l_line' : 'craft.l_line0')) : '', row(x, i)])),
    h('p', { class: 'hlp' }, last && !next && asked.every((x) => rung(x) && !rung(x).wait) ? t('craft.l_all') : ''));
}

// craftOrBuy: nobody can tell Crew what a finished one costs, so it says from which price on it is the better deal.
const craftOrBuy = (d, w) => (!w || !(w.mean[1] > 0) ? '' : h('section', { class: 'card crkauf' }, h('div', {}, h('b', {}, t('craft.or_buy')), h('span', {}, t('craft.or_buy_text', { cost: craftColumn(w.mean[1], d.div, S.lang)(w.mean[1]) }))),
  h('button', { type: 'button', class: 'btn ter', 'data-k': 'trade', onclick: () => api('POST', '/api/craft/trade') }, t('craft.trade'))));

// craftWays: all ways there are, one to choose. They are always there (nixny, 30.12.: "alle wege da immer anzeigen").
const craftWays = (d, w, cost) => h('div', { class: 'crpick', role: 'group', 'aria-label': t('craft.ways') }, d.ways.map((x) => h('button', { type: 'button', 'data-k': 'way ' + x.kind, 'aria-pressed': String(x === w), onclick: () => { K.sect = ''; setCraft({ way: x.kind }); } },
  h('b', {}, t('craft.way_' + x.kind)), h('strong', {}, x.works < 0.995 ? craftOdds(x.works) : cost(x.mean[1])), h('small', {}, x.works < 0.995 ? t('craft.hit_cost', { cost: cost(x.mean[1]) }) : t('craft.n_clicks', { n: craftCount(x.steps, S.lang) })), h('small', {}, t('craft.hint_' + x.kind)))));

// craftBefore: while something is worked out the answer before stays, paler.
const craftBefore = (d) => (d.wait && K.last && d.item && K.last.item.base === d.item.base ? { ...K.last, limit: d.limit, spent: d.spent, new: d.new, way: d.way, news: d.news, ticks: d.ticks, done: false, err: '', wait: false } : d);

// craftWishPage is the second step. With a build it is the ladder, and all the rest is folded away below it; without one the
// player picks from the list.
function craftWishPage(d) {
  const rows = craftWishes(d);
  if (!rows.length) return craftGoalPage(d);
  const x = craftBefore(d), w = d.goals.length && !d.done && (!d.err || d.wait) ? craftWay(x) : null, open = K.more ?? false;
  const more = h('details', { class: 'crmehr', open }, h('summary', { 'data-k': 'more', onclick: (e) => { e.preventDefault(); K.more = !open; drawCrafting(); } }, ic('stern', 's'), t('craft.l_more'), h('em', {}, t('craft.l_more_text'))), open ? h('div', {}, craftGoalPage(d).slice(0, 1)) : '');
  return [h('div', { class: 'crgrid crstufen' }, craftLadder(d, rows), h('div', { class: x !== d ? 'crbusy' : null }, h('section', { class: 'card crkosten' }, craftPriceBar(d), craftOrBuy(x, w)),
    w && x.ways.length > 1 ? h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('pfeil', 's'), t('craft.ways_ask')), craftWays(x, w, craftColumn(w.mean[1], x.div, S.lang))) : '')), h('section', { class: 'card crfalt' }, more), craftLess(d, craftWay(d))];
}

// craftBy names the essence a modifier comes from. It cannot come by chance, and on a magic item most of them do nothing.
const craftBy = (c) => t(c.rare ? 'craft.by_rare' : 'craft.by', { name: c.by });

// craftPlaces is one side of the item: every place a row, with what is on it, what is wanted there, or nothing yet.
function craftPlaces(d, suffix) {
  const it = d.item, chosen = craftIDs(), most = it.slots[suffix ? 1 : 0], side = suffix ? 's' : 'p';
  const goals = d.goals.filter((g) => !!g.suffix === suffix), count = craftTaken(d, suffix), rest = it.lines.filter((l) => !!l.suffix === suffix && !l.goal);
  const free = most - rest.filter((l) => l.fractured).length; // what is fractured keeps its place for good
  const of = (id) => K.choices.find((x) => x.tiers.some((y) => y.id === id));
  const goal = (g) => {
    const c = of(g.id), tiers = c ? c.tiers : [], line = g.have !== undefined && it.lines[g.have];
    return h('li', { class: line ? 'da' : 'will' }, line ? ic('check') : h('i', { class: 'cro' }), h('div', {}, h('span', {}, modLine(line ? line.text : craftLeast(g.text))), h('div', { class: 'crstand' }, h('small', {}, t(line ? 'craft.is_there' : 'craft.is_missing') + (!line && c && c.by ? ' · ' + craftBy(c) : '')),
        h('button', { type: 'button', class: 'crmuss', 'data-k': 'any ' + (c ? c.tiers[0].id : g.id), disabled: d.goals.length < 2, 'aria-pressed': String(!!g.any), title: t(g.any ? 'craft.any_is' : 'craft.must_is'), onclick: () => setCraft({ pick: g.id }) }, t(g.any ? 'craft.any' : 'craft.must'))),
      tiers.length > 1 ? h('select', { class: 'inp', 'aria-label': t('craft.tier_of', { name: craftText(g.text) }), 'data-k': 'tier ' + c.tiers[0].id, onchange: (e) => setGoals(chosen.map((id) => (id === g.id ? e.target.value : id))) },
        tiers.map((y, i) => h('option', { value: y.id, selected: y.id === g.id, disabled: y.level > it.level && y.id !== g.id }, craftTier(i + 1, y.text) + (y.level > it.level ? ' · ' + t('craft.from_level', { n: y.level }) : '')))) : ''),
    h('button', { type: 'button', class: 'crx', 'data-k': 'rm ' + (c ? c.tiers[0].id : g.id), 'aria-label': t('craft.remove', { name: craftText(g.text) }), onclick: () => setGoals(chosen.filter((id) => id !== g.id)) }, ic('x')));
  };
  // What is on it and not wanted: Crew may take it away. Keeping it is one press; a lower tier of a goal can be good enough.
  const other = (l) => {
    const c = l.id && of(l.id), near = c && chosen.find((id) => c.tiers.some((y) => y.id === id)), room = near || c && !c.why && !c.not && (l.fractured || d.need || goals.length < free) && chosen.length < 6;
    return h('li', { class: l.bad && !l.fractured ? 'stoert' : 'frei' }, l.bad && !l.fractured ? ic('warn') : h('i', { class: 'crp' }), h('div', {}, h('span', {}, l.bad && !l.fractured ? l.text : modLine(l.text)), h('small', {}, t(l.fractured ? 'craft.stays_on' : near ? 'craft.near' : l.bad ? 'craft.must_go' : 'craft.may_go', near ? { n: l.tier, of: d.goals.find((g) => g.id === near).tier } : {}))),
      room ? h('button', { type: 'button', class: 'btn ter', 'data-k': 'keep ' + l.id, onclick: () => setGoals(near ? chosen.map((id) => (id === near ? l.id : id)) : [...chosen, l.id]) }, t(near ? 'craft.enough' : 'craft.keep')) : '');
  };
  const empty = Math.max(most - goals.length - rest.length, count < free || d.need && chosen.length < 6 ? 1 : 0);
  return h('div', { class: 'crside' }, h('p', { class: 'crsh' }, h('b', {}, t(suffix ? 'craft.suffixes' : 'craft.prefixes')), h('small', {}, t('craft.places', { n: count, of: free }))),
    h('ul', { class: 'crplace' }, goals.map(goal), rest.map(other), Array.from({ length: empty }, (_, i) => h('li', { class: 'leer' }, h('button', { type: 'button', 'data-k': 'add ' + side + i, disabled: chosen.length >= 6, onclick: () => craftLook(side) }, '+ ' + t(suffix ? 'craft.add_suffix' : 'craft.add_prefix'))))));
}

// craftTaken: how many places of a side the goals need: of a choice only what cannot come on the other side.
function craftTaken(d, suffix) {
  const mine = d.goals.filter((g) => !!g.suffix === suffix), other = d.goals.filter((g) => g.any && !!g.suffix !== suffix).length;
  return mine.filter((g) => !g.any).length + (mine.some((g) => g.any) ? Math.max(0, (d.need || 1) - other) : 0);
}

// craftChoice: some of the goals can be a choice, and the player says how many of them are enough (nixny, 1.1.). The line is there
// before there is one, so nothing moves.
function craftChoice(d) {
  const pick = d.goals.filter((g) => g.any).length;
  if (d.goals.length < 2) return '';
  return h('div', { class: 'crreicht' }, h('p', { class: 'hlp' }, t(pick > 1 ? 'craft.any_ask' : pick ? 'craft.any_one' : 'craft.any_tip')),
    pick > 1 ? h('div', { class: 'crthema', role: 'group', 'aria-label': t('craft.any_ask') }, Array.from({ length: pick }, (_, i) => h('button', { type: 'button', 'data-k': 'need ' + (i + 1), 'aria-pressed': String(d.need === i + 1), onclick: () => setCraft({ need: i + 1 }) }, i + 1 === pick ? t('craft.any_all', { n: pick }) : t('craft.of', { n: i + 1, of: pick })))) : '');
}

// craftLook goes to the prefixes or the suffixes in the list.
function craftLook(side) {
  K.find = K.kind = '';
  drawCrafting();
  document.getElementById('crfind').focus();
  const list = document.getElementById('crmods');
  list.scrollTop = list.querySelector('[data-side="' + side + '"]').offsetTop;
}

// The list to choose from stays as it is while one chooses: prefixes and suffixes one below the other, as high as before, what is
// chosen in its place with a tick (nixny, 30.12.: "fühlt sich richtig buggy und unübersichtlich an"; it went from one side to the
// other by itself, and a filter forgotten left it nearly empty).
function craftGoalPage(d) {
  const it = d.item, chosen = craftIDs(), slots = [0, 1].map((i) => it.slots[i] - it.lines.filter((l) => l.fractured && !l.goal && !!l.suffix === !!i).length);
  const full = slots.map((n, i) => chosen.length >= 6 || !d.need && d.goals.filter((g) => !!g.suffix === !!i).length >= n); // beside a choice one more is part of it
  const on = (c, tags) => !tags || (c.tags || []).some((x) => tags.includes(x)), taken = (c) => c.tiers.find((y) => chosen.includes(y.id));
  const wish = (c) => { const open = c.tiers.filter((y) => y.level <= it.level); return taken(c) || c.tiers.find((y) => y.id === c.build) || open[Math.min(open.length - 1, open.length > 4 ? 2 : open.length > 2 ? 1 : 0)] || c.tiers[0]; };
  const pick = (c) => {
    const have = taken(c), y = wish(c), not = c.not && d.goals.find((g) => g.id === c.not);
    const why = have ? '' : c.why === 'level' ? t('craft.why_level', { n: c.tiers[c.tiers.length - 1].level, is: it.level }) : c.why ? t('craft.why_' + c.why) : not ? t('craft.why_not', { name: craftText(not.text) }) : '';
    return h('button', { type: 'button', 'data-k': 'mod ' + c.tiers[0].id, 'aria-pressed': String(!!have), disabled: !have && (!!why || full[c.suffix ? 1 : 0]), onclick: () => setGoals(have ? chosen.filter((id) => id !== have.id) : [...chosen, y.id]) },
      have ? ic('check') : h('i', { class: 'cro' }), h('span', {}, modLine(craftLeast(y.text)), why ? h('small', { class: 'why' }, why) : c.by ? h('small', { class: 'why' }, craftBy(c)) : ''),
      h('small', {}, have && c.tiers.length > 1 ? t('craft.rank_of', { n: c.tiers.indexOf(have) + 1, of: c.tiers.length }) : c.build ? h('b', {}, t('craft.in_build')) : c.from ? t('craft.from_' + c.from) : t('craft.tiers', { n: c.tiers.length })));
  };
  const side = (i) => {
    const list = K.choices.filter((c) => !!c.suffix === !!i && craftFits(c) && on(c, CRAFT_TAGS[K.kind])).sort((a, b) => !!b.build - !!a.build);
    return [h('p', { class: 'crsh', 'data-side': i ? 's' : 'p' }, h('b', {}, t(i ? 'craft.suffixes' : 'craft.prefixes')), h('small', {}, t(full[i] ? 'craft.why_full' : 'craft.places', { n: craftTaken(d, !!i), of: slots[i] }))),
      ...list.map(pick), list.length ? '' : h('p', { class: 'hlp' }, t('craft.none_here'))];
  };
  const kinds = Object.keys(CRAFT_TAGS).filter((id) => K.choices.some((c) => !c.why && on(c, CRAFT_TAGS[id])));
  const kept = it.lines.filter((l) => l.id && !l.goal && !l.bad && K.choices.some((c) => !c.why && !c.not && !taken(c) && c.tiers.some((y) => y.id === l.id)));
  return [h('div', { class: 'crgrid' },
    h('section', { class: 'card crhold' }, h('p', { class: 'ch' }, ic('amboss', 's'), craftCalled(it)), h('p', { class: 'crsay0' }, it.lines.length ? t('craft.keep_text') + ' ' : '', t('craft.places_text', { p: it.slots[0], s: it.slots[1] })),
      kept.length > 1 && kept.length <= 6 - chosen.length ? h('button', { type: 'button', class: 'btn ter crmore', 'data-k': 'keepall', onclick: () => setGoals([...chosen, ...kept.map((l) => l.id)]) }, t('craft.keep_all')) : '',
      craftPlaces(d, false), craftPlaces(d, true), craftChoice(d)),
    h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('stern', 's'), t('craft.ask')),
      h('div', { class: 'tbar' }, h('input', { id: 'crfind', class: 'inp', type: 'search', autocomplete: 'off', placeholder: t('craft.find_mod'), 'aria-label': t('craft.find_mod'), value: K.find, oninput: (e) => { K.find = e.target.value; drawCrafting(); } })),
      h('div', { class: 'crthema', role: 'group', 'aria-label': t('craft.filter') }, ['', ...kinds].map((id) => h('button', { type: 'button', 'data-k': 'kind ' + id, 'aria-pressed': String(K.kind === id), onclick: () => { K.kind = id; drawCrafting(); document.getElementById('crmods').scrollTop = 0; } }, t(id ? 'craft.t_' + id : 'craft.all_kinds')))),
      h('div', { class: 'crlist crwahl', id: 'crmods' }, ...side(0), ...side(1)),
      h('p', { class: 'hlp' }, t('craft.tier_what')))),
  craftPriceBar(d), craftOrBuy(craftBefore(d), d.goals.length && !d.done && (!d.err || d.wait) ? craftWay(craftBefore(d)) : null), craftLess(d, craftWay(d))];
}

// craftPriceBar: what the wishes cost, while they are chosen.
function craftPriceBar(d) {
  const stale = d.wait && K.last && K.last.item.base === d.item.base, x = stale ? { ...K.last, way: d.way } : d, w = craftWay(x), n = d.goals.length && craftNeed(d).of;
  const cost = w && craftColumn(w.mean[1], x.div, S.lang), undo = K.undo && h('button', { class: 'btn ter', 'data-k': 'undo', onclick: () => { const back = K.undo; setGoals(back); } }, t('craft.undo'));
  const say = !n ? h('span', {}, t('craft.want_none')) : d.done ? h('span', {}, t('craft.want_done')) : d.err && d.err !== 'goals' ? h('span', { class: 'warnt' }, ic('warn'), t('craft.e_' + d.err) + '. ' + t('craft.e_' + d.err + '_text'))
    : w ? h('span', { class: stale ? 'crbusy' : null }, h('b', {}, t('craft.about', { cost: cost(w.mean[1]) }) + ', ' + t('craft.n_clicks', { n: craftCount(w.steps, S.lang) })), h('small', {}, [t(w.works < 0.995 ? 'craft.sum_hit' : n < d.goals.length ? 'craft.sum_any' : 'craft.sum_goals', { n, all: d.goals.length, odds: craftOdds(w.works) }), !stale && K.before > 0 && cost(K.before) !== cost(w.mean[1]) && t('craft.was', { cost: cost(K.before) })].filter(Boolean).join(' · '))) : h('span', {}, t('craft.wait'));
  return h('div', { class: 'card crprice', role: 'status' }, say, d.err && d.err !== 'goals' && d.err !== 'prices' ? undo || '' : '');
}

// ── 3: the plan, and what to buy for it ──

const craftBuys = (w) => (w.buy || []).filter((x) => x.times >= 0.5);

// craftTable: what the way needs on average; what is hardly ever needed is one line.
function craftTable(d, w, cost) {
  const rows = craftBuys(w), few = w.buy.filter((x) => x.times < 0.5), rest = few.reduce((s, x) => s + x.times * x.price, 0), lang = S.lang;
  return h('table', { class: 'crbuy' }, h('thead', {}, h('tr', {}, ['craft.what', 'craft.where', 'craft.count', 'craft.each', 'craft.sum'].map((k, i) => h('th', { scope: 'col', class: i > 1 ? 'r' : null }, t(k))))),
    h('tbody', {}, rows.map((x) => h('tr', {}, h('td', { class: x.do === 'new' ? 'crr0' : 'crw' }, x.do === 'new' ? t('craft.new_white', { name: x.name, n: d.item.level }) : x.name), h('td', {}, t(x.do === 'new' ? 'craft.at_trade' : 'craft.at_exchange')), h('td', { class: 'r' }, craftCount(Math.round(x.times), lang)), h('td', { class: 'r' }, craftMoney(x.price, d.div, lang)), h('td', { class: 'r' }, cost(x.times * x.price)))),
      few.length ? h('tr', {}, h('td', { colspan: 4 }, t('craft.seldom', { names: few.map((x) => (x.do === 'new' ? t('craft.new', { name: x.name }) : x.name)).join(', ') })), h('td', { class: 'r' }, cost(rest))) : ''));
}

// craftNewOne: what another plain item costs is a guess that decides about the way, and only the player knows better.
function craftNewOne(d, w, cost) {
  const alone = d.new < 0, some = d.item.lines.length > 0 || alone;
  const fixed = d.item.lines.find((l) => l.fractured);
  return alone && craftWhite(d, w, cost) ? '' : alone ? h('section', { class: 'card crneu' }, h('span', {}, fixed ? t('craft.alone_fixed') : t('craft.alone')), h('button', { class: 'btn ter', 'data-k': 'alone', onclick: () => setCraft({ alone: false }) }, t(fixed ? 'craft.anew_fixed' : 'craft.not_alone')))
    : w.news >= 0.05 ? h('section', { class: 'card crneu' }, h('span', {}, t(w.news < 0.5 ? 'craft.needs_new_few' : 'craft.needs_new', { n: craftCount(Math.max(1, Math.round(w.news)), S.lang), kind: d.item.kind, sum: cost(w.news * d.new), all: cost(w.mean[1]) })), h('label', {}, h('input', { id: 'crnew', class: 'inp', type: 'number', min: 0, step: 'any', value: K.price ?? d.new, 'aria-label': t('craft.new_price'), oninput: (e) => { K.price = e.target.value; }, onchange: (e) => { K.price = null; setCraft({ new: Math.max(0, +e.target.value || 0) }); } }), t('craft.per_new')),
      some ? h('button', { class: 'btn ter', 'data-k': 'alone', onclick: () => setCraft({ alone: true }) }, t('craft.only_this')) : '') : '';
}

// craftShare is the share of all tries that are done for this much, from the costs of those that got there.
function craftShare(w, x) {
  const q = w.costs, n = q.length - 1;
  if (x < q[0]) return 0;
  if (x >= q[n]) return w.works;
  let i = 0;
  while (q[i + 1] <= x) i++;
  return w.works * (i + (q[i + 1] > q[i] ? (x - q[i]) / (q[i + 1] - q[i]) : 0)) / n;
}

// craftCurve draws how likely the goal is reached for how much, cost writes the amounts; under the mouse it says it in words.
function craftCurve(w, max, limit, cost) {
  const W = 640, H = 190, l = 46, r = 12, o = 10, u = 26;
  const X = (x) => l + (W - l - r) * Math.min(1, x / max);
  const Y = (p) => H - u - (H - o - u) * p;
  const make = (tag, attrs, text) => { const n = document.createElementNS('http://www.w3.org/2000/svg', tag); for (const k in attrs) n.setAttribute(k, attrs[k]); if (text !== undefined) n.textContent = text; return n; };
  const svg = make('svg', { viewBox: `0 0 ${W} ${H}`, role: 'img', 'aria-label': t('craft.curve') });
  for (const p of [0, 0.25, 0.5, 0.75, 1]) svg.append(make('line', { x1: l, x2: W - r, y1: Y(p), y2: Y(p), class: 'g' }), make('text', { x: l - 8, y: Y(p) + 4, 'text-anchor': 'end' }, p * 100 + ' %'));
  for (let i = 0; i <= 4; i++) svg.append(make('text', { x: X(max * i / 4), y: H - 6, 'text-anchor': i === 0 ? 'start' : i === 4 ? 'end' : 'middle' }, i ? cost(max * i / 4) : '0'));
  let line = '';
  for (let i = 0; i <= 160; i++) line += (i ? 'L' : 'M') + X(max * i / 160).toFixed(1) + ' ' + Y(craftShare(w, max * i / 160)).toFixed(1);
  svg.append(make('path', { d: line + `L${X(max)} ${Y(0)}L${l} ${Y(0)}Z`, class: 'f' }), make('path', { d: line, class: 'l' }));
  if (limit > 0) svg.append(make('line', { x1: X(limit), x2: X(limit), y1: Y(0), y2: Y(craftShare(w, limit)), class: 'm' }), make('circle', { cx: X(limit), cy: Y(craftShare(w, limit)), r: 5, class: 'm' }));
  const dot = make('circle', { r: 5, class: 'd', visibility: 'hidden' }), tip = h('div', { class: 'crtip', hidden: true });
  svg.append(dot);
  svg.onpointermove = (e) => {
    const at = svg.getBoundingClientRect(), x = Math.max(0, Math.min(1, ((e.clientX - at.left) / at.width * W - l) / (W - l - r))) * max, p = craftShare(w, x);
    tip.hidden = false;
    tip.textContent = t('craft.tip', { cost: cost(x), odds: craftOdds(p) });
    tip.style.left = Math.max(90, Math.min(at.width - 90, X(x) / W * at.width)) + 'px';
    tip.style.top = Y(p) / H * at.height + 'px';
    dot.setAttribute('cx', X(x)); dot.setAttribute('cy', Y(p)); dot.setAttribute('visibility', 'visible');
  };
  svg.onpointerleave = () => { tip.hidden = true; dot.setAttribute('visibility', 'hidden'); };
  return h('div', { class: 'crcurve' }, svg, tip);
}


// The way chosen, or the first where that one is not to be had any more.
const craftWayNow = (d) => { const w = craftWay(d); return w && w.next && w.path ? w : null; };

// craftSums is what counts for the click now, in figures: how likely it is, the share of this step in the average cost, and
// what comes after it (nixny, 31.12.: "step by step erwartungswert", "das man die chancen vor dem auge hat").
function craftSums(d, w, i) {
  const x = w.path[i], share = craftPart(w, x);
  const about = (ex) => craftAbout(ex, d.div, S.lang, w.mean[1]);
  if (x.do === 'new') return '';
  const one = (label, big, small) => h('div', {}, h('small', { class: 'crl' }, t(label)), h('strong', {}, big), h('small', {}, small));
  const odds = craftTry(w.path, i) ? '' : craftSure(x) ? one('craft.s_hit', t('craft.s_sure'), t('craft.s_sure_text')) : one('craft.s_hit', craftNth(x.hit), t('craft.s_hit_text', { odds: craftOdds(x.hit) }));
  const list = [odds, share ? one('craft.s_cost', about(x.cost), t('craft.s_cost_text')) : '', share && x.left > 0 ? one('craft.s_left', about(x.left), t('craft.s_left_text')) : ''].filter(Boolean);
  return list.length ? h('div', { class: 'crzahl crsums' }, list) : '';
}

// craftForks says what happens if a step works and if it does not. i: its place in the path; next: the number of the step after it.
// now: its odds stand above in figures.
function craftForks(d, w, path, i, next, now) {
  const x = path[i], goals = (x.gets || []).map((g) => d.goals[g]);
  if (x.do === 'new') return h('div', { class: 'craeste' }, h('div', { class: 'crast' }, ic('idee'), h('div', {}, h('p', {}, h('b', {}, t('craft.why_new'))), h('p', {}, t(w.dead && path === w.path && !i ? 'craft.new_dead' : w.kind === 'fast' ? 'craft.new_fast' : 'craft.y_new')))),
    craftFree(x) ? h('div', { class: 'crast' }, ic('nochmal'), h('div', {}, h('p', {}, h('b', {}, t('craft.b_no'))), h('p', {}, t('craft.b_miss', { list: craftNext(x) })))) : '');
  const lost = x.lose >= 0.005 ? h('p', { class: 'crsay0 warnt' }, t('craft.b_lose', { odds: craftOdds(x.lose) })) : '';
  if (!goals.length) {
    const first = craftTry(path, i), say = first ? (i ? t('craft.try_else') : t('craft.try_odds', { odds: craftOdds(w.hit[1]) })) : craftSure(x) ? t('craft.b_on', { n: next })
      : t('craft.prep_on', { odds: craftOdds(x.hit), n: next }) + ' ' + t('craft.prep_else', { name: x.again ? t('craft.k_again') : x.else ? craftStepName(x.else) : t('craft.k_stop') });
    return h('div', { class: 'craeste' }, h('div', { class: 'crast' }, ic('pfeil'), h('div', {}, h('p', {}, h('b', {}, t(first ? 'craft.try_first' : 'craft.prepares'))), h('p', {}, say))), lost);
  }
  const on = i === path.length - 1 ? t('craft.b_end') : t(goals.length > 1 ? 'craft.b_on_most' : 'craft.b_on', { n: next });
  const ok = h('div', { class: 'crast' }, ic('stern'), h('div', {}, h('p', {}, h('b', {}, t(craftSure(x) ? 'craft.b_sure' : 'craft.b_ok')), now || craftSure(x) ? '' : h('strong', {}, craftOdds(x.hit))),
    h('p', {}, goals.length === 1 ? t('craft.b_one') : x.wins > 1 ? t('craft.b_more', { n: x.wins }) : t('craft.b_any')), h('ul', {}, goals.map((g) => h('li', {}, modLine(craftLeast(g.text))))), h('p', {}, on)));
  const lose = lost || (x.else && x.else.do === 'new' || !d.goals.some((g) => g.have !== undefined) ? '' : h('p', { class: 'crsay0' }, t('craft.safe')));
  if (craftSure(x)) return h('div', { class: 'craeste' }, ok, lose);
  return h('div', { class: 'craeste' }, ok, h('div', { class: 'crast' }, ic('nochmal'), h('div', {}, h('p', {}, h('b', {}, t('craft.b_no')), now ? '' : h('strong', {}, craftOdds(1 - x.hit))),
    h('p', {}, craftFree(x) ? t('craft.b_miss', { list: craftNext(x) }) : x.again ? t('craft.b_again') : x.else ? (x.else.do === 'new' ? t('craft.b_new') : t('craft.b_else', { name: craftStepName(x.else) })) : t('craft.b_stop')))), lose);
}

// craftWhy is a reason, open to read.
const craftWhy = (title, ...say) => h('div', { class: 'crast crwarum' }, ic('idee'), h('div', {}, h('p', {}, h('b', {}, t(title))), h('p', {}, say.filter(Boolean).join(' '))));

// craftWhyWay says why Crew takes this way, against the others it has worked out.
function craftWhyWay(d, w, cost) {
  const fixed = d.new < 0 && d.item.lines.find((l) => l.fractured);
  const clicks = (x) => t('craft.n_clicks', { n: craftCount(x.steps, S.lang) });
  const sure = d.ways.filter((x) => x !== w && x.works >= 0.995), cheap = sure.find((x) => x.kind === 'cheap'), fast = sure.find((x) => x.kind === 'fast');
  const than = w.works < 0.995 ? null : w.kind === 'cheap' ? fast : cheap;
  return craftWhy('craft.why_way', t(w.kind === 'safe' && w.works < 0.995 ? 'craft.w_safe_once' : w.kind !== 'cheap' && (w.kind !== 'best' || d.ways.some((x) => x.kind === 'cheap')) ? 'craft.w_' + w.kind : d.new < 0 ? 'craft.w_cheap_this' : 'craft.w_cheap'), than ? t('craft.w_than', { way: t('craft.way_' + than.kind), cost: cost(than.mean[1]), clicks: clicks(than), cost2: cost(w.mean[1]), clicks2: clicks(w) }) : '',
    fixed ? t('craft.w_fixed', { name: fixed.text }) : '');
}

// craftTrack is the way from top to bottom: what is there, the click now with all there is to know, the later ones as lines
// to open, the end.
function craftTrack(d, w) {
  const money = (x) => craftMoney(x, d.div, S.lang), all = craftNeed(d).of, there = d.goals.filter((g) => g.have !== undefined), key = keyLabel(d.key);
  const dots = (n) => h('span', { class: 'crpkt', role: 'img', 'aria-label': t('craft.of', { n: Math.min(n, all), of: all }) }, Array.from({ length: all }, (_, i) => h('i', { class: i < n ? 'an' : null })));
  const fills = (path, i) => /^(exalt|augment)$/.test(path[i].do) && !(path[i].gets || []).length && !craftTry(path, i);
  // The reason stands there, nobody has to open it (nixny, 31.12.: "anzeigen warum er es so machen würde").
  const fixed = d.item.lines.find((l) => l.fractured);
  const why = (path, i) => craftWhy('craft.why_t', t(fills(path, i) ? 'craft.y_fill' : 'craft.y_' + path[i].do + (path === w.path && !i && path[i].do === 'chaos' && d.item.free.some((n) => n > 0) ? '_free' : '')), path === w.path && fixed && /^(chaos|annul|swap)$/.test(path[i].do) && !w.path.slice(0, i).some((x) => x.do === 'new') ? t('craft.y_fixed', { name: fixed.text }) : '');
  const hand = ([what, how]) => h('li', {}, h('div', {}, h('b', {}, what), how ? h('small', {}, how) : ''));
  const each = (x) => t(x.names.length > 1 && x.do !== 'new' ? 'craft.per_try_omen' : 'craft.per_try');
  const line = (path, i, nr) => {
    const x = path[i], own = path === w.path, id = (own ? 'a' : 'b') + i;
    return h('li', {}, h('i', { class: 'crnr' }, String(nr)), h('details', { class: 'crschritt', ...craftSect(own ? 'sect' : 'sub', id) },
      h('summary', { 'data-k': 'stage ' + id, onclick: craftTurn }, h('span', { class: 'crwas' }, h('b', { class: x.do === 'new' ? 'crr0' : 'crw' }, craftTitle(x)), h('small', {}, craftBrings(d, path, i))), h('span', { class: 'crmal' }, x.do === 'new' || !(x.gets || []).length ? '' : h('b', {}, craftSure(x) ? t('craft.b_sure') : craftOdds(x.hit)), h('small', {}, craftTimes(x)), craftPart(w, x) && x.do !== 'new' ? h('small', {}, t('craft.s_row', { cost: craftAbout(x.cost, d.div, S.lang, w.mean[1]) })) : ''), dots(x.have)),
      h('p', { class: 'crsay0' }, craftDoes(x), x.do === 'new' ? '' : ' ' + money(x.price) + ' ' + each(x) + '.', craftRare(x) ? ' ' + t('craft.times_why') : ''),
      h('div', { class: 'crzwei' }, h('ol', { class: 'crhand' }, craftHands(d, x).map(hand)), craftForks(d, w, path, i, nr + 1)), x.do === 'new' ? '' : why(path, i)));
  };
  // The player can tick a step off instead of copying the item, and take that back (nixny, 30.12.). Over the game there is no mouse for it.
  const done = Math.min(d.ticks || 0, w.path.length), x = w.path[done];
  // The next box stands almost where this one was: a double click ticks off one step, not two.
  const tick = (i, label) => h('input', { type: 'checkbox', class: 'crhak', 'data-k': 'tick ' + i, checked: i < done, disabled: CRAFT_OVER || !!K.d.wait, 'aria-label': label || null, onclick: (e) => { if (Math.abs(Date.now() - (K.ticked || 0)) < 500) e.preventDefault(); else K.ticked = Date.now(); }, onchange: () => { K.sect = ''; K.tick = i < done ? 'back' : 'on'; setCraft({ ticks: i < done ? i : i + 1, at: d.at }); } }), said = x && t(x.do === 'new' || craftSure(x) || !(x.gets || []).length ? 'craft.tick' : 'craft.tick_ok');
  const ticked = (i) => h('li', { class: 'abgehakt' }, h('i', { class: 'crnr' }, String(i + 1)), h('label', { class: 'crschon' }, tick(i), h('span', { class: 'crwas' }, h('b', {}, craftTitle(w.path[i])), h('small', {}, t('craft.ticked')))));
  const now = !x ? h('li', { class: 'jetzt' }, h('i', { class: 'crnr' }, ic('kopie')), h('section', { class: 'card' }, h('div', { class: 'crkopf' }, h('div', {}, h('h3', {}, t('craft.ticked_all')), h('p', {}, t('craft.ticked_all_text')))))) : h('li', { class: 'jetzt' + (x.do === 'new' ? ' neu' : '') }, h('i', { class: 'crnr' }, String(done + 1)), h('section', { class: 'card' }, h('p', { class: 'crjetzt' }, t('craft.now')),
    h('div', { class: 'crkopf' }, x.pic ? itemPic(x.pic, 'big') : '', h('div', {}, h('h3', { class: x.do === 'new' ? 'crr0' : 'crw' }, craftStepName(x)), x.do === 'new' ? h('p', { class: 'warnt' }, ic('warn', 's'), craftNewNote(w)) : h('p', {}, craftDoes(x))), h('div', { class: 'crpreis' }, h('b', {}, money(x.price)), x.do === 'new' ? '' : h('small', {}, each(x)), h('small', {}, craftTimes(x)))), craftSums(d, w, done),
    h('div', { class: 'crzwei' }, h('ol', { class: 'crhand' }, craftHands(d, x, true).map(hand), key || d.follow ? h('li', {}, h('div', {}, h('b', {}, h('kbd', {}, t('item.copy_key')), d.follow ? '' : h('kbd', {}, key)), h('small', {}, t(craftFree(x) ? 'craft.h_again_hit' : 'craft.h_again') + (d.follow ? '' : ' ' + t('craft.h_again_key'))))) : ''), craftForks(d, w, w.path, done, done + 2, true)), x.do === 'new' ? '' : why(w.path, done),
    CRAFT_OVER ? '' : h('label', { class: 'crab' }, tick(done, said + ': ' + craftStepName(x)), h('span', {}, h('b', {}, said), h('small', {}, t('craft.tick_text'))))));
  const end = () => h('li', { class: 'ziel' }, h('i', { class: 'crnr' }, ic('pokal')), h('div', { class: 'crschon' }, h('span', { class: 'crwas' }, h('b', {}, t(d.need && craftNeed(d).of < d.goals.length ? 'craft.end_any' : 'craft.end'))), dots(all)));
  const anew = w.path[0].do === 'new'; // what the item has counts for nothing on this way
  const track = h('ol', { class: 'crweg' }, there.length && !anew ? h('li', { class: 'fertig' }, h('i', { class: 'crnr' }, ic('check')), h('div', { class: 'crschon' }, h('span', { class: 'crwas' }, h('b', {}, t('craft.on_it')), h('small', {}, there.flatMap((g, i) => [i ? ' · ' : '', ...modLine(d.item.lines[g.have].text)]))), dots(craftNeed(d).have))) : '',
    w.path.slice(0, done).map((_, i) => ticked(i)), now, w.path.length > done + 1 ? h('li', { class: 'crdann' }, t('craft.then')) : '', w.path.slice(done + 1).map((_, i) => line(w.path, done + i + 1, done + i + 2)), end());
  const plan = [there.length && anew ? h('p', { class: 'crmerk' }, ic('idee'), h('span', {}, t('craft.old_stays', { n: craftNeed(d).have, of: all }))) : '', track];
  if (!w.fresh) return [plan];
  return [plan, h('section', { class: 'card crfalt crfresh' }, h('details', craftSect('sect', 'fresh'), h('summary', { 'data-k': 'fresh', onclick: craftTurn }, ic('nochmal', 's'), t('craft.fresh'), h('em', {}, t('craft.n_steps', { n: w.fresh.length }))),
    h('div', {}, h('p', { class: 'crsay0' }, t('craft.fresh_text')), h('ol', { class: 'crweg' }, w.fresh.map((_, i) => line(w.fresh, i, i + 1)), end()))))];
}

function craftPaidCard(d) {
  const x = d.demo ? null : craftPaid(d);
  return x ? h('section', { class: 'card crpaid' }, h('div', {}, h('small', {}, t('craft.spent')), h('b', {}, x.spent)), x.luck ? h('div', {}, h('small', {}, x.mean), h('b', { class: x.luck[0] }, x.luck[1])) : '', x.used.length ? h('p', {}, x.used.join(' · ')) : '', x.unseen ? h('p', {}, x.unseen) : '') : '';
}

// craftPolish: all goals are on it, so the values are next: what they cost with one Divine Orb after the other.
function craftPolish(d) {
  const list = (d.polish || []).filter((x) => x.have || x.cost > 0), cost = list.length ? craftColumn((list.find((x) => x.cost) || {}).cost || 0, d.div, S.lang) : null;
  if (!list.some((x) => !x.have)) return '';
  return h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('stern', 's'), t('craft.polish')), h('p', { class: 'crsay0' }, t('craft.polish_text')),
    h('table', { class: 'crbuy crcmp' }, h('thead', {}, h('tr', {}, ['craft.polish_to', 'craft.polish_hit', 'craft.polish_cost'].map((k, i) => h('th', { scope: 'col', class: i ? 'r' : null }, t(k))))),
      h('tbody', {}, list.map((x) => h('tr', {}, h('td', {}, h('b', {}, t('craft.polish_' + Math.round(x.least * 100)))), h('td', { class: 'r' }, x.have ? '–' : craftNth(x.hit)), h('td', { class: 'r' }, x.have ? t('craft.is_there') : h('b', {}, cost(x.cost))))))),
    h('p', { class: 'hlp' }, t('craft.polish_note')));
}

// craftLearnt says what Crew has counted of the player's own clicks.
function craftLearnt(c) {
  const n = (x) => x.toLocaleString(S.lang === 'de' ? 'de-DE' : 'en-US', { maximumFractionDigits: 0 });
  return h('p', { class: 'crsay0' }, h('b', {}, t('craft.learnt')), ' ', c && c.n ? t(c.weapon ? 'craft.learnt_weapon' : 'craft.learnt_other', { n: n(c.n), top: n(c.top), even: n(Math.round(c.even)) }) : t('craft.learnt_none'), ' ', t('craft.learnt_how'));
}

function craftPlanPage(d) {
  const n = craftNews(d), tries = d.tries, missed = d.news && d.news.missed; // of the item as it is now, before the older answer
  d = craftBefore(d); // what is being changed must not vanish from under the hand
  const say = (icon, key, vars, ...more) => h('section', { class: 'card crmsg' }, ic(icon), h('div', {}, h('b', {}, t('craft.' + key)), h('span', {}, t('craft.' + key + '_text', vars)), ...more));
  const news = !n ? '' : h('p', { class: 'crnews ' + n[0], role: 'status' }, ic(craftNewsSign(n[0])), h('span', {}, h('b', {}, n[1]), n[2], tries > 1 ? ' ' + t('craft.news_tries', { n: tries }) : '', missed && !d.done && d.ways ? h('small', { class: 'hlp' }, ' ' + t('craft.news_missed')) : ''));
  const paid = craftPaidCard(d);
  if (d.wait) return [news, paid, h('section', { class: 'card crmsg', role: 'status' }, ic('zeit'), h('div', {}, h('b', {}, t('craft.wait'))))];
  const w = craftWayNow(d), lang = S.lang;
  const key = keyLabel(d.key);
  if (d.done) return [news, paid, h('section', { class: 'card crmsg crgut' }, ic('check'), h('div', {}, h('b', {}, t('craft.done')), h('span', {}, t(d.need ? 'craft.done_any' : 'craft.done_text')), key || d.follow ? h('span', {}, t(d.follow ? 'craft.done_next' : 'craft.done_next_key', { key })) : '')), craftPolish(d)];
  if (d.err || !w) {
    const miss = d.goals.filter((g) => g.have === undefined).map((g) => craftText(g.text)).join(', ');
    return [news, paid, say('warn', 'e_' + (d.err || 'noway'), {}, d.err === 'hidden' && miss ? h('span', {}, t('craft.e_hidden_take', { names: miss })) : '', d.err === 'hidden' && (key || d.follow) ? h('p', { class: 'crkopier' }, h('kbd', {}, d.follow ? t('item.copy_key') : key), ' ', t('craft.h_after')) : ''), d.err === 'prices' ? h('button', { class: 'btn sec', onclick: () => setCraft({ again: true }) }, t('prices.again')) : '',
      d.new < 0 && d.err !== 'prices' ? h('button', { class: 'btn sec', 'data-k': 'alone', onclick: () => setCraft({ alone: false }) }, t('craft.not_alone')) : ''];
  }
  const cost = craftColumn(w.mean[1], d.div, lang); // one unit for all that this way costs
  const num = (label, big, small) => h('div', {}, h('small', { class: 'crl' }, t(label)), h('strong', {}, big), h('small', {}, small));
  const many = d.ways.length > 1; // all of them are there, and they say it all themselves (nixny, 30.12.: "alle wege immer anzeigen")
  const top = h('section', { class: 'card crkopfz' }, many && CRAFT_OVER ? '' : h('div', { class: 'crz' }, h('div', { class: 'crname' }, h('b', {}, t(many ? 'craft.ways_ask' : 'craft.w_one')), h('small', {}, t(many ? (d.ticks ? 'craft.ways_copy' : 'craft.ways_now') : 'craft.hint_one')))),
    many ? craftWays(d, w, cost)
      : h('div', { class: 'crzahl' }, num('craft.cost', cost(w.mean[1]), t(d.ticks ? 'craft.n_cost_copy' : 'craft.n_cost')), num('craft.clicks', craftCount(w.steps, lang), t('craft.n_clicks2')),
      w.works < 0.995 ? num('craft.l_odds', craftOdds(w.works), t('craft.n_works')) : d.limit > 0 && w.within !== undefined ? num('craft.l_odds', craftOdds(w.within), t('craft.n_within', { cost: cost(Math.max(0, d.limit - d.spent), true) })) : ''),
    h('p', { class: many && CRAFT_OVER ? 'crsay0' : 'crsay0 crglueck' }, many && w.works >= 0.995 && d.limit > 0 && w.within !== undefined ? t('craft.with_rest', { cost: cost(Math.max(0, d.limit - d.spent), true), odds: craftOdds(w.within) }) + ' ' : '', w.works < 0.995 ? t('craft.once', { odds: craftOdds(w.works) }) : t('craft.top_luck', { half: cost(w.half), bad: cost(w.bad) })), craftWhyWay(d, w, cost));
  const unsafe = d.way === 'safe' && w.kind !== 'safe' && d.goals.some((g) => g.have !== undefined) ? say('warn', 'no_safe') : '';
  const click = (w.path[d.ticks || 0] || { price: 0 }).price; // of the step that is next
  const over = click && d.limit > 0 && d.spent + click > d.limit ? h('section', { class: 'card crmsg crover' }, ic('warn'), h('div', {}, h('b', {}, t('craft.over')), h('span', {}, craftTooMuch(click, d.spent, d.limit, cost, d.div, lang))), h('button', { class: 'btn ter', 'data-k': 'limit', onclick: () => { K.sect = 'budget'; drawCrafting(); document.getElementById('crlimit').focus(); } }, t('craft.change_limit'))) : '';
  const anew = CRAFT_OVER || d.new < 0 ? craftNewOne(d, w, cost) : ''; // else it stands with what is to be bought
  const mind = h('p', { class: 'crmerk' }, ic('idee'), h('span', {}, t('craft.no_undo')));
  const [track, fresh] = craftTrack(d, w);
  const brief = d.brief && !CRAFT_OVER;
  return [news, paid, unsafe, top, craftWhite(d, w, cost), over, craftHow(d), ...(brief ? [...craftBrief(d, w), h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('muenzen', 's'), t('sim.buy')), craftBought(d, w))] : [track]), mind, anew, h('div', { class: 'crfalts' }, h('p', { class: 'crjetzt' }, t('craft.more_plan')), fresh || '', craftFolds(d, w, cost))];
}

// Of the parts that open only one is open at a time (nixny, 30.12.); K keeps which, for the page drawn anew. The steps for a new
// item lie inside a part and are a row of their own ("sub"). craftTurn: what was pressed stays where it is when one above it closes.
const craftSect = (row, id) => ({ 'data-row': row, 'data-id': id, open: K[row] === id });
function craftTurn(e) {
  e.preventDefault();
  const it = e.currentTarget.parentNode, y = it.getBoundingClientRect().top;
  craftOnly(it.getAttribute('data-row'), it.open ? '' : it.getAttribute('data-id'));
  loadBought();
  scrollBy({ top: it.getBoundingClientRect().top - y, behavior: 'instant' });
}
function craftOnly(row, id) {
  K[row] = id;
  for (const x of document.querySelectorAll('#main details[data-row="' + row + '"]')) x.open = x.getAttribute('data-id') === id;
}

// craftFolds is all that belongs to the plan but is not needed for the next click: closed, with its main figure in the row.
function craftFolds(d, w, cost) {
  const lang = S.lang;
  const fold = (id, icon, title, value, ...kids) => h('section', { class: 'card crfalt' }, h('details', craftSect('sect', id), h('summary', { 'data-k': 'fold ' + id, onclick: craftTurn }, ic(icon, 's'), t(title), h('em', {}, value)), h('div', {}, ...kids)));
  // The limit: the slider moves the mark on the curve at once, the app hears of it when it is let go.
  const max = Math.max(w.costs[45] || 0, w.half * 2, d.limit * 1.1, 10), limit = K.limit ?? d.limit, rest = (v) => Math.max(0, v - d.spent);
  const curve = h('div', {}), line = h('p', { class: 'crsay0' }), at = h('b', {});
  const show = (v) => {
    curve.replaceChildren(craftCurve(w, max, rest(v), cost));
    line.replaceChildren(v > 0 ? t(d.spent > 0 ? 'craft.with_rest' : 'craft.with_limit', { cost: cost(rest(v), true), odds: craftOdds(v === d.limit && w.within !== undefined ? w.within : craftShare(w, rest(v))) }) : t('craft.no_limit'));
    at.textContent = v > 0 ? cost(v, true) : t('craft.none');
  };
  show(limit);
  const budget = fold('budget', 'muenzen', 'craft.budget', d.limit > 0 ? craftSpent(d.spent, craftOf(cost(d.spent, true), cost(d.limit, true))) : t('craft.f_nolimit'), line, curve,
    h('div', { class: 'crrange' }, h('span', {}, t('craft.limit')), h('input', { id: 'crlimit', type: 'range', min: 0, max: Math.ceil(max), step: Math.max(1, Math.round(max / 100)), value: limit, 'aria-label': t('craft.limit'),
      oninput: (e) => { K.limit = +e.target.value; show(K.limit); }, onchange: (e) => { K.limit = null; setCraft({ limit: +e.target.value }); } }), at),
    h('p', { class: 'hlp' }, w.works < 0.995 ? t('craft.once', { odds: craftOdds(w.works) }) : t('craft.luck', { half: cost(w.half), bad: cost(w.bad) })), h('p', { class: 'hlp' }, t('craft.trade_tip')),
    d.spent > 0 || d.limit > 0 ? h('div', { class: 'setrow' }, h('div', {}, h('b', {}, t('craft.spent')), h('small', {}, t(d.follow || d.auto && !d.key ? 'craft.spent_auto' : d.key ? 'craft.spent_text' : d.overlay ? 'item.card_off' : 'item.over_off'))),
      h('label', { class: 'crausg' }, h('input', { id: 'crspent', class: 'inp', type: 'number', min: 0, step: 'any', value: K.paid ?? Math.round(d.spent * 10) / 10, 'aria-label': t('craft.spent'), oninput: (e) => { K.paid = e.target.value; }, onchange: (e) => { K.paid = null; setCraft({ spent: Math.max(0, +e.target.value || 0) }); } }), 'Ex'), d.spent > 0 ? h('button', { class: 'btn ter', onclick: () => setCraft({ spent: 0 }) }, t('craft.spent_reset')) : '') : '');
  // What to buy was a step of its own (nixny, 30.12.: "einkaufen würde ich weg machen nicht?").
  const list = fold('buy', 'muenzen', 'craft.buy', cost(w.mean[1]), h('p', { class: 'crsay0' }, t('craft.b_half')), craftTable(d, w, cost), h('p', { class: 'hlp' }, t('craft.buy_where')), CRAFT_OVER || d.new < 0 ? '' : craftNewOne(d, w, cost));
  const tell = (key, vars) => h('p', { class: 'crsay0' }, h('b', {}, t(key)), ' ', t(key + '_text', vars));
  const sure = fold('sure', 'idee', 'craft.sure', t('craft.f_sure'), h('p', { class: 'crsay0' }, h('b', {}, t('craft.sure_prices')), ' ', t('craft.sure_prices_text', { time: time(d.hour), league: d.league }), ' ', t('craft.sure_new')), tell('craft.sure_rules'), tell('craft.sure_odds', { cost: cost(w.mean[1]), low: cost(w.mean[0]), high: cost(w.mean[2]) }), craftLearnt(d.counted), tell('craft.sure_left'), tell('craft.sure_worth'));
  const more = CRAFT_OVER || d.brief ? [] : [w.ranks && !d.ticks ? fold('ranks', 'stufe', 'sim.compare', t('sim.compare_em'), h('p', { class: 'crsay0' }, t('sim.compare_text')), craftCompare(w.ranks, d.div)) : '', fold('bought', 'suche', 'sim.buy', t('sim.buy_em'), craftBought(d, w))];
  return [...more, list, budget, sure];
}

function drawCrafting() {
  if (K.down) { K.later = true; return; } // a button drawn anew under the finger never gets its click
  if (CRAFT_OVER) return drawOver();
  const d = K.d, key = d && keyLabel(d.key);
  if (!d) return draw(head(t('craft.lead')));
  const list = document.getElementById('crmods'), top = list ? list.scrollTop : 0, at = list && K.own ? list.getBoundingClientRect().top : null, from = K.tick ? craftFrom(d) : null;
  const stay = simKeep(), down = window.scrollY;
  const sample = h('button', { class: 'btn ter', onclick: () => { K.step = 3; setCraft({ demo: true }); } }, t('item.try'));
  const page = K.step === 1 || !d.item ? craftItemPage(d) : K.step === 2 ? craftWishPage(d) : K.step === 4 ? simPage() : [h('div', { class: 'crplan' + (d.wait ? ' crbusy' : ''), 'aria-busy': d.wait ? 'true' : null }, craftPlanPage(d))];
  draw(head(d.demo ? t('craft.demo') : t('craft.lead'), false, (d.auto || key) && d.item && K.step < 3 ? h('div', { class: 'tasten' }, h('kbd', {}, d.auto ? t('item.copy_key') : key), t(d.auto ? 'craft.copy_over' : 'craft.key_over')) : '', d.demo ? '' : sample), craftSteps(d), K.step === 4 ? '' : craftPin(d), ...page,
    d.item ? h('p', { class: 'fuss' }, t(d.auto ? 'item.once_auto' : key ? 'item.once' : 'item.once_none') + ' ' + t('tools.ggg')) : foot());
  craftHold(down);
  stay();
  const now = document.getElementById('crmods');
  if (now) now.scrollTop = top;
  if (now && at !== null) scrollBy({ top: now.getBoundingClientRect().top - at, behavior: 'instant' }); // the build's list above it grows with every goal
  if (from !== null) craftStay(from);
  if (!d.wait) K.tick = '';
}
// craftHold: a page that got shorter within a step keeps its length as far as it is scrolled, so what was pressed stays under the pointer.
function craftHold(down) {
  const same = K.drawn === K.step, el = document.querySelector('#main>.ap');
  K.drawn = K.step;
  if (!el || !(down > 0)) return;
  el.style.minHeight = '';
  const less = down + innerHeight - document.documentElement.scrollHeight;
  if (same && less > 0) el.style.minHeight = Math.ceil(el.offsetHeight + less) + 'px';
  if (same && window.scrollY !== down) scrollTo({ top: down, behavior: 'instant' });
}
// craftFrom and craftStay: ticked off, the next box is where the one before was, under the pointer, and a step taken back opens
// in its own place; but the head of the step is always to be seen (nixny, 30.12.). It holds until the plan is worked out.
for (const ev of ['pointerdown', 'keydown']) window.addEventListener(ev, (e) => { K.own = !!(e.target.closest && e.target.closest('.crmehr>div')); }, true); // K.own: the last click was in "Choose yourself"
const craftTick = () => document.querySelector('#main .crab') || document.querySelector('#main .jetzt');
function craftFrom(d) {
  const was = K.tick === 'back' ? document.querySelectorAll('#main .abgehakt')[d.ticks || 0] : craftTick();
  return was ? was.getBoundingClientRect().top : null;
}
function craftStay(y) {
  const now = document.querySelector('#main .jetzt'), at = K.tick === 'back' ? now : craftTick();
  if (now) scrollBy({ top: Math.min(at.getBoundingClientRect().top - y, now.getBoundingClientRect().top - 12), behavior: 'instant' });
  K.tick = 'on';
}

for (const ev of ['pointerdown', 'pointerup', 'pointercancel']) window.addEventListener(ev, () => {
  K.down = ev === 'pointerdown';
  if (!K.down && K.later) setTimeout(() => { K.later = false; drawCrafting(); }); // after the click it belongs to
}, true);

// ── Over the game ──

const O = { row: 0, n: -1 };
function drawOver() {
  const d = K.d;
  if (!d || !d.item) return;
  const key = (k, text) => h('span', {}, h('kbd', {}, k), t(text)), it = d.item, own = O.keys !== false;
  draw(h('div', { class: 'crkopfo' }, h('b', { class: 'crr' + it.rarity }, craftCalled(it)), h('small', {}, t('craft.s2_have', { n: craftNeed(d).have, of: craftNeed(d).of }))),
    h('div', { class: 'crplan' + (d.wait ? ' crbusy' : '') }, craftPlanPage(d)),
    h('div', { class: 'crtasten' }, own ? key('↑ ↓', 'craft.g_part') : d.auto || d.key ? h('span', {}, t('craft.g_back', { key: d.auto ? t('item.copy_key') : keyLabel(d.key) })) : '', own && d.ways && d.ways.length > 1 ? key('← →', 'craft.g_way') : '', own ? key('Enter', 'craft.g_trade') : '', key('Esc', 'craft.g_close')));
  craftMark();
}
// The keys go through what is open now and the parts that can be opened; the one they are on is open.
// craftEnd is how far down in the plan the lower edge of a part is.
function craftEnd(el) {
  let y = el.offsetHeight;
  for (let x = el; x && x.id !== 'main'; x = x.offsetParent) y += x.offsetTop;
  return y;
}
// The first step has a second stop where it does not fit above the line with the keys: its end.
function craftRows() {
  const now = document.querySelector('#main .jetzt'), main = document.getElementById('main'), bar = document.querySelector('#main .crtasten');
  const low = now && bar && craftEnd(now) > main.clientHeight - bar.offsetHeight;
  return [now, low && now, ...document.querySelectorAll('#main details[data-row="sect"]')].filter(Boolean);
}
function craftMark() {
  const rows = craftRows(), at = rows[O.row], main = document.getElementById('main');
  if (!at) return;
  const step = at === rows[0];
  craftOnly('sect', step ? '' : at.getAttribute('data-id'));
  for (const x of rows) (x.closest('.crfalt') || x).classList.toggle('dran', x === at); // the whole card, not the part inside it
  if (!step) at.scrollIntoView({ block: 'center' });
  else main.scrollTop = O.row ? craftEnd(at) + 12 - main.clientHeight + document.querySelector('#main .crtasten').offsetHeight : 0;
}
function overStart() {
  document.documentElement.classList.remove('cw-wait');
  document.documentElement.classList.add('ueber');
  overKeys();
}
async function overKeys() {
  const x = await api('GET', '/api/craft/over?rows=' + (K.d && K.d.item ? Math.max(1, craftRows().length) : 0));
  if (!x.error) {
    // Smaller than this nobody can read it, however small the cards are; what does not fit is scrolled to.
    const z = String(Math.min(Math.max(0.85, x.size / 100), innerWidth / 560));
    document.documentElement.style.setProperty('zoom', z);
    document.documentElement.style.setProperty('--z', z); // heights in vh grow with the zoom
    document.getElementById('main').style.opacity = String(x.opacity / 100);
    if (x.keys !== O.keys) { O.keys = x.keys; if (K.d) drawCrafting(); } // the game has them: the line says how they come back
    if (x.n !== O.n) { O.n = x.n; loadCrafting(); }
    if (x.row !== O.row) { O.row = x.row; craftMark(); }
  }
  setTimeout(overKeys, 80);
}
