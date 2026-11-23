# 录音标注工坊

独立 Python 服务、原 FPL 界面与 DeepSeek Harness 连接插件。默认端口 9365，分支 main。

当前正在迁入；完整功能验收尚未完成，请勿部署为正式服务。

依赖 Node.js 22+、pnpm、uv、FFmpeg。安装：`pnpm setup`；构建：`pnpm build`；测试：`pnpm test` 和 `uv run pytest`。正式状态位于 `.runtime/`，旧 FPL 状态不自动导入。

服务与 DSH 插件分别构建，关闭 DSH 不停止服务。身份统一由 Core 提供。来源记录见 docs/source-extraction.json 与 docs/web-extraction.json。
