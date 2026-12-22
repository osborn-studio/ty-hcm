# PER 员工与任职 · 数据库与数据流设计

**B2 首批 · T3 · v0.1 · 2026-12-20 · 设计评审通过**

[已通过的 PRD v0.3](../../prd/modules/PER-员工与任职-prd.md) · [总 PRD](../../prd/backend-prd.md#m2) · [技术蓝图](../../architecture/HR-技术蓝图.md) · [组织设计](ORG-db-and-flow.md) · B2 交接（内部材料未收录）

## 1. 本轮决定

甲店员工 16 日调乙店，20～22 日支援丙店。人事实际办理一笔调动和一笔借调，系统保留一个永久人员号、一份雇佣、三个任职段。工资预检能查到三段各自的组织、岗位、名额和工资组依据，同一核准份额最多计一次。该员工离职复聘沿用永久号，新建雇佣与任职。更改账号部门只影响 Holo 目录。

- B2 覆盖 PER-01～09 和 RPT-03 人员导入预检，交付终点为人工入职到可追溯的分段名册。正式合同、锁薪、排班、编制预算和招聘接入分别留在原批次。缺少已批准来源或独立复核时停在待核。
- 企业内共享人员、雇佣和任职。账套限定办理、可见范围和主核算责任。另一账套通过授权看到同一段，禁止克隆人员或占用。平台租户仍隔离客户，集团沿用 Holo 树根。
- 本文的新增表、约束与流程均为设计。未生成迁移、接口或业务代码。PRD 与本设计已分别通过评审。2026-12-20 用户回复“没问题 可以继续”，进入 T4 后端计划编制。后续计划单独评审。

### 评审时重点核对

| 需要确认的取舍 | 设计建议 | 对实际办理的影响 |
| --- | --- | --- |
| 身份和账套 | 企业内共享永久人员号，账套单独授权 | 同一人跨两账可追溯，系统不能通过查重泄露隐藏关系 |
| 调店和借调 | 调店新立主职段，借调引用原段和同一份额 | 支援店有自己的依据，集团人数和 FTE 不翻倍 |
| 缺编制或核算依据 | B2 允许引用已批准外部依据，必须能定位到名额单位、任职和有效期 | 缺证可存草稿和待核，不能直接在职或签发工资预检文件 |
| 人事生效与工资 | 批准后到期复核，分段名册和交接回执作为当前终点 | 招聘、发薪、锁薪和完整编制分别验收 |

拟新增 20 张表。人员及核验 5 张，雇佣和任职依据 5 张，受理、防重、变更及交接 5 张，批次和交付 5 张。继续使用公共工作流和组织表。新增字段均在 PER 表，旧表仅拟增加一个限定 PER 的请求唯一索引。

## 2. 已有能力与接入边界

| 现有实现 | B2 如何接入 |
| --- | --- |
| [Holo 组织版本](Holo-205963-组织版本.md)、[组织约束](../../../src/backend/app/admin/service/internal/data/migrations/0005_org.sql) | 用 sys_org_units 稳定号、hcm_org_version 有效版本及 sys_positions 岗位。组织跨期时按版本切片，不能以当前树填旧月份。组织移动、停用、岗位停用也应反查正式及预约任职，双方写入共用锁和影响预检 |
| [企业用户](Holo-205963-企业用户.md)、[身份表](../../../src/backend/app/admin/service/internal/data/ent/schema/hcm_identity.go) | hcm_assignment 记录成员的角色分配。正式任职另有段号。hcm_person_binding 以用户和关联时段管理，表中无 tenant_id。先核 sys_memberships 租户和账号，再查有效绑定与企业内可信人员映射。绝不按姓名或全局字符串直接联接 |
| [权限判定](Holo-205963-五维授权.md)与 hcm_account_epoch | 四个预设和企业自建角色走同一路径。新增人员资源、动作、字段、范围和流程节点。一次决定须由同一完整来源覆盖，拒绝优先。人员与账号可彼此独立存在 |
| [表单与执行](Holo-205963-审批与执行.md)、[流程表](../../../src/backend/app/admin/service/internal/data/ent/schema/hcm_flow.go) | 继续使用 hcm_flow_rule、hcm_case、hcm_revision、hcm_task、hcm_execution、hcm_command、hcm_event、hcm_file_ref。复用 flow、flowroute、flowstore 规则和状态。人事服务单独实现表单校验、人员回避、作用域和生效事务，禁止把人员数据传给组织 CREATE/MOVE 处理器 |
| [引用校验](../../../src/backend/app/admin/service/internal/orgfacts/reference.go)、[汇总](../../../src/backend/app/admin/service/internal/orgfacts/summary.go)、[份额](../../../src/backend/app/admin/service/internal/orgfacts/fte.go) | orgfacts 为只读计算。CheckReferences 只检查输入期的交集，Summarize 按输入行计段，validLoans 允许可见集合缺原职。生效前须核完整时间线和原段，再向用户投影可见部分。汇总只传去重后的任职事实，禁止传工资明细切片 |
| [账套映射](../../../src/backend/app/admin/service/internal/data/migrations/0004_books.sql) | 对业务、组织与祖先展开 hcm_book_org，按日历、映射时刻拆分，核对唯一 PRIMARY。直接组织的排他约束不能代替对包含下级的实际覆盖检查 |
| [受理唯一键](../../../src/backend/app/admin/service/internal/data/migrations/0003_flow.sql)、[执行资格](../../../src/backend/app/admin/service/internal/directory/workflow_execute.go) | 现有唯一索引含 object_key，PER 要求同一请求号换对象也冲突。增加仅限 PER 的较严索引。沿用当前人员、成员和原绑定的复核，额外校验冻结身份及执行服务资格 |

采用现有 Protobuf 契约、Kratos 服务、Ent 仓储、Wire 装配、PostgreSQL 事务。Vben 通过生成客户端办理。服务端从会话取得企业、账套、用户、成员和绑定，独立校验操作者、代理、业务对象与处理方。禁止复制 Holo 工程配置、另建组织树或把文件样本当正式人员源。

```mermaid
flowchart TD
    A[现有账号和核准人员源] --> B[企业内查重与人工核验]
    B --> C[固定表单与独立审批]
    D[组织版本和账套映射] --> C
    C --> E[到期复核原修订与授权]
    E --> F[同一事务写入人员 雇佣 任职 占用及回执]
    F --> G[按日读取和按月切片]
    D --> G
    G --> H[获权名册及异常清单]
    H --> I[主核算账套签发分段文件]
    F --> J[交接事项及原编号回查]
```

## 3. 数据字典

### 3.1 约定

遵循 [Ent 公共列](../../../src/backend/app/admin/service/internal/data/ent/schema/hcm_common.go)。下表名称均为完整物理表名。每个字段组的中文说明也是拟写入 Schema 的注释。除 `?` 和明确默认值外，列均 NOT NULL、无默认值。空白必填键禁止入库。

| 标记 | 展开和约束 |
| --- | --- |
| T | 每表均含 `id bigint` 数据库生成正数主键、`tenant_id bigint` 企业、`created_at timestamptz` 默认 CURRENT_TIMESTAMP。唯一 (tenant_id,id)。tenant_id 取已开通的企业，逻辑校验平台当前租户 |
| B | 在 T 上加 `book_id bigint` 办理账套，外键 (tenant_id,book_id) → hcm_book(tenant_id,id)，唯一 (tenant_id,book_id,id) |
| V | `version bigint` 乐观版本默认 1、`updated_at timestamptz` 默认 CURRENT_TIMESTAMP。按旧版条件更新并加 1，影响行数须为 1 |
| D | `valid_from date` 生效日、`valid_until date?` 首个失效日。数据库半开区间，非空上界严格大于下界。空上界只许长期末段 |
| R | `revision_id bigint` 生效或发起本记录的 hcm_revision。B 表按企业、账套、修订复合外键。T 表另带 `origin_book_id bigint` 与企业、修订复合引用，记录原办理账套，不限制其他账套按权读取 |
| 类型 | K 为 varchar(64)，L 为 varchar(128)，S 为 varchar(24)，H 为 varchar(64) 的内容摘要。P 为平台标识 bigint，范围 1～4294967295。I 为正 bigint，N 为 integer，Z 为 timestamptz，J 为 jsonb。十进制字段用 varchar(30) 无符号十进制原文，最多 20 位有效数字和 8 位小数，按 [定点实现](../../../src/backend/app/admin/service/internal/orgfacts/decimal.go) 比较，拒绝指数、精度溢出及隐式舍入 |
| 索引及引用 | U 为唯一，I索 为普通 B-tree，X 为 btree_gist 区间排他，除特别说明均以前缀 tenant_id 开始，B 表再加 book_id。下文“企业唯一”明确不带 book_id。所有本模块外键默认带企业，同账套 B→B 再带账套，禁止级联删除。跨账套引用必须显式带原账套或使用企业内唯一的目标。标“逻辑”的外部编号需核准目录及时态校验 |
| 敏感字段 | J 仅容纳按版本校验的结构，限制大小并采用字段白名单。原件保留受控文件引用及版本。需留存的敏感内容用已核准的加密存储和密钥版本，查重使用隔离于企业与证件类型的受控匹配标识。原件、明文证件、银行卡、工资不得进索引、审计详情、错误或日志。没有可用安全存储时停办相应动作 |

表格中的外键目标短表名省略 `hcm_per_` 前缀。排他键 D 均使用 `daterange(valid_from,valid_until,'[)')` 的重叠运算，其余列比较相等。业务状态由服务校验，迁移以 CHECK 限定值域。

### 3.2 人员、号码与身份更正

| 表与公共列 | 专有列及含义 | 索引和引用 |
| --- | --- | --- |
| hcm_per_person · T V R | person_key K 稳定人员键，person_no K 永久号，display_name varchar(120) 姓名，note varchar(500)? 备注，state S 正常 ACTIVE 或被合并 MERGED，canonical_id I? 保留人员，proof_ref L 核验依据 | U(person_key)，U(person_no)，I索(display_name,id)。canonical_id 自表外键，只能指向另一有效根，禁止链环，旧编号永不再分配 |
| hcm_per_identifier · T V D R | person_id I 归属人，kind S 工号 STAFF、外部号 EXTERNAL、历史键 LEGACY、核验标识 VERIFIED，namespace K 编号域，source_key K 来源域，value_key L 文本号或查重标识，proof_ref L 核准依据，replaced_by I? 更正修订 | person_id → person。X(kind,namespace,source_key,value_key,D) 限未被替代行。I索(person_id,kind,valid_from)。工号域为公司，外部号再分来源，证件按企业及类型。采用明确的内部域常量，禁止空值绕开排他 |
| hcm_per_policy · T D | kind S 编号、匹配、模板或批准来源，policy_key K 规则号，revision_no I 版本，spec J 经核准的格式、适用对象和校验配置，approval_ref L 审批依据，digest H 版本摘要 | U(kind,policy_key,revision_no)，X(kind,policy_key,D)。仅允许白名单配置，不存脚本或口令。按批准来源载入，配置重叠或模糊命中一律待核 |
| hcm_per_counter · T V | series_key K 永久编号序列域，next_value I 下一个序号，policy_id I 当前编号规则 | U(series_key)，policy_id → policy。格式调整沿用原序列，锁行后分配。唯一索引兜底，失败回滚，历史号不能让渡 |
| hcm_per_resolution · B R | ordinal N 正序项号，kind S 合并、拆分、号码或归属更正，target_type S 对象类别，target_key L 稳定对象号，old_person_id I? 原人，new_person_id I? 新人，before_ref L 原版依据，after_ref L 新版依据，proof_ref L 复核凭证 | U(revision_id,ordinal)，I索(target_type,target_key,id)。两个人员引用均指向 person，至少一端存在。对象按白名单逻辑引用号码、绑定、雇佣、任职或交接。仅追加，不覆盖原关系历史 |

旧账号采取显式桥接。按企业、绑定证据、来源人员键和观察日查 LEGACY / VERIFIED 对照，再解析唯一有效人员。本人查询必须同时命中当前绑定。未命中不自动建档，冲突只向有权人员给出受控跟踪号。企业内查重不受当前账套筛选限制，返回脱敏候选前再次核权。合拆逐项登记旧值和新归属，原批准号及原始快照不变。更正时保留旧行并以 replaced_by 标记替代修订，该字段统一为同企业 hcm_revision.id 的逻辑引用，核对来源账套和更正权限。历史回看按原修订和替代链还原，当前统计按获批新归属，封存期仅生成更正交接。

### 3.3 雇佣、任职与名额

| 表与公共列 | 专有列及含义 | 索引和引用 |
| --- | --- | --- |
| hcm_per_employment · T V D R | employment_no K 雇佣号，person_id I 现归属，employer_key K 实际雇主，relation_kind S 关系类型，relation_proof L 独立用工凭据，exit_ref L? 离职单，last_event_id I 最新生效事件 | U(employment_no)，U(employer_key,relation_proof)，I索(person_id,employer_key,valid_from,valid_until)。person_id → person，last_event_id 逻辑引用 hcm_event。无账号外键。雇主按生效责任来源核验 |
| hcm_per_term · T D R | employment_id I 雇佣，axis S 试用状态、职级或待遇依据，value_key K 状态或受控版本号，proof_ref L 依据，replaced_by I? 更正修订 | employment_id → employment，X(employment_id,axis,D) 限未替代行。状态轴为 PROBATION 或 REGULAR，待遇只记正式来源引用，不存工资金额 |
| hcm_per_segment · T V D R | segment_no K 稳定段号，employment_id I 雇佣，kind S 主职 PRIMARY、兼职 PART_TIME、支援 SECONDMENT，parent_id I? 派出段，org_id P 所属组织，worksite_key K 实际工作地，site_zone K 属地时区，position_key K 岗位，share_key K 份额，fte varchar(30) 核准量，quota_key K 名额，occupancy_key K 本段占用依据，pay_group K 工资组，payor_key K 发薪方，currency varchar(3) 大写币种，proof_ref L 核准引用，replaced_by I? 更正修订 | U(segment_no)，U(employment_id,id)，X(employment_id,D) 限未替代主职。parent_id 与 employment_id 复合引用同雇佣段，只有支援必填。org_id → sys_org_units(tenant_id,id)。I索(org_id,valid_from,id)，I索(employment_id,valid_from,id)，I索(pay_group,payor_key,valid_from,id)，I索(parent_id) |
| hcm_per_basis · T D R | segment_id I 任职段，kind S 组织版本、岗位、名额、工资组、责任或成本，source_key K 来源，object_key K 引用对象，source_version I 核准版本，evidence L 凭据，facts J 该类冻结字段，digest H 内容摘要，replaced_by I? 替代修订 | segment_id → segment，U(segment_id,kind,source_key,object_key,source_version,valid_from,revision_id)。I索(kind,object_key,valid_from)。X(segment_id,kind,D) 限当前 ORG、POSITION、QUOTA、PAY_GROUP。责任按职责、成本按来源与中心另核 |
| hcm_per_seat · T V D R | segment_no K 预留段号，quota_key K 批准名额，unit_key K 该名额的可占单位，occupancy_key K 占用凭据，share_key K 份额，amount varchar(30) 核准占量，state S 预占 HELD、实占 USED 或释放 RELEASED，segment_id I? 实占段，release_ref L? 释放依据，released_at Z? 释放时刻 | U(revision_id,segment_no)，I索(segment_no)，X(quota_key,unit_key,D) 限 HELD、USED 或 segment_id 非空的已释放实占历史。segment_id → segment 且同段号，预占时为空。单份额额度按批准的唯一单位占用，禁止客户端自行生成单位 |
| hcm_per_effect · B R | source_system K 来源系统，source_kind S 业务类别，source_key L 原来源行或业务义务，source_version K 核准版本，digest H 内容，execution_id I 生效指令，result_ref L 结果，applied_at Z 生效落库时刻 | 企业唯一 (source_system,source_kind,source_key,source_version)，I索(revision_id)，I索(execution_id)。execution_id → hcm_execution，核同一修订。一条指令有多来源时每行独立防重，全部同事务 |
| hcm_per_access_link · B V | employment_id I 授权依据雇佣，kind S 分配、直授或委托，grant_row_id I 原记录，command_id I 授予命令，proof_ref L 授予依据，ended_at Z? 结束时刻 | employment_id → employment。U(employment_id,kind,grant_row_id)，I索(kind,grant_row_id,ended_at)。command_id → hcm_command。按类型逻辑引用同企业同账套 hcm_assignment、hcm_direct_grant 或 hcm_delegation。独立管理权不推定属于某雇佣 |
| hcm_per_handoff · B V R | employment_id I? 目标关系，kind S 交接对象，source_item L 来源项目，period_key K 期间，owner_key K 责任人或受控队列，instruction_key L 稳定交接号，state S 状态，payload_ref L 明细引用，receipt_ref L? 下游回执，prior_id I? 原项，attempt N 默认 0，next_check_at Z? 核验时刻 | employment_id → employment，prior_id 自表引用。企业唯一 (instruction_key)，U(revision_id,kind,source_item,period_key)，I索(state,next_check_at,id)。无雇佣时须有人员纠错对象。独立外部调用只消费已提交的交接 |

**受理与业务来源。** 人事原单的 object_key 对应唯一业务义务，禁止以人员号独占其全部申请。为跨账套阻止同一来源并发受理，增加以下逐来源登记。它和 effect 分别回答“谁正在办”和“是否已生效”。

| 表与公共列 | 专有列及含义 | 索引和引用 |
| --- | --- | --- |
| hcm_per_claim · B V R | source_system K 来源，source_kind S 类别，source_key L 业务行，source_version K 本次源版本，digest H 内容，state S 在办 OPEN、采用 APPLIED 或释放 RELEASED，closed_at Z? 结束时刻 | 企业内仅 OPEN 行 U(source_system,source_kind,source_key)，U(revision_id,source_system,source_kind,source_key)。冻结提交时登记，退回、撤回或已封止终止才释放，生效与 effect 同事务转采用。已生效来源再次提交须先核对原结果 |

**版本与历史。** 任职段业务属性变化时，截短旧段、接续新段。相同业务属性下单纯依据换版仅拆 basis。首笔创建保留 R，后续对人员、雇佣、任职和占用的每次修改均在同事务追加 hcm_event 和下表的变更记录。撤销错误段时不删段，保留替代标志。修订快照、前后记录和原始证据按受控留存期可还原任意已签批次。

| 表与公共列 | 专有列及含义 | 索引和引用 |
| --- | --- | --- |
| hcm_per_change · B | command_id I 受理，revision_id I? 业务修订，object_kind S 表类别，object_id I 记录，object_version I 结果版本，before_ref L? 受控前像，after_ref L 受控后像，event_id I 审计事件 | 企业唯一 (object_kind,object_id,object_version)，I索(revision_id,id)。command_id、revision_id、event_id 指向 hcm_command、hcm_revision、hcm_event。修订使用同账套外键，事件以 (tenant_id,event_id) 复合外键引用并核同账套和命令。仅备注等无需审批的动作可无修订。前后像只在受保护存储留存，写入失败全事务回滚 |

**有效日期。** 人事页面与文件输入止日含当天，入库边界统一换算为首个失效自然日，随后交 orgfacts.Period 直接使用，显示时减一日。转换集中在同一个适配处，禁止重复加日、按 24 小时平移或对永久有效写极大日期。无法表示下一自然日的输入拒绝。企业时区定位组织版本，工作地保留属地日历及发生时点，工资期间按 hcm_book.time_zone 取月首至下月首当地零点。账套责任按时刻生效，月内切换若切入同一自然日须有核准的日归属，无法消解则待核。

**连续性与占用。** 对同一雇佣按日期排序，主职首段起点等于雇佣首日，前段上界等于后段首日，末段上界与雇佣一致。兼职和支援均须被雇佣覆盖。相同雇主重叠默认拒绝，平行关系须逐笔验证不同批准依据。支援必须引用同一雇佣非支援原段，整体被覆盖，份额、FTE、工资组、发薪方、币种相同。接收店须给出专属岗位和可核的共用占用凭据，指回原额，不新写第二笔实占。支援跨越调动边界时重核两侧并分别关联。

岗位、名额、工资组、职责按完整任职期核唯一连续覆盖。basis 的组织字段固化版本 ID、稳定号和生效日。岗位含平台岗位 ID 及版本。名额含岗位、占用号、批准单位和限额。工资组含发薪方与币种。成本含对象、来源、中心、币种和原始比例，逐切片之和为 1。外部编号均为受控逻辑引用，禁止由客户端自证。对无截止段，末项依据必须覆盖开放上界。既有 [Period](../../../src/backend/app/admin/service/internal/orgfacts/period.go) 的查询范围要求有限上界，因此写入另做全段连续性检查，包括末段是否无界，再对有限切片调用原校验。截止未获批准只能待核。

### 3.4 预检、导入和交付

| 表与公共列 | 专有列及含义 | 索引和引用 |
| --- | --- | --- |
| hcm_per_batch · B V | kind S 导入、当前查询导出或工资预检，owner_id P 发起账号，binding_id I 原绑定，command_id I 受理，scope_digest H 同类任务范围，snapshot_version bigint 非负读取事实版本，criteria J 冻结筛选、期间、模板、映射、源版本及权限上限，digest H 输入摘要，state S 已接收、预检中、待确认、处理中、完成、失败或失效，expires_at Z 预检或取件截止，finished_at Z? 完成，lease_until Z? 处理租期 | U(command_id)，活动任务 U(kind,scope_digest)，I索(owner_id,created_at,id)。command_id → hcm_command，(binding_id,owner_id) → hcm_person_binding(id,user_id)，再核当前成员 |
| hcm_per_group · B V | batch_id I 批次，group_key L 独立提交单位，digest H 组内容，state S 待核、合格未选、已选、已受理、失败或已生效，selected_at Z? 明确选择时间，case_id I? 生成原单，revision_id I? 对应修订，issue_code K? 原因码 | batch_id → batch，U(batch_id,group_key)，I索(batch_id,state,id)。指向 hcm_case、hcm_revision，核同原单。历史采用也须先生成复核单 |
| hcm_per_item · B | group_id I 归属组，source_system K 来源，source_kind S 类别，source_key L 业务行，source_version K 来源版本，sheet_key L 表，row_no N 文件行号，digest H 标准化内容，data_ref L 受控数据引用，issues J 安全列号、错误码和改正方式 | group_id → group，U(group_id,sheet_key,row_no)，I索(source_system,source_kind,source_key,source_version)。保留错误行供报告，未解析的键仅作本批占位，不得进入生效防重表 |
| hcm_per_artifact · B V | batch_id I 批次，kind S 原文件、错误报告、名册或清单，file_id P 文件，file_version K 文件版，digest H 内容，manifest J 受理和生成权限、列、依赖摘要与数量，state S 可取、已签发、失效或已清理，expires_at Z? 取件截止，archive_ref L? 归档凭证 | batch_id → batch，U(batch_id,kind,file_id,file_version)，I索(state,expires_at,id)。file_id 为受控文件逻辑引用，需核版本和所属主体。表单附件仍走 hcm_file_ref |
| hcm_per_slice · B | batch_id I 导出批次，ordinal N 行序，segment_id I 父任职，segment_version I 事实版本，from_day date 交集首日，until_day date 交集首个失效日，primary_book_id I 主账套，basis_ids J 核准版本集合，source_ref L 原单，row_digest H 内容，snapshot_ref L 不可变受控行 | batch_id → batch，segment_id → segment，primary_book_id → hcm_book。U(batch_id,ordinal)，U(batch_id,segment_id,from_day,until_day)，I索(segment_id,batch_id)。只保存有效交集，异常行另入报告 |

未正式签发的预检文件和临时内容暂定 24 小时有效。预检凭证至该截止和依赖最近变更时刻的较早者失效。正式文件、身份资料和变更前后像按企业批准的留存规则处理，不能随临时目录清扫。临时文件失效保留受理记录和非敏感摘要。

## 4. 从申请到生效

### 4.1 经办、审批、执行各自负责什么

```mermaid
stateDiagram-v2
    [*] --> DRAFT
    DRAFT --> VOID: 经办人确认作废
    DRAFT --> PENDING: 预检通过并冻结修订
    PENDING --> RETURNED: 独立退回
    PENDING --> WITHDRAWN: 经办人撤回
    PENDING --> BLOCKED: 失权或无唯一处理人
    BLOCKED --> PENDING: 原规则重验并换代
    BLOCKED --> RETURNED: 有权例外退回
    BLOCKED --> WITHDRAWN: 经办人获权撤回
    PENDING --> APPROVED: 最后节点批准
    RETURNED --> DRAFT: 另起修订
    WITHDRAWN --> DRAFT: 另起修订
    VOID --> [*]
    APPROVED --> [*]
```

以上为 hcm_revision.approval_state。退回与撤回后保留旧修订，新修订递增并关联 previous_id。原申请、提交人、被代理人与实际审批人按核准自然人及旧别名做自审回避。每次审批都检查冻结规则、当前权限、任务代次和代理范围。撤回与批准只允许一次条件更新成功。原指派失效仅能按原规则恢复，切换指定人、流程或目标角色须重送。

```mermaid
stateDiagram-v2
    [*] --> READY: 批准并建唯一指令
    READY --> CHECKING: 到期复核通过后派发
    READY --> BLOCKED: 不具备执行条件
    CHECKING --> CHECKING: 回执未知只查原号
    CHECKING --> BLOCKED: 已确认未执行并封存本次尝试
    BLOCKED --> READY: 原绑定恢复且复核通过
    BLOCKED --> TERMINATED: 永久失效且已封止
    BLOCKED --> APPLIED: 封止期间核得原成功回执
    CHECKING --> APPLIED: 核到唯一成功回执
    TERMINATED --> [*]
    APPLIED --> [*]
```

以上为 hcm_execution.state。批准和创建 READY 同事务。原人原绑定、当前成员、账号状态、授权上限、身份代次和执行服务分别复核。账号换绑、继承旧登录、换人接手均不得沿用旧批准。临时停用恢复后需核清身份和权限，旧会话始终失效。依照 [原执行状态机](../../../src/backend/app/admin/service/internal/flow/execution.go)，尚未派发的受阻指令可在本地终止。已有投递尝试的须先登记终止意图，再核处理方的整条指令封止证明。核清前禁止恢复、释放或重派。若此时核得权威成功回执，按 APPLIED 补记结果，后续走更正。终止前核对离职或绑定终止依据、独立处置权和原因，确认未生效且旧指令已封止。接任人取得独立授权后另立关联修订。生效后的更正另建 correction_of_id 原单。审批受阻和执行受阻在不同表，不能跨状态恢复。

### 4.2 人工入职与现有组织的衔接

```mermaid
sequenceDiagram
    actor HR as 人事经办
    participant PER as 人事服务
    participant H as Holo和批准来源
    participant WF as 公共审批
    participant DB as PostgreSQL
    HR->>PER: 建草稿并提交核准来源
    PER->>H: 查重 核授权 读取组织和有效依据
    PER-->>HR: 预览缺口和影响
    HR->>PER: 携带修订和预览证明确认
    PER->>WF: 冻结修订和提交身份
    WF->>DB: 落原单 任务 必需预占与审计
    WF->>DB: 独立批准并登记待执行指令
    PER->>H: 到期再核到岗 绑定 依据和范围
    PER->>DB: 锁冲突对象并校验版本
    alt 核验全部通过
        PER->>DB: 原子写入人员 雇佣 首职 占用 结果和审计
        PER-->>HR: 按权回读生效结果
    else 冲突或凭证缺失
        PER->>DB: 不写正式关系 记录受阻原因
        PER-->>HR: 返回可见问题与跟踪号
    end
```

1. 新段标识在保存草稿时由服务端预留并写入版本化 payload。预览仅计算，禁止编号、名额或原单写入。草稿中的段标识供核准源绑定 POSITION、QUOTA 和 PAY_GROUP，不能作为在岗证据。正式雇佣号及永久号在成功办理时生成。预留来源必须有唯一企业级标识，防止不同账套重复使用。
2. 固定表单类型覆盖人工入职、身份合拆、历史采用、试用转正、调动、晋级、调薪交接、支援、离职、复聘、更正。payload 只含白名单业务字段和受控引用。snapshot 冻结原始人键、绑定、政策、目标、版本、段号、源摘要、预检范围和授权上限。缺件保留草稿，审批依据或实际到岗缺失不能生效。未交付招聘入口时拒绝录用类型。
3. 提交时若有获准预占，锁定批准单位写 HELD。没有预占政策时仍须在生效前取得可核验占用依据。申请撤回、退回、作废或永久终止时，只释放该修订尚未转实的 HELD。批准后取消必须先走终止，结果未知保持占用且只回查。转实、释放均按原状态与版本条件更新。USED 结束时截短占用期并记录释放，历史仍参与排他。原段与新段沿用同一单位时，办理前只登记关联变更意图，不对已实占区间重复预占。生效事务内先截旧再接新。
4. 入职执行复核核准到岗事实，建立或复用人，建一次雇佣、首个试用或正式状态、首个主职、引用及实占。对同一事务内的源行、变更前后像、审计、命令与执行回执统一提交。同库业务失败整体回滚，另事务仅在已核实未生效后记受阻。下游只消费交接，不负责补建本地人事事实。

### 4.3 异动、离职和身份处理

| 动作 | 必须完成的校验和事务结果 |
| --- | --- |
| 转正、晋级、调薪 | 试用转正式须获批，不因到期自动转。职级、待遇仅更换相应 term。岗位、核算责任或工资组有变化才同步切段。纯调薪只登记受控交接，未核准时不能产生正式待遇、工资或额外占用 |
| 同雇主调店、支援 | 同时核转出和接收权限，原段与占用截止于调动日，新段同日开始。校验冲突预约、支援覆盖、岗位及凭据、同一时段重复采用。支援结束原职持续。任何失败保留原关系。不得自动增加新店账号授权 |
| 跨雇主 | 原雇佣结束与新雇佣建立分别留痕。作为一次转移办理时两侧必须在同一企业可授权事务内原子提交。跨账套需核所有涉及账套、组织、原始依据和唯一主核算方，不具备完整授权时交有权人办理，不能拆成半笔成功 |
| 离职 | 最后工作日仍在册，次日按核定边界结束目标雇佣、状态、任职和占用。未决预约与借调冲突须先修正。交接按阻断、未结和有据不适用分开。排班、假期余额、费用、争议、已单发离职款分别留责任人、项目、期间、原回执，补差关联 prior_id。外部结果未知保留待核。另一份合法雇佣不受影响 |
| 授权清退 | 按 access_link 反查目标雇佣提供的允许来源，保留有独立依据的权限，不能因清退删除适用拒绝。原数据无来源不得猜测归属，受影响资格待复核。撤销当前和预约资格及委托，重验末位管理员和在途审批。会话即时失效依赖原 PLAT 机制，缓存清理失败仍以持久身份版本拦截 |
| 复聘 | 先按企业内可信标识查重，保留人号，另立雇佣、任职、占用及授权核准，不复开旧雇佣或自动恢复旧权限 |
| 身份合拆 | 按核准原单列出全部别名、绑定、关系、占用、下游和锁定期。多账号跨企业时须在权限边界内处理，发现全局绑定变动影响其他企业且未核清时阻断。核管理连续性后调用既有换绑和解绑逻辑，终止旧登录与续期。只纠正工号可保留原绑定。封存事实不改，逐项登记更正，保留原身份链和拒绝规则 |
| 资料更新 | 备注按字段掩码与版本单独更新。缺列不改，明确清空须具备权限并确认。敏感值的掩码、空格和占位符不写回。修改核验凭证必须进入独立身份复核 |

已批准未到岗的取消先核到岗失效依据。READY 状态禁止提前派发或直接撤回，尚未到派发日时仅记录待核取消意图，到日依据失效进入 BLOCKED 后，按独立终止流程办理。没有核清前不提前释放。

待入职从已提交且仍有效、尚未建成关系的申请派生，受阻单独列出。草稿、撤回、退回待重送、作废和已终止只列本人获权记录或历史。离职获批尚未到期为离职待交接，截止后按实际生效事实显示离职。已到期却未执行的变更在受影响期间标注待核，不能签发完整名册。

## 5. 并发、幂等和安全边界

1. 普通请求走现有 64 KiB 入口。请求号按 1～128 个可见非空格 ASCII 校验。服务端构造固定 PER_ 动作。保留原索引，拟在 hcm_command 新增部分唯一索引 `ux_hcm_per_request`，键为 tenant_id、book_id、actor_key、action_code、request_key，限定动作前四字符严格等于 PER_ 且 book_id 非空，PER 禁用空账套。操作者键稳定绑定当前账号、成员和身份。首次受理比较对象和规范化摘要，重试先验权再回读。换对象、换字段、换原版本均返回冲突。无权时不泄露该键是否存在。
2. 另以 hcm_per_effect 保证跨请求、跨账套的业务唯一。内容相同回读已获权结果，内容不符禁止覆盖。同一来源新版本先核原采用结果，必须关联更正。正式受理前用企业、来源域和稳定业务行锁定冲突，检查其他在办修订。多行导入只要命中部分既有结果或多个不同原单就整组待核。不能用物理行号、文件名、前端重试次数作为业务身份。
3. 先在事务外批量准备资料，事务内统一复核企业配置版本及授权、当前修订和指令，按企业锁、顺序排列的身份与雇佣、名额单位、号段依次取锁。沿用 hcm_tenant_guard 协调组织、授权与人事短写，首次不存在的人员、预约和名额也受同一企业锁串行化保护。导入按独立组提交，禁止把文件解析或网络调用放入锁内。表单版本、组织树、引用版本或可见范围已变时拒绝旧证明。不同入口必须使用相同顺序，不满足则不得接入写路径。
4. 每次提交和执行读取当前与预约全链，校验引用期和时间线。数据库排他防重叠，业务校验防空档。已核配额按批准单位及总上限双检，最后名额只能一人转实。无唯一可分配单位或外部占用未核清时留待核，禁止给未接通的编制系统模拟占用成功。外部为唯一权威时先持久化意图，取得可核回执再确认本地事实，超时仅查原编号，补偿另留记录。
5. 只有明确事务未提交才允许按原键有限重试。连接断开时先查原指令、hcm_per_effect 和审计。交接状态为待投递、核验中、已确认、待人工，只有确证未送达才以原交接号重试。执行身份与原办理人分开记账。错误分别映射 400、401、403、404、409、429、503。越权详情和查重不枚举隐藏人员。

## 6. 读模型、文件和跨模块交接

### 6.1 名册读取

先确定当前授权来源与观察期，再经企业、账套历史映射和组织范围取得可见段。按人、按雇佣、按段分别去重，隐藏行不参与可见计数、排序或候选。授权字段不足时不返回原值、附件名或原值排序键。资料概览只显示已接通且获权的摘要，依赖故障标明读取失败。本人从当前可靠绑定取人键，不能传其他人员号切人。跨店人员在单店只能看到命中期间。

列表每页默认 20、上限 100，筛选值、授权代次、观察日、按企业推进的事实版本与稳定编号排序共同固定页序。以 hcm_per_change 的企业内最新提交记录 ID 作为事实水位，空集取 0。所有 PER 变更在取得企业锁后分配记录 ID，原单待办及外部依赖另核其修订和版本摘要。首次读取在同一数据库快照中完成结果与计数。后续页验证服务端签发的快照凭据。期间源、事实、授权或绑定变化立即清除结果，要求从第一页重取，禁止混用两个版本。账号、账套或登录会话切换须丢弃在途旧响应。按企业及筛选先批量取键，再按键集合加载引用，不在逐人循环中查询。

**月度样例。** 2028 年 2 月上海，甲公司员工工号 `0007`。月份内部边界为 2 月 1 日至 3 月 1 日之前。S2 继续至下月。下表为期望数据，尚未实跑。

| 任职段 | 实际关系 | 文件内首末日 | 核算 |
| --- | --- | --- | --- |
| S1 | 甲店主职，调店前 | 1～15 日 | 份额 A，1.0 |
| S2 | 乙店主职，16 日起长期 | 16～29 日 | 份额 A，1.0 |
| S3 | 丙店支援，派出段 S2 | 20～22 日 | 共享 A，标记非重复采用 |

全范围为 1 人、1 雇佣、3 段，任一日 FTE 为 1.0。甲店只见 S1。若 S2 在 25 日仅发生责任依据换版，输出 S2 的 16～24 日与 25～29 日两行，段数仍为 3。若工资组本身变更则新立任职段。支援接收店只读支援范围时，服务端在内部核验原段的存在和一致性，不能向接收店暴露未获权的原职详情。

### 6.2 文件流

```mermaid
flowchart TD
    A[受控接收和格式检查] --> B[冻结预检和分组]
    B --> C{全批合格或明确选择独立合格组}
    C -->|否| D[保留问题和脱敏错误清单]
    C -->|是| E[重验原版本并按组生成申请]
    E --> F[逐组回读原单与生效回执]
    F --> G[授权查询和切片]
    G --> H{整组覆盖且来源完整}
    H -->|否| I[仅获权结果或问题清单]
    H -->|是| J[签发快照与文件]
    J --> K[下载前重验字段 范围与有效期]
```

- **接收。** 单独受控文件入口核登录、权限、类型、大小和内容。无宏 XLSX 或 UTF-8 CSV，允许 BOM、引号转义和带逗号姓名。每文件不超过 20 MiB，每批合计至多 1 万行，解压不超过 100 MiB、每行至多 100 列。只接受文本编号，保留前导零。拒绝公式、外链、宏、加密、嵌套附件、扩展名不符和超限输入。材料仅接收 PDF、PNG、JPEG，单件上限 20 MiB。文件处理接入既有批准组件，任何缺失能力在编码前核实依赖，禁止为方便解析自换技术栈。
- **预检。** 人员、雇佣、任职、历史按模板和来源业务键建依赖组，不能因缺表拆组。字段映射、输入摘要、规则、原业务版本与范围一同冻结。缺列保持原值、空白不删、清空单独确认、零保留。无核准规则只可预检。错误工作簿仅列工作表、行列、安全标识、原因码及改正建议。
- **确认。** 默认整批校验合格才受理，允许明确选择互不依赖的通过组。确认只传批次、摘要和选择引用。大量选择按受控分块暂存，最终以同一批次和选择摘要原子确认，不能突破 64 KiB。逐组重核权限和版本。一组在同一事务生成一份包含完整依赖的业务申请，任一行失败整组回滚。已受理不等于已生效。换文件、换顺序或 CSV 转 XLSX 均按来源防重。历史资料要有原批准证据和独立复核。
- **签发。** 按月份、真实雇主、主账套、工资组核对完整可见性。以月界、雇佣与任职、组织版本、岗位、责任依据及核算映射的边界切片。每行含人员号、雇佣号、段号及种类、雇主、组织和版本、工作地、岗位、份额和 FTE、工资组、发薪方、币种、真实及月内区间、核准版本、原单和支援父段。重查源摘要后固定获权快照、异常清单与文件摘要。缺权限、主核算冲突或待核行阻止可采用文件。普通导出只给当次获权列，集团汇总不取得主核算权。
- **下载。** 生成和下载分别检查原授权上限与当前权限交集、人员、绑定、时期、目的、文件版本和期限。旧文件有任何字段或行不再获权，整份拒绝并引导重生成。新增权限不补行。输出 XLSX 文本单元格防公式与前导零丢失。下载记审计，不暴露对象存储地址。
- **运行限制。** 每账号每账套每分钟文件任务 10 次、预览 60 次。活动状态含已接收、预检中与处理中。同类同范围重任务只运行一个，重复请求回旧受理。租期到期先核实旧任务、原组和已生成文件，不能重新发起已受理业务。隔离验收目标为 1 万人、100 店、5 万段、50 并发，稳定 5 分钟列表和详情 P95 不超过 2 秒，1 万行预检目标 60 秒内。错误和超时排除在达标数之外，同时单列。

## 7. 迁移、回退及核验

- 拟在现有 [迁移入口](../../../src/backend/app/admin/service/internal/data/migrations/apply.go) 依次用 Ent 建表、追加 0007 的复合外键、CHECK、部分唯一索引和 GiST 排他约束，复用已安装的 btree_gist。检查企业、业务日、状态、枚举、非负量、外键及时间边界。先在隔离 PostgreSQL 做空库、既有候选副本、重复执行、冲突中断和恢复演练。禁止直接修改已执行脚本、生成文件或 Harness。
- B1 旧人员目录、旧账号、组织、成员与权限只读对照，按批准来源逐项认领。无可靠证据的别名、占用、在途申请或授权来源单列待核。合成任职、账号部门、角色分配、演示工资一律不得批量转成正式人员事实。
- 开启写入前核实已签政策、岗位与名额单位、工作地日历、工资组、主核算映射、处理身份、文件权限、备份和恢复。保存各表行数、稳定主键、序列、来源摘要、待办及未决指令。异常时关闭 PER 写入口、停止新投递、保留查询和核账。已有业务写入后须冻结增量、按原号核清结果并核对撤权，禁止删表回退或把快照覆盖到新事实。恢复目标 RPO 24 小时、RTO 4 小时，需在隔离演练中计时验证。

| PRD 场景 | 核查点 | 必须取得的实施证据 |
| --- | --- | --- |
| P01、P02、P17 | 同号异人、合拆、代理和身份隔离 | 两企业、多账号、旧别名、绑定历史、会话失效、拒绝与管理员连续性 |
| P03、P04、P05、P18 | 账号与任职分离、到岗和并发占用 | 实际请求及数据库回读，最后一额竞争、断连、重放、重启恢复、审计故障回滚 |
| P06、P07、P08、P21、P23 | 跨店、多雇佣、借调、跨月和真实零 | 逐日比对原段、交集、人员数、雇佣数、段数和 FTE，覆盖空档、重叠、单日及夏令时 |
| P09、P19 | 分段交接、主核算、授权、长编号和负载 | 页面与实际下载工作簿逐项对账，含汇总账套拒绝、撤权、过期和压力结果 |
| P10、P11 | 备注、可见字段与历史 | 重登、第二雇佣回跳、原件拒绝、依赖中断、旧文件拒绝 |
| P12、P20、P22、P25 | 预约冲突、跨雇主、重派与终止 | 双侧原子性、旧绑定失败、指令封止、预占一次释放、试用期不自动转正 |
| P13、P14 | 离职和复聘 | 目标关系关闭、其他关系存续、交接回执防重。实际锁薪与补差留 B4 |
| P15、P16、P24 | 预检、分组与错误文件 | 两种文件实传、整组回滚、同源重传、错误工作簿、模板失效和受控限额 |

以上是设计覆盖清单。后续 0012 跨模块复验（内部材料未收录） 仍须取得实际业务接口、数据库、浏览器与下载文件证据。本次评审仅决定数据库和数据流方案，后端计划另行编制和评审。
