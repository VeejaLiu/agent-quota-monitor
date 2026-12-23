#!/usr/bin/env python3
"""Lightweight LAN HTTP + UDP discovery server for Agent Quota & Status."""

from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
import socket
import threading
import time
from datetime import datetime, timezone

from activity_probe import collect_local_activity
from quota_fetcher import get_enabled_providers, load_disk_quota_cache, refresh_quotas

PORT = int(os.environ.get("PORT", "8765"))
DISCOVERY_PORT = int(os.environ.get("DISCOVERY_PORT", "8766"))
QUOTA_POLL_INTERVAL = int(os.environ.get("POLL_INTERVAL", "60"))
ACTIVITY_POLL_INTERVAL = 2
BASE_DIR = os.path.dirname(os.path.abspath(__file__))
STATIC_DIR = os.path.join(BASE_DIR, "static")
HOME = os.path.expanduser("~")

for _p in reversed([os.path.join(HOME, ".local", "bin"), "/usr/local/bin", "/opt/homebrew/bin"]):
    if _p not in os.environ.get("PATH", "").split(":"):
        os.environ["PATH"] = f"{_p}:{os.environ.get('PATH', '')}"

_state_lock = threading.Lock()
_state = {
    "updatedAt": None,
    "statusUpdatedAt": None,
    "refreshing": False,
    "providers": {},
    "activity": {},
    "enabledIds": ["codex", "antigravity", "deepseek", "grok"],
}
_refresh_event = threading.Event()
_file_cache_lock = threading.Lock()
_file_cache = {}

MIME_TYPES = {
    ".html": "text/html; charset=utf-8",
    ".css": "text/css; charset=utf-8",
    ".js": "application/javascript; charset=utf-8",
}


def read_cached_asset(rel_path):
    full_path = os.path.join(BASE_DIR, rel_path)
    st = os.stat(full_path)
    with _file_cache_lock:
        entry = _file_cache.get(rel_path)
        if not entry or entry[0] != st.st_mtime:
            with open(full_path, "rb") as f:
                data = f.read()
            _file_cache[rel_path] = (st.st_mtime, data)
            return data
        return entry[1]


def get_ui_version():
    paths = [os.path.join(BASE_DIR, "index.html")]
    if os.path.isdir(STATIC_DIR):
        for name in os.listdir(STATIC_DIR):
            paths.append(os.path.join(STATIC_DIR, name))
    latest = 0
    for p in paths:
        try:
            mt = int(os.path.getmtime(p))
            if mt > latest:
                latest = mt
        except OSError:
            pass
    return latest


def activity_loop():
    while True:
        try:
            act = collect_local_activity()
            enabled = get_enabled_providers()
            with _state_lock:
                _state["activity"] = act
                _state["enabledIds"] = enabled
                _state["statusUpdatedAt"] = datetime.now(timezone.utc).isoformat()
        except Exception:
            pass
        time.sleep(ACTIVITY_POLL_INTERVAL)


def quota_loop():
    while True:
        refresh_quotas(_state_lock, _state)
        _refresh_event.wait(timeout=QUOTA_POLL_INTERVAL)
        _refresh_event.clear()


def udp_discovery_loop():
    sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    sock.setsockopt(socket.SOL_SOCKET, socket.SO_BROADCAST, 1)
    sock.bind(("0.0.0.0", DISCOVERY_PORT))
    while True:
        try:
            data, addr = sock.recvfrom(1024)
            if data.decode("utf-8", errors="ignore").strip().startswith("AGENT_QUOTA_DISCOVER"):
                reply = json.dumps({
                    "service": "agent-quota-dashboard",
                    "name": socket.gethostname().removesuffix(".local"),
                    "port": PORT,
                }, ensure_ascii=False).encode("utf-8")
                sock.sendto(reply, addr)
        except Exception:
            time.sleep(0.2)


class DashboardHandler(BaseHTTPRequestHandler):
    def log_message(self, format, *args):
        pass

    def _safe_write(self, status, content_type, body, extra_headers=None):
        try:
            self.send_response(status)
            self.send_header("Content-Type", content_type)
            self.send_header("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
            self.send_header("Pragma", "no-cache")
            if extra_headers:
                for k, v in extra_headers.items():
                    self.send_header(k, v)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        except (BrokenPipeError, ConnectionResetError):
            pass

    def _send_json(self, payload, status=200):
        self._safe_write(status, "application/json; charset=utf-8", json.dumps(payload, ensure_ascii=False).encode("utf-8"))

    def do_GET(self):
        path = self.path.split("?", 1)[0]

        if path == "/app.apk":
            apk_path = os.path.join(os.path.dirname(BASE_DIR), "android", "AgentMonitor.apk")
            try:
                with open(apk_path, "rb") as f:
                    content = f.read()
                self._safe_write(
                    200,
                    "application/vnd.android.package-archive",
                    content,
                    {"Content-Disposition": 'attachment; filename="AgentMonitor.apk"'},
                )
            except FileNotFoundError:
                self.send_error(404, "AgentMonitor.apk not found")
            return

        if path == "/api/info":
            self._send_json({
                "service": "agent-quota-dashboard",
                "name": socket.gethostname().removesuffix(".local"),
                "port": PORT,
            })
            return

        if path == "/api/usage":
            with _state_lock:
                enabled_ids = list(_state["enabledIds"])
                prov_map = dict(_state["providers"])
                act_map = dict(_state["activity"])
                updated_at = _state["updatedAt"]
                status_at = _state["statusUpdatedAt"]
                refreshing = _state["refreshing"]

            cards = []
            for pid in enabled_ids:
                item = dict(prov_map[pid]) if pid in prov_map else {"provider": pid, "loading": True}
                if pid in act_map:
                    item["activity"] = act_map[pid]
                cards.append(item)

            self._send_json({
                "updatedAt": updated_at,
                "statusUpdatedAt": status_at,
                "refreshing": refreshing,
                "uiVersion": get_ui_version(),
                "providers": cards,
            })
            return

        if path == "/":
            try:
                self._safe_write(200, MIME_TYPES[".html"], read_cached_asset("index.html"))
            except FileNotFoundError:
                self.send_error(404, "index.html not found")
            return

        if path.startswith("/static/"):
            fname = os.path.basename(path)
            ext = os.path.splitext(fname)[1]
            if ext in MIME_TYPES:
                try:
                    self._safe_write(200, MIME_TYPES[ext], read_cached_asset(os.path.join("static", fname)))
                    return
                except FileNotFoundError:
                    pass

        self.send_error(404, "Not Found")

    def do_POST(self):
        if self.path.split("?", 1)[0] == "/api/refresh":
            _refresh_event.set()
            self._send_json({"ok": True})
            return
        self.send_error(404, "Not Found")


class ReusableHTTPServer(ThreadingHTTPServer):
    allow_reuse_address = True
    daemon_threads = True


def main():
    load_disk_quota_cache(_state)
    try:
        _state["enabledIds"] = get_enabled_providers()
        _state["activity"] = collect_local_activity()
        _state["statusUpdatedAt"] = datetime.now(timezone.utc).isoformat()
    except Exception:
        pass

    threading.Thread(target=activity_loop, daemon=True).start()
    threading.Thread(target=quota_loop, daemon=True).start()
    threading.Thread(target=udp_discovery_loop, daemon=True).start()

    server = ReusableHTTPServer(("0.0.0.0", PORT), DashboardHandler)
    print(f"Agent Quota Dashboard listening on http://0.0.0.0:{PORT}", flush=True)
    server.serve_forever()


if __name__ == "__main__":
    main()
