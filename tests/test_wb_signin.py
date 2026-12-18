import os
import sys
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

    def test_build_headers(self):
        state = {"uid": "u1", "accessToken": "t" * 40, "domain": "www.codebuddy.cn",
                 "endpoint": w.DEFAULT_ENDPOINT}
        headers = w.build_headers(state)
        self.assertEqual(headers["X-User-Id"], "u1")
        self.assertEqual(headers["X-Domain"], "www.codebuddy.cn")
        self.assertEqual(headers["Authorization"], "Bearer " + "t" * 40)


if __name__ == "__main__":
    unittest.main()
