# Edict Local Studio 开发说明

本目录包含 Wails 桌面应用源码。产品需求与技术决策请查看仓库根目录的 PRD 和设计文档。

## 本地运行

需要 Go 1.26、Node.js、npm 和 Windows WebView2。

```powershell
cd frontend
npm install
npm run build
cd ..
go run .
```

应用数据默认位于当前用户配置目录下的 `Edict Local Studio` 文件夹。当前已支持项目资料管理、归档与恢复，多种 Markdown 文档模板、历史版本恢复为新修订和导出，需求规格版本确认，任务规格绑定和重新绑定追溯，任务看板、工作记录和周报导出。Codex 执行、项目文件授权、备份迁移和安装包仍未完成。
