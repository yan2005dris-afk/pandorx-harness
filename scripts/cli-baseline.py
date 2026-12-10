"""Run with python3 scripts/cli-baseline.py /absolute/path/to/pandorx."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
from time import perf_counter

binary = str(Path(sys.argv[1]).resolve())
task = "Read the baseline ticket and report its title."


def measure(label, operation):
    start = perf_counter()
    result = operation()
    print(f"{label}: {(perf_counter() - start) * 1000:.2f} ms")
    return result


with tempfile.TemporaryDirectory() as directory:
    work = Path(directory)
    env = {"PATH": os.environ["PATH"], "HOME": directory,
           "PANDORX_HOME": str(work / ".pandorx"), "PANDORX_WORKSPACE": directory}

    def cli(*args, data=None):
        result = subprocess.run([binary, *args], cwd=work, env=env, text=True,
                                input=json.dumps(data) if data is not None else None,
                                capture_output=True, timeout=30)
        if result.returncode:
            raise RuntimeError(result.stderr)
        return result.stdout

    ticket = work / "pdd/plan/baseline.md"
    ticket.parent.mkdir(parents=True)
    ticket.write_text("# Baseline ticket\n\nStatus: plan\n")
    cli("delegation", "allow", "--reason", "isolated baseline fixture")
    for role in ("implementer", "reviewer"):
        profile = work / "profile.json"
        profile.write_text(json.dumps(dict(id=role, description=role, version="1.0.0",
                                           provider="mock", model="baseline")))
        cli("capability", "profile", "register", "--global", "--file", str(profile))

    server = subprocess.Popen([binary, "mcp", "stdio", "--provider=mock"], cwd=work,
                              env=env, text=True, stdin=subprocess.PIPE, stdout=subprocess.PIPE)
    sequence = 0

    def rpc(method, params, notify=False):
        global sequence
        msg = dict(jsonrpc="2.0", method=method, params=params)
        if not notify:
            sequence += 1
            msg["id"] = sequence
        server.stdin.write(json.dumps(msg) + "\n")
        server.stdin.flush()
        if not notify:
            reply = json.loads(server.stdout.readline())
            assert reply["id"] == sequence, reply
            return reply["result"]

    def call(name, **args):
        result = rpc("tools/call", dict(name=name, arguments=args))
        assert not result.get("isError"), result
        if "structuredContent" in result:
            return result["structuredContent"]
        return json.loads(result["content"][0]["text"])

    try:
        rpc("initialize", dict(protocolVersion="2025-11-25", capabilities={},
                               clientInfo=dict(name="baseline", version="1")))
        rpc("notifications/initialized", {}, notify=True)
        call("remember_project", category="decision", title="Baseline decision",
             content="Fixture chooses basalt.", source_url="pdd/plan/baseline.md")
        source_url = "pdd/plan/baseline.md"
        for command, payload in [("remember-project", {"category": "decision"}),
                                 ("remember-knowledge", {"query": "unsourced"})]:
            payload.update(title="Unsourced", content="Fixture")
            missing_source = subprocess.run([binary, command], cwd=work, env=env,
                                            input=json.dumps(payload), capture_output=True, text=True)
            assert missing_source.returncode and not missing_source.stdout
            assert "source_url" in missing_source.stderr
        stored = json.loads(cli("remember-project", data=dict(category="decision", title="Granite",
                                content="A second fixture.", source_url=source_url)))
        ref = dict(scope="project", kind="decision", id=stored["id"])
        target = dict(scope="project", kind="pdd_work_item", id="baseline")
        edge = dict(source=ref, target=target, type="related_to")
        assert json.loads(cli("create-relation", data=edge))["relation"]["provenance"] == "agent"
        linked = json.loads(cli("get-related-records", data=dict(reference=ref)))
        assert linked == call("get_related_records", reference=ref) and linked["count"] == 1
        finding = dict(query="granite cache", title="Granite cache", content="Granite cache fixture.",
                       source_url=source_url)
        assert json.loads(cli("remember-knowledge", data=finding))["stored"]
        search = json.loads(cli("search-knowledge", "granite cache", "--json"))
        assert search == call("search_knowledge", query="granite cache") and search["matches"]
        profile.write_text(json.dumps(dict(id="implementer", description="local override",
                                          version="1.0.0", provider="mock", model="local")))
        cli("capability", "profile", "register", "--file", str(profile))
        profile.write_text(json.dumps(dict(id="workspace-only", version="1.0.0",
                                          provider="mock", model="standalone")))
        cli("capability", "profile", "register", "--file", str(profile))
        catalog = json.loads(cli("list-roles"))
        assert catalog["roles"] == call("list_roles")["roles"]
        assert "mock" in catalog["providers"]
        assert any(r["source"] == "workspace" and r["model"] == "baseline" for r in catalog["roles"])
        other = work / "other"
        other.mkdir()
        assert json.loads(cli("remember-project", "--workspace", str(other),
                              data=dict(category="decision", title="Other",
                                        content="workspace fixture", source_url=source_url)))["stored"]
        assert not json.loads(cli("memory", "search", "granite", "--json", "--workspace", str(other)))
        assert any(r["id"] == "workspace-only" and r["source"] == "workspace" for r in catalog["roles"])
        assert json.loads(cli("list-skills")) == call("list_available_skills")
        hits = measure("MCP memory", lambda: call("search_memory", query="basalt", category="decision"))
        rows = measure("CLI memory", lambda: json.loads(cli("memory", "search", "basalt",
                       "--source", "memory", "--category", "decision", "--json")))
        assert len(rows) == hits["count"] == 1 and rows == hits["results"]
        decision = rows[0]["document"]
        assert (decision["title"], decision["category"], decision["source"]) == (
            "Baseline decision", "decision", "memory")
        item = measure("MCP ticket", lambda: call("read_work_item", slug="baseline"))
        assert "Baseline ticket" in json.dumps(item)
        cli_item = measure("CLI ticket", lambda: json.loads(cli("pdd", "read", "baseline")))
        assert cli_item == item
        go_file = work / "fixture.go"
        go_file.write_text("package fixture\nfunc Basalt() {}\nfunc Granite() {}\n")
        outline = json.loads(cli("code", "outline", "fixture.go", "--max-results", "1"))
        expected = call("code_outline", file_path="fixture.go", max_results=1)
        for response in (outline, expected):
            for symbol in response["symbols"]:
                symbol.pop("updated_at", None)
        assert outline == expected and outline["count"] == 1 and outline["truncated"]
        assert json.loads(cli("code", "lookup", "unindexed")) == call("lookup_symbol", symbol="unindexed")
        nav = json.loads(cli("code", "navigate", "definition", "README.txt", "--line", "1", "--column", "1"))
        assert nav == call("navigate_code", operation="definition", file_path="README.txt", line=1, column=1)
        assert nav["status"] != "ok"
        for label, run in [
            ("CLI delegate", lambda: json.loads(cli("delegate", "--role", "implementer", "--task", task))),
            ("MCP delegate", lambda: call("delegate", role="implementer", task=task, ticket="baseline")),
        ]:
            result = measure(label, run)
            assert result["provider"] == "mock" and result["model"] == "baseline", result
            assert result["state"] == "awaiting_review_approval" and result["lineage_id"], result
    finally:
        server.stdin.close()
        server.wait(timeout=10)
