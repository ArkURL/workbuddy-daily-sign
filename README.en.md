<div align="center">

# WorkBuddy Daily Check-in

Automatically claim WorkBuddy / CodeBuddy daily credits with GitHub Actions. Multiple accounts, CN and international editions supported.

[中文](README.md) · [English](README.en.md)

</div>

## Features

- **Multiple accounts** — one Secret, independent results per account
- **Auto renewal** — tokens refresh when near expiry, rotated pairs written back to Actions Cache
- **Idempotent** — checks status before claiming; reruns never double-claim
- **Buddy travel** — domestic accounts claim the previous day's gift and depart once a day, in a separate workflow
- **Balance tool** — standalone Go binary `wbbalance`
- **Fails loudly** — opens an Issue on error, closes it when recovered

## Quick start

**1. Export credentials** (Python 3 + GitHub CLI)

```bash
git clone https://github.com/<owner>/workbuddy-daily-sign.git
cd workbuddy-daily-sign

python3 tools/extract_local.py --home ~ --label account-1
python3 tools/extract_local.py --home <home-b> --label account-2
python3 tools/extract_local.py --set-secret
```

Encrypted desktop tokens and plaintext CLI tokens are both supported. For several accounts in one HOME, use `--auth-file`.
`python3 tools/extract_local.py --list` shows stored accounts; `--set-secret` pushes the whole store.

**2. Verify**

Actions → Daily check-in → Run workflow. A `CLAIMED` or `ALREADY` line means it works.

**3. Schedule (UTC+8)**

| Time | Job |
|---|---|
| 00:05 / 08:00 | Check-in |
| 08:15 | Buddy travel |
| 1st monthly | Keep-alive |

## Commands

| Command | Purpose |
|---|---|
| `python3 wb_signin.py auto` | Check in every account |
| `python3 wb_signin.py status` | Query check-in status only |
| `python3 wb_signin.py doctor` | Offline credential check |
| `python3 wb_signin.py travel` | Claim travel gift / depart Buddy (domestic only) |
| `python3 tools/extract_local.py --home <dir> --label <name>` | Export one account |
| `python3 tools/extract_local.py --set-secret` | Push the whole store to the Secret |
| `python3 tools/extract_local.py --list` | List accounts (no tokens) |

One JSON line per account, followed by a `SUMMARY` line. Any failure sets exit code 1.

## Balance tool

```bash
go build -ldflags="-s -w" -o wbbalance ./cmd/wbbalance
./wbbalance                    # table
./wbbalance --json             # JSON
./wbbalance --name account-1   # one account
```

Reads `~/.config/workbuddy-daily-sign/accounts.json` (mode 600) by default; override with `--store` or
`WORKBUDDY_ACCOUNTS_FILE`. Note: `total_credits` in check-in status is cumulative check-in credits,
while `wbbalance` shows the available balance.

## Multi-model reset check

`wbmodel` is a standalone tool (Go + Bubble Tea): it shows a loading spinner first, then opens a TUI to pick one model, shows the query spinner and result table inside the same TUI — no CLI output afterwards, no bulk queries. Use ↑/↓ or j/k to move, press `/` to search (Esc leaves search), `f` toggles forced real requests, `p` pins/unpins models (persisted), Enter to confirm, q to quit; non-terminal environments fall back to a numbered prompt.

``@bash
go build -o wbmodel ./cmd/wbmodel
./wbmodel                              # pick one model interactively
./wbmodel --list-models                # list models only
./wbmodel --models deepseek-v4.1-flash # skip the prompt
./wbmodel --models deepseek-v4.1-flash --force # ignore logs, force a real request
``@

Domestic models only query domestic accounts and international models only query international accounts; `--realm cn|intl` forces a region (same-ID models default to domestic).

Balance query only reports credits; use `wbmodel` for model reset times. International accounts use official CLI identity headers; frequent checks may be disconnected by the server — retry later.

## Credentials

Secret `WORKBUDDY_ACCOUNTS` is an array; the legacy `WORKBUDDY_AUTH` remains as fallback:

```json
[{"name": "account-1", "state": { ... }}, {"name": "account-2", "state": { ... }}]
```

Key `state` fields: `uid`, `accessToken`, `refreshToken`, `accessExpiresAt`, `refreshExpiresAt`,
`domain`, `endpoint` (`https://www.workbuddy.ai` for international accounts).

After logging in on the web, see the [credential sync guide](docs/auth-sync.md).

## FAQ

- **Do multiple tokens earn more?** No. Claims are per uid — two tokens for one uid earn only once. Check with `--list` / `doctor`.
- **Will CI clash with my CLI?** Yes, if they share one refresh-token chain. Use a dedicated HOME for CI and never reuse it interactively.
- **Cache evicted?** It falls back to the Secret; only re-export if that token expired too.
- **Token rejected?** Re-export that account and run `--set-secret`. Travel only reads the Cache and never refreshes.

## Layout

```
wb_signin.py                    check-in / travel client
tools/extract_local.py          credential export and local store
tools/sync_auth.py              sync latest credentials to Secret after web login
cmd/wbbalance/main.go           balance query
cmd/wbmodel/main.go             multi-model reset check
.github/workflows/signin.yml    daily check-in
.github/workflows/travel.yml    Buddy travel
.github/workflows/keepalive.yml repo keep-alive
```

Store: `~/.config/workbuddy-daily-sign/accounts.json` — contains plaintext tokens, mode 600, never commit it.

## License

MIT. Endpoint and decryption flow based on [88lin/workbuddy-auto-signin](https://github.com/88lin/workbuddy-auto-signin).
For personal automation only; please follow the service terms.