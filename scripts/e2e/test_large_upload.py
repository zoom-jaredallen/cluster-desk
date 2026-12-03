"""Exercise the interruption fixture without a cluster."""
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock

from large_upload import interrupt


class InterruptedUpload(unittest.TestCase):
    def test_close_after_prefix_without_reading_response(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / "image"
            path.write_bytes(b"x" * 100 + b"tail")
            box = Mock()
            conn = box.connection.return_value
            interrupt(box, None, "/disk", "identity", path, 100, 10)
            method, url, body, headers = conn.request.call_args.args
            self.assertEqual((method, url, body), ("POST", "/disk/content", None))
            self.assertEqual(headers["Content-Length"], "104")
            self.assertEqual(headers["X-ClusterDesk-Disk-UID"], "identity")
            conn.send.assert_called_once_with(b"x" * 100)
            conn.getresponse.assert_not_called()
            conn.close.assert_called_once()
            for length in (0, 104, 105):
                with self.assertRaises(ValueError):
                    interrupt(box, None, "/disk", "identity", path, length, 10)
