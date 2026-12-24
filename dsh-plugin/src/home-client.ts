import { createElement as h, useState, useEffect, useRef } from "react";
import type { CatalogApp } from "./skills.js";
import type { HomeRequest } from "./home-remote.js";
import { DepartmentPanel, DutyPreview, HomeLinks, portalRow, renderCards, btn } from "./home-panels.js";
import type { SidebarCRM } from "./apps-view.js";
import { homeCSS } from "./home-style.js";
import {
  createHomeStore,
  homeKey,
  catalogPreview,
  hasDutyPreviewHint,
  findDeliveredApps,
  previewCard,
  readHomeDraft,
  type HomeCard,
  type HomeState,
  type HomeDraft,
  type CallHome,
  type RouteResult,
  type Referral,
} from "./home-model.js";
import { SendUnknownError, sendUnknownNotice } from "./app-launcher.js";

interface HomeDeps {
  useOverview: () => any;
  remote: any;
  unwrapRemote: (result: any) => any;
  useApps: () => { apps: CatalogApp[] };
  reload: () => Promise<unknown>;
  launch: (card: HomeCard, question?: string) => Promise<void>;
  more: () => void;
  openWeb: (url: string) => Promise<void>;
}

interface Pending {
  question: string;
  result: RouteResult;
  draft?: HomeDraft;
  requestID: string;
}

const NO_ACCOUNT: HomeState = { key: "", base: "" };
export function createHomeUI(ctx: any, deps: HomeDeps) {
  const { remote, unwrapRemote } = deps;
  const call: CallHome = async (req) => {
    if (typeof remote.home !== "function") return { legacy: true };
    return unwrapRemote(await remote.home(req));
  };
  const store = createHomeStore(call, async () => unwrapRemote(await remote.serverSettings())?.base);
  // Only used during a rolling upgrade. Older plugin bridges cannot read
  // /home or report account permissions. Never derive manage from the catalog.
  let catalog: any;
  const catalogListeners = new Set<() => void>();
  ctx.inject?.(["remote.skills"], (host: any) =>
    host.effect(() => {
      catalog = host.remote.skills;
      for (const update of catalogListeners) update();
      return () => {
        catalog = undefined;
        for (const update of catalogListeners) update();
      };
    }),
  );

  function useDutyPreview(state: HomeState, sessionId: string) {
    const [hint, setHint] = useState(false);
    useEffect(() => {
      if (!state.legacy || state.legacyDutyHint !== undefined) {
        setHint(false);
        return;
      }
      let controller: AbortController | undefined;
      const check = () => {
        controller?.abort();
        if (!catalog || !sessionId) {
          setHint(false);
          return;
        }
        controller = new AbortController();
        const { signal } = controller;
        const read = async () => {
          try {
            const result = await catalog.list({ sessionId }, signal);
            if (!signal.aborted) setHint(result?.ok === true && hasDutyPreviewHint(result.value?.skills));
          } catch {
            if (!signal.aborted) setHint(false);
          }
        };
        void read();
      };
      catalogListeners.add(check);
      check();
      const timer = setInterval(() => {
        if (!document.hidden) check();
      }, 60_000);
      return () => {
        clearInterval(timer);
        catalogListeners.delete(check);
        controller?.abort();
      };
    }, [sessionId, state.key, state.legacy, state.legacyDutyHint]);
    return state.legacy && (state.legacyDutyHint ?? hint);
  }
  const request = async <T>(req: HomeRequest): Promise<T> => {
    const actor = store.get().key;
    if (!actor) throw new Error("请先登录企业账号");
    const result = await call<T>(req);
    if (store.get().key !== actor) throw new Error("账号已切换，请重新操作");
    if (!result.payload) {
      if ([401, 403, 409].includes(result.status ?? 0)) void store.reload("");
      throw new Error(result.problem || "企业服务暂不可用，问题仍保留在输入框中");
    }
    return result.payload;
  };

  // Avoid measuring or painting the old floating strip when this host has a
  // usable dock. Old hosts that know only hero.options retain their old UI.
  const docks = new Set<object>();
  const observers = new Set<() => void>();
  function notify() {
    for (const fn of observers) fn();
  }
  function useDocked() {
    const [value, set] = useState(docks.size > 0);
    useEffect(() => {
      const update = () => set(docks.size > 0);
      observers.add(update);
      update();
      return () => {
        observers.delete(update);
      };
    }, []);
    return value;
  }
  ctx.effect(() => {
    if (typeof window === "undefined" || typeof document === "undefined") return () => store.dispose();
    const refresh = () => {
      const state = store.get();
      if (document.hidden || !state.key || (!docks.size && !state.error && !state.data?.crm && state.data?.gaps === undefined))
        return;
      void store.reload();
    };
    const timer = setInterval(refresh, 60_000);
    window.addEventListener("focus", refresh);
    const style = document.createElement("style");
    style.setAttribute("data-ee-home-styles", "");
    style.textContent = homeCSS;
    document.head.append(style);
    return () => {
      clearInterval(timer);
      window.removeEventListener("focus", refresh);
      style.remove();
      observers.clear();
      docks.clear();
      store.dispose();
    };
  });

  function useHome(): HomeState {
    const overview = deps.useOverview();
    const me = overview.failed || !overview.data?.me ? undefined : { ...overview.data.me, home_base: overview.data.home_base };
    const oldBridge = !!me && overview.data?.home_protocol !== 1;
    const key = homeKey(me);
    const [local, set] = useState(store.get());
    useEffect(() => {
      const update = () => set(store.get());
      const off = store.subscribe(update);
      store.identify(me, oldBridge);
      update();
      return off;
    }, [key, oldBridge]);
    if (!key || key !== local.key) return NO_ACCOUNT;
    return !local.base && me?.home_base ? { ...local, base: me.home_base } : local;
  }

  const CompactPortal = () => portalRow(useHome(), true);

  const Sidebar = ({
    render,
    apps,
    collapsed,
  }: {
    render: (crm?: SidebarCRM) => any;
    apps: CatalogApp[];
    collapsed: boolean;
  }) => {
    const state = useHome();
    const inbox = async (id?: number) => {
      const result = await request<{ items: Referral[] }>(id ? { action: "read", data: { id } } : { action: "inbox" });
      if (id) void store.reload();
      return result.items;
    };
    return h(HomeLinks, {
      key: state.key + "/" + (state.data?.crm?.name || "") + "/" + collapsed,
      state,
      inbox,
      render,
      apps,
      collapsed,
    });
  };

  // Observe only this slot's host-owned phase. No DOM event interception,
  // no mutation of the native editor, and no listeners on the send key.
  const Dock = () => {
    const mount = useRef<HTMLElement | null>(null);
    const [hero, setHero] = useState("");
    useEffect(() => {
      const owner = mount.current?.closest<HTMLElement>("[data-content-phase]");
      if (!owner) return;
      const update = () => {
        const id = owner.dataset.conversationSession;
        const standalone = !!owner.closest('[data-phase="hero"]');
        setHero(id && standalone && owner.dataset.contentPhase === "hero" ? id : "");
      };
      const observer = new MutationObserver(update);
      observer.observe(owner, { attributes: true, attributeFilter: ["data-content-phase", "data-conversation-session"] });
      update();
      return () => observer.disconnect();
    }, []);
    return h("div", { ref: mount, style: { display: "contents" } }, hero ? h(Connected, { key: hero, sessionId: hero }) : null);
  };
  const Connected = ({ sessionId }: { sessionId: string }) => {
    const state = useHome();
    // The previous conversation may have stayed open longer than the poll
    // interval. Recheck the current scopes when returning to a blank session.
    useEffect(() => {
      void store.reload();
    }, [state.key]);
    if (!state.key || (!state.data && !state.legacy && !state.error)) return null;
    return h(Home, { key: state.key, state, sessionId });
  };

  function Home({ state, sessionId }: { state: HomeState; sessionId: string }) {
    const info = state.data;
    const { apps } = deps.useApps();
    const preview = useDutyPreview(state, sessionId);
    const [selection, setSelection] = useState("");
    const duty = preview ? selection.replace(/^member\//, "") : "";
    const fallback = state.legacy ? catalogPreview(apps, duty) : undefined;
    const cards = info?.cards ?? fallback?.cards ?? [];
    const suggestions = info?.suggestions ?? fallback?.suggestions ?? [];
    const [pending, setPending] = useState<Pending | undefined>(undefined);
    const [baseID, setBaseID] = useState(0);
    const [toCRM, setToCRM] = useState(false);
    const [busy, setBusy] = useState("");
    const [notice, setNotice] = useState("");
    const flight = useRef(0);
    const running = useRef(false);
    const mounted = useRef(false);
    const active = Boolean(info || preview || fallback?.cards.length);
    const area = useRef<HTMLElement | null>(null);
    useEffect(() => {
      mounted.current = true;
      setBusy("");
      const dock = {};
      if (active) {
        docks.add(dock);
        notify();
      }
      return () => {
        mounted.current = false;
        flight.current++;
        running.current = false;
        if (docks.delete(dock)) notify();
      };
    }, [active]);
    useEffect(() => {
      setPending(undefined);
    }, [info?.department, info?.diagnosis.version, info?.manage, state.legacy, duty]);
    useEffect(() => {
      if (!preview || (!state.canReadMembers && selection.startsWith("member/"))) setSelection("");
    }, [preview, state.canReadMembers, selection]);
    const report = (e: unknown) => {
      setNotice(
        e instanceof SendUnknownError ? sendUnknownNotice() : e instanceof Error ? e.message : "暂时无法办理，请稍后重试",
      );
    };
    const run = async (label: string, task: (valid: () => boolean) => Promise<void>) => {
      if (running.current) return false;
      running.current = true;
      const id = ++flight.current;
      const valid = () =>
        id === flight.current &&
        mounted.current &&
        store.get().key === state.key &&
        area.current?.closest("[data-content-phase]")?.getAttribute("data-content-phase") === "hero";
      setBusy(label);
      setNotice("");
      try {
        await task(valid);
        return valid();
      } catch (error) {
        if (valid()) report(error);
        return false;
      } finally {
        if (id === flight.current) {
          running.current = false;
          setBusy("");
        }
      }
    };
    const cancel = () => {
      flight.current++;
      running.current = false;
      setBusy("");
      setPending(undefined);
      setNotice("");
    };
    const save = (action: "profile" | "sync", data: Record<string, unknown>) =>
      run(action === "sync" ? "正在同步飞书" : "正在更新诊断", async (valid) => {
        await request({ action, data });
        if (!valid()) return;
        await store.reload(typeof data.department === "string" ? data.department : action === "sync" ? "" : undefined);
        if (valid()) setNotice(action === "sync" ? "已同步飞书通讯录" : "已保存，推荐已重新计算");
      });
    const runAction = async (card: HomeCard, question: string, valid: () => boolean, draft?: HomeDraft) => {
      if (!valid()) return;
      if (draft && !draft.valid()) throw new Error("草稿已变更，请重新匹配");
      setBusy(card.action === "open" ? "正在启动" : "正在处理");
      if (card.action === "enable") {
        const result = unwrapRemote(
          await remote.setSubscription({ kind: card.target_kind, name: card.target_name, enabled: true }),
        );
        if (!result?.ok) throw new Error(result?.error || "启用失败");
        await Promise.all([deps.reload(), store.reload()]);
        if (valid()) {
          setNotice("已启用，请重新选择办理入口");
          setPending(undefined);
        }
        return;
      }
      if (card.action !== "open") {
        const link =
          state.base && card.target_id
            ? state.base + "/assets/" + card.target_id
            : apps.find((a) => a.name === card.name)?.detail_url;
        if (!link) throw new Error("请在企业应用中查看权限详情");
        await deps.openWeb(link);
        if (valid()) setNotice("请在企业页面完成操作，返回后重新匹配");
        return;
      }
      setPending(undefined);
      await deps.launch(card, question || undefined);
      draft?.clear();
    };
    const ask = (source: "input" | "card" | "suggestion" | "clarify", target = "", question = "", previous?: Pending) => {
      const draft = previous?.draft ?? readHomeDraft(ctx);
      if ((!draft && (source === "input" || source === "clarify")) || (draft && !draft.supported)) {
        setNotice("企业办理仅支持不含附件和引用的普通文本，最多 600 字。指令、附件或引用请使用原生发送。");
        return;
      }
      if (source === "input") {
        question = draft!.text;
        if (!question) {
          setNotice("先在上方输入要办的事，再点「企业办理」。回车仍为普通对话。");
          return;
        }
      } else if (source !== "clarify" && draft?.text) {
        setNotice("输入框已有草稿。请先办理当前问题，或清空后再选择快捷入口。");
        return;
      }
      if (draft && !draft.valid()) {
        setPending(undefined);
        setNotice("原问题已更改，请重新匹配");
        return;
      }
      void run("正在匹配", async (valid) => {
        setPending(undefined);
        if (state.legacy) {
          if (source === "input") {
            const choices = findDeliveredApps(apps, question);
            if (!choices.length) {
              setNotice("在已启用的应用中没有找到匹配项。可点「查看全部」选择，或按回车进行普通对话。");
              return;
            }
            setPending({ question, draft, result: { decision: "clarify", choices }, requestID: "" });
            return;
          }
          const app = apps.find((a) => a.name === target);
          if (!app) throw new Error("应用已不在当前目录中，请重新选择");
          await runAction(previewCard(app), question, valid, draft);
          return;
        }
        const result = await request<RouteResult>({ action: "ask", data: { source, target, question } });
        if (!valid()) return;
        if (
          store.get().data?.diagnosis.version !== info?.diagnosis.version ||
          store.get().data?.department !== info?.department
        ) {
          throw new Error("推荐已更新，请重新匹配");
        }
        if (draft && !draft.valid()) throw new Error("草稿已更改，未发送。请重新匹配。");
        if (result.decision === "general") {
          setNotice("这句更适合普通对话，按回车或点输入框的发送按钮即可。");
          return;
        }
        const first = result.choices?.[0];
        if (result.decision === "direct" && first && (first.action === "open" || source === "card" || source === "clarify")) {
          await runAction(first, question, valid, draft);
          return;
        }
        setBaseID(0);
        setToCRM(false);
        setPending({
          result,
          draft,
          question,
          requestID: Array.from(crypto.getRandomValues(new Uint8Array(16)), (x) => x.toString(16).padStart(2, "0")).join(""),
        });
      });
    };
    const refer = (p: Pending) =>
      void run("正在提交", async (valid) => {
        if (!p.draft?.valid()) throw new Error("草稿已更改，请重新匹配");
        await request({
          action: "escalate",
          data: {
            request_id: p.requestID,
            question: p.question,
            confirm: true,
            base_id: baseID,
            crm_id: toCRM ? p.result.crm?.id : 0,
          },
        });
        if (!valid()) return;
        setPending(undefined);
        setNotice(toCRM ? "已提交到 CRM 待核线索" + (baseID ? "，并登记知识缺口" : "") : "已登记知识缺口");
        void store.reload();
      });
    const disabled = !!busy;
    const diag = info?.diagnosis;
    const dept =
      info?.member_departments?.find((d) => d.id === info.department)?.name ??
      info?.departments?.find((d) => d.id === info.department)?.name ??
      info?.department ??
      (fallback?.matched ? duty : "");
    const profile = [info?.org, diag?.stage, diag?.pain, diag?.version ? "诊断 v" + diag.version : ""]
      .filter(Boolean)
      .join("　·　");
    const result = pending?.result;
    let decision = null;
    if (pending && result) {
      const low = result.decision === "uncovered";
      const canSubmit = !!result.crm || !!result.bases?.length;
      decision = h(
        "div",
        { className: "ee-panel", "data-ee-result": result.decision },
        h(
          "div",
          { className: "ee-flex ee-between" },
          h(
            "strong",
            null,
            state.legacy
              ? "按已启用应用匹配，请选择后发送"
              : low
                ? "没有找到可靠的办理依据"
                : result.decision === "clarify"
                  ? "你想办理哪一项？"
                  : "此项需要先完成以下操作",
          ),
          btn("取消", cancel, "ee-text", disabled),
        ),
        h("p", null, pending.question),
        low
          ? h(
              "div",
              null,
              h(
                "p",
                { className: "ee-muted" },
                canSubmit
                  ? "只提交上面这段文字。请选择接收方，确认后才会写入。"
                  : "当前没有可提交的知识库或 CRM，请补充问题后再试。",
              ),
              h(
                "div",
                { className: "ee-flex" },
                result.bases?.length
                  ? h(
                      "select",
                      {
                        value: baseID,
                        disabled,
                        "aria-label": "登记知识缺口",
                        onChange: (e: any) => setBaseID(Number(e.target.value)),
                      },
                      h("option", { value: 0 }, "不登记知识缺口"),
                      ...result.bases.map((b) => h("option", { key: b.id, value: b.id }, "提交给「" + b.title + "」维护者")),
                    )
                  : null,
                result.crm
                  ? h(
                      "label",
                      null,
                      h("input", {
                        type: "checkbox",
                        checked: toCRM,
                        disabled,
                        onChange: (e: any) => setToCRM(e.target.checked),
                      }),
                      " 转交「" + result.crm.title + "」负责人核实",
                    )
                  : null,
                canSubmit ? btn("确认提交", () => refer(pending), "ee-go", disabled || (!baseID && !toCRM)) : null,
              ),
            )
          : h(
              "div",
              { className: "ee-flex" },
              ...(result.choices ?? []).map((c) => {
                const action = {
                  open: "",
                  enable: " · 启用",
                  request: " · 申请使用",
                  authorize: " · 去授权",
                  details: " · 查看详情",
                }[c.action];
                return btn(c.title + action, () => ask("clarify", c.name, pending.question, pending), "", disabled, {
                  key: c.name,
                });
              }),
            ),
      );
    }
    if (!active)
      return state.error
        ? h(
            "div",
            { className: "ee-report", style: { order: 1, fontSize: 12, textAlign: "center" } },
            state.error,
            "　",
            btn("重试", () => void store.reload("")),
          )
        : null;
    return h(
      "div",
      { style: { display: "contents" } },
      profile ? h("div", { "data-ee-profile": "" }, profile) : null,
      h(
        "section",
        { ref: area, "data-ee-home": "", "aria-label": "企业办理与推荐" },
        h(
          "div",
          { className: "ee-guess" },
          suggestions.length ? h("span", { className: "ee-muted" }, "猜你想办") : null,
          ...suggestions.map((item) =>
            h(
              "button",
              {
                type: "button",
                key: item.name,
                className: "ee-chip",
                disabled,
                title: item.text,
                onClick: () => ask("suggestion", item.name, item.text),
              },
              h("span", { className: "ee-cut" }, item.text),
            ),
          ),
          btn("企业办理", () => ask("input"), "ee-go", disabled, {
            "aria-label": "企业办理",
            title: state.legacy
              ? "按已启用的应用名称查找，选定后才会发送。按回车仍为普通聊天。"
              : "用上方输入框中的问题匹配企业应用。按回车仍为普通聊天。",
          }),
        ),
        busy || notice
          ? h(
              "div",
              { className: "ee-report", role: "status" },
              busy || notice,
              busy === "正在匹配" ? btn("取消", cancel, "ee-text") : null,
            )
          : null,
        decision,
        info
          ? h(DepartmentPanel, {
              key: info.mode + String(info.manage),
              data: info,
              busy: disabled || state.loading,
              choose: (dept: string) => {
                cancel();
                void store.reload(dept);
              },
              save,
            })
          : preview
            ? h(DutyPreview, {
                selected: selection,
                accountDepartment: state.accountDepartment,
                readBase: async () => {
                  const base = state.base || unwrapRemote(await remote.serverSettings())?.base;
                  return state.key === store.get().key ? base : "";
                },
                readMembers: state.canReadMembers
                  ? async () => (await request<{ names: string[] }>({ action: "members" })).names
                  : undefined,
                busy: disabled,
                choose: (name: string) => {
                  cancel();
                  setSelection(name);
                },
              })
            : null,
        info?.duty_fallback || (duty && !fallback?.matched && cards.length > 0)
          ? h(
              "div",
              { className: "ee-muted ee-preview-info", role: "status" },
              info?.duty_fallback
                ? "当前推荐中没有与「" + dept + "」直接匹配的项目，显示企业推荐。"
                : "暂无与「" + duty + "」直接匹配的已启用应用，显示企业推荐。",
            )
          : null,
        h(
          "div",
          { className: "ee-flex ee-between ee-heading" },
          h(
            "div",
            { className: "ee-flex" },
            h("strong", null, dept && !info?.duty_fallback ? dept + "推荐" : "企业推荐"),
            info?.relay ? h("span", { className: "ee-muted" }, info.relay) : null,
          ),
          h(
            "div",
            { className: "ee-flex" },
            info?.needs_admin
              ? btn("管理模式", () => void deps.openWeb(state.base + "/tokens"), "ee-text", disabled, {
                  title: "在我的令牌中开启管理模式后可管理首页职责与诊断",
                })
              : null,
            btn("查看全部　›", deps.more, "ee-text", disabled),
          ),
        ),
        cards.length
          ? renderCards(cards, disabled, (c) => ask("card", c.name))
          : h("div", { className: "ee-muted" }, "暂无可用推荐，请从「查看全部」选择企业应用。"),
      ),
    );
  }

  ctx.slots.inject("conversation.input.dock", () =>
    ctx.slots.register(
      {
        name: "conversation.input.dock",
        id: "dsh-ee-home",
        order: 100,
      },
      Dock,
    ),
  );
  return { Sidebar, CompactPortal, useDocked, reset: () => store.identify(undefined) };
}
