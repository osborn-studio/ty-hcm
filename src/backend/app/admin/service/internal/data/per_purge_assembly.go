// 生产清除装配：用途期限、库内载体和逐件回执都由现有受控实现提供，不新增规则。
package data

import (
	"context"
	"errors"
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
// 受控迁出原件一律拒绝；外置载体仅在装配了独立删除器时允许查证。
func PurgeGuard(ctx context.Context, tx *ent.Tx, k per.PurgeKey) (per.PurgeScope, error) {
	return purgeGuard(ctx, tx, k, false)
}

// purgeGuard 按是否装配外置删除器选择是否接受外置载体，其他复核不变。
func purgeGuard(ctx context.Context, tx *ent.Tx, k per.PurgeKey, allowObjects bool) (per.PurgeScope, error) {
	if tx == nil || k.Tenant <= 0 || k.ID <= 0 || k.UID == "" || k.Item == "" || k.Epoch < 0 {
		return per.PurgeScope{}, errSecret
	}
	// 用途与载体都核过才允许进入后续封闭或删除。
	scope, err := purgeReadScope(ctx, tx, k)
	if err != nil {
		if errors.Is(err, ErrPurgePending) {
			return per.PurgeScope{}, err
		}
		return per.PurgeScope{}, errSecret
	}
	// 外置载体只有装配删除器时才允许由本流程查证。
	if purgeCarrierGuard(ctx, tx, k, allowObjects) != nil {
		return per.PurgeScope{}, errSecret
	}
	if !allowObjects {
		scope.Size = 0
	}
	// 位置和库外副本水位由后续受控步骤补齐。
	scope.Locations = 0
	scope.Verified = false
	return scope, nil
}

// purgeReadScope 只按不可变资料身份读取当前用途和内容归类。
func purgeReadScope(ctx context.Context, tx *ent.Tx, k per.PurgeKey) (per.PurgeScope, error) {
	link := SecretLink{Tenant: k.Tenant, ID: k.ID, UID: k.UID, Item: k.Item}
	scopes, err := readPurgeScopes(ctx, tx, []SecretLink{link})
	if err != nil {
		return per.PurgeScope{}, errSecret
	}
	scope, ok := scopes[link]
	if !ok {
		return per.PurgeScope{}, errSecret
	}
	if !scope.Covers(k.Item) {
		return per.PurgeScope{}, ErrPurgePending
	}
	return scope, nil
}

// purgeCarrierGuard 排除外置对象和受控迁出件，避免绕过各自删除证明。
func purgeCarrierGuard(ctx context.Context, tx *ent.Tx, k per.PurgeKey, allowObjects bool) error {
	row, err := tx.HcmPerSecret.Query().Where(s.TenantID(k.Tenant), s.ID(k.ID), s.UID(k.UID), s.Item(k.Item), s.EraseEpoch(k.Epoch)).
		Select(s.FieldObjectKey, s.FieldEraseState).Only(ctx)
	if err != nil || row.ObjectKey != nil && !allowObjects {
		return errSecret
	}
	archived, err := tx.HcmPerArchiveMap.Query().Where(a.TenantID(k.Tenant), a.SecretID(k.ID), a.ObjectKindIn("FILE", "ARTIFACT")).Exist(ctx)
	if err != nil || archived {
		return errSecret
	}
	return nil
}

// MixedDepartment 解析原经办部门：原单取登记门店，批次取发起成员的主组织。
// 只按当前有效成员和真实原单定位，找不到唯一部门时拒办，不猜接办人。
func MixedDepartment(ctx context.Context, tx *ent.Tx, source MixedSource) (uint32, error) {
	if tx == nil || source.Tenant <= 0 || source.Book <= 0 {
		return 0, errSecret
	}
	org, err := mixedOrg(ctx, tx, source)
	if err != nil {
		return 0, err
	}
	// 第二次调用携带负责人，必须重新核其当前人事办理资格。
	if source.Leader != 0 {
		if err = mixedLeaderAllowed(ctx, tx, source, org); err != nil {
			return 0, err
		}
	}
	return org, nil
}

// mixedOrg 只按原单或原批定位原经办部门，不在此判断负责人资格。
func mixedOrg(ctx context.Context, tx *ent.Tx, source MixedSource) (uint32, error) {
	if source.Case > 0 {
		return mixedCaseDepartment(ctx, tx, source)
	}
	if source.Batch > 0 {
		return mixedBatchDepartment(ctx, tx, source)
	}
	return 0, errSecret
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
	batch, err := tx.HcmPerBatch.Query().Where(b.TenantID(source.Tenant), b.BookID(source.Book), b.ID(source.Batch)).
		Select(b.FieldOwnerID).Only(ctx)
	if err != nil || batch.OwnerID <= 0 || batch.OwnerID > math.MaxUint32 {
		return 0, errSecret
	}
	at := source.At
	if at.IsZero() {
		at = time.Now().UTC()
	}
	// 批次发起成员只在当前有效期间内才是真实经办来源。
	member, err := tx.Membership.Query().Where(m.TenantID(uint32(source.Tenant)), m.UserID(uint32(batch.OwnerID)),
		m.StatusEQ("ACTIVE"), m.DeletedAtIsNil(), m.Or(m.StartAtIsNil(), m.StartAtLTE(at)), m.Or(m.EndAtIsNil(), m.EndAtGT(at))).
		Select(m.FieldOrgUnitID).Only(ctx)
	if err != nil || member.OrgUnitID == nil || *member.OrgUnitID == 0 {
		return 0, errSecret
	}
	return *member.OrgUnitID, nil
}

// PurgeAssemblyOptions 是一个企业清除装配的全部受控输入。
type PurgeAssemblyOptions struct {
	DB           *ent.Client    // 当前隔离库
	Keys         *PersonnelKeys // 企业密钥目录
	Tenant       int64          // 当前企业
	At           time.Time      // 本轮判定时点
	Journal      PurgeJournal   // 快照外连续事件副本
	AllowObjects bool           // 是否装配外置删除器

	Now func() time.Time // 记录清除时刻，不填用系统时间
}

// PurgeAssembly 按企业返回未接库外副本的清除依赖，业务只能待处理不得删除。
func PurgeAssembly(db *ent.Client, keys *PersonnelKeys, tenant int64, at time.Time) PurgeRepo {
	return PurgeAssemblyWithOptions(PurgeAssemblyOptions{DB: db, Keys: keys, Tenant: tenant, At: at})
}

// PurgeAssemblyWithOptions 装配受控库外副本和可选外置删除器，缺失时保持待处理。
func PurgeAssemblyWithOptions(opt PurgeAssemblyOptions) PurgeRepo {
	if opt.DB == nil || opt.Keys == nil {
		return PurgeRepo{}
	}
	ring := opt.Keys.Tenant(opt.Tenant)
	if ring == nil {
		return PurgeRepo{}
	}
	clock := RetentionRepo{now: func() time.Time { return opt.At }}
	store := SecretRepo{DB: opt.DB, Keys: ring, Uses: clock.Uses()}
	// 守卫和记录绑定同一副本接口，未注入时不报成功。
	return PurgeRepo{Store: store, Clock: clock, Guard: purgeGuardWith(opt.Journal, opt.AllowObjects),
		Record: purgeRecordWith(opt.Journal), Journal: opt.Journal, Now: opt.Now}
}
