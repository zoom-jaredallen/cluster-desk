import { test } from "node:test";
import assert from "node:assert/strict";
import { access, accountIdentity, signedInIdentity } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("built-in accounts sign in inside the shell, throttle and return to the same page", async (t) => {
    const { page } = await fixture(t);
    let signedIn = false,
      failures = 0;
    const posts = [];
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({ json: signedIn ? signedInIdentity : accountIdentity() }),
    );
    await page.route("**/auth/**", (r) => {
      const request = r.request(),
        path = new URL(request.url()).pathname;
      posts.push({ path, csrf: request.headers()["x-clusterdesk-request"] });
      if (path === "/auth/password") {
        if (request.postDataJSON().password !== "correct horse battery") {
          failures++;
          return failures >= 2
            ? r.fulfill({
                status: 429,
                headers: { "Retry-After": "2" },
                json: { message: "Too many attempts. Try again later." },
              })
            : r.fulfill({
                status: 401,
                json: { message: "Username or password is incorrect." },
              });
        }
        signedIn = true;
        return r.fulfill({ status: 204 });
      }
      signedIn = false;
      return r.fulfill({ status: 204 });
    });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("heading", { name: "Sign in" }).waitFor();
    await page.getByText("Not signed in").waitFor();
    assert.equal(
      await page
        .getByRole("navigation", { name: "Main navigation" })
        .getByRole("link")
        .count(),
      0,
    );
    const password = page.getByLabel("Password", { exact: true });
    const submit = page.getByRole("button", { name: "Sign in" });
    await page.getByLabel("Username").fill("admin");
    await password.fill("wrong password");
    await submit.click();
    await page
      .getByRole("alert")
      .getByText("Username or password is incorrect.")
      .waitFor();
    assert.equal(await password.inputValue(), "");
    assert.equal(
      await page.evaluate(() => document.activeElement?.id),
      "sign-in-password",
    );
    await password.fill("still wrong");
    await submit.click();
    await page.getByText(/Try again in \d s\./).waitFor();
    assert.equal(await submit.isDisabled(), true);
    await page.waitForFunction(
      () => !document.querySelector(".sign-in .submit")?.disabled,
    );
    await page.getByRole("button", { name: "Show password" }).click();
    assert.equal(await password.getAttribute("type"), "text");
    await password.fill("correct horse battery");
    await submit.click();
    await page.getByRole("heading", { name: "Virtual machines" }).waitFor();
    assert.ok(posts.length >= 3 && posts.every((p) => p.csrf === "1"));
    await page.getByText("administrator", { exact: true }).waitFor();

    // An ended session keeps the route and says where sign-in returns.
    signedIn = false;
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await page.getByText("Your session ended.").waitFor();
    await page.getByText("Returns to Virtual machines in lab").waitFor();
    assert.equal(new URL(page.url()).hash, "#/vms?namespace=lab");
    await page.getByLabel("Username").fill("admin");
    await password.fill("correct horse battery");
    await submit.click();
    await page.getByRole("heading", { name: "Virtual machines" }).waitFor();

    await page.getByRole("button", { name: "Sign out" }).click();
    await page.getByText("Signed out.").waitFor();
  });

  function setupRoutes(page, state) {
    page.route("**/api/v1/session", (r) =>
      r.fulfill({
        json:
          state.stage === "setup"
            ? accountIdentity({ setupRequired: true, setupAccess: state.access || "code" })
            : signedInIdentity,
      }),
    );
    return page.route("**/auth/setup", (r) => {
      const body = r.request().postDataJSON();
      state.posts.push(body);
      if (state.access === "open" && body.token === "" && state.timedOut)
        return r.fulfill({
          status: 403,
          json: { message: "Setup timed out. Restart Cluster Desk to open it again." },
        });
      if (!(state.access === "open" && body.token === "") && body.token !== "cd-setup-AAAA-BBBB-CCCC-DDDD")
        return r.fulfill({
          status: 403,
          json: {
            message:
              "That setup code is not valid or has expired. For a new link, run clusterdesk setup-code in the Cluster Desk pod.",
          },
        });
      state.stage = "in";
      return r.fulfill({
        status: 201,
        json: {
          username: body.username,
          temporaryPasswords: state.temporary || [],
        },
      });
    });
  }

  test("first run creates the administrator without any code at phone width", async (t) => {
    const { page } = await fixture(t, { touch: true });
    const state = {
      stage: "setup",
      access: "open",
      posts: [],
      temporary: [{ username: "ops", role: "operator", password: "K7QM-2XPD-9RTA-W4HN" }],
    };
    await setupRoutes(page, state);
    await page.goto(base + "/");
    await page.getByRole("heading", { name: "Welcome to Cluster Desk" }).waitFor();
    assert.equal(await page.getByLabel("Setup code").count(), 0);
    assert.equal(await page.getByText("kubectl").count(), 0);
    assert.equal(await page.getByLabel("Username").inputValue(), "admin");
    const password = page.getByLabel("Password", { exact: true });
    await password.fill("kubernetes-lab-1");
    assert.equal(await page.locator(".rules li.met").count(), 1);
    await page.getByRole("button", { name: "Create account" }).click();
    await page.getByText("Choose a stronger password.").waitFor();
    assert.equal(state.posts.length, 0);
    await page.getByRole("button", { name: "Show password" }).click();
    assert.equal(await password.getAttribute("type"), "text");
    await password.fill("correct horse battery");
    assert.equal(await page.locator(".rules li.met").count(), 2);
    await page.getByRole("button", { name: "Create account" }).click();
    await page.getByRole("heading", { name: "Hand over temporary passwords" }).waitFor();
    assert.deepEqual(state.posts, [
      { token: "", username: "admin", password: "correct horse battery" },
    ]);
    await page.getByText("K7QM-2XPD-9RTA-W4HN").waitFor();
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth,
      ),
    );
    await page.getByRole("button", { name: "Continue to Cluster Desk" }).click();
    await page.getByRole("heading", { name: "Dashboard" }).waitFor();
    assert.equal(await page.getByText("K7QM-2XPD-9RTA-W4HN").count(), 0);
  });

  test("the password rules say which rule fails and why", async (t) => {
    const { page } = await fixture(t);
    const state = { stage: "setup", access: "open", posts: [] };
    await setupRoutes(page, state);
    await page.goto(base + "/");
    const password = page.getByLabel("Password", { exact: true });
    const failed = page.locator(".rules li.failed");
    // Still typing towards 12 characters is not a failure yet.
    await password.fill("short");
    assert.equal(await failed.count(), 0);
    // A common word fails at once, and the rule names it.
    await password.fill("kubernetes-lab-1");
    assert.equal(await failed.count(), 1);
    assert.match(await failed.innerText(), /“kubernetes”/);
    await page.getByRole("button", { name: "Create account" }).click();
    await page.getByText("Choose a stronger password.").waitFor();
    await page.getByText("Remove “kubernetes”. It's too easy to guess.").waitFor();
    // Your own username counts too.
    await page.getByLabel("Username").fill("pi-admin");
    await password.fill("pi-admin-likes-tea");
    assert.match(await failed.innerText(), /username/);
    // Too short becomes a failure only after trying to submit.
    await password.fill("tea-time");
    await page.getByRole("button", { name: "Create account" }).click();
    assert.equal(await failed.count(), 1);
    assert.match(await failed.innerText(), /12 characters/);
    await page.getByText("Use at least 12 characters.").waitFor();
    assert.equal(state.posts.length, 0);
  });

  test("setup that timed out says to restart, and never asks for a code", async (t) => {
    const { page } = await fixture(t);
    // The window closes while the form is open.
    const state = { stage: "setup", access: "open", posts: [], timedOut: true };
    await setupRoutes(page, state);
    await page.goto(base + "/");
    await page.getByLabel("Password", { exact: true }).fill("correct horse battery");
    await page.getByRole("button", { name: "Create account" }).click();
    await page.getByRole("heading", { name: "Setup timed out" }).waitFor();
    await page.getByText("Restart the computer it runs on").waitFor();
    assert.equal(await page.getByLabel("Setup code").count(), 0);
    await page.getByText("Restart only Cluster Desk").click();
    const command = page.getByText("kubectl -n cluster-desk rollout restart deploy/cluster-desk");
    await command.waitFor();
    // The whole command is visible at desktop width, not cut off.
    assert.ok(await command.evaluate((e) => e.scrollWidth <= e.clientWidth));
    assert.ok(await command.evaluate((e) => e.getBoundingClientRect().right <= e.parentElement.getBoundingClientRect().right));

    // A page opened after the window closed goes straight to the same screen.
    const later = await fixture(t);
    await setupRoutes(later.page, { stage: "setup", access: "expired", posts: [] });
    await later.page.goto(base + "/");
    await later.page.getByRole("heading", { name: "Setup timed out" }).waitFor();
    await later.page.getByRole("button", { name: "I've restarted it" }).waitFor();
    // A setup-code link still works after the window closed.
    const linked = await fixture(t);
    const viaLink = { stage: "setup", access: "expired", posts: [] };
    await setupRoutes(linked.page, viaLink);
    await linked.page.goto(base + "/welcome#code=cd-setup-AAAA-BBBB-CCCC-DDDD");
    await linked.page.getByRole("heading", { name: "Welcome to Cluster Desk" }).waitFor();
    await linked.page.getByLabel("Password", { exact: true }).fill("correct horse battery");
    await linked.page.getByRole("button", { name: "Create account" }).click();
    await linked.page.waitForFunction(() => !document.querySelector(".sign-in"));
    assert.equal(viaLink.posts[0].token, "cd-setup-AAAA-BBBB-CCCC-DDDD");
  });

  test("installs that use a setup code take it from the link or the field", async (t) => {
    const { page } = await fixture(t);
    const state = { stage: "setup", posts: [] };
    await setupRoutes(page, state);
    // The code leaves the address bar and history at once.
    await page.goto(base + "/welcome#code=cd-setup-ZZZZ-ZZZZ-ZZZZ-ZZZZ");
    await page.waitForFunction(() => location.pathname + location.hash === "/");
    await page.getByRole("heading", { name: "Welcome to Cluster Desk" }).waitFor();
    await page.getByLabel("Password", { exact: true }).fill("correct horse battery");
    await page.getByRole("button", { name: "Create account" }).click();
    await page.getByRole("alert").getByText("This link has expired or was already used.").waitFor();
    const code = page.getByLabel("Setup code");
    await page.waitForFunction(() => document.activeElement?.id === "setup-code");
    await page.getByText("kubectl -n cluster-desk exec deploy/cluster-desk -- /clusterdesk setup-code").waitFor();
    assert.equal(await code.inputValue(), "");

    // Pasting the whole new link works too.
    await code.fill("https://pi5.example.test/welcome#code=cd-setup-AAAA-BBBB-CCCC-DDDD");
    await page.getByRole("button", { name: "Create account" }).click();
    await page.getByRole("heading", { name: "Dashboard" }).waitFor();
    assert.equal(state.posts.at(-1).token, "cd-setup-AAAA-BBBB-CCCC-DDDD");

    // Without any link the code field shows from the start.
    const second = await fixture(t);
    await setupRoutes(second.page, { stage: "setup", posts: [] });
    await second.page.goto(base + "/");
    await second.page.getByRole("heading", { name: "Welcome to Cluster Desk" }).waitFor();
    await second.page.getByLabel("Setup code").waitFor();
    await second.page.getByRole("button", { name: "Create account" }).click();
    assert.equal(await second.page.evaluate(() => document.activeElement?.id), "setup-code");
  });

  test("a temporary password unlocks only the password change", async (t) => {
    const { page, calls } = await fixture(t);
    let changed = false;
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({
        json: changed
          ? { ...signedInIdentity, username: "ops", role: "operator" }
          : accountIdentity({ mustChangePassword: true, username: "ops", role: "operator" }),
      }),
    );
    await page.route("**/auth/password/change", (r) => {
      const body = r.request().postDataJSON();
      if (body.current !== "K7QM-2XPD-9RTA-W4HN")
        return r.fulfill({ status: 403, json: { message: "Current password is incorrect." } });
      changed = true;
      return r.fulfill({ status: 204 });
    });
    await page.goto(base + "/");
    await page.getByRole("heading", { name: "Choose a new password" }).waitFor();
    assert.ok(!calls.some((c) => c.path.endsWith("/inventory")));
    await page.getByLabel("Temporary password").fill("wrong");
    await page.getByLabel("New password", { exact: true }).fill("a fresh long passphrase");
    await page.getByLabel("Confirm new password").fill("a fresh long passphrase");
    await page.getByRole("button", { name: "Update password" }).click();
    await page.getByText("Current password is incorrect.").waitFor();
    await page.getByLabel("Temporary password").fill("K7QM-2XPD-9RTA-W4HN");
    await page.getByRole("button", { name: "Update password" }).click();
    await page.getByRole("heading", { name: "Dashboard" }).waitFor();
  });
}
