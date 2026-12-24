import { currentSessionOf } from "./host-session.js";
import { t } from "./i18n/index.js";
import type { EnterpriseOverview, WhoamiViewData } from "./overview.js";

export interface SidebarIdentity {
  name: string;
  initial: string;
  detail: string;
  description: string;
  status: "online" | "offline" | "unavailable";
}

// Display the current enterprise identity only. DSH's personal account and
// the selected model's API key are independent of this connection.
export function sidebarIdentity(me: WhoamiViewData | undefined, failed: boolean, online: boolean): SidebarIdentity | undefined {
  const username = me?.username?.trim();
  if (!me || !username) return;
  const name = me.display_name?.trim() || username;
  const status = !online ? "offline" : failed ? "unavailable" : "online";
  // Account role and effective device rights are deliberately separate.
  const role = me.home_manager
    ? t("appsView.manager")
    : me.home_admin
      ? t("appsView.manager") + " · " + t("appsView.employeeMode")
      : me.home_manager === false
        ? t("appsView.employee")
        : t(me.admin_live ? "appsView.managerMode" : "appsView.employeeMode");
  const detail = role + " · " + t(`appsView.${status}`);
  const description = [name, name !== username ? username : "", me.department?.trim(), detail].filter(Boolean).join(" · ");
  return { name, initial: Array.from(name)[0].toUpperCase(), detail, description, status };
}

export function feedbackDestination(config: unknown): string | undefined {
  const value = (config as { contactFormUrl?: unknown } | undefined)?.contactFormUrl;
  if (typeof value !== "string") return;
  try {
    const url = new URL(value);
    if (url.protocol === "https:" && !url.username && !url.password) return url.href;
  } catch {
    // An invalid or missing host form must never open another destination.
  }
}

export function sameAccount(a?: EnterpriseOverview, b?: EnterpriseOverview): boolean {
  return (
    !!a?.me &&
    !!b?.me &&
    a.me.username === b.me.username &&
    a.me.token_prefix === b.me.token_prefix &&
    a.home_base === b.home_base &&
    a.logout_session === b.logout_session
  );
}

export type MenuAction = "settings" | "feedback" | "info" | "login" | "logout";
export const accountActions = (connected: boolean): MenuAction[] =>
  connected ? ["settings", "feedback", "info", "logout"] : ["settings", "feedback", "login"];

export type LegacyCommands = { execute: (sessionId: string, line: string, attachments: never[]) => Promise<any> };
export async function logoutEnterprise(
  ctx: any,
  remote: any,
  unwrap: (value: any) => any,
  expected: EnterpriseOverview,
  commands?: LegacyCommands,
) {
  if (expected.logout_session) {
    // A failure on this path must never be retried via a different account or command.
    return unwrap(await remote.logout({ sessionId: expected.logout_session }));
  }
  // 1.0.4 supports /ee-logout but has no dedicated RPC. Use the host's command
  // dispatcher exclusively. Never send a logout request to a chat model.
  const id = currentSessionOf(ctx.sessions?.list?.getSnapshot?.());
  if (!id || typeof commands?.execute !== "function") return { kind: "error", text: t("accountMenu.noSession") };
  const actual = unwrap(await remote.overview());
  if (!sameAccount(expected, actual)) return { kind: "error", text: t("accountMenu.changed") };
  const execution = unwrap(await commands.execute(id, "/ee-logout", []));
  return execution?.result;
}
