.PHONY: build check test smoke simulator package security

TAGS = netgo osusergo sqlite_omit_load_extension
VERSION := $(shell cat VERSION)

build:
	CGO_ENABLED=1 go build -mod=readonly -trimpath -buildvcs=false -buildmode=pie -tags '$(TAGS)' \
	  -ldflags="-X main.version=$(VERSION) -linkmode=external -extldflags=-Wl,-z,relro,-z,now,-z,noexecstack" -o wallcheck .

check:
	go mod verify
	test -z "$$(gofmt -l *.go)"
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

package: test smoke
	bash scripts/package.sh
