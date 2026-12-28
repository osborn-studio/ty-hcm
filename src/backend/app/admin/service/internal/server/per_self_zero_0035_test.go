// 首次采用共用现值时，即使还没有照片，本单也必须能独立重认。
package server_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
)

// TestPER0035CutoffBeforeUploadHTTP 新稿和缺修订的历史稿在零上传截止后均可重登、重拍、声明。
func TestPER0035CutoffBeforeUploadHTTP(t *testing.T) {
	for _, kind := range []string{"NEW", "LEGACY"} {
		t.Run(kind, func(t *testing.T) {
			x := startFormal0037(t)
			first := x.employ0037(t, formalApplicant0037{})
			x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
			v, f := x.selfOpen0035(t, x.register0037(t))
			old := v.selfRead0037(t, f)
			v.checkFirstShare0035(t, kind)
			// 本单没有任何归件，最后工作的截止仍须使旧会话失效。
			x.db.Client.HcmPerEmployment.Intercept(endWork0035(first.ID))
			f.call(t, selfRead0037Path, object{"caseId": old["caseId"]}, 401)
			v.retake0035(t, x.relogin0035(t, v), old)
		})
	}
}

// checkFirstShare0035 旧数据只移除修订字段，保留当时真实取得的本单用途。
func (v *intake0035) checkFirstShare0035(t *testing.T, kind string) {
	var c data.FormContent
	require.NoError(t, json.Unmarshal(v.d.Form, &c))
	require.Empty(t, c.Originals.Files)
	require.Zero(t, c.Card.ID)
	count := v.db.Client.HcmPerRetention.Query().Where(u.CaseID(v.d.CaseID), u.ScopeKeyContains("/shared/"), u.State("OPEN")).CountX(v.ctx)
	require.Equal(t, 4, count)
	if kind == "NEW" {
		require.Equal(t, v.d.RevisionID, c.Revision)
		return
	}
	// 模拟历史办理稿，但不改动资料引用和授权。
	c.Revision = 0
	raw, err := json.Marshal(c)
	require.NoError(t, err)
	v.d = v.db.Client.HcmPerDocket.UpdateOne(v.d).SetForm(raw).AddVersion(1).SaveX(v.ctx)
}

// TestPER0035LegacyWrongUseHTTP 旧稿即使持有其他字段的真实密文，也不能据此补写修订。
func TestPER0035LegacyWrongUseHTTP(t *testing.T) {
	x := startFormal0037(t)
	first := x.employ0037(t, formalApplicant0037{})
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	v, f := x.selfOpen0035(t, x.register0037(t))
	old := v.selfRead0037(t, f)
	var c data.FormContent
	require.NoError(t, json.Unmarshal(v.d.Form, &c))
	// 模拟旧稿错配，没有给姓名新增任何对应的独立用途。
	c.Revision = 0
	c.Fields["name"] = c.Fields["phone"]
	raw, err := json.Marshal(c)
	require.NoError(t, err)
	row := v.db.Client.HcmPerDocket.UpdateOne(v.d).SetForm(raw).AddVersion(1).SaveX(v.ctx)
	f.call(t, selfRead0037Path, object{"caseId": old["caseId"]}, 409)
	v.refresh0037(t)
	require.Equal(t, row.Form, v.d.Form)
}
