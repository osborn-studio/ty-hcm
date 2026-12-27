// 生产清除装配：用途期限、库内载体和逐件回执都由现有受控实现提供，不新增规则。
package data

import (
	"context"
	"log"
	"math"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperarchivemap"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	m "go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/per"
)

// purgeStages 只接受清除链自身使用的固定阶段名，自由文本不能进入事件副本。
var purgeStages = map[string]struct{}{"CLOSED": {}, "MIXED": {}, "SEALED": {}, "DELETING": {}, "PURGED": {}, "REFUSED": {}}

// PurgeGuard 生产清除守卫：在已锁事务内按现有用途、内容归类和载体复核，不接受请求参数。
// 外置对象和受控迁出原件仍归独立删除者，本守卫一律拒绝，交由复核方处理。
func PurgeGuard(ctx context.Context, tx *ent.Tx, k per.PurgeKey) (per.PurgeScope, error) {
	if tx == nil || k.Tenant <= 0 || k.ID <= 0 || k.UID == "" || k.Item == "" || k.Epoch < 0 {
		return per.PurgeScope{}, errSecret
	}
	scope, err := purgeReadScope(ctx, tx, k)
	if err != nil || purgeCarrierGuard(ctx, tx, k) != nil {
		return per.PurgeScope{}, errSecret
	}
	// 库内密文没有外置去向，本库全部定位可一次核对。
	scope.Locations = per.AllPurgeLocations
	scope.Verified = true
	scope.Size = 0
	return scope, nil
}

// purgeReadScope 只按不可变资料身份读取当前用途和内容归类。
func purgeReadScope(ctx context.Context, tx *ent.Tx, k per.PurgeKey) (per.PurgeScope, error) {
	link := SecretLink{Tenant: k.Tenant, ID: k.ID, UID: k.UID, Item: k.Item}
	scopes, err := readScopes(ctx, tx, []SecretLink{link}, []int64{k.ID})
	if err != nil {
		return per.PurgeScope{}, errSecret
	}
	scope, ok := scopes[link]
	if !ok || !scope.Covers(k.Item) {
		return per.PurgeScope{}, errSecret
	}
	return scope, nil
}

// purgeCarrierGuard 排除外置对象和受控迁出件，避免绕过各自删除证明。
func purgeCarrierGuard(ctx context.Context, tx *ent.Tx, k per.PurgeKey) error {
	row, err := tx.HcmPerSecret.Query().Where(s.TenantID(k.Tenant), s.ID(k.ID), s.UID(k.UID), s.Item(k.Item), s.EraseEpoch(k.Epoch)).
		Select(s.FieldObjectKey, s.FieldEraseState).Only(ctx)
	if err != nil || row.ObjectKey != nil {
		return errSecret
	}
	archived, err := tx.HcmPerArchiveMap.Query().Where(a.TenantID(k.Tenant), a.SecretID(k.ID)).Exist(ctx)
	if err != nil || archived {
		return errSecret
	}
	return nil
}

// PurgeEvent 只写固定阶段、企业、行号、代次和撤用份数，不含用途键、主体、路径或摘要。
// 当前事件副本进入受控安全日志；独立连续事件库仍由复核方接入，接入前不外删。
var PurgeEventCopy = func(e PurgeEvent) error {
	if _, ok := purgeStages[e.Stage]; !ok || len(e.Revoked) > 16 {
		return errSecret
	}
	for _, v := range e.Revoked {
		if v.Tenant != e.Key.Tenant || v.ID <= 0 || v.Version <= 0 {
			return errSecret
		}
	}
	log.Printf("PER_PURGE_EVENT stage=%s tenant=%d secret=%d epoch=%d version=%d revoked=%d",
		e.Stage, e.Key.Tenant, e.Key.ID, e.Key.Epoch, e.Version, len(e.Revoked))
	return nil
}

// PurgeRecord 同事务交给受控事件副本，副本未被接收时整笔回滚。
func PurgeRecord(_ context.Context, tx *ent.Tx, e PurgeEvent) error {
	if tx == nil || e.Key.Tenant <= 0 || e.Key.ID <= 0 || e.Key.UID == "" || e.Key.Item == "" || e.Version <= 0 {
		return errSecret
	}
	return PurgeEventCopy(e)
}

// MixedDepartment 解析原经办部门：原单取登记门店，批次取发起成员的主组织。
// 只按当前有效成员和真实原单定位，找不到唯一部门时拒办，不猜接办人。
func MixedDepartment(ctx context.Context, tx *ent.Tx, source MixedSource) (uint32, error) {
	if tx == nil || source.Tenant <= 0 || source.Book <= 0 {
		return 0, errSecret
	}
	if source.Case > 0 {
		return mixedCaseDepartment(ctx, tx, source)
	}
	if source.Batch <= 0 {
		return 0, errSecret
	}
	return mixedBatchDepartment(ctx, tx, source)
}

// mixedCaseDepartment 原单只取当前登记门店，不从人员或请求参数猜测。
func mixedCaseDepartment(ctx context.Context, tx *ent.Tx, source MixedSource) (uint32, error) {
	doc, err := tx.HcmPerDocket.Query().Where(d.TenantID(source.Tenant), d.BookID(source.Book), d.CaseID(source.Case)).
		Select(d.FieldOrgID).Only(ctx)
	if err != nil || doc.OrgID <= 0 || doc.OrgID > math.MaxUint32 {
		return 0, errSecret
	}
	return uint32(doc.OrgID), nil
}

// mixedBatchDepartment 原批只按发起成员的当前有效主组织定位。
func mixedBatchDepartment(ctx context.Context, tx *ent.Tx, source MixedSource) (uint32, error) {
	batch, err := tx.HcmPerBatch.Query().Where(b.TenantID(source.Tenant), b.ID(source.Batch)).
		Select(b.FieldOwnerID).Only(ctx)
	if err != nil || batch.OwnerID <= 0 || batch.OwnerID > math.MaxUint32 {
		return 0, errSecret
	}
	member, err := tx.Membership.Query().Where(m.TenantID(uint32(source.Tenant)), m.UserID(uint32(batch.OwnerID))).
		Select(m.FieldOrgUnitID).Only(ctx)
	if err != nil || member.OrgUnitID == nil || *member.OrgUnitID == 0 {
		return 0, errSecret
	}
	return *member.OrgUnitID, nil
}

// PurgeAssembly 按企业返回正式清除依赖。密钥未登记时返回空依赖，调用方不得借用其他企业。
func PurgeAssembly(db *ent.Client, keys *PersonnelKeys, tenant int64, at time.Time) PurgeRepo {
	ring := keys.Tenant(tenant)
	if db == nil || ring == nil {
		return PurgeRepo{}
	}
	clock := RetentionRepo{now: func() time.Time { return at }}
	store := SecretRepo{DB: db, Keys: ring, Uses: clock.Uses()}
	return PurgeRepo{Store: store, Clock: clock, Guard: PurgeGuard, Record: PurgeRecord}
}
