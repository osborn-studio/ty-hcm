---
name: module-dev-lifecycle
description: Use when starting, planning, continuing, or gap-checking a business module (门店/问卷/设备等) — writing module PRDs, DB/flow design docs, dev plans, running the autonomous execution loop, or acceptance testing. Loads the six-phase module lifecycle SOP and prompt templates.
---

# 模块开发生命周期 Skill(发现指针)

> Claude Code 原生 skill 发现要求本文件位于 `.claude/skills/`,故在此置**指针**。
> **规范内容(六阶段流程 / 五条纪律 / 提示词模板 T1~T7 / 常见错误)只维护一份**,规范源:
> [`../../../.harness/skills/module-dev-lifecycle/SKILL.md`](../../../.harness/skills/module-dev-lifecycle/SKILL.md)

## 触发后必做

模块立项/规划/接续/查漏任务激活本 skill 后,**立即 Read 规范源**:

```
.harness/skills/module-dev-lifecycle/SKILL.md
```

规范源含:何时使用 / 五条纪律 / 六阶段流程总览(输入-动作-产物-门禁)/ 提示词模板 T1~T7 / 常见错误。

> 阶段内的工程红线与操作手册另见技术栈 skill:`go-wind-admin-backend` / `go-wind-admin-frontend`;
> 计划执行统一走 `/goal {计划文件路径}`(`.claude/commands/goal.md`)。
