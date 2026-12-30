// A character's build over the game, right at the character (nixny, 30.12.: "das viel direkter und klarer zum charakter
// packen"): a violet part in their card of the profile. There a build is added and changed, no more; what is in it opens in
// the window "Builds" (tools.js), large enough to go through (nixny, 30.12.: "der mittelweg"). The assistant uses the same
// panel (buildAdd). Drawn with the app page's own h, ic, t, api and msg.
'use strict';

const B = { list: null, open: null, code: '', dir: null, boxes: {}, at: 0, n: 0, busy: false, later: 0 }; // open: the character a build is being chosen for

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
  for (const name in B.boxes) if (!(name in d.shown) && !(same && B.boxes[name].isConnected)) delete B.boxes[name];
  if (same) return;
  drawBuilds();
  if (S.ap === 'prof' || S.ap === 'werk' || (S.wiz || {}).active) refresh(true);
}

const drawBuilds = () => { for (const name in B.boxes) buildFill(name); };

function buildFold(name) {
  B.open = B.open === name ? null : name;
  B.code = '';
  B.dir = null;
  drawBuilds();
}

// buildGone takes a character's build away without another one in its place (nixny, 30.12.); the file stays in the folder
// and is offered again.
async function buildGone(name) {
  const r = await api('POST', '/api/builds/for', { char: name, file: '' });
  if (r.error) return msg(errText(r.error), true);
  B.open = null;
  await loadBuilds(true);
  drawBuilds();
  msg(t(name ? 'builds.removed_for' : 'builds.removed', { name }));
}

// openBuild shows what is in a character's build, in its window.
const openBuild = (name) => opened(api('POST', '/api/tools/open', { tool: 'builds', char: name }));

// buildSet gives a character a build that lies there.
async function buildSet(name, file) {
  const r = await (name ? api('POST', '/api/builds/for', { char: name, file }) : api('GET', '/api/builds/one?file=' + encodeURIComponent(file)));
  if (r.error) return msg(errText(r.error), true);
  B.open = null;
  await loadBuilds(true);
  drawBuilds();
  msg(t(name ? 'builds.added_for' : 'builds.added', { name }));
}

// buildTake adds what was chosen or pasted, for this character.
async function buildTake(name, what) {
  const good = what.filter((x) => !x.error), r = good.length ? await addBuilds(good, name, true) : {};
  const bad = r.error || (what.find((x) => x.error) || {}).error;
  if (r.files) { B.open = null; B.code = ''; }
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

// buildFill draws a character's part: the line with its buttons, and the place to add a build when it is asked for.
function buildFill(name) {
  const box = B.boxes[name], d = B.list;
  if (!box || !d) return;
  const g = groupOf(d.shown[name] || ''), open = B.open === name;
  const had = document.activeElement, key = (el) => el.id || el.getAttribute('data-k') || el.textContent, was = had && box.contains(had) ? key(had) : '', at = was && had.tagName === 'INPUT' && had.type === 'text' ? [had.selectionStart, had.selectionEnd] : null;
  const said = (label) => t(label) + (name ? ': ' + name : '');
  // One button (nixny, 30.12.): it folds out everything there is to do with the build.
  const what = open ? 'ui.close' : g ? 'profile.build_view' : 'builds.add';
  const fold = h('button', { type: 'button', 'data-k': 'mehr', class: 'btn ter', 'aria-expanded': String(open), 'aria-label': said(what), onclick: () => buildFold(name) }, ic(open ? 'x' : g ? 'plan' : 'upload', 's'), t(what));
  const lost = !g && d.builds.length && d.builds.every((b) => b.broken);
  box.className = 'chb addon' + (open ? ' auf' : '');
  box.replaceChildren(...[h('div', { class: 'chbk' }, h('span', { class: 'mk' }, ic('plan', 's')),
    h('div', {}, h('small', {}, t('profile.build_game')), h('b', {}, g ? groupName(g) : t('profile.build_none')), g && groupInfo(g) ? h('small', {}, groupInfo(g)) : ''), fold),
  open ? h('div', { class: 'chbn' }, lost ? h('p', { class: 'hlp warnt' }, ic('warn', 's'), t('builds.bad_text')) : '',
    g ? h('div', { class: 'tbar' }, h('button', { type: 'button', 'data-k': 'bau', class: 'btn ter', 'aria-label': said('builds.look'), onclick: () => openBuild(name) }, ic('auge', 's'), t('builds.look')),
      h('button', { type: 'button', 'data-k': 'weg', class: 'btn ter dangerbtn', 'aria-label': said('builds.remove'), onclick: () => buildGone(name) }, ic('papierkorb', 's'), t('builds.remove'))) : '',
    buildAdd('', { code: () => B.code, typed: (v) => { B.code = v; }, take: (what) => buildTake(name, what), lying: buildGood().filter((x) => !g || x.list[0].b.file !== g.list[0].b.file), pick: (f) => buildSet(name, f) }),
    buildKinds(h, ic, BUILD_SITES.map(([id, site], i) => [i ? ', ' : '', h('button', { type: 'button', class: 'lnk', onclick: () => api('POST', '/api/builds/site', { site: id }) }, site)]).concat(' ' + t('builds.k_ninja'))), buildDir(d)) : ''].filter(Boolean));
  const now = was && [...box.querySelectorAll('button,input,select')].find((el) => key(el) === was);
  if (!now) return was ? fold.focus({ preventScroll: true }) : undefined; // what was pressed is gone with the panel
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

// buildPart is that part for the page. The page is drawn anew all the time; the part stays the same element, so what is
// being typed stands still. name '': there is no character yet (the tools' page).
function buildPart(name) {
  let box = B.boxes[name];
  if (!box || box.key !== S.lang) {
    box = B.boxes[name] = h('div', { class: 'chb addon', id: 'bau-' + name });
    box.key = S.lang;
    buildFill(name);
  }
  loadBuilds();
  if (B.list && !(name in B.list.shown) && !B.later) B.later = setTimeout(() => { B.later = 0; loadBuilds(true); }, 1500); // just added: asked again once it is saved
  return B.list ? box : '';
}

// buildAtChar tells whether builds stand at the characters in the profile; without one the tools' page has the part.
const buildAtChar = (st) => apPages(st).some(([id]) => id === 'prof') && Object.keys((B.list || { shown: {} }).shown).some(Boolean);

// goBuilds leads to where a build is added, folded out: for the character asked for (the window "Builds"), else the one who
// plays (the overlay's menu: game), else the main one.
async function goBuilds(game, want) {
  await loadBuilds(true);
  const d = B.list || { shown: {} }, at = buildAtChar(S.state || {}), names = Object.keys(d.shown).filter(Boolean);
  const name = !at ? '' : [want, d.who, d.main].find((x) => names.includes(x)) || names[0];
  const add = game && at && !d.who && name !== want; // who plays is not in the profile yet, that comes first
  if (!add && B.open !== name) buildFold(name);
  S.ap = at ? 'prof' : 'werk';
  S.jump = add ? 'prof-found' : 'bau-' + name;
  S.ownWant = true;
  await refresh();
}
