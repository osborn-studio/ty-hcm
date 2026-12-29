// 员工详情失权检查只比对当前查看人的可见范围。
package server_test

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPERPage0005DailyAccess 校验详情和轮询同版，门店收权后旧定位仍能发现变化。
func TestPERPage0005DailyAccess(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: detailCatalog5})
	openFirst60(t, x)
	grant := perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	q, _ := detailRow5(t, x, "合成上级")
	full := x.reader.call(t, dailyPath61+"detail", q, 200)
	version := full["accessVersion"]
	require.NotEmpty(t, version)
	// 轮询无需发送姓名和筛选条件，也不能新增资料查看记录。
	probe := object{"key": q["key"], "snapshot": q["snapshot"], "accessOnly": true}
	before := x.db.Client.HcmPerViewLog.Query().CountX(x.ctx)
	require.Equal(t, object{"accessVersion": version}, x.reader.call(t, dailyPath61+"detail", probe, 200))
	x.checker.call(t, dailyPath61+"detail", probe, 403)
	x.checkAccessChange(t, probe, version)
	// 整个查看职责被撤销时，原账号也不能继续使用已打开的行。
	revokeEntry(t, x.fixture, x.maker.User.UserID, grant)
	x.reader.call(t, dailyPath61+"detail", probe, 403)
	require.Equal(t, before, x.db.Client.HcmPerViewLog.Query().CountX(x.ctx))
}

// checkAccessChange 变更设置、伪造定位均不能用旧版本继续展示。
func (x *formal0037) checkAccessChange(t *testing.T, probe object, version any) {
	t.Helper()
	m := matrixRecord12{4001, "INDEPENDENT", per.InitialFieldMatrix()}
	m.fields["handle"]["payGroup"] = "none"
	require.True(t, m.fields.Valid())
	m.saveFor(t, x.approvalEnv, x.person.Company)
	changed := x.reader.call(t, dailyPath61+"detail", probe, 200)
	require.Len(t, changed, 1)
	require.NotEmpty(t, changed["accessVersion"])
	require.NotEqual(t, version, changed["accessVersion"])
	// 独立门店下仍要感知公司新版本，不能把旧版当作继续查看的凭证。
	(matrixRecord12{0, "INDEPENDENT", per.InitialFieldMatrix()}).saveFor(t, x.approvalEnv, x.person.Company)
	latest := x.reader.call(t, dailyPath61+"detail", probe, 200)
	require.NotEqual(t, changed, latest)
	probe = object{"accessOnly": true, "snapshot": "forged", "key": probe["key"]}
	x.reader.call(t, dailyPath61+"detail", probe, 403)
}

// TestPERPage0005PendingAccess 待入职不读取姓名原件，办理到岗后旧单据行失效。
func TestPERPage0005PendingAccess(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: dailyCatalog61})
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	v, ap := x.approve0037(t, x.register0037(t))
	p := checkDaily61(t, x, "PENDING", 1)
	row := p["items"].([]any)[0].(object)
	q := object{"day": x.day, "tab": "PENDING", "key": row["key"], "snapshot": p["snapshot"]}
	full := x.reader.call(t, dailyPath61+"detail", q, 200)
	require.NotEmpty(t, full["accessVersion"])
	// 轮询不接受已转为正式工作的原申请继续显示。
	q["accessOnly"] = true
	require.Equal(t, object{"accessVersion": full["accessVersion"]}, x.reader.call(t, dailyPath61+"detail", q, 200))
	x.arrive0037(t, v, ap)
	x.reader.call(t, dailyPath61+"detail", q, 403)
}
