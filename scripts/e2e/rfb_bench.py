"""Compare two real VNC paths at a disposable guest's echoed text prompt."""
import contextlib
import json
import math
import queue
import socket
import statistics
import struct
import subprocess
import threading
import time

from sandbox import Sandbox, parser
from consoles import console_socket, frame, handshake


class Pacer:
    """Queue one direction independently. Delay packets without serializing their propagation."""

    def __init__(self, shaped):
        self.shaped = shaped
        self.available = 0.0
        self.queue = queue.Queue(maxsize=256)

    def put(self, data):
        now = time.monotonic()
        self.available = max(self.available, now) + (len(data) / 1250000 if self.shaped else 0)
        self.queue.put((self.available + (0.040 if self.shaped else 0), data))

    def get(self):
        due, data = self.queue.get(timeout=30)
        delay = due - time.monotonic()
        if delay > 0:
            time.sleep(delay)
        return data


class Connection:
    def __init__(self, receive, transmit, shaped):
        self.inbound = Pacer(shaped)
        self.outbound = Pacer(shaped)
        self.buffer = bytearray()
        self.received = 0
        self.sent = 0

        def reader():
            try:
                while data := receive():
                    self.inbound.put(data)
            finally:
                self.inbound.put(b"")

        def writer():
            while data := self.outbound.get():
                transmit(data)

        for worker in (reader, writer):
            threading.Thread(target=worker, daemon=True).start()

    def send(self, data):
        self.sent += len(data)
        self.outbound.put(data)

    def read(self, count):
        while len(self.buffer) < count:
            data = self.inbound.get()
            if not data:
                raise RuntimeError("RFB stream closed")
            self.buffer.extend(data)
            self.received += len(data)
        data = bytes(self.buffer[:count])
        del self.buffer[:count]
        return data


@contextlib.contextmanager
def connect(box, route, shaped):
    args = box.args
    if route == "virtctl":
        with subprocess.Popen(["virtctl", "--kubeconfig", str(args.kubeconfig), "-n", args.namespace,
                               "vnc", args.guest, "--proxy-only", "--address=127.0.0.1"],
                              stdout=subprocess.PIPE, text=True) as proc:
            try:
                port = json.loads(proc.stdout.readline())["port"]
                with socket.create_connection(("127.0.0.1", port), timeout=30) as sock:
                    yield Connection(lambda: sock.recv(65536), sock.sendall, shaped)
            finally:
                proc.terminate()
    else:
        token = box.kube("-n", args.namespace, "create", "token", args.subject, "--duration=10m")
        vm = f"/api/v1/namespaces/{args.namespace}/vms/{args.guest}"
        ws = console_socket(box, token, vm, "vnc", 30)
        try:
            yield Connection(ws.recv, ws.send_binary, shaped)
        finally:
            ws.close()


def run(conn, repetitions, route, shaped):
    w, h = handshake(conn)
    pixels = bytearray(4 * w * h)
    frame(conn, pixels, w, h, False)
    # The Alpine setup keyboard prompt is on the last 16-pixel text row.
    # Ignore the two bottom scanlines so an underline cursor cannot count as input.
    def prompt():
        return bytes(pixels[(h - 16) * w * 4:(h - 2) * w * 4])

    baseline = prompt()
    samples = []
    for i in range(2 * repetitions):
        before = prompt()
        key = 0xff08 if i % 2 else ord("x")
        total = conn.received + conn.sent
        started = time.monotonic()
        conn.send(struct.pack(">BBHI", 4, 1, 0, key) + struct.pack(">BBHI", 4, 0, 0, key))
        while prompt() == before:
            frame(conn, pixels, w, h, True)
            if time.monotonic() - started > 15:
                raise RuntimeError("no echoed glyph on the last row")
        elapsed = (time.monotonic() - started) * 1000
        if i % 2 and prompt() != baseline:
            raise RuntimeError("backspace did not restore the original prompt")
        samples.append({"key": "erase" if i % 2 else "x", "ms": round(elapsed, 2),
                        "rfbBytes": conn.received + conn.sent - total})
        time.sleep(0.15)
    latencies = sorted(s["ms"] for s in samples)
    return {"path": route, "addedRttMs": 80 if shaped else 0, "mbpsPerDirection": 10 if shaped else None,
            "resolution": [w, h], "p50Ms": round(statistics.median(latencies), 2),
            "p95Ms": latencies[math.ceil(.95 * len(latencies)) - 1], "samples": samples}


if __name__ == "__main__":
    cli = parser(__doc__)
    cli.add_argument("--namespace", required=True, help="dedicated Alpine installer at its empty keyboard layout prompt")
    cli.add_argument("--guest", default="guest")
    cli.add_argument("--subject", default="operator", help="fixture ServiceAccount with console access")
    cli.add_argument("--pairs", type=int, default=5)
    args = cli.parse_args()
    if args.pairs < 1:
        cli.error("provide a positive number of key pairs")
    box = Sandbox(args)
    with box.forward():
        for shaped in (False, True):
            for route in ("cluster-desk", "virtctl"):
                with connect(box, route, shaped) as conn:
                    print(json.dumps(run(conn, args.pairs, route, shaped)), flush=True)
                    conn.outbound.put(b"")
