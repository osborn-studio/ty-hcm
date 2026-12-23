package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/tx7do/go-utils/trans"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/rptreport"
	entsubject "go-wind-admin/app/admin/service/internal/data/ent/subject"
	appViewer "go-wind-admin/pkg/entgo/viewer"
	"go-wind-admin/pkg/task"
)

// 本文件为报告生成 worker(计划 805779 任务 0007,设计 §3.2/§4.2):
// 自动/手动统一处理;失败经 retry_count 计数交 Asynq 重试,≥3 次置 FAILED(旅程不动);
// 成功事务内置 SUCCEEDED + AdvanceJourneyInTx(REPORTED)。

// rptAutoRetryLimit 自动重试上限(总 PRD §5.3.1:失败自动重试 3 次)。
const rptAutoRetryLimit = 3

// defaultObjectPut 报告产物默认写入实现(constructor 注入;单测以同包字段替身覆盖)。
func (s *RptReportService) defaultObjectPut(ctx context.Context, ref ossObjectRef, pdf []byte) error {
	// 对象存储未注入(异常部署形态):明确报错走失败路径
	if s.mc == nil {
		return fmt.Errorf("对象存储客户端未注入")
	}
	// 逻辑桶保障(单桶模式为 no-op)
	if err := s.mc.EnsureBucketExists(ctx, rptReportBucket); err != nil {
		return err
	}
	return putOSSObject(ctx, s.mc, ref, pdf)
}

// AsyncGenerate rpt:generate 订阅处理器(SystemViewer 上下文,对齐 AsyncParse 范式)。
func (s *RptReportService) AsyncGenerate(taskType string, taskData *task.RptGenerateTaskData) error {
	// 载荷非法:重试无意义,记日志返回 nil
	if taskData == nil || taskData.SubjectId == 0 {
		s.log.Errorf("[%s] 无效任务载荷", taskType)
		return nil
	}
	ctx := appViewer.NewSystemViewerContext(context.Background())
	s.log.Infof("[%s] 开始生成报告 subject=%d report=%d", taskType, taskData.SubjectId, taskData.ReportId)
	// 定位目标报告行(幂等短路返回 nil 行)
	row, subj, err := s.resolveGenerateTarget(ctx, taskData)
	if err != nil {
		return err
	}
	if row == nil {
		s.log.Infof("[%s] subject=%d 幂等短路,无需生成", taskType, taskData.SubjectId)
		return nil
	}
	return s.executeGenerate(ctx, row, subj)
}

// resolveGenerateTarget 定位/建立 GENERATING 行:
// ReportId>0=手动生成/重试的既有行;ReportId=0=自动首版(DR-04 已有版本 no-op)。
func (s *RptReportService) resolveGenerateTarget(ctx context.Context, taskData *task.RptGenerateTaskData) (*ent.RptReport, *ent.Subject, error) {
	// 手动路径:目标行必须仍在 GENERATING(状态幂等短路,RPT-R04)
	if taskData.ReportId > 0 {
		return s.resolveManualTarget(ctx, taskData.ReportId)
	}
	// 自动首版路径
	subj, err := s.subjectRepo.GetEntityAdmin(ctx, taskData.SubjectId)
	if err != nil {
		return nil, nil, err
	}
	// 记录缺失/未完成检测:任务终止(记日志,不重试)
	if subj == nil || data.JourneyRank(subj.JourneyStatus) < data.JourneyRank(entsubject.JourneyStatusTested) {
		s.log.Warnf("subject=%d 不存在或未完成检测,自动生成终止", taskData.SubjectId)
		return nil, nil, nil
	}
	// DR-04/P1-10:临界区内定位自动目标——非 GENERATING 版本短路 / 僵尸 GENERATING 续跑 / 无版本建首版
	row, locked, err := s.repo.ResolveAutoTarget(ctx, subj.ID)
	if err != nil {
		return nil, nil, err
	}
	// row==nil:已出首版,幂等短路(locked 忽略)
	return row, locked, nil
}

// resolveManualTarget 手动/重试路径的行定位与状态短路。
func (s *RptReportService) resolveManualTarget(ctx context.Context, reportID uint32) (*ent.RptReport, *ent.Subject, error) {
	row, err := s.repo.GetByID(ctx, reportID)
	if err != nil {
		return nil, nil, err
	}
	// 行缺失/非生成中:幂等短路
	if row == nil || row.Status != rptreport.StatusGenerating {
		return nil, nil, nil
	}
	subj, err := s.subjectRepo.GetEntityAdmin(ctx, row.SubjectID)
	if err != nil {
		return nil, nil, err
	}
	// 受试记录缺失(异常数据):直接置失败,不重试
	if subj == nil {
		_ = s.repo.MarkFailed(ctx, row.ID, "受试记录不存在")
		return nil, nil, nil
	}
	return row, subj, nil
}

// executeGenerate 生成主流程:装配 → 渲染 → 体积校验 → 落对象 → 事务置成功+旅程接力。
func (s *RptReportService) executeGenerate(ctx context.Context, row *ent.RptReport, subj *ent.Subject) error {
	// ② 装配(与 summary 接口共用,RPT-R33)
	bundle, err := s.assembler.BuildSummary(ctx, subj.ID)
	if err != nil {
		return s.failStep(ctx, row, "装配报告数据失败: "+err.Error())
	}
	// 回填渲染专属抬头(版本/生成时间,RPT-R43)
	bundle.Data.Header.Version = fmt.Sprintf("v%d", row.Version)
	bundle.Data.Header.GeneratedAt = time.Now().Format("2006-01-02 15:04:05")
	// ④ 渲染 + 体积上限(RPT-R42)
	pdf, err := s.renderer.Render(bundle.Data)
	if err != nil {
		return s.failStep(ctx, row, "渲染 PDF 失败: "+err.Error())
	}
	// ④.5 追加耳镜 PDF(取最新一份;best-effort,任何异常返回原 PDF 不阻断报告,计划 203834 任务 0008)
	// 若报告正文已内联渲染设备 XML 解析出的耳镜图,则不再追加医生上传的耳镜 PDF,
	// 避免同一批耳镜图在正文与末尾整页重复显示(耳镜图去重 owner 决策)。
	if !summaryHasOtoscopyImages(bundle.Data) {
		pdf = s.mergeOtoscopy(ctx, pdf, subj.ID)
	}
	// 体积上限对**合并后**成品判定(RPT-R42);合并本身已做体积闸门,此处兜住渲染主体超限
	if len(pdf) > rptReportMaxSize {
		return s.failStep(ctx, row, fmt.Sprintf("PDF 体积 %d 超过 10MB 上限", len(pdf)))
	}
	// ⑤ 落对象(确定性键,重试幂等覆盖 DR-05)
	product := buildRptProduct(row, subj, bundle, len(pdf))
	s.log.Infof("【检测报告管理】调用远程接口-MinIO写入, 请求=bucket:%s key:%s size:%d", product.Bucket, product.Key, len(pdf))
	if err = s.objectPut(ctx, ossObjectRef{Bucket: product.Bucket, Key: product.Key, ContentType: "application/pdf"}, pdf); err != nil {
		s.log.Errorf("put report object failed: %s", err.Error())
		return s.failStep(ctx, row, "报告产物存储失败: "+err.Error())
	}
	s.log.Infof("【检测报告管理】调用远程接口-MinIO写入, 响应=ok")
	// ⑥ 事务:置 SUCCEEDED + 旅程接力 REPORTED(RPT-R07,max 语义幂等)
	return s.finalizeGenerate(ctx, row, subj, product)
}

// buildRptProduct 组装成功产物参数(对象键/文件名/结论落列,RPT-R25/R40/R41)。
func buildRptProduct(row *ent.RptReport, subj *ent.Subject, bundle *RptSummaryBundle, size int) *data.RptReportProduct {
	p := &data.RptReportProduct{
		Bucket:     rptReportBucket,
		Key:        fmt.Sprintf("%s/%s/v%d.pdf", row.ActivityCode, subj.SubjectNo, row.Version),
		FileName:   fmt.Sprintf("%s_%s_v%d.pdf", subj.SubjectNo, row.ActivityCode, row.Version),
		FileSize:   uint32(size),
		IsAbnormal: bundle.Verdict.IsAbnormal(),
		FinishedAt: time.Now(),
	}
	// 结论快照 JSON(含阈值留痕,RC-5;序列化失败不阻断——结论列缺省可由重新生成补)
	if b, err := json.Marshal(bundle.Verdict); err == nil {
		p.ConclusionJSON = trans.Ptr(string(b))
	}
	return p
}

// finalizeGenerate 成功终态事务(置成功与旅程接力同提交,设计 §3.2 ⑥)。
func (s *RptReportService) finalizeGenerate(ctx context.Context, row *ent.RptReport, subj *ent.Subject, product *data.RptReportProduct) error {
	err := data.WithTx(ctx, s.repo.Client().Client(), func(tx *ent.Tx) error {
		if terr := s.repo.MarkSucceededInTx(ctx, tx, row.ID, product); terr != nil {
			return terr
		}
		// 首次成功推进 REPORTED(重复生成由 max 语义天然幂等)
		_, terr := s.subjectRepo.AdvanceJourneyInTx(ctx, tx, subj.ID, entsubject.JourneyStatusReported)
		return terr
	})
	if err != nil {
		return s.failStep(ctx, row, "报告终态落库失败: "+err.Error())
	}
	s.log.Infof("报告生成成功 subject=%d report=%d version=%d", subj.ID, row.ID, row.Version)
	// 成功终态审计(RPT-R08:自动=system,手动带触发人;计划 565335)
	s.auditWorkerSuccess(ctx, row)
	// v1.2:成功事务提交后旁路触发 SM-09 分流(RPT-R50;失败仅留痕不影响终态)
	s.dispatchPostReport(ctx, subj, row)
	return nil
}

// auditWorkerSuccess 成功终态审计(RPT-R08;自动=system,手动带触发人;计划 565335)。
func (s *RptReportService) auditWorkerSuccess(ctx context.Context, row *ent.RptReport) {
	s.auditReportAction(ctx, &rptAuditEntry{
		Action:   rptWorkerAuditAction(row),
		Username: "system",
		UserID:   row.TriggerUserID,
		Report:   row,
		Status:   string(rptreport.StatusSucceeded),
		Success:  true,
	})
}

// rptDispatchParams 分流执行参数(方法参数 ≤4 约束的参数对象;补偿路径带真实调用人)。
type rptDispatchParams struct {
	Subj     *ent.Subject   // 受试记录(意愿来源)
	Row      *ent.RptReport // 审计锚点报告行
	Username string         // 审计操作人展示名(worker=system,补偿=调用人)
	UserID   *uint32        // 审计操作人 ID
}

// dispatchPostReport 生成成功后旁路触发 SM-09 分流(worker 路径,系统身份;RPT-R50~R53,计划 055937)。
func (s *RptReportService) dispatchPostReport(ctx context.Context, subj *ent.Subject, row *ent.RptReport) {
	s.dispatchWithAudit(ctx, &rptDispatchParams{Subj: subj, Row: row, Username: "system", UserID: row.TriggerUserID})
}

// dispatchWithAudit 执行分流并落"报告分流"审计,返回结果状态串(补偿计数复用)。
// 意愿归一 true/NULL→接受(RD-12);分流失败仅 log.error+审计 FAILED,绝不影响报告已生成终态。
func (s *RptReportService) dispatchWithAudit(ctx context.Context, p *rptDispatchParams) string {
	// 依赖未注入(测试裸构造等异常形态)直接跳过
	if s.folService == nil {
		return ""
	}
	// 意愿归一(RD-12):true/NULL→接受;快照原值随审计留痕(RPT-R53)
	accept := p.Subj.AcceptFollowUp == nil || *p.Subj.AcceptFollowUp
	outcome, err := s.folService.TriggerPostReportDispatch(ctx, p.Subj.ID, accept)
	status, errMsg := string(outcome), ""
	if err != nil {
		// 分流失败不回滚:由后续生成成功重触发/存量补偿幂等兜底(RPT-R50)
		s.log.Errorf("SM-09 分流失败 subject=%d report=%d: %s", p.Subj.ID, p.Row.ID, err.Error())
		status, errMsg = "FAILED", err.Error()
	}
	// "报告分流"审计:意愿快照 + 分流结果(PENDING_FOLLOWUP/ENDED/NOOP/FAILED)
	s.auditReportAction(ctx, &rptAuditEntry{
		Action: rptAuditActionDispatch, Username: p.Username, UserID: p.UserID,
		Report: p.Row, Status: status, ErrMsg: errMsg, Success: err == nil,
		Extra: fmt.Sprintf(`"accept":"%s"`, acceptSnapshotOf(p.Subj.AcceptFollowUp)),
	})
	return status
}

// acceptSnapshotOf 回访意愿快照展示串(true/false/null,RPT-R53 审计留痕)。
func acceptSnapshotOf(accept *bool) string {
	if accept == nil {
		return "null"
	}
	return fmt.Sprintf("%t", *accept)
}

// rptWorkerAuditAction worker 终态审计动作(按触发方式区分自动/手动)。
func rptWorkerAuditAction(row *ent.RptReport) string {
	if row.TriggerType == rptreport.TriggerTypeAuto {
		return rptAuditActionAutoDone
	}
	return rptAuditActionManDone
}

// failStep 失败路径统一处置:计数 +1 交 Asynq 重试,达上限置 FAILED(旅程不动,RPT-R07)。
func (s *RptReportService) failStep(ctx context.Context, row *ent.RptReport, reason string) error {
	s.log.Errorf("报告生成失败 report=%d: %s", row.ID, reason)
	count, err := s.repo.IncRetry(ctx, row.ID, reason)
	if err != nil {
		// 计数失败(基础设施异常):直接交 Asynq 重试
		return fmt.Errorf("%s", reason)
	}
	// 达上限:置 FAILED 终止重试(手动重试兜底,S4)
	if count >= rptAutoRetryLimit {
		_ = s.repo.MarkFailed(ctx, row.ID, reason)
		// 最终失败终态审计(RPT-R08;计划 565335)
		s.auditReportAction(ctx, &rptAuditEntry{
			Action:   rptWorkerAuditAction(row),
			Username: "system",
			UserID:   row.TriggerUserID,
			Report:   row,
			Status:   string(rptreport.StatusFailed),
			ErrMsg:   reason,
			Success:  false,
		})
		return nil
	}
	return fmt.Errorf("%s", reason)
}
