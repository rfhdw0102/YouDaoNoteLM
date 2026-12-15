# 变更记录

记录 `SPEC.md` 和权威文档基线的变化；任务级细节见 `TASK.md` 与 `tasks/`。

## 2026-12-14

- 采用 `Flandern1211/ai-dev-framework`（来源提交 `c2cf5aa09317a5a4be2ada0d788613a8ce9dfe51`）的权威文档结构。
- 新增项目专属 `AGENTS.md`、`SPEC.md`、`TASK.md`、`project-conventions.md`。
- 新增 `docs/PRD.md` 和 `docs/openapi.yaml`，分别作为产品意图与 API 机器可读契约的权威入口。
- 集成分支调整为 `wzw/develop`；所有任务、治理和基线分支统一使用 `wzw/` 前缀。
- 删除本地 `main` 分支；未修改远程分支，未执行推送。
