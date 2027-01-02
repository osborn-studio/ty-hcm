package server_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0071HandleRaw 经办核验时看全卡号，名册详情默认遮住，点「查看」才有现值。
func TestPER0071HandleRaw(t *testing.T) {
	e := roleBase63(t)
	entry := e.x.reader.call(t, verifyPath+"read", object{"caseId": e.caseID, "purpose": "VERIFY"}, 200)
	desk := e2eDesk(t, e.x.reader, "mine", e.caseID)
	e2eSubmitAndApprove(t, &e)
	finishRole63(t, &e)
	list, detail := dailyRaw63(t, &e, e.x.reader)
	require.Contains(t, raw63(t, entry), e.x.person.Card)
	require.NotContains(t, raw63(t, detail), e.x.person.Card)
	target := dailyTarget63(t, &e)
	target["search"] = "端到端新人"
	require.Equal(t, e.x.person.Card, e.x.revealMask16(t, target, "bank.number"))
	rawForbidden63(t, map[string]object{"entry": entry, "desk": desk, "list": list, "detail": detail}, "OTHER_PERSON")
}

// TestPER0071ApprovalRaw 审批人只见当版证件和核验状态，不见银行卡原文。
func TestPER0071ApprovalRaw(t *testing.T) {
	e := roleBase63(t)
	own := e2eDesk(t, e.x.reader, "mine", e.caseID)
	sent := approvalConfirm(t, e.x.reader, approvalAction(own, "SUBMIT"))
	entry := e.x.checker.call(t, verifyPath+"read", object{"caseId": e.caseID, "purpose": "APPROVAL"}, 200)
	desk := e2eDesk(t, e.x.checker, "pending", e.caseID)
	e.approved = e.approveEntry(t, e.x.checker)
	finishRole63(t, &e)
	list := e.x.checker.call(t, dailyPath61+"list", object{"day": e.x.day, "tab": "ACTIVE"}, 403)
	detail := e.x.checker.call(t, dailyPath61+"detail", dailyTarget63(t, &e), 403)
	rawForbidden63(t, map[string]object{"entry": entry, "desk": desk, "list": list, "detail": detail}, "bank.number", "bank.photo", e.x.person.Card)
	require.Empty(t, entry["values"])
	require.Equal(t, "PENDING", sent["state"])
}

// TestPER0071ArrivalRaw 到岗人只读查验依据，结束后的员工名册和详情不可借入。
func TestPER0071ArrivalRaw(t *testing.T) {
	e := roleBase63(t)
	f := e.x.approvalAgent(t, "execute", "entry")
	e2eSubmitAndApprove(t, &e)
	entry := f.call(t, arrivalPath42+"detail", object{"caseId": e.caseID}, 200)
	checkArrivalPage(t, &e, f)
	desk := f.call(t, approvalPath+"desk", object{"tab": "pending"}, 200)
	finishRole63(t, &e)
	f.call(t, verifyPath+"read", object{"caseId": e.caseID, "purpose": "ARRIVAL"}, 403)
	list := f.call(t, dailyPath61+"list", object{"day": e.x.day, "tab": "ACTIVE"}, 403)
	detail := f.call(t, dailyPath61+"detail", dailyTarget63(t, &e), 403)
	rawForbidden63(t, map[string]object{"entry": entry, "desk": desk, "list": list, "detail": detail}, "bank.number", "bank.photo", "salary", e.x.person.Card)
}

// TestPER0071StoreRaw 门店负责人在本店名册不见证件工资，原单和待办不夹带原文。
func TestPER0071StoreRaw(t *testing.T) {
	e := roleBase63(t)
	e2eSubmitAndApprove(t, &e)
	finishRole63(t, &e)
	f := e.x.approvalAgent(t, "storeView")
	entry := f.call(t, arrivalPath42+"detail", object{"caseId": e.caseID}, 403)
	desk := f.call(t, approvalPath+"desk", object{"tab": "pending"}, 200)
	list, detail := dailyRaw63(t, &e, f)
	rawForbidden63(t, map[string]object{"entry": entry, "desk": desk, "list": list, "detail": detail},
		"identity.number", "identity.photo", "bank.number", "bank.photo", "salary", "exitReason", e.x.person.Identity, e.x.person.Card)
}

// TestPER0071SelfRaw 本人只读自己的入职和现值，通用名册保持拒绝。
func TestPER0071SelfRaw(t *testing.T) {
	e := roleBase63(t)
	f := e2eGuest(e.x.fixture)
	f.token = e.token
	entry := e.selfView(t, f)
	desk := f.call(t, "enterprise-personnel-entry/list", object{"page": 1, "pageSize": 20}, 200)
	e2eSubmitAndApprove(t, &e)
	finishRole63(t, &e)
	detail := e.selfView(t, f)
	list := f.call(t, dailyPath61+"list", object{"day": e.x.day, "tab": "ACTIVE"}, 401)
	require.Contains(t, raw63(t, entry), e.x.person.Card)
	require.Equal(t, "COMPLETED", detail["stage"])
	require.Empty(t, detail["values"])
	require.Empty(t, detail["actions"])
	rawForbidden63(t, map[string]object{"entry": entry, "desk": desk, "list": list, "detail": detail}, "OTHER_PERSON")
}

// roleBase63 完成本人填写和经办核验，角色分别在各自阶段读取。
func roleBase63(t *testing.T) e2eCase {
	t.Helper()
	e := startArrivalPhoto63(t)
	e2eFillSelf(t, &e)
	e2eVerifyOriginals(t, &e)
	e2eNameReview(t, &e)
	perDirect(t, e.x.fixture, float64(e.x.maker.User.UserID), "handle")
	return e
}

// finishRole63 完成报到、亲验和正式入职，名册按实际生效日回读。
func finishRole63(t *testing.T, e *e2eCase) {
	t.Helper()
	e2eReschedule(t, e)
	e2eReportAndInspect(t, e)
	e2eDispatch(t, e)
}

// dailyRaw63 保留名册列表与详情的原始响应。
func dailyRaw63(t *testing.T, e *e2eCase, f *fixture) (object, object) {
	t.Helper()
	q := object{"day": e.x.day, "tab": "ACTIVE", "search": "端到端新人"}
	list := f.call(t, dailyPath61+"list", q, 200)
	row := list["items"].([]any)[0].(object)
	q["snapshot"], q["key"] = list["snapshot"], row["key"]
	detail := f.call(t, dailyPath61+"detail", q, 200)
	return list, detail
}

// dailyTarget63 由有权经办取得合法快照定位，供拒绝场景使用。
func dailyTarget63(t *testing.T, e *e2eCase) object {
	t.Helper()
	q := object{"day": e.x.day, "tab": "ACTIVE", "search": "端到端新人"}
	page := e.x.reader.call(t, dailyPath61+"list", q, 200)
	row := page["items"].([]any)[0].(object)
	return object{"day": e.x.day, "tab": "ACTIVE", "snapshot": page["snapshot"], "key": row["key"]}
}

// raw63 序列化完整响应，字段名和实际原文都纳入检查。
func raw63(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return string(raw)
}

// rawForbidden63 四页原始响应不得出现越权字段或合成敏感原文。
func rawForbidden63(t *testing.T, pages map[string]object, denied ...string) {
	t.Helper()
	for name, page := range pages {
		raw := raw63(t, page)
		for _, part := range denied {
			require.NotContains(t, raw, part, name)
		}
	}
}

// checkArrivalPage 到岗人从本人待办取查验字段和证件定位，不能借核验目的读取卡号。
func checkArrivalPage(t *testing.T, e *e2eCase, f *fixture) {
	q := object{"caseId": e.caseID, "purpose": "ARRIVAL"}
	e.x.checker.call(t, verifyPath+"read", q, 403)
	page := f.call(t, verifyPath+"read", q, 200)
	values := page["values"].(object)
	// 个人资料只允许四项，原件只能是证件。
	require.Len(t, values, 4)
	require.Equal(t, e.x.person.Identity, values["identity.number"])
	require.Len(t, page["originals"], 1)
	require.Equal(t, e.photos["ID_BOTH"].id, taskFile36(t, page, false)["assetId"])
	// 到岗确认人不接收核验明细、薪资和银行资料。
	for _, field := range []string{"store", "position", "date", "relation"} {
		require.NotEmpty(t, page["arrangement"].(object)[field])
	}
	rawForbidden63(t, map[string]object{"查验": page}, "bank.", "salary", "payGroup", "recognizedValues", e.x.person.Card)
}
