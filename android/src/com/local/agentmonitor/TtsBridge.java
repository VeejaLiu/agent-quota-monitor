package com.local.agentmonitor;

import android.content.Context;
import android.media.AudioAttributes;
import android.media.AudioManager;
import android.media.Ringtone;
import android.media.RingtoneManager;
import android.net.Uri;
import android.os.Build;
import android.os.Handler;
import android.speech.tts.TextToSpeech;
import android.webkit.JavascriptInterface;

import java.util.Locale;

final class TtsBridge {
    private final Context ctx;
    private final Handler mainHandler;
    private TextToSpeech tts;
    private boolean ttsReady = false;
    private int ttsInitStatus = -99;

    TtsBridge(Context ctx, Handler mainHandler) {
        this.ctx = ctx.getApplicationContext();
        this.mainHandler = mainHandler;
        this.tts = new TextToSpeech(this.ctx, status -> {
            ttsInitStatus = status;
            if (status == TextToSpeech.SUCCESS) {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.LOLLIPOP) {
                    tts.setAudioAttributes(new AudioAttributes.Builder()
                            .setUsage(AudioAttributes.USAGE_MEDIA)
                            .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH)
                            .build());
                }
                int res = tts.setLanguage(Locale.CHINA);
                if (res == TextToSpeech.LANG_MISSING_DATA || res == TextToSpeech.LANG_NOT_SUPPORTED) {
                    tts.setLanguage(Locale.getDefault());
                }
                ttsReady = true;
            }
        });
    }

    @JavascriptInterface
    public boolean speak(final String text) {
        if (text == null || text.isEmpty()) return false;
        if (!ttsReady || tts == null) {
            playFallbackChime();
            return false;
        }
        mainHandler.post(() -> {
            if (ttsReady && tts != null) {
                int r = tts.speak(text, TextToSpeech.QUEUE_ADD, null, "agent_done_" + System.currentTimeMillis());
                if (r != TextToSpeech.SUCCESS) {
                    playFallbackChime();
                }
            }
        });
        return true;
    }

    @JavascriptInterface
    public String diag() {
        AudioManager am = (AudioManager) ctx.getSystemService(Context.AUDIO_SERVICE);
        int vol = am != null ? am.getStreamVolume(AudioManager.STREAM_MUSIC) : -1;
        int maxVol = am != null ? am.getStreamMaxVolume(AudioManager.STREAM_MUSIC) : -1;
        String eng = (tts != null) ? String.valueOf(tts.getDefaultEngine()) : "none";
        return "TTS:" + (ttsReady ? "就绪" : "未就绪(" + ttsInitStatus + ")") +
                " | 音量:" + vol + "/" + maxVol + " | " + eng;
    }

    void playFallbackChime() {
        mainHandler.post(() -> {
            try {
                Uri notif = RingtoneManager.getDefaultUri(RingtoneManager.TYPE_NOTIFICATION);
                Ringtone r = RingtoneManager.getRingtone(ctx, notif);
                if (r != null) r.play();
            } catch (Exception ignored) {}
        });
    }

    void shutdown() {
        if (tts != null) {
            tts.stop();
            tts.shutdown();
            tts = null;
        }
    }
}
