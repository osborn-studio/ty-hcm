// 证件更正只在批准采用时切换有效归属，旧标记保留并指向同一修订。
package data

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
)

// IdentitySwitch 新值已密封，旧标记和更正修订由调用方在同一事务内提供。
type IdentitySwitch struct {
	Tenant    int64     // 企业
	Book      int64     // 办理账套
	Person    int64     // 人员根
	Kind      string    // 证件种类
	Secret    int64     // 新值密文
	Revision  int64     // 更正修订
	Proof     int64     // 独立证明
	At        time.Time // 实际采用时刻
	OldMarker string    // 原有效标记，可为空
}

// SwitchIdentity 先留核准明细，再失效原归属并写入新标记。
func SwitchIdentity(ctx context.Context, tx *ent.Tx, a IdentitySwitch) error {
	if !a.valid(tx) {
		return roles.ErrInvalid
	}
	marker, oldID, err := a.current(ctx, tx)
	if err != nil {
		return err
	}
	return a.apply(ctx, tx, marker, oldID)
}

// valid 核对本次归属切换的完整引用与时刻。
func (a IdentitySwitch) valid(tx *ent.Tx) bool {
	return tx != nil && a.Tenant > 0 && a.Book > 0 && a.Person > 0 && a.Kind != "" && a.Secret > 0 && a.Revision > 0 && !a.At.IsZero()
}

// current 一次取齐新标记和将被替代的旧归属行。
func (a IdentitySwitch) current(ctx context.Context, tx *ent.Tx) (string, int64, error) {
	marker, err := a.secretMarker(ctx, tx)
	if err != nil {
		return "", 0, err
	}
	oldID, err := a.oldID(ctx, tx)
	return marker, oldID, err
}

// apply 按旧标记失效和明细落库顺序执行，无旧值时改记新归属行。
func (a IdentitySwitch) apply(ctx context.Context, tx *ent.Tx, marker string, oldID int64) error {
	// 数据库约束要求旧标记失效前已有同修订核准明细。
	if oldID > 0 {
		if err := a.resolution(ctx, tx, oldID, marker); err != nil {
			return err
		}
	}
	if err := a.close(ctx, tx, oldID); err != nil {
		return err
	}
	// 新标记落库后才允许替代旧归属排他，无旧值时明细指向新行。
	newID, err := a.install(ctx, tx, marker)
	if err != nil {
		return err
	}
	if oldID == 0 {
		return a.resolution(ctx, tx, newID, marker)
	}
	return nil
}

// secretMarker 只读取本次密封的号码标记，不接受调用方传入。
func (a IdentitySwitch) secretMarker(ctx context.Context, tx *ent.Tx) (string, error) {
	secret, err := tx.HcmPerSecret.Query().Where(s.ID(a.Secret), s.TenantID(a.Tenant), s.PersonID(a.Person), s.Item("ID"),
		s.PurgedAtIsNil(), s.EraseState("OPEN")).Only(ctx)
	if err != nil || secret.Marker == nil {
		return "", roles.ErrConflict
	}
	return *secret.Marker, nil
}

// oldID 定位待替代的当前有效归属行，无旧值时允许新登记。
func (a IdentitySwitch) oldID(ctx context.Context, tx *ent.Tx) (int64, error) {
	if a.OldMarker == "" {
		return 0, nil
	}
	row, err := tx.HcmPerIdentifier.Query().Where(i.TenantID(a.Tenant), i.PersonID(a.Person), i.Kind("VERIFIED"),
		i.ValueKey(a.OldMarker), i.ReplacedByIsNil()).Only(ctx)
	if err != nil {
		return 0, roles.ErrConflict
	}
	return row.ID, nil
}

// close 只失效同企业同人的原有效标记，其他证件域不受影响。
func (a IdentitySwitch) close(ctx context.Context, tx *ent.Tx, oldID int64) error {
	if oldID <= 0 {
		return nil
	}
	n, err := tx.HcmPerIdentifier.Update().Where(i.ID(oldID), i.TenantID(a.Tenant), i.PersonID(a.Person), i.Kind("VERIFIED"),
		i.ValueKey(a.OldMarker), i.ReplacedByIsNil()).SetReplacedBy(a.Revision).SetUpdatedAt(a.At).AddVersion(1).Save(ctx)
	if err == nil && n != 1 {
		return roles.ErrConflict
	}
	return err
}

// install 新标记为当前有效归属，明细逐项指向本次修订和旧归属行。
func (a IdentitySwitch) install(ctx context.Context, tx *ent.Tx, marker string) (int64, error) {
	row, err := tx.HcmPerIdentifier.Create().SetTenantID(a.Tenant).SetOriginBookID(a.Book).SetRevisionID(a.Revision).
		SetPersonID(a.Person).SetKind("VERIFIED").SetNamespace(a.Kind).SetSourceKey("profile").SetValueKey(marker).
		SetProofRef(fmt.Sprint(a.Proof)).SetValidFrom(a.At).Save(ctx)
	if err != nil {
		return 0, err
	}
	return row.ID, nil
}

// resolution 记录新旧归属行和双方人员，不复制号码明文。
func (a IdentitySwitch) resolution(ctx context.Context, tx *ent.Tx, target int64, marker string) error {
	before := a.OldMarker
	if before == "" {
		before = "none"
	}
	return tx.HcmPerResolution.Create().SetTenantID(a.Tenant).SetBookID(a.Book).SetRevisionID(a.Revision).SetOrdinal(1).
		SetKind("NUMBER").SetTargetType("IDENTIFIER").SetTargetKey(fmt.Sprint(target)).SetOldPersonID(a.Person).SetNewPersonID(a.Person).
		SetBeforeRef(before).SetAfterRef(marker).SetProofRef(fmt.Sprint(a.Proof)).Exec(ctx)
}
