.PHONY: build test vet release
build:
	go build -o firegate ./cmd/firegate
test:
	go test ./...
vet:
	go vet ./...
release:
	./scripts/build-release.sh $(VERSION)
