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

Windows 版请安装到非 C 盘的个人专用目录。数据库、应用配置、缓存、临时文件、备份和导出位于可执行文件旁的 `data` 文件夹。首次启动会复制旧版数据库和加密模型配置，原文件保留。详见仓库首页。
