import type { Model, Provider } from "./api";

type RouteProvider = Pick<Provider, "id" | "name" | "enabled" | "vendor" | "priority">;
type RouteModel = Pick<Model, "id" | "name" | "provider_id" | "enabled" | "display_name" | "upstream_model">;

/** 对齐服务端 ModelCandidates 和 PublicModels。New API 独占对外名称，不能回退到其他密钥。 */
export function effectiveModelRoutes(providers: RouteProvider[], models: RouteModel[]) {
  const byId = new Map(providers.map((p) => [p.id, p]));
  const byName = new Map<string, { m: RouteModel; p: RouteProvider }[]>();
  for (const m of models) {
    const p = byId.get(m.provider_id);
    if (!m.enabled || !p?.enabled) continue;
    const lines = byName.get(m.name) ?? [];
    lines.push({ m, p });
    byName.set(m.name, lines);
  }
  return [...byName]
    .map(([name, lines]) => {
      lines.sort((a, b) => a.p.priority - b.p.priority || a.p.id - b.p.id || a.m.id - b.m.id);
      const exclusive = lines.find(({ p }) => p.vendor === "newapi");
      return { name, lines: exclusive ? [exclusive] : lines };
    })
    .sort((a, b) => a.name.localeCompare(b.name));
}
