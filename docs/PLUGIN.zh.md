# 录音标注工坊 DSH 插件

本插件默认随开关启动和正常停止本机独立服务。需要 Core 0.5.0+。

1. 按仓库 README 安装并连接 Core 账号。
2. 运行 `pnpm start`。
3. 在 DeepSeek Harness 中安装插件 tarball，设置 `endpoint` 为 `http://127.0.0.1:9365`，`credentialFile` 为此应用初始化生成的 `.runtime/application/plugin.json` 绝对路径。
4. 启用插件后，从 Core 的应用目录打开“录音标注工坊”，使用 Core 账号登录。

关闭或卸载插件会注销登记并正常停止本服务；业务数据保留。插件工具只开放本应用的受控操作，不接受任意 URL。文件导出通过 Core 资源交接。


## 插件开关与本机服务（0.5）

按用户选择，启用插件会调用所属应用公开启动器，等待就绪后登记；关闭、卸载或退出 Harness 会正常停止该服务，保留项目、账号、配对与任务回执，不自动重提结果未知的付费调用。Core 关闭时先等待依赖工坊停止，再停止自身。

本机安装包保存路径型服务安装描述，不包含解释器、账号或密钥。其他机器请先安装并 setup 独立服务，在插件参数 serviceDirectory 指定正式服务目录。manageService 默认 true；显式设为 false 可保留只连接、服务常驻模式。统一存储下自动定位本应用 plugin.json，原 credentialFile 仍兼容。启动失败会报告原因与安装目录 .runtime/plugin-lifecycle 私有日志；迁移停写期间拒绝从插件启动。
