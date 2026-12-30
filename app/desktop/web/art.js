// The game's pictures (item icons, gems) for the app page's builds and the tools' windows; the app fetches and keeps them.
'use strict';

// artTurn asks for two pictures at a time, the latest first: a browser has six lines to the app, and on a slow one to the
// pictures all would wait, the next click on a build with them.
const A = { wait: [], loads: 0, pics: {} };
function artTurn(ask) {
  const url = new Promise((done) => A.wait.push(() => ask().then(done)));
  artNext();
  return url;
}
function artNext() {
  if (A.loads >= 2 || !A.wait.length) return;
  A.loads++;
  A.wait.pop()().then(() => { A.loads--; artNext(); });
}

// art is one of the game's pictures. Without it (no connection) the place stays as it is: every picture has its name beside it.
function art(pic, cls) {
  const img = h('img', { class: cls, alt: '', draggable: 'false' });
  if (!pic) return img;
  if (A.pics[pic] === undefined) {
    A.pics[pic] = artTurn(() => fetch('/api/art?p=' + encodeURIComponent(pic), { headers: { 'X-PoeCrew-UI': SECRET } })
      .then((r) => (r.ok ? r.blob() : null)).then((b) => (b ? URL.createObjectURL(b) : null)).catch(() => null))
      .then((url) => { if (!url) delete A.pics[pic]; return url; }); // asked again the next time
  }
  A.pics[pic].then((url) => { if (url) img.src = url; });
  return img;
}
