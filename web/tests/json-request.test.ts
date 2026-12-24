import assert from "node:assert/strict";
import { registerHooks } from "node:module";
import test from "node:test";

// Node's type stripping requires the extension that Vite supplies in the UI.
const resolver = registerHooks({
  resolve(specifier, context, next) {
    return next(specifier === "./json-request" ? "./json-request.ts" : specifier, context);
  },
});
const { request, readInventory } = await import("../src/dns-api.ts");
const { submit, WorkloadValidationError } = await import("../src/workload-api.ts");
const { post: commit } = await import("../src/git-request.ts");
resolver.deregister();

test("DNS reads and reviewed changes keep paths, headers and confirmation", async (t) => {
  const post = { ticket: "review", confirm: "lab" };
  const fetch = t.mock.method(globalThis, "fetch", async () => Response.json({ ok: true }));
  await request("records?destination=lab");
  await request("marketplace", post);
  await submit("/actions", post);
  assert.deepEqual(fetch.mock.calls.map(c => c.arguments[0]), [
    "/api/v1/dns/records?destination=lab", "/api/v1/marketplace/external-dns", "/actions",
  ]);
  for (const [index, call] of fetch.mock.calls.entries()) {
    const options = call.arguments[1]!;
    const headers = new Headers(options.headers);
    assert.equal(options.cache, "no-store");
    assert.equal(options.credentials, "same-origin");
    assert.equal(options.method, index ? "POST" : "GET");
    if (index) {
      assert.equal(headers.get("X-ClusterDesk-Request"), "1");
      assert.equal(headers.get("Content-Type"), "application/json");
      assert.equal(options.body, JSON.stringify(post));
      assert.equal(options.redirect, "error");
    } else {
      assert.equal(headers.get("Accept"), "application/json");
      assert.equal(headers.has("X-ClusterDesk-Request"), false);
      assert.equal(options.body, undefined);
    }
  }
});

test("only current requests announce session expiry, even for non-JSON 401s", async (t) => {
  const events = new EventTarget();
  Object.defineProperty(globalThis, "window", { value: events, configurable: true });
  t.after(() => Reflect.deleteProperty(globalThis, "window"));
  let expired = 0;
  events.addEventListener("clusterdesk-session-expired", () => expired++);
  t.mock.method(globalThis, "fetch", async () => new Response("unauthorized", { status: 401 }));
  const old = new AbortController();
  const stale = request("records", undefined, old.signal);
  old.abort();
  await assert.rejects(stale, { name: "AbortError" });
  assert.equal(expired, 0);
  await assert.rejects(request("records"), /DNS request failed/);
  await assert.rejects(submit("/actions", {}), /Refresh before retrying/);
  assert.equal(expired, 2);
});

test("abort during parsing discards obsolete DNS results and stops paging", async (t) => {
  const old = new AbortController();
  const fetch = t.mock.method(globalThis, "fetch", async () => {
    const response = Response.json({});
    response.json = async () => {
      old.abort();
      return { items: [{ name: "obsolete" }], next: "second" };
    };
    return response;
  });
  const page = await readInventory("destination=lab", old.signal);
  assert.deepEqual(page.items, []);
  await assert.rejects(request("lookup", {}, old.signal), { name: "AbortError" });
  assert.equal(fetch.mock.callCount(), 1);
});

test("validation keeps the workload editor open and denial retains DNS guidance", async (t) => {
  let status = 422;
  t.mock.method(globalThis, "fetch", async () =>
    Response.json({ error: { message: "Check namespace." } }, { status }),
  );
  for (status of [400, 422]) {
    await assert.rejects(submit("/actions", {}), (error) =>
      error instanceof WorkloadValidationError && error.message === "Check namespace.",
    );
  }
  status = 403;
  await assert.rejects(request("records"), /Access denied. Check DNS permissions. Check namespace./);
  status = 409;
  await assert.rejects(submit("/actions", {}), (error) =>
    error instanceof Error && !(error instanceof WorkloadValidationError) &&
    error.message === "Check namespace.",
  );
});

test("a deadline during response parsing leaves an uncertain write unrepeated", async (t) => {
  const deadline = new AbortController();
  t.mock.method(AbortSignal, "timeout", () => deadline.signal);
  const fetch = t.mock.method(globalThis, "fetch", async () => {
    const response = Response.json({});
    response.json = async () => {
      deadline.abort(new DOMException("deadline", "TimeoutError"));
      throw deadline.signal.reason;
    };
    return response;
  });
  await assert.rejects(submit("/actions", {}), /timed out.*before retrying/i);
  assert.equal(fetch.mock.callCount(), 1);
});

test("failed writes never replay on gateway or network failure", async (t) => {
  const fetch = t.mock.method(globalThis, "fetch", async () => {
    throw new TypeError("offline");
  });
  await assert.rejects(request("apply", {}), /before retrying/);
  fetch.mock.mockImplementation(async () => new Response("gateway", { status: 502 }));
  await assert.rejects(submit("/actions", {}), /Refresh before retrying/);
  assert.equal(fetch.mock.callCount(), 2);
});

test("an empty or malformed success cannot confirm a change", async (t) => {
  const fetch = t.mock.method(globalThis, "fetch", async () => new Response(null, { status: 204 }));
  await assert.rejects(request("apply", {}), /Outcome unknown.*before retrying/);
  fetch.mock.mockImplementation(async () => new Response("<html>proxy</html>"));
  await assert.rejects(submit("/actions", {}), /Outcome unknown.*before retrying/);
  assert.equal(fetch.mock.callCount(), 2);
});

test("VM changes accept empty acknowledgements and preserve identity without replay", async t => {
  const { sendChange, requestJSON } = await import("../src/json-request.ts");
  const fetch = t.mock.method(globalThis, "fetch", async () =>
    new Response(null, { status: 204 }));
  const failure = (status, message) => Error(status + " " + message);
  for (const method of ["PATCH", "DELETE"]) {
    await sendChange("/vm", { method, body: { name: "test" }, vmUID: "original", failure });
    const init = fetch.mock.calls.at(-1).arguments[1];
    assert.equal(init.method, method);
    assert.equal(init.headers["X-ClusterDesk-VM-UID"], "original");
    assert.equal(init.headers["X-ClusterDesk-Request"], "1");
    assert.equal(init.redirect, "error");
  }
  await assert.rejects(requestJSON("/vm", { method:"GET", vmUID:"original", failure }), /invalid response/);
  assert.equal(fetch.mock.calls.at(-1).arguments[1].headers["X-ClusterDesk-VM-UID"], "original");
  fetch.mock.mockImplementation(async () => { throw Error("lost"); });
  await assert.rejects(sendChange("/vm", { method:"DELETE", body: {}, failure }), /Outcome unknown/);
  assert.equal(fetch.mock.callCount(), 4);
});

test("Git changes preserve VM identity and surface nested failures", async t => {
  const fetch = t.mock.method(globalThis, "fetch", async () =>
    Response.json({ error: { message: "Branch moved" } }, {status:409}));
  await assert.rejects(commit("/git", {}, "original"), /Branch moved/);
  assert.equal(fetch.mock.calls[0].arguments[1].headers["X-ClusterDesk-VM-UID"], "original");
  assert.equal(fetch.mock.callCount(), 1);
});

test("review workflows distinguish previews from accepted changes without replay", async t => {
  const { requestJSONWithStatus } = await import("../src/json-request.ts");
  const body = { state: "accepted" };
  let status = 200;
  const fetch = t.mock.method(globalThis, "fetch", async () => Response.json(body, { status }));
  const options = {
    method: "POST" as const, body: { token: "review" },
    failure: (code: number, message: string) => Error(code + " " + message),
  };
  for (status of [200, 202]) {
    assert.deepEqual(await requestJSONWithStatus("/reconcile", options), { status, data: body });
    assert.equal(fetch.mock.calls.at(-1)?.arguments[1]?.redirect, "error");
  }
  status = 409;
  await assert.rejects(requestJSONWithStatus("/reconcile", options), /409/);
  fetch.mock.mockImplementation(async () => new Response(null, {status: 204}));
  await assert.rejects(requestJSONWithStatus("/reconcile", options), /Outcome unknown/);
  assert.equal(fetch.mock.callCount(), 4);
});

test("reviewed network writes reject redirects and preserve VM identity", async t => {
  const { requestJSON } = await import("../src/json-request.ts");
  const options = {
    method: "PATCH" as const, vmUID: "original", body: { ticket: "review" },
    failure: (code: number, message: string) => Error(code + " " + message),
  };
  const fetch = t.mock.method(globalThis, "fetch", async () => { throw Error("redirect"); });
  await assert.rejects(requestJSON("/networks", options), /Outcome unknown/);
  const init = fetch.mock.calls[0].arguments[1];
  assert.equal(init.redirect, "error");
  assert.equal(init.headers["X-ClusterDesk-VM-UID"], "original");
  assert.equal(init.body, JSON.stringify(options.body));
  assert.equal(fetch.mock.callCount(), 1);
});

test("DNS requests the complete projection once and follows legacy cursors when necessary", async (t) => {
  const queries: string[] = [];
  t.mock.method(globalThis, "fetch", async (url) => {
    queries.push(String(url));
    return Response.json({ items: [{ name: "row" }], warnings: ["partial"], next: queries.length === 1 ? "more" : "" });
  });
  const page = await readInventory("destination=lan&namespace=apps");
  assert.deepEqual(queries, [
    "/api/v1/dns/records?destination=lan&namespace=apps&complete=true",
    "/api/v1/dns/records?destination=lan&namespace=apps&cursor=more",
  ]);
  assert.equal(page.items.length, 2);
  assert.deepEqual(page.warnings, ["partial"]);
});
