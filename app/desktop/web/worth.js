// What something is worth, in the currency players name for it: divine orbs from one on, else chaos orbs, else exalted
// orbs. Used by the tools' windows and the overlay's price card.
'use strict';

// worthNum writes an amount as short as it stays useful: 3,664 · 41.5 · 2.35 · 0.013.
function worthNum(v, lang) {
  const o = v >= 100 ? { maximumFractionDigits: 0 } : v >= 10 ? { maximumFractionDigits: 1 } : v >= 1 ? { maximumFractionDigits: 2 } : { maximumSignificantDigits: 2 };
  return v.toLocaleString(lang === 'de' ? 'de-DE' : 'en-US', o);
}
// worthOf names a value in exalted orbs; rates: {div, chaos}, what one of them is worth in exalted orbs (0: not known).
function worthOf(ex, rates, lang) {
  const { div = 0, chaos = 0 } = rates || {};
  if (div > 0 && ex >= div) return worthNum(ex / div, lang) + ' Div';
  if (chaos > 0 && ex >= chaos) return worthNum(ex / chaos, lang) + ' Chaos';
  return worthNum(ex, lang) + ' Ex';
}
