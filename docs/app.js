import { createDemo, indexProject } from './demo.js';

const $ = id => document.getElementById(id);
const icons = {
  external: 'M6 18 18 6M7 6h11v11',
  github: 'M8 21v-3C4 19 4 16 2 15m14 6v-3a4 4 0 0 0-1-2.5C19 15 21 13 21 9a6 6 0 0 0-1.5-4c.2-1 .2-2-.3-3-2 0-3 1-4 1.6a13 13 0 0 0-6.4 0C7.8 3 7 2 5 2a5 5 0 0 0-.4 3A6 6 0 0 0 3 9c0 4 2 6 6 6.5A4 4 0 0 0 8 18',
  reset: 'M3 4v6h6M3 10a9 9 0 1 1 2 9',
  settings: 'M3 7h4m5 0h9M3 17h9m5 0h4M12 7a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0M17 17a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0',
  chevrons: 'm8 9 4-4 4 4m-8 6 4 4 4-4',
  trace: 'M9 5h11M9 12h11M9 19h11M2 5l1.3 1.3L6 3.5M2 12l1.3 1.3L6 10.5M2 19l1.3 1.3L6 17.5',
  eye: 'M2 12Q12-4 22 12 12 28 2 12ZM15 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0',
  chat: 'M20 15a4 4 0 0 1-4 4H9l-5 3v-7a4 4 0 0 1-1-3V8a4 4 0 0 1 4-4h9a4 4 0 0 1 4 4zM8 10h7m-7 4h4',
  file: 'M5 3h9l5 5v13H5zM13 3v6h6M9 13h6m-6 4h4',
  project: 'M2 6V4h7l2 3h11v13H2zM2 10h20',
  search: 'M17 10a7 7 0 1 1-14 0 7 7 0 0 1 14 0ZM15 15l6 6',
  check: 'm5 12 4.5 4.5L19 7',
  x: 'm6 6 12 12m0-12L6 18',
  share: 'M12 15V2m-5 5 5-5 5 5M5 11H3v10h18V11h-2',
  lock: 'M5 10h14v11H5zM8 10V7a4 4 0 0 1 8 0v3M12 15v2',
  unlock: 'M5 10h14v11H5zM8 10V7a4 4 0 0 1 8-1M12 15v2',
  spark: 'M10 4Q10 13 1 13 10 13 10 22 10 13 19 13 10 13 10 4ZM19 1v7m-3.5-3.5h7'
};
const icon = name => `<svg viewBox="0 0 24 24" aria-hidden="true"><path d="${icons[name]}"/></svg>`;
document.querySelectorAll('[data-icon]').forEach(el => el.outerHTML = icon(el.dataset.icon));

// Stagger the masonry and project the entire wall onto an angled plane.
for (let row = 0; row < 4; row++) {
  let x = 0;
  for (const width of row % 2 ? [22, 44, 44, 22] : [44, 44, 44]) {
    $('bricks').insertAdjacentHTML('beforeend', `<g transform="translate(${x} ${row * 21})">
      ${row === 0 ? `<path d="M0 0l-18-17h${width}l18 17Z" fill="var(--top)"/>` : ''}
      ${x === 0 ? '<path d="M0 0l-18-17v21l18 17Z" fill="var(--side)"/>' : ''}
      <rect width="${width}" height="21" rx="1" fill="url(#face)"/></g>`);
    x += width;
  }
}

let db = createDemo();
let search = indexProject(db, 'room');
const user = $('user');
const resource = $('resource');
const options = {
  summary: ['Deal summary', 'Conversation', 'chat'],
  room: ['Deal room', 'Project', 'project'],
  terms: ['Term sheet', 'File', 'file'],
  precedent: ['Merger precedent', 'File', 'file'],
  retrieval: ['File retrieval', 'Model context', 'search'],
  picker: ['Matter search', 'Matter picker', 'search']
};
for (const [id, [title, type]] of Object.entries(options)) resource.add(new Option(title + ' · ' + type, id));
for (const p of db.people.values()) user.add(new Option(p.name + ' · ' + p.role, p.id));

function identity(person) {
  const initials = person.name.split(' ').map(word => word[0]).join('');
  return `<span class="avatar ${person.id}">${initials}</span>
    <span><strong>${person.name}</strong><small>${person.role}</small></span>`;
}

let timer;
function toast(message) {
  clearTimeout(timer);
  $('toast').textContent = message;
  timer = setTimeout(() => $('toast').textContent = '', 3000);
}

function render() {
  const person = db.people.get(user.value);
  const key = resource.value;
  const [title, type, symbol] = options[key];
  const id = key === 'retrieval' ? 'room' : key;
  const data = db.resource(id);
  const decision = key === 'picker'
    ? { allowed: true, checks: [{ kind: 'directory', pass: true }] }
    : db.inspect(person.id, id);
  const { allowed, checks } = decision;
  $('who').innerHTML = identity(person);
  $('what').innerHTML = `<span class="object-icon">${icon(symbol)}</span>
    <span><strong>${title}</strong><small>${type}</small></span>`;
  $('diagram').classList.toggle('denied', !allowed);
  $('verdict-mark').setAttribute('d', allowed ? 'M-12 -2l8 8 16 -18' : 'M-10 -12l20 20m0 -20L-10 8');
  const name = person.name.split(' ')[0];
  const action = key === 'picker' ? 'search matters' : key === 'retrieval' ? 'retrieve eligible files' : 'open this ' + type.toLowerCase();
  $('verdict').innerHTML = `${icon(allowed ? 'unlock' : 'lock')}
    <strong>Access ${allowed ? 'granted' : 'denied'}</strong>
    <span>${name} ${allowed ? 'can' : 'cannot'} ${action}.</span>
    <code>${allowed ? '200 OK' : '404 Not Found'}</code>`;

  $('count').textContent = `${checks.filter(c => c.pass).length} of ${checks.length} passed`;
  $('trace').innerHTML = checks.map(c => traceRow(c, person, data)).join('');
  $('actions').innerHTML = '';
  if (data?.kind === 'project' && key === 'room') {
    $('actions').innerHTML = `<select id="mode" aria-label="Project policy">
      <option value="filtered">Filtered view</option><option value="restricted">Restricted view</option></select>`;
    $('mode').value = data.restricted ? 'restricted' : 'filtered';
    $('mode').onchange = () => {
      data.restricted = $('mode').value === 'restricted';
      render();
      $('mode').focus();
    };
  }
  const view = data && db.read(person.id, id);
  if (!allowed) {
    $('preview').innerHTML = `<div class="empty"><span>${icon('lock')}</span><strong>Resource not found</strong>
      <p>The API returns the same 404 for unavailable and unknown resources.</p></div>`;
  } else if (key === 'picker' || key === 'retrieval') {
    showSearch(key, person);
  } else if (view.kind === 'chat') {
    showChat(view, data.owner === person.id);
  } else if (view.kind === 'project') {
    $('preview').innerHTML = `<p>${data.restricted ? 'Every matter must pass to open this project.' : 'Only files this user can open appear here.'}</p>`
      + view.files.map(f => `<button class="file-link" data-open="${f.id}">${icon('file')}${f.title}${icon('external')}</button>`).join('');
  } else {
    $('preview').innerHTML = `<h3>${icon('file')}${view.title}</h3><p class="body-text">${view.body}</p>`;
  }
}

function traceRow(check, person, data) {
  const { pass, kind, matter } = check;
  let title, description, tag = '';
  const name = person.name.split(' ')[0];
  if (kind === 'directory') {
    title = 'Matter directory';
    description = person.wallAdmin ? 'Admins see all matter names. Content still requires clearance.' :
      'Results include only matters this user can access.';
  } else if (kind === 'permission') {
    title = 'Resource permission';
    description = !pass ? 'No direct share or group access.' :
      data.owner === person.id ? name + ' owns this conversation.' :
      data.readers.has(person.id) ? name + ' has direct access.' : 'Shared with the deal team.';
  } else {
    const m = db.matters.get(matter);
    const policy = db.policies.get(matter);
    title = m.client + ' · ' + m.name;
    tag = { include: 'Allow list', exclude: 'Block list', open: 'Open' }[policy.type];
    description = policy.type === 'open' ? 'Everyone is cleared for this matter.' :
      `${name} is ${policy.members.has(person.id) ? '' : 'not '}on the ${tag.toLowerCase()}.`;
  }
  return `<div class="step ${pass ? 'pass' : 'fail'}">
    <span class="status" aria-label="${pass ? 'Passed' : 'Failed'}">${icon(pass ? 'check' : 'x')}</span>
    <div><strong>${title}</strong><p>${description}</p></div>${tag ? `<small>${tag}</small>` : ''}</div>`;
}

function showChat(view, owner) {
  if (owner) {
    $('actions').innerHTML = `<button id="open-share">${icon('share')} Share</button>`;
    $('open-share').onclick = openShare;
  }
  const items = view.sources.map(f => `<span class="chip">${icon('file')}${f.title}
    ${owner ? `<button data-remove="${f.id}" aria-label="Remove ${f.title}" title="Remove source">${icon('x')}</button>` : ''}</span>`);
  $('preview').innerHTML = `<h3>${icon('spark')} AI summary</h3><p class="body-text">${view.answer}</p>
    <div class="sources"><span>Attached sources</span><div>${items.join('') || 'None'}</div></div>
    ${items.length < 2 ? '<p class="hint">Removed sources still count. The answer may contain their content.</p>' : ''}`;
}

function showSearch(key, person) {
  const picker = key === 'picker';
  $('preview').innerHTML = `<input type="search" id="query" aria-label="Search" placeholder="Search by client, code or description">
    <div id="results" aria-live="polite"></div>`;
  const input = $('query');
  if (!picker) {
    $('trace').insertAdjacentHTML('beforeend', '<p class="retrieval-note">The project check comes first. Only cleared files compete for the top two spots. Each file is checked again before it reaches the model.</p>');
    input.placeholder = 'Search project files';
    input.value = 'review';
  }
  input.oninput = () => {
    let results;
    if (picker) {
      results = db.searchMatters(person.id, input.value)
        .map(m => `<div class="hit"><strong>${m.client} · ${m.name}</strong> <code>${m.id}</code></div>`);
    } else {
      const ids = db.rank(person.id, 'room', search(input.value), 2);
      results = db.context(person.id, 'room', ids)
        .map(f => `<div class="hit"><strong>${f.title}</strong><p>${f.body}</p></div>`);
    }
    $('results').innerHTML = results.join('') || '<p>No results</p>';
  };
  input.oninput();
}

function openShare() {
  $('feedback').textContent = '';
  $('recipients').innerHTML = [...db.people.values()].filter(p => p.id !== user.value)
    .map(p => `<div class="identity">${identity(p)}<button data-share="${p.id}">Share</button></div>`).join('');
  $('share').showModal();
}

$('recipients').onclick = event => {
  const button = event.target.closest('[data-share]');
  if (!button) return;
  const id = button.dataset.share;
  if (db.share(user.value, 'summary', id) === 'shared') {
    $('share').close();
    user.value = id;
    render();
    toast('Shared. Showing the recipient’s view.');
  } else {
    $('feedback').textContent = 'An ethical wall prevents sharing with this person.';
  }
};

function loadPolicy() {
  const wall = db.policies.get($('matter').value);
  $('policy').value = wall.type;
  $('members').innerHTML = [...db.people.values()].map(p =>
    `<label><input type="checkbox" value="${p.email}" ${wall.members.has(p.id) ? 'checked' : ''}>${p.name}</label>`).join('');
  $('members').hidden = wall.type === 'open';
  $('timeout').checked = false;
  $('sync').textContent = '';
}

$('edit').onclick = () => {
  $('matter').replaceChildren(...[...db.matters.values()].map(m => new Option(m.client + ' · ' + m.name, m.id)));
  $('matter').value = resource.value === 'terms' ? 'NS-104' : 'RW-208';
  loadPolicy();
  $('editor').showModal();
};
$('matter').onchange = loadPolicy;
$('policy').onchange = () => $('members').hidden = $('policy').value === 'open';
$('wall-form').onsubmit = event => {
  event.preventDefault();
  const type = $('policy').value;
  const emails = type === 'open' ? [] : [...$('members').querySelectorAll(':checked')].map(el => el.value);
  const result = db.syncWall($('matter').value, () => {
    if ($('timeout').checked) throw new Error('Offline');
    return { type, emails };
  });
  if (!result.applied) {
    $('sync').textContent = result.reason;
    return;
  }
  $('editor').close();
  render();
  toast(result.reason);
};

const scenarios = {
  blocked: ['leo', 'summary'], share: ['nora', 'summary'],
  admin: ['owen', 'summary'], search: ['leo', 'retrieval']
};

function reset(scenario) {
  db = createDemo();
  search = indexProject(db, 'room');
  [user.value, resource.value] = scenarios[scenario] ?? ['maya', 'summary'];
  render();
}
user.onchange = resource.onchange = render;
$('reset').onclick = () => { reset(); toast('Demo reset'); };
document.addEventListener('click', e => {
  const btn = e.target.closest('button');
  if (!btn) return;
  const action = btn.dataset;
  if ('close' in action) btn.closest('dialog').close();
  if (action.open) {
    resource.value = action.open;
    render();
  }
  if (action.remove && db.detach(user.value, 'summary', action.remove)) {
    render();
    toast('Source removed. Its wall still applies.');
  }
  if (action.case) {
    reset(action.case);
    toast('Example loaded with the original policies and shares.');
    $('diagram').scrollIntoView({ block: 'nearest' });
  }
});
render();
