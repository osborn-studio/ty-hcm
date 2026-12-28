// 核验字段权限与写后重读共用同一原单锁，服务层不自行拼接授权。
package directory

import (
	"context"
	"strings"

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
	access := per.FieldAccess{Subject: x.Doc.SubjectKey, Sources: sources, UpdateMask: sources, Fillable: sources, Data: fieldValues(sources)}
	right := per.EntryRight{Request: q, Grants: grants, Access: access, Matrix: x.Fields.Matrix}
	return right, access.AllowsVersion(q, grants, x.Fields.Matrix)
}

// fieldValues 把点分字段路径展开为与掩码逐层对应的空值对象，供写入范围核对。
func fieldValues(keys []string) map[string]any {
	values := map[string]any{}
	for _, key := range keys {
		parent, leaf, nested := strings.Cut(key, ".")
		if !nested {
			values[key] = ""
			continue
		}
		// 已有点分层对象沿用，避免覆盖同层其他子项。
		child, ok := values[parent].(map[string]any)
		if !ok {
			child = map[string]any{}
			values[parent] = child
		}
		child[leaf] = ""
	}
	return values
}

// WitnessRight 当面核对需要看全本人基本资料，核验动作本身只落确认结论。
func (x *VerifyWork) WitnessRight() (per.EntryRight, bool) {
	t, m := x.t, x.t.me
	q := policy.Request{Tenant: int64(t.Actor.TenantID), Book: t.Actor.BookID, Member: int64(m.MembershipID), At: t.Now,
		Date: t.body.Data.GetArrivalDate(), Menu: "personnel", Action: "inPerson", State: x.Doc.Stage, Actor: m.Person, Objects: []string{t.body.Object}}
	grants := t.storeGrants(m, q, t.body.Store)
	// 当面核对只写确认项，授权来源覆盖本人证件、联系方式和银行卡。
	access := per.FieldAccess{Subject: x.Doc.SubjectKey, Sources: per.EntryReviewFields(false, false),
		UpdateMask: []string{"confirmation"}, Fillable: []string{"confirmation"}, Data: map[string]any{"confirmation": ""}}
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

// WitnessIssue 当面核对不得冲销尚未排除的报到异议。
func (x *VerifyWork) WitnessIssue() error {
	issue, err := x.t.entryIssue(x.Doc)
	if err != nil {
		return err
	}
	if issue {
		return ErrConflict
	}
	return nil
}
