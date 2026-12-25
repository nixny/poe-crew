/* Crew · Zuschauer-Ansicht (view-ansicht.js), Royal-Neon (21.12.). Quelle: design/view-ansicht.js, gepflegt von der Design-Session.
   Nicht von Hand in v2/ ändern. Gehört zu design/view.css.
   Zeichnet die ganze Zuschauer-Seite. view.js holt nur die Daten (wie bisher alle 15 s, nur bei sichtbarer Seite) und ruft:

   const v = crewView(document.getElementById('view'), { lang, t, logo: '/logo.svg' });
   v.update(data);          // data = Antwort von /api/v2/obs/<token>
   v.note('offline');       // leise goldene Zeile „Keine Verbindung …“, die alten Daten bleiben stehen
   v.note('revoked');       // rote Zeile „Link zurückgezogen“
   v.note('');              // Zeile weg

   t(key, vars) ist das t() aus view.js; fehlt ein Schlüssel (t gibt den Schlüssel zurück), gilt der eingebaute Text hier.
   Keine style-Attribute (CSP): Werte nur über style.setProperty. Spieler dürfen ein Feld avatar (URL) haben, sonst Initialen. */
'use strict';
(function () {
  const ICONS = {
    tod: '<path d="M12 3a7 7 0 0 0-7 7c0 2.3 1.1 4 2.5 5v3h9v-3c1.4-1 2.5-2.7 2.5-5a7 7 0 0 0-7-7Z"/><circle cx="9.3" cy="10.5" r="1.4"/><circle cx="14.7" cy="10.5" r="1.4"/><path d="M10 18v3M14 18v3M12 13.5v1.5"/>',
    level: '<path d="m6 13 6-6 6 6M6 19l6-6 6 6"/>',
    crew: '<circle cx="9" cy="8" r="3.5"/><path d="M2.5 20a6.5 6.5 0 0 1 13 0M16 4.6a3.5 3.5 0 0 1 0 6.8M18 14a6.5 6.5 0 0 1 3.5 6"/>',
    meldung: '<path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9"/><path d="M10.3 21a1.94 1.94 0 0 0 3.4 0"/>',
    offline: '<path d="M7 18h10a4 4 0 0 0 .7-7.94A6 6 0 0 0 6.2 9.2 4.5 4.5 0 0 0 7 18z"/><path d="M4 4l16 16"/>',
    warn: '<path d="M12 3 2 20h20Z"/><path d="M12 10v4M12 17h.01"/>'
  };
  const TXT = {
    de: { 'view.players_title': 'Spieler', 'view.feed_title': 'Letzte Meldungen', 'view.level': 'Level', 'view.deaths': 'Tode',
      'view.no_events': 'Noch nichts passiert.', 'view.just_now': 'gerade eben', 'view.min_ago': 'vor {n} Min.', 'view.h_ago': 'vor {n} Std.',
      'view.updated': 'Stand {time}', 'view.offline': 'Keine Verbindung. Es wird weiter versucht, angezeigt ist der letzte Stand.',
      'view.revoked': 'Dieser Link wurde zurückgezogen.', 'view.live': 'Live · {time}',
      'view.summary': '{n} Spieler · Ø Level {avg} · {d} Tode', 'view.died': 'ist gestorben', 'view.reached': 'erreicht Level {level}',
      'view.lv': 'Lv', 'view.more': 'Alle {n} zeigen', 'view.foot': 'Crew – für Path of Exile 2 · nicht offiziell, nicht mit Grinding Gear Games verbunden',
      'view.every': 'Aktualisiert sich alle 15 Sekunden, solange die Seite offen ist.' },
    en: { 'view.players_title': 'Players', 'view.feed_title': 'Latest events', 'view.level': 'Level', 'view.deaths': 'Deaths',
      'view.no_events': 'Nothing has happened yet.', 'view.just_now': 'just now', 'view.min_ago': '{n} min ago', 'view.h_ago': '{n} h ago',
      'view.updated': 'As of {time}', 'view.offline': 'No connection. Still trying; showing the last known state.',
      'view.revoked': 'This link has been revoked.', 'view.live': 'Live · {time}',
      'view.summary': '{n} players · avg level {avg} · {d} deaths', 'view.died': 'died', 'view.reached': 'reached level {level}',
      'view.lv': 'Lv', 'view.more': 'Show all {n}', 'view.foot': 'Crew – for Path of Exile 2 · unofficial, not affiliated with Grinding Gear Games',
      'view.every': 'Updates every 15 seconds while the page is open.' }
  };
  const NS = 'http://www.w3.org/2000/svg';
  const lvTier = (l) => (l >= 100 ? 100 : l >= 95 ? 95 : l >= 90 ? 90 : l >= 85 ? 85 : l >= 80 ? 80 : l >= 75 ? 75 : l >= 70 ? 70 : l >= 65 ? 65 : l >= 60 ? 60 : l >= 50 ? 50 : l >= 40 ? 40 : l >= 30 ? 30 : l >= 20 ? 20 : l >= 10 ? 10 : 0);

  function crewView(root, o) {
    o = o || {};
    const base = TXT[o.lang] || TXT.en;
    const t = (k, v) => {
      let s = o.t ? o.t(k, v) : k;
      if (!s || s === k) {
        s = base[k] || TXT.en[k] || k;
        if (v) for (const [a, b] of Object.entries(v)) s = s.split('{' + a + '}').join(String(b));
      }
      return s;
    };
    const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text !== undefined && text !== null) e.textContent = text; return e; };
    const icon = (name) => {
      const s = document.createElementNS(NS, 'svg'); s.setAttribute('class', 'i'); s.setAttribute('viewBox', '0 0 24 24'); s.setAttribute('aria-hidden', 'true');
      s.setAttribute('fill', 'none'); s.setAttribute('stroke', 'currentColor'); s.setAttribute('stroke-width', '1.75');
      s.setAttribute('stroke-linecap', 'round'); s.setAttribute('stroke-linejoin', 'round'); s.innerHTML = ICONS[name] || '';
      return s;
    };
    const initials = (n) => (n || '?').replace(/[^\p{L}\p{N}]/gu, '').slice(0, 2).toUpperCase() || '?';
    const time = (d) => d.toLocaleTimeString(o.lang || undefined, { hour: '2-digit', minute: '2-digit' });
    let now = Date.now() / 1000;
    const ago = (at) => {
      const m = Math.max(0, Math.round((now - at) / 60));
      if (m < 1) return t('view.just_now');
      if (m < 60) return t('view.min_ago', { n: m });
      const h = Math.round(m / 60);
      if (h < 48) return t('view.h_ago', { n: h });
      return new Date(at * 1000).toLocaleDateString(o.lang || undefined, { day: '2-digit', month: '2-digit' });
    };

    // ---- Gerüst ----
    const wrap = el('div', 'vw');
    const top = el('header', 'vtop');
    const logo = el('img'); logo.alt = 'Crew'; logo.src = o.logo || '/logo.svg';
    const live = el('span', 'vlive'); live.append(el('i'), el('span'));
    top.append(logo, live);
    const hero = el('section', 'vhero'); const h1 = el('h1', '', 'Crew'); const sum = el('p'); hero.append(h1, sum);
    const note = el('div', 'vnote'); note.setAttribute('role', 'status'); note.hidden = true;
    const ps = el('section', 'vsec'); const psh = el('div', 'vsh'); const psT = el('h2'); psT.append(icon('crew'), t('view.players_title'));
    const seg = el('div', 'vseg'); seg.setAttribute('role', 'group');
    const bL = el('button', '', t('view.level')), bD = el('button', '', t('view.deaths'));
    bL.type = bD.type = 'button'; seg.append(bL, bD); psh.append(psT, seg);
    const list = el('div', 'vps'); ps.append(psh, list);
    const fs = el('section', 'vsec'); const fsh = el('div', 'vsh'); const fsT = el('h2'); fsT.append(icon('meldung'), t('view.feed_title')); fsh.append(fsT);
    const feed = el('div', 'vfeed'); const more = el('button', 'vmore'); more.type = 'button'; more.hidden = true; fs.append(fsh, feed, more);
    const foot = el('footer', 'vfoot'); const upd = el('div'); foot.append(upd, el('div', '', t('view.every')), el('div', '', t('view.foot')));
    wrap.append(top, hero, note, ps, fs, foot);
    root.replaceChildren(wrap);

    let data = null, sort = 'level', all = false, lastTime = '';
    const setSort = (s) => { sort = s; bL.setAttribute('aria-pressed', String(s === 'level')); bD.setAttribute('aria-pressed', String(s === 'deaths')); if (data) players(); };
    bL.onclick = () => setSort('level'); bD.onclick = () => setSort('deaths');
    more.onclick = () => { all = true; if (data) events(); };
    setSort('level');

    function players() {
      const arr = [...data.players].sort((a, b) => sort === 'deaths'
        ? (b.deaths || 0) - (a.deaths || 0) || a.name.localeCompare(b.name)
        : (b.level || 0) - (a.level || 0) || a.name.localeCompare(b.name));
      const maxD = Math.max(1, ...arr.map((p) => p.deaths || 0));
      list.className = 'vps' + (sort === 'deaths' ? ' tode' : '');
      list.replaceChildren(...arr.map((p, i) => {
        const v = sort === 'deaths' ? (p.deaths || 0) : (p.level || 0);
        const r = el('div', 'vp' + (i === 0 && v ? ' first' : ''));
        r.style.setProperty('--q', String(Math.min(1, sort === 'deaths' ? v / maxD : v / 100)));
        const av = el('span', 'vav lf' + lvTier(p.level || 0));
        if (p.avatar) { const im = el('img'); im.alt = ''; im.src = p.avatar; av.append(im); } else av.textContent = initials(p.name);
        const nm = el('div', 'nm'); nm.append(el('b', '', p.name), el('small', '', [p.character, p.class].filter(Boolean).join(' · ') || '–'));
        const vv = el('div', 'vv'); const big = el('b');
        if (sort === 'deaths') { big.textContent = String(p.deaths || 0); vv.append(big); const s = el('span'); s.append(t('view.lv') + ' ' + (p.level || '–')); vv.append(s); }
        else { big.append(el('small', '', t('view.lv')), String(p.level || '–')); const s = el('span'); s.append(icon('tod'), String(p.deaths || 0)); vv.append(big, s); }
        r.append(el('span', 'rk', String(i + 1)), av, nm, vv);
        return r;
      }));
    }
    function events() {
      const evs = data.feed.filter((f) => f.kind === 'death' || f.kind === 'level').slice().reverse();
      const shown = all ? evs : evs.slice(0, 8);
      feed.replaceChildren(...(shown.length ? shown.map((f) => {
        const death = f.kind === 'death';
        const r = el('div', 'vf' + (death ? ' tod' : ''));
        const mk = el('span', 'mk'); mk.append(icon(death ? 'tod' : 'level'));
        const p = el('p'); p.append(el('b', '', f.name), ' ', el('span', '', death ? t('view.died') : t('view.reached', { level: f.level })));
        const sub = [f.character, death ? f.area : f.class].filter(Boolean).join(' · ');
        if (sub) p.append(el('small', '', sub));
        const tm = el('time', '', ago(f.at)); tm.dateTime = new Date(f.at * 1000).toISOString();
        r.append(mk, p, tm);
        return r;
      }) : [el('div', 'vempty', t('view.no_events'))]));
      more.hidden = all || evs.length <= 8;
      more.textContent = t('view.more', { n: evs.length });
    }

    function update(d) {
      if (!d || !d.players || !d.feed) return;
      data = d; now = d.now || Date.now() / 1000;
      h1.textContent = d.crew || 'Crew';
      document.title = (d.crew || 'Crew') + ' – Crew';
      const lv = d.players.filter((p) => p.level);
      const avg = lv.length ? Math.round(lv.reduce((a, p) => a + p.level, 0) / lv.length) : 0;
      const deaths = d.players.reduce((a, p) => a + (p.deaths || 0), 0);
      sum.replaceChildren();
      t('view.summary', { n: '\u0001' + d.players.length, avg: '\u0001' + (avg || '–'), d: '\u0001' + deaths }).split(/(\u0001[^ ·]+)/).forEach((part) => {
        if (part.startsWith('\u0001')) sum.append(el('b', '', part.slice(1))); else if (part) sum.append(part);
      });
      players(); events();
      const tm = time(new Date()); lastTime = tm;
      live.className = 'vlive'; live.lastChild.textContent = t('view.live', { time: tm });
      upd.textContent = t('view.updated', { time: tm });
      if (!note.classList.contains('rev')) note.hidden = true;
    }
    function setNote(kind) {
      note.className = 'vnote' + (kind === 'revoked' ? ' rev' : '');
      note.hidden = !kind;
      note.replaceChildren();
      if (kind) note.append(icon(kind === 'revoked' ? 'warn' : 'offline'), el('span', '', t(kind === 'revoked' ? 'view.revoked' : 'view.offline')));
      if (kind) { live.className = 'vlive off'; live.lastChild.textContent = lastTime ? t('view.updated', { time: lastTime }) : ''; }
    }
    return { update, note: setNote };
  }
  window.crewView = crewView;
})();
