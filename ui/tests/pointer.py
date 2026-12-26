#!/usr/bin/env python3
"""Move, click or scroll in a private compositor: pointer.py move|click|scroll X Y.

Speaks zwlr_virtual_pointer_v1 over the raw socket, so the test needs no
extra tool. The output is taken to be 1280x720.
"""
import os, socket, struct, sys, time

sock = socket.socket(socket.AF_UNIX)
sock.connect(os.path.join(os.environ["XDG_RUNTIME_DIR"], os.environ["WAYLAND_DISPLAY"]))
buffer = b""


def send(obj, opcode, payload=b""):
    sock.sendall(struct.pack("<II", obj, (8 + len(payload)) << 16 | opcode) + payload)


def string(text):
    raw = text.encode() + b"\0"
    return struct.pack("<I", len(raw)) + raw + b"\0" * (-len(raw) % 4)


def events(until):
    """Read events until the callback object `until` is done."""
    global buffer
    while True:
        while len(buffer) >= 8:
            obj, word = struct.unpack_from("<II", buffer)
            size = word >> 16
            if len(buffer) < size:
                break
            body, buffer = buffer[8:size], buffer[size:]
            if obj == 1 and word & 0xffff == 0:
                raise SystemExit("wayland error: " + body[12:].decode(errors="replace"))
            yield obj, word & 0xffff, body
            if obj == until:
                return
        buffer += sock.recv(4096)


kind, x, y = sys.argv[1], int(sys.argv[2]), int(sys.argv[3])
send(1, 1, struct.pack("<I", 2))  # display.get_registry
send(1, 0, struct.pack("<I", 3))  # display.sync
manager = None
for obj, opcode, body in events(3):
    if obj == 2 and opcode == 0:
        name, length = struct.unpack_from("<II", body)
        if body[8:8 + length - 1] == b"zwlr_virtual_pointer_manager_v1":
            manager = name
if manager is None:
    raise SystemExit("this compositor has no virtual pointer")
send(2, 0, struct.pack("<I", manager) + string("zwlr_virtual_pointer_manager_v1") + struct.pack("<II", 1, 4))
send(4, 0, struct.pack("<II", 0, 5))  # create_virtual_pointer(no seat)
clock = lambda: int(time.monotonic() * 1000) & 0xffffffff
# one step aside first, so that arriving there is a motion of its own
for at in (x + 1, x):
    send(5, 1, struct.pack("<IIIII", clock(), at, y, 1280, 720))
    send(5, 4)
    time.sleep(0.05)
if kind == "click":
    for state in (1, 0):
        send(5, 2, struct.pack("<III", clock(), 0x110, state))
        send(5, 4)
        time.sleep(0.05)
elif kind == "scroll":
    send(5, 3, struct.pack("<IIi", clock(), 0, 40 * 256))
    send(5, 4)
send(1, 0, struct.pack("<I", 6))
list(events(6))
time.sleep(0.1)
