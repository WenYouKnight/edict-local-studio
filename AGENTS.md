# 项目约定

- [事实] 桌面应用位于 `Edict_Local_Studio/`，使用 Go、Wails v3、Vue 3 和 TypeScript。Go 模块与前端包清单分别位于应用目录和 `frontend/`。
- [事实] 产品需求与技术设计分别见仓库根目录的 `PRD-本地AI研发工作台.md` 和 `DESIGN_DOC-本地AI研发工作台.md`。
- [事实] Go 源码按 `internal/app`、`internal/store` 等现有包分层。UI 通过生成的 Wails bindings 调用应用服务。
- [约定] 变更先对齐 PRD 和设计文档，再遵循现有分层做最小修改。保留工作区中与当前任务无关的修改。
- [约定] 前端改动运行 `npm run build`，工作目录为 `Edict_Local_Studio/frontend/`。Go 改动运行 `go test ./...`，工作目录为 `Edict_Local_Studio/`。命令结果以实际运行情况为准。
- [约定] 用户数据与项目工作区操作需保持本地授权边界。不得在没有明确要求时访问用户真实项目源码、提交或发布变更。
