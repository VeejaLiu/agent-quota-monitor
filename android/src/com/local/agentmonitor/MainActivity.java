package com.local.agentmonitor;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.Intent;
import android.content.SharedPreferences;
import android.graphics.Bitmap;
import android.graphics.Color;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.text.InputType;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.View;
import android.view.WindowManager;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;

import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

public class MainActivity extends Activity {
    private static final String PREFS = "agent_monitor_prefs";
    private static final String KEY_LAST_URL = "last_url";

    private final Handler mainHandler = new Handler(Looper.getMainLooper());
    private WebView webView;
    private LinearLayout statusOverlay;
    private TextView statusTitle;
    private TextView statusSub;
    private Button rescanBtn;
    private Button manualBtn;
    private TextView switchPill;

    private final Map<String, LanDiscovery.HostInfo> discoveredHosts =
            Collections.synchronizedMap(new LinkedHashMap<>());
    private String currentUrl = null;
    private boolean scanning = false;
    private boolean pageHasError = false;
    private TtsBridge ttsBridge;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            WindowManager.LayoutParams lp = getWindow().getAttributes();
            lp.layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES;
            getWindow().setAttributes(lp);
        }
        hideSystemUI();

        ttsBridge = new TtsBridge(this, mainHandler);

        FrameLayout root = new FrameLayout(this);
        root.setBackgroundColor(Color.parseColor("#05070A"));

        webView = buildWebView();
        root.addView(webView, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));

        statusOverlay = buildStatusOverlay();
        root.addView(statusOverlay, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));

        switchPill = buildSwitchPill();
        FrameLayout.LayoutParams pillLp = new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.WRAP_CONTENT, FrameLayout.LayoutParams.WRAP_CONTENT);
        pillLp.gravity = Gravity.BOTTOM | Gravity.START;
        pillLp.leftMargin = dp(14);
        pillLp.bottomMargin = dp(10);
        root.addView(switchPill, pillLp);

        setContentView(root);

        String lastUrl = getSharedPreferences(PREFS, MODE_PRIVATE).getString(KEY_LAST_URL, null);
        if (lastUrl != null) {
            quickVerifyAndLoad(lastUrl);
        } else {
            startDiscovery(true);
        }
    }

    private WebView buildWebView() {
        WebView wv = new WebView(this);
        wv.setBackgroundColor(Color.parseColor("#05070A"));
        WebSettings ws = wv.getSettings();
        ws.setJavaScriptEnabled(true);
        ws.setDomStorageEnabled(true);
        ws.setCacheMode(WebSettings.LOAD_NO_CACHE);
        ws.setUseWideViewPort(true);
        ws.setLoadWithOverviewMode(true);
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.LOLLIPOP) {
            ws.setMixedContentMode(WebSettings.MIXED_CONTENT_ALWAYS_ALLOW);
        }
        wv.addJavascriptInterface(ttsBridge, "AndroidTTS");
        wv.setWebChromeClient(new WebChromeClient());
        wv.setDownloadListener((dlUrl, ua, cd, mime, len) -> {
            try {
                startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(dlUrl)));
            } catch (Exception ignored) {}
        });
        wv.setWebViewClient(new WebViewClient() {
            @Override
            public void onPageStarted(WebView view, String url, Bitmap favicon) {
                pageHasError = false;
            }

            @Override
            public void onPageFinished(WebView view, String url) {
                if (!pageHasError) {
                    statusOverlay.setVisibility(View.GONE);
                    webView.setVisibility(View.VISIBLE);
                }
            }

            @Override
            public void onReceivedError(WebView view, WebResourceRequest request, WebResourceError error) {
                if (request != null && request.isForMainFrame()) {
                    pageHasError = true;
                    mainHandler.post(() -> {
                        webView.setVisibility(View.GONE);
                        statusOverlay.setVisibility(View.VISIBLE);
                        startDiscovery(true);
                    });
                }
            }
        });
        wv.setVisibility(View.GONE);
        return wv;
    }

    private LinearLayout buildStatusOverlay() {
        LinearLayout box = new LinearLayout(this);
        box.setOrientation(LinearLayout.VERTICAL);
        box.setGravity(Gravity.CENTER);
        box.setBackgroundColor(Color.parseColor("#05070A"));
        box.setPadding(dp(24), dp(24), dp(24), dp(24));

        statusTitle = new TextView(this);
        statusTitle.setText("正在搜索局域网监控端...");
        statusTitle.setTextColor(Color.parseColor("#F3F4F6"));
        statusTitle.setTextSize(TypedValue.COMPLEX_UNIT_SP, 18);
        statusTitle.setGravity(Gravity.CENTER);
        box.addView(statusTitle);

        statusSub = new TextView(this);
        statusSub.setText("UDP 广播 + 局域网端口探测");
        statusSub.setTextColor(Color.parseColor("#9CA3AF"));
        statusSub.setTextSize(TypedValue.COMPLEX_UNIT_SP, 13);
        statusSub.setGravity(Gravity.CENTER);
        LinearLayout.LayoutParams subLp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        subLp.topMargin = dp(8);
        box.addView(statusSub, subLp);

        LinearLayout btnRow = new LinearLayout(this);
        btnRow.setOrientation(LinearLayout.HORIZONTAL);
        btnRow.setGravity(Gravity.CENTER);
        LinearLayout.LayoutParams rowLp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        rowLp.topMargin = dp(18);

        rescanBtn = makeButton("重新扫描", "#1E293B", "#F3F4F6");
        rescanBtn.setOnClickListener(v -> startDiscovery(true));
        btnRow.addView(rescanBtn);

        manualBtn = makeButton("手动输入", "#111827", "#9CA3AF");
        LinearLayout.LayoutParams mLp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        mLp.leftMargin = dp(10);
        manualBtn.setOnClickListener(v -> showManualDialog());
        btnRow.addView(manualBtn, mLp);

        rescanBtn.setVisibility(View.GONE);
        manualBtn.setVisibility(View.GONE);
        box.addView(btnRow, rowLp);
        return box;
    }

    private TextView buildSwitchPill() {
        TextView pill = new TextView(this);
        pill.setText("⇄ 主机");
        pill.setTextColor(Color.parseColor("#94A3B8"));
        pill.setTextSize(TypedValue.COMPLEX_UNIT_SP, 11);
        pill.setPadding(dp(10), dp(4), dp(10), dp(4));
        GradientDrawable bg = new GradientDrawable();
        bg.setColor(Color.parseColor("#CC0F172A"));
        bg.setCornerRadius(dp(99));
        bg.setStroke(1, Color.parseColor("#33FFFFFF"));
        pill.setBackground(bg);
        pill.setAlpha(0.75f);
        pill.setOnClickListener(v -> showHostPicker());
        return pill;
    }

    @Override
    protected void onResume() {
        super.onResume();
        hideSystemUI();
    }

    @Override
    protected void onDestroy() {
        if (ttsBridge != null) ttsBridge.shutdown();
        super.onDestroy();
    }

    @Override
    public void onWindowFocusChanged(boolean hasFocus) {
        super.onWindowFocusChanged(hasFocus);
        if (hasFocus) hideSystemUI();
    }

    @SuppressWarnings("deprecation")
    private void hideSystemUI() {
        getWindow().getDecorView().setSystemUiVisibility(
                View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                        | View.SYSTEM_UI_FLAG_LAYOUT_STABLE
                        | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION
                        | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
                        | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                        | View.SYSTEM_UI_FLAG_FULLSCREEN
        );
    }

    private Button makeButton(String text, String bgHex, String fgHex) {
        Button b = new Button(this);
        b.setText(text);
        b.setTextColor(Color.parseColor(fgHex));
        b.setTextSize(TypedValue.COMPLEX_UNIT_SP, 13);
        b.setAllCaps(false);
        b.setPadding(dp(16), dp(8), dp(16), dp(8));
        GradientDrawable gd = new GradientDrawable();
        gd.setColor(Color.parseColor(bgHex));
        gd.setCornerRadius(dp(10));
        gd.setStroke(1, Color.parseColor("#33FFFFFF"));
        b.setBackground(gd);
        return b;
    }

    private int dp(int v) {
        return Math.round(v * getResources().getDisplayMetrics().density);
    }

    private void quickVerifyAndLoad(String url) {
        new Thread(() -> {
            LanDiscovery.HostInfo info = LanDiscovery.probeHttpUrl(url, 450);
            if (info != null) {
                discoveredHosts.put(info.url(), info);
                mainHandler.post(() -> {
                    openHost(info);
                    startDiscovery(false);
                });
            } else {
                mainHandler.post(() -> startDiscovery(true));
            }
        }).start();
    }

    private void startDiscovery(boolean showOverlay) {
        if (scanning) return;
        scanning = true;

        if (showOverlay) {
            webView.setVisibility(View.GONE);
            statusOverlay.setVisibility(View.VISIBLE);
            statusTitle.setText("正在搜索局域网监控端...");
            statusSub.setText("UDP 广播 + 局域网端口探测");
            rescanBtn.setVisibility(View.GONE);
            manualBtn.setVisibility(View.GONE);
        }

        new Thread(() -> {
            Map<String, LanDiscovery.HostInfo> found = LanDiscovery.discoverAll(this);
            discoveredHosts.clear();
            discoveredHosts.putAll(found);
            scanning = false;

            mainHandler.post(() -> {
                updateSwitchPill();
                if (discoveredHosts.isEmpty()) {
                    if (currentUrl == null) {
                        statusTitle.setText("未发现局域网监控端");
                        statusSub.setText("请确认手机与 Mac 在同一 Wi-Fi，且 Mac 服务已开启");
                        rescanBtn.setVisibility(View.VISIBLE);
                        manualBtn.setVisibility(View.VISIBLE);
                    }
                    return;
                }
                List<LanDiscovery.HostInfo> list = new ArrayList<>(discoveredHosts.values());
                if (currentUrl == null || !discoveredHosts.containsKey(currentUrl)) {
                    openHost(list.get(0));
                    if (list.size() > 1) showHostPicker();
                }
            });
        }).start();
    }

    private void updateSwitchPill() {
        int n = discoveredHosts.size();
        switchPill.setText(n > 1 ? ("⇄ 主机 (" + n + ")") : "⇄ 主机");
    }

    private void openHost(LanDiscovery.HostInfo info) {
        currentUrl = info.url();
        SharedPreferences sp = getSharedPreferences(PREFS, MODE_PRIVATE);
        sp.edit().putString(KEY_LAST_URL, currentUrl).apply();
        updateSwitchPill();
        webView.loadUrl(currentUrl);
    }

    private void showHostPicker() {
        List<LanDiscovery.HostInfo> list = new ArrayList<>(discoveredHosts.values());
        List<String> labels = new ArrayList<>();
        for (LanDiscovery.HostInfo h : list) {
            labels.add((h.url().equals(currentUrl) ? "✓ " : "   ") + h.label());
        }
        labels.add("↻ 重新扫描局域网");
        labels.add("✎ 手动输入地址");

        new AlertDialog.Builder(this, android.R.style.Theme_DeviceDefault_Dialog_Alert)
                .setTitle("选择监控端")
                .setItems(labels.toArray(new String[0]), (d, which) -> {
                    if (which < list.size()) {
                        openHost(list.get(which));
                    } else if (which == list.size()) {
                        currentUrl = null;
                        startDiscovery(true);
                    } else {
                        showManualDialog();
                    }
                })
                .setNegativeButton("取消", null)
                .show();
    }

    private void showManualDialog() {
        EditText input = new EditText(this);
        input.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
        input.setHint("例如 192.168.1.130:8765");
        if (currentUrl != null) input.setText(currentUrl.replace("http://", "").replace("/", ""));
        new AlertDialog.Builder(this, android.R.style.Theme_DeviceDefault_Dialog_Alert)
                .setTitle("输入 Mac 监控端地址")
                .setView(input)
                .setPositiveButton("连接", (d, w) -> {
                    String raw = input.getText().toString().trim();
                    if (raw.isEmpty()) return;
                    if (!raw.startsWith("http://") && !raw.startsWith("https://")) raw = "http://" + raw;
                    if (!raw.matches(".*:\\d+/?$")) raw = raw.replaceAll("/+$", "") + ":" + LanDiscovery.DEFAULT_HTTP_PORT;
                    if (!raw.endsWith("/")) raw += "/";
                    currentUrl = raw;
                    getSharedPreferences(PREFS, MODE_PRIVATE).edit().putString(KEY_LAST_URL, raw).apply();
                    webView.loadUrl(raw);
                })
                .setNegativeButton("取消", null)
                .show();
    }
}
