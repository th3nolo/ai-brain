.PHONY: build check test smoke simulator package security evals studio

TAGS = netgo osusergo sqlite_omit_load_extension
VERSION := $(shell cat VERSION)

build:
	CGO_ENABLED=1 go build -mod=readonly -trimpath -buildvcs=false -buildmode=pie -tags '$(TAGS)' \
	  -ldflags="-X main.version=$(VERSION) -linkmode=external -extldflags=-Wl,-z,relro,-z,now,-z,noexecstack" -o wallcheck .
	ln -f wallcheck company-brain

check:
	go mod verify
	test -z "$$(gofmt -l *.go internal/engineering/*.go)"
	go vet -tags '$(TAGS)' ./...

test: check
	go test -tags '$(TAGS)' -race -count=1 -cover ./...

smoke: build
	bash scripts/smoke.sh

simulator:
	node --test test/walls.test.js

security: build
	govulncheck -tags 'netgo,osusergo,sqlite_omit_load_extension' ./...
	govulncheck -mode=binary ./wallcheck

evals:
	mkdir -p dist
	@status=0; go test -tags '$(TAGS)' -race -count=1 -json -run '^Test(Metric|AnalystTrials|Knowledge|CompanyQuestions|Brain)' ./... >dist/metric-evals.jsonl || status=$$?; \
	jq -s --arg revision "$$(git rev-parse HEAD 2>/dev/null || echo local)" --arg version "$(VERSION)" -f scripts/scorecard.jq dist/metric-evals.jsonl >dist/analyst-scorecard.json || exit 1; \
	if test "$$status" -ne 0; then cat dist/metric-evals.jsonl; exit "$$status"; fi
	jq -e '.cases>=15 and .verdicts.pass==.cases and .attempts==(.cases*3)' dist/analyst-scorecard.json
	test "$$(grep -c '"Action":"pass".*"Test":"TestMetricEvaluations/' dist/metric-evals.jsonl)" -ge 24
	jq -s --arg revision "$$(git rev-parse HEAD 2>/dev/null || echo local)" -f scripts/knowledge-scorecard.jq dist/metric-evals.jsonl >dist/knowledge-scorecard.json
	jq -e '.cases>=22 and .passed==.cases' dist/knowledge-scorecard.json
	jq -s --arg revision "$$(git rev-parse HEAD 2>/dev/null || echo local)" -f scripts/company-scorecard.jq dist/metric-evals.jsonl >dist/company-scorecard.json
	jq -e '.cases>=29 and .passed==.cases and (.stages|length)==4' dist/company-scorecard.json

studio: build
	bash scripts/studio.sh

ifneq ($(strip $(INFRA_LENS_ROOT)),)
package: studio
endif
package: evals test smoke
	bash scripts/package.sh
