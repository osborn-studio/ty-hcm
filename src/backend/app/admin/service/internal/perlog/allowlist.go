// 人事安全日志的静态动作许可表，只保存已登记的动作名，不接受任何自由文本。
package perlog

// allowedActions 是封闭的动作许可表：固定动作，以及生成文件
// api/gen/go/admin/service/v1/i_enterprise_personnel_http.pb.go 中已注册的人事 RPC 方法名。
// 生成物新增或改名方法时须重新生成并复核本表，这里只登记方法名，不登记路径和参数。
var allowedActions = map[string]struct{}{
	// 审批详情不记录单据和变动内容。
	"ReadPersonnelPageCompare":   {},
	"ListReassignmentCandidates": {},
	"ListPersonnelEntries":       {},
	"ListPersonnelMoves":         {},
	"ListPersonnelExits":         {},
	// 误开专号的办理入口。
	"HandleEntryOwnership": {},
	// 固定动作覆盖导入、导出、审批、清理及未细分的人事后台任务。
	"APPROVAL":  {},
	"CLEANUP":   {},
	"EXPORT":    {},
	"IMPORT":    {},
	"PERSONNEL": {},
	// 档案归属不记录人员号、原因或核对材料。
	"ReadPersonnelRecordIdentity": {},
	"OpenPersonnelRecordPair":     {},
	"InspectPersonnelRecordPair":  {},
	"ReviewPersonnelRecordPair":   {},
	// 本人目的入口只记静态动作名。
	"ListMyEntries":     {},
	"ReadMyEntryStatus": {},
	// 本人资料只记查看动作和结果，不记姓名、工号和公司。
	"ReadMyProfile": {},
	// 资料权限及旧受理的独立 RPC 名，不接收绑定信息或请求号。
	"ReadStewards":       {},
	"SetStewards":        {},
	"ReadFieldMatrix":    {},
	"PreviewFieldMatrix": {},
	"SaveFieldMatrix":    {},
	"FieldHistory":       {},
	"FieldNotices":       {},
	"ListDaily":          {},
	"DetailDaily":        {},
	"RevealDaily":        {},
	"ExportDaily":        {},
	"TemplateIntake":     {},
	"BeginIntake":        {},
	"PartIntake":         {},
	"PreviewIntake":      {},
	"ConfirmIntake":      {},
	"ReadLegacyReceipt":  {},
	"TemplateOpening":    {}, "ListOpening": {}, "DetailOpening": {},
	"PreviewOpening": {}, "SubmitOpening": {}, "ReviewOpening": {},
	"ReadProfileBasis":      {},
	"ChangeProfilePhone":    {},
	"ChangeProfileIdentity": {},
	"ReadProfileCurrent":    {},
	// 入职准备仅记录固定动作。
	"CreateEntryPageDraft":      {},
	"SaveEntryPageDraft":        {},
	"ReadEntryPageDraft":        {},
	"SavePersonnelPageRevision": {},
	"VoidPersonnelPageRevision": {},
	"CheckEntryLogin":           {},
	"IssuePersonnelEntry":       {},
	"ReissueEntry":              {},
	"ListEntryPosts":            {},
	"ChangeEntryArrangement":    {},
	// 同名核对只记录固定方法名，不记录候选、证件或结论。
	// 缺档原工号核对只允许固定动作名。
	"PrepareOldStaff": {}, "UploadOldStaff": {}, "ListOldStaff": {}, "ViewOldStaff": {}, "ShowOldStaff": {}, "DecideOldStaff": {},
	"ListNameTasks": {}, "GetNameTask": {}, "ReadNameOriginal": {}, "DecideNameTask": {},
	// 当面激活的三个入口只记录固定方法名。
	"IssueActivation": {}, "ConsumeActivation": {}, "ReadActivationResult": {},
	// 到岗、亲验与消息待核各自独立动作，不记录证件或来源正文。
	"ArrivalNotices":                  {},
	"PreviewReschedule":               {},
	"SubmitReschedule":                {},
	"ReadReschedule":                  {},
	"RecheckRescheduleExpiry":         {},
	"ReportPersonnelArrival":          {},
	"InspectPersonnelArrival":         {},
	"RecordPersonnelArrivalMessage":   {},
	"RecordPersonnelArrivalObjection": {},
	"VerifyPersonnelArrival":          {},
	"ReadPersonnelArrival":            {},
	// 交接事项查看、办结、更正与人工核对只登记静态方法名。
	"ReadPersonnelFollowups":          {},
	"ReassignPersonnelFollowup":       {},
	"ClosePersonnelFollowup":          {},
	"CorrectPersonnelFollowup":        {},
	"AddPersonnelFollowupNote":        {},
	"ManualCheckPersonnelFollowup":    {},
	"RecordPersonnelFollowupDelivery": {},
	// 核验服务的十一个独立入口只登记方法名。
	"SwitchEntryProxy":      {},
	"SaveEntryProxy":        {},
	"UploadEntryProxyPhoto": {},
	"ViewEntryMaterial":     {},
	"AckEntryMaterialView":  {},
	"VerifyEntryItem":       {},
	"ResolveEntryDispute":   {},
	"WitnessEntryProxy":     {},
	"ReadEntryVerification": {},
	"ViewApprovalOriginal":  {},
	"AckApprovalOriginal":   {},
	"ReadCardBasis":         {},
	"SubmitCard":            {},
	"ListCardReviews":       {},
	"ReturnCard":            {},
	"ConfirmCard":           {},
	"ReadCardPhoto":         {},
	"DisplayCardPhoto":      {},
	"UploadProfileMaterial": {},
	// 以下 40 项为已注册的人事 RPC 方法名。
	"ChangePersonnelApproval":   {},
	"CreatePersonnelDraft":      {},
	"IssuePersonnelExit":        {},
	"CreatePersonnelExit":       {},
	"CreatePersonnelExport":     {},
	"CreatePersonnelResolution": {},
	"CreatePersonnelSecondment": {},
	"CreatePersonnelTerm":       {},
	"CreatePersonnelTransfer":   {},
	// 导出、材料读取、查重及能力入口。
	"AnswerMyEntry":             {},
	"DeclareMyEntry":            {},
	"DownloadPersonnelExport":   {},
	"ReadMyEntry":               {},
	"SaveMyEntry":               {},
	"UploadMyEntryPhoto":        {},
	"DownloadPersonnelMaterial": {},
	"MatchPersonnel":            {},
	"PendingPersonnel":          {},
	"PersonnelApprovalDesk":     {},
	"PersonnelCapabilities":     {},
	"PersonnelDetail":           {},
	"PersonnelExportProgress":   {},
	// 导入处理、名册查询和预览。
	"PersonnelImportConfirm":   {},
	"PersonnelImportGroups":    {},
	"PersonnelImportProgress":  {},
	"PersonnelImportReport":    {},
	"PersonnelImportSelect":    {},
	"PersonnelImportTemplate":  {},
	"PersonnelPayrollPreview":  {},
	"PersonnelRoster":          {},
	"PersonnelRules":           {},
	"PreviewPersonnelApproval": {},
	"PreviewPersonnelDraft":    {},
	// 规则发布只接受生成协议中的动作。
	"PublishPersonnelExitRule":       {},
	"PublishPersonnelHistoryRule":    {},
	"PublishPersonnelResolutionRule": {},
	"PublishPersonnelRule":           {},
	"PublishPersonnelSecondmentRule": {},
	"PublishPersonnelTermRule":       {},
	"PublishPersonnelTransferRule":   {},
	// 草稿、备注写入与上传。
	"ReadPersonnelDraft":      {},
	"SavePersonnelDraft":      {},
	"SavePersonnelNote":       {},
	"UploadPersonnelImport":   {},
	"UploadPersonnelMaterial": {},
	"VoidPersonnelDraft":      {},
}

// allowed 判定动作是否为固定动作或已登记的人事 RPC 方法名。
func allowed(action string) bool {
	// 只做精确匹配，不做大小写、空白或前缀的宽松处理。
	_, ok := allowedActions[action]
	return ok
}
