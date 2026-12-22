import { createServer } from 'node:http';
import { readFile } from 'node:fs/promises';
import { pathToFileURL } from 'node:url';
import { createDemo, indexProject } from './docs/demo.js';

// The local API has its own instance. The static playground is free to inspect
// and modify its *browser* copy without changing the API's trusted state.
export function createApp(db = createDemo()) {
  const search = indexProject(db, 'room');
  const assets = new Map([
    ['/', 'index.html'], ['/styles.css', 'styles.css'], ['/app.js', 'app.js'],
    ['/demo.js', 'demo.js'], ['/engine.js', 'engine.js'], ['/mark.svg', 'mark.svg']
  ]);
  const types = { html: 'text/html', css: 'text/css', js: 'text/javascript', svg: 'image/svg+xml' };

  return createServer(async (req, res) => {
    res.setHeader('Cache-Control', 'no-store');
    res.setHeader('X-Content-Type-Options', 'nosniff');
    const json = (status, body) => {
      res.writeHead(status, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify(body));
    };
    const missing = () => json(404, { error: 'Not found' });
    try {
      const { pathname, searchParams } = new URL(req.url, 'http://localhost');
      const asset = assets.get(pathname);
      if (req.method === 'GET' && asset) {
        const data = await readFile(new URL('./docs/' + asset, import.meta.url));
        res.writeHead(200, { 'Content-Type': types[asset.split('.').pop()] + '; charset=utf-8' });
        return res.end(data);
      }

      // Demo identities only. A real system must take this from a verified session.
      const user = req.headers['x-demo-user'];
      if (!db.people.has(user)) return missing();
      const query = searchParams.get('q') ?? '';
      if (req.method === 'GET') {
        if (pathname === '/api/matters') return json(200, db.searchMatters(user, query));
        if (pathname === '/api/retrieve') {
          const ids = db.rank(user, 'room', search(query));
          const context = ids && db.context(user, 'room', ids);
          return context ? json(200, context) : missing();
        }
        const resource = pathname.match(/^\/api\/resources\/([a-z]+)$/);
        if (resource) {
          const view = db.read(user, resource[1]);
          return view ? json(200, view) : missing();
        }
      }
      const share = pathname.match(/^\/api\/summary\/share\/([a-z]+)$/);
      if (req.method === 'POST' && share) {
        const result = db.share(user, 'summary', share[1]);
        if (result === 'blocked') return json(403, { error: 'An ethical wall prevents sharing.' });
        if (result === 'shared') return json(200, { shared: true });
      }
      return missing();
    } catch {
      return json(400, { error: 'Invalid request' });
    }
  });
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const port = Number(process.env.PORT ?? 3000);
  createApp().listen(port, '127.0.0.1', () => console.log('Wallcheck at http://127.0.0.1:' + port));
}
