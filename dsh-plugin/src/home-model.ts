import { currentSessionOf } from "./host-session.js";
import type { CatalogApp } from "./skills.js";
import type { HomeRequest } from "./home-remote.js";

type HomeIdentity = {
  username?: string;
  department?: string;
  token_prefix?: string;
  admin_live?: boolean;
  home_admin?: boolean;
  home_manager?: boolean;
  home_base?: string;
};

export interface HomeCard {
  kind: "app" | "expert" | "skill" | "prompt";
  name: string;
  title: string;
  description: string;
  reason?: string;
  icon?: string;
  action: "open" | "enable" | "authorize" | "request" | "details";
  target_kind?: string;
  target_id?: number;
  target_name?: string;
}
export interface HomeSuggestion {
  text: string;
  name: string;
}
export interface HomeDepartment {
  id: string;
  name: string;
  parent?: string;
}
export interface HomeData {
  protocol: 1;
  username: string;
  org: string;
  mode: "builtin" | "feishu";
  manage: boolean;
  needs_admin?: boolean;
  duty_fallback?: boolean;
  department: string;
  departments?: HomeDepartment[];
  member_departments?: HomeDepartment[];
  can_sync_feishu?: boolean;
  addable?: string[];
  diagnosis: { version: number; confirmed: number; stage?: string; pain?: string; top?: string };
  answers?: number[];
  cards: HomeCard[];
  suggestions: HomeSuggestion[];
  relay?: string;
  crm?: { name: string; title: string; unread: number };
  gaps?: number;
  knowledge_id?: number;
}
export interface HomeDestination {
  id: number;
  title: string;
}
export interface RouteResult {
  decision: "direct" | "clarify" | "uncovered" | "general";
  choices?: HomeCard[];
  bases?: HomeDestination[];
  crm?: HomeDestination;
}
export interface Referral {
  id: number;
  question: string;
  created_at: string;
}
export interface HomeResponse<T> {
  legacy?: boolean;
  memberSource?: boolean;
  status?: number;
  problem?: string;
  payload?: T;
  base?: string;
}
export interface HomeState {
  key: string;
  base: string;
  data?: HomeData;
  legacy?: boolean;
  legacyDutyHint?: boolean;
  accountDepartment?: string;
  canReadMembers?: boolean;
  loading?: boolean;
  error?: string;
}
export type CallHome = <T>(req: HomeRequest) => Promise<HomeResponse<T>>;

export function homeKey(me?: HomeIdentity) {
  return me?.username
    ? JSON.stringify([me.username, me.token_prefix, !!me.admin_live, me.home_base, me.home_admin, me.home_manager, me.department])
    : "";
}

// One cache shared by logo, sidebar and composer. Drop previous results on
// account changes. Never store company data in browser storage.
export function createHomeStore(call: CallHome, readLegacyBase?: () => Promise<unknown>) {
  let state: HomeState = { key: "", base: "" };
  let generation = 0;
  let dept = "";
  let currentUser = "";
  let legacyDutyHint: boolean | undefined;
  let accountDepartment = "";
  let live = false;
  let localOnly = false;
  const listeners = new Set<() => void>();
  const set = (next: HomeState) => {
    state = next;
    for (const fn of listeners) fn();
  };
  const load = async (selected?: string) => {
    if (!state.key || localOnly || (state.loading && selected === undefined)) return;
    const id = ++generation;
    if (selected !== undefined) dept = selected;
    const key = state.key;
    set({ ...state, loading: true, error: undefined });
    try {
      let result = await call<HomeData>({ action: "load", department: dept });
      if (id !== generation) return;
      if (dept && (result.status === 400 || result.status === 403)) {
        dept = "";
        result = await call<HomeData>({ action: "load" });
      }
      if (id !== generation) return;
      const base = result.base ?? "";
      if (result.legacy) {
        set({ key, base, legacy: true, legacyDutyHint, accountDepartment, canReadMembers: live && result.memberSource === true });
        return;
      }
      const data = result.payload;
      if (
        !data ||
        data.protocol !== 1 ||
        data.username !== currentUser ||
        !data.diagnosis ||
        !Array.isArray(data.cards) ||
        !Array.isArray(data.suggestions)
      ) {
        set({ key, base: "", error: result.problem || "企业账号已变更，请刷新页面" });
        return;
      }
      set({ key, base, data });
    } catch {
      if (id === generation) set({ key, base: "", error: "暂时无法获取首页数据" });
    }
  };
  return {
    get: () => state,
    reload: load,
    subscribe(fn: () => void) {
      listeners.add(fn);
      return () => {
        listeners.delete(fn);
      };
    },
    identify(me?: HomeIdentity, oldBridge = false) {
      const key = homeKey(me);
      if (key === state.key && oldBridge === localOnly) return;
      generation++;
      dept = "";
      currentUser = me?.username ?? "";
      accountDepartment = me?.department?.trim() ?? "";
      live = me?.admin_live === true;
      legacyDutyHint = me?.home_manager === true ? true : (me?.home_admin ?? (me?.admin_live === true ? true : undefined));
      localOnly = oldBridge;
      const base = me?.home_base ?? "";
      set(key && oldBridge ? { key, base, legacy: true, legacyDutyHint, accountDepartment } : { key, base });
      if (key && oldBridge && !base && readLegacyBase) {
        // The 1.0.4 bridge only reports the configured address in serverSettings.
        // Resolve it once per identity, including when no new chat is open.
        const id = generation;
        void readLegacyBase()
          .then((value) => {
            if (id === generation && state.key === key && typeof value === "string") set({ ...state, base: value });
          })
          .catch(() => {
            /* An unavailable address must not break the app list. */
          });
      }
      if (key) void load();
    },
    dispose() {
      generation++;
      listeners.clear();
      state = { key: "", base: "" };
    },
  };
}
export type HomeStore = ReturnType<typeof createHomeStore>;

// The old server remains usable during an upgrade. Use only apps delivered
// to this identity. Never invent a diagnosis, permission or unread count.
export function previewCard(a: CatalogApp): HomeCard {
  return {
    name: a.name,
    title: a.title,
    description: a.description,
    icon: a.icon,
    kind: a.form === "expert" ? "expert" : "app",
    reason: a.featured ? "企业精选" : a.form === "expert" ? "企业专家" : "企业应用",
    action: a.missing?.length ? "details" : "open",
    target_id: a.asset_id,
  };
}

// Old bridges have no account-level role field. The system handbooks are
// only a hint for displaying a local filter, never an authorization check.
export function hasDutyPreviewHint(skills: unknown): boolean {
  if (!Array.isArray(skills)) return false;
  const has = (name: string) => skills.some((s) => s?.name === name && !s.path && s.modelInvocable === true);
  return has("dsh-ee-guide") && (has("dsh-ee-access-config") || has("dsh-ee-admin"));
}

// Same built-in duties as dsh_home.go. They are local ranking presets only,
// never imported as an organization chart or submitted as profile changes.
const dutyPatterns = new Map<string, RegExp>([
  [
    "财务",
    /财务|会计|成本核算|审计|现金流|应收账|应付账|报销|税务|票据|发票|资金|对账|开票|账期|expense|invoice|finance|agri-cash|ar-check/i,
  ],
  ["采购加工", /采购|供应商|询价|招标|生产管理|加工|原粮|稻谷|出米率|购销|原料|procurement|grain-buy|rice-margin/i],
  ["销售渠道", /销售|营销|客户|商机|拜访|渠道运营|回款|续约|跟单|售前|crm|buyer|renewal|sales/i],
  ["品控合规", /质量管理|质量检测|认证审核|风控|合规|法务|合同|品控|质检|保密协议|contract|compliance|quality/i],
  ["仓储物流", /仓储|仓库管理|库存|物流|入库|出库|运输|配送|补货|发货|inventory|warehouse|logistics|\bwms\b/i],
]);
export const previewDuties = [...dutyPatterns.keys()];

// Open fixed destinations under the configured service. The admin UI uses
// its own browser session. Never exchange or forward the device credential.
function enterpriseBase(raw: unknown) {
  if (typeof raw !== "string" || !/^https?:\/\/[^/]/i.test(raw) || /[?#\\\s]/.test(raw)) return;
  try {
    const url = new URL(raw);
    if (url.username || url.password || !url.hostname) return;
    return url.href.replace(/\/+$/, "");
  } catch {
    return;
  }
}

export function departmentLinks(raw: unknown) {
  const base = enterpriseBase(raw);
  if (!base) return [];
  return [
    { name: "用户与部门", url: base + "/admin/users" },
    { name: "部门统计", url: base + "/admin/stats" },
    { name: "飞书组织同步", url: base + "/admin/auth#auth-oidc" },
    { name: "设备管理模式", url: base + "/tokens" },
  ];
}

// The portal is also useful on servers without /api/dsh/home. A missing
// maintainer-only count must never be turned into a fabricated "0".
export function sidebarDestinations(state: HomeState) {
  if (!state.key) return;
  const base = enterpriseBase(state.base);
  if (!base) return;
  const { gaps, knowledge_id: id } = state.data ?? {};
  const count = typeof gaps === "number" && Number.isSafeInteger(gaps) && gaps >= 0 ? gaps : undefined;
  const single = count !== undefined && typeof id === "number" && Number.isSafeInteger(id) && id > 0;
  return { admin: base + "/admin", knowledge: base + "/knowledge" + (single ? "/" + id : ""), count };
}

// Department names come from the directory and must never be compiled as regular expressions.
function dutyPattern(duty: string) {
  if (dutyPatterns.has(duty)) return dutyPatterns.get(duty);
  if (/财务|会计|审计/.test(duty)) return dutyPatterns.get("财务");
  if (/销售|市场部|营销|渠道/.test(duty)) return dutyPatterns.get("销售渠道");
  if (/采购|加工|供应链/.test(duty)) return dutyPatterns.get("采购加工");
  if (/合规|法务|品控|质检/.test(duty)) return dutyPatterns.get("品控合规");
  if (/仓储|物流/.test(duty)) return dutyPatterns.get("仓储物流");
  if (/人力|人事|行政/.test(duty)) return /人力|人事|行政|招聘|面试|入职|考勤|薪酬|onboarding|recruit/i;
  if (/信息技术|信息部|\bIT\b/i.test(duty)) return /服务台|电脑|运维|账号|信息安全|网络|it-service|helpdesk/i;
  if (/研发|开发|技术部/.test(duty)) return /代码|工程师|开发|软件|编程|架构|python|engineering|develop/i;
}

export function catalogPreview(apps: CatalogApp[], duty = "") {
  const pattern = dutyPattern(duty);
  const weight = (a: CatalogApp) => {
    if (!pattern || a.missing?.length) return 0;
    // A sample prompt, a passing mention or a broad expertise tag such as
    // “预算” should not outrank an app whose main job matches the duty.
    const label = a.title + " " + a.name;
    if (pattern.test(label)) return 4;
    if (pattern === dutyPatterns.get("采购加工") && /合同|contract/i.test(label)) return pattern.test(a.description) ? 3 : 2;
    if (pattern === dutyPatterns.get("销售渠道") && /电商/.test(label)) return 3;
    if (pattern.test(a.description)) return 2;
    return a.expertise?.some((term) => term.length <= 12 && pattern.test(term)) ? 1 : 0;
  };
  const sorted = apps
    .map((app) => ({ app, score: weight(app) }))
    .sort(
      (a, b) =>
        b.score - a.score ||
        Number(!!b.app.featured) - Number(!!a.app.featured) ||
        Number(a.app.name === "workbench") - Number(b.app.name === "workbench"),
    );
  // Prefer different titles in the department view when several providers
  // deliver the same expert. Every entry is still available in 查看全部.
  const ranked: typeof sorted = [];
  const seen = new Set<string>();
  for (const item of sorted) {
    const label = item.app.title.trim() || item.app.name;
    if (sorted[0]?.score && seen.has(label)) continue;
    ranked.push(item);
    seen.add(label);
    if (ranked.length === 4) break;
  }
  const cards = ranked.map(({ app, score }) => (score ? { ...previewCard(app), reason: "职责匹配" } : previewCard(app)));
  const suggestions = ranked
    .map(({ app }) => app)
    .filter((a) => !a.missing?.length)
    .slice(0, 3)
    .map((a) => {
      const starters = a.starters?.filter((item) => item.trim() && !/^[/@]/.test(item.trim()) && item.length <= 100) ?? [];
      return { name: a.name, text: starters.find((item) => pattern?.test(item)) || starters[0] || "使用" + a.title };
    });
  return { cards, suggestions, matched: ranked.some(({ score }) => score > 0) };
}

// A rolling upgrade may leave either half of the bridge, or the company
// server, on the old version. Offer a local title search with explicit
// confirmation only. No KB search, referral or implicit launch in this mode.
export function findDeliveredApps(apps: CatalogApp[], text: string): HomeCard[] {
  const normalize = (s: string) => s.toLowerCase().replace(/[^\p{L}\p{N}]/gu, "");
  const question = normalize(text);
  if (question.length < 2) return [];
  const rank = (a: CatalogApp) => {
    const title = normalize(a.title);
    if (question === title || question === normalize(a.name)) return 100;
    if (title.length > 1 && question.includes(title)) return 95;
    const terms = [title, ...(a.expertise ?? []).map(normalize)];
    let best = 0;
    for (const term of terms) {
      if (term.includes(question)) best = Math.max(best, 50 + question.length);
      for (let n = Math.min(6, term.length); n > best && n >= 2; n--) {
        for (let i = 0; i <= term.length - n; i++) {
          const part = term.slice(i, i + n);
          if (
            !["企业", "助手", "专家", "管理", "应用", "使用", "工具", "帮我", "查询"].includes(part) &&
            question.includes(part)
          ) {
            best = n;
            break;
          }
        }
      }
    }
    return best;
  };
  return apps
    .map((app) => ({ app, score: rank(app) }))
    .filter(({ score }) => score > 0)
    .sort((a, b) => b.score - a.score)
    .slice(0, 2)
    .map(({ app }) => previewCard(app));
}

export function departmentOptions(depts: HomeDepartment[]) {
  const map = new Map(depts.map((d) => [d.id, d]));
  return depts
    .map((dept) => {
      let item = dept;
      const seen = new Set([dept.id]);
      const path = [dept.name];
      while (item.parent && !seen.has(item.parent)) {
        const parent = map.get(item.parent);
        if (!parent) break;
        seen.add(parent.id);
        path.unshift(parent.name);
        item = parent;
      }
      return { id: dept.id, title: path.join(" / ") };
    })
    .sort((a, b) => a.title.localeCompare(b.title, "zh-CN"));
}

export function readHomeDraft(ctx: any) {
  const current = () => currentSessionOf(ctx.sessions?.list?.getSnapshot?.());
  const id = current();
  if (!id) return;
  const scope = ctx.sessions?.scope?.(id);
  if (!scope) return;
  const input = ctx.conversation?.input?.for?.(scope);
  const state = input?.state?.getSnapshot?.();
  if (!state || typeof state.draft !== "string" || !Number.isInteger(state.draftRev)) return;
  const { draft, draftRev } = state;
  const plain = (s: any) =>
    s?.phase === "plain" &&
    Array.isArray(s.attachmentIds) &&
    !s.attachmentIds.length &&
    Array.isArray(s.occurrences) &&
    !s.occurrences.length &&
    !s.quotes?.length;
  const valid = () => {
    const next = input.state.getSnapshot();
    return current() === id && plain(next) && next.draftRev === draftRev && next.draft === draft;
  };
  const text = draft.trim();
  const supported = plain(state) && !/^[/@]/.test(text) && Array.from(text).length <= 600;
  return {
    id,
    text,
    supported,
    valid,
    clear() {
      // Compare-and-clear only the draft the employee actually sent.
      if (text && supported && valid()) {
        input.actions?.setDraft?.("");
        input.actions?.persistDraft?.();
      }
    },
  };
}
export type HomeDraft = NonNullable<ReturnType<typeof readHomeDraft>>;
