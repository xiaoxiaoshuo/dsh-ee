// Modified by xiaoxiaoshuo in the dsh-ee fork, based on hikariming/dsh-ee v0.4.3-preview.

import assert from "node:assert/strict";
import { test } from "node:test";
import { applicationStatus, createSessionSnapshotAdapter, observeSessionSnapshots, visibleAppStatus } from "../src/session-status.js";

function observable<T>(getSnapshot: () => T) {
  const listeners = new Set<() => void>();
  return {
    listeners, getSnapshot,
    subscribe(fn: () => void) { listeners.add(fn); return () => { listeners.delete(fn); }; },
    emit() { for (const fn of listeners) fn(); },
  };
}

test("rc.3 未注入的会话状态不会阻塞首页，延迟挂载、卸载和重新挂载都能更新", () => {
  const list = observable(() => ({ phase: "ready", byId: { a: {} } }));
  let running = true;
  const status = observable(() => new Map([["a", { running }]]));
  const unscoped = new Proxy({}, { get() { throw new Error("cannot get property without inject"); } });
  let attach!: (host: any) => void;
  let dispose!: () => void;
  let unmount!: () => void;
  let current: string | undefined;
  observeSessionSnapshots({
    sessions: { list }, get: () => unscoped,
    effect(fn: Function) { dispose = fn(); },
    inject(keys: string[], fn: typeof attach) {
      assert.deepEqual(keys, ["uiSession", "uiSession.sessionStatus"]);
      attach = fn;
    },
  }, snapshot => { current = applicationStatus(snapshot, "a"); });
  assert.equal(current, undefined);
  const scoped = { uiSession: { sessionStatus: status }, effect(fn: Function) { unmount = fn(); } };
  attach(scoped);
  assert.equal(current, "busy");
  running = false;
  status.emit();
  assert.equal(current, "done");
  unmount();
  assert.equal(status.listeners.size, 0);
  running = true;
  attach(scoped);
  assert.equal(current, "busy");
  assert.equal(status.listeners.size, 1);
  unmount();
  dispose();
  assert.equal(list.listeners.size, 0);
});

test("0.2.2 仍从 uiSession 实例读取并释放会话状态", () => {
  const list = observable(() => ({ phase: "ready", byId: { s: {} } }));
  const sessionStatus = observable(() => new Map([["s", { pendingInteraction: { kind: "ask" } }]]));
  let dispose!: () => void;
  let current: string | undefined;
  observeSessionSnapshots({
    sessions: { list }, get: () => ({ sessionStatus }), effect(fn: Function) { dispose = fn(); },
  }, snapshot => { current = applicationStatus(snapshot, "s"); });
  assert.equal(current, "need");
  assert.equal(sessionStatus.listeners.size, 1);
  dispose();
  assert.equal(list.listeners.size + sessionStatus.listeners.size, 0);
});

test("待决定优先于工作中，子代理待决定也聚合到应用", () => {
  const snapshot = { byId: {
    parent: { running: true, pendingInteraction: { kind: "question" } },
    child: { parentId: "parent", running: true },
  } };
  assert.equal(applicationStatus(snapshot, "parent"), "need");
  const childPending = { byId: { parent: { running: true }, child: { parentId: "parent", pendingInteraction: { kind: "approval" } } } };
  assert.equal(applicationStatus(childPending, "parent"), "need");
});

test("子代理工作中为蓝，本轮结束为灰且不代表成功", () => {
  const busy = { byId: { parent: {}, child: { parentId: "parent", running: true } } };
  assert.equal(applicationStatus(busy, "parent"), "busy");
  const done = { byId: { parent: { completed: true } } };
  assert.equal(applicationStatus(done, "parent"), "done");
  assert.equal(applicationStatus({ byId: {} }, "deleted"), undefined);
});

test("运行到结束产生 done，点开后消失，下次运行可再次出现", () => {
  const adapt = createSessionSnapshotAdapter();
  const seen = new Set<string>();
  let snapshot = adapt({ phase: "ready", byId: { app: { running: true } } });
  assert.equal(visibleAppStatus(applicationStatus(snapshot, "app"), "app", seen), "busy");
  snapshot = adapt({ phase: "ready", byId: { app: { running: false } } });
  assert.equal(visibleAppStatus(applicationStatus(snapshot, "app"), "app", seen), "done");
  seen.add("app");
  assert.equal(visibleAppStatus(applicationStatus(snapshot, "app"), "app", seen), undefined);
  snapshot = adapt({ phase: "ready", byId: { app: { running: true } } });
  assert.equal(visibleAppStatus(applicationStatus(snapshot, "app"), "app", seen), "busy");
  snapshot = adapt({ phase: "ready", byId: { app: { running: false } } });
  assert.equal(visibleAppStatus(applicationStatus(snapshot, "app"), "app", seen), "done");
});
