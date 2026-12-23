> 历史开发版本，仅供需求、设计与交付追溯。原样本、环境和内部附件不随包。状态按原文时点，不能据此判断本次源码已实现或通过验收。

# CORE · 核心人事、假勤与绩效数据设计与流程

| 项目 | 值 |
| --- | --- |
| 状态 | 待项目方确认数据库与数据流设计。确认后按独立任务实施 |
| 需求依据 | [人力资源规划](../../PRD/docs/prd/业务分册/01-人力资源规划.md) · [员工关系管理](../../PRD/docs/prd/业务分册/02-员工关系管理.md) · [排班考勤与假期管理](../../PRD/docs/prd/业务分册/07-排班考勤与假期管理.md) · [绩效管理](../../PRD/docs/prd/业务分册/05-绩效管理.md) · [总 PRD](../../PRD/docs/prd/HCM人力资源系统产品需求文档.md) · [RFC 01 任务](../../PRD/docs/rfc01/259282/tasks/task-list.md) |
| 技术底座 | [Protobuf + Kratos + Ent + Wire](../../PRD/docs/prd/技术蓝图与代码现状.md)，平台 Ent 连接 PostgreSQL，统一 Vben 管理端。SQLite 仅供隔离回归。新增版本化迁移与可重复合成夹具 |
| 相邻设计 | [PAY](PAY-db-and-flow.md) · [PLAT](PLAT-db-and-flow.md) · [配套业务](HRO-db-and-flow.md) |

## 1. 范围、现状与依赖

一期先建组织和实际雇佣，再以外部已核月工时接应计薪。首版试点为一个已签认法人、工资组及工资月。开发与验收先用合成双法人、同人复聘、并行雇佣和跨店支援。TODO-01/02/03 分别约束客户授权及账套、人员工时映射、计薪规则及来源签认。对当期实际适用的合同和奖金，0006 消费已核事实，完整签约、原生排班和评分后续展开。

目前薪酬服务的 `pay_scopes`、`pay_grants`、`pay_versions` 和 `pay_imports` 管 PAY 本域账套与已核输入。`SourceBundle` 可接收独立批准的 roster/employments/sources/baselines 及导入回执，`paycalc.Employment`、`Segment` 和 `Source` 已能保存稳定关系、分段、来源和成本分配。合成工资样本的输入可验证 PAY 消费契约。CORE 的组织主数据、雇佣权威、工时封存和绩效原生业务要按本设计单独交付。旧 GitHub 原型及其 240/241 算例只用于确定业务行为和回归反例，目标实现通过指定技术底座开发。

| 任务 | 对应需求及执行边界 | 依赖与交接 |
| --- | --- | --- |
| 0004 | ORG-01/02/06–08、PER-01–09、PER-10/11 的合同事实读取。树、实际主体、永久身份、有效雇佣、名册和入转调离 | 0001/0002 打底，0003 联验鉴权。向 0005/0006 输出发生时有效身份和组织，向 PAY 给授权范围 |
| 0005 | TIME-12–14。外部月工时预检、映射、独立核定、封存与替代 | 0003/0004。向 0007 交核定回执，向 0008 提供封存后变更及差量 |
| 0006 | PER-10/11、PERF-08–12 一期适用守卫，外部已批准奖金和经过核验的合同事实 | 0003/0004，涉及工时计量另联验 0005。REC/配套供核定依据，PAY 最终决定采用 |
| 0012 | ORG-03/04/05/09、PER-12 只读合同投影、TIME-01–18/20/21。TIME-19 按批准政策和适用范围核验 | 0005/0008 工程基线稳定后。电子签、设备、企业通知取 0016 的各渠道授权 |
| 0013 | PERF-01–14，含原生绩效全流程和双算法奖金 | 0006/0008。只有依赖出勤、加班、兼职工时的指标需 0012，其他来源独立验证 |

## 2. 组织、人事和名册数据模型

正式库存储类型以下按 PostgreSQL 列出。稳定键用 `text`，区别显示编码。组织与人事版本号 `bigint NOT NULL DEFAULT 1`，业务时间 `date`，动作时间 `timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP`。所有生效区间 `[valid_from,valid_to)`，结束为空表开放区间。表内 PK 和业务唯一默认非空，可选列单列声明。域表引用使用 `(group_id, id)` 复合键，传给 PAY 的 ID 保持稳定。所有版本保留 `created_by_person`、`created_at`、`basis_ref`。结构化观察附属字段可用 `jsonb`，主体、状态、关系和金额以列约束。历史资料归档以受限存储键及摘要引用。金额 `bigint` 最小币值和 ISO 币种，FTE/比率用签认定点整数，时长分钟整数。

| 对象与索引 | 关键字段与守卫 |
| --- | --- |
| `core_org_nodes`、`core_org_versions` | 节点 PK `(group_id,node_id)`，版本 PK `(group_id,node_id,revision)`。`node_type,parent_node_id,display_code,name,valid_from,valid_to,status`。树按发生日期查询。相同期间，同一编码命名空间无冲突。锁集团树根及待动节点，验证所有受影响有效期无环、父子同账套、父类型可承载子节点。停用后阻断新增任职，保留旧版本 |
| `core_legal_entities`、`core_responsibility_versions` | 实际主体与责任映射分别版本化。责任类 `employment/pay/tax/contribution/work/cost`，员工及场景可关联 `org_node_id,legal_entity_id,work_store_id,cost_center_id`。按 `(group_id,role,scope_key,valid_from)` 查找。多条同优先有效记录或缺映射进入待核，工作地变动按明确决定处理责任及分摊 |
| `core_people`、`core_person_aliases`、`core_identity_cases` | 人员 PK `(group_id,person_id)`，集团内永久编号唯一。别名按 `namespace,source,legal_entity_id,identifier,valid_from` 查询，文本保留前导零。身份案存候选引用、旧主体、目标主体、影响对象、案修订及批准回执。错误合并拆分发布新映射，已有确认记录按原键可追溯。当前访问按校正后的身份绑定授权裁剪 |
| `core_employments`、`core_employment_versions` | 真实关系根 `(group_id,employment_id)`，版本存 `person_id,legal_employer_id,relation_kind,payroll_group_id,valid_from,valid_to,status`。索引 `(group_id,person_id,valid_from)`、`(group_id,legal_employer_id,payroll_group_id,valid_from)`。复聘生成新雇佣，永久人号复用。并行雇佣各用独立关系 ID，重叠检查按同一关系根及适用业务约束执行 |
| `core_assignment_versions` | 任职与短借调引用同一实际雇佣，存 `work_store_id,org_node_id,position_id,source_order_id,fte_units,valid_from,valid_to` 和原/目标门店。工资交接门店与受益店分开，预留费用分摊版本。发生时合计按集团去重人头、关系数和任职 FTE 独立计算 |
| `core_personnel_requests`、`core_personnel_revisions` | 入职、转正、调转、晋升、支援、离职与复聘。存 `target_person_id,target_employment_id,effective_date,before_digest,requested_fields,authority_ref,workflow_id,expected_version,revision,state`。审批绑定修订。执行唯一键 `(group_id,request_id,revision,action)`。聘用来源唯一 `(group_id,offer_authority,accepted_offer_revision)`，以防重复到岗 |
| `core_roster_imports`、`core_roster_import_rows` | 复用 PLAT 模板和文件对象，记录 `sha256,schema_version,mapping_version,selected_scope,period`，行 PK `(import_id,row_no)`。各列记录缺列、空、显式清除、零或值和候选匹配。每行稳定来源键独立于文件名与摘要。按明确的提交边界原子导入，行结果留错误和影响摘要 |
| 二期部门、岗位、编制与外部对照 | `core_positions/position_versions` 保存序列、职级、资格及部门关联，`core_headcount_versions` 区分部门/岗位、人数及 FTE 与批准版本，`core_headcount_events` 按原预占、到岗占用、离职释放记录。`core_org_external_mappings` 保存连接、外码、内节点、生效版及事实来源。组织图是按发生日合成的权限投影 |

```mermaid
stateDiagram-v2
    state "草稿" as Draft
    state "待补匹配或凭证" as NeedsEvidence
    state "待审批" as Pending
    state "已批准待执行" as Approved
    state "已生效" as Effective
    state "执行受阻或待回读" as Blocked
    [*] --> Draft
    Draft --> NeedsEvidence: 匹配歧义、错期或必要材料不足
    NeedsEvidence --> Draft: 核准映射或补齐证据
    Draft --> Pending: 冻结人员、关系、日期、来源和影响
    Pending --> Draft: 退回或基线变化
    Pending --> Approved: 独立批准指定修订
    Approved --> Effective: 生效期及权限重核，关系任职并发安全写入
    Approved --> Blocked: 确认执行不成立或须查原命令
    Blocked --> Effective: 回读原命令已生效
    Blocked --> Approved: 确认未成功且基线未变，原命令可重试
    Blocked --> Draft: 关键事实变化，生成新修订
    Effective --> Draft: 发起新变更或受控更正
```

入职重核同一仍有效且按期接受的 Offer 修订、到岗事实、编制预占和实际适用合同条件。按期接受后约定晚于应答截止的到岗可按原有效接受版本执行。接受版撤回、真实雇主或生效日期变更时按影响重审。雇佣、任职、状态变更、命令号、审计及出站事件同事务落库。离职关闭关系有效区间并通知 TIME、REC、PAY 按各自权威处理已有任务和更正。已确认工资与工时引用保持原时点。历史读取以发生时节点、任职、雇佣为权威，权限以当前角色与授权期间覆盖交集裁剪。

## 3. 假勤核定与 PAY 对接

| 关系数据 | 关键字段、约束及查询 |
| --- | --- |
| `time_imports`、`time_input_rows` | 外部导入根与行，引用已验文件、模板、映射和证据。各行 `source_business_key,employment_id,store_id,metric,unit,value,grain,scope_from,scope_to,explicit_exception`。原日期与选月不符、关系跨出有效期、单位不明、日月差异及覆盖冲突各记独立错误。合法月度总量保留 `grain=month`，无卡及固定薪例外须签认 |
| `time_authorities`、`time_summary_versions` | 权威根 `(group_id,employment_id,period,metric,purpose)`。版本保存 `revision,parent_revision,old_value,new_value,delta,adjustment_kind,approved_by,state,digest`。索引 `(group_id,period,employment_id,metric)`。正式可采用指针从单一旧版 CAS 至新版，同事务登记受权回执和通知。负差允许，最终计量按指标验合法性 |
| `time_summary_components`、`time_adoption_refs` | 保存 `authority_id,revision,store_id,source_root_id,source_revision,coverage,grain,qty,unit` 及原凭据引用。互斥覆盖只加一次，与同范围母表确定主次。采用回执按权威根版本及具体消费者唯一，PAY 的原义务防重持续独立 |
| 0012 原生排班、原卡、日报 | `time_shift_versions`、`time_roster_revisions/slots`、`time_punch_events`、`time_exceptions`、`time_daily_revisions`。已发布排班冻结规则、岗位资格、班段、休息和时区。原卡按 `(connection_id,source_event_id)` 去重，保留原发生时间和接收时间。匹配及例外新建日报修订，保存原卡、经营日、民用日、班段、实际和已核分钟 |
| 0012 假期、加班与分配 | `leave_policy_versions`、`leave_entitlement_lots`、`leave_request_revisions`、`leave_allocations`、`overtime_roots/allocations`。记法域资格、权益年、授予源、额度、净工作范围、预占、实际核销、退回和延转。按 `(entitlement_root,lot_id)` 及加班事实根锁定分配。调休、现金、待定共用核定基础分钟，分配合计守恒 |

```mermaid
flowchart LR
    Import[一期已核外部表] --> Check[预检与人员匹配]
    Native[二期日报、实际已休和例外核定] --> Check
    Check --> Review[独立核定，冻结覆盖、粒度和依据]
    Review --> Seal[单一权威汇总修订]
    Seal --> Pay[PAY 读取、预演或正式采用]
    Seal --> Perf[PERF 读取核准指标]
    Pay --> Used[保留原采用回执]
    Seal --> Correct[替代、指定行或差量修订]
    Correct --> Check
    Used --> Locked[已锁薪沿原义务更正]
```

- 时间按 `[start,end)` 求交，跨午夜同时保存原时区与时间偏移，由发布政策确定经营日和日/月汇总归属。按小时假期取有效净工作时段与已核实际发生区间的交集，独立计量无薪休息及加班。固定薪与小时项分别给出授权覆盖。未来卡与缺卡保留未知，补签保存原证据并生成核准修订。
- 核定提交分别冻结当前组织映射、源行、指标单位、审批和覆盖。独立核勤人批准后，锁权威根并重核同人别名、关系状态及父版本。同一工作归属重复导入、母表与分店重叠、旧预演及权威重复占用均走待核或拒绝。整段替代、局部覆盖与正负差量保存在不同字段，工资选择实际新值或差量时带采用意图。
- 月度匹配到多段时薪且无分段权威量，打回核勤负责人补签认分段、获批分摊或业务授权的核定替代量。不给月量伪造日卡、自动比例拆量或补零。用户编辑跨店排班、互换或借调时锁双方人及目标班段，检查已批休假、资格和当期容量，以同一批准一次生效。
- 请假 `草稿 → 待批预占 → 已批未休 → 已实际核销`。拒绝、撤回释放同一预占。部分销假只冲回原分配对应的基础量，拆分后的实际核销与留存额度守恒。已被采用的核定事实发出替代或更正候选。未批准或仅审批未发生的数据只有各自状态的视图。
- 给 PAY 的批次输入沿 `SourceBundle` 绑定稳定 `employmentId/personId` 与 approved roster。`Segment` 仅由获批有效薪资参数和真实雇佣片段合成交给 PAY，并带 `profileVersion/approvalRef`。核定来源映射为 `Source` 的 `obligationId/sourceId/version/approvalRef/start/end/state/unit/value/currency/documentDigest/documentRow`，已核观察窗口用 `observationStart/End`。`value=nil`、明确 0 与不适用独立。来源权威、粒度、工作归属和审批保存在 CORE 回执，通过版本引用回读。CORE 的完整输出契约含实际用工主体、发薪主体、期间、用途及版本清单，PAY 批次继续以当前批准输入权威决定正式结果。

## 4. 绩效、申诉与奖金版本

| 对象 | 完整办理的字段、版本及唯一约束 |
| --- | --- |
| `perf_indicator_versions`、`perf_fact_versions` | 指标键、适用组织与期间、目标、单位、分母及来源权威。事实按源业务键和修订唯一，区分未知、真实零、豁免、新店保护及待核。营运版本和 TIME 核定事实分别追溯 |
| `perf_plan_versions`、`perf_participation_segments` | 组织或个人考核、人群、权重、岗位/职级、实际责任门店及分摊、资格观察日、分母、周期、评分链和发布策略。按组织人事生效段冻结负责对象，不用当前店覆盖历史科目 |
| `perf_score_revisions`、`perf_publications`、`perf_appeals` | 自评、互评及主管分表，任务签名、原分/校准分、等级及依据。批准版、对本人发布、通知回执、本人已读及申诉各自记录。按 `(person,plan,publication_revision)` 授权读取，匿名评分需单独赋权揭示评分来源 |
| `perf_award_roots`、`perf_award_versions`、`perf_pool_allocations` | 父义务按已签认评估期、奖金类别、目标真实雇佣和发放规则标识，算法版本与导入文件名不改变根。A/B 各带输入指纹、资格、金额、成本和受纳审批。正式方案由一个独立获批指针选择，奖金池冻结参与人、总额、份额和舍入尾差。发放币种独立分簿 |

组织评价先经过指标核对、目标承诺、证据归集，再按配置完成自评、互评及主管评分。校准保留原分。结果独立批准并向授权对象发布。申诉受理后暂停受影响奖金，纪律或资格异常仅阻断关联项目。结论须独立复核并产生新已发布成绩或保留原版与原因。A 逐月按有效人事片段算月金额再汇总，B 先聚合达成率再按批准观察日职级和基准计价。对比视图冻结同一来源、评估和发放期间及舍入方式。只发布一条有效正式候选，另一方案保留对照。已采用或已锁工资更正沿同一父义务和批准新目标进入 PAY 差量，实付及占用由资金权威回读。

## 5. 授权、幂等与证据

- PLAT 校验当前会话、角色、动作、字段、代理有效期和观察日对象的授权交集。集团 HR、门店 HR、核勤、评分人、财务和本人各自最小范围。全貌、搜索、合计、导出、原始附件、旧深链和后台任务都按同一授权裁剪。配置及审计权限与工资金额权分开。本人仅访问当前身份正确绑定的历史雇佣许可对象。
- 所有高风险命令重核期望修订和同一自然人的独立复核条件。事务先锁稳定主体/关系/权威行，再按稳定键顺序锁依赖，重核覆盖、前置有效版和所持授权。命令按账套和请求号唯一，存参数摘要及原回执，同号同参依当前权重新读回，同号异参拒绝，其他命令也受业务唯一约束防重。审批执行、领域数据变更及事件入同事务，出站独立回读。已归档版本追加新修订维持历史。恢复时按权威指针、队列租约和历史引用抽查。
- 每次验收记录需求 ID、提交、环境、动作角色、匿名样本及实际结果。运行日志只计路由模板、错误码、耗时和允许的请求/任务标识。附件材料和对象映射在域审计或授权回执中引用。真实数据按正式授权逐项放行。

| RFC | 必须实跑的正反例与证据 |
| --- | --- |
| 0004 · G01 | 双法人、同名异人、字符串 `0007`、复聘、跨店支援与并行雇佣。读历史组织与实际关系。重复导入、错主体、工号歧义、同人权限访问及撤权测试，验证列表、搜索、深链和真实导出。拿到浏览器与 API 记录、匿名预检行号和命令回执 |
| 0005 · G02/G03 | 两个互斥门店各 20 与 10 小时形成 30 小时，同范围母表不重复计。月中调薪无分段受阻，改名与并发封存只有一个有效结果。用 V2 替代后旧结果可追，锁薪更正不覆盖原批。用真实 PAY 试算验证来源版与合计 |
| 0006 · G02/G06 | 试点有效合同参数、独立现金补贴、已核外部奖金同一义务防重。错雇佣和过期冲突拦截，未采用候选及影子预演无正式影响，锁后新修订仅作为更正输入。以签认状态区分隔离用例和客户口径 |
| 0012 · G01/G04 | 历史组织图、停用岗位、招聘预占转换、外码同码歧义、独立合同台账回读。双班与跨午夜、重复/迟传原卡、互换、部分销假、调休现金守恒，日月报真实下载及源卡追溯。核定改版后旧正式工资原样保留 |
| 0013 · G05/G03 | 同一合成输入对照 A/B、法人/跨店职级片段、缺项与真实零、奖金池尾差、越权分组索引、申诉待核及独立发布。用同一父义务通过 PAY 实跑正式采用与净差，检查本人仅能读取已发布结果 |

开发验收需要真实前后端业务办理和观察版本。客户双跑需要 TODO-01/02/03 相应签认。通道事件需要 0016 适用授权和权威回执。设计审查应明确确认时点和日期、自然人纠错流程、对账一期模板、TIME 权威覆盖规则及 PERF 观测归属的生效依据。
