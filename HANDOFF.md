# HR 项目移交索引

[听力筛查技术底座 · 两版源码和复用对照](references/hearing-screening/README.md)

本次为文档补交。项目源码沿用 02 停工快照。[02 移交说明](HANDOFF-02.md) · [计划总表](plans/plan-list.md) · [后端总 PRD](docs/prd/backend-prd.md) · [功能清单](docs/prd/backend-feature-list.md) · [01 界面整改批准版 v0.2](docs/prd/modules/ORG-01-组织与权限界面整改-v0.2-prd.md)

## 按材料查找

- [全部 PRD、业务分册与评审](docs/handoff/PRD.md) · [逐文件移交清单、来源和缺口](docs/handoff/全部资料.md) · [项目技术蓝图](docs/architecture/HR-技术蓝图.md)
- [01 组织与权限批准基线 v0.2](docs/prd/modules/ORG-01-组织与权限界面整改-v0.2-prd.md) · [22 条历史验收与后续说明](docs/handoff/01-验收范围.md) · [01 后端](plans/638767-20261221-plan.md) · [01 前端](plans/351322-20261221-plan.md)
- [02 后端 24 卡收尾](plans/126275/tasks/task-list.md) · [0023 HTTP 回执](plans/126275/验收/0023-http.json) · [来源、摘要与覆盖](plans/126275/验收/公开说明.md) · [P01～P25 联验矩阵](plans/126275/验收/0023-后端联验矩阵.md)
- [公共平台](plans/205963-20261218-plan.md) · [组织体验](plans/418422-20261220-plan.md) · [历史总 PRD](docs/history/hr-dev/docs/PRD/docs/prd/HCM人力资源系统产品需求文档.md) · [历史薪酬计划](docs/history/hr-dev/plans/170865-20261211-plan.md) · [历史页面目录](docs/history/hr-dev/docs/PRD/docs/design/pages.md)

01 的 v0.3、早期模块及历史方案均按原时点归档。126275 后端收尾、418255 的入口后端增量、104900 的页面交付为三个独立范围。详情设计汇编与测试设计都不能证明页面已实现。

## 02 员工与任职

| 计划 | 任务卡 | 状态与范围 |
| --- | --- | --- |
| [104900 前端计划](plans/104900-20261223-plan.md) · [清单](plans/104900/tasks/task-list.md) | [0001 接口](plans/104900/tasks/0001-104900-task.md) · [0002 路由](plans/104900/tasks/0002-104900-task.md) · [0003 花名册](plans/104900/tasks/0003-104900-task.md) · [0004 详情](plans/104900/tasks/0004-104900-task.md) · [0005 联验](plans/104900/tasks/0005-104900-task.md) | 5 卡 19 条原编号，0002 另有 3 条非编号补充。仅首批只读范围获准，详情及整体联验未交齐 |
| [418255 后端计划](plans/418255-20261223-plan.md) · [清单](plans/418255/tasks/task-list.md) | [0001 授权](plans/418255/tasks/0001-418255-task.md) · [0002 能力](plans/418255/tasks/0002-418255-task.md) · [0003 菜单](plans/418255/tasks/0003-418255-task.md) · [0004 契约联验](plans/418255/tasks/0004-418255-task.md) | 4 卡 16 条。停工清单记载前 3 卡完成，第 4 卡进行中。未代签 |
| [126275 后端基础](plans/126275-20261220-plan.md) | [任务清单](plans/126275/tasks/task-list.md) | [员工与任职 PRD](docs/prd/modules/PER-员工与任职-prd.md) · [数据流](docs/dataflow/modules/PER-db-and-flow.md) · [接口](docs/endpoints/modules/PER-api-and-sequence.md) |

### 详情页和测试设计

[详情设计汇编及缺口](plans/104900/0004-详情设计汇编.md) · [场景](plans/104900/场景.md) · [接口对照](plans/104900/接口对照.md) · [19 条映射](plans/104900/test-design/MAPPING.md) · [迟到响应验收设计](plans/104900/0004-late-detail-design.md)。未找到独立界面稿、可交互原型、详情补丁。测试设计仅供接续。

### 决定与执行状态

[前端执行](plans/104900/执行记录.md) · [前端联验](plans/104900/联验记录.md) · [D2 业务决定](plans/104900/D2-DECISIONS.md) · [契约](plans/104900/D2-CONTRACT.md) · [技术复审](plans/104900/D2-T3-append.md) · [后端评审](plans/418255/业务评审.md) · [后端执行](plans/418255/执行记录.md) · [联验对接](plans/418255/联验对接.md)

两计划正文保留送审时点。变动的任务状态与补充条款采用停工工作副本，历史送审状态不覆盖后续决定。内部索引增量已并入计划总表。核对使用的源文件 SHA-256 前缀如下。

| 来源 | 摘要前缀 | 收录边界 |
| --- | --- | --- |
| 104900 v1.0 附件与正文 | 04E94B80 · 189A7F09 | 计划、卡、场景、接口对照及后续执行记录 |
| 418255 T4 v1.0 附件与正文 | 186EB25E · D8282BE3 | 计划、卡、决定、联验说明及停工进度 |
| 19 条测试映射及迟到响应设计 | 32C0BF16 · 3FEE72FF | 仅文档，未收入夹具、账号、原始日志、源码副本或未审附件 |

上述摘要标识脱敏前输入，公开文档已移除或替换本机路径、内部消息编号和人员信息。历史记录中的命令和测试结论仅指当时版本，本次没有执行开发或业务验收。
