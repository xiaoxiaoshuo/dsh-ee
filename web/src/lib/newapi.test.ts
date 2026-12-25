import { test } from "node:test";
import assert from "node:assert/strict";
import { newApiBindingInput, newApiEmployeeRows } from "./newapi.ts";

test("绑定按上游和 DSH 员工 ID 匹配，保留已禁用及尚未绑定的员工", () => {
  const employee = { id: 7, username: "user", display_name: "A", disabled: true };
  const unbound = { ...employee, id: 18, username: "user2", disabled: false };
  const binding = { provider_id: 8, user_id: 7, username: "7", new_api_user_id: 18, token_id: 32, updated_at: "" };
  const rows = newApiEmployeeRows(8, [employee, unbound], [binding, { ...binding, provider_id: 9, token_id: 33 }]);
  assert.deepEqual(rows, [{ ...employee, binding }, { ...unbound, binding: undefined }]);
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
