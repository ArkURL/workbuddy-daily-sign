import os
import sys
import unittest

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, os.path.join(ROOT, "tools"))

import sync_auth as s


class TestMergeStates(unittest.TestCase):
    def test_merge_updates_changed_account(self):
        entries = [{"name": "cn-3914", "state": {"uid": "u1", "accessToken": "old", "refreshToken": "old-r"}}]
        states = [{"uid": "u1", "accessToken": "new", "refreshToken": "new-r"}]
        changed = s.merge_states(entries, states)
        self.assertEqual(changed, ["cn-3914"])
        self.assertEqual(entries[0]["state"]["accessToken"], "new")

    def test_merge_ignores_unknown_uid(self):
        entries = [{"name": "cn-3914", "state": {"uid": "u1", "accessToken": "old"}}]
        changed = s.merge_states(entries, [{"uid": "u2", "accessToken": "new"}])
        self.assertEqual(changed, [])
        self.assertEqual(entries[0]["state"]["accessToken"], "old")

    def test_merge_no_change_when_same(self):
        entries = [{"name": "cn-3914", "state": {"uid": "u1", "accessToken": "same"}}]
        changed = s.merge_states(entries, [{"uid": "u1", "accessToken": "same"}])
        self.assertEqual(changed, [])


    def test_ci_secret_entries_uses_dedicated_home(self):
        entries = [
            {"name": "cn-3914", "state": {"uid": "u1", "refreshToken": "local-r"}},
            {"name": "cn-9702", "state": {"uid": "u2", "refreshToken": "shared-r"}},
        ]
        calls = []

        def fake_build(home=None):
            calls.append(home)
            return {"uid": "u1", "refreshToken": "ci-r"}

        result = s.ci_secret_entries(
            entries, {"cn-3914": "/fake/ci-home"}, build_state=fake_build
        )
        self.assertEqual(calls, ["/fake/ci-home"])
        self.assertEqual(result[0]["state"]["refreshToken"], "ci-r")
        self.assertEqual(result[1]["state"]["refreshToken"], "shared-r")
        self.assertEqual(entries[0]["state"]["refreshToken"], "local-r")

    def test_ci_secret_entries_skips_expired_ci_token(self):
        entries = [{"name": "cn-9702", "state": {"refreshToken": "live-r", "refreshExpiresAt": 200}}]

        def fake_build(home=None):
            return {"refreshToken": "dead-r", "refreshExpiresAt": 100}

        result = s.ci_secret_entries(
            entries, {"cn-9702": "/fake/ci-home"}, build_state=fake_build, now=150
        )
        self.assertEqual(result[0]["state"]["refreshToken"], "live-r")

    def test_ci_secret_entries_ignores_missing_home(self):
        entries = [{"name": "cn-3914", "state": {"refreshToken": "local-r"}}]

        def fake_build(home=None):
            raise SystemExit("missing")

        result = s.ci_secret_entries(
            entries, {"cn-3914": "/fake/ci-home"}, build_state=fake_build
        )
        self.assertEqual(result[0]["state"]["refreshToken"], "local-r")


if __name__ == "__main__":
    unittest.main()
