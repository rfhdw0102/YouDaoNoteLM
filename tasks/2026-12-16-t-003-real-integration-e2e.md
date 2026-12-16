# T-003 真实 Qdrant 集成与全栈 API E2E 证据

- 日期：2026-12-16
- 分支：`wzw/refactor/claude/t-002-eino-vector-store`
- 基提交：`fdb43f9`（`docs(T-003): record implementation commit SHA`）
- 授权范围：Owner 授权在隔离临时环境执行真实集成与 E2E；不触碰生产、不使用真实账号/凭据、不调用真实外部 AI 服务、不产生费用。
- 环境类别：本地开发机（Windows 11，Docker Desktop，Docker 29.1.3，Compose v2.40.3）+ 临时 Docker 容器/卷/网络；所有凭据为虚构测试值。

## 1. 测试环境与真实服务

| 服务 | 镜像/来源 | 端口（仅本地 127.0.0.1） | 用途 |
| --- | --- | --- | --- |
| Qdrant（A 层独立容器） | `qdrant/qdrant:v1.15.2` | 16334(gRPC)/16333(REST) | 真实 Qdrant 集成测试，容器名 `youdaonotelm-qdrant-t003-1797403707` |
| Qdrant（B 层 Compose） | `qdrant/qdrant:v1.15.2` | 26334(gRPC)/26333(REST) | E2E 向量库 |
| MySQL | `mysql:8.0` | 容器网络内 3306 | E2E 元数据、ParentBlock |
| Redis | `redis:7-alpine` | 容器网络内 6379 | 验证码/滑块/缓存/锁 |
| MinIO | `docker.m.daocloud.io/bitnamilegacy/minio:latest`（本地构建，替代拉取失败的 minio/minio） | 容器网络内 9000 / 127.0.0.1:29000 | 文件上传 |
| MarkItDown | 用仓库 `markitdown_service/main.py` 于 `python:3.11-slim` 本地构建（`t003-markitdown:local`） | 容器网络内 8085 | 文档转 Markdown |
| app | 用仓库 `cmd/server` 静态二进制（`CGO_ENABLED=0 GOOS=linux go build`）+ nginx 代理本地构建（`t003-e2e-app:local`） | 127.0.0.1:18080 | 真实 HTTP API（路由经 nginx `/api/` 反代到 Go `:8081`） |
| mock-openai（本地确定性 mock） | 本地 Go 程序（临时目录，未入库），`t003-e2e-mock-openai:local` | 容器网络内 18801 | OpenAI 兼容 `/v1/models`、`/v1/embeddings`、`/v1/chat/completions`（流式 + tool_call），固定维度 16，无外部请求 |

说明：
- 未启动 Milvus/etcd/milvus-minio。
- Compose project name：`t003e2e`；文件为临时 `compose.e2e.yml`（不入库），容器名均为 `t003e2e-<svc>-1`，卷前缀 `t003e2e_*`，网络 `t003e2e_e2e-net`。
- 镜像拉取：本机 Docker 镜像源镜像（docker.1ms.run 等）对 qdrant/minio 等返回 404/403/限流，改用 `docker.m.daocloud.io` 拉取 qdrant、redis、mysql、python、nginx 等；`minio/minio` 在可用镜像源均不可拉取，改用 `bitnamilegacy/minio:latest` 作为 MinIO 服务（S3 兼容协议，`/minio/health/live` 200）。
- 所有测试凭据（MySQL/Redis 密码、JWT secret、ENCRYPTION_KEY、MinIO 账号、mock API Key）均为临时虚构值，仅存在临时配置中，未写入仓库。
- 本轮 E2E 的日志证据保存在仓库外的临时目录中（driver_run6.log、compose.e2e.yml、app.log、mock-openai.log、markitdown.log、qdrant.log），未入仓库。

## 2. A 层：真实 Qdrant 集成测试

新增可复用集成测试（默认不编译、不运行；需 `-tags integration` 且环境变量 `QDRANT_INTEGRATION_TEST=1` 显式启用）：
- `internal/rag/vector_store_qdrant_integration_test.go`
- 环境变量：`QDRANT_INTEGRATION_TEST=1`、`QDRANT_TEST_HOST`（默认 127.0.0.1）、`QDRANT_TEST_PORT`（默认 6334）、可选 `QDRANT_TEST_API_KEY`/`QDRANT_TEST_USE_TLS`。
- 确定性 fake Embedder：字符哈希到固定维度（16）并归一化，不调用任何外部服务。
- 覆盖子测试：`ensure_collection_and_versioning`、`batch_upsert_and_integer_metadata`（25 点，>批量 10 多批）、`dense_retrieve_and_source_filter`、`delete_by_source`、`drop_user_collection_across_versions`（另一用户集合保留）、`cache_and_concurrency_lock`（组件缓存复用与淘汰、维度探测缓存、同用户互斥、不同用户不阻塞）。

实际命令（真实 Qdrant 容器 `qdrant/qdrant:v1.15.2`，gRPC 127.0.0.1:16334）：

```
docker run -d --name youdaonotelm-qdrant-t003-1797403707 \
  -p 127.0.0.1:16334:6334 -p 127.0.0.1:16333:6333 qdrant/qdrant:v1.15.2

QDRANT_INTEGRATION_TEST=1 QDRANT_TEST_HOST=127.0.0.1 QDRANT_TEST_PORT=16334 \
  go test -tags integration -run TestQdrantIntegration -count=1 -v ./internal/rag
```

- 首次运行失败：`dense_retrieve_and_source_filter` 中 `metadata not flattened: ... "metadata": map[string]*qdrant.Value{...}`。
  - 根因：官方 eino Qdrant Retriever（`eino-ext/components/retriever/qdrant`）把 payload 的 `metadata` 直接放入 `doc.MetaData["metadata"]`，其值实际是 `map[string]*qdrant.Value`；原 `flattenQdrantMetadata` 只断言 `map[string]any`，因此真实检索结果的 `source_id`/`parent_block_id` 等从未展平，`EinoRetrieverWrapper` 取不到 SourceID/ParentBlockID（引用与父块恢复会丢失）。
  - 修复：`internal/rag/vector_store.go` 的 `flattenQdrantMetadata` 兼容 `map[string]*qdrant.Value` 并递归转换 `qdrant.Value`（int/string/list/struct/bool/double/null）为业务 Go 值，同时保留 `map[string]any` 兼容路径。新增回归测试 `TestQdrantRetrieveFlattensProtobufPayloadValues`（`internal/rag/vector_store_test.go`）。
- 修复后重跑：全部子测试通过（`PASS TestQdrantIntegrationLifecycle`，耗时约 1.39s，命令退出码 0）。
- 未设置 `QDRANT_INTEGRATION_TEST` 时：`--- SKIP: TestQdrantIntegrationLifecycle`；默认 `go list -f '{{.TestGoFiles}}' ./internal/rag` 仅含 `vector_store_test.go`（集成文件不出现在默认测试编译）。

## 3. B 层：全栈 API E2E

### 3.1 启动命令（隔离 Compose project）

```
# 临时 compose 文件（不入库）：<temporary-dir>/compose.e2e.yml
# project name: t003e2e；7 个服务：app/mysql/redis/minio/qdrant/markitdown/mock-openai
cd <temporary-dir>
docker compose -f compose.e2e.yml -p t003e2e config --quiet
docker compose -f compose.e2e.yml -p t003e2e up -d
curl -sS http://127.0.0.1:18080/api/v1/health
# → {"message":"YouDaoNoteLM API is running","status":"ok"}
```

说明：compose 内 app 依赖 mysql(healthy)、redis(healthy)、minio(started)、qdrant(started)、markitdown(started)、mock-openai(started)；本机第一个 version 因 markitdown 无 curl 健康检查失败，去掉其 healthcheck 改为 `service_started` 后成功。

### 3.2 E2E 驱动脚本（临时 Go 程序，未入库）与真实 HTTP 流程

驱动通过真实 HTTP API 与容器内 Redis/MySQL（仅测试断言用的 `docker compose exec`）/Qdrant REST 交互，结果（run6，exit 0）：

| 步骤 | 调用（真实 HTTP） | 结果 |
| --- | --- | --- |
| 1 健康 | `GET /api/v1/health` | `status: ok` |
| 2 注册 | Redis 写入 `verify_code:register:<邮箱>` 后 `POST /api/v1/auth/register` | 成功（真实 API + Redis 验证码校验） |
| 3 登录 | `GET /api/v1/auth/captcha` → 读取 Redis `captcha:<captcha_id>` 得到 `correctX,startX` → `POST /api/v1/auth/login`（`captcha_x = correctX - startX`） | 成功，返回 access token，user_id=5 |
| 4 建笔记本 | `POST /api/v1/notebooks` | 成功，notebook id=5 |
| 5 Embedding 配置 | `POST /api/v1/user/config/embedding`（provider=openai，api_url=http://mock-openai:18801/v1，model=mock-embedding，dimensions=16） | 保存前连通性测试通过（真实调用 mock `/v1/embeddings`） |
| 6 LLM 配置 | `POST /api/v1/user/config/llm`（provider=openai，api_url=http://mock-openai:18801/v1，model=mock-llm） | 保存前连通性测试通过（mock `/v1/models`） |
| 7 导入 Markdown | `POST /api/v1/notebooks/5/import/file` multipart（文件 `t003-e2e.md`，含 `quantum entanglement carburetor` 关键词） | source id=5，初始 status=processing；MarkItDown 收到 `POST /convert` 200 |
| 8 等待 ready | 轮询 `GET /api/v1/notebooks/5/sources/5` | 2 次轮询后 status=ready、vectorized=true（期间 LLM 结构化调用 mock 非流式 `chat/completions`） |
| 9 Qdrant 有向量 | `GET http://127.0.0.1:26333/collections`；`POST /collections/user_5_chunks_3aa864b75a48_16/points/count` `{"exact":true}`；`POST .../points/scroll` | 集合 `user_5_chunks_3aa864b75a48_16` 存在；count=2；scroll payload 含 `source_id:5`、`parent_block_id`（14/15，整数）、`content` |
| 10 RAG 问答 | `POST /api/v1/chat/conversations`（notebook 5）→ `POST /api/v1/chat/conversations/4/messages`（`source_ids:[5]`，SSE 流式） | SSE 含 `event:tool_call`（`search_knowledge`，query=`quantum entanglement carburetor`）、`event:tool_result`（来源 `t003-e2e.md`，两个章节，score 0.93/0.86）、`event:token`（答案文本）、`event:done` 带 `references`（`source_id:5`、`source_name:t003-e2e.md`、`parent_block_id:14/15`、`chunk_content`、`score`）、`event:answer_persisted` |
| 11 删除 source | 删除前 MySQL `parent_blocks`（alive）计数=3；`DELETE /api/v1/notebooks/5/sources/5` | 成功；Qdrant `points/count` 变为 0；MySQL `parent_blocks WHERE source_id=5 AND deleted_at IS NULL`=0（行被软删除，`deleted_at` 非空），`source.deleted_at` 非空 |

- mock-openai 日志显示真实请求序列：LLM 结构化（`stream=false tools=false`）、agent 第一轮（`stream=true tools=true`，返回 `search_knowledge` tool_call）、第二轮（`stream=true tools=true lastToolResult=true msgs=4`，返回答案文本）。`MarkItDown` 日志显示 5 次真实 `/convert` 200（重复运行）。

### 3.3 E2E 结论与功能等价性

- 全链路检查点均有独立证据：可运行入口（health）→ 关键动作（register/login/config/import/chat/delete）→ 必需中间状态（source ready+vectorized、Qdrant 点与 payload 整数 metadata、SSE tool_call/tool_result/references）→ 用户可观察结果（答案文本与引用 source_id/source_name/parent_block_id/chunk_content/score；删除后 Qdrant 0 点、MySQL alive ParentBlock 0）。
- 未启动 Milvus/etcd/milvus-minio；Qdrant 为唯一向量库，E2E 中未调用任何真实外部 AI/搜索/邮件服务（email 配置为不可达 `.invalid` 且未触发；Bocha 未配置 API Key）。
- 发现并修复 1 个功能问题：真实 Qdrant Retriever 返回 metadata 为 `map[string]*qdrant.Value`，原 `flattenQdrantMetadata` 未生效导致引用/父块元数据丢失；修复后 E2E 中 `references` 正确带 `source_id`/`parent_block_id`，集成测试与回归测试均覆盖。

## 4. 静态与全量验证

以下均在修复后执行（2026-12-16，本地 worktree）：

| 命令 | 结果 |
| --- | --- |
| `gofmt -l internal/rag/vector_store.go internal/rag/vector_store_test.go internal/rag/vector_store_qdrant_integration_test.go` | 无输出（已格式化） |
| `go vet ./...` | 通过，无输出 |
| `go test -count=1 ./...` | 通过（无缓存） |
| `QDRANT_INTEGRATION_TEST=1 QDRANT_TEST_HOST=127.0.0.1 QDRANT_TEST_PORT=16334 go test -tags integration -run TestQdrantIntegration -count=1 -v ./internal/rag` | PASS（见第 2 节） |
| `go build -o <temporary-build-output> ./cmd/server` | 通过；临时产物已删除 |
| `docker compose --env-file .env.example config --services` | 6 个：app、markitdown、minio、mysql、qdrant、redis |
| 临时复制 `.env.example` 为 `.env` 后 `docker compose config --quiet` 与 `docker compose --profile qdrant config --quiet` | 均通过（exit 0）；临时 `.env` 已删除 |
| `git diff --check` | 通过 |

## 5. 清理结果

仅清理本轮创建的资源：
- `docker compose -f compose.e2e.yml -p t003e2e down -v --remove-orphans`：移除 7 个 `t003e2e-*` 容器、网络 `t003e2e_e2e-net`、5 个卷 `t003e2e_*`。
- `docker rm -f youdaonotelm-qdrant-t003-1797403707`：移除 A 层独立 Qdrant 容器。
- 停止宿主 mock-openai 进程（PID 44456）。
- `docker rmi t003-e2e-app:local t003-e2e-mock-openai:local t003-markitdown:local`：移除本地构建的临时镜像。
- 清理后 `docker ps -a` 仅剩与本任务无关的既有 `sdptag-rabbit`（Exited 11 days）；`docker network ls`/`docker volume ls` 无 `t003*` 残留。
- 临时 E2E 驱动/配置/脚本与证据日志位于本机临时目录，不在仓库中。

## 6. 未验证边界

- 真实外部 AI/Embedding/搜索/邮件服务未调用（授权禁止、无费用）；E2E 使用本地确定性 mock OpenAI 兼容服务，未验证真实模型语义质量与真实第三方 API 兼容性（仅验证请求/响应协议形状）。
- 未使用仓库默认 app/markitdown 镜像与原始 `docker-compose.yml` 全量部署路径（构建镜像需拉取大量依赖；本 E2E 使用本地静态二进制 + nginx 代理与本地构建 markitdown，以临时 compose 文件替代）；仓库 compose 仅做了静态 `config` 校验。
- 未验证前端 UI 端到端（只用 HTTP API/SSE）；未验证音频/ASR、有道云笔记 CLI、网页 URL 导入、批量删除、DropUserCollection API 的 HTTP 路径（仅 A 层测试直接验证 `DropUserCollection`）、Reranker 模型路径、生产 TLS/API Key 远程 Qdrant 路径。
- 未验证 Windows/未经镜像源的裸网络环境下 docker pull 行为；镜像镜像源可用性非产品结论。
- MySQL ParentBlock 清理为软删除（GORM `DeletedAt`），文档按“alive 行数为 0、deleted_at 已设置”判定；若后续要求物理删除需另议。
