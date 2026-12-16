build:
	go build -o dayline ./cmd/dayline

install:
	go install ./cmd/dayline

test:
	go vet ./... && go test ./...

.PHONY: build install test
