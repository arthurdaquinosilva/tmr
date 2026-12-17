BINARY  := tmr
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
PREFIX  ?= /usr/local
MANDIR  ?= $(PREFIX)/share/man/man1

.PHONY: build run check test lint frames screenshots fuzz man dist formula install

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/tmr

run: build ## the app with made-up tasks: your own are not touched
	./bin/$(BINARY) ui --demo

check: ## gofmt + vet + tests
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)
	go vet ./...
	go test ./...

test:
	go test ./...

lint: ## staticcheck, govulncheck and the man page
	go run honnef.co/go/tools/cmd/staticcheck@latest ./...
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...
	mandoc -T lint -W warning docs/tmr.1

dist: ## release binaries: static Linux and macOS, amd64 and arm64
	mkdir -p dist
	@for os in linux darwin; do for arch in amd64 arm64; do \
		echo "dist/$(BINARY)-$$os-$$arch"; \
		GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY)-$$os-$$arch ./cmd/tmr || exit 1; \
	done; done
	cd dist && shasum -a 256 $(BINARY)-* > SHA256SUMS
	@ls -lh dist

formula: ## the Homebrew formula for VERSION, from dist/SHA256SUMS (run make dist from the tag first)
	@v=$$(echo $(VERSION) | sed 's/^v//'); case "$$v" in *-*|*dirty*) echo "make formula wants a tagged VERSION, not $$v" >&2; exit 1;; esac; \
	sum() { awk -v f=$(BINARY)-$$1 '$$2 == f { print $$1 }' dist/SHA256SUMS; }; \
	for p in darwin-arm64 darwin-amd64 linux-arm64 linux-amd64; do [ -n "$$(sum $$p)" ] || { echo "dist/SHA256SUMS lacks $$p" >&2; exit 1; }; done; \
	sed -e "s/@VERSION@/$$v/g" -e "s/@darwin-arm64@/$$(sum darwin-arm64)/" -e "s/@darwin-amd64@/$$(sum darwin-amd64)/" \
		-e "s/@linux-arm64@/$$(sum linux-arm64)/" -e "s/@linux-amd64@/$$(sum linux-amd64)/" \
		-e "s/@man@/$$(shasum -a 256 docs/tmr.1 | cut -d' ' -f1)/" packaging/tmr.rb.in

# install never builds as root: under sudo, go may not be on the PATH
# (Homebrew puts it in /opt/homebrew/bin), and a build as root would leave
# root-owned files in your module cache. Build with make first, as yourself.
install: ## install the binary and man page under $(PREFIX): make, then sudo make install
	@if [ "$$(id -u)" != 0 ]; then $(MAKE) --no-print-directory build; \
	elif [ ! -x bin/$(BINARY) ]; then \
		echo "bin/$(BINARY) is not built: run make first, as yourself (not with sudo), then sudo make install"; exit 1; \
	elif [ -n "$$(find cmd internal go.mod go.sum -newer bin/$(BINARY) 2>/dev/null | head -n 1)" ]; then \
		echo "bin/$(BINARY) is older than the source: run make first, as yourself (not with sudo), then sudo make install"; exit 1; \
	fi
	install -d $(PREFIX)/bin $(MANDIR)
	install -m 0755 bin/$(BINARY) $(PREFIX)/bin/$(BINARY)
	install -m 0644 docs/tmr.1 $(MANDIR)/tmr.1

frames: ## print every view at three sizes (ONLY=report for one)
	TUIKIT_DUMP=1 go test ./internal/ui -run TestDumpFrames -count=1 -v

screenshots: ## write docs/*.svg from the demo data
	@mkdir -p docs
	TMR_SCREENSHOTS=$(CURDIR)/docs go test ./internal/ui -run TestScreenshots -count=1 -v | grep wrote

man: ## rewrite docs/tmr.1 from the command table
	TMR_MAN=1 go test ./internal/cli -run TestManPage -count=1

FUZZTIME ?= 30s

fuzz: ## run every fuzz target for FUZZTIME each (default 30s)
	@for pkg in ./internal/when ./internal/store; do \
		for t in $$(go test -list '^Fuzz' $$pkg | grep '^Fuzz'); do \
			echo "== $$pkg $$t"; go test $$pkg -run '^$$' -fuzz "^$$t\$$" -fuzztime $(FUZZTIME) || exit 1; \
		done; \
	done
