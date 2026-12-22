# Preserve the test verdict without exporting questions, answers or tokens.
[.[] | select((.Test // "") | startswith("TestCompanyQuestions/") or startswith("TestBrain"))]
| group_by(.Test)
| map({id: .[0].Test,
       stage: (.[0].Test | if startswith("TestBrain") then "workflow" else split("/")[1] | split("_")[0] end),
       verdict: ([.[] | .Action | select(.=="pass" or .=="fail" or .=="skip")] | last // "missing")})
| {revision:$revision, cases:length, passed:map(select(.verdict=="pass"))|length,
   stages:(group_by(.stage) | map({stage:.[0].stage,cases:length,passed:map(select(.verdict=="pass"))|length})), results:.}
