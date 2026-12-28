# 员工与任职 · 第 4～6 批 HTTP 接口与字段

适用版本为 `fbe36471`。按[联合验收记录](../../../plans/756044/handover/0075-0077-acceptance.md)中的业务范围整理初验涉及的 73 个操作和后补的 7 个入口，共 77 个人员操作及查用户、登录、组织发布 3 个复用操作。完整人员路由共 127 个，旧版和其他批次另见[模块主契约](PER-api-and-sequence.md)。以下字段按[生成的 OpenAPI](../../../src/backend/api/openapi/openapi.yaml)核对，在线 Swagger 未挂载。

[开户、激活与会话](#flow-1) · [本人填写、资料更正和换卡](#flow-2) · [同名核实与档案合拆](#flow-3) · [缺档返聘与原号核准](#flow-4) · [代录、异议与审批核验](#flow-5) · [到岗、改期与重开](#flow-6) · [逐日交接与人工核对](#flow-7) · [关联读取与旧模式对照](#flow-8) · [错误处理](#errors) · [字段表](#messages)

## 传输与版本

- POST 使用 JSON 正文，GET 使用查询参数。人员字段用 lowerCamelCase，平台登录沿用表中下划线名称。选账操作使用当前账套的登录会话。本人接口仍需本人登录，首次设密按单次凭据办理。
- 64 位编号、版本、用量等按十进制字符串原样传输。工号、卡号保留前零。日期按业务地传 `YYYY-MM-DD`，带时区时刻用 RFC3339。金额保留十进制文本和相应币种、单位。文件字节用 Base64。页码从 1 开始，按各请求使用 `pageSize` 或 `size`，通常每页 20、最多 100。
- 未提供、显式清空和零值分开处理。本人 `mask` 与代录 `updateMask` 均为字段名数组，存量草稿的 `updateMask` 是逗号分隔字符串。无权或不在可修改集合内的值不得随表单回填。
- 有请求号的写入按同一动作和内容保留原号。结果未知先查询，不换号重投。归属处理每步用最新回执，禁止重复提交。权限、版本或代次变化须重读。200 仅表示这次操作成功，核准、到岗生效及外部受理分别回查。

<a id="flow-1"></a>

## 开户、激活与会话

在选账整合模式下，经办发起入职，用户管理人员按登录名查待激活账号，当面核实后交付单次凭据。本人设密后重新登录。专号只进入本人入口，不选账。在职账号保留已有会话规则。误开时先暂停，用户管理员 A 核对、B 复核，交回原账号后再由本人续填。详见[发单、归属和原号办理](PER-api-and-sequence.md#entry-issue)。

| 操作 | 请求 | 200 响应 | 调用条件和结果 |
| --- | --- | --- | --- |
| `POST /admin/v1/enterprise-personnel/drafts/issue` | [PersonnelIssueRequest](#msg-personnelissuerequest) | [PersonnelIssueReply](#msg-personnelissuereply) | 直接发起或使用存量稿。发单与开户同事务，初始状态为 FILL |
| `GET /admin/v1/users` | `page uint32`、`pageSize uint32`、`keyword`、`status`、`orgUnitId uint32`、`all boolean` | [DirectoryList](#msg-directorylist) | 用户管理按 keyword 查登录名，仅此行用 GET 查询参数 |
| `POST /admin/v1/enterprise-personnel-activation/issue` | [ActivationIssueRequest](#msg-activationissuerequest) | [ActivationIssueReply](#msg-activationissuereply) | 用户管理写权。首次成功才返回 token，重发使旧票失效 |
| `POST /admin/v1/personnel-activation/consume` | [ActivationConsumeRequest](#msg-activationconsumerequest) | [ActivationConsumeReply](#msg-activationconsumereply) | 免会话，只传单次凭据、票号、原密码协议密文和请求号。旧票被拒 |
| `POST /admin/v1/enterprise-personnel-activation/result` | [ActivationResultRequest](#msg-activationresultrequest) | [ActivationResultReply](#msg-activationresultreply) | 用户管理查看权。设密响应丢失时回查状态与时刻，不返回密码或凭据 |
| `POST /admin/v1/login` | [LoginRequest](#msg-loginrequest) | [TokenReply](#msg-tokenreply) | 用独立账号登录。沿用平台字段名与口令协议，禁止保留口令 |
| `POST /admin/v1/enterprise-personnel-entry/list` | [MyEntriesQuery](#msg-myentriesquery) | [MyEntriesReply](#msg-myentriesreply) | 仅列本人入口，先验权再分页 |
| `POST /admin/v1/enterprise-personnel-entry/status` | [MyEntryQuery](#msg-myentryquery) | [MyEntryStatus](#msg-myentrystatus) | 按单查询访问状态，不能用作生效判断 |
| `POST /admin/v1/enterprise-personnel/drafts/ownership` | [EntryOwnershipRequest](#msg-entryownershiprequest) | [EntryOwnershipReply](#msg-entryownershipreply) | READ 回读。PAUSE 后以最新 receipt 作 previous，依次 CHECK、REVIEW。TRANSFER 是结论 |

<a id="flow-2"></a>

## 本人填写、资料更正和换卡

本人先读当前单，按 actions 和 allowed 呈现可办项。保存和声明沿用同页 revision、version、epoch。只读共用值按 confirm 返回的版本逐项确认，第二家公司只补本单缺件。姓名、证件、手机号及换卡由获授权的经办人办理，使用[资料与原件说明](PER-profile-material.md)。未获独立核对前仍使用原卡。

| 操作 | 请求 | 200 响应 | 调用条件和结果 |
| --- | --- | --- | --- |
| `POST /admin/v1/my-entry/read` | [MyEntryViewQuery](#msg-myentryviewquery) | [MyEntryView](#msg-myentryview) | 读取用工安排、可修改项、补交原因和确认依据 |
| `POST /admin/v1/my-entry/save` | [MyEntryChange](#msg-myentrychange) | [MyEntryReceipt](#msg-myentryreceipt) | mask 为修改字段名数组，values 仅含相应键。成功后采用新 version |
| `POST /admin/v1/my-entry/photo` | [MyEntryUpload](#msg-myentryupload) | [MyEntryUploadReply](#msg-myentryuploadreply) | BEGIN、PART、ATTACH 依次声明、传块和归单。合件后取 assetId 和 assetEdition |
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

原公司与入职公司一致。发单前先由经办备证，再由另一名有权 HR 独立核对。原号按文本保留前零，until 是离职后首个失效日。核准后复用原 issue 内容发单，禁止自行追加工号。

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

经办读取 VERIFY、PROXY 或 WITNESS 用途下的投影，审批人使用 APPROVAL。写入沿用 read 返回的整个 target。核验、当面核对走 material，审批看证走 original。查看后须完整展示，再返回同一件、同版本、同用途的 readKey。展示回执不能跨人或跨环节复用。

| 操作 | 请求 | 200 响应 | 调用条件和结果 |
| --- | --- | --- | --- |
| `POST /admin/v1/enterprise-personnel-verify/read` | [EntryVerifyReadRequest](#msg-entryverifyreadrequest) | [EntryVerificationView](#msg-entryverificationview) | 省略 purpose 仅看状态。登记表和其他材料对审批人只显示核验结果 |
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

<a id="flow-6"></a>

## 到岗、改期与重开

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
| `POST /admin/v1/enterprise-personnel-reissue/reopen` | [EntryReissueRequest](#msg-entryreissuerequest) | [EntryReissueReply](#msg-entryreissuereply) | 确未到关单或独立终止后凭取消版 endVersion 重开。只回新单号，重新填写核验 |

<a id="flow-7"></a>

## 逐日交接与人工核对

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

以下操作分别用于名单回读、组织发布冲突验证和旧稿过渡。其余批次的发布、批量导入、导出和启用仍按各自计划验收。

| 操作 | 请求 | 200 响应 | 调用条件和结果 |
| --- | --- | --- | --- |
| `POST /admin/v1/enterprise-personnel/roster/list` | [PersonnelRosterQuery](#msg-personnelrosterquery) | [PersonnelRosterReply](#msg-personnelrosterreply) | 只回查名册的预留和待核状态 |
| `POST /admin/v1/enterprise-personnel-daily/list` | [DailyRosterRequest](#msg-dailyrosterrequest) | [DailyRosterReply](#msg-dailyrosterreply) | 仅用于按业务日查找已更正人员 |
| `POST /admin/v1/enterprise-personnel-daily/detail` | [DailyRosterRequest](#msg-dailyrosterrequest) | [DailyRosterReply](#msg-dailyrosterreply) | 按快照与条目回读更正结果 |
| `POST /admin/v1/enterprise-org/apply` | [OrgApplication](#msg-orgapplication) | [DirectoryReceipt](#msg-directoryreceipt) | 复用组织发布，编制占用冲突返回 409 |
| `POST /admin/v1/enterprise-personnel/drafts/create` | [PersonnelDraftRequest](#msg-personneldraftrequest) | [PersonnelDraftReply](#msg-personneldraftreply) | 旧模式准备存量稿，新入职不从此处起单 |
| `POST /admin/v1/enterprise-personnel/match` | [PersonnelMatchRequest](#msg-personnelmatchrequest) | [PersonnelMatchReply](#msg-personnelmatchreply) | 旧模式按来源匹配。新模式有权调用也返回 409 |
| `POST /admin/v1/enterprise-personnel/pending` | [PersonnelMatchRequest](#msg-personnelmatchrequest) | [PersonnelMatchReply](#msg-personnelmatchreply) | 旧模式回查待核状态。新模式改用同名任务 |

<a id="errors"></a>

## 错误处理

按 HTTP 状态与 `reason` 分支，优先展示服务端可显示的 `message`。下表列人员接口常见文案，同一原因可按业务条件细分。平台登录和组织发布分别按[平台](PLAT-api-and-sequence.md)与[组织](ORG-api-and-sequence.md)契约处理。

| HTTP 和原因 | 文案示例 | 处理 |
| --- | --- | --- |
| 400 `PER_INVALID` | 请检查请求参数 | 核对必填项、字段掩码、声明、证明与说明 |
| 401 `SESSION_INVALID` | 请重新登录 | 仅清除对应失效会话，重新核实身份 |
| 403 `PER_FORBIDDEN` | 当前账套无此权限 | 停止展示原件和失权数据，用户管理员重新核实授权 |
| 404 `PER_NOT_FOUND` | 未找到可访问记录 | 回到获准列表，不能据此推断对象存在 |
| 409 `PER_CONFLICT` | 状态已变化，请重新核对 | 刷新依据、原件或单据版本。发单冲突仅按权限提示原单 |
| 409 `PER_LOGIN_CONFLICT` | 登录名重复或账号状态已变化，请更换登录名后重试 | 先核实登记与原账号归属 |
| 409 `PER_LEGACY_DISABLED` | 旧入口已停用，请使用新流程。已受理请求可按原请求号回查。 | 改用发单和派发的核实任务 |
| 413 `PER_FILE_TOO_LARGE` | 可能只有原因码 | 检查文件和分块上限 |
| 429 `PER_BUSY` | 请求较多，请稍后重试 | 若有 Retry-After 则按指示等待 |
| 503 `PER_UNAVAILABLE` | 人员服务暂不可用 | 先查原指令，避免重复开户、发单或投递 |

<a id="messages"></a>

## 字段表

按消息名排序。无类型后缀的字段为 JSON 字符串，`int32`、`uint32` 为整数，`boolean` 为布尔值，`bytes` 为 Base64 字符串，`[]` 表示数组，`map<T>` 表示以字符串为键、以 T 为值的对象。其余类型名对应表内同名消息。字段表列出协议可用字段，按当前操作、阶段和授权选取，不表示每次必传或必返。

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
| <a id="msg-cardbasisreply"></a>`CardBasisReply` | `personId`、`basis`、`profileId`、`edition`、`bank`、`masked`、`holder`、`photoId`、`photoEdition`、`pending boolean` |
| <a id="msg-cardbasisrequest"></a>`CardBasisRequest` | `personId` |
| <a id="msg-cardconfirmreply"></a>`CardConfirmReply` | `state`、`profileId`、`edition` |
| <a id="msg-cardconfirmrequest"></a>`CardConfirmRequest` | `personId`、`requestId`、`reviewId`、`generation int32`、`basis`、`proof`、`photoViewed boolean`、`recognition`、`explanation`、`otherOwner boolean`、`ownerConfirmed boolean` |
| <a id="msg-carddisplayreply"></a>`CardDisplayReply` | `state` |
| <a id="msg-carddisplayrequest"></a>`CardDisplayRequest` | `personId`、`reviewId`、`generation int32`、`viewKey` |
| <a id="msg-cardphotoreply"></a>`CardPhotoReply` | `content bytes`、`viewKey`、`photoId`、`photoEdition`、`bank`、`number` |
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
| <a id="msg-dailyrosterline"></a>`DailyRosterLine` | `key`、`fields map<string>`、`progress`、`multiple boolean`、`reentering boolean`、`support string[]` |
| <a id="msg-dailyrosterreply"></a>`DailyRosterReply` | `snapshot`、`items DailyRosterLine[]`、`total int32`、`jobs int32`、`segments int32`、`page int32`、`reset boolean`、`fte` |
| <a id="msg-dailyrosterrequest"></a>`DailyRosterRequest` | `day`、`tab`、`search`、`orderBy`、`descending boolean`、`page int32`、`size int32`、`snapshot`、`filters map<string>`、`key`、`fields string[]`、`requestId` |
| <a id="msg-deskquery"></a>`DeskQuery` | `tab`、`page int32`、`pageSize int32`、`snapshot` |
| <a id="msg-directoryitem"></a>`DirectoryItem` | `id uint32`、`name`、`code`、`type`、`status`、`description`、`parentId uint32`、`leaderId uint32`、`orgUnitId uint32`、`sortOrder uint32`、`headcount uint32`、`path`、`leaderName`、`orgUnitName`、`version`、`isLegalEntity boolean`、`registrationNumber`、`taxId`、`address`、`phone`、`email`、`username`、`realname`、`password`、`orgUnitIds uint32[]`、`positionIds uint32[]`、`roleIds uint32[]`、`permissionIds uint32[]`、`memberIds uint32[]`、`protected boolean`、`primaryPositionId uint32` |
| <a id="msg-directorylist"></a>`DirectoryList` | `items DirectoryItem[]`、`total`、`rootCount` |
| <a id="msg-directoryreceipt"></a>`DirectoryReceipt` | `id uint32`、`version` |

### E

| 消息 | 字段 |
| --- | --- |
| <a id="msg-empty"></a>`Empty` | 空对象 `{}` |
| <a id="msg-entrydisputeresolverequest"></a>`EntryDisputeResolveRequest` | `target EntryVerifyTarget`、`requestId`、`reason`、`wrong boolean` |
| <a id="msg-entryitemverifyrequest"></a>`EntryItemVerifyRequest` | `target EntryVerifyTarget`、`requestId`、`item`、`generation int32`、`pass boolean`、`verified boolean`、`readKey`、`explanation`、`otherOwner boolean`、`ownerConfirmed boolean`、`expired boolean` |
| <a id="msg-entrymaterialbody"></a>`EntryMaterialBody` | `content bytes`、`mediaType`、`extension`、`readKey` |
| <a id="msg-entrymaterialviewack"></a>`EntryMaterialViewAck` | `caseId`、`assetId`、`edition`、`readKey` |
| <a id="msg-entrymaterialviewrequest"></a>`EntryMaterialViewRequest` | `caseId`、`assetId`、`edition` |
| <a id="msg-entryoriginalref"></a>`EntryOriginalRef` | `assetId`、`edition`、`category`、`sequence int32` |
| <a id="msg-entryownershipreply"></a>`EntryOwnershipReply` | `state`、`receipt`、`revisionId`、`version`、`message`、`conclusion`、`originalUserId uint32`、`suspendedUserId uint32`、`reason` |
| <a id="msg-entryownershiprequest"></a>`EntryOwnershipRequest` | `caseId`、`revisionId`、`version`、`requestId`、`action`、`previous`、`reason`、`conclusion`、`originalUserId uint32`、`documentChecked boolean`、`historyChecked boolean`、`ownershipChecked boolean` |
| <a id="msg-entryproxyreason"></a>`EntryProxyReason` | `kind`、`detail` |
| <a id="msg-entryproxysaverequest"></a>`EntryProxySaveRequest` | `target EntryVerifyTarget`、`requestId`、`submit boolean`、`updateMask string[]`、`values map<string>`、`checked map<string>`、`correctionReason` |
| <a id="msg-entryproxyswitchrequest"></a>`EntryProxySwitchRequest` | `target EntryVerifyTarget`、`requestId`、`proxy boolean`、`reason EntryProxyReason` |
| <a id="msg-entryproxyuploadreply"></a>`EntryProxyUploadReply` | `uploadId`、`commandId`、`received int32`、`state`、`assetId`、`assetEdition` |
| <a id="msg-entryproxyuploadrequest"></a>`EntryProxyUploadRequest` | `target EntryVerifyTarget`、`requestId`、`phase`、`category`、`sequence int32`、`edition`、`extension`、`size`、`digest`、`ordinal int32`、`content bytes`、`partDigest` |
| <a id="msg-entryreissuereply"></a>`EntryReissueReply` | `newCaseId` |
| <a id="msg-entryreissuerequest"></a>`EntryReissueRequest` | `caseId`、`endVersion`、`requestId` |
| <a id="msg-entryverificationview"></a>`EntryVerificationView` | `target EntryVerifyTarget`、`stage`、`mode`、`confirmation`、`dispute`、`items EntryVerifyItemView[]`、`originals EntryOriginalRef[]`、`values map<string>`、`disputed string[]`、`checked map<string>`、`proxyReason` |
| <a id="msg-entryverifyitemview"></a>`EntryVerifyItemView` | `item`、`generation int32`、`state`、`verdict`、`explanation`、`decidedAt`、`manual boolean`、`recognitionHint` |
| <a id="msg-entryverifyreadrequest"></a>`EntryVerifyReadRequest` | `caseId`、`purpose` |
| <a id="msg-entryverifyreceipt"></a>`EntryVerifyReceipt` | `target EntryVerifyTarget`、`stage`、`mode`、`confirmation` |
| <a id="msg-entryverifytarget"></a>`EntryVerifyTarget` | `caseId`、`revisionId`、`version`、`fillEpoch` |
| <a id="msg-entrywitnessitem"></a>`EntryWitnessItem` | `generation int32`、`readKey` |
| <a id="msg-entrywitnessrequest"></a>`EntryWitnessRequest` | `target EntryVerifyTarget`、`requestId`、`loginReason`、`items map<EntryWitnessItem>`、`acknowledged map<int32>` |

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
| <a id="msg-myentryoffer"></a>`MyEntryOffer` | `company`、`store`、`position`、`department`、`worksite`、`supervisor`、`employment`、`start`、`previousStart`、`probationEnd`、`noProbation boolean`、`amount`、`currency`、`unit` |
| <a id="msg-myentryquery"></a>`MyEntryQuery` | `caseId` |
| <a id="msg-myentryreceipt"></a>`MyEntryReceipt` | `caseId`、`version`、`stage` |
| <a id="msg-myentrystatus"></a>`MyEntryStatus` | `caseId`、`accessState` |
| <a id="msg-myentryupload"></a>`MyEntryUpload` | `caseId`、`requestId`、`revision`、`version`、`epoch`、`phase`、`category`、`edition`、`sequence int32`、`extension`、`size`、`digest`、`ordinal int32`、`content bytes`、`partDigest` |
| <a id="msg-myentryuploadreply"></a>`MyEntryUploadReply` | `uploadId`、`commandId`、`received int32`、`state`、`assetId`、`assetEdition` |
| <a id="msg-myentryview"></a>`MyEntryView` | `caseId`、`revision`、`version`、`epoch`、`stage`、`message`、`next`、`actions string[]`、`staff`、`offer MyEntryOffer`、`allowed string[]`、`values map<string>`、`reasons map<string>`、`confirm map<string>` |
| <a id="msg-myentryviewquery"></a>`MyEntryViewQuery` | `caseId` |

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
| <a id="msg-nametask"></a>`NameTask` | `reviewId`、`caseId`、`revisionId`、`generation int32`、`state`、`candidateId`、`verdict`、`version`、`candidates NameCandidate[]`、`originals NameOriginalRef[]`、`roster NameRosterDetail`、`supplementReason`、`supplementBasis`、`documentRequired boolean` |
| <a id="msg-nametaskpage"></a>`NameTaskPage` | `items NameTask[]`、`caseId`、`revisionNo`、`version`、`generation int32` |
| <a id="msg-nametaskquery"></a>`NameTaskQuery` | `reviewId`、`supplementCaseId`、`supplementGroupId` |

### O

| 消息 | 字段 |
| --- | --- |
| <a id="msg-oldstaffdecision"></a>`OldStaffDecision` | `revisionId`、`expectedVersion`、`requestId`、`decision`、`readKey`、`person boolean`、`company boolean`、`history boolean`、`number boolean` |
| <a id="msg-oldstaffpage"></a>`OldStaffPage` | `items OldStaffReply[]`、`total` |
| <a id="msg-oldstaffpreparation"></a>`OldStaffPreparation` | `issue PersonnelIssueRequest`、`company`、`store`、`formerName`、`number`、`from`、`until`、`note`、`requestId`、`extension`、`size`、`digest`、`previousId` |
| <a id="msg-oldstaffquery"></a>`OldStaffQuery` | `name`、`page uint32`、`pageSize uint32`、`mine boolean` |
| <a id="msg-oldstaffreply"></a>`OldStaffReply` | `revisionId`、`version`、`state`、`proof`、`registration`、`name`、`formerName`、`company`、`store`、`from`、`until`、`number`、`note`、`readKey`、`content bytes`、`extension` |
| <a id="msg-oldstaffupload"></a>`OldStaffUpload` | `revisionId`、`expectedVersion`、`phase`、`ordinal int32`、`partDigest`、`content bytes` |
| <a id="msg-oldstaffview"></a>`OldStaffView` | `revisionId`、`expectedVersion`、`readKey` |
| <a id="msg-orgapplication"></a>`OrgApplication` | `approvalId`、`guardVersion`、`requestKey` |

### P

| 消息 | 字段 |
| --- | --- |
| <a id="msg-personnelapprovalaction"></a>`PersonnelApprovalAction` | `action`、`caseId`、`revisionNo`、`expectedVersion`、`generation int32`、`reason`、`requestId`、`proof`、`executionVersion`、`takeoverMemberId uint32`、`nameSupplements NameSupplement[]`、`nameDocument NameDocument` |
| <a id="msg-personnelapprovalreceipt"></a>`PersonnelApprovalReceipt` | `caseId`、`revisionId`、`revisionNo`、`version`、`generation int32`、`state`、`proof`、`acceptNo`、`execution`、`segmentNo`、`data PersonnelDraftData`、`executionVersion`、`issue`、`termAxis`、`employmentNo`、`termValue`、`handoffId`、`effectiveOn`、`transferFrom PersonnelAssignmentView`、`transferTo PersonnelAssignmentView`、`handoverOnly boolean`、`receivingEmploymentNo`、`assignmentLast`、`exitItems PersonnelExitItem[]`、`resolutionItems PersonnelResolutionItem[]` |
| <a id="msg-personnelarrivaldetailreply"></a>`PersonnelArrivalDetailReply` | `caseId`、`state`、`actualDay`、`checkState`、`facts PersonnelArrivalFact[]`、`executionState`、`issue`、`lockBasis`、`blockDigest`、`version` |
| <a id="msg-personnelarrivaldetailrequest"></a>`PersonnelArrivalDetailRequest` | `caseId` |
| <a id="msg-personnelarrivalfact"></a>`PersonnelArrivalFact` | `id`、`kind`、`edition`、`actualDay`、`inspected boolean`、`reportedDay`、`result`、`reason`、`actor`、`recordedAt`、`reference` |
| <a id="msg-personnelarrivalinspect"></a>`PersonnelArrivalInspect` | `caseId`、`arrivalId`、`expectedVersion`、`personSeen boolean`、`originalSeen boolean`、`match boolean`、`requestId`、`reason` |
| <a id="msg-personnelarrivalmessage"></a>`PersonnelArrivalMessage` | `caseId`、`expectedVersion`、`sourceRef`、`reportedDay`、`requestId` |
| <a id="msg-personnelarrivalnoticelist"></a>`PersonnelArrivalNoticeList` | `caseId`、`changedAt string[]` |
| <a id="msg-personnelarrivalobjection"></a>`PersonnelArrivalObjection` | `caseId`、`expectedVersion`、`kind`、`reason`、`requestId` |
| <a id="msg-personnelarrivalreceipt"></a>`PersonnelArrivalReceipt` | `arrivalId`、`edition`、`kind`、`state`、`actualDay`、`reportedDay`、`result` |
| <a id="msg-personnelarrivalreport"></a>`PersonnelArrivalReport` | `caseId`、`expectedVersion`、`actualDay`、`sourceRef`、`requestId` |
| <a id="msg-personnelarrivalverify"></a>`PersonnelArrivalVerify` | `caseId`、`arrivalId`、`expectedVersion`、`result`、`reason`、`requestId` |
| <a id="msg-personnelassignmentview"></a>`PersonnelAssignmentView` | `company`、`store`、`position`、`worksite`、`quota`、`payGroup`、`segmentNo`、`shareKey`、`payor`、`effectiveOn` |
| <a id="msg-personnelcandidate"></a>`PersonnelCandidate` | `maskedName`、`maskedNumber`、`basis` |
| <a id="msg-personnelcandidates"></a>`PersonnelCandidates` | `items PersonnelCandidate[]` |
| <a id="msg-personneldraftdata"></a>`PersonnelDraftData` | `staffNo`、`arrivalDate`、`employerKey`、`relation`、`worksiteKey`、`positionKey`、`payGroup`、`quotaKey`、`occupancyKey`、`note` |
| <a id="msg-personneldraftreply"></a>`PersonnelDraftReply` | `caseId`、`revisionId`、`revisionNo`、`version`、`state`、`segmentNo`、`objectId`、`sourceKey`、`sourceVersion`、`data PersonnelDraftData`、`missing string[]`、`materials PersonnelMaterial[]` |
| <a id="msg-personneldraftrequest"></a>`PersonnelDraftRequest` | `objectId`、`sourceKey`、`sourceVersion`、`origin`、`requestId`、`revisionId`、`revisionNo`、`expectedVersion`、`data PersonnelDraftData`、`updateMask`、`confirm boolean`、`clearNote boolean` |
| <a id="msg-personnelexititem"></a>`PersonnelExitItem` | `kind`、`sourceItem`、`periodKey`、`owner`、`state`、`proof`、`receipt`、`instruction`、`priorInstruction` |
| <a id="msg-personnelfollowupclose"></a>`PersonnelFollowupClose` | `caseId`、`followupId`、`expectedEdition`、`expectedVersion`、`proofRef`、`requestId` |
| <a id="msg-personnelfollowupcorrect"></a>`PersonnelFollowupCorrect` | `caseId`、`followupId`、`expectedEdition`、`expectedVersion`、`correctionKey`、`proofRef`、`differenceRef`、`requestId` |
| <a id="msg-personnelfollowupdeliveryreceipt"></a>`PersonnelFollowupDeliveryReceipt` | `followupId`、`deliveryId`、`state`、`version`、`attempt`、`action` |
| <a id="msg-personnelfollowupdeliveryresult"></a>`PersonnelFollowupDeliveryResult` | `caseId`、`followupId`、`expectedVersion`、`result`、`receiptKey`、`receiptRef`、`proofRef`、`requestId` |
| <a id="msg-personnelfollowupitem"></a>`PersonnelFollowupItem` | `id`、`edition`、`version`、`kind`、`routing`、`day`、`status`、`ownerMemberId`、`proofRef`、`priorId`、`superseded boolean`、`correctionKey`、`deliveryState` |
| <a id="msg-personnelfollowupmanualcheck"></a>`PersonnelFollowupManualCheck` | `caseId`、`followupId`、`expectedVersion`、`proofRef`、`requestId` |
| <a id="msg-personnelfollowupnote"></a>`PersonnelFollowupNote` | `key`、`proof`、`edition` |
| <a id="msg-personnelfollowupnoterequest"></a>`PersonnelFollowupNoteRequest` | `caseId`、`followupId`、`expectedEdition`、`expectedVersion`、`noteKey`、`proofRef`、`requestId` |
| <a id="msg-personnelfollowupquery"></a>`PersonnelFollowupQuery` | `caseId` |
| <a id="msg-personnelfollowupreassign"></a>`PersonnelFollowupReassign` | `caseId`、`followupId`、`expectedEdition`、`expectedVersion`、`ownerMemberId`、`proofRef`、`requestId` |
| <a id="msg-personnelfollowupreceipt"></a>`PersonnelFollowupReceipt` | `followupId`、`edition`、`version`、`status`、`kind`、`routing`、`day`、`proofRef`、`priorId`、`correctionKey`、`deliveryState` |
| <a id="msg-personnelfollowupreply"></a>`PersonnelFollowupReply` | `caseId`、`items PersonnelFollowupItem[]`、`notes PersonnelFollowupNote[]` |
| <a id="msg-personnelfteperiod"></a>`PersonnelFtePeriod` | `first`、`last`、`value` |
| <a id="msg-personnelissuereply"></a>`PersonnelIssueReply` | `caseId`、`revisionId`、`docketId`、`state`、`registration`、`login` |
| <a id="msg-personnelissuerequest"></a>`PersonnelIssueRequest` | `draft PersonnelDraftRequest`、`registration`、`login`、`name`、`mode`、`proxyKind`、`proxyDetail`、`terms PersonnelIssueTerms`、`requestId`、`confirmed boolean` |
| <a id="msg-personnelissueterms"></a>`PersonnelIssueTerms` | `company`、`store`、`position`、`start`、`employment`、`probationEnd`、`noProbation boolean`、`supervisor`、`seat`、`exemptReason`、`payGroup`、`amount` |
| <a id="msg-personnelmatchreply"></a>`PersonnelMatchReply` | `outcome`、`traceId`、`candidates PersonnelCandidates` |
| <a id="msg-personnelmatchrequest"></a>`PersonnelMatchRequest` | `sourceKey`、`sourceVersion`、`objectId`、`traceId` |
| <a id="msg-personnelmaterial"></a>`PersonnelMaterial` | `fileId`、`fileVersion`、`digest`、`extension` |
| <a id="msg-personnelresolutionitem"></a>`PersonnelResolutionItem` | `targetType`、`targetKey`、`beforeRef`、`afterRef`、`originalNumber`、`correctedNumber` |
| <a id="msg-personnelrosteritem"></a>`PersonnelRosterItem` | `key`、`name`、`personNo`、`staffNo`、`company`、`employmentNo`、`segmentNo`、`store`、`department`、`position`、`payGroup`、`relation`、`status`、`first`、`last`、`caseId`、`revisionNo`、`note`、`version`、`kind`、`appliedAt`、`cardTail` |
| <a id="msg-personnelrosterquery"></a>`PersonnelRosterQuery` | `day`、`month`、`first`、`last`、`view`、`grain`、`page int32`、`size int32`、`orderBy`、`descending boolean`、`snapshot`、`name`、`personNo`、`staffNo`、`company`、`store`、`department`、`payGroup`、`relation`、`status`、`employmentNo`、`segmentNo` |
| <a id="msg-personnelrosterreply"></a>`PersonnelRosterReply` | `items PersonnelRosterItem[]`、`snapshot`、`page int32`、`size int32`、`total int32`、`people int32`、`employments int32`、`segments int32`、`ftePeriods PersonnelFtePeriod[]` |
| <a id="msg-profilebasisreply"></a>`ProfileBasisReply` | `personId`、`field`、`basis` |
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
| <a id="msg-recordpairitem"></a>`RecordPairItem` | `category`、`reference`、`recipient` |
| <a id="msg-recordpairjob"></a>`RecordPairJob` | `staffNumber`、`company`、`validFrom`、`validUntil`、`stores string[]`、`active boolean` |
| <a id="msg-recordpairrequest"></a>`RecordPairRequest` | `kind`、`fromNumber`、`toNumber`、`objectId`、`reason`、`requestId`、`mergeRevisionId` |
| <a id="msg-recordpairreview"></a>`RecordPairReview` | `action PersonnelApprovalAction`、`from RecordSideProof`、`to RecordSideProof`、`selected`、`documentKind`、`temporaryNumber`、`items RecordPairItem[]`、`basis`、`fromReceipt`、`toReceipt` |
| <a id="msg-recordpairtarget"></a>`RecordPairTarget` | `caseId`、`revisionId` |
| <a id="msg-recordsideproof"></a>`RecordSideProof` | `verified boolean`、`register boolean`、`history boolean`、`linkProof boolean`、`changed boolean`、`changeProof boolean`、`correct boolean` |
| <a id="msg-rescheduleexpiryreply"></a>`RescheduleExpiryReply` | `caseId`、`day`、`conclusion` |
| <a id="msg-rescheduleexpiryrequest"></a>`RescheduleExpiryRequest` | `caseId`、`revisionId`、`day`、`conclusion`、`reason`、`requestId` |
| <a id="msg-reschedulepreviewreply"></a>`ReschedulePreviewReply` | `action`、`blocks string[]`、`missing string[]`、`extraFrom`、`extraUntil` |
| <a id="msg-reschedulepreviewrequest"></a>`ReschedulePreviewRequest` | `caseId`、`revisionId`、`day`、`requestId` |
| <a id="msg-reschedulereadreply"></a>`RescheduleReadReply` | `state`、`caseId`、`day`、`originalDay`、`generation`、`blocks string[]` |
| <a id="msg-reschedulereadrequest"></a>`RescheduleReadRequest` | `caseId`、`requestId` |
| <a id="msg-reschedulesubmitreply"></a>`RescheduleSubmitReply` | `caseId`、`revisionId`、`state` |
| <a id="msg-reschedulesubmitrequest"></a>`RescheduleSubmitRequest` | `caseId`、`revisionId`、`day`、`reason`、`requestId` |

### T

| 消息 | 字段 |
| --- | --- |
| <a id="msg-tokenreply"></a>`TokenReply` | `access_token`、`refresh_token`、`expires_in`、`refresh_expires_in` |

### W

| 消息 | 字段 |
| --- | --- |
| <a id="msg-workchoice"></a>`WorkChoice` | `id`、`name`、`business`、`orgId uint32`、`kind`、`code`、`brand` |
| <a id="msg-workdesk"></a>`WorkDesk` | `bookId`、`zone`、`snapshot`、`total`、`pending`、`mine`、`blocked`、`forms WorkChoice[]`、`items WorkItem[]`、`evidence WorkChoice[]`、`parents WorkChoice[]`、`handled`、`canConfigure boolean` |
| <a id="msg-workitem"></a>`WorkItem` | `caseId`、`revision int32`、`version`、`title`、`state`、`acceptNo`、`step int32`、`generation int32`、`issue`、`execution`、`executionVersion`、`effectiveOn`、`updatedAt`、`actions string[]`、`business`、`resultRef`、`reason`、`pending boolean`、`mine boolean`、`handled boolean` |
