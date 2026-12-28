# 员工与任职接口及办理时序

这是后端协议及调用说明。页面交付边界见 [移交清单](../../../HANDOFF-02.md)。协议和消息以 [管理端绑定](../../../src/backend/api/protos/admin/service/v1/i_enterprise_personnel.proto)、[人员消息](../../../src/backend/api/protos/hcm/service/v1/personnel.proto) 和 [OpenAPI](../../../src/backend/api/openapi/openapi.yaml) 为准。

入口协商涉及两个 GET 请求，路径分别为 `/admin/v1/routes` 和 `/admin/v1/enterprise-personnel/capabilities`。新版服务仅在无查询参数且收到唯一的 `X-Hcm-Personnel-Entry: 1` 声明时识别该版本。权限、选账和有效期仍由服务端独立校验。联调前先阅读移交清单中的前端缺口。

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

### 名册备注的字段掩码与回执

**756044 第 0062 卡待联调更新。** 旧入口 `SavePersonnelNote` 与工作备注共用正文筛查。备注内部可保留换行、回车和制表符。其他控制字符、星号、可识别的手机号、证卡号码和工资金额按无效输入拒绝。筛查号码时忽略常见连字符、空格及换行。正常交接日期、项目符号、只提及证件名称、普通报销及每月交接次数可保存。筛查不保证识别故意拆写的内容，仍禁止在备注里存放受限资料。

新详情投影对命中筛查的旧备注仅标示“暂不可显示”，不返回正文或上一版，其他已获权字段照常可读。重复版本及无效日期仍按冲突处理。该状态的外部消息字段待接口接入后核实。

调用 `POST /admin/v1/enterprise-personnel/roster/note` 时，字段掩码 `updateMask` 只填 `note`。下面的合成示例把版本 `"1"` 的备注改为“交接确认”。实际请求要把 `<day>`、`<snapshot>` 和 `<key>` 换成同一次获权查询的业务日、快照和行键，使用该行当前版本，并为这次修改生成独立的 `<requestId>`。

<!-- PER-NOTE-REQUEST -->
```json
{
  "expectedVersion": "1",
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
  "version": "2"
}
```

## 3. 查重、草稿和独立审批

离职关联操作复用 `PreviewPersonnelApproval` 和 `ChangePersonnelApproval`。在原离职上携带当前修订、审批版本、代次和执行版本，获得预览签名后凭同一内容送审，再由独立审批人对新单使用 `APPROVE`。原因只填普通说明，受理时密封。核准并生效前原安排不变。相同请求号不得更换日期或撤销标记。

- `VERIFY_EXIT_REPLACEMENT` 要求独立的 `verify_exit_replacement` 授权，命令域为 `PER_VERIFY_EXIT_REPLACEMENT`。独立办理人核实当前提交人永久失权、仍须办理且无未知结果和其他在办。核实证据绑定原修订、执行版本和截止代次，任一变化须重核。
- `EXIT_REPLACE` 要求独立的 `exit_replace` 及离职办理授权，命令域为 `PER_EXIT_REPLACE`。由未参与核实的另一位 HR 在原单上预览，签名绑定核实证据。两个动作均不带 `reason` 或 `exitChange`。服务器按同一员工、内容和现行截止另单送审，退回或撤回保留原安排，终审通过才封存原执行并切换提交人。
- `RESCHEDULE_EXIT` 要求独立的 `reschedule_exit` 授权，命令域为 `PER_RESCHEDULE_EXIT`。在 `exitChange.lastDay` 填新的当地最后工作日，格式为 YYYY-MM-DD，不能同时撤销。
- `CANCEL_EXIT` 要求独立的 `cancel_exit` 授权，命令域为 `PER_CANCEL_EXIT`。禁止传入 `exitChange`，包括空对象。生效后旧截止意图失效，已撤销的授权不会自动恢复。
- `RECHECK_EXIT` 由关联改动单的当前经办在审批前补核，命令域为 `PER_RECHECK_EXIT`。带关联单版本、修订和代次，不带执行版本、原因或日期。原办理动作授权和受影响范围须仍完整。核查日、现卡或在职范围变化时暂停同意，仍可退回或撤回。补记后必须重新预览批准，补核不改申请内容。
- `CONFIRM_EXIT` 要求独立的 `confirm_exit` 授权，命令域为 `PER_CONFIRM_EXIT`。在实际截止和收权后凭原单版本预览、确认，不带 `reason` 或 `exitChange`。回执按有效安排显示末日及每项交接，结果不明保留原号回查。
- `RESTORE_EXIT` 在已确认的离职上凭 `restore_exit` 授权提交，命令域为 `PER_RESTORE_EXIT`。仅允许填更晚的 `exitChange.lastDay` 或单独设 `exitChange.revoke` 为真，必须一步独立审批，批准人另验 `restore_exit_approve`。延至今天及以后还需双方对应的离职办理和批准权。更正生效后，历史延后不再发起确认，未来安排则使用新受理号、修订和执行版本继续办理。

1. **来源引用**由 `objectId`、`sourceKey` 和 `sourceVersion` 组成。查重首次不传 `traceId`。按结果分别处理未命中、唯一、候选、冲突和待核。待核只保留跟踪号，用原来源和 `traceId` 回查。不得从隐藏结果推断人数。只有可见候选才显示脱敏姓名、号码和依据。
2. **同名核对**由受控来源独立核准。不能在客户端勾选“异人”绕过查重。同名且同工号时，按企业、原公司和观察日回查。已归并、多候选、强标识冲突或旧核准失效时，保持阻断并交核准人员处理。
3. **人工草稿**以 `origin=MANUAL` 创建。保留 `caseId`、`revisionId`、`revisionNo`、`version`、`segmentNo`。按 `missing` 提示缺项。保存时带 `expectedVersion`，用英文逗号分隔的 `updateMask` 列明 `data` 中本次确实修改的字段。草稿段号用于关联材料，不计正式在职。
4. **原件**用 `target`、`fileName` 和 Base64 的 `content` 上传。仅精确材料上传入口放宽普通 64 KiB 请求体限制，解码后原件上限 20 MiB。下载要提交原目标、文件 ID、版本、摘要和扩展名组成的材料引用。只保存受控字节及文件类型，不拼接服务器路径。
5. **送审、批准和执行**沿用原单 `caseId`、`revisionNo` 与当前 `expectedVersion`，有待办代次时带 `generation`，执行动作另带 `executionVersion`。先用 `action` 预览，确认仍是原操作后追加该次 `proof` 和请求号再提交。经办人送审、独立审批人批准和执行投递均分别预览。禁止转交旧证明或用换号、代理绕过本人回避。跨店调动、别店兼岗和临时支援发布两步规则时，第一步只核接收、第二步终审；同一合格人可依次办理，接收后 `current_step=2` 且不建执行，终审通过才创建唯一执行。旧接收版本重放返回冲突，接收和终审分别以 `RECEIVE`、`APPROVER` 留参与记录。
6. **结果展示**分开读取审批 `state`、受理号 `acceptNo`、执行 `execution` 及 `issue`。批准后未到生效日继续显示预约。执行受阻时先按原单核清身份、来源、名额和投递状态。服务资格恢复仍须获权预览，发起人重新绑定后不能接管旧指令。终止后按新修订办理。只有执行已生效并回查到对应关系才计为正式变动。

### 已登记入职的预留与到岗（756044 第 5 批定向联调）

合成登记通过 `POST /admin/v1/enterprise-personnel/approvals/preview` 预览、`POST /admin/v1/enterprise-personnel/approvals/change` 确认。两者均使用 `PersonnelApprovalAction` 和 `PersonnelApprovalReceipt`。本节只记录在已登记原单上的实测行为。真实写入关闭。联调用合成照片、密钥和用途时钟。已发单后的本人填写使用真实分块和归单，待核验前的本人签署切步暂由夹具完成。核验、送审、逐件展示与批准沿用现有服务，不另开放开户或填写路由。

| 动作 | 实测结果和处理 |
| --- | --- |
| `SUBMIT` | 受控资料先核证件齐套、卡照仍可用及七项人工核实。缺一项、改期后有效期核验过版或卡照已撤用，预览返回 409。同修订两份预览并发确认，分别收到 HTTP 200 和 409。按原受理号回查，只有一份号额和一组按期预留的编制。免预占时仍查号额。 |
| `APPROVE` | 审批人只能看本版证件原件，下载后未登记展示时预览返回 400，审批人失去核看权限时返回 403。退回重送后须按新修订重新核看。 |
| `RETURN`、`WITHDRAW` | 退本次号额和预留，保留入职在办。改用回执的新修订、版本及代次重新预览。 |
| `DISPATCH` | 缺执行权时预览返回 403，已有执行权但尚未亲验时返回 409。批准后新增同名仍须核清。实际生效才登记正式工号并转实全部预留。相同请求重放不重复发号。 |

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

## 4. 分块导入与组确认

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

## 6. 权限变化、差错和恢复

| 结果 | 前端处理 |
| --- | --- |
| 200 | 核对业务状态和当前授权。只有明确成功且返回空集合时展示零条。待核、预检、审批、受理和实际生效分开提示 |
| 400 / PER_INVALID | 校验字段、日期、更新掩码及当前操作。坏 JSON 可能先被传输层拒绝 |
| 401 / SESSION_INVALID | 仅对发起请求时的当前会话处理。失效会话重新登录并选账。丢弃来自旧会话的迟到响应，避免覆盖新会话 |
| 403 / PER_FORBIDDEN | 移除失权内容、入口、下载和相关缓存，提示重新核对权限。不显示旧姓名、计数或金额 |
| 404 / PER_NOT_FOUND | 当前范围无可访问记录，返回原列表重查，不推断隐藏对象是否存在 |
| 409 / PER_CONFLICT | 停止使用旧证明、快照或版本。重查原单和当前权限，核对差异后再预览。对未核清的写入不要换号重发 |
| 413 / PER_FILE_TOO_LARGE | 原件超限时提示核对文件大小。其他入口沿用普通正文限制 |
| 429 / PER_BUSY | 有 `Retry-After` 时按秒等待。当前同一账号同一账套滚动一分钟允许 60 次工资预览和 10 个新导出批次。人员服务并发名额耗尽时也会立即拒绝 |
| 503 / PER_UNAVAILABLE 或网络中断 | 保留可见故障提示，避免使用缓存代替实时判断。先查原请求、审批单或文件进度，核实后再重试 |

## 7. 接口索引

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
| POST | /admin/v1/enterprise-personnel/moves/create | CreatePersonnelMove | PersonnelMoveRequest | PersonnelApprovalReceipt | P12 填写异动原单 |
| POST | /admin/v1/enterprise-personnel/moves/pay | ReadPersonnelMovePay | PersonnelMovePayQuery | PersonnelMovePayReply | P67 调薪前后对照 |
| POST | /admin/v1/enterprise-personnel/terms/publish | PublishPersonnelTermRule | PersonnelRuleRequest | FixedRule | P25 发布异动规则 |
| POST | /admin/v1/enterprise-personnel/assignments/end/preview | PreviewPersonnelAssignmentEnd | PersonnelAssignmentEndRequest | PersonnelAssignmentEndPreview | P40、P114 提前结束预览原止日和退额 |
| POST | /admin/v1/enterprise-personnel/assignments/end | CreatePersonnelAssignmentEnd | PersonnelAssignmentEndRequest | PersonnelApprovalReceipt | P40、P114 提前结束提交与审批 |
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

### 756044 第 7 批 · 提前结束兼岗和支援（b07e，2026-12-27）

- `assignments/end/preview` 与 `assignments/end` 复用 `PersonnelAssignment` 服务、原主职门店授权动作 `secondment`、统一企业锁、请求号、摘要与原单回读。请求传工作号、工作版本、目标段、含末日的最后一天和受控说明；客户端不传原止日，服务端只读回 `originalLast`。
- 最后一天不早于提交日且严格早于原自然止日；无原止日的兼岗可正常结束，退额只释放实际占用；免占兼岗不产生释放；支援提前结束不另占编制。结束兼岗前先核该段派出的支援是否已结束。
- 送审、审批、执行、取消、受阻和终止走现有 `approvals/preview|change` 与固定表单 `secondment`。越过原自然止日且尚未批准时按正式退回办理（同请求重放回读原结果）；已批准未生效的先转执行受阻（`PER_BASIS_INVALID`）再独立终止，不改原止日或占用。
- 动作目录需含 `secondment_approve`、`secondment_return`、`secondment_execute`、`secondment_cancel`、`secondment_cancel_confirm`、`secondment_terminate`；0066 统一登记清单见 `handoff-756044/0045-end-b07e.md`。真实写入总开关保持关闭。

### 756044 第 2 批 · 资料权限服务（分线联调，未切换）

以下为 0013 按生成协议注册的独立 POST 方法。原有 EnterprisePersonnel 40 条契约和历史验收表保持原样。路径以 `/admin/v1/enterprise-personnel-fields/` 为前缀，均需当前选账会话，缺少库外密封器不能提交新版本。

- `stewards/read` 和 `stewards/set` 仅系统管理员办理，按 companyKey 读有效名单和版本。指定、取消均整组提交 memberIds、updateMask（memberIds）、reason 和 requestKey，已有任期须回传 expectedVersion。被动失权不足两人时 needsBackup 为真。
- `read` 接收公司编码 companyKey，单店或总部另传正数 orgId。`preview` 传 scope、公司版和店版、mode 及 updateMask，独立设置使用 INDEPENDENT 和 data,mode，并交五个职责列的全部单格。恢复用 INHERIT 和 mode，不传 data。版号均为十进制文本，尚无版本则省略。返回差异、受影响和未变化的组织、在办和受阻单数、合格人数及 proof。
- `save` 传原预览请求及 proof、reason、requestKey。提交前重新计算身份、版本、实际门店、在办步骤及资格。过期或受阻返回 409，重新读取、核对后另号提交。断开重试使用原号及相同内容，按当前权限回读。
- `history` 按 scope 查历史，可按时段、成员、职责、字段、原值、新值和原因筛选。`notices` 按当前公司和原绑定返回最近的提示时点，不含原因、个人资料或确认动作。两者只向有效负责人开放。

### 756044 第 2 批 · 旧请求与受理回查（分线联调，默认未切换）

- 切换由 b02 在旧写和后台租约冻结、未知结果核清、原件用途和授权映射就绪、新流程与回退演练通过之后统一决定。服务启动时只有服务端配置 `PLAT_PER_LEGACY_DISABLED=1` 才收口。所有实例同批切换，请求头、查询参数或客户端版本不能改变开关。已有新写后只隔离、对账和向前修复。
- 切换后，原建稿、保存、预览，五种来源式异动，七种规则发布，查重和待核共 17 个旧操作先核原授权。有权者收到 HTTP 409 和 `PER_LEGACY_DISABLED`。原稿按当前授权读取或明确丢弃，旧模板只允许查询已确认原结果。旧批准按原冻结指令完成、查证或独立终止，审批中的旧单只允许正常撤回。新登记单据的池审批和接手继续按各自权限办理。
- `POST /admin/v1/enterprise-personnel-legacy/receipt` 的 `ReadLegacyReceipt` 接收 `PersonnelLegacyQuery`。operation 填生成的原方法短名，按原消息类型仅传 draft、term、transfer、exit、rule 之一，须含原 requestId 或 change.requestKey 和原请求内容。调动接手必须含原 draftCaseId。仅受理写操作有命令可查，查重、只读和预览没有写回执。
- 回查按当前会话、账套、原绑定、业务范围、规范摘要、原审计对象和实际结果复核。新旧异动命令域均可查。返回 `PersonnelLegacyReceipt` 的请求号、命令号、结果状态及对应原单或发布版号，不返回原文和文件。原号无受理返回 404，异义或结果证据不一致返回 409。长编号、修订和版本均用十进制文本，错误带稳定原因码和服务端跟踪号。

### 756044 第 2 批 · 资料可见范围与审批步骤（合并联测，未切换）

| 场景 | 前端处理 | 已核对用例 |
| --- | --- | --- |
| 查询配置能力 | `GET /admin/v1/enterprise-personnel/capabilities` 分别列出可见门店的 `config_load` 和 `config_confirm`。有核对入口时，提交仍核对本版准备人和当前身份。撤去唯一相关授权后收到 403，重新读取能力。 | `TestPER0012ConfigCapabilities`、`TestPER0012ConfigProjection` |
| 本人及归并别名 | 只持 `handle` 或 `storeView` 时，本人不出现在列表和计数中。另获 `roster` 时，本人行、筛选和详情均只用该项授予的列。对本人或并入本人的旧档写备注返回 404，即使另有备注资格也一样。 | `TestPER0012SelfDuties`、`TestPER0012SelfRoster`、`TestPER0012Alias`、`TestPER0012RetainedSelf` |
| 同店与跨店 | 调动或兼岗只在跨店时先由接收店确认，跨店支援也要确认。同店换公司只办终审，仍核两家公司的权限、资料和锁期。同店同公司只核一侧。办理时使用修订冻结的步骤。 | `TestPER0015ActualSteps`、`TestPER0015OneRule`、`TestPER0015CompanyChange`、`TestPER0017PeriodSides` |
| 两步办理 | 每一步都按当前待办重新预览并提交 `APPROVE`。接收后状态仍为 `PENDING`，终审通过才为 `APPROVED` 并有执行。接收时只展示本次工号、生效日和目标岗位。接收失权重派后仍先接收。 | `TestPER0015CrossStore`、`TestPER0015ReceiverFields`、`TestPER0015ReassignReceive` |
| 规则不合用 | 跨店单缺少接收步骤或新单仍用旧版 `review`，送审预览均返回 409 和 `PER_CONFLICT`。显示服务端的重新发布提示，不创建待办。已在途的旧复核按原步骤走完。 | `TestPER0015ReceiveRequired`、`TestPER0015LegacyReview` |

### 756044 第 2 批 · 到岗与受阻处理（合并联测，未切换）

- 已批准入职的原经办离职或停用，允许合格查验人继续亲验和派发，无须先接手或重新审批。原经办也任查验人时仍要核查验资格。异动和离职沿用原提交资格检查。见 `TestPER0016DisabledArrival`、`TestPER0016LeftArrival`、`TestPER0016InspectorDisabled` 和 `TestPER0016TermDisabled`。
- 仍在职的原经办仅失去范围时，恢复原资格后再办。服务端查实原绑定已经终结，登记受阻后显示 `BLOCKED` 和 `PER_IDENTITY_LOST`，占用保留。独立处置人另行终止。原件版本变更或原因消失时，旧凭据返回 409，重新核对现况后按需登记。见 `TestPER0016ReboundTermination`、`TestPER0016ScopeTermination` 和 `TestPER0016BindingVersion`。
- 接手、登记受阻、取消或终止收到 403 时，检查当前办理资格。缺少说明密封服务时返回 503 和 `PER_UNAVAILABLE`，待服务恢复后重试。两者均无业务写入，真正无权才留一条不含说明及个人资料的 `WF_DENIED`。见 `TestPER0016VaultRequired`、`TestPER0017ReasonDependencyHTTP` 和 `TestPER0018MissingVault`。

### 后续接口与页面

目前规则核准提醒仅在内部 Go 回执中。外部协议和装配待 0066 核对，0063 接工作台，0070 联测。接收步骤的姓名展示待 0044、0045 和 0063 对接。独立改期由 0041 接入。同店换公司本批验证至批准及执行前的锁期检查，雇佣切换归 0048。接收方主账与办理账套不一致时调动或支援送审仍返回 409，0048 再核定是否支持跨账套。

### 第 4 批本人入口定向联验（0024，未正式验收）

[本人查询绑定](../../../src/backend/api/protos/admin/service/v1/i_personnel_entry.proto)独立声明 PersonnelEntry。使用平台登录签发的访问令牌，专号不选账，在职账号保留原访问方式。两条 POST 均只接受 JSON 正文。服务端按当前企业、主成员、账号代次、本人绑定及单据归属重新过滤。

| 路径 | 请求示例 | 隔离库实测 |
| --- | --- | --- |
| `/admin/v1/enterprise-personnel-entry/list` | `{"page":1,"pageSize":20}` | 先过滤再分页，按本人入口编号升序，返回 `items` 和十进制字符串 `total`。页码从 1 开始，每页 1～100。多传 userId 或超限返回 400。 |
| `/admin/v1/enterprise-personnel-entry/status` | `{"caseId":"1"}` | 单号须为正十进制字符串。返回字段仅有 `caseId` 和 `accessState`，与列表单项相同。实测 WRITABLE 和 CANCELLED。换单无权与不存在统一 404，单号传数值返回 400。 |

缺登录令牌或绑定失效返回 401。专号调用普通人事能力入口返回 401。状态只说明本单的访问方式，不能据此推断审批结果、入职是否生效或恢复任职。真实资料、原件、填写和当面交付尚未完成端到端验收。

### 入职与调动共用的算薪责任资料

依据 PRD 4.8、6.7 和设计 Q3、15.6。系统配置人员通过现有政策命令准备 APPROVAL，另一人核对。DUTY 用 `duty-<责任资料编号>`，正文共用 `schemaVersion=1`、`subtype=DUTY`、`companyKey`、单账套 `bookScope`、单门店 `orgScope`、`zone`、`business=PER` 和 `basis`。另登记 `group`、`payor`、`currency`、`operator`、`legal`、`declarant`、`calendar`、`worksite`、`status`、`center` 和十进制字符串 `ratio`。现有任职原件使用单成本中心，比例须精确为 1。PAYROLL 的 `responsibilityVersion` 对应同公司、账套、门店和工资组下的 DUTY 修订号，发薪方、币种须一致。按生效业务日及半开期间核对，换版使用原业务键。资料不齐允许保留草稿，提交前由系统配置人员补齐并交另一人核对。HR 不填这些配置字段。

### 756044 第 8 批 · 正式离职建稿（0050，分线联调，未切换）

`POST /admin/v1/enterprise-personnel/exits/issue` 调用独立服务 `PersonnelExit.IssuePersonnelExit`。沿用选账会话、`exit` 办理权和人事写入保护。历史 `exits/create` 继续执行原停用约定，不能通过新入口传入核准来源。

| PersonnelExitIssue 字段 | 填写和复核 |
| --- | --- |
| `requestId`、`objectId` | 当前办理绑定的受理号和获权主店。重试用相同内容和原号，服务端按本次权限回读同一案件。 |
| `employmentNo`、`expectedVersion` | 实际工作号及十进制文本版本。员工、雇主和原主岗由服务端定位，同时核对受影响的兼岗和支援门店。 |
| `lastDay` | 账套当地最后工作日，格式为 YYYY-MM-DD。最后日仍在册，实际截止取次日零点。 |
| `reason`、`explanation` | 原因码依次为个人原因 PERSONAL、合同到期 CONTRACT_END、实习结束 INTERNSHIP_END、公司辞退 DISMISSAL、其他 OTHER。说明必填，和交接正文一起密封。 |
| `handovers` | 可选的人工事项清单，每项填写 title、owner（本企业有效负责人自然人键）、completed 和 note。系统七类核查另由服务端生成，缺结果时保留待核。 |

受理命令为 `PER_EXIT_ISSUE`。返回 `PersonnelApprovalReceipt`，按回执的原单号、修订号和版本走共同审批预览及确认。建稿与经办登记同事务，送审冻结依据，批准才登记截止与停权意图。有可追溯的成功回执后使用 `CONFIRM_EXIT`。不能通用派发。未知字段、伪造批准号、流程参与人或状态返回 400，未授权返回 403，版本、同号异义、锁期或在办冲突返回 409，密封设施不可用时停办。
