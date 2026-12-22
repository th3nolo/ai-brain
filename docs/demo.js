import { Workspace } from './engine.js';

export function createDemo() {
  const db = new Workspace([
    { id: 'maya', name: 'Maya Chen', role: 'Lead counsel', groups: ['team'] },
    { id: 'leo', name: 'Leo Park', role: 'Associate', groups: ['team'] },
    { id: 'nora', name: 'Nora Ellis', role: 'Partner', groups: [] },
    { id: 'owen', name: 'Owen Reed', role: 'Wall admin', groups: ['team'], wallAdmin: true }
  ].map(p => ({ ...p, email: p.id + '@firm.example' })));

  db.syncMatters([
    { id: 'NS-104', client: 'Northstar', name: 'Acquisition', description: 'Asset purchase' },
    { id: 'RW-208', client: 'Redwood', name: 'Merger', description: 'Precedent transaction' },
    { id: 'FL-001', client: 'Firm', name: 'Library', description: 'Training and templates' }
  ]);
  db.syncWall('NS-104', () => ({ type: 'include', emails: ['maya', 'leo', 'nora'].map(id => db.people.get(id).email) }));
  db.syncWall('RW-208', () => ({ type: 'exclude', emails: ['leo@firm.example'] }));
  db.syncWall('FL-001', () => ({ type: 'open', emails: [] }));

  const readers = () => new Set(db.people.keys());
  for (const file of [
    { id: 'terms', title: 'Term sheet', matter: 'NS-104',
      body: 'Northstar proposes a 30-day review period. Closing requires board approval.' },
    { id: 'precedent', title: 'Merger precedent', matter: 'RW-208',
      body: 'Redwood allowed 45 days for review. The review included a separate regulatory check.' }
  ]) db.files.set(file.id, { ...file, kind: 'file', readers: readers() });

  db.projects.set('room', {
    kind: 'project', title: 'Deal room', matter: 'NS-104', readers: readers(),
    files: ['terms', 'precedent'], restricted: false
  });
  db.chats.set('summary', {
    kind: 'chat', title: 'Deal summary', matter: 'NS-104', owner: 'maya',
    readers: new Set(['maya']), groups: new Set(['team']), sources: new Set(), history: new Set(),
    answer: 'Northstar proposes a 30-day review, 15 days shorter than the Redwood precedent. Only the Redwood terms mention a separate regulatory check.'
  });
  for (const file of db.projects.get('room').files) db.attach('maya', 'summary', file);
  return db;
}

// A deterministic stand-in for search, with an explicit snapshot of the index.
export function indexProject(db, projectId) {
  const rows = db.projects.get(projectId).files.map(id => {
    const { matter, title, body } = db.files.get(id);
    return { id, matter, text: (title + ' ' + body).toLowerCase() };
  });
  return query => rows.map(({ id, matter, text }) => {
    const term = query.trim().toLowerCase();
    return { id, matter, score: term ? text.split(term).length - 1 : 1 };
  }).filter(hit => hit.score > 0);
}
