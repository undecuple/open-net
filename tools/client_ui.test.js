const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ui = require('../app/internal/webui/assets/app.js');
const nonce = '1'.repeat(64), token = '2'.repeat(64);
const json = (value, status = 200) => new Response(JSON.stringify(value), {status, headers: {'Content-Type': 'application/json'}});
function storage(seed) {
  const data = new Map(seed ? [[ui.SESSION_KEY, seed]] : []), writes = [];
  return {data, writes, getItem: key => data.get(key), removeItem: key => data.delete(key), setItem: (key, value) => {writes.push(value); data.set(key, value);}};
}
test('private fragment is stripped before storage access and never becomes the stored API capability', async () => {
  let stripped = false;
  const store = storage(token), history = {replaceState: (_s, _t, target) => {assert.equal(target, '/'); stripped = true;}};
  const capture = ui.takeToken({hash: '#token=' + nonce, pathname: '/', search: '?ignored=1'}, history, () => {assert.equal(stripped, true); return store;});
  assert.deepEqual(capture, {bootstrap: nonce, token: ''});
  assert.equal(store.data.has(ui.SESSION_KEY), false);
  const calls = [];
  const result = await ui.openSession(capture, store, async (url, opts) => {calls.push(url); assert.equal(url, '/api/open'); assert.equal(opts.method, 'POST'); assert.equal(opts.headers.Authorization, 'Bearer ' + nonce); assert.equal(opts.body, '{}'); assert.equal(opts.credentials, 'omit'); assert.equal(opts.redirect, 'error'); return json({token});});
  assert.equal(result, token); assert.deepEqual(store.writes, [token]); assert.deepEqual(calls, ['/api/open']);
});
test('fresh invalid/spent bootstrap cannot fall back to an old session', async () => {
  const store = storage(token);
  assert.throws(() => ui.takeToken({hash: '#token=' + nonce + '&extra=1', pathname: '/'}, {replaceState() {}}, store), /private launch link/);
  assert.equal(store.data.has(ui.SESSION_KEY), false);
  const capture = ui.takeToken({hash: '#token=' + nonce, pathname: '/'}, {replaceState() {}}, store);
  await assert.rejects(ui.openSession(capture, store, async () => json({error: 'spent'}, 401)), /expired|already used/);
  assert.equal(store.data.has(ui.SESSION_KEY), false);
  await assert.rejects(ui.openSession(capture, store, async () => json({token: '<invalid>'})), /Invalid private session/);
});
test('fragment launch still works when browser storage is unavailable; reload requires a saved API key', async () => {
  let stripped = false;
  const capture = ui.takeToken({hash: '#token=' + nonce, pathname: '/local'}, {replaceState() {stripped = true;}}, () => {assert.equal(stripped, true); throw new Error('storage blocked');});
  assert.equal(await ui.openSession(capture, () => {throw new Error('blocked');}, async () => json({token})), token);
  assert.throws(() => ui.takeToken({hash: '', pathname: '/'}, {replaceState() {}}, null), /Relaunch/);
  const saved = ui.takeToken({hash: '', pathname: '/'}, {replaceState() {}}, storage(token));
  assert.equal(await ui.openSession(saved, null, () => {throw new Error('no exchange on refresh');}), token);
});
test('API requests stay on fixed local routes with header authorization and strict fetch policies', async () => {
  const calls = [], api = ui.makeAPI(token, async (url, options) => {calls.push([url, options]); return json({settings: {mode: 'play'}});});
  await api.state(); await api.post('/api/friends', {action: 'request', id: 'rp1-' + 'a'.repeat(64)});
  assert.equal(calls[0][0], '/api/state'); assert.equal(calls[0][1].method, 'GET');
  const [url, options] = calls[1]; assert.equal(url, '/api/friends'); assert.equal(options.method, 'POST'); assert.equal(options.headers.Authorization, 'Bearer ' + token); assert.equal(options.headers['Content-Type'], 'application/json'); assert.equal(options.cache, 'no-store'); assert.equal(options.credentials, 'omit'); assert.equal(options.redirect, 'error'); assert.equal(options.referrerPolicy, 'no-referrer'); assert.equal(JSON.parse(options.body).action, 'request');
  for (const foreign of ['https://example.invalid/api/state', '//example.invalid', '/api/open', '/api/state?token=' + token, '/api/exec']) await assert.rejects(api.post(foreign), /Unsupported/);
  await assert.rejects(api.post('/api/state'), /Unsupported/); assert.equal(calls.length, 2);
});
test('saved-server routes are fixed local POSTs and nothing else under that prefix is reachable', async () => {
  const calls = [], api = ui.makeAPI(token, async (url, options) => {calls.push([url, options]); return json({settings: {mode: 'play'}});});
  for (const route of ['add', 'remove', 'check', 'check-all', 'use', 'export', 'preview', 'import', 'clear-history']) await api.post('/api/servers/' + route, {server: 'h:1'});
  assert.deepEqual(calls.map(c => c[0]), ['add', 'remove', 'check', 'check-all', 'use', 'export', 'preview', 'import', 'clear-history'].map(r => '/api/servers/' + r));
  assert.ok(calls.every(c => c[1].method === 'POST' && c[1].redirect === 'error' && c[1].credentials === 'omit' && c[1].headers.Authorization === 'Bearer ' + token));
  for (const other of ['/api/servers', '/api/servers/', '/api/servers/import/', '/api/servers/../settings', '/api/servers/add?x=1', '/api/servers/history', '/api/servers/clear-history/']) await assert.rejects(api.post(other, {}), /Unsupported/);
  assert.equal(calls.length, 9);
});
test('the saved-server form sends the room watching choice and the original address pair for an edit', () => {
  const fields = {name: ' Friends ', server: ' play.example.org:36100 ', statusURL: ' https://play.example.org/status ', watching: false};
  const added = {name: 'Friends', server: 'play.example.org:36100', status_url: 'https://play.example.org/status', partner: false};
  assert.deepEqual(ui.serverFormBody(fields, null), added);
  const original = {server: 'play.example.org:36100', status_url: 'https://play.example.org/old-status'};
  assert.deepEqual(ui.serverFormBody({...fields, watching: true}, original), {...added, partner: true, replace: original});
  assert.deepEqual(ui.serverFormBody(fields, original), {...added, replace: original});
});
test('page text names room watching as the one thing contacted without a button press', () => {
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  const exception = 'you chose to show rooms for, which the app asks about every 30 seconds or so while this window is open';
  assert.equal(html.split(exception).length - 1, 3);
  assert.equal(html.split(exception + ". To stop that, untick Show this server's rooms on that server's page.").length - 1, 3, 'each exception says how to stop it');
  for (const old of ['Nothing here is contacted until you press Check', 'Nothing in it is contacted until you press Check', 'Nothing is contacted until you press a button. These', 'Nothing is contacted until you press a button, except'])assert.equal(html.includes(old), false, old);
  assert.equal(js.includes('Nothing is contacted until you do'), false);
});
test('the saved-server checkbox starts unchecked and Edit restores the saved choice', () => {
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.match(html, /<form id="servers-form">[\s\S]*?<input id="server-watch-rooms" type="checkbox" autocomplete="off">Show this server's rooms \(checked every 30 seconds\)<\/label>/);
  assert.match(js, /serverButton\('Edit', e, editServer\)/);
  assert.match(js, /\$\('server-watch-rooms'\)\.checked = e\.partner === true/);
  assert.match(js, /watching: \$\('server-watch-rooms'\)\.checked/);
  assert.match(js, /if \(e\.partner\).*'Watching rooms'/);
});
test('game routes are fixed local POSTs and nothing else under that prefix is reachable', async () => {
  const calls = [], api = ui.makeAPI(token, async (url, options) => {calls.push([url, options]); return json({settings: {mode: 'play'}});});
  for (const route of ['add', 'remove', 'use', 'play']) await api.post('/api/games/' + route, {name: 'g'});
  assert.deepEqual(calls.map(c => c[0]), ['add', 'remove', 'use', 'play'].map(r => '/api/games/' + r));
  assert.ok(calls.every(c => c[1].method === 'POST' && c[1].redirect === 'error' && c[1].credentials === 'omit' && c[1].headers.Authorization === 'Bearer ' + token));
  for (const other of ['/api/games', '/api/games/', '/api/games/use/', '/api/games/../settings', '/api/games/add?x=1', '/api/games/export', '/api/games/play/', '/api/games/start']) await assert.rejects(api.post(other, {}), /Unsupported/);
  assert.equal(calls.length, 4);
});
test('the line for a game holds only a plain address and name, and is empty otherwise', () => {
  assert.equal(ui.gameLine('play.example.org:36100', 'Gamer_9'), 'PS3_NET_ONLINE=1 PSNR_SERVER=play.example.org:36100 PS3_NP_ONLINE_ID=Gamer_9');
  assert.equal(ui.gameLine('[::1]:36100', ''), 'PS3_NET_ONLINE=1 PSNR_SERVER=[::1]:36100');
  for (const bad of ['a;touch x:1', '$(cmd):1', 'a b:1', 'a`id`:1', "a'b:1", 'a"b:1', 'a|b:1', 'a&b:1', 'a\nb:1', '', undefined, 5]) assert.equal(ui.gameLine(bad, ''), '', String(bad));
  for (const bad of ['ab', 'has space', 'a;b;c', '$(x)abc', 'x'.repeat(17)]) assert.equal(ui.gameLine('h:1', bad), '', bad);
});
test('the games panel has the ids the script uses, sits after the saved servers, and runs nothing', () => {
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8'), js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  for (const id of ['games-panel', 'games-title', 'games-count', 'games-error', 'games-form', 'game-name', 'game-server', 'game-player', 'game-title-id', 'game-program', 'game-args', 'game-args-add', 'game-args-none', 'game-save', 'game-edit-cancel', 'play-join-start', 'play-join-game', 'play-join-play', 'play-join-starts', 'games-line-box', 'games-line', 'games-line-copy', 'games-line-note', 'games-body']) assert.match(html, new RegExp('id="' + id + '"'));
  assert.ok(html.indexOf('id="servers-panel"') < html.indexOf('id="games-panel"'));
  assert.match(html, /<input id="games-line" readonly>/); assert.match(js, /renderGames\(\); renderHomeGames\(savedGames\(\)\.entries\); renderGameServers\(\);/);
  // The page never spawns, fetches or opens anything for a game: Play only asks the app, through its fixed local route.
  const games = js.slice(js.indexOf('// Games: a name'), js.indexOf('async function checkServer'));
  assert.doesNotMatch(games, /window\.open|location\.|fetch\(|spawn|exec/);
});
test('API errors are bounded text, redact capabilities and distinguish an expired session', async () => {
  const api = ui.makeAPI(token, async () => json({error: '<script>bad</script> ' + token}, 400));
  await assert.rejects(api.post('/api/settings', {}), error => error.message === '<script>bad</script> [redacted]');
  await assert.rejects(ui.makeAPI(token, async () => json({}, 401)).state(), error => error.status === 401 && /session expired/.test(error.message));
  await assert.rejects(ui.makeAPI(token, async () => new Response('{malformed')).state(), SyntaxError);
  // Refused by the strict UTF-8 decode itself, not by any other TypeError on the way.
  await assert.rejects(ui.makeAPI(token, async () => new Response(new Uint8Array([0xff]))).state(), error => error instanceof TypeError && error.code === 'ERR_ENCODING_INVALID_ENCODED_DATA');
});
test('the window key comes only from the window object, rides on every request and is redacted from errors', async () => {
  const key = 'a3'.repeat(32);
  assert.equal(ui.windowKeyOf({__rePsnWindowKey: key}), key);
  for (const bad of [{}, {__rePsnWindowKey: key.toUpperCase()}, {__rePsnWindowKey: key.slice(1)}, {__rePsnWindowKey: key + '3'}, {__rePsnWindowKey: 42}, {__rePsnWindowKey: [key]}]) assert.equal(ui.windowKeyOf(bad), '');
  assert.equal(ui.windowKeyOf(null), ''); assert.equal(ui.windowKeyOf(undefined), '');
  assert.equal(ui.windowKeyOf({get __rePsnWindowKey() { throw new Error('blocked'); }}), '');
  const calls = [], api = ui.makeAPI(token, async (url, options) => {calls.push([url, options]); return json({settings: {mode: 'play'}});}, key);
  await api.state(); await api.post('/api/games/play', {name: 'G'}); await api.export('synthetic passphrase').catch(() => {});
  assert.equal(calls.length, 3);
  for (const [, options] of calls) { assert.equal(options.headers[ui.WINDOW_HEADER], key); assert.equal(options.headers.Authorization, 'Bearer ' + token); assert.equal(options.credentials, 'omit'); }
  assert.ok(calls.every(([url, options]) => !url.includes(key) && !String(options.body || '').includes(key)), 'the key never goes in a path or a body');
  const plain = [], browser = ui.makeAPI(token, async (url, options) => {plain.push(options); return json({settings: {mode: 'play'}});});
  await browser.state(); await browser.post('/api/settings', {});
  assert.ok(plain.every(options => !(ui.WINDOW_HEADER in options.headers)), 'a page without a key sends no window header');
  await assert.rejects(ui.makeAPI(token, async () => json({error: 'refused ' + key + ' ' + token}, 403), key).post('/api/settings', {}), error => error.status === 403 && error.message === 'refused [redacted] [redacted]');
  await assert.rejects(ui.makeAPI(token, async () => json({error: 'refused here'}, 403)).post('/api/settings', {}), error => error.message === 'refused here');
});
test('a browser tab onto an app the window started says it can only look, and the key is never stored', () => {
  const key = '3'.repeat(64);
  assert.equal(ui.windowOnlyNote({window_only: true}, ''), ui.WINDOW_ONLY_NOTE);
  assert.match(ui.WINDOW_ONLY_NOTE, /open-net-app ui --browser/);
  assert.equal(ui.windowOnlyNote({window_only: true}, key), '');
  assert.equal(ui.windowOnlyNote({window_only: false}, ''), '');
  assert.equal(ui.windowOnlyNote({}, ''), ''); assert.equal(ui.windowOnlyNote(null, ''), '');
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.doesNotMatch(js, /setItem\([^)]*[wW]indowKey/);
  assert.match(js, /const windowKey = windowKeyOf\(window\); api = makeAPI\(token, fetch\.bind\(window\), windowKey\);/);
  const session = js.slice(js.indexOf('function takeToken'), js.indexOf('function catalogBody'));
  assert.doesNotMatch(session, /windowKey|__rePsnWindowKey/, 'the launch exchange and session storage never see the key');
});
test('catalog preview does not erase duplicate/case-alias/unknown input from backend validation', () => {
  const raw = '{"title_id":"ONE","title_id":"TWO","Title_ID":"ALIAS","unknown":true}';
  const posted = JSON.parse(JSON.stringify(ui.catalogBody(raw)));
  assert.equal(posted.catalog, raw); assert.equal(typeof posted.catalog, 'string');
  assert.throws(() => ui.catalogBody('{malformed'), SyntaxError);
  assert.throws(() => ui.catalogBody('[]'), /JSON object/);
  assert.throws(() => ui.catalogBody(' '.repeat(4 * 1024 * 1024 + 1)), /4 MiB/);
});
test('backup transport accepts ciphertext only and enforces streaming/decoded size limits', async () => {
  const archive = new Uint8Array(64); archive.set(new TextEncoder().encode('RPSNBAK1'));
  const api = ui.makeAPI(token, async () => new Response(archive, {headers: {'Content-Type': 'application/octet-stream'}}));
  assert.deepEqual(await api.export('synthetic passphrase'), archive);
  await assert.rejects(ui.makeAPI(token, async () => json({seed: 'unexpected'})).export('synthetic passphrase'), /encrypted backup/);
  await assert.rejects(ui.makeAPI(token, async () => new Response(new Uint8Array(64), {headers: {'Content-Type': 'application/octet-stream'}})).export('synthetic passphrase'), /supported encrypted/);
  const chunks = new ReadableStream({start(controller) {controller.enqueue(new Uint8Array(8)); controller.enqueue(new Uint8Array(9)); controller.close();}});
  await assert.rejects(ui.responseBytes(new Response(chunks), 16), /size limit/);
  await assert.rejects(ui.responseBytes(new Response('small', {headers: {'Content-Length': '99'}}), 16), /size limit/);
  assert.throws(() => ui.base64(new Uint8Array(ui.MAX_ARCHIVE + 1)), /size limit/);
  const bytes = new Uint8Array([0, 1, 127, 128, 255]); assert.deepEqual([...Buffer.from(ui.base64(bytes), 'base64')], [...bytes]);
});
test('role and target policies keep player and operator contexts separate', () => {
  for (const role of ['', 'play', 'host', 'both']) {assert.equal(ui.personal(role), ['play', 'both'].includes(role)); assert.equal(ui.hosting(role), ['host', 'both'].includes(role));}
  assert.equal(ui.clientAddress('0.0.0.0:36100'), '127.0.0.1:36100'); assert.equal(ui.clientAddress('[::]:36100'), '[::1]:36100'); assert.equal(ui.clientAddress('192.0.2.2:36100'), '192.0.2.2:36100');
  assert.equal(ui.localBind('127.0.0.1:36100'), true); assert.equal(ui.localBind('[::1]:36100'), true); assert.equal(ui.localBind('0.0.0.0:36100'), false);
  const state = {settings: {social_origin: 'https://one.example.invalid/'}, profile: {relays: [{origin: 'https://two.example.invalid', state: {friends: ['other']}}, {origin: 'https://one.example.invalid', state: {friends: ['selected']}}]}};
  assert.deepEqual(ui.selectedRelay(state).state.friends, ['selected']); state.settings.social_origin = 'https://unknown.example.invalid'; assert.equal(ui.selectedRelay(state), undefined);
});
test('ageWords gives plain elapsed time', () => {
  const now = 1_000_000_000;
  assert.equal(ui.ageWords(0, now), 'not checked');
  assert.equal(ui.ageWords(now - 12000, now), '12 s ago');
  assert.equal(ui.ageWords(now + 5000, now), '0 s ago');
  assert.equal(ui.ageWords(now - 59000, now), '59 s ago');
  assert.equal(ui.ageWords(now - 180000, now), '3 min ago');
  assert.equal(ui.ageWords(now - 3600000, now), '1 h ago');
  assert.equal(ui.ageWords(now - 86399000, now), '23 h ago');
  assert.equal(ui.ageWords(now - 86400000, now), '1 day ago');
  assert.equal(ui.ageWords(now - 3 * 86400000, now), '3 days ago');
});
test('historyLine says how a saved server did over its kept checks, or a dash', () => {
  assert.equal(ui.historyLine(undefined), '—');
  assert.equal(ui.historyLine({checks: 0, reachable: 0, best_ms: 0, worst_ms: 0, last_at: 0, last: []}), '—');
  assert.equal(ui.historyLine({checks: 10, reachable: 9, best_ms: 18, worst_ms: 240}), 'Answered 9 of last 10 · best 18 ms, worst 240 ms');
  assert.equal(ui.historyLine({checks: 3, reachable: 0, best_ms: 0, worst_ms: 0}), 'Answered 0 of last 3');
  assert.equal(ui.historyLine({checks: 4, reachable: 1, best_ms: 33, worst_ms: 33}), 'Answered 1 of last 4 · 33 ms');
  assert.equal(ui.historyLine({checks: 2, reachable: 2, best_ms: 7, worst_ms: 7}), 'Answered 2 of last 2 · 7 ms');
  assert.equal(ui.historyLine({checks: 1, reachable: 1, best_ms: 12, worst_ms: 12}), 'Answered the one check so far · 12 ms');
  assert.equal(ui.historyLine({checks: 1, reachable: 0}), 'No answer at the one check so far');
  assert.equal(ui.historyLine({checks: 2, reachable: 5, best_ms: 1, worst_ms: 2}), 'Answered 2 of last 2 · best 1 ms, worst 2 ms', 'reachable never exceeds checks');
  assert.equal(ui.historyLine({checks: 'x', reachable: 1}), '—');
});
test('historySpark draws one glyph per kept check by ping band and a cross for unreachable, with the same in words', () => {
  const h = {checks: 6, last: [[1, 18], [1, 99], [1, 100], [1, 249], [0, 0], [1, 250]]};
  assert.equal(ui.historySpark(h), '▂▂▅▅✕█');
  assert.equal(ui.historySparkLabel(h), 'Last 6 checks, oldest first: fast, fast, OK, OK, no answer, slow');
  assert.equal(ui.historySpark({last: [[1, 0]]}), '▂', 'a sub-millisecond round trip is fast');
  assert.equal(ui.historySparkLabel({last: [[0, 0]]}), 'Last check: no answer');
  assert.equal(ui.historySpark(undefined), ''); assert.equal(ui.historySparkLabel({last: []}), '');
  assert.equal(ui.historySpark({last: [[1, 5], 'junk', [1]]}), '▂', 'malformed rows are skipped');
  const many = {last: Array.from({length: 14}, (_, i) => [i % 2, i % 2 ? 300 : 0])};
  assert.equal([...ui.historySpark(many)].length, 10, 'never more than ten glyphs');
  assert.doesNotMatch(ui.historySparkLabel(h), /[▂▅█✕]/, 'the spoken form has no glyphs');
});
test('historyAge uses ageWords for the newest kept check only', () => {
  const now = 1_000_000_000;
  assert.equal(ui.historyAge({last_at: now - 180000}, now), 'Checked 3 min ago');
  assert.equal(ui.historyAge({last_at: 0}, now), '');
  assert.equal(ui.historyAge(undefined, now), '');
});
test('historyClearWords counts only servers with kept checks', () => {
  assert.deepEqual(ui.historyClearWords([]), {count: 0, text: 'There is no check history to clear.'});
  assert.equal(ui.historyClearWords([{history: {checks: 0}}, {}]).count, 0);
  const one = ui.historyClearWords([{history: {checks: 3}}, {history: {checks: 0}}]);
  assert.equal(one.count, 1); assert.match(one.text, /of 1 saved server on this computer\. Your saved servers and their latest result stay\./);
  assert.match(ui.historyClearWords([{history: {checks: 3}}, {history: {checks: 1}}]).text, /of 2 saved servers/);
});
test('Clear history is on the Saved servers page with an in-page step, and Home has none', () => {
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8'), js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  const panel = html.slice(html.indexOf('id="servers-panel"'), html.indexOf('id="games-panel"'));
  for (const id of ['servers-history-clear', 'servers-history-confirm', 'servers-history-go', 'servers-history-cancel']) assert.ok(panel.includes('id="' + id + '"'), id);
  assert.match(panel, /<th scope="col">Recent checks<\/th>/);
  assert.equal((html.match(/servers-history-clear/g) || []).length, 1, 'one Clear history button only');
  assert.doesNotMatch(js, /window\.confirm|[^.\w]confirm\(\s*['"]Clear/, 'clearing never uses a browser or dialog prompt');
});
test('setupSteps computes rows from state alone for each role', () => {
  const play = {settings: {mode: 'play', server: '', status_url: '', name: ''}, host: {running: false, address: ''}, play: {checked_at: 0}};
  assert.deepEqual(ui.setupSteps(play).map(s => [s.id, s.done]), [['server', false], ['name', false], ['check', false]]);
  play.settings.server = 'play.example.org:36100'; play.settings.name = 'player1'; play.play.checked_at = 5;
  assert.deepEqual(ui.setupSteps(play).map(s => s.done), [true, true, true]);
  assert.match(ui.setupSteps(play)[1].detail, /Not checked, not protected by a password/);
  const host = {settings: {mode: 'host', host_address: '127.0.0.1:36100'}, host: {running: false, address: ''}, play: {checked_at: 0}};
  let rows = ui.setupSteps(host);
  assert.deepEqual(rows.map(s => [s.id, s.done]), [['listen', true], ['running', false], ['share', false]]);
  assert.match(rows[0].detail, /Friends cannot reach it/);
  host.host = {running: true, address: '127.0.0.1:36100'}; assert.equal(ui.setupSteps(host)[2].done, false);
  host.host = {running: true, address: '192.0.2.2:36100'}; assert.equal(ui.setupSteps(host)[2].done, true);
  assert.equal(ui.setupSteps({...host, settings: {mode: 'both', host_address: '192.0.2.2:36100'}}).length, 6);
  assert.ok(ui.setupSteps(play).every(s => ['play', 'settings', 'host'].includes(s.page)));
});
test('the setup checklist makes no request before its button is pressed', async () => {
  const calls = [];
  const api = ui.makeAPI(token, async (url, options) => {calls.push(url); return json({settings: {mode: 'play'}});});
  const state = {settings: {mode: 'play', server: 'play.example.org:36100'}, host: {}, play: {}};
  ui.setupSteps(state); ui.ageWords(0, Date.now());
  assert.equal(calls.length, 0);
  await api.post('/api/settings', {...state.settings, setup_done: true});
  assert.deepEqual(calls, ['/api/settings']);
});
test('setup_done has no form control but the settings draft carries it', () => {
  const root = path.join(__dirname, '../app/internal/webui/assets'), html = fs.readFileSync(path.join(root, 'index.html'), 'utf8'), js = fs.readFileSync(path.join(root, 'app.js'), 'utf8');
  assert.doesNotMatch(js, /settingFields = \{[^}]*setup_done/); assert.match(js, /out\.setup_done = !!state\.settings\.setup_done/); assert.match(js, /mode: b\.dataset\.role, \.\.\.\(state\.settings\.mode \? \{\} : \{setup_done: false\}\)/);
  for (const id of ['setup', 'setup-list', 'setup-count', 'setup-skip', 'play-age', 'play-next', 'play-rooms-note', 'play-copy', 'play-copy-text', 'play-copy-btn', 'play-copy-note', 'play-hints', 'play-hints-list', 'play-saved', 'play-saved-pick', 'play-saved-select', 'play-saved-note', 'play-saved-empty', 'play-saved-manage', 'servers-title']) assert.match(html, new RegExp('id="' + id + '"'));
});
test('roomsNote says what an empty or partial room list means', () => {
  const ok = {status: 'reachable', rooms: [], unlisted: 0};
  assert.equal(ui.roomsNote({status: 'unchecked'}), '');
  assert.equal(ui.roomsNote({status: 'unavailable', source: 'game_connection'}), '');
  assert.match(ui.roomsNote({...ok, source: 'game_connection', titled: false}), /reached, but no rooms are listed because no title ID or status URL was set/);
  assert.match(ui.roomsNote({...ok, source: 'game_connection', titled: false, status_fallback: true}), /status URL could not be read.*no title ID or status URL/);
  assert.match(ui.roomsNote({...ok, source: 'game_connection', titled: true}), /lists no rooms for this title ID/);
  assert.equal(ui.roomsNote({...ok, source: 'game_connection', titled: true, rooms: [{id: '1'}]}), '');
  assert.match(ui.roomsNote({...ok, source: 'status_page'}), /status page lists no public rooms/);
  assert.match(ui.roomsNote({...ok, source: 'status_page', unlisted: 1}), /counts 1 unlisted room on this server, without names/);
  assert.match(ui.roomsNote({...ok, source: 'status_page', unlisted: 4, rooms: [{id: '1'}]}), /counts 4 unlisted rooms on this server/);
  assert.doesNotMatch(ui.roomsNote({...ok, source: 'game_connection', titled: true}), /unlisted/);
  assert.match(ui.roomsNote({...ok, source: 'status_page', titled: true}), /no public rooms for this title ID/);
  assert.match(ui.roomsNote({...ok, source: 'status_page', titled: true, unlisted: 3, rooms: [{id: '1'}]}), /3 unlisted rooms on this server, for any title/);
  assert.match(ui.roomsNote({...ok, source: 'game_connection', titled: true, status_fallback: true}), /status URL could not be read.*no rooms for this title ID/);
});
test('failureHints picks "may" hints by failure kind and never claims a cause', () => {
  assert.deepEqual(ui.failureHints({status: 'reachable'}), []);
  assert.deepEqual(ui.failureHints(null), []);
  const of = p => ui.failureHints({status: 'unavailable', ...p});
  assert.match(of({kind: 'refused'}).join(' '), /port may be wrong.*may not be running/);
  assert.doesNotMatch(of({kind: 'refused'}).join(' '), /firewall|token/);
  assert.match(of({kind: 'timeout'}).join(' '), /firewall or router may be blocking/);
  assert.match(of({kind: 'status'}).join(' '), /status URL may be mistyped/);
  assert.match(of({kind: 'status'}).join(' '), /may need an access token/);
  assert.match(of({kind: 'timeout', used_status_url: true}).join(' '), /may need an access token/);
  assert.deepEqual(of({kind: 'surprise'}), of({kind: 'other'}));
  assert.deepEqual(of({}), of({kind: 'other'}));
  for (const kind of ['refused', 'timeout', 'status', 'other', '']) for (const h of of({kind, used_status_url: true})) assert.match(h, /\bmay\b/, h);
});
test('copyText reports copied or manual and never throws', async () => {
  const written = [];
  assert.equal(await ui.copyText('play.example.org:36100', {writeText: async v => {written.push(v);}}), 'copied');
  assert.deepEqual(written, ['play.example.org:36100']);
  assert.equal(await ui.copyText('play.example.org:36100', {writeText: async () => {throw new Error('blocked');}}), 'manual');
  assert.equal(await ui.copyText('play.example.org:36100', {writeText: () => {throw new Error('blocked');}}), 'manual');
  assert.equal(await ui.copyText('play.example.org:36100', undefined), 'manual');
  assert.equal(await ui.copyText('play.example.org:36100', {}), 'manual');
  assert.equal(await ui.copyText('', {writeText: async () => {throw new Error('must not be called');}}), 'manual');
});
test('Copy address on saved servers: note words, markup id, and no dirty flag or request', () => {
  assert.equal(ui.copyAddressNote('copied', 'play.example.org:36100'), 'play.example.org:36100 copied.');
  assert.match(ui.copyAddressNote('manual', 'play.example.org:36100'), /selected: press Ctrl\+C/);
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8'), js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.equal(ui.copyAddressLabel("Friends' server"), "Copy address of Friends' server");
  assert.match(html, /id="servers-copy-note" role="status" aria-live="polite" hidden>/);
  const body = js.slice(js.indexOf('function copyButton'), js.indexOf('function serverButton'));
  assert.doesNotMatch(body, /Dirty|api\.|fetch|mutates/);
  assert.match(js, /serversKey = key; copyNote\(''\)/);
  assert.match(js.slice(js.indexOf('async function removeServer'), js.indexOf('async function checkAllServers')), /copyNote\(''\)/);
});
test('the Play helpers and the copy decision make no request', async () => {
  const calls = [], real = globalThis.fetch;
  globalThis.fetch = async url => {calls.push(url); return json({});};
  try {
    ui.roomsNote({status: 'reachable', source: 'status_page', rooms: [], unlisted: 2}); ui.failureHints({status: 'unavailable', kind: 'timeout'});
    await ui.copyText('play.example.org:36100', {}); await ui.copyText('play.example.org:36100', {writeText: async () => {}});
  } finally {globalThis.fetch = real;}
  assert.deepEqual(calls, []);
});
test('a local GET begun before an action cannot overwrite that action with an old role', async () => {
  const guard = ui.readGuard(), renders = []; let release;
  const old = new Promise(resolve => {release = resolve;}), generation = guard.capture();
  const read = old.then(value => {if (guard.current(generation)) renders.push(value);});
  guard.invalidate(); renders.push('new host role'); release('old play role'); await read;
  assert.deepEqual(renders, ['new host role']);
  const fresh = guard.capture(); assert.equal(guard.current(fresh), true);
});
test('HTML uses local assets, labeled forms and distinct role cards without executable content injection', () => {
  const root = path.join(__dirname, '../app/internal/webui/assets'), html = fs.readFileSync(path.join(root, 'index.html'), 'utf8'), js = fs.readFileSync(path.join(root, 'app.js'), 'utf8');
  const ids = [...html.matchAll(/\bid="([^"]+)"/g)].map(x => x[1]); assert.equal(new Set(ids).size, ids.length);
  for (const id of ['play-form', 'host-form', 'profile-create-form', 'catalog-form', 'friend-request-form', 'export-form', 'restore-form', 'settings-form', 'confirm-dialog']) assert.ok(ids.includes(id), id);
  for (const role of ['play', 'host', 'both']) assert.match(html, new RegExp('class="role-card" data-role="' + role + '"'));
  assert.match(html, /script defer src="\/app.js"/); assert.match(html, /href="\/app.css"/); assert.doesNotMatch(html, /<script[^>]*>[^<]+|\son\w+=|style=|(?:src|href)="https?:/i);
  assert.doesNotMatch(js, /\.innerHTML|\.outerHTML|insertAdjacentHTML|\beval\(|new Function|localStorage/);
  for (const input of ['export-passphrase', 'export-confirm', 'restore-passphrase']) assert.match(html, new RegExp('id="' + input + '" type="password"'));
  assert.equal(ui.clean('\x1b[31mname\u202espoof'), '[31mnamespoof');
  // Line and paragraph separators and invisible characters, which the app refuses in a program path or argument, are dropped.
  for (const c of ['\u2028', '\u2029', '\u00ad', '\u034f', '\u180e', '\u200b', '\u200c', '\u200d', '\u2060', '\u2064', '\ufeff', '\ufe00', '\ufe0f', '\u{e0100}', '\u{e01ef}']) assert.equal(ui.clean('a' + c + 'b'), 'ab', 'U+' + c.codePointAt(0).toString(16));
  assert.equal(ui.clean('caf\u00e9 \u65e5\u672c \u2764 \u{1f3ae}'), 'caf\u00e9 \u65e5\u672c \u2764 \u{1f3ae}');
});
test('every static id that app.js looks up exists in index.html', () => {
  const root = path.join(__dirname, '../app/internal/webui/assets'), html = fs.readFileSync(path.join(root, 'index.html'), 'utf8'), js = fs.readFileSync(path.join(root, 'app.js'), 'utf8');
  const ids = new Set([...html.matchAll(/\bid="([^"]+)"/g)].map(x => x[1]));
  // Matches $('id'), text('id', ...), show('id', ...), submit('id', ...) and tableRows('id', ...): a quoted literal followed by , or ).
  // A literal followed by anything else, such as $('page-' + currentPage), is built at run time and is covered by the allow-list below.
  const lookup = /(?:\$|\b(?:text|show|submit|tableRows))\(\s*'([a-z][a-z0-9-]*)'\s*[,)]/g;
  const used = new Set([...js.matchAll(lookup)].map(x => x[1]));
  assert.ok(used.size > 50, 'the scan found only ' + used.size + ' ids; the pattern no longer matches the helpers');
  assert.deepEqual([...used].filter(id => !ids.has(id)), [], 'ids read by app.js but missing from index.html');
  // Ids app.js reads through a variable, so the scan above cannot see them. Each is listed with where it is built.
  const dynamic = [
    ...[...js.matchAll(/'(setting-[a-z-]+)'/g)].map(x => x[1]), // settingFields values, read with $(id) in fillSettings
    ...[...html.matchAll(/data-page="([a-z]+)"/g)].map(x => 'page-' + x[1]) // focusPage() reads $('page-' + currentPage)
  ];
  assert.ok(dynamic.length > 8);
  assert.deepEqual(dynamic.filter(id => !ids.has(id)), [], 'dynamically read ids missing from index.html');
  assert.match(js, /\$\('page-' \+ currentPage\)/); assert.match(js, /const settingFields = \{/);
});
// The picker lives after app.js's browser-only early return, so these tests cut its source out and run it against a small fake DOM.
// Each cut is asserted to exist, so a rename fails loudly instead of leaving a test that checks nothing.
function pickerHarness(list, fields = {}) {
  const src = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  const start = src.indexOf('let pickerKey'), end = src.indexOf('let serverKey =');
  assert.ok(start > 0 && end > start, 'picker block not found');
  const change = src.match(/\$\('play-saved-select'\)\.addEventListener\('change', async \(\) => \{[\s\S]*?\n  \}\);/), input = src.match(/\$\('play-form'\)\.addEventListener\('input', event => \{[^\n]*\}\);/), manage = src.match(/\$\('play-saved-manage'\)\.addEventListener\('click', [^\n]*\);/);
  assert.ok(change && input && manage, 'picker listeners not found');
  const els = {}, handlers = {};
  const select = () => { let value = '', options = []; return {get value() {return value;}, set value(v) {value = options.some(o => o.value === v) ? v : '';}, get options() {return options;}, replaceChildren(f) {options = f.items; value = options.length ? options[0].value : '';}}; };
  const $ = id => els[id] || (els[id] = Object.assign(id === 'play-saved-select' ? select() : {value: '', hidden: false, textContent: '', focused: false, focus() {this.focused = true;}}, {addEventListener(type, fn) {handlers[id + ':' + type] = fn;}}));
  for (const [id, value] of Object.entries(fields)) $(id).value = value;
  $('play-saved-note');
  const confirms = [], requests = [], trap = new Proxy({}, {get: () => () => {requests.push('api'); throw new Error('request made');}});
  const doc = {createDocumentFragment: () => ({items: [], append(...n) {this.items.push(...n);}})};
  const text = (id, value) => { $(id).textContent = value; }, show = (id, visible) => { $(id).hidden = !visible; }, node = (tag, value) => ({tag, textContent: value, value: ''});
  const body = src.slice(start, end) + change[0] + input[0] + manage[0] + '\nreturn {renderPicker, syncPicked, entries: () => pickerEntries, dirty: () => playDirty};';
  const h = {answer: true}, state = {settings: {server: fields.__saved_server || '', status_url: ''}}, confirm = async (title) => { confirms.push(title); return h.answer; };
  const run = new Function('$', 'text', 'show', 'node', 'savedServers', 'document', 'api', 'fetch', 'state', 'confirm', 'controls', 'localBind', 'let playDirty = false;\n' + body)($, text, show, node, () => list, doc, trap, () => {requests.push('fetch');}, state, confirm, () => {}, ui.localBind);
  return Object.assign(h, {els, handlers, requests, confirms, run, list});
}
const entry = (name, server, extra = {}) => ({name, server, status_url: '', ...extra});
test('picker options follow the saved list: a prompt first, one option per entry, local ones labelled', () => {
  const h = pickerHarness({entries: [entry('Friends', 'play.example.org:36100'), entry('Home', '192.0.2.2:36100', {local: true, status_url: 'https://relay.example.org/status'})], max: 64});
  h.run.renderPicker();
  const options = h.els['play-saved-select'].options;
  assert.deepEqual(options.map(o => [o.value, o.textContent]), [['', 'Choose a saved server'], ['0', 'Friends · play.example.org:36100'], ['1', 'Home · 192.0.2.2:36100 · local network address']]);
  assert.equal(h.els['play-saved-pick'].hidden, false); assert.equal(h.els['play-saved-empty'].hidden, true);
  assert.equal(h.els['play-saved-select'].value, '');
});
test('an empty saved list hides the picker and shows the empty note, with the prompt as the only option', () => {
  const h = pickerHarness({entries: [], max: 64});
  h.run.renderPicker();
  assert.equal(h.els['play-saved-pick'].hidden, true); assert.equal(h.els['play-saved-empty'].hidden, false);
  assert.deepEqual(h.els['play-saved-select'].options.map(o => o.value), ['']);
  const none = pickerHarness({}); none.run.renderPicker();
  assert.equal(none.els['play-saved-pick'].hidden, true); assert.equal(none.els['play-saved-empty'].hidden, false);
});
test('the picker is capped at the list maximum', () => {
  const h = pickerHarness({entries: [entry('a', 'a:1'), entry('b', 'b:1'), entry('c', 'c:1')], max: 2});
  h.run.renderPicker();
  assert.equal(h.els['play-saved-select'].options.length, 3);
});
test('the picker is not rebuilt for a check result, but is for a changed name, address, status URL or local flag', () => {
  const list = {entries: [entry('Friends', 'play.example.org:36100')], max: 64}, h = pickerHarness(list);
  h.run.renderPicker();
  const first = h.els['play-saved-select'].options;
  list.entries[0] = {...list.entries[0], status: 'reachable', checked_at: 5, rooms: 3}; h.run.renderPicker();
  assert.equal(h.els['play-saved-select'].options, first, 'a check result rebuilt the options');
  for (const change of [{name: 'Renamed'}, {server: 'other.example.org:36100'}, {status_url: 'https://relay.example.org/status'}, {local: true}]) {
    const before = h.els['play-saved-select'].options; list.entries[0] = {...list.entries[0], ...change}; h.run.renderPicker();
    assert.notEqual(h.els['play-saved-select'].options, before, JSON.stringify(change));
  }
});
test('choosing an entry fills the two fields, marks the form edited, and makes no request', async () => {
  const h = pickerHarness({entries: [entry('Friends', 'play.example.org:36100', {status_url: 'https://relay.example.org/status'}), entry('Plain', 'plain.example.org:36100')], max: 64}, {'play-server': 'old:1', 'play-status-url': 'https://old.example.org/status'});
  h.run.renderPicker();
  const select = h.els['play-saved-select'];
  select.value = '0'; await h.handlers['play-saved-select:change']();
  assert.equal(h.els['play-server'].value, 'play.example.org:36100'); assert.equal(h.els['play-status-url'].value, 'https://relay.example.org/status');
  assert.equal(h.run.dirty(), true); assert.match(h.els['play-saved-note'].textContent, /Filled in Friends with its status URL\. Nothing was contacted/);
  select.value = '1'; await h.handlers['play-saved-select:change']();
  assert.equal(h.els['play-status-url'].value, '', 'an entry without a status URL must clear the old one');
  assert.match(h.els['play-saved-note'].textContent, /cleared the status URL/);
  assert.deepEqual(h.requests, []);
});
test('choosing the prompt changes nothing and clears the note', async () => {
  const h = pickerHarness({entries: [entry('Friends', 'play.example.org:36100')], max: 64}, {'play-server': 'typed:1'});
  h.run.renderPicker(); h.els['play-saved-note'].textContent = 'stale';
  await h.handlers['play-saved-select:change']();
  assert.equal(h.els['play-server'].value, 'typed:1'); assert.equal(h.run.dirty(), false); assert.equal(h.els['play-saved-note'].textContent, ''); assert.deepEqual(h.requests, []);
});
test('choosing an entry asks first when typed text is neither saved nor in the settings, and keeps it on cancel', async () => {
  const h = pickerHarness({entries: [entry('Friends', 'play.example.org:36100')], max: 64}, {'play-server': 'typed:1', 'play-status-url': ''});
  h.run.renderPicker(); h.answer = false;
  h.els['play-saved-select'].value = '0'; await h.handlers['play-saved-select:change']();
  assert.equal(h.confirms.length, 1); assert.equal(h.els['play-server'].value, 'typed:1'); assert.equal(h.els['play-saved-select'].value, '');
  h.answer = true; h.els['play-saved-select'].value = '0'; await h.handlers['play-saved-select:change']();
  assert.equal(h.confirms.length, 2); assert.equal(h.els['play-server'].value, 'play.example.org:36100'); assert.deepEqual(h.requests, []);
});
test('the picker shows the matching entry, and the prompt once the fields are edited or no entry matches', () => {
  const h = pickerHarness({entries: [entry('A', 'a.example.org:1'), entry('B', 'b.example.org:1', {status_url: 'https://b.example.org/status'})], max: 64}, {'play-server': 'b.example.org:1', 'play-status-url': 'https://b.example.org/status'});
  h.run.renderPicker();
  assert.equal(h.els['play-saved-select'].value, '1');
  h.els['play-status-url'].value = ''; h.els['play-saved-note'].textContent = 'Filled in B'; h.run.syncPicked();
  assert.equal(h.els['play-saved-select'].value, '', 'the same address with a different status URL is a different target');
  assert.equal(h.els['play-saved-note'].textContent, '');
  h.els['play-server'].value = 'a.example.org:1'; h.run.syncPicked(); assert.equal(h.els['play-saved-select'].value, '0');
  h.els['play-server'].value = 'nobody:1'; h.run.syncPicked(); assert.equal(h.els['play-saved-select'].value, '');
});
test('a rebuild keeps the chosen entry by address even when its position moves, and drops it when removed', () => {
  const list = {entries: [entry('A', 'a.example.org:1'), entry('B', 'b.example.org:1')], max: 64}, h = pickerHarness(list, {'play-server': 'b.example.org:1'});
  h.run.renderPicker(); assert.equal(h.els['play-saved-select'].value, '1');
  list.entries = [entry('Z', 'z.example.org:1'), entry('A', 'a.example.org:1'), entry('B', 'b.example.org:1')]; h.run.renderPicker();
  assert.equal(h.els['play-saved-select'].value, '2');
  list.entries = [entry('A', 'a.example.org:1')]; h.run.renderPicker();
  assert.equal(h.els['play-saved-select'].value, '');
});
test('typing in the Play form resyncs the picker, but the picker own input event does not', () => {
  const h = pickerHarness({entries: [entry('A', 'a.example.org:1')], max: 64}, {'play-server': 'a.example.org:1'});
  h.run.renderPicker(); assert.equal(h.els['play-saved-select'].value, '0');
  h.els['play-server'].value = 'a.example.org:2'; h.handlers['play-form:input']({target: {id: 'play-server'}});
  assert.equal(h.els['play-saved-select'].value, ''); assert.equal(h.run.dirty(), true);
  h.els['play-server'].value = 'a.example.org:1'; h.run.syncPicked(); assert.equal(h.els['play-saved-select'].value, '0');
  h.els['play-server'].value = 'stale:9'; h.handlers['play-form:input']({target: {id: 'play-saved-select'}});
  assert.equal(h.els['play-saved-select'].value, '0', 'the picker input event fires before change and must not resync');
});
test('Manage saved servers moves focus to the heading and contacts nothing', () => {
  const h = pickerHarness({entries: [], max: 64});
  h.handlers['play-saved-manage:click']();
  assert.equal(h.els['servers-title'].focused, true); assert.equal(h.els['servers-title'].tabIndex, -1); assert.deepEqual(h.requests, []);
});
test('the picker is redrawn on every state read and resynced when the settings fields are filled', () => {
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.match(js, /renderServers\(\); renderPicker\(\);/);
  assert.match(js, /text\('settings-dirty', [^\n]*\);\n    syncPicked\(\);/);
});
test('the picker markup sits in the Play form, starts empty and hidden-safe, and the heading it focuses is the saved-servers one', () => {
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  assert.match(html, /<form id="play-form"[^>]*>\s*(?:<h2>[^<]*<\/h2>\s*)?<div class="saved-pick" id="play-saved">/);
  assert.match(html, /<select id="play-saved-select"><option value="">Choose a saved server<\/option><\/select>/);
  assert.match(html, /id="play-saved-empty" hidden>/); assert.match(html, /<button type="button" id="play-saved-manage">/);
  assert.match(html, /<h2 id="servers-title">Saved servers<\/h2>/);
});
test('inviteKind words each kind plainly and falls back to the cautious one', () => {
  assert.match(ui.inviteKind('loopback').note, /Only this computer/);
  assert.match(ui.inviteKind('link-local').note, /Other computers cannot reach it/);
  assert.match(ui.inviteKind('private').note, /same network, or on the same VPN/);
  assert.equal(ui.inviteKind('other').label, 'May be reachable from outside');
  assert.doesNotMatch(ui.inviteKind('other').note, /public address|your address is/i);
  for (const unknown of ['', 'weird', undefined, 'constructor', '__proto__']) assert.equal(ui.inviteKind(unknown), ui.inviteKind('other'));
});
test('inviteLoopbackOnly trusts the server answer and otherwise reads the bind', () => {
  const run = address => ({host: {running: true, address}});
  assert.equal(ui.inviteLoopbackOnly(run('127.0.0.1:36100'), null), true);
  assert.equal(ui.inviteLoopbackOnly(run('[::1]:36100'), {failed: true}), true);
  assert.equal(ui.inviteLoopbackOnly(run('0.0.0.0:36100'), null), false);
  assert.equal(ui.inviteLoopbackOnly(run('192.0.2.2:36100'), null), false);
  assert.equal(ui.inviteLoopbackOnly(run('127.0.0.2:36100'), {loopback_only: true}), true);
  assert.equal(ui.inviteLoopbackOnly(run('127.0.0.1:36100'), {loopback_only: false}), false);
  assert.equal(ui.inviteLoopbackOnly({host: {running: false, address: '127.0.0.1:36100'}}, null), false);
});
test('inviteWanted asks for addresses only on the Host page with a running host', () => {
  const state = {settings: {mode: 'host'}, host: {running: true, address: '0.0.0.0:36100', started_at: 7}};
  assert.equal(ui.inviteWanted(state, 'host'), '0.0.0.0:36100|7');
  for (const page of ['home', 'play', 'settings']) assert.equal(ui.inviteWanted(state, page), '');
  assert.equal(ui.inviteWanted({...state, host: {...state.host, running: false}}, 'host'), '');
  assert.equal(ui.inviteWanted({...state, settings: {mode: 'play'}}, 'host'), '');
  assert.equal(ui.inviteWanted({settings: {}, host: {running: true, address: 'x:1'}}, 'host'), '');
  assert.equal(ui.inviteWanted(null, 'host'), '');
  assert.notEqual(ui.inviteWanted({...state, host: {...state.host, started_at: 8}}, 'host'), ui.inviteWanted(state, 'host'));
});
test('the address list route is a known action, and the page never polls or fetches it from the state read', async () => {
  const calls = [];
  const api = ui.makeAPI(token, async (url, options) => {calls.push([url, options.method]); return json({addresses: []});});
  await api.post('/api/host/invite'); assert.deepEqual(calls, [['/api/host/invite', 'POST']]);
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.equal([...js.matchAll(/api\.post\('\/api\/host\/invite'/g)].length, 1);
  assert.doesNotMatch(js, /setInterval\([^)]*[iI]nvite/);
  const read = js.slice(js.indexOf('async function readState'), js.indexOf('function friendAction'));
  assert.doesNotMatch(read, /[iI]nvite/);
});
test('the host invite markup has the ids the script uses, a status role for the warning, and no external address lookup', () => {
  const root = path.join(__dirname, '../app/internal/webui/assets'), html = fs.readFileSync(path.join(root, 'index.html'), 'utf8'), js = fs.readFileSync(path.join(root, 'app.js'), 'utf8');
  for (const id of ['host-invite', 'host-invite-bind', 'host-invite-warning', 'host-invite-list', 'host-invite-list-note', 'host-invite-copy-note', 'host-invite-refresh']) assert.match(html, new RegExp('id="' + id + '"'));
  assert.match(html, /id="host-invite-warning" role="status"/); assert.match(html, /id="host-invite-copy-note" role="status"/);
  assert.match(html, /id="host-invite" hidden/);
  assert.match(js, /Warning: only this computer can connect/);
  assert.doesNotMatch(js, /https?:\/\/(?!www\.w3\.org)/);
});

test('the invite link route is a known action, called only from the button, and its QR code is shown as an image, not markup', async () => {
  const calls = [];
  const api = ui.makeAPI(token, async (url, options) => {calls.push([url, options.method]); return json({link: 'open-net://add?server=192.0.2.10&port=36100', server: '192.0.2.10:36100'});});
  await api.post('/api/host/invite-link', {address: '192.0.2.10', name: ''}); assert.deepEqual(calls, [['/api/host/invite-link', 'POST']]);
  const root = path.join(__dirname, '../app/internal/webui/assets'), html = fs.readFileSync(path.join(root, 'index.html'), 'utf8'), js = fs.readFileSync(path.join(root, 'app.js'), 'utf8');
  assert.equal([...js.matchAll(/api\.post\('\/api\/host\/invite-link'/g)].length, 1);
  assert.equal([...js.matchAll(/makeInviteLink\(/g)].length, 4); // its definition, the two buttons and Enter in a field
  for (const id of ['host-invite-address', 'host-invite-name', 'host-invite-make', 'host-invite-link-box', 'host-invite-link', 'host-invite-link-copy', 'host-invite-qr', 'host-invite-link-note']) assert.match(html, new RegExp('id="' + id + '"'));
  assert.match(html, /id="host-invite-link-box" hidden/); assert.match(html, /id="host-invite-link-note" role="status"/); assert.match(html, /<img id="host-invite-qr"[^>]* alt="QR code of the invite link"/);
  assert.match(js, /new Blob\(\[result\.qr\], \{type: 'image\/svg\+xml'\}\)/); assert.match(js, /\$\('host-invite-qr'\)\.src = inviteQrURL/);
  const read = js.slice(js.indexOf('async function readState'), js.indexOf('function friendAction'));
  assert.doesNotMatch(read, /makeInviteLink|invite-link/);
  assert.match(html, /It carries no password, key or token/);
  assert.ok(html.includes("A link that adds this server to a friend's app: its address and port, and the label if you give one. It carries no password, key or token. If your server asks friends for a pass, give it to them yourself; it is never put in the link. Press Invite link next to an address above, or type the name or address your friends will use."));
});

// inviteHarness runs the page with a running host. Each invite-link request waits until its answer is given with answer().
function inviteHarness(t) {
  const h = sidebarHarness('host'), sent = [], made = [], revoked = [], real = {create: URL.createObjectURL, revoke: URL.revokeObjectURL};
  URL.createObjectURL = () => { made.push('blob:' + made.length); return made.at(-1); }; URL.revokeObjectURL = url => { revoked.push(url); };
  t.after(() => { URL.createObjectURL = real.create; URL.revokeObjectURL = real.revoke; });
  const rows = [{address: '192.0.2.10:36100', kind: 'public'}, {address: '192.0.2.20:36100', kind: 'public'}, {address: '127.0.0.1:36100', kind: 'loopback'}, {address: '[fe80::1]:36100', kind: 'link-local'}];
  h.app.api.post = (url, body) => url === '/api/host/invite-link' ? new Promise((resolve, reject) => { sent.push({body, resolve, reject}); }) : Promise.resolve({bind: '0.0.0.0:36100', all_interfaces: true, addresses: rows});
  const run = (address, started_at) => { h.state.host = {running: true, address, started_at}; h.app.render(h.state); };
  const settle = () => new Promise(resolve => setImmediate(resolve));
  const answer = async (i, port = 36100) => { const host = sent[i].body.address.replace(/:\d+$/, ''); sent[i].resolve({link: 'open-net://add?server=' + host + '&port=' + port, server: host + ':' + port, qr: '<svg></svg>'}); await settle(); };
  const shown = () => h.$('host-invite-link-box').hidden ? null : h.$('host-invite-link').textContent;
  h.page('host').click(); run('0.0.0.0:36100', 1000);
  return {...h, sent, made, revoked, run, settle, answer, shown};
}

test('Make invite link shows the link and its QR code, by the button, by Enter in either field and from an address row', async t => {
  const {$, sent, made, answer, shown, settle} = inviteHarness(t); await settle();
  $('host-invite-address').value = ' play.example.org '; $('host-invite-name').value = 'Friends'; $('host-invite-make').click();
  assert.deepEqual(sent.map(s => s.body), [{address: 'play.example.org', name: 'Friends'}]); assert.equal(shown(), null); assert.equal($('host-invite-link-note').textContent, 'Making the link.');
  await answer(0); assert.equal(shown(), 'open-net://add?server=play.example.org&port=36100'); assert.equal($('host-invite-qr').src, made[0]); assert.equal($('host-invite-qr').hidden, false);
  assert.match($('host-invite-link-note').textContent, /^Link for play\.example\.org:36100\. /);
  for (const id of ['host-invite-address', 'host-invite-name']) { $(id).fire('keydown', 'Enter'); await answer(sent.length - 1); }
  assert.equal(sent.length, 3, 'Enter in a field makes the link');
  for (const extra of [{isComposing: true}, {repeat: true}]) $('host-invite-name').handlers.keydown({key: 'Enter', preventDefault() {}, ...extra});
  assert.equal(sent.length, 3, 'Enter that ends typed composition, or is held down, makes none');
  const buttons = $('host-invite-list').querySelectorAll('button[data-invite-make]');
  assert.deepEqual(buttons.map(b => b.dataset.inviteMake), ['192.0.2.10:36100', '192.0.2.20:36100'], 'no invite button on an address that only reaches this computer');
  buttons[1].click(); await answer(3); assert.equal($('host-invite-address').value, '192.0.2.20:36100'); assert.equal(shown(), 'open-net://add?server=192.0.2.20&port=36100');
});

test('a made invite link goes when the host stops or runs anew, also when this page never saw the stop', async t => {
  const {$, state, app, run, answer, shown, made, revoked, settle} = inviteHarness(t); await settle();
  const make = async () => { $('host-invite-address').value = 'play.example.org'; $('host-invite-make').click(); await answer(made.length); assert.ok(shown()); };
  await make(); state.host = {running: false}; app.render(state); assert.equal(shown(), null, 'after a stop'); assert.deepEqual(revoked, [made[0]]);
  run('0.0.0.0:36100', 2000); assert.equal(shown(), null, 'after the next start');
  await make(); run('0.0.0.0:36200', 3000); assert.equal(shown(), null, 'after a restart on another port'); assert.equal($('host-invite-link-note').textContent, ''); assert.equal($('host-invite-qr').getAttribute('src'), null);
  await make(); run('0.0.0.0:36200', 4000); assert.equal(shown(), null, 'after a restart on the same port'); assert.deepEqual(revoked, made, 'every QR image is released');
  await make(); run('0.0.0.0:36200', 4000); assert.ok(shown(), 'it stays while the same host runs');
});

test('an invite link answer that comes after the host stopped or restarted is not shown', async t => {
  const {$, state, app, sent, run, answer, shown, made, settle} = inviteHarness(t); await settle();
  $('host-invite-address').value = 'play.example.org';
  $('host-invite-make').click(); run('0.0.0.0:36200', 2000); await answer(0); assert.equal(shown(), null, 'restarted'); assert.equal($('host-invite-link-note').textContent, '');
  $('host-invite-make').click(); state.host = {running: false}; app.render(state); await answer(1); run('0.0.0.0:36200', 3000); assert.equal(shown(), null, 'stopped, then started'); assert.deepEqual(made, [], 'no QR image for either');
  $('host-invite-make').click(); run('0.0.0.0:36200', 4000); sent[2].reject(new Error('late')); await settle(); assert.equal($('host-invite-link-note').textContent, '', 'a late failure is not shown either');
  $('host-invite-make').click(); await answer(3, 36200); assert.equal(shown(), 'open-net://add?server=play.example.org&port=36200', 'the next press works');
});

test('one invite link is made at a time, and a press meanwhile changes nothing', async t => {
  const {$, sent, answer, shown, settle} = inviteHarness(t); await settle();
  const [first, second] = $('host-invite-list').querySelectorAll('button[data-invite-make]');
  first.click(); second.click(); $('host-invite-make').click();
  assert.equal(sent.length, 1); assert.equal($('host-invite-address').value, '192.0.2.10:36100', 'the field names the link being made');
  await answer(0); assert.equal(shown(), 'open-net://add?server=192.0.2.10&port=36100');
  $('host-invite-make').click(); sent[1].reject(new Error('No invite link can be made: a reason')); await settle();
  assert.equal(shown(), null); assert.equal($('host-invite-link-note').textContent, 'No invite link can be made: a reason'); second.click(); assert.equal(sent.length, 3, 'a failure frees the button');
});

test('the note under a made invite link says what it holds, or why it has no QR code', () => {
  assert.equal(ui.inviteLinkNote({server: '192.0.2.10:36100', qr: '<svg></svg>'}), 'Link for 192.0.2.10:36100. It has no password or key. Scan the code with a phone camera or copy the link, and try it once before you share it.');
  assert.equal(ui.inviteLinkNote({server: '192.0.2.10:36100', qr_error: 'This link is too long for a QR code.'}), 'This link is too long for a QR code.');
  assert.equal(ui.inviteLinkNote({server: '192.0.2.10:36100'}), 'No QR code was made.');
});

test('statusUptime says the time in words and not reported for anything odd', () => {
  assert.equal(ui.statusUptime(0), '0 seconds'); assert.equal(ui.statusUptime(1), '1 second'); assert.equal(ui.statusUptime(59), '59 seconds');
  assert.equal(ui.statusUptime(60), '1 minute'); assert.equal(ui.statusUptime(125), '2 minutes');
  assert.equal(ui.statusUptime(3600), '1 hour'); assert.equal(ui.statusUptime(3 * 3600 + 5 * 60), '3 hours 5 minutes');
  assert.equal(ui.statusUptime(2 * 86400 + 3600), '2 days 1 hour');
  for (const bad of [undefined, null, -1, NaN, Infinity, '5']) assert.equal(ui.statusUptime(bad), 'not reported');
});
test('statusRows shows missing fields as not reported and a reported zero as a number or no limit', () => {
  const rows = Object.fromEntries(ui.statusRows({clients: 0, rooms: 2, unlisted: 1, uptime_seconds: 90, limits: {max_rooms: 100, max_room_members: 16, max_req_rate: 0}, refusals: {tcp_req_rate: 3}}));
  assert.equal(rows['Players online'], '0'); assert.equal(rows['Rooms on the public list'], '2'); assert.equal(rows['Running for (timed by this app)'], '1 minute');
  assert.equal(rows['Most rooms on the server'], '100'); assert.equal(rows['Most requests per second'], 'no limit'); assert.equal(rows['Most rooms per player'], 'not reported'); assert.equal(rows['Most players per room'], '16');
  assert.equal(rows['Requests turned away (too fast)'], '3'); assert.equal(rows['UDP packets dropped or turned away'], 'not reported');
  const none = ui.statusRows({clients: null, limits: null, refusals: null});
  assert.ok(none.length >= 10); assert.equal(none[0][1], 'not reported'); assert.ok(none.every(r => r[1] === 'not reported'));
  assert.equal(ui.statusRows(null).length, none.length);
});
test('statusSummary says the limits and uptime in plain words', () => {
  const sum = ui.statusSummary;
  assert.equal(sum({limits: {max_rooms: 0, max_player_rooms: 4, max_conns_per_addr: 64}, uptime_seconds: 3 * 3600}), 'This server says it allows any number of rooms in all, 4 rooms per player and 64 connections per address. The app has timed it up for 3 hours.');
  assert.equal(sum({limits: {max_player_rooms: 1, max_conns_per_addr: 1}}), 'This server says it allows 1 room per player and 1 connection per address.');
  assert.equal(sum({limits: {max_player_rooms: 0}}), 'This server says it allows any number of rooms per player.');
  assert.equal(sum({limits: {max_player_rooms: 4, max_room_members: 16}}), 'This server says it allows 4 rooms per player and 16 players per room.');
  assert.equal(sum({limits: {max_rooms: 1}, uptime_seconds: 1}), 'This server says it allows 1 room in all. The app has timed it up for 1 second.');
  assert.equal(sum({uptime_seconds: 90}), 'The app has timed it up for 1 minute.');
  assert.equal(sum({limits: {max_rooms: 2.5, max_player_rooms: 4, max_conns_per_addr: 0.5}}), 'This server says it allows 4 rooms per player.');
  assert.equal(sum({limits: {max_rooms: 1.5}, uptime_seconds: 60}), 'The app has timed it up for 1 minute.');
  for (const bad of [null, {}, {limits: null}, {limits: {max_rooms: -1, max_player_rooms: '4', max_conns_per_addr: NaN}}]) assert.equal(sum(bad), '');
});
test('statusKey changes when the host stops or restarts', () => {
  const run = {host: {running: true, address: '127.0.0.1:36100', started_at: 5}};
  assert.equal(ui.statusKey(run), '127.0.0.1:36100|5');
  assert.notEqual(ui.statusKey({host: {...run.host, started_at: 6}}), ui.statusKey(run));
  assert.equal(ui.statusKey({host: {...run.host, running: false}}), ''); assert.equal(ui.statusKey(null), '');
});
test('host status is a known route, read only from the button, never polled or loaded with the state', async () => {
  const calls = [];
  const api = ui.makeAPI(token, async (url, options) => {calls.push([url, options.method]); return json({clients: 1});});
  await api.post('/api/host/status'); assert.deepEqual(calls, [['/api/host/status', 'POST']]);
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.equal([...js.matchAll(/api\.post\('\/api\/host\/status'/g)].length, 1);
  assert.equal([...js.matchAll(/loadHostStatus\(/g)].length, 2); // its definition and the button handler
  assert.match(js, /\$\('host-status-refresh'\)\.addEventListener\('click'/);
  assert.doesNotMatch(js, /setInterval\([^)]*[sS]tatus/);
  const read = js.slice(js.indexOf('async function readState'), js.indexOf('function friendAction'));
  assert.doesNotMatch(read, /[hH]ostStatus/);
});
test('the host status caveat excepts the running time, which the app timed itself', () => {
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  assert.match(html, /has not checked it, except the running time, which this app timed itself\./);
});
test('the host status markup has the ids the script uses, a status role for the note, and no external address', () => {
  const root = path.join(__dirname, '../app/internal/webui/assets'), html = fs.readFileSync(path.join(root, 'index.html'), 'utf8'), js = fs.readFileSync(path.join(root, 'app.js'), 'utf8');
  for (const id of ['host-status', 'host-status-title', 'host-status-note', 'host-status-list', 'host-status-summary', 'host-status-refresh']) assert.match(html, new RegExp('id="' + id + '"'));
  assert.match(html, /id="host-status-note" role="status"/); assert.match(html, /id="host-status" hidden/); assert.match(html, />Host status</); assert.match(html, />Refresh status</);
  assert.match(js, /Read at /); assert.doesNotMatch(js, /https?:\/\/(?!www\.w3\.org)/);
});

test('the host status button is guarded, discards a read from an earlier run, and never shows a raw error', () => {
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  const handler = js.slice(js.indexOf("$('host-status-refresh').addEventListener"), js.indexOf("$('host-invite-list').addEventListener"));
  assert.match(handler, /hostStatusBusy/); assert.match(handler, /!authenticated/); assert.match(handler, /stopped/); assert.match(handler, /hosting\(state\.settings\.mode\)/);
  const load = js.slice(js.indexOf('async function loadHostStatus'), js.indexOf('function renderHostStatus'));
  assert.match(load, /hostStatusKey === key && !stopped/); assert.doesNotMatch(load, /error\.message/);
  const render = js.slice(js.indexOf('function renderHostStatus'), js.indexOf('const NEXT_STEP'));
  assert.match(render, /show\('host-status', !!key\)/); assert.match(render, /key !== hostStatusKey/); assert.match(render, /setAttribute\('aria-disabled', String\(hostStatusBusy\)\)/);
  assert.match(render, /not a live view/); assert.match(render, /Nothing has been read yet/);
  assert.match(js, /renderInvite\(\); renderHostStatus\(\);/);
});

test('lanPortFrom reads a typed port and gives 0 for anything the app should decide itself', () => {
  assert.equal(ui.lanPortFrom('play.example.org:36100'), 36100); assert.equal(ui.lanPortFrom(' 192.0.2.7:4242 '), 4242);
  assert.equal(ui.lanPortFrom('[::1]:9000'), 9000); assert.equal(ui.lanPortFrom(':7'), 7);
  for (const none of ['', 'host', 'host:', 'host:0', 'host:65536', 'host:123456', 'host:12a', 'a:b:80', undefined, null]) assert.equal(ui.lanPortFrom(none), 0, String(none));
});
test('lanRows is capped, cleaned and says what each server called itself', () => {
  const rows = ui.lanRows([{address: '192.0.2.7:36100', name: 'Friend box', players: 3, version: '0.9.0'}, {address: '192.0.2.8:36100', name: '', players: 1, version: ''}, {address: '192.0.2.9:36100', name: 'ev\u0000il‮', players: 'x'}, {address: ''}, null, {name: 'no address'}]);
  assert.deepEqual(rows.map(r => r.address), ['192.0.2.7:36100', '192.0.2.8:36100', '192.0.2.9:36100']);
  assert.equal(rows[0].label, 'Friend box · 3 players · version 0.9.0');
  assert.equal(rows[1].label, 'unnamed server · 1 player');
  assert.equal(rows[2].label, 'evil');
  const many = Array.from({length: 40}, (_, i) => ({address: '192.0.2.' + i + ':1', name: 'n', players: 0, version: ''}));
  assert.equal(ui.lanRows(many).length, 16);
  for (const bad of [undefined, null, 'x', {}, 5]) assert.deepEqual(ui.lanRows(bad), []);
});
test('lanNote says nothing before a search and does not promise a server after an empty one', () => {
  assert.equal(ui.lanNote(false, 0), ''); assert.equal(ui.lanNote(false, 3), '');
  assert.match(ui.lanNote(true, 0), /No server answered/); assert.match(ui.lanNote(true, 0), /does not cross a router/);
  assert.match(ui.lanNote(true, 1), /^1 server answered/); assert.match(ui.lanNote(true, 2), /^2 servers answered/);
  assert.match(ui.lanNote(true, 2), /nothing is saved until you press Save/); assert.match(ui.lanNote(true, 2), /not verified/);
});
test('the LAN search is a known POST route and nothing else under that prefix is reachable', async () => {
  const calls = [], api = ui.makeAPI(token, async (url, options) => {calls.push([url, options.method, options.body]); return json({settings: {mode: 'play'}, lan: []});});
  await api.post('/api/lan/find', {}); await api.post('/api/lan/find', {port: 4242});
  assert.deepEqual(calls, [['/api/lan/find', 'POST', '{}'], ['/api/lan/find', 'POST', '{"port":4242}']]);
  for (const other of ['/api/lan', '/api/lan/', '/api/lan/find/', '/api/lan/find?x=1', '/api/lan/other']) await assert.rejects(api.post(other, {}), /Unsupported/);
  assert.equal(calls.length, 2);
});
test('the LAN search is sent only after the confirm sentence, never polled and never loaded with the state', () => {
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.equal([...js.matchAll(/api\.post\('\/api\/lan\/find'/g)].length, 1);
  assert.equal([...js.matchAll(/findOnLan\b/g)].length, 2); // its definition and the Send handler
  const find = js.slice(js.indexOf("$('lan-find').addEventListener"), js.indexOf("$('lan-cancel').addEventListener"));
  assert.match(find, /lanConfirming = true/); assert.doesNotMatch(find, /api\.|action\(/);
  assert.match(js, /\$\('lan-go'\)\.addEventListener\('click', \(\) => \{ if \(lanSearching \|\| !lanConfirming\) return; if \(busy\) \{[^}]*\} action\(findOnLan/);
  assert.match(js, /\$\('lan-confirm'\)\.addEventListener\('keydown'[^\n]*Escape/);
  assert.doesNotMatch(js, /setInterval\([^)]*[lL]an/);
  const read = js.slice(js.indexOf('async function readState'), js.indexOf('function friendAction'));
  assert.doesNotMatch(read, /[lL]an(Find|Asked)|findOnLan/);
  assert.doesNotMatch(js, /window\.confirm|[^.\w]confirm\(\s*['"]Find/);
});
test('the Use button only fills the server box; nothing is saved or sent', () => {
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  const use = js.slice(js.indexOf("$('lan-list').addEventListener"), js.indexOf("$('host-invite-refresh').addEventListener"));
  assert.match(use, /\$\('play-server'\)\.value = button\.dataset\.lanUse/); assert.match(use, /playDirty = true/);
  assert.doesNotMatch(use, /api\.|action\(|saveSettings|fetch\(/);
  assert.match(use, /Nothing was saved, and that server was not contacted/);
});
test('a settings save or using a saved server forgets that a search was made', () => {
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  const save = js.slice(js.indexOf('async function saveSettings'), js.indexOf('// What the last check found'));
  assert.match(save, /api\.post\('\/api\/settings'[^\n]*lanAsked = false/);
  const use = js.slice(js.indexOf('async function useServer'), js.indexOf('async function removeServer'));
  assert.match(use, /lanAsked = false/);
});
test('the LAN panel markup has the ids the script uses, a status role, a hidden confirm and no external address', () => {
  const root = path.join(__dirname, '../app/internal/webui/assets'), html = fs.readFileSync(path.join(root, 'index.html'), 'utf8'), js = fs.readFileSync(path.join(root, 'app.js'), 'utf8');
  for (const id of ['lan-panel', 'lan-title', 'lan-find', 'lan-confirm', 'lan-go', 'lan-cancel', 'lan-status', 'lan-list']) assert.match(html, new RegExp('id="' + id + '"'));
  assert.match(html, /id="lan-status" role="status" aria-live="polite"/); assert.match(html, /id="lan-confirm" hidden/);
  assert.match(html, /id="lan-find" data-mutates>Find nearby servers<\/button>/); assert.doesNotMatch(html, /broadcasts to this subnet/);
  assert.match(html, /id="lan-confirm" hidden><p>This sends one broadcast message to every computer on this network/);
  assert.match(html, /id="lan-find" data-mutates/); assert.match(html, /id="lan-go" data-mutates/);
  // The panel sits on the Play page, ahead of the saved servers.
  const play = html.indexOf('id="page-play"'), panel = html.indexOf('id="lan-panel"'), saved = html.indexOf('id="servers-panel"');
  assert.ok(play > 0 && play < panel && panel < saved);
  assert.doesNotMatch(js, /https?:\/\/(?!www\.w3\.org)/);
});
test('the LAN search handler does not fall into another route', () => {
  const root = path.join(__dirname, '../app/internal/webui'), go = fs.readFileSync(path.join(root, 'actions.go'), 'utf8');
  const start = go.indexOf('case "/api/lan/find":'), next = go.indexOf('case "/api/shutdown":');
  assert.ok(start > 0 && next > start, 'the shutdown case must follow as its own case');
  assert.doesNotMatch(go.slice(start, next), /host\.Stop|s\.cancel\(\)/);
  assert.equal([...go.matchAll(/case "\/api\/shutdown":/g)].length, 1);
});
test('doctorWord words each result with a glyph and treats an unknown one as could not tell, never OK', () => {
  assert.deepEqual(ui.doctorWord('pass'), ['✓ OK', 'tone-good']);
  assert.deepEqual(ui.doctorWord('warn'), ['! Check', 'tone-warn']);
  assert.deepEqual(ui.doctorWord('fail'), ['✕ Problem', 'tone-alert']);
  assert.deepEqual(ui.doctorWord('unknown'), ['? Could not tell', '']);
  assert.deepEqual(ui.doctorWord('skipped'), ['– Not tried', '']);
  for (const odd of ['', 'ok', 'toString', '__proto__', undefined, null]) assert.deepEqual(ui.doctorWord(odd), ui.doctorWord('unknown'));
  for (const r of ['pass', 'warn', 'fail', 'unknown', 'skipped']) assert.match(ui.doctorWord(r)[0], /^\S+ \w/, 'a glyph and a word, not colour alone');
});
test('doctorSteps cleans and bounds what it shows and keeps the order', () => {
  assert.deepEqual(ui.doctorSteps(null), []); assert.deepEqual(ui.doctorSteps({steps: 'x'}), []);
  const steps = ui.doctorSteps({steps: [
    {title: 'Server address', result: 'pass', detail: 'ok‮', advice: []},
    {title: 'UDP probe', result: 'bogus', detail: 'x'.repeat(5000), advice: ['a', '', 'b\u0007', 7]},
    null, {result: 'pass'},
    ...Array.from({length: 10}, (_, i) => ({title: 'extra ' + i, result: 'pass', detail: '', advice: null}))
  ]});
  assert.equal(steps[0].title, 'Server address'); assert.equal(steps[0].detail, 'ok'); assert.equal(steps[0].result, 'pass');
  assert.equal(steps[1].result, 'unknown'); assert.equal(steps[1].detail.length, 1200); assert.deepEqual(steps[1].advice, ['a', 'b', '7']);
  assert.ok(steps.length <= 8); assert.deepEqual(steps[2].advice, []);
});
test('doctorNote says what will be checked, that it runs, its summary, or why it could not run', () => {
  assert.match(ui.doctorNote(null, false, ''), /Save a game server address first/);
  assert.match(ui.doctorNote(null, false, 'play.example.org:36100'), /Not run yet.*play\.example\.org:36100/);
  assert.match(ui.doctorNote(null, true, 'play.example.org:36100'), /Checking play\.example\.org:36100.*15 seconds/);
  assert.equal(ui.doctorNote({summary: 'Found a problem at "UDP probe".'}, false, 'a:1'), 'Found a problem at "UDP probe".');
  assert.equal(ui.doctorNote({error: 'Another app action is still running'}, false, 'a:1'), 'Another app action is still running');
});
test('the doctor is a known POST route and nothing else under that prefix is reachable', async () => {
  const calls = [], api = ui.makeAPI(token, async (url, options) => {calls.push([url, options.method, options.body]); return json({steps: []});});
  await api.post('/api/doctor', {title: 'NPWR00860_00'});
  assert.deepEqual(calls, [['/api/doctor', 'POST', '{"title":"NPWR00860_00"}']]);
  for (const other of ['/api/doctor/', '/api/doctor?x=1', '/api/doctor/run', '/api/doctors']) await assert.rejects(api.post(other, {}), /Unsupported/);
  assert.equal(calls.length, 1);
});
test('the doctor runs only from its button, is never polled or loaded with the state, and the Play page sends no address of its own', () => {
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.equal([...js.matchAll(/api\.post\('\/api\/doctor'/g)].length, 1);
  assert.match(js, /const body = currentPage === 'server' \? \{\.\.\.ref\(activeServer\(\)\), title: \$\('server-title-id'\)\.value\.trim\(\)\} :\s+game \? \{\.\.\.ref\(server\), title: game\.title_id \|\| ''\} : \{title: \$\('play-title-id'\)\.value\.trim\(\)\};/);
  assert.match(js, /api\.post\('\/api\/doctor', body\)/);
  assert.equal([...js.matchAll(/runDoctor\b/g)].length, 2); // its definition and the button handler
  assert.match(js, /\$\('doctor-run'\)\.addEventListener\('click', \(\) => \{\s+if \(doctorRunning[\s\S]{1,160}action\(runDoctor, null\)/);
  assert.doesNotMatch(js, /setInterval\([^)]*[dD]octor/);
  const read = js.slice(js.indexOf('async function readState'), js.indexOf('function friendAction'));
  assert.doesNotMatch(read, /[dD]octor/);
  assert.match(js, /off\('doctor-run', blocked \|\| !state\.settings\.server/);
  const render = js.slice(js.indexOf('function renderDoctor'), js.indexOf('const NEXT_STEP'));
  assert.match(render, /doctorServer !== target\) doctor = null/, 'an answer for another server is dropped');
  assert.doesNotMatch(render, /api\.|fetch\(/);
});
test('the doctor markup sits on the Play page with real buttons, a labelled report and status roles', () => {
  const root = path.join(__dirname, '../app/internal/webui/assets'), html = fs.readFileSync(path.join(root, 'index.html'), 'utf8'), css = fs.readFileSync(path.join(root, 'app.css'), 'utf8');
  for (const id of ['doctor-panel', 'doctor-title', 'doctor-run', 'doctor-status', 'doctor-list', 'doctor-report-box', 'doctor-report', 'doctor-copy', 'doctor-copy-note']) assert.match(html, new RegExp('id="' + id + '"'));
  assert.match(html, /<button type="button" id="doctor-run" data-mutates>Run connection doctor on the saved server<\/button>/);
  assert.match(html, /<button type="button" id="doctor-copy">Copy report<\/button>/);
  assert.match(html, /<label>Report to copy when asking for help<textarea id="doctor-report" readonly/);
  assert.match(html, /id="doctor-status" role="status" aria-live="polite"/); assert.match(html, /id="doctor-copy-note" role="status"/);
  assert.match(html, /id="doctor-report-box" hidden/);
  const play = html.indexOf('id="page-play"'), panel = html.indexOf('id="doctor-panel"'), lan = html.indexOf('id="lan-panel"');
  assert.ok(play > 0 && play < panel && panel < lan);
  assert.match(css, /#doctor-report\{[^}]*width:100%[^}]*min-width:0/); assert.match(css, /\.doctor-step p\{[^}]*overflow-wrap:anywhere/);
});
test('the doctor route sits in its own case, reads only the saved server and checks the title it is sent', () => {
  const go = fs.readFileSync(path.join(__dirname, '../app/internal/webui/actions.go'), 'utf8');
  const start = go.indexOf('case "/api/doctor":'), next = go.indexOf('case "/api/shutdown":');
  assert.ok(start > 0 && next > start);
  const doctor = fs.readFileSync(path.join(__dirname, '../app/internal/webui/doctor.go'), 'utf8');
  const body = go.slice(start, next);
  assert.match(body, /s\.role\(false\)/); assert.match(body, /decode\(r, &q\)/); assert.match(doctor, /Title +string +`json:"title"`/); assert.match(body, /validDoctorTitle\(q\.Title\)/); assert.match(body, /s\.doctorTarget\(q\)/);
  assert.match(doctor, /s\.file\.Settings\.Server/); assert.match(doctor, /s\.servers\.find\(key\)/);
  assert.match(doctor, /return e\.Server, e\.StatusURL, nil/);
  assert.match(body, /s\.games\.titleFor\(server, statusURL\)/); assert.doesNotMatch(body, /Server *string `json/);
  assert.doesNotMatch(body, /host\.Stop|s\.cancel\(\)|config\.Save/);
});
test('Home is the first page, every nav button has its page, and the status words carry a glyph', () => {
  const root = path.join(__dirname, '../app/internal/webui/assets'), html = fs.readFileSync(path.join(root, 'index.html'), 'utf8'), js = fs.readFileSync(path.join(root, 'app.js'), 'utf8');
  const nav = [...html.matchAll(/<button[^>]* data-page="([a-z]+)"[^>]*>/g)].map(m => m[1]);
  for (const page of new Set(nav)) assert.match(html, new RegExp('<section id="page-' + page + '" class="page"'), page);
  assert.ok(nav.includes('home') && !nav.includes('overview'));
  const sidebar = html.match(/<nav [^>]*aria-label="Workspace sections">([\s\S]*?)<\/nav>/)[1];
  assert.deepEqual([...sidebar.matchAll(/data-page="([a-z]+)"/g)].map(m => m[1]), ['home', 'play', 'games', 'games', 'servers', 'servers', 'host', 'trophies', 'friends', 'profile', 'settings']);
  assert.doesNotMatch(html, /page-overview|overview-title/);
  assert.match(html, /<button type="button" data-page="home"><svg [^>]*aria-hidden="true"[^>]*>.*?<\/svg>Home<\/button>/);
  assert.match(js, /currentPage = 'home'/);
  assert.doesNotMatch(js, /'overview'/);
  assert.equal(ui.statusWord('reachable'), '● Server answers');
  assert.equal(ui.statusWord('unavailable'), '✕ No answer');
  assert.equal(ui.statusWord(''), '○ Not checked yet');
  assert.equal(ui.hostWord(true), '● Running');
  assert.equal(ui.hostWord(false), '○ Not running');
});

// Exercise the page's own markup, render, event handlers and table order. Leave out only the launch exchange
// and interval. The small DOM below supports the selectors and native button activation used by these tests.
function sidebarHarness(mode = 'both', width = 1200) {
  const root = path.join(__dirname, '../app/internal/webui/assets');
  const html = fs.readFileSync(path.join(root, 'index.html'), 'utf8'), src = fs.readFileSync(path.join(root, 'app.js'), 'utf8');
  const calls = [], ids = new Map();
  const dataKey = key => key.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase());
  class Element {
    constructor(tag) {
      Object.assign(this, {tag, children: [], dataset: {}, attrs: {}, handlers: {}, value: '', textContent: '', hidden: false, checked: false});
    }
    get firstChild() { return this.children[0]; }
    get rows() { return this.children; }
    setAttribute(k, v) { this.attrs[k] = v; }
    getAttribute(k) { return this.attrs[k] ?? null; }
    removeAttribute(k) { delete this.attrs[k]; }
    remove() { if (this.parentNode) this.parentNode.children.splice(this.parentNode.children.indexOf(this), 1); this.parentNode = null; }
    insertBefore(el, before) {
      el.remove(); el.parentNode = this;
      this.children.splice(before ? this.children.indexOf(before) : this.children.length, 0, el);
    }
    append(...els) {
      for (const el of els) {
        if (typeof el === 'string') this.textContent += el;
        else if (el.tag === 'fragment') this.append(...el.children);
        else this.insertBefore(el, null);
      }
    }
    prepend(el) { this.insertBefore(el, this.firstChild); }
    replaceChildren(...els) { for (const el of [...this.children]) el.remove(); this.append(...els); }
    contains(el) { return !!el && (el === this || this.contains(el.parentNode)); }
    matches(selector) {
      return selector.split(', ').some(part => {
        if (part.includes(' ')) {
          const [ancestor, child] = part.split(' ');
          return this.matches(child) && this.parentNode?.closest(ancestor);
        }
        if (part === 'input.game-arg') return this.tag === 'input' && this.className === 'game-arg';
        if (part.startsWith('.')) return this.className === part.slice(1);
        if (part === '[hidden]') return this.hidden;
        const attr = part.match(/^([a-z]*)\[([\w-]+)(?:="([^"]*)")?\]$/);
        if (!attr) return this.tag === part;
        const [, tag, name, value] = attr, actual = name.startsWith('data-') ? this.dataset[dataKey(name)] : this.attrs[name];
        return (!tag || tag === this.tag) && actual !== undefined && (value === undefined || value === actual);
      });
    }
    closest(selector) { return this.matches(selector) ? this : this.parentNode?.closest(selector); }
    querySelectorAll(selector) { return this.children.flatMap(el => [...(el.matches(selector) ? [el] : []), ...el.querySelectorAll(selector)]); }
    querySelector(selector) { return this.querySelectorAll(selector)[0]; }
    addEventListener(type, fn) { this.handlers[type] = fn; }
    removeEventListener(type, fn) { if (this.handlers[type] === fn) delete this.handlers[type]; }
    showModal() { this.open = true; }
    close(value) { this.open = false; this.returnValue = value; this.fire('close'); }
    click() { if (!this.disabled) this.fire('click'); }
    fire(type, key) {
      const event = {target: this, currentTarget: this, key, preventDefault() { this.defaultPrevented = this.prevented = true; }};
      for (let el = this; el; el = el.parentNode) el.handlers[type]?.(event);
      if (type === 'keydown' && key === 'Enter' && !event.prevented && this.tag === 'button') this.fire('click');
      return !!event.prevented;
    }
    focus() { if (this.disabled) return; assert.ok(!this.closest('[hidden]'), 'focus target is visible'); document.activeElement = this; this.fire('focusin'); }
    checkValidity() { return true; }
    select() { this.selected = true; }
    reset() { for (const input of this.querySelectorAll('input, select')) {input.value = ''; input.checked = false;} }
  }
  const document = new Element('document'), $ = id => ids.get(id);
  document.getElementById = $;
  document.createElement = tag => new Element(tag);
  document.createDocumentFragment = () => new Element('fragment');
  let parent = document;
  for (const [, close, tag, attributes] of html.matchAll(/<(\/?)([a-z][\w-]*)\b([^>]*)>/g)) {
    if (close) { assert.equal(parent.tag, tag); parent = parent.parentNode; continue; }
    const el = new Element(tag);
    for (const [, name, value = ''] of attributes.matchAll(/ ([\w-]+)(?:="([^"]*)")?/g)) {
      el.setAttribute(name, value);
      if (name === 'id') { ids.set(value, el); el.id = value; }
      if (name === 'class') el.className = value;
      if (name === 'value') el.value = value;
      if (name === 'hidden') el.hidden = true;
      if (name.startsWith('data-')) el.dataset[dataKey(name)] = value;
    }
    parent.append(el);
    if (!['meta', 'link', 'input', 'br', 'hr', 'img'].includes(tag)) parent = el;
  }
  document.documentElement = document.firstChild;
  document.body = document.querySelector('body');
  const media = new Element('media');
  const matchMedia = query => {
    if (query.includes('color-scheme')) return new Element('media');
    assert.equal(query, '(max-width: 719px)');
    media.matches = width < 720;
    return media;
  };
  const state = {
    settings: {mode, setup_done: true}, host: {running: false}, grant: {}, play: {},
    games: {entries: [{name: 'Amber', server_name: 'East', server: 'east.example.org:1', program: 'demo'}, {name: 'Blue', server_name: 'West', server: 'west.example.org:1'}, {name: 'Cyan'}]},
    servers: {entries: [
      {name: 'East', server: 'east.example.org:1', check: {status: 'reachable', checked_at: 1000}, partner: true},
      {name: 'West', server: 'west.example.org:1', check: {status: 'unavailable'}},
      {name: 'East', server: 'other.example.org:1', check: {status: 'unchecked'}}
    ]}
  };
  const end = src.indexOf('  (async () => {\n    let offer = null');
  assert.ok(end > src.indexOf("$('shutdown').addEventListener") && end > 0);
  const start = new Function('document', 'Node', 'matchMedia', 'fetch', 'module', 'initial', 'navigator', 'recentCall',
    src.slice(0, end).replace('(() => {', 'return (() => {') +
    'authenticated = true; api = {post: fetch, state: fetch, recent: recentCall}; render(initial); return {render, draftSettings, afterRemove, api, firstRun, applyJoinOffer, applyAddOffer}; })();');
  const copies = [], recents = [];
  // Opening a page records it as recent through its own local route, kept apart from calls: it is not an action.
  const app = start(document, Element, matchMedia, (...args) => calls.push(args), undefined, state, {clipboard: {writeText: value => copies.push(value)}}, body => { recents.push(body); return Promise.resolve({}); });
  const items = () => $('navigation').querySelectorAll('button, summary').filter(el => !el.closest('[hidden]'));
  const page = name => document.querySelector('[data-page="' + name + '"]');
  const games = () => $('nav-games').querySelectorAll('button'), servers = () => $('nav-servers').querySelectorAll('button');
  return {document, $, state, app, items, page, games, servers, calls, media, copies, recents};
}

test('sidebar lists every saved game and server with letter marks, status words and one spoken label', () => {
  const {games, servers, state, app, $, page} = sidebarHarness();
  assert.deepEqual(games().map(b => b.dataset.name), ['Amber', 'Blue', 'Cyan']);
  assert.deepEqual(games().map(b => b.firstChild.firstChild.textContent), ['A', 'B', 'C']);
  assert.deepEqual(games().map(b => b.children[1].textContent), ['▶ ready', '! no program', '✕ server removed']);
  assert.deepEqual(games().map(b => b.getAttribute('aria-label')), ['Amber, ready to play', 'Blue, no program', 'Cyan, server removed']);
  assert.deepEqual(servers().map(b => b.dataset.name), ['East', 'West', 'East']);
  assert.deepEqual(servers().map(b => b.children[1].textContent), ['✓ Answers · Watching', '✕ No answer', '– Not checked']);
  assert.equal(servers()[0].getAttribute('aria-label'), 'East, server answers, watching rooms');
  assert.equal($('nav-host').textContent, '○ stopped');
  state.host.running = true;
  app.render(state);
  assert.equal($('nav-host').textContent, '● running');
  assert.equal(page('host').getAttribute('aria-label'), 'Your server, running');
  assert.equal(sidebarHarness('play').page('host').hidden, true);
});

test('sidebar search filters names only, announces the count, clears with Escape and never fetches', () => {
  const {items, $, calls, app, state} = sidebarHarness();
  const names = () => items().filter(b => b.dataset.name).map(b => b.dataset.name);
  const search = $('nav-search');
  assert.equal($('game-name').fire('keydown', '/'), false);
  assert.equal($('home-title').fire('keydown', '/'), true);
  assert.equal($('nav-matches').getAttribute('role'), 'status');
  search.value = ' E '; search.fire('input');
  assert.deepEqual(names(), ['Amber', 'Blue', 'East', 'West', 'East']);
  assert.equal($('nav-matches').textContent, '5 matches');
  search.value = 'bL'; search.fire('input'); app.render(state);
  assert.deepEqual(names(), ['Blue']); assert.equal($('nav-matches').textContent, '1 match');
  search.value = 'ready'; search.fire('input');
  assert.deepEqual(names(), []); assert.equal($('nav-matches').textContent, '0 matches');
  search.fire('keydown', 'Escape');
  assert.equal(search.value, ''); assert.equal(names().length, 6);
  assert.deepEqual(calls, []);
});

test('recentKeys keeps the newest items, puts a later saved item first on a tie and always keeps the active one', () => {
  const keys = ['a', 'b', 'c', 'd', 'e', 'f'];
  assert.deepEqual(ui.recentKeys(keys, [5, 0, 9, 0, 0, 0], null, 4), ['c', 'a', 'f', 'e']);
  assert.deepEqual(ui.recentKeys(keys, [5, 0, 9, 0, 0, 0], 'b', 4), ['c', 'a', 'f', 'b']);
  assert.deepEqual(ui.recentKeys(keys, [5, 0, 9, 0, 0, 0], 'a', 4), ['c', 'a', 'f', 'e'], 'an active item already shown keeps its place');
  assert.deepEqual(ui.recentKeys(keys, [5, 0, 9, 0, 0, 0], 'gone', 4), ['c', 'a', 'f', 'e']);
  assert.deepEqual(ui.recentKeys(['a', 'b'], [0, 0], null, 4), ['b', 'a']);
  assert.deepEqual(ui.recentKeys(keys, [1, 2, 3, 4, 5, 6]), ['f', 'e', 'd', 'c', 'b', 'a']);
});

test('the recent route is a fixed local POST', async () => {
  const calls = [], api = ui.makeAPI(token, async (url, options) => {calls.push([url, options]); return json({});});
  await api.recent({game: 'Amber'});
  assert.equal(calls[0][0], '/api/recent'); assert.equal(calls[0][1].method, 'POST'); assert.equal(calls[0][1].credentials, 'omit');
  assert.deepEqual(JSON.parse(calls[0][1].body), {game: 'Amber'});
});

// Seven games and six servers: more than the four the sidebar shows of each.
function manyHarness() {
  const h = sidebarHarness('play'), {state, app} = h;
  state.servers.entries = Array.from({length: 6}, (_, i) => ({name: 'Server ' + i, server: 's' + i + '.example.org:1', check: {status: 'unchecked'}}));
  state.servers.entries[4].check = {status: 'reachable', checked_at: 900};
  state.games.entries = Array.from({length: 7}, (_, i) => ({name: 'Game ' + i, server_name: 'Server 0', server: 's0.example.org:1', program: 'demo'}));
  state.recent = {games: {'Game 1': 500, 'Game 5': 400}, servers: [{server: 's2.example.org:1', status_url: '', at: 300}]};
  app.render(state);
  const shown = () => h.items().filter(b => b.dataset.name).map(b => b.dataset.name);
  return {...h, shown};
}

test('the sidebar shows the four most recent games and servers in saved order, then All links with their counts', () => {
  const {$, shown, calls, recents, items} = manyHarness();
  // Games by last opened, added or started; servers by that or their last check; a tie puts the later saved item first.
  assert.deepEqual(shown(), ['Game 1', 'Game 4', 'Game 5', 'Game 6', 'Server 2', 'Server 3', 'Server 4', 'Server 5']);
  assert.equal($('nav-all-games').hidden, false); assert.equal($('nav-all-games').textContent, 'All games (7) ›');
  assert.equal($('nav-all-games').getAttribute('aria-label'), 'All games, 7 saved');
  assert.equal($('nav-all-servers').textContent, 'All servers (6) ›');
  assert.equal($('nav-all-servers').getAttribute('aria-label'), 'All servers, 6 saved');
  assert.ok(items().includes($('nav-all-games')) && items().includes($('nav-all-servers')), 'the All links are in the sidebar keyboard order');
  // The search covers every saved item, not just the four shown.
  $('nav-search').value = 'game'; $('nav-search').fire('input');
  assert.equal(shown().length, 7); assert.equal($('nav-matches').textContent, '7 matches');
  $('nav-search').value = 's0.example'; $('nav-search').fire('input');
  assert.deepEqual(shown(), [], 'the sidebar search is by name only');
  $('nav-search').value = 'server 0'; $('nav-search').fire('input');
  assert.deepEqual(shown(), ['Server 0']);
  $('nav-search').fire('keydown', 'Escape');
  assert.equal(shown().length, 8);
  assert.deepEqual([calls, recents], [[], []], 'showing and searching the lists sends nothing');
});

test('opening an item not among the four records it and puts it in the short list; the open item is always shown', () => {
  const {$, shown, calls, recents, page, document, app, state, games} = manyHarness();
  $('nav-search').value = 'game 0'; $('nav-search').fire('input');
  games()[0].click();
  assert.equal(document.activeElement, $('game-heading'));
  assert.equal($('nav-search').value, 'game 0', 'a search that shows the item is kept');
  $('nav-search').fire('keydown', 'Escape');
  assert.deepEqual(shown().slice(0, 4), ['Game 0', 'Game 1', 'Game 5', 'Game 6']);
  assert.equal(games()[0].getAttribute('aria-current'), 'page');
  assert.deepEqual(recents, [{game: 'Game 0'}]);
  // From the Servers page: a server that is not shown joins the list when opened.
  page('servers').click();
  $('servers-list').children[0].querySelector('button').click();
  assert.deepEqual(recents.at(-1), {server: 's0.example.org:1', status_url: ''});
  assert.deepEqual(shown().slice(4), ['Server 0', 'Server 2', 'Server 4', 'Server 5']);
  // A later poll keeps the page's item shown, even when four others are newer.
  state.recent = {games: {'Game 1': 9e15, 'Game 2': 9e15, 'Game 3': 9e15, 'Game 4': 9e15}, servers: []};
  app.render(state);
  assert.deepEqual(shown().slice(4), ['Server 0', 'Server 3', 'Server 4', 'Server 5']);
  page('play').click(); games()[0].click();
  assert.deepEqual(shown().slice(0, 4), ['Game 0', 'Game 2', 'Game 3', 'Game 4'], 'the open game takes the fourth place');
  assert.deepEqual(calls, [], 'recording is not an action');
});

test('All games opens a Games page with every game, its own search and order, and + Add game', () => {
  const {$, page, document, calls, recents, state, app} = manyHarness();
  const rows = () => $('games-list').children.filter(li => !li.hidden).map(li => li.firstChild.dataset.item);
  $('nav-all-games').click();
  assert.equal($('page-games').hidden, false); assert.equal(document.activeElement, $('games-heading'));
  assert.equal(page('games').getAttribute('aria-current'), 'page');
  assert.equal($('games-total').textContent, '7 of 64');
  assert.deepEqual(rows(), ['Game 1', 'Game 5', 'Game 6', 'Game 4', 'Game 3', 'Game 2', 'Game 0'], 'most recent first');
  assert.equal($('games-list').children[0].firstChild.getAttribute('aria-label'), 'Game 1, server Server 0, ready to play');
  $('games-sort').value = 'name'; $('games-sort').fire('change');
  assert.deepEqual(rows(), ['Game 0', 'Game 1', 'Game 2', 'Game 3', 'Game 4', 'Game 5', 'Game 6']);
  $('games-search').value = 'GAME 3'; $('games-search').fire('input');
  assert.deepEqual(rows(), ['Game 3']); assert.equal($('games-matches').textContent, '1 match');
  app.render(state);
  assert.deepEqual(rows(), ['Game 3'], 'a poll keeps the search');
  $('games-search').value = 'server 0'; $('games-search').fire('input');
  assert.equal(rows().length, 7, 'the page search also matches the server name');
  $('games-add').click(); assert.equal(document.activeElement, $('game-name'));
  page('home').click(); $('home-all-games').click();
  assert.equal($('page-games').hidden, false); assert.equal(document.activeElement, $('games-heading'));
  assert.deepEqual([calls, recents], [[], []]);
});

test('Home shows the three most recent games in saved order', () => {
  const {$} = manyHarness();
  assert.deepEqual($('home-games').children.map(li => li.querySelector('strong').textContent), ['Game 1', 'Game 5', 'Game 6']);
  assert.equal($('home-all-games').hidden, false);
});

test('the Servers page search finds servers by name or address and announces the count', () => {
  const {$, page, calls} = manyHarness();
  const rows = () => $('servers-list').children.filter(li => !li.hidden).length;
  page('servers').click();
  assert.equal(rows(), 6);
  $('servers-search').value = 's3.example'; $('servers-search').fire('input');
  assert.equal(rows(), 1); assert.equal($('servers-matches').textContent, '1 match');
  $('servers-search').value = 'server'; $('servers-search').fire('input');
  assert.equal(rows(), 6); assert.equal($('servers-matches').textContent, '6 matches');
  $('servers-search').value = ''; $('servers-search').fire('input');
  assert.equal($('servers-matches').textContent, '');
  assert.deepEqual(calls, []);
});

test('Host-only sidebar has Your server then Settings, glossary and Stop app, with Home still reachable', () => {
  const {items, page, $, state, app, games, servers} = sidebarHarness('host');
  assert.deepEqual(items().map(b => b.dataset.page || b.id), ['host', 'settings', 'nav-words', 'words-wizard', 'shutdown']);
  assert.equal(games().length + servers().length, 0);
  assert.ok($('app-header').contains(page('home')));
  page('host').fire('click'); assert.equal($('page-host').hidden, false);
  page('home').fire('click'); assert.equal($('page-home').hidden, false);
  state.settings.mode = 'both'; app.render(state);
  assert.equal(games().length + servers().length, 6);
  assert.ok($('navigation').contains(page('home')));
});

test('workspace buttons live in Settings and first run only and saving keeps the current mode', () => {
  const {$, app, state, document} = sidebarHarness('host');
  for (const id of ['page-settings', 'welcome']) {
    const buttons = $(id).querySelectorAll('[data-role]');
    assert.deepEqual(buttons.map(b => b.dataset.role), ['play', 'host', 'both']);
    assert.deepEqual(buttons.map(b => b.getAttribute('aria-pressed')), ['false', 'true', 'false']);
    assert.ok(buttons.every(b => b.tag === 'button' && b.handlers.click && b.dataset.mutates !== undefined));
  }
  assert.equal(document.querySelectorAll('[data-role]').length, 6);
  assert.equal($('app-header').querySelectorAll('[data-role]').length, 0);
  assert.equal(app.draftSettings().mode, 'host');
  state.settings.mode = ''; app.render(state);
  assert.equal($('welcome').hidden, false);
  assert.equal($('app-header').querySelectorAll('[data-page]').length, 0);
  assert.ok(!$('glossary').closest('[hidden]') && !$('shutdown').closest('[hidden]'));
});

test('a game and a server focus their own headings, and Add opens each form', async () => {
  const {games, servers, $, document, calls, app, state} = sidebarHarness();
  $('nav-search').value = 'Blue'; $('nav-search').fire('input');
  const gamePage = name => {
    assert.equal($('page-home').hidden, true); assert.equal($('page-play').hidden, true);
    assert.equal($('page-game').hidden, false); assert.equal(document.activeElement, $('game-heading'));
    assert.equal(document.activeElement.tabIndex, -1); assert.equal($('game-heading-name').textContent, name);
  };
  games()[1].fire('click'); gamePage('Blue');
  $('nav-search').fire('keydown', 'Escape');
  servers()[2].fire('click');
  assert.ok($('page-play').hidden && $('page-home').hidden && !$('page-server').hidden);
  assert.equal(document.activeElement, $('server-heading'));
  assert.equal(document.activeElement.tabIndex, -1);
  assert.equal($('server-endpoint').value, state.servers.entries[2].server);
  for (const kind of ['game', 'server']) {
    $('add-' + kind).fire('click'); assert.equal(document.activeElement, $(kind + '-name'));
  }
  assert.ok(!$('page-addserver').hidden && $('page-addserver').contains($('servers-form')));
  games()[0].click();
  const next = {...state, games: {entries: state.games.entries.slice(1)}};
  app.afterRemove(next, $('nav-games'), 'Amber', $('add-game'));
  assert.equal(document.activeElement, games()[0]);
  assert.deepEqual(calls, []);
  $('add-game').fire('click');
  $('game-name').value = 'New'; $('game-server').value = '0';
  app.api.post = (url, body) => {
    calls.push(url);
    return {...next, games: {entries: [...next.games.entries, {...body, server_name: 'East'}]}};
  };
  $('games-form').fire('submit');
  await new Promise(resolve => setImmediate(resolve));
  assert.deepEqual(calls, ['/api/games/add']);
  gamePage('New');
  assert.equal(games()[2].getAttribute('aria-current'), 'page');
});

test('one Tab stop and Up, Down, Home, End and Enter navigate visible sidebar controls', () => {
  const {items, page, $, document, app, state} = sidebarHarness();
  const onlyStop = b => assert.deepEqual(items().filter(item => item.tabIndex === 0).map(item => item.id || item.dataset.page), [b.id || b.dataset.page]);
  const press = (key, b) => {
    assert.equal(document.activeElement.fire('keydown', key), true);
    assert.equal(items().indexOf(document.activeElement), items().indexOf(b));
    onlyStop(b);
  };
  assert.equal($('navigation').tag, 'nav');
  assert.ok($('navigation').getAttribute('aria-label'));
  onlyStop(page('home')); page('home').focus();
  press('End', $('shutdown')); press('ArrowDown', $('shutdown')); press('ArrowUp', $('words-wizard')); press('ArrowUp', $('nav-words')); press('ArrowUp', page('settings'));
  // The arrows stop at the ends of the list rather than wrap round: Home and End are the way to the other end.
  press('Home', page('home')); press('ArrowUp', page('home')); press('ArrowDown', page('play'));
  $('nav-search').value = 'missing'; $('nav-search').fire('input');
  press('ArrowDown', page('games')); press('ArrowDown', $('add-game')); press('ArrowDown', page('servers')); press('ArrowDown', $('add-server'));
  press('ArrowDown', page('host')); app.render(state); onlyStop(page('host'));
  document.activeElement.fire('keydown', 'Enter');
  assert.equal(document.activeElement, $('host-title'));
});

test('the narrow window toggle swaps screens and returns focus to the selected item', () => {
  const {games, $, document, media, state, app} = sidebarHarness('both', 719);
  const css = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.css'), 'utf8');
  assert.match(css, /@media\(max-width:719px\)\{\s*\.workspace\{display:block\}/);
  const toggle = $('sidebar-toggle');
  function screen(list) {
    assert.equal(toggle.hidden, false); assert.equal(toggle.getAttribute('aria-expanded'), String(list));
    assert.equal($('sidebar').hidden, !list); assert.equal($('pages').hidden, list);
  }
  screen(false); toggle.fire('click'); screen(true);
  games()[1].fire('click'); screen(false); assert.equal(toggle.textContent, '‹ Games');
  app.render(state); toggle.fire('click'); screen(true);
  assert.equal(document.activeElement, games()[1]);
  toggle.fire('click'); screen(false);
  assert.equal(document.activeElement, $('game-heading'));
  $('game-heading').fire('keydown', '/'); screen(true);
  assert.equal(document.activeElement, $('nav-search'));
  media.matches = false; media.fire('change');
  assert.ok(toggle.hidden && !$('sidebar').hidden && !$('pages').hidden);
  assert.equal(sidebarHarness('play', 720).$('sidebar-toggle').hidden, true);
});

test('aria-current marks just the open sidebar destination through navigation, filtering and refresh', () => {
  const {games, servers, page, $, app, state, document} = sidebarHarness();
  function current(button) {
    const marked = document.querySelectorAll('[aria-current="page"]');
    assert.equal(marked.length, 1);
    assert.equal(marked[0], button);
  }
  current(page('home')); games()[1].fire('click'); current(games()[1]);
  app.render(state); current(games()[1]);
  $('nav-search').value = 'West'; $('nav-search').fire('input'); current(games()[1]);
  assert.equal($('page-game').hidden, false); assert.ok(games()[1].parentNode.hidden);
  servers()[1].fire('click'); current(servers()[1]);
  state.servers.entries[1].check.status = 'reachable'; app.render(state); current(servers()[1]);
  for (const name of ['settings', 'profile', 'friends', 'trophies', 'host', 'play', 'home']) {
    page(name).fire('click'); current(page(name)); assert.equal($('page-' + name).hidden, false);
  }
});

const settled = () => new Promise(resolve => setImmediate(resolve));
function gameHarness() {
  const h = sidebarHarness('play'), {state, app, calls} = h;
  const server = state.servers.entries[0], game = state.games.entries[0];
  Object.assign(state.settings, {server: state.servers.entries[1].server, name: 'Default'});
  Object.assign(server, {status_url: 'https://east.example.org/status'});
  Object.assign(game, {status_url: server.status_url, title_id: 'TEST00001_00', player_name: 'Player', args: [' two words ', '-q'], allow_shared: true});
  app.api.post = (url, body) => {
    calls.push([url, body]);
    if (url === '/api/games/add') {
      const {replace, ...entry} = body;
      const saved = state.servers.entries.find(s => s.server === entry.server && (s.status_url || '') === entry.status_url);
      const updated = {...entry, server_name: saved.name};
      if (replace) state.games.entries[state.games.entries.findIndex(g => g.name === replace)] = updated;
      else state.games.entries.push(updated);
    }
    if (url === '/api/games/remove') state.games.entries = state.games.entries.filter(g => g.name !== body.name);
    return state;
  };
  app.render(state);
  h.games()[0].fire('keydown', 'Enter');
  return {...h, game, server};
}

test('game page opens by name from either row with Play first and no automatic request', () => {
  const {$, game, page, games, document, calls} = gameHarness();
  assert.equal($('game-heading-name').textContent, game.name);
  assert.equal($('game-letter').textContent, 'A');
  assert.equal($('game-letter').getAttribute('aria-hidden'), 'true');
  assert.equal($('game-play').getAttribute('aria-label'), 'Play Amber');
  assert.equal($('page-game').querySelector('button, input, select'), $('game-play'));
  assert.equal($('game-online-name').textContent, 'Player');
  $('page-game').querySelector('[data-page="friends"]').click();
  assert.equal(document.activeElement, $('friends-title'));
  page('play').click();
  $('games-body').rows[1].firstChild.querySelector('button').click();
  assert.equal($('game-heading-name').textContent, 'Blue');
  assert.match($('game-online-name').textContent, /default name/i);
  assert.equal(games()[1].getAttribute('aria-current'), 'page');
  page('play').click(); $('games-body').rows[0].click();
  assert.equal(document.activeElement, $('game-heading'));
  assert.equal($('game-heading-name').textContent, 'Amber');
  assert.deepEqual(calls, []);
});

test('game page Play waits for the existing confirmation and repeats only the original request with the answer', async () => {
  const {$, app, game, calls, state} = gameHarness();
  game.launch_key = game.name;
  const request = {name: game.name, program: game.program, server: game.server, launch_key: game.launch_key, title: game.title_id, room: '', link: false, confirm: ''};
  app.api.post = (url, body) => {
    calls.push([url, body]);
    return body.confirm ? state : {confirm: 'yes', program: game.program, args: game.args, allow_shared: true};
  };
  $('game-play').click(); await settled();
  assert.deepEqual(calls, [['/api/games/play', request]]);
  assert.equal($('confirm-dialog').open, true);
  assert.equal($('confirm-description').textContent, ui.playConfirmText(game.name, game.program, game.args, true));
  $('confirm-dialog').querySelector('[value="cancel"]').click(); await settled();
  assert.equal(calls.length, 1);
  $('game-play').click(); await settled();
  $('confirm-accept').click(); await settled();
  assert.deepEqual(calls.slice(1), [['/api/games/play', request], ['/api/games/play', {...request, confirm: 'yes'}]]);
});

test('game page Play restores keyboard focus after a dialog closes without stealing it from another target', async () => {
  for (const target of ['body', 'closed dialog', 'details', 'other game', 'pointer']) {
    const {$, app, document, games, state} = gameHarness();
    const play = $('game-play'), details = $('game-details-toggle');
    let finish;
    app.api.post = () => new Promise(resolve => { finish = resolve; });
    if (target !== 'pointer') play.focus();
    play.click();
    assert.ok(play.disabled);
    document.activeElement = document.body;
    if (target === 'closed dialog') document.activeElement = $('confirm-accept');
    if (target === 'details') details.focus();
    if (target === 'other game') {
      games()[1].click();
      assert.equal($('game-heading-name').textContent, 'Blue');
      document.activeElement = document.body;
    }
    finish(state);
    await settled();
    const expected = target === 'details' ? details : ['body', 'closed dialog'].includes(target) ? play : document.body;
    assert.ok(document.activeElement === expected, target);
  }
});

test('game page Set the program opens Details and focuses the editable program box', async () => {
  const {$, games, document, state, app, calls} = gameHarness();
  games()[1].click();
  assert.equal($('game-play').textContent, 'Set the program');
  $('game-play').click(); await settled();
  assert.equal($('game-details-toggle').getAttribute('aria-expanded'), 'true');
  assert.ok($('game-details').contains($('game-program')));
  assert.equal(document.activeElement, $('game-program'));
  $('game-program').value = '/example/demo'; app.render(state);
  assert.equal($('game-program').value, '/example/demo');
  assert.deepEqual(calls, []);
  $('games-form').fire('submit'); await settled();
  assert.equal(calls[0][0], '/api/games/add'); assert.equal(calls[0][1].replace, 'Blue');
  assert.equal(calls[0][1].program, '/example/demo');
  assert.equal($('game-play').textContent, 'Play');
  assert.equal(document.activeElement, $('game-heading'));
  assert.ok($('page-play').contains($('games-form')));
});

test('game page server choice saves exactly an Edit and rolls back on refusal', async () => {
  const {$, calls, game, app, state, document} = gameHarness();
  const pick = $('game-pick');
  assert.equal(pick.value, '0');
  assert.equal($('game-endpoint').textContent, state.servers.entries[0].server);
  pick.value = '1'; pick.fire('change'); await settled();
  assert.deepEqual(calls, [['/api/games/add', {replace: game.name, name: game.name, server: state.servers.entries[1].server, status_url: '',
    title_id: game.title_id, player_name: 'Player', program: game.program, args: game.args, allow_shared: true}]]);
  assert.equal(pick.value, '1');
  app.api.post = async () => { throw new Error('Refused'); };
  pick.focus(); pick.value = '2'; pick.fire('change'); $('game-details-toggle').focus(); await settled();
  assert.equal(document.activeElement, $('game-details-toggle'));
  assert.equal(pick.value, '1'); assert.equal($('error').textContent, 'Refused');
  assert.equal($('game-endpoint').textContent, state.servers.entries[1].server);
});

test('game page Check server uses the saved pair and announces only the last saved check in plain words', async () => {
  const {$, game, server, state, calls, app} = gameHarness();
  server.check = {status: 'unchecked'}; app.render(state);
  assert.match($('game-status').textContent, /Not checked yet/);
  assert.equal($('game-status').getAttribute('aria-live'), 'polite');
  server.check = {status: 'reachable', checked_at: Date.now(), round_trip_ms: 18.4};
  $('game-check').click(); await settled();
  assert.deepEqual(calls, [['/api/servers/check', {server: server.server, status_url: server.status_url, title: game.title_id}]]);
  game.title_id = ''; app.render(state);
  $('game-check').click(); await settled();
  assert.deepEqual(calls[1], ['/api/servers/check', {server: server.server, status_url: server.status_url}]);
  assert.match($('game-status').textContent, /Server answers/); assert.match($('game-age').textContent, /ago · 18 ms/);
  assert.equal($('game-check-detail').textContent, '✓ Server answers');
  server.check.status = 'unavailable'; app.render(state);
  assert.match($('game-status').textContent, /No answer/); assert.doesNotMatch($('game-age').textContent, /ms/);
  assert.ok($('game-recover').hidden && !$('game-play').hidden && !$('game-check').disabled);
  state.servers.entries.shift(); app.render(state);
  assert.match($('game-status').textContent, /removed/);
  for (const id of ['game-check', 'doctor-run', 'game-play']) assert.equal($(id).disabled, true);
});

test('Choose server focuses the picker without checking or playing, then saves only the new pair', async () => {
  const {$, app, state, game, server, calls, document} = gameHarness();
  game.trophy_id = 'trophies';
  server.check.room_list = [{title: game.title_id, id: '7', current: 1, max: 2, members: ['Player']}];
  app.render(state);
  assert.match($('game-pick-help').textContent, /Saved automatically/);
  assert.equal($('game-rooms').children.length, 1);
  state.servers.entries.shift(); game.server_name = '';
  const other = state.servers.entries[0];
  Object.assign(other, {server: server.server, status_url: 'https://other.example.org/status'});
  app.render(state);
  const recover = $('game-recover'), pick = $('game-pick');
  assert.ok(!recover.hidden && !recover.disabled && $('game-play').hidden && $('game-check').hidden);
  assert.equal(recover.textContent, 'Choose server');
  assert.match($('game-pick-help').textContent, /selection will be saved/);
  assert.equal(recover.getAttribute('aria-label'), 'Choose server for Amber');
  assert.equal(recover.getAttribute('aria-describedby'), 'game-status');
  assert.equal(pick.value, '');
  assert.equal($('game-rooms').children.length, 0);
  assert.equal($('game-age').textContent, '');
  assert.deepEqual($('games-body').rows[0].querySelectorAll('button').map(b => b.textContent), ['Amber', 'Edit', 'Remove']);
  recover.focus(); recover.fire('keydown', 'Enter'); await settled();
  app.render(state); assert.equal(document.activeElement, pick);
  assert.deepEqual(calls, []);
  pick.value = '0'; pick.fire('change');
  assert.ok(pick.disabled);
  document.activeElement = document.body; // Chromium drops focus when a control becomes disabled.
  await settled();
  assert.equal(document.activeElement, pick);
  assert.deepEqual(calls, [['/api/games/add', {replace: game.name, name: game.name, server: other.server, status_url: other.status_url,
    player_name: game.player_name, title_id: game.title_id, program: game.program, args: game.args, allow_shared: true, trophy_id: game.trophy_id}]]);
  assert.ok(recover.hidden && !$('game-play').hidden && !$('game-check').disabled);
  assert.match($('game-status').textContent, /No answer/);
});

test('Add server reuses the game editor, survives polling and navigation, and only saves on submit', async () => {
  const {$, app, state, document, games, page, calls} = libraryHarness();
  const game = state.games.entries[0];
  Object.assign(game, {server_name: '', program: '/example/RecompLauncher', args: ['--play', 'amber'], trophy_id: 'list'});
  state.servers.entries = []; app.render(state); games()[0].click();
  const recover = $('game-recover'), address = $('game-new-address');
  assert.equal(recover.textContent, 'Add server');
  assert.equal(recover.getAttribute('aria-label'), 'Add server for Amber');
  assert.ok(!recover.hidden && !$('game-status').closest('[hidden]'));
  assert.ok($('game-launch-note').hidden && $('game-pick').closest('[hidden]') && $('game-pick').disabled);
  assert.doesNotMatch($('game-rooms-note').textContent, /Choose a saved server/);
  const edit = async () => {
    recover.focus(); recover.fire('keydown', 'Enter'); await settled();
    assert.equal($('game-details-toggle').getAttribute('aria-expanded'), 'true');
    assert.equal($('game-server').value, 'new');
    assert.equal(document.activeElement, address);
  };
  await edit();
  address.value = 'New.example.org:5'; app.render(state); assert.equal(document.activeElement, address);
  page('home').click(); games()[0].click(); await edit();
  assert.equal(address.value, 'New.example.org:5');
  $('game-edit-cancel').fire('keydown', 'Enter');
  assert.equal(document.activeElement, recover); assert.ok($('game-details').hidden);
  await edit(); assert.equal(address.value, '');
  assert.equal($('game-launcher').value, game.program); assert.equal($('game-catalog').value, 'amber');
  assert.deepEqual(calls, []);
  address.value = 'New.example.org:5'; $('games-form').fire('submit'); await settled();
  assert.deepEqual(calls.map(c => c[0]), ['/api/servers/add', '/api/games/add']);
  assert.deepEqual(calls[0][1], {name: 'New.example.org:5', server: 'New.example.org:5', status_url: '', partner: false});
  assert.equal(calls[1][1].replace, game.name); assert.equal(calls[1][1].server, 'new.example.org:5');
  assert.deepEqual(calls[1][1].args, game.args); assert.equal(calls[1][1].trophy_id, game.trophy_id);
  assert.equal(document.activeElement, $('game-heading'));
  assert.ok(recover.hidden && !$('game-play').hidden && !$('game-launch-note').hidden);
  assert.match($('game-status').textContent, /Not checked yet/);
});

test('server recovery preserves another draft on cancel and ignores an active invite', async () => {
  const {$, app, state, game, page, games, calls, document} = gameHarness();
  state.servers.entries = []; game.server_name = ''; app.render(state);
  page('play').click(); $('game-name').value = 'Draft'; $('game-new-address').value = 'draft.example.org:7';
  games()[0].click(); $('game-recover').click(); await settled();
  assert.ok($('confirm-dialog').open);
  $('confirm-dialog').querySelector('[value="cancel"]').click(); await settled();
  assert.equal($('game-name').value, 'Draft'); assert.equal($('game-new-address').value, 'draft.example.org:7');
  assert.ok($('page-play').contains($('games-form')));
  app.applyJoinOffer({server: 'invite.example.org:5', room: '9', title: game.title_id});
  assert.ok($('game-recover').hidden && $('game-play').hidden && !$('play-join-add').hidden);
  $('game-recover').click(); $('game-play').click(); await settled();
  assert.ok(!$('confirm-dialog').open && $('game-details').hidden);
  $('play-join-dismiss').click();
  assert.ok(!$('game-recover').hidden && $('game-play').hidden);
  assert.equal(document.activeElement, $('game-heading'));
  $('game-recover').click(); $('confirm-accept').click(); await settled();
  assert.equal(document.activeElement, $('game-new-address'));
  assert.equal($('game-new-address').value, ''); assert.equal($('game-name').value, game.name);
  assert.deepEqual(calls, []);
});

test('Remove server warns about only the games using this exact address and status URL', async () => {
  const {$, app, state, servers, calls, pair, click} = libraryHarness();
  servers()[0].click(); $('server-details').open = true;
  for (const count of [1, 2, 0]) {
    // Both games have the same game address. Only one initially uses this status URL.
    if (count === 2) state.games.entries[1].status_url = pair.status_url;
    if (!count) state.games.entries = [];
    app.render(state); await click('server-remove');
    const note = $('confirm-description').textContent;
    assert.doesNotMatch(note, /Nothing else changes/);
    if (count) assert.match(note, count === 1 ? /One saved game will need another server/ : /2 saved games will need another server/);
    else assert.doesNotMatch(note, /saved game/);
    $('confirm-dialog').querySelector('[value="cancel"]').click(); await settled();
    assert.deepEqual(calls, []);
  }
});

test('game page Details starts closed, keeps focus and edits the saved values in place', async () => {
  const {$, document, app, state, game, games} = gameHarness();
  const toggle = $('game-details-toggle');
  function expanded(open) {
    assert.equal(toggle.getAttribute('aria-expanded'), String(open));
    assert.equal($(toggle.getAttribute('aria-controls')).hidden, !open);
  }
  expanded(false); toggle.focus(); toggle.fire('keydown', 'Enter'); expanded(true);
  app.render(state); expanded(true); assert.equal(document.activeElement, toggle);
  assert.equal($('game-line').value, ui.gameLine(game.server, 'Player'));
  assert.equal($('game-arguments').textContent, game.args.join('\n'));
  $('game-edit').click(); await settled();
  assert.equal($('game-allow-shared').checked, true);
  assert.equal($('game-title-id').value, game.title_id);
  assert.equal($('game-args').firstChild.value, game.args[0]);
  $('game-edit-cancel').click(); toggle.click(); expanded(false);
  toggle.click(); games()[1].click(); expanded(false);
});

test('game page doctor names its saved server even with dirty Play boxes and drops the report on a switch', async () => {
  const {$, calls, app, state, server, game, games, page} = gameHarness();
  app.api.post = (url, body) => { calls.push([url, body]); return {report: 'Sample report', steps: []}; };
  page('play').click(); $('play-server').fire('input'); $('doctor-run').click();
  assert.equal($('doctor-run').disabled, true); assert.deepEqual(calls, []);
  assert.equal($('doctor-run').textContent, 'Run connection doctor on ' + state.settings.server);
  assert.equal($('doctor-dirty').textContent, ui.doctorGate(true, state.settings.server)); assert.ok($('doctor-dirty').textContent.includes(state.settings.server));
  games()[0].click(); $('game-details-toggle').click();
  assert.ok($('game-details').contains($('doctor-run')));
  assert.equal($('doctor-run').textContent, 'Run connection doctor on ' + server.server, 'the button names the game\'s saved server');
  $('doctor-run').click(); await settled();
  assert.deepEqual(calls, [['/api/doctor', {server: server.server, status_url: server.status_url, title: game.title_id}]]);
  assert.equal($('doctor-report').value, 'Sample report'); assert.equal($('doctor-report-box').hidden, false);
  games()[1].click(); assert.equal($('doctor-report').value, '');
  page('play').click(); assert.ok($('page-play').contains($('doctor-panel')));
  assert.equal($('doctor-run').disabled, true);
});

test('game rooms use the newest exact title and server pair, setting the default changes only the Play target', async () => {
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  assert.match(html, /id="game-there"[^>]*>Set as default server<\/button>/);
  const {$, game, server, app, state, calls} = gameHarness();
  const room = {title: game.title_id.toLowerCase(), id: '7', current: 1, max: 4, members: ['One!']};
  const other = {...room, id: '8', title: game.title_id.slice(1)};
  const rows = () => $('game-rooms').children.map(r => r.textContent);
  server.check = {status: 'reachable', checked_at: 1, rooms: 2, room_list: [room, other]};
  state.partners = [{...server, status_url: '', checked_at: 5, status: 'reachable', rooms: [{...room, id: '9'}]}];
  app.render(state);
  assert.deepEqual(rows(), ['Room 7 · 1 of 4 players']);
  assert.equal($('game-rooms').querySelector('.member-name').textContent, 'One?');
  const members = $('game-rooms').querySelector('details');
  assert.equal(members.open, false); members.open = true;
  server.check.room_list[0].current = 4; app.render(state);
  assert.equal($('game-rooms').querySelector('details').open, true);
  assert.equal($('game-rooms').querySelector('summary').textContent, 'Members (1 of 4 shown)');
  assert.deepEqual(rows(), ['Room 7 · 4 of 4 players']);
  $('game-room-free').checked = true; $('game-room-free').fire('input'); assert.deepEqual(rows(), []);
  $('game-room-free').checked = false; $('game-room-text').value = '42'; $('game-room-text').fire('input'); assert.deepEqual(rows(), []);
  $('game-room-text').value = ''; $('game-room-text').fire('input');
  server.check.room_list[0].current = 1;
  state.partners.push({...server, checked_at: 2, status: 'out_of_date', rooms: [other, {...room, id: '10'}]});
  app.render(state); assert.deepEqual(rows(), ['Room 10 · 1 of 4 players']);
  assert.match($('game-rooms-note').textContent, /Out of date/);
  assert.equal($('game-there').hidden, false); $('game-there').click(); await settled();
  assert.deepEqual(calls, [['/api/servers/use', {server: server.server, status_url: server.status_url}]]);
  Object.assign(state.settings, {server: server.server, status_url: server.status_url});
  state.play = {address: server.server, checked_at: 3, status: 'reachable', titled: true, rooms: [other, room], notice: {text: 'Sample'}};
  app.render(state); assert.deepEqual(rows(), ['Room 7 · 1 of 4 players']); assert.equal($('game-there').hidden, true);
  assert.match($('game-notice').textContent, /Sample/);
  game.title_id = ''; app.render(state); assert.deepEqual(rows(), []);
});

test('game room scope survives empty and unrelated checks on the same server', () => {
  const {$, game, server, app, state} = gameHarness();
  const pair = {server: server.server, status_url: server.status_url};
  Object.assign(state.settings, pair);
  const room = {title: game.title_id, id: '7', current: 1, max: 4};
  const other = {...room, title: 'COOP', id: '8'};
  const feed = {...pair, status: 'reachable', checked_at: 100, rooms: [room]};
  const play = (title, rooms) => ({address: pair.server, status: 'reachable', source: 'game_connection',
    titled: true, query_title: title, checked_at: 200, rooms});
  const saved = (title, rows) => ({status: 'reachable', query_title: title, checked_at: 300,
    rooms: rows.length, room_list: rows.length ? rows : undefined});
  function expect(label, ids, check, latest, watched = feed) {
    state.partners = []; app.render(state); // Each case starts with a new watched feed.
    server.check = check || {status: 'unchecked'};
    state.play = latest || {};
    state.partners = [watched];
    app.render(state);
    assert.deepEqual($('game-rooms').children.map(r => r.textContent.split(' ')[1]), ids, label);
  }
  expect('watched', ['7']);
  for (const rows of [[other], []]) {
    expect('different Play title', ['7'], null, play(other.title, rows));
    expect('different saved title', ['7'], saved(other.title, rows));
  }
  expect('unknown scope', ['7'], saved(undefined, []), play(undefined, []));
  expect('matching Play title', [], null, play(game.title_id.toLowerCase(), []));
  expect('matching saved title', [], saved(game.title_id, []));
  expect('all titles', [], saved('', []));
  expect('Play status page for all titles', [], null, {...play('', []), source: 'status_page', titled: false});
  expect('hello only', ['7'], {...saved('', []), no_room_list: true});
  const replacement = play(game.title_id, [{...room, id: '9'}]);
  expect('newer Play result', ['9'], saved(other.title, []), replacement);
  expect('newer watched result', ['7'], saved(game.title_id, []), replacement, {...feed, checked_at: 400});
  expect('same timestamp', [], saved(game.title_id, []), {...replacement, checked_at: 300}, {...feed, checked_at: 300});
  expect('different Play address', ['7'], null, {...replacement, address: 'other.example.org:1'});
  state.settings.status_url = 'https://east.example.org/changed';
  expect('different Play status URL', ['7'], null, replacement);
  expect('different watched server', [], null, null, {...feed, server: 'other.example.org:1'});
  expect('different watched status URL', [], null, null, {...feed, status_url: state.settings.status_url});
});

test('a different check cannot revive cleared rooms before the watched feed catches up', () => {
  for (const scope of ['TEST00001_00', '']) {
    const {$, game, server, app, state} = gameHarness();
    const room = {title: game.title_id, id: '7', current: 1, max: 4};
    const feed = {...server, status: 'reachable', checked_at: 100, rooms: [room]};
    state.partners = [feed];
    const visible = () => { app.render(state); return $('game-rooms').children.length; };
    assert.equal(visible(), 1);
    server.check = {status: 'reachable', checked_at: 200, query_title: scope, rooms: 0};
    assert.equal(visible(), 0);
    server.check = {status: 'reachable', checked_at: 300, query_title: 'COOP', rooms: 0};
    assert.equal(visible(), 0);
    feed.checked_at = 400;
    assert.equal(visible(), 1);
    Object.assign(state.settings, {server: server.server, status_url: server.status_url});
    state.play = {address: server.server, status: 'reachable', source: 'status_page', checked_at: 500, query_title: scope, rooms: []};
    assert.equal(visible(), 0);
    state.play.query_title = 'COOP'; state.play.checked_at++;
    assert.equal(visible(), 0);
    server.check = {status: 'reachable', checked_at: 600, query_title: scope, rooms: 1, room_list: [room]};
    assert.equal(visible(), 1);
  }
});

test('late local state cannot revive a room cleared by an explicit check', async () => {
  const {$, game, server, app, state} = gameHarness();
  const room = {title: game.title_id, id: '7', current: 1, max: 4};
  state.partners = [{...server, status: 'reachable', checked_at: 1, rooms: [room]}];
  app.render(state);
  assert.equal($('game-rooms').children.length, 1);
  let reply;
  const old = structuredClone(state);
  app.api.state = () => new Promise(resolve => { reply = resolve; });
  $('refresh-state').click();
  server.check = {status: 'reachable', checked_at: 2, query_title: '', rooms: 0};
  $('game-check').click(); await settled();
  assert.equal($('game-rooms').children.length, 0);
  reply(old); await settled();
  assert.equal($('game-rooms').children.length, 0);
});

test('game page trophies match the title ID first and save a fallback list without changing the game ID', async () => {
  const {$, app, game, state, calls, games} = gameHarness();
  const title = (name, id) => ({catalog: {title_id: id, name, trophies: [{id: 1, name: 'Example'}]}, unlocks: [{trophy_id: 1, unlocked: true, unlocked_at: Date.now() - 125000}]});
  state.profile = {titles: [title(game.name, 'Other.List'), title('Matching', game.title_id)]};
  app.render(state);
  assert.equal($('game-list-label').hidden, true);
  assert.equal($('game-trophies-note').textContent, 'Matching · 1 of 1 reported');
  const reported = $('game-trophies').rows[0].children[2].firstChild;
  assert.equal(reported.textContent, 'Reported 2 min ago'); assert.ok(reported.getAttribute('title'), 'the full date and time is the title');
  state.profile.titles.pop(); app.render(state);
  assert.equal($('game-list-label').hidden, false);
  assert.equal($('game-list').children[1].value, 'Other.List');
  $('game-list').value = 'Other.List'; $('game-list').fire('change'); await settled();
  assert.equal(calls[0][0], '/api/games/add');
  assert.equal(calls[0][1].trophy_id, 'Other.List'); assert.equal(calls[0][1].title_id, game.title_id);
  games()[1].click(); games()[0].click();
  assert.equal($('game-list').value, 'Other.List');
  assert.match($('game-trophies-note').textContent, /^Amber/);
  app.api.post = async () => { throw new Error('Refused'); };
  $('game-list').value = ''; $('game-list').fire('change'); await settled();
  assert.equal($('game-list').value, 'Other.List');
  state.profile.titles.push(title('Automatic', game.title_id)); app.render(state);
  assert.match($('game-trophies-note').textContent, /^Automatic/);
});

test('game page Remove asks first, cancellation keeps the game and acceptance focuses the next item', async () => {
  const {$, calls, document, games} = gameHarness();
  $('game-details-toggle').click(); $('game-remove').click(); await settled();
  assert.equal($('confirm-dialog').open, true); assert.deepEqual(calls, []);
  $('confirm-dialog').querySelector('[value="cancel"]').click(); await settled();
  assert.deepEqual(calls, []); assert.equal(games().length, 3);
  $('game-remove').click(); $('confirm-accept').click(); await settled();
  assert.deepEqual(calls, [['/api/games/remove', {name: 'Amber'}]]);
  assert.equal(games().length, 2); assert.equal(document.activeElement, games()[0]);
  assert.equal($('page-game').hidden, true);
});

test('game page filters fill Play for an explicit check without sending a request', async () => {
  const {$, calls, game} = gameHarness();
  $('game-details-toggle').click();
  $('game-board-id').value = '42'; $('game-boards').checked = true;
  $('game-filters').fire('submit'); await settled();
  assert.equal($('page-play').hidden, false);
  assert.equal($('play-server').value, game.server); assert.equal($('play-status-url').value, game.status_url);
  assert.equal($('play-title-id').value, game.title_id);
  assert.equal($('play-board-id').value, '42'); assert.equal($('play-boards').checked, true);
  assert.deepEqual(calls, []);
});

test('empty Games setup opens Add game, which saves an inline server first and stops on refusal', async () => {
  for (const refuse of ['server', 'game', '']) {
    const {$, calls, app, state, document} = sidebarHarness('play');
    state.settings.setup_done = false; state.games.entries = []; state.servers.entries = [];
    app.render(state);
    assert.match($('setup-title').textContent, /No games yet/);
    assert.equal($('setup-list').children.length, 3);
    $('setup-list').children[1].querySelector('button').click();
    assert.equal(document.activeElement, $('game-name')); assert.deepEqual(calls, []);
    $('game-name').value = 'New'; $('game-server').value = 'new'; $('game-server').fire('change');
    assert.equal($('game-new-box').hidden, false);
    $('game-new-address').value = 'Test.example.org:1';
    app.api.post = async (url, body) => {
      calls.push(url);
      if (url === '/api/servers/add') {
        if (refuse === 'server') throw new Error('Invalid address');
        state.servers.entries.push({...body, server: 'test.example.org:1', check: {status: 'unchecked'}});
      } else {
        assert.equal(body.server, 'test.example.org:1');
        if (refuse === 'game') throw new Error('Invalid game');
        state.games.entries.push({...body, server_name: 'Test'});
      }
      return state;
    };
    $('games-form').fire('submit'); await settled();
    assert.deepEqual(calls, refuse === 'server' ? ['/api/servers/add'] : ['/api/servers/add', '/api/games/add']);
    if (refuse) {
      assert.equal($('game-name').value, 'New'); assert.equal($('game-server').value, refuse === 'server' ? 'new' : '0');
      assert.equal($('error').hidden, false);
    } else assert.equal(document.activeElement, $('game-heading'));
  }
});

test('empty Games setup in Both keeps the general title and the host rows after the game rows', () => {
  const {$, app, state, calls} = sidebarHarness('both');
  state.settings.setup_done = false; state.games.entries = []; state.servers.entries = [];
  app.render(state);
  assert.equal($('setup-title').textContent, 'Get started.');
  const rows = [...$('setup-list').children].map(li => li.querySelector('strong').textContent);
  assert.equal(rows.length, 6);
  assert.match(rows[0], /Add a server/); assert.match(rows[2], /Press Play/); assert.match(rows[3], /Listen address/);
  state.games.entries = [{name: 'Amber', server: 'a.example.org:1', status_url: '', server_name: 'A'}];
  app.render(state);
  assert.equal($('setup-title').textContent, 'Get started.');
  assert.match([...$('setup-list').children][0].querySelector('strong').textContent, /Server/);
  assert.deepEqual(calls, []);
});

test('saved-server status and ping words carry a tone and never rely on colour', () => {
  assert.equal(ui.statusTone('reachable'), 'tone-good');
  assert.equal(ui.statusTone('unavailable'), 'tone-alert');
  assert.equal(ui.statusTone(''), '');
  assert.equal(ui.pingWord(18.4), '18 ms · Fast');
  assert.equal(ui.pingWord(99.4), '99 ms · Fast');
  assert.equal(ui.pingWord(100), '100 ms · OK');
  assert.equal(ui.pingWord(249), '249 ms · OK');
  assert.equal(ui.pingWord(250), '250 ms · Slow');
  assert.equal(ui.pingWord(0), '');
  assert.equal(ui.pingWord(undefined), '');
  assert.equal(ui.pingTone(18), 'tone-good');
  assert.equal(ui.pingTone(120), 'tone-warn');
  assert.equal(ui.pingTone(900), 'tone-alert');
  assert.equal(ui.pingTone(0), '');
  const html = fs.readFileSync(path.join(__dirname, '..', 'app', 'internal', 'webui', 'assets', 'index.html'), 'utf8');
  assert.match(html, /<th scope="col">Status<\/th><th scope="col">Last check<\/th><th scope="col">Ping<\/th><th scope="col">Rooms<\/th>/);
});

test('Play shows the last check\'s ping as a rounded word, only when reachable', () => {
  const js = fs.readFileSync(path.join(__dirname, '..', 'app', 'internal', 'webui', 'assets', 'app.js'), 'utf8');
  assert.match(js, /const ping = p\.status === 'reachable' \? pingWord\(p\.round_trip_ms\) : '';/);
  assert.match(js, /text\('play-check-time', [^\n]*' · Ping ' \+ ping/);
  assert.doesNotMatch(js, /p\.round_trip_ms \+ ' ms'/);
});

test('filterRooms narrows by title or room id and free slots', () => {
  const rooms = [{id: 'R1', title: 'Alpha Race', current: 2, max: 4}, {id: 'zed9', title: 'Beta', current: 4, max: 4}, {id: 'R3', title: 'alpha duel', current: 0, max: 2}];
  assert.equal(ui.filterRooms(rooms, '', false).length, 3);
  assert.deepEqual(ui.filterRooms(rooms, ' ALPHA ', false).map(r => r.id), ['R1', 'R3']);
  assert.deepEqual(ui.filterRooms(rooms, 'zed', false).map(r => r.id), ['zed9']);
  assert.deepEqual(ui.filterRooms(rooms, '', true).map(r => r.id), ['R1', 'R3']);
  assert.deepEqual(ui.filterRooms(rooms, 'beta', true), []);
  assert.deepEqual(ui.filterRooms(null, 'x', true), []);
});
test('room filter ids exist and the filter sits outside the play form', () => {
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  for (const id of ['rooms-filter', 'rooms-filter-text', 'rooms-filter-free', 'rooms-filter-note']) assert.match(html, new RegExp('id="' + id + '"'));
  const form = html.slice(html.indexOf('id="play-form"'), html.indexOf('</form>', html.indexOf('id="play-form"')));
  assert.doesNotMatch(form, /rooms-filter/);
});

test('filterRooms is pure and the filter row is outside the play form', () => {
  assert.deepEqual(ui.filterRooms([{id: 'x', title: 'T', current: 0, max: 1}], 't', true).map(r => r.id), ['x']);
  const html = fs.readFileSync(path.join(__dirname, '..', 'app/internal/webui/assets/index.html'), 'utf8');
  const form = html.slice(html.indexOf('<form id="play-form"'), html.indexOf('</form>', html.indexOf('<form id="play-form"')));
  assert.ok(!form.includes('rooms-filter'));
});

test('Home has no separate server check, links to Servers, and its Stop host reuses the Host handler', () => {
  const root = path.join(__dirname, '../app/internal/webui/assets'), html = fs.readFileSync(path.join(root, 'index.html'), 'utf8'), js = fs.readFileSync(path.join(root, 'app.js'), 'utf8');
  const home = html.slice(html.indexOf('<section id="page-home"'), html.indexOf('<section id="page-play"'));
  assert.doesNotMatch(home, /overview-check|overview-target|Server check|No server selected/);
  assert.doesNotMatch(js, /overview-check|overview-target|overview-play|homeCheckGate|nowPlaying/);
  assert.match(home, /<button type="button" id="home-servers" data-page="servers">Servers ›<\/button>/);
  assert.match(html, /<button type="button" id="overview-host-stop" data-mutates hidden>Stop host<\/button>/);
  assert.match(js, /submit\('play-form', playCheck\);/);
  assert.match(js, /\$\('host-stop'\)\.addEventListener\('click', \(\) => action\(stopOwnedHost\)\)/);
  assert.match(js, /\$\('overview-host-stop'\)\.addEventListener\('click', \(\) => action\(stopOwnedHost\)\)/);
  assert.match(js, /const stopOwnedHost = async \(\) => await confirm\('Stop your hosted server\?'/);
  assert.match(js, /show\('overview-host-stop', state\.host\.running\)/);
  assert.equal((js.match(/'\/api\/host\/stop'/g) || []).length, 2); // the route list and the one shared handler
});

test('a Home card words the game state and its server\'s last check as the glossary does', () => {
  const game = {name: 'G', program: '/games/g'}, server = status => ({name: 'S', server: 'play.example.org:1', check: {status}});
  assert.deepEqual(ui.homeCard(game, server('reachable')), {state: ['▶ Ready', 'tone-good'], server: ['✓ Server answers', 'tone-good'], act: 'play'});
  assert.deepEqual(ui.homeCard(game, server('unavailable')).server, ['✕ No answer at the last check', 'tone-alert']);
  assert.deepEqual(ui.homeCard(game, server('unchecked')).server, ['– Not checked yet', '']);
  assert.deepEqual(ui.homeCard({name: 'G'}, server('reachable')), {state: ['! No program', 'tone-warn'], server: ['✓ Server answers', 'tone-good'], act: 'program'});
  assert.deepEqual(ui.homeCard(game, undefined), {state: ['✕ Server removed', 'tone-alert'], server: null, act: ''});
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  for (const words of ['Ready', 'Server answers / No answer at the last check / Not checked yet']) assert.match(html, new RegExp('<dt>' + words));
});

// Run the browser helpers against a small fake DOM, as in the saved-server picker tests.
function watchedServersHarness(partners, {title = '', games = [], settings} = {}) {
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  const cut = (start, end) => {
    const i = js.indexOf(start), j = js.indexOf(end, i + start.length);
    assert.ok(i >= 0 && j > i, 'missing browser helper: ' + start);
    return js.slice(i, j);
  };
  const element = tag => ({
    tag, textContent: '', children: [], dataset: {}, events: {}, attributes: {}, value: '', hidden: false, open: false,
    append(...children) { this.children.push(...children); },
    setAttribute(name, value) { this.attributes[name] = String(value); },
    focus() { doc.activeElement = this; },
    replaceChildren(fragment) { this.children = fragment.children; },
    addEventListener(event, run) { this.events[event] = run; },
    set innerHTML(_) { assert.fail('room feed must be rendered as text'); }
  });
  const doc = {createElement: element, createDocumentFragment: () => element('fragment'), activeElement: null};
  const panel = element('section'), list = element('div'), input = element('input');
  input.value = title;
  const elements = {'watched-servers': panel, 'watched-servers-list': list, 'play-title-id': input};
  const requests = [], state = {partners, games: {entries: games}, settings};
  const api = ui.makeAPI(token, async (url, options) => {
    requests.push({url, method: options.method, body: JSON.parse(options.body)});
    return json({settings: {}});
  });
  const body = [
    "let playDirty = false, settingsDirty = false, lanAsked = false, lanMessage = '';",
    "const show = (id, visible) => { $(id).hidden = !visible; };",
    cut('const node =', 'let state,'),
    cut('const ref =', 'let editingServer'),
    cut('function serverButton(', '// One line per server'),
    cut('const savedGames =', 'function gameButton'),
    cut('const titleKey =', 'function coversTitle('),
    cut('let partnersKey', 'function renderPlay'),
    cut('async function useServer(', 'async function removeServer'),
    'return renderPartners;'
  ].join('\n');
  const render = new Function('$', 'document', 'state', 'api', 'action', 'message', 'confirm', 'clean', 'ageWords', 'statusWord', 'statusTone', 'buildWords', 'memberLabels', body)(
    id => elements[id], doc, state, api, run => run(), () => {}, () => assert.fail('unexpected confirmation'),
    ui.clean, ui.ageWords, ui.statusWord, ui.statusTone, ui.buildWords, ui.memberLabels
  );
  const all = (root = list) => [root, ...root.children.flatMap(child => all(child))];
  render();
  return {panel, state, requests, render, input, all, doc, tagged: tag => all().filter(n => n.tag === tag)};
}
const watchedRoom = (extra = {}) => ({
  id: 1, title: 'NPWR00001_00', label: 'Example game', max: 4, current: 2, members: ['One', 'Two'], age: '12s', ...extra
});
const watchedFeed = (extra = {}) => ({
  name: 'Friends', server: 'play.example.org:36100', status_url: 'https://status.example.org',
  status: 'reachable', checked_at: 0, clients: 7, rooms: [watchedRoom()], more: false, ...extra
});

test('other saved servers is a hidden Play panel until there is a watched feed', () => {
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  const markup = html.slice(html.indexOf('id="page-play"'), html.indexOf('id="page-host"'));
  assert.match(markup, /id="watched-servers" aria-labelledby="watched-servers-title" hidden/);
  assert.match(markup, />Other servers you saved<\/h2>/);
  assert.match(markup, /A server you watch sees an ordinary request from your address, like a website\./);
  const h = watchedServersHarness([]);
  assert.equal(h.panel.hidden, true);
  assert.equal(watchedServersHarness().panel.hidden, true);
  h.state.partners = [watchedFeed({status: 'not_checked', rooms: []})];
  h.render();
  assert.equal(h.panel.hidden, false);
  h.state.partners = [];
  h.render();
  assert.equal(h.panel.hidden, true);
  assert.equal(h.tagged('section').length, 0);
  assert.deepEqual(h.requests, []);
});

test('watched servers show each status word and give old rooms a muted style and check age', () => {
  const h = watchedServersHarness([
    watchedFeed(),
    watchedFeed({status: 'out_of_date', checked_at: Date.now() - 5 * 60 * 1000}),
    watchedFeed({status: 'unavailable'}),
    watchedFeed({status: 'not_checked'})
  ], {title: 'NPWR00001_00'});
  const status = h.tagged('section').map(section => section.children[0].children[1].textContent);
  assert.deepEqual(status, ['● Server answers', '◐ Out of date · 5 min ago', '✕ Not available', '○ Not checked yet']);
  assert.equal(h.tagged('ul').length, 2);
  assert.match(h.tagged('ul')[1].className, /watched-rooms-stale/);
  const sections = h.tagged('section');
  assert.equal(sections[1].children[1].textContent, 'Last check · 1 public room · 7 connected clients');
  for (const unavailable of sections.slice(2)) assert.equal(unavailable.children.length, 1, 'only the heading and status');
});

test('room labels are literal text, unknown IDs are small, and room counts, age and overflow are shown', () => {
  const label = '<b>Example game</b>';
  const h = watchedServersHarness([watchedFeed({
    rooms: [watchedRoom({label}), watchedRoom({id: 2, title: 'MYSTERY', label: 'MYSTERY'})], more: true
  })]);
  assert.deepEqual(h.tagged('h3').map(n => n.textContent), ['Friends']);
  assert.ok(h.tagged('span').some(n => n.textContent === label));
  assert.deepEqual(h.tagged('small').map(n => n.textContent), ['MYSTERY']);
  const texts = h.all().map(n => n.textContent);
  for (const value of ['2 public rooms shown (partial list) · 7 connected clients', '2 of 4 players', '12s']) assert.ok(texts.includes(value), value);
});

test('a watched title can have multiple rooms, including an empty room and a player in both occupied rooms', () => {
  const h = watchedServersHarness([watchedFeed({clients: 2, rooms: [
    watchedRoom(), watchedRoom({id: '9007199254740993', current: 1, members: ['One']}), watchedRoom({id: 3, current: 0, members: []})
  ]})], {title: 'NPWR00001_00'});
  const texts = h.all().map(n => n.textContent);
  for (const value of ['3 public rooms · 2 connected clients', '2 matching rooms · 3 occupied slots',
    'Room 1', 'Room 9007199254740993', 'Room 3', '2 of 4 players', '1 of 4 players', '0 of 4 players']) assert.ok(texts.includes(value), value);
  assert.equal(h.tagged('button').length, 1);
  assert.equal(h.tagged('details').length, 2);
  assert.doesNotMatch(texts.join(' '), /games being played|3 players/);
});

test('an empty watched list, a partial list and missing counts stay distinct', () => {
  const h = watchedServersHarness([
    watchedFeed({rooms: [], clients: 1}),
    watchedFeed({rooms: [], more: true, clients: 0}),
    watchedFeed({rooms: undefined, clients: undefined}),
    watchedFeed({rooms: [watchedRoom({current: undefined})]})
  ], {title: 'NPWR00001_00'});
  assert.deepEqual(h.tagged('section').map(n => n.children[1].textContent), [
    '0 public rooms · 1 connected client', '0 public rooms shown (partial list) · 0 connected clients',
    'Room list unavailable · Client count unavailable', '1 public room · 7 connected clients'
  ]);
  assert.ok(h.all().some(n => n.textContent === 'Player count unavailable'));
  assert.equal(h.tagged('button').length, 0);
});

test('room members stay inside a closed disclosure and it stays open when the feed updates', () => {
  const h = watchedServersHarness([watchedFeed({rooms: [watchedRoom({members: ['<em>One</em>', 'Two']})]})]);
  const [details] = h.tagged('details');
  assert.equal(details.open, false);
  assert.deepEqual(details.children.map(n => n.tag), ['summary', 'p']);
  assert.deepEqual(details.children[1].children.map(n => [n.className, n.textContent]), [['member', ''], [undefined, ', '], ['member', '']]);
  assert.deepEqual(details.children[1].children.filter(n => n.className === 'member').map(m => m.children.map(n => n.textContent)), [['?em?One??em?'], ['Two']]);
  assert.equal(h.all().filter(n => n.textContent.includes('<em>')).length, 0);
  details.open = true;
  h.state.partners[0].rooms[0].age = '18s';
  h.render();
  assert.equal(h.tagged('details')[0].open, true);
});

test('matching Play and saved game IDs show one default server button and count occupancy before member names are capped', () => {
  const h = watchedServersHarness([watchedFeed({
    rooms: [watchedRoom(), watchedRoom({id: 2, title: 'NPWR00002_00', current: 17, max: 20}), watchedRoom({id: 3, title: 'OTHER'})]
  })], {title: 'NPWR00001_00', games: [{title_id: 'NPWR00001_00', name: 'My first game'}, {title_id: 'NPWR00002_00', name: 'My second game'}]});
  assert.deepEqual(h.tagged('button').map(n => n.textContent), ['Set as default server']);
  const texts = h.tagged('span').map(n => n.textContent);
  for (const value of ['My second game', '17 of 20 players', '2 matching rooms · 19 occupied slots']) assert.ok(texts.includes(value), value);
  const members = h.tagged('details')[1];
  assert.equal(members.children[0].textContent, 'Members (2 of 17 shown)');
  assert.deepEqual(h.all(members).filter(n => n.className === 'member-name').map(n => n.textContent), ['One', 'Two']);
});

test('Set as default server makes only the existing Use request for the exact saved server pair', async () => {
  const first = watchedFeed(), second = watchedFeed({status_url: 'https://other.example.org'});
  const h = watchedServersHarness([first, second], {title: 'NPWR00001_00'});
  assert.deepEqual(h.requests, []);
  await h.tagged('button')[1].events.click();
  assert.deepEqual(h.requests, [{
    url: '/api/servers/use', method: 'POST', body: {server: second.server, status_url: second.status_url}
  }]);
});

test('a label or partial ID match gives no default server hint or button', () => {
  const h = watchedServersHarness([watchedFeed()], {title: 'NPWR00001', games: [{name: 'Example game'}]});
  assert.equal(h.tagged('button').length, 0);
  assert.equal(h.all().some(n => n.textContent.includes('matching room')), false);
  h.input.value = 'NPWR00001_00';
  h.render();
  assert.equal(h.tagged('button').length, 1);
});

test('the watched servers block adds no polling, sounds, notifications, badges or title changes, and no forbidden words', () => {
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  const i = js.indexOf('let partnersKey'), j = js.indexOf('function renderPlay', i);
  assert.ok(i >= 0 && j > i);
  const render = js.slice(i, j);
  for (const banned of [/\bapi\./, /\bfetch\(/, /setInterval|setTimeout/, /Notification|Audio|\.play\(|vibrate/, /document\.title|setAppBadge|favicon/, /innerHTML|insertAdjacentHTML|outerHTML/]) {
    assert.doesNotMatch(render, banned);
  }
  // The only request it can make is the existing Use action, through the default server button.
  assert.match(render, /serverButton\('Set as default server', feed, useServer\)/);
  const words = /partner|federat|official|community server|centrali[sz]ed|cloud profile/i;
  const literals = render.match(/'(?:[^'\\]|\\.)*'/g) || [];
  for (const literal of literals) assert.doesNotMatch(literal, words);
  const block = html.slice(html.indexOf('id="watched-servers"'), html.indexOf('id="servers-panel"'));
  assert.ok(block.length > 0);
  assert.doesNotMatch(block, words);
  assert.doesNotMatch(html.slice(html.indexOf('id="games-form"'), html.indexOf('id="games-line-box"')), words);
});

test('a poll that changes room ages keeps focus on the same default server button or Members summary', () => {
  const h = watchedServersHarness([watchedFeed(), watchedFeed({name: 'Second', status_url: 'https://other.example.org'})], {title: 'NPWR00001_00'});
  h.tagged('button')[1].focus();
  h.state.partners[0].rooms[0].age = '42s'; h.state.partners[1].rooms[0].age = '42s';
  h.render();
  assert.ok(h.all().includes(h.doc.activeElement), 'focus moved off the list');
  assert.equal(h.doc.activeElement, h.tagged('button')[1]);
  h.tagged('summary')[1].focus();
  h.state.partners[1].rooms[0].age = '72s';
  h.render();
  assert.equal(h.doc.activeElement, h.tagged('summary')[1]);
  // Focus that is not in the list is left alone.
  h.doc.activeElement = null;
  h.state.partners[1].rooms[0].age = '99s';
  h.render();
  assert.equal(h.doc.activeElement, null);
});

test('title IDs match without regard to letter case', () => {
  const h = watchedServersHarness([watchedFeed({rooms: [watchedRoom({title: 'NPWR00001_00'})]})], {games: [{title_id: 'npwr00001_00', name: 'Mine'}]});
  assert.deepEqual(h.tagged('button').map(n => n.textContent), ['Set as default server']);
  assert.ok(h.tagged('span').some(n => n.textContent === 'Mine'));
  const typed = watchedServersHarness([watchedFeed({rooms: [watchedRoom({title: 'npwr00001_00'})]})], {title: 'Npwr00001_00'});
  assert.equal(typed.tagged('button').length, 1);
});

test('a matching room with no players gives no hint', () => {
  const h = watchedServersHarness([watchedFeed({rooms: [watchedRoom({current: 0, members: []})]})], {title: 'NPWR00001_00'});
  assert.equal(h.tagged('button').length, 0);
  assert.equal(h.all().some(n => n.textContent.includes('matching room')), false);
  assert.ok(h.all().some(n => n.textContent === '0 of 4 players'));
  // Rooms without players do not add to the count of rooms that have them.
  const mixed = watchedServersHarness([watchedFeed({rooms: [watchedRoom({current: 0, members: []}), watchedRoom({id: 2, current: 3})]})], {title: 'NPWR00001_00'});
  assert.ok(mixed.all().some(n => n.textContent === '1 matching room · 3 players'));
});

test('the current Play target gets no hint, and each default server button names its server', () => {
  const feed = watchedFeed(), other = watchedFeed({name: 'Second', status_url: 'https://other.example.org'});
  const h = watchedServersHarness([feed, other], {title: 'NPWR00001_00', settings: {server: feed.server, status_url: feed.status_url}});
  assert.deepEqual(h.tagged('button').map(n => n.attributes['aria-label']), ['Set as default server, Second']);
  assert.deepEqual(h.all().filter(n => n.textContent.includes('matching room')).map(n => n.textContent), ['1 matching room · 2 players']);
  h.state.settings = {server: 'elsewhere.example.org:36100', status_url: ''};
  h.render();
  assert.deepEqual(h.tagged('button').map(n => n.attributes['aria-label']), ['Set as default server, Friends', 'Set as default server, Second']);
});
test('buildWords shows the first 8 characters of a room compatibility key, and nothing without one', () => {
  assert.equal(ui.buildWords('0123456789abcdef'), ' · build 01234567');
  assert.equal(ui.buildWords('b7'), ' · build b7');
  assert.equal(ui.buildWords(''), '');
  assert.equal(ui.buildWords(undefined), '');
  assert.equal(ui.buildWords(42), '');
});

test('the server notice banner shows the text and the stop time, and nothing without a notice', () => {
  const now = Date.UTC(2026, 0, 1, 12, 0, 0);
  assert.equal(ui.noticeLine(null, now), '');
  assert.equal(ui.noticeLine({text: ''}, now), '');
  assert.equal(ui.noticeLine({text: 7}, now), '');
  assert.equal(ui.noticeLine({text: 'Maintenance tonight', stops_at: 0}, now), 'Message from the server: Maintenance tonight');
  const soon = ui.noticeLine({text: 'Server restarting in 5 minutes for an update', stops_at: now + 300000}, now);
  assert.match(soon, /^Message from the server: Server restarting in 5 minutes for an update \(stopping about .+\)$/);
  assert.equal(ui.noticeLine({text: 'Restarting', stops_at: now - 1}, now), 'Message from the server: Restarting (its stop time has passed)');
});

test('the launch exchange hands a checked add-server offer to the page and nothing else', async () => {
  const capture = {bootstrap: nonce, token: ''}, offers = [];
  const add = {server: 'play.example.org:36100', name: 'Friends'};
  assert.equal(await ui.openSession(capture, storage(), async () => json({token, add}), o => offers.push(o)), token);
  assert.deepEqual(offers, [{server: 'play.example.org:36100', name: 'Friends'}]);
  for (const bad of [{server: 'play.example.org', name: ''}, {server: 'play.example.org:0', name: ''}, {server: 'play.example.org:70000', name: ''}, {server: 'user@play.example.org:1', name: ''}, {server: 'play.example.org/x:1', name: ''}, {server: 'play.example.org:1', name: 'a‮b'}, {server: 'play.example.org:1', name: 'x'.repeat(65)}, {server: 'play.example.org:1'}, 'play.example.org:1', null]) {
    assert.equal(await ui.openSession(capture, storage(), async () => json({token, add: bad}), o => offers.push(o)), token);
  }
  assert.equal(offers.length, 1, 'a malformed offer reached the page');
  // A refused link reaches the page only as a flag, and wins over any offer in the same reply.
  const notes = [];
  assert.equal(await ui.openSession(capture, storage(), async () => json({token, link_refused: true, add}), o => notes.push(o)), token);
  assert.deepEqual(notes, [{refused: true}]);
  assert.match(ui.LINK_REFUSED, /refused.*Nothing was saved, and no server named in the link was contacted/);
  assert.equal(await ui.openSession(capture, storage(), async () => json({token, add})), token, 'an offer without a handler is dropped');
});
test('addOfferFields uses the host as the name when the link has none', () => {
  assert.deepEqual(ui.addOfferFields({server: 'play.example.org:36100', name: ''}), {server: 'play.example.org:36100', name: 'play.example.org'});
  assert.deepEqual(ui.addOfferFields({server: '[2001:db8::1]:36100', name: ' '}), {server: '[2001:db8::1]:36100', name: '2001:db8::1'});
  assert.deepEqual(ui.addOfferFields({server: '192.0.2.1:1', name: 'LAN'}), {server: '192.0.2.1:1', name: 'LAN'});
  const astral = '\u{1F3AE}'.repeat(64); // 64 characters, 128 UTF-16 units: the app accepts it, so the page must too.
  assert.deepEqual(ui.addOfferFields({server: '192.0.2.1:1', name: astral}), {server: '192.0.2.1:1', name: astral});
  assert.equal(ui.addOfferFields({server: '192.0.2.1:1', name: astral + '\u{1F3AE}'}), null);
  // The same characters the app refuses: zero-width, bidi, byte order mark, Arabic letter mark, tab, line break, other spaces.
  for (const bad of ['a\u200bb', 'a\u202eb', 'a\ufeffb', 'a\u061cb', 'a\tb', 'a\nb', 'a\u00a0b', 'a\u3000b', 'a\u2028b']) assert.equal(ui.addOfferFields({server: '192.0.2.1:1', name: bad}), null, JSON.stringify(bad));
  assert.deepEqual(ui.addOfferFields({server: '192.0.2.1:1', name: 'Café über ネット'}), {server: '192.0.2.1:1', name: 'Café über ネット'});
  assert.match(ui.addOfferNote({server: 'play.example.org:36100'}), /Nothing was saved, and the link's server was not contacted.*press Add server/);
  assert.match(ui.addOfferElsewhere({server: 'play.example.org:36100'}), /Play page.*Nothing was saved, and the link's server was not contacted/);
  // The workspace buttons left the header in layout step a, so the note says where they are now.
  assert.match(ui.addOfferElsewhere({server: 'play.example.org:36100'}), /Choose Play or Both \(on the first-run cards, or later at the top of Settings\)/);
});
// Since 0.14.0 the app may contact the player's own watched or saved servers while a link note is shown, so no link note
// may say that nothing was contacted; each names the link's server (or the server Use filled in) instead.
test('link notes say the link\'s server was not contacted, never that nothing was', () => {
  const add = {server: 'play.example.org:36100'}, join = {server: 'play.example.org:36100', title: 'NPWR00860_00', room: '42'};
  const notes = [ui.addOfferNote(add), ui.addOfferElsewhere(add), ui.LINK_REFUSED, ui.joinOfferNote(join, null), ui.joinOfferNote(join, {name: 'Friends'}), ui.joinOfferElsewhere(join)];
  for (const note of notes) {
    assert.doesNotMatch(note, /saved or contacted|Nothing (?:was |is )?contacted/, note);
    assert.match(note, /the link's server was not contacted|no server named in the link was contacted|nothing (?:has )?contacted the link's server/, note);
  }
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.doesNotMatch(js, /saved or contacted/);
});
// applyAddOffer runs after app.js's browser-only early return, so the test cuts it out and runs it against a small fake DOM.
function addOfferHarness(mode) {
  const src = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  const reset = src.match(/  function resetServerForm\(\) \{[\s\S]*?\n  \}\n/), apply = src.match(/  function applyAddOffer\(fields\) \{[\s\S]*?\n  \}\n/);
  assert.ok(reset && apply, 'add-offer block not found');
  const els = {}, calls = [];
  const $ = id => els[id] || (els[id] = {id, value: 'typed', checked: true, hidden: true, textContent: '', focused: false, focus() {calls.push('focus:' + id);}, reset() {calls.push('reset:' + id); this.value = '';}});
  const text = (id, value) => { $(id).textContent = value; }, show = (id, visible) => { $(id).hidden = !visible; };
  const trap = new Proxy({}, {get: () => () => {calls.push('api'); throw new Error('request made');}});
  const body = 'let editingServer = {server: "old:1"}, setupLeft = false;\n' + reset[0] + apply[0] + '\nreturn {applyAddOffer, setupLeft: () => setupLeft, editing: () => editingServer};';
  const run = new Function('$', 'text', 'show', 'state', 'personal', 'addOfferNote', 'addOfferElsewhere', 'render', 'navigate', 'message', 'api', 'fetch', body)(
    $, text, show, {settings: {mode}}, ui.personal, ui.addOfferNote, ui.addOfferElsewhere, () => calls.push('render'), (page, focus) => calls.push('navigate:' + page + ':' + focus), value => calls.push('message:' + value), trap, () => calls.push('fetch'));
  return {els, calls, run, $};
}
test('an add-server link fills in the Add server form, focuses it, and saves or contacts nothing', () => {
  const h = addOfferHarness('play');
  h.run.applyAddOffer({server: 'play.example.org:36100', name: 'Friends'});
  assert.equal(h.$('server-name').value, 'Friends'); assert.equal(h.$('server-address').value, 'play.example.org:36100');
  assert.equal(h.$('server-status-url').value, ''); assert.equal(h.$('server-watch-rooms').checked, false);
  assert.equal(h.$('server-save').textContent, 'Add server'); assert.equal(h.$('server-edit-cancel').hidden, false);
  assert.equal(h.$('servers-link-note').hidden, false); assert.match(h.$('servers-link-note').textContent, /play\.example\.org:36100.*Nothing was saved/);
  assert.equal(h.run.editing(), null, 'an edit in progress became the target of the link');
  assert.equal(h.run.setupLeft(), true);
  assert.deepEqual(h.calls, ['render', 'navigate:addserver:false', 'reset:servers-form', 'focus:server-name']);
});
test('an add-server link in a host-only workspace only says where Saved servers are', () => {
  const h = addOfferHarness('host');
  h.run.applyAddOffer({server: 'play.example.org:36100', name: 'Friends'});
  assert.equal(h.calls.length, 1); assert.match(h.calls[0], /^message:.*Play page/);
  assert.equal(h.$('server-address').value, 'typed');
});
test('the link note sits in the Saved servers form panel as a hidden status', () => {
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  assert.match(html, /<p class="callout" id="servers-link-note" role="status" aria-live="polite" hidden><\/p>/);
  assert.ok(html.indexOf('id="servers-link-note"') < html.indexOf('id="servers-form"'));
});
test('the launch exchange hands a checked join request to the page and nothing else', async () => {
  const capture = {bootstrap: nonce, token: ''}, joins = [], adds = [];
  const join = {server: 'play.example.org:36100', title: 'NPWR00860_00', room: '42'};
  assert.equal(await ui.openSession(capture, storage(), async () => json({token, join}), o => adds.push(o), j => joins.push(j)), token);
  assert.deepEqual(joins, [join]); assert.deepEqual(adds, []);
  for (const bad of [
    {server: 'play.example.org', title: 'T', room: '1'}, {server: 'play.example.org:0', title: 'T', room: '1'}, {server: 'user@play.example.org:1', title: 'T', room: '1'},
    {server: 'play.example.org:1', title: 't', room: '1'}, {server: 'play.example.org:1', title: 'A'.repeat(13), room: '1'}, {server: 'play.example.org:1', title: '', room: '1'},
    {server: 'play.example.org:1', title: '<b>', room: '1'}, {server: 'play.example.org:1', title: 'T', room: '0'}, {server: 'play.example.org:1', title: 'T', room: '01'},
    {server: 'play.example.org:1', title: 'T', room: '18446744073709551616'}, {server: 'play.example.org:1', title: 'T', room: '9'.repeat(21)}, {server: 'play.example.org:1', title: 'T', room: 7},
    {server: 'play.example.org:1', title: 'T', room: '1;x'}, {server: 'play.example.org:1', title: 'T'}, 'play.example.org:1', null]) {
    assert.equal(await ui.openSession(capture, storage(), async () => json({token, join: bad}), o => adds.push(o), j => joins.push(j)), token);
  }
  assert.equal(joins.length, 1, 'a malformed join request reached the page');
  // The app never sends both; if it did, the add offer alone is used.
  await ui.openSession(capture, storage(), async () => json({token, join, add: {server: 'play.example.org:36100', name: ''}}), o => adds.push(o), j => joins.push(j));
  assert.equal(adds.length, 1); assert.equal(joins.length, 1);
  assert.equal(await ui.openSession(capture, storage(), async () => json({token, join})), token, 'a join request without a handler is dropped');
  // A refused link is only a flag and wins over a join request in the same reply; the note names no action.
  const notes = [];
  await ui.openSession(capture, storage(), async () => json({token, join, link_refused: true}), o => notes.push(o), j => joins.push(j));
  assert.deepEqual(notes, [{refused: true}]); assert.equal(joins.length, 1);
  assert.match(ui.LINK_REFUSED, /not a valid open-net:\/\/ link.*Nothing was saved, and no server named in the link was contacted/);
  assert.doesNotMatch(ui.LINK_REFUSED, /open-net:\/\/add/);
});
test('joinOfferFields takes the largest room ID and the notes say nothing was saved and no game is started', () => {
  const max = {server: '[2001:db8::1]:65535', title: 'A-B_C', room: '18446744073709551615'};
  assert.deepEqual(ui.joinOfferFields(max), max);
  // The server is checked as strictly as the app's Go check: the same names and addresses pass, odd forms do not.
  for (const server of ['localhost:1', '192.0.2.1:36100', '0.example.org:1', '1.2.example.org:1', '0xbox.example.org:1', '99999999999999999999.example.org:1', 'a-b.c1.example:1', '08.example.org:1'])
    assert.ok(ui.joinOfferFields({server, title: 'T', room: '1'}), server);
  for (const server of ['play..example.org:1', '-play.example.org:1', 'play-.example.org:1', 'play.1example:1', '127.1:1', '010.0.0.1:1', '256.0.0.1:1', '2130706433:1', '0x7f000001:1', '0x1f.example.org:1', '017.example.org:1', '0b1.example.org:1', '0o17.example.org:1', '[192.0.2.1]:1', 'a'.repeat(64) + '.example:1'])
    assert.equal(ui.joinOfferFields({server, title: 'T', room: '1'}), null, server);
  const fields = {server: 'play.example.org:36100', title: 'NPWR00860_00', room: '42'};
  assert.match(ui.joinOfferNote(fields, null), /room 42 of title NPWR00860_00 on play\.example\.org:36100, which is not in your saved servers.*No server or setting was saved, and nothing (?:has )?contacted the link's server.*Save & check server.*Fill in Add server/);
  assert.match(ui.joinOfferNote(fields, {name: 'Friends'}), /your saved server Friends \(play\.example\.org:36100\).*No server or setting was saved, and nothing (?:has )?contacted the link's server/);
  assert.doesNotMatch(ui.joinOfferNote(fields, {name: 'Friends'}, true), /No server or setting was saved/);
  assert.match(ui.joinOfferNote(fields, {name: 'Friends'}, true, true), /It is your Play target now/);
  assert.doesNotMatch(ui.joinOfferNote(fields, {name: 'Friends'}), /Add server/);
  assert.match(ui.joinLaunchNote(fields, null), /starts a game only when you press Play.*Start the game for NPWR00860_00 yourself.*room 42/);
  assert.match(ui.joinLaunchNote(fields, {name: 'Racer'}), /Your game Racer.*press Use on it under Games.*room 42/);
  assert.match(ui.joinLaunchNote(fields, {name: 'Racer'}, true), /Press Play to start the chosen game.*PSNR_ROOM joins room 42/);
  assert.match(ui.joinOfferElsewhere(fields), /room 42.*Play page.*No server or setting was saved, and nothing (?:has )?contacted the link's server/);
  assert.match(ui.joinOfferElsewhere(fields), /Choose Play or Both \(on the first-run cards, or later at the top of Settings\)/);
});
// applyJoinOffer and renderJoin run after app.js's browser-only early return, so the test cuts their block out and runs it
// against a small fake DOM. state is the test's own object, so a test can change it as a state refresh would.
function joinOfferHarness(mode, servers = [], gamesList = []) {
  const src = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  const start = src.indexOf('  // The room to show is kept apart'), end = src.indexOf('  function serverStatus(c)');
  assert.ok(start > 0 && end > start, 'join-offer block not found');
  const els = {}, calls = [];
  const $ = id => els[id] || (els[id] = {id, value: 'typed', checked: true, hidden: true, open: false, textContent: '', focus() {calls.push('focus:' + id);}});
  const text = (id, value) => { $(id).textContent = value; }, show = (id, visible) => { $(id).hidden = !visible; };
  const trap = new Proxy({}, {get: () => () => {calls.push('api'); throw new Error('request made');}});
  const state = {settings: {mode, server: 'saved.example.org:36100', status_url: 'https://saved.example.org/status'}, games: {entries: gamesList}, servers: {entries: servers}};
  const check = src.match(/  const playCheck = async \(\) => \{[^\n]*\};\n/);
  assert.ok(check, 'playCheck not found');
  const body = 'let currentPage = "play", setupLeft = false, playDirty = false;\n' + src.slice(start, end) + check[0] + '\nreturn {applyJoinOffer, renderJoin, clearLinkedRoom, dismissJoin, playCheck, setupLeft: () => setupLeft, playDirty: () => playDirty, setDirty: v => { playDirty = v; }, joinOffer: () => joinOffer, linkedRoom: () => linkedRoom};';
  const sent = [];
  const saveSettings = async next => { sent.push(['settings', {server: next.server, status_url: next.status_url}]); return null; };
  const run = new Function('$', 'text', 'show', 'state', 'personal', 'joinOfferNote', 'joinLaunchNote', 'joinOfferElsewhere', 'savedServers', 'syncPicked', 'renderRooms', 'renderPartners', 'controls', 'render', 'navigate', 'message', 'api', 'fetch', 'saveSettings', 'joinPlayGames', 'renderJoinPlay', 'openGame', 'focusPage', body)(
    $, text, show, state, ui.personal, ui.joinOfferNote, ui.joinLaunchNote, ui.joinOfferElsewhere, () => state.servers, () => calls.push('sync'), () => calls.push('rooms'), () => calls.push('partners'), () => calls.push('controls'),
    () => calls.push('render'), (page, focus) => calls.push('navigate:' + page + ':' + focus), value => calls.push('message:' + value), trap, () => calls.push('fetch'), saveSettings, ui.joinPlayGames, () => {}, name => calls.push('game:' + name), () => $('play-title').focus());
  return {els, calls, run, $, state, sent};
}
const joinFields = {server: 'play.example.org:36100', title: 'NPWR00860_00', room: '42'};
test('a join link for an unsaved server preselects Play, offers Add server, and saves or contacts nothing', () => {
  const h = joinOfferHarness('play');
  h.run.applyJoinOffer(joinFields);
  assert.equal(h.$('play-server').value, 'play.example.org:36100'); assert.equal(h.$('play-status-url').value, '');
  assert.equal(h.$('play-title-id').value, 'NPWR00860_00'); assert.equal(h.$('play-filters').open, true);
  assert.equal(h.$('rooms-filter-text').value, 'typed', 'the typed rooms filter is left alone'); assert.equal(h.run.linkedRoom(), '42');
  assert.equal(h.$('play-join-room').value, '42'); assert.equal(h.$('play-join').hidden, false); assert.equal(h.$('play-join-add').hidden, false);
  assert.match(h.$('play-join-note').textContent, /not in your saved servers.*No server or setting was saved, and nothing (?:has )?contacted the link's server/);
  assert.match(h.$('play-join-launch').textContent, /starts a game only when you press Play/);
  assert.equal(h.run.playDirty(), true, 'the filled-in boxes must count as unsaved edits'); assert.equal(h.run.setupLeft(), true);
  assert.deepEqual(h.run.joinOffer(), joinFields);
  assert.deepEqual(h.calls, ['render', 'navigate:play:false', 'sync', 'rooms', 'partners', 'controls', 'focus:play-join-title']);
});
test('a join link for a saved server uses its status URL and points at a matching game', () => {
  const h = joinOfferHarness('both', [{name: 'Other', server: 'other.example.org:36100'}, {name: 'Friends', server: 'play.example.org:36100', status_url: 'https://play.example.org/status'}],
    [{name: 'Elsewhere', server: 'other.example.org:36100', title_id: 'NPWR00860_00'}, {name: 'Racer', server: 'play.example.org:36100', title_id: 'NPWR00860_00'}]);
  h.run.applyJoinOffer(joinFields);
  assert.equal(h.$('play-status-url').value, 'https://play.example.org/status'); assert.equal(h.$('play-join-add').hidden, true);
  assert.match(h.$('play-join-note').textContent, /your saved server Friends.*No server or setting was saved, and nothing (?:has )?contacted the link's server/); assert.match(h.$('play-join-launch').textContent, /Your game Racer/);
  assert.ok(h.calls.includes('game:Racer'));
  assert.ok(!h.calls.includes('api') && !h.calls.includes('fetch'));
});
test('the join panel follows the state: Add server and Save & check end the nothing-saved note', () => {
  const h = joinOfferHarness('play');
  h.run.applyJoinOffer(joinFields);
  // The person adds the server through Fill in Add server: the next refresh shows it as saved, without the Add step.
  h.state.servers = {entries: [{name: 'Friends', server: 'play.example.org:36100'}]}; h.run.renderJoin();
  assert.equal(h.$('play-join-add').hidden, true);
  assert.match(h.$('play-join-note').textContent, /your saved server Friends/); assert.doesNotMatch(h.$('play-join-note').textContent, /No server or setting was saved|not in your saved servers/);
  // Then Save & check server: the Play boxes are saved and this server is the target.
  h.run.setDirty(false); h.state.settings.server = 'play.example.org:36100'; h.run.renderJoin();
  assert.match(h.$('play-join-note').textContent, /It is your Play target now/); assert.doesNotMatch(h.$('play-join-note').textContent, /No server or setting was saved/);
  // Saving the target alone, with the server still unsaved, also ends the note but keeps Fill in Add server.
  const u = joinOfferHarness('play');
  u.run.applyJoinOffer(joinFields); u.run.setDirty(false); u.state.settings.server = 'play.example.org:36100'; u.run.renderJoin();
  assert.match(u.$('play-join-note').textContent, /It is your Play target now/); assert.doesNotMatch(u.$('play-join-note').textContent, /No server or setting was saved/);
  assert.equal(u.$('play-join-add').hidden, false);
});
test('a link-set room matches one room ID exactly, and Show all rooms, Dismiss and a new link clear or replace it', () => {
  const rooms = [{id: '8', title: 'NPWR00860_00', current: 1, max: 4}, {id: '86', title: 'SYNTHETIC', current: 1, max: 4}, {id: '12', title: 'TITLE8', current: 1, max: 4}, {id: '18', title: 'T', current: 1, max: 4}];
  assert.deepEqual(ui.filterRooms(rooms, '', false, '8').map(r => r.id), ['8']);
  assert.deepEqual(ui.filterRooms(rooms, '8', false).map(r => r.id), ['8', '86', '12', '18'], 'the typed filter keeps matching any part');
  assert.deepEqual(ui.filterRooms(rooms, '', false, '').map(r => r.id), ['8', '86', '12', '18']);
  assert.deepEqual(ui.filterRooms([{id: '8', current: 4, max: 4}], '', true, '8'), [], 'the free-slots box still applies');
  assert.match(ui.linkedRoomWords('8'), /^Showing room 8 from a link\./);
  const h = joinOfferHarness('play');
  h.run.applyJoinOffer({...joinFields, room: '8'}); assert.equal(h.run.linkedRoom(), '8');
  h.run.clearLinkedRoom(); assert.equal(h.run.linkedRoom(), ''); assert.equal(h.$('play-join').hidden, false, 'Show all rooms keeps the panel');
  h.run.applyJoinOffer({...joinFields, room: '9'}); assert.equal(h.run.linkedRoom(), '9');
  h.run.applyJoinOffer({...joinFields, room: '10'}); assert.equal(h.run.linkedRoom(), '10', 'a new link replaces the room');
  h.run.dismissJoin(); assert.equal(h.run.linkedRoom(), ''); assert.equal(h.run.joinOffer(), null); assert.equal(h.$('play-join').hidden, true);
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  assert.match(html, /<div class="actions" id="rooms-linked" hidden><span class="tag" id="rooms-linked-note" role="status"><\/span><button type="button" id="rooms-linked-clear">Show all rooms<\/button><\/div>/);
});
test('the connection doctor waits while the Play boxes hold unsaved edits', () => {
  assert.equal(ui.doctorGate(false, 'play.example.org:36100'), '');
  assert.equal(ui.doctorGate(true, 'play.example.org:36100'), 'The Game server form above has unsaved edits. The doctor checks the saved game server, play.example.org:36100, so press Save & check server first to check what you typed.');
  assert.equal(ui.doctorGate(true, ''), 'The Game server form above has unsaved edits. The doctor checks only a saved game server, so press Save & check server first.');
  assert.equal(ui.doctorLabel('play.example.org:36100'), 'Run connection doctor on play.example.org:36100');
  assert.equal(ui.doctorLabel(''), 'Run connection doctor on the saved server');
  const src = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.match(src, /off\('doctor-run', blocked \|\| !state\.settings\.server \|\| playDirty\);/);
  assert.match(src, /\$\('doctor-run'\)\.addEventListener\('click', \(\) => \{\s+if \(doctorRunning \|\| !state \|\| \$\('doctor-run'\)\.disabled\) return;/);
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  assert.match(html, /<p class="muted" id="doctor-dirty" hidden><\/p>/);
});
test('a join link in a host-only workspace only says where to join from', () => {
  const h = joinOfferHarness('host');
  h.run.applyJoinOffer(joinFields);
  assert.equal(h.calls.length, 1); assert.match(h.calls[0], /^message:.*Play page/);
  assert.equal(h.$('play-server').value, 'typed'); assert.equal(h.$('play-join').hidden, true);
});
test('the join panel sits hidden above the Play form with a copy button for the room ID', () => {
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  assert.match(html, /<div class="panel" id="play-join" aria-labelledby="play-join-title" hidden>/);
  assert.ok(html.indexOf('id="play-join"') < html.indexOf('id="play-form"'));
  for (const id of ['play-join-note', 'play-join-launch', 'play-join-room', 'play-join-copy', 'play-join-add', 'play-join-dismiss', 'play-join-copy-note', 'play-filters']) assert.ok(html.includes('id="' + id + '"'), id);
  assert.match(html, /<button type="button" id="play-join-add" hidden>Fill in Add server<\/button>/);
});

test('Dismiss puts the Play boxes back to the saved settings, so a later submit sends the saved server, not the link', async () => {
  const h = joinOfferHarness('play');
  h.$('play-title-id').value = 'OLDTITLE';
  h.run.applyJoinOffer(joinFields);
  h.run.applyJoinOffer({...joinFields, room: '7'}); // a second link keeps the title from before the first
  assert.equal(h.$('play-server').value, 'play.example.org:36100'); assert.equal(h.run.playDirty(), true);
  h.calls.length = 0;
  h.run.dismissJoin();
  assert.equal(h.$('play-server').value, 'saved.example.org:36100'); assert.equal(h.$('play-status-url').value, 'https://saved.example.org/status');
  assert.equal(h.$('play-title-id').value, 'OLDTITLE'); assert.equal(h.run.playDirty(), false);
  assert.equal(h.$('play-join').hidden, true); assert.equal(h.run.linkedRoom(), '');
  assert.ok(h.calls.includes('controls'), 'the controls are refreshed, which re-enables the doctor');
  assert.ok(!h.calls.includes('focus:play-server'), 'focus must not be left in the Game server box');
  assert.ok(h.calls.includes('focus:play-title'));
  await h.run.playCheck();
  assert.deepEqual(h.sent, [['settings', {server: 'saved.example.org:36100', status_url: 'https://saved.example.org/status'}]]);
  const src = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.match(src, /\$\('play-join-dismiss'\)\.addEventListener\('click', dismissJoin\);/);
});
test('the link room waits for a check of the link server that finished after the link', () => {
  const offer = {server: 'play.example.org:36100', title: 'RACE'}, since = 1000;
  const play = {address: offer.server, status: 'reachable', checked_at: 2000, query_title: 'race', titled: true};
  assert.equal(ui.linkedRoomState(play, offer, '8', since), 'ready');
  for (const change of [{status: 'unavailable'}, {query_title: 'COOP'}, {titled: false}, {checked_at: 500}, {address: 'other.example.org:36100'}]) {
    assert.equal(ui.linkedRoomState({...play, ...change}, offer, '8', since), 'pending');
  }
  assert.equal(ui.linkedRoomState({address: 'other.example.org:36100', checked_at: 2000}, offer, '8', since), 'pending', 'an earlier check of another server');
  assert.equal(ui.linkedRoomState({address: 'play.example.org:36100', checked_at: 500}, offer, '8', since), 'pending', 'a check from before the link');
  assert.equal(ui.linkedRoomState({status: 'unchecked'}, offer, '8', since), 'pending');
  assert.equal(ui.linkedRoomState({address: 'play.example.org:36100', checked_at: 2000}, offer, '', since), 'none');
  assert.equal(ui.linkedRoomState({address: 'play.example.org:36100', checked_at: 2000}, null, '8', since), 'none');
  assert.equal(ui.linkedRoomPendingWords('8'), 'Room 8 will be shown after Save & check server.');
});
// The shared hostile names (server/testdata/hostile_names.json), decoded as JSON delivers them: each invalid UTF-8 byte becomes
// U+FFFD, which the rule shows as one '?', as the byte itself would be.
const nameAttacks = JSON.parse(require('node:fs').readFileSync(require('node:path').join(__dirname, '../server/testdata/hostile_names.json'), 'utf8'))
  .names.map(n => [new TextDecoder().decode(Buffer.from(n.name_hex, 'hex')), n.shown]);
test('displayName shows every hostile name by the allow list', () => {
  for (const [name, shown] of nameAttacks) assert.equal(ui.displayName(name), shown, name);
});
test('memberLabels gives the display name and, apart from it, the mark or a valid tag', () => {
  assert.deepEqual(ui.memberLabels({members: ['Ratchet ✓, x', 'Clank', 'Qwark', 'Old'], tags: ['a3f9', 'ffff', 'A3F9', '<b>'], signed_in: [false, true, false, false]}),
    [{name: 'Ratchet????x', mark: '', tag: '·a3f9'}, {name: 'Clank', mark: '✓', tag: ''}, {name: 'Qwark', mark: '', tag: ''}, {name: 'Old', mark: '', tag: ''}]);
  assert.deepEqual(ui.memberLabels({members: ['One']}), [{name: 'One', mark: '', tag: ''}]);
});
// The members' text as drawn: the name element, then a mark or tag element of its own.
const drawnMembers = list => list.children.filter(n => n.className === 'member').map(m => m.children.map(n => [n.className, n.textContent]));
test('watched rooms show every hostile name by the rule, with the mark and tag as elements of their own', () => {
  const members = nameAttacks.map(([name]) => name);
  const h = watchedServersHarness([watchedFeed({rooms: [watchedRoom({max: 32, current: members.length, members, tags: members.map((_, i) => (0xa000 + i).toString(16)), signed_in: members.map((_, i) => i === 1)})]})]);
  const [details] = h.tagged('details');
  assert.deepEqual(drawnMembers(details.children[1]), nameAttacks.map(([, shown], i) =>
    [['member-name', shown], i === 1 ? ['member-mark', ' ✓'] : ['member-tag', ' ·' + (0xa000 + i).toString(16)]]));
  const names = h.all().filter(n => n.className === 'member-name').map(n => n.textContent);
  assert.ok(names.every(n => /^[A-Za-z0-9_?-]*$/.test(n)));
});
test('the Play rooms table and leaderboards draw names through the rule', () => {
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.match(js, /r\.current \+ '\/' \+ r\.max, memberList\('span', r\)\]/);
  assert.match(js, /b\.leader \? displayName\(b\.leader\) : '—'/);
  assert.doesNotMatch(js, /members[^\n]*\.join\(', '\)/);
});
const colourDefaults = {
  dark: {background: '#101113', surface: '#161719', text: '#9f9e99', muted: '#7a837c', accent: '#a7d8b0', good: '#a7d8b0', warn: '#d9c27e', bad: '#ac7f7b'},
  light: {background: '#fbf1c7', surface: '#f4e8be', text: '#654735', muted: '#654735', accent: '#4f3829', good: '#2f6b2a', warn: '#7a4f00', bad: '#4f3829'}
};
test('colour contrast matches the status page and the Go mirror (config.TestContrast)', () => {
  const status = require('../server/status.js');
  for (const [a, b, want] of [['#000000', '#ffffff', 21], ['#777777', '#777777', 1], ['#777777', '#ffffff', 4.478], ['#767676', '#ffffff', 4.542], ['#7a837c', '#161719', 4.583]]) {
    assert.ok(Math.abs(ui.contrast(a, b) - want) < 0.001, a + ' on ' + b);
    assert.equal(ui.contrast(a, b), status.contrast(a, b));
  }
});
test('colour slots accept only #rrggbb and fall back to the default per slot', () => {
  assert.deepEqual(ui.COLOUR_SLOTS, ['background', 'surface', 'text', 'muted', 'accent', 'good', 'warn', 'bad']);
  for (const v of ['#000000', '#A7d8B0']) assert.equal(ui.validColour(v), true);
  for (const v of ['', '#fff', 'a7d8b0', '#a7d8b00', '#a7d8bg', ' #a7d8b0', 'red', null, 7]) assert.equal(ui.validColour(v), false);
  const set = ui.colourSet({background: '#ABCDEF', text: 'nope'}, colourDefaults.dark);
  assert.deepEqual(set, {...colourDefaults.dark, background: '#abcdef'});
});
test('the contrast warning is written in words for every pair below 4.5:1 and for bad values', () => {
  for (const mode of ['dark', 'light']) assert.deepEqual(ui.colourWarnings(colourDefaults[mode], colourDefaults[mode]), [], mode + ' defaults warn');
  const lines = ui.colourWarnings({...colourDefaults.dark, muted: '#333333', warn: '#zzzzzz'}, colourDefaults.dark);
  assert.deepEqual(lines, ['warn is not #rrggbb; the default #d9c27e is used.', 'muted on background is 1.4:1, below 4.5:1; it may be hard to read.', 'muted on surface is 1.4:1, below 4.5:1; it may be hard to read.']);
  // Rounded down, so a pair just under the limit never reads as 4.5:1.
  assert.match(ui.colourWarnings({...colourDefaults.light, background: '#ffffff', surface: '#ffffff', text: '#777777'}, colourDefaults.light).join('\n'), /text on background is 4\.4:1/);
});
test('custom colours set the page variables only when they differ from the preset', () => {
  assert.equal(ui.colourVars(colourDefaults.dark, colourDefaults.dark), null);
  assert.equal(ui.colourVars({}, colourDefaults.dark), null);
  assert.equal(ui.colourVars({...colourDefaults.light, text: 'bad'}, colourDefaults.light), null);
  const vars = ui.colourVars({...colourDefaults.dark, background: '#000000', text: '#ffffff'}, colourDefaults.dark);
  assert.deepEqual(vars, {'--page': '#000000', '--text': '#ffffff', '--strong': '#ffffff'});
  assert.deepEqual(ui.colourVars({...colourDefaults.dark, surface: '#202020'}, colourDefaults.dark), {'--panel': '#202020', '--hover': ui.mixColour('#202020', colourDefaults.dark.text, .12)});
  assert.equal(ui.mixColour('#000000', '#ffffff', .5), '#808080'); assert.equal(ui.mixColour('#123456', '#abcdef', 0), '#123456');
});
test('changing one colour slot leaves every other CSS variable at the preset', () => {
  // The preset's variables, from app.css: the page applies colourVars over them as inline values, so a variable left out
  // of colourVars keeps the stylesheet's own value (for example dark --alert #d19a94, light --alert #a12a1f).
  const css = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.css'), 'utf8');
  const all = [...new Set([...css.matchAll(/(--[a-z0-9]+)\s*:/g)].map(m => m[1]))];
  assert.ok(['--page', '--panel', '--hover', '--text', '--strong', '--frame', '--line', '--muted', '--detail', '--accent', '--good', '--warn', '--bad', '--alert'].every(v => all.includes(v)));
  for (const mode of ['dark', 'light']) for (const slot of ui.COLOUR_SLOTS) {
    const changed = ui.colourVars({...colourDefaults[mode], [slot]: '#010203'}, colourDefaults[mode]);
    assert.deepEqual(Object.keys(changed).sort(), [...ui.COLOUR_DERIVED[slot]].sort(), mode + ' ' + slot);
    for (const name of all) if (!ui.COLOUR_DERIVED[slot].includes(name)) assert.equal(changed[name], undefined, mode + ' ' + slot + ' changed ' + name);
  }
  assert.deepEqual(Object.values(ui.COLOUR_DERIVED).flat().sort(), ['--accent', '--alert', '--bad', '--detail', '--good', '--hover', '--muted', '--page', '--panel', '--strong', '--text', '--warn']);
});
test('colours export as small JSON and import back, with a default for each missing or bad slot', () => {
  const dark = {...colourDefaults.dark, accent: '#00FF00'}, text = ui.exportColours(dark, {}, colourDefaults);
  assert.ok(text.length < 1024);
  const back = ui.importColours(text, colourDefaults);
  assert.deepEqual(back.dark, {...colourDefaults.dark, accent: '#00ff00'}); assert.deepEqual(back.light, colourDefaults.light); assert.deepEqual(back.fellBack, []);
  const partial = ui.importColours(JSON.stringify({open_net_colours: 1, dark: {background: '#000000', text: 'url(x)'}}), colourDefaults);
  assert.equal(partial.dark.background, '#000000'); assert.equal(partial.dark.text, colourDefaults.dark.text);
  assert.deepEqual(partial.fellBack, ['dark surface', 'dark text', 'dark muted', 'dark accent', 'dark good', 'dark warn', 'dark bad', 'all of light']);
  for (const bad of ['', 'not json', '[]', '{}', JSON.stringify({open_net_colours: 2}), 'x'.repeat(5000)]) assert.throws(() => ui.importColours(bad, colourDefaults), /exported colours/);
});
test('the colours route is a fixed local POST', async () => {
  const calls = [], api = ui.makeAPI(token, async (url, options) => {calls.push([url, options]); return json({settings: {mode: 'play'}});});
  await api.post('/api/colours', {dark: {}, light: {}});
  assert.equal(calls[0][0], '/api/colours'); assert.equal(calls[0][1].method, 'POST');
  for (const other of ['/api/colours/', '/api/colours/import', '/api/colors']) await assert.rejects(api.post(other, {}), /Unsupported/);
});

test('Play sends the saved game by name with what the page shows, and checks what it can pass to a game', () => {
  const game = {name: 'Racer', program: '/games/racer', args: ['--fullscreen', 'a b'], launch_key: 'k1', title_id: 'NPWR00860_00', server: 'play.example.org:36100'};
  assert.deepEqual(ui.playBody(game, {server: 'play.example.org:36100', title: 'NPWR00860_00', room: ''}, false),
    {name: 'Racer', program: '/games/racer', launch_key: 'k1', server: 'play.example.org:36100', title: 'NPWR00860_00', room: '', link: false, confirm: ''});
  assert.deepEqual(ui.playBody(game, {server: 'f.example:1', title: 'NPWR00860_00', room: '42'}, true, '7-8'),
    {name: 'Racer', program: '/games/racer', launch_key: 'k1', server: 'f.example:1', title: 'NPWR00860_00', room: '42', link: true, confirm: '7-8'});
  assert.equal(ui.playStarts(game, {server: 'f.example:1', title: 'NPWR00860_00', room: '42'}),
    'Play starts /games/racer with the arguments [--fullscreen] [a b] and gives it PSNR_SERVER=f.example:1, PSNR_TITLE=NPWR00860_00, PSNR_ROOM=42.');
  assert.equal(ui.playStarts({program: '/g'}, {server: 'h:1', title: '', room: ''}), 'Play starts /g and gives it PSNR_SERVER=h:1.');
  for (const ok of ['1', '42', '4294967295', '4294967296', '3988510895265004', '9007199254740991']) assert.ok(ui.playRoom(ok), ok);
  for (const bad of ['0', '042', '9007199254740992', '9999999999999999', '18446744073709551615', '-1', '+1', ' 1', '1 ', '', undefined]) assert.equal(ui.playRoom(bad), false, String(bad));
  assert.ok(ui.playTitle('NPWR00860_00'));
  for (const bad of ['SYNTH', 'npwr00860_00', 'NPWR00860_000', '']) assert.equal(ui.playTitle(bad), false, bad);
  const fields = {server: 'f.example:1', title: 'NPWR00860_00', room: '42'};
  assert.deepEqual(ui.joinPlayGames(fields, [game, {...game, name: 'NoProgram', program: ''}, {...game, name: 'Other', title_id: 'NPWR11111_00'}, {...game, name: 'Second'}]).map(g => g.name), ['Racer', 'Second']);
  assert.match(ui.joinPlayProblem(fields, null), /only once you saved it/);
  assert.equal(ui.joinPlayProblem(fields, {name: 'Friend'}), '');
  assert.match(ui.joinPlayProblem({...fields, room: '9007199254740992'}, {name: 'Friend'}), /too large/);
  assert.equal(ui.joinPlayProblem({...fields, room: '4294967296'}, {name: 'Friend'}), '');
  assert.match(ui.joinPlayProblem({...fields, title: 'SYNTH'}, {name: 'Friend'}), /not in the form/);
});
test('the join panel chooses the game last started for the title, keeps a choice already made, and falls back to the first', () => {
  const choices = [{name: 'Racer'}, {name: 'Second'}], title = 'NPWR00860_00';
  assert.equal(ui.joinPlayChoice(choices, '', {[title]: 'Second'}, title), 'Second');
  assert.equal(ui.joinPlayChoice(choices, 'Racer', {[title]: 'Second'}, title), 'Racer', 'a choice made in the panel stays');
  assert.equal(ui.joinPlayChoice(choices, 'Gone', {[title]: 'Second'}, title), 'Second');
  assert.equal(ui.joinPlayChoice(choices, '', {[title]: 'Removed'}, title), 'Racer', 'a stale record falls back to the first');
  assert.equal(ui.joinPlayChoice(choices, '', {NPWR11111_00: 'Second'}, title), 'Racer', 'another title\'s record does not count');
  for (const none of [undefined, null, {}, 'x']) assert.equal(ui.joinPlayChoice(choices, '', none, title), 'Racer');
  assert.equal(ui.joinPlayChoice([{name: 'A'}, {name: 'toString'}], '', {}, 'toString'), 'A', 'only own keys count');
});
test('the game form keeps arguments exactly as typed, drops empty boxes, and never sends a confirmation', () => {
  const body = ui.gameFormBody({name: ' G ', server: 'h:1', statusURL: '', player: '', title: 'npwr00860_00 ', program: ' /games/g ', args: [' spaced ', '', '$(x)']}, 'Old');
  assert.deepEqual(body, {name: 'G', server: 'h:1', status_url: '', player_name: '', title_id: 'npwr00860_00', program: '/games/g', args: [' spaced ', '$(x)'], allow_shared: false, replace: 'Old'});
  assert.equal('replace' in ui.gameFormBody({name: 'G', server: 'h:1', player: '', title: '', program: '', args: []}, null), false);
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.doesNotMatch(js, /program_confirmed/);
});
test('the game form sends the option to allow a program others can change, only when its box is ticked', () => {
  const base = {name: 'G', server: 'h:1', player: '', title: '', program: '/mnt/games/g', args: []};
  assert.equal(ui.gameFormBody({...base, allowShared: true}, null).allow_shared, true);
  assert.equal(ui.gameFormBody({...base, allowShared: false}, null).allow_shared, false);
  assert.equal(ui.gameFormBody({...base, allowShared: 'on'}, null).allow_shared, false, 'only a real tick counts');
  assert.equal(ui.gameFormBody(base, null).allow_shared, false);
  const root = path.join(__dirname, '../app/internal/webui/assets'), html = fs.readFileSync(path.join(root, 'index.html'), 'utf8'), js = fs.readFileSync(path.join(root, 'app.js'), 'utf8');
  const go = fs.readFileSync(path.join(__dirname, '../app/internal/games/games.go'), 'utf8');
  // The box sits in the Games form, with the same words as the app's refusals and the page's warning.
  const form = html.slice(html.indexOf('<form id="games-form">'), html.indexOf('</form>', html.indexOf('<form id="games-form">')));
  assert.match(form, /<label class="checkbox"><input id="game-allow-shared" type="checkbox"[^>]*>Allow this program even though other users can change it or its folders<\/label>/);
  assert.match(form, /NTFS or exFAT/); assert.match(form, /group-writable home/); assert.match(form, /\/Applications/);
  assert.equal(ui.ALLOW_SHARED_OPTION, 'Allow this program even though other users can change it or its folders');
  assert.ok(go.includes('const AllowSharedOption = "' + ui.ALLOW_SHARED_OPTION + '"'), 'the app names the option in the same words');
  assert.match(js, /allowShared: \$\('game-allow-shared'\)\.checked\}, editingGame\)/);
  assert.match(js, /\$\('game-allow-shared'\)\.checked = e\.allow_shared === true;/);
  // Only the Games form sends it: no other request body names the field.
  assert.equal(js.split('allow_shared:').length - 1, 1);
});
test('the join panel Play waits about a second after a link is shown, and its click handler checks the wait too', () => {
  assert.equal(ui.joinPlayWait(1000, 1000), 1000);
  assert.equal(ui.joinPlayWait(1000, 1500), 500);
  assert.equal(ui.joinPlayWait(1000, 2000), 0);
  assert.equal(ui.joinPlayWait(1000, 5000), 0);
  assert.equal(ui.joinPlayWait(5000, 1000), 1000, 'a clock that went back still waits at most a second');
  const root = path.join(__dirname, '../app/internal/webui/assets'), html = fs.readFileSync(path.join(root, 'index.html'), 'utf8'), js = fs.readFileSync(path.join(root, 'app.js'), 'utf8');
  assert.match(html, /<button class="primary" type="button" id="play-join-play">Play<\/button>/);
  const handler = js.slice(js.indexOf("$('play-join-play').addEventListener"), js.indexOf("$('play-join-play').addEventListener") + 300);
  assert.match(handler, /if \(joinPlayWait\(joinAt, Date\.now\(\)\) > 0\) return null;/);
  assert.match(js, /button\.disabled = wait > 0;/);
});
test('the Play confirmation shows the full program path and every argument on its own line, as entered', () => {
  const text = ui.playConfirmText('Racer', '/games/racer', ['--fullscreen', 'a b', '$(id)', ' spaced ']);
  assert.match(text, /^Play starts \/games\/racer for Racer with these arguments, one per line, as entered:\n--fullscreen\na b\n\$\(id\)\n spaced \n\n/);
  assert.match(text, /asks again if the program path, the arguments or the option to allow a program others can change are changed, or if the file at that path is replaced or written to/);
  assert.match(text, /no protection against someone who holds this app's session token/);
  assert.match(ui.playConfirmText('Racer', '/games/racer', []), /^Play starts \/games\/racer for Racer with no arguments\./);
  assert.match(ui.playConfirmText('Racer', '/games/racer', undefined), /with no arguments\./);
  assert.doesNotMatch(ui.playConfirmText('R‮acer', '/g\u0007', ['a‮b']), /[\u0007‮]/);
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.match(js, /confirm\('Start this program\?', playConfirmText\(e\.name, next\.program, next\.args, next\.allow_shared === true\), 'Start it'\)/);
  assert.doesNotMatch(text, /other users/i);
});
test('the Play confirmation says other users could change the program when the game allows that', () => {
  // The warning comes before the arguments, and the dialog does not promise to notice a replaced file.
  const text = ui.playConfirmText('Racer', '/mnt/shared/racer', ['a b', ' x'], true);
  assert.match(text, /^Play starts \/mnt\/shared\/racer for Racer\.\n\nOther users of this computer may be able to change this program or a folder it is in, and so what it runs: this game allows that \(Allow this program even though other users can change it or its folders\)\.\n\nIts arguments, one per line, as entered:\na b\n x\n\nThe app asks again if the program path, the arguments or that option change\./);
  assert.match(text, /cannot promise to notice a replaced file: another user could swap it just before it starts/);
  assert.doesNotMatch(text, /replaced or written to/);
  assert.match(ui.playConfirmText('Racer', '/mnt/shared/racer', [], true), /\n\nIt has no arguments\.\n\n/);
  assert.doesNotMatch(ui.playConfirmText('Racer', '/mnt/shared/racer', [], false), /Other users/);
  // The games table says the same, in the same hedged words.
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.match(js, /e\.allow_shared \? ' \(other users may be able to change it\)'/);
});
test('the confirm dialog keeps spaces as entered, and no dialog text starts a line with spaces from code indentation', () => {
  const root = path.join(__dirname, '../app/internal/webui/assets'), css = fs.readFileSync(path.join(root, 'app.css'), 'utf8'), js = fs.readFileSync(path.join(root, 'app.js'), 'utf8'), html = fs.readFileSync(path.join(root, 'index.html'), 'utf8');
  assert.match(css, /#confirm-description\{white-space:pre-wrap;/);
  assert.doesNotMatch(css, /#confirm-description\{[^}]*pre-line/);
  assert.match(html, /<p id="confirm-description"><\/p>/, 'the dialog text is set only from script');
  // Every description is built from quoted strings, never a template literal that could carry indentation.
  for (const m of js.matchAll(/await confirm\(/g)) assert.doesNotMatch(js.slice(m.index, js.indexOf(')', m.index + 15) + 1), /`/);
  for (const t of [ui.playConfirmText('A', '/g', ['x'], true), ui.playConfirmText('A', '/g', [], false)]) assert.doesNotMatch(t, /^[ \t]|\n[ \t]/);
});

// Record the real API client's fetches, including unexpected state reads.
// Return a fresh JSON snapshot after each simulated local save.
function libraryHarness(first = false, width = 1200) {
  const h = sidebarHarness('play', width), {state, app, calls, $} = h;
  const pair = {server: 'east.example.org:1', status_url: 'https://east.example.org/status'};
  if (first) {
    state.settings = {mode: '', setup_done: false, wizard_seen: false};
    state.games.entries = []; state.servers.entries = [];
  } else {
    Object.assign(state.servers.entries[0], pair);
    Object.assign(state.games.entries[0], pair, {title_id: 'TEST00001_00'});
    Object.assign(state.games.entries[1], {server: pair.server});
  }
  state.servers.max = 64;
  state.host.available = true;
  const client = ui.makeAPI(token, async (url, options) => {
    const body = JSON.parse(options.body || '{}');
    if (url === '/api/recent') { h.recents.push(body); return json({}); }
    calls.push([url, body]);
    if (url === h.refuse) return json({error: 'Refused by the app'}, 400);
    const {replace, ...fields} = body;
    if (url === '/api/settings') {
      const {stop_host, ...settings} = body;
      state.settings = settings;
    }
    if (url === '/api/servers/add') {
      const list = state.servers.entries;
      const index = replace ? list.findIndex(s => s.server === replace.server && s.status_url === replace.status_url) : list.length;
      list[index] = {...fields, server: fields.server.toLowerCase(), check: {status: 'unchecked'}};
    }
    if (url === '/api/servers/remove') state.servers.entries = state.servers.entries.filter(e => e.server !== body.server);
    if (url === '/api/games/add') {
      const list = state.games.entries;
      list[replace ? list.findIndex(g => g.name === replace) : list.length] = {...fields, server_name: 'East'};
    }
    if (url === '/api/doctor') return json({report: 'Example report'});
    if (url === '/api/play/preview') return json({status: 'reachable', source: 'status_page', rooms: [], boards: []});
    if (url === '/api/servers/export') return json({version: 1, servers: []});
    if (url === '/api/servers/preview') return json({add: 1, total: 1, skip: 0});
    if (url === '/api/host/start') state.host = {running: true, address: state.settings.host_address, started_at: 1};
    if (url === '/api/host/invite') return json({bind: state.host.address, addresses: [{address: state.host.address, kind: 'private'}]});
    if (url === '/api/lan/find') state.lan = [{address: '192.0.2.8:5', name: 'Test'}];
    return json(state);
  });
  Object.assign(app.api, client);
  app.render(state);
  app.firstRun();
  const click = async id => { $(id).click(); await settled(); };
  return {...h, pair, click, setRefusal: url => { h.refuse = url; }};
}

test('server page checks the exact pair, runs its doctor and clears only that history', async () => {
  const {$, servers, pair, state, app, calls, click, document} = libraryHarness(false, 719);
  const e = state.servers.entries[0];
  e.history = {checks: 2, reachable: 1, last: [[1, 15], [0, 0]]};
  Object.assign(e.check, {rooms: 7, round_trip_ms: 18, notice: {text: 'News'}});
  app.render(state);
  $('sidebar-toggle').click(); servers()[0].fire('keydown', 'Enter');
  assert.equal(document.activeElement, $('server-heading'));
  assert.equal($('sidebar-toggle').textContent, '‹ Servers');
  assert.equal($('server-details').open, false);
  assert.equal($('page-server').querySelector('button'), $('server-check'));
  assert.equal($('server-ping').textContent, '18 ms · Fast');
  assert.equal($('server-room-count').textContent, '7');
  assert.match($('server-notice').textContent, /News/);
  assert.equal($('server-history').querySelector('.spark').textContent, '▂✕');
  assert.deepEqual(calls, []);
  await click('server-check');
  $('server-details').open = true;
  assert.ok($('server-details').contains($('doctor-panel')));
  $('server-title-id').value = 'TEST';
  $('server-board-id').value = '42'; $('server-boards').checked = true;
  await click('doctor-run');
  assert.equal($('doctor-report').value, 'Example report');
  $('server-filters').fire('submit'); await settled();
  await click('server-clear');
  assert.deepEqual(calls, [
    ['/api/servers/check', pair], ['/api/doctor', {...pair, title: 'TEST'}],
    ['/api/servers/check', {...pair, title: 'TEST', board: 42, boards: true}], ['/api/servers/clear-history', pair]
  ]);
  assert.ok(!$('page-server').contains($('target-use')));
  assert.ok($('page-settings').contains($('target-use').closest('details')));
  $('sidebar-toggle').click(); assert.equal(document.activeElement, servers()[0]);
  servers()[1].click(); assert.equal($('doctor-report').value, '');
  assert.equal($('server-title-id').value, '');
  $('sidebar-toggle').click(); document.querySelector('[data-page="settings"]').click();
  $('target-choice').value = $('target-choice').children[1].value;
  await click('target-use');
  assert.deepEqual(calls.at(-1), ['/api/servers/use', pair]);
});

test('a filtered server check wins a timestamp tie and a later room feed leaves scores intact', async () => {
  const {$, app, state, servers, calls, pair, click} = libraryHarness();
  const check = state.servers.entries[0].check;
  const room = {id: '7', title: 'RACE', current: 1, max: 4};
  const feed = {...pair, status: 'reachable', checked_at: 100, rooms: [room]};
  state.partners = [feed];
  servers()[0].click();
  $('server-title-id').value = 'COOP';
  Object.assign(check, {checked_at: 100, query_title: 'COOP', rooms: 0,
    boards: [{id: 6, title: 'COOP', leader: 'One', entries: 1, best: '3'}]});
  await click('server-check');
  assert.deepEqual(calls, [['/api/servers/check', {...pair, title: 'COOP', board: 0, boards: false}]]);
  assert.equal($('server-rooms').children.length, 0);
  feed.checked_at++;
  app.render(state);
  assert.match($('server-rooms').firstChild.textContent, /^Room 7 · RACE/);
  assert.match($('server-boards-list').firstChild.textContent, /^COOP · Board 6 .*One/);
});

test('server addresses copy independently and loopback is this computer on every picker', async () => {
  const {$, app, servers, state, calls, copies, pair, click} = libraryHarness();
  servers()[0].click();
  await click('server-copy'); await click('server-url-copy');
  assert.deepEqual(copies, [pair.server, pair.status_url]);
  assert.deepEqual(calls, []);
  const anyV4 = Array(4).fill(0).join('.'), anyV6 = ':'.repeat(2);
  for (const address of [ui.clientAddress(anyV4 + ':1'), ui.clientAddress('[' + anyV6 + ']:1'), 'localhost:1', '192.0.2.1:1']) {
    Object.assign(state.servers.entries[1], {server: address, local: true});
    app.render(state); servers()[1].click();
    const label = address.startsWith('192.') ? 'local network address' : 'this computer';
    assert.equal($('server-local').textContent, label);
    assert.equal($('server-status-box').hidden, true);
    for (const id of ['play-saved-select', 'game-server']) assert.ok($(id).children[2].textContent.endsWith(label));
  }
});

test('server rooms and leaderboards keep the display rule, filters, Members focus and game links', () => {
  const {$, app, state, servers, document, calls, pair} = libraryHarness();
  const room = {id: '7', title: 'TEST', current: 2, max: 4, members: ['A,', 'B✓'], tags: ['abcd'], signed_in: [false, true]};
  const check = state.servers.entries[0].check;
  Object.assign(check, {room_list: [room, {...room, id: '87', current: 4}], rooms: 2, boards: [{id: 3, title: 'TEST', leader: 'Me✓', entries: 1, best: '7'}]});
  state.partners = [{...pair, status_url: '', status: 'reachable', checked_at: 2000, rooms: []}];
  app.render(state); servers()[0].click();
  const rows = $('server-rooms');
  assert.equal(rows.children.length, 2);
  assert.match($('server-boards-list').firstChild.textContent, /Board 3 .*Me\?/);
  assert.equal(rows.querySelector('details').open, false);
  assert.equal(rows.querySelector('.member-tag').textContent, ' ·abcd');
  assert.equal(rows.querySelector('.member-mark').textContent, ' ✓');
  $('server-room-free').checked = true; $('server-room-free').fire('input');
  assert.equal(rows.children.length, 1);
  $('server-room-text').value = '87'; $('server-room-text').fire('input'); assert.equal(rows.children.length, 0);
  $('server-room-text').value = 'test'; $('server-room-text').fire('input');
  rows.querySelector('details').open = true; rows.querySelector('summary').focus();
  state.partners.push({...pair, status: 'out_of_date', checked_at: 3000, rooms: [{...room, max: 6}]});
  app.render(state);
  assert.match(rows.firstChild.textContent, /2 of 6/);
  assert.match($('server-rooms-note').textContent, /Out of date/);
  assert.ok(rows.querySelector('details').open); assert.equal(document.activeElement, rows.querySelector('summary'));
  assert.deepEqual(rows.querySelectorAll('.member-name').map(n => n.textContent), ['A?', 'B?']);
  assert.deepEqual($('server-games').children.map(b => b.textContent), ['Amber']);
  $('server-games').firstChild.click();
  assert.equal(document.activeElement, $('game-heading')); assert.equal($('game-heading-name').textContent, 'Amber');
  assert.deepEqual(calls, []);
});

test('server and game Details use the same three last check phrases as the game heading', () => {
  const {$, app, state, games, servers} = libraryHarness();
  for (const [status, words] of [['reachable', '✓ Server answers'], ['unavailable', '✕ No answer at the last check'], ['unchecked', '– Not checked yet']]) {
    state.servers.entries[0].check = {status};
    app.render(state); games()[0].click();
    assert.equal($('game-status').textContent, words);
    assert.ok($('game-check-detail').textContent.startsWith(words));
    servers()[0].click(); assert.equal($('server-result').textContent, words);
    if (status === 'unavailable') assert.match($('server-hints').textContent, /may/);
  }
});

test('the server page keeps its main facts on top and Protocol filters and the doctor inside a closed Details', async () => {
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  const page = html.slice(html.indexOf('<section id="page-server"'), html.indexOf('<section id="page-game"'));
  const details = page.indexOf('<details id="server-details">'), end = page.indexOf('</details>', details);
  assert.ok(details > 0 && end > details);
  for (const id of ['server-check', 'server-result', 'server-endpoint', 'server-copy', 'server-url', 'server-url-copy', 'server-ping', 'server-room-count', 'server-history', 'server-watch', 'server-rooms', 'server-games']) {
    const at = page.indexOf('id="' + id + '"');
    assert.ok(at > 0 && at < details, id + ' is above Details');
  }
  for (const id of ['server-edit', 'server-remove', 'server-filters', 'server-title-id', 'server-board-id', 'server-boards', 'server-doctor']) {
    const at = page.indexOf('id="' + id + '"');
    assert.ok(at > details && at < end, id + ' is inside Details');
  }
  assert.match(page, /<summary>Details <span class="summary-note">Edit, troubleshoot or remove this server<\/span><\/summary>/);
  const {$, servers, pair, calls, click} = libraryHarness();
  servers()[0].click();
  assert.equal($('server-details').open, false);
  assert.ok($('server-details').contains($('server-filters')) && $('server-details').contains($('doctor-panel')));
  assert.ok($('server-doctor').contains($('doctor-panel')));
  assert.deepEqual(calls, [], 'opening the page runs no check and no doctor');
  await click('server-check');
  assert.deepEqual(calls, [['/api/servers/check', pair]], 'Check server works with Details closed');
  assert.equal($('server-details').open, false);
});

test('server watch and edit use the original pair, Remove asks and restores sidebar focus', async () => {
  const {$, servers, click, calls, pair, document, setRefusal} = libraryHarness();
  servers()[0].click();
  const box = $('server-watch');
  assert.ok(box.checked);
  setRefusal('/api/servers/add'); box.checked = false; box.fire('change'); await settled();
  assert.ok(box.checked);
  setRefusal(''); box.checked = false; box.fire('change'); await settled();
  assert.deepEqual(calls[1], ['/api/servers/add', {name: 'East', ...pair, partner: false, replace: pair}]);
  $('server-details').open = true; await click('server-edit');
  assert.ok($('server-details').contains($('servers-form')));
  assert.equal(document.activeElement, $('server-name'));
  $('server-name').value = 'West side'; $('servers-form').fire('submit'); await settled();
  assert.deepEqual(calls[2], ['/api/servers/add', {name: 'West side', ...pair, partner: false, replace: pair}]);
  assert.equal($('server-heading').textContent, 'West side');
  $('server-details').open = true; await click('server-remove');
  assert.equal(calls.length, 3); assert.ok($('confirm-dialog').open);
  await click('confirm-accept');
  assert.deepEqual(calls[3], ['/api/servers/remove', pair]);
  assert.equal(document.activeElement, servers()[0]);
  assert.equal($('page-servers').hidden, false);
});

test('Servers heading offers count, Check all, export, import preview and confirmed Clear history', async () => {
  const {page, $, state, calls, click, app} = libraryHarness();
  state.servers.entries[0].history = {checks: 1}; app.render(state);
  page('servers').click();
  assert.ok($('page-servers').contains($('servers-actions')));
  assert.equal($('servers-total').textContent, '3 of 64');
  await click('servers-check-all'); assert.deepEqual(calls, []); await click('confirm-accept');
  await click('servers-export');
  $('servers-import-file').files = [{size: 2, text: async () => '{}'}]; $('servers-import-file').fire('change'); await settled();
  assert.equal(calls.length, 3); await click('confirm-accept');
  await click('servers-history-clear'); assert.equal($('servers-history-confirm').hidden, false);
  assert.equal(calls.length, 4); await click('servers-history-go');
  assert.deepEqual(calls, [['/api/servers/check-all', {}], ['/api/servers/export', {}],
    ['/api/servers/preview', {file: '{}'}], ['/api/servers/import', {file: '{}'}], ['/api/servers/clear-history', {all: true}]]);
  page('play').click(); assert.ok($('servers-panel').contains($('servers-actions')));
});

test('Add server asks before LAN discovery, fills this form and saves only on Add', async () => {
  const {page, $, app, state, click, calls} = libraryHarness();
  state.servers.entries = []; app.render(state); page('servers').click();
  assert.equal($('servers-empty').hidden, false);
  await click('servers-find'); assert.equal($('lan-confirm').hidden, false);
  assert.ok($('page-addserver').contains($('lan-panel')));
  assert.deepEqual(calls, []); await click('lan-cancel');
  $('server-address').value = 'test.example.org:33'; $('server-status-url').value = 'https://test.example.org';
  await click('lan-find'); assert.deepEqual(calls, []);
  await click('lan-go'); $('lan-list').querySelector('button').click();
  assert.deepEqual(calls, [['/api/lan/find', {port: 33}]]);
  assert.equal($('server-address').value, '192.0.2.8:5'); assert.equal($('server-status-url').value, '');
  $('server-name').value = ' LAN '; $('servers-form').fire('submit'); await settled();
  assert.deepEqual(calls[1], ['/api/servers/add', {name: 'LAN', server: '192.0.2.8:5', status_url: '', partner: false}]);
  assert.equal(calls.length, 2); assert.equal($('page-server').hidden, false);
});

test('Check without saving sends only the typed pair and leaves settings and saved rows alone', async () => {
  const {$, click, calls, state} = libraryHarness();
  const before = JSON.stringify(state);
  await click('add-server');
  $('server-address').value = ' try.example.org:5 '; $('server-status-url').value = 'https://try.example.org';
  $('server-watch-rooms').checked = true;
  await click('server-preview');
  assert.deepEqual(calls, [['/api/play/preview', {server: 'try.example.org:5', status_url: 'https://try.example.org'}]]);
  assert.match($('preview-status').textContent, /Server answers/);
  assert.equal(JSON.stringify(state), before);
  $('server-address').fire('input'); assert.equal($('preview-result').hidden, true);
});

test('join and add links open the matching game and filled Add page without requests', () => {
  const {app, document, $, calls, pair} = libraryHarness();
  app.applyJoinOffer({server: pair.server, title: 'TEST00001_00', room: '8'});
  assert.ok($('page-game').contains($('play-join')) && !$('page-game').hidden);
  assert.equal($('game-heading-name').textContent, 'Amber');
  assert.equal(document.activeElement, $('play-join-title'));
  assert.match($('play-join-note').textContent, /No server or setting was saved/);
  assert.ok($('play-join-play').disabled && $('game-play').hidden);
  $('play-join-dismiss').click(); assert.ok(!$('game-play').hidden); assert.equal(document.activeElement, $('game-heading'));
  app.applyAddOffer({server: 'new.example.org:1', name: 'Guest'});
  assert.ok(!$('page-addserver').hidden && $('page-addserver').contains($('servers-link-note')));
  assert.equal($('server-name').value, 'Guest'); assert.equal($('server-address').value, 'new.example.org:1');
  assert.match($('servers-link-note').textContent, /Nothing was saved/);
  assert.deepEqual(calls, []);
});

function wizardAt(h, step, title) {
  assert.equal(h.$('wizard').open, true);
  assert.equal(h.$('wizard-title').textContent, step + ' of 4 · ' + title);
  assert.equal(h.document.activeElement, h.$('wizard-title'));
  assert.equal(h.$('wizard-skip').hidden, false);
}
const wizardServer = {name: 'East', server: 'East.example.org:1', status_url: '', partner: false};
const wizardEntry = {name: 'Amber', server: 'east.example.org:1', status_url: '', player_name: '', title_id: '', program: '/example/demo', args: [], allow_shared: false};
async function reachWizard(h, step) {
  const {click, $} = h;
  if (step < 2) return;
  await click('wizard-next');
  if (step < 3) return;
  $('wizard-address').value = wizardServer.server; $('wizard-server-name').value = wizardServer.name;
  await click('wizard-next');
  if (step < 4) return;
  $('wizard-game-name').value = wizardEntry.name; $('wizard-program').value = wizardEntry.program;
  await click('wizard-next');
}

test('wizard appears once on a fresh launch, respects setup_done and reopens from Settings and glossary', async () => {
  const {state, app, $, click, calls, page} = libraryHarness();
  for (const settings of [{mode: '', setup_done: true}, {mode: 'play', setup_done: false}, {mode: '', wizard_seen: true}]) {
    state.settings = settings; app.render(state); app.firstRun();
    assert.ok(!$('wizard').open);
  }
  state.settings = {mode: 'play', setup_done: true, wizard_seen: true}; app.render(state);
  page('settings').click(); await click('settings-wizard');
  assert.ok($('wizard').open); assert.deepEqual(calls, []);
  await click('wizard-skip'); app.firstRun();
  assert.ok(!$('wizard').open); assert.equal($('setup').hidden, false);
  assert.ok(app.draftSettings().wizard_seen);
  await click('words-wizard'); assert.ok($('wizard').open);
  const src = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.match(src, /await readState\(true\);[^\n]*else if \(!note\) firstRun\(\)/);
});

test('wizard Skip on each screen marks seen, leaves setup unfinished and focuses Getting started', async () => {
  for (const step of [1, 2, 3, 4]) {
    const h = libraryHarness(true), {$, state, calls, app, document} = h;
    await reachWizard(h, step);
    assert.ok($('wizard-title').textContent.startsWith(step + ' of 4'));
    calls.length = 0;
    await h.click('wizard-skip');
    assert.equal(calls.length, 1);
    assert.deepEqual(calls[0], ['/api/settings', {mode: 'play', setup_done: false, wizard_seen: true, stop_host: false}]);
    assert.ok(!$('wizard').open && !$('setup').hidden);
    assert.equal(document.activeElement, $('setup-title'));
    app.render(state); app.firstRun(); assert.ok(!$('wizard').open);
  }
});

test('wizard Escape asks first, cancellation stays, invalid Enter stays and server errors keep drafts', async () => {
  const h = libraryHarness(true), {$, click, calls, setRefusal} = h;
  $('wizard-title').fire('keydown', 'Escape');
  assert.equal($('confirm-dialog').open, true); assert.deepEqual(calls, []);
  $('confirm-dialog').querySelector('[value="cancel"]').click(); await settled();
  wizardAt(h, 1, 'What do you want to do?');
  $('wizard-title').fire('keydown', 'Enter'); await settled();
  wizardAt(h, 2, 'Add the server you play on');
  $('wizard-address').fire('keydown', 'Enter'); await settled();
  assert.equal(calls.length, 1); assert.match($('wizard-error').textContent, /server name/i);
  $('wizard-server-name').value = 'Demo'; $('wizard-address').value = 'bad';
  $('wizard-address').fire('keydown', 'Enter'); await settled();
  assert.equal(calls.length, 1); assert.match($('wizard-error').textContent, /port/);
  $('wizard-address').value = wizardServer.server;
  setRefusal('/api/servers/add'); await click('wizard-next');
  assert.equal($('wizard-error').textContent, 'Refused by the app'); assert.equal($('wizard-address').value, wizardServer.server);
  assert.equal($('wizard-server').hidden, false);
  $('wizard-address').fire('keydown', 'Escape'); await click('confirm-accept');
  assert.equal($('setup').hidden, false);
  assert.deepEqual(calls.map(c => c[0]), ['/api/settings', '/api/servers/add', '/api/settings']);
});

test('wizard Play and Both save just settings, server and game, finish on Play and never start or check', async () => {
  for (const mode of ['play', 'both']) {
    const h = libraryHarness(true), {$, calls, click, document, app} = h;
    wizardAt(h, 1, 'What do you want to do?'); assert.deepEqual(calls, []);
    $('wizard-mode').value = mode;
    await reachWizard(h, 4);
    wizardAt(h, 4, 'Ready');
    assert.ok($('wizard-summary').textContent.includes('Amber'));
    await click('wizard-next');
    assert.deepEqual(calls, [
      ['/api/settings', {mode, setup_done: false, wizard_seen: true, stop_host: false}],
      ['/api/servers/add', wizardServer], ['/api/games/add', wizardEntry],
      ['/api/settings', {mode, setup_done: true, wizard_seen: true, stop_host: false}]
    ]);
    assert.ok(!$('wizard').open && !$('page-game').hidden);
    assert.equal(document.activeElement, $('game-play')); assert.equal($('game-heading-name').textContent, 'Amber');
    assert.equal(app.draftSettings().setup_done, true);
    assert.equal($('game-play').disabled, false);
  }
});

test('wizard Back keeps typed values, reuses saved rows and retries only the refused game', async () => {
  const h = libraryHarness(true), {$, click, calls, setRefusal} = h;
  await reachWizard(h, 3); wizardAt(h, 3, 'Add your game');
  $('wizard-game-name').value = 'First'; $('wizard-program').value = '/example/first';
  await click('wizard-back');
  assert.equal($('wizard-address').value, wizardServer.server); assert.equal($('wizard-server-name').value, 'East');
  await click('wizard-next');
  assert.equal($('wizard-game-name').value, 'First'); assert.equal($('wizard-program').value, '/example/first');
  assert.equal(calls.length, 2);
  setRefusal('/api/games/add'); await click('wizard-next');
  assert.equal($('wizard-game').hidden, false); assert.match($('wizard-error').textContent, /Refused/);
  setRefusal(''); await click('wizard-next'); await click('wizard-back');
  $('wizard-game-name').value = 'Second'; await click('wizard-next');
  assert.deepEqual(calls.map(c => c[0]), ['/api/settings', '/api/servers/add', '/api/games/add', '/api/games/add', '/api/games/add']);
  assert.equal(calls[4][1].replace, 'First');
  wizardAt(h, 4, 'Ready');
});

test('wizard network search still waits for Send and Use fills only the wizard address', async () => {
  const h = libraryHarness(true), {$, click, calls} = h;
  await reachWizard(h, 2); calls.length = 0;
  assert.ok($('wizard-server').contains($('lan-panel')));
  $('wizard-address').value = 'example.org:12'; $('wizard-url').value = 'https://example.org';
  await click('lan-find'); assert.equal($('lan-confirm').hidden, false);
  assert.deepEqual(calls, []); await click('lan-go');
  $('lan-list').querySelector('button').click();
  assert.equal($('wizard-address').value, '192.0.2.8:5'); assert.equal($('wizard-url').value, '');
  assert.equal($('play-server').value, ''); assert.equal($('server-address').value, '');
  assert.deepEqual(calls, [['/api/lan/find', {port: 12}]]);
});

test('wizard Check it tries only the typed pair and saves nothing; Next never checks', async () => {
  const h = libraryHarness(true), {$, click, calls} = h;
  await reachWizard(h, 2); calls.length = 0;
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  assert.match(html.slice(html.indexOf('id="wizard-server"'), html.indexOf('id="wizard-game"')), /friend or community gives you this address\. For public servers, see Servers you can try/);
  await click('wizard-check');
  assert.deepEqual(calls, []); assert.match($('wizard-error').textContent, /port/);
  $('wizard-address').value = ' example.org:12 '; $('wizard-url').value = 'https://example.org/status';
  await click('wizard-check');
  assert.deepEqual(calls, [['/api/play/preview', {server: 'example.org:12', status_url: 'https://example.org/status'}]]);
  assert.match($('wizard-check-result').textContent, /^example\.org:12 · ✓ Server answers/);
  wizardAt(h, 2, 'Add the server you play on');
  $('wizard-address').value = 'example.org:13'; $('wizard-address').fire('input');
  assert.equal($('wizard-check-result').textContent, '');
  $('wizard-server-name').value = 'East'; calls.length = 0;
  await click('wizard-next');
  assert.deepEqual(calls.map(c => c[0]), ['/api/servers/add']);
});

test('wizard screen 3 offers the new server or another saved one, and a re-run may skip adding a server', async () => {
  const h = libraryHarness(), {$, click, calls, state, page} = h;
  state.settings = {mode: 'play', setup_done: true, wizard_seen: true}; h.app.render(state);
  page('settings').click(); await click('settings-wizard'); await click('wizard-next');
  wizardAt(h, 2, 'Add the server you play on');
  assert.equal($('wizard-saved-note').hidden, false);
  calls.length = 0; await click('wizard-next');
  wizardAt(h, 3, 'Add your game'); assert.deepEqual(calls, []);
  const second = state.servers.entries[1];
  $('wizard-game-server').value = JSON.stringify({server: second.server, status_url: second.status_url || ''});
  $('wizard-game-name').value = 'Other'; $('wizard-program').value = '/example/other';
  await click('wizard-next');
  assert.deepEqual(calls.map(c => c[0]), ['/api/games/add']);
  assert.equal(calls[0][1].server, second.server);
  wizardAt(h, 4, 'Ready');
  await click('wizard-back');
  assert.equal($('wizard-game-server').value, JSON.stringify({server: second.server, status_url: second.status_url || ''}), 'Back keeps the choice');
});

test('wizard Host Next never starts a host and a confirmed Start server shows the address to give friends', async () => {
  const h = libraryHarness(true), {$, calls, click} = h;
  $('wizard-mode').value = 'host'; await click('wizard-next');
  wizardAt(h, 2, 'Choose who can join');
  $('wizard-scope').value = 'network'; $('wizard-scope').fire('change'); $('wizard-bind').value = '192.0.2.4:5';
  await click('wizard-next');
  wizardAt(h, 3, 'Start your server?');
  $('wizard-title').fire('keydown', 'Enter'); await settled();
  wizardAt(h, 4, 'Address to give friends');
  assert.match($('wizard-share-note').textContent, /stopped/);
  assert.deepEqual(calls.map(c => c[0]), ['/api/settings', '/api/settings']);
  assert.equal(calls[1][1].host_address, '192.0.2.4:5');
  await click('wizard-back'); await click('wizard-host-start');
  assert.equal(calls.length, 2); assert.ok($('confirm-dialog').open);
  await click('confirm-accept');
  wizardAt(h, 4, 'Address to give friends');
  assert.deepEqual(calls.slice(2), [['/api/host/start', {confirm_public: true}], ['/api/host/invite', {}]]);
  assert.ok($('wizard-share').contains($('host-invite-list')));
  assert.equal($('host-invite-list').querySelector('code').textContent, '192.0.2.4:5');
  await click('wizard-next');
  assert.equal($('page-host').hidden, false); assert.ok($('page-host').contains($('host-invite')));
  assert.deepEqual(calls.slice(4).map(c => c[0]), ['/api/settings']);
});

test('wizard Choose who can join saves the relay choice with the listen address and starts nothing', async () => {
  const h = libraryHarness(true), {$, calls, click} = h;
  h.state.settings.host_address = '127.0.0.1:36100';
  $('wizard-mode').value = 'host'; await click('wizard-next');
  wizardAt(h, 2, 'Choose who can join');
  assert.equal($('wizard-relay').checked, false);
  $('wizard-relay').checked = true;
  await click('wizard-next');
  wizardAt(h, 3, 'Start your server?');
  assert.deepEqual(calls.map(c => c[0]), ['/api/settings', '/api/settings']);
  assert.equal(calls[1][1].host_relay, true);
  assert.equal($('wizard-host-note').textContent, 'Start on 127.0.0.1:36100 (this computer only)?');
  await click('wizard-back');
  assert.equal($('wizard-relay').checked, true, 'Back keeps the relay choice');
});

test('a room link never shows another game with the same ID or promises a missing room', () => {
  const {app, state, pair, $, calls} = libraryHarness();
  const title = 'TEST00001_00', room = '9007199254740991';
  Object.assign(state.settings, pair);
  app.applyJoinOffer({server: pair.server, title, room});
  state.play = {status: 'reachable', source: 'status_page', address: pair.server, checked_at: Date.now() + 1000,
    query_title: '', rooms: [{title: 'OTHER', id: room}, {title, id: room + '0'}]};
  state.play.status = 'unavailable';
  app.render(state);
  assert.match($('rooms-linked-note').textContent, /after Save/);
  assert.match($('rooms-body').firstChild.children[0].textContent, /after Save/);
  state.play.status = 'reachable';
  app.render(state);
  assert.match($('rooms-linked-note').textContent, /not listed/);
  assert.doesNotMatch($('rooms-body').textContent, /OTHER/);
  state.play.rooms.push({title, id: room, current: 1, max: 2}); app.render(state);
  assert.equal($('rooms-body').children.length, 1);
  assert.equal($('rooms-body').firstChild.children[0].textContent, room);
  assert.match($('rooms-linked-note').textContent, /Showing room/);
  assert.deepEqual(calls, []);
});

test('linked server rooms wait for a new list and match both the exact room and title until cleared', () => {
  const {app, state, servers, pair, $, calls} = libraryHarness();
  const room = {id: '8', title: 'TEST00001_00', current: 1, max: 4};
  const check = state.servers.entries[0].check;
  check.room_list = [room, {...room, title: 'OTHER'}, {...room, id: '80'}];
  app.applyJoinOffer({server: pair.server, title: room.title, room: room.id});
  servers()[0].click();
  assert.equal($('server-title-id').value, room.title);
  assert.equal($('server-rooms').children.length, 0);
  assert.match($('server-linked-note').textContent, /Check server/);
  check.checked_at = Date.now() + 1;
  check.query_title = 'OTHER';
  app.render(state);
  assert.match($('server-linked-note').textContent, /Check server/);
  check.query_title = '';
  app.render(state);
  assert.equal($('server-rooms').children.length, 1);
  assert.match($('server-rooms').firstChild.textContent, /^Room 8 · TEST/);
  const rows = check.room_list;
  check.rooms = 0; check.room_list = []; app.render(state);
  assert.match($('server-linked-note').textContent, /not listed/);
  check.rooms = 1; app.render(state);
  assert.match($('server-linked-note').textContent, /partial list/);
  assert.doesNotMatch($('server-rooms-note').textContent, /No matching/);
  check.room_list = rows; check.rooms = rows.length; app.render(state);
  $('server-linked-clear').click();
  assert.equal($('server-rooms').children.length, 3);
  assert.equal($('server-linked').hidden, true);
  assert.deepEqual(calls, []);
});

test('wizard forgets an earlier check when Use selects a discovered server', async () => {
  const h = libraryHarness(true), {$, click, calls} = h;
  await reachWizard(h, 2);
  $('wizard-address').value = 'example.org:12';
  $('wizard-url').value = 'https://example.org/status';
  await click('wizard-check');
  assert.match($('wizard-check-result').textContent, /Server answers/);
  await click('lan-find');
  await click('lan-go');
  calls.length = 0;
  $('lan-list').querySelector('button').click();
  assert.equal($('wizard-address').value, '192.0.2.8:5');
  assert.equal($('wizard-url').value, '');
  assert.equal($('wizard-check-result').textContent, '');
  assert.deepEqual(calls, []);
});

test('changing the Play title clears the old doctor report without making a request', async () => {
  const {$, click, calls, state, app, pair, page} = libraryHarness();
  Object.assign(state.settings, pair);
  app.render(state);
  page('play').click();
  await click('doctor-run');
  assert.equal($('doctor-report').value, 'Example report');
  assert.deepEqual(calls, [['/api/doctor', {title: ''}]]);
  $('play-title-id').value = 'TEST00002_00';
  $('play-title-id').fire('input');
  assert.equal($('doctor-report').value, '');
  assert.ok($('doctor-report-box').hidden);
  assert.equal(calls.length, 1);
});

test('a late doctor reply cannot replace the prompt after the title changes', async () => {
  const {$, click, state, app, pair, page} = libraryHarness();
  Object.assign(state.settings, pair);
  app.render(state);
  page('play').click();
  let finish;
  app.api.post = () => new Promise(resolve => { finish = resolve; });
  await click('doctor-run');
  $('play-title-id').value = 'TEST00002_00';
  $('play-title-id').fire('input');
  finish({report: 'Old title'});
  await settled();
  assert.equal($('doctor-report').value, '');
  assert.ok($('doctor-report-box').hidden);
});

test('launcher handoffs require an unambiguous host and explicit port, with no credentials or options', () => {
  for (const address of ['', null, 'host', 'host:0', 'host:00', 'host:65536', 'host:1\n', 'name@host:1',
    'name:pass@host:1', 'wss://host:1', 'host:1/path', 'host:1?token=x', 'host:1#slot', 'host:1 %command%',
    'host:1;run', '-x:1', 'a..b:1', '127.1:1', '0x7f000001:1', '001.0.0.1:1', '0.0.0.0:1', '300.1.1.1:1',
    'a'.repeat(64) + '.org:1', '[::]:1', '[::x]:1', 'host:\u202e1']) {
    assert.equal(ui.archipelagoTarget(address, 'Game'), null, String(address));
    assert.equal(ui.recompOptions(address, true), '', String(address));
  }
  assert.equal(ui.recompOptions('[::1]:1', false), '', 'C clients use IPv4');
  assert.equal(ui.recompOptions('127.0.0.1:36100', false), 'PSNR_SERVER=127.0.0.1:36100 %command%');
  assert.equal(ui.recompOptions('play.example.org:1', true), 'PS3_NET_ONLINE=1 PSNR_SERVER=play.example.org:1 %command%');
});

test('Archipelago links encode one game and accept only the official room URL shape', () => {
  const game = 'A+B & C?room=1/#星', address = '[2001:db8::1]:65535';
  const target = new URL(ui.archipelagoTarget(address, game).href);
  assert.equal(target.protocol, 'archipelago:');
  assert.equal(target.host, address);
  assert.equal(target.username + target.password + target.hash, '');
  assert.deepEqual([...target.searchParams], [['game', game]]);
  for (const bad of [' title', '\n', 'a\tb', 'A\u200bB', 'a\u202e', '\ud800', 'a'.repeat(129)]) {
    assert.equal(ui.archipelagoTarget(address, bad), null);
  }
  const room = 'https://archipelago.gg/room/0123456789ABCDEFGHIJ_Q';
  assert.deepEqual(ui.archipelagoTarget(room, ''), {room: true, href: room});
  assert.equal(ui.archipelagoTarget(room, 'Game'), null);
  for (const bad of [room + '?a', room + '#foo', room.slice(0, -1), room.replace('https', 'http'),
    room.replace('.gg', '.gg.example.org'), room.replace('room', 'tracker'), room.replace('gg/', 'gg@foo/')]) {
    assert.equal(ui.archipelagoTarget(bad, ''), null);
  }
});

test('Archipelago works from a fresh wizard without a game, server, save or API request', async () => {
  const h = libraryHarness(true), {$, calls, copies, click, state} = h;
  const before = JSON.stringify(state);
  await click('wizard-ap');
  assert.equal($('ap-dialog').open, true);
  assert.equal($('wizard').open, true);
  $('ap-address').value = 'archipelago.gg:38281';
  assert.equal($('ap-form').fire('submit'), true);
  assert.equal($('ap-open').hidden, true);
  await click('ap-copy');
  assert.deepEqual(copies, ['archipelago.gg:38281']);
  $('ap-game').value = 'Example Game'; $('ap-game').fire('input');
  assert.equal($('ap-review').hidden, true);
  $('ap-form').fire('submit');
  assert.equal($('ap-open').getAttribute('href'), 'archipelago://archipelago.gg:38281?game=Example%20Game');
  assert.equal($('ap-open').getAttribute('rel'), 'noopener noreferrer');
  $('ap-address').value = 'other.example.org:1';
  assert.equal($('ap-open').fire('click'), true, 'never follow a stale link');
  assert.equal($('ap-open').getAttribute('href'), null);
  $('ap-form').fire('submit');
  $('ap-address').fire('input');
  assert.equal($('ap-open').getAttribute('href'), null);
  $('ap-address').value = 'name:secret@host:1'; $('ap-form').fire('submit');
  assert.ok($('ap-error').textContent && !$('ap-error').textContent.includes('secret'));
  await click('ap-close');
  assert.equal($('ap-address').value + $('ap-game').value, '');
  assert.equal($('ap-open').getAttribute('href'), null);
  wizardAt(h, 1, 'What do you want to do?');
  assert.deepEqual(calls, []);
  assert.equal(JSON.stringify(state), before);
});

test('Play opens a room page only on request, closing it clears the room and keeps the game server', async () => {
  const {$, calls, page, copies, click} = libraryHarness();
  page('play').click();
  const server = $('play-server').value, room = 'https://archipelago.gg/room/0123456789ABCDEFGHIJ_Q';
  await click('play-ap');
  $('ap-address').value = room; $('ap-form').fire('submit');
  assert.equal($('ap-open').getAttribute('href'), room);
  await click('ap-copy');
  assert.deepEqual(copies, [room]);
  $('ap-dialog').close();
  assert.equal($('ap-open').getAttribute('href'), null);
  assert.equal($('ap-address').value, '');
  assert.equal($('play-server').value, server);
  assert.deepEqual(calls, []);
});

test('RecompLauncher exports only the selected endpoint, even from a game with a program, arguments and name', async () => {
  const {$, game, calls, copies, page} = gameHarness();
  $('game-rl').click();
  assert.equal($('rl-dialog').open, true);
  assert.equal($('rl-line').value, 'PSNR_SERVER=' + game.server + ' %command%');
  $('rl-port').value = 'ps3'; $('rl-port').fire('change');
  $('rl-copy').click(); await settled();
  assert.deepEqual(copies, ['PS3_NET_ONLINE=1 PSNR_SERVER=' + game.server + ' %command%']);
  $('rl-close').click();
  assert.equal($('rl-line').value, '');
  page('play').click();
  $('play-server').value = 'bad %command%'; $('play-rl').click();
  assert.equal($('rl-line').value, '');
  assert.equal($('rl-copy').disabled, true);
  $('rl-close').click();
  $('play-server').value = 'new.example.org:2'; $('play-rl').click();
  assert.equal($('rl-line').value, 'PSNR_SERVER=new.example.org:2 %command%');
  assert.deepEqual(calls, []);
});

test('RecompLauncher handles only literal catalog IDs and safe game links', () => {
  const id = 'demo-recomp--game2';
  for (const input of [id, 'recomplauncher://game/' + id, 'recomplauncher://launch/' + id]) {
    assert.deepEqual(ui.launcherArgs(input, false), ['--play', id]);
    assert.deepEqual(ui.launcherArgs(input, true), ['run', 'com.recomplauncher.RecompLauncher', '--play', id]);
  }
  assert.equal(ui.catalogID('a'.repeat(80)), 'a'.repeat(80));
  for (const bad of ['', null, '--quit', '--play', 'a'.repeat(81), 'a b', 'game\n', 'a/1', 'a%2Fb', 'foo;bar',
    'a\u202eb', '/path', '../foo', 'example.com', 'recomplauncher://install/item', 'recomplauncher://uninstall/item',
    'recomplauncher://launch/x?server=foo', 'recomplauncher://game/x#fragment', 'https://example.org/y']) {
    assert.equal(ui.catalogID(bad), '', String(bad));
    assert.throws(() => ui.launcherArgs(bad, false), /catalog ID/);
  }
  assert.deepEqual(ui.savedLauncher({program: 'C:\\Games\\RecompLauncher.exe', args: ['--play', id]}), {mode: 'recomp', id});
  for (const game of [{program: '/opt/other', args: ['--play', id]}, {program: '/opt/RecompLauncher', args: ['--play', id, '--extra']},
    {program: '/opt/RecompLauncher', args: ['--play', '--quit']}, {program: '/usr/bin/flatpak', args: ['run', 'other', '--play', id]}]) {
    assert.equal(ui.savedLauncher(game), null);
  }
});

test('a one-off RecompLauncher launch is an explicit ID-only link with no server, credentials or API request', async () => {
  const {$, page, click, copies, calls} = libraryHarness();
  page('play').click();
  $('play-server').value = 'private.example.org:1';
  await click('play-rl');
  assert.equal($('rl-launch').getAttribute('href'), null);
  $('rl-catalog').value = 'recomplauncher://game/demo--one'; $('rl-catalog').fire('input');
  const link = 'recomplauncher://launch/demo--one';
  assert.equal($('rl-launch').getAttribute('href'), link);
  assert.equal($('rl-launch').getAttribute('rel'), 'noopener noreferrer');
  assert.equal($('rl-launch').fire('click'), false);
  await click('rl-link-copy');
  assert.deepEqual(copies, [link]);
  $('rl-server').value = 'test.example.org:2'; $('rl-server').fire('input');
  assert.equal($('rl-line').value, 'PSNR_SERVER=test.example.org:2 %command%');
  assert.equal($('play-server').value, 'private.example.org:1');
  assert.equal($('rl-catalog').getAttribute('aria-invalid'), 'false');
  $('rl-catalog').value = 'recomplauncher://uninstall/demo--one';
  assert.equal($('rl-launch').fire('click'), true);
  assert.equal($('rl-catalog').getAttribute('aria-invalid'), 'true');
  assert.equal($('rl-launch').getAttribute('href'), null);
  await click('rl-link-copy'); assert.deepEqual(copies, [link]);
  await click('rl-close');
  assert.equal($('rl-catalog').value + $('rl-link').value + $('rl-server').value, '');
  assert.equal($('rl-launch').getAttribute('href'), null);
  assert.deepEqual(calls, []);
});

test('save, edit and play a RecompLauncher game through the checked Play route, including cancellation', async () => {
  const h = libraryHarness(), {$, app, calls, page, state, click} = h;
  page('play').click();
  $('game-name').value = 'Launcher game'; $('game-server').value = '0';
  $('game-program').value = '/example/direct'; $('game-allow-shared').checked = true;
  $('game-launch').value = 'recomp'; $('game-launch').fire('change');
  assert.equal($('game-args-box').hidden, true);
  assert.equal($('game-allow-shared').checked, false);
  $('game-launcher').value = '/example/Launcher Folder/RecompLauncher.AppImage';
  $('game-catalog').value = 'catalog-id--edition';
  $('game-title-id').value = 'GAME01';
  $('games-form').fire('submit'); await settled();
  assert.equal(calls.length, 1);
  const [url, saved] = calls[0];
  assert.equal(url, '/api/games/add');
  assert.equal(saved.program, '/example/Launcher Folder/RecompLauncher.AppImage');
  assert.deepEqual(saved.args, ['--play', 'catalog-id--edition']);
  assert.equal(saved.title_id, 'GAME01');
  assert.equal(saved.allow_shared, false);
  assert.equal($('game-play').textContent, 'Play via RecompLauncher');
  assert.match($('game-launch-note').textContent, /Check the saved server/);
  await click('game-rl');
  assert.equal($('rl-launch').getAttribute('href'), 'recomplauncher://launch/catalog-id--edition');
  await click('rl-close');
  await click('game-edit');
  assert.equal($('game-launch').value, 'recomp');
  assert.equal($('game-catalog').value, 'catalog-id--edition');
  assert.equal($('game-launcher').value, saved.program);
  $('games-form').fire('submit'); await settled();
  assert.deepEqual(calls[1][1].args, saved.args);
  const game = state.games.entries.find(e => e.name === saved.name);
  game.launch_key = 'checked'; app.render(state);
  const plays = [];
  app.api.post = (path, body) => {
    assert.equal(path, '/api/games/play');
    plays.push(body);
    return body.confirm ? state : {confirm: 'start', program: game.program, args: game.args};
  };
  await click('game-play');
  assert.match($('confirm-description').textContent, /--play\ncatalog-id--edition/);
  $('confirm-dialog').querySelector('[value="cancel"]').click(); await settled();
  assert.equal(plays.length, 1);
  await click('game-play'); await click('confirm-accept');
  assert.deepEqual(plays[2], {name: game.name, program: game.program, server: game.server, title: game.title_id,
    room: '', link: false, confirm: 'start', launch_key: 'checked'});
  assert.match($('notice').textContent, /Asked RecompLauncher/);
  assert.match($('notice').textContent, /Check the server and room/);
});

test('wizard saves the Flatpak argv and refuses malformed ids without saving anything extra', async () => {
  const h = libraryHarness(true), {$, calls, click} = h;
  $('wizard-mode').value = 'play'; await reachWizard(h, 3);
  $('wizard-game-name').value = 'Test port';
  $('wizard-launch').value = 'flatpak'; $('wizard-launch').fire('change');
  assert.equal($('wizard-flatpak-path').value, '/usr/bin/flatpak');
  const before = calls.length;
  $('wizard-catalog').value = '--quit'; await click('wizard-next');
  assert.equal(calls.length, before);
  assert.match($('wizard-error').textContent, /catalog ID/);
  $('wizard-catalog').value = 'demo'; await click('wizard-next');
  const body = calls.find(([path]) => path === '/api/games/add')[1];
  assert.equal(body.program, '/usr/bin/flatpak');
  assert.deepEqual(body.args, ['run', 'com.recomplauncher.RecompLauncher', '--play', 'demo']);
  assert.deepEqual(ui.savedLauncher(body), {mode: 'flatpak', id: 'demo'});
  await click('wizard-back');
  assert.equal($('wizard-catalog').value, 'demo');
  await click('wizard-next');
  assert.equal(calls.filter(([path]) => path === '/api/games/add').length, 1);
});

test('a failed launcher setup leaves the direct program and arguments untouched and creates no server', async () => {
  const {$, calls, page, document} = libraryHarness();
  page('play').click();
  $('game-name').value = 'Demo'; $('game-server').value = 'new'; $('game-new-address').value = 'games.example.org:1';
  $('game-program').value = '/example/path'; $('game-args-add').click(); $('game-args').firstChild.value = 'two words';
  $('game-launch').value = 'recomp'; $('game-launch').fire('change');
  $('game-launcher').value = 'relative'; $('game-catalog').value = 'test';
  $('games-form').fire('submit'); await settled(); assert.deepEqual(calls, []);
  assert.equal(document.activeElement, $('game-launcher'));
  assert.equal($('game-launcher').getAttribute('aria-invalid'), 'true');
  assert.match($('game-launch-error').textContent, /full path/);
  $('game-launcher').value = '/example/RecompLauncher'; $('game-launcher').fire('input');
  assert.equal($('game-launch-error').textContent, '');
  assert.equal($('game-launcher').getAttribute('aria-invalid'), null);
  $('game-catalog').value = 'test --more';
  $('games-form').fire('submit'); await settled(); assert.deepEqual(calls, []);
  assert.equal(document.activeElement, $('game-catalog'));
  assert.match($('game-launch-error').textContent, /catalog ID/);
  assert.equal($('game-catalog').getAttribute('aria-invalid'), 'true');
  $('game-launch').value = 'direct'; $('game-launch').fire('change');
  assert.equal($('game-launch-error').textContent, '');
  assert.equal($('game-catalog').getAttribute('aria-invalid'), null);
  assert.equal($('game-args-box').hidden, false);
  assert.equal($('game-program').value, '/example/path');
  assert.equal($('game-args').firstChild.value, 'two words');
});

test('first-run companion projects are user-triggered, fixed project pages and never include session data', async () => {
  const h = libraryHarness(true), {$, calls, copies, click, state} = h;
  const before = JSON.stringify(state);
  const projects = {rl: 'elripalda/RecompLauncher', ap: 'ArchipelagoMW/Archipelago', lrp: 'PiterWeb/LibreRemotePlay'};
  for (const id in projects) assert.equal($('projects-' + id + '-page').getAttribute('href'), null);
  await click('wizard-projects');
  assert.equal($('projects-dialog').open, true);
  for (const [id, path] of Object.entries(projects)) {
    const link = $('projects-' + id + '-page');
    assert.equal(link.getAttribute('href'), 'https://github.com/' + path);
    assert.equal(link.getAttribute('target'), '_blank');
    assert.equal(link.getAttribute('rel'), 'noopener noreferrer');
    await click('projects-' + id + '-copy');
  }
  assert.deepEqual(copies, Object.values(projects).map(path => 'https://github.com/' + path));
  await click('projects-rl');
  assert.equal($('rl-dialog').open, true);
  $('rl-catalog').value = 'example-game'; $('rl-catalog').fire('input');
  assert.equal($('rl-launch').getAttribute('href'), 'recomplauncher://launch/example-game');
  await click('rl-close');
  await click('projects-ap');
  assert.equal($('ap-dialog').open, true);
  await click('ap-close');
  await click('projects-close');
  for (const id in projects) assert.equal($('projects-' + id + '-page').getAttribute('href'), null);
  assert.equal($('projects-link').value, '');
  wizardAt(h, 1, 'What do you want to do?');
  assert.deepEqual(calls, []);
  assert.equal(JSON.stringify(state), before);
});

test('Home and Play can open companion projects without contacting a server', async () => {
  const {$, click, page, calls} = libraryHarness();
  for (const where of ['home', 'play']) {
    page(where).click();
    await click(where + '-projects');
    assert.equal($('projects-dialog').open, true);
    $('projects-dialog').close();
  }
  assert.deepEqual(calls, []);
});

test('Archipelago copy without a game is bound to the reviewed address even when an input event is missed', async () => {
  const {$, click, copies} = libraryHarness(true);
  await click('wizard-ap');
  $('ap-address').value = 'first.example.org:1'; $('ap-form').fire('submit');
  $('ap-address').value = 'second.example.org:2';
  await click('ap-copy');
  assert.deepEqual(copies, []);
  assert.equal($('ap-review').hidden, true);
  $('ap-form').fire('submit');
  await click('ap-copy');
  assert.deepEqual(copies, ['second.example.org:2']);
});

test('a saved game distinguishes duplicate server names and always shows the selected address', () => {
  const {$, state, server, app, calls} = gameHarness();
  const labels = () => [...$('game-pick').children].map(option => option.textContent);
  const other = state.servers.entries[2];
  assert.equal(other.name, server.name);
  assert.ok(labels().some(label => label.includes(server.server) && label.includes(server.status_url)));
  assert.ok(labels().some(label => label.includes(other.server)));
  other.name = 'North';
  app.render(state);
  assert.ok(!labels().some(label => label.includes(server.status_url)));
  assert.equal($('game-endpoint').textContent, server.server);
  assert.deepEqual(calls, []);
});

test('server check updates the game in place and keeps keyboard focus on the action', async () => {
  const {$, server, document} = gameHarness();
  server.check = {status: 'unavailable', checked_at: Date.now()};
  $('game-check').focus();
  $('game-check').click();
  assert.ok($('game-check').disabled);
  document.activeElement = document.body; // A browser blurs disabled controls.
  await settled();
  assert.equal(document.activeElement, $('game-check'));
  assert.match($('game-status').textContent, /No answer/);
  assert.equal($('game-status').getAttribute('role'), 'status');
  assert.equal($('notice').hidden, true);
});

test('a response never steals focus back from the next control', async () => {
  const {$, document} = gameHarness();
  $('game-check').focus();
  $('game-check').click();
  $('game-details-toggle').focus();
  await settled();
  assert.equal(document.activeElement, $('game-details-toggle'));
});

test('Home opens a saved game without checking or launching it, and hides hosting for players', () => {
  const {$, page, state, calls} = gameHarness();
  page('home').click();
  assert.ok(page('host').hidden);
  assert.ok($('home-games').children.length > 0 && $('home-games').children.length <= 3);
  $('home-games').firstChild.click();
  assert.ok($('page-game').hidden, 'a click on the card itself does nothing');
  $('home-games').firstChild.querySelector('[data-act="open"]').click();
  assert.equal($('game-heading-name').textContent, state.games.entries[0].name);
  assert.ok(!$('page-game').hidden);
  assert.deepEqual(calls, []);
});

test('Home cards show the game state and server status, with Play only for a ready game and Open game on each', () => {
  const {$, page, state, app} = gameHarness();
  page('home').click();
  const cards = $('home-games').children, words = card => card.querySelector('.home-game-state').children.map(c => c.textContent).join('');
  assert.equal(cards.length, 3);
  assert.deepEqual(cards.map(words), ['▶ Ready · ✓ Server answers', '! No program · ✕ No answer at the last check', '✕ Server removed']);
  assert.deepEqual(cards.map(c => c.querySelectorAll('button').map(b => b.dataset.act)), [['play', 'open'], ['program', 'open'], ['open']]);
  assert.deepEqual(cards.map(c => c.querySelectorAll('button').map(b => b.getAttribute('aria-label'))),
    [['Play Amber', 'Open Amber'], ['Set the program for Blue', 'Open Blue'], ['Open Cyan']]);
  assert.ok(cards[0].querySelector('[data-act="play"]').dataset.mutates !== undefined);
  const before = cards[0];
  app.render(state);
  assert.equal($('home-games').firstChild, before, 'an unchanged poll keeps the cards');
  state.servers.entries[0].check.status = 'unavailable'; app.render(state);
  assert.equal(words($('home-games').firstChild), '▶ Ready · ✕ No answer at the last check');
});

test('Home Play uses the game page\'s Play request and confirmation and returns focus to the card', async () => {
  const {$, page, app, game, calls, state, document} = gameHarness();
  game.launch_key = game.name;
  const request = {name: game.name, program: game.program, server: game.server, launch_key: game.launch_key, title: game.title_id, room: '', link: false, confirm: ''};
  app.api.post = (url, body) => {
    calls.push([url, body]);
    return body.confirm ? state : {confirm: 'yes', program: game.program, args: game.args, allow_shared: true};
  };
  page('home').click();
  const play = () => $('home-games').firstChild.querySelector('[data-act="play"]');
  play().focus(); play().click(); await settled();
  assert.deepEqual(calls, [['/api/games/play', request]]);
  assert.equal($('confirm-dialog').open, true);
  assert.equal($('confirm-description').textContent, ui.playConfirmText(game.name, game.program, game.args, true));
  document.activeElement = $('confirm-accept');
  $('confirm-dialog').querySelector('[value="cancel"]').click(); await settled();
  assert.equal(calls.length, 1);
  assert.equal(document.activeElement, play(), 'focus goes back to the card\'s Play');
  assert.ok(!$('page-home').hidden);
  play().click(); await settled();
  $('confirm-accept').click(); await settled();
  assert.deepEqual(calls.slice(1), [['/api/games/play', request], ['/api/games/play', {...request, confirm: 'yes'}]]);
  assert.equal(document.activeElement, play());
});

test('Home Set the program opens the game\'s Details with the program box focused and sends nothing', async () => {
  const {$, page, calls, document, games} = gameHarness();
  page('home').click();
  $('home-games').children[1].querySelector('[data-act="program"]').click(); await settled();
  assert.equal($('game-heading-name').textContent, 'Blue');
  assert.equal(games()[1].getAttribute('aria-current'), 'page');
  assert.equal($('game-details').hidden, false);
  assert.equal(document.activeElement, $('game-program'));
  assert.deepEqual(calls, []);
});

test('restart is a separate choice, cancellation sends nothing and acceptance stays on the selected game', async () => {
  const {$, app, state, game, click} = gameHarness();
  game.program = '/games/RecompLauncher'; game.args = ['--play', 'demo'];
  app.render(state);
  const requests = [];
  app.api.post = (url, body) => {
    assert.equal(url, '/api/games/play');
    requests.push(body);
    return body.restart ? state : {restart: 'one-use'};
  };
  $('game-play').click(); await settled();
  assert.equal($('confirm-accept').textContent, 'Restart and play');
  assert.ok($('confirm-description').textContent.includes(game.server));
  $('confirm-dialog').querySelector('[value="cancel"]').click(); await settled();
  assert.equal(requests.length, 1);
  $('game-play').click(); await settled();
  $('confirm-accept').click(); await settled();
  assert.equal(requests.length, 3);
  assert.deepEqual(requests[2], {...requests[1], restart: 'one-use'});
  assert.equal($('page-game').hidden, false);
});
test('an unchanged poll writes no hidden or disabled attributes', () => {
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  const from = js.indexOf('  const show = (id, visible)'), to = js.indexOf('\n', js.indexOf('  const off = (target, disabled)'));
  assert.ok(from > 0 && to > from, 'show and off are defined together');
  const writes = [];
  const element = name => {
    let hidden = false, disabled = false;
    return {
      get hidden() { return hidden; }, set hidden(value) { writes.push(name + '.hidden'); hidden = value; },
      get disabled() { return disabled; }, set disabled(value) { writes.push(name + '.disabled'); disabled = value; }
    };
  };
  const elements = {a: element('a'), b: element('b')};
  const {show, off} = new Function('$', js.slice(from, to) + '\nreturn {show, off};')(id => elements[id]);
  show('a', true); off('b', false); off(elements.b, 0);
  assert.deepEqual(writes, [], 'a visible, enabled control is left alone');
  show('a', false); off('b', true); off(elements.b, 'yes');
  assert.deepEqual(writes, ['a.hidden', 'b.disabled']);
  assert.equal(elements.a.hidden, true); assert.equal(elements.b.disabled, true);
  show('a', undefined); show('a', ''); assert.equal(writes.length, 2, 'falsy values count as hidden');
  let className = 'tag', classWrites = 0;
  const tagged = {get className() { return className; }, set className(value) { classWrites++; className = value; }};
  const {tone} = new Function('$', js.slice(from, to) + '\nreturn {tone};')(() => tagged);
  tone('t', 'tag'); assert.equal(classWrites, 0);
  tone('t', 'tag tone-good'); assert.deepEqual([classWrites, className], [1, 'tag tone-good']);
  assert.doesNotMatch(js, /\$\('[a-z-]+'\)\.className = /, 'status classes go through tone()');
  // controls() runs twice on every poll, so it must use the guarded helpers, and it writes each button once even when
  // the [data-mutates] rule and the button's own rule disagree.
  const controls = js.slice(js.indexOf('  function controls() {'), js.indexOf('  async function action('));
  assert.doesNotMatch(controls, /\.(disabled|hidden) =/);
  assert.match(controls, /controlStates\(\(target, disabled\) => want\.set\(/);
  assert.match(controls, /for \(const \[button, disabled\] of want\) off\(button, disabled\);/);
});
test('every copy field shares one helper that selects the text when the clipboard is refused', async () => {
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.equal((js.match(/Copying was blocked here/g) || []).length, 1, 'one wording for a refused copy');
  for (const [button, field, note] of [['game-copy', 'game-line', 'game-copy-note'], ['play-copy-btn', 'play-copy-text', 'play-copy-note'],
    ['play-join-copy', 'play-join-room', 'play-join-copy-note'], ['doctor-copy', 'doctor-report', 'doctor-copy-note'], ['games-line-copy', 'games-line', 'games-line-note']]) {
    assert.match(js, new RegExp("\\$\\('" + button + "'\\)\\.addEventListener\\('click', \\(\\) => copyField\\('" + field + "', '" + note + "'"));
  }
  assert.match(js, /await copyField\('colours-text', 'colours-note'/);
  const body = js.slice(js.indexOf('  function blockedCopy('), js.indexOf('  function copyAddressLabel('));
  const notes = {}, events = [], field = {value: '192.0.2.10:3658', focus: () => events.push('focus'), select: () => events.push('select')};
  const run = clipboard => new Function('$', 'text', 'copyText', 'navigator', body + '\nreturn copyField;')(
    id => id === 'f' ? field : assert.fail('unexpected ' + id), (id, value) => { notes[id] = value; }, ui.copyText, {clipboard});
  await run({writeText: async value => events.push('wrote ' + value)})('f', 'n', 'Address copied.', 'address');
  assert.deepEqual([events, notes.n], [['wrote 192.0.2.10:3658'], 'Address copied.']);
  events.length = 0;
  await run({writeText: async () => { throw new Error('denied'); }})('f', 'n', 'Address copied.', 'address');
  assert.deepEqual(events, ['focus', 'select']);
  assert.equal(notes.n, 'Copying was blocked here. The address is selected: press Ctrl+C (Cmd+C on a Mac) to copy it.');
  assert.equal(ui.copyAddressNote('blocked', 'x'), notes.n);
});

test('the sidebar says how many rooms a server lists, from its check or a newer feed, and only when known', () => {
  const {servers, state, app} = sidebarHarness();
  const marks = () => servers().map(b => [b.children[1].textContent, b.getAttribute('aria-label')]);
  state.servers.entries[0].check = {status: 'reachable', checked_at: 1000, rooms: 3};
  state.servers.entries[0].partner = false;
  app.render(state);
  assert.deepEqual(marks()[0], ['✓ Answers · 3 rooms', 'East, server answers, 3 rooms']);
  state.servers.entries[0].check.rooms = 1; app.render(state);
  assert.equal(marks()[0][0], '✓ Answers · 1 room');
  state.servers.entries[0].check.no_room_list = true; app.render(state);
  assert.deepEqual(marks()[0], ['✓ Answers', 'East, server answers'], 'no count when the server keeps no room list');
  // A watched feed newer than the check gives the count; one that holds only part of the list does not.
  state.servers.entries[0].partner = true;
  state.partners = [{server: 'east.example.org:1', status_url: '', status: 'reachable', checked_at: 2000, rooms: [{id: 1}, {id: 2}]}];
  app.render(state);
  assert.deepEqual(marks()[0], ['✓ Answers · 2 rooms', 'East, server answers, 2 rooms, watching rooms']);
  state.partners[0].more = true; app.render(state);
  assert.deepEqual(marks()[0], ['✓ Answers · Watching', 'East, server answers, watching rooms']);
  assert.deepEqual(marks().slice(1).map(m => m[0]), ['✕ No answer', '– Not checked']);
  assert.ok(marks().every(([, label]) => !/\d{4}|checked /.test(label)), 'no time in the sidebar labels');
});

test('Home says in plain words when there is no friends service or no friends list yet, and counts the friends on one', () => {
  const {$, state, app} = sidebarHarness('play');
  assert.equal($('overview-friends').textContent, 'No friends service set up');
  state.settings.social_origin = 'https://friends.example.org'; app.render(state);
  assert.equal($('overview-friends').textContent, 'No friends list yet: register or refresh on Friends');
  // With a list, the count names the service in the singular and the plural.
  const list = {origin: state.settings.social_origin, fetched_at: 1000, state: {friends: [{id: 'rp1-a', name: 'East'}]}};
  state.profile = state.profile || {}; state.profile.relays = [list]; app.render(state);
  assert.equal($('overview-friends').textContent, '1 friend on this service');
  state.profile.relays = [{...list, state: {friends: [{id: 'rp1-a', name: 'East'}, {id: 'rp1-b', name: 'West'}]}}]; app.render(state);
  assert.equal($('overview-friends').textContent, '2 friends on this service');
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.doesNotMatch(html + js, /No relay data yet|No relay selected|friends? relay/i);
});

test('times are relative with the full local date and time as the title, never both in the text', () => {
  const {$, state, app, servers} = libraryHarness();
  const at = Date.now() - 125000, full = new Date(at).toLocaleString();
  Object.assign(state.servers.entries[0].check, {status: 'reachable', checked_at: at, rooms: 0});
  Object.assign(state.play, {status: 'reachable', checked_at: at, round_trip_ms: 18, address: 'east.example.org:1'});
  state.host = {running: true, address: '127.0.0.1:36100', started_at: at, available: true};
  app.render(state);
  servers()[0].click();
  assert.equal($('server-age').textContent, 'Checked 2 min ago'); assert.equal($('server-age').getAttribute('title'), full);
  assert.equal($('play-age').textContent, 'Checked 2 min ago'); assert.equal($('play-age').getAttribute('title'), full);
  assert.doesNotMatch($('play-check-time').textContent, /\d{4}|AM|PM/);
  assert.equal($('host-started').textContent, '2 min ago'); assert.equal($('host-started').getAttribute('title'), full);
  const cell = $('servers-body').rows[0].children[3].firstChild;
  assert.equal(cell.textContent, '2 min ago'); assert.equal(cell.getAttribute('title'), full);
  // A row that is not redrawn keeps its words current on the next poll.
  cell.dataset.at = String(Date.now() - 3 * 3600000); app.render(state);
  assert.equal(cell.textContent, '3 h ago');
  state.servers.entries[0].check = {status: 'unchecked'}; app.render(state);
  assert.equal($('server-age').textContent, ''); assert.equal($('server-age').getAttribute('title'), null);
  const js = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.js'), 'utf8');
  assert.doesNotMatch(js, /stamp\([^)]*\) \+ ' · ' \+ ageWords/, 'no doubled time');
});

test('the game page Rooms hint offers Set game ID, which opens Details with the game ID box focused and sends nothing', async () => {
  const {$, app, state, game, calls, document} = gameHarness();
  assert.equal($('game-set-id').hidden, true, 'a game with a game ID needs no button');
  game.title_id = ''; app.render(state);
  assert.equal($('game-set-id').hidden, false);
  assert.match($('game-rooms-note').textContent, /title communication ID/);
  assert.equal($('game-details').hidden, true);
  $('game-set-id').click(); await settled();
  assert.equal($('game-details').hidden, false);
  assert.equal(document.activeElement, $('game-title-id'));
  assert.deepEqual(calls, []);
  game.server = 'removed.example.org:1'; game.server_name = ''; app.render(state);
  assert.equal($('game-set-id').hidden, true, 'without a server there are no rooms to match');
});

test('Friends sits beside Trophies on the game page, and Companion projects is in Home\'s footer', () => {
  const {$, document} = sidebarHarness('play');
  const friends = $('page-game').querySelector('[data-page="friends"]'), trophies = $('page-game').querySelector('[data-page="trophies"]');
  assert.equal(friends.parentNode, trophies.parentNode);
  assert.equal(friends.parentNode.parentNode.className, 'panel-heading');
  assert.equal($('page-game').querySelectorAll('[data-page="friends"]').length, 1);
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  const home = html.slice(html.indexOf('<section id="page-home"'), html.indexOf('<section id="page-play"'));
  assert.doesNotMatch(home.slice(0, home.indexOf('</h1>') + 20), /home-projects/, 'not in the top-right of Home');
  assert.match(home, /<p class="home-footer muted" data-personal>[^<]*<button type="button" id="home-projects">Companion projects<\/button><\/p>\s*<\/section>/);
  $('home-projects').click();
  assert.equal($('projects-dialog').open, true);
  assert.equal(document.querySelectorAll('[id="home-projects"]').length, 1);
});

test('the Games and Servers headings share one style, and the All links start where the Add buttons do', () => {
  const css = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/app.css'), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '');
  const rules = id => [...css.matchAll(/([^{}]+)\{([^}]*)\}/g)].filter(([, selector]) => selector.split(',').some(s => s.trim() === id)).map(([, , body]) => body.trim());
  assert.ok(rules('#nav-servers-title').length > 0);
  assert.deepEqual(rules('#nav-games-title'), rules('#nav-servers-title'), 'the two headings get the same rules');
  const all = [...css.matchAll(/([^{}]+)\{([^}]*)\}/g)].filter(([, selector]) => /nav-all/.test(selector)).map(([, , body]) => body).join(';');
  assert.doesNotMatch(all, /padding|margin/, 'the All links keep the sidebar buttons\' own padding');
  const html = fs.readFileSync(path.join(__dirname, '../app/internal/webui/assets/index.html'), 'utf8');
  assert.match(html, /<h2 class="nav-label" id="nav-games-title"><button type="button" data-page="games" data-group="Games">Games<\/button><\/h2>/);
  assert.match(html, /<h2 class="nav-label" id="nav-servers-title"><button type="button" data-page="servers" data-group="Servers">Servers<\/button><\/h2>/);
});
