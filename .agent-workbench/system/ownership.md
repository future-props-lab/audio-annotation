# 代码与状态归属

`python/fpl_annotation/business` 拥有 录音标注工坊 业务；`media` 拥有本应用素材与引用账本；`rendering` 拥有确定性处理。`contracts` 与 `runtime` 是迁入本仓库维护的公开契约与基础库，不从其他插件私有实现导入。

`core_access.py` 验证 Core 统一身份；`core_pool.py` 为每个账号保存独立配对；`core_models.py` 通过公开任务和资源协议提供写作与识别；`core_peer.py` 通过可撤销、精确绑定请求和字节摘要的授权交接。思绪外部同步由 Core 管理凭据，本应用保存业务步骤。

运行状态、环境、密钥、构建放 `.runtime/`。临时验收放 `.local/`。新应用不读入旧 FPL 的数据库、文档状态或用户配置。
