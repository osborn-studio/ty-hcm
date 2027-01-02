// 当面激活沿用用户目录的范围：看不到的待激活账号不能查状态，也不能领凭据。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// organizationItem 在原业务目录后面加一项组织查看，门店沿用原目录。
func organizationItem(items []object) []object {
	return append(items, object{"id": "org.read", "name": "组织查看", "resource": "organization", "action": "read", "objects": items[0]["objects"]})
}

// grantOrganization 把一店的组织查看授予指定账号。
func grantOrganization(t *testing.T, f *fixture, id any) {
	t.Helper()
	q := directRequest(t, f, id, "GRANT")
	q["itemId"] = "org.read"
	grantDocument(t, directApproval(t, f, q))
	directCommit(t, f, q)
}

// TestUserScopeActivation 没有门店授权的用户管理人查不到也领不了凭据，获准门店后按入职单的门店才能办理。
func TestUserScopeActivation(t *testing.T) {
	x := startFormal0037(t)
	joiner := pendingScoped24(t, x, "scopedjoin")
	mgr := bareManager24(t, x, true, "m2")
	search := "users?all=true&keyword=scopedjoin"
	require.Empty(t, mgr.fixture.call(t, search, nil, 200)["items"])
	// 与根本不存在的账号答复完全相同。
	for _, path := range []string{activationIssuePath, activationResultPath} {
		code, got := activationRaw24(mgr.fixture, path, object{"userId": joiner, "requestId": rand.Text()})
		other, want := activationRaw24(mgr.fixture, path, object{"userId": 999999, "requestId": rand.Text()})
		require.Equal(t, []any{403, other, want["reason"], want["message"]}, []any{code, code, got["reason"], got["message"]}, path)
	}
	// 入职单就在一店，获准一店以后能按登录名找到并发放。
	grantOrganization(t, x.fixture, mgr.userID)
	require.Len(t, mgr.fixture.call(t, search, nil, 200)["items"], 1)
	no, _ := issue24(t, mgr.fixture, joiner, rand.Text())
	require.Equal(t, no, mgr.fixture.call(t, activationResultPath, object{"userId": joiner}, 200)["issueNo"])
	// 系统管理员不受门店限制。
	require.Equal(t, no, fmt.Sprint(x.call(t, activationResultPath, object{"userId": joiner}, 200)["issueNo"]))
}
