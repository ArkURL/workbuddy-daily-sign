#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""把本机最新登录凭据同步到 GitHub Secret，供 CI 回退使用。

网页端重新登录会吊销旧 refresh token；本机客户端凭据文件会更新。
本脚本扫描本机凭据文件，按 uid 合并进本地账本，变化时推送 WORKBUDDY_ACCOUNTS。
CI 端已有「缓存认证失败回退 Secret」逻辑，所以只需要更新 Secret，无需清缓存。

用法：
    python3 tools/sync_auth.py            # 检查并同步
    python3 tools/sync_auth.py --dry-run  # 只看是否有变化，不写入
"""

import argparse
import json
import os
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import extract_local as ex

DEFAULT_REPO = "ArkURL/workbuddy-daily-sign"
DEFAULT_SECRET = "WORKBUDDY_ACCOUNTS"
TOKEN_FIELDS = ("accessToken", "refreshToken", "accessExpiresAt", "refreshExpiresAt")
CI_AUTH_CONFIG = os.path.join(os.path.expanduser("~"), ".config",
                              "workbuddy-daily-sign", "ci-auth-home.json")


def ci_auth_config_path():
    return os.path.join(os.path.expanduser("~"), ".config",
                        "workbuddy-daily-sign", "ci-auth-home.json")


def load_ci_auth_homes():
    try:
        with open(ci_auth_config_path(), "r", encoding="utf-8") as handle:
            data = json.load(handle)
        return data if isinstance(data, dict) else {}
    except (OSError, ValueError):
        return {}


def candidate_auth_files(home):
    relpaths = list(ex.AUTH_FILE_RELPATHS.get(sys.platform, []))
    relpaths.append(os.path.join(".workbuddy", "auth", "workbuddy-desktop.info"))
    return [os.path.join(home, relpath) for relpath in relpaths]


def merge_states(entries, states):
    by_uid = {}
    for entry in entries:
        uid = (entry.get("state") or {}).get("uid")
        if uid:
            by_uid[uid] = entry
    changed = []
    for state in states:
        uid = state.get("uid")
        entry = by_uid.get(uid)
        if not entry:
            continue
        old = entry.get("state") or {}
        if any(old.get(key) != state.get(key) for key in TOKEN_FIELDS):
            entry["state"] = state
            changed.append(entry.get("name") or uid[:8])
    return changed


def ci_state_usable(state, now=None):
    expires = (state or {}).get("refreshExpiresAt")
    if isinstance(expires, (int, float)) and expires <= (now or time.time()):
        return False
    return True


def ci_secret_entries(entries, ci_homes, build_state=None, now=None):
    """对配置了专用 CI HOME 的账号，Secret 使用独立凭据链。"""
    builder = build_state or ex.build_state
    secret_entries = [dict(entry) for entry in entries]
    for entry in secret_entries:
        ci_home = ci_homes.get(entry.get("name"))
        if not ci_home:
            continue
        try:
            state = builder(home=ci_home)
        except SystemExit:
            continue
        if not ci_state_usable(state, now):
            continue
        entry["state"] = state
    return secret_entries


def sync(home, repo, secret_name, dry_run=False):
    entries = ex.load_store()
    if not entries:
        print("本地账本为空，先运行 tools/extract_local.py 导出一次")
        return 1
    candidates = []
    for path in candidate_auth_files(home):
        if not os.path.isfile(path):
            continue
        try:
            candidates.append((os.path.getmtime(path), ex.build_state(auth_file=path, home=home)))
        except SystemExit:
            continue
    latest = {}
    for mtime, state in candidates:
        uid = state.get("uid")
        if uid and (uid not in latest or mtime > latest[uid][0]):
            latest[uid] = (mtime, state)
    changed = merge_states(entries, [state for _, state in latest.values()])
    ci_homes = load_ci_auth_homes()
    secret_entries = ci_secret_entries(entries, ci_homes)

    if not changed and not ci_homes:
        print("凭据没有变化，无需同步")
        return 0
    if changed:
        print("检测到凭据更新：" + "、".join(changed))
    if ci_homes:
        print("CI 专用凭据：" + "、".join(ci_homes.keys()) + "（Secret 保留独立链）")
    if dry_run:
        print("dry-run：未写入账本和 Secret")
        return 0
    if changed:
        ex.write_store(entries)
    ex.push_secret(secret_entries, secret_name, repo)
    return 0


def main():
    parser = argparse.ArgumentParser(description="同步本机最新凭据到 GitHub Secret")
    parser.add_argument("--home", default="~", help="凭据所属 HOME（默认当前用户）")
    parser.add_argument("--repo", default=DEFAULT_REPO, help="GitHub 仓库 owner/repo")
    parser.add_argument("--secret-name", default=DEFAULT_SECRET, help="Secret 名称")
    parser.add_argument("--dry-run", action="store_true", help="只检查不写入")
    args = parser.parse_args()
    home = os.path.abspath(os.path.expanduser(args.home))
    return sync(home, args.repo, args.secret_name, args.dry_run)


if __name__ == "__main__":
    sys.exit(main())