package main

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	reTotal = regexp.MustCompile(`[¥￥]\s*(\d+(?:\.\d+)?)`)
	rePaid  = regexp.MustCompile(`Paid:\s*[¥￥]\s*(\d+(?:\.\d+)?)`)
	reGrant = regexp.MustCompile(`Granted:\s*[¥￥]\s*(\d+(?:\.\d+)?)`)
)

func getEnabledProviders(home string) []string {
	preferred := []string{"codex", "antigravity", "deepseek", "grok"}
	cfgPath := filepath.Join(home, ".config", "codexbar", "config.json")
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return preferred
	}
	var cfg struct {
		Providers []struct {
			ID      string `json:"id"`
			Enabled bool   `json:"enabled"`
		} `json:"providers"`
	}
	if json.Unmarshal(b, &cfg) != nil {
		return preferred
	}
	enabledSet := map[string]bool{}
	for _, p := range cfg.Providers {
		if p.Enabled {
			enabledSet[p.ID] = true
		}
	}
	var ordered []string
	seen := map[string]bool{}
	for _, pid := range preferred {
		if enabledSet[pid] {
			ordered = append(ordered, pid)
			seen[pid] = true
		}
	}
	for _, p := range cfg.Providers {
		if p.Enabled && !seen[p.ID] {
			ordered = append(ordered, p.ID)
		}
	}
	if len(ordered) == 0 {
		return preferred
	}
	return ordered
}

func loadDiskQuotaCache(baseDir string, state *AppState) {
	b, err := os.ReadFile(filepath.Join(baseDir, "quota_cache.json"))
	if err != nil {
		return
	}
	var saved struct {
		UpdatedAt *string                   `json:"updatedAt"`
		Providers map[string]map[string]any `json:"providers"`
	}
	if json.Unmarshal(b, &saved) == nil && saved.Providers != nil {
		state.Providers = saved.Providers
		state.UpdatedAt = saved.UpdatedAt
	}
}

func saveDiskQuotaCache(baseDir string, mu *sync.RWMutex, state *AppState) {
	mu.RLock()
	payload := map[string]any{
		"updatedAt": state.UpdatedAt,
		"providers": state.Providers,
	}
	mu.RUnlock()
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	target := filepath.Join(baseDir, "quota_cache.json")
	tmp := target + ".tmp"
	if os.WriteFile(tmp, b, 0644) == nil {
		_ = os.Rename(tmp, target)
	}
}

func updateDeepSeekStats(baseDir string, item map[string]any) {
	usage, _ := item["usage"].(map[string]any)
	pri, _ := usage["primary"].(map[string]any)
	desc, _ := pri["resetDescription"].(string)
	mTot := reTotal.FindStringSubmatch(desc)
	if len(mTot) < 2 {
		return
	}
	balance, _ := strconv.ParseFloat(mTot[1], 64)
	paid := balance
	if m := rePaid.FindStringSubmatch(desc); len(m) >= 2 {
		paid, _ = strconv.ParseFloat(m[1], 64)
	}
	granted := 0.0
	if m := reGrant.FindStringSubmatch(desc); len(m) >= 2 {
		granted, _ = strconv.ParseFloat(m[1], 64)
	}

	histPath := filepath.Join(baseDir, "deepseek_history.json")
	type dayRec struct {
		Start   float64 `json:"start"`
		Current float64 `json:"current"`
		Spent   float64 `json:"spent"`
	}
	var hist struct {
		Days map[string]dayRec `json:"days"`
	}
	if b, err := os.ReadFile(histPath); err == nil {
		_ = json.Unmarshal(b, &hist)
	}
	if hist.Days == nil {
		hist.Days = map[string]dayRec{}
	}

	todayKey := time.Now().Format("2006-01-02")
	rec, ok := hist.Days[todayKey]
	if !ok {
		var prevKeys []string
		for k := range hist.Days {
			if k < todayKey {
				prevKeys = append(prevKeys, k)
			}
		}
		sort.Strings(prevKeys)
		startBal := balance
		if len(prevKeys) > 0 {
			startBal = hist.Days[prevKeys[len(prevKeys)-1]].Current
		}
		if balance > startBal {
			startBal = balance
		}
		spent := math.Round(math.Max(0, startBal-balance)*100) / 100
		rec = dayRec{Start: startBal, Current: balance, Spent: spent}
	} else {
		startBal := rec.Start
		if balance > startBal {
			startBal = balance
		}
		spent := math.Round(math.Max(0, startBal-balance)*100) / 100
		rec = dayRec{Start: startBal, Current: balance, Spent: spent}
	}
	hist.Days[todayKey] = rec

	cutoff := time.Now().AddDate(0, 0, -14).Format("2006-01-02")
	for k := range hist.Days {
		if k < cutoff {
			delete(hist.Days, k)
		}
	}
	if b, err := json.Marshal(hist); err == nil {
		tmp := histPath + ".tmp"
		if os.WriteFile(tmp, b, 0644) == nil {
			_ = os.Rename(tmp, histPath)
		}
	}

	last7 := make([]float64, 7)
	maxSp := 0.0
	sumNz, cntNz := 0.0, 0
	for i := 6; i >= 0; i-- {
		dk := time.Now().AddDate(0, 0, -i).Format("2006-01-02")
		sp := hist.Days[dk].Spent
		last7[6-i] = sp
		if sp > maxSp {
			maxSp = sp
		}
		if sp > 0 {
			sumNz += sp
			cntNz++
		}
	}
	sparkline := []int{18, 18, 18, 18, 18, 18, 24}
	if maxSp > 0 {
		for i, sp := range last7 {
			h := int(math.Round((sp / maxSp) * 100))
			if h < 14 {
				h = 14
			}
			sparkline[i] = h
		}
	}
	var daysLeft any
	if cntNz > 0 && (sumNz/float64(cntNz)) >= 0.05 {
		daysLeft = int(math.Round(balance / (sumNz / float64(cntNz))))
	}

	item["deepseekStats"] = map[string]any{
		"balance":    balance,
		"paid":       paid,
		"granted":    granted,
		"todaySpend": rec.Spent,
		"daysLeft":   daysLeft,
		"sparkline":  sparkline,
	}
}

func fetchProvider(baseDir, pid string) map[string]any {
	for attempt := 0; attempt < 2; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		cmd := exec.CommandContext(ctx, "codexbar", "usage", "--provider", pid, "--status", "--format", "json")
		out, err := cmd.Output()
		cancel()

		s := strings.TrimSpace(string(out))
		if strings.HasPrefix(s, "[") || strings.HasPrefix(s, "{") {
			var item map[string]any
			if strings.HasPrefix(s, "[") {
				var arr []map[string]any
				if json.Unmarshal([]byte(s), &arr) == nil && len(arr) > 0 {
					item = arr[0]
				}
			} else {
				_ = json.Unmarshal([]byte(s), &item)
			}
			if item == nil {
				item = map[string]any{"provider": pid, "error": "Empty response"}
			}
			if _, ok := item["provider"]; !ok {
				item["provider"] = pid
			}
			if pid == "antigravity" && item["source"] == "offline" && attempt == 0 {
				time.Sleep(2 * time.Second)
				continue
			}
			if pid == "deepseek" {
				updateDeepSeekStats(baseDir, item)
			}
			return item
		}
		if ctx.Err() == context.DeadlineExceeded {
			if attempt == 0 {
				continue
			}
			return nil
		}
		if err != nil {
			return map[string]any{"provider": pid, "status": "error", "error": err.Error()}
		}
	}
	return nil
}

func refreshQuotas(baseDir, home string, mu *sync.RWMutex, state *AppState) {
	mu.Lock()
	if state.Refreshing {
		mu.Unlock()
		return
	}
	state.Refreshing = true
	mu.Unlock()

	defer func() {
		mu.Lock()
		state.Refreshing = false
		mu.Unlock()
	}()

	pids := getEnabledProviders(home)
	var wg sync.WaitGroup
	for _, pid := range pids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			res := fetchProvider(baseDir, id)
			if res == nil {
				return
			}
			mu.Lock()
			prev := state.Providers[id]
			if res["source"] == "offline" && prev != nil && prev["source"] != "offline" && prev["error"] == nil {
				merged := map[string]any{}
				for k, v := range prev {
					merged[k] = v
				}
				merged["stale"] = true
				state.Providers[id] = merged
			} else {
				res["stale"] = false
				state.Providers[id] = res
			}
			nowStr := time.Now().UTC().Format(time.RFC3339Nano)
			state.UpdatedAt = &nowStr
			mu.Unlock()
		}(pid)
	}
	wg.Wait()
	saveDiskQuotaCache(baseDir, mu, state)
}
