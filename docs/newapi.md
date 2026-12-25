# 按员工接入 New API

适用于 DSH-EE 模型接入页的 **New API** 供应商。本分支基于 DSH-EE v0.8.1，已用 New API v1.0.0-rc.53 验证。新建供应商默认停用。已有普通供应商的行为保持不变，升级不会自动切换已有流量。

## 调用和管理边界

员工继续使用 DSH-EE 登录和企业令牌。DSH-EE 先检查员工状态、模型权限及月度 Token 额度，再根据已认证的员工 ID 选择该供应商下的个人密钥。模型请求发送到 New API 的 `/v1/chat/completions`，其后的渠道、调度与费用由 New API 管理。员工端不需要改主程序、插件或服务地址。

New API 的**用户名**等于 DSH-EE 的数字员工 ID 转为十进制字符串。New API 的**用户 ID**和**模型令牌 ID**取自 New API，各自独立。假设 DSH-EE 的员工 ID 为 `17`，New API 账号的用户名应为 `17`，它的用户 ID 可能为 `103`，模型令牌 ID 可能为 `208`。用户名不要填员工姓名、Casdoor 用户名或 `017`。

- 该方案采用一套 DSH-EE 对应独立的 New API 员工账号空间。多套 DSH-EE 的数字 ID 会重复，不能未经隔离共用同一批账号。
- 本版由管理员显式创建和绑定普通账号。Casdoor 首登仍只创建 DSH-EE 员工，不代建 New API 用户，不在两套系统之间传送员工密码。
- 员工上游账号请用受管的普通账号。不要用管理员或 Root 的面板访问令牌代替员工身份。一个上游账号或令牌在同一供应商内只能归属一名员工。

## 试点步骤

1. 独立测试环境启动本分支服务，确认数据库已执行 `0076_newapi_bindings.sql`。在管理后台打开「模型接入」，新增供应商并选择「New API」。
2. 填服务端可访问的 OpenAI 兼容地址。同机 Linux 上 DSH-EE 使用 host 网络且 New API 端口仅映射到宿主机回环时，可以用 `http://127.0.0.1:3000/v1`。容器使用独立网络时，容器内的回环地址仅指向它自身。跨机器优先使用 HTTPS。地址不能含账号、密码、查询参数或片段。已创建的 New API 实例不能改址或切换为共享供应商。
3. 手动添加一个独立的试点模型名，例如 `employee-pilot`，把它的上游模型名改成 New API 已开放的模型 ID。需要读取目录时，可选填专门用于探测的受限模型密钥。探测只请求 `GET /v1/models`，不会把探测密钥用于员工推理。普通员工的模型白名单仍须包含该试点模型。
4. 在 New API 建立与两名试点员工分别对应的普通账号，设置所需分组、模型和足够的余额。在每个账号下签发各自的推理密钥，记录令牌 ID。按需限制来源 IP、可用模型和过期时间。模型密钥不要发给员工端。DSH-EE 的每月 Token 额度和 New API 的配额点是两种计量方式，不按 1 比 1 复制。
5. 在每个普通账号的面板签发短期访问令牌，限制为 `profile:read`、`api_key:read`、`api_key:reveal`。在可信的管理会话内操作，使用 HTTPS 或同机回环，不通过聊天工具转发访问令牌。
6. 在供应商卡片展开「员工绑定」，选定员工，填写对应的 New API 用户 ID、模型令牌 ID 和该账号的面板访问令牌。服务器依次请求 `GET /api/user/self`、`GET /api/token/{id}` 和 `POST /api/token/{id}/key`。核对身份、归属、可用状态和有效期后，按员工与目标地址加密保存推理密钥。面板访问令牌仅在本次绑定时使用，完成后可立即在 New API 撤销。
7. 绑定完成后手动启用供应商。分别用两名员工发起普通对话和流式对话，在两端核对账号、模型与用量。再用未绑定员工确认请求被拒。推理结果由实际渠道决定。流式中断时两边的估算用量可能有差异。

**同名路由会影响所有员工。** 当一个对外模型有启用的 New API 线路时，仅使用其中优先级数值最小的一条，优先级相同时按供应商 ID 选取。即使同时存在普通供应商，也不会在缺少个人绑定、超额或服务故障时转用共享密钥。首批试点使用独立模型名可避免影响其他员工。停用或删除最后一条同名 New API 线路后，已有普通线路会恢复生效。

## 密钥维护与撤销

- 同一账号换钥时先在 New API 创建新令牌，再在原员工行进行轮换。验证通过后在 New API 撤销旧密钥。验证失败原绑定保持不变。更换上游账号需要先解绑，再核对新账号归属。
- 解绑或禁用 DSH-EE 员工后，本地绑定移除。重新启用员工需重新绑定。已经开始的请求不保证中断。删除供应商会清理其全部本地绑定。
- 本地解绑不会删除远端令牌。离职时还需在 New API 停用普通账号并撤销其旧密钥。若仅在飞书离职且 DSH-EE 尚未收到停用，不能依赖本功能自动阻断原有会话。
- 回退试点时，在控制台停用试点供应商并核对原线路及白名单。保留用量记录。无需修改 DSH 主程序或清空表。

## 管理接口

以下接口要求 `providers.manage` 权限。只通过可信管理端使用，Agent 工具不接收面板访问令牌。

| 方法 | 地址 | 行为 |
|---|---|---|
| GET | `/api/admin/providers/{id}/newapi-bindings` | 查看员工与本地绑定摘要，不返回密钥 |
| PUT | `/api/admin/providers/{id}/newapi-bindings/{userID}` | 校验并绑定或轮换。请求字段为 `new_api_user_id`、`token_id`、`access_token` |
| DELETE | `/api/admin/providers/{id}/newapi-bindings/{userID}` | 移除本地绑定 |

本版沿用 DSH-EE 的 OpenAI 兼容聊天和流式入口。Messages、Responses 的非原生请求复用现有 Chat 转换层。DeepSeek 专有文件、工具及 beta 接口未迁往 New API。若需要原生协议完整能力，应另行验证。

## 开发复核

在独立 MySQL 兼容测试实例配置 `DSH_EE_TEST_DSN`，项目测试会创建和删除随机库。不要使用生产实例。进入 `server` 运行 `go test ./internal/newapi ./internal/store ./internal/api -run 'Test(NewAPI|RouteAgentCoverage|AgentSpecsAreWellFormed)' -count=1`，再单独运行 `go test ./internal/newapi -count=1` 检查全部上游客户端用例。前端在 `web` 运行 `node --test src/lib/newapi.test.ts`、`pnpm exec tsc` 和 `pnpm exec vite build`。
