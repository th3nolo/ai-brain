package main

import (
	"regexp"
	"strconv"
	"strings"
)

// Recognize the entire utterance. Unknown qualifiers, negations and competing
// measures must never disappear in a similarity score. This is a lookup key
// only: a match still requires a previously learned, authorized plan.
var intentSyntax = regexp.MustCompile(
	`^(?:please )?(?:can you |could you )?(?:show me |show |give me |tell me |what is |what's |how many |how much |count )?` +
		`(?:the )?(?:total number of |number of |count of |total |sum of )?(?:my |all )?(?:visible |available |accessible |logged |recorded )?` +
		`(?:(daily|monthly|quarterly|yearly|annual) )?(files?|documents?|chats?|projects?|resources?|items?|holdings|events?|work entries|entries|activity|minutes|time|effort|duration)` +
		`(?: are available| are visible| are accessible| can i (?:see|open|access)| do i have| have i got| were logged| was recorded| logged| recorded)?` +
		`(?: (?:by|per|for each|grouped by|broken down by) (kind|matter|day|month|quarter|year))?` +
		`(?: from ` + dayPattern + ` to ` + dayPattern + `)?(?: limit ([1-9][0-9]?|100))?$`)

func semanticIntent(q string) (plan, bool) {
	text := questionKey(q)
	m := intentSyntax.FindStringSubmatch(text)
	if m == nil {
		return plan{}, false
	}
	p := plan{dataset: "inventory", metric: "count(*)", group: m[3], from: m[4], to: m[5], limit: 100}
	switch m[2] {
	case "file", "files", "document", "documents":
		p.kind = "file"
	case "chat", "chats", "project", "projects":
		p.kind = strings.TrimSuffix(m[2], "s")
	case "event", "events", "entries", "work entries", "activity":
		p.dataset = "worklog"
	case "minutes", "time", "effort", "duration":
		p.dataset = "worklog"
		p.metric = "sum(minutes)"
	}
	// Listing resources and counting them are different requests.
	if p.dataset == "inventory" {
		if strings.Contains(text, "logged") || strings.Contains(text, "recorded") ||
			!(strings.Contains(text, "how many ") || strings.Contains(text, "number of ") || strings.Contains(text, "count ") || strings.Contains(text, "total ")) {
			return plan{}, false
		}
	} else if strings.Contains(text, "available") || strings.Contains(text, "can i open") ||
		(p.metric == "sum(minutes)" && m[2] != "minutes" && (strings.Contains(text, "count ") || strings.Contains(text, "number of ") || strings.Contains(text, "how many "))) {
		return plan{}, false
	}
	if m[1] != "" {
		if p.group != "" {
			return plan{}, false
		}
		p.group = map[string]string{"daily": "day", "monthly": "month", "quarterly": "quarter", "yearly": "year", "annual": "year"}[m[1]]
	}
	if m[6] != "" {
		if p.group == "" {
			return plan{}, false
		}
		p.limit, _ = strconv.Atoi(m[6])
	}
	if _, err := p.validateDates(); err != nil {
		return plan{}, false
	}
	return p, true
}
