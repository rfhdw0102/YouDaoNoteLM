# YouDaoNoteLM 规格

- 状态：当前基线
- 更新时间：2026-12-24
- 变更记录：`CHANGELOG.md`
- 产品文档：`docs/PRD.md`
- 采用画像：独立开发 + 多 Agent 协作
- 运行责任：可运行/可分发的容器化应用；当前部署目标为 staging
- 权威来源：本仓库的 `README.md`、`docs/PRD.md`、`docs/openapi.yaml`、工程配置与当前任务证据

## 1. 范围与非目标

### 范围

- 账号注册、登录、Token 刷新与撤销、用户角色和状态管理。
- 有道云笔记、本地文件、网页 URL 和音频等多源知识导入。
- 文档转换、分块、Embedding、Qdrant 索引与检索。
- 基于检索上下文的大模型问答、SSE 流式输出和引用来源。
- 思维导图、PPT、测验和 AI 笔记的异步生成、取消、历史与导出。
- 用户级 LLM Provider、API Key 加密存储和跨会话输出偏好。
- 已保存回答的点赞/点踩反馈、修改/撤回及管理员脱敏报表。
- 管理后台的用户管理、系统级搜索/ASR/Embedding 配置和反馈 CSV 导出。
- Docker Compose 部署、健康检查和 staging CD。

### 非目标

- 当前版本不接入有道云笔记以外的笔记平台。
- 不将用户事实、完整对话或资料内容默认沉淀为长期记忆。
- 不向反馈报表复制用户问题、回答正文、引用或会话标题。
- 不承诺离线使用；AI、搜索、ASR 和有道服务依赖外部 Provider。
- 不在本任务中修改业务代码、CI/CD 触发器或远程分支。

## 2. 需求与验收

| 编号 | 需求 | 验收标准 |
| --- | --- | --- |
| `AC-01` | 账号体系 | 用户可用邮箱注册并完成验证码校验；登录后获得 Access/Refresh Token；刷新、退出和黑名单行为符合契约；未授权请求被拒绝。 |
| `AC-02` | 多源知识导入 | 用户可提交有道云笔记、本地文件、网页或音频；系统返回可追踪状态；转换、分块或索引失败时有明确错误，不伪装成功。 |
| `AC-03` | RAG 问答 | 已索引知识源可被检索；回答通过 SSE 流式返回；保存后的回答可关联引用来源；无可用上下文时按契约返回明确结果。 |
| `AC-04` | 异步内容生成 | 用户可发起思维导图、PPT、测验或 AI 笔记任务；任务具备排队、进行中、完成、失败和取消状态；结果可查看，PPT 可按契约导出。 |
| `AC-05` | 输出偏好 | 用户可新增、修改和删除语言、篇幅、回答方式、输出格式和风格偏好；当前请求显式参数优先于保存偏好。 |
| `AC-06` | 回答反馈 | 用户只能对已保存的助手回答提交固定原因反馈；同一用户对同一回答只有一份当前评价；可修改或撤回；管理员视图保持脱敏。 |
| `AC-07` | Provider 与凭据 | 用户可配置 LLM Provider；API Key 加密存储且不在响应、日志或报表中明文返回；缺少必要配置时拒绝对应外部调用。 |
| `AC-08` | 管理后台 | 管理员可查看和启停用户、管理搜索/ASR/Embedding 系统配置，并按时间窗口和枚举筛选脱敏反馈及导出 CSV。 |
| `AC-09` | 部署与健康检查 | Docker Compose 可启动应用及依赖服务；`GET /api/v1/health` 返回 HTTP 200；配置缺失或加密密钥不合法时 fail-fast。 |
| `AC-10` | 外部写安全 | 涉及有道同步、AI 调用、ASR、搜索、邮件、对象存储或数据库写入时记录目标和调用次数；结果未知时停止自动重试并保留证据。 |

端到端检查点：

- `AC-02 → AC-03`：登录 → 导入知识源 → 索引完成 → 发起问答 → 收到流式回答 → 查看引用；观察来源为 API 状态、所选向量库检索结果和前端会话。
- `AC-04`：选择知识源 → 创建生成任务 → 观察进度 → 完成或失败 → 查看结果/导出；观察来源为任务 API、持久化结果和导出文件。
- `AC-06 → AC-08`：保存回答 → 提交反馈 → 修改/撤回 → 管理员查询脱敏明细/CSV；观察来源为反馈 API、管理端响应和导出内容。

## 3. 架构边界与关键决策

- 系统边界：React 前端、Go/Gin 后端、MySQL、Redis、MinIO、Qdrant（唯一/默认向量库）、MarkItDown，以及外部 LLM/Embedding/ASR/搜索/邮箱/有道 CLI。
- 组件职责：
  - `frontend/`：React 单页应用，入口 `src/main.tsx` 与 `src/App.tsx`，API 基础路径 `/api/v1`，负责会话、知识源、生成任务、设置和管理后台交互。
  - `cmd/server/`：后端进程入口，调用 `internal/app` 完成配置、数据库、依赖装配、HTTP 服务和优雅关闭。
  - `internal/api/`：Gin 路由、Controller 和中间件；按 `auth`、`user`、`notebook`、`source`、`search`、`generation`、`import`、`chat`、`feedback`、`user_config`、`memory`、`youdao`、`admin`、`providers`、`file` 分组。
  - `internal/service/`：业务服务；AI、存储、搜索、ASR、MarkItDown 和有道 CLI 位于 `service/external/`，Provider 通过注册表接入。
  - `internal/agent/`：基于 Eino/ReAct 的对话、搜索、有道和工具 Agent。
  - `internal/rag/`：文档解析、父子/语义分块、Embedding、Qdrant 向量存储适配与 reranker；业务通过项目薄接口访问 Eino indexer/retriever。
  - `internal/repository/`：GORM Repository；实体位于 `internal/model/entity/`，DTO 位于 `internal/model/dto/`。
  - `markitdown_service/`：文档转 Markdown 的独立 FastAPI 服务，提供 `/health`、`/convert`、`/convert_url`。
  - `agent-harness/`：调用项目 HTTP API 的 Python CLI 包装，不属于核心服务运行时。
  - `ppt_exporter/`：PPT 导出 Node 脚本，由 Go 通过子进程调用。
- 部署形态：Docker Compose；应用镜像内 Nginx 监听 8080，提供 React 静态文件并将 `/api/` 反向代理到 Go 后端 8081。镜像还包含 Python、ffmpeg 和 `youdaonote` CLI。
- 运行责任：项目负责人维护代码和文档；真实部署、发布、迁移和生产配置修改需明确授权。
- 环境与数据：本地开发使用临时配置；staging 使用 `.env`、`configs/docker_config.yaml`、MySQL、Redis、MinIO 和 Qdrant 持久卷。
- 可用性与恢复：主要服务配置健康检查和重启策略；CD 保存旧镜像引用并在启动失败时尝试回滚。仓库尚未声明正式 RTO/RPO 和备份恢复流程。
- 失败与回滚：外部结果未知时停止后续自动写入和重试；CD 以旧镜像回滚应用和 MarkItDown；数据库与对象存储回滚方案待运行决策确认。
- 部署入口：GitHub Actions `cd.yml`，当前触发器引用 `develop`/`main`，目标为 `staging`；与本地 `wzw/develop` 分支规则的衔接待确认。
- CI 门禁：GitHub Actions `ci.yml` 在 push 到 `develop`、以及 PR 目标分支为 `develop` 或 `main` 时触发；包含 `Lint and Test`（`go test -v -race`）、`Build Application`（`go build`）、`Code Quality Report`（`go vet`/格式/TODO 检查）与 `Frontend Build`（Node 20，`frontend/` 下 `npm ci && npm run build`）。`main` 当前未启用分支保护，CI 结果不自动阻断合并（见 T-004）。
- 运行手册：沿用 `README.md` 的部署与日常运维章节，不另建重复手册。
- 向量存储契约：Qdrant 是唯一/默认向量库；`vector_store.backend` 仅允许留空或 `qdrant`，其他值 fail-fast。适配层负责每用户 Collection、按 source 删除、删除用户数据、Metadata 展开/兼容和文档 ID 转换。Qdrant 直接使用 Eino 官方 indexer/retriever 组件；ID Metadata 保持整数 payload 以匹配 source 过滤/删除条件，写入后确认全部点可见才允许 source 进入 ready。
- 配置与降级：Qdrant 支持 `use_tls`；远程端点携带 API Key 而未启用 TLS 时 fail-fast，仓库 Compose 内部端点默认不配置 API Key 并依赖容器网络隔离。向量库初始化失败不终止非 RAG 功能，RAG 操作返回明确不可用错误且 reimport 返回未初始化错误；组件缓存键包含用户、Embedding 配置内容哈希与维度，每个用户仅保留当前配置组件，Collection 不存在时 source 删除幂等成功且用户删除仍清理缓存；组件创建使用每用户锁，不持全局锁执行网络调用。
- Collection 版本与维度：Collection 名包含 Embedding identity 与 dimension，避免不同向量空间混用；配置变更后旧版本保留供显式清理，新写入/检索只使用当前版本，用户删除清理全部版本。Dimensions 缺省时从 Embedder 实际输出探测并缓存。完整 IngestSingle 与删除共用用户协调锁，入库临界区覆盖集合确保、写入及可见性确认。
- 能力与数据：Qdrant 仅提供 Dense cosine，不具备历史 Milvus 后端的 BM25/稀疏检索与 RRF 能力。Milvus 实现、SDK 和 Compose 服务已移除；历史 Milvus 数据不会自动迁移，升级后必须重新导入知识源。默认 Compose 启动 Qdrant，无需 profile。
- 关键取舍：
  - Qdrant 作为唯一向量库，保持轻量 Dense-only 检索；不再保留 Milvus 实现或运行时。
  - 使用 MinIO 保存附件、音频和头像；Qdrant 使用独立持久卷，不依赖额外对象存储。
  - API Key 由应用加密后存入数据库；加密密钥通过环境变量注入。
  - 长期记忆仅保存用户明确维护的输出偏好，降低敏感内容沉淀风险。

## 4. 契约与数据模型

- API 契约：`docs/openapi.yaml`。基础路径为 `/api/v1`；认证采用 Bearer Access Token，Refresh Token 用于轮换；禁用用户由 `StatusCheck` 拒绝，管理端点额外要求 `RequireAdmin`。对话流式输出采用 SSE。契约未覆盖的端点视为待补，不得据此推断不存在。
- 响应语义：所有 JSON 响应（包括应用错误）使用 HTTP 200，错误通过 `{code,message,data}` envelope 的 `code` 表示；每个操作的已观察业务码记录在 OpenAPI 的 `x-envelope-codes`。SSE 与二进制下载（生成导出、CSV、头像）例外。
- API 分组：健康检查、认证、用户、笔记本、知识源、搜索、生成任务、导入、会话、反馈、用户配置、记忆、有道绑定、管理、Provider 和文件/头像。Provider 与头像含公开或可选认证端点，其余以路由注册和中间件为准。
- 认证与授权：JWT Access Token 默认 15 分钟；Refresh Token 按配置有效期轮换。Redis 以 JTI 和用户维度保存黑名单；`StatusCheck` 每次重新查询用户状态；管理员角色为 `admin`。
- 命令/事件：
  - HTTP API 由 Gin 路由和 Handler 实现，前端通过 `frontend/src/api/` 客户端调用。
  - 异步生成任务通过内存队列或 Redis Set 分布式队列执行，任务状态由内存/Redis 存储暴露；具体字段和状态以 OpenAPI 为准。
  - `agent-harness` 提供 CLI 包装，默认请求 `http://localhost:8080`。
- 数据模型（启动时通过 GORM `AutoMigrate` 创建，实体默认软删除）：
  - `users`：账号、角色、状态、登录失败次数和锁定时间。
  - `notebooks`：用户拥有的笔记本。
  - `conversations`、`messages`：会话与消息；消息含角色、内容和 JSON 元数据。
  - `source`：知识源，类型包括 file/url/audio/note/youdao；状态为 pending/processing/ready/failed，并记录向量化状态和外部 ID。
  - `parent_blocks`：RAG 父分块，记录标题层级、章节路径、内容和 chunk 顺序。
  - `user_config`、`user_llm_config`：用户级配置和多 LLM Provider；API Key 加密保存。
  - `sys_config`：系统级搜索/ASR/Embedding 等配置。
  - `youdao_binding`：用户有道绑定、API Key 和 active/revoked 状态。
  - `user_memories`：用户明确维护的输出偏好，按用户和类型唯一。
  - `answer_feedbacks`：回答反馈，按用户和消息唯一，记录评分与固定原因。
- 外部写：有道云笔记 CLI 同步/写入、LLM（OpenAI/Anthropic/DeepSeek 等）、Embedding（OpenAI/Ark）、Reranker（Cohere/Jina/SiliconFlow）、搜索（Bocha/Bing/Serper/Tavily/SearXNG/custom）、阿里云 NLS ASR、SMTP 邮件、MinIO 对象写入、MySQL/Redis/Qdrant 持久化。每次任务按实际调用计数。
- 敏感数据：密码哈希、Token、API Key、加密密钥、有道凭据、邮箱凭据、对象存储密钥、用户资料和知识内容。凭据不得进入仓库、日志、快照或提交信息。

## 5. 未决问题

| 问题 | 影响 | 负责人 | 截止时间 |
| --- | --- | --- | --- |
| 远程 `main` 与 CD 的 `develop`/`main` 触发器是否改为 `wzw/develop` | 影响远程分支保护、CI/CD 触发和部署流程 | 项目负责人 | 待定 |
| OpenAPI 的完整覆盖范围与契约校验入口 | 影响 API 实现一致性和自动化检查 | 项目负责人 | 待定 |
| 备份、恢复、RTO/RPO 与生产运行责任 | 影响持久数据安全与真实部署授权 | 项目负责人 | 待定 |
| PRD 成功指标的目标阈值和统计周期 | 影响发布验收和运营度量 | 产品负责人 | 待定 |
| `ENCRYPTION_KEY` 的轮换与恢复方案 | 密钥固定为 32 字节且启动时校验历史密文；更换会导致历史 API Key 无法解密 | 项目负责人 | 待定 |
| Redis 不可用时的功能降级边界 | Token 黑名单、缓存和分布式任务队列依赖 Redis，但应用允许在 Redis 不可用时继续启动 | 项目负责人 | 待定 |
| 数据库迁移策略 | 当前依赖启动时 `AutoMigrate`，失败仅告警；多副本启动可能存在竞态 | 项目负责人 | 待定 |
| PPT 导出与有道 CLI 的运行时依赖 | PPT 导出需要 Node 与脚本；有道功能需要专有 CLI，容器内可用性需验证 | 项目负责人 | 待定 |
| Refresh Token 有效期 | 配置示例为 24 小时，源码注释存在 7 天表述，需以配置和行为测试确认 | 项目负责人 | 待定 |
| 公开上传/头像访问与生产 CORS | `/uploads` 和头像路由存在公开访问；示例 CORS 使用通配 Origin 与凭据，生产策略需确认 | 项目负责人 | 待定 |
| Provider 配置响应中的 API Key 脱敏 | 当前用户配置列表/创建/更新响应可能返回解密后的 API Key | 项目负责人 | 待定 |
| 用户与配置接口的归属校验 | `GET /user/list` 仅要求 JWT；部分知识源和搜索/ASR 配置更新只传 ID，需确认 Repository 层归属校验 | 项目负责人 | 待定 |
| OpenAPI 与 Swagger 注释漂移 | 导入任务注释描述较小 DTO，但运行时返回更大缓存对象；契约以运行时形状为准并需后续同步 | 项目负责人 | 待定 |
