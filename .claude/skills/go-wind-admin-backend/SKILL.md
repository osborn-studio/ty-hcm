---
name: go-wind-admin-backend
description: Use when developing the Go/Kratos backend under src/backend — adding CRUD modules, editing proto/ent/wire/service/repo, running admin-service, or debugging backend issues. Loads the backend CRUD SOP and red-lines.
---

# Go-Wind-Admin 后端 Skill（发现指针）

> Claude Code 原生 skill 发现要求本文件位于 `.claude/skills/`，故在此置**指针**。
> **规范内容（CRUD SOP / gow CLI / 红线 / 完整模板）只维护一份**，规范源：
> [`../../../.harness/skills/go-wind-admin-backend/SKILL.md`](../../../.harness/skills/go-wind-admin-backend/SKILL.md)

## 触发后必做

后端任务激活本 skill 后，**立即 Read 规范源**：

```
.harness/skills/go-wind-admin-backend/SKILL.md
```

规范源含：何时使用 / 5 条红线 / CRUD 11 步配方 / go-crud 9 泛型签名 / gow CLI / Product 完整模板。

> 系统架构与跨域契约（蓝图）另见 `.harness/constraints/tech_stack/backend.md`。
