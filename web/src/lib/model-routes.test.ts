import { test } from "node:test";
import assert from "node:assert/strict";
import { effectiveModelRoutes } from "./model-routes.ts";

function provider(id: number, priority: number, vendor = "newapi") {
  return { id, priority, vendor, name: vendor + id, enabled: true };
}

function model(id: number, provider_id: number, name = "chat") {
  return { id, provider_id, name, enabled: true, display_name: "model-" + id, upstream_model: "upstream-" + provider_id };
}

test("New API 独占同名模型，普通上游数值更小也不参与，其他对外名称不受影响", () => {
  const providers = [provider(1, 1, "openai"), provider(2, 100), provider(3, 50)];
  const models = [model(1, 1), model(2, 2), model(3, 3), model(4, 1, "other")];
  const routes = effectiveModelRoutes(providers, models);
  assert.deepEqual(routes, [
    { name: "chat", lines: [{ m: models[2], p: providers[2] }] },
    { name: "other", lines: [{ m: models[3], p: providers[0] }] },
  ]);
});

test("多条 New API 同优先级取最小上游 ID，再按模型 ID 排序", () => {
  const providers = [provider(3, 10), provider(2, 10)];
  const models = [model(1, 3), model(3, 2), model(2, 2)];
  assert.deepEqual(effectiveModelRoutes(providers, models)[0].lines, [{ m: models[2], p: providers[1] }]);
});

test("未启用 New API 模型或上游时，保留普通上游按优先级和 ID 的完整回退顺序", () => {
  const providers = [provider(3, 5, "custom"), provider(1, 5, "openai"), provider(2, 1, "deepseek"),
    { ...provider(4, 1), enabled: false }, provider(5, 1)];
  const models = [model(3, 3), model(1, 1), model(2, 2), model(4, 4), { ...model(5, 5), enabled: false }, model(6, 6, "missing")];
  const routes = effectiveModelRoutes(providers, models);
  assert.deepEqual(routes.map(({ name, lines }) => [name, lines.map(({ p }) => p.id)]), [["chat", [2, 1, 3]]]);
});
