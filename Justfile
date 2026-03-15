version := `git describe --tags --always --dirty 2>/dev/null || echo "dev"`

build:
    go build -ldflags '-s -w -X main.version={{version}}' -o out/stressor ./cmd/
    codesign -s - out/stressor

install: build
    cp out/stressor /usr/local/bin/stressor

test:
    go test ./...

fmt:
    go fmt ./...
