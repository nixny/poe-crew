/* Crew: Seitenwechsel „Welle“ (nixny, 23.12.; crew.css §50). Vom Klick aus läuft eine Welle über die Seite: vor ihr steht die alte,
   hinter ihr schon die neue. Wo sie über eine Karte läuft, leuchtet deren Rand auf und klingt langsam ab.
   Aufruf: crewTurn(main, swap). swap() tauscht den Inhalt von main und scrollt nach oben; main steht allein in .pg-w.
   Bei „Bewegung reduzieren“ und im verdeckten Fenster wird nur getauscht. */
(function () {
  'use strict';
  const LAUF = 300, SETZ = 170;                // ms: so lange läuft die Front, so lange schwingen die Teile aus
  const STOSS = 6, NACH = 10;                  // px: Schub der alten Teile vor der Front, Nachlaufen der neuen dahinter
  const RING = .85, GLUT = 1, AUS = 720;       // Helligkeit der Front, der Kartenränder; ms, in denen diese abklingen
  const KARTE = '.card,.tile,.rec,.sc,.kc,.tc,.king,.pod,.banner,.ktab,table,.kinglink';
  const ruhig = matchMedia('(prefers-reduced-motion: reduce)'), wurzel = document.documentElement;
  const px = (v) => v.toFixed(2) + 'px';
  const box = (c, wo) => { const e = document.createElement('div'); e.className = c; wo.append(e); return e; };
  let klick = null, halt = null, glut = [];
  addEventListener('pointerdown', (e) => { klick = { x: e.clientX, y: e.clientY, t: performance.now() }; }, { capture: true, passive: true });

  // Woher die Welle kommt: vom Klick, sonst (Tastatur, „zurück“) vom Reiter der neuen Seite.
  function ursprung(W) {
    if (klick && performance.now() - klick.t < 900) return klick;
    const a = document.querySelector('nav.tabs a[aria-current=page]'), r = a && a.getBoundingClientRect();
    return r && r.width ? { x: r.left + r.width / 2, y: r.top + r.height / 2 } : { x: W / 2, y: 80 };
  }
  // Die sichtbaren Teile einer Seite mit ihrer Lage: Raster lösen sich in ihre Karten auf, alles andere bleibt ganz.
  function teile(main, H) {
    const out = [];
    const geh = (e, tief) => {
      const r = e.getBoundingClientRect();
      if (!r.width || !r.height || r.top >= H || r.bottom <= 0 || out.length > 26) return;
      if (tief < 3 && !e.matches(KARTE) && e.querySelector(KARTE)) [...e.children].forEach((x) => geh(x, tief + 1)); else out.push([e, r]);
    };
    [...main.children].forEach((e) => geh(e, 0));
    return out;
  }

  window.crewTurn = function (main, swap) {
    if (halt) halt();
    if (!main.firstChild || ruhig.matches || document.hidden) { swap(); return; }
    const huelle = main.parentNode, W = wurzel.clientWidth, H = innerHeight, oben = main.getBoundingClientRect().top, vorher = teile(main, H), alle = [];
    const lauf = (e, k, o) => { const a = e.animate(k, { fill: 'both', ...o }); alle.push(a); };

    // Die alte Seite: ihre echten Teile, ohne die weit unter dem Fenster, fest an ihrer Stelle. Glut vom letzten Wechsel geht mit.
    const alt = box('pg-alt', document.body), alte = main.cloneNode(false);
    alt.inert = true; alt.setAttribute('aria-hidden', 'true'); alt.style.top = px(oben);
    [...main.children].filter((e) => e.getBoundingClientRect().top > H + 40).forEach((e) => e.remove());
    alte.append(...main.childNodes); alte.removeAttribute('id'); alte.querySelectorAll('[id]').forEach((e) => e.removeAttribute('id'));
    alt.append(alte, ...glut); glut = [];

    wurzel.classList.add('pg-lauf'); main.classList.add('pg-da');
    swap();
    // Was im Fenster liegt, steht sofort in seiner Endlage: Die Welle deckt es auf, kein zweites Einblenden. Erst danach messen.
    [...main.querySelectorAll('.rv-up:not(.vis)')].filter((e) => e.getBoundingClientRect().top < H).forEach((e) => e.classList.add('vis'));
    const neu = teile(main, H), feld = huelle.getBoundingClientRect(), stil = neu.map(([e]) => { const s = getComputedStyle(e); return { hell: +s.opacity, rund: s.borderTopLeftRadius, rand: parseFloat(s.borderTopWidth) > 0 }; });

    const at = ursprung(W), R = Math.hypot(Math.max(at.x, W - at.x), Math.max(at.y, H - at.y)) + 20, Q = 1.55;
    const radius = (t) => R * (1 - Math.pow(1 - t, Q)), wann = (d) => LAUF * (1 - Math.pow(1 - Math.min(1, d / R), 1 / Q)); // Front zur Zeit t (0 bis 1) und umgekehrt
    const erst = (r) => wann(Math.hypot(Math.max(r.left - at.x, 0, at.x - r.right), Math.max(r.top - at.y, 0, at.y - r.bottom)));
    const mitte = (r) => [r.left + r.width / 2 - at.x, r.top + Math.min(r.height, H - r.top) / 2 - at.y];
    const weg = (r, l) => { const [x, y] = mitte(r), h = Math.hypot(x, y) || 1; return `translate(${px(x / h * l)},${px(y / h * l)})`; };
    const WEICH = 'cubic-bezier(.16,.8,.24,1)';

    for (const [e, r] of vorher) if (alte.contains(e)) lauf(e, [{ transform: 'none', easing: 'cubic-bezier(.4,0,.8,.6)' }, { transform: weg(r, STOSS) }], { duration: 150, delay: Math.max(0, erst(r) - 50) });
    neu.forEach(([e, r], i) => {
      const { hell, rund, rand } = stil[i], ab = Math.max(0, erst(r) - 20), her = { duration: SETZ + 90, delay: ab, easing: WEICH };
      lauf(e, [{ opacity: 0, transform: weg(r, -NACH) }, { opacity: hell, offset: .42 }, { opacity: hell, transform: 'none' }], her);
      if (!rand || !e.matches(KARTE)) return;
      // Fertig gezeichneter Leuchtrand, der nur auf- und abblendet. Er liegt in der neuen Seite, die Front gibt ihn also mit frei.
      const l = box('pg-glut', huelle), an = Math.max(60, wann(Math.hypot(...mitte(r))) - ab), h = Math.min(r.height, 1400);
      l.style.cssText = `left:${px(r.left - feld.left)};top:${px(r.top - feld.top)};width:${px(r.width)};height:${px(h)};border-radius:${rund}`;
      l.classList.toggle('lang', h < r.height);
      l.animate([{ transform: weg(r, -NACH) }, { transform: 'none' }], { fill: 'both', ...her });
      l.animate([{ opacity: 0, easing: 'ease-out' }, { opacity: GLUT * hell, offset: an / (an + AUS), easing: 'cubic-bezier(.3,.3,.35,1)' }, { opacity: 0 }], { fill: 'both', duration: an + AUS, delay: ab });
      setTimeout(() => { l.remove(); glut = glut.filter((x) => x !== l); }, ab + an + AUS + 60);
      glut.push(l);
    });

    // Die Front: ein Loch in der alten Seite, derselbe Kreis in der neuen, dazwischen der Ring als Lichtkamm.
    const f = alt.getBoundingClientRect(), punkte = (r, x, y) => Array.from({ length: 65 }, (_, i) => `${px(at.x - x + r * Math.cos(i * Math.PI / 32))} ${px(at.y - y + r * Math.sin(i * Math.PI / 32))}`).join(',');
    const l0 = px(-W), r0 = px(2 * W), o0 = px(-H - f.top), u0 = px(2 * H - f.top), rahmen = `${l0} ${o0},${r0} ${o0},${r0} ${u0},${l0} ${u0},${l0} ${o0}`;
    const bilder = (form) => Array.from({ length: 11 }, (_, i) => ({ clipPath: form(radius(i / 10)), offset: i / 10 }));
    lauf(alt, bilder((r) => `polygon(evenodd,${rahmen},${punkte(r, f.left, f.top)},${l0} ${o0})`), { duration: LAUF });
    lauf(huelle, bilder((r) => `polygon(${punkte(r, feld.left, feld.top)})`), { duration: LAUF });
    const ring = box('pg-ring', document.body); ring.style.left = px(at.x - 500); ring.style.top = px(at.y - 500);
    lauf(ring, Array.from({ length: 11 }, (_, i) => ({ transform: `scale(${(Math.max(6, radius(i / 10)) / 500).toFixed(4)})`, opacity: RING * (i < 1 ? 0 : i < 7 ? 1 : (10 - i) / 3), offset: i / 10 })), { duration: LAUF });

    // Aufräumen, wenn die Bewegung steht. Die Glut klingt danach allein aus und hält niemanden auf.
    let uhr = 0;
    const fertig = () => {
      if (halt !== fertig) return;
      halt = null; clearTimeout(uhr); alle.forEach((a) => a.cancel()); alt.remove(); ring.remove();
      main.classList.remove('pg-da'); wurzel.classList.remove('pg-lauf');
    };
    halt = fertig;
    Promise.all(alle.map((a) => a.finished)).then(fertig, () => {});
    uhr = setTimeout(fertig, LAUF + SETZ + 600); // ein Fenster im Hintergrund beendet keine Bewegung
  };
})();
