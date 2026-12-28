// 现行资料查询按当前会话逐项核权，无有效授权不得回传任何资料项。
package server_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// profilePhoneCatalog26 同时准备身份更正和手机号修改两项正式目录。
func profilePhoneCatalog26(rows []object) []object {
	return phoneCatalog26(profileCatalog26(rows))
}

// TestPER0026FormalCurrentPermissions 仅返回当前账号有权查看的资料项，无权限账号直接拒绝。
func TestPER0026FormalCurrentPermissions(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: profilePhoneCatalog26})
	profileRule26(t, x)
	one := x.employ0037(t, formalApplicant0037{})
	day := x.today0037()
	// 只有身份更正权的账号看不到手机号，但仍能看到姓名和证件。
	got := currentItems26(t, x.readCurrent26(t, one.PersonID, day, 200))
	require.Contains(t, got, "NAME")
	require.Contains(t, got, "ID")
	require.NotContains(t, got, "PHONE")
	// 审批人必须另获在职读取资格，仍不得取得未授权的手机号。
	perDirect(t, x.fixture, x.account, "identity_edit")
	checker := currentItems26(t, x.checker.call(t, profilePath26+"current", object{"personId": fmt.Sprint(one.PersonID), "date": day}, 200))
	require.Contains(t, checker, "NAME")
	require.Contains(t, checker, "ID")
	require.NotContains(t, checker, "PHONE")
	// 只有登录和选账、没有任何资料授权的账号必须被直接拒绝。
	plain := x.approvalAgent(t)
	plain.call(t, profilePath26+"current", object{"personId": fmt.Sprint(one.PersonID), "date": day}, 403)
}

// TestPER0026FormalCurrentStage 未有真实待审单时，审批字段不能当作在职查看资格。
func TestPER0026FormalCurrentStage(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: profilePhoneCatalog26})
	_, grant := profileRuleGrant26(t, x)
	phone := perDirect(t, x.fixture, x.maker.User.UserID, "phone_edit")
	one := x.employ0037(t, formalApplicant0037{})
	day := x.today0037()
	x.checker.call(t, profilePath26+"current", object{"personId": fmt.Sprint(one.PersonID), "date": day}, 403)
	before := currentItems26(t, x.readCurrent26(t, one.PersonID, day, 200))
	require.Len(t, before, 3)
	// 撤权后同一账号保留手机权限，禁止继续取得姓名与证件版本。
	revokeGrant26(t, x, grant)
	after := currentItems26(t, x.readCurrent26(t, one.PersonID, day, 200))
	require.Len(t, after, 1)
	require.Contains(t, after, "PHONE")
	revokeGrant26(t, x, phone)
	x.readCurrent26(t, one.PersonID, day, 403)
}
