// Run from the repository root with node --test tools/docs_index.test.js.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const {execFileSync} = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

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
  }
  setAttribute(k, v) { this.attrs[k] = v; }
  addEventListener(type, handler) { this.events[type] = handler; }
  append(...args) { this.children.push(...args); }
  replaceChildren(...args) { this.children = args; }
  set textContent(text) { this.children = [text]; }
  get textContent() { return this.children.map(c => typeof c === 'string' ? c : c.textContent).join(''); }
  focus() { this.focused = true; }
  find(tag) { return this.children.find(c => c.tag === tag); }
}

function load(html = page, records, script = html.match(/<script>([\s\S]*?)<\/script>/)[1]) {
  const ids = {};
  for (const [, tag, id] of html.matchAll(/<(\w+) [^>]*?id="([^"]+)"/g)) ids[id] = new Element(tag);
  const buttons = Array.from(html.matchAll(/<button value="(\w+)"[^>]*>([^<]+)<\/button>/g),
    ([, value, text]) => Object.assign(new Element('button', value), {textContent: text}));
  const catalog = JSON.parse(html.match(/<script id="catalog" type="application\/json">([\s\S]*?)<\/script>/)[1]);
  if (records) catalog.records = records;
  ids.catalog.textContent = JSON.stringify(catalog);
  const doc = new Element('document');
  doc.getElementById = id => ids[id];
  doc.createElement = tag => new Element(tag);
  doc.querySelectorAll = selector => selector === '.filters button' ? buttons : [];
  new Function('document', script)(doc);
  return {
    ...ids, buttons,
    search(value) { ids.query.value = value; ids.query.events.input(); return ids.results.children; },
    filter(label) {
      const button = buttons.find(b => b.textContent === label);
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
}

test('real symbols come before matching proposal headings and show exact locations', () => {
  const ui = load();
  for (const [name, line] of [['PSNR_ROOM_RELAY_ONLY', 80], ['psnr_room_broadcast', 300]]) {
    const rows = ui.search(name.toUpperCase());
    assert.equal(rows[0].className, 'api');
    assert.ok(rows[0].find('h2').textContent.endsWith(name));
    assert.equal(rows[0].find('span').textContent, 'client/psnr_room.h:' + line);
    assert.ok(rows.some(row => row.className === 'proposal' && row.textContent.includes('proposal, not released')));
    assert.ok(rows.every(row => !row.find('a')));
  }
});

test('case distinguishes a function from its message constant', () => {
  const ui = load();
  for (const name of ['psnr_heartbeat', 'PSNR_HEARTBEAT']) {
    assert.ok(ui.search(name)[0].find('h2').textContent.endsWith(name));
  }
});

test('rank exact, prefix, substring, heading, description even with the input reversed', () => {
  const api = name => ({kind: 'api', name, symbol: 'function', signature: name, path: 'test.h', line: 1});
  const ui = load(page, [
    {...api('other'), description: 'a lookup'},
    {kind: 'guide', heading: 'Lookup notes', title: 'Guide', path: 'notes.md'},
    api('a_lookup'), api('lookup_all'), api('lookup'),
  ]);
  assert.deepEqual(ui.search('lookup').map(r => r.find('h2').children.at(-1)),
    ['lookup', 'lookup_all', 'a_lookup', 'Lookup notes', 'other']);
});

test('filters keep proposals separate and show feature status and evidence', () => {
  const ui = load();
  const total = ui.results.children.length;
  let sum = 0;
  for (const [label, kind] of [['API', 'api'], ['Guides', 'guide'], ['Features', 'feature'], ['Proposals', 'proposal']]) {
    const rows = ui.filter(label);
    assert.ok(rows.length > 0 && rows.every(r => r.tag === 'li' && r.className === kind));
    assert.equal(ui.count.textContent, rows.length + ' results');
    sum += rows.length;
    if (kind === 'proposal') assert.ok(rows.every(r => r.textContent.includes('proposal, not released')));
  }
  assert.equal(ui.filter('All').length, total);
  assert.equal(sum, total);
  ui.filter('Features');
  const [row] = ui.search('rooms-basic');
  assert.match(row.textContent, /Rooms and search.*available.*Evidence: .*TestRooms/);
});

test('zero results, slash focus, typing a slash and Escape to clear', () => {
  const ui = load();
  const count = ui.filter('Guides').length;
  assert.equal(ui.key('/'), true);
  assert.ok(ui.query.focused);
  assert.equal(ui.key('/', ui.query), false);
  assert.equal(ui.search('no-such-document-zzzz').length, 0);
  assert.match(ui.count.textContent, /^0 results/);
  assert.equal(ui.key('Escape', ui.query), true);
  assert.equal(ui.query.value, '');
  assert.equal(ui.results.children.length, count);
});

test('source links are opt-in, and a proposal never points to a released source', () => {
  const base = 'https://example.org/project/blob/main';
  const ui = load(generate('--doxygen-xml', 'tools/testdata/doxygen', '--source-base', base + '/'));
  const [api] = ui.search('recipients');
  assert.equal(api.find('a').href, base + '/client/psnr_room.h#L300');
  const guide = ui.search('Rooms and codes').find(r => r.textContent.includes('docs/room-kit.md'));
  assert.equal(guide.find('a').href, base + '/docs/room-kit.md#rooms-and-codes');
  ui.search('');
  assert.ok(ui.filter('Proposals').every(row => !row.find('a')));
});

test('the website page: the same script from a file, no proposals, links only to the public repository', () => {
  const site = path.join(__dirname, '..', 'site', 'docs');
  const html = fs.readFileSync(path.join(site, 'index.html'), 'utf8');
  const script = fs.readFileSync(path.join(site, 'search.js'), 'utf8');
  assert.equal(script, fs.readFileSync(path.join(__dirname, 'docs_index.js'), 'utf8'));
  assert.ok(!/<script>/.test(html));
  const ui = load(html, undefined, script);
  assert.deepEqual(ui.buttons.map(b => b.textContent), ['All', 'API', 'Guides', 'Features']);
  assert.ok(ui.results.children.length > 0);
  assert.ok(ui.results.children.every(row => row.className !== 'proposal'));
  const base = 'https://github.com/undecuple/open-net/blob/main/';
  for (const row of ui.results.children) {
    const link = row.find('a');
    assert.ok(link && link.href.startsWith(base), row.textContent);
  }
  const [api] = ui.search('psnr_room_broadcast');
  assert.match(api.find('a').href, /^https:\/\/github\.com\/undecuple\/open-net\/blob\/main\/client\/psnr_room\.h#L[0-9]+$/);
  const catalog = JSON.parse(fs.readFileSync(path.join(site, 'catalog.json'), 'utf8'));
  assert.equal(catalog.revision, fs.readFileSync(path.join(__dirname, '..', 'VERSION'), 'utf8').trim());
});

test('browse gives one result per guide and selecting a topic finds its sections', () => {
  const ui = load();
  const guides = ui.filter('Guides');
  const paths = guides.map(row => row.find('span').textContent.split('#')[0]);
  assert.equal(new Set(paths).size, paths.length);
  assert.ok(paths.includes('docs/integrations.md') && paths.includes('docs/guides/pc-ports.md'));
  ui.filter('Features');
  ui.topic.value = 'Play and connect';
  ui.topic.events.change();
  assert.equal(ui.buttons.find(b => b.value === 'guide').attrs['aria-pressed'], 'true');
  const rows = ui.results.children;
  assert.ok(rows.length && rows.length < guides.length);
  assert.ok(rows.every(r => r.className === 'guide' && r.textContent.includes('Play and connect')));
  assert.ok(ui.search('Archipelago').some(r => r.textContent.includes('docs/integrations.md#archipelago')));
  ui.topic.value = 'Designs and research';
  ui.topic.events.change();
  assert.equal(ui.results.children.length, 0);
  assert.equal(ui.key('Escape', ui.topic), false);
  ui.search('');
  assert.ok(ui.results.children.some(r => r.textContent.includes('docs/hubs.md')));
  ui.filter('API');
  assert.equal(ui.topic.value, '');
  assert.equal(ui.search('psnr_app_unlock')[0].className, 'api');
});
