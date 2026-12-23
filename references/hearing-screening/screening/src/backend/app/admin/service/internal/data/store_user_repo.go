package data

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	entCrud "github.com/tx7do/go-crud/entgo"

	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	storeV1 "go-wind-admin/api/gen/go/store/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	entstoreuser "go-wind-admin/app/admin/service/internal/data/ent/storeuser"
)

// StoreUserListFilter 绑定列表过滤条件（storeId/userId 精确，status 精确，0/空串不过滤）
type StoreUserListFilter struct {
	StoreId uint32 // 门店ID（0=不过滤）
	UserId  uint32 // 用户ID（0=不过滤）
	Status  string // 绑定状态（ACTIVE/INACTIVE，空串不过滤）
}

// StoreUserBindParams 建立/换绑参数
type StoreUserBindParams struct {
	UserId     uint32 // 绑定用户ID（店员/医生）
	StoreId    uint32 // 绑定门店ID（启用状态）
	OperatorId uint32 // 分配者用户ID（主办方）
	TenantId   uint32 // 租户ID
	Remark     string // 备注
}

// StoreUserRepo 店员-门店绑定数据仓库（1:1 当前有效，绑定驱动可见性 D-01）。
// 无 deleted_token（停用走 status=INACTIVE 保留换店历史）；无 version（换绑靠 status 条件更新串行化）。
type StoreUserRepo struct {
	entClient       *entCrud.EntClient[*ent.Client]
	log             *log.Helper
	mapper          *mapper.CopierMapper[storeV1.StoreUser, ent.StoreUser]
	statusConverter *mapper.EnumTypeConverter[storeV1.StoreUser_Status, entstoreuser.Status]
	repository      *entCrud.Repository[
		ent.StoreUserQuery, ent.StoreUserSelect,
		ent.StoreUserCreate, ent.StoreUserCreateBulk,
		ent.StoreUserUpdate, ent.StoreUserUpdateOne,
		ent.StoreUserDelete,
		predicate.StoreUser,
		storeV1.StoreUser, ent.StoreUser,
	]
}

// NewStoreUserRepo 创建店员-门店绑定数据仓库
func NewStoreUserRepo(
	ctx *bootstrap.Context,
	entClient *entCrud.EntClient[*ent.Client],
) *StoreUserRepo {
	r := &StoreUserRepo{
		entClient: entClient,
		log:       ctx.NewLoggerHelper("repo/store_user"),
		mapper:    mapper.NewCopierMapper[storeV1.StoreUser, ent.StoreUser](),
		// 枚举映射按名（ACTIVE/INACTIVE 双方同名，RR-MAP-01）
		statusConverter: mapper.NewEnumTypeConverter[storeV1.StoreUser_Status, entstoreuser.Status](
			storeV1.StoreUser_Status_name, storeV1.StoreUser_Status_value),
	}
	// 构造 go-crud 泛型仓库
	r.repository = entCrud.NewRepository[
		ent.StoreUserQuery, ent.StoreUserSelect,
		ent.StoreUserCreate, ent.StoreUserCreateBulk,
		ent.StoreUserUpdate, ent.StoreUserUpdateOne,
		ent.StoreUserDelete,
		predicate.StoreUser,
		storeV1.StoreUser, ent.StoreUser,
	](r.mapper)
	// 注册时间与枚举转换器（DTO↔Entity 映射必须）
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	r.mapper.AppendConverters(enumConverterPairs(r.statusConverter))
	return r
}

// List 分页查询绑定列表（默认按创建时间倒序）
func (r *StoreUserRepo) List(ctx context.Context, req *paginationV1.PagingRequest, filter *StoreUserListFilter) (*storeV1.ListStoreUserResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 基础查询 + 业务过滤谓词
	builder := r.entClient.Client().StoreUser.Query().Where(r.filterPredicates(filter)...)
	ret, err := r.repository.ListWithPaging(ctx, builder, builder.Clone(), req)
	if err != nil {
		r.log.Errorf("查询门店用户绑定列表失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query store user list failed")
	}
	if ret == nil {
		return &storeV1.ListStoreUserResponse{Total: 0, Items: nil}, nil
	}
	return &storeV1.ListStoreUserResponse{Total: ret.Total, Items: ret.Items}, nil
}

// filterPredicates 组装列表过滤谓词：storeId/userId/status 精确；未显式指定 status 时默认仅 ACTIVE（不返回已解绑记录）
func (r *StoreUserRepo) filterPredicates(filter *StoreUserListFilter) []predicate.StoreUser {
	var preds []predicate.StoreUser
	if filter == nil {
		// 无过滤条件时默认仅返回 ACTIVE（排除已解绑/换绑停用的历史）
		preds = append(preds, entstoreuser.StatusEQ(entstoreuser.StatusActive))
		return preds
	}
	if filter.StoreId != 0 {
		preds = append(preds, entstoreuser.StoreIDEQ(filter.StoreId))
	}
	if filter.UserId != 0 {
		preds = append(preds, entstoreuser.UserIDEQ(filter.UserId))
	}
	if filter.Status != "" {
		// 显式指定 status 时按指定值过滤（支持查 INACTIVE 历史）
		preds = append(preds, entstoreuser.StatusEQ(entstoreuser.Status(filter.Status)))
	} else {
		// 未指定 status 时默认仅 ACTIVE（不返回已解绑记录）
		preds = append(preds, entstoreuser.StatusEQ(entstoreuser.StatusActive))
	}
	return preds
}

// Bind 建立绑定：事务内校验该用户无现存 ACTIVE 绑定 → 复用历史行或新插 ACTIVE（P1-13）。
// 并发首绑由 (tenant_id,user_id) WHERE status='ACTIVE' 偏唯一索引兜底（撞索引 → mapWriteError 返冲突）。
func (r *StoreUserRepo) Bind(ctx context.Context, params *StoreUserBindParams) error {
	if params == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	return r.withTx(ctx, func(tx *ent.Tx) error {
		// 校验：该用户已有 ACTIVE 绑定则拒绝（须先解绑或走 Rebind）
		_, found, err := r.getUserActiveStoreIdTx(ctx, tx, params.UserId)
		if err != nil {
			return err
		}
		if found {
			return adminV1.ErrorBadRequest("该用户已绑定门店，请先解绑或换绑")
		}
		return r.activateBindingTx(ctx, tx, params)
	})
}

// activateBindingTx 事务内激活绑定（P1-13）：优先复用 (tenant,user,store) 历史行 INACTIVE→ACTIVE，
// 无历史行则新插——避免回绑历史门店时 INSERT 撞 (tenant,user,store) 联合唯一索引。
func (r *StoreUserRepo) activateBindingTx(ctx context.Context, tx *ent.Tx, params *StoreUserBindParams) error {
	now := time.Now()
	// 历史行复活（同一 (tenant,user,store) 至多一条，联合唯一保证）
	affected, err := tx.StoreUser.Update().
		Where(
			entstoreuser.TenantIDEQ(params.TenantId),
			entstoreuser.UserIDEQ(params.UserId),
			entstoreuser.StoreIDEQ(params.StoreId),
		).
		SetStatus(entstoreuser.StatusActive).
		SetStartAt(now).
		ClearEndAt().
		SetNillableRemark(nillableStr(params.Remark)).
		SetAssignedAt(now).
		SetAssignedBy(params.OperatorId).
		SetUpdatedBy(params.OperatorId).
		SetUpdatedAt(now).
		Save(ctx)
	if err != nil {
		return r.mapWriteError(err, "激活门店用户绑定")
	}
	if affected > 0 {
		return nil
	}
	// 无历史行 → 新插 ACTIVE
	if err := tx.StoreUser.Create().
		SetUserID(params.UserId).
		SetStoreID(params.StoreId).
		SetStatus(entstoreuser.StatusActive).
		SetNillableRemark(nillableStr(params.Remark)).
		SetStartAt(now).
		SetAssignedAt(now).
		SetAssignedBy(params.OperatorId).
		SetTenantID(params.TenantId).
		SetCreatedBy(params.OperatorId).
		SetUpdatedAt(now).
		Exec(ctx); err != nil {
		return r.mapWriteError(err, "建立门店用户绑定")
	}
	return nil
}

// getUserActiveStoreIdTx 事务内查用户当前 ACTIVE 绑定门店（Bind/Rebind 复用；确定性 id 倒序）。
func (r *StoreUserRepo) getUserActiveStoreIdTx(ctx context.Context, tx *ent.Tx, userId uint32) (uint32, bool, error) {
	row, err := tx.StoreUser.Query().
		Where(entstoreuser.UserIDEQ(userId), entstoreuser.StatusEQ(entstoreuser.StatusActive)).
		Order(ent.Desc(entstoreuser.FieldID)).
		First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return 0, false, nil
		}
		r.log.Errorf("查询用户当前绑定门店失败: %s", err.Error())
		return 0, false, adminV1.ErrorInternalServerError("query user active store failed")
	}
	return row.StoreID, true, nil
}

// Unbind 解除绑定：软删除该用户当前 ACTIVE 绑定（status→INACTIVE + end_at，保留换店历史，P1-13；此前为硬删除断审计链）。
func (r *StoreUserRepo) Unbind(ctx context.Context, userId uint32, operatorId uint32) error {
	now := time.Now()
	affected, err := r.entClient.Client().StoreUser.Update().
		Where(entstoreuser.UserIDEQ(userId), entstoreuser.StatusEQ(entstoreuser.StatusActive)).
		SetStatus(entstoreuser.StatusInactive).
		SetEndAt(now).
		SetUpdatedBy(operatorId).
		SetUpdatedAt(now).
		Save(ctx)
	if err != nil {
		return r.mapWriteError(err, "解除门店用户绑定")
	}
	if affected == 0 {
		return adminV1.ErrorBadRequest("该用户未绑定门店")
	}
	return nil
}

// Rebind 换绑：事务内停旧 ACTIVE（含清理潜在并发重复）+ 复用历史行/新建 ACTIVE，保留换店历史（P1-13 回绑修复）。
func (r *StoreUserRepo) Rebind(ctx context.Context, params *StoreUserBindParams) error {
	if params == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	err := r.withTx(ctx, func(tx *ent.Tx) error {
		// 停用该用户全部 ACTIVE 绑定（条件更新；并发重复时一并清理）
		now := time.Now()
		if _, err := tx.StoreUser.Update().
			Where(entstoreuser.UserIDEQ(params.UserId), entstoreuser.StatusEQ(entstoreuser.StatusActive)).
			SetStatus(entstoreuser.StatusInactive).
			SetEndAt(now).
			SetUpdatedBy(params.OperatorId).
			SetUpdatedAt(now).
			Save(ctx); err != nil {
			return r.mapWriteError(err, "换绑停用旧绑定")
		}
		// 复用历史行或新建 ACTIVE（回绑历史门店不再撞 (tenant,user,store) 联合唯一索引，P1-13）
		return r.activateBindingTx(ctx, tx, params)
	})
	return err
}

// GetUserActiveStoreId 查用户当前 ACTIVE 绑定门店（VER/DAT/HOM 绑定驱动可见性核心查询）。
// 返回 (storeId, found=true) 有绑定按门店收敛；found=false 无绑定按全量（同主办方）。
func (r *StoreUserRepo) GetUserActiveStoreId(ctx context.Context, userId uint32) (uint32, bool, error) {
	row, err := r.entClient.Client().StoreUser.Query().
		Where(entstoreuser.UserIDEQ(userId), entstoreuser.StatusEQ(entstoreuser.StatusActive)).
		Order(ent.Desc(entstoreuser.FieldID)). // 确定性排序（P1-13：多条 ACTIVE 残留时结果不再随机）
		First(ctx)
	if err != nil {
		// 无 ACTIVE 绑定属正常业务态（found=false），非异常
		if ent.IsNotFound(err) {
			return 0, false, nil
		}
		r.log.Errorf("查询用户当前绑定门店失败: %s", err.Error())
		return 0, false, adminV1.ErrorInternalServerError("query user active store failed")
	}
	return row.StoreID, true, nil
}

// CountActiveByStore 统计门店下 ACTIVE 店员绑定数（门店删除引用校验 P1-11）。
func (r *StoreUserRepo) CountActiveByStore(ctx context.Context, storeId uint32) (int64, error) {
	cnt, err := r.entClient.Client().StoreUser.Query().
		Where(entstoreuser.StoreIDEQ(storeId), entstoreuser.StatusEQ(entstoreuser.StatusActive)).
		Count(ctx)
	if err != nil {
		r.log.Errorf("统计门店店员绑定数失败 store=%d: %s", storeId, err.Error())
		return 0, adminV1.ErrorInternalServerError("count store user refs failed")
	}
	return int64(cnt), nil
}

// ListUserIdsByStore 反查门店下所有 ACTIVE 店员（VER 核销记录店员名展示 / 门店用户管理批量场景）。
func (r *StoreUserRepo) ListUserIdsByStore(ctx context.Context, storeId uint32) ([]uint32, error) {
	rows, err := r.entClient.Client().StoreUser.Query().
		Where(entstoreuser.StoreIDEQ(storeId), entstoreuser.StatusEQ(entstoreuser.StatusActive)).
		All(ctx)
	if err != nil {
		r.log.Errorf("查询门店下店员失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query store users failed")
	}
	ids := make([]uint32, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.UserID)
	}
	return ids, nil
}

// withTx 在事务中执行 fn：业务失败回滚，成功提交（对标 store_repo.withTx）
func (r *StoreUserRepo) withTx(ctx context.Context, fn func(tx *ent.Tx) error) error {
	tx, err := r.entClient.Client().Tx(ctx)
	if err != nil {
		r.log.Errorf("开启事务失败: %s", err.Error())
		return adminV1.ErrorInternalServerError("begin tx failed")
	}
	if err = fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err = tx.Commit(); err != nil {
		r.log.Errorf("提交事务失败: %s", err.Error())
		return adminV1.ErrorInternalServerError("commit tx failed")
	}
	return nil
}

// mapWriteError 写库错误映射：联合唯一冲突→门店重复绑定提示，其余系统异常
func (r *StoreUserRepo) mapWriteError(err error, action string) error {
	if err == nil {
		return nil
	}
	if isUniqueViolation(err) {
		return adminV1.ErrorBadRequest("该用户在此门店已存在绑定记录")
	}
	r.log.Errorf("%s失败: %s", action, err.Error())
	return adminV1.ErrorInternalServerError("%s失败", action)
}

// nillableStr 空串转 nil（便于 SetNillable* 跳过空值）
func nillableStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
