# AI 接入的接口约定

[计划 203216](../../203216-20270101-plan.md) · [设计](agent-access.md) · [命令行任务 0021](../tasks/0021-203216-task.md) · [谁能看什么](permissions.md)

2027-01-01　命令行 `oshrm`、本机 MCP 和网页都按这份写好了。登录、令牌和撤销的后端也已写好，见[任务 0024](../tasks/0024-203216-task.md)，真实命令行连真实后端走通过。本人资料、待办、组织、岗位四个只读接口也写好了，见[任务 0025](../tasks/0025-203216-task.md)。都没有部署。

设计里已有的规则不重抄：令牌规则见[设计 4.2](agent-access.md#s4)，令牌表见[附录 B1](agent-access.md#a2)。这里只写设计没写清的部分。

**还没定的只剩 1 件，在[第 8 节](#s8)。** 共用的接口定义已写成代码，在 `internal/agentaccess/` 和 `api/protos/` 的 `agent.proto`、`i_agent.proto`。

## 1. 地址一览

| 地址 | 谁来调 | 凭什么 | 做什么 |
| --- | --- | --- | --- |
| `POST /agent/v1/login/start` | 命令行 | 不用登录 | 发起登录，拿短码 |
| `POST /agent/v1/login/poll` | 命令行 | 取令牌用的凭据 | 查本人允许了没有，允许后取回令牌 |
| `POST /admin/v1/agent-logins/view` | 网页 | 网页登录 | 按短码看是哪台电脑 |
| `POST /admin/v1/agent-logins/decide` | 网页 | 网页登录 | 允许或拒绝 |
| `POST /admin/v1/agent-tokens/list`、`revoke` | 网页 | 网页登录 | 本人看自己登录过的电脑、撤销 |
| `POST /admin/v1/enterprise-users/agent-tokens/list`、`revoke` | 网页 | 网页登录，要有用户管理权限 | 管理员看某个账号的、撤销 |
| `GET /agent/v1/token` | 命令行 | 令牌 | 令牌自己的情况：范围、账套、到期 |
| `GET /agent/v1/me` | 命令行、MCP | 令牌，`profile:self` | 本人资料 |
| `GET /agent/v1/todos` | 命令行、MCP | 令牌，`todo:self` | 本人待办 |
| `GET /agent/v1/org-units` | 命令行、MCP | 令牌，`org:read` | 组织 |
| `GET /agent/v1/positions` | 命令行、MCP | 令牌，`position:read` | 岗位 |

网页上的都放在 `/admin/v1/`，因为令牌只能调 `/agent/v1/`。这样程序拿着令牌，也没法替人点「允许」。不放在 `/admin/v1/hcm/` 下面，因为纯目录模式会整段拦掉。

## 2. 共同规则

**请求头**

| 请求头 | 内容 |
| --- | --- |
| `Authorization` | `Bearer` 加令牌。登录的两步不带 |
| `X-Oshrm-Channel` | `cli` 或 `mcp`。对方自报，只能用来显示「通过命令行」，不能用来判断权限 |
| `User-Agent` | `oshrm/版本号` |

**成功**

```json
{ "ok": true, "status": "ok", "data": {}, "meta": { "requestId": "req-0001", "asOf": "2027-01-01T09:30:00+08:00" } }
```

**失败**

```json
{ "ok": false, "status": "error", "error": { "code": "FORBIDDEN", "message": "没有查看组织的权限", "hint": "请联系系统管理员", "requestId": "req-0002" } }
```

- 代码和网络状态照[附录 B3](agent-access.md#a2)。命令行以 `error.code` 为准，认不出才看网络状态。
- `Content-Type` 必须是 `application/json`，整个返回不超过 2 MB。不符合时，命令行报「对方的返回不是 HRM 的格式」，退出码 9。
- **不要跳转。** 命令行遇到 3xx 就停，不会跟过去。没登录时返回 401，不要跳到登录页。
- 加 `Cache-Control: no-store`。401 带 `WWW-Authenticate: Bearer`，429 带 `Retry-After`，单位是秒。
- `message` 和 `hint` 不带业务文字、姓名和内部错误。
- 令牌到期、撤销、账号停用、根本不存在，401 的说法完全一样。
- 地址末尾多一个 `/`，或方法不对，返回 404。
- 总开关关闭时，`/agent/v1/` 全部返回 503 `UNAVAILABLE`，说「AI 接入没有开启」。
- 不支持的参数一律 400，包括 `/me` 带了任何参数。不要悄悄忽略。

**两个容易踩的坑。** 现有接口用 protobuf 转 JSON，照用会不符合约定：

1. 它会省掉 `0` 和 `false`。`total`、`hasMore`、`linked`、`enabled` 必须写出来。命令行看到列表缺 `total` 或 `hasMore`，会当成出错，免得把一页当成全部。
2. 它把 `uint64` 写成文字。`total` 和组织的 `id` 必须是数字。

**翻页**

- 命令行每次都带 `page` 和 `pageSize`。别的调用方不带时用 1 和 20。`pageSize` 最大 100，超出返回 400。
- `meta` 里写 `page`、`pageSize`、`total`、`hasMore`。超过最后一页时返回空列表，不报错。
- 排序要固定，最后按编号排，保证没有重复和遗漏。两次翻页之间数据变了，可能错一条，首批接受。
- `total` 只算本人能看到的。

**文字**：去掉控制字符，每项最多 200 个字。命令行会再做一遍，但后端不能指望它。

## 3. 短码登录

```text
命令行                         后端                          本人的浏览器
  │ start（电脑名字）  ───────▶ │                                │
  │ ◀── 短码、站内路径、凭据     │                                │
  │ 显示网址和短码 ─────────────┼──────────────────────────────▶ │ 先登录 HRM
  │                            │ ◀──── view（短码） ───────────── │ 核对短码和电脑名字
  │ poll（凭据） ─────────────▶ │                                │
  │ ◀── 还在等                  │ ◀──── decide（允许、范围） ────── │ 点「允许」
  │ poll（凭据） ─────────────▶ │ 这时才生成令牌                   │
  │ ◀── 令牌，只给这一次         │                                │
```

### 3.1 发起 `POST /agent/v1/login/start`

请求 `{ "deviceName": "模拟电脑", "channel": "cli" }`，返回的 `data`：

| 字段 | 说明 |
| --- | --- |
| `deviceCode` | 取令牌用的凭据。`oshrm_dev_` 加 32 字节随机数（base64url）。**只给命令行，网页上不出现** |
| `userCode` | 给人核对的短码，`XXXX-XXXX`，大写。用 `BCDFGHJKLMNPQRSTVWXZ` 这 20 个字母，不会拼成词，也不易看错 |
| `verificationPath` | 站内路径，如 `/agent-login?code=BCDF-GHJL`，必须以一个 `/` 开头。命令行把它拼在自己配置的网址后面 |
| `expiresIn` | 多少秒后失效，固定 600。大于 600 命令行会拒绝 |
| `interval` | 隔几秒查一次，建议 5 |

- 返回站内路径，不返回完整网址。后端不用知道自己的公网地址，命令行也不会把人带到别的网站。
- `deviceName` 是对方自报的，最多 64 个字，去掉控制字符。为空返回 400。
- 每个网络地址每分钟最多 10 次。同时进行中的登录总数也要有上限，建议 1000，满了返回 429。

### 3.2 取回 `POST /agent/v1/login/poll`

请求 `{ "deviceCode": "..." }`。

| 情况 | 返回 | 命令行退出码 |
| --- | --- | --- |
| 本人还没点 | 200，`"ok": true, "status": "pending_login"` | 10 |
| 已允许 | 200，`"status": "ok"`，`data` 见下 | 0 |
| 本人拒绝 | 403 `FORBIDDEN` | 4 |
| 过期、已取过、不认识 | 401 `UNAUTHENTICATED`，三种说法相同 | 3 |
| 查得太快 | 429 `RATE_LIMITED` | 8 |

允许后的 `data`：`token`，加上 [3.4](#s34) 的四项。

- **令牌在这一刻才生成，不在点「允许」时生成。** 这样库里从头到尾只有摘要，不用临时存明文。
- 「标记已取」和「写入令牌」要在同一个事务里。两个请求同时来，只有一个能拿到。
- 取回时再查一遍：账号正常、代次没变、对应员工没变、有效令牌不到 5 个。不满足返回 403，并说明原因。
- 令牌写法：`oshrm_pat_` 加 32 字节随机数（base64url，43 个字）。命令行接受 32 到 128 个字，别的写法不收。
- 返回在路上丢了，令牌就找不回来。本人到网页撤销，再重新登录。

### 3.3 网页上的两步

`view` 请求 `{ "userCode": "BCDF-GHJL" }`，返回：

| 字段 | 说明 |
| --- | --- |
| `deviceName`、`channel` | 对方自报的，只供显示 |
| `startedAt`、`expiresAt` | 发起时间、短码失效时间。网页上的剩余时间按本人电脑的时钟算，只供参考，过没过期以后端为准，所以不另给剩余秒数 |
| `profile` | 能不能选本人资料 |
| `books[]` | 本人能进的账套。每个账套带 `bookId`、`name`，以及本人现在能读的 `scopes`。不同账套的权限可能不同，所以按账套分开给 |

`decide` 的请求：

| 字段 | 说明 |
| --- | --- |
| `userCode` | 短码 |
| `decision` | `ALLOW` 或 `DENY` |
| `scopes` | 允许时必填，只能从四项里选，而且本人现在就有这项权限 |
| `days` | 1 到 90，页面默认 30 |
| `bookId` | 选了待办、组织、岗位时必填，只能是本人能进的账套 |
| `requestKey` | 防重复提交，写法同现有接口 |

- 短码不存在、过期、已处理，说法相同：「短码不对或已过期」。
- 同一个账号 10 分钟内输错 5 次，就停 10 分钟。
- 页面必须显示电脑名字、发起时间和「只允许你自己刚刚发起的登录」，并写明「AI 工具读取的内容会发送给该工具的模型提供商」。
- 入职专用账号正式入职以前，不能允许。正式入职后只能选本人资料。
- 短码只填进输入框，不能一打开网址就自动允许。

**存在哪里：** 进行中的登录建议只放内存，`deviceCode` 只存摘要。重启后失效，重新发起就行。现在只有一个实例，够用。要多开实例时再建表。

<a id="s34"></a>

### 3.4 令牌自己的情况 `GET /agent/v1/token`

`oshrm status` 用它。任何有效令牌都能调，不需要范围，不返回业务资料。

| 字段 | 例子 | 说明 |
| --- | --- | --- |
| `deviceName` | `模拟电脑` | 网页上显示的名字 |
| `scopes` | `["profile:self", "org:read"]` | 令牌的范围 |
| `book` | `模拟账套` | 账套名称，没有选时为空 |
| `expiresAt` | `2027-01-31T09:30:00+08:00` | 到期时间 |

不返回令牌编号、前缀、账号和本人姓名。

### 3.5 网页上看和撤销

清单每一项有 `id`、`deviceName`、`channel`、`scopes`、`book`、`createdAt`、`expiresAt`、`lastUsedAt`、`status`。**不返回令牌、摘要和令牌开头几位**，用电脑名字和时间辨认就够。

| `status` | 意思 |
| --- | --- |
| `ACTIVE` | 有效 |
| `EXPIRED` | 已到期 |
| `REVOKED` | 已撤销 |
| `INVALID` | 没到期也没撤销，但账号停用过、改过口令或换了对应的员工，已经不能用 |

- `enabled` 说明总开关有没有开。关闭时不能发起和允许，仍能查看和撤销。网页的入口在开启时，或本人还有有效的登录时才显示。
- 管理员撤销必须写原因。不能替别人允许，也不能替别人签发。
- 撤销返回撤销后的清单。同一个 `requestKey` 重复提交，结果相同。

### 3.6 网页六个接口的失败原因

格式沿用平台现有的 `{code, reason, message, metadata}`，不用 `/agent/v1/` 的那一种。页面先认 `reason`，认不出再看网络状态。

| `reason` | 网络状态 | 什么时候 |
| --- | --- | --- |
| `AGENT_CODE_INVALID` | 404 | 短码不存在、过期、已处理。看和决定两步相同，说法也相同 |
| `AGENT_CODE_LIMITED` | 429，带 `Retry-After` | 10 分钟内输错 5 次 |
| `AGENT_DISABLED` | 503 | 总开关没开。只用于看短码和决定；清单和撤销照常可用，清单给 `enabled: false` |
| `AGENT_ENTRY_ONLY` | 403 | 入职专用账号还没有正式入职。看和决定两步都先查这一项，再查短码，也不计入输错次数 |
| `AGENT_SCOPE_CHANGED` | 409 | 决定时，所选的范围或账套本人已经没有了 |
| `AGENT_TOKEN_LIMIT` | 409 | 决定时已有 5 个有效的，先告诉本人。取回时还要再查一遍 |
| `AGENT_TOKEN_NOT_FOUND` | 404 | 要撤销的不存在，或不属于这个账号。两种不区分 |
| `AGENT_REASON_REQUIRED` | 400 | 管理员没填原因，或超过 500 字 |
| `AGENT_INVALID` | 400 | 提交的内容不合规 |
| `AGENT_REQUEST_CONFLICT` | 409 | 同一个 `requestKey` 换了内容再提交 |
| `ACCOUNT_FORBIDDEN`、`ACCOUNT_NOT_FOUND`、`PLAT_UNAVAILABLE` | 403、404、503 | 沿用现有 |

**重复提交：** 同一个人用同一个 `requestKey` 再次提交同样的决定，返回第一次的结果，不能返回 `AGENT_CODE_INVALID`，否则断网重试会误报「短码不对」。内容不同则拒绝。第一次的结果保留到短码失效为止。

## 4. 本人资料 `GET /agent/v1/me`

不带参数，不看账套。取数用「我的资料」的同一个读取函数（`PersonnelMyProfile.ReadMyProfile`）。

| 字段 | 对应现有字段 | 说明 |
| --- | --- | --- |
| `linked` | `linked` | 账号有没有对应的员工档案。没有时其余为空，仍是 200 |
| `name` | `name` | 本人姓名 |
| `jobs[].company` | `company` | 公司 |
| `jobs[].department` | `department` | 部门，可能为空 |
| `jobs[].store` | `store` | 门店 |
| `jobs[].position` | `position` | 岗位 |
| `jobs[].supervisor` | `supervisor` | 直属上级姓名，可能为空 |
| `jobs[].relation` | `relation` | 用工类型 |
| `jobs[].status` | `status` | 员工状态 |
| `jobs[].hiredOn` | `hiredOn` | 入职日期，`年-月-日` |

**去掉了 `staffNo`（工号）。** 现有接口有这一项。设计写「完全相同」，这次的要求是「员工编号不能返回」，两边冲突，按严的做。

## 5. 本人待办 `GET /agent/v1/todos`

只返回**等本人处理**的，按提交时间从新到旧。包括现有工作台 `tab=pending` 的那些，以及等本人审批的组织申请。

| 字段 | 对应 `WorkItem` | 说明 |
| --- | --- | --- |
| `title` | 不能直接用 `title` | 见下 |
| `kind` | 由 `kind` 换成中文 | 固定清单：入职、调动、离职、资料更正、银行卡核对、同名核对、原工号核实、组织。不认识的写「其他事项」 |
| `requiredAction` | `required_action` | 例如审批、确认接收、核对银行卡 |
| `store` | `store_name` | 门店，可能为空 |
| `submittedAt` | `submitted_at` | 带时区的时间。同名核对没有提交时间，用核对发起的时刻 |
| `waiting` | `waiting` | 现在是「审批人」「等系统核对」这类说法，**不能改成姓名**。核对类固定写「核对人」，组织申请写「审批人」 |
| `path` | 没有，要新拼 | 站内路径，由后端写全，`#` 不能省，命令行只在前面拼网址。有单据编号的是 `/#/app/workbench/pending?caseId=编号`，没有编号的是 `/#/app/workbench/pending`，组织申请没有办理页，为空。不带姓名和员工编号 |

**账套：** 一份令牌只能读一个账套，网址里不写账套。本人在网页上如果正停在另一个账套，打开后会说明「不在你当前账套的待办里」，换账套再打开即可。

**标题不能照抄现有的。** 「核实原工号」这一类，现有标题是「核实原工号」加姓名加工号（`per_old_staff_desk.go`）。接口要按事项类型给固定标题。组织申请的标题是组织名称，可以用。

**不返回：** `content`、`opinion`、`reason`、`submitter`、`employee_name`、`staff_no`、`person_id`、`position_name`、`decision`、`blocked_*`、`situation`、`progress`、`accept_no`、`case_id`、`result_ref`。

现有工作台翻页要带 `snapshot`，这里不要求。数据变了就按新的算。

## 6. 组织 `GET /agent/v1/org-units`

| 字段 | 对应 `OrgSnapshot` | 说明 |
| --- | --- | --- |
| `id` | `node.id` | 数字。只用来对上下级 |
| `parentId` | `node.parent_id` | 最上级，或上级不在本人范围内时为 `null`。不能露出看不到的上级编号 |
| `name` | `node.name` | 名称 |
| `kind` | `kind` 换成中文 | 有两套。登记过组织版本的用：集团、单体公司、品牌公司、经营公司、门店、部门、档口。没登记的用原目录的：公司、事业部、部门、团队、项目组、委员会、区域中心。不认识的写「其他」 |
| `enabled` | `node.status` | 是否启用 |

- 只给今天的，不接受日期参数。上级排在下级前面。
- 现有 `VisibleTree` 会先调 `syncTree`，可能写库。令牌读取要跳过这一步，直接用后面的 `readVisible`。
- **不返回：** 负责人、电话、地址、编码、品牌、历史、合并记录、描述、编制。
- **会遇到 409 的一种情况：** 组织变更到了生效日，但本企业当天还没人打开过网页。落实变更这一步现在由网页顺带做，查询接口不写库，所以做不了。提示会请本人重新查询，还不行就先打开一次网页。岗位接口相同。

## 7. 岗位 `GET /agent/v1/positions`

| 字段 | 对应 `DirectoryItem` | 说明 |
| --- | --- | --- |
| `name` | `name` | 名称 |
| `code` | `code` | 岗位编号，不是员工编号 |
| `org` | `org_unit_name` | 所属组织 |
| `enabled` | `status` | 是否启用 |

现有结构是通用的，还有电话、税号、登记号、描述、负责人、编制，**都不返回**。

**只给本人看得到的组织里的岗位。** 没有组织查看权时返回 403。

<a id="s8"></a>

## 8. 已定的和还没定的

| 编号 | 问题 | 结果 |
| --- | --- | --- |
| 1 | 本人资料要不要返回**本人自己的工号** | **不返回**。网页「我的资料」里照旧能看到 |
| 2 | 多一个小接口 `GET /agent/v1/token` | **加**。没有它，`oshrm status` 看不出令牌已被撤销 |
| 3 | 直属上级的姓名会发给 AI 工具的模型公司 | **还没定**，和[设计第 1 节](agent-access.md#s1)的合规问题一起等答复。接口先按返回写，总开关默认关闭，答复前只用虚构数据 |
| 4 | 待办里「现在等谁」要不要写姓名 | **不写姓名**，只写「审批人」这类说法 |
| 5 | 各种次数：发起每分钟 10 次、输错 5 次停 10 分钟、进行中最多 1000 个 | 先按这些值，试用时再调 |

## 9. 替后端定下的

设计没写，按下面定了。觉得不合适就告诉我，命令行跟着改：

- 登录分 `start` 和 `poll` 两步，都用 POST，凭据放正文，不进网址。
- 网页上的两步放在 `/admin/v1/agent-logins/`。
- 令牌在取回那一刻才生成。
- 网址都给站内路径，由命令行拼。
- 短码的字母表、凭据的开头 `oshrm_dev_`、查询间隔 5 秒。
- 太频繁时，命令行在 `error` 里多给一项 `retryAfterSeconds`，取自 `Retry-After`。
- 提醒 `meta.notice` 由命令行固定填写，后端写不写都行，写了也不采用。

## 10. 怎么核对后端做得对不对

命令行的模拟后端就是这份约定的样子，在 `src/cli/oshrm/internal/testkit/`。后端做好以后：

1. 每个接口的字段集合，和第 3.4 节到第 7 节的表完全相等，多一项少一项都不行。
2. 在测试环境用虚构数据，运行 `oshrm login --server 测试网址`，再依次运行四项查询、网页撤销、再查一次。
3. 撤销以后，四项和 `status` 的退出码都要是 3。

以后要加字段，先改这份约定，再改后端和命令行。命令行只认列出的字段，后端先多给也不会显示出来。
