/* Private local UI. Backend authority stays in Go; no external resources. */
(() => {
  'use strict';
  const MAX_ARCHIVE = 4 * 1024 * 1024 + 52;
  const MAX_JSON = 8 * 1024 * 1024;
  // Check all runs 4 servers at a time with 5 s each; 64 unreachable ones take 80 s.
  const CHECK_ALL_MS = 100000;
  const SESSION_KEY = 'open-net-ui-token-v1';
  const ROUTES = new Set(['/api/settings', '/api/play', '/api/play/preview', '/api/host/start', '/api/host/stop', '/api/host/invite', '/api/host/invite-link', '/api/host/status', '/api/lan/find', '/api/doctor', '/api/profile/create', '/api/catalog', '/api/grant', '/api/revoke', '/api/friends', '/api/profile/export', '/api/profile/restore', '/api/shutdown', '/api/servers/add', '/api/servers/remove', '/api/servers/check', '/api/servers/check-all', '/api/servers/use', '/api/servers/export', '/api/servers/preview', '/api/servers/import', '/api/servers/clear-history', '/api/games/add', '/api/games/remove', '/api/games/use', '/api/colours', '/api/games/play', '/api/recent']);
  const personal = mode => mode === 'play' || mode === 'both';
  const hosting = mode => mode === 'host' || mode === 'both';
  function readGuard() { let generation = 0; return {capture: () => generation, invalidate: () => {generation++;}, current: value => value === generation}; }
  // Text from the app, shown as text: control and text-direction characters, line and paragraph separators and the
  // invisible characters the app refuses in a program path or argument (U+00AD, U+034F, U+180E, U+200B-U+200D,
  // U+2060-U+2064, U+FEFF and the variation selectors) are dropped, so nothing shown hides or reorders a character.
  const clean = value => String(value == null ? '' : value).replace(/[\u0000-\u0008\u000b-\u001f\u007f-\u009f\u00ad\u034f\u180e\u200b-\u200d\u202a-\u202e\u2028\u2029\u2060-\u2064\u2066-\u2069\ufe00-\ufe0f\ufeff]|\udb40[\udd00-\uddef]/g, '').slice(0, 8192);
  function fragmentToken(hash) {
    const match = /^#token=([a-f0-9]{64})$/.exec(hash || '');
    if (!match) throw new Error('Open the private launch link from the running app.');
    return match[1];
  }
  // The open-net window gives its page a window key before this script runs (as a read-only property of the window object);
  // a browser tab has none. The key is sent with every request and never stored, shown or put in a link. When the window
  // started the app, the app takes actions only with it.
  const WINDOW_HEADER = 'X-Re-Psn-Window';
  function windowKeyOf(scope) {
    try { const key = scope ? scope.__rePsnWindowKey : ''; return typeof key === 'string' && /^[a-f0-9]{64}$/.test(key) ? key : ''; } catch { return ''; }
  }
  const WINDOW_ONLY_NOTE = 'The open-net window started this app, so changes are made only in that window: this browser tab can look but not change anything. To use a browser tab instead, close the window and start the app with open-net-app ui --browser.';
  // The note for a page without a window key when the app takes actions only from its window, or ''.
  function windowOnlyNote(state, windowKey) { return state && state.window_only === true && !windowKey ? WINDOW_ONLY_NOTE : ''; }
  function storageHandle(storage) { try { return typeof storage === 'function' ? storage() : storage; } catch { return null; } }
  function takeToken(location, history, storage) {
    const fragment = location.hash;
    // Strip secrets before reading storage, rendering or making any request.
    history.replaceState(null, '', location.pathname);
    storage = storageHandle(storage);
    if (fragment) {
      let token;
      try { token = fragmentToken(fragment); }
      catch (error) { try { storage.removeItem(SESSION_KEY); } catch {} throw error; }
      // The URI carries only a one-use bootstrap, never the lasting API key.
      try { storage.removeItem(SESSION_KEY); } catch {}
      return {bootstrap: token, token: ''};
    }
    let saved;
    try { saved = storage.getItem(SESSION_KEY); } catch {}
    if (!/^[a-f0-9]{64}$/.test(saved || '')) throw new Error('This private app session is unavailable. Relaunch the app to open it.');
    return {bootstrap: '', token: saved};
  }
  // An add-server link (open-net://add?server=...) reaches the page only through the launch exchange, already checked by the
  // app. It is checked again here and only ever fills in the Add server form: the person still presses Add server. The
  // name limit counts characters (code points), as the app does, not UTF-16 units.
  function addOfferFields(add) {
    if (!add || typeof add !== 'object' || typeof add.server !== 'string' || typeof add.name !== 'string') return null;
    const match = /^([a-z0-9.-]{1,253}|\[[0-9a-f:.]{2,45}\]):([1-9][0-9]{0,4})$/.exec(add.server);
    // The same characters the app refuses (Go's unicode.IsPrint): controls, format characters such as zero-width and
    // bidi marks, and spaces other than the plain space.
    if (!match || Number(match[2]) > 65535 || [...add.name].length > 64 || clean(add.name) !== add.name || /\p{C}|(?! )\p{Z}/u.test(add.name)) return null;
    const host = match[1].replace(/^\[|\]$/g, '');
    return {server: add.server, name: add.name.trim() || host.slice(0, 64)};
  }
  function addOfferNote(fields) { return 'A link filled in ' + fields.server + ' below. Nothing was saved, and the link\'s server was not contacted. Check the address, then press Add server to save it, or Cancel.'; }
  const LINK_REFUSED = 'An open-net link was refused: it was not a valid open-net:// link, so the app opened without it. Nothing was saved, and no server named in the link was contacted.';
  function addOfferElsewhere(fields) { return 'A link asked to add ' + fields.server + ' to Saved servers, which are on the Play page. Choose Play or Both (on the first-run cards, or later at the top of Settings), then open the link again. Nothing was saved, and the link\'s server was not contacted.'; }
  // A join link (open-net://join?server=...&title=...&room=...) reaches the page the same way, already checked by the app. It is
  // checked again here and only preselects Play: the person still presses Save & check server, and the app starts no game.
  // The server is checked like the app's Go check for host names and IPv4: a host name whose labels are 1 to 63 letters,
  // digits and inner hyphens, the last starting with a letter and none in hex, octal or binary form or with a leading zero;
  // or a dotted IPv4 address without leading zeros; then a port from 1 to 65535. An IPv6 address only has to be in
  // brackets and use hex digits, colons and dots: this is looser than Go, which writes it in its one normal form.
  const MAX_ROOM = '18446744073709551615';
  function joinHost(host) {
    if (/^\[[0-9a-f:.]{2,45}\]$/.test(host)) return host.includes(':');
    const octets = host.split('.');
    if (octets.length === 4 && octets.every(o => /^(0|[1-9][0-9]{0,2})$/.test(o))) return octets.every(o => Number(o) <= 255);
    if (host.length > 253) return false;
    const labels = host.split('.');
    if (!labels.every(l => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(l))) return false;
    if (!/^[a-z]/.test(labels[labels.length - 1])) return false;
    return !labels.some(l => /^0x[0-9a-f]+$|^0o?[0-7]+$|^0b[01]+$/.test(l));
  }
  function joinOfferFields(join) {
    if (!join || typeof join !== 'object' || typeof join.server !== 'string' || typeof join.title !== 'string' || typeof join.room !== 'string') return null;
    const match = /^([a-z0-9.-]{1,253}|\[[0-9a-f:.]{2,45}\]):([1-9][0-9]{0,4})$/.exec(join.server);
    if (!match || !joinHost(match[1]) || Number(match[2]) > 65535 || !/^[A-Z0-9_-]{1,12}$/.test(join.title) || !/^[1-9][0-9]{0,19}$/.test(join.room)) return null;
    if (join.room.length === MAX_ROOM.length && join.room > MAX_ROOM) return null;
    return {server: join.server, title: join.title, room: join.room};
  }
  // saved is the saved server with this address now, or null when it is not in the list. acted is true once the person has
  // saved something since the link (this server became the Play target, or was added to Saved servers); target is true
  // when the saved Play target is this server and the Play boxes hold no unsaved edits.
  function joinOfferNote(fields, saved, acted = false, target = false) {
    const where = saved ? 'your saved server ' + saved.name + ' (' + fields.server + ')' : fields.server + ', which is not in your saved servers';
    const asks = 'A link asks you to join room ' + fields.room + ' of title ' + fields.title + ' on ' + where + '.';
    if (target) return asks + ' It is your Play target now. Press Save & check server to check it again and list its rooms for this title.';
    if (acted) return asks + ' Press Save & check server to make it your Play target and list its rooms.';
    return asks + ' It filled in the Game server, the title communication ID and the room to show. No server or setting was saved, and nothing has contacted the link\'s server. Press Save & check server to make it your Play target and list its rooms' + (saved ? '.' : ', or Fill in Add server to keep it in your list.');
  }
  function linkedRoomWords(room) { return 'Showing room ' + room + ' from a link.'; }
  function linkedRoomPendingWords(room) { return 'Room ' + room + ' will be shown after Save & check server.'; }
  // Title IDs match without regard to letter case; servers report them in upper case.
  const titleKey = value => String(value || '').trim().replace(/[a-z]+/g, m => m.toUpperCase());
  // Empty scope means all titles. Older responses without a scope can only prove a match with a row.
  function coversTitle(scope, rows, wanted) {
    return !wanted || scope === '' || (typeof scope === 'string'
      ? titleKey(scope) === wanted : rows?.some(r => titleKey(r.title) === wanted));
  }
  function linkedRoomState(play, offer, room, since) {
    if (!room || !offer) return 'none';
    return play?.status === 'reachable' && play.address === offer.server && play.checked_at >= since &&
      (play.titled || play.source === 'status_page') && coversTitle(play.query_title, play.rooms, titleKey(offer.title))
      ? 'ready' : 'pending';
  }
  function linkedResult(room, rows, partial) {
    if (rows.length) return linkedRoomWords(room);
    return 'Room ' + room + (partial ? ' is missing from this partial list.' : ' is not listed for this game.');
  }
  // The connection doctor checks the saved game server, so it waits while the Play boxes hold unsaved edits. The note
  // says which edits are unsaved and names the saved server the doctor would check; the button names it too.
  function doctorGate(dirty, server) {
    if (!dirty) return '';
    return 'The Game server form above has unsaved edits. ' + (server ? 'The doctor checks the saved game server, ' + clean(server) + ', so press Save & check server first to check what you typed.' : 'The doctor checks only a saved game server, so press Save & check server first.');
  }
  function doctorLabel(server) { return 'Run connection doctor on ' + (server ? clean(server) : 'the saved server'); }
  // What the person does next. game is a Games entry with this title on this server, or null; playable says a saved game
  // with this title has a program, so the Play button below can start it. A link never starts anything by itself.
  function joinLaunchNote(fields, game, playable = false) {
    if (playable) return 'Press Play to start the chosen game with this server, title and room. A game that reads PSNR_ROOM joins room ' + fields.room + ' itself; otherwise choose it in the game\'s online lobby. Copy room ID puts the number on your clipboard.';
    return 'The app starts a game only when you press Play on a saved game with a program. ' + (game ? 'Your game ' + game.name + ' uses this title on this server: press Use on it under Games for the line to give it, start it yourself' : 'Start the game for ' + fields.title + ' yourself with this server in its connection settings') + ', and choose room ' + fields.room + ' in the game\'s online lobby. Copy room ID puts the number on your clipboard.';
  }
  // Play's own checks of what it passes to a game, the same as the app's: a title ID of 4 capital letters, 5 digits, _ and
  // 2 digits, and a room number from 1 to 9007199254740991 (2^53-1, the server's range). The room is checked as a
  // string: 16 digits compare as text with the largest, so no Number rounds it.
  const playTitle = t => typeof t === 'string' && /^[A-Z]{4}[0-9]{5}_[0-9]{2}$/.test(t);
  const playRoom = r => typeof r === 'string' && /^[1-9][0-9]{0,15}$/.test(r) && (r.length < 16 || r <= '9007199254740991');
  // The saved games Play can start for a join link: those with the link's title ID and a program.
  function joinPlayGames(fields, games) { return (games || []).filter(g => g && g.title_id === fields.title && typeof g.program === 'string' && g.program !== ''); }
  // Which of choices (joinPlayGames, at least one) the join panel's list shows chosen: the one the person chose there
  // already, else the game last started with Play for the link's title (lastUsed is the state's last_used, title to name),
  // else the first. It only chooses; Play still has to be pressed and the program confirmed as before.
  function joinPlayChoice(choices, chosen, lastUsed, title) {
    const has = n => typeof n === 'string' && n !== '' && choices.some(g => g.name === n);
    const last = lastUsed && typeof lastUsed === 'object' && Object.prototype.hasOwnProperty.call(lastUsed, title) ? lastUsed[title] : '';
    return has(chosen) ? chosen : has(last) ? last : choices[0].name;
  }
  // Why Play cannot start a game for a join link, or '' when it can. saved is the saved server with the link's address.
  function joinPlayProblem(fields, saved) {
    if (!saved) return 'Play uses a link\'s server only once you saved it: press Fill in Add server, then Add server.';
    if (!playTitle(fields.title)) return 'The link\'s title ID ' + fields.title + ' is not in the form a game is given, such as NPWR00860_00, so Play cannot start a game for it.';
    if (!playRoom(fields.room)) return 'Room ' + fields.room + ' is too large a number to give a game, so Play cannot start a game for it.';
    return '';
  }
  // How long, in milliseconds, the join panel's Play still waits after a link was applied at joinAt (0 when it is ready).
  const JOIN_PLAY_DELAY = 1000;
  function joinPlayWait(joinAt, now) { const left = joinAt + JOIN_PLAY_DELAY - now; return left > 0 ? Math.min(left, JOIN_PLAY_DELAY) : 0; }
  // The words of the Games panel option that lets a program others can change be started, and what it risks.
  const ALLOW_SHARED_OPTION = 'Allow this program even though other users can change it or its folders';
  const ALLOW_SHARED_WARNING = 'Other users of this computer may be able to change this program or a folder it is in, and so what it runs: this game allows that (' + ALLOW_SHARED_OPTION + ').';
  const CONFIRM_TAIL = 'This confirms what you set in the Games panel; it is no protection against someone who holds this app\'s session token.';
  // The confirm dialog's text before Play first starts a program: the full path and each argument on its own line, as
  // entered. When the game allows a program others can change, the warning comes before the arguments, and the dialog
  // does not promise to notice a replaced file: another user could swap it between the check and the start. It promises
  // only what the app checks, and says what the confirmation is not.
  function playConfirmText(name, program, args, allowShared = false) {
    const list = Array.isArray(args) ? args.map(clean) : [];
    if (allowShared) {
      return 'Play starts ' + clean(program) + ' for ' + clean(name) + '.\n\n' + ALLOW_SHARED_WARNING + '\n\n' +
        (list.length ? 'Its arguments, one per line, as entered:\n' + list.join('\n') : 'It has no arguments.') +
        '\n\nThe app asks again if the program path, the arguments or that option change. It looks at the file again at every Play, but it cannot promise to notice a replaced file: another user could swap it just before it starts. ' + CONFIRM_TAIL;
    }
    return 'Play starts ' + clean(program) + ' for ' + clean(name) + (list.length ? ' with these arguments, one per line, as entered:\n' + list.join('\n') : ' with no arguments.') +
      '\n\nThe app asks again if the program path, the arguments or the option to allow a program others can change are changed, or if the file at that path is replaced or written to. ' + CONFIRM_TAIL;
  }
  // What Play starts, in full: the program path, its arguments, and the values it is given.
  function playStarts(game, values) {
    const vars = ['PSNR_SERVER=' + values.server].concat(values.title ? ['PSNR_TITLE=' + values.title] : [], values.room ? ['PSNR_ROOM=' + values.room] : []);
    const args = Array.isArray(game.args) && game.args.length ? ' with the arguments ' + game.args.map(a => '[' + a + ']').join(' ') : '';
    return 'Play starts ' + game.program + args + ' and gives it ' + vars.join(', ') + '.' +
      (savedLauncher(game) ? ' Check the server and room in the game. Saved Launch Options can override these settings.' : '');
  }
  // The body of a Play request: the saved game by name and everything the page shows about what Play starts, so the app
  // can refuse when that changed (launch_key stands for the program and its arguments as shown). confirm is the token of the
  // confirmation just given, or ''.
  function playBody(game, values, link, confirm = '') {
    return {name: game.name, program: game.program, launch_key: game.launch_key || '', server: values.server, title: values.title || '', room: values.room || '', link: !!link, confirm};
  }
  // The body of Add game or Save changes. Arguments are kept exactly as typed, one per box; only empty boxes are left out.
  function gameFormBody({name, server, statusURL, player, title, program, args, allowShared}, replace) {
    const body = {name: name.trim(), server, status_url: statusURL || '', player_name: player.trim(), title_id: title.trim(), program: program.trim(), args: (args || []).filter(a => a !== ''), allow_shared: allowShared === true};
    if (replace) body.replace = replace;
    return body;
  }
  function joinOfferElsewhere(fields) { return 'A link asked to join room ' + fields.room + ' on ' + fields.server + ', which is done from the Play page. Choose Play or Both (on the first-run cards, or later at the top of Settings), then open the link again. No server or setting was saved, and nothing contacted the link\'s server.'; }
  async function openSession(capture, storage, fetcher, onAdd, onJoin) {
    if (!capture.bootstrap) return capture.token;
    const controller = new AbortController(), deadline = setTimeout(() => controller.abort(), 10000);
    try {
      const response = await fetcher('/api/open', {method: 'POST', headers: {Authorization: 'Bearer ' + capture.bootstrap, 'Content-Type': 'application/json'}, body: '{}', cache: 'no-store', credentials: 'omit', redirect: 'error', referrerPolicy: 'no-referrer', signal: controller.signal});
      const bytes = await responseBytes(response, 4096);
      if (!response.ok) throw new Error('This private launch link expired or was already used. Relaunch the app to open it.');
      const result = JSON.parse(new TextDecoder('utf-8', {fatal: true}).decode(bytes));
      if (!result || !/^[a-f0-9]{64}$/.test(result.token || '')) throw new Error('Invalid private session response.');
      try { storageHandle(storage).setItem(SESSION_KEY, result.token); } catch {} // Current tab can work without storage.
      const offer = result.link_refused === true ? {refused: true} : addOfferFields(result.add);
      if (offer && onAdd) onAdd(offer);
      const join = offer ? null : joinOfferFields(result.join);
      if (join && onJoin) onJoin(join);
      return result.token;
    } finally { clearTimeout(deadline); }
  }
  function catalogBody(text) {
    if (new TextEncoder().encode(text).length > 4 * 1024 * 1024) throw new Error('The catalog exceeds 4 MiB.');
    const preview = JSON.parse(text);
    if (!preview || typeof preview !== 'object' || Array.isArray(preview)) throw new Error('Choose a catalog JSON object.');
    // Keep the original text. The backend must see duplicate/unknown fields.
    return {catalog: text};
  }
  function base64(bytes) {
    if (bytes.length > MAX_ARCHIVE) throw new Error('The backup exceeds its size limit.');
    let binary = '';
    for (let i = 0; i < bytes.length; i += 32768) binary += String.fromCharCode(...bytes.subarray(i, i + 32768));
    return btoa(binary);
  }
  function clientAddress(address) {
    if (address.startsWith('0.0.0.0:')) return '127.0.0.1:' + address.slice(8);
    if (address.startsWith('[::]:')) return '[::1]:' + address.slice(5);
    return address;
  }
  function localBind(address) { return /^(127\.0\.0\.1|localhost|\[::1\]):\d+$/.test(address); }
  // What each kind of candidate address means for friends. The words are plain and say only what the kind implies.
  const INVITE_KINDS = {
    loopback: {label: 'Loopback', note: 'Only this computer can use it. Other computers cannot reach a loopback address.'},
    'link-local': {label: 'Link-local', note: 'Other computers cannot reach it: it is only for a direct cable or one network segment.'},
    private: {label: 'Private network', note: 'Works only for computers on the same network, or on the same VPN.'},
    shared: {label: 'Shared or overlay network', note: 'Works only for computers on the same overlay network or provider network, such as a VPN or a carrier-grade NAT. It is not reachable from the internet.'},
    unknown: {label: 'Address not recognised', note: 'This address could not be read as an IP address, so nothing is known about who can reach it.'},
    other: {label: 'May be reachable from outside', note: 'It may be reachable from outside, depending on your router and firewall. Nothing here has checked.'}
  };
  function inviteKind(kind) { return Object.prototype.hasOwnProperty.call(INVITE_KINDS, kind) ? INVITE_KINDS[kind] : INVITE_KINDS.other; }
  const INVITE_LOOPBACK_WARNING = 'Warning: only this computer can connect. Friends cannot reach this host while it listens on a loopback address. To let friends in, stop it and choose another listen address.';
  // True when the running host accepts only this computer. The server's answer wins; before it arrives the bind text decides.
  function inviteLoopbackOnly(state, invite) {
    if (invite && typeof invite.loopback_only === 'boolean') return invite.loopback_only;
    return !!state.host && !!state.host.running && localBind(state.host.address || '');
  }
  // The key to fetch the address list for, or '' when it must not be fetched: only while the Host page is showing a host this app runs.
  function inviteWanted(state, page) {
    const host = state && state.host;
    if (page !== 'host' || !host || !host.running || !host.address || !hosting(state.settings && state.settings.mode)) return '';
    return host.address + '|' + (host.started_at || 0);
  }
  const NOT_REPORTED = 'not reported';
  // Uptime in words from a whole number of seconds, or "not reported".
  function statusUptime(seconds) {
    if (typeof seconds !== 'number' || !isFinite(seconds) || seconds < 0) return NOT_REPORTED;
    const s = Math.floor(seconds), d = Math.floor(s / 86400), h = Math.floor(s % 86400 / 3600), m = Math.floor(s % 3600 / 60), plural = (n, w) => n + ' ' + w + (n === 1 ? '' : 's');
    if (s < 60) return plural(s, 'second');
    const parts = []; if (d) parts.push(plural(d, 'day')); if (h) parts.push(plural(h, 'hour')); if (m && !d) parts.push(plural(m, 'minute'));
    return parts.join(' ');
  }
  function statusCount(value) { return typeof value === 'number' && isFinite(value) ? String(value) : NOT_REPORTED; }
  function statusLimit(value) { return typeof value === 'number' && isFinite(value) ? (value === 0 ? 'no limit' : String(value)) : NOT_REPORTED; }
  // The labelled rows of the status list, from one answer. A missing field says "not reported" rather than 0.
  function statusRows(status) {
    const l = (status && status.limits) || {}, r = (status && status.refusals) || {}, s = status || {};
    return [
      ['Players online', statusCount(s.clients)], ['Rooms on the public list', statusCount(s.rooms)], ['Rooms not on the list', statusCount(s.unlisted)],
      ['Running for (timed by this app)', statusUptime(s.uptime_seconds)],
      ['Most rooms on the server', statusLimit(l.max_rooms)], ['Most rooms per player', statusLimit(l.max_player_rooms)], ['Most players per room', statusLimit(l.max_room_members)], ['Most connections per address', statusLimit(l.max_conns_per_addr)],
      ['Most requests per second', statusLimit(l.max_req_rate)], ['Most UDP packets per second', statusLimit(l.max_udp_rate)],
      ['Connections turned away (too many from one address)', statusCount(r.tcp_conns_per_addr)], ['Requests turned away (too fast)', statusCount(r.tcp_req_rate)], ['UDP packets dropped or turned away', statusCount(r.udp_dropped)]
    ];
  }
  // One plain sentence from the limits and uptime the server reported; a field that was not sent (or a limit that is not a whole number) is left out, and '' when nothing was sent.
  function statusSummary(status) {
    const l = (status && status.limits) || {}, num = v => Number.isInteger(v) && v >= 0, parts = [];
    const add = (v, one, many, any) => { if (num(v)) parts.push(v === 0 ? 'any number of ' + any : v + ' ' + (v === 1 ? one : many)); };
    add(l.max_rooms, 'room in all', 'rooms in all', 'rooms in all'); add(l.max_player_rooms, 'room per player', 'rooms per player', 'rooms per player'); add(l.max_room_members, 'player per room', 'players per room', 'players per room'); add(l.max_conns_per_addr, 'connection per address', 'connections per address', 'connections per address');
    const out = [];
    if (parts.length) out.push('This server says it allows ' + (parts.length > 1 ? parts.slice(0, -1).join(', ') + ' and ' + parts[parts.length - 1] : parts[0]) + '.');
    const up = statusUptime(status && status.uptime_seconds);
    if (up !== NOT_REPORTED) out.push('The app has timed it up for ' + up + '.');
    return out.join(' ');
  }
  // The key a status read belongs to; a different key (the host stopped or restarted) discards it.
  function statusKey(state) { const h = state && state.host; return h && h.running && h.address ? h.address + '|' + (h.started_at || 0) : ''; }
  function selectedRelay(state) {
    const relays = (state.profile && state.profile.relays) || [];
    const origin = (state.settings.social_origin || '').replace(/\/$/, '');
    return origin ? relays.find(r => r.origin.replace(/\/$/, '') === origin) : relays[relays.length - 1];
  }
  // How long ago a check finished, in plain words. Pure so it can be tested; render() feeds it the clock.
  function ageWords(checkedAt, now) {
    if (!checkedAt) return 'not checked';
    const seconds = Math.max(0, Math.floor((now - checkedAt) / 1000));
    if (seconds < 60) return seconds + ' s ago';
    if (seconds < 3600) return Math.floor(seconds / 60) + ' min ago';
    if (seconds < 86400) return Math.floor(seconds / 3600) + ' h ago';
    const days = Math.floor(seconds / 86400);
    return days + (days === 1 ? ' day ago' : ' days ago');
  }
  // Check history of one saved server, from the summary the app computes from the results it keeps on this computer. The
  // sparkline is one character per check, oldest first: a block by ping band (the same bands as pingWord) or a cross.
  const HISTORY_BANDS = [[100, '▂', 'fast'], [250, '▅', 'OK'], [Infinity, '█', 'slow']];
  function historyRuns(h) { return h && Array.isArray(h.last) ? h.last.filter(r => Array.isArray(r) && r.length === 2).slice(-10) : []; }
  function historyBand(ms) { const n = Math.max(0, Math.round(Number(ms) || 0)); return HISTORY_BANDS.find(b => n < b[0]); }
  function historyCount(h) { const n = h ? Number(h.checks) : 0; return Number.isInteger(n) && n > 0 ? n : 0; }
  function historyLine(h) {
    const n = historyCount(h); if (!n) return '—';
    const r = Math.min(n, Math.max(0, Math.floor(Number(h.reachable) || 0)));
    const head = n === 1 ? (r ? 'Answered the one check so far' : 'No answer at the one check so far') : 'Answered ' + r + ' of last ' + n;
    if (!r) return head;
    const best = Math.round(Number(h.best_ms) || 0), worst = Math.round(Number(h.worst_ms) || 0);
    return head + ' · ' + (r === 1 || best === worst ? best + ' ms' : 'best ' + best + ' ms, worst ' + worst + ' ms');
  }
  function historySpark(h) { return historyRuns(h).map(([status, ms]) => status === 1 ? historyBand(ms)[1] : '✕').join(''); }
  function historySparkLabel(h) {
    const runs = historyRuns(h); if (!runs.length) return '';
    const words = runs.map(([status, ms]) => status === 1 ? historyBand(ms)[2] : 'no answer');
    return runs.length === 1 ? 'Last check: ' + words[0] : 'Last ' + runs.length + ' checks, oldest first: ' + words.join(', ');
  }
  function historyAge(h, now) { return h && h.last_at > 0 ? 'Checked ' + ageWords(h.last_at, now) : ''; }
  // The words of the in-page step before Clear history deletes the results of every saved server.
  function historyClearWords(entries) {
    const count = (entries || []).filter(e => historyCount(e && e.history) > 0).length;
    if (!count) return {count, text: 'There is no check history to clear.'};
    return {count, text: 'This deletes the kept check results of ' + (count === 1 ? '1 saved server' : count + ' saved servers') + ' on this computer. Your saved servers and their latest result stay.'};
  }
  // The first-run checklist rows, computed from state only. Nothing here contacts anything: `page` is where the button goes.
  function setupSteps(state) {
    const s = state.settings || {}, host = state.host || {}, play = state.play || {}, steps = [];
    if (personal(s.mode)) {
      const hasServer = !!(s.server || s.status_url);
      steps.push({id: 'server', title: 'Server', done: hasServer, detail: hasServer ? (s.server || s.status_url) : 'Choose a game server or a status URL on the Play page.', page: 'play', button: 'Open Play page'});
      steps.push({id: 'name', title: 'Your name', done: !!s.name, detail: s.name ? '"' + s.name + '". Not checked, not protected by a password.' : 'Optional. Set an online ID in Settings. It is not checked and has no password.', page: 'settings', button: 'Open Settings'});
      steps.push({id: 'check', title: 'Check the server', done: !!play.checked_at, detail: 'Opens a short connection and asks who is there. It does not start a game.', page: 'play', button: 'Open Play page'});
    }
    if (hosting(s.mode)) {
      const bind = host.address || s.host_address || '127.0.0.1:36100', local = localBind(bind);
      steps.push({id: 'listen', title: 'Listen address', done: true, detail: bind + (local ? '. Friends cannot reach it.' : '.'), page: 'host', button: 'Open Host page'});
      steps.push({id: 'running', title: 'Host running', done: !!host.running, detail: host.running ? 'Running on ' + host.address + '.' : 'Not running. Start it on the Host page.', page: 'host', button: 'Open Host page'});
      const shared = !!host.running && !!host.address && !localBind(host.address);
      steps.push({id: 'share', title: 'Address to give friends', done: shared, detail: shared ? 'Friends on your network type ' + host.address + '.' : 'Listen on a non-loopback address to let friends connect.', page: 'host', button: 'Open Host page'});
    }
    return steps;
  }
  // Find nearby servers. The list comes from the network, so every row is cleaned and the count capped again here.
  const LAN_MAX = 16;
  // The port typed in a "host:port" box, or 0 when there is none or it is out of range (the app then uses the saved server's port, else 36100).
  function lanPortFrom(value) {
    const match = /^(?:\[[^\]]*\]|[^:\s]*):(\d{1,5})$/.exec(String(value == null ? '' : value).trim());
    if (!match) return 0;
    const port = Number(match[1]);
    return port >= 1 && port <= 65535 ? port : 0;
  }
  // The rows shown for a search answer: address, and the words after it. Pure, so it can be tested.
  function lanRows(list) {
    const rows = [];
    for (const e of Array.isArray(list) ? list : []) {
      if (rows.length >= LAN_MAX) break;
      if (!e || typeof e.address !== 'string' || !clean(e.address)) continue;
      const players = Number.isFinite(e.players) && e.players >= 0 ? Math.floor(e.players) : null, version = clean(e.version).slice(0, 12);
      const words = [clean(e.name).slice(0, 24) || 'unnamed server', players === null ? '' : players + (players === 1 ? ' player' : ' players'), version ? 'version ' + version : ''].filter(Boolean);
      rows.push({address: clean(e.address).slice(0, 64), label: words.join(' \u00b7 ')});
    }
    return rows;
  }
  // What to say under the button. `asked` is true once a search finished since the last settings change.
  function lanNote(asked, count, play = true) {
    if (!asked) return '';
    if (count === 0) return 'No server answered. Only servers on this network that have discovery turned on reply, and a broadcast does not cross a router. You can still type an address yourself.';
    const use = play ? 'Use fills the Game server box; nothing is saved until you press Save & check server.' : 'Use fills the address box. Nothing is saved.';
    return count + (count === 1 ? ' server answered. ' : ' servers answered. ') + use + ' Names and counts are what each server says about itself and are not verified.';
  }
  // The connection doctor's answer, as the page shows it. Every word comes from the app's own Go side, but it is still
  // cleaned and bounded here, and a result the page does not know is shown as "could not tell", never as OK.
  const DOCTOR_WORDS = {pass: ['\u2713 OK', 'tone-good'], warn: ['! Check', 'tone-warn'], fail: ['\u2715 Problem', 'tone-alert'], unknown: ['? Could not tell', ''], skipped: ['\u2013 Not tried', '']};
  function doctorWord(result) { return Object.prototype.hasOwnProperty.call(DOCTOR_WORDS, result) ? DOCTOR_WORDS[result] : DOCTOR_WORDS.unknown; }
  function doctorSteps(d) {
    const steps = d && Array.isArray(d.steps) ? d.steps : [];
    return steps.slice(0, 8).filter(s => s && typeof s.title === 'string').map(s => ({
      title: clean(s.title).slice(0, 80),
      result: Object.prototype.hasOwnProperty.call(DOCTOR_WORDS, s.result) ? s.result : 'unknown',
      detail: clean(s.detail).slice(0, 1200),
      advice: (Array.isArray(s.advice) ? s.advice : []).slice(0, 6).map(a => clean(a).slice(0, 600)).filter(Boolean)
    }));
  }
  // What to say above the checklist: before a run, while it runs, after it, or why it could not run.
  function doctorNote(d, running, server) {
    if (running) return 'Checking ' + clean(server) + '. This takes up to about 15 seconds.';
    if (d && d.error) return clean(d.error);
    if (d) return clean(d.summary) || 'The doctor finished.';
    if (!server) return 'Save a game server address first. The doctor checks the saved game server, not a status URL.';
    return 'Not run yet. It checks the saved game server, ' + clean(server) + '.';
  }
  async function responseBytes(response, limit) {
    const declared = Number(response.headers.get('Content-Length'));
    if (declared > limit) throw new Error('The response exceeds its size limit.');
    const reader = response.body && response.body.getReader();
    if (!reader) { const b = new Uint8Array(await response.arrayBuffer()); if (b.length > limit) throw new Error('The response exceeds its size limit.'); return b; }
    const chunks = []; let length = 0;
    try {
      for (;;) { const part = await reader.read(); if (part.done) break; length += part.value.length; if (length > limit) throw new Error('The response exceeds its size limit.'); chunks.push(part.value); }
    } catch (error) { await reader.cancel().catch(() => {}); throw error; }
    finally { reader.releaseLock(); }
    const bytes = new Uint8Array(length); let offset = 0;
    for (const chunk of chunks) { bytes.set(chunk, offset); offset += chunk.length; }
    return bytes;
  }
  function makeAPI(token, fetcher, windowKey = '') {
    async function request(path, body, binary = false) {
      if (path !== '/api/state' && !ROUTES.has(path) || path === '/api/state' && body !== undefined) throw new Error('Unsupported local action.');
      const controller = new AbortController();
      const deadline = setTimeout(() => controller.abort(), path === '/api/servers/check-all' ? CHECK_ALL_MS : 30000);
      try {
        const headers = {Authorization: 'Bearer ' + token};
        if (windowKey) headers[WINDOW_HEADER] = windowKey;
        const options = {method: body === undefined ? 'GET' : 'POST', headers, cache: 'no-store', credentials: 'omit', redirect: 'error', referrerPolicy: 'no-referrer', signal: controller.signal};
        if (body !== undefined) { headers['Content-Type'] = 'application/json'; options.body = JSON.stringify(body); }
        const response = await fetcher(path, options);
        if (binary && response.ok && (response.headers.get('Content-Type') || '').split(';')[0] !== 'application/octet-stream') throw new Error('The app did not return an encrypted backup.');
        const bytes = await responseBytes(response, binary && response.ok ? MAX_ARCHIVE : MAX_JSON);
        if (!response.ok) {
          let message = 'Local request failed (HTTP ' + response.status + ').';
          try { const problem = JSON.parse(new TextDecoder('utf-8', {fatal: true}).decode(bytes)); if (typeof problem.error === 'string') { message = clean(problem.error).split(token).join('[redacted]'); if (windowKey) message = message.split(windowKey).join('[redacted]'); } } catch {}
          const error = new Error(response.status === 401 ? 'Your private app session expired. Relaunch the app to open a new session.' : message);
          error.status = response.status; throw error;
        }
        if (binary && (bytes.length < 52 || new TextDecoder().decode(bytes.subarray(0, 8)) !== 'RPSNBAK1')) throw new Error('The app did not return a supported encrypted backup.');
        return binary ? bytes : JSON.parse(new TextDecoder('utf-8', {fatal: true}).decode(bytes));
      } catch (error) { if (controller.signal.aborted) throw new Error('The local action timed out. Refresh to check its outcome before retrying.'); throw error; }
      finally { clearTimeout(deadline); }
    }
    return {state: () => request('/api/state'), post: (path, body = {}) => request(path, body), recent: body => request('/api/recent', body), export: passphrase => request('/api/profile/export', {passphrase}, true)};
  }
  // The line to give a game, from a server address and an optional online ID, or '' when the address is not a plain host name or
  // address and port: such an address is never put in a line meant for a shell. The app never runs the line.
  const plainServer = s => /^[A-Za-z0-9._:\[\]-]+$/.test(s);
  const plainName = s => /^[A-Za-z0-9_-]{3,16}$/.test(s);
  function gameLine(server, player) {
    if (typeof server !== 'string' || !plainServer(server) || (player && !plainName(player))) return '';
    return 'PS3_NET_ONLINE=1 PSNR_SERVER=' + server + (player ? ' PS3_NP_ONLINE_ID=' + player : '');
  }
  // The banner for a notice the server sent during the last check, such as a restart warning, or '' for none. The text
  // is the server's and is only ever set as text. A stop time already past says so instead of a time.
  function noticeLine(notice, now) {
    if (!notice || typeof notice.text !== 'string' || !notice.text) return '';
    const line = 'Message from the server: ' + notice.text;
    const at = Number(notice.stops_at);
    if (!(at > 0)) return line;
    return line + (at <= now ? ' (its stop time has passed)' : ' (stopping about ' + new Date(at).toLocaleTimeString() + ')');
  }
  // Custom colours: eight named slots per mode, #rrggbb only. The contrast sums are the status page's (server/status.js)
  // and config.Contrast in Go; a text slot below 4.5:1 on the background or the surface gets a written warning.
  const COLOUR_SLOTS = ['background', 'surface', 'text', 'muted', 'accent', 'good', 'warn', 'bad'];
  const COLOUR_MODES = ['dark', 'light'];
  const MIN_CONTRAST = 4.5;
  const validColour = value => typeof value === 'string' && /^#[0-9a-fA-F]{6}$/.test(value);
  function contrast(a, b) {
    const luminance = colour => {
      const channels = colour.slice(1).match(/../g).map(x => parseInt(x, 16) / 255)
        .map(x => x <= .04045 ? x / 12.92 : ((x + .055) / 1.055) ** 2.4);
      return channels[0] * .2126 + channels[1] * .7152 + channels[2] * .0722;
    };
    const x = luminance(a), y = luminance(b);
    return (Math.max(x, y) + .05) / (Math.min(x, y) + .05);
  }
  // One mode's colours with every slot filled: a valid value in lower case, else the default for that slot.
  function colourSet(values, defaults) {
    const out = {};
    for (const slot of COLOUR_SLOTS) out[slot] = validColour(values && values[slot]) ? values[slot].toLowerCase() : defaults[slot];
    return out;
  }
  // The written warnings for one mode: slots that are not #rrggbb (the default is used), then text pairs below 4.5:1.
  function colourWarnings(values, defaults) {
    const lines = [];
    for (const slot of COLOUR_SLOTS) if (!validColour(values && values[slot])) lines.push(slot + ' is not #rrggbb; the default ' + defaults[slot] + ' is used.');
    const set = colourSet(values, defaults);
    for (const slot of COLOUR_SLOTS.slice(2)) for (const ground of ['background', 'surface']) {
      const ratio = contrast(set[slot], set[ground]);
      if (ratio < MIN_CONTRAST) lines.push(slot + ' on ' + ground + ' is ' + (Math.floor(ratio * 10) / 10).toFixed(1) + ':1, below 4.5:1; it may be hard to read.');
    }
    return lines;
  }
  // a mixed toward b by t (0 to 1), as #rrggbb.
  function mixColour(a, b, t) {
    const channel = (c, i) => parseInt(c.slice(1 + 2 * i, 3 + 2 * i), 16);
    return '#' + [0, 1, 2].map(i => Math.round(channel(a, i) + (channel(b, i) - channel(a, i)) * t).toString(16).padStart(2, '0')).join('');
  }
  // The page's CSS variables each slot sets. Headings (--strong) follow text, small labels (--detail) muted, alerts bad;
  // hover follows surface, moved a little toward text. --frame and --line are not slots and always keep the preset.
  const COLOUR_DERIVED = {background: ['--page'], surface: ['--panel', '--hover'], text: ['--text', '--strong'], muted: ['--muted', '--detail'],
    accent: ['--accent'], good: ['--good'], warn: ['--warn'], bad: ['--bad', '--alert']};
  // The CSS variables to set for one mode's colours: only those derived from a slot that differs from the default, so
  // every other variable keeps the stylesheet's exact preset value. null when no slot differs.
  function colourVars(values, defaults) {
    const set = colourSet(values, defaults), out = {};
    const value = {'--page': set.background, '--panel': set.surface, '--hover': mixColour(set.surface, set.text, .12), '--text': set.text, '--strong': set.text,
      '--muted': set.muted, '--detail': set.muted, '--accent': set.accent, '--good': set.good, '--warn': set.warn, '--bad': set.bad, '--alert': set.bad};
    for (const slot of COLOUR_SLOTS) if (set[slot] !== defaults[slot]) for (const name of COLOUR_DERIVED[slot]) out[name] = value[name];
    return Object.keys(out).length ? out : null;
  }
  // The text a player copies to move colours: small JSON with both modes, every slot filled.
  function exportColours(dark, light, defaults) {
    return JSON.stringify({open_net_colours: 1, dark: colourSet(dark, defaults.dark), light: colourSet(light, defaults.light)}, null, 1);
  }
  // Reads pasted colours. A mode or slot that is missing or not #rrggbb takes the default and is named in fellBack.
  function importColours(text, defaults) {
    if (typeof text !== 'string' || text.length > 4096) throw new Error('Paste the exported colours (at most 4096 characters).');
    let value;
    try { value = JSON.parse(text); } catch { throw new Error('This is not exported colours: it is not JSON.'); }
    if (!value || typeof value !== 'object' || Array.isArray(value) || value.open_net_colours !== 1) throw new Error('This is not exported colours: open_net_colours 1 is missing.');
    const out = {fellBack: []};
    for (const mode of COLOUR_MODES) {
      const present = value[mode] && typeof value[mode] === 'object' && !Array.isArray(value[mode]), given = present ? value[mode] : {};
      out[mode] = colourSet(given, defaults[mode]);
      if (!present) { out.fellBack.push('all of ' + mode); continue; }
      for (const slot of COLOUR_SLOTS) if (!validColour(given[slot])) out.fellBack.push(mode + ' ' + slot);
    }
    return out;
  }
  // Only an explicit endpoint can be handed to another app. Reject user info, URL
  // delimiters, alternate numeric IPv4 spellings and missing or ambiguous ports.
  function partnerAddress(value, ipv6) {
    if (typeof value !== 'string' || value.length > 260 || /\s/.test(value)) return false;
    const parts = /^([a-z0-9.-]+|\[[a-f0-9:.]+\]):([1-9]\d{0,4})$/i.exec(value);
    if (!parts || Number(parts[2]) > 65535) return false;
    const host = parts[1];
    if (host.startsWith('[')) {
      if (!ipv6) return false;
      try { return new URL('ws://' + value).hostname !== '[::]'; } catch { return false; }
    }
    if (host.length > 253 || host === '0.0.0.0' || host.split('.').some(label =>
      !/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/i.test(label))) return false;
    try { return new URL('ws://' + value).hostname === host.toLowerCase(); } catch { return false; }
  }
  function recompOptions(address, ps3) {
    if (!partnerAddress(address, false)) return '';
    return (ps3 ? 'PS3_NET_ONLINE=1 ' : '') + 'PSNR_SERVER=' + address + ' %command%';
  }
  // Match the official room URL or construct a launcher target. Leave credentials
  // and slot selection with the client. No supplied URL becomes a custom scheme.
  function archipelagoTarget(address, game) {
    if (typeof address !== 'string' || typeof game !== 'string') return null;
    if (/^https:\/\/archipelago\.gg\/room\/[A-Za-z0-9_-]{22}$/.test(address)) {
      return game ? null : {room: true, href: address};
    }
    if (!partnerAddress(address, true) || game.length > 128 || game !== game.trim() ||
        game !== clean(game) || /[\r\n\t]/.test(game)) return null;
    try {
      return {room: false, href: game ? 'archipelago://' + address + '?game=' + encodeURIComponent(game) : ''};
    } catch { return null; }
  }
  // A catalog ID is one literal argument. Never turn a pasted link into an
  // install/uninstall command, a path, extra switches or a server setting.
  function catalogID(value) {
    if (typeof value !== 'string') return '';
    const match = /^(?:recomplauncher:\/\/(?:game|launch)\/)?([a-z0-9][a-z0-9-]{0,79})$/i.exec(value);
    return match ? match[1] : '';
  }
  const flatpakID = 'com.recomplauncher.RecompLauncher';
  function launcherArgs(id, flatpak) {
    const game = catalogID(id);
    if (!game) throw new Error('Enter a RecompLauncher catalog ID (1–80 letters, numbers or dashes, starting with a letter or number).');
    return flatpak ? ['run', flatpakID, '--play', game] : ['--play', game];
  }
  // Presets use the normal checked program + argument list. Recognise only
  // launcher-shaped entries. Preserve custom programs and extra arguments verbatim.
  function savedLauncher(game) {
    const args = game?.args, file = game?.program?.split(/[\\/]/).pop() || '';
    if (!Array.isArray(args)) return null;
    const flatpak = /^flatpak$/i.test(file) && args.length === 4 && args[0] === 'run' && args[1] === flatpakID;
    if (!flatpak && !(args.length === 2 && /^recomp[-_ ]?launcher(?:[._ -].*)?$/i.test(file))) return null;
    const id = args[args.length - 1];
    if (args[args.length - 2] !== '--play' || !id || catalogID(id) !== id) return null;
    return {mode: flatpak ? 'flatpak' : 'recomp', id};
  }
  const exported = {inviteLinkNote, catalogID, launcherArgs, savedLauncher, archipelagoTarget, recompOptions, noticeLine, filterRooms, buildWords, displayName, memberLabels, homeCard, recentKeys, copyAddressNote, copyAddressLabel, statusWord, hostWord, statusTone, pingWord, pingTone, gameLine, MAX_ARCHIVE, SESSION_KEY, personal, hosting, ageWords, historyLine, historySpark, historySparkLabel, historyAge, historyClearWords, setupSteps, roomsNote, failureHints, copyText, lanPortFrom, lanRows, lanNote, inviteKind, inviteLoopbackOnly, inviteWanted, statusUptime, statusSummary, statusRows, statusKey, readGuard, clean, fragmentToken, takeToken, openSession, windowKeyOf, windowOnlyNote, WINDOW_HEADER, WINDOW_ONLY_NOTE, catalogBody, base64, clientAddress, localBind, selectedRelay, responseBytes, makeAPI, serverFormBody, doctorWord, doctorSteps, doctorNote, addOfferFields, addOfferNote, addOfferElsewhere, LINK_REFUSED, joinOfferFields, joinOfferNote, joinLaunchNote, joinOfferElsewhere, linkedRoomWords, linkedRoomPendingWords, linkedRoomState, doctorGate, doctorLabel, COLOUR_SLOTS, COLOUR_DERIVED, validColour, contrast, colourSet, colourWarnings, mixColour, colourVars, exportColours, importColours, joinPlayGames, joinPlayChoice, joinPlayProblem, joinPlayWait, playConfirmText, ALLOW_SHARED_OPTION, playStarts, playBody, playTitle, playRoom, gameFormBody};
  if (typeof module !== 'undefined' && module.exports) module.exports = exported;
  if (typeof document === 'undefined') return;

  const $ = id => document.getElementById(id);
  // Write only when the text changes, so a poll that finds nothing new leaves selections and live regions alone.
  const text = (id, value) => { const target = $(id), next = clean(value); if (target.textContent !== next) target.textContent = next; };
  // The poll re-renders every 4 s: assign only on change, because even an unchanged attribute write is a DOM mutation.
  const show = (id, visible) => { const target = typeof id === 'string' ? $(id) : id; if (target.hidden === !!visible) target.hidden = !visible; };
  const tone = (id, value) => { const target = $(id); if (target.className !== value) target.className = value; };
  const off = (target, disabled) => { const button = typeof target === 'string' ? $(target) : target; if (button.disabled !== !!disabled) button.disabled = !!disabled; };
  const stamp = ms => ms ? new Date(ms).toLocaleString() : 'Not checked';
  // One time format: a time is shown relative ("2 min ago"), with the full local date and time as its title.
  const titled = (target, ms) => {
    const e = typeof target === 'string' ? $(target) : target, value = ms ? stamp(ms) : null;
    if (e.getAttribute('title') !== value) { if (value === null) e.removeAttribute('title'); else e.setAttribute('title', value); }
  };
  // A relative time inside a row that is not redrawn on every poll; renderAges keeps its words current.
  function ago(ms, prefix = '') {
    const span = node('span', prefix + ageWords(ms, Date.now()));
    span.dataset.at = String(ms); span.dataset.prefix = prefix; titled(span, ms);
    return span;
  }
  function renderAges() {
    const now = Date.now();
    for (const span of document.querySelectorAll('[data-at]')) { const next = span.dataset.prefix + ageWords(Number(span.dataset.at), now); if (span.textContent !== next) span.textContent = next; }
  }
  const node = (tag, value, className) => { const n = document.createElement(tag); if (value !== undefined) n.textContent = clean(value); if (className) n.className = className; return n; };
  // A room's members as one element holding one element per member, separated by commas, so a name cannot forge a neighbour.
  const memberList = (tag, room, className) => {
    const list = node(tag, undefined, className);
    memberLabels(room).forEach((m, i) => {
      if (i) list.append(node('span', ', '));
      const member = node('span', undefined, 'member');
      member.append(node('span', m.name, 'member-name'));
      if (m.mark) member.append(node('span', ' ' + m.mark, 'member-mark'));
      else if (m.tag) member.append(node('span', ' ' + m.tag, 'member-tag'));
      list.append(member);
    });
    return list;
  };
  let state, api, currentPage = 'home', busy = false, reading = false, authenticated = false, stopped = false;
  let settingsDirty = false, playDirty = false, hostDirty = false, rawCatalog = '', catalogSequence = 0;
  let lanAsked = false, lanMessage = '', lanSearching = false, lanConfirming = false, lanShown = '', historyConfirming = false;
  let friendsKey = '', trophiesKey = '', playKey = '', serversKey = '', gamesKey = '', gameServerKey = '', setupKey = '', setupLeft = false;
  const generations = readGuard();
  function message(value, error = false) { const id = error ? 'error' : 'notice'; text(id, value); show(id, !!value); if (!error) show('error', false); }
  function fail(error) {
    if (error.status === 401) { authenticated = false; try { sessionStorage.removeItem(SESSION_KEY); } catch {} }
    if ($('wizard').open) text('wizard-error', error.message || 'The action could not finish.');
    message(error.message || 'The action could not finish. Refresh to check its outcome.', true);
    if (error.status === 401) text('bridge-state', 'Private session unavailable');
  }
  // A button can be set twice in one pass ([data-mutates] first, then its own rule), so collect the final values and
  // write each once.
  function controls() {
    const want = new Map();
    controlStates((target, disabled) => want.set(typeof target === 'string' ? $(target) : target, !!disabled));
    for (const [button, disabled] of want) off(button, disabled);
  }
  function controlStates(off) {
    const blocked = busy || !authenticated || stopped || !state;
    for (const button of document.querySelectorAll('[data-mutates]')) off(button, blocked);
    for (const button of document.querySelectorAll('form button[type="submit"]')) off(button, blocked);
    off('refresh-state', busy || reading || !authenticated || stopped);
    if ($('content').getAttribute('aria-busy') !== String(busy)) $('content').setAttribute('aria-busy', String(busy));
    if (!state) return;
    const profile = !!state.profile, friendReady = profile && !!state.settings.social_origin && personal(state.settings.mode);
    off('grant-start', blocked || !profile || !state.profile.titles || !state.profile.titles.length);
    off('grant-revoke', blocked || !state.grant.active);
    off($('catalog-form').querySelector('button'), blocked || !profile || !rawCatalog);
    off('friends-refresh', blocked || !friendReady);
    off('friend-register', blocked || !friendReady);
    off($('friend-request-form').querySelector('button'), blocked || !friendReady);
    for (const button of $('friend-groups').querySelectorAll('button')) off(button, blocked || !friendReady);
    off($('export-form').querySelector('button'), blocked || !profile);
    off($('restore-form').querySelector('button'), blocked || profile);
    off('host-start', blocked || state.host.running || !state.host.available);
    off('host-stop', blocked || !state.host.running);
    show('overview-host-stop', state.host.running); off('overview-host-stop', blocked || !state.host.running);
    if (currentPage === 'game') {
      const game = activeGame(), missing = !gameServer(game);
      off('game-play', blocked || missing);
      for (const id of ['doctor-run', 'game-check', 'game-fill-play']) off(id, blocked || missing);
      off('game-pick', blocked || editingHere() || !savedServers().entries.length || (missing && editingGame === game?.name));
      off('game-list', blocked || missing || editingHere());
      off('game-set-id', blocked || missing);
    } else if (currentPage === 'server') {
      off('doctor-run', blocked || !activeServer());
    } else {
      off('doctor-run', blocked || !state.settings.server || playDirty);
      // Both typing and opening a room link can change the title on Play.
      if (currentPage === 'play') renderDoctor();
    }
    text('doctor-dirty', doctorGate(playDirty, state.settings.server)); show('doctor-dirty', currentPage === 'play' && playDirty);
    off('use-host', blocked || state.settings.mode !== 'both' || !state.host.running);
  }
  async function action(fn, success) {
    if (busy || !authenticated || stopped || !state) return;
    generations.invalidate(); // A later action outranks any outstanding local GET.
    busy = true; controls(); show('error', false); show('notice', false);
    try { const next = await fn(); if (next && next.settings) render(next); if (success && next != null) message(success); }
    catch (error) { fail(error); }
    finally { busy = false; controls(); }
  }
  function confirm(title, description, accept = 'Continue') {
    text('confirm-title', title); text('confirm-description', description); text('confirm-accept', accept);
    const dialog = $('confirm-dialog'); dialog.returnValue = 'cancel';
    return new Promise(resolve => {
      // The buttons close the dialog themselves, so the answer never depends on form submission (the page's CSP has form-action 'none').
      const buttons = [...dialog.querySelectorAll('button[value]')], answer = event => { event.preventDefault(); dialog.close(event.currentTarget.value); };
      for (const button of buttons) button.addEventListener('click', answer);
      dialog.addEventListener('close', () => { for (const button of buttons) button.removeEventListener('click', answer); resolve(dialog.returnValue === 'accept'); }, {once: true});
      dialog.showModal();
    });
  }
  // Search has its own Tab stop. All the buttons and the glossary summary share one more.
  const nav = $('navigation'), search = $('nav-search'), home = $('nav-home');
  const narrow = matchMedia('(max-width: 719px)');
  let selected = null, tabStop = null, sidebarGames = '', sidebarServers = '';
  function navItems() {
    return [...nav.querySelectorAll('button, summary')].filter(b => !b.disabled && !nav.contains(b.closest('[hidden]')));
  }
  function setTabStop(button) {
    if (tabStop) tabStop.tabIndex = -1;
    tabStop = button;
    button.tabIndex = 0;
  }
  function moveTo(button) {
    setTabStop(button);
    button.focus();
  }
  function syncNavigation() {
    const items = navItems(), page = items.find(b => b.dataset.page === currentPage);
    const current = (items.includes(selected) || currentPage === 'game' || currentPage === 'server') ? selected : page;
    const homeButton = home.querySelector('button');
    if (!nav.contains(homeButton)) {
      if (currentPage === 'home') homeButton.setAttribute('aria-current', 'page');
      else homeButton.removeAttribute('aria-current');
    }
    if (!items.includes(tabStop)) tabStop = items.includes(current) ? current : items[0];
    for (const b of nav.querySelectorAll('button, summary')) {
      const index = b === tabStop ? 0 : -1;
      if (b.tabIndex !== index) b.tabIndex = index;
      const marked = b.getAttribute('aria-current') === 'page';
      if (b === current && !marked) b.setAttribute('aria-current', 'page');
      if (b !== current && marked) b.removeAttribute('aria-current');
    }
    const group = current && current.dataset.group;
    text('sidebar-toggle', $('pages').hidden ? '‹ Back to page' : group ? '‹ ' + group : '≡ Menu');
  }
  function sidebarScreen(open) {
    const list = narrow.matches && open;
    show('sidebar-toggle', narrow.matches);
    $('sidebar-toggle').setAttribute('aria-expanded', String(list));
    show('sidebar', !narrow.matches || list);
    show('pages', !list);
    syncNavigation();
  }
  function focusPage() {
    const title = $('page-' + currentPage).querySelector('h1');
    title.tabIndex = -1;
    title.focus();
  }
  function showPage(page) {
    if (!state) return;
    if (['play', 'game', 'games', 'server', 'servers', 'addserver', 'trophies', 'friends', 'profile'].includes(page) && !personal(state.settings.mode)) page = 'home';
    if (page === 'host' && !hosting(state.settings.mode)) page = 'home';
    if (page === 'game' && !activeGame()) page = 'play';
    if (page === 'server' && !activeServer()) page = 'servers';
    if (currentPage === 'game' && page !== 'game') leaveGame();
    if (currentPage === 'server' && page !== 'server') serverKey = '';
    currentPage = page;
    filterSidebar();
    placePanels();
    if (page === 'game') renderGamePage();
    if (page === 'server') renderServerPage();
    for (const section of document.querySelectorAll('.page')) show(section, section.id === 'page-' + page);
    renderDoctor(); renderInvite(); renderHostStatus();
  }
  function navigate(page, focus = true, item = null) {
    showPage(page);
    selected = tabStop = item;
    sidebarScreen(false);
    controls();
    if (focus) focusPage();
  }
  // Reuse the original controls and listeners. Never detach a focused
  // control during a refresh when its destination has not changed.
  function place(id, slot) {
    if ($(id).parentNode !== $(slot)) $(slot).append($(id));
  }
  function placePanels() {
    const page = currentPage, add = page === 'addserver';
    const doctorPage = page === 'server' || page === 'game' ? page : 'play';
    place('doctor-panel', doctorPage + '-doctor');
    for (const name of ['game', 'server', 'play']) show('doctor-' + name + '-help', name === doctorPage);
    place('servers-actions', page === 'servers' ? 'servers-list-slot' : 'play-list-slot');
    const edit = page === 'server' && editingServer && JSON.stringify(editingServer) === serverKey;
    place('server-editor', add ? 'addserver-editor' : edit ? 'server-page-editor' : 'play-server-editor');
    show('server-preview', add);
    if (!add) show('preview-result', false);
    show('server-edit-cancel', add || !!editingServer || !$('servers-link-note').hidden);
    const joinGame = page === 'game' && gameHasInvite(activeGame());
    place('play-join', joinGame ? 'game-link-slot' : 'play-link-slot');
    placeLan();
  }
  function placeLan() {
    const slot = wizardScreen === 'server' ? 'wizard-lan' : currentPage === 'addserver' ? 'addserver-lan' : 'play-lan';
    if ($('lan-panel').parentNode !== $(slot)) {
      lanConfirming = false;
      lanMessage = '';
      lanShown = '';
      place('lan-panel', slot);
      renderLan();
    }
  }
  // The next visible name (or Add at the end of a list) takes focus after a confirmed removal.
  function afterRemove(next, list, key, add) {
    const rows = [...list.children], index = rows.findIndex(li => li.firstChild.dataset.item === key);
    render(next);
    if (!['play', 'servers'].includes(currentPage) || index < 0) return;
    const following = [...list.children].slice(index).find(li => !li.hidden);
    sidebarScreen(true);
    moveTo(following ? following.firstChild : add);
  }
  // The short sidebar lists (design decision 9). An item's time is the newest of: when it was last opened, added or (a
  // game) started, from the app's recent.json and this session; and, for a server, its last saved check. The app records
  // an opened page with /api/recent, which changes no list and contacts nothing.
  const SHORT_LIST = 4, opened = new Map();
  const itemKey = (group, e) => group === 'Games' ? e.name : JSON.stringify(ref(e));
  function recentTime(group, e) {
    const recent = state && state.recent || {}, at = opened.get(group + '\n' + itemKey(group, e)) || 0;
    if (group === 'Games') return Math.max(at, Number((recent.games || {})[e.name]) || 0);
    const saved = (recent.servers || []).find(s => s.server === e.server && (s.status_url || '') === (e.status_url || ''));
    return Math.max(at, saved ? Number(saved.at) || 0 : 0, Number(e.check && e.check.checked_at) || 0);
  }
  // The keys of the `size` most recent items, newest first. Equal times put the later saved item first, so a new item
  // counts as recent. The active item is always kept: it takes the last place when it is not already among them.
  function recentKeys(keys, times, active = null, size = keys.length) {
    const top = keys.map((key, i) => i).sort((a, b) => times[b] - times[a] || b - a).map(i => keys[i]).slice(0, size);
    if (active !== null && size > 0 && keys.includes(active) && !top.includes(active)) top[top.length - 1] = active;
    return top;
  }
  const recentList = (group, entries, size = entries.length, active = null) =>
    recentKeys(entries.map(e => itemKey(group, e)), entries.map(e => recentTime(group, e)), active, size);
  // Opening a saved game or server makes it recent now, here and in recent.json. A refused or failed record only loses
  // the hint, so it is not reported.
  function noteRecent(group, key) {
    opened.set(group + '\n' + key, Date.now());
    const body = group === 'Games' ? {game: key} : JSON.parse(key);
    try { Promise.resolve(api.recent(body)).catch(() => {}); } catch {}
  }
  function allLink(id, word, count) {
    show(id, count > SHORT_LIST);
    text(id, 'All ' + word + ' (' + count + ') ›');
    const label = 'All ' + word + ', ' + count + ' saved';
    if ($(id).getAttribute('aria-label') !== label) $(id).setAttribute('aria-label', label);
  }
  // With no search the sidebar shows each list's short part; a search covers every saved item.
  function filterSidebar() {
    const query = search.value.trim().toLowerCase(), player = !!state && personal(state.settings.mode);
    const gameList = player ? savedGames().entries : [], serverList = player ? savedServers().entries : [];
    const short = {
      Games: new Set(recentList('Games', gameList, SHORT_LIST, currentPage === 'game' ? gameName : null)),
      Servers: new Set(recentList('Servers', serverList, SHORT_LIST, currentPage === 'server' ? serverKey : null))
    };
    let matches = 0;
    for (const button of nav.querySelectorAll('[data-name]')) {
      const hide = query ? !button.dataset.name.toLowerCase().includes(query) : !short[button.dataset.group].has(button.dataset.item);
      if (button.parentNode.hidden !== hide) button.parentNode.hidden = hide;
      if (!hide) matches++;
    }
    text('nav-matches', query ? matches + (matches === 1 ? ' match' : ' matches') : '');
    allLink('nav-all-games', 'games', gameList.length);
    allLink('nav-all-servers', 'servers', serverList.length);
    syncNavigation();
  }
  // A list page's own search: by the words each row keeps in data-find.
  function filterList(list, input, note) {
    const query = $(input).value.trim().toLowerCase();
    let matches = 0;
    for (const li of $(list).children) {
      const hide = !!query && !li.dataset.find.includes(query);
      show(li, !hide);
      if (!hide) matches++;
    }
    text(note, query ? matches + (matches === 1 ? ' match' : ' matches') : '');
  }
  // The Games list page: every saved game, most recent first or by name, with its own search.
  let gamesPageKey = '';
  function renderGamesPage() {
    const list = savedGames(), entries = list.entries || [];
    text('games-total', entries.length + ' of ' + (list.max || 64));
    show('games-none', !entries.length && !list.error);
    const order = $('games-sort').value === 'name' ? [...entries].sort((a, b) => a.name.localeCompare(b.name)) :
      recentList('Games', entries).map(name => entries.find(e => e.name === name));
    const rows = order.map(e => [e.name, e.server_name || '', ...gameMark(e)]), key = JSON.stringify(rows);
    if (key !== gamesPageKey) {
      gamesPageKey = key;
      const active = document.activeElement, kept = $('games-list').contains(active) ? active.dataset.item : null;
      $('games-list').replaceChildren(...rows.map(([name, server, mark, words, tone]) => {
        const li = node('li'), open = node('button', clean(name), 'game-open');
        open.type = 'button'; open.dataset.item = name;
        open.setAttribute('aria-label', clean(name) + ', ' + (server ? 'server ' + clean(server) + ', ' : '') + words);
        open.addEventListener('click', () => openGame(name));
        li.dataset.find = (name + ' ' + server).toLowerCase();
        li.append(open, node('span', ' ' + (server ? clean(server) : 'Server removed') + ' · ', 'muted'), node('span', mark, tone));
        return li;
      }));
      const again = kept && [...$('games-list').querySelectorAll('button')].find(b => b.dataset.item === kept);
      if (again) again.focus();
    }
    filterList('games-list', 'games-search', 'games-matches');
  }
  function gameMark(game) {
    if (!game.server_name) return ['✕ server removed', 'server removed', 'tone-alert'];
    return game.program ? ['▶ ready', 'ready to play', 'tone-good'] : ['! no program', 'no program', 'tone-warn'];
  }
  // How many public rooms a server lists, from its saved check or its watched room feed, whichever is newer; null when
  // neither says (no answer, no room list, or a feed that holds only part of the list).
  function serverRoomCount(server) {
    const check = server.check || {}, feed = (state.partners || []).find(f => sameTarget(server, f.server, f.status_url || ''));
    const counts = [];
    if (check.status === 'reachable' && !check.no_room_list && Number.isInteger(check.rooms)) counts.push([check.checked_at || 0, check.rooms]);
    if (feed && feed.status === 'reachable' && !feed.more && Array.isArray(feed.rooms)) counts.push([feed.checked_at || 0, feed.rooms.length]);
    const newest = counts.sort((a, b) => b[0] - a[0])[0];
    return newest ? newest[1] : null;
  }
  // The sidebar's words for a server: its last check and, when known, how many rooms it lists. The time is on its page.
  function serverMark(server) {
    const status = server.check.status, rooms = status === 'reachable' ? serverRoomCount(server) : null;
    const count = rooms === null ? '' : rooms + (rooms === 1 ? ' room' : ' rooms');
    const [mark, words] = status === 'reachable' ? ['✓ Answers', 'server answers'] :
      status === 'unavailable' ? ['✕ No answer', 'no answer'] : ['– Not checked', 'not checked'];
    const extra = count ? ' · ' + count : server.partner ? ' · Watching' : '';
    return [mark + extra, words + (count ? ', ' + count : '') + (server.partner ? ', watching rooms' : ''), statusTone(status)];
  }
  // Keep the same buttons across polls. A row is identified by game name or server address pair.
  function sidebarRows(list, group, entries, mark) {
    const old = new Map([...list.children].map(li => [li.firstChild.dataset.item, li]));
    entries.forEach((entry, index) => {
      const key = group === 'Games' ? entry.name : JSON.stringify(ref(entry));
      const li = old.get(key) || node('li'), button = li.firstChild || node('button');
      old.delete(key);
      const name = clean(entry.name), [symbol, words, tone] = mark(entry);
      const label = name + ', ' + words;
      if (!li.firstChild) {
        button.type = 'button';
        button.dataset.group = group;
        button.dataset.item = key;
        button.addEventListener('click', () => group === 'Games' ? openGame(key) : openServer(key));
        li.append(button);
      }
      if (button.getAttribute('aria-label') !== label) {
        button.dataset.name = name;
        button.setAttribute('aria-label', label);
        const title = node('span', name, 'nav-name');
        if (group === 'Games') {
          const letter = node('span', (Array.from(name)[0] || '?').toUpperCase(), 'nav-letter');
          letter.setAttribute('aria-hidden', 'true');
          title.prepend(letter);
        }
        button.replaceChildren(title, node('span', symbol, 'nav-mark ' + tone));
      }
      if (list.children[index] !== li) list.insertBefore(li, list.children[index] || null);
    });
    for (const li of old.values()) li.remove();
  }
  function renderSidebar() {
    // Keep the glossary and Stop app available on first run and during setup, too.
    const tools = $('nav-tools'), parent = $('workspace').hidden ? $('content') : nav;
    if (tools.parentNode !== parent) parent.append(tools);
    const player = personal(state.settings.mode), running = state.host.running;
    // Host has just Your server and Settings. Home stays reachable beside the brand.
    if ((player || $('workspace').hidden) && home.parentNode !== nav) nav.insertBefore(home, nav.querySelector('[data-page="play"]'));
    if ($('workspace').hidden) {
      $('nav-words').tabIndex = $('words-wizard').tabIndex = $('shutdown').tabIndex = 0;
      return;
    }
    if (!player && home.parentNode !== $('app-header')) {
      $('app-header').append(home);
      home.querySelector('button').tabIndex = 0;
      search.value = '';
    }
    text('nav-host', running ? '● running' : '○ stopped');
    tone('nav-host', running ? 'nav-mark tone-good' : 'nav-mark');
    const hostLabel = running ? 'Your server, running' : 'Your server, stopped';
    if ($('nav-host').parentNode.getAttribute('aria-label') !== hostLabel) $('nav-host').parentNode.setAttribute('aria-label', hostLabel);
    text('nav-reporting', state.grant.active ? 'Reporting for ' + state.grant.title_id : '');
    // The Play tables already compare these lists on each poll.
    // A server's mark also follows its watched room feed.
    const games = player ? gamesKey : '', servers = player ? serversKey + JSON.stringify(savedServers().entries.map(serverMark)) : '';
    if (games !== sidebarGames) sidebarRows($('nav-games'), 'Games', player ? savedGames().entries : [], gameMark);
    if (servers !== sidebarServers) sidebarRows($('nav-servers'), 'Servers', player ? savedServers().entries : [], serverMark);
    sidebarGames = games; sidebarServers = servers;
    if (!player || !nav.contains(selected)) selected = null;
    filterSidebar();
  }
  nav.addEventListener('focusin', event => {
    if (event.target !== tabStop && navItems().includes(event.target)) setTabStop(event.target);
  });
  nav.addEventListener('keydown', event => {
    const items = navItems(), i = items.indexOf(event.target);
    if (i < 0) return;
    const positions = {ArrowUp: Math.max(0, i - 1), ArrowDown: Math.min(items.length - 1, i + 1), Home: 0, End: items.length - 1};
    if (!Object.hasOwn(positions, event.key)) return;
    event.preventDefault();
    moveTo(items[positions[event.key]]);
  });
  search.addEventListener('input', filterSidebar);
  document.addEventListener('keydown', event => {
    if ($('workspace').hidden || event.ctrlKey || event.metaKey || event.altKey || $('confirm-dialog').open || $('wizard').open || $('projects-dialog').open || $('ap-dialog').open || $('rl-dialog').open) return;
    if (event.key === '/' && !event.target.matches('input, textarea, select, [contenteditable]')) {
      event.preventDefault();
      sidebarScreen(true);
      search.focus();
    } else if (event.key === 'Escape' && (event.target === search || nav.contains(event.target))) {
      event.preventDefault();
      search.value = '';
      filterSidebar();
    }
  });
  $('sidebar-toggle').addEventListener('click', () => {
    const open = $('sidebar').hidden;
    sidebarScreen(open);
    if (open) moveTo(tabStop);
    else focusPage();
  });
  narrow.addEventListener('change', () => sidebarScreen($('sidebar').contains(document.activeElement)));
  sidebarScreen(false);
  $('skip').addEventListener('click', event => {
    if ($('workspace').hidden) return;
    event.preventDefault();
    sidebarScreen(false);
    focusPage();
  });
  function bindAdd(button, group, name, editing, reset) {
    button.dataset.group = group;
    button.addEventListener('click', async () => {
      if (editing()) {
        if (!await confirm('Discard this edit?', 'Opening the add form clears the changes you are editing.', 'Discard edit')) return;
        reset();
      }
      navigate(group === 'Servers' ? 'addserver' : 'play', false, button);
      name.focus();
    });
  }
  bindAdd($('add-game'), 'Games', $('game-name'), () => editingGame, resetGameForm);
  bindAdd($('add-server'), 'Servers', $('server-name'), () => editingServer, resetServerForm);
  const settingFields = {theme: 'setting-theme', name: 'setting-name', server: 'setting-server', status_url: 'setting-status-url', social_origin: 'setting-social-origin', social_ca_file: 'setting-social-ca', host_address: 'setting-host-address', host_relay: 'setting-host-relay'};
  function fillSettings(force = false) {
    if (!settingsDirty || force) { for (const [key, id] of Object.entries(settingFields)) { if (key === 'host_relay') $(id).checked = !!state.settings[key]; else $(id).value = state.settings[key] || (key === 'theme' ? 'dark' : ''); } }
    if (!playDirty || force) { $('play-server').value = state.settings.server || ''; $('play-status-url').value = state.settings.status_url || ''; }
    if (!hostDirty || force) { $('host-bind').value = state.settings.host_address || '127.0.0.1:36100'; $('host-relay').checked = !!state.settings.host_relay; }
    text('settings-dirty', settingsDirty ? 'Unsaved edits' : 'Saved');
    syncPicked();
  }
  // Neither first-run flag has a form control. Preserve both across ordinary saves.
  function draftSettings() { const out = {mode: state.settings.mode}; for (const [key, id] of Object.entries(settingFields)) out[key] = key === 'host_relay' ? $(id).checked : $(id).value.trim(); out.setup_done = !!state.settings.setup_done; out.wizard_seen = !!state.settings.wizard_seen; return out; }
  async function saveSettings(next, discard = false) {
    let stop = false;
    if (next.mode === 'play' && state.host.running) { if (!await confirm('Stop your local server?', 'Switching to Play will stop the server this app is hosting. Your separate Play target and local profile are kept.', 'Stop host & switch')) return null; stop = true; }
    const result = await api.post('/api/settings', {...next, stop_host: stop}); lanAsked = false; lanMessage = '';
    if (discard) settingsDirty = playDirty = hostDirty = false;
    return result;
  }
  // What the last check found, in plain words, so an empty list is not mistaken for an empty server. Pure: reads the
  // play snapshot only. Returns '' when there is nothing to add.
  function roomsNote(p) {
    if (!p || p.status !== 'reachable') return '';
    const lines = [];
    if (p.source === 'status_page') {
      if (!(p.rooms || []).length) lines.push(p.titled ? 'The status page lists no public rooms for this title ID.' : 'The status page lists no public rooms.');
      if (p.unlisted > 0) lines.push('The status page counts ' + p.unlisted + (p.unlisted === 1 ? ' unlisted room' : ' unlisted rooms') + ' on this server' + (p.titled ? ', for any title' : '') + ', without names.');
    } else if (!p.titled) {
      lines.push((p.status_fallback ? 'The status URL could not be read, so only the game connection was used. ' : '') + 'The server was reached, but no rooms are listed because no title ID or status URL was set. Set one and check again.');
    } else if (!(p.rooms || []).length) {
      lines.push((p.status_fallback ? 'The status URL could not be read, so only the game connection was used. ' : '') + 'The server was reached and lists no rooms for this title ID.');
    } else if (p.status_fallback) {
      lines.push('The status URL could not be read, so these rooms come from the game connection.');
    }
    return lines.join(' ');
  }
  // Things that may explain a failed check, chosen by the failure kind the backend reports. Wording says "may": the app
  // cannot see why a connection failed, so this is a list of places to look, not a diagnosis.
  function failureHints(p) {
    if (!p || p.status !== 'unavailable') return [];
    const hints = [], kind = ['refused', 'timeout', 'status'].includes(p.kind) ? p.kind : 'other';
    if (kind === 'refused') hints.push('The port may be wrong.', 'The server may not be running.');
    else if (kind === 'timeout') hints.push('A firewall or router may be blocking the port, or not forwarding it to the server.', 'The address may be wrong, or the computer may be off or on another network.');
    else if (kind === 'status') hints.push('The status URL may be mistyped or may not point at a status page.', 'The server may not be running.');
    else hints.push('The port may be wrong, or the address may not be an open-net server.', 'The server may not be running.');
    if (p.used_status_url || kind === 'status') hints.push('The status page may need an access token. A token file can be named in the settings file; see the app README.');
    return hints;
  }
  // Copies text with the clipboard object it is given (the browser's, or a stand-in in tests). Browsers and webviews may
  // refuse, so the answer is 'copied' or 'manual'; on 'manual' the caller selects the text and asks the person to copy it.
  async function copyText(value, clipboard) {
    if (!value) return 'manual';
    try {
      if (clipboard && typeof clipboard.writeText === 'function') { await clipboard.writeText(value); return 'copied'; }
    } catch {}
    return 'manual';
  }
  // Client-side only: narrows the rooms already fetched by Check. Nothing is contacted, saved or marked as an edit.
  // linkedRoom is a room ID a join link set: only the room with exactly that ID is kept. The typed filter is separate.
  function filterRooms(rooms, text, freeOnly, linkedRoom) {
    const q = String(text || '').trim().toLowerCase();
    return (rooms || []).filter(r => (!linkedRoom || String(r.id) === linkedRoom) && (!q || String(r.title || '').toLowerCase().includes(q) || String(r.id || '').toLowerCase().includes(q)) && (!freeOnly || r.current < r.max));
  }
  function tableRows(id, rows, count, empty, cells) {
    const target = $(id), fragment = document.createDocumentFragment();
    for (const row of rows || []) { const tr = node('tr'); for (const value of cells(row)) { const td = node('td'); if (value instanceof Node) td.append(value); else td.textContent = clean(value); tr.append(td); } fragment.append(tr); }
    if (!(rows || []).length) { const tr = node('tr'), td = node('td', empty, 'empty'); td.colSpan = count; tr.append(td); fragment.append(tr); }
    target.replaceChildren(fragment);
  }
  // Status words are a glyph and a word, so they never rely on colour alone.
  function checkWords(status) {
    return status === 'reachable' ? '✓ Server answers' : status === 'unavailable' ? '✕ No answer at the last check' : '– Not checked yet';
  }
  function statusWord(status) { return status === 'reachable' ? '● Server answers' : status === 'unavailable' ? '✕ No answer' : '○ Not checked yet'; }
  function hostWord(running) { return running ? '● Running' : '○ Not running'; }
  // Colour is a second signal on top of the words: good, warning or alert tone for a status or a latency.
  function statusTone(status) { return status === 'reachable' ? 'tone-good' : status === 'unavailable' ? 'tone-alert' : ''; }
  // Latency bands for the Ping column: under 100 ms is Fast, under 250 ms is OK, anything more is Slow.
  function pingWord(ms) { const n = Math.round(Number(ms)); if (!(n > 0)) return ''; return n + ' ms · ' + (n < 100 ? 'Fast' : n < 250 ? 'OK' : 'Slow'); }
  function pingTone(ms) { const n = Math.round(Number(ms)); return !(n > 0) ? '' : n < 100 ? 'tone-good' : n < 250 ? 'tone-warn' : 'tone-alert'; }
  // A room's compatibility key (the game's build and mods) as a short suffix: the first 8 characters, or nothing.
  function buildWords(key) { const k = typeof key === 'string' ? key.slice(0, 8) : ''; return k ? ' · build ' + k : ''; }
  // A player's name as the app shows it, by the same allow list as the server's status page and the app's Go views
  // (DisplayName): each ASCII letter, digit, '-' and '_' (the characters of a PSN online ID) is kept and every other
  // character becomes one '?', so a name cannot hold a mark, a tag, a comma, a lookalike or a bidi or zero-width character.
  // Nothing is removed. Display only: the data keeps the name as sent.
  function displayName(name) { return Array.from(String(name ?? ''), ch => /^[A-Za-z0-9_-]$/.test(ch) ? ch : '?').join(''); }
  // One entry per member: the name by the display rule, and the signed-in mark or the server's display tag (only 4
  // lowercase hex characters), which the page draws as elements of their own. A server before display tags gives names only.
  function memberLabels(room) {
    const members = Array.isArray(room?.members) ? room.members : [], tags = Array.isArray(room.tags) ? room.tags : [], signed = Array.isArray(room.signed_in) ? room.signed_in : [];
    return members.map((name, i) => ({name: displayName(name), mark: signed[i] === true ? '✓' : '',
      tag: signed[i] !== true && typeof tags[i] === 'string' && /^[0-9a-f]{4}$/.test(tags[i]) ? '·' + tags[i] : ''}));
  }
  function renderRooms() {
    const all = state.play.rooms || [], text_ = $('rooms-filter-text').value, free = $('rooms-filter-free').checked;
    // Until the link's server has been checked the table is left empty with a line saying so, never the previous server's rooms.
    const linked = linkedRoomState(state.play, joinOffer, linkedRoom, joinAt), pending = linked === 'pending';
    const matches = linked === 'ready' ? all.filter(r => titleKey(r.title) === joinOffer.title && String(r.id) === linkedRoom) : [];
    const shown = filterRooms(linked === 'none' ? all : matches, text_, free);
    const filtering = !!text_.trim() || free || !!linkedRoom;
    const note = pending ? linkedRoomPendingWords(linkedRoom) : linked === 'ready' ? linkedResult(linkedRoom, matches, state.play.more) : '';
    text('rooms-linked-note', note); show('rooms-linked', linked !== 'none');
    const empty = pending || (linkedRoom && !matches.length) ? note : all.length && filtering ? 'No rooms match this filter.' : 'No room snapshot. Check a server to load its public rooms.';
    tableRows('rooms-body', shown, 4, empty, r => [r.id, r.title + buildWords(r.compat_key), r.current + '/' + r.max, memberList('span', r)]);
    text('rooms-filter-note', filtering && all.length && !pending ? 'Showing ' + shown.length + ' of ' + all.length : '');
  }
  // The watched servers list is rebuilt when a feed changes (a room's age changes on every poll), so open Members and the
  // focused control are carried over by key: a keyboard or screen-reader user keeps their place.
  let partnersKey = '', partnerDetails = new Map(), partnerFocus = new Map();
  // Names can be truncated, so use the occupancy reported for each room.
  const reportedCount = n => Number.isSafeInteger(n) && n >= 0;
  const occupiedRoom = room => reportedCount(room.current) && room.current > 0;
  const roomOccupancy = room => reportedCount(room.current) ? room.current + ' of ' + room.max + (room.max === 1 ? ' player' : ' players') : 'Player count unavailable';
  const memberSummary = room => room.members.length < room.current ? 'Members (' + room.members.length + ' of ' + room.current + ' shown)' : 'Members';
  function renderPartners() {
    const feeds = state.partners || [];
    show('watched-servers', feeds.length > 0);
    const names = new Map();
    for (const game of savedGames().entries) {
      const id = titleKey(game.title_id);
      if (id && !names.has(id)) names.set(id, game.name);
    }
    const playTitle = titleKey($('play-title-id').value), now = Date.now();
    const target = [state.settings?.server || '', state.settings?.status_url || ''];
    const ages = feeds.map(feed => feed.status === 'out_of_date' ? ageWords(feed.checked_at, now) : '');
    const key = JSON.stringify([feeds, [...names], playTitle, target, ages]);
    if (key === partnersKey) return;
    partnersKey = key;
    let focused = '';
    for (const [focusKey, element] of partnerFocus) if (element === document.activeElement) focused = focusKey;
    const list = document.createDocumentFragment(), detailsByRoom = new Map(), focusable = new Map();
    const count = (n, label) => n + ' ' + label + (n === 1 ? '' : 's');
    for (const [i, feed] of feeds.entries()) {
      const stale = feed.status === 'out_of_date';
      const status = stale ? '◐ Out of date · ' + ages[i] : feed.status === 'unavailable' ? '✕ Not available' : statusWord(feed.status);
      const section = node('section', undefined, 'watched-server');
      const heading = node('div', undefined, 'actions');
      heading.append(node('h3', feed.name, 'break'), node('span', status, stale ? 'tone-warn' : statusTone(feed.status)));
      section.append(heading);
      if (feed.status === 'reachable' || stale) {
        const listed = Array.isArray(feed.rooms), rooms = listed ? feed.rooms : [];
        const roomCount = listed ? count(rooms.length, 'public room') + (feed.more ? ' shown (partial list)' : '') : 'Room list unavailable';
        const clients = reportedCount(feed.clients) ? count(feed.clients, 'connected client') : 'Client count unavailable';
        section.append(node('p', (stale ? 'Last check · ' : '') + roomCount + ' · ' + clients));
        // Only rooms with players count, and never for the server that already is the Play target.
        const isTarget = (feed.server || '') === target[0] && (feed.status_url || '') === target[1];
        const matching = isTarget ? [] : rooms.filter(room => occupiedRoom(room) && titleKey(room.title) && (titleKey(room.title) === playTitle || names.has(titleKey(room.title))));
        if (matching.length) {
          // One player can occupy a slot in several rooms.
          const slots = matching.reduce((total, room) => total + room.current, 0);
          const match = count(matching.length, 'matching room') + ' · ' + count(slots, matching.length === 1 ? 'player' : 'occupied slot');
          const hint = node('div', undefined, 'actions'), button = serverButton('Set as default server', feed, useServer);
          button.setAttribute('aria-label', button.textContent + ', ' + clean(feed.name));
          focusable.set(JSON.stringify(['default', feed.server, feed.status_url]), button);
          hint.append(node('span', match, 'break'), button);
          section.append(hint);
        }
        const rows = node('ul', undefined, stale ? 'watched-rooms watched-rooms-stale' : 'watched-rooms');
        for (const room of rooms) {
          const row = node('li'), label = names.get(titleKey(room.title)) || room.label;
          const game = label && label !== room.title ? node('span', label) : node('small', room.title || 'Unknown game', 'muted');
          const info = node('div', undefined, 'watched-room-info');
          info.append(game, node('span', 'Room ' + room.id, 'muted'), node('span', roomOccupancy(room)));
          if (buildWords(room.compat_key)) info.append(node('span', buildWords(room.compat_key).slice(3), 'muted'));
          if (room.age) info.append(node('span', room.age, 'muted'));
          row.append(info);
          if (room.members?.length) {
            const details = node('details'), roomKey = JSON.stringify([feed.server, feed.status_url, room.id]), summary = node('summary', memberSummary(room));
            details.open = partnerDetails.get(roomKey)?.open === true;
            details.append(summary, memberList('p', room, 'break'));
            detailsByRoom.set(roomKey, details);
            focusable.set(roomKey, summary);
            row.append(details);
          }
          rows.append(row);
        }
        if (rooms.length) section.append(rows);
      }
      list.append(section);
    }
    partnerDetails = detailsByRoom;
    partnerFocus = focusable;
    $('watched-servers-list').replaceChildren(list);
    if (focused && focusable.has(focused)) focusable.get(focused).focus();
  }
  function renderPlay() {
    const p = state.play, key = JSON.stringify(p); if (key === playKey) return; playKey = key;
    const label = p.status === 'reachable' ? 'Server answers' : p.status === 'unavailable' ? 'No answer' : 'Not checked yet';
    text('play-badge', label); tone('play-badge', ('badge ' + statusTone(p.status)).trim());
    const ping = p.status === 'reachable' ? pingWord(p.round_trip_ms) : '';
    text('play-check-time', p.checked_at && ping ? ' · Ping ' + ping : '');
    text('play-message', p.message || 'This is a snapshot check. Your game connects directly.');
    const notice = noticeLine(p.notice, Date.now()); text('play-server-notice', notice); show('play-server-notice', !!notice);
    renderRooms();
    const hints = failureHints(p), list = $('play-hints-list'); list.replaceChildren(...hints.map(h => node('li', h))); show('play-hints', hints.length > 0);
    const target = $('play-copy-text'); if (target.value !== clean(p.address)) target.value = clean(p.address); text('play-copy-note', ''); show('play-copy', !!p.address);
    tableRows('boards-body', p.boards, 4, 'No leaderboard snapshot available.', b => [b.title + ' / ' + b.id, b.entries, b.leader ? displayName(b.leader) : '—', b.best || '—']);
  }
  // The address list is asked for once per running host and page visit, and again only when the person presses Refresh addresses.
  // It is never polled, and a failed read is kept (not retried) until the person asks again.
  let invite = null, inviteKey = '', inviteBusy = false, inviteShown = '';
  async function loadInvite(key) {
    inviteBusy = true; inviteKey = key;
    try { const result = await api.post('/api/host/invite'); if (inviteKey === key && !stopped) invite = result; }
    catch (error) { if (inviteKey === key && !stopped) invite = {failed: true}; }
    finally { inviteBusy = false; }
    renderInvite();
  }
  function renderInvite() {
    if (!state) return;
    const running = !!state.host.running && hosting(state.settings.mode);
    show('host-invite', running);
    if (!running) { invite = null; inviteKey = ''; inviteShown = ''; clearInviteLink(); return; }
    if (inviteLinkKey && inviteLinkKey !== statusKey(state)) clearInviteLink(); // made for a host that has since stopped or restarted
    const key = inviteWanted(state, wizardScreen === 'share' ? 'host' : currentPage);
    if (key && key !== inviteKey && !inviteBusy && authenticated && !stopped) { invite = null; loadInvite(key); }
    const shown = JSON.stringify([state.host.address, invite, inviteBusy]);
    if (shown === inviteShown) return; inviteShown = shown;
    const loopback = inviteLoopbackOnly(state, invite), ok = invite && !invite.failed;
    text('host-invite-bind', 'Listening on ' + (ok ? invite.bind : state.host.address) + ' (as configured).');
    text('host-invite-warning', loopback ? INVITE_LOOPBACK_WARNING : '');
    const list = $('host-invite-list'), rows = ok ? invite.addresses || [] : [];
    list.replaceChildren(...rows.map(a => {
      const info = inviteKind(a.kind), li = node('li', undefined, 'invite-row'), code = node('code', a.address, 'break'), button = node('button', 'Copy');
      button.type = 'button'; button.dataset.inviteCopy = a.address; button.setAttribute('aria-label', 'Copy ' + a.address);
      li.append(code, node('span', info.label, 'tag'), node('span', info.note, 'muted'), button);
      // A loopback or link-local address only ever reaches this computer, so it gets no invite link.
      if (a.kind !== 'loopback' && a.kind !== 'link-local') {
        const make = node('button', 'Invite link'); make.type = 'button'; make.dataset.inviteMake = a.address; make.setAttribute('aria-label', 'Make an invite link for ' + a.address); li.append(make);
      }
      return li;
    }));
    let note = '';
    if (!invite || inviteBusy) note = 'Looking at this computer\u2019s network interfaces.';
    else if (invite.failed) note = 'The address list could not be read. Press Refresh addresses to try again.';
    else if (invite.list_failed) note = 'This computer\u2019s network interfaces could not be read, so no addresses are listed.';
    else if (!rows.length) note = 'No other addresses were found for this computer.';
    else note = (invite.all_interfaces ? 'The host listens on every network interface, so these are this computer\u2019s addresses. ' : '') + 'This list is a guess made from this computer\u2019s network interfaces' + (invite.truncated ? ' (only the first ' + rows.length + ' are shown)' : '') + '. The app asks nothing outside this computer, so it cannot tell which address friends should use.';
    text('host-invite-list-note', note);
    $('host-invite-refresh').setAttribute('aria-disabled', String(inviteBusy));
  }
  // The invite link and its QR code are made only when the person presses Make invite link (or Invite link on an address). The
  // link holds the server's address, port and an optional label, and nothing else; the server builds it and the page only shows
  // it. The QR code is an SVG the page shows as an image from a blob, never as markup.
  let inviteLink = '', inviteQrURL = '', inviteLinkKey = '', inviteLinkBusy = false; // inviteLinkKey is the run of the host the link is for
  function clearInviteLink() {
    if (inviteQrURL) URL.revokeObjectURL(inviteQrURL);
    inviteLink = inviteQrURL = inviteLinkKey = '';
    if (!$('host-invite-link-box')) return;
    show('host-invite-link-box', false); text('host-invite-link', ''); text('host-invite-link-note', ''); $('host-invite-qr').removeAttribute('src');
  }
  function inviteLinkNote(result) {
    return result.qr ? 'Link for ' + result.server + '. It has no password or key. Scan the code with a phone camera or copy the link, and try it once before you share it.' : clean(result.qr_error || 'No QR code was made.');
  }
  async function makeInviteLink(address) {
    if (inviteLinkBusy || !authenticated || stopped || !state) return;
    const key = statusKey(state), stale = () => inviteLinkKey !== key || statusKey(state) !== key;
    inviteLinkBusy = true; $('host-invite-address').value = address; clearInviteLink(); inviteLinkKey = key; text('host-invite-link-note', 'Making the link.');
    try {
      const result = await api.post('/api/host/invite-link', {address: address.trim(), name: $('host-invite-name').value.trim()});
      if (stale()) return; // the host stopped or restarted meanwhile: this link may name an old port
      inviteLink = typeof result.link === 'string' ? result.link : '';
      if (!inviteLink) throw new Error('The app did not return a link.');
      text('host-invite-link', inviteLink); show('host-invite-link-box', true);
      if (typeof result.qr === 'string' && result.qr) { inviteQrURL = URL.createObjectURL(new Blob([result.qr], {type: 'image/svg+xml'})); $('host-invite-qr').src = inviteQrURL; show('host-invite-qr', true); }
      else show('host-invite-qr', false);
      text('host-invite-link-note', inviteLinkNote(result));
    } catch (error) { if (!stale()) text('host-invite-link-note', error.message); }
    finally { inviteLinkBusy = false; }
  }
  // The host status is read only when the person presses Refresh status: never on load, never polled. It is dropped
  // when the host stops or restarts, so a number from an earlier run is never shown beside a new one.
  let hostStatus = null, hostStatusKey = '', hostStatusBusy = false, hostStatusShown = '';
  async function loadHostStatus(key) {
    hostStatusBusy = true; hostStatusKey = key; hostStatus = null; renderHostStatus();
    try { const result = await api.post('/api/host/status'); if (hostStatusKey === key && !stopped) hostStatus = result; }
    catch (error) { if (hostStatusKey === key && !stopped) hostStatus = {error: 'The status could not be read. Press Refresh status to try again.'}; }
    finally { hostStatusBusy = false; }
    renderHostStatus();
  }
  function renderHostStatus() {
    if (!state) return;
    const key = hosting(state.settings.mode) ? statusKey(state) : '';
    show('host-status', !!key);
    if (!key) { hostStatus = null; hostStatusKey = ''; hostStatusShown = ''; return; }
    if (key !== hostStatusKey && !hostStatusBusy) { hostStatus = null; hostStatusKey = key; }
    const shown = JSON.stringify([key, hostStatus, hostStatusBusy]);
    if (shown === hostStatusShown) return; hostStatusShown = shown;
    const list = $('host-status-list'), ok = hostStatus && !hostStatus.error;
    list.replaceChildren(...(ok ? statusRows(hostStatus) : []).flatMap(([name, value]) => [node('dt', name), node('dd', value, value === NOT_REPORTED ? 'muted' : undefined)]));
    let note = 'Nothing has been read yet. Press Refresh status to ask your host how it is doing.';
    if (hostStatusBusy) note = 'Reading the host\u2019s status.';
    else if (hostStatus && hostStatus.error) note = hostStatus.error;
    else if (ok) note = 'Read at ' + (Number.isFinite(hostStatus.read_at) ? new Date(hostStatus.read_at).toLocaleTimeString([], {hour12: false}) : 'an unknown time') + '. This is a snapshot from your own host, not a live view; press Refresh status to read it again.';
    const summary = ok ? statusSummary(hostStatus) : ''; text('host-status-summary', summary); show('host-status-summary', !!summary);
    text('host-status-note', note);
    $('host-status-refresh').setAttribute('aria-disabled', String(hostStatusBusy));
  }
  // The search runs only when the person presses the button and then confirms; it is never polled. The answer lives in the
  // app's memory (state.lan) and is dropped by any settings change, which also resets lanAsked here.
  async function findOnLan() {
    lanConfirming = false; lanSearching = true; lanMessage = ''; renderLan();
    const port = lanPortFrom($(lanAddress()).value);
    try { const next = await api.post('/api/lan/find', port ? {port} : {}); lanAsked = true; return next; }
    catch (error) { if (error.status === 401) throw error; lanAsked = false; lanMessage = clean(error.message) || 'The search failed. Try again.'; return null; }
    finally { lanSearching = false; renderLan(); }
  }
  function lanAddress() {
    return wizardScreen === 'server' ? 'wizard-address' : currentPage === 'addserver' ? 'server-address' : 'play-server';
  }
  function renderLan() {
    if (!state) return;
    const rows = lanRows(state.lan), note = lanSearching ? 'Searching this network. This takes about two seconds.' : lanMessage || lanNote(lanAsked, rows.length, lanAddress() === 'play-server');
    const key = JSON.stringify([rows, note, lanConfirming, lanSearching]); if (key === lanShown) return; lanShown = key;
    show('lan-confirm', lanConfirming); text('lan-status', note);
    $('lan-list').replaceChildren(...rows.map(r => {
      const li = node('li', undefined, 'invite-row'), code = node('code', r.address, 'break'), button = node('button', 'Use');
      button.type = 'button'; button.dataset.lanUse = r.address; button.setAttribute('aria-label', 'Use ' + r.address + ' as the game server');
      li.append(code, node('span', r.label, 'muted'), button); return li;
    }));
  }
  // The doctor runs only when the person presses its button; it is never polled or loaded with the state. Its answer
  // lives in the page's memory and is dropped when the saved game server changes.
  let doctor = null, doctorServer = '', doctorRunning = false, doctorShown = '';
  async function runDoctor() {
    const game = currentPage === 'game' && activeGame(), server = game && gameServer(game);
    if (game && !server) return null;
    const body = currentPage === 'server' ? {...ref(activeServer()), title: $('server-title-id').value.trim()} :
      game ? {...ref(server), title: game.title_id || ''} : {title: $('play-title-id').value.trim()};
    const target = doctorTarget();
    doctorRunning = true; doctor = null; doctorServer = target; text('doctor-copy-note', ''); renderDoctor();
    try { const result = await api.post('/api/doctor', body); if (doctorTarget() === target && !stopped) doctor = result; }
    catch (error) { if (error.status === 401) throw error; doctor = {error: clean(error.message) || 'The doctor could not run. Try again.'}; }
    finally { doctorRunning = false; renderDoctor(); }
    return null;
  }
  function doctorTarget() {
    if (currentPage === 'server') return JSON.stringify([serverKey, $('server-title-id').value.trim()]);
    const game = currentPage === 'game' && activeGame();
    if (game) return JSON.stringify([game.name, ref(game), game.title_id, !!gameServer(game)]);
    return JSON.stringify(['play', state.settings.server || '', $('play-title-id').value.trim()]);
  }
  function renderDoctor() {
    if (!state) return;
    const target = doctorTarget(), game = currentPage === 'game' && activeGame();
    const server = currentPage === 'server' ? activeServer()?.server : game ? gameServer(game)?.server : state.settings.server;
    text('doctor-run', doctorLabel(server));
    if (doctorServer !== target) doctor = null;
    const running = doctorRunning && doctorServer === target;
    const key = JSON.stringify([target, doctor, running]); if (key === doctorShown) return; doctorShown = key;
    text('doctor-status', doctorNote(doctor, running, server));
    const steps = doctor && !doctor.error ? doctorSteps(doctor) : [];
    $('doctor-list').replaceChildren(...steps.map(s => {
      const [word, tone] = doctorWord(s.result), li = node('li', undefined, 'doctor-step'), head = node('div', undefined, 'doctor-head');
      head.append(node('span', word, ('tag ' + tone).trim()), node('strong', s.title));
      li.append(head, node('p', s.detail, 'muted'));
      if (s.advice.length) { const list = node('ul'); list.append(...s.advice.map(a => node('li', a))); li.append(node('p', 'What to try:', 'doctor-try'), list); }
      return li;
    }));
    const report = doctor && !doctor.error && typeof doctor.report === 'string' ? clean(doctor.report) : '';
    $('doctor-report').value = report; show('doctor-report-box', !!report);
    if (!report) text('doctor-copy-note', '');
  }
  const NEXT_STEP = {
    unchecked: 'Enter the game address and choose Save & check server.',
    reachable: 'Copy the address below into your game’s network settings to connect.',
    unavailable: 'Check the address and ask the host if the server is running. Then try again.'
  };
  // Runs on every render, outside renderPlay's early return, so the age moves with each poll. There is no timer.
  function renderAge() {
    const p = state.play, s = state.settings, status = NEXT_STEP[p.status] ? p.status : 'unchecked';
    text('play-age', p.checked_at ? 'Checked ' + ageWords(p.checked_at, Date.now()) : 'Not checked yet'); titled('play-age', p.checked_at);
    text('play-next', NEXT_STEP[status]);
    const noRooms = !s.status_url && !$('play-title-id').value.trim();
    const note = p.checked_at ? roomsNote(p) : noRooms ? 'Set a title ID or status URL to list rooms.' : '';
    text('play-rooms-note', note); show('play-rooms-note', !!note);
  }
  // Colours section. The boxes are a draft until Save colours; while they hold edits the page shows them at once
  // (the mode in use) and a poll leaves them alone.
  const COLOUR_VARS = ['--page', '--panel', '--hover', '--text', '--strong', '--muted', '--detail', '--accent', '--good', '--warn', '--bad', '--alert'];
  const lightQuery = typeof matchMedia === 'function' ? matchMedia('(prefers-color-scheme: light)') : null;
  let coloursDirty = false, coloursShown = '';
  function buildColourFields() {
    for (const mode of COLOUR_MODES) {
      const fields = $('colour-fields-' + mode);
      for (const slot of COLOUR_SLOTS) {
        const label = node('label', undefined, 'colour-field');
        const swatch = node('span', undefined, 'colour-swatch'); swatch.id = 'colour-swatch-' + mode + '-' + slot; swatch.setAttribute('aria-hidden', 'true');
        const input = document.createElement('input');
        Object.assign(input, {id: 'colour-' + mode + '-' + slot, maxLength: 7, spellcheck: false, autocomplete: 'off', placeholder: '#rrggbb'});
        // No pattern attribute: the browser would then refuse to save, while a bad box is meant to take its default.
        label.append(swatch, node('span', slot[0].toUpperCase() + slot.slice(1)), input); fields.append(label);
      }
    }
  }
  const colourDraft = mode => Object.fromEntries(COLOUR_SLOTS.map(slot => [slot, $('colour-' + mode + '-' + slot).value.trim()]));
  const colourMode = () => { const theme = state && state.settings.theme; return theme === 'light' || theme === 'system' && lightQuery && lightQuery.matches ? 'light' : 'dark'; };
  function applyColours() {
    if (!state || !state.colours) return;
    const mode = colourMode(), root = document.documentElement.style;
    const vars = colourVars(coloursDirty ? colourDraft(mode) : state.colours[mode], state.colours.defaults[mode]);
    for (const name of COLOUR_VARS) root.removeProperty(name);
    if (vars) for (const [name, value] of Object.entries(vars)) root.setProperty(name, value);
  }
  function renderColourPreview(mode) {
    const defaults = state.colours.defaults[mode], set = colourSet(colourDraft(mode), defaults), box = $('colour-preview-' + mode);
    for (const slot of COLOUR_SLOTS) { const swatch = $('colour-swatch-' + mode + '-' + slot); swatch.style.background = set[slot]; swatch.style.borderColor = set.text; }
    const sample = (ground) => {
      const part = node('div', undefined, 'colour-sample'); part.style.background = set[ground]; part.style.borderColor = set.muted;
      part.append(node('span', ground + ':', 'colour-sample-ground'));
      for (const slot of COLOUR_SLOTS.slice(2)) { const word = node('span', ' ' + slot); word.style.color = set[slot]; part.append(word); }
      part.firstChild.style.color = set.text;
      return part;
    };
    box.style.background = set.background;
    box.replaceChildren(sample('background'), sample('surface'));
  }
  function renderColourWarnings() {
    const list = $('colour-warnings'), items = [];
    for (const mode of COLOUR_MODES) for (const line of colourWarnings(colourDraft(mode), state.colours.defaults[mode])) items.push(node('li', (mode === 'dark' ? 'Dark: ' : 'Light: ') + line));
    if (!items.length) items.push(node('li', 'Every text colour has at least 4.5:1 contrast on its background and surface.', 'colour-ok'));
    list.replaceChildren(...items);
  }
  function fillColours(force = false) {
    if (!state || !state.colours) return;
    if (!coloursDirty || force) {
      for (const mode of COLOUR_MODES) for (const slot of COLOUR_SLOTS) $('colour-' + mode + '-' + slot).value = state.colours[mode][slot];
      if (force) coloursDirty = false;
    }
    text('colours-dirty', coloursDirty ? 'Unsaved colours' : 'Saved');
    // Redrawn only when a box changes, so the 4-second poll does not repeat the live warning list to a screen reader.
    const shown = JSON.stringify(COLOUR_MODES.map(colourDraft));
    if (shown !== coloursShown) { coloursShown = shown; for (const mode of COLOUR_MODES) renderColourPreview(mode); renderColourWarnings(); }
    applyColours();
  }
  function coloursEdited() { coloursDirty = true; fillColours(); }
  // Both handoffs work locally, without a saved game or a call to the app API.
  async function copyPartnerField(dialog, field, note) {
    const value = $(field).value;
    const result = await copyText(value, navigator.clipboard);
    if (!$(dialog).open || $(field).value !== value) return;
    if (result === 'copied') { text(note, 'Copied.'); return; }
    show(field, true); $(field).focus(); $(field).select();
    text(note, 'Press Ctrl+C (Cmd+C on a Mac) to copy the selected text.');
  }
  // Only static project pages get links, and only while the chooser is open.
  // Never append the player's server, name, game or session information.
  const projectPages = ['rl', 'ap', 'lrp'].map(key => {
    const page = $('projects-' + key + '-page'), url = page.getAttribute('data-project-url');
    $('projects-' + key + '-copy').addEventListener('click', () => {
      $('projects-link').value = url; show('projects-link', false);
      text('projects-note', '');
      copyPartnerField('projects-dialog', 'projects-link', 'projects-note');
    });
    return {page, url};
  });
  for (const id of ['wizard-projects', 'home-projects', 'play-projects']) {
    $(id).addEventListener('click', () => {
      for (const {page, url} of projectPages) page.setAttribute('href', url);
      $('projects-dialog').showModal();
    });
  }
  $('projects-rl').addEventListener('click', () => launcherOptions($('play-server').value));
  $('projects-close').addEventListener('click', () => $('projects-dialog').close());
  $('projects-dialog').addEventListener('close', () => {
    for (const {page} of projectPages) page.removeAttribute('href');
    $('projects-link').value = ''; show('projects-link', false); text('projects-note', '');
  });
  function updateLauncherOptions() {
    const server = $('rl-server').value;
    const line = recompOptions(server, $('rl-port').value === 'ps3');
    $('rl-line').value = line;
    $('rl-copy').disabled = !line;
    $('rl-server').setAttribute('aria-invalid', String(!!server && !line));
    text('rl-note', !server || line ? '' : 'Enter a DNS name or IPv4 address and a port, such as play.example.org:36100.');
  }
  function updateLaunchLink() {
    const raw = $('rl-catalog').value, id = catalogID(raw);
    const link = id ? 'recomplauncher://launch/' + id : '';
    if (link) $('rl-launch').setAttribute('href', link);
    else $('rl-launch').removeAttribute('href');
    $('rl-link').value = link;
    show('rl-link', false); show('rl-target', !!link);
    text('rl-link-note', '');
    $('rl-catalog').setAttribute('aria-invalid', String(!!raw && !id));
    text('rl-problem', raw && !id ? 'Use a catalog ID or a game link without extra parameters.' : '');
  }
  function currentLaunchLink() {
    const id = catalogID($('rl-catalog').value);
    if (id && $('rl-link').value === 'recomplauncher://launch/' + id &&
        $('rl-launch').getAttribute('href') === $('rl-link').value) return true;
    updateLaunchLink();
    return false;
  }
  function launcherOptions(server, id = '') {
    $('rl-server').value = server || '';
    $('rl-catalog').value = id;
    $('rl-port').value = 'standard';
    updateLauncherOptions(); updateLaunchLink();
    $('rl-dialog').showModal();
  }
  $('play-rl').addEventListener('click', () => launcherOptions($('play-server').value));
  $('game-rl').addEventListener('click', () => {
    const game = activeGame();
    launcherOptions(gameServer(game)?.server, savedLauncher(game)?.id);
  });
  $('rl-catalog').addEventListener('input', updateLaunchLink);
  $('rl-launch').addEventListener('click', event => { if (!currentLaunchLink()) event.preventDefault(); });
  $('rl-link-copy').addEventListener('click', () => {
    if (currentLaunchLink()) copyPartnerField('rl-dialog', 'rl-link', 'rl-link-note');
  });
  $('rl-port').addEventListener('change', updateLauncherOptions);
  $('rl-server').addEventListener('input', updateLauncherOptions);
  $('rl-copy').addEventListener('click', () => {
    updateLauncherOptions();
    if ($('rl-line').value) copyPartnerField('rl-dialog', 'rl-line', 'rl-note');
  });
  $('rl-close').addEventListener('click', () => $('rl-dialog').close());
  $('rl-dialog').addEventListener('close', () => {
    $('rl-server').value = ''; $('rl-catalog').value = '';
    updateLauncherOptions(); updateLaunchLink();
  });

  // Both forms produce the same saved command. The Go controller checks the
  // executable, obtains confirmation and runs the saved argv without a shell.
  function launchFields(prefix) {
    const field = key => $(prefix + '-' + key);
    const mode = () => field('launch').value || 'direct';
    const options = ['launcher', 'flatpak-path', 'catalog'];
    function clearError() {
      for (const key of options) field(key).removeAttribute('aria-invalid');
      text(prefix + '-launch-error', '');
    }
    function invalid(key, error) {
      field(key).setAttribute('aria-invalid', 'true');
      text(prefix + '-launch-error', error.message);
      field(key).focus();
      throw error;
    }
    for (const key of options) field(key).addEventListener('input', clearError);
    function display() {
      clearError();
      const direct = mode() === 'direct';
      show(prefix + '-direct', direct); show(prefix + '-recomp', !direct);
      show(prefix + '-native', mode() === 'recomp'); show(prefix + '-flatpak', mode() === 'flatpak');
      if (prefix === 'game') show('game-args-box', direct);
    }
    function load(game) {
      const preset = savedLauncher(game);
      field('launch').value = preset?.mode || 'direct';
      field('catalog').value = preset?.id || '';
      field('program').value = !preset && game?.program || '';
      field('launcher').value = preset?.mode === 'recomp' ? game.program : '';
      field('flatpak-path').value = preset?.mode === 'flatpak' ? game.program : '/usr/bin/flatpak';
      if (prefix === 'game') setArgBoxes(!preset && Array.isArray(game?.args) ? game.args : []);
      display();
    }
    function read() {
      if (mode() === 'direct') return {program: field('program').value, args: prefix === 'game' ? argValues() : []};
      const flatpak = mode() === 'flatpak';
      clearError();
      const path = flatpak ? 'flatpak-path' : 'launcher';
      const program = field(path).value.trim();
      if (!/^(?:\/|[A-Za-z]:[\\/])/.test(program)) invalid(path, new Error('Enter the full path to the launcher executable.'));
      try { return {program, args: launcherArgs(field('catalog').value, flatpak)}; }
      catch (error) { invalid('catalog', error); }
    }
    field('launch').addEventListener('change', () => {
      // Consent to a shared program belongs to that program alone.
      if (prefix === 'game') $('game-allow-shared').checked = false;
      display();
    });
    return {load, read, dirty: () => mode() !== 'direct' || !!field('launcher').value || !!field('catalog').value};
  }
  const gameLaunch = launchFields('game'), wizardLaunch = launchFields('wizard');

  let reviewedAP;
  function resetAPReview() {
    reviewedAP = null;
    $('ap-open').removeAttribute('href');
    show('ap-open', false); show('ap-review', false);
    for (const id of ['ap-note', 'ap-error', 'ap-info']) text(id, '');
  }
  const apTarget = () => archipelagoTarget($('ap-address').value, $('ap-game').value);
  function currentAPReview() {
    if (reviewedAP && reviewedAP.address === $('ap-address').value && reviewedAP.game === $('ap-game').value) return true;
    resetAPReview();
    return false;
  }
  for (const id of ['wizard-ap', 'setup-ap', 'play-ap', 'projects-ap']) {
    $(id).addEventListener('click', () => $('ap-dialog').showModal());
  }
  $('ap-form').addEventListener('input', resetAPReview);
  $('ap-form').addEventListener('submit', event => {
    event.preventDefault();
    resetAPReview();
    const target = apTarget();
    if (!target) {
      text('ap-error', 'Use host:port and the exact game name, or the full HTTPS room link from archipelago.gg with the game field empty. Leave out sign-in details.');
      return;
    }
    reviewedAP = {address: $('ap-address').value, game: $('ap-game').value};
    text('ap-info', target.room
      ? 'Open the room in your browser and choose your slot. The room page has the current port.'
      : target.href ? 'Open the installed Archipelago launcher. If the link is blocked or opens Text Client, use the address in your game’s client.'
        : 'Copy this address into a game with built-in support. To use the Archipelago launcher, enter the game name and review again.');
    if (target.href) {
      $('ap-open').setAttribute('href', target.href);
      text('ap-open', target.room ? 'Open room page' : 'Open Archipelago');
    }
    show('ap-open', !!target.href);
    text('ap-copy', target.room ? 'Copy room link' : 'Copy address');
    show('ap-review', true);
  });
  $('ap-open').addEventListener('click', event => {
    const href = apTarget()?.href;
    if (!currentAPReview() || !href || href !== $('ap-open').getAttribute('href')) { event.preventDefault(); resetAPReview(); }
  });
  $('ap-copy').addEventListener('click', () => {
    if (!currentAPReview() || $('ap-review').hidden) return;
    copyPartnerField('ap-dialog', 'ap-address', 'ap-note');
  });
  $('ap-close').addEventListener('click', () => $('ap-dialog').close());
  $('ap-dialog').addEventListener('close', () => {
    $('ap-address').value = ''; $('ap-game').value = ''; resetAPReview();
  });
  // One native modal keeps the drafts while its labelled screen changes.
  // Only the current step may submit. Back never submits anything.
  let wizardScreen = '', wizardServer, wizardGame;
  const wizardTitles = {
    choice: 'What do you want to do?', server: 'Add the server you play on', game: 'Add your game', ready: 'Ready',
    host: 'Choose who can join', start: 'Start your server?', share: 'Address to give friends'
  };
  const wizardSteps = () => $('wizard-mode').value === 'host' ? ['choice', 'host', 'start', 'share'] : ['choice', 'server', 'game', 'ready'];
  function wizardScope() {
    show('wizard-bind-label', $('wizard-scope').value === 'network');
  }
  function wizardStep(index) {
    wizardScreen = wizardSteps()[index];
    for (const name of Object.keys(wizardTitles)) show('wizard-' + name, name === wizardScreen);
    text('wizard-title', (index + 1) + ' of 4 · ' + wizardTitles[wizardScreen]);
    text('wizard-error', '');
    show('wizard-back', index > 0);
    placeLan();
    place('host-invite', wizardScreen === 'share' ? 'wizard-invite' : 'host-invite-slot');
    if (wizardScreen === 'server') show('wizard-saved-note', savedServers().entries.length > 0);
    if (wizardScreen === 'game') wizardGameServers();
    if (wizardScreen === 'ready') text('wizard-summary', wizardGame.name + ' · ' + wizardGame.server);
    if (wizardScreen === 'start') {
      show('wizard-host-start', !state.host.running && state.host.available);
      text('wizard-host-note', state.host.running ? 'Your server is already running.' : state.host.available ?
        'Start on ' + state.settings.host_address + (localBind(state.settings.host_address) ? ' (this computer only)' : '') + '?' : 'The host component is unavailable. You can start later from Your server.');
    }
    if (wizardScreen === 'share') {
      text('wizard-share-note', state.host.running ? '' : 'Your server is stopped. Start it from Your server to see the addresses to give friends.');
      renderInvite();
    }
    if (!$('wizard').open) $('wizard').showModal();
    $('wizard-title').focus();
  }
  function openWizard() {
    if (!state || busy || $('wizard').open) return;
    wizardServer = wizardGame = null;
    $('wizard-mode').value = state.settings.mode || 'play';
    for (const id of ['wizard-server-name', 'wizard-address', 'wizard-url', 'wizard-game-name', 'wizard-program']) $(id).value = '';
    wizardLaunch.load();
    $('wizard-game-server').value = ''; text('wizard-check-result', '');
    const bind = state.settings.host_address || '';
    $('wizard-scope').value = bind && !localBind(bind) ? 'network' : 'local';
    $('wizard-bind').value = localBind(bind) ? '' : bind;
    $('wizard-relay').checked = !!state.settings.host_relay;
    wizardScope();
    wizardStep(0);
  }
  function firstRun() {
    const s = state?.settings;
    if (s && !s.mode && !s.setup_done && !s.wizard_seen) openWizard();
  }
  async function wizardSettings(changes) {
    const next = await saveSettings({...state.settings, ...changes, wizard_seen: true});
    if (!next) return false;
    render(next);
    return true;
  }
  // Screen 3 offers the server saved on screen 2 first, then every other saved server.
  function wizardGameServers() {
    const select = $('wizard-game-server'), entries = savedServers().entries;
    const choices = entries.map(s => [JSON.stringify(ref(s)), serverChoiceLabel(s)]);
    const ids = choices.map(([id]) => id), fresh = wizardServer && JSON.stringify(wizardServer.saved);
    // A server just saved on screen 2 is chosen; otherwise Back and Next keep the choice made here.
    const pick = wizardServer?.fresh && ids.includes(fresh) ? fresh : ids.includes(select.value) ? select.value : ids.includes(fresh) ? fresh : ids[0] || '';
    fillChoices(select, choices, 'Choose a saved server', pick);
    if (wizardServer) wizardServer.fresh = false;
  }
  async function wizardSaveServer() {
    const address = $('wizard-address').value.trim();
    const fields = {name: $('wizard-server-name').value, server: address, statusURL: $('wizard-url').value, watching: false};
    // A player who already saved servers may leave the boxes empty and choose one on the next screen. Nothing is sent.
    if (!fields.name.trim() && !address && !fields.statusURL.trim() && savedServers().entries.length) return;
    if (!fields.name.trim()) throw new Error('The server name must be 1 to 64 characters.');
    if (!lanPortFrom(address)) throw new Error('Enter a host:port with a port from 1 to 65535.');
    const draft = JSON.stringify(serverFormBody(fields));
    if (wizardServer?.draft === draft) return;
    const index = wizardServer ? savedServers().entries.findIndex(e => sameTarget(e, wizardServer.saved.server, wizardServer.saved.status_url)) : -1;
    const next = await api.post('/api/servers/add', serverFormBody(fields, wizardServer?.saved));
    render(next);
    // Adds append. Use the server's normalized address pair, including on a retry.
    const entry = savedServers().entries.at(index);
    if (!entry || entry.name !== fields.name.trim()) throw new Error('The saved server list changed. Check the list before continuing.');
    wizardServer = {draft, saved: ref(entry), fresh: true};
  }
  async function wizardSaveGame() {
    const server = savedServers().entries.find(s => JSON.stringify(ref(s)) === $('wizard-game-server').value);
    if (!server) throw new Error('Choose the saved server this game uses.');
    const fields = {name: $('wizard-game-name').value, server: server.server, statusURL: server.status_url || '',
      player: '', title: '', ...wizardLaunch.read()};
    if (!fields.name.trim()) throw new Error('The game name must be 1 to 64 characters.');
    if (!/^(?:\/|[A-Za-z]:[\\/])/.test(fields.program.trim())) throw new Error('Enter the full path of the program Play starts.');
    const draft = JSON.stringify(gameFormBody(fields));
    if (wizardGame?.draft === draft) return;
    const body = gameFormBody(fields, wizardGame?.name);
    render(await api.post('/api/games/add', body));
    wizardGame = {draft, name: body.name, server: server.name + ' (' + server.server + ')'};
  }
  function finishWizard(skip) {
    const host = wizardScreen === 'share';
    wizardScreen = '';
    $('wizard').close();
    place('host-invite', 'host-invite-slot');
    setupLeft = !skip;
    render(state);
    if (skip) {
      $('setup-title').tabIndex = -1;
      $('setup-title').focus();
    } else if (host) navigate('host');
    else openGame(wizardGame.name);
  }
  async function wizardNext() {
    switch (wizardScreen) {
    case 'choice': {
      const mode = $('wizard-mode').value;
      if (settingsDirty && !await confirm('Discard unsaved settings?', 'Setup uses the saved settings.', 'Discard edits')) return;
      if (!await wizardSettings({mode, setup_done: !!state.settings.mode && state.settings.setup_done})) return;
      settingsDirty = false;
      fillSettings();
      break;
    }
    case 'server': await wizardSaveServer(); break;
    case 'game': await wizardSaveGame(); break;
    case 'host': {
      const network = $('wizard-scope').value === 'network';
      const address = network ? $('wizard-bind').value.trim() : (localBind(state.settings.host_address) ? state.settings.host_address : '');
      if (network && (!lanPortFrom(address) || localBind(address))) throw new Error('Enter a network IP address and port that friends can reach.');
      if (!await wizardSettings({host_address: address, host_relay: $('wizard-relay').checked})) return;
      break;
    }
    case 'start': break; // Moving on is never consent to start a server.
    case 'ready':
    case 'share':
      if (await wizardSettings({setup_done: true})) finishWizard(false);
      return;
    default: return;
    }
    wizardStep(wizardSteps().indexOf(wizardScreen) + 1);
  }
  function skipWizard(ask) {
    action(async () => {
      if (ask && !await confirm('Skip setup?', 'Already saved changes stay. Continue to Getting started?', 'Skip')) return;
      if (await wizardSettings({mode: state.settings.mode || 'play', setup_done: false})) finishWizard(true);
    });
  }
  $('wizard-scope').addEventListener('change', wizardScope);
  // Check it tries the typed pair once through the same isolated request as Check without saving. It saves nothing and
  // is the only thing on this screen that contacts the server.
  $('wizard-check').addEventListener('click', () => action(async () => {
    const pair = () => ({server: $('wizard-address').value.trim(), status_url: $('wizard-url').value.trim()}), target = pair();
    if (wizardScreen !== 'server') return null;
    if (!lanPortFrom(target.server)) throw new Error('Enter a host:port with a port from 1 to 65535.');
    text('wizard-check-result', 'Checking ' + target.server + '…');
    let p;
    try { p = await api.post('/api/play/preview', target); } catch (error) { text('wizard-check-result', ''); throw error; }
    const same = wizardScreen === 'server' && sameTarget(pair(), target.server, target.status_url);
    text('wizard-check-result', same ? [target.server, checkWords(p.status), pingWord(p.round_trip_ms), ...failureHints(p)].filter(Boolean).join(' · ') : '');
    return null;
  }));
  for (const id of ['wizard-address', 'wizard-url']) $(id).addEventListener('input', () => text('wizard-check-result', ''));
  $('wizard-host-start').addEventListener('click', () => action(async () => {
    if (wizardScreen !== 'start' || state.host.running || !state.host.available) return;
    const address = state.settings.host_address, publicBind = !localBind(address);
    if (publicBind && !await confirmPublicBind(address)) return;
    render(await api.post('/api/host/start', {confirm_public: publicBind}));
    wizardStep(3);
  }));
  $('wizard-next').addEventListener('click', () => {
    if (busy) return;
    const ready = wizardScreen === 'ready';
    text('wizard-error', '');
    action(wizardNext).then(() => {
      if (ready && !wizardScreen && currentPage === 'game') $('game-play').focus();
    });
  });
  $('wizard-back').addEventListener('click', () => wizardStep(wizardSteps().indexOf(wizardScreen) - 1));
  $('wizard-skip').addEventListener('click', () => skipWizard(false));
  $('wizard').addEventListener('cancel', event => { event.preventDefault(); skipWizard(true); });
  $('wizard').addEventListener('keydown', event => {
    if (event.defaultPrevented) return;
    if (event.repeat && (event.key === 'Escape' || event.key === 'Enter')) { event.preventDefault(); return; }
    if (event.key === 'Escape') { event.preventDefault(); skipWizard(true); }
    else if (event.key === 'Enter' && !event.target.closest('button, summary')) {
      event.preventDefault();
      $('wizard-next').click();
    }
  });
  for (const id of ['settings-wizard', 'words-wizard']) $(id).addEventListener('click', openWizard);

  function emptyGameSteps() {
    return [
      {title: 'Add a server', detail: 'Save the address your game uses.', done: !!savedServers().entries.length, button: '+ Add server', add: 'add-server'},
      {title: 'Add a game', detail: 'Choose its server and type the full program path.', button: '+ Add game', add: 'add-game'},
      {title: 'Press Play', detail: 'Open the game and press Play when you are ready.'}
    ];
  }
  function renderSetup() {
    const showing = !!state.settings.mode && !state.settings.setup_done && !setupLeft;
    show('setup', showing); show('workspace', !!state.settings.mode && !showing);
    if (!showing) return;
    const empty = personal(state.settings.mode) && !savedGames().entries.length && !savedGames().error;
    // In Both the list also holds the host rows, so it keeps the general title.
    text('setup-title', empty && state.settings.mode === 'play' ? 'Games · No games yet' : 'Get started.');
    const steps = setupSteps(state);
    if (empty) steps.splice(0, 3, ...emptyGameSteps());
    const key = JSON.stringify(steps); if (key === setupKey) return; setupKey = key;
    const done = steps.filter(s => s.done).length, rows = document.createDocumentFragment();
    text('setup-count', done + ' of ' + steps.length + ' done'); text('setup-skip', done === steps.length ? 'Finish setup' : 'Skip setup');
    for (const [i, step] of steps.entries()) {
      const row = node('li', undefined, 'setup-step'), body = node('div'), go = node('button', step.button);
      body.append(node('strong', (step.done ? 'Done: ' : 'To do: ') + (i + 1) + '. ' + step.title), node('span', step.detail, 'muted'));
      row.append(body);
      if (step.button) {
        go.type = 'button';
        go.addEventListener('click', () => {
          setupLeft = true; render(state);
          if (step.add) $(step.add).click();
          else navigate(step.page);
        });
        row.append(go);
      }
      rows.append(row);
    }
    $('setup-list').replaceChildren(rows);
  }
  const savedServers = () => state.servers || {entries: [], error: '', max: 64};
  const ref = e => ({server: e.server, status_url: e.status_url || ''});
  let editingServer = null;
  function serverFormBody({name, server, statusURL, watching}, replace) {
    const body = {name: name.trim(), server: server.trim(), status_url: statusURL.trim(), partner: watching};
    if (replace) body.replace = replace;
    return body;
  }
  function resetServerForm() {
    editingServer = null;
    $('servers-form').reset();
    show('servers-link-note', false);
    text('server-save', 'Add server');
    show('server-edit-cancel', false);
  }
  function editServer(e) {
    editingServer = ref(e);
    $('server-name').value = e.name;
    $('server-address').value = e.server;
    $('server-status-url').value = editingServer.status_url;
    $('server-watch-rooms').checked = e.partner === true;
    text('server-save', 'Save changes');
    show('server-edit-cancel', true);
    $('server-name').focus();
  }
  // Fills in the Add server form from a checked link offer and moves focus there. It saves and contacts nothing.
  function applyAddOffer(fields) {
    if (!state) return;
    if (fields.refused) { message(LINK_REFUSED); return; }
    if (!personal(state.settings.mode)) { message(addOfferElsewhere(fields)); return; }
    setupLeft = true; render(state); navigate('addserver', false, $('add-server'));
    resetServerForm();
    $('server-name').value = fields.name;
    $('server-address').value = fields.server;
    $('server-status-url').value = '';
    $('server-watch-rooms').checked = false;
    text('server-save', 'Add server');
    show('server-edit-cancel', true);
    text('servers-link-note', addOfferNote(fields)); show('servers-link-note', true);
    $('server-name').focus();
  }
  // Preselects Play from a checked join link: the Game server box (with the saved server's status URL when the address is
  // saved), the title communication ID and the rooms filter. It saves, checks and contacts nothing, and starts no game; the
  // person presses Save & check server. An address that is not saved is offered to the Add server form, never saved here.
  // The room to show is kept apart from the typed filter, as linkedRoom, and matches one room ID exactly.
  let joinOffer = null, joinSavedAtLink = false, linkedRoom = '', joinAt = 0, joinTitleBefore = '';
  const joinSaved = fields => (savedServers().entries || []).find(e => e.server === fields.server) || null;
  function applyJoinOffer(fields) {
    if (!state) return;
    if (!personal(state.settings.mode)) { message(joinOfferElsewhere(fields)); return; }
    setupLeft = true; render(state); navigate('play', false);
    const saved = joinSaved(fields);
    $('play-server').value = fields.server; $('play-status-url').value = saved ? saved.status_url || '' : ''; playDirty = true; syncPicked();
    if (!joinOffer) joinTitleBefore = $('play-title-id').value;
    $('play-title-id').value = fields.title; $('play-filters').open = true;
    joinOffer = fields; joinSavedAtLink = !!saved; linkedRoom = fields.room; joinAt = Date.now();
    renderRooms(); renderPartners(); controls();
    $('play-join-room').value = fields.room; text('play-join-copy-note', '');
    renderJoin();
    const matches = (state.games?.entries || []).filter(g => g.title_id === fields.title);
    const game = matches.find(g => g.name === $('play-join-game').value && g.program) ||
      matches.find(g => g.server === fields.server) || matches[0];
    if (game) openGame(game.name);
    $('play-join-title').focus();
  }
  // Rewritten from the current state on every refresh, so the panel follows a Save & check or an Add server.
  function renderJoin() {
    show('play-join', !!joinOffer); if (!joinOffer) return;
    const saved = joinSaved(joinOffer), target = !playDirty && state.settings.server === joinOffer.server;
    const entries = (state.games && state.games.entries) || [], game = entries.find(g => g.title_id === joinOffer.title && g.server === joinOffer.server) || null;
    text('play-join-note', joinOfferNote(joinOffer, saved, target || (!!saved && !joinSavedAtLink), target)); text('play-join-launch', joinLaunchNote(joinOffer, game, joinPlayGames(joinOffer, entries).length > 0));
    show('play-join-add', !saved);
    renderJoinPlay();
  }
  function clearLinkedRoom() { linkedRoom = ''; renderRooms(); }
  // Dismiss puts the Play boxes back to the saved server and status URL, and the title box back to what it held before the
  // link, so no press of Enter afterwards saves or contacts the link's server once its panel is gone.
  function dismissJoin() {
    joinOffer = null; linkedRoom = ''; renderJoinPlay();
    if (currentPage === 'game') renderGamePage();
    $('play-server').value = state.settings.server || ''; $('play-status-url').value = state.settings.status_url || ''; $('play-title-id').value = joinTitleBefore;
    playDirty = false; syncPicked(); renderRooms(); renderPartners(); renderJoin(); controls();
    focusPage();
  }
  function serverStatus(c) { return node('span', statusWord(c.status), statusTone(c.status)); }
  function serverPing(c) { const word = c.status === 'reachable' ? pingWord(c.round_trip_ms) : ''; return word ? node('span', word, pingTone(c.round_trip_ms)) : '—'; }
  // The words shown after Copy address: what was copied, or how to copy by hand when the browser refused.
  // Declared, not assigned, so the exported copyAddressNote can use it before the page code runs.
  function blockedCopy(what) { return 'Copying was blocked here. The ' + what + ' is selected: press Ctrl+C (Cmd+C on a Mac) to copy it.'; }
  function copyAddressNote(result, address) { return result === 'copied' ? address + ' copied.' : blockedCopy('address'); }
  // Copy a read-only field. When the browser refuses the clipboard, select the text so Ctrl+C works.
  async function copyField(id, note, copied, what) {
    const field = $(id), result = await copyText(field.value, navigator.clipboard);
    if (result === 'copied') { text(note, copied); return; }
    field.focus(); field.select(); text(note, blockedCopy(what));
  }
  function copyAddressLabel(name) { return 'Copy address of ' + clean(name); }
  function copyNote(value) { text('servers-copy-note', value); show('servers-copy-note', !!value); }
  // Copies only the game server address. Nothing is contacted or saved, and the page is not marked as edited.
  function copyButton(entry, target) {
    const b = node('button', 'Copy address'); b.type = 'button'; b.setAttribute('aria-label', copyAddressLabel(entry.name));
    b.addEventListener('click', async () => {
      const result = await copyText(entry.server, navigator.clipboard);
      if (result !== 'copied') { const selection = getSelection(), range = document.createRange(); range.selectNodeContents(target); selection.removeAllRanges(); selection.addRange(range); }
      copyNote(copyAddressNote(result, entry.server));
    });
    return b;
  }
  function serverButton(label, entry, run) { const b = node('button', label); b.type = 'button'; b.dataset.mutates = ''; b.addEventListener('click', () => action(() => run(entry), null)); return b; }
  // One line per server: the sparkline (named in words for screen readers), the plain line and how long ago the newest check ran.
  function serverHistory(h) {
    if (!historyCount(h)) return '—';
    const cell = node('span', undefined, 'history'), spark = node('span', historySpark(h), 'spark');
    spark.setAttribute('role', 'img'); spark.setAttribute('aria-label', historySparkLabel(h));
    const age = node('span', historyAge(h, Date.now()), 'muted'); age.dataset.historyAt = String(h.last_at || 0);
    cell.append(spark, ' ', node('span', historyLine(h)), node('br'), age); return cell;
  }
  // Runs on every render, so the age moves with each poll without rebuilding the table. There is no timer.
  function renderHistoryAges() {
    const now = Date.now();
    for (const span of $('servers-body').querySelectorAll('[data-history-at]')) { const next = historyAge({last_at: Number(span.dataset.historyAt)}, now); if (span.textContent !== next) span.textContent = next; titled(span, Number(span.dataset.historyAt)); }
    renderAges();
  }
  function renderHistoryConfirm() { show('servers-history-confirm', historyConfirming); }
  function renderServers() {
    const list = savedServers(), key = JSON.stringify(list); if (key === serversKey) return; serversKey = key; copyNote('');
    const picker = $('target-choice'), choices = list.entries.map(s => [JSON.stringify(ref(s)), serverChoiceLabel(s)]);
    fillChoices(picker, choices, 'Choose a saved server', choices.some(([id]) => id === picker.value) ? picker.value : '');
    text('servers-total', list.entries.length + ' of ' + list.max);
    show('servers-empty', !list.error && !list.entries.length);
    text('servers-problem', list.error || list.history_error || '');
    $('servers-list').replaceChildren(...list.entries.map(e => {
      const li = node('li'), button = node('button', serverChoiceLabel(e));
      button.type = 'button';
      button.addEventListener('click', () => openServer(JSON.stringify(ref(e))));
      li.append(button, node('span', ' ' + checkWords(e.check.status), statusTone(e.check.status)));
      li.dataset.find = (e.name + ' ' + e.server + ' ' + (e.status_url || '')).toLowerCase();
      return li;
    }));
    filterList('servers-list', 'servers-search', 'servers-matches');
    text('servers-count', list.entries.length + ' of ' + list.max); text('servers-error', list.error); show('servers-error', !!list.error);
    text('servers-history-note', list.history_error || ''); show('servers-history-note', !!list.history_error);
    tableRows('servers-body', list.entries, 8, 'No saved servers yet. Add one above.', e => {
      const name = node('span', e.name), address = node('span'), addressText = node('span', e.server); address.append(addressText); if (e.status_url) { address.append(node('br'), node('span', e.status_url, 'muted')); }
      if (addressTag(e)) name.append(' ', node('span', addressTag(e), 'tag'));
      if (e.partner) { name.append(node('br'), node('span', 'Watching rooms')); }
      const buttons = node('span', undefined, 'actions');
      const edit = serverButton('Edit', e, editServer); edit.setAttribute('aria-label', 'Edit ' + clean(e.name));
      buttons.append(copyButton(e, addressText), serverButton('Check', e, checkServer), serverButton('Use', e, useServer), edit, serverButton('Remove', e, removeServer));
      if (historyCount(e.history)) { const clear = serverButton('Clear', e, clearServerHistory); clear.setAttribute('aria-label', 'Clear check history of ' + clean(e.name)); buttons.append(clear); }
      return [name, address, serverStatus(e.check), (e.check.status === 'unavailable' || e.check.status === 'reachable') && e.check.checked_at ? ago(e.check.checked_at) : 'Never', serverPing(e.check), e.check.status === 'reachable' && !e.check.no_room_list ? String(e.check.rooms) : '—', serverHistory(e.history), buttons];
    });
    controls();
  }
  // The Play page's saved-server picker. Options are rebuilt only when the entries' names or addresses change (a check result does not),
  // so a poll never closes an open list or moves focus. Choosing an entry only fills the two fields; nothing is contacted.
  let pickerKey = '', pickerEntries = [];
  function addressTag(e) {
    if (localBind(e.server)) return 'this computer';
    return e.local ? 'local network address' : '';
  }
  const sameTarget = (e, server, statusURL) => e.server === server && (e.status_url || '') === statusURL;
  // Show the entry whose address and status URL are in the fields, or the prompt when none matches (typed, edited or removed since).
  function syncPicked() {
    const select = $('play-saved-select'), server = $('play-server').value, statusURL = $('play-status-url').value;
    const index = pickerEntries.findIndex(e => sameTarget(e, server, statusURL)), value = index >= 0 ? String(index) : '';
    if (select.value !== value) select.value = value;
    if (index < 0) text('play-saved-note', '');
  }
  function renderPicker() {
    const list = savedServers(), entries = (list.entries || []).slice(0, list.max || 64);
    show('play-saved-pick', entries.length > 0); show('play-saved-empty', entries.length === 0 && !list.error);
    const key = JSON.stringify(entries.map(e => [e.name, e.server, e.status_url || '', !!e.local]));
    if (key === pickerKey) return; pickerKey = key;
    const select = $('play-saved-select'), chosen = select.value === '' ? null : pickerEntries[Number(select.value)];
    pickerEntries = entries;
    const fragment = document.createDocumentFragment(), prompt = node('option', 'Choose a saved server'); prompt.value = ''; fragment.append(prompt);
    for (const [i, e] of entries.entries()) { const option = node('option', e.name + ' · ' + e.server + (addressTag(e) ? ' · ' + addressTag(e) : '')); option.value = String(i); fragment.append(option); }
    select.replaceChildren(fragment);
    const kept = chosen ? entries.findIndex(e => sameTarget(e, chosen.server, chosen.status_url || '')) : -1;
    select.value = kept >= 0 ? String(kept) : '';
    syncPicked();
  }
  let serverKey = '';
  const activeServer = () => savedServers().entries.find(e => JSON.stringify(ref(e)) === serverKey);
  function openServer(key) {
    const button = [...$('nav-servers').children].find(li => li.firstChild.dataset.item === key)?.firstChild;
    if (!button) return;
    // The page's item is always shown: showPage filters the sidebar again once it is the open item.
    noteRecent('Servers', key);
    if (button.parentNode.hidden) search.value = '';
    serverKey = key;
    $('server-details').open = false;
    $('server-room-text').value = '';
    $('server-title-id').value = linkedRoom && joinOffer?.server === activeServer().server ? joinOffer.title : '';
    $('server-room-free').checked = $('server-boards').checked = false;
    $('server-board-id').value = '0';
    text('server-copied', '');
    navigate('server', true, button);
  }
  function renderServerPage() {
    const server = activeServer(), c = server.check, answered = c.status === 'reachable';
    text('server-heading', server.name);
    text('server-result', checkWords(c.status));
    tone('server-result', statusTone(c.status));
    text('server-age', c.checked_at ? 'Checked ' + ageWords(c.checked_at, Date.now()) : ''); titled('server-age', c.checked_at);
    text('server-hints', failureHints({...c, used_status_url: !!server.status_url}).join(' '));
    text('server-ping', answered && pingWord(c.round_trip_ms) || '—');
    tone('server-ping', answered ? pingTone(c.round_trip_ms) : '');
    text('server-room-count', answered && !c.no_room_list ? c.rooms : '—');
    text('server-local', addressTag(server)); show('server-local', !!addressTag(server));
    show('server-status-box', !!server.status_url);
    const fields = {'server-endpoint': server.server, 'server-url': server.status_url || ''};
    for (const [id, value] of Object.entries(fields)) if ($(id).value !== value) $(id).value = value;
    $('server-watch').checked = !!server.partner;
    show('server-clear', historyCount(server.history) > 0);
    text('server-history-error', savedServers().history_error || '');
    const history = $('server-history'), key = JSON.stringify([server.history, historyAge(server.history, Date.now())]);
    if (history.dataset.key !== key) {
      history.dataset.key = key;
      history.replaceChildren(serverHistory(server.history));
    }
    const names = savedGames().entries.filter(g => sameTarget(g, server.server, server.status_url || '')).map(g => g.name);
    const links = $('server-games'), games = JSON.stringify(names);
    if (links.dataset.key !== games) {
      links.dataset.key = games;
      links.replaceChildren(...names.map(name => {
        const button = node('button', name);
        button.type = 'button';
        button.addEventListener('click', () => openGame(name));
        return button;
      }));
      if (!names.length) links.append(node('span', 'No games use this server yet.', 'muted'));
    }
    renderRoomView('server', server);
  }
  for (const [button, id] of [['server-copy', 'server-endpoint'], ['server-url-copy', 'server-url']]) {
    $(button).addEventListener('click', async () => {
      const field = $(id), value = field.value, result = await copyText(value, navigator.clipboard);
      if (value !== field.value || currentPage !== 'server') return;
      if (result !== 'copied') { field.focus(); field.select(); }
      text('server-copied', copyAddressNote(result, value));
    });
  }
  $('server-linked-clear').addEventListener('click', () => {
    clearLinkedRoom();
    renderRoomView('server', activeServer());
    $('server-room-text').focus();
  });
  $('server-room-filter').addEventListener('input', () => renderRoomView('server', activeServer()));
  $('server-title-id').addEventListener('input', renderDoctor);
  $('server-clear').addEventListener('click', () => action(() => clearServerHistory(activeServer())));
  $('server-remove').addEventListener('click', () => action(() => removeServer(activeServer())));
  $('server-edit').addEventListener('click', () => action(async () => {
    const server = activeServer();
    if ($('server-page-editor').contains($('server-editor'))) { $('server-name').focus(); return; }
    if ((editingServer || $('server-name').value || $('server-address').value || $('server-status-url').value || $('server-watch-rooms').checked) &&
        !await confirm('Discard this edit?', 'Editing this server replaces your unfinished server form.', 'Discard edit')) return;
    resetServerForm();
    place('server-editor', 'server-page-editor');
    editServer(server);
  }));
  $('server-watch').addEventListener('change', () => {
    const e = activeServer(), watching = $('server-watch').checked;
    const body = serverFormBody({name: e.name, server: e.server, statusURL: e.status_url || '', watching}, ref(e));
    action(() => api.post('/api/servers/add', body)).then(() => {
      if (currentPage === 'server') renderServerPage();
      if (editingServer && sameTarget(e, editingServer.server, editingServer.status_url)) $('server-watch-rooms').checked = !!gameServer(e)?.partner;
    });
  });
  // Browsers blur a focused button when controls() disables it during a request.
  // Restore it only if the user has not moved on while waiting for the result.
  // find gives the button again afterwards, for a list that may have been redrawn meanwhile (Home's cards); a focus
  // left on a button the redraw removed counts as dropped.
  async function checkInPlace(id, check, find = null) {
    const button = typeof id === 'string' ? $(id) : id, focused = document.activeElement === button, page = currentPage;
    const playing = id === 'game-play' || button.dataset.act === 'play', name = id === 'game-play' && gameName;
    await action(check);
    const target = find ? find() : button;
    if (!focused || !target || page !== currentPage || target.disabled || (id === 'game-play' && gameName !== name)) return;
    const dialog = $('confirm-dialog'), lost = document.activeElement === document.body || !document.body.contains(document.activeElement);
    if (lost || (playing && !dialog.open && dialog.contains(document.activeElement))) {
      target.focus({preventScroll: !playing});
    }
  }
  function checkCurrentServer() {
    const title = $('server-title-id').value.trim(), board = Number($('server-board-id').value || 0), boards = $('server-boards').checked;
    return checkServer(activeServer(), title || board || boards ? {title, board, boards} : {});
  }
  submit('server-filters', checkCurrentServer);
  $('server-check').addEventListener('click', () => {
    if ($('server-filters').checkValidity()) checkInPlace('server-check', checkCurrentServer);
    else { $('server-details').open = true; $('server-filters').reportValidity(); }
  });
  $('target-use').addEventListener('click', () => action(() => {
    const entry = savedServers().entries.find(s => JSON.stringify(ref(s)) === $('target-choice').value);
    if (!entry) throw new Error('Choose a saved server.');
    return useServer(entry);
  }));
  $('servers-add').addEventListener('click', () => $('add-server').click());
  $('servers-find').addEventListener('click', () => {
    $('add-server').click();
    if (currentPage === 'addserver') $('lan-find').click();
  });
  $('servers-form').addEventListener('input', () => show('preview-result', false));
  $('server-preview').addEventListener('click', () => action(async () => {
    const pair = () => ({server: $('server-address').value.trim(), status_url: $('server-status-url').value.trim()});
    const target = pair();
    show('preview-result', false);
    const p = await api.post('/api/play/preview', target);
    if (currentPage !== 'addserver' || !sameTarget(pair(), target.server, target.status_url)) return;
    text('preview-status', [target.server, checkWords(p.status), pingWord(p.round_trip_ms), roomsNote(p), ...failureHints(p)].filter(Boolean).join(' · '));
    renderPublicRows('preview', target, p.rooms || [], p.boards || []);
    show('preview-result', true);
  }));

  // Games: a name, a saved server, an optional online ID and an optional program. Use fills the Play target and the online
  // ID; nothing is contacted. Play asks the app to start the saved program; the page itself never starts anything.
  const savedGames = () => state.games || {entries: [], error: '', max: 64};
  let editingGame = null, gameServerEntries = [];
  const MAX_GAME_ARGS = 32;
  function argBox(value) {
    const input = node('input'); input.className = 'game-arg'; input.maxLength = 1024; input.autocomplete = 'off'; input.value = value; input.setAttribute('aria-label', 'Argument');
    return input;
  }
  function setArgBoxes(values) { $('game-args').replaceChildren(...values.map(argBox)); show('game-args-none', !values.length); }
  const argValues = () => [...$('game-args').querySelectorAll('input.game-arg')].map(input => input.value);
  function resetGameForm() {
    editingGame = null; $('games-form').reset(); gameLaunch.load();
    show('game-new-box', false);
    restoreGameForm();
    text('game-save', 'Add game'); show('game-edit-cancel', false);
  }
  function editGame(e, focus = true) {
    editingGame = e.name;
    $('game-new-address').value = '';
    show('game-new-box', false);
    const entries = savedServers().entries || [], index = entries.findIndex(s => s.server === e.server && (s.status_url || '') === (e.status_url || ''));
    $('game-name').value = e.name; $('game-server').value = index >= 0 ? String(index) : ''; $('game-player').value = e.player_name || ''; $('game-title-id').value = e.title_id || '';
    gameLaunch.load(e); $('game-allow-shared').checked = e.allow_shared === true;
    text('game-save', 'Save changes'); show('game-edit-cancel', true);
    if (focus) $('game-name').focus();
    return null;
  }
  // Play from the game page or the Games table: the game's own saved server and title ID, no room. The app shows the full program path and
  // asks once before it first starts a program, and again after the path or the file changes.
  async function playGame(e, values = {server: e.server, title: e.title_id || '', room: ''}, link = false) {
    const body = playBody(e, values, link);
    let next = await api.post('/api/games/play', body);
    if (next && typeof next.confirm === 'string' && next.confirm) {
      if (!await confirm('Start this program?', playConfirmText(e.name, next.program, next.args, next.allow_shared === true), 'Start it')) return null;
      next = await api.post('/api/games/play', {...body, confirm: next.confirm});
      if (next && next.confirm) throw new Error('The program file changed while you were asked. Press Play again.');
    }
    if (next?.restart) {
      const target = values.server + (values.room ? ' · room ' + values.room : '');
      const reason = 'RecompLauncher is already open. Restart it to use ' + target + ' for ' + clean(e.name) +
        '. Finish active games and save your work first. Cancel leaves the launcher open.';
      if (!await confirm('Restart RecompLauncher?', reason, 'Restart and play')) return null;
      next = await api.post('/api/games/play', {...body, restart: next.restart});
      if (next?.confirm || next?.restart) throw new Error('The launcher changed. Review the game and press Play again.');
    }
    message((savedLauncher(e) ? 'Asked RecompLauncher to start ' : 'Started ') + e.name + '. ' + playStarts(e, values));
    return next;
  }
  function gameButton(label, entry, run) { const b = node('button', label); b.type = 'button'; b.dataset.mutates = ''; b.addEventListener('click', () => action(() => run(entry), null)); return b; }
  $('home-add-game').addEventListener('click', () => $('add-game').click());
  $('home-all-games').addEventListener('click', () => navigate('games'));
  $('games-add').addEventListener('click', () => $('add-game').click());
  $('games-sort').addEventListener('change', renderGamesPage);
  $('games-search').addEventListener('input', () => filterList('games-list', 'games-search', 'games-matches'));
  $('servers-search').addEventListener('input', () => filterList('servers-list', 'servers-search', 'servers-matches'));
  // What a Home card shows for a saved game: its state and its server's last check, in the glossary's words, and which
  // button it offers: play (the game page's Play), program (Set the program) or none when its server was removed.
  function homeCard(game, server) {
    const status = server && server.check ? server.check.status : '';
    return {
      state: !server ? ['✕ Server removed', 'tone-alert'] : game.program ? ['▶ Ready', 'tone-good'] : ['! No program', 'tone-warn'],
      server: server ? [checkWords(status), statusTone(status)] : null,
      act: !server ? '' : game.program ? 'play' : 'program'
    };
  }
  const homeButton = (name, act) => [...$('home-games').querySelectorAll('button')].find(b => b.dataset.item === name && b.dataset.act === act);
  // Home's buttons. Open game opens the same page as the sidebar. Play is the game page's Play: the same request and
  // confirmation, and focus goes back to the card's Play afterwards. Set the program opens the game's Details with the
  // program box focused, as the game page does. A click elsewhere on a card does nothing.
  function homeAction(name, act) {
    const game = savedGames().entries.find(g => g.name === name);
    if (!game || busy) return;
    if (act === 'open') { openGame(name); return; }
    if (act === 'program') { openGame(name); if (gameName === name) action(() => editHere('game-program')); return; }
    if (!game.program || !gameServer(game)) return;
    checkInPlace(homeButton(name, 'play'), () => playGame(game), () => homeButton(name, 'play'));
  }
  let homeKey = '';
  function renderHomeGames(entries) {
    // The three most recent games, in their saved order.
    const list = $('home-games'), limit = 3, recent = new Set(recentList('Games', entries, limit)), shown = entries.filter(e => recent.has(e.name));
    const cards = shown.map(game => { const server = gameServer(game); return [game.name, server ? server.name + ' · ' + server.server : '', homeCard(game, server), savedLauncher(game) ? 1 : 0]; });
    show('home-empty', !entries.length);
    tone('home-add-game', entries.length ? '' : 'primary');
    show('home-all-games', entries.length > limit);
    // Redrawn only when a card's words change, so an idle poll leaves the cards and their focus alone.
    const key = JSON.stringify(cards); if (key === homeKey) return; homeKey = key;
    const active = document.activeElement, focus = list.contains(active) ? [active.dataset.item, active.dataset.act] : null;
    list.replaceChildren(...cards.map(([name, where, card, launcher]) => {
      const row = node('li', undefined, 'home-game'), shownName = clean(name);
      const letter = node('span', (Array.from(shownName)[0] || '?').toUpperCase(), 'nav-letter');
      letter.setAttribute('aria-hidden', 'true');
      const info = node('div', undefined, 'home-game-info'), state = node('p', undefined, 'home-game-state');
      state.append(node('span', card.state[0], card.state[1]));
      if (card.server) state.append(node('span', ' · '), node('span', card.server[0], card.server[1]));
      info.append(node('strong', shownName), node('small', where || 'Choose a new server'), state);
      const buttons = node('div', undefined, 'actions');
      const button = (label, act, aria, className) => {
        const b = node('button', label, className); b.type = 'button'; b.dataset.item = name; b.dataset.act = act;
        b.setAttribute('aria-label', aria);
        if (act !== 'open') b.dataset.mutates = '';
        b.addEventListener('click', () => homeAction(name, act));
        buttons.append(b);
      };
      if (card.act === 'play') button('▶ Play', 'play', 'Play ' + shownName + (launcher ? ' via RecompLauncher' : ''), 'primary');
      if (card.act === 'program') button('Set the program', 'program', 'Set the program for ' + shownName);
      button('Open game ›', 'open', 'Open ' + shownName);
      row.append(letter, info, buttons);
      return row;
    }));
    if (focus) (homeButton(focus[0], focus[1]) || homeButton(focus[0], 'open') || $('home-add-game')).focus();
  }
  function renderGames() {
    const list = savedGames(), key = JSON.stringify(list); if (key === gamesKey) return; gamesKey = key;
    text('games-count', list.entries.length + ' of ' + list.max); text('games-error', list.error); show('games-error', !!list.error);
    tableRows('games-body', list.entries, 4, 'No games yet. Add one above.', e => {
      const open = node('button', e.name, 'game-open'); open.type = 'button';
      open.addEventListener('click', () => openGame(e.name));
      const name = node('span'), server = node('span', e.server_name || 'Server removed from your saved servers');
      name.append(open);
      if (e.title_id) name.append(node('br'), node('small', e.title_id, 'muted'));
      if (e.program) name.append(node('br'), node('small', 'Starts ' + e.program + (e.allow_shared ? ' (other users may be able to change it)' : ''), 'muted'));
      if (e.server_name) { server.append(node('br'), node('span', e.server, 'muted')); }
      const buttons = node('span', undefined, 'actions');
      if (e.program && e.server_name) {
        const via = savedLauncher(e) ? ' via RecompLauncher' : '';
        const play = gameButton('Play' + via, e, playGame);
        play.setAttribute('aria-label', 'Play ' + clean(e.name) + via); buttons.append(play);
      }
      const edit = gameButton('Edit', e, editGame); edit.setAttribute('aria-label', 'Edit ' + clean(e.name));
      if (e.server_name) buttons.append(gameButton('Use', e, useGame));
      buttons.append(edit, gameButton('Remove', e, removeGame));
      return [name, server, e.player_name || 'App setting', buttons];
    });
    for (const [index, row] of [...$('games-body').rows].entries()) {
      const game = list.entries[index];
      if (game) row.addEventListener('click', event => {
        if (!event.target.closest('button')) openGame(game.name);
      });
    }
    controls();
  }
  // The server drop-down of the add form: rebuilt only when the saved servers' names or addresses change.
  function renderGameServers() {
    const list = savedServers(), entries = (list.entries || []).slice(0, list.max || 64), key = JSON.stringify(entries.map(e => [e.name, e.server, e.status_url || '']));
    if (key === gameServerKey) return; gameServerKey = key;
    const select = $('game-server'), chosen = select.value;
    const previous = chosen !== '' && gameServerEntries[Number(chosen)];
    const kept = previous ? entries.findIndex(e => sameTarget(e, previous.server, previous.status_url || '')) : -1;
    gameServerEntries = entries;
    const choices = entries.map((s, i) => [String(i), serverChoiceLabel(s)]);
    choices.push(['new', '+ Add a new server']);
    fillChoices(select, choices, 'Choose a saved server', chosen === 'new' ? chosen : kept >= 0 ? String(kept) : '');
  }
  function serverChoiceLabel(s) {
    return s.name + ' · ' + s.server + (s.status_url ? ' · ' + s.status_url : '') + (addressTag(s) ? ' · ' + addressTag(s) : '');
  }
  // Resolve the page by saved name on each refresh. A server is identified by
  // both addresses, even when two rows have the same name or game address.
  let gameName = '', gameTrophiesKey = '';
  const activeGame = () => savedGames().entries.find(g => g.name === gameName);
  const gameHasInvite = game => joinOffer && game?.title_id === joinOffer.title;
  const gameServer = game => game && savedServers().entries.find(s => sameTarget(s, game.server, game.status_url || ''));
  const editingHere = () => $('game-editor').contains($('games-form'));
  function gameDetails(open) {
    show('game-details', open);
    $('game-details-toggle').setAttribute('aria-expanded', String(open));
  }
  function restoreGameForm() {
    if (editingHere()) {
      const line = $('games-line-box');
      line.parentNode.insertBefore($('games-form'), line);
      show('game-saved-details', true);
    }
  }
  function leaveGame() {
    restoreGameForm();
    gameName = '';
  }
  function openGame(name) {
    const button = [...$('nav-games').children].find(li => li.firstChild.dataset.item === name)?.firstChild;
    if (!button) return;
    noteRecent('Games', name);
    if (button.parentNode.hidden) search.value = '';
    restoreGameForm();
    gameName = name;
    gameDetails(false);
    $('game-room-text').value = ''; $('game-room-free').checked = false;
    $('game-board-id').value = '0'; $('game-boards').checked = false;
    text('game-copy-note', '');
    navigate('game', true, button);
  }
  // Edit the same form on either page. Leaving the game returns any draft to Play.
  async function editHere(focus = 'game-name') {
    const game = activeGame();
    if (editingGame !== game.name && (editingGame || gameLaunch.dirty() || $('game-name').value || $('game-program').value || $('game-server').value ||
        $('game-new-address').value || $('game-player').value || $('game-title-id').value || argValues().length || $('game-allow-shared').checked)) {
      if (!await confirm('Discard this edit?', 'Editing this game replaces the unfinished Games form on Play.', 'Discard edit')) return;
    }
    gameDetails(true);
    show('game-saved-details', false);
    place('games-form', 'game-editor');
    if (editingGame !== game.name) editGame(game, false);
    if (focus === 'game-server') {
      const choice = $('game-server');
      if (!savedServers().entries.length) choice.value = 'new';
      if (choice.value === 'new') {
        show('game-new-box', true);
        focus = 'game-new-address';
      }
    }
    $(focus).focus();
  }
  function fillChoices(select, choices, prompt, value) {
    const key = JSON.stringify([choices, prompt]);
    if (select.dataset.key !== key) {
      select.dataset.key = key;
      select.replaceChildren(...[['', prompt], ...choices].map(([id, label]) => {
        const option = node('option', label); option.value = id; return option;
      }));
    }
    if (select.value !== value) select.value = value;
  }
  function renderGameTrophies(game) {
    const titles = state.profile?.titles || [];
    const key = JSON.stringify([game.title_id, game.trophy_id, titles]);
    if (key === gameTrophiesKey) return;
    gameTrophiesKey = key;
    // Catalog IDs can be mixed case and longer than a communication ID.
    // Prefer an exact match, folding case only for an unambiguous match.
    const matches = titles.filter(t => game.title_id && titleKey(t.catalog.title_id) === titleKey(game.title_id));
    const matched = matches.find(t => t.catalog.title_id === game.title_id) || (matches.length === 1 && matches[0]);
    const chosen = titles.find(t => t.catalog.title_id === game.trophy_id), title = matched || chosen;
    show('game-list-label', !matched && titles.length > 0);
    fillChoices($('game-list'), titles.map(({catalog: c}) => [c.title_id, c.name + ' · ' + c.title_id]), 'Choose a trophy list', chosen?.catalog.title_id || '');
    show('game-trophy-table', !!title);
    const count = (title?.unlocks || []).filter(u => u.unlocked).length;
    text('game-trophies-note', title ? title.catalog.name + ' · ' + count + ' of ' + title.catalog.trophies.length + ' reported' :
      titles.length ? 'No matching list. Your choice is saved with this game.' : 'Add a trophy list in Trophies.');
    trophyRows('game-trophies', title);
  }
  const roomViews = new Map();
  // A subsequent check of another game replaces the saved result. Remember a
  // definitive empty answer only while it can mask an older watched room.
  // Keys disappear with the feed or its rows. No player data is retained.
  const roomKey = (server, title) => JSON.stringify([server.server, server.status_url || '', title]);
  let clearedRooms = new Map();
  function rememberEmptyChecks() {
    const next = new Map();
    for (const feed of state.partners || []) {
      const here = e => sameTarget(e, feed.server, feed.status_url || '');
      const check = savedServers().entries.find(here)?.check;
      const play = here(state.settings) && state.play.address === feed.server ? state.play : null;
      for (const title of new Set((feed.rooms || []).map(r => titleKey(r.title)))) {
        if (!title) continue;
        const key = roomKey(feed, title);
        let at = clearedRooms.get(key) || 0;
        if (check?.status === 'reachable' && !check.no_room_list && check.rooms === 0 &&
            coversTitle(check.query_title, check.room_list, title)) at = Math.max(at, check.checked_at);
        if (play?.status === 'reachable' && (play.titled || play.source === 'status_page') && !play.more &&
            play.rooms?.length === 0 && coversTitle(play.query_title, play.rooms, title)) at = Math.max(at, play.checked_at);
        if (at && at >= feed.checked_at) next.set(key, at);
      }
    }
    clearedRooms = next;
  }
  function renderGameRooms(game, server) {
    renderRoomView('game', server, game);
  }
  function renderRoomView(page, server, game) {
    const id = titleKey(game?.title_id), check = server?.check;
    const here = e => server && sameTarget(e, server.server, server.status_url || '');
    const target = here(state.settings);
    const play = target && state.play.address === server.server && state.play.checked_at ? state.play : null;
    const feed = (state.partners || []).find(here);
    const linked = !game && linkedRoom && joinOffer?.server === server.server ? linkedRoom : '';
    const wanted = id || (linked && titleKey(joinOffer.title));
    // Resolve scope before freshness. Stable ties prefer saved, then Play, then the watched feed.
    const sources = [];
    if (check?.status === 'reachable' && !check.no_room_list && coversTitle(check.query_title, check.room_list, wanted)) {
      const rows = check.room_list || [];
      sources.push({rooms: rows, checked_at: check.checked_at, more: check.rooms > rows.length});
    }
    if (play?.status === 'reachable' && (play.titled || play.source === 'status_page') &&
        coversTitle(play.query_title, play.rooms, wanted)) sources.push(play);
    const clearedAt = feed && wanted && clearedRooms.get(roomKey(feed, wanted));
    if (clearedAt) sources.push({rooms: [], checked_at: clearedAt});
    else if (feed && ['reachable', 'out_of_date'].includes(feed.status)) sources.push(feed);
    const list = sources.sort((a, b) => (b.checked_at || 0) - (a.checked_at || 0))[0];
    const matching = (list?.rooms || []).filter(r => !game || (id && titleKey(r.title) === id));
    const pending = linked && (!list || !(list.checked_at >= joinAt));
    const rows = pending ? [] : linked ? matching.filter(r => titleKey(r.title) === wanted && String(r.id) === linked) : matching;
    if (!game) {
      show('server-linked', !!linked);
      text('server-linked-note', !linked ? '' : pending ? 'Check server to look for room ' + linked + ' from the link.' : linkedResult(linked, rows, list.more));
    }
    const rooms = filterRooms(rows, $(page + '-room-text').value, $(page + '-room-free').checked);
    const stale = list?.status === 'out_of_date';
    const recent = play && play.checked_at > (check?.checked_at || 0) ? play : check;
    const boards = (recent?.boards || []).filter(b => !game || (id && titleKey(b.title) === id));
    const notice = noticeLine(recent?.notice, Date.now());
    text(page + '-notice', notice); show(page + '-notice', !!notice);
    if (game) show('game-set-id', !!server && !id);
    const hint = !server ? 'No server selected for this game.' : game && !id ? 'Rooms are matched by the title communication ID, which this game does not have yet.' :
      game && !list ? 'Check server to look for rooms for this game.' :
      !list ? (feed?.status === 'unavailable' ? 'Watched rooms unavailable. ' : '') + 'No room list yet. Use Protocol filters in Details to check for a game.' :
      (stale ? 'Out of date · ' : '') + 'Checked ' + ageWords(list.checked_at, Date.now()) + (matching.length || list.more || linked ? '' : ' · No matching rooms listed.') + (list.more ? ' Only part of the list is shown.' : '');
    text(page + '-rooms-note', pending ? '' : hint + (rooms.length < matching.length ? ' Showing ' + rooms.length + ' of ' + matching.length + '.' : ''));
    titled(page + '-rooms-note', !pending && server && list && (!game || id) ? list.checked_at : 0);
    if (game) {
      show('game-room-filter', !!matching.length);
      show('game-there', !target && rooms.some(occupiedRoom));
      show('game-scores', boards.length > 0);
    }
    renderPublicRows(page, game || server, rooms, boards, stale);
  }
  function renderPublicRows(page, entry, rooms, boards, stale = false) {
    const previous = roomViews.get(page), identity = [entry.name, ref(entry), entry.title_id];
    const key = JSON.stringify([identity, rooms, stale, boards]);
    if (key === previous?.key) return;
    const list = $(page + '-rooms');
    list.className = stale ? 'watched-rooms watched-rooms-stale' : 'watched-rooms';
    const nextMembers = new Map();
    let focus;
    list.replaceChildren(...rooms.map(r => {
      const title = page === 'game' ? '' : (r.title || 'Unknown game') + ' · ';
      const row = node('li', 'Room ' + r.id + ' · ' + title + roomOccupancy(r) + buildWords(r.compat_key));
      if (r.age) row.append(node('span', ' · ' + r.age, 'muted'));
      if (r.members?.length) {
        const key = JSON.stringify([identity, r.title, r.id]);
        const old = previous?.members.get(key), details = node('details'), summary = node('summary', memberSummary(r));
        details.open = old?.open === true;
        if (old && old.firstChild === document.activeElement) focus = summary;
        details.append(summary, memberList('p', r, 'muted'));
        nextMembers.set(key, details);
        row.append(details);
      }
      return row;
    }));
    roomViews.set(page, {key, members: nextMembers});
    if (focus) focus.focus();
    const scores = $(page + '-boards-list');
    scores.replaceChildren(...boards.map(b => node('li', (page === 'game' ? '' : b.title + ' · ') +
      'Board ' + b.id + ' · ' + b.entries + (b.entries === 1 ? ' entry · ' : ' entries · ') + (b.leader ? displayName(b.leader) : '—') + ' · ' + b.best)));
    if (!boards.length && page === 'server') scores.append(node('li', 'No leaderboard results yet.', 'muted'));
  }
  function renderGamePage() {
    const game = activeGame(), server = gameServer(game), check = server?.check;
    text('game-heading-name', game.name);
    text('game-letter', (Array.from(clean(game.name))[0] || '?').toUpperCase());
    const launcher = savedLauncher(game), servers = savedServers().entries;
    // Until Dismiss the invite owns the destination, server validation and launch delay.
    const invite = gameHasInvite(game);
    show('game-start', !invite);
    show('game-play', !invite && !!server);
    show('game-recover', !invite && !server);
    const recovery = servers.length ? 'Choose server' : 'Add server';
    text('game-recover', recovery);
    const recoveryLabel = recovery + ' for ' + clean(game.name);
    if ($('game-recover').getAttribute('aria-label') !== recoveryLabel) $('game-recover').setAttribute('aria-label', recoveryLabel);
    show('game-connection', !!servers.length && (!invite || !!server));
    place('game-status-row', servers.length ? 'game-connection' : 'game-start');
    show('game-check', !!server);
    text('game-play', launcher ? 'Play via RecompLauncher' : game.program ? 'Play' : 'Set the program');
    text('game-launch-note', launcher ? 'Catalog ID ' + launcher.id + '. Check the saved server below before playing.' : '');
    show('game-launch-note', !!launcher && !invite && !!server);
    const label = (game.program ? 'Play ' : 'Set the program for ') + clean(game.name) + (launcher ? ' via RecompLauncher' : '');
    if ($('game-play').getAttribute('aria-label') !== label) $('game-play').setAttribute('aria-label', label);
    // The full address stays below the picker. Distinguish duplicate labels before selection.
    const names = new Set(), duplicates = new Set();
    for (const s of servers) {
      if (names.has(s.name)) duplicates.add(s.name);
      names.add(s.name);
    }
    const choices = servers.map((s, i) => [String(i), duplicates.has(s.name) ? serverChoiceLabel(s) :
      s.name + (addressTag(s) ? ' · ' + addressTag(s) : '')]);
    fillChoices($('game-pick'), choices, 'Choose a saved server', server ? String(servers.indexOf(server)) : '');
    text('game-endpoint', server?.server || '');
    text('game-pick-help', server ? 'Saved automatically for this game.' : 'Your selection will be saved for this game.');
    const status = check?.status, answers = status === 'reachable';
    text('game-status', !server ? 'Server removed. Your game settings are saved.' : checkWords(status));
    tone('game-status', server ? statusTone(status) : 'tone-alert');
    const ping = answers && pingWord(check.round_trip_ms);
    text('game-age', check?.checked_at ? 'Checked ' + ageWords(check.checked_at, Date.now()) + (ping ? ' · ' + ping : '') : ''); titled('game-age', check?.checked_at);
    text('game-check-detail', server ? [checkWords(status), ...failureHints(check)].join(' ') : 'Server removed from your saved servers.');
    text('game-online-name', game.player_name || 'Your default name' + (state.settings.name ? ' (' + state.settings.name + ')' : ''));
    text('game-path', game.program || 'No program set');
    const args = game.args?.length ? game.args.map(clean).join('\n') : 'None';
    if ($('game-arguments').textContent !== args) $('game-arguments').textContent = args;
    text('game-shared', game.allow_shared ? 'Yes. Other users may be able to change what Play runs.' : 'No');
    text('game-id', game.title_id || 'Not set');
    const line = server && gameLine(server.server, game.player_name || state.settings.name) || '';
    if ($('game-line').value !== line) { $('game-line').value = line; text('game-copy-note', ''); }
    show('game-line-box', !!line);
    renderGameRooms(game, server); renderGameTrophies(game);
  }
  // A quick change is an Edit of the saved values, never of a draft or a
  // confirmation. Restore the saved selection on a refused request.
  function changeGameChoice(server, trophyID) {
    const game = activeGame();
    if (!game) return;
    if (!server || editingHere()) { renderGamePage(); return; }
    const pick = $('game-pick'), focused = document.activeElement === pick;
    const body = gameFormBody({name: game.name, server: server.server, statusURL: server.status_url, player: game.player_name || '',
      title: game.title_id || '', program: game.program || '', args: game.args, allowShared: game.allow_shared}, game.name);
    if (trophyID) body.trophy_id = trophyID;
    action(() => api.post('/api/games/add', body), 'Saved ' + game.name + '.').then(() => {
      if (currentPage === 'game') {
        gameTrophiesKey = '';
        renderGamePage();
        // Saving disables the picker briefly. Restore focus only if the browser dropped it.
        if (focused && gameName === game.name && document.activeElement === document.body && !pick.disabled) pick.focus({preventScroll: true});
      }
    });
  }
  $('game-room-filter').addEventListener('input', () => {
    const game = activeGame();
    renderGameRooms(game, gameServer(game));
  });
  $('game-pick').addEventListener('change', () => {
    const value = $('game-pick').value;
    changeGameChoice(value !== '' && savedServers().entries[Number(value)], activeGame().trophy_id);
  });
  $('game-list').addEventListener('change', () => changeGameChoice(gameServer(activeGame()), $('game-list').value));
  $('game-details-toggle').addEventListener('click', () => gameDetails($('game-details').hidden));
  $('game-play').addEventListener('click', () => {
    if ($('game-play').hidden) return;
    const game = activeGame();
    if (!game.program) return action(() => editHere('game-program'));
    checkInPlace('game-play', () => playGame(game));
  });
  $('game-recover').addEventListener('click', () => {
    const game = activeGame();
    if (!game || gameHasInvite(game) || gameServer(game)) return;
    // The picker saves immediately. Resume this game's draft instead if one exists.
    if (savedServers().entries.length && editingGame !== game.name) $('game-pick').focus();
    else checkInPlace('game-recover', () => editHere('game-server'));
  });
  $('game-edit').addEventListener('click', () => action(() => editHere()));
  // The Rooms hint's own button: open Details with the title communication ID box focused. It sends nothing.
  $('game-set-id').addEventListener('click', () => action(() => editHere('game-title-id')));
  $('game-remove').addEventListener('click', () => action(() => removeGame(activeGame())));
  $('game-check').addEventListener('click', () => checkInPlace('game-check', () => {
    const game = activeGame();
    return checkServer(gameServer(game), game.title_id ? {title: game.title_id} : {});
  }));
  $('game-there').addEventListener('click', () => action(() => useServer(gameServer(activeGame()))));
  $('game-copy').addEventListener('click', () => copyField('game-line', 'game-copy-note', 'Line copied.', 'line'));
  submit('game-filters', async () => {
    const game = activeGame(), server = gameServer(game);
    if (!server || (playDirty && !await confirm('Replace your unsaved edits?', 'This fills the server and filters on Play.', 'Fill in Play'))) return;
    $('play-server').value = server.server; $('play-status-url').value = server.status_url || '';
    $('play-title-id').value = game.title_id || ''; $('play-filters').open = true;
    $('play-board-id').value = $('game-board-id').value; $('play-boards').checked = $('game-boards').checked;
    playDirty = true; syncPicked(); renderPartners(); renderJoin(); navigate('play', false);
    $('play-board-id').focus();
  });

  async function useGame(e) {
    if ((playDirty || settingsDirty) && !await confirm('Replace your unsaved edits?', 'Using ' + e.name + ' replaces the Play server, the status URL and possibly your online ID you are editing.', 'Use this game')) return null;
    const next = await api.post('/api/games/use', {name: e.name}); settingsDirty = playDirty = false; lanAsked = false; lanMessage = '';
    const line = gameLine(e.server, e.player_name || (next.settings && next.settings.name) || '');
    $('games-line').value = line; show('games-line-box', !!line);
    text('games-line-note', line ? '' : 'This server address has characters the app will not put in a command line. Set the address in your game yourself.'); message('Play target is now ' + e.name + (e.player_name ? ' with online ID ' + e.player_name : '') + '. Nothing was contacted. Press Save & check server when you are ready.'); return next;
  }
  // The Play part of the join-link panel: shown when a saved game has the link's title ID and a program. Several such
  // games: the person chooses one, and the one last started for this title is chosen first. It states in full what Play
  // starts, or why it cannot.
  function renderJoinPlay() {
    const choices = joinOffer ? joinPlayGames(joinOffer, savedGames().entries) : [];
    show('play-join-start', choices.length > 0); if (!choices.length) return;
    const select = $('play-join-game'), key = JSON.stringify(choices.map(g => g.name)), chosen = select.value;
    if (select.dataset.key !== key) {
      const fragment = document.createDocumentFragment();
      for (const g of choices) { const option = node('option', g.name); option.value = g.name; fragment.append(option); }
      select.replaceChildren(fragment); select.dataset.key = key;
      select.value = joinPlayChoice(choices, chosen, savedGames().last_used, joinOffer.title);
    }
    const game = choices.find(g => g.name === select.value) || choices[0], problem = joinPlayProblem(joinOffer, joinSaved(joinOffer));
    text('play-join-starts', problem || playStarts(game, joinOffer)); show('play-join-play', !problem);
    // A page that opened the link may have put this tab in front of the mouse: Play waits a moment before it takes a click.
    const wait = joinPlayWait(joinAt, Date.now()), button = $('play-join-play');
    button.disabled = wait > 0; // action() itself ignores a click while another action runs
    if (wait > 0) setTimeout(renderJoinPlay, wait);
  }
  async function removeGame(e) {
    if (!await confirm('Remove this game?', e.name + ' is removed from your list. Your saved servers and settings are not changed.', 'Remove')) return null;
    afterRemove(await api.post('/api/games/remove', {name: e.name}), $('nav-games'), e.name, $('add-game'));
  }
  async function clearServerHistory(e) { const next = await api.post('/api/servers/clear-history', ref(e)); message('Cleared the check history of ' + e.name + '. The server stays in your list.'); return next; }
  async function clearAllHistory() { const next = await api.post('/api/servers/clear-history', {all: true}); message('Check history cleared. Your saved servers stay.'); return next; }
  async function checkServer(e, filters = {}) {
    const next = await api.post('/api/servers/check', {...ref(e), ...filters});
    // A detail page already announces its result next to the button. Avoid shifting the whole window.
    if (currentPage !== 'game' && currentPage !== 'server') message('Checked ' + e.name + '.');
    return next;
  }
  async function useServer(e) {
    if ((playDirty || settingsDirty) && !await confirm('Replace your unsaved edits?', 'Using ' + e.name + ' replaces the Play server and status URL you are editing.', 'Use this server')) return null;
    const next = await api.post('/api/servers/use', ref(e)); settingsDirty = playDirty = false; lanAsked = false; lanMessage = '';
    message(e.name + ' is now your default server for Play. Press Save & check server when you are ready to contact it.'); return next;
  }
  async function removeServer(e) {
    const count = savedGames().entries.filter(g => sameTarget(g, e.server, e.status_url || '')).length;
    const impact = count === 1 ? ' One saved game will need another server to play.' :
      count ? ' ' + count + ' saved games will need another server to play.' : '';
    if (!await confirm('Remove this server?', e.name + ' (' + e.server + ') will be removed from your list.' + impact, 'Remove')) return null;
    copyNote('');
    afterRemove(await api.post('/api/servers/remove', ref(e)), $('nav-servers'), JSON.stringify(ref(e)), $('add-server'));
  }
  async function checkAllServers() {
    const entries = savedServers().entries; if (!entries.length) { message('Add a server first.'); return null; }
    const local = entries.filter(e => addressTag(e)).length, seconds = Math.ceil(entries.length / 4) * 5;
    const detail = 'This contacts all ' + entries.length + ' saved servers, 4 at a time, waiting up to 5 seconds for each; it can take up to ' + seconds + ' seconds.' + (local ? ' ' + local + ' of them ' + (local === 1 ? 'is' : 'are') + ' on this computer or a local network address.' : '');
    if (!await confirm('Check all saved servers?', detail, 'Check all')) return null;
    const next = await api.post('/api/servers/check-all'); message('Checked ' + entries.length + ' saved servers.'); return next;
  }
  async function importServers() {
    const input = $('servers-import-file'), file = input.files[0];
    try {
      if (!file) return null;
      if (file.size > 64 * 1024) throw new Error('Choose a saved servers file of at most 64 KiB.');
      const body = {file: await file.text()}, found = await api.post('/api/servers/preview', body);
      if (!found.add) { message('Nothing new: all ' + found.total + ' servers in that file are already in your list, or the list is full.'); return null; }
      const detail = 'The file lists ' + found.total + ' servers. ' + found.add + ' will be added and ' + found.skip + ' skipped because they are already in your list or it is full. Nothing is contacted until you press Check.';
      if (!await confirm('Import ' + found.add + ' servers?', detail, 'Import')) return null;
      const next = await api.post('/api/servers/import', body); message('Imported ' + found.add + ' servers. They are not checked yet.'); return next;
    } finally { input.value = ''; }
  }
  async function exportServers() {
    const file = await api.post('/api/servers/export'), url = URL.createObjectURL(new Blob([JSON.stringify(file, null, 2) + '\n'], {type: 'application/json'})), link = node('a');
    link.href = url; link.download = 'open-net-servers.json'; document.body.append(link); link.click(); link.remove(); setTimeout(() => URL.revokeObjectURL(url), 1000);
    message('Server list downloaded. It holds names and addresses only.'); return null;
  }
  function trophyRows(id, title) {
    const unlocks = new Map((title?.unlocks || []).map(u => [u.trophy_id, u]));
    tableRows(id, title?.catalog.trophies, 3, 'No catalog yet. Approve a developer catalog below.', t => {
      const name = node('span', t.name, 'trophy-name');
      if (t.description) name.append(node('span', t.description, 'trophy-description'));
      const u = unlocks.get(t.id);
      return [name, t.grade, u && u.unlocked ? (u.unlocked_at ? ago(u.unlocked_at, 'Reported ') : 'Reported') : 'Locked'];
    });
  }
  function renderTrophies(force = false) {
    const titles = state.profile && state.profile.titles || [], key = JSON.stringify(titles);
    if (!force && key === trophiesKey) return; trophiesKey = key;
    const selection = $('trophy-title').value, fragment = document.createDocumentFragment();
    for (const t of titles) { const option = node('option', t.catalog.name + ' · ' + t.catalog.title_id); option.value = t.catalog.title_id; fragment.append(option); }
    $('trophy-title').replaceChildren(fragment); if (titles.some(t => t.catalog.title_id === selection)) $('trophy-title').value = selection;
    trophyRows('trophies-body', titles.find(t => t.catalog.title_id === $('trophy-title').value));
    const count = titles.reduce((n, t) => n + (t.unlocks || []).length, 0);
    text('overview-trophies', count ? count + ' reported on this computer' : 'No trophies reported yet');
    text('trophy-total', count + ' reported across ' + titles.length + (titles.length === 1 ? ' title' : ' titles')); text('nav-trophies', count);
  }
  function renderFriends() {
    const relay = selectedRelay(state), key = JSON.stringify([state.settings.social_origin, relay, !!state.profile]); if (key === friendsKey) return; friendsKey = key;
    text('friend-origin', state.settings.social_origin || relay && relay.origin || 'No friends service selected');
    text('friend-freshness', relay ? 'Cached authenticated snapshot · fetched ' + ageWords(relay.fetched_at, Date.now()) + '. Refresh to check changes; online presence is not provided.' : 'No authenticated snapshot yet. Register or refresh explicitly.');
    titled('friend-freshness', relay && relay.fetched_at);
    const s = relay && relay.state || {}, count = (s.friends || []).length;
    text('overview-friends', relay ? count + (count === 1 ? ' friend on this service' : ' friends on this service') :
      state.settings.social_origin ? 'No friends list yet: register or refresh on Friends' : 'No friends service set up'); text('nav-friends', count);
    const focused = document.activeElement, peer = focused && focused.dataset.peer, oldAction = focused && focused.dataset.friendAction;
    const fragment = document.createDocumentFragment();
    for (const [kind, heading, entries, buttons] of [
      ['incoming', 'Incoming requests', s.incoming || [], [['accept', 'Accept'], ['decline', 'Decline'], ['block', 'Block']]],
      ['friends', 'Friends', s.friends || [], [['remove', 'Remove'], ['block', 'Block']]],
      ['outgoing', 'Sent requests', s.outgoing || [], [['cancel', 'Cancel request']]],
      ['blocked', 'Blocked', (s.blocked || []).map(id => ({account_id: id, label: ''})), [['unblock', 'Unblock']]]
    ]) {
      const group = node('section', undefined, 'friend-group'); group.setAttribute('aria-label', heading); group.append(node('h2', heading + ' · ' + entries.length));
      if (!entries.length) group.append(node('p', 'No ' + (kind === 'friends' ? 'accepted friends' : kind === 'blocked' ? 'blocked accounts' : 'requests') + '.', 'empty'));
      for (const contact of entries) { const item = node('div', undefined, 'friend-item'); item.append(node('strong', contact.label || 'Public account'), node('span', contact.account_id, 'friend-id')); const actions = node('div', undefined, 'actions');
        for (const [name, label] of buttons) { const button = node('button', label); button.type = 'button'; button.dataset.peer = contact.account_id; button.dataset.friendAction = name; button.dataset.mutates = ''; button.addEventListener('click', () => friendAction(name, contact.account_id)); actions.append(button); }
        item.append(actions); group.append(item);
      }
      fragment.append(group);
    }
    $('friend-groups').replaceChildren(fragment);
    if (peer) { const candidates = [...$('friend-groups').querySelectorAll('button')].filter(b => b.dataset.peer === peer); const match = candidates.find(b => b.dataset.friendAction === oldAction) || candidates[0]; if (match) match.focus(); }
  }
  function render(next) {
    if (!next || !next.settings || !next.host || !next.play || !next.grant) throw new Error('Invalid local app response.');
    state = next; const mode = state.settings.mode;
    rememberEmptyChecks();
    document.documentElement.dataset.theme = ['dark', 'light', 'system'].includes(state.settings.theme) ? state.settings.theme : 'dark';
    text('version', 'v' + state.version); text('footer-version', state.version);
    show('welcome', !mode); renderSetup();
    for (const e of document.querySelectorAll('[data-personal]')) show(e, personal(mode));
    for (const e of document.querySelectorAll('[data-host]')) show(e, hosting(mode));
    for (const b of document.querySelectorAll('[data-role]')) if (b.getAttribute('aria-pressed') !== String(b.dataset.role === mode)) b.setAttribute('aria-pressed', String(b.dataset.role === mode));
    text('workspace-badge', mode === 'both' ? 'Play and host' : mode === 'host' ? 'Host only' : 'Play only');
    text('overview-host-tag', hostWord(state.host.running)); tone('overview-host-tag', state.host.running ? 'tag tone-good' : 'tag'); text('overview-host-address', state.host.address || state.settings.host_address || 'Not configured');
    text('overview-host-note', state.host.message || 'Start a server here to host a game for friends.'); text('host-message', state.host.message || 'No host is running.');
    tone('host-badge', state.host.running ? 'badge tone-good' : state.host.available ? 'badge' : 'badge tone-alert');
    text('host-badge', state.host.running ? 'Running' : state.host.available ? 'Not running' : 'Unavailable'); text('host-address', state.host.address || state.settings.host_address || 'Not configured'); text('host-started', state.host.started_at ? ageWords(state.host.started_at, Date.now()) : '—'); titled('host-started', state.host.started_at);
    const profile = state.profile;
    for (const e of document.querySelectorAll('[data-needs-profile]')) show(e, !profile);
    show('profile-details', !!profile); show('profile-create-form', !profile);
    text('profile-label', profile ? profile.label : 'Local profile'); $('profile-id').value = profile ? profile.account_id : '';
    text('profile-error', state.profile_error || ''); text('restore-note', profile ? 'A profile already exists here. Restore into a new private profile location using the CLI; this interface never replaces it.' : 'Restore into this new, empty profile. Remote registration and friendships are fetched from each friends service after authentication.');
    text('grant-message', state.grant.message || (state.grant.active ? 'Game reporting is enabled. Keep this app running; revoke it when finished.' : 'Local game reporting is off.')); show('grant-path', state.grant.active && !!state.grant.path); text('grant-path', state.grant.active ? 'Private descriptor: ' + state.grant.path : '');
    fillSettings(); fillColours(); renderPlay(); renderAge(); renderPartners(); renderServers(); renderPicker(); renderHistoryAges(); renderHistoryConfirm(); renderGames(); renderHomeGames(savedGames().entries); renderGameServers(); renderLan(); renderJoin(); renderTrophies(); renderFriends(); showPage(currentPage); controls(); renderSidebar(); renderGamesPage();
    text('bridge-state', 'Private app session · local state updated'); text('bridge-time', new Date().toLocaleTimeString());
  }
  async function readState(initial = false) {
    if (reading || busy || !authenticated || stopped) return;
    reading = true; controls();
    const generation = generations.capture();
    try { const next = await api.state(); if (generations.current(generation) && !stopped) render(next); }
    catch (error) { if (generations.current(generation) && !stopped) { fail(error); if (!initial) text('bridge-state', 'Local refresh failed · previous view retained'); } }
    finally { reading = false; controls(); }
  }
  function friendAction(name, id = '') {
    return action(async () => { if (name === 'register' && !await confirm('Register on this friends service?', 'This shares your public identity with ' + state.settings.social_origin + '. Reusing it makes your registrations linkable across friends services. It does not publish trophies or create a provider badge.', 'Register identity')) return null; return api.post('/api/friends', {action: name, id}); }, 'Friends service action completed. The list is a cached snapshot.');
  }
  function submit(id, fn) { $(id).addEventListener('submit', event => { event.preventDefault(); action(fn); }); }
  for (const b of document.querySelectorAll('[data-page]')) b.addEventListener('click', () => navigate(b.dataset.page));
  for (const b of document.querySelectorAll('[data-role]')) b.addEventListener('click', () => action(async () => { if (settingsDirty && !await confirm('Discard unsaved settings?', 'Switching workspace keeps the saved settings and discards these unsaved edits.', 'Discard & switch')) return null; return saveSettings({...state.settings, mode: b.dataset.role, ...(state.settings.mode ? {} : {setup_done: false})}, true); }));
  $('setup-skip').addEventListener('click', () => action(() => saveSettings({...state.settings, setup_done: true}, false), 'Setup finished. You can change everything in Settings.'));
  $('settings-form').addEventListener('input', () => { settingsDirty = true; text('settings-dirty', 'Unsaved edits'); });
  $('play-copy-btn').addEventListener('click', () => copyField('play-copy-text', 'play-copy-note', 'Address copied.', 'address'));
  // The rooms filter sits outside the play form, so typing in it is not an edit and never reaches the handler below.
  $('rooms-filter').addEventListener('input', renderRooms);
  $('play-title-id').addEventListener('input', () => { renderPartners(); controls(); });
  // The picker's own input event fires before its change event, while the fields still hold the old text, so it must not resync here.
  $('play-form').addEventListener('input', event => { playDirty = true; if (event.target.id !== 'play-saved-select') syncPicked(); controls(); });
  $('play-saved-select').addEventListener('change', async () => {
    const select = $('play-saved-select'), e = select.value === '' ? null : pickerEntries[Number(select.value)];
    if (!e) { text('play-saved-note', ''); return; }
    // A closed drop-down changes on arrow keys, so typed text that is neither saved nor in the settings is not replaced unasked.
    const typed = $('play-server').value.trim(), typedStatus = $('play-status-url').value.trim();
    const matches = pickerEntries.some(x => x.server === typed && (x.status_url || '') === typedStatus), same = typed === (state.settings.server || '') && typedStatus === (state.settings.status_url || '');
    if ((typed || typedStatus) && !matches && !same && !await confirm('Replace your unsaved edits?', 'Choosing ' + e.name + ' replaces the Play server and status URL you are editing.', 'Use this server')) { syncPicked(); return; }
    // Only the two fields change. The Save & check server button is the one thing that contacts anything.
    $('play-server').value = e.server; $('play-status-url').value = e.status_url || ''; playDirty = true;
    text('play-saved-note', 'Filled in ' + e.name + (e.status_url ? ' with its status URL' : ', and cleared the status URL') + '. Nothing was contacted. Press Save & check server when you are ready.');
  });
  $('play-join-copy').addEventListener('click', () => copyField('play-join-room', 'play-join-copy-note', 'Room ID ' + $('play-join-room').value + ' copied.', 'room ID'));
  // Fill in Add server is the existing Add server step: it fills that form and the person presses Add server to save.
  $('play-join-add').addEventListener('click', () => { const fields = joinOffer && addOfferFields({server: joinOffer.server, name: ''}); if (fields) applyAddOffer(fields); });
  $('play-join-dismiss').addEventListener('click', dismissJoin);
  $('play-join-game').addEventListener('change', () => {
    renderJoinPlay();
    if (currentPage === 'game') {
      openGame($('play-join-game').value);
      $('play-join-game').focus();
    }
  });
  $('play-join-play').addEventListener('click', () => action(() => {
    if (joinPlayWait(joinAt, Date.now()) > 0) return null;
    const game = joinOffer && joinPlayGames(joinOffer, savedGames().entries).find(g => g.name === $('play-join-game').value);
    if (!game || joinPlayProblem(joinOffer, joinSaved(joinOffer))) throw new Error('Play cannot start a game for this link now.');
    return playGame(game, {server: joinOffer.server, title: joinOffer.title, room: joinOffer.room}, true);
  }, null));
  $('rooms-linked-clear').addEventListener('click', () => { clearLinkedRoom(); $('rooms-filter-text').focus(); });
  $('play-saved-manage').addEventListener('click', () => { const title = $('servers-title'); title.tabIndex = -1; title.focus(); });
  $('doctor-run').addEventListener('click', () => {
    if (doctorRunning || !state || $('doctor-run').disabled) return;
    const target = doctorTarget();
    action(runDoctor, null).then(() => {
      if (target === doctorTarget() && !$('doctor-run').closest('[hidden]')) $('doctor-run').focus();
    });
  });
  $('doctor-copy').addEventListener('click', () => copyField('doctor-report', 'doctor-copy-note', 'Report copied.', 'report'));
  $('lan-find').addEventListener('click', () => { if (busy || lanSearching || !authenticated || stopped || !state) return; lanConfirming = true; renderLan(); $('lan-go').focus(); });
  $('lan-cancel').addEventListener('click', () => { lanConfirming = false; renderLan(); $('lan-find').focus(); });
  $('lan-confirm').addEventListener('keydown', e => { if (e.key === 'Escape') { e.preventDefault(); lanConfirming = false; renderLan(); $('lan-find').focus(); } });
  $('lan-go').addEventListener('click', () => { if (lanSearching || !lanConfirming) return; if (busy) { lanConfirming = false; renderLan(); $('lan-find').focus(); return; } action(findOnLan, null).then(() => $('lan-find').focus()); });
  $('lan-list').addEventListener('click', event => {
    const button = event.target.closest && event.target.closest('button[data-lan-use]'); if (!button) return;
    // Only the server box changes, and the old status URL is cleared with it. Nothing is saved and that server is not contacted.
    const field = lanAddress();
    if (field !== 'play-server') {
      $(field).value = button.dataset.lanUse;
      $(field === 'wizard-address' ? 'wizard-url' : 'server-status-url').value = '';
      if (field === 'wizard-address') text('wizard-check-result', '');
      else show('preview-result', false);
      lanMessage = 'Filled in ' + button.dataset.lanUse + ' and cleared the status page. Nothing was saved.';
      renderLan(); $(field).focus(); return;
    }
    $('play-server').value = button.dataset.lanUse; $('play-status-url').value = ''; playDirty = true; syncPicked();
    lanMessage = 'Filled in ' + button.dataset.lanUse + ' and cleared the status URL. Nothing was saved, and that server was not contacted. Press Save & check server when you are ready.'; lanShown = ''; renderLan(); $('play-server').focus();
  });
  $('host-invite-refresh').addEventListener('click', () => { if (inviteBusy || !state || !inviteWanted(state, 'host')) return; text('host-invite-copy-note', ''); invite = null; inviteShown = ''; loadInvite(inviteKey || inviteWanted(state, 'host')); renderInvite(); });
  $('host-status-refresh').addEventListener('click', () => { if (hostStatusBusy || !authenticated || stopped || !state) return; const key = hosting(state.settings.mode) ? statusKey(state) : ''; if (key) loadHostStatus(key); });
  $('host-invite-make').addEventListener('click', () => { makeInviteLink($('host-invite-address').value); });
  for (const id of ['host-invite-address', 'host-invite-name']) $(id).addEventListener('keydown', event => {
    if (event.key !== 'Enter' || event.isComposing) return;
    event.preventDefault(); if (!event.repeat) makeInviteLink($('host-invite-address').value);
  });
  $('host-invite-link-copy').addEventListener('click', async () => {
    if (!inviteLink) return;
    if (await copyText(inviteLink, navigator.clipboard) === 'copied') { text('host-invite-link-note', 'Invite link copied.'); return; }
    const selection = getSelection(), range = document.createRange(); range.selectNodeContents($('host-invite-link')); selection.removeAllRanges(); selection.addRange(range);
    text('host-invite-link-note', blockedCopy('link'));
  });
  $('host-invite-list').addEventListener('click', async event => {
    const make = event.target.closest && event.target.closest('button[data-invite-make]');
    if (make) { makeInviteLink(make.dataset.inviteMake); return; }
    const button = event.target.closest && event.target.closest('button[data-invite-copy]'); if (!button) return;
    const value = button.dataset.inviteCopy, result = await copyText(value, navigator.clipboard);
    if (result === 'copied') { text('host-invite-copy-note', value + ' copied.'); return; }
    const code = button.parentNode.querySelector('code'), selection = getSelection(), range = document.createRange();
    range.selectNodeContents(code); selection.removeAllRanges(); selection.addRange(range);
    text('host-invite-copy-note', blockedCopy('address'));
  });
  $('host-form').addEventListener('input', () => { hostDirty = true; });
  submit('settings-form', async () => { const result = await saveSettings(draftSettings(), true); if (result) message('Settings saved. Services start only when you choose their action.'); return result; });
  $('settings-reset').addEventListener('click', () => { settingsDirty = playDirty = hostDirty = false; fillSettings(true); });
  buildColourFields();
  $('colours-form').addEventListener('input', event => { if (event.target.id !== 'colours-text') coloursEdited(); });
  if (lightQuery) lightQuery.addEventListener('change', applyColours);
  submit('colours-form', async () => {
    const result = await api.post('/api/colours', {dark: colourDraft('dark'), light: colourDraft('light')});
    coloursDirty = false; if (result) message('Colours saved in your settings file. A box that is not #rrggbb uses its default.');
    return result;
  });
  $('colours-reset').addEventListener('click', () => {
    if (!state) return;
    for (const mode of COLOUR_MODES) for (const slot of COLOUR_SLOTS) $('colour-' + mode + '-' + slot).value = state.colours.defaults[mode][slot];
    coloursEdited(); text('colours-note', 'Default colours filled in. Press Save colours to keep them.');
  });
  $('colours-discard').addEventListener('click', () => { fillColours(true); text('colours-note', ''); });
  $('colours-export').addEventListener('click', async () => {
    if (!state) return;
    $('colours-text').value = exportColours(colourDraft('dark'), colourDraft('light'), state.colours.defaults);
    await copyField('colours-text', 'colours-note', 'Colours copied as text. Paste them into Import on another computer.', 'text');
  });
  $('colours-import').addEventListener('click', () => {
    if (!state) return;
    let read;
    try { read = importColours($('colours-text').value, state.colours.defaults); }
    catch (error) { text('colours-note', error.message); return; }
    for (const mode of COLOUR_MODES) for (const slot of COLOUR_SLOTS) $('colour-' + mode + '-' + slot).value = read[mode][slot];
    coloursEdited();
    text('colours-note', 'Colours filled in from the text' + (read.fellBack.length ? '; the default is used for ' + read.fellBack.join(', ') : '') + '. Press Save colours to keep them.');
  });
  // The Play page's Save & check server: save the two boxes, then check that server.
  const playCheck = async () => { const saved = await saveSettings({...state.settings, server: $('play-server').value.trim(), status_url: $('play-status-url').value.trim()}, false); if (!saved) return null; playDirty = false; render(saved); return api.post('/api/play', {title: $('play-title-id').value.trim(), board: Number($('play-board-id').value || 0), boards: $('play-boards').checked}); };
  submit('play-form', playCheck);
  const confirmPublicBind = address => confirm('Listen beyond this computer?', 'The game server will listen on ' + address + '. Other computers may reach this bind. No firewall or router settings will be changed.', 'Start on this address');
  submit('host-form', async () => { const address = $('host-bind').value.trim(); const publicBind = !localBind(address); if (publicBind && !await confirmPublicBind(address)) return null; const saved = await saveSettings({...state.settings, host_address: address, host_relay: $('host-relay').checked}); if (!saved) return null; hostDirty = false; render(saved); return api.post('/api/host/start', {confirm_public: publicBind}); });
  // Shared by the Host page's Stop server and Home's Stop host, with the same confirmation.
  const stopOwnedHost = async () => await confirm('Stop your hosted server?', 'Players using this owned server will be disconnected. Your remote Play target remains saved.', 'Stop owned host') ? api.post('/api/host/stop') : null;
  $('host-stop').addEventListener('click', () => action(stopOwnedHost));
  $('overview-host-stop').addEventListener('click', () => action(stopOwnedHost));
  $('use-host').addEventListener('click', () => action(() => saveSettings({...state.settings, server: clientAddress(state.host.address)}, true), 'Play target now uses your local host. Check it explicitly from Play.'));
  submit('profile-create-form', () => api.post('/api/profile/create', {label: $('profile-name').value.trim()}));
  $('catalog-file').addEventListener('change', async () => { const seq = ++catalogSequence; rawCatalog = ''; controls(); const file = $('catalog-file').files[0]; if (!file) { text('catalog-preview', 'No catalog selected.'); return; } try { if (file.size > 4 * 1024 * 1024) throw new Error('The catalog exceeds 4 MiB.'); const raw = await file.text(); catalogBody(raw); const preview = JSON.parse(raw); if (seq !== catalogSequence) return; rawCatalog = raw; text('catalog-preview', (preview.name || 'Catalog') + ' / ' + (preview.title_id || 'missing title ID') + ' · ' + (Array.isArray(preview.trophies) ? preview.trophies.length : 0) + ' trophy definitions. Backend validation still applies.'); } catch (error) { if (seq === catalogSequence) text('catalog-preview', error.message); } finally { controls(); } });
  submit('catalog-form', async () => { const result = await api.post('/api/catalog', catalogBody(rawCatalog)); rawCatalog = ''; $('catalog-file').value = ''; text('catalog-preview', 'Catalog approved.'); return result; });
  $('trophy-title').addEventListener('change', () => renderTrophies(true));
  $('grant-start').addEventListener('click', () => action(() => api.post('/api/grant', {title: $('trophy-title').value})));
  $('grant-revoke').addEventListener('click', () => action(() => api.post('/api/revoke'), 'Game reporting revoked. The game must use its local fallback or reconnect with a new grant.'));
  $('friends-refresh').addEventListener('click', () => friendAction('list'));
  $('friend-register').addEventListener('click', () => friendAction('register'));
  $('friend-request-form').addEventListener('submit', e => { e.preventDefault(); friendAction('request', $('friend-id').value.trim()); });
  submit('export-form', async () => { try { const passphrase = $('export-passphrase').value; if (passphrase !== $('export-confirm').value) throw new Error('The passphrases do not match.'); const bytes = await api.export(passphrase), url = URL.createObjectURL(new Blob([bytes], {type: 'application/octet-stream'})), link = node('a'); link.href = url; link.download = 'open-net-profile.backup'; document.body.append(link); link.click(); link.remove(); setTimeout(() => URL.revokeObjectURL(url), 1000); message('Encrypted backup downloaded. Keep its passphrase separately.'); return null; } finally { $('export-passphrase').value = ''; $('export-confirm').value = ''; } });
  submit('restore-form', async () => { try { const file = $('restore-file').files[0]; if (!file || file.size > MAX_ARCHIVE) throw new Error('Choose a bounded encrypted profile backup.'); const archive = base64(new Uint8Array(await file.arrayBuffer())); const result = await api.post('/api/profile/restore', {archive, passphrase: $('restore-passphrase').value}); $('restore-file').value = ''; return result; } finally { $('restore-passphrase').value = ''; } });
  submit('servers-form', async () => {
    const body = serverFormBody({
      name: $('server-name').value,
      server: $('server-address').value,
      statusURL: $('server-status-url').value,
      watching: $('server-watch-rooms').checked
    }, editingServer);
    const page = currentPage;
    const index = editingServer ? savedServers().entries.findIndex(e => sameTarget(e, editingServer.server, editingServer.status_url)) : -1;
    const next = await api.post('/api/servers/add', body);
    resetServerForm();
    if (currentPage === page && (page === 'addserver' || page === 'server')) {
      render(next);
      const saved = savedServers().entries.at(index);
      if (saved && joinOffer?.server === saved.server && $('play-join-game').value) openGame($('play-join-game').value);
      else if (saved) openServer(JSON.stringify(ref(saved)));
      return null;
    }
    return next;
  });
  $('server-edit-cancel').addEventListener('click', () => {
    resetServerForm(); show('preview-result', false); placePanels();
    $(currentPage === 'server' ? 'server-edit' : 'server-name').focus();
  });
  submit('games-form', async () => {
    const start = gameLaunch.read();
    const chosen = $('game-server').value;
    let e = chosen === '' ? null : savedServers().entries[Number(chosen)];
    if (chosen === 'new') {
      const address = $('game-new-address').value.trim();
      if (!address || !$('game-name').value.trim()) throw new Error('Enter a game name and a new server address.');
      const server = serverFormBody({name: address.slice(0, 64), server: address, statusURL: '', watching: false});
      const saved = await api.post('/api/servers/add', server);
      // Add appends. Select the canonical saved pair even if saving the game
      // fails, so a corrected program path never tries to add it again.
      render(saved);
      const entries = savedServers().entries;
      e = entries[entries.length - 1];
      $('game-server').value = String(entries.length - 1);
      show('game-new-box', false);
    }
    if (!e) throw new Error('Choose one of your saved servers for this game.');
    const body = gameFormBody({name: $('game-name').value, server: e.server, statusURL: e.status_url || '', player: $('game-player').value, title: $('game-title-id').value, ...start, allowShared: $('game-allow-shared').checked}, editingGame);
    const prior = savedGames().entries.find(g => g.name === editingGame);
    if (prior?.trophy_id) body.trophy_id = prior.trophy_id;
    const next = await api.post('/api/games/add', body);
    const saved = ((next && next.games && next.games.entries) || []).find(g => g.name === body.name);
    const open = saved && ((!editingGame && currentPage === 'play') || editingHere());
    resetGameForm();
    if (open) {
      search.value = '';
      render(next);
      openGame(saved.name);
    }
    message(saved && saved.program ? 'Saved ' + saved.name + '. Play starts ' + saved.program + '.' : 'Saved ' + body.name + '.');
    return open ? null : next;
  });
  $('game-server').addEventListener('change', () => show('game-new-box', $('game-server').value === 'new'));
  $('game-edit-cancel').addEventListener('click', () => {
    const here = editingHere();
    resetGameForm(); controls();
    if (here && !$('game-recover').hidden) {
      gameDetails(false);
      $('game-recover').focus();
      return;
    }
    $(here ? 'game-edit' : 'game-name').focus();
  });
  $('game-args-add').addEventListener('click', () => {
    if (argValues().length >= MAX_GAME_ARGS) { message('A game\'s program takes at most ' + MAX_GAME_ARGS + ' arguments.', true); return; }
    const box = argBox(''); $('game-args').append(box); show('game-args-none', false); box.focus();
  });
  $('games-line-copy').addEventListener('click', () => copyField('games-line', 'games-line-note', 'Line copied.', 'line'));
  $('servers-check-all').addEventListener('click', () => action(checkAllServers, null));
  // Clear history asks on the page first (a step under the button, as the network search does), then clears every server.
  const closeHistoryConfirm = () => { historyConfirming = false; renderHistoryConfirm(); $('servers-history-clear').focus(); };
  $('servers-history-clear').addEventListener('click', () => {
    if (busy || !authenticated || stopped || !state) return;
    const words = historyClearWords(savedServers().entries);
    if (!words.count) { historyConfirming = false; renderHistoryConfirm(); message(words.text); return; }
    text('servers-history-confirm-text', words.text); historyConfirming = true; renderHistoryConfirm(); $('servers-history-go').focus();
  });
  $('servers-history-cancel').addEventListener('click', closeHistoryConfirm);
  $('servers-history-confirm').addEventListener('keydown', e => { if (e.key === 'Escape') closeHistoryConfirm(); });
  $('servers-history-go').addEventListener('click', () => { historyConfirming = false; renderHistoryConfirm(); action(clearAllHistory, null).then(() => $('servers-history-clear').focus()); });
  $('servers-export').addEventListener('click', () => action(exportServers, null));
  $('servers-import-file').addEventListener('change', () => action(importServers, null));
  $('refresh-state').addEventListener('click', () => readState());
  $('shutdown').addEventListener('click', () => action(async () => { if (!await confirm('Stop the local app?', state.host.running ? 'This also stops the server owned by this app and revokes game reporting. Close this tab instead to leave them running.' : 'This revokes any local game grant. Ordinary game networking and separately hosted servers are unaffected.', 'Stop app')) return null; await api.post('/api/shutdown'); stopped = true; authenticated = false; try { sessionStorage.removeItem(SESSION_KEY); } catch {} message('The app has stopped. You can close this tab.'); text('bridge-state', 'App stopped'); return null; }));
  controls();
  (async () => {
    let offer = null, join = null;
    try { const capture = takeToken(location, history, () => sessionStorage); const token = await openSession(capture, () => sessionStorage, fetch.bind(window), fields => { offer = fields; }, fields => { join = fields; }); const windowKey = windowKeyOf(window); api = makeAPI(token, fetch.bind(window), windowKey); authenticated = true; controls(); await readState(true); const note = windowOnlyNote(state, windowKey); if (note) message(note); if (offer) applyAddOffer(offer); else if (join) applyJoinOffer(join); else if (!note) firstRun(); }
    catch (error) { fail(error); text('bridge-state', 'Private session unavailable'); controls(); }
  })();
  const poll = setInterval(() => { if (!document.hidden && !wizardScreen) readState(); }, 4000);
  addEventListener('pagehide', () => { clearInterval(poll); });
})();
