import assert from "node:assert/strict";
import { test } from "node:test";
import { sidebarIdentity } from "../src/sidebar-account.js";
import { sidebarApps, sidebarPicks, type AppsViewActions } from "../src/apps-view.js";
import { readSidebarMode, setSidebarMode, subscribeSidebarMode } from "../src/sidebar-pref.js";
import { setLang } from "../src/i18n/index.js";
import type { CatalogApp } from "../src/skills.js";

setLang("zh-CN");
const me = { username: "staff-7", display_name: " 韩啸 ", department: "品控", token_prefix: "not-for-display" };

test("账号卡使用企业姓名和有效角色，不展示接入令牌，不从账号名推断管理员", () => {
  const staff = sidebarIdentity({ ...me, username: "admin", admin_live: true, home_manager: false }, false, true)!;
  assert.equal(staff.name, "韩啸");
  assert.equal(staff.initial, "韩");
  assert.equal(staff.detail, "普通员工 · dsh-ee 在线");
  assert.match(staff.description, /品控/);
  assert.doesNotMatch(JSON.stringify(staff), /not-for-display/);
  assert.equal(sidebarIdentity({ ...me, home_manager: true }, false, true)?.detail, "管理者 · dsh-ee 在线");
  assert.equal(sidebarIdentity({ ...me, home_manager: false, home_admin: true }, false, true)?.detail, "管理者 · 员工模式 · dsh-ee 在线");
});

test("旧版只有账号和设备模式，未登录时没有可展示的企业身份", () => {
  assert.equal(sidebarIdentity(undefined, true, true), undefined);
  assert.equal(sidebarIdentity({ ...me, username: " " }, false, true), undefined);
  const old = sidebarIdentity({ ...me, display_name: " " }, false, true)!;
  assert.equal(old.name, "staff-7");
  assert.equal(old.initial, "S");
  assert.match(old.detail, /员工模式/);
  assert.match(sidebarIdentity({ ...me, display_name: undefined, admin_live: true }, false, true)!.detail, /管理模式/);
  assert.equal(sidebarIdentity({ ...me, display_name: "𠮷田" }, false, true)?.initial, "𠮷");
});

test("保留上一次姓名时也要区分离线、企业服务故障和在线", () => {
  assert.equal(sidebarIdentity(me, true, true)?.status, "unavailable");
  assert.equal(sidebarIdentity(me, true, false)?.status, "offline");
  assert.equal(sidebarIdentity(me, false, false)?.status, "offline");
  assert.equal(sidebarIdentity(me, false, true)?.status, "online");
});

const makeApp = (name: string): CatalogApp => ({
  name,
  title: name,
  description: "说明",
  version: 1,
  starters: [],
  launch: "new",
});
const apps = ["invoice", "company-crm", "expense", "kb-qa", "crm", "diagnosis"].map(makeApp);

test("仅从下发目录选三项，优先诊断、待核 CRM、知识问答，不会更改完整目录", () => {
  const old = apps.slice();
  assert.deepEqual(
    sidebarPicks(apps, "crm").map((a) => a.name),
    ["diagnosis", "crm", "kb-qa"],
  );
  assert.deepEqual(apps, old);
  assert.deepEqual(
    sidebarPicks(apps.slice(0, 2)).map((a) => a.name),
    ["company-crm", "invoice"],
  );
  assert.deepEqual(sidebarPicks([apps[0]], "restricted-crm"), [apps[0]]);
  assert.deepEqual(sidebarPicks([], "crm"), []);
});

const element = (type: string, props: any, ...children: any[]) => ({ type, props, children });
function collect(tree: any, prop: string, value: string): any[] {
  if (!tree || typeof tree !== "object") return [];
  const children = Array.isArray(tree) ? tree : (tree.children ?? []);
  return [...(tree.props?.[prop] === value ? [tree] : []), ...children.flatMap((v: unknown) => collect(v, prop, value))];
}
const actions: AppsViewActions = { login() {}, open() {}, fill() {}, web() {}, newSession() {}, unbind() {}, search() {} };

test("企业应用标题可折叠，查看更多打开完整目录，快捷方式保留原启动行为", () => {
  const calls: string[] = [];
  const view = sidebarApps(
    element,
    { loggedIn: true, apps },
    {
      ...actions,
      toggleGallery: () => calls.push("all"),
      toggleCollapsed: () => calls.push("collapse"),
      open: (a) => calls.push(a.name),
    },
    { name: "crm", button: element("button", { className: "crm-activity" }) },
  );
  assert.equal(collect(view, "className", "ee-app-row").length, 3);
  assert.equal(collect(view, "className", "crm-activity").length, 1);
  collect(view, "className", "ee-app-open")[1].props.onClick();
  collect(view, "className", "ee-gallery-open")[0].props.onClick();
  collect(view, "title", "收起企业应用")[0].props.onClick();
  assert.deepEqual(calls, ["crm", "all", "collapse"]);
  const folded = sidebarApps(element, { loggedIn: true, collapsed: true, apps }, actions);
  assert.equal(collect(folded, "className", "ee-app-row").length, 0);
  assert.equal(collect(folded, "className", "ee-gallery-open").length, 1);
  const gallery = sidebarApps(element, { loggedIn: true, collapsed: true, apps, galleryOpen: true }, actions);
  assert.equal(collect(gallery, "className", "dshee-gcard").length, apps.length);
});

test("紧凑侧栏首次展开，收起或隐藏时通知所有订阅者，取消订阅后不再触发", () => {
  assert.equal(readSidebarMode(), "shown");
  const modes: string[] = [];
  const off = subscribeSidebarMode(() => modes.push(readSidebarMode()));
  setSidebarMode("collapsed");
  setSidebarMode("hidden");
  off();
  setSidebarMode("shown");
  assert.deepEqual(modes, ["collapsed", "hidden"]);
});
