// The card of a copied item, beside the mouse in the game (itemcard.go): what it is worth, what it rolled and what is free on
// it, and below that the two ways on. The page draws what the app says; the keys are the app's.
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

// itemCard, from top to bottom: what it is and what it is worth; what the last click did, while it is crafted; its modifiers
// by kind, with the free places; the ways on, and what the chosen one does. old: the crafting answer from before, while the
// next is worked out.
function itemCard(c, old) {
  const x = c.price || {}, it = (c.craft || c).item, goals = (c.craft || {}).goals || [], out = [], n = x.stack || 1;
  const kind = it ? [it.name && it.kind, t('craft.rarity' + it.rarity), t('craft.level_short', { n: it.level }).replace(' ', '\u00a0')].filter(Boolean).join(' · ') : x.base || '';
  const name = it ? it.name || it.kind : x.name;
  if (name) out.push(el('div', 'crkh', el('b', '', name + (n > 1 ? ' ×' + n.toLocaleString(langNow === 'de' ? 'de-DE' : 'en-US') : '')), kind && el('small', '', kind)));
  out.push(cardWorth(x, n));

  const done = !!(c.craft && c.craft.done), news = done ? ['gut', t('card.reached'), c.craft.spent > 0 ? t('craft.done_spent', { cost: craftMoney(c.craft.spent, c.craft.div, langNow).replace(/ (?=Ex$|Div$)/, '\u00a0') }) : ''] : c.craft && craftNews(c.craft);
  if (news) {
    const say = el('span', '', el('b', '', news[1]), ' ', news[2]);
    if (!done && c.craft.tries > 1) say.append((/[.!]$/.test(news[2]) ? ' ' : '. ') + t('card.tries', { n: c.craft.tries }));
    out.push(el('p', 'crnews ' + news[0], icon(craftNewsSign(news[0])), say));
  }
  if (it) out.push(...cardMods(it, goals));
  else if (c.why) out.push(el('p', 'crkn', el('b', '', t('craft.note_' + c.why) + '. '), t('craft.note_' + c.why + '_text')));
  if (c.pick) {
    // The key stands where it works: the chosen way has Enter, the other one the arrow to it. What both say lies in one place, so
    // nothing jumps when the choice goes over.
    const craft = c.picks.indexOf('craft'), at = c.picks.indexOf(c.pick), ways = el('div', 'crkz' + (c.picks.length < 2 ? ' eine' : at ? ' re' : '')), say = el('div', 'crkd');
    c.picks.forEach((p, i) => {
      ways.append(el('div', (i ? 'rechts' : 'links') + (i === at ? ' an' : ''), icon(i === craft ? 'amboss' : 'muenzen'), el('span', '', t(i === craft ? 'card.craft' : 'card.trade')), c.keys && el('kbd', '', i === at ? 'Enter' : i ? '→' : '←')));
      say.append(el('div', i === at ? 'an' : '', ...(i !== craft ? [el('p', '', x.offers ? t('card.offers') : it && x.league ? t('card.search', { what: cardSearch(it) }) + (it.lines.length ? ' ' + t('card.search_mods') : '') : t('card.open'))] : c.craft ? cardCraft(c.craft, old) : [el('p', '', t('card.no_goals'))])));
    });
    out.push(ways, say);
  }
  const again = c.pick === 'craft' && c.craft && !done && !c.craft.err && t('card.again', { key: t('item.copy_key') }), esc = c.keys && c.esc;
  if (again || esc) out.push(el('div', 'crkf', again && el('span', '', again), esc && el('kbd', '', 'Esc'), esc && t('card.k_close')));
  return out;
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
// are free. A goal that is still missing stands in its group.
function cardMods(it, goals) {
  const out = [], [pre, suf] = it.free || [0, 0], slots = it.slots || [0, 0];
  const nice = (s) => s.replace(/ %/g, '\u00a0%');
  for (const [i, free] of [pre, suf].entries()) {
    const lines = it.lines.filter((l) => !!l.suffix === !!i), miss = goals.filter((g) => !it.stuck && g.have === undefined && !!g.suffix === !!i), places = el('span', 'crpkt');
    if (!lines.length && !miss.length && !free) continue;
    for (let k = 0; k < slots[i]; k++) places.append(el('i', k < slots[i] - free ? 'an' : ''));
    const box = el('div', 'crkg', el('div', 'crkk', el('span', '', t(i ? 'card.suffixes' : 'card.prefixes')), places, !it.stuck && el('small', '', free ? t('card.free', { n: free }) : t('card.full'))));
    for (const l of lines) {
      const rank = l.hidden ? '' : [l.fractured && t('card.fixed'), l.tier > 0 && t('craft.tier_best', { n: l.tier })].filter(Boolean).join(' · ');
      box.append(el('div', l.goal ? 'da' : l.bad ? 'stoert' : '', l.goal ? icon('check') : l.bad ? icon('warn') : el('i', 'crp'), el('span', '', nice(l.text)), rank && el('small', '', rank)));
    }
    for (const g of miss) box.append(el('div', 'fehlt', el('i', 'cro'), el('span', '', nice(craftLeast(g.text))), g.tier > 0 && el('small', '', t(g.tier > 1 ? 'card.tier_least' : 'craft.tier_best', { n: g.tier }))));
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

// cardCraft says what Crafting is about: the next click, how likely it works, what it can take, and what is left to pay until
// all goals are on. Everything else is in the plan, one Enter away.
function cardCraft(c, old) {
  const title = (text, more) => el('div', 'crkj', el('b', '', text), more && el('b', '', more)), p = (text) => el('p', '', text);
  if (c.done) return [p(t('card.done'))];
  if (c.err === 'goals') return [p(t('card.no_goals'))];
  if (c.err) {
    const miss = c.err === 'hidden' ? c.goals.filter((g) => g.have === undefined).map((g) => craftText(g.text)).join(', ') : ''; // chosen for good there
    return [title(t('craft.e_' + c.err)), p(t('craft.e_' + c.err + '_text') + (miss ? ' ' + t('craft.e_hidden_take', { names: miss }) : ''))];
  }
  const x = old ? { ...old, spent: c.spent, limit: c.limit } : c, w = craftWay(x);
  if (!w || !w.next) return [p(t(c.wait ? 'craft.wait' : 'craft.e_noway'))];
  const s = w.next, first = w.path && w.path[0], cost = craftColumn(w.mean[1], x.div, langNow), out = [], say = [];
  const warn = (text) => out.push(el('p', 'warnt', icon('warn'), el('span', '', text)));
  const other = !old && craftOther(c, w);
  if (other) out.push(el('small', 'anders', t('craft.k_other')));
  out.push(title(craftStepName(s), craftMoney(s.price, x.div, langNow)));
  if (x.limit > 0 && x.spent + s.price > x.limit) warn(t('craft.over') + '. ' + craftTooMuch(s.price, x.spent, x.limit, cost, x.div, langNow)); // to be read before the click
  if (s.do !== 'new' && s.names.length > 1) say.push(t('craft.omens', { names: s.names.slice(1).join(t('craft.and')) }) + '.');
  if (s.do === 'new') say.push(t('craft.k_white', { n: c.item.level }), craftNewNote(w));
  if (s.do === 'bone') say.push(t('craft.k_well'));
  if (s.do !== 'new' && first) {
    if (craftTry(w.path, 0)) say.push(t('craft.try_first') + '.', t('craft.try_odds', { odds: craftOdds(w.hit[1]) }));
    else if (!(first.gets || []).length) say.push(t('craft.prepares') + '.', craftSure(first) ? '' : t('craft.k_prep_on', { odds: craftOdds(first.hit) }));
    else say.push(craftSure(first) ? t('craft.b_sure') + '.' : t('card.odds', { odds: craftOdds(first.hit) }));
  }
  out.push(p(say.filter(Boolean).join(' ')));
  if (s.do !== 'new' && w.lose >= 0.005) warn(t('craft.risk', { odds: craftOdds(w.lose) }) + '.');
  if (w.works < 0.995) out.push(p(t('craft.once', { odds: craftOdds(w.works) })));
  out.push(p(t('card.left', { cost: cost(w.mean[1]) })));
  return old ? [el('small', '', t('craft.wait')), el('div', 'alt', ...out)] : out; // all of it is from before the click
}

// ── The page ──

const W = 386, GAP = 16; // as wide as the overlay's menus, and that far from the screen's edges
const P = { n: 0, y: 0.3, top: null, was: '', seen: '', known: false };

function draw(d) {
  const c = d.card, box = document.getElementById('karte');
  cardSound(d);
  if (c && c.craft && c.craft.ways && c.craft.ways.length) P.ways = c.craft;
  if (!c) {
    if (box) box.remove();
    P.was = '';
    return;
  }
  // While the next way is worked out the card keeps its form: the click from before, paler.
  const old = c.craft && c.craft.wait && P.ways && P.ways.item.base === c.craft.item.base ? P.ways : null;
  const now = JSON.stringify([c, d.size, d.opacity, langNow]);
  if (now === P.was) return;
  P.was = now;
  const next = el('section', '', ...itemCard(c, old));
  next.id = 'karte';
  next.style.opacity = String((d.opacity || 100) / 100);
  if (box) box.replaceWith(next); else document.body.append(next);
  if (c.n !== P.n) { // a new card: its window goes beside the mouse first
    // Below 100 % only narrower, down to 280 px: it is there to be read. What it is made for stays until the next one, for its
    // window was made that wide.
    const size = d.size || 100;
    P.n = c.n;
    P.top = null;
    P.zoom = Math.max(100, size) / 100;
    P.w = Math.round(Math.max(280, W * Math.min(100, size) / 100));
    clearTimeout(P.late);
    P.late = setTimeout(() => cardAt(P.y), 250); // no window that can move (a browser)
    const word = 'place ' + Math.ceil(P.w * P.zoom + 2 * GAP), host = window.chrome && window.chrome.webview, mac = window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.crew;
    if (host) host.postMessage(word); else if (mac) mac.postMessage(word);
  }
  next.style.width = P.w + 'px';
  if (P.top === null) next.style.visibility = 'hidden'; // its window is still on the way
  else place(next);
}

// cardAt is the window's answer: it stands beside the mouse, which is that far down on the screen (0 to 1).
function cardAt(y) {
  clearTimeout(P.late);
  P.y = y;
  const box = document.getElementById('karte');
  if (!box) return;
  P.top = 'new';
  P.at = Date.now();
  place(box);
}

// place keeps the card where it is when it grows, as long as it fits; a screen that is too low makes it smaller.
function place(box) {
  const h = window.innerHeight;
  box.style.zoom = String(P.zoom);
  const high = box.offsetHeight * P.zoom, z = Math.min(1, (h - 2 * GAP) / Math.max(high, 1));
  if (z < 1) box.style.zoom = String(P.zoom * z);
  if (P.top === 'new') P.top = P.y * h - high * z / 2;
  const top = Math.max(GAP, Math.min(P.top, h - GAP - high * z));
  box.style.top = top / (P.zoom * z) + 'px';
  box.style.left = GAP / (P.zoom * z) + 'px';
  box.style.visibility = '';
}
// On a screen of another height the page hears of its new size after the answer.
window.addEventListener('resize', () => {
  const box = document.getElementById('karte');
  if (!box || P.top === null) return;
  if (Date.now() - P.at < 1000) P.top = 'new';
  place(box);
});

// cardSound: heard like the overlay's menus: it opens, another way on is chosen, all goals are on, a key closes it (shut goes up).
// By itself it goes without a sound.
function cardSound(d) {
  const c = d.card, k = window.crewKlick, was = P.card, done = !!(c && c.craft && c.craft.done);
  if (k) k.set({ sound: !!d.ui_sound, haptic: false, volume: (d.volume || 80) / 100, own: (d.ui_volume || 70) / 100 });
  const kind = c && (!was || c.n !== was.n) ? (done && !P.done ? 'ok' : 'main') : c && c.pick !== was.pick ? 'step' : !c && was && d.shut !== P.shut ? 'back' : '';
  P.card = c;
  P.done = done;
  P.shut = d.shut;
  if (k && kind) k.play(kind);
}

async function poll() {
  const r = await fetch('/api/item/card' + (P.known ? '?wait=' + P.seen : ''), { headers: { 'X-PoeCrew-UI': SECRET } });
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
