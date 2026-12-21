// Run from the repository root with node --test tools/docs_index.test.js.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const {execFileSync} = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const lib = require('./docs_index.js');

const SITE = path.join(__dirname, '..', 'site', 'docs');
const SCRIPT = fs.readFileSync(path.join(__dirname, 'docs_index.js'), 'utf8');

function generate(...options) {
  const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'docs-index-'));
  try {
    const proposal = path.join(temp, 'draft.md');
    fs.writeFileSync(proposal, '# Proposed changes\n## psnr_room_broadcast\n## PSNR_ROOM_RELAY_ONLY\n');
    execFileSync('python3', ['tools/docs_index.py', '--out', temp, '--proposal', proposal, ...options],
      {cwd: path.join(__dirname, '..')});
    return fs.readFileSync(path.join(temp, 'index.html'), 'utf8');
  } finally {
    fs.rmSync(temp, {recursive: true, force: true});
  }
}

const page = generate('--no-doxygen');

class Element {
  constructor(tag, value = '') {
    this.tag = tag;
    this.value = value;
    this.children = [];
    this.events = {};
    this.attrs = {};
    this.className = '';
    this.hidden = false;
  }
  setAttribute(k, v) { this.attrs[k] = v; }
  addEventListener(type, handler) { this.events[type] = handler; }
  append(...args) { this.children.push(...args); }
  replaceChildren(...args) { this.children = args; }
  set textContent(text) { this.children = [text]; }
  get textContent() { return this.children.map(c => typeof c === 'string' ? c : c.textContent).join(''); }
  focus() { focused = this; }
  find(tag) { return this.children.find(c => c.tag === tag); }
  all(tag) { return this.children.flatMap(c => typeof c === 'string' ? [] : [...(c.tag === tag ? [c] : []), ...c.all(tag)]); }
}
let focused = null;

// The page's script on a stand-in document. The timer of the typing delay runs only when the test flushes it; fetch,
// the address and the history are stand-ins too.
function load(html = page, {records, script = html.match(/<script>([\s\S]*?)<\/script>/)?.[1] || SCRIPT, address = '',
                            fetched} = {}) {
  const ids = {};
  for (const [, tag, id] of html.matchAll(/<(\w+) [^>]*?id="([^"]+)"/g)) ids[id] = new Element(tag);
  for (const id of ['more', 'nothing', 'widen']) if (ids[id]) ids[id].hidden = true;
  const buttons = Array.from(html.matchAll(/<button value="(\w+)"[^>]*>([^<]+)<\/button>/g),
    ([, value, text]) => Object.assign(new Element('button', value), {textContent: text}));
  if (ids.catalog) {
    const catalog = JSON.parse(html.match(/<script id="catalog" type="application\/json">([\s\S]*?)<\/script>/)[1]);
    if (records) catalog.records = records;
    ids.catalog.textContent = JSON.stringify(catalog);
  }
  const doc = new Element('document');
  doc.getElementById = id => ids[id];
  doc.createElement = tag => new Element(tag);
  doc.querySelectorAll = selector => selector === '.filters button' ? buttons : [];
  let pending = null;
  let runs = 0;
  const timers = {
    setTimeout(fn) { pending = fn; return 1; },
    clearTimeout() { pending = null; },
  };
  const requests = [];
  const fetch = (url, options) => {
    requests.push([url, options]);
    return fetched || Promise.reject(new Error('no network in tests'));
  };
  const addresses = [];
  const root = {
    location: {search: address, pathname: '/docs/index.html'},
    history: {replaceState(state, title, url) { addresses.push(url); }},
  };
  new Function('document', 'setTimeout', 'clearTimeout', 'fetch', script)
    .call(root, doc, timers.setTimeout, timers.clearTimeout, fetch);
  const ui = {
    ...ids, buttons, requests, addresses,
    get runs() { return runs; },
    flush() { if (pending) { const fn = pending; pending = null; runs++; fn(); } },
    type(value) { ids.query.value = value; ids.query.events.input(); },
    search(value) { ui.type(value); ui.flush(); return ids.results.children; },
    filter(label) {
      const button = buttons.find(b => b.value === label.toLowerCase() || b.textContent.startsWith(label + ' ')
                                       || b.textContent === label);
      button.events.click();
      assert.equal(button.attrs['aria-pressed'], 'true');
      assert.equal(buttons.filter(b => b.attrs['aria-pressed'] === 'true').length, 1);
      return ids.results.children;
    },
    key(key, target = doc) {
      let prevented = false;
      doc.events.keydown({key, target, preventDefault() { prevented = true; }});
      return prevented;
    },
  };
  return ui;
}

const title = row => row.find('h3').children.at(-1).textContent;
const source = row => row.children.at(-1).textContent;
const siteCatalog = JSON.parse(fs.readFileSync(path.join(SITE, 'catalog.json'), 'utf8'));
const siteEntries = siteCatalog.records.map(row => lib.prepare(row, row.topic));

test('a word matches a whole text, its start, the start of a word in it, or (in a title) anywhere', () => {
  const q = (text, word, anywhere = true) => lib.quality(text, word, anywhere);
  assert.equal(q('room', 'room'), 100);
  assert.equal(q('rooms', 'room'), 100);
  assert.equal(q('room data', 'room'), 80);
  assert.equal(q('psnr_room_join', 'room'), 60);
  assert.equal(q('the relay', 'relay'), 60);
  assert.equal(q('bedroom', 'room'), 30);
  assert.equal(q('bedroom', 'room', false), 0);
  assert.equal(q('alternatives', 'nat', false), 0);
  assert.equal(q('', 'room'), 0);
  // A section number does not stand in the way of an exact heading.
  assert.equal(lib.prepare({kind: 'guide', heading: '10. Relay', title: 'Protocol', path: 'p.md'}).title, 'relay');
});

test('every word must match, and the matched words are marked', () => {
  const entries = [{kind: 'api', name: 'psnr_room_join', symbol: 'function', signature: '', path: 'r.h', line: 1},
                   {kind: 'api', name: 'psnr_room_leave', symbol: 'function', signature: '', path: 'r.h', line: 2}]
    .map(row => lib.prepare(row));
  assert.deepEqual(lib.search(entries, 'room join', 'all').rows.map(r => r.name), ['psnr_room_join']);
  assert.deepEqual(lib.search(entries, '  ROOM  ', 'all').rows.length, 2);
  assert.deepEqual(lib.segments('psnr_room_join', ['room', 'join']),
    [['psnr_', false], ['room', true], ['_', false], ['join', true]]);
  assert.deepEqual(lib.segments('Room', []), [['Room', false]]);
});

test('on the real catalog, a topic word finds its guide first and a name finds its API entry first', () => {
  const first = query => lib.search(siteEntries, query, 'all').rows[0];
  for (const [query, file] of [['room', 'docs/room-kit.md'], ['lockstep', 'docs/lockstep-kit.md'],
                               ['install', 'docs/installing.md']]) {
    const row = first(query);
    assert.equal(row.kind, 'guide', query);
    assert.equal(row.path, file, query);
    assert.ok(row.sections !== undefined, query);
  }
  assert.equal(first('relay').kind, 'guide');
  assert.match(first('relay').heading, /^(10\. )?Relay$/);
  for (const name of ['psnr_room_broadcast', 'PSNR_OK', 'psnr_heartbeat', 'PSNR_HEARTBEAT']) assert.equal(first(name).name, name);
  // A word inside a path no longer matches ("nat" in alternatives.md).
  assert.ok(!lib.search(siteEntries, 'nat', 'all').rows.some(r => r.heading === 'In one table'));
});

test('real symbols come before matching proposal headings and show exact locations', () => {
  const ui = load();
  // The expected lines come from the header itself, so adding a line above a symbol does not break this test.
  const header = fs.readFileSync(path.join(__dirname, '..', 'client', 'psnr_room.h'), 'utf8').split('\n');
  const lineOf = re => header.findIndex(text => re.test(text)) + 1;
  const symbols = [['PSNR_ROOM_RELAY_ONLY', lineOf(/^\s*PSNR_ROOM_RELAY_ONLY\s*=/)], ['psnr_room_broadcast', lineOf(/^int psnr_room_broadcast\(/)]];
  assert.ok(symbols.every(([, line]) => line > 0));
  for (const [name, line] of symbols) {
    const rows = ui.search(name.toUpperCase());
    assert.equal(rows[0].className, 'api');
    assert.equal(title(rows[0]), name);
    assert.equal(source(rows[0]), 'client/psnr_room.h:' + line);
    assert.ok(rows.some(row => row.className === 'proposal' && row.textContent.includes('proposal, not released')));
    assert.ok(rows.every(row => !row.all('a').length));
  }
});

test('rank exact, prefix, word, substring, then a description, with the input reversed', () => {
  const api = name => ({kind: 'api', name, symbol: 'function', signature: name, path: 'test.h', line: 1});
  const ui = load(page, {records: [
    {...api('other'), description: 'a lookup'},
    {kind: 'guide', heading: 'Lookup notes', title: 'Guide', path: 'notes.md'},
    api('a_lookup'), api('alookup'), api('lookup_all'), api('lookup'),
  ]});
  assert.deepEqual(ui.search('lookup').map(title), ['lookup', 'Lookup notes', 'lookup_all', 'a_lookup', 'alookup', 'other']);
});

test('filters show the matches of each kind, and feature results their status and evidence', () => {
  const ui = load();
  ui.search('room');
  const tally = value => Number(ui.buttons.find(b => b.value === value).textContent.split(' ').at(-1));
  let sum = 0;
  for (const [label, kind] of [['API', 'api'], ['Guides', 'guide'], ['Features', 'feature'], ['Proposals', 'proposal']]) {
    const rows = ui.filter(label);
    assert.ok(rows.length > 0 && rows.every(r => r.tag === 'li' && r.className === kind), label);
    if (ui.more.hidden) assert.equal(rows.length, tally(kind));
    assert.match(ui.count.textContent, new RegExp('^' + tally(kind) + ' results? for “room” under ' + label));
    sum += tally(kind);
  }
  assert.equal(tally('all'), sum);
  ui.filter('Features');
  const [row] = ui.search('rooms-basic');
  assert.match(row.textContent, /available Rooms and matchmaking · rooms-basic.*Evidence: .*TestRooms/);
  assert.equal(row.all('span').find(s => s.className.startsWith('tag')).className, 'tag ok');
  // An empty query hides the numbers: they count matches.
  ui.search('');
  assert.ok(ui.buttons.every(b => !/[0-9]/.test(b.textContent)));
});

test('nothing found: help, a way back to every kind, slash focus, and Escape to clear', () => {
  const ui = load();
  ui.filter('Guides');
  const guides = Number(ui.count.textContent.split(' ')[0]);
  assert.equal(ui.key('/'), true);
  assert.equal(focused, ui.query);
  assert.equal(ui.key('/', ui.query), false);
  assert.equal(ui.search('no-such-document-zzzz').length, 0);
  assert.match(ui.count.textContent, /^0 results for “no-such-document-zzzz”/);
  assert.equal(ui.nothing.hidden, false);
  assert.equal(ui.widen.hidden, true);  // nothing under any kind
  ui.search('room');
  assert.equal(ui.nothing.hidden, true);
  ui.filter('Features');
  assert.equal(ui.search('PSNR_OK').length, 0);
  assert.equal(ui.widen.hidden, false);
  ui.widen.events.click();
  assert.equal(ui.buttons[0].attrs['aria-pressed'], 'true');
  assert.equal(title(ui.results.children[0]), 'PSNR_OK');
  assert.equal(ui.key('Escape', ui.query), true);
  assert.equal(ui.query.value, '');
  // One entry per guide, and one per draft on the local page.
  assert.equal(ui.results.children.length, Math.min(lib.PAGE, guides + 1));
  assert.match(ui.count.textContent, new RegExp('^' + (guides + 1) + ' guides\\. Type to search all'));
});

test('typing waits for a pause, Enter searches at once, and results come fifty at a time', () => {
  const api = n => ({kind: 'api', name: 'psnr_many_' + String(n).padStart(3, '0'), symbol: 'function', signature: '',
                     path: 'm.h', line: n});
  const ui = load(generate('--no-doxygen', '--source-base', 'https://example.org/p/blob/main'),
                  {records: Array.from({length: 120}, (_, n) => api(n + 1))});
  for (const text of ['p', 'ps', 'psn', 'psnr_many']) ui.type(text);
  assert.equal(ui.runs, 0);
  ui.flush();
  assert.equal(ui.runs, 1);
  assert.equal(ui.results.children.length, lib.PAGE);
  assert.equal(ui.more.hidden, false);
  assert.equal(ui.more.textContent, 'Show 50 more (70 left)');
  ui.more.events.click();
  assert.equal(ui.results.children.length, 100);
  assert.equal(focused.textContent, 'psnr_many_051');  // the first new result
  assert.equal(ui.more.textContent, 'Show the last 20');
  ui.more.events.click();
  assert.equal(ui.results.children.length, 120);
  assert.equal(ui.more.hidden, true);
  ui.type('psnr_many_00');
  let prevented = false;
  ui.query.events.keydown({key: 'Enter', preventDefault() { prevented = true; }});
  assert.equal(ui.results.children.length, 9);
  assert.equal(prevented, false);
});

test('Down from the box goes to the results, Up and Down move between them, Up from the first returns', () => {
  const ui = load(generate('--no-doxygen', '--source-base', 'https://example.org/p/blob/main'));
  ui.search('psnr_room');
  const links = ui.results.children.map(r => r.all('a')[0]);
  const key = (key, target) => {
    let prevented = false;
    (target === ui.query ? ui.query : ui.results).events.keydown({key, target, preventDefault() { prevented = true; }});
    return prevented;
  };
  assert.ok(key('ArrowDown', ui.query));
  assert.equal(focused, links[0]);
  assert.ok(key('ArrowDown', links[0]));
  assert.equal(focused, links[1]);
  key('ArrowUp', links[1]);
  key('ArrowUp', links[0]);
  assert.equal(focused, ui.query);
  assert.equal(key('Tab', links[0]), false);
});

test('the address keeps the search, so a search can be shared', () => {
  const ui = load(page, {address: '?q=room+code&kind=api'});
  assert.equal(ui.query.value, 'room code');
  assert.equal(ui.buttons.find(b => b.value === 'api').attrs['aria-pressed'], 'true');
  assert.ok(ui.results.children.every(r => r.className === 'api'));
  ui.filter('All');
  ui.search('relay');
  assert.equal(ui.addresses.at(-1), '?q=relay');
  ui.search('');
  assert.equal(ui.addresses.at(-1), '/docs/index.html');
  assert.equal(load(page, {address: '?kind=nonsense'}).buttons[0].attrs['aria-pressed'], 'true');
});

test('source links are opt-in, a whole guide links to its file, and a proposal never points to a released source', () => {
  const base = 'https://example.org/project/blob/main';
  const ui = load(generate('--doxygen-xml', 'tools/testdata/doxygen', '--source-base', base + '/'));
  const [api] = ui.search('recipients');
  assert.equal(api.all('a')[0].href, base + '/client/psnr_room.h#L300');
  const guide = ui.search('Rooms and codes').find(r => source(r) === 'docs/room-kit.md#rooms-and-codes');
  assert.equal(guide.all('a')[0].href, base + '/docs/room-kit.md#rooms-and-codes');
  const kit = ui.search('room kit').find(r => r.textContent.startsWith('Guide'));
  assert.equal(kit.all('a')[0].href, base + '/docs/room-kit.md');
  assert.equal(source(kit), 'docs/room-kit.md');
  ui.search('');
  assert.ok(ui.filter('Proposals').every(row => !row.all('a').length));
});

test('the website page: the same script from a file, the catalog from catalog.json, links only to the public repository',
     async () => {
  const html = fs.readFileSync(path.join(SITE, 'index.html'), 'utf8');
  const script = fs.readFileSync(path.join(SITE, 'search.js'), 'utf8');
  assert.equal(script, SCRIPT);
  assert.ok(!/<script>|id="catalog"/.test(html));
  const ui = load(html, {script, fetched: Promise.resolve({ok: true, json: async () => siteCatalog})});
  assert.equal(ui.count.textContent, 'Loading the index…');
  assert.deepEqual(ui.requests, [['catalog.json', {credentials: 'same-origin'}]]);
  await new Promise(resolve => setImmediate(resolve));
  assert.deepEqual(ui.buttons.map(b => b.textContent.trim()), ['All', 'API', 'Guides', 'Features']);
  assert.ok(ui.results.children.length > 0);
  const base = 'https://github.com/undecuple/open-net/blob/main/';
  for (const query of ['', 'room', 'psnr_room_broadcast']) {
    for (const row of ui.search(query)) {
      assert.notEqual(row.className, 'proposal');
      const link = row.all('a')[0];
      assert.ok(link && link.href.startsWith(base), row.textContent);
    }
  }
  const [api] = ui.search('psnr_room_broadcast');
  assert.match(api.all('a')[0].href, /^https:\/\/github\.com\/undecuple\/open-net\/blob\/main\/client\/psnr_room\.h#L[0-9]+$/);
  assert.equal(siteCatalog.revision, fs.readFileSync(path.join(__dirname, '..', 'VERSION'), 'utf8').trim());

  const failed = load(html, {script, fetched: Promise.resolve({ok: false, status: 404})});
  await new Promise(resolve => setImmediate(resolve));
  assert.match(failed.count.textContent, /did not load/);
  failed.search('room');
  assert.equal(failed.results.children.length, 0);
});

test('browse gives one result per guide and selecting a topic finds its sections', () => {
  const ui = load();
  const guides = ui.filter('Guides');
  const paths = guides.map(source);
  assert.equal(new Set(paths).size, paths.length);
  assert.ok(paths.includes('docs/integrations.md') && paths.includes('docs/guides/pc-ports.md'));
  ui.filter('Features');
  ui.topic.value = 'Play and connect';
  ui.topic.events.change();
  assert.equal(ui.buttons.find(b => b.value === 'guide').attrs['aria-pressed'], 'true');
  const rows = ui.results.children;
  assert.ok(rows.length && rows.length < guides.length);
  assert.ok(rows.every(r => r.className === 'guide' && r.textContent.includes('Play and connect')));
  assert.ok(ui.search('Archipelago').some(r => source(r) === 'docs/integrations.md#archipelago'));
  assert.equal(ui.addresses.at(-1), '?q=Archipelago&kind=guide&topic=Play+and+connect');
  ui.topic.value = 'Designs and research';
  ui.topic.events.change();
  assert.equal(ui.results.children.length, 0);
  assert.equal(ui.key('Escape', ui.topic), false);
  ui.search('');
  assert.ok(ui.results.children.some(r => source(r) === 'docs/hubs.md'));
  ui.filter('API');
  assert.equal(ui.topic.value, '');
  assert.equal(ui.search('psnr_app_unlock')[0].className, 'api');
});
