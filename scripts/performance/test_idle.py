import unittest
from unittest.mock import Mock, patch

import idle


class IdleSample(unittest.TestCase):
    def test_reports_host_cpu_seconds_and_rss_in_mib(self):
        proc = Mock(pid=123)
        proc.poll.return_value = None
        with patch("idle.subprocess.check_output", return_value="0:01.24  31744\n"):
            self.assertEqual(idle.sample(proc), (1.24, 31))
        with patch("idle.subprocess.check_output", return_value="00:01:30  1024\n"):
            self.assertEqual(idle.sample(proc), (90, 1))

    def test_stopped_host_is_not_an_idle_pass(self):
        proc = Mock()
        proc.poll.return_value = 1
        with self.assertRaises(RuntimeError):
            idle.sample(proc)
