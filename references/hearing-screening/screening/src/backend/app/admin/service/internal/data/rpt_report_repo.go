package data

import (
	"context"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/timestamppb"

	entCrud "github.com/tx7do/go-crud/entgo"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/rptreport"
	"go-wind-admin/app/admin/service/internal/data/ent/subject"
)

// RptReportRepo 检测报告记录仓储(计划 805779 任务 0004)。
// 承载全部并发临界区(设计 §2.3):建行走 subject 行锁临界区(DR-03),
// 版本唯一索引 DB 兜底;bespoke 查询 + 手工 DTO 映射(枚举列显式转 string,规避 RR-MAP 静默丢字段)。
type RptReportRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper
}

// NewRptReportRepo 构造报告记录仓储。
func NewRptReportRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *RptReportRepo {
	return &RptReportRepo{
		entClient: entClient,
		log:       ctx.NewLoggerHelper("rpt/report/repo"),
	}
}

// Client 暴露 ent client(供 service/worker 跨表事务 data.WithTx 使用)。
func (r *RptReportRepo) Client() *entCrud.EntClient[*ent.Client] {
	return r.entClient
}

// tsOrNil 可空时间转 protobuf Timestamp(nil 安全)。
func tsOrNil(t *time.Time) *timestamppb.Timestamp {
	// 空时间不产出零值 Timestamp
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}

// RptReportToDTO 实体转 DTO(手工映射:枚举列显式转 string,时间列 nil 安全)。
func RptReportToDTO(e *ent.RptReport) *screeningV1.RptReport {
	// nil 实体透传(列表"未生成"行)
	if e == nil {
		return nil
	}
	return &screeningV1.RptReport{
		Id:              trans.Ptr(e.ID),
		SubjectRecordId: trans.Ptr(e.SubjectID),
		ActivityId:      e.ActivityID,
		ActivityCode:    trans.Ptr(e.ActivityCode),
		Version:         trans.Ptr(e.Version),
		Status:          trans.Ptr(string(e.Status)),
		RetryCount:      trans.Ptr(e.RetryCount),
		ErrorMessage:    trans.Ptr(e.ErrorMessage),
		StorageBucket:   trans.Ptr(e.StorageBucket),
		StorageKey:      trans.Ptr(e.StorageKey),
		FileName:        trans.Ptr(e.FileName),
		FileSize:        trans.Ptr(e.FileSize),
		IsAbnormal:      e.IsAbnormal,
		ConclusionJson:  e.ConclusionJSON,
		TriggerType:     trans.Ptr(string(e.TriggerType)),
		TriggerUserId:   e.TriggerUserID,
		FinishedAt:      tsOrNil(e.FinishedAt),
		CreatedAt:       tsOrNil(e.CreatedAt),
		UpdatedAt:       tsOrNil(e.UpdatedAt),
	}
}

// wrapRepoErr 错误归一:业务错误(kratos Error)透传,其余包内部错误。
func (r *RptReportRepo) wrapRepoErr(err error, msg string) error {
	// 业务错误原样透传(404/409 语义不丢)
	if _, ok := err.(*kerrors.Error); ok {
		return err
	}
	r.log.Errorf("%s: %s", msg, err.Error())
	return adminV1.ErrorInternalServerError("%s", msg)
}

// RptGenerateTrigger 生成触发参数(方法参数 ≤4 约束的参数对象)。
type RptGenerateTrigger struct {
	Type   rptreport.TriggerType // 触发方式 AUTO/MANUAL
	UserID *uint32               // 手动触发人(AUTO 为 nil)
}

// CreateForGenerate 建行临界区(设计 §2.3 DR-03):
// 事务内锁 subject 行 → 校验无 GENERATING → version=max+1 → INSERT GENERATING。
// 返回新报告行与受试记录实体(worker 装配复用,免二次查询)。
func (r *RptReportRepo) CreateForGenerate(ctx context.Context, subjectID uint32, trig RptGenerateTrigger) (*ent.RptReport, *ent.Subject, error) {
	var created *ent.RptReport
	var subj *ent.Subject
	err := WithTx(ctx, r.entClient.Client(), func(tx *ent.Tx) error {
		// ① 锁受试记录行(互斥锚点;SQLite 无 FOR UPDATE,单测单连接天然串行)
		s, err := r.lockSubject(ctx, tx, subjectID)
		if err != nil {
			return err
		}
		subj = s
		// ② 互斥:同记录同时最多一个"生成中"(RPT-R04)
		if err = r.ensureNoGenerating(ctx, tx, subjectID); err != nil {
			return err
		}
		// ③④ 版本分配 + 建行
		created, err = r.insertGeneratingRow(ctx, tx, s, trig)
		return err
	})
	if err != nil {
		return nil, nil, r.wrapRepoErr(err, "create report for generate failed")
	}
	return created, subj, nil
}

// lockSubject 事务内锁定受试记录行(非 SQLite 方言加 FOR UPDATE)。
func (r *RptReportRepo) lockSubject(ctx context.Context, tx *ent.Tx, subjectID uint32) (*ent.Subject, error) {
	q := tx.Subject.Query().Where(subject.IDEQ(subjectID))
	// 生产方言(PG/MySQL)加行锁;SQLite 不支持该语法
	if r.entClient.Driver().Dialect() != dialect.SQLite {
		q = q.ForUpdate()
	}
	s, err := q.Only(ctx)
	if err != nil {
		// 未命中→业务 404
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("受试记录不存在")
		}
		return nil, err
	}
	return s, nil
}

// ensureNoGenerating 校验该受试记录无进行中的生成任务(有则业务 409)。
func (r *RptReportRepo) ensureNoGenerating(ctx context.Context, tx *ent.Tx, subjectID uint32) error {
	n, err := tx.RptReport.Query().
		Where(rptreport.SubjectIDEQ(subjectID), rptreport.StatusEQ(rptreport.StatusGenerating)).
		Count(ctx)
	if err != nil {
		return err
	}
	// 进行中→拒绝并提示稍候
	if n > 0 {
		return adminV1.ErrorConflict("报告生成中，请稍候")
	}
	return nil
}

// insertGeneratingRow 分配版本号(max+1)并插入 GENERATING 行(冗余列/租户取自受试记录)。
func (r *RptReportRepo) insertGeneratingRow(ctx context.Context, tx *ent.Tx, s *ent.Subject, trig RptGenerateTrigger) (*ent.RptReport, error) {
	// 版本 = 该记录既有最大版本 + 1(首版=1)
	version := uint32(1)
	last, err := tx.RptReport.Query().
		Where(rptreport.SubjectIDEQ(s.ID)).
		Order(ent.Desc(rptreport.FieldVersion)).
		First(ctx)
	if err == nil {
		version = last.Version + 1
	} else if !ent.IsNotFound(err) {
		return nil, err
	}
	// 建行:tenant_id 显式随受试记录写入(SystemViewer 不自动注入)
	now := time.Now()
	return tx.RptReport.Create().
		SetSubjectID(s.ID).
		SetNillableActivityID(s.ActivityID).
		SetActivityCode(s.ActivityCode).
		SetVersion(version).
		SetStatus(rptreport.StatusGenerating).
		SetTriggerType(trig.Type).
		SetNillableTriggerUserID(trig.UserID).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		SetNillableTenantID(s.TenantID).
		Save(ctx)
}

// ExistsAnyVersion 该受试记录是否已有任意版本(DR-04:自动触发只出首版的判据)。
func (r *RptReportRepo) ExistsAnyVersion(ctx context.Context, subjectID uint32) (bool, error) {
	exist, err := r.entClient.Client().RptReport.Query().
		Where(rptreport.SubjectIDEQ(subjectID)).
		Exist(ctx)
	if err != nil {
		return false, r.wrapRepoErr(err, "check report exist failed")
	}
	return exist, nil
}

// ResolveAutoTarget 自动首版路径的目标行定位临界区(P1-10 修复 DR-04)。
// 在 subject 行锁内原子决策,串行化并发自动重投:
//  ① 存在非 GENERATING 版本(SUCCEEDED/FAILED)→ 已出过首版,幂等短路(返回 nil 行);
//  ② 存在僵尸 GENERATING 行(首建后崩溃/未走终态)→ 复用续跑,避免自动重投恒短路致永久卡死;
//  ③ 无任何版本 → version=max+1 建首版 GENERATING 行。
// 返回 (row, subj, err):row==nil 表示幂等短路无需生成。
func (r *RptReportRepo) ResolveAutoTarget(ctx context.Context, subjectID uint32) (*ent.RptReport, *ent.Subject, error) {
	var target *ent.RptReport
	var subj *ent.Subject
	err := WithTx(ctx, r.entClient.Client(), func(tx *ent.Tx) error {
		// ① 锁受试记录行(与建行同一互斥锚点,SQLite 单连接天然串行)
		s, err := r.lockSubject(ctx, tx, subjectID)
		if err != nil {
			return err
		}
		subj = s
		// ② 存在非 GENERATING 版本 → 已出首版,幂等短路(target 保持 nil)
		nonGen, err := tx.RptReport.Query().
			Where(rptreport.SubjectIDEQ(subjectID), rptreport.StatusNEQ(rptreport.StatusGenerating)).
			Exist(ctx)
		if err != nil {
			return err
		}
		if nonGen {
			return nil
		}
		// ③ 存在僵尸 GENERATING 行 → 复用续跑(取最高版本行)
		zombie, err := tx.RptReport.Query().
			Where(rptreport.SubjectIDEQ(subjectID), rptreport.StatusEQ(rptreport.StatusGenerating)).
			Order(ent.Desc(rptreport.FieldVersion)).
			First(ctx)
		if err == nil {
			target = zombie
			return nil
		}
		if !ent.IsNotFound(err) {
			return err
		}
		// ④ 无任何版本 → 建首版 GENERATING 行
		target, err = r.insertGeneratingRow(ctx, tx, s, RptGenerateTrigger{Type: rptreport.TriggerTypeAuto})
		return err
	})
	if err != nil {
		return nil, nil, r.wrapRepoErr(err, "resolve auto report target failed")
	}
	return target, subj, nil
}

// GetByID 按 ID 取报告行(未命中返回 (nil,nil),由调用方按业务语义处置)。
func (r *RptReportRepo) GetByID(ctx context.Context, reportID uint32) (*ent.RptReport, error) {
	row, err := r.entClient.Client().RptReport.Query().
		Where(rptreport.IDEQ(reportID)).
		Only(ctx)
	if err != nil {
		// 未命中交调用方判定 404
		if ent.IsNotFound(err) {
			return nil, nil
		}
		return nil, r.wrapRepoErr(err, "query report failed")
	}
	return row, nil
}

// ListVersions 某受试记录全部版本(倒序,RPT-R22)。
func (r *RptReportRepo) ListVersions(ctx context.Context, subjectID uint32) ([]*ent.RptReport, error) {
	rows, err := r.entClient.Client().RptReport.Query().
		Where(rptreport.SubjectIDEQ(subjectID)).
		Order(ent.Desc(rptreport.FieldVersion)).
		All(ctx)
	if err != nil {
		return nil, r.wrapRepoErr(err, "list report versions failed")
	}
	return rows, nil
}

// RetryFailed 手动重试(RPT-R05 复用版本号):条件更新 FAILED→GENERATING 并清失败痕迹。
// rows=0 时区分记录不存在(404)与状态不符(409);重试前校验同记录无其他进行中任务。
func (r *RptReportRepo) RetryFailed(ctx context.Context, reportID uint32) (*ent.RptReport, error) {
	// 取行定位受试记录(不存在→404)
	row, err := r.GetByID(ctx, reportID)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, adminV1.ErrorNotFound("报告记录不存在")
	}
	// 互斥预检:同记录其他版本生成中则拒绝(极窄竞态由 service 分派"仅对最新版本操作"收敛)
	if err = r.ensureNoGeneratingClient(ctx, row.SubjectID); err != nil {
		return nil, err
	}
	// 条件更新:仅 FAILED 可回 GENERATING(重试计数/错误信息/完成时间清零)
	rows, err := r.entClient.Client().RptReport.Update().
		Where(rptreport.IDEQ(reportID), rptreport.StatusEQ(rptreport.StatusFailed)).
		SetStatus(rptreport.StatusGenerating).
		SetRetryCount(0).
		SetErrorMessage("").
		ClearFinishedAt().
		SetUpdatedAt(time.Now()).
		Save(ctx)
	if err != nil {
		return nil, r.wrapRepoErr(err, "retry report failed")
	}
	// 命中 0 行=状态不符(已成功/已在生成中)
	if rows == 0 {
		return nil, adminV1.ErrorConflict("仅生成失败的报告可重试")
	}
	return r.GetByID(ctx, reportID)
}

// ensureNoGeneratingClient 非事务互斥预检(RetryFailed 用,复用同一判定语义)。
func (r *RptReportRepo) ensureNoGeneratingClient(ctx context.Context, subjectID uint32) error {
	n, err := r.entClient.Client().RptReport.Query().
		Where(rptreport.SubjectIDEQ(subjectID), rptreport.StatusEQ(rptreport.StatusGenerating)).
		Count(ctx)
	if err != nil {
		return r.wrapRepoErr(err, "check generating failed")
	}
	// 进行中→拒绝
	if n > 0 {
		return adminV1.ErrorConflict("报告生成中，请稍候")
	}
	return nil
}

// RptReportProduct 成功产物参数(方法参数 ≤4 约束的参数对象)。
type RptReportProduct struct {
	Bucket         string    // MinIO 逻辑桶
	Key            string    // 对象键(含版本,确定性)
	FileName       string    // 产物文件名
	FileSize       uint32    // 字节数
	IsAbnormal     *bool     // 总体结论(nil=数据不足未判定)
	ConclusionJSON *string   // 结论快照 JSON(nillableJSON 归一后传入)
	FinishedAt     time.Time // 完成时间
}

// MarkSucceededInTx 事务内置"已生成"(与 AdvanceJourneyInTx 同事务提交,设计 §3.2 ⑥)。
// 条件更新 WHERE status=GENERATING:命中 0 行说明状态已被并发改写,报错回滚。
func (r *RptReportRepo) MarkSucceededInTx(ctx context.Context, tx *ent.Tx, reportID uint32, p *RptReportProduct) error {
	if p == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	rows, err := tx.RptReport.Update().
		Where(rptreport.IDEQ(reportID), rptreport.StatusEQ(rptreport.StatusGenerating)).
		SetStatus(rptreport.StatusSucceeded).
		SetStorageBucket(p.Bucket).
		SetStorageKey(p.Key).
		SetFileName(p.FileName).
		SetFileSize(p.FileSize).
		SetNillableIsAbnormal(p.IsAbnormal).
		SetNillableConclusionJSON(p.ConclusionJSON).
		SetFinishedAt(p.FinishedAt).
		SetUpdatedAt(time.Now()).
		Save(ctx)
	if err != nil {
		return err
	}
	// 状态被并发改写(不应发生):回滚整事务
	if rows == 0 {
		return adminV1.ErrorConflict("报告状态已变更")
	}
	return nil
}

// MarkFailed 置"生成失败"(自动重试耗尽,留可读错误信息;旅程状态不动 RPT-R07)。
func (r *RptReportRepo) MarkFailed(ctx context.Context, reportID uint32, errMsg string) error {
	// 失败原因截断防超列宽
	if len(errMsg) > 1900 {
		errMsg = errMsg[:1900]
	}
	_, err := r.entClient.Client().RptReport.Update().
		Where(rptreport.IDEQ(reportID), rptreport.StatusEQ(rptreport.StatusGenerating)).
		SetStatus(rptreport.StatusFailed).
		SetErrorMessage(errMsg).
		SetFinishedAt(time.Now()).
		SetUpdatedAt(time.Now()).
		Save(ctx)
	if err != nil {
		return r.wrapRepoErr(err, "mark report failed failed")
	}
	return nil
}

// IncRetry 自动重试计数 +1 并记录本次错误(原子自增,worker 判定 ≥3 转 FAILED)。
func (r *RptReportRepo) IncRetry(ctx context.Context, reportID uint32, errMsg string) (uint32, error) {
	// 失败原因截断防超列宽
	if len(errMsg) > 1900 {
		errMsg = errMsg[:1900]
	}
	// 原子自增(避免读改写竞态)
	err := r.entClient.Client().RptReport.Update().
		Where(rptreport.IDEQ(reportID)).
		AddRetryCount(1).
		SetErrorMessage(errMsg).
		SetUpdatedAt(time.Now()).
		Exec(ctx)
	if err != nil {
		return 0, r.wrapRepoErr(err, "inc report retry failed")
	}
	// 回读新计数供阈值判定
	row, err := r.GetByID(ctx, reportID)
	if err != nil || row == nil {
		return 0, adminV1.ErrorInternalServerError("inc report retry failed")
	}
	return row.RetryCount, nil
}

// LatestBySubjectIDs 页内批量取各记录"最新版本"与"最新已生成版本"(一次查询,禁 N+1)。
func (r *RptReportRepo) LatestBySubjectIDs(ctx context.Context, subjectIDs []uint32) (map[uint32]*ent.RptReport, map[uint32]*ent.RptReport, error) {
	latest := make(map[uint32]*ent.RptReport, len(subjectIDs))
	latestOK := make(map[uint32]*ent.RptReport, len(subjectIDs))
	// 空页直接返回
	if len(subjectIDs) == 0 {
		return latest, latestOK, nil
	}
	// 单查询取页内全部版本,按版本升序折叠(后写覆盖=最新)
	rows, err := r.entClient.Client().RptReport.Query().
		Where(rptreport.SubjectIDIn(subjectIDs...)).
		Order(ent.Asc(rptreport.FieldVersion)).
		All(ctx)
	if err != nil {
		return nil, nil, r.wrapRepoErr(err, "batch query latest reports failed")
	}
	for _, row := range rows {
		latest[row.SubjectID] = row
		// 仅成功版本进入下载默认目标映射
		if row.Status == rptreport.StatusSucceeded {
			latestOK[row.SubjectID] = row
		}
	}
	return latest, latestOK, nil
}

// RptReportListFilter 列表检索条件(RPT-R20/R21;service 解析 PagingRequest 后传入)。
type RptReportListFilter struct {
	ActivityCode string     // 场次编码(必填)
	Keyword      string     // 关键字(受试者编号/姓名前缀 OR;空=不过滤)
	ScreenedFrom *time.Time // 完成检测时间窗起(nil=不过滤)
	ScreenedTo   *time.Time // 完成检测时间窗止(nil=不过滤)
	ReportStatus string     // 最新报告状态:""/NONE/GENERATING/SUCCEEDED/FAILED
	Page         int32      // 页码(1 起)
	PageSize     int32      // 页大小(默认 10,上限 500)
}

// normalizePage 页参归一(页码 1 起,页大小默认 10/上限 500)。
func (f *RptReportListFilter) normalizePage() (offset, limit int) {
	page, size := f.Page, f.PageSize
	if page < 1 {
		page = 1
	}
	if size <= 0 {
		size = 10
	}
	if size > 500 {
		size = 500
	}
	return int(page-1) * int(size), int(size)
}

// applyRptKeywordFilter 关键字过滤(编号/姓名前缀 OR,对齐 DAT-01 口径)。
func applyRptKeywordFilter(builder *ent.SubjectQuery, keyword string) {
	kw := strings.TrimSpace(keyword)
	if kw == "" {
		return
	}
	builder.Where(subject.Or(
		subject.SubjectNoHasPrefix(strings.ToUpper(kw)),
		subject.NameHasPrefix(kw),
	))
}

// applyRptStatusFilter 最新报告状态过滤(RC-3 JOIN/EXISTS 语义,先过滤后分页)。
func applyRptStatusFilter(builder *ent.SubjectQuery, status string) {
	if status == "" {
		return
	}
	builder.Where(func(s *sql.Selector) {
		reports := sql.Table(rptreport.Table)
		// 未生成 = 无任何报告行
		if status == "NONE" {
			s.Where(sql.NotExists(
				sql.Select().From(reports).
					Where(sql.ColumnsEQ(reports.C(rptreport.FieldSubjectID), s.C(subject.FieldID))),
			))
			return
		}
		// 最新版本状态匹配:r.version = MAX(同记录 version) AND r.status = ?
		r2 := sql.Table(rptreport.Table).As("r2")
		maxSub := sql.Select(sql.Max(r2.C(rptreport.FieldVersion))).From(r2).
			Where(sql.ColumnsEQ(r2.C(rptreport.FieldSubjectID), s.C(subject.FieldID)))
		s.Where(sql.Exists(
			sql.Select().From(reports).Where(sql.And(
				sql.ColumnsEQ(reports.C(rptreport.FieldSubjectID), s.C(subject.FieldID)),
				sql.EQ(reports.C(rptreport.FieldStatus), status),
				sql.In(reports.C(rptreport.FieldVersion), maxSub),
			)),
		))
	})
}

// buildSubjectsQueryForReports 组装列表主查询(场次+状态≥TESTED+时间窗+关键字+报告状态)。
func (r *RptReportRepo) buildSubjectsQueryForReports(f *RptReportListFilter) *ent.SubjectQuery {
	builder := r.entClient.Client().Subject.Query().
		Where(
			subject.ActivityCodeEQ(f.ActivityCode),
			// journey ≥ TESTED:排除 rank 更低状态(复用状态机集合,禁散落 rank 逻辑)
			subject.JourneyStatusNotIn(JourneyStatesBelow(subject.JourneyStatusTested)...),
		)
	// 完成检测时间窗(BR-07 默认窗由 service 归一后传入)
	if f.ScreenedFrom != nil {
		builder.Where(subject.ScreenedAtGTE(*f.ScreenedFrom))
	}
	if f.ScreenedTo != nil {
		builder.Where(subject.ScreenedAtLTE(*f.ScreenedTo))
	}
	applyRptKeywordFilter(builder, f.Keyword)
	applyRptStatusFilter(builder, f.ReportStatus)
	return builder
}

// ListSubjectsForReports 列表主查询(先过滤后分页;返回页内受试记录与总数)。
func (r *RptReportRepo) ListSubjectsForReports(ctx context.Context, f *RptReportListFilter) ([]*ent.Subject, int, error) {
	// 入参防御:场次必选
	if f == nil || strings.TrimSpace(f.ActivityCode) == "" {
		return nil, 0, adminV1.ErrorBadRequest("场次参数缺失")
	}
	builder := r.buildSubjectsQueryForReports(f)
	// 总数(同条件克隆计数)
	total, err := builder.Clone().Count(ctx)
	if err != nil {
		return nil, 0, r.wrapRepoErr(err, "count report rows failed")
	}
	// 页数据:完成检测时间倒序,ID 倒序稳定排序
	offset, limit := f.normalizePage()
	rows, err := builder.
		Order(ent.Desc(subject.FieldScreenedAt), ent.Desc(subject.FieldID)).
		Offset(offset).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, 0, r.wrapRepoErr(err, "list report rows failed")
	}
	return rows, total, nil
}
