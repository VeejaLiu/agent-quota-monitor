package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	grokConvIDRe = regexp.MustCompile(`"?conversationId"?:\s*"([^"]+)"`)
	grokGenRe    = regexp.MustCompile(`"?generationUUID"?:\s*"([^"]+)"`)
	grokReqIDRe  = regexp.MustCompile(`"?requestId"?:\s*"([^"]+)"`)
	grokOrigIDRe = regexp.MustCompile(`"?originalRequestId"?:\s*"([^"]+)"`)
	grokTurnIDRe = regexp.MustCompile(`"?turnId"?:\s*"([^"]+)"`)
	grokSessIDRe = regexp.MustCompile(`"?sessionId"?:\s*"([^"]+)"`)
)

type grokSessionMeta struct {
	Title          string   `json:"title"`
	UpdatedAtMs    int64    `json:"updatedAtMs"`
	WorkspacePaths []string `json:"workspacePaths"`
}

func readGrokSessionMeta(daemonDir, sid string) grokSessionMeta {
	var meta grokSessionMeta
	p := filepath.Join(daemonDir, "sessions", sid, "meta.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return meta
	}
	_ = json.Unmarshal(b, &meta)
	return meta
}

func inspectGrokActivity(home string, now float64, grokOnline bool) map[string]any {
	daemonDir := filepath.Join(home, ".grok", "agent-host-daemon")
	daemonLog := filepath.Join(daemonDir, "daemon.log")

	// Track active turns by generationUUID / requestId -> conversationId.
	activeTurns := map[string]string{}
	var logMt *float64
	if st, err := os.Stat(daemonLog); err == nil {
		v := float64(st.ModTime().UnixNano()) / 1e9
		logMt = &v
		if lines, err := readTailBytes(daemonLog, 512*1024); err == nil {
			for _, l := range lines {
				if strings.Contains(l, "Selected Agent Host turn runtime") {
					cm := grokConvIDRe.FindStringSubmatch(l)
					gm := grokGenRe.FindStringSubmatch(l)
					if len(cm) == 2 && len(gm) == 2 {
						activeTurns[gm[1]] = cm[1]
					}
					continue
				}
				if strings.Contains(l, "Turn terminal blob reads") {
					if tm := grokTurnIDRe.FindStringSubmatch(l); len(tm) == 2 {
						delete(activeTurns, tm[1])
					}
					if sm := grokSessIDRe.FindStringSubmatch(l); len(sm) == 2 {
						for tid, cid := range activeTurns {
							if cid == sm[1] {
								delete(activeTurns, tid)
							}
						}
					}
					continue
				}
				if (strings.Contains(l, "turn-runner:") || strings.Contains(l, "[managed_local_agent_retries]")) &&
					(strings.Contains(l, "Request successful") ||
						strings.Contains(l, "Request failed") ||
						strings.Contains(l, "Request aborted") ||
						strings.Contains(l, "Request cancelled") ||
						strings.Contains(l, "Request canceled")) {
					if rm := grokReqIDRe.FindStringSubmatch(l); len(rm) == 2 {
						delete(activeTurns, rm[1])
					}
					if om := grokOrigIDRe.FindStringSubmatch(l); len(om) == 2 {
						delete(activeTurns, om[1])
					}
				}
			}
		}
	}

	// Deduplicate active session IDs and collect latest log/meta age.
	sessionSet := map[string]bool{}
	for _, sid := range activeTurns {
		sessionSet[sid] = true
	}
	var sessionIDs []string
	for sid := range sessionSet {
		sessionIDs = append(sessionIDs, sid)
	}
	sort.Strings(sessionIDs)

	grokMt := latestMtimeFiles([]string{filepath.Join(daemonDir, "data.sqlite-wal"), daemonLog})
	var grokAge *float64
	if grokMt != nil {
		v := now - *grokMt
		grokAge = &v
	}

	// If daemon.log hasn't moved in >10 minutes, treat stale open turns as dead.
	logAge := 0.0
	if logMt != nil {
		logAge = now - *logMt
	}
	convs := []ConvInfo{}
	workspaces := []string{}
	seenWS := map[string]bool{}
	curActiveMap := map[string]string{}
	diagMap := map[string]map[string]any{}

	if grokOnline && logMt != nil && logAge <= 600 {
		for _, sid := range sessionIDs {
			meta := readGrokSessionMeta(daemonDir, sid)
			ws := ""
			if len(meta.WorkspacePaths) > 0 {
				ws = filepath.Base(strings.TrimRight(meta.WorkspacePaths[0], "/"))
				if ws != "" && !seenWS[ws] {
					seenWS[ws] = true
					workspaces = append(workspaces, ws)
				}
			}
			title := strings.TrimSpace(meta.Title)
			if title == "" {
				title = ws
			}
			ageSec := int(logAge)
			if meta.UpdatedAtMs > 0 {
				a := int(now - float64(meta.UpdatedAtMs)/1000.0)
				if a >= 0 {
					ageSec = a
				}
			}
			convs = append(convs, ConvInfo{
				ID:         sid,
				Project:    ws,
				Title:      title,
				AgeSeconds: ageSec,
			})
			curActiveMap[sid] = title
			diagMap[sid] = map[string]any{
				"reason": "open_turn",
				"logAge": int(logAge),
				"age":    ageSec,
				"ws":     ws,
			}
		}
	}

	trackActiveTransitions("grok", curActiveMap, diagMap)

	state, label := "stopped", "未运行"
	if len(convs) > 0 {
		state, label = "working", "工作中"
	} else if grokOnline {
		state, label = "idle", "待命"
	}

	ago := fmtAgo(grokAge)
	if state == "working" {
		ago = "进行中"
	}
	var lastSec any
	if grokAge != nil {
		lastSec = int(*grokAge)
	}
	return map[string]any{
		"state":             state,
		"label":             label,
		"activeSessions":    len(convs),
		"conversations":     convs,
		"workspaces":        workspaces,
		"activeAgo":         ago,
		"lastActiveSeconds": lastSec,
	}
}
