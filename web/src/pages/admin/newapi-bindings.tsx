import { useMemo, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { api, formatTime, type Provider } from "@/lib/api";
import { useApi, useAction } from "@/lib/use-api";
import { useConfirm } from "@/lib/confirm";
import { useStore } from "@/lib/store";
import { newApiBindingInput, newApiEmployeeRows, type NewApiEmployeeRow } from "@/lib/newapi";
import { ErrorNote, LoadState } from "@/components/api-ui";
import { DataTable, columnHelper, type DataColumn } from "@/components/data-table";
import { Badge, Button, Field, inputCls, PasswordInput } from "@/components/ui";

const scopes = "profile:read, api_key:read, api_key:reveal";

export function NewApiBindings({ provider }: { provider: Provider }) {
  const { t } = useTranslation();
  const { notify } = useStore();
  const confirm = useConfirm();
  const { data, loading, error, reload } = useApi(() => api.newApiBindings(provider.id));
  const { busy, run } = useAction();
  const [editing, setEditing] = useState<number | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const rows = useMemo(() => newApiEmployeeRows(provider.id, data?.users ?? [], data?.bindings ?? []), [provider.id, data]);
  const pending = busy || loading;
  const select = (id: number | null) => {
    setEditing(id);
    setFailure(null);
  };

  const save = async (event: FormEvent<HTMLFormElement>, user: NewApiEmployeeRow) => {
    event.preventDefault();
    if (pending || user.disabled || editing !== user.id) return;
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
    const description = t("providers.newApi.unbindConfirm", { name: user.username, provider: provider.name });
    if (!(await confirm({ kind: "unbind", description }))) return;
    select(null);
    const r = await run(() => api.unbindNewApiUser(provider.id, user.id));
    if (!r.ok) return setFailure(r.error);
    notify(t("providers.newApi.unbound", { name: user.username }));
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
          <Button size="sm" variant="secondary" disabled={pending || u.disabled} aria-expanded={editing === u.id}
            onClick={() => select(editing === u.id ? null : u.id)}>
            {editing === u.id ? t("common.close") : t(u.binding ? "providers.newApi.rotate" : "providers.newApi.bind")}
          </Button>
          {u.binding && (
            <Button size="sm" variant="danger" disabled={pending} onClick={() => unbind(u)}>
              {t("confirm.unbind.action")}
            </Button>
          )}
        </div>
      ),
    }),
  ];

  return (
    <div className="border-t border-neutral-100">
      <div className="px-5 pt-4">
        <h3 className="text-sm font-semibold text-neutral-900">{t("providers.newApi.bindings")}</h3>
        <p className="mt-1 text-xs leading-5 text-neutral-600">{t("providers.newApi.bindingHint")}</p>
        {editing === null && <ErrorNote>{failure}</ErrorNote>}
      </div>
      <LoadState loading={loading && !data} error={error} onRetry={reload}>
        <DataTable
          data={rows}
          columns={columns}
          getRowId={(u) => String(u.id)}
          pageSize={10}
          searchText={(u) => [u.username, u.display_name, u.id, u.binding?.new_api_user_id, u.binding?.token_id].join(" ")}
          searchPlaceholder={t("providers.newApi.search")}
          hideOnMobile={["token", "updated"]}
          emptyText={t("quotas.noUsers")}
          noMatchText={t("quotas.noMatch")}
          renderExpanded={(u) => editing !== u.id || u.disabled ? null : (
            <form key={u.id} method="post" autoComplete="off" className="space-y-3" onSubmit={(event) => save(event, u)}>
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
                  {busy ? t("common.saving") : t(u.binding ? "providers.newApi.rotate" : "providers.newApi.bind")}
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
