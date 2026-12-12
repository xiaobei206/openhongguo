package com.openhongguo.signer;

import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpHandler;
import com.sun.net.httpserver.HttpServer;

import java.io.*;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.util.Map;

public class SignerServer {

    static final String SERVICE = "openhongguo-signer";
    private static final int MAX_REQUEST_BYTES = 1 << 20;

    private static MetasecEmulator emu;
    /**
     * When set, /feature-hash requires the token, as "Authorization: Bearer
     * <token>" or "X-Signer-Token: <token>". The SDK uses the second: its
     * transports refuse Authorization headers.
     */
    private static String token;
    private static final int MAX_FAILURES = Integer.parseInt(envOr("SIGNER_MAX_FAILURES", "3"));
    private static int failures;

    private static void sendError(HttpExchange exchange, int status, String message) throws IOException {
        sendJson(exchange, status, "{\"error\":\"" + SERVICE + ": " + escapeJson(message) + "\"}");
    }

    private static String envOr(String key, String def) {
        String v = System.getenv(key);
        return v == null || v.isEmpty() ? def : v;
    }

    private static boolean authorized(HttpExchange exchange) {
        if (token == null) return true;
        String given = exchange.getRequestHeaders().getFirst("X-Signer-Token");
        if (given == null) {
            String auth = exchange.getRequestHeaders().getFirst("Authorization");
            if (auth == null || !auth.startsWith("Bearer ")) return false;
            given = auth.substring(7);
        }
        return java.security.MessageDigest.isEqual(
                given.trim().getBytes(StandardCharsets.UTF_8),
                token.getBytes(StandardCharsets.UTF_8));
    }

    public static void main(String[] args) throws Exception {
        // Redirect stdin to /dev/null so unidbg's debugger doesn't block on interactive input
        System.setIn(new ByteArrayInputStream(new byte[0]));

        int port = Integer.parseInt(envOr("SIGNER_PORT", "19830"));
        String host = envOr("SIGNER_HOST", "127.0.0.1");
        String soPath = null;
        String configPath = null;

        for (int i = 0; i < args.length; i++) {
            switch (args[i]) {
                case "--port":
                    port = Integer.parseInt(requireOptionValue(args, ++i, "--port"));
                    break;
                case "--host":
                    host = requireOptionValue(args, ++i, "--host");
                    break;
                case "--so":
                    soPath = requireOptionValue(args, ++i, "--so");
                    break;
                case "--config":
                    configPath = requireOptionValue(args, ++i, "--config");
                    break;
            }
        }

        if (port < 1 || port > 65535) {
            throw new IllegalArgumentException("port must be between 1 and 65535");
        }

        File soFile;
        if (soPath != null) {
            soFile = new File(soPath);
        } else {
            soFile = extractResource("/lib/arm64-v8a/libmetasec_ml.so");
        }

        if (!soFile.exists()) {
            System.err.println("[openhongguo-signer] .so file not found: " + soFile);
            System.exit(1);
        }

        String nativeConfig;
        if (configPath != null) {
            nativeConfig = new String(java.nio.file.Files.readAllBytes(
                    java.nio.file.Paths.get(configPath)), StandardCharsets.UTF_8).trim();
        } else {
            nativeConfig = readResource("/native-config.txt");
        }

        System.out.println("[openhongguo-signer] loading " + soFile.getAbsolutePath());
        emu = new MetasecEmulator(soFile);

        System.out.println("[openhongguo-signer] initializing SDK...");
        emu.initSdk(nativeConfig);
        System.out.println("[openhongguo-signer] SDK handle = " + emu.getSdkHandle());

        emu.waitForInit();

        token = System.getenv("SIGNER_TOKEN");
        if (token != null && token.isEmpty()) token = null;
        if (token == null && !"127.0.0.1".equals(host) && !"localhost".equals(host)) {
            System.out.println("[openhongguo-signer] no SIGNER_TOKEN: anyone who can reach " + host + ":" + port + " can sign requests");
        }
        HttpServer server = HttpServer.create(new InetSocketAddress(host, port), 0);
        server.createContext("/ready", new ReadyHandler());
        server.createContext("/feature-hash", new FeatureHashHandler());
        server.setExecutor(null);
        server.start();

        System.out.println("[openhongguo-signer] HTTP server listening on " + host + ":" + port
                + (token != null ? " (token required)" : ""));
        Thread.currentThread().join();
    }

    private static String requireOptionValue(String[] args, int index, String option) {
        if (index < 0 || index >= args.length || args[index] == null || args[index].isEmpty()) {
            throw new IllegalArgumentException(option + " requires a value");
        }
        return args[index];
    }

    private static String readResource(String path) throws IOException {
        try (InputStream is = SignerServer.class.getResourceAsStream(path)) {
            if (is == null) {
                File f = new File("src/main/resources" + path);
                return new String(java.nio.file.Files.readAllBytes(f.toPath()), StandardCharsets.UTF_8).trim();
            }
            return new String(is.readAllBytes(), StandardCharsets.UTF_8).trim();
        }
    }

    private static File extractResource(String resourcePath) throws IOException {
        InputStream is = SignerServer.class.getResourceAsStream(resourcePath);
        if (is == null) {
            return new File("src/main/resources" + resourcePath);
        }
        File tmp = File.createTempFile("libmetasec_ml", ".so");
        tmp.deleteOnExit();
        try (InputStream source = is; OutputStream os = new FileOutputStream(tmp)) {
            byte[] buf = new byte[8192];
            int n;
            while ((n = source.read(buf)) != -1) {
                os.write(buf, 0, n);
            }
        }
        return tmp;
    }

    static class ReadyHandler implements HttpHandler {
        @Override
        public void handle(HttpExchange exchange) throws IOException {
            if (!"GET".equals(exchange.getRequestMethod())) {
                sendError(exchange, 405, "method not allowed");
                return;
            }
            long h = emu.getSdkHandle();
            sendJson(exchange, 200, "{\"service\":\"" + SERVICE + "\",\"ready\":" + (h != 0) + "}");
        }
    }

    static class FeatureHashHandler implements HttpHandler {
        @Override
        public void handle(HttpExchange exchange) throws IOException {
            if (!"POST".equals(exchange.getRequestMethod())) {
                sendError(exchange, 405, "method not allowed");
                return;
            }

            if (!authorized(exchange)) {
                sendError(exchange, 401, "unauthorized");
                return;
            }
            String reqBody;
            try {
                reqBody = new String(readLimited(exchange.getRequestBody(), MAX_REQUEST_BYTES), StandardCharsets.UTF_8);
            } catch (PayloadTooLargeException tooLarge) {
                sendError(exchange, 413, "request body too large");
                return;
            }

            String url;
            String bodyHex;
            byte[] body = null;
            try {
                url = extractJsonString(reqBody, "url");
                bodyHex = extractJsonString(reqBody, "body_hex");
                if (bodyHex != null && !bodyHex.isEmpty()) {
                    body = hexToBytes(bodyHex);
                }
            } catch (IllegalArgumentException malformed) {
                sendError(exchange, 400, "invalid JSON string or body_hex");
                return;
            }
            if (url == null || url.isBlank()) {
                sendError(exchange, 400, "url is required");
                return;
            }

            try {
                Map<String, String> headers;
                // One emulator, one CPU context: sign one request at a time.
                synchronized (SignerServer.class) {
                    headers = emu.getFeatureHash(url, body);
                    String neptune = headers.get("X-Neptune");
                    if (headers.containsKey("X-Medusa")) {
                        failures = 0;
                    } else if (neptune != null && !neptune.startsWith("-8")) {
                        // The SDK refused this input (e.g. -7 for a bad URL).
                        // That says nothing about the emulator's health.
                        String code = neptune.split("\\|", 2)[0];
                        sendJson(exchange, 422, "{\"error\":\"" + SERVICE + ": signer refused the request\",\"neptune\":\"" + escapeJson(code) + "\"}");
                        return;
                    } else if (++failures >= MAX_FAILURES) {
                        // The emulator state is likely wedged. Exit so the
                        // container's restart policy brings up a fresh one.
                        System.out.println("[openhongguo-signer] " + failures + " signing failures in a row, exiting");
                        sendError(exchange, 503, "signer restarting");
                        System.exit(1);
                    }
                }
                StringBuilder sb = new StringBuilder("{\"headers\":{");
                boolean first = true;
                for (Map.Entry<String, String> e : headers.entrySet()) {
                    if (!first) sb.append(",");
                    sb.append("\"").append(escapeJson(e.getKey())).append("\":\"")
                      .append(escapeJson(e.getValue())).append("\"");
                    first = false;
                }
                sb.append("}}");
                sendJson(exchange, 200, sb.toString());
            } catch (Exception e) {
                // Exception messages may include user-supplied URLs or request data.
                System.err.println("[openhongguo-signer] request failed: " + e.getClass().getSimpleName());
                sendError(exchange, 500, "internal error");
            }
        }
    }

    private static void sendJson(HttpExchange exchange, int code, String json) throws IOException {
        byte[] bytes = json.getBytes(StandardCharsets.UTF_8);
        exchange.getResponseHeaders().set("Content-Type", "application/json");
        exchange.getResponseHeaders().set("Server", SERVICE);
        exchange.sendResponseHeaders(code, bytes.length);
        exchange.getResponseBody().write(bytes);
        exchange.getResponseBody().close();
    }

    private static String extractJsonString(String json, String key) {
        String pattern = "\"" + key + "\"";
        int idx = json.indexOf(pattern);
        if (idx < 0) return null;
        idx = json.indexOf(":", idx + pattern.length());
        if (idx < 0) return null;
        idx++;
        while (idx < json.length() && Character.isWhitespace(json.charAt(idx))) idx++;
        if (idx >= json.length()) return null;
        if (json.charAt(idx) == 'n') return null;
        if (json.charAt(idx) != '"') return null;
        idx++;
        StringBuilder sb = new StringBuilder();
        boolean closed = false;
        while (idx < json.length()) {
            if (json.charAt(idx) == '"') {
                closed = true;
                break;
            }
            char c = json.charAt(idx);
            if (c == '\\') {
                if (idx + 1 >= json.length()) throw new IllegalArgumentException("truncated JSON escape");
                char e = json.charAt(++idx);
                switch (e) {
                    case '"': sb.append('"'); break;
                    case '\\': sb.append('\\'); break;
                    case '/': sb.append('/'); break;
                    case 'n': sb.append('\n'); break;
                    case 't': sb.append('\t'); break;
                    case 'r': sb.append('\r'); break;
                    case 'b': sb.append('\b'); break;
                    case 'f': sb.append('\f'); break;
                    case 'u':
                        if (idx + 4 >= json.length()) throw new IllegalArgumentException("truncated JSON unicode escape");
                        try {
                            sb.append((char) Integer.parseInt(json.substring(idx + 1, idx + 5), 16));
                        } catch (NumberFormatException badHex) {
                            throw new IllegalArgumentException("invalid JSON unicode escape");
                        }
                        idx += 4;
                        break;
                    default: throw new IllegalArgumentException("invalid JSON escape");
                }
            } else {
                if (c < 0x20) throw new IllegalArgumentException("unescaped JSON control character");
                sb.append(c);
            }
            idx++;
        }
        if (!closed) throw new IllegalArgumentException("unterminated JSON string");
        return sb.toString();
    }

    private static byte[] hexToBytes(String hex) {
        int len = hex.length();
        if ((len & 1) != 0) throw new IllegalArgumentException("odd-length hexadecimal input");
        byte[] data = new byte[len / 2];
        for (int i = 0; i < len; i += 2) {
            int high = Character.digit(hex.charAt(i), 16);
            int low = Character.digit(hex.charAt(i + 1), 16);
            if (high < 0 || low < 0) throw new IllegalArgumentException("invalid hexadecimal input");
            data[i / 2] = (byte) ((high << 4) | low);
        }
        return data;
    }

    private static byte[] readLimited(InputStream source, int limit) throws IOException {
        try (InputStream input = source; ByteArrayOutputStream out = new ByteArrayOutputStream()) {
            byte[] buffer = new byte[8192];
            int total = 0;
            int count;
            while ((count = input.read(buffer)) != -1) {
                total += count;
                if (total > limit) throw new PayloadTooLargeException();
                out.write(buffer, 0, count);
            }
            return out.toByteArray();
        }
    }

    private static final class PayloadTooLargeException extends IOException {
        private static final long serialVersionUID = 1L;
    }

    private static String escapeJson(String s) {
        if (s == null) return "null";
        StringBuilder out = new StringBuilder(s.length() + 16);
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            switch (c) {
                case '"': out.append("\\\""); break;
                case '\\': out.append("\\\\"); break;
                case '\b': out.append("\\b"); break;
                case '\f': out.append("\\f"); break;
                case '\n': out.append("\\n"); break;
                case '\r': out.append("\\r"); break;
                case '\t': out.append("\\t"); break;
                default:
                    if (c < 0x20) out.append(String.format("\\u%04x", (int) c));
                    else out.append(c);
            }
        }
        return out.toString();
    }
}
