<div align="center">

# WorkBuddy 自动签到

GitHub Actions 每天自动领取 WorkBuddy / CodeBuddy 签到积分，支持多账号、国内版与国际版。

[中文](README.md) · [English](README.en.md)

</div>

## 特性

- **多账号** —— 一个 Secret 管所有账号，逐个签到、失败互不影响
- **自动续期** —— 令牌临期刷新，轮换后写回 Actions Cache
- **幂等** —— 先查状态再领，重复运行不会多领
- **Buddy 旅行** —— 国内账号每天领回前一天礼物并派出，独立 workflow
- **余额查询** —— Go 单文件工具 `wbbalance`
- **失败提醒** —— 出错开 Issue，恢复后自动关闭

## 快速开始

**1. 导出凭据**（需要 Python 3 和 GitHub CLI）

```bash
git clone https://github.com/<owner>/workbuddy-daily-sign.git
cd workbuddy-daily-sign

python3 tools/extract_local.py --home ~ --label account-1
python3 tools/extract_local.py --home <home-b> --label account-2
python3 tools/extract_local.py --set-secret
```

桌面端加密凭据和 CLI 明文凭据都支持；同一 HOME 下多账号用 `--auth-file` 指定文件。
`python3 tools/extract_local.py --list` 查看账本，`--set-secret` 推送整个账本。

**2. 验证**

Actions → 每日签到 → Run workflow，日志出现 `CLAIMED` 或 `ALREADY` 即通。

**3. 定时（北京时间）**

| 时间 | 任务 |
|---|---|
| 00:05 / 08:00 | 签到 |
| 08:15 | Buddy 旅行 |
| 每月 1 号 | 仓库保活 |

## 命令

| 命令 | 用途 |
|---|---|
| `python3 wb_signin.py auto` | 所有账号签到 |
| `python3 wb_signin.py status` | 只查签到状态 |
| `python3 wb_signin.py doctor` | 离线校验凭据格式 |
| `python3 wb_signin.py travel` | 国内账号领旅行礼物 / 派出 Buddy |
| `python3 tools/extract_local.py --home <dir> --label <name>` | 导出一个账号 |
| `python3 tools/extract_local.py --set-secret` | 把账本全部账号推到 Secret |
| `python3 tools/extract_local.py --list` | 列出账本账号（不显示令牌） |

输出为每个账号一行 JSON，末尾 `SUMMARY` 汇总；任一账号失败则退出码 1。

## 余额查询

```bash
go build -ldflags="-s -w" -o wbbalance ./cmd/wbbalance
./wbbalance                    # 表格
./wbbalance --json             # JSON
./wbbalance --name account-1   # 只看一个账号
```

默认读 `~/.config/workbuddy-daily-sign/accounts.json`（权限 600），可用 `--store` 或
`WORKBUDDY_ACCOUNTS_FILE` 覆盖。签到状态里的 `total_credits` 是累计签到积分，
`wbbalance` 显示的是当前可用余额。

## 多模型重置查询

`wbmodel` 是独立工具（Go + Bubble Tea）：启动先显示加载动画，发现模型后用 TUI 列出让你选一个，然后在 TUI 内显示查询动画与结果表格，不会回到 CLI 输出，也不会批量查询。TUI 用 ↑/↓ 或 j/k 移动、按 `/` 进入搜索（Esc 退出搜索）、`f` 切换强制真实请求、`p` 置顶/取消置顶常用模型（持久化）、Enter 确认、q 退出；非终端环境回退为输入序号。

``@bash
go build -o wbmodel ./cmd/wbmodel
./wbmodel                              # 交互选一个模型，只查它
./wbmodel --list-models                # 只列模型
./wbmodel --models deepseek-v4.1-flash # 跳过交互
./wbmodel --models deepseek-v4.1-flash --force # 忽略日志，强制真实请求
``@

查询国内版模型时自动只查国内账号，查询国际版模型时只查国际账号；`--realm cn|intl` 可强制指定区域（同名模型默认走国内版）。

余额查询只查积分；模型重置时间请用 `wbmodel`。国际版使用官方 CLI 身份头，短时间频繁查询可能被服务端断连，稍后重试即可。

## 凭据

Secret `WORKBUDDY_ACCOUNTS` 是数组，旧的 `WORKBUDDY_AUTH` 兼容作兜底：

```json
[{"name": "account-1", "state": { ... }}, {"name": "account-2", "state": { ... }}]
```

`state` 关键字段：`uid`、`accessToken`、`refreshToken`、`accessExpiresAt`、
`refreshExpiresAt`、`domain`、`endpoint`（国际版为 `https://www.workbuddy.ai`）。

网页端重新登录后需要同步凭据，见 [凭据同步手册](docs/auth-sync.md)。

## 常见问题

- **多个 token 能多领吗？** 不能。签到按 uid 计，同账号不同客户端只领一份；用 `--list` / `doctor` 核对。
- **CI 和日常 CLI 会抢登录吗？** 会。给 CI 单独开 HOME 登录，不要复用日常会话。
- **Cache 丢了？** 自动回落到 Secret；只有 Secret 里的令牌也过期时才需重新导出。
- **令牌被拒？** 重新导出对应账号并 `--set-secret`。旅行 workflow 只读缓存、不自行续期。

## 目录结构

```
wb_signin.py                    签到 / 旅行客户端
tools/extract_local.py          凭据导出与本地账本
tools/sync_auth.py              网页登录后把最新凭据同步到 Secret
cmd/wbbalance/main.go           余额查询
cmd/wbmodel/main.go             多模型重置查询
.github/workflows/signin.yml    每日签到
.github/workflows/travel.yml    Buddy 旅行
.github/workflows/keepalive.yml 仓库保活
```

账本：`~/.config/workbuddy-daily-sign/accounts.json`，含明文令牌，权限 600，勿提交。

## 许可

MIT。签到接口与解密链路参考 [88lin/workbuddy-auto-signin](https://github.com/88lin/workbuddy-auto-signin)。
仅供个人自动化使用，请遵守服务条款。