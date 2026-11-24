# 验证与交付

接口归提供方，生成类型不得手改；测试使用隔离配置与数据库。使用 pnpm build、pnpm test 与 uv run pytest 按改动验证，真实联动单独记录。未实现部分明确说明。非平凡决定写 docs/decisions.md。显式暂存本次文件，分别提交和推送 main 后更新父仓库 gitlink。
