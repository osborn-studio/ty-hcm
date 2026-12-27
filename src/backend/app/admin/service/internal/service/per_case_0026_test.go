// 已核授权和审批边界由测试替身提供，使用合成姓名、号码和证明。
package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// profileFixture 提供已核范围与只记录结果的资料写口。
type profileFixture struct {
	scope ProfileContext // 两家在职工作
	saved []ProfileWrite // 提交给存储层的动作
}

// LockProfile 返回本次核权视图。
func (f *profileFixture) LockProfile(context.Context, *ent.Tx, Correction) (ProfileContext, error) {
	return f.scope, nil
}

// SaveProfile 记录写入方式，禁止在审批前直接切换资料。
func (f *profileFixture) SaveProfile(_ context.Context, _ *ent.Tx, w ProfileWrite) error {
	f.saved = append(f.saved, w)
	return nil
}

// PhoneAllowed 模拟正好支持该地区和长度的本地规则。
func (*profileFixture) PhoneAllowed(region, local string) bool {
	return region == "86" && (local == "0012" || local == "0012345678912")
}

// DocumentAllowed 仅核实合成证件类别。
func (*profileFixture) DocumentAllowed(kind, number string) bool {
	return kind == "OTHER" && number == "00123"
}

// profileGrant 单一职责覆盖两份有效工作。
func profileGrant(action, actor string) per.ProfileGrant {
	return per.ProfileGrant{Actor: actor, Binding: 7, Member: 8, Action: action, Authority: "role-a", Works: []int64{2, 3}}
}

// newProfileFixture 两家公司均在职，当前没有送审单。
func newProfileFixture(action string) *profileFixture {
	submitter := profileGrant(action, "handler")
	submitter.Epoch = 1
	return &profileFixture{scope: ProfileContext{Subject: "employee", Works: []int64{2, 3}, Submitter: submitter,
		Aliases: map[string]string{"alias": "employee"}, Basis: "scope", Profile: "v1"}}
}

// TestPER0026Phone 保存时按属地核实号码，完整保留区号与前零。
func TestPER0026Phone(t *testing.T) {
	f := newProfileFixture("changePhone")
	s := ProfileService{Repo: f, Rules: f}
	in := Correction{Field: "PHONE", Region: "+86", Value: "00-12", Reason: "已电话核对"}
	require.NoError(t, s.Change(t.Context(), &ent.Tx{}, in))
	require.Equal(t, "+860012", f.saved[0].Value)
	require.Equal(t, "APPLY", f.saved[0].Decision)
	require.Equal(t, in.Reason, f.saved[0].Reason)
	// 上限包含区号，超过上限和错误属地都不可写。
	in.Value = "0012345678912"
	require.NoError(t, s.Change(t.Context(), &ent.Tx{}, in))
	for _, raw := range []string{"001", "00123456789123", "00a12", "0123", "00\t12"} {
		in.Value = raw
		require.Error(t, s.Change(t.Context(), &ent.Tx{}, in))
	}
	require.Len(t, f.saved, 2)
}

// TestPER0026Guard 店长、部分范围、代理本人、审批在途及缺少原因均不得写。
func TestPER0026Guard(t *testing.T) {
	for _, edit := range []func(*ProfileContext){
		func(k *ProfileContext) { k.Submitter.Action = "storeView" },
		func(k *ProfileContext) { k.Submitter.Works = []int64{2} },
		func(k *ProfileContext) { k.Submitter.Actor = "alias" },
		func(k *ProfileContext) { k.Submitter.Principal = "employee"; k.Submitter.PrincipalWorks = k.Works },
		func(k *ProfileContext) { k.Submitter.Principal = "other"; k.Submitter.PrincipalWorks = []int64{2} },
		func(k *ProfileContext) { k.EntrySubmitted = true },
	} {
		// 每种越权均应阻止资料落库。
		f := newProfileFixture("changePhone")
		edit(&f.scope)
		s := ProfileService{Repo: f, Rules: f}
		in := Correction{Field: "PHONE", Region: "+86", Value: "0012", Reason: "电话核实"}
		require.Error(t, s.Change(t.Context(), &ent.Tx{}, in))
		require.Empty(t, f.saved)
	}
}

// TestPER0026Reason 手机号不能直接清空原因，未知字段不能借道写入。
func TestPER0026Reason(t *testing.T) {
	f := newProfileFixture("changePhone")
	s := ProfileService{Repo: f, Rules: f}
	in := Correction{Field: "PHONE", Region: "+86", Value: "0012", Reason: "  "}
	require.ErrorIs(t, s.Change(t.Context(), &ent.Tx{}, in), roles.ErrInvalid)
	in.Reason = "核实"
	in.Field = "SALARY"
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, in))
	require.Empty(t, f.saved)
}
