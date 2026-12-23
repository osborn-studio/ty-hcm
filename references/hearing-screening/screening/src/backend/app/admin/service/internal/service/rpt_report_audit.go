package service

import (
	"context"
	"fmt"

	auditV1 "go-wind-admin/api/gen/go/audit/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// 本文件为报告动作操作审计(计划 565335 任务 0001,闭合 RPT-R08/BR-03):
// 生成(自动/手动)/重试/重新生成落 sys_operation_audit_logs,含操作人/受试记录/版本;
// 文件获取(下载/预览)已由下载路由 API 审计中间件覆盖,不在此重复。
// 写入失败仅告警不阻断主流程(对齐 dat_backfill.auditBackfill 先例)。

// 报告审计动作枚举(afterData.action 语义,资源类型统一 rpt_report)
const (
	rptAuditResourceType   = "rpt_report"      // 审计资源类型
	rptAuditActionGenerate = "GENERATE"        // 手动生成首版(受理)
	rptAuditActionRetry    = "RETRY"           // 手动失败重试(受理)
	rptAuditActionRegen    = "REGENERATE"      // 手动重新生成(受理)
	rptAuditActionAutoDone = "GENERATE_AUTO"   // 自动生成终态
	rptAuditActionManDone  = "GENERATE_MANUAL" // 手动生成终态(worker)
	rptAuditActionDispatch = "DISPATCH"        // 报告分流(SM-09,v1.2,RPT-R53)
)

// rptAuditEntry 审计入参(方法参数 ≤4 约束的参数对象)。
type rptAuditEntry struct {
	Action   string  // 动作语义(上方枚举)
	Username string  // 操作人展示名(自动=system,手动=登录用户名)
	UserID   *uint32 // 操作人/触发人 ID(自动无用户时为 nil)
	Report   *ent.RptReport
	Status   string // 终态/受理时状态(GENERATING/SUCCEEDED/FAILED)
	ErrMsg   string // 失败摘要(成功为空;写入前截断)
	Success  bool   // 动作是否成功语义(最终失败=false)
	Extra    string // 附加 JSON 片段(如分流意愿快照 "accept":"null",v1.2;空则省略)
}

// auditReportAction 写报告动作操作审计(失败仅告警不阻断)。
func (s *RptReportService) auditReportAction(ctx context.Context, e *rptAuditEntry) {
	// 依赖未注入(测试裸构造等异常形态)直接跳过
	if s.operationRepo == nil || e == nil || e.Report == nil {
		return
	}
	// 失败摘要截断防超列宽
	errMsg := e.ErrMsg
	if len(errMsg) > 200 {
		errMsg = errMsg[:200]
	}
	resourceID := uintToStr(e.Report.ID)
	// afterData:动作语义 + 受试记录 + 版本 + 状态(RPT-R08 字段要求);Extra 附加片段(分流意愿快照,RPT-R53)
	extra := ""
	if e.Extra != "" {
		extra = "," + e.Extra
	}
	after := fmt.Sprintf(
		`{"action":"%s","subjectRecordId":%d,"reportId":%d,"version":%d,"status":"%s","errorMessage":"%s"%s}`,
		e.Action, e.Report.SubjectID, e.Report.ID, e.Report.Version, e.Status, errMsg, extra,
	)
	resourceType := rptAuditResourceType
	username := e.Username
	success := e.Success
	req := &auditV1.CreateOperationAuditLogRequest{Data: &auditV1.OperationAuditLog{
		TenantId:     e.Report.TenantID,
		UserId:       e.UserID,
		Username:     &username,
		ResourceType: &resourceType,
		ResourceId:   &resourceID,
		AfterData:    &after,
		Success:      &success,
	}}
	if err := s.operationRepo.Create(ctx, req); err != nil {
		s.log.Warnf("report audit write failed: %v", err)
	}
}
