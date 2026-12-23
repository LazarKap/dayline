<h1 align="center">dayline</h1>

<p align="center"><b>A daily focus list in your terminal.</b><br>
Your agent fills it. You tick, and you correct it in your own words.</p>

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
| 🟪 | **Inbox** | What your agent found since you last looked. It opens first when it is not empty: one key places each item. |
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

dayline does not connect to Slack or your wiki. The agent you already use does the reading (Claude Code,
Cursor, a cron script, anything that can run a command) and sends in what it found:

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

`dayline collect` starts Claude Code headless (`claude -p`) with your prompt, `~/.config/dayline/collect.md`. The
run can only read: `~/.config/dayline/collect.allow` names the one folder it may read files in and the tools it may
call, and everything else is refused (don't-ask permission mode, `--restricted`, no settings files loaded, no
write tools). Start from the examples in `deploy/`. On a terminal it prints each step as it happens, coloured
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
| `dayline collect [FILE]` | Run the collection prompt headless, read-only |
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

## Privacy

Everything is local. The only network call is the correction step, and only when you gave a key: it sends
the corrected item and the titles of your open items to OpenRouter and the model you chose. If your list
holds things that must not leave your machine, skip the key and let your own agent apply corrections.

## Not built yet

Built-in collectors for chat, wikis and meeting notes; promises and "waiting on"; an MCP server; an
evening shutdown. Today the agent does the collecting.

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
| `internal/ai` | The correction step on OpenRouter |
| `internal/config` | Config file and paths |
| `examples/` | Sample items |
| `deploy/` | The 07:00 run: launchd plist, example prompt and allow list |
| `docs/` | README screenshots |

Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea),
[Lip Gloss](https://github.com/charmbracelet/lipgloss) and
[modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite). MIT licensed.
