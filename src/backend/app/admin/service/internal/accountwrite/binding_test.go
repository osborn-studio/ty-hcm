// 人员关联测试覆盖首次绑定、解绑、换绑历史及同刻接续。
package accountwrite

import (
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// bindingInput 生成需要人员核验依据的绑定或换绑输入。
func bindingInput(s subject, action, person string) Input {
	in := actionInput(s, action)
	in.PersonKey, in.EvidenceRef = person, "synthetic-evidence"
	return in
}

// insertBinding 直接建立一条测试前置人员关联，独立于被测写入路径。
func insertBinding(t *testing.T, c *ent.Client, s subject, person string) *ent.HcmPersonBinding {
	t.Helper()
	return c.HcmPersonBinding.Create().SetUserID(int64(s.user.ID)).SetPersonKey(person).
		SetEvidenceRef("synthetic-evidence").SetBoundAt(at.Add(-day)).SaveX(sysContext(t))
}

// currentBinding 回读账号唯一未结束的人员关联。
func currentBinding(t *testing.T, c *ent.Client, uid uint32) *ent.HcmPersonBinding {
	t.Helper()
	return c.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(uid)), hcmpersonbinding.EndedAtIsNil()).OnlyX(sysContext(t))
}

// checkBinding 核验关联的人员、依据和有效区间。
func checkBinding(t *testing.T, b *ent.HcmPersonBinding, uid uint32, person string, started time.Time) {
	t.Helper()
	// 当前关联必须保存可信人员键、核验记录和起始时刻。
	if b.UserID != int64(uid) || b.PersonKey != person || b.EvidenceRef != "synthetic-evidence" ||
		b.EndedAt != nil || !b.BoundAt.Equal(started) || b.Version != 1 {
		t.Fatalf("人员关联错误 %+v", b)
	}
}

// TestAccountBind 正常账号没有当前关联时可建立首条人员关系。
func TestAccountBind(t *testing.T) {
	c := newClient(t)
	s := newSubject(t, c, newTenant(t, c), user.StatusNormal)
	id, err := apply(t, c, bindingInput(s, "BIND", "person-a"), true)
	expect(t, err, nil)
	if id != s.user.ID {
		t.Fatalf("返回账号 %d，预期 %d", id, s.user.ID)
	}
	checkBinding(t, currentBinding(t, c, id), id, "person-a", at)
	checkState(t, c, id, user.StatusNormal, 2, at)
}

// TestAccountUnbind 解绑只结束当前关联，保留人员键、核验记录和历史行。
func TestAccountUnbind(t *testing.T) {
	c := newClient(t)
	s := newSubject(t, c, newTenant(t, c), user.StatusNormal)
	old := insertBinding(t, c, s, "person-a")
	id, err := apply(t, c, actionInput(s, "UNBIND"), true)
	expect(t, err, nil)
	old = c.HcmPersonBinding.GetX(sysContext(t), old.ID)
	// 解绑推进历史行版本，并在办理时刻结束。
	if old.EndedAt == nil || !old.EndedAt.Equal(at) || old.Version != 2 || old.PersonKey != "person-a" {
		t.Fatalf("解绑历史错误 %+v", old)
	}
	if n := c.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(id)), hcmpersonbinding.EndedAtIsNil()).CountX(sysContext(t)); n != 0 {
		t.Fatalf("仍有 %d 条当前关联", n)
	}
	checkState(t, c, id, user.StatusNormal, 2, at)
}

// TestAccountRebind 换绑在同一时刻结束旧关联并关联不同人员，两段历史均可回读。
func TestAccountRebind(t *testing.T) {
	c := newClient(t)
	s := newSubject(t, c, newTenant(t, c), user.StatusNormal)
	old := insertBinding(t, c, s, "person-a")
	id, err := apply(t, c, bindingInput(s, "REBIND", "person-b"), true)
	expect(t, err, nil)
	old = c.HcmPersonBinding.GetX(sysContext(t), old.ID)
	// 旧段结束和新段开始同为办理时刻。
	if old.EndedAt == nil || !old.EndedAt.Equal(at) || old.Version != 2 {
		t.Fatalf("旧关联错误 %+v", old)
	}
	checkBinding(t, currentBinding(t, c, id), id, "person-b", at)
	if n := c.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(id))).CountX(sysContext(t)); n != 2 {
		t.Fatalf("关联历史共 %d 条", n)
	}
	checkState(t, c, id, user.StatusNormal, 2, at)
}

// bindingStateCase 描述一种非法人员关联前态。
type bindingStateCase struct {
	name    string      // 用例名称
	action  string      // 办理动作
	person  string      // 新人员键
	status  user.Status // 账号状态
	current bool        // 是否预置当前关联
}

// TestAccountBindingRejectsState 重复绑定、无关联解绑、同人换绑及非正常账号均拒绝。
func TestAccountBindingRejectsState(t *testing.T) {
	c := newClient(t)
	tenant := newTenant(t, c)
	before := snapshot(t, c)
	for _, k := range bindingStateCases() {
		t.Run(k.name, func(t *testing.T) { testBindingState(t, c, tenant, k) })
	}
	// 各用例除前置账号和关联外不得增加写入。
	after := snapshot(t, c)
	if after["binding"]-before["binding"] != 3 {
		t.Fatalf("拒绝办理改变关联历史 before=%v after=%v", before, after)
	}
}

// bindingStateCases 保留六组原始关联前态。
func bindingStateCases() []bindingStateCase {
	return []bindingStateCase{
		{"重复绑定", "BIND", "person-b", user.StatusNormal, true},
		{"无关联解绑", "UNBIND", "", user.StatusNormal, false},
		{"无关联换绑", "REBIND", "person-b", user.StatusNormal, false},
		{"同人换绑", "REBIND", "person-a", user.StatusNormal, true},
		{"停用账号绑定", "BIND", "person-b", user.StatusDisabled, false},
		{"停用账号解绑", "UNBIND", "", user.StatusDisabled, true},
	}
}

// testBindingState 执行一组关联前态拒绝并保留版本断言。
func testBindingState(t *testing.T, c *ent.Client, tenant *ent.Tenant, k bindingStateCase) {
	t.Helper()
	s := newSubject(t, c, tenant, k.status)
	if k.current {
		insertBinding(t, c, s, "person-a")
	}
	in := actionInput(s, k.action)
	if k.action != "UNBIND" {
		in = bindingInput(s, k.action, k.person)
	}
	_, err := apply(t, c, in, true)
	expect(t, err, ErrInvalid)
	checkState(t, c, s.user.ID, k.status, 1, time.Time{})
}

// TestAccountBindingRejectsInput 人员键和核验记录只随绑定动作提供且必须符合目录字段边界。
func TestAccountBindingRejectsInput(t *testing.T) {
	c := newClient(t)
	s := newSubject(t, c, newTenant(t, c), user.StatusNormal)
	before := snapshot(t, c)
	cases := invalidLinks()
	for name, breakInput := range cases {
		t.Run(name, func(t *testing.T) {
			in := bindingInput(s, "BIND", "person-b")
			breakInput(&in)
			_, err := apply(t, c, in, true)
			expect(t, err, ErrInvalid)
		})
	}
	expectSame(t, before, snapshot(t, c))
}

// invalidLinks 返回逐项破坏既有合法输入的测试用例。
func invalidLinks() map[string]func(*Input) {
	return map[string]func(*Input){
		"缺人员键":    func(in *Input) { in.PersonKey = "" },
		"人员键首尾空白": func(in *Input) { in.PersonKey = " person-b" },
		"人员键过长":   func(in *Input) { in.PersonKey = strings.Repeat("p", 65) },
		"人员键含空字符": func(in *Input) { in.PersonKey = "person\u0000b" },
		"缺核验记录":   func(in *Input) { in.EvidenceRef = "" },
		"核验记录空白":  func(in *Input) { in.EvidenceRef = " " },
		"核验记录过长":  func(in *Input) { in.EvidenceRef = strings.Repeat("e", 65) },
	}
}
