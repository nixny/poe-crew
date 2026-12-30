// The passive tree, drawn: for a build at its character (buildview.js) and the overlay menu's quick look (quick.js).
// A node is [id, x, y, kind, name, in an ascendancy, place in the sheet of pictures, effects]: kind "n" notable, "k"
// keystone, "j" jewel socket, "a" start of an ascendancy; the place is [x, y, width] or null, the effects are lines.
'use strict';

const TREE_SIZE = { k: 95, n: 62, j: 62, a: 80 }; // in the tree's own measure; a small one has 38

// treeSheet is the sheet with the pictures of all points, or null until it is here; then then() is called. Without a
// connection the tree stays one of dots.
function treeSheet(tree, then) {
  const s = treeSheet;
  if (s.img || !tree.sheet) return s.img || null;
  if (then) (s.wait = s.wait || []).push(then);
  if (s.busy) return null;
  s.busy = true;
  fetch('/api/art?p=' + encodeURIComponent(tree.sheet), { headers: { 'X-PoeCrew-UI': SECRET } }).then((r) => (r.ok ? r.blob() : Promise.reject(r.status)))
    .then((b) => new Promise((done, fail) => { const img = new Image(); img.onload = () => done(img); img.onerror = fail; img.src = URL.createObjectURL(b); }))
    .then((img) => { s.img = img; for (const go of s.wait || []) go(); }).catch(() => {}).then(() => { s.busy = false; s.wait = []; });
  return null;
}

// treePic is a point's picture for a list, round.
function treePic(tree, n, size) {
  const cv = document.createElement('canvas'), dpr = window.devicePixelRatio || 1, at = n[6];
  cv.width = cv.height = Math.round(size * dpr);
  cv.setAttribute('aria-hidden', 'true');
  const draw = () => { if (at && treeSheet.img) cv.getContext('2d').drawImage(treeSheet.img, at[0], at[1], at[2], at[2], 0, 0, cv.width, cv.height); };
  if (treeSheet(tree, draw)) draw();
  return cv;
}
const treeBig = (tree, taken) => [...taken].map((i) => tree.nodes[i]).filter((n) => n[3] === 'n' || n[3] === 'k');

// fitTree looks at what the build takes; without a point at the whole tree.
function fitTree(tree, taken, w, height, room = 400) {
  const pts = taken.size ? tree.nodes.filter((n, i) => taken.has(i)) : tree.nodes;
  const xs = pts.map((n) => n[1]), ys = pts.map((n) => n[2]), a = Math.min(...xs) - room, b = Math.max(...xs) + room, c = Math.min(...ys) - room, d = Math.max(...ys) + room;
  return { x: (a + b) / 2, y: (c + d) / 2, z: Math.min(w / (b - a), height / (d - c)) };
}

// pickSize is how large the chosen point is drawn: half its width in the window.
const pickSize = (n, z) => Math.max((TREE_SIZE[n[3]] || 38) * z * 1.25, 20);

// spotlight dims what is drawn so far and puts a glow and a wide ring around the chosen point.
function spotlight(g, px, py, r, w, height, col) {
  g.save();
  g.globalAlpha = +col.shade || 0.55;
  g.fillStyle = col.ground;
  g.fillRect(0, 0, w, height);
  g.globalAlpha = 1;
  const glow = g.createRadialGradient(px, py, r, px, py, r * 3.2);
  glow.addColorStop(0, 'rgba(255,255,255,.5)');
  glow.addColorStop(1, 'rgba(255,255,255,0)');
  g.fillStyle = glow;
  g.beginPath();
  g.arc(px, py, r * 3.2, 0, 2 * Math.PI);
  g.fill();
  g.beginPath();
  g.arc(px, py, r + 7, 0, 2 * Math.PI);
  g.lineWidth = 3;
  g.strokeStyle = col.ring;
  g.stroke();
  g.restore();
}

// paintTree draws the part the eye {x, y, z} sees. The colours are the canvas' own variables --b-…; over is the point
// under the mouse. The points that count are at least that many pixels wide on each side (least), so their picture can
// be seen however far away the eye is. The points in fresh are new and have a colour of their own. pick is the point the
// player chose: it stands large on top of everything, and the rest steps back. Its name stands in the text beside it
// (buildview.js), and under it while that text is about the point under the mouse.
function paintTree(cv, tree, taken, eye, over = -1, least = 9, fresh = null, pick = -1) {
  const w = cv.clientWidth, height = cv.clientHeight, dpr = window.devicePixelRatio || 1;
  if (!w) return;
  if (cv.width !== Math.round(w * dpr) || cv.height !== Math.round(height * dpr)) { cv.width = Math.round(w * dpr); cv.height = Math.round(height * dpr); }
  const g = cv.getContext('2d'), css = getComputedStyle(cv), col = {};
  for (const c of ['on', 'line', 'dot', 'ring', 'dim', 'ground', 'new', 'shade']) col[c] = css.getPropertyValue('--b-' + c).trim();
  const { x, y, z } = eye;
  g.setTransform(1, 0, 0, 1, 0, 0);
  g.clearRect(0, 0, cv.width, cv.height);
  g.setTransform(dpr * z, 0, 0, dpr * z, dpr * (w / 2 - x * z), dpr * (height / 2 - y * z));
  const seen = (n) => Math.abs(n[1] - x) * z < w / 2 + 150 && Math.abs(n[2] - y) * z < height / 2 + 150;
  const isNew = (i) => !!fresh && fresh.has(i);
  const lines = (on, news) => {
    g.beginPath();
    for (const [i, j, cx, cy] of tree.edges) {
      const a = tree.nodes[i], b = tree.nodes[j];
      if ((taken.has(i) && taken.has(j)) !== on || (on && (isNew(i) || isNew(j))) !== news || !seen(a) && !seen(b)) continue;
      g.moveTo(a[1], a[2]);
      if (cx === undefined) { g.lineTo(b[1], b[2]); continue; }
      const from = Math.atan2(a[2] - cy, a[1] - cx), to = Math.atan2(b[2] - cy, b[1] - cx), turn = (to - from + 3 * Math.PI) % (2 * Math.PI) - Math.PI;
      g.arc(cx, cy, Math.hypot(a[1] - cx, a[2] - cy), from, to, turn < 0); // the short way round
    }
    g.lineWidth = news ? Math.max(34, 3.5 / z) : on ? Math.max(20, 2 / z) : Math.max(8, 0.6 / z);
    g.strokeStyle = news ? col.new : on ? col.on : col.line;
    g.stroke();
  };
  lines(false, false);
  lines(true, false);
  if (fresh && fresh.size) lines(true, true);

  // From here in the window's own measure: pictures and names stay sharp and readable at every distance.
  g.setTransform(dpr, 0, 0, dpr, 0, 0);
  g.lineJoin = 'round';
  const sheet = treeSheet(tree), names = [], shown = [];
  tree.nodes.forEach((n, i) => {
    if (!seen(n)) return;
    const on = taken.has(i), big = n[3] === 'n' || n[3] === 'k', px = (n[1] - x) * z + w / 2, py = (n[2] - y) * z + height / 2;
    shown.push([n, i, on, big, px, py, Math.max((TREE_SIZE[n[3]] || 38) * z, on ? (big ? least : 2.5) : 0.4)]);
  });
  shown.sort((a, b) => a[2] - b[2] || a[3] - b[3]); // what counts lies on top
  const chosen = shown.findIndex(([, i, , , px, py]) => i === pick && px >= 0 && py >= 0 && px <= w && py <= height); // out of sight it dims nothing
  if (chosen >= 0) { const s = shown.splice(chosen, 1)[0]; s[6] = pickSize(s[0], z); shown.push(s); }
  for (const [n, i, on, big, px, py, r] of shown) {
    if (i === pick && chosen >= 0) spotlight(g, px, py, r, w, height, col);
    g.beginPath();
    g.arc(px, py, r, 0, 2 * Math.PI);
    g.fillStyle = isNew(i) ? col.new : on ? col.on : col.dot;
    g.fill();
    if (r >= 7 && n[6] && sheet) {
      g.save();
      g.clip();
      g.globalAlpha = on ? 1 : 0.4;
      g.drawImage(sheet, n[6][0], n[6][1], n[6][2], n[6][2], px - r, py - r, 2 * r, 2 * r);
      g.restore();
    }
    if (i === over || on && (big || r >= 7)) { g.lineWidth = isNew(i) ? 3 : i === over ? 2.5 : big ? 2 : 1.5; g.strokeStyle = i === over ? col.ring : isNew(i) ? col.new : big ? col.ring : col.on; g.stroke(); }
    if (i === pick && chosen >= 0 ? over >= 0 : big && z >= (on ? 0.07 : 0.15) && chosen < 0) names.push([n[4], px, py + r + (i === pick && chosen >= 0 ? 14 : 5), on]);
  }
  g.textAlign = 'center';
  g.textBaseline = 'top';
  g.lineWidth = 4;
  const taking = [];
  for (const [name, px, py, on] of names.reverse()) { // the build's own first; a name that would cover another stays away
    g.font = (on ? '600 ' : '400 ') + '12px ' + css.fontFamily;
    const half = g.measureText(name).width / 2 + 4;
    if (taking.some((b) => px - half < b[1] && px + half > b[0] && py < b[3] && py + 16 > b[2])) continue;
    taking.push([px - half, px + half, py, py + 16]);
    g.strokeStyle = col.ground;
    g.strokeText(name, px, py);
    g.fillStyle = on ? col.ring : col.dim;
    g.fillText(name, px, py);
  }
}
