# SPDX-License-Identifier: GPL-3.0-or-later
BINARY  := aliastash
PREFIX  ?= $(HOME)/.local
MANDIR  ?= $(PREFIX)/share/man
VERSION ?= $(shell git describe --tags --always --dirty --exclude latest 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build install test clean man

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) .

install: build
	install -Dm755 $(BINARY) $(PREFIX)/bin/$(BINARY)
	ln -sfn $(BINARY) $(PREFIX)/bin/als
	install -Dm644 aliastash.1 $(MANDIR)/man1/aliastash.1
	echo '.so man1/aliastash.1' > $(MANDIR)/man1/als.1

test:
	go vet ./...
	go test ./...

man:
	man -l aliastash.1

clean:
	rm -f $(BINARY)
