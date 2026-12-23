"""CodexBar quota fetcher, disk cache, and DeepSeek 7-day spend tracker."""

import json
import os
import re
import subprocess
import threading
import time
from datetime import datetime, timedelta, timezone

BASE_DIR = os.path.dirname(os.path.abspath(__file__))
CONFIG_PATH = os.path.expanduser("~/.config/codexbar/config.json")
QUOTA_CACHE_PATH = os.path.join(BASE_DIR, "quota_cache.json")
DEEPSEEK_HISTORY_PATH = os.path.join(BASE_DIR, "deepseek_history.json")


def get_enabled_providers():
    preferred_order = ["codex", "antigravity", "deepseek", "grok"]
    try:
        with open(CONFIG_PATH, "r", encoding="utf-8") as f:
            cfg = json.load(f)
        enabled_set = {p["id"] for p in cfg.get("providers", []) if p.get("enabled")}
        ordered = [pid for pid in preferred_order if pid in enabled_set]
        for p in cfg.get("providers", []):
            if p.get("enabled") and p["id"] not in ordered:
                ordered.append(p["id"])
        return ordered or preferred_order
    except Exception:
        return preferred_order


def load_disk_quota_cache(state):
    if not os.path.isfile(QUOTA_CACHE_PATH):
        return
    try:
        with open(QUOTA_CACHE_PATH, "r", encoding="utf-8") as f:
            saved = json.load(f)
        if isinstance(saved.get("providers"), dict):
            state["providers"] = saved["providers"]
            state["updatedAt"] = saved.get("updatedAt")
    except Exception:
        pass


def save_disk_quota_cache(state_lock, state):
    try:
        with state_lock:
            payload = {
                "updatedAt": state["updatedAt"],
                "providers": state["providers"],
            }
        tmp = QUOTA_CACHE_PATH + ".tmp"
        with open(tmp, "w", encoding="utf-8") as f:
            json.dump(payload, f, ensure_ascii=False)
        os.replace(tmp, QUOTA_CACHE_PATH)
    except Exception:
        pass


def update_deepseek_stats(item):
    """Parse DeepSeek ¥ balance and maintain local 7-day spend history."""
    desc = ((item.get("usage") or {}).get("primary") or {}).get("resetDescription") or ""
    m_total = re.search(r"[¥￥]\s*(\d+(?:\.\d+)?)", desc)
    if not m_total:
        return
    balance = float(m_total.group(1))
    m_paid = re.search(r"Paid:\s*[¥￥]\s*(\d+(?:\.\d+)?)", desc)
    m_grant = re.search(r"Granted:\s*[¥￥]\s*(\d+(?:\.\d+)?)", desc)
    paid = float(m_paid.group(1)) if m_paid else balance
    granted = float(m_grant.group(1)) if m_grant else 0.0

    today_key = datetime.now().strftime("%Y-%m-%d")
    hist = {"days": {}}
    if os.path.isfile(DEEPSEEK_HISTORY_PATH):
        try:
            with open(DEEPSEEK_HISTORY_PATH, "r", encoding="utf-8") as f:
                hist = json.load(f)
        except Exception:
            hist = {"days": {}}

    days = hist.setdefault("days", {})
    rec = days.get(today_key)
    if not rec:
        prev_keys = sorted(k for k in days.keys() if k < today_key)
        start_bal = days[prev_keys[-1]].get("current", balance) if prev_keys else balance
        if balance > start_bal:
            start_bal = balance
        rec = {"start": start_bal, "current": balance, "spent": round(max(0.0, start_bal - balance), 2)}
    else:
        start_bal = rec.get("start", balance)
        if balance > start_bal:
            start_bal = balance
        spent = round(max(0.0, start_bal - balance), 2)
        rec = {"start": start_bal, "current": balance, "spent": spent}
    days[today_key] = rec

    cutoff = (datetime.now() - timedelta(days=14)).strftime("%Y-%m-%d")
    for k in list(days.keys()):
        if k < cutoff:
            del days[k]

    try:
        tmp = DEEPSEEK_HISTORY_PATH + ".tmp"
        with open(tmp, "w", encoding="utf-8") as f:
            json.dump(hist, f, ensure_ascii=False)
        os.replace(tmp, DEEPSEEK_HISTORY_PATH)
    except Exception:
        pass

    last_7_spends = []
    for i in range(6, -1, -1):
        dk = (datetime.now() - timedelta(days=i)).strftime("%Y-%m-%d")
        last_7_spends.append(float((days.get(dk) or {}).get("spent", 0.0)))

    max_sp = max(last_7_spends) if any(s > 0 for s in last_7_spends) else 0.0
    if max_sp > 0:
        sparkline = [max(14, int(round((s / max_sp) * 100))) for s in last_7_spends]
    else:
        sparkline = [18, 18, 18, 18, 18, 18, 24]

    nonzero = [s for s in last_7_spends if s > 0]
    avg_daily = (sum(nonzero) / len(nonzero)) if nonzero else 0.0
    days_left = int(round(balance / avg_daily)) if avg_daily >= 0.05 else None

    item["deepseekStats"] = {
        "balance": balance,
        "paid": paid,
        "granted": granted,
        "todaySpend": rec["spent"],
        "daysLeft": days_left,
        "sparkline": sparkline,
    }


def fetch_provider(provider_id):
    for attempt in range(2):
        try:
            proc = subprocess.run(
                ["codexbar", "usage", "--provider", provider_id, "--status", "--format", "json"],
                capture_output=True,
                text=True,
                timeout=45,
            )
            stdout = (proc.stdout or "").strip()
            stderr = (proc.stderr or "").strip()
            if stdout.startswith("[") or stdout.startswith("{"):
                parsed = json.loads(stdout)
                if isinstance(parsed, list) and parsed:
                    item = parsed[0]
                elif isinstance(parsed, dict):
                    item = parsed
                else:
                    item = {"provider": provider_id, "error": "Empty response"}
                if "provider" not in item:
                    item["provider"] = provider_id
                if provider_id == "antigravity" and item.get("source") == "offline" and attempt == 0:
                    time.sleep(2)
                    continue
                if provider_id == "deepseek":
                    update_deepseek_stats(item)
                return item
            msg = stderr or stdout or f"Exit code {proc.returncode}"
            if msg.startswith("Error: "):
                msg = msg[7:]
            return {"provider": provider_id, "status": "error", "error": msg}
        except subprocess.TimeoutExpired:
            if attempt == 0:
                continue
            return None
        except Exception as exc:
            return {"provider": provider_id, "status": "error", "error": str(exc)}
    return None


def refresh_quotas(state_lock, state):
    with state_lock:
        if state["refreshing"]:
            return
        state["refreshing"] = True

    try:
        provider_ids = get_enabled_providers()
        threads = []

        def worker(pid):
            res = fetch_provider(pid)
            if res is None:
                return
            with state_lock:
                prev = state["providers"].get(pid)
                if res.get("source") == "offline" and prev and prev.get("source") != "offline" and not prev.get("error"):
                    merged = dict(prev)
                    merged["stale"] = True
                    state["providers"][pid] = merged
                else:
                    res["stale"] = False
                    state["providers"][pid] = res
                state["updatedAt"] = datetime.now(timezone.utc).isoformat()

        for pid in provider_ids:
            t = threading.Thread(target=worker, args=(pid,), daemon=True)
            t.start()
            threads.append(t)

        for t in threads:
            t.join(timeout=55)

        save_disk_quota_cache(state_lock, state)
    finally:
        with state_lock:
            state["refreshing"] = False
