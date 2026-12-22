import test from 'node:test';
import assert from 'node:assert/strict';
import { createDemo, indexProject } from '../docs/demo.js';

const north = 'NS-104';
const red = 'RW-208';
const sync = (db, id, type, ...emails) => db.syncWall(id, () => ({ type, emails }));

test('each grant needs both ordinary permission and every matter', () => {
  const db = createDemo();
  const cases = {
    maya: [true, true, true],
    leo:  [true, true, false],
    nora: [false, true, true],
    owen: [true, false, true]
  };
  for (const [user, checks] of Object.entries(cases)) {
    assert.deepEqual(db.inspect(user, 'summary').checks.map(c => c.pass), checks);
    assert.equal(Boolean(db.read(user, 'summary')), user === 'maya');
  }
  assert.equal(db.read('unknown', 'terms'), null);
});

test('a group link follows live group membership and policy', () => {
  const db = createDemo();
  assert.equal(db.read('leo', 'summary'), null);
  sync(db, red, 'open');
  assert.ok(db.read('leo', 'summary'));
  db.people.get('leo').groups = [];
  assert.equal(db.read('leo', 'summary'), null);
});

test('a direct share checks at grant, then rechecks on open', () => {
  const db = createDemo();
  assert.equal(db.share('maya', 'summary', 'leo'), 'blocked');
  assert.equal(db.chats.get('summary').readers.has('leo'), false);
  assert.equal(db.share('maya', 'summary', 'nora'), 'shared');
  assert.ok(db.read('nora', 'summary'));
  sync(db, red, 'exclude', 'nora@firm.example');
  assert.equal(db.read('nora', 'summary'), null);
});

test('only a cleared owner can manage sources or shares', () => {
  const db = createDemo();
  sync(db, red, 'open');
  assert.equal(db.detach('leo', 'summary', 'terms'), false);
  assert.equal(db.share('leo', 'summary', 'nora'), 'missing');
  sync(db, red, 'include');
  assert.equal(db.share('maya', 'summary', 'nora'), 'missing');
  assert.equal(db.detach('maya', 'summary', 'precedent'), false);
});

test('removing a source never releases information already in an answer', () => {
  const db = createDemo();
  assert.ok(db.detach('maya', 'summary', 'precedent'));
  assert.deepEqual(db.read('maya', 'summary').sources.map(f => f.id), ['terms']);
  assert.equal(db.read('leo', 'summary'), null);
  assert.equal(db.share('maya', 'summary', 'leo'), 'blocked');
});

test('filtered project hides files, restricted project hides the entire room', () => {
  const db = createDemo();
  const room = db.read('leo', 'room');
  assert.deepEqual(room.files, [{ id: 'terms', title: 'Term sheet' }]);
  assert.equal(db.read('leo', 'precedent'), null);
  db.projects.get('room').restricted = true;
  assert.equal(db.read('leo', 'room'), null);
  assert.equal(db.rank('leo', 'room', []), null);
  assert.equal(db.read('maya', 'room').files.length, 2);
});

test('using a whole project adds even uncited files to conversation history', () => {
  const db = createDemo();
  db.chats.set('new', {
    ...db.chats.get('summary'), sources: new Set(), history: new Set(), answer: ''
  });
  assert.ok(db.read('leo', 'new'));
  assert.ok(db.attach('maya', 'new', 'room'));
  assert.equal(db.read('leo', 'new'), null);
  db.projects.get('room').files = ['terms'];
  assert.ok(db.detach('maya', 'new', 'room'));
  assert.equal(db.read('leo', 'new'), null);
});

test('matter search rechecks old candidate IDs and hides uncleared names', () => {
  const db = createDemo();
  assert.deepEqual(db.searchMatters('leo', 'Redwood', [red, 'unknown']), []);
  assert.equal(db.searchMatters('leo', 'asset purchase')[0].id, north);
  assert.equal(db.searchMatters('owen', 'ns-104')[0].id, north);
  assert.equal(db.read('owen', 'terms'), null);
  assert.equal(db.read('owen', 'summary'), null);
});

test('denied hits never crowd out a permitted result, even with stale labels', () => {
  const db = createDemo();
  const hits = indexProject(db, 'room')('review');
  assert.deepEqual(db.rank('maya', 'room', hits, 1), ['precedent']);
  assert.deepEqual(db.rank('leo', 'room', hits, 1), ['terms']);
  hits.find(h => h.id === 'precedent').matter = north;
  assert.deepEqual(db.rank('leo', 'room', hits, 1), ['terms']);
});

test('context rechecks files after a policy or matter change between ranking and use', () => {
  const db = createDemo();
  const candidates = db.rank('maya', 'room', indexProject(db, 'room')('review'));
  sync(db, red, 'exclude', 'maya@firm.example');
  assert.deepEqual(db.context('maya', 'room', candidates).map(f => f.title), ['Term sheet']);
  db.files.get('terms').matter = red;
  assert.deepEqual(db.context('maya', 'room', candidates), []);
  sync(db, north, 'include');
  assert.equal(db.context('maya', 'room', candidates), null);
});

test('a file grant is still required inside a readable project', () => {
  const db = createDemo();
  db.files.get('terms').readers.delete('maya');
  assert.equal(db.attach('maya', 'summary', 'room'), false);
  assert.equal(db.chats.get('summary').sources.has('room'), false);
  assert.deepEqual(db.context('maya', 'room', ['terms']), []);
  assert.deepEqual(db.read('maya', 'room').files.map(f => f.id), ['precedent']);
});

test('catalog sync cannot open a wall, even before the first policy arrives', () => {
  const db = createDemo();
  db.syncMatters([{ id: red, name: 'Renamed' }, { id: 'new' }]);
  assert.equal(db.cleared('leo', red), false);
  assert.equal(db.cleared('maya', 'new'), false);
  assert.equal(db.cleared('unknown', 'FL-001'), false);
  assert.equal(db.cleared('maya', 'unknown'), false);
});

test('provider failure, malformed policies and incomplete block lists preserve the old policy', () => {
  const db = createDemo();
  const previous = db.policies.get(red);
  for (const load of [
    () => { throw new Error('timeout'); },
    () => null,
    () => ({ type: 'exclude' }),
    () => ({ type: 'exclude', emails: ['maya@firm.example', 'missing@firm.example'] })
  ]) {
    assert.equal(db.syncWall(red, load).applied, false);
    assert.equal(db.policies.get(red), previous);
    assert.equal(db.cleared('leo', red), false);
    assert.equal(db.audit.at(-1).applied, false);
  }
});

test('inclusion lists drop unknown identities and normalize known email addresses', () => {
  const db = createDemo();
  const event = sync(db, north, 'include', ' MAYA@FIRM.EXAMPLE ', 'absent@firm.example');
  assert.ok(event.applied);
  assert.deepEqual(db.policies.get(north).members, new Set(['maya']));
  assert.equal(db.cleared('leo', north), false);
});
