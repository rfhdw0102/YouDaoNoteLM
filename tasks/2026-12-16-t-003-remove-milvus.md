# T-003：移除 Milvus，Qdrant 成为唯一向量库

- Linear：FLA-28
- 分支：`wzw/refactor/claude/t-002-eino-vector-store`（延续 T-002 分支）
- Base：`c2044723e758c65931202c46bd7ee0e0988aefc3`
- Depends：T-002 `c204472`
- Merge target：`wzw/develop`
- 档位：完整（跨模块、架构边界、SPEC 与部署配置变更）
- 状态：🟡 待验收（1 项非阻塞缺口）
- 详细计划：`.plan/T-003.md`

## AC 与验收映射

| AC | 验收 | 证据 |
| --- | --- | --- |
| AC-01 | 删除 Milvus SDK、eino-ext Milvus components、适配器和配置 | 删除 `internal/rag/eino_indexer.go`；`go.mod`/`go.sum`；残留搜索 |
| AC-02 | Qdrant 成为唯一/默认 VectorStore，旧 backend 值 fail-fast | `NewVectorStore`、配置校验与 loader 测试 |
| AC-03 | 删除 Milvus 环境变量、Compose etcd/milvus-minio/milvus 服务及卷，默认启用 Qdrant | `.env.example`、示例 YAML、Compose 服务列表 |
| AC-04 | 文档明确历史 Milvus 数据不自动迁移、需重新导入 | README、SPEC、CHANGELOG、示例配置、T-002 证据 |
| AC-05 | 更新测试、mock 与错误文案，不再依赖 Milvus | Qdrant 单元测试、配置测试、前端与后端文案 |
| AC-06 | 保留 T-002 Qdrant 安全行为与语义 | Qdrant 适配代码仅改变工厂和 `prepareDocuments` 签名；全部 T-002 Qdrant 测试保留并通过 |
| AC-07 | gofmt、vet、test、build、Compose 静态检查、diff check 全部执行 | 下列命令结果 |
| AC-08 | 本地提交，不 push/合并/部署/启动真实外部服务/迁移数据 | 提交 SHA 与状态 |

## 实现记录

- `NewVectorStore` 仅构造 `qdrantVectorStore`，不再接收 context 或 backend 选择参数。
- `prepareDocuments` 固定生成 UUID，并保留 user_id 注入、整数 Metadata 规范化与非法类型拒绝。
- 删除 Milvus 适配器文件及 Milvus SDK、eino-ext indexer/retriever 依赖；`go mod tidy` 同时清理 etcd 等间接依赖。
- `pkg/config` 删除 `MilvusConfig` 与地址校验；`backend` 只允许空值或 `qdrant`，YAML 和环境变量中的 `milvus` 均 fail-fast。
- Compose 删除 etcd、milvus-minio、milvus 服务及卷；Qdrant 去掉 profile 并加入 app 的 `depends_on`，默认服务共 6 个。
- README、SPEC、CHANGELOG、PRD、工程约定及 T-002 历史证据同步为 Qdrant 唯一向量库；历史数据重导入作为显式迁移要求记录。
- 未修改集成分支 `TASK.md`；未覆盖实施前工作区改动（实施前工作区干净）。

## Qdrant 保留行为

- 远程 API Key 未启用 TLS 时 fail-fast；Compose 内部端点默认无 API Key。
- 每用户 Collection 锁覆盖完整入库临界区，删除与入库互斥，网络调用不持全局 map 锁。
- Collection 按 Embedding identity + dimension 版本化；source 删除与用户删除覆盖全部版本。
- 缓存键包含用户、Embedding 配置身份与维度，仅保留当前组件，Dimensions 缺省时实际探测。
- UUID 点 ID、整数 Metadata payload、嵌套 source 过滤、写入可见性确认、缺失 Collection 幂等删除均保留。
- 向量库初始化失败时 RAG 返回不可用错误，reimport 返回未初始化错误，不终止非 RAG 功能。

## 验证结果

2026-12-16，本地 worktree（Windows），未启动真实外部服务：

| 命令 | 实际结果 |
| --- | --- |
| `gofmt -w`（仅变更 Go 文件） | 通过 |
| `go vet ./...` | 通过，无诊断输出 |
| `go test -count=1 ./...` | 全部通过（无缓存） |
| `go build -o server ./cmd/server` | 通过；构建产物已删除 |
| `docker compose --env-file .env.example config --services` | 通过；默认 6 个服务：app、markitdown、minio、mysql、qdrant、redis |
| `docker compose --env-file .env.example --profile qdrant config --services` | 通过；服务列表与默认一致 |
| 临时复制 `.env.example` 为 `.env` 后执行默认与 profile 的 `docker compose config --quiet` | 均通过；临时 `.env` 已删除 |
| `go list -deps ./...` 搜索 Milvus/etcd | 无匹配 |
| `git diff --check` | 通过 |

## Milvus 残留搜索

- `go.mod`、`go.sum`、`go list -deps ./...`：无 Milvus/etcd 依赖。
- Go 源码：无 Milvus SDK、组件或适配器 import/结构体；仅配置拒绝路径和测试保留字面量 `milvus`，用于验证旧配置 fail-fast。
- Compose、示例环境变量：无 etcd、milvus-minio、milvus 服务、卷或 `MILVUS_*` 变量。
- 文档与示例仅保留“历史 Milvus 数据不自动迁移、需重新导入”及“Milvus 已移除”的说明；没有“仍保留/可切换/默认 Milvus”的当前行为描述。

## 缺口

| 类型 | 项目 | 原因 | 影响 | 开发可以做什么 | 阻塞后续 |
| --- | --- | --- | --- | --- | --- |
| 🔴 未测试 | 真实 Qdrant 集成 | 任务明确禁止真实外部操作 | 真实服务兼容性 | 独立授权后验证建集合、写入、过滤检索、删除 | 否 |

## 提交与推送

- 提交信息：`refactor(T-003): ...`，正文含 `Unverified` 与 Co-Authored-By。
- SHA：`ef5390481db19987ae943be9f19659b03cd98697`（本地提交，未推送）
- 推送：未推送。合并：未合并。部署：未部署。
