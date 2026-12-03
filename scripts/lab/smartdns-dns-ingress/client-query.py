#!/usr/bin/env python3
"""Query routed SmartDNS ingress and assert fail-closed for A and AAAA."""
import ipaddress
import socket
import struct
import sys
import time

HOST, PORT, NAME, EXPECTED, TRANSPORT = "172.31.0.10", 6055, sys.argv[1], sys.argv[2], sys.argv[3]
QTYPE_NAME = sys.argv[4].upper() if len(sys.argv) > 4 else "A"
QTYPES = {"A": 1, "AAAA": 28}
if QTYPE_NAME not in QTYPES or TRANSPORT not in ("udp", "tcp"):
    raise SystemExit("usage: client-query.py DOMAIN SERVFAIL udp|tcp A|AAAA")
QTYPE = QTYPES[QTYPE_NAME]
QID = b"\\x5a\\xa5"
QNAME = b"".join(bytes([len(x)]) + x.encode("ascii") for x in NAME.split(".")) + b"\\0"
QUESTION = QID + b"\\x01\\x00\\x00\\x01\\x00\\x00\\x00\\x00\\x00\\x00" + QNAME + struct.pack("!HH", QTYPE, 1)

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
    off, labels = 12, []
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
    if ".".join(labels) != NAME.lower() or qtype != QTYPE or qclass != 1:
        raise ValueError(f"response question does not match requested {QTYPE_NAME}/IN question")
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
                if size & 0xc0 or size > 63 or off + size + 1 > len(packet):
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
        if typ == QTYPE and cls == 1:
            if QTYPE == 1 and size == 4:
                answers.append(str(ipaddress.ip_address(data)))
            elif QTYPE == 28 and size == 16:
                answers.append(str(ipaddress.ip_address(data)))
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
            print(f"PASS {TRANSPORT} {NAME} {QTYPE_NAME} returned SERVFAIL for an unmapped client (fail-closed)")
            sys.exit(0)
        if rcode != 0:
            raise ValueError(f"DNS response has unexpected RCODE={rcode}")
        if EXPECTED == "NONE" and not answers:
            print(f"PASS {TRANSPORT} {NAME} {QTYPE_NAME} returned NOERROR without an answer")
            sys.exit(0)
        error = f"unexpected {QTYPE_NAME} answers {answers!r}"
    except Exception as exc:
        error = str(exc)
    time.sleep(0.25)
print(f"FAIL {TRANSPORT} {NAME} {QTYPE_NAME}: {error}", file=sys.stderr)
sys.exit(1)
