// 不把密文存储行的并发版本固化为业务修订的一部分。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
)

// SecretLink 冻结资料定位，业务修订、字段摘要和照片版仍归业务对象约束。
type SecretLink struct {
	Tenant int64  `json:"tenant,string"` // 企业
	ID     int64  `json:"id,string"`     // 原密文行
	UID    string `json:"uid"`           // 不变身份
	Item   string `json:"item"`          // 原用途
}

// Freeze 原文变化必须另建 UID，单纯重封保留不变定位。
func (r SecretRef) Freeze() SecretLink {
	return SecretLink{Tenant: r.Tenant, ID: r.ID, UID: r.UID, Item: r.Item}
}

// Resolve 供已锁定业务依据的事务解析当前行版本，不解密、不出具许可。
func (l SecretLink) Resolve(ctx context.Context, tx *ent.Tx) (SecretRef, error) {
	if tx == nil || l.Tenant <= 0 || l.ID <= 0 || l.UID == "" || !itemCode.MatchString(l.Item) {
		return SecretRef{}, errSecret
	}
	// 只解析从未进入清除流程的原行，绝不按人、事项或字段寻找其他最新版。
	row, err := tx.HcmPerSecret.Query().Where(s.TenantID(l.Tenant), s.ID(l.ID), s.UID(l.UID), s.Item(l.Item),
		s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).
		ForUpdate().Select(s.FieldVersion).Only(ctx)
	if err != nil || row.Version <= 0 {
		return SecretRef{}, errSecret
	}
	return SecretRef{Tenant: l.Tenant, ID: l.ID, UID: l.UID, Item: l.Item, Version: row.Version}, nil
}
