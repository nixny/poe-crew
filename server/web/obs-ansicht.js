/* Crew · OBS-Ansicht (obs-ansicht.js), Royal-Neon (21.12.). Quelle: design/obs-ansicht.js, gepflegt von der Design-Session.
   Nicht von Hand in v2/ ändern. Gehört zu design/obs.css.
   Zeichnet die OBS-Bausteine. obs.js holt nur die Daten und ruft update(data); die Gestaltung liegt ganz hier.

   const v = crewObs(document.getElementById('obs'), { show: ['stats'], sek: 10, lang: 'de', t });
   v.update(data);   // data = Antwort von /api/v2/obs/<token>
   v.status(text);   // z. B. „Link zurückgezogen“, leer = weg

   Bausteine (Reihenfolge wie in show): stats (rotierende Crew-Stats mit ablaufendem Balken), last_death, feed, deaths, levels.
   t(key, vars) ist das t() aus obs.js; fehlt ein Schlüssel (t gibt den Schlüssel zurück), gilt der eingebaute Text hier.
   Nur ein Spieler (data.only_me, „Nur ich“): eigene Werte statt Ranglisten. Oben steht der Spielername statt der Crew, die Stats
   wechseln zwischen „Charakter“, „Kurioses“ und „Zuletzt“, Tode und Level sind je eine große Zahl.
   Keine style-Attribute (CSP): Werte nur über style.setProperty. Spieler dürfen ein Feld avatar (URL) haben, sonst Initialen. */
'use strict';
(function () {
  const ICONS = {
    tod: '<path d="M12 3a7 7 0 0 0-7 7c0 2.3 1.1 4 2.5 5v3h9v-3c1.4-1 2.5-2.7 2.5-5a7 7 0 0 0-7-7Z"/><circle cx="9.3" cy="10.5" r="1.4"/><circle cx="14.7" cy="10.5" r="1.4"/><path d="M10 18v3M14 18v3M12 13.5v1.5"/>',
    level: '<path d="m6 13 6-6 6 6M6 19l6-6 6 6"/>',
    crew: '<circle cx="9" cy="8" r="3.5"/><path d="M2.5 20a6.5 6.5 0 0 1 13 0M16 4.6a3.5 3.5 0 0 1 0 6.8M18 14a6.5 6.5 0 0 1 3.5 6"/>',
    zeit: '<circle cx="12" cy="12" r="8.5"/><path d="M12 7.5V12l3 2"/>',
    afk: '<path d="M20 14.5A8 8 0 1 1 9.5 4a6.5 6.5 0 0 0 10.5 10.5Z"/>',
    panne: '<path d="M14.7 6.3a4 4 0 0 0-5.4 5.4L3 18v3h3l6.3-6.3a4 4 0 0 0 5.4-5.4l-2.6 2.6-2.4-.6-.6-2.4Z"/>',
    hammer: '<path d="M12.9 4.1 20 11.1 17.1 14 10.1 6.9Z"/><path d="m14.4 11.3-9 9.1a1.2 1.2 0 0 1-1.7-1.7l9-9.1"/>',
    absturz: '<path d="M13 2 4 14h7l-1 8 9-12h-7Z"/>',
    haus: '<path d="M4 11.5 12 4.5l8 7"/><path d="M6 10v10h12V10"/><path d="M10 20v-5h4v5"/>',
    schluessel: '<circle cx="8" cy="15" r="4"/><path d="M11 12l8.5-8.5M16 7l2.5 2.5M13.5 9.5 16 12"/>',
    fenster: '<rect x="3.5" y="7.5" width="12" height="10" rx="1.5"/><path d="M8 7.5V6a1.5 1.5 0 0 1 1.5-1.5h9.5A1.5 1.5 0 0 1 20.5 6v7a1.5 1.5 0 0 1-1.5 1.5h-3.5M3.5 10.5h12"/>',
    akt: '<path d="M5 21V4M5 4h11l-2 4 2 4H5"/>',
    pokal: '<path d="M8 4h8v5a4 4 0 0 1-8 0Z"/><path d="M8 6H5a3 3 0 0 0 3 4M16 6h3a3 3 0 0 1-3 4M12 13v4M8.5 20.5h7M10 17h4"/>'
  };
  const TXT = {
    de: {
      'obs.st_act': 'Wer ist wo', 'obs.act_more': '+{n}', 'obs.act_rest': '{place} und davor',
      'place.act': 'Akt {n}', 'place.interlude': 'Zwischenspiel {n}', 'place.cruel': 'Akt {n} (Grausam)', 'place.endgame': 'Endgame',
      'obs.st_odd': 'Kurioses', 'obs.odd_n': '{n}×', 'obs.odd_deaths': '{n} Tode',
      'obs.odd_alttab': 'Aus dem Spiel getabbt', 'obs.odd_area': 'Lieblings-Friedhof', 'obs.odd_afk': 'Längste AFK-Pause',
      'obs.odd_craft': 'Beim Crafting verhauen', 'obs.odd_crash': 'Spiel abgestürzt', 'obs.odd_load': 'Auf Ladebalken gestarrt',
      'obs.odd_streak': 'Längste Todesserie', 'obs.odd_home': 'Im Versteck gehockt', 'obs.odd_door': 'Vor verschlossener Tür',
      'obs.st_crew': 'Crew', 'obs.st_level': 'Level', 'obs.st_deaths': 'Tode', 'obs.st_recent': 'Zuletzt',
      'obs.st_players': 'Spieler', 'obs.st_avg': 'Ø Level', 'obs.st_top': 'Höchstes', 'obs.st_deaths_total': 'Tode',
      'obs.st_last_death': 'Letzter Tod', 'obs.st_last_level': 'Letzter Aufstieg', 'obs.st_none': 'Noch nichts passiert',
      'obs.st_died': 'ist gestorben', 'obs.st_char': 'Charakter', 'obs.st_since': 'Ohne Tod seit',
      'obs.st_dmin': '{n} Min.', 'obs.st_dh': '{n} Std.', 'obs.st_dd': '{n} T.', 'obs.st_reached': 'erreicht Level {level}', 'obs.st_lv': 'Lv',
      'obs.st_now': 'gerade eben', 'obs.st_min': 'vor {n} Min.', 'obs.st_h': 'vor {n} Std.', 'obs.st_d': 'vor {n} T.' },
    en: {
      'obs.st_act': 'Who’s where', 'obs.act_more': '+{n}', 'obs.act_rest': '{place} and before',
      'place.act': 'Act {n}', 'place.interlude': 'Interlude {n}', 'place.cruel': 'Act {n} (Cruel)', 'place.endgame': 'Endgame',
      'obs.st_odd': 'Oddities', 'obs.odd_n': '{n}×', 'obs.odd_deaths': '{n} deaths',
      'obs.odd_alttab': 'Tabbed out of the game', 'obs.odd_area': 'Go-to graveyard', 'obs.odd_afk': 'Longest AFK break',
      'obs.odd_craft': 'Crafts botched', 'obs.odd_crash': 'Game crashed', 'obs.odd_load': 'Stared at loading bars',
      'obs.odd_streak': 'Longest death streak', 'obs.odd_home': 'Loitered in the hideout', 'obs.odd_door': 'Stuck at a locked door',
      'obs.st_crew': 'Crew', 'obs.st_level': 'Level', 'obs.st_deaths': 'Deaths', 'obs.st_recent': 'Latest',
      'obs.st_players': 'Players', 'obs.st_avg': 'Avg level', 'obs.st_top': 'Highest', 'obs.st_deaths_total': 'Deaths',
      'obs.st_last_death': 'Last death', 'obs.st_last_level': 'Last level-up', 'obs.st_none': 'Nothing yet',
      'obs.st_died': 'died', 'obs.st_char': 'Character', 'obs.st_since': 'Deathless for',
      'obs.st_dmin': '{n} min', 'obs.st_dh': '{n} h', 'obs.st_dd': '{n} d', 'obs.st_reached': 'reached level {level}', 'obs.st_lv': 'Lv',
      'obs.st_now': 'just now', 'obs.st_min': '{n} min ago', 'obs.st_h': '{n} h ago', 'obs.st_d': '{n} d ago' }
  };
  const NS = 'http://www.w3.org/2000/svg';

  function crewObs(root, o) {
    o = o || {};
    const show = (o.show && o.show.length ? o.show : ['stats']).filter((b) => ['stats', 'last_death', 'feed', 'deaths', 'levels'].includes(b));
    const sek = Math.min(60, Math.max(4, +o.sek || 10));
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
      const s = document.createElementNS(NS, 'svg'); s.setAttribute('class', 'i'); s.setAttribute('viewBox', '0 0 24 24');
      s.setAttribute('fill', 'none'); s.setAttribute('stroke', 'currentColor'); s.setAttribute('stroke-width', '1.75');
      s.setAttribute('stroke-linecap', 'round'); s.setAttribute('stroke-linejoin', 'round'); s.innerHTML = ICONS[name] || '';
      return s;
    };
    const initials = (n) => (n || '?').replace(/[^\p{L}\p{N}]/gu, '').slice(0, 2).toUpperCase() || '?';
    const av = (p) => {
      const a = el('span', 'oav');
      if (p && p.avatar) { const i = el('img'); i.alt = ''; i.src = p.avatar; a.append(i); } else a.textContent = initials(p && p.name);
      return a;
    };
    let now = Date.now() / 1000;
    const ago = (at) => {
      const s = Math.max(0, now - at);
      if (s < 60) return t('obs.st_now');
      if (s < 3600) return t('obs.st_min', { n: Math.floor(s / 60) });
      if (s < 86400) return t('obs.st_h', { n: Math.floor(s / 3600) });
      return t('obs.st_d', { n: Math.floor(s / 86400) });
    };
    const since = (at) => { // Dauer ohne „vor“
      const s = Math.max(0, now - at);
      return s < 3600 ? t('obs.st_dmin', { n: Math.floor(s / 60) }) : s < 86400 ? t('obs.st_dh', { n: Math.floor(s / 3600) }) : t('obs.st_dd', { n: Math.floor(s / 86400) });
    };
    const setP = (e, k, v) => e.style.setProperty(k, v);
    const stag = (pg) => { [...pg.children].forEach((c, i) => setP(c, '--i', i)); return pg; };

    // ---- Bausteine, die mehrfach vorkommen ----
    function rows(list, kind) {
      const box = el('div', 'orws' + (kind === 'deaths' ? ' tode' : ''));
      const max = Math.max(1, ...list.map((p) => (kind === 'deaths' ? p.deaths : p.level) || 0));
      list.forEach((p, i) => {
        const v = (kind === 'deaths' ? p.deaths : p.level) || 0;
        const r = el('div', 'orw' + (i === 0 && v ? ' first' : ''));
        setP(r, '--p', Math.round((kind === 'deaths' ? v / max : v / 100) * 100) + '%');
        const n = el('span', 'on'); n.append(el('b', '', p.name), el('small', '', [p.character, p.class].filter(Boolean).join(' · ')));
        const val = el('span', 'ov');
        if (kind !== 'deaths') val.append(el('small', '', t('obs.st_lv')));
        val.append(String(v));
        r.append(el('span', 'rk', String(i + 1)), av(p), n, val);
        box.append(r);
      });
      return box;
    }
    function event(f, kind, isNew) {
      const e = el('div', 'oev' + (kind === 'death' ? ' tod' : '') + (isNew ? ' new' : ''));
      const mk = el('span', 'mk'); mk.append(icon(kind === 'death' ? 'tod' : 'level'));
      const b = el('div', 'eb');
      const h = el('div', 'eh'); h.append(el('span', '', t(kind === 'death' ? 'obs.st_last_death' : 'obs.st_last_level')), el('em', '', ago(f.at)));
      const m = el('div', 'em', f.name); if (f.character) m.append(el('small', '', f.character));
      const s = el('div', 'es', kind === 'death' ? (f.area || '') : t('obs.st_reached', { level: f.level }));
      b.append(h, m, s); e.append(mk, b);
      return e;
    }
    const tile = (cls, ic, label, val, sub) => { const x = el('div', 'ot ' + cls); const s = el('span'); s.append(icon(ic), label); const b = el('b', '', String(val)); if (sub) b.append(el('small', '', sub)); x.append(s, b); return x; };
    // Eine große Zahl für einen Spieler (Bausteine „Tode“ und „Level“ bei „Nur ich“).
    function figure(p, kind) {
      const e = el('div', 'oz' + (kind === 'deaths' ? ' tod' : ''));
      const mk = el('span', 'mk'); mk.append(icon(kind === 'deaths' ? 'tod' : 'level'));
      const n = el('span', 'on'); n.append(el('b', '', t(kind === 'deaths' ? 'obs.st_deaths' : 'obs.st_level')), el('small', '', p.name));
      // Null Tode sind ein Wert, ein fehlendes Level ist keiner: „–“ statt 0 (UMSETZUNG §35).
      const v = kind === 'deaths' ? p.deaths || 0 : p.level || '–';
      e.append(mk, n, el('b', 'zahl' + (v === '–' ? ' keine' : ''), String(v)));
      return e;
    }
    const lastOf = (d, kind) => { for (let i = d.feed.length - 1; i >= 0; i--) if (d.feed[i].kind === kind) return d.feed[i]; return null; };
    const byLevel = (d) => [...d.players].filter((p) => p.level).sort((a, b) => b.level - a.level || a.name.localeCompare(b.name));
    const byDeaths = (d) => [...d.players].sort((a, b) => b.deaths - a.deaths || a.name.localeCompare(b.name));

    // Kurioses: data.odd = [{ k, v, name, area }], je Art der Spieler, der vorn liegt (area: ein Ort, zählt für die ganze Crew).
    // Je Durchlauf bis zu drei, beim nächsten die folgenden. Was der Server nicht schickt, fehlt einfach.
    // Zeichen (je Art dasselbe wie im Dashboard), ab welchem Wert es lustig ist, Art des Werts: n mal, tod, zeit in Sekunden
    const ODD = { alttab: ['fenster', 10, 'n'], area: ['tod', 3, 'tod'], afk: ['afk', 600, 'zeit'], craft: ['hammer', 5, 'n'], crash: ['absturz', 1, 'n'],
      load: ['zeit', 300, 'zeit'], streak: ['tod', 3, 'tod'], home: ['haus', 3600, 'zeit'], door: ['schluessel', 3, 'n'] };
    const ODD_MAX = 3;
    let runde = -1;
    const oddOf = (d) => Object.keys(ODD).map((k) => (d.odd || []).find((x) => x.k === k && x.v >= ODD[k][1])).filter(Boolean);
    const oddText = (v, art) => (art !== 'zeit' ? t(art === 'tod' ? 'obs.odd_deaths' : 'obs.odd_n', { n: v.toLocaleString(o.lang || 'en') })
      : v < 3600 ? t('obs.st_dmin', { n: Math.floor(v / 60) }) : t('obs.st_dh', { n: Math.floor(v / 3600) }));
    // Die Zahl groß, die Einheit klein, egal auf welcher Seite sie in einer Sprache steht.
    const figureOf = (text) => { const b = el('b', 'zahl'); for (const s of text.split(/(\d[\d.,\u00a0\u202f]*)/)) if (s.trim()) b.append(/^\d/.test(s) ? s : el('small', /\p{L}/u.test(s) ? '' : 'mal', s.trim())); return b; };
    function oddity(x, d) {
      const [ico, , art] = ODD[x.k], e = el('div', 'okr' + (art === 'tod' ? ' tod' : '')), n = el('span', 'on');
      const p = x.area || d.only_me ? null : d.players.find((y) => y.name === x.name);
      if (p) e.append(av(p)); else { const mk = el('span', 'mk'); mk.append(icon(ico)); e.append(mk); }
      if (d.only_me && !x.area) n.append(el('b', '', t('obs.odd_' + x.k)));                  // der eigene Name steht schon im Kopf
      else { const l = el('small'); if (p) l.append(icon(ico)); l.append(t('obs.odd_' + x.k)); n.append(l, el('b', '', x.area || x.name)); }
      e.append(n, figureOf(oddText(x.v, art)));
      return e;
    }

    // Wer ist wo: player.rank_now ist der Ort, an dem jemand zuletzt war, player.rank der weiteste (package gameplay): 1–99 Akt n,
    // 100+n Zwischenspiel n, 200+n Akt n grausam, 1000 Endgame. Je Ort eine Zeile, der weiteste oben, darin nach Level.
    const ACT_ROWS = 4, ACT_FACES = 5;
    const placeOf = (p) => p.rank_now || p.rank || 0;
    const placeName = (r) => (r >= 1000 ? t('place.endgame') : r > 200 ? t('place.cruel', { n: r - 200 }) : r > 100 ? t('place.interlude', { n: r - 100 }) : r ? t('place.act', { n: r }) : '');
    // Wie weit der Balken reicht: sechs Akte und das Endgame sind sieben gleiche Schritte. Alte Daten kennen vier Akte und danach
    // Zwischenspiele oder grausame Akte: Die liegen dort, wo heute Akt 5 und 6 sind.
    const placeShare = (r) => (r >= 1000 ? 100 : Math.min(93, Math.round((r > 200 ? 4 + (r - 200) : r > 100 ? 4 + (r - 100) : r) / 7 * 100)));
    const placesOf = (d) => {
      const by = new Map();
      for (const p of d.players) if (placeOf(p)) by.set(placeOf(p), [...(by.get(placeOf(p)) || []), p]);
      return [...by].sort((a, b) => b[0] - a[0]).map(([r, l]) => [r, l.sort((a, b) => (b.level || 0) - (a.level || 0) || a.name.localeCompare(b.name))]);
    };
    // Die Namen gehen vor. Passen sie nicht neben die Gesichter, stehen sie bei zwei oder drei Zeilen darunter (.viel, volle Breite);
    // bei vier Zeilen ist dafür kein Platz, dann werden es weniger Gesichter. Maße: obs.css, .owos.
    const NAMES_W = 316, FACE = { 1: 44, 2: 34, 3: 34, 4: 28 }, NAME_LINES = { 1: 9, 2: 1.8, 3: 1, 4: 1 }, pen = document.createElement('canvas').getContext('2d');
    const wide = (s) => { if (!pen) return s.length * 7; pen.font = '400 13.2px Inter, "Segoe UI", sans-serif'; return pen.measureText(s).width; };
    function placeRow([r, list, rest], rowsN) {
      const e = el('div', 'owo'), faces = el('span', 'ofs'), n = el('span', 'on');
      setP(e, '--p', placeShare(r) + '%');
      const need = wide(list.map((p) => p.name).join(', '));
      const fits = (k) => need <= (NAMES_W - FACE[rowsN] * (1 + (Math.min(k, list.length) - 1) * .88) - (list.length > k ? 6 + wide('+' + (list.length - k)) : 0)) * NAME_LINES[rowsN];
      let k = ACT_FACES;
      if (rowsN === 4) while (k > 2 && !fits(k)) k--;
      else if (rowsN > 1 && !fits(k)) e.classList.add('viel');
      list.slice(0, k).forEach((p) => faces.append(av(p)));
      if (list.length > k) faces.append(el('i', '', t('obs.act_more', { n: list.length - k })));
      n.append(el('b', '', rest ? t('obs.act_rest', { place: placeName(r) }) : placeName(r)), el('small', '', list.map((p) => p.name).join(', ')));
      e.append(n, faces);
      return e;
    }

    // ---- Seiten der rotierenden Stats-Karte. Seiten ohne Inhalt werden übersprungen. ----
    const PAGES = {
      crew: { icon: 'crew', title: 'obs.st_crew', has: () => true, build(d) {
        const lv = d.players.filter((p) => p.level), top = byLevel(d)[0];
        const avg = lv.length ? Math.round(lv.reduce((a, p) => a + p.level, 0) / lv.length) : 0;
        const tot = d.players.reduce((a, p) => a + (p.deaths || 0), 0);
        const g = el('div', 'otl');
        g.append(tile('', 'crew', t('obs.st_players'), d.players.length), tile('', 'level', t('obs.st_avg'), avg || '–'),
          tile('big', 'pokal', t('obs.st_top'), top ? top.level : '–', top ? top.name : ''), tile('red', 'tod', t('obs.st_deaths_total'), tot));
        return g;
      } },
      ich: { icon: 'pokal', title: 'obs.st_char', has: (d) => d.players.length > 0, build(d) {
        const p = d.players[0], de = lastOf(d, 'death');
        const box = el('div', 'oich' + (de ? '' : ' eins'));
        const top = el('div', 'okopf'), n = el('span', 'on'), lv = el('b', 'zahl');
        n.append(el('b', '', p.character || p.name), el('small', '', [placeName(placeOf(p)), p.class].filter(Boolean).join(' · ')));
        if (p.level) lv.append(el('small', '', t('obs.st_lv')), String(p.level));
        top.append(av(p), n, lv); setP(top, '--p', (p.level || 0) + '%');
        box.append(top, tile('red', 'tod', t('obs.st_deaths'), p.deaths || 0));
        if (de) box.append(tile('', 'zeit', t('obs.st_since'), since(de.at))); // ohne Todeseintrag ist die Dauer unbekannt
        return box;
      } },
      // Nur solange jemand in der Kampagne unterwegs ist: Sind alle im Endgame, gibt es nichts zu vergleichen.
      act: { icon: 'akt', title: 'obs.st_act', has: (d) => d.players.some((p) => placeOf(p) && placeOf(p) < 1000), build(d) {
        const all = placesOf(d), n = Math.min(ACT_ROWS, all.length), box = el('div', 'owos n' + n), show = all.slice(0, n);
        if (all.length > n) show[n - 1] = [all[n - 1][0], all.slice(n - 1).flatMap(([, l]) => l), true]; // niemand fällt still weg
        show.forEach((x) => box.append(placeRow(x, n)));
        return box;
      } },
      odd: { icon: 'panne', title: 'obs.st_odd', has: (d) => oddOf(d).length > 0, build(d) {
        const all = oddOf(d), n = Math.min(ODD_MAX, all.length), box = el('div', 'okrs n' + n);
        for (let i = 0; i < n; i++) box.append(oddity(all[(Math.max(0, runde) * n + i) % all.length], d));
        return box;
      } },
      // Nur solange der Server noch keine Kuriositäten schickt: dann bleibt Bild 2 die Level-Liste.
      level: { icon: 'level', title: 'obs.st_level', has: (d) => !oddOf(d).length && byLevel(d).length > 0, build: (d) => rows(byLevel(d).slice(0, 5), 'levels') },
      deaths: { icon: 'tod', title: 'obs.st_deaths', has: (d) => d.players.some((p) => p.deaths), build: (d) => rows(byDeaths(d).slice(0, 5), 'deaths') },
      recent: { icon: 'zeit', title: 'obs.st_recent', has: (d) => d.feed.length > 0, build(d, fresh) {
        const box = el('div', 'oevs');
        const de = lastOf(d, 'death'), lv = lastOf(d, 'level');
        if (de) box.append(event(de, 'death', fresh && fresh.kind === 'death'));
        if (lv) box.append(event(lv, 'level', fresh && fresh.kind === 'level'));
        return box;
      } }
    };
    const ORDER = ['crew', 'odd', 'level', 'act', 'deaths', 'recent'], ICH = ['ich', 'odd', 'recent'];

    // ---- Gerüst ----
    root.replaceChildren();
    const parts = {};
    for (const b of show) {
      let node;
      if (b === 'stats') {
        node = el('section', 'op stats');
        const seg = el('div', 'oseg'), head = el('header', 'oph'), view = el('div', 'opv');
        head.append(el('i', 'tick'), el('b'), el('span', 'pt'));
        node.append(seg, head, view);
        setP(node, '--sek', sek + 's');
      } else if (b === 'last_death') node = el('section', 'op solo');
      else if (b === 'feed') node = el('section', 'ofeed');
      else { node = el('section', 'op'); const h = el('header', 'oph'); h.append(el('i', 'tick'), el('b'), el('span', 'pt')); node.append(h, el('div')); }
      parts[b] = node; root.append(node);
    }
    const stat = el('p', 'ostat'); stat.setAttribute('role', 'status'); root.append(stat);

    // ---- Rotation ----
    let pages = [], idx = 0, timer = 0, cur = null, sig = '', data = null, lastSeen = 0, crewName = '';
    function setTitle(key, swap) {
      const pt = parts.stats.querySelector('.pt');
      pt.replaceChildren(icon(PAGES[key].icon), t(PAGES[key].title));
      if (swap) { pt.classList.remove('swap'); void pt.offsetWidth; pt.classList.add('swap'); }
    }
    function segs() {
      const seg = parts.stats.querySelector('.oseg');
      seg.replaceChildren(...pages.map((k, i) => { const s = el('i', i < idx ? 'done' : ''); s.append(el('b')); return s; }));
      const on = seg.children[idx];
      if (on) { void on.offsetWidth; on.classList.add('on'); }
    }
    function show_(i, fresh, animate) {
      if (!pages.length) return;
      idx = ((i % pages.length) + pages.length) % pages.length;
      const key = pages[idx], view = parts.stats.querySelector('.opv');
      if (key === 'odd') runde++;                                                             // bei jedem Durchlauf die nächsten drei
      const pg = el('div', 'pg' + (animate ? ' in' : '')); pg.dataset.k = key;
      pg.append(PAGES[key].build(data, fresh)); stag(pg);
      if (cur && animate) {
        const old = cur; old.classList.remove('in'); old.classList.add('out');
        const drop = () => old.remove(); old.addEventListener('animationend', drop, { once: true }); setTimeout(drop, 400);
      } else if (cur) cur.remove();
      view.append(pg); cur = pg;
      if (animate) setTimeout(() => pg.classList.remove('in'), 900);                       // stilles Auffrischen danach ohne Animation
      sig = JSON.stringify([key, data.players, data.odd, data.feed.slice(-2), Math.floor(now / 60)]);
      setTitle(key, animate); segs();
      clearTimeout(timer); timer = setTimeout(() => show_(idx + 1, null, true), sek * 1000);
    }

    function update(d) {
      if (!d || !d.players || !d.feed) return;
      d = Object.assign({}, d, { feed: d.feed.filter((f) => f.kind === 'death' || f.kind === 'level') }); // Akt, Map, Crash zeigt OBS nicht
      data = d; now = d.now || Date.now() / 1000;
      const newest = d.feed.length ? d.feed[d.feed.length - 1] : null;
      const me = d.only_me ? d.players[0] || { name: '' } : null, head = me ? me.name : d.crew || '';
      const fresh = newest && lastSeen && newest.at > lastSeen ? newest : null;

      if (parts.stats) {
        if (head !== crewName) { crewName = head; parts.stats.querySelector('.oph b').textContent = crewName; }
        const next = (me ? ICH : ORDER).filter((k) => PAGES[k].has(d));
        const key = cur && cur.dataset.k;
        if (next.join() !== pages.join()) { pages = next; idx = Math.max(0, pages.indexOf(key)); }
        if (fresh && pages.includes('recent')) show_(pages.indexOf('recent'), fresh, true);     // Neues springt nach „Zuletzt“
        else if (!cur) show_(0, null, true);
        else if (!pages.includes(key)) show_(idx, null, true);
        else {                                                                                   // gleiche Seite: still auffrischen
          const s = JSON.stringify([key, d.players, d.odd, d.feed.slice(-2), Math.floor(now / 60)]);
          if (s !== sig) { cur.replaceChildren(PAGES[key].build(d)); }
          sig = s;
        }
      }
      if (parts.last_death) {
        const de = lastOf(d, 'death');
        parts.last_death.hidden = !de;
        if (de) parts.last_death.replaceChildren(event(de, 'death', fresh && fresh.kind === 'death'));
      }
      if (parts.feed) {
        const box = parts.feed; box.replaceChildren();
        for (const f of d.feed.slice(-5).reverse()) {
          const death = f.kind === 'death';
          const r = el('div', 'ofr' + (death ? ' tod' : '') + (lastSeen && f.at > lastSeen ? ' new' : ''));
          const mk = el('span', 'mk'); mk.append(icon(death ? 'tod' : 'level'));
          const p = el('p'); p.append(el('b', '', f.name), el('span', '', death ? t('obs.st_died') : t('obs.st_reached', { level: f.level })));
          const sub = [f.character, death ? f.area : f.class].filter(Boolean).join(' · ');
          r.append(mk, p); if (sub) r.append(el('small', '', sub)); else r.classList.add('eins');
          r.append(el('time', '', ago(f.at)));
          box.append(r);
        }
      }
      for (const b of ['deaths', 'levels']) {
        if (!parts[b]) continue;
        if (me) { // „Nur ich“: eine große Zahl ohne Kopf statt einer Rangliste mit einer Zeile
          parts[b].classList.add('solo'); parts[b].replaceChildren(figure(me, b)); continue;
        }
        const h = parts[b].querySelector('.oph');
        h.querySelector('b').textContent = head;
        h.querySelector('.pt').replaceChildren(icon(b === 'deaths' ? 'tod' : 'level'), t(b === 'deaths' ? 'obs.st_deaths' : 'obs.st_level'));
        const list = b === 'deaths' ? byDeaths(d) : byLevel(d);
        parts[b].lastChild.replaceWith(rows(list.slice(0, 8), b));
      }
      lastSeen = Math.max(lastSeen, newest ? newest.at : 0) || -1;
    }
    return { update, status: (s) => { stat.textContent = s || ''; } };
  }
  window.crewObs = crewObs;
})();
