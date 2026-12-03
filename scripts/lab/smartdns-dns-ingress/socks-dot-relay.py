#!/usr/bin/env python3
"""Successful SOCKS5 CONNECT relay to an isolated local DoT endpoint."""
import select
import socket
import socketserver
import struct
import sys
import threading

LISTEN_PORT, LABEL, TARGET_PORT, LOG = int(sys.argv[1]), sys.argv[2], int(sys.argv[3]), sys.argv[4]
LOCK = threading.Lock()

def log(message):
    with LOCK, open(LOG, "a", encoding="utf-8") as stream:
        stream.write(f"{LABEL} {message}\n")
        stream.flush()

def read_exact(sock, size):
    data = bytearray()
    while len(data) < size:
        chunk = sock.recv(size - len(data))
        if not chunk:
            raise ConnectionError("peer closed")
        data.extend(chunk)
    return bytes(data)

class Handler(socketserver.BaseRequestHandler):
    def handle(self):
        client = self.request
        upstream = None
        peer = f"{self.client_address[0]}:{self.client_address[1]}"
        log(f"TCP_ACCEPT peer={peer}")
        try:
            version, count = read_exact(client, 2)
            if version != 5:
                return
            methods = read_exact(client, count)
            log(f"SOCKS_GREETING peer={peer} methods={methods.hex()}")
            if 0 not in methods:
                client.sendall(b"\x05\xff")
                return
            client.sendall(b"\x05\x00")
            version, command, reserved, atyp = read_exact(client, 4)
            if version != 5 or command != 1:
                client.sendall(b"\x05\x07\x00\x01\x00\x00\x00\x00\x00\x00")
                return
            if atyp == 1:
                host = socket.inet_ntop(socket.AF_INET, read_exact(client, 4))
            elif atyp == 3:
                length = read_exact(client, 1)[0]
                host = read_exact(client, length).decode("ascii", "replace")
            elif atyp == 4:
                host = socket.inet_ntop(socket.AF_INET6, read_exact(client, 16))
            else:
                return
            port = struct.unpack("!H", read_exact(client, 2))[0]
            log(f"SOCKS_REQUEST peer={peer} command={command} target={host}:{port}")
            if port != 853:
                client.sendall(b"\x05\x02\x00\x01\x00\x00\x00\x00\x00\x00")
                log(f"REJECT {host}:{port}")
                return
            try:
                upstream = socket.create_connection(("127.0.0.1", TARGET_PORT), timeout=3)
            except OSError as exc:
                log(f"UPSTREAM_CONNECT_FAILED peer={peer} target=127.0.0.1:{TARGET_PORT} error={type(exc).__name__}: {exc}")
                client.sendall(b"\\x05\\x05\\x00\\x01\\x00\\x00\\x00\\x00\\x00\\x00")
                return
            client.sendall(b"\x05\x00\x00\x01\x7f\x00\x00\x01\x00\x00")
            client.settimeout(None)
            upstream.settimeout(None)
            log(f"CONNECT {host}:{port} -> 127.0.0.1:{TARGET_PORT}")
            sockets = [client, upstream]
            while True:
                readable, _, exceptional = select.select(sockets, [], sockets, 30)
                if exceptional or not readable:
                    break
                for source in readable:
                    data = source.recv(65536)
                    if not data:
                        return
                    target = upstream if source is client else client
                    target.sendall(data)
        except (ConnectionError, OSError, ValueError) as exc:
            log(f"HANDSHAKE_OR_RELAY_ERROR peer={peer} {type(exc).__name__}: {exc}")
        finally:
            if upstream is not None:
                try: upstream.close()
                except OSError: pass

class Server(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True

with Server(("127.0.0.1", LISTEN_PORT), Handler) as server:
    log(f"READY 127.0.0.1:{LISTEN_PORT}")
    server.serve_forever()
