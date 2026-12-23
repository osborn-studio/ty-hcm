package data

import (
	"context"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	entCrud "github.com/tx7do/go-crud/entgo"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	folV1 "go-wind-admin/api/gen/go/fol/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/folsubjectjourney"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	appViewer "go-wind-admin/pkg/entgo/viewer"
)

// FolSubjectJourneyRepo 受试记录旅程状态宿主仓储（FOL 模块，设计 §7.2）。
// 承载 10 态旅程状态机条件更新（WHERE id AND journey_status AND version，BR-06）、核销码回写、
// VER 下游查询（GetByVerifyCode / ListAppointedByActivityStore）。
// 逻辑删除红线：所有业务查询经 aliveQuery 携带 deleted_token=0（同 ACT 范式）。
type FolSubjectJourneyRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper

	mapper     *mapper.CopierMapper[folV1.SubjectJourney, ent.FolSubjectJourney]
	repository *entCrud.Repository[
		ent.FolSubjectJourneyQuery, ent.FolSubjectJourneySelect,
		ent.FolSubjectJourneyCreate, ent.FolSubjectJourneyCreateBulk,
		ent.FolSubjectJourneyUpdate, ent.FolSubjectJourneyUpdateOne,
		ent.FolSubjectJourneyDelete,
		predicate.FolSubjectJourney,
		folV1.SubjectJourney, ent.FolSubjectJourney,
	]

	// 枚举转换器（proto 名与 ent 名一致者，RR-MAP-01 经 enumConverterPairs 注册）
	journeyStatusConverter *mapper.EnumTypeConverter[folV1.SubjectJourney_JourneyStatus, folsubjectjourney.JourneyStatus]
	endReasonConverter     *mapper.EnumTypeConverter[folV1.SubjectJourney_EndReason, folsubjectjourney.EndReason]
	// 注：willing_to_visit/verify_code_status/last_followup_result 因 proto 加前缀而 ent 无前缀，
	// 经 enumConverterPairsRenamed 剥前缀映射（见 registerEnumConverters），不在此存字段。
}

// NewFolSubjectJourneyRepo 构造旅程宿主仓储（注册时间 + 名字一致枚举转换器；前缀枚举见 registerEnumConverters）。
func NewFolSubjectJourneyRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *FolSubjectJourneyRepo {
	// 初始化结构 + 名字一致的 2 枚举转换器（journey_status/end_reason；willing/verifyCode/lastResult 见 registerEnumConverters）
	r := &FolSubjectJourneyRepo{
		entClient: entClient,
		log:       ctx.NewLoggerHelper("repo/fol/journey"),
		mapper:    mapper.NewCopierMapper[folV1.SubjectJourney, ent.FolSubjectJourney](),
		journeyStatusConverter: mapper.NewEnumTypeConverter[folV1.SubjectJourney_JourneyStatus, folsubjectjourney.JourneyStatus](
			folV1.SubjectJourney_JourneyStatus_name, folV1.SubjectJourney_JourneyStatus_value),
		endReasonConverter: mapper.NewEnumTypeConverter[folV1.SubjectJourney_EndReason, folsubjectjourney.EndReason](
			folV1.SubjectJourney_EndReason_name, folV1.SubjectJourney_EndReason_value),
	}
	// 组装 go-crud 泛型 Repository（9 泛型 + DTO/Entity）
	r.repository = entCrud.NewRepository[
		ent.FolSubjectJourneyQuery, ent.FolSubjectJourneySelect,
		ent.FolSubjectJourneyCreate, ent.FolSubjectJourneyCreateBulk,
		ent.FolSubjectJourneyUpdate, ent.FolSubjectJourneyUpdateOne,
		ent.FolSubjectJourneyDelete,
		predicate.FolSubjectJourney,
		folV1.SubjectJourney, ent.FolSubjectJourney,
	](r.mapper)
	// 时间转换器（必须）+ 枚举转换器（RR-MAP-01，免疫 optional 枚举零值化）
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	r.registerEnumConverters()
	return r
}

// registerEnumConverters 注册枚举字段全类型组合（RR-MAP-01）。
// journey_status/end_reason/verify_code_status/last_followup_result：proto 名与 ent NamedValues 一致，直接 enumConverterPairs。
// willing_to_visit：proto 加 _VISIT 后缀（WILLING_VISIT）而 ent 无后缀（WILLING），经 enumConverterPairsRenamed 剥后缀对齐。
// 注：verify_code_status 已提至文件级作用域（避免与 JourneyStatus.VERIFIED 同名冲突），枚举值回归干净
// NONE/ACTIVE/INACTIVE/VERIFIED；last_followup_result 枚举值回归干净 WILLING/UNWILLING/RESCHEDULE，二者均不再需要剥前缀。
func (r *FolSubjectJourneyRepo) registerEnumConverters() {
	// 名字一致：直接全类型组合
	r.mapper.AppendConverters(enumConverterPairs(r.journeyStatusConverter))
	r.mapper.AppendConverters(enumConverterPairs(r.endReasonConverter))
	// 意愿：剥 _VISIT 后缀（WILLING_VISIT→WILLING、UNWILLING_VISIT→UNWILLING）
	r.mapper.AppendConverters(enumConverterPairsRenamed[folV1.SubjectJourney_WillingToVisit, folsubjectjourney.WillingToVisit](
		folV1.SubjectJourney_WillingToVisit_name, folV1.SubjectJourney_WillingToVisit_value,
		func(s string) string { return strings.TrimSuffix(s, "_VISIT") }))
	// 核销码状态：proto 名与 ent 名一致（NONE/ACTIVE/INACTIVE/VERIFIED），直接全类型组合
	r.mapper.AppendConverters(enumConverterPairs(mapper.NewEnumTypeConverter[folV1.VerifyCodeStatus, folsubjectjourney.VerifyCodeStatus](
		folV1.VerifyCodeStatus_name, folV1.VerifyCodeStatus_value)))
	// 最近回访结果：proto 名与 ent 名一致（WILLING/UNWILLING/RESCHEDULE），直接全类型组合
	r.mapper.AppendConverters(enumConverterPairs(mapper.NewEnumTypeConverter[folV1.SubjectJourney_LastFollowupResult, folsubjectjourney.LastFollowupResult](
		folV1.SubjectJourney_LastFollowupResult_name, folV1.SubjectJourney_LastFollowupResult_value)))
}

// Client 暴露 ent client（供 service 跨表事务 data.WithTx 使用）。
func (r *FolSubjectJourneyRepo) Client() *entCrud.EntClient[*ent.Client] {
	return r.entClient
}

// ToDTO 实体 → DTO（供 service 组装详情/列表项）。
func (r *FolSubjectJourneyRepo) ToDTO(e *ent.FolSubjectJourney) *folV1.SubjectJourney {
	if e == nil {
		return nil
	}
	return r.mapper.ToDTO(e)
}

// ToDTOs 实体集 → DTO 集（批量，名单 enrichment 前的旅程侧面）。
func (r *FolSubjectJourneyRepo) ToDTOs(es []*ent.FolSubjectJourney) []*folV1.SubjectJourney {
	// 批量转换，避免逐条 mapper 调用重复开销
	dtos := make([]*folV1.SubjectJourney, 0, len(es))
	for _, e := range es {
		if dto := r.ToDTO(e); dto != nil {
			dtos = append(dtos, dto)
		}
	}
	return dtos
}

// truncateToDate 截断时间到当日 00:00:00（预约精确到日期；时间段由 appointment_slot MORNING/AFTERNOON/EVENING 承载，设计 §2.1）。
// Visit/Reschedule 落库 appointment_time 时调用，剥离前端可能传入的时分秒。
func truncateToDate(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// aliveQuery 存活过滤入口（deleted_token=0）——本仓库所有业务查询的统一入口。
func (r *FolSubjectJourneyRepo) aliveQuery() *ent.FolSubjectJourneyQuery {
	return r.entClient.Client().FolSubjectJourney.Query().Where(folsubjectjourney.DeletedTokenEQ(0))
}

// GetByID 按受试记录 ID 查存活行（FOL-02 详情入口；未命中 ErrorNotFound）。
func (r *FolSubjectJourneyRepo) GetByID(ctx context.Context, id uint32) (*ent.FolSubjectJourney, error) {
	row, err := r.aliveQuery().Where(folsubjectjourney.IDEQ(id)).Only(ctx)
	if err != nil {
		// 未命中归属校验直接 404
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("受试记录不存在")
		}
		r.log.Errorf("查询受试记录失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query journey failed")
	}
	return row, nil
}

// GetBySubjectId 按签到记录 ID 查旅程（1:1；未命中返 nil,nil——EnsureSubjectRecordCreated 幂等判定）。
func (r *FolSubjectJourneyRepo) GetBySubjectId(ctx context.Context, subjectId uint32) (*ent.FolSubjectJourney, error) {
	row, err := r.aliveQuery().Where(folsubjectjourney.SubjectIDEQ(subjectId)).Only(ctx)
	if err != nil {
		// 未命中不是错误（幂等语义：调用方据 nil 判定需新建）
		if ent.IsNotFound(err) {
			return nil, nil
		}
		r.log.Errorf("按签到记录查旅程失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query journey failed")
	}
	return row, nil
}

// ListBySubjectIds 批量按签到记录 ID 查旅程（C 端 mobile 核销码：wechat_user_id→subjects→journeys；一次性 IN）。
func (r *FolSubjectJourneyRepo) ListBySubjectIds(ctx context.Context, subjectIds []uint32) ([]*ent.FolSubjectJourney, error) {
	// 空集短路
	if len(subjectIds) == 0 {
		return nil, nil
	}
	rows, err := r.aliveQuery().Where(folsubjectjourney.SubjectIDIn(subjectIds...)).All(ctx)
	if err != nil {
		r.log.Errorf("批量按签到记录查旅程失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query journeys failed")
	}
	return rows, nil
}

// ListByIDs 批量按受试记录 ID（旅程主键）查存活行（VER 核销记录富化 subject_id：record_id→journey→subject_id；一次性 IN 禁逐条）。
func (r *FolSubjectJourneyRepo) ListByIDs(ctx context.Context, ids []uint32) ([]*ent.FolSubjectJourney, error) {
	// 空集短路
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.aliveQuery().Where(folsubjectjourney.IDIn(ids...)).All(ctx)
	if err != nil {
		r.log.Errorf("批量按受试记录查旅程失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query journeys failed")
	}
	return rows, nil
}

// GetByVerifyCode 按核销码查存活行（VER-02 核销入口；仅 ACTIVE 可核销由 service 判定）。
func (r *FolSubjectJourneyRepo) GetByVerifyCode(ctx context.Context, code string) (*ent.FolSubjectJourney, error) {
	row, err := r.aliveQuery().Where(folsubjectjourney.VerifyCodeEQ(code)).Only(ctx)
	if err != nil {
		// 核销码不存在
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("核销码无效")
		}
		r.log.Errorf("按核销码查记录失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query by verify code failed")
	}
	return row, nil
}

// ExistsByVerifyCode 判断核销码是否已被占用（生成期唯一性探测，P0-5）。
// 以系统视图跨租户全局判重（避免不同租户撞码，对齐"全局唯一"语义）；
// 返回 bool 而非 NotFound 错误，供 GenerateCode 直接判定，与核销入口 GetByVerifyCode 的错误转译解耦。
func (r *FolSubjectJourneyRepo) ExistsByVerifyCode(ctx context.Context, code string) (bool, error) {
	// 系统视图：绕过 TenantPrivacy 租户收窄，做全局唯一性判定
	sysCtx := appViewer.NewSystemViewerContext(ctx)
	exist, err := r.aliveQuery().Where(folsubjectjourney.VerifyCodeEQ(code)).Exist(sysCtx)
	if err != nil {
		r.log.Errorf("核销码唯一性探测失败: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("check verify code exist failed")
	}
	return exist, nil
}

// JourneyListFilter 名单过滤条件（设计 §2.1 索引 idx_sys_fol_journey_activity_*）。
// Keyword（subject_no/手机号）由 service 预解析为 SubjectIds 集合后传入（禁 repo 跨包 JOIN）。
type JourneyListFilter struct {
	ActivityId      uint32                            // 活动场次（必填，名单元数据来源）
	SubjectIds      []uint32                          // 关键字预解析后的签到记录 ID 集合（service 解析 subject_no/phone→subject_id）
	JourneyStatuses []folsubjectjourney.JourneyStatus // 旅程状态多选（FOL-01 默认 PENDING_FOLLOWUP）
	LastResults     []folsubjectjourney.LastFollowupResult
	EnterTimeFrom   *time.Time // 进入待回访时间区间起
	EnterTimeTo     *time.Time // 进入待回访时间区间止
}

// List 分页查询名单（仅存活；service 拿 DTO 后 enrichment subject_no/手机号）。
func (r *FolSubjectJourneyRepo) List(ctx context.Context, req *paginationV1.PagingRequest, filter *JourneyListFilter) ([]*folV1.SubjectJourney, uint64, error) {
	if req == nil {
		return nil, 0, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 组装过滤谓词（活动 + 状态多选 + subject_id IN + 时间区间 + 最近回访结果）
	builder := r.aliveQuery().Where(r.filterPredicates(filter)...)
	// 默认按进入待回访时间升序 NULLS LAST（FIFO 回访：先进入待回访者排前；未进入者 NULL 压底）
	if len(req.GetOrderBy()) == 0 {
		builder = builder.Order(folsubjectjourney.ByEnterPendingFollowupAt(sql.OrderAsc(), sql.OrderNullsLast()))
	}
	ret, err := r.repository.ListWithPaging(ctx, builder, builder.Clone(), req)
	if err != nil {
		r.log.Errorf("查询回访名单失败: %s", err.Error())
		return nil, 0, adminV1.ErrorInternalServerError("query journey list failed")
	}
	if ret == nil {
		return nil, 0, nil
	}
	return ret.Items, ret.Total, nil
}

// filterPredicates 组装名单过滤谓词（批量 IN，禁循环逐条，GLOBAL.md）。
func (r *FolSubjectJourneyRepo) filterPredicates(filter *JourneyListFilter) []predicate.FolSubjectJourney {
	var preds []predicate.FolSubjectJourney
	if filter == nil {
		return preds
	}
	// 活动场次过滤
	if filter.ActivityId > 0 {
		preds = append(preds, folsubjectjourney.ActivityIDEQ(filter.ActivityId))
	}
	// 关键字预解析的 subject_id 集合（一次性 IN）
	if len(filter.SubjectIds) > 0 {
		preds = append(preds, folsubjectjourney.SubjectIDIn(filter.SubjectIds...))
	}
	// 旅程状态多选
	if len(filter.JourneyStatuses) > 0 {
		preds = append(preds, folsubjectjourney.JourneyStatusIn(filter.JourneyStatuses...))
	}
	// 最近回访结果多选
	if len(filter.LastResults) > 0 {
		preds = append(preds, folsubjectjourney.LastFollowupResultIn(filter.LastResults...))
	}
	// 进入待回访时间区间
	if filter.EnterTimeFrom != nil {
		preds = append(preds, folsubjectjourney.EnterPendingFollowupAtGTE(*filter.EnterTimeFrom))
	}
	if filter.EnterTimeTo != nil {
		preds = append(preds, folsubjectjourney.EnterPendingFollowupAtLTE(*filter.EnterTimeTo))
	}
	return preds
}

// CountByAppointedStore 统计门店被回访预约引用数（门店删除引用校验 P1-11；存活行按预约门店计数）。
func (r *FolSubjectJourneyRepo) CountByAppointedStore(ctx context.Context, storeId uint32) (int64, error) {
	cnt, err := r.aliveQuery().Where(folsubjectjourney.AppointedStoreIDEQ(storeId)).Count(ctx)
	if err != nil {
		r.log.Errorf("统计门店预约引用数失败 store=%d: %s", storeId, err.Error())
		return 0, adminV1.ErrorInternalServerError("count journey store refs failed")
	}
	return int64(cnt), nil
}

// ListIDsByAppointedStore 按预约门店查受试记录 ID 集合（CV-R22 绑定驱动可见性；所有存活状态）。
// 供 CV-03 发放记录列表按绑定门店收敛（券所属受试记录的 appointed_store_id = 绑定门店）；storeId=0 返 nil（不收敛/全量）。
func (r *FolSubjectJourneyRepo) ListIDsByAppointedStore(ctx context.Context, storeId uint32) ([]uint32, error) {
	if storeId == 0 {
		return nil, nil // storeId=0 不收敛（全量，主办方视角）
	}
	ids, err := r.aliveQuery().Where(folsubjectjourney.AppointedStoreIDEQ(storeId)).IDs(ctx)
	if err != nil {
		r.log.Errorf("按门店查受试记录ID失败 store=%d: %s", storeId, err.Error())
		return nil, adminV1.ErrorInternalServerError("query journey ids by store failed")
	}
	return ids, nil
}

// ListAppointedByActivityStore 待核销名单（VER-01；按 activity+APPOINTED+ACTIVE 收敛，VER-R11）。
// storeId>0：按预约门店收敛（店员视角）；storeId==0：全量（无绑定/主办方视角，绑定驱动可见性 VER-R12）。
func (r *FolSubjectJourneyRepo) ListAppointedByActivityStore(ctx context.Context, activityId, storeId uint32) ([]*ent.FolSubjectJourney, error) {
	// 基础谓词：APPOINTED 状态 + verify_code_status=ACTIVE（VER-R11：名单展示 journey_status=APPOINTED 且 verify_code_status=ACTIVE）
	preds := []predicate.FolSubjectJourney{
		folsubjectjourney.JourneyStatusEQ(folsubjectjourney.JourneyStatusAppointed),
		folsubjectjourney.VerifyCodeStatusEQ(folsubjectjourney.VerifyCodeStatusActive),
	}
	// activityId>0 追加活动收敛；==0 全量
	if activityId > 0 {
		preds = append(preds, folsubjectjourney.ActivityIDEQ(activityId))
	}
	// storeId>0 追加门店收敛；==0 全量
	if storeId > 0 {
		preds = append(preds, folsubjectjourney.AppointedStoreIDEQ(storeId))
	}
	rows, err := r.aliveQuery().Where(preds...).All(ctx)
	if err != nil {
		r.log.Errorf("查询待核销名单失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query appointed list failed")
	}
	return rows, nil
}

// CreateForCheckIn 签到时创建旅程（1:1，status=REGISTERED，version=1）。
// 唯一冲突（subject_id 已存在）返 raw err 供 service catch ent.IsConstraintError 做幂等。
func (r *FolSubjectJourneyRepo) CreateForCheckIn(ctx context.Context, subjectId, activityId, tenantId, operatorId uint32) (*ent.FolSubjectJourney, error) {
	now := time.Now()
	row, err := r.entClient.Client().FolSubjectJourney.Create().
		SetSubjectID(subjectId).
		SetActivityID(activityId).
		SetJourneyStatus(folsubjectjourney.JourneyStatusRegistered).
		SetVerifyCodeStatus(folsubjectjourney.VerifyCodeStatusNone).
		SetVersion(1).
		SetDeletedToken(0).
		SetTenantID(tenantId).
		SetNillableCreatedBy(trans.Ptr(operatorId)).
		SetNillableUpdatedBy(trans.Ptr(operatorId)).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		Save(ctx)
	if err != nil {
		// 唯一冲突（1:1 已存在，并发幂等）属预期，降级 Warn 避免污染 error 日志；其余 DB 错误仍 Error
		if ent.IsConstraintError(err) {
			r.log.Warnf("签到创建旅程命中唯一约束（并发幂等）subjectId=%d: %s", subjectId, err.Error())
		} else {
			r.log.Errorf("签到创建旅程失败 subjectId=%d: %s", subjectId, err.Error())
		}
		return nil, err
	}
	return row, nil
}

// JourneyStatusTransition 状态机转移参数（from 期望当前态 + to 目标态 + version 乐观锁）。
type JourneyStatusTransition struct {
	From    folsubjectjourney.JourneyStatus // 期望当前状态（状态机守卫）
	To      folsubjectjourney.JourneyStatus // 目标状态
	Version uint32                          // 乐观锁版本号
}

// AdvanceJourney 条件状态推进（上游写入：QUE/DAT/REPORT；WHERE id AND status=from AND version，BR-06）。
// 返回 affected：false 表示状态非法或版本冲突（调用方按语义映射错误）。
func (r *FolSubjectJourneyRepo) AdvanceJourney(ctx context.Context, id uint32, t *JourneyStatusTransition) (bool, error) {
	if t == nil {
		return false, adminV1.ErrorBadRequest("invalid transition")
	}
	// 条件更新：同时校验状态机（from）+ 乐观锁（version），version+1
	affected, err := r.entClient.Client().FolSubjectJourney.Update().
		Where(folsubjectjourney.IDEQ(id), folsubjectjourney.JourneyStatusEQ(t.From), folsubjectjourney.VersionEQ(t.Version)).
		SetJourneyStatus(t.To).
		AddVersion(1).
		Save(ctx)
	if err != nil {
		r.log.Errorf("推进旅程状态失败 id=%d: %s", id, err.Error())
		return false, adminV1.ErrorInternalServerError("advance journey failed")
	}
	return affected > 0, nil
}

// dispatchablePreStates SM-09 分流追赶集合（PENDING_FOLLOWUP 之前全部前置态，RPT PRD RD-14/设计 §3.8.3）。
var dispatchablePreStates = []folsubjectjourney.JourneyStatus{
	folsubjectjourney.JourneyStatusRegistered,
	folsubjectjourney.JourneyStatusQuestionnaireFilled,
	folsubjectjourney.JourneyStatusTesting,
	folsubjectjourney.JourneyStatusTestCompleted,
	folsubjectjourney.JourneyStatusReportGenerated,
}

// DispatchPostReport SM-09 分流条件更新（报告域触发，追赶语义：任意前置态直达分流目标，设计 §3.8.3 ③）。
// accept=true → PENDING_FOLLOWUP + enter_pending_followup_at；accept=false → ENDED + NOT_ACCEPT_FOLLOWUP；均 version+1。
// 返回 affected：false=前置态不符（已分流/并发漂移），由调用方重读归因。
func (r *FolSubjectJourneyRepo) DispatchPostReport(ctx context.Context, id, version uint32, accept bool) (bool, error) {
	now := time.Now()
	// 条件更新基座：状态机（追赶集合）+ 乐观锁（version）双守卫
	builder := r.entClient.Client().FolSubjectJourney.Update().
		Where(folsubjectjourney.IDEQ(id), folsubjectjourney.JourneyStatusIn(dispatchablePreStates...), folsubjectjourney.VersionEQ(version)).
		SetUpdatedAt(now).
		AddVersion(1)
	// 分支写入：接受→待回访（写进入时间供名单排序/过滤）；不接受→已结束+原因
	if accept {
		builder.SetJourneyStatus(folsubjectjourney.JourneyStatusPendingFollowup).SetEnterPendingFollowupAt(now)
	} else {
		builder.SetJourneyStatus(folsubjectjourney.JourneyStatusEnded).SetEndReason(folsubjectjourney.EndReasonNotAcceptFollowup)
	}
	affected, err := builder.Save(ctx)
	if err != nil {
		r.log.Errorf("SM-09 分流条件更新失败 id=%d: %s", id, err.Error())
		return false, adminV1.ErrorInternalServerError("dispatch post report failed")
	}
	return affected > 0, nil
}

// MarkVerifiedInTx VER-02 核销状态推进（事务内条件更新；VER 在其核销事务内调用，共享 *ent.Tx，设计 §4.1 ⑧/Q-VER-03）。
// WHERE id AND journey_status=APPOINTED AND version → journey_status=VERIFIED + verify_code_status=VERIFIED + version+1。
// 返回 affected：true=本次核销成功（写 VERIFICATION）；false=已被他人核销（affected=0，幂等 alreadyVerified=true，不写留痕）。
func (r *FolSubjectJourneyRepo) MarkVerifiedInTx(ctx context.Context, tx *ent.Tx, id, version, operatorId uint32) (bool, error) {
	now := time.Now()
	// 条件更新：同时校验状态机（APPOINTED）+ 乐观锁（version），落 VERIFIED + 核销码终态，version+1
	affected, err := tx.FolSubjectJourney.Update().
		Where(folsubjectjourney.IDEQ(id), folsubjectjourney.JourneyStatusEQ(folsubjectjourney.JourneyStatusAppointed), folsubjectjourney.VersionEQ(version)).
		SetJourneyStatus(folsubjectjourney.JourneyStatusVerified).
		SetVerifyCodeStatus(folsubjectjourney.VerifyCodeStatusVerified).
		SetNillableUpdatedBy(trans.Ptr(operatorId)).
		SetUpdatedAt(now).
		AddVersion(1).
		Save(ctx)
	if err != nil {
		r.log.Errorf("核销状态推进失败 id=%d: %s", id, err.Error())
		return false, adminV1.ErrorInternalServerError("mark verified failed")
	}
	return affected > 0, nil
}

// MarkArrivedInTx 记录到店（事务内条件更新；WHERE id AND journey_status=APPOINTED AND arrived_at IS NULL → arrived_at+arrived_store_id）。
// 幂等：已到店（arrived_at 非 NULL）返回 false 不报错。RecordStoreVisit 调用。
func (r *FolSubjectJourneyRepo) MarkArrivedInTx(ctx context.Context, tx *ent.Tx, id, storeId uint32) (bool, error) {
	now := time.Now()
	affected, err := tx.FolSubjectJourney.Update().
		Where(
			folsubjectjourney.IDEQ(id),
			folsubjectjourney.JourneyStatusEQ(folsubjectjourney.JourneyStatusAppointed),
			folsubjectjourney.ArrivedAtIsNil(),
		).
		SetArrivedAt(now).
		SetArrivedStoreID(storeId).
		SetUpdatedAt(now).
		Save(ctx)
	if err != nil {
		r.log.Errorf("到店记录失败 id=%d: %s", id, err.Error())
		return false, adminV1.ErrorInternalServerError("mark arrived failed")
	}
	return affected > 0, nil
}

// FindFirstBySubjectIdsAndStatus 按签到记录 ID 集合+旅程状态查首条（RecordStoreVisit 找 APPOINTED 旅程写入到店）。
// 返回 nil（非 error）表示无匹配旅程。
func (r *FolSubjectJourneyRepo) FindFirstBySubjectIdsAndStatus(ctx context.Context, subjectIds []uint32, status folsubjectjourney.JourneyStatus) (*ent.FolSubjectJourney, error) {
	if len(subjectIds) == 0 {
		return nil, nil
	}
	row, err := r.aliveQuery().
		Where(
			folsubjectjourney.SubjectIDIn(subjectIds...),
			folsubjectjourney.JourneyStatusEQ(status),
		).
		Order(folsubjectjourney.ByAppointmentTime(sql.OrderDesc())).
		First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil
		}
		r.log.Errorf("按签到记录+状态查旅程失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query journey by status failed")
	}
	return row, nil
}

// FindFirstBySubjectIdsStatusAndStore 按签到记录+旅程状态+预约门店精确匹配（RecordStoreVisit 优先使用，避免多 subject 错乱）。
// 优先匹配 appointed_store_id=storeId 的 APPOINTED 旅程；无匹配时 fallback 到该用户任意 APPOINTED 旅程。
// 返回 nil（非 error）表示无匹配旅程。
func (r *FolSubjectJourneyRepo) FindFirstBySubjectIdsStatusAndStore(ctx context.Context, subjectIds []uint32, status folsubjectjourney.JourneyStatus, storeId uint32) (*ent.FolSubjectJourney, error) {
	if len(subjectIds) == 0 {
		return nil, nil
	}
	// 优先匹配：appointed_store_id = storeId
	row, err := r.aliveQuery().
		Where(
			folsubjectjourney.SubjectIDIn(subjectIds...),
			folsubjectjourney.JourneyStatusEQ(status),
			folsubjectjourney.AppointedStoreIDEQ(storeId),
		).
		Order(folsubjectjourney.ByAppointmentTime(sql.OrderDesc())).
		First(ctx)
	if err == nil {
		return row, nil
	}
	if !ent.IsNotFound(err) {
		r.log.Errorf("按签到记录+状态+门店查旅程失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query journey by status and store failed")
	}
	// Fallback：无门店匹配时取任意 APPOINTED 旅程（兼容无预约到店场景）
	return r.FindFirstBySubjectIdsAndStatus(ctx, subjectIds, status)
}

// UpdateVerifyCode 回写核销码明文 + 状态（核销码生成 service 调用，FOL-R07）。
func (r *FolSubjectJourneyRepo) UpdateVerifyCode(ctx context.Context, id uint32, code string, status folsubjectjourney.VerifyCodeStatus) error {
	_, err := r.entClient.Client().FolSubjectJourney.Update().
		Where(folsubjectjourney.IDEQ(id), folsubjectjourney.DeletedTokenEQ(0)).
		SetVerifyCode(code).
		SetVerifyCodeStatus(status).
		Save(ctx)
	if err != nil {
		r.log.Errorf("回写核销码失败 id=%d: %s", id, err.Error())
		return adminV1.ErrorInternalServerError("update verify code failed")
	}
	return nil
}

// UpdateVerifyQrImageURL 回填核销码二维码成品图 OSS 地址（Asynq 异步生成完成回写，FOL-R06；不递增 version）。
func (r *FolSubjectJourneyRepo) UpdateVerifyQrImageURL(ctx context.Context, id uint32, imageUrl string) error {
	_, err := r.entClient.Client().FolSubjectJourney.Update().
		Where(folsubjectjourney.IDEQ(id), folsubjectjourney.DeletedTokenEQ(0)).
		SetVerifyQrImageURL(imageUrl).
		Save(ctx)
	if err != nil {
		r.log.Errorf("回填核销码二维码图片失败 id=%d: %s", id, err.Error())
		return adminV1.ErrorInternalServerError("update verify qr image failed")
	}
	return nil
}

// VisitAppointTxParams 回访预约事务参数（PENDING_FOLLOWUP→APPOINTED，FOL-05）。
type VisitAppointTxParams struct {
	Id              uint32 // 受试记录 ID
	Version         uint32 // 乐观锁版本号
	OperatorId      uint32 // 操作人（updated_by）
	VerifyCode      string // 核销码明文（service 生成）
	StoreId         uint32 // 预约门店
	AppointmentTime time.Time
	Slot            string // 预约时间段
}

// VisitAppointedInTx 事务内条件更新 PENDING_FOLLOWUP→APPOINTED + 核销码 + 预约字段 + 意愿/最近回访刷新（设计 §4.1 ⑤）。
// 返回 affected：false 表示状态非法或版本冲突（service 映射 FOL-R05）。
func (r *FolSubjectJourneyRepo) VisitAppointedInTx(ctx context.Context, tx *ent.Tx, p *VisitAppointTxParams) (bool, error) {
	if p == nil {
		return false, adminV1.ErrorBadRequest("invalid parameter")
	}
	now := time.Now()
	// 条件更新：WHERE id AND status=PENDING_FOLLOWUP AND version（同时校验状态机+乐观锁）
	affected, err := tx.FolSubjectJourney.Update().
		Where(folsubjectjourney.IDEQ(p.Id), folsubjectjourney.JourneyStatusEQ(folsubjectjourney.JourneyStatusPendingFollowup), folsubjectjourney.VersionEQ(p.Version)).
		SetJourneyStatus(folsubjectjourney.JourneyStatusAppointed).
		SetVerifyCode(p.VerifyCode).
		SetVerifyCodeStatus(folsubjectjourney.VerifyCodeStatusActive).
		SetAppointedStoreID(p.StoreId).
		SetAppointmentTime(truncateToDate(p.AppointmentTime)).
		SetAppointmentSlot(p.Slot).
		SetWillingToVisit(folsubjectjourney.WillingToVisitWilling).
		SetLastFollowupAt(now).
		SetLastFollowupResult(folsubjectjourney.LastFollowupResultWilling).
		SetUpdatedBy(p.OperatorId).
		SetUpdatedAt(now).
		AddVersion(1).
		Save(ctx)
	if err != nil {
		r.log.Errorf("回访预约条件更新失败 id=%d: %s", p.Id, err.Error())
		return false, adminV1.ErrorInternalServerError("visit appoint failed")
	}
	return affected > 0, nil
}

// RejectVisitInTx 事务内条件更新 PENDING_FOLLOWUP→ENDED(REJECT_VISIT) + 意愿=UNWILLING（设计 §4.1 ⑤不愿意分支）。
func (r *FolSubjectJourneyRepo) RejectVisitInTx(ctx context.Context, tx *ent.Tx, id, version, operatorId uint32) (bool, error) {
	now := time.Now()
	// 条件更新：WHERE id AND status=PENDING_FOLLOWUP AND version
	affected, err := tx.FolSubjectJourney.Update().
		Where(folsubjectjourney.IDEQ(id), folsubjectjourney.JourneyStatusEQ(folsubjectjourney.JourneyStatusPendingFollowup), folsubjectjourney.VersionEQ(version)).
		SetJourneyStatus(folsubjectjourney.JourneyStatusEnded).
		SetEndReason(folsubjectjourney.EndReasonRejectVisit).
		SetWillingToVisit(folsubjectjourney.WillingToVisitUnwilling).
		SetLastFollowupAt(now).
		SetLastFollowupResult(folsubjectjourney.LastFollowupResultUnwilling).
		SetUpdatedBy(operatorId).
		SetUpdatedAt(now).
		AddVersion(1).
		Save(ctx)
	if err != nil {
		r.log.Errorf("拒绝到店条件更新失败 id=%d: %s", id, err.Error())
		return false, adminV1.ErrorInternalServerError("reject visit failed")
	}
	return affected > 0, nil
}

// RescheduleTxParams 改期事务参数（APPOINTED→APPOINTED 不改状态，version+1，FOL-R12）。
type RescheduleTxParams struct {
	Id              uint32
	Version         uint32
	OperatorId      uint32
	StoreId         uint32
	AppointmentTime time.Time
	Slot            string
}

// RescheduleInTx 事务内改期：条件更新预约字段（不改状态，核销码不变 FOL-R08）+ 最近回访刷新=RESCHEDULE。
func (r *FolSubjectJourneyRepo) RescheduleInTx(ctx context.Context, tx *ent.Tx, p *RescheduleTxParams) (bool, error) {
	if p == nil {
		return false, adminV1.ErrorBadRequest("invalid parameter")
	}
	now := time.Now()
	// 条件更新：WHERE id AND status=APPOINTED AND version（仅已预约可改期）
	affected, err := tx.FolSubjectJourney.Update().
		Where(folsubjectjourney.IDEQ(p.Id), folsubjectjourney.JourneyStatusEQ(folsubjectjourney.JourneyStatusAppointed), folsubjectjourney.VersionEQ(p.Version)).
		SetAppointedStoreID(p.StoreId).
		SetAppointmentTime(truncateToDate(p.AppointmentTime)).
		SetAppointmentSlot(p.Slot).
		SetLastFollowupAt(now).
		SetLastFollowupResult(folsubjectjourney.LastFollowupResultReschedule).
		SetUpdatedBy(p.OperatorId).
		SetUpdatedAt(now).
		AddVersion(1).
		Save(ctx)
	if err != nil {
		r.log.Errorf("改期条件更新失败 id=%d: %s", p.Id, err.Error())
		return false, adminV1.ErrorInternalServerError("reschedule failed")
	}
	return affected > 0, nil
}

// TerminateInTx 事务内终止：条件更新 APPOINTED→ENDED(TERMINATED) + 核销码失效（FOL-R14）。
func (r *FolSubjectJourneyRepo) TerminateInTx(ctx context.Context, tx *ent.Tx, id, version, operatorId uint32) (bool, error) {
	now := time.Now()
	// 条件更新：WHERE id AND status=APPOINTED AND version（仅已预约可终止）
	affected, err := tx.FolSubjectJourney.Update().
		Where(folsubjectjourney.IDEQ(id), folsubjectjourney.JourneyStatusEQ(folsubjectjourney.JourneyStatusAppointed), folsubjectjourney.VersionEQ(version)).
		SetJourneyStatus(folsubjectjourney.JourneyStatusEnded).
		SetEndReason(folsubjectjourney.EndReasonTerminated).
		SetVerifyCodeStatus(folsubjectjourney.VerifyCodeStatusInactive).
		SetLastFollowupAt(now).
		SetUpdatedBy(operatorId).
		SetUpdatedAt(now).
		AddVersion(1).
		Save(ctx)
	if err != nil {
		r.log.Errorf("终止跟进条件更新失败 id=%d: %s", id, err.Error())
		return false, adminV1.ErrorInternalServerError("terminate failed")
	}
	return affected > 0, nil
}

// ReopenTxParams 重新打开事务参数（ENDED→target，FOL-R15）。
type ReopenTxParams struct {
	Id         uint32
	Version    uint32
	OperatorId uint32
	RestoreTo  folsubjectjourney.JourneyStatus // 目标状态：PENDING_FOLLOWUP（改意愿）/ APPOINTED（恢复预约）
}

// ReopenInTx 事务内重开：条件更新 ENDED(end_reason∈{REJECT_VISIT,TERMINATED})→target + 清 end_reason + 核销码按目标（FOL-R09）。
func (r *FolSubjectJourneyRepo) ReopenInTx(ctx context.Context, tx *ent.Tx, p *ReopenTxParams) (bool, error) {
	if p == nil {
		return false, adminV1.ErrorBadRequest("invalid parameter")
	}
	now := time.Now()
	// 目标状态对应的核销码状态：APPOINTED→ACTIVE（复用原码），PENDING_FOLLOWUP→INACTIVE
	vcs := folsubjectjourney.VerifyCodeStatusInactive
	if p.RestoreTo == folsubjectjourney.JourneyStatusAppointed {
		vcs = folsubjectjourney.VerifyCodeStatusActive
	}
	// 条件更新：WHERE id AND status=ENDED AND end_reason∈{REJECT_VISIT,TERMINATED} AND version（仅 FOL 自产结束可重开）
	affected, err := tx.FolSubjectJourney.Update().
		Where(
			folsubjectjourney.IDEQ(p.Id),
			folsubjectjourney.JourneyStatusEQ(folsubjectjourney.JourneyStatusEnded),
			folsubjectjourney.EndReasonIn(folsubjectjourney.EndReasonRejectVisit, folsubjectjourney.EndReasonTerminated),
			folsubjectjourney.VersionEQ(p.Version),
		).
		SetJourneyStatus(p.RestoreTo).
		ClearEndReason().
		SetVerifyCodeStatus(vcs).
		SetUpdatedBy(p.OperatorId).
		SetUpdatedAt(now).
		AddVersion(1).
		Save(ctx)
	if err != nil {
		r.log.Errorf("重新打开条件更新失败 id=%d: %s", p.Id, err.Error())
		return false, adminV1.ErrorInternalServerError("reopen failed")
	}
	return affected > 0, nil
}

// EndWithReason 条件结束旅程（非事务单次更新；WHERE id AND journey_status=from AND version → ENDED+end_reason，version+1）。
// 供 service.autoEnd（SM-07 滞留清理 / SM-09 不接受回访）复用，封装 ent 写入、避免 service 层直操作 ent client。
func (r *FolSubjectJourneyRepo) EndWithReason(ctx context.Context, id, version uint32, from folsubjectjourney.JourneyStatus, reason folsubjectjourney.EndReason) (bool, error) {
	// 条件更新：同时校验状态机（from）+ 乐观锁（version），落 ENDED + end_reason，version+1
	affected, err := r.entClient.Client().FolSubjectJourney.Update().
		Where(folsubjectjourney.IDEQ(id), folsubjectjourney.JourneyStatusEQ(from), folsubjectjourney.VersionEQ(version)).
		SetJourneyStatus(folsubjectjourney.JourneyStatusEnded).
		SetEndReason(reason).
		AddVersion(1).Save(ctx)
	if err != nil {
		r.log.Errorf("结束旅程失败 id=%d: %s", id, err.Error())
		return false, adminV1.ErrorInternalServerError("end journey failed")
	}
	return affected > 0, nil
}
