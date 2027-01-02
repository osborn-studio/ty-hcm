// 人事 HTTP 最外层统一收口追踪、异常隔离和响应元数据。
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/middleware/recovery"
	"github.com/go-kratos/kratos/v2/transport"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	admin "go-wind-admin/api/gen/go/admin/service/v1"
	"go-wind-admin/app/admin/service/internal/perlog"
)

// perHTTPPrefix 是生成代码注册的全部人事路由及未知人事路由的共同前缀。
const perHTTPPrefix = "/admin/v1/enterprise-personnel/"

// perHTTPActions 以真实注册路径映射生成常量中的 RPC 方法名，拒绝请求自由文本。
var perHTTPActions = map[string]string{
	"/admin/v1/enterprise-personnel/drafts/entry/create":  path.Base(admin.OperationPersonnelPageDraftCreateEntryPageDraft),
	"/admin/v1/enterprise-personnel/drafts/entry/save":    path.Base(admin.OperationPersonnelPageDraftSaveEntryPageDraft),
	"/admin/v1/enterprise-personnel/drafts/entry/read":    path.Base(admin.OperationPersonnelPageDraftReadEntryPageDraft),
	"/admin/v1/enterprise-personnel/drafts/revision/save": path.Base(admin.OperationPersonnelPageDraftSavePersonnelPageRevision),
	"/admin/v1/enterprise-personnel/drafts/revision/void": path.Base(admin.OperationPersonnelPageDraftVoidPersonnelPageRevision),
	// 仅记录固定动作。
	"/admin/v1/enterprise-personnel/drafts/arrange": path.Base(admin.OperationPersonnelPreparationChangeEntryArrangement),
	// 仅记录固定动作。
	"/admin/v1/enterprise-personnel/drafts/posts": path.Base(admin.OperationPersonnelPreparationListEntryPosts),
	// 仅记录固定动作。
	"/admin/v1/enterprise-personnel/drafts/login": path.Base(admin.OperationPersonnelPreparationCheckEntryLogin),
	// 审批详情仅登记固定动作。
	"/admin/v1/enterprise-personnel/approvals/candidates": path.Base(admin.OperationPersonnelReassignmentListReassignmentCandidates),
	"/admin/v1/enterprise-personnel/approvals/compare":    path.Base(admin.OperationPersonnelPageCompareReadPersonnelPageCompare),
	"/admin/v1/enterprise-personnel/entries/list":         path.Base(admin.OperationPersonnelPagesListPersonnelEntries),
	"/admin/v1/enterprise-personnel/moves/list":           path.Base(admin.OperationPersonnelPagesListPersonnelMoves),
	"/admin/v1/enterprise-personnel/exits/list":           path.Base(admin.OperationPersonnelPagesListPersonnelExits),
	// 首次发单只记录固定方法名，草稿和登记内容不进入日志。
	"/admin/v1/enterprise-personnel/drafts/issue": path.Base(admin.OperationPersonnelIssueIssuePersonnelEntry),
	// 专号纠错仅记录固定动作，证件、账号和依据不进入日志。
	"/admin/v1/enterprise-personnel/drafts/ownership": path.Base(admin.OperationPersonnelIssueHandleEntryOwnership),
	// 独立重开入口，版本、登记及身份均不得写入请求日志。
	"/admin/v1/enterprise-personnel-reissue/reopen": path.Base(admin.OperationPersonnelReissueReissueEntry),
	// 合拆原因、临时号码和逐份核实均不得进入日志。
	"/admin/v1/enterprise-personnel-records/identity": path.Base(admin.OperationPersonnelRecordsReadPersonnelRecordIdentity),
	"/admin/v1/enterprise-personnel-records/open":     path.Base(admin.OperationPersonnelRecordsOpenPersonnelRecordPair),
	"/admin/v1/enterprise-personnel-records/inspect":  path.Base(admin.OperationPersonnelRecordsInspectPersonnelRecordPair),
	"/admin/v1/enterprise-personnel-records/review":   path.Base(admin.OperationPersonnelRecordsReviewPersonnelRecordPair),
	// 当面激活只记录固定方法名，凭据和口令永不进入日志。
	"/admin/v1/enterprise-personnel-activation/issue":  path.Base(admin.OperationPersonnelActivationIssueActivation),
	"/admin/v1/personnel-activation/consume":           path.Base(admin.OperationPersonnelActivationConsumeActivation),
	"/admin/v1/enterprise-personnel-activation/result": path.Base(admin.OperationPersonnelActivationReadActivationResult),
	// 核验入口使用独立方法名，请求正文与身份均不进入日志。
	"/admin/v1/enterprise-personnel-verify/proxy/switch":    path.Base(admin.OperationPersonnelVerifySwitchEntryProxy),
	"/admin/v1/enterprise-personnel-verify/proxy/save":      path.Base(admin.OperationPersonnelVerifySaveEntryProxy),
	"/admin/v1/enterprise-personnel-verify/proxy/upload":    path.Base(admin.OperationPersonnelVerifyUploadEntryProxyPhoto),
	"/admin/v1/enterprise-personnel-verify/material/view":   path.Base(admin.OperationPersonnelVerifyViewEntryMaterial),
	"/admin/v1/enterprise-personnel-verify/material/shown":  path.Base(admin.OperationPersonnelVerifyAckEntryMaterialView),
	"/admin/v1/enterprise-personnel-verify/item/verify":     path.Base(admin.OperationPersonnelVerifyVerifyEntryItem),
	"/admin/v1/enterprise-personnel-verify/dispute/resolve": path.Base(admin.OperationPersonnelVerifyResolveEntryDispute),
	"/admin/v1/enterprise-personnel-verify/proxy/witness":   path.Base(admin.OperationPersonnelVerifyWitnessEntryProxy),
	"/admin/v1/enterprise-personnel-verify/read":            path.Base(admin.OperationPersonnelVerifyReadEntryVerification),
	"/admin/v1/enterprise-personnel-verify/original/view":   path.Base(admin.OperationPersonnelVerifyViewApprovalOriginal),
	"/admin/v1/enterprise-personnel-verify/original/shown":  path.Base(admin.OperationPersonnelVerifyAckApprovalOriginal),
	// 本人状态独立登记，参数永不进入日志。
	"/admin/v1/enterprise-personnel-entry/list":   path.Base(admin.OperationPersonnelEntryListMyEntries),
	"/admin/v1/enterprise-personnel-entry/status": path.Base(admin.OperationPersonnelEntryReadMyEntryStatus),
	// 资料权限与存量回查只使用独立方法名。
	"/admin/v1/enterprise-personnel-fields/stewards/read": path.Base(admin.OperationPersonnelStewardsReadStewards),
	"/admin/v1/enterprise-personnel-fields/stewards/set":  path.Base(admin.OperationPersonnelStewardsSetStewards),
	"/admin/v1/enterprise-personnel-fields/read":          path.Base(admin.OperationPersonnelFieldsReadFieldMatrix),
	"/admin/v1/enterprise-personnel-fields/preview":       path.Base(admin.OperationPersonnelFieldsPreviewFieldMatrix),
	"/admin/v1/enterprise-personnel-fields/save":          path.Base(admin.OperationPersonnelFieldsSaveFieldMatrix),
	"/admin/v1/enterprise-personnel-fields/history":       path.Base(admin.OperationPersonnelFieldsFieldHistory),
	"/admin/v1/enterprise-personnel-fields/notices":       path.Base(admin.OperationPersonnelFieldsFieldNotices),
	// 到岗事实与消息来源只按固定动作名记录，正文永不进入日志。
	"/admin/v1/enterprise-personnel/exits/issue":        path.Base(admin.OperationPersonnelExitIssuePersonnelExit),
	"/admin/v1/enterprise-personnel-arrival/notices":    path.Base(admin.OperationPersonnelArrivalArrivalNotices),
	"/admin/v1/enterprise-personnel-reschedule/preview": path.Base(admin.OperationPersonnelReschedulePreviewReschedule),
	"/admin/v1/enterprise-personnel-reschedule/submit":  path.Base(admin.OperationPersonnelRescheduleSubmitReschedule),
	"/admin/v1/enterprise-personnel-reschedule/read":    path.Base(admin.OperationPersonnelRescheduleReadReschedule),
	"/admin/v1/enterprise-personnel-reschedule/expiry":  path.Base(admin.OperationPersonnelRescheduleRecheckRescheduleExpiry),
	"/admin/v1/enterprise-personnel-arrival/report":     path.Base(admin.OperationPersonnelArrivalReportPersonnelArrival),
	"/admin/v1/enterprise-personnel-arrival/inspect":    path.Base(admin.OperationPersonnelArrivalInspectPersonnelArrival),
	"/admin/v1/enterprise-personnel-arrival/message":    path.Base(admin.OperationPersonnelArrivalRecordPersonnelArrivalMessage),
	"/admin/v1/enterprise-personnel-arrival/objection":  path.Base(admin.OperationPersonnelArrivalRecordPersonnelArrivalObjection),
	"/admin/v1/enterprise-personnel-arrival/verify":     path.Base(admin.OperationPersonnelArrivalVerifyPersonnelArrival),
	"/admin/v1/enterprise-personnel-arrival/detail":     path.Base(admin.OperationPersonnelArrivalReadPersonnelArrival),
	// 交接事项只按固定方法名记录，事项依据和办理内容永不进入日志。
	"/admin/v1/enterprise-personnel-followup/detail":   path.Base(admin.OperationPersonnelFollowupReadPersonnelFollowups),
	"/admin/v1/enterprise-personnel-followup/reassign": path.Base(admin.OperationPersonnelFollowupReassignPersonnelFollowup),
	"/admin/v1/enterprise-personnel-followup/close":    path.Base(admin.OperationPersonnelFollowupClosePersonnelFollowup),
	"/admin/v1/enterprise-personnel-followup/correct":  path.Base(admin.OperationPersonnelFollowupCorrectPersonnelFollowup),
	"/admin/v1/enterprise-personnel-followup/note":     path.Base(admin.OperationPersonnelFollowupAddPersonnelFollowupNote),
	"/admin/v1/enterprise-personnel-followup/manual":   path.Base(admin.OperationPersonnelFollowupManualCheckPersonnelFollowup),
	"/admin/v1/enterprise-personnel-followup/result":   path.Base(admin.OperationPersonnelFollowupRecordPersonnelFollowupDelivery),
	"/admin/v1/enterprise-personnel-opening/template":  path.Base(admin.OperationPersonnelOpeningPageTemplateOpening),
	"/admin/v1/enterprise-personnel-opening/list":      path.Base(admin.OperationPersonnelOpeningPageListOpening),
	"/admin/v1/enterprise-personnel-opening/detail":    path.Base(admin.OperationPersonnelOpeningPageDetailOpening),
	"/admin/v1/enterprise-personnel-opening/preview":   path.Base(admin.OperationPersonnelOpeningPreviewOpening),
	"/admin/v1/enterprise-personnel-opening/submit":    path.Base(admin.OperationPersonnelOpeningSubmitOpening),
	// 名单、资料更正和同名核对只登记受控动作，不记录正文。
	"/admin/v1/enterprise-personnel-daily/list":       path.Base(admin.OperationPersonnelDailyListDaily),
	"/admin/v1/enterprise-personnel-daily/detail":     path.Base(admin.OperationPersonnelDailyDetailDaily),
	"/admin/v1/enterprise-personnel-daily/reveal":     path.Base(admin.OperationPersonnelDailyRevealDaily),
	"/admin/v1/enterprise-personnel-daily/export":     path.Base(admin.OperationPersonnelDailyExportDaily),
	"/admin/v1/enterprise-personnel-intake/template":  path.Base(admin.OperationPersonnelIntakeTemplateIntake),
	"/admin/v1/enterprise-personnel-intake/begin":     path.Base(admin.OperationPersonnelIntakeBeginIntake),
	"/admin/v1/enterprise-personnel-intake/part":      path.Base(admin.OperationPersonnelIntakePartIntake),
	"/admin/v1/enterprise-personnel-intake/preview":   path.Base(admin.OperationPersonnelIntakePreviewIntake),
	"/admin/v1/enterprise-personnel-intake/confirm":   path.Base(admin.OperationPersonnelIntakeConfirmIntake),
	"/admin/v1/enterprise-personnel-profile/basis":    path.Base(admin.OperationPersonnelProfileReadProfileBasis),
	"/admin/v1/enterprise-personnel-profile/phone":    path.Base(admin.OperationPersonnelProfileChangeProfilePhone),
	"/admin/v1/enterprise-personnel-profile/identity": path.Base(admin.OperationPersonnelProfileChangeProfileIdentity),
	"/admin/v1/enterprise-personnel-profile/current":  path.Base(admin.OperationPersonnelProfileReadProfileCurrent),
	"/admin/v1/enterprise-personnel/names/tasks":      path.Base(admin.OperationNameReviewListNameTasks),
	"/admin/v1/enterprise-personnel/names/task":       path.Base(admin.OperationNameReviewGetNameTask),
	"/admin/v1/enterprise-personnel/names/original":   path.Base(admin.OperationNameReviewReadNameOriginal),
	"/admin/v1/enterprise-personnel/names/decide":     path.Base(admin.OperationNameReviewDecideNameTask),
	"/admin/v1/enterprise-personnel-opening/review":   path.Base(admin.OperationPersonnelOpeningReviewOpening),
	"/admin/v1/enterprise-personnel-legacy/receipt":   path.Base(admin.OperationPersonnelLegacyReadLegacyReceipt),
	// 本人专用入口每次只受理本人当前单据，字段名和内容均不进入日志。
	"/admin/v1/my-entry/read":                             path.Base(admin.OperationPersonnelSelfReadMyEntry),
	"/admin/v1/my-entry/save":                             path.Base(admin.OperationPersonnelSelfSaveMyEntry),
	"/admin/v1/my-entry/declare":                          path.Base(admin.OperationPersonnelSelfDeclareMyEntry),
	"/admin/v1/my-entry/photo":                            path.Base(admin.OperationPersonnelSelfUploadMyEntryPhoto),
	"/admin/v1/my-entry/answer":                           path.Base(admin.OperationPersonnelSelfAnswerMyEntry),
	"/admin/v1/enterprise-personnel-profile/card/basis":   path.Base(admin.OperationPersonnelProfileReadCardBasis),
	"/admin/v1/enterprise-personnel-profile/card/submit":  path.Base(admin.OperationPersonnelProfileSubmitCard),
	"/admin/v1/enterprise-personnel-profile/card/reviews": path.Base(admin.OperationPersonnelProfileListCardReviews),
	"/admin/v1/enterprise-personnel-profile/card/return":  path.Base(admin.OperationPersonnelProfileReturnCard),
	"/admin/v1/enterprise-personnel-profile/card/confirm": path.Base(admin.OperationPersonnelProfileConfirmCard),
	"/admin/v1/enterprise-personnel-profile/card/photo":   path.Base(admin.OperationPersonnelProfileReadCardPhoto),
	"/admin/v1/enterprise-personnel-profile/card/display": path.Base(admin.OperationPersonnelProfileDisplayCardPhoto),
	"/admin/v1/enterprise-personnel-profile/material":     path.Base(admin.OperationPersonnelProfileUploadProfileMaterial),
	// 原始四十项操作。
	"/admin/v1/enterprise-personnel/imports/history/publish": path.Base(admin.OperationEnterprisePersonnelPublishPersonnelHistoryRule),
	"/admin/v1/enterprise-personnel/imports/groups":          path.Base(admin.OperationEnterprisePersonnelPersonnelImportGroups),
	"/admin/v1/enterprise-personnel/imports/select":          path.Base(admin.OperationEnterprisePersonnelPersonnelImportSelect),
	"/admin/v1/enterprise-personnel/imports/confirm":         path.Base(admin.OperationEnterprisePersonnelPersonnelImportConfirm),
	"/admin/v1/enterprise-personnel/imports/template":        path.Base(admin.OperationEnterprisePersonnelPersonnelImportTemplate),
	"/admin/v1/enterprise-personnel/imports/upload":          path.Base(admin.OperationEnterprisePersonnelUploadPersonnelImport),
	"/admin/v1/enterprise-personnel/imports/progress":        path.Base(admin.OperationEnterprisePersonnelPersonnelImportProgress),
	"/admin/v1/enterprise-personnel/imports/report":          path.Base(admin.OperationEnterprisePersonnelPersonnelImportReport),
	// 人员异动与审批规则。
	"/admin/v1/enterprise-personnel/resolutions/create":  path.Base(admin.OperationEnterprisePersonnelCreatePersonnelResolution),
	"/admin/v1/enterprise-personnel/resolutions/publish": path.Base(admin.OperationEnterprisePersonnelPublishPersonnelResolutionRule),
	"/admin/v1/enterprise-personnel/exits/create":        path.Base(admin.OperationEnterprisePersonnelCreatePersonnelExit),
	"/admin/v1/enterprise-personnel/exits/publish":       path.Base(admin.OperationEnterprisePersonnelPublishPersonnelExitRule),
	"/admin/v1/enterprise-personnel/secondments/create":  path.Base(admin.OperationEnterprisePersonnelCreatePersonnelSecondment),
	"/admin/v1/enterprise-personnel/secondments/publish": path.Base(admin.OperationEnterprisePersonnelPublishPersonnelSecondmentRule),
	"/admin/v1/enterprise-personnel/transfers/create":    path.Base(admin.OperationEnterprisePersonnelCreatePersonnelTransfer),
	"/admin/v1/enterprise-personnel/transfers/publish":   path.Base(admin.OperationEnterprisePersonnelPublishPersonnelTransferRule),
	"/admin/v1/enterprise-personnel/terms/create":        path.Base(admin.OperationEnterprisePersonnelCreatePersonnelTerm),
	"/admin/v1/enterprise-personnel/terms/publish":       path.Base(admin.OperationEnterprisePersonnelPublishPersonnelTermRule),
	// 名册及审批入口。
	"/admin/v1/enterprise-personnel/roster/list":       path.Base(admin.OperationEnterprisePersonnelPersonnelRoster),
	"/admin/v1/enterprise-personnel/roster/detail":     path.Base(admin.OperationEnterprisePersonnelPersonnelDetail),
	"/admin/v1/enterprise-personnel/roster/note":       path.Base(admin.OperationEnterprisePersonnelSavePersonnelNote),
	"/admin/v1/enterprise-personnel/approvals/rules":   path.Base(admin.OperationEnterprisePersonnelPersonnelRules),
	"/admin/v1/enterprise-personnel/approvals/publish": path.Base(admin.OperationEnterprisePersonnelPublishPersonnelRule),
	"/admin/v1/enterprise-personnel/approvals/preview": path.Base(admin.OperationEnterprisePersonnelPreviewPersonnelApproval),
	"/admin/v1/enterprise-personnel/approvals/change":  path.Base(admin.OperationEnterprisePersonnelChangePersonnelApproval),
	"/admin/v1/enterprise-personnel/approvals/desk":    path.Base(admin.OperationEnterprisePersonnelPersonnelApprovalDesk),
	// 入职草稿与材料访问。
	"/admin/v1/enterprise-personnel/drafts/create":   path.Base(admin.OperationEnterprisePersonnelCreatePersonnelDraft),
	"/admin/v1/enterprise-personnel/drafts/save":     path.Base(admin.OperationEnterprisePersonnelSavePersonnelDraft),
	"/admin/v1/enterprise-personnel/drafts/read":     path.Base(admin.OperationEnterprisePersonnelReadPersonnelDraft),
	"/admin/v1/enterprise-personnel/drafts/preview":  path.Base(admin.OperationEnterprisePersonnelPreviewPersonnelDraft),
	"/admin/v1/enterprise-personnel/drafts/void":     path.Base(admin.OperationEnterprisePersonnelVoidPersonnelDraft),
	"/admin/v1/enterprise-personnel/drafts/upload":   path.Base(admin.OperationEnterprisePersonnelUploadPersonnelMaterial),
	"/admin/v1/enterprise-personnel/drafts/download": path.Base(admin.OperationEnterprisePersonnelDownloadPersonnelMaterial),
	// 原册核对只登记操作名，不记录证明、姓名或工号。
	"/admin/v1/enterprise-personnel/old-staff/prepare": path.Base(admin.OperationPersonnelIssuePrepareOldStaff),
	"/admin/v1/enterprise-personnel/old-staff/upload":  path.Base(admin.OperationPersonnelIssueUploadOldStaff),
	"/admin/v1/enterprise-personnel/old-staff/tasks":   path.Base(admin.OperationPersonnelIssueListOldStaff),
	"/admin/v1/enterprise-personnel/old-staff/view":    path.Base(admin.OperationPersonnelIssueViewOldStaff),
	"/admin/v1/enterprise-personnel/old-staff/shown":   path.Base(admin.OperationPersonnelIssueShowOldStaff),
	"/admin/v1/enterprise-personnel/old-staff/decide":  path.Base(admin.OperationPersonnelIssueDecideOldStaff),
	// 查重、能力、工资及导出。
	"/admin/v1/enterprise-personnel/match":            path.Base(admin.OperationEnterprisePersonnelMatchPersonnel),
	"/admin/v1/enterprise-personnel/pending":          path.Base(admin.OperationEnterprisePersonnelPendingPersonnel),
	"/admin/v1/enterprise-personnel/capabilities":     path.Base(admin.OperationEnterprisePersonnelPersonnelCapabilities),
	"/admin/v1/enterprise-personnel/payroll/preview":  path.Base(admin.OperationEnterprisePersonnelPersonnelPayrollPreview),
	"/admin/v1/enterprise-personnel/exports/create":   path.Base(admin.OperationEnterprisePersonnelCreatePersonnelExport),
	"/admin/v1/enterprise-personnel/exports/progress": path.Base(admin.OperationEnterprisePersonnelPersonnelExportProgress),
	"/admin/v1/enterprise-personnel/exports/download": path.Base(admin.OperationEnterprisePersonnelDownloadPersonnelExport),
	// 本人资料只记查看动作，姓名、工号和公司不进入日志。
	"/admin/v1/hcm/my-profile": path.Base(admin.OperationPersonnelMyProfileReadMyProfile),
}

// isPersonnelHTTP 只按固定前缀识别人事链路，不读取查询或正文。
func isPersonnelHTTP(r *http.Request) bool {
	for _, prefix := range []string{
		"/admin/v1/enterprise-personnel-reschedule/", "/admin/v1/enterprise-personnel-reissue/", "/admin/v1/enterprise-personnel-activation/",
		"/admin/v1/personnel-activation/", "/admin/v1/enterprise-personnel-records/", "/admin/v1/enterprise-personnel-entry/",
		"/admin/v1/enterprise-personnel-profile/", "/admin/v1/enterprise-personnel-verify/", "/admin/v1/my-entry/",
		"/admin/v1/enterprise-personnel-daily/", "/admin/v1/enterprise-personnel-intake/", perHTTPPrefix,
		"/admin/v1/enterprise-personnel-fields/", "/admin/v1/enterprise-personnel-legacy/", "/admin/v1/enterprise-personnel-opening/",
		"/admin/v1/enterprise-personnel-arrival/", "/admin/v1/enterprise-personnel-followup/", "/admin/v1/hcm/my-profile",
	} {
		if strings.HasPrefix(r.URL.Path, prefix) {
			return true
		}
	}
	return false
}

// personnelAction 返回注册 RPC 方法名，未知路由统一使用 PERSONNEL。
func personnelAction(r *http.Request) string {
	if action, ok := perHTTPActions[r.URL.Path]; ok {
		return action
	}
	return "PERSONNEL"
}

// personnelRecovery 让人事 panic 到达受控 HTTP 外层，其他 RPC 保持原恢复行为。
func personnelRecovery() middleware.Middleware {
	original := recovery.Recovery()
	return func(next middleware.Handler) middleware.Handler {
		recovered := original(next)
		return func(ctx context.Context, req any) (any, error) {
			r, ok := khttp.RequestFromServerContext(ctx)
			if ok && isPersonnelHTTP(r) {
				return invokePersonnelRPC(ctx, req, next)
			}
			return recovered(ctx, req)
		}
	}
}

// invokePersonnelRPC 在 Kratos 取消内部计时器前记下真正的超时，不带出业务错误原值。
func invokePersonnelRPC(ctx context.Context, req any, next middleware.Handler) (any, error) {
	reply, err := next(ctx, req)
	// 外层过滤器看不到路由内层设置的超时，必须在返回时读取。
	if ctx.Err() == context.DeadlineExceeded {
		tr, _ := transport.FromServerContext(ctx)
		if h, ok := tr.(khttp.ResponseTransporter); ok {
			if out, ok := h.Response().(*perHTTPWriter); ok {
				out.timeout = true
			}
		}
	}
	return reply, err
}

// servePersonnelHTTP 先启动受控追踪，再进入正文限制和真实路由。
func servePersonnelHTTP(w http.ResponseWriter, r *http.Request, next http.Handler) {
	ctx, err := perlog.Begin(r.Context(), personnelAction(r))
	if err != nil {
		writePersonnelUnavailable(w)
		return
	}
	out := &perHTTPWriter{ResponseWriter: w}
	r = r.WithContext(ctx)
	// 崩溃原值不得离开本层，结束记录只使用固定分类。
	defer func() {
		recovered := recover()
		if recovered != nil {
			out.rejectPanic()
		}
		out.finish(perlog.Trace(ctx))
		out.record(ctx, recovered != nil)
	}()
	serveReceived(out, r, next)
}

// serveReceived 名单的大文件先排队再收，同时展开几份会占满内存。正文收完才进入真实路由。
func serveReceived(w http.ResponseWriter, r *http.Request, next http.Handler) {
	leave, ok := openingFiles.enter(w, r)
	if !ok {
		return
	}
	defer leave()
	if limitPersonnelBody(w, r) {
		next.ServeHTTP(w, r)
	}
}

// writePersonnelUnavailable 在追踪未启动时固定拒绝，禁止无日志放行。
func writePersonnelUnavailable(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte(`{"code":503,"reason":"PER_UNAVAILABLE","message":"人员服务暂不可用"}`))
}

// record 保留已发的真实状态码，额外区分崩溃、超时和未写完的下载。
func (w *perHTTPWriter) record(ctx context.Context, panicked bool) {
	var cause error
	switch {
	case panicked:
		cause = perlog.ErrPanic
	case w.timeout || ctx.Err() == context.DeadlineExceeded:
		cause = context.DeadlineExceeded
	case w.failed:
		cause = io.ErrShortWrite
	}
	_ = perlog.Record(ctx, strconv.Itoa(w.status), cause)
}

// perHTTPWriter 缓冲错误响应以替换追踪号，成功响应仍直接写出。
type perHTTPWriter struct {
	timeout             bool         // 路由内部已超时
	failed              bool         // 写入错误或短写，不保存驱动详情
	http.ResponseWriter              // 原响应出口
	status              int          // 本次 HTTP 状态
	body                bytes.Buffer // 待对齐追踪号的错误正文
}

// WriteHeader 延迟发送错误头，成功头保持原行为。
func (w *perHTTPWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	if status < http.StatusBadRequest {
		w.ResponseWriter.WriteHeader(status)
	}
}

// Write 缓冲错误正文，成功正文不增加额外内存副本。
func (w *perHTTPWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if w.status >= http.StatusBadRequest {
		return w.body.Write(data)
	}
	return w.send(data)
}

// Flush 只刷新已确定成功的响应，错误响应仍等待元数据对齐。
func (w *perHTTPWriter) Flush() {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if w.status < http.StatusBadRequest {
		if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
			flusher.Flush()
		}
	}
}

// Unwrap 支持标准 ResponseController 访问原出口。
func (w *perHTTPWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// rejectPanic 在尚未发送成功响应时改成固定 500，绝不记录崩溃原值。
func (w *perHTTPWriter) rejectPanic() {
	if w.status > 0 && w.status < http.StatusBadRequest {
		return
	}
	w.status = 0
	w.body.Reset()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusInternalServerError)
	_, _ = w.Write([]byte(`{"code":500,"reason":"PER_UNAVAILABLE","message":"人员服务暂不可用"}`))
}

// finish 发送默认状态，并在错误出口写入同号 metadata.traceId。
func (w *perHTTPWriter) finish(trace string) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if w.status < http.StatusBadRequest {
		return
	}
	body := perHTTPTraceBody(w.body.Bytes(), trace)
	w.Header().Del("Content-Length")
	w.ResponseWriter.WriteHeader(w.status)
	_, _ = w.send(body)
}

// perHTTPTraceBody 保留原错误码、原因和消息，只替换或补充追踪元数据。
func perHTTPTraceBody(body []byte, trace string) []byte {
	var out map[string]any
	if json.Unmarshal(body, &out) != nil || out == nil {
		return body
	}
	// 仅处理已解码的错误对象，不读取请求数据。
	metadata, ok := out["metadata"].(map[string]any)
	if !ok {
		metadata = make(map[string]any)
		out["metadata"] = metadata
	}
	metadata["traceId"] = trace
	raw, err := json.Marshal(out)
	if err != nil {
		return body
	}
	return raw
}

// send 只保存失败标记，将原写入结果交还调用方，不打印正文和驱动错误。
func (w *perHTTPWriter) send(data []byte) (int, error) {
	n, err := w.ResponseWriter.Write(data)
	if err != nil || n != len(data) {
		w.failed = true
	}
	return n, err
}
