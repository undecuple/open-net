// The search on the documentation index page. tools/docs_index.py puts it inline in the local page and
// tools/site.py copies it to site/docs/search.js for the website. It reads the catalog embedded in the page,
// requests nothing and builds every result with textContent. Tests: node --test tools/docs_index.test.js.
'use strict';
const byId = id => document.getElementById(id);
const catalog = JSON.parse(byId('catalog').textContent);
const query = byId('query');
const topic = byId('topic');
// Category metadata is stored once per guide, including its nested sections.
const topics = new Map(catalog.records.filter(r => r.kind === 'guide' && r.topic).map(r => [r.path, r.topic]));
const buttons = document.querySelectorAll('.filters button');
let filter = 'all';

function rank(row, spelling, term) {
  if (!term) return 0;
  // Some message constants and functions differ only by case.
  if (row.name === spelling) return 0;
  const name = (row.name || row.id || '').toLowerCase();
  if (name === term) return 1;
  if (name.startsWith(term)) return 2;
  if (name.includes(term)) return 3;
  if ([row.heading, row.title].some(s => s && s.toLowerCase().includes(term))) return 4;
  const other = [row.description, row.signature, row.area, row.status, row.evidence, row.path];
  return other.some(s => s && s.toLowerCase().includes(term)) ? 5 : -1;
}

function element(tag, text, className = '') {
  const node = document.createElement(tag);
  node.className = className;
  node.textContent = text;
  return node;
}

function result(row) {
  const item = element('li', '', row.kind);
  const heading = element('h2', '');
  const group = row.kind === 'guide' && topics.get(row.path);
  const label = row.symbol ? 'API · ' + row.symbol : row.label || group || row.kind;
  heading.append(element('span', label, 'kind'), ' ', row.name || row.heading || row.title);
  item.append(heading);
  if (row.kind === 'feature') {
    item.append(element('b', row.status), ' · ' + row.area + ' / ' + row.id,
                element('div', 'Evidence: ' + (row.evidence || 'none listed')));
  } else if (row.kind === 'api') {
    const summary = row.description || row.signature;
    item.append(element('div', summary.length > 180 ? summary.slice(0, 179) + '…' : summary));
  } else {
    const summary = row.sections === undefined ? row.title :
      row.sections ? row.sections + (row.sections === 1 ? ' section' : ' sections') : 'Single page';
    item.append(element('div', summary));
  }
  const fragment = row.anchor ? '#' + row.anchor : '';
  const link = catalog.source_base && row.kind !== 'proposal';
  const source = element(link ? 'a' : 'span', row.path + (row.line ? ':' + row.line : fragment), 'source');
  if (link) {
    const path = row.path.split('/').map(encodeURIComponent).join('/');
    source.href = catalog.source_base + '/' + path + (row.line ? '#L' + row.line : fragment);
  }
  item.append(source);
  return item;
}

function render() {
  const spelling = query.value.trim();
  const term = spelling.toLowerCase();
  const groups = [[], [], [], [], [], []];
  for (const row of catalog.records) {
    if (filter !== 'all' && row.kind !== filter) continue;
    if (topic?.value && (row.kind !== 'guide' || topics.get(row.path) !== topic.value)) continue;
    // Browse one entry per guide. Search still matches individual headings.
    if (!term && row.kind === 'guide' && row.sections === undefined) continue;
    const score = rank(row, spelling, term);
    if (score >= 0) groups[score].push(result(row));
  }
  const items = groups.flat();
  byId('results').replaceChildren(...items);
  byId('count').textContent = items.length === 0 ? '0 results · Try another search or filter.'
    : items.length + (items.length === 1 ? ' result' : ' results');
}

query.addEventListener('input', render);
function chooseFilter(kind) {
  filter = kind;
  if (topic && kind !== 'guide') topic.value = '';
  for (const button of buttons) button.setAttribute('aria-pressed', String(button.value === kind));
  render();
}
for (const button of buttons) button.addEventListener('click', () => chooseFilter(button.value));
topic?.addEventListener('change', () => chooseFilter('guide'));
document.addEventListener('keydown', event => {
  if (event.target === topic || event.altKey || event.ctrlKey || event.metaKey || event.isComposing) return;
  if (event.key === '/' && event.target !== query) {
    event.preventDefault();
    query.focus();
  } else if (event.key === 'Escape') {
    event.preventDefault();
    query.value = '';
    query.focus();
    render();
  }
});
render();
