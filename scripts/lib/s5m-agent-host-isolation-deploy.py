#!/usr/bin/env python3
"""Build a fail-closed union of old and candidate Docker host publications."""
from __future__ import annotations
import argparse, ipaddress, json, os, subprocess, sys, tempfile
from pathlib import Path
from typing import Any

class BindingError(ValueError): pass

def _port(value: str, label: str) -> int:
    if not value.isdigit(): raise BindingError(f"{label} must be a fixed numeric port; ranges and ephemeral ports are unsupported")
    number=int(value)
    if not 1 <= number <= 65535: raise BindingError(f"{label} is outside 1..65535")
    return number

def parse_publish(spec: str) -> dict[str, Any]:
    if not isinstance(spec,str) or not spec or spec.strip()!=spec: raise BindingError("empty or whitespace-padded --publish value")
    address, protocol = spec.rsplit("/",1) if "/" in spec else (spec,"tcp")
    if protocol not in {"tcp","udp"}: raise BindingError(f"unsupported publish protocol: {protocol!r}")
    host_ip=""
    if address.startswith("["):
        close=address.find("]")
        if close<0 or address[close+1:close+2] != ":": raise BindingError(f"invalid bracketed IPv6 publish syntax: {spec!r}")
        host_ip=address[1:close]; pieces=address[close+2:].split(":")
        if len(pieces)!=2: raise BindingError(f"expected [host-ip]:host-port:container-port: {spec!r}")
    else:
        pieces=address.split(":")
        if len(pieces)==3:
            if not pieces[0]: raise BindingError(f"empty host address in publish syntax: {spec!r}")
            host_ip,pieces=pieces[0],pieces[1:]
        elif len(pieces)!=2: raise BindingError(f"ambiguous publish syntax (IPv6 must be bracketed): {spec!r}")
    if host_ip:
        try: host_ip=str(ipaddress.ip_address(host_ip))
        except ValueError as exc: raise BindingError(f"invalid published host address: {host_ip!r}") from exc
    return {"host_ip":host_ip,"host_port":_port(pieces[0],"host port"),"protocol":protocol}

def old_container_bindings(container: str, runner=subprocess.run) -> list[dict[str, Any]]:
    result=runner(["docker","inspect","--format","{{json .HostConfig.PortBindings}}",container],text=True,capture_output=True,check=False)
    if result.returncode:
        err=(result.stderr or "").lower()
        if "no such object" in err or "no such container" in err: return []
        raise BindingError("cannot inspect existing Agent container: "+(result.stderr or "").strip())
    try: ports=json.loads(result.stdout)
    except json.JSONDecodeError as exc: raise BindingError("existing container returned malformed published-port JSON") from exc
    if ports is None: return []
    if not isinstance(ports,dict): raise BindingError("existing container published-port state is not an object")
    found=[]
    for key,values in ports.items():
        if not isinstance(key,str) or "/" not in key: raise BindingError(f"invalid existing container port key: {key!r}")
        _,proto=key.rsplit("/",1)
        if proto not in {"tcp","udp"}: raise BindingError(f"unsupported existing container protocol: {proto!r}")
        if values is None: continue
        if not isinstance(values,list): raise BindingError(f"invalid existing container binding list: {key!r}")
        for item in values:
            if not isinstance(item,dict): raise BindingError(f"invalid existing container binding: {key!r}")
            host_ip=item.get("HostIp",""); host_port=item.get("HostPort","")
            if not isinstance(host_ip,str): raise BindingError("invalid existing HostIp")
            if host_ip:
                try: host_ip=str(ipaddress.ip_address(host_ip))
                except ValueError as exc: raise BindingError(f"invalid existing HostIp: {host_ip!r}") from exc
            found.append({"host_ip":host_ip,"host_port":_port(str(host_port),"existing host port"),"protocol":proto})
    return found

def union_bindings(old,candidate):
    merged={}
    for item in old+candidate:
        key=(item["host_ip"],item["host_port"],item["protocol"])
        merged[key]={"host_ip":key[0],"host_port":key[1],"protocol":key[2]}
    return [merged[k] for k in sorted(merged)]

def write_bindings(path,bindings):
    target=Path(path); target.parent.mkdir(parents=True,exist_ok=True)
    if target.exists() and (target.is_symlink() or not target.is_file()): raise BindingError("bindings destination must be a regular non-symlink file")
    fd,tmp=tempfile.mkstemp(prefix=".host-bindings.",dir=str(target.parent))
    try:
        with os.fdopen(fd,"w",encoding="utf-8") as stream:
            json.dump({"version":1,"bindings":bindings},stream,sort_keys=True); stream.write("\n"); stream.flush(); os.fsync(stream.fileno())
        os.chmod(tmp,0o600)
        if os.geteuid() == 0: os.chown(tmp,0,0)
        os.replace(tmp,target)
    except Exception:
        try: os.unlink(tmp)
        except OSError: pass
        raise

def main():
    parser=argparse.ArgumentParser(description=__doc__); parser.add_argument("--container",required=True); parser.add_argument("--output",required=True); parser.add_argument("--publish",action="append",default=[])
    args=parser.parse_args()
    if not sys.platform.startswith("linux"): print("host-isolation-deploy: Linux Docker only",file=sys.stderr); return 2
    try:
        candidate=[parse_publish(x) for x in args.publish]; old=old_container_bindings(args.container); merged=union_bindings(old,candidate)
        write_bindings(args.output,merged)
        print(json.dumps({"container":args.container,"old_bindings":len(old),"candidate_bindings":len(candidate),"union_bindings":len(merged),"requires_guard":bool(merged)},sort_keys=True)); return 0
    except (BindingError,OSError) as exc: print(f"host-isolation-deploy: {exc}",file=sys.stderr); return 1
if __name__=="__main__": raise SystemExit(main())
