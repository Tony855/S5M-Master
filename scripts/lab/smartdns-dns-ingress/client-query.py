#!/usr/bin/env python3
import socket
import struct
import sys
import time

HOST, PORT, NAME, EXPECTED, TRANSPORT = "172.31.0.10", 6055, sys.argv[1], sys.argv[2], sys.argv[3]
QID = b"\x5a\xa5"
QNAME = b"".join(bytes([len(x)]) + x.encode("ascii") for x in NAME.split(".")) + b"\0"
QUESTION = QID + b"\x01\x00\x00\x01\x00\x00\x00\x00\x00\x00" + QNAME + b"\x00\x01\x00\x01"


def parse(packet):
    if len(packet) < 12 or packet[:2] != QID:
        raise ValueError("invalid DNS transaction ID or truncated header")
    flags = struct.unpack("!H", packet[2:4])[0]
    if not flags & 0x8000:
        raise ValueError("packet is not a DNS response")
    if flags & 0x7800:
        raise ValueError("unexpected DNS opcode")
    rcode = flags & 0x000f
    qd, an, ns, ar = struct.unpack("!HHHH", packet[4:12])
    if qd != 1:
        raise ValueError(f"unexpected question count {qd}")

    off = 12
    labels = []
    while off < len(packet) and packet[off] != 0:
        size = packet[off]
        if size & 0xc0 or size > 63 or off + size + 1 > len(packet):
            raise ValueError("invalid or compressed question name")
        labels.append(packet[off + 1:off + 1 + size].decode("ascii").lower())
        off += size + 1
    if off >= len(packet):
        raise ValueError("unterminated question name")
    off += 1
    if off + 4 > len(packet):
        raise ValueError("truncated question type/class")
    qtype, qclass = struct.unpack("!HH", packet[off:off + 4])
    off += 4
    if ".".join(labels) != NAME.lower() or qtype != 1 or qclass != 1:
        raise ValueError("response question does not match requested A/IN question")

    answers = []
    for _ in range(an):
        if off >= len(packet):
            raise ValueError("truncated answer name")
        if packet[off] & 0xc0 == 0xc0:
            if off + 2 > len(packet):
                raise ValueError("truncated compressed answer name")
            off += 2
        else:
            while off < len(packet) and packet[off] != 0:
                size = packet[off]
                if size & 0xc0 or off + size + 1 > len(packet):
                    raise ValueError("invalid answer name")
                off += size + 1
            if off >= len(packet):
                raise ValueError("unterminated answer name")
            off += 1
        if off + 10 > len(packet):
            raise ValueError("truncated answer RR header")
        typ, cls, ttl, size = struct.unpack("!HHIH", packet[off:off + 10])
        off += 10
        if off + size > len(packet):
            raise ValueError("truncated answer RDATA")
        data = packet[off:off + size]
        off += size
        if typ == 1 and cls == 1 and size == 4:
            answers.append(socket.inet_ntoa(data))
    return rcode, answers


def exchange():
    if TRANSPORT == "udp":
        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
            sock.settimeout(1)
            sock.sendto(QUESTION, (HOST, PORT))
            return sock.recvfrom(4096)[0]
    with socket.create_connection((HOST, PORT), timeout=1) as sock:
        sock.settimeout(1)
        sock.sendall(struct.pack("!H", len(QUESTION)) + QUESTION)
        header = sock.recv(2)
        if len(header) != 2:
            raise ValueError("missing TCP response length")
        size = struct.unpack("!H", header)[0]
        data = bytearray()
        while len(data) < size:
            chunk = sock.recv(size - len(data))
            if not chunk:
                raise ValueError("truncated TCP reply")
            data.extend(chunk)
        return bytes(data)


error = None
for _ in range(20):
    try:
        rcode, answers = parse(exchange())
        if EXPECTED == "SERVFAIL" and rcode == 2 and not answers:
            print(f"PASS {TRANSPORT} {NAME} returned SERVFAIL for an unmapped client (fail-closed)")
            sys.exit(0)
        if rcode != 0:
            raise ValueError(f"DNS response has unexpected RCODE={rcode}")
        if EXPECTED == "NONE" and not answers:
            print(f"PASS {TRANSPORT} {NAME} returned NOERROR without an A answer")
            sys.exit(0)
        if answers == [EXPECTED]:
            print(f"PASS {TRANSPORT} {NAME} -> {EXPECTED}")
            sys.exit(0)
        error = f"unexpected A answers {answers!r}"
    except Exception as exc:
        error = str(exc)
    time.sleep(0.25)

print(f"FAIL {TRANSPORT} {NAME}: {error}", file=sys.stderr)
sys.exit(1)
