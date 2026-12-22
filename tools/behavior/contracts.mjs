// Extract fixture-scoped laws from named, top-level node:test cases.
// The graph is data. Execution always uses a separate, verified test file.
import { createHash } from "node:crypto";

const digest = (data) => createHash("sha256").update(data).digest("hex");
const cut = (s, n) => {
  s = s.replace(/[\x00-\x20\x7f]+/g, " ").trim();
  return s.length > n ? s.slice(0, n - 1) + "…" : s;
};

export function contractsFor({ ast, src, path, file, names, sha }) {
  const raw = (node) => src.slice(node.start, node.end);
  const validImport = (name, mod) =>
    ast.body.some(
      (n) =>
        n.type === "ImportDeclaration" &&
        n.source.value === mod &&
        n.specifiers.some(
          (s) => s.local.name === name && s.type === "ImportDefaultSpecifier",
        ),
    );
  const contracts = {},
    facts = [];
  if (
    !validImport("assert", "node:assert/strict") ||
    !validImport("test", "node:test")
  )
    return { contracts, facts };
  const cases = ast.body
    .map((n) => n.expression)
    .filter(
      (n) =>
        n?.type === "CallExpression" &&
        n.callee.name === "test" &&
        typeof n.arguments[0]?.value === "string",
    );
  const counts = new Map();
  for (const n of cases)
    counts.set(
      n.arguments[0].value,
      1 + (counts.get(n.arguments[0].value) || 0),
    );
  for (const test of cases) {
    const [title, fn] = test.arguments,
      name = title.value;
    if (
      counts.get(name) !== 1 ||
      !name ||
      name.length > 256 ||
      /[\x00-\x1f]/.test(name) ||
      test.arguments.length !== 2 ||
      !["ArrowFunctionExpression", "FunctionExpression"].includes(fn.type)
    )
      continue;
    const id = "C" + digest([path, sha, name].join("\0")).slice(0, 12);
    const refs = new Set(),
      rules = [],
      setup = [];
    function walk(n, loop) {
      if (!n?.type || /Function/.test(n.type)) return;
      if (n.type === "ForOfStatement")
        loop = cut(raw(n.left) + " of " + raw(n.right), 132);
      if (n.type === "VariableDeclarator" && n.init && n.id.name) setup.push(n);
      if (n.type === "CallExpression" && names.has(n.callee.name))
        refs.add(names.get(n.callee.name));
      if (
        n.type === "CallExpression" &&
        n.callee.object?.name === "assert" &&
        !n.callee.computed
      ) {
        const matcher = n.callee.property.name,
          [arg, expected] = n.arguments;
        if (
          arg &&
          expected &&
          ["equal", "strictEqual", "deepEqual", "deepStrictEqual"].includes(
            matcher,
          )
        ) {
          const exp = raw(expected),
            left = raw(arg);
          // Only literal results and explicit absence have a safe contrasting value.
          const scalar =
            expected.type === "Literal" && !expected.regex && !expected.bigint;
          const empty = exp === "[]" || exp === "{}";
          const sequence =
            expected.type === "ArrayExpression" &&
            expected.elements.every((e) => e?.type === "Literal") &&
            ["deepEqual", "deepStrictEqual"].includes(matcher);
          if (
            !exp.includes("\n") &&
            (scalar || sequence || empty || exp === "undefined") &&
            left.length <= 230 &&
            exp.length <= 115 &&
            arg.type !== "SpreadElement" &&
            arg.type !== "Literal"
          ) {
            const neg = ["false", "undefined", "null", "0", "[]"].includes(exp);
            const rejected =
              exp === "true"
                ? "false"
                : exp === "false"
                  ? "true"
                  : exp === "undefined"
                    ? "null"
                    : exp === "null"
                      ? "undefined"
                      : exp === "0"
                        ? "1"
                        : empty
                          ? "null"
                          : typeof expected.value === "number"
                            ? "0"
                            : "null";
            const decl = setup.findLast(
              (s) =>
                s.end < n.start && left.split(/[^$\w]+/).includes(s.id.name),
            );
            // Byte positions are for verification in a disposable copy only.
            rules.push({
              kind: neg ? "counterexample" : "invariant",
              matcher,
              line: n.loc.start.line,
              end: n.loc.end.line,
              actual: cut(left, 230),
              expected: exp,
              fixture: loop || (decl ? cut(raw(decl), 132) : ""),
              rejected,
              offset: Buffer.byteLength(src.slice(0, arg.start)),
              length: Buffer.byteLength(left),
              actualHash: digest(left),
            });
          }
        }
      }
      for (const child of Object.values(n)) {
        if (Array.isArray(child)) for (const x of child) walk(x, loop);
        else if (child?.type) walk(child, loop);
      }
    }
    walk(fn.body);
    if (!rules.length) continue;
    contracts[id] = {
      path,
      sha256: sha,
      name,
      line: test.loc.start.line,
      end: test.loc.end.line,
      rules,
    };
    for (const [rule, r] of rules.entries()) {
      const given = r.fixture ? "given " + r.fixture + " → " : "";
      const text =
        given +
        r.matcher +
        "(" +
        r.actual +
        ", " +
        r.expected +
        ") · rejects " +
        r.rejected;
      facts.push({
        kind: r.kind,
        file,
        line: r.line,
        end: r.end,
        owner: cut(name, 118),
        text,
        contract: id,
        rule,
        links: [...refs].slice(0, 10),
      });
    }
  }
  return { contracts, facts };
}
