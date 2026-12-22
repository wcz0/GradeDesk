# 更新日志

以下记录 `feat/go-wails-rewrite` 分支的 Go + Wails 重构进展。原版历史版本（`v2.0` / `v3.0.0-alpha.7`）见 `main` 分支。

## 0.2.0（2026-12-22）

- `frontend/src/api.ts` 绑定签名直接复用 Wails 自动生成的 `frontend/wailsjs/go/main/App` 类型，并在 CI 中新增 `wails generate module` 步骤防止前后端接口漂移（同时修正 `SaveQuestions`/`OverrideVerdict`/`UpdateQuestionAnswerRubric`/`RegradeAfterAnswerChange` 返回类型）。
- 拆分 `app.go`（910 行缩减至 142 行）为 `app_workspace.go`、`app_models_facade.go`、`app_subjects.go`、`app_classroom_facade.go`、`app_system.go` 五个领域门面文件，提升可维护性。
- 新增扫描质量与尺寸异常拦截检测（`vision.CheckScanQuality`，覆盖低分辨率、纸型宽高比偏差、曝光异常与清晰度拉普拉斯方差）。
- 新增按设备+纸型的打印校准档案持久化与防重印确认记录（`printcal.ProfileStore` / `ConfirmPrintJob`）。
- 新增试卷题框模板持久化与复用绑定（`store.TemplateStore`、`ListPaperTemplates` / `SaveCurrentAsTemplate` / `ApplyPaperTemplate` / `DeletePaperTemplate`）。
- 优化 `internal/vision` 热路径（`Rotate90CW` / `ResizeBilinear` / `WarpPerspective`）直访 `Pix` 切片并补充基准测试。
- 自动更新升级为流式下载临时文件并边下边算 SHA-256，支持 `updater:progress` 实时百分比进度推送与 `CancelUpdate` 取消下载。
- 新增统一 `ConfirmDialog` 组件并替换 `HomeView`、`Step3GradingView`、`SubjectsView` 中的全部原生 `window.confirm` 弹窗。
- 局域网手机上传改用 Wails Events（`mobile:upload`）实时推送已接收照片状态，移除前端 3 秒定时轮询。
- 新增卷头隐私遮挡模块（`vision.MaskHeaderPrivacy`）与套印批注样式微调参数（`pdf.MarkStyle` / `ApplyMarkStyle`，支持红勾/红圈缩放、线宽、未作答圈题号与题号 X/Y 偏移）。
- 新增多份扫描件合成空白底图（`vision.BuildCleanCopy`）与独立于设备校准的本批原卷缩印匹配模块（`printcal.BatchReframe` / `EstimateBatchReframe`）。
- 新增个人错题本与针对性回炉练习卷 PDF 导出（`ListStudentWrongRecords` / `ExportStudentErrorBookPDF` / `ExportStudentPracticePDF`），自动按薄弱知识点汇总学生错题并预留答题横线与可选参考答案页。
- 新增本机 SQLite 复核统计库 `review_journal`（`RecordReviewEvent` / `GetReviewJournalStats`）：记录疑点复核、AI 初/复判、教师最终改判、撤销/恢复与坐标偏移修改，仅存本机不自动上传。
- 模型中心支持四工序独立槽位路由（`analyze` / `primary` / `review` / `judge`，密钥同样走系统级加密存储）、分槽位视觉实测与一键从兼容服务商 `/models` 拉取实时可用模型列表（`ListAvailableModels` / `TestStageVision`）。
- `internal/vision` 新增纯 Go 局部印刷定位点校验与二次加密复查（对齐上游 `6834f2c`）：整页校验通过且内点数充足时自动以 `52×22` 加密网格重新拟合进纸形变并独立留出复查，仍缺少定位参照或尺寸异常时继续拦截并列出缺失题 ID。
- PDF 生成器默认启用 `FlateDecode` 内容流压缩，并新增纯 Go TrueType/TTC 中文字体按需子集化嵌入（`Type0`/`CIDFontType2`/`Identity-H`/`ToUnicode`/`FontFile2`，自动递归复合字形并压缩字体流），无系统 TrueType 字体时自动回退标准 `STSong-Light` 引用。
- 补齐现有页面遗漏交互：`ModelsView` 双审复核模型地址/ID/Key 输入框，`ClassroomView` 班级重命名、归档/恢复与已归档筛选，`GradingView` 原生选文件对话框与套印 PDF 打开文件/打开目录，`UploadView` 已收照片一键送入批改队列，`CalibrationView` 校准 PDF 一键打开与定位目录。
- 增强判分精度引擎（纯 Go 独立模块）：补齐单选冲突保护与无风格扣分判定、封闭拼写字面比对（断开词半对、确定错拼直判、双审空格豁免、密集拼写按行聚合）、相邻题墨迹归属冲突拦截、T/F 窄笔画/上行尾笔风险评估与划改二次复读/字形救援规划及结构化校验，并接入批改流水线。
- 第 4 步原卷核对支持随机抽查已自动判分题目（优先划改与 T/F 易混题，可一键跳转原卷与换一批）；支持原地修改标准答案或评分要点后对当前卷或整批作业局部重批（客观题本地零调用重算、主观题仅重批变更题、跳过教师人工改判题），并保留持久化改动与重批历史（`SpotCheckAutoGraded` / `UpdateQuestionAnswerRubric` / `RegradeAfterAnswerChange`）。
- 模型 API Key 升级为系统级加密存储（Windows DPAPI / macOS Keychain / Linux Secret Service），`model-config.json` 不再保存明文密钥；macOS 与 Linux 复用 zlib 压缩、分片存储、写后回读校验、超时探测与残留分片追踪清理，旧版明文配置会在读取时自动静默迁移。
- 班级与花名册支持批量粘贴姓名、去重并显示重复数量，并可用纯 Go excelize 直接导入 Excel/CSV 名单：自动合并多个姓名列并显示去重人数、修复并排名单中姓名右侧学号漏读与错配、保留无学号学生，导入前可预览姓名列与学号归属冲突并二次确认。
- 第 3 步整班批改支持向已批改批次追加补交学生卷：保留原有学生批改结果与打印记录，仅对补交卷执行模板页数与空白识别、卷头配对与并发批改（`AppendLatePapers` / `AutoPairLatePaperHeaders` / `StartLateBatchGrading`）。
- 新增「第 4 步 · 原卷核对」视图（`Step4ReviewView`）：在学生原卷图像上实时叠加红勾/红圈与题号标注，支持缩放与正背面切换、快速切卷、疑点快刷队列（1/2/3/4）、双审两次判定对比、单题撤销/恢复改判及整批 X/Y 偏移微调，预览落点与套印 PDF 同源（`GetReviewState` / `OverridePaperVerdict` / `UndoPaperVerdict` / `RestorePaperVerdict` / `SaveMarkOffset` / `ExportReviewOverlayPDF`）。
- 新增「第 5 步 · 打印与讲评」视图（`Step5PrintView`）：支持按原纸编号（如 1,3-5）选印、正/背面分离与双面长短边交错套印、带原卷底图的电子版 PDF（可叠加红笔批注）、中文字体讲评卷与班级成绩单 PDF，以及将当前卷已核对记录归档到班级学情库。
- 新增「第 3 步 · 整班批改」视图（`Step3GradingView`）：支持整班多份学生卷扫描件（图片 / 扫描版 PDF）连续导入并按正背交替双面拆分、空白页墨迹检测自动排除与废卷手动排除/恢复、卷头批量自动配对并按名单排序、快速/精准/经济批改模式切换，并通过 Wails Events 实时推送后台并发批改进度、支持随时取消（`ImportPaperStack` / `AutoPairPaperHeaders` / `StartBatchGrading` / `CancelGradingTask`）。
- 首页升级为项目管理中心（`HomeView`）：支持新建、打开、另存 `.gradedesk` 项目文件并维护最近项目列表；未保存改动自动保留为本机草稿，重启后可从首页继续上次草稿或重新打开历史项目，并展示当前设备与默认纸型状态卡片。
- 新增「第 2 步 · 题框与答案核对」画布视图（`Step2AnswersView`）：在第 1 步导入的试卷原图上可视化新增、拖拽、缩放、删除题框与批注框（红勾/红圈套印落点），逐题编辑题型、题干、标准答案与评分要点，支持批量确认与 AI 辅助拆题定位（`SaveQuestions` / `AIDraftQuestions`），无须手写 JSON 即可完成整份试卷的题框与答案核对。
- 新增「第 1 步 · 试卷底图」视图（`Step1SetupView`）：支持通过系统原生文件对话框一次多选图片或原生矢量 PDF，导入空白底图、教师参考卷与示范卡；PDF 由前端按需加载的 pdf.js 在本机逐页渲染为位图后回传 Go（无需外部 DLL），支持缩略图预览、单页左右旋转、删除与上下调整顺序，并随当前作业工作区持久化（不改动用户原始文件）。
- 学科规则页支持自定义规则包预设：可通过表单新建/更新或导入 `schema = 1` JSON（严格白名单校验），保存到本地 `classrooms.sqlite3` 的 `subject_presets` 表；内置预设保持只读，自定义预设支持设为当前作业学科、删除并在重启后保留。
- 新增单实例锁：重复启动时唤起已有主窗口，避免同时运行多个进程与多套 WebView2 占用内存。
- 优化图像预处理内存占用：RGBA 快速路径、裁图/灰度化减少整图复制，纸张检测与光照均衡改为直接双线性采样并就地写回，避免全分辨率中间灰度/背景缓冲。
- 模型批改请求对同一张试卷仅编码一次 base64 data URL，并在并发题组与复核请求间复用；手机上传改为流式写临时文件，上传页仅在服务运行时轮询并缓存二维码 Data URL。
- 班级 SQLite 改为复用持久连接并启用 WAL、busy_timeout 与 synchronous=NORMAL，应用退出时关闭连接。
- 对齐 CI 与发布工作流的 Go 版本（`go.mod` 声明 1.26，workflow 由 1.25 同步为 1.26）。
- 界面左上角、窗口标题与概览页项目名统一为 `纸羽 · GradeDesk-go`，与打包应用名保持一致。
- 本机默认数据目录改为 `GradeDesk-go`（Windows `%LOCALAPPDATA%\GradeDesk-go`，macOS/Linux 配置目录同步），避免与旧版原项目共用数据目录互相覆盖。
- 局域网手机临时上传新增二维码生成与扫码展示（纯 Go `skip2/go-qrcode` 离线生成 PNG Data URL，无需外网）。
- 打包应用名统一调整为 `GradeDesk-go`（Windows：`GradeDesk-go.exe`，macOS：`GradeDesk-go.app`，Linux：`GradeDesk-go`），版本号重置为 `0.1.0`，并同步更新 `ci.yml` 与 `release.yml` 发布产物命名。

## 3.0.0-alpha.7-go.9

- 新增自动发布工作流 `.github/workflows/release.yml`：推送 `v*` 标签或手动触发即可自动构建 Windows / macOS（arm64 & amd64）/ Linux 安装包、生成 `SHA256SUMS.txt` 并发布到 GitHub Releases（产物命名与自动更新器完全匹配）。
- 预留 **SignPath Foundation** 开源免费 Windows 代码签名步骤：配置 `SIGNPATH_*` Secrets 后自动启用，未配置前可正常发布未签名包。
- 新增报错捕获与 GitHub Issue 反馈模块 `internal/crashlog`：自动捕获 Go `panic`、前端全局未捕获错误/Promise 异常与 React 渲染崩溃（`ErrorBoundary`），落盘本机 `logs/errors.log`（自动限制 512 KB）。
- 内置自动脱敏（隐藏 `sk-...`、`Bearer` Token、`api_key` 及 Windows/macOS/Linux 用户名路径），支持复制脱敏报告或一键打开预填好的 GitHub Issue 页面（无内嵌 Token、不静默上传）。
- 侧边栏新增 **「报错反馈」** 按钮（带未清空异常计数角标）及 `CrashReportModal` 弹窗。

## 3.0.0-alpha.7-go.8

- 移除冗余文件 `SECURITY.md`（数据与隐私说明已合并至 `README.md`）。
- 新增模型视觉能力检测 `internal/llm/vision_probe.go`：支持内存生成 64×64 纯红 PNG 测试图实测模型识图能力，识别拒绝图片输入、纯文本模型与盲答情况。
- `app.go` 新增 `TestModelVision`，`SaveModelConfig` 拦截已知纯文本主批改模型；「模型设置」页升级为 **「检测连接与视觉能力」** 并默认选中支持视觉的模型。

## 3.0.0-alpha.7-go.7

- 新增检查更新与自动更新模块 `internal/updater`：以 GitHub Releases（`wcz0/GradeDesk`）最新正式发布为版本源，支持语义化版本对比、按系统架构匹配附件（直跑二进制或 `.zip`）、HTTPS 与可选 SHA-256 摘要校验、跨平台自替换重启（Windows 独立替换脚本 + macOS/Linux 原子重命名）。
- 更新重启后自动弹出「本次更新内容」对话框（仅展示一次）。
- 侧边栏左下角新增 **「检查更新」** 按钮，并新增 `UpdateModal` 与 `WhatsNewModal` 弹窗组件。

## 3.0.0-alpha.7-go.6

- 完善 5 步业务闭环：新增本机模型配置与作业工作区持久化（`internal/store/state.go`，0600 权限原子保存）、匿名示范卷与离线试批（`internal/grading/sample.go`）、真实模型批量批改接入（`RunLiveGrading`）、教师快刷改判（支持 `1/2/3/4` 快捷键）与矢量红笔套印 PDF 一键导出（`ExportOverlayPDF`）。
- 新增 **「批改与快刷」** 视图（`frontend/src/views/GradingView.tsx`），并将 **「模型设置」** 升级为可保存、可测连通性、支持快捷套用服务商与预算熔断设置的完整配置页。
- 重写 `README.md` 为面向教师的纯使用说明，移除过多技术实现细节。
- 忽略 Wails 生成的缓存文件 `frontend/package.json.md5`。

## 3.0.0-alpha.7-go.5

- 完成 M4（关联 `GDESK-10`）：搭建模块化 **React 19 + TypeScript + Vite 6 + Tailwind v4** 前端（`frontend/src/views/`），直接通过 Wails Bindings 调用 Go 后端，彻底移除 localhost HTTP 与 Token 握手。
- 包含工作台概览、局域网手机临时采集、学科规则包校验、多厂商模型中心、班级名单与卷头配对/CSV 导出、统一纸张校准与五点校准测试纸导出 6 个视图。
- `app.go` 补充 `SetClassArchived`、`SaveClassStudents`、`ExportGradesCSV`、`CheckDeprecatedModel`、`StartMobileUpload` / `StopMobileUpload` / `GetMobileUploadStatus` 薄门面方法，并新增 `app_test.go` 端到端门面测试；`main.go` 接入 `OnShutdown` 自动优雅停止局域网上传服务。
- 更新 `wails.json` 与 `.github/workflows/ci.yml` 实现前端构建 + 三端测试 + Windows 单文件校验流水线。

## 3.0.0-alpha.7-go.4

- 新增 `internal/grading`（关联 `GDESK-8`）：并发题组批改流水线、单选/判断/拼写本地确定性判分、局部容错 JSON 解码、划改/裁边墨迹风险升级、双模型独立复核仲裁（含“两次均明确判错即使转录不同仍按错题结算”）。
- 新增 `internal/classroom`（关联 `GDESK-9`）：班级名单精准/单字容错/同分歧义识别匹配与 UTF-8 BOM 成绩单 CSV 导出（兼容 Windows Excel）。
- 新增 `internal/mobile`（关联 `GDESK-9`）：纯 Go 临时随机路由局域网上传服务（限定 20 MB/张、512 MB 总量、160 张、64 MP 及真实 JPEG/PNG 头部校验）。
- `app.go` 新增 `MatchRosterHeader` 绑定方法。

## 3.0.0-alpha.7-go.3

- 新增纯 Go 图像处理模块 `internal/vision`（零 OpenCV / 零 CGO，关联 `GDESK-5`）：灰度化、大津法阈值、双线性缩放/旋转/归一化裁图、精确 3×3 单应矩阵与透视拉正、光照阴影均衡、裁边墨迹风险检测（`InkNearCropEdge`）及低分辨率平移配准。
- 新增纯 Go PDF 模块 `internal/pdf`（零外部 DLL/exe，关联 `GDESK-6`）：支持矢量红勾/红圈/红叉套印 PDF（强制 `/PrintScaling /None`、双面翻页偏好与 `Sheet-001` 标签）、五点统一校准测试纸、JPEG 封装电子卷及扫描版 PDF 内嵌 JPEG 抽取。
- `app.go` 新增 `ExportCalibrationSheetPDF` 绑定方法。

## 3.0.0-alpha.7-go.2

- 移除本分支的全部旧版 Python / CustomTkinter / PyWebView2 / Tauri / FastAPI 代码与冗余中文文档，重构为标准 Go + Wails 根目录结构。
- 文档文件名统一英文（`CHANGELOG.md`、`README.md`、`CONTRIBUTING.md`、`SECURITY.md`、`AGENTS.md`）。
- Go 模块路径统一为 `github.com/wcz0/gradedesk`。
- 新增 `internal/llm`：多厂商模型目录、HTTPS/URL 安全校验、多 Key 轮询与 429/5xx 冷却池、请求次数与 Token 预算硬熔断、响应去重缓存与 OpenAI 兼容客户端（关联 `GDESK-4`）。
- 新增 `.github/workflows/ci.yml` 配置 `go test` 与构建检查。

## 3.0.0-alpha.7-go.1

- 基于上游 `edyeen/GradeDesk` 提交 `cd4caeb`（`v3.0.0-alpha.7`）初始化 Wails v2 单文件宿主（`GDESK-1`）。
- 完成 `internal/domain`、`internal/subjects`（`schema=1` 规则包校验，`GDESK-3`）、`internal/printcal`（4/6 参数物理套印逆变换，`GDESK-7`）与 `internal/store`（纯 Go `modernc.org/sqlite` 班级库与原子存储，`GDESK-2`）。
- Windows 11 打包产物 `build/bin/GradeDesk.exe` 仅单一可执行文件（约 15 MB，零 `_internal` / DLL）。
