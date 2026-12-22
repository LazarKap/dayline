build:
	go build -o dayline ./cmd/dayline

install:
	go install ./cmd/dayline

test:
	go vet ./... && go test ./...

# macOS: run `dayline collect` every day at 07:00 (see deploy/). Output goes to ~/.local/state/dayline/collect.log.
PLIST = $(HOME)/Library/LaunchAgents/com.dayline.collect.plist
BIN = $(patsubst %/,%,$(dir $(shell command -v dayline)))

schedule-install:
	test -n "$(BIN)" && test -f $(HOME)/.config/dayline/collect.md && test -f $(HOME)/.config/dayline/collect.allow
	mkdir -p $(HOME)/.local/state/dayline $(dir $(PLIST))
	sed -e 's|__BIN__|$(BIN)|g' -e 's|__HOME__|$(HOME)|g' deploy/com.dayline.collect.plist > $(PLIST)
	-launchctl bootout gui/$$(id -u) $(PLIST) 2>/dev/null
	launchctl bootstrap gui/$$(id -u) $(PLIST)

schedule-remove:
	-launchctl bootout gui/$$(id -u) $(PLIST)
	rm -f $(PLIST)

.PHONY: build install test schedule-install schedule-remove
