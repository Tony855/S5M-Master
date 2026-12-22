import importlib.util, json, tempfile, unittest
from pathlib import Path
from types import SimpleNamespace
MODULE=Path(__file__).parents[1]/"lib"/"s5m-agent-host-isolation-deploy.py"
SPEC=importlib.util.spec_from_file_location("host_deploy",MODULE); deploy=importlib.util.module_from_spec(SPEC); SPEC.loader.exec_module(deploy)
class PublishParsingTests(unittest.TestCase):
 def test_ipv4_and_shorthand(self):
  self.assertEqual(deploy.parse_publish("0.0.0.0:8080:80/tcp"),{"host_ip":"0.0.0.0","host_port":8080,"protocol":"tcp"})
  self.assertEqual(deploy.parse_publish("7890:7890/udp"),{"host_ip":"","host_port":7890,"protocol":"udp"})
  with self.assertRaises(deploy.BindingError): deploy.parse_publish(":80:80/tcp")
 def test_bracketed_ipv6(self):
  self.assertEqual(deploy.parse_publish("[::1]:8080:80/tcp"),{"host_ip":"::1","host_port":8080,"protocol":"tcp"})
 def test_rejects_ambiguous_dynamic_or_unsupported(self):
  for value in ("2001:db8::1:8080:80/tcp",":80:80/tcp","127.0.0.1:8000-8001:80/tcp","0.0.0.0:0:80/tcp","127.0.0.1:80:80/sctp","bad-host:80:80/tcp"):
   with self.subTest(value=value),self.assertRaises(deploy.BindingError): deploy.parse_publish(value)
 def test_union_retains_old_and_candidate_ports(self):
  old=[{"host_ip":"0.0.0.0","host_port":80,"protocol":"tcp"}]
  new=[deploy.parse_publish("127.0.0.1:8080:80/tcp"),deploy.parse_publish("0.0.0.0:80:80/tcp")]
  self.assertEqual(deploy.union_bindings(old,new),[{"host_ip":"0.0.0.0","host_port":80,"protocol":"tcp"},{"host_ip":"127.0.0.1","host_port":8080,"protocol":"tcp"}])
 def test_inspects_configured_bindings_even_when_container_is_stopped(self):
  def runner(command,**kwargs):
   self.assertIn("HostConfig.PortBindings",command[3])
   return SimpleNamespace(returncode=0,stdout=json.dumps({"80/tcp":[{"HostIp":"127.0.0.1","HostPort":"8080"}],"7890/udp":None}),stderr="")
  self.assertEqual(deploy.old_container_bindings("s5m-agent",runner),[{"host_ip":"127.0.0.1","host_port":8080,"protocol":"tcp"}])
 def test_inspect_permission_error_fails_closed(self):
  def runner(command,**kwargs): return SimpleNamespace(returncode=1,stdout="",stderr="permission denied")
  with self.assertRaises(deploy.BindingError): deploy.old_container_bindings("s5m-agent",runner)
 def test_atomic_private_output(self):
  with tempfile.TemporaryDirectory() as root:
   path=Path(root)/"bindings.json"; bindings=[deploy.parse_publish("127.0.0.1:8080:80/tcp")]
   deploy.write_bindings(str(path),bindings)
   self.assertEqual(json.loads(path.read_text()),{"version":1,"bindings":bindings})
   self.assertEqual(path.stat().st_mode&0o777,0o600)
if __name__=="__main__": unittest.main()
