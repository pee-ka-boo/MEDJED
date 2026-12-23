VERSION := $(shell cat VERSION)
COMMIT := $(shell git log -1 --format=%h -- . 2>/dev/null | head -n1)
ifeq ($(strip $(COMMIT)),)
COMMIT := unknown
endif
BUILT_AT := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w \
	-X medjed.dev/kernel/internal/buildinfo.Version=$(VERSION) \
	-X medjed.dev/kernel/internal/buildinfo.Commit=$(COMMIT) \
	-X medjed.dev/kernel/internal/buildinfo.BuiltAt=$(BUILT_AT)

PYTHON ?= python3
PREFIX ?= $(HOME)/.local
SHARE := $(PREFIX)/share/medjed

.PHONY: build test vet race py-test egress landing install clean check

# The ledger records buildinfo, so a release build must stamp VERSION: a record
# that names 0.0.0-dev cannot identify the kernel that ran the work.
build:
	cd kernel && CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o ../bin/medjed ./cmd/medjed

test:
	cd kernel && go test ./...

vet:
	cd kernel && go vet ./...

race:
	cd kernel && go test -race ./...

# Each Python package is its own source root: medjed_recon lives in recon/, so
# the package name and the directory name intentionally differ.
py-test:
	cd recon && $(PYTHON) -m unittest discover -s tests -t .
	cd intel && $(PYTHON) -m unittest discover -s tests -t .

# CAUSEWAY's build.rs stamps its source identity; the merged tree is not a Git
# checkout, so build-causeway.sh supplies the source revision recorded in
# egress/CAUSEWAY.md explicitly.
egress:
	bash scripts/build-causeway.sh

landing: build
	bash scripts/landing.sh

# install ships the reviewed causeway binary. Its data plane links host
# resolver symbols and supervises native adapter binaries, so it is built on
# supported hosts only (see docs/PLATFORM.md). The file target builds it only when the tree does not have one
# (a clean checkout); a present binary is never rebuilt, so a seat install
# stays fast and uses the reviewed bytes.
bin/causeway:
	bash scripts/build-causeway.sh

install: build bin/causeway
	@if [ -L "$(PREFIX)/bin/medjed" ]; then echo "Refusing to replace a linked launcher. Choose a separate PREFIX." >&2; exit 1; fi
	install -d $(PREFIX)/bin $(SHARE)/bin
	install -m 0755 bin/medjed $(SHARE)/bin/medjed-kernel
	install -m 0755 bin/causeway $(PREFIX)/bin/causeway
	@install -m 0755 bin/medjed $(PREFIX)/bin/medjed
	install -d $(SHARE)
	# Retired components and manifests must not survive an upgrade.
	rm -rf $(SHARE)/spend $(SHARE)/deepdive $(SHARE)/benchmark \
		$(SHARE)/rules $(SHARE)/instruments-reference
	rm -f $(SHARE)/instruments/dd-*.json $(SHARE)/instruments/spend-hydra.json \
		$(SHARE)/instruments/hashcat.json $(SHARE)/instruments/john.json \
		$(SHARE)/instruments/kerbrute.json $(SHARE)/instruments/masscan.json \
		$(SHARE)/instruments/rustscan.json $(SHARE)/instruments/subfinder.json \
		$(SHARE)/instruments/certipy.json $(SHARE)/instruments/chisel.json \
		$(SHARE)/instruments/evil-winrm.json $(SHARE)/instruments/feroxbuster.json \
		$(SHARE)/instruments/ffuf.json $(SHARE)/instruments/gobuster.json \
		$(SHARE)/instruments/ldapsearch.json $(SHARE)/instruments/naabu.json \
		$(SHARE)/instruments/nc.json $(SHARE)/instruments/nikto.json \
		$(SHARE)/instruments/nxc.json $(SHARE)/instruments/redis-cli.json \
		$(SHARE)/instruments/smbclient.json $(SHARE)/instruments/sqlmap.json \
		$(SHARE)/instruments/ssh.json $(SHARE)/instruments/whatweb.json \
		$(SHARE)/instruments/wpscan.json
	cp -R recon intel instruments corpus $(SHARE)
	find $(SHARE) -name __pycache__ -type d -prune -exec rm -rf {} +

check: test vet py-test
	@files=$$(gofmt -l kernel) || exit 1; \
	if [ -n "$$files" ]; then printf '%s\n' "$$files"; exit 1; fi

clean:
	rm -rf bin

.PHONY: hygiene osv osv-test
hygiene:
	$(PYTHON) scripts/test_public.py
	$(PYTHON) scripts/check-public.py

osv:
	node scripts/osv/scan.mjs

osv-test:
	node --test scripts/osv/scan.test.mjs
