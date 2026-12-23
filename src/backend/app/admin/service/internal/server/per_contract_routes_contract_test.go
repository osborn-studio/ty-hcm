// 契约表：EnterprisePersonnel 对浏览器开放的 40 条入口，是所有来源比对的基准。
package server_test

import "net/http"

// perRoutePost 组装一条 POST 契约行，路径为服务前缀加给定部分。
func perRoutePost(suffix, rpc, in, out string) perRouteRow {
	return perRouteRow{http.MethodPost, perRoutesPrefix + suffix, rpc, in, out}
}

// perRouteGet 组装一条 GET 契约行，人员入口中只有能力查询不提交正文。
func perRouteGet(suffix, rpc, in, out string) perRouteRow {
	return perRouteRow{http.MethodGet, perRoutesPrefix + suffix, rpc, in, out}
}

// perRoutesContract 汇总六组主题清单，得到 EnterprisePersonnel 的全部契约行。
func perRoutesContract() []perRouteRow {
	parts := [][]perRouteRow{perRoutesImport(), perRoutesChange(), perRoutesRoster(), perRoutesApproval(), perRoutesDraft(), perRoutesRecord()}
	// 各主题清单分别维护，这里只做合并。
	all := []perRouteRow{}
	for _, part := range parts {
		all = append(all, part...)
	}
	return all
}

// perRoutesImport 列出 8 条导入路径的契约行。
func perRoutesImport() []perRouteRow {
	return []perRouteRow{
		perRoutePost("imports/history/publish", "PublishPersonnelHistoryRule", "PersonnelRuleRequest", "FixedRule"),
		perRoutePost("imports/groups", "PersonnelImportGroups", "PersonnelImportBatchRequest", "PersonnelImportGroupsReply"),
		perRoutePost("imports/select", "PersonnelImportSelect", "PersonnelImportSelectRequest", "PersonnelImportSelectionReply"),
		perRoutePost("imports/confirm", "PersonnelImportConfirm", "PersonnelImportConfirmRequest", "PersonnelImportGroupsReply"),
		// 模板下载与分块上传后按受理号查询进度，错误行经报告文件领取。
		perRoutePost("imports/template", "PersonnelImportTemplate", "PersonnelImportTemplateRequest", "PersonnelImportFileReply"),
		perRoutePost("imports/upload", "UploadPersonnelImport", "PersonnelImportPartRequest", "PersonnelImportProgressReply"),
		perRoutePost("imports/progress", "PersonnelImportProgress", "PersonnelImportQueryRequest", "PersonnelImportProgressReply"),
		perRoutePost("imports/report", "PersonnelImportReport", "PersonnelImportQueryRequest", "PersonnelImportFileReply"),
	}
}

// perRoutesChange 列出 10 条异动路径的契约行：任职、定编决议、离职、借调、调动各自的新建与规则发布。
func perRoutesChange() []perRouteRow {
	return []perRouteRow{
		perRoutePost("terms/create", "CreatePersonnelTerm", "PersonnelTermRequest", "PersonnelApprovalReceipt"),
		perRoutePost("terms/publish", "PublishPersonnelTermRule", "PersonnelRuleRequest", "FixedRule"),
		perRoutePost("resolutions/create", "CreatePersonnelResolution", "PersonnelTermRequest", "PersonnelApprovalReceipt"),
		perRoutePost("resolutions/publish", "PublishPersonnelResolutionRule", "PersonnelRuleRequest", "FixedRule"),
		perRoutePost("exits/create", "CreatePersonnelExit", "PersonnelExitRequest", "PersonnelApprovalReceipt"),
		// 离职、借调与调动的规则发布同样只接收规则变更。
		perRoutePost("exits/publish", "PublishPersonnelExitRule", "PersonnelRuleRequest", "FixedRule"),
		perRoutePost("secondments/create", "CreatePersonnelSecondment", "PersonnelTermRequest", "PersonnelApprovalReceipt"),
		perRoutePost("secondments/publish", "PublishPersonnelSecondmentRule", "PersonnelRuleRequest", "FixedRule"),
		perRoutePost("transfers/create", "CreatePersonnelTransfer", "PersonnelTransferRequest", "PersonnelApprovalReceipt"),
		perRoutePost("transfers/publish", "PublishPersonnelTransferRule", "PersonnelRuleRequest", "FixedRule"),
	}
}

// perRoutesRoster 列出 3 条名册路径的契约行：名册按条件分页，详情与备注按目标人员定位。
func perRoutesRoster() []perRouteRow {
	return []perRouteRow{
		perRoutePost("roster/list", "PersonnelRoster", "PersonnelRosterQuery", "PersonnelRosterReply"),
		perRoutePost("roster/detail", "PersonnelDetail", "PersonnelRosterTarget", "PersonnelRosterReply"),
		perRoutePost("roster/note", "SavePersonnelNote", "PersonnelNoteRequest", "PersonnelRosterItem"),
	}
}

// perRoutesApproval 列出 5 条审批路径的契约行：规则与工作台只读，发布、预览与办理写入。
func perRoutesApproval() []perRouteRow {
	return []perRouteRow{
		perRoutePost("approvals/rules", "PersonnelRules", "Empty", "WorkRules"),
		perRoutePost("approvals/publish", "PublishPersonnelRule", "PersonnelRuleRequest", "FixedRule"),
		perRoutePost("approvals/preview", "PreviewPersonnelApproval", "PersonnelApprovalAction", "PersonnelApprovalReceipt"),
		perRoutePost("approvals/change", "ChangePersonnelApproval", "PersonnelApprovalAction", "PersonnelApprovalReceipt"),
		perRoutePost("approvals/desk", "PersonnelApprovalDesk", "DeskQuery", "WorkDesk"),
	}
}

// perRoutesDraft 列出 7 条草稿路径的契约行：草稿的建、存、读、预览与作废，以及材料上传和下载。
func perRoutesDraft() []perRouteRow {
	return []perRouteRow{
		perRoutePost("drafts/create", "CreatePersonnelDraft", "PersonnelDraftRequest", "PersonnelDraftReply"),
		perRoutePost("drafts/save", "SavePersonnelDraft", "PersonnelDraftRequest", "PersonnelDraftReply"),
		perRoutePost("drafts/read", "ReadPersonnelDraft", "PersonnelDraftRequest", "PersonnelDraftReply"),
		perRoutePost("drafts/preview", "PreviewPersonnelDraft", "PersonnelDraftRequest", "PersonnelDraftReply"),
		perRoutePost("drafts/void", "VoidPersonnelDraft", "PersonnelDraftRequest", "PersonnelDraftReply"),
		// 材料下载返回文件正文，其余草稿动作返回同一草稿回执。
		perRoutePost("drafts/upload", "UploadPersonnelMaterial", "PersonnelUploadRequest", "PersonnelDraftReply"),
		perRoutePost("drafts/download", "DownloadPersonnelMaterial", "PersonnelDownloadRequest", "PersonnelMaterialBody"),
	}
}

// perRoutesRecord 列出 7 条其余路径的契约行：查重、待核、能力、工资预览与导出。
func perRoutesRecord() []perRouteRow {
	return []perRouteRow{
		perRoutePost("match", "MatchPersonnel", "PersonnelMatchRequest", "PersonnelMatchReply"),
		perRoutePost("pending", "PendingPersonnel", "PersonnelMatchRequest", "PersonnelMatchReply"),
		// 能力查询是唯一的 GET 入口，不提交正文。
		perRouteGet("capabilities", "PersonnelCapabilities", "Empty", "PersonnelCapabilitiesReply"),
		perRoutePost("payroll/preview", "PersonnelPayrollPreview", "PersonnelPayrollQuery", "PersonnelPayrollReply"),
		// 导出按受理号创建并查询进度，核对版本与摘要后领取文件。
		perRoutePost("exports/create", "CreatePersonnelExport", "PersonnelExportRequest", "PersonnelExportReply"),
		perRoutePost("exports/progress", "PersonnelExportProgress", "PersonnelExportQuery", "PersonnelExportReply"),
		perRoutePost("exports/download", "DownloadPersonnelExport", "PersonnelExportDownloadRequest", "PersonnelImportFileReply"),
	}
}
