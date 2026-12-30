// 待补证必须由原单经办核实并重新派发，拒绝用说明直接通过。
package server_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
)

const supplementNote28 = "请补交本人的新证件并核实工号沿革"
const supplementBasis28 = "已向登记部门核实工号沿革与本人证件"

// TestPER0028NameSupplementHTTP 更正本人未交新证件时可以退给现任经办，补件后需重新逐项核对。
func TestPER0028NameSupplementHTTP(t *testing.T) {
	x := startProfileNameFormal26(t)
	job := x.employ0037(t, formalApplicant0037{})
	old := x.db.Client.HcmPerEmployment.Query().Where(e.PersonIDNEQ(job.PersonID)).OnlyX(x.ctx)
	oldArchive28(t, x, old)
	out := x.reader.call(t, profilePath26+"identity", x.identityInputFor26(t, job.PersonID, "NAME", object{"value": "合成上级"}), 200)
	profileNameHTTP26(x)
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Len(t, page.Items, 1)
	task := page.Items[0]
	require.True(t, nameTask28(t, x.checker, task.ReviewId).DocumentRequired)
	q := returnForProof28(t, x, task, out)
	x.reader.call(t, approvalPath+"preview", q, 409)
	q["nameDocument"] = object{"content": draftImage(t), "category": "ID_BOTH", "extension": "png"}
	approvalConfirm(t, x.reader, q)
	// 重派不能借用旧案的已读凭据。
	next := checkSupplement28(t, x, task)
	verifyEntryArchive28(t, x, next)
	require.Equal(t, "APPROVED", approvalConfirm(t, x.checker, approvalAction(out, "APPROVE"))["state"])
}

// returnForProof28 按当前行写待补证，经办只能查本单说明，核对人不能查看经办视图。
func returnForProof28(t *testing.T, x *formal0037, task *api.NameTask, out object) object {
	in := rosterOpinion60(task)
	in["verdict"], in["reason"] = "SUPPLEMENT", supplementNote28
	res := x.checker.call(t, "enterprise-personnel/names/decide", in, 200)["task"].(map[string]any)
	require.Equal(t, "RETURNED", res["state"])
	require.Equal(t, "SUPPLEMENT", res["verdict"])
	require.NotNil(t, x.db.Client.HcmPerReview.GetX(x.ctx, task.ReviewId).ProofID)
	query := object{"supplementCaseId": fmt.Sprint(task.CaseId)}
	x.checker.call(t, "enterprise-personnel/names/tasks", query, 403)
	items := x.reader.call(t, "enterprise-personnel/names/tasks", query, 200)["items"].([]any)
	require.Len(t, items, 1)
	row := items[0].(map[string]any)
	require.Equal(t, supplementNote28, row["supplementReason"])
	require.Empty(t, row["candidates"])
	// 补证定位和版本只取当前经办反馈。
	if group := out["groupId"]; group != nil {
		out = x.reader.call(t, "enterprise-personnel/names/tasks", object{"supplementGroupId": group}, 200)
		require.Equal(t, fmt.Sprint(task.CaseId), out["caseId"])
	}
	q := approvalAction(out, "REDISPATCH")
	q["nameSupplements"] = []object{{"reviewId": row["reviewId"], "expected": row["version"], "generation": row["generation"], "basis": supplementBasis28}}
	return q
}

// checkSupplement28 经办反馈仅在新核对人的本候选详情出现。
func checkSupplement28(t *testing.T, x *formal0037, task *api.NameTask) *api.NameTask {
	next := openSingleNameTask28(t, x)
	require.NotEqual(t, next.ReviewId, task.ReviewId)
	require.Greater(t, next.Generation, task.Generation)
	require.Equal(t, task.CandidateId, next.CandidateId)
	raw := x.checker.call(t, nameTaskPath, object{"reviewId": fmt.Sprint(next.ReviewId)}, 200)
	require.Equal(t, supplementBasis28, raw["supplementBasis"])
	return next
}

// TestPER0028ApprovedSupplementHTTP 批后新出现的旧档缺标记时退补，原批准与到岗查验不能被替代。
func TestPER0028ApprovedSupplementHTTP(t *testing.T) {
	x := openingNameEnv60(t)
	name := "批后同名补证"
	x.prepareApplicant0037(t, formalApplicant0037{Name: name})
	d := x.register0037(t)
	v, ap := x.approve0037(t, d)
	old := x.db.Client.HcmPerEmployment.Query().OnlyX(x.ctx)
	before := x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)
	// 模拟旧册姓名更正，另一人入职触发全组复核。
	x.db.Client.HcmPerPerson.UpdateOneID(old.PersonID).SetDisplayName(name).AddVersion(1).ExecX(x.ctx)
	x.employ0037(t, formalApplicant0037{Name: "另一位触发人", Subject: "verified-joiner-2", Login: "joiner2", Identity: document0037(2), Phone: "+8613900000001", Card: "000012345679"})
	nameHTTP28(x)
	task := openSingleNameTask28(t, x)
	require.Equal(t, "UNKNOWN", task.GetRoster().GetComparison())
	q := returnForProof28(t, x, task, ap)
	oldArchive28(t, x, old)
	finishApprovedProof28(t, x, task, q)
	// 补核后原批准载荷、版本、到岗查验仍保持原样。
	after := x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)
	require.Equal(t, before.Payload, after.Payload)
	require.Equal(t, before.Version, after.Version)
	require.Equal(t, "ARRIVAL", x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID).Stage)
	x.arrive0037(t, v, ap)
}

// finishApprovedProof28 必须补充核实说明，重放只回原命令，不多派一代。
func finishApprovedProof28(t *testing.T, x *formal0037, task *api.NameTask, q object) {
	item := q["nameSupplements"].([]object)[0]
	item["basis"] = " "
	x.reader.call(t, approvalPath+"preview", q, 409)
	item["basis"] = supplementBasis28
	require.Equal(t, "APPROVED", approvalConfirm(t, x.reader, q)["state"])
	require.Equal(t, "APPROVED", x.reader.call(t, approvalPath+"change", q, 200)["state"])
	next := checkSupplement28(t, x, task)
	require.Equal(t, task.Generation+1, next.Generation)
	verifyEntryArchive28(t, x, next)
}

// TestPER0028RosterSupplementHTTP 名单来源没有照片，退补不能走入职审批或直接把未知判为异人。
func TestPER0028RosterSupplementHTTP(t *testing.T) {
	x := openingNameEnv60(t)
	old := legacyOpening60(t, x)
	wireOpeningNameHTTP60(t, x)
	sent := submitOpeningName60(t, x, openingNameRow60("合成上级", "0007", "000099"))
	task := openSingleNameTask28(t, x)
	require.Equal(t, "UNKNOWN", task.Roster.Comparison)
	out := sent
	q := returnForProof28(t, x, task, out)
	reviewOpeningName60(t, x, sent, 409)
	// 经办说明不能冒充已核标记，仍须补齐旧档依据再打开。
	approvalConfirm(t, x.reader, q)
	next := checkSupplement28(t, x, task)
	rosterDecision60(t, x, next, 409)
	supplyMarker60(t, x, old)
	next = nameTask28(t, x.checker, next.ReviewId)
	rosterDecision60(t, x, next, 200)
	reviewOpeningName60(t, x, sent, 200)
}
