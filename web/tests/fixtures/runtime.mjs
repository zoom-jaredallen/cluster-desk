import { createServer } from "node:http";
import { once } from "node:events";
import { readFile } from "node:fs/promises";
import { existsSync } from "node:fs";
import { resolve, extname } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright-core";

export const directory = fileURLToPath(new URL("../../dist/", import.meta.url));
export let base;
let browser, server;

export async function startBrowser() {
  // Chromium uses this same listener as a rejecting proxy outside the
  // fixture origin, even on redirects and explicit route.continue().
  server = createServer(async (req, res) => {
    const url = new URL(req.url, base);
    if (url.origin !== base) {
      res.writeHead(403).end();
      return;
    }
    const pathname = url.pathname;
    // Keep an idle EventSource open until the page leaves the dashboard.
    // Firefox treats a synthetic 204 as a connection error.
    if (pathname === "/api/v1/events" && req.method === "GET" && req.headers.accept === "text/event-stream") {
      res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store" });
      res.write(": connected\n\n");
      return;
    }
    const file = resolve(
      directory,
      "." + (pathname === "/" || pathname === "/welcome" ? "/index.html" : pathname),
    );
    if (!file.startsWith(directory)) {
      res.writeHead(404).end();
      return;
    }
    try {
      const bytes = await readFile(file);
      if (pathname === "/ssh-worker.js")
        res.setHeader(
          "Content-Security-Policy",
          "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'",
        );
      res.setHeader(
        "Content-Type",
        { ".js": "text/javascript", ".css": "text/css", ".html": "text/html", ".svg": "image/svg+xml" }[
          extname(file)
        ] || "application/octet-stream",
      );
      res.end(bytes);
    } catch {
      res.writeHead(404).end();
    }
  });
  // Playwright route.fetch uses CONNECT even for HTTP. Serve that socket
  // locally for our exact address. Never open an outbound connection.
  server.on("connect", (req, socket) => {
    if (req.url !== new URL(base).host) return socket.destroy();
    socket.write("HTTP/1.1 200 Connection Established\r\n\r\n");
    server.emit("connection", socket);
  });
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  base = "http://127.0.0.1:" + server.address().port;
  const defaultMac = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
  browser = await chromium.launch({
    executablePath: process.env.CHROME_BIN || (existsSync(defaultMac) ? defaultMac : undefined),
    headless: true,
    proxy: { server: base, bypass: "<-loopback>" },
  });
}

export async function stopBrowser() {
  try {
    await browser?.close();
  } finally {
    if (server?.listening) await new Promise(resolve => server.close(resolve));
  }
}

export async function newContext(t, options) {
  t.signal.throwIfAborted();
  // Leave the proxy unset so pages and context.request both inherit the
  // rejecting launch proxy, even if the caller supplied a different one.
  const pending = browser.newContext({ ...options, proxy: undefined, serviceWorkers: "block" });
  // Own the context before awaiting creation. Abort can arrive during
  // setup and a timed-out test need not reach its own cleanup code.
  let closing;
  const close = () => closing ??= pending.then(context => context.close());
  const cancel = () => { close().catch(() => {}); };
  t.signal.addEventListener("abort", cancel, { once: true });
  t.after(() => {
    t.signal.removeEventListener("abort", cancel);
    return close();
  });
  const context = await pending;
  t.signal.throwIfAborted();
  // Playwright tries page handlers first, then context handlers newest
  // first. Explicit mocks and existing fallback chains keep precedence.
  await context.route("**/*", route =>
    new URL(route.request().url()).origin === base ? route.continue() : route.abort("blockedbyclient"),
  );
  await context.routeWebSocket(url => url.origin !== base.replace(/^http/, "ws"), socket => socket.close());
  return context;
}

export async function newPage(t, options) {
  return (await newContext(t, options)).newPage();
}
