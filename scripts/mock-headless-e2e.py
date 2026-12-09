#!/usr/bin/env python3
"""Local mock for the headless ANQIONG autopilot end-to-end check.

One process exposes both:
  * a tiny HTTP target with a `server: uvicorn` header;
  * an OpenAI-compatible `/v1/chat/completions` endpoint that emits Planner,
    list_intents, start_intent, http_request, exec_command and final messages.

This is a test harness, not a real model or a real competition platform.
"""
import json
import re
import sys
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

CALLS = {"n": 0}
LOCK = threading.Lock()
INTENT = {"id": ""}


def chat_response(message, prompt=100, completion=20, finish="stop"):
    return {
        "id": "chatcmpl-mock",
        "object": "chat.completion",
        "created": 1,
        "model": "mock-headless",
        "choices": [{"index": 0, "message": message, "finish_reason": finish}],
        "usage": {
            "prompt_tokens": prompt,
            "completion_tokens": completion,
            "total_tokens": prompt + completion,
        },
    }


def tool_call(name, args, idx=1):
    with LOCK:
        CALLS["n"] += 1
        call_id = f"call_{CALLS['n']}"
    return {
        "role": "assistant",
        "content": "",
        "tool_calls": [{
            "id": call_id,
            "type": "function",
            "function": {"name": name, "arguments": json.dumps(args, ensure_ascii=False)},
        }],
    }


def last_tool_name(messages):
    for m in reversed(messages):
        if m.get("role") == "tool":
            return m.get("name") or ""
    return ""


def last_tool_content(messages):
    for m in reversed(messages):
        if m.get("role") == "tool":
            return m.get("content") or ""
    return ""


def extract_intent_id(content):
    # list_intents returns a JSON array; the first id is enough for the mock.
    m = re.search(r'"id"\s*:\s*"([^"]+)"', content)
    return m.group(1) if m else ""


def choose_message(messages):
    tool = last_tool_name(messages)
    if tool == "list_intents":
        iid = extract_intent_id(last_tool_content(messages))
        if iid:
            INTENT["id"] = iid
        return tool_call("start_intent", {"id": INTENT["id"]})
    if tool == "start_intent":
        return tool_call("http_request", {
            "method": "PUT",
            "url": "http://127.0.0.1:18080/probe",
            "content_type": "application/json",
            "body": '{"headless":true}',
            "intent_id": INTENT["id"],
        })
    if tool == "http_request":
        return tool_call("exec_command", {
            "command": "echo HEADLESS_OK",
            "intent_id": INTENT["id"],
        })
    if tool == "exec_command":
        return {
            "role": "assistant",
            "content": "E2E 完成：Planner 计划、意图启动、PUT /probe 与 exec_command 均已执行；目标响应头为 uvicorn，未将其误判为 Apache。",
        }
    # First Worker turn after Planner: inspect the persisted intent IDs.
    return tool_call("list_intents", {"limit": 10})


class Handler(BaseHTTPRequestHandler):
    server_version = "mock-target"
    sys_version = ""

    def log_message(self, fmt, *args):
        print("[mock] " + (fmt % args), file=sys.stderr, flush=True)

    def _send(self, code, body, content_type="text/html; charset=utf-8", extra=None):
        self.send_response(code)
        self.send_header("Server", "uvicorn")
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(body.encode("utf-8"))))
        if extra:
            for k, v in extra.items():
                self.send_header(k, v)
        self.end_headers()
        self.wfile.write(body.encode("utf-8"))

    def do_GET(self):
        if self.path == "/":
            self._send(200, "<html><title>Jobs</title><a href='/docs'>Swagger</a></html>")
        elif self.path in ("/docs", "/openapi.json"):
            self._send(200, "{}", "application/json")
        else:
            self._send(404, "not found")

    def do_PUT(self):
        raw = self.rfile.read(int(self.headers.get("Content-Length", "0") or 0))
        self._send(200, json.dumps({"ok": True, "method": "PUT", "body": raw.decode("utf-8", "replace")}), "application/json")

    def do_POST(self):
        raw = self.rfile.read(int(self.headers.get("Content-Length", "0") or 0))
        if self.path.endswith("/chat/completions"):
            req = json.loads(raw or "{}")
            messages = req.get("messages") or []
            for m in messages:
                if m.get("role") == "tool":
                    print("[mock] tool-result %s: %s" % (m.get("name"), (m.get("content") or "")[:400]), file=sys.stderr, flush=True)
            planner = any("你现在是 Planner" in (m.get("content") or "") for m in messages)
            if planner:
                plan = {
                    "hypotheses": [{
                        "priority": 1,
                        "goal": "验证 /probe 的 PUT 处理与工作区执行",
                        "precondition": "目标首页可访问",
                        "action": "PUT /probe，再用 exec_command 检查工作区",
                        "stop_condition": "收到 200 且命令退出码为 0",
                        "negative_control": "对比 404 路径",
                        "requires": [],
                        "blocked": False,
                    }],
                    "gaps": [],
                }
                msg = {"role": "assistant", "content": json.dumps(plan, ensure_ascii=False)}
                out = chat_response(msg)
            else:
                msg = choose_message(messages)
                out = chat_response(msg, finish="tool_calls" if msg.get("tool_calls") else "stop")
            body = json.dumps(out, ensure_ascii=False).encode("utf-8")
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
            return
        self._send(200, json.dumps({"ok": True}), "application/json")


if __name__ == "__main__":
    port = int(sys.argv[1]) if len(sys.argv) > 1 else 18080
    ThreadingHTTPServer(("127.0.0.1", port), Handler).serve_forever()
