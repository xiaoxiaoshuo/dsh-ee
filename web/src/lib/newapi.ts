// Modified by xiaoxiaoshuo in the dsh-ee fork, based on hikariming/dsh-ee.

import type { NewApiBinding, NewApiEmployee, NewApiLifecycle } from "./api";

export interface NewApiEmployeeRow extends NewApiEmployee {
  binding?: NewApiBinding;
  lifecycle?: NewApiLifecycle;
}

export function newApiEmployeeRows(
  providerId: number, users: NewApiEmployee[], bindings: NewApiBinding[], lifecycle: NewApiLifecycle[] = [],
): NewApiEmployeeRow[] {
  const byUser = new Map(bindings.filter((b) => b.provider_id === providerId).map((b) => [b.user_id, b]));
  const jobs = new Map(lifecycle.map((job) => [job.user_id, job]));
  return users.map((user) => ({ ...user, binding: byUser.get(user.id), lifecycle: jobs.get(user.id) }));
}

/** 解绑只移除本地密钥。托管状态独立保留，远端停用也可能仍在等待确认。 */
export function newApiBindingLocked({ lifecycle }: NewApiEmployeeRow) {
  return !!lifecycle && lifecycle.state !== "active";
}

/** 只有服务端确认可复核时才允许补绑。复核不授予轮换或解绑权限。 */
export function newApiReviewKind({ lifecycle, disabled, binding }: NewApiEmployeeRow) {
  if (disabled || binding || lifecycle?.manual_review !== true) return;
  if (lifecycle.state === "disabled") return "returning";
  if (lifecycle.state === "provisioning" && lifecycle.last_error === "identity") return "sameName";
}

export function canBindNewApiUser(user: NewApiEmployeeRow) {
  return !user.disabled && (!newApiBindingLocked(user) || !!newApiReviewKind(user));
}

/** 上游停用时仍要处理远端停用，开通任务则等待重新启用。 */
export function newApiJobRuns(job: NewApiLifecycle, automatic: boolean, enabled: boolean) {
  return automatic && (job.state === "disabling" || (job.state === "provisioning" && enabled));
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
