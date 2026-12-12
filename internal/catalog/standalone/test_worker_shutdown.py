"""A supervised idle worker must release its private socket on shutdown."""
from pathlib import Path
import subprocess
import sys
import tempfile
import time
import unittest


class WorkerShutdown(unittest.TestCase):
    def test_idle_worker_can_restart_at_same_path(self):
        with tempfile.TemporaryDirectory() as root:
            base = Path(root)
            config = base / "unused"
            config.touch()
            sock = base / "worker"
            command = [sys.executable, "-B", str(Path(__file__).with_name("lifecycle.py")),
                       "serve", "--kubeconfig", str(config), "--context", "test",
                       "--chart-dir", root, "--keyring", str(config),
                       "--socket", str(sock), "--approve-cluster-scope"]
            for _ in range(2):
                with subprocess.Popen(command) as worker:
                    try:
                        for _ in range(200):
                            if sock.is_socket() or worker.poll() is not None:
                                break
                            time.sleep(.02)
                        self.assertTrue(sock.is_socket())
                        worker.terminate()
                        worker.wait(timeout=4)
                        self.assertFalse(sock.exists())
                    finally:
                        if worker.poll() is None:
                            worker.kill()
