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


if __name__ == "__main__":
    unittest.main()
