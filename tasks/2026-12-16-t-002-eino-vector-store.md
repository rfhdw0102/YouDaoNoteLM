# T-002：Eino 可插拔向量存储

- Linear：FLA-27
- 分支：`wzw/refactor/claude/t-002-eino-vector-store`
- Base：`4871975262479c48c7d7e13c7d944af4ad02880e`（最新 `origin/wzw/develop`，fetch 成功）
- Merge target：`wzw/develop`
- 档位：完整（跨模块、公共架构边界、SPEC 变更）
- 状态：历史记录，已被 T-003 取代；T-003 起 Qdrant 为唯一/默认向量库，Milvus 实现与运行时已移除，历史数据需重新导入
- 详细计划：`.plan/T-002.md`（任务分支记录，合并后转写）

## AC 与验收映射

| AC | 验收 | 证据 |
| --- | --- | --- |
| AC-01 | 业务层不直接依赖 Milvus SDK，统一通过 VectorStore 契约 | 代码依赖检查、工厂测试 |
| AC-02 | T-002 时新增 Qdrant 与配置选择（T-003 起仅 Qdrant，默认 Qdrant） | 工厂测试、配置测试、示例 |
| AC-03 | Qdrant 使用官方 Eino indexer/retriever，不实现向量算法 | import 与 go.mod 证据 |
| AC-04 | 每用户 Collection、source 删除、用户删除、Metadata/ID 兼容 | Qdrant 适配单元测试 |
| AC-05 | Qdrant Dense-only 与历史 Milvus Hybrid 能力差异明确 | SPEC、README、CHANGELOG |
| AC-06 | 配置、Compose、README、SPEC、CHANGELOG 同步 | 文件 diff、Compose 静态检查 |
| AC-07 | 无外部服务测试覆盖选择、适配、删除、失败路径 | `go test ./...` |
| AC-08 | 必需验证、本地提交、不推送/合并/部署 | 命令结果与提交 SHA |

## 实现记录

- 新增 `rag.VectorStore` 薄接口与 `NewVectorStore` 工厂；T-002 时空 backend 默认 Milvus、未知值 fail-fast（T-003 起仅 Qdrant，空 backend 默认 Qdrant）。
- `internal/rag/eino_indexer.go` 在 T-002 中保留 Milvus Dense HNSW + BM25 Function + RRF Hybrid（该文件及 Milvus 实现已在 T-003 删除）。
- `internal/rag/eino_qdrant.go` 直接使用官方 Qdrant indexer/retriever；每用户 `user_<id>_chunks` Collection，cosine Dense-only。
- Qdrant 点 ID 由 user/source/parent/child 确定性映射为 UUID；Metadata JSON 规范化并注入 user_id，检索时展开官方组件的 `metadata` 子对象。
- source 删除使用 `metadata.source_id + metadata.user_id` 双条件；用户删除先检查 Collection，再删除并清理缓存。
- 业务入库服务仅依赖 `VectorStore`；RAG 检索 wrapper 不引用后端 SDK。
- 新增 `vector_store.backend` 与 `vector_store.qdrant` 配置，支持 `VECTOR_STORE_BACKEND`、`QDRANT_HOST`、`QDRANT_PORT`、`QDRANT_API_KEY`。
- T-002 中 Qdrant 使用 Compose `qdrant` profile；T-003 起 Qdrant 默认启用，Milvus/etcd/milvus-minio 服务与卷已删除。
- 官方依赖版本：indexer/retriever `v0.0.0-20261130133737-03db0f5c5bdf`，go-client `v1.15.2`。

## AC 证据索引

- AC-01/02：`internal/rag/vector_store.go`、`internal/rag/vector_store_test.go` 的 `TestNewVectorStoreSelection`、`pkg/config/vector_store_test.go`。
- AC-03：`go.mod` 与 `internal/rag/eino_qdrant.go` import；无自实现向量算法。
- AC-04：`TestPrepareDocumentsQdrantIDAndMetadata`、`TestQdrantRetrieveFlattensMetadata`、`TestQdrantDeleteSourceAndUser`、`TestQdrantFilterUsesNestedSourceIDs`、删除失败与缺失 Collection 测试。
- AC-05：`SPEC.md` 第 3 节、`README.md` 向量存储选择、`CHANGELOG.md`。
- AC-06：两份示例 YAML、`.env.example`、`docker-compose.yml` 与文档。
- AC-07：全部新增测试使用 fake indexer/retriever 与函数注入，无外部服务。
- AC-08：下列命令与本地提交；未执行 push/merge/deploy。

## 独立审查修复（2026-12-16）

| 发现 | 级别 | 修复 | 回归测试 |
| --- | --- | --- | --- |
| 1 Metadata 数字变 Double，Integer 过滤/删除失配 | High | ID 字段规范化为 int64，官方 payload 保持 IntegerValue | `TestPrepareDocumentsQdrantIDAndIntegerPayload` 实际调用 `qdrant.NewValueMap` 检查四种 ID payload |
| 2 无 TLS，远程 API Key 可能明文 | High | 新增 `use_tls`/`QDRANT_USE_TLS`，配置与工厂双层拒绝远程 API Key + 明文 | `TestVectorStoreConfigValidation`、`TestNewVectorStoreSelection` |
| 3 初始化失败导致全应用 Fatal | High | 失败时注入 unavailable store/retriever，仅 RAG 返回错误，移除非 RAG Fatal | `TestUnavailableVectorStoreAndRetrieverReturnErrors` |
| 4 Upsert 异步导致提前 ready | Medium | Store 返回前按全部文档 ID 读取确认可见，失败则入库失败重试 | `TestQdrantStoreRequiresVisiblePoints` |
| 5 Collection 不存在按 source 删除失败 | Medium | 删除前检查，缺失 Collection 幂等成功 | `TestQdrantDeleteMissingCollectionIsIdempotentAndClearsCache` |
| 6 缓存忽略 Embedding 配置/维度 | Medium | 缓存键包含用户、配置内容哈希、维度；应用生成不含明文密钥的哈希身份 | `TestQdrantComponentCacheIncludesEmbeddingIdentityAndDimension`、`TestEmbeddingSpecIdentityTracksConfigAndDimension` |
| 7 缺失 Collection 清理不清缓存 | Low | 幂等返回前清理该用户缓存；Drop 使用每用户锁避免并发重建 | `TestQdrantDeleteMissingCollectionIsIdempotentAndClearsCache` |
| 8 全局 mutex 覆盖网络调用 | Low | 全局锁仅访问 map，网络创建使用每用户锁 | `TestQdrantPerUserLockDoesNotHoldGlobalMapLock` |

## 复审修复（N1-N6，2026-12-16）

| 发现 | 级别 | 修复 | 回归测试 |
| --- | --- | --- | --- |
| N1 Compose 内部 API Key 被 TLS 拒绝 | High | Compose 不注入 API Key，依赖容器网络隔离；远程 API Key 仍强制 TLS，不增加 hostname 白名单 | `TestDockerExampleInternalQdrantStartsWithoutAPIKey` 使用真实 docker 示例与空 API Key 启动配置 |
| N2 Drop/Delete 与完整入库竞态 | High | `LockUserContext` 覆盖 IngestSingle 后续完整临界区，Store 通过上下文复用锁；Drop/Delete 与入库互斥 | `TestQdrantIngestAndDropAreSerializedAcrossFullCriticalSection`、`TestQdrantIngestReusesFullIngestionUserLock` |
| N3 Embedding 变更混用向量空间 | High | Collection 按 identity+dimension 版本化；source 删除与用户删除覆盖全部版本；用户删除重置向量化状态供 reindex | `TestCollectionVersionIsolatedByEmbeddingIdentityAndDimension`、`TestQdrantDropAndSourceDeleteCoverAllCollectionVersions` |
| N4 可选 Dimensions 被拒绝 | Medium | 缺省维度通过 Embedder 实际输出探测并按用户配置缓存 | `TestQdrantNilDimensionResolvedFromEmbedderAndCached` |
| N5 不可用时 reimport 假成功 | Medium | 初始化失败保留 nil ingestion service，reimport 返回未初始化错误 | `TestReimportReturnsErrorWhenIngestionUnavailable` |
| N6 组件缓存无限增长 | Medium | 新配置组件插入时淘汰该用户旧 indexer/retriever，维度缓存同样仅保留当前 identity | `TestQdrantEvictsOldComponentsAfterRepeatedConfigChanges` |

## 终审修复（N7，2026-12-16）

- 收紧 Collection 归属判断：仅接受旧版精确名 `user_<id>_chunks` 或严格版本名 `^user_<id>_chunks_[0-9a-f]{12}_[1-9][0-9]*$`；版本名统一补零为 12 位十六进制。
- Qdrant 的 `DropUserCollection` 与 `DeleteBySourceID` 复用该判断，不再按宽泛前缀匹配；T-002 的 Milvus 实现已在 T-003 删除。
- 负向测试覆盖 `user_7_chunks_archive`、`user_7_chunks_x` 及其他用户 ID，并断言 Drop/Delete 不会触碰这些 Collection。
- 验证：变更 Go 文件 gofmt；`go vet ./...`、`go test -count=1 ./...`、`go build -o server ./cmd/server`、Compose 静态检查、`git diff --check` 均通过。

## 缺口

| 类型 | 项目 | 原因 | 影响 | 开发可以做什么 | 阻塞后续 |
| --- | --- | --- | --- | --- | --- |
| 🔴 未测试 | 真实 Qdrant 集成 | 任务明确禁止真实外部操作 | 真实服务兼容性 | 独立授权后验证建集合、写入、过滤检索、删除 | 否 |

## 验证结果

2026-12-16，本地 worktree（Windows）：

| 命令 | 实际结果 |
| --- | --- |
| `gofmt -w internal/rag internal/app/app.go pkg/config` | 通过 |
| `go vet ./...` | 通过，无诊断输出 |
| `go test ./...` | 通过；含 internal/rag 与 pkg/config 新增测试 |
| `go build -o server ./cmd/server` | 通过 |
| `docker compose --env-file .env.example config --services` | 通过；默认 8 个服务，不含 Qdrant |
| `docker compose --env-file .env.example --profile qdrant config --services` | 通过；增加 Qdrant |
| `git diff --check` | 通过 |
| `git diff --staged --check` | 通过 |

未启动任何服务，未调用真实 Qdrant，未修改生产配置，未迁移数据。

## 审查修复验证结果

仅对本次变更的 Go 文件运行 `gofmt -w`；`go vet ./...` 通过且无诊断；`go test -count=1 ./...` 全部通过（无缓存）；`go build -o server ./cmd/server` 通过；默认 Compose 为 8 个服务、Qdrant profile 为 9 个服务；`git diff --check` 通过。构建产物 `server` 已在提交前删除。

## N1-N6 验证结果

仅对变更 Go 文件运行 `gofmt -w`；`go vet ./...` 通过且无诊断；`go test -count=1 ./...` 全部通过；`go build -o server ./cmd/server` 通过；Compose 默认/profile 服务列表静态检查通过（8/9 个服务）；`git diff --check` 通过。构建产物已删除。

## 提交与推送

- 修复提交信息：`fix(T-002): ...`，正文含 `Unverified`。
- SHA：见本地分支 `git log -1`（修复提交完成后由主 Agent 回填 TASK.md）。
- 推送：未推送。合并：未合并。部署：未部署。
