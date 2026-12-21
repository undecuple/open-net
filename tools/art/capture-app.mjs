// Drives the real app UI in headless Chromium and writes screenshots; used by capture-app.sh only.
//   node tools/art/capture-app.mjs DEBUG_PORT LINK_FILE OUT_DIR GAME_ADDR PLAY_ADDR STATUS_URL WATCH_ADDR WATCH_STATUS_URL
// GAME_ADDR is the address the app's own owned server will listen on (Host screen); PLAY_ADDR and STATUS_URL are a
// loopback server that already holds a room and a score (Play screen); WATCH_ADDR and WATCH_STATUS_URL are a second one,
// run with -public-rooms, that is saved and watched (Saved servers shot). All data is synthetic.
//
// So that two runs give the same bytes, pin.mjs freezes the page clock and replaces the measured values and the random
// account ID in the app's answers with fixed example values (see there).
import {mkdir, readFile, writeFile} from 'node:fs/promises';
import {resolve} from 'node:path';
import {connect} from '../site_browser_cdp.mjs';
import {pinPage, stablePNG} from './pin.mjs';

const [port, linkFile, outDir, gameAddr, playAddr, statusUrl, watchAddr, watchStatusUrl] = process.argv.slice(2);
await mkdir(outDir, {recursive: true});
const c = await connect(Number(port));
const link = (await readFile(linkFile, 'utf8')).trim();
const click = selector => c.evaluate(`document.querySelector(${JSON.stringify(selector)}).click()`);
const fill = (selector, value) => c.evaluate(`{const x=document.querySelector(${JSON.stringify(selector)});x.value=${JSON.stringify(value)};x.dispatchEvent(new Event('input',{bubbles:true}));}`);
const idle = () => c.waitFor(`!document.querySelector('#refresh-state').disabled && document.querySelector('#error').hidden`);
const checkByKeyboard = async id => {
  const button = 'document.getElementById(' + JSON.stringify(id) + ')';
  await c.evaluate(button + '.focus()');
  await c.key('Enter');
  await idle();
  if (!await c.evaluate('document.activeElement === ' + button)) throw new Error('Lost focus after ' + id);
};
const settle = async () => {
  await c.evaluate(`document.activeElement?.blur(); document.fonts.ready.then(() =>
    new Promise(done => requestAnimationFrame(() => requestAnimationFrame(() => done(true)))))`);
  if (!await c.evaluate('document.documentElement.scrollWidth <= innerWidth + 1')) {
    throw new Error('Unexpected horizontal page overflow');
  }
};
const shot = async name => {
  // A height change can scroll the focused control and the sticky sidebar.
  // Reset both before waiting for the final layout and paint.
  await c.evaluate(`window.scrollTo(0, 0); document.querySelector('.sidebar').scrollTop = 0`);
  await settle();
  // Paint the whole page again before the capture. Without this, a sidebar part painted at an earlier window size or
  // scroll position could stay in the frame, a pixel off, and differ from run to run.
  await c.evaluate(`(async () => {
    const frames = () => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done)));
    document.body.style.visibility = 'hidden'; await frames();
    document.body.style.visibility = ''; await frames(); return true; })()`);
  await writeFile(resolve(outDir, name + '.png'), await stablePNG(c, name));
  console.log('wrote', name + '.png');
};
// One area of the page, from the top of the first element to the bottom of the last, full width of the content column.
const shotOf = async (name, first, last = first) => {
  await settle();
  const box = await c.evaluate(`(() => { const a = document.querySelector(${JSON.stringify(first)}).getBoundingClientRect(),
    b = document.querySelector(${JSON.stringify(last)}).getBoundingClientRect(), y = window.scrollY, pad = ${first === last ? 3 : 16};
    return {x: Math.floor(Math.min(a.left, b.left)) - pad, y: Math.floor(a.top + y) - pad, width: Math.ceil(Math.max(a.right, b.right) - Math.min(a.left, b.left)) + 2 * pad, height: Math.ceil(b.bottom - a.top) + 2 * pad}; })()`);
  await writeFile(resolve(outDir, name + '.png'), await stablePNG(c, name, {...box, scale: 1}));
  console.log('wrote', name + '.png');
};
const resize = (width, height) => c.call('Emulation.setDeviceMetricsOverride', {width, height, deviceScaleFactor: 1, mobile: false});
// Stop at a section boundary so the next card is never cut in half.
const shotTo = async (name, selector, panel = false) => {
  await settle();
  const height = await c.evaluate(`(() => {
    const el = document.querySelector(${JSON.stringify(selector)});
    const card = ${panel} ? el.closest('.panel') : el;
    return Math.ceil(card.getBoundingClientRect().bottom + scrollY) + 12;
  })()`);
  await resize(1280, height);
  await shot(name);
  await resize(1280, 1100);
};
const page = async name => { await click(`.navigation [data-page="${name}"]`); await c.waitFor(`!document.querySelector('#page-${name}').hidden`); await idle(); };

const pin = await pinPage(c, 1280, 1100);
await c.call('Page.enable'); await c.call('Page.navigate', {url: link});
await c.waitFor(`document.querySelector('#wizard')?.open && !document.querySelector('#wizard-choice').hidden`);
await idle();
await shotOf('app-welcome', '#wizard');

await fill('#wizard-mode', 'both');
await click('#wizard-next');
await c.waitFor(`!document.querySelector('#wizard-server').hidden`);
await idle();
await click('#wizard-skip');
await c.waitFor(`!document.querySelector('#wizard').open && !document.querySelector('#setup').hidden`);
await idle();
await click('#setup-skip');
await c.waitFor(`!document.querySelector('#workspace').hidden`);
await idle();

await page('host');
await fill('#host-bind', gameAddr);
await c.evaluate(`document.querySelector('#host-form').requestSubmit()`);
await c.waitFor(`document.querySelector('#host-badge').textContent === 'Running'`);
await idle();
await shotTo('app-host', '#host-invite');

await page('play');
await fill('#play-server', playAddr);
await fill('#play-status-url', statusUrl);
await c.evaluate(`document.querySelector('#play-form').requestSubmit()`);
// Wait on the badge's tone class, not its words: tone-good is set only when the server answered.
await c.waitFor(`document.querySelector('#play-badge').classList.contains('tone-good')`);
await idle();
await shotTo('app-play', '#play-copy');

// Saved servers: the Play target and a watched server, each checked three times so the table shows its check history.
const save = async (name, addr, status, watch) => {
  await fill('#server-name', name); await fill('#server-address', addr); await fill('#server-status-url', status);
  await c.evaluate(`{const x=document.querySelector('#server-watch-rooms'); if (x.checked !== ${watch}) x.click();}`);
  await c.evaluate(`document.querySelector('#servers-form').requestSubmit()`);
  await c.waitFor(`[...document.querySelectorAll('#servers-body tr')].some(r => r.textContent.includes(${JSON.stringify(name)}))`);
  await idle();
};
// The history sparkline has one mark per check, and a cross for a check without an answer, so a row whose sparkline is
// n marks long with no cross has answered its last n checks. This reads the history's state, not its sentence.
const answered = n => `(x => { const s = x.querySelector('.history .spark'); return !!s && [...s.textContent].length === ${n} && !s.textContent.includes('✕'); })`;
await save('Alice test server', playAddr, statusUrl, false);
await save('Bob test server', watchAddr, watchStatusUrl, true);
for (let i = 0; i < 3; i++) {
  await click('#servers-check-all');
  await c.waitFor(`document.querySelector('#confirm-dialog').open`);
  await click('#confirm-accept');
  try { await c.waitFor(`[...document.querySelectorAll('#servers-body tr')].every(r => ${answered(i + 1)}(r))`); }
  catch (e) { console.error(await c.evaluate(`[...document.querySelectorAll('#servers-body tr')].map(r => r.textContent).join('\\n') + '\\nERR:' + document.querySelector('#error').textContent + '\\nNOTE:' + document.querySelector('#servers-error').textContent`)); throw e; }
  await idle();
}
await c.waitFor(`!document.querySelector('#watched-servers').hidden && !!document.querySelector('#watched-servers-list .watched-rooms li')`);
await idle();
await resize(1440, 1100);
await shotOf('app-servers', '#watched-servers', '#servers-panel');
await resize(1280, 1100);

await page('servers');
await c.evaluate(`[...document.querySelectorAll('#servers-list button')].find(b => b.textContent.includes('Bob test server')).click()`);
await c.waitFor(`!document.querySelector('#page-server').hidden && document.querySelector('#server-result').classList.contains('tone-good')`);
await idle();
await checkByKeyboard('server-check');
// The previous batch already populated this view. Wait for the keyboard
// check itself to be reflected in both the history and the room list.
await c.waitFor(`${answered(4)}(document.querySelector('#server-history')) &&
  document.querySelector('#server-rooms').textContent.includes('1234567890123456')`);
await idle();
await shotTo('app-server', '#server-boards-list', true);

await page('profile');
await fill('#profile-name', 'alice');
await c.evaluate(`document.querySelector('#profile-create-form').requestSubmit()`);
await c.waitFor(`!document.querySelector('#profile-details').hidden`);
await idle();
await shotTo('app-profile', '#page-profile .backup-grid');

await page('home');
await click('#home-projects');
await c.waitFor(`document.querySelector('#projects-dialog').open`);
await shotOf('app-projects', '#projects-dialog');
await click('#projects-rl');
await c.waitFor(`document.querySelector('#rl-dialog').open`);
await fill('#rl-catalog', 'open-net-demo');
await fill('#rl-server', playAddr);
await c.waitFor(`document.querySelector('#rl-launch').getAttribute('href') === 'recomplauncher://launch/open-net-demo'`);
await shotOf('app-launcher', '#rl-dialog');
await click('#rl-close');
if (await c.evaluate(`document.querySelector('#projects-dialog').open`)) await click('#projects-close');

// Save a game and check its server. Capturing this view never starts the program.
await page('play');
await fill('#game-name', 'Network demo');
await c.evaluate(`{const select = document.querySelector('#game-server');
  select.value = [...select.options].find(o => o.textContent.includes('Alice test server')).value;
  select.dispatchEvent(new Event('change', {bubbles: true}));}`);
await fill('#game-title-id', 'NPWR00001_00');
await fill('#game-launch', 'recomp');
await c.evaluate(`document.querySelector('#game-launch').dispatchEvent(new Event('change', {bubbles: true}))`);
if (!process.env.ART_LAUNCHER) throw new Error('Run capture-app.sh to prepare the launcher fixture');
await fill('#game-launcher', process.env.ART_LAUNCHER);
await fill('#game-catalog', 'open-net-demo');
await c.evaluate(`document.querySelector('#games-form').requestSubmit()`);
await c.waitFor(`!document.querySelector('#page-game').hidden && document.querySelector('#game-play').textContent === 'Play via RecompLauncher'`);
await idle();
await checkByKeyboard('game-check');
await c.waitFor(`document.querySelector('#game-status').classList.contains('tone-good')`);
await shotTo('app-game', '#game-scores', true);
await resize(390, 844);
await settle();
if (!await c.evaluate(`document.documentElement.scrollWidth <= innerWidth + 1 && !document.querySelector('#page-game').hidden`)) {
  throw new Error('Game page does not fit the narrow window');
}
await shot('app-game-narrow');
for (const width of [320, 719, 720, 1024, 1280]) {
  await resize(width, 900);
  await settle();
  const fits = await c.evaluate(`(() => {
    const endpoint = document.querySelector('#game-endpoint');
    const controls = ['#game-play', '#game-pick', '#game-check', '#game-details-toggle'];
    return endpoint.textContent === ${JSON.stringify(playAddr)} && endpoint.clientWidth > 0 &&
      endpoint.scrollWidth <= endpoint.clientWidth + 1 && controls.every(selector => {
        const el = document.querySelector(selector), rect = el.getBoundingClientRect();
        return rect.height >= 44 && rect.left >= 0 && rect.right <= innerWidth + 1;
      });
  })()`);
  if (!fits) throw new Error('Game controls or address clipped at ' + width);
}
// Start Home from a fresh navigation so sidebar scroll and focus are repeatable.
await resize(1280, 1100);
await c.call('Page.reload');
await c.waitFor(`document.querySelector('#nav-games button') && document.querySelector('#host-badge').textContent === 'Running'`);
await idle();
await page('home');
await resize(1280, 900);
await shot('app-overview');
// A card can also carry Play; open the game with its Open button, which never starts it.
await click('#home-games button[data-act="open"]');
await c.waitFor("!document.querySelector('#page-game').hidden && document.querySelector('#game-heading-name').textContent === 'Network demo'");
if (await c.evaluate("document.querySelector('#confirm-dialog').open")) throw new Error('Opening a game must never start it');
// After the screenshots, use real room IDs and timestamps. Both checks below
// go through the desktop's saved-server action and the same live loopback server.
await c.call('Page.removeScriptToEvaluateOnNewDocument', pin);
await c.call('Page.reload');
await c.waitFor("document.querySelector('#nav-games button') && document.querySelector('#watched-servers-list .watched-rooms li')");
await idle();
await click('#nav-games button');
await c.evaluate(`{const select = document.querySelector('#game-pick');
  select.value = [...select.options].find(o => o.textContent.includes('Bob test server')).value;
  select.dispatchEvent(new Event('change', {bubbles: true}));}`);
await idle();
await c.waitFor(`document.querySelector('#game-endpoint').textContent === ${JSON.stringify(watchAddr)} &&
  document.querySelector('#game-rooms li')`);
const room = await c.evaluate("document.querySelector('#game-rooms li').textContent.match(/^Room ([0-9]+)/)[1]");
await page('servers');
await c.evaluate(`[...document.querySelectorAll('#servers-list button')].find(b => b.textContent.includes('Bob test server')).click()`);
await c.waitFor("!document.querySelector('#page-server').hidden");
await c.evaluate("document.querySelector('#server-details').open = true");
const checkTitle = async (title, count) => {
  await fill('#server-title-id', title);
  const start = c.events.length;
  await checkByKeyboard('server-check');
  const reply = c.events.slice(start).find(e => e.method === 'Network.responseReceived' &&
    new URL(e.params.response.url).pathname === '/api/servers/check');
  if (!reply) throw new Error('Missing saved-server check');
  const {body} = await c.call('Network.getResponseBody', {requestId: reply.params.requestId});
  const entry = JSON.parse(body).servers.entries.find(row => row.server === watchAddr);
  if (entry?.check.status !== 'reachable' || entry.check.rooms !== count) {
    throw new Error('Unexpected live room count for ' + title);
  }
  return entry.check.query_title;
};
const racing = await checkTitle('NPWR00001_00', 1);
const coop = await checkTitle('NPWR00002_00', 0);
await click('#nav-games button');
await c.waitFor("!document.querySelector('#page-game').hidden");
await idle();
if (!await c.evaluate(`document.querySelector('#game-rooms li')?.textContent.startsWith(${JSON.stringify('Room ' + room + ' ')})`)) {
  throw new Error('Checking a different title hid the watched room');
}
if (racing !== 'NPWR00001_00' || coop !== 'NPWR00002_00') throw new Error('Missing room query scope');
console.log('Watched room survived an empty check for a different title on the same server.');

// Exercise both recovery paths with the same game, first with a spare server and then without one.
// Opening a game's or server's page records it as recent (/api/recent), which changes no list and contacts nothing, so
// that request is not counted here.
const postsSince = start => c.events.slice(start).filter(e => e.method === 'Network.requestWillBeSent' &&
  e.params.request.method === 'POST').map(e => new URL(e.params.request.url).pathname).filter(path => path !== '/api/recent');
const recover = async id => {
  await c.evaluate("document.querySelector('#game-recover').focus()");
  await c.key('Enter');
  await c.waitFor(`document.activeElement.id === '${id}' && !document.querySelector('#refresh-state').disabled`);
};
for (const [name, label] of [['Bob test server', 'Choose server'], ['Alice test server', 'Add server']]) {
  await page('servers');
  await c.evaluate(`[...document.querySelectorAll('#servers-list button')].find(b => b.textContent.includes('${name}')).click()`);
  await c.waitFor("!document.querySelector('#page-server').hidden");
  await c.evaluate("document.querySelector('#server-details').open = true");
  await click('#server-remove');
  await c.waitFor("document.querySelector('#confirm-dialog').open");
  if (await c.evaluate("document.querySelector('#confirm-description').textContent.includes('One saved game')") !== (name === 'Bob test server')) {
    throw new Error('Wrong affected game count');
  }
  await click('#confirm-accept');
  await idle();
  await click('#nav-games button');
  await c.waitFor(`!document.querySelector('#page-game').hidden && document.querySelector('#game-recover').textContent === '${label}' &&
    document.querySelector('#game-play').hidden && document.querySelector('#game-check').hidden`);
  const start = c.events.length;
  if (label === 'Choose server') {
    await recover('game-pick');
  } else {
    await recover('game-new-address');
    await fill('#game-new-address', playAddr);
    await page('home');
    await click('#nav-games button');
    await recover('game-new-address');
    if (await c.evaluate("document.querySelector('#game-new-address').value") !== playAddr) throw new Error('Lost address draft');
    await click('#game-edit-cancel');
    await c.waitFor("document.activeElement.id === 'game-recover'");
    await recover('game-new-address');
    await fill('#game-new-address', playAddr);
    await click('#game-save');
    await c.waitFor("!document.querySelector('#game-play').hidden && document.querySelector('#game-status').textContent.includes('Not checked yet')");
    await idle();
  }
  const expected = label === 'Choose server' ? '' : '/api/servers/add,/api/games/add';
  if (postsSince(start).join(',') !== expected) throw new Error('Unexpected request while recovering a game');
}
console.log('Keyboard server recovery kept drafts and saved without checking or starting the game.');
process.exit(0);
