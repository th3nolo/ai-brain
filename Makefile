.PHONY: build check test smoke simulator

build:
	go build -trimpath -buildvcs=false -o wallcheck .

check:
	go mod verify
	test -z "$$(gofmt -l *.go)"
	go vet ./...

test: check
	go test -race -count=1 -cover ./...

smoke: build
	bash scripts/smoke.sh

simulator:
	node --test test/walls.test.js
