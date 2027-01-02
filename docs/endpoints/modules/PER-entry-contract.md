# 员工与任职 · HTTP 接口与字段

[150 个操作与实测请求](#http-0070) · [错误恢复](#errors) · [字段字典](#messages) · [页面菜单、列表与审批对照](#pages) · [读取扩展](#reads) · [办理时序与交付边界](PER-api-and-sequence.md)

适用后端 `1106c34f5`，同版 [OpenAPI](../../../src/backend/api/openapi/openapi.yaml) 在本地读取。独立选账服务只使用合成资料，真实写入关闭。下列分场景说明保留[第 4～6 批联合验收](../../../plans/756044/handover/0075-0077-acceptance.md)的 77 个人员操作和查用户、登录、组织发布 3 个平台操作。逐口表只统计人员操作。

[开户、激活与会话](#flow-1) · [本人填写、资料更正和换卡](#flow-2) · [同名核实与档案合拆](#flow-3) · [缺档返聘与原号核准](#flow-4) · [代录、异议与审批核验](#flow-5) · [到岗、改期与重开](#flow-6) · [逐日交接与人工核对](#flow-7) · [关联读取与旧模式对照](#flow-8) · [入职草稿、选岗与用工安排](#flow-9) · [错误处理](#errors) · [页面菜单、列表与审批对照](#pages) · [读取扩展](#reads) · [逐口实测](#http-0070) · [字段表](#messages)

## 传输与版本

- POST 使用 JSON 正文，GET 使用查询参数。人员字段用 lowerCamelCase，平台登录沿用表中下划线名称。选账操作使用当前账套的登录会话。本人接口仍需本人登录，首次设密按单次凭据办理。
- 64 位编号、版本、用量等按十进制字符串原样传输。工号、卡号保留前零。日期按业务地传 `YYYY-MM-DD`，带时区时刻用 RFC3339。金额保留十进制文本和相应币种、单位。文件字节用 Base64。页码从 1 开始，按各请求使用 `pageSize` 或 `size`，通常每页 20、最多 100。
- 可选字段区分未提供和显式零值，普通标量和集合的协议默认值与省略等价。正文及其子消息只认协议 JSON 名，拒绝未知键、重复键、null 和类型不符的值。本人只提交真实性声明时可传空 `mask` 与空 `values`，同号重试可省略两项。本人 `mask` 与代录 `updateMask` 均为字段名数组，存量草稿的 `updateMask` 是逗号分隔字符串。无权或不在可修改集合内的值不得随表单回填。
- 有请求号的写入按同一动作和内容保留原号。结果未知先查询，不换号重投。归属处理每步用最新回执，禁止重复提交。权限、版本或代次变化须重读。200 仅表示这次操作成功，核准、到岗生效及外部受理分别回查。

<a id="flow-1"></a>

## 开户、激活与会话

在选账整合模式下，经办发起入职，用户管理人员按登录名查待激活账号，当面核实后交付单次凭据。系统管理员以外的用户管理人员，只能查到和激活自己[看得到的账号](PLAT-api-and-sequence.md#user-scope)。专用账号还没有组织归属，按入职单的门店判断。本人设密后重新登录。专号只进入本人入口，不选账。在职账号保留已有会话规则。误开时先暂停，用户管理员 A 核对、B 复核，交回原账号后再由本人续填。详见[发单、归属和原号办理](PER-api-and-sequence.md#entry-issue)。

| 操作 | 请求 | 200 响应 | 调用条件和结果 |
| --- | --- | --- | --- |
| `POST /admin/v1/enterprise-personnel/drafts/issue` | [PersonnelIssueRequest](#msg-personnelissuerequest) | [PersonnelIssueReply](#msg-personnelissuereply) | 直接发起，或带待发起草稿回读的 `target`。发单与开户同事务，初始状态为 FILL |
| `GET /admin/v1/users` | `page uint32`、`pageSize uint32`、`keyword`、`status`、`orgUnitId uint32`、`all boolean` | [DirectoryList](#msg-directorylist) | 用户管理按 keyword 查登录名，仅此行用 GET 查询参数 |
| `POST /admin/v1/enterprise-personnel-activation/issue` | [ActivationIssueRequest](#msg-activationissuerequest) | [ActivationIssueReply](#msg-activationissuereply) | 用户管理写权。首次成功才返回 token，重发使旧票失效 |
| `POST /admin/v1/personnel-activation/consume` | [ActivationConsumeRequest](#msg-activationconsumerequest) | [ActivationConsumeReply](#msg-activationconsumereply) | 免会话，只传单次凭据、票号、原密码协议密文和请求号。旧票被拒 |
| `POST /admin/v1/enterprise-personnel-activation/result` | [ActivationResultRequest](#msg-activationresultrequest) | [ActivationResultReply](#msg-activationresultreply) | 用户管理查看权。设密响应丢失时回查状态与时刻，不返回密码或凭据 |
| `POST /admin/v1/login` | [LoginRequest](#msg-loginrequest) | [TokenReply](#msg-tokenreply) | 用独立账号登录。沿用平台字段名与口令协议，禁止保留口令 |
| `POST /admin/v1/enterprise-personnel-entry/list` | [MyEntriesQuery](#msg-myentriesquery) | [MyEntriesReply](#msg-myentriesreply) | 仅列本人入口，先验权再分页 |
| `POST /admin/v1/enterprise-personnel-entry/status` | [MyEntryQuery](#msg-myentryquery) | [MyEntryStatus](#msg-myentrystatus) | 按单查询访问状态，不能用作生效判断 |
| `GET /admin/v1/hcm/my-profile` | 无参数，无正文 | [MyProfileReply](#msg-myprofilereply) | 读取本人基本资料，不需要选账。带任何参数或正文返回 400。待入职的专号返回 403，正式入职后可读。没有关联档案时 `linked=false` |
| `POST /admin/v1/enterprise-personnel/drafts/ownership` | [EntryOwnershipRequest](#msg-entryownershiprequest) | [EntryOwnershipReply](#msg-entryownershipreply) | READ 回读。PAUSE 后以最新 receipt 作 previous，依次 CHECK、REVIEW。TRANSFER 是结论 |

<a id="flow-2"></a>

## 本人填写、资料更正和换卡

本人先读当前单，按 actions 和 allowed 呈现可办项。保存和声明沿用同页 revision、version、epoch。只读共用值按 confirm 返回的版本逐项确认，第二家公司只补本单缺件。姓名、证件、手机号及换卡由获授权的经办人办理，使用[资料与原件说明](PER-profile-material.md)。未获独立核对前仍使用原卡。

| 操作 | 请求 | 200 响应 | 调用条件和结果 |
| --- | --- | --- | --- |
| `POST /admin/v1/my-entry/read` | [MyEntryViewQuery](#msg-myentryviewquery) | [MyEntryView](#msg-myentryview) | 读取用工安排、可修改项、补交原因和确认依据 |
| `POST /admin/v1/my-entry/save` | [MyEntryChange](#msg-myentrychange) | [MyEntryReceipt](#msg-myentryreceipt) | mask 只列实际修改的字段，values 仅含对应键。本人填写时，开户行与卡号、证件类型与号码各成一对。初填无原值须成对提供，已有值时可只改一项，另一项由服务端从本单当前版本取值并校验。改开户行或卡号后整卡及照片重新核验，改证件后重新核验相关项。退回补交仍限点名项。成功后采用新 version |
| `POST /admin/v1/my-entry/photo` | [MyEntryUpload](#msg-myentryupload) | [MyEntryUploadReply](#msg-myentryuploadreply) | BEGIN、PART、ATTACH 依次声明、传块和归单。合件后取 assetId 和 assetEdition。选交 ENTRY_FORM、OTHER 与照片同格式限额，sequence=1。VIEW 携带本人当前 caseId、revision、version、epoch、assetId、edition 返回 content、extension 和 readKey，展示后 SHOWN 加同一 readKey 回执。每次重验本人专用会话与当前授权 |
| `POST /admin/v1/my-entry/declare` | [MyEntryChange](#msg-myentrychange) | [MyEntryReceipt](#msg-myentryreceipt) | 提交声明须 truth=true。缺件返回 400，提交后重读阶段与待办 |
| `POST /admin/v1/my-entry/answer` | [MyEntryAnswer](#msg-myentryanswer) | [MyEntryAnswerReply](#msg-myentryanswerreply) | CONFIRM 认可代录。DISPUTE 同时提供 fields 和 reason，核实后重新确认 |
| `POST /admin/v1/enterprise-personnel-profile/current` | [ProfileCurrentRequest](#msg-profilecurrentrequest) | [ProfileCurrentReply](#msg-profilecurrentreply) | 按人员和业务日读取获准的共用资料 |
| `POST /admin/v1/enterprise-personnel-profile/basis` | [ProfileBasisRequest](#msg-profilebasisrequest) | [ProfileBasisReply](#msg-profilebasisreply) | 按字段取得本次更正依据 |
| `POST /admin/v1/enterprise-personnel-profile/material` | [ProfileMaterialUpload](#msg-profilematerialupload) | [ProfileMaterialUploadReply](#msg-profilematerialuploadreply) | 分块上传并归单。使用本次用途、序号和版本 |
| `POST /admin/v1/enterprise-personnel-profile/phone` | [ProfilePhoneRequest](#msg-profilephonerequest) | [ProfilePhoneReply](#msg-profilephonereply) | 经办按地区和号码更正，结果只显示掩码 |
| `POST /admin/v1/enterprise-personnel-profile/identity` | [ProfileIdentityRequest](#msg-profileidentityrequest) | [ProfileIdentityReply](#msg-profileidentityreply) | 姓名或证件更正引用归单的 proofId 和 proofEdition，不与旧直传字段混用 |
| `POST /admin/v1/enterprise-personnel-profile/card/basis` | [CardBasisRequest](#msg-cardbasisrequest) | [CardBasisReply](#msg-cardbasisreply) | 取原卡版本及待核标志 |
| `POST /admin/v1/enterprise-personnel-profile/card/submit` | [CardSubmitRequest](#msg-cardsubmitrequest) | [CardSubmitReply](#msg-cardsubmitreply) | 仅用本人持卡名，卡号保留前零。用归单照片提交换卡 |
| `POST /admin/v1/enterprise-personnel-profile/card/reviews` | [CardReviewQuery](#msg-cardreviewquery) | [CardReviewListReply](#msg-cardreviewlistreply) | 查询当前获准待核列表或按申请及代次回看 |
| `POST /admin/v1/enterprise-personnel-profile/card/photo` | [CardPhotoRequest](#msg-cardphotorequest) | [CardPhotoReply](#msg-cardphotoreply) | 独立核对人取本代原照及 viewKey |
| `POST /admin/v1/enterprise-personnel-profile/card/display` | [CardDisplayRequest](#msg-carddisplayrequest) | [CardDisplayReply](#msg-carddisplayreply) | 完整展示原照后回传本次 viewKey |
| `POST /admin/v1/enterprise-personnel-profile/card/confirm` | [CardConfirmRequest](#msg-cardconfirmrequest) | [CardConfirmReply](#msg-cardconfirmreply) | 核对依据、代次和本人归属。识别有异常须说明 |
| `POST /admin/v1/enterprise-personnel-profile/card/return` | [CardReturnRequest](#msg-cardreturnrequest) | [CardReturnReply](#msg-cardreturnreply) | 说明原因并退回，不采用新卡 |

<a id="flow-3"></a>

## 同名核实与档案合拆

同名核实由另一名有权人员办理。刷新、换绑或接手后重新读取当前候选及版本。员工本人不可查看他人匹配信息。合拆须另开原单，分别核对转出与保留两方，不能把同名结论直接当作归并决定。

| 操作 | 请求 | 200 响应 | 调用条件和结果 |
| --- | --- | --- | --- |
| `POST /admin/v1/enterprise-personnel/names/tasks` | [NameTaskQuery](#msg-nametaskquery) | [NameTaskPage](#msg-nametaskpage) | 读取派给当前人的核实组。补核按补核单和组定位 |
| `POST /admin/v1/enterprise-personnel/names/task` | [NameTaskQuery](#msg-nametaskquery) | [NameTask](#msg-nametask) | 读取当前候选、版本、代次及获准材料 |
| `POST /admin/v1/enterprise-personnel/names/original` | [NameOriginalQuery](#msg-nameoriginalquery) | [NameOriginal](#msg-nameoriginal) | 按核实组、候选和原件逐件查阅，核对双方证据 |
| `POST /admin/v1/enterprise-personnel/names/decide` | [NameDecision](#msg-namedecision) | [NameDecisionReply](#msg-namedecisionreply) | expected 使用当前版本。DIFFERENT 须说明依据，SAME 不自动合并或新建 |
| `POST /admin/v1/enterprise-personnel-records/open` | [RecordPairRequest](#msg-recordpairrequest) | [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | MERGE 从转出号指向保留号。SPLIT 反向指定并带原合并修订号 |
| `POST /admin/v1/enterprise-personnel-records/inspect` | [RecordPairTarget](#msg-recordpairtarget) | [RecordPairInventory](#msg-recordpairinventory) | 回读逐项归属、两方经历、公司主号和 basis |
| `POST /admin/v1/enterprise-personnel-records/identity` | [RecordPairTarget](#msg-recordpairtarget) | [RecordIdentityView](#msg-recordidentityview) | 有权者单独核看双方原号并取得各自的展示回执 |
| `POST /admin/v1/enterprise-personnel-records/review` | [RecordPairReview](#msg-recordpairreview) | [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 以两方核实标记、逐项结果和当前依据办理。旧版冲突返回 409 |

<a id="flow-4"></a>

## 缺档返聘与原号核准

原公司与入职公司一致。发单前先由经办备证，再由另一名有权 HR 独立核对。原号按文本保留前零，until 是离职后首个失效日。核准后复用原 issue 内容发单，禁止自行追加工号。`old-staff/prepare` 可省 `issue.registration`，按 `issue.requestId` 生成。原经办从 `old-staff/tasks` 传 `mine=true` 取核对案的 `revisionId、version`，已核准或已退回时用 `old-staff/view` 传 `revisionId、expectedVersion、issueOnly=true` 取得 `issue`。本次办理权限、原店权限和安排字段权限均重新核验，核对人不能读取。早期只存摘要的案件不能回填。

| 操作 | 请求 | 200 响应 | 调用条件和结果 |
| --- | --- | --- | --- |
| `POST /admin/v1/enterprise-personnel/old-staff/prepare` | [OldStaffPreparation](#msg-oldstaffpreparation) | [OldStaffReply](#msg-oldstaffreply) | 核对登记及原任职区间，声明证明文件。退补传 previousId |
| `POST /admin/v1/enterprise-personnel/old-staff/upload` | [OldStaffUpload](#msg-oldstaffupload) | [OldStaffReply](#msg-oldstaffreply) | 按版本分块上传并归单，进入 PENDING |
| `POST /admin/v1/enterprise-personnel/old-staff/tasks` | [OldStaffQuery](#msg-oldstaffquery) | [OldStaffPage](#msg-oldstaffpage) | 独立核对人查待办。mine=true 查本人经办进度 |
| `POST /admin/v1/enterprise-personnel/old-staff/view` | [OldStaffView](#msg-oldstaffview) | [OldStaffReply](#msg-oldstaffreply) | 按待办修订和版本查看证明，取得 readKey |
| `POST /admin/v1/enterprise-personnel/old-staff/shown` | [OldStaffView](#msg-oldstaffview) | [OldStaffReply](#msg-oldstaffreply) | 实际展示后回传该版 readKey |
| `POST /admin/v1/enterprise-personnel/old-staff/decide` | [OldStaffDecision](#msg-oldstaffdecision) | [OldStaffReply](#msg-oldstaffreply) | CONFIRM 逐项确认本人、公司、经历和号码。RETURN 退补，旧回执失效 |

<a id="flow-5"></a>

## 代录、异议与审批核验

核验页用 `VERIFY`，撤回前可用 `DETAIL`。手工和批量发单均在 `records` 显示一次“发起入职”，批量按该行建单时刻和原经办人展示。审批预览、提交和撤回核对预览返回的 `revisionId` 与 `target.revisionId`，请求照传 `target.caseId` 及顶层 `revisionNo`、`expectedVersion`、`generation`，按 `actions` 显示按钮。核验返回原单账套时区 `zone`（IANA 名称，例如 `Asia/Shanghai`）。`items[].decidedAt`、`submittedAt` 和 `records[].at` 均是带偏移的 RFC 3339 时刻，页面按 `zone` 转为当地时间，业务日期保持原值。核验另给最近交件 `submittedAt`、当日门店所选岗位余额 `positionFree`、审批退回意见 `approvalReason`。补交项的 `previousReason` 为最近退回说明，`reviewer` 和 `decidedAt` 属于本代。原件只在现版查看授权内提供定位，旧代不恢复。

审批撤回（含审批卡住后撤回）或审批退回后，用原 `caseId` 重读当前稿。核验依据未变且仍有效的项目保留 `PASSED`、原核验人 `reviewer` 和核验时间 `decidedAt`。资料或用工安排变更后，仅关联项重新核验。重新送审以当前稿 `actions` 为准，后台重新核实同名、原件、核验资格和各项依据，审批人须另行核看本稿原件。

仅本人填写的单据以 `purpose=VERIFY` 读取时，当前经办有权退回且本人可修改的待核项或沿用的已通过项才返回 `items[].canReturn=true`。本稿刚核过的项、只读项、代录单及其他用途均省略该字段。前端仅按此标记开放逐项退补，代录仍由 HR 自改。提交时按当前版本重新检查退补资格、逐项说明和所需的原件展示凭据。本人只能补交点名资料，补交后仅关联项待核。

`numberStatus` 与审批预览的工号结论同源，只给沿用原工号、可申请新工号、暂时没有余量、五位工号已用尽、工号待核实。送审阻断 `blockers` 中 NUMBER、CAPACITY、CONFLICT、APPROVER、DUPLICATE 分别表示工号、指定门店岗位编制、冲突、无审批人、查重未完成。`APPROVER` 只在审批原件齐备且按当前审批池找不到合格人时返回。逐项核验未完成不提供 `SUBMIT`，与审批人资格单独判定。有阻断时也不提供 `SUBMIT`。全部核验通过但有阻断的，页面保留不能点的“核验通过，提交审批”，写明去看“提交审批前的检查”。执行重验。查重 `duplicate` 为 NONE、REHIRE、EXISTING、MOVE、WAIT、CONTACT。只显示 `duplicateActions` 里返回的处理方式。REHIRE、EXISTING 分别按重新入职、第二家公司沿用原档案处理，已关联则继续核验。专号需转回原账号时走 drafts/ownership 保护与独立复核，禁止直接合并。MOVE 提示改办异动，WAIT_HR 等另一位 HR，CONTACT_HR 仅提示“请联系有权限的 HR 办理”，按接手转办。

`item/verify` 同一 `target`、`requestId` 用 `returns` 一次提交全部退回项。逐项填写代次和说明，原件带本项展示凭据。任一项失败则整批回滚。重试识别只在有 RETRY_RECOGNITION 时传 `item`、`generation` 和 `retryRecognition=true`，与核验及退回互斥，不回填读数。

经办读取 VERIFY、PROXY 或 WITNESS 用途下的投影，审批人使用 APPROVAL。写入沿用 read 返回的整个 target。核验、当面核对走 material，审批看证走 original。查看后须完整展示，再返回同一件、同版本、同用途的 readKey。展示回执不能跨人或跨环节复用。

| 操作 | 请求 | 200 响应 | 调用条件和结果 |
| --- | --- | --- | --- |
| `POST /admin/v1/enterprise-personnel-verify/read` | [EntryVerifyReadRequest](#msg-entryverifyreadrequest) | [EntryVerificationView](#msg-entryverificationview) | `PROXY` 的 editable 是获权可写键，键在 values 中缺失表示未填。categories 为可传材料类别，originals 仅给当版受控取件定位。hints 按键仅返回一致、不一致、看不清、不可用。获权才返回 proxyReason 和 proxyDetail。省略 purpose 仅看状态。`APPROVAL` 仅当前入职审批待办可查。按 PRD 6.12 初始矩阵，姓名 `employeeName`、证件号码 `identityNumber` 和 `arrangement.salary` 为必看项，手机号 `phone`、证件类型 `identityKind` 和其他用工安排逐项核权。还须同一审批来源有该字段读权，委托双方均须通过，未获权或已清除时省略该项。登记表和其他材料只显示核验结果，不返回 `values` |
| `POST /admin/v1/enterprise-personnel-verify/proxy/switch` | [EntryProxySwitchRequest](#msg-entryproxyswitchrequest) | [EntryVerifyReceipt](#msg-entryverifyreceipt) | 切换为代录时提供原因。OTHER 需 detail |
| `POST /admin/v1/enterprise-personnel-verify/proxy/upload` | [EntryProxyUploadRequest](#msg-entryproxyuploadrequest) | [EntryProxyUploadReply](#msg-entryproxyuploadreply) | 代录人分块上传，归单后引用资产号和版本 |
| `POST /admin/v1/enterprise-personnel-verify/proxy/save` | [EntryProxySaveRequest](#msg-entryproxysaverequest) | [EntryVerifyReceipt](#msg-entryverifyreceipt) | updateMask 为字符串数组。按 checked 确认只读项，更正异议带 correctionReason |
| `POST /admin/v1/enterprise-personnel-verify/proxy/witness` | [EntryWitnessRequest](#msg-entrywitnessrequest) | [EntryVerifyReceipt](#msg-entryverifyreceipt) | 本人不能登录时说明原因，逐项提交当面查验依据和代次 |
| `POST /admin/v1/enterprise-personnel-verify/dispute/resolve` | [EntryDisputeResolveRequest](#msg-entrydisputeresolverequest) | [EntryVerifyReceipt](#msg-entryverifyreceipt) | 核实本人异议。需改资料时另走代录保存，未改也须等本人认可 |
| `POST /admin/v1/enterprise-personnel-verify/material/view` | [EntryMaterialViewRequest](#msg-entrymaterialviewrequest) | [EntryMaterialBody](#msg-entrymaterialbody) | 经办按用途取本次原件。完整授权可查看登记表和其他附件 |
| `POST /admin/v1/enterprise-personnel-verify/material/shown` | [EntryMaterialViewAck](#msg-entrymaterialviewack) | [Empty](#msg-empty) | 经办实际展示后确认。错件或过期凭据不能核验 |
| `POST /admin/v1/enterprise-personnel-verify/item/verify` | [EntryItemVerifyRequest](#msg-entryitemverifyrequest) | [EntryVerifyReceipt](#msg-entryverifyreceipt) | 按项与代次办理，原件项带查阅键，电话项说明核实情况。异常通过须说明 |
| `POST /admin/v1/enterprise-personnel-verify/original/view` | [ApprovalOriginalViewRequest](#msg-approvaloriginalviewrequest) | [EntryMaterialBody](#msg-entrymaterialbody) | 审批人按当前任务查看获准证件。读取入职登记表、其他材料返回 403 |
| `POST /admin/v1/enterprise-personnel-verify/original/shown` | [ApprovalOriginalViewAck](#msg-approvaloriginalviewack) | [Empty](#msg-empty) | 审批人独立确认展示，不能复用经办回执 |
| `POST /admin/v1/enterprise-personnel/approvals/desk` | [DeskQuery](#msg-deskquery) | [WorkDesk](#msg-workdesk) | 按页签和快照读取待办，核实原号使用 OLD_STAFF |
| `POST /admin/v1/enterprise-personnel/approvals/preview` | [PersonnelApprovalAction](#msg-personnelapprovalaction) | [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 预览当前动作与依据，不代表批准或正式生效 |
| `POST /admin/v1/enterprise-personnel/approvals/change` | [PersonnelApprovalAction](#msg-personnelapprovalaction) | [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 按修订、版本和代次送审、批准或执行。报到未亲验时 DISPATCH 返回 409 |

**审批前取消办理**（PRD 6.6、P60）。当前经办或已接手的 HR 持本店入职办理权限，在待填写、待补交、待核验或审批退回时，向 `approvals/preview` 传 `action=CANCEL`、`caseId`、`revisionNo`、`expectedVersion`（当前修订版本）和 `reason`（去空白后 1～500 字），不传 `executionVersion`。再以原参数加 `proof` 和唯一 `requestId` 调用 `approvals/change`。预览不写入。审批中先撤回，待到岗后按原未入职或终止流程办理。本人专用会话返回 401，无权者 403，原因不合法 400，状态或预览依据已变 409。

员工和经办同时办同一张单时，只有先办成的一笔生效，后到的一方得到 409 `PER_CONFLICT`，按提示重新读取即可，不必等待重试。员工在已取消的本人原单上保存、提交、上传或答复也是 409，重新读取后看到“已取消”。正文和附件仍不可读，他人的单和不存在的单仍是 404，不能据此判断单据是否存在。

提交回执 `state=CANCELLED`，`version` 是办理结束版。原单不可恢复，同号同内容重放不延长期限。系统记录操作人与密封原因，解除本单占用，员工只见已取消和提示。申请资料从结束次日起计 30 天，专用账号满 30 天且无其他有效办理及在职工作时停用。重开将结束版作为 `endVersion` 交给 `enterprise-personnel-reissue/reopen`，生成新单并重新核验。

<a id="flow-6"></a>

## 到岗、改期与重开

列表和工作台允许提前查验（MISMATCH），具备按实改期资格可用 ACTUAL_DATE，原日确认 ARRIVED 仍须到期。同名未核允许继续核验、退回，不能送审。未核实消息或异议按权显示 VERIFY_DATE。改期待办标题为“入职改期”。

到岗 detail 的 businessDay、zone 用本单账套业务日和时区。actions 还可含 REPORT、INSPECT、MESSAGE、NOTICES、RECHECK_EXPIRY、CHANGE_PLAN、NO_SHOW。takeoverRequired 提示原经办失权。facts[].actorName 为办理人，priorId 指向原事实，pending 按原事实核实情况返回，requestId 只给原办理人。亲验当次受阻回执的 issue 为 PER_PERIOD_LOCK。关窗后以 caseId、resultOnly=true、本人原 requestId 只查 NO_SHOW 或 DISPATCH 的 executionState，前者另给 confirmedBy 和实际退占标志 releasedSeats，不返回查验资料。

改期 preview 与 submit 可同传 probationEnd 调整已有试用末日，未传沿用原来批准的日期，不随入职日顺延（PRD 6.6：试用期结束日期可以一起改）。改期落实后，`purpose=ARRIVAL` 的 `arrangement.probationEnd` 和本人页的 `offer.probationEnd` 都给当前日期，审批中和退回时仍给原日期。预览回 noProbation 和 probationEnd，CHECK_EXPIRY 按复核权限回 originals，用 verify/material/view 和 shown 留痕。read 省略 requestId 仅找本人的最近一笔，回 requestId、改期 state 和原单 entryState。

先读原单详情取得 version。消息、报到和亲验分别记录。改期先预览，需要重核时按新日期看原件，提交后走独立审批。回读改期结果后另查原单的执行代次和实际生效状态。锁期内保留实到事实，不把实际日改成计划日。

| 操作 | 请求 | 200 响应 | 调用条件和结果 |
| --- | --- | --- | --- |
| `POST /admin/v1/enterprise-personnel-arrival/detail` | [PersonnelArrivalDetailRequest](#msg-personnelarrivaldetailrequest) | [PersonnelArrivalDetailReply](#msg-personnelarrivaldetailreply) | 回读现场事实、办理版本、执行结果与锁期依据 |
| `POST /admin/v1/enterprise-personnel-arrival/message` | [PersonnelArrivalMessage](#msg-personnelarrivalmessage) | [PersonnelArrivalReceipt](#msg-personnelarrivalreceipt) | 仅记受控来源与所报日期，不作实到 |
| `POST /admin/v1/enterprise-personnel-arrival/report` | [PersonnelArrivalReport](#msg-personnelarrivalreport) | [PersonnelArrivalReceipt](#msg-personnelarrivalreceipt) | 登记实际到店业务日，取得报到事实号 |
| `POST /admin/v1/enterprise-personnel-arrival/inspect` | [PersonnelArrivalInspect](#msg-personnelarrivalinspect) | [PersonnelArrivalReceipt](#msg-personnelarrivalreceipt) | 关联报到事实，核本人、证件和相符性。不符须说明 |
| `POST /admin/v1/enterprise-personnel-arrival/objection` | [PersonnelArrivalObjection](#msg-personnelarrivalobjection) | [PersonnelArrivalReceipt](#msg-personnelarrivalreceipt) | 登记异议或不符，不覆盖实际到岗 |
| `POST /admin/v1/enterprise-personnel-arrival/verify` | [PersonnelArrivalVerify](#msg-personnelarrivalverify) | [PersonnelArrivalReceipt](#msg-personnelarrivalreceipt) | 对原消息或异议追加 VERIFY 或 INVALID 事实 |
| `POST /admin/v1/enterprise-personnel-arrival/notices` | [PersonnelArrivalDetailRequest](#msg-personnelarrivaldetailrequest) | [PersonnelArrivalNoticeList](#msg-personnelarrivalnoticelist) | 当前经办读取最近的变更时刻，不含异议正文 |
| `POST /admin/v1/enterprise-personnel-reschedule/preview` | [ReschedulePreviewRequest](#msg-reschedulepreviewrequest) | [ReschedulePreviewReply](#msg-reschedulepreviewreply) | 以原单已批修订和目标日预览。缺额只列新增日，新增区间右端不含 |
| `POST /admin/v1/enterprise-personnel-reschedule/expiry` | [RescheduleExpiryRequest](#msg-rescheduleexpiryrequest) | [RescheduleExpiryReply](#msg-rescheduleexpiryreply) | CHECK_EXPIRY 时由核验人展示原件后提交 CURRENT 或 EXPIRED 及相应理由，换件或换日失效 |
| `POST /admin/v1/enterprise-personnel-reschedule/submit` | [RescheduleSubmitRequest](#msg-reschedulesubmitrequest) | [RescheduleSubmitReply](#msg-reschedulesubmitreply) | 按新日和原因生成关联单。受阻或查验已过期时返回 409 |
| `POST /admin/v1/enterprise-personnel-reschedule/read` | [RescheduleReadRequest](#msg-reschedulereadrequest) | [RescheduleReadReply](#msg-reschedulereadreply) | 以原单和请求号查该次改期。未知结果只回查原指令 |
| `POST /admin/v1/enterprise-personnel-reissue/reopen` | [EntryReissueRequest](#msg-entryreissuerequest) | [EntryReissueReply](#msg-entryreissuereply) | 审批前取消、确未到关单或独立终止后凭结束版 endVersion 重开。只回新单号，重新填写核验 |

<a id="flow-7"></a>

## 逐日交接与人工核对

**离职查询与交接**。`ListPersonnelExits` 的 `scopes` 按本次有权查看的公司、门店去重，可用于离职筛选。行内 `businessDay` 是公司业务日，`effectiveOn` 为当前批准的最后工作日。`linked` 中的 `RESCHEDULE_EXIT`、`CANCEL_EXIT`、`RESTORE_EXIT`、`EXIT_REPLACE` 等分别给出关联单目标、审批及执行进度。`active` 为在办标志，`WITHDRAW` 用关联单版本撤回，`RECHECK_EXIT` 只在跨日、换卡、资料或任职变化后给出，`situation` 同时写「请补核」。`blockedReason` 为受阻码，`handledBy` 为实际确认人。仅最新有效的已确认离职按交接资料权显示预计清除日 `purgeOn` 或暂缓原因 `purgeHold`，缺少结论显示“还没核对”，只剩工资或争议时写“工资还没核对”“争议还没核对”。

离职撤销生效后，原行的 `tab` 和 `progress` 均为“已取消”，`situation` 为“离职已撤销，已恢复在职”。延后至今天或以后生效时，原行同样归入“已取消”，`situation` 为“离职日期已延后到YYYY-MM-DD，请到新的待离职单办理”。两种原行仅保留 `VIEW` 和获权的 `FOLLOWUP`，不含 `purgeOn`、`purgeHold`，不能再用旧单号申请更正。新的待离职单独立办理。只补历史仍属“已离职”，最后工作日、日期筛选、更正依据和清除期限均按最新有效结果。更正待批、被退回、撤回或未生效时，沿用原结果及期限。

当日员工详情有 `exit` 权才提供 `exitOptions`，`latestChange` 为最近变动日，`lockedThrough` 为有限锁期的最后一日，`permanentlyLocked` 表示有无止日的锁期。`owners[].owner` 供离职发起自填交接选人。待提交草稿由 `ReadPersonnelPageCompare` 按原经办和修订核权回填。写入结果未知时按原请求号、原版本和原内容回查，不更改请求正文。

待离职和已离职行按 `FOLLOWUP` 进入 `ReadPersonnelFollowups`。有整单权限时，`handovers` 是批准的交接原清单，`completed` 仅表示送审时已核完，`ownerName` 是原负责人姓名。已产生跟进件的项目以 `followupId` 关联当前 `items[].id`，无编号时不提供办理动作。`title、note` 按整单交接权限从自填项原文提取，`ownerName` 核对当前成员及绑定。`notes[].followupId` 关联事项，`proofRef` 是凭据引用。`items[].actions` 按本人当前资格给出 `NOTE、CLOSE、CORRECT、REASSIGN、MANUAL_CHECK、MANUAL_RESULT`。改派传 `candidates[].memberId`，两个人工投递动作用事项 `version`。

从最新交接详情取得事项版本和责任人。每个动作独立验权。已完成事项只能追加更正，不能覆写前件。以下投递动作仅登记本地处理，实际对外投递仍待处理。

| 操作 | 请求 | 200 响应 | 调用条件和结果 |
| --- | --- | --- | --- |
| `POST /admin/v1/enterprise-personnel-followup/detail` | [PersonnelFollowupQuery](#msg-personnelfollowupquery) | [PersonnelFollowupReply](#msg-personnelfollowupreply) | 按当前职责回读事项和说明 |
| `POST /admin/v1/enterprise-personnel-followup/reassign` | [PersonnelFollowupReassign](#msg-personnelfollowupreassign) | [PersonnelFollowupReceipt](#msg-personnelfollowupreceipt) | 经办指定另一名具备资格的责任成员 |
| `POST /admin/v1/enterprise-personnel-followup/close` | [PersonnelFollowupClose](#msg-personnelfollowupclose) | [PersonnelFollowupReceipt](#msg-personnelfollowupreceipt) | 责任人办结本人无下游的人工事项 |
| `POST /admin/v1/enterprise-personnel-followup/correct` | [PersonnelFollowupCorrect](#msg-personnelfollowupcorrect) | [PersonnelFollowupReceipt](#msg-personnelfollowupreceipt) | 对最新前件追加更正，返回新事项和前件引用 |
| `POST /admin/v1/enterprise-personnel-followup/note` | [PersonnelFollowupNoteRequest](#msg-personnelfollowupnoterequest) | [PersonnelFollowupReceipt](#msg-personnelfollowupreceipt) | 追加纯说明，不升版或触发投递 |
| `POST /admin/v1/enterprise-personnel-followup/manual` | [PersonnelFollowupManualCheck](#msg-personnelfollowupmanualcheck) | [PersonnelFollowupDeliveryReceipt](#msg-personnelfollowupdeliveryreceipt) | 已有尝试且无有效租约时转人工，未领取返回 409 |
| `POST /admin/v1/enterprise-personnel-followup/result` | [PersonnelFollowupDeliveryResult](#msg-personnelfollowupdeliveryresult) | [PersonnelFollowupDeliveryReceipt](#msg-personnelfollowupdeliveryreceipt) | 核对原指令和回执后记录结果。未知或未收到只追加核对证据 |

<a id="flow-8"></a>

## 关联读取与旧模式对照

下列为第 4～6 批联验场景用到的关联读取和旧模式对照。新版导入、启用与导出见[逐口实测](#http-0070)。

| 操作 | 请求 | 200 响应 | 调用条件和结果 |
| --- | --- | --- | --- |
| `POST /admin/v1/enterprise-personnel/roster/list` | [PersonnelRosterQuery](#msg-personnelrosterquery) | [PersonnelRosterReply](#msg-personnelrosterreply) | 只回查名册的预留和待核状态 |
| `POST /admin/v1/enterprise-personnel-daily/list` | [DailyRosterRequest](#msg-dailyrosterrequest) | [DailyRosterReply](#msg-dailyrosterreply) | 仅用于按业务日查找已更正人员 |
| `POST /admin/v1/enterprise-personnel-daily/detail` | [DailyRosterRequest](#msg-dailyrosterrequest) | [DailyRosterReply](#msg-dailyrosterreply) | 按快照与条目回读更正结果，证件号码、卡号和工资只给 `masked` |
| `POST /admin/v1/enterprise-personnel-daily/reveal` | [DailyRevealRequest](#msg-dailyrevealrequest) | [DailyRevealReply](#msg-dailyrevealreply) | 按详情的同一定位查看一项完整内容，先留记录再返回 |
| `POST /admin/v1/enterprise-org/apply` | [OrgApplication](#msg-orgapplication) | [DirectoryReceipt](#msg-directoryreceipt) | 复用组织发布，编制占用冲突返回 409 |
| `POST /admin/v1/enterprise-personnel/drafts/create` | [PersonnelDraftRequest](#msg-personneldraftrequest) | [PersonnelDraftReply](#msg-personneldraftreply) | 旧模式准备存量稿，新入职不从此处起单 |
| `POST /admin/v1/enterprise-personnel/match` | [PersonnelMatchRequest](#msg-personnelmatchrequest) | [PersonnelMatchReply](#msg-personnelmatchreply) | 旧模式按来源匹配。新模式有权调用也返回 409 |
| `POST /admin/v1/enterprise-personnel/pending` | [PersonnelMatchRequest](#msg-personnelmatchrequest) | [PersonnelMatchReply](#msg-personnelmatchreply) | 旧模式回查待核状态。新模式改用同名任务 |

<a id="flow-9"></a>

## 入职草稿、选岗与用工安排

发起入职不要求预先备好登记号：登记号由系统在新建草稿或直接发单时分配。以下均为选账后的 POST，路径前加 `/admin/v1/enterprise-personnel/`。编号和版本传十进制文本，既有目录键及外部登记键保留原值。日期按 YYYY-MM-DD，金额用十进制文本。

| 操作 | 请求 | 200 响应 | 调用条件和结果 |
| --- | --- | --- | --- |
| `POST /admin/v1/enterprise-personnel/drafts/login` | [EntryLoginQuery](#msg-entryloginquery) | [EntryLoginResult](#msg-entryloginresult) | 登录名预查，需该门店入职办理权，每个服务实例每账号每分钟 30 次。`state` 为 NONE、EXISTING、DISABLED 或 TAKEN |
| `POST /admin/v1/enterprise-personnel/drafts/posts` | [EntryPostQuery](#msg-entrypostquery) | [EntryPostPage](#msg-entrypostpage) | 选岗资料，入职和异动共用。默认第 1 页 20 条，最多 100 条 |
| `POST /admin/v1/enterprise-personnel/drafts/entry/create` | [EntryPageDraftRequest](#msg-entrypagedraftrequest) | [EntryPageDraftReply](#msg-entrypagedraftreply) | 新建待发起入职草稿，最少传 `content.terms.company` 和 `content.terms.store` |
| `POST /admin/v1/enterprise-personnel/drafts/entry/save` | [EntryPageDraftRequest](#msg-entrypagedraftrequest) | [EntryPageDraftReply](#msg-entrypagedraftreply) | 同公司同店整稿替换，版本推进。旧版写入返回 409，`message` 提示重新核对，并附最新授权正文和定位 |
| `POST /admin/v1/enterprise-personnel/drafts/entry/read` | [EntryPageDraftRequest](#msg-entrypagedraftrequest) | [EntryPageDraftReply](#msg-entrypagedraftreply) | 只传 `target`，可用旧版本读取最新稿 |
| `POST /admin/v1/enterprise-personnel/drafts/arrange` | [EntryArrangementChange](#msg-entryarrangementchange) | [EntryArrangementResult](#msg-entryarrangementresult) | 修改已发起单据的用工安排，仅 FILL、VERIFY、RETURNED 可改 |
| `POST /admin/v1/enterprise-personnel/drafts/revision/save` | [PageRevisionRequest](#msg-pagerevisionrequest) | [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 保存退回或撤回后的异动、离职新修订，状态 DRAFT |
| `POST /admin/v1/enterprise-personnel/drafts/revision/void` | [PageRevisionRequest](#msg-pagerevisionrequest) | [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 丢弃未提交的当前修订，状态 VOID |

**登录名预查和选岗**。`drafts/login` 的返回 `state`：NONE 无账号，EXISTING 已有，DISABLED 停用，TAKEN 被占用。只有本账套本门店经办本人已核登记、成员和绑定吻合才区分已有和停用，缺少核实依据按占用提示，不显示他人资料。单独发起传 `store、login、company、name`，只有绑定唯一且同一经办的未用登记正文和范围都吻合时，才附 `registration` 供发单选定已有账号。旧版传登记号查四态的回包不变。

到岗查验的 `purpose=ARRIVAL` 和证件取件按执行授权回避员工本人，兼具查验资格的经办 HR 可查验，银行卡不随查验返回。

**已有档案返聘**。`drafts/login` 在公司、门店、登录名、姓名之外加已离职名册的 `rehireEmploymentNo`。获权并核实原档时给 `eligibleFrom`（原工作截止后的首日）与 `binding`，`REUSE` 表示沿用唯一有效绑定（`EXISTING` 或 `DISABLED`），`CREATE` 表示从未绑定且登录可用（`NONE`）。凭据不足仅给 `TAKEN`。预查不分配 `registration`，新稿在 `content` 和发单请求均传原 `rehireEmploymentNo`，直接发单可省登记号。历史证件、卡到期和复制资格由发单事务按原工作和当前范围判断，不向经办预查返回历史资料。

`drafts/posts` 传 `scopesOnly=true` 和可选的 `day`（默认账套当日），仅返回获权的 `scopes[]` 公司门店对。常规查询以 `organizationPath` 展示组织中文路径，以 `managers[].key` 对照 suggested 和 candidates，按岗位区分任职。`drafts/posts` 常规返回 `page, pageSize, total, items, groups`。岗位项含 position、store、department、worksite 与对应的 Name，limit/used/held/free、canExempt，上级岗位人员键 suggested、唯一建议 supervisor 和多名须选的 chooseSupervisor，以及授权手选的 candidates。groups 含 group、name、unit、currency 和异动工资政策键 policyKey，不含金额。无权字段省略，余额仅供参考，提交时重算。

**存草稿和发起**。同一经办同一请求号及内容可补收原回执，发单后重发原建稿不会重新开稿。代录上传同号各阶段保持同一目标版本、填写代次、槽位、格式和文件摘要，归单重发只返回原定位。草稿由当前经办人在有入职办理权的门店操作，正文只含获权字段，姓名、登录名和工资等一起加密，保存不开户、不占编制、不登记在办。`content` 可传 `login`、`name`、`mode`、`proxyKind`、`proxyDetail`、`terms`，与正式发单字段同义，缺项省略。返回的 `target` 含 `origin=PAGE`、`objectId` 门店号、`sourceKey` 登记号、`sourceVersion` 原单号及 `revisionId`、`revisionNo`、`expectedVersion`，各编号和版本均为十进制文本，目录编码按原值。写入同号同内容重放，异义或阶段已变返回 409。正式发单把 `target` 原样放入[发单](#flow-1)的 `draft`，带原 `registration`，按完整安排、账号、确认和新请求号提交；开户后进入 FILL，失败仍可修改原稿。旧 CreatePersonnelDraft、SavePersonnelDraft 保持停用。删除草稿沿用 `drafts/void`，见[存量批次、草稿与回查](#ops-13)，删除后资料按原单作废计期，已发起的只能取消。待发起或已作废的登记号不可从 `drafts/issue` 省略草稿定位另开一单，待发起、已作废草稿不进入审批待办。两个窗口持同一版保存时只接受一次，另一窗口收到 409 与当前获权内容。字段权限变化后，原有无权字段不能通过省略来清空。

**修改用工安排**。`drafts/arrange` 的 `target` 为原单、当前修订、办理版本和填写代，`terms` 同发单的完整安排，原经办与接手人以当前指派为准，修改时重核两个门店和资料权限。批量导入的单可以没有上级，页面仍给出上级供选定，送审前须补选。仅同公司内可改，跨公司返回 409 `PER_ENTRY_COMPANY_CHANGE`，提示“换公司请取消本单后重新发起”。选错公司须取消原单，按新公司重新发起，员工重新填写资料。员工可见内容有变时，已提交的转 SUPPLEMENT，本人重读 `my-entry/read`，按 `confirm.arrangement` 的十进制版本在 `my-entry/declare` 重新确认。代录时经办通过核验读取的 `checked.arrangement` 提交 `proxy/save` 重新签送，由本人再次确认。变更日期只重核证件有效期。待补交、在审或已批返回 409，旧核验和旧安排保留历史。

**退回后改稿**。`drafts/revision/save` 的目标字段 `caseId`、`revisionId`、`revisionNo`、`expectedVersion` 都是十进制文本，最后一项取当前修订回执的 `version`。只处理当前经办有权提交的正式异动和离职申请：另选一个完整建单请求放入 `move`、`assignment`、`assignmentEnd`、`relation` 或 `exit`，内层带新 `requestId`，内层 `expectedVersion` 是工作版本，内层日期按 YYYY-MM-DD，工资为十进制文本。返回原单号、修订号、代次、新版本和 DRAFT。退回或撤回后，取自动生成的新修订改稿。保存后按原[审批](#flow-5)的 `approvals/preview`、`approvals/change` 提交 SUBMIT，使用新版本和新的提交请求号，从第一步开始。不能换工作、原门店或异动类型，原单的账号、参与人和权限由服务端核对。`drafts/revision/void` 只带目标字段、`requestId` 和 `confirm=true`，不带建单内容，仅丢弃未提交的当前稿，保留旧修订、审批意见和办理记录。

格式不符 400 `PER_INVALID`，越权 403 `PER_FORBIDDEN`，不可见 404 `PER_NOT_FOUND`，状态变化、版本过期或同号异义 409 `PER_CONFLICT`，请重新核对当前单据。限流 429 `PER_BUSY`，请稍后再试。

<a id="errors"></a>

## 录入在职员工（图 35）

六项操作都使用 POST，前缀为 `/admin/v1/enterprise-personnel-opening/`。按当前选账与门店授权办理。下方逐口表中的 `rule-ENTRY` 是拒绝探针，成功办理使用已双签的 HISTORY 模板键。

1. `template` 传 `objectId`、`templateKey` 和 `requestId`，把 `content` 按 Base64 解码成 XLSX。保留表头和文本工号，每人每家公司各填一行。同一文件可包含多个门店，同一人的不同公司行也可分属不同门店。模板与企业永久号配置取受理门店，各行使用实际门店的启用日、岗位、工资组和编制。原号补缺时，模板中的身份证与居民身份证可匹配入职时已核实的居民身份证，护照等其他证件仍按类型区分。
2. `preview` 附上填写后的 `content`。文件不超过 20 MiB（20,971,520 字节），最多 10,000 行，超出时分别返回 413 `PER_FILE_TOO_LARGE` 和 400。只有 `preview` 和 `submit` 能带整份文件，其余字段和其他操作仍按普通请求的 64 KiB。按人展示 `total`、`eligible`、`invalid`。按原表行号展示 `issues[].row/name/problem/fix`，没有姓名权限时省略姓名。某一格写错只影响那一行，其他人照常检查。证件类型可填居民身份证（也可写身份证）、护照或其他，写成别的会指出这一列和能填的内容。证件号码与入职填写用同一份规则：居民身份证核对 18 位、出生日期和校验码，末位小写 x 按大写保存；护照和其他证件 1 至 64 位，不接受带星号或圆点的号码。这份规则只用于新交的名单，已受理的名单按受理时的规则办完。不能解析的文件返回 400。能解析但无人可送时返回 `INVALID`，有可送人组时为 `ELIGIBLE`。预检不占编制。逐店核验提交权，无权行只提示核对模板公司和门店提交权限，整个人组不可送核。
3. 点击送核后，对每个 `eligibleRows` 返回的首行各调一次 `submit`，沿用原请求、文件和预检 `snapshot`，增加数值 `firstRow`。单人文件仍可省略首行。每次提交都会重新核对整份文件，几千人的名单按门店分成几份更快。每次受理整个人的全部公司行，返回 `PENDING`、十进制文本 `groupId` 和该人组的 `snapshot`。响应未明时原样重试。取消预检不发请求。
4. 我的待办调用 `list`，传 `objectId`、`page`、`size`。每批的 `items[]` 含 `title`、`submitter`、`submittedAt`（RFC3339）、`people` 和不透明的 `batchKey`。按本账套当前可核对人员计数，须对该人的全部公司行及现职范围都有核对权。缺任一门店就整人隐藏，不计人数、不以文件同名提示其存在。直接读取无权批次、核对无权人组或撤权后重放跨店受理回执均返回 403。提交人、本人及需回避的同名候选不可核对。打开批次调用 `detail`，另传 `batchKey`。两页各自从 1 起，默认 20，最多 100，翻页带各自返回的 `version`，第一页省略空版本。`total` 分别为批次数和人数。
5. `detail.items[]` 含 `groupId`、`snapshot`、`sameName` 及各公司 `rows[].fields`。键为 `name`、`staffNo`、`identity.number`、`company`、`store`、`position`、`relation`、`date`（YYYY-MM-DD）、`status`、`balance`（是否占用）、`exemptReason`。公司和店岗另有 `companyName/storeName/positionName`。按资料矩阵裁剪，原件在待核期内受控解封，每次查阅留痕。核对页逐项按经办列返回开户银行 `bank.name` 和卡号 `bank.number`，无权项省略，不返回工资和原文件。按入职模板接受全职、兼职工、实习和劳务。试用结束日早于启用日可填正式，启用日仍在试用须填试用期。只有劳务可选不占用，必须写明原因，预检和生效均不扣编制。其他人须选占用且原因留空。
6. 核实同名候选后，每人调用一次 `review`。传 `objectId`、新 `requestId`、人组的 `groupId` 和 `snapshot`。无误传 `decision=PASS`，成功为 `APPLIED`。有问题传 `decision=RETURN` 并写 1～500 字的 `returnReason`，成功为 `RETURNED`。原提交人用 `returned=true` 查询 `list` 和 `detail`，按公司和工号定位退回行并读取原因。退回后原件用途终止，不再解封。改好源表后换请求号重新预检、送核。

400 `PER_INVALID` 请检查模板、页长、首行及退回原因。403 `PER_FORBIDDEN` 请换有完整权限且无需回避的 HR。409 `PER_CONFLICT` 请回第一页或重做预检。413 `PER_FILE_TOO_LARGE` 请把名单拆成几份。429 `PER_BUSY` 说明有别的名单正在办，按 `Retry-After` 稍后原样重试。超过 64 KiB 的请求一次只办一份，后来的最多排队 5 秒。503 `PER_UNAVAILABLE` 请稍后重试，提交和核对保留原请求号。

## 错误处理

按 HTTP 状态与 `reason` 分支，优先展示服务端可显示的 `message`。下表列人员接口常见文案，同一原因可按业务条件细分。平台登录和组织发布分别按[平台](PLAT-api-and-sequence.md)与[组织](ORG-api-and-sequence.md)契约处理。

| HTTP 和原因 | 文案示例 | 处理 |
| --- | --- | --- |
| 400 `CODEC` | 正文无法解码 | 检查 JSON、数组和消息类型。损坏的 POST 正文会先于会话校验被拒绝 |
| 400 `PER_INVALID` | 请检查请求参数 | 核对必填项、字段掩码、声明、证明与说明 |
| 401 `SESSION_INVALID` | 请重新登录 | 仅清除对应失效会话，重新核实身份 |
| 403 `PER_FORBIDDEN` | 当前账套无此权限 | 停止展示原件和失权数据，用户管理员重新核实授权 |
| 408 `REQUEST_TIMEOUT` | 网络太慢，内容没有收完。请换个网络再试 | 本次没有办理，也没有保存照片，可以直接重试 |
| 404 `PER_NOT_FOUND` | 未找到可访问记录 | 回到获准列表，不能据此推断对象存在 |
| 409 `PER_CONFLICT` | 状态已变化，请重新核对 | 单据已被别人先办或换了版本，本次没有写入。刷新依据、原件或单据版本。发单冲突仅按权限提示原单。员工在本人送交的待核对名单里时，提示等核对有结果后再发起，别人送交的不说明。档案合拆和已离职更正遇在办单时，按原账套工作台权限提示单号、日期和先核对原单。看不到原单时只提示“请联系有权限的 HR 办理” |
| 409 `PER_NUMBER_UNCHANGED` | 新号码和现在用的一样，不用更换。请核对后重新填写。 | 保留已填内容，改了号码才能再提交。见[新旧号码相同](PER-profile-material.md#same-number) |
| 409 `PER_ENTRY_OWNER_LAPSED` | 原经办人的入职办理授权已过期或被收回，请联系系统管理员续上后再办理。 | 确认到岗或登记未到岗时，原经办人仍在职但办理授权不在有效期或范围内。请系统管理员给原经办人续上授权，再重新办理。接手不能代替。不返回原经办人是谁，也不返回授权期限。换绑、停用等其他情况仍是 `PER_CONFLICT` |
| 409 `PER_LOGIN_CONFLICT` | 登录名重复或账号状态已变化，请更换登录名后重试 | 先核实登记与原账号归属 |
| 409 `PER_ENTRY_COMPANY_CHANGE` | 换公司请取消本单后重新发起 | 已发起的入职单只在同公司内修改用工安排。选错公司先取消原单，再按新公司重新发起 |
| 409 `PER_LEGACY_DISABLED` | 旧入口已停用，请使用新流程。已受理请求可按原请求号回查。 | 改用发单和派发的核实任务 |
| 413 `PER_FILE_TOO_LARGE` | 可能只有原因码 | 检查文件和分块上限 |
| 429 `PER_BUSY` | 请求较多，请稍后重试 | 若有 Retry-After 则按指示等待 |
| 503 `PER_UNAVAILABLE` | 人员服务暂不可用 | 只用于数据库繁忙、断线或依赖缺失，不表示有人先办。先查原指令，避免重复开户、发单或投递 |

<a id="http-0070"></a>

## 150 个操作与实测请求

本表只列人事前缀下的操作。`GET /admin/v1/hcm/my-profile` 不在此前缀，见[开户、激活与会话](#flow-1)，由 `TestPERSelf0003*` 核对。

[本人入口与账号](#ops-1) · [发单、归属与原号](#ops-2) · [核验与代录](#ops-3) · [到岗与改期](#ops-4) · [逐日交接](#ops-5) · [共用资料和换卡](#ops-6) · [档案合拆](#ops-7) · [异动与离职](#ops-8) · [审批动作与规则](#ops-9) · [名册、工作和文件](#ops-10) · [办理人与字段矩阵](#ops-11) · [新员工导入与名单启用](#ops-12) · [存量批次、草稿与回查](#ops-13) · [切换后停用的 17 个操作](#ops-14) · [单据列表、工作台与审批对照](#ops-15) · [入职草稿、选岗与用工安排](#ops-16)

每行可按生成客户端的方法名检索。点消息名查看请求和成功响应的全部字段。办理条件还须满足当前企业、账套、对象、字段、期限和流程步骤。除明确列出的掩码外，不给其他命令追加 `mask` 或 `updateMask`。

**示例用于复验权限边界。** 使用已绑定、已选账、只有普通业务权限的合成成员。文件片段、编号、证明和快照为占位样本，不能用于成功提交。最后一列是这一身份的结果，撤销临时名册权后以原会话连送两次得到相同状态与原因。成功办理按上方流程和[主契约](PER-api-and-sequence.md)使用服务返回的真值。

0070 批次未登录的 133 个会话操作均为 401 `SESSION_INVALID`。公开设密以空请求验 400。损坏的 POST 正文为 400 `CODEC`。普通样本得到 87 个 403、25 个 404、16 个 409、5 个 200 空集合和 1 个 400。其后补入的 12 口不在该批次，实测列写各组所列测试已断言的拒绝结果。409 表示该样本前置不成立，不能据此判定有无操作权。具体恢复见[错误处理](#errors)。

复验用 [0070 运行脚本](../../../plans/756044/handover/per-0070-http.sh) 和 [0070 分组结果](../../../plans/756044/tasks/0070-756044-task.md)。以下按组列出相关用例。名称仅用于查找证据，各业务用例的运行批次以任务卡为准。

<a id="ops-1"></a>

### 本人入口与账号

TestPER0024ActivationIssueReplayChecks、TestPER0066Modes。

| 方法 | 路径与动词 | 请求 → 成功响应 | 办理条件与掩码 | 合成请求 | 实测 |
| --- | --- | --- | --- | --- | --- |
| `IssueActivation` | `/admin/v1/enterprise-personnel-activation/issue` POST | [ActivationIssueRequest](#msg-activationissuerequest) → [ActivationIssueReply](#msg-activationissuereply) | 用户管理员，目标账号管理权，账号在本人查看范围内 | `{"userId":1,"requestId":"1"}` | 403 `PER_FORBIDDEN` |
| `ReadActivationResult` | `/admin/v1/enterprise-personnel-activation/result` POST | [ActivationResultRequest](#msg-activationresultrequest) → [ActivationResultReply](#msg-activationresultreply) | 用户管理员，账号在本人查看范围内 | `{"userId":1}` | 403 `PER_FORBIDDEN` |
| `ConsumeActivation` | `/admin/v1/personnel-activation/consume` POST | [ActivationConsumeRequest](#msg-activationconsumerequest) → [ActivationConsumeReply](#msg-activationconsumereply) | 公开入口，需单次凭据，空参数拒绝 | `{}` | 400 `PER_INVALID` |
| `ListMyEntries` | `/admin/v1/enterprise-personnel-entry/list` POST | [MyEntriesQuery](#msg-myentriesquery) → [MyEntriesReply](#msg-myentriesreply) | 本人登录，只列本人登记 | `{"page":1,"pageSize":1}` | 200 空集合 |
| `ReadMyEntryStatus` | `/admin/v1/enterprise-personnel-entry/status` POST | [MyEntryQuery](#msg-myentryquery) → [MyEntryStatus](#msg-myentrystatus) | 本人登录，原单归属一致 | `{"caseId":"1"}` | 404 `PER_NOT_FOUND` |
| `ReadMyEntry` | `/admin/v1/my-entry/read` POST | [MyEntryViewQuery](#msg-myentryviewquery) → [MyEntryView](#msg-myentryview) | 本人可见的当前登记 | `{"caseId":"1"}` | 404 `PER_NOT_FOUND` |
| `SaveMyEntry` | `/admin/v1/my-entry/save` POST | [MyEntryChange](#msg-myentrychange) → [MyEntryReceipt](#msg-myentryreceipt) | 本人可填阶段，mask 为字段名数组 | `{"caseId":"1","epoch":"1","mask":["name"],"requestId":"self-probe","revision":"1","values":{"name":"合成姓名"},"version":"1"}` | 404 `PER_NOT_FOUND` |
| `DeclareMyEntry` | `/admin/v1/my-entry/declare` POST | [MyEntryChange](#msg-myentrychange) → [MyEntryReceipt](#msg-myentryreceipt) | 本人可提交阶段，核实声明 | `{"caseId":"1","epoch":"1","requestId":"self-probe","revision":"1","truth":true,"version":"1"}` | 404 `PER_NOT_FOUND` |
| `UploadMyEntryPhoto` | `/admin/v1/my-entry/photo` POST | [MyEntryUpload](#msg-myentryupload) → [MyEntryUploadReply](#msg-myentryuploadreply) | 本人可填阶段，当前材料类别 | `{"caseId":"1","category":"ID_BOTH","digest":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","edition":"1","epoch":"1","extension":"png","phase":"BEGIN","requestId":"self-probe","revision":"1","sequence":1,"size":"1","version":"1"}` | 404 `PER_NOT_FOUND` |
| `AnswerMyEntry` | `/admin/v1/my-entry/answer` POST | [MyEntryAnswer](#msg-myentryanswer) → [MyEntryAnswerReply](#msg-myentryanswerreply) | 本人待答复的当前修订 | `{"action":"CONFIRM","caseId":"1","epoch":"1","requestId":"self-probe","revision":"1","version":"1"}` | 404 `PER_NOT_FOUND` |

<a id="ops-2"></a>

### 发单、归属与原号

第 4～6 批联合验收，TestPER0028ReviewerRevokedHTTP。

| 方法 | 路径与动词 | 请求 → 成功响应 | 办理条件与掩码 | 合成请求 | 实测 |
| --- | --- | --- | --- | --- | --- |
| `IssuePersonnelEntry` | `/admin/v1/enterprise-personnel/drafts/issue` POST | [PersonnelIssueRequest](#msg-personnelissuerequest) → [PersonnelIssueReply](#msg-personnelissuereply) | 获权入职经办，直接发起可省略 registration，由服务端按请求号分配十进制登记号，带号仍复核原登记和用工范围 | `{"registration":"reg-test","login":"applicant","name":"合成员工","mode":"SELF","requestId":"issue-test","confirmed":true,"terms":{"company":"co1","store":"4001","position":"post1","start":"2026-01-01","employment":"FULL_TIME","noProbation":true,"payGroup":"pay2","amount":"6300","seat":"COUNT"}}` | 403 `PER_FORBIDDEN` |
| `HandleEntryOwnership` | `/admin/v1/enterprise-personnel/drafts/ownership` POST | [EntryOwnershipRequest](#msg-entryownershiprequest) → [EntryOwnershipReply](#msg-entryownershipreply) | 原单可见，交回与复核分人 | `{"action":"READ","caseId":"999999"}` | 403 `PER_FORBIDDEN` |
| `PrepareOldStaff` | `/admin/v1/enterprise-personnel/old-staff/prepare` POST | [OldStaffPreparation](#msg-oldstaffpreparation) → [OldStaffReply](#msg-oldstaffreply) | 返聘经办，原公司与原店范围 | `{"issue":{"registration":"reg-test","login":"applicant","name":"合成员工","mode":"SELF","requestId":"issue-test","confirmed":true,"terms":{"company":"co1","store":"4001","position":"post1","start":"2026-01-01","employment":"FULL_TIME","noProbation":true,"payGroup":"pay2","amount":"6300","seat":"COUNT"}},"company":"co1","store":"4001","formerName":"合成员工","number":"0009","from":"2021-01-01","until":"2022-01-01","note":"核对本人原件","requestId":"old-test","extension":"png","size":"1","digest":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}` | 403 `PER_FORBIDDEN` |
| `UploadOldStaff` | `/admin/v1/enterprise-personnel/old-staff/upload` POST | [OldStaffUpload](#msg-oldstaffupload) → [OldStaffReply](#msg-oldstaffreply) | 原号证明经办，当前修订和版次 | `{"revisionId":"999999","expectedVersion":"1","phase":"BEGIN"}` | 409 `PER_CONFLICT` |
| `ListOldStaff` | `/admin/v1/enterprise-personnel/old-staff/tasks` POST | [OldStaffQuery](#msg-oldstaffquery) → [OldStaffPage](#msg-oldstaffpage) | 原号待核任务范围 | `{"page":1,"pageSize":20}` | 200 空集合 |
| `ViewOldStaff` | `/admin/v1/enterprise-personnel/old-staff/view` POST | [OldStaffView](#msg-oldstaffview) → [OldStaffReply](#msg-oldstaffreply) | 当前核对人，原件查阅权 | `{"revisionId":"999999","expectedVersion":"1"}` | 409 `PER_CONFLICT` |
| `ShowOldStaff` | `/admin/v1/enterprise-personnel/old-staff/shown` POST | [OldStaffView](#msg-oldstaffview) → [OldStaffReply](#msg-oldstaffreply) | 同一核对人，须回传查看回执 | `{"revisionId":"999999","expectedVersion":"1","readKey":"read-test"}` | 409 `PER_CONFLICT` |
| `DecideOldStaff` | `/admin/v1/enterprise-personnel/old-staff/decide` POST | [OldStaffDecision](#msg-oldstaffdecision) → [OldStaffReply](#msg-oldstaffreply) | 独立核对人，当前版本 | `{"revisionId":"999999","expectedVersion":"1","requestId":"decide-test","decision":"RETURN"}` | 409 `PER_CONFLICT` |
| `ListNameTasks` | `/admin/v1/enterprise-personnel/names/tasks` POST | [NameTaskQuery](#msg-nametaskquery) → [NameTaskPage](#msg-nametaskpage) | 只列派给本人的同名任务 | `{}` | 200 空集合 |
| `GetNameTask` | `/admin/v1/enterprise-personnel/names/task` POST | [NameTaskQuery](#msg-nametaskquery) → [NameTask](#msg-nametask) | 派给本人的任务 | `{"reviewId":"999999"}` | 403 `PER_FORBIDDEN` |
| `ReadNameOriginal` | `/admin/v1/enterprise-personnel/names/original` POST | [NameOriginalQuery](#msg-nameoriginalquery) → [NameOriginal](#msg-nameoriginal) | 获派核对人，有原件查看权 | `{"reviewId":"999999","candidateId":"1","assetId":"1"}` | 403 `PER_FORBIDDEN` |
| `DecideNameTask` | `/admin/v1/enterprise-personnel/names/decide` POST | [NameDecision](#msg-namedecision) → [NameDecisionReply](#msg-namedecisionreply) | 获派核对人，最新核对代次 | `{"reviewId":"999999","candidateId":"1","expected":"1","generation":1,"verdict":"DIFFERENT","reason":"当面核对确属异人","requestId":"name-test"}` | 403 `PER_FORBIDDEN` |
| `ReissueEntry` | `/admin/v1/enterprise-personnel-reissue/reopen` POST | [EntryReissueRequest](#msg-entryreissuerequest) → [EntryReissueReply](#msg-entryreissuereply) | 原单已终止且允许重开，入职经办 | `{"caseId":"999999","endVersion":"1","requestId":"verify-1"}` | 403 `PER_FORBIDDEN` |

<a id="ops-3"></a>

### 核验与代录

第 4～6 批联合验收，0035～0037。

| 方法 | 路径与动词 | 请求 → 成功响应 | 办理条件与掩码 | 合成请求 | 实测 |
| --- | --- | --- | --- | --- | --- |
| `ReadEntryVerification` | `/admin/v1/enterprise-personnel-verify/read` POST | [EntryVerifyReadRequest](#msg-entryverifyreadrequest) → [EntryVerificationView](#msg-entryverificationview) | 原单核验或审批人，按用途过滤 | `{"caseId":"999999"}` | 403 `PER_FORBIDDEN` |
| `ResolveEntryDispute` | `/admin/v1/enterprise-personnel-verify/dispute/resolve` POST | [EntryDisputeResolveRequest](#msg-entrydisputeresolverequest) → [EntryVerifyReceipt](#msg-entryverifyreceipt) | 核验经办，当前异议和修订 | `{"target":{"caseId":"999999","revisionId":"1","version":"1","fillEpoch":"1"},"requestId":"verify-1","reason":"合成核对"}` | 403 `PER_FORBIDDEN` |
| `VerifyEntryItem` | `/admin/v1/enterprise-personnel-verify/item/verify` POST | [EntryItemVerifyRequest](#msg-entryitemverifyrequest) → [EntryVerifyReceipt](#msg-entryverifyreceipt) | 核验人，逐项核对版次和查看凭据 | `{"target":{"caseId":"999999","revisionId":"1","version":"1","fillEpoch":"1"},"requestId":"verify-1","item":"name","generation":1,"verified":true,"readKey":"synthetic-view-0001","pass":true}` | 403 `PER_FORBIDDEN` |
| `ViewEntryMaterial` | `/admin/v1/enterprise-personnel-verify/material/view` POST | [EntryMaterialViewRequest](#msg-entrymaterialviewrequest) → [EntryMaterialBody](#msg-entrymaterialbody) | 当前核验人，有核验原件权 | `{"caseId":"999999","assetId":"1","edition":"1"}` | 403 `PER_FORBIDDEN` |
| `AckEntryMaterialView` | `/admin/v1/enterprise-personnel-verify/material/shown` POST | [EntryMaterialViewAck](#msg-entrymaterialviewack) → [Empty](#msg-empty) | 原查看人，完整展示后回传 readKey | `{"caseId":"999999","assetId":"1","edition":"1","readKey":"synthetic-view-0001"}` | 403 `PER_FORBIDDEN` |
| `ViewApprovalOriginal` | `/admin/v1/enterprise-personnel-verify/original/view` POST | [ApprovalOriginalViewRequest](#msg-approvaloriginalviewrequest) → [EntryMaterialBody](#msg-entrymaterialbody) | 本审批步骤有原件查看权 | `{"caseId":"999999","assetId":"1","edition":"1"}` | 403 `PER_FORBIDDEN` |
| `AckApprovalOriginal` | `/admin/v1/enterprise-personnel-verify/original/shown` POST | [ApprovalOriginalViewAck](#msg-approvaloriginalviewack) → [Empty](#msg-empty) | 审批原查看人，展示后回传 readKey | `{"caseId":"999999","assetId":"1","edition":"1","readKey":"synthetic-view-0001"}` | 403 `PER_FORBIDDEN` |
| `SwitchEntryProxy` | `/admin/v1/enterprise-personnel-verify/proxy/switch` POST | [EntryProxySwitchRequest](#msg-entryproxyswitchrequest) → [EntryVerifyReceipt](#msg-entryverifyreceipt) | 允许切换代录的经办人 | `{"target":{"caseId":"999999","revisionId":"1","version":"1","fillEpoch":"1"},"requestId":"verify-1","proxy":true,"reason":{"kind":"OTHER","detail":"合成说明"}}` | 403 `PER_FORBIDDEN` |
| `SaveEntryProxy` | `/admin/v1/enterprise-personnel-verify/proxy/save` POST | [EntryProxySaveRequest](#msg-entryproxysaverequest) → [EntryVerifyReceipt](#msg-entryverifyreceipt) | 代录经办，updateMask 为字段名数组 | `{"target":{"caseId":"999999","revisionId":"1","version":"1","fillEpoch":"1"},"requestId":"verify-1","updateMask":["name"],"values":{"name":"合成姓名"}}` | 403 `PER_FORBIDDEN` |
| `UploadEntryProxyPhoto` | `/admin/v1/enterprise-personnel-verify/proxy/upload` POST | [EntryProxyUploadRequest](#msg-entryproxyuploadrequest) → [EntryProxyUploadReply](#msg-entryproxyuploadreply) | 代录经办，当前轮次与类别 | `{"target":{"caseId":"999999","revisionId":"1","version":"1","fillEpoch":"1"},"requestId":"verify-1","phase":"BEGIN","category":"ID_BOTH","sequence":1,"edition":"1","extension":"png","size":"1","digest":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}` | 403 `PER_FORBIDDEN` |
| `WitnessEntryProxy` | `/admin/v1/enterprise-personnel-verify/proxy/witness` POST | [EntryWitnessRequest](#msg-entrywitnessrequest) → [EntryVerifyReceipt](#msg-entryverifyreceipt) | 可看完整代录资料的当面核对人 | `{"target":{"caseId":"999999","revisionId":"1","version":"1","fillEpoch":"1"},"requestId":"verify-1","acknowledged":{"name":1},"loginReason":"合成当面核对","items":{"name":{"generation":1}}}` | 403 `PER_FORBIDDEN` |

<a id="ops-4"></a>

### 到岗与改期

TestPER0042ArrivalReplay、TestPER0041ExpiryRecheckHTTP。

| 方法 | 路径与动词 | 请求 → 成功响应 | 办理条件与掩码 | 合成请求 | 实测 |
| --- | --- | --- | --- | --- | --- |
| `ArrivalNotices` | `/admin/v1/enterprise-personnel-arrival/notices` POST | [PersonnelArrivalDetailRequest](#msg-personnelarrivaldetailrequest) → [PersonnelArrivalNoticeList](#msg-personnelarrivalnoticelist) | 当前接收人，只回可见提示 | `{"caseId":"999999"}` | 404 `PER_NOT_FOUND` |
| `ReadPersonnelArrival` | `/admin/v1/enterprise-personnel-arrival/detail` POST | [PersonnelArrivalDetailRequest](#msg-personnelarrivaldetailrequest) → [PersonnelArrivalDetailReply](#msg-personnelarrivaldetailreply) | 原单及到岗记录查看权 | `{"caseId":"999999"}` | 404 `PER_NOT_FOUND` |
| `InspectPersonnelArrival` | `/admin/v1/enterprise-personnel-arrival/inspect` POST | [PersonnelArrivalInspect](#msg-personnelarrivalinspect) → [PersonnelArrivalReceipt](#msg-personnelarrivalreceipt) | 获权亲验人，须本人和原件在场 | `{"caseId":"999999","arrivalId":"1","expectedVersion":"1","personSeen":true,"originalSeen":true,"match":true,"requestId":"verify-1","reason":"合成核对"}` | 404 `PER_NOT_FOUND` |
| `RecordPersonnelArrivalMessage` | `/admin/v1/enterprise-personnel-arrival/message` POST | [PersonnelArrivalMessage](#msg-personnelarrivalmessage) → [PersonnelArrivalReceipt](#msg-personnelarrivalreceipt) | 原单消息登记权，不代替亲验 | `{"caseId":"999999","expectedVersion":"1","sourceRef":"source-1","reportedDay":"2026-01-01","requestId":"verify-1"}` | 404 `PER_NOT_FOUND` |
| `RecordPersonnelArrivalObjection` | `/admin/v1/enterprise-personnel-arrival/objection` POST | [PersonnelArrivalObjection](#msg-personnelarrivalobjection) → [PersonnelArrivalReceipt](#msg-personnelarrivalreceipt) | 当前原单异议登记权 | `{"caseId":"999999","expectedVersion":"1","kind":"OBJECTION","reason":"合成核对","requestId":"verify-1"}` | 404 `PER_NOT_FOUND` |
| `ReportPersonnelArrival` | `/admin/v1/enterprise-personnel-arrival/report` POST | [PersonnelArrivalReport](#msg-personnelarrivalreport) → [PersonnelArrivalReceipt](#msg-personnelarrivalreceipt) | 到岗报告权，核实际日期及来源 | `{"caseId":"999999","expectedVersion":"1","actualDay":"2026-01-01","sourceRef":"source-1","requestId":"verify-1"}` | 404 `PER_NOT_FOUND` |
| `VerifyPersonnelArrival` | `/admin/v1/enterprise-personnel-arrival/verify` POST | [PersonnelArrivalVerify](#msg-personnelarrivalverify) → [PersonnelArrivalReceipt](#msg-personnelarrivalreceipt) | 获权核实人，当前到岗记录 | `{"caseId":"999999","arrivalId":"1","expectedVersion":"1","result":"VERIFY","reason":"合成核对","requestId":"verify-1"}` | 404 `PER_NOT_FOUND` |
| `ReadReschedule` | `/admin/v1/enterprise-personnel-reschedule/read` POST | [RescheduleReadRequest](#msg-reschedulereadrequest) → [RescheduleReadReply](#msg-reschedulereadreply) | 原单和原请求查阅权 | `{"caseId":"999999","requestId":"verify-1"}` | 409 `PER_CONFLICT` |
| `PreviewReschedule` | `/admin/v1/enterprise-personnel-reschedule/preview` POST | [ReschedulePreviewRequest](#msg-reschedulepreviewrequest) → [ReschedulePreviewReply](#msg-reschedulepreviewreply) | 改期经办，当前修订 | `{"caseId":"999999","revisionId":"1","day":"2026-01-01","requestId":"verify-1"}` | 409 `PER_CONFLICT` |
| `SubmitReschedule` | `/admin/v1/enterprise-personnel-reschedule/submit` POST | [RescheduleSubmitRequest](#msg-reschedulesubmitrequest) → [RescheduleSubmitReply](#msg-reschedulesubmitreply) | 改期经办，核对预览版与新日期 | `{"caseId":"999999","revisionId":"1","day":"2026-01-01","reason":"合成核对","requestId":"verify-1"}` | 409 `PER_CONFLICT` |
| `RecheckRescheduleExpiry` | `/admin/v1/enterprise-personnel-reschedule/expiry` POST | [RescheduleExpiryRequest](#msg-rescheduleexpiryrequest) → [RescheduleExpiryReply](#msg-rescheduleexpiryreply) | 核验 HR 先看原件，再按新日期复核 | `{"caseId":"999999","revisionId":"1","day":"2026-01-01","conclusion":"CURRENT","requestId":"verify-1"}` | 409 `PER_CONFLICT` |

<a id="ops-5"></a>

### 逐日交接

TestPER0038FollowupEntries、TestPER0051DailyChain。

| 方法 | 路径与动词 | 请求 → 成功响应 | 办理条件与掩码 | 合成请求 | 实测 |
| --- | --- | --- | --- | --- | --- |
| `ReadPersonnelFollowups` | `/admin/v1/enterprise-personnel-followup/detail` POST | [PersonnelFollowupQuery](#msg-personnelfollowupquery) → [PersonnelFollowupReply](#msg-personnelfollowupreply) | 原单及交接事项查看权 | `{"caseId":"999999"}` | 404 `PER_NOT_FOUND` |
| `ClosePersonnelFollowup` | `/admin/v1/enterprise-personnel-followup/close` POST | [PersonnelFollowupClose](#msg-personnelfollowupclose) → [PersonnelFollowupReceipt](#msg-personnelfollowupreceipt) | 当前责任人，最新事项版和证据 | `{"caseId":"999999","followupId":"1","expectedEdition":"1","expectedVersion":"1","proofRef":"proof-1","requestId":"verify-1"}` | 404 `PER_NOT_FOUND` |
| `CorrectPersonnelFollowup` | `/admin/v1/enterprise-personnel-followup/correct` POST | [PersonnelFollowupCorrect](#msg-personnelfollowupcorrect) → [PersonnelFollowupReceipt](#msg-personnelfollowupreceipt) | 获权更正人，原项与差异依据 | `{"caseId":"999999","followupId":"1","expectedEdition":"1","expectedVersion":"1","correctionKey":"correct-1","proofRef":"proof-1","differenceRef":"diff-1","requestId":"verify-1"}` | 404 `PER_NOT_FOUND` |
| `ManualCheckPersonnelFollowup` | `/admin/v1/enterprise-personnel-followup/manual` POST | [PersonnelFollowupManualCheck](#msg-personnelfollowupmanualcheck) → [PersonnelFollowupDeliveryReceipt](#msg-personnelfollowupdeliveryreceipt) | 人工核对权，原投递依据 | `{"caseId":"999999","followupId":"1","expectedVersion":"1","proofRef":"proof-1","requestId":"verify-1"}` | 404 `PER_NOT_FOUND` |
| `AddPersonnelFollowupNote` | `/admin/v1/enterprise-personnel-followup/note` POST | [PersonnelFollowupNoteRequest](#msg-personnelfollowupnoterequest) → [PersonnelFollowupReceipt](#msg-personnelfollowupreceipt) | 当前事项补记权，独立补记号 | `{"caseId":"999999","followupId":"1","expectedEdition":"1","expectedVersion":"1","noteKey":"note-1","proofRef":"proof-1","requestId":"verify-1"}` | 404 `PER_NOT_FOUND` |
| `ReassignPersonnelFollowup` | `/admin/v1/enterprise-personnel-followup/reassign` POST | [PersonnelFollowupReassign](#msg-personnelfollowupreassign) → [PersonnelFollowupReceipt](#msg-personnelfollowupreceipt) | 改派权和目标接手范围 | `{"caseId":"999999","followupId":"1","expectedEdition":"1","expectedVersion":"1","ownerMemberId":"1","proofRef":"proof-1","requestId":"verify-1"}` | 404 `PER_NOT_FOUND` |
| `RecordPersonnelFollowupDelivery` | `/admin/v1/enterprise-personnel-followup/result` POST | [PersonnelFollowupDeliveryResult](#msg-personnelfollowupdeliveryresult) → [PersonnelFollowupDeliveryReceipt](#msg-personnelfollowupdeliveryreceipt) | 人工结果登记权，不调用外部系统 | `{"caseId":"999999","followupId":"1","expectedVersion":"1","result":"ACCEPTED","receiptKey":"receipt-1","receiptRef":"ref-1","proofRef":"proof-1","requestId":"verify-1"}` | 404 `PER_NOT_FOUND` |

<a id="ops-6"></a>

### 共用资料和换卡

第 4～6 批联合验收，TestPER0027RevokedQueue。

| 方法 | 路径与动词 | 请求 → 成功响应 | 办理条件与掩码 | 合成请求 | 实测 |
| --- | --- | --- | --- | --- | --- |
| `ReadProfileCurrent` | `/admin/v1/enterprise-personnel-profile/current` POST | [ProfileCurrentRequest](#msg-profilecurrentrequest) → [ProfileCurrentReply](#msg-profilecurrentreply) | 在职共用资料查看权，按日过滤 | `{"personId":"999999","date":"2026-01-01"}` | 404 `PER_NOT_FOUND` |
| `ReadProfileBasis` | `/admin/v1/enterprise-personnel-profile/basis` POST | [ProfileBasisRequest](#msg-profilebasisrequest) → [ProfileBasisReply](#msg-profilebasisreply) | 原人员及目标字段更正权 | `{"personId":"999999","field":"PHONE"}` | 409 `PER_CONFLICT` |
| `ChangeProfileIdentity` | `/admin/v1/enterprise-personnel-profile/identity` POST | [ProfileIdentityRequest](#msg-profileidentityrequest) → [ProfileIdentityReply](#msg-profileidentityreply) | 姓名或证件更正权，独立审批 | `{"personId":"999999","requestId":"profile-1","basis":"basis-1","field":"NAME","value":"合成姓名","reason":"合成更正","proofId":"1","proofEdition":"1"}` | 409 `PER_CONFLICT` |
| `ChangeProfilePhone` | `/admin/v1/enterprise-personnel-profile/phone` POST | [ProfilePhoneRequest](#msg-profilephonerequest) → [ProfilePhoneReply](#msg-profilephonereply) | 手机号更正权，当前依据 | `{"personId":"999999","requestId":"profile-1","basis":"basis-1","region":"CN","phone":"13800000000","reason":"合成更正"}` | 409 `PER_CONFLICT` |
| `UploadProfileMaterial` | `/admin/v1/enterprise-personnel-profile/material` POST | [ProfileMaterialUpload](#msg-profilematerialupload) → [ProfileMaterialUploadReply](#msg-profilematerialuploadreply) | 本次更正的材料用途与上传权 | `{"personId":"999999","requestId":"profile-1","purpose":"CARD","category":"BANK_CARD","phase":"BEGIN","basis":"basis-1","sequence":1,"edition":"1","extension":"png","size":"1","digest":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}` | 409 `PER_CONFLICT` |
| `ReadCardBasis` | `/admin/v1/enterprise-personnel-profile/card/basis` POST | [CardBasisRequest](#msg-cardbasisrequest) → [CardBasisReply](#msg-cardbasisreply) | 换卡经办，原工作可见 | `{"personId":"999999"}` | 409 `PER_CONFLICT` |
| `SubmitCard` | `/admin/v1/enterprise-personnel-profile/card/submit` POST | [CardSubmitRequest](#msg-cardsubmitrequest) → [CardSubmitReply](#msg-cardsubmitreply) | 换卡经办，已上传当前版卡照 | `{"personId":"999999","requestId":"profile-1","basis":"basis-1","bank":"合成银行","number":"000000000001","holder":"合成员工","photoId":"1","photoEdition":"1","reason":"合成更正"}` | 409 `PER_CONFLICT` |
| `ListCardReviews` | `/admin/v1/enterprise-personnel-profile/card/reviews` POST | [CardReviewQuery](#msg-cardreviewquery) → [CardReviewListReply](#msg-cardreviewlistreply) | 只列当前可核对任务 | `{"personId":"999999"}` | 200 空集合 |
| `ReadCardPhoto` | `/admin/v1/enterprise-personnel-profile/card/photo` POST | [CardPhotoRequest](#msg-cardphotorequest) → [CardPhotoReply](#msg-cardphotoreply) | 独立核对人，本代卡照查看权 | `{"personId":"999999","reviewId":"1","generation":1}` | 403 `PER_FORBIDDEN` |
| `DisplayCardPhoto` | `/admin/v1/enterprise-personnel-profile/card/display` POST | [CardDisplayRequest](#msg-carddisplayrequest) → [CardDisplayReply](#msg-carddisplayreply) | 同一核对人，展示后确认 | `{"personId":"999999","reviewId":"1","generation":1,"viewKey":"view-1"}` | 403 `PER_FORBIDDEN` |
| `ReturnCard` | `/admin/v1/enterprise-personnel-profile/card/return` POST | [CardReturnRequest](#msg-cardreturnrequest) → [CardReturnReply](#msg-cardreturnreply) | 独立核对人，填写退回原因 | `{"personId":"999999","requestId":"profile-1","reviewId":"1","generation":1,"basis":"basis-1","reason":"合成更正"}` | 409 `PER_CONFLICT` |
| `ConfirmCard` | `/admin/v1/enterprise-personnel-profile/card/confirm` POST | [CardConfirmRequest](#msg-cardconfirmrequest) → [CardConfirmReply](#msg-cardconfirmreply) | 独立核对人，复核原件及当前依据 | `{"personId":"999999","requestId":"profile-1","reviewId":"1","generation":1,"basis":"basis-1","photoViewed":true}` | 409 `PER_CONFLICT` |

<a id="ops-7"></a>

### 档案合拆

第 4～6 批联合验收，0029。

| 方法 | 路径与动词 | 请求 → 成功响应 | 办理条件与掩码 | 合成请求 | 实测 |
| --- | --- | --- | --- | --- | --- |
| `OpenPersonnelRecordPair` | `/admin/v1/enterprise-personnel-records/open` POST | [RecordPairRequest](#msg-recordpairrequest) → [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 合拆经办，两边人员均在范围内 | `{"kind":"MERGE","fromNumber":"P0001","toNumber":"P0002","objectId":"a","reason":"合并核对","requestId":"record-1"}` | 403 `PER_FORBIDDEN` |
| `InspectPersonnelRecordPair` | `/admin/v1/enterprise-personnel-records/inspect` POST | [RecordPairTarget](#msg-recordpairtarget) → [RecordPairInventory](#msg-recordpairinventory) | 原合拆单据和当前修订可见 | `{"caseId":"999999","revisionId":"1"}` | 403 `PER_FORBIDDEN` |
| `ReadPersonnelRecordIdentity` | `/admin/v1/enterprise-personnel-records/identity` POST | [RecordPairTarget](#msg-recordpairtarget) → [RecordIdentityView](#msg-recordidentityview) | 获权核看人，按当前修订记查阅 | `{"caseId":"999999","revisionId":"1"}` | 403 `PER_FORBIDDEN` |
| `ReviewPersonnelRecordPair` | `/admin/v1/enterprise-personnel-records/review` POST | [RecordPairReview](#msg-recordpairreview) → [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 经办送审或独立审批，两侧均核权 | `{"action":{"caseId":"999999","action":"APPROVE","revisionNo":"1","expectedVersion":"1"},"from":{},"to":{}}` | 403 `PER_FORBIDDEN` |

合并后换过工资卡再拆回时，`InspectPersonnelRecordPair` 和审批对照的 `items` 另有 `category=CARD`。`recipient` 是永久档案号，`reference` 只说明拆开后用哪张：`NEW` 合并后新换的卡，`ORIGINAL` 合并前原来的卡，`MISSING` 没有可用的卡、待补。不返回卡号，也不属于逐项归属，送审和批准时随清单原样带回。没换过卡时没有这类项。

<a id="ops-8"></a>

### 异动与离职

TestPER0044FormalRegularize、TestPER0045FormalEnd、TestPER0046FormalFullTime、TestPER0047FormalPay、TestPER0048CompanyRead、TestPER0050Issue。

| 方法 | 路径与动词 | 请求 → 成功响应 | 办理条件与掩码 | 合成请求 | 实测 |
| --- | --- | --- | --- | --- | --- |
| `CreatePersonnelMove` | `/admin/v1/enterprise-personnel/moves/create` POST | [PersonnelMoveRequest](#msg-personnelmoverequest) → [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 对应异动经办，调动核原店及接收方 | `{"requestId":"work-test","objectId":"a","employmentNo":"E999999","expectedVersion":"1","effectiveOn":"2026-01-01","reason":"合成变动","kind":"PROBATION"}` | 403 `PER_FORBIDDEN` |
| `ReadPersonnelMovePay` | `/admin/v1/enterprise-personnel/moves/pay` POST | [PersonnelMovePayQuery](#msg-personnelmovepayquery) → [PersonnelMovePayReply](#msg-personnelmovepayreply) | 原经办或当前审批人，工资查看权 | `{"requestId":"pay-test","caseId":"999999"}` | 403 `PER_FORBIDDEN` |
| `CreatePersonnelAssignment` | `/admin/v1/enterprise-personnel/assignments/create` POST | [PersonnelAssignmentRequest](#msg-personnelassignmentrequest) → [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 兼岗或支援经办，两店完整授权 | `{"requestId":"work-test","objectId":"a","employmentNo":"E999999","expectedVersion":"1","effectiveOn":"2026-01-01","reason":"合成变动","kind":"PART_TIME","targetObjectId":"a","departmentId":"4001","positionKey":"post2","payGroup":"pay2","fte":"0.25","occupy":true}` | 403 `PER_FORBIDDEN` |
| `PreviewPersonnelAssignmentEnd` | `/admin/v1/enterprise-personnel/assignments/end/preview` POST | [PersonnelAssignmentEndRequest](#msg-personnelassignmentendrequest) → [PersonnelAssignmentEndPreview](#msg-personnelassignmentendpreview) | 原工作和两店授权，核末日与退额 | `{"requestId":"work-test","objectId":"a","employmentNo":"E999999","expectedVersion":"1","segmentNo":"S999999","lastDay":"2026-01-03","reason":"合成结束"}` | 403 `PER_FORBIDDEN` |
| `CreatePersonnelAssignmentEnd` | `/admin/v1/enterprise-personnel/assignments/end` POST | [PersonnelAssignmentEndRequest](#msg-personnelassignmentendrequest) → [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 原工作和两店授权，按预览提交 | `{"requestId":"work-test","objectId":"a","employmentNo":"E999999","expectedVersion":"1","segmentNo":"S999999","lastDay":"2026-01-03","reason":"合成结束"}` | 403 `PER_FORBIDDEN` |
| `CreatePersonnelRelation` | `/admin/v1/enterprise-personnel/relations/create` POST | [PersonnelRelationRequest](#msg-personnelrelationrequest) → [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 用工变更经办，核各段占编 | `{"requestId":"work-test","objectId":"a","employmentNo":"E999999","expectedVersion":"1","effectiveOn":"2026-01-01","reason":"合成变动","relation":"FULL_TIME","occupy":true}` | 403 `PER_FORBIDDEN` |
| `IssuePersonnelExit` | `/admin/v1/enterprise-personnel/exits/issue` POST | [PersonnelExitIssue](#msg-personnelexitissue) → [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 原工作离职经办，核末日和原因 | `{"requestId":"work-test","objectId":"a","employmentNo":"E999999","expectedVersion":"1","lastDay":"2026-01-03","reason":"CONTRACT_END","explanation":"合成离职"}` | 403 `PER_FORBIDDEN` |

<a id="ops-9"></a>

### 审批动作与规则

TestPER0054Replay。

| 方法 | 路径与动词 | 请求 → 成功响应 | 办理条件与掩码 | 合成请求 | 实测 |
| --- | --- | --- | --- | --- | --- |
| `PersonnelRules` | `/admin/v1/enterprise-personnel/approvals/rules` POST | [Empty](#msg-empty) → [WorkRules](#msg-workrules) | 规则管理权限 | `{}` | 403 `PER_FORBIDDEN` |
| `PreviewPersonnelApproval` | `/admin/v1/enterprise-personnel/approvals/preview` POST | [PersonnelApprovalAction](#msg-personnelapprovalaction) → [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 该单当前步骤及动作，按版本预览 | `{"action":"APPROVE","caseId":"999999","revisionNo":"1","expectedVersion":"1"}` | 404 `PER_NOT_FOUND` |
| `ChangePersonnelApproval` | `/admin/v1/enterprise-personnel/approvals/change` POST | [PersonnelApprovalAction](#msg-personnelapprovalaction) → [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 同一动作复核版本和证明，执行另验权 | `{"action":"APPROVE","caseId":"999999","revisionNo":"1","expectedVersion":"1","requestId":"r","proof":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}` | 404 `PER_NOT_FOUND` |

<a id="ops-10"></a>

### 名册、工作和文件

TestPER0070Visible、TestPER0061FormalDaily、TestPER0062RevokeSecond、TestPER0064FormalDownload、TestPER0065MovePreview。

| 方法 | 路径与动词 | 请求 → 成功响应 | 办理条件与掩码 | 合成请求 | 实测 |
| --- | --- | --- | --- | --- | --- |
| `PersonnelCapabilities` | `/admin/v1/enterprise-personnel/capabilities` GET | 无正文 → [PersonnelCapabilitiesReply](#msg-personnelcapabilitiesreply) | 选账后至少一项有效人员授权。只有名册查看权时须带 `X-Hcm-Personnel-Entry: 1` | `无正文` | 403 `PER_FORBIDDEN` |
| `PersonnelRoster` | `/admin/v1/enterprise-personnel/roster/list` POST | [PersonnelRosterQuery](#msg-personnelrosterquery) → [PersonnelRosterReply](#msg-personnelrosterreply) | 名册查看权，按范围和字段过滤 | `{"day":"2026-01-01"}` | 403 `PER_FORBIDDEN` |
| `PersonnelDetail` | `/admin/v1/enterprise-personnel/roster/detail` POST | [PersonnelRosterTarget](#msg-personnelrostertarget) → [PersonnelRosterReply](#msg-personnelrosterreply) | 名册查看权及同一行、快照 | `{"query":{"day":"2026-01-01"}}` | 403 `PER_FORBIDDEN` |
| `SavePersonnelNote` | `/admin/v1/enterprise-personnel/roster/note` POST | [PersonnelNoteRequest](#msg-personnelnoterequest) → [PersonnelRosterItem](#msg-personnelrosteritem) | 在职工作备注写权，updateMask 仅 note | `{"requestId":"r","target":{"query":{"day":"2026-01-01"}}}` | 403 `PER_FORBIDDEN` |
| `ListDaily` | `/admin/v1/enterprise-personnel-daily/list` POST | [DailyRosterRequest](#msg-dailyrosterrequest) → [DailyRosterReply](#msg-dailyrosterreply) | 日名册当前工作及字段授权 | `{"day":"2026-01-01","tab":"ACTIVE"}` | 403 `PER_FORBIDDEN` |
| `DetailDaily` | `/admin/v1/enterprise-personnel-daily/detail` POST | [DailyRosterRequest](#msg-dailyrosterrequest) → [DailyRosterReply](#msg-dailyrosterreply) | 获权行与原快照，证件号码、卡号和工资默认遮住 | `{"day":"2026-01-01","tab":"ACTIVE","snapshot":"s","key":"row"}` | 403 `PER_FORBIDDEN` |
| `RevealDaily` | `/admin/v1/enterprise-personnel-daily/reveal` POST | [DailyRevealRequest](#msg-dailyrevealrequest) → [DailyRevealReply](#msg-dailyrevealreply) | 与详情相同，另验这一项的查看权 | `{"target":{"day":"2026-01-01","tab":"ACTIVE","snapshot":"s","key":"row"},"item":"salary"}` | 403 `PER_FORBIDDEN` |
| `ExportDaily` | `/admin/v1/enterprise-personnel-daily/export` POST | [DailyRosterRequest](#msg-dailyrosterrequest) → [PersonnelExportReply](#msg-personnelexportreply) | 可见工作、全部申请列及导出权 | `{"day":"2026-01-01","tab":"ACTIVE","snapshot":"s","requestId":"r","fields":["name"]}` | 403 `PER_FORBIDDEN` |
| `PersonnelPayrollPreview` | `/admin/v1/enterprise-personnel/payroll/preview` POST | [PersonnelPayrollQuery](#msg-personnelpayrollquery) → [PersonnelPayrollReply](#msg-personnelpayrollreply) | 核算预检权、主账与工资组范围 | `{"month":"2026-01","company":"co1","bookId":"1","payGroup":"pay1"}` | 403 `PER_FORBIDDEN` |
| `CreatePersonnelExport` | `/admin/v1/enterprise-personnel/exports/create` POST | [PersonnelExportRequest](#msg-personnelexportrequest) → [PersonnelExportReply](#msg-personnelexportreply) | 原查询快照与对应签发权 | `{"requestId":"r","kind":"EXPORT","roster":{"day":"2026-01-01","snapshot":"s"},"fields":["name"]}` | 403 `PER_FORBIDDEN` |
| `PersonnelExportProgress` | `/admin/v1/enterprise-personnel/exports/progress` POST | [PersonnelExportQuery](#msg-personnelexportquery) → [PersonnelExportReply](#msg-personnelexportreply) | 原受理人，当前账套及范围 | `{"requestId":"r"}` | 404 `PER_NOT_FOUND` |
| `DownloadPersonnelExport` | `/admin/v1/enterprise-personnel/exports/download` POST | [PersonnelExportDownloadRequest](#msg-personnelexportdownloadrequest) → [PersonnelImportFileReply](#msg-personnelimportfilereply) | 原受理人，当前范围与独立下载权 | `{"requestId":"r","batchId":"1","version":"v","digest":"d"}` | 404 `PER_NOT_FOUND` |

<a id="ops-11"></a>

### 办理人与字段矩阵

TestPER0012ScopeAndRevoke、TestPER0013P64History。

| 方法 | 路径与动词 | 请求 → 成功响应 | 办理条件与掩码 | 合成请求 | 实测 |
| --- | --- | --- | --- | --- | --- |
| `ReadStewards` | `/admin/v1/enterprise-personnel-fields/stewards/read` POST | [StewardQuery](#msg-stewardquery) → [StewardList](#msg-stewardlist) | 系统管理员，公司范围 | `{"companyKey":"co1"}` | 403 `PER_FORBIDDEN` |
| `SetStewards` | `/admin/v1/enterprise-personnel-fields/stewards/set` POST | [StewardChange](#msg-stewardchange) → [StewardList](#msg-stewardlist) | 系统管理员，updateMask 为 memberIds | `{"companyKey":"co1","memberIds":[1],"expectedVersion":"1","reason":"合成核对","requestKey":"field-1","updateMask":"memberIds"}` | 403 `PER_FORBIDDEN` |
| `ReadFieldMatrix` | `/admin/v1/enterprise-personnel-fields/read` POST | [FieldScope](#msg-fieldscope) → [FieldPreview](#msg-fieldpreview) | 有效负责人，当前公司或门店 | `{"companyKey":"co1"}` | 403 `PER_FORBIDDEN` |
| `PreviewFieldMatrix` | `/admin/v1/enterprise-personnel-fields/preview` POST | [FieldChange](#msg-fieldchange) → [FieldPreview](#msg-fieldpreview) | 负责人，独立用 data,mode 继承用 mode | `{"scope":{"companyKey":"co1"},"mode":"INDEPENDENT","updateMask":"data,mode"}` | 403 `PER_FORBIDDEN` |
| `SaveFieldMatrix` | `/admin/v1/enterprise-personnel-fields/save` POST | [FieldChange](#msg-fieldchange) → [FieldPreview](#msg-fieldpreview) | 负责人，沿预览掩码及 proof 提交 | `{"scope":{"companyKey":"co1"},"mode":"INDEPENDENT","companyVersion":"1","updateMask":"data,mode","requestKey":"field-1","reason":"合成核对"}` | 403 `PER_FORBIDDEN` |
| `FieldHistory` | `/admin/v1/enterprise-personnel-fields/history` POST | [FieldHistoryQuery](#msg-fieldhistoryquery) → [FieldHistoryPage](#msg-fieldhistorypage) | 有效负责人，授权公司或门店历史 | `{"scope":{"companyKey":"co1"},"reason":"合成核对","page":1,"pageSize":20}` | 403 `PER_FORBIDDEN` |
| `FieldNotices` | `/admin/v1/enterprise-personnel-fields/notices` POST | [StewardQuery](#msg-stewardquery) → [FieldNoticeList](#msg-fieldnoticelist) | 当前公司有效负责人，仅本人提示 | `{"companyKey":"co1"}` | 403 `PER_FORBIDDEN` |

<a id="ops-12"></a>

### 新员工导入与名单启用

`intake/template` 传 `optionsOnly=true` 只查当前门店和本人期限内的上传批次。options 的 ENTRY 用于新人导入，HISTORY 用于名单启用，HISTORY_CHECK 只给核对人获权门店，按 objectId 调名单列表。batches 以原 objectId、requestId 再预检，按 lines 的最新去向核实，不能把上传状态当成发单结果。begin 和 preview 返回 firstAt、deadline，期限从首传起算。预检行按整行权限给登记、姓名、门店、岗位和入职日，issues 与下载问题清单同权同源，不回工资原文。

TestPER0057FormalIntake、TestPER0058FormalRetransmit、TestPER0059SameNameReorder、TestPER0060ReturnGroup。

| 方法 | 路径与动词 | 请求 → 成功响应 | 办理条件与掩码 | 合成请求 | 实测 |
| --- | --- | --- | --- | --- | --- |
| `TemplateIntake` | `/admin/v1/enterprise-personnel-intake/template` POST | [IntakeRequest](#msg-intakerequest) → [IntakeReply](#msg-intakereply) | 模板下载权及预发登记范围 | `{"objectId":"a","requestId":"import-1","templateKey":"rule-ENTRY","count":1}` | 403 `PER_FORBIDDEN` |
| `BeginIntake` | `/admin/v1/enterprise-personnel-intake/begin` POST | [IntakeRequest](#msg-intakerequest) → [IntakeReply](#msg-intakereply) | 导入经办，核准模板、原档摘要 | `{"objectId":"a","requestId":"import-1","templateKey":"rule-ENTRY","size":"1","digest":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}` | 403 `PER_FORBIDDEN` |
| `PartIntake` | `/admin/v1/enterprise-personnel-intake/part` POST | [IntakeRequest](#msg-intakerequest) → [IntakeReply](#msg-intakereply) | 同一上传人和请求号，分块序号 | `{"objectId":"a","requestId":"import-1","digest":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","ordinal":1,"content":"eA=="}` | 403 `PER_FORBIDDEN` |
| `PreviewIntake` | `/admin/v1/enterprise-personnel-intake/preview` POST | [IntakeRequest](#msg-intakerequest) → [IntakeReply](#msg-intakereply) | 导入经办，逐行核准登记 | `{"objectId":"a","requestId":"import-1"}` | 403 `PER_FORBIDDEN` |
| `ConfirmIntake` | `/admin/v1/enterprise-personnel-intake/confirm` POST | [IntakeRequest](#msg-intakerequest) → [IntakeReply](#msg-intakereply) | 同一经办人，回传快照和获准组 | `{"objectId":"a","requestId":"import-1","snapshot":"s","keys":["r1"]}` | 403 `PER_FORBIDDEN` |
| `TemplateOpening` | `/admin/v1/enterprise-personnel-opening/template` POST | [OpeningTemplateRequest](#msg-openingtemplaterequest) → [OpeningTemplateReply](#msg-openingtemplatereply) | 本店启用经办，核准 HISTORY 模板 | `{"objectId":"a","requestId":"import-1","templateKey":"rule-HISTORY"}` | 403 `PER_FORBIDDEN` |
| `ListOpening` | `/admin/v1/enterprise-personnel-opening/list` POST | [OpeningPageRequest](#msg-openingpagerequest) → [OpeningListReply](#msg-openinglistreply) | 本店独立核对，退回页为原提交人 | `{"objectId":"a","page":1,"size":20}` | 403 `PER_FORBIDDEN` |
| `DetailOpening` | `/admin/v1/enterprise-personnel-opening/detail` POST | [OpeningPageRequest](#msg-openingpagerequest) → [OpeningDetailReply](#msg-openingdetailreply) | 有权查看本批次的核对人或原提交人 | `{"objectId":"a","batchKey":"sample","page":1,"size":20}` | 403 `PER_FORBIDDEN` |
| `PreviewOpening` | `/admin/v1/enterprise-personnel-opening/preview` POST | [OpeningRequest](#msg-openingrequest) → [OpeningReply](#msg-openingreply) | 启用或补缺经办，核准名单模板 | `{"objectId":"a","templateKey":"rule-ENTRY","requestId":"import-1","content":"eA=="}` | 403 `PER_FORBIDDEN` |
| `SubmitOpening` | `/admin/v1/enterprise-personnel-opening/submit` POST | [OpeningRequest](#msg-openingrequest) → [OpeningReply](#msg-openingreply) | 原经办和同一份文件、快照 | `{"objectId":"a","templateKey":"rule-ENTRY","requestId":"import-1","content":"eA==","snapshot":"s"}` | 403 `PER_FORBIDDEN` |
| `ReviewOpening` | `/admin/v1/enterprise-personnel-opening/review` POST | [OpeningRequest](#msg-openingrequest) → [OpeningReply](#msg-openingreply) | 独立核对人，全组授权并回避本人 | `{"objectId":"a","requestId":"import-1","groupId":"1","decision":"RETURN","returnReason":"合成退回"}` | 403 `PER_FORBIDDEN` |

<a id="ops-13"></a>

### 存量批次、草稿与回查

TestPER0018LegacyImport、TestPER0018SavedReceipt、TestPER0018DraftEdges、TestPER0035DeleteDraftHTTP。

**删除入职草稿**。对已有的未发首稿，向 `drafts/void` 传原来源及修订、当前版本、`requestId` 和 `confirm=true`，无需取消原因。过版、已发、已开户或送审后返回 409。删除清空个人字段、解除原稿材料引用，提交后清理独占文件。保留操作日志，同号重试可继续清理。原经办按原号读到的 `VOID` 仅是作废回执，`data` 为 null，`materials` 为空数组，不能再发单。

| 方法 | 路径与动词 | 请求 → 成功响应 | 办理条件与掩码 | 合成请求 | 实测 |
| --- | --- | --- | --- | --- | --- |
| `ReadLegacyReceipt` | `/admin/v1/enterprise-personnel-legacy/receipt` POST | [PersonnelLegacyQuery](#msg-personnellegacyquery) → [PersonnelLegacyReceipt](#msg-personnellegacyreceipt) | 原操作者、原账及原动作权限 | `{"operation":"CreatePersonnelDraft","draft":{"objectId":"a","sourceKey":"row-a","sourceVersion":"1","origin":"MANUAL","requestId":"r"}}` | 403 `PER_FORBIDDEN` |
| `ReadPersonnelDraft` | `/admin/v1/enterprise-personnel/drafts/read` POST | [PersonnelDraftRequest](#msg-personneldraftrequest) → [PersonnelDraftReply](#msg-personneldraftreply) | 旧稿当前查看权，删除后只返回 VOID 回执 | `{"objectId":"a","sourceKey":"row-a","sourceVersion":"1","revisionId":"1","revisionNo":"1","expectedVersion":"1"}` | 403 `PER_FORBIDDEN` |
| `VoidPersonnelDraft` | `/admin/v1/enterprise-personnel/drafts/void` POST | [PersonnelDraftRequest](#msg-personneldraftrequest) → [PersonnelDraftReply](#msg-personneldraftreply) | 当前经办持本店入职办理权限，只能删除未发单、未开户的首稿 | `{"objectId":"a","sourceKey":"row-a","sourceVersion":"1","revisionId":"1","revisionNo":"1","expectedVersion":"1","requestId":"r","confirm":true}` | 403 `PER_FORBIDDEN` |
| `UploadPersonnelMaterial` | `/admin/v1/enterprise-personnel/drafts/upload` POST | [PersonnelUploadRequest](#msg-personneluploadrequest) → [PersonnelDraftReply](#msg-personneldraftreply) | 原稿材料上传权及可办状态 | `{"target":{"objectId":"a","sourceKey":"row-a","sourceVersion":"1","revisionId":"1","revisionNo":"1","expectedVersion":"1","requestId":"r"},"content":"eA=="}` | 403 `PER_FORBIDDEN` |
| `DownloadPersonnelMaterial` | `/admin/v1/enterprise-personnel/drafts/download` POST | [PersonnelDownloadRequest](#msg-personneldownloadrequest) → [PersonnelMaterialBody](#msg-personnelmaterialbody) | 当前原件下载权及有效用途 | `{"target":{"objectId":"a","sourceKey":"row-a","sourceVersion":"1","revisionId":"1","revisionNo":"1","expectedVersion":"1"},"material":{}}` | 403 `PER_FORBIDDEN` |
| `PersonnelImportTemplate` | `/admin/v1/enterprise-personnel/imports/template` POST | [PersonnelImportTemplateRequest](#msg-personnelimporttemplaterequest) → [PersonnelImportFileReply](#msg-personnelimportfilereply) | 原模板下载权限，切换后勿开新批 | `{}` | 403 `PER_FORBIDDEN` |
| `UploadPersonnelImport` | `/admin/v1/enterprise-personnel/imports/upload` POST | [PersonnelImportPartRequest](#msg-personnelimportpartrequest) → [PersonnelImportProgressReply](#msg-personnelimportprogressreply) | 原批上传资格，切换后勿开新批 | `{"objectId":"a","tab":"人员","format":"xlsx","version":"PER-1","mode":"CREATE","source":"staff","first":"2026-01-01","last":"2026-01-01","requestId":"r"}` | 403 `PER_FORBIDDEN` |
| `PersonnelImportProgress` | `/admin/v1/enterprise-personnel/imports/progress` POST | [PersonnelImportQueryRequest](#msg-personnelimportqueryrequest) → [PersonnelImportProgressReply](#msg-personnelimportprogressreply) | 原批本人和当前范围 | `{}` | 403 `PER_FORBIDDEN` |
| `PersonnelImportReport` | `/admin/v1/enterprise-personnel/imports/report` POST | [PersonnelImportQueryRequest](#msg-personnelimportqueryrequest) → [PersonnelImportFileReply](#msg-personnelimportfilereply) | 原批本人及报告下载权 | `{}` | 403 `PER_FORBIDDEN` |
| `PersonnelImportGroups` | `/admin/v1/enterprise-personnel/imports/groups` POST | [PersonnelImportBatchRequest](#msg-personnelimportbatchrequest) → [PersonnelImportGroupsReply](#msg-personnelimportgroupsreply) | 原批分组查看权 | `{}` | 403 `PER_FORBIDDEN` |
| `PersonnelImportSelect` | `/admin/v1/enterprise-personnel/imports/select` POST | [PersonnelImportSelectRequest](#msg-personnelimportselectrequest) → [PersonnelImportSelectionReply](#msg-personnelimportselectionreply) | 原批组选择权，切换后勿开新批 | `{"batch":{},"keys":["k"]}` | 403 `PER_FORBIDDEN` |
| `PersonnelImportConfirm` | `/admin/v1/enterprise-personnel/imports/confirm` POST | [PersonnelImportConfirmRequest](#msg-personnelimportconfirmrequest) → [PersonnelImportGroupsReply](#msg-personnelimportgroupsreply) | 原批确认权，切换后只核旧受理 | `{"batch":{},"commandId":"c"}` | 403 `PER_FORBIDDEN` |

<a id="ops-14"></a>

### 切换后停用的 17 个操作

TestPER0018Disabled17，具备原权限仍返回 409 PER_LEGACY_DISABLED。

| 方法 | 路径与动词 | 请求 → 成功响应 | 办理条件与掩码 | 合成请求 | 实测 |
| --- | --- | --- | --- | --- | --- |
| `PublishPersonnelRule` | `/admin/v1/enterprise-personnel/approvals/publish` POST | [PersonnelRuleRequest](#msg-personnelrulerequest) → [FixedRule](#msg-fixedrule) | 旧规则管理权，停用 | `{}` | 403 `PER_FORBIDDEN` |
| `CreatePersonnelDraft` | `/admin/v1/enterprise-personnel/drafts/create` POST | [PersonnelDraftRequest](#msg-personneldraftrequest) → [PersonnelDraftReply](#msg-personneldraftreply) | 原业务动作权限，停用 | `{"objectId":"a","sourceKey":"row-a","sourceVersion":"1","origin":"MANUAL","requestId":"r"}` | 403 `PER_FORBIDDEN` |
| `PreviewPersonnelDraft` | `/admin/v1/enterprise-personnel/drafts/preview` POST | [PersonnelDraftRequest](#msg-personneldraftrequest) → [PersonnelDraftReply](#msg-personneldraftreply) | 原业务动作权限，停用 | `{"objectId":"a","sourceKey":"row-a","sourceVersion":"1","revisionId":"1","revisionNo":"1","expectedVersion":"1"}` | 403 `PER_FORBIDDEN` |
| `SavePersonnelDraft` | `/admin/v1/enterprise-personnel/drafts/save` POST | [PersonnelDraftRequest](#msg-personneldraftrequest) → [PersonnelDraftReply](#msg-personneldraftreply) | 原业务动作权限，停用 | `{"objectId":"a","sourceKey":"row-a","sourceVersion":"1","revisionId":"1","revisionNo":"1","expectedVersion":"1","requestId":"r","updateMask":"name","data":{}}` | 403 `PER_FORBIDDEN` |
| `CreatePersonnelExit` | `/admin/v1/enterprise-personnel/exits/create` POST | [PersonnelExitRequest](#msg-personnelexitrequest) → [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 原业务动作权限，停用 | `{"objectId":"a","sourceKey":"row-a","sourceVersion":"1","lastDay":"2026-01-01","requestId":"r"}` | 403 `PER_FORBIDDEN` |
| `PublishPersonnelExitRule` | `/admin/v1/enterprise-personnel/exits/publish` POST | [PersonnelRuleRequest](#msg-personnelrulerequest) → [FixedRule](#msg-fixedrule) | 旧规则管理权，停用 | `{}` | 403 `PER_FORBIDDEN` |
| `PublishPersonnelHistoryRule` | `/admin/v1/enterprise-personnel/imports/history/publish` POST | [PersonnelRuleRequest](#msg-personnelrulerequest) → [FixedRule](#msg-fixedrule) | 旧规则管理权，停用 | `{}` | 403 `PER_FORBIDDEN` |
| `MatchPersonnel` | `/admin/v1/enterprise-personnel/match` POST | [PersonnelMatchRequest](#msg-personnelmatchrequest) → [PersonnelMatchReply](#msg-personnelmatchreply) | 原业务动作权限，停用 | `{"objectId":"a","sourceKey":"row-a","sourceVersion":"1"}` | 403 `PER_FORBIDDEN` |
| `PendingPersonnel` | `/admin/v1/enterprise-personnel/pending` POST | [PersonnelMatchRequest](#msg-personnelmatchrequest) → [PersonnelMatchReply](#msg-personnelmatchreply) | 原业务动作权限，停用 | `{"objectId":"a","sourceKey":"row-a","sourceVersion":"1","traceId":"t"}` | 403 `PER_FORBIDDEN` |
| `CreatePersonnelResolution` | `/admin/v1/enterprise-personnel/resolutions/create` POST | [PersonnelTermRequest](#msg-personneltermrequest) → [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 原业务动作权限，停用 | `{"objectId":"a","sourceKey":"row-a","sourceVersion":"1","effectiveOn":"2026-01-01","axis":"RESOLUTION","requestId":"r"}` | 403 `PER_FORBIDDEN` |
| `PublishPersonnelResolutionRule` | `/admin/v1/enterprise-personnel/resolutions/publish` POST | [PersonnelRuleRequest](#msg-personnelrulerequest) → [FixedRule](#msg-fixedrule) | 旧规则管理权，停用 | `{}` | 403 `PER_FORBIDDEN` |
| `CreatePersonnelSecondment` | `/admin/v1/enterprise-personnel/secondments/create` POST | [PersonnelTermRequest](#msg-personneltermrequest) → [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 原业务动作权限，停用 | `{"objectId":"a","sourceKey":"row-a","sourceVersion":"1","effectiveOn":"2026-01-01","axis":"SECONDMENT","requestId":"r"}` | 403 `PER_FORBIDDEN` |
| `PublishPersonnelSecondmentRule` | `/admin/v1/enterprise-personnel/secondments/publish` POST | [PersonnelRuleRequest](#msg-personnelrulerequest) → [FixedRule](#msg-fixedrule) | 旧规则管理权，停用 | `{}` | 403 `PER_FORBIDDEN` |
| `CreatePersonnelTerm` | `/admin/v1/enterprise-personnel/terms/create` POST | [PersonnelTermRequest](#msg-personneltermrequest) → [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 原业务动作权限，停用 | `{"objectId":"a","sourceKey":"row-a","sourceVersion":"1","effectiveOn":"2026-01-01","axis":"STATUS","requestId":"r"}` | 403 `PER_FORBIDDEN` |
| `PublishPersonnelTermRule` | `/admin/v1/enterprise-personnel/terms/publish` POST | [PersonnelRuleRequest](#msg-personnelrulerequest) → [FixedRule](#msg-fixedrule) | 旧规则管理权，停用 | `{}` | 403 `PER_FORBIDDEN` |
| `CreatePersonnelTransfer` | `/admin/v1/enterprise-personnel/transfers/create` POST | [PersonnelTransferRequest](#msg-personneltransferrequest) → [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 原业务动作权限，停用 | `{"objectId":"a","sourceKey":"row-a","sourceVersion":"1","effectiveOn":"2026-01-01","requestId":"r"}` | 403 `PER_FORBIDDEN` |
| `PublishPersonnelTransferRule` | `/admin/v1/enterprise-personnel/transfers/publish` POST | [PersonnelRuleRequest](#msg-personnelrulerequest) → [FixedRule](#msg-fixedrule) | 旧规则管理权，停用 | `{}` | 403 `PER_FORBIDDEN` |

<a id="ops-15"></a>

### 单据列表、工作台与审批对照

TestPERPage0001Entry、Move、Exit、Desk、TestPER0063FormalDesk、TestPERPage0003CompareReceive、ComparePart。

| 方法 | 路径与动词 | 请求 → 成功响应 | 办理条件与掩码 | 合成请求 | 实测 |
| --- | --- | --- | --- | --- | --- |
| `ListPersonnelEntries` | `/admin/v1/enterprise-personnel/entries/list` POST | [PersonnelPageQuery](#msg-personnelpagequery) → [PersonnelPageReply](#msg-personnelpagereply) | 当前账套的入职办理范围 | `{}` | 200 空集合 |
| `ListPersonnelMoves` | `/admin/v1/enterprise-personnel/moves/list` POST | [PersonnelPageQuery](#msg-personnelpagequery) → [PersonnelPageReply](#msg-personnelpagereply) | 当前账套的异动办理范围 | `{}` | 200 空集合 |
| `ListPersonnelExits` | `/admin/v1/enterprise-personnel/exits/list` POST | [PersonnelPageQuery](#msg-personnelpagequery) → [PersonnelPageReply](#msg-personnelpagereply) | 当前账套的离职办理范围 | `{}` | 200 空集合 |
| `PersonnelApprovalDesk` | `/admin/v1/enterprise-personnel/approvals/desk` POST | [DeskQuery](#msg-deskquery) → [WorkDesk](#msg-workdesk) | 本人可见的待办、发起或已办 | `{}` | 200 空集合 |
| `ReadPersonnelPageCompare` | `/admin/v1/enterprise-personnel/approvals/compare` POST | [PersonnelCompareQuery](#msg-personnelcomparequery) → [PersonnelCompareReply](#msg-personnelcomparereply) | 本单当前待办人，按接收或终审步骤重验 | `{"caseId":"1","revisionNo":"1","expectedVersion":"2"}` | 200，非当前待办人 403 `PER_FORBIDDEN` |
| `ListReassignmentCandidates` | `/admin/v1/enterprise-personnel/approvals/candidates` POST | [PersonnelReassignmentQuery](#msg-personnelreassignmentquery) → [PersonnelReassignmentReply](#msg-personnelreassignmentreply) | 当前单据有换人权的独立处置人，无合格人时须有终止审批权 | `{"caseId":"999999","revisionNo":"1","expectedVersion":"1","generation":1,"page":1,"pageSize":20}` | 404 `PER_NOT_FOUND` |

<a id="ops-16"></a>

### 入职草稿、选岗与用工安排

TestPERPage0002Login、Posts、Arrange、Frozen、DraftSave、DraftFields、DraftVoid、DraftMove、DraftDeleteMove。

| 方法 | 路径与动词 | 请求 → 成功响应 | 办理条件与掩码 | 合成请求 | 实测 |
| --- | --- | --- | --- | --- | --- |
| `CheckEntryLogin` | `/admin/v1/enterprise-personnel/drafts/login` POST | [EntryLoginQuery](#msg-entryloginquery) → [EntryLoginResult](#msg-entryloginresult) | 该门店入职办理权，可用已核登记号区分已有和停用 | `{"login":"applicant","store":"4001"}` | 403 `PER_FORBIDDEN`，无权门店 |
| `ListEntryPosts` | `/admin/v1/enterprise-personnel/drafts/posts` POST | [EntryPostQuery](#msg-entrypostquery) → [EntryPostPage](#msg-entrypostpage) | 该门店入职或异动办理权，按任职日 | `{"company":"co1","day":"2026-01-01","employment":"FULL_TIME","page":1,"pageSize":20,"store":"4001"}` | 403 `PER_FORBIDDEN`，跨门店 |
| `CreateEntryPageDraft` | `/admin/v1/enterprise-personnel/drafts/entry/create` POST | [EntryPageDraftRequest](#msg-entrypagedraftrequest) → [EntryPageDraftReply](#msg-entrypagedraftreply) | 该门店入职办理权，只传获权字段 | `{"content":{"terms":{"company":"co1","store":"4001"}},"requestId":"draft-1"}` | 403 `PER_FORBIDDEN`，跨店 |
| `SaveEntryPageDraft` | `/admin/v1/enterprise-personnel/drafts/entry/save` POST | [EntryPageDraftRequest](#msg-entrypagedraftrequest) → [EntryPageDraftReply](#msg-entrypagedraftreply) | 原经办，整稿替换并带当前版本 | `{"content":{"terms":{"company":"co1","store":"4001"}},"requestId":"draft-1","target":{"expectedVersion":"1","objectId":"a","revisionId":"1","revisionNo":"1","sourceKey":"row-a","sourceVersion":"1"}}` | 403 `PER_FORBIDDEN`，含无权字段 |
| `ReadEntryPageDraft` | `/admin/v1/enterprise-personnel/drafts/entry/read` POST | [EntryPageDraftRequest](#msg-entrypagedraftrequest) → [EntryPageDraftReply](#msg-entrypagedraftreply) | 原经办，只传 target | `{"target":{"expectedVersion":"1","objectId":"a","revisionId":"1","revisionNo":"1","sourceKey":"row-a","sourceVersion":"1"}}` | 409 `PER_CONFLICT`，草稿已删除 |
| `ChangeEntryArrangement` | `/admin/v1/enterprise-personnel/drafts/arrange` POST | [EntryArrangementChange](#msg-entryarrangementchange) → [EntryArrangementResult](#msg-entryarrangementresult) | 原经办或接手人，仅 FILL、VERIFY、RETURNED 且同公司 | `{"requestId":"arrange-1","target":{"caseId":"999999","fillEpoch":"1","revisionId":"1","version":"1"},"terms":{"amount":"6300","company":"co1","employment":"FULL_TIME","noProbation":true,"payGroup":"pay2","position":"post1","seat":"COUNT","start":"2026-01-01","store":"4001"}}` | 409 `PER_CONFLICT`，审批中、待到岗或已入职 |
| `SavePersonnelPageRevision` | `/admin/v1/enterprise-personnel/drafts/revision/save` POST | [PageRevisionRequest](#msg-pagerevisionrequest) → [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 当前经办，五个建单对象选一个，内层带新请求号 | `{"caseId":"999999","expectedVersion":"1","move":{"effectiveOn":"2026-01-01","employmentNo":"E999999","expectedVersion":"1","kind":"PROBATION","objectId":"a","reason":"合成变动","requestId":"work-test"},"revisionId":"1","revisionNo":"1"}` | 409 `PER_CONFLICT`，审批中 |
| `VoidPersonnelPageRevision` | `/admin/v1/enterprise-personnel/drafts/revision/void` POST | [PageRevisionRequest](#msg-pagerevisionrequest) → [PersonnelApprovalReceipt](#msg-personnelapprovalreceipt) | 当前经办，目标字段加 requestId 和 confirm=true | `{"caseId":"999999","confirm":true,"expectedVersion":"1","requestId":"work-test","revisionId":"1","revisionNo":"1"}` | 404 `PER_NOT_FOUND`，非本单经办 |

<a id="pages"></a>

## 页面菜单、列表与审批对照

办理时序见[单据列表、工作台与审批对照](PER-api-and-sequence.md#pages)。

### 页面菜单

`GET /admin/v1/routes` 仅在唯一请求头 `X-Hcm-Personnel-Entry: 3` 下返回页面分组。无头、版本 1、版本 2 及重复头保留原约定。普通会话按当前账套有效资格显示工作台三页、员工关系（花名册、员工入职、员工异动、员工离职）及角色管理下的资料权限，员工详情由花名册内打开。本人有在办或可查状态的入职单时追加我的入职，专用会话仅返回该页。失效会话须重新登录（401 `SESSION_INVALID`）。菜单不授予办理权。

工作台换成三页以后，能办理组织变更的人另有 `OrganizationDesk`（`/app/opm/org_desk`，组织待办），排在组织和岗位后面。条件是本人现在有效、没有被单独禁止、不带工资组限制的组织授权，动作为 `create`、`update`、`move`、`merge`、`disable`、`approve`、`review`、`recover`、`exception_return`、`audit` 之一；或者本人能配置审批规则，且账套已登记组织事项。只有查看组织的权限不算。工作台没有换成三页的人，工作台就是组织待办，不多给这一项。页面内容读取 [enterprise-workflow](PLAT-205963-审批与执行.md)，接口逐次验权，不因为有这一项而放宽。

工作台换成三页的人，页面在「更多」里另加「我的授权范围」（`/app/my-scopes`）。这一页由前端加，和今日、更多一样，不在 `GET /admin/v1/routes` 的返回里，也没有新接口。内容读取原有的 `GET /admin/v1/hcm/my-scopes`，只返回本人在当前账套的范围。先核对账套再读；账套还没选好或没读到时不发请求。返回 403 时自动核对一次账套，仍被拒就停下，由本人点刷新。

### 三类单据列表

POST 请求的页码从 1 开始，默认每页 20 条，最多 100 条。编号和版本均用十进制文本，工号保留前导零。`keyword` 精确匹配姓名，异动和离职也可完整匹配工号。未建档且尚未填写姓名的新人，手工和批量发单在待填写、没办成、已取消时均按本单专用账号的发单姓名返回 `employeeName` 并支持完整匹配。取消后专号到期回收仍保留姓名，改绑作废的旧入口不提供姓名。证件、银行卡、照片等资料仍按 6.2 到期清除，未正式入职不生成工号。无姓名查看权时不返回该字段，也不按姓名匹配。`from`、`to` 是含首尾的 YYYY-MM-DD，分别按入职日、异动生效日、最后工作日查询。入职和离职可传 `companyKey`，三者可传 `storeId`。入职可按返回的 `waiting` 筛选，异动可按 `moveType` 筛选转正、调店或调岗、晋升、调薪、临时支援、增加兼岗、结束兼岗、支援提前结束或变更用工类型。

`tab` 省略为“全部”，其余可选值见 `counts`。入职分待发起、等员工、等 HR 核验、审批中、待到岗、已入职和已取消。异动和离职分待提交、审批中、待生效或待离职、没办成、已生效或已离职、已取消。翻页原样回送 `snapshot`，收到 409 `PER_CONFLICT`“名单已更新，请回到第一页”时清空旧快照重查。400 `PER_INVALID` 请检查筛选和页码，401 `SESSION_INVALID` 请重新登录，403 `PER_FORBIDDEN` 请重新核对账套和办理权限。无权字段省略，办理前服务端重验 `actions`。资料期限按本次办理时间判断。取消的入职单满 30 天清除证件、银行卡和照片，清单仍显示姓名和岗位。

待发起入职可缺日期。原经办人使用 `draftTarget` 继续填写或删除草稿，页面原样回传其中的登记号、修订编号和版本。异动和离职的修改定位采用 `caseId`、`revisionId`、`revisionNo` 和 `version`。

异动和离职列表的发起按钮读取 `PersonnelCapabilities.items`，同一动作至少有一个门店对象时显示。转正、晋升、调店调岗、调薪、支援及兼岗、变更用工类型、离职分别使用 `regularize`、`promote`、`transfer`、`pay_change`、`secondment`、`relation_change`、`exit`。仅有审批权不能发起。选定员工后以 `DetailDaily.actions`、`actionObjects` 为准，提交时复核当前授权、员工状态和关联门店。

异动在 `审批卡住` 页签单独计数。按当次行上的 `actions` 显示按钮。DELETE 用 `drafts/revision/void`，APPLY、REQUEST_CANCEL、CONFIRM_CANCEL、BLOCK 分别按原审批动作 DISPATCH、CANCEL、CONFIRM_CANCEL、BLOCK 复验。待生效原单的首签人不能确认自己提出的取消。核准的锁期覆盖实际改写区间时，有权人可直接核查受阻。

异动和离职原稿用 `ReadPersonnelPageCompare` 传 `caseId`、`revisionId`、`revisionNo` 和 `expectedVersion`（行的 version）。当前经办人可读 `draft`、账套日 `day` 和获权的 `employee`。免占说明仅从原稿引用回填。异动 `comparison.conflicts` 是本人可见的在办冲突单号数组，空值不代表送审一定通过。已提交异动沿用四项定位复核，返回获权的对照，省略草稿和名册。锁期冲突时 `lockPeriods` 给出包含末日的日期范围，取消复核人获准查看意见时可读 `cancelReason`。

只查原请求结果也用 `ReadPersonnelPageCompare`。传本人原 `requestId` 和 `resultAction`，异动和离职建单均用 CREATE 加 `employmentNo`，只认本人在当前账套对这份工作的受理记录，未命中或已无经办权返回 403，两类建单同时命中返回 409。SAVE 或 VOID 加 `caseId`、`revisionId` 和 `revisionNo`。SAVE 的请求号取内层申请。回查不带 `expectedVersion`，命中只返回 `result` 中的受理回执，不执行写入。

### 工作台

工作台沿用 POST `/admin/v1/enterprise-personnel/approvals/desk`，`tab` 取 pending、mine、handled 或 blocked。可用完整姓名或工号 `keyword`、中文事项 `matter`、门店编号 `storeId`、提交日期 `from` 与 `to` 过滤。已办理按处理日期查询。提交、处理和受阻时间使用 RFC3339，卡住时长按 `blockedSince` 计算。新字段只随当前授权和业务阶段返回。翻页沿用名单版本及上述错误提示。

`stores` 以当前页签可见门店编号映射中文名。按 `kind` 区分 ENTRY、ENTRY_DATE、MOVE、EXIT、IDENTITY 和 RESOLUTION。合并和撤销误合并均用 `caseId`、`revisionId` 读取双档清单。`revision` 是序号，传对照接口时转文本 `revisionNo`，`version` 传 `expectedVersion`。独立任务 NAME 以 `resultRef` 定位核对号，OLD_STAFF 以 `revisionId` 定位原工号任务。名单核对用 `openingObjects` 中的获权对象号调用 `ListOpening`，再用原对象和 `batchKey` 读取人组。无入口时不查询。

撤销误合并生效后，若合并期间换过工资卡，经办和审批人工作台上这张单的 `situation` 为「请核对两边的工资卡」。没换过卡时不返回。

待办、我发起的和已办按 `kind` 选办理页，用 `documentKind` 区分同页内的方向，`matter` 筛选使用原中文 `title`。合拆审批详情的 `comparison.kind` 与 `comparison.pair.kind` 均为本次方向。受阻处置的 `documentKind` 仍按受阻分类区分更正与恢复。

| 单据类型 kind | 办理方向 documentKind | 标题 title | 英文显示 |
| --- | --- | --- | --- |
| RESOLUTION | MERGE | 合并档案 | Merge records |
| RESOLUTION | SPLIT | 撤销误合并 | Undo mistaken merge |
| RESCHEDULE_EXIT | RESCHEDULE_EXIT | 改离职日期 | Change departure date |
| CANCEL_EXIT | CANCEL_EXIT | 取消离职 | Cancel departure |
| RESTORE_EXIT | RESTORE_EXIT | 离职日期延后 | Postpone departure |
| RESTORE_EXIT | REVOKE_EXIT | 撤销离职 | Reverse departure |
| MOVE | END_SUPPORT | 支援提前结束 | End temporary assignment early |

异动取消采用原异动双人确认，未单独创建审批单。按异动行的 `REQUEST_CANCEL`、`CONFIRM_CANCEL` 办理，复核人通过 `comparison.cancelReason` 查看依据。

银行卡核对 `kind=CARD`、`actions=[CHECK_CARD]`，仅用 `personId` 调 `ListCardReviews`，核对 `resultRef` 与 `reviewId` 及 `generation` 后调 `ReadCardPhoto`。同次授权返回新卡 `bank/number` 和仍可使用的原卡 `oldBank/oldNumber`，恢复后无原卡则省略。展示后仍调 `DisplayCardPhoto`。已办回查才向列表附加核对号和代次。

原工号核对列表 `ListOldStaff` 仅对本页获权人返回原公司 `companyName` 和原门店 `storeName`，无目录名时显示“名称未设置”。

### 卡住的单据（图 29～32）

`PersonnelApprovalDesk` 独立返回 `canResolveBlocked=true`，授权空页也可打开。无处置资格省略标志。按原筛选条件调用 `tab=blocked`，使用 `blockedStep`、`blockedSince`、`blockedReason`、`nextStep`。我发起的也可读自己的受阻原因。原单类型 `documentKind` 沿用 kind，关联改动为 ENTRY_DATE、RESCHEDULE_EXIT、CANCEL_EXIT、CORRECT_EXIT、RESTORE_EXIT、REPLACE_EXIT。事由 `blockedKind` 区分 APPROVAL_EMPTY、RESULT_PENDING、EXECUTION_FAILED、ARRIVAL_LOCK、CHANGE_LOCK、MOVE_LOCK、NUMBER_PENDING、NUMBER_EXHAUSTED、EXIT_OWNER_LOST、IDENTITY_LOST、BASIS_INVALID 和 NAME_RECHECK。ARRIVAL_LOCK 表示实际到岗日在锁期内，页面写“实际到岗日被锁”。CHANGE_LOCK 表示只锁了原日与实到日之间的某一天，页面写“改期涉及的期间被锁”。按最近一次查验留存的锁期判断，没有锁期依据时用 CHANGE_LOCK。两种都须恢复后重新查验。

`ReadPersonnelPageCompare` 带 `blocked=true` 及原 caseId、revisionNo、expectedVersion，重验处置授权和回避。comparison.after 按资料版列 company、store、position、relation、date、payGroup、seat，records 列操作、时间与办理人。执行列表的 VIEW_BLOCKED 仅打开详情。只有详情 actions 内的动作才可发起。SUSPEND 先暂停，刷新后再查 REASSIGN 或 EXCEPTION_RETURN，换人按原规则列全部合格人。RESTORE、TERMINATE 仍要按原执行版本复核，终止在 reason 填原因与依据。到岗日锁定期间不提供 RESTORE，撤锁并通过原单核实后才返回。按期到岗在查验后遇锁的，恢复只回待查验，每次都须重新查验才能确认到岗。CHECK 仅回查，结果不明不得继续或终止。原离职从离职列表办理。

`PreviewPersonnelApproval` 仅传 `{"resultOnly":true,"caseId":"1","action":"SUSPEND","requestId":"sample-1"}` 查询本人同一绑定原回执。200 的 resultAction 表示已受理，state、execution 是当前状态。原请求不存在 404，无权 403，失效决定 409。查询不签发 proof、不交付资料、不产生办理命令。原 requestId 不能在确认入口与 resultOnly 同传。沿用原路由，操作总数不变。

独立核对受阻时，工作台另列一行 `actions=["REVIEW_CANDIDATES"]`。用 `kind`（NAME 同名、CARD 工资卡、OLD_STAFF 原工号、OPENING 启用名单）作为 `ListReassignmentCandidates.action`，带本行 caseId、revisionNo（revision 转文字）、expectedVersion（version）和 generation。blockedKind 对应 NAME_RECHECK（缺照片为 NAME_PHOTO_MISSING）、CARD_REVIEW、OLD_STAFF_REVIEW、OPENING_REVIEW。只给本组可用人员姓名及范围，canApprove 表示有核对资格，不返回原件。已有有效来源的同名、换卡任务不能重新派发。原卡或在职范围失效时拒绝重派并须重提。

名单的 `actions` 是本人当前可做的动作。有新人可接单时，REASSIGN_NAME 请人重新核对同名，REASSIGN_CARD 重派换卡。原册与名单按现时资格动态进入原队列，补权后无需指定账号。无人可核且有例外退回权时，才可用 RETURN_NAME、RETURN_CARD、RETURN_OLD_STAFF、RETURN_OPENING。原定位字段不变，action 换成所选动作，reason 为无首尾空白的 1～500 字，走原审批预览与确认，确认加 proof 和 requestId。原号查询返回 resultAction 和 REASSIGNED 或 RETURNED。无人退回单独记为 NO_REVIEWER，绝不代签核对结论。原已展示凭据依赖实际人员、授权来源和核对代次，新人须自行重核。启用只退本次人员组。

### 资料更正与档案归属

- `ReadProfileBasis`、`ReadCardBasis` 的 `materials` 按当前经办人、绑定、工作依据和用途返回已归单的 `assetId/edition/category/sequence`。换卡续传仍用原序号和下一版。409 `PER_DOCUMENT_DUPLICATE` 只说明证件已登记，409 `PER_RECORD_CARD_MISMATCH` 表示双方获权后的整卡冲突，其他状态冲突仍用 `PER_CONFLICT`。
- 从本人获权花名册选档，`DetailDaily` 中 `personId` 用于更正，合并和撤销用永久档案号 `personNo`、门店对象 `recordObjectId`。撤销方向以本档为 `fromNumber`，将 `splitRevisions` 的键作 `toNumber`，值作 `mergeRevisionId`。原单保存成功即为 DRAFT，待补证保留不送审，从 `recordDrafts` 以原单号和原修订继续。
- 双档核对时双方 `jobs[].reference` 是原工作定位，`items` 列实际归属变化，`original/recipient` 是两侧档案号。工作及任职按原属列姓名、工号和期间，`validUntil` 为首个失效日。与两侧仍保留的工作、绑定分开展示。复核时随 `basis` 原样回传 `items`，不得自行补空键。

### 审批页变动对照

原单不存在返回 404，非当前待办人返回 403。在工作台按当前待办调用 `ReadPersonnelPageCompare`，审批提交仍走 `PreviewPersonnelApproval` 和 `ChangePersonnelApproval`。接收步骤只返回四项。终审按各店当前资料版返回 `comparison`，未授权项省略。编号和版本为十进制文本，业务日期为 YYYY-MM-DD，记录时间为带时区的 RFC3339。

- `kind` 为冻结申请类型，`before` 和 `after` 显示变动前后安排，名称缺失显示“名称未设置”。`reason` 为获权申请原因，`records` 按办理顺序给出动作、时间和办理人，关联申请只归集本单对应的事件。
- `posts` 按岗给出期间 `first/last`、原止日 `originalLast` 与拟止日 `proposedLast`。末日含当天，无限期省略。编制 `change` 为 ADD 新占、KEEP 沿用、RELEASE 释放或 NONE 不占。容量、实占、预留、可用数分别为 `capacity/used/held/available`，`shortage` 为整段缺额。已预占的本单不重复扣减，同岗换组只列 KEEP。没有核准容量的历史岗退占只列影响，未完成补核的更正显示 RECHECK。
- `lockCheck` 为锁期结果，`numberCheck` 为调入号额结论。获准的 `payComparison` 提示另走 `ReadPersonnelMovePay`，原金额与新金额均按该口十进制文本和相应单位显示。此处不提供金额、照片地址或卡号。
- 离职按 `before.lastDay` 与 `after.lastDay` 对照。首次离职只有拟截止，取消和撤销不提供拟截止。关联申请以 `originalCaseId` 指向原单，`restore` 表示更正拟恢复在职。`handovers` 按原顺序返回类别、状态、负责人和获准的自填事项及说明，`explanation` 单独按离职说明授权。`checks.recheck` 提示须经办补核，`cardCheck` 仅在本次核验有效且有权时给出“已核验”。离职改期按原、拟两个截止日取受影响的兼职和支援，各岗截止均不晚于其自然止日。
- 入职改期的 `kind` 为 ENTRY_DATE，`before.date` 为当前指令的入职日，`after.date` 为拟入职日，`posts` 只列新增或退回的期间。入职审批核验的 `kind` 为 ENTRY，`cardCheck` 仅在本代核验有效时返回“已核验”，`checks.registration` 和 `checks.materials` 只给核验结果。查阅身份证明仍走原审批核验接口。
- 复提交的 `changedFields` 列出上次送审后有权核对的日期、岗位、门店、公司、部门、工资组、类型、状态或离职原因等键名，不交付上版明文。
- 终审 `actions` 与 `generation` 按当前步骤复验。入职提供 `posts` 和 `numberCheck`。姓名证件申请为 IDENTITY，前后对照键为 `name` 或 `identity.kind` 与 `identity.number`，原因按意见权限交付。`proof` 仅含证明原件定位，查看和展示回执单独核权。
- 合并的 `pair` 沿用双档清单，给出双方工作、保留工号和归属变化，`selected` 为 FROM、TO 或 RECORD_ONLY，`checks` 按方向显示已核验项。核对凭据仍由原双档核对接口签发。

<a id="reads"></a>

## 读取扩展

以下接口沿用原路径、请求和错误，只增加返回字段。字段按当前授权返回，无权时省略，不提示隐藏条数。逐口实测见[名册、工作和文件](#ops-10)、[核验与代录](#ops-3)和[本人入口与账号](#ops-1)。

### 资料权限的在办单据

`PreviewFieldMatrix` 与 `SaveFieldMatrix` 只把受影响且在办的单据计入 `inProgress`，其中缺少合格办理人的计入 `blocked` 并阻止保存。未送审入职原单取消办理后，当前登记为 `CANCELLED`，保留的 `DRAFT` 修订不再占在办名额。作废草稿、已办结及有封止依据的确认未入职、取消或终止也不占用。仍在审批、等待执行或等待取消确认、受阻待处理、缺少可靠结束依据的单据继续核验。

### 日名册与名称

`DetailDaily` 成功打开员工详情时，顶层返回不透明字符串 `accessVersion`。页面可见期间每 5 秒以及窗口重新激活时，向原 `POST /admin/v1/enterprise-personnel-daily/detail` 发送 `{"key":"原行键","snapshot":"原快照","accessOnly":true}`，无需姓名、筛选条件或其他资料。检查成功只返回 `{"accessVersion":"权限版本"}`，不读取照片、不解密、不生成资料查看记录。仅限打开详情的账号、成员和账套。定位与原行键同进程有效，服务重启或定位被淘汰需重新打开。该选项不用于列表和导出。

版本随查看职责、公司和门店资料权限、任职可见范围及业务日变化。发现不同先清空旧内容，再重新核权读取，若旧快照失效则刷新列表重新定位。任职段已替换且仍能看此人时版本改变。员工已不可见或定位不匹配返回 403，关闭详情。版本只供比较，不能作为查看授权或资料内容变更通知。

ReadFieldMatrix 和 ReadStewards 初次读取可只传 catalogOnly=true，companies 分别限于本人可设置资料权限、可指定负责人的公司和所属门店。再按公司键读单家公司，矩阵按 duty、field 查 permissions，editable=false 时 reason 给出原因。修改仍只传 data，不回传 permissions。ReadStewards 的 current 和 candidates 不重复，history 按发生时间倒序。FieldHistory 的 memberName 是修改人姓名。无法核实名称时显示缺失提示，不回退到账号。

DetailDaily 的 fields 按权限提供 phone、identity.kind、bank.holder、probationEnd、identity.missing / bank.missing（值为字符串 true）、identity.clearedOn / bank.clearedOn 和 identity.dueOn / bank.dueOn（业务日）。仅今日在职行使用现值。identity.number 和 bank.number 不在 fields 中，改在 `masked` 给后四位。actions 还可包含 note、changePhone、requestName、requestIdentity、requestCard、MERGE、SPLIT。资料办理使用 personId，任职办理使用 employmentNo。发起和审批均由原接口再核权限。

保存时将 noteTarget 原样放入 SavePersonnelNote.daily，不传旧 target，另传 requestId、expectedVersion（noteVersion）、updateMask=note 和 note 或 clear、confirm。冲突时以原详情重读，快照失效则重查列表。photoTargets 逐件给出 caseId、assetId、edition、category。ViewEntryMaterial 与 AckEntryMaterialView 都传前三个编号和 daily（原详情查询含 snapshot、key），已展示再回传 readKey。普通读取没有原件权。过了清除日的原件不再出现在 `photos`、`photoTargets`，因未结清而暂缓的也一样，原来的定位查看时返回 403。清除后才有 `identity.clearedOn`、`bank.clearedOn`。

日名册的列表、详情和导出按查询日核对已获批的离职安排。最后工作日仍在册，次日起该工作的主岗、兼岗和支援均不计入在职人数、工作数和任职段数，无需等待停权任务。改期或取消生效前沿用原日期。确认前只在离职列表显示“已过最后工作日，待确认”，不进入已离职页签，也不释放编制。

ListDaily 返回实际查询日 day、当前页签获权选项 filters[company/store/department/position/status].options（编号到中文名，编号原样传回）和全部命中行可导出的列 exportFields。partialExportFields 只列相同筛选和快照下部分行有权的列，不返回行数或对应门店。缩小筛选再查，整批受理仍要求每行有权。行 actions 中 DETAIL 打开详情，VIEW_ENTRY 按 caseId 查看原入职单，REHIRE 重新入职。names.status 为状态中文名。

`POST /admin/v1/enterprise-personnel-daily/{list,detail,export}` 沿用原请求、编号和错误。DailyRosterLine 的 `names` 只提供 fields 已授权的 company、store、department、position、payGroup、relation 对应名称。supportNames 与 support 同序。查询 filters 仍传编号，组织按 day 当日版本，岗位取企业核准名称。文件按相同条件筛选后只写名称，缺名称显示“名称未设置”。

授权目录的每个账套可增配 `"payGroups":[{"id":"g","name":"月薪组"}],"worksites":[{"id":"s","name":"东区"}]`，编号使用原业务编码文本，同类不重复，缺段兼容旧文件，缺号、重号或空名称拒绝加载。先升级程序再换目录，两个名称段只展示当前值，不授予权限。

### 员工详情

`POST /admin/v1/enterprise-personnel-daily/detail` 使用 list 原条件、snapshot 和 key。items 的唯一一行返回 posts（当日获权主岗、兼岗、支援）和 events（按起日倒序的工作段记录）。每项有 kind、from、lastDay（含当日，长期为空）、fields 和 names，历史项含 handler。只返回有权的记录，不提示隐藏条数。

salary 固定不返回，有工资查看权且有金额时 `masked` 中有 `salary`，值为空。salaryUnit、currency 为单位和币种，照常返回，photos 只给可查阅的照片类别，无地址。noteVersion 为十进制文本，note 为获权的备注。companies 仅多家公司均可见时提供，键是当前快照内可重新请求 detail 的不透明 key，值为公司名称。actions 为按当前办理授权可发起的动作，包括 regularize、promote、relation_change、pay_change、transfer、secondment、exit，执行时重验。资料无权时省略，当前页无权返回 403 `PER_FORBIDDEN`，快照已变返回 409 `PER_CONFLICT`，请刷新名册后重试。

<a id="reveal"></a>`masked` 列出有权查看且有内容的项目，没有列出的不提示原因。

| 项目 | `masked` 中的值 | 页面显示 |
| --- | --- | --- |
| `identity.number`、`bank.number` | 后四位。号码不足 8 位时为空 | `•••• 1234`，为空时 `••••••` |
| `salary` | 空，不给任何数字 | `••••••` |

打开详情不写这三项的查看记录。点「查看」时用 `POST /admin/v1/enterprise-personnel-daily/reveal`，`target` 原样传打开详情的整组查询（含 snapshot、key，不带 accessOnly、fields、requestId），`item` 一次一项。后台重新定位、重新核权、写入 `hcm_per_view_log`（用途 `DETAIL`，类别 `ID`、`CARD` 或 `SALARY`），再返回 `item` 和 `value`，全部在同一事务。每次成功多一条记录。记录写在当前账套，登记资料的原单也在当前账套时才写 `case_id`，否则留空。

| 返回 | 情形 | 页面处理 |
| --- | --- | --- |
| 400 `PER_INVALID` | 名单外的项目、一次多项、缺少定位或带有其他用途的参数 | 不重试 |
| 403 `PER_FORBIDDEN` | 没有这一项的查看权、定位不属于本人。看以前日期的工资另需「历史工资」权限 | 清除详情 |
| 409 `PER_CONFLICT` | 名册已变，或这一项已没有内容 | 提示重新打开详情 |
| 503 `PER_UNAVAILABLE` | 查看记录没有写入或提交失败 | 不显示内容，提示重试 |

完整内容只放在当前页面里，不进地址和浏览器存储。关页、换人、切换公司、换账套、切到后台、权限变化或显示满一分钟，都重新遮住，再看要重新请求，并再留一条记录。

换工资卡、改证件时，旧号码只作对照，提交内容不得带遮住的文字。证件号码含 `*`、`•` 等遮住符号时拒绝，银行卡号只收数字。页面拿不到完整旧号，新旧是否相同由[后端核对](PER-profile-material.md#same-number)。

### 入职单详情

`POST /admin/v1/my-entry/read` 沿用十进制文本 caseId 和本人登录。offer.names 按入职日返回获权公司、门店、部门、岗位、地点、上级及用工类型的名称。mode 区分 SELF 和 PROXY，handler 为经办人，records 按时间升序只列本人公开的 at（RFC3339）和 action。本人不返回工资组、编制、同名核对和审批意见。已取消时仍只返回原有状态提示。非本人单据按既有规则返回 404 `PER_NOT_FOUND`。

`POST /admin/v1/enterprise-personnel-verify/read` 使用原 caseId 和 purpose。VERIFY、PROXY、APPROVAL 按本次职责和字段授权回读 arrangement、names、records、progress、waiting、handler。arrangement 中 company、store、department、position、worksite、supervisor、relation、payGroup 保留业务编码，组织号用十进制文本，date 和 probationEnd 用 YYYY-MM-DD，salary 为十进制金额文本，unit、currency 为单位和币种。入职审批的 `arrangement`、`names` 直接取自核验读取，限当前审批任务实际选中的授权。普通 `SELF` 原单有本人填报提交记录时 `confirmation` 显示“本人已提交”，重开待确认和代录仍单独核对本人回应。审批页 bankVerification 只显示“已核验”，不提供卡号、卡照片或识别内容，登记表和其他材料仅保留通过状态。records 可另含 handler，不传审计原文。未授权目的仍返回 403 `PER_FORBIDDEN`。

`entries/list` 的 `situation` 按当前经办权限追加本单待补项目、退回说明和有疑问的比对项。动作 `VIEW` 使用 `purpose=DETAIL`，仅有列表权限时只给进度。`EDIT_JOB` 用 `purpose=EDIT_JOB` 读取 `target` 和完整 `arrangement`，含 `seat`（COUNT 或 EXEMPT）、`exemptReason`、`noProbation`（文本 true 或 false）、`probationEnd`、`salary`、`payGroup` 和已核准的岗位安排。`WITNESS` 另核当面核对权，`REFILL` 另核重开及工资权限。执行时均复核原动作。

经办 HR 在 `POST /admin/v1/enterprise-personnel-verify/read` 中以 `caseId` 和 `purpose=DETAIL` 读取当前可见安排、进度和办理记录。只有当前经办绑定且具备相应阶段操作和字段权限，才能取得 `reasons` 中该项的退回说明。该用途不给原件入口或识别读数。员工在 `POST /admin/v1/my-entry/read` 读取本人退回说明，同项多条按顺序换行。在用资料要本人核对的项目列在 `confirm`，值是要确认的版次。待填写时只是沿用，`reasons` 不附说明；原工作已截止或资料在送交后换过的，`reasons` 分别写明。说明均不含审批内部意见。该用途的 `arrangement` 不含 `salary`，有权时在 `masked` 中标示，已取消的单子用 `masked` 给证件号码和卡号的后四位。查看完整内容时再传 `reveal`（在办单只认 `salary`，已取消单只认 `identity.number`、`bank.number`），返回 `target`、`stage` 和这一项，并留一条查看记录。其他用途带 `reveal` 返回 400 `PER_INVALID`，核验、代录、当面核对、审批和到岗照旧直接返回完整内容。资料已清除后，本人和核验资料页的 `cleared` 按获权字段返回“已清除 YYYY-MM-DD”，不再展示原值。

到岗确认人用同一读取入口 `POST /admin/v1/enterprise-personnel-verify/read`，传 `caseId` 和 `purpose=ARRIVAL`。仅本人获准确认的待到岗原单可读。返回 `target、stage、mode、confirmation`，`values` 只含姓名、手机号、证件类型和号码，`originals` 只定位证件照，查看与展示回执仍走 `material/view`、`material/shown`。门店、岗位、日期、用工类型由 `arrangement` 和 `names` 展示。改期已落实的，`arrangement.date` 返回落实后的新日期，与列表一致，到岗按这一天对照。不返回工资、银行卡、识别内容和内部办理记录。无权或办理窗口已关闭时不得继续查验，403 返回列表，409 刷新状态。

### 入职核验识别读数

`POST /admin/v1/enterprise-personnel-verify/read` 沿用十进制文本 caseId。仅 purpose 为 VERIFY、仍在当次核验且具有原件和字段权限的当前经办 HR 可收到 recognizedValues，键与 items.item 相同。填写内容仍在 values，机器提示仍在 recognitionHint，未取得读数时 recognitionMessage 提示“请人工核对”。每次读取在同一事务批量登记 view_log，核验人或版本已失效时拒绝读取。普通状态、代录、见证和审批均不返回 recognizedValues，目的越权返回 403 `PER_FORBIDDEN`。

图 34 使用 `POST /admin/v1/enterprise-personnel-daily/list`，请求示例 `{"day":"2026-12-28","tab":"EXITED","page":1,"size":20}`。按 PRD 6.3、6.12，已确认离职且最后工作日早于查询日的代表工作，在日期获权时返回 `items[].fields.lastDay`（YYYY-MM-DD），在名册动作和当前门店矩阵都允许时返回 `items[].fields.exitReason`（中文原因类别）。初始设置下经办 HR 可看，门店负责人不可看。缺少有效离职安排或无权时省略原因，不返回离职说明。该列不扩展导出权限。

<a id="messages"></a>

## 字段表

按同版 OpenAPI 的消息名排列。无类型后缀表示字符串，64 位编号和版本原样保留为字符串。`int32`、`uint32` 为 JSON 整数，`boolean` 为布尔值，`bytes` 为 Base64 字符串，`[]` 表示数组，`map<T>` 的键为字符串。其余类型在表中按同名消息继续查找。字段可用性由当前动作、阶段与授权决定。

### A

| 消息 | 字段 |
| --- | --- |
| <a id="msg-activationconsumereply"></a>`ActivationConsumeReply` | `used boolean` |
| <a id="msg-activationconsumerequest"></a>`ActivationConsumeRequest` | `issueNo`、`token`、`password`、`requestId` |
| <a id="msg-activationissuereply"></a>`ActivationIssueReply` | `issueNo`、`token`、`expiresAt` |
| <a id="msg-activationissuerequest"></a>`ActivationIssueRequest` | `userId uint32`、`requestId` |
| <a id="msg-activationresultreply"></a>`ActivationResultReply` | `status`、`issueNo`、`usedAt`、`expiresAt` |
| <a id="msg-activationresultrequest"></a>`ActivationResultRequest` | `userId uint32` |
| <a id="msg-approvaloriginalviewack"></a>`ApprovalOriginalViewAck` | `caseId`、`assetId`、`edition`、`readKey` |
| <a id="msg-approvaloriginalviewrequest"></a>`ApprovalOriginalViewRequest` | `caseId`、`assetId`、`edition` |

### C

| 消息 | 字段 |
| --- | --- |
| <a id="msg-cardbasisreply"></a>`CardBasisReply` | `personId`、`basis`、`profileId`、`edition`、`bank`、`masked`、`holder`、`photoId`、`photoEdition`、`pending boolean`、`materials EntryOriginalRef[]` |
| <a id="msg-cardbasisrequest"></a>`CardBasisRequest` | `personId` |
| <a id="msg-cardconfirmreply"></a>`CardConfirmReply` | `state`、`profileId`、`edition` |
| <a id="msg-cardconfirmrequest"></a>`CardConfirmRequest` | `personId`、`requestId`、`reviewId`、`generation int32`、`basis`、`proof`、`photoViewed boolean`、`recognition`、`explanation`、`otherOwner boolean`、`ownerConfirmed boolean` |
| <a id="msg-carddisplayreply"></a>`CardDisplayReply` | `state` |
| <a id="msg-carddisplayrequest"></a>`CardDisplayRequest` | `personId`、`reviewId`、`generation int32`、`viewKey` |
| <a id="msg-cardphotoreply"></a>`CardPhotoReply` | `content bytes`、`viewKey`、`photoId`、`photoEdition`、`bank`、`number`、`oldBank`、`oldNumber` |
| <a id="msg-cardphotorequest"></a>`CardPhotoRequest` | `personId`、`reviewId`、`generation int32` |
| <a id="msg-cardreturnreply"></a>`CardReturnReply` | `state`、`reviewId` |
| <a id="msg-cardreturnrequest"></a>`CardReturnRequest` | `personId`、`requestId`、`reviewId`、`generation int32`、`basis`、`reason` |
| <a id="msg-cardreviewdecision"></a>`CardReviewDecision` | `reviewId`、`generation int32`、`state`、`reason` |
| <a id="msg-cardreviewitem"></a>`CardReviewItem` | `reviewId`、`generation int32`、`personId`、`state`、`bank`、`masked`、`submittedAt`、`basis`、`recognitionHints map<string>` |
| <a id="msg-cardreviewlistreply"></a>`CardReviewListReply` | `items CardReviewItem[]`、`decision CardReviewDecision` |
| <a id="msg-cardreviewquery"></a>`CardReviewQuery` | `personId`、`reviewId`、`generation int32` |
| <a id="msg-cardsubmitreply"></a>`CardSubmitReply` | `state`、`reviewId`、`generation int32` |
| <a id="msg-cardsubmitrequest"></a>`CardSubmitRequest` | `personId`、`requestId`、`basis`、`bank`、`number`、`holder`、`photoId`、`photoEdition`、`reason` |

### D

| 消息 | 字段 |
| --- | --- |
| <a id="msg-dailyphoto"></a>`DailyPhoto` | `caseId`、`assetId`、`edition`、`category` |
| <a id="msg-dailypost"></a>`DailyPost` | `kind`、`from`、`lastDay`、`fields map<string>`、`names map<string>`、`handler`、`segmentNo`、`fte`（当日可见的在职段）、`moveType`（历史任职变动名称） |
| <a id="msg-dailyrecorddraft"></a>`DailyRecordDraft` | `caseId`、`revisionId`、`revisionNo`、`version`、`kind`、`fromNumber`、`toNumber` |
| <a id="msg-dailyrevealreply"></a>`DailyRevealReply` | `item`、`value` |
| <a id="msg-dailyrevealrequest"></a>`DailyRevealRequest` | `target DailyRosterRequest`、`item`（`identity.number`、`bank.number` 或 `salary`） |
| <a id="msg-dailyrosterline"></a>`DailyRosterLine` | `key`、`fields map<string>`、`progress`、`multiple boolean`、`reentering boolean`、`support string[]`、`names map<string>`、`supportNames string[]`、`posts DailyPost[]`、`events DailyPost[]`、`salary`、`salaryUnit`、`currency`、`photos string[]`、`noteVersion`、`note`、`companies map<string>`、`actions string[]`、`caseId`、`noteTarget DailyRosterRequest`、`personId`、`photoTargets DailyPhoto[]`、`employmentNo`、`personNo`、`recordObjectId`、`splitRevisions map<string>`、`recordDrafts DailyRecordDraft[]`、`employmentVersion`、`actionObjects map<string,string>`（按工作动作取获权门店对象）、`exitOptions ExitOptions`、`masked map<string>`（遮住的项目，仅详情） |
| <a id="msg-dailyoptions"></a>`DailyOptions` | `options map<string>` |
| <a id="msg-dailyrosterreply"></a>`DailyRosterReply` | `snapshot`、`items DailyRosterLine[]`、`total int32`、`jobs int32`、`segments int32`、`page int32`、`reset boolean`、`fte`、`day`、`filters map<DailyOptions>`、`exportFields string[]`、`partialExportFields string[]`、`accessVersion`（仅详情） |
| <a id="msg-dailyrosterrequest"></a>`DailyRosterRequest` | `day`、`tab`、`search`、`orderBy`、`descending boolean`、`page int32`、`size int32`、`snapshot`、`filters map<string>`、`key`、`fields string[]`、`requestId`、`accessOnly boolean`（仅详情） |
| <a id="msg-deskquery"></a>`DeskQuery` | `tab`、`page int32`、`pageSize int32`、`snapshot`、`keyword`、`matter`、`storeId`、`from`、`to` |
| <a id="msg-directoryitem"></a>`DirectoryItem` | `id uint32`、`name`、`code`、`type`、`status`、`description`、`parentId uint32`、`leaderId uint32`、`orgUnitId uint32`、`sortOrder uint32`、`headcount uint32`、`path`、`leaderName`、`orgUnitName`、`version`、`isLegalEntity boolean`、`registrationNumber`、`taxId`、`address`、`phone`、`email`、`username`、`realname`、`password`、`orgUnitIds uint32[]`、`positionIds uint32[]`、`roleIds uint32[]`、`permissionIds uint32[]`、`memberIds uint32[]`、`protected boolean`、`primaryPositionId uint32` |
| <a id="msg-directorylist"></a>`DirectoryList` | `items DirectoryItem[]`、`total`、`rootCount` |
| <a id="msg-directoryreceipt"></a>`DirectoryReceipt` | `id uint32`、`version` |

### E

| 消息 | 字段 |
| --- | --- |
| <a id="msg-empty"></a>`Empty` | 空消息 |
| <a id="msg-entryarrangementchange"></a>`EntryArrangementChange` | `target EntryVerifyTarget`、`terms PersonnelIssueTerms`、`requestId` |
| <a id="msg-entryarrangementresult"></a>`EntryArrangementResult` | `target EntryVerifyTarget`、`stage` |
| <a id="msg-entrydisputeresolverequest"></a>`EntryDisputeResolveRequest` | `target EntryVerifyTarget`、`requestId`、`reason`、`wrong boolean` |
| <a id="msg-entryreturnitem"></a>`EntryReturnItem` | `item`、`generation int32`、`readKey`、`explanation`、`otherOwner boolean` |
| <a id="msg-entryitemverifyrequest"></a>`EntryItemVerifyRequest` | `target EntryVerifyTarget`、`requestId`、`item`、`generation int32`、`pass boolean`、`verified boolean`、`readKey`、`explanation`、`otherOwner boolean`、`ownerConfirmed boolean`、`expired boolean`、`returns EntryReturnItem[]`、`retryRecognition boolean` |
| <a id="msg-entryloginquery"></a>`EntryLoginQuery` | `store`、`login`、`registration`、`company`、`name`、`rehireEmploymentNo` |
| <a id="msg-entryloginresult"></a>`EntryLoginResult` | `state`、`registration`、`binding`、`eligibleFrom` |
| <a id="msg-entrymaterialbody"></a>`EntryMaterialBody` | `content bytes`、`mediaType`、`extension`、`readKey` |
| <a id="msg-entrymaterialviewack"></a>`EntryMaterialViewAck` | `caseId`、`assetId`、`edition`、`readKey`、`daily DailyRosterRequest` |
| <a id="msg-entrymaterialviewrequest"></a>`EntryMaterialViewRequest` | `caseId`、`assetId`、`edition`、`daily DailyRosterRequest` |
| <a id="msg-entryoriginalref"></a>`EntryOriginalRef` | `assetId`、`edition`、`category`、`sequence int32` |
| <a id="msg-entryownershipreply"></a>`EntryOwnershipReply` | `state`、`receipt`、`revisionId`、`version`、`message`、`conclusion`、`originalUserId uint32`、`suspendedUserId uint32`、`reason` |
| <a id="msg-entryownershiprequest"></a>`EntryOwnershipRequest` | `caseId`、`revisionId`、`version`、`requestId`、`action`、`previous`、`reason`、`conclusion`、`originalUserId uint32`、`documentChecked boolean`、`historyChecked boolean`、`ownershipChecked boolean` |
| <a id="msg-entrypagecontent"></a>`EntryPageContent` | `terms PersonnelIssueTerms`、`login`、`name`、`mode`、`proxyKind`、`proxyDetail`、`rehireEmploymentNo` |
| <a id="msg-entrypagedraftreply"></a>`EntryPageDraftReply` | `caseId`、`registration`、`target PersonnelDraftRequest`、`content EntryPageContent`、`message`、`editable string[]`（与保存、发单同一资料矩阵，键名同正文及 terms 内栏位） |
| <a id="msg-entrypagedraftrequest"></a>`EntryPageDraftRequest` | `requestId`、`target PersonnelDraftRequest`、`content EntryPageContent` |
| <a id="msg-entrypagerecord"></a>`EntryPageRecord` | `at`、`action`、`handler` |
| <a id="msg-entrypayoption"></a>`EntryPayOption` | `group`、`name`、`currency`、`unit`、`policyKey` |
| <a id="msg-entrypostoption"></a>`EntryPostOption` | `position`、`positionName`、`department`、`departmentName`、`worksite`、`worksiteName`、`store`、`storeName`、`limit int32`、`used int32`、`held int32`、`free int32`、`canExempt boolean`、`suggested string[]`、`supervisor`、`chooseSupervisor boolean`、`candidates string[]`、`organizationPath`、`managers EntryManagerOption[]` |
| <a id="msg-entrymanageroption"></a>`EntryManagerOption` | `key`、`name`、`position`、`positionName` |
| <a id="msg-entryscopeoption"></a>`EntryScopeOption` | `company`、`companyName`、`store`、`storeName`、`editable string[]`（该门店可填写栏位） |
| <a id="msg-entrypostpage"></a>`EntryPostPage` | `items EntryPostOption[]`、`total uint32`、`page uint32`、`pageSize uint32`、`groups EntryPayOption[]`、`scopes EntryScopeOption[]`、`editable string[]`（当前选店可填写栏位）、`scopeObjects map<string,string>`（scopesOnly 时门店键对应授权对象） |
| <a id="msg-entrypostquery"></a>`EntryPostQuery` | `company`、`store`、`day`、`employment`、`page uint32`、`pageSize uint32`、`scopesOnly boolean` |
| <a id="msg-entryproxyreason"></a>`EntryProxyReason` | `kind`、`detail` |
| <a id="msg-entryproxysaverequest"></a>`EntryProxySaveRequest` | `target EntryVerifyTarget`、`requestId`、`submit boolean`、`updateMask string[]`、`values map<string>`、`checked map<string>`、`correctionReason` |
| <a id="msg-entryproxyswitchrequest"></a>`EntryProxySwitchRequest` | `target EntryVerifyTarget`、`requestId`、`proxy boolean`、`reason EntryProxyReason` |
| <a id="msg-entryproxyuploadreply"></a>`EntryProxyUploadReply` | `uploadId`、`commandId`、`received int32`、`state`、`assetId`、`assetEdition` |
| <a id="msg-entryproxyuploadrequest"></a>`EntryProxyUploadRequest` | `target EntryVerifyTarget`、`requestId`、`phase`、`category`、`sequence int32`、`edition`、`extension`、`size`、`digest`、`ordinal int32`、`content bytes`、`partDigest` |
| <a id="msg-entryreissuereply"></a>`EntryReissueReply` | `newCaseId` |
| <a id="msg-entryreissuerequest"></a>`EntryReissueRequest` | `caseId`、`endVersion`、`requestId` |
| <a id="msg-entryverificationview"></a>`EntryVerificationView` | `target EntryVerifyTarget`、`stage`、`mode`、`confirmation`、`dispute`、`items EntryVerifyItemView[]`、`originals EntryOriginalRef[]`、`values map<string>`、`disputed string[]`、`checked map<string>`、`recognizedValues map<string>`、`recognitionMessage`、`arrangement map<string>`、`names map<string>`、`records EntryPageRecord[]`、`progress`、`waiting`、`handler`、`bankVerification`、`reasons map<string>`、`cleared map<string>`、`employeeName`、`phone`、`proxyReason`、`proxyDetail`、`editable string[]`、`categories string[]`、`hints map<string>`、`revisionNo`、`expectedVersion`、`actions string[]`、`submittedAt`、`positionFree int32`、`approvalReason`、`numberStatus`、`duplicate`、`duplicateActions string[]`、`blockers string[]`、`generation int32`、`identityNumber`、`identityKind`、`zone`、`masked map<string>`（仅 `DETAIL`） |
| <a id="msg-entryverifyitemview"></a>`EntryVerifyItemView` | `item`、`generation int32`、`state`、`verdict`、`explanation`、`decidedAt`、`manual boolean`、`recognitionHint`、`reviewer`、`previousReason`、`canReturn boolean` |
| <a id="msg-entryverifyreadrequest"></a>`EntryVerifyReadRequest` | `caseId`、`purpose`、`reveal`（仅 `DETAIL`，一次一项） |
| <a id="msg-entryverifyreceipt"></a>`EntryVerifyReceipt` | `target EntryVerifyTarget`、`stage`、`mode`、`confirmation` |
| <a id="msg-entryverifytarget"></a>`EntryVerifyTarget` | `caseId`、`revisionId`、`version`、`fillEpoch` |
| <a id="msg-entrywitnessitem"></a>`EntryWitnessItem` | `generation int32`、`readKey` |
| <a id="msg-entrywitnessrequest"></a>`EntryWitnessRequest` | `target EntryVerifyTarget`、`requestId`、`loginReason`、`items map<EntryWitnessItem>`、`acknowledged map<int32>` |
| <a id="msg-exithandover"></a>`ExitHandover` | `title`、`owner`、`completed boolean`、`note` |

### F

| 消息 | 字段 |
| --- | --- |
| <a id="msg-fieldcompany"></a>`FieldCompany` | `companyKey`、`name`、`stores FieldStore[]` |
| <a id="msg-fieldstore"></a>`FieldStore` | `orgId uint32`、`name` |
| <a id="msg-fieldpermission"></a>`FieldPermission` | `duty`、`field`、`editable bool`、`reason`、`allowed string[]`（none、read、write 中保存校验允许的值） |
| <a id="msg-stewardmember"></a>`StewardMember` | `memberId uint32`、`name`、`store` |
| <a id="msg-stewardrecord"></a>`StewardRecord` | `companyKey`、`companyName`、`actorId uint32`、`actorName`、`changedAt`、`reason`、`added StewardMember[]`、`removed StewardMember[]` |
| <a id="msg-fieldchange"></a>`FieldChange` | `scope FieldScope`、`data FieldColumn[]`、`mode`、`companyVersion`、`storeVersion`、`updateMask`、`proof`、`requestKey`、`reason` |
| <a id="msg-fieldcolumn"></a>`FieldColumn` | `duty`、`cells map<string>` |
| <a id="msg-fielddifference"></a>`FieldDifference` | `duty`、`field`、`before`、`after` |
| <a id="msg-fieldhistorypage"></a>`FieldHistoryPage` | `items FieldRecord[]`、`total` |
| <a id="msg-fieldhistoryquery"></a>`FieldHistoryQuery` | `scope FieldScope`、`duty`、`field`、`memberId uint32`、`before`、`after`、`reason`、`from`、`until`、`page uint32`、`pageSize uint32` |
| <a id="msg-fieldnoticelist"></a>`FieldNoticeList` | `changedAt string[]` |
| <a id="msg-fieldpreview"></a>`FieldPreview` | `data FieldColumn[]`、`mode`、`companyVersion`、`storeVersion`、`differences FieldDifference[]`、`affected uint32[]`、`unchanged uint32[]`、`inProgress uint32`、`blocked uint32`、`proof`、`commandId`、`mandatoryViolation boolean`、`eligible uint32`、`permissions FieldPermission[]`、`companies FieldCompany[]` |
| <a id="msg-fieldrecord"></a>`FieldRecord` | `commandId`、`changedAt`、`memberId uint32`、`reason`、`mode`、`differences FieldDifference[]`、`affected uint32[]`、`companyVersion`、`storeVersion`、`memberName` |
| <a id="msg-fieldscope"></a>`FieldScope` | `companyKey`、`orgId uint32`、`catalogOnly bool` |
| <a id="msg-fixedrule"></a>`FixedRule` | `id`、`business`、`objectId`、`from`、`until`、`nodes FlowTarget[]`、`revision int32`、`name` |
| <a id="msg-flowtarget"></a>`FlowTarget` | `mode`、`personKey`、`roleId uint32` |

### I

| 消息 | 字段 |
| --- | --- |
| <a id="msg-intakeissue"></a>`IntakeIssue` | `row int32`、`column int32`、`problem`、`fix` |
| <a id="msg-intakeoption"></a>`IntakeOption` | `objectId`、`store`、`storeName`、`kind`、`company`、`templateKey` |
| <a id="msg-intakebatch"></a>`IntakeBatch` | `objectId`、`requestId`、`templateKey`、`state`、`firstAt`、`deadline` |
| <a id="msg-intakeline"></a>`IntakeLine` | `row int32`、`key`、`state`、`caseId`、`shortage boolean`、`needSupervisor boolean`、`name`、`storeName`、`positionName`、`start`、`registration` |
| <a id="msg-intakereply"></a>`IntakeReply` | `state`、`content bytes`、`snapshot`、`received int32`、`lines IntakeLine[]`、`firstAt`、`deadline`、`issues IntakeIssue[]`、`options IntakeOption[]`、`batches IntakeBatch[]` |
| <a id="msg-intakerequest"></a>`IntakeRequest` | `objectId`、`requestId`、`templateKey`、`count int32`、`size`、`digest`、`ordinal int32`、`content bytes`、`snapshot`、`keys string[]`、`verifiedNewRegistrations string[]`、`optionsOnly boolean` |

### L

| 消息 | 字段 |
| --- | --- |
| <a id="msg-loginrequest"></a>`LoginRequest` | `username`、`password`、`grant_type` |

### M

| 消息 | 字段 |
| --- | --- |
| <a id="msg-myentriesquery"></a>`MyEntriesQuery` | `page uint32`、`pageSize uint32` |
| <a id="msg-myentriesreply"></a>`MyEntriesReply` | `items MyEntryStatus[]`、`total` |
| <a id="msg-myentryanswer"></a>`MyEntryAnswer` | `caseId`、`requestId`、`revision`、`version`、`epoch`、`action`、`fields string[]`、`reason` |
| <a id="msg-myentryanswerreply"></a>`MyEntryAnswerReply` | `caseId`、`version`、`state` |
| <a id="msg-myentrychange"></a>`MyEntryChange` | `caseId`、`requestId`、`revision`、`version`、`epoch`、`action`、`mask string[]`、`values map<string>`、`confirm map<string>`、`truth boolean` |
| <a id="msg-myentryoffer"></a>`MyEntryOffer` | `company`、`store`、`position`、`department`、`worksite`、`supervisor`、`employment`、`start`、`previousStart`、`probationEnd`、`noProbation boolean`、`amount`、`currency`、`unit`、`names map<string>` |
| <a id="msg-myentryquery"></a>`MyEntryQuery` | `caseId` |
| <a id="msg-myentryreceipt"></a>`MyEntryReceipt` | `caseId`、`version`、`stage` |
| <a id="msg-myentrystatus"></a>`MyEntryStatus` | `caseId`、`accessState` |
| <a id="msg-myentrymaterial"></a>`MyEntryMaterial` | `category`、`sequence int32`、`edition`、`status`（SUBMITTED 已交）、`assetId` |
| <a id="msg-myentryupload"></a>`MyEntryUpload` | `caseId`、`requestId`、`revision`、`version`、`epoch`、`phase`、`category`、`edition`、`sequence int32`、`extension`、`size`、`digest`、`ordinal int32`、`content bytes`、`partDigest`、`assetId`、`readKey` |
| <a id="msg-myentryuploadreply"></a>`MyEntryUploadReply` | `uploadId`、`commandId`、`received int32`、`state`、`assetId`、`assetEdition`、`readKey`、`extension`、`content bytes` |
| <a id="msg-myentryview"></a>`MyEntryView` | `caseId`、`revision`、`version`、`epoch`、`stage`、`message`、`next`、`actions string[]`、`staff`、`offer MyEntryOffer`、`allowed string[]`、`values map<string>`、`reasons map<string>`、`confirm map<string>`、`records EntryPageRecord[]`、`handler`、`mode`、`cleared map<string>`、`materials MyEntryMaterial[]`、`hints map<string>`（一致、不一致、看不清、不可用）、`proxyAt`（RFC3339）、`answerState`（UNCONFIRMED 待确认、CONFIRMED 已确认、DISPUTED 已报错、UPHELD 核实无误、CORRECTED 已更正、REOPEN 待重核、WITNESSED 当面核对，共用资料沿用 CHECK、ACCEPT）。本人无代录原因及说明权限 |
| <a id="msg-myentryviewquery"></a>`MyEntryViewQuery` | `caseId` |
| <a id="msg-myprofilereply"></a>`MyProfileReply` | `linked boolean`（账号是否关联员工档案）、`name`、`jobs MyProfileJob[]`（每份在职工作一组，没有在职工作时为空） |
| <a id="msg-myprofilejob"></a>`MyProfileJob` | `company`、`staffNo`、`department`、`store`、`position`、`supervisor`（直属上级姓名，没有时为空）、`relation`（用工类型）、`status`、`hiredOn`（入职日期）。工资、证件、银行卡、照片和手机号不读取也不返回 |

### N

| 消息 | 字段 |
| --- | --- |
| <a id="msg-namecandidate"></a>`NameCandidate` | `candidateId`、`version`、`displayName`、`personNo` |
| <a id="msg-namedecision"></a>`NameDecision` | `reviewId`、`expected`、`generation int32`、`candidateId`、`verdict`、`reason`、`requestId` |
| <a id="msg-namedecisionreply"></a>`NameDecisionReply` | `task NameTask` |
| <a id="msg-namedocument"></a>`NameDocument` | `category`、`extension`、`content bytes` |
| <a id="msg-nameemployment"></a>`NameEmployment` | `employmentNo`、`validFrom`、`validUntil` |
| <a id="msg-nameoriginal"></a>`NameOriginal` | `content bytes`、`readKey` |
| <a id="msg-nameoriginalquery"></a>`NameOriginalQuery` | `reviewId`、`candidateId`、`assetId` |
| <a id="msg-nameoriginalref"></a>`NameOriginalRef` | `assetId`、`edition`、`category`、`candidate boolean` |
| <a id="msg-namerosterdetail"></a>`NameRosterDetail` | `source`、`sourceRevision`、`comparison`、`history NameEmployment[]`、`subjectPhotoState`、`candidatePhotoState` |
| <a id="msg-namesupplement"></a>`NameSupplement` | `reviewId`、`expected`、`generation int32`、`basis` |
| <a id="msg-nametask"></a>`NameTask` | `reviewId`、`caseId`、`revisionId`、`generation int32`、`state`、`candidateId`、`verdict`、`version`、`candidates NameCandidate[]`、`originals NameOriginalRef[]`、`roster NameRosterDetail`、`supplementReason`、`supplementBasis`、`documentRequired boolean`、`subjectFields / candidateFields map<string,string>`（仅详情按本人和当前候选分别返回 `name` 及仍获准读取的 `identity.number`） |
| <a id="msg-nametaskpage"></a>`NameTaskPage` | `items NameTask[]`、`caseId`、`revisionNo`、`version`、`generation int32` |
| <a id="msg-nametaskquery"></a>`NameTaskQuery` | `reviewId`、`supplementCaseId`、`supplementGroupId` |

### O

| 消息 | 字段 |
| --- | --- |
| <a id="msg-oldstaffdecision"></a>`OldStaffDecision` | `revisionId`、`expectedVersion`、`requestId`、`decision`、`readKey`、`person boolean`、`company boolean`、`history boolean`、`number boolean` |
| <a id="msg-oldstaffpage"></a>`OldStaffPage` | `items OldStaffReply[]`、`total` |
| <a id="msg-oldstaffpreparation"></a>`OldStaffPreparation` | `issue PersonnelIssueRequest`、`company`、`store`、`formerName`、`number`、`from`、`until`、`note`、`requestId`、`extension`、`size`、`digest`、`previousId` |
| <a id="msg-oldstaffquery"></a>`OldStaffQuery` | `name`、`page uint32`、`pageSize uint32`、`mine boolean` |
| <a id="msg-oldstafforiginal"></a>`OldStaffOriginal` | `registration`、`login`、`name`、`mode`、`proxyKind`、`proxyDetail`、`terms OldStaffTerms`、`requestId`、`confirmed boolean`、`rehireEmploymentNo` |
| <a id="msg-oldstaffterms"></a>`OldStaffTerms` | 与 `PersonnelIssueTerms` 同名同类型，仅返回原请求实际填写的字段 |
| <a id="msg-oldstaffreply"></a>`OldStaffReply` | `revisionId`、`version`、`state`、`proof`、`registration`、`name`、`formerName`、`company`、`store`、`from`、`until`、`number`、`note`、`readKey`、`content bytes`、`extension`、`companyName`、`storeName`、`issue OldStaffOriginal` |
| <a id="msg-oldstaffupload"></a>`OldStaffUpload` | `revisionId`、`expectedVersion`、`phase`、`ordinal int32`、`partDigest`、`content bytes` |
| <a id="msg-oldstaffview"></a>`OldStaffView` | `revisionId`、`expectedVersion`、`readKey`、`issueOnly boolean` |
| <a id="msg-openingcompanyrow"></a>`OpeningCompanyRow` | `fields` |
| <a id="msg-openingperson"></a>`OpeningPerson` | `groupId`、`snapshot`、`rows`、`sameName`、`returnReason` |
| <a id="msg-openingtask"></a>`OpeningTask` | `batchKey`、`title`、`submitter`、`submittedAt`、`people` |
| <a id="msg-openingissue"></a>`OpeningIssue` | `row`、`name`、`problem`、`fix` |
| <a id="msg-openingdetailreply"></a>`OpeningDetailReply` | `items`、`total`、`version` |
| <a id="msg-openinglistreply"></a>`OpeningListReply` | `items`、`total`、`version` |
| <a id="msg-openingpagerequest"></a>`OpeningPageRequest` | `objectId`、`page`、`size`、`batchKey`、`version`、`returned` |
| <a id="msg-openingtemplatereply"></a>`OpeningTemplateReply` | `content` |
| <a id="msg-openingtemplaterequest"></a>`OpeningTemplateRequest` | `objectId`、`templateKey`、`requestId` |
| <a id="msg-openingreply"></a>`OpeningReply` | `state`、`snapshot`、`groupId`、`total`、`eligible`、`invalid`、`issues`、`eligibleRows`、`batchKey` |
| <a id="msg-openingrequest"></a>`OpeningRequest` | `objectId`、`templateKey`、`requestId`、`content bytes`、`snapshot`、`groupId`、`decision`、`returnReason`、`firstRow` |
| <a id="msg-orgapplication"></a>`OrgApplication` | `approvalId`、`guardVersion`、`requestKey` |

### P

| 消息 | 字段 |
| --- | --- |
| <a id="msg-pagerevisionrequest"></a>`PageRevisionRequest` | `caseId`、`revisionId`、`revisionNo`、`expectedVersion`、`requestId`、`confirm boolean`、`move PersonnelMoveRequest`、`exit PersonnelExitIssue`、`assignment PersonnelAssignmentRequest`、`assignmentEnd PersonnelAssignmentEndRequest`、`relation PersonnelRelationRequest` |
| <a id="msg-personnelapprovalaction"></a>`PersonnelApprovalAction` | `resultOnly boolean`、`action`、`caseId`、`revisionNo`、`expectedVersion`、`generation int32`、`reason`、`requestId`、`proof`、`executionVersion`、`takeoverMemberId uint32`、`nameSupplements NameSupplement[]`、`nameDocument NameDocument`、`exitChange PersonnelExitChange` |
| <a id="msg-personnelapprovalreceipt"></a>`PersonnelApprovalReceipt` | `resultAction`、`caseId`、`revisionId`、`revisionNo`、`version`、`generation int32`、`state`、`proof`、`acceptNo`、`execution`、`segmentNo`、`data PersonnelDraftData`、`executionVersion`、`issue`、`termAxis`、`employmentNo`、`termValue`、`handoffId`、`effectiveOn`、`transferFrom PersonnelAssignmentView`、`transferTo PersonnelAssignmentView`、`handoverOnly boolean`、`receivingEmploymentNo`、`assignmentLast`、`exitItems PersonnelExitItem[]`、`resolutionItems PersonnelResolutionItem[]` |
| <a id="msg-personnelarrivaldetailreply"></a>`PersonnelArrivalDetailReply` | `caseId`、`state`、`actualDay`、`checkState`、`facts PersonnelArrivalFact[]`、`executionState`、`issue`、`lockBasis`、`blockDigest`、`version`、`businessDay`、`zone`、`actions string[]`、`takeoverRequired boolean`、`confirmedBy`、`releasedSeats boolean` |
| <a id="msg-personnelarrivaldetailrequest"></a>`PersonnelArrivalDetailRequest` | `caseId`、`resultOnly boolean`、`requestId` |
| <a id="msg-personnelarrivalfact"></a>`PersonnelArrivalFact` | `id`、`kind`、`edition`、`actualDay`、`inspected boolean`、`reportedDay`、`result`、`reason`、`actor`、`recordedAt`、`reference`、`priorId`、`pending boolean`、`requestId`、`actorName` |
| <a id="msg-personnelarrivalinspect"></a>`PersonnelArrivalInspect` | `caseId`、`arrivalId`、`expectedVersion`、`personSeen boolean`、`originalSeen boolean`、`match boolean`、`requestId`、`reason` |
| <a id="msg-personnelarrivalmessage"></a>`PersonnelArrivalMessage` | `caseId`、`expectedVersion`、`sourceRef`、`reportedDay`、`requestId` |
| <a id="msg-personnelarrivalnoticelist"></a>`PersonnelArrivalNoticeList` | `caseId`、`changedAt string[]` |
| <a id="msg-personnelarrivalobjection"></a>`PersonnelArrivalObjection` | `caseId`、`expectedVersion`、`kind`、`reason`、`requestId` |
| <a id="msg-personnelarrivalreceipt"></a>`PersonnelArrivalReceipt` | `arrivalId`、`edition`、`kind`、`state`、`actualDay`、`reportedDay`、`result`、`issue` |
| <a id="msg-personnelarrivalreport"></a>`PersonnelArrivalReport` | `caseId`、`expectedVersion`、`actualDay`、`sourceRef`、`requestId` |
| <a id="msg-personnelarrivalverify"></a>`PersonnelArrivalVerify` | `caseId`、`arrivalId`、`expectedVersion`、`result`、`reason`、`requestId` |
| <a id="msg-personnelassignmentendpreview"></a>`PersonnelAssignmentEndPreview` | `employmentNo`、`segmentNo`、`kind`、`originalLast`、`lastDay`、`releases PersonnelAssignmentEndRelease[]` |
| <a id="msg-personnelassignmentendrelease"></a>`PersonnelAssignmentEndRelease` | `quotaKey`、`from`、`until` |
| <a id="msg-personnelassignmentendrequest"></a>`PersonnelAssignmentEndRequest` | `requestId`、`objectId`、`employmentNo`、`expectedVersion`、`segmentNo`、`lastDay`、`reason` |
| <a id="msg-personnelassignmentrequest"></a>`PersonnelAssignmentRequest` | `requestId`、`objectId`、`employmentNo`、`expectedVersion`、`effectiveOn`、`reason`、`kind`、`targetObjectId`、`departmentId`、`positionKey`、`payGroup`、`lastDay`、`parentSegment`、`fte`（新增兼岗省略时按一份，免占不扣编制，显式零保持）、`occupy boolean`、`exemptReason` |
| <a id="msg-personnelassignmentview"></a>`PersonnelAssignmentView` | `company`、`store`、`position`、`worksite`、`quota`、`payGroup`、`segmentNo`、`shareKey`、`payor`、`effectiveOn` |
| <a id="msg-personnelcandidate"></a>`PersonnelCandidate` | `maskedName`、`maskedNumber`、`basis` |
| <a id="msg-personnelcandidates"></a>`PersonnelCandidates` | `items PersonnelCandidate[]` |
| <a id="msg-personnelcapabilitiesreply"></a>`PersonnelCapabilitiesReply` | `items PersonnelCapability[]`、`rosterEntries PersonnelRosterEntry[]` |
| <a id="msg-personnelcapability"></a>`PersonnelCapability` | `action`、`objectId`、`until` |
| <a id="msg-personnelcomparehandover"></a>`PersonnelCompareHandover` | `kind`、`state`、`owner`、`title`、`note` |
| <a id="msg-personnelcomparehistory"></a>`PersonnelCompareHistory` | `action`、`at`、`actor`、`opinion` |
| <a id="msg-personnelcomparepost"></a>`PersonnelComparePost` | `kind`、`store`、`position`、`first`、`last`、`originalLast`、`proposedLast`、`change`、`shortage int32`、`capacity int32`、`used int32`、`held int32`、`available int32`、`segmentNo` |
| <a id="msg-personnelcomparequery"></a>`PersonnelCompareQuery` | `blocked boolean`（卡住的单据处置详情）、`caseId`、`revisionNo`、`expectedVersion`、`revisionId`（经办或执行核查时带）、`requestId`、`resultAction`、`employmentNo`（仅查建单结果） |
| <a id="msg-personnelcomparereply"></a>`PersonnelCompareReply` | `name`、`staffNo`、`date`、`position`、`comparison PersonnelComparison`、`draft PageRevisionRequest`、`day`、`employee DailyRosterLine`（原经办草稿，未授权查看当日工作时省略 employee）、`result PersonnelApprovalReceipt`（只读回查） |
| <a id="msg-personnelreassignmentquery"></a>`PersonnelReassignmentQuery` | `caseId`、`revisionNo`、`expectedVersion` 均为工作台正十进制文字，`generation` 为当前正整数代次。`action` 缺省查重派审批人，传 `NAME`、`CARD`、`OLD_STAFF`、`OPENING` 查本组核对人，传 `TAKEOVER` 则按原单和处置权查接手人，入职、异动和离职单都可查，与接手命令的范围一致，未送审的 `generation` 可为 0。显式传 `page`、`pageSize`，默认第 1 页、20 人，最多 100 人。翻页带上页的 `snapshot`。400 请检查参数，403 无本单处置权或原池仍可办，404 找不到单据，409 版本、代次或名单已变，刷新工作台后从第一页重查 |
| <a id="msg-personnelreassignmentreply"></a>`PersonnelReassignmentReply` | `actions string[]`（本组可做的核对处置）、`items ReassignmentCandidate[]`、`total`（去重后的十进制文字）、`page`、`pageSize`、`snapshot`。只读，不受理或锁定人选。确认时仍按原 `REASSIGN` 传原因和代次，服务端再次按冻结规则重查 |
| <a id="msg-reassignmentcandidate"></a>`ReassignmentCandidate` | `name` 姓名、`scopes string[]` 本单当前步骤涉及的负责门店名称、`canApprove` 能否审批。`TAKEOVER` 只返回 `name`、`memberId uint32`、`store`、`storeName`，门店指接手后的办理门店。成员号交给原审批预览和变更的 `takeoverMemberId` 重新验权。仅列合格人，不返回经办人、本人及失权人的资料或内部授权号 |
| <a id="msg-personnelcomparison"></a>`PersonnelComparison` | `kind`、`before map<string>`、`after map<string>`、`posts PersonnelComparePost[]`、`records PersonnelCompareHistory[]`、`handovers PersonnelCompareHandover[]`、`reason`、`explanation`、`originalCaseId`、`pair RecordPairInventory`、`numberCheck`、`lockCheck`、`cardCheck`、`payComparison boolean`、`restore boolean`、`selected`、`checks map<string>`、`actions string[]`、`generation int32`、`proof EntryOriginalRef`、`changedFields string[]`、`moveType`（显示名，晋升换岗时为晋升，kind 仍为 TRANSFER）、`conflicts string[]`、`lockPeriods string[]`、`cancelReason` |
| <a id="msg-personneldownloadrequest"></a>`PersonnelDownloadRequest` | `target PersonnelDraftRequest`、`material PersonnelMaterial` |
| <a id="msg-personneldraftdata"></a>`PersonnelDraftData` | `staffNo`、`arrivalDate`、`employerKey`、`relation`、`worksiteKey`、`positionKey`、`payGroup`、`quotaKey`、`occupancyKey`、`note` |
| <a id="msg-personneldraftreply"></a>`PersonnelDraftReply` | `caseId`、`revisionId`、`revisionNo`、`version`、`state`、`segmentNo`、`objectId`、`sourceKey`、`sourceVersion`、`data PersonnelDraftData`、`missing string[]`、`materials PersonnelMaterial[]` |
| <a id="msg-personneldraftrequest"></a>`PersonnelDraftRequest` | `objectId`、`sourceKey`、`sourceVersion`、`origin`、`requestId`、`revisionId`、`revisionNo`、`expectedVersion`、`data PersonnelDraftData`、`updateMask`、`confirm boolean`、`clearNote boolean` |
| <a id="msg-personnelexitchange"></a>`PersonnelExitChange` | `lastDay`、`revoke boolean` |
| <a id="msg-personnelexitissue"></a>`PersonnelExitIssue` | `requestId`、`objectId`、`employmentNo`、`expectedVersion`、`lastDay`、`reason`、`explanation`、`handovers ExitHandover[]` |
| <a id="msg-personnelexititem"></a>`PersonnelExitItem` | `kind`、`sourceItem`、`periodKey`、`owner`、`state`、`proof`、`receipt`、`instruction`、`priorInstruction` |
| <a id="msg-personnelexitrequest"></a>`PersonnelExitRequest` | `objectId`、`sourceKey`、`sourceVersion`、`lastDay`、`requestId` |
| <a id="msg-personnelexportdownloadrequest"></a>`PersonnelExportDownloadRequest` | `requestId`、`batchId`、`version`、`digest` |
| <a id="msg-personnelexportquery"></a>`PersonnelExportQuery` | `requestId`、`history bool`（查本人最近 24 小时记录时传 true，省略 requestId） |
| <a id="msg-personnelexportreply"></a>`PersonnelExportReply` | `items PersonnelExportRecord[]`、`timeZone`（账套时区）、`requestId`、`batchId`、`state`、`kind`、`version`、`digest`、`generatedAt`、`expiresAt`、`issue`、`rows uint32` |
| <a id="msg-personnelexportrecord"></a>`PersonnelExportRecord` | `tab`（新受理的日名册页签，旧批为空）、`requestId`、`batchId`、`state`、`createdAt`、`generatedAt`、`expiresAt`（三项时间 UTC）、`rows uint32`、`version`、`digest`、`issue`。COMPLETED 带原批下载定位，下载重验权限 |
| <a id="msg-personnelexportrequest"></a>`PersonnelExportRequest` | `requestId`、`kind`、`roster PersonnelRosterQuery`、`payroll PersonnelPayrollQuery`、`fields string[]` |
| <a id="msg-personnelfollowupclose"></a>`PersonnelFollowupClose` | `caseId`、`followupId`、`expectedEdition`、`expectedVersion`、`proofRef`、`requestId` |
| <a id="msg-personnelfollowupcorrect"></a>`PersonnelFollowupCorrect` | `caseId`、`followupId`、`expectedEdition`、`expectedVersion`、`correctionKey`、`proofRef`、`differenceRef`、`requestId` |
| <a id="msg-personnelfollowupdeliveryreceipt"></a>`PersonnelFollowupDeliveryReceipt` | `followupId`、`deliveryId`、`state`、`version`、`attempt`、`action` |
| <a id="msg-personnelfollowupdeliveryresult"></a>`PersonnelFollowupDeliveryResult` | `caseId`、`followupId`、`expectedVersion`、`result`、`receiptKey`、`receiptRef`、`proofRef`、`requestId` |
| <a id="msg-personnelfollowupitem"></a>`PersonnelFollowupItem` | `id`、`edition`、`version`、`kind`、`routing`、`day`、`status`、`ownerMemberId`、`proofRef`、`priorId`、`superseded boolean`、`correctionKey`、`deliveryState`、`title`、`note`、`ownerName`、`actions[]`、`candidates FollowupCandidate[]` |
| <a id="msg-personnelfollowupmanualcheck"></a>`PersonnelFollowupManualCheck` | `caseId`、`followupId`、`expectedVersion`、`proofRef`、`requestId` |
| <a id="msg-personnelfollowupnote"></a>`PersonnelFollowupNote` | `key`、`proof`、`edition`、`followupId` |
| <a id="msg-personnelfollowupnoterequest"></a>`PersonnelFollowupNoteRequest` | `caseId`、`followupId`、`expectedEdition`、`expectedVersion`、`noteKey`、`proofRef`、`requestId` |
| <a id="msg-personnelfollowupquery"></a>`PersonnelFollowupQuery` | `caseId` |
| <a id="msg-personnelfollowupreassign"></a>`PersonnelFollowupReassign` | `caseId`、`followupId`、`expectedEdition`、`expectedVersion`、`ownerMemberId`、`proofRef`、`requestId` |
| <a id="msg-personnelfollowupreceipt"></a>`PersonnelFollowupReceipt` | `followupId`、`edition`、`version`、`status`、`kind`、`routing`、`day`、`proofRef`、`priorId`、`correctionKey`、`deliveryState` |
| <a id="msg-personnelfollowupreply"></a>`PersonnelFollowupReply` | `caseId`、`items PersonnelFollowupItem[]`、`notes PersonnelFollowupNote[]`、`handovers ExitChecklistItem[]` |
| <a id="msg-personnelfteperiod"></a>`PersonnelFtePeriod` | `first`、`last`、`value` |
| <a id="msg-personnelimportbatchrequest"></a>`PersonnelImportBatchRequest` | `objectId`、`requestId`、`batchId`、`digest` |
| <a id="msg-personnelimportconfirmrequest"></a>`PersonnelImportConfirmRequest` | `batch PersonnelImportBatchRequest`、`commandId`、`selection` |
| <a id="msg-personnelimportfilereply"></a>`PersonnelImportFileReply` | `version`、`name`、`content bytes`、`digest` |
| <a id="msg-personnelimportgroup"></a>`PersonnelImportGroup` | `key`、`state`、`caseId`、`revisionId`、`issue`、`rows uint32` |
| <a id="msg-personnelimportgroupsreply"></a>`PersonnelImportGroupsReply` | `groups PersonnelImportGroup[]`、`state` |
| <a id="msg-personnelimportpartrequest"></a>`PersonnelImportPartRequest` | `objectId`、`tab`、`format`、`version`、`mode`、`source`、`first`、`last`、`requestId`、`digest`、`part uint32`、`parts uint32`、`content bytes`、`mapping map<string>` |
| <a id="msg-personnelimportprogressreply"></a>`PersonnelImportProgressReply` | `batchId`、`state`、`count uint32`、`errors uint32`、`eligible boolean`、`digest`、`expiresAt`、`receivedPart uint32`、`issue` |
| <a id="msg-personnelimportqueryrequest"></a>`PersonnelImportQueryRequest` | `objectId`、`requestId` |
| <a id="msg-personnelimportselectionreply"></a>`PersonnelImportSelectionReply` | `selection`、`count uint32` |
| <a id="msg-personnelimportselectrequest"></a>`PersonnelImportSelectRequest` | `batch PersonnelImportBatchRequest`、`keys string[]`、`previous` |
| <a id="msg-personnelimporttemplaterequest"></a>`PersonnelImportTemplateRequest` | `objectId`、`tab`、`format` |
| <a id="msg-personnelissuereply"></a>`PersonnelIssueReply` | `caseId`、`revisionId`、`docketId`、`state`、`registration`、`login` |
| <a id="msg-personnelissuerequest"></a>`PersonnelIssueRequest` | `draft PersonnelDraftRequest`、`registration`、`login`、`name`、`mode`、`proxyKind`、`proxyDetail`、`terms PersonnelIssueTerms`、`requestId`、`confirmed boolean`、`rehireEmploymentNo` |
| <a id="msg-personnelissueterms"></a>`PersonnelIssueTerms` | `company`、`store`、`position`、`start`、`employment`、`probationEnd`、`noProbation boolean`、`supervisor`、`seat`、`exemptReason`、`payGroup`、`amount` |
| <a id="msg-personnellegacyquery"></a>`PersonnelLegacyQuery` | `operation`、`draft PersonnelDraftRequest`、`term PersonnelTermRequest`、`transfer PersonnelTransferRequest`、`exit PersonnelExitRequest`、`rule PersonnelRuleRequest` |
| <a id="msg-personnellegacyreceipt"></a>`PersonnelLegacyReceipt` | `commandId`、`requestId`、`outcome`、`caseId`、`revisionId`、`revisionNo`、`version`、`state`、`ruleId`、`acceptNo` |
| <a id="msg-personnelmatchreply"></a>`PersonnelMatchReply` | `outcome`、`traceId`、`candidates PersonnelCandidates` |
| <a id="msg-personnelmatchrequest"></a>`PersonnelMatchRequest` | `sourceKey`、`sourceVersion`、`objectId`、`traceId` |
| <a id="msg-personnelmaterial"></a>`PersonnelMaterial` | `fileId`、`fileVersion`、`digest`、`extension` |
| <a id="msg-personnelmaterialbody"></a>`PersonnelMaterialBody` | `content bytes`、`mediaType`、`extension` |
| <a id="msg-personnelmovepayquery"></a>`PersonnelMovePayQuery` | `requestId`、`caseId` |
| <a id="msg-personnelmovepayreply"></a>`PersonnelMovePayReply` | `before`、`after`、`unit`、`currency`、`payGroup`、`afterUnit`、`afterCurrency`、`afterPayGroup` |
| <a id="msg-personnelmoverequest"></a>`PersonnelMoveRequest` | `requestId`、`objectId`、`employmentNo`、`expectedVersion`、`effectiveOn`、`kind`、`reason`、`amount`、`targetKey`、`targetVersion`、`payPolicyKey`、`target PersonnelMoveTarget`、`promotion boolean`（仅 `kind=TRANSFER` 换岗时可标明晋升，纯职级变动仍用 GRADE） |
| <a id="msg-personnelmovetarget"></a>`PersonnelMoveTarget` | `grade`、`company`、`objectId`、`departmentId`、`position`、`relation`、`payGroup`、`occupy boolean`、`exemptReason`、`transferType` |
| <a id="msg-personnelnoterequest"></a>`PersonnelNoteRequest` | `target PersonnelRosterTarget`、`requestId`、`expectedVersion`、`updateMask`、`note`、`clear boolean`、`confirm boolean`、`daily DailyRosterRequest` |
| <a id="msg-personnelpagequery"></a>`PersonnelPageQuery` | `tab`、`page int32`、`pageSize int32`、`snapshot`、`keyword`、`companyKey`、`storeId`、`waiting`、`moveType`、`from`、`to` |
| <a id="msg-exitscope"></a>`ExitScope` | `company`、`companyName`、`store`、`storeName` |
| <a id="msg-exitrelated"></a>`ExitRelated` | `kind`、`caseId`、`revisionId`、`revisionNo`、`version`、`generation`、`state`、`execution`、`lastDay`、`actions[]`、`active boolean`、`executionVersion` |
| <a id="msg-exitoptions"></a>`ExitOptions` | `businessDay`、`latestChange`、`lockedThrough`、`permanentlyLocked boolean`、`owners ExitOwner[]` |
| <a id="msg-exitowner"></a>`ExitOwner` | `owner`、`name` |
| <a id="msg-exitchecklistitem"></a>`ExitChecklistItem` | `title`、`note`、`ownerName`、`completed boolean`、`followupId` |
| <a id="msg-followupcandidate"></a>`FollowupCandidate` | `memberId`、`name` |
| <a id="msg-personnelpagereply"></a>`PersonnelPageReply` | `items PersonnelPageRow[]`、`total`、`counts map<string>`（页签中文名到十进制件数）、`snapshot`、`page int32`、`pageSize int32`、`scopes ExitScope[]` |
| <a id="msg-personnelpagerow"></a>`PersonnelPageRow` | `caseId`、`revisionNo`、`version`、`docketId`、`tab`、`progress`、`waiting`、`situation`、`effectiveOn`、`actions string[]`、`employeeName`、`staffNo`、`storeName`、`positionName`、`relationName`、`filledBy`、`owner`、`moveType`、`content`、`exitReason`、`handover`、`otherStoreName`、`otherPositionName`、`generation`、`executionVersion`、`docketVersion`、`revisionId`、`draftTarget PersonnelDraftRequest`、`businessDay`、`purgeOn`、`purgeHold`、`handledBy`、`blockedReason`、`linked ExitRelated[]` |
| <a id="msg-personnelpayrollquery"></a>`PersonnelPayrollQuery` | `month`、`company`、`bookId`、`payGroup`、`snapshot`、`page int32`、`size int32` |
| <a id="msg-personnelpayrollreply"></a>`PersonnelPayrollReply` | `items PersonnelPayrollRow[]`、`issues string[]`、`people uint32`、`employments uint32`、`segments uint32`、`payable uint32`、`rows uint32`、`eligible boolean`、`snapshot` |
| <a id="msg-personnelpayrollrow"></a>`PersonnelPayrollRow` | `personNo`、`staffNo`、`employmentNo`、`segmentNo`、`kind`、`company`、`store`、`worksite`、`orgId`、`orgVersion`、`position`、`share`、`fte`、`payGroup`、`payor`、`currency`、`first`、`last`、`monthFirst`、`monthLast`、`parentSegment`、`caseId`、`revisionId`、`approvalVersion`、`bookId`、`digest`、`nonPayable boolean` |
| <a id="msg-personnelrelationrequest"></a>`PersonnelRelationRequest` | `requestId`、`objectId`、`employmentNo`、`expectedVersion`、`effectiveOn`、`reason`、`relation`、`occupy boolean`、`exemptReason`、`exemptSegments string[]`、`payGroup`、`payPolicyKey`、`amount`（可选换组。单位或币种变化必须填金额，同单位币种沿用原额，前后额沿用原调薪查阅） |
| <a id="msg-personnelresolutionitem"></a>`PersonnelResolutionItem` | `targetType`、`targetKey`、`beforeRef`、`afterRef`、`originalNumber`、`correctedNumber` |
| <a id="msg-personnelrosterentry"></a>`PersonnelRosterEntry` | `action`、`objectId`、`until`、`groupRestricted boolean` |
| <a id="msg-personnelrosteritem"></a>`PersonnelRosterItem` | `key`、`name`、`personNo`、`staffNo`、`company`、`employmentNo`、`segmentNo`、`store`、`department`、`position`、`payGroup`、`relation`、`status`、`first`、`last`、`caseId`、`revisionNo`、`note`、`version`、`kind`、`appliedAt`、`cardTail` |
| <a id="msg-personnelrosterquery"></a>`PersonnelRosterQuery` | `day`、`month`、`first`、`last`、`view`、`grain`、`page int32`、`size int32`、`orderBy`、`descending boolean`、`snapshot`、`name`、`personNo`、`staffNo`、`company`、`store`、`department`、`payGroup`、`relation`、`status`、`employmentNo`、`segmentNo` |
| <a id="msg-personnelrosterreply"></a>`PersonnelRosterReply` | `items PersonnelRosterItem[]`、`snapshot`、`page int32`、`size int32`、`total int32`、`people int32`、`employments int32`、`segments int32`、`ftePeriods PersonnelFtePeriod[]` |
| <a id="msg-personnelrostertarget"></a>`PersonnelRosterTarget` | `query PersonnelRosterQuery`、`key` |
| <a id="msg-personnelrulerequest"></a>`PersonnelRuleRequest` | `source PersonnelMatchRequest`、`change RuleChange` |
| <a id="msg-personnelrulereview"></a>`PersonnelRuleReview` | `ruleId`、`formKey`、`kind`、`subtype`、`state`、`policyId`、`revision`、`from`、`until` |
| <a id="msg-personneltermrequest"></a>`PersonnelTermRequest` | `objectId`、`sourceKey`、`sourceVersion`、`effectiveOn`、`axis`、`requestId` |
| <a id="msg-personneltransferrequest"></a>`PersonnelTransferRequest` | `objectId`、`sourceKey`、`sourceVersion`、`effectiveOn`、`requestId`、`draftCaseId` |
| <a id="msg-personneluploadrequest"></a>`PersonnelUploadRequest` | `target PersonnelDraftRequest`、`fileName`、`content bytes` |
| <a id="msg-profilebasisreply"></a>`ProfileBasisReply` | `personId`、`field`、`basis`、`materials EntryOriginalRef[]` |
| <a id="msg-profilebasisrequest"></a>`ProfileBasisRequest` | `personId`、`field` |
| <a id="msg-profilecurrentitem"></a>`ProfileCurrentItem` | `field`、`masked`、`profileId`、`edition`、`revisionId`、`commandId`、`activeFrom`、`activeUntil` |
| <a id="msg-profilecurrentreply"></a>`ProfileCurrentReply` | `personId`、`date`、`items ProfileCurrentItem[]` |
| <a id="msg-profilecurrentrequest"></a>`ProfileCurrentRequest` | `personId`、`date` |
| <a id="msg-profileidentityreply"></a>`ProfileIdentityReply` | `state`、`caseId`、`revisionId`、`revisionNo`、`version`、`generation int32` |
| <a id="msg-profileidentityrequest"></a>`ProfileIdentityRequest` | `personId`、`requestId`、`basis`、`field`、`kind`、`value`、`reason`、`proof bytes`、`extension`、`expiry`、`expiryNote`、`nameDocument NameDocument`、`proofId`、`proofEdition` |
| <a id="msg-profilematerialupload"></a>`ProfileMaterialUpload` | `personId`、`requestId`、`purpose`、`category`、`phase`、`basis`、`sequence int32`、`edition`、`extension`、`size`、`digest`、`ordinal int32`、`content bytes`、`partDigest` |
| <a id="msg-profilematerialuploadreply"></a>`ProfileMaterialUploadReply` | `uploadId`、`commandId`、`received int32`、`state`、`caseId`、`revisionId`、`assetId`、`assetEdition`、`category`、`scope`、`secretId`、`secretUid` |
| <a id="msg-profilephonereply"></a>`ProfilePhoneReply` | `state`、`masked`、`profileId`、`edition` |
| <a id="msg-profilephonerequest"></a>`ProfilePhoneRequest` | `personId`、`requestId`、`basis`、`region`、`phone`、`reason` |

### R

| 消息 | 字段 |
| --- | --- |
| <a id="msg-recordidentityview"></a>`RecordIdentityView` | `fromIdentity`、`toIdentity`、`fromReceipt`、`toReceipt` |
| <a id="msg-recordpairarchive"></a>`RecordPairArchive` | `name`、`jobs RecordPairJob[]`、`activeBindings string[]`、`endingBindings string[]` |
| <a id="msg-recordpaircompany"></a>`RecordPairCompany` | `company`、`staffNumber` |
| <a id="msg-recordpairinventory"></a>`RecordPairInventory` | `kind`、`fromNumber`、`toNumber`、`items RecordPairItem[]`、`companies RecordPairCompany[]`、`fromUse`、`toUse`、`basis`、`fromArchive RecordPairArchive`、`toArchive RecordPairArchive` |
| <a id="msg-recordpairitem"></a>`RecordPairItem` | `category`、`reference`、`recipient`、`original`、`name`、`staffNumber`、`validFrom`、`validUntil` |
| <a id="msg-recordpairjob"></a>`RecordPairJob` | `staffNumber`、`company`、`validFrom`、`validUntil`、`stores string[]`、`active boolean`、`reference` |
| <a id="msg-recordpairrequest"></a>`RecordPairRequest` | `kind`、`fromNumber`、`toNumber`、`objectId`、`reason`、`requestId`、`mergeRevisionId` |
| <a id="msg-recordpairreview"></a>`RecordPairReview` | `action PersonnelApprovalAction`、`from RecordSideProof`、`to RecordSideProof`、`selected`、`documentKind`、`temporaryNumber`、`items RecordPairItem[]`、`basis`、`fromReceipt`、`toReceipt` |
| <a id="msg-recordpairtarget"></a>`RecordPairTarget` | `caseId`、`revisionId` |
| <a id="msg-recordsideproof"></a>`RecordSideProof` | `verified boolean`、`register boolean`、`history boolean`、`linkProof boolean`、`changed boolean`、`changeProof boolean`、`correct boolean` |
| <a id="msg-rescheduleexpiryreply"></a>`RescheduleExpiryReply` | `caseId`、`day`、`conclusion` |
| <a id="msg-rescheduleexpiryrequest"></a>`RescheduleExpiryRequest` | `caseId`、`revisionId`、`day`、`conclusion`、`reason`、`requestId` |
| <a id="msg-reschedulepreviewreply"></a>`ReschedulePreviewReply` | `action`、`blocks string[]`、`missing string[]`、`extraFrom`、`extraUntil`、`probationEnd`、`noProbation boolean`、`originals EntryOriginalRef[]` |
| <a id="msg-reschedulepreviewrequest"></a>`ReschedulePreviewRequest` | `caseId`、`revisionId`、`day`、`requestId`、`probationEnd` |
| <a id="msg-reschedulereadreply"></a>`RescheduleReadReply` | `state`、`caseId`、`day`、`originalDay`、`generation`、`blocks string[]`、`requestId`、`entryState` |
| <a id="msg-reschedulereadrequest"></a>`RescheduleReadRequest` | `caseId`、`requestId` |
| <a id="msg-reschedulesubmitreply"></a>`RescheduleSubmitReply` | `caseId`、`revisionId`、`state` |
| <a id="msg-reschedulesubmitrequest"></a>`RescheduleSubmitRequest` | `caseId`、`revisionId`、`day`、`reason`、`requestId`、`probationEnd` |
| <a id="msg-rulechange"></a>`RuleChange` | `requestKey`、`guard`、`rule FixedRule`、`reason` |

### S

| 消息 | 字段 |
| --- | --- |
| <a id="msg-stewardchange"></a>`StewardChange` | `companyKey`、`memberIds uint32[]`、`expectedVersion`、`reason`、`requestKey`、`updateMask` |
| <a id="msg-stewardlist"></a>`StewardList` | `memberIds uint32[]`、`version`、`needsBackup boolean`、`commandId`、`current StewardMember[]`、`candidates StewardMember[]`、`history StewardRecord[]`、`companies FieldCompany[]` |
| <a id="msg-stewardquery"></a>`StewardQuery` | `companyKey`、`catalogOnly bool` |

### T

| 消息 | 字段 |
| --- | --- |
| <a id="msg-tokenreply"></a>`TokenReply` | `access_token`、`refresh_token`、`expires_in`、`refresh_expires_in` |

### W

| 消息 | 字段 |
| --- | --- |
| <a id="msg-workchoice"></a>`WorkChoice` | `id`、`name`、`business`、`orgId uint32`、`kind`、`code`、`brand` |
| <a id="msg-workdesk"></a>`WorkDesk` | `canResolveBlocked boolean`、`bookId`、`zone`、`snapshot`、`total`、`pending`、`mine`、`blocked`、`forms WorkChoice[]`、`items WorkItem[]`、`evidence WorkChoice[]`、`parents WorkChoice[]`、`handled`、`canConfigure boolean`、`stores map<string>`、`openingObjects string[]` |
| <a id="msg-workitem"></a>`WorkItem` | `blockedKind`、`blockedReason`、`documentKind`、`nextStep`、`caseId`、`revision int32`、`version`、`title`、`state`、`acceptNo`、`step int32`、`generation int32`、`issue`、`execution`、`executionVersion`、`effectiveOn`、`updatedAt`、`actions string[]`、`business`、`resultRef`、`reason`、`pending boolean`、`mine boolean`、`handled boolean`、`employeeName`、`staffNo`、`storeName`、`positionName`、`content`、`submitter`、`submittedAt`、`requiredAction`、`progress`、`waiting`、`handledAt`、`decision`、`opinion`、`blockedStep`、`blockedSince`、`situation`、`kind`、`revisionId`、`personId` |
| <a id="msg-workrules"></a>`WorkRules` | `guard`、`rules FixedRule[]`、`scopes WorkChoice[]`、`people WorkChoice[]`、`roles WorkChoice[]`、`reviews PersonnelRuleReview[]` |
