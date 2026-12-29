// Which builds Crew can read, for the window "Builds", the app's page and the assistant: said everywhere in the same words
// (nixny, 29.12.: "es muss klar sein welche builds funktionieren"). What it takes is decided in builds.go.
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
