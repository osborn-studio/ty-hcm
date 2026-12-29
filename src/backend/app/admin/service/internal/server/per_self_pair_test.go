// 本人只提交改动项，复聘已带入的整卡和证件不能要求再次填写另一项。
package server_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPERSelfPairRehire 按本人真实掩码改号、改行，核实原件比较换代及整卡引用。
func TestPERSelfPairRehire(t *testing.T) {
	a, _ := confirmedRehire51(t)
	a.grant52(t, a.maker.User.UserID, "roster")
	a.prepareApplicant0037(t, formalApplicant0037{Existing: a.job.PersonID, Entry: a.today0037()})
	v, f := a.selfOpen0035(t, a.register0037(t))
	before := v.selfRead0037(t, f)["values"].(object)
	require.NotEmpty(t, before["bank.name"])
	v.retake51(t, f)
	// 同时修改手机号和卡号时未填写的开户行仍取原值。
	first := map[string]string{"phone": "+8613900000002", "bank.number": "0000123499990001"}
	v.changeCardPair(t, f, first, "bank.name")
	v.changeCardPair(t, f, map[string]string{"bank.name": "合成新银行"}, "bank.number")
	final := v.selfRead0037(t, f)
	require.Equal(t, first["phone"], final["values"].(object)["phone"])
	v.selfDeclare0037(t, f, final)
}

// changeCardPair 同一张照片仍需重新核对整卡，未改项不计为本人主动改动。
func (v *intake0035) changeCardPair(t *testing.T, f *fixture, changes map[string]string, retained string) {
	t.Helper()
	old := v.selfRead0037(t, f)["values"].(object)
	var before, after data.FormContent
	require.NoError(t, json.Unmarshal(v.d.Form, &before))
	v.selfSave0037(t, f, changes)
	got := v.selfRead0037(t, f)["values"].(object)
	require.NoError(t, json.Unmarshal(v.d.Form, &after))
	require.Equal(t, old[retained], got[retained])
	for key, value := range changes {
		require.Equal(t, value, got[key])
	}
	// 整卡仍共用一份新密文，两项识别结果不得复用。
	require.Equal(t, after.Fields["bank.name"].Ref, after.Fields["bank.number"].Ref)
	require.NotEqual(t, before.Fields[retained].Ref, after.Fields[retained].Ref)
	require.Equal(t, before.Fields[retained].ChangedEdition(), after.Fields[retained].ChangedEdition())
	for _, field := range []per.PhotoField{per.CardBank, per.CardNumber} {
		require.Greater(t, after.Comparisons[field].Generation, before.Comparisons[field].Generation)
	}
}

// TestPERSelfPairInitial 初填无配对值时拒绝单项，已有证件类型后允许只改号码。
func TestPERSelfPairInitial(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	v, f := x.selfOpen0035(t, x.register0037(t))
	values := x.person.details0037()
	for _, key := range []string{"bank.name", "bank.number", "identity.kind", "identity.number"} {
		body := v.selfBody0037(t, map[string]string{key: values[key]})
		require.Equal(t, "PER_INVALID", f.call(t, "my-entry/save", body, 400)["reason"])
	}
	// 显式提交未改动项仍按旧契约拒绝。
	v.selfSave0037(t, f, values)
	number := document0037(9)
	body := v.selfBody0037(t, map[string]string{"identity.kind": values["identity.kind"], "identity.number": number})
	f.call(t, "my-entry/save", body, 409)
	v.selfSave0037(t, f, map[string]string{"identity.number": number})
	got := v.selfRead0037(t, f)["values"].(object)
	require.Equal(t, number, got["identity.number"])
	require.Equal(t, values["identity.kind"], got["identity.kind"])
}
