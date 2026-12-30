// How the crafting helper writes costs, chances and modifiers: on its card in the overlay (craftcard.js) and in its window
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
const craftCount = (n, lang) => twoDigits(n).toLocaleString(lang === 'de' ? 'de-DE' : 'en-US', { maximumFractionDigits: n < 10 ? 1 : 0 });
// craftOdds writes a chance as "7 of 100", the way people count tries.
const craftOdds = (p) => (p > 0 && p < 0.01 ? t('craft.odds_rare') : t('craft.odds', { n: Math.min(p < 1 ? 99 : 100, Math.round(p * 100)) }));
// craftText: a modifier with its range as "26–30"; craftLeast: "at least +26 to …", the lower end only.
const craftText = (s) => s.replace(/\((-?[\d.]+)-(-?[\d.]+)\)/g, '$1–$2');
const craftLeast = (s) => s.replace(/\((-?[\d.]+)-(-?[\d.]+)\)/g, '$1').replace(/[+-]?\d/, (n) => t('craft.least') + n);
// craftTier: "tier 3 or better: 26–30", its values without the words around them.
const craftTier = (n, s) => { const r = [...s.matchAll(/\((-?[\d.]+)-(-?[\d.]+)\)/g)].map((m) => m[1] + '–' + m[2]).join(' / ') || (/[\d.]+%?/.exec(s) || [''])[0]; return t(n > 1 ? 'craft.tier_or' : 'craft.tier_best', { n }) + (r ? ': ' + r : ''); };
// A click that only prepares: hardly ever a hit by itself, and yet the way is short.
const craftPrepares = (w) => w.hit[1] < 0.2 && w.steps * w.hit[1] < 0.5 && w.works > 0.5;
const craftStepName = (s) => (s.do === 'new' ? t('craft.new', { name: s.names[0] }) : (s.count ? s.count + ' × ' : '') + s.names[0]);
// The fast way starts anew to save clicks, even where that costs more.
const craftNewNote = (w) => t(w.kind === 'fast' ? 'craft.new_fast' : 'craft.new_text');
const craftStepNote = (w) => (w.next.do === 'new' ? craftNewNote(w) : (craftPrepares(w) ? t('craft.prep') + ' ' : '') + (w.lose >= 0.005 ? t('craft.lose', { odds: craftOdds(w.lose) }) : t('craft.safe')));
