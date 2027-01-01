// What the app's page has to do, one function each (page.js runs them). A name says what went wrong before.
'use strict';
const vm = require('vm');
module.exports = ({ app, run, wait, until, look, said, T, button, press, poll, asked, eq, ok, me, at, wiz, doc, ahead, file, ctx, tool }) => {
  const byId = (id) => doc.getElementById(id);
  const next = () => byId('wnext').click();
  const why = () => byId('wwhy').textContent;
  // answerTailnet presses "yes" in the question before an access code is taken.
  const answerTailnet = async () => {
    await until(() => button(T('tailnet.consent_ok')), 'the Tailscale question');
    const b = button(T('tailnet.consent_ok'));
    b.disabled = false;
    b.click();
    await until(() => !b.isConnected, 'the end of the question');
  };
  const srv = { server: 'https://old.example', logged_in: true, me: me('a1', 'Anna') };
  const code = 'POECREWSRV1.abc';
  const takesCode = () => { app.answers['POST /api/server'] = (b) => { app.state = { ...app.state, server: 'http://100.64.0.1:8090', logged_in: false, me: undefined }; return { ok: true, discord: true, for: b }; }; };

  return {
    // ── wizard ──
    'wizard: an access code is used while signed in elsewhere': async () => {
      await at(srv);
      takesCode();
      await wiz({ step: 2, mode: 'server', applied: 'server', server: code });
      const p = next();
      await answerTailnet();
      await p;
      eq(asked('POST', '/api/server').length, 1, 'code taken');
      await until(() => button(T('discord.login')), 'the sign-in at the new server');
    },
    'wizard: an access code is taken once however often one tries': async () => {
      await at(srv);
      takesCode();
      const p = run(`useServer('${code}')`);
      await answerTailnet();
      await p;
      await run('refresh()');
      ok(await run(`useServer('${code}')`), 'refused the second time');
      eq(asked('POST', '/api/server').length, 1, 'codes taken');
      app.state = { ...app.state, server: 'https://old.example' }; // undone meanwhile: it counts again
      await run('refresh()');
      const q = run(`useServer('${code}')`);
      await answerTailnet();
      await q;
      eq(asked('POST', '/api/server').length, 2, 'after going back');
    },
    'overlay keys: a side button of the mouse and the number pad can be chosen, a click stays a click': async () => {
      await at({ platform: 'windows', overlay: true, overlay_look: { keys: { show: 'Shift+F8', glance: 'Ctrl+PageUp' } } }, 'ovt');
      ok(doc.getElementById('key-show') && !doc.getElementById('key-glance'), 'the keys of the tools stand on their own page');
      run("S.ap = 'werk'");
      await run('refresh()');
      ok(doc.getElementById('key-item') && !doc.getElementById('key-show'), 'only the keys of the tools');
      const field = () => doc.getElementById('key-glance');
      eq(field().textContent, 'Ctrl+' + run("keyWord('PageUp', S.lang)"), 'what the key is called');
      for (const [more, want] of [[{ type: 'mousedown', button: 3 }, 'Mouse4'], [{ code: 'NumpadAdd', ctrlKey: true }, 'Ctrl+NumAdd'], [{ code: 'Insert' }, 'Insert'], [{ code: 'Numpad7', key: 'Home' }, 'Home'],
        [{ code: 'KeyY', key: 'z', keyCode: 90 }, 'Z'], [{ code: 'Digit7', key: '/', keyCode: 55, shiftKey: true }, 'Shift+7']]) { // a German keyboard: what stands on the key
        app.calls.length = 0;
        field().click();
        await run('refresh()');
        press('', { type: 'mousedown', button: 0 });
        press('Shift', { code: 'ShiftLeft', shiftKey: true });
        eq(run('S.recKey'), 'glance', 'still waits');
        eq(asked('POST', '/api/overlay/keys').map((c) => c[2].on), [true], 'the app gives its own keys back');
        press('', more);
        await until(() => asked('POST', '/api/settings').length, want);
        eq(asked('POST', '/api/settings')[0][2], { hotkeys: { glance: want } }, 'sent');
        eq(run('S.recKey'), '', 'chosen');
        if (more.type) ok(press('', { type: 'mouseup', button: 3 }).defaultPrevented, 'the button leafs back');
        ok(!press('', { type: 'mouseup', button: 0 }).defaultPrevented, 'a click no longer ends a slider');
      }
      // A key that cannot be one says so, and the field goes on waiting (nixny, 29.12.: "kann ich die nicht ändern??").
      field().click();
      await run('refresh()');
      press('ö', { code: 'Semicolon' });
      eq([run('S.recKey'), said().includes(T('err.hotkey.unknown'))], ['glance', true], 'nothing was said');
      run('recSet')('');
    },
    'without a build the app says what is missing instead of opening an empty overview': async () => {
      let builds = [];
      await at({ overlay: true, overlay_look: { keys: {} } }, 'werk', { 'GET /api/builds': () => ({ builds, open: '', shown: { '': (builds.find((b) => !b.broken) || {}).file || '' } }), 'GET /api/builds/one': { file: 'x.build', name: 'X', code: 'c', level: 1, gear: [], skills: [], points: [] } });
      await until(() => look().includes(T('profile.build_none')), 'the card says it');
      const tries = () => doc.querySelectorAll('button').find((b) => b.getAttribute('data-k') === 'try glance');
      tries().click();
      await until(() => byId('wbfile'), 'the place to add one');
      eq(run('[S.ap, B.open]'), ['werk', ''], 'nobody in the profile: it is here');
      ok(!doc.querySelector('.dlg'), 'a dialog before it');
      eq(asked('POST', '/api/overlay/test').length, 0, 'the overlay stays closed');
      builds = [{ file: 'bad.build', name: 'bad', broken: true }];
      await wait(1300);
      tries().click();
      await until(() => look().includes(T('builds.bad_text')), 'one that cannot be read is none');
      eq([asked('POST', '/api/overlay/test').length, run('B.open')], [0, ''], 'and it stays closed');
      builds = [{ file: 'x.build', name: 'X' }];
      await wait(1300);
      tries().click();
      await until(() => asked('POST', '/api/overlay/test').length, 'with a build it opens');
    },
    'wizard: the tools have a page of their own after the characters, and nothing is put away before "Yes"': async () => {
      await at({ overlay: true, overlay_look: { keys: { glance: 'Shift+F6' } } }, 'ueb', { 'GET /api/builds': { builds: [], open: '', shown: {} },
        'POST /api/builds/import': (b) => (/^CREW/.test(b.text) ? { builds: [{ name: 'Act 1 - Mine' }, { name: 'Act 2 - Mine' }], bad: 0 } : { error: 'build.link' }) });
      await wiz({ step: 6, mode: 'solo', applied: 'solo' });
      ok(look().includes(T('wiz.addon_title')) && doc.querySelector('.wiz').className.includes('addon'), 'the page, in violet');
      ok(look().includes(run("keyName('glance')")) && doc.querySelectorAll('.bgeht li').length === 5, 'its key and which builds work');
      eq(why(), '', 'nothing is missing: later is fine');
      const type = (id, v) => { byId(id).value = v; byId(id).dispatchEvent({ type: 'input', target: byId(id) }); }, per = () => run('S.wiz.per');
      type('wbcode', 'https://pobb.in/x');
      await next();
      ok(look().includes(T('wiz.addon_title')) && said().includes(T('err.build.link')), 'a link is said to be none');
      // With a character there is a place for it: the build link of the profile (nixny, 29.12.).
      ok(!byId('wblink'), 'a link and nobody it belongs to');
      run("S.wiz.chars = [{ name: 'Hero', on: true }]");
      await run('refresh()');
      ok(!byId('wbcode0') && !byId('wblink0') && !doc.querySelector('.bgeht'), 'the switch first, then the place to add one');
      const flip = async (on) => { byId('wbon0').checked = on; byId('wbon0').onchange({ target: byId('wbon0') }); await run('refresh()'); };
      await flip(true);
      ok(byId('wbcode0') && byId('wbfile0') && byId('wblink0') && doc.querySelector('.bgeht'), 'folded out under the character');
      type('wbcode0', 'https://pobb.in/x');
      await next();
      eq([per().hero.link, per().hero.code, said().includes(T('wiz.addon_link_moved'))], ['https://pobb.in/x', '', true], 'a link in the field of the code');
      type('wblink0', 'no link');
      await next();
      ok(look().includes(T('wiz.addon_title')) && said().includes(T('err.character.build_url')), 'no address');
      type('wblink0', 'https://poe.ninja/' + 'x'.repeat(300));
      await next();
      ok(look().includes(T('wiz.addon_title')), 'one the profile would refuse, and the characters with it');
      type('wblink0', 'poe.ninja/poe2/x');
      type('wbcode0', 'CREWBUILD1:x');
      await next();
      ok(look().includes(T('wiz.card_title')), 'goes on');
      eq(asked('POST', '/api/builds/import').map((c) => c[2].look), [true, true], 'only looked at');
      await byId('wback').click();
      ok(look().includes('Mine') && look().includes(T('wiz.addon_ok')), 'the one chosen is still there');
      ok(!byId('wbcode0') && !byId('wbfile0') && byId('wblink0'), 'chosen: nothing asks for one any more');
      await byId('wbmore0').click();
      await run('refresh()');
      ok(byId('wbcode0') && byId('wbfile0') && look().includes('Mine'), 'another one can be chosen, and the first stays until then');
      type('wbcode0', 'CREWBUILDnone');
      await byId('wbmore0').click();
      eq([per().hero.code, !!per().hero.build], ['', true], 'closed: a wrong code does not hold up "Next"');
      // One that lies there, after a code that was none; and a link stays when the choice is called off.
      run("B.list = { builds: [{ file: 'ice.build', name: 'Ice' }], shown: {} }; B.at = Date.now() + 1e6");
      await run("wizTake(S.wiz, S.wiz.chars[0], S.wiz.per.hero, [{ text: 'no build' }])");
      await byId('wbmore0').click();
      await run('refresh()');
      type('wbcode0', 'no build');
      byId('wblie0').value = 'ice.build'; byId('wblie0').onchange({ target: byId('wblie0') });
      eq([per().hero.code, per().hero.more, per().hero.build.what], ['', false, [{ file: 'ice.build' }]], 'chosen from the list');
      run("delete S.wiz.per.hero.build; S.wiz.per.hero.on = false; B.list = { builds: [{ file: 'ice.build', name: 'Ice' }], shown: { Hero: 'ice.build' } }");
      await run('refresh()');
      await byId('wbmore0').click();
      await run('refresh()');
      type('wblink0', 'https://poe.ninja/poe2/x');
      await byId('wbmore0').click();
      await run('refresh()');
      ok(per().hero.on && byId('wblink0') && run('wizSum(S.wiz)').includes('poe.ninja'), 'the link stays without another build');
      run("S.wiz.per.hero.build = { what: [{ text: 'x' }], builds: [{ name: 'Act 1 - Mine' }] }; B.list = { builds: [], shown: {} }; B.at = 0");
      await wiz({ ...run('S.wiz'), step: 7, addonDone: true, menuPage: true });
      eq(per().hero.link, 'https://poe.ninja/poe2/x', 'a full address');
      ok(look().includes(T('wiz.sum_build')) && look().includes('Mine') && look().includes(T('wiz.sum_link', { site: 'poe.ninja' })), 'in the summary');
      await wiz({ step: 6, mode: 'p2p', applied: 'p2p', watcher: true });
      ok(!look().includes(T('wiz.addon_title')), 'who only watches has no build');
      const steps = () => +look().match(new RegExp(T('wiz.step', { n: '\\d', of: '(\\d)' })))[1], none = { mode: 'solo', applied: 'solo', charsLoaded: true, have: [] };
      await wiz({ ...none, step: 6, chars: [] });
      ok(!look().includes(T('wiz.addon_title')) && look().includes(T('wiz.card_title')), 'no character: nobody a build could belong to');
      const few = steps();
      await wiz({ ...none, step: 7, chars: [], menuPage: true });
      ok(!look().includes(T('wiz.sum_build')), 'nor a line in the summary');
      await wiz({ ...none, step: 6, chars: [{ name: 'Left', on: false }] });
      ok(!look().includes(T('wiz.addon_title')), 'one was found and not taken');
      await wiz({ ...none, step: 6, chars: [{ name: 'Hero', on: true }] });
      eq([look().includes(T('wiz.addon_title')), steps()], [true, few + 1], 'with one the page is there, and counted');
      await wiz({ step: 6, mode: 'solo', applied: 'solo' });
      byId('wbcode').value = 'CREWBUILD1:x';
      byId('wbcode').dispatchEvent({ type: 'input', inputType: 'insertFromPaste', target: byId('wbcode') });
      await until(() => per()[''].build && !byId('wbcode'), 'pasted, it is looked at right away');
      eq(per()[''].code, '', 'the code is used: nothing of it is left');
      await wiz({ step: 2, mode: 'solo', applied: 'solo', menuPage: true, addonDone: true });
      await next();
      eq(run('[S.wiz.addonDone, S.wiz.menuPage]'), [false, false], 'chosen anew what one plays: both pages of step 6 come again');
      eq([['Act 1 - Mine', 'Act 2 - Mine'], ['Lightning Arrow - Deadeye'], ['A', 'B']].map((l) => run('wizBuildName')({ per: { x: { build: { builds: l.map((name) => ({ name })) } } } }, { name: 'X' })), ['Mine', 'Lightning Arrow - Deadeye', T('wiz.addon_more#one', { name: 'A' })], 'names');
    },    'wizard: the key of the menu has a page of its own, and pressed it gets its check': async () => {
      const keys = { show: 'Alt+Cmd+O', sound: 'Alt+Cmd+M', menu: 'Alt+Cmd+P' }, used = { show: 0, sound: 2, menu: 3 };
      await at({ overlay: true, overlay_look: { keys } }, 'ueb', { 'GET /api/overlay/menu': () => ({ used: { ...used } }) });
      await wiz({ step: 6, mode: 'solo', applied: 'solo', addonDone: true });
      ok(byId('wtest').className.includes('pri') && !byId('wnext'), 'before the card: the test stands where "Next" will be');
      ok(!look().includes(T('wiz.card_scope')), 'whose sounds, playing alone');
      byId('wtest').click();
      await until(() => why() === T('wiz.test_running'), 'the test runs');
      byId('wtest').click();
      eq(asked('POST', '/api/overlay/test').length, 1, 'tests at a time');
      run('S.wiz.testRun = false; S.wiz.testDone = true');
      await run('refresh()');
      eq([why(), byId('wtest').className.includes('pri'), !!byId('wnext')], ['', false, true], 'after the card');
      const step = () => look().match(/\d+ of \d+/)[0], before = step();
      await next();
      ok(look().includes(T('wiz.keys_title')) && step() !== before, 'no page about the key, or it does not count as a step');
      const lines = (c) => doc.querySelectorAll('.lern li').filter((x) => x.classList.contains(c)).map((x) => x.dataset.lern);
      eq(doc.querySelectorAll('.lern li')[0].querySelectorAll('kbd').map((k) => k.textContent), ['⌥', '⌘', 'P'], 'caps');
      await until(() => run('!!S.wiz.menuFrom && !S.menuAsk'), 'the first answer');
      await run('menuTick()');
      eq([lines('ok'), lines('dran')], [[], ['menu']], 'the menu\'s key first, and nothing pressed before counts');
      eq(why(), T('wiz.need_keys'), 'the keys first');
      await next();
      ok(look().includes(T('wiz.keys_title')), 'goes on without the keys');
      used.menu++;
      await run('menuTick()');
      await run('refresh()');
      eq([lines('ok'), lines('dran'), why()], [['menu'], ['sound'], T('wiz.need_keys')], 'one is not enough (nixny, 31.12.)');
      await next();
      ok(look().includes(T('wiz.keys_title')), 'goes on after the first key');
      used.show++;
      await run('menuTick()');
      eq([lines('ok'), lines('dran')], [['menu', 'show'], ['sound']], 'in any order');
      used.sound++;
      await run('menuTick()');
      eq([lines('ok'), byId('lernlead').textContent], [['menu', 'sound', 'show'], T('wiz.keys_done')], 'done');
      await run('refresh()');
      eq([lines('ok'), why()], [['menu', 'sound', 'show'], ''], 'drawn again');
      byId('key-menu').click();
      await run('refresh()');
      ok(byId('key-menu').textContent.includes(T('wiz.key_rec')), 'does not wait for the new key');
      press('l', { code: 'KeyL', altKey: true, metaKey: true });
      await until(() => asked('POST', '/api/settings').length, 'the new key');
      eq(asked('POST', '/api/settings')[0][2], { hotkeys: { menu: 'Alt+Cmd+L' } }, 'sent');
      await byId('wback').click();
      ok(look().includes(T('wiz.card_title')), '"Back" does not lead to the card');
      run('S.wiz.active = false');
      await run('refresh()');
      ok(!run('S.menuTimer'), 'still asks');
      run("S.wiz.active = true; S.wiz.mode = S.wiz.applied = 'p2p'");
      await run('refresh()');
      doc.querySelectorAll('.swen button')[2].click();
      await until(() => asked('POST', '/api/settings').length > 1, 'whose sounds');
      eq(asked('POST', '/api/settings')[1][2], { sound_scope: 'others' }, 'whose sounds');
      app.state = { ...app.state, overlay_look: { keys, scope: 'others', for: { death: 'all', level: 'others' } } };
      await run('refresh()');
      eq(doc.querySelectorAll('.swen button').filter((b) => b.getAttribute('aria-pressed') === 'true').length, 0, 'chosen one by one: none of the three is it');
      ok(look().includes(T('wiz.scope_mixed')), 'does not say that they differ');
    },
    'wizard: a new page does not begin in red, only going to "Next" says what is missing': async () => {
      await at({ overlay: true, overlay_look: { keys: { show: 'Shift+F8', sound: 'Shift+F9', menu: 'Shift+F10' } } }, 'ueb', { 'GET /api/overlay/menu': () => ({ used: {} }) });
      await wiz({ step: 6, mode: 'solo', applied: 'solo', addonDone: true, testDone: true });
      const red = () => byId('wwhy').className.includes('on');
      const enter = (x) => byId('wnext').onmouseenter({ type: 'mouseenter', clientX: x, clientY: 5 });
      await byId('wnext').onclick({ clientX: 5, clientY: 5 });
      await run('refresh()');
      ok(why() === T('wiz.need_keys'), 'not on the page of the keys');
      run('S.refocus = true');
      byId('wnext').onfocus({ type: 'focus' });
      run('S.refocus = false');
      enter(5);
      ok(!red(), 'red though nobody went there');
      enter(9);
      ok(red(), 'the pointer goes to "Next"');
    },
    'overlay page: whose sounds, by occasion and by kind': async () => {
      const all = { death: 'others', level: 'me', progress: 'all', map: 'all', record: 'all', music: 'off', lines: 'all', fun: 'all', streak: 'all' };
      const rows = () => doc.querySelectorAll('.hoer');
      const on = (r) => r.querySelectorAll('button').filter((b) => b.getAttribute('aria-pressed') === 'true').map((b) => b.textContent);
      await at({ overlay: true, overlay_look: { for: all } }, 'ovt');
      eq([rows().length, on(rows()[0]), on(rows()[1]), on(rows()[2]), on(rows()[6])], [10, [], [T('ovt.scope_others')], [T('ovt.scope_me')], [T('ovt.scope_off')]], 'what is chosen');
      ok(look().includes(T('ovt.scope_hint_mixed')), 'does not say that they differ');
      rows()[2].querySelectorAll('button')[3].click();
      rows()[0].querySelectorAll('button')[1].click();
      await until(() => asked('POST', '/api/settings').length > 1, 'both choices');
      eq(asked('POST', '/api/settings').map((x) => x[2]), [{ sound_for: { level: 'off' } }, { sound_scope: 'me' }], 'sent');
      eq(doc.querySelectorAll('.schirm button').length, 6, 'the places');
      // Alone there is nobody else: each is on or off.
      await at({ overlay: true, overlay_look: { for: all }, solo: { on: true, running: true }, logged_in: true, me: me('s', 'Solo') }, 'ovt');
      eq(rows().length, 0, 'whose sounds, alone');
      ok(look().includes(T('ovt.k_death')) && look().includes(T('ovt.k_streak')), 'the switches');
    },
    'one question before something ends, and its button is held': async () => {
      await at({ platform: 'windows', solo: { on: true, running: true }, logged_in: true, me: me('s', 'Solo') }, 'ein');
      const dlgs = () => doc.querySelectorAll('.dlg.on'), red = () => dlgs()[0].querySelector('.btn.pri');
      const fire = (type) => red().dispatchEvent({ type, button: 0, preventDefault() {} });
      for (const [label, path] of [['reset.all_btn', '/api/reset'], ['uninstall.btn', '/api/uninstall']]) {
        button(T(label)).click();
        await until(() => dlgs().length === 1, 'the question of ' + path);
        ok(dlgs()[0].textContent.includes(T('ui.hold')) && !dlgs()[0].querySelector('.tgl'), 'does not say to hold it');
        red().click(); fire('pointerdown'); fire('pointerup');
        await wait(1300);
        eq([dlgs().length, asked('POST', path).length], [1, 0], 'a plain click did it: ' + path);
        fire('pointerdown');
        await until(() => asked('POST', path).length === 1, 'after holding: ' + path);
        eq(dlgs().length, 0, 'asks again: ' + path);
        run('S.wiz = null'); run("S.ap = 'ein'");
        await run('refresh()');
      }
    },
    'Windows: installed by itself, and its list of apps asks to uninstall': async () => {
      const solo = { platform: 'windows', solo: { on: true, running: true }, logged_in: true, me: me('s', 'Solo') };
      await at({ ...solo, installed_from: 'C:\\Users\\x\\Downloads\\poecrew(1).exe' }, 'ueb');
      const b = doc.querySelectorAll('#bans .ban').find((x) => x.textContent.includes(T('install.done_title')));
      ok(b && b.textContent.includes('poecrew(1).exe') && !b.textContent.includes('Downloads'), 'names the file to delete');
      b.querySelectorAll('button').find((x) => x.textContent.includes(T('update.done_ok'))).click();
      await until(() => asked('POST', '/api/install/seen').length === 1, 'read');
      const dlgs = () => doc.querySelectorAll('.dlg.on');
      await at(solo, 'ueb');
      app.state = { ...app.state, uninstall_asked: true };
      await run('refresh()');
      await until(() => dlgs().length === 1, 'the question');
      await run('refresh()');
      eq([dlgs().length, asked('POST', '/api/uninstall/asked').length, asked('POST', '/api/uninstall').length], [1, 1, 0], 'asked once, and nothing done yet');
      doc.querySelector('.dlg.on .close').click();
    },
    'messages that stand are one under the other': async () => {
      const titles = () => doc.querySelectorAll('#bans .ban b').map((x) => x.textContent);
      const solo = { solo: { on: true, running: true }, logged_in: true, me: me('s', 'Solo') }, last = { last_char: { name: 'Mondklinge', class: 'Monk', level: 9 } };
      const stand = async (st) => { await at({ ...solo, ...st }); run("S.standOff = {}; S.bannerMe = { characters: [] }; S.bannerAt = Date.now()"); await run('refresh()'); };
      await stand({ log_file: '', ...last });
      eq(titles(), [T('alarm.log')], 'without a log only the log is missing');
      await stand({});
      eq(titles(), [], 'a log that names nobody: nothing to press');
      await stand({ ...last, app_loose: 'downloads' });
      eq(titles(), [T('ap.n_loose_downloads'), T('ap.nochar')], 'both');
      eq(doc.querySelectorAll('#bans .ban').map((x) => x.dataset.kind), ['warn', 'warn'], 'one colour for all that is missing');
      ok(!look().includes(T('ap.nochar')), 'on the page as well');
      run("msg('x')");
      eq([said(), titles().length], ['x', 2], 'a short one beside them');
      await doc.querySelectorAll('#bans .close')[0].click();
      eq(titles(), [T('ap.nochar')], 'one put away');
      button(T('ap.nochar_btn')).click();
      await run('refresh()');
      eq([run('S.ap'), titles()], ['prof', []], 'where it is solved');
      run("msg('')");
    },
    'wizard: no other way while in a crew without a server': async () => {
      const crew = { on: true, running: true, crew: 'Wölfe', me: 'n1', players: [], addr: 'x' };
      for (const [mode, p2p, stays] of [['server', crew, true], ['solo', crew, true], ['p2p', crew, false], ['p2p', { ...crew, tried: 2, refused: 2 }, true]]) {
        await at({ p2p });
        await wiz({ step: 2, mode, applied: mode, server: 'https://x.example' });
        await next();
        eq([run('S.wiz.step') === 2, why()], stays ? [true, T('err.p2p.already_in_crew')] : [false, ''], mode + (p2p.refused ? ', removed' : ''));
        eq(asked('POST', '/api/server').length, 0, 'asked a server');
      }
    },
    'wizard: characters come from the server chosen now': async () => {
      await at(srv);
      const chars = (name) => { app.answers['GET /api/crew/v2/me'] = me('a', 'x', { characters: [{ id: '1', name }] }); app.answers['GET /api/log/characters'] = { characters: [] }; };
      chars('Oldie');
      await wiz({ step: 5, mode: 'server', applied: 'server' });
      await until(() => look().includes('Oldie'), 'the first server\'s character');
      chars('Newbie');
      app.state = { ...app.state, server: 'https://new.example' };
      run('S.wiz.step = 4');
      await run('refresh()');
      await next();
      await until(() => look().includes('Newbie'), 'the second server\'s character');
      ok(!look().includes('Oldie'), 'the first server\'s character is still there');
    },
    'wizard: the build is asked for on one page only, and the summary always names it': async () => {
      await at({ ...srv, overlay: true }, 'ueb', { 'GET /api/builds': { builds: [], open: '', shown: {} } });
      const all = { mode: 'server', applied: 'server', charsLoaded: true, have: [], chars: [{ name: 'A', class: 'Monk', on: true }] };
      await wiz({ step: 5, ...all });
      ok(look().includes(T('wiz.chars_title')) && !doc.querySelector('.wizmain input[type=url]') && !/build/i.test(look()), 'the characters\' page is about the characters');
      await wiz({ step: 7, addonDone: true, menuPage: true, ...all });
      ok(look().includes(T('wiz.sum_build')) && look().includes(T('wiz.sum_build_none')), 'none chosen: where it goes on');
      await next();
      eq(asked('POST', '/api/server/characters')[0][2].characters.map((c) => [c.name, c.build_url]), [['A', '']], 'the character');
      run("S.wiz.active = true; S.wiz.step = 7; S.wiz.setupDone = false; S.wiz.per = { a: { on: true, link: 'https://poe.ninja/x' } }");
      run("S.wiz.chars = [{ name: 'A', class: 'Monk', on: true }, { name: 'B', class: 'Monk', on: true }]");
      await run('refresh()');
      await next();
      eq(asked('POST', '/api/server/characters').slice(-1)[0][2].characters.map((c) => [c.name, c.build_url]), [['A', 'https://poe.ninja/x'], ['B', '']], 'the link goes where it was typed');
      eq(run('S.prof'), null, 'the profile page reads the new list');
      // The profile had somebody the assistant did not know of: the link still goes where the page said.
      app.answers['GET /api/crew/v2/me'] = me('a', 'x', { characters: [{ id: '1', name: 'Old', main: true, build_url: 'https://old.example/' }] });
      run("S.wiz.active = true; S.wiz.step = 7; S.wiz.setupDone = false; S.wiz.per = { a: { on: true, link: 'https://poe.ninja/y' } }; S.wiz.chars = [{ name: 'A', class: 'Monk', on: true }]");
      await run('refresh()');
      await next();
      eq(asked('POST', '/api/server/characters').slice(-1)[0][2].characters.map((c) => [c.name, c.build_url]), [['Old', 'https://old.example/'], ['A', 'https://poe.ninja/y']], 'not over the link of another');
    },
    'wizard: a link of the build file does not take the place of the one a profile has': async () => {
      const go = async (chars) => {
        await at({ ...srv, me: me('a1', 'Anna') }, 'ueb', { 'GET /api/builds': { builds: [], open: '', shown: {} }, 'GET /api/log/characters': { characters: [] },
          'GET /api/crew/v2/me': me('a1', 'Anna', { characters: chars }), 'POST /api/builds/import': { builds: [{ name: 'Mine', link: 'https://pobb.in/x' }], bad: 0 } });
        await wiz({ step: 6, mode: 'solo', applied: 'solo' }); // the characters are not known yet
        await run("wizTake(S.wiz, null, S.wiz.per[''], [{ text: 'CREWBUILD1:x' }])");
        await next();
        await wiz({ ...run('S.wiz'), step: 2, mode: 'server', charsFor: 'solo|' }); // the summary's "Change"
        await next();
        await wiz({ ...run('S.wiz'), step: 4 });
        await next();
        await until(() => run('S.wiz.charsLoaded') && (run('S.wiz.have') || []).length);
        return run('wizPers(S.wiz).map(([c, p]) => [wizLink(c, p), !wizLinkNew(c, p)])[0]');
      };
      eq(await go([{ id: '1', name: 'Old', main: true, build_url: 'https://old.example/' }]), ['https://old.example/', true], 'the profile has one');
      eq(await go([{ id: '1', name: 'Old', main: true }]), ['https://pobb.in/x', false], 'the profile has none');
    },
    'wizard: each character has a switch for a build, and "Yes" gives everybody theirs': async () => {
      const chars = [{ id: '1', name: 'HammerOne', class: 'Titan', main: true, build_url: 'https://old.example/' }, { id: '2', name: 'FrostOne', class: 'Stormweaver' }];
      const lying = [{ file: 'a1.build', name: 'Act 1 - Swords', ascendancy: 'Titan' }, { file: 'a2.build', name: 'Act 2 - Swords', ascendancy: 'Titan' }, { file: 'ice.build', name: 'Ice', ascendancy: 'Stormweaver' }];
      await at({ ...srv, me: me('a1', 'Anna') }, 'ueb', { 'GET /api/builds': { builds: lying, open: '', shown: { HammerOne: 'a2.build', FrostOne: '' } }, 'GET /api/log/characters': { characters: [] },
        'GET /api/crew/v2/me': me('a1', 'Anna', { characters: chars }), 'POST /api/builds/import': (b) => (b.look ? { builds: [{ name: 'Bow', link: 'https://pobb.in/x' }], bad: 0 } : { files: ['bow.build'] }) });
      await wiz({ step: 6, testDone: true, addonStep: true, mode: 'server', applied: 'server', charsLoaded: true, chars: [{ name: 'BowOne', class: 'Deadeye', on: true }, { name: 'Left', on: false }], have: chars });
      await until(() => doc.querySelectorAll('.bchr').length === 3 && look().includes('Swords'), 'one row each, of those who come along');
      eq([0, 1, 2].map((i) => !!byId('wbon' + i).checked), [true, false, false], 'who has one already');
      ok(!byId('wbcode0') && byId('wbmore0'), 'and it is not asked for again');
      const flip = async (i, on) => { byId('wbon' + i).checked = on; byId('wbon' + i).onchange({ target: byId('wbon' + i) }); await run('refresh()'); };
      await flip(0, false);
      ok(byId('wbon0').checked && said().includes('HammerOne'), 'the build that is there stays, and it says so');
      await flip(1, true); await flip(2, true);
      ok(byId('wbcode1') && byId('wbcode2') && !byId('wbcode0'), 'one place each');
      byId('wblie1').value = 'ice.build'; byId('wblie1').onchange({ target: byId('wblie1') });
      await run('refresh()');
      byId('wbcode2').value = 'CREWBUILD1:x'; byId('wbcode2').dispatchEvent({ type: 'input', inputType: 'insertFromPaste', target: byId('wbcode2') });
      await until(() => run('S.wiz.per.bowone.build'), 'the third');
      byId('wblink1').value = 'typed.example/ice'; byId('wblink1').dispatchEvent({ type: 'input', target: byId('wblink1') });
      await next();
      await wiz({ ...run('S.wiz'), step: 7, addonDone: true, menuPage: true });
      for (const x of ['HammerOne: Swords', 'FrostOne: Ice', 'BowOne: Bow']) ok(look().includes(x), 'the summary: ' + x);
      eq(asked('POST', '/api/builds/give').length, 0, 'nothing is given before "Yes"');
      await next();
      eq(asked('POST', '/api/server/characters').slice(-1)[0][2].characters.map((c) => [c.name, c.build_url]), [['HammerOne', 'https://old.example/'], ['FrostOne', 'https://typed.example/ice'], ['BowOne', 'https://pobb.in/x']], 'each with their link');
      eq(asked('POST', '/api/builds/give').map((c) => c[2]), [{ files: ['ice.build'], char: 'FrostOne', chosen: true }, { files: ['bow.build'], char: 'BowOne', chosen: true }], 'each their build, and the one there is untouched');
    },    'wizard: a link goes with its file, and what is switched off is not kept': async () => {
      const one = { name: 'HammerOne', class: 'Titan', on: true };
      await at({ ...srv, me: me('a1', 'Anna') }, 'ueb', { 'GET /api/builds': { builds: [], open: '', shown: {} }, 'GET /api/log/characters': { characters: [] }, 'GET /api/crew/v2/me': me('a1', 'Anna', { characters: [] }) });
      await wiz({ step: 6, addonStep: true, testDone: true, mode: 'server', applied: 'server', charsLoaded: true, have: [], chars: [one] });
      const take = async (name, link) => { app.answers['POST /api/builds/import'] = { builds: [{ name, link }], bad: 0 }; await run("wizTake(S.wiz, S.wiz.chars[0], S.wiz.per.hammerone, [{ text: 'CREWBUILD1:x' }])"); };
      const link = () => run('wizLink(S.wiz.chars[0], S.wiz.per.hammerone)');
      await take('First', 'https://first.example/');
      ok(await run('wizBuildDone(S.wiz)'), 'an address');
      await take('Second', 'https://second.example/');
      eq(link(), 'https://second.example/', 'another file, another link');
      run("S.wiz.per.hammerone.link = ''");
      await take('Third', 'https://third.example/');
      eq(link(), 'https://third.example/', 'emptied for the file before');
      byId('wbon0').checked = false; byId('wbon0').onchange({ target: byId('wbon0') });
      await wiz({ ...run('S.wiz'), step: 7, addonDone: true, menuPage: true });
      ok(look().includes(T('wiz.sum_build_none')), 'switched off: none');
      await next();
      eq([asked('POST', '/api/server/characters').slice(-1)[0][2].characters.map((c) => c.build_url), asked('POST', '/api/builds/give').length], [[''], 0], 'neither link nor build');
      // The build was chosen before anybody was known: it goes to the main character.
      eq(run("(() => { const w = { have: [{ name: 'Old' }, { name: 'Main', main: true }], per: { '': { build: { builds: [{ name: 'X' }] } } } }; return wizPers(w).map(([c, p]) => [c.name, !!p.build, !!p.on]); })()"), [['Old', false, false], ['Main', true, true]], 'to the main one');
    },
    'profile: the build stands at its character, is added and changed there': async () => {
      const chars = [{ id: '1', name: 'HammerOne', class: 'Titan', main: true }, { id: '2', name: 'FrostOne', class: 'Stormweaver' }];
      const file = (f, name, ascendancy) => ({ file: f, name, ascendancy }), one = (f) => ({ file: f, name: f, code: 'CREWBUILD1:' + f, level: 1, gear: [], skills: [], points: [] });
      let d = { dir: '/b', game: true, builds: [file('a1.build', 'Act 1 - Swords', 'Titan'), file('a2.build', 'Act 2 - Swords', 'Titan')], open: '', who: 'FrostOne', shown: { HammerOne: 'a1.build', FrostOne: '' } };
      const solo = { solo: { on: true, running: true }, logged_in: true, onboarded: true };
      await at({ ...solo, me: me('s', 'Solo', { characters: chars }) }, 'prof', { 'GET /api/crew/v2/me': me('s', 'Solo', { characters: chars }), 'GET /api/builds': () => d,
        'POST /api/builds/import': () => ({ files: ['ice.build'] }), 'POST /api/builds/give': (b) => { d = { ...d, builds: [...d.builds, file('ice.build', 'Ice', 'Stormweaver')], shown: { ...d.shown, [b.char]: b.files[0] } }; return { chars: [b.char] }; },
        'POST /api/builds/for': (b) => { d = { ...d, shown: { ...d.shown, [b.char]: b.file } }; return { ok: true }; },
        'GET /api/builds/one': (b, url) => one(new URL(url, 'http://x').searchParams.get('file')) });
      const box = (n) => byId('bau-' + n), go = (n, k) => box(n).querySelectorAll('button').find((b) => b.getAttribute('data-k') === k);
      await until(() => box('HammerOne') && box('FrostOne'), 'a part at each');
      ok(box('HammerOne').textContent.includes('Swords') && box('FrostOne').textContent.includes(T('builds.add')), 'whose build, and where one is missing the button to add it');
      await go('FrostOne', 'mehr').click();
      await until(() => byId('wbcode'), 'folded out');
      eq([go('FrostOne', 'bau'), go('FrostOne', 'weg')], [undefined, undefined], 'nothing to look at or to take away yet');
      ok(box('FrostOne').contains(byId('wbcode')), 'under the character it is for');
      byId('wbcode').value = 'CREWBUILD1:i'; byId('wbcode').dispatchEvent({ type: 'input', target: byId('wbcode') });
      byId('wbcode').focus();
      const el = box('FrostOne');
      await run('refresh()');
      eq([box('FrostOne') === el, byId('wbcode').value, doc.activeElement === byId('wbcode')], [true, 'CREWBUILD1:i', true], 'the page is drawn anew behind it, the part stands still');
      byId('wbcode').dispatchEvent({ type: 'keydown', key: 'Enter', preventDefault() {}, target: byId('wbcode') });
      await until(() => !byId('wbcode') && box('FrostOne').textContent.includes('Ice'), 'added, and the place to add one closes');
      eq(asked('POST', '/api/builds/give')[0][2], { files: ['ice.build'], char: 'FrostOne', chosen: true }, 'for this character');
      eq(box('FrostOne').querySelectorAll('button').length, 1, 'one button, which folds out');
      await go('FrostOne', 'mehr').click();
      await go('FrostOne', 'bau').click();
      eq(asked('POST', '/api/tools/open').slice(-1)[0][2], { tool: 'builds', char: 'FrostOne' }, 'what is in it opens in its window');
      await go('HammerOne', 'mehr').click();
      ok(box('HammerOne').contains(byId('wbcode')) && !go('FrostOne', 'bau'), 'only one is folded out');
      byId('wblie').value = 'ice.build'; byId('wblie').onchange({ target: byId('wblie') });
      await until(() => !byId('wblie') && box('HammerOne').textContent.includes('Ice'), 'changed for one that lies there');
      eq(asked('POST', '/api/builds/for').map((c) => c[2]), [{ char: 'HammerOne', file: 'ice.build' }], 'at once, without "Save"');
      // Taken away without another one.
      await go('HammerOne', 'mehr').click();
      go('HammerOne', 'weg').focus();
      await go('HammerOne', 'weg').click();
      await until(() => box('HammerOne').textContent.includes(T('profile.build_none')), 'none');
      eq([asked('POST', '/api/builds/for').slice(-1)[0][2], !!byId('wbcode'), go('HammerOne', 'mehr').textContent.includes(T('builds.add'))], [{ char: 'HammerOne', file: '' }, false, true], 'and one can be added');
      ok(doc.activeElement === go('HammerOne', 'mehr'), 'the keyboard stays there');
      d = { ...d, shown: { ...d.shown, HammerOne: 'ice.build' } };
      await run('loadBuilds(true)');
      // Asked for in the overlay's menu: the place to add one, for who plays.
      run("S.ap = 'ueb'; S.buildsAt = 0");
      app.state = { ...app.state, builds_asked: true };
      await run('refresh()');
      eq([run('[S.ap, B.open]'), asked('POST', '/api/builds/asked').length], [['prof', 'FrostOne'], 1], 'from the game');
      run('crewReopened()');
      eq(run('S.ap'), 'prof', 'the window shown again does not lead away');
      // In the window "Builds": for the one whose tab was open, also with the place for another one open here.
      await run('refresh()');
      run("S.ap = 'ueb'; S.buildsAt = 0");
      app.state = { ...app.state, builds_for: 'HammerOne' };
      run('refresh()');
      await until(() => run('S.ap') === 'prof', 'the profile again');
      eq(run('[S.ap, B.open]'), ['prof', 'HammerOne'], 'from the window');
      app.state = { ...app.state, builds_asked: false, builds_for: '' };
      // Who plays is not in the profile yet: adding them comes first, no other's place is folded out for them.
      d = { ...d, who: '', main: 'HammerOne' };
      const jumps = []; ctx('jumped', (id) => jumps.push(id));
      run("var showWas = showPart; showPart = (id) => jumped(id); B.open = null");
      await run('goBuilds(true)');
      eq([run('B.open'), jumps], [null, ['prof-found']], 'a new character');
      await run("goBuilds(true, 'FrostOne')");
      eq([run('B.open'), jumps[1]], ['FrostOne', 'bau-FrostOne'], 'but whoever was asked for');
      await run('goBuilds()');
      eq([run('B.open'), jumps[2]], ['HammerOne', 'bau-HammerOne'], 'from the app: the main one');
      // The jump of a message to the profile waits for the builds: their parts would push the place away afterwards.
      run("S.ap = 'ueb'; S.prof = null; B.list = null; showPart = (id) => jumped([id, !!B.list])");
      run("S.jump = 'prof-found'; S.ap = 'prof'; refresh()");
      await until(() => jumps.length > 3, 'the jump');
      eq(jumps[3], ['prof-found', true], 'only when the builds are there');
      run('showPart = showWas');
      // Under another name it is the same part.
      run("S.prof.chars.find((c) => c.name === 'HammerOne').name = 'AnvilOne'");
      const named = chars.map((c) => (c.id === '1' ? { ...c, name: 'AnvilOne' } : c));
      d = { ...d, shown: { AnvilOne: d.shown.HammerOne, FrostOne: d.shown.FrostOne } };
      app.answers['GET /api/crew/v2/me'] = me('s', 'Solo', { characters: named });
      await run('saveChars(S.state)');
      await run('refresh()');
      await until(() => box('AnvilOne') && box('AnvilOne').contains(byId('wbcode')), 'still folded out under the new name');
      await run('loadBuilds(true)');
      eq(run("'HammerOne' in B.boxes"), false, 'nothing of the old one is kept');
      // Who only watches the crew plays all the same.
      app.state = { ...app.state, watcher: true };
      await run('refresh()');
      ok(box('AnvilOne') && run('buildAtChar(S.state)'), 'a watcher with characters has them too');
    },
    'wizard: what was typed for one server is gone with "Back"': async () => {
      await at({ ...srv, me: me('a1', 'Anna', { crew: null }) });
      await wiz({ step: 4, mode: 'server', applied: 'server', jpick: 'join', jname: 'n', jcode: 'c', v1name: 'v', v1pin: 'p', v1code: 'k' });
      await byId('wback').click();
      eq(run('[S.wiz.jpick, S.wiz.jname, S.wiz.jcode, S.wiz.v1name, S.wiz.v1pin, S.wiz.v1code].join("")'), '', 'left');
    },
    'wizard: loaded anew it goes on where it was, and "Back" is one step': async () => {
      const store = {}, member = me('a1', 'Anna', { crew: { id: 'c1', name: 'Crew', role: 'member' } }), log = { characters: [{ name: 'Eins', class: 'Monk', level: 9 }, { name: 'Zwei', class: 'Monk', level: 8 }] };
      ctx('localStorage', { getItem: (k) => store[k] || null, setItem: (k, v) => { store[k] = v; }, removeItem: (k) => { delete store[k]; } });
      const again = async (more) => { app.state = { ...app.state, wizard_open: true, onboarded: false, ...more }; run('S.wiz = undefined'); await run('refresh()'); };
      try {
        await at({ ...srv, server: 'http://100.64.0.1', webview2: true, me: member }, '', { 'GET /api/log/characters': log, 'GET /api/crew/v2/me': member });
        await wiz({ step: 5, mode: 'server', applied: 'server', server: 'POECREWSRV1.secret', crewHere: true, jcode: 'AAAA-BBBB', v1pin: '1234' });
        await until(() => run('!!S.wiz.charsLoaded'), 'the characters');
        run('S.wiz.chars[0].on = false; S.wiz.chars[1].on = true');
        await wiz({ ...run('S.wiz'), step: 6, again: false, addonDone: true, menuPage: true, menuDone: { menu: true } });
        eq(['secret', 'BBBB', '1234'].filter((x) => store.wiz.includes(x)), [], 'nothing secret is written down');
        await again();
        await until(() => run('!!S.wiz.charsLoaded'), 'the characters anew');
        eq(run('[S.wiz.step, S.wiz.menuPage, S.wiz.menuDone.menu, S.wiz.chars.map((c) => !!c.on).join()]'), [6, true, true, 'false,true'], 'the same page');
        await byId('wback').click();
        eq([run('S.wiz.step'), run('!!S.wiz.menuPage'), asked('POST', '/api/wizard/undo').length], [6, false, 0], 'one step back, nothing given up');
        run("S.wiz.per = { zwei: { on: true, build: { what: [], builds: [] } } }; S.wiz.step = 7; S.wiz.addonDone = true");
        await run('refresh()');
        await again();
        eq(run('[S.wiz.step, !!S.wiz.addonDone]'), [6, false], 'a build that was only looked at is asked for again');
        await again({ logged_in: false, me: undefined });
        eq(run('S.wiz.step'), 3, 'signed out meanwhile');
        await wiz({ step: 5, mode: 'p2p', applied: 'p2p', again: false, crewPick: 'join', code: 'POECREW1.x' });
        await again({ server: '' });
        eq(run('[S.wiz.step, S.wiz.mode, S.wiz.crewPick]'), [4, 'p2p', 'join'], 'the code is asked for again');
        delete store.wiz; // without a note, as before
        await again({ ...srv, server: 'http://100.64.0.1', me: member });
        await byId('wback').click();
        eq(run('[S.wiz.step, S.wiz.server || ""]'), [2, ''], 'no bare address of a server behind a code');
      } finally { ctx('localStorage', undefined); }
    },
    'wizard: no character found, the step stays and says why': async () => {
      let log = { characters: [], log: false };
      await at({ ...srv, webview2: true }, '', { 'GET /api/log/characters': () => log, 'POST /api/pick-log': () => { log = { characters: [{ name: 'Eins', class: 'Monk', level: 9 }], log: true }; return { path: 'x' }; } });
      await wiz({ step: 3, mode: 'server', applied: 'server' });
      await next();
      await until(() => look().includes(T('alarm.log')), 'the page without a log');
      eq(run('S.wiz.step'), 5, 'no log');
      const front = () => doc.querySelector('.wizmain .arow .btn').textContent;
      eq(front(), T('wiz.chars_pick'), 'without a log choosing it comes first');
      log = { characters: [], log: true };
      await button(T('wiz.chars_again')).click();
      await until(() => look().includes(T('wiz.chars_none_title')) && said() === T('wiz.chars_still'), 'searched again: it says so although nothing came');
      eq(front(), T('wiz.chars_again'), 'the log is there: searching again comes first');
      await button(T('wiz.chars_pick')).click();
      await until(() => look().includes('Eins'), 'the character of the chosen log');
      ok(!look().includes(T('alarm.log')), 'nothing is missing any more');
      await next();
      await until(() => look().includes(T('wiz.addon_title')), 'and then the build');
    },
    'wizard: run again and closed in the middle, nothing is claimed to be ready': async () => {
      await at({ wizard_open: true, solo: { on: true, running: true }, logged_in: true, me: me('s', 'Solo') });
      eq(run('[S.wiz.step, !!S.wiz.setupDone, !!S.wiz.again]'), [1, false, true], 'step, done, again');
      await at({ wizard_open: true, onboarded: false, solo: { on: true, running: true }, logged_in: true, me: me('s', 'Solo') });
      eq(run('[S.wiz.step, !!S.wiz.setupDone]'), [7, true], 'the very first time');
    },
    'wizard: alone already, no name is asked that would be dropped': async () => {
      await at({ solo: { on: true, running: true }, logged_in: true, me: me('s', 'Solo') });
      await wiz({ step: 3, mode: 'solo', applied: 'solo' });
      ok(!byId('wname'), 'a field for the name');
      eq(why(), '', 'waits for');
      await at({});
      await wiz({ step: 3, mode: 'solo', applied: 'solo' });
      ok(byId('wname'), 'no field for the name');
      eq(why(), T('wiz.need_discord'), 'waits for');
    },
    'wizard: waiting for Discord is what it says while it waits': async () => {
      await at({ discord: { state: 'waiting' } });
      await wiz({ step: 3, mode: 'solo', applied: 'solo', name: 'typed before' });
      eq(why(), T('discord.waiting'), 'waits for');
    },
    'wizard: solo that does not run is started again': async () => {
      await at({ solo: { on: true, running: false }, logged_in: true, me: me('s', 'Solo') });
      app.answers['POST /api/solo'] = () => { app.state = { ...app.state, solo: { on: true, running: true } }; return { ok: true }; };
      await wiz({ step: 7, mode: 'solo', applied: 'solo', chars: [], have: [], charsLoaded: true });
      await next();
      eq(asked('POST', '/api/solo').length, 1, 'started');
    },
    'wizard: signed in and no profile yet is not "in no crew"': async () => {
      await at({ ...srv, me: undefined });
      await wiz({ step: 4, mode: 'server', applied: 'server' });
      ok(!byId('jcname') && !button(T('start.create_title')), 'offers to create a crew');
      eq([why(), !!run('S.wiz.crewHere')], [T('crew.loading'), false], 'waits for');
      app.state = { ...app.state, error: 'server.unreachable' };
      await run('refresh()');
      eq(why(), T('crew.load_server'), 'without an answer');
    },
    'wizard: at a server the profile there is shown, not the Discord sign-in of the app': async () => {
      await at({ ...srv, discord: { id: '1', name: 'DiscordName' } });
      await wiz({ step: 7, mode: 'server', applied: 'server', charsLoaded: true, have: [], chars: [] });
      ok(look().includes('Anna') && !look().includes('DiscordName'), look());
    },
    'wizard: a sign-in that failed says why': async () => {
      await at({ server: 'https://x.example', logging_in: true });
      await wiz({ step: 3, mode: 'server', applied: 'server' });
      app.state = { ...app.state, logging_in: false, error: 'server.unreachable' };
      await run('refresh()');
      eq(said(), T('err.server.unreachable'), 'said');
    },
    'wizard: a cancelled sign-in is not told as damaged settings': async () => {
      await at({ server: 'https://x.example', logging_in: true, error: 'settings.reset' });
      await wiz({ step: 3, mode: 'server', applied: 'server' });
      app.state = { ...app.state, logging_in: false };
      await run('refresh()');
      eq(said(), '', 'said');
    },
    'wizard: no going back while an access code is tried': async () => {
      for (const [step, press] of [[2, () => next()], [3, () => button(T('discord.login')).click()]]) {
        await at(step === 2 ? srv : { server: 'https://old.example' });
        let done;
        app.answers['POST /api/server'] = () => new Promise((r) => { done = r; });
        await wiz({ step, mode: 'server', applied: 'server', server: code });
        const p = press();
        await answerTailnet();
        await until(() => done, 'the code on its way');
        await run('refresh()');
        const cancel = doc.querySelector('.wcancel');
        await cancel.click(); await byId('wback').click();
        eq([cancel.disabled, byId('wback').disabled, run('S.wiz.active'), run('S.wiz.step'), asked('POST', '/api/wizard/undo').length], [true, true, true, step, 0], 'step ' + step);
        next(); // a second press sends nothing either
        await wait(20);
        eq(asked('POST', '/api/server').length, 1, 'codes sent');
        done({ error: 'server.tailnet' });
        await p;
        eq([doc.querySelector('.wcancel').disabled, byId('wback').disabled], [false, false], 'after it');
      }
    },
    'wizard: a renewed code for the same server is taken again after "Back"': async () => {
      await at({ server: 'http://100.64.0.1:8090' });
      takesCode();
      await wiz({ step: 3, mode: 'server', applied: 'server', server: code });
      const p = button(T('discord.login')).click();
      await answerTailnet(); await p;
      eq(asked('POST', '/api/server').length, 1, 'codes sent');
      await byId('wback').click(); // the app has its old access again, at the same address
      await wiz({ step: 3, mode: 'server', applied: 'server', server: code });
      const q = button(T('discord.login')).click();
      await answerTailnet(); await q;
      eq(asked('POST', '/api/server').length, 2, 'codes sent after it');
    },
    'wizard: closed in the middle, another way still takes back what was set up': async () => {
      await at({ wizard_open: true, ...srv });
      run("S.wiz.step = 2; S.wiz.mode = 'solo'");
      await run('refresh()');
      await next();
      eq(asked('POST', '/api/wizard/undo').length, 1, 'taken back');
    },
    'wizard: signed out meanwhile, the crew step says so': async () => {
      await at({ server: 'https://x.example', error: 'auth.required' });
      await wiz({ step: 4, mode: 'server', applied: 'server' });
      eq([why(), look().includes(T('crew.load_server'))], [T('wiz.need_login'), false], 'says');
    },

    // ── owner ──
    'owner: another account never sees or saves the profile before': async () => {
      await at(srv, 'prof', { 'GET /api/crew/v2/me': me('a1', 'Anna') });
      const profile = (m) => { app.answers['GET /api/crew/v2/me'] = m; };
      await until(() => byId('pname') && byId('pname').value === 'Anna', 'the first profile');
      run("S.prof.name = 'Typed'; S.prof.dirty = true");
      await run('refresh()');
      eq(run('S.prof.name'), 'Typed', 'the same account keeps what was typed');
      app.state = { ...app.state, me: undefined }; // the server does not answer for a moment
      await run('refresh()');
      eq(run('S.prof.name'), 'Typed', 'an unknown profile tells nothing');
      profile(me('b2', 'Bert'));
      app.state = { ...app.state, me: me('b2', 'Bert') };
      await run('refresh()');
      await until(() => byId('pname') && byId('pname').value === 'Bert', 'the second profile');
    },
    'owner: a late answer of the account before is dropped': async () => {
      await at(srv, 'prof');
      const late = []; // the profile page asks, and so does the banner
      app.answers['GET /api/crew/v2/me'] = () => new Promise((r) => { late.push(r); });
      run('S.prof = null');
      const p = run('loadProfile(S.state)');
      await until(() => late.length, 'the question');
      run("S.ap = 'ueb'");
      app.answers = {};
      app.state = { ...app.state, server: 'https://new.example', me: me('b2', 'Bert') };
      await run('refresh()');
      for (const f of late) f(me('a1', 'Anna'));
      await p;
      await wait(20);
      eq(run('[S.prof, S.bannerMe].map((x) => x && (x.me || x).name)'), [null, null], 'profile, banner');
    },
    'owner: a new name from Discord reaches the open profile page': async () => {
      await at(srv, 'prof', { 'GET /api/crew/v2/me': me('a1', 'Anna') });
      await until(() => byId('pname') && byId('pname').value === 'Anna', 'the profile');
      app.answers['GET /api/crew/v2/me'] = me('a1', 'Annika');
      app.state = { ...app.state, me: me('a1', 'Annika') };
      await run('refresh()');
      await until(() => byId('pname') && byId('pname').value === 'Annika', 'the new name');
    },
    'owner: removing a character keeps what is typed': async () => {
      let list = [{ id: '1', name: 'Eins', main: true }, { id: '2', name: 'Zwei' }];
      await at(srv, 'prof', { 'GET /api/crew/v2/me': () => me('a1', 'Anna', { characters: list }) });
      await until(() => run('!!S.prof'), 'the profile');
      run("S.prof.name = 'Typed'; S.prof.chars[1].class = 'Monk'; S.prof.dirty = true");
      list = [{ id: '2', name: 'Zwei', main: true }];
      await run('profAnew(S.state)');
      eq(run('[S.prof.name, S.prof.dirty, S.prof.chars.map((c) => c.id + c.class)]'), ['Typed', true, ['2Monk']], 'after it');
      run("S.prof.name = 'Anna'; S.prof.chars[0].class = ''; S.prof.chars[0].main = true; S.prof.dirty = false");
      await run('profAnew(S.state)');
      eq(run('[S.prof.name, S.prof.dirty]'), ['Anna', false], 'nothing typed');
    },
    'owner: removing a character leaves one main character, the one chosen here': async () => {
      let list = [{ id: '1', name: 'Eins', main: true }, { id: '2', name: 'Zwei' }, { id: '3', name: 'Drei' }];
      const mains = () => run('S.prof.chars.filter((c) => c.main).map((c) => c.id)');
      await at(srv, 'prof', { 'GET /api/crew/v2/me': () => me('a1', 'Anna', { characters: list }) });
      await until(() => run('!!S.prof'), 'the profile');
      run('S.prof.chars.forEach((c) => { c.main = c.id === "3"; }); S.prof.dirty = true');
      list = [{ id: '2', name: 'Zwei', main: true }, { id: '3', name: 'Drei' }];
      await run('profAnew(S.state)');
      eq([mains(), run('S.prof.dirty')], [['3'], true], 'chosen here');
      run("S.prof = null"); await run('loadProfile(S.state)');
      run("S.prof.chars[1].build_url = 'https://x'; S.prof.dirty = true");
      list = [{ id: '3', name: 'Drei', main: true }];
      await run('profAnew(S.state)');
      eq(mains(), ['3'], 'chosen by the server');
    },
    'owner: the name of the profile is shown, not the one from Discord': async () => {
      await at({ ...srv, discord: { id: '1', name: 'DiscordName' } });
      ok(look().includes('Anna') && !look().includes('DiscordName'), look().slice(0, 200));
      await at({ p2p: { on: true, running: true, crew: 'Wölfe', me: 'n1', players: [], profile: { name: 'Here' } }, me: me('a1', 'There'), discord: { id: '1', name: 'DiscordName' } });
      ok(look().includes('Here') && !look().includes('There') && !look().includes('DiscordName'), look().slice(0, 200));
    },

    // ── live ──
    'live: a switch with the focus does not hold changes back': async () => {
      await at(srv);
      const drawnWith = async (tag, attrs) => {
        const e = doc.createElement(tag);
        for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
        doc.body.append(e); e.focus();
        const before = run('drawn');
        app.changes++;
        await poll();
        await wait(20);
        e.remove(); doc.activeElement = doc.body;
        return run('drawn') > before;
      };
      eq([await drawnWith('input', { type: 'checkbox' }), await drawnWith('input', { readonly: '' }), await drawnWith('input', { type: 'range' })], [true, true, true], 'switch, read-only field, slider let go');
      eq([await drawnWith('input', {}), await drawnWith('textarea', {}), await drawnWith('select', {})], [false, false, false], 'field, long field, list');
    },
    'live: joined with Enter, the field lets go': async () => {
      await at({ ...srv, me: me('a1', 'Anna', { crew: null }) }, 'crew');
      run("S.join = { jpick: 'join', jcode: 'AAAA-BBBB-CCCC-DDDD' }");
      await run('refresh()');
      byId('jccode').focus();
      const b = byId('jccode').parentElement.querySelector('button');
      await b.click();
      eq([doc.activeElement === doc.body, run('S.join.jcode')], [true, ''], 'focus gone, code');
    },
    'live: a form is sent once however often Enter is pressed': async () => {
      let n = 0, done;
      const f = run('form')(() => { n++; return new Promise((r) => { done = r; }); });
      const e = { preventDefault() {} };
      const p = f.onsubmit(e);
      await f.onsubmit(e);
      eq(n, 1, 'sent');
      done();
      await p;
      f.onsubmit(e);
      eq(n, 2, 'after the answer');
    },

    // ── rest ──
    'rest: a picture that did not come is tried again, three times': async () => {
      await at(srv);
      const tries = async () => { app.pics = 0; app.answers['GET /api/crew/x.png'] = () => { app.pics++; return { status: 502, data: {} }; }; run("crewPic('/x.png', 'Anna'); crewPic('/x.png', 'Anna')"); await wait(20); return app.pics > 0; };
      const seen = [await tries(), await tries()];
      for (let i = 0; i < 3; i++) { ahead(31000); seen.push(await tries()); }
      eq(seen, [true, false, true, true, false], 'asked');
    },
    'overview: the picture shows the higher level of the game log and the profile': async () => {
      const level = async (log, prof) => {
        const mine = me('a1', 'Anna', { characters: [{ id: 'k1', name: 'Kaikai', class: 'Titan', level: prof, main: true }] });
        await at({ ...srv, me: mine, last_char: { name: 'kaikai', class: 'Warrior', level: log } }, 'ueb', { 'GET /api/crew/v2/me': mine });
        await until(() => doc.querySelector('.lv'), 'the level at the picture');
        return doc.querySelector('.lv').textContent;
      };
      eq(await level(2, 41), '41', 'an old log beside the profile');
      eq(await level(42, 41), '42', 'a level-up the profile does not know yet');
    },
    'rest: the open overview does not keep the app awake': async () => {
      await at(srv);
      const profiles = () => asked('GET', '/api/crew/v2/me').length;
      app.answers['GET /api/crew/v2/me'] = me('a1', 'Anna');
      ahead(61000); await run('refresh()'); await wait(20);
      eq(profiles(), 0, 'asked at rest');
      app.state = { ...app.state, game: { known: true, running: true } };
      ahead(61000); await run('refresh()'); await wait(20);
      eq(profiles(), 1, 'asked while playing');
      app.state = { ...app.state, game: { known: true, running: false } };
      ahead(5000); await run('refresh()'); await wait(20);
      eq(profiles(), 2, 'asked once when the game has ended');
      ahead(61000); await run('refresh()'); await wait(20);
      eq(profiles(), 2, 'and no more');
    },

    // ── notes ──
    'notes: "still missing" goes when the character is added, and never comes for one put away': async () => {
      const has = () => run('standNow(S.state)').some((x) => x.key === 'nochar');
      const none = me('a1', 'Anna', { characters: [] });
      await at({ ...srv, me: none, log_file: 'Client.txt', last_char: { name: 'Kai' }, char_seen: [] }, 'crew');
      run(`S.bannerMe = ${JSON.stringify(none)}`);
      ok(has(), 'the note is missing');
      app.answers['GET /api/crew/v2/me'] = none;
      run("S.prof = { chars: [{ id: '', name: 'Kai', class: '', main: true }] }");
      await run('saveChars(S.state)');
      ok(!has(), 'still there on the other pages');
      run(`S.bannerMe = ${JSON.stringify(none)}`);
      app.state = { ...app.state, char_seen: ['kai'] };
      await run('refresh()');
      ok(!has(), 'a second note for one put away');
    },
    'notes: out of a server\'s crew is no news in another one': async () => {
      const out = me('a1', 'Anna', { crew: null, crew_out: { name: 'Alt', why: 'removed' } });
      const has = () => run('standNotes(S.state)').some((x) => x.key === 'out:Alt');
      await at({ ...srv, me: out });
      eq(has(), true, 'at the server');
      await at({ ...srv, me: out, p2p: { on: true, running: true, crew: 'Wölfe', me: 'n1', players: [], addr: 'x' } });
      eq(has(), false, 'in a crew without one');
    },
    'notes: solo that is just starting is no fault': async () => {
      const errs = () => run('standNotes(S.state)').filter((x) => x.key.startsWith('err:')).length;
      await at({ solo: { on: true, running: false, busy: true }, error: 'server.unreachable' });
      eq(errs(), 0, 'while it starts');
      await at({ solo: { on: true, running: false, busy: false }, error: 'server.unreachable' });
      eq(errs(), 1, 'when it does not run');
    },
    'media: the creator deletes a whole playlist at once, and is asked first': async () => {
      let files = ['01-a', '02-b', '03-c'].map((name, i) => ({ id: 'f' + i, slot: 'streak:Mine', kind: 'sound', name, created: 1 })), refuse = '';
      const role = 'creator';
      const media = () => ({ media: files, standard: { out: [] }, themes: [{ group: 'deaths', prefix: 'streak', lists: [] }], used: 1, limits: {} });
      await at({ ...srv, me: me('a1', 'Anna', { crew: { id: 'c1', name: 'Crew', role } }) }, 'med', { 'GET /api/crew/v2/crew/media': media, 'GET /api/crew/v2/crew/lines': { themes: {} },
        'GET /api/crew/v2/crew': () => ({ crew: { id: 'c1', name: 'Crew', my_role: role } }), 'GET /api/std': { lists: [], files: {} },
        'POST /api/crew/v2/crew/media/delete': (b) => { if (b.id === refuse) return { status: 429, data: { error: 'rate.limited' } }; files = files.filter((m) => m.id !== b.id); return { ok: true }; } });
      const open = async () => { run("S.medTab = 'sounds'; S.medOpen = { sounds: 'streak', gifs: '', lines: '' }; S.medIn = { streak: 'streak:Mine' }"); await run('refresh(true)'); };
      await until(() => run('!!S.med && !S.medLoading'), 'the media');
      await open();
      const drop = () => button(T('media.drop_list'), doc.getElementById('main')), gone = () => asked('POST', '/api/crew/v2/crew/media/delete').map((c) => c[2].id);
      drop().click();
      await until(() => doc.querySelector('.dlg'), 'asks first');
      ok(doc.querySelector('.dlg').textContent.includes(T('media.drop_text', { n: 3 })), 'how many files go');
      eq(gone(), [], 'nothing before the answer');
      doc.querySelectorAll('.dlg button').find((b) => b.textContent === T('ui.cancel')).click();
      await wait(300);
      eq(gone(), [], 'called off');
      refuse = 'f2';
      drop().click();
      await until(() => doc.querySelector('.dlg'), 'asks again');
      doc.querySelectorAll('.dlg button').find((b) => b.textContent === T('media.drop_list')).click();
      await until(() => said().includes(T('media.drop_partly', { n: 2, of: 3 })), 'says how far it came');
      eq(files.length, 1, 'the one refused is still there');
      refuse = '';
      await wait(300);
      await open();
      drop().click();
      await until(() => doc.querySelector('.dlg'), 'the rest');
      doc.querySelectorAll('.dlg button').find((b) => b.textContent === T('media.drop_list')).click();
      await until(() => said().includes(T('media.drop_done', { name: 'Mine' })), 'done');
      eq([files.length, gone()], [0, ['f0', 'f1', 'f2', 'f2']], 'all of it');
    },
    'media: only the creator has the page': async () => {
      const has = () => doc.querySelectorAll('.anav button').some((b) => b.textContent === T('crew.tab_media')), as = (role) => ({ ...srv, me: me('a1', 'Anna', { crew: { id: 'c1', name: 'Crew', role } }) });
      const show = async (state) => { app.state = { ...app.state, ...state }; await run('refresh()'); return [has(), run('S.ap')]; };
      await at(as('member'), 'med');
      eq([has(), run('S.ap')], [false, 'ueb'], 'a member');
      eq(await show(as('creator')), [true, 'ueb'], 'made the creator');
      run("S.ap = 'med'");
      eq(await show({ me: undefined, error: 'server.unreachable' }), [true, 'med'], 'no answer for a moment: it stays');
      eq(await show({ ...as('member'), error: '' }), [false, 'ueb'], 'the crew was handed over');
      eq(await show({ me: undefined }), [false, 'ueb'], 'and not back without an answer');
      eq(await show({ server: '', logged_in: false, p2p: { on: true, crew: 'X', creator: true } }), [true, 'ueb'], 'without a server');
      eq(await show({ p2p: { on: true, crew: 'X', creator: false } }), [false, 'ueb'], 'a member there');
      eq(await show({ p2p: {}, solo: { on: true, running: true } }), [true, 'ueb'], 'alone');
    },
    'notes: solo that never starts can be put away, and the page stays': async () => {
      const solo = (busy) => { app.state = { ...app.state, solo: { on: true, running: false, busy } }; return run('refresh()'); };
      await at({ solo: { on: true, running: false, busy: false }, error: 'solo.start' }, 'med');
      run("S.standOff = { 'err:solo.start': true }");
      await solo(true); // tried once more
      eq(run('S.ap'), 'med', 'the page');
      await solo(false);
      eq(run('standNow(S.state)').length, 0, 'the note is back');
      app.state = { ...app.state, error: '', solo: { on: true, running: true } };
      await run('refresh()');
      eq(run('Object.keys(S.standOff)').length, 0, 'over: the next time it is news again');
    },
    'notes: the log\'s progress goes on beside an error': async () => {
      await at({ log_read: { busy: true, done: 1, total: 10 }, error: 'network' });
      app.state = { ...app.state, log_read: { busy: true, done: 7, total: 10 } };
      await run('logTick()');
      eq(run('S.state.log_read.done'), 7, 'done');
      app.state = { ...app.state, log_read: {} };
      await run('refresh()');
    },
    'notes: whether the standard sounds play is asked again after no answer': async () => {
      await at(srv);
      const ask = async () => { run('stdAsk(S.state)'); await wait(20); };
      app.answers['GET /api/crew/v2/crew'] = { status: 502, data: {} };
      await ask();
      app.answers['GET /api/crew/v2/crew'] = { crew: { id: 'c1', std_off: ['sounds'] } };
      await ask();
      eq(asked('GET', '/api/crew/v2/crew').length, 2, 'asked');
      run('S.stdSig = undefined');
      app.answers['GET /api/crew/v2/crew'] = { status: 502, data: {} };
      for (let i = 0; i < 6; i++) await ask();
      eq(asked('GET', '/api/crew/v2/crew').length, 5, 'asked in vain, but not for ever');
    },
    'notes: a blocked crew says so on the stream page': async () => {
      await at(srv, 'teil');
      app.answers['GET /api/crew/v2/crew'] = { crew: { id: 'c1', name: 'Crew', blocked: true, my_role: 'member', members: [] } };
      await run('refresh()');
      await until(() => look().includes(T('err.crew.blocked')), 'the reason');
    },
    // ── dialogs ──
    'dialogs: a report names nobody, and the way to the developer is a button in it': async () => {
      await at({ ...srv, support: true });
      run('void bugDialog()');
      await until(() => doc.querySelector('.dlg.on'), 'the dialog');
      button(T('bug.contact')).click();
      await until(() => asked('POST', '/api/open-support').length === 1, 'the invitation');
      eq(!!doc.querySelector('.dlg.on'), true, 'what was typed is gone');
      doc.querySelector('.dlg .close').click();
      await until(() => !doc.querySelector('.dlg'), 'closed');
    },
    'dialogs: Esc closes and Tab stays, wherever the focus is': async () => {
      await at(srv);
      const open = { privacy: 'privacyDialog()', numbers: 'numbersDialog()', bug: 'bugDialog()', question: "dialog({ title: 'x', text: 'y' })", giphy: "medGiphyLink(S.state, { kind: 'gif' }, new Set())" };
      for (const [name, start] of Object.entries(open)) {
        const dlg = () => doc.querySelector('.dlg.on');
        const p = run('void ' + start) || (await until(dlg, name), dlg());
        eq(p.getAttribute('tabindex'), '-1', name + ': a click on its text stays in it');
        const inside = () => p.contains(doc.activeElement) && doc.activeElement !== p;
        doc.activeElement = doc.body;
        press('Tab');
        eq(inside(), true, name + ': Tab brings the focus back');
        const seen = new Set();
        for (let i = 0; i < 30; i++) { press('Tab'); if (!inside()) throw new Error(name + ': Tab left it'); seen.add(doc.activeElement); }
        eq(seen.has(p.querySelector('.close')), true, name + ': Tab comes to ✕');
        const first = doc.activeElement;
        press('Tab'); press('Tab', { shiftKey: true });
        eq(doc.activeElement === first, true, name + ': and back');
        doc.activeElement = doc.body;
        press('Escape');
        eq(!!dlg(), false, name + ': still there after Esc');
        await until(() => !p.isConnected, 'the end of ' + name);
      }
    },
    'dialogs: Esc closes only the one on top, a held key no second one': async () => {
      await at(srv);
      run("void privacyDialog()"); await until(() => doc.querySelector('.dsg.on'), 'the first');
      run("void dialog({ title: 'x', text: 'y' })"); await until(() => doc.querySelectorAll('.dlg.on').length === 2, 'the second');
      press('Escape'); press('Escape', { repeat: true });
      eq([doc.querySelectorAll('.dlg.on').length, !!doc.querySelector('.dsg.on')], [1, true], 'left');
      press('Escape');
      eq(doc.querySelectorAll('.dlg.on').length, 0, 'left after the second press');
    },
    'dialogs: the arrow keys scroll the text, and the recording of a key keeps its Esc': async () => {
      await at(srv);
      run("void privacyDialog()"); await until(() => doc.querySelector('.dsg.on'), 'the dialog');
      doc.activeElement = doc.querySelector('.dsg');
      eq(press('ArrowDown').defaultPrevented, false, 'taken from the browser');
      eq(doc.activeElement === doc.querySelector('.dsg .db'), true, 'the text has the focus');
      run("S.recKey = 'overlay'");
      press('Escape');
      eq([run('S.recKey'), !!doc.querySelector('.dsg.on')], ['', true], 'the recording ends, the dialog stays');
      press('Escape');
      eq(!!doc.querySelector('.dsg.on'), false, 'then the dialog');
    },
    'dialogs: the dashboard has the same, and none is without it': async () => {
      const page = file('app.js'), dash = file('../../../server/web/app.js');
      const cut = (s) => s.slice(s.indexOf('// dlgKeys gives'), s.indexOf('}', s.indexOf('if (to.tagName')));
      eq(cut(dash) === cut(page) && cut(page).length > 500, true, 'the same keys');
      const n = (s, re) => (s.match(re) || []).length;
      for (const s of [page, dash]) eq(n(s, /^ *dlgKeys\(/gm), n(s, /h\((?:'div'|'aside'), \{ class: (?:danger \? )?'(?:dlg|panel)[ ']/g), 'every one has its keys');
    },

    // ── the tools (29.12.) ──
    'tools: each opens its window, and the status says what Discord shows': async () => {
      const opened = [];
      let conn = '';
      await at({ onboarded: true, overlay: true, discord_status: false, overlay_look: { keys: { item: 'Shift+F7', craft: 'F3' } } }, 'werk', {
        'POST /api/tools/open': (b) => { opened.push(b.tool); return { ok: true }; },
        'POST /api/settings': (b) => { app.state = { ...app.state, ...b }; return { ok: true }; },
        'GET /api/status': () => ({ game: true, conn, lines: ['Titan, Level 87', 'Clearfell'] }),
      });
      for (const k of ['item', 'craft']) ok(run(`keyName('${k}')`) && look().includes(run(`keyName('${k}')`)), 'the key to press');
      for (const k of ['prices', 'item', 'craft']) [...doc.querySelectorAll('button')].find((b) => b.getAttribute('aria-label') === T('tools.open') + ': ' + T('tools.' + k)).click();
      await until(() => opened.length === 3, 'three windows');
      eq(opened, ['prices', 'item', 'craft'], 'which');
      app.state = { ...app.state, overlay: true, copy_card: true };
      await run('refresh()');
      ok(look().includes(T('tools.item_auto')) && look().includes(T('tools.copy_hint')), 'copying alone shows the card, and that can be switched off');
      const button = () => [...doc.querySelectorAll('button')].filter((b) => (b.getAttribute('aria-label') || '').startsWith(T('tools.key_none')));
      ok(button().length === 2, 'both keys are set and can be taken away');
      app.state = { ...app.state, overlay_look: { keys: {} } };
      await run('refresh()');
      ok(button().length === 0, 'no key: nothing to remove');
      app.state = { ...app.state, overlay: false };
      ok(!look().includes(T('tools.status_shown')), 'switched off it says nothing');
      app.state = { ...app.state, discord_status: true };
      await run('refresh()');
      await until(() => look().includes(T('tools.status_conn')), 'not connected yet');
      conn = 'on';
      await run('refresh()'); // the news comes right after the first question: it is asked again, not forgotten
      await until(() => look().includes('Titan, Level 87 · Clearfell') && look().includes(T('tools.status_shown')), 'what Discord shows');
      app.state = { ...app.state, watcher: true };
      await run('refresh()');
      ok(look().includes(T('tools.status_watch')), 'who only watches has no status');
      app.state = { ...app.state, overlay_look: { keys: { item: '', glance: '' } } }; // the player's own key was there first
      await run('refresh()');
      ok(look().includes(T(app.state.overlay ? 'tools.item_nokey' : 'tools.item_noover')) && !look().includes('–'), 'what has to be switched on for the card');
      app.state = { ...app.state, overlay: true, copy_card: false, overlay_look: { hidden: true, keys: { item: 'F7' } } };
      await run('refresh()');
      ok(look().includes(T('tools.item_noover')) && look().includes(T('tools.craft_noover')) && !look().includes(T('tools.item_nokey')), 'hidden: the switch below would not help');
    },

    'crafting: what belongs together is written in one unit, which stays beside its number': () => {
      const box = vm.createContext({ t: (k, v) => T(k, v) });
      vm.runInContext(file('craftwords.js') + ';this.column = craftColumn; this.of = craftOf', box);
      const ex = box.column(180, 300, 'en'), div = box.column(3000, 300, 'en'), plain = (l) => l.map((x) => x.replaceAll('\u00a0', ' '));
      eq(plain([ex(486), ex(486, true), ex(1500), ex(0.4), ex(0)]), ['490 Ex', '486 Ex', '1,500 Ex', 'under 1 Ex', '0 Ex'], 'exalted, also above a divine');
      eq(plain([div(3000), div(486, true), div(195), div(15)]), ['10 Div', '1.62 Div', '0.65 Div', '15 Ex'], 'divine, but never 0 Div');
      ok(ex(486).includes('\u00a0'), 'no line ends between them');
      eq(plain([box.of(ex(60, true), ex(200, true)), box.of(div(15, true), div(1500, true)), box.of(div(0, true), div(1500, true)), box.of(ex(0.4, true), ex(200, true))]),
        ['60 of 200 Ex', '15 Ex of 5 Div', '0 of 5 Div', 'under 1 of 200 Ex'], 'the unit once');
    },
    'crafting: after a click the first line says what it did': () => {
      const box = vm.createContext({ t: (k, v) => T(k, v), S: { lang: 'en' } });
      vm.runInContext(file('craftwords.js') + ';this.news = craftNews; this.hands = craftHands; this.times = craftTimes; this.rare = craftRare; this.much = craftTooMuch; this.column = craftColumn', box);
      const lines = [{ text: 'Life', goal: true }, { text: 'Mana' }, { text: 'Cold', fractured: true, stays: true }], goals = [{ text: '+(26-30)% to Cold Resistance' }];
      const say = (news) => box.news({ news, goals, item: { lines } });
      eq(say(), null, 'another item is no news');
      eq(say({ same: true })[1], T('craft.news_same'), 'nothing happened');
      eq(say({ gained: [0] }), ['gut', T('craft.news_hit'), 'Life'], 'a hit');
      eq(say({ gained: [1], lost: [{ text: 'Rage' }] }), ['', T('craft.news_miss'), T('craft.news_new') + ' Mana · ' + T('craft.news_gone') + ' Rage'], 'not this time');
      eq(say({ gained: [1], prep: true })[1], T('craft.news_prep'), 'a click that was only there to prepare misses nothing');
      eq(say({ lost: [{ text: 'Rage' }] }), ['vor', T('craft.news_gone'), 'Rage'], 'taken off as planned');
      eq(say({ fixed: [0] }), ['gut', T('craft.news_fixed'), 'Life'], 'the wanted one is fractured');
      const well = (news) => box.news({ news, item: { lines: [{ text: '?', hidden: true }] } });
      eq(well({ gained: [0] })[1], T('craft.news_well'), 'hidden: to the Well of Souls');
      eq(well({ gained: [0], lost: [{ text: 'Rage', goal: true }] }), ['weg', T('craft.news_lost'), 'Rage. ' + T('craft.news_well')], 'and a goal went for it');
      eq(say({ gained: [0, 1], lost: [{ text: 'Speed', goal: true }] })[0], 'weg', 'a goal lost counts more than one won');
      ok(say({ fixed: [2] })[2].includes('Cold'), 'fractured');
      const c = { item: { lines, level: 82 }, goals }, hands = (x, now) => box.hands(c, { names: ['Orb'], ...x }, now).map((l) => l.join(' ')).join(' | ');
      ok(hands({ do: 'exalt', names: ['Orb', 'Omen A', 'Omen B'], omens: ['two', 'suffix'] }).startsWith(T('craft.h_omen', { name: 'Omen A' }) + ' ' + T('craft.h_omen_text') + ' ' + T('craft.om_two')), 'the omens come first');
      ok(hands({ do: 'chaos', names: ['Orb', 'Omen A'], omens: ['suffix'] }).includes(T('craft.om_suffix')) && hands({ do: 'exalt', names: ['Orb', 'Omen A'], omens: ['suffix'] }).includes(T('craft.om_suffix_add')), 'an omen for one side: what goes with one orb comes with another');
      const forge = hands({ do: 'forge', count: 2 }, true);
      ok(forge.includes('2 × Orb') && forge.includes('Mana') && !forge.includes('Life') && !forge.includes('Cold'), 'forgemarks: which lines go, and no goal');
      ok(hands({ do: 'bone', gets: [0] }).includes(T('craft.least', { text: '+26% to Cold Resistance' })), 'what to take at the Well of Souls');
      const x = { do: 'exalt', names: ['Orb'], times: 64 };
      eq(box.times(x), T('craft.times', { n: 64 }), 'how often it is used');
      eq([[0.1, 1, true], [0.1, 1], [0.1, 8, true], [0.1, 0.4, true]].map(([hit, times, again]) => box.rare({ hit, times, again })), [true, false, false, false], 'few clicks that rarely hit are explained where the same click goes on and on');
      const much = (price, spent, limit, first) => box.much(price, spent, limit, box.column(first, 350, 'en'), 350, 'en').replace(/\u00a0/g, ' ');
      eq(much(183, 59.5, 196, 1000), T('craft.over_text', { cost: '0.53 Div', rest: '0.39', limit: '0.56 Div' }), 'over the limit: all in one unit');
      eq(much(40.2, 160, 200, 300), T('craft.over_text', { cost: '41 Ex', rest: '40', limit: '200 Ex' }), 'and never two amounts that read the same');
      eq(much(2, 700, 700, 1000), T('craft.over_text', { cost: '2 Ex', rest: '0', limit: '700 Ex' }), 'an amount too small for divine orbs');
    },
    'window "Crafting": one step at a time, and nothing but the item decides which': async () => {
      const goal = (id, more) => ({ id, text: '+(20-30) to ' + id, tier: 2, of: 3, ...more });
      const line = (id, more) => ({ id, text: '+25 to ' + id, tier: 2, of: 3, ...more });
      const tiers = (id) => [1, 2, 3].map((n) => ({ id: n === 2 ? id : id + n, text: `+(${n}0-${n}5) to ` + id, level: n === 1 ? 90 : 10 }));
      const choices = [{ tiers: tiers('Life'), find: 'life', tags: ['life'] }, { tiers: tiers('Mana'), find: 'mana', tags: ['mana'] }, { tiers: tiers('Cold'), find: 'cold', suffix: true, tags: ['resistance'], not: 'Fire' }, { tiers: tiers('Fire'), find: 'fire', suffix: true, tags: ['resistance'] }];
      const step = { do: 'exalt', names: ['Orb'], price: 2 }, stage = (more) => ({ ...step, hit: 0.2, gets: [1], wins: 1, have: 2, times: 5, ...more });
      const way = (kind, more) => ({ kind, next: step, hit: [0.1, 0.2, 0.3], lose: 0, mean: [40, 50, 60], works: 1, steps: 20, half: 40, bad: 90, news: 3, costs: Array.from({ length: 51 }, (_, i) => i * 3), buy: [{ name: 'Orb', times: 5, price: 2 }], path: [stage({ else: { do: 'new', names: ['Boots'], price: 1 } })], ...more });
      const item = { base: 'Boots', kind: 'Boots', class: 'Boots', name: 'Sol Trail', level: 82, rarity: 2, slots: [3, 3], free: [2, 2], lines: [line('Life'), line('Cold', { suffix: true })] };
      const base = { key: 'F3', overlay: true, recent: [], limit: 0, spent: 0, new: 1, way: 'best', div: 300, hour: 0, league: 'X' };
      let d = { ...base, recent: [{ base: 'Ring', name: 'Ring', class: 'Rings', goals: 2, spent: 5 }] };
      const known = { ...base, item: { ...item, lines: [line('Life', { goal: true }), line('Cold', { suffix: true, bad: true })] }, goals: [goal('Life', { have: 0 }), goal('Fire', { suffix: true })], ways: [way('best', { fresh: [stage({ do: 'magic', have: 1 }), stage()] }), way('safe', { fresh: [stage()] })] };
      app.answers = { 'GET /api/craft': () => d, 'GET /api/craft/choices': () => ({ choices }), 'POST /api/craft': () => d };
      app.calls.length = 0;
      const win = await tool('craft'), all = () => doc.body.querySelectorAll('button'), b = (k) => all().find((x) => x.getAttribute('data-k') === k), now = () => all().find((x) => x.getAttribute('aria-current') === 'step').getAttribute('data-k');
      const sent = () => { const l = asked('POST', '/api/craft'); return l.length ? l[l.length - 1][2] : null; };
      await until(() => b('step 1'), 'the bar');
      eq([now(), ...[2, 3, 4].map((n) => b('step ' + n).disabled), !!b('step 5')], ['step 1', true, true, true, false], 'without an item: the first');
      ok(b('base Ring'), 'what was worked on last');
      d = { ...base, item, goals: [], err: 'goals' };
      await win.poll();
      await until(() => now() === 'step 2' && b('mod Life1'), 'an item without goals: the second');
      ok(b('step 3').disabled, 'no plan without a goal');
      await b('keep Life').click();
      eq(sent(), { goals: ['Life'] }, 'kept as it is');
      ok(b('mod Cold1') && b('mod Life1') && b('mod Mana1'), 'prefixes and suffixes are in one list');
      const kind = (k) => b('kind ' + k).click();
      await kind('resist');
      ok(b('mod Cold1') && !b('mod Life1') && look().includes(T('craft.none_here')) && b('kind resist').getAttribute('aria-pressed') === 'true', 'a filter is to be seen, and a side with nothing for it stays');
      await b('add p1').click();
      ok(b('mod Life1') && b('kind ').getAttribute('aria-pressed') === 'true', 'a free place shows what fits there, without the filter');
      // A goal more while choosing: the page stays where it is.
      d = { ...known, item };
      await win.poll();
      await wait(20);
      eq(now(), 'step 2', 'a goal chosen does not leave the page');
      ok(look().includes(T('craft.n_clicks', { n: 20 })), 'what it costs is there at once');
      ok(b('mod Fire1').getAttribute('aria-pressed') === 'true' && b('mod Life1') && b('mod Mana1'), 'what is chosen stays in its place, and so does the rest');
      const wanted = d.goals.map((g) => g.id);
      await b('mod Fire1').click();
      eq(sent(), { goals: wanted.filter((id) => id !== 'Fire') }, 'pressed again it is taken back');
      ok(b('mod Cold1').disabled && look().includes(T('craft.why_not', { name: '+(20-30) to Fire'.replace('(20-30)', '20–30') })), 'what does not go together cannot be chosen, and why');
      ok(!b('go'), 'the bar at the top is the only way on');
      ok(look().includes(T('craft.or_buy_text', { cost: '50\u00a0Ex' })) && b('trade'), 'from which price on a finished one is the better deal');
      await b('step 3').click();
      eq(now(), 'step 3', 'the plan');
      ok(look().includes(T('craft.b_half')) && look().includes('Orb') && look().includes(T('craft.at_exchange')), 'what to buy lies below it');
      ok(b('pin'), 'it can be pinned from there');
      d = { ...known, item: { ...item, base: 'Ring', kind: 'Ring', lines: known.item.lines }, news: { gained: [0] }, way: 'safe' };
      await win.poll();
      await until(() => now() === 'step 2', 'another item: what is wanted on it comes first, also with goals from before');
      ok(b('pin') && !look().includes(T('craft.news_hit')), 'and it can be pinned there');
      await b('step 3').click();
      ok(look().includes(T('craft.news_hit')), 'the plan says what happened');
      ok(look().includes(T('craft.b_new')) && look().includes(T('craft.fresh')), 'and if it fails: the way with a new one');
      d = { ...d, ways: [way('best')] };
      await win.poll();
      await until(() => look().includes(T('craft.no_safe')), 'the way without risk is gone: it says so');
      await b('alone').click();
      eq(sent(), { alone: true }, 'only this one');
      d = { ...d, new: -1, limit: 10, spent: 9, ways: [way('best', { news: 0 })] };
      await win.poll();
      await until(() => look().includes(T('craft.alone')), 'said');
      ok(look().includes(T(d.new < 0 ? 'craft.w_cheap_this' : 'craft.w_cheap')), 'why this way, without opening anything: the only one is the cheapest');
      const plain = d;
      d = { ...d, item: { ...d.item, lines: [line('Life', { goal: true, fractured: true }), line('Cold', { suffix: true, bad: true })] }, ways: [way('best', { news: 0 }), way('cheap', { news: 0 })] };
      await win.poll();
      await until(() => look().includes(T('craft.alone_fixed')), 'fractured: why it goes on with this one');
      ok(look().includes(T('craft.w_best')) && look().includes(T('craft.w_fixed', { name: d.item.lines[0].text })), 'and why this way');
      d = plain;
      await win.poll();
      await until(() => !look().includes(T('craft.alone_fixed')), 'as before');
      ok(look().includes(T('craft.over')), 'and the limit');

      // The way starts on a new item: what the old one has is no step done.
      ok(look().includes(T('craft.on_it')), 'what is there, on a way that goes on with it');
      const before = d, fresh = { do: 'new', names: ['Boots'], price: 1, hit: 1, times: 1, have: 0 };
      d = { ...d, ways: [way('best', { next: fresh, path: [fresh, ...way('best').path] })] };
      await win.poll();
      await until(() => look().includes(T('craft.old_stays', { n: d.goals.filter((g) => g.have !== undefined).length, of: d.goals.length })), 'it says so');
      ok(!look().includes(T('craft.on_it')), 'and nothing is ticked off');
      d = before;
      await win.poll();
      await until(() => look().includes(T('craft.on_it')), 'back on the way before');

      // A step can be ticked off without copying the item, and the tick taken back; the steps before go with it.
      const two = { ...d, at: '7 best', ways: [way('best', { path: [stage(), stage({ do: 'annul', names: ['Annul'], hit: 1 })] })] }, box = (i) => doc.body.querySelectorAll('input').find((x) => x.getAttribute('data-k') === 'tick ' + i);
      const on = (i) => !!box(i) && box(i).getAttribute('checked') !== null, press2 = (i) => { app.calls.length = 0; box(i).onchange(); return sent(); };
      d = two;
      await win.poll();
      await until(() => win.run('K.d.at') === '7 best' && box(0) && !box(1), 'only the step of now has a box');
      ok(look().includes(T('craft.tick_ok')) && !on(0), 'one that can fail asks whether it worked');
      eq(press2(0), { ticks: 1, at: '7 best' }, 'ticked off');
      d = { ...two, ticks: 1 };
      // The window on a Mac goes to the top when a long page is drawn anew.
      win.run(`var went = [], forgets = document.getElementById('main'), fills = forgets.replaceChildren; window.scrollY = 400;
        forgets.replaceChildren = (...x) => { fills.apply(forgets, x); window.scrollY = 0; }; scrollTo = (o) => { went.push(o.top + ' ' + o.behavior); window.scrollY = o.top; }`);
      await win.poll();
      await until(() => on(0), 'drawn anew');
      eq(win.run('delete forgets.replaceChildren; went[0] + "|" + window.scrollY'), '400 instant|400', 'the page stays where it was read');
      win.run('window.scrollY = 0');
      await until(() => on(0) && box(1) && !on(1), 'on to the next one');
      ok(look().includes(T('craft.ticked')) && look().includes(T('craft.tick') + T('craft.tick_text')), 'who said so, and this one always works');
      ok(look().includes(T('craft.n_cost_copy')), 'the costs are from the last copy on');
      let stopped = 0;
      const twice = { preventDefault: () => { stopped++; } };
      box(1).onclick(twice); box(0).onclick(twice);
      eq(stopped, 1, 'a double click ticks off one step only');
      eq([press2(0), press2(1)], [{ ticks: 0, at: '7 best' }, { ticks: 2, at: '7 best' }], 'taken back, or on');
      d = { ...two, ticks: 1, wait: true, ways: undefined };
      await win.poll();
      await until(() => box(1) && box(1).getAttribute('disabled') !== null, 'worked out anew: the ticks stay, and none is set meanwhile');
      ok(on(0), 'still ticked off');
      d = { ...two, ticks: 2 };
      await win.poll();
      await until(() => look().includes(T('craft.ticked_all_text')), 'all of them: only a copy can tell');
      eq([on(0), on(1), !!box(2)], [true, true, false], 'and each can be taken back');
      d = before;
      await win.poll();
      await until(() => box(0) && !on(0), 'without ticks');

      // What is finished is green in the bar; only one part is open at a time.
      ok([1, 2, 3].every((n) => b('step ' + n).textContent.startsWith(String(n)) && !b('step ' + n).classList.contains('fertig')), 'no step is ever ticked off');
      const parts = () => doc.body.querySelectorAll('details').filter((x) => x.getAttribute('data-row') === 'sect'), open = () => parts().filter((x) => x.open).map((x) => x.getAttribute('data-id')), press = (id) => parts().find((x) => x.getAttribute('data-id') === id).querySelector('summary').click();
      const ids = parts().map((x) => x.getAttribute('data-id'));
      ok(ids.length > 2 && !open().length, 'closed at first: ' + ids);
      press(ids[1]); press(ids[ids.length - 1]);
      eq(open(), [ids[ids.length - 1]], 'the one before closes');
      d = { ...d, spent: 8 };
      await win.poll();
      await wait(20);
      eq(open(), [ids[ids.length - 1]], 'and what is open stays open when something new comes');
      press(ids[ids.length - 1]);
      eq(open(), [], 'pressed again: closed');

      // The next answer is being worked out: what the click did is told of the item as it is now, over the plan from before.
      d = { ...d, wait: true, ways: undefined, item: { ...d.item, lines: [line('Life', { goal: true }), line('Rage', { goal: true })] }, news: { gained: [1] }, tries: 0 };
      await win.poll();
      await until(() => look().includes(T('craft.news_hit') + '+25 to Rage'), 'the news of the new line');
      ok(look().includes(T('craft.cost')), 'the plan stays meanwhile');
      // The overlay has it only once the player pins it here; the example cannot be pinned.
      d = { ...known, auto: true };
      await win.poll();
      b('step 3').click();
      await until(() => b('pin') && look().includes(T('craft.pin_text')), 'to be pinned');
      b('pin').click();
      await until(() => sent().pin === true, 'pinned');
      await wait(50); // its answer
      d = { ...d, pin: true };
      await win.poll();
      await until(() => look().includes(T('craft.pinned', { name: 'Boots' })) && b('pin').textContent.includes(T('craft.pin_off')), 'says that it is, and how it goes');
      b('pin').click();
      await until(() => sent().pin === false, 'unpinned');
      await wait(50);
      d = { ...d, auto: false };
      await win.poll();
      await until(() => look().includes(T('craft.pinned_key', { key: 'F3' })), 'copying alone is not enough there');
      d = { ...d, overlay: false };
      await win.poll();
      await until(() => look().includes(T('item.over_off')), 'pinned, but the overlay is off');
      // It has one place in all steps, also with nothing wanted yet. The example says that only the player's own can be pinned.
      d = { ...known, goals: [], err: 'goals', ways: undefined, auto: true, pin: true };
      await win.poll();
      await until(() => now() === 'step 2' && b('pin') && look().includes(T('craft.pinned_goals')), 'pinned without a goal');
      // From the card: "The whole plan" goes to the plan, anything else to what is wanted.
      for (const [go, plan, step] of [[1, true, 3], [2, false, 2], [3, true, 3]]) {
        d = { ...known, auto: true, go, plan };
        await win.poll();
        await until(() => now() === 'step ' + step, 'from the card to step ' + step);
      }
      d = { ...known, auto: true };
      await win.poll();
      await until(() => now() === 'step 2', 'on to what is wanted');
      for (const n of [1, 2, 3]) {
        b('step ' + n).click();
        const bar = doc.body.querySelectorAll('.crpin').filter((x) => x.contains(b('pin')));
        eq([bar.length, all().filter((x) => x.getAttribute('data-k') === 'pin').length], [1, 1], 'pinning in step ' + n);
      }
      // All ways are there, the balanced one chosen until the player chooses.
      d = { ...known, auto: true, way: '', ways: [way('best'), way('cheap'), way('fast')] };
      await win.poll();
      const ways = () => all().filter((x) => /^way /.test(x.getAttribute('data-k') || '')), chosen = () => ways().filter((x) => x.getAttribute('aria-pressed') === 'true').map((x) => x.getAttribute('data-k'));
      await until(() => ways().length === 3, 'nothing to unfold');
      eq(chosen(), ['way best'], 'balanced, unless told otherwise');
      ok(look().includes(T('craft.ways_now')), 'and that it is estimated');
      b('way fast').click();
      await until(() => sent().way === 'fast', 'another one');
      await wait(50);
      d = { ...d, way: 'best' };
      await win.poll();
      await until(() => chosen()[0] === 'way best', 'what was chosen stays');
      d = { ...known, demo: true };
      await win.poll();
      await until(() => !b('pin') && look().includes(T('craft.pin_demo')), 'the example cannot be pinned, and says what can');
      d = { ...known, last: { name: 'Doom Loop', base: 'Ring', rarity: 'rare' } };
      await win.poll();
      b('step 1').click();
      await until(() => b('last') && look().includes('Ring · Doom Loop'), 'the item copied last');
      b('last').click();
      await until(() => sent().last === true, 'taken with one click');
      d = { ...known }; // it asks no more: the next test has the page to itself
      await win.poll();
      await wait(300);
    },
    'window "Crafting" with a build: its pieces, what each modifier more costs, and a budget': async () => {
      const goal = (id, more) => ({ id, text: '+(20-30) to ' + id, tier: 1, of: 1, ...more }), choice = (id, more) => ({ tiers: [{ id, text: '+(20-30) to ' + id, level: 1 }], find: id.toLowerCase(), tags: [], ...more });
      const ids = ['Life', 'Cold', 'Speed', 'Mana'], item = { base: 'Boots', kind: 'Boots', class: 'Boots', name: '', level: 82, rarity: 0, slots: [3, 3], free: [3, 3], lines: [] };
      const way = { kind: 'cheap', next: { do: 'magic', names: ['Dust'], price: 1 }, hit: [0.1, 0.2, 0.3], lose: 0, mean: [40, 50, 60], works: 1, steps: 20, half: 40, bad: 90, news: 3, costs: Array.from({ length: 51 }, (_, i) => i * 3), buy: [{ name: 'Dust', times: 5, price: 1 }], path: [{ do: 'magic', names: ['Dust'], price: 1, hit: 0.2, gets: [0], wins: 1, have: 0, times: 5, miss: [{ do: 'new', names: ['Boots'], price: 1 }], back: 0 }] };
      const base = { overlay: true, auto: true, follow: true, recent: [], limit: 0, spent: 0, new: 1, way: '', div: 400, hour: 0, league: 'X' };
      const piece = (slot, more) => ({ slot, x: 0, base: slot, kind: slot, class: slot, goals: ids.map((id) => ({ id, text: id, tier: 1, of: 1 })), first: 2, cost: { cost: 50, steps: 20, works: 1 }, ...more });
      let d = { ...base }, g = { build: 'My Build', char: '', level: 82, reading: false, copies: true, pieces: [piece('Boots1', { base: 'Boots', kind: 'Boots' }), piece('Helm1', { worn: { item: 'Hat', have: 3, at: 1 } }), piece('Ring1', { goals: [], first: 0, cost: null })] };
      const costs = { Life: 20, Cold: 50, Speed: 300, Mana: 2000 };
      const less = () => ({ wait: false, less: [{ lower: 1, cost: 20, steps: 9, works: 1, goals: [goal('Life'), goal('Cold2')] }, { lower: 2, cost: 19, steps: 9, works: 1, goals: [goal('Life'), goal('Cold3')] }] });
      app.answers = { 'GET /api/craft': () => d, 'GET /api/craft/choices': () => ({ choices: ids.map((id) => choice(id, { build: id, suffix: id === 'Mana' })) }), 'POST /api/craft': () => d, 'GET /api/craft/less': less, 'GET /api/craft/gear': () => g, 'POST /api/craft/gear': () => (g = { ...g, reading: true }),
        'GET /api/craft/ladder': (_, url) => ({ wait: false, rungs: decodeURIComponent(url.split('goals=')[1]).split(',').map((id) => ({ id, cost: costs[id], steps: 1, works: 1 })) }) };
      app.calls.length = 0;
      const win = await tool('craft'), all = () => doc.body.querySelectorAll('button'), b = (k) => all().find((x) => x.getAttribute('data-k') === k), sent = (path = '/api/craft') => { const l = asked('POST', path); return l.length ? l[l.length - 1][2] : null; };
      await until(() => b('piece Boots1 0'), 'the pieces of the build');
      ok(b('piece Boots1 0').textContent.includes(T('craft.g_unread')) && b('piece Boots1 0').textContent.includes(T('craft.about', { cost: '50\u00a0Ex' })), 'not known yet what is worn, and what the first ones cost');
      ok(b('piece Helm1 0').textContent.includes(T('craft.g_have', { n: 3, of: 4 })), 'how much of it is on the worn one');
      ok(!b('piece Ring1 0') && look().includes(T('craft.g_text')), 'a piece without modifiers cannot be taken');
      ok(doc.getElementById('crbase'), 'searching and pasting stay');
      await b('read').click();
      eq(sent('/api/craft/gear'), { read: true }, 'reading in begins');
      await until(() => look().includes(T('craft.r_on', { n: 1, of: 3 })), 'and says how far it is');
      d = { ...d, last: { name: 'Doom Loop', base: 'Ring', rarity: 'rare' } };
      await win.poll();
      ok(!b('last'), 'what was copied last is a piece that is worn: it is in the list');

      // Taken, it asks what is wanted: the build's modifiers in their order, each with the cost up to there.
      d = { ...base, item, goals: [goal('Life'), goal('Cold')], ways: [way] };
      await b('piece Boots1 0').click();
      eq(sent(), { slot: 'Boots1', x: 0, first: ['Life', 'Cold'] }, 'the piece, and its first modifiers where none are known');
      const row = (i) => b('upto ' + i), rows = () => all().filter((x) => /^upto /.test(x.getAttribute('data-k') || '')), press = (x) => x.getAttribute('aria-pressed') === 'true';
      await until(() => rows().length === 4 && row(3).textContent.includes('2,000'), 'four steps with their costs');
      eq(rows().map(press), [true, true, false, false], 'what is chosen');
      ok(row(0).textContent.includes(T('craft.l_only')) && row(2).textContent.includes(T('craft.l_upto')), 'all up to there');
      // A tier lower, where that saves enough; and back.
      await until(() => b('less 1'), 'the cheaper goals');
      ok(b('less 1').textContent.includes('20\u00a0Ex') && b('less 1').textContent.includes('Cold2') && !b('less 2'), 'the cost and what it is; hardly cheaper is no offer');
      await b('less 1').click();
      eq(sent(), { goals: ['Life', 'Cold2'] }, 'taken');
      d = { ...d, goals: [goal('Life'), goal('Cold2')] };
      await win.poll();
      await until(() => b('more again'), 'the way back');
      ok(!b('less 1') || all().indexOf(b('more again')) < all().indexOf(b('less 1')), 'above the offers, which come later');
      await b('more again').click();
      eq(sent(), { goals: ['Life', 'Cold'] }, 'as it was');
      d = { ...d, goals: [goal('Life'), goal('Cold')] };
      await win.poll();
      await until(() => !b('more again'), 'done');
      await row(2).click();
      eq(sent(), { goals: ['Life', 'Cold', 'Speed'] }, 'a row is up to here');
      await row(0).click();
      eq(sent(), { goals: ['Life'] }, 'also back');
      await b('one 0').click();
      eq(sent(), { goals: ['Cold'] }, 'one left out');
      d = { ...d, goals: [goal('Cold')] };
      await win.poll();
      await until(() => row(0).textContent.includes(T('craft.l_skip')), 'said in its row');
      await row(2).click();
      eq(sent(), { goals: ['Cold', 'Speed'] }, 'what was left out stays out');
      await b('one 0').click();
      eq(sent(), { goals: ['Life', 'Cold'] }, 'and can be had back');
      d = { ...d, goals: [goal('Life'), goal('Cold')] };
      await win.poll();
      await until(() => rows().filter(press).length === 2 && row(0).textContent.includes('20'), 'as before');

      // An amount is the limit as well, and chooses what it pays for on average; what is above it is orange.
      await b('budget 100').click();
      eq(sent(), { limit: 100, goals: ['Life', 'Cold'] }, 'two for 100');
      await b('budget 400').click();
      eq(sent(), { limit: 400, goals: ['Life', 'Cold', 'Speed'] }, 'three for a divine orb');
      d = { ...d, limit: 100 };
      await win.poll();
      // While it works something out the app has no prices at hand: the amounts stay as they are.
      const amounts = () => doc.body.querySelectorAll('button').map((x) => x.getAttribute('data-k')).filter((k) => /^budget /.test(k || '')).join();
      await until(() => press(b('budget 100')), 'the limit');
      const same = amounts(), all4 = d;
      d = { ...d, wait: true, div: undefined, ways: undefined };
      await win.poll();
      await wait(20);
      eq(amounts(), same, 'the amounts while it plans');
      d = all4;
      await win.poll();
      const orange = () => rows().map((x) => x.querySelectorAll('.warnt').length);
      await until(() => orange().join() === '0,0,1,1', 'over the budget');
      ok(look().includes(T('craft.l_line')), 'and a line where it ends');
      ok(b('trade') && look().includes(T('craft.or_buy_text', { cost: '50\u00a0Ex' })), 'from which price on to buy it');
      ok(b('way cheap') === undefined || press(b('way cheap')), 'and the way');
      ok(!b('mod Life') && !doc.getElementById('crmods'), 'the long list is folded away');
      doc.body.querySelectorAll('summary').find((x) => x.getAttribute('data-k') === 'more').onclick({ preventDefault() {} });
      ok(doc.getElementById('crmods') && !b('build'), 'and one press opens it, without what the steps above have already');
      // The plan copies only a hit, and says what is clicked without one.
      await b('step 3').click();
      ok(look().includes(T('craft.h_again_hit')) && look().includes(T('craft.b_miss', { list: '' }).slice(0, 12)) && !look().includes(T('craft.h_again')), 'nothing is copied for nothing');
      // Without a build it is the item page of before.
      g = { build: '', pieces: [] };
      d = { ...base };
      await win.poll();
      await until(() => b('step 1') && !b('piece Boots1 0'), 'without a build: search, paste, copy');
      await wait(300);
    },
    'crafting: the simulator shows the chances before a click, and tells the decision from the luck after it': async () => {
      const line = (id, more) => ({ id, text: '+25 to ' + id, tier: 2, of: 3, ...more }), goal = (id, more) => ({ id, text: '+(20-30) to ' + id, tier: 2, of: 3, ...more });
      const item = { base: 'Boots', kind: 'Boots', class: 'Boots', name: 'Sol Trail', level: 82, rarity: 2, slots: [3, 3], free: [2, 2], lines: [line('Life', { goal: true, fractured: true }), line('Cold', { suffix: true })] };
      const way = { kind: 'best', next: { do: 'exalt', names: ['Orb'], price: 2 }, hit: [0.1, 0.2, 0.3], lose: 0, mean: [400, 500, 600], works: 1, steps: 20, half: 400, bad: 900, news: 0, costs: Array.from({ length: 51 }, (_, i) => i * 30), buy: [{ name: 'Orb', times: 5, price: 2 }], path: [{ do: 'exalt', names: ['Orb'], price: 2, hit: 0.2, gets: [1], wins: 1, have: 1, times: 5, cost: 10, left: 0 }] };
      const rank = (names, cost, more) => ({ do: 'exalt', names, price: 2, hit: 0.2, cost, ...more });
      way.ranks = [rank(['Orb'], 500), rank(['Big Orb', 'Omen'], 505, { own: true }), rank(['Chaos'], 700, { do: 'chaos', lose: 0.5, hit: 0.1 })];
      const d = { key: 'F3', overlay: true, recent: [], limit: 0, spent: 0, new: -1, way: 'best', div: 300, hour: 0, league: 'X', brief: true, item, goals: [goal('Life', { have: 0 }), goal('Fire', { suffix: true })], ways: [way], white: { cost: 100, steps: 50, works: 1, news: 12 }, fresh: 1 };
      const tools = [{ do: 'magic', id: 'magic', name: 'Magic Orb', price: 1, why: 'normal' }, { do: 'exalt', id: 'orb', name: 'Orb', price: 2 }, { do: 'chaos', id: 'chaos', name: 'Chaos', price: 5 }];
      const odds = { times: 1, hit: 0.2, lose: 0.25, come: [{ text: '+(20-30) to Fire', suffix: true, p: 0.3, goal: 0.2, tiers: [{ tier: 2, text: 'second', p: 0.2, level: 10, goal: true }, { tier: 3, text: 'third', p: 0.1, level: 1 }], find: 'fire' }, { text: '+(20-30) to Mana', p: 0.7, tiers: [{ tier: 1, text: 'first', p: 0.7, level: 1 }], find: 'mana' }] };
      let sim = { base: 'Boots', kind: 'Boots', level: 82, rarity: 2, free: [2, 2], slots: [3, 3], own: true, spent: 0, clicks: 0, div: 300, goals: 2, best: 0, of: 0, fresh: 1, wants: d.goals, mean: 500, left: 500, ranks: way.ranks, tools, omens: [], lines: [{ ...item.lines[0], stays: true }, item.lines[1]], log: [] };
      app.answers = { 'GET /api/craft': () => d, 'POST /api/craft': () => d, 'GET /api/craft/choices': () => ({ choices: [] }), 'GET /api/craft/sim': () => sim, 'POST /api/craft/sim': () => sim, 'GET /api/craft/bought': () => ({ wait: false, white: { cost: 100, works: 1 }, rows: [{ goal: d.goals[1], magic: { cost: 40, works: 1 }, fixed: { cost: 99, works: 1 } }] }), 'POST /api/craft/trade': () => ({}) };
      app.calls.length = 0;
      const win = await tool('craft');
      const all = () => doc.body.querySelectorAll('button'), b = (k) => all().find((x) => x.getAttribute('data-k') === k), text = () => doc.body.textContent;
      await until(() => b('step 4'), 'the bar');
      b('step 3').click();
      // In short: the way as a table, all clicks compared, and up to which price buying is the better beginning.
      await until(() => b('buy Firefalse'), 'what may be bought');
      ok(text().includes(T('sim.buy_up', { cost: win.run('craftColumn(100, 300, S.lang)(60)') })), 'worth what it saves against new ones, for those are cheaper than this item');
      eq(!!b('buy Firetrue'), false, 'what saves next to nothing is not looked for');
      ok(text().includes(T('sim.own')) && text().includes(T('sim.more', { cost: win.run('craftColumn(500, 300, S.lang)(200)') })), 'the clicks compared');
      ok(b('anew') && !b('alone'), 'new ones are far cheaper: said once');
      b('buy Firefalse').click();
      eq(asked('POST', '/api/craft/trade').pop()[2], { goal: 'Fire', fixed: false }, 'looked for as it is meant');
      // The simulator: nothing can be used before something is chosen.
      b('step 4').click();
      await until(() => b('cur orb'), 'the simulator');
      ok(!b('use') && b('crew'), 'first one chooses oneself, or asks');
      eq(all().map((x) => x.getAttribute('data-k')).filter((k) => /^cur /.test(k || '')), ['cur orb', 'cur chaos', 'cur magic'], 'what does not fit this item comes last');
      sim = { ...sim, tool: tools[2], omens: [{ id: 'o1', name: 'Omen of Left', price: 9, does: 'prefix', on: true }], odds, lines: [sim.lines[0], { ...sim.lines[1], gone: 1 }] };
      b('cur chaos').click();
      await until(() => b('use') && !b('use').disabled, 'chosen');
      eq(asked('POST', '/api/craft/sim').pop()[2], { do: 'tool', tool: { do: 'chaos', id: 'chaos', omens: [], marks: [] } }, 'what is chosen');
      ok(text().includes('Omen of Left: ' + T('craft.om_prefix') + ' ' + T('craft.om_free')), 'what the chosen omen does, in the open');
      ok(text().includes(T('sim.goes', { p: '100\u00a0%' })) && text().includes(T('sim.goal_p', { p: '20\u00a0%' })), 'what can go and what can come');
      const fire = b('come +(20-30) to Fire') || all().find((x) => /^come second/.test(x.getAttribute('data-k') || ''));
      fire.click();
      ok(text().includes('third'), 'its tiers');
      sim = { ...sim, clicks: 1, spent: 5, undo: true, of: 1, last: { step: { do: 'chaos', names: ['Chaos'] }, times: 1, gone: [sim.lines[1]], come: [line('Mana')], fixed: [], mine: way.ranks[2], best: way.ranks[0], good: 'dear', luck: -80 }, log: [{ step: { do: 'chaos', names: ['Chaos'] }, times: 1, gone: [], come: [line('Mana')], fixed: [], good: 'dear' }] };
      b('use').click();
      await until(() => text().includes(T('sim.good_dear')), 'the click judged');
      ok(text().includes(T('sim.why_lose', { a: T('craft.odds', { n: 50 }), b: T('sim.never') })), 'and why');
      ok(text().includes(T('sim.unlucky', { cost: win.run('craftColumn(700, 300, S.lang)(80)') })), 'bad luck is told apart from it');
      ok(!b('sim undo').disabled, 'it can be taken back');
    },
    'crafting: two of three are enough, the values afterwards, and what the simulator has in which box': async () => {
      const goal = (id, more) => ({ id, text: '+(20-30) to ' + id, tier: 1, of: 1, ...more }), line = (id, more) => ({ id, text: '+25 to ' + id, tier: 1, of: 1, ...more });
      const way = { kind: 'best', next: { do: 'exalt', names: ['Orb'], price: 2 }, hit: [0.1, 0.2, 0.3], lose: 0, mean: [40, 50, 60], works: 1, steps: 20, half: 40, bad: 90, news: 0, costs: Array.from({ length: 51 }, (_, i) => i * 3), buy: [{ name: 'Orb', times: 5, price: 2 }], path: [{ do: 'exalt', names: ['Orb'], price: 2, hit: 0.2, gets: [1], wins: 1, have: 1, times: 5 }] };
      const item = { base: 'Boots', kind: 'Boots', class: 'Boots', name: 'Sol Trail', level: 82, rarity: 2, slots: [3, 3], free: [2, 3], lines: [line('Life', { goal: true })] };
      const base = { overlay: true, recent: [], limit: 0, spent: 0, new: -1, way: 'best', div: 300, hour: 0, league: 'X', item, ways: [way], counted: { n: 0 } };
      const ids = ['Life', 'Fire', 'Cold'], choices = ids.map((id) => ({ tiers: [{ id, text: '+(20-30) to ' + id, level: 1 }], find: id.toLowerCase(), suffix: id !== 'Life', tags: [] }));
      let d = { ...base, goals: [goal('Life', { have: 0 }), goal('Fire', { suffix: true }), goal('Cold', { suffix: true })] }, sim = null;
      app.answers = { 'GET /api/craft': () => d, 'POST /api/craft': () => d, 'GET /api/craft/choices': () => ({ choices }), 'GET /api/craft/sim': () => sim, 'POST /api/craft/sim': () => sim };
      app.calls.length = 0;
      const win = await tool('craft'), all = () => doc.body.querySelectorAll('button'), b = (k) => all().find((x) => x.getAttribute('data-k') === k), text = () => doc.body.textContent, sent = () => asked('POST', '/api/craft').pop()[2];
      const on = (k) => b(k).getAttribute('aria-pressed') === 'true';
      await until(() => b('step 2'), 'the bar');
      b('step 2').click();
      await until(() => b('any Fire'), 'each goal says whether it has to be there');
      ok(!on('any Fire') && text().includes(T('craft.any_tip')) && !b('need 1'), 'all of them, at first');
      b('any Fire').click();
      eq(sent(), { pick: 'Fire' }, 'one that can be missing');
      await wait(30);
      d = { ...d, need: 1, goals: [d.goals[0], { ...d.goals[1], any: true }, { ...d.goals[2], any: true }] };
      await win.poll();
      await until(() => b('need 2'), 'how many of them are enough');
      ok(on('any Fire') && !on('any Life') && on('need 1') && !on('need 2'), 'one of the two');
      ok(text().includes(T('craft.sum_any', { n: 2, all: 3 })), 'so two in all');
      b('need 2').click();
      eq(sent(), { need: 2 }, 'or both');
      await wait(30);

      // What it counted of the player's own clicks is said where it says how sure all this is.
      b('step 3').click();
      await until(() => text().includes(T('craft.learnt_none')), 'nothing yet');
      d = { ...d, counted: { n: 1234, top: 40, even: 80.4 } };
      await win.poll();
      await until(() => text().includes(T('craft.learnt_other', { n: '1,234', top: '40', even: '80' })), 'what it was');

      // Finished: the values are next, and only if there is anything to gain.
      d = { ...d, done: true, polish: [{ least: 0.5, hit: 1, have: true }, { least: 0.75, hit: 0.25, cost: 1200 }] };
      await win.poll();
      await until(() => text().includes(T('craft.polish_75')), 'what better values cost');
      ok(text().includes(T('craft.polish_50')) && text().includes(win.run('craftColumn(1200, 300, S.lang)(1200)')) && text().includes(T('craft.is_there')), 'and what is there already');
      d = { ...d, polish: [{ least: 0.5, hit: 1, have: true }] };
      await win.poll();
      await until(() => !text().includes(T('craft.polish_50')), 'nothing to gain: not a word');

      // Everything of one kind is in one box. A Bloodmark takes one suffix, a Forgemark as many as one likes.
      const tool2 = (id, kind, more) => ({ do: kind, id, name: id, price: 1, ...more });
      const tools = [tool2('orb', 'exalt'), tool2('EndgameDistilledEmotion1', 'swap'), tool2('VerisiumAlloy1', 'swap'), tool2('Essence1', 'swap'), tool2('Mark1', 'forge'), tool2('Blood1', 'blood')];
      const lines = [line('Life', { goal: true }), line('Rage', { suffix: true }), line('Mana')];
      sim = { base: 'Boots', kind: 'Boots', level: 82, rarity: 2, free: [1, 2], slots: [3, 3], own: true, spent: 0, clicks: 0, div: 300, goals: 2, best: 0, of: 0, fresh: 1, wants: d.goals, mean: 500, left: 500, tools, omens: [], lines, log: [] };
      d = { ...d, done: false };
      await win.poll();
      b('step 4').click();
      await until(() => b('box blood'), 'the boxes');
      eq(all().map((x) => x.getAttribute('data-k')).filter((k) => /^box /.test(k || '')), ['orb', 'emotion', 'essence', 'alloy', 'forge', 'blood'].map((k) => 'box ' + k), 'only those with something in them');
      for (const [k, id] of [['emotion', 'EndgameDistilledEmotion1'], ['alloy', 'VerisiumAlloy1'], ['essence', 'Essence1']]) {
        b('box ' + k).click();
        await until(() => b('cur ' + id), k);
        eq(all().filter((x) => /^cur /.test(x.getAttribute('data-k') || '')).length, 1, 'nothing else in ' + k);
      }
      const marks = (type) => doc.body.querySelectorAll('input').filter((x) => x.getAttribute('type') === type || x.type === type).map((x) => x.getAttribute('data-k')).filter((k) => /^mark /.test(k || ''));
      sim = { ...sim, tool: { ...tools[5], marks: [] }, odds: { times: 1, hit: 0, lose: 0, come: [] } };
      b('box blood').click();
      await until(() => b('cur Blood1'), 'the Bloodmark');
      b('cur Blood1').click();
      await until(() => marks('radio').length, 'which one');
      eq(marks('radio'), ['mark 1'], 'one of the suffixes');
      sim = { ...sim, tool: { ...tools[4], marks: [] } };
      b('box forge').click();
      await until(() => b('cur Mark1'), 'the Forgemark');
      b('cur Mark1').click();
      await until(() => marks('checkbox').length === 3, 'any of them');
    },
    'crafting over the game: the whole plan, used with the keys of the app': async () => {
      const step = { do: 'exalt', names: ['Orb'], price: 2 }, stage = { ...step, hit: 0.2, gets: [1], wins: 1, have: 2, times: 5, else: { do: 'new', names: ['Boots'], price: 1 } };
      const way = (kind) => ({ kind, next: step, hit: [0.1, 0.2, 0.3], lose: 0, mean: [40, 50, 60], works: 1, steps: 20, half: 40, bad: 90, news: 3, within: 0.3, costs: Array.from({ length: 51 }, (_, i) => i * 3), buy: [{ name: 'Orb', times: 5, price: 2 }], path: [stage, stage], fresh: [stage] });
      const line = (id) => ({ id, text: '+25 to ' + id, tier: 2, of: 3, goal: true }), at = { n: 5, row: 0, size: 100, opacity: 80 };
      const d = { key: 'F3', overlay: true, recent: [], limit: 100, spent: 5, new: 1, way: 'best', div: 300, hour: 0, league: 'X', item: { base: 'Boots', kind: 'Boots', class: 'Boots', name: 'Sol Trail', level: 82, rarity: 2, slots: [3, 3], free: [2, 2], lines: [line('Life')] }, goals: [{ id: 'Life', text: '+(20-30) to Life', have: 0 }, { id: 'Fire', text: '+(20-30) to Fire', suffix: true }], ways: [way('best'), way('cheap')] };
      app.answers = { 'GET /api/craft': () => d, 'GET /api/craft/choices': () => ({ choices: [] }) };
      let rows = 0;
      app.answers['GET /api/craft/over'] = (_, url) => { rows = +url.split('rows=')[1]; return { ...at }; };
      await tool('craft&over=1');
      const marked = () => doc.body.querySelectorAll('.dran');
      await until(() => rows > 3 && marked().length === 1, 'its rows are told and the first is marked');
      ok(look().includes('Boots') && look().includes(T('craft.g_trade')) && look().includes(T('craft.way_cheap')), 'what it is, the ways and the keys');
      at.row = 1;
      const part = () => { const m = marked()[0]; return m && (m.getAttribute('data-id') ? m : m.querySelector('details')); }, id = () => (part() ? part().getAttribute('data-id') : '');
      await until(() => marked().length === 1 && id() && part().open, 'the arrow key opens the next part');
      const first = id();
      at.row = 2;
      await until(() => id() && id() !== first && part().open, 'and the one after it');
      at.row = rows - 1;
      await until(() => id() === 'sure', 'the last one');
      ok(marked().length === 1 && marked()[0].classList.contains('crfalt'), 'the frame lies around the whole card');
      at.size = 50;
      await until(() => +doc.documentElement.style['--z'] === 0.85, 'small cards do not make the plan too small to read: ' + doc.documentElement.style['--z']);
      eq(doc.body.querySelectorAll('details').filter((x) => x.getAttribute('data-row') === 'sect' && x.open).length, 1, 'one at a time');
    },
    'item card: its worth, what it rolled, what is free, and the two ways on; pinned, what to do now': () => {
      const asked = [], doc2 = { ...doc, documentElement: { hasAttribute: () => true } };
      const box = vm.createContext({ document: Object.assign(Object.create(doc), { documentElement: doc2.documentElement }), window: { addEventListener() {}, innerHeight: 900 }, location: { hash: '' }, setTimeout, clearTimeout });
      vm.runInContext(file('worth.js') + file('craftwords.js') + file('card.js') + ';langNow = "en"; this.words = (d) => { dict = fallback = d; }; this.card = itemCard; this.sound = cardSound; this.S = S; this.CC = CC;', box);
      box.words(new Proxy({}, { get: (_, k) => (typeof k === 'string' ? T(k) : undefined) }));
      const text = (c, old) => box.card(c, old).map((n) => n.textContent).join(' '), has = (s, ...l) => l.forEach((k) => ok(s.includes(k), k + ' in: ' + s)), not = (s, ...l) => l.forEach((k) => ok(!s.includes(k), k + ' is in: ' + s));
      const item = { base: 'Boots', kind: 'Boots', name: 'Sol Trail', level: 82, rarity: 2, slots: [3, 3], free: [1, 2], lines: [{ text: '+38% to Fire', tier: 2, suffix: true }, { text: '+25 to Life', tier: 5 }, { text: 'Rage' }] };
      const rare = { n: 1, price: { how: 'rare', name: 'Sol Trail', league: 'Test' }, picks: ['craft', 'trade'], pick: 'craft', keys: true, esc: true, item };
      let s = text(rare);
      has(s, 'Sol Trail', 'Boots', T('overlay.price.rare'), T('craft.tier_best', { n: 2 }), T('card.prefixes') + T('card.free', { n: 1 }), T('card.suffixes') + T('card.free', { n: 2 }), T('card.craft') + T('card.goals') + 'Enter' + T('card.trade') + T('card.search', { what: 'Boots, ' + T('craft.rarity2').toLowerCase() }) + '↓', T('craft.level_short', { n: 82 }).replace(' ', '\u00a0'), 'Esc' + T('card.k_close'));
      ok(s.indexOf('Life') < s.indexOf('Fire'), 'prefixes first: ' + s);
      not(s, '↑');
      s = text({ ...rare, pick: 'trade' });
      has(s, T('card.goals') + '↑', T('craft.rarity2').toLowerCase() + 'Enter');
      not(text({ ...rare, keys: false, esc: false }), 'Enter', 'Esc', '↓');
      const sold = { ...rare, picks: ['trade'], pick: 'trade' }; // no click helps it any more
      s = text(sold);
      has(s, T('card.trade')); not(s, T('card.craft'), '↑', '↓');
      s = text({ ...rare, keys: false }); // one that stays while the game has the keys
      ok(s.endsWith(T('card.back', { key: T('item.copy_key') }) + 'Esc' + T('card.k_close')) && !s.includes(T('card.trade') + 'Enter'), 'how the keys come back: ' + s);
      has(text({ ...rare, item: { ...item, free: [0, 0] } }), T('card.prefixes') + T('card.full'));
      not(text({ ...rare, item: { ...item, stuck: true } }), T('card.free', { n: 1 }));
      has(text({ ...sold, item: undefined, why: 'short' }), T('craft.note_short'), T('card.open'));
      has(text({ ...rare, price: { how: 'offline', name: 'Sol Trail' } }), T('overlay.price.offline'), T('card.open'));
      has(text({ ...rare, item: undefined, price: { how: 'rare', name: 'Waystone', white: true } }), T('card.white'));
      s = text({ ...rare, price: { ...rare.price, white: true }, item: { ...item, name: '', rarity: 0, lines: [], free: [3, 3] } });
      has(s, T('card.white'), T('card.free_rare', { n: 3 }), T('craft.rarity0').toLowerCase() + ', ' + T('card.search_level', { n: 82 }) + '↓');
      not(s, T('overlay.price.rare'));
      s = text({ n: 2, price: { how: 'unique', rarity: 'unique', name: 'Belt', ex: 5, offers: true, league: 'Test' }, picks: ['trade'], pick: 'trade', keys: true });
      has(s, 'Belt', '5 Ex', T('card.average'), T('card.trade') + T('card.offers') + 'Enter');
      s = text({ n: 3, price: { how: 'exchange', name: 'Orb', ex: 2, stack: 3 }, pick: '', keys: false });
      has(s, 'Orb ×3', '6 Ex');
      not(s, T('card.trade'), 'Enter');

      // While it is crafted: what to do now, one thing after the other, the goals, how likely it works and what is left to pay.
      const step = { do: 'exalt', names: ['Orb', 'Omen A'], omens: ['two'], price: 2 }, path = (x) => [{ ...step, hit: 0.13, gets: [1], wins: 1, have: 2, again: true, ...x }];
      const way = (kind, more) => ({ kind, next: step, lose: 0, mean: [40, 50, 60], hit: [0.05, 0.11, 0.2], works: 1, path: path(), ...more });
      const c = { item: { ...item, lines: [{ text: '+25 to Life', goal: true, tier: 5 }] }, goals: [{ text: '+(20-30) to Life', have: 0 }, { text: '+(20-30) to Fire' }], ways: [way('best'), way('cheap')], way: 'cheap', limit: 100, spent: 5, div: 300 };
      const guide = (more) => ({ ...rare, picks: ['craft', 'loose'], pick: 'craft', item: undefined, craft: { ...c, ...more } }), craft = (more, old) => text(guide(more), old);
      const say = (k, name) => T(k, { name }), order = (s, ...l) => ok(l.every((k, i) => s.includes(k) && (!i || s.indexOf(l[i - 1]) < s.indexOf(k))), l.join(' < ') + ' in: ' + s);
      s = craft();
      order(s, 'Boots', T('craft.now') + 'Orb', say('card.s_omen', 'Omen A'), say('card.s_use', 'Orb'), T('card.s_copy', { key: T('item.copy_key') }), T('card.l_odds') + T('card.nth', { n: 8 }), T('card.l_left') + T('craft.about', { cost: '50\u00a0Ex' }), T('craft.spent') + T('craft.spent_least', { cost: '5\u00a0Ex' }), '+25 to Life', T('craft.least') + '+20 to Fire' + T('card.missing'), T('card.k_plan') + 'Enter', T('craft.pin_off') + '↓', 'Esc' + T('card.k_close'));
      not(s, T('card.trade'), T('card.prefixes'), T('craft.tier_best', { n: 5 }), T('overlay.price.rare'), '↑', 'Sol Trail', T('craft.risk', { odds: '' }).slice(-20));
      has(text({ ...guide(), copies: false, key: true }), T('card.s_copy_key', { key: T('item.copy_key') }));
      has(text({ ...guide(), copies: false, key: false }), T('item.card_off')); // no key that is not there
      s = text({ ...guide(), keys: false }); // the game has Enter
      ok(s.endsWith(T('card.back', { key: T('item.copy_key') }) + 'Esc' + T('card.k_close')) && s.includes(T('craft.pin_off')) && !s.includes('Enter' + T('craft.pin_off')) && !s.includes('↓'), 'how Enter comes back: ' + s);
      has(craft({ ways: [way('best', { path: path({ hit: 0.67 }) })] }), '67 of 100');
      has(craft({ ways: [way('best', { path: path({ hit: 0.004 }) })] }), T('card.nth', { n: 250 }));
      s = craft({ ways: [way('best', { path: [...path({ cost: 20, left: 30 }), ...path({ cost: 30, left: 0 })] })] }); // the share of this step, where more than one is left
      order(s, T('card.l_left') + T('craft.about', { cost: '50\u00a0Ex' }), T('card.l_step') + T('craft.about', { cost: '20\u00a0Ex' }));
      not(craft({ ways: [way('best', { path: path({ cost: 50, left: 0 }) })] }), T('card.l_step'));
      has(craft({ item: { ...c.item, lines: [...c.item.lines, { text: 'Rage', bad: true }] } }), 'Rage' + T('card.goes'));
      s = craft({ item: { ...c.item, lines: [...c.item.lines, { text: 'Hidden Suffix', bad: true, hidden: true }, { text: '+7 to Mana' }] } });
      has(s, 'Hidden Suffix', '+7 to Mana'); not(s, T('card.goes')); // it is to be revealed, not to go
      s = craft({ ways: [way('best', { works: 0.185 })] });
      order(s, T('craft.once', { odds: '19 of 100' }), say('card.s_use', 'Orb')); not(s, T('card.l_left'));
      s = craft({ ticks: 1 }); // what a part of the way costs is not known
      has(s, 'Orb'); not(s, T('card.l_left'));
      s = craft({ ticks: 1, ticked: true });
      has(s, T('craft.ticked_all'), T('craft.ticked_all_text')); not(s, 'Omen A');
      s = craft({ ways: [way('best', { next: { do: 'annul', names: ['Annul'], price: 2 }, lose: 0.67, path: path({ do: 'annul', names: ['Annul'], gets: [], hit: 0.67, again: false }) })], way: 'best' });
      order(s, T('craft.risk', { odds: '67 of 100' }), say('card.s_use', 'Annul'), T('craft.prepares'), T('craft.k_prep_on', { odds: '67 of 100' }));
      s = craft({ ways: [way('best', { next: { do: 'bone', names: ['Rib'], price: 2 }, path: path({ do: 'bone', names: ['Rib'] }) })], way: 'best' });
      order(s, say('card.s_use', 'Rib'), T('craft.h_well') + '.', '+20 to Fire', T('card.s_copy', { key: T('item.copy_key') }));
      has(craft({ ways: [way('best', { next: { do: 'bone', names: ['Rib', 'Echoes'], omens: ['echo'], price: 2 }, path: path({ do: 'bone', names: ['Rib', 'Echoes'] }) })], way: 'best' }), T('card.s_echo'));
      s = craft({ ways: [way('best', { next: { do: 'new', names: ['Boots'], price: 1 }, lose: 1, path: path({ do: 'new', gets: [] }) })], way: 'best' });
      has(s, T('card.s_new', { name: 'Boots', n: 82 }), T('card.s_copy_new', { key: T('item.copy_key') }));
      not(s, '100 of 100');
      // Nothing is copied while nothing comes: what a hit is, and what to click without one.
      const orb = { do: 'exalt', names: ['Orb'], price: 2 }, dust = { do: 'magic', names: ['Dust'], price: 1 }, anew = { do: 'new', names: ['Boots'], price: 1 }, aug = { do: 'augment', names: ['Aug'], price: 1 };
      const blind = (next, miss, back) => craft({ ways: [way('best', { next, path: path({ ...next, miss, back }) })], way: 'best' }), hit = T('card.s_hit', { key: T('item.copy_key') }), none = (list) => T('card.s_miss', { list }), then = T('craft.then_do');
      s = blind(orb, [orb, anew, dust], -1);
      order(s, say('card.s_use', 'Orb'), hit, none(T('craft.then_same')[0].toUpperCase() + T('craft.then_same').slice(1) + then + T('craft.then_new')));
      not(s, T('card.s_copy', { key: T('item.copy_key') }), 'Dust');
      has(blind(orb, [orb, orb, anew], -1), none(T('craft.then_same_n', { n: 2 })[0].toUpperCase() + T('craft.then_same_n', { n: 2 }).slice(1) + then + T('craft.then_new')));
      has(blind(dust, [aug, anew], 0), none('Aug' + then + T('craft.new_next') + T('craft.then_again')));
      has(blind(orb, [aug], -1), none('Aug' + T('craft.then_copy')));
      s = blind(anew, [dust], 0); // a new item and its first click are one step
      order(s, T('card.s_new', { name: 'Boots', n: 82 }), say('card.s_use', 'Dust'), T('card.s_hit_new', { key: T('item.copy_key') }), none(T('craft.new_next')[0].toUpperCase() + T('craft.new_next').slice(1) + T('craft.then_again')));
      has(craft({ ways: [way('best', { next: anew, path: path({ ...anew, gets: [] }) })], way: 'best' }), T('card.s_copy_new', { key: T('item.copy_key') }));
      s = text({ ...rare, picks: [], pick: '', esc: true, worn: { slot: 'Boots1', kind: 'Boots', have: 2, of: 6 } });
      has(s, T('card.worn'), 'Sol Trail'); not(s, T('overlay.price.rare'));
      order(craft({ spent: 99 }), T('craft.now') + 'Orb', T('craft.over'), say('card.s_use', 'Orb')); // over the limit: read before the click
      s = craft({ tries: 7, news: { gained: [], lost: [{ text: 'Rage' }] } });
      has(s, T('card.tries', { n: 7 }));
      not(s, T('craft.news_tries', { n: 7 }));
      has(craft({ ways: null, err: 'hidden' }), T('craft.e_hidden_text'), 'to Fire', T('card.s_copy', { key: T('item.copy_key') }));
      has(text({ ...guide({ ways: null, err: 'stuck' }), picks: ['trade', 'loose'], pick: 'trade' }), T('craft.e_stuck'), T('card.k_worth'));
      has(craft({ news: { rolled: [0] } }), T('craft.news_rolled') + ' +25 to Life');
      s = text({ ...guide({ done: true, spent: 235 }), picks: ['trade', 'loose'], pick: 'trade' });
      has(s, T('card.reached'), T('craft.spent') + T('craft.spent_least', { cost: '235\u00a0Ex' }), T('card.k_worth') + 'Enter'); not(s, T('craft.now'), say('card.s_use', 'Orb'));
      has(craft({ ways: null, wait: true }), T('craft.wait'));
      has(craft({ ways: null, wait: true }, c), T('craft.wait'), 'Orb');
      const pale = box.card(guide({ ways: null, wait: true }), c).flatMap((n) => [n, ...(n.all ? n.all('.alt') : n.querySelectorAll('.alt'))]).filter((n) => /\balt\b/.test(n.className));
      ok(new Set(pale).size === 1 && pale[0].textContent.includes(T('card.nth', { n: 8 })), 'all from before the click is pale');
      has(craft({ news: { gained: [0] }, tries: 0 }), T('craft.news_hit'));
      // Short: what the list below says is not said twice; a lost goal keeps its name.
      const both = c.item.lines.slice(0, 1).concat({ text: '+30 to Speed', goal: true }), hit2 = { item: { ...c.item, lines: both }, tries: 0 };
      s = craft({ ...hit2, news: { gained: [0, 1] } });
      has(s, T('craft.news_hit') + ' ' + T('card.hits', { n: 2 }));
      s = craft({ ...hit2, news: { gained: [0, 1], lost: [{ text: 'Old Goal', goal: true }] } });
      has(s, T('craft.news_lost'), 'Old Goal'); not(s, T('card.hits', { n: 2 }));
      s = craft({ news: { same: true }, tries: 0 });
      has(s, T('craft.news_same')); not(s, T('craft.news_same_text'));
      has(craft({ news: { same: true }, tries: 3 }), T('craft.news_same') + ' ' + T('card.tries', { n: 3 }));
      not(craft({ spent: 0 }), T('craft.spent')); has(craft({ limit: 0, spent: 5 }), T('craft.spent') + T('craft.spent_least', { cost: '5\u00a0Ex' })); // only what was copied is known
      // Against the average: green below it, red above it, and what it went into.
      const luck = (more) => box.card(guide({ spent: 64, mean: 150, ...more })).flatMap((n) => [n, ...n.querySelectorAll('b')]).filter((n) => /^dr(unt|\u00fcb|ueb)er$/.test(n.className)).map((n) => n.className + n.textContent).join();
      ok(luck({ luck: 64 }) === 'drueber' + T('craft.luck_over', { cost: '64\u00a0Ex' }) && luck({ luck: -30 }) === 'drunter' + T('craft.luck_under', { cost: '30\u00a0Ex' }) && !luck({ luck: 1 }) && !luck({}), luck({ luck: 64 }) + ' ' + luck({ luck: -30 }) + ' ' + luck({ luck: 1 }));
      has(craft({ spent: 64, mean: 150, luck: 1 }), T('craft.luck_even'), T('craft.luck_mean', { cost: '150\u00a0Ex' }));
      ok(!luck({ luck: 64, unseen: true }), 'a guess is neither good nor bad');
      s = craft({ spent: 64, mean: 150, luck: 40, unseen: true, used: [{ name: 'Orb', n: 3 }, { do: 'new', n: 2 }] });
      has(s, T('craft.spent') + T('craft.about', { cost: '64\u00a0Ex' }), T('craft.luck_all') + '150\u00a0Ex', T('craft.used_n', { n: 3, name: 'Orb' }), T('craft.used_n', { n: 2, name: T('craft.used_new') }), T('craft.unseen'));
      not(craft({ spent: 64, used: [{ name: 'Orb', n: 3 }] }), T('craft.unseen'), T('craft.luck_even'));
      // A new one instead of going on stands out in orange.
      ok(box.card(guide({ ways: [way('best', { next: anew, path: path(anew) })], way: 'best' })).some((n) => n.classList.contains('neu')) && !box.card(guide({})).some((n) => n.classList.contains('neu')), 'only a new one is orange');

      const shines = (more) => box.card(guide(more)).some((n) => n.classList.contains('crkd') && !n.classList.contains('ruhig'));
      s = craft({ goals: [], ways: null, err: 'goals', item: { ...c.item, lines: item.lines }, news: { gained: [1] }, tries: 0 }); // pinned before anything is wanted
      order(s, T('craft.s2_none'), T('craft.news_new'), T('card.goals_none'), T('card.goals_text'), T('card.prefixes') + T('card.free', { n: 1 }), T('card.k_goals') + 'Enter'); not(s, T('card.k_plan'));
      eq([shines({}), shines({ ways: null, err: 'stuck' }), shines({ ways: null, err: 'noway' }), shines({ ways: null, err: 'hidden' })], [true, false, false, true], 'only what there is to do shines');
      const kind = (k, lines) => craft({ item: { ...c.item, lines }, ways: [way('cheap', { next: { ...step, do: k, names: [k] } })] }), one = [...c.item.lines], two = [...one, { text: 'Rage' }];
      kind('exalt', one);
      ok(!kind('exalt', two).includes(T('craft.k_other')) && kind('chaos', one).includes(T('craft.k_other')) && kind('chaos', one).includes(T('craft.k_other')), 'another click than before: it says so, and keeps saying it');

      const heard = [];
      box.window.crewKlick = { set() {}, play: (k) => heard.push(k) };
      let shut = 0;
      const at = (card) => box.sound({ card, shut, ui_sound: true });
      for (const x of [{ ...rare, fresh: true }, rare, { ...guide() }]) at(x);
      shut++;
      for (const x of [null, null, { ...rare, n: 4, fresh: true, craft: { ...c, done: true } }, null, { ...rare, n: 4 }, { ...rare, pick: '', fresh: true }, rare]) at(x);
      eq(heard.join(' '), 'main back ok main', 'heard like the menus, and silent when it goes by itself');
      at({ ...rare, pick: 'trade' });
      eq(heard.pop(), 'step', 'another way on is heard');
      const hits = [], got = (on, gained, more) => ({ ...rare, n: 9, fresh: true, craft: { ...c, goals: [0, 1, 2].map((i) => ({ id: 'g' + i, text: 'G' + i, ...(i < on ? { have: i } : {}) })), item: { ...c.item, lines: [0, 1, 2].slice(0, on).map((i) => ({ text: 'L' + i, goal: true })).concat({ text: 'x' }) }, news: { gained }, ...more } });
      box.window.crewKlick = { set() {}, play: (k, x) => hits.push(k + (x === undefined ? '' : ' ' + x)) };
      for (const x of [got(1, [0]), null, got(1, [0]), got(1, [1], { item: { ...c.item, lines: [{ text: 'L0', goal: true }, { text: 'y' }] } }), got(2, [1]), got(3, [2], { done: true })]) at(x);
      eq(hits.join(), 'hit 0,main,main,hit 0.5,hit 1', 'each goal that comes is heard, a step higher; what is shown again or is none of them is not');
    },
    'builds: two pictures are asked for at a time, and what is opened last comes first': async () => {
      const src = file('art.js'), asked = [], open = [], box = vm.createContext({});
      vm.runInContext(src.slice(src.indexOf('const A = {'), src.indexOf('// art is one of')) + ';this.turn = artTurn', box);
      for (const p of ['a', 'b', 'c', 'd']) box.turn(() => { asked.push(p); return new Promise((r) => open.push(r)); });
      eq(asked, ['a', 'b'], 'at once');
      open[0]('x'); await new Promise((r) => setTimeout(r, 5));
      eq(asked, ['a', 'b', 'd'], 'the latest next');
    },

    // ── the overlay's cards ──
    'overlay: both menus are heard, by what a key has changed': async () => {
      const heard = [], src = /function menuSound[\s\S]*?\n}\n/.exec(file('overlay.js'))[0];
      const rows = ['volume', 'size', 'opacity', 'sounds', 'corner', 'defaults', 'dashboard', 'app'];
      const sound = new Function('crewKlick', 'MENU_ROWS', 'window', src + 'return menuSound;')({ play: (k) => heard.push(k) }, rows, { crewKlick: 1 });
      const look = { volume: 80, size: 100, opacity: 100, corner: 'tr', muted: false }, glance = { open: true, glance: true, row: 2, fold: 'gear', page: [0, 0, 0] };
      const go = (list) => { heard.length = 0; for (const [m, v] of list) sound(m, { ...look, ...v }); return heard.join(' '); };
      eq(go([[{ open: false }], [glance], [glance], [{ ...glance, page: [0, 0, 1] }], [{ ...glance, page: [0, 0, 1], row: 3 }], [{ ...glance, page: [0, 0, 1], row: 3, fold: 'skills' }],
        [{ ...glance, row: 1, fold: 'skills', page: [0, 0, 1], level: 41 }], [{ open: false }]]), 'main nav nav tap step back', 'the overview');
      const menu = (row) => ({ open: true, row });
      eq(go([[menu(0)], [menu(0), { volume: 90 }], [menu(3), { volume: 90 }], [menu(3), { volume: 90, muted: true }], [menu(3), { volume: 90 }], [menu(4), { volume: 90 }], [menu(4), { volume: 90, corner: 'br' }],
        [menu(5), { volume: 90, corner: 'br' }], [menu(5)], [menu(5)], [glance]]), 'main step nav off on nav nav nav ok main', 'the settings, and over to the overview');
      eq(go([[{ open: false }]]), 'back', 'closed');
      const again = new Function('crewKlick', 'MENU_ROWS', 'window', src + 'return menuSound;')({ play: (k) => heard.push(k) }, rows, { crewKlick: 1 });
      heard.length = 0;
      again({ ...menu(1), sound: 'step' }, look); again({ ...menu(1), sound: 'step' }, look);
      eq(heard.join(' '), 'step', 'the window was made again for another size');
      heard.length = 0;
      sound({ ...menu(1), sound: '' }, look); // a window that is open and gets the news before it goes: silent
      heard.length = 0;
      sound({ ...menu(1), sound: 'step' }, { ...look, size: 110 }); sound({ ...menu(4), sound: 'nav' }, { ...look, size: 110, corner: 'bc' });
      eq(heard.join(' '), '', 'only the new window plays it');
      sound({ ...menu(1), sound: '' }, { ...look, size: 110, corner: 'bc' });
      eq(heard.join(' '), 'nav', 'and the next key is heard again');
      for (const page of ['overlay.html', 'tools.html']) ok(file(page).includes('klick.js'), page);
    },
    'click sounds: the volume of everything turns them down as much as the cards, their own on top of it': async () => {
      const node = () => ({ gain: { value: 0, setValueAtTime() {}, exponentialRampToValueAtTime() {} }, frequency: { value: 0, setValueAtTime() {}, exponentialRampToValueAtTime() {} }, Q: {}, connect() {}, start() {}, stop() {} });
      const made = [], ctx = function () { return { state: 'running', sampleRate: 100, currentTime: 0, createGain: () => { const n = node(); made.push(n); return n; }, createBiquadFilter: node, createOscillator: node, createBufferSource: node, createBuffer: () => ({ getChannelData: () => [] }), suspend: async () => {} }; };
      const win = { AudioContext: ctx }; let now = 0;
      new Function('window', 'document', 'performance', 'setTimeout', 'clearTimeout', file('klick.js'))(win, { addEventListener() {}, hidden: false }, { now: () => (now += 1e4) }, () => 1, () => {});
      const gain = (volume, own) => { win.crewKlick.set({ sound: true, volume, own }); win.crewKlick.play('tap'); return made[0].gain.value; };
      const all = gain(0.8, 0.7);
      ok(all > 1 && all < 1.1, 'as loud as before where both sliders stand at first: ' + all);
      ok(Math.abs(gain(0.08, 0.7) - all / 10) < 1e-9 && Math.abs(gain(0.8, 0.07) - all / 10) < 1e-9, 'a tenth of either is a tenth');
      ok(gain(1, 1) < 1.9, 'never so loud that it breaks up');
    },
    'overview: an act shows only the points it adds, and all where it adds none with a name': async () => {
      const src = /function glancePoints[\s\S]*?\n}\n/.exec(file('glance.js'))[0];
      const points = new Function('glanceNow', 'glanceEnd', 'glanceSoon', 'treePic', 't', 'glanceWhen', 'glanceMod', 'b', 'tree', src + 'return glancePoints(b, tree).map((c) => c.name).join();');
      const nodes = [[0, 0, 0, 'n', 'Old', '', '', ''], [0, 0, 0, 's', 'Small', '', '', ''], [0, 0, 0, 'k', 'New', '', '', '']], ids = ['old', 'small', 'new'];
      const show = (fresh) => points((p) => [p, []], () => 0, () => 0, () => '', (k) => k, () => '', String, { points: ids.map((id) => ({ id })), fresh, act: 2 }, { nodes, at: new Map(ids.map((id, i) => [id, i])) });
      eq([show(['small', 'new']), show(['small']), show(undefined)], ['New', 'Old,New', 'Old,New'], 'the points');
    },
    'overlay: the plate with the level has a look': async () => {
      const over = file('overlay.js'), css = file('overlay.css');
      for (const c of ['alv', 'mitlv']) ok(over.includes("'" + c + "'") && new RegExp('\\.' + c + '\\b').test(css), c);
    },

    // ── the voice ──
    'voice: only one of this computer reads a line': async () => {
      const said = [], voices = [];
      const sy = { getVoices: () => voices, speak: (u) => { said.push(u.voice ? u.voice.name : '?'); u.onend(); }, cancel() {} };
      const over = file('overlay.js'), box = vm.createContext({ speechSynthesis: sy, SpeechSynthesisUtterance: class {}, setTimeout, clearTimeout, look: { volume: 50 }, langNow: 'de' });
      box.window = box;
      vm.runInContext(over.slice(over.indexOf('const VOICE_GOOD'), over.indexOf('// Song and sound lengths')), box);
      const both = async () => {
        said.length = 0;
        await new Promise((r) => box.sayThen('Hallo', 0, r)); // it must end without a voice too, the queue waits for it
        if (!said.length) said.push('');
        run("sayLine({ text: 'x' }, h('button'))");
        return said.length === 1 ? [said[0], ''] : [...said];
      };
      run('0'); ctx('speechSynthesis', sy); ctx('SpeechSynthesisUtterance', class {});
      try {
        run("S.lang = 'de'");
        const online = { name: 'Google Deutsch', lang: 'de-DE', localService: false, default: true }, here = { name: 'Anna', lang: 'de-DE', localService: true };
        eq(await both(), ['', ''], 'no voice at all');
        voices.push(online, { name: 'Samantha', lang: 'en-US', localService: true });
        eq(await both(), ['', ''], 'only an online one');
        voices.push(here);
        eq(await both(), ['Anna', 'Anna'], 'one of the computer beside it');
      } finally { run("S.lang = 'en'"); ctx('speechSynthesis', undefined); }
    },
    // Last: it takes the document over.
    'window "Builds": the tabs at the top go through the characters': async () => {
      const file = (f, name, ascendancy) => ({ file: f, name, ascendancy }), one = (f, level) => ({ file: f, name: f, code: 'CREWBUILD1:' + f, level, gear: [], skills: [], points: [{ span: [1, 100] }] });
      let d = { builds: [file('a1.build', 'Act 1 - Swords', 'Titan'), file('a2.build', 'Act 2 - Swords', 'Titan')], who: 'FrostOne', main: 'HammerOne', shown: { HammerOne: 'a1.build', FrostOne: '' }, look: { char: '', n: 1 },
        chars: [{ name: 'HammerOne', class: 'Titan', level: 41 }, { name: 'FrostOne', class: 'Stormweaver', level: 1 }] };
      app.answers = { 'GET /api/builds': () => d, 'GET /api/builds/one': (b, url) => { const q = new URL(url, 'http://x').searchParams; return one(q.get('now') && q.get('file') === 'a1.build' ? 'a2.build' : q.get('file'), q.get('char') === 'HammerOne' ? 41 : 1); },
        'POST /api/builds/for': (b) => { d = { ...d, shown: { ...d.shown, [b.char]: b.file } }; return { ok: true }; } };
      app.calls.length = 0;
      const win = await tool('builds'), tab = (n) => doc.body.querySelectorAll('button').find((b) => b.getAttribute('data-k') === n), on = (n) => (tab(n) || doc.body).getAttribute('aria-pressed');
      await until(() => tab('wer FrostOne'), 'the tabs');
      eq([on('wer FrostOne'), on('wer HammerOne')], ['true', 'false'], 'opened without a wish: who plays');
      ok(look().includes(T('builds.none_for', { name: 'FrostOne' })) && !doc.body.querySelector('.b-view'), 'no build yet');
      await byId('add').click();
      eq(asked('POST', '/api/builds/add')[0][2], { char: 'FrostOne' }, 'added in the app, for this one');
      await tab('wer HammerOne').click();
      await until(() => doc.body.querySelector('.b-view'), 'their build');
      ok(look().includes('Titan · ' + T('ap.v_level', { n: 41 })) && on('teil a2.build') === 'true', 'whose it is, and the act they are in');
      ok(look().includes(T('builds.n_passives', { n: 1 })) && !look().includes('1 passive points'), 'one point, not points');
      await tab('teil a1.build').click();
      await until(() => on('teil a1.build') === 'true' && win.run('B.one.file') === 'a1.build', 'another act');
      eq(asked('POST', '/api/builds/for'), [], 'only looked at: the overlay stays where it is');
      d = { ...d, chars: [{ ...d.chars[0], level: 43 }, d.chars[1]] };
      await win.poll();
      await until(() => look().includes(T('ap.v_level', { n: 43 })), 'a level more');
      eq(on('teil a1.build'), 'true', 'the act chosen stays');
      // Parts that are no acts: the overlay shows the one chosen here.
      const acts = d;
      d = { ...d, builds: [file('l.build', 'Leveling - Bow', 'Titan'), file('e.build', 'Endgame - Bow', 'Titan')], shown: { HammerOne: 'l.build', FrostOne: '' } };
      await win.poll();
      await until(() => tab('teil e.build') && win.run('B.one.file') === 'l.build', 'another build');
      await tab('teil e.build').click();
      await until(() => on('teil e.build') === 'true', 'its other part');
      eq(asked('POST', '/api/builds/for').map((c) => c[2]), [{ char: 'HammerOne', file: 'e.build' }], 'and in the overlay');
      // The same act twice: the click decides, also back to the one the overlay shows already.
      d = { ...acts, builds: [...acts.builds, file('a2b.build', 'Act 2 - Swords', 'Titan')], shown: { HammerOne: 'a2b.build', FrostOne: '' } };
      await win.poll();
      await until(() => tab('teil a2b.build') && on('teil a2b.build') === 'true', 'the second one');
      await tab('teil a1.build').click();
      await until(() => on('teil a1.build') === 'true', 'an act there is once');
      await tab('teil a2b.build').click();
      await until(() => on('teil a2b.build') === 'true', 'and back');
      await tab('teil a1.build').click();
      await until(() => on('teil a1.build') === 'true', 'once more');
      const late = tab('teil a2b.build').click();
      tab('wer FrostOne').click();
      await late;
      await until(() => on('wer FrostOne') === 'true' && !win.run('B.one'), 'another tab before the answer is there: theirs, not that build');
      await tab('wer HammerOne').click();
      d = { ...acts };
      await win.poll();
      await until(() => on('teil a2.build') === 'true', 'the acts again, at theirs');
      // Two questions at once: the names in the other language still come.
      app.calls.length = 0;
      win.run('loadBuilds(true)');
      await win.run('loadBuilds()');
      await until(() => app.calls.some((c) => c[1].startsWith('/api/builds/one')), 'asked anew');
      // Asked for from the profile while the window is open; without a new wish the tab stays.
      d = { ...d, look: { char: 'FrostOne', n: 2 } };
      await win.poll();
      await until(() => on('wer FrostOne') === 'true', 'the one it was opened for');
      await tab('wer HammerOne').click();
      d = { ...d, chars: [{ ...d.chars[0], level: 42 }, d.chars[1]] };
      await win.poll();
      await until(() => look().includes(T('ap.v_level', { n: 42 })), 'a level more');
      eq(on('wer HammerOne'), 'true', 'the tab stays');
      // That character is gone: the window goes on with another. Alone there are no tabs.
      d = { ...d, main: 'FrostOne', shown: { FrostOne: 'a1.build' }, chars: [d.chars[1]] };
      await win.poll();
      await until(() => win.run('B.who') === 'FrostOne' && win.run('!!B.one'), 'the one who is left');
      await until(() => !tab('wer FrostOne') && doc.body.querySelector('h2').textContent === 'FrostOne', 'their name instead of tabs');
    },
  };
};
