// Modified by xiaoxiaoshuo in the dsh-ee fork, based on hikariming/dsh-ee v0.4.3-preview.

// 来源：dsh-worktable v0.5.1（f98246e，MIT）；保留会话状态只读适配与子代理聚合。
export type AppSessionStatus = "need" | "busy" | "done";

// In 0.2.2 the observable was an instance field. In 0.3.0 it is a separate
// Cordis service. Reading the nested property without its injection throws.
export function legacySessionStatus(ctx: any) {
  const ui = ctx.get("uiSession");
  return ui && Object.hasOwn(ui, "sessionStatus") ? ui.sessionStatus : undefined;
}

export function observeSessionSnapshots(ctx: any, publish: (snapshot: any) => void) {
  const adapt = createSessionSnapshotAdapter();
  const list = ctx.sessions?.list;
  const legacy = legacySessionStatus(ctx);
  let status = legacy;
  const update = () => publish(adapt(list?.getSnapshot?.(), status));
  ctx.effect(() => {
    update();
    const offList = list?.subscribe?.(update);
    const offLegacy = legacy?.subscribe?.(update);
    return () => { offList?.(); offLegacy?.(); };
  });
  // A required top-level dependency would leave the entire plugin pending
  // on pre-0.3 hosts. Track late mounts and disposals independently instead.
  if (!legacy) ctx.inject(["uiSession", "uiSession.sessionStatus"], (scoped: any) => {
    scoped.effect(() => {
      status = scoped.uiSession.sessionStatus;
      update();
      const off = status.subscribe(update);
      return () => { off(); status = undefined; update(); };
    });
  });
}

export function createSessionSnapshotAdapter() {
  const previousRunning = new Map<string, boolean>();
  const stopped = new Set<string>();
  return (snapshot: any, statusSource?: any): any => {
    if (!snapshot || typeof snapshot.current === "string") return snapshot;
    const statuses = statusSource?.getSnapshot?.();
    const byId: Record<string, any> = {};
    const subagentsByParent = { ...snapshot.subagentsByParent };
    for (const [id, row] of Object.entries(snapshot.byId ?? {}) as [string, any][]) {
      const status = statuses?.get?.(id);
      const running = status?.running ?? row.running;
      if (running === true) stopped.delete(id);
      else if (running === false && previousRunning.get(id) === true) stopped.add(id);
      if (typeof running === "boolean") previousRunning.set(id, running);
      byId[id] = {
        ...row,
        running,
        pendingInteraction: status ? status.pendingInteraction : row.pendingInteraction,
        completed: running !== true && (stopped.has(id) || status?.completionUnread === true || row.completed === true),
      };
      const children = snapshot.projectionsBySession?.[id]?.values?.subagentCatalog ?? row.projectionValues?.subagentCatalog;
      if (Array.isArray(children)) subagentsByParent[id] = children;
    }
    if (snapshot.phase === "ready") {
      for (const id of previousRunning.keys()) if (!byId[id]) { previousRunning.delete(id); stopped.delete(id); }
    }
    return { ...snapshot, byId, subagentsByParent };
  };
}

export function childSessionIdsOf(snapshot: any, sid: string): Set<string> {
  const children = new Set<string>();
  for (const [id, row] of Object.entries(snapshot?.byId ?? {}) as [string, any][]) {
    if (id !== sid && row?.parentId === sid) children.add(id);
  }
  const catalog = snapshot?.subagentsByParent?.[sid];
  const rows = Array.isArray(catalog) ? catalog : (catalog?.entries ?? catalog?.items ?? []);
  if (Array.isArray(rows)) for (const row of rows) {
    const id = row?.sessionId ?? row?.id;
    if (typeof id === "string" && id !== sid) children.add(id);
  }
  return children;
}

export function applicationStatus(snapshot: any, sid: string): AppSessionStatus | undefined {
  if (!snapshot?.byId?.[sid]) return undefined;
  const ids = [sid, ...childSessionIdsOf(snapshot, sid)];
  if (ids.some((id) => snapshot.byId[id]?.pendingInteraction != null)) return "need";
  if (ids.some((id) => snapshot.byId[id]?.running === true)) return "busy";
  if (ids.some((id) => snapshot.byId[id]?.completed === true)) return "done";
  return undefined;
}

export function visibleAppStatus(status: AppSessionStatus | undefined, key: string, seen: Set<string>): AppSessionStatus | undefined {
  if (status !== "done") {
    seen.delete(key);
    return status;
  }
  return seen.has(key) ? undefined : status;
}
