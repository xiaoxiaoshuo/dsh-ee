// Modified by xiaoxiaoshuo in the dsh-ee fork, based on hikariming/dsh-ee.

import { test } from "node:test";
import assert from "node:assert/strict";
import {
  canBindNewApiUser, newApiBindingInput, newApiBindingLocked, newApiEmployeeRows,
  newApiJobRuns, newApiReviewKind, type NewApiEmployeeRow,
} from "./newapi.ts";

test("绑定按上游和 DSH 员工 ID 匹配，保留已禁用及尚未绑定的员工", () => {
  const employee = { id: 7, username: "user", display_name: "A", disabled: true };
  const unbound = { ...employee, id: 18, username: "user2", disabled: false };
  const binding = { provider_id: 8, user_id: 7, username: "7", new_api_user_id: 18, token_id: 32, updated_at: "" };
  const rows = newApiEmployeeRows(8, [employee, unbound], [binding, { ...binding, provider_id: 9, token_id: 33 }]);
  assert.deepEqual(rows, [{ ...employee, binding, lifecycle: undefined }, { ...unbound, binding: undefined, lifecycle: undefined }]);
  assert.equal(newApiBindingLocked(rows[1]), false);
});

test("托管账号本地解绑后仍显示托管状态，未获复核授权时只有 active 允许手工绑定", () => {
  const user = { id: 7, username: "employee", display_name: "", disabled: false };
  for (const state of ["provisioning", "active", "disabling", "disabled"] as const) {
    const job = { user_id: 7, state, attempts: 0, updated_at: "" };
    const [row, manual] = newApiEmployeeRows(8, [user, { ...user, id: 9 }], [], [job]);
    assert.equal(row.lifecycle, job);
    assert.equal(row.binding, undefined);
    assert.equal(newApiBindingLocked(row), state !== "active");
    assert.equal(canBindNewApiUser(row), state === "active");
    assert.equal(manual.lifecycle, undefined);
  }
});

test("仅允许已启用员工在服务端明确授权后复核同名冲突或复职账号", () => {
  const user = { id: 7, username: "employee", display_name: "", disabled: false };
  const job = { user_id: 7, attempts: 1, updated_at: "", manual_review: true };
  for (const state of ["provisioning", "disabled"] as const) {
    const lifecycle = { ...job, state, last_error: state === "provisioning" ? "identity" as const : undefined };
    const row = { ...user, lifecycle };
    assert.equal(newApiReviewKind(row), state === "disabled" ? "returning" : "sameName");
    assert.equal(canBindNewApiUser(row), true);
    assert.equal(canBindNewApiUser({ ...row, disabled: true }), false);
    assert.equal(canBindNewApiUser({ ...user, lifecycle: { ...lifecycle, manual_review: false } }), false);
  }
  const blocked: NewApiEmployeeRow = { ...user, lifecycle: { ...job, state: "provisioning", last_error: "token" } };
  assert.equal(canBindNewApiUser(blocked), false);
  assert.equal(canBindNewApiUser({ ...user, lifecycle: { ...job, state: "disabling" } }), false);
});

test("上游停用时暂停开通，远端停用仍重试。未配置自动管理时不承诺重试", () => {
  const job = { user_id: 7, state: "disabling" as const, attempts: 1, last_error: "verification" as const, updated_at: "" };
  assert.equal(newApiJobRuns(job, true, false), true);
  assert.equal(newApiJobRuns(job, false, true), false);
  assert.equal(newApiJobRuns({ ...job, state: "provisioning" }, true, false), false);
  assert.equal(newApiJobRuns({ ...job, state: "provisioning" }, true, true), true);
});

test("仅提交 New API 用户 ID、令牌 ID 和面板令牌，拒绝无效或失真的数字", () => {
  const form = new FormData();
  form.set("new_api_user_id", " 18 ");
  form.set("token_id", "32");
  form.set("access_token", " fake-test-value ");
  form.set("username", "ignored");
  assert.deepEqual(newApiBindingInput(form), { new_api_user_id: 18, token_id: 32, access_token: "fake-test-value" });
  form.set("access_token", "  ");
  assert.equal(newApiBindingInput(form), undefined);
  form.set("access_token", "fake-test-value");
  for (const name of ["new_api_user_id", "token_id"]) {
    for (const value of ["", "0", "-1", "1.2", "1e3", "0x10", "9007199254740993"]) {
      form.set(name, value);
      assert.equal(newApiBindingInput(form), undefined);
    }
    form.set(name, "12");
  }
});
