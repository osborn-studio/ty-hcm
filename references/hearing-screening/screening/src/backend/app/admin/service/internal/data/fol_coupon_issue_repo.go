package data

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	"entgo.io/ent/dialect/sql"
	entCrud "github.com/tx7do/go-crud/entgo"

	"google.golang.org/protobuf/types/known/timestamppb"

	appViewer "go-wind-admin/pkg/entgo/viewer"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	folV1 "go-wind-admin/api/gen/go/fol/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/folcouponissue"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
)

// CouponIssueCreateParams 发放记录写入参数（service 计算完有效期+券快照后传入；status 固定 ISSUED）。
type CouponIssueCreateParams struct {
	SubjectRecordId uint32
	ActivityId      uint32
	CouponId        uint32
	CouponName      string
	BenefitDesc     string
	ValidFrom       time.Time
	ValidUntil      time.Time
	VerifyCode      string // 券核销码（CV-R01，事务内生成随 INSERT 落库）
	IssuedBy        uint32
	TenantId        uint32
}

// FolCouponIssueRepo 优惠券发放记录仓储（FOL 模块 M2，设计 §2.3/§4.4）。
// append-only：无 Update/Delete（仅 RegisterUse 条件更新 status+used_at，FOL-R42）；券配置删除不回收已发放（FOL-R43）。
// 发放上限度量走行锁方案①：LockAndCountInTx（FOR UPDATE 锁实际行 + len 计数）与 INSERT 同事务串行，禁两步法（设计 §4.4）。
// 写路径手动 Set 业务字段（不依赖 mapper），读路径经 mapper.ToDTO（status 枚举经 enumConverterPairs 按名映射）。
type FolCouponIssueRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper

	mapper          *mapper.CopierMapper[folV1.CouponIssue, ent.FolCouponIssue]
	statusConverter *mapper.EnumTypeConverter[folV1.CouponIssue_CouponIssueStatus, folcouponissue.Status]
	repository      *entCrud.Repository[
		ent.FolCouponIssueQuery, ent.FolCouponIssueSelect,
		ent.FolCouponIssueCreate, ent.FolCouponIssueCreateBulk,
		ent.FolCouponIssueUpdate, ent.FolCouponIssueUpdateOne,
		ent.FolCouponIssueDelete,
		predicate.FolCouponIssue,
		folV1.CouponIssue, ent.FolCouponIssue,
	]
}

// NewFolCouponIssueRepo 构造发放记录仓储（注册时间 + status 枚举转换器 RR-MAP-01）。
func NewFolCouponIssueRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *FolCouponIssueRepo {
	r := &FolCouponIssueRepo{
		entClient: entClient,
		log:       ctx.NewLoggerHelper("repo/fol/coupon"),
		mapper:    mapper.NewCopierMapper[folV1.CouponIssue, ent.FolCouponIssue](),
		statusConverter: mapper.NewEnumTypeConverter[folV1.CouponIssue_CouponIssueStatus, folcouponissue.Status](
			folV1.CouponIssue_CouponIssueStatus_name, folV1.CouponIssue_CouponIssueStatus_value),
	}
	r.repository = entCrud.NewRepository[
		ent.FolCouponIssueQuery, ent.FolCouponIssueSelect,
		ent.FolCouponIssueCreate, ent.FolCouponIssueCreateBulk,
		ent.FolCouponIssueUpdate, ent.FolCouponIssueUpdateOne,
		ent.FolCouponIssueDelete,
		predicate.FolCouponIssue,
		folV1.CouponIssue, ent.FolCouponIssue,
	](r.mapper)
	// 时间转换器（必须）+ 枚举转换器（RR-MAP-01：proto ISSUED/USED/EXPIRED 与 ent 同名，按名映射）
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	// 补注册「值类型 time.Time ↔ *timestamppb.Timestamp」对：内置 NewTimeTimestamppbConverterPair 仅覆盖
	// 指针对（*time.Time↔*Timestamp，匹配 used_at 等 Optional/Nillable 字段）；而 valid_from/valid_until/issued_at
	// 为 field.Time 值类型（time.Time），无指针对应 → 读路径经 CopierMapper.ToDTO 时被丢弃、退化为零值时间（1970-01-01）。
	r.mapper.AppendConverters(copierutil.NewTypeConverterPair(
		time.Time{}, &timestamppb.Timestamp{},
		func(src any) (any, error) { return timestamppb.New(src.(time.Time)), nil },
		func(src any) (any, error) { return src.(*timestamppb.Timestamp).AsTime(), nil },
	))
	r.mapper.AppendConverters(enumConverterPairs(r.statusConverter))
	return r
}

// Client 暴露 ent client（供 service 跨表事务 data.WithTx 使用）。
func (r *FolCouponIssueRepo) Client() *entCrud.EntClient[*ent.Client] {
	return r.entClient
}

// ToDTO 实体 → DTO（供 service 组装发放结果/已发放列表）。
func (r *FolCouponIssueRepo) ToDTO(e *ent.FolCouponIssue) *folV1.CouponIssue {
	if e == nil {
		return nil
	}
	return r.mapper.ToDTO(e)
}

// ToDTOs 批量实体 → DTO。
func (r *FolCouponIssueRepo) ToDTOs(es []*ent.FolCouponIssue) []*folV1.CouponIssue {
	dtos := make([]*folV1.CouponIssue, 0, len(es))
	for _, e := range es {
		if dto := r.ToDTO(e); dto != nil {
			dtos = append(dtos, dto)
		}
	}
	return dtos
}

// CreateInTx 事务内写入发放记录（service 发放事务复用；status=ISSUED + 有效期固化 + 券快照 + issued_by/at）。
// 返回新建实体供 service 组装发放结果响应。联合唯一 (subject_record_id,coupon_id) 冲突由 service 映射"该受试者已领取此券"。
func (r *FolCouponIssueRepo) CreateInTx(ctx context.Context, tx *ent.Tx, p *CouponIssueCreateParams) (*ent.FolCouponIssue, error) {
	if p == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	now := time.Now()
	row, err := tx.FolCouponIssue.Create().
		SetTenantID(p.TenantId).
		SetSubjectRecordID(p.SubjectRecordId).
		SetActivityID(p.ActivityId).
		SetCouponID(p.CouponId).
		SetCouponName(p.CouponName).
		SetBenefitDesc(p.BenefitDesc).
		SetValidFrom(p.ValidFrom).
		SetValidUntil(p.ValidUntil).
		SetVerifyCode(p.VerifyCode).
		SetStatus(folcouponissue.StatusIssued).
		SetIssuedBy(p.IssuedBy).
		SetIssuedAt(now).
		SetCreatedBy(p.IssuedBy).
		SetUpdatedBy(p.IssuedBy).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		Save(ctx)
	if err != nil {
		r.log.Errorf("事务内新增发放记录失败: %s", err.Error())
		// (subject_record_id,coupon_id) 唯一约束冲突 = 重复发放（FOL-R39）；409 幂等语义
		return nil, toConflictOr500(err, "该受试者已领取此券", "create coupon issue in tx failed")
	}
	return row, nil
}

// ListBySubjectRecordId 按受试记录查已发放券（接口10；按发放时间倒序，最近发放在前）。
func (r *FolCouponIssueRepo) ListBySubjectRecordId(ctx context.Context, subjectRecordId uint32) ([]*folV1.CouponIssue, error) {
	rows, err := r.entClient.Client().FolCouponIssue.Query().
		Where(folcouponissue.SubjectRecordIDEQ(subjectRecordId)).
		Order(folcouponissue.ByIssuedAt(sql.OrderDesc())).
		All(ctx)
	if err != nil {
		r.log.Errorf("查询已发放券失败 record=%d: %s", subjectRecordId, err.Error())
		return nil, adminV1.ErrorInternalServerError("query issued coupons failed")
	}
	return r.ToDTOs(rows), nil
}

// ListBySubjectRecordIds 批量按受试记录 ID 查发放记录（C 端 GetMyCoupons：subjects→record_ids→券；一次性 IN）。
func (r *FolCouponIssueRepo) ListBySubjectRecordIds(ctx context.Context, subjectRecordIds []uint32) ([]*ent.FolCouponIssue, error) {
	if len(subjectRecordIds) == 0 {
		return nil, nil
	}
	rows, err := r.entClient.Client().FolCouponIssue.Query().
		Where(folcouponissue.SubjectRecordIDIn(subjectRecordIds...)).
		All(ctx)
	if err != nil {
		r.log.Errorf("批量查询发放记录失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query issued coupons by records failed")
	}
	return rows, nil
}

// CountByCouponIds 按 (tenant_id,coupon_id) 批量聚合已发放数（CountIssuedByCouponIds / ListIssuable 已发放数，FOL-R40；单次 GroupBy 禁循环查库）。
func (r *FolCouponIssueRepo) CountByCouponIds(ctx context.Context, tenantId uint32, couponIds []uint32) (map[uint32]int, error) {
	result := make(map[uint32]int, len(couponIds))
	if len(couponIds) == 0 {
		return result, nil
	}
	var rows []struct {
		CouponID uint32 `json:"coupon_id"`
		Count    int    `json:"count"`
	}
	err := r.entClient.Client().FolCouponIssue.Query().
		Where(folcouponissue.TenantIDEQ(tenantId), folcouponissue.CouponIDIn(couponIds...)).
		GroupBy(folcouponissue.FieldCouponID).
		Aggregate(ent.Count()).
		Scan(ctx, &rows)
	if err != nil {
		r.log.Errorf("按券聚合已发放数失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("count issued by coupons failed")
	}
	for _, row := range rows {
		result[row.CouponID] = row.Count
	}
	return result, nil
}

// LockAndCountInTx 事务内行锁 + 计数（方案①，设计 §4.4）。
// ⚠️ PostgreSQL 禁止 FOR UPDATE 与聚合(COUNT)同用，故用 ForUpdate().IDs() 锁实际行 + len 计数（锁定语义等价方案①）。
// 锁 coupon_id 下全部已发放行，串行化并发发放的"判定<limit 与 INSERT"；0 行券锁空极端并发可能超发1~2张（R-FOL-M2-01，后台核对兜底）。
func (r *FolCouponIssueRepo) LockAndCountInTx(ctx context.Context, tx *ent.Tx, couponId uint32) (int, error) {
	ids, err := tx.FolCouponIssue.Query().
		Where(folcouponissue.CouponIDEQ(couponId)).
		ForUpdate().
		IDs(ctx)
	if err != nil {
		r.log.Errorf("行锁计数失败 coupon=%d: %s", couponId, err.Error())
		return 0, adminV1.ErrorInternalServerError("lock and count coupon issue failed")
	}
	return len(ids), nil
}

// RegisterUseInTx 条件更新使用登记（WHERE id AND subject_record_id AND status=ISSUED → USED+used_at，FOL-R42）。
// subjectRecordId 参与 WHERE 作归属纵深防御（P1-2：防跨 subject 登记他人券）。
// 返回 affected：>0 表示 ISSUED→USED 成功；=0 表示已非 ISSUED 态（service 查行区分 USED 幂等 / EXPIRED 拒绝）。
func (r *FolCouponIssueRepo) RegisterUseInTx(ctx context.Context, tx *ent.Tx, subjectRecordId, couponIssueId uint32) (int, error) {
	now := time.Now()
	affected, err := tx.FolCouponIssue.Update().
		Where(folcouponissue.IDEQ(couponIssueId), folcouponissue.SubjectRecordIDEQ(subjectRecordId), folcouponissue.StatusEQ(folcouponissue.StatusIssued)).
		SetStatus(folcouponissue.StatusUsed).
		SetNillableUsedAt(&now).
		SetUpdatedAt(now).
		Save(ctx)
	if err != nil {
		r.log.Errorf("使用登记失败 issue=%d: %s", couponIssueId, err.Error())
		return 0, adminV1.ErrorInternalServerError("register coupon use failed")
	}
	return affected, nil
}

// MarkUsedBySubjectRecordInTx 按受试记录批量登记使用（VER-02 核销时调用；ISSUED→USED+used_at）。
// 返回 affected：本次成功更新的行数；0 行表示该受试记录无 ISSUED 态优惠券（正常情况，不报错）。
func (r *FolCouponIssueRepo) MarkUsedBySubjectRecordInTx(ctx context.Context, tx *ent.Tx, subjectRecordId uint32) (int, error) {
	now := time.Now()
	affected, err := tx.FolCouponIssue.Update().
		Where(
			folcouponissue.SubjectRecordIDEQ(subjectRecordId),
			folcouponissue.StatusEQ(folcouponissue.StatusIssued),
		).
		SetStatus(folcouponissue.StatusUsed).
		SetNillableUsedAt(&now).
		SetUpdatedAt(now).
		Save(ctx)
	if err != nil {
		r.log.Errorf("批量登记优惠券使用失败 subjectRecord=%d: %s", subjectRecordId, err.Error())
		return 0, adminV1.ErrorInternalServerError("mark coupons used failed")
	}
	return affected, nil
}

// GetByID 查发放记录（RegisterUse affected=0 时查行 status 区分 USED 幂等 / EXPIRED 拒绝）。
func (r *FolCouponIssueRepo) GetByID(ctx context.Context, id uint32) (*ent.FolCouponIssue, error) {
	row, err := r.entClient.Client().FolCouponIssue.Query().
		Where(folcouponissue.IDEQ(id)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("发放记录不存在")
		}
		r.log.Errorf("查询发放记录失败 id=%d: %s", id, err.Error())
		return nil, adminV1.ErrorInternalServerError("query coupon issue failed")
	}
	return row, nil
}

// ExistsByVerifyCode 券码唯一性探测（CV-R01/R11，券表内唯一；系统视图绕过租户收窄做全局判定）。
// 供 FolCouponService.GenerateCouponCode 生成时冲突重试查重（≤5 次）。
func (r *FolCouponIssueRepo) ExistsByVerifyCode(ctx context.Context, code string) (bool, error) {
	// 系统视图：绕过 TenantPrivacy 租户收窄，做券表内全局唯一性判定
	sysCtx := appViewer.NewSystemViewerContext(ctx)
	exist, err := r.entClient.Client().FolCouponIssue.Query().
		Where(folcouponissue.VerifyCodeEQ(code)).
		Exist(sysCtx)
	if err != nil {
		r.log.Errorf("券码唯一性探测失败: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("check coupon code exist failed")
	}
	return exist, nil
}

// UpdateVerifyQrImageURL 回填券码二维码图片 URL（Asynq 异步生成完成后调用，CV-R12）。
// 券表 append-only 无 deleted_token，仅按主键更新 verify_qr_image_url（不递增 version）。
func (r *FolCouponIssueRepo) UpdateVerifyQrImageURL(ctx context.Context, id uint32, imageUrl string) error {
	_, err := r.entClient.Client().FolCouponIssue.Update().
		Where(folcouponissue.IDEQ(id)).
		SetVerifyQrImageURL(imageUrl).
		Save(ctx)
	if err != nil {
		r.log.Errorf("回填券码二维码图片失败 id=%d: %s", id, err.Error())
		return adminV1.ErrorInternalServerError("update coupon qr image failed")
	}
	return nil
}

// GetByCouponCode 按券码反查券发放记录（CV-R02，券核销反查前置；券码唯一至多命中一条）。
// 用户上下文（遵循租户隔离，券核销在本租户）；未命中返 NotFound，由 service 映射"券码无效"。
func (r *FolCouponIssueRepo) GetByCouponCode(ctx context.Context, code string) (*ent.FolCouponIssue, error) {
	row, err := r.entClient.Client().FolCouponIssue.Query().
		Where(folcouponissue.VerifyCodeEQ(code)).
		Only(ctx)
	if err != nil {
		// 未命中：券码无效（CV-R02），不泄露存在性
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("券码无效")
		}
		r.log.Errorf("券码反查失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query coupon by code failed")
	}
	return row, nil
}
