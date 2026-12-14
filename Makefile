.PHONY: all build cli server interceptor clean test install dev doctor scan \
       build-all frontend-build wails-build wails-dev docker release e2e

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "2.1.0")
LDFLAGS := -s -w -X github.com/JahidGittu/Git-Multiverse/internal/cmd.Version=$(VERSION) -X main.version=$(VERSION) -X main.appVersion=$(VERSION)

# ─── Core Builds ───────────────────────────────────────────────

all: build

build: cli server interceptor

cli:
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o bin/gitm ./cmd/gitm

server:
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o bin/gitmultiverse-server ./cmd/backend

interceptor:
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o bin/git-interceptor ./cmd/git-interceptor

install:
	go install -ldflags="$(LDFLAGS)" ./cmd/gitm

test:
	go test -v -count=1 ./...

clean:
	rm -rf bin/ dist/ frontend/dist/ cmd/GitMultiverse/bin/

# ─── Cross-Platform CLI Builds ─────────────────────────────────

build-all:
	bash scripts/build-all.sh $(VERSION)

build-linux-amd64:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="$(LDFLAGS)" -o bin/gitm-linux-amd64 ./cmd/gitm

build-linux-arm64:
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="$(LDFLAGS)" -o bin/gitm-linux-arm64 ./cmd/gitm

build-darwin-amd64:
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -ldflags="$(LDFLAGS)" -o bin/gitm-darwin-amd64 ./cmd/gitm

build-darwin-arm64:
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -ldflags="$(LDFLAGS)" -o bin/gitm-darwin-arm64 ./cmd/gitm

build-windows-amd64:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="$(LDFLAGS)" -o bin/gitm-windows-amd64.exe ./cmd/gitm

# ─── Windows GUI (Wails) ──────────────────────────────────────

frontend-build:
	cd frontend && npm install && npm run build

wails-build: frontend-build build
	mkdir -p cmd/GitMultiverse/bin/
	cp bin/gitm cmd/GitMultiverse/bin/gitm.exe
	cp bin/gitmultiverse-server cmd/GitMultiverse/bin/gitmultiverse-server.exe
	cp bin/git-interceptor cmd/GitMultiverse/bin/git-interceptor.exe
	GOOS=windows GOARCH=amd64 go build -tags desktop,production -ldflags="$(LDFLAGS) -H=windowsgui" -o bin/GitMultiverse.exe ./cmd/GitMultiverse

wails-dev:
	wails dev

gen-assets:
	cd scripts && go run gen_icon.go

# ─── Docker ────────────────────────────────────────────────────

docker:
	docker build -t ghcr.io/jahidgittu/gitm:$(VERSION) -t ghcr.io/jahidgittu/gitm:latest -f Dockerfile.build .

docker-run:
	docker run --rm -it -v ~/.ssh:/root/.ssh:ro -v ~/.gitconfig:/root/.gitconfig:ro ghcr.io/jahidgittu/gitm:latest

# ─── Release (requires goreleaser) ────────────────────────────

release:
	goreleaser release --clean

release-snapshot:
	goreleaser release --snapshot --clean

# ─── Testing ──────────────────────────────────────────────────

e2e:
	bash scripts/test-e2e.sh

# ─── Dev Tools ─────────────────────────────────────────────────

doctor:
	go run ./cmd/gitm doctor

scan:
	go run ./cmd/gitm scan

dev:
	air
