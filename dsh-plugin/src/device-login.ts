// Modified by xiaoxiaoshuo in the dsh-ee fork, based on hikariming/dsh-ee v0.4.3-preview.

import { t } from "./i18n/index.js";

/** Only this public view crosses the host/UI boundary. Never include the polling secret. */
export type DeviceLogin =
  | { state: "pending"; code: string; url: string; expiresAt: number }
  | { state: "expired" | "denied" | "failed" };

export function confirmation(base: string, code: string, ttl = 600): Extract<DeviceLogin, { state: "pending" }> {
  const origin = new URL(base);
  if (!/^https?:$/.test(origin.protocol) || origin.username || origin.password || origin.search || origin.hash ||
      !/^[A-Z0-9]{4}-[A-Z0-9]{4}$/.test(code) || !Number.isFinite(ttl) || ttl <= 0) {
    throw new Error(t("client.loginStartFailed"));
  }
  // Use the configured enterprise, never an arbitrary URL returned by a remote endpoint.
  origin.pathname = origin.pathname.replace(/\/+$/, "") + "/device";
  origin.searchParams.set("code", code);
  return { state: "pending", code, url: origin.href, expiresAt: Date.now() + ttl * 1000 };
}

/** Usable in DSH Web, Desktop and compact sidebars. An ordinary link opens on the employee's computer. */
export function loginCard(h: (...args: any[]) => any, view?: DeviceLogin) {
  if (!view) return null;
  const key = "dsh-ee-device-login";
  if (view.state !== "pending" || view.expiresAt <= Date.now()) {
    const message = view.state === "denied" ? t("deviceLogin.denied")
      : view.state === "failed" ? t("deviceLogin.failed") : t("deviceLogin.expired");
    return h("p", { key, role: "status", style: { lineHeight: 1.6 } }, message);
  }
  let host: string;
  try {
    const target = new URL(view.url);
    if (!/^https?:$/.test(target.protocol) || target.username || target.password || target.hash ||
        !target.pathname.endsWith("/device") || target.search !== "?code=" + view.code ||
        !/^[A-Z0-9]{4}-[A-Z0-9]{4}$/.test(view.code) || !Number.isFinite(view.expiresAt)) throw new Error();
    host = target.host;
  } catch {
    return h("p", { key, role: "alert" }, t("client.loginStartFailed"));
  }
  const time = new Date(view.expiresAt).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  return h("section", { key, "data-ee-device-login": "", role: "status",
    style: { display: "grid", gap: 8, margin: "12px 0", padding: 14, borderRadius: 12, fontSize: 13,
      lineHeight: 1.5, border: "1px solid color-mix(in srgb, currentColor 14%, transparent)", overflowWrap: "anywhere" } },
    h("div", { style: { display: "flex", alignItems: "baseline", justifyContent: "space-between", flexWrap: "wrap", gap: 4 } },
      h("strong", null, t("deviceLogin.code")), h("small", { style: { opacity: 0.76 } }, t("deviceLogin.until", { time }))),
    h("code", { dir: "ltr", style: { fontSize: 22, fontWeight: 650, letterSpacing: "0.08em", userSelect: "all" } }, view.code),
    h("span", null, t("deviceLogin.hint")),
    h("a", { href: view.url, target: "_blank", rel: "noopener noreferrer", referrerPolicy: "no-referrer",
      style: { background: "#3555cd", color: "#fff", borderRadius: 7, fontWeight: 600, padding: "8px 10px", textAlign: "center", textDecoration: "none" } },
      t("deviceLogin.open"), " ↗"),
    h("small", { dir: "ltr", style: { opacity: 0.75, textAlign: "center", userSelect: "text" } }, host + "/device"));
}
