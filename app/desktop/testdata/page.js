// Runs the app's page (web/app.js) without a browser, against an app made up here, and checks what it does. Started by
// TestPageDoes (pagedoes_test.go) with node; the page's file is the first argument. Only as much of a document as the
// page needs: elements, attributes, simple selectors, the focus.
'use strict';
const fs = require('fs'), path = require('path'), vm = require('vm');
const file = process.argv[2], web = path.dirname(file);

// ── A small document ──
const parts = (sel) => { const out = []; let d = 0, s = ''; for (const c of sel) { if (c === '(' || c === '[') d++; if (c === ')' || c === ']') d--; if (c === ',' && !d) { out.push(s.trim()); s = ''; } else s += c; } return [...out, s.trim()]; };
function one(el, sel) { // one compound selector: input.a#b[c=d]:not(…)
  const re = /^([a-zA-Z][\w-]*|\*)|#([\w-]+)|\.([\w-]+)|\[([\w-]+)(?:=["']?([^\]"']*)["']?)?\]|:not\(((?:[^()]|\([^)]*\))*)\)|:([\w-]+)/y;
  let at = 0, m;
  while (at < sel.length) {
    re.lastIndex = at;
    if (!(m = re.exec(sel))) throw new Error('selector: ' + sel);
    at = re.lastIndex;
    if (m[1] && m[1] !== '*' && el.tagName !== m[1].toUpperCase()) return false;
    if (m[2] && el.id !== m[2]) return false;
    if (m[3] && !el.classList.contains(m[3])) return false;
    if (m[4]) { const v = el.getAttribute(m[4]); if (v === null || (m[5] !== undefined && v !== m[5])) return false; }
    if (m[6] && matches(el, m[6])) return false;
    if (m[7] && !(m[7] === 'first-child' && el.parentElement && el.parentElement.children[0] === el)) return false; // :hover, :active: never here
  }
  return true;
}
function chain(el, steps) {
  if (!one(el, steps[steps.length - 1])) return false;
  if (steps.length === 1) return true;
  const next = steps[steps.length - 2] === '>', rest = steps.slice(0, next ? -2 : -1);
  for (let p = el.parentElement; p; p = p.parentElement) { if (chain(p, rest)) return true; if (next) return false; }
  return false;
}
const matches = (el, sel) => parts(sel).some((s) => chain(el, s.replace(/>/g, ' > ').split(/\s+(?![^(]*\))/).filter(Boolean)));
class El {
  constructor(tag) { this.tagName = tag.toUpperCase(); this.childNodes = []; this.attrs = {}; this.on = {}; this.parentElement = null; this.value = ''; this.scrollTop = 0; this.style = { setProperty(k, v) { this[k] = v; }, removeProperty() {} }; }
  get children() { return this.childNodes.filter((x) => x instanceof El); }
  get firstChild() { return this.childNodes[0] || null; }
  get id() { return this.attrs.id || ''; }
  get name() { return this.attrs.name || ''; }
  get type() { return this.attrs.type || (this.tagName === 'INPUT' ? 'text' : ''); }
  get placeholder() { return this.attrs.placeholder || ''; }
  get className() { return this.attrs.class || ''; }
  set className(v) { this.attrs.class = v; }
  get disabled() { return 'disabled' in this.attrs; }
  set disabled(v) { if (v) this.attrs.disabled = ''; else delete this.attrs.disabled; }
  get open() { return 'open' in this.attrs; }
  set open(v) { if (v) this.attrs.open = ''; else delete this.attrs.open; }
  get parentNode() { return this.parentElement; }
  get src() { return this.attrs.src || ''; }
  set src(v) { this.attrs.src = v; }
  get elements() { return this.querySelectorAll('input, select, textarea, button'); }
  get dataset() { const a = this.attrs; return new Proxy({}, { get: (_, k) => a['data-' + k], set: (_, k, v) => { a['data-' + k] = String(v); return true; }, deleteProperty: (_, k) => delete a['data-' + k] }); }
  get classList() {
    const el = this, list = () => el.className.split(/\s+/).filter(Boolean);
    return { contains: (c) => list().includes(c), add: (...c) => { el.className = [...new Set([...list(), ...c])].join(' '); }, remove: (...c) => { el.className = list().filter((x) => !c.includes(x)).join(' '); },
      toggle(c, on = !list().includes(c)) { if (on) this.add(c); else this.remove(c); } };
  }
  get isConnected() { let p = this; while (p.parentElement) p = p.parentElement; return p === doc.documentElement; }
  get textContent() { return this.childNodes.map((x) => (x instanceof El ? x.textContent : x.data)).join(''); }
  set textContent(v) { this.replaceChildren(v); }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; }
  removeAttribute(k) { delete this.attrs[k]; }
  append(...kids) { for (const k of kids) { if (k instanceof El) { k.remove(); k.parentElement = this; this.childNodes.push(k); } else this.childNodes.push({ data: k && k.data !== undefined ? k.data : String(k) }); } }
  appendChild(k) { this.append(k); return k; }
  replaceChildren(...kids) { for (const c of this.children) { if (c.contains(doc.activeElement)) doc.activeElement = doc.body; c.parentElement = null; } this.childNodes = []; this.append(...kids); }
  replaceWith(k) { const p = this.parentElement, i = p.childNodes.indexOf(this); p.childNodes[i] = k; k.parentElement = p; this.parentElement = null; }
  remove() { const p = this.parentElement; if (p) { if (doc.activeElement && doc.activeElement !== doc.body && this.contains(doc.activeElement)) doc.activeElement = doc.body; // moved, it loses the focus, as in a browser
    p.childNodes = p.childNodes.filter((x) => x !== this); this.parentElement = null; } }
  contains(x) { for (let p = x; p; p = p.parentElement) if (p === this) return true; return false; }
  matches(sel) { return matches(this, sel); }
  closest(sel) { for (let p = this; p; p = p.parentElement) if (matches(p, sel)) return p; return null; }
  querySelectorAll(sel) { return this.children.flatMap((c) => [...(matches(c, sel) ? [c] : []), ...c.querySelectorAll(sel)]); }
  querySelector(sel) { return this.querySelectorAll(sel)[0] || null; }
  addEventListener(ev, f) { (this.on[ev] = this.on[ev] || []).push(f); }
  dispatchEvent(e) { e.target = e.target || this; if (this['on' + e.type]) this['on' + e.type](e); for (const f of this.on[e.type] || []) f(e); }
  focus() { doc.activeElement = this; }
  blur() { if (doc.activeElement === this) doc.activeElement = doc.body; }
  getBoundingClientRect() { return { top: 0, left: 0, width: 0, height: 0 }; }
  getAnimations() { return []; }
  animate() { return { onfinish: null, cancel() {} }; }
  scrollIntoView() {}
  setSelectionRange() {}
  select() {}
  click() { return this.onclick && this.onclick({ target: this, currentTarget: this, preventDefault() {} }); }
}
const doc = { hidden: false, hasFocus: () => true, on: {}, createElement: (t) => new El(t), createElementNS: (_, t) => new El(t), createTextNode: (s) => ({ data: String(s), get textContent() { return this.data; }, set textContent(v) { this.data = v; } }),
  addEventListener(ev, f, capture) { (this.on[ev] = this.on[ev] || []).push([f, !!capture]); }, getElementById: (id) => doc.documentElement.querySelector('#' + id), querySelector: (s) => doc.documentElement.querySelector(s), querySelectorAll: (s) => doc.documentElement.querySelectorAll(s), contains: (x) => doc.documentElement.contains(x) };
doc.documentElement = new El('html');
doc.body = new El('body');
doc.documentElement.append(doc.body);
doc.activeElement = doc.body;
for (const [t, id] of [['div', 'ban'], ['div', 'bans'], ['main', 'main']]) { const e = new El(t); e.setAttribute('id', id); doc.body.append(e); }

// ── The app behind the page ──
const app = { state: {}, changes: 1, calls: [], answers: {} };
let shift = 0; // how far the page's clock is ahead
const tickers = [];
class Clock extends Date { constructor(...a) { if (a.length) super(...a); else super(Date.now() + shift); } static now() { return Date.now() + shift; } }
async function fetch(url, opt = {}) {
  const method = opt.method || 'GET', p = String(url).split('?')[0];
  const answer = (status, data) => ({ ok: status < 400, status, json: async () => data, blob: async () => ({}) });
  if (p.startsWith('lang/') || p === 'aufwand.json') return fs.existsSync(path.join(web, p)) ? answer(200, JSON.parse(fs.readFileSync(path.join(web, p), 'utf8'))) : answer(404, {});
  const body = typeof opt.body === 'string' ? JSON.parse(opt.body) : undefined;
  if (p === '/api/changes') return answer(200, { n: app.changes });
  if (p === '/api/state') return answer(200, JSON.parse(JSON.stringify(app.state)));
  app.calls.push([method, p, body]);
  const a = app.answers[method + ' ' + p];
  const r = typeof a === 'function' ? await a(body, String(url)) : a;
  return r === undefined ? answer(200, { ok: true }) : r.status ? answer(r.status, r.data) : answer(200, r);
}
const world = (more) => vm.createContext({ console, fetch, document: doc, location: { hash: '#key' }, navigator: {}, innerWidth: 1000, innerHeight: 720, Date: Clock, URL: Object.assign(function (u) { return new URL(u); }, { createObjectURL: () => 'blob:x', revokeObjectURL() {} }),
  setTimeout, clearTimeout, setInterval: (f, ms) => { tickers.push([f, ms]); return tickers.length; }, clearInterval() {}, requestAnimationFrame: (f) => setTimeout(f, 0), addEventListener() {}, matchMedia: () => ({ matches: false, addEventListener() {} }), Image: class {}, Event: class { constructor(type) { this.type = type; } }, ...more });
const ctx = world({ setTimeout: (f, ms) => setTimeout(() => { if (!app.window) f(); }, ms) }); // a tool's window is one of its own: what the dashboard still has to do does not draw into it
ctx.window = ctx;
const run = (code) => vm.runInContext(code, ctx);
const wait = (ms) => new Promise((r) => setTimeout(r, ms));
// until waits for what is to come, with plenty of time: it ends as soon as it is there.
async function until(f, what) { for (let i = 0; i < 400; i++) { if (f()) return; await wait(25); } throw new Error('never came: ' + what); }
const look = () => doc.getElementById('main').textContent;
const said = () => { const b = doc.getElementById('ban'); return b.classList.contains('on') ? b.textContent : ''; };
const T = (k, v) => run('t')(k, v);
const button = (text, root = doc.body) => root.querySelectorAll('button').find((b) => b.textContent.includes(text) && b.isConnected);
// press is a key on the keyboard, or with type 'mousedown' a button of the mouse: it goes to where the focus is and up to the document. A Tab nobody takes leaves the
// dialog, as in the Mac's window, which goes past every button.
function press(key, more) {
  let stop = false;
  const e = { type: 'keydown', key, code: '', target: doc.activeElement, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, stopPropagation() { stop = true; }, ...more };
  const top = (capture) => { for (const [f, c] of doc.on[e.type] || []) if (c === capture) f(e); };
  top(true);
  for (let p = doc.activeElement; p && !stop; p = p.parentElement) p.dispatchEvent(e);
  if (!stop) top(false);
  if (key === 'Tab' && !e.defaultPrevented) doc.activeElement = doc.body;
  return e;
}
const poll = () => tickers.find((x) => x[1] === 2000)[0]();
const asked = (m, p) => app.calls.filter((c) => c[0] === m && c[1] === p);
const eq = (a, b, what) => { if (JSON.stringify(a) !== JSON.stringify(b)) throw new Error(what + ': ' + JSON.stringify(a) + ', want ' + JSON.stringify(b)); };
const ok = (v, what) => { if (!v) throw new Error(what); };

const base = () => ({ version: '2.0.0', platform: 'darwin', lang: 'en', onboarded: true, server: '', logged_in: false, logging_in: false, error: '', game: { known: true, running: false }, solo: {}, p2p: {}, discord: {}, webview2: 'WKWebView',
  overlay: false, overlay_look: {}, update: {}, log_file: '/x/Client.txt', log_looked: true, char_seen: [] });
const me = (id, name, more) => ({ id, name, avatar: '', characters: [], crew: { id: 'c1', name: 'Crew', role: 'member' }, ...more });
// at puts the page in front of an app in this state, with nothing left of the test before.
async function at(state, page = 'ueb', answers = {}) {
  app.state = { ...base(), ...state }; app.answers = answers;
  app.window = false;
  shift += 3600000;
  for (const x of doc.body.children) if (!x.id) x.remove();
  doc.activeElement = doc.body;
  run(`Object.assign(S, { wiz: null, prof: null, crewData: null, bannerMe: null, bannerAt: 0, ownAt: 0, ownWant: false, ownKey: '', pics: {}, lost: {}, accessDone: null, owner: undefined, std: undefined, stdSig: undefined, stdFail: 0, loginRan: false, discordRan: false, jump: '', crewPick: '' }); if (typeof B === 'object') Object.assign(B, { list: null, open: null, code: '', dir: null, boxes: {}, at: 0, busy: false }); S.ap = '${page}'; msg('');`);
  await run('refresh()');
  await wait(30);
  app.calls.length = 0;
}
const wiz = (w) => { ctx.W = { active: true, began: true, again: true, ...w }; run('S.wiz = W'); return run('refresh()'); };
// tool opens a tool's window (web/tools.js) on the same document, with its own scripts: gives its run.
async function tool(name) {
  doc.body.children.find((x) => x.id === 'main').replaceChildren();
  app.window = true;
  const win = world({ location: { hash: '#key', search: '?w=' + name }, URLSearchParams, sessionStorage: { getItem: () => '1', setItem() {} }, scrollTo() {}, scrollBy() {}, crewKlick: { set() {}, play() {} } });
  win.window = win;
  const go = (code) => vm.runInContext(code, win), from = tickers.length;
  app.answers['GET /api/tools'] = { lang: 'en', items: 'en', platform: 'darwin', volume: 50 };
  for (const f of ['keys.js', 'worth.js', 'art.js', 'buildfile.js', 'buildtree.js', 'buildview.js', 'craftwords.js', 'crafting.js', 'craftsim.js', 'tools.js']) go(fs.readFileSync(path.join(web, f), 'utf8'));
  return { run: go, poll: () => { app.changes++; return tickers.slice(from).find((x) => x[1] === 2000)[0](); } };
}
const tests = require('./page_tests.js')({ app, run, wait, until, look, said, T, button, press, poll, asked, eq, ok, me, at, wiz, doc, ahead: (ms) => { shift += ms; }, file: (p) => fs.readFileSync(path.join(web, p), 'utf8'), ctx: (k, v) => { ctx[k] = v; }, tool });

let now = ''; // a test that waits for ever ends the program: that is no success
process.on('exit', () => { if (now) { console.log('FAIL  ' + now + ': waits for ever'); process.exitCode = 1; } });
(async () => {
  app.state = base();
  for (const f of ['keys.js', 'buildfile.js', 'worth.js', 'charbuild.js']) if (fs.existsSync(path.join(web, f))) run(fs.readFileSync(path.join(web, f), 'utf8'));
  run(fs.readFileSync(file, 'utf8'));
  await until(() => tickers.some((x) => x[1] === 2000), 'the page');
  const only = process.argv[3];
  let bad = 0;
  for (const [name, f] of Object.entries(tests)) {
    if (only && !name.includes(only)) continue;
    now = name;
    try { await f(); console.log('ok    ' + name); } catch (e) { bad++; console.log('FAIL  ' + name + ': ' + (only ? e.stack : e.message)); }
  }
  now = '';
  process.exit(bad ? 1 : 0);
})().catch((e) => { console.log('FAIL  ' + e.stack); process.exit(1); });
