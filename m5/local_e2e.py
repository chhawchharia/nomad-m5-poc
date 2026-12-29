#!/usr/bin/env python3
"""Loopback only. Uses an ephemeral ACL-enabled server and a separate client."""
import argparse
import json
import os
from pathlib import Path
import signal
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

HOST = "127.0.0.1"
http = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def check(condition, why):
    if not condition:
        raise RuntimeError(why)


def free_port():
    with socket.socket() as s:
        s.bind((HOST, 0))
        port = s.getsockname()[1]
    return port


def run(root, args):
    used = set()
    while len(used) < 6:
        used.add(free_port())
    procs = []
    env = {"PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "HOME": str(root), "TMPDIR": str(root)}
    headers = {"Content-Type": "application/json"}

    def agent(role, config):
        local = {name: used.pop() for name in ("http", "rpc", "serf")}
        cfg = {
            "name": "local-" + role, "bind_addr": HOST, "ports": local,
            "advertise": {k: "%s:%d" % (HOST, v) for k, v in local.items()},
            "data_dir": str(root / role), "disable_update_check": True,
            "acl": {"enabled": True},
            "consul": {"auto_advertise": False, "server_auto_join": False,
                       "client_auto_join": False},
            **config,
        }
        path = root / (role + ".json")
        path.write_text(json.dumps(cfg))
        start(role)
        return local

    def start(role):
        binary = args.client if role == "client" else args.server
        path = root / (role + ".json")
        with (root / (role + ".log")).open("ab") as log:
            proc = subprocess.Popen([binary, "agent", "-config", str(path)],
                                    env=env, cwd=root, stdout=log, stderr=log,
                                    start_new_session=True)
        procs.append(proc)

    def stop_last():
        proc = procs.pop()
        if proc.poll() is None:
            proc.send_signal(signal.SIGINT)
            try:
                proc.wait(timeout=9)
            except subprocess.TimeoutExpired:
                os.killpg(proc.pid, signal.SIGKILL)
                proc.wait()
                raise RuntimeError("agent needed forced cleanup")

    def request(route, method="GET", data=None, raw=False):
        url = "http://%s:%d/v1/%s" % (HOST, server["http"], route)
        body = json.dumps(data).encode() if data is not None else None
        req = urllib.request.Request(url, data=body, headers=headers, method=method)
        with http.open(req, timeout=5) as f:
            payload = f.read()
            return payload if raw else json.loads(payload)

    def wait(label, fn, seconds=35):
        end = time.monotonic() + seconds
        last = None
        while time.monotonic() < end:
            for proc in procs:
                check(proc.poll() is None, "agent exited while waiting for " + label)
            try:
                last = fn()
                if last:
                    return last
            except urllib.error.HTTPError as exc:
                if exc.code not in (404, 500, 503):
                    raise RuntimeError(str(exc) + " " + exc.read().decode()) from exc
                last = exc.read().decode()[:200]
            except (urllib.error.URLError, ConnectionError) as exc:
                last = str(exc)
            time.sleep(0.3)
        raise RuntimeError("timeout waiting for %s (%s)" % (label, last))

    def batch(name, command, count, expected):
        task = {"Name": "probe", "Driver": "raw_exec",
                "Config": {"command": "/bin/sh", "args": ["-c", command]},
                "Resources": {"CPU": 100, "MemoryMB": 32}}
        group = {"Name": "test", "Count": count, "Tasks": [task],
                 "RestartPolicy": {"Attempts": 0, "Mode": "fail"},
                 "ReschedulePolicy": {"Attempts": 0, "Unlimited": False}}
        job = {"ID": name, "Name": name, "Type": "batch",
               "Datacenters": ["dc1"], "TaskGroups": [group]}
        request("jobs", "POST", {"Job": job})

        def allocations():
            items = request("job/" + name + "/allocations")
            if len(items) == count and all(a["ClientStatus"] in ("complete", "failed", "lost") for a in items):
                return items
            return None

        allocs = wait(name, allocations)
        for a in allocs:
            check(a["ClientStatus"] == expected, a["ClientDescription"])
            aid = a["ID"]
            events = a["TaskStates"]["probe"]["Events"]
            exits = [e["ExitCode"] for e in events if e["Type"] == "Terminated"]
            check(exits == [7 if expected == "failed" else 0], str(events)[-600:])
            route = "client/fs/logs/" + aid + "?task=probe&type=stdout&plain=true"
            out = request(route, raw=True)
            check(b"poc-ok" in out, "missing task output")
        request("job/" + name + "?purge=true", "DELETE")
        print(name, count, expected, "verified exit, stdout and purge", flush=True)

    try:
        server = agent("server", {"server": {"enabled": True, "bootstrap_expect": 1}})
        wait("leader", lambda: request("status/leader"))
        headers["X-Nomad-Token"] = request("acl/bootstrap", "PUT")["SecretID"]
        agent("client", {
            "client": {"enabled": True, "servers": ["%s:%d" % (HOST, server["rpc"])],
                       "network_interface": "lo0", "cpu_total_compute": args.compute,
                       "options": {"fingerprint.allowlist": "arch,cpu,host,memory,network,storage,os,signal,nomad,plugins",
                                   "driver.allowlist": "raw_exec"}},
            "plugin": {"raw_exec": {"config": {"enabled": True}}},
        })

        def ready():
            for node in request("nodes"):
                if node["Status"] == "ready" and node["SchedulingEligibility"] == "eligible":
                    info = request("node/" + node["ID"])
                    if info["Drivers"].get("raw_exec", {}).get("Healthy"):
                        return info

        node = wait("client ready with raw_exec", ready)
        cpu = node["NodeResources"]["Cpu"]
        print("ready", node["Attributes"].get("nomad.version"), cpu, flush=True)
        check(cpu["CpuShares"] > 1000, "unexpected CPU capacity")
        if not args.compute:
            attrs = node["Attributes"]
            total = sum(int(attrs["cpu.numcores." + kind]) * int(attrs["cpu.frequency." + kind])
                        for kind in ("power", "efficiency"))
            check(cpu["CpuShares"] == total, "CPU frequency and share mismatch")
        check(cpu["TotalCpuCores"] == os.cpu_count(), "missing CPU cores")
        if args.compute:
            check(cpu["CpuShares"] == args.compute, "CPU override ignored")
        batch("success", "echo poc-ok", 1, "complete")
        batch("parallel", "echo poc-ok; sleep 1", 4, "complete")
        batch("failure", "echo poc-ok; exit 7", 1, "failed")
        batch("recovery", "echo poc-ok", 1, "complete")
        stop_last()
        start("client")
        # A successful task proves that the client is live after the restart.
        wait("client resume", ready)
        batch("restart", "echo poc-ok", 1, "complete")
        check(ready()["ID"] == node["ID"], "client changed")
        check(not request("jobs"), "jobs remain after purge")
    except Exception:
        for log in root.glob("*.log"):
            print(log.name, log.read_text()[-1700:])
        raise
    finally:
        while procs:
            try:
                stop_last()
            except Exception:
                while procs:
                    stop_last()
                raise


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("server", type=Path)
    parser.add_argument("client", type=Path)
    parser.add_argument("--compute", type=int, default=0, choices=[0, 50000])
    args = parser.parse_args()
    check(os.geteuid() != 0, "run as an unprivileged local user")
    args.server, args.client = args.server.resolve(), args.client.resolve()
    with tempfile.TemporaryDirectory(prefix="nomad-poc-", dir="/tmp") as tmp:
        run(Path(tmp), args)
    print("PASS")
