package data

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	entCrud "github.com/tx7do/go-crud/entgo"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/actactivity"
	"go-wind-admin/app/admin/service/internal/data/ent/actactivitystore"
	"go-wind-admin/app/admin/service/internal/data/ent/subject"
	"go-wind-admin/app/admin/service/internal/data/ent/ververification"
)

// HomeRepo 首页数据看板数据仓储（HOM 计划 812433 任务 0003）。
// 只读聚合 5 张源表中的 4 张（sys_dat_subjects 受试/sys_ver_verifications 核销/
// sys_act_activity_stores 协办门店反查；sys_rpt_reports 供 HOM-05 本期不读）。
// 不跨包 import 其他 repo，经共享 ent.Client 直查多表（自包含，DR-02）。
type HomeRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper
}

// NewHomeRepo 构造首页看板数据仓储。
func NewHomeRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *HomeRepo {
	return &HomeRepo{
		entClient: entClient,
		log:       ctx.NewLoggerHelper("home/repo"),
	}
}

// cstZone 北京时间（UTC+8）。看板按自然日/自然月统计，须显式 CST 避免容器时区漂移（RD-07）。
var cstZone = time.FixedZone("CST", 8*3600)

// DashboardResult 看板三时间维度 × 两指标聚合结果（购机本期恒 0，由 service 填充）。
type DashboardResult struct {
	TodaySubjects        int64 // 当日受试者数量
	MonthSubjects        int64 // 当月受试者数量
	TotalSubjects        int64 // 累计受试者数量（不受 D-02 六个月限）
	TodayVerifications   int64 // 当日核验数量
	MonthVerifications   int64 // 当月核验数量
	TotalVerifications   int64 // 累计核验数量
}

// cstDayBounds 取 t 所在 CST 自然日的 [start, end) 区间。
func cstDayBounds(t time.Time) (start, end time.Time) {
	d := t.In(cstZone)
	start = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, cstZone)
	return start, start.AddDate(0, 0, 1)
}

// cstMonthBounds 取 t 所在 CST 自然月的 [start, end) 区间。
func cstMonthBounds(t time.Time) (start, end time.Time) {
	d := t.In(cstZone)
	start = time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, cstZone)
	return start, start.AddDate(0, 1, 0)
}

// GetDashboard 聚合当日/当月/累计的受试者与核验数量（6 次 Count；购机由 service 填 0）。
// activityIDs 约定：nil=主办方全量（不加活动过滤）；非 nil（含空切片）=店员本店范围——
// 空切片表示该门店无协办活动，直接计 0（区别于全量）。
func (r *HomeRepo) GetDashboard(ctx context.Context, tenantID uint32, activityIDs []uint32) (*DashboardResult, error) {
	now := time.Now()
	dayStart, dayEnd := cstDayBounds(now)
	monthStart, monthEnd := cstMonthBounds(now)
	res := &DashboardResult{}
	var err error

	// 受试者数量：当日/当月/累计
	if res.TodaySubjects, err = r.countSubjects(ctx, tenantID, &dayStart, &dayEnd, activityIDs); err != nil {
		r.log.WithContext(ctx).Errorf("统计当日受试者数量失败: %v", err)
		return nil, err
	}
	if res.MonthSubjects, err = r.countSubjects(ctx, tenantID, &monthStart, &monthEnd, activityIDs); err != nil {
		r.log.WithContext(ctx).Errorf("统计当月受试者数量失败: %v", err)
		return nil, err
	}
	if res.TotalSubjects, err = r.countSubjects(ctx, tenantID, nil, nil, activityIDs); err != nil {
		r.log.WithContext(ctx).Errorf("统计累计受试者数量失败: %v", err)
		return nil, err
	}

	// 核验数量：当日/当月/累计
	if res.TodayVerifications, err = r.countVerifications(ctx, tenantID, &dayStart, &dayEnd, activityIDs); err != nil {
		r.log.WithContext(ctx).Errorf("统计当日核验数量失败: %v", err)
		return nil, err
	}
	if res.MonthVerifications, err = r.countVerifications(ctx, tenantID, &monthStart, &monthEnd, activityIDs); err != nil {
		r.log.WithContext(ctx).Errorf("统计当月核验数量失败: %v", err)
		return nil, err
	}
	if res.TotalVerifications, err = r.countVerifications(ctx, tenantID, nil, nil, activityIDs); err != nil {
		r.log.WithContext(ctx).Errorf("统计累计核验数量失败: %v", err)
		return nil, err
	}

	return res, nil
}

// countSubjects 统计受试者数量（sys_dat_subjects）。
// 口径：已登记及之后=全部存活行（journey_status 默认 REGISTERED）；软删用 deleted_at IS NULL；
// 统计时点=登记时间 created_at（RD-01/09）。start/end 为 nil 表示累计（不加时间过滤）。
// activityIDs 非 nil 空切片→本店无协办活动→0（区别于 nil 全量）。
func (r *HomeRepo) countSubjects(ctx context.Context, tenantID uint32, start, end *time.Time, activityIDs []uint32) (int64, error) {
	// 本店范围但无可见活动→直接 0，避免空 IN 退化为全量
	if activityIDs != nil && len(activityIDs) == 0 {
		return 0, nil
	}
	q := r.entClient.Client().Subject.Query().Where(
		subject.TenantIDEQ(tenantID),
		subject.DeletedAtIsNil(),
	)
	if activityIDs != nil {
		q = q.Where(subject.ActivityIDIn(activityIDs...))
	}
	if start != nil {
		q = q.Where(subject.CreatedAtGTE(*start))
	}
	if end != nil {
		q = q.Where(subject.CreatedAtLT(*end))
	}
	n, err := q.Count(ctx)
	if err != nil {
		return 0, err
	}
	return int64(n), nil
}

// countVerifications 统计核验数量（sys_ver_verifications）。
// 口径：每次核销一条（append-only，无须软删过滤）；统计时点=核销时间 operated_at（RD-02）。
func (r *HomeRepo) countVerifications(ctx context.Context, tenantID uint32, start, end *time.Time, activityIDs []uint32) (int64, error) {
	// 本店范围但无可见活动→直接 0
	if activityIDs != nil && len(activityIDs) == 0 {
		return 0, nil
	}
	q := r.entClient.Client().VerVerification.Query().Where(
		ververification.TenantIDEQ(tenantID),
	)
	if activityIDs != nil {
		q = q.Where(ververification.ActivityIDIn(activityIDs...))
	}
	if start != nil {
		q = q.Where(ververification.OperatedAtGTE(*start))
	}
	if end != nil {
		q = q.Where(ververification.OperatedAtLT(*end))
	}
	n, err := q.Count(ctx)
	if err != nil {
		return 0, err
	}
	return int64(n), nil
}

// ListActivityIDsByStore 反查门店→协办活动集合（D-01 活动级可见性收敛）。
// 查 sys_act_activity_stores WHERE store_id=? 取 activity_id 列（本表无 tenant_id，
// 租户隔离由后续 subjects/verifications 的 TenantIDEQ 兜底）。
func (r *HomeRepo) ListActivityIDsByStore(ctx context.Context, storeID uint32) ([]uint32, error) {
	rows, err := r.entClient.Client().ActActivityStore.Query().
		Where(actactivitystore.StoreIDEQ(storeID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]uint32, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ActivityID)
	}
	return ids, nil
}

// LocationPointResult 地点散点聚合结果（HOM-04，service 转 proto 用）。
type LocationPointResult struct {
	PlaceName   string  // 活动地点名
	Longitude   float64 // 经度(gcj02)
	Latitude    float64 // 纬度(gcj02)
	TestedCount int64   // 已检测人次(screened_at IS NOT NULL)
}

// GetLocationDistribution 按活动地点聚合已检测人次（HOM-04）。
// 取可见活动（有经纬度、deleted_token=0）→ 各活动已检测人次（screened_at IS NOT NULL，内存计数避 N+1）。
// activityIDs 约定同 GetDashboard：nil=主办方全量；非 nil 空=本店无协办活动→空切片。
func (r *HomeRepo) GetLocationDistribution(ctx context.Context, tenantID uint32, activityIDs []uint32) ([]LocationPointResult, error) {
	// 店员本店无可见活动 → 空
	if activityIDs != nil && len(activityIDs) == 0 {
		return []LocationPointResult{}, nil
	}

	// ① 查可见活动（有经纬度）
	actQ := r.entClient.Client().ActActivity.Query().Where(
		actactivity.TenantIDEQ(tenantID),
		actactivity.DeletedTokenEQ(0),
		actactivity.LongitudeNotNil(),
		actactivity.LatitudeNotNil(),
	)
	if activityIDs != nil {
		actQ = actQ.Where(actactivity.IDIn(activityIDs...))
	}
	activities, err := actQ.All(ctx)
	if err != nil {
		return nil, err
	}
	if len(activities) == 0 {
		return []LocationPointResult{}, nil
	}

	// ② 聚合已检测人次（按 activity_id 内存计数，避免逐活动 N+1）
	actIDs := make([]uint32, 0, len(activities))
	for _, a := range activities {
		actIDs = append(actIDs, a.ID)
	}
	testedSubs, err := r.entClient.Client().Subject.Query().Where(
		subject.TenantIDEQ(tenantID),
		subject.DeletedAtIsNil(),
		subject.ScreenedAtNotNil(),
		subject.ActivityIDIn(actIDs...),
	).All(ctx)
	if err != nil {
		return nil, err
	}
	countMap := make(map[uint32]int64, len(actIDs))
	for _, s := range testedSubs {
		// activity_id 为 *uint32（Optional+Nillable），nil 跳过
		if s.ActivityID != nil {
			countMap[*s.ActivityID]++
		}
	}

	// ③ 组装散点（每个有经纬度的活动一个点）
	points := make([]LocationPointResult, 0, len(activities))
	for _, a := range activities {
		placeName := ""
		if a.PlaceName != nil {
			placeName = *a.PlaceName
		}
		points = append(points, LocationPointResult{
			PlaceName:   placeName,
			Longitude:   *a.Longitude, // 已过滤 NotNil
			Latitude:    *a.Latitude,  // 已过滤 NotNil
			TestedCount: countMap[a.ID],
		})
	}
	return points, nil
}
