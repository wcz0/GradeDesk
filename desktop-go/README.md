# GradeDesk Go + Wails 重构版（`desktop-go/`）

基于上游 `edyeen/GradeDesk` 提交 `cd4caeb`（`v3.0.0-alpha.7`）开发，目标是以 **纯 Go 核心 + Wails v2 单一可执行文件** 替代原有的 Python/FastAPI sidecar 与 PyInstaller `_internal` 臃肿打包。

## 当前进度（M1）

- **单文件打包**：`wails build -clean` 仅输出单个 `build/bin/GradeDesk.exe`（约 15 MB，零 DLL、零 Python 运行时、零 `_internal`）。
- **`internal/domain`**：强类型领域模型，兼容上游 `version = 2` 项目快照与未知扩展字段。
- **`internal/subjects`**：完整迁移 `core/subjects.py` 纯数据规则包校验（`schema = 1`、16 KB 限制、白名单字段、拒绝控制字符与脚本）。
- **`internal/printcal`**：完整迁移 `core/print_calibration.py` 4/6 参数物理套印逆变换及 `paper_setup.py` 原纸编号解析/靶点计算。
- **`internal/store`**：基于 `modernc.org/sqlite`（免 CGO）实现与上游 `classrooms.sqlite3` 完全兼容的班级存储、乐观锁更新、原子项目快照与本机偏好配置。

## 开发与验证

```powershell
cd desktop-go
go test -v ./...
wails build -clean
```

任务追踪见 Plane `enchat` 工作区项目 `GDESK`（`GDESK-1` ~ `GDESK-10`）。

## 未验证范围

- 仅在 Windows 11 (`windows/amd64`) 上通过离线单元测试与 Wails 构建；macOS / Linux 跨平台构建及真机界面/打印验收尚未执行。
