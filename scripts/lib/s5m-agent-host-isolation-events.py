#!/usr/bin/env python3
"""Reconcile Linux Docker Host isolation on Agent container lifecycle events."""
from __future__ import annotations
import argparse, json, logging, subprocess, sys, time
from typing import Any
EVENT_ACTIONS = {"create", "start", "restart", "die", "destroy"}
NETWORK_ACTIONS = {"connect", "disconnect"}
DEFAULT_CONTROLLER = "/usr/lib/s5m-agent/linux-docker-host-isolation.py"

def is_agent_event(event: Any, container: str) -> bool:
    if not isinstance(event, dict): return False
    event_type = event.get("Type")
    action = event.get("Action") or event.get("status")
    # The Docker CLI stream is filtered by the exact Agent container. Network
    # connect/disconnect events are therefore relevant even though their event
    # actor is the network rather than the container.
    if event_type == "network": return action in NETWORK_ACTIONS
    if event_type != "container" or action not in EVENT_ACTIONS: return False
    actor = event.get("Actor")
    attrs = actor.get("Attributes") if isinstance(actor, dict) else None
    name = attrs.get("name") if isinstance(attrs, dict) else None
    return isinstance(name, str) and name.lstrip("/") == container.lstrip("/")

def reconcile(controller: str, policy: str, container: str) -> None:
    command = [sys.executable, controller, "--apply", "--policy", policy, "--container", container]
    result = subprocess.run(command, text=True, capture_output=True, check=False)
    if result.returncode != 0: raise RuntimeError((result.stderr or result.stdout or "controller failed").strip())
    logging.info("host isolation reconciled: %s", result.stdout.strip())

def watch(args: argparse.Namespace) -> int:
    try:
        reconcile(args.controller, args.policy, args.container)
    except RuntimeError:
        # Subscribe even when Agent is stopped; otherwise its next start is missed.
        logging.exception("initial host isolation reconciliation failed; waiting for lifecycle events")
    delay = args.reconnect_min
    while True:
        command = ["docker", "events", "--filter",
                   "container=" + args.container, "--format", "{{json .}}"]
        logging.info("connecting to Docker event stream for %s", args.container)
        try:
            process = subprocess.Popen(command, stdout=subprocess.PIPE, text=True, bufsize=1)
        except OSError as exc:
            logging.error("cannot start Docker events: %s", exc); time.sleep(delay)
            delay = min(delay * 2, args.reconnect_max); continue
        saw_event = False
        try:
            assert process.stdout is not None
            for line in process.stdout:
                try: event = json.loads(line)
                except json.JSONDecodeError:
                    logging.error("ignoring malformed Docker event JSON"); continue
                if not is_agent_event(event, args.container): continue
                saw_event = True
                logging.info("Agent container event: %s", event.get("Action") or event.get("status"))
                try: reconcile(args.controller, args.policy, args.container)
                except RuntimeError: logging.exception("host isolation reconciliation failed; retaining last-known rules")
            return_code = process.wait()
            logging.error("Docker event stream ended (status=%s)", return_code)
        except KeyboardInterrupt:
            process.terminate(); process.wait(timeout=5); return 0
        finally:
            if process.poll() is None: process.terminate(); process.wait(timeout=5)
        time.sleep(delay)
        delay = args.reconnect_min if saw_event else min(delay * 2, args.reconnect_max)

def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--controller", default=DEFAULT_CONTROLLER)
    parser.add_argument("--policy", default="/etc/s5m-agent/host-isolation.json")
    parser.add_argument("--container", default="s5m-agent")
    parser.add_argument("--reconnect-min", type=float, default=1.0)
    parser.add_argument("--reconnect-max", type=float, default=30.0)
    args = parser.parse_args()
    if args.reconnect_min <= 0 or args.reconnect_max < args.reconnect_min: parser.error("invalid reconnect backoff")
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(message)s")
    return watch(args)

if __name__ == "__main__": raise SystemExit(main())
