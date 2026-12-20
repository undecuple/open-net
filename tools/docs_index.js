// The search on the documentation index page. tools/docs_index.py puts it inline in the local page, with the catalog
// embedded, so the page works when opened from a file. tools/site.py copies it to site/docs/search.js for the website,
// whose page loads catalog.json from its own folder instead (the site allows same-origin requests only). Nothing else
// is requested, and every result is built with textContent. The ranking (quality, score, search, segments) is pure;
// tests: node --test tools/docs_index.test.js.
(function (root) {
  'use strict';

  const PAGE = 50;   // results drawn at a time; "Show more" adds the next ones, so a keystroke never draws a thousand
  const DELAY = 50;  // milliseconds of quiet after a keystroke before the search runs
  // A guide first, then a feature, then an API name, when the words match equally well; a draft after a released file.
  const KIND_WEIGHT = {guide: 1, feature: 0.95, api: 0.9, proposal: 0.8};
  // The class of each status on the site's feature tags (TAG_CLASS in tools/site.py; tools/test_site.py keeps them equal).
  const STATUS_TAG = {available: 'ok', unverified: 'unv', partial: 'warn', 'in-progress': 'info', planned: 'plan',
                      later: 'dim', declined: 'bad'};

  function words(query) {
    return query.toLowerCase().split(/\s+/).filter(Boolean);
  }

  // Lower case, without a leading section number ("10. Relay", "12.4 The connect policy").
  function plain(text) {
    return text ? String(text).toLowerCase().replace(/^[0-9][0-9.]*\s+/, '') : '';
  }

  // How well one word matches one plain text: 100 all of it (or it plus a plural s), 80 its start, 60 the start of a
  // word inside it (after a space, _, /, - or .), 30 anywhere else when anywhere is true, 0 not at all.
  function quality(text, word, anywhere) {
    if (!text) return 0;
    if (text === word || text === word + 's') return 100;
    if (text.startsWith(word)) return 80;
    for (let at = text.indexOf(word); at > 0; at = text.indexOf(word, at + 1)) {
      if (!/[a-z0-9]/.test(text[at - 1])) return 60;
    }
    return anywhere && text.includes(word) ? 30 : 0;
  }

  // The searchable texts of a record, each with its weight, and the topic of its guide (docs/README.md). The title (an API name, a heading, a feature) counts most,
  // and is the only one where a word may match inside another word.
  function prepare(row, topic) {
    const title = row.name || row.heading || row.title || '';
    const context = row.kind === 'feature' ? row.area : row.heading && row.heading !== row.title ? row.title : '';
    return {
      row, topic: topic || '', title: plain(title),
      fields: [[plain(title), 1, true], [plain(row.id), 0.9, true], [plain(context), 0.45, false],
               [plain(row.description), 0.25, false], [plain(row.signature), 0.25, false],
               [plain(row.evidence), 0.25, false], [plain(row.status), 0.25, false], [plain(row.path), 0.2, false]]
        .filter(field => field[0]),
    };
  }

  // A record's score for the words of a query, or -1 when a word matches none of its texts. Every word must match.
  function score(entry, terms, spelling) {
    let total = 0;
    let titleMatches = true;
    for (const word of terms) {
      let best = 0;
      for (const [text, weight, anywhere] of entry.fields) best = Math.max(best, quality(text, word, anywhere) * weight);
      if (best === 0) return -1;
      if (quality(entry.title, word, false) < 60) titleMatches = false;
      total += best;
    }
    const row = entry.row;
    total *= KIND_WEIGHT[row.kind] || 1;
    // A whole guide whose title has every word is the page to read first.
    if (row.sections !== undefined && titleMatches) total *= 2;
    // Some message constants and functions differ only by case.
    if (row.name && row.name === spelling) total += 5;
    return total;
  }

  // The rows to show for a query, a filter and a guide topic, best first, and the number of matches of each kind. A
  // topic keeps only the guides (and their sections) under it. An empty query lists one entry per guide, or under the
  // API or Features filter every entry of that kind, in catalog order.
  function search(entries, query, filter, topic) {
    const spelling = query.trim();
    const terms = words(spelling);
    const counts = {all: 0};
    const hits = [];
    entries.forEach((entry, order) => {
      const row = entry.row;
      if (topic && row.kind === 'guide' && entry.topic !== topic) return;
      if (!terms.length && row.sections === undefined && (row.kind === 'guide' || row.kind === 'proposal')) return;
      const value = terms.length ? score(entry, terms, spelling) : 0;
      if (value < 0) return;
      counts.all++;
      counts[row.kind] = (counts[row.kind] || 0) + 1;
      if ((filter === 'all' ? terms.length || row.sections !== undefined : row.kind === filter)
          && (!topic || row.kind === 'guide')) hits.push([value, order, row]);
    });
    hits.sort((a, b) => b[0] - a[0] || a[1] - b[1]);
    return {terms, counts, rows: hits.map(hit => hit[2])};
  }

  // text cut into [piece, matched] runs, where matched pieces contain one of the words.
  function segments(text, terms) {
    const lower = text.toLowerCase();
    if (!terms.length || lower.length !== text.length) return [[text, false]];
    const hit = new Array(text.length).fill(false);
    for (const word of terms) {
      for (let at = lower.indexOf(word); at >= 0; at = lower.indexOf(word, at + 1)) hit.fill(true, at, at + word.length);
    }
    const runs = [];
    let start = 0;
    for (let i = 1; i <= text.length; i++) {
      if (i === text.length || hit[i] !== hit[start]) {
        runs.push([text.slice(start, i), hit[start]]);
        start = i;
      }
    }
    return runs;
  }

  const api = {PAGE, STATUS_TAG, quality, prepare, score, search, segments, words};
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
  if (typeof document === 'undefined') return;

  // ---- The page: a search box, filter buttons with counts, a status line, the results and "Show more".
  const byId = id => document.getElementById(id);
  const query = byId('query');
  const count = byId('count');
  const list = byId('results');
  const more = byId('more');
  const nothing = byId('nothing');
  const widen = byId('widen');
  const topic = byId('topic');
  const buttons = Array.from(document.querySelectorAll('.filters button'));
  const names = new Map(buttons.map(b => [b, b.textContent.trim()]));
  const tallies = new Map();
  let topics = new Map();
  let catalog = null;
  let entries = [];
  let filter = 'all';
  let found = null;
  let links = [];
  let timer = null;

  function element(tag, text, className) {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text) node.textContent = text;
    return node;
  }

  function label(row) {
    if (row.kind === 'api') return 'API · ' + row.symbol;
    if (row.kind === 'feature') return 'Feature';
    if (row.kind === 'proposal') return row.label || 'proposal';
    return row.sections === undefined ? 'Section' : 'Guide';
  }

  // The line or heading of a row, after its path; a whole guide is the file itself.
  function where(row, line) {
    return row.line ? line + row.line : row.anchor && row.sections === undefined ? '#' + row.anchor : '';
  }

  function sourceUrl(row) {
    if (!catalog.source_base || row.kind === 'proposal') return '';
    const path = row.path.split('/').map(encodeURIComponent).join('/');
    return catalog.source_base + '/' + path + where(row, '#L');
  }

  function summary(row) {
    const text = element('p', '', 'sum');
    if (row.kind === 'feature') {
      text.append(element('span', row.status.replace('-', ' '), 'tag ' + (STATUS_TAG[row.status] || '')),
                  ' ' + row.area + ' · ' + row.id);
    } else if (row.kind === 'api') {
      const line = row.description || row.signature;
      text.textContent = line.length > 180 ? line.slice(0, 179) + '…' : line;
    } else {
      const group = topics.get(row.path);
      text.textContent = (row.sections === undefined ? 'in ' + row.title
        : row.sections ? plural(row.sections, 'section', 'sections') : 'Single page') + (group ? ' · ' + group : '');
    }
    return text;
  }

  function result(row, terms) {
    const item = element('li', '', row.kind);
    const href = sourceUrl(row);
    const name = element(href ? 'a' : 'span', '', 'name');
    if (href) {
      name.href = href;
      links.push(name);
    }
    for (const [piece, hit] of segments(row.name || row.heading || row.title, terms)) {
      name.append(hit ? element('mark', piece) : piece);
    }
    const heading = element('h3', '');
    heading.append(element('span', label(row), 'kind'), ' ', name);
    item.append(heading, summary(row));
    if (row.kind === 'feature') item.append(element('p', 'Evidence: ' + (row.evidence || 'none listed'), 'ev'));
    item.append(element('p', row.path + where(row, ':'), 'source'));
    return item;
  }

  function plural(n, one, many) {
    return n + ' ' + (n === 1 ? one : many);
  }

  // Draw the next PAGE results; focus the first new one when the reader asked for more.
  function showMore(focus) {
    const start = list.children.length;
    const before = links.length;
    list.append(...found.rows.slice(start, start + PAGE).map(row => result(row, found.terms)));
    const left = found.rows.length - list.children.length;
    more.hidden = left <= 0;
    more.textContent = left > PAGE ? 'Show ' + PAGE + ' more (' + left + ' left)' : 'Show the last ' + left;
    if (focus && links[before]) links[before].focus();
  }

  function remember() {
    if (!root.history || !root.location) return;
    const params = new URLSearchParams();
    if (query.value.trim()) params.set('q', query.value.trim());
    if (filter !== 'all') params.set('kind', filter);
    if (topic && topic.value) params.set('topic', topic.value);
    const text = params.toString();
    try {
      root.history.replaceState(null, '', text ? '?' + text : root.location.pathname);
    } catch (error) {
      // A page opened from a file may not change its address; the search still works.
    }
  }

  function run() {
    clearTimeout(timer);
    timer = null;
    if (!catalog) return;
    found = search(entries, query.value, filter, topic ? topic.value : '');
    // The number of matches of each kind, once there is something to match.
    for (const [button, tally] of tallies) tally.textContent = found.terms.length ? String(found.counts[button.value] || 0) : '';
    links = [];
    list.replaceChildren();
    showMore(false);
    const shown = found.rows.length;
    const kind = buttons.find(b => b.value === filter);
    if (!found.terms.length) {
      count.textContent = filter === 'all' || filter === 'guide'
        ? plural(shown, 'guide', 'guides') + (topic && topic.value ? ' about ' + topic.value : '')
          + '. Type to search all ' + entries.length + ' entries.'
        : plural(shown, 'entry', 'entries') + ' under ' + names.get(kind) + '.';
    } else {
      count.textContent = plural(shown, 'result', 'results') + ' for “' + query.value.trim() + '”'
        + (filter === 'all' ? '' : ' under ' + names.get(kind) + ' (' + found.counts.all + ' in all)') + '.';
    }
    nothing.hidden = shown > 0;
    widen.hidden = filter === 'all' || found.counts.all === 0;
    remember();
  }

  function later() {
    clearTimeout(timer);
    timer = setTimeout(run, DELAY);
  }

  function pick(value) {
    filter = buttons.some(b => b.value === value) ? value : 'all';
    if (topic && filter !== 'guide') topic.value = '';
    for (const button of buttons) button.setAttribute('aria-pressed', String(button.value === filter));
  }

  function choose(value) {
    pick(value);
    run();
  }

  function start(data) {
    catalog = data;
    topics = new Map(data.records.filter(r => r.kind === 'guide' && r.topic).map(r => [r.path, r.topic]));
    entries = data.records.map(row => prepare(row, row.kind === 'guide' ? topics.get(row.path) : ''));
    run();
  }

  for (const button of buttons) {
    const tally = element('span', '', 'n');
    button.append(' ', tally);
    tallies.set(button, tally);
    button.addEventListener('click', () => choose(button.value));
  }
  if (topic) topic.addEventListener('change', () => choose('guide'));
  widen.addEventListener('click', () => {
    choose('all');
    query.focus();
  });
  more.addEventListener('click', () => showMore(true));
  query.addEventListener('input', later);
  query.addEventListener('keydown', event => {
    if (event.key === 'ArrowDown' && links.length) {
      event.preventDefault();
      links[0].focus();
    } else if (event.key === 'Enter') {
      run();
    }
  });
  // Up and Down move between the results; Up from the first goes back to the search box.
  list.addEventListener('keydown', event => {
    const at = links.indexOf(event.target);
    if (at < 0 || (event.key !== 'ArrowDown' && event.key !== 'ArrowUp')) return;
    event.preventDefault();
    const next = at + (event.key === 'ArrowDown' ? 1 : -1);
    (next < 0 ? query : links[Math.min(next, links.length - 1)]).focus();
  });
  document.addEventListener('keydown', event => {
    if (event.target === topic || event.altKey || event.ctrlKey || event.metaKey || event.isComposing) return;
    if (event.key === '/' && event.target !== query) {
      event.preventDefault();
      query.focus();
    } else if (event.key === 'Escape') {
      event.preventDefault();
      query.value = '';
      query.focus();
      run();
    }
  });

  // A shared address (?q=room&kind=guide) opens with that search.
  const params = new URLSearchParams(root.location ? root.location.search : '');
  if (params.has('q')) query.value = params.get('q');
  if (topic && params.has('topic')) topic.value = params.get('topic');
  pick(topic && topic.value ? 'guide' : params.get('kind') || 'all');
  const embedded = byId('catalog');
  if (embedded) {
    start(JSON.parse(embedded.textContent));
  } else {
    count.textContent = 'Loading the index…';
    fetch('catalog.json', {credentials: 'same-origin'})
      .then(response => {
        if (!response.ok) throw new Error('HTTP ' + response.status);
        return response.json();
      })
      .then(start, () => {
        count.textContent = 'The index did not load. Reload the page to try again.';
      });
  }
})(this);
