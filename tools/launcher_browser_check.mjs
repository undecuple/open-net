// Drive first run and Play against the native RecompLauncher package on Linux and Windows.
import {connect} from './site_browser_cdp.mjs';
import {readFile, access} from 'node:fs/promises';
import {setTimeout as pause} from 'node:timers/promises';
const [port, linkPath, launcher, marker, mode] = process.argv.slice(2);
// Only the disposable CI desktop may open the pinned package. Never use a personal library.
if (process.env.GITHUB_ACTIONS !== 'true' || !['windows', 'cold', 'warm'].includes(mode)) throw new Error('Expected a CI fixture');
const c = await connect(Number(port));
const click = selector => c.evaluate(`document.querySelector(${JSON.stringify(selector)}).click()`);
const fill = (selector, value) => c.evaluate(`{const x=document.querySelector(${JSON.stringify(selector)});x.value=${JSON.stringify(value)};for(const k of ['input','change'])x.dispatchEvent(new Event(k,{bubbles:true}));}`);
const wait = selector => c.waitFor(`!!document.querySelector('${selector}')?.getClientRects().length && !document.querySelector('#refresh-state').disabled`);
const exists=()=>access(marker).then(()=>true,()=>false);
let step='initial setup';
try {
  await c.call('Page.navigate',{url:(await readFile(linkPath,'utf8')).trim()});
  await wait('#wizard-mode');
  await fill('#wizard-mode','play');
  await click('#wizard-next');
  step='server check';
  await wait('#wizard-address');
  await fill('#wizard-server-name','Test server');
  await fill('#wizard-address','127.0.0.1:36100');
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
  if (await exists()) throw Error();
  await click('#game-play');
  step='cancel';
  await c.waitFor("document.querySelector('#confirm-dialog').open");
  await click('#confirm-dialog button[value="cancel"]');
  await pause(800);
  if(await exists())throw Error();
  console.log('Setup, live server check, catalog URL and Cancel passed');
  await click('#game-play');
  step='confirm';
  await c.waitFor("document.querySelector('#confirm-dialog').open");
  await click('#confirm-accept');
  if (mode === 'warm') {
    step = 'confirm separate restart';
    const prompt = "document.querySelector('#confirm-dialog').open && document.querySelector('#confirm-accept').textContent === 'Restart and play'";
    await c.waitFor(prompt);
    await click('#confirm-dialog button[value="cancel"]');
    await wait('#game-play');
    await pause(800);
    if (await exists()) throw Error();
    await click('#game-play');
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
  const expected = mode === 'windows' ? 'launcher=1 server=1 clean=1' : 'launcher=1 server=1 title=1 clean=1 live=1';
  if (line !== expected) throw Error();
  console.log(mode, 'RecompLauncher started one test game with the verified environment', line);
  step='close browser tab'; await c.close(); console.log('Closed the browser tab'); process.exit(0);
} catch (e) {
  const msg=await c.evaluate("['error','wizard-error','wizard-launch-error'].map(k=>document.getElementById(k)?.textContent || '').join(' ').toLowerCase()").catch(()=>'');
  console.log('Failed during',step,['client','invalid','program','name','path','permission','allowed','writable','catalog','confirm','server','change','hidden','session','bus','quit','restart','cancel','open','stopped'].filter(x=>msg.includes(x)));
  process.exit(1);
}
