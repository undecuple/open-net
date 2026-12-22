// replyTo in site_browser_cdp.mjs, which reads an answer while the browser holds it, with no browser.
const {test} = require('node:test');
const assert = require('node:assert/strict');

const load = () => import('./site_browser_cdp.mjs');

// A page that asks for path when act runs, behind a browser that holds the answer until it is let through.
function heldPage({path = '/api/servers/check', status = 200, body = '{"ok":true}', other = [], failBody, failAfter, never = false} = {}) {
  const events = [], calls = []; let finished = false;
  let release; const released = new Promise(resolve => { release = resolve; });
  const call = async (method, params = {}) => {
    calls.push([method, params.requestId ?? params.patterns?.[0]]);
    if (method === 'Fetch.getResponseBody') { if (failBody) throw new Error(failBody); return {body: Buffer.from(body).toString('base64'), base64Encoded: true}; }
    if (method === 'Fetch.continueRequest' && params.requestId === 'held') release();
    return {};
  };
  const act = async () => {
    for (const url of other) events.push({method: 'Fetch.requestPaused', params: {requestId: url, request: {url: 'http://127.0.0.1:1' + url}, responseStatusCode: 200}});
    if (never) return 'no request';
    events.push({method: 'Fetch.requestPaused', params: {requestId: 'held', request: {url: 'http://127.0.0.1:1' + path}, responseStatusCode: status}});
    await released; await new Promise(resolve => setTimeout(resolve, 30));
    finished = true; if (failAfter) throw new Error(failAfter);
  };
  return {page: {events, call}, calls, act, finished: () => finished};
}

// A helper that forgot to let an answer through would wait for ever, so each test has a limit.
const limit = {timeout: 5000};

test('replyTo reads an answer while the browser holds it, lets it through and waits for the page', limit, async () => {
  const {replyTo} = await load(), h = heldPage();
  assert.equal(await replyTo(h.page, '/api/servers/check', h.act), '{"ok":true}');
  assert.ok(h.finished(), 'the page has finished with the answer');
  assert.deepEqual(h.calls, [['Fetch.enable', {urlPattern: '*/api/servers/check', requestStage: 'Response'}], ['Fetch.getResponseBody', 'held'], ['Fetch.continueRequest', 'held'], ['Fetch.disable', undefined]]);
});

test('replyTo ignores answers from before it began and lets others through unread', limit, async () => {
  const {replyTo} = await load(), h = heldPage({other: ['/x/api/servers/check']});
  h.page.events.push({method: 'Fetch.requestPaused', params: {requestId: 'old', request: {url: 'http://127.0.0.1:1/api/servers/check'}, responseStatusCode: 200}});
  assert.equal(await replyTo(h.page, '/api/servers/check', h.act), '{"ok":true}');
  assert.deepEqual(h.calls.filter(([m]) => m === 'Fetch.getResponseBody'), [['Fetch.getResponseBody', 'held']]);
  assert.ok(h.calls.some(([m, id]) => m === 'Fetch.continueRequest' && id === '/x/api/servers/check'), 'the other request is not left hanging');
});

test('replyTo names what went wrong, and never leaves the page held', limit, async () => {
  const {replyTo} = await load();
  const none = heldPage({never: true}); await assert.rejects(replyTo(none.page, '/api/servers/check', none.act, {waitMs: 40}), /No answer to \/api\/servers\/check/);
  const bad = heldPage({status: 500}); await assert.rejects(replyTo(bad.page, '/api/servers/check', bad.act), /\/api\/servers\/check answered 500/);
  const gone = heldPage({failBody: 'No resource'}); await assert.rejects(replyTo(gone.page, '/api/servers/check', gone.act), /No resource/);
  const late = heldPage({failAfter: 'lost focus after the answer'}); await assert.rejects(replyTo(late.page, '/api/servers/check', late.act), /lost focus after the answer/);
  for (const h of [bad, gone]) assert.ok(h.calls.some(([m, id]) => m === 'Fetch.continueRequest' && id === 'held'), 'the answer is let through');
  for (const h of [none, bad, gone, late]) assert.equal(h.calls.at(-1)[0], 'Fetch.disable');
  const boom = heldPage({never: true}); await assert.rejects(replyTo(boom.page, '/api/servers/check', async () => { throw new Error('lost focus'); }, {waitMs: 5000}), /lost focus/);
});
