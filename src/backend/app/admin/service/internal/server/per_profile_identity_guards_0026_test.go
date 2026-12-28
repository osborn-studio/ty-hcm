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
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
)

// nextDay26 切至账套次日零点，避免次日中午超过本次直授的二十四小时有效期。
func (x *formal0037) nextDay26(t *testing.T, day string) {
	t.Helper()
	d, err := time.ParseInLocation(time.DateOnly, day, x.zone)
	require.NoError(t, err)
	next := d.AddDate(0, 0, 1)
	x.offset.Store(int64(time.Until(next)))
	require.Equal(t, next.Format(time.DateOnly), x.today0037())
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
	// 证件默认带合法类别、号码和未来有效期。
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
	guards := []struct {
		name string           // 子项名称
		run  func(*testing.T) // 子项执行
	}{{"PROOF", guardProof26}, {"DUPLICATE", guardDuplicate26}, {"EXPIRY", guardExpiry26},
		{"APPROVAL_EXPIRY", guardApprovalExpiry26}, {"SUBMITTER_REVOKED", guardSubmitterRevoked26},
		{"PENDING_CONFLICT", guardPendingConflict26}, {"OLD_VALUE_CHANGED", guardOldValueChanged26}}
	for _, g := range guards {
		t.Run(g.name, g.run)
	}
}

// guardProof26 缺证明或不支持的扩展名不能建立审批。
func guardProof26(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
	profileRule26(t, x)
	one := x.employ0037(t, formalApplicant0037{})
	for _, edit := range []object{{"proof": nil}, {"extension": "exe"}} {
		in := x.identityInputFor26(t, one.PersonID, "NAME", nil)
		applyEdits26(in, edit)
		x.reader.call(t, profilePath26+"identity", in, 400)
	}
}

// applyEdits26 以 nil 删除字段，其余覆盖原值。
func applyEdits26(in, edit object) {
	for k, v := range edit {
		if v == nil {
			delete(in, k)
			continue
		}
		in[k] = v
	}
}

// guardDuplicate26 他人已采用的证件号码不得再次提交。
func guardDuplicate26(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
	profileRule26(t, x)
	one := x.employ0037(t, formalApplicant0037{})
	x.employ0037(t, formalApplicant0037{})
	before := x.db.Client.HcmRevision.Query().CountX(x.ctx)
	in := x.identityInputFor26(t, one.PersonID, "ID", object{"value": document0037(2)})
	x.reader.call(t, profilePath26+"identity", in, 409)
	require.Equal(t, before, x.db.Client.HcmRevision.Query().CountX(x.ctx))
}

// guardExpiry26 过期证件无说明拒绝，有另核说明可批准采用。
func guardExpiry26(t *testing.T) {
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
}

// guardApprovalExpiry26 批准日跨过证件有效期且无另核凭据时拒绝采用。
func guardApprovalExpiry26(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
	profileRule26(t, x)
	one := x.employ0037(t, formalApplicant0037{})
	day := x.today0037()
	in := x.identityInputFor26(t, one.PersonID, "ID", object{"expiry": day})
	out := x.reader.call(t, profilePath26+"identity", in, 200)
	before := x.current26(t, one.PersonID, "ID")
	x.nextDay26(t, day)
	q := pendingAction(t, x.checker, approvalAction(out, "APPROVE"))
	x.checker.call(t, approvalPath+"change", q, 409)
	require.Equal(t, before.ID, x.current26(t, one.PersonID, "ID").ID)
}

// guardSubmitterRevoked26 原提交人撤权后原申请不得被批准。
func guardSubmitterRevoked26(t *testing.T) {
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
}

// guardPendingConflict26 同一人已有资料更正在办时再次提交返回冲突。
func guardPendingConflict26(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
	profileRule26(t, x)
	one := x.employ0037(t, formalApplicant0037{})
	first := x.identityInputFor26(t, one.PersonID, "NAME", object{"value": "合成更正姓名甲"})
	x.reader.call(t, profilePath26+"identity", first, 200)
	second := x.identityInputFor26(t, one.PersonID, "NAME", object{"value": "合成更正姓名乙"})
	x.reader.call(t, profilePath26+"identity", second, 409)
}

// guardOldValueChanged26 批准前现行版已变化时旧批准失效且不采用。
func guardOldValueChanged26(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
	profileRule26(t, x)
	one := x.employ0037(t, formalApplicant0037{})
	first := x.identityInputFor26(t, one.PersonID, "NAME", object{"value": "合成更正姓名甲"})
	outA := x.reader.call(t, profilePath26+"identity", first, 200)
	// 先撤回释放互斥，另一单据经独立审批正式换版。
	next := approvalConfirm(t, x.reader, approvalAction(outA, "WITHDRAW"))
	x.approveIdentity26(t, one.PersonID, "合成更正姓名乙")
	before := x.current26(t, one.PersonID, "NAME")
	require.Equal(t, "合成更正姓名乙", x.db.Client.HcmPerPerson.GetX(x.ctx, one.PersonID).DisplayName)
	// 旧稿仍保存原来的现值依据，批准不得覆盖后来采用的版本。
	sent := approvalConfirm(t, x.reader, approvalAction(next, "SUBMIT"))
	qA := pendingAction(t, x.checker, approvalAction(sent, "APPROVE"))
	x.checker.call(t, approvalPath+"change", qA, 409)
	require.Equal(t, before.ID, x.current26(t, one.PersonID, "NAME").ID)
}

// TestPER0026FormalIdentityRace 同一现值的两份独立姓名申请并发提交，只有一份能够占用并获批。
func TestPER0026FormalIdentityRace(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
	profileRule26(t, x)
	one := x.employ0037(t, formalApplicant0037{})
	before := x.current26(t, one.PersonID, "NAME")
	basis := x.basisProfile26(t, one.PersonID, "NAME")
	var inputs []object
	for _, name := range []string{"并发更正甲", "并发更正乙"} {
		inputs = append(inputs, identityInput26(t, identityCase26{field: "NAME", value: name}, basis))
	}
	// 同一屏障后并发请求；在办不改变当前姓名。
	srv := httptest.NewServer(x.reader.http)
	defer srv.Close()
	got := raceProfile26(srv, x.reader.token, inputs, "identity")
	statuses := []int{got[0].status, got[1].status}
	slices.Sort(statuses)
	require.Equal(t, []int{200, 409}, statuses)
	require.Equal(t, before.ID, x.current26(t, one.PersonID, "NAME").ID)
	verifyWinner26(t, x, raceWinner26(got).body, one.PersonID)
}

// verifyWinner26 正式批准唯一胜者，回读修订与冻结的批准人证据。
func verifyWinner26(t *testing.T, x *formal0037, out object, person int64) {
	require.Equal(t, "PENDING", out["state"])
	approveIdentityCase26(t, x, out)
	now := x.current26(t, person, "NAME")
	require.NotNil(t, now.RevisionID)
	require.Equal(t, fmt.Sprint(out["revisionId"]), fmt.Sprint(*now.RevisionID))
	require.Equal(t, 1, x.db.Client.HcmPerEvidence.Query().Where(ev.RevisionID(*now.RevisionID), ev.EventKey("PROFILE_APPROVER")).CountX(x.ctx))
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
	x := startFormalWith0037(t, formalOptions0037{Extend: profilePhoneCatalog26})
	profileRule26(t, x)
	perDirect(t, x.fixture, x.maker.User.UserID, "phone_edit")
	one := x.employ0037(t, formalApplicant0037{})
	x.employ0037(t, formalApplicant0037{Company: "co2", Existing: one.PersonID})
	day0 := x.today0037()
	// 业务日查询只返回姓名、手机和证件，不重复工资卡。
	old := currentItems26(t, x.readCurrent26(t, one.PersonID, day0, 200))
	require.Len(t, old, 3)
	_, hasCard := old["CARD"]
	require.False(t, hasCard)
	require.Equal(t, fmt.Sprint(x.current26(t, one.PersonID, "NAME").ID), old["NAME"]["profileId"])
	require.Equal(t, "***", old["PHONE"]["masked"])
	x.nextDay26(t, day0)
	// 次日改名后同日取最新版，回看前一日仍为旧版。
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

// raceProfile26 两个请求到同一屏障后并行发出并逐请求返回结果。
func raceProfile26(srv *httptest.Server, token string, inputs []object, operation string) []phoneResult26 {
	start, results := make(chan struct{}), make(chan phoneResult26, len(inputs))
	for _, in := range inputs {
		go func(q object) {
			<-start
			status, out := personnelPost(srv, token, profilePath26+operation, q)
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
	t.Run("SAME_REQUEST", phoneRaceSame26)
	t.Run("DIFFERENT_REQUEST", phoneRaceDifferent26)
}

// phoneRaceSetup26 准备同一员工两工作和手机号直改授权。
func phoneRaceSetup26(t *testing.T) (*formal0037, int64) {
	x := startFormalWith0037(t, formalOptions0037{Extend: phoneCatalog26})
	one := x.employ0037(t, formalApplicant0037{})
	x.employ0037(t, formalApplicant0037{Company: "co2", Existing: one.PersonID})
	perDirect(t, x.fixture, x.maker.User.UserID, "phone_edit")
	return x, one.PersonID
}

// phoneRaceSame26 同键并发两次均返回原回执且只落一次命令。
func phoneRaceSame26(t *testing.T) {
	x, person := phoneRaceSetup26(t)
	in := x.phoneInputs26(t, person, []string{"139-0000-9988"})[0]
	srv := httptest.NewServer(x.reader.http)
	defer srv.Close()
	got := raceProfile26(srv, x.reader.token, []object{in, maps.Clone(in)}, "phone")
	// 两次受理必须返回同一回执并只产生一个命令。
	require.Equal(t, 200, got[0].status)
	require.Equal(t, 200, got[1].status)
	require.Equal(t, got[0].body, got[1].body)
	require.Equal(t, 1, x.phoneCommandCount26())
}

// phoneRaceDifferent26 同旧版不同请求只允许一笔成功另一笔冲突。
func phoneRaceDifferent26(t *testing.T) {
	x, person := phoneRaceSetup26(t)
	old := x.current26(t, person, "PHONE")
	srv := httptest.NewServer(x.reader.http)
	defer srv.Close()
	got := raceProfile26(srv, x.reader.token, x.phoneInputs26(t, person, []string{"13900009988", "13800000077"}), "phone")
	// 胜者唯一，同旧版第二笔必须冲突。
	statuses := []int{got[0].status, got[1].status}
	slices.Sort(statuses)
	require.Equal(t, []int{200, 409}, statuses)
	winner := raceWinner26(got)
	require.Equal(t, "APPLIED", winner.body["state"])
	now := x.current26(t, person, "PHONE")
	require.Equal(t, old.Edition+1, now.Edition)
	require.Equal(t, fmt.Sprint(now.ID), winner.body["profileId"])
	require.Equal(t, 1, x.phoneCommandCount26())
}

// raceWinner26 取唯一成功的并发结果。
func raceWinner26(got []phoneResult26) phoneResult26 {
	for _, result := range got {
		if result.status == 200 {
			return result
		}
	}
	return phoneResult26{}
}
