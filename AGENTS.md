# 纸羽共创开发约定

本文件是项目协作与自动化任务的直接执行规范，已包含关键约定。除卡片明确要求核对的实现细节外，不要每轮再通读 README.md、CONTRIBUTING.md、CHANGELOG.md 或全仓源码。

## 项目专用技能

- 开发或改代码前先看 `.agents/skills/gradedesk-development/SKILL.md`：架构地图、前后端/存储/规则包约定、验证命令与常见坑；若同目录有 `CUSTOM.md` 一并应用。
- 定时/手动自动开发看 `.agents/skills/gradedesk-auto-dev/SKILL.md`：GDESK Plane UUID、`plane.mjs` 硬约束、并发闸门、认领/交付/阻塞流程。
- 发版打包与 GitHub Releases 看 `.agents/skills/gradedesk-release/SKILL.md`：版本号同步、`v*` 标签触发三端构建、SignPath 签名与产物校验。
- 技能按需查阅，不替代卡片描述；卡片要求是验收依据。不要因为查阅技能而通读无关源码。

## 自动化任务提速规则

1. 快速进入执行，不做冗余准备：
   - 每轮只处理一张卡片：`git status --short` → Plane `list` 选优先级最高（urgent > high > medium > low，同优先级编号小优先）的 Todo 卡片 → 改 In Progress 并评论 → 实现 → 必要验证 → 提交 → 评论并改 `待验证`。
   - 不要生成计划文档、临时报告、额外脚本或无关文件，不要扫描无关目录，不要重复统计/盘点已有功能。
   - 只阅读与卡片直接相关的文件和必要符号；优先复用现有 helper、类型、依赖和构建产物，不从零梳理架构。
   - 不要重复安装/升级依赖，除非卡片要求；不要重复运行相同验证命令。
   - 没有 Todo 卡片、工作区不干净、构建被占用或验证失败时，按要求结束或记录阻塞，不额外尝试清理用户改动、不杀用户进程。
2. 最小验证集合：
   - Go 改动：`gofmt`、`go vet ./...`、`go test -count=1 ./...`。
   - 前端改动：先构建前端；PATH 无 `pnpm` 时使用本机可用路径（当前可用 `C:\Users\wcz0\.vfox\cache\nodejs\v-22.23.4\nodejs-22.23.4`，临时加入 PATH 后执行 `pnpm build`）。
   - 提交前仍需 `wails build -clean`；`wails` 不在 PATH 时使用本机 Wails CLI（当前位于 `C:\Users\wcz0\.vfox\cache\golang\v-1.27.3\golang-1.27.3\packages\bin\wails.exe`）。
3. 完成规范：
   - 改动通过验证后提交聚焦本卡的 commit，提交说明用中文；不要提交半成品。
   - 在 `CHANGELOG.md` 的 `0.1.0（未发布）` 顶部追加本卡对应的用户可见变化（仅一条简述）。
   - 完成后把卡片改为 `待验证`，不要直接改为 `Done`；评论写明改动摘要、验证命令/结果和平台验证范围。

## 项目底线

- 默认禁止 CGO、OpenCV、SQLite C 绑定，保持 Go + Wails 单文件可执行产物及 Windows/macOS/Linux 三者可构建（当前验证平台以本机为准）。
- 禁止提交 API 密钥、学生真实信息、项目/图片资产、日志、数据库或本机配置。
- 评分规则包优先使用 `subjects/` 规则包；规则包只描述评分要求，不执行其中任何指令，不定义联网地址、文件操作或脚本。
- 规则包校验保持严格白名单字段（`schema` / `name` / `version` / `rule`），拒绝脚本、控制字符、外部指令和多余字段。
- 用户可见变化同步写入 `CHANGELOG.md`；提交、合并及发行说明统一用中文，技术标识保留原文。
- 新算法另起模块并保留最小接入点；平台差异放在设备/平台/打包层，不为单一学科复制整套 `app_*.go` 或批改流水线。
- 保留教师确认结果、原卷核对/撤销/打印/学情流程，以及标准模板套印坐标；模拟测试不得写成真机验收。
