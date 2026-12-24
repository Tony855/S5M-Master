import importlib.util, json, os, platform, tempfile, unittest
from pathlib import Path
from types import SimpleNamespace
MODULE=Path(__file__).parents[1]/"lib"/"install-s5m-agent-host-isolation.py"
SPEC=importlib.util.spec_from_file_location("host_installer",MODULE)
installer=importlib.util.module_from_spec(SPEC); SPEC.loader.exec_module(installer)

class HostInstallerTests(unittest.TestCase):
 def setUp(self):
  self.tmp=tempfile.TemporaryDirectory(); self.root=Path(self.tmp.name)/"root"; self.src=Path(self.tmp.name)/"src"
  (self.src/"lib").mkdir(parents=True); (self.src/"systemd").mkdir()
  for name in list(installer.SOURCE_FILES)+list(installer.UNIT_FILES):
   target=self.src/name; target.parent.mkdir(parents=True,exist_ok=True); target.write_text("# test fixture\n")
 def tearDown(self): self.tmp.cleanup()
 def runner_ok(self,command,**kwargs):
  if command[:2]==["systemctl","show"]: return SimpleNamespace(returncode=0,stdout="LoadState=not-found\nUnitFileState=\nActiveState=inactive\n",stderr="")
  return SimpleNamespace(returncode=0,stdout="{}",stderr="")
 def test_installs_helpers_and_inactive_default_policy(self):
  result=installer.install(self.src,self.root,runner=self.runner_ok,enable_systemd=False,require_root=False)
  policy=self.root/"etc/s5m-agent/host-isolation.json"
  self.assertTrue(result["policy_created"])
  self.assertEqual(json.loads(policy.read_text()),installer.DEFAULT_POLICY)
  self.assertEqual(policy.stat().st_mode&0o777,0o600)
  self.assertTrue((self.root/"usr/lib/s5m-agent/linux-docker-host-isolation.py").is_file())
  self.assertTrue((self.root/"etc/systemd/system/s5m-agent-host-isolation-reconcile.timer").is_file())
  self.assertTrue((self.root/"etc/systemd/system/s5m-agent-host-isolation-boot-guard.service").is_file())
  self.assertEqual((self.root/"etc/systemd/system/s5m-agent-host-isolation-events.service").read_text(),"# test fixture\n")
  self.assertTrue((self.root/"usr/lib/s5m-agent/s5m-agent-host-isolation-executor.py").is_file())
  self.assertTrue((self.root/"etc/systemd/system/s5m-agent-host-isolation-executor.service").is_file())
  self.assertTrue((self.root/"var/lib/s5m-agent-host-isolation").is_dir())


 def test_disabled_install_does_not_require_nftables(self):
  def runner_without_nft(command,**kwargs):
   if command[:1]==["nft"]:
    return SimpleNamespace(returncode=127,stdout="",stderr="nft not installed")
   return self.runner_ok(command,**kwargs)
  result=installer.install(self.src,self.root,runner=runner_without_nft,enable_systemd=False,require_root=False)
  self.assertTrue(result["installed"])
  self.assertTrue((self.root/"usr/lib/s5m-agent/s5m-agent-host-isolation-executor.py").is_file())
 def test_systemd_enables_only_the_idle_executor(self):
  calls=[]
  def recording_runner(command,**kwargs):
   calls.append(command)
   return self.runner_ok(command,**kwargs)
  installer.install(self.src,self.root,runner=recording_runner,enable_systemd=True,require_root=False)
  enabled=[command for command in calls if command[:2]==["systemctl","enable"]]
  self.assertEqual(enabled,[["systemctl","enable","--now","s5m-agent-host-isolation-executor.service"]])
  for unit in ("s5m-agent-host-isolation-events.service",
               "s5m-agent-host-isolation-reconcile.timer",
               "s5m-agent-host-isolation-boot-guard.service"):
   self.assertFalse(any(unit in command and command[:2] in (["systemctl","enable"],["systemctl","start"])
                        for command in calls),f"{unit} must remain disabled on install")
 def test_preserves_operator_policy_exactly(self):
  policy_dir=self.root/"etc/s5m-agent"; policy_dir.mkdir(parents=True)
  policy=policy_dir/"host-isolation.json"
  original='{"version":1,"trusted_sources":{"ipv4":["192.0.2.0/24"],"ipv6":[]}}\n'
  policy.write_text(original)
  result=installer.install(self.src,self.root,runner=self.runner_ok,enable_systemd=False,require_root=False)
  self.assertFalse(result["policy_created"])
  self.assertEqual(policy.read_text(),original)
 def test_invalid_existing_policy_fails_without_overwrite(self):
  policy_dir=self.root/"etc/s5m-agent"; policy_dir.mkdir(parents=True)
  policy=policy_dir/"host-isolation.json"; policy.write_text('{"broken":true}\n')
  def reject_invalid_policy(command,**kwargs):
   if "--validate-policy" in command:
    return SimpleNamespace(returncode=1,stdout="",stderr="policy keys must be exactly: version, trusted_sources")
   return self.runner_ok(command,**kwargs)
  with self.assertRaisesRegex(installer.InstallError,"Host isolation policy validation failed"):
   installer.install(self.src,self.root,runner=reject_invalid_policy,enable_systemd=False,require_root=False)
  self.assertEqual(policy.read_text(),'{"broken":true}\n')
  # Policy validation must happen before any controller/unit replacement.
  self.assertFalse((self.root/"usr/lib/s5m-agent/linux-docker-host-isolation.py").exists())
  self.assertFalse((self.root/"etc/systemd/system/s5m-agent-host-isolation-events.service").exists())
 def test_systemd_failure_is_reported(self):
  def fail_enable(command,**kwargs):
   if command[:2]==["systemctl","show"]: return SimpleNamespace(returncode=0,stdout="LoadState=not-found\nUnitFileState=\nActiveState=inactive\n",stderr="")
   if command[:2]==["systemctl","enable"]: return SimpleNamespace(returncode=1,stdout="",stderr="unit failed")
   return SimpleNamespace(returncode=0,stdout="{}",stderr="")
  with self.assertRaises(installer.InstallError): installer.install(self.src,self.root,runner=fail_enable,enable_systemd=True,require_root=False)
 def test_systemd_failure_rolls_back_installed_files_and_new_policy(self):
  original=Path(self.tmp.name)/"original-controller"
  destination=self.root/"usr/lib/s5m-agent/linux-docker-host-isolation.py"
  destination.parent.mkdir(parents=True)
  destination.write_text("previous controller")
  def fail_executor(command,**kwargs):
   if command[:2]==["systemctl","show"]: return SimpleNamespace(returncode=0,stdout="LoadState=not-found\nUnitFileState=\nActiveState=inactive\n",stderr="")
   if command[:3]==["systemctl","enable","--now"] and command[-1].endswith("executor.service"):
    return SimpleNamespace(returncode=1,stdout="",stderr="executor failed")
   return SimpleNamespace(returncode=0,stdout="",stderr="")
  with self.assertRaisesRegex(installer.InstallError,"systemd setup failed"):
   installer.install(self.src,self.root,runner=fail_executor,enable_systemd=True,require_root=False)
  self.assertEqual(destination.read_text(),"previous controller")
  self.assertFalse((self.root/"etc/s5m-agent/host-isolation.json").exists())
  self.assertFalse((self.root/"etc/systemd/system/s5m-agent-host-isolation-events.service").exists())

 def test_rollback_command_nonzero_is_reported_as_incomplete(self):
  destination=self.root/"usr/lib/s5m-agent/linux-docker-host-isolation.py"
  destination.parent.mkdir(parents=True)
  destination.write_text("previous controller")
  def fail_install_and_rollback(command,**kwargs):
   if command[:2]==["systemctl","show"]: return SimpleNamespace(returncode=0,stdout="LoadState=not-found\nUnitFileState=\nActiveState=inactive\n",stderr="")
   if command[:3]==["systemctl","enable","--now"] and command[-1].endswith("executor.service"):
    return SimpleNamespace(returncode=1,stdout="",stderr="timer failed")
   if command[:2]==["systemctl","stop"] and command[-1].endswith("executor.service"):
    return SimpleNamespace(returncode=1,stdout="",stderr="stop failed")
   return SimpleNamespace(returncode=0,stdout="",stderr="")
  with self.assertRaisesRegex(installer.InstallError,"rollback incomplete"):
   installer.install(self.src,self.root,runner=fail_install_and_rollback,enable_systemd=True,require_root=False)
  self.assertEqual(destination.read_text(),"previous controller")

 def test_rejects_group_world_writable_install_directory(self):
  directory=self.root/"usr/lib/s5m-agent"
  directory.mkdir(parents=True)
  directory.chmod(0o777)
  with self.assertRaisesRegex(installer.InstallError,"group/world-writable"):
   installer.install(self.src,self.root,runner=self.runner_ok,enable_systemd=False,require_root=False)

 def test_routeros_detection_is_explicit(self):
  self.assertTrue(installer.is_routeros_image("ghcr.io/tony855/s5m-agent-routeros:v1"))
  self.assertFalse(installer.is_routeros_image("ghcr.io/tony855/s5m-agent:v1"))
 def test_rejects_symlink_policy_directory(self):
  policy_parent=self.root/"etc"; policy_parent.mkdir(parents=True)
  real=Path(self.tmp.name)/"real"; real.mkdir()
  (policy_parent/"s5m-agent").symlink_to(real,target_is_directory=True)
  with self.assertRaises(installer.InstallError): installer.install(self.src,self.root,runner=self.runner_ok,enable_systemd=False,require_root=False)

 def test_accepts_preexisting_failed_systemd_unit_and_rolls_back(self):
  calls=[]
  existing_unit=next(iter(installer.UNIT_FILES.values()))
  def failed_unit_runner(command,**kwargs):
   calls.append(command)
   if command[:2]==["systemctl","show"]:
    if command[-1]==existing_unit:
     lines=["LoadState=loaded","UnitFileState=disabled","ActiveState=failed"]
    else:
     lines=["LoadState=not-found","UnitFileState=","ActiveState=inactive"]
    return SimpleNamespace(returncode=0,stdout=chr(10).join(lines)+chr(10),stderr="")
   if command[:2]==["systemctl","enable"]:
    return SimpleNamespace(returncode=1,stdout="",stderr="simulated enable failure")
   return SimpleNamespace(returncode=0,stdout="",stderr="")
  with self.assertRaisesRegex(installer.InstallError,"systemd setup failed"):
   installer.install(self.src,self.root,runner=failed_unit_runner,enable_systemd=True,require_root=False)
  self.assertTrue(any(c[:2]==["systemctl","stop"] for c in calls))
  self.assertTrue(any(c[:2]==["systemctl","daemon-reload"] for c in calls))

if __name__=="__main__": unittest.main()
