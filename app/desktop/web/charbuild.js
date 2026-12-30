// A character's build over the game, right at the character (nixny, 30.12.: "das viel direkter und klarer zum charakter
// packen"): a violet part in their card of the profile. Its button adds a build or folds out what is in the one there is,
// and there it can be changed. The assistant uses the same panel (buildAdd). Until then builds had a window of their own.
// Drawn with the app page's own h, ic, t, api and msg; what is in a build comes from buildview.js.
'use strict';

// open: the character whose part is folded out, one at a time; more: another build is being chosen.
const B = { list: null, one: null, of: '', open: null, more: false, code: '', dir: null, boxes: {}, at: 0, n: 0, busy: false, later: 0, items: '' };

// buildGroups: builds that are called the same after the first " - " are parts of one, as the acts of a campaign: its name
// is said once, the parts below it are short.
function buildGroups(list) {
  const cut = (b) => (b.broken ? null : /^(.+?) - (.+)$/.exec(b.name)), n = new Map(), asc = new Map(), out = []; // by names others gave: a Map, no object, that has names of its own
  for (const b of list) { const m = cut(b); if (m && b.ascendancy) asc.set(m[2], (asc.get(m[2]) || new Set()).add(b.ascendancy)); }
  // Two classes under one name are two builds. A part that names none (the first acts) belongs to the only one there is.
  const of = (b, name) => name + '\n' + (b.ascendancy || ((asc.get(name) || {}).size === 1 ? [...asc.get(name)][0] : ''));
  for (const b of list) { const m = cut(b); if (m) n.set(of(b, m[2]), (n.get(of(b, m[2])) || 0) + 1); }
  for (const b of list) {
    const m = cut(b), key = m ? of(b, m[2]) : '', name = m && n.get(key) > 1 ? m[2] : '';
    let g = name ? out.find((x) => x.key === key) : null;
    if (!g) out.push(g = { key: name && key, name, asc: name && key.split('\n')[1], list: [] });
    g.list.push({ b, part: name && partName(m[1]) });
  }
  for (const g of out) g.list.sort((x, y) => x.part.localeCompare(y.part, S.lang, { numeric: true }));
  return out;
}
const buildGood = () => buildGroups(((B.list || {}).builds || []).filter((b) => !b.broken));
const groupOf = (file) => (file ? buildGood().find((g) => g.list.some((x) => x.b.file === file)) : undefined);
const groupName = (g) => g.name || partName(g.list[0].b.name);
const groupInfo = (g) => [g.asc || g.list[0].b.ascendancy, g.list.length > 1 && g.list.every((x) => /^(act|akt) \d/i.test(x.part)) ? t('profile.build_acts', { n: g.list.length }) : ''].filter(Boolean).join(' · ');

// partBefore is the part of the same build that comes before this one: act 3 before act 4. Only a number says so: which
// of "Leveling" and "Endgame" comes first, nobody told the app. Of several copies of that part the newest counts.
function partBefore(b) {
  const step = (name) => { const m = /^(\D*)(\d+)/.exec(name); return m && [m[1].trim().toLowerCase(), +m[2]]; };
  const copy = (file) => +(/ \((\d+)\)\.build$/i.exec(file) || [0, 1])[1]; // putBuild (builds.go) numbers them
  const g = groupOf(b.file), me = g && g.name && g.list.find((x) => x.b.file === b.file), at = me && step(me.part);
  let best = null;
  for (const x of at ? g.list : []) {
    const s = step(x.part);
    if (!s || s[0] !== at[0] || s[1] >= at[1]) continue;
    if (!best || s[1] > best.n || s[1] === best.n && copy(x.b.file) > copy(best.file)) best = { file: x.b.file, name: x.part, n: s[1] };
  }
  return best;
}

// loadBuilds asks what lies in the folder and whose is which; now: something was just changed here.
async function loadBuilds(now) {
  if (!now && (B.busy || Date.now() - B.at < 1500)) return;
  B.busy = true;
  const n = ++B.n, d = await api('GET', '/api/builds');
  if (n !== B.n) return; // asked again meanwhile: that answer counts
  B.busy = false;
  B.at = Date.now();
  if (!d.builds) return;
  const same = JSON.stringify(d) === JSON.stringify(B.list);
  B.list = d;
  if (same) return;
  V.parts = {}; // the files may be others now
  for (const name in B.boxes) if (!(name in d.shown)) delete B.boxes[name];
  await openBuilt(true);
  for (const name in B.boxes) buildFill(name);
  if (S.ap === 'prof' || S.ap === 'werk' || (S.wiz || {}).active) refresh(true);
}

// openBuilt reads the build that is folded out.
async function openBuilt(anew) {
  const who = B.open, file = who === null ? '' : ((B.list || {}).shown || {})[who];
  if (!file) { B.one = null; return; }
  if (!anew && B.one && B.one.file === file && B.of === who) return;
  const d = await api('GET', '/api/builds/one?peek=1&file=' + encodeURIComponent(file) + '&char=' + encodeURIComponent(who));
  if (B.open !== who) return;
  if (d.error) msg(errText(d.error), true);
  B.one = d.error ? null : d;
  if (B.of !== who) V.level = V.own = 0; // of another character: at their level
  B.of = who;
}

const drawBuilds = () => { if (B.open !== null) buildFill(B.open); }; // for buildview.js

async function buildFold(name) {
  B.open = B.open === name ? null : name;
  B.more = false;
  B.code = '';
  B.dir = null;
  await openBuilt();
  for (const n in B.boxes) buildFill(n);
}

// buildSet gives a character a build that lies there, or another act of theirs.
async function buildSet(name, file) {
  const r = await (name ? api('POST', '/api/builds/for', { char: name, file }) : api('GET', '/api/builds/one?file=' + encodeURIComponent(file)));
  if (r.error) return msg(errText(r.error), true);
  B.more = false;
  await loadBuilds(true);
  drawBuilds();
}

// buildTake adds what was chosen or pasted, for this character.
async function buildTake(name, what) {
  const good = what.filter((x) => !x.error), r = good.length ? await addBuilds(good, name, true) : {};
  const bad = r.error || (what.find((x) => x.error) || {}).error;
  if (r.files) { B.more = false; B.code = ''; }
  await loadBuilds(true);
  drawBuilds();
  if (bad) msg(errText(bad), true); else msg(t(name ? 'builds.added_for' : 'builds.added', { name }));
}

// addBuilds puts builds into the folder, for that character; the overview shows the first of them. One that lies there
// already is { file }.
async function addBuilds(what, char, chosen) {
  const files = [];
  let error = '';
  for (const one of what) {
    const r = one.file ? { files: [one.file] } : await api('POST', '/api/builds/import', one);
    if (r.error) error = r.error; else files.push(...r.files);
  }
  if (files.length) {
    const r = await api('POST', '/api/builds/give', { files, char, chosen });
    if (!r.open) await api('GET', '/api/builds/one?file=' + encodeURIComponent(files[0]));
  }
  return { error, files: files.length };
}

// buildAdd is how a build comes in: a file, a friend's code, or one that lies there already. id tells several panels of
// a page apart. o: code, typed (the text of the field), take (what was chosen or pasted), lying (groups), pick (a file).
function buildAdd(id, o) {
  const pick = h('input', { type: 'file', multiple: true, accept: BUILD_FILES, hidden: true, onchange: async () => {
    const what = await Promise.all([...pick.files].map(buildFrom));
    if (what.length) await o.take(what);
  } });
  const code = () => { if ((o.code() || '').trim()) o.take([{ text: o.code() }]); };
  return [h('div', { class: 'tbar' }, h('button', { type: 'button', id: 'wbfile' + id, class: 'btn ter', onclick: () => pick.click() }, ic('upload', 's'), t('wiz.addon_file')),
    // Pasted, it is looked at right away: a button "Check" beside it only raised the question what it is good for (nixny,
    // 29.12.). Whoever types it presses Enter.
    h('input', { id: 'wbcode' + id, class: 'inp', autocomplete: 'off', spellcheck: 'false', 'aria-label': t('builds.k_code'), placeholder: t('wiz.addon_code'), value: o.code() || '',
      oninput: (e) => { o.typed(e.target.value); if (/^insertFrom(Paste|Drop)/.test(e.inputType || '')) code(); }, onkeydown: (e) => { if (e.key === 'Enter') { e.preventDefault(); code(); } } }), pick),
  o.lying.length ? h('div', { class: 'fld' }, h('label', { for: 'wblie' + id }, t('builds.lying')), h('select', { id: 'wblie' + id, onchange: (e) => { if (e.target.value) o.pick(e.target.value); } },
    h('option', { value: '', selected: true }, t('builds.choose')), ...o.lying.map((g) => h('option', { value: g.list[0].b.file }, [groupName(g), groupInfo(g)].filter(Boolean).join(' · '))))) : ''];
}

// buildFill draws a character's part: the line with its button, and what is folded out.
function buildFill(name) {
  const box = B.boxes[name], d = B.list;
  if (!box || !d) return;
  const file = d.shown[name] || '', g = groupOf(file), open = B.open === name, more = open && (!g || B.more);
  const had = document.activeElement, key = (el) => el.id || el.getAttribute('data-k') || el.textContent, was = had && box.contains(had) ? key(had) : '', at = was && had.tagName === 'INPUT' && had.type === 'text' ? [had.selectionStart, had.selectionEnd] : null;
  const fold = h('button', { type: 'button', 'data-k': 'bau', class: 'btn ter', 'aria-expanded': String(open), 'aria-label': t(open ? 'ui.close' : g ? 'profile.build_view' : 'builds.add') + (name ? ': ' + name : ''), onclick: () => buildFold(name) },
    ic(open ? 'x' : g ? 'runter' : 'upload', 's'), t(open ? 'ui.close' : g ? 'profile.build_view' : 'builds.add'));
  const lost = !g && d.builds.length && d.builds.every((b) => b.broken);
  box.className = 'chb addon' + (open ? ' auf' : '');
  box.replaceChildren(...[h('div', { class: 'chbk' }, h('span', { class: 'mk' }, ic('plan', 's')),
    h('div', {}, h('small', {}, t('profile.build_game')), h('b', {}, g ? groupName(g) : t('profile.build_none')), g && groupInfo(g) ? h('small', {}, groupInfo(g)) : ''), fold),
  open && g ? h('div', { class: 'tbar' }, g.list.length > 1 ? h('div', { class: 'seg', role: 'group', 'aria-label': groupName(g) }, g.list.map((x) => h('button', { type: 'button', 'data-k': 'teil ' + x.b.file, class: x.b.file === file ? 'on' : null, 'aria-pressed': String(x.b.file === file), onclick: () => buildSet(name, x.b.file) }, x.part))) : '',
    h('button', { type: 'button', 'data-k': 'mehr', class: 'btn ter', 'aria-expanded': String(B.more), onclick: () => { B.more = !B.more; drawBuilds(); } }, ic(B.more ? 'x' : 'upload', 's'), t(B.more ? 'ui.cancel' : 'wiz.addon_other'))) : '',
  more ? h('div', { class: 'chbn' }, lost ? h('p', { class: 'hlp warnt' }, ic('warn', 's'), t('builds.bad_text')) : '',
    buildAdd('', { code: () => B.code, typed: (v) => { B.code = v; }, take: (what) => buildTake(name, what), lying: buildGood().filter((x) => !g || x.list[0].b.file !== g.list[0].b.file), pick: (f) => buildSet(name, f) }),
    buildKinds(h, ic, BUILD_SITES.map(([id, site], i) => [i ? ', ' : '', h('button', { type: 'button', class: 'lnk', onclick: () => api('POST', '/api/builds/site', { site: id }) }, site)]).concat(' ' + t('builds.k_ninja'))), buildDir(d)) : '',
  open && g && !more && B.one ? buildView(B.one) : ''].filter(Boolean));
  const now = was && [...box.querySelectorAll('button,input,select')].find((el) => key(el) === was);
  if (!now) return;
  now.focus({ preventScroll: true });
  if (at && at[0] !== null) now.setSelectionRange(...at);
}

// buildDir is the folder the builds lie in, which the game reads as well.
function buildDir(d) {
  const set = async (dir) => { const r = await api('POST', '/api/builds/dir', { dir }); if (r.error) return msg(errText(r.error), true); B.dir = null; await loadBuilds(true); drawBuilds(); };
  return [h('div', { class: 'setrow' }, h('div', {}, h('b', {}, t('builds.dir')), h('small', { class: 'pfad', title: d.dir }, h('bdi', {}, d.dir)), !d.game ? h('small', {}, t(d.own_dir ? 'builds.lead_own' : 'builds.lead_nogame')) : ''),
    d.own_dir ? h('button', { type: 'button', class: 'lnk', onclick: () => set('') }, t('builds.reset_dir')) : '',
    h('button', { type: 'button', class: 'lnk', onclick: () => { B.dir = B.dir === null ? d.dir : null; drawBuilds(); } }, t('builds.other_dir')),
    h('button', { type: 'button', class: 'lnk', onclick: async () => { const r = await api('POST', '/api/builds/folder', {}); if (r.error) msg(errText(r.error), true); } }, t('builds.show_dir'))),
  B.dir !== null ? h('div', { class: 'tbar' }, h('input', { id: 'wbdir', class: 'inp', autocomplete: 'off', spellcheck: 'false', 'aria-label': t('builds.dir'), value: B.dir, oninput: (e) => { B.dir = e.target.value; } }),
    h('button', { type: 'button', class: 'btn ter', onclick: () => set(B.dir) }, t('builds.use_dir'))) : ''];
}

// buildPart is that part for the page. The page is drawn anew all the time; the part stays the same element, so the tree,
// the pictures and what is being typed stand still. name '': there is no character yet (the tools' page).
function buildPart(name) {
  const items = (S.state || {}).items || '', key = S.lang + ' ' + items;
  if (B.items !== items) { S.items = B.items = items; if (B.list) openBuilt(true).then(drawBuilds); } // the game's names in another language
  let box = B.boxes[name];
  if (!box || box.key !== key) {
    box = B.boxes[name] = h('div', { class: 'chb addon', id: 'bau-' + name });
    box.key = key;
    buildFill(name);
  }
  loadBuilds();
  if (B.list && !(name in B.list.shown) && !B.later) B.later = setTimeout(() => { B.later = 0; loadBuilds(true); }, 1500); // just added: asked again once it is saved
  return B.list ? box : '';
}

// buildAtChar tells whether builds stand at the characters in the profile; without one the tools' page has the part.
const buildAtChar = (st) => apPages(st).some(([id]) => id === 'prof') && Object.keys((B.list || { shown: {} }).shown).some(Boolean);

// goBuilds leads to the build of the character who plays, folded out: from the overlay's menu (game), the tools and "Try".
async function goBuilds(game) {
  await loadBuilds(true);
  const d = B.list || { shown: {} }, at = buildAtChar(S.state || {}), names = Object.keys(d.shown).filter(Boolean);
  const name = !at ? '' : names.includes(d.who) ? d.who : names.includes(d.main) ? d.main : names[0], add = game && at && !d.who; // add: who plays is not in the profile yet, that comes first
  if (!add && B.open !== name) await buildFold(name);
  S.ap = at ? 'prof' : 'werk';
  S.jump = add ? 'prof-found' : 'bau-' + name;
  S.ownWant = true;
  await refresh();
}
