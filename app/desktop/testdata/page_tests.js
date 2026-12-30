// What the app's page has to do, one function each (page.js runs them). A name says what went wrong before.
'use strict';
const vm = require('vm');
module.exports = ({ app, run, wait, until, look, said, T, button, press, poll, asked, eq, ok, me, at, wiz, doc, ahead, file, ctx }) => {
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
      for (const [more, want] of [[{ type: 'mousedown', button: 3 }, 'Mouse4'], [{ code: 'NumpadAdd', ctrlKey: true }, 'Ctrl+NumAdd'], [{ code: 'Insert' }, 'Insert'], [{ code: 'Numpad7', key: 'Home' }, 'Home']]) {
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
      await at({ overlay: true, overlay_look: { keys: {} } }, 'werk', { 'GET /api/builds': () => ({ builds, open: '' }) });
      await until(() => look().includes(T('tools.builds_none')), 'the card says it');
      const tries = () => doc.querySelectorAll('button').find((b) => b.getAttribute('data-k') === 'try glance');
      tries().click();
      await until(() => asked('POST', '/api/tools/open').length, 'the window');
      eq(asked('POST', '/api/tools/open')[0][2], { tool: 'builds' }, 'the window to add one');
      ok(!doc.querySelector('.dlg'), 'a dialog before it');
      eq(asked('POST', '/api/overlay/test').length, 0, 'the overlay stays closed');
      builds = [{ file: 'bad.build', name: 'bad', broken: true }];
      await wait(1300);
      tries().click();
      await until(() => asked('POST', '/api/tools/open').length === 2, 'one that cannot be read is none');
      builds = [{ file: 'x.build', name: 'X' }];
      await wait(1300);
      tries().click();
      await until(() => asked('POST', '/api/overlay/test').length, 'with a build it opens');
    },
    'wizard: the tools have a page of their own after the characters, and nothing is put away before "Yes"': async () => {
      await at({ overlay: true, overlay_look: { keys: { glance: 'Shift+F6' } } }, 'ueb', { 'GET /api/builds': { builds: [], open: '' },
        'POST /api/builds/import': (b) => (/^CREW/.test(b.text) ? { builds: [{ name: 'Act 1 - Mine' }, { name: 'Act 2 - Mine' }], bad: 0 } : { error: 'build.link' }) });
      await wiz({ step: 6, mode: 'solo', applied: 'solo' });
      ok(look().includes(T('wiz.addon_title')) && doc.querySelector('.wiz').className.includes('addon'), 'the page, in violet');
      ok(look().includes(run("keyName('glance')")) && doc.querySelectorAll('.bgeht li').length === 5, 'its key and which builds work');
      eq(why(), '', 'nothing is missing: later is fine');
      const code = async (v) => { byId('wbcode').value = v; byId('wbcode').dispatchEvent({ type: 'input', target: byId('wbcode') }); };
      await code('https://pobb.in/x');
      await next();
      ok(look().includes(T('wiz.addon_title')) && said().includes(T('err.build.link')), 'a link is said to be none');
      // With a character there is a place for it: the build link of the profile (nixny, 29.12.).
      ok(!byId('wblink'), 'a link and nobody it belongs to');
      run("S.wiz.chars = [{ name: 'Hero', on: true }]");
      await code('https://pobb.in/x');
      await next();
      eq([run('wizLink(S.wiz)'), run('S.wiz.buildCode'), said().includes(T('wiz.addon_link_moved'))], ['https://pobb.in/x', '', true], 'a link in the field of the code');
      run("wizLinkSet(S.wiz, 'no link')");
      await next();
      ok(look().includes(T('wiz.addon_title')) && said().includes(T('err.character.build_url')), 'no address');
      run("wizLinkSet(S.wiz, 'https://poe.ninja/' + 'x'.repeat(300))");
      await next();
      ok(look().includes(T('wiz.addon_title')), 'one the profile would refuse, and the characters with it');
      run("wizLinkSet(S.wiz, 'poe.ninja/poe2/x')");
      await code('CREWBUILD1:x');
      await next();
      ok(look().includes(T('wiz.card_title')), 'goes on');
      eq(asked('POST', '/api/builds/import').map((c) => c[2].look), [true, true], 'only looked at');
      await byId('wback').click();
      ok(look().includes('Mine') && look().includes(T('wiz.addon_ok')), 'the one chosen is still there');
      ok(!byId('wbcode') && !byId('wbfile'), 'chosen: nothing asks for one any more');
      await byId('wbmore').click();
      await run('refresh()');
      ok(byId('wbcode') && byId('wbfile') && look().includes('Mine'), 'another one can be chosen, and the first stays until then');
      await code('CREWBUILDnone');
      await byId('wbmore').click();
      eq(run('S.wiz.buildCode'), '', 'closed: a wrong code does not hold up "Next"');
      await wiz({ ...run('S.wiz'), step: 7, addonDone: true, menuPage: true });
      eq(run('wizLink(S.wiz)'), 'https://poe.ninja/poe2/x', 'a full address');
      ok(look().includes(T('wiz.sum_build')) && look().includes('Mine') && look().includes(T('wiz.sum_link', { site: 'poe.ninja' })), 'in the summary');
      await wiz({ step: 6, mode: 'p2p', applied: 'p2p', watcher: true });
      ok(!look().includes(T('wiz.addon_title')), 'who only watches has no build');
      await wiz({ step: 6, mode: 'solo', applied: 'solo' });
      byId('wbcode').value = 'CREWBUILD1:x';
      byId('wbcode').dispatchEvent({ type: 'input', inputType: 'insertFromPaste', target: byId('wbcode') });
      await until(() => run('!!S.wiz.build') && !byId('wbcode'), 'pasted, it is looked at right away');
      eq(run('S.wiz.buildCode'), '', 'the code is used: nothing of it is left');
      await run('wizBuildTake')(run('S.wiz'), [{ text: 'CREWBUILD1:other' }]);
      await next();
      eq(asked('POST', '/api/builds/import').map((c) => c[2].text).slice(-1), ['CREWBUILD1:other'], 'the one chosen last stays, not the code before it');
      await wiz({ step: 2, mode: 'solo', applied: 'solo', menuPage: true, addonDone: true });
      await next();
      eq(run('[S.wiz.addonDone, S.wiz.menuPage]'), [false, false], 'chosen anew what one plays: both pages of step 6 come again');
      eq([['Act 1 - Mine', 'Act 2 - Mine'], ['Lightning Arrow - Deadeye'], ['A', 'B']].map((l) => run('wizBuildName')({ builds: l.map((name) => ({ name })) })), ['Mine', 'Lightning Arrow - Deadeye', T('wiz.addon_more#one', { name: 'A' })], 'names');
    },
    'wizard: the key of the menu has a page of its own, and pressed it gets its check': async () => {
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
      eq([lines('ok'), lines('dran')], [[], ['menu']], 'only the menu\'s key, and what was pressed before counts');
      eq(why(), T('wiz.need_keys'), 'the key first');
      await next();
      ok(look().includes(T('wiz.keys_title')), 'goes on without the key');
      used.show++; used.sound++;
      await run('menuTick()');
      eq([lines('ok'), lines('dran'), why()], [['sound', 'show'], ['menu'], T('wiz.need_keys')], 'the other keys are free: checked, but the menu\'s is still asked for');
      used.menu++;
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
      await at({ overlay: true, overlay_look: {} }, 'ueb', { 'GET /api/overlay/menu': () => ({ used: {} }) });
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
      await at({ ...srv, overlay: true }, 'ueb', { 'GET /api/builds': { builds: [], open: '' } });
      const all = { mode: 'server', applied: 'server', charsLoaded: true, have: [], chars: [{ name: 'A', class: 'Monk', on: true }] };
      await wiz({ step: 5, ...all });
      ok(look().includes(T('wiz.chars_title')) && !doc.querySelector('.wizmain input[type=url]') && !/build/i.test(look()), 'the characters\' page is about the characters');
      await wiz({ step: 7, addonDone: true, menuPage: true, ...all });
      ok(look().includes(T('wiz.sum_build')) && look().includes(T('wiz.sum_build_none')), 'none chosen: where it goes on');
      await next();
      eq(asked('POST', '/api/server/characters')[0][2].characters.map((c) => [c.name, c.build_url]), [['A', '']], 'the character');
      run("S.wiz.active = true; S.wiz.step = 7; S.wiz.setupDone = false; S.wiz.links = { a: 'https://poe.ninja/x' }");
      run("S.wiz.chars = [{ name: 'A', class: 'Monk', on: true }, { name: 'B', class: 'Monk', on: true }]");
      await run('refresh()');
      await next();
      eq(asked('POST', '/api/server/characters').slice(-1)[0][2].characters.map((c) => [c.name, c.build_url]), [['A', 'https://poe.ninja/x'], ['B', '']], 'the link belongs to the main character');
      eq(run('S.prof'), null, 'the profile page reads the new list');
      // The profile had somebody the assistant did not know of: the link still goes where the page said.
      app.answers['GET /api/crew/v2/me'] = me('a', 'x', { characters: [{ id: '1', name: 'Old', main: true, build_url: 'https://old.example/' }] });
      run("S.wiz.active = true; S.wiz.step = 7; S.wiz.setupDone = false; S.wiz.links = { a: 'https://poe.ninja/y' }; S.wiz.chars = [{ name: 'A', class: 'Monk', on: true }]");
      await run('refresh()');
      await next();
      eq(asked('POST', '/api/server/characters').slice(-1)[0][2].characters.map((c) => [c.name, c.build_url]), [['Old', 'https://old.example/'], ['A', 'https://poe.ninja/y']], 'not over the link of another');
    },
    'wizard: a link of the build file does not take the place of the one a profile has': async () => {
      const go = async (chars) => {
        await at({ ...srv, me: me('a1', 'Anna') }, 'ueb', { 'GET /api/builds': { builds: [], open: '' }, 'GET /api/log/characters': { characters: [] },
          'GET /api/crew/v2/me': me('a1', 'Anna', { characters: chars }), 'POST /api/builds/import': { builds: [{ name: 'Mine', link: 'https://pobb.in/x' }], bad: 0 } });
        await wiz({ step: 6, mode: 'solo', applied: 'solo', charsLoaded: true, chars: [], have: [] }); // alone, nobody known yet
        await run("wizBuildTake(S.wiz, [{ text: 'CREWBUILD1:x' }])");
        await next();
        await wiz({ ...run('S.wiz'), step: 2, mode: 'server', charsFor: 'solo|' }); // the summary's "Change"
        await next();
        await wiz({ ...run('S.wiz'), step: 4 });
        await next();
        await until(() => run('S.wiz.charsLoaded') && (run('S.wiz.have') || []).length);
        return run('[wizLink(S.wiz), !wizLinkNew(S.wiz)]');
      };
      eq(await go([{ id: '1', name: 'Old', main: true, build_url: 'https://old.example/' }]), ['https://old.example/', true], 'the profile has one');
      eq(await go([{ id: '1', name: 'Old', main: true }]), ['https://pobb.in/x', false], 'the profile has none');
    },
    'wizard: with several characters one picks whose the build and its link are': async () => {
      const chars = [{ id: '1', name: 'HammerOne', class: 'Titan', main: true, build_url: 'https://old.example/' }, { id: '2', name: 'FrostOne', class: 'Stormweaver' }];
      await at({ ...srv, me: me('a1', 'Anna') }, 'ueb', { 'GET /api/builds': { builds: [], open: '' }, 'GET /api/log/characters': { characters: [] },
        'GET /api/crew/v2/me': me('a1', 'Anna', { characters: chars }), 'POST /api/builds/import': { builds: [{ name: 'Mine', classes: ['Stormweaver', 'Sorceress'], link: 'https://pobb.in/x' }], bad: 0 } });
      await wiz({ step: 6, addonStep: true, testDone: true, mode: 'server', applied: 'server', charsLoaded: true, chars: [], have: chars });
      await run("wizBuildTake(S.wiz, [{ text: 'CREWBUILD1:x' }])");
      await next();
      eq(run('[wizFor(S.wiz).name, wizLink(S.wiz)]'), ['FrostOne', 'https://pobb.in/x'], 'the one of its class');
      run("wizForPick(S.wiz, 'HammerOne')");
      await next();
      eq(run('[wizFor(S.wiz).name, wizLink(S.wiz), !wizLinkNew(S.wiz)]'), ['HammerOne', 'https://old.example/', true], 'picked: the link that is there stays');
      run("wizForPick(S.wiz, 'FrostOne')");
      eq(run('wizLink(S.wiz)'), 'https://pobb.in/x', 'and back');
      // No link gets lost or lands at somebody else (found by the review, 30.12.).
      run("wizLinkSet(S.wiz, 'https://typed.example/'); wizForPick(S.wiz, 'HammerOne')");
      eq(run('wizLink(S.wiz)'), 'https://old.example/', 'typed for one: not over the link of the other');
      run("wizLinkSet(S.wiz, ''); wizForPick(S.wiz, 'FrostOne')");
      eq(run('wizLink(S.wiz)'), 'https://typed.example/', 'emptied for one: the other keeps theirs');
      run("S.wiz.links = {}; S.wiz.buildFor = ''");
      app.answers['POST /api/builds/import'] = { builds: [{ name: 'Swords', classes: ['Titan', 'Warrior'], link: 'https://pobb.in/t' }], bad: 0 };
      await run("wizBuildTake(S.wiz, [{ text: 'CREWBUILD1:t' }])");
      eq(run('[wizFor(S.wiz).name, wizLink(S.wiz), !wizLinkNew(S.wiz)]'), ['HammerOne', 'https://old.example/', true], 'another file for another one');
      // The first act names no class, the second does; and any act of a build tells whose it is.
      app.answers['POST /api/builds/import'] = { builds: [{ name: 'Act 1 - Ice' }, { name: 'Act 2 - Ice', classes: ['Stormweaver'] }], bad: 0 };
      await run("wizBuildTake(S.wiz, [{ text: 'CREWBUILD1:i' }])");
      eq(run('wizFor(S.wiz).name'), 'FrostOne', 'the class of its later acts');
      run("S.wiz.build = null; S.wiz.builds = { open: 'b', all: [{ file: 'a', name: 'Act 1 - Ice' }, { file: 'b', name: 'Act 2 - Ice' }], of: { FrostOne: 'a' } }");
      eq(run('wizFor(S.wiz).name'), 'FrostOne', 'whose it is, by another act');
      // Picked, and then nobody is left: "Yes" still finishes.
      await wiz({ ...run('S.wiz'), step: 7, setupDone: false, have: [], chars: [{ name: 'One', on: false }], buildFor: 'One' });
      await next();
      ok(asked('POST', '/api/wizard/done').length === 1 && !asked('POST', '/api/builds/give').length, 'nobody left');
      eq(run('wizChars({ have: [], chars: [{ name: "One", on: true }, { name: "Two" }] }).length'), 1, 'one alone: nothing to pick');
    },
    'wizard: a build link typed is neither lost nor left over (code review, 30.12.)': async () => {
      const one = { name: 'HammerOne', class: 'Titan', on: true }, two = { name: 'FrostOne', class: 'Stormweaver', on: true };
      const start = async (w, builds) => {
        await at({ ...srv, me: me('a1', 'Anna') }, 'ueb', { 'GET /api/builds': builds || { builds: [], open: '' }, 'GET /api/log/characters': { characters: [] }, 'GET /api/crew/v2/me': me('a1', 'Anna', { characters: w.have || [] }) });
        await wiz({ step: 7, addonDone: true, addonStep: true, testDone: true, menuPage: true, mode: 'server', applied: 'server', charsLoaded: true, have: [], chars: [], ...w });
      };
      const take = async (name, link) => { app.answers['POST /api/builds/import'] = { builds: [{ name, link }], bad: 0 }; await run("wizBuildTake(S.wiz, [{ text: 'CREWBUILD1:x' }])"); };
      const saved = () => asked('POST', '/api/server/characters').slice(-1)[0][2].characters.map((c) => [c.name, c.build_url]);
      await start({ step: 6, chars: [one] });
      await take('First', 'https://first.example/');
      ok(run('wizLinkKeep(S.wiz)'), 'an address');
      await take('Second', 'https://second.example/');
      eq(run('wizLink(S.wiz)'), 'https://second.example/', 'another file, another link');
      await start({ chars: [{ ...one, on: false }, two], links: { hammerone: 'https://typed.example/' }, linkBy: 'hammerone' });
      await next();
      eq(saved(), [['FrostOne', 'https://typed.example/']], 'typed for one who was left off then');
      await start({ step: 6, have: [{ ...one, id: '1', main: true, build_url: 'https://old.example/' }, { ...two, id: '2' }] });
      run("wizLinkSet(S.wiz, 'https://new.example/'); wizForPick(S.wiz, 'FrostOne'); wizForPick(S.wiz, 'HammerOne')");
      eq(run('wizLink(S.wiz)'), 'https://new.example/', 'to the other one and back');
      // A build that lay in the folder already goes to whom the page names, but takes nobody's away.
      const ice = [{ file: 'ice.build', name: 'Ice', classes: ['Stormweaver'] }], given = () => asked('POST', '/api/builds/give').map((c) => c[2].char);
      const lying = async (of, buildFor) => {
        await start({ chars: [one, two], buildFor, buildsAsked: true, builds: { all: ice, open: 'ice.build', of } });
        await next();
        return given();
      };
      eq(await lying({}), ['FrostOne'], 'nobody\'s so far');
      eq(await lying({ FrostOne: 'own.build' }), [], 'they have their own');
      eq(await lying({ Gone: 'ice.build' }), [], 'it is somebody\'s');
      eq(await lying({ FrostOne: 'own.build' }, 'FrostOne'), ['FrostOne'], 'picked');
    },
    'wizard: what was typed for one server is gone with "Back"': async () => {
      await at({ ...srv, me: me('a1', 'Anna', { crew: null }) });
      await wiz({ step: 4, mode: 'server', applied: 'server', jpick: 'join', jname: 'n', jcode: 'c', v1name: 'v', v1pin: 'p', v1code: 'k' });
      await byId('wback').click();
      eq(run('[S.wiz.jpick, S.wiz.jname, S.wiz.jcode, S.wiz.v1name, S.wiz.v1pin, S.wiz.v1code].join("")'), '', 'left');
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
      await at({ onboarded: true, discord_status: false, overlay_look: { keys: { item: 'Shift+F7' } } }, 'werk', {
        'POST /api/tools/open': (b) => { opened.push(b.tool); return { ok: true }; },
        'POST /api/settings': (b) => { app.state = { ...app.state, ...b }; return { ok: true }; },
        'GET /api/status': () => ({ game: true, conn, lines: ['Titan, Level 87', 'Clearfell'] }),
      });
      ok(run("keyName('item')") && look().includes(run("keyName('item')")), 'the key to press');
      for (const b of [...doc.querySelectorAll('button')].filter((b) => b.textContent === T('tools.open'))) b.click();
      await until(() => opened.length === 3, 'three windows');
      eq(opened, ['prices', 'item', 'builds'], 'which');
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
      ok(look().includes(T('tools.item_nokey')) && !look().includes('–'), 'without a key it says where to choose one');
    },

    'builds: two pictures are asked for at a time, and what is opened last comes first': async () => {
      const src = file('buildview.js'), asked = [], open = [], box = vm.createContext({});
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
  };
};
