# 变更记录

记录 `SPEC.md` 和权威文档基线的变化；任务级细节见 `TASK.md` 与 `tasks/`。

## 2026-12-24

- CI 门禁扩展到目标分支为 `main` 的 Pull Request（此前仅 `develop`），并新增 `Frontend Build` job（Node 20，`frontend/` 下 `npm ci` + `npm run build`）；`push` 触发保持仅 `develop`。合入 `main` 后 CD 仍部署 staging；`main` 未启用分支保护。
- 记录 T-004：将上述 CI 门禁与分支基线回填到 `SPEC.md`、`TASK.md` 与任务证据。

## 2026-12-16

- 向量存储通过 `rag.VectorStore` 访问；Qdrant 是唯一/默认实现，Milvus SDK、适配器、配置与 Compose 服务（含 etcd、milvus-minio）已移除。
- Qdrant 直接使用 Eino 官方 indexer/retriever；采用 Dense cosine，每用户 Collection，支持按 source 删除与用户数据删除。
- 更新 `vector_store` 配置与环境变量示例；默认 Compose 启动 Qdrant。历史 Milvus 数据不会自动迁移，升级后必须重新导入知识源。
- 修复 Qdrant 整数 Metadata 过滤、TLS 强制、写入可见性、幂等删除、Embedding 配置缓存失效与跨用户锁；向量库初始化失败降级为 RAG 不可用而不终止应用。
- Compose 内部 Qdrant 默认无 API Key；Collection 按 Embedding 配置与维度版本化，完整入库与删除协调，可选维度改为实际探测，reimport 明确报告不可用，并淘汰旧组件缓存。

## 2026-12-14

- 采用 `Flandern1211/ai-dev-framework`（来源提交 `c2cf5aa09317a5a4be2ada0d788613a8ce9dfe51`）的权威文档结构。
- 新增项目专属 `AGENTS.md`、`SPEC.md`、`TASK.md`、`project-conventions.md`。
- 新增 `docs/PRD.md` 和 `docs/openapi.yaml`，分别作为产品意图与 API 机器可读契约的权威入口。
- 集成分支调整为 `wzw/develop`；所有任务、治理和基线分支统一使用 `wzw/` 前缀。
- 删除本地 `main` 分支；未修改远程分支，未执行推送。
