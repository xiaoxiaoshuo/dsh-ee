import { createElement as h, useEffect, useRef, useState } from "react";
import { t } from "./i18n/index.js";
import {
  accountActions,
  feedbackDestination,
  logoutEnterprise,
  sameAccount,
  sidebarIdentity,
  type LegacyCommands,
  type MenuAction,
} from "./sidebar-account.js";
import type { EnterpriseOverview } from "./overview.js";
import { loginCard, type DeviceLogin } from "./device-login.js";

interface Owner {
  wide: boolean;
  settingsOpen: boolean;
  openSettings: (section?: string) => void;
  settingsShortcut?: { keys: readonly string[]; aria?: string };
}
interface AccountDeps {
  remote: any;
  unwrapRemote: (result: any) => any;
  useOverview: () => { data?: EnterpriseOverview; failed: boolean; loginView?: DeviceLogin; startLogin: () => Promise<void>; refresh: () => Promise<void> };
  clear: (previous: EnterpriseOverview) => void;
}
type Panel =
  | { kind: "info" | "confirm"; account: EnterpriseOverview }
  | { kind: "notice"; title: string; text: string }
  | { kind: "login" };

const paths: Record<MenuAction, string> = {
  settings:
    "M9 3l.8-1h4.4l.8 3 2 .9 2.7-1.1 2.1 3.8-2.2 2.1v2.6l2.2 2.1-2.1 3.8-2.7-1.1-2 .9-.8 3H9.8L9 19l-2-.9-2.7 1.1-2.1-3.8 2.2-2.1v-2.6L2.2 8.6l2.1-3.8L7 5.9 9 5z M15.5 12a3.5 3.5 0 1 1-7 0 3.5 3.5 0 0 1 7 0",
  feedback: "M21 3 3 10l7 3 3 7z M10 13 21 3",
  info: "M16 8a4 4 0 1 1-8 0 4 4 0 0 1 8 0 M4 21a8 7 0 0 1 16 0",
  login: "M13 4h5a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2h-5 M3 12h12m-5-5 5 5-5 5",
  logout: "M11 4H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h5 M9 12h12m-5-5 5 5-5 5",
};
const icon = (action: MenuAction) =>
  h(
    "svg",
    {
      viewBox: "0 0 24 24",
      width: 17,
      height: 17,
      fill: "none",
      stroke: "currentColor",
      strokeWidth: 1.7,
      strokeLinecap: "round",
      strokeLinejoin: "round",
      "aria-hidden": true,
    },
    h("path", { d: paths[action] }),
  );

// The host retains ownership of its settings panel, shortcut and feedback destination.
// The enterprise plugin owns only the bottom account launcher and its popovers.
export function registerAccountMenu(ctx: any, deps: AccountDeps) {
  const { remote, unwrapRemote } = deps;
  // Optional. A missing legacy command service must not block newer installs.
  let commands: LegacyCommands | undefined;
  ctx.inject(["remote.commands"], (host: any) => {
    host.effect(() => {
      commands = host.remote.commands;
      return () => {
        commands = undefined;
      };
    });
  });
  const Launcher = ({ wide, settingsOpen, openSettings, settingsShortcut }: Owner) => {
    const overview = deps.useOverview();
    const account = overview.data;
    const [online, setOnline] = useState(navigator.onLine !== false);
    const [menu, setMenu] = useState<"first" | "last" | null>(null);
    const [panel, setPanel] = useState<Panel | undefined>(undefined);
    const [busy, setBusy] = useState(false);
    const trigger = useRef<HTMLButtonElement | null>(null);
    const popover = useRef<HTMLDivElement | null>(null);
    const dialog = useRef<HTMLDialogElement | null>(null);
    const pending = useRef(false);
    const user = sidebarIdentity(account?.me, overview.failed, online);
    const name = user?.name ?? t("accountMenu.account");
    const verification = overview.loginView;
    const detail = user?.detail ?? (verification?.state === "pending" && verification.expiresAt > Date.now()
      ? t("deviceLogin.code") + " " + verification.code
      : t(overview.failed ? "accountMenu.signedOut" : "statusView.reading"));
    const restore = () => trigger.current?.focus({ preventScroll: true });
    const close = () => {
      if (pending.current) return;
      dialog.current?.close();
      setPanel(undefined);
      restore();
    };
    useEffect(() => {
      const update = () => setOnline(navigator.onLine !== false);
      window.addEventListener("online", update);
      window.addEventListener("offline", update);
      return () => {
        window.removeEventListener("online", update);
        window.removeEventListener("offline", update);
      };
    }, []);
    useEffect(() => {
      if (settingsOpen) setMenu(null);
    }, [settingsOpen]);
    useEffect(() => {
      const anchor = trigger.current;
      const list = popover.current;
      if (!menu || !anchor || !list) return;
      const position = () => {
        const rect = anchor.getBoundingClientRect();
        list.style.width = Math.max(232, Math.min(300, rect.width)) + "px";
        list.style.left = Math.max(8, Math.min(rect.left, window.innerWidth - list.offsetWidth - 8)) + "px";
        list.style.top = Math.max(8, rect.top - list.offsetHeight - 6) + "px";
      };
      if (list.showPopover && !list.matches(":popover-open")) list.showPopover();
      position();
      const items = list.querySelectorAll<HTMLButtonElement>("button");
      items[menu === "last" ? items.length - 1 : 0]?.focus({ preventScroll: true });
      const outside = (event: Event) => {
        if (!list.contains(event.target as Node) && !anchor.contains(event.target as Node)) setMenu(null);
      };
      const observer = new ResizeObserver(position);
      observer.observe(list);
      observer.observe(anchor);
      window.addEventListener("resize", position);
      document.addEventListener("pointerdown", outside, true);
      document.addEventListener("focusin", outside, true);
      return () => {
        observer.disconnect();
        window.removeEventListener("resize", position);
        document.removeEventListener("pointerdown", outside, true);
        document.removeEventListener("focusin", outside, true);
      };
    }, [menu, wide, !!user]);
    useEffect(() => {
      const node = dialog.current;
      if (node && panel && !node.open) node.showModal();
      if (node && !busy && !node.contains(document.activeElement)) node.querySelector("button")?.focus();
      if (panel?.kind === "login" && user && !busy) close();
    }, [panel, !!user, busy]);

    const onKey = (e: KeyboardEvent) => {
      const items = Array.from(popover.current?.querySelectorAll<HTMLButtonElement>("button") ?? []);
      const current = items.indexOf(document.activeElement as HTMLButtonElement);
      if (e.key === "Tab") {
        setMenu(null);
        restore();
        return;
      }
      const moves: Record<string, number> = {
        ArrowDown: (current + 1) % items.length,
        ArrowUp: (current + items.length - 1) % items.length,
        Home: 0,
        End: items.length - 1,
      };
      if (e.key !== "Escape" && !Object.hasOwn(moves, e.key)) return;
      e.preventDefault();
      e.stopPropagation();
      if (e.key === "Escape") {
        setMenu(null);
        restore();
      } else items[moves[e.key]]?.focus();
    };
    const logout = async (expected: EnterpriseOverview) => {
      if (pending.current) return;
      pending.current = true;
      setBusy(true);
      let text = t("accountMenu.failed");
      try {
        if (!sameAccount(expected, account)) {
          text = t("accountMenu.changed");
          return;
        }
        const result = await logoutEnterprise(ctx, remote, unwrapRemote, expected, commands);
        if (result?.kind === "success") {
          deps.clear(expected);
          text = result.text || t("commands.loggedOut");
        } else {
          text = result?.text || text;
          void overview.refresh();
        }
      } catch {
        void overview.refresh();
      } finally {
        pending.current = false;
        setBusy(false);
        setPanel({ kind: "notice", title: t("accountMenu.logout"), text });
      }
    };
    const select = async (action: MenuAction) => {
      setMenu(null);
      restore();
      if (action === "settings") return openSettings();
      if (action === "feedback") {
        const url = feedbackDestination((globalThis as any).__DSH_CONTACT_CONFIG__);
        if (url) window.open(url, "_blank", "noopener,noreferrer");
        else setPanel({ kind: "notice", title: t("accountMenu.feedback"), text: t("accountMenu.noFeedback") });
        return;
      }
      if (account && user) {
        setPanel({ kind: action === "info" ? "info" : "confirm", account });
        return;
      }
      if (action !== "login" || pending.current) return;
      pending.current = true;
      setBusy(true);
      setPanel({ kind: "login" });
      try {
        await overview.startLogin();
      } catch {
        setPanel({ kind: "notice", title: t("accountMenu.login"), text: t("client.loginStartFailed") });
      } finally {
        pending.current = false;
        setBusy(false);
      }
    };
    const menuList = !menu
      ? null
      : h(
          "div",
          {
            ref: popover,
            popover: "manual",
            role: "menu",
            "aria-label": t("accountMenu.title"),
            "data-ee-menu": "",
            onKeyDown: onKey,
          },
          ...accountActions(!!user).map((action) =>
            h(
              "button",
              {
                type: "button",
                role: "menuitem",
                key: action,
                "data-action": action,
                tabIndex: -1,
                onClick: () => void select(action),
                "aria-keyshortcuts": action === "settings" ? settingsShortcut?.aria : undefined,
              },
              icon(action),
              h("span", null, t(`accountMenu.${action}`)),
              action === "settings" && settingsShortcut?.keys.length
                ? h("kbd", { "aria-hidden": true }, settingsShortcut.keys.join(" "))
                : null,
            ),
          ),
        );
    const modal = () => {
      if (!panel) return null;
      const changed = "account" in panel && !sameAccount(panel.account, account);
      const confirm = panel.kind === "confirm" && !changed;
      const title =
        panel.kind === "notice"
          ? panel.title
          : t(panel.kind === "info" ? "accountMenu.info" : panel.kind === "login" ? "accountMenu.login" : "accountMenu.confirm");
      const body = changed
        ? t("accountMenu.changed")
        : panel.kind === "notice"
          ? panel.text
          : panel.kind === "login"
            ? t(busy ? "statusView.startingLogin" : "client.loginInBrowser")
            : panel.kind === "confirm"
              ? t("accountMenu.message", { name })
              : undefined;
      const row = (key: string, value: string | undefined) =>
        value ? h("div", null, h("dt", null, key), h("dd", null, value)) : null;
      return h(
        "dialog",
        {
          ref: dialog,
          "data-ee-account-dialog": "",
          "aria-label": title,
          onCancel: (e: Event) => {
            e.preventDefault();
            close();
          },
          onKeyDown: (e: KeyboardEvent) => {
            if (e.key === "Escape") e.stopPropagation();
          },
        },
        h("h2", null, title),
        panel.kind === "login" && !busy && overview.loginView
          ? loginCard(h, overview.loginView)
          : body
          ? h("p", { role: "status" }, body)
          : h(
              "dl",
              null,
              row(t("accountMenu.name"), name),
              row(t("statusView.account"), account?.me.username),
              row(t("statusView.department"), account?.me.department),
              row(t("accountMenu.status"), detail),
              row(t("accountMenu.plugin"), account?.version),
            ),
        h(
          "footer",
          null,
          h("button", { type: "button", disabled: busy, onClick: close }, t(confirm ? "accountMenu.cancel" : "common.close")),
          confirm
            ? h(
                "button",
                { type: "button", "data-ee-confirm": "", disabled: busy, onClick: () => void logout(panel.account) },
                t(busy ? "accountMenu.working" : "accountMenu.submit"),
              )
            : null,
        ),
      );
    };
    return h(
      "div",
      { "data-ee-launcher": "" },
      h(
        "button",
        {
          ref: trigger,
          type: "button",
          "data-collapsed": !wide,
          "aria-label": t("accountMenu.title"),
          "aria-description": user?.description ?? detail,
          "aria-haspopup": "menu",
          "aria-expanded": !!menu,
          onClick: () => setMenu(menu ? null : "first"),
          onKeyDown: (e: KeyboardEvent) => {
            if (e.key === "ArrowDown" || e.key === "ArrowUp") {
              e.preventDefault();
              e.stopPropagation();
              setMenu(e.key === "ArrowUp" ? "last" : "first");
            }
          },
        },
        h(
          "span",
          { "data-ee-account": user?.status ?? "signed-out", title: user?.description ?? detail },
          h("span", { className: "ee-avatar" }, user?.initial ?? icon("info")),
          h(
            "span",
            { className: "ee-identity" },
            h("span", { className: "ee-name" }, name),
            h("span", { className: "ee-role" }, detail),
          ),
          h("span", { className: "ee-connected" }),
        ),
      ),
      menuList,
      modal(),
    );
  };
  // The stock launcher already declares settings.launcher.notifications.
  // A second declaration is rejected by the host, even for a different priority.
  ctx.slots.inject("settings.launcher", () => ctx.slots.register({ name: "settings.launcher", priority: -1000 }, Launcher));
}
