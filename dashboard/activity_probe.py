"""Local process & session probes for Codex, Antigravity, Grok Build, and DeepSeek."""

import json
import os
import re
import sqlite3
import subprocess
import time

HOME = os.path.expanduser("~")


def latest_mtime_files(paths):
    latest = None
    for p in paths:
        try:
            mt = os.path.getmtime(p)
            if latest is None or mt > latest:
                latest = mt
        except OSError:
            pass
    return latest


def fmt_ago(seconds):
    if seconds is None:
        return "无记录"
    s = int(max(0, seconds))
    if s < 60:
        return f"{s}秒前活跃"
    if s < 3600:
        return f"{s // 60}分前活跃"
    if s < 86400:
        return f"{s // 3600}小时前活跃"
    return f"{s // 86400}天前活跃"


def inspect_codex_conversations(now):
    """Read active & recent Codex conversations from ~/.codex/state_5.sqlite + rollout JSONL."""
    db_path = os.path.join(HOME, ".codex", "state_5.sqlite")
    active_convs = []
    latest_age = None
    if not os.path.isfile(db_path):
        return active_convs, latest_age

    try:
        conn = sqlite3.connect(f"file:{db_path}?mode=ro", uri=True, timeout=0.4)
        rows = conn.execute(
            "SELECT id, title, rollout_path, updated_at_ms, cwd "
            "FROM threads WHERE archived=0 "
            "AND (thread_source IS NULL OR thread_source = 'user') "
            "AND attached_thread_parent_id IS NULL "
            "ORDER BY updated_at_ms DESC LIMIT 10"
        ).fetchall()
        conn.close()
    except Exception:
        return active_convs, latest_age

    for tid, title, rpath, ums, cwd in rows:
        db_age = (now - (ums / 1000.0)) if ums else None
        file_age = None
        turn_finished = False
        if rpath and os.path.isfile(rpath):
            try:
                file_age = now - os.path.getmtime(rpath)
                with open(rpath, "rb") as f:
                    f.seek(0, 2)
                    sz = f.tell()
                    f.seek(max(0, sz - 8192))
                    lines = f.read().decode("utf-8", errors="ignore").splitlines()
                for line in reversed(lines):
                    try:
                        obj = json.loads(line)
                        if obj.get("type") == "event_msg":
                            et = (obj.get("payload") or {}).get("type")
                            if et in ("task_complete", "turn_aborted"):
                                turn_finished = True
                                break
                            if et in ("task_started", "user_message", "agent_message", "token_count"):
                                turn_finished = False
                                break
                    except Exception:
                        pass
            except OSError:
                pass

        eff_age = min(a for a in (db_age, file_age) if a is not None) if (db_age is not None or file_age is not None) else None
        if eff_age is not None and (latest_age is None or eff_age < latest_age):
            latest_age = eff_age

        if eff_age is not None and not turn_finished and eff_age <= 600:
            proj = os.path.basename((cwd or "").rstrip("/")) or "Codex"
            short_title = (title or "").strip().replace("\n", " ")[:28]
            active_convs.append({
                "id": tid,
                "project": proj,
                "title": short_title,
                "ageSeconds": int(eff_age),
            })

    return active_convs, latest_age


def read_antigravity_title(cid):
    """Read short sidebar title from ~/.gemini/antigravity/annotations/<cid>.pbtxt."""
    pb = os.path.join(HOME, ".gemini", "antigravity", "annotations", f"{cid}.pbtxt")
    try:
        with open(pb, "r", encoding="utf-8", errors="ignore") as f:
            text = f.read(512)
        m = re.search(r'title:"([^"]+)"', text)
        if m:
            return m.group(1).strip()
    except OSError:
        pass
    return ""


def inspect_antigravity_conversations(now):
    """Count active Antigravity conversations from ~/.gemini/antigravity/brain/*/transcript.jsonl."""
    brain = os.path.join(HOME, ".gemini", "antigravity", "brain")
    active_convs = []
    latest_age = None
    if not os.path.isdir(brain):
        return active_convs, latest_age

    try:
        dirs = []
        for e in os.scandir(brain):
            if e.is_dir() and not e.name.startswith("."):
                tpath = os.path.join(e.path, ".system_generated", "logs", "transcript.jsonl")
                try:
                    dirs.append((os.path.getmtime(tpath), e.name, tpath))
                except OSError:
                    pass
        dirs.sort(reverse=True)
        for mt, cid, tpath in dirs[:15]:
            title = read_antigravity_title(cid)
            if not title:
                # Skip internal subagent conversations (they have no annotations/<cid>.pbtxt title)
                continue
            try:
                age = now - mt
                if latest_age is None or age < latest_age:
                    latest_age = age
                parsed_tail = []
                with open(tpath, "rb") as f:
                    f.seek(0, 2)
                    sz = f.tell()
                    f.seek(max(0, sz - 8192))
                    lines = f.read().decode("utf-8", errors="ignore").splitlines()
                for line in lines:
                    try:
                        parsed_tail.append(json.loads(line))
                    except Exception:
                        pass
                if not parsed_tail:
                    continue
                last_obj = parsed_tail[-1]
                st = last_obj.get("status", "")
                tp = last_obj.get("type", "")
                trunc = last_obj.get("truncated_fields") or []
                has_tool_calls = bool(last_obj.get("tool_calls")) or ("tool_calls" in trunc)
                # If the step immediately before a final PLANNER_RESPONSE was still RUNNING
                # (background command / subagent in flight), hold active for 60s so it doesn't false-alarm.
                prev_running = (
                    len(parsed_tail) >= 2
                    and parsed_tail[-2].get("status") == "RUNNING"
                    and age <= 60
                )
                is_running = (
                    (st in ("RUNNING", "PENDING", "WAITING") and age <= 300)
                    or (tp == "PLANNER_RESPONSE" and has_tool_calls and age <= 300)
                    or (tp not in ("PLANNER_RESPONSE", "SYSTEM_MESSAGE") and age <= 300)
                    or prev_running
                )
                if is_running:
                    active_convs.append({"id": cid, "title": title, "ageSeconds": int(age)})
            except OSError:
                pass
    except OSError:
        pass
    return active_convs, latest_age


def inspect_grok_activity(now, grok_online):
    """Detect active Grok Build inference turns from daemon.log + cursor_agent_stores."""
    grok_daemon_dir = os.path.join(HOME, ".grok", "agent-host-daemon")
    daemon_log = os.path.join(grok_daemon_dir, "daemon.log")
    inference_active = False

    if os.path.isfile(daemon_log):
        try:
            if (now - os.path.getmtime(daemon_log)) <= 300:
                with open(daemon_log, "rb") as f:
                    f.seek(0, 2)
                    sz = f.tell()
                    f.seek(max(0, sz - 32768))
                    tail_lines = f.read().decode("utf-8", errors="ignore").splitlines()
                for line in reversed(tail_lines):
                    if (
                        "Turn terminal blob reads" in line
                        or "Request successful" in line
                    ):
                        inference_active = False
                        break
                    if (
                        "RunInference attempt opened" in line
                        or "Running step" in line
                        or "RunInference invocation=" in line
                        or "nal.tool_call." in line
                    ):
                        inference_active = True
                        break
        except OSError:
            pass

    stores_dir = os.path.join(grok_daemon_dir, "cursor_agent_stores")
    active_sessions = []
    latest_store_mtime = None
    if os.path.isdir(stores_dir):
        try:
            candidates = []
            for entry in os.scandir(stores_dir):
                if entry.is_dir():
                    try:
                        candidates.append((entry.stat().st_mtime, entry.name, entry.path))
                    except OSError:
                        pass
            candidates.sort(reverse=True)
            for dir_mt, sname, spath in candidates[:5]:
                mt = dir_mt
                try:
                    for sub in os.scandir(spath):
                        smt = sub.stat().st_mtime
                        if smt > mt:
                            mt = smt
                except OSError:
                    pass
                if latest_store_mtime is None or mt > latest_store_mtime:
                    latest_store_mtime = mt
                if inference_active and (now - mt) <= 120:
                    active_sessions.append((sname, mt))
        except OSError:
            pass

    active_workspaces = []
    if active_sessions:
        db_path = os.path.join(grok_daemon_dir, "data.sqlite")
        if os.path.isfile(db_path):
            try:
                conn = sqlite3.connect(f"file:{db_path}?mode=ro", uri=True, timeout=0.3)
                for sid, _ in active_sessions:
                    row = conn.execute(
                        "SELECT value FROM ItemTable WHERE key = ?",
                        (f"agentHostDaemon:execConfig:{sid}",),
                    ).fetchone()
                    if row and row[0]:
                        wpaths = json.loads(row[0]).get("workspacePaths") or []
                        if wpaths:
                            wname = os.path.basename(wpaths[0].rstrip("/"))
                            if wname and wname not in active_workspaces:
                                active_workspaces.append(wname)
                conn.close()
            except Exception:
                pass

    grok_mtime = latest_mtime_files([os.path.join(grok_daemon_dir, "data.sqlite-wal"), daemon_log])
    if latest_store_mtime and (grok_mtime is None or latest_store_mtime > grok_mtime):
        grok_mtime = latest_store_mtime
    grok_age = (now - grok_mtime) if grok_mtime else None

    if inference_active:
        g_state, g_label = "working", "工作中"
    elif grok_online:
        g_state, g_label = "idle", "待命"
    else:
        g_state, g_label = "stopped", "未运行"

    session_count = len(active_sessions) if active_sessions else (1 if inference_active else 0)
    grok_convs = []
    if active_sessions:
        for i, (sid, _) in enumerate(active_sessions):
            wname = active_workspaces[i] if i < len(active_workspaces) else (active_workspaces[0] if active_workspaces else "")
            grok_convs.append({"id": sid, "title": wname})
    elif inference_active:
        grok_convs.append({"id": "grok-active", "title": active_workspaces[0] if active_workspaces else ""})

    return {
        "state": g_state,
        "label": g_label,
        "activeSessions": session_count,
        "conversations": grok_convs,
        "workspaces": active_workspaces,
        "activeAgo": "进行中" if g_state == "working" else fmt_ago(grok_age),
        "detail": f"{session_count} 活跃会话" if session_count else ("后台待命" if grok_online else "未运行"),
        "lastActiveSeconds": int(grok_age) if grok_age is not None else None,
    }


def collect_local_activity():
    """Fast (<30ms) background activity probe across all enabled agents."""
    now = time.time()
    cmd_blob = ""
    try:
        cmd_blob = subprocess.check_output(["ps", "-axo", "command="], text=True, timeout=3)
    except Exception:
        pass

    codex_online = (
        "CodexCLI.app/Contents/MacOS/codex" in cmd_blob
        or "Codex (Aperitif" in cmd_blob
        or "/bin/codex " in cmd_blob
    )
    codex_convs, codex_age = inspect_codex_conversations(now)
    c_state, c_label = ("working", "工作中") if codex_convs else (("idle", "待命") if codex_online else ("stopped", "未运行"))
    conv_cnt = len(codex_convs)

    agy_online = "/Applications/Antigravity.app/" in cmd_blob or "/bin/agy" in cmd_blob
    agy_convs, agy_age = inspect_antigravity_conversations(now)
    a_state, a_label = ("working", "工作中") if agy_convs else (("idle", "待命") if agy_online else ("stopped", "未运行"))
    agy_cnt = len(agy_convs)

    grok_online = (
        "grok-agents" in cmd_blob
        or "/Applications/Grok Bot.app/" in cmd_blob
        or "/Applications/Grok Build.app/" in cmd_blob
        or "/Applications/Cursor.app/" in cmd_blob
    )

    return {
        "codex": {
            "state": c_state,
            "label": c_label,
            "activeConversations": conv_cnt,
            "conversations": codex_convs,
            "activeAgo": "进行中" if c_state == "working" else fmt_ago(codex_age),
            "detail": f"{conv_cnt} 个活跃对话" if conv_cnt else ("后台待命" if codex_online else "未运行"),
            "lastActiveSeconds": int(codex_age) if codex_age is not None else None,
        },
        "antigravity": {
            "state": a_state,
            "label": a_label,
            "activeConversations": agy_cnt,
            "conversations": agy_convs,
            "online": agy_online,
            "activeAgo": "进行中" if a_state == "working" else fmt_ago(agy_age),
            "detail": f"{agy_cnt} 个活跃对话" if agy_cnt else ("桌面端在线" if agy_online else "未运行"),
            "lastActiveSeconds": int(agy_age) if agy_age is not None else None,
        },
        "grok": inspect_grok_activity(now, grok_online),
        "deepseek": {
            "state": "cloud",
            "label": "云端",
            "activeAgo": "无本地常驻进程",
            "detail": "云端额度监控",
            "lastActiveSeconds": None,
        },
    }
