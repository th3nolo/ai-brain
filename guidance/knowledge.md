# AI Brain analytics metric selection

Use this guidance for reviewed inventory and worklog calculations. A policy question requires a source passage and falls outside this calculation task.

The current authorized catalog is authoritative. Choose a listed metric first. Use only its dataset and listed columns. Scope is the viewer's currently readable resources, including historical matter restrictions.

- resource_count uses COUNT(*) on inventory. Choose this for files, chats and projects. A resource with many entries counts once. Inventory describes the present.
- event_count uses COUNT(*) on worklog. Choose this for the number of work entries regardless of duration.
- logged_minutes uses SUM(minutes) on worklog. Choose this for recorded time in minutes. Overlapping entries add together. Billing and utilization have no definition here.

Use the primary matter for grouping. A resource may inherit other restrictions. Calendar dimensions use UTC work dates and calendar years. A calendar quarter begins in January, April, July or October. A ranked list sorts by descending value and uses a bounded limit. Availability of these concepts depends on the catalog for this request.
