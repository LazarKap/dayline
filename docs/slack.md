# Slack

dayline reads three things from Slack, each as one search: messages that mention you, direct messages sent to
you, and what you wrote yourself (so it can tell what you already answered). It never posts, reacts or marks
anything as read, and the token it holds cannot do those things.

There is no shared "dayline" Slack app to install yet. You create your own from a manifest, which takes about
two minutes and keeps the token between you and your workspace.

## From manifest to first collect

1. Open <https://api.slack.com/apps> and choose **Create New App**, then **From a manifest**.
2. Pick your workspace.
3. Paste the contents of [`slack-manifest.yaml`](slack-manifest.yaml) (YAML tab) and choose **Next**, then **Create**.
4. In the app's sidebar open **OAuth & Permissions** and choose **Install to _your workspace_**, then **Allow**.
   If the button says **Request to Install**, your workspace asks an admin first: see below.
5. On the same page copy the **User OAuth Token**. It starts with `xoxp-`.
6. Run `dayline connect slack` and paste the token. Nothing is shown while you paste. dayline checks the token
   with Slack and prints the workspace and your name.
7. Run `dayline collect`. You should see three Slack lines, then the items in your Inbox:

   ```
   ● Slack      2 mention(s)
   ● Slack      1 direct message(s)
   ● Slack      4 of your own message(s)
   ```

`dayline sources` shows what is connected. The token is stored in the macOS Keychain, or on other systems in
`~/.config/dayline/secrets.json`, readable only by you. It is never written to `config.json` and never printed.

## The scope

| Scope | Kind | What it allows | Why dayline needs it |
|---|---|---|---|
| `search:read` | user | Search messages and files in everything **you** can already see: public channels, your private channels, your direct messages | The three searches above |

That is the whole list. There is no bot user, no write scope, and no scope for channels you are not in. A search
is run as you, so it can never return more than Slack's own search box shows you.

dayline does not ask for the history scopes (`im:history`, `channels:history` and so on). Reading every direct
message conversation one by one is slow, and for an app shared between workspaces outside the Marketplace Slack
allows one such request a minute.
The cost of searching instead: Slack returns one match for a burst of messages sent close together, so dayline
may see the first line of a burst and not the rest. The link on the item opens the real conversation.

## What a workspace admin is asked to approve

If your workspace requires approval for apps, step 4 sends a request to the admins. They see:

- an app named **dayline**, created by you, not listed in the Slack Marketplace;
- one permission, on your behalf: **Search your workspace's content** (`search:read`);
- no bot, no slash commands, no events, no webhooks, no outside URL: the manifest names none.

Worth telling them: the app has no server. The token stays on your machine, and the searches go from your
machine straight to Slack. What dayline finds is sent to the model you configured (see Privacy in the README)
to be sorted into your list; if that is not acceptable for your workspace, do not connect Slack.

## Removing it

1. `dayline disconnect slack` deletes the token from your machine.
2. To revoke the token itself: <https://api.slack.com/apps>, open **dayline**, **Settings**, **Basic Information**,
   **Delete App**. Or keep the app and use **OAuth & Permissions**, **Revoke All OAuth Tokens**.
3. An admin can also remove it under **Manage apps** in the workspace settings.

## Sign-in with the browser (not switched on yet)

Slack lets a desktop app sign a person in without any server and without a client secret, using PKCE
([Using PKCE](https://docs.slack.dev/authentication/using-pkce)). dayline has this built: with a client id,
`dayline connect slack` opens the browser when you press enter instead of pasting a token. It is off because it needs
one Slack app that everyone shares, and that app has to be created by the maintainer:

- the manifest above, plus `oauth_config.redirect_urls: [http://localhost:38917/callback]` and
  `oauth_config.pkce_enabled: true`. Enabling PKCE marks the app as a public client and cannot be undone
  without Slack support;
- public distribution switched on under **Manage Distribution**, so other workspaces can install it;
- its client id in `SlackClientID` (`internal/source/slack.go`). A client id is not a secret.

Until then you can point dayline at an app of your own that has those two settings:
`DAYLINE_SLACK_CLIENT_ID=<client id> dayline connect slack`.
