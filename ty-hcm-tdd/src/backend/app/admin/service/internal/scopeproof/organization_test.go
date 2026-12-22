// 已经进入企业组织版本管理的账套按核准稳定编号和变更生效时刻收窄个人范围。
package scopeproof

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// organization 建立集团和两家公司，按公司当地零点预约东店从甲公司转到乙公司。
func (f *fixture) organization() time.Time {
	tid, at := int64(f.key.TenantID), f.key.At
	f.db.HcmProvision.Create().SetTenantID(tid).SetRootOrgID(1).SetAdminUserID(int64(f.key.UserID)).
		SetInitialBookID(f.book).SetState("ACTIVE").SetTimeZone("UTC").SetKind("GROUP").SetCustomerKey("test").
		SetRequestKey("test").SetOperator("owner").SetEvidence("test").SetDigest("sample").ExecX(f.ctx)
	f.db.HcmBookOrg.Create().SetTenantID(tid).SetBookID(f.book).SetOrgID(1).SetIncludeChildren(true).
		SetPurpose("PRIMARY").SetBusiness("HR").SetValidFrom(at.Add(-time.Hour)).SetEvidence("test").ExecX(f.ctx)
	// 西店仍在甲公司，账套始终覆盖全集团。
	start := at.Truncate(24 * time.Hour)
	change := start.AddDate(0, 0, 1)
	f.node(1, 0, "GROUP", start)
	f.node(2, 1, "COMPANY", start)
	f.node(3, 1, "COMPANY", start)
	f.node(4, 2, "STORE", start)
	f.node(6, 2, "STORE", start)
	f.node(4, 3, "STORE", change)
	return change
}

// node 首个门店版本在第二天零点结束，其余版本长期有效。
func (f *fixture) node(id, parent int64, kind string, from time.Time) {
	key := fmt.Sprint(id)
	row := f.db.HcmOrgVersion.Create().SetTenantID(int64(f.key.TenantID)).SetOrgID(id).SetKind(kind).SetName("组织" + key).
		SetCode("org" + key).SetStatus("ON").SetBrand("").SetValidFrom(from).SetEffectiveAt(from).SetAppliedAt(from).
		SetApprovalID("baseline-" + key).SetActorID(int64(f.key.UserID)).SetEvidence("test")
	if parent > 0 {
		row.SetParentID(parent)
	}
	// 使用两个已批准版本切换企业登记的直接上级。
	if id == 4 && parent == 2 {
		row.SetValidUntil(from.AddDate(0, 0, 1))
	}
	if id == 4 && parent == 3 {
		row.SetApprovalID("move")
	}
	row.ExecX(f.ctx)
}

// approvedStores 在测试独占目录和角色上限中用稳定编号核准两家门店。
func (f *fixture) approvedStores() int64 {
	f.catalog("v1")
	path := os.Getenv("PLAT_SCOPE_CATALOG_FILE")
	data, err := os.ReadFile(path)
	if err != nil {
		f.t.Fatal(err)
	}
	rename := strings.NewReplacer("st1", "4", "st2", "6")
	if err = os.WriteFile(path, []byte(rename.Replace(string(data))), 0600); err != nil {
		f.t.Fatal(err)
	}
	// 真实投影和各自的工资组条件均保持不变。
	id := f.grant(f.role)
	ceiling := f.db.HcmGrant.GetX(f.ctx, id).Ceiling
	f.db.HcmGrant.UpdateOneID(id).SetCeiling([]byte(rename.Replace(string(ceiling)))).ExecX(f.ctx)
	f.db.HcmAssignment.UpdateOneID(f.assignment).SetCreatedAt(f.key.At).ExecX(f.ctx)
	return id
}

// TestOrgMove 预约发布后才新增的授权也必须在改隶时失效，即使全集团仍在同一账套。
func TestOrgMove(t *testing.T) {
	f := setup(t)
	change := f.organization()
	id := f.approvedStores()
	f.put(f.assignment, id, f.role).SetScopeKind("STORE").SetScopeKey("4").SetGroupKey("w1").SetCreatedAt(f.key.At).ExecX(f.ctx)
	row := f.expect(1)[0]
	if !row.Until.Equal(change) || row.ObjectName != "组织4" {
		t.Errorf("当前名称和改隶时限不符 %v", row)
	}
	f.choices(1)
	// 临界时刻不能在新上级下继续保有原门店权限。
	f.key.At = change
	f.choices(0)
	f.expect(0)
}

// TestOrgOpaque 旧文本键不得按名称或编码推测组织身份。
func TestOrgOpaque(t *testing.T) {
	f := setup(t)
	f.organization()
	f.catalog("v1")
	id := f.grant(f.role)
	f.put(f.assignment, id, f.role).SetScopeKind("STORE").SetScopeKey("st1").SetGroupKey("w1").ExecX(f.ctx)
	f.expect(0)
	f.choices(0)
}

// TestOrgUnaffected 原公司下独立授权的另一家店保留其自身的有效期。
func TestOrgUnaffected(t *testing.T) {
	f := setup(t)
	change := f.organization()
	id := f.approvedStores()
	f.put(f.assignment, id, f.role).SetScopeKind("STORE").SetScopeKey("4").SetGroupKey("w1").SetCreatedAt(f.key.At).ExecX(f.ctx)
	f.put(f.assignment, id, f.role).SetScopeKind("STORE").SetScopeKey("6").SetGroupKey("w2").SetCreatedAt(f.key.At).ExecX(f.ctx)
	f.key.At = change
	if row := f.expect(1)[0]; row.Key != "6" || row.ObjectName != "组织6" {
		t.Fatal("未保留另一门店", row)
	}
	f.choices(1)
}
