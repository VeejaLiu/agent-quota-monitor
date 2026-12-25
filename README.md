# Agent Quota Monitor

轻量级本地 AI 编程 Agent 额度与活跃会话副屏监控工具（**Go 后端 + OLED Web 面板 + Android 轻量客户端**）。

专为桌面副屏 / 闲置手机横屏常亮展示设计，实时监控 **Codex**、**Antigravity**、**DeepSeek**、**Grok Build** 的额度余量与活跃会话状态，并在任务完成时通过语音播报提示（含真实对话标题）。

## 功能特性

- **OLED 圆环仪表盘**：深色横屏/竖屏自适应布局，展示各平台额度百分比、重置倒计时与活跃会话数（不含 CPU 指标）。
- **精确活跃会话追踪**（无占位 ID、子代理过滤、后台任务感知）：
  - **Codex**：只读查询 `~/.codex/state_5.sqlite`（优先读取真实标题 `threads.name`）并结合 rollout 尾部事件判定回合状态。
  - **Antigravity**：解析 `~/.gemini/antigravity/brain/*/transcript.jsonl` 与 `annotations/*.pbtxt`，自动追踪未关闭的后台任务 `task id`，兼容 `SYSTEM_MESSAGE` 唤醒与大单行日志。
  - **Grok Build**：基于 `~/.grok/agent-host-daemon/daemon.log` 的 `turnId ↔ sessionId` 状态机追踪并发会话，并从 `sessions/<id>/meta.json` 读取真实标题。
  - **DeepSeek**：通过 CodexBar 监控云端 API 余额与近 7 日消耗趋势（可调基准水位线）。
- **任务完成语音播报**：
  - 前端检测到会话结束时播报 `{前缀} 完成了 {标题}`（支持 Android 原生 TTS 与 Web Speech API 降级）。
  - 所有后端状态跃迁（`INIT` / `ENTER` / `EXIT`）与前端触发（`TTS_FIRE`）都会写入 `dashboard/activity_debug.log`（自动轮转，已忽略提交）。
- **局域网自动发现与 Android 客户端**：
  - 内置 UDP `:8766` 广播发现服务，Android 客户端打开即可自动搜索局域网内的监控主机。
  - 网页端通过 `uiVersion` 自动检测更新并热刷新；设置菜单内提供 `/app.apk` 下载入口。
- **低资源占用**：纯 Go 标准库实现，无 CGO 依赖，单二进制约 `6.9 MB`，常驻内存约 `14 MB` RSS。

## 目录结构

```text
agent-quota-monitor/
├── dashboard/
│   ├── main.go               # HTTP (:8765)、UDP 发现 (:8766)、静态缓存与定时调度
│   ├── probe.go              # 本地活动采集入口与 Codex 探测
│   ├── probe_antigravity.go  # Antigravity transcript 与后台任务状态追踪
│   ├── probe_grok.go         # Grok daemon.log turn 状态机与标题解析
│   ├── quota.go              # CodexBar 配额拉取、磁盘缓存与 DeepSeek 7 日统计
│   ├── debug_log.go          # 结构化跃迁与 TTS 诊断日志
│   ├── go.mod
│   ├── index.html            # OLED 副屏前端页面
│   ├── static/               # app.css / render.js / app.js
│   └── *.py                  # 旧版 Python 实现（已由 Go 替代，仅作留档）
└── android/
    ├── AgentMonitor.apk      # 预编译轻量客户端（通过 /app.apk 提供下载）
    ├── AndroidManifest.xml
    ├── res/
    └── src/com/local/agentmonitor/
        ├── MainActivity.java
        ├── LanDiscovery.java
        └── TtsBridge.java
```

## 快速开始

### 前置依赖

- **macOS** + **Go 1.22+**（当前使用 `go1.27` 编译）
- 系统自带 `sqlite3` CLI（用于只读查询 Codex 本地库）
- [CodexBar](https://github.com/steipete/CodexBar) CLI（用于拉取各平台配额数据）

### 编译与运行

```bash
cd dashboard
go build -ldflags="-s -w" -o agent-quota-server .
./agent-quota-server
```

启动后访问：`http://127.0.0.1:8765`（局域网手机访问 `http://<Mac-IP>:8765`）。

### macOS 开机自启（LaunchAgent 示例）

将以下 plist 保存到 `~/Library/LaunchAgents/com.local.agent-quota-dashboard.plist`（按实际路径调整）：

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.local.agent-quota-dashboard</string>
  <key>ProgramArguments</key>
  <array>
    <string>/path/to/agent-quota-monitor/dashboard/agent-quota-server</string>
  </array>
  <key>WorkingDirectory</key>
  <string>/path/to/agent-quota-monitor/dashboard</string>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>StandardOutPath</key>
  <string>/path/to/agent-quota-monitor/dashboard/server.log</string>
  <key>StandardErrorPath</key>
  <string>/path/to/agent-quota-monitor/dashboard/server.log</string>
</dict>
</plist>
```

加载 / 重启服务：

```bash
launchctl unload ~/Library/LaunchAgents/com.local.agent-quota-dashboard.plist
launchctl load ~/Library/LaunchAgents/com.local.agent-quota-dashboard.plist
```

## 接口说明

| 方法与路径 | 说明 |
|---|---|
| `GET /` | OLED 副屏 Web 页面 |
| `GET /api/usage` | 返回各启用平台的配额、活跃会话、`uiVersion` 与 DeepSeek 统计 |
| `GET /api/info` | 返回服务名、主机名与端口信息（供客户端校验） |
| `POST /api/refresh` | 立即触发一次配额刷新 |
| `POST /api/debug/tts` | 记录前端实际触发的 TTS 播报事件到 `activity_debug.log` |
| `GET /app.apk` | 下载 `android/AgentMonitor.apk` |
| `UDP :8766` | 发送 `AGENT_QUOTA_DISCOVER` 返回主机 JSON 信息 |

## 排障

- 查看实时状态跃迁与语音触发记录：

```bash
tail -f dashboard/activity_debug.log
```

- 查看服务启动与运行日志：

```bash
tail -f dashboard/server.log
```

## License

MIT
