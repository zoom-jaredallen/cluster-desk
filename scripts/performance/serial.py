"""Keep a single synthetic serial connection active through a forwarded test service."""
import argparse
import json
import time
from urllib.request import Request, urlopen

from websocket import create_connection


parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("port", type=int)
parser.add_argument("--seconds", type=int, default=1800)
args = parser.parse_args()
host = "127.0.0.1:" + str(args.port)
path = "/api/v1/namespaces/east/vms/vm-0/consoles/serial"
headers = {"Authorization": "Bearer fixture", "X-ClusterDesk-Request": "1"}
def connect():
    request = Request("http://" + host + path + "/tickets", headers=headers, method="POST")
    with urlopen(request, timeout=20) as response:
        ticket = json.load(response)["ticket"]
    return create_connection("ws://" + host + path + "/stream?ticket=" + ticket,
                             header=["Authorization: Bearer fixture"], subprotocols=["binary"], timeout=20)


start = time.monotonic()
frames = 0
sessions = 0
while time.monotonic() - start < args.seconds:
    ws = connect()
    sessions += 1
    try:
        # Refresh the ticket before the server's ten-minute absolute session deadline.
        deadline = min(start + args.seconds, time.monotonic() + 540)
        while time.monotonic() < deadline:
            payload = f"fixture frame {frames}\r\n".encode()
            ws.send_binary(payload)
            if ws.recv() != payload:
                raise RuntimeError("Serial echo mismatch")
            frames += 1
            time.sleep(1)
    finally:
        ws.close()
    print(json.dumps(dict(frames=frames, sessions=sessions, seconds=round(time.monotonic() - start, 1))),flush=True)
