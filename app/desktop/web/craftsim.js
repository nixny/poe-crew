// The simulator of the window "Crafting" (craftsim.go) and the comparison of clicks: for trying out how crafting goes without
// spending anything, and for those who know it and only want to read which way is the better one by the figures (nixny, 31.12.).
'use strict';

const M = { d: null, box: 'orb', find: '', side: -1, open: '', busy: false, run: null, show: false, bought: null, boughtOf: '', of: '' };
const SIM_BOX = ['orb', 'emotion', 'essence', 'alloy', 'bone', 'forge', 'blood'];
const simKind = (x) => (/Distilled/.test(x.id) ? 'emotion' : /VerisiumAlloy/.test(x.id) ? 'alloy' : x.do === 'swap' ? 'essence' : SIM_BOX.includes(x.do) ? x.do : 'orb');
const simMarks = (d, l) => !!d.tool && !l.stays && (d.tool.do === 'forge' || d.tool.do === 'blood' && !!l.suffix);

async function loadSim() {
  if (K.step !== 4) return;
  simGot(await api('GET', '/api/craft/sim'));
}
function simGot(d) {
  if (d.error) return msg(t('err.' + d.error), true);
  const same = JSON.stringify(d) === JSON.stringify(M.d), of = JSON.stringify([d.base, d.level, (d.wants || []).map((g) => g.id)]);
  if (of !== M.of) { M.run = null; M.show = false; M.find = ''; M.side = -1; M.open = ''; M.of = of; }
  M.d = d;
  if (d.wait) setTimeout(loadSim, 600);
  if (!same && K.step === 4) drawCrafting();
}
async function setSim(change) {
  if (M.busy) return; // a double click on a slow answer is one click
  M.busy = true;
  const d = await api('POST', '/api/craft/sim', change);
  M.busy = false;
  if (change.do !== 'tool') M.run = null;
  if (change.do === 'use' || change.do === 'until' || change.do === 'again' || change.do === 'white' || change.do === 'new') M.show = false;
  simGot(d);
}
// simKeep: the list last clicked in stays rolled to where it was. Called before the page is drawn anew; what it gives back is called after that.
const SIM_LISTS = ['.simkiste', '.simliste'];
for (const ev of ['pointerdown', 'keydown']) window.addEventListener(ev, (e) => { M.own = (e.target.closest && SIM_LISTS.find((q) => e.target.closest(q))) || ''; }, true);
function simKeep() {
  const kept = SIM_LISTS.filter((q) => q === M.own || (q === '.simkiste' && M.kept === M.box)).map((q) => [q, document.querySelector('#main ' + q)]).filter(([, el]) => el).map(([q, el]) => [q, el.scrollTop]);
  M.kept = M.box;
  return () => { for (const [q, top] of kept) { const el = document.querySelector('#main ' + q); if (el) el.scrollTop = top; } };
}
const simTool = (tool) => setSim({ do: 'tool', tool: { do: tool.do, id: tool.id, omens: tool.omens || [], marks: tool.marks || [] } });

// simPct writes a chance for a table of many: in per cent, finer the smaller it is.
const simPct = (p) => (p >= 0.995 ? 100 : p >= 0.1 ? Math.round(p * 100) : Number((p * 100).toPrecision(2))).toLocaleString(S.lang === 'de' ? 'de-DE' : 'en-US', { maximumFractionDigits: 3 }) + '\u00a0%';
const simRankOf = (l) => (l.of > 1 ? t('craft.rank_of', { n: l.tier, of: l.of }) : '');

// ── What a click is worth ──

// craftCompare lists what can be clicked now, the best first, each with what the whole way costs then.
function craftCompare(ranks, div) {
  const cost = craftColumn(ranks[0].cost, div, S.lang), least = ranks[0].cost;
  const more = (x) => (x.dead ? t('sim.dead', { odds: craftOdds(x.dead) }) : x.cost < least * 1.03 ? (x === ranks[0] ? '' : t('sim.same')) : t('sim.more', { cost: cost(x.cost - least) })) + (x.own && x !== ranks[0] ? ' · ' + t('sim.own') : '');
  return h('table', { class: 'crbuy crcmp' }, h('thead', {}, h('tr', {}, ['sim.click', 'sim.hits', 'sim.loses', 'sim.total'].map((k, i) => h('th', { scope: 'col', class: i ? 'r' : null }, t(k))))),
    h('tbody', {}, ranks.map((x, i) => h('tr', { class: i ? null : 'an' }, h('td', {}, h('b', {}, craftStepName(x)), x.names.length > 1 ? h('small', {}, t('sim.with', { list: x.names.slice(1).join(', ') })) : ''),
      h('td', { class: 'r' }, x.do === 'new' ? '–' : simPct(x.hit)), h('td', { class: 'r' + (x.do !== 'new' && x.lose >= 0.005 ? ' warnt' : '') }, x.do === 'new' ? '–' : simPct(x.lose || 0)), h('td', { class: 'r' }, h('b', {}, cost(x.cost)), h('small', {}, more(x)))))));
}

// simReason says what makes one click dearer than the other, from their figures.
function simReason(mine, best) {
  const odds = (p) => craftOdds(p), a = [];
  if ((mine.lose || 0) > (best.lose || 0) + 0.02) a.push(t('sim.why_lose', { a: odds(mine.lose), b: (best.lose || 0) >= 0.005 ? odds(best.lose) : t('sim.never') }));
  if (best.do !== 'new' && best.hit > mine.hit * 1.2 + 0.002) a.push(t('sim.why_hit', { a: odds(mine.hit), b: odds(best.hit) }));
  if (!a.length && mine.price > best.price * 1.2) a.push(t('sim.why_price', { a: craftMoney(mine.price, M.d.div, S.lang), b: craftMoney(best.price, M.d.div, S.lang) }));
  if (!a.length) a.push(t('sim.why_later'));
  return a.join(' ');
}

// simWord is what there is to learn from the last click: how good it was, and apart from that whether it was lucky.
function simWord(d) {
  const x = d.last, cost = craftColumn(x.mine ? x.mine.cost : 0, d.div, S.lang), out = [];
  if (x.mine) {
    const name = craftTitle(x.best), more = craftMoney(Math.max(0, x.mine.cost - x.best.cost), d.div, S.lang);
    out.push(h('p', { class: 'simurteil ' + (x.good === 'best' ? 'gut' : x.good === 'good' ? '' : 'warnt') }, h('b', {}, t('sim.good_' + x.good)), ' ', x.good === 'best' ? '' : x.good === 'dead' ? t('sim.dead', { odds: craftOdds(x.mine.dead) }) + '.' : x.best.do === 'new' ? t('sim.more_new', { cost: more }) : t('sim.more_than', { cost: more, name })));
    if (x.good !== 'best') out.push(x.good === 'good' ? '' : h('p', {}, simReason(x.mine, x.best)), x.best.do === 'new' ? '' : h('p', {}, h('b', {}, t('sim.why_best', { name })), ' ', t('craft.y_' + x.best.do)));
    if (x.luck !== undefined && Math.abs(x.luck) > Math.max(0.05 * x.mine.cost, 0.5)) out.push(h('p', {}, t(x.luck > 0 ? 'sim.lucky' : 'sim.unlucky', { cost: cost(Math.abs(x.luck)) })));
  }
  return out;
}

function simNews(d) {
  const x = d.last;
  if (!x) return h('section', { class: 'card simneu' }, h('p', { class: 'ch' }, ic('idee', 's'), t('sim.begin')), h('p', { class: 'crsay0' }, t(d.goals ? 'sim.begin_text' : 'sim.begin_free')));
  const list = (key, l) => (l.length ? h('p', {}, h('b', {}, t(key)), ' ', l.flatMap((y, i) => [i ? ' · ' : '', h('span', { class: y.goal ? 'simziel' : null }, ...modLine(y.text)), y.of > 1 ? ' (' + simRankOf(y) + ')' : ''])) : '');
  const hit = x.come.some((y) => y.goal) || x.fixed.some((y) => y.goal), lost = x.gone.some((y) => y.goal);
  return h('section', { class: 'card simneu' + (hit ? ' gut' : lost ? ' weg' : ''), role: 'status' }, h('p', { class: 'ch' }, ic(hit ? 'stern' : lost ? 'warn' : 'hammer', 's'), (x.times > 1 ? x.times.toLocaleString(S.lang === 'de' ? 'de-DE' : 'en-US') + ' × ' : '') + craftTitle(x.step)),
    x.times > 1 ? h('p', {}, t('sim.last_of')) : '', list('craft.news_gone', x.gone), d.well ? '' : list(x.step.do === 'divine' ? 'craft.news_rolled' : 'craft.news_new', x.come), list('craft.news_fixed', x.fixed), ...simWord(d));
}

// ── The item ──

function simItem(d) {
  const places = (suffix) => {
    const mine = d.lines.map((l, i) => [l, i]).filter(([l]) => !!l.suffix === suffix), room = d.slots[suffix ? 1 : 0], most = Math.max(room, d.rarity < 2 ? (d.base && K.d.item ? K.d.item.slots[suffix ? 1 : 0] : 3) : 0);
    const tool = d.tool && !d.tool.why ? d.tool : null;
    return h('div', { class: 'crside' }, h('p', { class: 'crsh' }, h('b', {}, t(suffix ? 'craft.suffixes' : 'craft.prefixes')), h('small', {}, t('sim.places', { n: mine.length, of: room }))),
      h('ul', { class: 'crplace' }, mine.map(([l, i]) => h('li', { class: [l.goal && 'da', l.gone > 0 && 'geht'].filter(Boolean).join(' ') || null }, l.goal ? ic('check') : l.fractured ? ic('schluessel') : h('i', { class: 'crp' }),
        h('div', {}, h('span', {}, modLine(l.text)), h('small', {}, [simRankOf(l), l.fractured && t('sim.fixed'), l.dark && t('sim.dark'), l.gone > 0 && !(tool && (tool.do === 'forge' || tool.do === 'blood')) && t('sim.goes', { p: simPct(l.gone) }), l.fix > 0 && t('sim.fixes', { p: simPct(l.fix) })].filter(Boolean).join(' · '))),
        simMarks(d, l) ? h('input', { type: d.tool.do === 'blood' ? 'radio' : 'checkbox', class: 'crhak', 'data-k': 'mark ' + i, checked: !!l.mark, 'aria-label': t('sim.mark', { name: l.text }), onchange: () => simTool({ ...d.tool, marks: d.tool.do === 'blood' ? [i] : l.mark ? d.tool.marks.filter((n) => n !== i) : [...(d.tool.marks || []), i] }) }) : '')),
      Array.from({ length: Math.max(0, most - mine.length) }, (_, i) => h('li', { class: 'simfrei' }, t(mine.length + i < room ? 'sim.free' : 'sim.later')))));
  };
  const cost = craftColumn(d.mean || d.spent, d.div, S.lang), num = (label, big, small) => h('div', {}, h('small', { class: 'crl' }, t(label)), h('strong', {}, big), h('small', {}, small));
  const miss = d.wants.filter((g) => g.have === undefined);
  return h('section', { class: 'card simteil' }, h('div', { class: 'critem' }, h('div', {}, h('b', { class: 'crr' + d.rarity }, d.kind), h('small', {}, t('craft.rarity' + d.rarity) + ' · ' + t('craft.level_short', { n: d.level })))),
    places(false), places(true),
    d.goals ? h('p', { class: 'hlp' }, d.done ? h('b', {}, t('craft.done')) : h('span', {}, t('sim.missing') + ' ', miss.flatMap((g, i) => [i ? ' · ' : '', ...modLine(craftLeast(g.text)), g.any ? ' (' + t('craft.any') + ')' : '']))) : h('p', { class: 'hlp' }, t('sim.no_goals')),
    h('div', { class: 'crzahl' }, num('sim.spent', cost(d.spent, true), t(d.clicks === 1 ? 'sim.click1' : 'sim.clicks', { n: d.clicks.toLocaleString(S.lang === 'de' ? 'de-DE' : 'en-US') })),
      d.done ? '' : d.left !== undefined ? num('sim.left', cost(d.left), t('sim.left_text')) : d.wait ? num('sim.left', '…', t('craft.wait')) : '',
      d.of ? num('sim.score', t('craft.of', { n: d.best, of: d.of }), t('sim.score_text')) : ''),
    h('div', { class: 'simtun' }, h('button', { type: 'button', class: 'btn ter', 'data-k': 'sim undo', disabled: !d.undo, onclick: () => setSim({ do: 'undo' }) }, t('sim.undo')),
      h('button', { type: 'button', class: 'btn ter', 'data-k': 'sim again', disabled: !d.undo, onclick: () => setSim({ do: d.white && d.own ? 'white' : 'again' }) }, ic('nochmal', 's'), t('sim.again')),
      d.own ? h('button', { type: 'button', class: 'btn ter', 'data-k': 'sim white', onclick: () => setSim({ do: d.white ? 'again' : 'white' }) }, t(d.white ? 'sim.mine' : 'sim.white')) : ''));
}

// ── The currency ──

function simUse(d) {
  if (d.well) return h('section', { class: 'card simjetzt' }, h('p', { class: 'ch' }, ic('auge', 's'), t('sim.well')), h('p', { class: 'crsay0' }, t('sim.well_text')),
    h('div', { class: 'crlist' }, d.well.map((l, i) => h('button', { type: 'button', class: l.goal ? 'ziel' : null, 'data-k': 'well ' + i, onclick: () => setSim({ do: 'take', i }) }, h('span', { class: l.goal ? 'simziel' : null }, modLine(craftText(l.text))), h('small', {}, l.goal ? t('sim.goal') : simRankOf(l))))),
    d.echo ? h('button', { type: 'button', class: 'btn ter crmore', 'data-k': 'others', onclick: () => setSim({ do: 'others' }) }, t('sim.others')) : '');
  const x = d.tool, tip = simTip(d);
  const fresh = (d.ranks || [])[0], anew = tip && fresh && fresh.do === 'new';
  if (!x) return h('section', { class: 'card simjetzt' }, h('div', { class: 'crkopf' }, h('div', {}, h('h3', {}, t('sim.pick')), h('p', {}, t('sim.pick_text')))));
  const does = (m) => craftOmen(m.does, x.do); // said where it is chosen: a tooltip alone teaches nobody
  const o = d.odds, num = (label, big, small, cls) => h('div', {}, h('small', { class: 'crl' }, t(label)), h('strong', { class: cls || null }, big), h('small', {}, small)), can = !x.why;
  const figures = [o && d.goals && d.wants.some((g) => g.have === undefined) ? num('sim.hit', craftNth(o.hit), t('sim.hit_text', { odds: craftOdds(o.hit) })) : '', o && d.lines.some((l) => l.goal) ? num('sim.lose', o.lose >= 0.005 ? simPct(o.lose) : t('sim.no'), t('sim.lose_text'), o.lose >= 0.005 ? 'warnt' : '') : '', num('sim.price', craftMoney(x.price, d.div, S.lang), t((x.omens || []).length ? 'sim.price_text' : 'sim.price_each'))].filter(Boolean);
  return h('section', { class: 'card simjetzt' }, h('div', { class: 'crkopf' }, x.pic ? itemPic(x.pic, 'big') : '', h('div', {}, h('h3', { class: 'crw' }, x.name)), h('button', { type: 'button', class: 'btn pri', 'data-k': 'use', disabled: !can, onclick: () => setSim({ do: 'use' }) }, t('sim.use'))),
    h('p', { class: 'crsay0' + (can ? '' : ' warnt') }, can ? craftDoes({ ...x, omens: (d.omens || []).filter((m) => m.on).map((m) => m.does) }) : t('sim.no_' + x.why)),
    d.omens && d.omens.length ? h('div', { class: 'crthema', role: 'group', 'aria-label': t('sim.omens') }, d.omens.map((m) => h('button', { type: 'button', 'data-k': 'omen ' + m.id, 'aria-pressed': String(!!m.on), title: does(m) + ' ' + craftMoney(m.price, d.div, S.lang), onclick: () => simTool({ ...x, omens: m.on ? x.omens.filter((id) => id !== m.id) : [...(x.omens || []), m.id] }) }, m.name))) : '',
    ...(d.omens || []).filter((m) => m.on).map((m) => h('p', { class: 'hlp simomen' }, h('b', {}, m.name + ':'), ' ', does(m))),
    can ? h('div', { class: 'crzahl' }, figures) : '',
    h('div', { class: 'simtun' }, can && d.goals && x.do === 'chaos' ? h('button', { type: 'button', class: 'btn ter', 'data-k': 'until', onclick: () => setSim({ do: 'until' }) }, ic('nochmal', 's'), t('sim.until')) : ''),
    anew ? h('p', { class: 'hlp' }, t('sim.crew_new')) : '');
}

const simTip = (d) => d.left !== undefined && !d.done;
function simBox(d) {
  const kinds = SIM_BOX.filter((k) => d.tools.some((x) => simKind(x) === k)), box = kinds.includes(M.box) ? M.box : 'orb';
  const never = (x) => /^(normal|magic|rare|plain|low|high|stuck)$/.test(x.why || ''); // what this kind of item cannot take at all comes last; what is only full or empty just now keeps its place
  const list = d.tools.filter((x) => simKind(x) === box).sort((a, b) => never(a) - never(b));
  return h('section', { class: 'card' }, h('div', { class: 'crthema simwahl', role: 'group', 'aria-label': t('sim.kind') }, kinds.map((k) => h('button', { type: 'button', 'data-k': 'box ' + k, 'aria-pressed': String(box === k), onclick: () => { M.box = k; drawCrafting(); } }, t('sim.box_' + k)))),
    h('div', { class: 'simkiste' }, list.map((x) => h('button', { type: 'button', class: x.why ? 'aus' : null, 'data-k': 'cur ' + x.id, 'aria-pressed': String(!!d.tool && d.tool.id === x.id), title: x.why ? t('sim.no_' + x.why) : null, onclick: () => simTool({ ...x, omens: d.tool && d.tool.do === x.do ? d.tool.omens : [] }) }, itemPic(x.pic, 'klein'), h('span', {}, h('b', {}, x.name), h('small', {}, craftMoney(x.price, d.div, S.lang)))))),
    h('div', { class: 'simtun simweiss' }, simTip(d) ? h('button', { type: 'button', class: 'btn ter', 'data-k': 'crew', onclick: () => setSim({ do: 'crew' }) }, ic('idee', 's'), t('sim.crew')) : '',
      h('button', { type: 'button', class: 'btn ter', 'data-k': 'sim new', onclick: () => setSim({ do: 'new' }) }, t('sim.new', { cost: craftMoney(d.fresh, d.div, S.lang) }))));
}

// simChances is everything that can come, with its chance; a line opens to its tiers.
function simChances(d) {
  const o = d.odds;
  if (!o || !o.come.length) return '';
  const words = craftFold(M.find).split(' ').filter(Boolean), sides = [0, 1].filter((i) => o.come.some((x) => !!x.suffix === !!i));
  const list = o.come.filter((x) => (M.side < 0 || !sides.includes(M.side) || !!x.suffix === !!M.side) && words.every((w) => craftFold(x.find).includes(w))), top = Math.max(...o.come.map((x) => x.p));
  const row = (x) => {
    const id = x.tiers[0].text + !!x.suffix, open = M.open === id;
    return h('li', { class: x.goal ? 'ziel' : null }, h('button', { type: 'button', 'data-k': 'come ' + id, 'aria-expanded': String(open), onclick: () => { M.open = open ? '' : id; drawCrafting(); } },
      h('span', {}, modLine(craftText(x.text)), h('small', {}, [t(x.suffix ? 'sim.suffix' : 'sim.prefix'), x.dark && t('sim.dark'), x.tiers.length > 1 && t('craft.tiers', { n: x.tiers.length }), x.goal > 0 && t('sim.goal_p', { p: simPct(x.goal) })].filter(Boolean).join(' · '))),
      h('i', { class: 'simbalken', 'aria-hidden': 'true' }, simBar(x.p / top)), h('b', {}, simPct(x.p))),
      open ? h('table', { class: 'crbuy' }, h('tbody', {}, x.tiers.map((y) => h('tr', { class: y.goal ? 'ziel' : null }, h('td', {}, t('sim.tier', { n: y.tier })), h('td', {}, craftText(y.text)), h('td', { class: 'r' }, t('sim.from_level', { n: y.level })), h('td', { class: 'r' }, simPct(y.p)))))) : '');
  };
  return h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('wuerfel', 's'), t('sim.can_come')), h('p', { class: 'crsay0' }, t(o.shown ? 'sim.come_well' : o.times > 1 ? 'sim.come_more' : 'sim.come_one', { n: o.times })),
    h('div', { class: 'tbar' }, h('input', { id: 'simfind', class: 'inp', type: 'search', autocomplete: 'off', placeholder: t('craft.find_mod'), 'aria-label': t('craft.find_mod'), value: M.find, oninput: (e) => { M.find = e.target.value; drawCrafting(); } })),
    sides.length > 1 ? h('div', { class: 'crthema', role: 'group', 'aria-label': t('craft.filter') }, [-1, 0, 1].map((i) => h('button', { type: 'button', 'data-k': 'side ' + i, 'aria-pressed': String(M.side === i), onclick: () => { M.side = i; drawCrafting(); } }, t(['craft.all_kinds', 'craft.prefixes', 'craft.suffixes'][i + 1])))) : '',
    list.length ? h('ul', { class: 'simliste' }, list.map(row)) : h('p', { class: 'hlp' }, t('craft.none_here')));
}
function simBar(share) {
  const el = document.createElement('span');
  el.style.width = Math.max(2, Math.round(share * 100)) + '%';
  return el;
}

// ── Below ──

async function simRun() {
  M.run = { wait: true };
  drawCrafting();
  M.run = await api('POST', '/api/craft/sim/run');
  drawCrafting();
}

function simFolds(d) {
  const fold = (id, icon, title, value, ...kids) => h('section', { class: 'card crfalt' }, h('details', craftSect('sect', id), h('summary', { 'data-k': 'fold ' + id, onclick: craftTurn }, ic(icon, 's'), t(title), h('em', {}, value)), h('div', {}, ...kids)));
  const r = M.run, out = [];
  out.push(fold('simbasics', 'idee', 'sim.basics', t('sim.basics_em'), h('dl', { class: 'simlern' }, ['sides', 'rarity', 'ranks', 'steps', 'omens', 'fixed', 'dark', 'luck'].map((k) => [h('dt', {}, t('sim.b_' + k)), h('dd', {}, t('sim.b_' + k + '_text'))]))));
  if (d.ranks) out.push(fold('simranks', 'stufe', 'sim.compare', t('sim.compare_em'), h('p', { class: 'crsay0' }, t('sim.compare_text')), craftCompare(d.ranks, d.div)));
  if (d.left > 0) {
    const cost = craftColumn(r && r.mean ? r.mean : d.left, d.div, S.lang);
    out.push(fold('simrun', 'wuerfel', 'sim.run', t('sim.run_em'), h('p', { class: 'crsay0' }, t('sim.run_text')),
      h('button', { type: 'button', class: 'btn ter', 'data-k': 'run', disabled: !!(r && r.wait), onclick: simRun }, t(r && r.wait ? 'sim.run_wait' : r ? 'sim.run_again' : 'sim.run_go')),
      r && r.n ? h('div', { class: 'crzahl' }, [['sim.r_mean', cost(r.mean), t('sim.r_said', { cost: cost(r.said) })], ['sim.r_half', cost(r.half), t('sim.r_half_text')], ['sim.r_bad', cost(r.bad), t('sim.r_bad_text')], ['sim.r_range', cost(r.costs[0]) + ' – ' + cost(r.costs[50]), t('sim.r_clicks', { n: craftCount(r.clicks, S.lang) })]].map(([a, b, c]) => h('div', {}, h('small', { class: 'crl' }, t(a)), h('strong', {}, b), h('small', {}, c)))) : r && r.none ? h('p', { class: 'hlp' }, t('sim.run_none')) : '',
      r && r.n ? craftCurve({ costs: r.costs, works: 1 }, Math.max(r.costs[45], 1), 0, cost) : '', r && r.n && r.n < 1000 ? h('p', { class: 'hlp' }, t('sim.r_less', { n: r.n })) : ''));
  }
  if (d.log.length) out.push(fold('simlog', 'zeit', 'sim.log', t(d.clicks === 1 ? 'sim.click1' : 'sim.clicks', { n: d.clicks.toLocaleString(S.lang === 'de' ? 'de-DE' : 'en-US') }), h('ol', { class: 'simlog' }, d.log.map((x) => h('li', {}, h('b', {}, (x.times > 1 ? x.times + ' × ' : '') + craftTitle(x.step)), x.good && x.good !== 'best' ? h('small', { class: x.good === 'good' ? null : 'warnt' }, t('sim.good_' + x.good)) : '',
    h('span', {}, [...x.gone.map((y) => '− ' + y.text), ...x.come.map((y) => '+ ' + y.text), ...x.fixed.map((y) => t('craft.news_fixed') + ' ' + y.text)].join(' · ')))))));
  return h('div', { class: 'crfalts' }, ...out);
}

// simPage is the fourth place of the window.
function simPage() {
  const d = M.d;
  if (!d) return [h('section', { class: 'card crmsg', role: 'status' }, ic('zeit'), h('div', {}, h('b', {}, t('craft.wait'))))];
  if (d.none) return [h('section', { class: 'card crmsg' }, ic('warn'), h('div', {}, h('b', {}, t('craft.e_prices')), h('span', {}, t('craft.e_prices_text'))))];
  return [h('p', { class: 'crmerk crbsp' }, ic('wuerfel'), h('span', {}, t('sim.lead'))),
    h('div', { class: 'crgrid simgrid' }, h('div', {}, simItem(d)), h('div', {}, simBox(d), simUse(d), simNews(d), simChances(d))), simFolds(d)];
}

// ── The plan in short, and what to buy for it ──

// craftBrief is the way as a table, for those who know how it is done.
function craftBrief(d, w) {
  const about = (ex) => craftAbout(ex, d.div, S.lang, w.mean[1]);
  const then = (path, i) => { const x = path[i]; return x.do === 'new' || craftSure(x) ? '–' : craftFree(x) || x.again ? t('sim.once_more') : x.else ? craftStepName(x.else) : t('sim.stop'); };
  const row = (path, i) => { const x = path[i]; return h('tr', { class: i === Math.min(d.ticks || 0, path.length - 1) && path === w.path ? 'an' : null }, h('td', {}, String(i + 1)), h('td', {}, h('b', {}, craftStepName(x)), x.names.length > 1 && x.do !== 'new' ? h('small', {}, t('sim.with', { list: x.names.slice(1).join(', ') })) : '', (x.gets || []).length ? h('small', {}, t('sim.for', { list: x.gets.map((g) => craftLeast(d.goals[g].text)).join(', ') })) : ''),
    h('td', { class: 'r' }, x.do === 'new' ? '–' : craftSure(x) ? t('craft.b_sure') : simPct(x.hit)), h('td', { class: 'r' }, craftPart(w, x) ? about(x.cost) : '–'), h('td', { class: 'r' }, craftPart(w, x) && x.left > 0 ? about(x.left) : '–'), h('td', {}, then(path, i))); };
  return [h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('plan', 's'), t('sim.brief_way')), h('div', { class: 'simrolle' }, h('table', { class: 'crbuy crcmp' }, h('thead', {}, h('tr', {}, ['sim.nr', 'sim.click', 'sim.hits', 'sim.share', 'sim.after', 'sim.else'].map((k, i) => h('th', { scope: 'col', class: i > 1 && i < 5 ? 'r' : null }, t(k))))), h('tbody', {}, w.path.map((_, i) => row(w.path, i))))), h('p', { class: 'hlp' }, t('sim.brief_note'))),
    w.ranks && !d.ticks ? h('section', { class: 'card' }, h('p', { class: 'ch' }, ic('stufe', 's'), t('sim.compare')), h('p', { class: 'crsay0' }, t('sim.compare_text')), craftCompare(w.ranks, d.div)) : ''];
}

// loadBought asks for it only where it is looked at: it takes a while to work out.
async function loadBought() {
  const d = K.d;
  if (CRAFT_OVER || K.step !== 3 || !d || !d.item || d.wait || !(d.brief || K.sect === 'bought')) return;
  const of = d.goals.length && !d.done && !d.err ? JSON.stringify([d.item.base, d.item.level, d.item.lines, craftIDs(), d.way, d.new, d.hour, craftAny(d)]) : '';
  if (of === M.boughtOf) return;
  M.boughtOf = of;
  M.bought = null;
  const look = async () => {
    const x = await api('GET', '/api/craft/bought');
    if (of !== M.boughtOf || x.error || !x.rows) return;
    const new_ = JSON.stringify(x) !== JSON.stringify(M.bought);
    M.bought = x;
    if (x.wait) setTimeout(() => { if (of === M.boughtOf) { if (K.step === 3) look(); else M.boughtOf = ''; } }, 700);
    if (new_ && K.step === 3) drawCrafting();
  };
  if (of) look();
}

// craftBought: up to which price an item that has one of the goals already is the better beginning than going on with this one.
function craftBought(d, w) {
  const b = M.bought, cost = craftColumn(w.mean[1], d.div, S.lang);
  if (w.works < 0.995) return h('p', { class: 'crsay0' }, t('sim.buy_not'));
  if (b && !b.rows.length) return h('p', { class: 'crsay0' }, t('sim.buy_none'));
  // Nobody has to pay more than new, plain ones would cost.
  const white = b && b.white, now = white && !white.err && white.works >= 0.995 ? Math.min(w.mean[1], white.cost) : w.mean[1], each = craftColumn(now, d.div, S.lang);
  const cell = (g, x, fixed) => {
    const worth = x && !x.err && x.works >= 0.995 ? now - x.cost : 0;
    return h('td', {}, !x || !white ? '…' : worth < Math.max(0.03 * now, 1) ? t('sim.buy_no') : [h('b', { class: 'crup' }, t('sim.buy_up', { cost: each(worth) })), h('button', { type: 'button', class: 'btn ter', 'data-k': 'buy ' + g.id + fixed, onclick: () => api('POST', '/api/craft/trade', { goal: g.id, fixed }) }, ic('suche', 's'), t('sim.buy_find'))]);
  };
  return h('div', {}, h('p', { class: 'crsay0' }, t('sim.buy_text')), b ? h('div', { class: 'simrolle' }, h('table', { class: 'crbuy crcmp simkauf' }, h('thead', {}, h('tr', {}, ['sim.buy_has', 'sim.buy_magic', 'sim.buy_fixed'].map((k) => h('th', { scope: 'col' }, t(k))))),
    h('tbody', {}, b.rows.map((r) => h('tr', {}, h('td', {}, modLine(craftLeast(r.goal.text))), cell(r.goal, r.magic, false), cell(r.goal, r.fixed, true)))))) : h('p', { class: 'hlp' }, t('craft.wait')),
    h('p', { class: 'hlp' }, t(now < w.mean[1] * 0.97 ? 'sim.buy_note_white' : 'sim.buy_note', { cost: now < w.mean[1] * 0.97 ? each(now) : cost(w.mean[1]) }) + ' ' + t('sim.buy_trade')));
}

// craftHow: the plan step by step, or in short.
const craftHow = (d) => (CRAFT_OVER ? '' : h('div', { class: 'seg simart', role: 'group', 'aria-label': t('sim.how') }, [false, true].map((on) => h('button', { type: 'button', 'data-k': 'brief ' + on, class: !!d.brief === on ? 'on' : null, 'aria-pressed': String(!!d.brief === on), onclick: () => setCraft({ brief: on }) }, t(on ? 'sim.brief' : 'sim.long')))));

// craftWhite says it where new, plain ones would get there for clearly less than the item with something fractured on it.
function craftWhite(d, w, cost) {
  const x = d.white;
  if (!x || w.works < 0.995 || x.works < 0.995 || x.cost > w.mean[1] * 0.8) return '';
  const n = craftCount(Math.max(1, x.news), S.lang), each = craftColumn(x.cost, d.div, S.lang);
  return h('section', { class: 'card crmsg simweg' }, ic('idee'), h('div', {}, h('b', {}, t('sim.white_less', { cost: each(x.cost), now: cost(w.mean[1]) })), h('span', {}, t('sim.white_text', { n, price: craftMoney(d.fresh, d.div, S.lang), clicks: craftCount(x.steps, S.lang), kind: d.item.kind }))),
    CRAFT_OVER ? '' : h('button', { type: 'button', class: 'btn ter', 'data-k': 'anew', onclick: () => setCraft({ alone: false }) }, t('sim.white_go')));
}
