// 账号启停测试覆盖目标归属、合法前态、期望版本和失效版本推进。
package accountwrite

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// actionInput 为一个既有账号生成只包含必要字段的办理输入。
func actionInput(s subject, action string) Input {
	return Input{TenantID: s.tenant.ID, UserID: s.user.ID, MembershipID: s.member.ID,
		ExpectedVersion: 1, Action: action, At: at}
}

// checkState 回读账号状态和失效版本，确认每次办理均留下新的失效时刻。
func checkState(t *testing.T, c *ent.Client, id uint32, status user.Status, version int64, when time.Time) {
	t.Helper()
	u := c.User.GetX(sysContext(t), id)
	// 状态必须精确匹配目标状态。
	if u.Status == nil || *u.Status != status {
		t.Fatalf("账号状态为 %v，预期 %s", u.Status, status)
	}
	e := epoch(t, c, id)
	// 拒绝用例保留初始版本且没有失效时刻。
	if when.IsZero() {
		if e.Version != version || e.InvalidatedAt != nil {
			t.Fatalf("初始失效版本错误 %+v", e)
		}
		return
	}
	// 成功用例版本递增并记录本次失效时刻。
	if e.Version != version || e.InvalidatedAt == nil || !e.InvalidatedAt.Equal(when) {
		t.Fatalf("失效版本错误 %+v", e)
	}
}

// TestAccountDisableEnable 正常账号可停用，停用账号可启用，两种操作均推进失效版本。
func TestAccountDisableEnable(t *testing.T) {
	c := newClient(t)
	s := newSubject(t, c, newTenant(t, c), user.StatusNormal)
	// 正常转停用。
	id, err := apply(t, c, actionInput(s, "DISABLE"), true)
	expect(t, err, nil)
	if id != s.user.ID {
		t.Fatalf("返回账号 %d，预期 %d", id, s.user.ID)
	}
	checkState(t, c, id, user.StatusDisabled, 2, at)
	// 停用转正常使用新的期望版本和办理时刻。
	in := actionInput(s, "ENABLE")
	in.ExpectedVersion, in.At = 2, at.Add(day)
	id, err = apply(t, c, in, true)
	expect(t, err, nil)
	checkState(t, c, id, user.StatusNormal, 3, at.Add(day))
	// 启停保留原主成员及其人员关联。
	m := c.Membership.GetX(sysContext(t), s.member.ID)
	if m.UserID == nil || *m.UserID != s.user.ID || m.Status == nil || *m.Status != "ACTIVE" {
		t.Fatalf("成员关联被改变 %+v", m)
	}
}

// TestAccountChangeRejectsVersionAndState 旧版本和非法前态均不能写入。
func TestAccountChangeRejectsVersionAndState(t *testing.T) {
	c := newClient(t)
	tenant := newTenant(t, c)
	before := snapshot(t, c)
	cases := stateRejectCases()
	for _, k := range cases {
		t.Run(k.name, func(t *testing.T) { testStateReject(t, c, tenant, k) })
	}
	// 拒绝用例只留下测试前置数据。
	after := snapshot(t, c)
	if after["user"]-before["user"] != len(cases) || after["epoch"]-before["epoch"] != len(cases) {
		t.Fatalf("拒绝办理产生额外写入 before=%v after=%v", before, after)
	}
}

// stateRejectCase 描述一种旧版本或非法状态迁移。
type stateRejectCase struct {
	name    string      // 用例名称
	status  user.Status // 账号原状态
	action  string      // 办理动作
	version int64       // 期望版本
	want    error       // 预期业务错误
}

// stateRejectCases 保留旧版本、重复停用和正常账号启用三组断言。
func stateRejectCases() []stateRejectCase {
	return []stateRejectCase{
		{"旧版本", user.StatusNormal, "DISABLE", 2, ErrConflict},
		{"重复停用", user.StatusDisabled, "DISABLE", 1, ErrInvalid},
		{"正常账号启用", user.StatusNormal, "ENABLE", 1, ErrInvalid},
	}
}

// testStateReject 执行一组状态拒绝并核验版本未推进。
func testStateReject(t *testing.T, c *ent.Client, tenant *ent.Tenant, k stateRejectCase) {
	t.Helper()
	s := newSubject(t, c, tenant, k.status)
	in := actionInput(s, k.action)
	in.ExpectedVersion = k.version
	_, err := apply(t, c, in, true)
	expect(t, err, k.want)
	checkState(t, c, s.user.ID, k.status, 1, time.Time{})
}

// TestAccountChangeRejectsForeignTarget 输入企业、账号和成员必须属于同一组关系。
func TestAccountChangeRejectsForeignTarget(t *testing.T) {
	c := newClient(t)
	a, b := newTenant(t, c), newTenant(t, c)
	s := newSubject(t, c, a, user.StatusNormal)
	foreign := newSubject(t, c, b, user.StatusNormal)
	before := snapshot(t, c)
	cases := foreignTargets(b, foreign)
	for name, breakInput := range cases {
		t.Run(name, func(t *testing.T) {
			in := actionInput(s, "DISABLE")
			breakInput(&in)
			_, err := apply(t, c, in, true)
			expect(t, err, ErrForbidden)
		})
	}
	expectSame(t, before, snapshot(t, c))
}

// TestAccountChangeRejectsInput 非开户动作不得夹带开户字段或缺少定位信息。
func TestAccountChangeRejectsInput(t *testing.T) {
	c := newClient(t)
	s := newSubject(t, c, newTenant(t, c), user.StatusNormal)
	before := snapshot(t, c)
	for name, breakInput := range changeInvalidCases(t) {
		t.Run(name, func(t *testing.T) {
			in := actionInput(s, "DISABLE")
			breakInput(&in)
			_, err := apply(t, c, in, true)
			expect(t, err, ErrInvalid)
		})
	}
	expectSame(t, before, snapshot(t, c))
}

// changeInvalidCases 保留定位缺失和夹带字段的十一组原始断言。
func changeInvalidCases(t *testing.T) map[string]func(*Input) {
	t.Helper()
	return map[string]func(*Input){
		"缺企业":   func(in *Input) { in.TenantID = 0 },
		"缺账号":   func(in *Input) { in.UserID = 0 },
		"缺成员":   func(in *Input) { in.MembershipID = 0 },
		"缺版本":   func(in *Input) { in.ExpectedVersion = 0 },
		"缺时刻":   func(in *Input) { in.At = time.Time{} },
		"未知动作":  func(in *Input) { in.Action = "RESET" },
		"携带登录名": func(in *Input) { in.Username = "synthetic" },
		"携带姓名":  func(in *Input) { in.Realname = "合成账号" },
		"携带散列":  func(in *Input) { in.PasswordHash = hash(t) },
		"携带人员":  func(in *Input) { in.PersonKey = "synthetic-person" },
		"携带证据":  func(in *Input) { in.EvidenceRef = "synthetic-evidence" },
	}
}

// foreignTargets 返回逐项破坏既有合法输入的测试用例。
func foreignTargets(b *ent.Tenant, foreign subject) map[string]func(*Input) {
	return map[string]func(*Input){
		"错企业":   func(in *Input) { in.TenantID = b.ID },
		"错成员":   func(in *Input) { in.MembershipID = foreign.member.ID },
		"错账号":   func(in *Input) { in.UserID = foreign.user.ID },
		"成员不存在": func(in *Input) { in.MembershipID = 99999 },
		"账号不存在": func(in *Input) { in.UserID = 99999 },
	}
}
