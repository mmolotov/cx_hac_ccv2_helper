#!/usr/bin/env python3
"""Try the working tree on a real HAC: build it, run it as the MCP server <server> registered in Claude Code, call tools.

usage: mcp-call.py <server> '[["uptime", {"environment": "d1"}], ...]'

The registration brings the project and the command for the vault password. Only read-only tools: Groovy and changes
are refused here, production is refused by the server, because this client cannot ask the user."""
import json
import os
import pathlib
import subprocess
import sys
import tempfile
import threading
import time

READ_ONLY = {"cronjobs", "flexsearch", "prop_get", "uptime"}


def registration(name):
    config = pathlib.Path(os.environ.get("CLAUDE_CONFIG_DIR", pathlib.Path.home()), ".claude.json")
    config = json.loads(config.read_text())
    servers = {n: s for scope in [config, *config.get("projects", {}).values()]
               for n, s in scope.get("mcpServers", {}).items() if os.path.basename(s.get("command", "")) == "hac"}
    if name not in servers:
        sys.exit(f"no hac server {name!r} in Claude Code, there are: {', '.join(sorted(servers)) or 'none'}")
    return servers[name]


def main(name, calls):
    if not {tool for tool, _ in calls} <= READ_ONLY:
        sys.exit(f"only read-only tools: {', '.join(sorted(READ_ONLY))}")
    server = registration(name)
    with tempfile.TemporaryDirectory() as tmp:
        root = pathlib.Path(__file__).parents[2]
        subprocess.run(["go", "build", "-o", f"{tmp}/hac", "."], cwd=root, check=True)
        process = subprocess.Popen([f"{tmp}/hac", *server["args"]], env={**os.environ, **server.get("env", {})},
                                   stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, bufsize=1)
        timer = threading.Timer(100, process.kill)
        timer.daemon = True  # or a failed run would wait for it
        timer.start()

        def request(method, params, **id_):
            process.stdin.write(json.dumps({"jsonrpc": "2.0", "method": method, "params": params, **id_}) + "\n")
            if not id_:
                return None
            for line in process.stdout:
                answer = json.loads(line)
                if answer.get("id") == id_["id"]:
                    return answer.get("result") or {"isError": True, "content": [{"text": str(answer.get("error"))}]}
            sys.exit("the server ended without an answer")

        request("initialize", {"protocolVersion": "2025-06-18", "capabilities": {},
                               "clientInfo": {"name": "mcp-call", "version": "0"}}, id=0)
        request("notifications/initialized", {})
        for i, (tool, args) in enumerate(calls, 1):
            start = time.time()
            result = request("tools/call", {"name": tool, "arguments": args}, id=i)
            print(f"### {tool} {json.dumps(args)}: {'failed' if result.get('isError') else 'ok'}, {time.time() - start:.1f} s")
            print("".join(c.get("text", "") for c in result["content"]).rstrip() + "\n")
        process.stdin.close()
        process.wait(10)


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    main(sys.argv[1], json.loads(sys.argv[2]))
