// Drive first run and Play against the native RecompLauncher package on Linux and Windows.
import {connect} from './site_browser_cdp.mjs';
import {readFile, access} from 'node:fs/promises';
import {execFileSync} from 'node:child_process';
import {dirname, join} from 'node:path';
import {setTimeout as pause} from 'node:timers/promises';
const [port, linkPath, launcher, marker, mode, room = 'none', runningPID] = process.argv.slice(2);
const invited = mode?.endsWith('-room');
const warm = mode?.startsWith('warm');
const play = invited ? '#play-join-play' : '#game-play';
// Only the disposable CI desktop may open the pinned package. Never use a personal library.
// The failure report prints the app's error text into public CI logs; mask local paths there if this guard is ever loosened.
if (process.env.GITHUB_ACTIONS !== 'true' || !['windows', 'cold', 'warm', 'cold-room', 'warm-room'].includes(mode) ||
    (invited ? !/^[1-9][0-9]*$/.test(room) || !Number.isSafeInteger(Number(room)) || room === '99' : room !== 'none') ||
    (warm && !/^[1-9][0-9]*$/.test(runningPID))) throw new Error('Expected a CI fixture');
const c = await connect(Number(port));
const click = selector => c.evaluate(`document.querySelector(${JSON.stringify(selector)}).click()`);
const fill = (selector, value) => c.evaluate(`{const x=document.querySelector(${JSON.stringify(selector)});x.value=${JSON.stringify(value)};for(const k of ['input','change'])x.dispatchEvent(new Event(k,{bubbles:true}));}`);
const wait = selector => c.waitFor(`!!document.querySelector('${selector}')?.getClientRects().length && !document.querySelector('#refresh-state').disabled`);
const exists=()=>access(marker).then(()=>true,()=>false);
// The line the test game writes to the marker file when everything it checks holds.
const expected = mode === 'windows' ? 'launcher=1 server=1 clean=1' : `launcher=1 server=1 title=1 room=${room} live=1`;
async function openSession(path) {
  const url = (await readFile(path, 'utf8')).trim();
  if (!/^http:\/\/127\.0\.0\.1:\d+\/#token=[a-f0-9]{64}$/.test(url)) throw Error();
  await c.call('Page.navigate', {url});
}
async function cancelPrompt() {
  await click('#confirm-dialog button[value="cancel"]');
  await wait(play);
  await pause(800);
  if (await exists()) throw Error();
  if (warm) process.kill(Number(runningPID), 0); // Check the original PID without sending a signal.
}
let step='initial setup';
try {
  await openSession(linkPath);
  await wait('#wizard-mode');
  await fill('#wizard-mode','play');
  await click('#wizard-next');
  step='server check';
  await wait('#wizard-address');
  await fill('#wizard-server-name','Test server');
  await fill('#wizard-address','127.0.0.1:36100');
  if (invited) await fill('#wizard-url','http://127.0.0.1:36101');
  await click('#wizard-check');
  await c.waitFor("document.querySelector('#wizard-check-result').textContent.includes('Server answers')");
  await wait('#wizard-next');
  await click('#wizard-next');
  step='save game';
  await wait('#wizard-game-name');
  await fill('#wizard-game-name','Network demo');
  await fill('#wizard-launch','recomp');
  await fill('#wizard-launcher',launcher);
  await fill('#wizard-catalog','recomplauncher://game/open-net-demo');
  await click('#wizard-next');
  await wait('#wizard-ready');
  await click('#wizard-next');
  step='game page';
  await wait('#game-play');
  await c.waitFor("document.querySelector('#game-play').textContent.includes('RecompLauncher')");
  if (mode !== 'windows') {
    step = 'save Linux title';
    await click('#game-details-toggle');
    await click('#game-edit');
    await wait('#game-title-id');
    await fill('#game-title-id','NPWR00001_00');
    await click('#game-save');
    await wait('#game-play');
    await c.waitFor("document.querySelector('#game-id').textContent === 'NPWR00001_00'");
  }
  if (invited) {
    step = 'reopen the saved desktop with the room invite';
    const run = dirname(linkPath), invitePath = join(run, 'invite');
    // Use the app's normal one-use link exchange, keeping the private link and CLI output out of logs.
    execFileSync(join(process.env.FIXTURE, 'open-net-app'), [
      'ui', '--no-open', '--url-file', invitePath,
      '--config', join(run, 'state/open-net.ini'), '--profile-dir', join(run, 'state/profile'),
      '--join-link', 'open-net://join?server=127.0.0.1%3A36100&title=NPWR00001_00&room=' + room
    ], {stdio: 'ignore', timeout: 10000});
    // A second fragment on the same document would skip the app's startup exchange.
    await c.call('Page.navigate', {url: 'about:blank'});
    await openSession(invitePath);
    await wait(play);
    await c.waitFor(`document.querySelector('#play-join-game').value === 'Network demo'
      && document.querySelector('#play-join-room').value === '${room}'
      && document.querySelector('#play-join-starts').textContent.includes('PSNR_SERVER=127.0.0.1:36100, PSNR_TITLE=NPWR00001_00, PSNR_ROOM=${room}.')
      && !document.querySelector('#game-play').getClientRects().length`);
    step = 'check the live room on the saved server';
    await click('#game-check');
    await c.waitFor(`[...document.querySelectorAll('#game-rooms li')].some(row => row.textContent.startsWith('Room ${room} · 1 of 2 players'))`);
    await wait(play);
    await c.waitFor("!document.querySelector('#play-join-play').disabled");
  }
  if (await exists()) throw Error();
  const startPrompt = "document.querySelector('#confirm-dialog').open && document.querySelector('#confirm-accept').textContent === 'Start it'";
  step='cancel';
  await click(play);
  await c.waitFor(startPrompt);
  await cancelPrompt();
  console.log('Setup, live server check, catalog URL and Cancel passed');
  step='confirm';
  await click(play);
  await c.waitFor(startPrompt);
  await click('#confirm-accept');
  if (warm) {
    step = 'confirm separate restart';
    const target = '127.0.0.1:36100' + (invited ? ' · room ' + room : '') + ' for Network demo';
    const prompt = `document.querySelector('#confirm-dialog').open && document.querySelector('#confirm-accept').textContent === 'Restart and play'
      && document.querySelector('#confirm-description').textContent.includes('${target}')`;
    await c.waitFor(prompt);
    await cancelPrompt();
    await click(play);
    await c.waitFor(prompt);
    console.log('Cancel kept the existing launcher open and the test game closed');
    await click('#confirm-accept');
  }
  step='game result';
  for (let i=0; i<160 && !(await exists()); i++) {
    if (await c.evaluate("!document.querySelector('#error').hidden")) throw Error();
    await pause(250);
  }
  await pause(250);
  const line = (await readFile(marker,'utf8')).trim();
  if (line !== expected) throw Error();
  console.log(mode, 'RecompLauncher started one test game with the verified environment', line);
  step='close browser tab'; await c.close(); console.log('Closed the browser tab'); process.exit(0);
} catch (e) {
  const msg=await c.evaluate("['error','wizard-error','wizard-launch-error'].map(k=>document.getElementById(k)?.textContent || '').join(' ').toLowerCase()").catch(()=>'');
  console.log('Failed during',step,['client','invalid','program','name','path','permission','allowed','writable','catalog','confirm','server','change','hidden','session','bus','quit','restart','cancel','open','stopped'].filter(x=>msg.includes(x)));
  // What the step saw, so a failure can be told apart (no game, a different result line, or an error shown by the app).
  const seen=await readFile(marker,'utf8').then(t=>JSON.stringify(t.trim()),()=>'missing');
  console.log('Diagnostics: result file', seen, 'expected', JSON.stringify(expected), 'app error', JSON.stringify(msg.replace(/\s+/g,' ').trim().slice(0,300)), e?.message ? 'exception '+JSON.stringify(e.message.slice(0,200)) : '');
  process.exit(1);
}
