package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type AppState struct {
	UpdatedAt       *string
	StatusUpdatedAt *string
	Refreshing      bool
	Providers       map[string]map[string]any
	Activity        map[string]any
	EnabledIDs      []string
}

type cachedFile struct {
	mtime int64
	data  []byte
}

var (
	baseDir    string
	homeDir    string
	stateMu    sync.RWMutex
	appState   AppState
	refreshCh  = make(chan struct{}, 1)
	fileMu     sync.RWMutex
	fileCache  = map[string]cachedFile{}
	mimeTypes  = map[string]string{
		".html": "text/html; charset=utf-8",
		".css":  "text/css; charset=utf-8",
		".js":   "application/javascript; charset=utf-8",
	}
)

func readCachedAsset(relPath string) ([]byte, error) {
	full := filepath.Join(baseDir, relPath)
	st, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	mt := st.ModTime().UnixNano()
	fileMu.RLock()
	entry, ok := fileCache[relPath]
	fileMu.RUnlock()
	if ok && entry.mtime == mt {
		return entry.data, nil
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, err
	}
	fileMu.Lock()
	fileCache[relPath] = cachedFile{mtime: mt, data: data}
	fileMu.Unlock()
	return data, nil
}

func getUIVersion() int64 {
	var latest int64
	check := func(p string) {
		if st, err := os.Stat(p); err == nil {
			sec := st.ModTime().Unix()
			if sec > latest {
				latest = sec
			}
		}
	}
	check(filepath.Join(baseDir, "index.html"))
	staticDir := filepath.Join(baseDir, "static")
	if entries, err := os.ReadDir(staticDir); err == nil {
		for _, e := range entries {
			check(filepath.Join(staticDir, e.Name()))
		}
	}
	return latest
}

func writeResponse(w http.ResponseWriter, status int, ctype string, body []byte) {
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, _ := json.Marshal(v)
	writeResponse(w, status, "application/json; charset=utf-8", b)
}

func hostShortName() string {
	h, _ := os.Hostname()
	return strings.TrimSuffix(h, ".local")
}

func udpDiscoveryLoop(port int) {
	conn, err := net.ListenPacket("udp4", fmt.Sprintf("0.0.0.0:%d", port))
	if err != nil {
		return
	}
	defer conn.Close()
	buf := make([]byte, 1024)
	for {
		n, addr, err := conn.ReadFrom(buf)
		if err != nil {
			time.Sleep(200 * time.Millisecond)
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(string(buf[:n])), "AGENT_QUOTA_DISCOVER") {
			reply, _ := json.Marshal(map[string]any{
				"service": "agent-quota-dashboard",
				"name":    hostShortName(),
				"port":    8765,
			})
			_, _ = conn.WriteTo(reply, addr)
		}
	}
}

func main() {
	exe, err := os.Executable()
	if err == nil {
		baseDir = filepath.Dir(exe)
	}
	if _, err := os.Stat(filepath.Join(baseDir, "index.html")); err != nil {
		baseDir, _ = os.Getwd()
	}
	initDebugLog(baseDir)
	homeDir, _ = os.UserHomeDir()

	curPath := os.Getenv("PATH")
	extra := strings.Join([]string{
		filepath.Join(homeDir, ".local", "bin"),
		"/usr/local/bin",
		"/opt/homebrew/bin",
		"/usr/bin",
		"/bin",
	}, ":")
	_ = os.Setenv("PATH", extra+":"+curPath)

	appState = AppState{
		Providers:  map[string]map[string]any{},
		Activity:   map[string]any{},
		EnabledIDs: []string{"codex", "antigravity", "deepseek", "grok"},
	}
	loadDiskQuotaCache(baseDir, &appState)
	appState.EnabledIDs = getEnabledProviders(homeDir)
	appState.Activity = collectLocalActivity(homeDir)
	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	appState.StatusUpdatedAt = &nowStr

	go func() {
		for {
			time.Sleep(2 * time.Second)
			act := collectLocalActivity(homeDir)
			enabled := getEnabledProviders(homeDir)
			tStr := time.Now().UTC().Format(time.RFC3339Nano)
			stateMu.Lock()
			appState.Activity = act
			appState.EnabledIDs = enabled
			appState.StatusUpdatedAt = &tStr
			stateMu.Unlock()
		}
	}()

	go func() {
		for {
			refreshQuotas(baseDir, homeDir, &stateMu, &appState)
			select {
			case <-refreshCh:
			case <-time.After(60 * time.Second):
			}
		}
	}()

	go udpDiscoveryLoop(8766)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/info", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"service": "agent-quota-dashboard",
			"name":    hostShortName(),
			"port":    8765,
		})
	})

	mux.HandleFunc("/api/usage", func(w http.ResponseWriter, r *http.Request) {
		stateMu.RLock()
		cards := make([]map[string]any, 0, len(appState.EnabledIDs))
		for _, pid := range appState.EnabledIDs {
			item := map[string]any{"provider": pid, "loading": true}
			if cached, ok := appState.Providers[pid]; ok {
				item = map[string]any{}
				for k, v := range cached {
					item[k] = v
				}
			}
			if act, ok := appState.Activity[pid]; ok {
				item["activity"] = act
			}
			cards = append(cards, item)
		}
		payload := map[string]any{
			"updatedAt":       appState.UpdatedAt,
			"statusUpdatedAt": appState.StatusUpdatedAt,
			"refreshing":      appState.Refreshing,
			"uiVersion":       getUIVersion(),
			"providers":       cards,
		}
		stateMu.RUnlock()
		writeJSON(w, http.StatusOK, payload)
	})

	mux.HandleFunc("/api/refresh", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		select {
		case refreshCh <- struct{}{}:
		default:
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/debug/tts", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
		body["remote"] = r.RemoteAddr
		appendDebugLog("TTS_FIRE", body)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("/app.apk", func(w http.ResponseWriter, r *http.Request) {
		apkPath := filepath.Join(filepath.Dir(baseDir), "android", "AgentMonitor.apk")
		data, err := os.ReadFile(apkPath)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="AgentMonitor.apk"`)
		writeResponse(w, http.StatusOK, "application/vnd.android.package-archive", data)
	})

	mux.HandleFunc("/static/", func(w http.ResponseWriter, r *http.Request) {
		fname := filepath.Base(r.URL.Path)
		ext := filepath.Ext(fname)
		ctype, ok := mimeTypes[ext]
		if !ok {
			http.NotFound(w, r)
			return
		}
		data, err := readCachedAsset(filepath.Join("static", fname))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		writeResponse(w, http.StatusOK, ctype, data)
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		data, err := readCachedAsset("index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		writeResponse(w, http.StatusOK, mimeTypes[".html"], data)
	})

	fmt.Println("Agent Quota Dashboard (Go) listening on http://0.0.0.0:8765")
	if err := http.ListenAndServe("0.0.0.0:8765", mux); err != nil {
		fmt.Fprintf(os.Stderr, "server error: %v\n", err)
		os.Exit(1)
	}
}
