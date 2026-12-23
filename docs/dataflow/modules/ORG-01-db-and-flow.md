> 01 界面整改批准依据为 [v0.2](../../prd/modules/ORG-01-组织与权限界面整改-v0.2-prd.md)。旧版评审和计划中有关 v0.3 的表述仅为历史记录。当前范围见[交付与待验项](../../handoff/01-验收范围.md)。

# 01 组织与权限界面整改 · 数据库与数据流增量设计

**2026-12-21　v0.1　T3 待独立复核与用户评审**
[签认 PRD v0.3](../../prd/modules/ORG-01-组织与权限界面整改-prd.md) · [确认及审查原件](../../prd/modules/ORG-01-组织与权限界面整改-review.md) · [总 PRD 01 增补](../../prd/backend-prd.md) · [项目蓝图](../../architecture/HR-技术蓝图.md)

需求方对 v0.3 的原话为“通过，保持现有权限，进入下一阶段”。本稿请单独决定是否同意在原接口内增加只读的账套时间信息、本人业务日和结构化成员授权预览。**不增表、不改存量数据、不加查询入口、不扩权。** 当前无设计签认、后端计划或新增接口验收。本稿字段只用于设计评审。

## 1. 为什么需要补数

以 `开发分支`、`[校验摘要]` 加 2026-12-21 本地工作树静态核对。签认 PRD 的 SHA-256 为 `[校验摘要]`。HEAD 单独不能复原工作树。按 [0011 选账整合契约](../../endpoints/modules/PLAT-205963-入口承接.md#books-contract) 和 418422 隔离联验（参考文件未收录）判定已交付范围。隔离验收不代表客户切换或本轮用例通过。

| 需求 | 已有依据与缺口 | 归属 |
| --- | --- | --- |
| 01-01 切账 | [账套](../../endpoints/modules/PLAT-205963-企业账套.md)可查当前选择，切换后轮换凭据。服务端 [切账](../../../src/backend/app/admin/service/internal/identity/book.go)与[续期](../../../src/backend/app/admin/service/internal/identity/lifecycle.go)淘汰原凭据对，内部选择代次不下发 | 现契约。客户端识别本次登录、切账及请求先后，授权仍以服务端核验为准。真实写入时序另取证 |
| 01-02 失权及重选 | [选账读取](../../../src/backend/app/admin/service/internal/service/books.go)与[原选择失效](../../../src/backend/app/admin/service/internal/identity/book_access.go)能区分已选失效。待选时的断网只有客户端知道。本人范围成功可为空，拒绝、故障独立 | 现契约。只修状态与重查。缺少时区不改变已验空集和错误分支 |
| 01-03 名称与时刻 | [企业用户](../../endpoints/modules/PLAT-205963-企业用户.md)、[本人范围](../../endpoints/modules/PLAT-api-and-sequence.md)、[个人直授](../../endpoints/modules/PLAT-205963-五维授权.md)。角色分配影响为两列字符串，原单、可编辑段和本人有效期语义各异 | **需本稿**。新增只读上下文、结构化影响、本人业务日。个人直授原单和撤销仍读原接口 |
| 01-04 抽屉 | [岗位](../../endpoints/modules/ORG-api-and-sequence.md)、[企业角色](../../endpoints/modules/PLAT-205963-企业角色.md)及[组织意图](../../endpoints/modules/ORG-205963-组织版本.md)沿用原操作 | 现契约。键盘、未保存提示和焦点均属界面行为 |
| 01-05 HR 只读 | [组织只读树](../../endpoints/modules/ORG-205963-组织版本.md)有受限、历史、负责人和管理标志。[裁剪逻辑](../../../src/backend/app/admin/service/internal/directory/org_visible.go)会删除不可见品牌和负责人 | 现契约。缺字段不猜原因。不补 HR 岗位、人员、负责人资格，不接入人事模块 |
| 01-06 本人工作台 | 本人范围只给有效条件。[获权案例](../../endpoints/modules/PLAT-205963-五维授权.md)与[待办](../../endpoints/modules/PLAT-205963-审批与执行.md)具备各自的列表和重验入口，无法普遍证明与某行范围一一对应 | 动作、返回、分区状态用现契约。首条正常范围的本账时间与日期依赖本稿。无可靠关联保持分区 |
| 01-07 可达性 | 现有列表、表单和权限可独立覆盖长名、固定操作、500 字事由和校验 | 现契约。布局不改载荷或授权条件，接入新预览后须重验 |

**时区来源。** [WorkDesk](../../../src/backend/app/admin/service/internal/directory/workflow_desk.go) 有 bookId、zone，但[工作流会话](../../../src/backend/app/admin/service/internal/directory/workflow_session.go)另核资格、规则和资料。[AccessPanel](../../../src/backend/app/admin/service/internal/directory/access_panel.go) 有 bookId、timeZone，但属于获权经办人对目标用户的查询。二者不能覆盖仅有本人范围的账号、未启用流程或独立故障。组织树 timeZone 来自企业日历。候选摘要、本人范围原响应和成员编辑也未统一提供账套时区。禁止借其他业务接口补时区、固定上海偏移或依赖浏览器本地设置。

**预览来源。** [原影响](../../../src/backend/app/admin/service/internal/allocation/preview.go) 的 until 取申请，before、after 由[旧选择与期间](../../../src/backend/app/admin/service/internal/allocation/impact_time.go)和[新选择](../../../src/backend/app/admin/service/internal/allocation/choices.go)拼接。名称允许数字和括号，标签含类别、键、限制及时间。按分隔符反解既不能证明同名对象，也会丢失逐项收紧的期限。用户详情的 [EditorAssignment](../../../src/backend/app/admin/service/internal/directory/editor_read.go)保留原定截止及撤销，而[编辑回显](../../../src/backend/app/admin/service/internal/scopeview/assignments.go)可能已经取二者较早值。本人 [当前条件](../../../src/backend/app/admin/service/internal/scopeproof/current.go)内部已有 First、Last 和逐行截止，[返回层](../../../src/backend/app/admin/service/internal/allocation/read.go)未输出这两个业务日。

## 2. 存储与一致性

PostgreSQL 仍由 Ent 管理。下表为现有读取依据，字段含义沿用 [公共类型](../../../src/backend/app/admin/service/internal/data/ent/schema/hcm_common.go)、[授权模型](../../../src/backend/app/admin/service/internal/data/ent/schema/hcm_identity.go)、[直授模型](../../../src/backend/app/admin/service/internal/data/ent/schema/hcm_direct_grant.go)、[复合外键](../../../src/backend/app/admin/service/internal/data/migrations/0002_identity.sql)及[直授约束](../../../src/backend/app/admin/service/internal/data/migrations/0006_direct.sql)。不增加列、默认值、外键、索引、缓存表、迁移或历史回填。

| 现有表 | 键、类型与含义 | 查询、版本和默认值 |
| --- | --- | --- |
| hcm_book | id bigint 主键，tenant_id bigint 企业，time_zone varchar(64) 必填无默认，status 默认 DISABLED | 只读当前登录企业下有效已选账套，按 (tenant_id,id) 唯一键。禁止扫描所有候选取时区 |
| hcm_tenant_guard | tenant_id bigint 主键，version bigint 默认 1 | 企业配置并发控制。读不推进版本，确认沿用写锁及原期望版本 |
| hcm_assignment | id bigint 主键，tenant_id、book_id 复合引用账套，membership_id、binding_id、role_id bigint 分别限定成员、绑定与角色。binding_id 可空，不能拿旧身份代替当前绑定 | ix_hcm_assignment_2 按企业、账套、成员、角色和起点读取，多个不可无损表示的段仍冲突 |
| hcm_grant、hcm_member_scope | 各有 id bigint 主键和同账引用。范围的 assignment_id、grant_id 各与企业、账套、role_id 一并外键校验。scope_kind varchar(24)、scope_key、source_version、可空 group_key 各 varchar(64)，date_from、date_to 为 date | 沿用 ux_hcm_grant_2 规则修订唯一约束及 ix_hcm_member_scope_1 检索。无条件不默认全选，include_children 默认 false |
| hcm_direct_grant | id bigint 主键，同账引用。user_id、membership_id、binding_id bigint，item_id、object_id、source_version 各 varchar(64)，effect 区分允许与拒绝，适用日期为 date | ix_hcm_direct_member 限定企业、账套、成员和截止。独立核对原件、版本和撤销，不构造角色 |
| [directory_changes](../../../src/backend/app/admin/service/internal/data/ent/schema/directory_change.go) | 企业用户编辑、组织意图沿用目录回执。id 为 int64 提交版本，request_key 最长 128，digest 最长 64，created_at 默认当前时刻 | (tenant_id,actor_id,request_key) 唯一。先按当前权限核实同号回执，同号异义拒绝。目录、授权、审计和版本同事务，预演回滚 |
| [hcm_command 与 hcm_event](../../../src/backend/app/admin/service/internal/data/migrations/0003_flow.sql) | 个人直授沿用原命令，按企业、账套、经办者、动作、对象与请求号唯一。事件沿用原对象、版本及结果 | 保留 ux_hcm_command_request 和原审计关系。新展示查询不新增业务成功事件，确认才产生有效变更 |

四类授权事实的 version 为 bigint 默认 1，valid_from、valid_until 为必填 timestamptz 无默认，revoked_at 可空。日期含首尾，授权时刻含起不含止。平台标识在上述扩展表用 bigint 存储并受正 uint32 范围约束。人员身份、角色状态、组织生效版本和目录按原读链批量取得。核准事项、对象、组别限制来自[现有受控目录](../../../src/backend/app/admin/service/internal/scopecatalog/catalog.go)，沿用企业、账套、目录版本、事项及对象的匹配约束。禁止扩展为跨账名录。

本人范围沿用只读可重复读事务和同一次判定时刻，读取前后均复验选择仍有效。账套与时区在获权事务内取同一行，复用已载入对象，必要时按唯一键追加一次查询。编辑、候选、预览各自复用现有事务与授权快照。目录按本次读取建立内存索引，整批角色一次加载，不逐人、逐行查时区、对象或权限。不在不同请求间复用授权结论。后端验收须比较单行与多行查询次数、事务回滚及锁竞争，出现随行数线性增加的查询即不通过。

## 3. 拟补充的只读响应

以下序号按当前 [platform.proto](../../../src/backend/api/protos/hcm/service/v1/platform.proto) 和 [user_editor.proto](../../../src/backend/api/protos/hcm/service/v1/user_editor.proto) 的空闲位置提出，正式变更前须重核描述符。沿用现有 HCM 源消息与管理端 BFF，不改 RPC、路由、输入、写入字段、原字段号或错误码。仅选账整合模式下按原许可填充，其他装配不填。页面不能据此稿提前引用字段。

| 原获权响应 | 增量字段与拟用号 | 来源及空值 |
| --- | --- | --- |
| GET /admin/v1/hcm/my-scopes → PersonalScopes | 3 context，行 PersonalScope 增 11 dateFrom、12 dateTo，均为字符串日期 | 仅本人当前有效条件。日期来自该行 First、Last，不暴露其他来源主键、人员资料、撤销原因或新动作。合法空集仍可为空 |
| GET /admin/v1/hcm/allocations → AllocationView | 10 context | 原管理、转授权、目标与账套复核通过后返回。原 sourceVersion、guardVersion、角色、候选、limit、selected、usable 与日期不变 |
| GET /admin/v1/enterprise-users/editor → UserEditor | 8 context | 仅按现有企业用户读取权限，含获权新建空表单。已有 evaluatedAt 时与 context 同时点。分配及最近至多 50 条历史仍按原身份和当前账套裁剪 |
| POST /admin/v1/enterprise-users/editor/preview → UserEditImpact.allocations 中每个 AllocationImpact | 11 review，类型 MemberScopeReview | 仅成员 ASSIGN、REVOKE 投影，保留原字符串与人数。无成员变更不制造影响行。共用消息的其他调用不扩大字段可见性，不重开旧 LIMIT 入口 |

**context** 为只读消息 ScopeContext，字段 1 bookId 为正十进制字符串，2 timeZone 为 hcm_book.time_zone 的有效 IANA 名称，3 evaluatedAt 仅在三个 GET 读取结果中提供，为服务端同次核验时刻的 RFC3339 字符串，保留原精度。预演和确认生成的 review.context 均只填前两项。只在身份、企业和当前选择一致时返回。空、Local、无法加载的时区均不可当成有效名称。查不到资格按原 401、403 或隐藏规则。不能核实时沿用原失败路径，禁止把配置/读取失败伪装成个人空集。若仅展示上下文不可得，且其他字段能独立可靠计算，允许缺省 context 并保留无关结果。新端必须提示重试、阻止相关确认，不因此给出正常展示通过结论。

**MemberScopeReview** 为每个成员角色一份的只读核对结果。普通页面不显示协议字段名。

| 字段 | 类型与语义 |
| --- | --- |
| 1 context，2 roleId，3 action，4 sourceVersion | ScopeContext、uint32、string、string。当前账套、目标角色、分配或撤回、授权目录版本。与本次 UserEdit、企业版本及该角色的获权候选相符。角色名取原 roleName |
| 5 beforeRows，6 afterRows | repeated MemberScopeLine。按同一核准事项与对象顺序返回变更前后完整叶级条件。原 before、after 与各侧逐项同源。撤回后为空，未曾选过时前侧可空 |
| 7 beforeCount，8 afterCount | uint32。各侧实际完整行数。消息存在且整组校验通过时，按 ProtoJSON 解释省略的零和空数组。缺整份 review 不能推断无差异 |

MemberScopeLine 的 1 itemId、2 itemName、3 objectId、4 objectName、5 group、6 from、7 until、8 dateFrom、9 dateTo 均为 string，10 immediate 为 bool。每行以账套、角色、目录版本、事项、对象和附属组条件唯一核对，禁止用名称或行号关联。值取本来允许该经办人读取的核准对象，组别只沿用该对象的可见限制，不返回其他组。无组别才可省略 group。名称须用已核准业务名称，必要工资组限制仅在能核实其业务含义时展示。[原目录](../../../src/backend/app/admin/service/internal/scopecatalog/fields.go)对 group 仅校验文本长度及非空，不证明其为业务名称。只可展示经来源核实为公开业务名或合法业务编码的限制，不得将内部组键、类型或状态码直出。仅有内部键、缺核准名称或同名仍不能辨别时标明资料待核对，阻止相关确认并单列正常样本缺口。不得靠新增读权解决。

- **原值**从本次获权编辑视图还原，from 和 until 表示原可编辑分配段，可能因预约撤销而缩短。原定期限另据 EditorAssignment.until 或 DirectRecord.until 核验，revokedAt 只说明撤销。当次申请用原 AllocationImpact.from、until。撤回不伪造新期限。
- **新值**由同一次选择解算生成。预约填带偏移的 from，即时用 immediate 为真并省略 from，显示“确认后生效”。两种表达互斥。until 是该对象在本次预览核得的区间终点，保留组织归属可能造成的收紧，单独显示申请截止。dateFrom 和 dateTo 来自同一条件的业务日期。申请中两日均空时按原账套规则推导，核算结束日用截止前的最后一个有效时刻定位。无选中对象时不据空行扩权，仍核动作、角色、期限、人数及影响。
- **可授上限**只在各选中项可用、对象均在本项 limit、所需期限完整时，取相应 ScopeItem.until 最早值，并核对已获权的目标 Account.endAt 等更早限制。无有效交集不提供快捷选择。服务端仍逐项复验，不能以页面计算替代组织归属、绑定、目录和时间校验。
- **当前结果**只用实时查到的有效授权行。本人 until 取[角色条件最早失效点](../../../src/backend/app/admin/service/internal/scopeproof/period.go)或[直授独立窗口](../../../src/backend/app/admin/service/internal/scopeproof/direct.go)，不得把原编辑段当成现时访问许可。详情只有原分配时只标原定期限。受权回读 AccessPanel.current 时仅按可证明的来源展示。本人、案例和待办保持独立，无需建立新关联表或给普通用户下发内部来源号。

**确认的一致性。** 在[同批角色判定](../../../src/backend/app/admin/service/internal/allocation/editor_batch.go)内从旧选择及新解算结果同时生成原文和结构行，禁止反解文本。各角色独立冻结，比较动作、账套、选账代次、目标身份、目录、角色、名称、对象、组别、时区、业务日、区间及影响。[企业编辑](../../../src/backend/app/admin/service/internal/directory/editor.go)的 freeze 对完整影响做确定性序列化。预演与锁内确认必须以完全一致的规则生成 review，禁止写入动态 evaluatedAt、预演临时主键或即时确认时才有的实际起点，但即时标志和推导日期参与核对。客户端核对每侧行数、唯一性、角色集合、版本、差异及原影响条数，缺项、重复、额外对象或冲突均不得确认。原预览后端重算仍是最终裁定。写入只发送原 UserEdit，禁止回传新增展示消息。原幂等键和持久化请求摘要不因新增响应或读时钟改变。新建或换绑时仍仅从本次明确选择产生新条件，不读取或复制旧身份范围。若旧影响需要展示，沿用原获权清退统计。

## 4. 数据流与状态

```mermaid
flowchart TD
    A[已登录并核实选择] --> B{按原入口核权}
    B -->|本人| C[同账只读快照与当前条件]
    B -->|获权经办| D[企业用户与分配上限]
    B -->|拒绝或失效| X[清空受限结果并复核]
    C --> E[本人行及账套时区]
    D --> F[原申请和版本进入预演事务]
    F --> G[同一解算生成原影响及结构行并回滚]
    G --> H{时区和差异核对一致}
    H -->|否| X
    H -->|是且本人确认| I[原请求在锁内复验并按原号办理]
    I --> J[原单回执和授权事实]
    J -->|重新核权| B
```

```mermaid
stateDiagram-v2
    [*] --> Verifying
    Verifying --> Editing: 获权且时间上下文可信
    Verifying --> Restricted: 失权或上下文不可核实
    Editing --> Reviewing: 原申请预演成功且影响完整
    Reviewing --> Editing: 取消或修改后废弃原预览
    Reviewing --> Verifying: 过期或版本变化
    Reviewing --> Applying: 原请求确认一次
    Applying --> Readback: 已受理
    Applying --> Uncertain: 未知结果
    Uncertain --> Readback: 获权环境按原号查实
    Applying --> Verifying: 版本冲突或明确拒绝
    Readback --> Verifying: 按新快照重读
    Restricted --> Verifying: 主动重核
```

**任意状态的优先规则。** 切账、身份失效或撤权时先遮蔽并废弃相关页面结果。旧写入按服务端收到与提交时点核对，不能丢弃已提交事实。续期不等于切账。重新进入原账须重新预览未受理事项，历史回执按现有权限定向查证。只读回查失败不重发写入。审批、直存、人员绑定与管理员交接仍走各自原路径。

**时间与失效。** 编辑、预览、详情、本人按已选账套及各自响应核对 context，原已获权同账来源若矛盾则停用相关时间展示和提交并提示重查。输入按账套日历解释，遇夏令时缺口拒绝，重叠时须明确有效偏移后回算验证。日期值不按浏览器时区平移。跨日、非整点及秒以下精度不得向后舍入。以服务器时间和请求耗时保守安排到期遮蔽，重新聚焦、时钟异常或恢复即重核，不以客户端时钟延长资格。最早到期后独立有效权限按新回读继续。

## 5. 兼容、拒绝与恢复

1. 只增可选响应。旧客户端仍读原字段并按原请求提交，旧成员请求、原回执、预设和企业自定义角色不变。原用户编辑预览在原进程内十分钟有效，升级或重启失去旧预览时要求重新预览，已受理命令不得重做。动态投影与原请求去重分开。后端若须调整未受理预览摘要，应同时更新预览及锁内重算，不能改写历史回执或放宽校验。
2. 新端接旧服务、字段缺省或同账来源矛盾时，只保留能独立核实的显示和动作。缺展示依据时提示“账套时区暂时无法核对，请重试”或“资料待核对”，不得展示拼接原文、从草稿伪造影响或继续相关确认。该异常保护不计正常路径通过。回退应先撤回依赖新字段的端，再还原只读投影。停用前核清在途请求和回执，不删数据，不回滚已生效事实。
3. 沿用接口各自的 400 字段校验、401 认证、403 失权、404 隐藏、409 冲突重读、410 已停用、429 限流和服务异常处理，不承诺每个接口产生所有状态。当前代次才可改变会话。失败不带出他人资料、隐藏字段、核准文件路径或令牌。
4. 无新入口、授权、开关或持久化副本。所有输入与输出按既有 schema 验证、转义。保留原分页、排序、批量读取、限频和防重。只留脱敏事件、状态、请求摘要和版本，禁止输出凭据、完整请求、个人正文或真实数据。不得把同一成员的不同角色、直授、拒绝或不同时段合并为一笔授权。

## 6. 设计复核与交接判据

| 复核对象 | 必须能证明的结果 |
| --- | --- |
| 正常授予 | 使用既有全企业及转授权资格，角色成员选多店中的一家。对照真实编辑、预览、用户详情、本人范围与库内同一来源和版本，四处名称可辨，含义相同时截止相同。指定期限、至可授上限、预约与即时分别核验 |
| 时间反例 | 上海 10:00Z 对应当地 18:00。原定 18:00、16:00 预约撤销、另一独立授权至 20:00，分有无独立授权验 15:59:59、16:00、18:00 和 20:00。原单不变，当前截止和真实访问按各自来源判定。另验跨日、非上海账套、浏览器上海与纽约、夏令时缺口及重叠、单日、精度、时区缺失无效和冲突 |
| 完整性与隐私 | 同名同店、名称含括号、跨事项同对象、两种工资组限制、来源变化、撤回后空、缺行和伪造差异各有对照。超安全整数原样。本人无办理入口也能展示正常时间，不新增权限查询。跨秒即时确认在业务条件未变时仍能通过，跨日导致业务日期变化须重做预览。旧端、新端、无绑定、换绑、仅分店、越权、无管理资格、跨账、目录变化逐项核对 |
| 一致性 | 同请求只生效一次，异义、过期版本、切回原账旧预览均拒绝，审批与负责人原规则不变。核验数据库事实、原受理号、成功事件与拒绝记录。任一真实环节缺失记阻塞 |
| 验收口径 | 隔离 PostgreSQL、生成描述符、OpenAPI、生成客户端、真实 HTTP、并发及存储回读同版本逐项一致，旧契约测试等强保留。既有组别键无可核实业务含义时需取得原目录批准资料，不新增猜测映射。来源对照由已获权审计和隔离库完成，无法证明时不能签署正常通过 |

本稿遵照 [T3](../../../.harness/skills/module-dev-lifecycle/SKILL.md)。请独立复核上述来源、必要性、可见性、兼容与回退，再由用户明确是否通过**本设计版本**。批准后才能另编受依赖后端计划，计划再交用户评审。后端实际通过隔离验收后更新正式契约，前端才可据其编制对应计划并再次报审。01-03a、01-03b、01-06a 的正常时区结果和保留 B 的完整授权回归均留在此依赖链。现有契约的[独立前端计划](../../../plans/351322-20261221-plan.md)不以本稿字段作为输入。
