# 验证与交付

- 按改动选择 `pnpm test`（DSH 插件）、`pnpm test:go`、`pnpm --dir web test` 和构建；接口改动更新提供方契约及生成类型，不手改生成物。说明实际验证与未覆盖部分。
- 本机已有品牌包时用 `pnpm build:local`；通用分发用 `pnpm build`。页面核对编辑、预览与相关导出；插件安装变更另用实际包和隔离 Harness 验证。
- 重要决定更新[决策记录](../verification/legacy-decisions.md)；联合工作区交付先固定本应用提交，再更新总仓库 gitlink。
