// 姓名证件正式入口的证明、查重、期限、回避、授权与业务日查询回归。
package server_test

import (
	"crypto/rand"
	"fmt"
	"maps"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
)

// nextDay26 返回本地业务日的次日日期文本。
func nextDay26(t *testing.T, day string) string {
	t.Helper()
	d, err := time.Parse(time.DateOnly, day)
	require.NoError(t, err)
	return d.AddDate(0, 0, 1).Format(time.DateOnly)
}

// basisProfile26 用正式预取取得人员和字段的范围摘要。
func (x *formal0037) basisProfile26(t *testing.T, person int64, field string) object {
	t.Helper()
	return x.reader.call(t, profilePath26+"basis", object{"personId": fmt.Sprint(person), "field": field}, 200)
}

// identityInputFor26 按字段生成一次正式提交并允许覆盖指定字段。
func (x *formal0037) identityInputFor26(t *testing.T, person int64, field string, overrides object) object {
	t.Helper()
	basis := x.basisProfile26(t, person, field)
	tc := identityCase26{field: field, value: "合成更正姓名"}
	if field == "ID" {
		tc.kind, tc.value = "CN_ID", document0037(90)
	}
	in := identityInput26(t, tc, basis)
	for k, v := range overrides {
		if v == nil {
			delete(in, k)
			continue
		}
		in[k] = v
	}
	return in
}

// approveIdentity26 走预览和独立审批，返回最新人员版本。
func (x *formal0037) approveIdentity26(t *testing.T, person int64, value string) {
	t.Helper()
	in := x.identityInputFor26(t, person, "NAME", object{"value": value})
	out := x.reader.call(t, profilePath26+"identity", in, 200)
	approved := approvalConfirm(t, x.checker, approvalAction(out, "APPROVE"))
	require.Equal(t, "APPROVED", approved["state"])
}

// revokeGrant26 撤回收回经办原直授，验证批准时重新核权。
func revokeGrant26(t *testing.T, x *formal0037, grant object) {
	t.Helper()
	revoke := directRequest(t, x.fixture, x.maker.User.UserID, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = grant["id"], grant["version"]
	directCommit(t, x.fixture, revoke)
}

// TestPER0026FormalIdentityGuards 证明、查重、期限、授权和旧值任一不符均不得采用。
func TestPER0026FormalIdentityGuards(t *testing.T) {
	t.Run("PROOF", func(t *testing.T) {
		x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
		profileRule26(t, x)
		one := x.employ0037(t, formalApplicant0037{})
		for _, edit := range []object{{"proof": nil}, {"extension": "exe"}} {
			in := x.identityInputFor26(t, one.PersonID, "NAME", nil)
			for k, v := range edit {
				if v == nil {
					delete(in, k)
					continue
				}
				in[k] = v
			}
			x.reader.call(t, profilePath26+"identity", in, 400)
		}
	})
	t.Run("DUPLICATE", func(t *testing.T) {
		x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
		profileRule26(t, x)
		one := x.employ0037(t, formalApplicant0037{})
		x.employ0037(t, formalApplicant0037{})
		before := x.db.Client.HcmRevision.Query().CountX(x.ctx)
		in := x.identityInputFor26(t, one.PersonID, "ID", object{"value": document0037(2)})
		x.reader.call(t, profilePath26+"identity", in, 409)
		require.Equal(t, before, x.db.Client.HcmRevision.Query().CountX(x.ctx))
	})
	t.Run("EXPIRY", func(t *testing.T) {
		x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
		profileRule26(t, x)
		one := x.employ0037(t, formalApplicant0037{})
		bad := x.identityInputFor26(t, one.PersonID, "ID", object{"expiry": "2020-01-01"})
		x.reader.call(t, profilePath26+"identity", bad, 400)
		ok := x.identityInputFor26(t, one.PersonID, "ID", object{"expiry": "2020-01-01", "expiryNote": "已补办新证"})
		out := x.reader.call(t, profilePath26+"identity", ok, 200)
		require.Equal(t, "PENDING", out["state"])
		approved := approvalConfirm(t, x.checker, approvalAction(out, "APPROVE"))
		require.Equal(t, "APPROVED", approved["state"])
	})
	t.Run("APPROVAL_EXPIRY", func(t *testing.T) {
		x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
		profileRule26(t, x)
		one := x.employ0037(t, formalApplicant0037{})
		day := x.today0037()
		in := x.identityInputFor26(t, one.PersonID, "ID", object{"expiry": day})
		out := x.reader.call(t, profilePath26+"identity", in, 200)
		before := x.current26(t, one.PersonID, "ID")
		x.choose0037(t, nextDay26(t, day))
		q := pendingAction(t, x.checker, approvalAction(out, "APPROVE"))
		x.checker.call(t, approvalPath+"change", q, 409)
		require.Equal(t, before.ID, x.current26(t, one.PersonID, "ID").ID)
	})
	t.Run("SUBMITTER_REVOKED", func(t *testing.T) {
		x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
		_, grant := profileRuleGrant26(t, x)
		one := x.employ0037(t, formalApplicant0037{})
		in := x.identityInputFor26(t, one.PersonID, "NAME", nil)
		out := x.reader.call(t, profilePath26+"identity", in, 200)
		q := pendingAction(t, x.checker, approvalAction(out, "APPROVE"))
		before := x.current26(t, one.PersonID, "NAME")
		revokeGrant26(t, x, grant)
		x.checker.call(t, approvalPath+"change", q, 409)
		require.Equal(t, before.ID, x.current26(t, one.PersonID, "NAME").ID)
	})
	t.Run("PENDING_CONFLICT", func(t *testing.T) {
		x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
		profileRule26(t, x)
		one := x.employ0037(t, formalApplicant0037{})
		first := x.identityInputFor26(t, one.PersonID, "NAME", object{"value": "合成更正姓名甲"})
		x.reader.call(t, profilePath26+"identity", first, 200)
		second := x.identityInputFor26(t, one.PersonID, "NAME", object{"value": "合成更正姓名乙"})
		x.reader.call(t, profilePath26+"identity", second, 409)
	})
	t.Run("OLD_VALUE_CHANGED", func(t *testing.T) {
		x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
		profileRule26(t, x)
		one := x.employ0037(t, formalApplicant0037{})
		first := x.identityInputFor26(t, one.PersonID, "NAME", object{"value": "合成更正姓名甲"})
		outA := x.reader.call(t, profilePath26+"identity", first, 200)
		qA := pendingAction(t, x.checker, approvalAction(outA, "APPROVE"))
		before := x.current26(t, one.PersonID, "NAME")
		// 模拟批准前另一办理已更新同一现行版，批准必须发现旧版不一致。
		require.NoError(t, x.db.Client.HcmPerProfile.UpdateOne(before).AddVersion(1).Exec(x.ctx))
		x.checker.call(t, approvalPath+"change", qA, 409)
		require.Equal(t, before.ID, x.current26(t, one.PersonID, "NAME").ID)
	})
}

// currentItems26 从正式回执取出资料项并按字段索引。
func currentItems26(t *testing.T, out object) map[string]object {
	t.Helper()
	raw, ok := out["items"].([]any)
	require.True(t, ok)
	rows := map[string]object{}
	for _, item := range raw {
		row := item.(object)
		rows[row["field"].(string)] = row
	}
	return rows
}

// readCurrent26 按人员与业务日调用正式现行资料查询。
func (x *formal0037) readCurrent26(t *testing.T, person int64, day string, want int) object {
	t.Helper()
	return x.reader.call(t, profilePath26+"current", object{"personId": fmt.Sprint(person), "date": day}, want)
}

// TestPER0026FormalCurrent 按业务日返回现行资料版本，同日多版取最新且工资卡不重复查询。
func TestPER0026FormalCurrent(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
	profileRule26(t, x)
	one := x.employ0037(t, formalApplicant0037{})
	x.employ0037(t, formalApplicant0037{Company: "co2", Existing: one.PersonID})
	day0 := x.today0037()
	old := currentItems26(t, x.readCurrent26(t, one.PersonID, day0, 200))
	require.Len(t, old, 3)
	_, hasCard := old["CARD"]
	require.False(t, hasCard)
	require.Equal(t, fmt.Sprint(x.current26(t, one.PersonID, "NAME").ID), old["NAME"]["profileId"])
	require.Equal(t, "***", old["PHONE"]["masked"])
	x.choose0037(t, nextDay26(t, day0))
	day1 := x.today0037()
	x.approveIdentity26(t, one.PersonID, "合成更正姓名丙")
	nowItems := currentItems26(t, x.readCurrent26(t, one.PersonID, day1, 200))
	require.Equal(t, "2", nowItems["NAME"]["edition"])
	require.Equal(t, old["NAME"]["profileId"], currentItems26(t, x.readCurrent26(t, one.PersonID, day0, 200))["NAME"]["profileId"])
	x.readCurrent26(t, one.PersonID, "bad-date", 400)
}

// phoneResult26 保存单个并发请求的状态与解析后的回执。
type phoneResult26 struct {
	status int    // HTTP 状态码
	body   object // 业务回执
}

// racePhone26 两个请求到同一屏障后并行发出并逐请求返回结果。
func racePhone26(srv *httptest.Server, token string, inputs []object) []phoneResult26 {
	start, results := make(chan struct{}), make(chan phoneResult26, len(inputs))
	for _, in := range inputs {
		go func(q object) {
			<-start
			status, out := personnelPost(srv, token, profilePath26+"phone", q)
			results <- phoneResult26{status: status, body: out}
		}(in)
	}
	close(start)
	out := make([]phoneResult26, 0, len(inputs))
	for range inputs {
		out = append(out, <-results)
	}
	return out
}

// phoneCommandCount26 统计真实落库的手机号更正命令数。
func (x *formal0037) phoneCommandCount26() int {
	return x.db.Client.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_PHONE_EDIT")).CountX(x.ctx)
}

// phoneInputs26 生成共用同一预取范围的两份请求。
func (x *formal0037) phoneInputs26(t *testing.T, person int64, phones []string) []object {
	t.Helper()
	basis := x.basisProfile26(t, person, "PHONE")["basis"]
	out := make([]object, 0, len(phones))
	for i, phone := range phones {
		out = append(out, object{"personId": fmt.Sprint(person), "requestId": rand.Text(), "basis": basis, "region": "86",
			"phone": phone, "reason": fmt.Sprintf("并发核实%d", i+1)})
	}
	return out
}

// TestPER0026FormalPhoneRace 手机号同键并发幂等、不同号码同旧版只允许一次采用。
func TestPER0026FormalPhoneRace(t *testing.T) {
	t.Run("SAME_REQUEST", func(t *testing.T) {
		x := startFormalWith0037(t, formalOptions0037{Extend: phoneCatalog26})
		one := x.employ0037(t, formalApplicant0037{})
		x.employ0037(t, formalApplicant0037{Company: "co2", Existing: one.PersonID})
		perDirect(t, x.fixture, x.maker.User.UserID, "phone_edit")
		in := x.phoneInputs26(t, one.PersonID, []string{"139-0000-9988"})[0]
		srv := httptest.NewServer(x.reader.http)
		defer srv.Close()
		got := racePhone26(srv, x.reader.token, []object{in, maps.Clone(in)})
		require.Equal(t, 200, got[0].status)
		require.Equal(t, 200, got[1].status)
		require.Equal(t, got[0].body, got[1].body)
		require.Equal(t, 1, x.phoneCommandCount26())
	})
	t.Run("DIFFERENT_REQUEST", func(t *testing.T) {
		x := startFormalWith0037(t, formalOptions0037{Extend: phoneCatalog26})
		one := x.employ0037(t, formalApplicant0037{})
		x.employ0037(t, formalApplicant0037{Company: "co2", Existing: one.PersonID})
		perDirect(t, x.fixture, x.maker.User.UserID, "phone_edit")
		old := x.current26(t, one.PersonID, "PHONE")
		srv := httptest.NewServer(x.reader.http)
		defer srv.Close()
		got := racePhone26(srv, x.reader.token, x.phoneInputs26(t, one.PersonID, []string{"13900009988", "13800000077"}))
		statuses := []int{got[0].status, got[1].status}
		slices.Sort(statuses)
		require.Equal(t, []int{200, 409}, statuses)
		var winner phoneResult26
		for _, result := range got {
			if result.status == 200 {
				winner = result
			}
		}
		require.Equal(t, "APPLIED", winner.body["state"])
		now := x.current26(t, one.PersonID, "PHONE")
		require.Equal(t, old.Edition+1, now.Edition)
		require.Equal(t, fmt.Sprint(now.ID), winner.body["profileId"])
		require.Equal(t, 1, x.phoneCommandCount26())
	})
}
