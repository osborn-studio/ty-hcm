# ORG 组织与岗位接口及调用顺序

0010 起的组织申请以[固定规则、独立审批与执行接口](PLAT-205963-审批与执行.md)为准。已发布规则的对象受唯一写入路径约束。0011 的跨日生效及回退见[恢复记录](../../dataflow/modules/Holo-205963-增量恢复.md)。

选账整合模式的组织历史、审批和预约办理见 [205963 · 0008 组织版本与审批接口](ORG-205963-组织版本.md)。

[计划 205963 的后端验收记录](../../../plans/205963/tasks/0002-205963-task.md) · [页面联验](../../../plans/205963/tasks/0003-205963-task.md) · [组织数据流](../../dataflow/modules/ORG-db-and-flow.md) · [用户、角色与权限接口](PLAT-api-and-sequence.md#directory)

## 1. 服务与范围

本契约适用于 `PLAT_DIRECTORY_ONLY=1` 的本地隔离实例。使用独立 PostgreSQL 和合成账号。复用 Holo 组织、部门和岗位模型，部门属于组织树。一个后台租户限定一个客户的数据边界。目录没有单独的集团主树、租户管理入口或 HR 任职、人员档案、薪酬流程。现有 HR 入口保留原记录，隔离实例对 `/admin/v1/hcm/*` 返回 404。

[领域 Protobuf](../../../src/backend/api/protos/identity/service/v1/directory.proto) 定义消息和目录服务，[管理端 Protobuf](../../../src/backend/api/protos/admin/service/v1/i_directory.proto) 定义 `PlatformDirectory` 的 HTTP 映射。结合 [Kratos 路由](../../../src/backend/api/gen/go/admin/service/v1/i_directory_http.pb.go)、[OpenAPI](../../../src/backend/api/openapi/openapi.yaml) 和 [生成的 TypeScript 客户端](../../../src/frontend/admin/vue-vben/apps/admin/src/api/generated/hcm/admin/service/v1/index.ts) 核对方法与字段。接口由 [Wire](../../../src/backend/app/admin/service/cmd/server/wire.go) 装配，沿用平台认证和 Vben 统一请求层。

## 2. 组织及岗位的六项操作

以下均须携带当前会话的 Bearer 凭据，HTTP 成功状态为 200。组织管理入口为 `/app/opm/org_unit`，岗位管理入口为 `/app/opm/position`。查看需要对应的 `directory:org:read` 或 `directory:position:read`，维护还需同一角色下该资源的 `write`。新建组织时指定负责人、编辑时指定或清空负责人均需用户查看权。新建岗位、修改岗位归属组织还需组织查看权。仅调整组织排序或岗位编制数，不要求对未改动的关联额外授权。通用目录共 13 项操作，另外七项及登录顺序见[平台契约](PLAT-api-and-sequence.md#directory)。

| HTTP 方法和完整路径 | 客户端方法 | 输入及结果 |
| --- | --- | --- |
| `GET /admin/v1/org-units` | `ListOrgUnits` | 按组织分支、状态、名称或编码筛选，返回平铺的先父后子序列、总节点数和根数 |
| `POST /admin/v1/org-units` | `CreateOrgUnit` | 提交组织或部门资料，可指定上级。返回新组织编号和版本 |
| `PUT /admin/v1/org-units/{id}` | `UpdateOrgUnit` | 按掩码修改已有节点、负责人、排序、上级或状态。移动时同时更新受影响的下级路径 |
| `GET /admin/v1/positions` | `ListPositions` | 按组织分支、状态、名称或编码筛选，返回岗位、获准展示的所属组织和总量 |
| `POST /admin/v1/positions` | `CreatePosition` | 在本企业的启用组织下建岗，返回岗位编号和版本 |
| `PUT /admin/v1/positions/{id}` | `UpdatePosition` | 按掩码调整岗位、编制数、所属组织或状态。停用或换组织时复核引用 |

<a id="contract"></a>

## 3. 四类资源共用的请求与回执

### 查询和候选

`DirectoryQuery` 通过 URL 传入。查询与授权在同一个只读快照中完成，按企业、授权和筛选条件取得可见集合后，再计算总量、分页并补充关联信息和版本。读取失败要显示错误和重试入口。无数据只对应成功查询得到的空集合。

| 参数 | 调用约定 |
| --- | --- |
| `page`、`pageSize` | 从第 1 页开始，零值或省略时取第 1 页、每页 20 条。每页最多 100 条。超出末页返回空列表，保留总数 |
| `keyword` | 最多 256 字节，不含空字符。组织、岗位、角色、权限匹配名称或编码，用户匹配登录名、姓名、手机或邮箱 |
| `status` | 留空表示不按状态筛选。用户使用 `NORMAL`、`DISABLED`，其他目录使用 `ON`、`OFF`。可选权限树仅包含启用的权限点 |
| `orgUnitId` | 组织、岗位、用户可传非零组织编号，查询该节点及全部下级，另需组织查看权。省略或为零时不限定分支。角色、权限拒绝非零值 |
| `all=true` | 跳过分页，保留当前授权及其他筛选条件。用于完整树和选择器。不要依据当前页推断全部候选 |

`DirectoryList.items` 为 `DirectoryItem` 数组。对象 `id` 及各关联编号为 uint32 数字。`total` 和 `rootCount` 为 uint64 十进制字符串，`version` 为十进制字符串。前端按字符串保留原值，大数运算可使用 BigInt。成功结果中的缺省数组和缺省计数按空数组和零处理，失败响应不得按此规则降级。

组织的 `total` 是筛选后分页前的节点数，`rootCount` 是同一集合中没有命中直接父节点的节点数。假设一家公司和两个部门均可见，整棵树的总数为 "3"，根数为 "1"。若只命中两个部门，二者均计入结果根数，原 `parentId` 保持不变。树按排序值和稳定编号组织，同级按此顺序展示。其他目录只取 `total`。

### 选账整合模式的查看范围

`PLAT_BOOKS=1` 时，上面的组织、岗位查询和岗位维护再按本人获准的组织收窄。`PLAT_DIRECTORY_ONLY=1` 的隔离实例和没有启用选账的整合实例没有逐店授权，不受本节影响。

| 谁 | 组织和岗位能看到什么 |
| --- | --- |
| 系统管理员 | 当前账套范围内的全部组织和岗位 |
| 其他人 | 当前账套范围内、组织查看授权（业务资源 `organization`，动作 `read` 或 `view`）点名的组织，以及这些组织里的岗位 |

- 授权按组织逐个认，不自动带出下级、兄弟门店和上级。考勤、审批等其他业务的授权不能代替组织查看授权。
- 完整列表、翻页、关键字、状态筛选和 `status=ON&all=true` 的选择候选都用同一个范围，`total` 和 `rootCount` 只算看得到的。
- `orgUnitId` 传看不到的组织时返回 404，与不存在的组织相同。
- 看不到的上级写成 `parentId=0`。组织只返回编号、名称、编码、类型、状态和排序，不带负责人等资料。
- 一个组织都没有获准时返回空列表，总数为 0。撤销授权后，原登录会话的下一次查询就按新范围。
- 企业还没有登记组织版本时，同样按授权裁剪，不退回完整目录。
- 只有系统管理员能用 `POST /admin/v1/org-units` 和 `PUT /admin/v1/org-units/{id}` 直接改组织，有没有登记组织版本都一样。其他人的角色勾了组织维护也不生效，返回 403，页面不出现维护入口。登记组织版本以后，改动走组织变更审批，谁能申请看审批授权，不看这一项。
- 有岗位维护权的人只能新建和修改获准组织里的岗位，改归属时新旧组织都要获准。超出范围一律返回 404，不说明岗位是否存在。

办理入职、异动时选岗位用 `POST /admin/v1/enterprise-personnel/drafts/posts`，按本人的办理授权逐店给，与这里的查看范围无关。

### 新建、编辑与重试

- 新建提交 `DirectoryChange` 的 `requestKey`、`data`。不传目标编号、`updateMask` 或 `expectedVersion`。嵌套的 `data.id` 在新建与编辑中都应省略。
- 编辑在生成客户端请求的顶层传非零 `id`。客户端把它写入 URL，JSON 正文只含 `requestKey`、`expectedVersion`、`updateMask`、`data`。版本取自打开编辑时的记录。掩码为非空 lowerCamelCase 字段名数组，仅列本次改动。掩码以外保持原值。掩码内的字段会采纳零值或空集合，须显式填写期望值。
- 一次确认生成一个 1～128 字节的可见 ASCII 请求键，不含空格。双击时只发送一次。网络中断、无法判定结果时保留原键与整份输入重试，包括原数组顺序及开户密文。已收到成功回执而列表刷新失败时，只重查列表。
- [写事务](../../../src/backend/app/admin/service/internal/directory/command.go) 锁定当前租户行后重验会话及权限，再按租户、操作者和请求键检查已提交记录。同一资源、相同请求摘要重放原回执。换内容或资源复用旧键返回冲突。新请求校验对象版本，业务写入和 [DirectoryChange 审计](../../../src/backend/app/admin/service/internal/data/ent/schema/directory_change.go) 一并提交。任何一步失败均回滚。
- `DirectoryReceipt` 只返回 `id` 和 `version`。版本取该企业、资源、对象最近一次提交的审计编号，首次目录变更前为 "0"。不要自行加一。重新查询并按编号定位，重读关联和最新版本。取消编辑不发写请求，更新不存在的对象不能改发新增。

## 4. 组织和岗位的输入字段

| 资源 | 允许写入的字段 | 约束及只读字段 |
| --- | --- | --- |
| 组织 | `name`、`code`、`type`、`status`、`parentId`、`sortOrder`、`leaderId`、`description`、`isLegalEntity`、`registrationNumber`、`taxId`、`address`、`phone`、`email` | 名称、编码、类型、状态必填。企业内编码唯一，同一上级下名称唯一，顶层也检查重名。上级为零表示根节点，负责人为零表示清空。服务端返回 `path` 和获准查看的 `leaderName` |
| 岗位 | `name`、`code`、`type`、`status`、`orgUnitId`、`sortOrder`、`headcount`、`description` | 名称、编码、类型、状态和所属组织必填。企业内岗位编码唯一。编制数和排序为非负整数。服务端按权限返回 `orgUnitName` |

组织类型为 `COMPANY`、`DIVISION`、`DEPARTMENT`、`TEAM`、`PROJECT`、`COMMITTEE`、`REGION`、`OTHER`。岗位类型为 `REGULAR`、`MANAGER`、`LEAD`、`INTERN`、`CONTRACT`、`OTHER`。组织、岗位用 `ON` 启用、`OFF` 停用。停用保留原编号和历史记录。

组织不得挂到自身、后代或不可用的上级。已有启用下级、启用岗位或有效成员引用时拒绝停用。岗位仍有关联成员、下级岗位等有效引用时不能直接停用或换组织。先处理引用，再刷新原对象进行确认。没有级联删除入口。

## 5. 从建部门到指定负责人

1. 获权后查询 `GET /admin/v1/org-units?all=true`，按 `id`、`parentId` 构建组织树。上级候选限可用组织。先建上级，再在其下建部门。
2. 以合成上级编号 21 为例，向 `POST /admin/v1/org-units` 提交以下正文。示例编号、请求键和版本仅供说明，实际提交使用当前回执与新的随机键。

```json
{
  "requestKey": "sample-dept-add-01",
  "data": {
    "parentId": 21,
    "name": "联验部门",
    "code": "DEPT01",
    "type": "DEPARTMENT",
    "status": "ON",
    "sortOrder": 10
  }
}
```

3. 假设部门回执为 `{"id":32,"version":"47"}`，在 `POST /admin/v1/positions` 使用 `orgUnitId=32`，设置岗位类型、名称、编码、状态及编制。通过 `GET /admin/v1/positions?orgUnitId=32` 核对岗位和总量。
4. 在[用户管理](PLAT-api-and-sequence.md#directory)为合成用户选择组织、岗位和角色。需要按部门查找负责人时，有用户和组织查看权的经办人查询 `GET /admin/v1/users?orgUnitId=32&status=NORMAL&all=true`。负责人字段取本企业正常账号的用户编号。候选只有本人[看得到的用户](PLAT-api-and-sequence.md#user-scope)。用户目录不可见时隐藏候选，不得用空值覆盖原负责人。
5. 重新读取组织。若部门当前版本仍为 "47"，向 `PUT /admin/v1/org-units/32` 提交下例，只更新负责人及排序。成功后按原分支重新加载并核对排序、负责人和版本。快速切换分支时只采纳最后一次请求的结果，同时清理上一分支的选择。

```json
{
  "requestKey": "sample-dept-edit-02",
  "expectedVersion": "47",
  "updateMask": ["leaderId", "sortOrder"],
  "data": { "leaderId": 58, "sortOrder": 17 }
}
```

## 6. 拒绝、失败与复验

[服务错误映射](../../../src/backend/app/admin/service/internal/service/directory.go) 返回 HTTP 状态和业务 `reason`。请求层使用状态和原因分类，无需解析提示文字。

| HTTP | reason | 页面处理 |
| --- | --- | --- |
| 400 | `INVALID_DIRECTORY` | 核对必填项、状态、上级、掩码和关联，保留编辑内容供修正 |
| 401 | `SESSION_INVALID` | 按平台认证流程处理失效会话。禁止保留上个账号的目录数据 |
| 403 | `DIRECTORY_FORBIDDEN` | 停止操作，清理未授权详情、选择、统计和按钮，重新读取本人权限与菜单 |
| 404 | `DIRECTORY_NOT_FOUND` | 对象不存在或已不可见。关闭过期选择，刷新可见列表 |
| 404 | `NOT_AVAILABLE` | 隔离实例拦截旧 HR 路径。检查调用路径和运行模式 |
| 409 | `DIRECTORY_CONFLICT` | 重名、重码、旧版本或请求键冲突。重新读取后由经办人核对，不自动覆盖 |
| 409 | `DIRECTORY_IN_USE` | 先处理仍生效的下级、岗位或成员引用 |
| 503 | `DIRECTORY_UNAVAILABLE` | 读取展示失败和重试。提交结果不明确时沿用原请求重试 |

[基础路由及重放测试](../../../src/backend/app/admin/service/internal/server/holo_directory_test.go) 和[组织岗位路由测试](../../../src/backend/app/admin/service/internal/server/directory_org_test.go) 覆盖隔离、分页根数、引用、循环挂接、移动、并发和审计回滚。执行命令、OpenAPI 对照、真实 HTTP 结果及 PostgreSQL 回读以 [0002 验收记录](../../../plans/205963/tasks/0002-205963-task.md) 为准。界面动作另看 [0003](../../../plans/205963/tasks/0003-205963-task.md)。
