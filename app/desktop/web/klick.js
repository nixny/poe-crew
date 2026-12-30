// The app's own sounds and pulses for what the player does: a press, a switch, another page, a slider's step, done,
// gone wrong (nixny, 23.12.: well balanced click sounds that satisfy, for the whole app, "das man feedback bekommt
// haptisch sowie mit ohren und augen"). The eyes' part is the design's (crew.css); this file is ears and hands.
//
// Nothing is played from a file. The sounds are made here from the two things the welcome animation is made of
// (welcome.js): struck wood and a plucked string, so the app sounds like one thing. Plain and dry: a press is 40 ms
// of wood, the main button fuller and lower, a choice softer, another page a breath of air after the
// wood, what ends or goes back a low dull knock, done the tune's root and fifth plucked, gone
// wrong two low knocks, a big success (signed in, the network set up, all ready) a knock and the tune's root, fifth
// and octave one after the other (the design's big check mark keeps time with it, highest note at 240 ms). A
// switch is a drop: a clear tone that jumps up (on) or falls (off).
// All of it was chosen by ear by the user on a listening page (23.12.): the switch from four ("eher tropfen"), the
// big success from five ("A ist am besten"), and of two second sets on offer neither stayed ("Nur Holz"): plucked
// notes wandering along the scale with an echo sounded "als würde man betrunken sein", a set of drops was not
// wanted either. So there is one sound and no choice.
// Rules:
//   - below the overlay's cards, but heard beside them: about three times the first level (nixny, 25.12.: "ui
//     sounds dürfen lauter sein. gehen unter"). The volume of everything turns them down like all else, and
//     besides they have one of their own (nixny, 30.12.; before they followed the first so little that turning it
//     down seemed to do nothing);
//   - never the same twice: a press varies in pitch or note, so a row of clicks does not rattle;
//   - at most one of a kind in 40 ms, and nothing while the page is hidden;
//   - the sound engine sleeps five seconds after the last sound (no audio thread running in the background).
// The pulse goes to the Mac's trackpad through the app window (mac_darwin.go) for what a press does not already
// give: a switch that changed, a slider's steps, a result. A press itself is felt on the trackpad anyway.
//
// window.crewKlick: play(kind), pulse(kind) and set({ sound, haptic, volume, own }). The pages only say which
// settings apply and what turned out well or badly; presses, switches and sliders are heard here by themselves.
'use strict';
(function () {
  const cfg = { sound: true, haptic: true, volume: 0.8, own: 0.7 }; // own: the click sounds' volume, on top of the one of everything
  let ctx = null, out = null, noise = null, idle = 0;
  const last = {};
  let pressedAt = -1e9; // the last press of anything, for the page change that follows it

  function boot() {
    if (ctx) return ctx;
    const AC = window.AudioContext || window.webkitAudioContext;
    if (!AC) return null;
    try { ctx = new AC({ latencyHint: 'interactive' }); } catch (e) { try { ctx = new AC(); } catch (e2) { return null; } }
    out = ctx.createGain();
    const soft = ctx.createBiquadFilter(); // nothing sharp: the top is taken off
    soft.type = 'lowpass';
    soft.frequency.value = 6500;
    out.connect(soft);
    soft.connect(ctx.destination);
    const n = Math.floor(ctx.sampleRate * 0.5); // long enough for the breath of air under a page change
    noise = ctx.createBuffer(1, n, ctx.sampleRate);
    const x = noise.getChannelData(0);
    for (let i = 0; i < n; i++) x[i] = Math.random() * 2 - 1;
    return ctx;
  }

  const tone = (t, f0, f1, glide, len, g) => {
    const o = ctx.createOscillator(), a = ctx.createGain();
    o.type = 'sine';
    o.frequency.setValueAtTime(f0, t);
    if (f1 !== f0) o.frequency.exponentialRampToValueAtTime(f1, t + glide);
    a.gain.setValueAtTime(0.0001, t);
    a.gain.exponentialRampToValueAtTime(g, t + 0.003);
    a.gain.exponentialRampToValueAtTime(0.0001, t + len);
    o.connect(a);
    a.connect(out);
    o.start(t);
    o.stop(t + len + 0.05);
  };
  const touch = (t, f, g, ms) => { // a few milliseconds of noise around f: the stick or the finger touching
    const s = ctx.createBufferSource(), band = ctx.createBiquadFilter(), b = ctx.createGain();
    s.buffer = noise;
    band.type = 'bandpass';
    band.frequency.value = Math.min(f, 5000);
    band.Q.value = 1.4;
    b.gain.setValueAtTime(g, t);
    b.gain.exponentialRampToValueAtTime(0.0001, t + ms / 1000);
    s.connect(band);
    band.connect(b);
    b.connect(out);
    s.start(t);
    s.stop(t + 0.03);
  };
  // wood: a struck piece of wood. A sine that starts a little high and settles at f with a fast decay, and the touch.
  const wood = (t, f, len, g) => { tone(t, f * 1.5, f, 0.012, len, g); touch(t, f * 2.4, g * 0.45, 9); };
  // air: a breath of noise that swells and passes while its colour rises: the wave running across the page.
  const air = (t, f0, f1, q, att, len, g) => {
    const s = ctx.createBufferSource(), band = ctx.createBiquadFilter(), b = ctx.createGain();
    s.buffer = noise;
    band.type = 'bandpass';
    band.Q.value = q;
    band.frequency.setValueAtTime(f0, t);
    band.frequency.exponentialRampToValueAtTime(f1, t + len);
    b.gain.setValueAtTime(0.0001, t);
    b.gain.linearRampToValueAtTime(g, t + att);
    b.gain.exponentialRampToValueAtTime(0.0001, t + len);
    s.connect(band);
    band.connect(b);
    b.connect(out);
    s.start(t);
    s.stop(t + len + 0.02);
  };
  // drop: a clear tone that jumps from f0 to f1 within "jump" seconds and dies away: a drop falling into water.
  const drop = (t, f0, f1, jump, len, g) => tone(t, f0, f1, jump, len, g);
  // string: a string sounding, the tune's voice: the note and its overtones, which die sooner. Dry.
  const string = (t, f, len, g) => { for (const [m, w] of [[1, 1], [2, 0.42], [3, 0.18], [4, 0.07]]) tone(t, f * m, f * m, 0, len / Math.pow(m, 0.8), g * w); };
  // pluck: the string and the finger that plucks it.
  const pluck = (t, f, len, g) => { string(t, f, len, g); touch(t, f * 3, g * 0.25, 5); };

  const vary = (f) => f * (1 + (Math.random() - 0.5) * 0.05);
  // A4, E5 and A5: the welcome tune's root, fifth and octave.
  const A4 = 440, CIS5 = 554.37, E5 = 659.26, A5 = 880;
  // blow: a hammer on the anvil. steel: a bar ringing, its overtones are not a string's. bell: steel in tune, beside it a second
  // tone hardly off, so it hovers.
  const blow = (t, g) => { tone(t, 190, 70, 0.05, 0.18, 0.3 * g); touch(t, 3600, 0.24 * g, 20); };
  const steel = (t, f, len, g) => { for (const [m, w] of [[1, 1], [2.76, 0.4], [5.4, 0.2]]) tone(t, f * m, f * m, 0, len / Math.pow(m, 0.7), g * w); };
  const bell = (t, f, len, g) => { for (const [m, w] of [[1, 0.6], [1.003, 0.4], [2, 0.34], [3, 0.16], [4, 0.07]]) tone(t, f * m, f * m, 0, len / Math.pow(m, 0.6), g * w); };
  // whole: the last goal is on the item: two short blows, the great one, and the sparks fly up. Chosen by ear from three ("1. drei
  // schläge", nixny, 30.12.; the plucked tune that came first after the blow did not please).
  const whole = (t) => {
    [[0, A4, 0.7], [0.16, E5, 0.85]].forEach(([dt, f, g]) => { blow(t + dt, g); steel(t + dt, f, 0.5, 0.12 * g); });
    const k = t + 0.36;
    tone(k, 165, 55, 0.07, 0.42, 0.3);
    air(k, 3600, 2200, 1.1, 0.001, 0.03, 0.22);
    [[220, 0.055], [A4, 0.07], [CIS5, 0.047], [E5, 0.055], [A5, 0.07]].forEach(([f, g]) => bell(k, f, 1.7, g));
    [1760, 2217.46, 2637.02, 3520, 4434.92].forEach((f, i) => tone(k + 0.09 + i * 0.05, f, f, 0, 0.28, 0.045 * (1 - i * 0.12)));
  };
  // The kinds, balanced against each other (measured: see the commits).
  const KINDS = {
    tap: (t) => wood(t, vary(1250), 0.04, 0.26),
    main: (t) => { wood(t, vary(820), 0.06, 0.3); wood(t, 1640, 0.03, 0.09); },
    nav: (t) => wood(t, vary(980), 0.035, 0.19),
    // wave: another page. The press itself is the wood (nav); this is what follows it when the page really turns:
    // a breath of air that rises and passes in the time the wave takes to cross the page (welle.js: 300 ms). Played
    // by the pages, softer than the press (nixny, 23.12.: a navigation sound "der mit dem wellen design
    // übereinstimmt und den klicksounds die wir haben"; of three he chose the air alone after the normal press,
    // without the glow of two tones that followed it in the first version).
    wave: (t) => air(t, vary(520), 2600, 1.4, 0.09, 0.3, 0.45),
    // back: what ends, undoes or leaves something (cancel, back, close, stop, disconnect): one low, dull knock, softer
    // than a press and without the stick's touch. A press that goes on and one that goes back are told apart by ear
    // (nixny, 23.12.: "ein abbruch button sound"; chosen by ear from three: "c dumpf"). Exactly as it was heard on
    // the listening page.
    back: (t) => tone(t, 780, 520, 0.012, 0.06, 0.22),
    on: (t) => drop(t, 700, 1500, 0.04, 0.12, 0.22),
    off: (t) => drop(t, 1500, 650, 0.05, 0.13, 0.22),
    step: (t) => wood(t, vary(1900), 0.014, 0.1),
    ok: (t) => { pluck(t, A4, 0.4, 0.12); pluck(t + 0.085, E5, 0.5, 0.13); },
    bad: (t) => { wood(t, 360, 0.08, 0.3); wood(t + 0.11, 300, 0.1, 0.3); },
    // Exactly as it was chosen on the listening page: the knock and the strings clean, without the touch.
    done: (t) => { tone(t, 1230, 820, 0.012, 0.06, 0.26); [[A4, 0.03], [E5, 0.13], [A5, 0.24]].forEach(([f, dt]) => string(t + dt, f, 0.5, 0.13)); },
    // hit: a goal that has come onto the item in crafting (nixny, 30.12.: "einzigartig und belohnend, besonders satisfying"). A
    // hammer on the anvil: the blow, the steel ringing after it, three sparks. Each hit of an item stands a step higher
    // on the tune's scale than the one before, x is how far it is (0 to 1); with the last goal it is whole.
    hit: (t, x) => {
      if (x === undefined || x === 1) return whole(t);
      const f = [A4, 493.88, CIS5, E5, 739.99, A5][Math.round(x * 5)];
      blow(t, 1);
      steel(t, f, 1.3, 0.15);
      [2, 3, 4].forEach((m, i) => tone(t + 0.07 + i * 0.045, f * m, f * m, 0, 0.6 - i * 0.08, 0.08 - i * 0.017));
    },
  };

  function play(kind, x) {
    const k = KINDS[kind];
    if (!k || !cfg.sound || !(cfg.volume * cfg.own > 0) || document.hidden) return;
    const now = performance.now();
    if (last[kind] !== undefined && now - last[kind] < (kind === 'done' ? 2500 : 40)) return; // two things that succeed at once are one success
    // The big success has said it: the message that follows it at once ("saved") does not sing over it (found by
    // the Mac session: 8 ms apart after the crew's network was set up).
    if (kind === 'ok' && last.done !== undefined && now - last.done < 1200) return;
    // A page that turns sounds only when the player turned it a moment ago: not when the window is opened again or
    // the page changes by itself. And once, however often the page is drawn anew for it.
    if (kind === 'wave' && (now - pressedAt > 1000 || (last.wave !== undefined && now - last.wave < 300))) return;
    last[kind] = now;
    const c = boot();
    if (!c) return;
    // As steep as the cards. 1.05 where both sliders stand at first (80 and 70 %), about two and a half times the level the
    // sounds were first balanced at (0.41). Measured at 1.2: the loudest kind, the main button, peaks at 0.44 of full scale,
    // a big success with a press and a page change on top at 0.58; with both at 100 % that is 0.69 and 0.91.
    out.gain.value = 1.875 * Math.min(cfg.volume, 1) * Math.min(cfg.own, 1);
    const go = () => { try { k(c.currentTime + 0.004, x); } catch (e) { /* a sound is never worth an error */ } };
    if (c.state === 'suspended' && c.resume) c.resume().then(go, () => {}); else go();
    clearTimeout(idle);
    idle = setTimeout(() => { try { if (c.state !== 'closed' && c.suspend) c.suspend().catch(() => {}); } catch (e) { /* stays awake */ } }, 5000);
  }

  let pulsed = 0;
  function pulse(kind) {
    if (!cfg.haptic) return;
    const now = performance.now();
    if (now - pulsed < 60) return;
    pulsed = now;
    try {
      const h = window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.crew;
      if (h) h.postMessage({ haptic: kind }); // the app window on the Mac; elsewhere there is nothing to pulse
    } catch (e) { /* no bridge */ }
  }

  // Building the sound engine holds the page still for a moment (measured by the design in Chrome: about 160 ms),
  // and that must not be the first click. So it is built shortly after the page has settled, and put to sleep at
  // once. (From the design, 23.12.)
  // Put to sleep whatever state it reports: in the Mac's app window a new engine says "suspended" and runs 52 ms
  // later by itself. Asked only when "running", it was never put to sleep, ran until the first sound, and the Mac
  // did not go to sleep as long as a window was open (found by the Mac session with pmset, 23.12.). It is asked
  // once more half a second later, for an engine that starts in spite of the first time; not once a sound has
  // been played, from then on it sleeps five seconds after the last one.
  setTimeout(() => {
    if (ctx || !cfg.sound || document.hidden) return;
    const c = boot();
    if (!c || !c.suspend) return;
    const sleep = () => { if (!idle && c.state !== 'closed') { try { c.suspend().catch(() => {}); } catch (e) { /* stays awake */ } } };
    sleep();
    setTimeout(sleep, 500);
  }, 1500);

  // What is pressed says which sound: the page's one main button, what changes the page or a choice, everything
  // else. Links, roles and the dashboard's table rows count as well: its tabs, menu and rows are links, divs and
  // rows (found by the Mac session and the design, they were silent).
  const PRESSED = 'button, a[href], summary, .choice, [role=button], [role=menuitem], [role=tab], tr.er';
  // What ends, undoes or leaves: every closing cross, the assistant's "back" and its ways out, and whatever a page
  // marks with data-klick="back" (cancel in a dialog, stopping the overlay, disconnecting, signing out).
  const BACK = '.close, #wback, .wcancel, [data-klick=back]';
  const pressed = (e) => {
    const el = e.target && e.target.closest && e.target.closest(PRESSED);
    if (!el || el.disabled || el.getAttribute('aria-disabled') === 'true') return null;
    if (el.closest('label.tgl, label.charrow')) return null; // a switch speaks when it has changed
    if (el.matches(BACK)) return 'back';
    return el.matches('.btn.pri') ? 'main'
      : el.closest('nav, .anav, .secnav, .memenu, .chips, .brand, .seg, .corner, .gpath, .ktab, .etab, [role=menu], [role=tablist]') ? 'nav' : 'tap';
  };
  // The eyes' part (crew.css §53) needs one hook: what is pressed carries .druck for 90 ms. :active shows a held
  // button by itself, but a tap on the trackpad, Enter and Space are over before a frame is drawn. A tab or a filter
  // draws the page again at once and its button is gone: the same button in the new page carries on. A finger shows
  // it with the click, not with the touch: a touch may only be the start of scrolling. (From the design, 23.12.)
  const PRESS = PRESSED + ', label.tgl, label.charrow';
  const show = (e) => {
    let el = e.target && e.target.closest && e.target.closest(PRESS);
    if (!el || el.disabled || el.getAttribute('aria-disabled') === 'true') return;
    const end = performance.now() + 90, name = el.textContent, r = el.getBoundingClientRect();
    el.classList.add('druck');
    const step = () => {
      if (performance.now() >= end) { el.classList.remove('druck'); return; }
      if (el.isConnected && !el.classList.contains('druck')) return; // a switch that has changed is done
      if (!el.isConnected) {
        const at = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2), next = at && at.closest(PRESS);
        if (!next || next.textContent !== name) return;
        el = next;
        el.classList.add('druck');
      }
      requestAnimationFrame(step);
    };
    requestAnimationFrame(step);
  };
  document.addEventListener('pointerdown', (e) => { if (!e.button) { pressedAt = performance.now(); play(pressed(e)); if (e.pointerType !== 'touch') show(e); } }, true);
  // Enter or Space on a button is a click without a pointer: it sounds the same.
  document.addEventListener('click', (e) => {
    if (!e.isTrusted) return;
    pressedAt = performance.now();
    if (e.detail === 0) play(pressed(e));
    if (e.detail === 0 || e.pointerType === 'touch') show(e);
  }, true);
  document.addEventListener('change', (e) => {
    const t = e.target;
    if (!t || t.type !== 'checkbox') return;
    const l = t.closest('.druck');
    if (l) l.classList.remove('druck'); // switched: the knob glides all the way now
    play(t.checked ? 'on' : 'off');
    pulse('level');
  }, true);
  // A slider ticks at every twentieth of its way and pulses at every tenth, like a wheel with notches.
  document.addEventListener('input', (e) => {
    const t = e.target;
    if (!t || t.type !== 'range') return;
    const n = Math.round((t.value - t.min) / ((t.max - t.min) || 100) * 20);
    if (t.klickAt === n) return;
    t.klickAt = n;
    play('step');
    if (n % 2 === 0) pulse('align');
  }, true);

  window.crewKlick = {
    play(kind, x) { play(kind, x); if (kind === 'ok' || kind === 'done' || kind === 'hit') pulse('level'); else if (kind === 'bad') pulse('generic'); },
    pulse,
    set(o) { for (const k of ['sound', 'haptic', 'volume', 'own']) if (o && o[k] !== undefined) cfg[k] = o[k]; },
    kinds: Object.keys(KINDS),
  };
})();
