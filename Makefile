.PHONY: build test lint vuln test-kind soak check-upstream e2e e2e-mutating

build:
	go build -o nori .

test:
	go test -race -count=3 -shuffle=on ./...

lint:
	go tool golangci-lint run ./...
	go tool golangci-lint run --build-tags kind ./...
	go vet -tags 'kind soak' ./...
	shellcheck hack/*.sh
	go tool -modfile=tools/actionlint/go.mod actionlint

vuln:
	go tool govulncheck ./...

test-kind:
	go test -tags kind -count=1 ./...

soak:
	go test -tags 'kind soak' -run TestSoakTokenRefresh -count=1 -timeout 20m -v ./cluster/

check-upstream:
	hack/check-upstream.sh

e2e:
	hack/e2e.sh

e2e-mutating:
	hack/e2e-mutating.sh
