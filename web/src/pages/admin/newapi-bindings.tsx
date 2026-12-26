// Modified by xiaoxiaoshuo in the dsh-ee fork, based on hikariming/dsh-ee.

import { useMemo, useState, type FormEvent } from "react";
import { RefreshCw } from "lucide-react";
import { useTranslation } from "react-i18next";
import zhLlm from "@/i18n/zh/llm-admin";
import { api, formatTime, type Provider } from "@/lib/api";
import { useApi, useAction } from "@/lib/use-api";
import { useConfirm } from "@/lib/confirm";
import { useStore } from "@/lib/store";
import {
  canBindNewApiUser, newApiBindingInput, newApiBindingLocked, newApiEmployeeRows,
  newApiJobRuns, newApiReviewKind, type NewApiEmployeeRow,
} from "@/lib/newapi";
import { ErrorNote, LoadState } from "@/components/api-ui";
import { DataTable, columnHelper, type DataColumn } from "@/components/data-table";
import { Badge, Button, Field, inputCls, PasswordInput } from "@/components/ui";

const scopes = "profile:read, api_key:read, api_key:reveal";

function LifecycleStatus({ user, automatic, enabled }: { user: NewApiEmployeeRow; automatic: boolean; enabled: boolean }) {
  const { t } = useTranslation();
  const job = user.lifecycle;
  if (!job) return user.binding ? <Badge>{t("providers.newApi.lifecycle.manual")}</Badge> : <>—</>;
  const { state, last_error } = job;
  const reason = last_error && Object.hasOwn(zhLlm.providers.newApi.lifecycle.errors, last_error) ? last_error : "upstream";
  const tone = last_error ? "red" : state === "active" ? "green" : state === "disabled" ? "slate" : "amber";
  return (
    <div className="min-w-36 max-w-72 space-y-1 text-xs leading-5">
      <Badge tone={tone}>{t(`providers.newApi.lifecycle.${state}`)}</Badge>
      {state === "active" && !user.binding && <p>{t("providers.newApi.lifecycle.unlinked")}</p>}
      {last_error && (
        <p className="text-red-700 dark:text-red-300">
          {t(`providers.newApi.lifecycle.errors.${reason}`)}{" "}
          {t("providers.newApi.lifecycle.attempts", { n: job.attempts })}{" "}
          {newApiJobRuns(job, automatic, enabled) && t("providers.newApi.lifecycle.retry")}
        </p>
      )}
      <p className="tabular-nums text-neutral-500">{formatTime(job.updated_at)}</p>
    </div>
  );
}

export function NewApiBindings({ provider }: { provider: Provider }) {
  const { t } = useTranslation();
  const { notify } = useStore();
  const confirm = useConfirm();
  const { data, loading, error, reload } = useApi(() => api.newApiBindings(provider.id));
  const { busy, run } = useAction();
  const [editing, setEditing] = useState<number | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const rows = useMemo(
    () => newApiEmployeeRows(provider.id, data?.users ?? [], data?.bindings ?? [], data?.lifecycle ?? []),
    [provider.id, data],
  );
  const automatic = !!data?.automatic;
  const showLifecycle = automatic || !!data?.lifecycle?.length;
  const disabling = data?.lifecycle?.filter((j) => j.state === "disabling").length ?? 0;
  const pending = busy || loading;
  const select = (id: number | null) => {
    setEditing(id);
    setFailure(null);
  };
  const actionLabel = (u: NewApiEmployeeRow) => newApiReviewKind(u)
    ? t("providers.newApi.lifecycle.review")
    : t(u.binding ? "providers.newApi.rotate" : "providers.newApi.bind");

  const save = async (event: FormEvent<HTMLFormElement>, user: NewApiEmployeeRow) => {
    event.preventDefault();
    if (pending || !canBindNewApiUser(user) || editing !== user.id) return;
    const form = event.currentTarget;
    const input = newApiBindingInput(new FormData(form));
    if (!input) return setFailure(t("providers.newApi.invalid"));
    // 面板访问令牌只用于本次操作，提交后立即清空，包括服务端校验失败的情况。
    const token = form.elements.namedItem("access_token");
    if (token instanceof HTMLInputElement) token.value = "";
    setFailure(null);
    const r = await run(() => api.bindNewApiUser(provider.id, user.id, input));
    if (!r.ok) return setFailure(r.error);
    const rotated = user.binding && user.binding.token_id !== input.token_id;
    notify(t(rotated ? "providers.newApi.rotated" : "providers.newApi.bound", { name: user.username }));
    select(null);
    reload();
  };

  const unbind = async (user: NewApiEmployeeRow) => {
    if (pending || !user.binding || newApiBindingLocked(user)) return;
    const description = t(user.lifecycle ? "providers.newApi.lifecycle.unbindConfirm" : "providers.newApi.unbindConfirm",
      { name: user.username, provider: provider.name });
    if (!(await confirm({ kind: "unbind", description }))) return;
    select(null);
    const r = await run(() => api.unbindNewApiUser(provider.id, user.id));
    if (!r.ok) return setFailure(r.error);
    notify(t(user.lifecycle ? "providers.newApi.lifecycle.unbound" : "providers.newApi.unbound", { name: user.username }));
    reload();
  };

  const col = columnHelper<NewApiEmployeeRow>();
  const columns: DataColumn<NewApiEmployeeRow>[] = [
    col.accessor((u) => u.display_name || u.username, {
      id: "employee",
      header: () => t("quotas.colEmployee"),
      cell: ({ row: { original: u } }) => (
        <>
          <div className="flex flex-wrap items-center gap-2">
            {u.display_name || u.username}
            {u.disabled && <Badge>{t("quotas.disabled")}</Badge>}
          </div>
          <div className="text-xs text-neutral-500">{u.username} · ID {u.id}</div>
        </>
      ),
    }),
    col.accessor((u) => u.binding?.new_api_user_id, {
      id: "newApiUser",
      header: () => t("providers.newApi.userId"),
      cell: ({ row: { original: { binding } } }) => binding ? (
        <span className="tabular-nums">{binding.new_api_user_id}</span>
      ) : <Badge tone="amber">{t("providers.newApi.notBound")}</Badge>,
    }),
    col.accessor((u) => u.binding?.token_id, {
      id: "token",
      header: () => t("providers.newApi.tokenId"),
      cell: (c) => c.getValue() ?? "—",
    }),
    col.accessor((u) => u.binding?.updated_at, {
      id: "updated",
      header: () => t("providers.newApi.updated"),
      cell: (c) => c.getValue() ? formatTime(c.getValue()) : "—",
    }),
    col.display({
      id: "actions",
      header: () => <span className="sr-only">{t("table.actions")}</span>,
      cell: ({ row: { original: u } }) => (
        <div className="flex flex-wrap justify-end gap-2">
          <Button size="sm" variant="secondary" disabled={pending || !canBindNewApiUser(u)} aria-expanded={editing === u.id}
            onClick={() => select(editing === u.id ? null : u.id)}>
            {editing === u.id ? t("common.close") : actionLabel(u)}
          </Button>
          {u.binding && (
            <Button size="sm" variant="danger" disabled={pending || newApiBindingLocked(u)} onClick={() => unbind(u)}>
              {t("confirm.unbind.action")}
            </Button>
          )}
        </div>
      ),
    }),
  ];
  if (showLifecycle) {
    columns.splice(1, 0, col.accessor((u) => u.lifecycle?.state ?? (u.binding ? "manual" : ""), {
      id: "lifecycle",
      header: () => t("providers.newApi.lifecycle.status"),
      cell: ({ row }) => <LifecycleStatus user={row.original} automatic={automatic} enabled={provider.enabled} />,
    }));
  }

  return (
    <div className="border-t border-neutral-100">
      <div className="space-y-1 px-5 pt-4 pb-3 text-xs leading-5 text-neutral-600">
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="text-sm font-semibold text-neutral-900">{t("providers.newApi.bindings")}</h3>
          {automatic && <Badge tone="brand">{t("providers.newApi.lifecycle.automatic")}</Badge>}
          <Button type="button" className="ml-auto" size="sm" variant="secondary" disabled={pending} onClick={() => { select(null); reload(); }}>
            <RefreshCw size={14} aria-hidden className={loading ? "animate-spin" : ""} />
            {t("providers.newApi.lifecycle.refresh")}
          </Button>
        </div>
        <p>{t("providers.newApi.bindingHint")}</p>
        {automatic && <p>{t("providers.newApi.lifecycle.hint")}</p>}
        {automatic && !provider.enabled && <p className="text-amber-800 dark:text-amber-300">{t("providers.newApi.lifecycle.paused")}</p>}
        {showLifecycle && !automatic && <p className="text-amber-800 dark:text-amber-300">{t("providers.newApi.lifecycle.notConfigured")}</p>}
        {disabling > 0 && <p role="status" className="font-medium text-amber-800 dark:text-amber-300">
          {t("providers.newApi.lifecycle.offboarding", { n: disabling })}
        </p>}
        {editing === null && <ErrorNote>{failure}</ErrorNote>}
      </div>
      <LoadState loading={loading && !data} error={error} onRetry={reload}>
        <DataTable
          data={rows}
          columns={columns}
          getRowId={(u) => String(u.id)}
          pageSize={10}
          searchText={(u) => [u.username, u.display_name, u.id, u.binding?.new_api_user_id, u.binding?.token_id,
            u.lifecycle && t(`providers.newApi.lifecycle.${u.lifecycle.state}`)].join(" ")}
          searchPlaceholder={t("providers.newApi.search")}
          hideOnMobile={["token", "updated"]}
          emptyText={t("quotas.noUsers")}
          noMatchText={t("quotas.noMatch")}
          renderExpanded={(u) => editing !== u.id || !canBindNewApiUser(u) ? null : (
            <form key={u.id} method="post" autoComplete="off" className="space-y-3" onSubmit={(event) => save(event, u)}>
              {newApiReviewKind(u) && (
                <p className="text-sm font-medium text-amber-800 dark:text-amber-300">
                  {t(newApiReviewKind(u) === "returning" ? "providers.newApi.lifecycle.returning" : "providers.newApi.lifecycle.sameName")}
                </p>
              )}
              <p className="text-sm text-neutral-800">{t("providers.newApi.identity", { name: u.username, id: u.id })}</p>
              <div className="grid gap-4 sm:grid-cols-2">
                <Field label={t("providers.newApi.userId")}>
                  <input name="new_api_user_id" className={inputCls} required disabled={pending} readOnly={!!u.binding} inputMode="numeric" defaultValue={u.binding?.new_api_user_id} />
                </Field>
                <Field label={t("providers.newApi.tokenId")} hint={t("providers.newApi.tokenIdHint")}>
                  <input name="token_id" className={inputCls} required disabled={pending} inputMode="numeric" />
                </Field>
              </div>
              <Field label={t("providers.newApi.accessToken")} hint={t("providers.newApi.accessHint", { scopes })}>
                <PasswordInput name="access_token" label={t("providers.newApi.accessToken")} className={inputCls}
                  required disabled={pending} autoComplete="off" spellCheck={false} placeholder="nap_…" />
              </Field>
              <ErrorNote>{failure}</ErrorNote>
              <div className="flex gap-2">
                <Button type="submit" size="sm" disabled={pending}>
                  {busy ? t("common.saving") : actionLabel(u)}
                </Button>
                <Button type="button" size="sm" variant="ghost" disabled={pending} onClick={() => select(null)}>{t("common.cancel")}</Button>
              </div>
            </form>
          )}
        />
      </LoadState>
    </div>
  );
}
