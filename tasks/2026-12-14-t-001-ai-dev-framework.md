# T-001 采用 AI 开发框架并建立项目文档基线

| 项目 | 内容 |
| --- | --- |
| 类型 | 治理 / 文档 |
| 档位 | 完整（变更 SPEC、新增 PRD 与 API 契约，跨多个权威文档） |
| AC | AC-01～AC-04 |
| 任务分支 | `wzw/develop`（首次提交在集成分支上完成；按 project-conventions 第 6.1 节，后续任务从 `wzw/develop` 开独立分支） |
| 合并目标 | `wzw/develop` |
| 工作区 | `C:\Project\YouDaoNoteLM` |

## 1. 范围

做什么：

- 采用 `Flandern1211/ai-dev-framework` 的权威文档结构。
- 建立项目专属 `AGENTS.md`、`SPEC.md`、`TASK.md`、`project-conventions.md` 和 `CHANGELOG.md`。
- 新建 `docs/PRD.md` 与 `docs/openapi.yaml`。
- 将分支规则统一为 `wzw/` 前缀，集成分支使用 `wzw/develop`。

不做什么：

- 不推送任何分支。
- 不修改远程分支，不删除远程 `main`。
- 不修改业务代码、CI/CD 工作流或部署行为。

## 2. 验收例子

1. 仓库根目录存在五个权威入口，且相互链接可解析。
2. `docs/PRD.md` 记录产品意图、用户、场景、范围和成功指标。
3. `docs/openapi.yaml` 可解析，并至少覆盖服务健康检查和当前主要 API 分组。
4. `project-conventions.md` 的分支规则要求所有任务分支以 `wzw/` 开头；Git 状态显示未执行推送。

## 3. 计划与风险

- Bug 根因：不适用。
- 设计依据：`ai-dev-framework` 的 `README.md`、`AGENTS.md`、`SPEC.md` 模板和 `project-conventions.md`；项目 `README.md`、`go.mod`、`frontend/package.json`、`docker-compose.yml` 和 GitHub Actions 配置。
- 步骤与文件：安装权威入口 → 适配分支约定 → 编写 PRD → 从路由、Handler 和 DTO 生成 OpenAPI（临时脚本在仓库外，交付后删除）→ 编写 SPEC → 更新 TASK/CHANGELOG → 校验链接与 YAML。
- 拆分：单一治理交付，不拆分；PRD 与 OpenAPI 是本任务明确选择的权威文档。
- 并行：无并行代码任务；只读架构调查与文档编写解耦。
- 风险：OpenAPI 覆盖面不足可能误导实现；以当前路由为边界并标注未覆盖项。CD 仍引用旧分支名，本任务不修改，记录为后续决定。
- 补充审查：跳过。任务由现有框架和仓库事实约束，不涉及高成本或难回滚操作。

## 4. 测试与证据

| 层级 | AC | 命令或步骤 | 环境 | 结果 | 🔴 未验证 |
| --- | --- | --- | --- | --- | --- |
| 文档链接 | AC-01/02 | `python validate_links.py`（8 个权威文档） | 本地 | 17 个相对链接全部解析 | 无 |
| YAML/契约结构 | AC-03 | `python validate_openapi.py`（YAML 解析、operationId 唯一、路径参数声明、`$ref` 全部可解析） | 本地 | 通过：102 个操作、89 个 schema、229 个引用 | 无 |
| Git 状态 | AC-04 | `git status --short --branch`、`git diff --check` | 本地 | `wzw/develop`；仅有本任务文档改动；无空白错误；未推送 | 无 |
| 人工审阅 | AC-01/03 | 对照路由与 DTO 复核 OpenAPI 语义、响应 envelope 和风险条目 | 本地 | 已记录到 SPEC 未决问题；未逐条调用真实 API | 运行时行为未通过真实请求验证（非阻塞） |

外部写调用数：0

证据位置：本任务文件与最终交付回复；不包含原始日志或敏感配置。

## 5. 交付

- 当前状态、依赖和提交：见 `TASK.md`；提交 `c723f9e`（本地，未推送）。
- 已接受风险：无。

| 类型 | 项目 | 原因 | 影响 | 开发可以做什么 | 阻塞后续 |
| --- | --- | --- | --- | --- | --- |
| 🔴 无 | — | — | — | — | — |
