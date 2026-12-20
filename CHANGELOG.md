# 更新日志

以下记录 `feat/go-wails-rewrite` 分支的 Go + Wails 重构进展。原版历史版本（`v2.0` / `v3.0.0-alpha.7`）见 `main` 分支。

## 3.0.0-alpha.7-go.2（未发布）

- 移除本分支的全部旧版 Python / CustomTkinter / PyWebView2 / Tauri / FastAPI 代码与冗余中文文档，重构为标准 Go + Wails 根目录结构。
- 文档文件名统一英文（`CHANGELOG.md`、`README.md`、`CONTRIBUTING.md`、`SECURITY.md`、`AGENTS.md`）。
- Go 模块路径统一为 `github.com/wcz0/gradedesk`。
- 新增 `internal/llm`：多厂商模型目录、HTTPS/URL 安全校验、多 Key 轮询与 429/5xx 冷却池、请求次数与 Token 预算硬熔断、响应去重缓存与 OpenAI 兼容客户端（关联 `GDESK-4`）。
- 新增 `.github/workflows/ci.yml` 配置 `go test` 与构建检查。

## 3.0.0-alpha.7-go.1

- 基于上游 `edyeen/GradeDesk` 提交 `cd4caeb`（`v3.0.0-alpha.7`）初始化 Wails v2 单文件宿主（`GDESK-1`）。
- 完成 `internal/domain`、`internal/subjects`（`schema=1` 规则包校验，`GDESK-3`）、`internal/printcal`（4/6 参数物理套印逆变换，`GDESK-7`）与 `internal/store`（纯 Go `modernc.org/sqlite` 班级库与原子存储，`GDESK-2`）。
- Windows 11 打包产物 `build/bin/GradeDesk.exe` 仅单一可执行文件（约 15 MB，零 `_internal` / DLL）。
