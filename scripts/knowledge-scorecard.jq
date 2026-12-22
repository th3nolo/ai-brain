# Name and result only. Exclude the suite parent and retain missing results.
[.[] | select((.Test // "") | startswith("TestKnowledge") and .!="TestKnowledgeRetrieval")]
| group_by(.Test)
| map({id: .[0].Test, verdict: ([.[] | .Action | select(.=="pass" or .=="fail" or .=="skip")] | last // "missing")})
| {revision:$revision, cases:length, passed:map(select(.verdict=="pass"))|length, results:.}
