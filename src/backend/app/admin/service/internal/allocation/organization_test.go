// 在真实管理员、账套、角色上限和成员分配上验证组织候选及变更前的选择。
package allocation

import (
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/rolepolicy"
)

// editorHistory 目录中的东店编号实为集团，西店已从集团直营调整到公司。
func (f *editorFixture) editorHistory(tx *ent.Tx) {
	f.t.Helper()
	p := tx.HcmProvision.Query().OnlyX(f.ctx)
	if p.RootOrgID != 1 {
		f.t.Fatal("隔离库应从集团编号一开始")
	}
	day, err := orgclock.Day(f.q.At, p.TimeZone)
	if err != nil {
		f.t.Fatal(err)
	}
	today, err := time.Parse(time.DateOnly, day)
	if err != nil {
		f.t.Fatal(err)
	}
	// 补齐版本表外键所指的 Holo 原组织，保持核准对象与所有业务断言不变。
	f.editorUnits(tx)
	// 三份历史基线和一次门店改隶，目录始终按原两个键核准。
	old := today.AddDate(0, 0, -1)
	f.editorNode(tx, 1, "GROUP", old).ExecX(f.ctx)
	f.editorNode(tx, 3, "COMPANY", old).SetParentID(1).ExecX(f.ctx)
	f.editorNode(tx, 2, "STORE", old).SetParentID(1).SetValidUntil(today).ExecX(f.ctx)
	f.editorNode(tx, 2, "STORE", today).SetParentID(3).SetApprovalID("move").ExecX(f.ctx)
}

// editorUnits 按真实组织建档顺序分配稳定编号，核对它与测试目录使用相同编号。
func (f *editorFixture) editorUnits(tx *ent.Tx) {
	f.t.Helper()
	tenant := f.q.Actor.TenantID
	store := tx.OrgUnit.Create().SetTenantID(tenant).SetParentID(1).SetCode("org2").SetName("实店2").SetStatus("ON").SaveX(f.ctx)
	company := tx.OrgUnit.Create().SetTenantID(tenant).SetParentID(1).SetCode("org3").SetName("实店3").SetStatus("ON").SaveX(f.ctx)
	if store.ID != 2 || company.ID != 3 {
		f.t.Fatal("组织编号与测试核准目录不匹配")
	}
	tx.OrgUnit.UpdateOneID(store.ID).SetParentID(company.ID).ExecX(f.ctx)
}

// editorNode 以企业当地日界记录有效时刻，和数据库中的日历字段分开。
func (f *editorFixture) editorNode(tx *ent.Tx, id int64, kind string, from time.Time) *ent.HcmOrgVersionCreate {
	f.t.Helper()
	at, err := orgclock.Start(from.Format(time.DateOnly), "Asia/Shanghai")
	if err != nil {
		f.t.Fatal(err)
	}
	return tx.HcmOrgVersion.Create().SetTenantID(int64(f.q.Actor.TenantID)).SetOrgID(id).SetKind(kind).
		SetName(fmt.Sprintf("实店%d", id)).SetCode(fmt.Sprintf("org%d", id)).SetStatus("ON").
		SetValidFrom(from).SetEffectiveAt(at).SetAppliedAt(at).SetApprovalID(fmt.Sprintf("baseline-%d", id)).
		SetActorID(int64(f.q.Actor.UserID)).SetEvidence("组织核准")
}

// TestOrgCandidates 可用选项必须同时来自受控目录和当前组织，不得把集团误认为门店。
func TestOrgCandidates(t *testing.T) {
	f := prepareEditor(t)
	tx := f.target()
	f.editorHistory(tx)
	a := f.q.Actor
	q := rolepolicy.Query{TenantID: a.TenantID, UserID: a.UserID, RoleID: f.second, BookIDs: []int64{a.BookID}, At: f.q.At, Reason: "复核"}
	v, err := rolepolicy.Read(f.ctx, tx, q)
	if err != nil || len(v.Catalogs) != 1 || len(v.Catalogs[0].Items) != 1 {
		t.Fatal("模板目录不完整", err)
	}
	objects := v.Catalogs[0].Items[0].Objects
	if len(objects) != 1 || objects[0].Name != "实店2" || objects[0].ID != "west" {
		t.Error("角色模板未核对真实门店", objects)
	}
	// 手工提交原门店编号也不能再次授权。
	invalid := rolepolicy.Rule{BookID: a.BookID, ItemID: "view", ObjectIDs: []string{"east"}, SourceVersion: "v1", Until: q.At.Add(6 * time.Hour)}
	if _, err = rolepolicy.Check(f.ctx, tx, q, []rolepolicy.Rule{invalid}); err == nil {
		t.Error("模板接受了非门店对象")
	}
	if _, _, err = ApplyEditor(f.ctx, tx, f.q, f.inputs()[:1]); err == nil {
		t.Error("成员编辑接受了非门店对象")
	}
}

// TestOrgSelection 成员编辑回读旧分配时不得自动把调动前的旧门店选择带入新授权。
func TestOrgSelection(t *testing.T) {
	f := prepareEditor(t)
	tx := f.target()
	if _, _, err := ApplyEditor(f.ctx, tx, f.q, f.inputs()[1:]); err != nil {
		t.Fatal(err)
	}
	// 原分配签发于调动之前，转授权目录中仍有该门店。
	tx.HcmAssignment.Update().SetCreatedAt(f.q.At.Add(-48 * time.Hour)).ExecX(f.ctx)
	f.editorHistory(tx)
	x := f.readSelection(tx)
	objects := x.catalog.Items[0].Objects
	if len(objects) != 1 || objects[0].Name != "实店2" || objects[0].ID != "west" {
		t.Error("成员候选未核对真实门店", objects)
	}
	item := x.view.Items[0]
	if !x.view.Assigned || !item.Usable || len(item.Selected) != 0 {
		t.Fatal("旧分配的选择被自动转入", item)
	}
}

// readSelection 复用管理事务与企业身份回读当前分配。
func (f *editorFixture) readSelection(tx *ent.Tx) *operation {
	t := f.t
	t.Helper()
	x := &operation{ctx: f.ctx, tx: tx, actor: f.q.Actor}
	x.now = f.q.At.Add(time.Second)
	if err := x.authorize(); err != nil {
		t.Fatal(err)
	}
	if err := x.load(f.second, f.q.UserID); err != nil {
		t.Fatal(err)
	}
	return x
}
