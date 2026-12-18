# 更新日志

## [1.0.0] - 2026-12-18

首个正式版本。

### 新增

- 多账号每日签到：账号名单由 Secret `WORKBUDDY_ACCOUNTS` 管理，按账号独立执行、失败互不影响
- 凭据自动续期：令牌临期刷新并轮换写回 Actions Cache，失效时回落到 Secret
- 国内 / 国际版接入：支持桌面端加密凭据与 CLI 明文凭据，国际版自动识别 `https://www.workbuddy.ai`
- Buddy 旅行：国内账号每天领回前一天的旅行礼物并派出新一轮，独立 workflow 只读签到缓存
- 余额查询工具 `wbbalance`：Go 单文件二进制，按账号显示可用积分、总额度与积分包明细，默认显示 deepseek-v4.1-flash 的 429 重置状态
- 多模型重置查询工具 `wbmodel`：自动从客户端接口发现可用模型，支持 `--list-models`、`--limit`、`--json`
- 凭据导出工具 `tools/extract_local.py`：多账号本地账本、一键推送 Secret
- 失败自动开 Issue 并点名账号，恢复后自动关闭；每月保活提交

### 变更

- 旅行与签到拆为两个 workflow：签到独占令牌续期，旅行只读缓存，避免双流程争用同一令牌链
- 本地账本迁移至 `~/.config/workbuddy-daily-sign/accounts.json`（目录 700、文件 600）
- 文档改为通用示例账号名，移除个人信息

### 修复

- 缓存中的幽灵账号不再参与签到：账号名单以 Secret 为准
- 缓存损坏时不再中断运行，自动回落 Secret
- 令牌会话被吊销时给出可操作的重新登录提示
- 国际版续期路径修正为 `/v2/plugin/auth/token/refresh`
- 中文表格按显示宽度对齐
