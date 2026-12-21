# 纸羽 GradeDesk（Go + Wails）

面向教师的本地优先 AI 作业/试卷批改桌面应用，基于上游 [edyeen/GradeDesk](https://github.com/edyeen/GradeDesk)（提交 `cd4caeb` / `v3.0.0-alpha.7`）在 `feat/go-wails-rewrite` 分支使用 **Go + Wails v2** 重构。

目标：**零 Python Sidecar、零 `_internal` 碎片目录、单文件极简打包、支持 Windows / macOS / Linux**。

## 目录结构

```text
GradeDesk/
├── app.go                 # Wails 薄门面（绑定给前端的接口）
├── main.go                # Wails v2 入口（内嵌 frontend/dist）
├── wails.json             # Wails 构建配置
├── go.mod / go.sum        # Go 模块依赖（免 CGO）
├── frontend/              # React 19 + TypeScript + Tailwind v4（Wails Bindings 直连 Go）
├── internal/
│   ├── classroom/         # 班级名单精确/模糊/歧义配对与 UTF-8 BOM 成绩 CSV 导出
│   ├── domain/            # 强类型领域模型（兼容上游 v2 项目快照）
│   ├── grading/           # 并发题组批改流水线、本地规则判分与双模型独立复核仲裁
│   ├── llm/               # 多厂商模型目录、URL 校验、Key 池、预算熔断、缓存与客户端
│   ├── mobile/            # 纯 Go 临时随机路由局域网照片上传服务
│   ├── pdf/               # 纯 Go 矢量套印 PDF、五点校准测试纸与扫描 JPEG 抽取
│   ├── printcal/          # 4/6 参数物理套印校准逆变换与靶点/原纸编号解析
│   ├── store/             # 纯 Go SQLite（modernc.org/sqlite）班级库与原子项目存储
│   ├── subjects/          # 纯数据学科评分规则包（schema=1）校验与内置预设
│   ├── vision/            # 纯 Go 透视拉正、光照均衡、裁边墨迹风险检测与平移配准
│   └── version/           # 单一版本信息源
├── subjects/              # 示例学科规则包 JSON
├── CHANGELOG.md           # 更新日志
├── CONTRIBUTING.md        # 贡献说明
├── SECURITY.md            # 数据与安全说明
└── LICENSE                # GNU AGPL-3.0-only
```

## 快速开始

环境要求：Go 1.25+、Wails CLI v2。

```powershell
# 运行全部单元测试
go test -race ./...

# 构建生产单文件（输出 build/bin/GradeDesk.exe，仅 1 个文件）
wails build -clean
```

## 任务追踪

重构里程碑与任务追踪位于 Plane `enchat` 工作区项目 **`GDESK`**。

## 许可证

项目遵循 [GNU AGPL-3.0-only](LICENSE)。原版 Python/Tauri 代码保留在 `main` 分支与上游 `edyeen/GradeDesk`。
