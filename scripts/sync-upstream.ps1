#Requires -Version 7.0
# Fetch only named branches. Nothing in this script checks out or edits development files.
[CmdletBinding()]
param([switch]$CheckOnly)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$base = 'dev/dsh-ee'
$head = 'sync/upstream-main'
$sourceUrl = 'https://github.com/hikariming/dsh-ee.git'
function Invoke-CheckedGit {
    & git -C $root @args
    if ($LASTEXITCODE -ne 0) { throw "Git failed ($LASTEXITCODE)." }
}
function Invoke-CheckedHub {
    & gh @args
    if ($LASTEXITCODE -ne 0) { throw "GitHub CLI failed ($LASTEXITCODE)." }
}
function Test-InHistory([string]$Earlier, [string]$Later) {
    & git -C $root merge-base --is-ancestor $Earlier $Later
    if ($LASTEXITCODE -gt 1) { throw 'Cannot determine Git ancestry.' }
    return $LASTEXITCODE -eq 0
}
$repository = 'xiaoxiaoshuo/dsh-ee'
$allowed = @("https://github.com/$repository.git","https://github.com/$repository","git@github.com:$repository.git")
$pushUrls = @(Invoke-CheckedGit remote get-url --push --all origin)
if ($allowed -notcontains (Invoke-CheckedGit remote get-url origin) -or
    $pushUrls.Count -ne 1 -or $allowed -notcontains $pushUrls[0]) {
    throw "Expected one private origin for $repository. Check git remote -v."
}
if (@(Invoke-CheckedGit remote) -notcontains 'upstream') {
    Invoke-CheckedGit remote add upstream $sourceUrl
    Invoke-CheckedGit remote set-url --push upstream 'disabled://upstream-readonly'
}
if ((Invoke-CheckedGit remote get-url upstream) -ne $sourceUrl) {
    throw 'Check the upstream remote URL.'
}
Invoke-CheckedGit fetch --no-tags --no-recurse-submodules upstream 'refs/heads/main:refs/remotes/upstream/main'
Invoke-CheckedGit fetch --no-tags --no-recurse-submodules origin "refs/heads/${base}:refs/remotes/origin/$base"
$tip = Invoke-CheckedGit rev-parse 'refs/remotes/upstream/main'
$target = Invoke-CheckedGit rev-parse "refs/remotes/origin/$base"
$null = Invoke-CheckedGit merge-base $target $tip
if (Test-InHistory $tip $target) {
    Write-Output "$repository $base already contains upstream/main $tip."
    return
}
$count = Invoke-CheckedGit rev-list --count "$target..$tip"
Write-Output "$count new upstream commit(s) for $repository $base."
Invoke-CheckedGit log --first-parent --oneline -n 12 "$target..$tip"
if ($CheckOnly) { return }
$account = Invoke-CheckedHub api user --jq '.login' --hostname github.com
if ($account -ne $repository.Split('/')[0]) { throw 'Check the current gh account before pushing.' }
$private = Invoke-CheckedHub api "repos/$repository" --hostname github.com --jq '.private'
if ($private -ne 'true') { throw 'Destination must be private.' }
$current = Invoke-CheckedHub pr list --repo "github.com/$repository" --state open --base $base --head $head --json url --jq '.[0].url // empty'
# A normal push rejects divergent history. Never force push or merge into the working branch.
Invoke-CheckedGit push --no-follow-tags origin "${tip}:refs/heads/$head"
if ($current) {
    Write-Output "Updated existing pull request: $current"
    return
}
$body = @"
上游 [hikariming/dsh-ee](https://github.com/hikariming/dsh-ee) 的 main 分支有更新。

请检查本次变更，特别是数据库迁移、接入插件、依赖和 GitHub Actions 工作流。确认兼容后使用 **Create a merge commit**，以便保留上游提交历史。若有冲突，请在独立的整合分支解决，保留同步分支的上游历史。
"@
Invoke-CheckedHub pr create --repo "github.com/$repository" --base $base --head $head --title '同步 DSH-EE 上游 main 分支' --body $body
