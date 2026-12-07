.PHONY: build test lint vuln test-kind soak check-upstream e2e e2e-mutating

build:
	go build -o nori .

test:
	go test -race -count=3 -shuffle=on ./...

lint:
	go tool -modfile=tools/golangci-lint/go.mod golangci-lint run ./...
	go tool -modfile=tools/golangci-lint/go.mod golangci-lint run --build-tags kind ./...
	go vet -tags 'kind soak' ./...
	shellcheck hack/*.sh hack/homebrew/*.sh
	@missing=$$(grep -L 'SPDX-License-Identifier: Apache-2.0' hack/*.sh hack/homebrew/*.sh); \
		if [ -n "$$missing" ]; then echo "missing license header: $$missing"; exit 1; fi
	@if git grep -lP '[\x{202A}-\x{202E}\x{2066}-\x{2069}]' -- ':!*testdata*'; then \
		echo 'hidden bidi control characters in the files above'; exit 1; fi
	go tool -modfile=tools/actionlint/go.mod actionlint

# govulncheck runs once per release OS, since a vulnerable package can sit
# behind a build constraint. go tool -n gives the host binary, so GOOS only
# changes what it analyzes.
vuln:
	govulncheck=$$(go tool -modfile=tools/govulncheck/go.mod -n govulncheck) && for goos in linux darwin windows; do \
		echo "govulncheck GOOS=$$goos"; \
		GOOS=$$goos $$govulncheck ./... && GOOS=$$goos $$govulncheck -tags kind,soak ./... || exit 1; \
	done
	go tool -modfile=tools/govulncheck/go.mod govulncheck -C tools/actionlint github.com/rhysd/actionlint/cmd/actionlint

test-kind:
	go test -tags kind -count=1 ./...

soak:
	go test -tags 'kind soak' -run TestSoakTokenRefresh -count=1 -timeout 20m -v ./internal/cluster/

check-upstream:
	hack/check-upstream.sh

e2e:
	hack/e2e.sh

e2e-mutating:
	hack/e2e-mutating.sh
