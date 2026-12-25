import type { NewApiBinding, NewApiEmployee } from "./api";

export interface NewApiEmployeeRow extends NewApiEmployee {
  binding?: NewApiBinding;
}

export function newApiEmployeeRows(providerId: number, users: NewApiEmployee[], bindings: NewApiBinding[]): NewApiEmployeeRow[] {
  const byUser = new Map(bindings.filter((b) => b.provider_id === providerId).map((b) => [b.user_id, b]));
  return users.map((user) => ({ ...user, binding: byUser.get(user.id) }));
}

/** 用户 ID 和令牌 ID 必须能按数字无损传给 API。 */
export function newApiBindingInput(form: FormData) {
  function read(name: string) {
    const value = form.get(name);
    return typeof value === "string" ? value.trim() : "";
  }
  function id(name: string) {
    const raw = read(name);
    const value = Number(raw);
    return /^\d+$/.test(raw) && Number.isSafeInteger(value) && value > 0 ? value : undefined;
  }
  const new_api_user_id = id("new_api_user_id");
  const token_id = id("token_id");
  const access_token = read("access_token");
  if (!new_api_user_id || !token_id || !access_token) return;
  return { new_api_user_id, token_id, access_token };
}
