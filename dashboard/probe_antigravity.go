package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	pbTitleRe    = regexp.MustCompile(`title:"([^"]+)"`)
	bgTaskStart  = regexp.MustCompile(`Tool is running as a background task with task id:\s*([^\s\\]+)`)
	bgTaskCancel = regexp.MustCompile(`Task "([^"]+)" (?:cancelled|canceled|killed|stopped|terminated)`)
	sysSenderRe  = regexp.MustCompile(`sender=([^\s]+)`)
)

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

func trackOpenBackgroundTasks(parsed []map[string]any) []string {
	openTasks := map[string]bool{}
	for _, obj := range parsed {
		otp, _ := obj["type"].(string)
		ost, _ := obj["status"].(string)
		ocontent, _ := obj["content"].(string)
		if ocontent == "" {
			continue
		}
		if ost == "RUNNING" {
			if m := bgTaskStart.FindStringSubmatch(ocontent); len(m) == 2 {
				openTasks[m[1]] = true
			}
		}
		if otp == "GENERIC" {
			if m := bgTaskCancel.FindStringSubmatch(ocontent); len(m) == 2 {
				delete(openTasks, m[1])
			}
		}
		if otp == "SYSTEM_MESSAGE" {
			low := strings.ToLower(ocontent)
			isProgress := strings.Contains(low, "is still running")
			isTerminal := strings.Contains(low, "finished") ||
				strings.Contains(low, "completed") ||
				strings.Contains(low, "failed") ||
				strings.Contains(low, "exited") ||
				strings.Contains(low, "killed") ||
				strings.Contains(low, "cancelled") ||
				strings.Contains(low, "canceled") ||
				strings.Contains(low, "stopped") ||
				strings.Contains(low, "terminated")
			if !isProgress && isTerminal {
				if m := sysSenderRe.FindStringSubmatch(ocontent); len(m) == 2 {
					delete(openTasks, m[1])
				}
			}
		}
	}
	var list []string
	for tid := range openTasks {
		list = append(list, tid)
	}
	sort.Strings(list)
	return list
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

	curActiveMap := map[string]string{}
	diagMap := map[string]map[string]any{}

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
		lines, err := readTailBytes(c.tpath, 262144)
		if err != nil {
			diagMap[c.cid] = map[string]any{"reason": "read_err:" + err.Error(), "age": int(age)}
			continue
		}
		var parsed []map[string]any
		badLines := 0
		for _, l := range lines {
			if strings.TrimSpace(l) == "" {
				continue
			}
			var obj map[string]any
			if json.Unmarshal([]byte(l), &obj) == nil {
				parsed = append(parsed, obj)
			} else {
				badLines++
			}
		}
		if len(parsed) == 0 {
			diagMap[c.cid] = map[string]any{"reason": "parsed_empty", "age": int(age), "rawLines": len(lines), "badLines": badLines}
			continue
		}

		openTaskList := trackOpenBackgroundTasks(parsed)
		last := parsed[len(parsed)-1]
		st, _ := last["status"].(string)
		tp, _ := last["type"].(string)
		src, _ := last["source"].(string)
		stepIdx := last["step_index"]
		hasToolCalls := last["tool_calls"] != nil
		if trunc, ok := last["truncated_fields"].([]any); ok {
			for _, f := range trunc {
				if f == "tool_calls" {
					hasToolCalls = true
				}
			}
		}
		prevSt, prevTp := "", ""
		if len(parsed) >= 2 {
			prevSt, _ = parsed[len(parsed)-2]["status"].(string)
			prevTp, _ = parsed[len(parsed)-2]["type"].(string)
		}
		prevRunning := len(parsed) >= 2 && prevSt == "RUNNING" && age <= 60

		isRunning := false
		reason := ""
		switch {
		case (st == "RUNNING" || st == "PENDING" || st == "WAITING") && age <= 300:
			isRunning = true
			reason = "last_status=" + st
		case tp == "PLANNER_RESPONSE" && hasToolCalls && age <= 300:
			isRunning = true
			reason = "planner_tool_calls"
		case tp == "SYSTEM_MESSAGE" && age <= 60:
			isRunning = true
			reason = "system_message_wakeup"
		case tp != "PLANNER_RESPONSE" && tp != "SYSTEM_MESSAGE" && age <= 300:
			isRunning = true
			reason = "non_planner_step=" + tp
		case len(openTaskList) > 0 && age <= 600:
			isRunning = true
			reason = fmt.Sprintf("open_tasks=%d", len(openTaskList))
		case prevRunning:
			isRunning = true
			reason = "prev_step_running"
		default:
			reason = fmt.Sprintf("idle_tp=%s_st=%s_tc=%v_age=%d", tp, st, hasToolCalls, int(age))
		}

		diagMap[c.cid] = map[string]any{
			"reason":      reason,
			"age":         int(age),
			"step":        stepIdx,
			"type":        tp,
			"status":      st,
			"source":      src,
			"hasTC":       hasToolCalls,
			"prevType":    prevTp,
			"prevStatus":  prevSt,
			"openTasks":   openTaskList,
			"parsedCount": len(parsed),
		}
		if isRunning {
			active = append(active, ConvInfo{ID: c.cid, Title: title, AgeSeconds: int(age)})
			curActiveMap[c.cid] = title
		}
	}
	trackActiveTransitions("antigravity", curActiveMap, diagMap)
	return active, latestAge
}
