// The simulator can inspect the checks. Only read() results belong in a user response.
export class Workspace {
  people = new Map();
  matters = new Map();
  policies = new Map();
  files = new Map();
  projects = new Map();
  chats = new Map();
  audit = [];

  constructor(people) {
    for (const person of people) this.people.set(person.id, person);
  }

  // Catalog imports never overwrite policies. New matters start inaccessible.
  syncMatters(rows) {
    for (const row of rows) this.matters.set(row.id, { ...row });
  }

  syncWall(id, fetchPolicy) {
    if (!this.matters.has(id)) throw new Error('Unknown matter');
    const record = (applied, reason) => {
      const event = { id, applied, reason };
      this.audit.push(event);
      return event;
    };

    let policy;
    try {
      policy = fetchPolicy();
    } catch {
      return record(false, 'Provider unavailable. Previous policy retained.');
    }
    const { type, emails } = policy ?? {};
    if (!['include', 'exclude', 'open'].includes(type) || !Array.isArray(emails) ||
        (type === 'open' && emails.length)) {
      return record(false, 'Invalid update. Previous policy retained.');
    }

    const directory = new Map([...this.people.values()].map(p => [p.email.toLowerCase(), p.id]));
    const members = new Set();
    let missed = false;
    for (const email of emails) {
      const person = typeof email === 'string' && directory.get(email.trim().toLowerCase());
      if (person) members.add(person);
      else missed = true;
    }
    if (missed && type === 'exclude') {
      return record(false, 'Incomplete block list. Previous policy retained.');
    }
    this.policies.set(id, { type, members });
    return record(true, missed ? 'Unmatched people omitted from allow list.' : 'Policy applied.');
  }

  cleared(user, matter) {
    if (!this.people.has(user) || !this.matters.has(matter)) return false;
    const wall = this.policies.get(matter);
    switch (wall?.type) {
      case 'open': return true;
      case 'include': return wall.members.has(user);
      case 'exclude': return !wall.members.has(user);
      default: return false;
    }
  }

  searchMatters(user, query, candidates = this.matters.keys()) {
    const person = this.people.get(user);
    if (!person) return [];
    // An index may suggest candidate IDs. Always hydrate and authorize current rows.
    return [...new Set(candidates)].map(id => this.matters.get(id))
      .filter(m => m && (person.wallAdmin || this.cleared(user, m.id)))
      .filter(m => [m.id, m.name, m.client, m.description].join(' ').toLowerCase()
        .includes(query.trim().toLowerCase()))
      .map(({ id, client, name }) => ({ id, client, name }));
  }

  // For a project source, even an uncited file contributes its wall.
  projectMatters(project) {
    return [project.matter, ...project.files.map(id => this.files.get(id)?.matter)];
  }

  resource(id) {
    return this.files.get(id) ?? this.projects.get(id) ?? this.chats.get(id);
  }

  required(resource, restricted = false) {
    const ids = new Set([resource.matter]);
    if (resource.kind === 'project' && restricted) {
      for (const id of this.projectMatters(resource)) ids.add(id);
    }
    if (resource.kind === 'chat') {
      for (const id of resource.history) ids.add(id);
      for (const id of resource.sources) {
        const source = this.resource(id);
        const matters = source?.kind === 'project' ? this.projectMatters(source) : [source?.matter];
        for (const matter of matters) ids.add(matter);
      }
    }
    return [...ids];
  }

  inspect(user, id) {
    const resource = this.resource(id);
    const person = this.people.get(user);
    if (!person || !resource) return { allowed: false, checks: [] };
    const permission = resource.readers.has(user) || person.groups.some(g => resource.groups?.has(g));
    const checks = [{ kind: 'permission', pass: permission }];
    for (const matter of this.required(resource, resource.restricted)) {
      checks.push({ kind: 'matter', matter, pass: this.cleared(user, matter) });
    }
    return { allowed: checks.every(c => c.pass), checks };
  }

  read(user, id) {
    if (!this.inspect(user, id).allowed) return null;
    const resource = this.resource(id);
    const { kind, title } = resource;
    if (kind === 'file') return { kind, title, body: resource.body };
    if (kind === 'project') {
      const files = resource.files.filter(file => this.inspect(user, file).allowed)
        .map(file => ({ id: file, title: this.files.get(file).title }));
      return { kind, title, files };
    }
    if (kind === 'chat') {
      const sources = [...resource.sources].filter(key => this.inspect(user, key).allowed)
        .map(key => ({ id: key, title: this.resource(key).title }));
      return { kind, title, answer: resource.answer, sources };
    }
    return null;
  }

  attach(user, chatId, sourceId) {
    const chat = this.chats.get(chatId);
    const source = this.files.get(sourceId) ?? this.projects.get(sourceId);
    if (!chat || !source || chat.owner !== user || !this.inspect(user, chatId).allowed ||
        !this.inspect(user, sourceId).allowed) return false;
    // Browsing can hide files. Attaching consumes the entire project.
    if (source.kind === 'project' && !source.files.every(id => this.inspect(user, id).allowed)) return false;
    for (const id of this.required(source, true)) chat.history.add(id);
    chat.sources.add(sourceId);
    return true;
  }

  detach(user, chatId, sourceId) {
    const chat = this.chats.get(chatId);
    if (!chat || chat.owner !== user || !this.inspect(user, chatId).allowed) return false;
    // Preserve the union before dropping the live reference. Old answers survive.
    for (const id of this.required(chat)) chat.history.add(id);
    return chat.sources.delete(sourceId);
  }

  share(user, chatId, recipient) {
    const chat = this.chats.get(chatId);
    if (!chat || chat.owner !== user || !this.inspect(user, chatId).allowed ||
        !this.people.has(recipient)) return 'missing';
    if (!this.required(chat).every(id => this.cleared(recipient, id))) return 'blocked';
    chat.readers.add(recipient);
    return 'shared';
  }

  // The index holds potentially stale labels and scores, never trusted file text.
  rank(user, projectId, hits, limit = 3) {
    const project = this.projects.get(projectId);
    if (!project || !this.inspect(user, projectId).allowed) return null;
    return hits.filter(hit => project.files.includes(hit.id) &&
        this.cleared(user, hit.matter) && this.inspect(user, hit.id).allowed)
      .sort((a, b) => b.score - a.score).slice(0, limit).map(hit => hit.id);
  }

  context(user, projectId, candidates) {
    // Recheck immediately before handing current content to the model.
    const project = this.projects.get(projectId);
    if (!project || !this.inspect(user, projectId).allowed) return null;
    return candidates.flatMap(id => {
      if (!project.files.includes(id)) return [];
      const file = this.read(user, id);
      return file ? [file] : [];
    });
  }
}
