// Modified by xiaoxiaoshuo in the dsh-ee fork, based on hikariming/dsh-ee v0.4.3-preview.

import { randomUUID } from "node:crypto";
import type { DshContext, PluginConfig } from "./dsh.js";
import { DeviceFlow, openBrowser } from "./device.js";
import { confirmation, type DeviceLogin } from "./device-login.js";
import { t } from "./i18n/index.js";
import type { TokenManager } from "./token.js";

/** /ee-login 后面跟的接入码（网页「开始使用」页给的），形如 ABCD-EFGH；没有就是空串。 */
export function parseSetupCode(rawInput: string | undefined): string {
  const code = String(rawInput ?? "").trim().toUpperCase();
  return /^[A-Z0-9]{4}-?[A-Z0-9]{4}$/.test(code) ? code : "";
}

export interface CommandResult {
  kind: "success" | "error";
  text: string;
}

export interface CommandsHandle {
  loginView: () => DeviceLogin | undefined;
  sessionId: () => Promise<string | undefined>;
  logout: (expectedSession?: string) => Promise<CommandResult>;
  login: (rawInput?: string) => Promise<CommandResult>;
}

export function registerCommands(ctx: DshContext, config: PluginConfig, tokens: TokenManager, onLogin: () => Promise<void> = async () => {}, onLogout: () => void = () => {}): CommandsHandle {
  let pending: {
    view: ReturnType<typeof confirmation>; base: string; setup: string;
    flow: DeviceFlow; secret: string; abort: AbortController;
  } | null = null;
  let outcome: DeviceLogin | undefined;
  const loginView = () => pending ? (pending.base === config.base ? pending.view : undefined) : outcome;
  const cancel = () => {
    pending?.abort.abort();
    pending = null;
    outcome = undefined;
  };
  ctx.effect?.(() => cancel);
  // flow.start 是网络请求；pending 要等它回来才赋值，中间这段用 starting 防并发。
  let starting = false;
  let signingOut = false;
  // An opaque handle ties confirmation to one device credential and one server.
  // Never send the enterprise credential to the browser or accept one from it.
  let session: { base: string; value: string; id: string } | undefined;
  const sessionId = async () => {
    const current = await tokens.resolve();
    if (!current) {
      session = undefined;
      return;
    }
    if (session?.value !== current.value || session.base !== config.base) {
      session = { base: config.base, value: current.value, id: randomUUID() };
    }
    return session.id;
  };
  const changed = (): CommandResult => ({ kind: "error", text: t("accountMenu.changed") });
  const logout = async (expectedSession?: string): Promise<CommandResult> => {
    if (signingOut || starting || pending) return { kind: "error", text: t("accountMenu.pending") };
    signingOut = true;
    try {
      const base = config.base;
      const current = await tokens.resolve();
      if (expectedSession !== undefined && (!session || !expectedSession || session.id !== expectedSession ||
          session.base !== base || session.value !== current?.value)) return changed();
      if (!current) return { kind: "success", text: t("commands.noAccount") };
      const revoked = await fetch(`${base}/api/dsh/logout`, {
        method: "POST", headers: { Authorization: `Bearer ${current.value}` }, signal: AbortSignal.timeout(15_000),
      }).then((response) => response.ok, () => false);
      // A delayed response must not remove a new login.
      if (base !== config.base) return changed();
      await tokens.invalidate(current.value);
      const left = await tokens.resolve();
      if (left?.value === current.value) {
        if (revoked) {
          session = undefined;
          onLogout();
        }
        return { kind: "error", text: `${revoked ? t("commands.revokedPrefix") : ""}${t("commands.envToken", { ref: config.tokenRef })}` };
      }
      if (left) return changed();
      session = undefined;
      onLogout();
      return { kind: "success", text: revoked ? t("commands.loggedOut") : t("commands.loggedOutOffline") };
    } finally {
      signingOut = false;
    }
  };
  const login = async (rawInput?: string, fromCommand = false): Promise<CommandResult> => {
    if (signingOut) return { kind: "error", text: t("accountMenu.pending") };
    const setupCode = parseSetupCode(rawInput);
    if (String(rawInput ?? "").trim() && !setupCode) return { kind: "error", text: t("commands.badSetupCode") };
    if (starting) return { kind: "success", text: t("commands.starting") };
    if (pending && (pending.base !== config.base || pending.view.expiresAt <= Date.now())) cancel();
    if (pending) {
      const request = pending;
      const { code, url } = request.view;
      if (setupCode && request.setup !== setupCode.replace("-", "")) {
        starting = true;
        try {
          const ok = await request.flow.attach(request.secret, setupCode).catch(() => false);
          if (pending !== request || request.base !== config.base) return changed();
          if (!ok) return { kind: "error", text: t("deviceLogin.attachFailed", { code, url }) };
          request.setup = setupCode.replace("-", "");
        } finally {
          starting = false;
        }
      }
      return { kind: "success", text: t(setupCode ? "commands.setupConfirm" : "commands.pending", { code, url }) };
    }
    starting = true;
    outcome = undefined;
    const base = config.base;
    // Pin the origin for the lifetime of the device credential, even if Settings changes.
    const flow = new DeviceFlow({ ...config });
    let started;
    try {
      started = await flow.start(setupCode);
    } catch (error) {
      if (base === config.base) outcome = { state: "failed" };
      throw error;
    } finally {
      starting = false;
    }
    if (base !== config.base) return changed();
    const view = confirmation(base, started.user_code, started.expires_in);
    const { code, url } = view;
    const request = { view, base, setup: setupCode.replace("-", ""), flow, secret: started.device_code, abort: new AbortController() };
    pending = request;
    // The Web UI opens a normal link in its own browser. Only the explicit
    // shell-style command without a setup page needs the native browser.
    if (fromCommand && !setupCode) openBrowser(url);
    void (async () => {
      try {
        const result = await flow.wait(request.secret, started.interval, view.expiresAt - Date.now(), request.abort.signal);
        if (pending !== request || base !== config.base) return;
        await tokens.set(result.access_token);
        await tokens.syncNpmrc(result.access_token);
        // 立刻拉工具与技能，不等长连接退避重连和目录轮询
        await onLogin().catch(() => undefined);
      } catch (error) {
        if (pending !== request || base !== config.base) return;
        const message = error instanceof Error ? error.message : "";
        outcome = { state: message === "access_denied" ? "denied" :
          message === "expired_token" || view.expiresAt <= Date.now() ? "expired" : "failed" };
      } finally {
        if (pending === request) pending = null;
      }
    })();
    return { kind: "success", text: t(setupCode ? "commands.setupConfirm" : "commands.pending", { code, url }) };
  };

  const commands = ctx.get("commands");
  if (commands) {
    const register = (definition: any) => {
      const dispose = commands.register(definition);
      ctx.effect(() => dispose);
    };
    register({
      name: "ee-login",
      description: t("commands.loginDescription"),
      input: { hint: t("commands.setupCodeHint") },
      handler: (invocation: any) => login(invocation?.rawInput, true),
    });
    register({
      name: "ee-status",
      description: t("commands.statusDescription"),
      handler: async () => {
        const current = await tokens.resolve();
        if (!current) return { kind: "success", text: t("commands.notLoggedIn") };
        let response: Response;
        try {
          response = await fetch(`${config.base}/api/dsh/whoami`, { headers: { Authorization: `Bearer ${current.value}` }, signal: AbortSignal.timeout(30_000) });
        } catch {
          return { kind: "error", text: t("commands.unreachable") };
        }
        if (!response.ok) {
          if (response.status === 401) return { kind: "success", text: t("commands.sessionExpired") };
          return { kind: "error", text: t("commands.httpError", { status: response.status }) };
        }
        const me = await response.json() as { username: string; department: string; token_prefix: string; expires_at?: string; client_name?: string };
        const matches = await tokens.npmrcMatches(current.value);
        const expiry = me.expires_at ? t("commands.expiresOn", { date: new Date(me.expires_at).toLocaleDateString() }) : t("commands.neverExpires");
        return { kind: "success", text: t("commands.statusLine", { username: me.username, department: me.department, token: me.token_prefix, expiry, version: config.version, npmrc: matches ? t("commands.npmrcMatch") : t("commands.npmrcMismatch") }) };
      },
    });
    register({
      name: "ee-logout",
      description: t("commands.logoutDescription"),
      handler: () => logout(),
    });
  }
  return { login, loginView, logout, sessionId };
}
