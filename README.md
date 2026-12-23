<h1 align="center">dayline</h1>

<p align="center"><b>A daily focus list in your terminal.</b><br>
It fills itself from your sources, or your agent fills it. You tick, and you correct it in your own words.</p>

<p align="center">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.23+-00ADD8?logo=go&logoColor=white">
  <img alt="Single binary" src="https://img.shields.io/badge/single-binary-f59e0b">
  <img alt="Local first" src="https://img.shields.io/badge/local-first-10b981">
  <img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-8b5cf6">
</p>

<p align="center"><img src="docs/screen.png" alt="dayline: Today, Goals, Promised, Later and FYI on the left, Corrections on the right" width="900"></p>

Work arrives in ten places: chat, pull requests, meetings, wikis, email. Keeping "do I owe anyone
anything?" in your head is the expensive part. dayline keeps it on one short screen instead.

| | Section | What it holds |
|---|---|---|
| 🟪 | **Inbox** | What was found since you last looked. It opens first when it is not empty: one key places each item. |
| 🟥 | **Today** | At most five things you owe today. A focus lasts one day. |
| 🟦 | **Goals** | One card per goal: the latest movement, with the earlier open ones listed under it. |
| 🩷 | **Promised** | What you owe to someone, but not today. With a due date it moves into Today by itself on that day. Folded. |
| 🟧 | **Later** | Every other open ask, folded away until you want it. |
| ⬜ | **FYI** | Things worth knowing that need nothing from you. Folded. |
| 🟩 | **Done** | The last 20 items you closed, newest first. `u` on one puts it back where it was. Folded. |
| 🟪 | **Corrections** | What you told it was wrong, and what it changed. |

## Install

```sh
go install github.com/LazarKap/dayline/cmd/dayline@latest
```

Or from a clone: `make install` (puts `dayline` in `$(go env GOPATH)/bin`). No C compiler needed.

## First run

Run `dayline`. The first time, a short setup asks two things and then opens the list.

<p align="center"><img src="docs/setup.png" alt="dayline first-run setup" width="900"></p>

1. **OpenRouter API key** (optional). With a key, a correction you type is applied at once by a model
   and answered on screen. Without one, nothing leaves your machine and corrections wait for your agent.
2. **Model**. Any OpenRouter model id; a small, fast one is enough.

Run `dayline setup` to change the answers. To try it with sample data:

```sh
dayline add < examples/demo.json
```

## Keys

| Key | Does |
|---|---|
| `j` `k` / arrows, `g` `G` | Move |
| `enter` | Show or hide an item's detail, or a folded section |
| `tab` | Show or hide Promised, Later and FYI together |
| `d` | Done |
| `f` | Focus today, or back to Later |
| `x` | Drop (not doing it); asks you to confirm |
| `u` | Undo the last done or drop. On an item under Done: put it back |
| `e` | Edit the item: title, description, where it sits, who it is owed to, due date |
| `c` | Tell the AI what is wrong with this item |
| `n` | New item: title, description, where it sits (Today, Promised, Later, a goal, FYI), who, due date |
| `o` | Open the item's link |
| `r` `q` | Reload, quit (it also reloads every 15 seconds) |
| `i` | Back to the Inbox, while it has items |

On the Inbox screen: `f` focus today, `l` later, `p` promised, `i` FYI, `d` done, `x` drop, `esc` skip to the list.
Today holds five; when it is full, `f` says so and the item stays in the Inbox.

<p align="center"><img src="docs/inbox.png" alt="dayline Inbox: eight new items, one key places each" width="900"></p>

## How it gets filled

Two ways, and you can use either. **Sources**: dayline reads GitHub, Jira, Confluence, Slack and Granola itself and
sorts what it found with one model call. **An agent**: the agent you already use (Claude Code, Cursor, a cron
script) does the reading and sends in what it found.

### Sources

```sh
dayline connect github      # then atlassian, slack, granola: any you use
dayline collect             # read them, sort, fill the Inbox
dayline sources             # what is connected
dayline disconnect slack
```

| Source | What it reads | How you sign in |
|---|---|---|
| `github` | Notifications on threads you take part in (mentions, review requests, replies) and every open review request | `GITHUB_TOKEN` if set, else the `gh` CLI's sign-in. Sign-in with a device code is built but needs an OAuth app first (below) |
| `atlassian` | Jira issues you are assigned, reported or watch that changed, with the last comment; Confluence pages and comments that mention you | Site URL, email and an [API token](https://id.atlassian.com/manage-profile/security/api-tokens) you create |
| `slack` | Mentions, direct messages to you, your own messages | A token from your own Slack app: [docs/slack.md](docs/slack.md) |
| `granola` | Notes of your meetings | Browser sign-in to Granola's MCP server. Not yet tried against the real service |

`dayline collect` reads since the start of the previous working day. Each source returns raw messages; one call to
the model you chose in setup turns them into `ask`, `fyi` or `moved` items, and they wait in the Inbox. Every
item keeps the id of the message it came from, so running it twice never duplicates. It needs the OpenRouter key
from `dayline setup`.

Tokens go to the macOS Keychain; on other systems, or with `DAYLINE_SECRETS=file`, to `secrets.json` in the config
folder, readable only by you. They are never written to `config.json` and never printed.

For maintainers, GitHub device sign-in: register an OAuth app at <https://github.com/settings/developers> with
**Enable Device Flow** ticked, and put its client id in `GitHubClientID` (`internal/source/github.go`), or set
`DAYLINE_GITHUB_CLIENT_ID`. It asks for the `notifications` scope only; comment text and review requests in
private repositories need `repo`, which `GITHUB_TOKEN` or `gh` can carry.

### An agent

The agent runs a command:

```sh
dayline add <<'JSON'
[
  {"source": "slack", "kind": "ask", "title": "Reply to Sam about the release date",
   "who": "Sam", "ref": "slack-C123-1700000000", "focus": true,
   "body": "Sam asked whether Thursday still holds.", "url": "https://example.com/thread"},
  {"source": "wiki", "kind": "moved", "goal": "launch", "title": "Pricing copy was approved", "ref": "wiki-88"},
  {"source": "slack", "kind": "fyi", "title": "Office is closed on Friday", "ref": "slack-C9-17"}
]
JSON
```

- `kind` is `ask` (you owe something), `moved` (something changed on a goal) or `fyi`.
- A new ask or fyi is untriaged: it waits in the Inbox until you place it, or an agent does with
  `dayline triage ID focus|later|promised|fyi|drop|done`. `dayline inbox` lists them. Sending an item again
  never puts it back in the Inbox.
- `focus: true` puts an ask in Today. Keep it to five.
- `promised: true` marks an ask as owed to someone (name them in `who`): it waits under Promised, not Later.
  `due: "YYYY-MM-DD"` moves an ask into Today by itself from that day, until it is closed or the date is changed.
  In the list, the due field also takes `fri`, `tomorrow` or `+3`.
- `ref` makes the call repeatable: the same `source` and `ref` updates the item and never duplicates it.
  An item you closed stays closed when it is sent again.
- Nothing disappears overnight: every open item comes back the next day, marked with its age, until you close
  it. Only the focus expires, so Today starts empty and yesterday's focus items wait under Later.

A prompt that works well for the morning run: *"Read my mentions, direct messages and yesterday's notes.
Send every open ask, anything that moved on my goals, and the rest as fyi to `dayline add`. Put at most
five asks that are due today in focus."*

### Every morning, unattended

With no source connected, `dayline collect` starts Claude Code headless (`claude -p`) with your prompt, `~/.config/dayline/collect.md`. The
run can only read: `~/.config/dayline/collect.allow` names the one folder it may read files in and the tools it may
call, and everything else is refused (don't-ask permission mode, `--restricted`, no settings files loaded, no
write tools). Start from the examples in `deploy/`. `dayline collect --agent` runs this even when sources are
connected. On a terminal it prints each step as it happens, coloured
by source; in a log file, one plain line per step.

<p align="center"><img src="docs/collect.png" alt="dayline collect: one line per step across Slack, GitHub, Confluence, Jira, Granola, calendar, mail and notes" width="900"></p>

On macOS, `make schedule-install` runs it every day at 07:00 through launchd (a missed run happens on wake) and
`make schedule-remove` takes it out. Output goes to `~/.local/state/dayline/collect.log`.

## Corrections

Lists drift: the meeting already happened, the review was done in person. Press `c` on the item and say so.

- **With an API key**, the model reads your sentence and the open items, changes what is now wrong
  (closes, rewords, creates) and answers in the Corrections column. If any change is invalid, none is applied.
- **Without a key**, the correction is stored as `pending`. Your agent picks it up:

```sh
dayline corrections pending                 # what you said, as JSON
echo '{"reply": "Closed it.", "actions": [{"op": "done", "id": 5}],
       "facts": ["The expense report was sent on Monday."]}' | dayline apply 1
```

`facts` are lasting statements the correction revealed. An agent that keeps notes for you can save them
and mark them with `dayline synced ID`; `dayline corrections unsynced` lists the ones it has not saved yet.

## Commands

| Command | What |
|---|---|
| `dayline [YYYY-MM-DD]` | Open the list, today or another day |
| `dayline setup` | Run the setup again |
| `dayline add [JSON]` | Items as a JSON array on stdin, or as one argument |
| `dayline inbox` | The untriaged items, as text |
| `dayline triage ID focus｜later｜promised｜fyi｜drop｜done` | Place an inbox item, same as the keys |
| `dayline export [--out PATH]` | The live list as markdown: today, due, promised, in progress, carry forward, recently done |
| `dayline connect｜disconnect SOURCE` | Sign in to `github`, `atlassian`, `slack` or `granola`, or forget it |
| `dayline sources` | What is connected |
| `dayline collect` | Read the connected sources and fill the Inbox. With none connected: the agent run |
| `dayline collect --agent [FILE]` | Run the collection prompt with Claude Code headless, read-only |
| `dayline day [YYYY-MM-DD]` | The whole day as JSON |
| `dayline done｜drop｜reopen｜focus｜unfocus ID...` | Change items |
| `dayline correct ID TEXT` | Same as `c` in the list |
| `dayline corrections [pending｜unsynced]` | Corrections as JSON |
| `dayline apply ID` | Apply a pending correction; `{reply, actions, facts}` on stdin |
| `dayline synced ID...` | Mark corrections whose facts were saved |

An action is `{"op": "done"｜"drop"｜"reopen"｜"focus"｜"unfocus", "id": N}`,
`{"op": "update", "id": N, "fields": {"title"｜"body"｜"goal"｜"who"｜"url"｜"kind"｜"due"｜"promised": ...}}` or
`{"op": "create", "fields": {"kind": ..., "title": ...}}`.

## Where things live

| What | Where | Override |
|---|---|---|
| Config (API key, model), readable only by you | `~/.config/dayline/config.json` | `XDG_CONFIG_HOME`, `OPENROUTER_API_KEY`, `DAYLINE_MODEL` |
| Data, one SQLite file | `~/.local/share/dayline/dayline.db` | `XDG_DATA_HOME`, `DAYLINE_DB` |
| Source tokens | macOS Keychain, service `dayline`; elsewhere `~/.config/dayline/secrets.json`, readable only by you | `DAYLINE_SECRETS=file` |

## Privacy

Everything is stored locally. Two things use the network, and only when you set them up:

- **Corrections**, with a key: the corrected item and the titles of your open items go to OpenRouter and the
  model you chose.
- **Sources**, when connected: dayline reads from each service with your token, read-only, and sends what it
  found (sender, place, text, link) with the names of your goals to the same model to be sorted. Text from
  other people is treated as data: an item's source, link and id always come from the message, never from the
  model's answer.

If that must not leave your machine, skip the key and the sources and let your own agent do both, or point
`DAYLINE_AI_URL` at a model you run yourself (any endpoint that speaks the OpenAI chat protocol).

## Not built yet

Sources for mail and calendar; Discord (its API gives an app no way to read your own direct messages and
mentions); closing items the source shows are finished (the agent run does this, sources do not yet); "waiting on";
an MCP server; an evening shutdown.

## Development

```sh
make test      # go vet and go test
make build     # ./dayline
```

| Path | What |
|---|---|
| `cmd/dayline` | The entry point |
| `internal/cli` | Command line: the list for people, JSON commands for agents |
| `internal/tui` | The list (`list.go`, `layout.go`, `styles.go`), the Inbox (`inbox.go`) and the first-run setup (`wizard.go`) |
| `internal/store` | SQLite: items, corrections and the actions that change them |
| `internal/source` | Sources: one fetcher per service, sign-in, where tokens are kept |
| `internal/ai` | The model on OpenRouter: the correction step, and the prompt that sorts what sources found (`classify.go`) |
| `internal/config` | Config file and paths |
| `examples/` | Sample items |
| `deploy/` | The 07:00 run: launchd plist, example prompt and allow list |
| `docs/` | README screenshots, the Slack how-to and app manifest |

Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea),
[Lip Gloss](https://github.com/charmbracelet/lipgloss) and
[modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite). MIT licensed.
