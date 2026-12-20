import json
import os
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

import wb_signin as w


class TestHelpers(unittest.TestCase):
    def test_dig_nested(self):
        payload = {"data": {"result": {"reward_credit": 7}}}
        self.assertEqual(w.dig(payload, "reward_credit"), 7)
        self.assertIsNone(w.dig(payload, "missing"))

    def test_redact(self):
        w._sensitive.add("secret-token")
        try:
            self.assertEqual(w.redact("Bearer secret-token"), "Bearer [REDACTED]")
        finally:
            w._sensitive.discard("secret-token")

    def test_fmt_credit(self):
        self.assertEqual(w.fmt_credit(100.0), 100)
        self.assertEqual(w.fmt_credit(99.5), 99.5)

    def test_already_report(self):
        report = w.already_report({"today_credit": 100, "streak_days": 7, "total_credits": 700})
        self.assertIn("今日 +100", report)
        self.assertIn("连续 7 天", report)
        self.assertIn("累计 700 积分", report)

    def test_claimed_report(self):
        report = w.claimed_report(
            {"credit": 100},
            {"streak_days": 7, "total_credits": 700, "is_streak_day": True},
        )
        self.assertIn("成功领取 100 积分", report)
        self.assertIn("连签奖励日", report)
        self.assertIn("累计 700 积分", report)

    def test_is_already_checked_in(self):
        self.assertTrue(w.is_already_checked_in({"code": 10001, "msg": "请求处理中"}))
        self.assertTrue(w.is_already_checked_in({"msg": "今日已签"}))
        self.assertFalse(w.is_already_checked_in({"code": 0, "msg": "OK"}))

    def test_validate_state(self):
        state = {"uid": "u1", "accessToken": "t" * 40}
        self.assertIsNone(w.validate_state(state))
        self.assertEqual(state["endpoint"], w.DEFAULT_ENDPOINT)
        with self.assertRaises(w.SignError):
            w.validate_state({"uid": "", "accessToken": "t" * 40})

    def test_run_account_falls_back_to_secret(self):
        old = {"uid": "old"}
        new = {"uid": "new"}
        w.SECRET_STATES.clear()
        w.SECRET_STATES["acc"] = new
        w.STATE_INDEX.clear()
        entry = {"name": "acc", "state": old}
        roster = [entry]
        w.STATE_INDEX[id(old)] = ("acc", entry, roster)
        calls = []

        def fake_run(state, action):
            calls.append(state)
            if state is old:
                raise w.SignError("AUTH_EXPIRED", "revoked")
            return {"result": "STATUS"}

        original = w.run_action
        w.run_action = fake_run
        try:
            payload, final = w.run_account("acc", old, "state_file", "status")
        finally:
            w.run_action = original
            w.SECRET_STATES.clear()
            w.STATE_INDEX.clear()
        self.assertEqual(payload["result"], "STATUS")
        self.assertIs(final, new)
        self.assertEqual(calls, [old, new])
        self.assertIs(entry["state"], new)

    def test_run_account_no_fallback_when_secret_source(self):
        w.SECRET_STATES.clear()
        w.SECRET_STATES["acc"] = {"uid": "new"}

        def fake_run(state, action):
            raise w.SignError("AUTH_REJECTED", "401")

        original = w.run_action
        w.run_action = fake_run
        try:
            with self.assertRaises(w.SignError):
                w.run_account("acc", {"uid": "old"}, "secret", "status")
        finally:
            w.run_action = original
            w.SECRET_STATES.clear()

    def test_load_accounts_uses_cached_state_with_secret_fallback(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "auth.json")
            old = {"uid": "old", "accessToken": "t" * 40}
            new = {"uid": "new", "accessToken": "t" * 40}
            with open(path, "w") as handle:
                json.dump([{"name": "acc", "state": old}], handle)
            os.environ["WORKBUDDY_STATE"] = path
            os.environ["WORKBUDDY_ACCOUNTS"] = json.dumps([{"name": "acc", "state": new}])
            os.environ.pop("WORKBUDDY_AUTH", None)
            try:
                accounts, _ = w.load_accounts()
                secret_uid = w.SECRET_STATES["acc"]["uid"]
            finally:
                w.SECRET_STATES.clear()
                w.STATE_INDEX.clear()
        self.assertEqual(len(accounts), 1)
        self.assertEqual(accounts[0][2], "state_file")
        self.assertEqual(secret_uid, "new")

    def test_build_headers(self):
        state = {"uid": "u1", "accessToken": "t" * 40, "domain": "www.codebuddy.cn",
                 "endpoint": w.DEFAULT_ENDPOINT}
        headers = w.build_headers(state)
        self.assertEqual(headers["X-User-Id"], "u1")
        self.assertEqual(headers["X-Domain"], "www.codebuddy.cn")
        self.assertEqual(headers["Authorization"], "Bearer " + "t" * 40)


if __name__ == "__main__":
    unittest.main()