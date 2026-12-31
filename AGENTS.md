# 项目约定

- [事实] 桌面应用位于 `Edict_Local_Studio/`，使用 Go、Wails v3、Vue 3 和 TypeScript。Go 模块与前端包清单分别位于应用目录和 `frontend/`。
- [事实] 产品需求与技术设计分别见仓库根目录的 `PRD-本地AI研发工作台.md` 和 `DESIGN_DOC-本地AI研发工作台.md`。
- [事实] Go 源码按 `internal/app`、`internal/store` 等现有包分层。UI 通过生成的 Wails bindings 调用应用服务。
- [约定] 变更先对齐 PRD 和设计文档，再遵循现有分层做最小修改。保留工作区中与当前任务无关的修改。
- [约定] 前端改动运行 `npm run build`，工作目录为 `Edict_Local_Studio/frontend/`。Go 改动运行 `go test ./...`，工作目录为 `Edict_Local_Studio/`。命令结果以实际运行情况为准。
- [约定] 用户数据与项目工作区操作需保持本地授权边界。不得在没有明确要求时访问用户真实项目源码、提交或发布变更。

## 推送与打包

- [约定] 用户要求“推送”时，默认授权提交并推送本次源码，同时基于同一提交打包、验证并发布 Windows x64 安装包及 SHA-256 校验文件到 GitHub Releases。用户明确限定范围时按当次要求执行。
- [事实] 仅推送 `main` 不会触发发布。`.github/workflows/windows-preview.yml` 由 `v*.*.*-preview` 标签触发打包、验证和预发布。
- [约定] 发布前核对版本及标签与目标提交一致。完成后核实远端提交和两个发布附件，提供提交链接及安装包下载链接。若部分失败，分别说明源码推送、打包验证和发布状态，不用旧包代替新包。
