// How the crafting helper writes costs, chances and modifiers: on the card of a copied item (card.js) and in its window
// (crafting.js) alike.
'use strict';

// Estimated figures have two digits: 194 would sound more exact than it is.
const twoDigits = (n) => { if (n < 10) return Math.round(n * 10) / 10; const k = 10 ** (Math.floor(Math.log10(n)) - 1); return Math.round(n / k) * k; };
// craftMoney writes a price; div: what a divine orb is worth in exalted orbs.
const craftMoney = (ex, div, lang) => (ex <= 0 ? '0 Ex' : ex < 1 ? t('craft.under_one') : worthOf(ex, { div }, lang));
// craftColumn writes amounts that belong together in one unit, the one that suits the first of them; below a tenth of a
// divine orb it stays with exalted orbs. exact: what was set or spent, not an estimate.
const craftColumn = (first, div, lang) => {
  const inDiv = div > 0 && first >= 2 * div;
  return (ex, exact) => {
    if (ex <= 0) return '0\u00a0Ex'; // the unit stays beside its number at the end of a line
    if (ex < 1) return t('craft.under_one');
    const big = inDiv && ex >= div / 10, n = big ? ex / div : ex, digits = n >= 10 ? 0 : big && n < 1 ? 2 : 1;
    return (exact ? n : n < 1 ? Math.round(n * 100) / 100 : twoDigits(n)).toLocaleString(lang === 'de' ? 'de-DE' : 'en-US', { maximumFractionDigits: exact && big ? 2 : digits }) + (big ? '\u00a0Div' : '\u00a0Ex');
  };
};
// craftOf: "60 of 200 Ex", the unit only once where both have the same.
const craftOf = (a, b) => { const unit = (s) => /[\s\u00a0](Ex|Div)$/.exec(s)[1]; return t('craft.of_limit', { n: unit(a) === unit(b) || a[0] === '0' && !/[1-9]/.test(a) ? a.slice(0, -unit(a).length - 1) : a, of: b }); };
// craftTooMuch says why the next click goes over the limit, all three amounts in the limit's unit (cost: a craftColumn). The price
// is rounded up and what is left down, or both could read the same.
const craftTooMuch = (price, spent, limit, cost, div, lang) => {
  const left = Math.max(0, limit - spent), big = /Div$/.test(cost(limit, true)) && [price, left].every((x) => !x || x >= div / 100);
  const say = (ex, round) => { const n = big ? ex / div : ex, k = big ? 100 : n < 10 ? 10 : 1; return (round(n * k - (round === Math.ceil ? 1e-6 : -1e-6)) / k).toLocaleString(lang === 'de' ? 'de-DE' : 'en-US', { maximumFractionDigits: 2 }); };
  const unit = big ? '\u00a0Div' : '\u00a0Ex';
  return t('craft.over_text', { cost: say(price, Math.ceil) + unit, rest: say(left, Math.floor), limit: say(limit, Math.round) + unit });
};
const craftCount = (n, lang) => twoDigits(n).toLocaleString(lang === 'de' ? 'de-DE' : 'en-US', { maximumFractionDigits: n < 10 ? 1 : 0 });
// craftOdds writes a chance as "7 of 100", the way people count tries.
const craftOdds = (p) => (p > 0 && p < 0.01 ? t('craft.odds_rare') : t('craft.odds', { n: Math.min(p < 1 ? 99 : 100, Math.round(p * 100)) }));
// craftNeed: how many goals there have to be and how many of them are there; of a choice only as many count as are enough.
function craftNeed(d) {
  const must = d.goals.filter((g) => !g.any), pick = d.goals.filter((g) => g.any), need = pick.length ? Math.min(d.need || 1, pick.length) : 0, on = (l) => l.filter((g) => g.have !== undefined).length;
  return { of: must.length + need, have: on(must) + Math.min(need, on(pick)) };
}
// craftCalled: what an item is called everywhere: by its kind, for the plan and the trade site know it by that. The name of a rare one
// changes with every new one (nixny, 30.12.: "weil der helm Gale Brow war und dann anders hieß").
const craftCalled = (it) => (it.rarity < 3 && it.kind) || it.name || it.kind;

// craftText: a modifier with its range as "26–30"; craftLeast: "at least +26 to …", the lower end only.
const craftText = (s) => s.replace(/\((-?[\d.]+)-(-?[\d.]+)\)/g, '$1–$2');
const craftLeast = (s) => s.replace(/\((-?[\d.]+)-(-?[\d.]+)\)/g, '$1').replace(/[+-]?\d/, (n) => t('craft.least') + n);
// craftTier: "tier 3 or better: 26–30", its values without the words around them.
const craftTier = (n, s) => { const r = [...s.matchAll(/\((-?[\d.]+)-(-?[\d.]+)\)/g)].map((m) => m[1] + '–' + m[2]).join(' / ') || (/[\d.]+%?/.exec(s) || [''])[0]; return t(n > 1 ? 'craft.tier_or' : 'craft.tier_best', { n }) + (r ? ': ' + r : ''); };
const craftStepName = (s) => (s.do === 'new' ? t('craft.new', { name: s.names[0] }) : (s.count ? s.count + ' × ' : '') + s.names[0]);
// The fast way starts anew to save clicks, even where that costs more.
const craftNewNote = (w) => t(w.dead ? 'craft.new_dead' : w.kind === 'fast' ? 'craft.new_fast' : 'craft.new_text');
// craftOmen is what an omen does. One for a side decides what comes, or with what takes something away, what goes.
const craftOmen = (id, kind) => (id ? t('craft.om_' + id + (/fix$/.test(id) && ['exalt', 'bone'].includes(kind) ? '_add' : '')) + (kind === 'chaos' && /fix$/.test(id) ? ' ' + t('craft.om_free') : '') : '');
// craftMarked: what a Forgemark is to replace, or the one suffix a Bloodmark is.
const craftMarked = (c, x) => { const l = c.item.lines.filter((y) => !y.goal && !y.stays && !y.hidden && (x.do === 'forge' || y.suffix)).map((y) => y.text); return x.do === 'forge' ? l : x.do === 'blood' ? l.slice(0, 1) : []; };
// craftHands is what the hands do for one step of the way, one after the other: [what, how]. now: it is the next click, so
// the lines of the item itself can be named.
function craftHands(c, x, now) {
  if (x.do === 'new') { const b = now && craftBlind(x); return [[t('craft.h_new', { name: x.names[0] }), t('craft.h_new_text', { n: c.item.level })], ...(b ? craftHands(c, b.first) : [])]; }
  const names = (list) => list.map(craftLeast).join(', '), want = (x.gets || []).map((g) => c.goals[g].text);
  const out = x.names.slice(1).map((name, i) => [t('craft.h_omen', { name }), t('craft.h_omen_text') + ' ' + craftOmen((x.omens || [])[i], x.do)]);
  const off = now ? craftMarked(c, x) : [];
  out.push([x.count ? t('craft.h_use_n', { n: x.count, name: x.names[0] }) : t('craft.h_use', { name: x.names[0] }), off.length ? t('craft.h_forge_text', { names: off.join(', ') }) : t('craft.h_use_text')]);
  if (x.do === 'bone') out.push([t('craft.h_well'), want.length ? t('craft.h_well_take', { names: names(want) }) : t('craft.h_well_text')]);
  return out;
}
const craftTimes = (x) => (x.times < 0.5 ? t('craft.times_few') : x.times < 1.5 ? t('craft.times_one') : t(x.do === 'new' ? 'craft.times_new' : 'craft.times', { n: craftCount(x.times, S.lang) }));
// craftNth: a small chance as "every 8th time", for that is how often one clicks.
const craftNth = (hit) => (hit >= 0.995 ? t('craft.b_sure') : hit > 0.35 || hit <= 0 ? craftOdds(hit) : t('card.nth', { n: twoDigits(Math.round(1 / hit)).toLocaleString(S.lang === 'de' ? 'de-DE' : 'en-US') }));
// craftPart says whether a step has a share of the average cost to show: not on a way that can end without the goals. It is not what
// the step costs until it works: often it goes on without a hit as well.
const craftPart = (w, x) => w.works >= 0.995 && x.cost > 0;
// of: the cost of the whole way, for its unit.
const craftAbout = (ex, div, lang, of) => (ex < 1 ? craftMoney(ex, div, lang) : t('craft.about', { cost: craftColumn(of, div, lang)(ex) }));
// craftRare: the same click again and again, and yet so few of them on the whole way, because it often does not come to it.
const craftRare = (x) => !!x.again && x.times >= 0.5 && x.times * x.hit < 0.6;
const craftSure = (x) => x.hit >= 0.995;
// craftTry: a cheap click on the old item just before the way starts anew.
const craftTry = (path, i) => path[i].do !== 'new' && !(path[i].gets || []).length && !!path[i + 1] && path[i + 1].do === 'new';
// craftBrings: what the step is there for. One without a goal of its own only prepares: its chance is that of getting on,
// even where a goal goes with it, so it is never called a hit.
const craftBrings = (d, path, i) => { const x = path[i]; const n = (x.gets || []).length; return x.do === 'new' ? craftDoes(x) : !n ? t(craftTry(path, i) ? 'craft.try_first' : 'craft.prepares') : x.wins > 1 ? t('craft.brings_more', { n: x.wins }) : n > 1 ? t('craft.brings_any', { n }) : t('craft.brings', { name: craftLeast(d.goals[x.gets[0]].text) }); };
const craftTitle = (x) => (x.do === 'new' || x.names.length < 2 ? craftStepName(x) : t(x.names.length > 2 ? 'craft.with_omens' : 'craft.with_omen', { name: craftStepName(x), n: x.names.length - 1 }));
// craftDoes says what the step does to the item.
const craftDoes = (x) => t('craft.do_' + x.do + (x.do === 'exalt' && (x.omens || []).includes('two') ? '2' : ''));
// craftWay is the way the player follows: the chosen one, else the recommended one.
const craftWay = (d) => { const find = (kind) => (d.ways || []).find((x) => x.kind === kind); return find(d.way) || find('best') || find('cheap') || (d.ways || [])[0]; }; // as the app does (craftChosen)
// craftBlind: the clicks that can follow without copying the item, for as long as none of the goals shows up (app/craft Stage.Miss).
// first: after a new item the first click on it belongs to the same step. back: where it begins again, 0 with this click; below 0
// what came decides, and the item is copied. null: it is copied after every click.
function craftBlind(x) {
  if (!x || !(x.miss || []).length) return null;
  if (x.do !== 'new') return { miss: x.miss, back: x.back };
  const list = x.back === 0 ? [...x.miss, x] : x.miss;
  return { first: x.miss[0], miss: list.slice(1), back: x.back < 0 ? -1 : Math.max(0, x.back - 1) };
}
const craftFree = (x) => { const b = craftBlind(x); return !!b && b.miss.length > 0; };
const craftStepSay = (s) => (s.do === 'new' ? t('craft.new_next') : (s.count ? s.count + ' × ' : '') + s.names.join(' + '));
// craftNext: "Orb of Augmentation, then a new white one, then from the start". A new item that begins another round than this one
// is copied once, and its own first click is shown then: six clicks in a row nobody keeps in mind.
const craftNext = (x) => {
  const b = craftBlind(x), out = [], anew = b.back === 0 ? -1 : b.miss.findIndex((s) => s.do === 'new');
  const names = [b.first || x, ...(anew < 0 ? b.miss : b.miss.slice(0, anew))].map(craftStepSay);
  for (let i = 1, n = 0; i < names.length; i++) { // the same click again is one word, and how often at most
    n = names[i] === names[i - 1] ? n + 1 : 0;
    if (n > 1) out.pop();
    out.push(!n ? names[i] : n > 1 ? t('craft.then_same_n', { n }) : t('craft.then_same'));
  }
  if (anew >= 0) out.push(t('craft.then_new'));
  const all = out.join(t('craft.then_do')) + (anew >= 0 ? '' : t(b.back < 0 ? 'craft.then_copy' : b.back ? 'craft.then_so_on' : 'craft.then_again'));
  return all[0].toUpperCase() + all.slice(1);
};
// craftSpent: a click nobody copied is not counted, so it is always at least that.
const craftSpent = (n, s) => (n > 0 ? t('craft.spent_least', { cost: s }) : s);
// craftPaid is what was spent, against the average, and what it went into (nixny, 31.12.): { spent, luck: [class, text], mean, used, unseen }.
// luck: spent so far and what is left on average, less what all of it costs on average. null: nothing is spent.
function craftPaid(d, old) {
  if (!(d.spent > 0)) return null;
  const x = old || d, cost = craftColumn(Math.max(d.spent, x.mean || 0), d.div || x.div, S.lang), l = x.luck;
  const even = l !== undefined && Math.abs(l) < Math.max(0.5, x.mean * 0.02), more = l > 0;
  return { spent: d.unseen ? t('craft.about', { cost: cost(d.spent, true) }) : craftSpent(d.spent, cost(d.spent, true)), luck: l === undefined ? null : d.unseen ? ['', cost(x.mean, true)] : even ? ['', t('craft.luck_even')] : [more ? 'drueber' : 'drunter', t(more ? 'craft.luck_over' : 'craft.luck_under', { cost: cost(Math.abs(l), true) })],
    mean: l === undefined ? '' : d.unseen ? t('craft.luck_all') : t('craft.luck_mean', { cost: cost(x.mean, true) }), unseen: d.unseen ? t('craft.unseen') : '',
    used: (d.used || []).map((u) => t('craft.used_n', { n: u.n, name: u.do === 'new' ? t('craft.used_new') : u.name })) };
}
// craftNews says what the last click did, the first thing one wants to know: [kind, title, text]. null: there is nothing to say.
function craftNews(c) {
  const n = c.news;
  if (!n) return null;
  if (n.same) return ['', t('craft.news_same'), t('craft.news_same_text')];
  const came = (n.gained || []).map((i) => c.item.lines[i]).filter(Boolean), lost = n.lost || [];
  const list = (l) => l.map((x) => x.text).join(', ');
  const hit = came.filter((l) => l.goal), gone = lost.filter((l) => l.goal), rest = came.filter((l) => !l.goal), off = lost.filter((l) => !l.goal), fixed = (n.fixed || []).map((i) => c.item.lines[i]).filter(Boolean);
  // Hidden: a goal may have gone for it all the same.
  if (came.some((l) => l.hidden)) return gone.length ? ['weg', t('craft.news_lost'), list(gone) + '. ' + t('craft.news_well')] : ['vor', t('craft.news_well'), off.length ? t('craft.news_gone') + ' ' + list(off) : ''];
  if (!came.length && !gone.length && fixed.length) return [fixed.some((l) => l.goal) ? 'gut' : '', t('craft.news_fixed'), list(fixed)];
  if (!came.length && !gone.length && off.length) return ['vor', t('craft.news_gone'), list(off)];
  if (!came.length && !gone.length && !off.length && (n.rolled || []).length) return ['', t('craft.news_rolled'), list(n.rolled.map((i) => c.item.lines[i]).filter(Boolean))];
  if (!(c.goals || []).length && rest.length) return [n.prep ? 'vor' : '', t('craft.news_new'), [list(rest), off.length && t('craft.news_gone') + ' ' + list(off)].filter(Boolean).join(' · ')]; // nothing is wanted yet: nothing was missed
  const say = [gone.length && (hit.length ? t('craft.news_lost') + ' ' : '') + list(gone), hit.length && gone.length && t('craft.news_new') + ' ' + list(hit), hit.length && !gone.length && list(hit), rest.length && t('craft.news_new') + ' ' + list(rest), off.length && t('craft.news_gone') + ' ' + list(off), fixed.length && t('craft.news_fixed') + ' ' + list(fixed)].filter(Boolean);
  return [gone.length ? 'weg' : hit.length ? 'gut' : n.prep ? 'vor' : '', t(gone.length ? 'craft.news_lost' : hit.length ? 'craft.news_hit' : n.prep ? 'craft.news_prep' : 'craft.news_miss'), say.join(' · ')];
}
const craftNewsSign = (kind) => ({ gut: 'check', weg: 'warn', vor: 'pfeil' })[kind] || 'nochmal';
