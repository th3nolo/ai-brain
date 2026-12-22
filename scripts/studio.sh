#!/usr/bin/env bash
# Operate on public source history only. No downloads or dependency installs here.
set -euo pipefail
: "${INFRA_LENS_ROOT:?set INFRA_LENS_ROOT to your infra-lens checkout (see ENGINEERING.md)}"
pin=5c248cf13e4770eda82d97a4aebebfeaa91c9d92
if [[ $(git -C "$INFRA_LENS_ROOT" rev-parse HEAD) != "$pin" ]]; then
  echo "Expected th3nolo/infra-lens at $pin" >&2
  exit 1
fi
mkdir -p dist
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT

# Run the pinned tree, including its validator, independent of worktree edits.
git -C "$INFRA_LENS_ROOT" --no-replace-objects archive "$pin" | tar -xf - -C "$work"
lens="$work/infra-lens/bin/infra-lens.mjs"
revision=$(git rev-parse HEAD)
./wallcheck map "$revision" >"$work/source.json"
./wallcheck -behavior map "$revision" >"$work/behavior.json"
jq -e --arg revision "$revision" '
  .wallcheck.behavior.revision==$revision and
  any(.wallcheck.behavior.facts[]; .kind=="guard") and
  any(.wallcheck.behavior.facts[]; .kind=="invariant" and (.links|length)>0) and
  any(.wallcheck.behavior.facts[]; .kind=="counterexample" and .contract!=null) and
  (.wallcheck.behavior.contracts|length)>0
' "$work/behavior.json"
jq -S 'del(.wallcheck.behavior)' "$work/behavior.json" >"$work/projected.json"
jq -S . "$work/source.json" | cmp - "$work/projected.json"
python3 tools/behavior/knowledge.py search "$work/behavior.json" 'admin resources' --json |
  jq -e --arg revision "$revision" '.revision==$revision and (.evidence|length)>0'
node "$lens" layout --spec "$work/source.json" --out "$work/infra-spec.json"
node "$work/.agents/skills/infra-lens-onboarding/scripts/validate-spec.mjs" "$work/infra-spec.json" --strict
jq -e --arg revision "$revision" '
  .project.repos[0].head==$revision and
  any(.wallcheck.links[]; .from=="http.go" and .kind=="route" and
    .subject=="POST /v1/analytics/query → queryAnalytics" and .to=="analytics.go")
' "$work/infra-spec.json"
node "$lens" path --spec "$work/infra-spec.json" --from http --to analytics --json |
  jq -e '.found and .hopCount==1 and .edges[0].reference.file=="http.go"'
node "$lens" blast-radius --spec "$work/infra-spec.json" --node analytics --json |
  jq -e '.found and (.directImpacted|length)>0'
node "$lens" build-ui --spec "$work/infra-spec.json" --out "$work/wallcheck-studio.html"
test -s "$work/wallcheck-studio.html"

./wallcheck replay >"$work/replay.json"
jq -e '.incompletePairs==0 and .gradedMerges==(.cases|length) and .gradedMerges>=4' "$work/replay.json"
jq '{planner,gradedMerges,better,tied,worse,macro}' "$work/replay.json"
install -m 0644 "$work/LICENSE" dist/LICENSE.infra-lens
install -m 0644 "$work"/{infra-spec.json,wallcheck-studio.html,replay.json} dist/
