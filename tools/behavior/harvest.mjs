// Parse one read-only snapshot. Never import, evaluate or run any indexed file.
import { contractsFor } from "./contracts.mjs";
import fs from "node:fs";
import path from "node:path";
import { parse } from "acorn";
import { build } from "./graph.mjs";
import { createHash } from "node:crypto";
import { fileURLToPath } from "node:url";

const allow =
  /^(?:infra-lens\/(?:src|bin|test)\/[\w-]+(?:\.test)?\.(?:mjs|go|py)|scripts\/golden-regression\/check-org(?:\.test)?\.mjs|(?:infra-lens\/)?README\.md|docs\/[\w-]+\.md)$/;
const cite = (f) => f.replace(/^infra-lens\/(?=src\/|bin\/|test\/)/, "");
const compact = (s, n = 320) => {
  const t = s.replace(/[\x00-\x20\x7f]+/g, " ").trim();
  return t.length > n ? t.slice(0, n - 1) + "…" : t;
};
function visit(n, fn, parent = null) {
  if (!n?.type) return;
  if (fn(n, parent) === false) return;
  for (const value of Object.values(n)) {
    if (Array.isArray(value)) {
      for (const c of value) visit(c, fn, n);
    } else if (value?.type) visit(value, fn, n);
  }
}
export function harvest(root) {
  const contracts = {},
    files = {},
    digests = {},
    facts = [],
    seen = new Set();
  const entries = fs.readdirSync(root, {
    recursive: true,
    withFileTypes: true,
  });
  for (const entry of entries) {
    const p = path.join(entry.parentPath, entry.name),
      f = path.relative(root, p);
    if (!allow.test(f) || !entry.isFile()) continue;
    if (fs.realpathSync(p) !== path.resolve(p))
      throw Error("indirect source " + f);
    if (fs.statSync(p).size > 2097152) throw Error("oversized source " + f);
    const bytes = fs.readFileSync(p);
    digests[f] = createHash("sha256").update(bytes).digest("hex");
    files[f] = bytes.toString("utf8");
  }
  const sorted = Object.keys(files).sort();
  const structure = build(Object.fromEntries(sorted.map((k) => [k, files[k]])));
  const symbols = new Map(),
    calls = new Map();
  for (const line of structure) {
    const m = /^(.+?):(\d+) (\S+) calls (\S+) in (.+)$/.exec(line);
    if (!m) continue;
    const key = m[1] + "#" + m[3];
    if (!calls.has(key)) calls.set(key, new Set());
    calls.get(key).add(m[5] + "#" + m[4]);
  }
  for (const file of sorted) {
    const src = files[file],
      f = cite(file),
      lines = src.split(/\r?\n/);
    const add = (kind, line, owner, content, refs = [], end = line) => {
      const text = compact(content, kind === "assertion" ? 490 : 360);
      if (!text || text.length < 5 || !line || line > lines.length) return;
      const key = [f, kind, owner, text].join("|");
      if (seen.has(key)) return;
      seen.add(key);
      facts.push({
        kind,
        file: f,
        line,
        end,
        owner: compact(owner, 118),
        text,
        links: [...new Set(refs)].slice(0, 10),
      });
    };
    if (file.endsWith(".md")) {
      let topic = "",
        code = false;
      for (let i = 0; i < lines.length; i++) {
        const s = lines[i].trim();
        if (s.startsWith("~~~") || s.startsWith("\x60\x60\x60")) code = !code;
        if (code) continue;
        if (/^#+ /.test(s)) {
          topic = s.replace(/^#+ /, "");
          continue;
        }
        if (s.length < 15 || s.startsWith("<!--") || s.startsWith("!["))
          continue;
        let end = i;
        while (
          end + 1 < lines.length &&
          lines[end + 1].trim() &&
          !/^(?:#+ |[-*] |\||\x60{3})/.test(lines[end + 1]) &&
          end - i < 4
        )
          end++;
        add(
          "doc",
          i + 1,
          topic,
          lines.slice(i, end + 1).join(" "),
          [],
          end + 1,
        );
        i = end;
      }
      continue;
    }
    if (!file.endsWith(".mjs")) {
      let owner = "module";
      for (let i = 0; i < lines.length; i++) {
        const def = /^(?:def|func) (\w+)/.exec(lines[i]);
        if (def) owner = def[1];
        if (/^\s*(?:return |raise |if |assert )/.test(lines[i]))
          add(
            "guard",
            i + 1,
            owner,
            lines.slice(i, i + 2).join(" "),
            [],
            Math.min(lines.length, i + 2),
          );
      }
      continue;
    }
    const ast = parse(src, {
      ecmaVersion: "latest",
      sourceType: "module",
      locations: true,
      allowHashBang: true,
    });
    const raw = (n) => src.slice(n.start, n.end);
    const names = new Map();
    for (const node of ast.body) {
      const d = node.declaration || node;
      if (d.type === "ImportDeclaration" && d.source.value.startsWith(".")) {
        const p = path.posix.join(path.posix.dirname(file), d.source.value);
        if (!(p in files)) continue;
        for (const spec of d.specifiers)
          names.set(
            spec.local.name,
            cite(p) + "#" + (spec.imported?.name || spec.local.name),
          );
      }
      if (d.type === "FunctionDeclaration" && d.id)
        names.set(d.id.name, f + "#" + d.id.name);
    }
    const tests = file.endsWith(".test.mjs");
    if (tests) {
      const compiled = contractsFor({
        ast,
        src,
        path: file,
        file: f,
        names,
        sha: digests[file],
      });
      Object.assign(contracts, compiled.contracts);
      facts.push(...compiled.facts);
    }
    visit(ast, (node, parent) => {
      if (
        tests &&
        node.type === "CallExpression" &&
        node.callee?.name === "test" &&
        typeof node.arguments[0]?.value === "string"
      ) {
        const topic = node.arguments[0].value;
        const refs = [],
          assertions = [],
          examples = [];
        visit(node, (c) => {
          if (c.type === "CallExpression" && names.has(c.callee?.name))
            refs.push(names.get(c.callee.name));
          if (
            c.type === "CallExpression" &&
            /^assert(?:\.|\()/.test(raw(c.callee) + "(")
          ) {
            assertions.push(c);
            return false;
          }
          if (c.type === "VariableDeclarator" && c.init && examples.length < 5)
            examples.push(c);
        });
        const interesting = assertions.filter(
          (a) => !/^assert\.(?:ok|equal)\((?:true|false)[,)]/.test(raw(a)),
        );
        if (!interesting.length)
          add(
            "scenario",
            node.loc.start.line,
            topic,
            compact(raw(node), 280),
            refs,
            node.loc.end.line,
          );
        for (let k = 0; k < interesting.length; k += 2) {
          const chunk = interesting.slice(k, k + 2),
            a = chunk[0];
          const setup = examples
            .filter(
              (e) =>
                e.end < a.start &&
                chunk.some((x) => e.id.name && raw(x).includes(e.id.name)),
            )
            .at(-1);
          const body =
            (setup ? compact(raw(setup), 112) + " → " : "") +
            chunk.map((c) => compact(raw(c), 183)).join(" · ");
          add(
            "assertion",
            a.loc.start.line,
            topic,
            body,
            refs,
            chunk.at(-1).loc.end.line,
          );
        }
        return false;
      }
      if (tests) return;
      if (
        ![
          "FunctionDeclaration",
          "FunctionExpression",
          "ArrowFunctionExpression",
        ].includes(node.type)
      )
        return;
      const owner = node.id?.name || parent?.id?.name || parent?.key?.name;
      if (!owner) return;
      const key = f + "#" + owner,
        refs = [...(calls.get(key) || [])];
      symbols.set(key, node.loc.start.line);
      let first = node.loc.start.line - 1;
      while (
        first > 0 &&
        /^ *\/\//.test(lines[first - 1]) &&
        node.loc.start.line - first < 7
      )
        first--;
      if (first < node.loc.start.line - 1)
        add(
          "rationale",
          first + 1,
          owner,
          lines
            .slice(first, node.loc.start.line - 1)
            .map((s) => s.replace(/^ *\/\/ */, ""))
            .join(" "),
          refs,
          node.loc.start.line - 1,
        );
      visit(node.body, (c) => {
        if (c !== node.body && /Function/.test(c.type)) return false;
        if (
          c.type === "IfStatement" &&
          /^(?:\s*[{]?\s*)(?:return|throw|continue|break)\b/.test(
            raw(c.consequent),
          )
        ) {
          add(
            "guard",
            c.loc.start.line,
            owner,
            "if (" +
              compact(raw(c.test), 190) +
              ") " +
              compact(raw(c.consequent), 152),
            refs,
            c.consequent.loc.end.line,
          );
          return false;
        }
        if (
          c.type === "ThrowStatement" ||
          (c.type === "ReturnStatement" &&
            c.argument &&
            raw(c.argument).length > 8)
        ) {
          add(
            c.type === "ThrowStatement" ? "reject" : "return",
            c.loc.start.line,
            owner,
            raw(c),
            refs,
            c.loc.end.line,
          );
        }
      });
    });
  }
  for (const row of structure) {
    const m = /^(.+?):(\d+) (\S+) calls (\S+) in (.+)$/.exec(row);
    if (!m || m[1].includes("test/")) continue;
    facts.push({
      kind: "call",
      file: m[1],
      line: +m[2],
      end: +m[2],
      owner: m[3],
      text: "calls " + m[4] + " in " + m[5],
      links: [m[5] + "#" + m[4]],
    });
  }
  return {
    contracts,
    digests,
    facts,
    symbols: Object.fromEntries(symbols),
    structure,
  };
}
if (
  process.argv[1] &&
  fileURLToPath(import.meta.url) === path.resolve(process.argv[1])
) {
  process.stdout.write(JSON.stringify(harvest(path.resolve(process.argv[2]))));
}
