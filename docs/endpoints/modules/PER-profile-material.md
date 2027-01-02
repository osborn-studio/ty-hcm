# 工资卡与资料更正材料

本分支用合成数据隔离联验。所有请求都用已选账套的业务会话。接口只给 HR 经办及核对人，不能用员工自办入口替代。

## 上传

向 `POST /admin/v1/enterprise-personnel-profile/material` 依次发送 `BEGIN`、`PART`、`ATTACH`。三个阶段使用同一组公共字段，每份文件单独一个 `requestId`。

| 公共字段 | 内容 |
| --- | --- |
| personId、requestId | 十进制人员号字符串和请求标识 |
| purpose、category | 换卡用 CARD / BANK_CARD。改证件用 ID / ID_FRONT、ID_BACK、ID_BOTH 或 ID_INFO。资料证明用 NAME / PROOF 或 ID / PROOF |
| basis | 换卡必须从同人的 `card/basis` 获取。资料更正可不传，传入时必须与当前权限和资料版本匹配 |
| sequence、edition | 序号从 1 到 100，版本从字符串 "1" 逐次加一。每份换卡草稿只有一张当前照片，换照沿用初次归单的序号。姓名和证件材料可按类别与序号分多个槽位 |
| extension、size、digest | png、jpg、jpeg，证明也可用 pdf。文件最大 20 MiB，字节数为十进制字符串，摘要为完整文件 SHA-256 小写十六进制 |

换卡首次归单可任选一个有效序号。同一草稿换照时如更换序号或版号不连续，BEGIN 返回 409，请修正后再传。换照归单时还会复核当前版本。

仅 PART 附带 `ordinal`（从 1 开始）、`content`（每块最多 40 KiB，按块 base64 编码）和 `partDigest`（该块 SHA-256 小写十六进制）。ATTACH 同键重试回读归单回执。未归单分块沿用 0020 的到期清扫，依赖平台提供企业清扫任务和互斥。

经办需要 card_edit 或 identity_edit 覆盖全部在职工作与对应字段。更正材料用回执中的 `caseId`、`revisionId` 定位来源单和修订，`assetId`、`assetEdition`、`category` 定位原件，`scope`、`secretId`、`secretUid` 仅用于受控用途核验。姓名与证件草稿独立。经办、人员、版本及用途均由服务端重核。

## 换卡办理

以下路径均位于 `/admin/v1/enterprise-personnel-profile/card/` 下，使用 POST。

1. 经办按 personId 调用 basis，上传归单后将 assetId、assetEdition 分别作为 photoId、photoEdition 随整卡和依据提交到 submit。正式换卡照片必须属于同一经办、当前办理依据和原修订。经办或依据改变后，旧件提交返回 409，请按新依据重新归单。已核实为本人的入职卡照可继续使用。无合格核对人返回 409，补权后可重试。
2. 独立核对人按 personId 调用 reviews。原核对人仍有权时，也要重核原经办授权、工作范围、整卡和原照等依据，全部有效才保留原代。核对人失权后不再返回旧项。无人可办且补权后，合格替补打开列表会在锁内恢复仍有效的待核。原申请已失效则关闭旧单并释放占用，读取失败则回滚，稍后重试。新代不沿用旧核看。recognitionHints 只提供当前版 CARD_BANK、CARD_NUMBER、CARD_HOLDER 的 MATCH、DIFFERENCE、BLURRED、UNNAMED 或 UNAVAILABLE，不含识别原文。
3. 按 personId、reviewId、generation 调用 photo，完整展示后用同次 viewKey 调用 display。取照、逐块传送和登记展示都要重核双方授权及原申请，失效即拒绝，无须先刷新列表。confirm 和 return 另带各自 requestId 和本代列表的 basis。差异、模糊、无印名或过期要有说明，核对人须确认本人。后台不自动采用。采用、退回或失效后释放本次换卡占用，同人可另行申请。换照片后原核对失效，须按新照片版重新提交。

<a id="same-number"></a>
## 新旧号码相同

`card/submit` 和 `identity`（`field=ID`）在写入前核对新号码和现在用的号码，一样就返回 409 `PER_NUMBER_UNCHANGED`，提示「新号码和现在用的一样，不用更换。请核对后重新填写。」

- 先核对办理权限、字段权限和 `basis`，都通过才比较。没有权限的仍返回 403。
- 证件号码按类型和号码一起比较，末位 X 不分大小写。号码相同、类型不同的可以提交，用来改正填错的类型。
- 卡号在后台解密后比较，用完清除。
- 被拒时不建待核单、审批单和密文，也不写查看记录。返回和日志都不带号码。
- 已合并的档案只比较主档现在用的号码。
- 同一 `requestId` 的重试仍返回原回执，不受这条影响。

## 姓名、证件更正与审批看件

1. 经办用 `POST /admin/v1/enterprise-personnel-profile/basis` 获取人员与字段的依据，按上文上传 NAME / PROOF 或 ID / PROOF。每个请求只选一份证明。
2. 向同目录下的 `identity` 提交 personId、requestId、basis、field、value、reason，另将归单回执的 assetId、assetEdition 作为十进制字符串 proofId、proofEdition。改证件还需 kind、expiry，过期时须补 expiryNote。不得同时发送旧版直传字段 proof、extension。更正受理后沿用原 caseId、revisionId。旧件、其他经办或用途、过期依据均不可借用。同请求重试使用原回执。命中同名须先通过同名待办核清，证明不能充作本人的新证件。
3. 独立审批人向 `POST /admin/v1/enterprise-personnel-verify/original/view` 提交 caseId、assetId、edition（即 assetEdition）。完整展示原件后向同目录的 `shown` 提交上述字段和本次 readKey。仅下载不得批准。再走审批 preview、change，采用后按日花名册与现行资料查询分别回读人员和版本。

按日花名册的列表不含证件号码。以当日列表的原查询条件、snapshot 和 key 向 `POST /admin/v1/enterprise-personnel-daily/detail` 取在职详情。当前工作和资料矩阵均允许读取时，`masked` 中有 identity.number 的后四位，fields 中没有证件号码。完整号码另向 `POST /admin/v1/enterprise-personnel-daily/reveal` 取，查阅登记成功后才返回，见[员工详情](PER-entry-contract.md#reveal)。历史版本用 `enterprise-personnel-profile/current` 按业务日查询，仅返回版本元数据和掩码。
