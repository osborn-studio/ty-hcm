// P66、P84 覆盖四类资料的本人回避及全范围独立授权。
package service

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
)

// TestPER0027OwnCard 请求人即员工、员工的另一账号或代表员工时都不能改卡。
func TestPER0027OwnCard(t *testing.T) {
	b := CardBasis{Scope: scope27("requestCard"), Name: "合成姓名", Photo: 31, Edition: 1}
	in := CardChange{Bank: "合成行", Number: "0012345678901234", Holder: b.Name, Reason: "换卡", Photo: b.Photo, Edition: b.Edition}
	_, err := b.normalize(in)
	require.NoError(t, err)
	for _, key := range []string{"employee", "old-employee"} {
		self := b
		self.Scope.Submitter.Actor = key
		_, err = self.normalize(in)
		require.ErrorIs(t, err, roles.ErrForbidden)
		// 被代理人有两家公司完整范围，也不能代自己发起。
		proxy := b
		proxy.Scope.Submitter.Principal = key
		proxy.Scope.Submitter.PrincipalWorks = b.Scope.Works
		proxy.Scope.Submitter.Delegation = per.ProfileDelegation{ID: 11, Member: 12, Binding: 13, Epoch: 1, Authority: "all"}
		_, err = proxy.normalize(in)
		require.ErrorIs(t, err, roles.ErrForbidden)
	}
}

// scope27 每条核准来源必须独立覆盖两份实际工作，按本人及同根别名回避。
func scope27(action string) ProfileContext {
	jobs := []int64{17, 19}
	g := per.ProfileGrant{Actor: "handler", Binding: 16, Member: 15, Epoch: 1, Authority: "full", Action: action, Works: jobs}
	return ProfileContext{Tenant: 1, Book: 2, Revision: 3, Subject: "employee", Aliases: map[string]string{"old-employee": "employee"}, Works: jobs, Submitter: g, Basis: "jobs", Profile: "version"}
}

// TestPER0027EachGrant 每个动作都需完整来源，之前拥有权限不构成本次授予。
func TestPER0027EachGrant(t *testing.T) {
	for _, action := range []string{"changePhone", "requestName", "requestIdentity", "requestCard"} {
		t.Run(action, func(t *testing.T) {
			k := scope27(action)
			require.True(t, k.allows(action))
			for _, work := range k.Works {
				partial := k
				partial.Submitter.Works = []int64{work}
				require.False(t, partial.allows(action))
				partial.Submitter.PrincipalWorks = k.Works
				partial.Submitter.Principal = "all"
				require.False(t, partial.allows(action))
			}
			// 失去本次授权后再次请求不再有权。
			k.Submitter.Authority = ""
			require.False(t, k.allows(action))
		})
	}
}
