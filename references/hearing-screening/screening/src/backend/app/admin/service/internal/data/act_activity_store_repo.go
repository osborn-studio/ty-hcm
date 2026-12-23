package data

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	entCrud "github.com/tx7do/go-crud/entgo"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/actactivitystore"
	entstore "go-wind-admin/app/admin/service/internal/data/ent/store"
)

// ActivityStoreRepo 协办门店关联数据仓库（append-only，无逻辑删除）
type ActivityStoreRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper
}

// NewActivityStoreRepo 创建协办门店关联仓库
func NewActivityStoreRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *ActivityStoreRepo {
	return &ActivityStoreRepo{
		entClient: entClient,
		log:       ctx.NewLoggerHelper("repo/activity-store"),
	}
}

// ListByActivity 查询活动协办门店关联（原始行，store 简要由 service 批量 enrich）
func (r *ActivityStoreRepo) ListByActivity(ctx context.Context, activityId uint32) (ent.ActActivityStores, error) {
	rows, err := r.entClient.Client().ActActivityStore.Query().
		Where(actactivitystore.ActivityIDEQ(activityId)).
		All(ctx)
	if err != nil {
		r.log.Errorf("查询协办门店列表失败 activity=%d: %s", activityId, err.Error())
		return nil, adminV1.ErrorInternalServerError("query activity stores failed")
	}
	return rows, nil
}

// CountByActivity 统计活动协办门店数（发布校验⑤：≥1，ACT-R32）
func (r *ActivityStoreRepo) CountByActivity(ctx context.Context, activityId uint32) (int, error) {
	cnt, err := r.entClient.Client().ActActivityStore.Query().
		Where(actactivitystore.ActivityIDEQ(activityId)).
		Count(ctx)
	if err != nil {
		r.log.Errorf("统计协办门店数失败 activity=%d: %s", activityId, err.Error())
		return 0, adminV1.ErrorInternalServerError("count activity stores failed")
	}
	return cnt, nil
}

// CountByStore 统计门店被协办引用数（门店删除引用校验 P1-11；append-only 表直接计数）。
func (r *ActivityStoreRepo) CountByStore(ctx context.Context, storeId uint32) (int64, error) {
	cnt, err := r.entClient.Client().ActActivityStore.Query().
		Where(actactivitystore.StoreIDEQ(storeId)).
		Count(ctx)
	if err != nil {
		r.log.Errorf("统计门店协办引用数失败 store=%d: %s", storeId, err.Error())
		return 0, adminV1.ErrorInternalServerError("count activity store refs failed")
	}
	return int64(cnt), nil
}

// ListStoreIDsByActivity 返回活动的所有协办门店 ID（数据可见范围/FOL-04 候选，批量）
func (r *ActivityStoreRepo) ListStoreIDsByActivity(ctx context.Context, activityId uint32) ([]uint32, error) {
	rows, err := r.entClient.Client().ActActivityStore.Query().
		Where(actactivitystore.ActivityIDEQ(activityId)).
		Select(actactivitystore.FieldStoreID).
		All(ctx)
	if err != nil {
		r.log.Errorf("查询协办门店ID失败 activity=%d: %s", activityId, err.Error())
		return nil, adminV1.ErrorInternalServerError("query activity store ids failed")
	}
	ids := make([]uint32, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.StoreID)
	}
	return ids, nil
}

// BatchAddIfEnabled 原子批量新增协办门店：任一 storeId 非启用或已存在则整批失败（ACT-R28）
// 去重：传入 storeIds 先去重；联合唯一索引兜底并发。
func (r *ActivityStoreRepo) BatchAddIfEnabled(ctx context.Context, activityId uint32, storeIds []uint32, operatorId uint32) error {
	if len(storeIds) == 0 {
		return adminV1.ErrorBadRequest("门店列表为空")
	}
	// 入参去重
	uniqueIds := dedupUint32(storeIds)
	now := time.Now()
	return r.withTx(ctx, func(tx *ent.Tx) error {
		// ① 校验所有门店启用且存活（批量一次 IN，禁逐条）
		enabledCnt, err := tx.Store.Query().
			Where(
				entstore.IDIn(uniqueIds...),
				entstore.DeletedTokenEQ(0),
				entstore.StatusEQ(entstore.StatusEnabled),
			).
			Count(ctx)
		if err != nil {
			r.log.Errorf("校验协办门店启用态失败: %s", err.Error())
			return adminV1.ErrorInternalServerError("check store enabled failed")
		}
		if enabledCnt != len(uniqueIds) {
			return adminV1.ErrorBadRequest("存在未启用或不存在的门店，请刷新候选列表")
		}
		// ② 校验未已关联（排除已存在，避免唯一冲突）
		existCnt, err := tx.ActActivityStore.Query().
			Where(actactivitystore.ActivityIDEQ(activityId), actactivitystore.StoreIDIn(uniqueIds...)).
			Count(ctx)
		if err != nil {
			r.log.Errorf("校验协办门店已关联失败: %s", err.Error())
			return adminV1.ErrorInternalServerError("check store exists failed")
		}
		if existCnt > 0 {
			return adminV1.ErrorBadRequest("部分门店已添加，请勿重复添加")
		}
		// ③ 批量插入（同事务）
		builders := make([]*ent.ActActivityStoreCreate, 0, len(uniqueIds))
		for _, sid := range uniqueIds {
			builders = append(builders, tx.ActActivityStore.Create().
				SetActivityID(activityId).
				SetStoreID(sid).
				SetAddedBy(operatorId).
				SetAddedAt(now))
		}
		if err := tx.ActActivityStore.CreateBulk(builders...).Exec(ctx); err != nil {
			if isUniqueViolation(err) {
				return adminV1.ErrorBadRequest("部分门店已添加，请勿重复添加")
			}
			r.log.Errorf("批量新增协办门店失败: %s", err.Error())
			return adminV1.ErrorInternalServerError("add activity stores failed")
		}
		return nil
	})
}

// Remove 移除协办门店（仅草稿态可移除的校验由 service 保证；repo 仅删行，物理删除——本表无逻辑删除）
func (r *ActivityStoreRepo) Remove(ctx context.Context, activityId, storeId uint32) error {
	affected, err := r.entClient.Client().ActActivityStore.Delete().
		Where(actactivitystore.ActivityIDEQ(activityId), actactivitystore.StoreIDEQ(storeId)).
		Exec(ctx)
	if err != nil {
		r.log.Errorf("移除协办门店失败: %s", err.Error())
		return adminV1.ErrorInternalServerError("remove activity store failed")
	}
	if affected == 0 {
		return adminV1.ErrorNotFound("协办门店记录不存在")
	}
	return nil
}

// withTx 事务封装
func (r *ActivityStoreRepo) withTx(ctx context.Context, fn func(tx *ent.Tx) error) error {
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

// dedupUint32 uint32 切片去重（保序）
func dedupUint32(ids []uint32) []uint32 {
	seen := make(map[uint32]struct{}, len(ids))
	out := make([]uint32, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// StoreBrief 门店简要信息（协办门店列表展示用）
type StoreBrief struct {
	ID      uint32
	Name    string
	Code    string
	Status  string // ENABLED / DISABLED
	Address string // 详细地址（FOL-04 候选门店展示）
	Phone   string // 门店电话（FOL-04 候选门店展示）
}

// GetStoreBriefsByIDs 批量取门店简要（一次 IN，禁逐条；存活记录）
func (r *ActivityStoreRepo) GetStoreBriefsByIDs(ctx context.Context, ids []uint32) (map[uint32]*StoreBrief, error) {
	briefs := make(map[uint32]*StoreBrief, len(ids))
	if len(ids) == 0 {
		return briefs, nil
	}
	rows, err := r.entClient.Client().Store.Query().
		Where(entstore.IDIn(ids...), entstore.DeletedTokenEQ(0)).
		All(ctx)
	if err != nil {
		r.log.Errorf("批量取门店简要失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query store briefs failed")
	}
	for _, s := range rows {
		// store.Status 是 *store.Status（Nillable），安全解引用
		status := ""
		if s.Status != nil {
			status = string(*s.Status)
		}
		briefs[s.ID] = &StoreBrief{
			ID:      s.ID,
			Name:    ptrToStringLocal(s.Name),
			Code:    ptrToStringLocal(s.Code),
			Status:  status,
			Address: ptrToStringLocal(s.Address),
			Phone:   ptrToStringLocal(s.Phone),
		}
	}
	return briefs, nil
}

// ptrToStringLocal *string -> string（nil 安全；本仓库局部用，避免与 service 包同名冲突）
func ptrToStringLocal(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
