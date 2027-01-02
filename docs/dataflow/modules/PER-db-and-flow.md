# PER 员工与任职 · 数据库与数据流设计

**B2 · T3 · v0.7 · 2026-12-24 · 第三轮独立审查完成 · 设计及日志方案已通过**　[已通过的模块 PRD v0.15](../../prd/modules/PER-员工与任职-prd.md) · [总 PRD](../../prd/backend-prd.md#m2) · [现有接口](../../endpoints/modules/PER-api-and-sequence.md) · [组织设计](ORG-db-and-flow.md)

[第七轮审查及确认记录](../../prd/modules/PER-员工与任职-review.md#v15-approved)　用户于 2026-12-24 确认“PRD和建议全部通过，按照harness的要求进行下一步”。需求基线包含第七轮复审稿、6.14 的 23 项建议和实到日锁定方案。**2026-12-24 第三轮独立审查**相对二审新增 0、遗留 0、复发 0，累计解决 20/20。用户同日确认“后端设计和日志方案都通过，按照.harness的要求开始编写开发计划”。同日，[后端开发计划 756044](../../../plans/756044-20261224-plan.md#approval) 已通过，72 项任务均未开始。

**v0.8 补充已通过。** 页面查询和选择的补充设计见 [15.11](#per-pages)，用户 2026-12-28 确认“设计通过”。其余各节仍为已通过的 v0.7。

[设计范围](#per-scope) · [表与关系](#per-model) · [事务与审批](#per-tx) · [账号和资料](#per-privacy) · [入职与到岗](#per-arrival) · [编制与异动](#per-moves) · [离职与清除](#per-leave) · [查询与文件](#per-read) · [迁移](#per-upgrade) · [逐例核对](#per-map)

<a id="per-scope"></a>

## 15.1 本次设计的边界

**现行说明集中在第 15 节。** 第 1～14 节在文末按原版本留作追溯，从旧稿复用第 3 节字典的公共记号及已建部分、14.3 的接口名称清单和不冲突的既定决策。旧文的“现行”“待定”“通过”和开发状态均只指当时。落实 D1～D5、Q1～Q25 的现行口径以 PRD 6.12、6.14、6.16 为准。原件按办理职责和字段逐项核权，编制自动核算，未入职一人如实确认。跨店接收和审批可由同一合格人完成。已确认离职仅允许延后或撤销，未确认的改期或取消另审。无来源时按直接填写及核验记录办理，保留旧来源历史，不复制旧值填空。

> **给 HR**　发入职单时同步开账号。员工只办自己的单，照片在公司系统内识别。编制和新工号数量送审才预留，办成才发号。两家公司共用一张工资卡，换卡要另一位有权 HR 核对。实际已经上班，即使日期被锁也要记下出勤并交接结算。离职后停权、释放编制和清除证件分开处理。

### 现有事实与改动

以下源码相对 [admin/service/internal](../../../src/backend/app/admin/service/internal)，表定义见 [Ent](../../../src/backend/app/admin/service/internal/data/ent/schema)，约束见 [迁移目录](../../../src/backend/app/admin/service/internal/data/migrations)。仅作静态核对，不据此认定生产库已安装或接口已经联验。

| 已有证据 | 保留的能力 | 本次差距及责任 |
| --- | --- | --- |
| [管理端 40 RPC](../../../src/backend/api/protos/admin/service/v1/i_enterprise_personnel.proto)、[消息](../../../src/backend/api/protos/hcm/service/v1/personnel.proto)、server/http.go | 两层 Protobuf、Kratos、Wire、Ent、PostgreSQL，旧接口协商 | 方式 A。对照只读听力筛查 Holo 的 service/dat_subject_service.go、data/tx.go、server/rest_server.go、pkg/crypto/aes_gcm.go。新操作进 hcm 领域消息与 admin 服务绑定，service 验参和授权，data 仓储接调用方事务，per 保持纯规则，沿用现有装配、生成客户端和单库。无新数据库、旁路 HTTP 或行业数据 |
| accountwrite/create.go、identity/personal.go、hcm_identity.go、roles、scopeproof | 开户事务已有用户、凭据、代次、主成员。现有个人范围仍依赖登录及选账校验 | PLAT 增加专用激活、仅本人单据的会话目的和即时撤权。PER 持有发单凭据、本人关联和业务范围。不能用普通员工角色代替。依总 PRD 和 6.12 按动作适配四预设和已有自定义角色，不新设第五个预设，不改平台角色目录 |
| hcm_flow.go、0003、flow/decision.go、flow/execution.go | 原单、修订、步骤、执行、事件、撤回、退回及结果核对 | 人事分支增加同一步多候选、接手、核验、封止、离职替代。原组织流程继续用指定处理人 |
| hcm_per_person.go、0007、perstore/number.go、confirm.go | 企业永久号、号码历史、根档案、序列锁与版本递增 | 新增本人登记和旧号归属核准、企业内公司简称、预留数量、跨公司共用版本。启用前不推定已有公司或序号 |
| hcm_per_employment.go、0008、perstore/approval_seat.go、directory/personnel_onboard_coverage.go | 主职完整覆盖、单位排他、引用核查。原 SeatProof 绑定指定来源、日及单位 | ORG 负责组织、岗位版本和负责人，B2 维护已核准容量与核算依据，替代逐人预装证明。B5 接管容量来源时须同键对账切换，不双扣 |
| hcm_per_effect.go、0009、perstore/exit_items.go | 来源占用、实际结果、变动历史、授权关联、交接 | 保留既有事实和受控重放。补未建雇佣的报到交接、替代修订、逐事项回执、身份与结算边界 |
| hcm_per_batch.go、0010、perfile/template.go、perstore/material.go | 文件签名检测、分组、租期、受控目录、错误清单、签发切片 | 新模板、加密、识别、本地临时清理、按人副本、导出交集复查。原材料目录隔离本身不提供这些保护 |
| orgfacts、per/eligibility.go、perstore/payroll_basis.go | 按任职和责任切分、核算预检 | PER 出具事实与差异，不做算薪、扣税、打卡更改、合同签署。REC 以后转同一入职入口，ATT、薪酬回执独立，RPT-03 仅预检。P09 和月末补差移交薪酬 |

**40 个现有操作。** 逐名见[旧接口历史清单](#c-oldapi)，v0.7 保留其 17 个停写、21 个修改和 2 个保留的分类，以下覆盖旧说明。停用仅限旧入口，新请求在验权后明确拒绝，不经旧发布、草稿、来源式新建、Match 或 Pending 旁路。旧已受理命令走受控回查。SavePersonnelNote 复用写入但仍经过新权限和内容拦截，PersonnelPayrollPreview 仅供核算衔接，不开页面。修改项中 ImportConfirm 逐人发单开户而非只建草稿，名册及导出按权返回完整手机，审批至多两步，旧读取也过新授权。旧客户端无法安全表达的操作拒绝，不能按旧请求头放宽。新能力按下文动作分组，不在 T3 发布推测路由。

**按现行入口查设计。** [历史 40 项名称](#c-oldapi)按组回查如下。17 个停用写入、发布和查重入口只按[命令与回查](#per-tx)处理存量。21 个改动包括草稿、规则和审批 6 项见[审批](#per-tx)，材料 2 项见[授权读取](#per-privacy)，导入 7 项、名册详情能力 3 项和导出 3 项见[文件和查询](#per-read)。保留入口 2 项也适用[现行备注与工资预检](#per-read)。

<a id="per-model"></a>

## 15.2 表、关系与约束

以第 3.1 节 T、B、V、D、R 和类型记号为准。下表均为**拟新增**，物理名前缀 hcm_per_，已包含各自公共列。T 为企业，B 为企业账套，V 的 version 默认 1，D 为左闭右开日期，? 表示可空且默认空，其他业务列必填且无默认，布尔开关未注明均默认 false。id 为正 bigint 主键，created_at 及 V 的 updated_at 默认当前时刻。U、X、索分别为唯一、区间排他和 B-tree，默认含 T 或 B 前缀，标“企业”去除账套。业务日 date，Z 带时区，I 正 bigint，P 平台 uint32 存 bigint，N 整数，S/K/L 为 24/64/128 字符，H 为 64 字符摘要，J 为白名单版本化 jsonb。金额、标识均不经浮点数。J 只容纳下列明定结构的引用、选项、日期、摘要及非敏感结论。R 由 revision_id I 和 T 表额外的 origin_book_id I 引用原业务修订。业务值校验见 15.5 和 PRD 5.1。

**外键约定。** T 引用 hcm_tenant_guard，B 引用 hcm_book。下文同名 *_id 按企业指向对应人事表，case、revision、execution、task、command、event、file_ref 指向同名 hcm_ 平台表，B 到同账套另带 book_id。T 到 B 及跨账套用同企业 (tenant_id,id)，缺该唯一键先补，目标账套与实际权限另核，同单同时带 case_id、revision_id 时校验复合归属。org_id、department_id 指 sys_org_units，user_id、member_id 为用户、成员，binding_id 指 hcm_person_binding，绑定无企业列，关联时核用户、成员、企业和时段。人员 person_id 指永久档案，subject_key 为企业内登记或已核人员的稳定关联键，合拆后按当时映射及当前根复核。PLAT 凭据以租户、账号核 sys_user_credentials，成员核 sys_memberships，岗位版核 hcm_org_version 及 sys_positions。公司、岗位、来源、外部凭据和多态对象按类型作逻辑引用。禁止级联删历史。

**版本归属。** 一人可有多份 employment，每份含主岗、兼岗和支援段，使用一组 term 和 pay 时间线。工作唯一键采用永久根与真实雇主，不以登录账号或选中账套拆分。一个 case 对多次 revision，一次 revision 对多个步骤和至多一个 execution。业务子单与重开单均保留来源关系，重开使用新登记号。无正式人、未绑定或仅预发时禁止伪造主体，待发起 HR 原稿由本人事经办身份登记，临时 subject_key 取登记键，未正式绑定不得作为本人写入。申请资料由 secret、asset、retention 按版本关联，多人组在入单前分别记用途。公司与门店跨账套时每个子命令使用自己的业务账套，企业级范围另查目标公司和成员。A 和 C 的 command_id 按命令所在企业核，跨账套组通过共同登记组及各账套子命令关联。系统后台操作引用原命令和原办理身份，另记服务身份及实际时刻，不冒充本人。

**记录人 A** 展开为 member_id P、binding_id I、actor_key K 实际自然人键（区别于命令中含身份代次的 actor_key L）、principal_key K? 被代理人、command_id I。复核人 C 为同组加 check_ 前缀，未处理全空、处理时全填必需列，双人按自然人含代理检查。reason_ref I? 指 secret 的受控说明，要求写原因时非空。号主 owner_id 指 staff_owner，policy_id 指 policy，lock_id 指 period_lock，prior_id 和 alias_id 指本表，名称不同的 *_ref 以本行说明为准。状态用 S，按本节及后续流转 CHECK，条件唯一用部分索引，所有关联列补反查索引，工作队列按 state、截止时刻、id 扫描。仅核对标记和不可逆摘要进入查重键。

### 原单、账号与资料

| 表与公共列 | 业务列和含义 | 约束、访问路径 |
| --- | --- | --- |
| registration · T V | reg_key K 登记号，company_key K?，subject_key K，issue_book_id I，issuer_member P，template_id I? 指模板政策，scope_digest H，verified_ref L?，body_digest H?，case_id I?，alias_id I? 指原登记，state S 预发、核实、受理、关联 | U(reg_key)，U(case_id) 限有值。核清重传才指原登记，不转交他人，索(subject_key,state) |
| entry_access · B V | case_id I，registration_id I，user_id P，member_id P，binding_id I?，epoch I 账号代次，dedicated boolean，state S 待激活、可填写、只读、取消提示、失效，expires_at Z? | U(case_id,user_id,epoch)，每单唯一未失效，索(user_id,state,expires_at)。账套从本单取得。未核绑定不能读 |
| activation · T | user_id P，credential_id P 指 sys_user_credentials，epoch I，issue_no I，kind S 发行、撤销、过期或已用，command_id I，operator_id P，expires_at Z | U(credential_id,issue_no,kind)，索(user_id,epoch)。只追加 PLAT 事件镜像，无验真值 |
| docket · B V | case_id I，root_case_id I，revision_id I，parent_revision_id I?，kind S，subject_key K，person_id I?，employment_id I?，company_key K，org_id P，other_org_id P?，owner_member P，owner_binding_id I，owner_epoch I 默认 1，match_epoch I 默认 1，effective_on date?，stage S 填写环节，fill_mode S 不适用、本人或代录，writer_ref L? 实际填写资格，fill_epoch I，allowed_fields J，basis_digest H，form J | U(case_id)，索(kind,org_id,effective_on,id)、索(root_case_id,id)、索(subject_key,id)、索(owner_binding_id,stage,id)。form 仅字段版本、任职选项、材料和受控值引用。进度结合当前修订、执行和核验计算 |
| involvement · B | case_id I，revision_id I，root_case_id I，role_code S 经办、提出、代录、查验、接手、复核或批准，A，role_binding_id I，role_member_id P，role_person_key K，role_principal_key K?，owner_epoch I，reason_ref，basis_digest H | U(command_id,case_id,role_code,actor_key)，索(root_case_id,role_person_key,role_code)、索(root_case_id,role_principal_key,role_code)。A 为操作者，role 列为实际参与方及委托人，接手行另 U(case_id,owner_epoch)。参与时即追加 |
| exclusion · T V | subject_key K，company_key K?，case_id I，revision_id I，kind S 排他事项，slot_key H 业务冲突键，from_day date?，until_day date?，closed_at Z? | U(slot_key) 限未关，索(subject_key,company_key,kind)。一单多行，跨公司和合并覆盖两方。不同类别交叉冲突还须锁内按 15.3 判定 |
| review · B V | revision_id I，kind S 同名、旧号、卡、名单、现场核验或资料项，object_key L 对象或字段，candidate_id I? 指 person，match_epoch I?，set_digest H?，photo_state S?，proof_id I? 指 evidence，basis_digest H，generation N，verdict S?，source_key L?，state S 待核、通过、退回、失效，A、C、reason_ref，decided_at Z? | U(revision_id,kind,object_key,generation)，索(state,kind,id)。同名另索(revision_id,match_epoch,candidate_id)，未失效的同名行 U(revision_id,candidate_id)，候选、组代及集合摘要必填，核验可由代录人完成，双人事项须异人 |
| task_pool · B V | task_id I?，review_id I?，generation N，member_id P，binding_id I，actor_key K，principal_key K?，source_key L 直接或委托来源，basis_digest H，closed_at Z? | task、review 恰有一个，分别 U(非空目标号,generation,member_id,binding_id,source_key)，索(member_id,closed_at)。代次同目标，不合并存储 |
| profile · T V | person_id I，field_code S 姓名、证件、手机或整卡，edition I，secret_id I?，revision_id I?，command_id I，active_from Z，active_until Z? | U(person_id,field_code,edition)，同人同项时刻区间排他，新版结束旧版。无可用值可缺行。卡的开户行、卡号、持有人及照片同版切换 |
| secret · T V | uid K，item S，case_id I?，batch_id I?，command_id I?，person_id I?，cipher bytea? 含随机数和认证标签，object_key L? 密文文件，key_version N，digest H，marker H? 证件核对标记，purged_at Z?，erase_state S 默认 OPEN，erase_epoch N 默认 0 | U(uid)，索(person_id,item)、索(marker)，来源至少一项。清除前密文与对象键二选一，清除后两者全空，旧键拒读。加密校验值由独立密钥管理保存 |
| asset · T V | secret_id I，file_ref_id I?，artifact_id I?，category S，seq N，edition I，field_set J 含哪些资料，size_bytes I，first_at Z，superseded_at Z? | U(secret_id)，U(file_ref_id) 限有值，索(artifact_id)，原件按单、槽位和版本辨认。业务附件、批次、临时件分开 |
| recognition · T V | asset_id I，field_code S，engine_version K，basis_digest H，result_secret_id I?，state S 排队、处理中、完成、转人工、过期，verdict S?，lease_until Z? | U(asset_id,field_code,engine_version,basis_digest)，索(state,lease_until,id)。只采纳当前照片和填写版本 |
| view_log · B | user_id P，binding_id I，purpose S，case_id I?，person_id I?，field_code S，secret_id I，trace_key L，scope_digest H，revision_id I?，task_id I?，generation N?，pool_id I? 指 task_pool，review_id I?，owner_epoch I?，set_digest H?，asset_id I?，read_key K，phase S 授准、完整返回、核看或失败 | 索(user_id,created_at)、索(secret_id,created_at)。U(read_key,phase)，按件追加，审批必有任务及池行。详情查看时原单不在本账套则 case_id 为空。同名核对必有 review、池行、核对代和组摘要，task_id 为空。经办查看须有经办代次 |
| stewardship · T V | company_key K，member_id P，binding_id I，actor_key K 被指定自然人，start_command_id I，end_command_id I?，ended_at Z? | U(company_key,actor_key) 限有效。指定、撤销另写不可变事件及原因 |
| field_policy · T V | company_key K，org_id P? 空为公司，edition I，mode S 独立或恢复沿用，matrix J 职责×字段×读改，A，reason_ref，ended_at Z? | U(company_key,合并空值为零的组织号,edition)，同作用域唯一未结束版本，企业内总部和各门店可独立设置 |

### 期间、记录和恢复

| 表与公共列 | 业务列和含义 | 约束、访问路径 |
| --- | --- | --- |
| series · T V | company_key K，prefix varchar(59) 大写简称，counter_id I，verified_max N 已核最大流水，policy_id I，checked_at Z，state S 正常、冻结、重核、耗尽，generation I，check_revision_id I，max_issued N，last_seq N 默认 0 | U(company_key)、U(prefix)、U(counter_id)。verified_max 为当前有效最大，max_issued 为已发下限，均 0～99999，独立于永久号 |
| staff_owner · T | company_key K，staff_no K，subject_key K 初次认领人，proof_key L，revision_id I | U(company_key,staff_no) 永久禁重发。索(subject_key,company_key)。主号见 staff_use，不动原领用人 |
| number_hold · T V | case_id I，series_id I，revision_id I，accept_no L，accepted_at Z，accept_seq I，generation I，state S 等待、预留、用毕、退还，owner_id I? 指 staff_owner，ended_at Z? | U(case_id,series_id) 限未结束，U(series_id,accept_seq)，U(series_id,revision_id)，索(series_id,state,accepted_at,accept_seq)，每行数量一，用毕须有号主 |
| capacity · T V D | company_key K，org_id P，position_key K，quota_key K，limit_count N 核定数量，policy_id I，superseded_by I? 新政策 | X(company_key,org_id,position_key,D) 限当前，数量非负。索(quota_key,valid_from)。同岗跨账套只用一个稳定额度键 |
| pay · T D R | employment_id I，pay_group K，currency varchar(3)，unit_key K，amount_id I 指 secret，policy_id I，replaced_by I? 替代修订 | X(employment_id,D) 限未替代，索(revision_id)，PAY_BASIS 轴指本版，不放工资原文 |
| period_lock · B V D | company_key K，business_code K，policy_id I，activated_at Z，revoked_at Z?，proof_key L | X(company_key,business_code,D) 限生效行，索(activated_at,id)。核准更正后旧版仅供历史 |
| arrival · B | case_id I，revision_id I，prior_id I? 本表前条，episode_key K 同一次报到，fact_no I，A，kind S 报到、查验、未到、异议、核实或失效，actual_day date?，inspected_at Z?，proof_ref L，basis_digest H，lock_id I? 指 period_lock，reason_ref | U(command_id,kind,case_id)，索(case_id,id)。created_at 为记录时间，查验必有实际日及亲验人。更正追加，不改报到事实 |
| decision · B V | revision_id I，execution_id I?，kind S 双人取消、终止、替代核实或恢复，execution_version I?，instruction_generation I?，block_id I? 指受阻 evidence，basis_digest H，state S 等待、完成或失效，A、C、reason_ref，evidence_ref L?，decided_at Z? | U(revision_id,kind) 限等待，U(command_id,revision_id,kind)。索(execution_id,execution_version,kind)。执行处置必填执行及代次版本，异常终止另必填 block_id。仅双人取消需 C，其余按独立处置权 |
| exit_current · B V | employment_id I，revision_id I，approval_id I 指批准修订，prior_id I? 本表前项，last_day date，submit_binding_id I，cut_at Z? 实际收权，state S 待确认、已确认、被替代、取消，closed_at Z? | 企业 U(employment_id) 限待确认，U(revision_id)，索(state,last_day)。日期变更追加批准关联事件，保留历次截止日 |
| followup · B V | case_id I，revision_id I，episode_key K，company_key K，subject_key K，from_day date?，until_day date?，edition I，routing S 人工、报到投递或工作投递，origin_line_key L，correction_key K? 核准更正凭据，handoff_id I?，superseded_at Z?，arrival_id I?，employment_id I?，kind S 考勤、工资、争议、交接、权限或自加，item_key K，owner_member P，proof_ref L，prior_id I? 本表前项，status S 待核、已承接、办结，accepted_at Z?，closed_at Z?，reason_ref | 企业 U(episode_key,kind,item_key,from_day,edition) 空等值，企业 U(prior_id) 和 U(handoff_id) 各限非空，企业 U(episode_key,kind,item_key,from_day,correction_key) 限更正且空日等值，索(owner_member,status,id)、索(company_key,subject_key,origin_line_key,from_day)。关联报到或工作至少一种，未建雇佣也可跟进。更正只追加并结束旧项现行性 |
| retention · T V | secret_id I，company_key K?，book_id I，case_id I?，employment_id I?，subject_key K?，profile_id I?，scope_key K 使用事项，from_at Z，use_until Z?，due_at Z?，state S 可用、限原事、封闭、清除中、已清，closed_at Z? | U(secret_id,scope_key,from_at)，索(state,due_at,id)、索(employment_id,state)。一份多用逐项登记。仅暂存可缺公司和人员，按上传号登记 |
| delivery · B V | revision_id I?，command_id I，instruction_key L，followup_id I?，receipt_key L? 下游逐项回执键，kind S 交接、通知、清除或回查，target_ref L，payload_digest H，state S 待办、在途、待查、成功、人工，attempt N 默认 0，lease_until Z?，next_at Z，receipt_ref L? | 企业 U(kind,instruction_key)，交接另企业 U(followup_id) 且必填，企业 U(target_ref,receipt_key) 限有逐项回执，索(state,next_at,id)，仅保存受控引用。重试不换业务键 |
| evidence · B | revision_id I，event_key K，edition I，basis J，digest H，A，reason_ref，followup_id I?，proof_kind S?，proof_key K?，reply_to I? 指本表待核记录 | U(revision_id,event_key,edition)，索(command_id)。交接证据另 U(followup_id,proof_kind,proof_key)，处置结果 U(reply_to) 限非空。逐版本留本人确认、名单核对、查验适用性、组织影响、锁定、更正和核准依据。冻结后只追加 |

### 跨版本必须可反查的明细

与前表同一列约定。带期限的授权在读取时取业务有效期、实际开放区间和当前权限的交集。J 中的有序集合按行号和版本验证，包含其他账套时还要核对应企业与原账套。任何一项不匹配，整组拒绝。独立授予或本人专用权限无雇佣时不伪造 access_link。停权命令从原账套授权记录定位实际用户和绑定。

| 表与公共列 | 业务列和含义 | 约束、访问路径 |
| --- | --- | --- |
| upload · B V | A，root_id I 首传或自身，attempt N，target_key L 材料或导入意图，first_at Z，deadline Z，expected_digest H，batch_id I?，asset_id I?，state S 接收、合成、归单、过期 | U(root_id,attempt)，索(state,deadline)。首传无批次，改错同根。索(target_key,first_at) |
| part · B V | upload_id I，ordinal N，object_key L，digest H，size_bytes I，state S 待存、就绪、封闭、已清 | U(upload_id,ordinal)，企业 U(object_key)。先占键再写密文 |
| import_line · T V | attempt_key K 人组本次尝试，prior_id I?，subject_key K，company_key K，staff_no K?，registration_id I?，batch_id I，group_id I，item_id I，row_no N，book_id I 业务账套，command_id I?，case_id I?，revision_id I?，review_id I?，state S 预检、待核、已收、退组、采用 | U(item_id)，U(attempt_key,book_id,row_no)，索(subject_key,company_key)、索(registration_id)。核实后才建，已收引用冻结。item 所在原批账套另以 source_book_id I 关联原批及组 |
| instruction · B V | execution_id I，generation I，amend_id I? 已落实改动执行，effective_day date，due_at Z，inspection_id I? 指亲验，input_digest H，basis_digest H，current_block_id I? 指 evidence，sealed_at Z? | U(execution_id,generation)，每执行仅一条未封，索(due_at,sealed_at)。执行尝试另记 evidence |
| arrival_check · B | case_id I 原单，revision_id I 原批准，arrival_id I 报到，inspection_id I?，try_key K，change_revision_id I?，entry_exec_id I，change_exec_id I?，edition I，state S 待验、被拦、送审、作废、落实或已办，blocks J，command_id I | U(try_key,edition)，索(case_id,arrival_id,id)，同次按版本追加，指令号引用 execution |
| grant_basis · B V | kind S，grant_row_id I，source_key K，binding_id I，access_link_id I?，proof_ref L，start_at Z，end_at Z?，state S 工作、独立、待核 | U(kind,grant_row_id,source_key,start_at)，索(binding_id,end_at)。原授权账套记载，工作型必须有链接 |
| staff_use · T V D R | company_key K，person_id I 当期根，employment_id I?，owner_id I，identifier_id I?，role S 工作主号、公司主号或别号，replaced_by I? 替代修订 | 当前行按工作 X(employment_id,D) 限工作主号，按根 X(person_id,company_key,D) 限公司主号。索(owner_id,valid_from) |
| post_version · T D | policy_id I，company_key K，employer_key K，book_id I，org_id P，org_version_id I，department_id P，position_key K，position_id P，reports_to K?，location_key K，quota_key K，replaced_by I? 政策 | X(company_key,org_id,position_key,D) 与 X(quota_key,D) 限现行，索(reports_to,valid_from) |
| slice_proof · B | slice_id I，pay_id I，use_id I 指工作主号，revision_id I，source_rows J，basis_digest H | U(slice_id)，索(pay_id)。逐片只追加，含各自版本 |
| hold · T V | retention_id I，followup_id I，prior_id I?，reason_code S，ended_at Z? | U(retention_id,followup_id)，索(followup_id,ended_at)，逐项暂缓 |
| note · T | employment_id I，edition I，secret_id I?，cleared boolean，A | U(employment_id,edition)，索(employment_id,created_at)。清空才允许无值，追加不覆盖 |
| archive_map · T | object_kind S，row_id I，field_code K，edition I，original_digest H，proof_ref L，secret_id I?，state S 隔离、迁出、已清，command_id I | U(object_kind,row_id,field_code,edition)，索(secret_id)。原引用到受控存储的转换及混件拆分凭据 |

### 现有 20 张人事表和平台表逐项处理

除列明增量外保留现有字段、默认值、索引和外键。现状以手写 hcm_per_person、employment、effect、batch 四组 schema 及 0007～0010 为准，历史字典仅辅助阅读。新列可空用于兼容，业务新写按条件必填。旧数据以未切换版本读取，不以空值推定获权。

| 现表 | 增量与不变量 |
| --- | --- |
| person、identifier、resolution | 原永久号、根及别名保留。STAFF 按公司域，VERIFIED 用证件类型加匹配版本，value_key 存隔离标记。号码/归属变更写替代链。证件变更另记 evidence，不借改工号。更正替代 VERIFIED 行时同时按 0007 check_per_identifier 要求写 resolution 的 IDENTIFIER 目标、原行号及原人，ck_per_resolution 新增 DOCUMENT 专用类别，与 NUMBER 分读。合拆仍用 MERGE 或 SPLIT。新增索引 identifier(tenant_id,kind,namespace,value_key) |
| policy、counter | policy 增 version I 默认 1、closed_by I? 指后继政策、state S 默认 LEGACY、maker_binding_id I?、checker_binding_id I?、decision_at Z?、voided_at Z?。旧版按原条件读，切换须复核。新增 REQUESTED → CONFIRMED 或 DECLINED，已核可 VOIDED。U(kind,policy_key) 限待核，ex_per_policy_period 仅 LEGACY 与 CONFIRMED 生效区间。原 NUMBER、MATCH、TEMPLATE、APPROVAL 分类不扩，spec 存受控版本，准备时 approval_ref 指依据，双人核准后写关联事件。counter 不回退 |
| employment、segment、basis、term | employment 增 hired_on date? 真实入职，查询按 person_id、employer_key、valid_from 复用原日期索引前缀，同人同雇主按 X(person_id,employer_key,D) 做有效工作期间排他。segment 增 department_id P?、supervisor_id I? 指 person、seat_exempt boolean 默认 false、exempt_ref I? 指说明。免占时仍有非空免占凭据键，不造实占。basis 保留核准版本，term 增 planned_until date? 为试用结束次日，ck_per_term 加 RELATION 轴。旧类型按原文显示，映射前禁改 |
| seat | 增 slice_no N 默认 1、superseded_by I? 替代修订。ux_per_seat_revision 加 slice_no，ex_per_seat_unit 在原条件上排除已替代行，保留其他已释放实占历史。见 15.6 的整期核对 |
| claim、effect、change | 保留原唯一、整组、回执和事件约束。只有受理后的来源进 claim，写效时与 effect 逐行同版本同摘要，不把人员号当永远只能用一次的来源 |
| access_link、handoff | 原指令、确认和授权来源保留。handoff 增 format_code S 默认 LEGACY、followup_id I?、paid_basis_id I? 指实际单发 handoff，新逐日行写 PER_DAY，保留两把唯一键及同账前件约束。新行必有 followup_id，企业 U(followup_id) 限非空，按账套 U(prior_id) 限新行且非空，索(employment_id,period_key,kind)。双向引用延迟到提交核对，已确认不可改的保护覆盖新增列。已确认不可改，误操作新建更正项。无雇佣的报到交接用 followup，不绕开 0009 对无雇佣 handoff 的纠错限制 |
| batch、group、item、artifact、slice | 复用固定状态、分组与租期，item.data_ref 和 artifact 文件标识仅指密文，签发切片仍引用原段。新登记号逻辑防重独立于物理行。首次上传时间由 upload 锚定，asset 继承 |
| hcm_case、revision、execution、flow_rule、event、command、file_ref | 沿用表及原审批、指令、事件枚举，使用 correction_of_id 关联同账套单。附件类别在 asset，snapshot 只存冻结引用。修订不得明文保存个人资料。必要的原因列只存受控引用，历史查阅再按权加载 |
| hcm_task | 增 pool_mode boolean 默认 false。修改 ck_hcm_task_check，仅 PER 的池化 OPEN 允许应办、实办、绑定三列全空，决定时同写三列、实际处理人和代理依据。非池化保持原约束，关联修订业务类型由约束触发器检查 |

<a id="per-tx"></a>

## 15.3 一次办理、一份结果

```mermaid
flowchart LR
    A[本人或获权办理人] --> B[会话和动作核验]
    B --> C[锁内回查命令和依赖]
    C --> D[原单与冻结修订]
    D --> E[候选审批与唯一执行]
    E --> F[人员与任职事实]
    F --> G[获权名册与工资交接]
    C --> H[事件与回执]
    E --> H
    H --> I[待查或已确认]
```

1. 人事命令用可信 tenant、book、actor_key、PER_ 动作和 request_key 命中 0009 的 ux_hcm_per_request。actor_key 含实际账号、绑定代次与代理身份，摘要涵盖对象、预期版本、掩码、规范化业务值及附件版本，敏感部分用受控带密钥摘要。缺参、空掩码、越权、未知枚举、截断和无效日期拒绝。相同请求先重验权限，再返回原受理及最新可见结果；同键异义报冲突。请求号限 1～128 个可见非空格 ASCII 字符。企业配置用有授权的办理账套发命令，业务唯一仍跨账套。
2. 涉及外置资料先按对象键排序取删除互斥锁，再入事务。其他操作直接入事务。同一数据库事务按平台账号及登录名稳定顺序、hcm_tenant_guard 企业行、人员根及别名、公司与组织依赖、原单与修订、审批执行、工号序列、编制及附件顺序加锁，同组按主键升序。先批量找键，锁后发现漏人、改绑或新依赖则整笔回滚重取，不逆序补锁。开户、授权、ORG 变更和锁期发布的写路径也必须在同序列下重查，不能只锁目录企业行。初版用企业锁保护尚不存在的行和跨账套交叉条件，不依赖前端预览。唯一冲突重读，版本更新必须恰好一行，死锁或序列化失败仅在确认回滚后有界重试。
3. 录入、草稿核验、预览均不立生效来源。入职发起时建在办限制，其他业务按提交或送核取得自己的限制，送审时重查当前范围、依据、期间与候选，冻结修订和明细，按同单修订及行生成来源键，登记 claim、额外预留和待办。处理事件和命令同事务提交。更正同一外来来源时按 check_per_claim_source 指向最近已采用原单，跨账套改由有权人在原账套办理。复聘、再次调岗、单独改期有独立单号，关联原单、前一有效修订和来源，不能复用上一次采用键。
4. 核准与实际办理分开。审批通过建唯一 hcm_execution，指令键绑定修订。执行前另验授权、冻结依据与当前冲突。同库受理落事实、claim 转 APPLIED、effect、change、event、占用和指令 APPLIED 及 receipt_key、result_ref 一起提交，遵守 0009 延迟整组校验。证实未办成才转 BLOCKED 并留依据。断网或提交结果未知，按命令和指令回读主库，未核清绝不另投、释放或终止。系统续办沿用原指令及实际确认人，另记系统执行身份。
5. 对外先在同一事务写 delivery。租约领取后按最新资格投递，按指令核回执。超时先查对方，已成功补回执，明确未收才原键重试，不能查证转人工。过期租约用旧版本不得结案。外部已采用只能另行更正，不能本地倒回。确认、封止、重派及撤权失败不吞错，重读状态后再处置。
6. 多行命令统一校验。同人不同账号、同单不同请求、同证件不同登记须再核真实归属和排他键。新识别同人立即重建冲突集合，已发入职遇先前漏识别名单先退回该名单组，不互等。业务根的在办键与单次审批来源分离，审批退回、撤回或无人终止审批可按 0009 退本修订 claim。异动、离职退回不挡新单，入职从发起至正式入职或整单取消仍拦重入。接手只能丢弃本人当前未提交稿，不能删除原修订、审批意见或执行证据。

### 存储边界与读回

- 同一企业锁下由工作流写入原单、修订、命令和必要事件。公司、岗位、工资组和审批策略用稳定编号与依据版本，绝不以姓名、账号或门店名替代。创建人保留，接手不改原冻结修订。退回后系统为当前经办另开修订，当前负责人取 docket，撤回及执行按相应提交绑定。查看旧原单仍按当前权限。
- 直接写和审批写均要求业务变更有对应的原命令、版本及事件。按 hcm_per_change 的企业、对象类别、对象号及版本防重，原件变化引用密文版本。核对动作写 review 与 evidence，不以核对页的已读标志当作同意。未入职的独立关单回读 arrival、execution、claim、effect、seat、number_hold 与 staff_owner 全链，任何冲突先查，不靠“找不到员工”判定未生效。
- 预留重试按申请根、动作、当前修订以及对象稳定号核对，不以重试时间为键。原审批身份和系统处理身份分列。原命令已提交、客户端超时，查同键原结果；旧尝试进行中或远端在途只进回查。人工核验也须记录核验人、来源和范围，不可用一句说明强制覆盖回执。

### 业务动作与审批记录如何关联

- 直接保存草稿、确认本人、电话修改、发单、核验、资料授权及到岗登记写命令、变更和事件，不虚构审批；已批原单由真实确认触发执行。一个原单对应一个独立 object_key，冻结后再送另立 revision，禁止修改已送内容。改期等子单另有独立 object_key 和执行回执，以 root_case_id、parent_revision_id 追踪有效链。只在原人事事项所在账套办关联改动。
- 旧号认领、启用、补录、序列重核和换卡用 review 双人核对，非入职审批。为满足正式写入的 R 引用，采用独立核对业务编码及冻结的核对规则版本，提交时建专用修订，核对任务按 review 读取，不进入入职审批池。按 0003 保存受理号、提交绑定、快照、规则、当前步，核对通过才同步登记核准事实和指令。多人跨账套组用同一登记组关联各账套镜像修订，逐一复核全组资格，一次决定、各记同一核对凭据，单一数据库事务全部成功。工作台按组聚合。驳回或失权不得激活预写资料。
- 原离职替代属于新待执行安排，批准时封原指令、原 claim 合法转 RELEASED，工作和占有不释放。新安排引用独立新来源，确认时才实际采用。恢复后另立修订同理，直接记录批准来源而不制造第二个待批步骤。关联改期自身若已实际办理，保留其 APPLIED 结果，不因后续入职或离职执行失败而倒退。
- 岗位、工资及资料决策单按 revision.snapshot 固化资料版、权限范围、最新本人确认、事项明细、试用期、日期和原审批依据。补核不得换申请内容。最新在办投影可以从原修订、evidence 和事件重建。核对及审批不能用旧代次提交，资格变化时关闭旧候选与下载票据。

### 审批、回避和执行

```mermaid
stateDiagram-v2
    [*] --> Draft
    Draft --> Pending: 送审并冻结
    Draft --> Void: 丢弃未送稿
    Pending --> Blocked: 全部失权
    Blocked --> Pending: 重查有候选
    Blocked --> Returned: 无人独立终止审批
    Pending --> Returned: 退回
    Pending --> Withdrawn: 提出者撤回
    Blocked --> Withdrawn: 有权提交人撤回
    Pending --> Approved: 最后一步同意
    Approved --> Ready: 建唯一执行
    Ready --> Checking: 到期且确认齐备
    Ready --> Stuck: 记录真实受阻
    Ready --> Closed: 仅正常结束或离职特例
    Checking --> Applied: 成功回执
    Checking --> Stuck: 证实未成
    Stuck --> Ready: 重验并废旧处置
    Stuck --> Closed: 复验终止或离职特例
    Applied --> [*]
    Closed --> [*]
    Returned --> [*]
    Withdrawn --> [*]
    Void --> [*]
```

图上 Draft 至 Approved 属 revision.approval_state，Void 为 VOID，撤回为 WITHDRAWN。Ready、Checking、Stuck、Applied、Closed 分别是 execution 的 READY、CHECKING、BLOCKED、APPLIED、TERMINATED。未知停 CHECKING，退回重送新建修订。原单的执行状态独立于关联申请。

- 只有换店、增加别店兼岗、临时支援先接收店确认，随后审批，接收仅姓名、工号、岗位、日期，可同一合格人办两步。其他 PRD 6.2 所列送审均一步，无单独编制审批。提交前逐步验证有效候选及到岗资格，全无人不收。每代一张 task 加候选池，待办读取即时复验。审批按 step_no、generation、version 条件抢占，先处理的唯一有效，余人不留意见。送审后规则版本固定，失权收回，仍有人不能换，全部失效才停；按原规则重查有新人则关旧代重派，不重走已批步，仍无人才独立终止审批。
- 申请人、历次经办、员工本人及代理双方和合并别名按自然人回避，核对同样避开本人和整组经办。入职审批必须有人能查原件，实际同意者须有本修订本人查看记录。收回代办、换绑或范围改变均重算。接手须符合下表，按原单和关联改期的参与记录双向回避。已批入职只豁免原经办离职、停用，不豁免实际查验。改动只认该次提交人的绑定。
- 6.10 异常终止仅从执行 BLOCKED 进入。由有权独立处置者核实未生效、旧尝试关闭、无重复、复核权限与事由后才置 TERMINATED，记录原因、evidence_ref、terminate_command_id、请求及结束时间，封旧请求、退本次未转实预留、释放在办键和事件一次提交。通用处置回避本人、历次经办、提出人和自行认定失权者。单纯暂失权等原绑定恢复，永久失效或批准依据确实无法恢复按 6.10 限定事由处置后另单重审。异动取消、未入职、替代和原离职另依下文，不能以终止代替正常审批。

### 接手的条件和职责

处置人先核实原经办离职、停用、换绑、失去办理范围或查重涉及不可见人员。最后一种允许原经办仍在职，不能向其显示候选详情或人数。无相应事由不得指派。接手者必须是另一位同时覆盖本单和冲突范围、具备该动作和必需资料权的 HR。无人合格保留原单及进度，提示补人，不能删单重开。只允许下列进度。

| 业务进度 | 可移交的动作与不变项 |
| --- | --- |
| 入职待发起、待填写、待核验、待补交、审批退回 | 延续原步骤、填写模式、资料和补件清单。本人填写权不转给 HR，代录、核验分别验权。重新送审以接手人本次提交绑定为准 |
| 入职待到岗，尚未确认 | 核实资料异议并留结论，跟进受阻的实际出勤、结算。尚未到店可申请计划改期，须独立审批。亲验、填实际日期、确认到岗或未到另验门店到岗权。已报到日锁定但尚未确认的，只移交待到岗阶段允许的核实事项，不移交处置、亲验和执行权 |
| 异动或离职待提交，含退回或撤回后 | 当前经办可补充并重新送审，新提交人按本次修订验权。不得以接手改变已批准的异动或离职 |

1. 审批中（含审批受阻）的原单或正在审批的关联改期，不能直接换经办。由本次仍获权的提交人撤回、审批人退回，或按 6.10 重查仍无人后独立终止审批，再按最新进度判断。提交人已失权而仍有审批人，走退回。结果未知只回查。已确认到岗后执行受阻，仅按核实职责另派有权 HR 补查，保留原查验和执行身份。已批异动按原身份恢复或依法结束，已批原离职只能按 15.7 的恢复执行、改期、取消或替代办理，两者均不能接手续用批准。
2. 按 15.3 锁企业及相关自然人、原单和关联单、当前修订及提交绑定、任务、执行、历次 involvement。对照 hcm_task 已批准步骤、提交快照和历史事件补验，身份无法还原先停。接手者及其委托双方按原身份、当前根、别号和历史绑定均不得命中员工本人或已批准本单及关联改期的实际人和委托人。反向在候选生成、打开原件、抢审批和落决定时，排除整条经办和接手链（含代办双方）对该单及改期的审批。更换账号、离职重入、拆回均不解除原回避。接收与批准仍按原两步规则。
3. 条件更新 docket 的版本、原经办绑定和经办代次。接手与审批、撤回、查验、再次接手共用根锁，先成者记录新版本，后者旧请求拒绝，重读后再判。批准先成仍排除批准人，接手先成使旧待办失效。旧待办仍有其他合格人时只撤冲突来源。指派人与接手人提交时均重验，失权或审计失败整笔回滚，响应丢失按命令查唯一代次。记录原创建人、前后经办、指派人、原因、时刻、进度和受影响的核验。
4. 接手本身不执行 personnel_approval_revise.go 的换人清空。可编辑稿上保留原字段及材料，docket 指向现经办，原修订创建和提交证据不动。若需另开稿按 previous_id 复制仍合法的版本引用，过期只留受限历史。升 owner_epoch 与 fill_epoch，代录移交实际填写资格，关闭旧经办相关的待办、缓存和下载票据。签发、重发、分块和下载均验本单当前代次、绑定、字段、用途、期限及状态，旧方不得凭原经办身份看件或操作，重新申请同单经办链接也拒绝，不得用已失效的核验资格绕取，操作记录不授读权。核验只沿用仍满足依赖者，接手者曾核同名则整组重派。
5. 经办在批准后离职或停用，即使尚无人接手，资料无异议时到岗人仍可确认到岗、据实确认未入职或独立提出改期。反馈对不上须先由当前合格经办核实并记结论，确错按批准纠错处理。原经办只失范围或换绑须复查原批准，不能由新人代用。兼查验身份另查原绑定及查验权。

### 候选与核对依据

- 按原规则同一步只建一张 hcm_task。task_pool.source_key 用直接授权证明号或委托原行号加版本，后者必须有被代理人。本人兼受多人委托分行保存，按目标和实际人合并展示。逐来源验授权、显式拒绝、双方有效期和自然人回避，禁止拼接。决定时指定一条有效来源，锁目标、代次和版本，胜者在任务写身份及代理、evidence 写池行与授权版，其余行关闭。代理撤销只撤该来源，其他有效者继续。全部失效才按原规则重派下一代，无人按 6.10 暂停、重查、终止审批并退回，不能改原指定人。
- 独立核对由 review 持任务，task_pool 直接指 review，未决时 C 空，仅合格核对人可查所需信息。失权或已核者接手，旧结论失效，关闭旧代并按原范围重派。无合格人暂停、提示补人，有权处置人可写原因退回经办，不执行审批终止。核定写唯一来源、C、时间、说明、逐项版本与 evidence。同名逐候选给出同人、异人或待补证，同人返回本人核证，异人才放行该项，待补证退核实，批准后只补依据。独立核对与经办本人可做的常规资料查验分别授权。独立业务修订借 PENDING 和 current_step=1 标记待核，由 review 唯一占用该步，核准转 APPROVED、退组转 RETURNED，清 current_step，不造 hcm_task。作为入职附属检查的同名核对只推进 review，不改所属申请的审批状态。

### 同名候选整组回避和逐份核实

perstore/distinct.go 的单一候选证明仅供原业务追溯。新入职、重新入职、名单、资料改动和批准后补核均由同一规则判断，不能以已审过某份名单替代。

- 企业锁内从全部已核归属、别名、旧号及在办登记重建匹配集合，不能先按核对人的可见范围裁剪。以根单 match_epoch 和 evidence 冻结本次组的全部候选原号及根、版本、本人及名单组、姓名与证件依赖版、归属版和参与人。set_digest 绑定这份有序清单。每位存量候选一条同代 review，object_key 指稳定候选号。未核清身份的在办登记冲突先核实，不造 person。按组核行数、成员逐项相等及摘要，防漏核。成员集合只用于后台回避与判定，不作核对页可见清单。面向核对人的详情每次只给当事双方获权的必要项。
- 入池、列待办、取原件或重发、提交结论、送审、恢复与正式采用都重验最新全集。实际核对人和所用代理关系双方按全部身份与别名，均不得是申请人、任一被比对员工、同组名单中任一人或整组历次经办含接手人。即使只核对丙，候选乙也不能直接或借委托处理。候选新增、归属或关键资料变化、核对人接手或后发现其属于回避范围，锁内升组代，逐项置旧 review 失效、保留旧结论和证据、关闭旧池和原件链接，按最新全集重核。仅个别待办来源撤销不抹去其他有效来源，已失资格者的结论不沿用。无人合格暂停，按 6.10 补人或由处置人退回。失权时不展示隐藏候选。
- photo_state 按候选记可用、从未收取、已清除或待查。原件存在但无查看权必须转有权 HR，不能按缺件放行。到期封闭、暂缓限原事、状态存疑或读取失败均不借用，不推断已清。核实确属从未收取或已依法清除时，记录名单来源或清除凭据及原因。另一位合格 HR 逐人比对本人新交证件、不可还原号码的核对结果、已核准名册及工号经历。proof_id 关联同修订 evidence，逐项保存核验来源、版本、核对结果、说明引用和实际核对身份，不还原旧图，不把新证件原文写进证据。没有足够证据必须待补证，不得默认为异人。
- 提交按 review 版本、组代、源资格和候选版同时抢占，写结论及凭据后才关该任务。竞办仅一次有效，证据写失败不落结论，回包丢失重验后查原命令。所有候选均有当前异人结论才通过同名检查。有同人或矛盾先请本人核证、核归属，不自动合并或重复建人。批准后只补核实依据，不改批准内容。依据未变且核清异人可回原步，未查验回待到岗，已有有效查验的按 15.5 续办。

```mermaid
stateDiagram-v2
    [*] --> 核候选全集
    核候选全集 --> 暂停: 无合格人
    暂停 --> 核候选全集: 补人重查
    核候选全集 --> 逐人核对: 排除整组冲突
    逐人核对 --> 核候选全集: 接手冲突或换版
    逐人核对 --> 待补证: 依据不足
    待补证 --> 核候选全集: 补齐复核
    逐人核对 --> 核本人归属: 同人或矛盾
    逐人核对 --> 返回原步: 全组异人
    核本人归属 --> [*]
    返回原步 --> [*]
```

### PER 业务执行与原批准的对应

flow/execution.go 的通用 DISPATCH 以原 DueAt 为准，组织业务沿用。人事新修订按冻结业务类型唯一分流，禁两套执行器同时领取。保留 execution 原 due_at、effect_key、input_digest。批准时建 instruction 首代，原摘要匹配原批准，basis_digest 绑定原摘要、有效日、改期回执、已有查验及代次。排程、手动确认及恢复全用未封代次和所属地有效日。只允许同根已落实改期在锁内封旧代、新立下一代，校验批准链及 APPLIED 回执。旧日和旧尝试不再驱动执行。重算到期仍须满足亲验或业务确认，禁止通用接口提前执行。

| 当前与动作 | 核准证据与同事务结果 |
| --- | --- |
| READY → BLOCKED | 确认未办成且存在实质阻碍，未到原到期日、未尝试也须先记事实，例如实际日被锁。仅等待核号或余量、未到日不转。关闭未完成的异动取消请求 |
| READY → CHECKING | 到期、业务确认及当前依据齐备，条件更新 version 和 attempt_no，按指令代次、尝试号唯一记 evidence。先取得执行权则未决取消失效 |
| CHECKING → APPLIED 或 BLOCKED | 未知留原状态仅查。成功同事务记采用和回执，后续只能更正。证实未办成且旧尝试不可再投才记受阻及 evidence_ref |
| READY → TERMINATED，未入职 | 尚未执行、没有在途改动、确实未到且无报到争议，由该店有到岗确认权的 HR 或门店人员一人记原因和 arrival。员工本人不得办。已报到或证实号尽均禁此路 |
| READY → TERMINATED，异动取消 | 尚待生效，按自然人回避员工本人，由具取消权者写原因、另一具确认权者确认。两人分别覆盖全范围，重查同修订、身份、代办和资格，失权则本次取消失效。仅等核号也可办。一旦先进入 BLOCKED 就不得走此路 |
| READY 或 BLOCKED → TERMINATED，仅原离职安排 | 重新审批的取消实际生效，或符合替代条件的新单已获批。按 15.7 原子封旧与登记结果，不以原提交人恢复为取消条件。不借改期关闭原安排，原离职无通用异常终止 |
| BLOCKED → TERMINATED，异常 | 限 6.10 指明的事由和独立处置人。含已批未成的共用改动依据失效，先记受阻再核实终止。不得从 READY 直接异常关闭，也不将审批受阻当执行受阻 |
| BLOCKED → READY | 已排除阻碍，旧尝试已封，复查原资格、有效指令及业务条件，废止原处置，回原步骤。实到日解锁只恢复重新查验入口，不接续失效亲验，不自动执行 |

**受阻证据和封止次序。**

1. 先锁 15.3 所列对象及关联改动、指令、decision 和所有尝试。每次受阻以 execution.id、version 为事件键和版号追加 evidence。basis 按项存起止状态、最新有效代、原因、受影响公司账套及业务、日期交集、锁定及更正核准版、资格版、最后尝试与未生效凭据、并发取消处理结果。instruction.current_block_id 指向同修订本代当前记录，执行受阻必有。未尝试也核无重复、无其他生效途径。待核原因只阻断，不据此终止。审批阶段 Blocked 只有任务和修订，不能据此预建 execution 或占用终止凭据。正常取消先办完只回原结果，先核出锁定受阻则连同未决取消失效一并提交。
2. 异常处置只能在已登记的执行 BLOCKED 上发起。签署前锁内对照 decision 的执行版本、指令代、阻碍凭据和批准摘要，重验处置者身份、授权、回避、业务类别及完整范围。查每段锁的当前有效性与核准记录、待核更正、待决取消、改期两份结果、发号和旧尝试。实际已来须验历次查验回避及出勤交接。独立者需覆盖全部受影响公司、账套、门店及事项。已核明存在其他未决关闭先处理互斥，不能以最后一次提交覆盖已有结果。锁定、号尽等事由并存要分别核，临时失权本身不准终止，也不抹去其他已证实的独立事由。原离职取消及替代、关联改动、结果未明不能借此越过。
3. 依据改变、解锁、资格变化、重报、恢复或指令换代即作废旧关闭资格。每条关闭命令绑定本次前置状态、执行版本、代次和受阻证据（异常必填），同键不得转作新的关闭尝试。锁未覆盖、已可办或处置人失权，拒绝旧签署并使该 decision 失效。失效依据和版本作为独立处理结果落账，不能随拒绝响应回滚，也不保留阻止恢复的终止标记。另有阻碍则升执行版本、重记最新阻碍并留 BLOCKED，不能拿旧理由关单。全部解除转 READY 时清 current_block_id，留历史。换人或再次遇同一原因也须新核，禁止旧请求复活。处置核查阶段不用 terminate_command_id 占位。
4. 合法关闭终点统一为 TERMINATED。以状态、版本及指令代条件更新，异常还须匹配 block_id。以执行号及阻碍记录号反查同修订的 evidence 和现行代，旧签署不能绑定新阻碍。按 0003 写 evidence_ref、terminate_command_id、terminate_requested_at、finished_at，封未结指令并留已核尝试证据，原修订仍 APPROVED。依 0009 原 claim 全组 RELEASED，按本次处置范围解除限制、退未转实预留和记事件一次提交。改动仅退新增，替代保留原工作和占用。失败整笔回滚，重试重验，已关闭只查回执。同事务发现阻碍并处置也须依序记录两次状态变化，不能省去中间版本。

审批退回、撤回和无人终止审批均无执行，依 RETURNED 或 WITHDRAWN 放开该修订 claim。执行未知时的查回包含原单、所有关联单、采用结果与回执，不能靠更新时间推断失败。

<a id="per-privacy"></a>

## 15.4 本人、权限和共用资料

### 发单、首次激活和回收

1. 发单前核本人归属、在用账号、历史绑定及业务冲突。发起命令在调用方事务内以登记号为依据，在 accountwrite 增入职分支 创建用户、主成员、凭据和代次。新建时只置不可登录的待激活状态，不要求 HR 提供密码。已有账号须确属本人，仍在职保留原有授权，已离职只恢复本单。同步落 entry_access、本人绑定或待核关联、通知和原单；开户失败整笔回滚，手工稿仍待发起。代录亦同。用户管理另当面核实，发单次激活凭据，本人设密，核定绑定后开本人范围，已用、过期、重发旧件拒绝。新号撞旧档先停带出，复核证件、历史绑定和账号，留原账号，收回误开访问并注销旧会话，不能合并权限。
2. 身份层增加仅限本人入职的会话目的，不走默认选账、普通菜单及通用文件入口。平台先核凭据、用户、成员、代次，再用当前绑定反查 entry_access 与实际单据。待入职只许本人列表、可见详情、填写及补交、本人确认或报错、对应文件、本人办理进度及必要登录操作。账号关联确认前任何读写均拒绝。已有员工的原工作权限仍走原链，不能借选账或直接传 personId、caseId、fileId 切人。新老链接一律重验，绑定或期间改变立即提升 epoch，重新登录再判。
3. 入职后本单只读，其他权限另授。首次业务授权生效时，同一事务核对本人在职、各专用入口的原单已办结且没有其他在办入职，再把 entry_access 的 dedicated 置为 false，并写 `ENTRY_CONVERT` 事件。账号代次不变，旧专用会话因用途不符失效。已取消的入口只清标记，不推进版本，保留原到期任务。条件不齐时只办授权。取消只留本人状态与提示，取消满 30 天无新单才停专用账号，有其他工作只收本单。最后一份工作截止先断旧会话，有其他入职重核再开本人入口。重开另授新单，旧单计期不延长。到期收回靠取消时写入的投递任务，任务写入后不改；它的校验值含企业、账套、入口、账号以及入口版本与账号代次的差，入口跟随账号升代时差不变，30 天计期照旧。

**平台是唯一验真方。** 发单 HR 凭本店入职权触发受限开户，无任意开户或取密权。保留普通 create.go 的 64 字和密码散列检查。人事路径按 1～120 字验证并完整保存 realname，创建禁登用户、主成员、账号代次和 UNVERIFIED 主凭据，credential 为空，普通登录、找回、选账及旧入口均不能绕过。现有账号先查归属和停用原因，原工作有效不改密码。平台 hcm_account_epoch 增 stop_sources J 默认空数组，逐条含来源类型、工作或命令号、起止、代次，历史不明视待核。仅离职或本单专号到期停用且已核本人，才可按新发单恢复本人专用入口，其他封禁、争议或未核归属均不得复开，留待发起。无激活不妨碍已核归属后的代录。

用户管理当面核本人后锁账号、主凭据及所有有效本人关联。user_credential 增 issue_no I?、issue_epoch I?，唯一当前凭据的 activate_token_hash、expires、used 时刻（对应 activate_token_expires_at、activate_token_used_at）为唯一依据。重发先撤旧并换序，其他入口不另发。核本人设密、版本、有效期、未用未撤和当前代次，同事务写密码散列、已用时刻、启用本人登录、正式绑定、账号升代及 activation 事件。升代统一先失效旧 entry_access，按仍有效且核实的本人单逐一建新代关联，注销旧会话与票据。用户已用而响应丢失只查消费结果，不能再次取密。失败回滚。本人入口与其分块、文件在 server/http.go 单独条件注册，须验证会话目的与本人绑定，不能放入免登录名单或依赖普通选账。

### 字段判定和资料修改

按 PRD 6.12 全矩阵逐格初始化。先核企业账套、菜单、动作、对象范围、字段、流程步骤和时点，每个动作必须由一份完整授权覆盖。再按适用职责逐字段取获准集合，显式拒绝优先。本人只走本人列。处理改动前检查 updateMask 和每个字段，禁改字段不能通过嵌套、导入或附件加回。无权不出字段、搜索项、排序项、候选、数量或明细。能看则完整展示，不打星。混合内容取所有资料权限的交集，未知类别封闭。接收、查验、异常核实、核卡、本人、店长、经办和批准的权限均独立。

- 系统管理员按公司指定至少两位不同自然人，不能指定自己。初次整组保存，主动撤销后不足两人拒绝。被动失权剩一位仍可改并提醒补人，零人只沿用。指定不带业务资料权。仅有效负责人可调整公司或单店完整矩阵，无需再批。独立版本不跟公司变，恢复沿用重新取公司版。先返回差异、涉及范围、版本与受影响单数，保存时锁内重算，必看项、本人必填确认、查验身份、经办资料及工资、实际审批所需姓名证件照片和工资、核对所需依据不得被关闭，导致在办步骤无人合格则拒绝。修改含查看，反向同步取消。强制原因、审计、立即失效旧页与链接，通知其他负责人，不含个人信息。
- 入职按目的店，在职按主店，当前公司与历史工作分别验。共用修改按真实在职集合含各公司门店核验，经办、代理、复核及审批者各自完整覆盖，不拼权限。提交、同意、写入、续办时锁内重算范围和原版摘要。电话由获权 HR 直接改，姓名或证件另审，换卡另一位 HR 核对。卡审核前只用原卡，换卡须本人，新姓名重核持有人。旧版留原工作历史，现值更新一次，不反改已结工资。变化时按下述规则判失效。提交人和核对人不能同人或是员工本人。无合格人则暂停、重派或按权退回。
- 新入职或恢复、退出均重算在职范围。另一家公司仍在职，只读现行姓名、手机号、证件和工资卡，缺照片仅补本单，缺号码先按详情补。最后一份工作截止后重新确认、重拍证件和卡；本人第一次打开待办的单时列出补交项并结束旧登录，每份工作实际停权时或以后已经结束过登录的不再结束一次，重新登录一次就能补交。逾期批准的按实际停权时刻算，不按最后工作日；合法副本不随他司旧件一起删。未送审时合并新增补交项，原待核验或审批退回转待补交，未变化项保留。代录须重新核对，旧当面记录失效。已送审先退回或撤回，已批先核原依据，不能直接换版。外公司恢复若影响已送审入职，优先让入职继续，恢复侧停止。先恢复则入职按实重核，先换卡则恢复沿用新卡，先恢复扩大范围则旧核卡失效。
- 证件查重按租户、类型和规范化号码算独立带密钥标记，覆盖现档和别名。本人提交、代录、修改、送审及办成前重查。命中唯一可信档保留原人，证据冲突或多档停办，只有同名须另一 HR 逐个核对。无权转办不透露候选，不能因看不到就新建。批准后新增同名，核清不同人后回原步骤；认同人先核原批准，不能直接合并。
- 合并、拆回锁两份根、归属、工作、在办事项和账户。两方分别查全范围，经办和独立审批分别验。禁止同公司同时在职、再次合并、无管理接替、共用卡不一致或冲突未清。查两份原件的合法用途，缺授权转办，缺原件则当面比对两份标记、名册、任职及变更证明，临时输入核后销毁，不留新原件。证据不足先补，无法用原号时只并归属，现职缺件另审。按当前或最近工作核准公司主号，别号可查不可重发，不能换卡。resolution 与 evidence 分工保存原归属与去向，清退变化身份的委托、授权、预约和旧会话，管理连续性与拒绝项仍检查。拆回只还原原归属，后有新入转离生效则拒绝。工资账本只发更正事项，不复原已清原文。

**共用变更与历史查看。** evidence 逐项冻结旧 profile 版、整卡版、提交人原绑定与权限依据、在职工作及公司门店集合和生效截止。范围、原值、提交绑定或相应授权改变，即便暂失也作废本次申请。仅待办核对人失权且内容未变时换代重核，审批中单纯审批人失权按审批池。核准后写入前任一必要资格或依据失效不得重派续用。经办直改未提交则整笔拒绝；在审由系统在企业锁下据客观版本差异写带原因的 RETURNED，核对作废，已批未成先记执行受阻，再由相应有权独立处置人按 15.3 复核失效与未办凭据后封止，释放限制后另提。未知先查，已成另办。恢复申请另按 15.7。

retention 对每份工作与资料版按实际获准时刻记 [from_at,use_until)，scope_key 含工作、事项与资料项。现值切换、调出与恢复同事务结束旧用途或新增获准用途，截止先按当地次日截断，迟办不得越界。历史按查询时点匹配原合法区间和未到期副本，当前权限再过滤。甲 24 日截止、乙 25 日换卡、甲 27 日恢复，甲只从 27 日实际办成时获现卡访问，25～26 日不能读乙版。补回工作期间不补发历史资料权。

**字段上限。** 公司及单店矩阵都先套 PRD 6.12 硬限制。本人永不开放工资组、编制、他人资料、审批意见、查重与后台核实说明。接收限姓名、工号、日期、岗位。审批、接收、核对不能代改原文，店长身份不授修改，离职原因默认隐藏可另授权。实际日期及未入职原因限到岗权，余额任何人不得改，免占只改原因等申请值。无卡或证件查看权但已核仅给核对结论。变更事件固化新旧版、差异、范围和原因，锁内比较公司及店版，不允许旧页覆盖。

### 授权与业务的接口边界

- PLAT 继续管理实名核验、用户、主成员、初始凭据和会话代次。activation 只记发行与失效历史，不再维护一份登录密码。本人凭据校验直接走身份层，不把未激活用户装成有账套权限的 HR。必要的临时绑定只关联入职登记，尚无正式 person 时不生成员工号或任职。核准本人后才把登记关联到正式档案。补录名单不强制开户。
- 资料权限仅能缩小或在动作许可内配置，不能新增平台角色、数据范围或管理资格。所有涉及 PII 的查询、文件读取及失败回执在服务侧按同一策略过滤。账号换绑、撤权、资料版本变化和锁定到期均触发权限重新计算，身份服务不可用则关闭相关操作。旧在职号码已清除时只可由提供的新号码比对，不通过搜索提示反推原文。
- 足以认定同一人的证件、核对标记、历史账号或已证实登记均映射到同一 subject_key。暂无可信匹配时保留独立登记键和候选，不因同名合并。租户锁内合并在办键前核全部来源，若碰到重复申请先暂停核实，只能消除已证明的重复，不把第一张单的资格转给另一人。跨公司使用已有档案须先验证账号归属，第二家仅在自己的单据和本工作合法期间获得所需使用权。

### 初始字段矩阵

来源为已通过稿 6.12。表内“能看能改”仅在已获权动作内生效，“—”为隐藏。核验、说明、退回与材料继承所属资料限制，兼任不能自审。店长的离职原因默认关闭，授权负责人可按需开放。

| 资料 | 经办 HR | 审批人 | 门店负责人 | 到岗确认人 | 员工本人 |
| --- | --- | --- | --- | --- | --- |
| 管哪些人 | 获准办理的员工或单据 | 获准审批或已审批且仍能查看的单据 | 本店员工 | **只有自己能确认的待到岗入职单，办完后不再显示** | 只有自己 |
| 姓名 | 能看能改 | 看 | 看 | 看 | 能看能改 |
| 手机号 | 能看能改 | 看 | 看 | 看 | 能看能改 |
| 证件类型、证件号码 | 能看能改 | 看 | — | 看 | 能看能改 |
| 身份证照片 | 能看能改 | 看 | — | 看 | 能看能改 |
| 开户银行、银行卡号、持卡人 | 能看能改 | — | — | — | 能看能改 |
| 银行卡照片 | 能看能改 | — | — | — | 能看能改 |
| 入职登记表、其他材料 | 能看能改 | 只看核验结果 | — | — | 能看能改 |
| 公司、部门、门店、岗位、日期、上级、用工类型 | 能看能改 | 看 | 看 | 看 | 看 |
| 工号、员工状态、岗位变动记录 | 看 | 看 | 看 | — | 看本人入职结果 |
| 工资金额 | 能看能改 | 看 | — | — | 看 |
| 工资组 | 能看能改 | 看 | — | — | — |
| 编制余额、不占编制的原因 | 能看能改 | 看 | 看 | — | — |
| 代录原因 | 能看能改 | 看 | — | — | — |
| 本人确认及当面核对情况 | 看，获权 HR 可记当面核对 | 看 | — | 看结果 | 可确认或报错 |
| 核验结果（按所属资料显示） | 能看能改 | 看 | 看 | 看 | 仅本人填写提示 |
| 审批意见 | 看 | 看 | — | — | — |
| 到岗日期、未入职的原因 | 看 | 看 | 看 | 能看能改 | — |
| 离职原因和说明（第 24 条） | 能看能改 | 看 | — | — | — |
| 离职交接事项 | 能看能改 | 看 | 看 | — | — |
| 修改姓名或证件的证明材料 | 能看能改 | 看 | — | — | — |
| 备注 | 能看能改 | — | — | — | — |

### 加密、识别和授权读取

采用现有受控存储，号码、手机、银行卡整组、工资、照片、识别结果、受限说明及文件副本含暂存均用标准库 AES-256-GCM 独立随机 nonce，认证上下文绑定企业、不可变 uid、用途与版本。密钥由库外受控设施按用途分离，证件匹配使用独立 HMAC-SHA-256，首批不换匹配密钥。启动校验版本和既有校验值，缺失或错配拒绝对应写入、导入及读取。加密键换版先双读新写，按版本条件重封、验读及对账，存量和可恢复备份全部处理后再退旧键。禁止默认密钥、敏感明文缓存、埋点、文件名、错误回显、日志和业务快照副本。需要原文时在受控边界复核资料版本、用途、到期、登录和当前授权，写入成功查看记录才允许返回，长下载持续检查。记录失败关闭返回。撤权或过期立即断旧链接。

识别进程部署在公司系统内，不向外发送照片或结果。仅取被授权的当前证件或卡图，本地任务按照片版和字段摘要领取，限时失败、关闭或看不清均可人工继续。识别给本人提示但不拦完整提交，HR 优先核异常，号码不符、缺角、反光或看不清须人工核实并留说明，不自动通过或退回。迟到结果不覆盖录入或通过结论。身份证比姓名、号码和有效期，卡比号码及姓名，其他证件人工核资料页并在到岗核实物。无姓名卡要确认本人并说明，真非本人必退。识别误差或证件过期等例外按 6.6 逐项说明，改期重算有效期。上线前用授权或合成样本核识别效果并交用户看，不自定准确率。

**原件核看。** 审批查看先锁本修订、步骤、池行及原件用途。set_digest 覆盖当前任务代次、实际及代理双方绑定与资格版、资料范围和必看件有序清单（证件类型、正反面或明确双面同件、其他证件资料页、asset 版、secret 号）。每件先提交授准记录才返原文，传送完成再记完整返回，客户端完整展示后自动回传随机 read_key 逐件确认核看，无需另点按钮，传输失败或未确认不能计入。普通预览和详情不签审批证明。同意时锁内重建同一集合，逐件对齐三个阶段和当前有效来源。缺面、同照片重送新修订、换绑、撤权后恢复、换代或换委托均须重新查看。

<a id="per-arrival"></a>

## 15.5 入职与实际报到

```mermaid
stateDiagram-v2
    [*] --> 待发起
    待发起 --> 待填写: 同步开户
    待填写 --> 待核验: 本人提交或代录
    待核验 --> 待补交
    待补交 --> 待核验: 补齐重认
    待核验 --> 审批中: 预留
    审批中 --> 审批退回: 退回
    审批退回 --> 待核验: 修订后复查
    审批退回 --> 待补交: 指定本人补
    审批中 --> 待核验: 撤回另开稿
    审批中 --> 待到岗: 入职批准
    待到岗 --> 改期中: 送审
    改期中 --> 未确认到岗: 仅改计划或退回
    未确认到岗 --> 待到岗
    待到岗 --> 日期受阻: 已来但未能送审
    日期受阻 --> 待到岗: 只恢复查验
    日期受阻 --> 已取消: 独立终止
    待到岗 --> 已取消: 确实没来
    待到岗 --> 办理中: 亲验且日期相符
    改期中 --> 办理中: 已亲验且新日落实
    办理中 --> 已入职: 唯一回执
    办理中 --> 没办成: 证实失败
    没办成 --> 办理中: 续办
    没办成 --> 已取消: 独立终止
    已取消 --> [*]
    已入职 --> [*]
```

图为主路径，退回、卡住和待查按 15.3 叠加。待发起、待填写、待补交、待核验及审批退回由 docket.stage 记录，未送审共用草稿态，员工仅可改本人步骤或点名补交字段。HR 仅在待填写、待核验及审批退回改用工安排，改变资料重新核验对应项。HR 代录留原因、经办和时间，可自行核验，代录未获本人确认可先送审，审批端明示。待核验及审批退回可改代录字段，作废旧确认并重新比对。报错必须先改正重认或核实无误且本人认可，不得拿当面核对消除异议。须本人确认或获权 HR 当面逐项核对后到岗，报错先核实。接手及同名待核是当前步骤的办理限制，按 15.3 判定，不生成新的审批步骤。入职退回单独列示，改好重送，需补交先转本人。逾期未填不自动取消。草稿丢弃、待填写至核验及审批退回取消均保留办理证据。获批后不能经办自行取消。真未到且无改动或受阻，由一位有权 HR 或门店查验人写原因直接结束。误确认、已批需纠错或整单终止重开，负责本店可办入职的 HR 另建新单，按新旧权限及期限复制合法资料，缺件回填写，齐全回核验，重验重审，不继承代录确认。重开动作以原单号及结束版本唯一关联新单，连点及失联重试只取已关联单；同一次已报到须先核真实日期可办、旧执行终止、可用工号或已核历史号和结算范围。

**填写版本。** 未发起和非本人填写业务不设填写人，docket.fill_mode 取“不适用”，fill_epoch 自 1 增。本人模式 writer_ref 指登记与本人账号，核 entry_access 当前代，代录指现经办绑定。切换按 6.6 留代录原因类型、不便或无法登录及其他说明、操作者和时间，保留原值，换人、换步骤或切模式同时升填写代。以当前修订、版本、填写代和身份条件更新，旧页不能并写，员工仍能核对代录内容。

form 按字段记值引用、edition、来源、照片集合与核验依赖，allowed_fields 只列本步可写和可补字段，补交逐项有原因和需要确认的只读版。review 逐项核验，evidence 按字段集合及各版记录本人真实性勾选和提交、代录确认、异议、核实、本人认可或当面核对的身份、时刻、结论。整卡联动银行、持有人、号码及照片，改名联动核卡与查重。本人项或代录内容改变使相关确认失效，代录整体确认和当面记录重做，无关核验沿用时写新旧版依赖对照。本人提交须勾选真实，补齐并按要求重认。仅能看完整代录内容且获权的 HR 可当面逐项核实，未解决异议不能替代。

入职原申请审批退回、无人终止审批或撤回时同事务保留原终态和原因，以 previous_id 连原修订，新建下一号 DRAFT 并切 case.current_no 和 docket，分别列审批退回或待核验。按当前在职变化合并补件，待补交不收审批。旧修订只读，重送仅冻结新稿，旧核看、待办与受理序不继承。

**输入约束。** 姓名 1～120 字，号码及业务键 1～64 字保留前零，手机含区号规范后 6～15 位并查属地格式。居民身份证查位数、日期和校验码，两面分传或勾选双面同件，其他证件至少资料页。银行 1～60 字，去空格后卡号 12～19 位、本人且至少一张清晰卡照。工资十进制文本 0.01～999999999.99，最多两位小数，币种单位来自有效工资组。岗位带出部门、工作地、上级，允许换有效上级，缺或多个需选，批量可送审前补。全职明确无试用或填结束日二选一，其余可选，变日重验。人员和岗位由 HR 选，工资等用工安排发单前必齐，卡证及本人材料送审前齐。操作原因按 5.1 去空白 1～500 字，备注至多 500 字。

**改期两份结果。** 未到时现经办或到岗确认人可申请，已来只能有本店到岗权且实际亲验者填写，计划在审不能转作亲验，先撤回或退回。核完本人确认和异议、试用、同名、权限、证件、锁定与新增编制后独立重审。改期为关联单，先查改期执行，再查原单执行。已批未写新日且失败冻结原安排，经执行受阻和独立复核确实无法继续，只终止改期并退新增。改期写入后不得退原日，已查验则自动入职，失败按新日续办或整单独立终止。任一步未知只查，查验材料权限一离开可确认步骤就收回。原经办兼实际查验人时仍核后者原身份与资格。

**已批资料纠错。** 到岗核实发现不符时只登记异议、通知有权 HR。本人认可无误后仍依实际日办理；必须改批准内容时，待到岗与已报到未办成都须先记实质受阻，再按 15.3 独立验实并终止未生效原单，方可重开。已正式入职的日期不从此入口更改。因资料、工号或日期同时受阻时仍须保留本人报到和出勤交接。

**实到日锁定。** 先把报到和亲验分别作为独立事实命令提交，不能让后续送审失败回滚证据。23 日批 26 日，24 日上班，25 日补报，arrival 记实际 24 日、查验与补报时刻 25 日、记录出处、查验人、结论与锁定版。仅有消息先记来源待核。原批准期间从 26 日起，未覆盖 24 日，先锁 24 日即不得送审，原执行 BLOCKED，无改期待办，名册仍待入职，保留原预留。若已送未批先撤回、退回或无人独立终止审批，只退新增再判。已有冲突批准则拒绝启锁。三个时间不混用，不填 26 日或未入职。

- HR 核员工、门店、时段及考勤，followup 记出勤、承接人、时间、待办及工资回执。依据待核保留；纠正生效后只回查验，有权者重新亲验署名，按 24 日重查重报重审。25 日已满则两天均不新增预留，等补足，不走锁定终止。原查验人送审前失权可换人重新验，已批准依赖的原查验不能冒认。
- 确实不能按实办理，须有公司、账套、门店入职处置权，且回避本人、历次经办、提出和查验人。核双人锁定依据、范围、实际日期、出勤交接、无重复入职和在途结果。未发出也要查，旧尝试已关、原单未生效才按 15.3 终止。并发重提先成则旧终止无效，反序拒绝旧请求；与号尽并存仍核出勤。本人见已报到未办成，HR 继续未结事项。以后同次报到日期可办才另单重审，核清已结不重复。

### 报到、查验、执行分别记账

- 第一次报到在企业锁内按已核本人、公司和同一次报到的来源凭证查重，建立永久 episode_key，arrival 记录事实序号。更正沿用该键追加事实版，另单重开须反查原报到及全部旧引用，写入新修订和新工作依据，不从新单号重新生成。无法辨别是否同一次先核实。
- 亲验引用报到事实和版，逐次新 try_key，arrival_check 锁原单按版追加。每个 inspection_id 只可绑定一个尝试及至多一个改期修订，首次绑定后不可替换，复合归属、唯一性和原单仅一条当前尝试由提交约束检查。计划改期无亲验，原日相符的直接确认无改期。blocks 逐项记原因、公司账套业务、受影响日期交集、每段锁号和版本、生效时刻、证据与缺额。送审不成也提交受阻结果与原单状态，不建改期待办，不随被拒的预留回滚。每次启锁、重报、退回、重查和关单重建整组，展示最新尝试全部未解事项。
- 报到已来即禁止未到操作。改期撤回、退回、无人终止审批、未写新日终止或查验作废，追加该尝试失效并保留历史，不再允许原日执行，须另次亲验；已批已落实后依相应指令和原亲验资格续办。原日直接查验在同代另以 evidence 固定 inspection_id 与批准、指令版本的校验摘要，无须改动原执行摘要。改期执行与原入职执行分别唯一，先查前者再查后者。入职 APPLIED 只接受当前有效日、查验版及有效授权全部一致的原执行。结果不明只核原指令，恢复待到岗不会自动确认。

| 当地业务日 | 门店和 HR | 原执行与改期 | 交接及占用 |
| --- | --- | --- | --- |
| 23 日 | 原计划获批 | 原执行最早 26 日 | 留 26 日起编制及新号数量 |
| 24 日 | 实际上班，保留出处 | 当日已锁，尚未补报 | 出勤归 24 日 |
| 25 日补报 | 登记实到后亲验 | 先记事实再记被拦，原执行提前受阻，改期尚未送出 | 登记承接，24、25 日均不加占 |
| 解锁后 | 重新亲验并按 24 日重审 | 新日落实才切原执行代，最早日为 24 日，实际操作时间如实留存 | 若 25 日仍满则整段等待，旧锁不能作为终止依据 |
| 确实不能办 | 独立核实并关单 | 封原执行、保留实到 | 只退未转实，继续跟进未结 |

<a id="per-moves"></a>

## 15.6 人员号、编制与任职期间

### 审核依据与来源

受控配置按 6.2 分公司、业务、门店、账套及有效期间校验。policy 的 APPROVAL 类用不同 policy_key 分离启用日期、核算组合、锁定、容量与审批规则草案，NUMBER 区分内部号与公司工号，TEMPLATE 区分两种模板。原始版本、准备人、独立核对人、校验摘要、作用范围和生效时刻不可改写。变更先核受影响的预约、已批准业务和版本交集，再原子切换。历史来源只引用，不从账号岗位推导实际工资、出勤或责任。

**政策与岗位的来源。** spec 逐版含 schemaVersion、subtype、companyKey、bookScope、orgScope、zone（账套 IANA 时区）、business、依据引用，跨账套范围列出逐账套时区并核同一业务日口径，日期由政策 D 定义。NUMBER 加 seriesKey、prefix、width、核准上限证据；MATCH 加类型、规范化与标记版；TEMPLATE 加模板类别、列清单、校验版及签认摘要。APPROVAL 按子类强制键，启用含真实雇主和启用日，工资组合含组、发薪方、单位、币种及责任版，锁定含业务和生效时刻，审批含步骤、资格与指派，岗位和容量含核准名册版、额度键与数量。各类按范围和子类稳定编号，缺项、跨企业、摘要不符或交叠拒绝。

sys_positions 只有当前岗位及汇报岗位等，ORG 版本不能直接推出历史上级。以双核岗位名册 post_version 关联真实雇主、公司及账套、组织有效版、部门、工作地、稳定岗位和当期岗位号。依业务日从 reports_to 反查核准岗位及当日在职且可选的有效任职段，过滤截止、范围与停用，唯一带出，多名或无默认由 HR 在有效人员中手选。form 和 basis 记本人选择的上级人、工作、段与岗位版，跨期重查。不可从账号猜测。缺岗位版不送审。

额度键固定为同企业公司、门店、稳定岗位的一对一映射，跨账套不得重复建池。capacity 每版必须完整落入对应岗位版，联合核期限。核准限额 L 产生稳定单位 1 至 L，续版同号继承。减编先核逐片现有占用、预留和旧预约，超额或被占高位无法承接先拒绝，不擅自挪号。开放需求必须有连续开放末段，缺版或缺日即无可用额。每个需占岗位一单位，seat.amount 记 1，segment 的份额另算 FTE，零份额不免占。免占仍建 QUOTA 依据记核准类型、原因引用和修订，无 seat。ORG 调整与 PER 同锁重查 post_version、现行段、seat、所有未结束 docket（含草稿及只有登记号者）、改期和旧三类预约。分别解析版本，不能读懂的先拦并定位，按权限返回原单、岗位及日期，隐藏影响只给阻断提示。

### 目标公司发号和余额

- 永久号按企业，工号按目标公司，保留原格式和前零，发号不依赖登录账号。配置人准备、另一人核准后启用大写字母简称，大小写归一且企业内唯一。新公司无存量从 00001 开始。已有号码先对照全部在离职原册，取核准最大流水。无档案旧员工 HR 找原册，另一 HR 独立核对本人和原号。无法证实就停在待核。返聘或调回沿用公司主号，不占新号。
- 跨门店、账套的入职与调入共锁 series 及 counter。余额为 max(0,99999−核准并随发号递增的最大值−有效预留总数)。送审连同编制一次预留数量，免占也要核号。已有有效预留不重扣，改期沿用原单。提交前不发号，办成才以 NextNumber 固定宽度 5 取号，同事务写 staff_owner、STAFF、工作和用毕状态，计数器下一个值允许为 100000 但不再发号。退回、撤回、取消和终止只退相应未用数量，改期单不退原号。规则换版不降序列。
- 碰撞或补录改变最大号，先冻结本公司受影响的收件、批准与新发，查在途结果，双人核准新最大值，不得跳号试发。按原受理时刻及唯一受理号顺序重建资格，核到本人旧号退多留部分。超额未批退回，已批暂缺标等待，退回优先补旧单。暂缺未执行仍按原条件取消异动或如实确认未入职。当正常发出最后一号也立即停收，对旧单先由配置人和另一人复核已发最大号。仅核准最大号已到 99999 且无本人旧号才算用尽，未批不收或退回，已批转受阻。独立者按 15.3 核双方、在途发号、改期两步、实际报到及交接，避开查验人，只关闭确未成功的整单。不得结束原工作、改号制或重用空号。余一号时两单换序均仅先受理者持有。

### 生效、切段与名额

所有日期按相应公司账套时区取业务日，期间为 [开始日,最后一天次日)，空上界无穷，保存 RFC3339 原时刻及属地时区。按组织、岗位、有效上级、工作地、主账、雇主、发薪方、经营方、申报方、法律主体、日历、工资组、币种、核准成本和名额的全部交界点切片，有限期用 per.CoveragePlan 及 orgfacts 校验，末段另证无界覆盖。配置人准备另一人核准，缺依据不凭当前组织猜历史。相同来源、对象、组织、币种的成本分摊须精确合计 1。FTE 采用核准十进制文本，20 位有效、8 位小数，显式零仍计人，缺失待核。不把编制 1 直接当作每份工资折算量。

1. capacity 按门店岗位取有效核准数，缺即零。主岗、兼岗逐岗各占一份，劳务可明确免占并说明，支援共用派出份额。计算所有日期边界之间的有效实占和在办预留，减去本案已经覆盖的部分。额度和编制单位按岗和日有效，旧单位先核对应，不按字符串猜。组织变更和岗位停用含草稿、预留、待到岗和生效段的影响查询，未建档以原单定位。减编后再批、确认或续办重核不足则停。
2. 每段用稳定 quota_key、unit_key 保护相交日期，原岗占转占不新扣，换岗预留新、办成退旧。占转免只在生效退，免转占先留，免转免无收放。改期仅占日期差集，缩短在新日落实后释放。跨容量变更点若无贯穿整期的单位，逐切片选单位，并按边界写多份 seat；单个岗位一日仍只计一次。任一缺口整单不占，报告有权日期。锁内重算时排除自身重复扣减，不忽略他人的后续预留。
3. 0008 禁改编制占用原起日、跨段挂接和重写 RELEASED，延迟校验要求实占包含在对应段中。能直接 HELD → USED 或释放的沿用原逻辑。重切时结束尚未转实的旧预留，按最终新段号写等量占用。既成历史需追溯分割时原行原值保留，仅在有核准替代修订及逐项 before/after 证据时写一次 superseded_by，另写全部仍有效切片。重建 check_per_seat_history、check_per_seat_owner 和排他条件，禁止借替代覆盖他人。延迟核验新旧日期的差集恰与本次批准吻合，仍占部分无重叠无遗漏，释放过的历史保留至实际截止。旧版查询通过原修订回看。所有现行读路径统一排除已替代记录。
4. employment 与未替代 PRIMARY 的并集严格相等且不重叠。主岗切换保留原雇佣，任职段按版本重建，支援 parent_id 同雇佣且全期有派出段。历史切分牵涉多张来源时，0008 的 check_per_effective_history 仅认 correction_of_id 单一原单，新增**替代清单**作为受限例外。evidence 以原表、原行、原修订、原版本、期间、替代结果和被授权范围逐项冻结，只允许已批准覆盖同人同公司及全部相关账套的当前执行写入，提交时核 APPLIED 与 change，禁止无关替代。旧逻辑仍适用单原单路径。重切同时更新 basis、term、pay 及受影响的派出和支援引用。无必要不切主岗。

**核号与排队。** 无档历史号先用独立核对案修订，按本人、历史名册、公司、旧号及起止双核。核准才建 staff_owner 与认领凭据，可先关联 subject_key 而无雇佣，正式建档后补 staff_use。返聘先验原任职查看权、原名和改名证据、最后工作日已过、原离职已确认及无重叠，已有公司主号走沿用。不能核实先补证。

锁 series 后按新修订从 last_seq 递增取公司唯一受理序，连同受理号、时刻、核号代次记入 number_hold。按受理时刻及序号排序，退回重送换修订排新序。公司发号状态未解冻前不得进入发号。发号前先比对所有旧号、号主、政策、计数器与拟发值。发现冲突先提交冻结、升代、阻碍事件和在途标记，不进入取号事务的事实写段。意外唯一冲突则回滚后重取公司锁登记冻结，所有竞争者必须先做同一历史校验，不能跳过未核差异。核号修订的 evidence 记前后最大值、历史范围、配置人和另一核准人、核准版及回查结果。锁内对齐号主、政策和 series，核准最大不得低于已发、旧核准及 counter.next_value 减一，更新 next_value 为最大加一。逐单按序重建本代预留，原序不变，旧单优先，核清读回后才开收。正常发号同事务推进两项最大值与计数器，冻结不影响已核本人旧号。

**归属与拆回。** staff_owner 永指首位号主。按工作和日期从 staff_use 唯一取工作主号，工作全期连续覆盖，按当时真实公司验 owner 与 identifier。每根每公司另选一个公司主号供返聘，优先现职、否则最近已核工作，并列或重叠由另一 HR 查清。其他号只作可搜别号。合并锁原根及合并后根的雇佣并验排他，person.canonical_id 和状态指向新根，历史工作及已发号码留原人，按映射归并，不能把多个 STAFF 直接改挂一人。名册与工资读取按有效映射取工作主号，旧签发读冻结版。

resolution 限 0007 允许的五种目标，逐项留原主与去向。其余 profile、现用卡、标记、使用权在 evidence 按原表、原号、用途、版、原主、新根、替代及前后引用记清单，关联原修订。仅一方有在用卡时归根沿用该版，按获准用途结束原现值、为新根追加同一密文版本的 profile 引用，仅切换当前使用关系，卡内容不变。拆回逐项反查，只还原原主，合并后换过卡的按「各归各的」办，见下段。姓名、手机号、证件在合并后更正过的仍先核清，不直接拆回。不用合拆变相换卡。检验绑定后再开本人授权。提交人及实际审批人按阶段分别验两份范围，执行及重试复验双方和已选材料期限。批准前到期退回重核，批准后依据不再可用，未知只查，证实未办且无法继续才独立终止。旧薪考仅追加更正，旧标记留原主，拆回不重开已清用途。

**合并后更正与换卡。** 手机号、姓名、证件和整卡在主档换版时，同一事务同一时刻结束主档和全部被并档案的同项现值及工作用途，每份在职工作只留新版一份用途。历史版本、密文和原主不改。工作所属档案已并入主档、自己又没有现值时，读主档现值，所以两家公司同时看到新值。用途主体可以是工作所属档案，也可以是它并入过的主档，拆回后的旧用途照常按期清除。

合并后核准过换卡再拆回，两边各归各的：

| 一方 | 拆回后 |
| --- | --- |
| 主档（提交换卡的那份） | 留用最后核准的新卡，版本不动，只结束拆出方工作对新卡的用途 |
| 拆出方，合并前有卡且密文仍可用 | 用合并前自己的密文另立一版，在职工作从拆回时刻起新增用途，清除期限沿用原用途。换过几次都恢复合并前那张 |
| 拆出方，合并前没有卡、原卡已清除或原用途已到期 | 不恢复，按待补处理，也不得到新卡 |

原清单以外的整卡版本只认两种：本次合并转入主档的引用、有 `hcm_per_review` 核对结论的换卡。来源不明的一律不拆。批准凭据的拆回结论带 `CardCheck`，工作台据此提醒核对工资卡，不另发通知。没换过卡的拆回规则不变。

### 双向冲突和异动

送审、批准、确认、续办、组织变更与锁期启用均在 15.3 锁内读全量相关区间。完整判据为 [PRD 6.2 冲突表](../../prd/modules/PER-员工与任职-prd.md#page-conflict)，不能只查同类单，也不能把一个公司阻塞扩大到无关公司。

| 冲突集合 | 同一事务核对和处理 |
| --- | --- |
| 入职、调入、名单、恢复 | 入职自发起与同人其他入职及任一公司名单、合拆互斥。同公司在职、未确认离职及改动、更正、调入、重叠历史均核。调入同时占转出与目标范围，双方任一不符整笔失败，绝不只结束调出。名单补缺仅限原号。恢复与他司送审按 15.4 的优先顺序 |
| 共用修改、合拆 | 共用修改互斥，另拦在办调入、名单及送审起未完入职。合拆核两人所有在办入、转、调、离、资料及名单。已退回不占的异动可让路，受阻及未知继续拦 |
| 异动与离职 | 同公司同类互斥，调店调岗、晋升、类型变更互斥。调薪与换组、单位币种变化及跨公司互斥。离职及改动、更正与同公司在办异动双向拦。截止前应生效的先确认，较晚的先合法取消，被锁先独立处理 |
| 兼岗和类型 | 变更类型至下一次已生效变更或雇佣止日，禁止同日重复或覆盖预约。逐一相交主岗及所有兼岗，包括已结束、后来开始及单日重叠。反向补加也按分期类型核免占。改变清单、期间或免占资格的增减兼岗与变更类型双向拦。追溯只调整交集。转全职不重置正式或试用，期满仍走转正 |
| 支援 | 在途或重叠支援与切断派出岗、调店岗、晋升、换组、类型、跨公司双向拦，单改金额不切原段。同公司主岗调动不动兼岗，跨公司结束原兼岗，支援先结束。自然止日比最终工作日早不延长 |

异动由 HR 从具体工作发起，指定有效雇佣与目标段、申请类别、生效日或最后一天、原因以及该类别的必填项。转正只对试用期人员开放，审批和确认后才切 STATUS，期满不自动变更。调店调岗按公司、部门、门店、岗位、工资组与编制切 PRIMARY，晋升同时切相应职级或岗位，旧岗截至前一日。转岗不自动增授权限。兼岗明确 PART_TIME，支援明确 SECONDMENT，不以有无止日猜类别。支援必填接收岗位和起止日，与原段同份额、FTE、工资组、发薪方和币种，到期自然回原岗。结束兼岗先查派出支援已结束，未开始按原单撤回或取消。批准后到期才由有权者确认，迟办仍按批准日。调薪新增 pay 版，工资单位或币种改动同单换金额，否则换组沿用金额，单改金额另办。提交与实际批准者分别具备调薪写、读及批准资格，执行和续办重验绑定与范围，永久失权核实后独立终止重审。跨公司生效同事务关闭原工作、岗位及授权，创建目标雇佣、首段、工号和依据，不复制旧授权。新增兼岗可无止日，提前结束兼岗或支援只收当前有效记录，最后一天不早于提交日、不超过工作止日，须严格早于原自然止日，相同不发单。已过所选日仍在原有效期可按原选择确认。已过自然止日未批退回，已批未成核清独立终止，不重复释放。

待生效异动可一人提取消、另一人核准，最终重查双方资格，未完成的首人请求不阻挡合法确认。核准锁期按公司、账套、业务、首尾和启用时刻查改写的整个期间。启用前先核未明结果，冲突的已批入职、离职及关联批准先拦启用。异动先成功保留结果，先查锁且确认阻断则转执行受阻、未完成取消失效。待核不终止，恢复按原日重核，确实不能执行须覆盖全部范围的独立异动处置人验双人锁定依据后整单关闭。保留原工作、待遇和自然止日，另日重新申请。转正、调动、支援、兼岗、提前结束和调薪同查。

<a id="per-leave"></a>

## 15.7 离职、恢复与资料清除

```mermaid
stateDiagram-v2
    [*] --> 待离职: 独立批准
    待离职 --> 待离职: 改期
    待离职 --> 继续在职: 取消生效
    待离职 --> 过期待确认: 次日
    过期待确认 --> 已离职: 确认成功
    过期待确认 --> 待离职: 在途延后恢复
    过期待确认 --> 继续在职: 在途取消生效
    已离职 --> 已离职: 仅补历史
    已离职 --> 新安排: 恢复
    新安排 --> 待离职: 新修订
    已离职 --> 撤销生效
    撤销生效 --> 继续在职
    继续在职 --> [*]
    已离职 --> [*]
```

1. 必填工作、最后工作日、原因和说明。可补办未锁日期，不早于最近生效变动，含支援开始，不含自然结束、回店或兼岗结束。先保最后管理员连续。审批通过即立唯一 exit_current，兼岗和支援按自然止日与最后工作日较早者展示，回溯查已结束段。待确认期间雇佣原期间仍用作编制保留依据，所有名册、在职判定、本人权限、ORG 引用及清除读取均叠加有效截止，不直接用开放段。
2. 最后工作日仍在册。次日当地零点以授权时间条件立即阻断，按 access_link 只撤该工作授权及预约，仍有其他工作增加权限交接，缺可靠来源先关闭受影响访问待查。旧登录分两种情况结束：撤掉过授权的成员一律结束；本人已没有在职工作的，有没有系统授权都结束。是否在职按保留档案和全部并入档案的工作重算，要结束的账号取这些档案现在绑定的本企业账号，在原单锁之前先锁账号代次，同一次停权每个账号只升一代。本人仍有效的待入职单访问记录随账号升到同一代，重新登录后接着填。逾期批准立即补做，记录真实撤权时刻。定时任务重复或迟跑不改变判断。到期移出与确认离职分开，确认前不重分，过截止且无在途冲突才由有权非本人确认，查当前提交人原绑定和现权。写最终期间、结束兼岗和支援，释放实际占用追溯至次日，已提前结束不再释放。
3. 截止当天及以前可新提改期或取消，改后日期不早于提交日，均另审。原单已受阻也可在核实确未生效、无在途后由其他合格 HR 提，改期不换当前提交人。提交后互斥另一改动、替代、恢复和确认。取消实际生效同时封原单。若拖过原截止，先照原截止停权，再按实际办理日判恢复。仅补历史而新日已过仍待确认。已确认后只能从最新结果延后或撤销，同公司已重入或在办重入、编制不足、冲突或锁期拒绝。
4. 恢复在提交、审批、执行及续办复核全部公司、范围、现卡、真实办理日和补回各日编制。审批前变化在原单追加核查，内容变化退回。原批准首次跨日未覆盖恢复核查、依据不再有效或应复验的审批人、提交人永久失权，核清后只终止本次改动，退差额，保原截止。临时失权等原绑定。已确认后只补主岗历史，不自动恢复兼岗、支援或权限。未确认前取消按原自然止日，已停权也不自动重开。
5. 已确认后延至恢复当天或以后，提交人兼具更正与离职办理权，独立审批人兼具对应两类审批权。更正 APPLIED 与另立唯一待确认修订同事务，新 case 关联原确认，复制此次延后提交人、绑定、审批依据、规则、受理号来源并生成独立受理号、冻结快照及执行指令，无二次审批；补回主岗并保留编制至确认。不改已办修订。已过新日只补历史，撤销只恢复。新安排再改期仍认延后提交人，已完成的恢复审批人单独失权不影响新确认。
6. 原离职不走通用终止。仅当前提交人永久失权且仍须执行时，独立者核实未办、无未知和其他申请，另一位未参与核实的获权 HR 以同人、同内容、同截止申请替代，原新经办及本人回避。替代与原单双方互斥，退回、撤回保原单。最终批准重查失权依据并同时封原执行、登记新修订为唯一有效安排。原截止、交接、清除、已停权和预留沿用。改期、替代、撤销、恢复和确认共用雇佣与原单锁，重放只读旧结果。

**截止与来源。** PLAT 在 ASSIGNMENT、DIRECT_GRANT、DELEGATION 创建、换版和预约时，同事务在原授权账套写 grant_basis。逐一列明工作、独立管理等核准来源，同一授权多份工作各写一条 access_link，按 0009 校验原表、命令、雇佣及凭据。独立来源须正面证明，不造工作。撤换只结束旧链接，重授用新原授权行，不复活旧键。对比原表全量清点存量，缺关联、委托上游失效、账套或来源不明先拒受影响访问并转交该账套核实；不得把查无链接当作仍可用。

登录、选账、刷新、请求、文件、旧令牌、任务执行按当前来源的授权时段和工作实际截止逐项验，委托另验委托双方，截止后不等定时任务。跨账套按原授权账套受控命令分解，在同库同序事务按来源收回，禁止账套操作人借此看他账。仅有其他有效完整来源才保留对应授权，独立管理按覆盖规则，待入职按 15.4 重核。对受影响账号升代，保留其他工作的独立资格，重新登录。末位管理人未交接先禁止造成缺位的业务。

exit_current 增 cutoff_epoch I 默认 1、cut_key L?，变更时 evidence 追加每版截止与前件。停权 delivery 的唯一指令由工作、当前安排、截止代构成，撤销或改期生效、替代获批同事务使旧意图失效（delivery 增已取消终态，未明先核），仅对需执行的新截止另立。替代继承已执行回执和 cut_at，不再升代。已停后延日期不自动恢复原权，新截止只查仍需撤的来源。确认先补查到期结果，不二次停权。调出用调动批准修订作截止依据。

### 补核与补偿边界

终止资格校验须同时覆盖实际动作和原批准范围。凡批准含恢复核查，即使跨日后只补历史，原恢复提交人和审批人在每次续办前都要重验原身份和授权，无权者不可借处置页看卡。办理前首次跨日需恢复而原批准没覆盖的按受阻处理。更正只补历史至更正止日的，保留“已离职”、更新清除基准，不立新确认。恢复至今天或未来、撤销时，主岗和名额须覆盖恢复后所需整期，截止后未确认保留额也不得另配，未确定结尾按开放期间检查。只撤已生效截止所致的业务限制，不复原系统授权。新截止当日仍可改期，过日不收新改动。

批准 evidence 必存 includesRecovery、原截止、拟截止、核查日、资料版和现卡沿用结论、受影响工作清单、提交和实际审批双方及代理绑定、权限依据。实际日重新判断是否恢复，并复核批准所需及最新范围。24 日截止，27 日批准延至 28 日，29 日办理仍验双方，审批人 28 日暂失权等原绑定，永久失权核清后只终止改动，不借只补历史跳过。资格有效则只补历史，不开现值。已办成新安排后仅按新安排规则确认。

### 交接和清除的时间边界

按工作或报到分别登记排班、假期、余额、费用、争议、工资、支援、权限及自加项。无自动结果明示待核，负责人仅更新本人项目。以同一报到或工作、事项和实际覆盖期间防重，来源修订和版本只供追溯，后续入职携带原报到关联，核对已结部分不重复交接。已确认不覆盖，误点追加更正，最新有效结论决定暂缓。合同、工资记录另按所属模块法定期限保存，不回填人事证件。

**交接只认一份结论。** followup 管事项和结清范围，delivery 管投递尝试，handoff 管已建雇佣的下游业务确认。无雇佣直接以报到 followup 承接，不能绕 0009 写空工作 handoff。已有工作从建档依据反查 episode_key，非报到事项用稳定工作键。按当时及当前人员归属、公司、来源行、事项、日期和原报到锁内匹配，不以换单、换工作、月界或换请求号重领。item_key 为稳定事项明细，不含新修订。期间事项按当地日拆成 [日,次日)，无期间的只一项。企业内按 episode_key、kind、item_key、日期（空等值）唯一当前项，旧件用独立替代标记 superseded_at Z? 结束现行性，不改已确认内容。更正只允许同一明细的新版本，原先已结金额不能整笔再交。

### 逐日事项、交接行和回执

**稳定明细。** 同一次报到用原 episode_key，转工作时写 employment 新增 episode_key K?，报到转入必填且企业唯一。其他工作事项用带独立前缀的工作键。origin_line_key 指首次真实业务来源行，item_key 按企业、报到或工作、事项类别和该来源唯一确定，重开或更正只追加映射，不由调用者另取。核公司、本人和原账套，按当地日或无期间项逐条锁当前明细。首版 1，后继必须指向相同明细的现行 followup 且 edition 恰加一。以期望前件、版和更正凭据为命令依据，条件结束旧项现行性并写唯一新项、变更、暂缓和事件，提交时每个已建立的明细恰一现行行。并发同前件只有一条成功，同一更正的来源凭据号在同一明细只准采用一次，另键重提也只回查。同日另一次更正必须有新依据和最新前件。

**分清三种去向。**

- 人工跟进或仅补说明只记事项、责任人和 evidence。已办更正另立版本，原件与结论保留。无需下游确认的不造投递、单发或补差。人工登记不能代替仍在途的下游结果。人工补充说明只追加证据，未改结论不另升版。无雇佣但需下游确认的报到只写 followup 和同键 delivery，按原修订在 evidence 记承接、回执及已结范围，不建空雇佣 handoff。
- 建工作时按 evidence 接回原事项和已结范围。24 日已结、25 日未结，只跟进 25 日。旧指令未明或已受理继续查原键，不转为新投递。无旧投递且确需工作交接的未结部分，以工作真实修订建后继，原事项依 followup.prior_id 追溯（跨账用企业复合键，核同次报到、公司、对象与双方权限），首次工作交接没有同账前件则 handoff.prior_id 为空。不复制历史付款。跨账套交接保留原账套执行归属，跨账映射逐方验权，不能跨账填前件。
- 已建工作且确需下游确认的版本，按同一事务分配持久行号、写 followup、handoff、delivery 和 evidence。handoff 取该工作事项的真实账套和来源 revision_id，允许同一修订多次独立更正。按原始稳定类别映射到下游类型，工资结清用 SETTLEMENT。确指已确认单发的补差才用 ADJUST，须附同账、同工作及覆盖日可核的已确认 PAID 原件 paid_basis_id，找不到先待核。普通跟进或结清更正不能冒用 PAID。实际工资与补差金额由薪酬核定，PER 只交经核的未结差异引用。

**两把唯一键都保留。** 新版交接的持久来源行就是该版 followup，按企业唯一 id 生成。以下编号用正十进制无前导零，前缀为保留命名空间，切换前查存量冲突，冲突停切换。三表在提交时延迟核实键、归属、差异依据引用及回执对应关系。PER_DAY 必须有真实 employment_id，followup.handoff_id 和 handoff.followup_id 互指，delivery 按同一 followup_id 取唯一交接。人工项两表均无行，报到投递仅有 delivery。禁止在既有指令换载荷或改挂新事项。

| 现有约束或关系 | 新版落值及读回 |
| --- | --- |
| ux_per_handoff_number | 交接指令 instruction_key 为 PF7 加点号及 followup.id，同一企业唯一。delivery 沿用同键，报到投递也按其独立行号生成。重试不换号 |
| ux_per_handoff_item | 企业、账套、修订、kind 保持真实。source_item 为 FR7 加点号及 followup.id，period_key 为 D 加当地 YYYYMMDD，无期间取 NONE。即使修订和类别相同，每次更正也有独立来源，能从行号反查原来源、事项、日与版 |
| followup.prior_id 与 handoff.prior_id | 前者逐版连续，后者沿前者向前找最近同账同工作同明细同日且已确认的 PER_DAY 交接，中间纯人工版本跳过。只允许一条直接交接后继。查无此行留空，原报到或旧月件另在 evidence 留关联。同日连续两次更正指向前次已确认交接，paid_basis_id 另保留原单发依据，不把第二次更正改挂首笔 |
| 存量和新入口 | LEGACY 沿用 exit_items.go 的月键、exit_checks.go 同批同来源单发核验及 personnel_exit_persist.go 原写法。格式由服务依据已核来源和切换水位决定，不由请求指定。新行用专门逐日校验和持久化，按上述同明细链校验，不把新前件当本批行序或用 source_item 字面相等找单发。0009 的同账外键、终态保护继续适用 |

旧月件按人员、公司、原修订、事项来源和月份锁内批量核实已结、在途、未交的日期及差额，逐日 evidence 记旧交接号、原回执、覆盖区间和核实人。同一旧件可覆盖多日，不能反向虚构多个单发。无逐日依据不拆猜，暂停重投并人工核实。所有新旧入口查同一覆盖集合，不得把旧件改成日键。

**投递与更正顺序。** 例如同一修订下 24、25 日同类结清分别用来源 FR7.101、FR7.102。25 日先后两次已核更正需要下游确认时，只有前一笔实际结果核清后才建立 FR7.103、FR7.104。两个前件依次为 102、103 对应的 handoff 实际主键，不能直接拿 followup 号填前件。

```mermaid
stateDiagram-v2
    [*] --> 待交接
    待交接 --> 核验中: 原键投递
    核验中 --> 核验中: 未知只查
    核验中 --> 待交接: 确认未收
    核验中 --> 人工查证: 无法自查
    人工查证 --> 核验中: 取回凭据
    核验中 --> 已确认: 核实逐项回执
    已确认 --> [*]
```

图示一条下游交接，对应 PENDING、CHECKING、MANUAL、CONFIRMED。确认仅证明该指令结果，结清仍按回执实际覆盖决定。对于确认已收但未结清的事项，后续独立的结清证明按原指令、来源、业务凭据号唯一追加 evidence 并核实最新有效明细，更新当前结清范围与暂缓，不改 handoff 的交接确认。持久投递行以目标、原指令、摘要、租约代及状态认领。发送前重验办理范围与接收资格，失权暂停并交有权者查原键。仅承接或超时不算结清。未知、受理待回或前件待查时，后到更正先按当前 followup、待核类别与原更正凭据号追加 evidence，记所属事项、拟更正覆盖、经办、承接人、原因和时刻，不立第二份在途指令，不覆盖旧结果。无 reply_to 后继的待核记录进入工作台，对相应用途按未决先封闭停删。按原键查明前件并复核最新权限、日覆盖及已结差额后再接受更正，获权者按提交顺序逐件核实，凭 reply_to 追加唯一办理结论和后继关联，依赖冲突保留待核并提醒，不能静默丢弃。全部待核解决后才逐份重算清除。证实未收且原尝试已关闭才可同键重试。已收未结不得再交，确认明确拒收且不可重试时按该指令的真实最终回执标明拒收并保持未结，核实纠正后另版接续，不虚构已结。下游不能按键查证或去重时转人工核对，禁止盲重发。

验证回执的受信来源、目标、指令号、明细版、摘要、期间与逐项回执键，批量回执须区分子项。非当前租约的回包只触发回查，乱序无对应、同键异义或同一回执套另一行时隔离待核。旧版同结果重到只回读，不能推进现行版。首次有效最终结果锁内同写 delivery 回执、适用的 handoff.CONFIRMED 及 receipt_ref、followup 相应承接或办结结论、evidence 和暂缓重算。失败整笔回滚后查下游原指令，提交结果未知先查本地，不新发。已确认行不可改、旧回执不删除，当前未结可确认离职但继续跟进。

| 范围 | 到期和实际处理 |
| --- | --- |
| 未入职、含资料的丢弃稿 | 单据正式结束次日起算 30 天，第 31 天零点清。退回、待核、暂时没办成不计。12 月 1 日取消，1 月 1 日清 |
| 已离职 | 最后工作日次日起加 6 个自然月，目标无对应日保留到月底、次日零点清。2026-12-23 最后工作，2027-06-24 清。实际确认时间不延长。迟办立即补算，延后生效重算，撤销停止本工作计时 |
| 交接、工资或争议未完 | 到期仅允许原用途、原获权人从事项入口处理。多项逐一核，最后一项结清立即再判。资料或事实待核先封闭。不能借暂留件重入、合拆、复制或延长他司期限 |
| 多公司、多人及恢复 | 工作与申请分别记使用权。最后工作结束后共用现值转历史，每份到期先撤本范围，其他合法副本不受影响。混件先拆分保全他人，不能拆就封存告警，由经办部门 HR 负责人当日接办、每日提醒，不增权。恢复不能重开已封闭旧件，缺证件重补两面、独立审批，卡另核 |

读取与复制先查实时期限，不依赖清理队列。到期锁内重算本人、每份用途、未结、争议、更正、复职和副本，先封读取再异步清除。逐处检查草稿、审批快照、名单、搜索缓存和暂存中的证件号码、整卡、相关照片、识别内容及含这些值的说明或附件。引用仍有合法用途时仅撤本份权，最后用途结束才擦除对应密文和对象。删除前复核版本与封闭状态，删除失败保持拒读、告警和重试，结果未明核对象，成功封写清除回执。保留姓名、工号、任职历史和不可还原标记。列表与同一次会话取同一业务时刻判断期限，NAME、OFFER 已核定期满仍可在列表读取姓名和岗位，期限未明或已封闭的不显示，其他资料项到期即不可读。恢复备份先隔离，补最新封闭清单、撤权及清除事件，复清并确认旧链接、查询和下载不可用，才开放。

**逐用途清除。** 手机、工资及无关说明独立分项，不因同属 secret 套用证卡期限。每份 retention 可挂多行 hold，对应未结事项及其更正，结清或换版同步结束旧关联、接续新项。换件或改绑保留旧件原期限及归属，不能随新件延寿。混件用 archive_map 按原件、人、字段与新版本关联独立副本，核清有效保留、权限与摘要才切换并封旧件。无法拆分整件封闭，继续跟踪。

清理、争议、更正、恢复、授权、复制、新用途登记与外删共用对象锁和版本。到期撤用途，未决拒读并停删，仍有合法用途不删底件。只在全部可清时将 secret 从 OPEN 条件转 SEALED，升 erase_epoch，封所有复制与新引用。实际删除者重取企业及对象锁，复核全部用途及最新阻碍，若新增未结先暂停且不重开旧读。按对象不可复用版本键及代次提交唯一删除意图，外删临界段保持互斥（同一会话对象锁覆盖最终复查、外删及回执，所有竞争写者按同序先取该锁，再取事务锁）。发送后状态 DELETING 持久化，断连或迟到先查该版本，不许绑定旧键或据失联认已删；确定未发或已拒且旧请求已封才可回 SEALED 重判。确认擦除才清密文和键、置 PURGED。后到争议只记事项，不复活已删除件。封闭、删除、暂缓、撤权和更正另存快照外独立受控连续事件副本，按企业水位核回执，复制缺口禁止外删或恢复开放。恢复后先补齐至最新已核水位再复清，无法证明最新则继续隔离。

**当前实现备注（不改变上述规则）。** 生产装配须注入库外连续事件副本与回执提供方；未注入、水位缺口或回执缺失一律按待处理停下，不删除也不报成功；单次超过 16 份撤用清单按 16 份分批复制，逐批核对连续回执和副本水位，不设永久上限。外置查证和删除要求部署同时提供共享会话对象锁和删除器。恢复复清清单由部署公钥 `PLAT_PER_SIGN_KEY` 验签，最新水位及原封闭/清除回执由库外提供方核对，隔离库另需部署声明且无其他活动或未结束写入事务，无法判定即拒绝。既有数据可定位的说明、报告为：`REASON` 仅 `profile:<工作>:ID/reason` 及经 `hcm_per_review.reason_ref` 指向同编号同版证卡类照片的核验说明；`REPORT` 仅 `import/<上传>/report` 且命令、账套、上传人及原截止与 `hcm_per_upload` 一致的受控问题报告，沿用该上传最长 24 小时的绝对截止。`NOTE`（无内容分类标志）、非证件更正的 `REASON`、无法对应受控上传的 `REPORT`、平台 `hcm_per_artifact` 文件及普通附件不能从现有数据证明证卡归属，其中可进入定时扫描的到期用途由生产守卫拒绝并告警待处理，平台文件不在 secret 扫描范围内，需后续受控分类或明确交接，不自行推断放行。

<a id="per-read"></a>

## 15.8 名册、列表、工作台和交付

**查询。** 默认今天在职，先按时点、公司、门店、部门、岗位、姓名或工号、员工状态和完整授权取可见关系，再按人去重和计数。全部页签优先在职、再已确认离职、再有效待入职，已离职同时重入加标签。两家公司时取可见仍在职中最早入职的一家，同日按公司编号；切换重新验权，不能从标签、排序、过滤器或原单泄露另一家。已过截止未确认仅列相应离职进度。待入职只列已送审批且仍有效的，注明受阻或结果核对中。中文名称缺失显示“名称未设置”。详情按查询日截止，分工作查当前、变动、交接与历史原单，保留返回筛选。支援按实际日展示。人按根去重，雇佣和段按各自号，FTE 在切片内按雇佣及份额去重，同份额数量或工资组矛盾阻止采用，不能按店相加。

**所有入口共用。** 姓名或工号完整匹配，工号含获权旧号，命中多人列全。即使有查看权也禁止按证件号、银行卡号或工资金额排序、检索、筛选。无功能权限 403，已进功能但对象不在授权集合与不存在统一 404，状态、结构、文案一致，无其他对象提示。本人换单号、历史、旧接口、计数、导出和文件同查。SavePersonnelNote 只由当前在职工作的实名获权者在当前视图操作，按工作与前版追加 note。单独掩码写入，明确确认才清空，空白、星号占位和夹带卡证、工资等受限正文拒绝，无法判定不接收。历史只读查询日有效的最后版本，旧 person.note 仅有可证归属和时间才映射，禁旧入口覆盖全人。

**工作入口。** 菜单与可做动作由服务端按身份、状态和依赖下发。入职、异动、离职各自门店列表通过 docket 联当前修订，不把组织待办混入。工作台分我的待办、我发起的、我已办理，同时能办理组织变更的人另有组织待办一页，以候选或核对任务、参与关系和实际事件反查。含代谁办理、原单和变动、当前等谁、可见差异与意见、缺项、卡住原因、下一步和到期先后。卡住页按缺人、结果核对、执行失败、工号、实到日、锁期与替代分别开放 15.3～15.7 的操作。不能因可见按钮跳过服务端重验。按页批量加载组织、岗位和绑定，快照令牌绑定查询、权限代次、授权范围、事实水位与稳定排序，版本失效重新取第一页。默认 20，最多 100，1 起页，id 破同值。切账切人或失效清缓存，拒绝旧响应。

**文件。** 普通请求 64 KiB，文件独立受控接收，核签名及真实结构。材料仅 PDF、PNG、JPEG，单件 20 MiB，显示类别和序号，替换另版，旧查验失效。暂存先写密文，提交前不可读，入库失败按未归属清理。XLSX 单表、无宏、20 MiB、解压 100 MiB、10000 行、100 列，拒公式、加密、外链、嵌套附件和错误格式。按授权模板版本验表头、必填、文本编号及范围。原批、错误报告、未归属内容首次上传起至多 24 小时，重试不续期。受理前分离每人合法副本，归单后独立计期。输出用文本单元格防公式，保留前导零，问题只写位置、原因和改法。

**首块到归单。** 首块接收前在服务端登记 upload，首次时刻由服务器给定，分块待存行在收块前按申报尺寸和摘要占键，密文提交前复验，导入原批、错误报告、未归属件绝对截止为首次加 24 小时。原意图、换摘要改错、预检、同批重传和续传继承根截止，不能用新文件名换根。锁操作者、账套、业务目标、模板、尝试及摘要，逐块登记 part 后写专用密文，重传同序同摘要返回进度，异义拒绝。归单后业务副本用独立密钥及新对象键，不能继续引用临时分块。到期扫描含未合成、孤块和外置迟到写，按前缀及版本对账封闭清除。全件验签后才建 asset、批次及预检，替换 receive 中建批另加 24 小时的逻辑。受理前在隔离区备好逐人副本，提交点复查未过期，同事务赋正式用途并撤对应临时使用，失败孤件仍守原截止。到期只准未受理行另开根重传，已受理只查。批次终态不改，单独按 0010 合法转换关闭 artifact 及用途。

**跨批与跨账套。** 新人空模板仅预发企业 reg_key、暂定登记键、领取人、范围和模板，未填公司为空。核实本人、公司及领取权限后绑定并记核实引用。受理时唯一登记锁定内容和原单，登记关联其他原号须核实，错行不得冒用。名单不造登记，按公司原号、已核本人和全部受影响工作合组。import_line 从每次原文件 item 回指所属 batch/group，与业务账套及该账套子命令、镜像修订成对校验。同人多账套用共同 attempt_key 和一个真实受理账套组，0010 group 只挂本账套真实修订，其他账套逐行指向各自镜像；接收账套不含业务行时，另按实际业务账套组批，原上传留临时索引，禁止向无业务的组填虚构修订。每组各账套只有一份该次核对修订，核对结论关联全部行。新员工确认发单关联本次 DRAFT，名单受理挂待核修订。退组保留原组，新批新尝试逐行指前件，先核是否已采用。同组一行失权整组不写，组间独立，断点逐组按已收凭据及命令查。

| 来源及动作 | 受理单元与结果 |
| --- | --- |
| 新员工入职 | 下载时预分配逐行登记号，模板按 PRD 6.6 的姓名、账号、安排及工资列，禁卡证手机号。预检固定摘要、范围、模板、版本和组。编制不足只提醒。默认全部合格才收，可明确勾选独立合格组。按企业登记号及内容跨批去重，错行改正仍用原号，已受理改内容查原单。不同号同名同安排或账号可疑先核本人，不能用姓名合并。确认按人事务分配或核账号、发单至待填写，不占号或编制。返聘走重入。预检失败不能开户 |
| 启用与补录 | 专用模板含旧工号、共用资料、银行卡、工资、真实入职、试用和岗位编制。按公司原号定位、同人全公司成组核一致性，提交者和独立核对者各管全部范围，均回避本人全组和同名候选。核准后整组落事实与实占，不走入职审批、查验、拍照或发新号。真实入职另存，段从核准启用日起，不补造以前经历。只补缺项，已有卡不覆盖，生效时重查范围。冲突退组，不影响他人。启用后收权 |
| 批次恢复 | 沿用 0010 批次 RECEIVED → CHECKING → WAITING → PROCESSING → COMPLETED，逐组 PENDING → ELIGIBLE → SELECTED → ACCEPTED，采用后 APPLIED。失败按原允许状态记录 FAILED 或 EXPIRED，租约超时先查原单命令，已受理只回读，超时未收用原登记号重传。确认收件和正式生效分开，不因批次完结伪造全部入职 |
| 名册导出 | 预览列获权公司、工号，列限姓名、工号、公司、部门、门店、岗位、用工类型、状态、入职日期、工资组、完整手机号。混合权限先缩范围或减列，严禁卡证、工资金额和照片。发起、生成、下载三次独立核，限本人和原授权交集，缩权整份拒取，增权不补列。冻结全量筛选，文件名不含个人信息，24 小时到期 |
| 核算及交接 | 保留原分段切片、工资预检与主核算防重。按月截取交集，关联原单、来源行、版本、部门岗位、核准份额、币种单位、工资组、待遇和交接回执。缺失、重叠或汇总账套越权不签发。正式账本、更正补差与录用转占由后续模块独立验收 |

### 工资预检与依据版本

- 保留 PersonnelPayrollPreview 入口。现有 personnel_roster_facts、personnel_slices_data 及 checks、payroll_basis_proof 同步改读。basis 增 proof_schema S 默认 LEGACY，原 EntryProof、TermProof 仅走原格式严验。新版 facts 用固定结构，逐行带类型和版、企业账套、工作和段号、修订及来源行、政策号与版、业务期间、核准对象和版、授权凭据引用，规范化重算 digest。沿用 0008 的 ORG、POSITION、QUOTA、PAY_GROUP、RESPONSIBILITY、COST 类别，逐类核主外键及有效覆盖。DIRECT 另核亲验和已落实日期及入职回执，OPENING 核启用日、名册组和独立核准，不能捏造打卡；MOVE 核原段、调动或支援批准及新切片，免占是 QUOTA 的 EXEMPT 分支，验劳务、范围与原因而非空凭据。无标识按旧版，有标识但未知则拒绝，不降级解析。
- 月份按当地自然日交集。加载有效截止、实际段及父段、工作主号、组织、岗位、核算责任、权限、STATUS、RELATION、PAY_BASIS 和 pay 的全部变化日取并集。PAY_BASIS.value_key 指 pay 版，每片要求各必需轴完整唯一、发薪方、工资组、单位和币种与核准组合一致。旧段缺新轴须先据原始资料独立核准映射，无据禁止签发。单改金额只切待遇及工资片，支援按父段同份额取同版并标不重复计薪。零份额保留，缺值、重叠、空档和错组阻断。兼岗按核准份额和组另核，不重复分发同工作金额。
- slice.basis_ids 仅列该段覆盖整片的真实 basis 行号，另写 slice_proof 固定 pay、主号、原单、各轴行号及版本、父段、责任、资格范围、核准引用及摘要。调薪、换岗等新版本只影响相应日期，不重算历史签发件。PAYROLL 预检、签发及下载单独核主核算账套、获权范围和所有必需字段，签发再验片版和原防重键，普通名册请求不能改类型取工资。实际月报与补差另验。

**错误与补偿。** 对象上传先暂存，数据库登记失败保持不可见并按上传批清理。身份开户或发单回滚不送激活凭据，开户提交未知按登记号回查。交接或通知失败重试原指令，不重复落雇佣。清除任务已封闭后即使对象存储暂时失败也不再读原文。普通拒绝只记安全失败事件，需保留的报到、冻结和阻碍按独立事实提交，已写命令未知不以错误响应代替最终结果。

**接口边界。** 新增 service/per_*_service.go 负责动作校验与错误转换，data/per_*_repo.go 和 data/per_tx.go 复用调用方事务，既有 directory/perstore 写入改用同一事务边界。新动作按本人领单、上传、补交、核验、在职组复核、调动与工资、离职修订、处置、资料权限和查看分别授权。逻辑入参为目标、修订、expectedVersion、requestKey、updateMask 及业务变更，创建无前版，读取只传过滤及分页。ProtoJSON lowerCamelCase，64 位编号十进制字符串，区分零、未传和清空。返回可见结果、原命令与最新进度、版本或安全的 reason、字段位置和跟踪号。400 输入，401 会话，403 禁止，404 不可定位，409 版本、依赖变化、冲突或重放异义，429 限流带重试时间，服务故障 5xx。未知结果提供回查，不引导另发。每人每账套滚动分钟文件任务 10、预览 60，同范围同类重任务只运行一份。SSE 只通知失效和状态，回读重验。

<a id="per-upgrade"></a>

## 15.9 迁移、兼容与回退设计

- **基线。** [需求 v0.15](../../prd/modules/PER-员工与任职-prd.md) 的 GitHub 交付提交为 `71da83a9dd9b737c10fc5f901d1f72cbeac62ed1`。先只读盘点目标环境版本、外键、索引、触发器和旧目录，分企业对照永久号、历史工号、雇佣主段覆盖、账号绑定、角色拒绝、企业配置、旧占用单位、在途命令、交接和文件版本。真实库内容未知。旧工号冲突、最高号不明、关系类型或岗位无法映射、缺核准来源、隐藏重复、旧文件无法归属均列差异隔离，禁止猜值或自动发新号。
- **增量。** 拟经 Ent 扩列建表，沿用 data/migrations/per.go 的串行安装事务，在 0010 后安装人事增量。旧迁移启动时会重新定义函数，须最后按同名覆盖并验证首次、重复安装及重启。按下述阶段先停写再扩列，补索引、外键和延迟校验，同事务替换同名约束，不允许无保护窗口。旧数据若不满足新增唯一或排他条件先停切换。0007 原 tr_per_policy_version 仅监听标识列，须扩大为全行状态和内容校验，冻结 spec 与摘要，激活时同事务发布对应 flow_rule、capacity 或 period_lock。原政策不篡改为已核，版本核准后按期切换。不得并建旧稿 proof、config、confirm、name_check 四套替代对象。原确认由 arrival、decision 分担，核对由 review 承担，配置复用 policy。
- **必须复核的兼容点。** 0003 保持 case/current_no 与 revision 的延迟互引、提交快照、执行一修订一指令和终态证据。组织 OPEN 任务不能借人事模式放空。0007 保留历史号、根及计数器单调性，版本触发器只允许受控核准、收口或作废，旧读取不能选待核政策。0008 保持主岗完整、支援父子、实际占用和期间排他，替代清单仅允许本次核准的行。0009 仅接受原审批撤回、退回或有证据的终止释放。0010 保留批次及文件不可逆约束，清的是外置内容和受控引用，不能改原签发事实。
- **切换。** 先演练可恢复快照和密钥校验。冻结旧写和后台租约，核清未知，旧已批单沿用冻结规则，不能强转新任务。专用兼容处理只允许按原授权完结、正常撤回或合法关闭，缺条件暂停，预约占用和余量照计。旧稿只读或有权丢弃，旧模板不收新确认。逐件登记旧原文用途与期限，在隔离区加密、回读核摘要、建立 archive_map 查取映射并清旧件，无法处置的封闭拒读。旧明文若在不可改快照中，须先按审计链受控迁出、保留原摘要和迁出证明、验证新旧读隔离，无法同时满足留痕与按期清除不得切换。禁止新增无依据历史。
- **验收与回退。** 分企业对比行数、不可重复键、按日人员和份额、待办、真实余量、命令与回执、可见结果及负例。入口和后台只许一个写者。新写前失败可回滚增量事务或恢复已核基线，仍执行最新撤权和清除。出现新待核政策、账号、任务或事实后，旧程序不能理解新保护，先关受影响写与下载，保留新表密钥、日志和交接，按指令对账向前修复，禁止直接降级、重放或复活已清资料。恢复目标 RPO 24 小时、RTO 4 小时，未补齐缺口继续隔离。
- **受控维护命令。** 冻结窗口的分企业只读试算、按已签逐件清单迁出旧附件、按企业用途和旧版本盘点重封以及独立核对后退役旧钥，均由本机维护命令执行，默认只读、显式执行开关才写。步骤、输入文件、口令和签名私钥边界见[员工资料受控维护操作说明](PER-维护操作说明.md)。
- **待工程验证。** 设计没有试装迁移、运行接口或读取真实人员数据。需以合成数据验证 PostgreSQL 延迟触发器、锁序、并发、授权回收、文件删除、故障重启、身份激活与实际下载。基准 1 万人、100 店、5 万段、50 并发、稳定后连续 5 分钟，列表与详情 P95 ≤2 秒，合法 10000 行预检 ≤60 秒，失败与超时不算达标。
- **评审边界。** 没有新增 HR 业务取舍。日志例外范围和验证见下文。本次确认限下述人事日志方案，验证前不接真实数据。平台角色目录沿用现状，旧技术蓝图的四固定角色描述与已确认总稿有差异，不在本模块变更平台配置。识别效果、日期依据和下游回执均待验证。

### 分步提交与重启保护

1. localdb/local.go 的 Prepare 先 Schema.Create 再 migrations.Apply，后者的事务不包含前者。执行前由部署入口与数据库角色双重隔离旧版安装、写入及消费，终止旧连接，安装权限独立，旧二进制不能靠重启恢复。登记受控版本清单（目标版、阶段、结构指纹、水位、校验结果），每次启动先验允许版本再进入任何建表或重装。每步按实际目录读回，不只看同名。以下是设计条件，本次不执行。
2. 扩展期仅加兼容列和独立表，保留原 ux_per_seat_revision 三列，暂不启用会自动重建该索引的目标 Ent 差异。失败保持停写，核实部分已建对象及默认值后补齐。冻结安装后补齐经办与批准参与链、同名候选及原件可用性、在途指令受阻证据、交接日覆盖与原回执映射、号主和主号、旧受理序（按时刻及可证唯一受理号，无法还原先核实）、工作授权和预约、旧用途、岗位容量、现行段与审批证据，对账后才替换保护。历史不可改 item、slice、artifact 只走映射，原字段和摘要保留。冻结字段含必须移除的原文则隔离，须另有受控转换、前后核证与保留链才准切换，不能直接更新。
3. 单次补充约束事务在受影响表锁内核全量，原 seat 唯一键换为 tenant_id、revision_id、segment_no、slice_no，核排他谓词和所有新外键，最后覆盖旧函数及触发器。失败回滚到兼容结构，保持隔离。成功后才让目标 Ent 只认四列，防止后续恢复三列。升级与重复安装均需校验函数体、监听列、谓词、延迟属性和签名，禁止旧脚本中途提交。不一致不开放。
4. policy 增 version 并回填 1。核准前先锁同类同键版本和依赖，REQUESTED、DECLINED、VOIDED 不参加择期。后继生效日严格晚于前版起日时，按核准事件只允许一次缩短开放旧版 valid_until 并记 closed_by，先收口再确认，同事务验证连续与排他，不改原 spec、摘要、原有效期凭据。起日相同未使用才可核准作废并换版；已采用的不得作废或回改。原引用按原号与冻结版查。Lookup.policy 等所有择期读取加状态过滤，兼容期 LEGACY 只供核准范围内旧读，新写只选 CONFIRMED；未核、断档、双命中均停。
5. 兼容只读先比对，旧任务有唯一承接人后再原子切换写入资格。切换失败无新写才可恢复已验证基线，保留撤权与删除水位。任何新事实、凭据或外部副作用发生后只隔离并向前修复。恢复也要过版本和日志检查。

### 人事日志 · 2026-12-24 用户已确认

**适用范围与理由。** GLOBAL 日志规范和 CODING 要求入口首行记录请求、异常原因和堆栈、三方请求响应，三方条款涉及加解密前原文。直接记录会额外保存凭据、证卡、工资或照片，无法按 PRD 5.2 控制查阅和到期清除。依 TECH_STACK.md 第 73 行，人事链路以安全字段 JSON 取代原参数和三方原文，保留时间、级别、随机追踪号、动作、允许的字段名和结果码。仅用于此链路，不改统一规范。全链路验证前仅用合成材料。

- 范围包括平台发号与激活、本人和管理端新旧入口、代理与中间件、数据库参数和驱动错误、异步任务、识别、追踪、文件、导入导出、异常报告和下游交接。请求首行 info 只写白名单元数据，三方调用前后同限。异常 error 只记分类原因、错误码及无参数安全调用位置栈。禁止自由文本、原始异常值、原文件名、网址参数及可还原载荷，默认不记摘要，确须关联另核准后限隔离的带密钥摘要。确认到岗已受理、正式办理中断时，error 记录另带 `case`，只能是原单内部编号（数字），结果分 REFUSED（复核没通过）、TIMEOUT 和 FAILED。页面给出同一个编号，凭它和追踪号找到原单。后台接着办时每张单据也只记一条带 `case` 的结果：OK 办成，REFUSED 转受阻，RETRY 仍不确定，TIMEOUT、FAILED、PANIC 留到下一轮。姓名、证件和故障原文仍不记。审计与查阅记录独立受控，不能抄入运维日志。照片及识别内容不得外送。
- 现有 server/http.go 方法与长度、personnel_approval.go 空对象、personnel_errors.go 原因码都不能证明全链路满足。用每字段不同的合成标记覆盖成功、拒绝、超时、重试、崩溃、分块、错误报告、下载与交接。检查服务、代理、追踪、驱动、任务、临时文件、采集及归档的原串和编码变体，核首行、错误级别和安全栈可追踪，未覆盖出口不开放。发现泄露立即停止相关接入、隔离副本、查清来源并复验。

<a id="per-map"></a>

## 15.10 评审索引

**第 6 节。** 6.1、6.9 菜单和工作台见 15.8；6.2 公共规则见 15.2～15.7；6.3 名册与启用见 15.8；6.4 详情、6.5 我的入职、6.12 资料权限见 15.4～15.5；6.6 入职见 15.5、15.6、15.8；6.7 异动见 15.6；6.8 离职见 15.7；6.10 处置见 15.3、15.5～15.7；6.11 导出见 15.8；6.13 与 6.16 的交接边界见 15.1。6.14～6.15 见下表。6.17 的 28 项图文差异按通过正文覆盖，旧图按钮不产生授权。

**19 问和原号。** 已通过，合问可按原号逐项核对。实到日受阻另见 15.5，不与第 14 条资料纠错混用。

| 业务 | 原号、决定与设计位置 |
| --- | --- |
| 入职和资料 7 问 | 9 原册双核见 15.6。11 无上级手选、14 待到岗纠错及 18 本店获权 HR 重填、23 原经办离职不重审见 15.5。22 其他证件人工、15 本人账号、17 只拆回原归属见 15.4 |
| 岗位和工资 4 问 | 8 转全职不重置试用、10 劳务免占与 30 重叠兼岗补足、13 换单位币种同改金额、20 调公司结束原兼岗见 15.6 |
| 离职与期限 3 问 | 19 追溯离职与 29 截止、补人及新安排、21 交接更正、25 月底与 26 混件处置见 15.7 |
| 权限 5 问 | 6 手机限 HR、16 必看字段、24 店长默认看不到离职原因、27 负责人指定、28 各自覆盖全范围见 15.4 |

**高风险用例的查证顺序。** P46、P59、P94 先核 docket 经办代、involvement 及关联审批历史，再验各自的附件用途。P61、P98 查候选全集、逐人 review 和替代证据。P91、P118 查受阻版本、decision 失效和唯一退还。P14、P72、P88 比对同日两次更正的两把唯一键、逐版前件及回执。 P29 先查本版 task_pool 和 view_log 各件核看，再查决定。P108、P111 查批准 evidence、exit_current 和 retention 实际开放窗口。P116～117 区分原回执、新安排和停权 delivery。P119～120 查公司锁下的 number_hold 与 staff_owner，再查工作和实际占用。P121～123 先查 arrival 和 arrival_check，后查两份 execution 与各自有效 instruction，再看 docket 展示。结算以 followup 及日覆盖为准，分别核 delivery 和适用的 handoff 回执。

**第二轮重点验收分支。** 以下沿用需求编号，为设计验证场景，未运行实际接口。

| 关联用例 | 先办与反向操作 | 失败或重试的预期读回 |
| --- | --- | --- |
| P17、P61、P79、P98 | 甲同名命中乙丙，乙及代乙者不得核丙。先派后命中乙别名则原组失效。丙从未交图或已清逐项核替代证据 | 有图无权只转办，证据不足不判异人。撤代理后旧页拒绝，竞争结论只留有效一份 |
| P25、P35、P91、P112、P118、P121～123 | 先双人取消则不执行，先记锁阻则未决取消失效。解锁或新日落实后，旧终止失效。原离职取消要查另审及已生效 | 未尝试也验未生效，未知只查。核实人失权换人重核，真正终止只退一次 |
| P14、P72、P88、P107、P123 | 先结 24 日再建工作只续 25 日。反向先建工作再接旧回执，先核原键。两日同修订，25 日连续更正两次，回读两键及版本链 | 前件未知不再投，后到旧回执不结新项。重复更正与并发更正只认一次，人工说明不触发下游 |
| P39、P46、P59、P94、P101 | 甲经办乙批准，甲离职乙不得接手，丙合格才接。丙先接手则不能审原单或改期。审批中先结束该轮，再判进度 | 原附件链接、旧代核验和重复指派不生效。接手曾核同名就换人重核，已确认后受阻不换执行身份 |

**逐项核对。** 用例沿用需求第 7 节，下面是可查的业务结果和主要设计落点，通用字段与约束另见 15.2，拒绝、重放和失败处理另见 15.3。映射不代表产品已经验收。

| 用例 | 对照结果 | 设计章节 |
| --- | --- | --- |
| P01 | 同号分公司追溯，历史冲突人工核对 | [15.4](#per-privacy)、[15.6](#per-moves) |
| P02 | 合拆逐项还原，保留交接与审计 | [15.4](#per-privacy)、[15.7](#per-leave)、[15.6](#per-moves) |
| P03 | 账号和正式工作分离 | [15.4](#per-privacy)、[15.6](#per-moves) |
| P04 | 必填、核验、独立审批和现场确认 | [15.4](#per-privacy)、[15.5](#per-arrival) |
| P05 | 最后名额竞争与整笔回滚 | [15.3](#per-tx)、[15.6](#per-moves) |
| P06 | 调店前后日期和人数 | [15.6](#per-moves)、[15.8](#per-read) |
| P07 | 一人两雇佣按范围投影 | [15.4](#per-privacy)、[15.8](#per-read) |
| P08 | 支援份额去重与工资组覆盖 | [15.6](#per-moves)、[15.8](#per-read)、[15.7](#per-leave) |
| P09 | 月度文件对账移交薪酬 | [15.8](#per-read) |
| P10 | 有权看完整字段，备注单验 | [15.4](#per-privacy)、[15.8](#per-read) |
| P11 | 原单返回与撤权拒绝下载 | [15.4](#per-privacy)、[15.8](#per-read) |
| P12 | 到期确认与预约互斥 | [15.3](#per-tx)、[15.6](#per-moves) |
| P13 | 一份工作截止和复聘新雇佣 | [15.6](#per-moves)、[15.7](#per-leave) |
| P14 | 逐日交接、同日更正两键防重，月末补差另验 | [15.3](#per-tx)、[15.7](#per-leave)、[15.8](#per-read) |
| P15 | 模板列校验和错误报告 | [15.8](#per-read) |
| P16 | 按人组选取与换序防重 | [15.3](#per-tx)、[15.8](#per-read) |
| P17 | 代理回避、旧版本和切账 | [15.3](#per-tx)、[15.4](#per-privacy) |
| P18 | 重试复用原命令、异义拒绝 | [15.3](#per-tx) |
| P19 | 长编号、时间、分页、容量与恢复 | [15.8](#per-read)、[15.9](#per-upgrade) |
| P20 | 跨公司原子性、工资和招聘边界 | [15.1](#per-scope)、[15.6](#per-moves)、[15.7](#per-leave) |
| P21 | 支援中调薪只切金额期间 | [15.6](#per-moves)、[15.8](#per-read) |
| P22 | 换绑、失权、独立终止与替代 | [15.3](#per-tx)、[15.7](#per-leave) |
| P23 | 零份额、缺值和日期交界 | [15.6](#per-moves)、[15.8](#per-read) |
| P24 | 无宏单表与前零 | [15.8](#per-read) |
| P25 | 未到岗一人确认和异动双人取消 | [15.5](#per-arrival)、[15.6](#per-moves) |
| P26 | 密文、查阅和日志拒漏 | [15.4](#per-privacy)、[15.9](#per-upgrade) |
| P27 | 送审占编与仅退差额 | [15.5](#per-arrival)、[15.6](#per-moves) |
| P28 | 跨店接收与两步顺序 | [15.3](#per-tx) |
| P29 | 核看原件和候选资格 | [15.3](#per-tx)、[15.4](#per-privacy) |
| P30 | 已亲验改期及失败退预留 | [15.5](#per-arrival)、[15.6](#per-moves) |
| P31 | 离职改期或取消重审 | [15.7](#per-leave) |
| P32 | 审批无人和修订级退还 | [15.3](#per-tx) |
| P33 | 依赖失效与重入执行 | [15.3](#per-tx) |
| P34 | 已离职延后或撤销 | [15.7](#per-leave) |
| P35 | 待生效双人取消 | [15.3](#per-tx)、[15.6](#per-moves) |
| P36 | 公司前缀与各自流水 | [15.6](#per-moves) |
| P37 | 同公司返聘、改名与原号 | [15.4](#per-privacy)、[15.6](#per-moves) |
| P38 | 连续改期只认最后结果 | [15.5](#per-arrival)、[15.7](#per-leave) |
| P39 | 计划提出人与本人查验人 | [15.5](#per-arrival)、[15.3](#per-tx) |
| P40 | 无止日兼岗及结束 | [15.6](#per-moves) |
| P41 | 转全职保历史 | [15.6](#per-moves) |
| P42 | HR 直接改手机并留痕 | [15.4](#per-privacy) |
| P43 | 姓名和证件另审 | [15.4](#per-privacy) |
| P44 | 在职名单核准后落岗 | [15.6](#per-moves)、[15.8](#per-read) |
| P45 | 原档缺项补录和旧号识别 | [15.4](#per-privacy)、[15.8](#per-read) |
| P46 | 接手白名单、材料保留、已批人回避及原经办离职 | [15.3](#per-tx)、[15.4](#per-privacy)、[15.5](#per-arrival) |
| P47 | 证件资料页和双面照片 | [15.4](#per-privacy)、[15.5](#per-arrival)、[15.3](#per-tx) |
| P48 | 多人待办先处理生效 | [15.3](#per-tx) |
| P49 | 办理阶段、当前人和按钮 | [15.3](#per-tx)、[15.5](#per-arrival) |
| P50 | 本人专用访问与在职兼用 | [15.4](#per-privacy)、[15.8](#per-read) |
| P51 | 定项补交与核验失效范围 | [15.4](#per-privacy)、[15.5](#per-arrival)、[15.3](#per-tx) |
| P52 | 代录人与当面核实 | [15.4](#per-privacy)、[15.5](#per-arrival) |
| P53 | 识别差异与真实非本人卡 | [15.4](#per-privacy) |
| P54 | 停用或超时人工核，重试不外发 | [15.4](#per-privacy) |
| P55 | 金额精度、工资组和单位 | [15.5](#per-arrival)、[15.6](#per-moves)、[15.8](#per-read) |
| P56 | 卡号格式及本人限制 | [15.4](#per-privacy)、[15.5](#per-arrival) |
| P57 | 上级选择和导入补全 | [15.5](#per-arrival)、[15.8](#per-read) |
| P58 | 误认未入职后重开 | [15.4](#per-privacy)、[15.5](#per-arrival) |
| P59 | 核实待到岗异议，不能继承亲验或改批准 | [15.3](#per-tx)、[15.5](#per-arrival) |
| P60 | 逾期不自动取消，转代录 | [15.5](#per-arrival) |
| P61 | 新增同名废旧组，核清再回原步 | [15.3](#per-tx)、[15.4](#per-privacy)、[15.6](#per-moves) |
| P62 | 重入重拍与核对标记 | [15.4](#per-privacy)、[15.5](#per-arrival) |
| P63 | 职责逐项可见与拒绝 | [15.4](#per-privacy)、[15.8](#per-read) |
| P64 | 门店覆盖、恢复沿用和通知 | [15.4](#per-privacy) |
| P65 | 负责人资格及必需字段 | [15.4](#per-privacy)、[15.8](#per-read) |
| P66 | 双人核卡后切现值 | [15.4](#per-privacy) |
| P67 | 调薪前后与审批授权 | [15.4](#per-privacy)、[15.6](#per-moves)、[15.8](#per-read) |
| P68 | 编制占免四种转换 | [15.6](#per-moves) |
| P69 | 主岗变动、跨公司兼岗和支援 | [15.6](#per-moves)、[15.7](#per-leave) |
| P70 | 同公司互斥、不同公司独立 | [15.6](#per-moves)、[15.7](#per-leave) |
| P71 | 跨公司合拆和账号归属 | [15.4](#per-privacy)、[15.6](#per-moves) |
| P72 | 追溯离职、交接更正逐版追加且不改确认 | [15.3](#per-tx)、[15.7](#per-leave) |
| P73 | 重试、未建档单据和组织影响 | [15.3](#per-tx)、[15.6](#per-moves)、[15.8](#per-read) |
| P74 | 第二家公司只读共用资料 | [15.4](#per-privacy) |
| P75 | 换单位和币种连同金额 | [15.6](#per-moves)、[15.8](#per-read) |
| P76 | 代录更改、异议和重新核验 | [15.4](#per-privacy)、[15.5](#per-arrival)、[15.3](#per-tx) |
| P77 | 管理员指定与负责人缺位 | [15.4](#per-privacy)、[15.8](#per-read) |
| P78 | 同步开户、失败回滚、到期停用 | [15.4](#per-privacy) |
| P79 | 代录、现场查验、核对原件分别核权 | [15.3](#per-tx)、[15.4](#per-privacy)、[15.5](#per-arrival) |
| P80 | 禁导卡证、工资和照片 | [15.8](#per-read) |
| P81 | 申请单逐份计期和重开 | [15.4](#per-privacy)、[15.7](#per-leave) |
| P82 | 离职六个月及例外 | [15.7](#per-leave) |
| P83 | 先筛选再去重，限制旧件和导出 | [15.4](#per-privacy)、[15.8](#per-read) |
| P84 | 跨公司核全范围及回避 | [15.4](#per-privacy) |
| P85 | 截止与恢复后本人入口重核 | [15.4](#per-privacy)、[15.7](#per-leave) |
| P86 | 入职送审与恢复互斥 | [15.4](#per-privacy)、[15.7](#per-leave) |
| P87 | 清除失败拒读、备份复清 | [15.7](#per-leave)、[15.9](#per-upgrade) |
| P88 | 争议、复制、更正和时区，旧回执不解除新暂缓 | [15.7](#per-leave) |
| P89 | 混件封闭拆分与接办 | [15.4](#per-privacy)、[15.7](#per-leave) |
| P90 | 调入与接收公司业务双向检查 | [15.6](#per-moves) |
| P91 | 正常取消与先受阻后独立终止分流 | [15.3](#per-tx)、[15.6](#per-moves)、[15.7](#per-leave) |
| P92 | 恢复后的有效安排与实际停权 | [15.7](#per-leave) |
| P93 | 改动未成按原截止处理 | [15.7](#per-leave) |
| P94 | 接手重送、双向回避和旧附件失效 | [15.3](#per-tx)、[15.4](#per-privacy)、[15.5](#per-arrival) |
| P95 | 调薪权限与支援冲突 | [15.3](#per-tx)、[15.6](#per-moves)、[15.8](#per-read) |
| P96 | 当面核卡及查验人永久失权 | [15.4](#per-privacy)、[15.5](#per-arrival)、[15.3](#per-tx) |
| P97 | 证件到期、姓名关联与异议 | [15.4](#per-privacy)、[15.5](#per-arrival)、[15.3](#per-tx) |
| P98 | 排除全组和代理，缺旧图逐人核证，失权重派 | [15.3](#per-tx)、[15.4](#per-privacy)、[15.6](#per-moves) |
| P99 | 登记号重传、激活及原号核实 | [15.4](#per-privacy)、[15.8](#per-read) |
| P100 | 转全职逐岗补足，支援与离职 | [15.6](#per-moves)、[15.7](#per-leave) |
| P101 | 原待办重派、未知结果只查 | [15.3](#per-tx) |
| P102 | 字段上限、必填与越界 | [15.4](#per-privacy)、[15.5](#per-arrival)、[15.8](#per-read) |
| P103 | 跨公司变动后重认与重拍 | [15.4](#per-privacy)、[15.5](#per-arrival) |
| P104 | 名单与入职顺序互换 | [15.6](#per-moves)、[15.8](#per-read) |
| P105 | 暂缓限原事，恢复后补件 | [15.4](#per-privacy)、[15.7](#per-leave) |
| P106 | 替代批准与原单封存同步 | [15.3](#per-tx)、[15.7](#per-leave) |
| P107 | 改期和入职两份结果分查 | [15.3](#per-tx)、[15.5](#per-arrival)、[15.7](#per-leave) |
| P108 | 跨日恢复与他司换卡 | [15.4](#per-privacy)、[15.7](#per-leave) |
| P109 | 类型、试用和兼岗互斥 | [15.6](#per-moves) |
| P110 | 名单组回避、调薪资格与暂存 | [15.3](#per-tx)、[15.4](#per-privacy)、[15.8](#per-read) |
| P111 | 恢复审批人失权及跨日补核 | [15.4](#per-privacy)、[15.7](#per-leave) |
| P112 | 受阻原单仍能依法重审取消 | [15.7](#per-leave) |
| P113 | 追溯转全职核已结束兼岗 | [15.6](#per-moves) |
| P114 | 结束兼岗不能越过原止日 | [15.6](#per-moves) |
| P115 | 已清证件的归属核实 | [15.4](#per-privacy)、[15.7](#per-leave)、[15.6](#per-moves) |
| P116 | 延后恢复新修订的唯一责任人 | [15.7](#per-leave) |
| P117 | 再改期、替代、取消顺序 | [15.7](#per-leave) |
| P118 | 锁期与双人取消先后，解锁废旧终止 | [15.3](#per-tx)、[15.6](#per-moves) |
| P119 | 争最后一号及返聘复用 | [15.6](#per-moves) |
| P120 | 补核余额、真实用尽和报到 | [15.5](#per-arrival)、[15.6](#per-moves)、[15.7](#per-leave) |
| P121 | 24 日实到和 25 日查验分记 | [15.5](#per-arrival)、[15.3](#per-tx)、[15.7](#per-leave) |
| P122 | 锁期先后、恢复按实重审 | [15.5](#per-arrival)、[15.6](#per-moves)、[15.3](#per-tx) |
| P123 | 独立核实关一次、退一次，重开只交未结差异 | [15.3](#per-tx)、[15.5](#per-arrival)、[15.7](#per-leave) |

**核对结论。** 第三轮独立审查复核 06、09、11、20 及此前关闭的 16 项，结论和用户确认见页首。审查只覆盖设计与静态证据，工程验证留待用户在本地执行计划时进行。

<a id="per-pages"></a>

## 15.11 页面查询和选择的补充设计

**v0.8 补充 · 2026-12-28 · 用户已确认“设计通过”。** 只补本节，15.1～15.10 不变。后端补齐计划 227752 同日通过。

**为什么补。** 对照第三版线稿和后端代码，有 10 处页面要用的内容没有做完。15.4～15.8 已定了业务规则，这里补清每处读写哪些表、怎么走、会不会改库。编号沿用[后端补齐计划](../../../plans/227752-20261228-plan.md#gaps)。

**结论。** 不建表，不加列，不改约束，也不加索引。用现有的表和索引就能做。只有工资组和工作地点没有存中文名称，按已通过的 [Q13](#q13) 在授权目录文件里加名称，不建字典表。

### 逐项用到的表

表名省略前缀 hcm_per_，带 hcm_ 或 sys_ 的写全名。

| 编号 | 内容 | 读 | 写 | 数据库改动 |
| --- | --- | --- | --- | --- |
| G1 | 菜单 | 现有授权、entry_access | 无 | 无 |
| G2 | 入职、异动、离职列表 | docket、hcm_revision、hcm_execution、hcm_task、task_pool、arrival、exit_current、secret（姓名） | 无 | 无，走 docket 的门店日期索引和另一门店索引 |
| G3 | 工作台每行的内容 | 同 G2，加 involvement、hcm_event、staff_use | 无 | 无 |
| G4 | 选岗带出的资料 | post_version、capacity、seat、policy（工资组、责任资料）、sys_org_units、sys_positions | 无 | 无 |
| G5 | 单独发起时由系统给登记号 | registration、sys_users、sys_memberships | registration 一行，状态为预发 | 无 |
| G6 | 存草稿、改用工安排、退回后改内容 | hcm_case、hcm_revision、docket、review、evidence | hcm_command、hcm_event、hcm_revision、docket、secret，受影响的 review 改为失效 | 无 |
| G7 | 入职单完整内容 | docket、secret、evidence、review、hcm_event、recognition 的识别结果 | view_log | 无 |
| G8 | 员工详情完整内容 | employment、segment、term、pay、seat、change、note、staff_use、asset | view_log | 无 |
| G9 | 审批前后对照 | hcm_revision 冻结内容、segment、capacity、seat、number_hold、hcm_task、hcm_event | view_log | 无 |
| G10 | 中文名称 | sys_org_units、hcm_org_version、sys_positions、授权目录文件 | 无 | 不改库，目录文件加工资组和工作地点的名称 |

### 数据流

```mermaid
flowchart LR
    A[页面] --> B[登录和当前账套]
    B --> C[按动作取可见门店]
    C --> D[按门店筛选并计数]
    D --> E[按页批量取单据和进度]
    E --> F[按资料权限去掉无权字段]
    F --> G[补中文名称和可点按钮]
    G --> H[返回本页和名单版本]
```

- **列表。** 先按权限筛门店，再算各页签件数和分页。进度用 0063 现有的同一套判断，不另写一份。异动涉及两家店的，有任一家权限就能看到该行，各看各的内容。改日期、取消并在原单同一行。每页最多 100 行，查询次数固定。翻页带名单版本，数据变了就回第一页。
- **按姓名查。** 未建档员工的姓名是加密保存的，不为查询另存明文。先缩小到有权的门店和页签，再批量解开比对，只支持完整匹配，不写日志。1 万人样本下 P95 超过 2 秒就停下，回到本节改设计。
- **编制余额。** 与送审时用同一段计算。页面上只作参考，送审时在企业锁内重算。只返回岗位编制数、已占用、审批中和可用数，不返回占用的人。
- **按钮。** 列表给出的按钮只是提示，点了以后服务端仍要重新核权。

### 草稿和修改怎么保存

| 动作 | 允许的阶段 | 保存办法 |
| --- | --- | --- |
| 存入职草稿 | 待发起 | 选定门店后系统给登记号，建原单、草稿修订和 docket，阶段为 DRAFT。可以缺项。不开账号、不占编制、不建在办限制。姓名和工资加密保存 |
| 发起入职 | 待发起 | 沿用现有发单，同一事务开账号、建在办限制，阶段改为 FILL |
| 改用工安排 | 待填写、待核验、审批退回 | 另存一版加密的安排，docket 换引用并升版本。入职日期、岗位、工资变了，只让受影响的核验和本人确认失效，其他保留。需要员工重新确认的，按 PRD 6.6 转待补交 |
| 改异动、离职内容 | 退回或撤回后的新修订 | 只改未提交的修订，旧修订和审批意见不动，重新送审从第一步开始 |
| 删草稿 | 待发起，或异动、离职未提交 | 沿用现有的删除和资料清理。已发起的入职只能取消，不能删 |

- **两人同时改。** 保存必须带当前版本，版本不对返回 409 和最新内容。
- **重复点击。** 同一请求号、同样内容返回原结果，内容不同则拒绝。登记号由服务端生成，企业内唯一。
- **状态。** 沿用 15.5 的流转，没有新状态。待补交、审批中、待到岗和已办完的单据不能改用工安排。公司不能在原单上改，选错的取消原单后重新发起。

### 权限和资料

- 字段按 15.4 的矩阵裁剪，没有权限的字段连名称都不返回。照片只返回能不能看，不返回地址。
- 识别到的内容只给当前核验的经办 HR，每次读取记 view_log。审批人看不到银行卡的识别内容。
- 登录名预查只给有入职办理权的人，只返回“没有账号”“已有账号”“已停用”“被别人占用”，不返回对方资料，次数受限。

### 名称

- 公司、门店、部门取查询日有效的组织版本，岗位取核准岗位名称。历史日期显示当时的名称。
- 工资组和工作地点在授权目录文件里按编号登记中文名称，只有当前值。文件加载时核对编号存在、不重复。先升级程序，再换文件。
- 找不到名称时返回“名称未设置”，不用编号代替。花名册和导出文件同样处理。

### 随设计一并确认的两点

1. 不改库，工资组和工作地点的中文名称登记在授权目录文件里。
2. 姓名查询只支持完整匹配，不另存明文。

---

## 历史设计与评审依据（第 1～14 节）

以下保留需求阶段归档的原文和旧锚点，供追溯使用。当前设计请返回[第 15 节](#per-scope)。历史提交号 `afc4b00`、`bf21dee` 来自编制时的本地分支，相关结论见[需求 v0.4](../../prd/modules/PER-员工与任职-review.md#v04-conflict) 和 [v0.8 审查记录](../../prd/modules/PER-员工与任职-review.md#v08)。执行本计划无需这些本地提交、旧计划草稿 136699 或内部交接材料。

**B2 首批 · T3 · v0.4 待评审 · v0.1、v0.2 已通过评审**

> **v0.4 · 2026-12-23 · 待评审。** 当时的设计见[第 14 节](#v03)，依据是 `bf21dee` 的 PRD v0.8。本节及下文的待决事项和 PRD 编号均按各自设计时点记录。v0.3 没有通过独立审查第 1 轮，本版按审查意见修改，逐条处理见[审查记录](../../prd/modules/PER-员工与任职-review.md#v08)。第 1 至 13 节与它不同的地方，以第 14 节为准，相关小节已加提示。不含开发计划批准，开发仍停止。
>
> v0.2 的评审记录：用户在事项 11 选择“设计和建议都通过”，覆盖第 8 至 13 节和 D1 至 D5。第 13 节“尚未核实”的内容仍未核实。

| 版本 | 日期 | 内容 |
| --- | --- | --- |
| v0.1 | 2026-12-20 | 第 1 至 7 节，设计评审通过 |
| v0.2 | 2026-12-23 | 新增第 8 至 13 节，设计评审通过。按 D5 修订 4.3 末段和 6.2“预检”两处，旧文与新文见[审查记录](../../prd/modules/PER-员工与任职-review.md#d5-change) |
| v0.3 | 2026-12-23 | 新增第 14 节，待评审。HR 直接填写并加密号码，三步审批，自动完成入职，待离职改日期和取消；`hcm_per_proof` 不建。旧小节只加提示，原文未改 |
| v0.4 | 2026-12-23 | 按独立审查第 1 轮改第 14 节，待评审。重写终止办理、防重键、重新入职检查、锁定期、工号换版、兼岗和后台续办；不建 `hcm_per_config`；多人可批时先处理的算；新增在职员工录入、改资料、结束兼岗和支援、变更用工类型 |

[现行 PRD v0.15](../../prd/modules/PER-员工与任职-prd.md)（本次需求确认不含设计批准） · [总 PRD](../../prd/backend-prd.md#m2) · [技术蓝图](../../architecture/HR-技术蓝图.md) · [组织设计](ORG-db-and-flow.md) · B2 交接（内部材料未收录）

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

> **第 14 节已改。** 证件号和手机号加密存放在新表，见[加密](#c-secret)。合并、拆分由 HR 直接填写，见[合并](#c-merge)。

| 表与公共列 | 专有列及含义 | 索引和引用 |
| --- | --- | --- |
| hcm_per_person · T V R | person_key K 稳定人员键，person_no K 永久号，display_name varchar(120) 姓名，note varchar(500)? 备注，state S 正常 ACTIVE 或被合并 MERGED，canonical_id I? 保留人员，proof_ref L 核验依据 | U(person_key)，U(person_no)，I索(display_name,id)。canonical_id 自表外键，只能指向另一有效根，禁止链环，旧编号永不再分配 |
| hcm_per_identifier · T V D R | person_id I 归属人，kind S 工号 STAFF、外部号 EXTERNAL、历史键 LEGACY、核验标识 VERIFIED，namespace K 编号域，source_key K 来源域，value_key L 文本号或查重标识，proof_ref L 核准依据，replaced_by I? 更正修订 | person_id → person。X(kind,namespace,source_key,value_key,D) 限未被替代行。I索(person_id,kind,valid_from)。工号域为公司，外部号再分来源，证件按企业及类型。采用明确的内部域常量，禁止空值绕开排他 |
| hcm_per_policy · T D | kind S 编号、匹配、模板或批准来源，policy_key K 规则号，revision_no I 版本，spec J 经核准的格式、适用对象和校验配置，approval_ref L 审批依据，digest H 版本摘要 | U(kind,policy_key,revision_no)，X(kind,policy_key,D)。仅允许白名单配置，不存脚本或口令。按批准来源载入，配置重叠或模糊命中一律待核 |
| hcm_per_counter · T V | series_key K 永久编号序列域，next_value I 下一个序号，policy_id I 当前编号规则 | U(series_key)，policy_id → policy。格式调整沿用原序列，锁行后分配。唯一索引兜底，失败回滚，历史号不能让渡 |
| hcm_per_resolution · B R | ordinal N 正序项号，kind S 合并、拆分、号码或归属更正，target_type S 对象类别，target_key L 稳定对象号，old_person_id I? 原人，new_person_id I? 新人，before_ref L 原版依据，after_ref L 新版依据，proof_ref L 复核凭证 | U(revision_id,ordinal)，I索(target_type,target_key,id)。两个人员引用均指向 person，至少一端存在。对象按白名单逻辑引用号码、绑定、雇佣、任职或交接。仅追加，不覆盖原关系历史 |

旧账号采取显式桥接。按企业、绑定证据、来源人员键和观察日查 LEGACY / VERIFIED 对照，再解析唯一有效人员。本人查询必须同时命中当前绑定。未命中不自动建档，冲突只向有权人员给出受控跟踪号。企业内查重不受当前账套筛选限制，返回脱敏候选前再次核权。合拆逐项登记旧值和新归属，原批准号及原始快照不变。更正时保留旧行并以 replaced_by 标记替代修订，该字段统一为同企业 hcm_revision.id 的逻辑引用，核对来源账套和更正权限。历史回看按原修订和替代链还原，当前统计按获批新归属，封存期仅生成更正交接。

### 3.3 雇佣、任职与名额

> **第 14 节已改。** 任职段增加部门和“不占用编制”，试用期增加预计结束日，交接增加 HR 自加事项，见[改动清单](#v03-db)。不占用编制的任职段没有占用记录，见[编制](#c-seat)。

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

> **第 14 节已改。** 两张状态图不变。变化有三处：审批最多三步并且步骤间回避，见[审批](#c-approval)；多人可批时谁先处理算谁的，没人能批才受阻，见[卡住的单据](#c-stuck)；已批准未生效的，可另建关联单据改日期或取消，见[到岗](#c-arrival)和[离职](#c-exit)。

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

> **第 14 节已改。** 图和步骤 1、2 中的“核准来源”改为 HR 填写的内容，见[填写](#c-draft)。步骤 3 改为提交时必须先占编制，或写明不占用的原因，见[编制](#c-seat)。到岗确认后自动完成入职，见[到岗](#c-arrival)。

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

> **第 14 节已改。** 各动作的事务结果不变，内容改为 HR 直接填写。复聘在同一公司沿用原工号，见[工号](#c-number)。末段“由独立人员终止”改为第二个人确认，可以是经办人，见[到岗](#c-arrival)。待离职可以改日期或取消，见[离职](#c-exit)。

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

READY 状态禁止提前派发或直接撤回。经办人登记未到岗并核对有效的未到岗依据后，执行立即进入 BLOCKED，由独立人员终止，预占在终止时释放一次，不必等到派发日。依据没有核清前不释放。

待入职从已提交且仍有效、尚未建成关系的申请派生，受阻单独列出。草稿、撤回、退回待重送、作废和已终止只列本人获权记录或历史。离职获批尚未到期为离职待交接，截止后按实际生效事实显示离职。已到期却未执行的变更在受影响期间标注待核，不能签发完整名册。

## 5. 并发、幂等和安全边界

1. 普通请求走现有 64 KiB 入口。请求号按 1～128 个可见非空格 ASCII 校验。服务端构造固定 PER_ 动作。保留原索引，拟在 hcm_command 新增部分唯一索引 `ux_hcm_per_request`，键为 tenant_id、book_id、actor_key、action_code、request_key，限定动作前四字符严格等于 PER_ 且 book_id 非空，PER 禁用空账套。操作者键稳定绑定当前账号、成员和身份。首次受理比较对象和规范化摘要，重试先验权再回读。换对象、换字段、换原版本均返回冲突。无权时不泄露该键是否存在。
2. 另以 hcm_per_effect 保证跨请求、跨账套的业务唯一。内容相同回读已获权结果，内容不符禁止覆盖。同一来源新版本先核原采用结果，必须关联更正。正式受理前用企业、来源域和稳定业务行锁定冲突，检查其他在办修订。多行导入只要命中部分既有结果或多个不同原单就整组待核。不能用物理行号、文件名、前端重试次数作为业务身份。
3. 先在事务外批量准备资料，事务内统一复核企业配置版本及授权、当前修订和指令，按企业锁、顺序排列的身份与雇佣、名额单位、号段依次取锁。沿用 hcm_tenant_guard 协调组织、授权与人事短写，首次不存在的人员、预约和名额也受同一企业锁串行化保护。导入按独立组提交，禁止把文件解析或网络调用放入锁内。表单版本、组织树、引用版本或可见范围已变时拒绝旧证明。不同入口必须使用相同顺序，不满足则不得接入写路径。
4. 每次提交和执行读取当前与预约全链，校验引用期和时间线。数据库排他防重叠，业务校验防空档。已核配额按批准单位及总上限双检，最后名额只能一人转实。无唯一可分配单位或外部占用未核清时留待核，禁止给未接通的编制系统模拟占用成功。外部为唯一权威时先持久化意图，取得可核回执再确认本地事实，超时仅查原编号，补偿另留记录。
5. 只有明确事务未提交才允许按原键有限重试。连接断开时先查原指令、hcm_per_effect 和审计。交接状态为待投递、核验中、已确认、待人工，只有确证未送达才以原交接号重试。执行身份与原办理人分开记账。错误分别映射 400、401、403、404、409、429、503。越权详情和查重不枚举隐藏人员。
6. 本人入口先核登录再等企业锁，等锁期间单据可能已被取消、切换代录或换版。锁内按核过的版本查不到，即为别人先办，返回 409 并整笔回滚。上传的首段、分块和归单每次进入事务都同样重核。只有数据库繁忙、断线等真实故障才返回 503，两者不得互相替代。

## 6. 读模型、文件和跨模块交接

### 6.1 名册读取

> **第 14 节已改。** 页面固定按人统计，待入职有权时看全名，见[花名册](#c-roster)。月度样例的算法保留，由薪酬模块使用。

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

> **第 14 节已改。** 首批导入只收 XLSX，一人一行，确认后是草稿；签发一项移到薪酬模块，见[导入](#c-import)和[导出](#c-export)。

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
- **预检。** 人员、雇佣、任职、历史按模板和来源业务键建依赖组，不能因缺表拆组。字段映射、输入摘要、规则、原业务版本与范围一同冻结。缺列保持原值、空白不删、零保留。首批不受理清空，预检时逐行报错。无核准规则只可预检。错误工作簿仅列工作表、行列、安全标识、原因码及改正建议。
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

<a id="v02"></a>

## 8. 后端缺口设计（v0.2，已通过）

> **第 14 节已改。** 本节至第 13 节是历史原文。逐项变化见[和 v0.2 的差别](#v03)。

**2026-12-23 · 设计评审通过，不含开发计划批准。** 对应 `afc4b00` 中 PRD v0.4 第 6 节和[十条已定事项](../../prd/modules/PER-员工与任职-review.md#v04-conflict)。开发计划没有获批。没有生成迁移、协议或代码，也没有运行服务。

### 8.1 建议结论

- **新增 1 张表，改 3 张表。** 新表 `hcm_per_proof` 统一保存名额、到岗、来源、规则和身份意见的登记与核对。`hcm_per_policy`、`hcm_per_group`、`hcm_file_ref` 各加一列。全部放在一个新迁移 `0011`，不改 0002 至 0010。
- 另有 1 张表 `hcm_per_seat` 只在“更正离职日提前、入职日”时才要改，建议放到后续批次（见 [Q19](#q19)）。
- 其余缺口靠补接口、字段和权限动作解决，不改库。现有读取和核对规则继续使用。
- Q24 本人查看、Q11 到期自动执行，本批都不做。
- 需要用户决定的 5 条已全部按建议确定，见[第 12 节](#v02-open)。

### 8.2 核实结果

源码路径相对 `src/backend/app/admin/service/internal`，行号为 2026-12-23 本分支。协议指 `src/backend/api/protos/hcm/service/v1`。只读代码，没有实测。

| 结果 | 编号 |
| --- | --- |
| 成立 | Q1、Q2、Q3、Q5、Q6、Q8、Q9、Q11、Q13、Q14、Q15、Q16、Q18、Q20、Q24、Q25 |
| 部分成立 | Q4、Q17、Q19 |
| 不成立 | 无 |
| 因已定事项需要改后端 | Q7、Q10、Q12、Q21（只有规则查看和提前结束）、Q23 |
| 不需要改后端 | Q22，默认日期由页面处理 |

<a id="v02-fix"></a>

与 PRD 6.16 或此前判断不同的地方，更正如下。PRD 原文未改。

| 编号 | 原说法 | 核实后 |
| --- | --- | --- |
| Q1 | 异动没有调整前的值 | 调动已返回调出、调入两侧（`directory/personnel_transfer_views.go`）。缺少调整前值的是转正、晋级和调薪 |
| Q4 | 没有任何处理能力 | 已有受控的“同名异人”核对（`perstore/distinct.go:31-160`），由 `perstore/confirm.go:45` 和 `onboard_identity.go:31` 使用。但只支持一个同名候选，也没有登记接口。缺的是提交、核准、确认原人和退回补证 |
| Q8 | 只是生效后看不到交接进度 | 问题更大：`hcm_per_handoff` 只有新建代码，没有任何业务代码更新状态。只补查询的话，进度永远停在初始状态，因此还要补回执登记 |
| Q17 | 材料不能删除 | 表上已有 `removed_at`，读取也会过滤（`directory/personnel_material_store.go:69`），缺的是接口。类别确实没有保存 |
| Q19 | 没有找到更正办理入口 | 人员合并、拆分和编号更正已有入口（`perstore/resolution_proof.go:40-60`）。离职、入职、任职和状态更正没有。数据库已有原单关联和替代标记，占用表除外 |
| Q21 | 工号现有草稿一律必填，后端待补 | 工号必填已经实现（`directory/personnel_entry_read.go:94`），不用改。新发现：规则查询只返回入职规则（`directory/personnel_approval_rules.go:29`），其他六类发布后看不到 |

`per-backend-acceptance` 工作区的未提交改动只有文档、计划记录和测试，没有业务代码，不影响以上结论。

### 8.3 通用规则

> **第 14 节已改。** 7 个新动作重定，见[权限动作](#v03-auth)。其余规则继续有效。

各项没有另写时按本节办理。

- **权限。** 沿用同一条完整授权覆盖全部条件、拒绝优先。新动作写入 `per/authority.go` 目录，必须由授权管理人员另行授予，不从现有授权推出。无权与不存在返回相同结果。
- **并发和防重。** 只读接口使用企业共享锁。写入使用现有企业独占锁、请求号、期望版本和预览证明。同号同内容返回原结果，同号不同内容报冲突。
- **审计。** 写入同时落 `hcm_command` 和 `hcm_event`。事件只留摘要，不写姓名、工号、原因原文或文件名。
- **自然人回避。** 复用 `per.IndependentResolution` 及已核准的人员别名。同一人换账号、合并前的旧号都算同一人。
- **旧前端。** 现有菜单请求头 `X-Hcm-Personnel-Entry: 1` 的结果不变。新页面使用新值 `2`，避免已上线的花名册前端收到不认识的菜单。
- **已有数据。** 新列可空，不回填、不猜值。旧单按原内容显示，缺少的内容写“未记录”。

新增授权动作共 7 个：

| 动作 | 用途 | 不能由谁办理 |
| --- | --- | --- |
| `seat_confirm` | 核准名额占用 | 本单经办人；核准后不再进入本单审批候选 |
| `arrival_confirm` | 确认到岗或未到岗 | 本单经办人、本修订任一审批人 |
| `source_load` | 装载来源、规则和依据 | 装载内容的核对人。系统配置人员可以获授，但不因此能办理业务 |
| `source_confirm` | 核对装载内容 | 装载人 |
| `identity_confirm` | 核准身份核对意见 | 意见提交人、来源责任人、本单经办人 |
| `review_download` | 审批人查看材料原件 | 不是当前指派审批人的任何人 |
| `handoff_confirm` | 登记交接回执 | 不是该事项责任人的任何人 |

### 8.4 数据库改动

<a id="proof-table"></a>

#### 新表 hcm_per_proof

> **第 14 节已改。** 这张表不建，理由见[逐类判断](#v03-proof)。

列组和类型标记沿用 [3.1 约定](#31-约定)。

| 表与公共列 | 专有列及含义 | 索引和引用 |
| --- | --- | --- |
| hcm_per_proof · B V | kind S 登记类别，target_key L 段号、来源键或规则键，batch_key K? 同一次装载，store_key K? 门店，case_id I? 原单，revision_id I? 原修订，valid_from date? 与 valid_until date? 拟生效期间，spec J 按类别白名单校验的内容，digest H 内容摘要，state S 状态，maker_member P 与 maker_binding I 与 maker_key K 提请人，checker_member P? 与 checker_binding I? 与 checker_key K? 核对人，evidence_ref L? 依据编号，reason varchar(500)? 不同意或作废原因，policy_id I? 生成的核准记录，decided_at Z? 核对时间，voided_at Z? 作废时间，voided_by P? 作废人 | policy_id → policy，case_id 与 revision_id 按账套复合外键。U(kind,target_key) 限 state=REQUESTED。U(kind,target_key) 限 kind 为 SEAT、ARRIVAL 且 state 为 REQUESTED、CONFIRMED。I索(state,kind,store_key,id)，I索(maker_member,state,id)，I索(case_id) |

| 类别 | 内容 | 核对后写入 `hcm_per_policy` 的键 |
| --- | --- | --- |
| SEAT | 名额占用 | `seat-<段号>`，类别 APPROVAL |
| ARRIVAL | 到岗或未到岗 | `entry-<段号>`，沿用现有键 |
| SOURCE | 人员来源行 | 来源键本身 |
| MATCH、NUMBER、TEMPLATE | 查重、编号、导入模板 | 原规则键，类别相同 |
| BASIS | 异动、调动、支援、离职、合并拆分、锁定期等已核准依据 | 沿用现有前缀，如 `term-`、`transfer-`、`exit-`、`term-period-` |
| DUTY | 按雇主、门店、工资组核准的发薪、申报、成本等责任资料 | `duty-<责任资料编号>`，新前缀 |
| IDENTITY | 原人、新人的核对意见 | 新人 `distinct-<来源>`，沿用现有键；原人 `same-<来源>`，新前缀 |

约束：

- 状态只能是 `REQUESTED → CONFIRMED / DECLINED / WITHDRAWN`，以及 `CONFIRMED → VOIDED`。终态不能再改。
- `CONFIRMED` 必须有核对人、时间和 `policy_id`；`maker_key <> checker_key`。退回补证的意见不生成核准记录，以 `DECLINED` 结束并写原因。
- 只有 REQUESTED 可写核对结果。内容、摘要、类别、对象和提请人写入后不能改，任何行都不能删除。用新触发器保证。
- 来源键不得使用上表的保留前缀，防止一条来源冒充到岗或名额依据。键连同前缀不得超过现有的 64 字符，超长的来源在装载时拒绝。

选择一张表而不是每类一张：七类都是“提请、另一人核对、留版本、可作废”，字段相同。现有业务代码仍只读 `hcm_per_policy`，不需要知道新表。

#### 改动总表

> **第 14 节已改。** 现行清单见[数据库改动](#v03-db)。

| 对象 | 改动 | 服务于 | 说明 |
| --- | --- | --- | --- |
| hcm_per_proof | 新表 | Q2、Q3、Q4 | 见上 |
| hcm_per_policy | 新增 voided_at Z?；重建排他约束 `ex_per_policy_period`，只限未作废行；新增触发器，voided_at 只能由空改为有值一次 | Q2、Q3、Q4 | 现约束（`data/migrations/0007_person.sql:5-10`）要求期间不重叠，且有效期至少一天，当天登记错就无法当天更正 |
| hcm_per_group | 新增 staff_mask varchar(32)? 掩码工号 | Q18 | 预检建组时写一次。现有触发器会冻结其后修改，不用改函数 |
| hcm_file_ref | 新增 category S? 材料类别，并加值域检查 | Q17 | 组织单据留空，不受影响 |
| hcm_per_seat | 本批不改。后续更正需增加 replaced_by，并调整占用排他和两个占用函数 | Q19 后续 | 建议不进入 0011 |
| 其他表 | 不改 | 其余各项 | 复用现有列和 JSON 可选键 |

#### 迁移 0011 的写法

1. 文件拟名 `0011_per_proof.sql`，在 `data/migrations/per.go` 的 `installPER` 中排在 0010 之后，同一事务执行，可重复执行。不改已安装的 0002 至 0010。
2. 排他约束先删后建，**保留原名**。0007 按名称判断是否存在，重复执行时不会改回旧约束。0011 先看约束定义是否已带“未作废”条件，已带则跳过。
3. 重建时短暂锁住 `hcm_per_policy`。现有数据满足更严的旧约束，因此必然满足新约束。
4. `perstore/source.go:61` 的 `policy` 和 `directory/personnel_apply_proof.go:21` 的批量读取都加“未作废”条件。这是仅有的两个业务读取点，必须与迁移同时上线。
5. **回退。** 旧程序不认识 `voided_at`。作废后已有新版本时，旧程序查到两行会报错并停办；作废后没有新版本时，旧程序会继续认可已作废的记录。所以出现作废记录后不能直接退回旧程序，只能关闭人事写入并向前修复。

### 8.5 审批、登记与待办

<a id="q1"></a>

#### Q1 单据详情、差异、原因和检查项

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立。审批人只核对工号和到岗日（`directory/personnel_approval_access.go:12,59`），预览只返回这两项（`personnel_approval_command.go:183-186`）。待办的 `reason` 从未填写（`personnel_approval_desk.go:37`），原文存在 `hcm_revision.decision_reason`。材料只能在草稿期下载（`personnel_material_download.go:22`）。提交失败只有笼统的冲突或无效 |
| 处理方式 | 新增只读详情和审批材料下载。详情按修订返回字段、材料清单、历次修订、与上次送审的差异、原因和可办动作。转正、晋级、调薪返回调整前后。提交预览可选返回检查项，指出缺哪一项。待办填写原因、问题代码和更新时间 |
| 数据库 | 不改库。送审时的内容已冻结在 `hcm_revision.snapshot`（`personnel_approval_persist.go:123`），前后差异由两次修订比较得出 |
| 流程与状态 | 不新增状态。检查项未通过时不给预览证明，不能提交。第 1 次送审没有差异 |
| 权限与脱敏 | 见下方[审批人可见字段](#q1-fields)。只有原经办人、当前审批人、已办审批人和有可办动作的处置人能打开，判断与待办一致。系统配置人员不能打开。历史修订逐个核权 |
| 并发和防重 | 只读。下载前后各核一次授权、修订和文件摘要，期间改派或撤权则不返回文件。每次原件下载写审计，写不进审计则不给文件 |
| 已有数据与迁移 | 旧单可直接查看。旧修订没有的内容显示“未记录” |
| 页面与用例 | 审批待办、人工入职、异动、员工全貌。P02、P04、P05、P11、P17、P22 |
| 验证办法 | 两次送审后核对差异；用经办人、当前审批人、旧审批人、系统配置四种身份取同一单；退回后原经办人能看原因、他人不能；审批中撤权后详情和下载都拒绝 |

<a id="q1-fields"></a>

**审批人可见字段（已定，见 [D1](#v02-open)）**

| 内容 | 显示方式 | 现有授权 | 说明 |
| --- | --- | --- | --- |
| 工号、到岗日或生效日 | 原值 | 已有 | 不变 |
| 姓名 | 掩码，如“张***” | 需新增 | 审批人要知道批的是谁 |
| 雇主、用工关系、工作地、岗位、工资组 | 名称加编号 | 需新增 | 工资组只是分组，不含金额 |
| 名额编号、占用依据编号及状态 | 原值 | 需新增 | 核对名额必需 |
| 异动的调整前后值 | 原值 | 需新增 | 只含本单涉及的上述字段。调薪只显示依据编号和生效日，不显示金额 |
| 离职的最后工作日、原因、交接事项状态 | 原值 | 需新增 | 原因见 [Q8](#q8) |
| 材料清单 | 类别、格式、上传时间 | 需新增 | 不含原文件名和存储位置 |
| 材料原件 | 打开或下载 | 需单独授权 `review_download` | 扫描件可能含证件号，默认不给 |
| 备注 | 不显示 | 不提供 | 可能含个人情况。确有需要时在审批说明中写明 |
| 证件号、银行卡、工资金额、联系方式 | 不显示 | 不提供 | 任何审批授权都不能开放 |

有值但无权看的字段，只显示“无权查看”，不显示内容。新增字段须由授权管理人员重新授予，不会自动扩大已有审批授权。没有重新授予前，审批人看到的与现在相同。

<a id="q2"></a>

#### Q2 名额占用与到岗依据登记（重点）

> **第 14 节已改。** 见[编制](#c-seat)和[到岗](#c-arrival)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立。提交前要读 `seat` 依据（`perstore/approval_seat.go:40`），执行前要读 `entry-<段号>` 依据（`perstore/onboard_proof.go:59`）。全库没有任何业务代码写入 `hcm_per_policy`，只有测试会写 |
| 处理方式 | 新增“依据登记”接口：申请或撤回、列表、预览、办理（确认、不同意、作废）。名额由经办人申请、名额核准人确认。到岗由到岗确认人对已批准的入职单直接登记，不需要经办人申请。单位、岗位、门店、段号、修订号由系统从单据带出，不能手填 |
| 数据库 | 新表 `hcm_per_proof`；`hcm_per_policy` 增加作废标记 |
| 流程与状态 | 见下方流程和作废规则。核准名额不等于占用，预占仍在提交时发生 |
| 权限与脱敏 | `seat_confirm` 可见门店、雇主、岗位、名额、到岗日，不见姓名、材料和备注。`arrival_confirm` 可见门店、岗位、到岗日、工号和掩码姓名。都按门店授权 |
| 并发和防重 | 同一段同一类只允许一条在办或有效记录，由部分唯一索引保证。两人同时确认只有一人成功。确认与写入核准记录在同一事务 |
| 已有数据与迁移 | 历史上手工写入的核准记录继续有效，没有登记记录，列表显示“系统外登记”，不能在页面作废 |
| 页面与用例 | 人工入职、审批待办，另加依据登记页面。P01、P03、P04、P05、P07、P13、P25 |
| 验证办法 | 经办人、审批人及其另一账号登记到岗全部被拒；当天登记错误后作废并重新登记能继续执行；两人并发确认；审计失败时整笔回滚 |

```mermaid
flowchart LR
    A[经办人保存入职草稿] --> B[申请核准名额]
    B --> C{名额核准人}
    C -->|不同意| A
    C -->|确认| D[取得占用依据编号]
    D --> E[提交并预占]
    E --> F[独立审批通过]
    F --> G{到岗确认人}
    G -->|已到岗| H[当天执行入职]
    G -->|未到岗| I[取消并受阻]
    I --> J[独立人员终止 释放一次]
```

登记内容的来源：

| 内容 | 来源 |
| --- | --- |
| 企业、账套、雇主、门店、来源、段号、修订号、到岗日、岗位、名额、工资组、工作地 | 系统从冻结单据带出 |
| 名额单位、份额、占用数量、是否送审即预占 | 名额核准人填写，按现有定点规则校验，不给默认值 |
| 已到岗或未到岗、考勤或沟通依据编号 | 到岗确认人填写 |
| 发薪、经营、申报、法人主体，币种，时区，日历，成本中心和比例，任职状态 | 预先核对过的责任资料（DUTY，见 [Q3](#q3)）。没有或命中多份时不能确认到岗 |

规则：

- **到岗确认人。** 按自然人核对，不能是本单经办人、提交人，也不能是本修订任一审批人或代理审批人。`hcm_per_proof` 的提请人固定记原经办人，所以数据库也能拦下经办人自己确认。
- **已到岗**只能在到岗日当天或之后登记。**未到岗**可在批准后随时登记，必须写依据编号和原因。
- 两种登记的有效期都从到岗日开始、没有截止日，与现有读取要求一致。

作废规则（只能作废后重新登记，不能改内容）：

| 单据所处阶段 | 名额依据 | 到岗依据 |
| --- | --- | --- |
| 草稿、已退回、已撤回 | 可以作废 | 还没有 |
| 审批中 | 不可以，先撤回或退回 | 还没有 |
| 已批准待执行 | 不可以，走取消和终止 | 可以，但已办理取消的不可以 |
| 执行受阻，从未尝试执行 | 不可以 | 可以，但已办理取消的不可以 |
| 核对结果中、已执行 | 不可以 | 不可以，走更正 |
| 已终止 | 可以 | 可以 |

审批中不许作废名额依据，是因为执行时会重算冻结摘要，换依据会让单据永久受阻。已终止后允许作废，是因为重新办理沿用原段号。

<a id="q3"></a>

#### Q3 首批受控装载与双人核对（重点）

> **第 14 节已改。** 见[填写](#c-draft)和[逐类判断](#v03-proof)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立。来源、查重、编号、模板都只从 `hcm_per_policy` 读取（`perstore/source.go:61,83`、`import_rule.go`），证据文件按摘要从受控目录读取（`perstore/evidence.go:66`）。编号还要求预先建好计数器，否则拒绝取号（`perstore/number.go` 的 `ErrSeriesMissing`、`ErrSeriesPolicy`）。没有装载接口，也没有可办来源列表 |
| 处理方式 | 首批不做登记页面。装载人用自己的账号，通过受控装载工具调用同一组登记接口，提交一份清单。另一人在“依据登记”列表中核对整批，确认后一起生效。来源列表接口仍按 Q3 的决定另立计划，首批由装载结果把来源编号交给经办人 |
| 数据库 | 新表 `hcm_per_proof`，用 batch_key 归并一次装载 |
| 流程与状态 | 装载为 `REQUESTED`。整批确认或整批不同意，不能只过一部分。确认时重新读取证据文件并核对摘要。换版时先结束旧版，再接新版 |
| 权限与脱敏 | `source_load` 与 `source_confirm` 分开授予，按自然人不能是同一人。装载人和核对人看到类别、键、门店、雇主、期间、条数、摘要和掩码姓名，看不到证件标识和原文。系统配置人员不因此获得业务办理或审批权 |
| 并发和防重 | 每批上限 200 条，一个事务写入。相同键和相同内容重复装载返回原结果，内容不同报冲突。编号规则与计数器在同一事务建立或改绑，序号只能前进 |
| 已有数据与迁移 | 现有核准记录不动。现有计数器不重建。首次换版时改绑到新规则 |
| 页面与用例 | 身份待核、人工入职、异动、离职、合并拆分、导入。P01、P02、P05 至 P08、P12 至 P14、P16、P20、P21、P24、P25 |
| 验证办法 | 一人装载并自行核对被拒；换成其另一账号仍被拒；改动证据文件后确认被拒；编号规则换版后序号连续；整批中一条错误则全批不生效 |

装载清单每条的内容：

| 项目 | 要求 |
| --- | --- |
| 类别、键、版本 | 版本只能在上一版基础上加一 |
| 有效期 | 必填开始日。可不填截止日，表示长期有效 |
| 原批准依据编号 | 必填，指向线下或上游系统的批准文件 |
| 内容 | 按类别白名单逐键校验，多余或缺少的键都拒绝 |
| 证据文件摘要 | SOURCE 必填，文件须已在受控目录 |

运行中的注意事项：

- 锁定期依据 `term-period-<雇佣号>` 是每一笔异动都要核对的，漏装会使异动全部不能办理，应列入首批清单。
- 被在办单据引用的来源不能作废，须先撤回、退回或终止该单。
- 证据文件由运维放入受控目录，接口不接收人员明文，也不返回目录位置。
- 装载工具不直接写数据库。直接改库没有职责分离和审计，不采用。

<a id="q12"></a>

#### Q12 未到岗后终止并立即释放一次（重点）

> **第 14 节已改。** 见[到岗](#c-arrival)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立。取消只记 `PER_CANCEL`，单据仍为待执行（`directory/personnel_execution_closing.go:14-20`）。终止只接受受阻状态（`flow/execution.go:129`），所以要等到到岗日派发才会受阻。从未尝试执行的受阻单可以在本地直接终止（`flow/execution.go:199`） |
| 处理方式 | 取消时核对有效的未到岗依据，直接由待执行转为受阻，仍记 `PER_CANCEL`。独立人员随即可终止，终止时释放名额和来源各一次 |
| 数据库 | 不改库。0003 的执行状态检查允许这种受阻。0009 要求先终止且有依据才能释放来源（`0009_per_effect.sql:175-184`），保持不变 |
| 流程与状态 | `READY → BLOCKED(PER_CANCEL) → TERMINATED`。受阻期间名额仍占用。取消后不能恢复：现有代码已拒绝（`personnel_execution_check.go:48`），待办里也要去掉“恢复”（`personnel_execution_desk.go:37` 目前仍会列出） |
| 权限与脱敏 | 取消由原经办人办理。终止需 `terminate` 授权，不能是经办人（`personnel_execution.go:130`）。终止人能否是登记未到岗的人见 [D2](#v02-open) |
| 并发和防重 | 取消与执行同时发生时按执行版本只有一个成功。重复终止返回原结果，不再次释放。终止时再核一次未到岗依据 |
| 已有数据与迁移 | 此前已记取消、仍为待执行的旧单不改数据。独立人员终止时，在同一事务先转受阻再终止 |
| 页面与用例 | 审批待办、人工入职、依据登记。P05、P22、P25 |
| 验证办法 | 到岗日前取消并终止后，同一名额当天可给另一人；重复终止只有一次释放记录；取消后补登已到岗被拒。`server/per_execution_lifecycle_test.go:75` 断言取消后仍为待执行，业务规则变了，届时要先在任务文档记录理由再改 |

取消后才发现员工其实会来：先终止，再从原单重开新修订，重新核准名额和审批，不能把已取消的单恢复。

第 4.3 节末段已按本设计改写，旧文见[审查记录](../../prd/modules/PER-员工与任职-review.md#d5-change)。

<a id="q21"></a>

#### Q21 审批规则查看与提前结束

> **第 14 节已改。** 规则查看和提前结束继续有效，工号改由系统生成，见[工号](#c-number)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 规则查看只返回入职（`directory/personnel_approval_rules.go:29`）。读取时已认可 `revoked_at`（`personnel_approval_read.go:166`），但没有写入它的接口。发布新规则查重叠时不看提前结束（`flow/rule.go:103-121`）。工号必填已实现 |
| 处理方式 | 规则查询返回全部七类，带单据类型、状态和起止。新增“提前结束”，写 `revoked_at` 和原因。查重叠时以原截止和提前结束中较早的为准，结束后即可发布接替规则 |
| 数据库 | 不改库，`hcm_flow_rule.revoked_at` 已有 |
| 流程与状态 | 生效中或未开始的规则可提前结束，时间不得早于当前。结束后不能恢复，只能发布新规则。已送审单据继续用冻结的规则 |
| 权限与脱敏 | 由系统配置人员在平台“固定审批规则”页办理，沿用现有发布权限。不显示单据和员工 |
| 并发和防重 | 按规则版本更新。结束与发布同时发生时按企业锁先后处理 |
| 已有数据与迁移 | 已有规则 `revoked_at` 为空，表现不变。组织规则共用同一判断，要回归 |
| 页面与用例 | 审批待办、人工入职，平台规则页。P17、P25 |
| 验证办法 | 结束后新单不再命中，在办单照常审批；同一时间可发布接替规则；查询能看到七类规则 |

<a id="q23"></a>

#### Q23 人事待办的读取性能

> **第 14 节已改。** 见[列表和工作台](#c-list)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立。每次打开都读取账套全部人事单据、修订、任务和人员别名（`directory/personnel_approval_desk.go:14`），再在内存分页。一张无法解析的单会让整个待办报错（`personnel_approval_read.go:80`） |
| 处理方式 | 先按经办人、指派人和本人可处置的状态从数据库取候选，再用原有授权判断逐条核对。每次查询次数固定。无法解析的单跳过，返回“N 张无法显示”和跟踪号，不悄悄少算 |
| 数据库 | 先不加索引。候选条件可用 `ix_hcm_revision_4`、`ix_hcm_task_2`、`ix_hcm_execution_3`、`ix_hcm_execution_4`。实测不达标再用新迁移补索引 |
| 流程与状态 | 不变 |
| 权限与脱敏 | 候选只会多不会少，最终权限仍由原判断决定 |
| 并发和防重 | 只读 |
| 已有数据与迁移 | 无影响 |
| 页面与用例 | 审批待办。P18、P19、P22 |
| 验证办法 | 用虚构的 1 万张单、50 并发测量，目标 P95 不超过 2 秒；放入一张损坏单，其余照常显示 |

<a id="q25"></a>

#### Q25 显示正在代谁办理

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立。`WorkItem`（协议 `workflow.proto:112-133`）没有委托人。任务表已保存委托人和代理人（`directory/personnel_approval_task.go:47`） |
| 处理方式 | 待办和详情返回“代某人办理”，姓名掩码 |
| 数据库 | 不改库 |
| 流程与状态 | 不变 |
| 权限与脱敏 | 只对代理人、委托人和有权处置该单的人显示 |
| 并发和防重 | 只读 |
| 已有数据与迁移 | 旧任务已有委托编号，可直接显示 |
| 页面与用例 | 审批待办。P17 |
| 验证办法 | 代理人看到委托人掩码姓名，其他人看不到；委托撤销后不再显示待办 |

<a id="q11"></a>

#### Q11 今日到期提示

> **第 14 节已改。** 入职改为自动完成，见[到岗](#c-arrival)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立。没有定时执行程序，只有到期后才出现执行按钮（`directory/personnel_execution_desk.go:44-53`） |
| 处理方式 | **自动执行本批不做。** 待办返回生效日和“今日到期、已逾期”标志，并支持按此筛选 |
| 数据库 | 不改库 |
| 流程与状态 | 不变，仍由原经办人或独立执行人点击 |
| 权限与脱敏 | 同 8.3 通用规则 |
| 并发和防重 | 只读 |
| 已有数据与迁移 | 无影响 |
| 页面与用例 | 审批待办、异动、离职与复聘。P12 |
| 验证办法 | 按账套时区核对到期当天零点前后的标志 |

### 8.6 身份、草稿和导入

<a id="q4"></a>

#### Q4 原人、新人或退回补证

> **第 14 节已改。** 见[重复员工](#c-match)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 部分成立，见 [8.2 更正](#v02-fix)。候选只返回掩码姓名、掩码编号和命中依据，没有关系摘要。命中任何不可见人员时只返回待核和跟踪号 |
| 处理方式 | 经办人提交三种意见之一，由独立人员核准。**新人**写入现有 `distinct-` 依据，并允许列出多个同名候选。**原人**只在核验标识完全一致、仅来源缺永久号时可核准，写入 `same-` 依据。**退回补证**不生成依据，由来源责任人换新版本来源 |
| 数据库 | 新表 `hcm_per_proof`，类别 IDENTITY |
| 流程与状态 | 意见为 `REQUESTED`，核准后入职草稿才能提交。姓名、旧工号或外部号相同但核验标识不同时，不能核准为原人，确为同一人时入职后走合并 |
| 权限与脱敏 | `identity_confirm` 必须覆盖全部候选所在范围，否则只见跟踪号，转有权人员。候选可补显示“在职或离职、门店名称、入职年份”，须在可见范围内，不显示证件标识 |
| 并发和防重 | 意见固定候选的编号和版本。候选变化后意见失效，需要重新提交。办理入职时在企业锁内再核一次 |
| 已有数据与迁移 | 已有的单候选依据格式继续有效。多候选是新增可选键，旧程序会拒绝，不会误放行 |
| 页面与用例 | 身份待核、人工入职。P01、P02 |
| 验证办法 | 同名两人各自建档；提交人自己核准被拒；核准后候选又增加时提交被拒；隐藏候选不泄露数量和门店 |

<a id="q6"></a>

#### Q6 我的草稿、导入批次和导出记录

> **第 14 节已改。** 见[列表](#c-list)和[导入](#c-import)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立。协议没有列表接口。草稿编辑只认入职（`perstore/draft_edit.go:67`）。没有审批规则的单在待办中不显示（`directory/personnel_approval_desk.go:34`）。导入回执缺来源键（`personnel_apply_read.go:112`）。同一来源每次用新请求号都会新建一张单（`personnel_terms.go:132`） |
| 处理方式 | 新增三种本人列表。草稿列表含六类单据和退回待重送，可打开和作废。异动、离职、合并拆分的内容来自已核准依据，不能手改，要改就作废后换依据重建。导入回执补来源键和版本。重复新建时提示已有草稿 |
| 数据库 | 不改库。草稿用 `ix_hcm_revision_4`，批次用 `hcm_per_batch` 已有的本人时间索引 |
| 流程与状态 | 作废沿用现有草稿作废状态，已送审的不能作废 |
| 权限与脱敏 | 只返回本人经办，且当前仍有该店办理权的记录。换绑后不能沿用。姓名掩码 |
| 并发和防重 | 分页使用快照。新建前在企业锁内查本人同来源、同版本的未结草稿，有则返回原单号 |
| 已有数据与迁移 | 旧草稿可直接列出。旧的重复草稿不自动合并，由本人作废 |
| 页面与用例 | 人工入职、异动、离职、合并拆分、导入、导出。P04、P18、P19 |
| 验证办法 | 刷新和重新登录后能找回；他人列表为空；撤权后不再列出；连点两次只有一张草稿 |

<a id="q7"></a>

#### Q7 导入“更新”的范围和清除项

> **第 14 节已改。** 首批没有更新，见[导入](#c-import)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 预检接受合法的清除项（`perfile/validation.go:200`），确认时才拒绝（`directory/personnel_apply_entry.go:69`）。更新只认本人未提交的入职草稿（`personnel_apply_target.go:89`） |
| 处理方式 | 预检时，任何清除项报 `CLEAR`；更新行找不到本人未提交的入职草稿也报错，提示正式资料走异动。确认时原检查保留 |
| 数据库 | 不改库 |
| 流程与状态 | 有问题的组为待核，不能勾选确认 |
| 权限与脱敏 | 找不到、不是本人、已提交使用同一提示，不泄露他人草稿是否存在 |
| 并发和防重 | 预检后草稿被提交的，确认时仍会拦下 |
| 已有数据与迁移 | 模板仍为 PER-1，保留“清除字段”列，已签认模板不失效。以前预检通过的带清除批次仍会在确认时被拒 |
| 页面与用例 | 资料导入。P15、P16 |
| 验证办法 | 空白、零、清除、更新已提交草稿四种行分别预检；同组一行有清除则整组不可选 |

<a id="q18"></a>

#### Q18 新增、更新数量和组定位

> **第 14 节已改。** 见[导入](#c-import)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立。进度只有总数、错误数和合格数（`directory/personnel_import_progress.go:85`）。来源行已保存表名和行号（`personnel_apply_persist.go:99`），组没有可读标识 |
| 处理方式 | 返回新增和更新组数，更新组列出变化的字段名。每组返回工作表、行号和掩码工号 |
| 数据库 | `hcm_per_group` 新增 `staff_mask` |
| 流程与状态 | 不变 |
| 权限与脱敏 | 工号显示末两位，长度不足四位时全部掩码。只列变化字段名，不列前后值 |
| 并发和防重 | 建组时写一次，不再修改 |
| 已有数据与迁移 | 旧组为空，只显示工作表和行号 |
| 页面与用例 | 资料导入。P15、P16、P24 |
| 验证办法 | 同一文件换行顺序后数量不变、行号随文件变化；错误报告不出现完整工号 |

<a id="q17"></a>

#### Q17 入职材料替换与类别

> **第 14 节已改。** 类别改为三类，见[材料](#c-material)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 部分成立。`removed_at` 已有且读取会过滤（`directory/personnel_material_store.go:69-72`），人事没有移除接口。位置键只有格式，没有类别（同文件 `bindFile`） |
| 处理方式 | 上传时必选类别：录用或入职依据、身份核验、资格证明、其他。草稿期可移除或替换。不保存原文件名，页面用“类别加序号”显示。异动、离职、合并拆分按已核准依据办理，首批不另传材料 |
| 数据库 | `hcm_file_ref` 新增 `category` |
| 流程与状态 | 只限草稿。替换在同一事务移除旧件并绑定新件。送审后不可改，退回形成新修订后可改 |
| 权限与脱敏 | 移除沿用 `upload`，看原件仍需 `download`。文件名可能含个人信息，所以不保存 |
| 并发和防重 | 推进草稿版本，同时替换只有一个成功 |
| 已有数据与迁移 | 旧材料类别为空，显示“未分类”。移除只写时间，文件和引用都保留供核查 |
| 页面与用例 | 人工入职、异动、离职、合并拆分。P04 |
| 验证办法 | 替换后审批人只见新件；历史修订仍见当时的材料；送审后移除被拒 |

### 8.7 花名册、异动和离职

<a id="q5"></a>

#### Q5 菜单和办理权限

> **第 14 节已改。** 菜单已换，见[菜单](#c-menu)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立。菜单只有花名册和全貌（`service/personnel_routes.go:13-46`）。能力目录没有异动、离职、合并拆分、审批和备注等动作（`per/authority.go:23,47`）。受对象组限制的授权整行被忽略（`directory/personnel.go:165`） |
| 处理方式 | 按 PRD 6.1 下发新菜单。能力查询补齐动作。受对象组限制的授权返回“部分范围可用”，点击后按对象核权 |
| 数据库 | 不改库 |
| 流程与状态 | 不变 |
| 权限与脱敏 | 只返回本人当前账套的动作和门店，不返回授权来源。审批权随单据变化，以详情为准 |
| 并发和防重 | 只读。撤权后按现有身份版本失效 |
| 已有数据与迁移 | 旧请求头结果不变 |
| 页面与用例 | 除花名册外全部。P11、P17 |
| 验证办法 | 七种职责分别登录核对菜单；旧前端菜单不变；只有一店授权的人看不到他店按钮 |

<a id="q9"></a>

#### Q9 跨期履历与离职范围

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立。同一段期内多次变化只保留最早一片（`directory/personnel_roster_view.go:47`）。全貌沿用列表筛选条件（`personnel_roster.go:168`）。离职只在期间含最后工作日时出现（`personnel_roster_facts.go:81,227-231`） |
| 处理方式 | 全貌增加“全部履历”，按时间返回获权的雇佣、任职、状态、职级和变更单号。同一段的多次变化全部返回。花名册“离职”改为“截至观察日已离职” |
| 数据库 | 不改库 |
| 流程与状态 | 不变 |
| 权限与脱敏 | 履历逐段核权，无权段不显示，也不提示存在。跨店历史仍按段所在门店授权 |
| 并发和防重 | 沿用花名册快照和分页，履历每页最多 100 行 |
| 已有数据与迁移 | 直接读取已有历史 |
| 页面与用例 | 花名册、员工全貌、离职与复聘。P06、P07、P11、P13、P21、P23 |
| 验证办法 | 离职三个月后仍能查到；同段两次晋级都显示；单店店长看不到其他店的段 |

<a id="q13"></a>

#### Q13 名称和选项

> **第 14 节已改。** 找不到名称时改为返回“名称未设置”，见[花名册](#c-roster)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立。公司、用工关系、工作地、工资组、名额只有编号。门店和授权对象已有名称（`scopecatalog/catalog.go:13`），组织和岗位名称也有来源 |
| 处理方式 | 扩展现有授权目录文件，增加受控名称段，按类别给出编号、名称和是否可选。查询时按本人范围返回。找不到名称时显示编号 |
| 数据库 | 不改库。不为名称另建字典表 |
| 流程与状态 | 不变 |
| 权限与脱敏 | 只返回本人可用门店和雇主下的选项，不返回全量清单 |
| 并发和防重 | 只读，沿用目录版本 |
| 已有数据与迁移 | 名称只有当前值，历史记录同时显示编号。旧程序严格拒绝目录里的未知段，所以要先升级程序，再换目录文件 |
| 页面与用例 | 花名册、员工全貌、人工入职、工资预检。P09、P19 |
| 验证办法 | 缺名称时显示编号；他店选项不出现；停用的选项不能新选，旧单仍能显示 |

<a id="q14"></a>

#### Q14 可筛选字段和逐行备注权

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立。含一个无权筛选项时整个查询被拒（`directory/personnel_roster_access.go:60`）。备注可写判断只在保存时进行（`personnel_roster_note.go:34`） |
| 处理方式 | 花名册应答增加可筛选、可排序字段列表。每行增加“可改备注”和不可改原因代码 |
| 数据库 | 不改库 |
| 流程与状态 | 不变 |
| 权限与脱敏 | 筛选字段与可见字段用同一判断。无权筛选仍整次拒绝，防止探测 |
| 并发和防重 | 保存时再核权限和版本，以保存结果为准 |
| 已有数据与迁移 | 无影响 |
| 页面与用例 | 花名册、备注。P10、P11 |
| 验证办法 | 只有尾号权限的人看不到按工号筛选；行标志与实际保存结果一致 |

<a id="q15"></a>

#### Q15 待入职姓名和两种状态

> **第 14 节已改。** 有权的 HR 看全名，见[花名册](#c-roster)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立。待入职只返回键（`directory/personnel_roster_pending.go:94`），没有离职待交接和待核 |
| 处理方式 | 待入职返回掩码姓名，来自核准来源，只取首字。离职已批准未到期显示“离职待交接”。已到期未执行，或状态依据无法核对的显示“待核”。均由现有单据推导 |
| 数据库 | 不改库。新送审单据在内容中多存一个可选的掩码姓名及来源摘要 |
| 流程与状态 | 只影响显示，不改变任职状态 |
| 权限与脱敏 | 需有姓名掩码权限。经办人看本人草稿时同样掩码 |
| 并发和防重 | 随花名册快照计算 |
| 已有数据与迁移 | 旧单没有掩码姓名时显示“未记录”，不改写已冻结内容 |
| 页面与用例 | 花名册、人工入职、离职与复聘。P04、P12、P13 |
| 验证办法 | 离职批准后、最后工作日当天、次日三个时点的显示；旧单不报错 |

<a id="q10"></a>

#### Q10 建草稿前核对目标雇佣

> **第 14 节已改。** 不再比对来源，见[填写](#c-draft)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 目标雇佣由来源依据决定（`directory/personnel_terms_load.go:121`），请求没有带所选雇佣 |
| 处理方式 | 异动、离职和复聘请求增加可选的“所选雇佣号”和“生效日”。建草稿前与依据比对，不一致不建单 |
| 数据库 | 不改库 |
| 流程与状态 | 不变 |
| 权限与脱敏 | 不一致只提示“所选雇佣与依据不符”，不返回依据指向的雇佣 |
| 并发和防重 | 在同一事务比对并建单 |
| 已有数据与迁移 | 旧请求不带该值时按原流程，仍在提交前比对 |
| 页面与用例 | 异动、离职与复聘。P07、P12、P13 |
| 验证办法 | 两份雇佣选错一份时不产生草稿；依据换版后重新比对 |

<a id="q8"></a>

#### Q8 离职预检、原因和交接进度

> **第 14 节已改。** 增加 HR 自加事项，见[离职](#c-exit)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立，范围更大，见 [8.2 更正](#v02-fix)。请求没有原因（协议 `personnel.proto:361`），直接建草稿（`directory/personnel_exit.go:18`）。阻止原因都合并为冲突。显示的是冻结时的交接状态（`personnel_exit.go:50`），交接状态也没有代码更新 |
| 处理方式 | 新增离职预检，逐项返回阻止、未结和不适用。原因存入单据内容。新增交接清单查询和回执登记。考勤、薪酬等模块未接通时，由责任人登记回执编号 |
| 数据库 | 不改库。原因是内容中的新增可选键，旧单摘要不变。`hcm_per_handoff` 的状态、回执和防改触发器已具备 |
| 流程与状态 | 交接 `PENDING → CHECKING → CONFIRMED`，查不清转 `MANUAL`，之后仍可确认。已确认不能改，补差另立一项。未结交接不阻止离职生效 |
| 权限与脱敏 | 原因对经办人、审批人和处置人可见，对其他人不可见。`handoff_confirm` 只能处理本人负责的事项 |
| 并发和防重 | 按交接版本和稳定交接号更新，重复登记返回原结果 |
| 已有数据与迁移 | 已生效离职的交接保持原状态，由责任人补登。不批量改为已确认 |
| 页面与用例 | 离职与复聘、审批待办。P12、P13、P14 |
| 验证办法 | 预检列出借调和未来预约冲突；登记回执后全貌更新；重复回执不产生第二项；非责任人被拒 |

<a id="q16"></a>

#### Q16 支援暂存、承接和接收确认

> **第 14 节已改。** 取消暂存，见[审批](#c-approval)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立。只有调动能单店暂存（`directory/personnel_terms.go:106`）。支援没有两店权限就拒绝（`personnel_secondment_review.go:42`）。承接人须先知道单号（`personnel_transfer_handover.go:33`） |
| 处理方式 | 支援沿用调动的暂存与承接。新增待承接列表。接收确认作为审批的第一个节点，由接收店有权人员办理，第二个节点由独立审批人批准 |
| 数据库 | 不改库。现有规则已支持“复核后批准”两个节点（`directory/workflow_rules.go:37`） |
| 流程与状态 | 暂存单由覆盖两店的经办人承接，形成新修订，旧草稿作废。确认接收后才进入批准 |
| 权限与脱敏 | 待承接列表只对覆盖两店的经办人显示。接收店只见本单支援期间和岗位，不见原店历史和工资 |
| 并发和防重 | 两人同时承接只有一人成功，沿用现有修订版本 |
| 已有数据与迁移 | 在办单继续用原规则。新规则发布后只影响新单 |
| 页面与用例 | 异动、审批待办。P06、P08、P21 |
| 验证办法 | 单店负责人暂存支援后不能提交；接收店未确认时不能批准；承接后原草稿作废 |

<a id="q19"></a>

#### Q19 已生效单据的更正

> **第 14 节已改。** 本项继续有效，另加待离职的改动，见[离职](#c-exit)。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 部分成立，见 [8.2 更正](#v02-fix)。任职段、状态和依据可标记替代，并要求关联原单（`0008_employment.sql:208-231`）。占用表没有替代标记，已释放的占用不能再改，且实际用过的期间永久排他（`0008_employment.sql:116-121,252-270`） |
| 处理方式 | 新增关联更正单，走独立审批。首批建议只做两种：离职日延后、撤销误离职。做法是接着原截止日追加新段和新占用，不改旧事实。其他更正后续再做，见 [D4](#v02-open) |
| 数据库 | 首批不改库。后续更正需改 `hcm_per_seat`：增加 replaced_by、排他约束排除已替代行、调整两个占用函数。因 0008 每次启动都会重装函数，新版本必须在其后重新安装 |
| 流程与状态 | 更正单关联原离职单。生效后雇佣截止日延后或变为长期，中间不能有空档。原离职单仍保留并显示“已更正” |
| 权限与脱敏 | 沿用离职办理和审批授权，经办人与审批人回避。已撤销的账号授权不自动恢复，须重新授予 |
| 并发和防重 | 企业锁内核对原单仍是最新事实、名额没有给别人、没有复聘。任一不符则拒绝 |
| 已有数据与迁移 | 不改旧单。已签发的工资文件不重写，标为来源已变化，差异留 B4 处理 |
| 页面与用例 | 离职与复聘、异动。P13、P14 |
| 验证办法 | 误离职三天后撤销，时间线连续；名额已给他人时拒绝；已有复聘时拒绝；原单和更正单可互查 |

<a id="q20"></a>

#### Q20 工资预检定位到人

> **第 14 节已改。** 移到薪酬模块，本批不做。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立。有一处问题就把全组行都标为不可采用（`directory/personnel_slices_page.go:42`），问题只有类别（同文件 `:111`）。逐行检查时其实知道是哪一行（`personnel_slices_data_row.go:43,65`） |
| 处理方式 | 对获权行返回该行的问题代码。隐藏行只按类别合并提示“有不可见记录需处理”，不给数量 |
| 数据库 | 不改库 |
| 流程与状态 | 仍是有问题就不能签发整组 |
| 权限与脱敏 | 行内问题与该行可见权限一致 |
| 并发和防重 | 行问题纳入预检摘要，签发时重新核对 |
| 已有数据与迁移 | 旧预检结果重新查询即可。已签发文件不变 |
| 页面与用例 | 工资预检。P08、P09、P19、P21、P23 |
| 验证办法 | 一段缺依据时只有该行有问题；隐藏行有问题时不泄露人数 |

<a id="q24"></a>

#### Q24 本人查看资料和原单

> **2026-12-23 的处理方式，2027-01-01 已改。** 用户决定首批开放本人查看基本资料，只读，不含工资和证件，见 [PRD 我的资料](../../prd/modules/PER-员工与任职-prd.md#page-mine)。读取路径：访问令牌取得本人，核对企业、主成员、账号代次和本人绑定，按绑定找到档案，已归并的取保留的一份，再读当前在职的各份工作。不经过账套选择和业务授权，不改库。接口见[本人基本资料](../../endpoints/modules/PER-api-and-sequence.md#本人基本资料)。以下是原文。

| 项目 | 说明 |
| --- | --- |
| 现状与依据 | 成立，没有页面和接口 |
| 处理方式 | **本批不做**，按建议另行立项 |
| 数据库 | 不改库 |
| 流程与状态 | 不变 |
| 权限与脱敏 | 不变 |
| 并发和防重 | 不变 |
| 已有数据与迁移 | 无影响 |
| 页面与用例 | 无。P 编号没有单列本人查看场景 |
| 验证办法 | 不适用 |

## 9. 对计划 136699 的取舍（v0.2，已通过）

> **第 14 节已改。** 凡涉及 `hcm_per_proof` 和依据登记的取舍不再适用，见[逐类判断](#v03-proof)。

`feat/PER-backend-onboard-gap` 的计划 136699 是未获批草稿，只供参考。

| 内容 | 处理 | 理由 |
| --- | --- | --- |
| 作废标记、保留原名重建约束、只改两个读取点 | 采用 | 核对源码后成立，改动最小 |
| `hcm_per_proof` 只存名额和到岗 | 采用并扩大到七类 | Q3、Q4 同样需要“一人提请、另一人核对”，不必再建表 |
| 各阶段作废规则 | 采用，另加“取消后到岗依据不可作废” | 否则取消后换成已到岗，单据会卡在既不能恢复也不能终止的状态 |
| 取消后直接受阻 | 采用 | 与已定的 Q12 一致 |
| 单据详情、检查项、审批材料单独授权 | 采用并扩到全部单据 | 原计划只支持入职，PRD v0.4 各类单据都要看 |
| 待办候选查询和损坏单计数 | 采用 | 与 Q23 一致 |
| 责任资料用 `PLAT_PER_BASIS_FILE` 文件 | 不采用，改为 DUTY 登记 | 单独文件没有双人核对和作废记录，与 Q3 的决定不符 |
| 名额由谁核准后回避审批 | 采用 | 名额核准与审批保持独立 |
| 导入式登记、运维脚本写库 | 不采用 | 首批数量不需要；直接写库没有审计 |
| 备注由单独授权显示给审批人 | 不采用 | 首批直接不提供，减少误授 |
| 未覆盖的名称、材料替换、离职、导入、更正 | 本设计补齐 | 原计划范围只有入职 |

<a id="v02-order"></a>

## 10. 上线先后（v0.2，已通过）

> **第 14 节已改。** 见[14.9](#v03)。

只说明依赖关系，不是开发计划。

| 页面 | 上线前必须补好 | 可以后补 |
| --- | --- | --- |
| 公共 | 迁移 0011 与两个读取点一起上线；Q5 菜单和能力 | Q13 名称，之前显示编号 |
| 花名册 | Q14 可筛选字段 | Q9 离职范围、Q15 姓名和状态 |
| 员工全貌 | Q9 跨期履历。未补时页面写明限制 | Q1 单据详情 |
| 备注 | Q14 逐行权限。未补时只读 | 无 |
| 依据登记（新增） | Q2、Q3 | 来源登记页面，另立计划 |
| 身份待核 | Q3 | Q4。未补时只显示结果和跟踪号 |
| 人工入职 | Q2、Q3、Q6 我的草稿 | Q17、Q4、Q15 |
| 审批待办 | Q1、Q2、Q12、Q21 规则查看、Q23，且 D1 已确认 | Q25、Q11 到期标志、Q21 提前结束 |
| 异动 | Q3、Q6、Q10、审批待办 | Q16、Q9 |
| 离职与复聘 | Q3、Q8、Q10、审批待办 | Q19、Q9 |
| 合并与拆分 | Q3、Q6、审批待办 | 无 |
| 资料导入 | Q3、Q7 | Q6 我的批次、Q18 |
| 工资预检、导出 | 无 | Q20、Q13、Q6 我的导出记录 |

顺序建议：公共 → 依据登记 → 人工入职与审批待办一起 → 异动、离职 → 合并拆分、导入 → 其余。花名册可与公共同时上线。

依赖外部准备：首批来源和规则清单、责任资料、名称目录、新授权。任一缺失时，对应页面能打开，但不能办理。

## 11. 对需求和用例的影响（v0.2，已通过）

| 需求 | 涉及缺口 | 影响 |
| --- | --- | --- |
| PER-01 | Q3、Q4、Q18 | 编号规则和计数器有受控装载。永久号规则不变 |
| PER-02 | Q1、Q3、Q4 | 三种核对意见须独立核准。合并拆分规则不变 |
| PER-03 | Q9、Q13、Q16、Q19 | 支援可暂存和确认接收。任职约束不变 |
| PER-04 | Q5、Q9、Q13、Q14、Q15、Q20 | 增加状态、名称和定位。计数口径不变 |
| PER-05 | Q1、Q9、Q14 | 可看全部履历，备注逐行提示 |
| PER-06 | Q1、Q2、Q3、Q6、Q12、Q17、Q21、Q23、Q25 | 增加名额和到岗登记，未到岗可提前释放 |
| PER-07 | Q1、Q3、Q6、Q10、Q11、Q16 | 建单前核对雇佣，显示调整前后 |
| PER-08 | Q1、Q3、Q8、Q10、Q19 | 增加预检、原因、交接回执和两种更正 |
| PER-09 | Q3、Q6、Q7、Q18 | 首批不受理清除，更新只限未提交草稿 |

| 用例 | 相关缺口 | 影响 |
| --- | --- | --- |
| P01、P02 | Q1、Q3、Q4 | 须先装载来源。加验意见提交人不能自己核准 |
| P03 | Q2 | 只增加前置登记，结果不变 |
| P04 | Q1、Q2、Q6、Q15、Q17 | 加验名额和到岗由规定人员登记，重复新建不产生第二张草稿 |
| P05 | Q1、Q2、Q3、Q12、Q23 | 核准名额不等于占用，最后名额仍只有一人成功 |
| P06、P07、P08 | Q3、Q9、Q10、Q16、Q20 | 支援加验接收确认。份额规则不变 |
| P09 | Q13、Q20 | 加验名称与编号对应、问题能定位 |
| P10、P11 | Q1、Q5、Q9、Q14 | 加验逐行备注标志和履历授权 |
| P12、P13、P14 | Q3、Q8、Q10、Q11、Q15、Q19 | 加验预检、交接回执、今日到期和更正 |
| P15 | Q7、Q18 | 清除项由可预检改为预检报错，**通过条件改变** |
| P16、P24 | Q3、Q7、Q18 | 加验新增、更新数量和行号 |
| P17 | Q1、Q2、Q3、Q4、Q5、Q21、Q25 | 自然人回避扩到登记、装载和身份核准 |
| P18、P19 | Q6、Q13、Q20、Q23 | 加验人事待办的负载，以及草稿、批次找回 |
| P20 | Q3 | 只增加前置装载，结果不变 |
| P21、P23 | Q3、Q9、Q16、Q20 | 加验履历边界。计算规则不变 |
| P22 | Q1、Q8、Q12、Q23 | 加验取消后不能恢复 |
| P25 | Q2、Q3、Q12、Q21 | 释放时点由到岗日提前到独立终止时，**通过条件改变**，仍只释放一次 |

<a id="v02-open"></a>

## 12. 已定事项（v0.2，已通过）

> **第 14 节已改。** D2 的名额和来源分工改变；D3、D4 继续有效，D4 另加待离职的改动；D1 增加身份证原件权限。新旧对照见[审查记录](../../prd/modules/PER-员工与任职-review.md#v07-change)。

用户 2026-12-23 确认五条都按建议办理。

| 编号 | 事项（**已定**） | 决定 | 送审时说明的不同意影响 |
| --- | --- | --- | --- |
| D1 已定 | 审批人能看哪些内容 | 按 [Q1 字段表](#q1-fields)：姓名掩码，可看岗位、工作地、工资组、名额、异动前后和材料清单；材料原件单独授权；不给看备注、证件、银行卡、工资 | 审批页面不能上线 |
| D2 已定 | 登记和核对怎么分工 | 名额由负责编制的人核准；到岗由本店 HR 确认，可以是核准名额的同一人；登记未到岗的人不能自己终止释放；来源由系统配置人员装载，由懂该业务的 HR 核对 | 小门店人手不足时可能要放宽，须指明哪一条 |
| D3 已定 | 支援和跨店调动的接收确认怎么做 | 作为审批第一步，由接收店负责人确认，再由独立审批人批准 | 改为只由覆盖两店的经办人承接，接收店没有单独确认记录 |
| D4 已定 | 写错的离职、入职，首批能更正哪些 | 首批只做“离职日延后”和“撤销误离职”。离职日提前、入职日更正和误入职放到后续，需要改占用表，还会影响已发工资 | 若首批全做，要增加 `hcm_per_seat` 改动和工资补差规则 |
| D5 已定 | 是否同意[审查记录](../../prd/modules/PER-员工与任职-review.md#v04-conflict)中 7 条原文修订 | 同意，已改写，见[旧文与新文](../../prd/modules/PER-员工与任职-review.md#d5-change) | 原文与已定事项继续不一致 |

以下可由已通过规则推出，不再询问：自然人回避、同一授权覆盖全部条件、取消后不能恢复、已送审单据沿用旧规则、旧数据不回填、更正不自动恢复账号授权。

## 13. 验证与未核实内容（v0.2，已通过）

除各项验证办法外，迁移 0011 须在隔离 PostgreSQL 验证：空库安装、已有 0010 的库升级、连续执行两次、约束同名重建后 0007 再次执行、作废后同日重登、中途失败整体回滚、出现作废记录后旧程序启动的表现。

尚未核实：

- 没有实测人事待办耗时，也没有执行计划，Q23 是否要加索引未定。
- 没有查看任何真实环境的 `hcm_per_policy`、计数器和在办取消单数据，数量和内容未知。
- Q19 首批“不改库”来自阅读约束，没有在数据库试跑追加新段和新占用。
- 未到岗依据能否省去责任资料没有逐键核对。若现有核对要求完整内容，未到岗登记也要带齐责任资料。
- `perstore` 的工资依据成本部分、`flowstore` 和 `personnel_slices_data_checks.go` 没有逐行读完。
- 接口字段和时序属于下一阶段，本设计只写到用途。

<a id="v03"></a>

## 14. 按新页面修订的后端设计（v0.4，待评审）

**2026-12-23 · 待评审，不含开发计划批准。** 依据是 `bf21dee` 中 PRD v0.8 第 6 节和用户当天通过的[第二版线稿范围](../../prd/modules/PER-员工与任职-review.md#v07)。另有[当时待审的修订](../../prd/modules/PER-员工与任职-review.md#v08)。只读了源码，没有写代码、迁移或接口，也没有运行服务。标“待用户决定”的，是 PRD 6.14 第 4 至 8 条，先按建议写。

第 8 至 13 节是 v0.2 的原文，留作记录。和本节不同的地方，以本节为准。源码路径没有另写时，以 `src/backend/app/admin/service/internal/` 为起点。“听力筛查”指只读参考项目 hearing-screening，它的路径以 `screening/src/backend/app/admin/service/internal/` 为起点。`api/` 和 `pkg/` 开头的路径，两边都以 `src/backend/` 为起点；`cmd/` 以 `app/admin/service/` 为起点。

### 14.1 结论

- **审批、执行、占用、花名册的核心规则保留。** 要改的主要是资料从哪里来、审批走几步、到岗后怎么接着办。
- **`hcm_per_proof` 不建。** 它要保存的七类内容里，编制、来源、异动离职依据三类不再需要单独登记；现场确认和同名核对改用两张小表，规则和算薪资料在 `hcm_per_policy` 上加状态。理由见 [14.4](#v03-proof)。
- **新增 5 张表，6 张已有表加列，重建 3 处约束。** 全部放在新迁移 `0011`，不改 0002 至 0010 的文件。清单见 [14.5](#v03-db)。
- **证件号和手机号加密保存。** 全库目前没有加密，这是新增能力。没有配置密钥，或密钥和库里的校验值不一致时，录入和查看都停办，不退回明文。
- **终止办理不能直接用现有动作**，要改共用的 `flow/execution.go`，只对人事放开。组织单据规则不变。
- 新增和要改的功能按听力筛查的分层写，已完成且不用改的保留原样。做法见 [14.3](#v03-style)。

技术词和页面说法的对应：

| 设计用词 | 页面说法 |
| --- | --- |
| 任职段 `hcm_per_segment` | 岗位变动记录里的一行 |
| 雇佣 `hcm_per_employment` | 在一家公司的一次任职，从入职到离职 |
| 名额、占用 `hcm_per_seat` | 编制；预占是“先占住”，实占是“已经占用” |
| 原单 `hcm_case`、修订 `hcm_revision` | 一张单据、它的每次提交 |
| 执行指令 `hcm_execution` | 审批通过后的“正式入职、确认生效、确认离职” |
| 受阻 BLOCKED | 卡住 |

### 14.2 和 v0.2 的差别

| 原编号 | v0.2 做法 | 现在的做法 | 见 |
| --- | --- | --- | --- |
| Q1 | 审批人看单据详情 | 保留，字段按新 PRD 补部门、试用期、编制情况 | [详情](#c-detail) |
| Q2 | 提交前单独登记、核准名额；到岗另行登记 | 提交时先占，核准编制成为审批的一步；到岗确认随单据办理 | [编制](#c-seat)、[到岗](#c-arrival) |
| Q3 | 人员、异动、离职来源由配置人员装载并核对 | HR 直接填写。只有规则和算薪资料仍需两人 | [填写](#c-draft)、[proof 判断](#v03-proof) |
| Q4 | 经办人先提意见，另一人核准，只支持一个同名 | 另一位 HR 直接判断，逐个同名核对 | [重复员工](#c-match) |
| Q5 | 按菜单和能力下发 | 做法保留，菜单换成新的 | [菜单](#c-menu) |
| Q6 | 我的草稿、我的批次、我的导出 | 改为按门店授权的三个列表；批次只找回没办完的一批；导出记录保留 | [列表](#c-list)、[导入](#c-import)、[导出](#c-export) |
| Q7 | 更新只限未提交草稿 | 首批没有更新，只办新员工 | [导入](#c-import) |
| Q8 | 离职原因、交接回执 | 保留，增加 HR 自己加的事项 | [离职](#c-exit) |
| Q9 | 跨期履历 | 保留，增加变动类型和经办人 | [花名册](#c-roster) |
| Q10 | 建草稿前比对来源与雇佣 | 不再比对来源，改为先选员工再填写 | [填写](#c-draft) |
| Q11 | 今天到期只提示，由人点执行 | 入职在到岗确认后自动完成。异动、离职不变 | [到岗](#c-arrival) |
| Q12 | 登记、经办人取消、独立人员终止三步 | 登记、第二人确认两步，第二人可以是经办人 | [到岗](#c-arrival) |
| Q13 | 返回中文名称，找不到显示编号 | 找不到返回“名称未设置” | [花名册](#c-roster) |
| Q14 | 返回可用条件和备注权限 | 保留，增加岗位条件和姓名工号合并查询 | [花名册](#c-roster) |
| Q15 | 待入职只显示姓名首字 | 有权的 HR 看全名 | [花名册](#c-roster) |
| Q16 | 支援可先存单等承接 | 不做先存单。接收店确认是审批第一步 | [审批](#c-approval) |
| Q17 | 四个材料类别，可替换 | 五个类别，身份证两面必交，可替换 | [材料](#c-material) |
| Q18 | 组加打码工号，返回新增和更新数 | 一人一行后不需要打码工号这一列 | [导入](#c-import) |
| Q19 | 已离职的延后、撤销 | 保留，再加待离职的改日期、取消 | [离职](#c-exit) |
| Q20 | 工资预检定位到人 | 移到薪酬模块，本批不做 | 无 |
| Q21 | 规则查看、提前结束；工号必填 | 规则改动保留；工号由系统生成 | [审批](#c-approval)、[工号](#c-number) |
| Q22 | 默认日期由页面处理 | 不变 | 无 |
| Q23 | 单列人事待办 | 我的待办、我发起的、我已办理三个读取口 | [列表](#c-list) |
| Q24 | 本人查看不做 | 当时不变，2027-01-01 改为首批只读 | [Q24](#q24) |
| Q25 | 显示代谁办理 | 不变 | [详情](#c-detail) |

<a id="v03-style"></a>

### 14.3 新代码怎么写

原则（用户已定的方式 A）：新增和要改的部分照听力筛查写，已完成且不用改的不重写。

| 层 | 照听力筛查的哪种写法 | 本模块放在哪里 | 与参考不同的地方 |
| --- | --- | --- | --- |
| 协议 | 领域消息在 `api/protos/{域}`，后台接口在 `api/protos/admin/service/v1/i_*.proto` | 领域消息在 `api/protos/hcm/service/v1`，后台接口另起 `i_personnel_*.proto`。现有 `i_enterprise_personnel.proto` 的 40 个接口不改路径 | 无 |
| 服务层 | `service/dat_subject_service.go`：收请求、校验、调数据访问层、转换返回值 | `service/per_*_service.go` | 参考在方法首行打印完整请求。**本模块不能照抄**，请求里有证件号和手机号，只记动作、单据编号、内容摘要和结果。与项目规则的冲突见[下文](#c-logrule) |
| 数据访问层 | `data/*_repo.go`，一类数据一个文件，服务层不直接拼查询 | 新建 `data/per_*_repo.go`。目前 `data/` 下只有 `ent` 和 `migrations` | 返回领域对象，不把加密列带出本层 |
| 事务 | `data/tx.go` 的 `WithTx`、`toConflictOr500` | 新建 `data/per_tx.go`，在 `WithTx` 里先取锁，再执行 | 锁的顺序是：账号 → 企业授权锁 `hcm_tenant_guard` → 业务行。人事写入现在用的就是这把锁（`roles/roles.go:285-296`、`perstore/confirm.go:24`、`0009:233`）。**不能照 `directory/command.go:81`**，那里锁的是平台企业表，用错会和旧代码互不排队 |
| 登录、权限、日志 | `server/rest_server.go` 的 `NewRestMiddleware`：请求日志 → 审计 → 登录 → 权限，配免登录名单 | 新建 `server/personnel_middleware.go`，只匹配新增的人事接口 | 现在 `server/http.go:52` 只有异常恢复。旧接口继续在服务内逐个检查（`service/personnel.go`、`service/personnel_approval.go`），本批不搬。中间件只判断“能不能进这个功能”，**门店、单据、自然人回避仍由服务层判断** |
| 打码和看原文 | `service/dat_subject_service.go`：列表和详情默认打码，看原文走单独路由并写 `data/data_access_audit_log_repo.go` | 单独接口、单独动作、单独记录表 | 参考的记录失败只告警。**本模块记录写不成就不返回** |
| 加密 | `pkg/crypto/aes_gcm.go`，AES-256-GCM | 新建 `pkg/crypto/field_cipher.go` | 参考没有密钥版本，用户凭据处还有默认密钥。本模块加密钥版本和用途绑定，**没有默认密钥** |

纯规则（日期、比对、编制计算、审批步骤）仍放在 `per/`、`flow/`，不碰数据库。每个方法不超过 20 行，循环里不逐条查库，先写失败测试。

<a id="c-logrule"></a>

#### 与项目规则的冲突（待批准）

`.harness/constraints/GLOBAL.md:51-56` 要求每个入口打印完整请求参数的 JSON，加密内容要打印加解密前的原文。人事接口照做，就会把证件号和手机号写进日志，违反 PRD 5.2 和 P26。

建议的例外，**待批准，批准前不开发人事接口，也不改 `.harness/`**：

- 范围：`hcm.service.v1` 里的人事接口和 `pkg/crypto/field_cipher.go`。其他接口仍按原规则。
- 替代做法：打印跟踪号、动作、单据编号、内容摘要、已填字段的名称和结果，不打印字段的值，不打印加解密前后的内容。
- 检查办法：P26 在日志里搜索测试号码，搜到就不通过。

#### 逐项去向

| 功能 | 处理 | 现有代码 | 新增或修改 |
| --- | --- | --- | --- |
| 审批状态变化 | 修改 | `flow/decision.go`、`flow/resolve.go`、`flow/replay.go` | 人事步骤允许多人待办、先处理的算；员工本人回避。组织单据不变，见 [c-approval](#c-approval) |
| 执行状态变化 | 修改 | `flow/execution.go`、`directory/personnel_execution*.go` | 人事单据可凭有权处理人的原因终止，见 [c-stuck](#c-stuck)。组织单据不变 |
| 占用互斥与释放 | 修改 | `data/migrations/0008_employment.sql`、`perstore/approval_seat.go` | 互斥和释放沿用，新增可用编制计算。现在全仓没有余量计算 |
| 入职写库 | 修改 | `directory/personnel_onboard*.go`、`perstore/onboard_*.go` | 资料改从单据内容取，执行时取工号 |
| 异动写库 | 修改 | `directory/personnel_terms*.go`、`personnel_transfer*.go`、`personnel_secondment*.go` | `TermProof` 改由单据内容生成，写库部分保留 |
| 离职写库 | 修改 | `directory/personnel_exit*.go`、`perstore/exit_items.go` | 同上 |
| 合并、拆分写库 | 修改 | `directory/personnel_resolution*.go`、`perstore/resolution_*.go` | 同上，影响核对保留 |
| 花名册读取 | 修改 | `directory/personnel_roster*.go` | 加条件、字段和页签，见 [c-roster](#c-roster) |
| 材料保存 | 修改 | `perstore/material.go`、`directory/personnel_material*.go` | 加类别、替换、加密 |
| 导入 | 修改 | `perfile/`、`directory/personnel_import*.go`、`personnel_apply*.go` | 新模板，确认后只建草稿 |
| 导出 | 保留 | `directory/personnel_export*.go` | 加打码手机号 |
| 工资预检、分段清单 | 保留不动 | `directory/personnel_slices*.go`、`perstore/payroll_basis*.go` | 本批不开入口 |
| 旧的写入接口 | 停用 | 见[40 个旧接口逐个去向](#c-oldapi) | 接口保留，新程序一律返回“已停用”，防止绕过必填、身份证和新的审批步骤。旧单仍可读 |
| 单据列表、同名核对、到岗登记、加密、查看记录、规则核对 | 新增 | 无 | 按上表分层 |

<a id="c-oldapi"></a>

#### 40 个旧接口逐个去向

来自 `i_enterprise_personnel.proto`。停用的接口路径保留，返回“已停用”，不写任何数据。

| 接口 | 去向 | 说明 |
| --- | --- | --- |
| CreatePersonnelDraft、SavePersonnelDraft、PreviewPersonnelDraft | 停用 | 改用新单据接口。否则能绕过必填、身份证和三步审批 |
| ReadPersonnelDraft、VoidPersonnelDraft | 修改 | 只用于旧草稿的查看和删除 |
| CreatePersonnelTerm、CreatePersonnelTransfer、CreatePersonnelSecondment、CreatePersonnelExit、CreatePersonnelResolution | 停用 | 来源式新建 |
| PublishPersonnelHistoryRule、PublishPersonnelResolutionRule、PublishPersonnelExitRule、PublishPersonnelSecondmentRule、PublishPersonnelTransferRule、PublishPersonnelTermRule、PublishPersonnelRule | 停用 | 七个发布接口按一到两步校验（`directory/workflow_rules.go:37-54`），一发布就生效。改用配置命令，两人核对后启用 |
| PersonnelRules | 修改 | 返回全部类型和核对状态 |
| PreviewPersonnelApproval | 修改 | 只读。按新步骤返回各步有没有人能办 |
| ChangePersonnelApproval | 修改 | 同意、退回、撤回、换人、终止共用。按步骤核权；新单据不再接受 REOPEN |
| PersonnelApprovalDesk | 修改 | 只给旧前端用，新页面用新的三个读取口。旧前端删除后停用 |
| UploadPersonnelMaterial、DownloadPersonnelMaterial | 修改 | 加类别、加密和原件权限 |
| MatchPersonnel | 停用 | 换成新的重复检查，返回内容不同 |
| PendingPersonnel | 停用 | 换成同名核对读取口 |
| PersonnelImportGroups、PersonnelImportSelect | 修改 | 用于新模板。旧批次只读 |
| PersonnelImportConfirm | 修改 | 只接受新模板，建草稿；来源式旧批次返回“已停用” |
| PersonnelImportTemplate | 修改 | 只发新模板 |
| UploadPersonnelImport | 修改 | 只收新模板，暂存加密 |
| PersonnelImportProgress、PersonnelImportReport | 修改 | 问题写到行、列和改法 |
| PersonnelRoster、PersonnelDetail | 修改 | 加条件、页签和字段，旧返回不变 |
| SavePersonnelNote | 保留 | |
| PersonnelCapabilities | 修改 | 旧请求头返回不变，新请求头返回新菜单 |
| CreatePersonnelExport、PersonnelExportProgress、DownloadPersonnelExport | 修改 | 加打码手机号等列，其余沿用 |
| PersonnelPayrollPreview | 保留 | 没有页面入口，留给薪酬模块 |

合计：保留 2 个，修改 21 个，停用 17 个。

<a id="v03-proof"></a>

### 14.4 hcm_per_proof 是否还需要

结论：**不建**。逐类判断如下。

| v0.2 类别 | 还需要吗 | 理由和替代 |
| --- | --- | --- |
| SEAT 名额占用 | 不需要 | 核准编制已经是审批的一步。谁核准、何时、什么意见，`hcm_task` 和 `hcm_event` 都有 |
| ARRIVAL 到岗或未到岗 | 不需要这种形式 | 它是对一张单据的动作，不是一份可反复引用的依据。改记 `hcm_per_confirm` |
| SOURCE 人员来源 | 不需要 | HR 直接填写。填写内容冻结在单据的提交快照里，由审批把关 |
| BASIS 异动、离职、合并依据 | 不需要，锁定期除外 | 同上。锁定期资料归入下面的规则核对 |
| IDENTITY 身份核对意见 | 不需要这种形式 | 改为一位同名员工一条核对记录，用 `hcm_per_name_check` |
| MATCH、NUMBER、TEMPLATE 规则 | 需要两人核对 | 用户要求规则由一人准备、另一人核对。在 `hcm_per_policy` 上加状态、准备人和核对人。业务读取只有两处（`perstore/source.go:61`、`directory/personnel_apply_proof.go:21`），加上“已核对”条件就读不到没核对的内容 |
| DUTY 算薪资料 | 需要两人核对 | 同上。入职执行仍要这些资料（`directory/personnel_onboard_coverage.go`），HR 不填 |

v0.3 拟建的 `hcm_per_config` **取消**。它和 `hcm_per_policy` 内容重复，核对后还要抄一份，两处可能不一致。改成在原表加列后少一张表，代价是旧程序不认识新状态，见 [14.5](#v03-db) 的回退说明。

随之重新判断 v0.2 的其他改动：

| v0.2 改动 | 结论 | 理由 |
| --- | --- | --- |
| `hcm_per_policy.voided_at` 和重建 `ex_per_policy_period` | 改为状态列 | 现约束要求期间不重叠且至少一天，当天无法更正。改为只对 CONFIRMED 的行互斥。**以 `state` 为准**，`voided_at` 只记作废时间 |
| 两个读取点加“未作废” | 改为“状态为 CONFIRMED” | `perstore/source.go:61` 和 `directory/personnel_apply_proof.go:21`。后者随来源式导入停用，但旧批次仍会读 |
| `hcm_per_group.staff_mask` | 取消 | 模板里没有工号，一人一行，行号就能定位 |
| `hcm_file_ref.category` | 保留，值改变 | 五个值，见 [c-material](#c-material) |
| 7 个新权限动作 | 重定 | 见 [14.6](#v03-auth) |

<a id="v03-db"></a>

### 14.5 数据库改动清单

列组和类型标记沿用 [3.1 约定](#31-约定)。

#### 新增 5 张表

| 表与公共列 | 做什么、专有列 | 约束和索引 |
| --- | --- | --- |
| hcm_per_secret · T | 加密保存的证件号和手机号，以及密钥校验值。uid K 随机编号，item S 为 PHONE、ID_NO 或 KEY_CHECK，doc_type S? 证件类型，origin_book_id I?，case_id I? 单据，batch_id I? 导入批次，command_id I? 直接改手机号的那次操作，person_id I? 正式员工，key_version N 密钥版本，cipher bytea? 密文，mask K? 打码值，match_key K? 比对值，match_version N?，created_by P，replaced_by I? 新行，purged_at Z? 清除时间 | U(uid)。PHONE 和 ID_NO 的 case_id、batch_id、command_id 至少一项有值，外键 case_id → hcm_case。KEY_CHECK 不关联单据和人，U(item,doc_type,key_version) 限 KEY_CHECK，doc_type 写 CIPHER 或 MATCH。person_id → person。I索(person_id,item)，I索(case_id)，I索(match_key) 限 ID_NO。case_id、person_id 与 replaced_by 各只能由空改为有值一次；密文、打码值和比对值只能随 purged_at 一起清空；其余列不能改，不能删行 |
| hcm_per_view_log · B | 谁看了谁的完整号码或身份证原件。actor_member P，binding_id I，item S 为 PHONE、ID_NO 或 ID_FILE，secret_id I?，file_ref_id I?，person_id I?，case_id I?，source S 从哪个页面看，request_key K | secret_id 与 file_ref_id 恰有一项。I索(person_id,id)，I索(actor_member,id)。只能新增 |
| hcm_per_name_check · B V | 同名核对，一位同名员工一行。case_id I，revision_id I，candidate_id I 对方人员，basis_digest H 核对时的姓名、证件和候选摘要，state S 为 REQUESTED、DIFFERENT、SAME 或 EXPIRED，maker_key K 经办人，checker_member P?，checker_binding I?，checker_key K?，note varchar(500)?，decided_at Z? | U(revision_id,candidate_id,basis_digest)。maker_key 不等于 checker_key。DIFFERENT 和 SAME 必须有核对人、说明和时间。I索(state,id) |
| hcm_per_confirm · B V | 单据的现场确认和两人取消。case_id I，revision_id I，execution_id I，kind S 为 ARRIVED 已到岗、ABSENT 未到岗、CANCEL 取消待生效的异动，actual_day date?，reason varchar(500)?，state S 为 REGISTERED、CONFIRMED 或 RETURNED，maker_member P、maker_binding I、maker_key K，second_member P?、second_binding I?、second_key K?，second_reason varchar(500)?，decided_at Z? | U(execution_id) 限 REGISTERED、CONFIRMED。ARRIVED 直接为 CONFIRMED，不要第二人。ABSENT 和 CANCEL 必须写原因，确认时要有第二人且与 maker_key 不同。RETURNED 后可重新登记 |
| hcm_per_docket · B V | 列表用的单据索引，一张单据一行。case_id I，root_case_id I 最初的单据，kind S，person_id I?，display_name varchar(120)，employer_key K，org_id P 门店，other_org_id P? 另一家门店，position_key K，employ_type S?，effective_on date?，reason_code S? 离职原因，owner_member P，revision_id I 当前修订，open_key varchar(128)? 在办键 | U(case_id)。**U(open_key) 限非空**，挡住同一件事同时有两张在办的单，见 [c-draft](#c-draft)。I索(kind,org_id,id)，I索(kind,other_org_id,id)，I索(root_case_id,id)，I索(person_id,id)。和单据在同一事务里写，**不保存办理进度**，进度由单据和执行状态算出，避免两处不一致 |

#### 6 张已有表加列

| 表 | 加什么 | 说明 |
| --- | --- | --- |
| hcm_per_segment | department_id P? 部门；seat_exempt boolean 默认 false 不占用编制；seat_note varchar(500)? 不占用原因 | seat_exempt 与 seat_note 同时有或同时没有。department_id 逻辑引用 sys_org_units。旧行部门为空，读取时按现有上级组织推出 |
| hcm_per_term | planned_until date? 试用期预计结束后的第一天 | 只有 STATUS 轴且值为 PROBATION 的行能填，并且要晚于 valid_from。和现有日期一样存后一天，显示时减一天 |
| hcm_file_ref | category S? 材料类别，seq N? 同类序号 | 值域 ID_FRONT、ID_BACK、ID_BOTH、ENTRY_FORM、OTHER。组织单据留空 |
| hcm_per_employment | hired_on date? 真实入职日期 | 只有启用时录入的在职员工填，不晚于 valid_from。为空时入职日期就是 valid_from |
| hcm_per_policy | state S 默认 CONFIRMED，值域 REQUESTED、CONFIRMED、DECLINED、VOIDED；maker_member P?、maker_key K?；checker_member P?、checker_key K?；reason varchar(500)?；decided_at Z?；voided_at Z? | 旧行按默认值视为已核对。新行必须有准备人；CONFIRMED 还要有核对人，且两人不同。同一 kind、policy_key 只能有一行 REQUESTED。加触发器：内容写入后不能改，状态只能 REQUESTED → CONFIRMED 或 DECLINED、CONFIRMED → VOIDED |
| hcm_per_handoff | item_name varchar(120)? 事项名称，note varchar(500)? 完成情况，confirmed_by P? 填写人 | 增加类别 CUSTOM，表示 HR 自己加的事项。CUSTOM 必须有名称 |

规则和资料存成哪一类（不扩 `kind` 取值，`0007:18` 只允许 NUMBER、MATCH、TEMPLATE、APPROVAL）：

| 内容 | kind | policy_key |
| --- | --- | --- |
| 工号规则、内部人员编号规则 | NUMBER | `staff-no-<公司>`、`person-no-<企业>` |
| 查重规则、导入模板 | MATCH、TEMPLATE | 沿用现在的写法 |
| 审批规则 | 原审批规则表，不在本表 | 启用前先在本表存 APPROVAL 类、前缀 `flow-` 的待核对内容，核对通过时由服务端写入原规则表 |
| 算薪资料 | APPROVAL | `duty-<公司>-<门店>-<工资组>` |
| 锁定期、启用日期 | APPROVAL | `period-lock-<公司>-<账套>`、`go-live-<公司>` |

`approval_ref` 现在必填，填核对记录的编号。REQUESTED 时先填准备记录的编号。

#### 重建 3 处约束

都在同一事务里先删后建，保留原名，并在建之前检查已有数据。

| 约束 | 现在 | 改为 |
| --- | --- | --- |
| `ex_per_policy_period` | 同一规则的有效期不能重叠 | 只对 `state='CONFIRMED'` 的行生效 |
| `ck_hcm_task_check` | OPEN 的任务必须有应办人、实办人和绑定 | 这三列可以同时为空，表示多人待办。只要有一列有值，就必须三列都有。处理完成（APPROVED、RETURNED）的必须有实际处理人。组织单据由服务端保证仍然三列都有 |
| `ck_per_term` | axis 为 STATUS、GRADE、PAY_BASIS | 增加 RELATION，值限 FULL_TIME、PART_TIME、INTERN、LABOR 及旧数据已有的取值 |

重建的写法沿用 [8.4](#proof-table) 中“迁移 0011 的写法”第 2 至 5 条。`ck_hcm_task_check` 在 0003 里，和组织单据共用，要跑组织的全部审批回归。

#### 不改的表

- `hcm_per_seat`：不加列。单位编号由系统分配，见 [c-seat](#c-seat)。v0.2 所说后续更正要加的 `replaced_by` 仍不做。
- `hcm_per_claim`、`hcm_per_effect`：每张单用自己的键，表结构不变，见 [c-draft](#c-draft)。
- `hcm_per_identifier`：证件比对值放入现有 VERIFIED 行，命名空间写成“证件类型 + @h1”，和外部来源的旧标识分开；工号放入现有 STAFF 行。
- `hcm_per_counter`：`check_per_series` 不许倒退和改名，但允许换规则编号，够用。
- `hcm_case`、`hcm_revision`、`hcm_execution`、`hcm_command`、`hcm_event`：不改。改日期和取消用已有的 `correction_of_id` 关联。`hcm_task` 不加列，只重建上面那条约束。

#### 迁移 0011 的写法

1. 文件拟名 `0011_per_entry.sql`，在 `data/migrations/per.go` 的 `installPER` 中排在 0010 之后，同一事务，可重复执行。
2. `installPER` 每次启动都会重装 0007 至 0010 的函数。0011 如需替换其中的函数，必须排在它们之后，并保留原函数名，否则重启后会变回旧版。
3. 新列全部可空或有默认值，不回填、不猜值。
4. 先装库、后开新接口。旧程序不认识新列，但不会写坏它们。
5. **回退。** 0011 只加不减，旧程序可以在新库上启动并读取旧数据。但旧程序不认识三步审批、不占用编制和作废的规则，所以出现新式单据后只能关闭人事写入、向前修复，不能直接换回旧程序。
   `hcm_per_policy` 还多一层：旧程序不看 `state`，会把待核对、已作废的行当成有效。**只要出现过非 CONFIRMED 的行，就不能换回旧程序。** 多人待办的任务同理。
6. 回退不能删除 `hcm_per_secret`，删掉后号码无法恢复。
7. **最先做的验证：** 在隔离库试装 0011，用真实约束跑通“入职 → 离职 → 回同一家公司、换一家门店”。这一条同时验证防重键、重新入职检查和工号沿用。跑不通就先改设计，不往下开发。

<a id="v03-auth"></a>

### 14.6 权限动作

都写进 `per/authority.go` 的动作目录，另行授予，不从现有权限推出。拒绝优先，同一份授权要覆盖全部条件。

| 动作 | 页面上做什么 | 谁不能做 |
| --- | --- | --- |
| `view_phone`、`view_id_no` | 点开看完整手机号、证件号 | 没有该员工查看范围的人。草稿只有经办人本人 |
| `view_id_file` | 打开身份证原件 | 审批中只有当前审批人；其他时候只有本单经办人 |
| `quota_approve` | 核准编制 | 本单经办人；同一单最后审批人 |
| `accept_store` | 接收店确认 | 本单经办人 |
| `arrival_confirm` | 确认到岗、登记未到岗、提出到岗日期变化 | 本单经办人、最后审批人。可以是核准编制的人 |
| `cancel_confirm` | 第二个人确认取消，或退回核实 | 登记人。入职经办人可以，**但仅限未到岗** |
| `enroll_submit`、`enroll_check` | 上传在职员工名单、核对名单（待用户决定） | 同一人不能对同一批做两件事 |
| `phone_edit`、`identity_edit` | 改手机号；提交姓名或证件的修改（待用户决定） | 员工本人 |
| `case_takeover` | 接手或删除离职、停用经办人的待提交单据 | 没有该单据办理权限的人 |
| `name_check` | 核对同名员工 | 本单经办人 |
| `stuck_handle` | 处理卡住的单据 | 本单经办人 |
| `handoff_confirm` | 填交接完成情况 | 不是该事项负责人的人 |
| `config_load`、`config_confirm` | 准备规则、核对规则，用[配置命令](#c-config)办 | 同一人不能对同一份做两件事 |
| `view_pending_name` | 看待入职员工全名 | 没有该门店范围的人 |

v0.2 的 `seat_confirm` 由 `quota_approve` 取代，`source_load` 和 `source_confirm` 由 `config_*` 取代，`identity_confirm` 由 `name_check` 取代，`review_download` 由 `view_id_file` 取代。

**员工本人回避。** 现在 `flow/resolve.go:75` 只排除经办人和提交人。`Resolution` 增加“单据要办的那个人”的自然人键，审批、核对、第二人确认、处理卡住都排除他。组织单据没有这个人，留空，行为不变。

**谁来分配。** 权限目录是一份受控的本地 JSON 文件（`scopecatalog/catalog.go`），人事动作取其中 `resource=personnel` 的条目（`directory/personnel.go:200`）。所以除了在 `per/authority.go` 加动作，还要在这份文件里登记新动作和可授范围，再用现有的角色或直接授权分配。登记办法写进操作说明，由配置人员做，另一人核对。

“同一个人”按自然人判断，沿用 `per.IndependentResolution` 和已核准的别名。换账号、合并前的旧档案、代人办理都算同一人。

### 14.7 逐项设计

<a id="c-menu"></a>

#### 菜单和按钮

处理：**修改**。现有代码 `service/personnel_routes.go` 的 `personnelNavigation`、`personnelRoutePair`。

- 请求头 `X-Hcm-Personnel-Entry: 1` 的返回不变，已上线的花名册不受影响。新页面用 `2`。
- 值为 `2` 时返回：员工关系下的花名册、员工入职、员工异动、员工离职，工作台下的我的待办、我发起的、我已办理。没有任何可办动作的菜单不返回。
- 同时返回页面级按钮权限。按行的按钮由各列表返回，页面不自行推断。
- 不返回身份待核、资料导入、依据登记和月度算薪名单。
- 写法：菜单清单放 `per/`，服务层只组装。

验证：旧值返回逐字节不变；无权、部分有权、全部有权三种账号；直接访问无权接口被拒。

<a id="c-secret"></a>

#### 证件号和手机号加密、查看留记录

处理：**新增**。照听力筛查的打码与原文双路由，加密参照 `pkg/crypto/aes_gcm.go`。

**保存**

1. 服务端收到号码后先规范化（去空格、证件字母统一大写）并检查格式，再加密、算打码值和比对值。单据内容里只放 `hcm_per_secret` 的编号和打码值。
2. 加密用 AES-256-GCM，每行随机数独立，并把企业、行编号、类别作为附加校验。密文搬到别的行或别的企业就解不开。
3. 比对值用另一把密钥做 HMAC-SHA256，输入含企业、证件类型和规范化号码。不能用普通摘要，因为身份证号可以穷举。
4. 两类密钥从环境配置读取，带版本号。启动时缺密钥，录入、比对、查看原文全部停办，花名册其他内容照常。不写默认值，不写进仓库，不打印。
5. **密钥配错要能发现。** 每把密钥的每个版本第一次启用时，在 `hcm_per_secret` 写一行 KEY_CHECK：加密密钥存一段固定文字的密文，比对密钥存同一段文字的比对值。启动时逐个核对，对不上就当作没有密钥，停办录入、比对和查看，并记一条不含密钥的告警。库里已有号码却找不到校验行，也停办，不能自动补写。首次启用由配置命令明确执行。
6. 换加密密钥：新数据用新版本，旧数据按原版本解密，可分批重写为新行。**首批不支持更换比对密钥。** `0007:170-193` 的触发器不许改已有比对值，换了会查不出老员工。写进上线检查：比对密钥要单独保管，泄露后只能停办并另做方案。
7. 导入时号码先关联批次，建草稿时补上 case_id，正式入职时补上 person_id，各只能补一次，不复制密文。
8. 重新入职沿用原来的证件号行，新单据内容里引用它的编号，不新建、不改 case_id。手机号换了才新增一行。改号码时新增一行，旧行填 `replaced_by`。
9. 没有建成单据的号码到期清除时，密文、打码值和比对值一起清空，只留编号和清除时间。只清密文不够，比对值仍能认出同一个人。
10. 密钥要和数据库备份分开保管。**密钥丢失后号码无法找回**，这一条要写进上线检查。

**查看**

1. 单独的接口，一次只看一个人的一项，用 POST，号码和人员编号都不写进网址。返回时加不缓存标记。
2. 顺序是：核权限 → 写 `hcm_per_view_log` 并提交 → 再解密返回。记录写不成就返回失败。解密失败时记录保留，页面提示重试。
3. 打码规则按 PRD：手机号留前 3 后 4，证件号留前 6 后 4，长度不够的全部打码。打码在写入时算好，读取列表不解密。
4. 保存时收到带星号的内容一律拒绝，避免把打码值存成号码。

**不能出现明文的地方**：单据内容、提交快照、`hcm_event`、`hcm_command` 摘要原文、日志、错误信息、导入暂存、导出文件、网址。请求防重摘要要用比对值，不能直接对含号码的请求算普通摘要。

保留多久由用户决定（PRD 6.14 第 2 条）。先准备清除函数，**决定前不排定时任务**。

验证：P26。在库、文件和日志里搜索测试号码；加密密钥配错、比对密钥配错、校验行缺失各自停办；到期清除后三项都为空；换行、换企业的密文解不开；记录表写入失败时不返回；缺密钥、错密钥、旧版本密钥；并发改号。

<a id="c-draft"></a>

#### HR 直接填写和草稿

处理：**修改并新增**。现有 `directory/personnel_entry*.go`、`personnel_draft.go`、`perstore/draft_edit.go`；异动和离职现在从 `hcm_per_policy` 读 `TermProof`（`perstore/term_proof.go`）。

| 单据 | 单据内容里保存 |
| --- | --- |
| 入职、重新入职 | 姓名、两个号码的编号、公司、部门、门店、岗位、用工类型、工资组、入职日期、试用期结束日期、是否占用编制和原因、上次任职（重新入职） |
| 异动 | 员工和当前任职的编号与版本、类型（含结束兼岗、支援提前结束、变更用工类型）、生效日期、变动后的公司、部门、门店、岗位、工资组、是否占用编制、原因、支援或兼岗止日、调薪审批单号 |
| 离职 | 员工和当前任职的编号与版本、最后工作日、原因类别、说明、交接事项 |
| 合并、撤销合并 | 两份档案的编号与版本、保留哪份、用哪个证件号、每项归属、原因 |

1. 四类和修改姓名证件共用一套新建、保存、读取、提交、删除接口，内容按类型用各自的白名单校验。未知字段拒绝。
2. 草稿可以不完整，已填的内容必须合格。提交时检查必填。每次保存带期望版本，冲突时返回最新内容。
3. 异动、离职和合并先选员工，服务端返回当前情况。提交时重新核对员工版本，变了就要求重看。
4. **提交时冻结。** 服务端按单据内容重新读取组织、岗位、规则和算薪资料，生成快照和摘要，不采用页面传来的名称或计算值。
5. **来源怎么记。** 现有写库代码要求每次生效都有来源。**每张单用自己的键**：来源键为单据编号，版本为修订编号。入职、离职、合并的来源系统写 `HCM`。异动仍写 `PER_TERM`，键保留原来的任职前缀再加单据编号，因为 `directory/personnel_terms_load.go:248-262` 靠它防止同一任职并行异动。`TermProof` 由快照生成，不再查 `hcm_per_policy`。
   这样每个键只会被采用一次，`0009:229-258` 的“同键新版必须是原单的更正单”不会拦住重新入职。
6. **同时只能有一张在办。** 不用 `hcm_per_claim` 做这件事，它的键生效后永久留着。改用 `hcm_per_docket.open_key` 的部分唯一索引，只管在办的单：

   | 情况 | open_key |
   | --- | --- |
   | 入职、重新入职 | `entry:` + 公司 + 证件比对值的摘要 |
   | 改到岗日期、离职改日期、离职取消、已离职更正 | `amend:` + 最初那张单的编号 |
   | 修改姓名或证件 | `identity:` + 人员编号 |

   提交时写入，退回、撤回、终止、取消、生效时在同一事务里清空。入职类的键从提交保留到正式入职，中间批准不清。改到岗日期批准时，原单的 `entry:` 键清空，同一事务写到新单上，同时清掉 `amend:` 键。
   **连续改两次**：`root_case_id` 始终是最初那张单，`correction_of_id` 指向当前有效的上一张单，不总指向最初那张。
7. 工作地、时区、日历、发薪公司、币种、成本中心按公司、门店和工资组从算薪资料（DUTY）取得。缺少时不能提交，写明缺什么、找谁补，不影响保存草稿。
8. 调薪审批单号只作文字保存，不查薪酬，不显示金额。

<a id="c-takeover"></a>

**接手和删除（S5）。** 只限待提交的单据，并且原经办人已离职、停用或绑定已失效，由服务端核对。写原因，记 `hcm_event`。现有 `directory/personnel_approval_revise.go:12-24` 在换人时会清空内容和材料，改为新增“接手”这一种：在原单上开新修订，经办人换成接手人，内容、材料引用和号码编号都带过来，号码仍只显示打码值。查看原文按接手人的权限。接手人核对过本单同名的，那条核对结论标为 EXPIRED。

**按原内容重新填写（M8）。** 只限入职，原单已终止，且点的人是原经办人。新建一张单据，复制内容和材料引用，号码引用原编号。新单不设 `correction_of_id`，另在内容里记“来自哪张单”。提交时重新查重、占编制、审批。

写法：新建 `service/per_docket_service.go`、`data/per_docket_repo.go`，内容校验放 `per/`。旧入职草稿接口保留给已有草稿读取，新页面不用。

验证：P37、P38、P46；四类各测完整、缺项、未知字段、版本冲突、重复新建；提交后员工版本变化；缺算薪资料；快照里没有号码明文。

<a id="c-match"></a>

#### 重复员工比对和同名核对

处理：**修改**。现有 `perstore/lookup.go`、`per/match.go`、`perstore/distinct.go`、`directory/personnel_match.go`、`perstore/onboard_identity.go`。

1. 填完证件号即可检查，提交时和正式入职时各再查一次。按证件比对值查 `hcm_per_identifier` 的 VERIFIED 行，按规范化姓名查同名。
2. 判断放在 `per/`，返回固定的几种结果：没有重复、已离职、在另一家公司在职、在同一家公司在职、只是同名、请有权限的 HR 办理、检查失败。
3. 对方超出当前账号可见范围，或证件与姓名互相矛盾时，只返回“请联系有权限的 HR 办理”，不带姓名、门店、人数，也不返回可区分原因的代码。检查要限次数，防止用来试探别人的证件号。
4. 同名时，在提交前为每位候选人建一行 `hcm_per_name_check`，进入有 `name_check` 权限者的待办。能核对的人要对两边都有权限；没有这样的人时，提示联系有权限的 HR。
5. 全部为“不是同一个人”才能提交。有一条为“是”，草稿退回经办人，不自动合并。
6. 改了姓名、证件，或同名候选人变化，`basis_digest` 就会变，旧结论标为 EXPIRED，要重新核对。
7. `perstore/distinct.go` 只支持一个同名候选，改为接收全部核对结果。`perstore/confirm.go:45` 的写库检查保留。

8. **重新入职和第二家公司的检查要改**（`perstore/onboard_identity.go:31-60`）。现在的条件按“和首次入职一模一样”写，会挡住换门店、换公司和改过名的人：

   | 现在的条件 | 处理 |
   | --- | --- |
   | 单据里要有内部人员编号且相等 | 去掉。由服务端按证件查到后补上，页面不填 |
   | 姓名完全相等 | 去掉。不同时必须由 HR 注明已改名，审批页显示前后姓名，生效时更新 `display_name` |
   | 原账套和这次相同 | 去掉 |
   | 首次入职门店和这次相同 | 去掉 |
   | 用首次入职的快照判断公司 | 改为读这个人的全部有效雇佣 |
   | 档案有效、证件唯一命中同一人 | 保留 |
   | 先锁人、再锁雇佣，核对上次最后工作日，同公司在职不能重叠 | 保留 |
   | 无 | **新增**：经办人要有权查看原任职，否则返回“请联系有权限的 HR” |

   `perstore/confirm.go` 里比对来源文件摘要的检查随来源式资料一起换成比对单据快照。
9. **已有员工。** 旧的 VERIFIED 标识是外部来源给的 64 位摘要，没有原号码，不能换算成新比对值，所以查不出来。按[在职员工录入](#c-enroll)的办法补录，补录后新旧两行并存，命名空间不同，不互斥。没有补录的只会按姓名提示同名。

验证：P37、P45；P01；一位、两位同名；核对后新出现第三位；换账号自己核对；越权范围内外的返回完全相同。

<a id="c-material"></a>

#### 入职材料

处理：**修改**。现有 `perstore/material.go`、`directory/personnel_material*.go`。

- 类别为身份证人像面 ID_FRONT、身份证国徽面 ID_BACK、一份含两面 ID_BOTH、入职登记表、其他材料。名称显示为“类别 + 序号”，不保存原文件名。
- 上传、替换、删除只限草稿。替换是写入新文件并给旧引用填 `removed_at`，已提交的修订仍指向当时的文件。
- **提交时的检查。** 居民身份证：ID_FRONT 和 ID_BACK 各至少一份，或至少一份 ID_BOTH。ID_BOTH 由 HR 勾选。其他证件：有姓名、照片和号码的那一页，用 ID_FRONT，至少一份。图片是否清楚、内容对不对由审批人看，系统不识别。
- **身份证文件加密存放**，用同一套密钥。旧材料不回写。
- 打开身份证原件走 `view_id_file`，同样先写 `hcm_per_view_log` 再返回。其他材料沿用现有下载检查。
- 重新提交时，新修订引用没有变化的原文件，不要求重传。

验证：P29、P47；只有一面不能提交；替换后旧修订仍能看到旧文件；直接读磁盘文件看不到图片内容；超限和伪装文件被拒。

<a id="c-seat"></a>

#### 编制余量和占用

处理：**修改并新增**。编制数在 `sys_positions.headcount`，目前只在 `directory/position.go` 读写，没有余量计算。占用在 `hcm_per_seat`，写入在 `perstore/approval_seat.go`、`directory/personnel_onboard_seat.go`。

1. 名额键用岗位编号，单位编号为 1、2、3……由系统分配，每人占 1 个，数量固定为 1。没设编制数按 0。
2. 可用编制 = 编制数 − 从生效日期起仍有占用的单位数（预占和实占都算）。没有结束日期的兼岗，占用也没有结束日期。编制数被调小、已经超出的，显示 0，不影响已有员工。
3. 提交时在企业授权锁（`hcm_tenant_guard`）内重新计算，可用为 0 就拒绝，否则写入最小的空闲单位，状态 HELD。数据库的 `ex_per_seat_unit` 是最后一道防线，两人抢最后一个只有一人成功。
4. 退回、撤回、终止审批、终止办理、取消时，在同一事务里改为 RELEASED，只改一次。生效时转为 USED。
5. 同一岗位内只换部门或工资组的，沿用原单位，不另占，也不检查余量。换岗的，原单位在生效时释放。
6. 临时支援不占编制，也不在接收店显示为占用。
7. **不占用编制。** 任职段的 `seat_exempt` 为真并写原因，名额键和占用键用保留前缀 `exempt:` 加段号，不写 `hcm_per_seat`。这样 `ck_per_segment` 和 `orgfacts/reference.go:34,73` 的非空检查不用放宽。岗位名和来源不得使用这个前缀。
8. 不占用编制仍经过核准编制这一步。审批页醒目显示原因。
9. 余量查询只返回该岗位的编制数、已占用、审批中先占和可用数，不返回占用者。要有该门店的办理权限。

写法：`data/per_seat_repo.go` 一次查询取得一个或一批岗位的占用数；计算放 `per/`。

验证：P05、P27；余量为 0、1；同岗位换部门；调小编制数；两人并发；四种释放各一次；不占用但没写原因。

<a id="c-dept"></a>

#### 部门和工作地

处理：**修改**。花名册的部门现在由门店的上级组织推出（`directory/personnel_roster_org.go:146`），没有保存。

- 任职段新增 `department_id`。选项只列当前公司、生效日期有效的部门，默认带出门店上级部门。
- 服务端核对部门和门店属于同一家公司，并且在生效日期都有效。
- 旧行为空时继续按上级组织显示。查询和导出用同一规则，避免两处结果不同。
- 工作地由门店的算薪资料带出，不让 HR 填。
- 现有触发器允许改写未被替代的任职段的其他列，本次用新触发器保证部门、不占用编制和原因写入后不能改，变动只能新开一段。

验证：P03；部门停用；跨公司部门；旧数据；调部门后前后两段各显示自己的部门。

<a id="c-probation"></a>

#### 试用期结束日期

处理：**修改**。现有 `hcm_per_term` 的 STATUS 轴只有试用、正式和起止日期。

- 入职有试用期的，写一行 PROBATION 并填 `planned_until`，`valid_until` 仍为空。到期不会自动变成正式。
- 转正审批通过并生效后，现有代码关闭 PROBATION 行，新增 REGULAR 行。
- 兼职工、实习、劳务没填的，直接写 REGULAR。
- 全职能不能不设由用户决定（PRD 6.14 第 1 条），决定前服务端按必填检查。以后放开只改校验，不用改库。
- 花名册和详情可按到期日排序提醒。到期后仍显示“试用期”。

<a id="c-relation"></a>

**变更用工类型（待用户决定）。** 雇佣行的 `relation_kind` 不改，在 `hcm_per_term` 新开 RELATION 轴，记生效日和新类型。以后读用工类型时，有 RELATION 行就取它，没有就取 `relation_kind`。要改的读取处：`directory/personnel_roster_facts.go:207`、`personnel_slices_data_row.go:132`、`personnel_secondment_review.go:31`、`personnel_transfer_review.go:77`、`perstore/payroll_basis_proof.go:152`。工资组变化同时新开任职段，编制单位沿用。转为全职的，按入职规则写试用期。工号、入职日期和雇佣号不变。

验证：P41；P25 的试用部分；到期前后一天；非全职两种情况；转正日早于或晚于预计日。

<a id="c-number"></a>

#### 工号和重新入职

处理：**修改**。取号用现有 `perstore/number.go` 的 `NextNumber`，它已在事务里锁计数器，支持空前缀。要改的是 `directory/personnel_entry_read.go:94` 的必填检查和 `directory/personnel_onboard.go` 的取值处。

1. **两种编号分开。** 工号的序列键为 `staff-no-<公司>`，每家公司一个。内部人员编号为 `person-no-<企业>`，页面不显示。现有取号只用于内部人员编号（`perstore/confirm.go:103`），工号是新加的一次取号。格式和起始号作为 NUMBER 规则由两人核对，核对通过时在同一事务建立计数器。没有规则的公司不能提交入职，提示联系配置人员。
   **换版。** 计数器绑定某一版规则，换版后 `perstore/number.go:117-120` 会报错。所以核对新规则通过时，同一事务把计数器的 `policy_id` 改挂到新规则，`next_value` 不变，接着往下排。触发器允许这样改。位数变小、装不下当前号的，拒绝。
   **改起始号。** 只能往大调：核对新规则时带新的起始号，不小于当前值就改 `next_value`。起始号填大了、但还没发过号的，换一个带序号的新序列键，如 `staff-no-<公司>-2`，旧序列停用。已经发过号的不能调小。
2. 正式入职写库时才取号，取号和建档案同一事务。没办成就一起回滚，不跳号。之前各处返回空，页面显示“—”。
3. 同一家公司重新入职：读取该员工在该公司最近的 STAFF 行，用原工号新开一行。数据库只禁止期间重叠，还要由服务核对这个工号一直属于同一人。
4. 换公司、第二家公司任职：按新公司的序列取号。换公司异动在生效时取。
5. **号被占用。** 起始号必须大于该公司已有同格式工号的最大号，核对规则和录入在职员工时都检查，正常不会撞号。万一撞上，这张单停办并进入卡住的单据，不自动跳号；事务回滚后计数器不前进，后面的人也会停在同一个号，所以列表要写明“工号规则要调整”。处理办法是配置人员提交更大的起始号，另一人核对，再点“继续办理”。
6. 重新入职仍要重新比对证件，入职日期要晚于上次最后工作日，沿用 `perstore/exit_checks.go` 的 `CheckRehire`。以前的材料、岗位和权限不带入。换门店、换公司、改名的检查见[重复员工](#c-match)第 8 条。

工号格式等用户提供（PRD 6.14 第 3 条）。系统支持“字母前缀 + 固定位数”，前缀可以为空。开发时用示例格式，不代表最终格式。

验证：P36；P01、P13、P20；并发 50 人取号不重复；失败回滚后不跳号；同公司、换公司、同时两家公司；位数用满。

<a id="c-approval"></a>

#### 最多三步的审批

处理：**修改**。`flow/decision.go` 不限步数，但只认“唯一的审批人”，也要改。步数限制在 `directory/workflow_rules.go:37` 的 `makeNodes`，只允许一或两步，并且和组织单据共用。

| 步骤编码 | 页面说法 | 按哪家店找人 |
| --- | --- | --- |
| accept | 接收店确认 | 变动后的门店 |
| quota | 核准编制 | 变动后的门店 |
| approve | 审批 | 跨店时要对两家店都有权限 |

| 单据 | 步骤 |
| --- | --- |
| 入职、重新入职 | quota → approve |
| 到岗日期变化，可以一起改试用期结束日期 | approve |
| 换到别的店、增加别店兼岗 | accept → quota → approve |
| 同店换岗、晋升、同店兼岗 | quota → approve |
| 临时支援 | accept → approve |
| 转正、调薪、离职、离职改日期或取消、已离职更正、合并、撤销合并 | approve |
| 结束兼岗、支援提前结束、变更用工类型、修改姓名或证件（待用户决定） | approve |
| 录入在职员工（待用户决定） | check，另一位 HR 核对 |

1. 人事单独写一个生成步骤的函数，组织单据继续用原来的。步骤由服务端按单据类型决定，规则只能配置每一步由哪类角色处理，不能增减步骤。
2. 规则适用的公司改由发布时直接指定并核对，不再从来源反查（`directory/personnel_approval_publish.go`）。
3. `directory/personnel_approval_access.go` 的 `permit` 对跨店单据一律要求两店权限，`personnel_approval_route.go:106` 的 `approvalManagers()` 一律用原门店。要改为按步骤取门店，否则接收店负责人进不来。
4. **步骤之间也要回避。** `flow/resolve.go` 只回避经办人和提交人。新增检查：quota 和 approve 不能是同一自然人，员工本人每一步都不能办。accept 可以和 quota 是同一人。到岗日期变化的 approve 不能是原经办人、提出人或到岗确认人。
5. 提交入职时先算出各步的人：每一步至少有一人；quota 和 approve 能分给两个不同的人；至少一位有 `view_id_file`。缺一样就拒绝提交，说明缺哪一步。某人办了 quota 以后 approve 会没有人的，不让这个人办。quota 的处理人没有 `view_id_file` 时，approve 只有有这项权限的人能办。
6. **几个人都符合时，谁先处理算谁的（待用户决定）。** 现在 `flow/resolve.go` 有多人就报 FLOW_AMBIGUOUS；第一步报错时单据留在草稿（`flow/decision.go:168-175`），后面的步骤才进入受阻。改法：
   - 人事单据的步骤用新的“多人待办”方式。`submit`、`nextStep`、`reassign` 只要求至少一人符合，任务为 OPEN，应办人三列留空。
   - 我的待办按规则和当前权限实时算出“谁能看到”，不把名单存死。所以新加的审批人能看到，失权的立即看不到。
   - `decideStep` 现在要求处理人等于指定人。多人待办改为在企业授权锁内重新核对处理人仍符合条件，再写入实际处理人和绑定，任务完成。`ux_hcm_task_decision` 保证同一步只有一个结果，后到的返回“已由别人处理”。
   - 同一个人既是本人又受委托时，按本人办理；只受委托的写明代谁办理。
   - 提交时没有人符合：不受理，说明原因，单据仍是草稿。提交以后才没有人符合：进入卡住。
   - 组织单据仍要唯一审批人，代码路径不变。
7. 修改后重新提交，从第一步重来。已送审的单据沿用提交时的规则。
8. 规则查询现在只返回入职规则（`directory/personnel_approval_rules.go:29`），改为返回全部类型。提前结束规则沿用 [Q21](#q21)。

验证：P28、P29、P17、P48；零、一、多位符合条件；两人同时点；本人回避；全部步骤组合；同人换账号兼两步；接收店负责人看不到原店内容；组织单据审批结果不变，`server/workflow_permanent_test.go`、`flow` 的现有测试全部通过。

<a id="c-detail"></a>

#### 审批人看到的内容

处理：**新增**，沿用 [Q1](#q1) 的设计。现在审批人只能看到工号和到岗日。

- 按单据类型返回 PRD 6.8 列出的内容，由服务端打码。入职加部门、试用期结束日期、编制情况和材料清单；异动给前后两边；离职给交接情况；合并给两份打码对照和影响；改到岗日期给原来和新的日期、试用期结束日期、提出人和原因；修改姓名或证件给前后姓名全名、打码证件号和证明材料。
- 接收店确认这一步只返回来本店的日期、岗位和打码姓名，不返回原门店、工资组和其他任职。
- 内容取提交时的快照。编制余量另行实时返回，标明“现在”。
- 重新提交的，服务端比较前后两次快照，返回有变化的项。证件号只说明“有变化”。
- 代别人办理时返回被代理人名称（Q25）。
- 证件号、手机号、银行卡、工资金额和备注不返回。

验证：每一步、每类单据的字段清单逐一对照；换人后旧审批人只看到自己的意见；权限收回后不返回内容。

<a id="c-list"></a>

#### 三个单据列表和工作台

处理：**新增**。现有 `directory/personnel_approval_desk.go` 会全量读出再在内存分页。

- 入职、异动、离职列表读 `hcm_per_docket`，先按授权门店筛选再分页，一次取回单据、执行和确认状态，不逐行查询。
- 异动涉及两家店时，有任一家店权限就能看到该行，但内容按各自权限返回。
- 改日期或取消的单据并在原单同一行显示，不单列一行。

| 页面进度 | 入职 | 异动 | 离职 |
| --- | --- | --- | --- |
| 待提交 | DRAFT、RETURNED、WITHDRAWN | 同左 | 同左 |
| 审批中 | PENDING、BLOCKED | 同左 | 同左 |
| 待到岗、待生效、待离职 | 已批准，执行为 READY、CHECKING 或 BLOCKED | 同左 | 同左 |
| 未到岗 | 上一行再加 ABSENT 已登记 | 无 | 无 |
| 已入职、已生效、已离职 | APPLIED | APPLIED | APPLIED |
| 已取消 | TERMINATED | TERMINATED | TERMINATED |

- 被终止的入职，行内按钮对原经办人返回“按原内容重新填写”。经办人已离职或停用的待提交单据，对有权限的人返回“接手”“删除”。

- “当前情况”由服务端给出：等谁、差什么、为什么退回、为什么卡住。删除的草稿不列。
- 我的待办合并审批任务、同名核对和在职员工名单核对，候选人在数据库里筛选。我发起的按提交人，我已办理按 `hcm_task` 的实际处理人。
- 三个口都只含人事单据，数量不和组织待办相加。
- 草稿姓名在本列表显示全名，工作台打码。
- **上线前没办完的旧单。** 旧单据按来源式资料和一到两步审批建立，不能转成新单。上线前清点：能办完的先用旧程序办完；剩下的在新程序里只能查看、撤回、删除和终止，由经办人按新页面重填。单据内容带格式版本，旧为 1，新为 2，按版本决定走哪套规则。
- 旧单据没有索引行。升级时用一次性、可重复的程序按单据补建，补不出的单独列出，不猜内容。

写法：`data/per_docket_repo.go` 负责查询，`service/per_desk_service.go` 负责组装。

验证：P17、P19；1 万人数据量下的耗时；多店授权；跨店异动两边各自可见；翻页时数据变化；补建运行两次结果相同。

<a id="c-arrival"></a>

#### 到岗、自动完成入职、未到岗

处理：**修改并新增**。现在要先有 `entry-<段号>` 批准件，再由经办人或执行人点执行（`directory/personnel_onboard.go`、`personnel_execution_delivery.go`）。

**已到岗**

1. 确认人有 `arrival_confirm`，不是经办人或最后审批人，当天不早于入职日期，单据没有正在进行的改动。
2. 第一个事务写 `hcm_per_confirm` 和确认人的命令，并把执行改为核对中。第二个事务完成入职：建档案、任职、工号、占用和审计，全部成功才提交。
3. 第二步失败时员工资料整体回滚，执行记为卡住并写原因。到岗确认保留，继续办理时不用再确认。
4. 两步之间程序中断的，由后台每分钟核对一次，不用有人点按钮。代码在 `directory/personnel_execution_resume.go`、`directory/personnel_resume_run.go` 和 `cmd/server/personnel_entry_resume.go`。
   **管哪些单据。** 每轮两类各最多 20 张，从没核对过的排在前面，其余按上次核对的先后轮流：
   - 受理满 1 分钟仍在核对的入职、改期后的入职和合并档案。必须有本次尝试的登记，没有登记的旧单只能在页面上处理。是否满 1 分钟只看数据库时刻。
   - 查验人提出的改期已经落实满 1 分钟、新日期已到，却还没有登记过自动入职的原单。新日期看指令的有效日，按账套所在地的日历算。指令上的最早执行时刻仍是改期前的，不能用来判断。经办人提出的改期没有查验依据，仍等到岗确认。有人正在申请取消的不接手。

   撤销合并、异动、调动、借调和离职不在这里办，仍由页面查询结果。
   **用谁的身份。** 后台没有自己的权限：
   - 沿用那位确认人已登记的命令和原尝试号，不新造命令，不增加尝试次数，不冒充当前登录人。改期后还没登记的，用同一个请求号 `date-auto-<改期执行编号>` 补登记，操作人记原查验人。
   - 确认人的账号、成员、绑定和本人都没变，才使用这个人现在的授权。停用、换绑或收回授权的，一项权限都不给，只能转受阻。
   - 审计里操作人仍是确认人。另写一条 `hcm_event`，类别 `PER_RESUME`，注明“系统接着办理”和触发时间。同一条命令只写一条。经办人的办理记录里能看到，本人页不显示。

   **怎么办。** 每张单据一个事务，取锁的范围和次序与页面相同，另加确认人的账号：

   | 情况 | 结果 |
   | --- | --- |
   | 取到锁后发现页面或另一个实例已经办了 | 什么也不做 |
   | 结果由外部处理方掌握（现在只有测试会用到） | 只按原编号查询。已生效的补记结果，证实没生效的转受阻，还不确定的保持核对中。绝不再派发 |
   | 条件都符合 | 走页面派发的同一段核对，在一个事务里办完 |
   | 授权已收回，或组织、岗位、工资组、算薪资料、编制、重复员工有一项不符合 | 整笔回滚，再按页面“查询结果”的同一条路径核实没有生效，转受阻并写原因类别。处理人在工作台继续或终止 |
   | 数据库故障、超时、密钥没有登记、取锁时有冲突、提交结果不明 | 保持核对中，版本不变，只记下核对时间排到后面，下一轮再办 |
   | 停机 | 当前事务回滚，不再写任何内容，重启后重新领取 |

   单张最长 15 秒，单张失败不影响其他单据。日志代码和处理办法见[配置操作说明](../../endpoints/modules/PER-config-operations.md#entry-resume)。
5. 原来读 `entry-<段号>` 的地方改为读 `hcm_per_confirm`。旧批准件仍认可，不重复确认。

**日期不一样**

1. 不改已批准的修订，另建一张关联单据，`correction_of_id` 指向当前有效的那张单。内容只有入职日期和试用期结束日期可以不同，编制没有变化，**只走审批一步**。原经办人和有 `arrival_confirm` 的人都可以提出；原经办人、提出人、到岗确认人都不能审批。全程仍是三个人。
2. 用 `hcm_per_docket.open_key` 的 `amend:` 键保证同一单同时只有一项改动。有改动时不能确认到岗或登记未到岗。
3. 审批期间原单和原编制不动，不再占第二个编制。新日期提前时，先确认多出来的那几天编制是空的，不够就不能提交。
4. 通过后在同一事务里：终止原单的指令、释放原占用、按新日期占用同一单位、登记新指令，并把 `entry:` 在办键转到新单据上，防止中间又建出一张入职单。原单的终止按[卡住的单据](#c-stuck)的本地终止办。材料和号码沿用原单。
5. 由到岗确认人提出、新日期已到或已过的，提出时就记下到岗确认，批准后紧接着自动完成入职。由经办人提出的，没有人确认过到岗，批准后回到待到岗，等到岗确认人点“已到岗”。没到新日期的都回到待到岗。
6. 退回或撤回后，仍按原日期待到岗。

**未到岗**

1. 审批通过后随时可以登记，写原因，状态 REGISTERED。登记期间不能确认到岗。
2. 第二个人确认后，在同一事务里终止指令、释放编制一次，不能恢复。第二个人不能是登记人，可以是入职经办人。
3. 现有 `TERMINATE` 不允许经办人处理，还要求永久失效依据。登记未到岗后，依据就是两个人的确认记录，经办人作为第二人时放开。其他终止仍不允许经办人处理。
4. 第二个人退回核实的，记录改为 RETURNED，回到待到岗。

验证：P04、P22、P25、P30、P33、P38、P39；后台续办时确认人已失权；重复点击；第一步后中断；依赖失效时没有半份资料；登记人自己确认被拒；改日期被退回；提前、延后和已过的日期。

<a id="c-exit"></a>

#### 离职、改日期、取消和更正

处理：**修改并新增**。现有 `directory/personnel_exit*.go`、`perstore/exit_items.go`、`exit_checks.go`。

**办理离职**

- 离职原因为 PERSONAL、CONTRACT_END、INTERN_END、DISMISSED、OTHER，说明必填。原因同时写入列表索引，供花名册“已离职”显示。旧单写“未记录”。
- HR 加的事项存为 CUSTOM 交接行。现有代码要求七类清单齐全（`exit_items.go`）。改为服务端自动补齐这七类：能核对的写结果，不能核对的写“待人工”，不再要求 HR 提供。
- 交接行改在审批通过时建立，不等离职生效，负责人才能提前填写。正式离职时沿用这些行，不重复新建。
- 负责人填完成情况时改状态、说明和填写人，走现有触发器允许的版本更新。没填完不拦离职。
- 最后工作日之后还有已批准的变动时不能提交，返回是哪一单。最后一名管理员的检查保留。

**待离职时改日期或取消**

1. 和到岗改日期用同一种办法：另建关联单据，审批一步，`open_key` 保证同时只有一项。连续改两次时，第二张指向第一张改动单，见[填写](#c-draft)第 6 条。
2. 提出时间不晚于最后工作日当天。新日期不早于当天，可以提前或延后。
3. 批准前原安排不变，期间不能确认离职。审批拖过了原最后工作日，也要先批完或撤回。
   过了最后工作日、还没确认离职，也没有在批的改动时，不能再提出改日期或取消，返回“请先确认离职，再办日期延后”。
4. 改日期通过后，终止原指令，按新日期登记新指令，交接行沿用。取消通过后只终止原指令，员工继续在职，岗位、编制和工号不变，交接行保留记录并停止提醒。
5. 退回或撤回后按原日期办理。

**已经离职的更正**

沿用 [Q19](#q19) 的设计：只做日期延后和撤销离职，都要审批，不改占用表。提交前要求离职已经生效。编制已给别人、本人已重新入职或日期已锁定的不能办。权限不自动恢复。

验证：P13、P14、P31、P34；最后工作日当天提出；同时提出两项；待批期间确认离职；交接没完成仍可离职；CUSTOM 事项由非负责人填写被拒。

<a id="c-segment-end"></a>

#### 兼岗、结束兼岗和支援提前结束

处理：**修改并新增**。

**兼岗可以没有结束日期。** 现在三处代码都要求有，没有结束日期的还会被当成主岗：

| 代码 | 要改什么 |
| --- | --- |
| `perstore/onboard_rows.go` 的 `InsertAdditional`、`assignmentKind` | 任职类型由调用方明确传入，不再靠有没有结束日期推断；PART_TIME 允许没有结束日期，SECONDMENT 仍必填 |
| `directory/personnel_secondment_review.go:49-55` | 同上 |
| `per/secondment_coverage.go` 的 `CheckAdditional` | PART_TIME 没有结束日期时，按雇佣的结束日期核对；雇佣也没有结束日期的，按长期有效核对 |

没有结束日期的兼岗，编制也长期占着。离职时随雇佣一起截止并释放，这一步现有代码已有，要补用例。

**结束兼岗、支援提前结束（待用户决定）。** 在员工异动里各加一种类型，审批一步，不要接收店确认。

1. 选目标任职段，填最后一天和原因。最后一天不早于今天，早于原定结束日期，不在锁定期内。
2. 生效时在同一事务里把这一段和它的依据行的 `valid_until` 改为最后一天的次日。`check_per_effective_history` 允许只改这一列。不新建任职段。
3. 兼岗的编制占用同步截短，第二天起可以给别人。支援没有占用行，不涉及。
4. 主岗段不动。`check_per_timeline` 会核对主岗仍完整。
5. 仍到日由人点“确认生效”。最后一天是今天的，批准后即可点。

验证：P40；没有结束日期的兼岗不会被当成主岗；离职时一起截止；结束后同岗位第二天可再占。

<a id="c-lock"></a>

#### 锁定期

处理：**修改**。`perstore/term_proof.go:87-101` 的 `TermPeriod` 现在按 `term-period-<任职编号>` 每人读一份，没有就停办。也就是每来一位新员工都要先登记一份。

- 改为每家公司、每个账套一份：`period-lock-<公司>-<账套>`，内容只有“锁到哪一天”。两人核对，存在 `hcm_per_policy`。
- `TermPeriod` 改为按公司和账套读取。生效日期不晚于锁定日的拒绝，并返回锁到哪天。没有这份资料的公司不能提交异动、离职和更正。
- 原来放在同一份资料里的“已有预约”，改为直接查这位员工还没生效的单据，不靠人登记。
- 旧的按人登记的资料不再读取，也不删除。

验证：新员工入职后不登记任何资料就能办异动；锁定日前后各一天；两个账套锁定日不同。

<a id="c-identity"></a>

#### 修改手机号、姓名和证件（待用户决定）

处理：**新增**。

- **手机号**：独立接口，动作 `phone_edit`，不走审批。一个事务里写命令和事件、新增一行 PHONE（填 command_id 和 person_id）、旧行填 `replaced_by`。只返回打码值。员工本人拒绝。
- **姓名和证件**：建 IDENTITY 类单据，审批一步，批准后自动生效。
  - 姓名更新 `hcm_per_person.display_name`，版本加一。`check_per_permanent` 只冻结人员键和内部编号，允许改姓名。原姓名留在单据快照和事件里。
  - 证件号新增一行 ID_NO 和一行 VERIFIED，旧 VERIFIED 行填 `replaced_by`。`check_per_identifier` 要求同一修订有对应的 `hcm_per_resolution` 明细，写一行 kind 为 NUMBER、target_type 为 IDENTIFIER，前后都是同一个人。现有代码里 NUMBER 表示更正号码，与这里一致。
  - 提交时和生效时都查新证件是否属于别人，属于别人就拒绝，提示合并档案。
  - 证明材料按 OTHER 类保存并加密，审批人要有 `view_id_file`。
- 账号绑定、旧单据和已生成的文件不改。

验证：P42、P43；库里没有明文；并发修改；改证件后重新入职能查到。

<a id="c-enroll"></a>

#### 在职员工一次性录入和补录（待用户决定）

处理：**新增**，文件接收、解析、加密暂存沿用[批量导入](#c-import)。`directory/personnel_apply_history.go` 只改历史组的状态，不建人员，不能直接用。

1. 每家公司先由配置人员设一个**启用日期**（`go-live-<公司>`），两人核对。
2. 上传模板，逐行检查格式、名称、公司内工号重复、证件重复、编制余量、入职日期不晚于启用日期。
3. 交给另一人核对时，每人建一张 `enroll` 类单据，同一批次关联在一起，审批一步，步骤名 check。一次建单分批提交，每批不超过 200 人，避免长时间占着企业授权锁。
4. 核对人逐人选无误或有问题，有问题的退回。提交人不能核对，核对人自己那一行不能由自己核对。同名的逐位确认，结论写 `hcm_per_name_check`。
5. 核对通过后由后台逐人写库，每人一个事务：建人员、雇佣、一段主岗、编制占用、工号、比对值和号码归属。失败的单独列出原因，不影响其他人。沿用核对人的命令，规则同到岗的后台续办。
6. **日期。** 雇佣和主岗从启用日期开始，早于启用日期的入职日期存在 `hcm_per_employment.hired_on`。原因是 `check_per_timeline` 要求主岗完整覆盖雇佣，而启用以前的岗位、组织版本和编制都没有资料。页面的入职日期优先取 `hired_on`。启用日期以前的名单查不到。
7. **编制。** 每人占一个，和入职用同一套计算。超过编制数的先调编制，或选不占用并写原因。
8. **工号。** 沿用原工号写 STAFF 行，不取号。录入完成、核对工号规则时，起始号必须大于已有最大号。
9. **补录。** 公司和工号已存在、姓名一致的行，只补手机号和证件号，新增 `@h1` 的 VERIFIED 行，旧标识不动，不改任职。姓名不一致的列为问题。同一证件已属于另一位的，提示合并档案。
10. 全部完成后收回 `enroll_submit` 和 `enroll_check`，按钮消失。
11. 如果现有系统里只有试用数据，上线前清空后再录，补录这一步可以不用。**没有查看真实库，不知道是哪种情况。**

验证：P44、P45；重复上传；中途中断后续办；启用日期前后的名单；录入后办异动、离职、重新入职。

<a id="c-config"></a>

#### 配置命令

处理：**新增**。首批没有配置页面，用服务端命令，写法参照 `cmd/server/recover_command.go`。

- 命令：提交、查看、核对、作废一份规则或资料；初始化密钥校验值；检查各公司是否已备齐。内容从文件读取，不从命令行参数传。
- 操作人要用自己的平台账号核验身份，记准备人和核对人，同一自然人不能做两件事。只有服务器登录权限不等于有核对权限。
- 核对前显示和当前有效版本的差别。不显示密钥、证件号和手机号。
- 审批规则核对时，按公司计算每一步有几个人能办。入职不够 3 个不同的人时拒绝启用，刚好 3 人时提醒没有替补。
- 同时交付操作说明：上线前要备哪些资料、按什么顺序、怎样登记新权限动作并分配给角色、怎样核对。见[规则和资料配置操作说明](../../endpoints/modules/PER-config-operations.md)。

验证：自己核对自己被拒；没核对的内容业务读不到；作废后当天重来；缺资料时检查结果写明缺哪家公司的哪一项。

<a id="c-merge"></a>

#### 合并重复档案、撤销误合并

处理：**修改**。现有 `directory/personnel_resolution*.go`、`perstore/resolution_*.go` 已能核对影响并写库，但内容来自核准来源（`perstore/resolution_proof.go`）。

- 改为 HR 选两份档案后，服务端列出全部编号、账号、任职、占用、交接和锁定期引用，左右对照返回打码内容。
- HR 填保留哪份、哪个证件号正确、原因；撤销时逐项选归属。系统核对没有漏项，再生成原来写库要用的内容。
- 任何一项超出当前账号范围，返回统一的“请有权限的人办理”，不说缺哪项。
- 两份同时在同一家公司在职，或缺少能接替的管理员时拒绝。
- 审批一步。通过后自动执行，不用再点。执行失败进入卡住的单据。
- 证件号选定后，另一份的比对行按现有更正规则标记替代，密文留在原单。

验证：P02、P17；漏选一项；越权一项；同公司同时在职；撤销后工号、账号和岗位记录的归属。

<a id="c-roster"></a>

#### 花名册和员工详情

处理：**修改**。现有 `directory/personnel_roster*.go`、`perstore/roster_*.go`。

- 固定按人统计，一人一行。新页面不传统计口径，接口里的三种口径保留给旧前端。
- 姓名或工号合并查询，完整匹配。增加岗位条件。返回本人可用的条件和逐行备注权限（Q14）。
- 四个页签：在职、待入职、已离职、全部。待入职从 `hcm_per_docket` 取，已离职按查询日期以前结束的雇佣取（Q9）。全部按人去重，在职优先，其次待入职，再次已离职。重新入职未办完的显示已离职并加标签。
- 主要公司取最早入职且仍在职的雇佣，日期相同取公司编号小的。只在有权看到的公司里判断，不透露隐藏的那家。
- 增加返回：部门、入职日期（录入的在职员工取真实日期）、最后工作日、离职原因、试用期结束日期、待离职、支援中、两家公司任职。
- 名称批量取得，公司、工资组、用工类型找不到时返回“名称未设置”（Q13）。
- 详情返回全部岗位变动，每行带类型和经办人，类型取自单据，查不到写“未记录”。有隐藏时不提示。
- 手机号和证件号只返回打码值，直接读 `hcm_per_secret.mask`，不解密。
- 现有页序凭据和事实水位规则不变，新增条件也要计入凭据。

性能：已有压测记录在默认调度下 P95 约 2.5 秒，目标 2 秒。隔离 CPU 后曾达到约 1.6 秒，不能算达标。新增字段前先处理这个问题，再用同样条件复测。

验证：P06 至 P08、P10、P11、P19、P21、P23；四个页签和去重；多公司切换；越权公司不影响主要公司的提示；旧前端返回不变。

<a id="c-import"></a>

#### 批量导入

处理：**修改**。现有 `perfile/` 解析、`directory/personnel_import*.go`、`personnel_apply*.go`。上传检查、分块、租期和防重保留。

- 新增一张表的模板，一人一行，内容和办理入职相同，门店从行内读取。旧四表模板停止发放，代码保留。
- 只收 XLSX。CSV 解析代码保留，新入口拒绝。
- **上传文件和分块含有证件号，全部加密暂存**，解析后的号码写入 `hcm_per_secret` 并关联批次。行内容 `data_ref` 只指向加密数据。
- 逐行检查：格式、名称对应的编号、重复证件（行内和库内）、编制余量提示。问题写行、列、原因和改法，不含号码。公司和门店只与所选模板比较，不一致时指到对应的列。登记号查不到时统一提示不能用于这份模板，不说明是否属于别家公司。每种原因的问题和改法都取自 `perfile/template.go` 的同一张文字表，只有真正的格式问题才写“格式有误”。余量只作提示，提交时才占。
- 确认后每人建一张草稿，不提交审批。一人失败不影响其他人。现有批次在建单后等待生效，新模板建完草稿就算完成。
- 返回发起人最近一个没办完、没过期的批次。换账套或换人不返回。
- 24 小时到期后清除上传文件、分块和没有建单的号码（密文、打码值、比对值一起清）。已建单的号码随单据保留。

验证：P15、P16、P24、P26；重复上传；中途离开；到期；一行有错；1 万行 60 秒内。

<a id="c-export"></a>

#### 导出花名册

处理：**保留，少量修改**。现有 `directory/personnel_export*.go`。

- 可选列增加打码手机号、部门、入职日期。没有证件号列。
- 按当前查询条件导出全部人，条件和花名册用同一个查询。
- 24 小时保留、下载前重新核权、范围变小拒绝，都沿用现有做法。增加“我的导出记录”读取，只含本人。
- 工资预检导出保留代码，新页面没有入口。

验证：P10、P11、P19；没有权限的列；打码手机号打开后仍是打码；条件和页面一致。

<a id="c-stuck"></a>

#### 卡住的单据

处理：**修改并新增**。现有 `flow/decision.go` 的 SUSPEND、REASSIGN、EXCEPTION_RETURN，`directory/personnel_execution*.go` 的 RESTORE、TERMINATE。

| 页面按钮 | 对应动作 | 要改什么 |
| --- | --- | --- |
| 换审批人 | SUSPEND 后 REASSIGN，同一事务 | 写原因，按原规则重算。至少一人符合就回到多人待办，不指定某一位。页面显示符合条件的人只作参考 |
| 终止审批 | EXCEPTION_RETURN | 仅在没有候选人时可用。退回经办人并释放编制 |
| 继续办理 | RESTORE 后 DISPATCH，再完成写库 | 现在分两次点。合成一次。到岗确认已有的不再要求 |
| 终止办理 | TERMINATE，**规则要改** | 写原因，释放编制，不能恢复。现有动作大多办不到，见下 |

**终止办理怎么改（M1）**

现在的 `flow/execution.go:125-134、187-206`：只有受阻能终止；要求“永久失效”，而它只来自经办人资格永久终止或取消到岗（`directory/personnel_execution_check.go:39-46`）；办过一次的只登记意图，等外部回执封止后才算终止，编制那时才放。

改法是在 `Command` 上加一个标志“由有权处理人决定终止”，**只有人事服务会传**：

| 当前状态 | 人事单据 | 组织单据 |
| --- | --- | --- |
| 待生效、没有尝试过 | 直接终止 | 不变，拒绝 |
| 受阻、没有尝试过 | 直接终止，不要求永久失效 | 不变，要求永久失效 |
| 受阻、尝试过 | 同一事务内完成封止，再终止 | 不变，等回执 |
| 正在核对结果 | 拒绝 | 不变，拒绝 |

- **为什么人事可以在本地封止。** 人事的写库和执行状态在同一个数据库里。持有企业授权锁时，这张修订没有 `hcm_per_effect`、没有对应的任职和占用实占行、状态也不是核对中，就能确定没有生效；终止后原指令的编号不能再派发，以后也不会生效。组织单据会发往外部，不能这样判断。
- 依据 `evidence_ref` 填处理记录的摘要，满足 `ck_hcm_execution_check`，不用改这条约束。
- 用到的地方：处理人终止、未到岗两人取消、待生效异动两人取消、改到岗日期、离职改日期和取消离职批准后终止原指令。都走同一个函数。
- 同一事务里释放预占一次、清空在办键、写事件。
- 要改的旧断言如下。理由都是规则变了，不是放宽测试：

| 旧测试 | 现在断言 | 改为 |
| --- | --- | --- |
| `server/per_execution_lifecycle_test.go` 的 `TestPERExecutionRestore` | 受阻后没有永久失效证明，终止返回 403 | 有权处理人写原因可以终止。恢复部分不变 |
| 同文件 `TestPERExecutionCancel` | 没有失效证明的取消返回 403；有证明也只记意图，仍待生效、占用保留 | 一人登记未到岗，另一人确认后直接终止并释放。只登记时占用仍保留 |
| 同文件 `TestPERExecutionEnd`（含 `verifyEnd`） | 终止后可以 REOPEN 出第 2 个修订 | 新单据 REOPEN 被拒，改走按原内容重新填写。终止并释放、经办人不能终止这两条保留 |
| `server/per_execution_seal_test.go` | 尝试过的，终止后占用仍为 HELD，要等封止回执 | 同一事务内封止并释放。核对中仍不能终止 |
| `server/per_execution_handoff_test.go` | 别人 REOPEN 后内容被清空 | 新单据 REOPEN 被拒。接手只限待提交的单据，内容和材料保留 |
| `server/per_acceptance_authority_execution_test.go` 的 `TestPERAcceptanceAuthorityCancelExpiryInProcess` | 取消要到生效日先受阻，再由独立人员终止 | 第二人确认时就终止。只释放一次、重放结果相同这两条保留 |

- 组织回归：`server/workflow_permanent_test.go`、`flow/execution_test.go` 的 `TestExecutionTermination` 等原断言一条不改，另加“组织单据传了人事标志也被拒绝”。

**终止以后（M8）。** 原单固定为已取消。`directory/personnel_execution_closing.go` 的 `reopen` 对新单据停用，只对旧单据保留到旧单清完。入职走“按原内容重新填写”，异动和离职重新办理，经办人已离职的由别人从头填写。


1. 原审批人失权但单据仍是 PENDING 的，读取时现算为卡住，不先改库。这样原审批人恢复权限后，单据自然回到其待办。
2. 列表返回卡在哪一步、原因、时长和能用的按钮。现在 `personnel_execution_desk.go:37` 总是同时列出恢复和终止，改为按实际情况返回。
3. 候选人按原规则重算，去掉经办人、员工本人、已核准编制的人和没有权限的人。入职单换人后仍要至少一位有 `view_id_file`。
4. 处理人不能是本单经办人，也不能是员工本人。已同意的步骤不重来，编制继续占着。
5. 正在核对结果的，两个按钮都不返回。
6. 原经办人已离职的，不返回“继续办理”，因为执行要核对原办理人。终止后由别的 HR 重新办理，重新填写并上传。
7. 每次处理带期望版本，两人同时处理只有一人成功，都写入 `hcm_event`。

**待生效异动的取消** 用 `hcm_per_confirm` 的 CANCEL：一人写原因登记，另一位有权的人确认后终止并释放编制。经办人可以登记，不能当第二人。员工本人都不能做。

验证：P12、P22、P32、P33、P35、P48；四种状态各终止一次；尝试过又受阻的终止后编制立即空出；候选人为零、一、多位；临时失权后恢复；两人同时处理；核对中不能办。

### 14.8 新增接口的用途

只写用途，字段和路径在接口文档阶段定。

| 分组 | 用途 |
| --- | --- |
| 单据 | 新建、保存、读取、删除、提交、接手、按原内容重新填写；三个列表；单据详情 |
| 辅助 | 选员工并返回当前情况；编制余量；重复检查；名称和选项 |
| 敏感内容 | 看手机号、看证件号、打开身份证原件 |
| 材料 | 上传、替换、删除 |
| 工作台 | 我的待办、我发起的、我已办理、同名核对、卡住的单据、现在能审批的人、处理卡住 |
| 现场确认 | 已到岗、登记未到岗、第二人确认或退回、提出改日期、登记和确认取消异动 |
| 离职 | 提出改日期、提出取消、已离职更正、填写交接 |
| 导入、导出 | 新模板、未完成批次、我的导出记录 |
| 修改资料 | 改手机号；提交姓名或证件的修改 |
| 在职员工录入 | 模板、上传、检查结果、提交核对、逐人核对、进度 |

规则和算薪资料没有接口，用[配置命令](#c-config)。

已有的同意、退回、撤回接口沿用，内部改为按步骤核权。

### 14.9 上线先后

只说明依赖，不是开发计划。

1. 先在隔离库试装 0011 并跑通“入职 → 离职 → 回同一家公司换门店”。然后是加密、中间件、终止改造，其他功能都依赖它们。
2. 规则和算薪资料核对，早于任何提交。没有工号规则、审批规则或算薪资料的公司不能办入职。
3. 草稿、比对、材料、编制、三步审批、到岗和列表一起开放，缺一项就办不完一次入职。
4. 卡住的单据和入职同时开放，否则审批人离职后没有出口。
5. 异动、离职、合并依次开放。导入依赖入职草稿和编制余量。在职员工录入要在正式启用之前完成，并早于第一张新入职单取号。花名册可以单独先上，新字段随对应功能补齐。

上线前先清点没办完的旧单，见[列表](#c-list)。

上线前要由客户准备：各公司工号格式和当前最大号、启用日期和锁定期、在职员工名单、岗位编制数、算薪资料、审批人和授权、密钥及其保管人。

### 14.10 对需求和用例的影响

| 需求 | 涉及本节 | 影响 |
| --- | --- | --- |
| PER-01 | 工号、合并、在职录入 | 永久号规则不变。工号由系统生成，换版不停办，在职员工沿用原号 |
| PER-02 | 重复员工、合并、修改资料 | 不再要求核准来源。同名逐位核对。改名和换门店不影响重新入职 |
| PER-03 | 编制、部门、审批 | 每段可以不占用编制，但要有原因和核准 |
| PER-04 | 花名册、导出 | 固定按人统计，增加页签和字段 |
| PER-05 | 加密、花名册、详情 | 完整号码单独授权并留记录 |
| PER-06 | 填写、材料、编制、审批、到岗、卡住 | 到岗确认后自动完成，未到岗两人取消 |
| PER-07 | 填写、审批、兼岗、卡住 | HR 直接填写，跨店三步。增加结束兼岗、支援提前结束、变更用工类型 |
| PER-08 | 离职 | 增加待离职改日期和取消、自加交接事项 |
| PER-09 | 导入 | 一人一行，只办新员工，确认后是草稿 |

| 用例 | 影响 |
| --- | --- |
| P01、P02、P17 | 加验逐位同名核对、步骤间回避 |
| P04、P05、P22、P25、P27、P30 | 按提交先占、三步审批、自动入职和两人取消验收，**通过条件改变** |
| P06 至 P08、P10、P11、P19、P21、P23 | 计算规则不变，加验新字段和页签 |
| P09 及 P08、P19、P21、P23 的算薪部分 | 移到薪酬模块 |
| P12、P20、P28、P32、P33 | 加验多人待办、终止和继续办理。终止的**通过条件改变** |
| P13、P14、P31 | 加验工号沿用、改日期、取消、交接 |
| P15、P16、P24 | 改按新模板，**通过条件改变** |
| P26、P29 | 验加密、留记录和原件权限 |
| P34 至 P48 | 新增，对应本版补的规则。P40 至 P45、P48 随用户决定调整 |
| P03、P18 | 结果不变 |

### 14.11 待定和未核实

当时待决定的 8 件事见 `bf21dee` 的 PRD v0.8 第 6.14 节第 894～901 行。前 3 件不影响表结构。后 5 件先按建议写，否决时这样退回：

| 决定 | 否决后去掉什么 |
| --- | --- |
| 4 在职录入 | 去掉[在职录入](#c-enroll)和 `hired_on`。已有员工不补录就查不出老员工，要另定办法 |
| 5 多人待办 | `ck_hcm_task_check` 不重建，改回由处理人选定一位 |
| 6 修改资料 | 去掉[修改资料](#c-identity)和 `hcm_per_secret.command_id` |
| 7 结束兼岗、支援 | 去掉两种类型，兼岗结束日期改为必填 |
| 8 变更用工类型 | 去掉[该类型](#c-relation)，`ck_per_term` 不重建 |

由已通过规则推出、不再询问的：密钥缺失时停办；身份证文件也加密；改日期另建关联单据而不改已批准内容；旧的来源式新建接口停用；旧数据不回填。

尚未核实：

- 本节对 M1 至 M7 的判断来自阅读源码和迁移脚本，没有实际复现。
- 0011 没有写出，也没有在数据库试装。新约束和现有触发器能否同时成立，要在隔离库里验证。
- 没有查看真实环境的占用记录。如果已有不按岗位编号命名的名额键，要先对应到岗位才能算准余量。
- `hcm_per_docket` 对列表耗时的改善没有实测。
- 算薪资料一份能覆盖多大范围，没有逐键核对 `personnel_onboard_coverage.go` 的全部要求。
- 每人固定占 1 个编制后，兼职工的 FTE 也按 1 写入。算薪是否需要更细的数值，留给薪酬模块。
- 从启用日期开始建雇佣和主岗，组织版本是否都覆盖到启用日期，要用真实组织数据核对。
- 接手时在原单上换经办人开新修订，现有修订表的触发器和防重检查是否允许，要在隔离库验证。
- 修改证件借用 NUMBER 类更正明细，现有读取更正记录的代码是否会误当成改工号，要逐处核对。
- 旧数据的 `relation_kind` 有哪些取值，没有查看真实库。
- 多人待办实时计算“谁能看到”，在 1 万人数据量下的耗时没有实测。
- 加密后 1 万行导入能否仍在 60 秒内，没有实测。
- v0.3 经过独立审查第 1 轮，没有通过。v0.4 按意见修改后只由编写者自查，还没有复审。
