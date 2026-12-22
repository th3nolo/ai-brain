// Static public scenarios. No accounts, model calls or service credentials.
const byId = (id) => document.getElementById(id);
function node(tag, text, style) {
  const n = document.createElement(tag);
  if (text) n.textContent = text;
  if (style) n.className = style;
  return n;
}

let topic = 0;
let stage = 1;
const scenarios = [
  [
    "First search",
    "Source found",
    "This passage matches the question. Read it in context before suggesting an answer for review.",
  ],
  [
    "Reviewed",
    "Reviewed by Maya",
    "A teammate proposed this answer. Maya, the space steward, checked it against the cited passage.",
  ],
  [
    "Conflict",
    "Needs clarification",
    "Two reviewed answers disagree. Ask the steward which guidance applies before acting.",
  ],
  [
    "Withdrawn",
    "Insufficient evidence",
    "The team withdrew both sources. Their passages and linked answers left the index together.",
  ],
  [
    "Outside team",
    "Insufficient evidence",
    "A reader outside this team sees the same result as a search with no matching records.",
  ],
];

function setActive(container, index) {
  Array.from(container.children).forEach((item, i) =>
    item.setAttribute("aria-pressed", String(i === index)),
  );
}

function draw() {
  setActive(byId("examples"), topic);
  setActive(byId("stage"), stage);
  const example = examples[topic];
  const [first] = example.sources;
  const [, status, note] = scenarios[stage];
  const title = node("h2", example.question);
  const reply = node("div", null, "reply s" + stage);
  const label = node("strong", status, "label");
  const message = [
    first.body,
    first.answer,
    "Which guidance applies?",
    "No current answer available.",
    "No current answer available.",
  ][stage];
  reply.append(label, node("p", message, "answer"), node("p", note, "note"));
  const records =
    stage > 2 ? [] : example.sources.slice(0, stage === 2 ? 2 : 1);
  const heading = node("h3", "Sources · " + records.length, "overline");
  const list = node("div");
  records.forEach((source, i) => {
    const details = node("details");
    details.open = stage === 1;
    const summary = node("summary");
    const label = node("div");
    label.append(
      node("b", source.title),
      node("span", example.area + "  /  " + source.kind + "  /  Revision 1"),
    );
    summary.append(
      node("span", String(i + 1).padStart(2, "0"), "number"),
      label,
    );
    details.append(summary);
    if (stage === 2) details.append(node("p", source.answer, "claim"));
    details.append(
      node("blockquote", source.body),
      node("small", "Wiki · Passage 1"),
    );
    list.append(details);
  });
  if (!records.length) list.append(node("p", "No passages to cite.", "empty"));
  byId("result").replaceChildren(title, reply, heading, list);
}

examples.forEach((item, i) => {
  const button = node("button");
  button.append(node("span", item.area), node("b", item.topic));
  button.onclick = () => {
    topic = i;
    draw();
  };
  byId("examples").append(button);
});

scenarios.forEach(([name], i) => {
  const button = node("button", name);
  button.onclick = () => {
    stage = i;
    draw();
  };
  byId("stage").append(button);
});
draw();
