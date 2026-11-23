# AGENTS.md

本仓库拥有录音标注工坊独立服务、界面及 DSH 插件。开始先读 README、docs/decisions.md、docs/migration.md 并检查状态。按用户要求在 main 交付。

不得依赖外部 FPL 源码、其他应用私有实现或数据库。保留 CAS、授权、幂等、取消与未知结果核对。正式配置、环境、构建与状态放忽略的 .runtime；临时验收放忽略的 .local。不得提交凭据或个人角色资源。

接口归提供方，生成类型不得手改；测试使用隔离配置与数据库。使用 pnpm build、pnpm test 与 uv run pytest 按改动验证，真实联动单独记录。未实现部分明确说明。非平凡决定写 docs/decisions.md。显式暂存本次文件，分别提交和推送 main 后更新父仓库 gitlink。
