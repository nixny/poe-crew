// Crew dashboard: the pages Kampagne, Endgame and Könige: one theme per section, every number
// belongs to one phase (campaign or endgame), a filter
// "all / me", and a clear empty state where the server does not deliver a number yet. They use app.js's helpers
// (h, t, api, ic, avatar, empty, fmtNum, ago, placeName, …); app.js routes to pageCampaign, pageEndgame, pageKings
// and uses topic and tile. Loaded before app.js (index.html).
//
// Numbers the server may add later (all optional, each part shows as soon as its field is there):
//   per player: camp {secs, done, acts{"1".."6"}, deaths}, afk_secs, afk_max_secs, endgame_secs, deaths_part {campaign,
//   endgame}, death_streak_best {campaign|endgame: {n, area, ts}}, last_death {area, ts, part}, crashes {campaign,
//   endgame}, fun {hits, rolls}, map_best_mine {map: secs}, maps_per_hour (all time; 0: too little time), maps_distinct,
//   maps_by_level {lvl: runs}, map_levels {from, to, maps, last {from, to, maps}} (levels gained by maps), act_bosses
//   {act: {how: alone|together|help|"", who: [account]}}, today {maps, deaths, level_from, level_to}, worst_area {area, n},
//   end_time {maps, hideout, town, camp, other}: secs, counters {name: n}, crash {reasons, hour_max, disconnects}, hours
//   {maps [24], deaths [24]}; in maps: clean_best, death_best, lost, slowest.
//   crew: area_deaths {campaign|endgame: [{area, n, by}]} and map_catalog [{map, runs, deaths, avg_secs, best_secs, best_by, by}],
//   by: [{account, n}] whose deaths most; death_streaks [{account, n, area, ts, part}] (the 20 longest of each part),
//   death_streak_totals {campaign|endgame: {n, deaths}}, maps_by_day [{day, n, avg_secs}], maps_per_hour, together [{a, b, secs}],
//   milestones [{key, account, ts}], milestones_open [{key, have, need}], deaths_by_hour [24], crown_since {crown: ts},
//   today {maps, deaths_campaign}.
//   Persons are account IDs (names from players[]); map_best[].by is a name. ?since and ?tz filter by time.
//   GET /api/v2/crew/maps?account=&before=&n= : {maps: [{ts, account, map, lvl, secs, deaths, lost, unique, level, boss}], more}, newest first.
// Design rule: a missing value keeps its place with an empty state, no other value stands in.
// Design rule: every number has one place. The tiles on top are the crew's, the table has each
// player's, a card shows only what neither says, and who is the best at something stands on Könige.
'use strict';

// ── Parts of the game (keys from the server's gamePart) ──────────────────────

function partName(k) {
  if (k === 'maps') return t('compare.part_maps');
  if (k === 'other') return t('compare.part_other');
  return t(k[0] === 'c' ? 'compare.part_cruel' : 'compare.part_act', { n: k.slice(1) });
}

function partOrder(a, b) {
  const rank = (k) => k === 'maps' ? 2000 : k === 'other' ? 3000 : (k[0] === 'c' ? 1000 : 0) + Number(k.slice(1));
  return rank(a) - rank(b);
}

// The solo server's dashboard: there is nobody to compare with. No switch "all / me", no places, crew
// averages and tables of one row, no Könige (app.js); what is left speaks to the player (tS: key + "_solo").
const alone = () => Boolean(S.info && S.info.solo);
const tS = (key, vars) => t(alone() ? key + '_solo' : key, vars);
const whoAt = (name, area) => (alone() ? area || '–' : name + (area ? ' · ' + area : '')); // alone the name is always the same

const isCampPart = (k) => k[0] === 'a' || k[0] === 'c';

// ── Who counts where ──────────────────────────────
// Who never played counts nowhere: no row, no place, no average, not in "x of y" (the crew bar still shows them).
// A rate says something only with enough behind it, or everybody who has just begun leads the lists: the campaign's
// rates count once the campaign is finished, the endgame's from RATED_MAPS of the maps they are made of. That is
// always the number of all time, also in a week or a day. Plain bests are open to everyone who played.
// The server says who has played (has_played), and its crowns have the same minimum (triggers.CrownMin).

const RATED_MAPS = 25;
const campDone = (x) => Boolean(x.camp && x.camp.done);
const ratedMaps = (x) => x.ever.total >= RATED_MAPS; // deaths per map, share without a death
const ratedFast = (x) => x.ever.fast_runs >= RATED_MAPS; // time per map: only maps without a death have one
// What is missing, for a row that is not rated yet.
const NEED = { camp: () => t('st.need_camp'), maps: () => t('st.need_maps', { n: RATED_MAPS }), fast: () => t('st.need_fast', { n: RATED_MAPS }) };

// ── Formatting ──────────────────────────────────────────────────────────────

const HEAT = ['#1d2c58', '#25397a', '#2e479c', '#3a58bd', '#4C7BD6']; // the design's heat map steps

function fmtHM(secs) {
  if (!secs) return '–';
  const m = Math.round(secs / 60);
  return Math.floor(m / 60) + ':' + String(m % 60).padStart(2, '0') + ' h';
}

function fmtMS(secs) { const s = Math.round(secs || 0); return s ? Math.floor(s / 60) + ':' + String(s % 60).padStart(2, '0') : '–'; }

const num = (n) => fmtNum(n || 0, 0); // whole numbers with the language's thousands separator
// tn is t() for a count: with exactly one it takes the text key_1 ("1 Run", not "1 Runs").
const tn = (key, n) => { const one = t(key + '_1'); return Number(n) === 1 && one !== key + '_1' ? one : t(key, { n }); };
const nb = (txt) => String(txt).replace(/ /g, '\u00a0'); // short values stay on one line
const pct = (a, b) => (b ? Math.round(a / b * 100) : 0);
const day = (ts) => (ts ? new Date(ts * 1000).toLocaleDateString(S.lang, { day: '2-digit', month: '2-digit' }) : '');
const sum = (list, f) => list.reduce((a, x) => a + (f(x) || 0), 0);

// ── Data ────────────────────────────────────────────────────────────────────

// midnight is the start of the day n days ago. A week is today and the six days before it, as in "maps per day" (weekOf).
const midnight = (n) => { const x = new Date(); x.setHours(0, 0, 0, 0); x.setDate(x.getDate() - n); return Math.floor(x / 1000); };

// crewStats loads the crew's numbers once per page: per account the main character, campaign and endgame deaths and
// the member (picture, status) from the crew bar; only who has played. "me" keeps only the own row (the design's filter Alle / Ich).
// The period (all time / week / today) counts deaths, streaks and maps. What the server keeps as a sum only (times,
// levels, crashes) stays the total; cdAll are the campaign deaths of all time, cdTimed those of them the app was there
// for (camp.deaths), for the rates over play time: deaths read from an old game log have no time to go with them.
// everything: the crowns page has no period switch and never takes over another page's.
async function crewStats(everything) {
  const tz = -new Date().getTimezoneOffset();
  const since = everything ? 0 : S.stWhen === 'week' ? midnight(6) : S.stWhen === 'today' ? midnight(0) : 0;
  const ask = (from) => api('GET', '/api/v2/crew/stats?tz=' + tz + (from ? '&since=' + from : ''));
  const [r, all0] = await Promise.all([ask(since), since ? ask(0) : null]);
  if (!r.ok || (all0 && !all0.ok)) return null;
  const everCd = Object.fromEntries((all0 || r).data.players.map((p) => [p.account, (p.deaths_part || {}).campaign]));
  const everMaps = Object.fromEntries((all0 || r).data.players.map((p) => [p.account, p.maps]));
  const d = r.data;
  const mem = Object.fromEntries((S.members || []).map((m) => [m.id, m]));
  const crew = d.players.map((p) => {
    const chars = d.characters.filter((c) => c.account === p.account);
    const ch = chars.find((c) => c.main) || chars.slice().sort((a, b) => (b.level || 0) - (a.level || 0))[0] || {};
    const by = {};
    for (const c of chars) for (const [k, n] of Object.entries(c.deaths_by || {})) by[k] = (by[k] || 0) + n;
    const part = p.deaths_part || {};
    const cd = part.campaign ?? Object.entries(by).filter(([k]) => isCampPart(k)).reduce((a, [, n]) => a + n, 0); // campaign deaths
    const cdAll = everCd[p.account] ?? cd;
    const endd = part.endgame ?? ((p.maps && p.maps.deaths) || 0);
    const m = mem[p.account] || { id: p.account, name: p.name };
    const last = p.last_death && p.last_death.ts >= since ? p.last_death : null; // the server names the last one ever
    // played is all the time the game ran: play_secs leaves the time away out, a character's played has it in.
    return { ...p, cdAll, cdTimed: (p.camp || {}).deaths ?? cdAll, last_death: last, maps: { total: 0, deaths: 0, ...p.maps }, ever: { total: 0, fast_runs: 0, ...everMaps[p.account] }, ch, by, cd, endd, level: ch.level || 0, played: p.play_secs ? p.play_secs + (p.afk_secs || 0) : sum(chars, (c) => c.played), member: m, chars,
      mine: !!S.me && p.account === S.me.id };
  });
  // Deaths per act of the period, when the server knows the act of every campaign death in it. A crew brought over
  // before the history noted the act has none: then the acts stay the total and the page says so (actsAll).
  const actSum = (by) => Object.entries(by || {}).reduce((a, [k, n]) => a + (isCampPart(k) ? n : 0), 0);
  const actsAll = since > 0 && d.players.some((p) => actSum(p.deaths_by) !== ((p.deaths_part || {}).campaign || 0));
  if (since && !actsAll) d.players.forEach((p, i) => { crew[i].by = p.deaths_by || {}; });
  const all = crew.filter((x) => x.has_played);
  const rows = S.stWho === 'me' ? all.filter((x) => x.mine) : all;
  const byAcc = Object.fromEntries(crew.map((x) => [x.account, x]));
  const nameOf = (id) => (byAcc[id] ? byAcc[id].name : '');
  const bestByName = (v) => (byAcc[v] ? byAcc[v].name : v || ''); // map_catalog may name an account
  return { ...d, miles: (all0 || r).data.milestones, miles_open: (all0 || r).data.milestones_open, all, rows, byAcc, nameOf, bestByName, period: since > 0, actsAll };
}

// ── Building blocks of the design ───────────────────────────────────────────

const pl = (row) => h('span', { class: 'pl' }, avatar({ ...row.member, level: row.level }, row.member.status), row.name + (row.mine ? ' ' + t('stats.you') : ''));
// Who plays two characters or more has a line for each below their own (nixny, 30.12.: "die sollen in der tabelle
// verschieden angezeigt werden"): name, class, the link to its build, level and campaign deaths. The place in the ranking,
// the act and the times are counted per player, so they stay in the player's line.
const charView = (x, name) => ((x.member || {}).characters || []).find((c) => c.name === name) || {};
// playsNow: the game runs, and a level-up or a death named this one. The log names nobody at the choice of characters:
// after that it is only the one played last, until the next one is named.
const playsNow = (x, name) => { const v = charView(x, name); return !['live', 'afk'].includes((x.member || {}).status) || !v.last ? '' : t(v.now ? 'profile.char_now' : 'profile.char_last'); };
const charName = (x, c, more = '') => { const url = webLink(charView(x, c.name).build_url);
  return [h('b', {}, c.name), playsNow(x, c.name) ? h('span', { class: 'jetzt' + (charView(x, c.name).now ? '' : ' mut') }, playsNow(x, c.name)) : '',
    h('small', {}, [c.class, more].filter(Boolean).join(' · '), url ? [c.class || more ? ' · ' : '', h('a', { class: 'lnk', href: url, rel: 'noopener noreferrer', target: '_blank' }, t('crew.build'))] : '')]; };
const charRows = (x, cells) => (x.chars.length < 2 ? [] : x.chars.slice().sort((a, b) => (b.main ? 1 : 0) - (a.main ? 1 : 0) || (b.level || 0) - (a.level || 0)).map((c) => {
  const [name, now, small] = charName(x, c); // one line here: the class first, then who plays
  return h('tr', { class: 'cr' + (x.mine ? ' mine' : '') }, h('td', { class: 'rk' }), h('td', {}, name, small, now), ...cells(c));
}));
const charCamp = (c) => Object.entries(c.deaths_by || {}).reduce((a, [k, n]) => a + (isCampPart(k) ? n : 0), 0);
// campOpen: its number does not fit the player's above it. Some of its deaths have no act (the interludes), or it died
// before it was in the profile and the player's count leaves that out.
const campOpen = (x, c) => { const n = sum(x.chars, charCamp); return n > x.cd || !!(c.deaths_by || {}).other && n !== x.cd; };
const th2 = (icon, label) => h('th', {}, icon ? ic(icon) : '', label);
const mean = (list) => (list.length ? sum(list, (v) => v) / list.length : 0);
// avgRow is a table's last row in grey: the crew's average per column; lead: columns before the player.
const avgRow = (lead, ...cells) => h('tr', { class: 'avg' }, lead ? h('td', { class: 'rk' }) : '',
  h('td', {}, h('span', { class: 'pl' }, h('span', { class: 'avgm', 'aria-hidden': 'true' }, 'Ø'), t('stats.crew'))), ...cells);
const rtd = (v, cls) => h('td', { class: 'r' + (cls ? ' ' + cls : '') }, v);
const bestTd = (v) => rtd([ic('krone', 's'), v], 'best'); // the crew's best of a column: red with a crown
// withAvg draws the average as a grey dashed line over columns, hours or a curve (--avg-y, data-avg).
const withAvg = (el, v, max, top = 1) => { if (v > 0 && max > 0) { el.setAttribute('data-avg', 'Ø ' + fmtNum(v, v < 10 ? 1 : 0)); el.style.setProperty('--avg-y', (v / max * top).toFixed(3)); } return el; };
const topic = (id, icon, title, ...body) => h('section', { class: 'topic', id }, h('div', { class: 'th' }, h('span', { class: 'mk' }, ic(icon)), h('h2', {}, title)), ...body);
const tile = (icon, k, v, s, big, who) => h('div', { class: 'tile' + (big ? ' big' : '') },
  h('span', { class: 'k' }, big ? h('span', { class: 'mk' }, ic(icon), big === 'plain' ? '' : ic('krone', 'crown')) : ic(icon, 's'), k), who || '', h('span', { class: 'v' }, v), s ? h('span', { class: 's' }, s) : '');
const rec = (icon, title, who, x, crown, cnt) => h('div', { class: 'rec' }, h('span', { class: 'mk' }, ic(icon), crown ? ic('krone', 'crown') : '', cnt ? h('span', { class: 'cnt' }, cnt) : ''),
  h('div', {}, h('div', { class: 't' }, title), h('div', { class: 'w' }, who)), h('span', { class: 'x' }, x));
// topBy: whose deaths most, as the server lists them (at most three): the first with a picture, all of them in the hint.
const topBy = (d, e) => { const l = ((e || {}).by || []).filter((b) => d.byAcc[b.account]); return l.length ? hint(nameNote(d.byAcc[l[0].account], '×' + l[0].n), l.map((b) => d.nameOf(b.account) + ' ×' + b.n).join(', ')) : ''; };
const hint = (el, text) => { el.title = text; return el; };
const who = (x) => h('span', { class: 'who' }, avatar({ ...x.member, level: x.level }), x.name);
const setVar = (el, name, v) => { el.style.setProperty(name, v); return el; }; // data: sizes and heights from the numbers
// sty sets layout the design's markup carries inline (the page's CSP allows no style attributes, only the CSSOM).
const gap = (el) => { el.classList.add('mt16'); return el; }; // the design's distance to the block above
const sty = (el, css) => { Object.assign(el.style, css); return el; };

// sideways lets a wide table scroll in itself, so the page keeps the window's width on a phone.
const sideways = (table) => sty(h('div', {}, table), { overflowX: 'auto' });

// sc is the design's stat card (.sc): header with icon, title and chip, a body, and an optional text behind "Mehr zeigen".
function sc(icon, title, chip, body, more) {
  const card = h('article', { class: 'sc', tabindex: '0' }, h('header', {}, h('span', { class: 'mk f' }, ic(icon)), h('b', {}, title), chip ? h('span', { class: 'chip2' }, chip) : ''), ...[].concat(body));
  if (more) {
    const btn = h('button', { class: 'morebtn', 'aria-expanded': 'false' }, t('st.more'), ic('runter', 's'));
    btn.onclick = () => { const o = card.classList.toggle('open'); btn.setAttribute('aria-expanded', String(o)); btn.firstChild.textContent = t(o ? 'st.less' : 'st.more'); };
    card.append(h('div', { class: 'more' }, h('p', {}, more)), btn);
  }
  return card;
}

// big is the large number of a stat card.
const big = (v, unit, delta) => h('div', { class: 'big' }, h('span', { class: 'num' }, v), unit ? h('small', {}, unit) : '', delta ? h('span', { class: 'delta' }, delta) : '');

// brow is one bar row "yours vs. the crew's best and average" (.brow): lower is better.
function brow(label, mine, best, avg, max, bestText, avgText, fmt = fmtMS) {
  const bar = h('span', { class: 'bar' }, sty(h('i'), { width: Math.min(100, mine / max * 100) + '%' }), // data: own time
    best ? sty(h('b'), { left: Math.min(100, best / max * 100) + '%' }) : '', avg ? sty(h('u'), { left: Math.min(100, avg / max * 100) + '%' }) : ''); // data: crew best, average
  return h('div', { class: 'brow' + (mine && best && mine <= best ? ' top' : '') }, h('span', {}, label), bar, h('span', { class: 'm' }, mine ? fmt(mine) : '–'), h('span', { class: 'b' }, bestText, avgText ? h('small', {}, avgText) : ''));
}

// mbar is a plain bar row (.brow with .bar.mut): label, share, value.
function mbar(label, share, value, note, avg) {
  const i = h('i');
  i.style.width = Math.round(share * 100) + '%'; // data: share of the largest
  const u = avg ? sty(h('u'), { left: Math.min(100, avg * 100) + '%' }) : ''; // data: the average, grey
  return h('div', { class: 'brow' + (share >= 1 ? ' top' : '') }, h('span', {}, label), h('span', { class: 'bar mut' }, i, u), h('span', { class: 'm' }, value), h('span', { class: 'b' }, note || ''));
}

// kc is a card of "Kurioses" (.kc): icon, label, value, unit, explanation.
const kc = (icon, label, v, unit, desc) => h('article', { class: 'kc', tabindex: '0' }, h('span', { class: 'mk f' }, ic(icon)), h('span', { class: 'kl' }, label),
  h('span', { class: 'kv' }, h('span', { class: 'num' }, v), unit ? h('small', {}, unit) : ''), h('span', { class: 'kd' }, desc));


// guess is the design's "Vermutung" block: a value the log does not state, inferred.
const guess = (title, text, pills) => h('div', { class: 'guess' }, h('span', { class: 'gtag' }, ic('auge', 's'), t('st.guess')), h('b', {}, title), h('p', {}, text),
  pills && pills.length ? h('div', { class: 'pills' }, ...pills.map((p) => h('span', {}, ic('boss', 's'), p))) : '');

// nameNote is "who" at the end of a bar: picture, name, how often.
const nameNote = (x, n) => (x ? h('span', { class: 'wer' }, avatar({ ...x.member, level: x.level }), h('span', {}, x.name), n) : '');

// heatCell colours a cell by its share of the largest value (the design's heat steps).
function heatCell(n, max) {
  if (!n) return h('td', {}, '–');
  const step = Math.min(HEAT.length - 1, Math.floor(n / max * HEAT.length));
  return h('td', {}, h('span', { class: 'c ' + (n === max ? 'top' : 'q' + (step + 1)) }, String(n))); // .c.q1 … .c.q5, the highest .c.top
}

// filters are the page's switches (the design's .filters): who (all / me) and when (all time / week / today; the
// server counts by time with ?since).
function filters() {
  const seg = (key, v, label, def) => h('button', { 'aria-pressed': String((S[key] || def) === v), onclick: () => { S[key] = v; render(); } }, ic('check', 's'), label);
  return h('div', { class: 'filters' }, alone() ? '' : h('div', { class: 'seg', 'aria-label': t('st.who') }, seg('stWho', 'all', t('st.all'), 'all'), seg('stWho', 'me', t('st.me'), 'all')),
    h('div', { class: 'seg', 'aria-label': t('st.when') }, seg('stWhen', 'all', t('st.all_time'), 'all'), seg('stWhen', 'week', t('st.week'), 'all'), seg('stWhen', 'today', t('st.today'), 'all')));
}

// periodNote says under the head what the chosen period does not change.
const periodNote = (d, key) => (d && d.period ? h('p', { class: 'note2' }, t(key)) : '');

// soon is the value of a tile or record whose number the server does not deliver yet (the place stays).
const SOON = '–';

// sorter sorts a table by a click on a column's head (there are no menus above the tables).
// cols: { id: [value, up, need] }. value(row) is a number, or null when there is none: that row is always last. up: the
// smallest is the best. need: what a row without a value lacks (NEED). Such rows stand below the average, grey, under a line
// that says it once. The best come first, a second click turns the list around. A row's place and the crown stay those of the
// best order; sorted by name they are those of the first column. The same value is the same place (1, 1, 3), and every
// first one has the crown: values with a place are rounded as the page shows them. Ties keep the order of
// rows. first: null leaves the rows as they come until the first click. S[key] holds the choice, so drawing the page
// again does not lose it.
function sorter(key, cols, first, rows) {
  const names = rows.map((x) => x.name).sort((a, b) => a.localeCompare(b));
  cols = { name: [(x) => names.indexOf(x.name), true], ...cols };
  const { by, turned } = S[key] && cols[S[key].by] ? S[key] : { by: first, turned: false };
  const order = (id) => {
    if (!id) return { has: [], none: rows };
    const [val, up] = cols[id];
    return { has: rows.filter((x) => val(x) !== null).sort((a, b) => (up ? 1 : -1) * (val(a) - val(b))), none: rows.filter((x) => val(x) === null) };
  };
  const { has, none } = order(by);
  const rankBy = by === 'name' ? first : by;
  const ranked = order(rankBy).has;
  const place = (x) => { // 0: no value, no place
    const v = rankBy && cols[rankBy][0](x);
    return ranked.includes(x) ? 1 + ranked.findIndex((y) => cols[rankBy][0](y) === v) : 0;
  };
  const lacks = (x) => (by && cols[by][2] && cols[by][0](x) === null ? cols[by][2]() : ''); // what the sorted column misses
  const pick = async (e) => {
    const id = e.currentTarget.dataset.sort, focused = document.activeElement === e.currentTarget;
    S[key] = { by: id, turned: id === by && !turned };
    await render();
    const again = focused && document.querySelector(`[data-sort="${id}"][data-table="${key}"]`); // the keyboard stays where it was
    if (again) again.focus({ preventScroll: true });
  };
  return {
    list: [...(turned ? has.slice().reverse() : has), ...none],
    place: (x) => (place(x) === 1 ? ic('krone', 's') : lacks(x) ? '' : String(place(x) || '–')),
    // red head, red values; .nwv is a value that is not rated yet
    cls: (id, x) => (cols[id][0](x) === null ? (cols[id][2] ? 'nwv' : '') : by === id ? 'srt' : ''),
    row: (x) => [x.mine ? 'mine' : '', lacks(x) ? 'nw' : ''].filter(Boolean).join(' ') || null,
    name: (x) => h('td', { class: by === 'name' ? 'srt' : null }, pl(x)),
    // body draws the rows: draw(row) is a tr or, with a row that opens, [tr, tr]. avg is the average's row or ''.
    body(draw, avg) {
      const rated = this.list.filter((x) => !lacks(x)), rest = this.list.filter(lacks);
      const below = rest.flatMap(draw);
      const cells = below.length ? [...below[0].children] : [], rk = cells.length > 0 && cells[0].className === 'rk';
      return h('tbody', {}, ...rated.flatMap(draw), avg || '', below.length ? h('tr', { class: 'nwt' }, rk ? h('td', { class: 'rk' }) : '',
        h('td', { colspan: String(cells.length - (rk ? 1 : 0)) }, h('b', {}, t('st.not_rated')), lacks(rest[0]))) : '', ...below);
    },
    th: (id, icon, label, cls = 'r', title = '') => h('th', { class: cls || null, title: title || null, 'aria-sort': by !== id ? 'none' : Boolean(cols[id][1]) !== turned ? 'ascending' : 'descending' },
      h('button', { class: 'sortb', type: 'button', 'data-sort': id, 'data-table': key, onclick: pick }, icon ? ic(icon) : '', label)),
  };
}

// jump lists a page's topics (.secnav). app.js puts it into the crew bar, beside the players.
const jump = (links) => h('nav', { class: 'secnav', 'aria-label': t('st.sections') }, ...links.map(([id, icon, label]) =>
  h('a', { href: '#' + id, title: label, onclick: (e) => { e.preventDefault(); const el = document.getElementById(id); if (el) el.scrollIntoView({ behavior: 'smooth' }); } }, ic(icon, 's'), h('span', {}, label))));

const kinglink = () => alone() ? '' : h('a', { class: 'kinglink', href: '#/koenige' }, h('span', { class: 'mk f' }, ic('krone')), h('span', {}, h('b', {}, t('stats.kings_link')), t('stats.kings_link_sub')), ic('pfeil'));

const head = (title, lead) => h('div', { class: 'phead' }, h('div', {}, h('h1', {}, title), h('p', {}, lead)), filters());

// ── Kampagne ────────────────────────────────────────────────────────────────

const STREAK_MIN = 3; // fewer deaths in a row are no streak (as in the list of all streaks)
const campSecs = (x) => (x.camp && x.camp.secs) || 0;
// actSecs is the time of a finished act; the act someone is in has none yet (server: campOf).
const actSecs = (x, n) => (x.camp && x.camp.acts && x.camp.acts[n]) || 0;
// campActs lists the places of the campaign the crew has times for, in the game's order (acts 1…, interludes 101…,
// cruel 201…; keys as the server's ranks).
const campActs = (rows) => [...new Set(rows.flatMap((x) => Object.keys((x.camp && x.camp.acts) || {})))].filter((k) => Number(k) < 1000).sort((a, b) => Number(a) - Number(b));
const actLabel = (k) => placeName(Number(k));

async function pageCampaign() {
  const r = await api('GET', '/api/v2/crew');
  const c = r.data && r.data.crew;
  if (!c) { await refreshMe(); return pageNoCrew(); }
  const out = [jump([['k-fort', 'level', t('stats.progress')], ['k-zeit', 'zeit', t('stats.times')], ['k-tod', 'tod', t('stats.deaths')],
    ['k-tempo', 'rakete', t('stats.tempo')], ['k-boss', 'boss', t('stats.bosses')]].filter(([id]) => !alone() || (id !== 'k-fort' && id !== 'k-boss'))),
  head(t('nav.campaign'), tS('st.camp_lead'))];
  out.push(...crewNotices(c));
  const d = (await crewStats()) || { rows: [], all: [] };
  const rows = d.rows;
  const any = rows.some((x) => x.level || x.cd || x.rank);
  if (!any) return out.concat(empty('level', t('stats.no_data_title'), tS('stats.no_data')), kinglink());

  // Kopf-Bento: the fastest campaign big; deaths, who is through, deaths per hour, who is on the way.
  const timed = rows.filter((x) => campSecs(x) && x.camp.done).sort((a, b) => campSecs(a) - campSecs(b));
  const deaths = sum(rows, (x) => x.cd);
  // Averages per head count who has played the campaign: a member who only just joined says nothing about it.
  const inCamp = rows.filter((x) => campSecs(x) || x.cdAll);
  const perHead = inCamp.length ? deaths / inCamp.length : 0;
  const campHours = sum(rows, campSecs) / 3600;
  const perHour = campHours ? fmtNum(sum(rows, (x) => x.cdTimed) / campHours, 1) : ''; // over all play time: the period has none of its own
  out.push(periodNote(d, 'st.period_camp'));
  const live = (S.members || []).filter((m) => m.status === 'live' && m.rank && m.rank < 1000).sort((a, b) => b.rank - a.rank || (b.level || 0) - (a.level || 0)); // the furthest gives the tile its act
  const anyCamp = rows.some(campSecs);
  const solo = alone() ? rows[0] : null; // the one player: own values instead of comparisons
  if (solo) {
    const done = campDone(solo), at = live.length && live[0].area, today = !d.period && d.today && d.today.deaths_campaign;
    out.push(h('div', { class: 'bento' },
      tile('zeit', t('st.camp_time'), campSecs(solo) ? fmtHM(campSecs(solo)) + (done ? '' : ' …') : SOON, done ? '' : t(campSecs(solo) ? 'st.still_running' : 'st.collects'), 'plain', who(solo)),
      tile('tod', t('stats.deaths'), num(deaths), today ? t('st.plus_today', { n: today }) : t('nav.campaign')),
      tile('level', t('stats.level'), solo.level ? String(solo.level) : '–', solo.ch.name || ''),
      tile('tod', t('st.deaths_per_hour'), perHour || SOON, t(perHour ? 'st.overall' : 'st.collects')),
      tile('akt', t('st.where_now'), placeName(solo.rank), at || (!done ? t('nav.campaign') : solo.camp.level ? t('st.camp_done_at', { n: solo.camp.level }) : t('st.camp_done')))));
  } else out.push(h('div', { class: 'bento' },
    timed.length ? tile('zeit', t('st.fastest_camp'), fmtHM(campSecs(timed[0])), timed[1] ? t('st.ahead_by', { t: fmtHM(campSecs(timed[1]) - campSecs(timed[0])) }) : '', true, who(timed[0]))
      : tile('zeit', t('st.fastest_camp'), SOON, anyCamp ? t('st.nobody_done') : t('st.collects'), true),
    tile('tod', t('stats.deaths'), num(deaths), d.today && d.today.deaths_campaign && !d.period ? t('st.plus_today', { n: d.today.deaths_campaign }) : t('stats.crew')),
    tile('check', t('st.through'), t('st.n_of_m', { n: rows.filter(campDone).length, m: rows.length }), t('st.reached_end')),
    tile('tod', t('st.deaths_per_hour'), perHour || SOON, perHour ? t(d.period ? 'st.overall' : 'stats.crew') : t('st.collects')),
    tile('akt', t('st.on_the_way'), live.length ? placeName(live[0].rank) : '–', live.slice(0, 3).map((m) => m.name + (m.area ? ' · ' + m.area : '')).join(', ') + (live.length > 3 ? ' ' + t('st.and_n', { n: live.length - 3 }) : '') || t('st.nobody_camp'))));

  // Fortschritt: one table. Who joined in the middle of the game has no times yet, but an act and a level.
  const played = (x) => inCamp.includes(x) || x.rank > 1;
  const endLv = (x) => (campDone(x) && x.camp && x.camp.level) || null, hasEnd = rows.some(endLv); // the level the campaign ended with
  const so = sorter('stSortK', {
    acts: [(x) => (played(x) ? x.rank * 1000 + (x.level || 0) : null)],
    level: [(x) => (played(x) && x.level) || null],
    end: [endLv],
    time: [(x) => (campDone(x) && Math.round(campSecs(x) / 60)) || null, true], // a running time is no result yet
    deaths: [(x) => (campDone(x) ? x.cd : null), true, NEED.camp], // half a campaign has fewer deaths, that is no feat
  }, 'acts', rows.slice().sort((a, b) => b.rank - a.rank || b.level - a.level));
  const actCount = Math.max(6, ...campActs(d.all).map(Number).filter((n) => n < 100), ...rows.map((x) => x.rank || 0).filter((n) => n < 100));
  const dots = (rank) => h('span', { class: 'acts' }, ...Array.from({ length: actCount }, (_, i) => i + 1).map((n) => h('i', { class: rank >= 100 || rank > n ? 'd' : rank === n ? 'c' : null })));
  const ft = topic('k-fort', 'level', t('stats.progress'), h('div', { class: 'card flush' }, h('table', { class: 'ktab' },
    h('thead', {}, h('tr', {}, h('th', { class: 'rk' }, '#'), so.th('name', '', t('stats.player'), ''), so.th('acts', 'akt', t('stats.acts'), ''), so.th('level', 'level', t('stats.level')), hasEnd ? so.th('end', 'level', t('st.level_end'), 'r o1') : '', so.th('time', 'zeit', t('stats.time')), so.th('deaths', 'tod', t('stats.deaths')))),
    so.body((x) => [h('tr', { class: so.row(x) },
      h('td', { class: 'rk' }, so.place(x)), so.name(x), h('td', { class: so.cls('acts', x) || null }, dots(x.rank), ' ', placeName(x.rank)),
      rtd(x.level ? String(x.level) : '–', so.cls('level', x)), hasEnd ? rtd(endLv(x) ? String(endLv(x)) : '–', 'o1 ' + so.cls('end', x)) : '', rtd(campSecs(x) ? fmtHM(campSecs(x)) + (x.camp.done ? '' : ' …') : '–', so.cls('time', x)), rtd(String(x.cd), so.cls('deaths', x))),
    // The period counts the players' deaths, a character's are of all time: not side by side.
    ...charRows(x, (c) => [h('td'), rtd(c.level ? String(c.level) : '–'), hasEnd ? h('td', { class: 'o1' }) : '', h('td'), rtd(d.period ? '' : campOpen(x, c) ? '–' : String(charCamp(c)))])],
    inCamp.length > 1 ? avgRow(1, h('td'), rtd(fmtNum(mean(inCamp.map((x) => x.level).filter(Boolean)), 0)), hasEnd ? rtd(fmtNum(mean(rows.map(endLv).filter(Boolean)), 0), 'o1') : '', rtd(timed.length ? fmtHM(mean(timed.map(campSecs))) : '–'), rtd(fmtNum(perHead, 0))) : ''))));
  if (!anyCamp) ft.append(h('p', { class: 'note2 mt8' }, t('st.time_is_camp')));
  if (!solo) out.push(ft); // alone the tiles above say all of it

  // Zeiten: every player's acts as one bar (whole times stand in the table above, exact ones in the fold-out table), and
  // the own acts against the crew's best and average with the act that costs the most.
  if (anyCamp) {
    const avg = timed.length ? sum(timed, campSecs) / timed.length : 0; // done without a measured time is no time
    const maxC = Math.max(...rows.map(campSecs), 1);
    // One fixed colour per place: acts 1–6 are a1–a6; interludes and cruel acts (data from before the game
    // had six acts) a5–a7. The number in the bar says it too, so the colour is never the only sign.
    const actCls = (k) => 'a' + (Number(k) < 100 ? (Number(k) - 1) % 7 + 1 : 5 + (Number(k) % 100 - 1) % 3);
    // 1–6 for the acts, Z1 (I1) for interludes, G1 (C1) for cruel acts: the letter comes from the place's name.
    const actNo = (k) => (Number(k) < 100 ? String(k) : (/\((\S)/.exec(actLabel(k)) || [0, actLabel(k)[0]])[1] + Number(k) % 100);
    // restSecs: play time the log gives to no finished act (the running one, or one missing in between).
    const restSecs = (x) => { const r = campSecs(x) - sum(campActs([x]), (k) => actSecs(x, k)); return r >= 60 ? r : 0; };
    const stack = (x) => {
      const s = h('span', { class: 'stk' });
      campActs([x]).forEach((k) => s.append(setVar(h('i', { class: actCls(k), title: actLabel(k) + ' · ' + fmtHM(actSecs(x, k)) }, h('em', {}, actNo(k))), '--w', (actSecs(x, k) / maxC * 100).toFixed(1) + '%')));
      if (restSecs(x)) s.append(setVar(h('i', { class: 'a0', title: t('st.rest_time') + ' · ' + fmtHM(restSecs(x)) }), '--w', (restSecs(x) / maxC * 100).toFixed(1) + '%'));
      if (avg && timed.length > 1) s.append(setVar(h('u'), '--x', (avg / maxC * 100).toFixed(1) + '%')); // data: the crew's average
      return s;
    };
    const ranked = rows.filter(campSecs).sort((a, b) => (b.camp.done ? 1 : 0) - (a.camp.done ? 1 : 0) || campSecs(a) - campSecs(b)); // finished ones first
    const meRow = d.all.find((x) => x.mine);
    const acts = campActs(d.all);
    const best = (n) => Math.min(...d.all.map((x) => actSecs(x, n)).filter(Boolean));
    const avgA = (n) => { const l = d.all.map((x) => actSecs(x, n)).filter(Boolean); return l.length ? sum(l, (v) => v) / l.length : 0; };
    const maxA = Math.max(...acts.flatMap((n) => d.all.map((x) => actSecs(x, n))), 1);
    const sa = sorter('stSortA', Object.fromEntries(acts.map((n) => ['a' + n, [(x) => actSecs(x, n) || null, true]])), acts.length ? 'a' + acts[0] : 'name', d.all.filter(campSecs));
    let neck = null; // the act with the largest gap to the crew's best
    if (meRow && !solo) for (const n of acts) { const gap = actSecs(meRow, n) - best(n); if (actSecs(meRow, n) && Number.isFinite(gap) && (!neck || gap > neck.gap)) neck = { n, gap, x: d.all.find((x) => actSecs(x, n) === best(n)) }; }
    const card = solo ? '' : sc('zeit', t('st.times_by_act'), '', [
      h('div', { class: 'rows' }, ...ranked.map((x) => h('div', { class: 'pr2 ohne' }, avatar({ ...x.member, level: x.level }), h('span', { title: x.name }, x.name), stack(x)))),
      h('div', { class: 'legend' }, ...campActs(ranked).map((k) => h('span', {}, h('i', { class: 'sw ' + actCls(k) }), actLabel(k))),
        ranked.some(restSecs) ? h('span', {}, h('i', { class: 'sw a0' }), t('st.rest_time')) : '', avg && timed.length > 1 ? h('span', {}, h('i', { class: 'mk3' }), t('st.crew_avg_l')) : ''),
      !acts.length ? '' : h('details', { class: 'akttab', open: S.stActs || null, ontoggle: (e) => { S.stActs = e.target.open; } }, h('summary', {}, t('st.act_table')), sideways(h('table', {}, h('thead', {}, h('tr', {}, sa.th('name', '', t('stats.player'), ''), ...acts.map((n) => sa.th('a' + n, '', actLabel(n))))),
        sa.body((x) => h('tr', { class: sa.row(x) }, sa.name(x), ...acts.map((n) => { const v = actSecs(x, n) ? fmtHM(actSecs(x, n)).replace(' h', '') : '–'; return actSecs(x, n) && v === fmtHM(best(n)).replace(' h', '') ? bestTd(v) : rtd(v, sa.cls('a' + n, x)); })),
          timed.length > 1 ? avgRow(0, ...acts.map((n) => rtd(avgA(n) ? fmtHM(avgA(n)).replace(' h', '') : '–'))) : ''))), h('p', { class: 'hlp' }, t('st.act_table_help')))]);
    const bars = sc('akt', tS('st.your_act_times'), '', meRow && acts.some((n) => actSecs(meRow, n)) ? [
      h('div', { class: 'rows' }, ...acts.map((n) => solo ? brow(actLabel(n), actSecs(meRow, n), 0, 0, maxA, '', '', fmtHM) : brow(actLabel(n), actSecs(meRow, n), Number.isFinite(best(n)) ? best(n) : 0, avgA(n), maxA, Number.isFinite(best(n)) ? t('st.best_x', { t: fmtHM(best(n)) }) : '', avgA(n) ? t('st.avg_x', { t: fmtHM(avgA(n)) }) : '', fmtHM))),
      solo ? '' : h('div', { class: 'legend' }, h('span', {}, h('i', { class: 'sw' }), t('st.yours')), h('span', {}, h('i', { class: 'mk2' }), t('st.crew_best')), h('span', {}, h('i', { class: 'mk3' }), t('st.crew_avg_l')), h('span', {}, t('st.shorter_better'))),
      neck && neck.gap > 0 ? h('p', { class: 'zuletzt' }, ic('schnecke', 's'), t('st.bottleneck'), h('b', {}, t('st.place_behind', { place: actLabel(neck.n), t: fmtHM(neck.gap), name: neck.x ? neck.x.name : '' }))) : ''] : empty('akt', tS('st.your_act_times'), t('st.no_own_acts')));
    out.push(topic('k-zeit', 'zeit', t('stats.times'), solo ? bars : h('div', { class: 'zwei' }, card, bars), h('p', { class: 'note2 mt8' }, tS('st.camp_time_more'))));
  } else {
    out.push(topic('k-zeit', 'zeit', t('stats.times'), empty('zeit', t('stats.times_empty_title'), tS('st.times_soon'))));
  }

  // Tode: who dies in which act (its last row is the crew; alone the acts as columns), the deadliest areas, all streaks.
  const parts = [...new Set(rows.flatMap((x) => Object.keys(x.by)))].filter(isCampPart).sort(partOrder);
  if (parts.length) {
    const per = parts.map((k) => sum(rows, (x) => x.by[k]));
    const lastD = rows.map((x) => ({ x, l: x.last_death })).filter((v) => v.l && v.l.part !== 'endgame' && v.l.ts).sort((a, b) => b.l.ts - a.l.ts)[0];
    const lastLine = lastD ? h('p', { class: 'zuletzt' }, ic('tod', 's'), t('st.last_death'), h('b', {}, [solo ? '' : lastD.x.name, lastD.l.area].filter(Boolean).join(' · ')), h('time', {}, agoText(lastD.l.ts))) : '';
    let where;
    if (solo) {
      const max = Math.max(...per, 1);
      where = sc('tod', t('stats.deaths_per_act'), '', [withAvg(h('div', { class: 'cols', 'aria-label': t('stats.deaths_per_act') }, ...parts.map((k, i) =>
        h('div', { class: 'col' + (per[i] === max ? ' top' : '') }, setVar(h('i'), '--h', Math.round(per[i] / max * 100) + '%'), h('span', {}, k.toUpperCase()), h('b', {}, String(per[i]))))), parts.length > 1 ? mean(per) : 0, max), lastLine]);
    } else {
      const cellMax = Math.max(1, ...rows.flatMap((x) => parts.map((k) => x.by[k] || 0)));
      const sh = sorter('stSortH', Object.fromEntries(parts.map((k) => [k, [(x) => x.by[k] || 0]])), null, inCamp); // the most deaths first
      where = sc('tod', t('stats.who_dies_where'), d.actsAll ? t('st.overall') : '', [sideways(h('table', { class: 'hm' }, h('thead', {}, h('tr', {}, h('th'), ...parts.map((k) => sh.th(k, '', k.toUpperCase(), '', partName(k))))),
        h('tbody', {}, ...sh.list.map((x) => h('tr', { class: x.mine ? 'mine' : null }, h('td', {}, x.name), ...parts.map((k) => heatCell(x.by[k], cellMax)))),
          inCamp.length > 1 ? h('tr', { class: 'avg' }, h('td', {}, t('stats.crew')), ...per.map((n) => h('td', {}, num(n)))) : ''))), lastLine]);
    }
    const areas = (d.area_deaths || {}).campaign || [], named = !solo && areas.some((a) => (a.by || []).length);
    const spots = areas.length ? sc('grab', t('st.deadliest_areas'), !solo && S.stWho === 'me' ? t('st.whole_crew') : '', [
      h('div', { class: 'rows' + (solo ? '' : ' paar') }, ...areas.map((a) => mbar(a.area, a.n / areas[0].n, num(a.n), solo ? '' : topBy(d, a)))), named ? h('div', { class: 'legend' }, h('span', {}, t('st.danger_who'))) : '']) : '';
    if (spots) spots.classList.add('gefahr');
    out.push(topic('k-tod', 'tod', t('stats.deaths'), solo ? h('div', { class: spots ? 'zwei' : null }, where, spots) : [where, spots ? gap(spots) : ''], streakList((d.death_streaks || []).filter((s) => s.part !== 'endgame'), d)));
  } else {
    out.push(topic('k-tod', 'tod', t('stats.deaths'), d.period ? empty('tod', t('st.no_deaths_here'), tS('st.no_deaths_here_text')) : empty('tod', t('stats.no_deaths_title'), t('stats.no_deaths'))));
  }

  // Tempo: the table; who is the best at it stands on Könige.
  const tempo = rows.filter((x) => x.played && x.level);
  const active = (x) => Math.max(1, x.played - (x.afk_secs || 0));
  const lastLevel = (x) => {
    const at = x.ch.level_at || [];
    const a = at[x.level - 2], b = at[x.level - 1];
    return a && b && b - a >= 60 ? b - a : 0; // under a minute: levels read together, not played
  };
  if (tempo.length && solo) { // the own pace, also before the campaign is done: it is no contest
    const ll = lastLevel(solo);
    out.push(topic('k-tempo', 'rakete', t('stats.tempo'), h('div', { class: 'recs three' },
      rec('level', t('stats.tempo'), t('st.avg_all_levels'), t('kings.per_h', { n: fmtNum(solo.level / (active(solo) / 3600), 1) })),
      rec('zeit', t('stats.last_level'), ll ? t('st.level_to', { a: solo.level - 1, b: solo.level }) : t('st.collects'), ll ? fmtHM(ll) : SOON),
      rec('zeit', t('stats.played'), t('st.overall'), fmtHM(solo.played))),
    h('p', { class: 'note2 mt8' }, tS(solo.afk_secs ? 'st.tempo_note' : 'st.tempo_note_afk'))));
  } else if (tempo.length) {
    const rated = tempo.filter(campDone);
    // The best of each column is red with a crown, the last row the average.
    const two = tempo.length > 1;
    const perLv = (x) => x.level / (active(x) / 3600);
    const dH = (x) => x.cdTimed / (campSecs(x) / 3600); // campaign deaths over campaign time, as the tile on top
    const dL = (x) => x.cdAll / x.level;
    const top = { l: Math.max(...rated.map(perLv)), h: Math.min(...rated.filter(campSecs).map(dH)), d: Math.min(...rated.map(dL)) };
    // Compared as shown: two players with the same number on the page are both the best.
    const cell = (x, v, b, id, dp = 1) => (two && campDone(x) && fmtNum(v, dp) === fmtNum(b, dp) ? bestTd(fmtNum(v, dp)) : rtd(fmtNum(v, dp), st.cls(id, x)));
    const lastL = tempo.map(lastLevel).filter(Boolean);
    const st = sorter('stSortT', { played: [(x) => x.played], lh: [(x) => (campDone(x) ? perLv(x) : null), false, NEED.camp], dh: [(x) => (campDone(x) && campSecs(x) ? dH(x) : null), true, NEED.camp], dl: [(x) => (campDone(x) ? dL(x) : null), true, NEED.camp], last: [(x) => lastLevel(x) || null] }, 'lh', tempo);
    out.push(topic('k-tempo', 'rakete', t('stats.tempo'),
      h('div', { class: 'card flush' }, h('table', { class: 'ktab' },
        h('thead', {}, h('tr', {}, st.th('name', '', t('stats.player'), ''), st.th('played', 'zeit', t('stats.played')), st.th('lh', 'level', t('stats.level_h')), st.th('dh', 'tod', t('stats.deaths_h')), st.th('dl', 'tod', t('stats.deaths_level').replace('/', '/\u200b')), st.th('last', 'zeit', t('stats.last_level')))),
        st.body((x) => h('tr', { class: st.row(x) }, st.name(x), rtd(fmtHM(x.played), st.cls('played', x)),
          cell(x, perLv(x), top.l, 'lh'), campSecs(x) ? cell(x, dH(x), top.h, 'dh') : rtd('–'), cell(x, dL(x), top.d, 'dl', 2), rtd(lastLevel(x) ? fmtHM(lastLevel(x)) : '–', st.cls('last', x))),
          two ? avgRow(0, rtd(fmtHM(mean(tempo.map((x) => x.played)))), ...[[perLv, 1, rated], [dH, 1, rated.filter(campSecs)], [dL, 2, rated]].map(([f, dp, l]) => rtd(l.length ? fmtNum(mean(l.map(f)), dp) : '–')), rtd(lastL.length ? fmtHM(mean(lastL)) : '–')) : ''))),
      h('p', { class: 'note2 mt8' }, t(rows.some((x) => x.afk_secs) ? 'st.tempo_note' : 'st.tempo_note_afk'))));
  } else {
    out.push(topic('k-tempo', 'rakete', t('stats.tempo'), empty('level', t('stats.no_tempo_title'), t('stats.no_tempo'))));
  }

  if (!solo) out.push(topic('k-boss', 'boss', t('stats.bosses'), bossTable(rows, d) || guess(t('st.act_bosses'), t('st.act_bosses_text'))));
  out.push(kinglink());
  return out;
}

// streakList is the design's "Alle Todesserien" card: rank, player, area and date, one box per death up to twenty,
// ×n. More deaths than boxes: the last box says so (.more). The colour hangs on the box's place, the same in every
// row: the longer the streak, the redder its end (crew.css).
const STREAK_BOXES = 20;
function streakList(list, d, part = 'campaign') {
  const mine = !alone() && S.stWho === 'me'; // the filter "me": only the own streaks
  const top = list.filter((s) => !mine || (S.me && s.account === S.me.id)).sort((a, b) => b.n - a.n || a.ts - b.ts).slice(0, 10);
  if (!top.length) return '';
  const mem = Object.fromEntries((S.members || []).map((m) => [m.id, m]));
  const all = !mine && (d.death_streak_totals || {})[part]; // the list holds the longest ones only
  return h('article', { class: 'sc mt16', tabindex: '0' }, h('header', {}, h('span', { class: 'mk f' }, ic('tod')), h('b', {}, t('st.all_streaks')),
    all ? h('span', { class: 'chip2' }, tn('st.streaks_chip', all.n)) : ''),
  h('div', { class: 'slist' }, ...top.map((s, i) => h('div', { class: 'srow' + (s.n === top[0].n ? ' top' : '') }, h('span', { class: 'rk2' }, String(i + 1)),
    avatar(mem[s.account] || { name: d.nameOf(s.account) }), h('span', { class: 'sn2' }, alone() ? s.area || '–' : d.nameOf(s.account), s.n === top[0].n ? h('span', { class: 'rkt' }, t(d.period ? 'st.longest_here' : 'st.record')) : '', h('small', {}, [alone() ? '' : s.area, day(s.ts)].filter(Boolean).join(' · '))),
    h('span', { class: 'segs' }, ...Array.from({ length: STREAK_BOXES }, (_, k) => h('i', { class: k < s.n ? (s.n > STREAK_BOXES && k === STREAK_BOXES - 1 ? 'f more' : 'f') : null }))), h('b', {}, '×' + s.n)))),
  h('div', { class: 'legend' }, h('span', {}, h('i', { class: 'sw heat' }), t('st.streak_heat')),
    h('span', {}, t('st.streak_boxes', { n: STREAK_BOXES }) + (all && all.n > 1 ? ' · ' + t('st.streak_avg', { n: fmtNum(all.deaths / all.n, 1) }) : ''))));
}

// bossTable: how each player beat the boss at the end of an act: alone, together with somebody or with the help of somebody
// who had beaten it before. The log does not say it; an unsure one shows a question mark.
function bossTable(rows, d) {
  const has = rows.filter((x) => x.act_bosses && Object.keys(x.act_bosses).length);
  if (!has.length) return null;
  const acts = [...new Set(has.flatMap((x) => Object.keys(x.act_bosses)))].sort((a, b) => a - b);
  const solos = (x) => acts.filter((a) => (x.act_bosses[a] || {}).how === 'alone').length;
  const ICON = { alone: 'spieler', together: 'crew', help: 'schild' };
  const cell = (b) => {
    if (!b) return h('td', {}, '–');
    const names = (b.who || []).map((id) => d.nameOf(id)).filter(Boolean), how = ICON[b.how] ? b.how : 'unsure';
    const word = names.length ? t('st.boss_with_' + how, { names: names.join(', ') }) : t('st.boss_' + how);
    return h('td', {}, h('span', { class: 'bz ' + how, title: word, role: 'img', 'aria-label': word }, how === 'unsure' ? '?' : ic(ICON[how], 's'), ...(b.who || []).filter((id) => d.byAcc[id]).slice(0, 2).map((id) => avatar({ ...d.byAcc[id].member, level: d.byAcc[id].level }))));
  };
  const seen = (k) => has.some((x) => acts.some((a) => x.act_bosses[a] && (ICON[x.act_bosses[a].how] ? x.act_bosses[a].how : 'unsure') === k));
  return sc('boss', t('st.act_bosses_h'), t('st.guess'), [sideways(h('table', { class: 'hm bossen' }, h('thead', {}, h('tr', {}, h('th', {}, t('stats.player')), ...acts.map((a) => h('th', { title: actLabel(a) }, 'A' + a)), h('th', { class: 'r' }, t('st.boss_alone')))),
    h('tbody', {}, ...has.slice().sort((a, b) => solos(b) - solos(a)).map((x) => h('tr', { class: x.mine ? 'mine' : null }, h('td', {}, x.name), ...acts.map((a) => cell(x.act_bosses[a])), h('td', { class: 'r' }, t('st.n_of_m', { n: solos(x), m: acts.filter((a) => x.act_bosses[a]).length }))))))),
  h('div', { class: 'legend' }, ...['alone', 'together', 'help', 'unsure'].filter(seen).map((k) => h('span', {}, h('span', { class: 'bz ' + k }, k === 'unsure' ? '?' : ic(ICON[k], 's')), t('st.boss_' + k)))),
  h('p', { class: 'hlp' }, t('st.boss_note'))]);
}

// ── Kurioses ────────────────────────────────────────────────────────────────

// The counters of the page "Kurioses" (server: players[].counters): key, icon, text, and how the number reads.
const ODD_FAILS = [['craftfail', 'hammer'], ['invfull', 'tasche'], ['locked', 'schluessel'], ['respawnerr', 'geist']];
const ODD_SIDE = [['identified', 'auge'], ['trades', 'muenzen'], ['omens', 'edelstein'], ['achievements', 'pokal'], ['alttab', 'fenster'], ['loading_n', 'laden'], ['loading_ms', 'sanduhr', (v) => fmtHM(v / 1000), (x) => (x.counters.loading_n ? t('st.per_load', { n: fmtNum(x.counters.loading_ms / x.counters.loading_n / 1000, 1) }) : '')]];
const CRASH_WORDS = ['desync', 'hang', 'memory', 'graphics', 'file', 'error'];

// often says how often something happens, by the hour or, for what is rare, by ten hours ("0.0 per hour" says nothing).
function often(perHour) {
  if (perHour >= 0.1) return t('st.per_hour', { n: fmtNum(perHour, 1) });
  return perHour >= 0.01 ? fmtNum(perHour * 10, 1) + ' ' + t('st.per_10h') : '';
}

// oddCard is one counter: the crew's sum and the three who lead. Alone: the number and how often that is per hour.
function oddCard(icon, label, all, val, fmt, text, whole) {
  const list = all.map((x) => ({ x, v: val(x) || 0 })).filter((e) => e.v > 0).sort((a, b) => b.v - a.v);
  const total = whole ? (list[0] || {}).v || 0 : sum(list, (e) => e.v);
  const mine = alone() && list[0], hours = mine ? mine.x.played / 3600 : 0;
  return h('article', { class: 'kc zk' + (total ? '' : ' nix'), tabindex: '0' }, h('span', { class: 'mk f' }, ic(icon)), h('span', { class: 'kl' }, label), h('span', { class: 'kv' }, h('span', { class: 'num' }, total ? fmt(total) : '0')),
    !list.length ? h('span', { class: 'kd' }, tS('st.nobody_yet')) : alone() ? h('span', { class: 'kd' }, text ? (typeof text === 'function' ? text(mine.x) : text) : hours >= 1 ? often(mine.v / hours) : '')
      : h('ol', { class: 'top3' }, ...list.slice(0, 3).map((e) => h('li', {}, avatar({ ...e.x.member, level: e.x.level }), h('span', {}, e.x.name), h('b', {}, fmt(e.v))))));
}

async function pageOdd() {
  const d = await crewStats(true);
  const all = (d && d.all) || [], solo = alone();
  const heading = h('div', { class: 'phead' }, h('div', {}, h('h1', {}, t('stats.odd')), h('p', {}, tS('st.odd_lead'))));
  if (!all.length) return [heading, empty('panne', t('stats.no_data_title'), tS('stats.no_data')), kinglink()];
  const out = [];
  const counted = all.some((x) => x.counters);
  const cards = (defs) => (counted ? defs.map(([k, icon, f, text]) => oddCard(icon, t('odd.' + k), all, (x) => (x.counters || {})[k], f || num, text)) : []);
  const crashes = (x) => ((x.crashes || {}).campaign || 0) + ((x.crashes || {}).endgame || 0);
  const table = (...c) => h('div', { class: 'card flush' }, h('table', { class: 'ktab' }, ...c));
  if (counted) out.push(topic('o-pech', 'panne', t('st.mishaps'), h('div', { class: 'kgrid4' }, ...cards(ODD_FAILS))));
  out.push(topic('o-neben', 'kompass', t('st.by_the_way'), h('div', { class: 'kgrid4' }, ...cards(ODD_SIDE),
    oddCard('schwerter', t('st.boldest'), all, (x) => (x.maps || {}).ahead_best, (v) => '+' + num(v), t('st.boldest_text_solo'), true)), solo ? '' : h('p', { class: 'note2 mt8' }, t('st.boldest_note'))));

  // Technik und Pausen: crashes per player, time away, the special sounds.
  const reason = (x) => { const e = Object.entries((x.crash || {}).reasons || {}).filter(([, n]) => n).sort((a, b) => b[1] - a[1])[0]; return e ? t('odd.crash_' + (CRASH_WORDS.includes(e[0]) ? e[0] : 'error')) : '–'; };
  const rate = (x) => (x.played >= 3600 ? crashes(x) / (x.played / 36000) : null);
  const more = all.some((x) => x.crash);
  const inHour = (x) => (crashes(x) && !(x.crash || {}).hour_max ? '–' : num((x.crash || {}).hour_max)); // crashes from before the hour was counted
  const cr = all.filter((x) => crashes(x) || (x.crash || {}).disconnects), calm = all.filter((x) => !cr.includes(x));
  const sx = sorter('stSortX', { n: [crashes], rate: [rate], hour: [(x) => (x.crash || {}).hour_max || 0], disc: [(x) => (x.crash || {}).disconnects || 0] }, 'n', cr);
  const af = all.filter((x) => x.afk_secs > 0), ro = all.filter((x) => x.fun && x.fun.rolls);
  const share = (x) => pct(x.afk_secs, x.played);
  const quote = (x) => x.fun.hits / x.fun.rolls;
  const sf = sorter('stSortF', { share: [share], time: [(x) => x.afk_secs], max: [(x) => x.afk_max_secs || 0] }, 'share', af);
  const ss = sorter('stSortS', { rolls: [(x) => x.fun.rolls], hits: [(x) => x.fun.hits || 0], quote: [quote] }, 'quote', ro);
  const me = solo && all[0];
  const fact = (k, v, sub) => h('div', {}, h('span', {}, k), h('b', {}, v), h('small', {}, sub || ''));
  const small = (icon, title, none, ...tab) => h('div', { class: 'kasten' }, h('h3', {}, ic(icon, 's'), title), none || table(...tab));
  if (me) { // alone: the own values side by side, a table of one row says less
    out.push(topic('o-tech', 'absturz', t('st.tech'), h('div', { class: 'card' }, h('div', { class: 'edg allein' },
      fact(t('st.crashes'), num(crashes(me)), rate(me) === null ? '' : fmtNum(rate(me), 1) + ' ' + t('st.per_10h')), more ? [fact(t('st.reason'), reason(me)), fact(t('st.worst_hour_s'), inHour(me), t(((me.crash || {}).hour_max) === 1 ? 'st.crash_one' : 'st.crashes')), fact(t('odd.disconnects'), num((me.crash || {}).disconnects), t('st.times_n'))] : '',
      fact(t('st.afk_h'), me.afk_secs ? share(me) + ' %' : '–', me.afk_secs ? fmtHM(me.afk_secs) : ''), fact(t('st.longest_pause'), fmtHM(me.afk_max_secs)),
      fact(t('st.special_sounds'), ro.length ? num(me.fun.hits) : '–', ro.length ? t('st.of_rolls', { n: num(me.fun.rolls), p: Math.round(quote(me) * 100) }) : ''))), h('p', { class: 'note2 mt8' }, tS('st.tech_note'))));
  } else out.push(topic('o-tech', 'absturz', t('st.tech'), !cr.length ? empty('absturz', t('odd.calm_all'), t('odd.calm_all_text')) : table(h('thead', {}, h('tr', {}, sx.th('name', '', t('stats.player'), ''), sx.th('n', 'absturz', t('st.crashes')), sx.th('rate', 'zeit', t('st.per_10h')), more ? [sx.th('hour', 'flamme', t('st.worst_hour_s'), 'r o2'), h('th', { class: 'o1' }, t('st.reason')), sx.th('disc', 'offline', t('odd.disconnects'), 'r o1')] : '')),
    sx.body((x) => h('tr', { class: sx.row(x) }, sx.name(x), rtd(num(crashes(x)), sx.cls('n', x)), rtd(rate(x) === null ? '–' : fmtNum(rate(x), 1), sx.cls('rate', x)),
      more ? [rtd(inHour(x), 'o2 ' + sx.cls('hour', x)), h('td', { class: 'o1' }, reason(x)), rtd(num((x.crash || {}).disconnects), 'o1 ' + sx.cls('disc', x))] : ''))),
  cr.length && calm.length ? h('p', { class: 'note2 mt8' }, t('odd.calm', { names: calm.map((x) => x.name).join(', ') })) : '',
  h('div', { class: 'zwei mt16' },
    small('afk', t('st.afk_h'), af.length ? '' : empty('afk', t('st.afk_h'), t('st.collects_long')), h('thead', {}, h('tr', {}, sf.th('name', '', t('stats.player'), ''), sf.th('share', '', t('st.share')), sf.th('time', '', t('stats.time')), sf.th('max', '', t('st.longest_pause')))),
      sf.body((x) => h('tr', { class: sf.row(x) }, sf.name(x), rtd(share(x) + ' %', sf.cls('share', x)), rtd(fmtHM(x.afk_secs), sf.cls('time', x)), rtd(fmtHM(x.afk_max_secs), sf.cls('max', x))))),
    small('musik', t('st.special_sounds'), ro.length ? '' : empty('musik', t('st.special_sounds'), t('st.collects_long')), h('thead', {}, h('tr', {}, ss.th('name', '', t('stats.player'), ''), ss.th('quote', '', t('st.hit_rate')), ss.th('rolls', '', t('st.rolls')), ss.th('hits', '', t('st.hits')))),
      ss.body((x) => h('tr', { class: ss.row(x) }, ss.name(x), rtd(Math.round(quote(x) * 100) + ' %', ss.cls('quote', x)), rtd(num(x.fun.rolls), ss.cls('rolls', x)), rtd(num(x.fun.hits), ss.cls('hits', x)))))),
  h('p', { class: 'note2 mt8' }, tS('st.tech_note'))));

  // Zusammen gespielt: the time two players were in the same place at once.
  const pairs = (d.together || []).filter((p) => p.secs >= 60 && d.byAcc[p.a] && d.byAcc[p.b]);
  if (!solo) {
    const face = (id) => avatar({ ...d.byAcc[id].member, level: d.byAcc[id].level });
    const shown = S.stPairs ? pairs : pairs.slice(0, PAIRS_FIRST);
    out.push(topic('o-zusammen', 'crew', t('st.together'), pairs.length ? h('div', { class: 'card paare' }, h('div', { class: 'rows paar' }, ...shown.map((p) => mbar(h('span', { class: 'zuzweit' }, face(p.a), face(p.b), h('span', {}, d.nameOf(p.a) + ' & ' + d.nameOf(p.b))), p.secs / pairs[0].secs, fmtHM(p.secs)))),
      pairs.length > PAIRS_FIRST ? h('button', { class: 'btn ter breit', type: 'button', 'aria-expanded': String(!!S.stPairs), onclick: () => { S.stPairs = !S.stPairs; render(); } }, t(S.stPairs ? 'st.maps_fewer' : 'st.pairs_all', { n: pairs.length }), ic('runter', 's')) : '')
      : empty('crew', t('st.together'), t('st.together_none')), h('p', { class: 'note2 mt8' }, t('st.together_note'))));
  }

  // Wer spielt wann: finished maps and deaths per hour of the day, a row per player; the night is marked.
  const act = (x) => (x.hours ? x.hours.maps.map((n, i) => n + (x.hours.deaths[i] || 0)) : []);
  const awake = all.filter((x) => sum(act(x), (v) => v));
  if (awake.length) {
    const night = (list) => sum(list.slice(0, 6), (v) => v);
    const line = (name, maps, deaths, cls) => {
      const v = maps.map((n, i) => n + deaths[i]), mx = Math.max(...v, 1);
      return h('tr', { class: cls }, h('td', {}, name), ...v.map((n, i) => h('td', { class: i < 6 ? 'n' : null, title: t('st.hour_both', { h: i, m: maps[i], d: deaths[i] }) }, n ? h('span', { class: 'c q' + Math.max(1, Math.ceil(n / mx * 5)) }) : '')), rtd(num(night(maps))), rtd(num(night(deaths))));
    };
    const byNight = awake.slice().sort((a, b) => night(act(b)) / sum(act(b), (v) => v) - night(act(a)) / sum(act(a), (v) => v));
    const total = (k) => Array.from({ length: 24 }, (_, i) => sum(awake, (x) => x.hours[k][i]));
    out.push(topic('o-uhr', 'mond', t('st.when_plays'), sc('mond', tS('st.when_plays_h'), solo ? '' : t('st.night'), [sideways(h('table', { class: 'hm uhr24' }, h('thead', {}, h('tr', {}, h('th'), ...Array.from({ length: 24 }, (_, i) => h('th', { class: i < 6 ? 'n' : null }, String(i))), h('th', { class: 'r' }, t('st.maps_night')), h('th', { class: 'r' }, t('st.deaths_night')))),
      h('tbody', {}, ...byNight.map((x) => line(x.name, x.hours.maps, x.hours.deaths, x.mine && !solo ? 'mine' : null)), awake.length > 1 ? line(t('stats.crew'), total('maps'), total('deaths'), 'avg') : ''))),
    h('div', { class: 'legend' }, h('span', {}, h('i', { class: 'sw stufen' }), t('st.when_scale')), h('span', {}, h('i', { class: 'sw nacht' }), t('st.night_hours')))])));
  }
  return [jump([['o-pech', 'panne', t('st.mishaps')], ['o-neben', 'kompass', t('st.by_the_way')], ['o-tech', 'absturz', t('st.tech')], ['o-zusammen', 'crew', t('st.together_s')], ['o-uhr', 'mond', t('st.when_plays')]].filter(([id]) => !solo || id !== 'o-zusammen')), heading, ...out, kinglink()];
}
const PAIRS_FIRST = 10;

// ── Endgame ─────────────────────────────────────────────────────────────────

// weekOf fills the server's days (only those with maps) up to the seven calendar days until today.
function weekOf(list) {
  const by = Object.fromEntries(list.map((v) => [v.day, v]));
  return Array.from({ length: 7 }, (_, i) => {
    const x = new Date();
    x.setDate(x.getDate() - 6 + i);
    const key = x.getFullYear() + '-' + String(x.getMonth() + 1).padStart(2, '0') + '-' + String(x.getDate()).padStart(2, '0');
    return by[key] || { day: key, n: 0, avg_secs: 0 };
  });
}

async function pageEndgame() {
  const out = [jump([['e-fort', 'level', t('stats.progress')], ['e-mile', 'pokal', t('st.miles')], ['e-zeit', 'zeit', t('stats.times')], ['e-tod', 'tod', t('stats.deaths')],
    ['e-map', 'map', t('stats.maps')]]), head(t('nav.endgame'), t('st.end_lead'))];
  const d = await crewStats();
  const rows = d ? d.rows.filter((x) => x.maps.total) : [];
  if (!rows.length) return out.concat(d && (d.period || S.stWho === 'me') ? empty('map', t('st.no_maps_here'), tS('st.no_maps_here_text')) : empty('map', t('endgame.empty_title'), tS('endgame.empty')), kinglink());
  out.push(periodNote(d, 'st.period_end'));
  const M = (x) => x.maps;
  const total = sum(rows, (x) => M(x).total);
  const clean = sum(rows, (x) => M(x).clean_runs);
  const mdeaths = sum(rows, (x) => M(x).deaths);
  const fastRuns = sum(rows, (x) => M(x).fast_runs), fastSecs = sum(rows, (x) => M(x).fast_secs);
  const streakOf = (x) => Math.max(M(x).clean_best || 0, M(x).clean || 0);
  const longest = rows.slice().sort((a, b) => streakOf(b) - streakOf(a))[0];
  const mapsHour = rows.length === 1 ? rows[0].maps_per_hour : d.maps_per_hour;

  // Kopf-Bento: the longest map streak without a death big; maps, maps per hour, average time, average deaths.
  const running = longest && M(longest).clean && M(longest).clean >= streakOf(longest);
  out.push(h('div', { class: 'bento' },
    tile('map', t('st.longest_map_streak'), tn('st.n_maps', streakOf(longest)), (running ? t('st.still_running') + ' · ' : '') + (!d.period ? tS('st.crew_record') : t(S.stWhen === 'week' ? 'st.last_7' : 'st.today')), true, who(longest)),
    tile('map', t('stats.maps_total'), fmtNum(total, 0), d.today && d.today.maps && S.stWhen !== 'today' ? t('st.plus_today', { n: d.today.maps }) : t(alone() ? 'nav.endgame' : 'stats.crew')),
    tile('tacho', t('st.maps_hour'), mapsHour ? fmtNum(mapsHour, 1) : SOON, t(!mapsHour ? 'st.collects' : d.period ? 'st.overall' : 'st.maps_hour_sub')),
    tile('zeit', t('st.avg_map_time'), fastRuns ? fmtMS(fastSecs / fastRuns) : '–', t('st.avg_map_time_sub')),
    tile('tod', t('st.avg_map_deaths'), fmtNum(mdeaths / total, 2), t('st.pct_clean', { n: pct(clean, total) }))));

  // Fortschritt: rank, area, maps, maps per hour, share without death, time, deaths, streak. A row opens to what has no
  // column. In a narrow window .o2 and then .o1 give way; only then the opened row shows them (.nur2, .nur1).
  const perMap = (x) => M(x).deaths / M(x).total;
  const avgFast = (x) => (M(x).fast_runs ? M(x).fast_secs / M(x).fast_runs : null);
  const uniq = (x) => (M(x).uniques || []).length;
  const so = sorter('stSortE', {
    tier: [(x) => M(x).best_tier || null], maps: [(x) => M(x).total], clean: [(x) => (ratedMaps(x) ? pct(M(x).clean_runs || 0, M(x).total) : null), false, NEED.maps],
    deaths: [(x) => (ratedMaps(x) ? Math.round(perMap(x) * 100) : null), true, NEED.maps], streak: [streakOf],
    fast: [(x) => (ratedFast(x) && avgFast(x) ? Math.round(avgFast(x)) : null), true, NEED.fast], fell: [(x) => M(x).deaths],
    hour: [(x) => (ratedMaps(x) && x.maps_per_hour ? Math.round(x.maps_per_hour * 10) / 10 : null), false, NEED.maps],
  }, 'maps', rows.slice().sort((a, b) => M(b).total - M(a).total));
  const draw = (x) => {
    const share = pct(M(x).clean_runs || 0, M(x).total);
    const bar = h('span', { class: 'bar short' }, sty(h('i'), { width: share + '%' })); // data: share without death (.bar.short)
    const tr = h('tr', { class: ['er', so.row(x)].filter(Boolean).join(' '), tabindex: '0', 'aria-expanded': 'false' },
      h('td', { class: 'rk' }, so.place(x)), so.name(x), rtd(M(x).best_tier ? String(M(x).best_tier) : '–', 'o3 ' + so.cls('tier', x)),
      rtd(String(M(x).total), so.cls('maps', x)), rtd(x.maps_per_hour ? fmtNum(x.maps_per_hour, 1) : '–', so.cls('hour', x)), h('td', { class: ('cl ' + so.cls('clean', x)).trim() }, h('span', { class: 'pl' }, bar, share + ' %')),
      rtd(avgFast(x) ? fmtMS(avgFast(x)) : '–', 'o1 ' + so.cls('fast', x)), rtd(fmtNum(perMap(x), 2), 'o1 ' + so.cls('deaths', x)), rtd(String(M(x).deaths), 'o2 ' + so.cls('fell', x)), rtd(String(streakOf(x)), 'o2 ' + so.cls('streak', x)), h('td', { class: 'r' }, ic('runter', 's chev')));
    const perRun = perMap(x), own = Object.entries(x.map_best_mine || {}).sort((a, b) => a[1] - b[1])[0], lv = x.map_levels, up = lv ? lv.to - lv.from : 0;
    const risk = perRun < 0.3 ? 1 : perRun < 0.7 ? 2 : 3;
    const cell = (label, v, sub, cls) => h('div', { class: cls || null }, h('span', {}, label), h('b', {}, v), sub ? h('small', {}, sub) : '');
    const cells = [cell(t('st.highest_area'), M(x).best_tier ? t('st.tier_n', { n: M(x).best_tier }) : '–', '', 'nur3'),
      cell(t('st.avg_map_time'), avgFast(x) ? fmtMS(avgFast(x)) : '–', '', 'nur1'), cell(t('st.avg_map_deaths'), fmtNum(perRun, 2), '', 'nur1'),
      cell(t('stats.map_deaths'), String(M(x).deaths), '', 'nur2'), cell(t('st.streak_clean'), t('st.best_n', { n: streakOf(x) }), '', 'nur2'),
      cell(t('st.distinct'), x.maps_distinct ? num(x.maps_distinct) : '–', x.maps_distinct && uniq(x) ? t('st.n_unique', { n: uniq(x) }) : ''),
      cell(t('st.own_fastest'), own ? fmtMS(own[1]) : '–', own ? own[0] : t('st.none_yet')),
      cell(t('st.streak_now'), M(x).clean ? tn('st.n_maps', M(x).clean) : '–', t(M(x).clean ? 'stats.without_death' : 'st.just_died')),
      cell(t('st.per_level'), up > 0 ? 'Ø ' + fmtNum(lv.maps / up, lv.maps / up < 10 ? 1 : 0) : '–', lv && lv.last && lv.last.maps ? t(lv.last.to > lv.last.from ? 'st.last_maps_up' : 'st.last_maps_none', { m: lv.last.maps, n: lv.last.to - lv.last.from }) : ''),
      cell(t('st.risk'), ratedMaps(x) ? [t(risk === 1 ? 'st.grade_safe' : risk === 2 ? 'st.grade_mid' : 'st.grade_risky'), h('span', { class: 'amp a' + risk }, ...[1, 2, 3].map((n) => h('i', { class: n <= risk ? 'f' : null })))] : '–', ratedMaps(x) ? '' : NEED.maps())];
    const detail = h('tr', { class: 'ed', hidden: '' }, h('td'), h('td', { colspan: '10' }, h('div', { class: 'edg' }, ...cells)));
    const toggle = () => { const o = detail.hidden; detail.hidden = !o; tr.setAttribute('aria-expanded', String(o)); };
    tr.onclick = toggle;
    tr.onkeydown = (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); toggle(); } };
    return [tr, detail];
  };
  let avg = '';
  if (rows.length > 1) {
    const tl = rows.map((x) => M(x).best_tier).filter(Boolean);
    const rt = rows.filter(ratedMaps), rf = rows.filter(ratedFast); // the average of a rate is that of the rated
    const runs = sum(rt, (x) => M(x).total), quick = sum(rf, (x) => M(x).fast_runs);
    const rh = rt.filter((x) => x.maps_per_hour), hrs = sum(rh, (x) => x.ever.total / x.maps_per_hour); // both of all time
    avg = avgRow(1, rtd(tl.length ? fmtNum(mean(tl), 0) : '–', 'o3'), rtd(fmtNum(total / rows.length, 0)), rtd(hrs ? fmtNum(sum(rh, (x) => x.ever.total) / hrs, 1) : '–'), h('td', { class: 'cl' }, runs ? pct(sum(rt, (x) => M(x).clean_runs || 0), runs) + ' %' : '–'),
      rtd(quick ? fmtMS(sum(rf, (x) => M(x).fast_secs) / quick) : '–', 'o1'), rtd(runs ? fmtNum(sum(rt, (x) => M(x).deaths) / runs, 2) : '–', 'o1'), rtd(fmtNum(mdeaths / rows.length, 0), 'o2'), rtd(fmtNum(mean(rows.map(streakOf)), 0), 'o2'), h('td'));
  }
  // Alone there is no table to open a row of and no page of the crowns: its values stand in a card, with those that are a
  // crown in a crew.
  const soloCard = () => { const x = rows[0], g = draw(x)[1].querySelector('.edg'), fact = (label, v, sub) => h('div', {}, h('span', {}, label), h('b', {}, v), sub ? h('small', {}, sub) : '');
    g.classList.add('allein', 'fuenf'); g.querySelectorAll('.nur1, .nur2, .nur3').forEach((el) => el.remove()); // the tiles say these
    g.prepend(fact(t('st.highest_area'), M(x).best_tier ? t('st.tier_n', { n: M(x).best_tier }) : '–'), fact(t('stats.map_deaths'), num(M(x).deaths)));
    g.append(fact(t('st.bad_luck'), M(x).death_best ? tn('st.n_maps', M(x).death_best) : '–', t('st.bad_luck_sub')), fact(t('st.longest_map'), M(x).slowest ? fmtMS(M(x).slowest) : '–', t('st.minutes')), fact(t('st.lost_maps'), num(M(x).lost), t('st.lost_maps_sub')));
    return g; };
  const fort = alone() ? topic('e-fort', 'level', t('stats.progress'), h('div', { class: 'card' }, soloCard())) : topic('e-fort', 'level', t('stats.progress'), h('div', { class: 'card flush' }, h('table', { class: 'etab' },
    h('thead', {}, h('tr', {}, h('th', { class: 'rk' }, '#'), so.th('name', '', t('stats.player'), ''), so.th('tier', 'stufe', t('st.area'), 'r o3'), so.th('maps', 'map', t('stats.maps')), so.th('hour', 'tacho', t('st.maps_h'), 'r', t('st.maps_hour') + (d.period ? ' · ' + t('st.overall') : '')), so.th('clean', 'schild', t('stats.without_death'), 'cl'),
      so.th('fast', 'zeit', t('st.avg_time_s'), 'r o1', t('st.avg_map_time')), so.th('deaths', 'tod', t('st.avg_deaths_s'), 'r o1', t('st.avg_map_deaths')),
      so.th('fell', 'tod', t('stats.deaths'), 'r o2', t('stats.map_deaths')), so.th('streak', 'map', t('st.streak_s'), 'r o2', t('st.streak_clean')), h('th'))), so.body(draw, avg))),
  h('p', { class: 'note2 mt8' }, t('st.row_opens')));
  // Wie tief seid ihr drin? Who played how many maps of which tier, each player's highest one framed, the crew's sum
  // below. Alone the same numbers are columns.
  const TIERS = Array.from({ length: 16 }, (_, i) => i + 1);
  const tiers = new Map(rows.map((x) => { const by = {}; for (const [l, n] of Object.entries(x.maps_by_level || {})) by[tierOf(l)] = (by[tierOf(l)] || 0) + n; return [x, by]; }));
  const nT = (x, k) => tiers.get(x)[k] || 0;
  const perT = TIERS.map((k) => sum(rows, (x) => nT(x, k))), topT = Math.max(...perT);
  if (topT) {
    const chip = t('st.most_tier', { l: perT.indexOf(topT) + 1, n: tn('st.n_maps', topT) });
    if (alone()) {
      const cols = setVar(h('div', { class: 'clock lvls', 'aria-label': t('st.maps_per_tier') }, ...TIERS.map((k, i) => setVar(h('i', { class: perT[i] === topT ? 'top' : null, title: t('st.tier_maps', { l: k, n: tn('st.n_maps', perT[i]) }) }), '--h', Math.round(perT[i] / topT * 100) + '%'))), '--n', '16');
      fort.append(gap(sc('stufe', tS('st.how_deep'), chip, [cols, h('div', { class: 'days' }, ...[1, 4, 8, 12, 16].map((k) => h('span', {}, t('st.tier_n', { n: k }))))])));
    } else {
      const cellMax = Math.max(1, ...rows.flatMap((x) => TIERS.map((k) => nT(x, k))));
      const deep = (x) => Math.max(0, ...TIERS.filter((k) => nT(x, k)));
      const sd = sorter('stSortD', Object.fromEntries(TIERS.map((k) => ['t' + k, [(x) => nT(x, k)]])), null, rows.slice().sort((a, b) => deep(b) - deep(a) || nT(b, deep(b)) - nT(a, deep(a))));
      const cellT = (x, k) => { const td = heatCell(nT(x, k), cellMax); if (k === deep(x)) td.firstChild.classList.add('hi'); return td; };
      const hm = h('table', { class: 'hm tief' }, h('thead', {}, h('tr', {}, h('th', {}, t('st.tier_chip')), ...TIERS.map((k) => sd.th('t' + k, '', String(k), '', t('st.tier_n', { n: k }))))),
        h('tbody', {}, ...sd.list.map((x) => h('tr', { class: x.mine ? 'mine' : null }, h('td', {}, x.name), ...TIERS.map((k) => cellT(x, k)))),
          rows.length > 1 ? h('tr', { class: 'avg' }, h('td', {}, t('stats.crew')), ...perT.map((n) => h('td', {}, n ? num(n) : '–'))) : ''));
      fort.append(gap(sc('stufe', t('st.how_deep'), chip, [sideways(hm), h('div', { class: 'legend' }, h('span', {}, h('i', { class: 'sw rand' }), t('st.tier_top')), h('span', {}, t('st.tier_cells')))])));
    }
  } else {
    fort.append(gap(sc('stufe', tS('st.how_deep'), '', empty('stufe', t('stats.soon_title'), t('st.collects_long')))));
  }
  out.push(fort, topic('e-mile', 'pokal', t('st.miles'), mileCard(d)));

  // Zeiten: maps per day and where the time in the endgame goes.
  const days = d.maps_by_day ? weekOf(d.maps_by_day) : null;
  const played = days ? days.filter((v) => v.n).length : 0;
  const cat = d.map_catalog || null;
  const meRow = d.all.find((x) => x.mine);
  const zeit = [];
  if (!played) zeit.push(sc('map', t('st.maps_per_day'), t('st.last_7'), empty('map', t('stats.soon_title'), t('st.collects_long'))));
  if (played) {
    const mx = Math.max(...days.map((v) => v.n), 1);
    const pts = days.map((v, i) => [i / Math.max(1, days.length - 1) * 300, 100 - v.n / mx * 86]);
    const path = (close) => 'M' + pts.map((p) => p[0].toFixed(0) + ',' + p[1].toFixed(0)).join(' L') + (close ? ' L300,100 L0,100 Z' : '');
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    svg.setAttribute('class', 'spark'); svg.setAttribute('viewBox', '0 0 300 100'); svg.setAttribute('preserveAspectRatio', 'none');
    for (const [cls, close] of [['ar', true], ['ln', false]]) { const p = document.createElementNS('http://www.w3.org/2000/svg', 'path'); p.setAttribute('class', cls); p.setAttribute('d', path(close)); svg.append(p); }
    const wk = sum(days, (v) => v.n);
    const top = days.slice().sort((a, b) => b.n - a.n)[0];
    // The curve with its average (grey) and the strongest day (red); each day tells its number on hover.
    const ti = days.indexOf(top);
    const pk = setVar(setVar(h('span', { class: 'pk' + (ti === days.length - 1 ? ' re' : ti === 0 ? ' li' : '') }, h('b', {}, num(top.n))), '--x', (ti / Math.max(1, days.length - 1)).toFixed(3)), '--y', '.86');
    const chart = withAvg(h('div', { class: 'chart' }, h('div', { class: 'pl0' }, svg, pk, h('span', { class: 'hit' }, ...days.map((v) => h('i', { title: new Date(v.day + 'T12:00').toLocaleDateString(S.lang, { weekday: 'long' }) + ': ' + tn('st.n_maps', v.n) }))))), wk / days.length, mx, 0.86);
    zeit.push(sc('map', t('st.maps_per_day'), t('st.last_7'), [h('div', { class: 'scbody' }, big(num(wk), t(wk === 1 ? 'st.map_1' : 'stats.maps'), t('st.strongest_day', { d: new Date(top.day + 'T12:00').toLocaleDateString(S.lang, { weekday: 'long' }), maps: tn('st.n_maps', top.n) })), played > 1 ? chart : ''),
      played < 2 ? '' : h('div', { class: 'days' }, ...days.map((v) => h('span', {}, new Date(v.day + 'T12:00').toLocaleDateString(S.lang, { weekday: 'short' }))))]));
  }
  if (rows.some((x) => x.end_time)) zeit.push(endTime(rows));
  if (zeit.length) out.push(topic('e-zeit', 'zeit', t('stats.times'), h('div', { class: zeit.length > 1 ? 'zwei' : null }, ...zeit)));

  // Tode: the death clock with the newest death, the most dangerous maps and who dies there most, all streaks.
  const hours = d.deaths_by_hour || null;
  const newest = rows.filter((x) => x.last_death && x.last_death.part === 'endgame').sort((a, b) => b.last_death.ts - a.last_death.ts)[0];
  const tod = [];
  if (hours && hours.some(Boolean)) {
    const mx = Math.max(...hours, 1);
    const worst = hours.indexOf(Math.max(...hours));
    tod.push(sc('tod', t('st.death_clock'), '', [h('div', { class: 'scbody' }, big(num(sum(hours, (v) => v)), t('stats.deaths'), t('st.worst_hour', { h: worst }))),
      withAvg(h('div', { class: 'clock', 'aria-label': t('st.death_clock') }, ...hours.map((n, i) => setVar(h('i', { class: i === worst ? 'top' : null, title: t('st.hour_n', { h: i, n }) }), '--h', Math.round(n / mx * 100) + '%'))), mean(hours), mx),
      h('div', { class: 'days' }, ...[0, 6, 12, 18, 23].map((x) => h('span', {}, t('st.oclock', { h: x })))),
      newest ? h('p', { class: 'zuletzt' }, ic('tod', 's'), h('span', {}, t('st.last_death')), h('b', {}, whoAt(newest.name, newest.last_death.area)), h('time', {}, agoText(newest.last_death.ts))) : '']));
  } else tod.push(sc('tod', t('st.death_clock'), '', empty('tod', t('stats.soon_title'), t('st.collects_long'))));
  tod.push(dangerCard(cat, mdeaths / total, d));
  const streaks = (d.death_streaks || []).filter((s) => s.part === 'endgame');
  out.push(topic('e-tod', 'tod', t('stats.deaths'), h('div', { class: 'zwei' }, ...tod), streaks.length ? streakList(streaks, d, 'endgame') : ''));

  // Maps: every map with its best time, the own one and the average, then the log of all runs.
  const mapsSec = topic('e-map', 'map', t('stats.maps'));
  if (cat && cat.length) mapList(mapsSec, cat, meRow, d); else mapsSec.append(empty('map', t('stats.soon_title'), t('st.catalog_soon')));
  mapsSec.append(runLog(d));
  out.push(mapsSec);

  out.push(kinglink());
  return out;
}

// agoText is "5 min ago" for a moment, "just now" under a minute.
const agoText = (ts) => nb(Date.now() / 1000 - ts < 60 ? t('st.just_now') : t('feed.ago', { time: ago(ts) }));

// mileCard: the crew's milestones of all time (package triggers: Miles), two ways and what stands beside them. Each comes once,
// to the first who reaches it. The next one on the way of the maps says how far it is.
const MILE_MAPS = [50, 100, 250, 500, 1000], MILE_LEVELS = [68, 70, 75, 78, 80, 82, 83];
function mileCard(d) {
  const got = Object.fromEntries((d.miles || []).map((m) => [m.key, m]));
  const by = (m) => { const x = d.byAcc[m.account], at = h('small', {}, day(m.ts)); return alone() || !x ? at : h('span', { class: 'werwann' }, avatar({ ...x.member, level: x.level }), h('span', {}, x.name), at); };
  const lead = d.all.slice().sort((a, b) => b.ever.total - a.ever.total)[0];
  const way = (icon, title, keys, label, open) => {
    const next = keys.findIndex((k) => !got[k]);
    return h('div', { class: 'meil' }, h('h4', {}, ic(icon, 's'), title), sty(h('ol', {}, ...keys.map((k, i) => h('li', { class: got[k] ? 'da' : i === next ? 'jetzt' : null },
      h('i', {}, got[k] ? ic('check', 's') : ''), h('b', {}, label(k)), got[k] ? by(got[k]) : i === next && open ? h('small', {}, open(k)) : ''))), { gridTemplateColumns: 'repeat(' + keys.length + ',minmax(0,1fr))' }));
  };
  const n = (k) => Number(k.replace(/\D/g, '')), clean = (d.miles_open || []).find((m) => m.key === 'clean15');
  const one = (key, icon, title, open) => h('div', { class: 'rec' + (got[key] ? '' : ' offen') }, h('span', { class: 'mk' }, ic(icon)), h('div', {}, h('div', { class: 't' }, title), h('div', { class: 'w' }, got[key] ? by(got[key]) : open)), got[key] ? h('span', { class: 'ok' }, ic('check')) : '');
  const out = d.all.filter((x) => x.rank < 1000).length;
  const all = [...MILE_MAPS.map((v) => 'maps' + v), ...MILE_LEVELS.map((v) => 'lvl' + v), 'clean15', ...(alone() ? [] : ['endall'])];
  const card = sc('pokal', tS('st.miles_card'), t('st.n_of_m', { n: all.filter((k) => got[k]).length, m: all.length }), [
    way('map', tS('st.miles_maps'), MILE_MAPS.map((v) => 'maps' + v), (k) => num(n(k)), (k) => (lead ? t('st.miles_left', { n: num(n(k) - lead.ever.total) }) : '')),
    way('stufe', t('st.miles_level'), MILE_LEVELS.map((v) => 'lvl' + v), (k) => String(n(k))),
    h('div', { class: alone() ? null : 'zwei' }, one('clean15', 'schild', t('st.miles_clean'), clean && clean.have ? t('st.miles_run', { n: clean.have, m: clean.need }) : t('st.miles_open')), alone() ? '' : one('endall', 'crew', t('st.miles_all'), out ? t(out === 1 ? 'st.miles_out_1' : 'st.miles_out', { n: out }) : t('st.miles_open')))]);
  return card;
}

// endTime: where each player's time in the endgame goes, as shares; the total stands behind the bar.
const END_PARTS = [['maps', 'a1', 'stats.maps'], ['hideout', 'a5', 'st.in_hideout'], ['town', 'a4', 'st.in_town'], ['camp', 'a7', 'st.in_camp'], ['other', 'a0', 'st.in_other']];
function endTime(rows) {
  const tot = (x) => sum(END_PARTS, ([k]) => (x.end_time || {})[k]);
  const list = rows.filter(tot).sort((a, b) => b.end_time.maps / tot(b) - a.end_time.maps / tot(a));
  if (!list.length) return sc('zeit', tS('st.end_time'), '', empty('zeit', t('stats.soon_title'), t('st.collects_long')));
  if (alone()) { // one player: a row per place instead of one bar
    const e = list[0].end_time, all = tot(list[0]), parts = END_PARTS.filter(([k]) => e[k]).sort((a, b) => e[b[0]] - e[a[0]]);
    return sc('zeit', tS('st.end_time'), t('st.overall'), [h('div', { class: 'scbody' }, big(fmtHM(all).replace(' h', ''), 'h')), h('div', { class: 'rows orte' }, ...parts.map(([k, , label]) => mbar(t(label), e[k] / e[parts[0][0]], pct(e[k], all) + ' %', fmtHM(e[k]))))]);
  }
  const avg = sum(list, (x) => x.end_time.maps) / sum(list, tot);
  const bar = (x) => {
    const s = h('span', { class: 'stk' });
    for (const [k, cls, label] of END_PARTS) {
      const v = x.end_time[k] || 0, p = v / tot(x) * 100;
      if (p >= 0.5) s.append(setVar(h('i', { class: cls, title: t(label) + ' · ' + fmtHM(v) + ' · ' + Math.round(p) + ' %' }, k === 'maps' ? h('em', {}, Math.round(p) + ' %') : ''), '--w', p.toFixed(1) + '%')); // data: share
    }
    if (list.length > 1) s.append(setVar(h('u'), '--x', (avg * 100).toFixed(1) + '%')); // data: the crew's average
    return s;
  };
  return sc('zeit', tS('st.end_time'), t('st.overall'), [h('div', { class: 'rows' }, ...list.map((x) => h('div', { class: 'pr2' }, avatar({ ...x.member, level: x.level }), h('span', { title: x.name }, x.name), bar(x), h('b', {}, fmtHM(tot(x)))))),
    h('div', { class: 'legend' }, ...END_PARTS.filter(([k]) => list.some((x) => x.end_time[k])).map(([, cls, label]) => h('span', {}, h('i', { class: 'sw ' + cls }), t(label))),
      list.length > 1 ? h('span', {}, h('i', { class: 'mk3' }), t('st.end_time_avg', { n: Math.round(avg * 100) })) : '')]);
}

// dangerCard: the maps with the most deaths, per run (from three runs on) or in all, and who died there most.
function dangerCard(cat, avg, d) {
  const per = S.stDanger !== 'all';
  const val = (m) => (per ? m.deaths / m.runs : m.deaths);
  const list = (cat || []).filter((m) => m.deaths && (!per || m.runs >= 3)).sort((a, b) => val(b) - val(a) || b.runs - a.runs).slice(0, 6);
  const segB = (v, label) => h('button', { 'aria-pressed': String(per === (v !== 'all')), onclick: () => { S.stDanger = v; render(); } }, ic('check', 's'), label);
  const seg = h('div', { class: 'seg' }, segB('run', t('st.deaths_per_run')), segB('all', t('stats.most_deaths')));
  const card = sc('grab', t('st.danger'), '', list.length ? [h('div', { class: 'rows' }, ...list.map((m) => mbar(m.map, val(m) / val(list[0]), per ? fmtNum(val(m), 1) : num(val(m)), alone() ? '' : topBy(d, m), per ? avg / val(list[0]) : 0))),
    h('div', { class: 'legend' }, per ? h('span', {}, h('i', { class: 'mk3' }), t('st.avg_all_maps', { n: fmtNum(avg, 2) })) : '', alone() || !cat.some((m) => (m.by || []).length) ? '' : h('span', {}, t('st.danger_who')))] : empty('tod', t('st.danger'), t('st.danger_soon')));
  card.querySelector('header').append(seg);
  card.classList.add('gefahr');
  return card;
}

// mapList: a tile per map: runs, the crew's best time and whose, and the own best on a bar against the crew's best (red) and
// average (grey). The first twelve, then all of them; the search looks through all.
const MAPS_FIRST = 12;
function mapList(sec, cat, meRow, d) {
  const mine = (meRow && meRow.map_best_mine) || {};
  const behind = (m) => (mine[m.map] && m.best_secs ? mine[m.map] - m.best_secs : -1);
  const ms = S.stMapSort === 'behind' && alone() ? 'runs' : S.stMapSort || 'runs';
  const order = { runs: (a, b) => b.runs - a.runs, fast: (a, b) => (a.best_secs || 1e9) - (b.best_secs || 1e9), behind: (a, b) => behind(b) - behind(a) }[ms] || ((a, b) => b.runs - a.runs);
  const segB = (v, label) => h('button', { 'aria-pressed': String(ms === v), onclick: () => { S.stMapSort = v; render(); } }, ic('check', 's'), label);
  const grid = h('div', { class: 'mgrid' }), more = h('button', { class: 'btn ter breit', type: 'button', onclick: () => { S.stMapAll = !S.stMapAll; fill(); } });
  const one = (m) => {
    const by = d.byAcc[m.best_by], own = mine[m.map], mx = Math.max(own || 0, m.avg_secs || 0, m.best_secs || 0) * 1.1, at = (v) => Math.min(100, v / mx * 100) + '%';
    const bar = h('span', { class: 'bar' }, own ? sty(h('i'), { width: at(own) }) : '', !alone() && m.best_secs ? sty(h('b'), { left: at(m.best_secs) }) : '', m.avg_secs ? sty(h('u'), { left: at(m.avg_secs) }) : ''); // data: own, best, average
    return h('article', { class: 'mtile' }, h('header', {}, h('span', { class: 'mk f' }, ic('map')), h('b', { title: m.map }, m.map), h('span', { class: 'runs' + (ms === 'runs' ? ' srt' : '') }, nb(tn('stats.n_runs', m.runs)))),
      h('div', { class: 'mbest' + (ms === 'fast' ? ' srt' : '') }, h('b', {}, m.best_secs ? fmtMS(m.best_secs) : '–'), alone() ? h('span', {}, t('st.best_time')) : by ? h('span', { class: 'wer' }, avatar({ ...by.member, level: by.level }), h('span', {}, by.mine ? t('st.you') : by.name)) : h('span', {}, t('st.none_yet'))),
      bar, h('div', { class: 'mfuss' }, alone() ? '' : h('span', { class: ms === 'behind' ? 'srt' : null }, own ? own <= m.best_secs ? t('st.map_best_mine') : t('st.map_mine', { t: fmtMS(own), d: fmtMS(own - m.best_secs) }) : t('st.map_not_mine')), h('span', {}, t('st.avg_x', { t: fmtMS(m.avg_secs) }))));
  };
  const fill = () => {
    const q = (S.stMapQ || '').trim().toLowerCase();
    const hit = cat.slice().sort(order).filter((m) => !q || m.map.toLowerCase().includes(q));
    const all = q || S.stMapAll;
    grid.replaceChildren(...(hit.length ? (all ? hit : hit.slice(0, MAPS_FIRST)).map(one) : [empty('suche', t('st.map_none'), t('st.map_none_text'))]));
    more.hidden = !!q || hit.length <= MAPS_FIRST;
    more.replaceChildren(t(S.stMapAll ? 'st.maps_fewer' : 'st.maps_all', { n: hit.length }), ic('runter', 's'));
    more.setAttribute('aria-expanded', String(!!S.stMapAll));
  };
  fill();
  sec.querySelector('.th').append(h('label', { class: 'search tool' }, ic('suche', 's'), h('input', { value: S.stMapQ || '', placeholder: t('st.map_search'), 'aria-label': t('st.map_search'), oninput: (e) => { S.stMapQ = e.target.value; fill(); } })),
    h('div', { class: 'seg' }, segB('runs', t('st.most_runs')), segB('fast', t('st.fastest')), alone() ? '' : segB('behind', t('st.most_behind'))));
  sec.append(grid, more, h('div', { class: 'legend' }, h('span', {}, h('i', { class: 'sw' }), tS('st.your_best')), alone() ? '' : h('span', {}, h('i', { class: 'mk2' }), t('st.crew_best')), h('span', {}, h('i', { class: 'mk3' }), tS('st.crew_avg_l'))));
}

// runLog: every single run, newest first, folded until somebody opens it; only then it is asked for, 50 at a time.
// The players on top filter it. A new time span or filter of the page does not change it.
function runLog(d) {
  const L = S.stLog = S.stLog || { open: false, acc: '', list: null, more: false };
  const body = h('div', { class: 'logb' });
  const bestOf = Object.fromEntries((d.map_best || []).map((b) => [b.map, b.secs]));
  const load = async (older) => {
    const acc = L.acc, last = older && L.list.length ? '&before=' + L.list[L.list.length - 1].ts : '';
    const r = await api('GET', '/api/v2/crew/maps?n=50' + (acc ? '&account=' + encodeURIComponent(acc) : '') + last);
    if (acc !== L.acc) return; // another player was picked meanwhile
    if (!r.ok || !r.data || !r.data.maps) { L.list = L.list || []; L.more = false; } else { L.list = older ? L.list.concat(r.data.maps) : r.data.maps; L.more = !!r.data.more; }
    draw();
  };
  const dayName = (ts) => (ts >= midnight(0) ? t('st.today') : ts >= midnight(1) ? t('st.yesterday') : new Date(ts * 1000).toLocaleDateString(S.lang, { weekday: 'long', day: '2-digit', month: '2-digit' }));
  const row = (r) => {
    const x = d.byAcc[r.account], clean = !r.deaths && !r.lost, top = clean && bestOf[r.map] && r.secs <= bestOf[r.map];
    return h('tr', { class: x && x.mine && !alone() ? 'mine' : null }, h('td', { class: 'uhr' }, new Date(r.ts * 1000).toLocaleTimeString(S.lang, { hour: '2-digit', minute: '2-digit' })), alone() ? '' : h('td', {}, x ? pl({ ...x, mine: false }) : '–'),
      h('td', {}, r.map, r.unique ? h('span', { class: 'zus' }, ic('funkeln', 's'), t('st.unique')) : '', r.lost ? h('span', { class: 'zus rot' }, t('st.lost')) : '', r.boss ? h('span', { class: 'zus' }, ic('boss', 's'), r.boss) : ''), rtd(r.lvl ? String(tierOf(r.lvl)) : '–'), top ? bestTd(fmtMS(r.secs)) : rtd(fmtMS(r.secs)),
      h('td', { class: 'r' }, r.deaths ? h('span', { class: 'tode' }, ic('tod', 's'), '×' + r.deaths) : h('span', { class: 'sauber' }, t(r.lost ? 'st.left' : 'st.clean'))));
  };
  const draw = () => {
    const who = (id, label, face) => h('button', { type: 'button', class: 'wahl', 'aria-pressed': String(L.acc === id), onclick: () => { L.acc = id; L.list = null; draw(); load(); } }, face || ic('check', 's'), label);
    const trs = [];
    let last = '';
    for (const r of L.list || []) { const n = dayName(r.ts); if (n !== last) { last = n; trs.push(h('tr', { class: 'tag' }, h('td', { colspan: alone() ? '5' : '6' }, n))); } trs.push(row(r)); }
    body.replaceChildren(alone() ? '' : h('div', { class: 'wahlen', 'aria-label': t('st.who') }, who('', t('st.all')), ...d.all.filter((x) => x.ever.total).map((x) => who(x.account, x.name, avatar({ ...x.member, level: x.level })))),
      !L.list ? h('p', { class: 'hlp' }, '…') : !L.list.length ? empty('map', t(d.all.some((x) => x.ever.total) ? 'st.collects' : 'st.log_none'), t('st.log_none_text')) : sideways(h('table', { class: 'logt' }, h('thead', {}, h('tr', {}, h('th', {}, t('st.when_h')), alone() ? '' : h('th', {}, t('stats.player')), h('th', {}, t('st.map_1')), h('th', { class: 'r' }, t('stats.tier')), h('th', { class: 'r' }, t('st.duration')), h('th', { class: 'r' }, t('stats.deaths')))), h('tbody', {}, ...trs))),
      L.list && L.more ? h('button', { class: 'btn ter breit', type: 'button', onclick: (e) => { e.currentTarget.disabled = true; load(true); } }, t('st.log_more')) : '');
  };
  const box = h('details', { class: 'sc proto', open: L.open || null, ontoggle: (e) => { L.open = e.target.open; if (L.open && !L.list) load(); } },
    h('summary', {}, h('span', { class: 'mk f' }, ic('map')), h('b', {}, t('st.log')), h('span', { class: 'chip2' }, t('st.log_sub'))), body);
  draw();
  return box;
}
const tierOf = (lvl) => Math.max(1, Math.min(16, lvl - 64)); // package gameplay: Tier

// ── Könige ──────────────────────────────────────────────────────────────────

// podium shows who holds the most crowns, down to place 3. The same number of crowns shares a step, and the places
// they fill are gone: 1, 1, 3.
const PODIUM_HEADS = 6; // on one step, the rest is counted
function podium(rows, count) {
  const place = (x) => 1 + rows.filter((y) => (count[y.account] || 0) > count[x.account]).length;
  const steps = [1, 2, 3].map((n) => [n, rows.filter((x) => count[x.account] && place(x) === n)]).filter(([, list]) => list.length);
  if (!steps.length) return null;
  return h('div', { class: 'podium' }, ...steps.map(([n, list]) => h('div', { class: 'podg g' + n },
    h('div', { class: 'podp' }, ...list.slice(0, PODIUM_HEADS).map((x) => h('div', { class: 'pod' + (n === 1 ? ' p1' : '') },
      h('span', { class: 'podav' }, avatar({ ...x.member, level: x.level })), h('b', {}, x.name), h('span', { class: 'podn' }, ic('krone', 's'), String(count[x.account])))),
    list.length > PODIUM_HEADS ? h('span', { class: 'pmore', title: list.slice(PODIUM_HEADS).map((x) => x.name).join(', ') }, '+' + (list.length - PODIUM_HEADS)) : ''),
    h('span', { class: 'step' }, t('st.place', { n })))));
}

// fastestMap: a player's fastest map as [map, secs]: their own best times, and the crew's they hold (the history of runs is
// bounded), not only a time that is the crew's record: a player whose 1:00 came second saw 1:05.
// Of equally fast ones the first by name, so that every page names the same one.
function fastestMap(x, d) {
  return [...Object.entries(x.map_best_mine || {}), ...(d.map_best || []).filter((b) => b.by === x.name).map((b) => [b.map, b.secs])]
    .sort((a, b) => a[1] - b[1] || (a[0] < b[0] ? -1 : 1))[0];
}

// allDeaths: all deaths of a player's characters. Some were noted without a place (version 1 without the companion), so
// they can be more than campaign and endgame together.
const allDeaths = (x, d) => Math.max(x.cd + x.endd, sum(d.characters.filter((c) => c.account === x.account), (c) => c.deaths || 0));

// CROWNS: who may hold each crown, its value, how it reads, and whether less is better. Same rules as the server's map crowns
// (package triggers); ties share the crown, compared as the card shows them. No deaths at all is the best a "less is better"
// crown can get.
function crownGroups(d) {
  const m = (x) => x.maps || {};
  const streak = (x) => x.death_streak_best || {};
  const longest = (x) => Math.max((streak(x).campaign || {}).n || 0, (streak(x).endgame || {}).n || 0);
  return [
    ['akt', 'nav.campaign', [
      { k: 'camp_fast', icon: 'zeit', low: true, ok: (x) => campSecs(x) && x.camp.done, v: campSecs, f: fmtHM },
      { k: 'pace', icon: 'level', need: NEED.camp, ok: (x) => campDone(x) && x.played > 0, v: (x) => Math.round(x.level / ((x.played - (x.afk_secs || 0)) / 3600) * 10) / 10, f: (v) => t('kings.per_h', { n: fmtNum(v, 1) }) },
      { k: 'careful', icon: 'tod', low: true, need: NEED.camp, ok: campDone, v: (x) => Math.round(x.cd / x.level * 100) / 100, f: (v) => fmtNum(v, 2) },
      { k: 'level', icon: 'level', ok: (x) => x.level > 0, v: (x) => x.level, f: (v) => String(v) }], 'st.camp_rule'],
    ['map', 'nav.endgame', [
      { k: 'king', icon: 'map', ok: (x) => m(x).total > 0, v: (x) => m(x).total, f: (v) => tn('st.n_maps', v) },
      { k: 'fastest_map', icon: 'zeit', low: true, ok: (x) => fastestMap(x, d), v: (x) => fastestMap(x, d)[1], f: fmtMS },
      { k: 'fast', icon: 'zeit', low: true, need: NEED.fast, ok: ratedFast, v: (x) => Math.round(m(x).fast_secs / m(x).fast_runs), f: fmtMS },
      { k: 'safe', icon: 'schild', low: true, need: NEED.maps, ok: ratedMaps, v: (x) => Math.round(m(x).deaths / m(x).total * 100) / 100, f: (v) => t('stats.per_run', { n: fmtNum(v, 2) }) },
      { k: 'streak', icon: 'map', ok: (x) => Math.max(m(x).clean_best || 0, m(x).clean || 0) > 0, v: (x) => Math.max(m(x).clean_best || 0, m(x).clean || 0), f: (v) => tn('st.n_maps', v) },
      { k: 'tier', icon: 'stufe', ok: (x) => m(x).best_tier > 0, v: (x) => m(x).best_tier, f: (v) => t('st.tier_n', { n: v }) },
      { k: 'clean', icon: 'funkeln', need: NEED.maps, ok: ratedMaps, v: (x) => Math.round((m(x).clean_runs || 0) / m(x).total * 1000) / 1000, f: (v) => Math.round(v * 100) + ' %' }], 'st.maps_rule'],
    ['tod', 'stats.deaths', [
      { k: 'death_streak', icon: 'tod', ok: (x) => longest(x) >= STREAK_MIN, v: longest, f: (v) => tn('st.n_deaths', v) },
      { k: 'unlucky', icon: 'tod', ok: (x) => m(x).death_best > 0, v: (x) => m(x).death_best, f: (v) => tn('st.n_maps', v) },
      { k: 'most_deaths', icon: 'grab', ok: (x) => allDeaths(x, d) > 0, v: (x) => allDeaths(x, d), f: (v) => tn('st.n_deaths', v) },
      { k: 'lost', icon: 'map', ok: (x) => m(x).lost > 0, v: (x) => m(x).lost, f: (v) => t('st.n_lost', { n: tn('st.n_maps', v) }) }]],
    ['panne', 'stats.odd', [
      { k: 'slowest', icon: 'schnecke', ok: (x) => m(x).slowest > 0, v: (x) => m(x).slowest, f: fmtMS },
      { k: 'crash', icon: 'absturz', ok: (x) => x.crashes, v: (x) => ((x.crashes || {}).campaign || 0) + ((x.crashes || {}).endgame || 0), f: (v) => String(v) },
      { k: 'pause', icon: 'afk', ok: (x) => x.afk_max_secs > 0, v: (x) => x.afk_max_secs, f: fmtHM },
      { k: 'sound', icon: 'musik', ok: (x) => x.fun && x.fun.hits > 0, v: (x) => x.fun.hits, f: (v) => tn('st.n_hits', v) }]],
  ];
}

// ranked: the players a crown counts, the best first, as [{x, v}].
const ranked = (c, rows) => rows.filter(c.ok).map((x) => ({ x, v: c.v(x) })).filter((s) => Number.isFinite(s.v) && (s.v > 0 || (c.low && s.v === 0))).sort((a, b) => (c.low ? a.v - b.v : b.v - a.v));

// crownsOf: the crowns a player holds, as [{k, icon, text}] (the profile). One that half the crew shares is none to show.
function crownsOf(id, d) {
  return crownGroups(d).flatMap(([, , crowns]) => crowns).flatMap((c) => {
    const l = ranked(c, d.all), best = l.filter((s) => s.v === l[0].v);
    return best.some((s) => s.x.account === id) && best.length * 2 <= d.all.length ? [{ k: c.k, icon: c.icon, text: c.f(l[0].v) }] : [];
  });
}

async function pageKings() {
  const out = [h('div', { class: 'phead' }, h('div', {}, h('h1', {}, t('nav.kings')), h('p', {}, t('st.kings_lead'))))];
  const d = await crewStats(true);
  const rows = (d && d.all) || [];
  const since = (d && d.crown_since) || {};
  const groups = d ? crownGroups(d) : [];
  const count = {};
  const sections = groups.map(([icon, title, crowns, note]) => {
    const cards = crowns.map((c) => {
      const sc2 = ranked(c, rows);
      if (!sc2.length) { // the crown keeps its place until someone can hold it
        return h('article', { class: 'king nw', tabindex: '0' }, h('span', { class: 'mk f' }, ic(c.icon)), h('span', { class: 'kt' }, t('crown.' + c.k)),
          h('span', { class: 'kh' }, h('b', {}, t('stats.crown_open'))), h('span', { class: 'kvv' }, SOON), h('span', { class: 'ks' }, c.need ? c.need() : t('st.collects')));
      }
      const best = sc2.filter((s) => s.v === sc2[0].v);
      const next = sc2.find((s) => s.v !== sc2[0].v);
      if (best.length * 2 <= rows.length) for (const s of best) count[s.x.account] = (count[s.x.account] || 0) + 1; // a crown half the crew shares counts for nobody's podium
      const held = since[c.k] ? (Date.now() / 1000 - since[c.k] < 86400 ? t('st.new_today') : tn('st.since_days', Math.floor((Date.now() / 1000 - since[c.k]) / 86400))) : '';
      const ahead = best.length > 1 ? t('kings.shared') : next ? t('kings.ahead_of', { name: next.x.name, v: c.f(next.v) }) : t('kings.alone');
      return h('article', { class: 'king' + (best.length > 1 ? ' tie' : ''), tabindex: '0' }, h('span', { class: 'mk f' }, ic(c.icon)), h('span', { class: 'kt' }, t('crown.' + c.k)),
        h('span', { class: 'kh' }, best.length > 1 ? h('span', { class: 'stack' }, ...best.slice(0, 4).map((s) => avatar({ ...s.x.member, level: s.x.level }))) : avatar({ ...best[0].x.member, level: best[0].x.level }),
          h('b', { title: best.map((s) => s.x.name).join(', ') }, best.length > 2 ? t('st.n_players', { n: best.length }) : best.map((s) => s.x.name).join(', '))),
        h('span', { class: 'kvv' }, c.f(sc2[0].v)), h('span', { class: 'ks' }, [held, ahead].filter(Boolean).join(' · ')));
    }).filter(Boolean);
    return cards.length ? h('section', { class: 'kgroup' }, h('h2', {}, h('span', { class: 'mk' }, ic(icon)), t(title)), h('div', { class: 'kings' }, ...cards),
      note ? h('p', { class: 'note2' }, t(note, { n: RATED_MAPS })) : '') : null;
  }).filter(Boolean);
  const steps = podium(rows, count);
  if (steps) {
    out.push(steps);
  } else if ((S.members || []).length > 1) { // alone there is nobody to share a podium with
    out.push(empty('krone', t('kings.empty_title'), t('kings.empty')));
  }
  out.push(...sections, h('p', { class: 'note2' }, t('stats.crown_rule')));
  return out;
}
