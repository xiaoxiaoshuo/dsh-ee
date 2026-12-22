# 同步 DSH-EE 上游更新

本仓库从 [hikariming/dsh-ee](https://github.com/hikariming/dsh-ee) 的 `938a229`（`v0.4.3-preview`）开始二次开发。员工端配置、密钥和本地构建产物均不放在仓库里。

| 分支 | 用途 |
| --- | --- |
| `dev/dsh-ee` | 默认开发分支，保留企业定制，接收合并请求 |
| `sync/upstream-main` | 与上游 main 对照，只允许向前更新，请勿在这里提交定制代码 |
| `main` | 保留初始基线，后续可按发布计划从开发分支合入 |

## 检查与合并

在安装了 Git、PowerShell 7 和 GitHub CLI 的电脑上，使用 `xiaoxiaoshuo` 账号登录 GitHub CLI。在仓库根目录运行以下命令，只查看远端开发分支缺少的上游提交。

```powershell
pwsh -NoProfile -File ./scripts/sync-upstream.ps1 -CheckOnly
```

需要合并上游更新时，运行下面的命令。首次运行时脚本会为新克隆添加 `upstream` 远端。已有远端会先校验地址。

```powershell
pwsh -NoProfile -File ./scripts/sync-upstream.ps1
```

脚本按需运行，比较远端分支。有更新时只推送 `sync/upstream-main`，再创建或复用一条以 `dev/dsh-ee` 为目标的 [Pull Request](https://github.com/xiaoxiaoshuo/dsh-ee/pulls)。没有新提交就退出。脚本不会切换本地分支、强推、自动合并或发布版本。

1. 在 GitHub 检查改动，重点看数据库迁移、GitHub 工作流、依赖和与企业定制重叠的文件。合并前先测试。导入时已关闭私有仓库的 Actions，若需要 CI，先检查上游继承的定时任务和发布流程。
2. 选择 **Create a merge commit**，保留上游提交关系。压缩或变基合并会丢失原提交的祖先关系，下一次检查可能重复列出这些提交。
3. 合并完成后，在本地开发分支运行 `git pull --ff-only origin dev/dsh-ee`。本地有独立提交时，请先检查分叉并整合。

## 处理冲突或挑选提交

需要手工解决冲突时，从最新的 `origin/dev/dsh-ee` 新建独立分支，在其中合并 `upstream/main`。保留企业改动，解决冲突并测试后，再从该分支向开发分支提交合并请求。完成后可关闭已被替代的同步请求。

只需要某项修复时，先运行只读检查，再从开发分支新建独立分支，用 `git cherry-pick -x <提交编号>` 挑选所需的普通提交。挑选提交会留下新提交编号，后续完整同步时还需复核重叠改动。
