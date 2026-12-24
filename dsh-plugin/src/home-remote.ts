// Only these UI operations can be called over the client bridge. Never accept
// arbitrary HTTP verbs or paths from a 3rd-party UI component.
interface HomeHttp {
  fetch(path: string, init?: RequestInit, timeoutMs?: number): Promise<Response>;
}

export interface HomeRequest {
  action: "load" | "ask" | "profile" | "sync" | "escalate" | "inbox" | "read" | "members";
  department?: string;
  data?: Record<string, unknown>;
}
const paths = {
  load: "/api/dsh/home",
  ask: "/api/dsh/route/ask",
  profile: "/api/dsh/home/profile",
  sync: "/api/dsh/home/feishu-sync",
  escalate: "/api/dsh/route/escalate",
  inbox: "/api/dsh/home/inbox",
  read: "/api/dsh/home/inbox/read",
} as const;

export async function homeRequest(http: HomeHttp, base: string, req: HomeRequest, members?: () => Promise<string[]>) {
  if (req?.action === "members") {
    if (!members) throw new Error("当前插件不支持读取部门统计");
    // Old installations expose statistics through the authorized MCP bridge,
    // not a web-admin session. Recheck the current device before releasing names.
    const identity = async () => {
      const r = await http.fetch("/api/dsh/whoami", {}, 10_000);
      if (!r.ok) return;
      const me = (await r.json()) as { admin_live?: boolean; username?: string; token_prefix?: string };
      if (me?.admin_live === true && me.username && me.token_prefix) return JSON.stringify([me.username, me.token_prefix]);
    };
    const actor = await identity();
    if (!actor) return { status: 403, problem: "请先开启设备管理模式" };
    const names = await members();
    if ((await identity()) !== actor) return { status: 403, problem: "设备身份已变化，请刷新" };
    return { payload: { names } };
  }
  if (!req || !Object.hasOwn(paths, req.action)) throw new Error("未知的首页请求");
  let path: string = paths[req.action];
  const get = req.action === "load" || req.action === "inbox";
  if (req.action === "load" && req.department) path += "?department=" + encodeURIComponent(req.department);
  const init: RequestInit = get
    ? {}
    : {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(req.data ?? {}),
      };
  const response = await http.fetch(path, init, req.action === "sync" ? 120_000 : 12_000);
  const html = response.headers.get("content-type")?.includes("text/html");
  if (req.action === "load" && (response.status === 404 || (response.ok && html))) {
    // A server predating the homepage API can still list its own apps.
    return { legacy: true, base, memberSource: !!members };
  }
  const value = await response.json().catch(() => undefined);
  if (!response.ok || !value || typeof value !== "object") {
    return { status: response.status, problem: typeof value?.error === "string" ? value.error : "首页服务暂时不可用，请稍后重试" };
  }
  return { payload: value, base };
}
