// The window "Crafting" (crafthelp.go): which item, what is wanted on it, and the ways there with their costs. The key in
// the game shows its item here as well; the card in the overlay follows what is chosen here.
'use strict';

const K = { d: null, choices: [], of: '', find: '', kind: '', build: true, side: '', open: true, base: '', bases: null, asked: 0, soon: 0, limit: null };
// Filters by what a modifier is about, by the tags of the game's files.
const CRAFT_TAGS = { damage: ['damage'], speed: ['speed'], critical: ['critical'], life: ['life'], mana: ['mana'], resist: ['resistance'], defence: ['defences', 'armour', 'evasion', 'energy_shield'],
  attribute: ['attribute'], fire: ['fire'], cold: ['cold'], lightning: ['lightning'], chaos: ['chaos'], physical: ['physical'], caster: ['caster'], minion: ['minion'] };
const craftFold = (s) => s.toLowerCase().replace(/ä/g, 'a').replace(/ö/g, 'o').replace(/ü/g, 'u').replace(/ß/g, 'ss').replace(/[^a-z0-9% ]+/g, ' ');
const craftClass = (c) => S.dict['craft.c.' + c] || c;

async function loadCrafting() {
  const d = await api('GET', '/api/craft');
  if (!d.error) craftGot(d);
}

// craftGot takes an answer of the app; while it still works something out, it is asked again soon.
async function craftGot(d) {
  const same = JSON.stringify(d) === JSON.stringify(K.d);
  const other = !K.d || !K.d.item || !d.item || K.d.item.base !== d.item.base;
  K.d = d;
  if (other) K.find = K.kind = K.side = ''; // the filters were for another kind of item
  if (d.ways && d.ways.length) K.last = d;
  const of = d.item ? JSON.stringify([S.items, d.item.base, d.item.level, d.item.lines.filter((l) => l.fractured)]) : '';
  if (of !== K.of) {
    K.of = of;
    K.open = !d.goals.length; // where goals are chosen already, they and the ways come first
    K.choices = [];
    if (of) {
      const c = await api('GET', '/api/craft/choices');
      if (K.of !== of) return;
      const rank = (x) => (x.build ? 0 : x.from === 'bone' ? 3 : x.from ? 2 : 1); // what the build has comes first
      K.build = (c.choices || []).some((x) => x.build) && !d.goals.length;
      K.choices = (c.choices || []).map((x) => ({ ...x, fold: craftFold(x.find) })).sort((a, b) => rank(a) - rank(b) || !!a.suffix - !!b.suffix);
    }
  }
  if (!same) drawCrafting(); // the window asks every two seconds: what is typed or open stays
  clearTimeout(K.soon);
  if (K.d.wait) K.soon = setTimeout(loadCrafting, 250);
}

async function setCraft(change) {
  const d = await api('POST', '/api/craft', change);
  if (d.error) return msg(t('err.' + d.error), true);
  craftGot(d);
}
const craftIDs = () => K.d.goals.map((g) => g.id);

function takeBase(base) {
  K.base = '';
  K.bases = null;
  K.find = K.kind = K.side = '';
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

function craftItemCard(d) {
  const it = d.item;
  const field = h('input', { id: 'crbase', class: 'inp', type: 'search', autocomplete: 'off', spellcheck: 'false', placeholder: t(it ? 'craft.find_base' : 'craft.find_first'), 'aria-label': t(it ? 'craft.find_base' : 'craft.find_first'), value: K.base,
    oninput: (e) => findBase(e.target.value),
    onkeydown: (e) => { if (e.key === 'Enter' && K.bases && K.bases.length) takeBase(K.bases[0].base); },
    onpaste: (e) => { const text = e.clipboardData.getData('text'); if (text.trim().includes('\n')) { e.preventDefault(); K.base = ''; K.bases = null; setCraft({ text }); } } }); // a whole item
  const found = !K.bases ? '' : h('div', { class: 'crlist kurz' }, K.bases.length ? K.bases.map((b) => h('button', { type: 'button', 'data-k': 'base ' + b.base, onclick: () => takeBase(b.base) }, h('span', {}, b.name), h('small', {}, craftClass(b.class)))) : h('p', { class: 'hlp' }, t('item.unnamed')));
  return card('amboss', t('craft.item'),
    it ? h('div', { class: 'critem' }, h('div', {}, h('b', {}, it.name || it.kind), h('small', {}, [it.name && it.kind, craftClass(it.class), t('craft.rarity' + it.rarity)].filter(Boolean).join(' · '))),
      h('label', {}, h('small', {}, t('craft.level_label')), h('input', { id: 'crlevel', class: 'inp', type: 'number', min: 1, max: 100, value: it.level, disabled: it.lines.length > 0, onchange: (e) => setCraft({ base: it.base, level: Math.max(1, Math.min(100, Math.round(+e.target.value) || 82)) }) }))) : '',
    it && it.lines.length ? h('ul', { class: 'crhas' }, it.lines.map((l) => h('li', { class: l.goal ? 'da' : l.bad ? 'stoert' : null }, l.goal ? ic('check') : l.bad ? ic('warn') : h('i', { class: 'crp' }), h('span', {}, l.text), h('small', {}, l.bad ? t('craft.in_way') : [l.fractured && t('craft.fractured'), l.of > 1 && t('craft.tier', { n: l.tier, of: l.of })].filter(Boolean).join(' · '))))) : '',
    h('div', { class: 'tbar' }, field), found, h('p', { class: 'hlp' }, t('craft.paste')));
}

function craftGoalCard(d) {
  const it = d.item, chosen = craftIDs();
  const left = (suffix) => it.slots[suffix ? 1 : 0] - d.goals.filter((g) => !!g.suffix === suffix).length;
  const goal = (g) => {
    const c = K.choices.find((x) => x.tiers.some((y) => y.id === g.id)), tiers = c ? c.tiers.filter((y) => y.level <= it.level || y.id === g.id) : []; // also one the item is too low for, or another would seem to be chosen
    return h('div', { class: 'crgoal' + (g.have !== undefined ? ' da' : '') }, g.have !== undefined ? ic('check') : h('i', { class: 'cro' }),
      tiers.length > 1 ? h('div', {}, h('span', {}, craftText(g.text)), h('select', { class: 'inp', 'aria-label': t('craft.tier_of', { name: craftText(g.text) }), 'data-k': 'tier ' + c.tiers[0].id, onchange: (e) => setCraft({ goals: chosen.map((id) => (id === g.id ? e.target.value : id)) }) },
        tiers.map((y) => h('option', { value: y.id, selected: y.id === g.id }, craftTier(c.tiers.indexOf(y) + 1, y.text) + (y.level > it.level ? ' · ' + t('craft.why_level') : ''))))) : h('span', {}, craftText(g.text)),
      h('button', { type: 'button', class: 'crx', 'data-k': 'rm ' + (c ? c.tiers[0].id : g.id), 'aria-label': t('craft.remove', { name: craftText(g.text) }), onclick: () => setCraft({ goals: chosen.filter((id) => id !== g.id) }) }, ic('x')));
  };
  const tag = CRAFT_TAGS[K.kind], shown = K.choices.filter((c) => craftFits(c) && (!tag || (c.tags || []).some((x) => tag.includes(x))) && (!K.side || !!c.suffix === (K.side === 's')) && (!K.build || K.find || c.build));
  const chip = (id, key, on, press) => h('button', { type: 'button', 'data-k': 'chip ' + id, 'aria-pressed': String(on), onclick: () => { press(); drawCrafting(); } }, t(key));
  const pick = (c) => {
    const mine = c.tiers.find((y) => chosen.includes(y.id)), open = c.tiers.filter((y) => y.level <= it.level);
    const full = !mine && (chosen.length >= 6 || left(!!c.suffix) <= 0), why = c.why ? 'craft.why_' + c.why : full ? 'craft.why_full' : '';
    return h('button', { type: 'button', 'data-k': 'mod ' + c.tiers[0].id, 'aria-pressed': String(!!mine), disabled: !!why, onclick: () => setCraft({ goals: mine ? chosen.filter((id) => id !== mine.id) : [...chosen, c.build || open[Math.min(open.length - 1, open.length > 4 ? 2 : open.length > 2 ? 1 : 0)].id] }) },
      h('span', {}, mine || c.build ? craftLeast((mine || c.tiers.find((y) => y.id === c.build)).text) : craftText((open[0] || c.tiers[0]).text)), h('small', {}, t(c.suffix ? 'craft.suffix' : 'craft.prefix'), h('br'), why ? t(why) : c.from ? t('craft.from_' + c.from) : t(c.tiers.length > 1 ? 'craft.tiers' : 'craft.tiers1', { n: c.tiers.length })));
  };
  return card('stern', t('craft.want'),
    d.goals.length ? h('div', {}, d.goals.map(goal)) : h('p', { class: 'crsay0' }, t('craft.want_none')),
    d.goals.length ? h('button', { type: 'button', class: 'btn ter crmore', 'data-k': 'more', 'aria-expanded': String(K.open), onclick: () => { K.open = !K.open; drawCrafting(); } }, t(K.open ? 'craft.less' : 'craft.more')) : '',
    ...(K.open || !d.goals.length ? [h('div', { class: 'tbar' }, h('input', { id: 'crfind', class: 'inp', type: 'search', autocomplete: 'off', placeholder: t('craft.find_mod'), 'aria-label': t('craft.find_mod'), value: K.find, oninput: (e) => { K.find = e.target.value; drawCrafting(); } })),
    h('div', { class: 'crchips', role: 'group', 'aria-label': t('craft.filter') }, K.choices.some((c) => c.build) ? chip('build', 'craft.build', K.build, () => { K.build = !K.build; }) : '', chip('p', 'craft.prefix', K.side === 'p', () => { K.side = K.side === 'p' ? '' : 'p'; }), chip('s', 'craft.suffix', K.side === 's', () => { K.side = K.side === 's' ? '' : 's'; }),
      Object.entries(CRAFT_TAGS).filter(([, tags]) => K.choices.some((c) => (c.tags || []).some((x) => tags.includes(x)))).map(([id]) => chip(id, 'craft.t_' + id, K.kind === id, () => { K.kind = K.kind === id ? '' : id; }))),
    h('p', { class: 'hlp' }, t('craft.found', { n: shown.length, of: K.choices.length })),
    h('div', { class: 'crlist', id: 'crmods' }, shown.map(pick))] : []));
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

// craftAxis writes an amount below the curve, all in the unit of the largest.
const craftAxis = (x, max, div) => (div > 0 && max >= div ? craftCount(x / div, S.lang) + ' Div' : craftCount(x, S.lang) + ' Ex');

// craftCurve draws how likely the goal is reached for how much; under the mouse it says it in words.
function craftCurve(w, max, limit, div) {
  const W = 640, H = 190, l = 46, r = 12, o = 10, u = 26;
  const X = (x) => l + (W - l - r) * Math.min(1, x / max);
  const Y = (p) => H - u - (H - o - u) * p;
  const make = (tag, attrs, text) => { const n = document.createElementNS('http://www.w3.org/2000/svg', tag); for (const k in attrs) n.setAttribute(k, attrs[k]); if (text !== undefined) n.textContent = text; return n; };
  const svg = make('svg', { viewBox: `0 0 ${W} ${H}`, role: 'img', 'aria-label': t('craft.curve') });
  for (const p of [0, 0.25, 0.5, 0.75, 1]) svg.append(make('line', { x1: l, x2: W - r, y1: Y(p), y2: Y(p), class: 'g' }), make('text', { x: l - 8, y: Y(p) + 4, 'text-anchor': 'end' }, p * 100 + ' %'));
  for (let i = 0; i <= 4; i++) svg.append(make('text', { x: X(max * i / 4), y: H - 6, 'text-anchor': i === 0 ? 'start' : i === 4 ? 'end' : 'middle' }, i ? craftAxis(max * i / 4, max, div) : '0'));
  let line = '';
  for (let i = 0; i <= 160; i++) line += (i ? 'L' : 'M') + X(max * i / 160).toFixed(1) + ' ' + Y(craftShare(w, max * i / 160)).toFixed(1);
  svg.append(make('path', { d: line + `L${X(max)} ${Y(0)}L${l} ${Y(0)}Z`, class: 'f' }), make('path', { d: line, class: 'l' }));
  if (limit > 0) svg.append(make('line', { x1: X(limit), x2: X(limit), y1: Y(0), y2: Y(craftShare(w, limit)), class: 'm' }), make('circle', { cx: X(limit), cy: Y(craftShare(w, limit)), r: 5, class: 'm' }));
  const dot = make('circle', { r: 5, class: 'd', visibility: 'hidden' }), tip = h('div', { class: 'crtip', hidden: true });
  svg.append(dot);
  svg.onpointermove = (e) => {
    const at = svg.getBoundingClientRect(), x = Math.max(0, Math.min(1, ((e.clientX - at.left) / at.width * W - l) / (W - l - r))) * max, p = craftShare(w, x);
    tip.hidden = false;
    tip.textContent = t('craft.tip', { cost: craftMoney(x, div, S.lang), odds: craftOdds(p) });
    tip.style.left = Math.max(90, Math.min(at.width - 90, X(x) / W * at.width)) + 'px';
    tip.style.top = Y(p) / H * at.height + 'px';
    dot.setAttribute('cx', X(x)); dot.setAttribute('cy', Y(p)); dot.setAttribute('visibility', 'visible');
  };
  svg.onpointerleave = () => { tip.hidden = true; dot.setAttribute('visibility', 'hidden'); };
  return h('div', { class: 'crcurve' }, svg, tip);
}

function craftAnswer(d) {
  // While a changed plan is worked out, the answer before stays, paler: what is being changed must not vanish from under the hand.
  if (d.wait && K.last && d.item && K.last.item.base === d.item.base) d = { ...K.last, limit: d.limit, spent: d.spent, new: d.new, way: d.way, done: false, err: '', wait: false };
  const say = (icon, key, vars) => h('section', { class: 'card crmsg' }, ic(icon), h('div', {}, h('b', {}, t('craft.' + key)), h('span', {}, t('craft.' + key + '_text', vars))));
  if (d.wait) return [h('section', { class: 'card crmsg', role: 'status' }, ic('zeit'), h('div', {}, h('b', {}, t('craft.wait'))))];
  if (d.done) return [say('check', 'done')];
  if (d.err === 'goals') return [say('stern', 'start')];
  if (d.err || !d.ways || !d.ways.length || !d.ways[0].next) return [say('warn', 'e_' + (d.err || 'noway')), d.err === 'prices' ? h('button', { class: 'btn sec', onclick: () => setCraft({ again: true }) }, t('prices.again')) : ''];
  const lang = S.lang, w = d.ways.find((x) => x.kind === d.way) || d.ways[0], n = w.next;
  const about = (x) => craftAbout(x, d.div, lang);
  const money = (x) => craftMoney(x, d.div, lang);
  const cost = craftColumn(w.mean[1], d.div, lang); // one unit for all of them
  const ways = h('div', { class: 'crpick', role: 'group', 'aria-label': t('craft.ways') }, d.ways.map((x) => h('button', { type: 'button', 'data-k': 'way ' + x.kind, 'aria-pressed': String(x === w), onclick: () => setCraft({ way: x.kind }) },
    h('b', {}, t('craft.way_' + x.kind)), h('strong', {}, cost(x.mean[1])), h('small', {}, x.works < 0.995 ? h('b', {}, t('craft.hit', { odds: craftOdds(x.works) })) : t('craft.n_clicks', { n: craftCount(x.steps, lang) })), h('small', {}, t('craft.hint_' + x.kind)))));
  const next = card('pfeil', t('craft.next'), h('div', { class: 'crdo' }, n.pic ? itemPic(n.pic, 'big') : '', h('div', {}, h('h3', {}, craftStepName(n) + ' · ' + money(n.price).replace(' ', '\u00a0')),
    n.do !== 'new' && n.names.length > 1 ? h('p', {}, t('craft.omens', { names: n.names.slice(1).join(t('craft.and')) })) : '', h('p', {}, craftStepNote(w))),
    n.do !== 'new' && w.hit[1] >= 0.0005 && !craftPrepares(w) ? h('div', { class: 'crhit' }, h('b', {}, craftOdds(w.hit[1])), h('small', {}, t('craft.hit_long'))) : ''));
  // The limit: the slider moves the mark on the curve at once, the app hears of it when it is let go.
  const max = Math.max(w.costs[45] || 0, w.half * 2, d.limit * 1.1, 10), limit = K.limit ?? d.limit, rest = (v) => Math.max(0, v - d.spent);
  const curve = h('div', {}), line = h('p', { class: 'crsay0' }), at = h('b', {});
  const show = (v) => {
    curve.replaceChildren(craftCurve(w, max, rest(v), d.div));
    line.replaceChildren(v > 0 ? t(d.spent > 0 ? 'craft.with_rest' : 'craft.with_limit', { cost: money(rest(v)), odds: craftOdds(v === d.limit && w.within !== undefined ? w.within : craftShare(w, rest(v))) }) : t('craft.no_limit'));
    at.textContent = v > 0 ? money(v) : t('craft.none');
  };
  show(limit);
  const costs = card('muenzen', t('craft.budget'), line, curve,
    h('div', { class: 'crrange' }, h('span', {}, t('craft.limit')), h('input', { id: 'crlimit', type: 'range', min: 0, max: Math.ceil(max), step: Math.max(1, Math.round(max / 100)), value: limit, 'aria-label': t('craft.limit'),
      oninput: (e) => { K.limit = +e.target.value; show(K.limit); }, onchange: (e) => { K.limit = null; setCraft({ limit: +e.target.value }); } }), at),
    h('p', { class: 'hlp' }, w.works < 0.995 ? t('craft.once', { odds: craftOdds(w.works) }) : t('craft.luck', { half: about(w.half), bad: about(w.bad) })),
    d.spent > 0 ? h('div', { class: 'setrow' }, h('div', {}, h('b', {}, t('craft.spent') + ': ' + money(d.spent)), h('small', {}, t('craft.spent_text'))), h('button', { class: 'btn ter', onclick: () => setCraft({ spent: 0 }) }, t('craft.spent_reset'))) : '');
  const rows = w.buy.filter((x) => x.times * x.price >= 0.5), few = w.buy.reduce((s, x) => s + x.times * x.price, 0) - rows.reduce((s, x) => s + x.times * x.price, 0);
  const list = card('kopie', t('craft.buy'), h('table', { class: 'crbuy' }, h('thead', {}, h('tr', {}, ['craft.what', 'craft.count', 'craft.each', 'craft.sum'].map((k, i) => h('th', { scope: 'col', class: i ? 'r' : null }, t(k))))),
    h('tbody', {}, rows.map((x) => h('tr', {}, h('td', {}, x.do === 'new' ? t('craft.new', { name: x.name }) : x.name), h('td', { class: 'r' }, x.times < 0.5 ? t('craft.seldom') : craftCount(Math.round(x.times), lang)), h('td', { class: 'r' }, money(x.price)), h('td', { class: 'r' }, about(x.times * x.price)))),
      few >= 0.5 ? h('tr', {}, h('td', { colspan: 3 }, t('craft.rest')), h('td', { class: 'r' }, about(few))) : '')),
    h('div', { class: 'setrow' }, h('div', {}, h('b', {}, t('craft.new_price')), h('small', {}, t('craft.new_price_text'))), h('input', { id: 'crnew', class: 'inp', type: 'number', min: 0, step: 'any', value: d.new, 'aria-label': t('craft.new_price'), onchange: (e) => setCraft({ new: Math.max(0, +e.target.value || 0) }) })));
  const sure = card('idee', t('craft.sure'), h('p', { class: 'crsay0' }, h('b', {}, t('craft.sure_prices')), ' ', t('craft.sure_prices_text', { time: time(d.hour), league: d.league })), h('p', { class: 'crsay0' }, h('b', {}, t('craft.sure_rules')), ' ', t('craft.sure_rules_text')),
    h('p', { class: 'crsay0' }, h('b', {}, t('craft.sure_odds')), ' ', t('craft.sure_odds_text', { cost: about(w.mean[1]), low: about(w.mean[0]), high: about(w.mean[2]) })), h('p', { class: 'crsay0' }, h('b', {}, t('craft.sure_worth')), ' ', t('craft.sure_worth_text')));
  return [ways, next, costs, list, sure];
}

function drawCrafting() {
  const d = K.d, key = d && keyLabel(d.key);
  if (!d) return draw(head(t('craft.lead')));
  const list = document.getElementById('crmods'), top = list ? list.scrollTop : 0;
  const sample = h('button', { class: 'btn ter', onclick: () => setCraft({ demo: true }) }, t('item.try'));
  if (!d.item) {
    const step = (sign, title, text) => h('li', {}, h('span', { class: 'wt' }, sign), h('b', {}, t(title)), h('small', {}, t(text)));
    draw(head(t('craft.lead'), false, sample), h('section', { class: 'card buehne' }, h('ol', { class: 'wege' }, step(ic('suche'), 'craft.way1', 'craft.way1_text'), step(h('kbd', {}, key || t('craft.no_key')), 'craft.way2', key ? 'craft.way2_text' : 'craft.no_key_text'), step(ic('amboss'), 'craft.way3', d.overlay ? 'craft.way3_text' : 'craft.way3_off')),
      h('p', { class: 'hlp' }, t('item.once') + (S.mac ? ' ' + t('craft.mac') : ''))), craftItemCard(d), foot());
  } else {
    draw(head(d.demo ? t('craft.demo') : t('craft.lead'), false, key ? h('div', { class: 'tasten' }, h('kbd', {}, key), t('craft.key_over')) : '', d.demo ? '' : sample),
      h('div', { class: 'crgrid' }, h('div', {}, craftItemCard(d), craftGoalCard(d)), h('div', { class: d.wait ? 'crbusy' : null, 'aria-busy': d.wait ? 'true' : null }, craftAnswer(d))), h('p', { class: 'fuss' }, t('item.once') + ' ' + t('tools.ggg')));
  }
  const now = document.getElementById('crmods');
  if (now) now.scrollTop = top;
}
