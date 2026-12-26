# Casdoor 员工首次登录开通

若员工先登录 Casdoor，再从应用列表进入 DSH-EE，完成下方身份配置后参见[应用门户配置与验收](casdoor-portal/README.md)。

启用后，DSH-EE 使用 Casdoor 的授权码流程。每次网页登录都向飞书查询该员工的在职状态。首次登录时建立普通员工账号，之后按同一用户 ID 登录。此功能只改 DSH-EE 服务端和网页，无需更换 DSH 主程序或接入插件。

## 员工首次接入

在 DSH 企业账号面板点「登录」，打开本次的浏览器确认页，选择企业统一登录。首次登录或会话过期时，按提示完成飞书验证。已有 Casdoor 员工会话时可以直接继续。需要换人时选择「使用其他企业账号」。登录后请核对本人账号、设备和确认码，再点「授权」。

若确认码已过期，请回到 DSH 重新发起登录。新员工开通账号后，如页面提示尚未分配模型额度，请联系管理员分配额度。

## 配置

1. 使用独立的 Casdoor 员工组织和应用，启用授权码模式、PKCE 和普通 JWT。只登记本企业的 `https://<主机>/api/auth/oidc/callback`。签发方、授权、令牌和公钥端点应同源。要求经过签名验证的 ID Token 包含 `owner`、`sub`、`tokenType=id-token` 和已绑定的飞书 `lark`。
2. 员工应用只允许指定飞书提供商。若允许新员工在 Casdoor 第一次登录时注册，开启应用注册和该飞书提供商注册，禁用自助注册与访客登录，将提供商 `bindingRule` 明确设为 `[]`。不自动按邮箱或电话合并，限制飞书应用可见范围。其他组织的应用独立配置。
3. 使用与 Casdoor 飞书提供商相同的应用 ID 和密钥。通讯录权限需能返回本人姓名、用户标识、在职状态和部门列表。非根部门还需要读取对应部门名称及状态。飞书跨应用的 open_id 不通用。
4. 将配置保存为仅服务身份可读的 UTF-8 JSON，置于源码目录和网站静态目录之外。不要提交真实凭据。

```json
{
  "issuer": "https://sso.example.org",
  "organization": "staff",
  "name": "员工统一登录",
  "clientId": "<员工应用客户端 ID>",
  "clientSecret": "<员工应用密钥>",
  "feishuAppId": "<飞书应用 ID>",
  "feishuAppSecret": "<飞书应用密钥>",
  "autoCreate": true
}
```

在现有 Compose 服务中合并以下字段，保留原有网络、数据卷与环境变量。将示例域名替换为实际域名。

```yaml
services:
  dsh-ee:
    environment:
      DSH_EE_PUBLIC_URL: https://ee.example.org
      DSH_EE_COOKIE_SECURE: "true"
      DSH_EE_CASDOOR_STAFF_FILE: /run/secrets/casdoor-staff.json
    volumes:
      - ./staff-secrets/staff.json:/run/secrets/casdoor-staff.json:ro
```

重新创建容器并检查 `/readyz`、`/api/auth/methods`。后者应显示 `oidc.casdoorManaged=true`。先核实本地应急管理员能登录。管理后台的「登录方式」显示只读状态，原先存储的 OIDC 配置不改写，托管期间原生飞书和钉钉登录及相关目录同步不生效。LDAP、本地登录独立保留。

## 安全与验收

- 首次开通只授予 member 角色，并使用「管理后台 → 额度分配 → 新员工默认月额度」。初始为每人每月 100 万 token，设为 0 后需单独分配。用户姓名、部门来自飞书。根部门不授予额外部门范围。登录时刷新资料并保留角色和额度。
- 复用 user_identities，事务内同时绑定签发方与主体、飞书应用与 open_id。任一绑定冲突、同名本地账号、冻结、离职、状态不全或通讯录不可用均拒绝。只凭姓名无法判定同一个人，旧人员账号需单独核实迁移。此模式不运行批量同步。
- 测试应包括单人首次登录、重复登录、并发登录、禁用和越权访问。按审计详情中 via 为 casdoor 的记录核对 oidc.bind 和 auth.login。多次登录同一人应只有一次绑定。
- 只停止新开通时把配置中的 autoCreate 改为 false 后重新创建容器。已绑定员工仍需通过在职核验。可另行启用[飞书离职事件](../docs/casdoor-offboarding.md)和 [New API 账号托管](../docs/newapi.md)。没有订阅离职事件或事件未能送达时，要在 DSH-EE 手动停用员工，并核实远端停用结果。单靠登录时的在职核验无法收回旧会话。
- 回退前核对旧登录配置是否仍适用，关注旧入口的自动建号规则。移除上述文件挂载与环境变量并重新创建容器可恢复原登录配置。需要时恢复 Casdoor 员工应用原配置。保留已开通账号和审计记录，避免直接覆盖业务数据库。
