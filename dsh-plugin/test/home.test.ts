import { test } from "node:test";
import assert from "node:assert/strict";
import {
  catalogPreview,
  hasDutyPreviewHint,
  previewDuties,
  createHomeStore,
  departmentLinks,
  sidebarDestinations,
  departmentOptions,
  findDeliveredApps,
  readHomeDraft,
  homeKey,
  type CallHome,
  type HomeData,
} from "../src/home-model.js";
import { homeRequest, type HomeRequest } from "../src/home-remote.js";
import { readMemberDepartments } from "../src/overview.js";

test("后台与知识库在旧版首页和空目录下可用，不编造缺口数", () => {
  const state = { key: "account", base: "https://service.example:8443/team/" };
  for (const source of [
    { ...state, legacy: true },
    { ...state, loading: true },
    { ...state, error: "unavailable" },
    { ...state, data: {} as HomeData },
  ]) {
    assert.deepEqual(sidebarDestinations(source), {
      admin: "https://service.example:8443/team/admin",
      knowledge: "https://service.example:8443/team/knowledge",
      count: undefined,
    });
  }
  assert.equal(sidebarDestinations({ ...state, key: "" }), undefined);
  for (const base of [
    "",
    "/relative",
    "https:///untrusted.invalid",
    "javascript:alert(1)",
    "//host",
    "https://user:pass@host",
    "http://host?q=private",
    "https://host#private",
  ]) {
    assert.equal(sidebarDestinations({ ...state, base }), undefined);
  }
});

test("知识维护者沿用真实缺口数和单库地址，多个库或无有效标识时打开列表", () => {
  const destination = (gaps?: number, knowledge_id?: number) =>
    sidebarDestinations({ key: "account", base: "https://service.example", data: { gaps, knowledge_id } as HomeData });
  assert.deepEqual(destination(3, 7), {
    admin: "https://service.example/admin",
    knowledge: "https://service.example/knowledge/7",
    count: 3,
  });
  assert.equal(destination(0, 7)?.count, 0);
  assert.equal(destination(4)?.knowledge, "https://service.example/knowledge");
  for (const value of [undefined, -1, Infinity, 2.5, Number.MAX_SAFE_INTEGER + 1]) {
    assert.equal(destination(value, 10)?.count, undefined);
    assert.equal(destination(value, 10)?.knowledge, "https://service.example/knowledge");
    assert.equal(destination(7, value)?.knowledge, "https://service.example/knowledge");
  }
});

test("旧插件仅需读取一次后台地址，切换企业与退出时丢弃迟到的地址", async () => {
  const resolves: ((value: string) => void)[] = [];
  const store = createHomeStore(
    async () => {
      throw new Error("old bridge should not call /home");
    },
    () => new Promise<string>((done) => resolves.push(done)),
  );
  store.identify({ username: "a" }, true);
  store.identify({ username: "a" }, true);
  assert.equal(resolves.length, 1);
  store.identify({ username: "b" }, true);
  resolves[0]("https://a.invalid");
  await Promise.resolve();
  assert.equal(sidebarDestinations(store.get()), undefined);
  resolves[1]("http://b.example");
  await Promise.resolve();
  assert.equal(sidebarDestinations(store.get())?.admin, "http://b.example/admin");
  store.identify({ username: "c" }, true);
  store.identify();
  resolves[2]("https://c.invalid");
  await Promise.resolve();
  assert.equal(sidebarDestinations(store.get()), undefined);
  assert.equal(store.get().base, "");
});

test("旧服务器返回 404 时从设备插件读取企业地址，不调用管理和登录接口", async () => {
  const calls: string[] = [];
  const store = createHomeStore(
    async (req) => {
      calls.push(req.action);
      return { legacy: true, base: "http://service.example" };
    },
    async () => {
      throw new Error("extra settings read");
    },
  );
  store.identify({ username: "employee", admin_live: false });
  await Promise.resolve();
  assert.equal(sidebarDestinations(store.get())?.knowledge, "http://service.example/knowledge");
  assert.deepEqual(calls, ["load"]);
  store.identify();
  assert.equal(sidebarDestinations(store.get()), undefined);
});

test("首页的 7 个 HTTP 操作路径固定，部门名经过编码，问题只放在 POST 正文中", async () => {
  const sent: unknown[][] = [];
  const http = {
    async fetch(path: string, init?: RequestInit, timeout?: number) {
      sent.push([path, init?.method ?? "GET", init?.body, timeout]);
      return Response.json({ ok: true });
    },
  };
  for (const req of [
    { action: "load", department: "分部/销售 & 采购" },
    { action: "ask", data: { question: "我的问题" } },
    { action: "sync" },
    { action: "profile" },
    { action: "inbox" },
    { action: "read" },
    { action: "escalate" },
  ] as HomeRequest[]) {
    const res = await homeRequest(http, "https://test.example", req);
    assert.equal(res.base, "https://test.example");
    assert.deepEqual(res.payload, { ok: true });
  }
  assert.deepEqual(sent[0], ["/api/dsh/home?department=" + encodeURIComponent("分部/销售 & 采购"), "GET", undefined, 12000]);
  assert.deepEqual(sent[1], ["/api/dsh/route/ask", "POST", JSON.stringify({ question: "我的问题" }), 12000]);
  assert.equal(sent[2][3], 120000);
  assert.deepEqual(
    sent.map((x) => x[1]),
    ["GET", "POST", "POST", "POST", "GET", "POST", "POST"],
  );
  for (const action of ["__proto__", "constructor", "toString", "../admin", "/api/dsh/home"]) {
    await assert.rejects(homeRequest(http, "", { action } as HomeRequest));
  }
  assert.equal(sent.length, 7);
});

test("旧后台入口只使用配置中的服务地址和固定路径，不携带账号、参数或网页登录票据", () => {
  assert.deepEqual(
    departmentLinks("https://service.example:8443/company/").map((l) => l.url),
    [
      "https://service.example:8443/company/admin/users",
      "https://service.example:8443/company/admin/stats",
      "https://service.example:8443/company/admin/auth#auth-oidc",
      "https://service.example:8443/company/tokens",
    ],
  );
  assert.equal(departmentLinks("http://127.0.0.1:1234")[0].name, "用户与部门");
  for (const bad of [
    undefined,
    false,
    {},
    "",
    "javascript:foo",
    "file:///local",
    "/admin",
    "//other.invalid",
    "https://",
    "https://admin:secret@test.invalid",
    "https://service.example?code=x",
    "https://service.example/#top",
    "http://example.invalid\\foo",
    "https://x. invalid",
  ]) {
    assert.deepEqual(departmentLinks(bad), []);
  }
});
test("旧版部门统计只在管理员主动请求后读取，投影去重部门名称，忽略其他数据", async () => {
  const calls: unknown[] = [];
  const read = () =>
    readMemberDepartments({
      hasTool: (name) => name === "ee_stats",
      async callTool(name, args) {
        calls.push({ name, args });
        return {
          structuredContent: {
            usage: 1,
            departments: [
              { department: " 研发部", users: 2, secret: "private" },
              { department: "研发部", users: 3 },
              { department: "人事部", users: 1 },
              { department: " ", users: 6 },
              { department: "离职组", users: 0 },
              { department: 1, users: 1 },
              null,
            ],
            users: ["private"],
          },
        };
      },
    });
  assert.deepEqual((await read()).sort(), ["人事部", "研发部"].sort());
  assert.deepEqual(calls, [{ name: "ee_stats", args: { action: "query", days: 1 } }]);
  const text = JSON.stringify({ departments: [{ department: "1", users: 1 }] });
  assert.deepEqual(
    await readMemberDepartments({ hasTool: () => true, callTool: async () => ({ content: [{ type: "text", text }] }) }),
    ["1"],
  );
});
test("旧版统计工具缺失、错误或返回意外数据时不尝试读取用户列表", async () => {
  let calls = 0;
  await assert.rejects(
    readMemberDepartments({
      hasTool: () => false,
      callTool: async () => {
        calls++;
      },
    }),
  );
  assert.equal(calls, 0);
  for (const res of [{ isError: true }, { structuredContent: { users: [] } }, { content: [{ type: "text", text: "no JSON" }] }]) {
    await assert.rejects(
      readMemberDepartments({
        hasTool: () => true,
        callTool: async (name) => {
          assert.equal(name, "ee_stats");
          return res;
        },
      }),
    );
  }
});
test("旧版首页通过设备身份调用统计，不接受自选路径、工具名和查询参数", async () => {
  const requests: string[] = [];
  const rpc = async (...args: unknown[]) => {
    assert.deepEqual(args, []);
    return ["设备部"];
  };
  const http = {
    fetch: async (path: string) => {
      requests.push(path);
      return path === "/api/dsh/home"
        ? new Response("missing", { status: 404 })
        : Response.json({ username: "me", token_prefix: "p", admin_live: true });
    },
  };
  const r = await homeRequest(http, "https://service.example", { action: "load" }, rpc);
  assert.equal(r.legacy, true);
  assert.equal(r.memberSource, true);
  assert.deepEqual(requests, ["/api/dsh/home"]);
  const res = await homeRequest(
    http,
    "",
    { action: "members", data: { path: "/api/admin/users", action: "update", tool: "ee_users" } },
    rpc,
  );
  assert.deepEqual(res, { payload: { names: ["设备部"] } });
  assert.deepEqual(requests.slice(1), ["/api/dsh/whoami", "/api/dsh/whoami"]);
  await assert.rejects(homeRequest(http, "", { action: "members" }));
});
test("成员部门请求在普通模式、权限中途收回及换账号后拒绝返回结果", async () => {
  const actor = { username: "me", token_prefix: "p", admin_live: true };
  for (const [first, last, called] of [
    [{ ...actor, admin_live: false }, actor, false],
    [{ ...actor, token_prefix: "" }, actor, false],
    [actor, { ...actor, admin_live: false }, true],
    [actor, { ...actor, username: "other" }, true],
    [actor, { ...actor, token_prefix: "new" }, true],
    [actor, null, true],
  ] as const) {
    let invoked = false;
    const result = await homeRequest(
      { fetch: async () => (invoked && !last ? new Response("", { status: 401 }) : Response.json(invoked ? last : first)) },
      "",
      { action: "members" },
      async () => {
        invoked = true;
        return ["财务部"];
      },
    );
    assert.equal(invoked, called);
    assert.equal(result.status, 403);
    assert.equal(result.payload, undefined);
  }
});
test("当前账号部门与管理模式变化立即清空旧选择，旧桥接不宣称支持统计", async () => {
  const me = { username: "me", token_prefix: "abc", admin_live: true, department: " 法务部 " };
  const store = createHomeStore(async () => ({ legacy: true, memberSource: true }));
  store.identify(me);
  await Promise.resolve();
  assert.equal(store.get().canReadMembers, true);
  assert.equal(store.get().accountDepartment, "法务部");
  store.identify({ ...me, department: "研发部", admin_live: false });
  assert.equal(store.get().canReadMembers, undefined);
  await Promise.resolve();
  assert.equal(store.get().canReadMembers, false);
  assert.equal(store.get().accountDepartment, "研发部");
  store.identify(me, true);
  assert.equal(store.get().accountDepartment, "法务部");
  assert.equal(store.get().canReadMembers, undefined);
  assert.notEqual(homeKey(me), homeKey({ ...me, department: "其他" }));
  store.identify();
  assert.equal(store.get().accountDepartment, undefined);
});
test("成员部门用于筛选已下发目录，无匹配的自由文本不会构造正则或伪造应用", () => {
  const apps = ["通用助手", "代码审查", "入职顾问", "报销审核", "IT 服务台", "合同审查", "续约谈判"].map((title, i) => ({
    name: "app-" + i,
    title,
    starters: [],
    description: "",
    version: 1,
    launch: "new" as const,
    featured: i === 0,
  }));
  for (const [dept, expected] of [
    ["研发部", "代码审查"],
    ["财务部", "报销审核"],
    ["IT 部", "IT 服务台"],
    ["信息技术部", "IT 服务台"],
    ["人力资源部", "入职顾问"],
    ["法务部", "合同审查"],
    ["销售部", "续约谈判"],
  ]) {
    assert.equal(catalogPreview(apps, dept).cards[0].title, expected);
  }
  for (const label of ["1", "特别工作室", "(.*)+["]) assert.deepEqual(catalogPreview(apps, label), catalogPreview(apps));
});

test("旧服务端只在首页 404 或返回 HTML 时回落；不能把拒绝访问当成老版本", async () => {
  for (const [response, legacy] of [
    [new Response("missing", { status: 404 }), true],
    [new Response("<html>", { headers: { "content-type": "text/html" } }), true],
    [Response.json({ error: "denied" }, { status: 403 }), false],
    [new Response("fail", { status: 502 }), false],
  ] as const) {
    const http = { fetch: async () => response.clone() };
    assert.equal(!!(await homeRequest(http, "", { action: "load" })).legacy, legacy);
    assert.equal(!!(await homeRequest(http, "", { action: "ask" })).legacy, false);
  }
});

test("相同身份只请求一次，员工切换、退出和卸载后丢弃过期响应", async () => {
  const callbacks: ((x: any) => void)[] = [];
  const store = createHomeStore((() => new Promise((resolve) => callbacks.push(resolve))) as CallHome);
  const me = { username: "a", token_prefix: "1" };
  store.identify(me);
  store.identify(me);
  assert.equal(callbacks.length, 1);
  store.identify({ username: "b" });
  const reply = (username: string) => ({
    payload: { protocol: 1, username, diagnosis: { version: 0, confirmed: 0 }, cards: [], suggestions: [] },
  });
  callbacks[1](reply("b"));
  callbacks[0](reply("a"));
  await Promise.resolve();
  assert.equal(store.get().data?.username, "b");
  store.identify(me);
  assert.equal(store.get().data, undefined);
  store.identify();
  callbacks[2](reply("a"));
  await Promise.resolve();
  assert.deepEqual(store.get(), { key: "", base: "" });
  store.identify(me);
  store.dispose();
  callbacks[3](reply("a"));
  await Promise.resolve();
  assert.equal(store.get().key, "");
  assert.notEqual(homeKey(me), homeKey({ ...me, token_prefix: "2" }));
  assert.notEqual(homeKey(me), homeKey({ ...me, admin_live: true }));
  assert.notEqual(homeKey(me), homeKey({ ...me, home_base: "https://other.example" }));
});

test("撤权后回到本人部门，账号响应不一致时隐藏数据，旧后端不调用新方法", async () => {
  const calls: (string | undefined)[] = [];
  const store = createHomeStore((async (req: HomeRequest) => {
    calls.push(req.department);
    if (req.department) return { status: 403 };
    return {
      payload: {
        username: calls.length > 3 ? "other" : "me",
        protocol: 1,
        cards: [],
        suggestions: [],
        diagnosis: { version: 0, confirmed: 0 },
      },
    };
  }) as CallHome);
  const person = { username: "me" };
  store.identify(person);
  await Promise.resolve();
  await store.reload("财务");
  assert.deepEqual(calls, ["", "财务", undefined]);
  assert.equal(store.get().data?.username, "me");
  await store.reload();
  assert.equal(store.get().data, undefined);
  assert.ok(store.get().error);
  store.identify(person, true);
  await store.reload();
  assert.equal(calls.length, 4);
  assert.equal(store.get().legacy, true);
});

function editor() {
  const s = {
    phase: "plain",
    draft: "  报销  ",
    draftRev: 8,
    attachmentIds: [] as number[],
    occurrences: [] as any[],
    quotes: [] as any[],
  };
  let current = "hero";
  let commits = 0;
  const input = {
    state: { getSnapshot: () => ({ ...s }) },
    actions: { setDraft: (v: string) => (s.draft = v), persistDraft: () => commits++ },
  };
  const ctx = {
    sessions: { list: { getSnapshot: () => ({ current }) }, scope: (id: string) => ({ id }) },
    conversation: { input: { for: () => input } },
  };
  return { s, read: () => readHomeDraft(ctx)!, switch: () => (current = "another"), commits: () => commits };
}

test("只读取独立的普通文本，跳过指令、附件、引用、超长草稿和忙碌状态", () => {
  assert.equal(readHomeDraft({}), undefined);
  for (const patch of [
    { draft: " /x" },
    { draft: "@张三" },
    { draft: "米".repeat(601) },
    { phase: "locked" },
    { attachmentIds: [1] },
    { occurrences: [{}] },
    { quotes: [{}] },
  ]) {
    const e = editor();
    Object.assign(e.s, patch);
    assert.equal(e.read().supported, false);
  }
  const e = editor();
  e.s.draft = "🌾".repeat(600);
  assert.equal(e.read().supported, true);
});

test("切换会话、更改草稿或后加附件都不会误清草稿，成功只清原文一次", () => {
  for (const update of [
    (e: any) => e.switch(),
    (e: any) => e.s.draftRev++,
    (e: any) => e.s.attachmentIds.push(1),
    (e: any) => (e.s.draft = "已改"),
  ]) {
    const e = editor(),
      d = e.read();
    assert.equal(d.text, "报销");
    update(e);
    assert.equal(d.valid(), false);
    d.clear();
    assert.equal(e.commits(), 0);
    assert.ok(e.s.draft);
  }
  const e = editor(),
    d = e.read();
  d.clear();
  d.clear();
  assert.equal(e.commits(), 1);
  assert.equal(e.s.draft, "");
});

test("旧目录只用已下发卡片，最多 4 张卡和 3 条可用建议，不伪造诊断", () => {
  const apps = Array.from({ length: 6 }, (_, i) => ({
    name: "a" + i,
    title: "应用" + i,
    version: 1,
    description: "",
    starters: ["/不要启动", "问题" + i],
    launch: "new" as const,
    featured: i === 5,
    missing: i === 2 ? ["restricted"] : [],
  }));
  const { cards, suggestions } = catalogPreview(apps);
  assert.equal(cards.length, 4);
  assert.equal(cards[0].name, "a5");
  assert.ok(!cards.some((c) => c.reason === "诊断首推"));
  assert.equal(cards.find((c) => c.name === "a2")?.action, "details");
  assert.deepEqual(
    suggestions.map((s) => s.text),
    ["问题5", "问题0", "问题1"],
  );
  assert.equal(apps[0].name, "a0");
});

test("旧接入插件只根据设备状态或企业系统手册显示本地筛选，账号名不授予权限", async () => {
  const store = createHomeStore(async () => ({ legacy: true }));
  store.identify({ username: "admin" }, true);
  assert.equal(store.get().legacyDutyHint, undefined);
  const guide = { name: "dsh-ee-guide", modelInvocable: true };
  const access = { name: "dsh-ee-access-config", modelInvocable: true };
  assert.equal(hasDutyPreviewHint(undefined), false);
  assert.equal(hasDutyPreviewHint([guide]), false);
  assert.equal(hasDutyPreviewHint([access]), false);
  assert.equal(hasDutyPreviewHint([guide, { ...access, path: "./SKILL.md" }]), false);
  assert.equal(hasDutyPreviewHint([guide, { ...access, modelInvocable: false }]), false);
  assert.equal(hasDutyPreviewHint([guide, access]), true);
  assert.equal(hasDutyPreviewHint([guide, { ...access, name: "dsh-ee-admin" }]), true);
  store.identify({ username: "manager", home_admin: true }, true);
  assert.equal(store.get().legacyDutyHint, true);
  store.identify({ username: "manager", home_admin: false, admin_live: true }, true);
  assert.equal(store.get().legacyDutyHint, false);
  store.identify({ username: "manager", admin_live: true });
  await Promise.resolve();
  assert.equal(store.get().legacyDutyHint, true);
  assert.equal(store.get().data, undefined);
  store.identify({ username: "manager", admin_live: false });
  await Promise.resolve();
  assert.equal(store.get().legacyDutyHint, undefined);
  store.identify();
  assert.equal(store.get().legacyDutyHint, undefined);
});

test("按职责切换时卡片和建议一同重排，缺少匹配时保持企业精选顺序", () => {
  const apps = [
    "通用助手",
    "入职顾问",
    "请假申请",
    "知识问答",
    "报销审核",
    "采购比价",
    "销售续约",
    "质量检测",
    "库存查询",
    "财务审批",
  ].map((title, i) => ({
    name: "app-" + i,
    title,
    description: "",
    starters: ["请使用" + title],
    version: 1,
    launch: "new" as const,
    featured: i === 0 || i === 9,
    missing: i === 9 ? ["missing"] : [],
  }));
  const original = structuredClone(apps);
  assert.deepEqual(previewDuties, ["财务", "采购加工", "销售渠道", "品控合规", "仓储物流"]);
  for (const [index, name] of previewDuties.entries()) {
    const result = catalogPreview(apps, name);
    assert.ok(result.matched);
    assert.equal(result.cards[0].title, apps[4 + index].title);
    assert.equal(result.cards[0].reason, "职责匹配");
    assert.equal(result.suggestions[0].name, result.cards[0].name);
    assert.ok(!result.suggestions.some((x) => x.name === "app-9"));
    assert.ok(result.cards.every((x) => apps.some((a) => a.name === x.name)));
    assert.equal(result.cards.find((x) => x.name === "app-9")?.action, "details");
  }
  assert.deepEqual(apps, original);
  assert.deepEqual(catalogPreview(apps, "未知部门"), catalogPreview(apps));
  assert.deepEqual(catalogPreview(apps.slice(0, 4), "仓储物流"), catalogPreview(apps.slice(0, 4)));
  assert.equal(catalogPreview([], "财务").matched, false);
});

test("部门匹配优先看核心业务，不把示例提到的预算、代码仓库或风险当作部门职责", () => {
  const apps = ["旅行规划", "编程专家", "合同审查专家", "销售教练", "财务会计专家", "电商运营"].map((title, i) => ({
    name: "app-" + i,
    title,
    description: [
      "按预算安排行程",
      "提取代码仓库的提交",
      "核对采购合同的风险",
      "整理商机和客户谈判",
      "复核月结",
      "管理库存和配送",
    ][i],
    expertise: [["旅行预算"], ["代码审查", "仓库"], ["客户"], [], [], []][i],
    starters: ["向客户说明库存和财务情况"],
    version: 1,
    launch: "new" as const,
    featured: i < 3,
  }));
  for (const [i, name] of previewDuties.entries()) {
    const target = [4, 2, 3, 2, 5][i];
    const view = catalogPreview(apps, name);
    assert.equal(view.cards[0].name, apps[target].name);
    assert.equal(view.suggestions[0].name, apps[target].name);
    assert.equal(catalogPreview(apps.slice(0, 2), name).matched, false);
  }
});

test("同名应用只推荐一次，优先使用与当前部门有关的已有示例", () => {
  const apps = ["合同审查专家", "合同审查专家", "财务会计专家", "比价助手"].map((title, i) => ({
    name: "choice-" + i,
    title,
    description: ["起草保密协议", "核对采购合同", "月末对账", "核算团购券优惠"][i],
    starters: ["查看模板", "帮我审核采购合同"],
    version: 1,
    launch: "new" as const,
  }));
  const selection = catalogPreview(apps, "采购加工");
  assert.equal(selection.cards.filter((c) => c.title === "合同审查专家").length, 1);
  assert.equal(selection.cards[0].name, "choice-1");
  assert.equal(selection.suggestions[0].text, "帮我审核采购合同");
  assert.equal(catalogPreview(apps, "财务").cards.find((c) => c.name === "choice-3")?.reason, "企业应用");
  assert.equal(catalogPreview(apps).cards.length, 4);
});

test("老版服务端也可以找到前四张卡以外的已启用应用，找不到时不猜测", () => {
  const apps = ["合同复核", "财务收款", "采购管理", "售后服务", "出差报销助手", "报销制度"].map((title, i) => ({
    name: "app-" + i,
    title,
    description: "",
    version: 1,
    launch: "new" as const,
    starters: [],
  }));
  assert.deepEqual(
    findDeliveredApps(apps, "这个月的出差报销怎么处理").map((c) => c.name),
    ["app-4", "app-5"],
  );
  assert.deepEqual(findDeliveredApps(apps, "锂电池回收"), []);
  assert.deepEqual(findDeliveredApps(apps, ""), []);
});

test("飞书部门树对同名部门显示上级路径，兼容孤儿节点和环", () => {
  const list = departmentOptions([
    { id: "a", name: "华北" },
    { id: "b", name: "财务", parent: "a" },
    { id: "c", name: "财务", parent: "c" },
    { id: "d", name: "仓库", parent: "missing" },
  ]);
  assert.deepEqual(Object.fromEntries(list.map((d) => [d.id, d.title])), { a: "华北", b: "华北 / 财务", c: "财务", d: "仓库" });
});
