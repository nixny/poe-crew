// The crafting helper's card in the overlay (crafthelp.go): the copied item, what to click next, how likely it works and
// what the way costs.
'use strict';

const CC = { open: false, done: false, was: '', soon: 0 };

function craftOver(box) {
  if (box) box.remove();
  CC.was = '';
}

// craftSound: heard like both menus of the overlay (overlay.js menuSound).
function craftSound(c) {
  const open = !!c && !c.note, done = open && !!c.done;
  const kind = !CC.known ? (open ? 'main' : '') : c && c.note && !CC.note ? 'bad' : done && !CC.done ? 'ok' : open !== CC.open && !(c && c.note) ? (open ? 'main' : 'back') : '';
  Object.assign(CC, { known: true, open: c && c.note ? CC.open : open, done, note: !!(c && c.note) });
  if (kind && window.crewKlick) crewKlick.play(kind);
}

function drawCraft(c) {
  craftSound(c);
  let box = document.getElementById('ocraft');
  if (!c || document.getElementById('omenu')) return craftOver(box); // the menu has the place
  if (!CC.soon) CC.soon = setTimeout(() => { CC.soon = 0; poll(); }, c.wait ? 120 : 250); // seen at once after the next click
  stack().classList.add('menuopen');
  const now = JSON.stringify([c, look.corner, look.keys, langNow]);
  if (now === CC.was) return;
  if (!box) { box = el('div'); box.id = 'ocraft'; document.body.appendChild(box); }
  box.className = 'omenu addon crc ' + look.corner;
  box.lang = langNow;
  box.replaceChildren(...craftCard(c));
  CC.was = now;
}

function craftCard(c) {
  const key = ovKey('craft'), lang = langNow;
  const money = (x) => craftMoney(x, c.div, lang);
  const big = (sign, title, text, cls) => { const d = el('div', 'crbig ' + (cls || '')), m = el('div'); m.append(el('b', '', title), el('span', '', text)); d.append(icon(sign), m); return d; };
  if (c.note) return [big('warn', t('craft.note_' + c.note), t('craft.note_' + c.note + '_text', { key }))];
  const it = c.item, goals = c.goals || [], have = goals.filter((g) => g.have !== undefined).length, out = [];

  const head = el('div', 'crtop'), name = el('div'), count = el('div', 'crcount');
  name.append(el('b', '', it.name || it.kind), el('small', '', [it.name && it.kind, t('craft.rarity' + it.rarity), t('craft.level', { n: it.level })].filter(Boolean).join(' · ')));
  if (goals.length) count.append(el('b', '', t('craft.of', { n: have, of: goals.length })), el('small', '', t('craft.reached')));
  head.append(name, count);
  out.push(head);

  const list = el('div', 'crmods');
  const rank = (x) => (x.of > 1 ? t('craft.tier', { n: x.tier, of: x.of }) : '');
  const row = (sign, text, right, cls) => { const r = el('div', cls || ''); r.append(sign, el('span', '', text.replace(/ %/g, '\u00a0%')), el('small', '', right)); list.append(r); };
  for (const g of goals) {
    if (g.have !== undefined) { const l = it.lines[g.have]; row(icon('check'), l.text, rank(l), 'da'); }
    else row(el('i', 'cro'), craftLeast(g.text), t('craft.missing'), 'fehlt');
  }
  for (const l of it.lines) {
    if (l.bad) row(icon('warn'), l.text, t('craft.in_way'), 'stoert');
    else if (!l.goal) row(el('i', 'crp'), l.text, [l.fractured && t('craft.fractured'), rank(l)].filter(Boolean).join(' · '), 'rest');
  }
  if (list.firstChild) out.push(list);

  const w = (c.ways || []).find((x) => x.kind === c.way) || (c.ways || [])[0];
  if (c.done) out.push(big('check', t('craft.done'), c.spent > 0 ? t('craft.done_spent', { cost: money(c.spent) }) : t('craft.done_text'), 'gut'));
  else if (c.wait) out.push(el('p', 'crwait', t('craft.wait')));
  else if (c.err === 'goals') out.push(big('amboss', t('craft.no_goals'), t('craft.no_goals_text', { key }), 'wahl'));
  else if (c.err || !w || !w.next) out.push(big('warn', t('craft.e_' + (c.err || 'noway')), t('craft.e_' + (c.err || 'noway') + '_text')));
  else {
    const n = w.next, box = el('div', 'crnext'), top = el('div', 'crlab'), main = el('div', 'crwhat'), free = it.free;
    top.append(el('span', '', t('craft.next')), el('span', '', it.rarity === 2 ? t('craft.free', { p: free[0], s: free[1] }) : ''));
    main.append(el('b', '', craftStepName(n)), el('b', '', money(n.price)));
    box.append(top, main);
    if (n.do !== 'new' && n.names.length > 1) box.append(el('p', '', t('craft.omens', { names: n.names.slice(1).join(t('craft.and')) })));
    const say = el('div', 'crodds');
    if (n.do !== 'new' && w.hit[1] >= 0.0005 && !craftPrepares(w)) say.append(el('b', '', t('craft.hit', { odds: craftOdds(w.hit[1]) })));
    if (n.do === 'new') say.append(el('span', '', craftNewNote(w)));
    else {
      if (craftPrepares(w)) say.append(el('span', '', t('craft.prep')));
      say.append(w.lose >= 0.005 ? el('span', 'warnt', t('craft.risk', { odds: craftOdds(w.lose) })) : el('span', '', t('craft.keeps')));
    }
    box.append(say);
    out.push(box);

    // One unit for the whole column: 700 exalted beside 2 divine orbs is hard to compare.
    const cost = craftColumn(w.mean[1], c.div, lang), ways = el('div', 'crways'), cap = el('div', 'crlab');
    cap.append(el('span', '', t('craft.to_goal')), el('span', '', t('craft.cost')), el('span', '', t('craft.clicks')));
    ways.append(cap);
    for (const x of c.ways) {
      const r = el('div', x === w ? 'on' : ''), what = el('span', '', t('craft.way_' + x.kind));
      const count = el('small', '', craftCount(x.steps, lang));
      count.append(el('i', '', ' ' + t('craft.clicks')));
      if (x.works < 0.995) what.append(el('em', '', t('craft.hit', { odds: craftOdds(x.works) })));
      r.append(what, el('b', '', cost(x.mean[1])), count);
      ways.append(r);
    }
    out.push(ways);
    if (w.works >= 0.995) out.push(el('p', 'crsay', t('craft.luck_short', { half: cost(w.half), bad: cost(w.bad) })));
    if (c.limit > 0) {
      const over = c.spent + n.price > c.limit, line = el('div', 'crlimit' + (over ? ' voll' : '')), bar = el('span', 'crbar'), i = el('i');
      i.style.width = Math.min(100, c.spent / c.limit * 100) + '%';
      bar.append(i);
      if (over) { const say = el('b', ''); say.append(icon('warn'), t('craft.over')); line.append(say); }
      line.append(el('span', '', t('craft.spent')), bar, el('span', '', t('craft.of_limit', { n: money(c.spent), of: money(c.limit) })));
      out.push(line);
      if (!over && w.within !== undefined) out.push(el('p', 'crsay', t('craft.within', { odds: craftOdds(w.within) })));
    } else if (c.spent > 0) out.push(el('p', 'crsay', t('craft.spent') + ': ' + money(c.spent)));
  }
  const foot = el('div', 'crfoot');
  foot.append(el('kbd', '', key), el('span', '', t(c.err === 'goals' ? 'craft.key_open' : 'craft.key_close')));
  if (!c.done) { // the words with the key for copying as a key
    const [a, b] = t('craft.key_again').split('{copy}');
    foot.append(el('span', '', a), el('kbd', '', t('item.copy_key')), el('span', '', b));
  }
  out.push(foot);
  return out;
}
