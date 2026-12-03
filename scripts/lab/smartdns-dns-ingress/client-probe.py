#!/usr/bin/env python3
"""Query the production-generated SmartDNS ingress and validate the DNS answer."""
import ipaddress
import socket
import struct
import sys
import time

HOST, PORT = "172.31.0.10", 6055
NAME, TRANSPORT = sys.argv[1], sys.argv[2]
QTYPE_NAME = sys.argv[3].upper() if len(sys.argv) > 3 else "A"
QTYPES = {"A": 1, "AAAA": 28}
EXPECTED = {"A": "198.51.100.53", "AAAA": "2001:db8::53"}
if TRANSPORT not in ("udp", "tcp") or QTYPE_NAME not in QTYPES:
    raise SystemExit("usage: client-probe.py DOMAIN udp|tcp A|AAAA")
QTYPE = QTYPES[QTYPE_NAME]
QID = b"\x6b\x2c"
QNAME = b"".join(bytes([len(label)]) + label.encode("ascii") for label in NAME.split(".")) + b"\0"
QUESTION = QID + b"\x01\x00\x00\x01\x00\x00\x00\x00\x00\x00" + QNAME + struct.pack("!HH", QTYPE, 1)

def exchange():
    if TRANSPORT == "udp":
        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
            sock.settimeout(1.5)
            sock.sendto(QUESTION, (HOST, PORT))
            return sock.recvfrom(4096)[0]
    with socket.create_connection((HOST, PORT), timeout=2) as sock:
        sock.settimeout(2)
        sock.sendall(struct.pack("!H", len(QUESTION)) + QUESTION)
        size = struct.unpack("!H", read_exact(sock, 2))[0]
        return read_exact(sock, size)

def read_exact(sock, size):
    data = bytearray()
    while len(data) < size:
        chunk = sock.recv(size - len(data))
        if not chunk:
            raise ValueError("truncated TCP DNS response")
        data.extend(chunk)
    return bytes(data)

def parse(packet):
    if len(packet) < 12 or packet[:2] != QID:
        raise ValueError("invalid DNS transaction ID or truncated header")
    ident, flags, qd, an, ns, ar = struct.unpack("!HHHHHH", packet[:12])
    if not flags & 0x8000 or flags & 0x7800 or flags & 0x000f:
        raise ValueError(f"invalid DNS response flags/RCODE: 0x{flags:04x}")
    if qd != 1:
        raise ValueError(f"unexpected question count {qd}")
    off, labels = 12, []
    while off < len(packet) and packet[off]:
        size = packet[off]
        if size > 63 or size & 0xc0 or off + size + 1 > len(packet):
            raise ValueError("invalid response QNAME")
        labels.append(packet[off + 1:off + 1 + size].decode("ascii").lower())
        off += size + 1
    if off + 5 > len(packet):
        raise ValueError("truncated response question")
    off += 1
    qtype, qclass = struct.unpack("!HH", packet[off:off + 4])
    off += 4
    if ".".join(labels) != NAME.lower() or qtype != QTYPE or qclass != 1:
        raise ValueError("response question does not match requested name/type/class")
    answers = []
    for _ in range(an):
        if off >= len(packet):
            raise ValueError("truncated answer owner name")
        if packet[off] & 0xc0 == 0xc0:
            if off + 2 > len(packet):
                raise ValueError("truncated compressed answer name")
            off += 2
        else:
            while off < len(packet) and packet[off]:
                size = packet[off]
                if size > 63 or size & 0xc0 or off + size + 1 > len(packet):
                    raise ValueError("invalid answer owner name")
                off += size + 1
            if off >= len(packet):
                raise ValueError("unterminated answer owner name")
            off += 1
        if off + 10 > len(packet):
            raise ValueError("truncated answer RR")
        rtype, rclass, ttl, rdlen = struct.unpack("!HHIH", packet[off:off + 10])
        off += 10
        if off + rdlen > len(packet):
            raise ValueError("truncated answer RDATA")
        rdata = packet[off:off + rdlen]
        off += rdlen
        if rtype == QTYPE and rclass == 1:
            if QTYPE == 1 and rdlen == 4:
                answers.append(str(ipaddress.ip_address(rdata)))
            elif QTYPE == 28 and rdlen == 16:
                answers.append(str(ipaddress.ip_address(rdata)))
    return answers

last_error = None
for _ in range(20):
    try:
        answers = parse(exchange())
        if answers == [EXPECTED[QTYPE_NAME]]:
            print(f"PASS {TRANSPORT} {NAME} {QTYPE_NAME} -> {answers[0]}")
            raise SystemExit(0)
        last_error = f"unexpected {QTYPE_NAME} answers: {answers!r}"
    except Exception as exc:
        last_error = str(exc)
    time.sleep(0.25)
print(f"FAIL {TRANSPORT} {NAME} {QTYPE_NAME}: {last_error}", file=sys.stderr)
raise SystemExit(1)
