import importlib.util
from pathlib import Path
import socket
import struct
import unittest

MODULE_PATH = Path(__file__).with_name("dns-wire-query.py")
SPEC = importlib.util.spec_from_file_location("dns_wire_query", MODULE_PATH)
if SPEC is None or SPEC.loader is None:
    raise RuntimeError("cannot load DNS wire probe module")
dns_wire_query = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(dns_wire_query)
build_query = dns_wire_query.build_query
parse_response = dns_wire_query.parse_response
decode_name = dns_wire_query.decode_name


def make_response(query, *, flags=0x8180, answer_type=None, answer=b""):
    txid = struct.unpack_from("!H", query)[0]
    qd = query[12:]
    answers = b""
    count = 0
    if answer_type is not None:
        answers = b"\xc0\x0c" + struct.pack("!HHIH", answer_type, 1, 60, len(answer)) + answer
        count = 1
    return struct.pack("!HHHHHH", txid, flags, 1, count, 0, 0) + qd + answers


class DNSWireQueryTests(unittest.TestCase):
    def test_encode_decode_and_ipv4_answer(self):
        query = build_query("Example.Test", "A", 0x1234)
        response = make_response(query, answer_type=1, answer=socket.inet_aton("192.0.2.10"))
        parsed = parse_response(response, 0x1234, "example.test", "A")
        self.assertEqual(parsed["rcode"], 0)
        self.assertEqual(parsed["answers"][0]["address"], "192.0.2.10")

    def test_ipv6_answer_family_is_validated(self):
        query = build_query("v6.example.test", "AAAA", 0x4321)
        response = make_response(query, answer_type=28, answer=socket.inet_pton(socket.AF_INET6, "2001:db8::10"))
        parsed = parse_response(response, 0x4321, "v6.example.test", "AAAA")
        self.assertEqual(parsed["answers"][0]["type"], "AAAA")
        self.assertEqual(parsed["answers"][0]["address"], "2001:db8::10")

    def test_servfail_without_answers_is_valid(self):
        query = build_query("down.example.test", "AAAA", 7)
        response = make_response(query, flags=0x8182)
        parsed = parse_response(response, 7, "down.example.test", "AAAA")
        self.assertEqual(parsed["rcode"], 2)
        self.assertEqual(parsed["answers"], [])

    def test_wrong_transaction_id_rejected(self):
        query = build_query("example.test", "A", 1)
        with self.assertRaisesRegex(ValueError, "transaction ID"):
            parse_response(make_response(query), 2, "example.test", "A")

    def test_query_packet_not_response_rejected(self):
        query = build_query("example.test", "A", 1)
        with self.assertRaisesRegex(ValueError, "QR=0"):
            parse_response(query, 1, "example.test", "A")

    def test_wrong_question_type_rejected(self):
        query = build_query("example.test", "A", 1)
        response = make_response(query)
        with self.assertRaisesRegex(ValueError, "echoed question"):
            parse_response(response, 1, "example.test", "AAAA")

    def test_truncated_response_rejected(self):
        query = build_query("example.test", "A", 1)
        with self.assertRaisesRegex(ValueError, "shorter than header"):
            parse_response(b"\x00" * 5, 1, "example.test", "A")

    def test_cyclic_compression_pointer_rejected(self):
        with self.assertRaisesRegex(ValueError, "cyclic"):
            decode_name(b"\xc0\x00", 0)

    def test_truncated_tcp_frame_reader(self):
        left, right = socket.socketpair()
        try:
            right.sendall(b"\x00\x05")
            right.close()
            with self.assertRaisesRegex(ValueError, "closed"):
                dns_wire_query._recv_exact(left, 5)
        finally:
            left.close()


if __name__ == "__main__":
    unittest.main()
