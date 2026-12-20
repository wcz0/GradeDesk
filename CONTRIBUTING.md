# 贡献指南

本分支（`feat/go-wails-rewrite`）基于上游 `edyeen/GradeDesk` 提交 `cd4caeb`（`v3.0.0-alpha.7`）进行 Go + Wails 重构。

- 单次提交聚焦一个明确问题，提交标题、说明与 `CHANGELOG.md` 统一使用中文，技术标识与文件名保留英文。
- 禁止引入 CGO 强依赖（如 OpenCV/SQLite C 绑定），确保单一可执行文件打包与三端交叉编译能力。
- 禁止提交 API 密钥、学生真实信息、项目快照、`.sqlite3`、日志或本机配置。
- 规则包（`subjects/*.gradedesk-subject.json`）仅描述纯数据评分偏好，禁止包含脚本、联网地址或外部操作指令。
- 提交前请运行 `go test ./...` 与 `wails build -clean` 并写明测试结果与未验证平台。
