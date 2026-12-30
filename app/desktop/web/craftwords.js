// How the crafting helper writes costs, chances and modifiers: on its card in the overlay (craftcard.js) and in its window
// (crafting.js) alike.
'use strict';

// Estimated figures have two digits: 194 would sound more exact than it is.
const twoDigits = (n) => { if (n < 10) return Math.round(n * 10) / 10; const k = 10 ** (Math.floor(Math.log10(n)) - 1); return Math.round(n / k) * k; };
// craftMoney writes a price, craftAbout an estimate; div: what a divine orb is worth in exalted orbs.
const craftMoney = (ex, div, lang) => (ex <= 0 ? '0 Ex' : ex < 1 ? t('craft.under_one') : worthOf(ex, { div }, lang));
const craftAbout = (ex, div, lang) => craftMoney(div > 0 && ex >= div ? twoDigits(ex / div) * div : ex < 1 ? ex : twoDigits(ex), div, lang);
// craftColumn writes estimates that stand below each other in one unit, the one that suits the first of them.
const craftColumn = (first, div, lang) => {
  const by = div > 0 && first >= 2 * div ? div : 1, unit = by > 1 ? ' Div' : ' Ex';
  return (ex) => (by === 1 && ex > 0 && ex < 1 ? t('craft.under_one') : twoDigits(ex / by).toLocaleString(lang === 'de' ? 'de-DE' : 'en-US', { maximumFractionDigits: by > 1 || ex < 10 ? 1 : 0 }) + unit);
};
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
const craftStepName = (s) => (s.do === 'new' ? t('craft.new', { name: s.names[0] }) : s.names[0]);
// The fast way starts anew to save clicks, even where that costs more.
const craftNewNote = (w) => t(w.kind === 'fast' ? 'craft.new_fast' : 'craft.new_text');
const craftStepNote = (w) => (w.next.do === 'new' ? craftNewNote(w) : (craftPrepares(w) ? t('craft.prep') + ' ' : '') + (w.lose >= 0.005 ? t('craft.lose', { odds: craftOdds(w.lose) }) : t('craft.safe')));
