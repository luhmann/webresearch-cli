BINARY := webresearch

.PHONY: build test clean release

build:
	go build -o $(BINARY) ./cmd/webresearch

test:
	go test ./...

clean:
	rm -rf dist $(BINARY)

release:
	mkdir -p dist
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -o dist/$(BINARY)-darwin-arm64 ./cmd/webresearch
	GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 go build -o dist/$(BINARY)-darwin-amd64 ./cmd/webresearch
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o dist/$(BINARY)-linux-amd64 ./cmd/webresearch
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o dist/$(BINARY)-windows-amd64.exe ./cmd/webresearch
