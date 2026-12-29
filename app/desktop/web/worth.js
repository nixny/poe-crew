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
// itemWorth is worthOf for one item: an orb others are counted in is not worth "1" of itself.
function itemWorth(x, n, lang) {
  const { div = 0, chaos = 0 } = x, self = x.ex === div || x.ex === chaos;
  return worthOf(x.ex * n, { div: x.ex === div ? 0 : div, chaos: self ? 0 : chaos }, lang);
}
// signedPct writes a change: +12.5 %; short: from 10 % on without the decimal.
function signedPct(c, lang, short) {
  if (Math.abs(c) < 0.0005) c = 0;
  return (c > 0 ? '+' : c < 0 ? '−' : '±') + Math.abs(c * 100).toLocaleString(lang === 'de' ? 'de-DE' : 'en-US', { maximumFractionDigits: short && Math.abs(c) >= 0.1 ? 0 : 1 }) + ' %';
}
const trendCls = (c) => (c >= 0.05 ? 'up' : c <= -0.05 ? 'down' : '');
// trendWorth writes a point of an answer's trend in the money of today, or in what it is measured in if today's rate is
// not known (a league without a trade in divine orbs this hour).
const trendWorth = (p, x, lang) => (x.trend.in === 'ex' ? worthNum(p, lang) + ' Ex' : x.div > 0 ? worthOf(p * x.div, { div: x.div, chaos: x.ex === x.chaos ? 0 : x.chaos }, lang) : worthNum(p, lang) + ' Div');
// trendLine draws the last days as a line with a dot at its end (trend.go). A day without a price is bridged. label(p, i)
// gives a day its text under the mouse; without it nothing can be pointed at (the overlay).
function trendLine(trend, w, height, label) {
  const at = trend.points, known = at.filter((p) => p !== null), low = Math.min(...known), span = Math.max(...known) - low;
  const x = (i) => 4 + i * (w - 8) / Math.max(1, at.length - 1);
  const y = (p) => (span > 0 ? height - 4 - (p - low) / span * (height - 8) : height / 2);
  const make = (tag, attrs, ...kids) => { const n = document.createElementNS('http://www.w3.org/2000/svg', tag); for (const k in attrs) n.setAttribute(k, attrs[k]); n.append(...kids); return n; };
  const spot = [];
  at.forEach((p, i) => { if (p !== null) spot.push([x(i).toFixed(1), y(p).toFixed(1), p, i]); });
  const end = spot[spot.length - 1];
  const svg = make('svg', { class: 'trend', width: w, height, viewBox: `0 0 ${w} ${height}`, 'aria-hidden': 'true' },
    make('polyline', { points: spot.map((s) => s[0] + ',' + s[1]).join(' '), fill: 'none', stroke: 'currentColor', 'stroke-width': 2, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' }),
    make('circle', { cx: end[0], cy: end[1], r: 3.5, fill: 'currentColor' }));
  if (label) {
    for (const s of spot) {
      const text = make('title', {});
      text.textContent = label(s[2], s[3]);
      svg.append(make('g', { class: 'day' }, make('rect', { x: s[0] - w / at.length / 2, y: 0, width: w / at.length, height, fill: 'transparent' }), make('circle', { cx: s[0], cy: s[1], r: 3.5, fill: 'currentColor' }), text));
    }
  }
  return svg;
}

// partName: the campaign's parts in the player's language, also where the build says "Act 3".
const partName = (name) => name.replace(/^Act (\d+)(?= - |$)/, (all, act) => t('builds.act', { n: act }));
