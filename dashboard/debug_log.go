package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const debugLogMaxBytes = 5 * 1024 * 1024

var (
	dbgMu        sync.Mutex
	dbgLogPath   string
	prevSnapMu   sync.Mutex
	prevSnapSets = map[string]map[string]string{}
)

func initDebugLog(dir string) {
	dbgMu.Lock()
	dbgLogPath = filepath.Join(dir, "activity_debug.log")
	dbgMu.Unlock()
}

func appendDebugLog(event string, fields map[string]any) {
	dbgMu.Lock()
	defer dbgMu.Unlock()
	if dbgLogPath == "" {
		return
	}
	if st, err := os.Stat(dbgLogPath); err == nil && st.Size() > debugLogMaxBytes {
		_ = os.Rename(dbgLogPath, dbgLogPath+".old")
	}
	rec := map[string]any{
		"ts":    time.Now().Format("2006-01-02T15:04:05.000-07:00"),
		"event": event,
	}
	for k, v := range fields {
		rec[k] = v
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return
	}
	b = append(b, '\n')
	f, err := os.OpenFile(dbgLogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = f.Write(b)
	_ = f.Close()
}

func trackActiveTransitions(provider string, cur map[string]string, details map[string]map[string]any) {
	prevSnapMu.Lock()
	prev, hadPrev := prevSnapSets[provider]
	copied := make(map[string]string, len(cur))
	for k, v := range cur {
		copied[k] = v
	}
	prevSnapSets[provider] = copied
	prevSnapMu.Unlock()

	if !hadPrev {
		appendDebugLog("INIT", map[string]any{
			"provider": provider,
			"active":   copied,
		})
		return
	}
	for cid, title := range cur {
		if _, ok := prev[cid]; !ok {
			info := map[string]any{
				"provider": provider,
				"cid":      shortID(cid),
				"title":    title,
			}
			for k, v := range details[cid] {
				info[k] = v
			}
			appendDebugLog("ENTER", info)
		}
	}
	for cid, title := range prev {
		if _, ok := cur[cid]; !ok {
			info := map[string]any{
				"provider": provider,
				"cid":      shortID(cid),
				"title":    title,
			}
			for k, v := range details[cid] {
				info[k] = v
			}
			appendDebugLog("EXIT", info)
		}
	}
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
