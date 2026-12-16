<div align="center">

# WorkBuddy 自动签到

用 GitHub Actions 每天自动领 WorkBuddy 签到积分 —— 一次配置，之后不用管。

[![每日签到](https://github.com/ArkURL/workbuddy-daily-sign/actions/workflows/signin.yml/badge.svg)](https://github.com/ArkURL/workbuddy-daily-sign/actions/workflows/signin.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![Python 3.8+](https://img.shields.io/badge/python-3.8%2B-blue.svg)](https://www.python.org/)
[![Platform](https://img.shields.io/badge/GitHub%20Actions-ubuntu--latest-2088FF.svg)](https://github.com/ArkURL/workbuddy-daily-sign/actions)

[中文](README.md) · [English](README.en.md)

</div>

## 特性

- **多账号** —— 一次 workflow 给所有账号各签一次，互不影响，报表按账号分节
- **全云端** —— 不用开机、不用挂着桌面端、不装本地定时任务
- **凭据自动续期** —— `refreshToken` 每次轮换，最新的那套存在 Actions Cache
- **幂等** —— 先查状态再领，重复运行不会多领
- **Buddy 旅行** —— 国内账号自动领旅行礼物、按每日名额派出；每 4 小时轮询，礼物不会压到第二天
- **失败会喊你** —— 出错自动开 Issue，恢复后自动关闭
- **零依赖** —— 纯 Python 标准库，Runner 上什么都不用装
- **防休眠** —— 每月自动提交一次，避免定时任务被判定不活跃而停用

## 工作原理

```
本机（每个账号跑一次）            GitHub Actions（每天）
extract_local.py ──Secret──▶  Cache 优先，回落 Secret
  加密凭据借客户端运行时解密        │ 逐账号：临期刷新令牌
  明文凭据直接用                    │ 逐账号：查状态 → 未签才领
  写进 ~/.config/…/accounts.json     └ 各账号新凭据写回 Cache
```

WorkBuddy 把桌面端令牌存成 `$wbEncrypted` 信封（AES-256-GCM），解密要借客户端自带的 Electron
运行时，Runner 上没有它。所以凭据只在本机导一次；CodeBuddy CLI 的明文凭据则不需要客户端。
之后所有账号都靠各自的 `refreshToken` 在 CI 里续期。

## 快速开始

**1. 导出每个账号的凭据**（需要 Python 3、GitHub CLI；最后再加 `--set-secret`）

```bash
git clone https://github.com/ArkURL/workbuddy-daily-sign.git
cd workbuddy-daily-sign

# 账号 A：桌面端 HOME
python3 tools/extract_local.py --home ~ --label account-cn1

# 账号 B：另一个 HOME（明文凭据，不需要 Electron）
python3 tools/extract_local.py --home <other-home> --label account-cn2

# 两个账号都在本地账本里了，一次性推到 GitHub
python3 tools/extract_local.py --set-secret
```

同一 HOME 下有多个账号时，用 `--auth-file` 直接指到那份凭据文件即可。
每加一个账号就重跑一次 `--set-secret`（它推的是整个账本）。`python3 tools/extract_local.py --list` 可看都已收了哪些账号。

没装 gh 的话，把账本里各账号的 `state` 组成 `[{"name":..., "state":{...}}]` 数组，存成 Secret `WORKBUDDY_ACCOUNTS`。

**2. 跑一次**

仓库 → Actions → 每日签到 → Run workflow。日志里出现 `CLAIMED` 或 `ALREADY` 就算通了。

**3. 放着不管**

| 时间（北京时间） | 做什么 |
|---|---|
| 每天 00:05 | 签到 |
| 每 4 小时（错开 10 分） | Buddy 旅行轮询（独立 workflow） |
| 每月 1 号 | 仓库保活 |

## 命令

| 命令 | 说明 |
|---|---|
| `python3 wb_signin.py auto` | 所有账号签到（workflow 用的就是这个） |
| `python3 wb_signin.py status` | 所有账号只查状态 |
| `python3 wb_signin.py doctor` | 离线检查所有账号的凭据格式 |
| `python3 wb_signin.py travel` | 国内账号领旅行礼物 / 派出 Buddy（国际账号自动跳过） |
| `python3 tools/extract_local.py --home <dir> --label <name>` | 导出一个账号到本地账本 |
| `python3 tools/extract_local.py --set-secret` | 把账本全部账号推到 Secret |
| `python3 tools/extract_local.py --from-store --set-secret` | 不重新解密，只推送账本 |
| `python3 tools/extract_local.py --list` | 列出账本里的账号（不显示令牌） |

输出：每个账号一行 JSON（带 `name`），最后一行 `SUMMARY` 汇总；任一账号失败则退出码 1。

## 随时查积分余额（Go 单文件工具）

`wbbalance` 是一个独立的 Go 二进制，不依赖 Python，直接读本地账本 `~/.config/workbuddy-daily-sign/accounts.json`，
查询两个账号的**可用积分余额**（注意：签到状态里的 `total_credits` 是累计签到积分，不是余额）。
令牌临期会自动续期并把新令牌写回账本。

```bash
# 编译（无第三方依赖）
go build -ldflags="-s -w" -o wbbalance ./cmd/wbbalance

./wbbalance                          # 所有账号，表格
./wbbalance --name account-cn2       # 只看一个账号
./wbbalance --json                   # 机器可读
./wbbalance --verbose                # 展开每个积分包
```

默认读 `~/.config/workbuddy-daily-sign/accounts.json`（目录权限 700、文件 600），从任意目录启动都行；
也可 `--store <path>` 或设 `WORKBUDDY_ACCOUNTS_FILE` 覆盖。账本不存在时回落到环境变量
`WORKBUDDY_ACCOUNTS`（只读，不写回）。旧位置（仓库根目录的 `accounts.json`）仍兼容。

想随时敲一个词就查，把下面这行加进 `~/.zshrc`：

```zsh
wbbal() { ~/bin/wbbalance "$@"; }
```

查询走的是客户端同款接口 `POST /billing/meter/get-user-resource-summary`（无 `/v2`），
返回 `TotalCredits` 即可用余额。

## 凭据字段

`WORKBUDDY_ACCOUNTS` 是数组，每个账号一项；旧的 `WORKBUDDY_AUTH`（单账号）仍兼容，可作兜底：

```json
[{"name": "account-cn1", "state": { ... }}, {"name": "account-cn2", "state": { ... }}, {"name": "account-intl1", "state": { ... }}]
```

`state` 字段：

| 字段 | 说明 |
|---|---|
| `uid` | 账号 uid，对应请求头 `X-User-Id` |
| `accessToken` | 访问令牌，30 天有效 |
| `refreshToken` | 续期令牌，60 天有效，每次续期都会换新 |
| `accessExpiresAt` / `refreshExpiresAt` | 过期时间（epoch 秒） |
| `domain` | 请求头 `X-Domain`，`www.workbuddy.cn` 或 `www.codebuddy.cn` |
| `enterpriseId` | 企业号才需要，个人号没有 |
| `endpoint` | 接口地址，默认 `https://copilot.tencent.com` |

## 排错

| 现象 | 含义 / 处理 |
|---|---|
| `ALREADY` | 今天已签过，正常 |
| `CLAIMED` | 刚领到，正常 |
| `INACTIVE` | 当前没有签到活动，正常 |
| `NETWORK` | 网络或服务端抖动，下次定时运行自动重试 |
| `NO_AUTH` | Secret 缺失或不是合法 JSON，重新导出 |
| `AUTH_REJECTED` / `AUTH_EXPIRED` | 令牌被拒或已过期，重新导出并更新 Secret |
| `SUMMARY` 里 `needs_attention: true` | 至少一个账号失败，Issue 会点名具体账号 |

## 常见问题

- **多个 token 一定能多领吗？** 不一定。签到按账号 uid 计，如果两个凭据是同一个 uid（例如同一个账号在桌面端和 CLI 各登一次），只会领到一份；请用 `--list` / `doctor` 核对 uid。
- **某个账号失败会拖累其他账号吗？** 不会。每个账号独立执行；失败的账号写进 Issue 正文，成功的照常领取。
- **这些账号的 CLI 我也在用，会跟 CI 打架吗？** 会。同一套 refreshToken 被两边使用会触发服务端 reuse 检测，整条会话被吊销。
  建议给 CI 单独开两个 HOME（如 `~/.codebuddy-ci/workbuddy`、`~/.codebuddy-ci/second`），各登录一次后只给 CI 用；
  日常 CLI 继续用自己的 HOME，互不影响。
- **Cache 丢了怎么办？** 自动回落到 Secret 里对应账号的凭据；只有那份也过期时才需要你重新导出。
- **桌面端会被顶下线吗？** 不会。实测 CI 续期后，桌面端仍能正常续期并保持登录。真需要重新登录时，重新登录后通常也不需要动 Secret。
- **WorkBuddy 改版失效？** 签到会失败并开 Issue，不会静默跳过。
- **旅行和签到是两个 workflow 吗？** 是。签到流程负责刷新凭据并写 Cache；旅行流程每 4 小时只读那份 Cache、自己不续期（`WORKBUDDY_NO_REFRESH=1`），避免两边同时刷同一条令牌链。
- **旅行功能都做什么？** 查 state：已到达就领礼物，空闲且今日名额未用完就派出 Buddy；旅行中不重复派。国内账号才参与。
- **国际版（workbuddy.ai）怎么接？** 用 HOME=`~/.codebuddy-ci/intl` codebuddy 单独登录国际账号，再导出为第三个账号。
  接口路径、鉴权头、续期路径与国内版相同，只是 endpoint 为 `https://www.workbuddy.ai`，每天 25 分；令牌按 `.ai` 域名自动识别。
- **凭据安全吗？** 仓库里没有任何凭据。但 `extract_local.py` 的输出等于账号密码，别贴到 issue、聊天记录或任何公开地方。

## 目录结构

```
wb_signin.py                     CI 侧签到客户端（纯标准库，按账号循环）
tools/extract_local.py           本机多账号凭据导出 + 本地账本
~/.config/workbuddy-daily-sign/accounts.json   本地账本（含明文令牌，权限 600，勿提交）
.github/workflows/signin.yml     每日签到 + Cache 轮换 + 失败开 Issue
.github/workflows/keepalive.yml  每月保活，防止定时任务被停用
```

## 致谢与许可

签到接口、解密链路与失败处理思路来自 [88lin/workbuddy-auto-signin](https://github.com/88lin/workbuddy-auto-signin)（MIT）。
本项目只保留每日签到这一条链路，把凭据迁到 Secret + 自动续期，使其能在 CI 里跑。

[MIT](LICENSE) · 仅供个人自动化使用，请遵守服务条款。