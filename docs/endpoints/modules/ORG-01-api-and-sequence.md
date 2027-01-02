> 01 界面整改批准依据为 [v0.2](../../prd/modules/ORG-01-组织与权限界面整改-v0.2-prd.md)。旧版评审和计划中有关 v0.3 的表述仅为历史记录。当前范围见[交付与待验项](../../handoff/01-验收范围.md)。

# ORG-01 · 选账、本人范围和成员授权接口

2026-12-21 · 后端 638767 · 01-01、01-02、01-03

[平台入口](PLAT-api-and-sequence.md) · [企业账套](PLAT-205963-企业账套.md) · [企业用户](PLAT-205963-企业用户.md) · [五维授权](PLAT-205963-五维授权.md) · [入口承接](PLAT-205963-入口承接.md) · 逐口验收（内部材料未收录）

本次只给原有三种读取响应补充账套时间依据，给企业用户编辑预览补充成员核对行。办理权限、请求、回执、令牌、预览缓存、事务和存储规则不变。服务只返回当前获权的结果。判断某个动作是否可执行仍须调用相应原入口。

## 版本和证据范围

| 核验对象 | SHA-256 | 结论 |
| --- | --- | --- |
| [合并 OpenAPI](../../../src/backend/api/openapi/openapi.yaml) | `[校验摘要]` | 本文对齐的文件。已核 54 件双生成结果和 TS 镜像（内部材料未收录） |
| 01 实测版 OpenAPI | `[校验摘要]` | 下列 HTTP、数据库及审计来自这版协议。离线 Swagger UI 逐口展开。与合并版全部原路径和类型逐节点相同 |
| 01 源码清单 | `[校验摘要]` | 实服候选和命令指纹（内部材料未收录）及全检（内部材料未收录） |
| 独立集成构建 | `[校验摘要]` | 合并版另有 02 的三个 roster 路径和五个 Personnel 类型。只换协议时缺 PersonnelDetail，配套原实现构建通过。02 业务未实测 |

离线核对使用逐次请求与库前后值（内部材料未收录）、响应及判定（内部材料未收录）、日志指纹（内部材料未收录）、工具和探针指纹（内部材料未收录）、停用审计（内部材料未收录）和获权审计（内部材料未收录）。样本编号和日志行可在表内定位。以下 JSON 是脱敏字段示例，部分只摘录相关字段。示例内所选编号、时刻及版本不能跨样本拼成申请，也不能复制到在用系统。

## 通用约定

- 路由前缀为 `/admin/v1`。管理 BFF 的[范围绑定](../../../src/backend/api/protos/admin/service/v1/i_hcm.proto)与[编辑绑定](../../../src/backend/api/protos/admin/service/v1/i_enterprise_users.proto)分别采用下列 GET 查询与 POST 整单 JSON。登录后使用 `Authorization: Bearer <本次访问凭据>`，POST 使用 `application/json`。企业、经办人、人员、账套和权限从当前会话与服务端事实取得。所有七口均无分页参数。关联的目录列表延续原分页，从 1 开始，默认 20，上限 100。
- JSON 字段按 [platform.proto](../../../src/backend/api/protos/hcm/service/v1/platform.proto)、[user_editor.proto](../../../src/backend/api/protos/hcm/service/v1/user_editor.proto) 和 [directory.proto](../../../src/backend/api/protos/identity/service/v1/directory.proto) 映射。int64、uint64 在线上传十进制字符串，原 string 版号保持字符串，uint32 传整数。本人行 roleId 是 int64，候选、核对和编辑段的 roleId 是 uint32。live6 真实读回 `"9007199254740993"`，禁止先转 JS Number 再转回。空列表、零值、空字符串和缺少可选消息须分开处理。ProtoJSON 可省略默认值，实际网关也可能输出 0、false、空串、空数组或 null。没有完整响应前，不能按默认值展示。
- `ScopeContext` 的 bookId#1 为十进制字符串，timeZone#2 为账套 IANA 时区，evaluatedAt#3 为读取判定瞬间。三次独立读取的判定时刻可不同。预演的 review.context 只核账套与时区，动态 evaluatedAt 留空，不进入请求。换账、更换身份或已知权限变化时，停止沿用原上下文。没有时区依据时禁止按浏览器时区或固定上海时间推算。
- 授权时刻使用有偏移量的 RFC3339。输出按 UTC RFC3339Nano，可有小数秒，保留原精度。区间含 from、不含 until，即时开始由确认时钟确定。业务日期为 `YYYY-MM-DD`，首尾均含，同日有效。未填两日时按账套当地开始日和不含截止前的最后有效瞬间推导，午夜截止属于前一天。业务日和时刻两项均须成立。已有原单、预约撤销、可编辑终点、拟授逐行终点和当前生效终点分开读取。

## 三个读取入口

### GET /admin/v1/hcm/my-scopes

本人在当前账套读取，无请求字段。员工无需管理权，不能传目标人员。服务在同一读取事务中核对会话、绑定、成员和直授、有效期、拒绝与组织条件。独立获权的管理员没有本人业务行时仍可成功返回 0。401、403、503 和传输失败均不构成空集。未选账应核对 books，再按登录状态选账。

`PersonalScopes.context = 3`。items#1 是有效来源行，total#2 为行数。每行含 roleId、roleName、itemId、itemName、objectId、objectName、kind、key、group、until，以及 `PersonalScope.dateFrom = 11` 和 `PersonalScope.dateTo = 12`。个人直授可以没有角色，不按同门店合并。行内不增加原单号、授权操作或其他用户信息。live4 的管理员空集与 503 后恢复、hidden-1 的未选、live6 的停用和 shanghai-1 的双来源均有独立对照。

```json
{"items":[],"total":"0","context":{"bookId":"1","timeZone":"Asia/Shanghai","evaluatedAt":"2026-12-21T14:55:19.1105314Z"}}
```

### GET /admin/v1/hcm/allocations

查询 `?roleId=5&userId=3`。正整数 roleId 必填，userId 可省，0 表示只读角色上限。须有当前账套的管理与转授权依据，目录、角色、人员及映射同时适用。无目标不返回成员选择。指定账号查无本账记录时，仅完整持有初始账、组织根和全部启用账套管理资格的经办人可在原事务中复验。权限不足仍隐藏目标。见 hidden-1 的 200→404 对照。

`AllocationView.context = 10`。其余字段为 roleId、userId、guardVersion、roleName、assigned、from、until、items、sourceVersion。每个 ScopeItem 带 id、name、objects、limit、selected、until、usable、dateFrom、dateTo。对象由 id、name、kind、key、group 描述。limit 和 selected 是本事项下的对象标识列表。以 usable 和上限、有效期、成员期限及组织收紧后的交集核准。不得拼接两个事项的对象或自动全选。无效角色 400，缺资格 403，隐藏 404，冲突 409，按下表重查。

```json
{"roleId":5,"roleName":"排班核对员","sourceVersion":"v1","items":[{"id":"view","name":"排班查看","limit":["a","b"],"selected":["a"],"usable":true}],"context":{"bookId":"1","timeZone":"Asia/Shanghai"}}
```

### GET /admin/v1/enterprise-users/editor

新建时省略 userId，读取已有用户传 `?userId=3`。仅选账装配注册，要求初始账、全企业范围、有效管理资格、用户目录读写权限，涉及角色须有角色目录权限。未获权或不可见时不返回详情。新建不预建账号。已有账号的顶层 evaluatedAt 和 context.evaluatedAt 必须同源。

`UserEditor.context = 8`。guardVersion 为企业版本。account 含账号 id、username、realname、status、version、roles、personKey、startAt、endAt、boundAt 和未结束分配数 assignments。administrator 给出管理员窗口、可办动作和覆盖上限。bindings 为人员键及 boundAt、endedAt。当前成员的 assignments 含预约和预约撤回。previousAssignments 只取当前绑定已结束的最近 50 条，按更新时间再按编号倒序。两组分配均含 roleId、from、until、revokedAt，原截止与提前撤销分列。历史不能当作有效资格。新建、首次关联和换绑均重新取角色上限并明确选择。history-1 逐项校验了 52 取 50 和换绑隔离。

```json
{"guardVersion":"9","assignments":[{"roleId":5,"until":"2026-12-21T10:00:00Z","revokedAt":"2026-12-21T08:00:00Z"}],"context":{"bookId":"1","timeZone":"Asia/Shanghai"}}
```

## 企业用户整单办理

### POST /admin/v1/enterprise-users/editor/preview

沿用编辑权限，并逐项复核授权人、目标、同人限制及可授上限。提交 UserEdit，只有发生变化的业务动作进入整单。普通资料保留原直接保存路径。已有账号可按原资格选择 UNBIND、DISABLE 或 ENABLE。BIND、REBIND 改为[两人核对](PLAT-203216-账号对应员工.md)，这里返回 409 `ACCOUNT_LINK_REVIEW`，只保留该页列出的例外。开户用 `POST /users`，再提交核对。增设管理员、交接与原资格变更继续使用原管理员流程。

| 请求字段 | 约束和来源 |
| --- | --- |
| directory | 必须有 data 和 requestKey，业务请求号为 1～128 个 ASCII 可见非空格字符。创建时不传 id、expectedVersion 或更新掩码，使用原开户密文。编辑传 id 与最新目录 expectedVersion，data 内不传 id 或新口令 |
| directory.updateMask | 仅显式目录可编辑字段，纯业务办理传空 data、空掩码。status 不通过组合掩码变更，roleIds 是通用目录关系，不能与同角色业务分配重复 |
| guardVersion、accountVersion | 企业版本须大于零。已有用户另传身份版本 account.version，新建为零或省略，不能用目录版替代 |
| identityAction、personKey、reason | 关联或换绑须指定核准人员，未变身份不传人员键。原因必填，禁止首尾空白和 NUL，最多 500 个 Unicode 码点。live3 实测 500 通过、501 拒绝 |
| allocations[] | 每个正整数 roleId 至多一次。各项为 AllocationInput，带 action、roleId、sourceVersion 和本次 choices、from、until。只有身份不变、BIND、REBIND 可同时分配。子项 userId、requestKey、guardVersion、reason 可省，显式提供须与整单相同 |
| administrator | 沿用 AdminInput 的 action、userId、from、until、reason、guardVersion、requestKey。仅已有账号且不同时办理身份变更。不得给本人增权，须满足覆盖要求 |

ASSIGN 的 choices 以 itemId 分组，objectIds 仅传核准的本次选择。dateFrom、dateTo 按事项成对填报或同时留空。预约 from 不得早于办理时刻，立即生效省略 from，必填 until 且晚于开始。超出成员或事项上限拒绝。组织改隶可使逐行终点提前，改隶前没有有效交集则拒绝。REVOKE 指向已有分配，不能附带 choices、from 或 until。原申请缺失的展示信息不从文本解析或写回。

```json
{"directory":{"id":3,"data":{},"updateMask":[],"expectedVersion":"2","requestKey":"sample-01"},"guardVersion":"9","accountVersion":"2","reason":"人员职责调整","allocations":[{"action":"ASSIGN","roleId":5,"sourceVersion":"v1","until":"2026-12-21T16:12:41Z","choices":[{"itemId":"view","objectIds":["a"]}]}]}
```

UserEditImpact 返回 guardVersion、identity、allocations、administrator。身份核对分别给出原人员、拟关联人、清退数量和会话失效影响，管理员核对保留 gapBefore、gapAfter 与原期限。每个 AllocationImpact 保留 before、after、members、rules、tasks、roleName、from、until 和 guardVersion。成员分配和撤回增加 `AllocationImpact.review = 11`，不发独立下级票据。未涉及成员变化不构造核对行。

| 核对字段号 | 含义 |
| --- | --- |
| context#1、roleId#2、action#3、sourceVersion#4 | 同次预览的账套和目录依据，角色名沿用外层 roleName |
| beforeRows#5、afterRows#6、beforeCount#7、afterCount#8 | 当前可编辑段与拟授段。新增可无原段，撤回无拟授段，计数为 uint32。只有完整核对消息内的缺省侧才可按零处理 |
| 每行 itemId#1、itemName#2、objectId#3、objectName#4、group#5 | 按核准目录顺序。用事项和对象稳定编号区分同名，组限制只能使用原获权值。没有核准业务名时保留原依据和缺口，不把键改写成名称 |
| from#6、until#7、dateFrom#8、dateTo#9、immediate#10 | 即时拟授 immediate 为 true，from 为空，确认时取实际时钟。固定开始保留时刻。until 为逐条实际截止，业务日期独立保留。live7 的 17:00Z 原申请收紧至 16:00Z |

```json
{"allocations":[{"roleName":"排班核对员","review":{"context":{"bookId":"1","timeZone":"Asia/Shanghai"},"roleId":5,"action":"ASSIGN","sourceVersion":"v1","beforeCount":0,"beforeRows":[],"afterCount":1,"afterRows":[{"itemId":"view","itemName":"排班查看","objectId":"a","objectName":"分店（12）","group":"计时工资组","immediate":true,"until":"2026-12-21T16:12:41Z","dateFrom":"2026-12-21","dateTo":"2026-12-22"}]}}]}
```

### POST /admin/v1/enterprise-users/editor/apply

只发送预览时同一份 UserEdit，不追加 context、review、展示名称或独立票据。未受理预览在原进程有效 10 分钟，重启、过期、切账或授权依据变化需重新核验。服务在企业控制锁内复验身份、请求摘要、目录内容、版本与有效条件。预演事务回滚，成功确认在同一事务保存业务事实、命令、事件、版本与目录回执。响应为 DirectoryReceipt，id 是 uint32，version 是目录版本字符串。示例 `{"id":3,"version":"11"}`。回读详情、原单、候选及真实获权结果各按当前资格重新请求。

同一账套和经办身份下，同号同义只回读已受理结果。同号异义、另一个版本已胜、预演失效均不能再写入。确认响应中断时保存原输入及原号，原账重新核权，按原号核实已受理状态。不得自动换号或跨账重发。live4 双击得到同一版本 6，重启前后版本 11 相同。live5 等待超过 605 秒后未受理确认 409，重新预演才可成功。撤权先于锁内核验时，blocked-1 确认 403 且无新成功事实。

## 原有成员单笔入口

### POST /admin/v1/hcm/allocations/preview

在当前账套复验可转授权资格和目标人员，直接传 AllocationInput。正整数 roleId、userId、guardVersion、sourceVersion、requestKey、非空 reason 和 ASSIGN 或 REVOKE 必填。原单笔请求号同为可见 ASCII 1～128 字符。原因不能全空、含 NUL 或超过 500 码点。选择和期限沿用上面的原分配规则。返回 AllocationImpact 的原文、影响数、guardVersion 与 ticket，不返回 review。示例为脱敏请求。

```json
{"action":"ASSIGN","roleId":5,"userId":3,"guardVersion":"9","sourceVersion":"v1","requestKey":"sample-02","reason":"调整门店职责","until":"2026-12-21T16:10:00Z","choices":[{"itemId":"view","objectIds":["a"]}]}
```

### POST /admin/v1/hcm/allocations/change

仅用原单笔预览的 action、roleId、userId、requestKey、ticket 提交 AllocationConfirm。票据在当前进程有效 10 分钟，身份、目录与原请求须一致，再次核权。同号原票已受理时按原记录回读，受理回执提供 guardVersion、recordId 两个十进制字符串及 action。live3 重放 recordId 相同。live6 目录切版后预览及确认均 409。选账整合版 LIMIT 两口都返回 410，角色上限只走原企业角色模板。不得将旧票据转作编辑整单。

```json
{"action":"ASSIGN","roleId":5,"userId":3,"requestKey":"sample-02","ticket":"<本次预览返回值>"}
```
## 关联入口和时序

以下按当前获权调用，完整方法、路径、真实成功及拒绝次数见末表。新登录使用原 POST login 的 username、加密 password 与 grant_type，按返回 access_token、refresh_token、有效期保管。GET me 取当前用户。GET books 无输入，核 items、selectedId、mustReselect 和 openings。未选或必须重选时不能沿用旧值。scopeState 的 READY、RESTRICTED 和 UNAVAILABLE 分别表示可展示、受限与暂不可核实。enterpriseManagement 仍需菜单及动作授权。POST books/select 传字符串 bookId，成功后换用同次登录的新令牌对。POST refresh-token 传 grant_type=refresh_token 和原 refresh_token。任一路先成功，后到的原凭据不得复用。独立登录的选择不随之更改。

```mermaid
sequenceDiagram
    participant A as 标签甲
    participant B as 标签乙
    participant S as 身份及选账服务
    participant D as 业务数据库
    A->>S: 读取可选账套及当前选择
    A->>S: 原账准备请求
    alt 乙先切换或续期
        B->>S: 按原会话复验并轮换令牌对
        S-->>B: 新凭据
        A->>S: 迟到请求带旧凭据
        S-->>A: 401
        A->>S: 重新核实登录与选择
        S-->>A: 分账不允许原企业操作，切回须重验旧预览
    else 甲已被受理
        S->>D: 原账提交，保存唯一回执
        B->>S: 切换并轮换
        S-->>A: 旧回执迟到
        A->>S: 切回并复验原账，携原号核实
        S->>D: 读取原受理
        S-->>A: 原版本，不重复写入
    end
```

POST books 只按已批准的 approvalId、组织、首管、时段、名称、编码和请求号开账。GET users 读目录版本，GET hcm/account-people 只取核准人员。角色定义仍走 [企业角色](PLAT-205963-企业角色.md) 的 preview、apply。模板读取按 roleId，原模板 preview 和 apply 核准可授上限，成员范围另办。角色、组织负责人、管理身份均不会单独产生个人业务授权。

```mermaid
sequenceDiagram
    participant C as 经办人
    participant S as 选账版服务
    participant D as PostgreSQL
    participant U as 获权员工
    C->>S: 带当前登录读取 editor 和 allocations
    S->>D: 核权，取目录、绑定、版本、原单与时区
    S-->>C: 可见候选与当前可编辑段
    C->>S: preview 提交整单
    S->>D: 锁内校验并计算原段、拟授段和清退
    D-->>S: 回滚预演
    S-->>C: 原影响和 review
    C->>S: apply 原号原单
    S->>D: 当前核权，查受理及锁内重算
    alt 原号已受理且同义
        D-->>S: 原回执
    else 预演过期或依据变化
        S-->>C: 拒绝并重查
    else 首次受理
        S->>D: 业务、版本、审计和回执一次提交
        D-->>S: 目录版本
    end
    opt 结果未知
        C->>S: 同一原账和原号再次核验
    end
    C->>S: 回读详情和原单
    U->>S: 另登读取 my-scopes 与 mine
    U->>S: use 附案例标识，逐次验权并审计
```

独立直授在 enterprise-access 下办理。GET panel 传 userId，核对 revision、guardVersion、原单、来源与可见目录。POST preview 和 apply 使用同一 DirectChange，GRANT 或 DENY 附事项、对象、原因、期限与业务日，个人直授 REVOKE 用原 recordId、recordVersion，可选未来 `from`（RFC3339，含偏移）。不填时立即撤销。预约须严格晚于本次服务端核验时刻且早于原 `until`，已有预约只可再提前，不得替换事项、对象、原截止或业务日期。预览和确认使用同一请求号、版本和参数。受理后原 `until` 保留，`revokedAt` 到点即失效，其他完整来源仍独立核验。角色撤销 REVOKE 即时生效。回执 id、version 按原件核对。POST simulate 传 userId、caseId 及可选 at，返回 allowed、原因及审计，不返回受控正文。GET mine 无参，只列本人获权事项。POST use 传 caseId，按原菜单、功能、数据、字段、流程条件逐次核权。范围存在不代表可查看、下载或办理。live8 的模拟允许与实际访问在不同审计行。具体字段见[原单及动作契约](PLAT-205963-五维授权.md)。

## 错误与恢复

错误沿用 code、reason、message。下表按 0006 实际响应归并，同一状态的不同原因不可相互替代。字段定位依据原请求校验，不增设后端未提供的字段错误数组。

| HTTP 与 reason | 原文案 | 核对字段和恢复 |
| --- | --- | --- |
| 400 INVALID_DIRECTORY | 请核对必填项、字段格式及所选范围 | 检查 data、updateMask、版本、请求键、身份动作、原因长度和子项一致性 |
| 400 USER_EDITOR_INVALID | 请核对变更对象、角色范围和有效期限 | 重读授权候选与期限，修正 choices、from、until 和业务日，重新预演 |
| 400 SCOPE_INVALID | 请核对角色上限、成员范围、期限和原因 | 检查 roleId、目标、上限及核准版本，禁止越界 |
| 401 SESSION_INVALID | 登录信息无效或已失效 | 结束对旧令牌的依赖，核实当前登录。无有效登录时重新登录，重新核对选账 |
| 403 ACCOUNT_FORBIDDEN | 当前无用户管理权限 | 核实企业级范围、目标、人员绑定及同人限制。停止原申请 |
| 403 ROLE_FORBIDDEN | 无角色管理权限 | 不展示管理候选，核对当前角色目录权限 |
| 403 SCOPE_FORBIDDEN | 请核对转授权资格、人员绑定和同人限制 | 未选先核 books，失权即停止读取或确认，不生成零行结果 |
| 403 DIRECTORY_FORBIDDEN | 无权执行此操作 | 重新读取本人可办事项，不复用旧访问结果 |
| 404 DIRECTORY_NOT_FOUND | 对象不存在或已不可见 | 清除不可见详情，回到原获权列表 |
| 404 SCOPE_NOT_FOUND | 该角色或成员当前不可配置 | 重新核对所选账套及候选，不借此推断跨账目标存在 |
| 409 USER_EDITOR_CHANGED | 申请、身份、授权或预览已变化，请重新核对后确认 | 先按原号核实受理，再按最新选账、版本、目录和原单重做预演 |
| 409 GRANT_UNAPPROVED | 授权来源缺失或已变化，请核对原账套的批准依据 | 仅用户编辑的预览和确认返回。新增授权没有核准件，整笔没有办理，也没有存为待核。保留已填内容，补齐核准件或去掉新增的授权后重新预演 |
| 409 SCOPE_CONFLICT | 授权配置或预览已变化，请重新读取后预览 | 检查 sourceVersion、票据和原始分配，拒绝沿用已失效预览 |
| 409 GRANT_HELD | 新授权已存为待核，尚未生效，须由另一位系统管理员核准。没有另一位能核准时会一直待核 | 申请已经存下，不重试也不按成功显示。由另一位系统管理员在[待核授权](PLAT-205963-五维授权.md#待核授权)核准或放弃 |
| 410 OPERATION_MOVED | 此操作已迁移，请在组织与权限中的用户管理或角色管理重新办理 | 停止旧 LIMIT 提交，回到原企业模板入口 |
| 503 PLAT_UNAVAILABLE | 服务暂不可用，请稍后重试 | 保留失败状态，恢复后重读。live4 缺核算时区时发生，修复后按 Asia/Kathmandu 读取 |

原配置还保留目录资料与管理员分支。目录重复或旧版 DIRECTORY_CONFLICT 对应“名称、编码重复或记录已变更，请刷新后重试”，DIRECTORY_IN_USE 对应“仍有在用的下级、岗位或成员关联，请先处理引用”，DIRECTORY_UNAVAILABLE 对应“目录服务暂不可用，请稍后重试”。ADMIN_GAP 对应“接替人尚未生效或不能覆盖原管理时段”。这些分支按[用户契约](PLAT-205963-企业用户.md)重新核实，不计新增实服样本。七口当前无独立 429 映射，不能借其他模块的限流证明本轮行为。传输中断没有可用响应时不得解释为业务 0，确认结果未知按原号处理。

## 时间实证与兼容边界

| 样本 | 实测结果 |
| --- | --- |
| 上海 shanghai-1 | 角色原截止 18:00，夹具直接写入 revokedAt 为 16:00，第二人另有直授到 20:00，分别为 10:00Z、08:00Z、12:00Z。15:59:59 单一和双来源分别 1、2 行。16:00 和 18:00 前者拒绝，后者仍有 1 行。20:00 两者均拒绝。两人未保留独立入账资格，最后资格失效时本人 403 不计成功空集。未用个人直授预约接口，见01-03b 补证（内部材料未收录） |
| 上海 midnight-1 与 shift-1 | 2026-12-21 23:59:59+08:00 至次日 00:00:00+08:00，跨日的旧即时预演确认遭 409，未新增事实 |
| 纽约 spring-1 与 fall-1 | 2026-03-08 06:59:59Z→07:00Z 对应 01:59:59−05→03:00−04。2026-11-01 05:59:59Z→06:00Z 对应 01:59:59−04→01:00−05。遇重叠时间须用绝对时刻和偏移区分 |
| live6 与 live7 | 日期同日可用。两店同名时以事项、对象、稳定键和核准组区分。原版本目录改名仍需重新预览，组织归属能另行缩短授权 |

旧生成客户端按原字段实际解码三读、预演、确认、重放，新增字段不参与原写入。老服务缺 context、业务日或 review 时按原字段保留原有展示，并提示当前无法提供新增核对依据。缺失不得推导为零、浏览器时区或空撤回。原装配是否注册接口仍按入口承接，未注册时不可用。回退先停止依赖新字段的端，再撤响应增量，核清在途申请和既有回执，不回填或回滚数据库。

## 实服矩阵

下表按 0006 正式样本逐口列出 463 次带库前后回读的请求。通过数含预期拒绝，仅限下表 26 条路由已执行样本，失败 0、未测 0、受阻 0。PRD 第 277～280 行的直授预约、独立入账和独立角色组合另计，未纳入 463 次。另有旧客户端六次和主动关闭响应体一次，独立核实未并入。初次失败、环境错误和恢复过程见验收底稿（内部材料未收录）。GET 只读、两类 preview 均无新增业务事实。实际 use 允许与拒绝均可留下审计。

| 方法 | 路由 | 通过请求 | HTTP 状态与次数 |
| --- | --- | ---: | --- |
| GET | /admin/v1/books | 13 | 200 × 12、401 × 1 |
| GET | /admin/v1/enterprise-access/mine | 1 | 200 × 1 |
| GET | /admin/v1/enterprise-access/panel | 5 | 200 × 5 |
| GET | /admin/v1/enterprise-roles/template | 11 | 200 × 11 |
| GET | /admin/v1/enterprise-users/editor | 55 | 200 × 49、401 × 1、403 × 4、404 × 1 |
| GET | /admin/v1/hcm/account-people | 2 | 200 × 1、403 × 1 |
| GET | /admin/v1/hcm/allocations | 32 | 200 × 20、400 × 1、401 × 1、403 × 5、404 × 4、409 × 1 |
| GET | /admin/v1/hcm/my-scopes | 38 | 200 × 23、401 × 6、403 × 6、503 × 3 |
| GET | /admin/v1/me | 17 | 200 × 17 |
| GET | /admin/v1/users | 26 | 200 × 26 |
| POST | /admin/v1/books | 3 | 200 × 3 |
| POST | /admin/v1/books/select | 11 | 200 × 10、401 × 1 |
| POST | /admin/v1/enterprise-access/apply | 15 | 200 × 10、409 × 5 |
| POST | /admin/v1/enterprise-access/preview | 5 | 200 × 5 |
| POST | /admin/v1/enterprise-access/simulate | 4 | 200 × 3、403 × 1 |
| POST | /admin/v1/enterprise-access/use | 22 | 200 × 11、403 × 11 |
| POST | /admin/v1/enterprise-roles/apply | 20 | 200 × 20 |
| POST | /admin/v1/enterprise-roles/preview | 20 | 200 × 20 |
| POST | /admin/v1/enterprise-roles/template/apply | 11 | 200 × 11 |
| POST | /admin/v1/enterprise-roles/template/preview | 11 | 200 × 11 |
| POST | /admin/v1/enterprise-users/editor/apply | 44 | 200 × 27、400 × 1、401 × 3、403 × 4、409 × 9 |
| POST | /admin/v1/enterprise-users/editor/preview | 45 | 200 × 37、400 × 6、401 × 1、403 × 1 |
| POST | /admin/v1/hcm/allocations/change | 7 | 200 × 2、401 × 1、403 × 1、409 × 1、410 × 2 |
| POST | /admin/v1/hcm/allocations/preview | 9 | 200 × 4、401 × 1、403 × 1、409 × 1、410 × 2 |
| POST | /admin/v1/login | 33 | 200 × 33 |
| POST | /admin/v1/refresh-token | 3 | 200 × 1、401 × 2 |

## 交接清单

按[签认计划 §1](../../../plans/638767-20261221-plan.md)逐条交接。原 351322 承接 18 条完整、1 条部分、3 条另行交付。下列七项共 22 条。状态指下游安排，后端交付不表示首页验收或用户复测完成。

| 事项 | 逐条编号 | 下游安排 |
| --- | --- | --- |
| 01-01 | 01-01a、01-01b、01-01c、01-01d | 351322/0001 按已验选账、续期及迟到结果核对实际双标签 |
| 01-02 | 01-02a、01-02b、01-02c、01-02d、01-02e | 351322/0002～0004 区分拒绝、故障、未选和合法零。网络失败与恢复仍待界面验证 |
| 01-03 | 01-03a、01-03b | 依赖新响应的前端增量须另审，上海和纽约显示、时间选择和无偏移墙钟输入另验 |
| 01-04 | 01-04a、01-04b、01-04c | 延期未开始。原抽屉、焦点和草稿范围归 351322/0005 |
| 01-05 | 01-05a、01-05b、A | 延期未开始。原树、岗位和人员可见性归 351322/0008 |
| 01-06 | 01-06a、01-06b | 延期未开始。351322/0004 只承接原分区和动作，01-06a 正常时间另审 |
| 01-07 及整链 | 01-07a、01-07b、B | 布局归 351322/0006～0007，延期未开始。B 涉及负责人及授权整链，必须另审 |

协调方核对后仅可按既有授权接续高项及必要回归。延期项待用户明确恢复，原审批边界和新增送审要求不变。当前未启动前端、未提交或发布。
