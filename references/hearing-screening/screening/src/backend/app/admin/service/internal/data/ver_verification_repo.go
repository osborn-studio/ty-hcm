package data

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/timestamppb"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	entCrud "github.com/tx7do/go-crud/entgo"

	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	verV1 "go-wind-admin/api/gen/go/ver/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	entververification "go-wind-admin/app/admin/service/internal/data/ent/ververification"
)

// VerificationListFilter 核销记录列表过滤条件（绑定驱动可见性：ActualVerifyStoreId 由 service 注入店员绑定门店）
type VerificationListFilter struct {
	ActivityId          uint32     // 活动ID（0=不过滤）
	ActualVerifyStoreId uint32     // 实际核销门店（0=不过滤；店员视角=绑定门店，主办方=0 全量）
	OperatedBy          uint32     // 核销店员（0=不过滤）
	TimeFrom            *time.Time // 核销时间区间起
	TimeTo              *time.Time // 核销时间区间止
}

// VerificationInsertParams 核销留痕插入参数（核销事务内写入）
type VerificationInsertParams struct {
	SubjectRecordId     uint32    // 受试记录ID
	ActivityId          uint32    // 活动ID（冗余）
	VerifyCode          string    // 核销码快照
	AppointedStoreId    uint32    // 预约门店（快照）
	ActualVerifyStoreId uint32    // 实际核销门店
	ForceVerify         bool      // 是否强制核销
	OperatedBy          uint32    // 核销操作人
	OperatedAt          time.Time // 核销时间（服务端取北京时间）
	TenantId            uint32    // 租户
	Remark              string    // 备注
}

// VerificationRepo 核销留痕数据仓库（VER 域，append-only，设计 ver-db-and-flow.md §2.1）。
// 无 deleted_token（append-only，核销动作不可撤销 VER-R32）；无逻辑删除/更新接口。
type VerificationRepo struct {
	entClient  *entCrud.EntClient[*ent.Client]
	log        *log.Helper
	mapper     *mapper.CopierMapper[verV1.Verification, ent.VerVerification]
	repository *entCrud.Repository[
		ent.VerVerificationQuery, ent.VerVerificationSelect,
		ent.VerVerificationCreate, ent.VerVerificationCreateBulk,
		ent.VerVerificationUpdate, ent.VerVerificationUpdateOne,
		ent.VerVerificationDelete,
		predicate.VerVerification,
		verV1.Verification, ent.VerVerification,
	]
}

// NewVerificationRepo 创建核销留痕数据仓库
func NewVerificationRepo(
	ctx *bootstrap.Context,
	entClient *entCrud.EntClient[*ent.Client],
) *VerificationRepo {
	r := &VerificationRepo{
		entClient: entClient,
		log:       ctx.NewLoggerHelper("repo/ver/verification"),
		mapper:    mapper.NewCopierMapper[verV1.Verification, ent.VerVerification](),
	}
	// 构造 go-crud 泛型仓库
	r.repository = entCrud.NewRepository[
		ent.VerVerificationQuery, ent.VerVerificationSelect,
		ent.VerVerificationCreate, ent.VerVerificationCreateBulk,
		ent.VerVerificationUpdate, ent.VerVerificationUpdateOne,
		ent.VerVerificationDelete,
		predicate.VerVerification,
		verV1.Verification, ent.VerVerification,
	](r.mapper)
	// 注册时间转换器（DTO↔Entity 映射必须；本表无枚举字段，force_verify 为 bool）
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	// 补注册「值类型 time.Time ↔ *timestamppb.Timestamp」对：内置 NewTimeTimestamppbConverterPair 仅覆盖
	// 指针对（*time.Time↔*Timestamp，匹配 Mixin TimeAt 的 created_at/updated_at）；而 operated_at 为
	// field.Time 值类型（time.Time），无指针对应 → 读路径经 CopierMapper.ToDTO 时被丢弃、退化为零值时间。
	r.mapper.AppendConverters(copierutil.NewTypeConverterPair(
		time.Time{}, &timestamppb.Timestamp{},
		func(src any) (any, error) { return timestamppb.New(src.(time.Time)), nil },
		func(src any) (any, error) { return src.(*timestamppb.Timestamp).AsTime(), nil },
	))
	return r
}

// Client 暴露 ent client（供 service 跨表核销事务 data.WithTx 使用，与核销 INSERT 同事务推进 FOL journey 状态）
func (r *VerificationRepo) Client() *entCrud.EntClient[*ent.Client] {
	return r.entClient
}

// InsertInTx 事务内插入核销留痕（核销原子事务调用，与 FOL MarkVerifiedInTx 共享 *ent.Tx，设计 §4.1 ⑦）。
func (r *VerificationRepo) InsertInTx(ctx context.Context, tx *ent.Tx, p *VerificationInsertParams) error {
	if p == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := tx.VerVerification.Create().
		SetSubjectRecordID(p.SubjectRecordId).
		SetActivityID(p.ActivityId).
		SetVerifyCode(p.VerifyCode).
		SetAppointedStoreID(p.AppointedStoreId).
		SetActualVerifyStoreID(p.ActualVerifyStoreId).
		SetForceVerify(p.ForceVerify).
		SetOperatedBy(p.OperatedBy).
		SetOperatedAt(p.OperatedAt).
		SetTenantID(p.TenantId).
		SetNillableRemark(nillableStr(p.Remark)).
		SetCreatedAt(p.OperatedAt).
		SetUpdatedAt(p.OperatedAt)
	if err := builder.Exec(ctx); err != nil {
		r.log.Errorf("插入核销留痕失败 subjectRecordId=%d: %s", p.SubjectRecordId, err.Error())
		return adminV1.ErrorInternalServerError("insert verification failed")
	}
	return nil
}

// List 分页查询核销记录（绑定驱动可见性：ActualVerifyStoreId 由 service 注入；默认按核销时间倒序）
func (r *VerificationRepo) List(ctx context.Context, req *paginationV1.PagingRequest, filter *VerificationListFilter) (*verV1.ListVerificationResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 基础查询 + 业务过滤谓词
	builder := r.entClient.Client().VerVerification.Query().Where(r.filterPredicates(filter)...)
	// 默认按核销时间倒序（最近核销在前）
	if len(req.GetOrderBy()) == 0 {
		builder = builder.Order(entververification.ByOperatedAt(sql.OrderDesc()))
	}
	ret, err := r.repository.ListWithPaging(ctx, builder, builder.Clone(), req)
	if err != nil {
		r.log.Errorf("查询核销记录列表失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query verification list failed")
	}
	if ret == nil {
		return &verV1.ListVerificationResponse{Total: 0, Items: nil}, nil
	}
	return &verV1.ListVerificationResponse{Total: ret.Total, Items: ret.Items}, nil
}

// filterPredicates 组装核销记录过滤谓词（storeId==0 不过滤，支持主办方全量视角）
func (r *VerificationRepo) filterPredicates(filter *VerificationListFilter) []predicate.VerVerification {
	var preds []predicate.VerVerification
	if filter == nil {
		return preds
	}
	if filter.ActivityId != 0 {
		preds = append(preds, entververification.ActivityIDEQ(filter.ActivityId))
	}
	if filter.ActualVerifyStoreId != 0 {
		preds = append(preds, entververification.ActualVerifyStoreIDEQ(filter.ActualVerifyStoreId))
	}
	if filter.OperatedBy != 0 {
		preds = append(preds, entververification.OperatedByEQ(filter.OperatedBy))
	}
	if filter.TimeFrom != nil {
		preds = append(preds, entververification.OperatedAtGTE(*filter.TimeFrom))
	}
	if filter.TimeTo != nil {
		preds = append(preds, entververification.OperatedAtLTE(*filter.TimeTo))
	}
	return preds
}

// GetBySubjectRecordId 按受试记录查核销历史（append-only，至多一条——状态机保证）
func (r *VerificationRepo) GetBySubjectRecordId(ctx context.Context, subjectRecordId uint32) (*ent.VerVerification, error) {
	row, err := r.entClient.Client().VerVerification.Query().
		Where(entververification.SubjectRecordIDEQ(subjectRecordId)).
		First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil
		}
		r.log.Errorf("按受试记录查核销历史失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query verification history failed")
	}
	return row, nil
}

// CountByTenantActivityStore 按租户/场次/门店统计核销数量（HOM 核验数量漏斗聚合，PRD §7.2；storeId==0 全门店）
func (r *VerificationRepo) CountByTenantActivityStore(ctx context.Context, tenantId, activityId, storeId uint32) (int64, error) {
	builder := r.entClient.Client().VerVerification.Query().
		Where(
			entververification.TenantIDEQ(tenantId),
			entververification.ActivityIDEQ(activityId),
		)
	// storeId>0 追加门店过滤；==0 全门店
	if storeId > 0 {
		builder = builder.Where(entververification.ActualVerifyStoreIDEQ(storeId))
	}
	count, err := builder.Count(ctx)
	if err != nil {
		r.log.Errorf("统计核销数量失败: %s", err.Error())
		return 0, adminV1.ErrorInternalServerError("count verification failed")
	}
	return int64(count), nil
}

// CountByStore 统计门店被核销记录引用数（门店删除引用校验 P1-11；按实际核销门店反查）。
func (r *VerificationRepo) CountByStore(ctx context.Context, storeId uint32) (int64, error) {
	cnt, err := r.entClient.Client().VerVerification.Query().
		Where(entververification.ActualVerifyStoreIDEQ(storeId)).
		Count(ctx)
	if err != nil {
		r.log.Errorf("统计门店核销引用数失败 store=%d: %s", storeId, err.Error())
		return 0, adminV1.ErrorInternalServerError("count verification store refs failed")
	}
	return int64(cnt), nil
}

// ToDTO 实体 → DTO（供 service 组装核销记录响应）
func (r *VerificationRepo) ToDTO(e *ent.VerVerification) *verV1.Verification {
	if e == nil {
		return nil
	}
	return r.mapper.ToDTO(e)
}
