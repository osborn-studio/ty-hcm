// 核验字段权限与写后重读共用同一原单锁，服务层不自行拼接授权。
package directory

import (
	"context"

	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
)

// FieldRight 按当前门店的一份完整授权核对指定资料项，不跨角色拼接。
func (x *VerifyWork) FieldRight(action string, sources []string) (per.EntryRight, bool) {
	t, m := x.t, x.t.me
	q := policy.Request{Tenant: int64(t.Actor.TenantID), Book: t.Actor.BookID, Member: int64(m.MembershipID), At: t.Now,
		Date: t.body.Data.GetArrivalDate(), Menu: "personnel", Action: action, State: x.Doc.Stage, Actor: m.Person, Objects: []string{t.body.Object}}
	grants := t.storeGrants(m, q, t.body.Store)
	values := make(map[string]any, len(sources))
	for _, key := range sources {
		values[key] = ""
	}
	access := per.FieldAccess{Subject: x.Doc.SubjectKey, Sources: sources, UpdateMask: sources, Fillable: sources, Data: values}
	right := per.EntryRight{Request: q, Grants: grants, Access: access, Matrix: x.Fields.Matrix}
	return right, access.AllowsVersion(q, grants, x.Fields.Matrix)
}

// Refresh 写入后重新读取同一原单，回执和证据使用数据库实际版本。
func (x *VerifyWork) Refresh(ctx context.Context) error {
	row, err := x.t.Tx.HcmPerDocket.Query().Where(d.ID(x.Doc.ID), d.TenantID(x.Doc.TenantID), d.RevisionID(x.Doc.RevisionID)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	x.Doc = row
	return nil
}

// HasProxyEvidence 判断本修订是否已有代录证据，决定下一次追加 START 或 EDIT。
func (x *VerifyWork) HasProxyEvidence(ctx context.Context) (bool, error) {
	return x.t.Tx.HcmPerEvidence.Query().Where(ev.TenantID(x.Doc.TenantID), ev.BookID(x.Doc.BookID),
		ev.RevisionID(x.Doc.RevisionID), ev.EventKey("ENTRY_PROXY")).Exist(ctx)
}
