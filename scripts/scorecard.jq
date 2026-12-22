# Only synthetic evaluation output is eligible for export.
[.[] | select(.Action=="output") | .Output | select(contains("WALLCHECK_TRIAL "))
 | split("WALLCHECK_TRIAL ")[1] | fromjson] as $trials
| ($trials | group_by(.id) | map(
  (map(select(.outcome=="pass")) | length) as $passed
  | {id:.[0].id, class:.[0].class, passed:$passed, total:length,
     verdict:(if length!=3 then "missing" elif $passed==3 then "pass"
              elif $passed==0 then "fail" else "flaky" end), trials:.}
)) as $cases
| {revision:$revision, version:$version, cases:($cases|length), attempts:($trials|length),
   verdicts:($cases | group_by(.verdict) | map({key:.[0].verdict, value:length}) | from_entries),
   results:$cases}
