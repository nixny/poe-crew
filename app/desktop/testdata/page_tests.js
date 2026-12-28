// What the app's page has to do, one function each (page.js runs them). A name says what went wrong before.
'use strict';
module.exports = ({ app, run, wait, until, look, said, T, button, poll, asked, eq, ok, me, at, wiz, doc, ahead }) => {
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
    'wizard: a build link without https:// is kept': async () => {
      await at(srv);
      await wiz({ step: 7, mode: 'server', applied: 'server', charsLoaded: true, have: [], chars: [{ name: 'A', class: 'Monk', on: true, build: ' pobb.in/abc ' }, { name: 'B', on: true, build: 'https://maxroll.gg/x' }, { name: 'C', on: true, build: 'mine' }] });
      await next();
      eq(asked('POST', '/api/server/characters')[0][2].characters.map((c) => c.build_url), ['https://pobb.in/abc', 'https://maxroll.gg/x', ''], 'links');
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
  };
};
