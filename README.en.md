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
./wbbalance --model deepseek-v4.1-flash   # check 429 reset time for a model
```

Model check sends a 1-token request per account: it shows `Available` unless a 429 occurs, in which case the
`resetTime` from the error is parsed and remembered in `~/.config/workbuddy-daily-sign/model-reset.json`.
International accounts are skipped because their channel verification rejects the request.

Reads `~/.config/workbuddy-daily-sign/accounts.json` (mode 600) by default; override with `--store` or
`WORKBUDDY_ACCOUNTS_FILE`. Note: `total_credits` in check-in status is cumulative check-in credits,
while `wbbalance` shows the available balance.

## Multi-model reset check

`wbmodel` is a standalone tool that checks 429 reset times for several models at once:

``@bash
go build -o wbmodel ./cmd/wbmodel
./wbmodel --models deepseek-v4.1-flash,glm-5.4
./wbmodel --models deepseek-v4.1-flash --json
``@

`wbbalance` keeps the deepseek-v4.1-flash reset column by default; pass `--model ""` to disable it.
Both tools share the `~/.config/workbuddy-daily-sign/model-reset.json` cache.

## Credentials

Secret `WORKBUDDY_ACCOUNTS` is an array; the legacy `WORKBUDDY_AUTH` remains as fallback:

```json
[{"name": "account-1", "state": { ... }}, {"name": "account-2", "state": { ... }}]
```

Key `state` fields: `uid`, `accessToken`, `refreshToken`, `accessExpiresAt`, `refreshExpiresAt`,
`domain`, `endpoint` (`https://www.workbuddy.ai` for international accounts).

## FAQ

- **Do multiple tokens earn more?** No. Claims are per uid — two tokens for one uid earn only once. Check with `--list` / `doctor`.
- **Will CI clash with my CLI?** Yes, if they share one refresh-token chain. Use a dedicated HOME for CI and never reuse it interactively.
- **Cache evicted?** It falls back to the Secret; only re-export if that token expired too.
- **Token rejected?** Re-export that account and run `--set-secret`. Travel only reads the Cache and never refreshes.

## Layout

```
wb_signin.py                    check-in / travel client
tools/extract_local.py          credential export and local store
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