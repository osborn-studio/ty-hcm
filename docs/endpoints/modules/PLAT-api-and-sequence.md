# PLAT 公共平台接口与调用顺序

计划 203216 的飞书登录、绑定和解绑见[飞书登录接口](PLAT-203216-飞书登录.md)，默认关闭。

计划 203216 的本人改密码和管理员当面重置见[密码接口](PLAT-203216-密码.md)。

计划 203216 的 AI 工具个人令牌见[个人令牌接口](PLAT-203216-个人令牌.md)，默认关闭。四个查询见[只读接口](PLAT-203216-AI只读接口.md)，公司其他产品怎么接见[查询接入说明](PLAT-203216-其他产品查询接入.md)。

计划 203216 的账号和员工档案对应见[账号对应员工](PLAT-203216-账号对应员工.md)。

计划 205963 的首批候选见 [0011 入口与实测](PLAT-205963-入口承接.md#books-contract)、[0010 审批与执行](PLAT-205963-审批与执行.md) 和 [0009 五维授权](PLAT-205963-五维授权.md)。下方保留各历史阶段的契约。

计划 205963 的 0007 见[企业用户编辑接口](PLAT-205963-企业用户.md)。

计划 205963 的 0006 见[企业角色与模板接口](PLAT-205963-企业角色.md)。

计划 205963 的 0005 见[企业开通、选账及开账契约](PLAT-205963-企业账套.md)。

**计划 205963**｜0002～0003 纯目录实例按[第 9 节](#directory)和[组织、岗位契约](ORG-api-and-sequence.md)执行，关闭原 HR 路径。0004 整合实例按[入口承接、回执与停用规则](PLAT-205963-入口承接.md)执行。第 1～8 节保留原平台的接口、路径及历史验收记录。

B0 已交接登录、角色目录和账号管理接口。接口由 [两层 Protobuf](../../../src/backend/api/protos/admin/service/v1/i_hcm.proto) 生成。[OpenAPI](../../../src/backend/api/openapi/openapi.yaml) 和 [TypeScript 客户端](../../../src/frontend/admin/vue-vben/apps/admin/src/api/generated/hcm/admin/service/v1/index.ts) 同源。页面调用统一请求层。前缀 `/admin/v1`，除登录和刷新外均携带当前会话的 Bearer 凭据。

## 1. 交接范围

2026-12-17 在本机 PostgreSQL 随机隔离模式中通过 Kratos 路由测试 `TestLoginHTTP`、`TestRoleHTTP`。首批范围为下面九条路由，增量账号接口见第 6 节，不开放业务人员、工资、文件与审批数据。登录与刷新沿用平台 snake_case，其余接口使用 lowerCamelCase，64 位数通过十进制字符串传输。

| 方法与路径 | 调用约定 | 返回及验证 |
| --- | --- | --- |
| POST /login | username、平台加密 password、grant_type=password | access_token、refresh_token、expires_in、refresh_expires_in，有效期按秒。无效凭据 401 |
| POST /refresh-token | refresh_token、grant_type=refresh_token | 轮换后旧刷新令牌拒绝 |
| POST /logout | 空对象 | 当前设备后续读取本人信息返回 401 |
| GET /me | 无 | id、username、realname、roles、tenantId、membershipId、homePath |
| GET /perm-codes | 无 | codes。管理员拥有 hcm:role:read、hcm:role:manage、hcm:account:read 与 hcm:account:manage |
| GET /routes | 无 | items。Hcm 父级含工作台，有效管理成员另见角色与权限、用户管理 |
| GET /hcm/roles | page、pageSize、query | items、total。初始四个预设，测试每页两条 |
| POST /hcm/roles/preview | RoleChange，创建时 action=CREATE、name、description、requestKey | row、members、rules、tasks、guardVersion。预览不增加记录 |
| POST /hcm/roles/change | 提交同一份输入并回传 guardVersion | Role。创建得到 CUSTOM、DRAFT，重建服务并登录后原键回读同一 ID |

## 2. 操作顺序与限制

先登录，再取本人信息与权限码，按已授权路由渲染。角色名称仅作显示。会话存于当前进程，重启需重新登录。无数据权限时不得用角色名称补充可见项。

一次编辑生成一个 requestKey。预览内容变化或超过十分钟重新预览，页面取消不调用 change。确认时提交同一请求和预览版本。修改已有角色还需 id 和 expectedVersion。提交后响应丢失时保留输入与原请求键重试。已经受理的命令由 PostgreSQL 回读，禁止换键重试。退出或重新登录时清除上个会话缓存。

无效会话 401，未获管理权限 403，无效内容 400，角色不可见 404，重名、版本冲突或过期预览 409，依赖异常 503。请求正文没有在时限内收完时返回 408 `REQUEST_TIMEOUT` 并断开连接，没有办理，可以重试。错误处理按 code、reason、message。权限加载异常时不展示旧数据。

## 3. 复验

在 src/backend 注入本机 plat_test 的 PLAT_TEST_DSN，执行 `go test -count=1 -v ./app/admin/service/internal/server`。测试在临时模式中创建企业、账号和预设，结束后只回收该模式。无专用库时这些用例会跳过。此记录覆盖后端路由与数据库，页面行为须另验。

## 4. 本机联验记录

2026-12-17 使用本机 Chrome、Vben 开发服务、Kratos 实例及隔离的 PostgreSQL 17，入口为 [登录](http://127.0.0.1:5666/#/auth/login)。运行方法见[开发说明](../../../src/backend/BASELINE.md)。

| 验收层次 | 结果 |
| --- | --- |
| 生成和编译 | Ent、Buf、OpenAPI、TS 和 Wire 全部重生成。对比前后 254 个相关文件的 SHA-256，差异为零。重新编译并启动新服务 |
| 后端 | `go test -v -mod=readonly -count=1 ./...` 通过 61 个顶层测试，零跳过。`go vet -mod=readonly ./...` 通过。真库覆盖迁移、重复申请、角色并发、同键重放和登录撤权 |
| 前端 | 40 个文件共 286 个单元测试通过。类型检查、全量 lint 和 Vben 管理端构建通过 |
| 浏览器 | [Playwright 回归用例](../../../src/frontend/admin/vue-vben/e2e/plat-roles.spec.ts) 在真实浏览器中验证管理员登录、四预设、创建预览后取消、保存草稿、编辑、启用、停用、再启用、再停用、归档、刷新后仍只读 |
| 库内回读 | 4 个预设保持 ENABLED 和版本 1。新增 1 个合成角色，归档后版本 7。7 条命令对应创建 1、编辑 1、启用 2、停用 2、归档 1，共 7 条审计事件。没有生成成员分配 |
| 再次启动 | 新进程登录后能按“验收店长”过滤出 1 条已归档记录。重置恢复完整列表。从工作台返回角色页，预览“招聘专员”并取消。没有新增有效角色 |

浏览器覆盖的是上述管理路径。四类角色全面工作台、成员分配和独立范围、菜单与字段授权配置、固定审批的持久化办理、异常处置和文件访问仍在计划中。未使用旧薪酬系统的凭据或数据。当前证据不能作为全部 36 个业务场景的通过记录。

## 5. 管理范围与登录态增量

2026-12-17 在 `src/backend` 使用本机隔离库执行 `go test -count=1 -mod=readonly ./app/admin/service/internal/server -run "AdminScopeLossHTTP|AdminMultipleBooksHTTP|AdminProfileHTTP"` 通过。仅交接此处的范围状态响应。初始授权写入、交接流程和既有库升级分开验收。

`GET /admin/v1/me` 在原响应中追加两个只读字符串。通过已核验账号、当前成员、受保护的预设以及账套与范围的交集确定，客户端不传入这些值。页面仍需同时满足服务端下发的菜单和读取功能码。不得通过角色名称或状态自行授予功能。

| managementState | managementBookName | 工作台提示及处理 |
| --- | --- | --- |
| ACTIVE | 唯一有效管理账套名称 | 菜单和功能码齐备时展示名称与管理入口。两者任一缺失均不显示 |
| UNASSIGNED | 空 | 尚未分配管理范围。保留本人受限登录，无管理入口 |
| SELECTION_REQUIRED | 空 | 当前有多个可用管理范围，尚未选择。不显示名称或管理入口，不取第一条。选择流程另行交付 |
| 空或字段缺省 | 空 | 普通成员或兼容原版会话。保留原有菜单和功能码联合判定，不显示账套名称 |

撤销个人范围后，已有令牌再次读本人信息返回 UNASSIGNED，首页回到 `/hcm/home`，权限码清空。角色列表、预览、提交均为 403，不产生角色受理记录。平台角色关系也失效后，普通成员状态为空。不把失败响应视为可沿用原权限的依据。

### 5.1 后端复验结果

2026-12-17，`TestAdminCatalogHTTP` 已复验角色权限停用与权限菜单关联失效。保持账号、平台角色及 HR 授权均存在，两例依然会撤销角色管理能力。`TestBootstrapLogin` 从完整初始化流程生成的账号和真实范围出发，登录后能解析到已授权的唯一账套。初始数据写入条件见[后端说明](../../../src/backend/BASELINE.md)。个人信息与列表或提交分别复验，切换范围不可沿用原预览。

### 5.2 工作台和角色页的 Chrome 联验

2026-12-17。使用 `go test -overlay` 临时验证入口，通过 `init-local` 共用的 bootstrap 创建本机隔离企业，Wire 组装真实 Kratos 路由，随机回环端口同源提供 Vben 构建产物。Playwright 使用本机 Chrome。原有角色生命周期脚本仅在临时副本中调整访问端口。多账套与撤权由测试进程在专用模式中变更合成数据，均未伪造接口。临时验证入口不随服务发布。旧开发库、原服务和已有归档角色保持原状。

| 操作 | 实际结果 |
| --- | --- |
| 唯一管理账套登录 | 看见四个受保护预设，工作台显示已核准的账套名称 |
| 角色生命周期 | 取消不落库，另一次申请依次完成创建草稿、编辑、启用、停用、再启用、再停用、归档。刷新后仍为归档状态 |
| 同一账号增加第二个有效管理账套，重新登录 | 只提示待选择，不展示账套名及管理入口 |
| 恢复唯一范围，打开角色编辑器，在预览前撤销个人范围 | 原窗口预览返回 403。关闭编辑器并清理当前数据。回到工作台，旧账套名和角色管理入口消失 |
| 保留原平台预设和登录资格，撤权后重新登录 | 显示“尚未分配管理范围”，不显示管理入口。数据库复核共 7 条企业角色命令，8 条事件含首次管理授权，拒绝操作未增加命令 |

本轮覆盖已实现的角色管理与范围状态，不含用户自行切换账套、账号停用换绑入口、并发交接写事务和受控恢复。已有业务授权不由该流程自动迁移。

## 6. 用户管理与人员关联

适用于计划 905352 的 0006、0010 及计划 905373 的 0003。沿用本页的身份、会话和错误约定。只有当前受保护管理角色、目录、企业成员和唯一可管理账套均有效时，服务端才下发 `/hcm/accounts` 和 `hcm:account:read`、`hcm:account:manage`。它们与角色管理能力在本阶段共同依赖平台管理资格。失去这一资格时两组入口同时清除。普通登录不附赠任何人事业务数据。

| 方法和路径，均带 /admin/v1 | 请求 | 返回与约束 |
| --- | --- | --- |
| GET /hcm/accounts | page、pageSize，选填 query、status、roleId。query 查登录账号或姓名，状态 NORMAL 或 DISABLED。roleId 为平台角色编号 | items、total。按授权范围先过滤再计数，按 id 升序。角色筛选项来自已授权角色目录 |
| GET /hcm/accounts/{id} | 路径传平台账号 id | id、username、realname、status、version、roles、personKey、startAt、endAt、boundAt、assignments。roles 为角色名。assignments 是当前账套中尚未结束的角色分配数，包含预约分配，按十进制字符串返回。时间为 RFC 3339，空串表示无该时刻，版本为十进制字符串 |
| GET /hcm/account-people | page、pageSize、query，按已核准的标识或姓名检索 | items 只有 personKey 和 name，另有 total。先按本企业和当前账套筛选，按姓名及人员标识排序。同名需核对标识。列表均从第 1 页起，每页默认 20 项，上限 100 项 |
| POST /hcm/accounts/preview | action、requestKey、reason 和下表中的动作字段。已有账号须传 id 与 expectedVersion。原因 1～500 字符，去首尾空白，不得包含口令或敏感原文 | ticket、guardVersion、action、username、realname、status、previousPerson、nextPerson、nextName、assignments、delegations、invalidateSessions。展示目标状态、原与新人员标识、终止的分配和委托数量。预览不写业务表 |
| POST /hcm/accounts/change | 仅发送原 id、action、requestKey、ticket。新建时 id 为 0。操作人、企业、账套、人员证据和权限均不由浏览器提供 | id、action、version、status、bound。成功后回读当前详情和原筛选页。超时使用同一确认重试，提交成功后可凭原请求在同一身份下回查，重登后仍复核授权 |

| 动作 | 额外输入 | 成功结果 |
| --- | --- | --- |
| CREATE | username 为 1～128 字节且无首尾空白，realname 为 1～64 字符。password 沿用登录加密方式，初始口令 12～72 字节且非纯空白 | 登录名不能有跨企业歧义。建立账号、主凭据、当前企业成员和身份版本 1，未关联人员，不分配任何角色 |
| DISABLE | 正常账号 | 账号停用，保留人员关联，旧会话及续期失效 |
| ENABLE | 已停用账号 | 恢复登录资格，原会话和旧授权不恢复 |
| BIND | 正常且未关联的账号，personKey | 关联已核准人员。选账版改为[两人核对](PLAT-203216-账号对应员工.md)，这里返回 409 `ACCOUNT_LINK_REVIEW`，只保留两种例外 |
| REBIND | 正常且已关联的账号，新的 personKey | 先结束原关联，再启用不同人员，保留历史。选账版同样改为两人核对 |
| UNBIND | 正常且已关联的账号 | 结束原关联，不替换为默认人员 |

### 6.1 复验和错误处理

1. 预览票据只在当前服务进程内有效，最长 10 分钟。变更内容要重新预览。取消不写数据。回查键为企业、账套、实际操作者及身份代次、动作、对象和请求号。请求号为 1～128 个可见 ASCII 字符。禁止重用同一键替换原票据。开户时临时预览仅留 BCrypt 散列，不保存原始或可逆口令。重启会清空尚未确认的预览和进程会话。
2. 确认时先锁相关账号、企业控制行和账套，复核身份、配置版本、账号版本、核准依据和前后影响。变更不能使当前或已知将来的管理覆盖出现缺口。启用以外的既有账号操作结束当前及预约分配、对应的成员范围和委托，保留原单和历史。登录和续期也须等待账号写锁后重验。配置、版本、事件与受理记录同一事务提交。
3. 400 请核对字段和状态。401 按统一认证处理。403 清理已失效的管理页面与权限码。404 表示该账号当前不可见，不能凭此清空其他权限。409 中 `ACCOUNT_LAST_ADMIN` 指示先完成管理员接替，`ACCOUNT_CONFLICT` 要求检查重复登录名、状态或过期预览。503 提示稍后重试，勿重新生成已发出确认的请求键。
4. B0 核准目录由部署端通过 `PLAT_VERIFIED_PEOPLE_FILE` 指向服务端本地只读 UTF-8 JSON 数组，最大 1 MiB。每条记录需要正整数 tenantId、十进制字符串 bookId，以及 personKey、name、evidenceRef 三个 1～64 字符的核准字段。只用合成资料联验，不把目录、凭据或客户原件放进仓库。未配置时返回空候选，仍可停用或解绑。损坏或本范围内人员键歧义时拒绝使用。浏览器看不到核准文件路径及凭证引用。接入正式人员档案核验和登录凭据交接仍需后续业务流程，换绑本身不重置口令。

### 6.2 实际接口核验

本机通过独立 PostgreSQL 模式、Wire 和 Kratos 真实监听端口逐一核对 OpenAPI 路径、方法、状态及回读内容。登录、本人、权限、路由、角色分页、五条账号接口和退出共 11 条路径通过。新增、关联、换绑、停用、重新启用、解绑各一次，逐次回读状态、人员标识和版本。共 6 条已受理命令、7 条事件，含首个管理员授权。独立路由测试还覆盖重复请求、重启回查、不同对象同请求号、两名管理员并发互撤和注入审计失败。对照结果覆盖 26 次请求。此次本机五条账号接口的 20 次成功请求单次用时 16～70 毫秒，样本只反映隔离环境中的单次请求。更多拒绝、当前与预约分配清退测试见 0006。

### 6.3 Chrome 联验记录

2026-12-17，本机 Chrome 使用管理端生产构建连接实际 Kratos HTTP 服务。临时联验程序通过 `go test -overlay` 启动 Wire 服务和独立 PostgreSQL 随机模式。核准目录、账号、人员均为合成资料。浏览器脚本和本机环境配置未随应用提交。复验步骤如下。

| 操作 | 观察结果 |
| --- | --- |
| 唯一有效管理账套的管理员进入用户管理，填写开户资料，预览并取消 | 没有发送确认请求。再次开户并确认，详情版本为 1，当前及预约角色分配数为 0 |
| 在另一窗口用刚开户的成员登录，管理员为其关联核准人员后刷新成员窗口 | 普通成员初次登录看不到用户管理。关联后版本为 2，原会话的本人信息、权限和续期请求均为 401，页面返回登录 |
| 沿用原登录名筛选，依次换绑、停用、重新启用及解绑 | 各次保存后回读筛选页，版本依次为 3、4、5、6。停用状态为 DISABLED，其余为 NORMAL。最终两条历史关联、六条命令、七条事件（含初始授权） |
| 管理员打开停用编辑器，在预览前由隔离库撤回其管理范围 | 预览返回 403，旧资料清空，新增入口移除，未增加确认命令 |
| 另一隔离模式中准备 22 名可检索成员，按登录名筛选后到第 2 页停用一人 | 保存后请求仍含原搜索词和页码 2。筛选已停用命中 1 人，筛选正常及系统管理员命中 1 人，管理员详情显示分配数 1。该模式只有 1 条办理命令 |

一次旧会话窗口立即关闭后，服务端的权限查询记录了 PLAT_UNAVAILABLE，未观察到错误授权或额外写入。等该窗口请求完成再关闭时，旧会话的相关响应均为 401，未见 5xx。按原关闭顺序追加两次观察均通过，异常未复现，具体原因未确认。

本轮未连接客户目录、旧薪酬库或生产环境。正式人员档案、登录凭据交接、成员角色与独立数据范围、多账套切换以及受控恢复须单独验收。

## 7. 成员角色分配与独立数据范围

2026-12-18 · IAM-02、IAM-03 · 第二步。以下 4 条路径涵盖 5 种用法。角色上限和成员配置共用读取路径。复用鉴权与错误结构。所有路径加 /admin/v1。roleId、userId 用平台 uint32，配置版本、受理记录、计数及本人角色编号等 int64 以十进制字符串传输。

| 方法与路径 | 传入字段 | 结果 |
| --- | --- | --- |
| GET /hcm/allocations | roleId，选填 userId（账号编号）。省略或为 0 读取角色数据上限，传账号时读取成员配置 | roleId、userId、roleName、guardVersion、sourceVersion、assigned、from、until、items。事项含 id、name、objects、limit、selected、usable、until、dateFrom、dateTo。对象含 id、name、kind、key、group。limit 与 selected 是本事项的对象 ID 列表 |
| POST /hcm/allocations/preview | action、roleId、userId、guardVersion、sourceVersion、requestKey、reason，按动作传 from、until、choices | ticket、guardVersion、roleName、before、after、from、until、members、rules、tasks。before 和 after 逐条列出变更前后对象、角色上限截止或成员授权时段和业务日。空集合不产生数据权。成员操作的成员数为 1，规则和待办为角色在本账套的关联提示 |
| POST /hcm/allocations/change | 只传 action、roleId、userId、原 requestKey 和 ticket | action、guardVersion、recordId。按原条件重新读取。撤销不新增分配，记录编号为 0 |
| GET /hcm/my-scopes | 不接收任何身份参数 | 当前本人在唯一账套的有效数据范围。total 与 items，每条含 roleId、roleName、itemId、itemName、objectId、objectName、kind、key、group、until。仅供核对数据边界，业务功能、字段、流程和实际对象关系仍须分别授权 |

### 7.1 变更输入与处理顺序

1. LIMIT 在角色页操作启用的非系统管理员角色，userId 为 0。一次提交一个事项，choices 为一项，包含 itemId 和 objectIds，允许空集合。until 必填。收窄只保留原授予和新上限的交集。再次扩大不会给个人补回对象。
2. ASSIGN 在用户管理详情打开角色分配，须为正常且已关联核准人员的账号。只展示启用的非系统管理员角色。选择一个角色，为各事项勾选上限内的对象，提交该成员此角色的完整 choices。一个事项只提交一组 itemId、objectIds 和可选的 dateFrom、dateTo。未选事项可省略。取消所有勾选时提交空数组，角色保留、无数据。until 必填且不可超过所选事项上限。from 可留空，表示确认时生效，也可预约未来时刻。保存会结束原分配及其预约，换店仅改此人。未到开始时刻不生效。
3. REVOKE 仅对已分配的成员角色开放，不带期限及选择项，撤下此人的这一份角色分配。其他完整分配保留。不得借该入口变更系统管理员。分配和撤销均须由独立管理人办理，同一自然人的关联账号不能互相办理。
4. 时间使用带偏移的 RFC 3339，授权按左闭右开计算。业务日为 YYYY-MM-DD，首尾均含。两端均留空时按账套时区的授权自然日推导。reason 去除首尾空格后非空，不超过 500 字符。requestKey 用 1～128 个可见 ASCII 字符，前端新预览使用新随机标识。
5. 预览取消不写业务表。确认只用冻结票据，10 分钟内有效。原键原票重试先在当前管理范围内核准身份，再回查受理结果。新配置、不同身份、过期或同键换票须重做预览。400 核对上限、期限和选择，401 由认证层处理，403 清理本次授权编辑和旧数据，404 角色或账号当前不可用，409 重读后再预览，确认请求返回 503 时保留原确认键重试。已受理后的回读失败仅重查，不再提交。不能把单项不可配置解释成全部平台权限已失效。

### 7.2 受控目录

本阶段使用 PLAT_SCOPE_CATALOG_FILE 指向服务端本机只读 UTF-8 JSON 数组，最多 1 MiB。每项通过 tenantId（整数）、bookId（十进制字符串）、version 和 managers（userId 与 personKey）核准转授权身份。items 的 id、name、resource、action 定义事项，objects 的 id、name、kind、key、group 定义完整叶级条件。kind 允许 GROUP、COMPANY、DEPARTMENT、STORE、PAY_GROUP、SELF。SELF 的 key 固定为 SELF。group 是附属工资组限制，不得与其他条目拼成新条件。包含下级时由核准目录事先展开叶节点。更新目录必须更新版本并重新核准范围。目录缺失不开放转授权，不向浏览器传核准人清单。账号关联另用第 6 节的已核准人员目录。

本批验证使用合成目录，不包含真实组织、雇佣、工资或审批数据。

以下仅为合成示例。部署时应替换为该企业核准的人员键、账套编号、事项和对象，不能把样例当作实际授权。目录由服务端读取，不随前端构建发布。

```json
[
  {
    "tenantId": 10,
    "bookId": "11",
    "version": "schedule-v1",
    "managers": [{ "userId": 7, "personKey": "verified-manager" }],
    "items": [
      {
        "id": "view",
        "name": "查看排班",
        "resource": "schedule",
        "action": "view",
        "objects": [
          { "id": "a", "name": "一店", "kind": "STORE", "key": "S1" },
          { "id": "b", "name": "二店", "kind": "STORE", "key": "S2" }
        ]
      }
    ]
  }
]
```

先由独立管理人在「角色管理」中为已启用的角色设置数据上限，再到「用户管理 → 详情 → 角色分配与数据权限」分配对象和截止时间。成员登录工作台后可刷新核对。提交若已受理但回读未完成，页面只提供重新读取，避免重复写入。转授资格丢失时清空原明细。

### 7.3 本机联验记录

2026-12-18 使用合成企业、隔离 PostgreSQL 模式、Wire 装配的 Kratos 服务、Vben 生产构建和实际 Chrome，开设管理员、王店长、李店长三个会话。两个成员同为「门店店长」。每次结果分别核对本人接口与工作台页面，未对接真实员工和排班记录。

| 管理员操作 | 王店长的查看排班范围 | 李店长的查看排班范围 |
| --- | --- | --- |
| 预览一店后取消，再打开角色 | 未发确认请求，原上限仍为空 | 同左 |
| 上限选一、二、三店，分别分配两人 | 一店 | 二店 |
| 王店长从一店改为三店 | 三店 | 二店 |
| 上限缩为一、二店 | 空 | 二店 |
| 上限重新加入三店 | 空，须重新分配 | 二店 |
| 手动再次分配三店，随后撤销王店长角色 | 先为三店，撤销后为空 | 撤销后仍为二店 |

共完成 8 次确认，取消未写入。页面复核了调店前后业务日和上限截止时间，未出现浏览器脚本异常。另有 17 项 `TestAllocation*HTTP` 通过真实路由，覆盖独立动作、空集合、预约、业务日、同人限制、失权、停用后复启、跨角色保留、目录更新、原键重放、并发冲突和审计失败回滚。回读 403、503 由前端组件测试注入验证。

本批验收限于平台可配置的角色与成员数据范围。管理员交接和受控恢复、多账套自主选择、字段及流程配置与业务实际办理分别验收。

## 8. 管理员首次关联与交接

在「用户管理」核对账套、本人管理期限和账套首次无人接替的时刻。一个账号关联一个已核准的使用人。若要让其他人管理企业，先在对方自己的账号完成关联，再选择「增设管理员」。确认对方已获得对应时段的完整管理权限后，才可在对方详情中选择「交接给此人」。增设可让两人共同管理，交接则结束经办人自己的管理权。撤销针对当前选中的另一人。以上动作仅影响当前账套的平台管理权限。

### 本人首次关联

沿用第 6 节的账号预览和确认。仅当本人从未关联、管理登记和核准人员键相符、只有原始管理分配和范围且没有待清退的委托时，`BIND` 预览才返回 `preservesAdmin=true`，清退分配数为零。确认后需重新登录，原授权的截止时刻与预约撤销时刻均保留。确认前核准资料变化导致处理方式不同，需要重新预览。替其他人办理、换绑、解绑仍要核对清退后的全部覆盖，不能让账套失管。

### 管理权限操作

以下路径均以 `/admin/v1/hcm` 为前缀，由服务端从当前身份确定企业和账套。

| 请求 | 输入和回执 |
| --- | --- |
| `GET /administrators` | `userId` 省略或为 0 时返回账套、`actorUntil`、`gapAt` 和 `guardVersion`。指定账号可查本人标志、人员、时段、`ceilingUntil` 和可用动作。已开始的时段省略起点 |
| `POST /administrators/preview` | `userId` 为目标或接替账号。提交 `action`、`guardVersion`、`requestKey`、非空 `reason`、可选 `from`。仅 `ADD` 必填 `until`。回执含人员、账套、拟生效时段、办理前后缺口和十分钟票据 |
| `POST /administrators/change` | 只提交原 `ticket`、`action`、`userId`、`requestKey`。回执含动作、新版本和 `released`。立即交出管理权后退出管理页面，其他成功操作重新读取结果 |

- `ADD` 要求另一启用成员已关联核准人员，且与该账号的既有管理登记无冲突。截止不得超过本账套现行平台管理规则的上限。相同人员不能用另一个账号给自己增权。
- `HANDOVER` 只交给当刻已经生效、身份有效的指定管理人。原始管理人尚未首次关联时可由其核准的管理登记识别。已关联接替人必须保有有效的人员核准证据。任一原有管理时段出现空档都要拒绝。预约可在两者时段相接的时刻生效。
- `REMOVE` 撤销另一管理人的现有和预约管理分配。人员核准记录失效后仍可办理撤销，继续检查覆盖。起点为空按锁后确认时刻生效，否则需带时区的 RFC3339 时间。区间包含起点，不包含终点。
- 同一已受理请求在仍有管理权时可按原票回读。不同请求号不得重复登记同一交接。400 提示检查输入，403 拒绝失权或同人操作，409 的 `ADMIN_GAP` 提示调整接替人或时段，`ADMIN_CONFLICT` 需要刷新后重新预览。服务重启后未确认票据失效。

已在本机隔离 PostgreSQL、真实 Kratos 接口和 Chrome 验证首次关联后重新登录、原期限保留、取消预览、两次增设、一次撤销、一次即时交接及三账号回读。预约、错误映射、人员核准失效、重复提交、并发互撤与审计失败用后端测试验证。失管恢复仅供本机命令调用，见[后端说明](../../../src/backend/BASELINE.md#本机受控恢复)。

<a id="directory"></a>

## 9. 计划 205963 的 Holo 通用用户、角色与权限接口

[后端交接与证据](../../../plans/205963/tasks/0002-205963-task.md) · [浏览器联验](../../../plans/205963/tasks/0003-205963-task.md) · [组织及岗位的六项操作](ORG-api-and-sequence.md) · [平台数据流](../../dataflow/modules/PLAT-db-and-flow.md#directory)

### 9.1 按服务模式选择入口

[HTTP 服务注册与隔离](../../../src/backend/app/admin/service/internal/server/http.go) 以 `PLAT_DIRECTORY_ONLY=1` 启用通用目录。旧模式和通用目录使用不同的本地实例与数据源，本轮只接隔离 PostgreSQL 的合成数据。该开关只控制服务能力，连接哪个数据库由实例配置决定。

| 模式 | 可用接口与限制 |
| --- | --- |
| 原平台模式 | 继续使用第 1～8 节的登录、`/admin/v1/hcm/*` 业务接口及原有预览确认规则。通用目录的 13 条操作不注册 |
| 通用目录模式 | 沿用登录、刷新、退出、本人信息、权限码、路由这六个基础操作，另有 13 条目录操作。旧角色、账号、人员候选、范围分配、管理员交接及本人范围等全部 15 条 `/admin/v1/hcm/*` 操作受隔离，返回 404 `NOT_AVAILABLE` |

[原接口去向](../../dataflow/modules/Holo-205963-复用与对账.md) 保留旧路径、数据及未来衔接依据。本阶段直接编辑用户的组织、岗位和角色，直接维护企业角色权限。没有旧 HR 预览票据、核准人员绑定、账套范围、管理员交接或固定四角色上限。不要将新接口失败回退到旧写入口。通用角色不改变后续 HR 预设及业务授权计划。

### 9.2 登录、菜单与动作

1. 使用原 `POST /admin/v1/login` 和加密口令登录。按原协议刷新和退出。读取 `GET /admin/v1/me` 的 `homePath`、`GET /admin/v1/perm-codes` 的 `codes`、`GET /admin/v1/routes` 的 `items`。除登录、刷新外均用 Bearer 会话，企业和成员由服务端确定。
2. [目录菜单](../../../src/backend/app/admin/service/internal/service/directory_routes.go) 在 `/app` 下按下表顺序下发获准页面。首个可见入口为首页。无目录权限时首页为 `/app/welcome`，不加载任何业务列表或统计。
3. 页面按返回的查看码展示菜单，按查看和维护码控制新增、编辑。每次请求仍由服务端核验。角色名、`roles` 数组长度、是否看见菜单均不能代替操作授权。

| 页面 | 前端路由 | 查看码 | 维护码 |
| --- | --- | --- | --- |
| 组织管理 | `/app/opm/org_unit` | `directory:org:read` | `directory:org:write` |
| 岗位管理 | `/app/opm/position` | `directory:position:read` | `directory:position:write` |
| 用户管理 | `/app/opm/user/list` | `directory:user:read` | `directory:user:write` |
| 角色管理 | `/app/permission/role` | `directory:role:read` | `directory:role:write` |

[目录鉴权](../../../src/backend/app/admin/service/internal/directory/permission_catalog.go) 复核账号、企业成员及关联有效期。有现行平台管理资格的成员获得当前启用的目录权限点。普通成员按有效企业角色合并授权，维护动作与其查看项须由同一角色授予。显式拒绝优先。角色停用、分配撤销或权限移除后，原页签的下一次请求也按新授权处理。

### 9.3 用户、角色和权限的七项操作

消息定义见[领域 Protobuf](../../../src/backend/api/protos/identity/service/v1/directory.proto)，HTTP 路径见[管理端 Protobuf](../../../src/backend/api/protos/admin/service/v1/i_directory.proto)。[OpenAPI](../../../src/backend/api/openapi/openapi.yaml) 的操作标识为 `PlatformDirectory_` 加下表方法名。使用与组织岗位相同的[查询、写入、版本、请求键及错误处理](ORG-api-and-sequence.md#contract)。成功状态为 200。查询返回 `DirectoryList`，写入返回 `DirectoryReceipt` 的 `id` 和 `version`，详情按授权重新查询。

| HTTP 方法和完整路径 | 客户端方法 | 关键行为 |
| --- | --- | --- |
| `GET /admin/v1/users` | `ListUsers` | 用户查看权。按登录名、姓名、状态或组织分支查询，系统管理员还可以按手机、邮箱查。负责人复用本接口，传 `status=NORMAL` 和 `all=true`。选账整合模式下看得到谁，见[用户的查看范围](#user-scope) |
| `POST /admin/v1/users` | `CreateUser` | 用户维护权。开户、创建主成员和所选组织、岗位、角色关联在同一事务完成 |
| `PUT /admin/v1/users/{id}` | `UpdateUser` | 用户维护权。更新指定资料、状态或多值关系。路径使用用户编号 |
| `GET /admin/v1/roles` | `ListRoles` | 角色查看权。按名称、编码或状态筛选企业角色，支持分页及完整候选。返回 `protected`、`permissionIds` 和获准可见的 `memberIds` |
| `POST /admin/v1/roles` | `CreateRole` | 角色维护权。创建企业角色，保存所选权限及登录所需角色状态 |
| `PUT /admin/v1/roles/{id}` | `UpdateRole` | 角色维护权。修改允许的字段、状态或整组权限。受保护角色不可编辑 |
| `GET /admin/v1/permissions` | `ListPermissions` | 角色查看权。用 `all=true` 读取启用的菜单和动作树，按 `parentId` 组装。当前会话的生效码另从 `/perm-codes` 读取 |

**关联可见性。** [读取层](../../../src/backend/app/admin/service/internal/directory/store.go) 依据关联目录的查看权裁剪结果。无用户查看权不返回负责人编号、姓名或角色成员编号。无组织查看权不返回用户的组织编号集合或岗位所属组织编号与名称。无岗位或角色查看权时，相应用户关联集合不可见。不可见字段不放入编辑掩码。列表不回传口令。候选加载失败时标明失败并保留原关联，禁止把失败当作清空选择。

<a id="user-scope"></a>

**用户的查看范围。** `PLAT_BOOKS=1` 时，用户查询和维护再按本人获准的组织收窄。本人获准的组织与[组织和岗位的查看范围](ORG-api-and-sequence.md#选账整合模式的查看范围)是同一份。`PLAT_DIRECTORY_ONLY=1` 的隔离实例和没有启用选账的整合实例不受影响。

| 谁 | 能看到哪些账号 | 手机和邮箱 |
| --- | --- | --- |
| 系统管理员 | 当前账套范围内的全部账号 | 全部返回 |
| 其他人 | 本人、归属在获准组织里的人、正在这些组织办入职的专用账号 | 只返回本人的 |

- 完整列表、翻页、关键字、状态筛选和候选都用同一个范围，`total` 只算看得到的。`orgUnitId` 传看不到的组织时返回 404。
- 不给看的手机和邮箱整项不出现在应答里，不用空值或星号代替。账号本来没有填写时，也不出现这两项。关键字只对看得到的内容有效，所以其他人不能按手机或邮箱查人。
- `ListRoles` 的 `memberIds` 只列看得到的人。角色本身仍按企业列出。
- 修改看不到的账号返回 404，与不存在的账号相同。修改别人的手机或邮箱返回 403。
- 归属只能在获准组织里增减，越界返回 403。页面带回的其他归属要原样保留，不能去掉。换主岗时，新旧岗位都要在获准组织里。
- 用户行里的组织、岗位编号原样返回。名称不在本人目录里的，页面写「不在你的查看范围」，不显示编号，保存时原样带回。
- 系统管理员以外的人新建用户时，至少要选一个获准组织，没有选返回 400。
- 签发和查询激活凭据也用这份范围，见[开户、激活与会话](PER-entry-contract.md#flow-1)。
- 范围每次请求重新核对。撤销授权后，原登录会话的下一次查询就按新范围。

### 9.4 先建企业角色，再给用户分配

1. 先查 `GET /admin/v1/permissions?all=true`，用返回的 `code` 对照权限点，以数字 `id` 保存。类型 `MENU` 表示查看，`ACTION` 表示其下的维护。选择维护须同时提交对应查看项。只选查看时不得自动勾选维护。被停用、未知或重复的权限编号不能加入。
2. 企业角色允许写入 `name`、`code`、`description`、`sortOrder`、`status`、`permissionIds`。名称、编码在本企业内判重。名称非空、无首尾空白且最多 64 个字符，编码为 1～128 个可见 ASCII 字符，不含空格，不可使用 `platform:`、`hcm:` 前缀。新建默认 `ON`，停用用 `OFF`。权限集合可以为空。非管理员维护角色或转授角色时，原授权和拟授予的能力均须位于本人可授范围内。
3. 新建用户时传 `username`、`realname` 和经平台加密的 `password`。登录名全局判重，原文非空、无首尾空白且最多 128 字节。姓名必填、无首尾空白且最多 64 个字符。初始口令明文为 12～72 字节，不可全为空白。编辑不更改登录名或口令。新建状态默认 `NORMAL`，停用用 `DISABLED`。
4. 用户允许编辑 `realname`、`phone`、`email`、`status`、`orgUnitIds`、`positionIds`、`roleIds`。各关联集合使用本企业启用对象的非零、不重复编号。变更关联需要相应目录查看权。每个岗位的所属组织都须在保存后的组织集合内，单独变更组织时也要检查保留的岗位。角色只能选择启用、可授且未受保护的企业角色。不能通过用户编辑修改本人或受保护账号的角色和状态。
5. 保存后按编号核对用户的三组关联，再查角色的 `memberIds`。此处返回用户编号，底层使用成员编号关联。只改姓名就只提交 `realname`。修改某一组关系时提交该组完整目标集合，其他组不进入掩码。未变更的关联保留原编号与分配时间。

例如，经办人撤下用户 58 的全部通用角色，但保留组织和岗位。先读取当前用户版本，再向 `PUT /admin/v1/users/58` 提交下例。示例版本和请求键需替换为实际值。

```json
{
  "requestKey": "sample-revoke-03",
  "expectedVersion": "53",
  "updateMask": ["roleIds"],
  "data": { "roleIds": [] }
}
```

### 9.5 撤权和回读

- 经办人重新查询用户和对应角色，确认组织、岗位仍在，原角色不再列出该用户。调整角色权限则用 `PUT /admin/v1/roles/{id}` 仅提交 `permissionIds`，再次读取角色核对。
- 使用另一浏览器会话检查原入口。成员失去全部相关查看权后，原列表请求返回 403，界面应清理数据与统计。刷新菜单和权限或重新登录后，若无其他可见目录则进入 `/app/welcome`。账号被停用或会话失效时，已登录用户的本人请求返回 401。
- [真实路由撤权测试](../../../src/backend/app/admin/service/internal/server/directory_role_test.go) 覆盖只读权限、局部修改、同一会话撤权及停用。执行结果、回执与 PostgreSQL 记录见 [0002](../../../plans/205963/tasks/0002-205963-task.md)。菜单、按钮、并发冲突、取消和失败重试由 [0003](../../../plans/205963/tasks/0003-205963-task.md) 分别验收。


## 01 组织与权限补充契约

选账版的本人范围、分配候选、企业用户核对、回执与错误恢复见[ORG-01 接口与时序](ORG-01-api-and-sequence.md)。原权限、请求和办理入口保持不变。
