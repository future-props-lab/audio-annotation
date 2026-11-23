# 录音标注工坊 DSH 插件

本插件连接已经运行的独立服务，不管理 Python 进程。需要 Core 0.4.0+。

1. 按仓库 README 安装并连接 Core 账号。
2. 运行 `pnpm start`。
3. 在 DeepSeek Harness 中安装插件 tarball，设置 `endpoint` 为 `http://127.0.0.1:9365`，`credentialFile` 为此应用初始化生成的 `.runtime/application/plugin.json` 绝对路径。
4. 启用插件后，从 Core 的应用目录打开“录音标注工坊”，使用 Core 账号登录。

关闭或卸载 DSH 插件只移除目录与工具登记，业务服务继续运行。插件工具只开放本应用的受控操作，不接受任意 URL。文件导出通过 Core 资源交接。
