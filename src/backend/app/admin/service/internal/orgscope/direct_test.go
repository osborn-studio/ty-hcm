// 在同一组织事务保护角色范围和个人直授，未涉及的人员、工资组等保持原有效期。
package orgscope

import (
	"encoding/json"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// directSubject 只建立核准人员和平台成员，不补发业务角色。
func (f *example) directSubject() {
	f.db.User.Create().SetID(1).SetTenantID(1).SetUsername("target").ExecX(f.ctx)
	f.db.User.Create().SetID(2).SetTenantID(1).SetUsername("issuer").ExecX(f.ctx)
	f.db.Membership.Create().SetID(3).SetTenantID(1).SetUserID(1).SetStatus("ACTIVE").ExecX(f.ctx)
	f.db.HcmAccountEpoch.Create().SetID(1).ExecX(f.ctx)
	f.db.HcmPersonBinding.Create().SetID(17).SetPersonKey("bound").SetUserID(1).
		SetEvidenceRef("evidence").SetBoundAt(f.at.Add(-time.Hour)).ExecX(f.ctx)
}

// direct 构造具有独立时效和单一对象的个人授权。
func (f *example) direct(kind, key string) *ent.HcmDirectGrantCreate {
	raw, err := json.Marshal([]map[string]string{{"kind": kind, "key": key, "group": "", "source": "v1"}})
	if err != nil {
		panic(err)
	}
	return f.db.HcmDirectGrant.Create().SetTenantID(1).SetBookID(f.book).SetMembershipID(3).
		SetBindingID(17).SetUserID(1).SetAssignedBy(2).SetSourceVersion("v1").SetEffect("ALLOW").
		SetItemID("work").SetObjectID(kind + "-" + key).SetResourceCode("attendance").SetActionCode("view").
		SetScopeKind(kind).SetScopeKey(key).SetDateFrom(f.at).SetDateTo(f.at.AddDate(0, 0, 1)).
		SetPermissionID(7).SetMenuID(9).SetMenuEnabled(true).SetFieldPolicy([]byte("{}")).
		SetStateSet([]byte(`["STATELESS"]`)).SetCeiling(raw).SetReason("个人核准").
		SetValidFrom(f.at.Add(-time.Minute)).SetValidUntil(f.at.AddDate(0, 0, 1))
}

// TestCloseDirect 预约和当前直授按原分支逐项收回，其他类型或同企业其他门店不受影响。
func TestCloseDirect(t *testing.T) {
	f := postgres(t)
	f.directSubject()
	live := f.direct("STORE", "4").SaveX(f.ctx)
	later := f.direct("DEPARTMENT", "5").SetValidFrom(f.at.Add(time.Hour)).SaveX(f.ctx)
	f.unchangedDirect()
	f.apply(t)
	// 原有授权起止事实保留，收回处理重放不再次递增。
	for _, row := range []*ent.HcmDirectGrant{live, later} {
		current := f.db.HcmDirectGrant.GetX(f.ctx, row.ID)
		if current.RevokedAt == nil || !current.RevokedAt.Equal(f.at) || current.Version != 2 || !current.ValidUntil.Equal(row.ValidUntil) {
			t.Fatal("直授未按核准组织边界收回")
		}
	}
	f.assertUnchanged(t, live.ID, later.ID)
}

// unchangedDirect 即使业务键同名也不能因组织变动误撤他人或工资组权限。
func (f *example) unchangedDirect() {
	f.direct("STORE", "6").ExecX(f.ctx)
	f.direct("PAY_GROUP", "4").ExecX(f.ctx)
	f.direct("PERSON", "4").ExecX(f.ctx)
	f.direct("SELF", "SELF").ExecX(f.ctx)
	f.direct("STORE", "4").SetValidUntil(f.at).ExecX(f.ctx)
	f.direct("STORE", "9").SetRevokedAt(f.at.Add(-time.Second)).SetRevokedBy(2).SetRevokeReason("此前收回").ExecX(f.ctx)
}

// assertUnchanged 已关闭的授权不得延长或覆盖原撤销证据。
func (f *example) assertUnchanged(t *testing.T, a, b int64) {
	t.Helper()
	rows := f.db.HcmDirectGrant.Query().AllX(f.ctx)
	for _, r := range rows {
		if r.ID != a && r.ID != b && r.Version != 1 {
			t.Fatal("误改其他直授")
		}
		if r.ScopeKey == "9" && (r.RevokeReason == nil || *r.RevokeReason != "此前收回" || !r.RevokedAt.Equal(f.at.Add(-time.Second))) {
			t.Fatal("覆盖更早的撤销记录")
		}
	}
}

// TestDirectCloseRollback 组织事务放弃时，角色范围与直授必须共同回滚。
func TestDirectCloseRollback(t *testing.T) {
	f := postgres(t)
	f.directSubject()
	f.scope("STORE", "4").ExecX(f.ctx)
	f.direct("STORE", "4").ExecX(f.ctx)
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	c := Change{TenantID: 1, At: f.at, IDs: []uint32{4}}
	if n, e := Close(f.ctx, tx, c); e != nil || n != 2 {
		t.Fatalf("收回数 %d，错误 %v", n, e)
	}
	// 模拟外层审计写入失败。
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if f.db.HcmMemberScope.Query().OnlyX(f.ctx).Version != 1 || f.db.HcmDirectGrant.Query().OnlyX(f.ctx).Version != 1 {
		t.Fatal("回滚后仍然改变了权限")
	}
}
