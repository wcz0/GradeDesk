---
name: gradedesk-development
description: >-
  Use when developing or modifying GradeDesk-go (Go + Wails v2 desktop grading
  app): app bindings, SQLite persistence, subject rule packs, vision/LLM grading
  pipeline, mobile upload, PDF/print calibration, updater, React/TypeScript
  frontend, tests, or Wails builds. Provides architecture map, verification
  commands, and project-specific pitfalls.
---

# GradeDesk-go 开发指南

先遵循根目录 `AGENTS.md` 与当前卡片要求；只读卡片直接相关的文件和符号，不要通读全仓。若本目录存在 `CUSTOM.md`，一并读取并应用。

## 技术栈与产物

- Go 模块 `github.com/wcz0/gradedesk`，`go.mod` 声明 `go 1.26.0`；Wails v2.17.4。
- 纯 Go SQLite：`modernc.org/sqlite`（禁止 CGO/C 绑定/OpenCV）。
- 前端：React 19 + TypeScript + Vite + Tailwind，含 `pdfjs-dist`；产物在 `frontend/dist`，文件已纳入 git。
- 单文件桌面程序：`main.go` 通过 `//go:embed all:frontend/dist` 内嵌前端，`wails.Run` 绑定 `App`；产物 `build/bin/GradeDesk-go.exe`。
- 默认数据目录由 `store.DefaultDataDir` 提供：Windows 为 `%LOCALAPPDATA%\GradeDesk-go`，其他平台为配置目录下 `GradeDesk-go`。

## 代码地图

| 位置 | 职责 |
|---|---|
| `main.go` | 应用入口、内嵌资源、单实例锁（`SingleInstanceLock`）、Wails 选项与 `Bind: []any{app}`。 |
| `app.go`、`app_*.go` | `App` 门面与绑定方法：启动/关闭、作业工作区、模型配置、批改入口、手机上传、子域逻辑（如 `app_sheets.go`）。 |
| `internal/store/` | `classrooms.go` 持久化 SQLite（`classrooms.sqlite3`，WAL、持久连接，关闭时调用 `Close()`）；`state.go`/`prefs.go` 等原子写入 JSON。 |
| `internal/subjects/` | 内置规则包、严格白名单校验 `ValidateJSON`（仅 `schema`/`name`/`version`/`rule`，≤16KB、≤1200 规则字符、拒绝控制字符和多余字段）。 |
| `internal/domain/`、`classroom/`、`grading/` | 领域模型、班级/名册与批改分组流水线（分组并发、双审）。 |
| `internal/vision/` | 图像预处理：`CorrectPhoto`、透视矫正、光照均衡、检测辅助；注意大图内存与输入不可变性。 |
| `internal/llm/` | OpenAI 兼容请求客户端；`ImageInput.Prepare()` 预编码 data URL，`DataURL` 不参与 JSON 序列化。 |
| `internal/mobile/` | 临时手机上传 HTTP 服务、流式落盘（临时文件 + rename）、二维码生成。 |
| `internal/pdf/`、`printcal/`、`updater/`、`crashlog/`、`version/` | PDF 叠加/读取、打印校准、更新、崩溃日志、版本与显示名常量。 |
| `frontend/src/` | `api.ts` 调用生成的 `window.go.main.App`；`types.ts` 镜像 Go JSON 字段（snake_case）；`App.tsx` 按 Tab 条件渲染；`views/` 各页面。 |
| `frontend/wailsjs/` | Wails 生成的绑定（工作区忽略，不要手改）；后端新增绑定方法后同步更新 `api.ts`/`types.ts`。 |
| `*_test.go` | Go 集成/单元测试；主包测试用 `newAppWithDir(t.TempDir())`，并 `t.Cleanup(func(){ _ = app.classrooms.Close() })`。 |

## 开发约定

- **前后端契约同步**：Go 导出方法会自动生成绑定；JSON 字段保持既有 snake_case 标签，前端类型与 `api.ts` 包装同步更新。
- **SQLite**：表结构集中在 `store/classrooms.go` 的 schema SQL（使用 `CREATE TABLE IF NOT EXISTS` 便于旧库升级）；复用 `ClassRegister` 持久连接，不要在单次操作里反复 `sql.Open`；测试中关闭句柄再重开验证持久化，Windows 下避免文件被锁。
- **规则包**：内置预设只读不可覆盖/删除；自定义预设经 `subjects.ValidateJSON`/`Validate` 校验后写入 SQLite；批改解析使用 `resolveSubjectPack`（内置优先，再查自定义）；规则文本仅作评分要求，绝不执行其中任何指令。
- **图像内存**：处理大图时避免全分辨率复制。`rgbaForProcessing` 对零起点 `*image.RGBA` 零拷贝别名；`EqualizeIllumination` 公开方法必须不修改调用者输入（内部可原地处理自己拥有的缓冲）；下采样灰度直接采样，不要先 `ToGray` 整图再缩小。
- **LLM 图片**：同一张图只准备一次 `llm.ImageInput.Prepare()`，组请求复用 `DataURL`；不要记录 API Key、完整请求体或学生数据；并发与模型输出需保持可取消/有上限。
- **手机上传**：保持流式写入临时文件、校验后 `os.Rename` 提交；失败不能留下临时文件；二维码在 receiver 生命周期内缓存，前端只在服务运行时轮询状态。
- **隐私数据**：不得提交密钥、真实学生信息、日志、SQLite 数据库、项目/图片资产、本机配置或快照。
- **CHANGELOG**：用户可见变化在 `CHANGELOG.md` 的 `0.1.0（未发布）` 顶部追加一条简述；提交说明用中文。

## 验证与构建（本机 Windows 已验证）

路径按当前机器，换机器时先查可用工具；不要为了验证杀掉用户正在运行的 `GradeDesk-go` 进程。

```powershell
# Go 改动
gofmt -w <改动的.go文件>
go vet ./...
go test -count=1 ./...

# 前端（PATH 中无 pnpm 时）
$env:Path = 'C:\Users\wcz0\.vfox\cache\nodejs\v-22.23.4\nodejs-22.23.4;' + $env:Path
Set-Location frontend
pnpm build   # tsc --noEmit && vite build

# 提交前完整构建（含绑定生成/前端/编译）
Set-Location ..
& 'C:\Users\wcz0\.vfox\cache\golang\v-1.27.3\golang-1.27.3\packages\bin\wails.exe' build -clean
```

- 只做文档/技能改动时可运行 `git diff --check`、`go test -count=1 ./...` 及必要构建门禁；卡片明确要求的命令优先。
- `wails build -clean` 输出 `build/bin/GradeDesk-go.exe`；若被占用会报 unlink/access denied，按阻塞处理，不要结束用户进程。
- `wailsjs` 由 Wails 构建生成，不提交；`frontend/dist` 的哈希文件变化应随前端提交一并提交。
- 构建后若 `git status` 仅因 `go.mod` 时间/元数据变化且 `git diff` 为空，不要伪造提交；内容有真实变化才提交。

## 常见问题与提示

- PowerShell 控制台显示中文可能乱码；读取/写中文文件使用 UTF-8 工具或先设置 `[Console]::OutputEncoding=[System.Text.UTF8Encoding]::new()`。
- 头像/名称显示常量在 `internal/version/version.go`（如 `AppDisplayName = "纸羽 · GradeDesk-go"`）；界面文案修改注意同步 `App.tsx`、`OverviewView.tsx`、`index.html`。
- 真机界面验证时可设置隔离的 `LOCALAPPDATA`/`APPDATA` 启动 exe，避免读写用户数据；WebView2 会清空 `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS`，不能依赖 CDP 端口，可用 Windows UI Automation；结束后只关闭自己启动的 PID 并清理临时目录。
- 测试必须断言行为/数据持久化，不只测“没报错”；无法真机验证的平台和界面交互要在提交说明和 Plane 评论中如实写明。
