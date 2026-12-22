import { parse } from "acorn";
import path from "node:path";

// Derive a historical graph before seeing any patch. Record local, static
// references. No target module is imported or executed.
export function build(files) {
  const rows = [];
  const cite = (p, line) => p.replace(/^infra-lens\//, "") + ":" + line;
  for (const [file, src] of Object.entries(files)) {
    if (!file.endsWith(".mjs")) continue;
    const ast = parse(src, {
      ecmaVersion: "latest",
      sourceType: "module",
      locations: true,
      allowHashBang: true,
    });
    const defs = new Map(),
      imports = new Map();
    for (const node of ast.body) {
      const d = node.declaration || node;
      if (d.type === "FunctionDeclaration" && d.id)
        defs.set(d.id.name, d.loc.start.line);
      if (d.type === "VariableDeclaration")
        for (const el of d.declarations) {
          if (
            el.id.type === "Identifier" &&
            ["ArrowFunctionExpression", "FunctionExpression"].includes(
              el.init?.type,
            )
          )
            defs.set(el.id.name, el.loc.start.line);
        }
      if (d.type === "ImportDeclaration" && d.source.value.startsWith(".")) {
        const dest = path.posix.join(path.posix.dirname(file), d.source.value);
        if (!(dest in files)) continue;
        for (const s of d.specifiers)
          imports.set(s.local.name, [dest, s.imported?.name || s.local.name]);
        rows.push(
          cite(file, d.loc.start.line) +
            " imports " +
            dest.replace(/^infra-lens\//, "") +
            " " +
            d.specifiers.map((x) => x.local.name).join(" "),
        );
      }
    }
    for (const [name, line] of defs)
      rows.push(cite(file, line) + " defines " + name);
    function visit(n, owner) {
      if (!n || typeof n.type !== "string") return;
      if (n.type === "FunctionDeclaration") owner = n.id?.name || owner;
      if (n.type === "VariableDeclarator" && defs.has(n.id?.name))
        owner = n.id.name;
      if (n.type === "CallExpression") {
        const call = n.callee.name;
        if (imports.has(call) || defs.has(call)) {
          const [p, name] = imports.get(call) || [file, call];
          rows.push(
            cite(file, n.loc.start.line) +
              " " +
              owner +
              " calls " +
              name +
              " in " +
              p.replace(/^infra-lens\//, ""),
          );
        }
        if (call === "test" && typeof n.arguments[0]?.value === "string") {
          owner = "test " + n.arguments[0].value.slice(0, 100);
          rows.push(cite(file, n.loc.start.line) + " " + owner);
        }
      }
      for (const child of Object.values(n)) {
        if (Array.isArray(child)) {
          for (const x of child) visit(x, owner);
        } else if (child?.type) visit(child, owner);
      }
    }
    visit(ast, "module");
  }
  return rows;
}
