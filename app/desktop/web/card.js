// The card of a copied item, at the overlay's place in the game (itemcard.go): what it is worth, what it rolled and what is free on
// it; or the pinned one of the item that is crafted. The page draws what the app says; the keys are the app's.
'use strict';

const SECRET = location.hash.slice(1);
const S = { lang: '' }; // for craftwords.js
let dict = {}, fallback = {}, langNow = '';

function t(key, vars) {
  let s = dict[key] ?? fallback[key] ?? key;
  if (vars) for (const [k, v] of Object.entries(vars)) s = s.split('{' + k + '}').join(String(v));
  return s;
}
async function loadLang(code) {
  const get = async (c) => { try { const r = await fetch('lang/' + c + '.json'); return r.ok ? await r.json() : {}; } catch (e) { return {}; } };
  if (!Object.keys(fallback).length) fallback = await get('en');
  dict = code !== 'en' ? await get(code) : fallback;
  langNow = S.lang = document.documentElement.lang = code;
}
function el(tag, cls, ...kids) {
  const n = document.createElement(tag);
  if (cls) n.className = cls;
  n.append(...kids.filter((k) => k || k === 0));
  return n;
}
function icon(name) {
  const s = document.createElementNS('http://www.w3.org/2000/svg', 'svg'), u = document.createElementNS('http://www.w3.org/2000/svg', 'use');
  s.setAttribute('class', 'i');
  u.setAttribute('href', '#i-' + name);
  s.append(u);
  return s;
}

// ── What is on it ──

// itemCard, from top to bottom: what it is and what it is worth, its modifiers by kind with the free places, and the ways
// on. The pinned one of the item that is crafted is another card: guideCard. old: the answer from before, while the next is
// worked out.
function itemCard(c, old) {
  if (c.craft) return guideCard(c, old);
  const x = c.price || {}, it = c.item, out = [], n = x.stack || 1;
  const kind = it ? [it.name !== craftCalled(it) && it.name, t('craft.rarity' + it.rarity), t('craft.level_short', { n: it.level }).replace(' ', '\u00a0')].filter(Boolean).join(' · ') : x.base || '';
  const name = it ? craftCalled(it) : x.name;
  const tone = it ? 'crr' + it.rarity : x.how === 'exchange' ? 'crw' : { normal: 'crr0', magic: 'crr1', rare: 'crr2', unique: 'crr3' }[x.rarity] || '';
  if (name) out.push(el('div', 'crkh', el('b', tone, name + (n > 1 ? ' ×' + n.toLocaleString(langNow === 'de' ? 'de-DE' : 'en-US') : '')), kind && el('small', '', kind)));
  if (c.worn) { // while the player reads in what they wear, that is what the copy was for
    const w = c.worn, key = 'builds.s_' + (w.slot || '').toLowerCase(), slot = t(key);
    out.push(cardNews('gut', t('card.worn'), w.slot ? t('card.worn_at', { slot: slot === key ? w.slot : slot, n: w.have, of: w.of }) : t('card.worn_other', { name: w.kind })));
  } else out.push(cardWorth(x, n));
  if (it) out.push(...cardMods(it));
  else if (c.why) out.push(el('p', 'crkn', el('b', '', t('craft.note_' + c.why) + '. '), t('craft.note_' + c.why + '_text')));
  const says = (p) => (p === 'craft' ? t('card.goals') : x.offers ? t('card.offers') : it && x.league ? t('card.search', { what: cardSearch(it) }) : t('card.open'));
  out.push(...cardPicks(c, (p) => [t(p === 'craft' ? 'card.craft' : 'card.trade'), says(p)]), ...cardFoot(c));
  return out;
}

const cardNews = (kind, title, text) => el('p', 'crnews ' + kind, icon(craftNewsSign(kind)), el('span', '', el('b', '', title), ' ', text));

// cardPicks: the ways on, full rows: the chosen one has Enter, the other one the arrow to it; each says itself what it does. They
// are there without the keys as well, so nothing jumps.
const CARD_SIGNS = { craft: 'amboss', trade: 'muenzen', loose: 'nadel' };
function cardPicks(c, say) {
  const at = (c.picks || []).indexOf(c.pick);
  if (at < 0) return [];
  return [el('div', 'crkz', ...c.picks.map((p, i) => { const [name, what] = say(p); return el('div', i === at ? 'an' : '', el('div', 'crkt', icon(CARD_SIGNS[p]), el('b', '', name), el('span', '', what || ''), c.keys && el('kbd', '', i === at ? 'Enter' : i > at ? '↓' : '↑'))); }))];
}

// cardFoot: the keys. While the game has Enter it says how the card gets it back.
function cardFoot(c) {
  const back = c.copies !== false && c.esc && !c.keys && t('card.back', { key: t('item.copy_key') });
  if (!back && !c.esc) return [];
  return [el('div', 'crkf', back && el('span', '', back), c.esc && el('kbd', '', 'Esc'), c.esc && t('card.k_close'))];
}

// cardSearch: what the trade site is asked for (tradeURL): below rare its level counts as well.
const cardSearch = (it) => [it.kind, t('craft.rarity' + it.rarity).toLowerCase(), it.rarity < 2 && t('card.search_level', { n: it.level })].filter(Boolean).join(', ');

// cardWorth: a price stands large, with its last days; why there is none is one small line.
function cardWorth(x, n) {
  if (x.how !== 'exchange' && x.how !== 'unique') return el('div', 'crkw', el('p', '', t(x.white ? 'card.white' : 'overlay.price.' + x.how)));
  const more = [x.how === 'unique' && t('card.average'), n > 1 && t('overlay.price.each', { worth: itemWorth(x, 1, langNow) }), x.thin && t('prices.thin'), x.old && t('overlay.price.old'), x.league].filter(Boolean).join(' · ');
  const box = el('div', 'crkw', el('div', '', el('b', '', itemWorth(x, n, langNow)), more && el('small', '', more)));
  if (x.trend) box.append(el('div', ('kurs ' + trendCls(x.trend.change)).trim(), trendLine(x.trend, 82, 20),
    el('b', '', t(x.trend.in === 'ex' ? 'trend.in_ex' : 'trend.days', { change: signedPct(x.trend.change, langNow, true), n: x.trend.points.length }))));
  return box;
}

// cardMods lists what is on the item, prefixes and suffixes for themselves, each with its places: the ones taken, and how many
// are free.
function cardMods(it) {
  const out = [], slots = it.slots || [0, 0], nice = (s) => s.replace(/ %/g, '\u00a0%');
  for (const [i, free] of (it.free || [0, 0]).entries()) {
    const lines = it.lines.filter((l) => !!l.suffix === !!i), places = el('span', 'crpkt');
    if (!lines.length && !free) continue;
    for (let k = 0; k < slots[i]; k++) places.append(el('i', k < slots[i] - free ? 'an' : ''));
    const box = el('div', 'crkg', el('div', 'crkk', el('span', '', t(i ? 'card.suffixes' : 'card.prefixes')), places, !it.stuck && el('small', '', free ? t(it.rarity < 2 ? 'card.free_rare' : 'card.free', { n: free }) : t('card.full'))));
    for (const l of lines) {
      const rank = l.hidden ? '' : [l.fractured && t('card.fixed'), l.tier > 0 && t('craft.tier_best', { n: l.tier })].filter(Boolean).join(' · ');
      box.append(el('div', '', el('i', 'crp'), el('span', '', ...modNodes(nice(l.text), el)), rank && el('small', '', rank)));
    }
    out.push(box);
  }
  if (it.stuck) out.push(el('p', 'crkn', el('b', '', t('craft.e_stuck') + '. '), t('craft.e_stuck_text')));
  return out;
}

// craftOther tells whether the click changed with the last one: then the card says so, or the hand would go on as before.
const CC = {};
function craftOther(c, w) {
  const step = JSON.stringify([w.next.do, w.next.names]), way = c.item.base + w.kind, lines = JSON.stringify(c.item.lines);
  if (step !== CC.step || lines !== CC.lines || way !== CC.way) CC.other = !!CC.step && step !== CC.step && way === CC.way;
  Object.assign(CC, { step, lines, way });
  return CC.other;
}

// ── While it is crafted ──

// guideCard is made for the hand in the game (nixny, 30.12.: "keine ahnung was abgeht"): what the last click brought, what to do
// now, one thing after the other, the odds, and what is on the item and what is missing. Tiers and the other ways are in the plan,
// one Enter away. Pinned before anything is wanted it says what it rolled and what is free.
function guideCard(c, old) {
  const d = c.craft, it = d.item, out = [el('div', 'crkh klein', el('b', 'crr' + it.rarity, craftCalled(it)), el('small', '', !d.goals.length ? t('craft.s2_none') : t('craft.s2_have', { n: d.goals.filter((g) => g.have !== undefined).length, of: d.goals.length })))];
  const news = d.done ? ['gut', t('card.reached'), ''] : craftNews(d);
  if (news && !d.done) { // short: what is on it now is in the list below
    const hits = (d.news.gained || []).filter((i) => (d.item.lines[i] || {}).goal).length;
    if (d.news.same) news[2] = '';
    else if (news[0] === 'gut' && hits > 1) news[2] = t('card.hits', { n: hits });
    if (d.tries > 1) news[2] = (news[2] && news[2] + (/[.!]$/.test(news[2]) ? ' ' : '. ')) + t('card.tries', { n: d.tries });
  }
  if (news && (d.goals.length || !d.news.same)) out.push(cardNews(...news)); // looked at, before anything is wanted
  if (!d.done) out.push(...cardNow(c, d, old));
  out.push(...cardPaid(d, old));
  out.push(...(d.goals.length ? [cardGoals(d)] : cardMods(it)), ...cardPicks(c, (p) => [t(p === 'loose' ? 'craft.pin_off' : p === 'trade' ? 'card.k_worth' : d.goals.length ? 'card.k_plan' : 'card.k_goals')]), ...cardFoot(c));
  return out;
}

// cardPaid keeps in sight what was spent: green below the average, red above it (nixny, 31.12.).
function cardPaid(d, old) {
  const x = craftPaid(d, old);
  const small = (text) => el('small', '', text);
  if (!x) return [];
  return [el('div', 'crkp', el('div', '', small(t('craft.spent')), el('b', '', x.spent)), x.luck && el('div', '', small(x.mean), el('b', x.luck[0], x.luck[1])), x.used.length && el('p', '', x.used.join(' · ')), x.unseen && el('p', '', x.unseen))];
}

// cardGoals: the goals that are on it, those that are missing, what is in their way, and what else it has.
function cardGoals(d) {
  const nice = (s) => modNodes(s.replace(/ %/g, '\u00a0%'), el), lines = d.item.lines;
  const row = (cls, sign, text, more) => el('div', cls, sign, el('span', '', ...text), more && el('small', '', more));
  const here = d.goals.filter((g) => g.have !== undefined), miss = d.goals.filter((g) => g.have === undefined);
  const bad = (l) => l.bad && !l.hidden && !d.done;
  const rest = lines.filter((l, i) => !bad(l) && !here.some((g) => g.have === i));
  return el('div', 'crkg crkl', ...here.map((g) => row('da', icon('check'), nice((lines[g.have] || g).text))), ...miss.map((g) => row('fehlt', el('i', 'cro'), nice(craftLeast(g.text)), t('card.missing'))),
    ...lines.filter(bad).map((l) => row('stoert', icon('warn'), [l.text], t('card.goes'))), ...rest.map((l) => row('rest', el('i', 'crp'), nice(l.text))));
}

// fill puts nodes into a text: what is clicked on stands out in it.
const fill = (key, nodes) => t(key).split(/(\{\w+\})/).map((s) => nodes[s.slice(1, -1)] || s).filter(Boolean);

// cardHands is what the hands do for the next click, one after the other; it ends with
// copying, which brings what comes then. Where the next click is the same whatever useless modifier came, only a hit is copied
// (nixny, 30.12.: "blöd, das man gezwungen wird zu kopieren").
function cardHands(c, d, s, first) {
  const name = (n) => el('b', 'crw', n), out = s.do === 'new' ? [] : s.names.slice(1).map((n) => fill('card.s_omen', { name: name(n) }));
  const blind = craftBlind(first);
  if (s.do === 'new') out.push(fill('card.s_new', { name: el('b', 'crr0', s.names[0]), n: String(d.item.level) }), ...(blind ? blind.first.names.slice(1).map((n) => fill('card.s_omen', { name: name(n) })) : []), blind && fill('card.s_use', { name: name((blind.first.count ? blind.first.count + ' × ' : '') + blind.first.names[0]) }));
  else out.push(fill('card.s_use', { name: name((s.count ? s.count + ' × ' : '') + s.names[0]) }));
  const off = s.do === 'forge' && d.item.lines.filter((l) => !l.goal && !l.stays).map((l) => l.text).join(', ');
  if (off) out.push([t('craft.h_forge_text', { names: off })]);
  if (s.do === 'bone') { const want = ((first || {}).gets || []).map((g) => craftLeast(d.goals[g].text)); out.push([[t('craft.h_well') + '.', want.length && t('card.s_take', { names: want.join(t('card.or')) }), (s.omens || []).includes('echo') && t('card.s_echo')].filter(Boolean).join(' ')]); }
  if (blind && blind.miss.length) out.push(cardCopy(c, s.do === 'new', true), [t('card.s_miss', { list: craftNext(first) })]);
  else out.push(cardCopy(c, s.do === 'new'));
  return cardList(out.filter(Boolean));
}
const cardCopy = (c, anew, hit) => c.copies === false && !c.key ? [t('item.card_off')] : fill(hit ? (c.copies === false ? 'card.s_hit_key' : anew ? 'card.s_hit_new' : 'card.s_hit') : c.copies === false ? 'card.s_copy_key' : anew ? 'card.s_copy_new' : 'card.s_copy', { key: el('kbd', '', t('item.copy_key')) });
const cardList = (out) => el('ol', 'crks', ...out.map((x) => el('li', '', el('span', '', ...x))));

// cardNow is the next click: which one, what to read before it, what the hands do, how likely it works and what is left to pay.
function cardNow(c, d, old) {
  const title = (text, more, cls) => el('div', 'crkj', el('b', cls || '', text), more && el('b', '', more)), p = (text) => el('p', '', text), box = (...kids) => [el('div', 'crkd', ...kids)];
  const still = (...kids) => [el('div', 'crkd ruhig', ...kids)]; // nothing to click: it does not shine
  if (!d.goals.length) return still(title(t('card.goals_none')), p(t('card.goals_text')));
  if (d.err) {
    const miss = d.goals.filter((g) => g.have === undefined).map((g) => craftText(g.text)).join(', ');
    if (d.err === 'hidden') return box(title(t('craft.e_hidden')), cardList([[t('craft.e_hidden_text') + (miss ? ' ' + t('craft.e_hidden_take', { names: miss }) : '')], cardCopy(c)]));
    return still(title(t('craft.e_' + d.err)), p(t('craft.e_' + d.err + '_text')));
  }
  const x = old ? { ...old, spent: d.spent, limit: d.limit } : d, w = craftWay(x);
  if (!w || !w.next) return still(p(t(d.wait ? 'craft.wait' : 'craft.e_noway')));
  if (x.ticked) return box(title(t('craft.ticked_all')), p(t('craft.ticked_all_text')));
  const s = w.next, first = w.path && w.path[0], cost = craftColumn(w.mean[1], x.div, langNow), say = [], stats = [], out = [];
  const warn = (text) => out.push(el('p', 'warnt', icon('warn'), el('span', '', text)));
  out.push(el('small', !old && craftOther(d, w) ? 'anders' : '', t(old ? 'craft.wait' : CC.other ? 'craft.k_other' : 'craft.now')));
  out.push(title(craftStepName(s), craftMoney(s.price, x.div, langNow), s.do === 'new' ? 'crr0' : 'crw'));
  if (x.limit > 0 && x.spent + s.price > x.limit) warn(t('craft.over') + '. ' + craftTooMuch(s.price, x.spent, x.limit, cost, x.div, langNow)); // to be read before the click
  if (s.do !== 'new' && w.lose >= 0.005) warn(t('craft.risk', { odds: craftOdds(w.lose) }) + '.');
  if (w.works < 0.995) warn(t('craft.once', { odds: craftOdds(w.works) }));
  if (s.do === 'new') warn(craftNewNote(w));
  out.push(cardHands(c, x, s, first));
  if (s.do !== 'new' && first) {
    if (craftTry(w.path, 0)) say.push(t('craft.try_first') + '.', t('craft.try_odds', { odds: craftOdds(w.hit[1]) }));
    else if (!(first.gets || []).length) say.push(t('craft.prepares') + '.', craftSure(first) ? '' : t('craft.k_prep_on', { odds: craftOdds(first.hit) }));
    else stats.push([t('card.l_odds'), cardOdds(first.hit)]);
  }
  if (!x.ticks && w.works >= 0.995) stats.push([t('card.l_left'), t('craft.about', { cost: cost(w.mean[1]) })]);
  if (say.length) out.push(el('p', 'crkq', say.filter(Boolean).join(' ')));
  if (stats.length) out.push(el('div', 'crkv', ...stats.map(([label, value]) => el('div', '', el('small', '', label), el('b', '', value)))));
  return [el('div', 'crkd' + (s.do === 'new' ? ' neu' : '') + (old ? ' alt' : ''), ...out)]; // paler: all of it is from before the click
}

// cardOdds: a small chance as "every 8th time", for that is how often one clicks.
const cardOdds = (hit) => (hit >= 0.995 ? t('craft.b_sure') : hit > 0.35 || hit < 0.01 ? craftOdds(hit) : t('card.nth', { n: twoDigits(Math.round(1 / hit)) }));

// ── The page ──

const W = 386, GAP = 16; // as wide as the overlay's menus, and that far from the screen's edges
const ROOM = 260; // what the crew's cards need of the column: a card that leaves less stands beside it
const P = { item: '', was: '', seen: '', known: false, high: 0, aside: false, room: '' };

function draw(d) {
  const c = d.card, box = document.getElementById('karte');
  cardSound(d);
  if (c && c.craft && c.craft.ways && c.craft.ways.length) P.ways = c.craft;
  if (!c) {
    if (box) box.remove();
    P.was = '';
    P.high = 0;
    P.aside = false;
    return;
  }
  // While the next way is worked out the card keeps its form: the click from before, paler.
  const old = c.craft && c.craft.wait && P.ways && P.ways.item.base === c.craft.item.base ? P.ways : null;
  const now = JSON.stringify([c, d.size, d.opacity, d.corner, d.menu, langNow]);
  if (now === P.was) return;
  P.was = now;
  const item = c.craft && c.craft.item ? c.craft.item.base : 'n' + c.n;
  if (item !== P.item) P.aside = false; // another one: its place is looked for anew
  P.item = item;
  const next = el('section', '', ...itemCard(c, old));
  next.id = 'karte';
  next.style.opacity = String((d.opacity || 100) / 100);
  if (box) box.replaceWith(next); else document.body.append(next);
  P.d = d;
  place(next);
}

// place puts the card where the overlay is (nixny, 30.12.): at its corner, or in the column beside that while a menu is open
// there, and where it is so high that the crew's cards would have no room; then it stays there until it goes or the
// overlay is moved. A screen too narrow for that column keeps it at the corner, and beside a menu makes it smaller. Below 100 % it
// is only narrower, down to 280 px, for it is there to be read; a screen that is too low makes it smaller.
function place(box) {
  const { size = 100, corner = 'tr', menu } = P.d, h = window.innerHeight, zoom = Math.max(100, size) / 100;
  const w = Math.round(Math.max(280, W * Math.min(100, size) / 100)), column = 420 * Math.max(72, size) / 100 + 16; // itemcard.go cardLeast
  box.style.width = w + 'px';
  box.style.zoom = String(zoom);
  let z = zoom * Math.min(1, (h - 2 * GAP) / Math.max(box.offsetHeight * zoom, 1));
  const room = [size, corner, h, window.innerWidth].join();
  P.aside = P.aside && room === P.room || box.offsetHeight * z > h - 2 * GAP - ROOM * size / 100;
  const side = corner[1], next = (side === 'c' ? (window.innerWidth + W * size / 100) / 2 : column) + GAP; // where the column beside it begins
  const fits = Math.min(z, (window.innerWidth - GAP - next) / w), least = (menu ? .7 : 1) * Math.min(z, 1), aside = !!menu || P.aside && fits >= least;
  P.room = room;
  if (aside) z = Math.max(fits, least);
  box.style.zoom = String(z);
  const high = box.offsetHeight * z, x = aside ? Math.min(next, window.innerWidth - GAP - w * z) : side === 'c' ? (window.innerWidth - w * z) / 2 : GAP;
  box.style[side === 'r' ? 'right' : 'left'] = x / z + 'px';
  box.style[corner[0] === 'b' ? 'bottom' : 'top'] = GAP / z + 'px';
  P.high = aside ? 0 : Math.ceil(high) + 8;
}
window.addEventListener('resize', () => { // the window comes to its size
  const box = document.getElementById('karte');
  if (box) place(box);
});

// cardSound: heard like the overlay's menus: it opens, another way on is chosen, all goals are on, a key closes it (shut goes up).
// A goal that has come onto the item has a sound of its own, higher with each; the same item shown again has not.
// By itself it goes without a sound, and so it comes back with the game.
function cardSound(d) {
  const c = d.card, k = window.crewKlick, was = P.card, done = !!(c && c.craft && c.craft.done);
  if (k) k.set({ sound: !!d.ui_sound, haptic: false, volume: (d.volume || 80) / 100, own: (d.ui_volume || 70) / 100 });
  const goals = (c && c.craft && c.craft.goals) || [], lines = (c && c.craft && c.craft.item && c.craft.item.lines) || [];
  const on = goals.filter((g) => g.have !== undefined).length, what = c && c.craft ? JSON.stringify(lines) : P.hit;
  const hit = !!c && c.fresh && on > 0 && what !== P.hit && ((c.craft.news || {}).gained || []).some((i) => (lines[i] || {}).goal);
  P.hit = what;
  const kind = hit ? 'hit' : c && c.fresh ? (done && !P.done ? 'ok' : 'main') : c && was && c.n === was.n && was.pick && c.pick !== was.pick && (c.picks || []).length > 1 ? 'step' : was && d.shut !== P.shut ? 'back' : '';
  P.card = c;
  P.done = done;
  P.shut = d.shut;
  if (k && kind) k.play(kind, hit ? (goals.length < 2 ? 1 : (on - 1) / (goals.length - 1)) : undefined);
}

async function poll() {
  const r = await fetch('/api/item/card' + '?high=' + P.high + (P.known ? '&wait=' + P.seen : ''), { headers: { 'X-PoeCrew-UI': SECRET } });
  const d = await r.json();
  if (d.seen === undefined) throw new Error('not now');
  if ((d.lang || 'en') !== langNow) await loadLang(d.lang || 'en');
  P.known = true;
  P.seen = d.seen;
  draw(d);
}

if (!document.documentElement.hasAttribute('data-demo')) {
  (async function run() {
    for (;;) {
      try { await poll(); } catch (e) { await new Promise((ok) => setTimeout(ok, 1000)); } // the app is restarting: try again
    }
  })();
}
