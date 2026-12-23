package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type ConvInfo struct {
	ID         string `json:"id"`
	Project    string `json:"project,omitempty"`
	Title      string `json:"title,omitempty"`
	AgeSeconds int    `json:"ageSeconds"`
}

var pbTitleRe = regexp.MustCompile(`title:"([^"]+)"`)

func fmtAgo(seconds *float64) string {
	if seconds == nil {
		return "无记录"
	}
	s := int(*seconds)
	if s < 0 {
		s = 0
	}
	if s < 60 {
		return fmt.Sprintf("%d秒前活跃", s)
	}
	if s < 3600 {
		return fmt.Sprintf("%d分前活跃", s/60)
	}
	if s < 86400 {
		return fmt.Sprintf("%d小时前活跃", s/3600)
	}
	return fmt.Sprintf("%d天前活跃", s/86400)
}

func latestMtimeFiles(paths []string) *float64 {
	var latest *float64
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil {
			mt := float64(st.ModTime().UnixNano()) / 1e9
			if latest == nil || mt > *latest {
				v := mt
				latest = &v
			}
		}
	}
	return latest
}

func readTailBytes(path string, maxBytes int64) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	sz := st.Size()
	start := sz - maxBytes
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, 0); err != nil {
		return nil, err
	}
	buf := make([]byte, sz-start)
	n, _ := f.Read(buf)
	return strings.Split(string(buf[:n]), "\n"), nil
}

func querySQLite(dbPath, sql string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sqlite3", "-readonly", "-separator", "\t", dbPath, "PRAGMA busy_timeout=300; "+sql)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return ""
	}
	return strings.TrimSpace(out.String())
}

func inspectCodexConversations(home string, now float64) ([]ConvInfo, *float64) {
	dbPath := filepath.Join(home, ".codex", "state_5.sqlite")
	active := []ConvInfo{}
	var latestAge *float64
	if _, err := os.Stat(dbPath); err != nil {
		return active, latestAge
	}

	raw := querySQLite(dbPath,
		"SELECT id, replace(replace(coalesce(title,''), char(10), ' '), char(9), ' '), coalesce(rollout_path,''), coalesce(updated_at_ms,0), coalesce(cwd,'') "+
			"FROM threads WHERE archived=0 AND (thread_source IS NULL OR thread_source='user') AND attached_thread_parent_id IS NULL "+
			"ORDER BY updated_at_ms DESC LIMIT 10;")
	if raw == "" {
		return active, latestAge
	}

	for _, line := range strings.Split(raw, "\n") {
		parts := strings.SplitN(line, "\t", 5)
		if len(parts) < 5 {
			continue
		}
		tid, title, rpath, umsStr, cwd := parts[0], parts[1], parts[2], parts[3], parts[4]
		ums, _ := strconv.ParseFloat(umsStr, 64)
		var dbAge *float64
		if ums > 0 {
			v := now - (ums / 1000.0)
			dbAge = &v
		}

		var fileAge *float64
		turnFinished := false
		if rpath != "" {
			if st, err := os.Stat(rpath); err == nil {
				v := now - float64(st.ModTime().UnixNano())/1e9
				fileAge = &v
				if lines, err := readTailBytes(rpath, 8192); err == nil {
					for i := len(lines) - 1; i >= 0; i-- {
						var obj map[string]any
						if json.Unmarshal([]byte(lines[i]), &obj) != nil {
							continue
						}
						if obj["type"] == "event_msg" {
							if payload, ok := obj["payload"].(map[string]any); ok {
								et, _ := payload["type"].(string)
								if et == "task_complete" || et == "turn_aborted" {
									turnFinished = true
									break
								}
								if et == "task_started" || et == "user_message" || et == "agent_message" || et == "token_count" {
									turnFinished = false
									break
								}
							}
						}
					}
				}
			}
		}

		var effAge *float64
		if dbAge != nil && fileAge != nil {
			m := *dbAge
			if *fileAge < m {
				m = *fileAge
			}
			effAge = &m
		} else if dbAge != nil {
			effAge = dbAge
		} else if fileAge != nil {
			effAge = fileAge
		}

		if effAge != nil && (latestAge == nil || *effAge < *latestAge) {
			v := *effAge
			latestAge = &v
		}
		if effAge != nil && !turnFinished && *effAge <= 600 {
			proj := filepath.Base(strings.TrimRight(cwd, "/"))
			if proj == "" || proj == "." {
				proj = "Codex"
			}
			runes := []rune(strings.TrimSpace(title))
			if len(runes) > 28 {
				runes = runes[:28]
			}
			active = append(active, ConvInfo{
				ID:         tid,
				Project:    proj,
				Title:      string(runes),
				AgeSeconds: int(*effAge),
			})
		}
	}
	return active, latestAge
}

func readAntigravityTitle(home, cid string) string {
	pb := filepath.Join(home, ".gemini", "antigravity", "annotations", cid+".pbtxt")
	b, err := os.ReadFile(pb)
	if err != nil {
		return ""
	}
	if len(b) > 512 {
		b = b[:512]
	}
	if m := pbTitleRe.FindSubmatch(b); len(m) == 2 {
		return strings.TrimSpace(string(m[1]))
	}
	return ""
}

func inspectAntigravityConversations(home string, now float64) ([]ConvInfo, *float64) {
	brain := filepath.Join(home, ".gemini", "antigravity", "brain")
	active := []ConvInfo{}
	var latestAge *float64

	entries, err := os.ReadDir(brain)
	if err != nil {
		return active, latestAge
	}

	type candidate struct {
		mt    float64
		cid   string
		tpath string
	}
	var cands []candidate
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		tp := filepath.Join(brain, e.Name(), ".system_generated", "logs", "transcript.jsonl")
		if st, err := os.Stat(tp); err == nil {
			cands = append(cands, candidate{
				mt:    float64(st.ModTime().UnixNano()) / 1e9,
				cid:   e.Name(),
				tpath: tp,
			})
		}
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].mt > cands[j].mt })
	if len(cands) > 15 {
		cands = cands[:15]
	}

	for _, c := range cands {
		title := readAntigravityTitle(home, c.cid)
		if title == "" {
			continue
		}
		age := now - c.mt
		if latestAge == nil || age < *latestAge {
			v := age
			latestAge = &v
		}
		lines, err := readTailBytes(c.tpath, 131072)
		if err != nil {
			continue
		}
		var parsed []map[string]any
		for _, l := range lines {
			var obj map[string]any
			if json.Unmarshal([]byte(l), &obj) == nil {
				parsed = append(parsed, obj)
			}
		}
		if len(parsed) == 0 {
			continue
		}
		last := parsed[len(parsed)-1]
		st, _ := last["status"].(string)
		tp, _ := last["type"].(string)
		hasToolCalls := last["tool_calls"] != nil
		if trunc, ok := last["truncated_fields"].([]any); ok {
			for _, f := range trunc {
				if f == "tool_calls" {
					hasToolCalls = true
				}
			}
		}
		prevRunning := len(parsed) >= 2 && parsed[len(parsed)-2]["status"] == "RUNNING" && age <= 60
		isRunning := ((st == "RUNNING" || st == "PENDING" || st == "WAITING") && age <= 300) ||
			(tp == "PLANNER_RESPONSE" && hasToolCalls && age <= 300) ||
			(tp == "SYSTEM_MESSAGE" && age <= 60) ||
			(tp != "PLANNER_RESPONSE" && tp != "SYSTEM_MESSAGE" && age <= 300) ||
			prevRunning
		if isRunning {
			active = append(active, ConvInfo{ID: c.cid, Title: title, AgeSeconds: int(age)})
		}
	}
	return active, latestAge
}

func inspectGrokActivity(home string, now float64, grokOnline bool) map[string]any {
	daemonDir := filepath.Join(home, ".grok", "agent-host-daemon")
	daemonLog := filepath.Join(daemonDir, "daemon.log")
	inferenceActive := false

	if st, err := os.Stat(daemonLog); err == nil {
		if now-float64(st.ModTime().UnixNano())/1e9 <= 300 {
			if lines, err := readTailBytes(daemonLog, 32768); err == nil {
				for i := len(lines) - 1; i >= 0; i-- {
					l := lines[i]
					if strings.Contains(l, "Turn terminal blob reads") || strings.Contains(l, "Request successful") {
						inferenceActive = false
						break
					}
					if strings.Contains(l, "RunInference attempt opened") || strings.Contains(l, "Running step") ||
						strings.Contains(l, "RunInference invocation=") || strings.Contains(l, "nal.tool_call.") {
						inferenceActive = true
						break
					}
				}
			}
		}
	}

	storesDir := filepath.Join(daemonDir, "cursor_agent_stores")
	var activeSessions []string
	var latestStoreMt *float64
	if entries, err := os.ReadDir(storesDir); err == nil {
		type sc struct {
			mt   float64
			name string
			path string
		}
		var cands []sc
		for _, e := range entries {
			if e.IsDir() {
				if info, err := e.Info(); err == nil {
					cands = append(cands, sc{float64(info.ModTime().UnixNano()) / 1e9, e.Name(), filepath.Join(storesDir, e.Name())})
				}
			}
		}
		sort.Slice(cands, func(i, j int) bool { return cands[i].mt > cands[j].mt })
		if len(cands) > 5 {
			cands = cands[:5]
		}
		for _, c := range cands {
			mt := c.mt
			if subs, err := os.ReadDir(c.path); err == nil {
				for _, s := range subs {
					if info, err := s.Info(); err == nil {
						smt := float64(info.ModTime().UnixNano()) / 1e9
						if smt > mt {
							mt = smt
						}
					}
				}
			}
			if latestStoreMt == nil || mt > *latestStoreMt {
				v := mt
				latestStoreMt = &v
			}
			if inferenceActive && (now-mt) <= 120 {
				activeSessions = append(activeSessions, c.name)
			}
		}
	}

	workspaces := []string{}
	if len(activeSessions) > 0 {
		dbPath := filepath.Join(daemonDir, "data.sqlite")
		if _, err := os.Stat(dbPath); err == nil {
			for _, sid := range activeSessions {
				val := querySQLite(dbPath, fmt.Sprintf("SELECT value FROM ItemTable WHERE key='agentHostDaemon:execConfig:%s';", sid))
				if val != "" {
					var cfg struct {
						WorkspacePaths []string `json:"workspacePaths"`
					}
					if json.Unmarshal([]byte(val), &cfg) == nil && len(cfg.WorkspacePaths) > 0 {
						w := filepath.Base(strings.TrimRight(cfg.WorkspacePaths[0], "/"))
						if w != "" {
							workspaces = append(workspaces, w)
						}
					}
				}
			}
		}
	}

	grokMt := latestMtimeFiles([]string{filepath.Join(daemonDir, "data.sqlite-wal"), daemonLog})
	if latestStoreMt != nil && (grokMt == nil || *latestStoreMt > *grokMt) {
		grokMt = latestStoreMt
	}
	var grokAge *float64
	if grokMt != nil {
		v := now - *grokMt
		grokAge = &v
	}

	state, label := "stopped", "未运行"
	if inferenceActive {
		state, label = "working", "工作中"
	} else if grokOnline {
		state, label = "idle", "待命"
	}

	sessionCount := len(activeSessions)
	if sessionCount == 0 && inferenceActive {
		sessionCount = 1
	}
	convs := []ConvInfo{}
	for i, sid := range activeSessions {
		w := ""
		if i < len(workspaces) {
			w = workspaces[i]
		} else if len(workspaces) > 0 {
			w = workspaces[0]
		}
		convs = append(convs, ConvInfo{ID: sid, Title: w})
	}
	if len(convs) == 0 && inferenceActive {
		w := ""
		if len(workspaces) > 0 {
			w = workspaces[0]
		}
		convs = append(convs, ConvInfo{ID: "grok-active", Title: w})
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
		"activeSessions":    sessionCount,
		"conversations":     convs,
		"workspaces":        workspaces,
		"activeAgo":         ago,
		"lastActiveSeconds": lastSec,
	}
}

func collectLocalActivity(home string) map[string]any {
	now := float64(time.Now().UnixNano()) / 1e9
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "ps", "-axo", "command=").Output()
	cmdBlob := string(out)

	codexOnline := strings.Contains(cmdBlob, "CodexCLI.app/Contents/MacOS/codex") ||
		strings.Contains(cmdBlob, "Codex (Aperitif") ||
		strings.Contains(cmdBlob, "/bin/codex ")
	codexConvs, codexAge := inspectCodexConversations(home, now)
	cState, cLabel := "stopped", "未运行"
	if len(codexConvs) > 0 {
		cState, cLabel = "working", "工作中"
	} else if codexOnline {
		cState, cLabel = "idle", "待命"
	}
	cAgo := fmtAgo(codexAge)
	if cState == "working" {
		cAgo = "进行中"
	}

	agyOnline := strings.Contains(cmdBlob, "/Applications/Antigravity.app/") || strings.Contains(cmdBlob, "/bin/agy")
	agyConvs, agyAge := inspectAntigravityConversations(home, now)
	aState, aLabel := "stopped", "未运行"
	if len(agyConvs) > 0 {
		aState, aLabel = "working", "工作中"
	} else if agyOnline {
		aState, aLabel = "idle", "待命"
	}
	aAgo := fmtAgo(agyAge)
	if aState == "working" {
		aAgo = "进行中"
	}

	grokOnline := strings.Contains(cmdBlob, "grok-agents") ||
		strings.Contains(cmdBlob, "/Applications/Grok Bot.app/") ||
		strings.Contains(cmdBlob, "/Applications/Grok Build.app/") ||
		strings.Contains(cmdBlob, "/Applications/Cursor.app/")

	return map[string]any{
		"codex": map[string]any{
			"state":               cState,
			"label":               cLabel,
			"activeConversations": len(codexConvs),
			"conversations":       codexConvs,
			"activeAgo":           cAgo,
		},
		"antigravity": map[string]any{
			"state":               aState,
			"label":               aLabel,
			"activeConversations": len(agyConvs),
			"conversations":       agyConvs,
			"online":              agyOnline,
			"activeAgo":           aAgo,
		},
		"grok": inspectGrokActivity(home, now, grokOnline),
		"deepseek": map[string]any{
			"state":     "cloud",
			"label":     "云端",
			"activeAgo": "无本地常驻进程",
		},
	}
}
