**[HR 项目移交索引](HANDOFF.md)** · [全部 PRD](docs/handoff/PRD.md) · [文档清单](docs/handoff/全部资料.md) · [104900 前端](plans/104900-20261223-plan.md) · [418255 后端](plans/418255-20261223-plan.md) · [0004 详情设计汇编](plans/104900/0004-详情设计汇编.md)

[听力筛查技术底座 · 两版源码和复用对照](references/hearing-screening/README.md)

# ai-harness-cheering-coder-alpha

基于 **AI 编码约束体系（Harness）** 的全栈项目：后端 Go/Kratos（go-wind-admin，HTTP `:7788` / SSE `:7789`），前端 Vue3/Vben（`pnpm dev:antd`，`:5666`）。

本仓库的核心不只是代码，而是一套让 AI 编码代理**有章可循**的约束与流程体系：从技术蓝图、功能清单、PRD，到设计、计划、自主执行与验收，每一步都有规范、有门禁、有产物落盘约定。

---

## 一、它如何工作

AI 代理在本仓库内的行为由三层体系约束：

| 层 | 位置 | 作用 |
|---|---|---|
| 约束清单 | `.harness/manifest.json` | **入口**。声明任务类型 → 需加载的约束文件、触发词、优先级、缺失处理策略 |
| 约束文件 | `.harness/constraints/*.md` | `GLOBAL.md` 全局红线 / `TECH_STACK.md` 技术蓝图 / `PLAN.md` 计划规则 / `COMMIT.md` 提交规范 / `CODING.md`、`FEATURE.md`、`CODE_REVIEW.md` |
| 技能规范 | `.harness/skills/*/SKILL.md` | 流程与操作手册。`.claude/skills/` 与 `.agents/skills/` 下同名文件**仅是发现指针**，规范源只有一份，改动只改 `.harness/` |

> **强制规则**（见根目录 `AGENTS.md` / `CLAUDE.md`）：代理启动时必须读取 `manifest.json`，按任务类型加载对应约束文件后才能生成代码或执行文件操作；未加载时必须停下来询问。

另有项目命令：

- **`/goal {计划文件路径}`**（`.claude/commands/goal.md`）：按 `plans/` 下已注册的计划文档以经典 TDD 执行开发任务循环（定位任务 → 红：先写失败测试 → 绿：最小实现 → 重构 → 验证 → 更新计划 → 提交）。只接受按 `PLAN.md` 落盘并登记在 `plans/plan-list.md` 的计划。

---

## 二、使用流程（四步）

```
① 技术蓝图 → ② 功能清单 → ③ 总 PRD → ④ 模块开发（六阶段生命周期）
```

### 第 1 步：生成技术蓝图

对 AI 代理说 **"技术蓝图"**（这是 `manifest.json` 的 `tech_stack` 触发词），代理会结合现有代码库生成系统架构与契约说明。

- **产物**：`.harness/constraints/TECH_STACK.md`
- **内容应覆盖**：技术选型、分层架构、proto 两层（源领域层 / BFF 层）、服务端口、跨域契约（序列化、分页、错误码等）
- **建议**：同时按域拆分产出 `.harness/constraints/tech_stack/backend.md` 与 `frontend.md`——后端/前端两个技术栈 skill 以及后续编计划（T4）都按此路径引用架构蓝图

蓝图是后续所有设计与计划的地基，先行产出可避免代理"考古式"猜架构。

### 第 2 步：编写功能清单 `feature-list.md`

- **路径**：`docs/prd/backend-feature-list.md`
- **谁来写**：产品/使用者，可让 AI 辅助整理
- **写什么**：按模块罗列后端功能点，写清每个功能的业务背景与边界。它是下一步总 PRD 的**唯一需求来源**

### 第 3 步：生成总 PRD

使用 `module-dev-lifecycle` skill 的提示词模板：

1. **T1 生成**：以 `{需求来源}` = `docs/prd/backend-feature-list.md`、`{PRD路径}` = `docs/prd/backend-prd.md` 运行，产出含变更历史、背景目标、角色场景、功能详情、非功能约束的完整 PRD
2. **T2 两轮生产级审查**：发现问题直接就地修复；两轮之间**无新增问题**才算通过

- **产物**：`docs/prd/backend-prd.md`
- **人工门禁**：确认 PRD 内容后再进入模块开发

### 第 4 步：开发模块（module-dev-lifecycle）

对 AI 说 **"立项开发 XX 模块"**，即激活 `module-dev-lifecycle` skill（代理会立即读取规范源 `.harness/skills/module-dev-lifecycle/SKILL.md`，其中含完整六阶段流程、五条纪律、提示词模板 T1~T7 与常见错误）。

每个模块用一个**代号**标识（如 STO 门店、QUE 问卷），贯穿所有产物命名。

#### 六阶段总览

| 阶段 | 动作 | 产物 | 人工门禁 |
|---|---|---|---|
| 1 模块 PRD | T1 生成 → T2 两轮审查 | `docs/prd/modules/{代号}-{模块}-prd.md`；切 `feat/{代号}-xxx` 分支 | 用户确认 PRD |
| 2 后端设计 | T3 设计先行（数据库 + 数据流 + 状态机） | `docs/dataflow/modules/{代号}-db-and-flow.md` | 用户回复「设计通过，开始编码」 |
| 3 后端计划+执行 | T4 编计划落盘 → `/goal` 执行；验收后整理接口契约 | `plans/` 计划与任务、后端代码、`docs/endpoints/modules/{代号}-api-and-sequence.md` | 起服务 + Swagger 逐接口对照 PRD 验收 |
| 4 前端计划+执行 | T4 前端变体（输入=接口契约）→ `/goal` 执行 | 前端代码 | 浏览器逐条对照 PRD 验收清单计数 |
| 5 查漏补齐 | T5 gap 规划 → `/goal` 执行 | 补齐计划与代码 | 同阶段 3/4 验收方式 |
| 6 回归修复 | T6 报障修复 | 修复代码 + 根因复盘文档 | 用户复测确认 |

#### 五条纪律（违反即返工）

1. **设计先行**：编码前必须产出设计文档并通过人工评审（门禁口令写进下一阶段提示词）
2. **PRD 生产级审查**：至少两轮独立审查，无新增问题才通过
3. **人工门禁不可跳过**：PRD / 设计文档 / 计划完成后必须停下等用户评审
4. **每任务测试先行、独立可验证、独立提交**：按经典 TDD（红-绿-重构）推进，测试 0 Errors、100% Pass 才能标记完成
5. **前端以接口契约文档为准**：禁止前端直接对着后端代码猜行为

> 阶段内的工程红线与操作手册见技术栈 skill：后端 `go-wind-admin-backend`（CRUD 11 步 SOP、gow/make 命令、生成代码禁区），前端 `go-wind-admin-frontend`（API Composable SOP、视图 SOP、新建模块 Checklist）。

---

## 三、目录结构

```
├── AGENTS.md / CLAUDE.md        # 代理强制规则：启动加载 manifest
├── .harness/
│   ├── manifest.json            # 约束清单（任务类型 → 约束文件 → 触发词）
│   ├── manifest.schema.json
│   ├── constraints/             # 约束文件（GLOBAL / TECH_STACK / PLAN / COMMIT / CODING / FEATURE / CODE_REVIEW）
│   │   └── tech_stack/          # 按域架构蓝图（backend.md / frontend.md）
│   ├── custom/                  # 项目特有约束（extend.custom_rules_dir）
│   └── skills/                  # skill 规范源（module-dev-lifecycle / go-wind-admin-backend / go-wind-admin-frontend）
├── .claude/
│   ├── commands/goal.md         # /goal 计划执行命令
│   └── skills/                  # 发现指针（指向 .harness 规范源）
├── .agents/skills/              # 发现指针（Codex 侧）
├── docs/
│   ├── prd/                     # 功能清单与 PRD
│   │   ├── backend-feature-list.md
│   │   ├── backend-prd.md
│   │   └── modules/             # 模块 PRD：{代号}-{模块}-prd.md
│   ├── dataflow/modules/        # 数据库设计+数据流：{代号}-db-and-flow.md
│   └── endpoints/modules/       # 接口契约：{代号}-api-and-sequence.md
├── plans/                       # 计划文档（PLAN.md 规则：plan-list.md + {计划ID}/tasks/）
├── src/
│   ├── backend/                 # Go/Kratos 后端（admin-service）
│   └── frontend/admin/vue-vben  # Vue3/Vben 前端
└── screenshots/
```

---

## 四、硬性约定速览

- **约束加载**：任何操作前先读 `.harness/manifest.json` 并加载对应约束文件；无法识别任务类型时加载 `GLOBAL.md` 并向用户提问
- **生成代码禁区（禁止手改）**：后端 `api/gen/go/`、`internal/data/ent/`（`ent/schema/` 除外）、`wire_gen.go`；前端 `src/api/generated/`——一律走 `gow` / `make` 重新生成
- **计划落盘**：计划必须放 `plans/` 并注册 `plan-list.md`，否则 `/goal` 拒绝执行
- **提交规范**（`COMMIT.md`）：中文提交信息，前缀 `feat:/fix:/refactor:/build:/docs:/test:`，标题 ≤50 字符，不加 co-author，每任务独立提交（测试与实现同 commit）
- **文档随行**：接口 / 数据模型 / 三方调用变更，提交代码前同步更新对应契约与计划文档

本分支保留组织权限版配套需求、计划、实现和测试。内部验收记录未收录。文档描述的验证步骤需在独立环境复核。
