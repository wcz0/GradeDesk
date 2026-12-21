---
name: gradedesk-release
description: >-
  Use when preparing or publishing a new GradeDesk-go release: bump version
  across version.go, wails.json, and frontend/package.json, finalize
  CHANGELOG.md, update README download links, run verification, push a v* tag
  to trigger .github/workflows/release.yml (Windows/macOS/Linux + SignPath
  optional signing + SHA256SUMS.txt), and verify published assets match the
  in-app updater naming rules.
---

# GradeDesk-go 发版流程

工作目录：`D:\wcz0\projects\gradedesk`。仓库：`wcz0/GradeDesk`（`origin`）。

## 1. 版本号同步检查（必须一致）

发布 `vX.Y.Z`（如 `v0.2.0`）前同步以下位置：
- `internal/version/version.go`：`AppVersion = "X.Y.Z"`（单一代码版本源）
- `wails.json`：`info.productVersion = "X.Y.Z"`（保持 `name`/`outputfilename` 为 `GradeDesk-go`）
- `frontend/package.json`：`version = "X.Y.Z"`
- `CHANGELOG.md`：将 `0.1.0（未发布）` 顶部条目整理到 `## X.Y.Z（YYYY-MM-DD）`
- `README.md`：同步更新「下载最新版本」表中的版本直链（保留 `/releases/latest` 永久链接）

## 2. 发布前本地验证（Windows）

```powershell
go vet ./...
go test -count=1 ./...
$env:Path = 'C:\Users\wcz0\.vfox\cache\nodejs\v-22.23.4\nodejs-22.23.4;' + $env:Path
Push-Location frontend; pnpm build; Pop-Location
& 'C:\Users\wcz0\.vfox\cache\golang\v-1.27.3\golang-1.27.3\packages\bin\wails.exe' build -clean
```

- 检查 `build/bin/` 下仅存在单一 `GradeDesk-go.exe`（若用户进程占用，不要强杀）。
- 确认 `git status` 无多余密钥、`.sqlite3`、日志、图片资产或测试快照。

## 3. 提交与推送 `v*` 标签触发自动发布

```powershell
git add <相关文件>
git commit -m "发布 GradeDesk-go vX.Y.Z"
git push origin main
git tag -a vX.Y.Z -m "发布 纸羽 GradeDesk-go vX.Y.Z"
git push origin vX.Y.Z
```

- 标签不含 `-`（如 `v0.2.0`）会自动标记为 GitHub **Latest Release**；含 `-`（如 `v0.2.0-beta.1`）会标为 **Pre-release**。
- 工作流 `.github/workflows/release.yml` 会并行构建：
  - `GradeDesk-go-X.Y.Z-Windows-x64.exe`（配置 `SIGNPATH_*` Secrets 后自动启用 SignPath Foundation 免费签名）
  - `GradeDesk-go-X.Y.Z-macOS-arm64.zip` & `GradeDesk-go-X.Y.Z-macOS-amd64.zip`
  - `GradeDesk-go-X.Y.Z-Linux-amd64`
  - `SHA256SUMS.txt`

## 4. 发布后核验

```powershell
gh run list -R wcz0/GradeDesk --limit 3
gh release view vX.Y.Z -R wcz0/GradeDesk --json tagName,isDraft,isPrerelease,assets
```

- 核对附件命名满足 `internal/updater/updater.go` 的 `SelectAsset` 匹配规则（含 `Windows-x64.exe`、`macOS-arm64.zip`、`macOS-amd64.zip`、`Linux-amd64`）。
- 确认 `ci.yml` 与 `release.yml` 全部 Job 为绿色；若失败优先看 `gh run view <id> -R wcz0/GradeDesk --log-failed`。
- 若需要，在 Plane `GDESK` 同步发布记录与验证范围（如未在真机 macOS/Linux 上手动打开验收，须如实写明）。
