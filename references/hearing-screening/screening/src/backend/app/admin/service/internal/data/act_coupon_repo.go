package data

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	entCrud "github.com/tx7do/go-crud/entgo"

	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"

	actV1 "go-wind-admin/api/gen/go/act/service/v1"
	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/actcoupon"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
)

// CouponCreateParams 新建优惠券参数
type CouponCreateParams struct {
	ActivityId uint32
	Data       *actV1.ActivityCoupon
	OperatorId uint32
	TenantId   uint32
}

// CouponUpdateParams 编辑优惠券参数（乐观锁 + mask）
type CouponUpdateParams struct {
	Id         uint32
	ActivityId uint32 // P1-4：券归属活动，写侧 WHERE 绑定防跨活动改券
	Data       *actV1.ActivityCoupon
	MaskPaths  []string
	Version    uint32
	OperatorId uint32
}

// ActCouponRepo 优惠券配置数据仓库（逻辑删除红线：查询经 aliveQuery 携带 deleted_token=0）
type ActCouponRepo struct {
	entClient         *entCrud.EntClient[*ent.Client]
	log               *log.Helper
	mapper            *mapper.CopierMapper[actV1.ActivityCoupon, ent.ActCoupon]
	validityConverter *mapper.EnumTypeConverter[actV1.ActivityCoupon_ValidityType, actcoupon.ValidityType]
	repository        *entCrud.Repository[
		ent.ActCouponQuery, ent.ActCouponSelect,
		ent.ActCouponCreate, ent.ActCouponCreateBulk,
		ent.ActCouponUpdate, ent.ActCouponUpdateOne,
		ent.ActCouponDelete,
		predicate.ActCoupon,
		actV1.ActivityCoupon, ent.ActCoupon,
	]
}

// NewActCouponRepo 创建优惠券数据仓库
func NewActCouponRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *ActCouponRepo {
	r := &ActCouponRepo{
		entClient: entClient,
		log:       ctx.NewLoggerHelper("repo/act-coupon"),
		mapper:    mapper.NewCopierMapper[actV1.ActivityCoupon, ent.ActCoupon](),
		validityConverter: mapper.NewEnumTypeConverter[actV1.ActivityCoupon_ValidityType, actcoupon.ValidityType](
			actV1.ActivityCoupon_ValidityType_name, actV1.ActivityCoupon_ValidityType_value),
	}
	r.repository = entCrud.NewRepository[
		ent.ActCouponQuery, ent.ActCouponSelect,
		ent.ActCouponCreate, ent.ActCouponCreateBulk,
		ent.ActCouponUpdate, ent.ActCouponUpdateOne,
		ent.ActCouponDelete,
		predicate.ActCoupon,
		actV1.ActivityCoupon, ent.ActCoupon,
	](r.mapper)
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	// 🔴 RR-MAP-01：validity_type 枚举走 enumConverterPairs
	r.mapper.AppendConverters(enumConverterPairs(r.validityConverter))
	return r
}

// aliveQuery 存活过滤入口
func (r *ActCouponRepo) aliveQuery() *ent.ActCouponQuery {
	return r.entClient.Client().ActCoupon.Query().Where(actcoupon.DeletedTokenEQ(0))
}

// ListByActivity 按活动查询券列表（仅存活；不分页--单活动券数量少）
func (r *ActCouponRepo) ListByActivity(ctx context.Context, activityId uint32) ([]*actV1.ActivityCoupon, error) {
	rows, err := r.aliveQuery().Where(actcoupon.ActivityIDEQ(activityId)).All(ctx)
	if err != nil {
		r.log.Errorf("查询优惠券列表失败 activity=%d: %s", activityId, err.Error())
		return nil, adminV1.ErrorInternalServerError("query coupons failed")
	}
	items := make([]*actV1.ActivityCoupon, 0, len(rows))
	for _, row := range rows {
		items = append(items, r.mapper.ToDTO(row))
	}
	return items, nil
}

// Get 查询券详情（仅存活）
func (r *ActCouponRepo) Get(ctx context.Context, id uint32) (*actV1.ActivityCoupon, error) {
	row, err := r.aliveQuery().Where(actcoupon.IDEQ(id)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("优惠券不存在")
		}
		r.log.Errorf("查询优惠券失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query coupon failed")
	}
	return r.mapper.ToDTO(row), nil
}

// Create 新建优惠券（券名同活动内唯一由 DB 索引兜底，ACT-R51）
func (r *ActCouponRepo) Create(ctx context.Context, params *CouponCreateParams) (uint32, error) {
	if params == nil || params.Data == nil {
		return 0, adminV1.ErrorBadRequest("invalid parameter")
	}
	now := time.Now()
	builder := r.entClient.Client().ActCoupon.Create().
		SetActivityID(params.ActivityId).
		SetName(params.Data.GetName()).
		SetBenefitDesc(params.Data.GetBenefitDesc()).
		SetValidityType(actcoupon.ValidityType(params.Data.GetValidityType().String())).
		SetIssueLimit(params.Data.GetIssueLimit()).
		SetVersion(1).
		SetDeletedToken(0).
		SetTenantID(params.TenantId).
		SetCreatedBy(params.OperatorId).
		SetUpdatedBy(params.OperatorId).
		SetCreatedAt(now).
		SetUpdatedAt(now)
	// 可选字段
	if v := params.Data.GetValidUntil(); v != nil {
		builder.SetValidUntil(v.AsTime())
	}
	if v := params.Data.GetValidDays(); v != 0 {
		builder.SetValidDays(v)
	}
	row, err := builder.Save(ctx)
	if err != nil {
		if isUniqueViolation(err) {
			return 0, adminV1.ErrorBadRequest("该券名已存在")
		}
		r.log.Errorf("新建优惠券失败: %s", err.Error())
		return 0, adminV1.ErrorInternalServerError("create coupon failed")
	}
	return row.ID, nil
}

// Update 按 mask 部分更新（乐观锁 WHERE id AND version AND 存活）
func (r *ActCouponRepo) Update(ctx context.Context, params *CouponUpdateParams) error {
	if params == nil || params.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().ActCoupon.Update().
		Where(actcoupon.IDEQ(params.Id), actcoupon.ActivityIDEQ(params.ActivityId), actcoupon.VersionEQ(params.Version), actcoupon.DeletedTokenEQ(0))
	r.applyUpdateFields(builder, params.Data, params.MaskPaths)
	builder.AddVersion(1).SetUpdatedBy(params.OperatorId).SetUpdatedAt(time.Now())
	affected, err := builder.Save(ctx)
	if err != nil {
		if isUniqueViolation(err) {
			return adminV1.ErrorBadRequest("该券名已存在")
		}
		r.log.Errorf("更新优惠券失败: %s", err.Error())
		return adminV1.ErrorInternalServerError("update coupon failed")
	}
	if affected == 0 {
		// 区分版本冲突与不存在（含活动归属：券不属于本活动亦按不存在处理，不泄露他活动券的存在）
		exists, eerr := r.aliveQuery().Where(actcoupon.IDEQ(params.Id), actcoupon.ActivityIDEQ(params.ActivityId)).Exist(ctx)
		if eerr != nil {
			return adminV1.ErrorInternalServerError("update coupon failed")
		}
		if exists {
			return adminV1.ErrorBadRequest("数据已被他人修改，请刷新后重试")
		}
		return adminV1.ErrorNotFound("优惠券不存在")
	}
	return nil
}

// applyUpdateFields 按 mask 白名单逐字段应用
func (r *ActCouponRepo) applyUpdateFields(builder *ent.ActCouponUpdate, d *actV1.ActivityCoupon, paths []string) {
	for _, p := range paths {
		switch p {
		case "name":
			builder.SetName(d.GetName())
		case "benefitDesc":
			builder.SetBenefitDesc(d.GetBenefitDesc())
		case "validityType":
			builder.SetValidityType(actcoupon.ValidityType(d.GetValidityType().String()))
		case "validUntil":
			if v := d.GetValidUntil(); v != nil {
				builder.SetValidUntil(v.AsTime())
			}
		case "validDays":
			builder.SetValidDays(d.GetValidDays())
		case "issueLimit":
			builder.SetIssueLimit(d.GetIssueLimit())
		}
	}
}

// Delete 逻辑删除（不回收已发放，ACT-R54；P1-4：WHERE 绑定 activityId 防跨活动删券）
func (r *ActCouponRepo) Delete(ctx context.Context, id, activityId, operatorId uint32) error {
	affected, err := r.entClient.Client().ActCoupon.Update().
		Where(actcoupon.IDEQ(id), actcoupon.ActivityIDEQ(activityId), actcoupon.DeletedTokenEQ(0)).
		SetDeletedAt(time.Now()).
		SetDeletedToken(uint64(id)).
		SetDeletedBy(operatorId).
		Save(ctx)
	if err != nil {
		r.log.Errorf("删除优惠券失败: %s", err.Error())
		return adminV1.ErrorInternalServerError("delete coupon failed")
	}
	if affected == 0 {
		return adminV1.ErrorNotFound("优惠券不存在")
	}
	return nil
}
