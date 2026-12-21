// The bounded retry in site_browser_cdp.mjs for Chromium's "No data found for resource" answer, with no browser.
const {test} = require('node:test');
const assert = require('node:assert/strict');

const load = () => import('./site_browser_cdp.mjs');

// A command that fails with the given errors in turn, then succeeds; it counts its sends and refuses to loop forever.
function command(failures) {
  let sends = 0;
  const send = async () => {
    sends++;
    if (sends > 10) throw new Error('sent too often');
    if (sends <= failures.length) throw failures[sends - 1];
    return {body: 'ok'};
  };
  return {send, sends: () => sends};
}

const noData = () => new Error(JSON.stringify({code: -32000, message: 'No data found for resource with given identifier'}));

test('one "No data found" answer is retried and the command succeeds', async () => {
  const {retryNoData} = await load();
  const c = command([noData()]);
  const logs = [];
  const r = await retryNoData(c.send, 'Network.getResponseBody', {delayMs: 1, log: line => logs.push(line)});
  assert.deepEqual(r, {body: 'ok'});
  assert.equal(c.sends(), 2);
  assert.equal(logs.length, 1);
  assert.match(logs[0], /^cdp: Network\.getResponseBody: .*No data found.*\(try 1 of 3\)/);
});

test('two in a row are retried too: three tries in all', async () => {
  const {retryNoData, NO_DATA_TRIES} = await load();
  assert.equal(NO_DATA_TRIES, 3);
  const c = command([noData(), noData()]);
  const logs = [];
  assert.deepEqual(await retryNoData(c.send, 'Network.getResponseBody', {delayMs: 1, log: line => logs.push(line)}), {body: 'ok'});
  assert.equal(c.sends(), 3);
  assert.equal(logs.length, 2);
});

test('a persistent "No data found" still fails, after the last try', async () => {
  const {retryNoData} = await load();
  const c = command([noData(), noData(), noData(), noData()]);
  const logs = [];
  await assert.rejects(retryNoData(c.send, 'Network.getResponseBody', {delayMs: 1, log: line => logs.push(line)}),
    /No data found for resource with given identifier/);
  assert.equal(c.sends(), 3);
  assert.equal(logs.length, 2);
});

test('any other error is thrown at once, without a retry', async () => {
  const {retryNoData} = await load();
  const c = command([new Error('Browser command timed out: Page.reload')]);
  const logs = [];
  await assert.rejects(retryNoData(c.send, 'Page.reload', {delayMs: 1, log: line => logs.push(line)}), /timed out/);
  assert.equal(c.sends(), 1);
  assert.equal(logs.length, 0);
});
