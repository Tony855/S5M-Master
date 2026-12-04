#!/usr/bin/env python3
"""Exercise trusted DoT TLS and certificate/hostname rejection controls.

This validates the TLS trust contract using Python's OpenSSL-backed client.
It is not a substitute for a SmartDNS-daemon negative-control query.
"""
import socket
import ssl
import sys

HOST, PORT, CA_FILE = sys.argv[1], int(sys.argv[2]), sys.argv[3]
TIMEOUT = 3

def handshake(context, server_name):
    with socket.create_connection((HOST, PORT), timeout=TIMEOUT) as raw:
        with context.wrap_socket(raw, server_hostname=server_name):
            return True

trusted = ssl.create_default_context(cafile=CA_FILE)
trusted.check_hostname = True
trusted.verify_mode = ssl.CERT_REQUIRED
handshake(trusted, "cloudflare-dns.com")
print("PASS: trusted CA and matching hostname accepted")

try:
    handshake(trusted, "wrong-hostname.invalid")
except ssl.SSLCertVerificationError:
    print("PASS: hostname mismatch rejected")
else:
    raise SystemExit("FAIL: hostname mismatch was accepted")

untrusted = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
untrusted.check_hostname = True
untrusted.verify_mode = ssl.CERT_REQUIRED
try:
    handshake(untrusted, "cloudflare-dns.com")
except ssl.SSLCertVerificationError:
    print("PASS: untrusted certificate chain rejected")
else:
    raise SystemExit("FAIL: untrusted certificate chain was accepted")
