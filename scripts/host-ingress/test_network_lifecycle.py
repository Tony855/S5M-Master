import importlib.util, json, os, tempfile, unittest
from contextlib import nullcontext
from pathlib import Path
from unittest.mock import patch

MODULE = Path(__file__).with_name("network-lifecycle.py")
spec = importlib.util.spec_from_file_location("network_lifecycle", MODULE)
nl = importlib.util.module_from_spec(spec)
spec.loader.exec_module(nl)

def valid_config():
    return {
        "version": 1, "network": "s5m-agent-ingress", "container": "s5m-agent",
        "interface": "eth1",
        "ipv4_subnet": "172.31.10.0/24", "ipv4_gateway": "172.31.10.1", "ipv4_address": "172.31.10.2",
        "ipv6_subnet": "2001:db8:31::/64", "ipv6_gateway": "2001:db8:31::1", "ipv6_address": "2001:db8:31::2",
        "client_cidrs": ["192.168.50.0/24", "2001:db8:50::/64"],
    }


def valid_network_flags():
    return {
        "Scope": "local", "Internal": False, "Attachable": False,
        "Ingress": False, "EnableIPv6": True,
    }


class ConfigTests(unittest.TestCase):
    def write(self, cfg, mode=0o600):
        td=tempfile.TemporaryDirectory()
        self.addCleanup(td.cleanup)
        p=Path(td.name)/"network.json"
        p.write_text(json.dumps(cfg))
        os.chmod(p,mode)
        return p

    def test_valid_dual_stack_config(self):
        cfg=nl.read_config(self.write(valid_config()), require_root=False)
        self.assertEqual(set(cfg["_networks"]),{4,6})

    def test_firewall_contract_must_match_exactly(self):
        td=tempfile.TemporaryDirectory(); self.addCleanup(td.cleanup)
        path=Path(td.name)/"firewall.json"
        firewall={"version":1,"interface":"eth1","ipv4_address":"172.31.10.2","ipv6_address":"2001:db8:31::2","client_cidrs":["192.168.50.0/24","2001:db8:50::/64"]}
        path.write_text(json.dumps(firewall)); os.chmod(path,0o600)
        cfg=nl.read_config(self.write(valid_config()),require_root=False)
        nl.validate_firewall_contract(cfg,path,require_root=False)
        firewall["ipv4_address"]="172.31.10.99"
        path.write_text(json.dumps(firewall)); os.chmod(path,0o600)
        with self.assertRaises(nl.LifecycleError): nl.validate_firewall_contract(cfg,path)

    def test_duplicate_json_members_rejected_in_network_and_firewall_contracts(self):
        td=tempfile.TemporaryDirectory(); self.addCleanup(td.cleanup)
        network_path=Path(td.name)/"network.json"
        network_path.write_text('{"version":1,"version":1}')
        os.chmod(network_path,0o600)
        with self.assertRaises(nl.LifecycleError):
            nl.read_config(network_path,require_root=False)

        firewall_path=Path(td.name)/"firewall.json"
        firewall_path.write_text('{"version":1,"interface":"eth1","ipv4_address":"172.31.10.2","ipv4_address":"172.31.10.99","ipv6_address":"2001:db8:31::2","client_cidrs":["192.168.50.0/24","2001:db8:50::/64"]}')
        os.chmod(firewall_path,0o600)
        cfg=nl.read_config(self.write(valid_config()),require_root=False)
        with self.assertRaises(nl.LifecycleError):
            nl.validate_firewall_contract(cfg,firewall_path,require_root=False)

    def test_unknown_key_rejected(self):
        cfg=valid_config(); cfg["extra"]=True
        with self.assertRaises(nl.LifecycleError): nl.read_config(self.write(cfg), require_root=False)

    def test_world_readable_config_rejected(self):
        with self.assertRaises(nl.LifecycleError): nl.read_config(self.write(valid_config(),0o644), require_root=False)

    def test_noncanonical_or_overlapping_subnet_rejected(self):
        cfg=valid_config(); cfg["ipv4_subnet"]="172.31.10.1/24"
        with self.assertRaises(nl.LifecycleError): nl.read_config(self.write(cfg), require_root=False)

    def test_gateway_address_collision_rejected(self):
        cfg=valid_config(); cfg["ipv4_address"]=cfg["ipv4_gateway"]
        with self.assertRaises(nl.LifecycleError): nl.read_config(self.write(cfg),require_root=False)

    def test_partial_ipv6_config_rejected(self):
        cfg=valid_config(); cfg["ipv6_gateway"]=None
        with self.assertRaises(nl.LifecycleError): nl.read_config(self.write(cfg))

class NetworkSafetyTests(unittest.TestCase):
    def test_dual_stack_provision_still_requires_live_firewall_before_mutation(self):
        cfg=self.write_config()
        firewall=Path("/tmp/firewall.json")
        with patch.object(nl,"host_ingress_lock",return_value=nullcontext()):
            with patch.object(nl,"verify_live_firewall") as verify:
                with patch.object(nl,"_provision_locked") as provision:
                    nl.provision(cfg,firewall)
                    verify.assert_called_once_with(firewall)
                    provision.assert_called_once_with(cfg, None)

    def test_provision_refuses_to_attach_before_live_firewall_verification(self):
        cfg=self.write_config()
        cfg["_networks"].pop(6)
        with patch.object(nl,"host_ingress_lock",return_value=nullcontext()):
            with patch.object(nl,"verify_live_firewall",side_effect=nl.LifecycleError("firewall not ready")) as verify:
                with patch.object(nl,"run") as command:
                    with self.assertRaises(nl.LifecycleError):
                        nl.provision(cfg,Path("/tmp/firewall.json"))
                    verify.assert_called_once_with(Path("/tmp/firewall.json"))
                    command.assert_not_called()

    def test_dns_port_bindings_are_loopback_only(self):
        cfg=self.write_config()
        cfg["_networks"].pop(6)
        container={"NetworkSettings":{"Networks":{},"Ports":{
            "6055/udp":[{"HostIp":"127.0.0.1","HostPort":"32768"}],
            "6055/tcp":[{"HostIp":"127.0.0.1","HostPort":"32769"}]}}}
        nl.validate_dns_port_bindings(container,cfg)
        container["NetworkSettings"]["Ports"]["6055/udp"][0]["HostIp"]="0.0.0.0"
        with self.assertRaises(nl.LifecycleError): nl.validate_dns_port_bindings(container,cfg)

    def test_routed_ipv4_mapping_has_no_public_host_port(self):
        cfg=self.write_config(); cfg["_networks"].pop(6)
        container={"NetworkSettings":{"Networks":{cfg["network"]:{"IPAddress":"172.31.10.2"}},
            "Ports":{"6055/udp":[{"HostIp":"127.0.0.1","HostPort":"32768"},{"HostIp":"0.0.0.0","HostPort":""}],
                     "6055/tcp":[{"HostIp":"127.0.0.1","HostPort":"32769"},{"HostIp":"0.0.0.0","HostPort":""}]}}}
        nl.validate_dns_port_bindings(container,cfg)
        container["NetworkSettings"]["Ports"]["6055/udp"][1]["HostPort"]="32770"
        with self.assertRaises(nl.LifecycleError): nl.validate_dns_port_bindings(container,cfg)

    def test_dual_stack_loopback_mappings_are_required_before_attach(self):
        cfg=self.write_config()
        container={"NetworkSettings":{"Networks":{},"Ports":{}}}
        for proto in ("udp","tcp"):
            container["NetworkSettings"]["Ports"][f"6055/{proto}"]=[
                {"HostIp":"127.0.0.1","HostPort":"32768"},
                {"HostIp":"::1","HostPort":"32768"}]
        nl.validate_dns_port_bindings(container,cfg)
        container["NetworkSettings"]["Ports"]["6055/tcp"][1]={"HostIp":"::","HostPort":"32770"}
        with self.assertRaises(nl.LifecycleError): nl.validate_dns_port_bindings(container,cfg)

    def test_dual_stack_routed_mappings_have_no_public_host_port_after_attach(self):
        cfg=self.write_config()
        container={"NetworkSettings":{"Networks":{},"Ports":{}}}
        for proto in ("udp","tcp"):
            container["NetworkSettings"]["Ports"][f"6055/{proto}"]=[
                {"HostIp":"127.0.0.1","HostPort":"32768"},
                {"HostIp":"::1","HostPort":"32768"},
                {"HostIp":"0.0.0.0","HostPort":""},
                {"HostIp":"::","HostPort":""}]
        container["NetworkSettings"]["Networks"][cfg["network"]]={"IPAddress":"172.31.10.2","GlobalIPv6Address":"2001:db8:31::2"}
        nl.validate_dns_port_bindings(container,cfg)
        container["NetworkSettings"]["Ports"]["6055/tcp"][3]["HostPort"]="32770"
        with self.assertRaises(nl.LifecycleError): nl.validate_dns_port_bindings(container,cfg)

    def test_host_next_hop_requires_global_address_for_each_family(self):
        cfg=self.write_config()
        fake={"stdout":json.dumps([{"addr_info":[
            {"family":"inet","scope":"global","local":"192.168.50.2"},
            {"family":"inet","scope":"global","local":"192.168.50.3","flags":["deprecated"]},
            {"family":"inet6","scope":"global","local":"2001:db8:50::2"},
            {"family":"inet6","scope":"global","local":"2001:db8:50::99","flags":["temporary"]},
            {"family":"inet6","scope":"link","local":"fe80::1"}]}]),"returncode":0}
        with patch.object(nl,"run",return_value=type("Result",(),fake)()):
            self.assertEqual(nl.host_next_hops(cfg),{4:"192.168.50.2",6:"2001:db8:50::2"})
        cfg["_networks"].pop(6)
        fake["stdout"]=json.dumps([{"addr_info":[{"family":"inet","scope":"global","local":"192.168.50.2"}]}])
        with patch.object(nl,"run",return_value=type("Result",(),fake)()):
            self.assertEqual(nl.host_next_hops(cfg),{4:"192.168.50.2"})

    def test_routeros_static_route_command_targets_docker_ingress_subnet(self):
        self.assertEqual(nl.routeros_v7_route("172.31.10.0/24","192.168.1.2"),
            '/ip route add dst-address=172.31.10.0/24 gateway=192.168.1.2 comment="S5M-Agent DNS ingress"')
        self.assertEqual(nl.routeros_v7_route("fd00:172:31::/64","fd00:192:168::2"),
            '/ipv6 route add dst-address=fd00:172:31::/64 gateway=fd00:192:168::2 comment="S5M-Agent DNS ingress"')

    def test_single_default_route_must_use_exact_bridge_gateway_and_device(self):
        self.assertTrue(nl.preserves_single_default_route(["default via 172.17.0.1 dev eth0"], "172.17.0.1", "eth0"))
        self.assertTrue(nl.preserves_single_default_route(["default via 2001:db8:17::1 dev eth0"], "2001:db8:17::1", "eth0"))
        self.assertFalse(nl.preserves_single_default_route(["default via 172.17.0.1 dev eth1"], "172.17.0.1", "eth0"))
        self.assertFalse(nl.preserves_single_default_route(["default via 2001:db8:17::1 dev eth1"], "2001:db8:17::1", "eth0"))
        self.assertFalse(nl.preserves_single_default_route(["default via 172.17.0.10 dev eth0"], "172.17.0.1", "eth0"))
        self.assertFalse(nl.preserves_single_default_route(["default via 2001:db8:17::10 dev eth0"], "2001:db8:17::1", "eth0"))
        self.assertFalse(nl.preserves_single_default_route(["default via 172.17.0.1 dev eth0", "default via 172.31.10.1 dev eth1"], "172.17.0.1", "eth0"))
        self.assertFalse(nl.preserves_single_default_route(["default via 172.31.10.1 dev eth1"], "172.17.0.1", "eth0"))
        self.assertFalse(nl.preserves_single_default_route(["default dev eth0"], "172.17.0.1", "eth0"))
        self.assertFalse(nl.preserves_single_default_route(["default via 172.17.0.1 via 172.17.0.2 dev eth0"], "172.17.0.1", "eth0"))
        self.assertFalse(nl.preserves_single_default_route(["default via 172.17.0.1 dev eth0 dev eth1"], "172.17.0.1", "eth0"))
        self.assertFalse(nl.preserves_single_default_route(["unicast default via 172.17.0.1 dev eth0"], "172.17.0.1", "eth0"))

    def test_default_bridge_interface_is_resolved_from_exact_endpoint_addresses(self):
        bridge = {"IPAddress": "172.17.0.2", "GlobalIPv6Address": "2001:db8:17::2"}
        devices = [
            {"ifname": "lo", "flags": ["UP", "LOOPBACK"], "addr_info": [{"local": "127.0.0.1"}]},
            {"ifname": "eth0", "flags": ["UP", "BROADCAST"], "addr_info": [
                {"family": "inet", "local": "172.17.0.2"},
                {"family": "inet6", "local": "2001:db8:17::2"},
            ]},
            {"ifname": "eth1", "flags": ["UP", "BROADCAST"], "addr_info": [
                {"family": "inet", "local": "172.31.10.2"},
                {"family": "inet6", "local": "2001:db8:31::2"},
            ]},
        ]
        link_output = "\n".join([
            "1: lo: <LOOPBACK,UP,LOWER_UP> mtu 65536",
            "2: eth0@if42: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500",
            "3: eth1@if43: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500",
        ])
        # BusyBox/iproute2-compatible one-line output from the Alpine image.
        address_output = "\n".join([
            "1: lo inet 127.0.0.1/8 scope host lo",
            "2: eth0 inet 172.17.0.2/16 brd 172.17.255.255 scope global eth0",
            "2: eth0 inet6 2001:db8:17::2/64 scope global",
            "3: eth1 inet 172.31.10.2/24 scope global eth1",
            "3: eth1 inet6 2001:db8:31::2/64 scope global",
        ])
        result_link = type("Result", (), {"stdout": link_output})()
        result_addr = type("Result", (), {"stdout": address_output})()
        with patch.object(nl, "run", side_effect=[result_link, result_addr]) as command:
            self.assertEqual(nl.default_bridge_interfaces("s5m-agent", bridge, [4, 6]), {4: "eth0", 6: "eth0"})
        self.assertEqual(command.call_args_list[0].args[0], ["docker", "exec", "s5m-agent", "ip", "-o", "link", "show"])
        self.assertEqual(command.call_args_list[1].args[0], ["docker", "exec", "s5m-agent", "ip", "-o", "addr", "show"])

    def test_default_bridge_interface_rejects_ambiguous_or_missing_endpoint(self):
        bridge = {"IPAddress": "172.17.0.2", "GlobalIPv6Address": "2001:db8:17::2"}
        link_output = "\n".join([
            "2: eth0: <BROADCAST,MULTICAST,UP> mtu 1500",
            "3: eth1: <BROADCAST,MULTICAST,UP> mtu 1500",
            "4: eth2: <BROADCAST,MULTICAST,UP> mtu 1500",
        ])
        duplicate_addresses = "\n".join([
            "2: eth0 inet 172.17.0.2/16 scope global eth0",
            "3: eth1 inet 172.17.0.2/16 scope global eth1",
            "4: eth2 inet6 2001:db8:17::2/64 scope global",
        ])
        with patch.object(nl, "run", side_effect=[
            type("Result", (), {"stdout": link_output})(),
            type("Result", (), {"stdout": duplicate_addresses})(),
        ]):
            with self.assertRaises(nl.LifecycleError):
                nl.default_bridge_interfaces("s5m-agent", bridge, [4, 6])
        missing_addresses = "2: eth0 inet 172.17.0.3/16 scope global eth0"
        with patch.object(nl, "run", side_effect=[
            type("Result", (), {"stdout": "2: eth0: <BROADCAST,MULTICAST,UP> mtu 1500"})(),
            type("Result", (), {"stdout": missing_addresses})(),
        ]):
            with self.assertRaises(nl.LifecycleError):
                nl.default_bridge_interfaces("s5m-agent", bridge, [4])

    def test_default_egress_rejects_correct_gateway_on_wrong_device(self):
        bridge = {"Gateway": "172.17.0.1", "IPAddress": "172.17.0.2"}
        with patch.object(nl, "default_routes", return_value=(["default via 172.17.0.1 dev eth1"], [])), \
             patch.object(nl, "default_bridge_interfaces", return_value={4: "eth0"}):
            with self.assertRaises(nl.LifecycleError):
                nl.validate_default_bridge_egress("s5m-agent", bridge, [4])

    def previous_container(self, cfg, *, running=False):
        networks = {
            "bridge": {"Gateway": "172.17.0.1", "IPv6Gateway": "2001:db8:17::1"},
            cfg["network"]: {"IPAddress": str(cfg["_networks"][4][2]), "GlobalIPv6Address": str(cfg["_networks"][6][2])},
        }
        return {"Id": "old-id", "State": {"Running": running}, "NetworkSettings": {"Networks": networks, "Ports": {}}}

    def test_handoff_accepts_only_stopped_previous_endpoint(self):
        cfg = self.write_config()
        previous_name = "s5m-agent.rollback.123"
        net = {"Containers": {"old-id": {"Name": previous_name}}}
        with patch.object(nl, "inspect_container", return_value=self.previous_container(cfg)), \
             patch.object(nl, "validate_dns_port_bindings") as validate_ports:
            self.assertTrue(nl.validate_network_endpoint_state(net, cfg, {"Id": "new-id"}, False, previous_name))
            validate_ports.assert_called_once()

    def test_handoff_refuses_running_previous_container(self):
        cfg = self.write_config()
        previous_name = "s5m-agent.rollback.123"
        net = {"Containers": {"old-id": {"Name": previous_name}}}
        with patch.object(nl, "inspect_container", return_value=self.previous_container(cfg, running=True)), \
             patch.object(nl, "validate_dns_port_bindings"):
            with self.assertRaises(nl.LifecycleError):
                nl.validate_network_endpoint_state(net, cfg, {"Id": "new-id"}, False, previous_name)

    def test_handoff_refuses_unexpected_or_duplicate_endpoints(self):
        cfg = self.write_config()
        previous_name = "s5m-agent.rollback.123"
        previous = self.previous_container(cfg)
        with patch.object(nl, "inspect_container", return_value=previous), \
             patch.object(nl, "validate_dns_port_bindings"):
            unexpected = {"Containers": {"old-id": {"Name": previous_name}, "other-id": {"Name": "other-agent"}}}
            with self.assertRaises(nl.LifecycleError):
                nl.validate_network_endpoint_state(unexpected, cfg, {"Id": "new-id"}, False, previous_name)
            duplicate = {"Containers": {"old-id": {"Name": previous_name}, "new-id": {"Name": cfg["container"]}}}
            with self.assertRaises(nl.LifecycleError):
                nl.validate_network_endpoint_state(duplicate, cfg, {"Id": "new-id"}, True, previous_name)

    def test_handoff_refuses_address_drift_and_snapshot_mismatch(self):
        cfg = self.write_config()
        previous_name = "s5m-agent.rollback.123"
        previous = self.previous_container(cfg)
        previous["NetworkSettings"]["Networks"][cfg["network"]]["IPAddress"] = "172.31.10.99"
        net = {"Containers": {"old-id": {"Name": previous_name}}}
        with patch.object(nl, "inspect_container", return_value=previous), \
             patch.object(nl, "validate_dns_port_bindings"):
            with self.assertRaises(nl.LifecycleError):
                nl.validate_network_endpoint_state(net, cfg, {"Id": "new-id"}, False, previous_name)
            with self.assertRaises(nl.LifecycleError):
                nl.validate_network_endpoint_state({"Containers": {}}, cfg, {"Id": "new-id"}, False, previous_name)

    def test_restore_previous_endpoint_accepts_attach_completed_before_cli_error(self):
        cfg = self.write_config()
        previous_name = "s5m-agent.rollback.123"
        detached = {"State": {"Running": False}, "NetworkSettings": {"Networks": {"bridge": {}}, "Ports": {}}}
        attached = self.previous_container(cfg)
        with patch.object(nl, "inspect_container", side_effect=[detached, attached]) as inspect, \\
             patch.object(nl, "run", side_effect=nl.LifecycleError("Docker CLI timed out after daemon attach")) as command, \\
             patch.object(nl, "validate_dns_port_bindings"), \\
             patch.object(nl, "validate_default_bridge_egress") as validate_egress:
            nl.restore_previous_endpoint(previous_name, cfg)
            self.assertEqual(inspect.call_count, 2)
            command.assert_called_once()
            validate_egress.assert_called_once_with(previous_name, attached["NetworkSettings"]["Networks"]["bridge"], [4, 6])

    def test_restore_previous_endpoint_propagates_error_when_attach_did_not_complete(self):
        cfg = self.write_config()
        previous_name = "s5m-agent.rollback.123"
        detached = {"State": {"Running": False}, "NetworkSettings": {"Networks": {"bridge": {}}, "Ports": {}}}
        with patch.object(nl, "inspect_container", side_effect=[detached, detached]), \\
             patch.object(nl, "run", side_effect=nl.LifecycleError("Docker connect failed")):
            with self.assertRaisesRegex(nl.LifecycleError, "Docker connect failed"):
                nl.restore_previous_endpoint(previous_name, cfg)

    def test_restore_previous_endpoint_uses_low_gateway_priority_and_is_idempotent(self):
        cfg = self.write_config()
        previous_name = "s5m-agent.rollback.123"
        detached = {"State": {"Running": False}, "NetworkSettings": {"Networks": {"bridge": {}}, "Ports": {}}}
        attached = self.previous_container(cfg)
        with patch.object(nl, "inspect_container", side_effect=[detached, attached]), \
             patch.object(nl, "run") as command, \
             patch.object(nl, "validate_dns_port_bindings"), \
             patch.object(nl, "validate_default_bridge_egress") as validate_egress:
            nl.restore_previous_endpoint(previous_name, cfg)
            validate_egress.assert_called_once_with(previous_name, attached["NetworkSettings"]["Networks"]["bridge"], [4, 6])
            args = command.call_args.args[0]
            self.assertIn("--gw-priority", args)
            self.assertEqual(args[args.index("--gw-priority") + 1], "-1")
            self.assertIn(str(cfg["_networks"][4][2]), args)
            self.assertIn(str(cfg["_networks"][6][2]), args)
            self.assertEqual(args[-2:], [cfg["network"], previous_name])
        with patch.object(nl, "inspect_container", return_value=attached), \
             patch.object(nl, "run") as command, \
             patch.object(nl, "validate_dns_port_bindings"), \
             patch.object(nl, "validate_default_bridge_egress") as validate_egress:
            nl.restore_previous_endpoint(previous_name, cfg)
            validate_egress.assert_called_once_with(previous_name, attached["NetworkSettings"]["Networks"]["bridge"], [4, 6])
            command.assert_not_called()

    def run_handoff(self, *, fail_new_connect=False):
        cfg = self.write_config()
        previous_name = "s5m-agent.rollback.123"
        state = {"previous_attached": True, "target_attached": False}
        calls = []
        events = []
        bridge = {"Gateway": "172.17.0.1", "IPv6Gateway": "2001:db8:17::1"}

        def networks(name):
            result = {"bridge": bridge}
            if name == previous_name and state["previous_attached"]:
                result[cfg["network"]] = {"IPAddress": "172.31.10.2", "GlobalIPv6Address": "2001:db8:31::2"}
            if name == cfg["container"] and state["target_attached"]:
                result[cfg["network"]] = {"IPAddress": "172.31.10.2", "GlobalIPv6Address": "2001:db8:31::2"}
            return result

        def inspect_container(name):
            return {
                "Id": "old-id" if name == previous_name else "new-id",
                "State": {"Running": False if name == previous_name else True},
                "NetworkSettings": {"Networks": networks(name), "Ports": {}},
            }

        def command(args, check=True):
            calls.append(list(args))
            events.append(("command", list(args)))
            result = type("Result", (), {"stdout": "", "stderr": "", "returncode": 0})()
            if args[:3] == ["ip", "link", "show"]:
                return result
            if args[:4] == ["docker", "network", "connect", "--help"]:
                result.stdout = "--gw-priority"
                return result
            if args[:3] == ["docker", "network", "disconnect"]:
                if args[-1] == previous_name:
                    state["previous_attached"] = False
                elif args[-1] == cfg["container"]:
                    state["target_attached"] = False
                return result
            if args[:3] == ["docker", "network", "connect"]:
                if args[-1] == cfg["container"]:
                    state["target_attached"] = True
                    if fail_new_connect:
                        raise nl.LifecycleError("mock new endpoint attach failure")
                elif args[-1] == previous_name:
                    state["previous_attached"] = True
                return result
            raise AssertionError(f"unexpected command: {args}")

        net = {
            "Labels": {nl.OWNER: nl.VALUE}, "Driver": "bridge",
            **valid_network_flags(),
            "IPAM": {"Config": [
                {"Subnet": "172.31.10.0/24", "Gateway": "172.31.10.1"},
                {"Subnet": "2001:db8:31::/64", "Gateway": "2001:db8:31::1"},
            ]},
            "Options": {
                "com.docker.network.bridge.gateway_mode_ipv4": "routed",
                "com.docker.network.bridge.gateway_mode_ipv6": "routed",
                "com.docker.network.bridge.trusted_host_interfaces": "eth1",
            },
            "Containers": {"old-id": {"Name": previous_name}},
        }
        error = None
        with patch.object(nl, "run", side_effect=command), \
             patch.object(nl, "inspect_network", return_value=net), \
             patch.object(nl, "inspect_container", side_effect=inspect_container), \
             patch.object(nl, "container_networks", side_effect=lambda name: networks(name)), \
             patch.object(nl, "validate_existing"), \
             patch.object(nl, "validate_dns_port_bindings"), \
             patch.object(nl, "invalidate_host_attestation", side_effect=lambda: events.append(("invalidate",))), \
             patch.object(nl, "host_next_hops", return_value={4: "192.168.50.2", 6: "2001:db8:50::2"}), \
             patch.object(nl, "validate_default_bridge_egress") as validate_egress:
            try:
                nl._provision_locked(cfg, previous_name)
            except Exception as exc:
                error = exc
        if error is None:
            validate_egress.assert_called_once_with(cfg["container"], bridge, [4, 6])
        return state, calls, error, events

    def test_provision_handoff_detaches_old_before_attaching_new(self):
        state, calls, error, events = self.run_handoff()
        self.assertIsNone(error)
        self.assertFalse(state["previous_attached"])
        self.assertTrue(state["target_attached"])
        invalidate_event = events.index(("invalidate",))
        old_detach_event = next(i for i, event in enumerate(events) if event[0] == "command" and event[1][:3] == ["docker", "network", "disconnect"] and event[1][-1] == "s5m-agent.rollback.123")
        self.assertLess(invalidate_event, old_detach_event)
        old_detach = next(i for i, args in enumerate(calls) if args[:3] == ["docker", "network", "disconnect"] and args[-1] == "s5m-agent.rollback.123")
        new_attach = next(i for i, args in enumerate(calls) if args[:3] == ["docker", "network", "connect"] and args[-1] == "s5m-agent")
        self.assertLess(old_detach, new_attach)

    def test_failed_new_attach_restores_previous_routed_endpoint(self):
        state, calls, error, events = self.run_handoff(fail_new_connect=True)
        self.assertIsInstance(error, nl.LifecycleError)
        self.assertTrue(state["previous_attached"])
        self.assertFalse(state["target_attached"])
        invalidate_event = events.index(("invalidate",))
        new_connect_event = next(i for i, event in enumerate(events) if event[0] == "command" and event[1][:3] == ["docker", "network", "connect"] and event[1][-1] == "s5m-agent")
        self.assertLess(invalidate_event, new_connect_event)
        restored = [args for args in calls if args[:3] == ["docker", "network", "connect"] and args[-1] == "s5m-agent.rollback.123"]
        self.assertEqual(len(restored), 1)
        self.assertIn("--gw-priority", restored[0])
        self.assertEqual(restored[0][restored[0].index("--gw-priority") + 1], "-1")

    def write_config(self):
        td=tempfile.TemporaryDirectory()
        self.addCleanup(td.cleanup)
        p=Path(td.name)/"network.json"
        p.write_text(json.dumps(valid_config()))
        os.chmod(p,0o600)
        return nl.read_config(p, require_root=False)

    def test_unowned_network_never_reused(self):
        cfg=self.write_config()
        net={"Labels":{},"Driver":"bridge"}
        with self.assertRaises(nl.LifecycleError): nl.validate_existing(net,cfg)

    def test_network_option_drift_rejected(self):
        cfg=self.write_config()
        net={"Labels":{nl.OWNER:nl.VALUE},"Driver":"bridge", **valid_network_flags(),
             "IPAM":{"Config":[{"Subnet":"172.31.10.0/24","Gateway":"172.31.10.1"},{"Subnet":"2001:db8:31::/64","Gateway":"2001:db8:31::1"}]},
             "Options":{"com.docker.network.bridge.gateway_mode_ipv4":"nat",
                        "com.docker.network.bridge.gateway_mode_ipv6":"routed",
                        "com.docker.network.bridge.trusted_host_interfaces":"eth1"}}
        with self.assertRaises(nl.LifecycleError): nl.validate_existing(net,cfg)

    def test_network_extra_bridge_options_are_rejected(self):
        cfg=self.write_config()
        base={"Labels":{nl.OWNER:nl.VALUE},"Driver":"bridge", **valid_network_flags(),
              "IPAM":{"Config":[
                  {"Subnet":"172.31.10.0/24","Gateway":"172.31.10.1"},
                  {"Subnet":"2001:db8:31::/64","Gateway":"2001:db8:31::1"}]},
              "Options":{"com.docker.network.bridge.gateway_mode_ipv4":"routed",
                         "com.docker.network.bridge.gateway_mode_ipv6":"routed",
                         "com.docker.network.bridge.trusted_host_interfaces":"eth1"}}
        nl.validate_existing(base,cfg)
        for field,value in (
            ("Scope","global"),
            ("Internal",True),
            ("Attachable",True),
            ("Ingress",True),
            ("EnableIPv6",False),
        ):
            with self.subTest(network_flag=field):
                changed=dict(base)
                changed[field]=value
                with self.assertRaises(nl.LifecycleError):
                    nl.validate_existing(changed,cfg)
        for key,value in (
            ("com.docker.network.bridge.enable_ip_masquerade","true"),
            ("com.docker.network.bridge.host_binding_ipv4","0.0.0.0"),
            ("com.docker.network.driver.mtu","1450"),
        ):
            with self.subTest(option=key):
                changed={"Labels":base["Labels"],"Driver":base["Driver"],
                         **valid_network_flags(),
                         "IPAM":base["IPAM"],"Options":dict(base["Options"])}
                changed["Options"][key]=value
                with self.assertRaises(nl.LifecycleError):
                    nl.validate_existing(changed,cfg)

    def test_network_ipam_rejects_duplicate_or_extra_subnets_per_family(self):
        cfg=self.write_config()
        base={"Labels":{nl.OWNER:nl.VALUE},"Driver":"bridge", **valid_network_flags(),
              "IPAM":{"Config":[
                  {"Subnet":"172.31.10.0/24","Gateway":"172.31.10.1"},
                  {"Subnet":"2001:db8:31::/64","Gateway":"2001:db8:31::1"}]},
              "Options":{"com.docker.network.bridge.gateway_mode_ipv4":"routed",
                         "com.docker.network.bridge.gateway_mode_ipv6":"routed",
                         "com.docker.network.bridge.trusted_host_interfaces":"eth1"}}
        nl.validate_existing(base,cfg)
        duplicate_family={"Labels":base["Labels"],"Driver":"bridge", **valid_network_flags(),
                          "IPAM":{"Config":[
                              {"Subnet":"172.31.10.0/24","Gateway":"172.31.10.1"},
                              {"Subnet":"172.31.11.0/24","Gateway":"172.31.11.1"}]},
                          "Options":base["Options"]}
        with self.assertRaises(nl.LifecycleError):
            nl.validate_existing(duplicate_family,cfg)
        extra_subnet={"Labels":base["Labels"],"Driver":"bridge", **valid_network_flags(),
                      "IPAM":{"Config":base["IPAM"]["Config"]+[
                          {"Subnet":"172.31.11.0/24","Gateway":"172.31.11.1"}]},
                      "Options":base["Options"]}
        with self.assertRaises(nl.LifecycleError):
            nl.validate_existing(extra_subnet,cfg)

if __name__ == "__main__": unittest.main()
