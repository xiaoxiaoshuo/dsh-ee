# 用 Casdoor 应用列表打开 DSH-EE

员工先登录 Casdoor，再从应用列表打开 DSH-EE。DSH-EE 仍负责核验身份、开通账号和判断访问权限。这里沿用[员工首次登录开通](../casdoor-staff.md)的服务端配置，主程序和接入插件都无需改动。

下文以 Casdoor `v4.38.0`、DSH-EE `v0.6.2`、两个独立的 HTTPS 域名和 Nginx 为例。先核对服务端点、会话 Cookie 名称和实际反向代理位置。直接访问后端端口不会经过这里的两个新增入口。

## 员工路径

1. 打开 `https://sso.example.org/staff`。员工在自己的组织完成登录，已有该组织会话时回到 `/apps`。
2. 在 Casdoor 的「企业应用」分组中点击「DSH-EE 数字员工」。
3. DSH-EE 通过 `/sso/casdoor` 发起一次新的授权码流程，核验员工组织、已绑定的飞书身份和在职状态，随后打开 DSH-EE 自己的 `/apps`。首次开通及后续登录按现有员工策略执行。

Casdoor 的 `/apps` 按当前组织列出可访问的企业系统。DSH-EE 的 `/apps` 列出该员工可见的专家和业务应用。两个地址属于不同域名。内置管理员身份不会获得员工身份。建议管理和办公分别使用两个浏览器个人资料。

## 员工端设备授权

从 v0.7.1 起，在设备确认页或接入页点击企业统一登录按钮，DSH-EE 会先尝试使用当前浏览器的 Casdoor 员工会话。首次登录或会话过期时，会自动进入一次交互登录。完成验证后，页面会回到原来的接入步骤，无需另配代理规则。

如果浏览器里登录了其他人，点「使用其他企业账号」。确认页会显示账号、设备和确认码，三者都正确再点「授权」。取消登录或拒绝授权后，系统不会自动重试。确认码过期时，从 DSH 企业账号面板重新发起登录。

员工首次安装请在 DSH-EE 打开 `/get-started`，按「全新的 DSH」操作。已有插件的员工需要在对应的 Web 或桌面实例更新插件，才能使用确认卡上的浏览器按钮。已打开「企业」侧栏的旧插件用户可以在同一个浏览器访问 `/device`，手动输入侧栏显示的设备确认码。

## 安装与回退

1. 先备份两个站点的 HTTPS 配置和员工组织内将要修改的应用。保留已验证的管理员登录方式。不要复制数据库中的应用密钥到前端或文档。
2. 把 [Casdoor 配置片段](casdoor.nginx.conf.example) 放到身份服务的 HTTPS `server` 中。将 `/login/staff` 中的 `staff` 替换为实际组织名，保留左侧员工入口 `location = /staff`。示例把首次、无会话访问 `/apps` 的人引到员工登录页。若还要给客户等其他群体保留原来的匿名入口，仅使用第一段 `/staff` 规则。在员工入口以外保留各组织原登录页。
3. 把 [DSH-EE 配置片段](dsh-ee.nginx.conf.example) 放到 DSH-EE 的 HTTPS `server` 中，把两处 `sso.example.org` 替换为实际 Casdoor 域名。两个片段中的地址和端口应与现有代理一致。示例中的 `127.0.0.1:8000` 是 Casdoor，`127.0.0.1:8080` 是 DSH-EE。使用 `nginx -t` 验证后平滑加载。
4. 编辑员工组织中原有的 DSH-EE 应用。只修改展示字段、首页和自动登录开关。沿用现有应用标识、密钥、授权码模式、证书、飞书提供商、回调和授权范围。

| 设置 | 示例值 |
| --- | --- |
| 显示名称 | DSH-EE 数字员工 |
| 分组、排序 | 企业应用，10 |
| 首页 | `https://ee.example.org/sso/casdoor` |
| 图标 | `https://ee.example.org/favicon.svg` |
| 回调 | `https://ee.example.org/api/auth/oidc/callback`，保持原值 |
| 应用级自动登录 | 关闭 `enableAutoSignin` |

5. 验收后保存站点配置及回退副本。撤销时先还原卡片首页和相关展示字段，再移除新增的精确匹配规则并验证、平滑加载。保留现有员工账号、审计和身份绑定。若站点有其他新变更，只回退本次片段。

## 为什么单独设置门户入口

Casdoor 的卡片按 [应用首页](https://github.com/casdoor/casdoor/blob/v4.38.0/web/src/pages/AppListPage.tsx#L61-L72)打开业务系统。直接填回调会缺少由 DSH-EE 发起的登录状态。此处固定跳转到 DSH-EE 原有登录起点并固定目标为 `/apps`，忽略卡片自动附加的参数。仅在返回的授权地址匹配指定的 Casdoor 域名和路径时，[代理的 Location 改写](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_redirect)才加入 [OIDC 的 `prompt=none`](https://openid.net/specs/openid-connect-core-1_0.html#AuthRequest)。原始授权码流程中的 state、nonce、PKCE 和回调都保留，常规登录仍能交互验证。

在这个版本的联合部署中，应用级自动登录可能尝试用内置管理员身份完成员工授权，DSH-EE 会因组织不匹配拒绝。关闭该开关后，门户使用 Casdoor 的[现有会话与组织校验](https://github.com/casdoor/casdoor/blob/v4.38.0/web/src/pages/auth/LoginPage.tsx#L1203-L1235)。没有合适的会话时可能返回 `login_required`。让员工从 `/staff` 重新登录，勿把内置账号绑定为员工或跳过飞书校验。

## 验收

使用 Python 3 运行匿名检查。脚本检查门户、普通登录和设备确认，并用自己的临时登录状态模拟 Casdoor 返回 `login_required`，验证重新登录只发起一次。脚本不向身份提供方提交账号，不申请或批准设备，不输出授权地址、登录参数或 Cookie。

```sh
python3 deploy/casdoor-portal/verify.py --casdoor https://sso.example.org --dsh-ee https://ee.example.org --org staff
```

随后用独立的浏览器个人资料验收。

- 在没有 Casdoor 会话的窗口打开设备确认链接。点击统一登录，完成验证后应回到同一个确认码。分别测试授权和拒绝，只有授权的设备能领取凭证。
- 再用已登录门户的员工窗口打开新设备链接，核对复用的账号。测试「使用其他企业账号」，确认切换后的设备只关联所选员工。
- 在员工窗口退出 DSH-EE，保留 Casdoor 会话。点卡片后应回到原员工账号，审计新增一次成功登录且没有新增身份绑定。
- 在内置管理员窗口验证员工卡片的可见范围。内置管理员直接访问门户专用地址时不得变成员工。原有的 DSH-EE 登录按钮仍能唤起正常的身份验证。
- 用两名权限不同的员工分别查看共享和专属资源。核对列表和详情接口，再检查其中一人退出和启用应用时，另一人的状态不变。
- 更换 Casdoor 版本、修改会话策略或调整登录回调后重跑检查。退出 DSH-EE 不会同时退出 Casdoor。在共享设备上还需退出 Casdoor，并按企业要求结束飞书会话。
