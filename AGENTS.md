# AGENTS.md

dayline is a daily focus list in the terminal: one Go binary, local first. `README.md` is the user manual and the source of truth for behaviour; read it before changing anything a user can see.

**This repo is public.** No secrets, no real names, no company data in code, tests, examples, docs or screenshots.

## Build and test

```sh
make build     # ./dayline
make test      # go vet ./... && go test ./...
make install   # into $(go env GOPATH)/bin
```

`make test` must pass before any commit. Tests are stdlib `testing` only; they use `httptest` servers, a temp `XDG_CONFIG_HOME` and `DAYLINE_SECRETS=file`, never the real network or Keychain.

## Layout

| Path | What |
|---|---|
| `cmd/dayline` | entry point |
| `internal/cli` | commands: `setup`, `collect`, `connect`/`disconnect`, `sources`, `add`, `day`, `inbox`, `triage`, `export`, `done`/`drop`/`reopen`/`focus`/`unfocus`, `correct`, `corrections`, `apply`, `synced` |
| `internal/tui` | the list, Inbox, modals and first-run wizard (bubbletea) |
| `internal/store` | the database: items, sections, focus, corrections |
| `internal/source` | GitHub, Atlassian, Slack, Granola readers, OAuth, secrets |
| `internal/ai` | OpenRouter call and the classify step |
| `internal/config` | config file and folders |
| `deploy/` | launchd plist and the `collect` prompt and allow list for the 07:00 run |
| `docs/`, `examples/` | screenshots, Slack how-to, `demo.json` |

## Rules

- Tokens go to the macOS Keychain (or `secrets.json` with `DAYLINE_SECRETS=file`). Never write one to `config.json`, a log, an error message or the screen.
- Every item keeps its `source` and `ref`; sending it again updates and never duplicates, and a closed item stays closed. Do not break that.
- Today holds five. Only the focus expires overnight; open items never disappear.
- Do not run against the real data in `~/.local/share/dayline` or the real config in `~/.config/dayline` when testing. Use a temp folder and `examples/demo.json`.
- `dayline collect` and anything that calls the model costs money and reads real accounts. Do not run it unasked.
- A key or command change updates the hints in the footer, the Keys table in `README.md`, and the screenshot if the screen changed. Screenshots come from a real terminal, with demo data.
- No new dependency for what a few lines of stdlib can do. No C compiler requirement.
- Minimal comments: one terse line where the reason is not obvious.

## Git

- Work on a branch; `main` is what `go install ...@latest` gives users.
- `prefix: short description`, prefixes `add` `fix` `update` `remove` `refactor` `chore`. No body unless the reason is not obvious.
- No AI attribution lines in commits or pull requests. Never force-push.
