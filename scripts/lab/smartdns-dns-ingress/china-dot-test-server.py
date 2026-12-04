#!/usr/bin/env python3
"""Dual-stack deterministic DoT endpoint for the shared china-dot outage lab."""
import ipaddress
import socket
import socketserver
import ssl
import struct
import sys
import threading

FAMILY, CERT, KEY, PORT, LOG = sys.argv[1], sys.argv[2], sys.argv[3], int(sys.argv[4]), sys.argv[5]
LOCK = threading.Lock()
QTYPE_NAMES = {1: "A", 28: "AAAA"}

def log(message):
    with LOCK, open(LOG, "a", encoding="utf-8") as stream:
        stream.write(message + "\n")
        stream.flush()
    print(message, flush=True)

def read_exact(sock, size):
    data = bytearray()
    while len(data) < size:
        chunk = sock.recv(size - len(data))
        if not chunk:
            raise ConnectionError("truncated DNS-over-TCP frame")
        data.extend(chunk)
    return bytes(data)

def answer(packet):
    if len(packet) < 17:
        raise ValueError("short DNS query")
    ident, flags, qd, _, _, _ = struct.unpack("!HHHHHH", packet[:12])
    if flags & 0x8000 or flags & 0x7800 or qd != 1:
        raise ValueError("expected one standard DNS query")
    off, labels = 12, []
    while off < len(packet) and packet[off]:
        size = packet[off]
        if size > 63 or size & 0xc0 or off + size + 1 > len(packet):
            raise ValueError("invalid QNAME")
        labels.append(packet[off + 1:off + 1 + size].decode("ascii").lower())
        off += size + 1
    if off + 5 > len(packet):
        raise ValueError("truncated question")
    off += 1
    qtype, qclass = struct.unpack("!HH", packet[off:off + 4])
    if qclass != 1:
        raise ValueError("unsupported DNS class")
    question = packet[12:off + 4]
    rr = b""
    if qtype == 1:
        rr = b"\xc0\x0c" + struct.pack("!HHIH", 1, 1, 30, 4) + ipaddress.ip_address("198.51.100.53").packed
    elif qtype == 28:
        rr = b"\xc0\x0c" + struct.pack("!HHIH", 28, 1, 30, 16) + ipaddress.ip_address("2001:db8::53").packed
    response_flags = 0x8000 | 0x0080 | (flags & 0x0100)
    response = struct.pack("!HHHHHH", ident, response_flags, 1, 1 if rr else 0, 0, 0) + question + rr
    log(f"QUERY {'.'.join(labels)} {QTYPE_NAMES.get(qtype, str(qtype))}")
    return response

class Handler(socketserver.BaseRequestHandler):
    def handle(self):
        tls = None
        try:
            self.request.settimeout(8)
            tls = CONTEXT.wrap_socket(self.request, server_side=True)
            tls.settimeout(8)
            while True:
                size = struct.unpack("!H", read_exact(tls, 2))[0]
                if size < 12 or size > 65535:
                    raise ValueError("invalid DNS frame size")
                payload = answer(read_exact(tls, size))
                tls.sendall(struct.pack("!H", len(payload)) + payload)
        except (ssl.SSLError, socket.timeout, ConnectionError, OSError):
            return
        finally:
            if tls is not None:
                try: tls.close()
                except OSError: pass

class V4Server(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True

class V6Server(V4Server):
    address_family = socket.AF_INET6
    def server_bind(self):
        self.socket.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 1)
        super().server_bind()

CONTEXT = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
CONTEXT.minimum_version = ssl.TLSVersion.TLSv1_2
CONTEXT.load_cert_chain(CERT, KEY)
server_type = V4Server if FAMILY == "v4" else V6Server
address = ("127.0.0.1", PORT) if FAMILY == "v4" else ("::1", PORT)
with server_type(address, Handler) as server:
    log(f"READY {FAMILY} {address[0]}:{PORT}")
    server.serve_forever()
