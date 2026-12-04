#!/usr/bin/env python3
"""Deterministic DNS-over-TLS upstream for the routed SmartDNS acceptance lab."""
import ipaddress
import socket
import socketserver
import ssl
import struct
import sys
import threading

CERT, KEY, PORT, LOG = sys.argv[1], sys.argv[2], int(sys.argv[3]), sys.argv[4]
LOCK = threading.Lock()
QTYPE_NAMES = {1: "A", 28: "AAAA"}

def log(message):
    with LOCK, open(LOG, "a", encoding="utf-8") as stream:
        stream.write(message + "\n")
        stream.flush()
    # Mirror every event to container stdout so CI can collect an immutable
    # process log even if a bind-mounted file is truncated or replaced.
    print(message, flush=True)

def read_exact(sock, size):
    data = bytearray()
    while len(data) < size:
        chunk = sock.recv(size - len(data))
        if not chunk:
            raise ConnectionError("truncated DNS-over-TCP frame")
        data.extend(chunk)
    return bytes(data)

def parse_question(packet):
    if len(packet) < 17:
        raise ValueError("short DNS query")
    ident, flags, qd, an, ns, ar = struct.unpack("!HHHHHH", packet[:12])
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
    return ident, flags, ".".join(labels), qtype, packet[12:off + 4]

def answer(packet):
    ident, flags, name, qtype, question = parse_question(packet)
    rr = b""
    if qtype == 1:
        rr = b"\xc0\x0c" + struct.pack("!HHIH", 1, 1, 30, 4) + ipaddress.ip_address("198.51.100.53").packed
    elif qtype == 28:
        rr = b"\xc0\x0c" + struct.pack("!HHIH", 28, 1, 30, 16) + ipaddress.ip_address("2001:db8::53").packed
    response_flags = 0x8000 | 0x0080 | (flags & 0x0100)
    response = struct.pack("!HHHHHH", ident, response_flags, 1, 1 if rr else 0, 0, 0) + question + rr
    log(f"QUERY {name} {QTYPE_NAMES.get(qtype, str(qtype))}")
    return response

class Handler(socketserver.BaseRequestHandler):
    def handle(self):
        tls = None
        peer = f"{self.client_address[0]}:{self.client_address[1]}"
        log(f"TCP_ACCEPT peer={peer}")
        # Bound the handshake so a client that opens TCP but never sends a
        # TLS ClientHello cannot leave an unobservable handler blocked forever.
        self.request.settimeout(6)
        try:
            log(f"TLS_HANDSHAKE_BEGIN peer={peer}")
            # Peek without consuming bytes so the next TLS layer receives the
            # original ClientHello. This separates TCP-only connects from a
            # client that actually starts the TLS handshake.
            first_byte = self.request.recv(1, socket.MSG_PEEK)
            if not first_byte:
                log(f"TLS_HANDSHAKE_EOF peer={peer} before-client-hello")
                return
            log(f"TLS_HANDSHAKE_FIRST_BYTE peer={peer} hex={first_byte.hex()}")
            tls = CONTEXT.wrap_socket(self.request, server_side=True)
            tls.settimeout(6)
            log(f"TLS_ACCEPT peer={peer} handshake-complete")
            while True:
                size = struct.unpack("!H", read_exact(tls, 2))[0]
                if size < 12 or size > 65535:
                    raise ValueError("invalid DNS frame size")
                packet = read_exact(tls, size)
                response = answer(packet)
                tls.sendall(struct.pack("!H", len(response)) + response)
        except ssl.SSLError as exc:
            log(f"TLS_REJECT peer={peer} {type(exc).__name__}: {exc}")
            return
        except socket.timeout as exc:
            phase = "TLS_HANDSHAKE_TIMEOUT" if tls is None else "TLS_SESSION_TIMEOUT"
            log(f"{phase} peer={peer} {type(exc).__name__}: {exc}")
            return
        except (ConnectionError, OSError) as exc:
            phase = "TLS_HANDSHAKE_IO_ERROR" if tls is None else "TLS_PEER_CLOSED_WITHOUT_DNS"
            log(f"{phase} peer={peer} {type(exc).__name__}: {exc}")
            return
        except Exception as exc:
            log(f"ERROR {type(exc).__name__}: {exc}")
        finally:
            if tls is not None:
                try: tls.close()
                except OSError: pass

class Server(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True

CONTEXT = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
CONTEXT.minimum_version = ssl.TLSVersion.TLSv1_2
CONTEXT.load_cert_chain(CERT, KEY)
with Server(("127.0.0.1", PORT), Handler) as server:
    log(f"READY 127.0.0.1:{PORT}")
    server.serve_forever()
