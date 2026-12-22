import test from 'node:test';
import assert from 'node:assert/strict';
import { once } from 'node:events';
import { createApp } from '../server.js';
import { createDemo } from '../docs/demo.js';

async function setup(t) {
  const db = createDemo();
  const server = createApp(db).listen(0, '127.0.0.1');
  await once(server, 'listening');
  t.after(() => server.close());
  const url = 'http://127.0.0.1:' + server.address().port;
  const request = async (user, path, method = 'GET') => {
    const headers = user ? { 'X-Demo-User': user } : {};
    const res = await fetch(url + '/api/' + path, { headers, method });
    assert.equal(res.headers.get('cache-control'), 'no-store');
    return { status: res.status, body: await res.json() };
  };
  return { db, request };
}

test('blocked, unshared, unauthenticated and missing links give the same response', async t => {
  const { request } = await setup(t);
  const missing = await request('maya', 'resources/unknown');
  assert.deepEqual(missing, { status: 404, body: { error: 'Not found' } });
  for (const user of ['leo', 'nora', 'owen', null]) {
    assert.deepEqual(await request(user, 'resources/summary'), missing);
  }
  const result = await request('maya', 'resources/summary');
  assert.equal(result.status, 200);
  assert.deepEqual(Object.keys(result.body).sort(), ['answer', 'kind', 'sources', 'title']);
});

test('HTTP shares disclose no blocked matter and cannot bypass later revocation', async t => {
  const { db, request } = await setup(t);
  assert.deepEqual(await request('maya', 'summary/share/leo', 'POST'),
    { status: 403, body: { error: 'An ethical wall prevents sharing.' } });
  assert.equal((await request('maya', 'summary/share/nora', 'POST')).status, 200);
  assert.equal((await request('nora', 'resources/summary')).status, 200);
  db.syncWall('RW-208', () => ({ type: 'include', emails: [] }));
  assert.equal((await request('nora', 'resources/summary')).status, 404);
});

test('search and retrieval responses omit hidden titles, snippets and matter details', async t => {
  const { request } = await setup(t);
  assert.deepEqual((await request('leo', 'matters?q=Redwood')).body, []);
  const result = await request('leo', 'retrieve?q=review');
  assert.deepEqual(result.body.map(file => file.title), ['Term sheet']);
  assert.doesNotMatch(JSON.stringify(result.body), /redwood|precedent|regulatory/i);
});
