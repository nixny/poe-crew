// The crafting helper's card in the overlay (crafthelp.go), for a quick look while crafting; its keys are in craftmenu.go.
'use strict';

const CC = { open: false, done: false, was: '', soon: 0 };

function craftOver(box) {
  if (box) box.remove();
  CC.was = '';
}

// craftSound: heard like both menus of the overlay (overlay.js menuSound).
function craftSound(c) {
  const open = !!c && !c.note, done = open && !!c.done;
  const kind = !CC.known ? (open ? 'main' : '') : c && c.note && !CC.note ? 'bad' : done && !CC.done ? 'ok' : open !== CC.open && !(c && c.note) ? (open ? 'main' : CC.keys && !document.getElementById('omenu') ? 'back' : '') : ''; // it goes by itself without a sound, and before a menu's own
  const step = !kind && open && CC.open ? (!!c.plan !== !!CC.plan ? (c.plan ? 'main' : 'back') : c.way !== CC.way ? 'step' : c.plan && c.row !== CC.row ? 'nav' : '') : '';
  Object.assign(CC, { keys: open && c.keys, plan: open && c.plan, way: open && c.way, row: open && c.row, known: true, open: c && c.note ? CC.open : open, done, note: !!(c && c.note) });
  if ((kind || step) && window.crewKlick) crewKlick.play(kind || step);
}

function drawCraft(c) {
  if (c && c.away) return craftOver(document.getElementById('ocraft')); // it makes room for an item's value and comes back: no sound
  craftSound(c);
  let box = document.getElementById('ocraft');
  if (!c || document.getElementById('omenu')) return craftOver(box); // the menu has the place
  if (!CC.soon) CC.soon = setTimeout(() => { CC.soon = 0; poll(); }, c.wait ? 120 : 250); // seen at once after the next click
  if (c.plan) return craftOver(box); // the full plan lies over the game (crafting.js)
  stack().classList.add('menuopen');
  // While the next way is worked out the card keeps its form: the item as it is now, and the click from before, paler.
  if (c.ways && c.ways.length) CC.last = c;
  const old = c.wait && CC.last && CC.last.item.base === c.item.base && CC.last;
  const now = JSON.stringify([c, look.corner, look.keys, langNow]);
  if (now === CC.was) return;
  if (!box) { box = el('div'); box.id = 'ocraft'; document.body.appendChild(box); dropPrice(); } // the value's card has led here
  box.className = 'omenu addon crc ' + look.corner;
  box.lang = langNow;
  box.replaceChildren(...craftCard(c, old));
  CC.was = now;
}

// craftOther tells whether the click changed with the last one: then the card says so, or the hand would go on as before.
function craftOther(c, w) {
  const step = JSON.stringify([w.next.do, w.next.names]), way = c.item.base + w.kind, lines = JSON.stringify(c.item.lines);
  CC.flash = false; // it lights up once, not whenever the card is drawn anew
  if (step !== CC.step || lines !== CC.lines || way !== CC.for) CC.flash = CC.other = !!CC.step && step !== CC.step && way === CC.for;
  Object.assign(CC, { step, lines, for: way });
  return CC.other;
}

// craftCard, from top to bottom: what the last click did, the click now with both ends it can take, what is still missing,
// and what the way costs. All else is in the full plan, one key away.
function craftCard(c, old) {
  const key = ovKey('craft'), lang = langNow;
  const big = (sign, title, text, cls) => { const d = el('div', 'crbig ' + (cls || '')), m = el('div'); m.append(el('b', '', title), el('span', '', text)); d.append(icon(sign), m); return d; };
  if (c.note) return [big('warn', t('craft.note_' + c.note), t('craft.note_' + c.note + '_text', { key }))];
  const it = c.item, goals = c.goals || [], have = goals.filter((g) => g.have !== undefined).length, out = [];
  const x = old ? { ...old, spent: c.spent, limit: c.limit } : c, w = craftWay(x), ready = w && w.next && !c.done && !c.err;

  const n = craftNews(c);
  if (n) {
    const p = el('p', 'crnews ' + n[0]), m = el('span');
    m.append(el('b', '', n[1]), n[2]);
    if (c.tries > 1) m.append(' ' + t('craft.news_tries', { n: c.tries }));
    p.append(icon(craftNewsSign(n[0])), m);
    out.push(p);
  }
  const head = el('div', 'crtop'), name = el('div'), count = el('div', 'crcount');
  name.append(el('b', '', it.name || it.kind), el('small', '', [it.name && it.kind, t('craft.rarity' + it.rarity), t('craft.level_short', { n: it.level })].filter(Boolean).join(' · ')));
  if (goals.length) {
    const dots = el('span', 'crpkt');
    goals.forEach((_, i) => dots.append(el('i', i < have ? 'an' : '')));
    count.append(el('b', '', t('craft.of', { n: have, of: goals.length })), dots);
  }
  head.append(name, count);
  out.push(head);

  if (c.done) out.push(big('check', t('craft.done'), c.spent > 0 ? t('craft.done_spent', { cost: craftMoney(c.spent, c.div, lang) }) : t('craft.done_text'), 'gut'));
  else if (c.err === 'goals') out.push(big('amboss', t('craft.no_goals'), t('craft.no_goals_text', { key }), 'wahl'));
  else if (c.err) {
    const miss = c.err === 'hidden' ? goals.filter((g) => g.have === undefined).map((g) => craftText(g.text)).join(', ') : ''; // chosen for good there
    out.push(big('warn', t('craft.e_' + c.err), t('craft.e_' + c.err + '_text') + (miss ? ' ' + t('craft.e_hidden_take', { names: miss }) : '')));
  }
  else if (!ready) out.push(c.wait ? el('p', 'crwait', t('craft.wait')) : big('warn', t('craft.e_noway'), t('craft.e_noway_text')));
  else {
    const cost = craftColumn(w.mean[1], x.div, lang), s = w.next, first = w.path && w.path[0], other = !old && craftOther(c, w), box = el('div', 'crnext' + (old ? ' crbusy' : other ? ' anders' + (CC.flash ? ' neu' : '') : ''));
    const main = el('div', 'crwhat');
    main.append(el('b', '', craftStepName(s)), el('b', '', craftMoney(s.price, x.div, lang)));
    box.append(el('div', 'crlab', t(old ? 'craft.wait' : other ? 'craft.k_other' : 'craft.now')), main);
    if (s.do !== 'new' && s.names.length > 1) box.append(el('p', '', t('craft.omens', { names: s.names.slice(1).join(t('craft.and')) })));
    if (s.do === 'new') box.append(el('p', '', t('craft.k_white', { n: it.level }) + ' ' + craftNewNote(w)));
    else if (s.do === 'bone') box.append(el('p', '', t('craft.k_well')));
    if (s.do !== 'new' && first) {
      const fork = (sign, title, odds, text) => { const r = el('div'), m = el('span'); m.append(el('b', '', title), text); r.append(icon(sign), m, el('strong', '', odds)); return r; };
      const gets = (first.gets || []).map((g) => craftLeast(x.goals[g].text)), forks = el('div', 'crgabel');
      if (craftTry(w.path, 0)) forks.append(fork('pfeil', t('craft.try_first'), '', t('craft.try_odds', { odds: craftOdds(w.hit[1]) })));
      else if (!gets.length) forks.append(fork('pfeil', t('craft.prepares'), '', craftSure(first) ? '' : t('craft.k_prep_on', { odds: craftOdds(first.hit) }) + ' ' + t('craft.prep_else', { name: first.again ? t('craft.k_again') : first.else ? craftStepName(first.else) : t('craft.k_stop') })));
      else forks.append(fork('stern', craftSure(first) ? t('craft.b_sure') : t('craft.k_ok'), craftSure(first) ? '' : craftOdds(first.hit), gets.length > 1 ? t('craft.k_one', { n: gets.length }) : gets[0]));
      if (gets.length && !craftSure(first)) forks.append(fork('nochmal', t('craft.k_no'), craftOdds(1 - first.hit), first.again ? t('craft.k_again') : first.else ? craftStepName(first.else) : t('craft.k_stop')));
      box.append(forks);
    }
    if (s.do !== 'new' && w.lose >= 0.005) { const p = el('p', 'warnt'); p.append(icon('warn'), t('craft.risk', { odds: craftOdds(w.lose) })); box.append(p); }
    out.push(box);
  }

  if (!c.done && goals.length) { // what is there is counted above; a new item has none of it
    const anew = ready && w.next.do === 'new' && have > 0;
    const list = el('div', 'crmods'), row = (sign, text, cls) => { const r = el('div', cls); r.append(sign, el('span', '', text.replace(/ %/g, '\u00a0%'))); list.append(r); };
    for (const g of goals) if (anew || g.have === undefined) row(el('i', 'cro'), craftLeast(g.text), 'fehlt');
    if (!anew) for (const l of it.lines) if (l.bad) row(icon('warn'), t('craft.in_way') + ': ' + l.text, 'stoert');
    if (list.firstChild) out.push(el('div', 'crlab', t(anew ? 'craft.k_new_needs' : 'craft.k_missing')), list);
  }

  if (ready) {
    const cost = craftColumn(w.mean[1], x.div, lang), all = x.ways, sum = el('div', 'crrest');
    sum.append(el('b', '', t('craft.k_left', { cost: cost(w.mean[1]) })), el('span', '', all.length > 1 ? t('craft.k_way', { n: all.indexOf(w) + 1, of: all.length, name: t('craft.way_' + w.kind) }) : t('craft.way_' + w.kind)));
    out.push(sum);
    if (w.works < 0.995) out.push(el('p', 'crsay', t('craft.once', { odds: craftOdds(w.works) })));
    if (x.limit > 0) {
      const over = x.spent + w.next.price > x.limit, line = el('div', 'crlimit' + (over ? ' voll' : '')), bar = el('span', 'crbar'), i = el('i'), say = el('b', '');
      i.style.width = Math.min(100, x.spent / x.limit * 100) + '%';
      bar.append(i);
      say.append(icon('warn'), t('craft.over'));
      if (over) line.append(say, el('span', '', craftTooMuch(w.next.price, x.spent, x.limit, cost, x.div, lang)));
      else line.append(el('span', '', t('craft.spent')), bar, el('span', '', craftOf(cost(x.spent, true), cost(x.limit, true))));
      out.push(line);
    } else if (x.spent > 0) out.push(el('p', 'crsay', t('craft.spent') + ': ' + cost(x.spent, true)));
  }

  // The keys as long as the card has them; after that only the one that brings them back.
  const foot = el('div', 'crfoot'), cap = (k, text, cls) => { const s = el('span', cls); s.append(el('kbd', '', k), text); foot.append(s); return s; };
  if (!c.done && c.err !== 'goals') cap(t('item.copy_key'), c.auto ? t('craft.k_next') : '').append(...(c.auto ? [] : [el('kbd', '', key), t('craft.k_next')]));
  if (c.keys) {
    cap('Enter', t(c.err === 'goals' ? 'craft.g_goal' : 'craft.g_trade'));
    if (c.err !== 'goals') cap('↓', t('craft.g_plan'));
    if (ready && x.ways.length > 1) cap('← →', t('craft.g_way'), 'neben');
    cap('Esc', t('craft.g_close'), 'neben');
  } else if (key) cap(key, t(c.err === 'goals' ? 'craft.key_open' : 'craft.key_back'));
  out.push(foot);
  return out;
}
