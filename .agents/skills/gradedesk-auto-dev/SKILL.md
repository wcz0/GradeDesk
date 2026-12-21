---
name: gradedesk-auto-dev
description: >-
  Use for scheduled or manual auto-development runs on the GradeDesk GDESK Plane
  board: verify a clean workspace, pick and claim one Todo card by priority,
  implement with the gradedesk-development guide, run verification, commit in
  Chinese, and move the card to 待验证. Covers the project UUID, plane.mjs
  commands, state flow, and blocker rules.
---

# GradeDesk-go 自动开发流程

工作目录：`D:\wcz0\projects\gradedesk`。先读仓库 `AGENTS.md` 与 `gradedesk-development` 技能（同目录 `../gradedesk-development/SKILL.md`）；只查当前卡片相关文件，不生成计划文档或临时报告，不重复安装依赖。

## Plane 看板

- 项目：GDESK，完整 UUID `881684b8-152e-4c99-bc1e-e5a2b888ac29`（必须传完整 UUID，slug 可能 404）。
- 助手：`D:/wcz0/projects/enchat-repos/scripts/plane/plane.mjs`（node 执行）。
- 常用状态：`Backlog`、`Todo`、`In Progress`、`待验证`、`Done`、`Cancelled`。
- 对应状态 ID（直接调用 API 时用）：
  - Backlog `8e26b1ac-7e1b-4e52-8d02-8c6667ae43a7`
  - Todo `b1137339-d30e-4d77-b357-2e044f7a93eb`
  - In Progress `d2e5c85d-55a8-495b-8848-003bb960ff51`
  - 待验证 `36fdf85f-8144-463a-bbd9-ca76ea9f8414`
  - Done `690e16e3-cecd-4320-8aee-99d4ca208ca1`
  - Cancelled `ad4f920b-6798-4bb8-a18a-39f0dc465ffc`

常用命令：

```powershell
node D:/wcz0/projects/enchat-repos/scripts/plane/plane.mjs list --project=881684b8-152e-4c99-bc1e-e5a2b888ac29
node D:/wcz0/projects/enchat-repos/scripts/plane/plane.mjs state 26 "In Progress" --project=881684b8-152e-4c99-bc1e-e5a2b888ac29
node D:/wcz0/projects/enchat-repos/scripts/plane/plane.mjs comment 26 "开始处理：..." --project=881684b8-152e-4c99-bc1e-e5a2b888ac29
```

`comment` 参数是文本/HTML 片段；状态名用引号包裹中文时注意 PowerShell 编码。只操作卡片本身，不删除/重建卡片。

## 单轮流程

1. **检查环境**：`git status --short --branch` 必须干净（main 分支无未提交改动）。不干净或构建被用户进程占用：不要覆盖/清理用户改动，不要杀进程，直接结束或记录阻塞。
2. **选一张卡**：列出 Todo 卡片，按优先级 `urgent > high > medium > low`，同优先级编号小者优先；没有 Todo 卡片则本轮不改仓库直接结束。不要重做已有 In Progress 的卡片（除非其评论明确要求继续/接管）。
3. **认领**：把选中的卡片改为 `In Progress`，并评论“开始处理：卡片标题/计划摘要”。每轮只处理这一张。
4. **实现**：遵循卡片标题、描述、验收标准、标签以及 `AGENTS.md`/`gradedesk-development`；优先复用现有 helper、类型和构建产物，最小完整改动；用户可见变化写入 `CHANGELOG.md` 顶部 `0.1.0（未发布）`。
5. **验证**：按改动类型执行最小门禁：`gofmt`、`go vet ./...`、`go test -count=1 ./...`；前端改动加 `pnpm build`；提交前执行 `wails build -clean`（路径见 `AGENTS.md`/开发技能）。不重复跑同一验证。
6. **提交**：只暂存并提交本卡片相关文件，中文 commit message，不提交密钥/学生信息/日志/数据库/快照/半成品。
7. **交付**：给卡片评论改动摘要、验证命令与结果、平台验证范围（未真机验证的界面/平台如实写明）；把卡片改为 `待验证`，**不要改为 Done**（由用户验收）。
8. **阻塞**：无法完成或验证失败时，在卡片评论写清原因/已尝试步骤，保留 `In Progress`，不提交半成品；继续给出简短中文结果说明。

## 提醒

- 自动模型可能遇到 429 Free usage limit 或 ECONNRESET：若发生在修改代码前，本轮直接结束并说明，不要留下半成品。
- `git status` 若仅 `go.mod` 因构建产生无内容差异，按开发技能提示处理；有真实改动才提交。
- 不因自动任务清理其他目录、worktree 或用户运行中的 `GradeDesk-go`；临时验证只关闭自己启动的 PID。
