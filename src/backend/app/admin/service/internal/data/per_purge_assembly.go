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
	scope, err := purgeReadScope(ctx, tx, k)
	if err != nil {
		if errors.Is(err, ErrPurgePending) {
			return per.PurgeScope{}, err
		}
		return per.PurgeScope{}, errSecret
	}
	if purgeCarrierGuard(ctx, tx, k, allowObjects) != nil {
		return per.PurgeScope{}, errSecret
	}
	if !allowObjects {
		scope.Size = 0
	}
	scope.Locations = per.AllPurgeLocations
	scope.Verified = false
	return scope, nil
}

// purgeReadScope 只按不可变资料身份读取当前用途和内容归类。
func purgeReadScope(ctx context.Context, tx *ent.Tx, k per.PurgeKey) (per.PurgeScope, error) {
	link := SecretLink{Tenant: k.Tenant, ID: k.ID, UID: k.UID, Item: k.Item}
	scopes, err := readPurgeScopes(ctx, tx, []SecretLink{link}, []int64{k.ID})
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
	archived, err := tx.HcmPerArchiveMap.Query().Where(a.TenantID(k.Tenant), a.SecretID(k.ID)).Exist(ctx)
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
	var org uint32
	var err error
	if source.Case > 0 {
		org, err = mixedCaseDepartment(ctx, tx, source)
	} else if source.Batch > 0 {
		org, err = mixedBatchDepartment(ctx, tx, source)
	} else {
		return 0, errSecret
	}
	if err != nil {
		return 0, err
	}
	if source.Leader != 0 {
		if err = mixedLeaderAllowed(ctx, tx, source); err != nil {
			return 0, err
		}
	}
	return org, nil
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
	at := source.At
	if at.IsZero() {
		at = time.Now().UTC()
	}
	member, err := tx.Membership.Query().Where(m.TenantID(uint32(source.Tenant)), m.UserID(uint32(batch.OwnerID)),
		m.StatusEQ("ACTIVE"), m.DeletedAtIsNil(), m.Or(m.StartAtIsNil(), m.StartAtLTE(at)), m.Or(m.EndAtIsNil(), m.EndAtGT(at))).
		Select(m.FieldOrgUnitID).Only(ctx)
	if err != nil || member.OrgUnitID == nil || *member.OrgUnitID == 0 {
		return 0, errSecret
	}
	return *member.OrgUnitID, nil
}

// PurgeAssembly 按企业返回未接库外副本的清除依赖，业务只能待处理不得删除。
func PurgeAssembly(db *ent.Client, keys *PersonnelKeys, tenant int64, at time.Time) PurgeRepo {
	return PurgeAssemblyWithJournal(db, keys, tenant, at, nil)
}

// PurgeAssemblyWithJournal 装配受控库外副本接口，缺失或进度不明时保持待处理。
func PurgeAssemblyWithJournal(db *ent.Client, keys *PersonnelKeys, tenant int64, at time.Time, journal PurgeJournal) PurgeRepo {
	return purgeAssembly(db, keys, tenant, at, journal, false)
}

// PurgeAssemblyWithObjects 为已配置删除器的部署允许外置载体查证，仍须库外副本。
func PurgeAssemblyWithObjects(db *ent.Client, keys *PersonnelKeys, tenant int64, at time.Time, journal PurgeJournal) PurgeRepo {
	return purgeAssembly(db, keys, tenant, at, journal, true)
}

// purgeAssembly 统一构建清除依赖，外置删除器是否装配决定允许的载体范围。
func purgeAssembly(db *ent.Client, keys *PersonnelKeys, tenant int64, at time.Time, journal PurgeJournal, allowObjects bool) PurgeRepo {
	ring := keys.Tenant(tenant)
	if db == nil || ring == nil {
		return PurgeRepo{}
	}
	clock := RetentionRepo{now: func() time.Time { return at }}
	store := SecretRepo{DB: db, Keys: ring, Uses: clock.Uses()}
	return PurgeRepo{Store: store, Clock: clock, Guard: purgeGuardWith(journal, allowObjects), Record: purgeRecordWith(journal), Journal: journal}
}
