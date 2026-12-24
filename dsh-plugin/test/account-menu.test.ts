import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { accountActions, feedbackDestination, logoutEnterprise, sameAccount } from "../src/sidebar-account.js";
import { registerCommands } from "../src/commands.js";
import { normalizeConfig } from "../src/config.js";
import { TokenManager } from "../src/token.js";
import { registerSkills } from "../src/skills.js";
import { setLang } from "../src/i18n/index.js";

setLang("zh-CN");
const me = { username: "employee", token_prefix: "opaque", department: "operations" };
const legacy = { me, models: [], version: "1.0.4" };
const current = { ...legacy, logout_session: "fixture-session" };
const unwrap = (v: any) => v.value;
const ctx = { sessions: { list: { getSnapshot: () => ({ current: "s-2" }) } } };

test("企业菜单仅列出企业操作，反馈沿用宿主 HTTPS 表单，绝不拼接账号参数", () => {
  assert.deepEqual(accountActions(true), ["settings", "feedback", "info", "logout"]);
  assert.deepEqual(accountActions(false), ["settings", "feedback", "login"]);
  const url = "https://forms.example.org/ask?hide_uid=1";
  assert.equal(feedbackDestination({ contactFormUrl: url }), url);
  for (const input of [
    undefined,
    null,
    2,
    "",
    "http://example.org",
    "javascript:void(0)",
    "//example.org",
    "https://u:p@example.org/",
  ]) {
    assert.equal(feedbackDestination({ contactFormUrl: input }), undefined);
  }
});

test("新版退出只提交本次授权标识，无需会话，出错时不重复执行旧版命令", async () => {
  const attempts: unknown[] = [];
  const commands = { execute: async () => assert.fail("no retry") };
  const remote = {
    logout: async (input: unknown) => {
      attempts.push(input);
      return { value: { kind: "success" } };
    },
  };
  assert.equal((await logoutEnterprise({}, remote, unwrap, current, commands)).kind, "success");
  assert.deepEqual(attempts, [{ sessionId: "fixture-session" }]);
  await assert.rejects(
    logoutEnterprise(
      ctx,
      {
        logout: async () => {
          throw Error("timeout");
        },
      },
      unwrap,
      current,
      commands,
    ),
    /timeout/,
  );
});

test("旧版只走宿主命令服务，登录身份变更、无会话或未挂载命令时不执行", async () => {
  const attempts: unknown[] = [];
  const commands = {
    execute: async (...args: unknown[]) => {
      attempts.push(args);
      return { value: { result: { kind: "success" } } };
    },
  };
  const remote = { overview: async () => ({ value: legacy }) };
  assert.equal((await logoutEnterprise(ctx, remote, unwrap, legacy, commands)).kind, "success");
  for (const different of [
    current,
    undefined,
    { ...legacy, home_base: "https://other.example.org" },
    { ...legacy, me: { ...me, token_prefix: "new" } },
    { ...legacy, me: { ...me, username: "new" } },
  ]) {
    assert.equal(sameAccount(legacy, different), false);
    assert.equal(
      (await logoutEnterprise(ctx, { overview: async () => ({ value: different }) }, unwrap, legacy, commands)).kind,
      "error",
    );
  }
  assert.equal((await logoutEnterprise({}, remote, unwrap, legacy, commands)).kind, "error");
  assert.equal((await logoutEnterprise(ctx, remote, unwrap, legacy)).kind, "error");
  assert.deepEqual(attempts, [["s-2", "/ee-logout", []]]);
});

function fixture(t: import("node:test").TestContext, source = "file") {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), "ee-account-test-"));
  const before = process.env.DSH_HOME;
  process.env.DSH_HOME = home;
  const initialFetch = globalThis.fetch;
  t.after(() => {
    globalThis.fetch = initialFetch;
    if (before === undefined) delete process.env.DSH_HOME;
    else process.env.DSH_HOME = before;
    fs.rmSync(home, { recursive: true, force: true });
  });
  let value: string | undefined = "test-device-A";
  let cleared = 0;
  let called = 0;
  const credentials = {
    resolve: async () => (value ? { value, source } : undefined),
    unset: async () => {
      if (source === "file") value = undefined;
    },
  };
  const registered: Record<string, any> = {};
  const ctx = {
    effect: () => {},
    get: (key: string) =>
      key === "credentials"
        ? credentials
        : key === "profileContext"
          ? { dir: home }
          : key === "commands"
            ? {
                register: (d: any) => {
                  registered[d.name] = d;
                  return () => {};
                },
              }
            : undefined,
  };
  const config = normalizeConfig({ base: "https://ee.example.org", scopes: ["@company"] });
  const tokens = new TokenManager(ctx as any, config);
  const commands = registerCommands(ctx as any, config, tokens, undefined, () => {
    cleared++;
  });
  const revoke = (run: () => Promise<Response>) => {
    globalThis.fetch = async (url, init) => {
      called++;
      assert.equal(String(url), "https://ee.example.org/api/dsh/logout");
      assert.equal(init?.method, "POST");
      assert.equal(new Headers(init?.headers).get("authorization"), "Bearer test-device-A");
      return run();
    };
  };
  return {
    tokens,
    commands,
    config,
    registered,
    home,
    revoke,
    cleared: () => cleared,
    calls: () => called,
    switchTo: (v: string) => {
      value = v;
    },
  };
}
const ok = async () => new Response(null, { status: 204 });
test("确认退出后清除本机企业凭据并撤销当前授权，保留其他账号和配置", async (t) => {
  const f = fixture(t);
  const id = await f.commands.sessionId();
  assert.ok(id && !id.includes("test-device-A"));
  assert.equal(await f.commands.sessionId(), id);
  fs.writeFileSync(f.tokens.envPath(), "DSHEE_TOKEN=test-device-A\nMODEL_KEY=other\n");
  fs.mkdirSync(path.dirname(f.tokens.tokenPath()), { recursive: true });
  fs.writeFileSync(f.tokens.tokenPath(), "test-device-A\n");
  const npm = path.join(f.home, ".npmrc");
  const keep = "@company:registry=https://ee.example.org/npm/\r\n//example.org/:_authToken=other\r\n# keep\r\n";
  fs.writeFileSync(npm, keep + "//ee.example.org/npm/:_authToken=test-device-A\r\n");
  f.revoke(ok);
  const result = await f.commands.logout(id);
  assert.equal(result.kind, "success");
  assert.equal(f.cleared(), 1);
  assert.equal(f.calls(), 1);
  assert.equal(await f.commands.sessionId(), undefined);
  assert.equal(await f.tokens.resolve(), undefined);
  assert.equal(fs.existsSync(f.tokens.tokenPath()), false);
  assert.equal(fs.readFileSync(f.tokens.envPath(), "utf8"), "MODEL_KEY=other\n");
  assert.equal(fs.readFileSync(npm, "utf8"), keep);
  assert.equal((await f.commands.logout(id)).kind, "error");
  assert.equal(f.calls(), 1);
});

test("旧确认框、空请求、切换服务器均不能退出新账号", async (t) => {
  const f = fixture(t);
  f.revoke(ok);
  const before = await f.commands.sessionId();
  assert.ok(before);
  f.switchTo("test-device-B");
  assert.equal((await f.commands.logout(before)).kind, "error");
  assert.equal((await f.commands.logout("")).kind, "error");
  const id = await f.commands.sessionId();
  assert.ok(id && id !== before);
  f.config.base = "https://other.example.org";
  assert.equal((await f.commands.logout(id)).kind, "error");
  assert.equal(f.calls(), 0);
  assert.equal(f.cleared(), 0);
  assert.equal((await f.tokens.resolve())?.value, "test-device-B");
});

test("撤销期间重复确认不多发请求，延迟响应不会清掉新登录", async (t) => {
  const f = fixture(t);
  const id = await f.commands.sessionId();
  let resolve!: (response: Response) => void;
  const wait = new Promise<Response>((done) => {
    resolve = done;
  });
  let started!: () => void;
  const ready = new Promise<void>((done) => {
    started = done;
  });
  f.revoke(() => {
    started();
    return wait;
  });
  const pending = f.commands.logout(id);
  await ready;
  assert.equal((await f.commands.logout(id)).kind, "error");
  assert.equal((await f.commands.login()).kind, "error");
  f.switchTo("test-device-B");
  resolve(await ok());
  assert.equal((await pending).kind, "error");
  assert.equal(f.calls(), 1);
  assert.equal(f.cleared(), 0);
  assert.equal((await f.tokens.resolve())?.value, "test-device-B");
});

test("从本机 .env 移除后不再复用启动快照，授权轮换后新值可用", async (t) => {
  const f = fixture(t, "user-env");
  fs.writeFileSync(f.tokens.envPath(), "DSHEE_TOKEN=test-device-A\n");
  f.revoke(ok);
  const id = await f.commands.sessionId();
  const result = await f.commands.logout(id);
  assert.equal(result.kind, "success");
  assert.equal(await f.tokens.resolve(), undefined);
  f.switchTo("test-device-B");
  assert.equal((await f.tokens.resolve())?.value, "test-device-B");
});

test("外部注入的环境变量仍存在时明确提醒，不能假装已完全清除", async (t) => {
  const f = fixture(t, "env");
  f.revoke(ok);
  const result = await f.commands.logout(await f.commands.sessionId());
  assert.equal(result.kind, "error");
  assert.match(result.text, /环境变量/);
  assert.doesNotMatch(result.text, /test-device-A/);
  assert.equal(f.cleared(), 1);
});

test("旧命令复用退出路径，服务离线时提示仍需撤销，清除本机登录", async (t) => {
  const f = fixture(t);
  f.revoke(async () => {
    throw Error("disconnected");
  });
  const result = await f.registered["ee-logout"].handler({});
  assert.equal(result.kind, "success");
  assert.match(result.text, /未能在服务端吊销/);
  assert.equal(await f.tokens.resolve(), undefined);
  assert.equal(f.cleared(), 1);
});

test("退出清空应用、技能、专家缓存，迟到的旧目录响应不能重新填入", async () => {
  const abort = new AbortController();
  let provider: any;
  let invalidations = 0;
  const host = {
    get: () => undefined,
    skills: {
      registerProvider: (factory: any) => {
        provider = factory({
          signal: abort.signal,
          invalidate: () => {
            invalidations++;
          },
        });
      },
    },
  };
  const data = () =>
    Response.json({
      skills: [{ name: "skill-A", title: "A" }],
      apps: [{ name: "app-A", form: "expert", title: "A" }],
      required_plugins: [],
    });
  let get = async () => data();
  const http = { fetch: async (path: string) => (path === "/api/dsh/catalog" ? get() : new Response(null, { status: 401 })) };
  try {
    const service = await registerSkills(host as any, normalizeConfig({ base: "https://ee.example.org" }), http as any);
    assert.equal((await service.readApps()).length, 1);
    assert.equal((await provider.list()).length, 1);
    let finish!: (r: Response) => void;
    get = () =>
      new Promise<Response>((done) => {
        finish = done;
      });
    const inflight = service.readApps();
    service.clear();
    get = async () => new Response(null, { status: 401 });
    finish(data());
    assert.deepEqual(await inflight, []);
    assert.deepEqual(await provider.list(), []);
    assert.deepEqual((await service.readCenter()).experts, []);
    assert.equal(invalidations, 1);
  } finally {
    abort.abort();
  }
});
