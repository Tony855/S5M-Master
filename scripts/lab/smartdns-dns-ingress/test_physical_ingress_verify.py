import importlib.util
import json
import pathlib
import struct
import sys
import tempfile
import unittest
from types import SimpleNamespace
from unittest import mock

HERE = pathlib.Path(__file__).resolve().parent
SPEC = importlib.util.spec_from_file_location("physical_ingress_verify", HERE / "physical-ingress-verify.py")
VERIFY = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(VERIFY)


def ipv4_udp(src, dst, sport, dport, payload):
    udp = struct.pack("!HHHH", sport, dport, 8 + len(payload), 0) + payload
    total = 20 + len(udp)
    ip = struct.pack("!BBHHHBBH4s4s", 0x45, 0, total, 1, 0, 64, 17, 0,
                     bytes(map(int, src.split("."))), bytes(map(int, dst.split("."))))
    return ip + udp


def ethernet(ip_packet):
    return b"\x00" * 12 + struct.pack("!H", 0x0800) + ip_packet


def sll2(ip_packet, protocol=0x0800):
    header = struct.pack("!HHI HBB8s", protocol, 0, 2, 1, 0, 6, b"\x00" * 8)
    return header + ip_packet


def pcap(linktype, frames):
    data = b"\xd4\xc3\xb2\xa1" + struct.pack("<HHIIII", 2, 4, 0, 0, 65535, linktype)
    for frame in frames:
        data += struct.pack("<IIII", 1, 0, len(frame), len(frame)) + frame
    return data


def ipv6_udp(src, dst, sport, dport, payload, hop_by_hop=False):
    udp = struct.pack("!HHHH", sport, dport, 8 + len(payload), 0) + payload
    next_header = 0 if hop_by_hop else 17
    ip = struct.pack("!IHBB16s16s", 6 << 28, len(udp) + (8 if hop_by_hop else 0),
                     next_header, 64, VERIFY.ipaddress.ip_address(src).packed,
                     VERIFY.ipaddress.ip_address(dst).packed)
    if hop_by_hop:
        ip += struct.pack("!BB6s", 17, 0, b"\\x00" * 6)
    return ip + udp


def ipv6_tcp(src, dst, sport, dport, seq, ack, flags=0x02, payload=b""):
    tcp = struct.pack("!HHIIHHHH", sport, dport, seq, ack, (5 << 12) | flags, 65535, 0, 0) + payload
    ip = struct.pack("!IHBB16s16s", 6 << 28, len(tcp), 6, 64,
                     VERIFY.ipaddress.ip_address(src).packed,
                     VERIFY.ipaddress.ip_address(dst).packed)
    return ip + tcp


def ethernet_ipv6(ip_packet):
    return b"\\x00" * 12 + struct.pack("!H", 0x86DD) + ip_packet


class PhysicalIngressVerifierTests(unittest.TestCase):
    def test_reads_ethernet_udp_probe_tuple_and_marker(self):
        marker = b"S5M-INGRESS-PROBE:0123456789abcdef01234567"
        frame = ethernet(ipv4_udp("192.168.50.10", "172.31.0.10", 42000, 6055, marker))
        with tempfile.TemporaryDirectory() as td:
            path = pathlib.Path(td) / "host.pcap"
            path.write_bytes(pcap(1, [frame]))
            packets = VERIFY.pcap_packets(path, require_root=False)
        self.assertEqual(len(packets), 1)
        packet = packets[0]
        self.assertEqual((packet["src"], packet["dst"], packet["sport"], packet["dport"], packet["proto"]),
                         ("192.168.50.10", "172.31.0.10", 42000, 6055, "udp"))
        self.assertIn(marker, packet["payload"])
        self.assertEqual(packet["timestamp"], 1.0)

    def test_reads_linux_sll2_tcp_syn(self):
        tcp = struct.pack("!HHIIHHHH", 43000, 6055, 123, 0, (5 << 12) | 0x02, 65535, 0, 0)
        total = 20 + len(tcp)
        ip = struct.pack("!BBHHHBBH4s4s", 0x45, 0, total, 2, 0, 64, 6, 0,
                         bytes((192, 168, 50, 20)), bytes((172, 31, 0, 10))) + tcp
        with tempfile.TemporaryDirectory() as td:
            path = pathlib.Path(td) / "container.pcap"
            path.write_bytes(pcap(276, [sll2(ip)]))
            packets = VERIFY.pcap_packets(path, require_root=False)
        self.assertEqual(len(packets), 1)
        self.assertEqual(packets[0]["proto"], "tcp")
        self.assertEqual(packets[0]["flags"] & 0x02, 0x02)
        self.assertEqual(packets[0]["dport"], 6055)
        self.assertEqual(packets[0]["seq"], 123)
        self.assertEqual(packets[0]["ack"], 0)


    def test_reads_ethernet_ipv6_udp_probe_with_hop_by_hop_extension(self):
        marker = b"S5M-INGRESS-PROBE:ipv6-udp"
        frame = ethernet_ipv6(ipv6_udp(
            "2001:db8:50::10", "2001:db8:31::2", 42000, 6055, marker,
            hop_by_hop=True,
        ))
        with tempfile.TemporaryDirectory() as td:
            path = pathlib.Path(td) / "ipv6-udp.pcap"
            path.write_bytes(pcap(1, [frame]))
            packets = VERIFY.pcap_packets(path, require_root=False)
        self.assertEqual(len(packets), 1)
        packet = packets[0]
        self.assertEqual(
            (packet["src"], packet["dst"], packet["sport"], packet["dport"], packet["proto"]),
            ("2001:db8:50::10", "2001:db8:31::2", 42000, 6055, "udp"),
        )
        self.assertEqual(packet["payload"], marker)

    def test_reads_ethernet_ipv6_tcp_syn_and_sequence(self):
        frame = ethernet_ipv6(ipv6_tcp(
            "2001:db8:50::20", "2001:db8:31::2", 43000, 6055, 12345, 0,
        ))
        with tempfile.TemporaryDirectory() as td:
            path = pathlib.Path(td) / "ipv6-tcp.pcap"
            path.write_bytes(pcap(1, [frame]))
            packets = VERIFY.pcap_packets(path, require_root=False)
        self.assertEqual(len(packets), 1)
        packet = packets[0]
        self.assertEqual((packet["src"], packet["dst"]), ("2001:db8:50::20", "2001:db8:31::2"))
        self.assertEqual((packet["sport"], packet["dport"], packet["proto"]), (43000, 6055, "tcp"))
        self.assertEqual((packet["seq"], packet["ack"]), (12345, 0))
        self.assertEqual(packet["flags"] & 0x02, 0x02)

    def test_rejects_invalid_pcap_timestamp_fraction(self):
        frame = ethernet(ipv4_udp("192.168.50.10", "172.31.0.10", 42000, 6055, b"probe"))
        data = bytearray(pcap(1, [frame]))
        data[24:28] = struct.pack("<I", 1)
        data[28:32] = struct.pack("<I", 1_000_000)
        with tempfile.TemporaryDirectory() as td:
            path = pathlib.Path(td) / "bad-time.pcap"
            path.write_bytes(data)
            with self.assertRaisesRegex(ValueError, "timestamp fraction"):
                VERIFY.pcap_packets(path, require_root=False)

    def test_packet_correlation_requires_same_udp_payload_and_close_timestamps(self):
        key=("192.168.50.10",42000,"172.31.0.10",6055,"udp")
        packet={"src":key[0],"sport":key[1],"dst":key[2],"dport":key[3],"proto":"udp",
            "payload":b"S5M-INGRESS-PROBE:nonce","timestamp":10.0}
        VERIFY.correlate_probe_packets([packet],[dict(packet)],key,"udp",b"S5M-INGRESS-PROBE:nonce","sent",9,11)
        altered=dict(packet); altered["payload"]=b"S5M-INGRESS-PROBE:nonce-but-altered"
        with self.assertRaisesRegex(ValueError,"payload differs"):
            VERIFY.correlate_probe_packets([packet],[altered],key,"udp",b"S5M-INGRESS-PROBE:nonce","sent",9,11)
        late=dict(packet); late["timestamp"]=20
        with self.assertRaisesRegex(ValueError,"timestamps"):
            VERIFY.correlate_probe_packets([packet],[late],key,"udp",b"S5M-INGRESS-PROBE:nonce","sent",9,21)

    def test_packet_correlation_requires_same_tcp_sequence_and_probe_marker(self):
        key=("192.168.50.10",42000,"172.31.0.10",6055,"tcp")
        packet={"src":key[0],"sport":key[1],"dst":key[2],"dport":key[3],"proto":"tcp",
            "payload":b"S5M-INGRESS-PROBE:nonce","timestamp":10.0,"flags":0x18,"seq":100,"ack":200}
        VERIFY.correlate_probe_packets([packet],[dict(packet)],key,"tcp",b"S5M-INGRESS-PROBE:nonce","connected",9,11)
        altered=dict(packet); altered["seq"]=101
        with self.assertRaisesRegex(ValueError,"sequence tuple"):
            VERIFY.correlate_probe_packets([packet],[altered],key,"tcp",b"S5M-INGRESS-PROBE:nonce","connected",9,11)
        syn=dict(packet); syn["payload"]=b""; syn["flags"]=0x02
        VERIFY.correlate_probe_packets([syn],[dict(syn)],key,"tcp",b"S5M-INGRESS-PROBE:nonce","connection-refused",9,11)

    def test_each_cidr_requires_one_same_source_for_udp_and_tcp(self):
        complete = {
            "192.168.50.0/24": {
                "192.168.50.10": {"udp", "tcp"},
                "192.168.50.11": {"udp"},
            },
            "2001:db8:50::/64": {
                "2001:db8:50::10": {"udp", "tcp"},
            },
        }
        self.assertEqual(VERIFY.complete_sources_by_cidr(complete), {
            "192.168.50.0/24": ["192.168.50.10"],
            "2001:db8:50::/64": ["2001:db8:50::10"],
        })

        split_sources = {
            "192.168.50.0/24": {
                "192.168.50.10": {"udp"},
                "192.168.50.11": {"tcp"},
            },
        }
        self.assertEqual(VERIFY.complete_sources_by_cidr(split_sources), {
            "192.168.50.0/24": [],
        })

    def test_capture_requires_unchanged_stable_host_interface_addresses(self):
        manifest = {
            "host_interface_addresses": ["192.168.1.2"],
            "host_interface_ifindex": 7,
            "host_interface_mac": "02:00:00:00:00:01",
        }
        cfg = {"interface": "eth1", "networks": [VERIFY.ipaddress.ip_network("192.168.50.0/24")]}
        current = [{"ifname": "eth1", "ifindex": 7, "address": "02:00:00:00:00:01",
            "flags": ["UP", "LOWER_UP"], "addr_info": [
            {"family": "inet", "local": "192.168.1.2", "scope": "global"},
            {"family": "inet", "local": "192.168.1.3", "scope": "global", "flags": ["temporary"]},
        ]}]
        with mock.patch.object(VERIFY.subprocess, "run", return_value=SimpleNamespace(stdout=json.dumps(current))):
            VERIFY.validate_capture_host_interface(manifest, cfg)
        current[0]["addr_info"][0]["local"] = "192.168.1.9"
        with mock.patch.object(VERIFY.subprocess, "run", return_value=SimpleNamespace(stdout=json.dumps(current))):
            with self.assertRaisesRegex(ValueError, "identity or stable global addresses changed"):
                VERIFY.validate_capture_host_interface(manifest, cfg)
        current[0]["addr_info"][0]["local"] = "192.168.1.2"
        current[0]["address"] = "02:00:00:00:00:02"
        with mock.patch.object(VERIFY.subprocess, "run", return_value=SimpleNamespace(stdout=json.dumps(current))):
            with self.assertRaisesRegex(ValueError, "identity or stable global addresses changed"):
                VERIFY.validate_capture_host_interface(manifest, cfg)
        current[0]["address"] = "02:00:00:00:00:01"
        current[0]["ifindex"] = 8
        with mock.patch.object(VERIFY.subprocess, "run", return_value=SimpleNamespace(stdout=json.dumps(current))):
            with self.assertRaisesRegex(ValueError, "identity or stable global addresses changed"):
                VERIFY.validate_capture_host_interface(manifest, cfg)

    def test_capture_must_match_current_container_id_pid_and_ingress_ip(self):
        manifest={"container":"s5m-agent","container_id":"a"*64,"network":"ingress","network_id":"b"*64,"container_pid":123,"container_started_at":"2026-11-20T02:00:00.000000000Z"}
        cfg={"interface":"eth1","addresses":[VERIFY.ipaddress.ip_address("172.31.0.10")]}
        inspected={"Id":"a"*64,"Name":"/s5m-agent","State":{"Running":True,"Pid":123,"StartedAt":"2026-11-20T02:00:00.000000000Z"},
            "HostConfig":{"Privileged":False,"CapAdd":["NET_ADMIN"]},
            "Mounts":[{"Type":"bind","Source":"/run/s5m-agent-ingress","Destination":"/run/s5m-agent-ingress","Mode":"ro","RW":False}],
            "NetworkSettings":{"Networks":{"ingress":{"NetworkID":"b"*64,"IPAddress":"172.31.0.10","GlobalIPv6Address":""}}}}
        network={"Id":"b"*64,"Name":"ingress","Driver":"bridge","Scope":"local","Internal":False,
            "Attachable":False,"Ingress":False,"EnableIPv6":False,"Labels":{"com.s5m.managed":"s5m-agent-dns-ingress"},
            "Options":{"com.docker.network.bridge.gateway_mode_ipv4":"routed","com.docker.network.bridge.trusted_host_interfaces":"eth1"},
            "IPAM":{"Config":[{"Subnet":"172.31.0.0/24","Gateway":"172.31.0.1"}]},
            "Containers":{"a"*64:{"Name":"s5m-agent","IPv4Address":"172.31.0.10/24","IPv6Address":""}}}
        with mock.patch.object(VERIFY.subprocess,"run",side_effect=[
            SimpleNamespace(stdout=json.dumps([inspected])),SimpleNamespace(stdout=json.dumps([network]))
        ]):
            VERIFY.validate_capture_container(manifest,cfg)
        inspected["Mounts"][0]["RW"] = True
        with mock.patch.object(VERIFY.subprocess,"run",return_value=SimpleNamespace(stdout=json.dumps([inspected]))):
            with self.assertRaisesRegex(ValueError,"read-only bind mount"):
                VERIFY.validate_capture_container(manifest,cfg)
        inspected["Mounts"][0]["RW"] = False
        inspected["Id"]="c"*64
        with mock.patch.object(VERIFY.subprocess,"run",return_value=SimpleNamespace(stdout=json.dumps([inspected]))):
            with self.assertRaisesRegex(ValueError,"container ID"):
                VERIFY.validate_capture_container(manifest,cfg)

    def test_capture_rejects_restarted_container_or_missing_ingress_address(self):
        manifest={"container":"s5m-agent","container_id":"a"*64,"network":"ingress","network_id":"b"*64,"container_pid":123,"container_started_at":"2026-11-20T02:00:00.000000000Z"}
        cfg={"interface":"eth1","addresses":[VERIFY.ipaddress.ip_address("172.31.0.10")]}
        inspected={"Id":"a"*64,"Name":"/s5m-agent","State":{"Running":True,"Pid":124,"StartedAt":"2026-11-20T02:10:00.000000000Z"},
            "HostConfig":{"Privileged":False,"CapAdd":["NET_ADMIN"]},
            "Mounts":[{"Type":"bind","Source":"/run/s5m-agent-ingress","Destination":"/run/s5m-agent-ingress","Mode":"ro","RW":False}],
            "NetworkSettings":{"Networks":{"bridge":{"IPAddress":"172.17.0.2","GlobalIPv6Address":""}}}}
        fake=SimpleNamespace(stdout=json.dumps([inspected]))
        with mock.patch.object(VERIFY.subprocess,"run",return_value=fake):
            with self.assertRaisesRegex(ValueError,"restarted"):
                VERIFY.validate_capture_container(manifest,cfg)
        inspected["State"]["Pid"]=123
        fake=SimpleNamespace(stdout=json.dumps([inspected]))
        with mock.patch.object(VERIFY.subprocess,"run",return_value=fake):
            with self.assertRaisesRegex(ValueError,"restarted"):
                VERIFY.validate_capture_container(manifest,cfg)
        inspected["State"]["StartedAt"]=manifest["container_started_at"]
        fake=SimpleNamespace(stdout=json.dumps([inspected]))
        with mock.patch.object(VERIFY.subprocess,"run",return_value=fake):
            with self.assertRaisesRegex(ValueError,"not attached"):
                VERIFY.validate_capture_container(manifest,cfg)

    def test_rejects_truncated_capture(self):
        with tempfile.TemporaryDirectory() as td:
            path = pathlib.Path(td) / "bad.pcap"
            path.write_bytes(b"\xd4\xc3\xb2\xa1" + b"\x00" * 8)
            with self.assertRaisesRegex(ValueError, "truncated pcap global header"):
                VERIFY.pcap_packets(path, require_root=False)




    def test_evidence_signature_covers_all_attestation_claims(self):
        key = bytes.fromhex("12" * 32)
        evidence = {"version": 1, "source_ip_preserved": True, "udp_ready": True, "tcp_ready": True}
        signature = VERIFY.physical_evidence_signature(evidence, key)
        evidence["evidence_hmac_sha256"] = signature
        self.assertEqual(VERIFY.physical_evidence_signature(evidence, key), signature)
        evidence["source_ip_preserved"] = False
        self.assertNotEqual(VERIFY.physical_evidence_signature(evidence, key), signature)


if __name__ == "__main__":
    unittest.main()

