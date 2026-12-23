package data

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	entCrud "github.com/tx7do/go-crud/entgo"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/data/ent/subject"
	"go-wind-admin/app/admin/service/internal/data/ent/testresult"
)

// DoctorRepo 医生端数据仓储（计划 788048 任务 0001）。
// 提供工作台统计查询方法，复用 DAT 现有表结构。
type DoctorRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper
}

// NewDoctorRepo 构造医生端数据仓储。
func NewDoctorRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *DoctorRepo {
	return &DoctorRepo{
		entClient: entClient,
		log:       ctx.NewLoggerHelper("doctor/repo"),
	}
}

// DashboardStatsResult 工作台统计结果。
type DashboardStatsResult struct {
	PendingCount   int64 // 今日待检数
	CompletedCount int64 // 今日已检数
	AbnormalCount  int64 // 异常数
}

// CountDashboardStats 统计工作台数据（今日待检/已检/异常）。
// 待检：journey_status=SURVEYED 且 created_at 是今天
// 已检：journey_status rank>=TESTED 且 screened_at 是今天
// 异常：今日已检且存在听阈>25dB 或 SRS<80%
func (r *DoctorRepo) CountDashboardStats(ctx context.Context, tenantID uint32) (*DashboardStatsResult, error) {
	result := &DashboardStatsResult{}

	// 获取今天的时间范围
	today := time.Now()
	todayStart := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, today.Location())
	todayEnd := todayStart.Add(24 * time.Hour)

	// 统计待检数：journey_status=SURVEYED 且 created_at 是今天
	pendingCount, err := r.countPendingSubjects(ctx, tenantID, todayStart, todayEnd)
	if err != nil {
		r.log.WithContext(ctx).Errorf("统计待检数失败: %v", err)
		return nil, err
	}
	result.PendingCount = pendingCount

	// 统计已检数：旅程已到 TESTED 或后续状态，且 screened_at 是今天
	completedCount, err := r.countCompletedSubjects(ctx, tenantID, todayStart, todayEnd)
	if err != nil {
		r.log.WithContext(ctx).Errorf("统计已检数失败: %v", err)
		return nil, err
	}
	result.CompletedCount = completedCount

	// 统计异常数：已检且存在异常结果
	abnormalCount, err := r.countAbnormalSubjects(ctx, tenantID, todayStart, todayEnd)
	if err != nil {
		r.log.WithContext(ctx).Errorf("统计异常数失败: %v", err)
		return nil, err
	}
	result.AbnormalCount = abnormalCount

	return result, nil
}

// countPendingSubjects 统计今日待检数。
// 条件：journey_status IN (SURVEYED, TESTING) 且 created_at 在今天范围内。
// TESTING 状态表示"检测中但尚未完成"，仍属于待检范畴；只有 TESTED（完成检测）才进入已检。
func (r *DoctorRepo) countPendingSubjects(ctx context.Context, tenantID uint32, todayStart, todayEnd time.Time) (int64, error) {
	// 查询符合条件的受试者数量
	count, err := r.entClient.Client().Subject.Query().
		Where(
			subject.TenantIDEQ(tenantID),
			subject.JourneyStatusIn(subject.JourneyStatusSurveyed, subject.JourneyStatusTesting),
			subject.CreatedAtGTE(todayStart),
			subject.CreatedAtLT(todayEnd),
			subject.DeletedAtIsNil(),
		).
		Count(ctx)
	if err != nil {
		return 0, err
	}
	return int64(count), nil
}

// countCompletedSubjects 统计今日已检数。
// 条件：journey_status rank>=TESTED 且 screened_at 在今天范围内。
func (r *DoctorRepo) countCompletedSubjects(ctx context.Context, tenantID uint32, todayStart, todayEnd time.Time) (int64, error) {
	// 查询符合条件的受试者数量
	count, err := r.entClient.Client().Subject.Query().
		Where(
			subject.TenantIDEQ(tenantID),
			completedJourneyPredicate(),
			subject.ScreenedAtGTE(todayStart),
			subject.ScreenedAtLT(todayEnd),
			subject.DeletedAtIsNil(),
		).
		Count(ctx)
	if err != nil {
		return 0, err
	}
	return int64(count), nil
}

// completedJourneyPredicate 返回 TESTED 及所有后续旅程状态的查询条件。
func completedJourneyPredicate() predicate.Subject {
	return subject.JourneyStatusNotIn(JourneyStatesBelow(subject.JourneyStatusTested)...)
}

// countAbnormalSubjects 统计异常数。
// 条件：journey_status rank>=TESTED 且 screened_at 在今天范围内
// 且存在：听阈>25dB（item_code LIKE 'PTA_%' AND value_num>25）
// 或：SRS<80%（item_code LIKE 'SRS_%' AND value_num<80）
func (r *DoctorRepo) countAbnormalSubjects(ctx context.Context, tenantID uint32, todayStart, todayEnd time.Time) (int64, error) {
	// 第一步：查询今日已检的受试者 ID 列表
	completedSubjects, err := r.entClient.Client().Subject.Query().
		Where(
			subject.TenantIDEQ(tenantID),
			completedJourneyPredicate(),
			subject.ScreenedAtGTE(todayStart),
			subject.ScreenedAtLT(todayEnd),
			subject.DeletedAtIsNil(),
		).
		All(ctx)
	if err != nil {
		return 0, err
	}

	// 无已检受试者则直接返回 0
	if len(completedSubjects) == 0 {
		return 0, nil
	}

	// 收集已检受试者 ID
	subjectIDs := make([]uint32, len(completedSubjects))
	for i, s := range completedSubjects {
		subjectIDs[i] = s.ID
	}

	// 第二步：查询这些受试者中存在异常结果的记录
	abnormalSubjectIDs, err := r.findAbnormalSubjectIDs(ctx, subjectIDs)
	if err != nil {
		return 0, err
	}

	return int64(len(abnormalSubjectIDs)), nil
}

// findAbnormalSubjectIDs 查找存在异常结果的受试者 ID 列表（去重）。
// 异常定义：听阈>25dB 或 SRS<80%
func (r *DoctorRepo) findAbnormalSubjectIDs(ctx context.Context, subjectIDs []uint32) ([]uint32, error) {
	// 构建异常条件：(PTA_* AND value_num > 25) OR (SRS_* AND value_num < 80)
	ptaAbnormal := testresult.And(
		testresult.ItemCodeHasPrefix("PTA_"),
		testresult.ValueNumGT(25),
	)
	srsAbnormal := testresult.And(
		testresult.ItemCodeHasPrefix("SRS_"),
		testresult.ValueNumLT(80),
	)

	// 查询异常结果
	results, err := r.entClient.Client().TestResult.Query().
		Where(
			testresult.SubjectIDIn(subjectIDs...),
			testresult.DeletedAtIsNil(),
			testresult.Or(ptaAbnormal, srsAbnormal),
		).
		All(ctx)
	if err != nil {
		return nil, err
	}

	// 去重收集受试者 ID
	seen := make(map[uint32]bool)
	abnormalIDs := make([]uint32, 0, len(results))
	for _, result := range results {
		if !seen[result.SubjectID] {
			seen[result.SubjectID] = true
			abnormalIDs = append(abnormalIDs, result.SubjectID)
		}
	}

	return abnormalIDs, nil
}
