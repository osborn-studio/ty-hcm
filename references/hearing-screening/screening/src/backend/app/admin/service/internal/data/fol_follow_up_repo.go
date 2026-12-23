package data

import (
	"context"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/timestamppb"

	entCrud "github.com/tx7do/go-crud/entgo"

	folV1 "go-wind-admin/api/gen/go/fol/service/v1"
	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/folfollowup"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
)

// FolFollowUpRepo 回访留痕仓储（FOL 模块，设计 §2.2/§7.2）。
// append-only：仅 Create（无 Update/Delete），历史留痕不可改（FOL-R02）。
// 写路径经 mapper.ToEntity 落库（枚举/时间全转换），读路径经 mapper.ToDTO 返回。
type FolFollowUpRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper

	mapper *mapper.CopierMapper[folV1.FollowUp, ent.FolFollowUp]
	repository *entCrud.Repository[
		ent.FolFollowUpQuery, ent.FolFollowUpSelect,
		ent.FolFollowUpCreate, ent.FolFollowUpCreateBulk,
		ent.FolFollowUpUpdate, ent.FolFollowUpUpdateOne,
		ent.FolFollowUpDelete,
		predicate.FolFollowUp,
		folV1.FollowUp, ent.FolFollowUp,
	]

	// 枚举转换器（proto 名与 ent 名一致者，RR-MAP-01 经 enumConverterPairs 注册）
	resultTypeConverter     *mapper.EnumTypeConverter[folV1.FollowUp_ResultType, folfollowup.ResultType]
	terminateReasonConverter *mapper.EnumTypeConverter[folV1.FollowUp_TerminateReason, folfollowup.TerminateReason]
	// 注：willing_to_visit/restore_to 因 proto 加前缀而 ent 无前缀，经 enumConverterPairsRenamed 剥前缀映射（见 registerEnumConverters）。
}

// NewFolFollowUpRepo 构造回访留痕仓储（注册时间 + 4 枚举转换器）。
func NewFolFollowUpRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *FolFollowUpRepo {
	// 初始化结构 + 名字一致的 2 枚举转换器（result_type/terminate_reason；willing_to_visit/restore_to 见 registerEnumConverters）
	r := &FolFollowUpRepo{
		entClient: entClient,
		log:       ctx.NewLoggerHelper("repo/fol/followup"),
		mapper:    mapper.NewCopierMapper[folV1.FollowUp, ent.FolFollowUp](),
		resultTypeConverter: mapper.NewEnumTypeConverter[folV1.FollowUp_ResultType, folfollowup.ResultType](
			folV1.FollowUp_ResultType_name, folV1.FollowUp_ResultType_value),
		terminateReasonConverter: mapper.NewEnumTypeConverter[folV1.FollowUp_TerminateReason, folfollowup.TerminateReason](
			folV1.FollowUp_TerminateReason_name, folV1.FollowUp_TerminateReason_value),
	}
	// 组装 go-crud 泛型 Repository
	r.repository = entCrud.NewRepository[
		ent.FolFollowUpQuery, ent.FolFollowUpSelect,
		ent.FolFollowUpCreate, ent.FolFollowUpCreateBulk,
		ent.FolFollowUpUpdate, ent.FolFollowUpUpdateOne,
		ent.FolFollowUpDelete,
		predicate.FolFollowUp,
		folV1.FollowUp, ent.FolFollowUp,
	](r.mapper)
	// 时间转换器（必须）+ 枚举转换器（RR-MAP-01）
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	r.registerEnumConverters()
	return r
}

// registerEnumConverters 注册枚举字段全类型组合（RR-MAP-01）。
// result_type/terminate_reason：proto 名与 ent 名一致，直接 enumConverterPairs。
// willing_to_visit/restore_to：proto 因同 message enum 值名唯一约束加前缀（_VISIT/RESTORE_），ent 无前缀；
// EnumTypeConverter 按名映射，前缀差异致 ToDTO/ToEntity 失败，故经 enumConverterPairsRenamed 剥前缀对齐。
func (r *FolFollowUpRepo) registerEnumConverters() {
	// 名字一致：直接全类型组合
	r.mapper.AppendConverters(enumConverterPairs(r.resultTypeConverter))
	r.mapper.AppendConverters(enumConverterPairs(r.terminateReasonConverter))
	// 意愿：剥 _VISIT 后缀（WILLING_VISIT→WILLING）
	r.mapper.AppendConverters(enumConverterPairsRenamed[folV1.SubjectJourney_WillingToVisit, folfollowup.WillingToVisit](
		folV1.SubjectJourney_WillingToVisit_name, folV1.SubjectJourney_WillingToVisit_value,
		func(s string) string { return strings.TrimSuffix(s, "_VISIT") }))
	// 重开目标状态：剥 RESTORE_ 前缀（RESTORE_PENDING_FOLLOWUP→PENDING_FOLLOWUP）
	r.mapper.AppendConverters(enumConverterPairsRenamed[folV1.FollowUp_RestoreTo, folfollowup.RestoreTo](
		folV1.FollowUp_RestoreTo_name, folV1.FollowUp_RestoreTo_value,
		func(s string) string { return strings.TrimPrefix(s, "RESTORE_") }))
}

// Client 暴露 ent client（供 service 跨表事务 data.WithTx 使用，与 journey_repo 同 tx）。
func (r *FolFollowUpRepo) Client() *entCrud.EntClient[*ent.Client] {
	return r.entClient
}

// ToDTO 实体 → DTO（供 service 组装详情回访历史）。
func (r *FolFollowUpRepo) ToDTO(e *ent.FolFollowUp) *folV1.FollowUp {
	if e == nil {
		return nil
	}
	dto := r.mapper.ToDTO(e)
	if dto == nil {
		return nil
	}
	// operated_at 显式转换：ent 侧为 time.Time 值型，mapper 时间转换器仅覆盖 *time.Time↔*Timestamp（指针），
	// time.Time→*timestamppb.Timestamp（值→指针）未覆盖（RR-MAP-01 同类）→ 经 mapper 得空 Timestamp（epoch 1970-01-01），故显式 New。
	dto.OperatedAt = timestamppb.New(e.OperatedAt)
	return dto
}

// applyCreateFields 从 DTO 映射实体后填充 create builder（append-only 全字段；时间戳由本方法落）。
func (r *FolFollowUpRepo) applyCreateFields(b *ent.FolFollowUpCreate, dto *folV1.FollowUp, now time.Time) {
	// DTO → 实体（枚举/时间经 mapper 全转换，willing_to_visit/restore_to 前缀差异由编号映射免疫）
	e := r.mapper.ToEntity(dto)
	// operated_at 显式从 DTO 转换：ent 侧 operated_at 为 time.Time 值型，
	// mapper 时间转换器仅覆盖 *Timestamp↔*time.Time（指针），*timestamppb.Timestamp→time.Time（指针→值）未覆盖（RR-MAP-01 同类），
	// 经 mapper 会落零值（0001-01-01），故直接 AsTime（service 已设 timestamppb.Now()，nil 兜底 now）。
	operatedAt := now
	if dto.OperatedAt != nil {
		operatedAt = dto.OperatedAt.AsTime()
	}
	b.
		SetSubjectRecordID(e.SubjectRecordID).
		SetActivityID(e.ActivityID).
		SetResultType(e.ResultType).
		SetNillableWillingToVisit(e.WillingToVisit).
		SetNillableAppointedStoreID(e.AppointedStoreID).
		SetNillableAppointmentTime(e.AppointmentTime).
		SetNillableAppointmentSlot(e.AppointmentSlot).
		SetNillablePreviousStoreID(e.PreviousStoreID).
		SetNillablePreviousAppointmentTime(e.PreviousAppointmentTime).
		SetNillablePreviousSlot(e.PreviousSlot).
		SetNillableTerminateReason(e.TerminateReason).
		SetNillableReopenReason(e.ReopenReason).
		SetNillableRestoreTo(e.RestoreTo).
		SetNillableRemark(e.Remark).
		SetOperatedBy(e.OperatedBy).
		SetOperatedAt(operatedAt).
		SetCreatedAt(now).
		SetUpdatedAt(now)
}

// Create 新增一条回访留痕（append-only，无 Update/Delete；失败映射 409/500）。
func (r *FolFollowUpRepo) Create(ctx context.Context, dto *folV1.FollowUp) error {
	if dto == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	// 落库（append-only，幂等无；唯一约束兜底由 toConflictOr500 映射）
	b := r.entClient.Client().FolFollowUp.Create()
	r.applyCreateFields(b, dto, time.Now())
	if err := b.Exec(ctx); err != nil {
		r.log.Errorf("新增回访留痕失败: %s", err.Error())
		return toConflictOr500(err, "回访留痕写入冲突", "create followup failed")
	}
	return nil
}

// CreateInTx 事务内新增回访留痕（service 回访/改期/终止/重开事务复用，FOL-R37 原子）。
func (r *FolFollowUpRepo) CreateInTx(ctx context.Context, tx *ent.Tx, dto *folV1.FollowUp) error {
	if dto == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	// 事务内落库（与 journey 条件更新同 tx，任一失败整体回滚）
	b := tx.FolFollowUp.Create()
	r.applyCreateFields(b, dto, time.Now())
	if err := b.Exec(ctx); err != nil {
		r.log.Errorf("事务内新增回访留痕失败: %s", err.Error())
		return toConflictOr500(err, "回访留痕写入冲突", "create followup in tx failed")
	}
	return nil
}

// ListBySubjectRecordId 按受试记录查回访历史（FOL-02 详情；按操作时间倒序，最近一次在前）。
func (r *FolFollowUpRepo) ListBySubjectRecordId(ctx context.Context, subjectRecordId uint32) ([]*folV1.FollowUp, error) {
	rows, err := r.entClient.Client().FolFollowUp.Query().
		Where(folfollowup.SubjectRecordIDEQ(subjectRecordId)).
		Order(folfollowup.ByOperatedAt(sql.OrderDesc())).
		All(ctx)
	if err != nil {
		r.log.Errorf("查询回访历史失败 record=%d: %s", subjectRecordId, err.Error())
		return nil, adminV1.ErrorInternalServerError("query followup history failed")
	}
	// 批量转 DTO（已倒序，最近一次在前）
	dtos := make([]*folV1.FollowUp, 0, len(rows))
	for _, row := range rows {
		if dto := r.ToDTO(row); dto != nil {
			dtos = append(dtos, dto)
		}
	}
	return dtos, nil
}
