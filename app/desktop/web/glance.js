// What the overlay menu's first rows fold out to (glance.go): prices, the item checked last, the build.
'use strict';

const G = { data: {}, at: {}, busy: '', pics: {} };

// glanceOf returns what is known for a row, and asks the app for it: at once, then every few seconds while it is open.
function glanceOf(what) {
  if (!what) return null;
  if (G.busy !== what && Date.now() - (G.at[what] || 0) > 5000) {
    G.busy = what;
    fetch('/api/glance?what=' + what, { headers: { 'X-PoeCrew-UI': SECRET } }).then((r) => r.json()).catch(() => ({ error: 'app.unreachable' }))
      .then((d) => { G.data[what] = d; G.at[what] = Date.now(); if (G.busy === what) G.busy = ''; });
  }
  return G.data[what] || null;
}

function glancePic(pic) {
  const img = el('img', '');
  img.alt = '';
  if (!G.pics[pic]) {
    G.pics[pic] = fetch('/api/art?p=' + encodeURIComponent(pic), { headers: { 'X-PoeCrew-UI': SECRET } })
      .then((r) => (r.ok ? r.blob() : null)).then((b) => (b ? URL.createObjectURL(b) : '')).catch(() => '');
  }
  G.pics[pic].then((url) => { if (url) img.src = url; else delete G.pics[pic]; });
  return img;
}

function glanceRow(name, worth, small, cls, pic) {
  const row = el('div', 'omx-r');
  if (pic) row.append(glancePic(pic));
  row.append(el('span', '', name));
  if (worth) row.append(el('b', '', worth));
  if (small) row.append(el('small', cls || '', small));
  return row;
}

function glanceBox(what) {
  const box = el('div', 'omx addon'), d = glanceOf(what), lang = langNow;
  const note = (text) => el('p', 'omx-n', text);
  if (!d) box.append(note(t('glance.load')));
  else if (d.error) box.append(note(t(what === 'prices' ? 'glance.no_prices' : 'glance.load')));
  else if (what === 'prices') {
    box.append(note(d.league), ...d.rows.map((x) => glanceRow(x.name, worthOf(x.ex, x.id.endsWith('/CurrencyModValues') ? { chaos: d.chaos } : x.id.endsWith('/CurrencyRerollRare') ? {} : d, lang),
      x.change === undefined || x.change === null ? '' : signedPct(x.change, lang, true), trendCls(x.change || 0))));
  } else if (what === 'item') {
    const x = d.item, worth = x && x.ex > 0;
    if (!x || x.how === 'empty') box.append(note(t('glance.no_item', { key: ovKey('item') })));
    else box.append(glanceRow(x.name, worth ? worthOf(x.ex * (x.stack || 1), x, lang) : t('glance.no_worth'), worth && x.trend ? signedPct(x.trend.change, lang, true) : '', worth && x.trend ? trendCls(x.trend.change) : ''));
    if (worth && x.trend) box.append(trendLine(x.trend, 300, 40));
  } else if (!d.name) box.append(note(t('glance.no_build')));
  else {
    const soon = d.next.length && d.next[0].from;
    box.append(note([d.name, d.level > 0 && t('glance.level', { n: d.level })].filter(Boolean).join(' · ')), el('h4', '', t(soon ? 'glance.next' : 'glance.now')),
      ...d.next.map((x) => glanceRow(x.name, '', x.from ? t('glance.from', { n: x.from }) : '', '', x.pic)));
  }
  return box;
}
