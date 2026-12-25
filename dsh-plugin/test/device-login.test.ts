import assert from "node:assert/strict";
import { test } from "node:test";
import { registerCommands } from "../src/commands.js";
import { normalizeConfig } from "../src/config.js";
import { deviceName } from "../src/device.js";
import { confirmation, loginCard } from "../src/device-login.js";
import { enterprisePanel } from "../src/status-view.js";
import { centerPanel } from "../src/center-view.js";
import { appsSection } from "../src/apps-view.js";

const base = "https://ee.example";
const shown = "BCDF-GHJK";
const h = (tag: string, props: any, ...children: any[]) => ({ tag, props, children });

test("Web confirmation stays on the configured server and never follows a free-form URL", () => {
  const view = confirmation(base, shown, 600);
  assert.equal(view.url, base + "/device?code=" + shown);
  assert.equal(confirmation(base + "/proxy/", shown).url, base + "/proxy/device?code=" + shown);
  for (const origin of ["javascript:alert(1)", "https://user:pw@ee.example", base + "/?next=abc", "file:///tmp"]) {
    assert.throws(() => confirmation(origin, shown));
  }
  assert.throws(() => confirmation(base, "AAAA-AAAA&next=other"));
  const unsafe = loginCard(h, { ...view, url: "javascript:alert(1)" });
  assert.doesNotMatch(JSON.stringify(unsafe), /href|javascript/);
  const expired = loginCard(h, { ...view, expiresAt: Date.now() - 1 });
  assert.doesNotMatch(JSON.stringify(expired), /href|BCDF/);
  assert.match(JSON.stringify(expired), /过期/);
});

test("enterprise, app and expert panels offer the same user-clickable approval", () => {
  const loginView = confirmation(base, shown);
  const actions: any = { login() {}, refresh() {} };
  for (const tree of [
    enterprisePanel(h, "Example", { failed: true, loginView }, actions),
    centerPanel(h, { loggedIn: false, tab: "experts", category: 0, query: "", loginView }, actions),
    appsSection(h, { loggedIn: false, apps: [], loginView } as any, actions),
  ]) {
    const json = JSON.stringify(tree);
    assert.ok(json.includes(loginView.url));
    assert.match(json, /noopener noreferrer/);
    assert.match(json, /在此浏览器确认/);
  }
});

test("a profile label preserves the real host and is opt-in", () => {
  assert.equal(deviceName("pc", ""), "pc");
  assert.equal(deviceName("pc", " 员工验收  2 "), "pc · 员工验收 2");
  assert.equal(deviceName("pc", "https://foo.example"), "pc");
  assert.ok(deviceName("a".repeat(128), "b".repeat(40)).length <= 128);
});

test("click first, then /ee-login reuses the pending request without disclosing the polling secret", async (t) => {
  const post: { route: string; body: Record<string, string> }[] = [];
  let finish!: (response: Response) => void;
  const poll = new Promise<Response>(resolve => { finish = resolve; });
  const config = normalizeConfig({ base });
  t.mock.method(globalThis, "fetch", async (url: string, init: RequestInit) => {
    const route = new URL(url).pathname;
    const body = JSON.parse(String(init.body));
    post.push({ route, body });
    if (route === "/api/device/code") return Response.json({
      user_code: shown, device_code: "do-not-render", expires_in: 600, interval: 5,
      verification_uri_complete: "https://unrelated.example/device?code=" + shown,
    });
    if (route === "/api/device/token") return poll;
    if (route === "/api/device/setup/attach") return new Response(null, { status: body.setup_code === "ZZZZ-ZZZZ" ? 404 : 204 });
    throw new Error("unknown endpoint");
  });
  const login = registerCommands({ get: () => undefined } as any, config, {} as any);
  const first = await login.login();
  assert.equal(first.kind, "success");
  const view = login.loginView();
  assert.equal(view?.state, "pending");
  assert.doesNotMatch(JSON.stringify([first, view]), /do-not-render|unrelated/);
  assert.equal((await login.login("bad")).kind, "error");
  const second = await login.login("QWER-TZXC");
  assert.match(second.text, /确认授权/);
  assert.equal((await login.login("qwertzxc")).kind, "success");
  assert.deepEqual(post.map(r => r.route), ["/api/device/code", "/api/device/token", "/api/device/setup/attach"]);
  assert.deepEqual(post[2].body, { device_code: "do-not-render", setup_code: "QWER-TZXC" });
  const legacy = await login.login("ZZZZ-ZZZZ");
  assert.equal(legacy.kind, "error");
  assert.ok(legacy.text.includes(base + "/device?code=" + shown));
  assert.deepEqual(login.loginView(), view);
  finish(Response.json({ error: "access_denied" }, { status: 400 }));
  await new Promise(resolve => setImmediate(resolve));
  assert.deepEqual(login.loginView(), { state: "denied" });
});

test("a server change during polling cannot install credentials for the previous server", async (t) => {
  const config = normalizeConfig({ base });
  let finish!: (response: Response) => void;
  const poll = new Promise<Response>(resolve => { finish = resolve; });
  const set = t.mock.fn();
  t.mock.method(globalThis, "fetch", async (url: string) => url.endsWith("/code")
    ? Response.json({ user_code: shown, device_code: "hidden", expires_in: 600, interval: 5 }) : poll);
  const login = registerCommands({ get: () => undefined } as any, config, { set } as any);
  await login.login();
  config.base = "https://next.example";
  assert.equal(login.loginView(), undefined);
  finish(Response.json({ access_token: "previous" }));
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(set.mock.callCount(), 0);
});
