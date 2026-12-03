"""Read live serial output and raw VNC frames through Cluster Desk."""
import struct
import time


def console_socket(box, token, vm, mode, timeout):
    from websocket import create_connection

    path = vm + "/consoles/" + mode
    ticket = box.request(token, "POST", path + "/tickets", expected=201)["ticket"]
    url = f"ws://127.0.0.1:{box.port}{path}/stream?ticket={ticket}"
    return create_connection(url, subprotocols=["binary"], timeout=timeout,
                             header=["Authorization: Bearer " + token],
                             origin=f"http://127.0.0.1:{box.port}")


class RFBStream:
    def __init__(self, socket):
        self.socket = socket
        self.pending = bytearray()

    def send(self, data):
        self.socket.send_binary(data)

    def read(self, size):
        while len(self.pending) < size:
            message = self.socket.recv()
            if not isinstance(message, bytes) or not message:
                raise RuntimeError("VNC closed during an RFB message")
            self.pending.extend(message)
        data = bytes(self.pending[:size])
        del self.pending[:size]
        return data


def handshake(conn):
    if conn.read(12) != b"RFB 003.008\n":
        raise RuntimeError("expected RFB 3.8")
    conn.send(b"RFB 003.008\n")
    if 1 not in conn.read(conn.read(1)[0]):
        raise RuntimeError("expected an already authorized VNC stream")
    conn.send(b"\x01")
    if conn.read(4) != bytes(4):
        raise RuntimeError("VNC handshake failed")
    conn.send(b"\x01")
    w, h = struct.unpack(">HH", conn.read(4))
    conn.read(16)
    length = int.from_bytes(conn.read(4), "big")
    if length > 65536 or not 0 < w * h <= 16777216:
        raise RuntimeError("invalid RFB display")
    conn.read(length)
    conn.send(struct.pack(">B3xBBBBHHHBBB3x", 0, 32, 24, 0, 1, 255, 255, 255, 16, 8, 0))
    conn.send(struct.pack(">BBHi", 2, 0, 1, 0))
    return w, h


def frame(conn, pixels, w, h, incremental):
    conn.send(struct.pack(">BBHHHH", 3, incremental, 0, 0, w, h))
    if conn.read(2) != b"\x00\x00":
        raise RuntimeError("expected framebuffer update")
    count = int.from_bytes(conn.read(2), "big")
    updated = 0
    for _ in range(count):
        x, y, width, height, encoding = struct.unpack(">HHHHi", conn.read(12))
        if encoding or x + width > w or y + height > h:
            raise RuntimeError("expected an in-bounds raw rectangle")
        updated += width * height
        for row in range(y, y + height):
            offset = (row * w + x) * 4
            pixels[offset:offset + width * 4] = conn.read(width * 4)
    if not incremental and updated != w * h:
        raise RuntimeError("incomplete initial framebuffer")


def probe(box, token, vm, marker, timeout, screenshot=None, *, connect=console_socket):
    ws = connect(box, token, vm, "serial", timeout)
    try:
        deadline = time.monotonic() + timeout
        buf = bytearray()
        ws.send_binary(b"\r")
        while marker.encode() not in buf:
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise RuntimeError("serial marker not observed")
            ws.settimeout(remaining)
            message = ws.recv()
            if not isinstance(message, bytes) or not message:
                raise RuntimeError("serial console closed without guest output")
            buf.extend(message)
            del buf[:-16384]
        print("PASS guest serial output matched expected marker", flush=True)
    finally:
        ws.close()

    for attempt in range(2):
        ws = connect(box, token, vm, "vnc", timeout)
        try:
            conn = RFBStream(ws)
            width, height = handshake(conn)
            pixels = bytearray(width * height * 4)
            frame(conn, pixels, width, height, False)
            if screenshot and attempt == 1:
                from PIL import Image
                Image.frombytes("RGB", (width, height), bytes(pixels), "raw", "BGRX").save(screenshot)
            print(f"PASS VNC {width}x{height} frame on connection {attempt+1}", flush=True)
        finally:
            ws.close()
