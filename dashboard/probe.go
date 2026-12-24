package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
		"SELECT id, replace(replace(coalesce(NULLIF(trim(name),''), title, ''), char(10), ' '), char(9), ' '), coalesce(rollout_path,''), coalesce(updated_at_ms,0), coalesce(cwd,'') "+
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
	codexMap := map[string]string{}
	codexDiag := map[string]map[string]any{}
	for _, cc := range codexConvs {
		codexMap[cc.ID] = cc.Title
		codexDiag[cc.ID] = map[string]any{"age": cc.AgeSeconds, "project": cc.Project}
	}
	trackActiveTransitions("codex", codexMap, codexDiag)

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
