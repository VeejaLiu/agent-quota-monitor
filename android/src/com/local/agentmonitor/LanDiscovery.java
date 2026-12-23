package com.local.agentmonitor;

import android.content.Context;
import android.net.wifi.WifiManager;

import org.json.JSONObject;

import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.net.DatagramPacket;
import java.net.DatagramSocket;
import java.net.HttpURLConnection;
import java.net.Inet4Address;
import java.net.InetAddress;
import java.net.InterfaceAddress;
import java.net.NetworkInterface;
import java.net.URL;
import java.util.ArrayList;
import java.util.Enumeration;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;

final class LanDiscovery {
    static final int DEFAULT_HTTP_PORT = 8765;
    static final int DISCOVERY_UDP_PORT = 8766;

    static class HostInfo {
        final String ip;
        final int port;
        final String name;

        HostInfo(String ip, int port, String name) {
            this.ip = ip;
            this.port = port;
            this.name = name;
        }

        String url() {
            return "http://" + ip + ":" + port + "/";
        }

        String label() {
            return (name != null && !name.isEmpty()) ? (name + " (" + ip + ":" + port + ")") : (ip + ":" + port);
        }
    }

    static class LocalSubnet {
        final String prefix;
        final String broadcast;

        LocalSubnet(String prefix, String broadcast) {
            this.prefix = prefix;
            this.broadcast = broadcast;
        }
    }

    static Map<String, HostInfo> discoverAll(Context ctx) {
        Map<String, HostInfo> found = new LinkedHashMap<>();
        List<LocalSubnet> subnets = getLocalSubnets();

        Thread udpThread = new Thread(() -> runUdpDiscovery(ctx, subnets, found));
        udpThread.start();

        ExecutorService pool = Executors.newFixedThreadPool(36);
        for (LocalSubnet sub : subnets) {
            for (int i = 1; i <= 254; i++) {
                final String ip = sub.prefix + i;
                pool.submit(() -> {
                    HostInfo h = probeHttpUrl("http://" + ip + ":" + DEFAULT_HTTP_PORT + "/", 260);
                    if (h != null) {
                        synchronized (found) {
                            found.put(h.url(), h);
                        }
                    }
                });
            }
        }

        try {
            udpThread.join(900);
        } catch (InterruptedException ignored) {}
        pool.shutdown();
        try {
            pool.awaitTermination(2500, TimeUnit.MILLISECONDS);
        } catch (InterruptedException ignored) {}
        pool.shutdownNow();

        return found;
    }

    static HostInfo probeHttpUrl(String baseUrl, int timeoutMs) {
        HttpURLConnection conn = null;
        try {
            String infoUrl = baseUrl.replaceAll("/+$", "") + "/api/info";
            URL u = new URL(infoUrl);
            conn = (HttpURLConnection) u.openConnection();
            conn.setConnectTimeout(timeoutMs);
            conn.setReadTimeout(timeoutMs);
            conn.setRequestMethod("GET");
            if (conn.getResponseCode() == 200) {
                BufferedReader br = new BufferedReader(new InputStreamReader(conn.getInputStream(), "UTF-8"));
                StringBuilder sb = new StringBuilder();
                String line;
                while ((line = br.readLine()) != null) sb.append(line);
                br.close();
                JSONObject obj = new JSONObject(sb.toString());
                if ("agent-quota-dashboard".equals(obj.optString("service"))) {
                    String ip = u.getHost();
                    int port = obj.optInt("port", u.getPort() > 0 ? u.getPort() : DEFAULT_HTTP_PORT);
                    String name = obj.optString("name", ip);
                    return new HostInfo(ip, port, name);
                }
            }
        } catch (Exception ignored) {
        } finally {
            if (conn != null) conn.disconnect();
        }
        return null;
    }

    private static List<LocalSubnet> getLocalSubnets() {
        List<LocalSubnet> out = new ArrayList<>();
        try {
            Enumeration<NetworkInterface> ifaces = NetworkInterface.getNetworkInterfaces();
            while (ifaces.hasMoreElements()) {
                NetworkInterface nif = ifaces.nextElement();
                if (!nif.isUp() || nif.isLoopback()) continue;
                for (InterfaceAddress ia : nif.getInterfaceAddresses()) {
                    InetAddress addr = ia.getAddress();
                    if (addr instanceof Inet4Address && !addr.isLoopbackAddress()) {
                        String host = addr.getHostAddress();
                        int lastDot = host.lastIndexOf('.');
                        if (lastDot > 0) {
                            String prefix = host.substring(0, lastDot + 1);
                            String bcast = ia.getBroadcast() != null
                                    ? ia.getBroadcast().getHostAddress()
                                    : (prefix + "255");
                            out.add(new LocalSubnet(prefix, bcast));
                        }
                    }
                }
            }
        } catch (Exception ignored) {}
        return out;
    }

    private static void runUdpDiscovery(Context ctx, List<LocalSubnet> subnets, Map<String, HostInfo> found) {
        WifiManager.MulticastLock mLock = null;
        DatagramSocket sock = null;
        try {
            WifiManager wm = (WifiManager) ctx.getApplicationContext().getSystemService(Context.WIFI_SERVICE);
            if (wm != null) {
                mLock = wm.createMulticastLock("agent_quota_discover");
                mLock.setReferenceCounted(false);
                mLock.acquire();
            }
            sock = new DatagramSocket();
            sock.setBroadcast(true);
            sock.setSoTimeout(700);
            byte[] req = "AGENT_QUOTA_DISCOVER".getBytes("UTF-8");

            try {
                sock.send(new DatagramPacket(req, req.length,
                        InetAddress.getByName("255.255.255.255"), DISCOVERY_UDP_PORT));
            } catch (Exception ignored) {}

            for (LocalSubnet sub : subnets) {
                try {
                    sock.send(new DatagramPacket(req, req.length,
                            InetAddress.getByName(sub.broadcast), DISCOVERY_UDP_PORT));
                } catch (Exception ignored) {}
            }

            long deadline = System.currentTimeMillis() + 750;
            byte[] buf = new byte[1024];
            while (System.currentTimeMillis() < deadline) {
                DatagramPacket pkt = new DatagramPacket(buf, buf.length);
                sock.receive(pkt);
                String body = new String(pkt.getData(), 0, pkt.getLength(), "UTF-8");
                JSONObject obj = new JSONObject(body);
                if ("agent-quota-dashboard".equals(obj.optString("service"))) {
                    String ip = pkt.getAddress().getHostAddress();
                    int port = obj.optInt("port", DEFAULT_HTTP_PORT);
                    String name = obj.optString("name", ip);
                    HostInfo h = new HostInfo(ip, port, name);
                    synchronized (found) {
                        found.put(h.url(), h);
                    }
                }
            }
        } catch (Exception ignored) {
        } finally {
            if (sock != null) try { sock.close(); } catch (Exception ignored) {}
            if (mLock != null) try { mLock.release(); } catch (Exception ignored) {}
        }
    }
}
