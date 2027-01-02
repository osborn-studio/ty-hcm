# 员工与任职接口及办理时序

这是后端协议及调用说明。页面交付边界见 [移交清单](../../../HANDOFF-02.md)。协议和消息以 [管理端绑定](../../../src/backend/api/protos/admin/service/v1/i_enterprise_personnel.proto)、[人员消息](../../../src/backend/api/protos/hcm/service/v1/personnel.proto) 和 [OpenAPI](../../../src/backend/api/openapi/openapi.yaml) 为准。

**前端接入从[150 个操作与实测请求](PER-entry-contract.md#http-0070)开始。** 版本 `1106c34f5`，真实写入关闭。使用 [同版 OpenAPI](../../../src/backend/api/openapi/openapi.yaml) 在本地查看 Swagger。测试按操作名、HTTP 方法、完整路径、请求和响应消息核对生成客户端，再由独立选账进程验证会话与权限边界。没有验证部署环境的在线 Swagger UI。

| 要办理的事 | 起点和后续动作 |
| --- | --- |
| 员工入职 | [登录名预查、选岗与草稿](PER-entry-contract.md#flow-9) → [发单、归属与原号](PER-entry-contract.md#ops-2) → [本人填写](PER-entry-contract.md#ops-1) → [核验](PER-entry-contract.md#ops-3) → [审批](PER-entry-contract.md#ops-9) → [到岗](PER-entry-contract.md#ops-4) |
| 人员与任职 | [名册及文件](PER-entry-contract.md#ops-10) → [资料更正](PER-entry-contract.md#ops-6)、[档案合拆](PER-entry-contract.md#ops-7)或[异动与离职](PER-entry-contract.md#ops-8) → [交接](PER-entry-contract.md#ops-5) |
| 页面入口 | [菜单、列表、工作台与审批对照](PER-entry-contract.md#pages) · [员工详情与入职单详情](PER-entry-contract.md#reads) |
| 批量办理与设置 | [导入和启用](PER-entry-contract.md#ops-12) · [字段矩阵](PER-entry-contract.md#ops-11) · [旧单回查](PER-entry-contract.md#ops-13) · [停用清单](PER-entry-contract.md#ops-14) |
| 失败与恢复 | [错误处理](PER-entry-contract.md#errors) · [字段字典](PER-entry-contract.md#messages) · [未验边界](#pending-0072) |

合成请求的状态码只针对表内身份和前置。空集合不能当作具备办理资格，冲突不能当作已经办成。授权后成功回读、单项撤权和成功写入重放分别见下文用例与[分组实测记录](../../../plans/756044/tasks/0070-756044-task.md)。

入口协商涉及两个 GET 请求，路径分别为 `/admin/v1/routes` 和 `/admin/v1/enterprise-personnel/capabilities`。新版服务仅在无查询参数且收到唯一的 `X-Hcm-Personnel-Entry: 1` 声明时识别该版本。权限、选账和有效期仍由服务端独立校验。`/admin/v1/routes` 另在唯一请求头 `X-Hcm-Personnel-Entry: 3` 下返回人事页面分组，见[单据列表、工作台与审批对照](#pages)。管理端两处都已声明版本。只有名册查看权、没有任何办理动作的人，`capabilities` 在版本 1 下返回空 `items` 和可看的 `rosterEntries`，不带请求头仍返回 403。`rosterEntries.until` 最晚到当天结束，到点由页面清空后重新读取。

## 1. 会话与请求约定

- 先登录、选账，再查询 `capabilities`。这是唯一的 GET，不附加查询参数。按 `items` 中的 `action`、`objectId` 和截止时刻 `until` 决定哪些动作可见，到达截止时刻即失效。用户管理资格与人事业务权限分别核实。
- 其余请求用 POST 和 JSON，字段用 lowerCamelCase。不能在请求中指定另一个操作者、企业或当前登录账套。工资预览的 `bookId` 是要核对的主核算账套，仍受会话授权限制。
- 人员号、工号、单据 ID、版本号、修订号按协议保留字符串。保留 `0007` 的前导零和长编号全部位数。页码、页大小和 `generation` 等按协议使用数值。不要把缺失字段补成 0、空字符串或已清空。
- 业务日期用 `YYYY-MM-DD`，工资月用 `YYYY-MM`。按账套、工作地或核算依据规定的业务日传入，避免从浏览器的 UTC 日期截取。界面首末日都包含当天。服务端按当地日界判断，离职最后工作日仍在册，次日起退出。不要用增加固定 24 小时计算下一天。带时区时点展示时标明时区。
- 写操作生成独立请求号 `requestId` 并和本次动作绑定。断连时保留原号及原内容，先查原单或批次。需要重放时请求号与内容均保持一致。修改内容须重新核实最新版本，再发新的动作。导入确认另有 `commandId`，不可与原批次号混用。

## 2. 查名册和修改备注

| 顺序 | 前端动作 | 预期响应和下一步 |
| --- | --- | --- |
| 1 | 用 `day`、`month` 或 `first` 与 `last` 中的一种查询期间，按需提供获权筛选和排序 | 从 `items` 取可见行。区分 `total`、`people`、`employments`、`segments`，分别对应当前粒度行数、人数、雇佣数、段数 |
| 2 | `grain` 取 `PERSON`、`EMPLOYMENT` 或 `SEGMENT`。翻页保留筛选、排序、页大小与首页 `snapshot` | 条件改变时从首页重新取快照。一个人可以有多份雇佣。用 `employmentNo`、`segmentNo` 区分，不以工号代替行键 |
| 3 | 用原查询连同快照和本行 `key` 请求详情 | 查看当前可见关系。展开第二雇佣时保留原期间、页签、行及返回位置。期间份额缺失与真实零值分别显示 |
| 4 | 从该行取得 `version`，仅提交允许修改的 `note` | 成功后使用新版本并重取首页。旧详情及旧列表均可能返回 409。清空时省略 `note`，另外传 `clear=true` 与 `confirm=true` |

姓名和卡尾号分别核权。只有同一条获权名册详情具有卡尾掩码权限，且存在与账套、人员、门店及观察日相符的签认记录，才可能返回 `cardTail`。格式为四个星号和四位数字。列表、备注回执与导出不携带尾号。禁止回写掩码或按不可见原文排序。来源签认异常时应停止展示，不能沿用缓存。

### 日名册、详情与导出

日名册的四个 POST 请求共用 [PersonnelDaily 绑定](../../../src/backend/api/protos/admin/service/v1/i_personnel_daily.proto) 和 [DailyRosterRequest](../../../src/backend/api/protos/hcm/service/v1/personnel_daily.proto)。

1. 调用 `/admin/v1/enterprise-personnel-daily/list`，按业务日 `day` 和页签 `tab` 查询。例如在职用 `ACTIVE`，可传完整姓名 `search`。先按工作范围筛选，再按人归并。分开显示人数 `total`、工作数 `jobs` 和段数 `segments`。快照失效时按 `reset` 回到首页。
2. 调用 `/admin/v1/enterprise-personnel-daily/detail` 时保留原查询，带上列表的 `snapshot` 和行 `key`。换卡待核时，获权经办 HR 仍见原卡。独立核准后重新查列表和详情，按同一版本展示 `fields` 中的 `bank.name` 和 `masked` 中 `bank.number` 的后四位。列表不含卡号。撤销经办权后重用旧详情请求返回 403，此时清除旧详情。
3. 点「查看」时调用 `/admin/v1/enterprise-personnel-daily/reveal`，`target` 沿用打开详情的整组查询，`item` 只传 `identity.number`、`bank.number`、`salary` 中的一项。每次成功留下一条查看记录，卡号保留前导零。关页、换人、切换公司、换账套、切到后台、`accessVersion` 变化或显示满一分钟时，清除已显示的内容。
4. 调用 `/admin/v1/enterprise-personnel-daily/export` 时传原查询、快照、独立的 `requestId` 和不重复的 `fields`。新旧名册导出只收 `name`、`staffNo`、`company`、`department`、`store`、`position`、`relation`、`status`、`date`、`payGroup`、`phone`。完整手机号逐行验权，混合范围先去掉该列或缩小范围。生成与下载再次验权，下载另需下载资格。每人每账套滚动一分钟内文件上限 10 次、预览上限 60 次，收到 429 按返回时间重试。

名册内身份证与银行卡内容限获权 HR。审批人、到岗确认人仅能在自己经手的入职单上核看身份证，不能查看银行卡。登记表和其他材料原件仅经办 HR 可打开。

### 工作台及恢复

调用 `POST /admin/v1/enterprise-personnel/approvals/desk` 时按 `tab` 分别查待办 `pending`、发起 `mine`、已办 `handled` 和受阻 `blocked`。以 `caseId` 定位入职、异动或离职单。按当前 `actions` 提供操作，提交时再次验权。转正获批后遇到锁期，受阻项显示 `PER_PERIOD_LOCK`，独立处置人终止后刷新列表。离职替代单失去唯一审批人后，例外退回只影响替代单，原截止不变。

重连后重新读取获权提示，旧会话退出后返回 401。只凭原列表缓存不能恢复按钮。旧响应到达时先比对登录身份、账套和当前查询。

`TestPER0070Visible` 在独立进程用 `page=1`、`size=20` 及合成业务日查名册。工号 `0099` 得空页和快照。重启后原会话访问本人信息返回 401，重登后查 `0007`，原始响应中 `people`、`employments`、`segments` 均为 1，`personNo` 为 `P0007`，`status` 为 `PROBATION`，没有姓名原文。以原查询加 `snapshot` 和行 `key` 取详情，单号及任职段与库内一致。撤名册权后原列表和详情均为 403。两个名册都用 `size`，传 `pageSize` 给 `roster/list` 实测 400。本人登记列表使用 `pageSize`。

### 名册备注的字段掩码与回执

旧入口 `SavePersonnelNote` 与工作备注共用正文筛查。备注内部可保留换行、回车和制表符。其他控制字符、星号、可识别的手机号、证卡号码和工资金额按无效输入拒绝。筛查号码时忽略常见连字符、空格及换行。正常交接日期、项目符号、只提及证件名称、普通报销及每月交接次数可保存。筛查不保证识别故意拆写的内容，仍禁止在备注里存放受限资料。

新详情投影对命中筛查的旧备注仅标示“暂不可显示”，不返回正文或上一版，其他已获权字段照常可读。重复版本及无效日期仍按冲突处理。该状态的外部消息字段待接口接入后核实。

调用 `POST /admin/v1/enterprise-personnel/roster/note` 时，字段掩码 `updateMask` 只填 `note`。下面的合成示例首次填写当前工作的备注，从版本 `"0"` 推进到 `"1"`，内容为“交接确认”。实际请求要把 `<day>`、`<snapshot>` 和 `<key>` 换成同一次获权查询的业务日、快照和行键，使用该行当前版本，并为这次修改生成独立的 `<requestId>`。

<!-- PER-NOTE-REQUEST -->
```json
{
  "expectedVersion": "0",
  "note": "交接确认",
  "requestId": "<requestId>",
  "target": {
    "key": "<key>",
    "query": {
      "day": "<day>",
      "snapshot": "<snapshot>"
    }
  },
  "updateMask": "note"
}
```

以下节选响应中的备注和新版本。此账号只有旧的姓名掩码许可，列表、详情及备注回执均不返回 `name`。有原文查看权时返回完整姓名。导出姓名要求同一份授权允许读取原文。前端与下游联调时应复验字段掩码只更新备注，旧快照失效后重新查询，再用新会话回读已保存的备注和版本。

<!-- PER-NOTE-REPLY -->
```json
{
  "note": "交接确认",
  "version": "1"
}
```

## 3. 查重、草稿和独立审批

离职关联操作复用 `PreviewPersonnelApproval` 和 `ChangePersonnelApproval`。在原离职上携带当前修订、审批版本、代次和执行版本，获得预览签名后凭同一内容送审，再由独立审批人对新单使用 `APPROVE`。原因只填普通说明，受理时密封。核准并生效前原安排不变。相同请求号不得更换日期或撤销标记。

- `VERIFY_EXIT_REPLACEMENT` 要求独立的 `verify_exit_replacement` 授权，命令域为 `PER_VERIFY_EXIT_REPLACEMENT`。独立办理人核实当前提交人永久失权、仍须办理且无未知结果和其他在办。核实证据绑定原修订、执行版本和截止代次，任一变化须重核。
- `EXIT_REPLACE` 要求独立的 `exit_replace` 及离职办理授权，命令域为 `PER_EXIT_REPLACE`。由未参与核实的另一位 HR 在原单上预览，签名绑定核实证据。两个动作均不带 `reason` 或 `exitChange`。服务器按同一员工、内容和现行截止另单送审，退回或撤回保留原安排，终审通过才封存原执行并切换提交人。
- `RESCHEDULE_EXIT` 要求独立的 `reschedule_exit` 授权，命令域为 `PER_RESCHEDULE_EXIT`。在 `exitChange.lastDay` 填新的当地最后工作日，格式为 YYYY-MM-DD，不能同时撤销。
- `CANCEL_EXIT` 要求独立的 `cancel_exit` 授权，命令域为 `PER_CANCEL_EXIT`。禁止传入 `exitChange`，包括空对象。生效后旧截止意图失效，已撤销的授权不会自动恢复。
- `RECHECK_EXIT` 由关联改动单的当前经办在审批前补核，命令域为 `PER_RECHECK_EXIT`。带关联单版本、修订和代次，不带执行版本、原因或日期。原办理动作授权和受影响范围须仍完整。核查日、现卡或在职范围变化时暂停同意，仍可退回或撤回。离职清单按同一份依据比对，只有跨日、换卡、资料或任职再改后，才在 `linked[].actions` 给出 `RECHECK_EXIT`，`situation` 同时写「请补核」。刚送审或补记完两处都不再给出。原离职日未过时，改资料不算。能否批准仍以审批预览为准。补记后必须重新预览批准，补核不改申请内容。
- `CONFIRM_EXIT` 要求独立的 `confirm_exit` 授权，命令域为 `PER_CONFIRM_EXIT`。在实际截止和收权后凭原单版本预览、确认，不带 `reason` 或 `exitChange`。回执按有效安排显示末日及每项交接，结果不明保留原号回查。
- `RESTORE_EXIT` 在已确认的离职上凭 `restore_exit` 授权提交，命令域为 `PER_RESTORE_EXIT`。仅允许填更晚的 `exitChange.lastDay` 或单独设 `exitChange.revoke` 为真，必须一步独立审批，批准人另验 `restore_exit_approve`。延至今天及以后还需双方对应的离职办理和批准权。更正生效后，历史延后不再发起确认，未来安排则使用新受理号、修订和执行版本继续办理。

1. **来源引用**由 `objectId`、`sourceKey` 和 `sourceVersion` 组成。查重首次不传 `traceId`。按结果分别处理未命中、唯一、候选、冲突和待核。待核只保留跟踪号，用原来源和 `traceId` 回查。不得从隐藏结果推断人数。只有可见候选才显示脱敏姓名、号码和依据。
2. **同名核对**由受控来源独立核准。不能在客户端勾选“异人”绕过查重。同名且同工号时，按企业、原公司和观察日回查。已归并、多候选、强标识冲突或旧核准失效时，保持阻断并交核准人员处理。

   `POST /admin/v1/enterprise-personnel/names/task` 的 `roster` 供获权的无图旧档核证使用。本人和候选的照片状态分别为 `subjectPhotoState`、`candidatePhotoState`，NEVER 表示从未收取，PURGED 表示已清除，AVAILABLE 表示有本人新证。入职详情同时返回本人新证引用和旧档核证，两类均须实际查阅。`source` 和 `sourceRevision` 指向候选已核准的 ENTRY 或 REVIEW，本单使用任务的 `revisionId`。`comparison` 只返回 SAME、DIFFERENT 或 UNKNOWN，不返回证件号码或标记。`history` 仅含当前候选获权期间的雇佣号 `employmentNo`、有效起止日 `validFrom` 和 `validUntil`。依据不足不能下结论。名单、标识或工作版本改变后须重新打开。列表和纯取件不登记名册打开记录。
3. **入职草稿**走待发起稿：`drafts/entry/create`、`save`、`read` 新建、替换和回读，登记号由系统分配，发单时把回读的 `target` 放入 `draft`，见[发起入职](#entry-draft)。旧 `drafts/create`、`drafts/save`、`drafts/preview` 已停用，有权者返回 409 `PER_LEGACY_DISABLED`，见[停用清单](PER-entry-contract.md#ops-14)。存量旧稿的读取、原件和作废见[存量批次、草稿与回查](PER-entry-contract.md#ops-13)。
4. **原件**用 `target`、`fileName` 和 Base64 的 `content` 上传。仅精确材料上传入口放宽普通 64 KiB 请求体限制，解码后原件上限 20 MiB。下载要提交原目标、文件 ID、版本、摘要和扩展名组成的材料引用。只保存受控字节及文件类型，不拼接服务器路径。
5. **送审、批准和执行**沿用原单 `caseId`、`revisionNo` 与当前 `expectedVersion`，有待办代次时带 `generation`，执行动作另带 `executionVersion`。先用 `action` 预览，确认仍是原操作后追加该次 `proof` 和请求号再提交。经办人送审、独立审批人批准和执行投递均分别预览。禁止转交旧证明或用换号、代理绕过本人回避。跨店调动、别店兼岗和临时支援发布两步规则时，第一步只核接收、第二步终审；同一合格人可依次办理，接收后 `current_step=2` 且不建执行，终审通过才创建唯一执行。旧接收版本重放返回冲突，接收和终审分别以 `RECEIVE`、`APPROVER` 留参与记录。
6. **结果展示**分开读取审批 `state`、受理号 `acceptNo`、执行 `execution` 及 `issue`。批准后未到生效日继续显示预约。执行受阻时先按原单核清身份、来源、名额和投递状态。服务资格恢复仍须获权预览，发起人重新绑定后不能接管旧指令。终止后按新修订办理。只有执行已生效并回查到对应关系才计为正式变动。

<a id="entry-draft"></a>

### 发起入职：登录名预查、选岗、草稿与修改安排

逐口请求和实测见[入职草稿、选岗与用工安排](PER-entry-contract.md#flow-9)。登记号由系统分配，发起前不必先备登记号：`drafts/issue` 省略 `registration` 时按企业、账套、经办和请求号分配十进制登记号。以下均为 POST，前缀 `/admin/v1/enterprise-personnel/`，编号和版本用十进制文本，日期按 YYYY-MM-DD，`amount` 为十进制文本。合成用例 `TestPERPage0002Login`、`Posts`、`Issue`、`DraftSave`、`DraftIssue`、`Arrange`、`Reconfirm`、`Proxy`。

| 顺序 | 前端动作 | 预期响应和下一步 |
| --- | --- | --- |
| 1 | 填登录名后调用 `drafts/login`，传 `store`、`login`，有本人已核登记号时再传 `registration` | `state` 为 NONE 可直接用；EXISTING、DISABLED 只在本店本人已核登记下区分；TAKEN 换登录名。无该门店办理权返回 403 `PER_FORBIDDEN`，每个服务实例每账号每分钟 30 次后 429 `PER_BUSY` |
| 2 | 调用 `drafts/posts`，传 `company`、`store`、`day`、`employment`、`page`、`pageSize` | 从 `items` 选岗，核对编制 `limit/used/held/free` 和 `canExempt`。唯一上级由 `supervisor` 带出，`chooseSupervisor` 为真时从 `candidates` 手选，工资组取 `groups`。无权字段省略，余额仅供参考，提交时重算 |
| 3 | 需要暂存时调用 `drafts/entry/create`，传 `requestId` 和 `content`，最少含 `terms.company`、`terms.store` | 返回 `caseId`、系统分配的 `registration`、`target` 和授权正文 `content`。保存不开户、不占编制、不登记在办 |
| 4 | 再次编辑调用 `drafts/entry/save`，传新 `requestId`、上次 `target` 和整份 `content`；回显调用 `drafts/entry/read`，只传 `target` | 版本推进，采用返回的新 `target`。旧版写入返回 409 `PER_CONFLICT`，按 `message` 和返回的最新正文重新核对；两个窗口持同一版保存只接受一次 |
| 5 | 发起时调用 `drafts/issue`，把 `target` 原样放入 `draft`，带原 `registration`、完整 `terms`、账号、`confirmed` 和新 `requestId` | 进入[发单](#entry-issue)流程，开户后状态 FILL。失败仍可修改原稿。待发起或已作废的登记号不能省略草稿定位另开一单 |
| 6 | 放弃草稿调用 `drafts/void`，在 `target` 中追加 `requestId` 和 `confirm=true` | 作废回执 `VOID`，不能再发单，已发起的只能取消。见[存量批次、草稿与回查](PER-entry-contract.md#ops-13) |
| 7 | 发起后需改安排时调用 `drafts/arrange`，传 `target`（原单、修订、版本、填写代）、完整 `terms` 和 `requestId` | 仅 FILL、VERIFY、RETURNED 可改，返回新 `target` 和 `stage`。待补交、在审或已批返回 409 `PER_CONFLICT`；跨公司返回 409 `PER_ENTRY_COMPANY_CHANGE`，须取消原单后按新公司重新发起 |
| 8 | 安排变动后由员工或代录人重新确认 | 员工可见内容有变时已提交的转 SUPPLEMENT：本人读 `my-entry/read`，按 `confirm.arrangement` 的十进制版本在 `my-entry/declare` 重新确认；代录由经办按 `checked.arrangement` 提交 `proxy/save` 重新签送，由本人再次确认。改日期只重核证件有效期 |

### 退回后改稿再送审

异动、离职退回或撤回后，取自动生成的新修订改稿，接口为 `drafts/revision/save`、`drafts/revision/void`，回执均为 `PersonnelApprovalReceipt`。合成用例 `TestPERPage0002DraftMove`、`DraftExit`、`DraftExitWithdraw`、`DraftDeleteMove`、`DraftDeleteExit`、`DraftWithdraw`。

1. 从[三类单据列表](#pages)或工作台取得原单的 `caseId`、`revisionId`、`revisionNo` 和当前修订回执的 `version`，四项均为十进制文本。
2. 改内容时调用 `drafts/revision/save`：传上述目标字段，并把一个完整建单请求放入 `move`、`assignment`、`assignmentEnd`、`relation` 或 `exit` 之一，内层带新 `requestId`，内层 `expectedVersion` 是工作版本。返回原单号、修订号、代次、新版本和 DRAFT。不能换工作、原门店或异动类型。
3. 送审仍走 `approvals/preview`、`approvals/change`，`action=SUBMIT`，使用新版本和新的提交请求号，从第一步开始。以前的审批意见和办理记录保留。
4. 丢弃未提交的稿调用 `drafts/revision/void`：只传目标字段、`requestId` 和 `confirm=true`，状态 VOID。已送审的返回 409 `PER_CONFLICT`。
5. 无权返回 403 `PER_FORBIDDEN`，不可见返回 404 `PER_NOT_FOUND`，版本过期、状态变化或同号异义返回 409 `PER_CONFLICT`，重新读取原单后再提交。

<a id="pages"></a>

### 单据列表、工作台与审批对照

合成用例 `TestPERPage0001Entry`、`Move`、`Exit`、`Desk`、`Handled`、`TestPERPage0003CompareReceive`、`ComparePart`、`ComparePair`、`CompareMaterial`、`CompareDate`。字段含义见[页面菜单、列表与审批对照](PER-entry-contract.md#pages)。

| 顺序 | 前端动作 | 预期响应和下一步 |
| --- | --- | --- |
| 1 | 登录后以唯一请求头 `X-Hcm-Personnel-Entry: 3` 请求 `GET /admin/v1/routes` | 按返回分组显示工作台三页、员工关系四页和资料权限，有在办或可查的入职单时追加“我的入职”，同时能办理组织变更的人追加“组织待办”。菜单不授予办理权，办理前仍以 `capabilities` 和各行 `actions` 为准 |
| 2 | 进入员工入职、员工异动、员工离职时分别调用 `entries/list`、`moves/list`、`exits/list`，传 `tab`、`page`、`pageSize` 及筛选 `keyword`、`from`、`to`、`companyKey`、`storeId`、`waiting`、`moveType` | `tab` 省略为全部，页签取 `counts` 的键。每行按 `tab`、`progress`、`waiting` 显示进度，按 `actions` 显示按钮。`total` 和 `counts` 为十进制文本，工号保留前导零，`from`、`to` 为含首尾的 YYYY-MM-DD |
| 3 | 翻页时原样回送首页的 `snapshot` | 收到 409 `PER_CONFLICT`“名单已更新，请回到第一页”时清空旧快照从第一页重查。待发起行用 `draftTarget` 进入[草稿](#entry-draft)，异动、离调用 `caseId`、`revisionId`、`revisionNo`、`version` 进入办理 |
| 4 | 工作台调用 `approvals/desk`，`tab` 取 pending、mine、handled 或 blocked，可按 `keyword`、`matter`、`storeId`、`from`、`to` 过滤 | 以 `caseId` 定位单据，按 `actions` 提供操作，提交时再次验权，受阻按 `blockedSince` 计算时长 |
| 5 | 打开待办时调用 `approvals/compare`，传 `caseId`、`revisionNo`、`expectedVersion` | 接收步骤只返回 `name`、`staffNo`、`date`、`position`；终审另返回 `comparison`，含前后安排 `before/after`、逐岗 `posts`、审批 `records`、离职 `handovers` 等。金额对照另走 `moves/pay`。提交仍走 `approvals/preview`、`approvals/change`，非当前待办人 403 `PER_FORBIDDEN`，版本失效 409 `PER_CONFLICT` 时刷新待办 |

员工详情从花名册右侧打开，用 `enterprise-personnel-daily/detail`；入职单详情员工用 `my-entry/read`，经办用 `enterprise-personnel-verify/read` 并指定 `purpose`。详情里的证件号码、银行卡号和工资默认遮住，完整内容分别用 `enterprise-personnel-daily/reveal` 和 `enterprise-personnel-verify/read` 的 `reveal` 取。返回字段见[读取扩展](PER-entry-contract.md#reads)。

### 已登记入职的预留与到岗

合成登记通过 `POST /admin/v1/enterprise-personnel/approvals/preview` 预览、`POST /admin/v1/enterprise-personnel/approvals/change` 确认。两者均使用 `PersonnelApprovalAction` 和 `PersonnelApprovalReceipt`。本节只记录在已登记原单上的实测行为。真实写入关闭。联调用合成照片、密钥和用途时钟。已发单后的本人填写使用真实分块和归单，待核验前的本人签署切步暂由夹具完成。核验、送审、逐件展示与批准沿用现有服务，不另开放开户或填写路由。

| 动作 | 实测结果和处理 |
| --- | --- |
| `SUBMIT` | 受控资料先核证件齐套、卡照仍可用及七项人工核实。缺一项、改期后有效期核验过版或卡照已撤用，预览返回 409。同修订两份预览并发确认，分别收到 HTTP 200 和 409。按原受理号回查，只有一份号额和一组按期预留的编制。免预占时仍查号额。 |
| `APPROVE` | 审批人只能看本版证件原件，下载后未登记展示时预览返回 400，审批人失去核看权限时返回 403。退回重送后须按新修订重新核看。 |
| `RETURN`、`WITHDRAW` | 退本次号额和预留，保留入职在办。改用回执的新修订、版本及代次重新预览。 |
| `DISPATCH` | 缺执行权时预览返回 403，已有执行权但尚未亲验时返回 409。批准后新增同名仍须核清。实际生效才登记正式工号并转实全部预留。相同请求重放不重复发号。回执 `execution=CHECKING` 表示已受理但没有办完，后端已记日志。到岗页点“查询结果”时，先按原请求号读 `arrival/detail`，仍是 `CHECKING` 再用回执里的 `executionVersion` 预览并提交一次 `CHECK`。没有生效的转受阻，已生效的补回执，不会再派发。没有收到回执时办理可能还在进行，只读结果。超过一分钟仍未明的，页面写明单据编号和下一步，并允许关窗。满一分钟后后台也会按同一条命令接着办，办不了的转受阻，规则见[到岗第 4 步](../../dataflow/modules/PER-db-and-flow.md#c-arrival)。这时再提交 `CHECK` 会返回 409，按原请求号重读就有结果 |

已登记入职送审、批准缺本企业原件密钥或用途判定时返回 HTTP 503（`PER_UNAVAILABLE`）。不生成新的待办、号额或预留。已核验的经办记录不能代替独立审批人的展示凭据。

### 各类异动

直接填写转正使用 `moves/create`，传 `kind=PROBATION`、`objectId`、`employmentNo`、`expectedVersion`、`effectiveOn`、`reason` 和 `requestId`。工作号和版本取自正式工作，原单只保存说明的密封引用。后续由原经办送审、独立人批准、到日有权人确认。未装配企业密封服务时拒绝受理。

按 PRD 4.8、6.7 和设计 15.6，职级变更和调动使用同一入口。新办拒绝 `targetKey`、`targetVersion`，旧批准来源保留给旧单回查。仅调整职级时传 `kind=GRADE` 和 `target.grade`。晋升同时换岗、调店或跨公司调入时传 `kind=TRANSFER` 和以下 `target` 字段。

| 经办选择 | 提交内容 |
| --- | --- |
| 公司与门店 | `company` 为接收公司，`objectId` 为接收门店目录对象。外层 `objectId` 仍为原店。公司内用 `transferType=INTERNAL`，跨公司用 `transferType=CROSS_COMPANY` |
| 部门与岗位 | `departmentId` 为部门编号字符串，`position` 为岗位稳定键。服务端核实生效日唯一有效的岗位及所属部门，额度和工作地由配置带出 |
| 用工与核算 | `relation` 为用工类型，`payGroup` 为目标工资组。同公司换岗保留原用工类型。发薪、经营、申报、法人、币种、日历和成本中心由核准责任资料提供 |
| 编制 | 必传布尔值 `occupy`。劳务免占时另传 `exemptReason`，与异动原因分开密封。不得传预占号、份额、免占原因引用、工号或审批人 |

未核实唯一原待遇返回 409。只有接收方缺算薪配置时可以暂存。送审前须补齐，返回提示写明联系系统配置人员准备并由另一人核对。换店先接收再批准，同店只批准一次。换公司另验两侧授权、资料版、锁期和当地到期日。两侧主核算账套不同返回 409。

独立调薪使用同一入口，传 `kind=PAY` 和十进制字符串 `amount`。原工资组、发薪方、单位和币种取自正式待遇和获批政策。前后对照走 `moves/pay`，仅原经办和当前有权的审批人传 `requestId`、`caseId` 查询，登记查看事件后返回 `before`、`after`、`payGroup`、`unit` 和 `currency`。普通回执不含金额。到期执行和恢复均重新核对原提交人与原批准来源，按有效日接续待遇和待遇轴，形成待接收交接。

已有正式待遇的换岗或调入由目标工资组查接收门店核准组合，可传 `payPolicyKey` 限定该组合。只换组时沿用原金额，单位或币种变化须在同单传 `amount`，并独立核实调薪经办和批准资格。金额对照另返回 `afterPayGroup`、`afterUnit`、`afterCurrency`，接收步骤没有金额查看权。调入后新的待遇轴和工资交接均指向接收雇佣。

| 业务 | 提交时特别核对 | 生效后回查 |
| --- | --- | --- |
| 转正、调级等 | 受控来源、`axis`、`effectiveOn` 及选中雇佣 | 仅目标雇佣变动，核准待遇和实际工资另行处理 |
| 调店与雇主变化 | 转出与接收双方资格、日期、名额和工资组。承接单店暂存时使用 `draftCaseId` | 比对 `transferFrom`、`transferTo`。同雇主调店旧段与新段连续。新店查看权独立申请 |
| 借调、支援、兼职 | 期间、父段、份额与对应凭据，不能填补缺失份额 | 同份额借调不重复累加。按日核实门店、工资组和 `ftePeriods` |
| 离职 | `lastDay`、在途变更及独立的结清和争议依据 | 看 `exitItems` 及交接编号，复聘沿用永久号、新建雇佣。月末补差待 B4 |
| 合并与拆分 | 原公司、历史期间与独立批准来源 | 依 `resolutionItems` 追踪变更前后引用，原单、账号、权限和历史事实分别核对 |

## 4. 导入、启用与存量批次

### 新员工按登记号导入

[正式请求和字段](PER-entry-contract.md#ops-12)的前缀为 `/admin/v1/enterprise-personnel-intake/`，五步均为 POST。使用 `TestPER0057FormalIntake`、`TestPER0059SameNameReorder` 和 `TestPER0059FormalIssue` 的合成流程。

1. `template` 申请已核准的模板。合成请求为 `{"objectId":"a","requestId":"hire-1","templateKey":"rule-ENTRY","count":2}`。使用返回工作簿的逐行登记号，保留原始文本。相同请求重送不能再分配一批登记号。
2. `begin` 传办理对象、独立上传请求号、模板、原文件字节数 `size`（字符串）和摘要 `digest`。`part` 沿用上传号，传 `objectId`、从 1 开始的整数 `ordinal`、摘要和 Base64 `content`。按原件和原块续传。
3. `preview` 按 `objectId`、上传 `requestId` 回查。逐行处理 `lines`。一组同名样本中，经办只核实第一人时，第一行为 `ELIGIBLE`，第二行为 `VERIFY`。仅把逐人核实为新人的本批登记号放进 `verifiedNewRegistrations`，不得填已有账号或重复号。改核实集合后重新预检。`issues` 逐项给出 `row`、`column`、`problem`、`fix`，与下载的问题清单同一位置。公司或门店与所选模板不一致时，分别指向第 4、5 列。登记号不能用于这份模板时指向第 1 列，号码不存在和属于别处的提示相同，也不回显填写的公司、门店和号码。同一行有几处不一致就分别列出。需要核实本人、登记号已经办理过、要按返聘办理时也指向第 1 列，只写该怎么办，不带出别人的单据或其他账套。
4. `confirm` 传同一核实集合、上传号及最后一次 `snapshot`。勾选时用 `keys` 传 `lines[].key`。合成用例先确认一组，再省略 `keys` 继续全批。重复确认回读原回执。完成发单后仍要本人填写、核验、审批和到岗。

### 启用与补缺

使用 `/admin/v1/enterprise-personnel-opening/` 下的三个 POST。合成用例 `TestPER0060ReturnGroup` 用模板 `rule-HISTORY`，在 `preview` 传 `objectId`、`templateKey`、`requestId`、`content`，在 `submit` 原样附上预检的 `snapshot`。`preview` 和 `submit` 带整份文件，上限与材料原件相同，都是 20 MiB。交给另一位有整组权限的核对人。用提交回执里的 `groupId` 和 `snapshot` 调 `review`，另传核对人的新请求号、`objectId` 和 `decision`。

`PASS` 用于核准。整组退回用 `RETURN`，必须填写 `returnReason`，例如“原号需重新核实”。漏填为 400，原提交人自行核对为 403。核对人提交成功回 `state=RETURNED`，同一请求重放回原结果，再尝试批准为 409。保留原组回执，退回后不要修改旧快照。

### 旧版 imports 路径对照

以下为旧批处理协议。新员工与启用名单按上方独立服务接入。已切换实例禁止从旧入口发起新业务，历史受理先按原号核清。

| 阶段 | 客户端保留的内容 | 决策 |
| --- | --- | --- |
| 取模板 | `objectId`、`tab`、`format` 和返回的 `version` | 保留原始编号文本。区分缺列、空白、真实零和显式清空。CSV 与工作簿使用同一业务规则 |
| 上传 | 原文件全部字节的 SHA-256、请求号、版本、办理模式、来源、期间和映射 | 文件上限 20 MiB，最多 10,000 行、100 列。按 Base64 编码前的原始字节数分块，每个非末块必须恰为 40 KiB（40,960 字节），末块须为 1 至 40,960 字节。各块分别编码为 Base64。按 `part` 从 1 到 `parts` 顺序传，不能把摘要改成某一块的摘要 |
| 回查 | 非末块核对 `RECEIVING` 和 `receivedPart`，末块保留批次号和 `RECEIVED` | 用原 `objectId` 和 `requestId` 查进度，`CHECKING` 时继续等待。`WAITING` 时核对批次、错误和分组。不凭单一状态判定已入职 |
| 纠错 | 领取报告需另验权限，解码 `content` 并校验 `digest` | 逐行提示原行号、列和问题。一个依赖组内任一行有错，整组不能采用。修正原文件后重新预检，不复用旧文件的请求号 |
| 分组与采用 | 以对象、原请求号、批次号和摘要查组。显式传 `keys` 选组，追加时带前一次选择引用 `previous` | 确认携带 `batch`、新动作的 `commandId` 和 `selection`。不传选择引用时要求全批合格。逐组回查 `state`、`caseId`、`revisionId`、`issue`。模板、核准依据或权限变化时先重验 |

隔离样本的 10,000 个合格组在预检后仍未新增正式人事事实。正式采用和历史记录发布分别受控。文件预检、报告下载、分组选择和确认各自可能被拒。

## 5. 分段预览与按月下载

1. 普通名册用当前列表的查询与快照。签发时 `kind=EXPORT`，只提供 `roster` 及获准的 `fields`。导出按原筛选范围取全部获权行。不要把当前页的行数当成文件总数。
2. 工资名册先传 `month`、`company`、`bookId` 和 `payGroup` 预览。页码从 1 开始，默认 20 行，最多 100 行。第二页起回传首页快照。按月界、雇佣、份额和业务依据拆片，保留工号前导零。区分 `rows`、`segments`、`payable`，同份额支援不能重复计薪。存在 `issues` 时逐条处理。
3. 检查 `eligible` 和签发资格。工资文件仅在当月资料完整、当前账套为主核算且另有签发资格时申请，传 `kind=PAYROLL`、带快照的 `payroll` 和新请求号。汇总查看不提供签发。每次切换月份均重新预览、授权和申请。工资名册只交接分段依据，正式算薪和锁薪留 B4。
4. `RECEIVED` 表示已受理，`PROCESSING` 时用创建时的请求号继续查进度。仅 `COMPLETED` 后使用原 `requestId`、`batchId`、`version` 和 `digest` 领取。对返回的 Base64 内容解码并核对文件 SHA-256 后再保存。检查实际工作簿的行数、编号、月界和主核算归属。
5. `FAILED` 时显示受控问题，`EXPIRED` 时重新预览。临时领取期限从受理时起算 24 小时，以返回的失效时刻为准。即使未到期，撤权、切账和绑定变化也会使旧入口不可用。不要在本地持久化可复用下载地址。

预检在服务端核对直接入职（`DIRECT`）、启用（`OPENING`）和异动（`MOVE`）依据。兼岗另核，支援与父段共用份额，免占须有相符的核准原因。客户端无需提交这些来源标识。核准依据缺失或不一致时应处理预检问题，不能按零份额签发。

## 6. 权限变化、差错和恢复

| 结果 | 前端处理 |
| --- | --- |
| 200 | 核对业务状态和当前授权。只有明确成功且返回空集合时展示零条。待核、预检、审批、受理和实际生效分开提示 |
| 400 / PER_INVALID | 校验字段、日期、更新掩码及当前操作。坏 JSON 可能先被传输层拒绝 |
| 401 / SESSION_INVALID | 仅对发起请求时的当前会话处理。失效会话重新登录并选账。丢弃来自旧会话的迟到响应，避免覆盖新会话 |
| 403 / PER_FORBIDDEN | 移除失权内容、入口、下载和相关缓存，提示重新核对权限。不显示旧姓名、计数或金额 |
| 404 / PER_NOT_FOUND | 当前范围无可访问记录，返回原列表重查，不推断隐藏对象是否存在 |
| 408 / REQUEST_TIMEOUT | 没有在时限内收完，没有办理。保留已选的照片，提示换个网络再试。时限见[后端部署配置](../../../src/backend/BASELINE.md#部署配置) |
| 409 / PER_CONFLICT | 已有人先办或版本已变，本次没有写入，原样重试不会成功。停止使用旧证明、快照或版本。重查原单和当前权限，核对差异后再预览。对未核清的写入不要换号重发 |
| 409 / PER_NUMBER_UNCHANGED | 换卡或改证件时，新号码和现在用的一样。保留已填内容，改了号码才能再提交 |
| 413 / PER_FILE_TOO_LARGE | 原件或在职名单超限时提示核对文件大小。其他入口沿用普通正文限制 |
| 429 / PER_BUSY | 有 `Retry-After` 时按秒等待。当前同一账号同一账套滚动一分钟允许 60 次工资预览和 10 个新导出批次。人员服务并发名额耗尽时也会立即拒绝 |
| 503 / PER_UNAVAILABLE 或网络中断 | 数据库繁忙、断线或依赖缺失，结果可能未知。保留可见故障提示，避免使用缓存代替实时判断。先查原请求、审批单或文件进度，核实后再重试 |

审批、改期、到岗等预览和查看也要排队等锁。等到时办理依据刚被别人改变，服务端整笔放弃，按最新状态从头再取，最多再取两次。仍不稳定才返回 409 `PER_CONFLICT`，不报 503。见 `TestPER0069PreviewRace`。

## 7. 原服务 40 个入口与增量服务对照

本节保留历史操作名，当前是否可用见[停用清单](PER-entry-contract.md#ops-14)。选账实例开启旧写停用后，有权者访问这 17 口统一处理 409 `PER_LEGACY_DISABLED`，保留原请求与受理号，转 `ReadLegacyReceipt` 或新流程。无权者不可由错误判断原单是否存在。

| 方法 | 路径 | RPC | 请求 | 返回 | 场景及核验重点 |
| --- | --- | --- | --- | --- | --- |
| GET | /admin/v1/enterprise-personnel/capabilities | PersonnelCapabilities | Empty | PersonnelCapabilitiesReply | P03 当前用户实际获准的操作及范围 |
| POST | /admin/v1/enterprise-personnel/match | MatchPersonnel | PersonnelMatchRequest | PersonnelMatchReply | P01 只按核准来源查重 |
| POST | /admin/v1/enterprise-personnel/pending | PendingPersonnel | PersonnelMatchRequest | PersonnelMatchReply | P01 原跟踪号回查，不展示隐藏对象 |
| POST | /admin/v1/enterprise-personnel/drafts/create | CreatePersonnelDraft | PersonnelDraftRequest | PersonnelDraftReply | P04 人工草稿、缺项及来源 |
| POST | /admin/v1/enterprise-personnel/drafts/read | ReadPersonnelDraft | PersonnelDraftRequest | PersonnelDraftReply | P04 回查当前修订 |
| POST | /admin/v1/enterprise-personnel/drafts/save | SavePersonnelDraft | PersonnelDraftRequest | PersonnelDraftReply | P04 按版本补件与字段变更 |
| POST | /admin/v1/enterprise-personnel/drafts/preview | PreviewPersonnelDraft | PersonnelDraftRequest | PersonnelDraftReply | P04 提交前检查草稿 |
| POST | /admin/v1/enterprise-personnel/drafts/upload | UploadPersonnelMaterial | PersonnelUploadRequest | PersonnelDraftReply | P04 材料原件与版本 |
| POST | /admin/v1/enterprise-personnel/drafts/download | DownloadPersonnelMaterial | PersonnelDownloadRequest | PersonnelMaterialBody | P04 原件领取和失权复验 |
| POST | /admin/v1/enterprise-personnel/drafts/void | VoidPersonnelDraft | PersonnelDraftRequest | PersonnelDraftReply | P04 作废前确认与旧版本拦截 |
| POST | /admin/v1/enterprise-personnel/approvals/desk | PersonnelApprovalDesk | DeskQuery | WorkDesk | P17 可见待办与无权的区别 |
| POST | /admin/v1/enterprise-personnel/approvals/rules | PersonnelRules | Empty | WorkRules | P17 规则查看权限 |
| POST | /admin/v1/enterprise-personnel/approvals/publish | PublishPersonnelRule | PersonnelRuleRequest | FixedRule | P04 发布入职规则 |
| POST | /admin/v1/enterprise-personnel/approvals/preview | PreviewPersonnelApproval | PersonnelApprovalAction | PersonnelApprovalReceipt | P17、P22 动作与独立审批人资格 |
| POST | /admin/v1/enterprise-personnel/approvals/change | ChangePersonnelApproval | PersonnelApprovalAction | PersonnelApprovalReceipt | P05、P18、P22 原号确认、恢复与重放 |
| POST | /admin/v1/enterprise-personnel/transfers/create | CreatePersonnelTransfer | PersonnelTransferRequest | PersonnelApprovalReceipt | P06、P12、P20 双侧核实与冲突 |
| POST | /admin/v1/enterprise-personnel/transfers/publish | PublishPersonnelTransferRule | PersonnelRuleRequest | FixedRule | P06 发布调动规则 |
| POST | /admin/v1/enterprise-personnel/terms/create | CreatePersonnelTerm | PersonnelTermRequest | PersonnelApprovalReceipt | P07、P25 转正和待遇依据 |
| POST | /admin/v1/enterprise-personnel/terms/publish | PublishPersonnelTermRule | PersonnelRuleRequest | FixedRule | P25 发布异动规则 |
| POST | /admin/v1/enterprise-personnel/secondments/create | CreatePersonnelSecondment | PersonnelTermRequest | PersonnelApprovalReceipt | P08、P21、P23 借调、兼职及期间份额 |
| POST | /admin/v1/enterprise-personnel/secondments/publish | PublishPersonnelSecondmentRule | PersonnelRuleRequest | FixedRule | P08 发布借调与兼职规则 |
| POST | /admin/v1/enterprise-personnel/resolutions/create | CreatePersonnelResolution | PersonnelTermRequest | PersonnelApprovalReceipt | P02 合并、拆分及身份更正 |
| POST | /admin/v1/enterprise-personnel/resolutions/publish | PublishPersonnelResolutionRule | PersonnelRuleRequest | FixedRule | P02 发布更正规则 |
| POST | /admin/v1/enterprise-personnel/exits/create | CreatePersonnelExit | PersonnelExitRequest | PersonnelApprovalReceipt | P12、P13、P14 最后工作日及交接 |
| POST | /admin/v1/enterprise-personnel/exits/publish | PublishPersonnelExitRule | PersonnelRuleRequest | FixedRule | P13 发布离职规则 |
| POST | /admin/v1/enterprise-personnel/roster/list | PersonnelRoster | PersonnelRosterQuery | PersonnelRosterReply | P06、P07、P11 粒度、范围及快照 |
| POST | /admin/v1/enterprise-personnel/roster/detail | PersonnelDetail | PersonnelRosterTarget | PersonnelRosterReply | P10、P11 行权限与同人关系 |
| POST | /admin/v1/enterprise-personnel/roster/note | SavePersonnelNote | PersonnelNoteRequest | PersonnelRosterItem | P10 掩码保护与版本推进 |
| POST | /admin/v1/enterprise-personnel/imports/template | PersonnelImportTemplate | PersonnelImportTemplateRequest | PersonnelImportFileReply | P15 获取模板与版本 |
| POST | /admin/v1/enterprise-personnel/imports/upload | UploadPersonnelImport | PersonnelImportPartRequest | PersonnelImportProgressReply | P15、P19 分块受理与原始摘要 |
| POST | /admin/v1/enterprise-personnel/imports/progress | PersonnelImportProgress | PersonnelImportQueryRequest | PersonnelImportProgressReply | P15、P18 重启后原号回查 |
| POST | /admin/v1/enterprise-personnel/imports/report | PersonnelImportReport | PersonnelImportQueryRequest | PersonnelImportFileReply | P15 错误报告与独立领取权限 |
| POST | /admin/v1/enterprise-personnel/imports/groups | PersonnelImportGroups | PersonnelImportBatchRequest | PersonnelImportGroupsReply | P16 组状态和原单 |
| POST | /admin/v1/enterprise-personnel/imports/select | PersonnelImportSelect | PersonnelImportSelectRequest | PersonnelImportSelectionReply | P16 显式选择独立合格组 |
| POST | /admin/v1/enterprise-personnel/imports/confirm | PersonnelImportConfirm | PersonnelImportConfirmRequest | PersonnelImportGroupsReply | P16、P24 逐组受理与去重 |
| POST | /admin/v1/enterprise-personnel/imports/history/publish | PublishPersonnelHistoryRule | PersonnelRuleRequest | FixedRule | P24 历史采用规则 |
| POST | /admin/v1/enterprise-personnel/payroll/preview | PersonnelPayrollPreview | PersonnelPayrollQuery | PersonnelPayrollReply | P09、P19、P21 月内切片及主核算资格 |
| POST | /admin/v1/enterprise-personnel/exports/create | CreatePersonnelExport | PersonnelExportRequest | PersonnelExportReply | P09 当前结果或正式分段名册 |
| POST | /admin/v1/enterprise-personnel/exports/progress | PersonnelExportProgress | PersonnelExportQuery | PersonnelExportReply | P18、P19 原请求号查签发结果 |
| POST | /admin/v1/enterprise-personnel/exports/download | DownloadPersonnelExport | PersonnelExportDownloadRequest | PersonnelImportFileReply | P09、P10、P19 版本、摘要与到期重验 |

### 异动与离职独立服务

以下七个 POST 入口与 EnterprisePersonnel 共用路径前缀，分别由四个服务注册。0066 按各自的服务描述符、HTTP 注册、OpenAPI 和客户端核对。

| 服务 | HTTP 路径 | RPC | 请求 | 回执 | 用途 |
| --- | --- | --- | --- | --- | --- |
| PersonnelMove | /admin/v1/enterprise-personnel/moves/create | CreatePersonnelMove | PersonnelMoveRequest | PersonnelApprovalReceipt | P12 填写异动原单 |
| PersonnelMove | /admin/v1/enterprise-personnel/moves/pay | ReadPersonnelMovePay | PersonnelMovePayQuery | PersonnelMovePayReply | P67 调薪前后对照 |
| PersonnelAssignment | /admin/v1/enterprise-personnel/assignments/create | CreatePersonnelAssignment | PersonnelAssignmentRequest | PersonnelApprovalReceipt | 兼岗或支援申请 |
| PersonnelAssignment | /admin/v1/enterprise-personnel/assignments/end/preview | PreviewPersonnelAssignmentEnd | PersonnelAssignmentEndRequest | PersonnelAssignmentEndPreview | P40、P114 提前结束预览原止日和退额 |
| PersonnelAssignment | /admin/v1/enterprise-personnel/assignments/end | CreatePersonnelAssignmentEnd | PersonnelAssignmentEndRequest | PersonnelApprovalReceipt | P40、P114 提前结束提交与审批 |
| PersonnelRelation | /admin/v1/enterprise-personnel/relations/create | CreatePersonnelRelation | PersonnelRelationRequest | PersonnelApprovalReceipt | 用工类型变更 |
| PersonnelExit | /admin/v1/enterprise-personnel/exits/issue | IssuePersonnelExit | PersonnelExitIssue | PersonnelApprovalReceipt | 正式离职建稿 |

用工类型变更沿用工作号、版本与生效日。relation 取 FULL_TIME、PART_TIME、INTERN、LABOR，occupy 必填。true 表示全部岗位占用，不传免占资料。只有 LABOR 可选 false，须提交 exemptReason（字段 9），多段时以 exemptSegments（字段 10）明确免占的原段号，其余段占用。单段可省略段号。只在生效时退原实占，重新核准劳务免占另存受控原因。

审批动作使用 PersonnelApprovalAction。姓名补件沿用字段 11、12，离职变更 exitChange 使用字段 13，JSON 名称不变。

### 提前结束兼岗和支援

- `assignments/end/preview` 与 `assignments/end` 复用 `PersonnelAssignment` 服务、原主职门店授权动作 `secondment`、统一企业锁、请求号、摘要与原单回读。请求传工作号、工作版本、目标段、含末日的最后一天和受控说明；客户端不传原止日，服务端只读回 `originalLast`。
- 最后一天不早于提交日且严格早于原自然止日；无原止日的兼岗可正常结束，退额只释放实际占用；免占兼岗不产生释放；支援提前结束不另占编制。结束兼岗前先核该段派出的支援是否已结束。
- 送审、审批、执行、取消、受阻和终止走现有 `approvals/preview|change` 与固定表单 `secondment`。越过原自然止日且尚未批准时按正式退回办理（同请求重放回读原结果）；已批准未生效的先转执行受阻（`PER_BASIS_INVALID`）再独立终止，不改原止日或占用。
- 动作目录需含 `secondment_approve`、`secondment_return`、`secondment_execute`、`secondment_cancel`、`secondment_cancel_confirm`、`secondment_terminate`；0066 统一登记清单见 `handoff-756044/0045-end-b07e.md`。真实写入总开关保持关闭。
- 发起、审批、执行均同时核原主职门店与接收门店权限；审批和执行重查当天主职、当天主账及所选末日的主账覆盖，变化后须重新核对提交。无权和不存在不暴露关系差异，按权限阶段统一返回相同 403 或 404；数据库及上下文系统错误原样传播，不伪装成业务冲突或无权。

### 资料权限服务

以下为 0013 按生成协议注册的独立 POST 方法。原有 EnterprisePersonnel 40 条契约和历史验收表保持原样。路径以 `/admin/v1/enterprise-personnel-fields/` 为前缀，均需当前选账会话，缺少库外密封器不能提交新版本。

- `stewards/read` 和 `stewards/set` 仅系统管理员办理，按 companyKey 读有效名单和版本。指定、取消均整组提交 memberIds、updateMask（memberIds）、reason 和 requestKey，已有任期须回传 expectedVersion。被动失权不足两人时 needsBackup 为真。
- `read` 接收公司编码 companyKey，单店或总部另传正数 orgId。`preview` 传 scope、公司版和店版、mode 及 updateMask，独立设置使用 INDEPENDENT 和 data,mode，并交五个职责列的全部单格。恢复用 INHERIT 和 mode，不传 data。版号均为十进制文本，尚无版本则省略。返回差异、受影响和未变化的组织、在办和受阻单数、合格人数及 proof。
- `save` 传原预览请求及 proof、reason、requestKey。提交前重新计算身份、版本、实际门店、在办步骤及资格。过期或受阻返回 409，重新读取、核对后另号提交。断开重试使用原号及相同内容，按当前权限回读。
- `history` 按 scope 查历史，可按时段、成员、职责、字段、原值、新值和原因筛选。`notices` 按当前公司和原绑定返回最近的提示时点，不含原因、个人资料或确认动作。两者只向有效负责人开放。

### 旧请求与受理回查

- 隔离实例已开启停用。切换由 b02 在旧写和后台租约冻结、未知结果核清、原件用途和授权映射就绪、新流程与回退演练通过之后统一决定。服务启动时只有服务端配置 `PLAT_PER_LEGACY_DISABLED=1` 才收口。所有实例同批切换，请求头、查询参数或客户端版本不能改变开关。已有新写后只隔离、对账和向前修复。
- 切换后，原建稿、保存、预览，五种来源式异动，七种规则发布，查重和待核共 17 个旧操作先核原授权。有权者收到 409 `PER_LEGACY_DISABLED`。原稿按当前授权读取或明确丢弃，旧模板只允许查询已确认原结果。旧批准按原冻结指令完成、查证或独立终止，审批中的旧单只允许正常撤回。新登记单据的池审批和接手继续按各自权限办理。
- `POST /admin/v1/enterprise-personnel-legacy/receipt` 的 `ReadLegacyReceipt` 接收 `PersonnelLegacyQuery`。operation 填生成的原方法短名，按原消息类型仅传 draft、term、transfer、exit、rule 之一，须含原 requestId 或 change.requestKey 和原请求内容。调动接手必须含原 draftCaseId。仅受理写操作有命令可查，查重、只读和预览没有写回执。
- 回查按当前会话、账套、原绑定、业务范围、规范摘要、原审计对象和实际结果复核。新旧异动命令域均可查。返回 `PersonnelLegacyReceipt` 的请求号、命令号、结果状态及对应原单或发布版号，不返回原文和文件。原号无受理返回 404，异义或结果证据不一致返回 409。长编号、修订和版本均用十进制文本，错误带稳定原因码和服务端跟踪号。

### 资料可见范围与审批步骤

| 场景 | 前端处理 | 已核对用例 |
| --- | --- | --- |
| 查询配置能力 | `GET /admin/v1/enterprise-personnel/capabilities` 分别列出可见门店的 `config_load` 和 `config_confirm`。有核对入口时，提交仍核对本版准备人和当前身份。撤去唯一相关授权后收到 403，重新读取能力。 | `TestPER0012ConfigCapabilities`、`TestPER0012ConfigProjection` |
| 本人及归并别名 | 只持 `handle` 或 `storeView` 时，本人不出现在列表和计数中。另获 `roster` 时，本人行、筛选和详情均只用该项授予的列。对本人或并入本人的旧档写备注返回 404，即使另有备注资格也一样。 | `TestPER0012SelfDuties`、`TestPER0012SelfRoster`、`TestPER0012Alias`、`TestPER0012RetainedSelf` |
| 同店与跨店 | 调动或兼岗只在跨店时先由接收店确认，跨店支援也要确认。同店换公司只办终审，仍核两家公司的权限、资料和锁期。同店同公司只核一侧。办理时使用修订冻结的步骤。 | `TestPER0015ActualSteps`、`TestPER0015OneRule`、`TestPER0015CompanyChange`、`TestPER0017PeriodSides` |
| 两步办理 | 每一步都按当前待办重新预览并提交 `APPROVE`。接收后状态仍为 `PENDING`，终审通过才为 `APPROVED` 并有执行。接收时只展示本次工号、生效日和目标岗位。等接收期间，经办人在工作台的 `mine` 里照常看到自己这张单的门店、内容、进度和等谁。接收失权重派后仍先接收。 | `TestPER0015CrossStore`、`TestPER0015ReceiverFields`、`TestPER0015ReassignReceive`、`TestPERPage0003DeskReceiveOwner` |
| 规则不合用 | 跨店单缺少接收步骤或新单仍用旧版 `review`，送审预览均返回 409 `PER_CONFLICT`。显示服务端的重新发布提示，不创建待办。已在途的旧复核按原步骤走完。 | `TestPER0015ReceiveRequired`、`TestPER0015LegacyReview` |

### 到岗与受阻处理

- 已批准入职的原经办离职或停用，允许合格查验人继续亲验和派发，无须先接手或重新审批。原经办也任查验人时仍要核查验资格。异动和离职沿用原提交资格检查。见 `TestPER0016DisabledArrival`、`TestPER0016LeftArrival`、`TestPER0016InspectorDisabled` 和 `TestPER0016TermDisabled`。
- 仍在职的原经办仅失去范围时，恢复原资格后再办。服务端查实原绑定已经终结，登记受阻后显示 `BLOCKED` 和 `PER_IDENTITY_LOST`，占用保留。独立处置人另行终止。原件版本变更或原因消失时，旧凭据返回 409，重新核对现况后按需登记。见 `TestPER0016ReboundTermination`、`TestPER0016ScopeTermination` 和 `TestPER0016BindingVersion`。
- 接手、登记受阻、取消或终止收到 403 时，检查当前办理资格。缺少说明密封服务时返回 503 `PER_UNAVAILABLE`，待服务恢复后重试。两者均无业务写入，真正无权才留一条不含说明及个人资料的 `WF_DENIED`。见 `TestPER0016VaultRequired`、`TestPER0017ReasonDependencyHTTP` 和 `TestPER0018MissingVault`。

### 报到、亲验与仅有消息

[到岗消息与绑定](../../../src/backend/api/protos/hcm/service/v1/personnel_arrival.proto) 与 [管理端绑定](../../../src/backend/api/protos/admin/service/v1/i_personnel_arrival.proto) 独立声明 PersonnelArrival。七条 POST 均只接受 JSON 正文；编号、版本、原消息号必须为规范十进制字符串，缺失或非规范写法返回 400。报到与消息的 `sourceRef` 只作“门店记录编号”文字说明（非空、无控制字符，最多 500 字），不解析为数字、不作证据或来源判重；各事实的 `proof_ref`/回读 `reference` 均由服务端按原单、门店、登记人、服务端时间与受理命令生成受控引用（`arr:...`）。说明文字另记在对应事实事件的 `storeRecord` 字段，不进入受控引用。

| 路径 | 用途 | 回执 |
| --- | --- | --- |
| `/admin/v1/enterprise-personnel-arrival/report` | 登记真实到店，`actualDay` 为当地业务日 | `arrivalId`、`edition`、`kind=REPORT`、`state=REPORTED`、`actualDay` |
| `/admin/v1/enterprise-personnel-arrival/inspect` | 记录本人与证件原件现场亲验；见到本人和原件且 `match=true` 记亲验；`personSeen`、`originalSeen` 任一为 false 或 `match=false` 均按对不上处理，须写明 `reason` 并登记 `MISMATCH` 异议（缺 `reason` 返回 400） | 对得上：`kind=INSPECT`、`state=INSPECTED`；对不上：`kind=MISMATCH`、`state=MISMATCH`、`result=MISMATCH` |
| `/admin/v1/enterprise-personnel-arrival/message` | 多条消息来源并存待核，不算实到 | `kind=MESSAGE`、`state=MESSAGE`、`reportedDay`；不生成实际到岗日、人员、雇佣、工号、号额或待办 |
| `/admin/v1/enterprise-personnel-arrival/objection` | 登记本人异议（`kind=OBJECTION`）或查验对不上（`kind=MISMATCH`），须写明 `reason`；单据仍待到岗并通知经办 | `kind=OBJECTION/MISMATCH`、`state=OBJECTION/MISMATCH`、`actualDay` 为空 |
| `/admin/v1/enterprise-personnel-arrival/verify` | 对原消息或原异议追加核实（`VERIFY`）或失效（`INVALID`）事实，不改原事实行 | `kind=VERIFY/INVALID`、`result`、`arrivalId` 为新增事实，原事实保留。核实属实仍挡未入职，属实异议仍挡确认到岗，独立终止须另核受阻、处置权和出勤交接 |
| `/admin/v1/enterprise-personnel-arrival/notices` | 按 `caseId` 查询当前经办绑定收到的到岗异议提示，非现经办或失权返回 403 | 仅 `caseId` 和最近 100 条提示的 `changedAt[]`，UTC 倒序，无说明原文 |
| `/admin/v1/enterprise-personnel-arrival/detail` | 回读本原单已登记事实及受阻锁定依据 | `version`（原单当前办理版本，每次写入前回读并传给 `expectedVersion`）、`state`（NONE/MESSAGE/REPORTED/INSPECTED）、`actualDay`、`checkState`、`facts[]`（含 `reportedDay`、`result`、`reason`、`actor`、`recordedAt`、`reference`）、`executionState`、`issue`、`lockBasis`（JSON 文本，见下方说明）、`blockDigest` |

- 五类事实共用一个原单和一个办理版本。`expectedVersion` 取当前办理稿版本；版本过期返回 409 `PER_CONFLICT`。写入口先按当前身份重验权限，再按当前身份和请求号查原受理；同一请求重放只回原回执，不检查已推进版本或关窗状态，只有新请求才检查单据是否仍开放。多条消息可并存，消息只记消息所指业务日和受控来源，不写实际到岗日。
- 核实/失效只在原消息或原异议所在当前修订上追加一行并指向原事实，原事实行不可修改；记录核实人或处置人、服务端时间、结果、依据摘要和按现有 `DECISION_REASON` 方式密封的说明原文。重复核实返回 409；亲验覆盖此前登记的消息和后来补报的同日消息，不再重复追加。亲验后新收到且所指日不同的消息，须先核实才能确认到岗或独立终止。
- 资料异议核实属实后，按第 14 条独立终止，再由本店有权限的 HR 调用 `POST /admin/v1/enterprise-personnel-reissue/reopen` 按原内容重新填写。有实到时按原报到日复核期间锁及当日出勤跟进，待核时返回 409。新单须重新核验和审批，原单保持已取消。
- 存在未核实消息时不能确认未入职，也不能独立终止；核实为失效后可按真实未到办理，核实为属实（或已有正式报到亲验）则按已到事实处理，不能按未到关闭。
- 查验对不上和本人异议使用独立 `MISMATCH`/`OBJECTION` 事实，不改写报到、亲验或计划，单据仍在 ARRIVAL；说明按 `DECISION_REASON` 密封保存，回读时仅在具备读取凭证的解封。通知按现有系统内提醒 `HcmEvent` 写法写入 `PER_ARRIVAL_NOTICE` 事件（按当前经办成员和绑定生成 `arrivalNotice:` 对象键，正文不携带原因和资料），不创建对外发送投递。未核清或已核清属实的异议阻断首次到岗确认；只有明确核实失效后才放行，且之后仍须满足原报到/亲验规则。
- 已有实到时不能再报第二条；亲验只能引用本修订已保存的实到，引用不存在或不属于本修订返回 409。
- 报到成功时，当天 `ATTENDANCE` 按日跟进与原事实在同一事务登记；跟进失败则实到、命令和跟进全部回滚，返回 503 `PER_UNAVAILABLE`，可用原请求号重试。
- 原单生效后到岗窗口关闭，迟到消息、追加核实与再次亲验返回 409，不增写报到事实或按日跟进。
- `lockBasis` 只给 `issue`、`state`、`from`、`until`、`companies`、`cancelled` 和 `locks[]`。`from` 是本次改写的首日，`until` 是首个不改写的日期，入职没有上界时不返回。`locks[]` 每项是 `business`、`from`、`until`，已按本次改写裁剪，止日不含当天，一直锁定的不返回 `until`。日期都是 `YYYY-MM-DD`。核准凭据、配置编号和摘要不返回。页面按每把锁写明是某天当天、从某天起，还是起止两天。
- 权限沿用配置的本店到岗资格和原单范围；待到岗的核实允许到岗办理人或当前经办 HR，受阻后允许当前核实经办或独立处置人回读本单报到、查验结论与锁定依据（`issue`、`lockBasis`、`blockDigest`）；普通到岗确认人仍按原到岗读取规则关闭。复核时核对 `codex/per-756044-b45` 的 0043 处置入口只有内部 `EntryStop` 读取、没有可直接复用的明细读接口，因此复用既有执行权限判定并新增到岗回读投影，未改表。未取得相应资格返回 403 `PER_FORBIDDEN`。`hcm_per_arrival_check` 的 `CONFIRMED` 仍只由正式 `DISPATCH` 写入，亲验入口不改写它。
- 见 `TestPER0042ArrivalEntries`、`TestPER0042ArrivalReplay`、`TestPER0042ArrivalReject`、`TestPER0042ArrivalRace`、`TestPER0042ArrivalClosedWindow`、`TestPER0042ArrivalMessageSources`、`TestPER0042ArrivalMessageBlocksClose`、`TestPER0042ArrivalReportInspectVerifiesMessage`、`TestPER0042ArrivalVerifyValidStillBlocksClose`、`TestPER0042ArrivalVerifyGuards`、`TestPER0042ArrivalInspectMismatch`、`TestPER0042ArrivalSelfObjection`、`TestPER0042ArrivalIssueGuards`、`TestPER0042ArrivalBlockedRead`、`TestPER0042ArrivalControlledSource`、`TestPER0042ArrivalReplayClosedWindow`、`TestPER0042ArrivalReplayRevalidatesIdentity`、`TestPER0042ApprovedVisit`、`TestPER0042Reinspect`、`TestPER0040ArrivalRollback` 和 `TestPER0043FormalEndAttendance`。

### 交接事项办理、更正与人工核对

[交接事项消息](../../../src/backend/api/protos/hcm/service/v1/personnel_followup.proto) 与 [管理端绑定](../../../src/backend/api/protos/admin/service/v1/i_personnel_followup.proto) 独立声明 PersonnelFollowup。七条 POST 均只接受 JSON 正文，`caseId`、`followupId`、`expectedEdition`、`expectedVersion` 等一律使用十进制字符串，缺失或非规范写法返回 400。

| 路径 | 用途 | 回执 |
| --- | --- | --- |
| `/admin/v1/enterprise-personnel-followup/detail` | 按职责列查看整单，或仅回读分给本人的事项和说明 | `items[]`（版本、期间、状态、责任人、受控依据、前件、投递状态）、`notes[]` |
| `/admin/v1/enterprise-personnel-followup/reassign` | 经办传 `caseId`、`followupId`、`expectedEdition`、`expectedVersion`、十进制字符串 `ownerMemberId`、`proofRef` 和 `requestId` 逐项改派 | 同一事项及新并发版本，详情显示新责任成员 |
| `/admin/v1/enterprise-personnel-followup/close` | 责任人办结本人无下游的人工事项 | `followupId`、`edition`、`version`、`status=CLOSED`、`proofRef` 等 |
| `/admin/v1/enterprise-personnel-followup/correct` | 对已完成事项追加下一版 | 新版本 `followupId`、`edition`、`status`、`priorId`、`correctionKey` |
| `/admin/v1/enterprise-personnel-followup/note` | 追加纯说明证据 | 原事项回执，版本和结论不变 |
| `/admin/v1/enterprise-personnel-followup/manual` | 已有尝试、无有效租约时转人工核对 | `deliveryId`、`state=MANUAL`、`version`、`attempt`、`action` |
| `/admin/v1/enterprise-personnel-followup/result` | 登记人工核对结果 | 本地 `state`（MANUAL 或 SUCCESS）、`action`、`deliveryId` |

- 查看复用既有 `handle`/`storeView`/`approvalView` 动作的 `handover` 读取，办理复用 `handle` 的 `handover` 写入；改派由有权经办指定另一名具备办理权且与指派人归并根不同的自然人。其他写入口同时匹配登记或最新改派的成员、绑定，并按归并根核对自然人。换绑后须另行改派，旧号与保留号双账号不得互相自行认领。页面版本不符返回 409 `PER_CONFLICT`，同请求号重放只回原回执，同更正凭据异内容被拒。
- 已完成事项不能改回：再次办结返回 409，只能追加更正，原行除 `superseded_at` 外保持只读。同日连续更正各自指向最新前件；并发提交同一前件只成一笔。追加说明不升版本、不生成投递。
- `manual` 对尚未领取发送代的投递返回 409 并保持待处理，已有发送代且无在途租约才允许转人工核对；`result` 对 `UNRESOLVED`/`NOT_RECEIVED` 只追加 `MANUAL_CHECK` 证据，对终态回执要求已有发送代和受控回执键引用，才按既有确认、交接和结清规则回写。真实 `ClaimDelivery`/`ApplyDeliveryReceipt` 仍只供后台任务使用，HTTP 入口不借用后台身份。
- 见 `TestPER0038FollowupEntries`、`TestPER0038FollowupRace`、`TestPER0039FollowupManual`、`TestPER0039FollowupManualResult`、`TestPER0043FollowupTerminateRace` 和 `TestPER0043FollowupReissueRace`。0038、0039 已隔离验收，0051 另验。
- 未验外部能力：无真实对方系统，未启用外发；`correctDay`/`reviewDay` 无生产调用，归薪酬模块（B4）后续重签入口，本轮不接来源。

<a id="pending-0072"></a>

### 未验外部能力与页面动作

| 范围 | 交付边界 |
| --- | --- |
| 外部投递及识别 | 未连接真实对方系统，未验证生产识别、实际发送或真实回执。人工核对登记只代表系统内记录。 |
| 薪酬与交接 | 未验已采用日更正重签、旧月件离职追加更正、真实月结与补差、外部招聘占用交割。见 [0072 遗留项](../../../plans/756044/tasks/0072-756044-task.md)。 |
| 页面 | 未运行浏览器或前端端到端用例。菜单按钮、接收步骤姓名、弹窗确认、返回原筛选、原件显示、文件保存、失权清缓存与 SSE 重连须另验。 |
| 运行环境 | 只核隔离选账实例。生产开关、外部网关、代理日志、部署和容量验收另列。独立进程逐口样本不覆盖每项成功写入、单项撤权、并发或超时。 |

### 本人入口

[本人查询绑定](../../../src/backend/api/protos/admin/service/v1/i_personnel_entry.proto)独立声明 PersonnelEntry。使用平台登录签发的访问令牌，专号不选账，在职账号保留原访问方式。两条 POST 均只接受 JSON 正文。服务端按当前企业、主成员、账号代次、本人绑定及单据归属重新过滤。

| 路径 | 请求示例 | 隔离库实测 |
| --- | --- | --- |
| `/admin/v1/enterprise-personnel-entry/list` | `{"page":1,"pageSize":20}` | 先过滤再分页，按本人入口编号升序，返回 `items` 和十进制字符串 `total`。页码从 1 开始，每页 1～100。多传 userId 或超限返回 400。 |
| `/admin/v1/enterprise-personnel-entry/status` | `{"caseId":"1"}` | 单号须为正十进制字符串。返回字段仅有 `caseId` 和 `accessState`，与列表单项相同。实测 WRITABLE 和 CANCELLED。换单无权与不存在统一 404，单号传数值返回 400。 |

缺登录令牌或绑定失效返回 401。专号调用普通人事能力入口返回 401。状态只说明本单的访问方式，不能据此推断审批结果、入职是否生效或恢复任职。0024 已隔离验收通过。[当面激活及本人填写](PER-entry-contract.md#flow-1)已用合成资料验证，不发送短信。

### 本人基本资料

[我的资料](../../../src/backend/api/protos/admin/service/v1/i_personnel_my_profile.proto)独立声明 PersonnelMyProfile，只有 `GET /admin/v1/hcm/my-profile` 一个只读入口。

1. 页面不传任何参数。带查询参数或正文返回 400，不能借此指定他人。
2. 服务端由访问令牌取得本人，再核对企业、主成员、账号代次和本人绑定。失效返回 401。
3. 专号没有在职工作时返回 403，已正式入职的可以读取。普通会话不检查账套。
4. 按绑定找到档案，已归并的取保留的一份。没有关联或关系核不清时返回 `linked=false`。
5. 读取当前在职的各份工作，逐项写出约定字段。未生效的调动和离职不出现。数据库出错返回 503，不当作没有关联。

没有账套可选、也没有待开账套的人，`GET /admin/v1/me` 的 `homePath` 为 `/app/my-profile`。账套被收回的人仍回到 `/app/books` 查看说明。菜单和业务权限不因此改变。

### 入职与调动共用的算薪责任资料

依据 PRD 4.8、6.7 和设计 Q3、15.6。系统配置人员通过现有政策命令准备 APPROVAL，另一人核对。DUTY 用 `duty-<责任资料编号>`，正文共用 `schemaVersion=1`、`subtype=DUTY`、`companyKey`、单账套 `bookScope`、单门店 `orgScope`、`zone`、`business=PER` 和 `basis`。另登记 `group`、`payor`、`currency`、`operator`、`legal`、`declarant`、`calendar`、`worksite`、`status`、`center` 和十进制字符串 `ratio`。现有任职原件使用单成本中心，比例须精确为 1。PAYROLL 的 `orgScope` 可以写明多家门店，发起入职和在职名单预检时，写到的每家门店都能选这个工资组。PAYROLL 的 `responsibilityVersion` 对应同公司、账套、门店和工资组下的 DUTY 修订号，发薪方、币种须一致。按生效业务日及半开期间核对，换版使用原业务键。资料不齐允许保留草稿，提交前由系统配置人员补齐并交另一人核对。HR 不填这些配置字段。

### 正式离职建稿

`POST /admin/v1/enterprise-personnel/exits/issue` 调用独立服务 `PersonnelExit.IssuePersonnelExit`。沿用选账会话、`exit` 办理权和人事写入保护。历史 `exits/create` 继续执行原停用约定，不能通过新入口传入核准来源。本入口 0050 分线联调通过，尚未切换。

| PersonnelExitIssue 字段 | 填写和复核 |
| --- | --- |
| `requestId`、`objectId` | 当前办理绑定的受理号和获权主店。重试用相同内容和原号，服务端按本次权限回读同一案件。 |
| `employmentNo`、`expectedVersion` | 实际工作号及十进制文本版本。员工、雇主和原主岗由服务端定位，同时核对受影响的兼岗和支援门店。 |
| `lastDay` | 账套当地最后工作日，格式为 YYYY-MM-DD。最后日仍在册，实际截止取次日零点。 |
| `reason`、`explanation` | 原因码依次为个人原因 PERSONAL、合同到期 CONTRACT_END、实习结束 INTERNSHIP_END、公司辞退 DISMISSAL、其他 OTHER。说明必填，和交接正文一起密封。 |
| `handovers` | 可选的人工事项清单，每项填写 title、owner（本企业有效负责人自然人键）、completed 和 note。系统七类核查另由服务端生成，缺结果时保留待核。 |

受理命令为 `PER_EXIT_ISSUE`。返回 `PersonnelApprovalReceipt`，按回执的原单号、修订号和版本走共同审批预览及确认。建稿与经办登记同事务，送审冻结依据，批准才登记截止与停权意图。有可追溯的成功回执后使用 `CONFIRM_EXIT`。不能通用派发。未知字段、伪造批准号、流程参与人或状态返回 400，未授权返回 403，版本、同号异义、锁期或在办冲突返回 409，密封设施不可用时停办。

在职名单采用的员工可以照常办异动和离职。名单原单的步骤一直停在核对，是否办完以核对结果为准。同一员工还有名单在等核对时，送审返回 409，提示里不说明有这份名单。见 `TestPER0052OpeningExit`、`TestPER0052OpeningPendingExit`。

最后一份工作截止后，本人旧登录再调用任何接口都返回 401，续期也返回 401。重新登录后只能办仍有效的本人入职单。逾期才批准的，批准当时生效。还有另一份在职工作的，登录不受影响。

### 配置命令（命令行入口，不新增 HTTP）

规则和算薪资料没有 HTTP 接口或页面，统一用服务端命令 `personnel-config` 办理；操作步骤、文件字段和业务口径见[规则和资料配置操作说明](PER-config-operations.md)。

- **入口**：`src/backend/app/admin/service/cmd/server` 的 `personnel-config` 子命令，只从 `PLAT_PER_CONFIG_FILE` 指向的私有文件读取业务内容，口令从标准输入管道读取，不接受命令行参数中的业务内容或口令。执行后立即退出，不监听端口。
- **动作与权限动作对应**：`submit` 使用 `per.config_load` 准备；`view` 使用 `per.config_load` 或 `per.config_confirm` 查看差异与逐步候选人数；`confirm`、`void`、`decline` 使用 `per.config_confirm` 独立核对、同日作废换版或拒绝待核；`check` 检查各公司备齐情况；`init-key` 初始化 `PLAT_PER_KEYS_FILE` 校验值；`catalog-check` 核对 `PLAT_SCOPE_CATALOG_FILE` 覆盖全部代码人事动作。身份、自然人回避、企业锁、请求号与摘要仍复用现有 `ConfigurePolicy`，不另建发布逻辑。
- **结果回读**：命令输出 JSON 回执；`view` 显示当前有效版、待核版、脱敏差异和审批规则按公司计算的逐步候选人数。核对前业务读取仍经既有 HTTP 规则与办理入口，未核对内容不可被业务读取。
- **旧入口**：旧的七个规则发布接口继续停用，保持 409 `PER_LEGACY_DISABLED`；目录与入口清单沿用 0066 的核对，不在仓库中另造第二份 HTTP 路由清单。新增的 CLI 入口、动作及 0066 待登记项见[配置命令交接](../../../plans/756044/tasks/0011-config-command-handoff.md)。
- **后续**：0066 在装配与动作核对中登记上述 CLI 入口和 `config_load`、`config_confirm` 权限动作；0063 可在授权工作台展示准备、核对和备齐结果；0070 联测真实登录、撤权、重放和作废后当日重来。

## 在职共用资料 · 手机号直接更正

以下入口独立绑定到 `PersonnelProfile`，仅在选账整合服务注册，目录与无选账整合模式为 404。请求仍须有效会话，真实业务写入总开关保持关闭。

| 方法 | 路径 | 请求要点 | 实测结果 |
| --- | --- | --- | --- |
| ReadProfileBasis | `POST /admin/v1/enterprise-personnel-profile/basis` | `personId` 为十进制字符串，`field` 为 `PHONE`、`NAME` 或 `ID` | 返回 `basis`，包含全部在职工作、现值版本和当前授权摘要；无完整授权或本人操作返回 403 |
| ChangeProfilePhone | `POST /admin/v1/enterprise-personnel-profile/phone` | `personId`、`requestId`、`basis`、`region`、`phone`、`reason` | 写原因直改，返回 `state=APPLIED`、`masked`、`profileId`、`edition`；不返回完整号码或原因，不创建审批修订 |
| ChangeProfileIdentity | `POST /admin/v1/enterprise-personnel-profile/identity` | `personId`、`requestId`、`basis`、`field`（`NAME`/`ID`）、`kind`、`value`、`reason`、[归单证明](PER-profile-material.md) `proofId` 和 `proofEdition`（兼容直传 `proof` 和 `extension`，两种方式互斥），证件另需 `expiry`（YYYY-MM-DD），过期须带 `expiryNote` | 只建立独立一步审批并返回 `state=PENDING` 及原单定位，不写现值；证明、原因分别密文保存，证件查重与过期复核通过后才可送审 |
| ReadProfileCurrent | `POST /admin/v1/enterprise-personnel-profile/current` | `personId` 为十进制字符串，`date` 为账套当地业务日 YYYY-MM-DD | 按业务日返回该人姓名、手机号、证件的现行版本、版号、来源和脱敏展示；同日多版取最新，工资卡不在此入口返回 |

`basis` 之后增加工作、原资料或授权变化时，旧提交返回 409。相同请求号和载荷回读同一回执；同键异义返回 409。新版 PHONE 与命令、变更、事件同事务提交，旧版关闭，每份真实在职工作取得新的用途。姓名和证件更正批准时重新核实原提交人/批准人各自完整授权、现行版本、全部在职用途、回避和证明引用；批准后自动采用并关闭原版与在办占用。证件更正采用新 VERIFIED 标记、旧标记指向同一核准修订并追加 NUMBER 更明细。

实测：`TestPER0026FormalPhone` 从空库正式入职得到同一员工的两份工作，验证无权 HR 403、旧 basis 409、两工作采用、回执幂等和异义 409；UTC、Asia/Shanghai 均通过。另见 `TestPER0026FormalPhoneRace`、`TestPER0026FormalIdentity`、`TestPER0026FormalIdentityGuards`、`TestPER0026FormalCurrent`。`TestPER0066Bindings`、`TestPER0066Modes` 核对路由、OpenAPI、生成客户端及三种装配模式。

## 在职共用资料 · 换工资卡

以下入口同样独立绑定到 `PersonnelProfile`，仅在选账整合服务注册，目录与无选账整合模式为 404。换卡不进审批，由另一位 HR 独立核对；确认前沿用原卡，退回不改原卡。已合并的档案在主档提交，核准后被并档案的旧卡同时停用，各公司名册一起换新。

| 方法 | 路径 | 请求要点 | 实测结果 |
| --- | --- | --- | --- |
| ReadCardBasis | `POST /admin/v1/enterprise-personnel-profile/card/basis` | `personId` | 返回当前整卡摘要、`basis`、照片版本和在办状态；无 `requestCard` 授权返回 403 |
| SubmitCard | `POST /admin/v1/enterprise-personnel-profile/card/submit` | `personId`、`requestId`、`basis`、`bank`、`number`、`holder`、`photoId`、`photoEdition`、`reason` | 持卡人须为本人、卡号保留前导零；只建立待核修订，回执 `state=PENDING`、`reviewId`、`generation`，不返回卡号或原因 |
| ListCardReviews | `POST /admin/v1/enterprise-personnel-profile/card/reviews` | `personId` | 只列当前登录人仍有开放来源的本代待核，含 `reviewId`、`generation`、`basis` |
| ReadCardPhoto | `POST /admin/v1/enterprise-personnel-profile/card/photo` | `personId`、`reviewId`、`generation` | 核对人按本代待核读取原照，返回 `content`（base64）、`viewKey`、`photoId`、`photoEdition` |
| DisplayCardPhoto | `POST /admin/v1/enterprise-personnel-profile/card/display` | `personId`、`reviewId`、`generation`、`viewKey` | 登记原照已展示 `state=VIEWED`，确认前必须有该回执 |
| ConfirmCard | `POST /admin/v1/enterprise-personnel-profile/card/confirm` | `personId`、`requestId`、`reviewId`、`generation`、`basis`、`recognition`、`explanation`、`otherOwner`、`ownerConfirmed` | 另一位 HR 看过原照且申请未变化时一次采用，返回 `state=APPLIED`、`profileId`、`edition`；换键冲突 409，提交人自核 403 |
| ReturnCard | `POST /admin/v1/enterprise-personnel-profile/card/return` | `personId`、`requestId`、`reviewId`、`generation`、`reason` | 只关闭本代待核与来源并释放排他，返回 `state=RETURNED`，原卡不变 |

原资料、原卡版本、提交人授权变化或核对人失权时，确认触发重核回收：内容变化整单失效，单纯核对人失权关闭旧来源并升代挂起，均不写现值。实测 `TestPER0027FormalCardConfirm`、`TestPER0027CardReassess`、`TestPER0027CardConfirmRace` 在 UTC、Asia/Shanghai 通过，concurrent `-race` 通过；0066 路由登记清单见 `plans/756044/tasks/0027-b04k-handoff.md`。

### 代录与核验入口

| 路径 | 已实测行为 | 验收用例 |
| --- | --- | --- |
| `POST /admin/v1/enterprise-personnel-verify/proxy/switch` | 待填写或待补交切换本人/代录；代录必填 NO_COMPUTER、NO_LOGIN 或带说明的 OTHER。代录人、时间和原因由锁内命令与密封服务生成。 | `TestPER0036ProxyHTTP`（UTC、Asia/Shanghai） |
| `POST /admin/v1/enterprise-personnel-verify/proxy/save` | 按精确掩码保存；同请求同内容只办一次，同键异义返回 409。照片回执使用 `资产号:版本`，双证件件以逗号分隔。异议更正说明使用 `correctionReason` 密封。 | `TestPER0036ProxyHTTP`、`TestPER0036ProxyAssetRef` |
| `POST /admin/v1/enterprise-personnel-verify/read` | 传 `caseId` 默认只看状态。指定 `purpose` 时重新核本次身份和当前原单。VERIFY 为经办核验，PROXY 为代录重认，WITNESS 为到岗当面核对，APPROVAL 为独立审批任务。 | `TestPER0036TaskOriginals`、`TestPER0036VerifyReadRights`、`TestPER0036ProxySharedRenew`、`TestPER0036ProxyWitnessHTTP` |
| `POST /admin/v1/enterprise-personnel-verify/material/view`、`material/shown`、`original/view`、`original/shown` | 核验、当面核对走 material，审批走 original。单件用 `caseId`、`assetId`、`edition` 查看，实际展示后另传本次 `readKey` 回执。 | `TestPER0036TaskOriginals` |

[逐项核验和异议处理](PER-entry-contract.md#flow-5)沿用本次查阅与展示凭据。登记表和其他材料由有完整授权的经办核看，审批人仅见核验结果。换件后先前的展示凭据失效。

仅 `purpose=VERIFY` 且核验人获准查看原件和对应项时，`items[].recognitionHint` 提供当代比对提示。未识别为 `MANUAL`，一致或未过期为 `MATCH`。不一致 `DIFFERENCE`、看不清 `BLURRED`、卡上无姓名 `UNNAMED`、已过期 `EXPIRED` 的待核项优先展示，核实后通过须填说明。该提示不含机器原文，不替代人工结论。本人声明保留未改项，换件、换人或改值后重判。见 `TestPER0036VerifyWorkerHTTP` 和 `TestPER0036ReadingNameHTTP`。

`originals` 只含本步有权打开的各件定位、类别和同类序号，不能作展示凭据。核验及当面核对按权限返回 `values` 和原异议项 `disputed`，代录另回需核实的只读项版本 `checked`。审批只列当前开放任务的证件，代录时提示原因类别和确认状态，不回卡照、卡号或填写值。查阅留证不写正文。真实写入开关保持关闭。

<a id="entry-issue"></a>

### 首次入职发单接口

- `POST /admin/v1/enterprise-personnel/drafts/issue`：`PersonnelIssue.IssuePersonnelEntry`。仅在选账模式注册，目录模式和无选账整合模式不注册；不属于免登录接口。调用方须持有当前选账会话。
- 请求 `PersonnelIssueRequest`：可带待发起草稿回读的 `target` 作为 `draft`（`sourceKey`、`sourceVersion`、`objectId`、`revisionId`、`revisionNo`、`expectedVersion`，不可夹带保存字段）；或直接发起（省略 `draft`，`registration` 可选，缺省由系统按企业、账套、经办和请求号分配十进制登记号，已有登记号照常核验。使用 `login`、`name`、`mode`、`proxyKind`、`proxyDetail`、`terms`、`requestId`、`confirmed`）。`terms` 含 `company`、`store`、`position`、`start`、`employment`、`probationEnd`、`noProbation`、`supervisor`、`seat`、`exemptReason`、`payGroup`、`amount`。本人填写 `mode=SELF` 不得带代录原因；`mode=PROXY` 必须带合法 `proxyKind`（`NO_COMPUTER`、`NO_LOGIN`、`OTHER`，`OTHER` 必须带 1～500 字说明）。
- 应答 `PersonnelIssueReply`：`caseId`、`revisionId`、`docketId`、`state`（首次为 `FILL`）、`registration`、`login`；编号均为十进制字符串。同一 `requestId` 重放只回读原命令，不产生第二个账号、原单或办理稿。
- 校验与失败：未确认、请求号含空白或超过 128 字符、模式未知、登记号或公司不匹配、上级无效、无权账号等 400/403/409 拒绝且整笔回滚；登录名重复返回 409 `PER_LOGIN_CONFLICT`；开户失败不改变待发起稿。响应不返回密码，账号为待激活且凭据未验证。真实业务写入总开关保持关闭。
- 同一主体在同一公司已有在办入职单时，另一份登记发单返回 409 `PER_CONFLICT`。仅同账套、同店、同一当前经办和绑定能收到原单号。范围外只提示“请联系有权限的 HR 办理”。第二次发单整笔回滚，原受理号重放仍回读原结果。见 `TestPER0033DuplicateIssueHTTP`。
- 该员工还在待核对的在职名单里时，发单同样返回 409 `PER_CONFLICT`。名单由同账套、同店、同一当前经办和绑定送交的，提示“该员工在你送交的在职名单里，还在等另一位 HR 核对。核对有结果后再发起入职。”，不给单号。其他情况仍只提示“请联系有权限的 HR 办理”，不说明有这份名单。见 `TestPER0060OpeningBeforeIssue`。
- 已核登记绑定：请求的 `login`、`name` 必须与登记的规范正文摘要（`directory.NewEntryRegistrationDigests`）一致，不一致返回 409 `PER_CONFLICT` 且整笔回滚；合并旧档按已核准企业归并链归到 `ACTIVE` 保留人并复用唯一有效绑定账号，断链、停用、缺失绑定或不唯一均返回 409，不能改为新开账号；直接发起无外部来源时使用 `manual:<digest>` 受控标记而非空来源字符串。
- 锁内重算与重放：正式入口不在锁外提交计划，计划、账号归属、登录名和锁键在命令事务内重算，锁集合变化经 `ErrWorkSetChanged` 回滚重试；同一原单仅有一份当前办理稿（`ux_per_docket_case`），重放按原单回读当前办理稿而不依赖旧修订号。
- 对应测试：`TestPER0023FormalIssue`、`TestPER0023DirectTakenLogin`、`TestPER0023OpeningFailure`、`TestPER0034FormalIssue`、`TestPER0034WrongSupervisor`、`TestPER0034ExemptLabor`、`TestPER0034IssueGuard`、`TestPER0034IssueLockedPlan`、`TestPER0034IssueDigestBinding`、`TestPER0034ManualSourceMarker`、`TestPER0034MergedIssueOwner`、`TestPER0034ProxyNormal`，及 `TestPER0037FormalCycle`/`FormalTeam`/`FormalTypes`/`FormalShared`、`TestPER0036FormalProxy`、`TestPER0043*`、`TestPER0029Formal*` 等正式链路。

### 入职专号归属核实

`POST /admin/v1/enterprise-personnel/drafts/ownership`（HandleEntryOwnership）。沿用选账登录和人员安全日志，仅记录固定方法名。所有写入均传 `caseId`、`revisionId`、办理稿 `version`、`previous`（上一办理回执，首次为字符串 0）、唯一 `requestId` 和 `action`。除用户号为 uint32 外，编号和版本使用十进制字符串。

- `PAUSE` 由本单当前经办且仍有门店入职权的 HR 或有用户管理写权者提交 `reason`（非空、无控制符、至多 500 字）。返回 `PAUSED` 和 `receipt`。仅停本单独用且无在职工作的专号，立即禁登、升代并撤未用激活票。原单与绑定留待核实。
- 登录失效返回 401，参数不合法 400，无权 403，重复提交、办理版本变化或归属冲突 409。不得重放上一次写入。
- `READ` 仅发送 action 和 caseId。回执提供当前 revisionId、version、receipt 和 message。可独立核实的用户管理员还可查看在办专号、结论与密封依据，查阅另记日志。
- `CHECK` 由有用户管理写权且已绑定的 A 提交 reason 作为核对依据。确定结论需明确传 documentChecked、historyChecked、ownershipChecked 均为 true。归属不清或并非同一人时传 conclusion 为 UNRESOLVED，保持暂停，补证后再核。确认未误开传 RESTORE，进入 CHECKED。
- `REVIEW` 由另一位同权管理人 B 提交与上一步相同的确定结论并分别确认上述三项，不传 reason。按自然人回避本人和历任经办，复验 A 的绑定、代次和权限。无合格第二人继续暂停。RESTORED 只恢复原入职用途，已激活者重新登录，未激活者必须另领新票。无关字段与零值按协议省略。
- `TRANSFER` 用于确认误开。A 和 B 分别在 CHECK 与 REVIEW 中传相同的 originalUserId 及三项核实标志。B 通过 READ 核对 suspendedUserId、originalUserId 及 reason。原账号由服务端检查唯一有效绑定、主成员、代次和档案归属。复核通过原子关闭专号入口和临时绑定，原登记、在办单及已填资料交回原账号。返回 TRANSFERRED 后用原账号重新登录“我的入职”。每次写入都要使用最新回执，核对后人员、账号或单据有变须重新核对。

### 缺档返聘核实原工号

员工入职 → 发起入职 → 核实原工号。选账模式下使用 `PersonnelIssue` 服务，以下六个请求均为 POST，路径前缀为 `/admin/v1/enterprise-personnel/old-staff/`。编号、版本、字节总数和总行数按十进制字符串传递。只使用合成数据，真实写入关闭。

| 路径末段 | 请求 | 成功结果 |
| --- | --- | --- |
| `prepare` | `OldStaffPreparation`。提交直接发单的完整 `issue`、原公司 `company`、原门店 `store`、原姓名 `formerName`、文本原号 `number`、任职 `from` 和 `until`、本人核实说明 `note`、独立 `requestId`、证明的 `extension`、`size`、SHA-256 小写十六进制 `digest`。退补带上次 `previousId` | 独立核对案的 `revisionId`、`version`、`state=DRAFT`。原登记尚未发单 |
| `upload` | `OldStaffUpload`。本版 `revisionId`、`expectedVersion`。依次提交 `phase=BEGIN`、`PART`、`ATTACH`。只有 PART 传从 1 开始的 `ordinal`、原始块摘要 `partDigest` 与 Base64 `content`。非末块 40 KiB | 单份证明按现有 PROOF 材料规则验真和密封。归单返回新版本及 `PENDING` |
| `tasks` | `OldStaffQuery`。传 `page`、`pageSize`，从第 1 页起，每页 1 至 100 行。可按 `name` 查当前或原姓名。经办查自己的进度、退补设 `mine=true` | 授权后计数的 `items`、`total`。默认只列当前可核对的待办，含姓名、原公司门店、经历和原号 |
| `view` | `OldStaffView`。提交待办的 `revisionId`、`expectedVersion` | 本版证明 `content`、`extension`、核实说明 `note` 和 `readKey` |
| `shown` | 完整展示证明后按同一修订、版本回传 `readKey` | 登记该人本次展示凭据 |
| `decide` | `OldStaffDecision`。同版提交独立 `requestId`。核准用 `decision=CONFIRM`、`readKey` 并逐项确认 `person`、`company`、`history`、`number`。查不清用 `decision=RETURN`，不传回执及确认项 | `PASS` 返回认领凭据 `proof`，仅关联历史原号。`RETURNED` 由原经办从 prepare 补证，旧版和旧回执失效 |

- 原公司须与本次入职公司一致，门店可不同。原号保留前零。日期用 YYYY-MM-DD，`until` 是离职后首个失效日，不能晚于本次入职日或当前账套业务日。已核来源的同公司同号记录仅用来检查冲突，缺记录仍可依上传证明核对。
- 发起人须有本次入职 `entry` 权限。另一位 HR 须有 `verify` 及原件核看资格。两人均须能查看原任职，按自然人回避经办和员工本人。工作台 `approvals/desk` 的 `pending` 页签返回“核实原工号”，动作 `OLD_STAFF`，`resultRef` 为核对修订号。核对通过后用原 `issue` 请求调用 `drafts/issue`，后续本人填写、送审、审批及报到仍走既有流程。普通发单不能传工号。
- 输入或四项核实缺失返回 400。无会话返回 401。自核、失权或原店不可见返回 403。待核先发单、重复提交、依据或登记变化、未核看、原号异主返回 409。按响应提示刷新、重新核实或退补，不能另发新号。
