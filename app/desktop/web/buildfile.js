// Builds as files, for the profile, the assistant and the window "Builds". Which ones Crew can read: said everywhere in the
// same words (nixny, 29.12.: "es muss klar sein welche builds funktionieren"); what it takes is decided in builds.go. And
// which of them are parts of one build. B.list is each page's own: what the app says of the folder.
'use strict';

const BUILD_FILES = '.build,.zip,application/json,application/zip';
const BUILD_SITES = [['mobalytics', 'Mobalytics'], ['maxroll', 'Maxroll'], ['ninja', 'poe.ninja']];
const BUILD_KINDS = [['yes', 'check', ['file', 'zip', 'code']], ['no', 'x', ['link', 'pob']]]; // builds.k_…

// buildKinds is the list, made with the page's own h and ic: what works, and for the rest the way that does. sites
// stands in place of the names of the sites, where the page can open them.
const buildKinds = (h, ic, sites) => h('div', { class: 'bgeht' }, ...BUILD_KINDS.map(([group, sign, kinds]) => h('section', { class: group }, h('h3', {}, t('builds.k_' + group)),
  h('ul', {}, ...kinds.map((k) => h('li', {}, h('span', { class: 'mk' }, ic(sign, 's')), h('span', {}, h('b', {}, t('builds.k_' + k)), h('small', {}, k === 'file' && sites || t('builds.k_' + k + '_sub')))))))));

// buildFrom reads a chosen file: a build, or a package of them ("PK" at its start).
async function buildFrom(f) {
  if (f.size > 1048576) return { error: 'build.big' };
  try {
    if (await f.slice(0, 2).text() !== 'PK') return { text: await f.text() };
    const url = await new Promise((done, fail) => { const r = new FileReader(); r.onload = () => done(r.result); r.onerror = fail; r.readAsDataURL(f); });
    return { zip: url.slice(url.indexOf(',') + 1) };
  } catch (e) { return { error: 'build.gone' }; }
}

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
