---
name: gradedesk-auto-dev
description: >-
  Use for scheduled or manual auto-development runs on the GradeDesk GDESK It's a Plan
  board (via itsaplan MCP): acquire a PowerShell-safe gate slot, verify a clean workspace,
  enforce 开发中 limits, pick and atomically claim one 待开发 card, implement with
  gradedesk-development, verify, commit in Chinese, and move the card to 待验收.
---

# GradeDesk-go 自动开发流程

工作目录：`D:\wcz0\projects\gradedesk`。开发规范见根目录 `AGENTS.md` 与 `../gradedesk-development/SKILL.md`（若同目录有 `CUSTOM.md` 一并应用）。只查当前卡片直接相关文件，不生成计划文档或临时报告，不重复安装依赖。

## 第 -1 步：避开 DeepSeek 高峰期（北京时间）

工作日（周一至周五，不含法定节假日）`09:00–12:00` 与 `14:00–18:00`（UTC `01:00–04:00` / `06:00–10:00`）为 2× 高峰时段。若误在该时段触发，立即输出 `SKIP_PEAK` 并退出，不要读源码、不要调 `itsaplan` MCP、不要抢闸门：

```powershell
$now = [System.TimeZoneInfo]::ConvertTimeBySystemTimeZoneId((Get-Date), 'China Standard Time')
$h = $now.Hour
if (($now.DayOfWeek -notin 'Saturday','Sunday') -and (($h -ge 9 -and $h -lt 12) -or ($h -ge 14 -and $h -lt 18))) {
  Write-Output "SKIP_PEAK $($now.ToString('yyyy-MM-dd HH:mm'))"; exit 0
}
```

## 并发模式与闸门（关键）

- **`MAX_CONCURRENT = 3`**（同时最多 3 路开发线程、最多 3 张卡处于 `开发中`，每轮每路只认领 1 张卡）。
- 多路并发时，每路必须使用独立 **`git worktree`**（例如 `D:/wcz0/projects/gradedesk-wt-<token>` 独立分支）完成开发与验证，再串行合并回主工作区 `main` 并执行发布构建，避免互相触发 `git status` 不干净、`CHANGELOG.md` 冲突以及 `wails build -clean` 互相删除 `build/bin/GradeDesk-go.exe`。
- **Windows PowerShell 5.1 禁忌**：`rm` 是 `Remove-Item` 别名，**没有 `-r` 参数**。清理/归还名额统一使用 `.NET` `[System.IO.Directory]::Delete($p, $true)`。

抢占与清理模板（PowerShell）：

```powershell
$root = 'D:/wcz0/projects/gradedesk/.git/gradedesk-auto-dev-gate'
$max  = 3
try {
  New-Item -ItemType Directory -Path $root -Force -ErrorAction Stop | Out-Null
  # 清理超过 180 分钟的僵死名额
  Get-ChildItem -LiteralPath $root -Directory -ErrorAction SilentlyContinue |
    Where-Object { ((Get-Date) - $_.CreationTime).TotalMinutes -gt 180 } |
    ForEach-Object { [System.IO.Directory]::Delete($_.FullName, $true) }
  $slot = $null
  foreach ($i in 1..$max) {
    $p = Join-Path $root "slot-$i"
    try {
      New-Item -ItemType Directory -Path $p -ErrorAction Stop | Out-Null
      $slot = $p; break
    } catch {}
  }
  if ($null -eq $slot) { Write-Output "GATE_BUSY used=$max max=$max"; exit 0 }
  Write-Output ("GATE_OK token=" + (Split-Path $slot -Leaf))
} catch {
  Write-Output ("GATE_ERROR " + $_.Exception.Message); exit 1
}
```

退出前归还（无论成功/失败/放弃，都必须执行）：

```powershell
$p = 'D:/wcz0/projects/gradedesk/.git/gradedesk-auto-dev-gate/<token>'
if (Test-Path -LiteralPath $p) { [System.IO.Directory]::Delete($p, $true) }
```

## It's a Plan 看板（`itsaplan` MCP）

- **唯一入口**：直接调用 **`itsaplan` MCP**（不再使用 Plane 与 `scripts/plane/plane.mjs`）。
- ⚠️ **重要参数约定**：`list_issues` / `get_project` / `create_issue` 传 `projectKey: "GDESK"`；`get_issue` / `update_issue` / `add_comment` / `list_issue_activity` 必须传数字 **`issueId`**（即 `list_issues` 返回的 `id` 字段），不是 `"GDESK-12"` 字符串。
- **目标项目**：`GDESK`（`id=5`，`GradeDesk Go Wails 重构`）
- **6 列状态 ID**：
  - `待开发`（`backlog`）：`columnId = 21`
  - `开发中`（`started`）：`columnId = 23`
  - `待验收`（`started`）：`columnId = 22`
  - `已阻塞`（技术熔断 / 需人工拍板，**严禁认领**）：`columnId = 29`
  - `已完成`（`completed`）：`columnId = 24`
  - `已取消`（`canceled`）：`columnId = 25`
- **Label ID**：`bug` = `6`

常用调用：
- `list_issues(projectKey:"GDESK", columnId:23, limit:500, view:"compact")`（查 `开发中`）
- `list_issues(projectKey:"GDESK", columnId:21, sort:"priority", dir:"asc", limit:500, view:"compact")`（查 `待开发`）
- `update_issue(issueId:<num>, columnId:<id>)`（改状态列）
- `add_comment(issueId:<num>, body:"[CLAIM] token=slot-N 开始处理：...")`
- `list_issue_activity(issueId:<num>, filter:"comments", order:"asc", limit:100)`（查评论与复核认领）

只操作卡片本身，不删除或重建卡片。

## 单轮流程

1. **检查闸门与工作区**：拿到 `GATE_OK` 后运行 `git status --short --branch`（必须干净）。工作区不干净时不要覆盖/清理用户改动，直接归还名额并结束。
2. **检查 `开发中` 数量**：调用 `list_issues(projectKey:"GDESK", columnId:23, limit:500, view:"compact")`；若已有数量 `>= 3`（`MAX_CONCURRENT`），本轮直接归还名额并回复 `AT_LIMIT` 结束。不要重做已有 `开发中` 卡片（除非其评论明确要求继续/接管）。
3. **选卡与原子认领**：调用 `list_issues(projectKey:"GDESK", columnId:21, sort:"priority", dir:"asc", limit:500, view:"compact")`（严禁认领 `已阻塞` `29`），按 `urgent > high > medium > low`、同优先级编号小优先选 1 张；无 `待开发` 卡则回复 `NO_TASK` 结束。
   - 若历史评论含 `[QA_REJECT]`，必须先逐条核对打回意见中的 `文件:行号` 与复现证据，严禁忽略打回结论；
   - 调用 `update_issue(issueId:<num>, columnId:23)` 移至 `开发中` 并写评论 `[CLAIM] token=<token> 开始处理：...`；
   - **立即复核** `list_issue_activity(issueId:<num>, filter:"comments", order:"asc", limit:100)`：若存在更早的其他 `token` 认领，立即放弃并换下一张卡。
4. **实现**：按卡片验收标准与 `gradedesk-development` 做最小完整改动；用户可见变化写入 `CHANGELOG.md` 顶部 `0.1.0（未发布）`（仅一条简述）。
5. **验证**：Go 改动跑 `gofmt`、`go vet ./...`、`go test -count=1 ./...`；前端改动跑 `pnpm build`；提交前跑 `wails build -clean`。
   - 若 `wails build -clean` 因用户正在运行 `GradeDesk-go.exe` 报 `Access is denied`，**不要杀用户进程**；改用 `wails build` 验证编译通过，并在提交说明/评论中如实注明未执行 `-clean`。
   - **提交前对抗式 `git diff` 6 项自查**（必读直接上下游调用链）：验收标准对齐 / 超时并发与资源释放 / 错误不吞没与死分支 / 安全与脱敏（无学生信息与密钥入仓） / 单测真测失败与边界（反假测试） / 变更洁净。
6. **提交**：只暂存本卡相关文件，中文 commit message，不提交密钥/学生信息/日志/数据库/快照/半成品。
7. **交付**：调用 `add_comment` 写入改动摘要、commit SHA、验证命令与结果、`QA_FOCUS`（1~3 个高风险验收靶点）及平台验证范围（未真机验证的界面/平台如实写明），再 `update_issue(issueId:<num>, columnId:22)` 把卡片移至 `待验收`（**不要改为 `已完成`**）。
8. **阻塞 / 需拍板**：失败或无法完成时，评论 `[BLOCKED]` 原因与已尝试步骤并移至 `已阻塞`（`columnId=29`）；需求歧义则标 `[NEED_DECISION]` 移至 `已阻塞`，不提交半成品。

## 提醒

- 遇到 `429 Free usage limit` 或 `ECONNRESET`：若在修改代码前发生，直接归还名额结束。
- `git status` 若仅因构建导致 `go.mod` 时间戳变化且 `git diff` 为空，不要空提交。
- 结束前务必归还闸门名额。
