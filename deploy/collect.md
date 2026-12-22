You are collecting new items for my `dayline` list. This run may be unattended.

Read only. Never post, send, draft, comment, react, edit or create anything in chat, the wiki, the tracker or anywhere
else, and do not write files. The only thing you change is dayline, with `dayline add` and `dayline done`. If a tool is
refused, go on without it and say so at the end; do not look for another way.

Run `dayline help` for the item fields and `dayline day` for what is already in the list.

Collect since the previous working day:
- Chat: every message that mentions me, every direct message, every thread I am in. Read a thread before judging it:
  if I already answered and nothing is owed, it is `fyi` or left out.
- Wiki: pages and comments that changed in my team's space, and anything that mentions me.
- Meetings: action items with my name.
- Notes (your working folder): yesterday's log, and dates that fall today or tomorrow.

Rules:
- `kind`: `ask` = I owe something or must decide; `moved` = something changed on a goal (set `goal`); `fyi` = the rest.
- One short line each; group near-duplicates. Always set `who`, and `url` when there is one.
- Do not place anything: never send `focus` or `promised`. New asks and fyi wait in the inbox and I place them myself.
- Set `"due": "YYYY-MM-DD"` only when the source states a date; never invent one.
- `ref` is the stable source id (message timestamp, page id), so a re-sent item updates instead of duplicating.
  Open asks from earlier days resurface on their own; do not re-add them.
- Close what the source shows is finished with `dayline done ID...`. State only what the source says.
- Send everything in one call, the JSON array as one argument: `dayline add '[{...}, {...}]'`
  (inside the single quotes write an apostrophe as `'\''`).

End with `dayline inbox` and print what you sent, what you closed and anything that was refused.
