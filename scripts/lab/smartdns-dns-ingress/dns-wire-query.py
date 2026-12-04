#!/usr/bin/env python3
"""Send and strictly validate DNS wire transactions over IPv4 or IPv6 UDP/TCP."""
from __future__ import annotations
import argparse
import ipaddress
import secrets
import socket
import struct
import sys

TYPES = {"A": 1, "AAAA": 28}
RCODES = {"NOERROR": 0, "FORMERR": 1, "SERVFAIL": 2, "NXDOMAIN": 3, "NOTIMP": 4, "REFUSED": 5}


def encode_name(name: str) -> bytes:
    name = name.rstrip(".")
    if not name or len(name) > 253:
        raise ValueError("QNAME must be a non-empty DNS name <=253 characters")
    labels = name.split(".")
    out = bytearray()
    for label in labels:
        raw = label.encode("idna")
        if not raw or len(raw) > 63:
            raise ValueError("QNAME contains an invalid DNS label")
        out.append(len(raw))
        out.extend(raw)
    out.append(0)
    if len(out) > 255:
        raise ValueError("encoded QNAME exceeds 255 bytes")
    return bytes(out)


def decode_name(packet: bytes, offset: int) -> tuple[str, int]:
    labels = []
    cursor = offset
    end_offset = None
    seen = set()
    while True:
        if cursor >= len(packet):
            raise ValueError("truncated DNS name")
        length = packet[cursor]
        if length & 0xC0 == 0xC0:
            if cursor + 1 >= len(packet):
                raise ValueError("truncated DNS compression pointer")
            pointer = ((length & 0x3F) << 8) | packet[cursor + 1]
            if pointer >= len(packet) or pointer in seen:
                raise ValueError("invalid or cyclic DNS compression pointer")
            seen.add(pointer)
            if end_offset is None:
                end_offset = cursor + 2
            cursor = pointer
            continue
        if length & 0xC0:
            raise ValueError("unsupported DNS label encoding")
        cursor += 1
        if length == 0:
            return ".".join(labels).lower(), (end_offset if end_offset is not None else cursor)
        if length > 63 or cursor + length > len(packet):
            raise ValueError("invalid or truncated DNS label")
        try:
            labels.append(packet[cursor:cursor + length].decode("ascii").lower())
        except UnicodeDecodeError as exc:
            raise ValueError("non-ASCII encoded DNS label") from exc
        cursor += length


def build_query(qname: str, qtype: str, txid: int) -> bytes:
    return struct.pack("!HHHHHH", txid, 0x0100, 1, 0, 0, 0) + encode_name(qname) + struct.pack("!HH", TYPES[qtype], 1)


def parse_response(packet: bytes, txid: int, qname: str, qtype: str) -> dict:
    if len(packet) < 12:
        raise ValueError("DNS response shorter than header")
    rid, flags, qd, an, ns, ar = struct.unpack_from("!HHHHHH", packet)
    if rid != txid:
        raise ValueError(f"transaction ID mismatch: expected {txid}, got {rid}")
    if not flags & 0x8000:
        raise ValueError("DNS packet is not a response (QR=0)")
    if (flags >> 11) & 0xF:
        raise ValueError("DNS response opcode is not QUERY")
    if flags & 0x0200:
        raise ValueError("truncated DNS response (TC=1)")
    if qd != 1:
        raise ValueError(f"expected exactly one echoed question, got {qd}")
    name, offset = decode_name(packet, 12)
    if offset + 4 > len(packet):
        raise ValueError("truncated echoed question")
    observed_type, observed_class = struct.unpack_from("!HH", packet, offset)
    offset += 4
    if name != qname.rstrip(".").lower() or observed_type != TYPES[qtype] or observed_class != 1:
        raise ValueError("echoed question name/type/class does not match request")
    answers = []
    for _ in range(an):
        _, offset = decode_name(packet, offset)
        if offset + 10 > len(packet):
            raise ValueError("truncated answer resource record")
        rtype, rclass, ttl, rdlength = struct.unpack_from("!HHIH", packet, offset)
        offset += 10
        if offset + rdlength > len(packet):
            raise ValueError("truncated answer RDATA")
        raw = packet[offset:offset + rdlength]
        offset += rdlength
        if rclass == 1 and rtype in (1, 28):
            expected_length = 4 if rtype == 1 else 16
            if rdlength != expected_length:
                raise ValueError("address answer has an invalid RDATA length")
            answers.append({"type": "A" if rtype == 1 else "AAAA", "address": socket.inet_ntop(socket.AF_INET if rtype == 1 else socket.AF_INET6, raw), "ttl": ttl})
    rcode = flags & 0xF
    return {"rcode": rcode, "answers": answers, "answer_count": an, "authority_count": ns, "additional_count": ar}


def exchange(server: str, port: int, qname: str, qtype: str, transport: str, timeout: float) -> dict:
    address = ipaddress.ip_address(server)
    family = socket.AF_INET if address.version == 4 else socket.AF_INET6
    endpoint = (str(address), port) if family == socket.AF_INET else (str(address), port, 0, 0)
    txid = secrets.randbelow(65536)
    query = build_query(qname, qtype, txid)
    socktype = socket.SOCK_DGRAM if transport == "udp" else socket.SOCK_STREAM
    with socket.socket(family, socktype) as sock:
        sock.settimeout(timeout)
        sock.connect(endpoint)
        if transport == "udp":
            sock.send(query)
            response = sock.recv(65535)
        else:
            sock.sendall(struct.pack("!H", len(query)) + query)
            header = _recv_exact(sock, 2)
            size = struct.unpack("!H", header)[0]
            if size < 12:
                raise ValueError("invalid DNS-over-TCP frame length")
            response = _recv_exact(sock, size)
    return parse_response(response, txid, qname, qtype)


def _recv_exact(sock: socket.socket, size: int) -> bytes:
    chunks = bytearray()
    while len(chunks) < size:
        part = sock.recv(size - len(chunks))
        if not part:
            raise ValueError("DNS-over-TCP connection closed before full frame")
        chunks.extend(part)
    return bytes(chunks)


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--server", required=True, help="literal IPv4 or IPv6 DNS listener address")
    parser.add_argument("--port", type=int, default=6055)
    parser.add_argument("--qname", required=True)
    parser.add_argument("--qtype", choices=sorted(TYPES), required=True)
    parser.add_argument("--transport", choices=("udp", "tcp"), required=True)
    parser.add_argument("--expect-rcode", choices=sorted(RCODES), default="NOERROR")
    parser.add_argument("--expect-answer-family", choices=("A", "AAAA"))
    parser.add_argument("--timeout", type=float, default=3.0)
    args = parser.parse_args(argv)
    try:
        ipaddress.ip_address(args.server)
        if not 1 <= args.port <= 65535 or not 0.1 <= args.timeout <= 15:
            raise ValueError("port must be 1..65535 and timeout 0.1..15 seconds")
        result = exchange(args.server, args.port, args.qname, args.qtype, args.transport, args.timeout)
        expected_rcode = RCODES[args.expect_rcode]
        if result["rcode"] != expected_rcode:
            raise ValueError(f"expected RCODE {args.expect_rcode} ({expected_rcode}), got {result['rcode']}")
        if args.expect_answer_family:
            if not any(answer["type"] == args.expect_answer_family for answer in result["answers"]):
                raise ValueError(f"expected at least one {args.expect_answer_family} answer")
        print(f"PASS: {args.transport.upper()} {args.qtype} {args.qname} via {args.server}:{args.port} RCODE={args.expect_rcode} answers={result['answers']}")
        return 0
    except Exception as exc:
        print(f"FAIL: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
