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

// SwitchIdentity 先失效原归属，再写入新标记和 NUMBER 明细。
func SwitchIdentity(ctx context.Context, tx *ent.Tx, a IdentitySwitch) error {
	if tx == nil || a.Tenant <= 0 || a.Book <= 0 || a.Person <= 0 || a.Kind == "" || a.Secret <= 0 || a.Revision <= 0 || a.At.IsZero() {
		return roles.ErrInvalid
	}
	if err := a.close(ctx, tx); err != nil {
		return err
	}
	return a.install(ctx, tx)
}

// close 只失效同企业同人的原有效标记，其他证件域不受影响。
func (a IdentitySwitch) close(ctx context.Context, tx *ent.Tx) error {
	if a.OldMarker == "" {
		return nil
	}
	_, err := tx.HcmPerIdentifier.Update().Where(i.TenantID(a.Tenant), i.PersonID(a.Person), i.Kind("VERIFIED"),
		i.ValueKey(a.OldMarker), i.ReplacedByIsNil()).SetReplacedBy(a.Revision).SetUpdatedAt(a.At).AddVersion(1).Save(ctx)
	return err
}

// install 新标记为当前有效归属，更正明细逐项指向本次修订。
func (a IdentitySwitch) install(ctx context.Context, tx *ent.Tx) error {
	secret, err := tx.HcmPerSecret.Query().Where(s.ID(a.Secret), s.TenantID(a.Tenant), s.PersonID(a.Person), s.Item("ID"),
		s.PurgedAtIsNil(), s.EraseState("OPEN")).Only(ctx)
	if err != nil || secret.Marker == nil {
		return roles.ErrConflict
	}
	if _, err = tx.HcmPerIdentifier.Create().SetTenantID(a.Tenant).SetPersonID(a.Person).SetKind("VERIFIED").
		SetNamespace(a.Kind).SetSourceKey("profile").SetValueKey(*secret.Marker).SetProofRef(fmt.Sprint(a.Proof)).
		SetValidFrom(a.At).Save(ctx); err != nil {
		return err
	}
	return a.resolution(ctx, tx, *secret.Marker)
}

// resolution 记录新旧标记和双方人员，不复制号码明文。
func (a IdentitySwitch) resolution(ctx context.Context, tx *ent.Tx, marker string) error {
	return tx.HcmPerResolution.Create().SetTenantID(a.Tenant).SetBookID(a.Book).SetRevisionID(a.Revision).SetOrdinal(1).
		SetKind("NUMBER").SetTargetType("IDENTIFIER").SetTargetKey(marker).SetOldPersonID(a.Person).SetNewPersonID(a.Person).
		SetBeforeRef(a.OldMarker).SetAfterRef(marker).SetProofRef(fmt.Sprint(a.Proof)).Exec(ctx)
}
