# 凭据同步手册（网页端登录后）

CI 会按定时任务自动签到和旅行。只要不在网页端重新登录同一账号，就不用管。

网页端重新登录会签发新会话并吊销旧的 refresh token。登录后在本机执行一次同步即可，CI 会在下次运行时自动回退到新的 Secret，不需要清缓存。

## 登录后执行

在仓库目录运行：

```bash
cd /Users/liaoyongkun/dev/cicd/github/workbuddy-daily-sign
python3 tools/sync_auth.py
```

看到类似输出即成功：

```
检测到凭据更新：cn-3914
已写入 Secret WORKBUDDY_ACCOUNTS（5 个账号，未回显凭据）。
```

## 如果 sync_auth.py 没检测到变化

手动指定凭据文件导出：

```bash
python3 tools/extract_local.py --home ~ \
  --auth-file "$HOME/Library/Application Support/CodeBuddyExtension/Data/Public/auth/Tencent-Cloud.coding-copilot.info" \
  --label cn-3914
python3 tools/extract_local.py --from-store --set-secret --repo ArkURL/workbuddy-daily-sign
```

## 立即验证（可选）

触发一次 CI：

```bash
gh workflow run "每日签到" --ref main
gh run list --workflow "每日签到" --limit 1
```

或本地验证凭据：

```bash
~/bin/wbmodel --models deepseek-v4.1-flash --name cn-3914
```

显示 `可用` 或 `已限流…` 都说明认证正常。

## 出问题怎么看

- Actions 最新运行失败：看日志里的 `result`
- `AUTH_EXPIRED` / `AUTH_REJECTED`：重新登录客户端后执行 `sync_auth.py`
- `NETWORK`：等下一次定时重试
- 告警会自动开 Issue，恢复成功后自动关闭

## 注意

- 本机没有后台定时脚本，所有同步都是手动执行
- 如果不想每次登录后同步，可以改用专用账号给 CI（不在网页端登录它）
