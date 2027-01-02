// 档案合并、反向拆分的前件均走正式配置、批准、报到、执行和建档。
package server_test

import (
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	emp "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	seg "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
)

// pairPeople29 两位分别在同店不同公司工作，现用整卡一致，不写任何旧合拆来源。
func pairPeople29(t *testing.T, x *formal0037) (*ent.HcmPerPerson, *ent.HcmPerPerson) {
	t.Helper()
	a := x.employ0037(t, formalApplicant0037{Card: "000012345678"})
	b := x.employ0037(t, formalApplicant0037{Company: "co2", Card: "000012345678"})
	db := x.db.Client.HcmPerPerson
	require.NotEqual(t, a.PersonID, b.PersonID)
	return db.GetX(x.ctx, a.PersonID), db.GetX(x.ctx, b.PersonID)
}

// TestPER0029FormalMerge 只合并根关系，原工作及工号不得销号重发。
func TestPER0029FormalMerge(t *testing.T) {
	catalog := func(rows []object) []object { return detailCatalog5(pairCatalog29(rows)) }
	x := startFormalWith0037(t, formalOptions0037{Extend: catalog})
	a, b := pairPeople29(t, x)
	pairOffice29(t, x)
	db, ctx := x.db.Client, x.ctx
	n := db.HcmPerStaffOwner.Query().CountX(ctx)
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成归属核对", "requestId": rand.Text()}
	merged := pairApply29(t, x, q)
	require.Equal(t, "APPLIED", merged["execution"])
	// 合并后只改变根关系，工作的号主和工号保持不变。
	require.Equal(t, n, db.HcmPerStaffOwner.Query().CountX(ctx))
	alias := db.HcmPerPerson.GetX(ctx, a.ID)
	require.Equal(t, "MERGED", alias.State)
	require.Equal(t, b.ID, *alias.CanonicalID)
	pairNumbers29(t, x, b.ID, b.ID)
	x.mergedDetails29(t)
}

// prepareMergedDay29 临时上级只用于报到，次日起仅用正式工作核查名册。
func (x *formal0037) prepareMergedDay29(t *testing.T) {
	t.Helper()
	// 仅报到用的临时上级没有正式工号和状态轴，次日起不参与名册。
	extra := x.db.Client.HcmPerSegment.Query().Where(seg.SegmentNo("SUP-CO2")).OnlyX(x.ctx)
	tx, err := x.db.Client.Tx(x.ctx)
	ensure(t, err)
	defer func() { _ = tx.Rollback() }()
	end := extra.ValidFrom.AddDate(0, 0, 1)
	tx.HcmPerSegment.UpdateOneID(extra.ID).SetValidUntil(end).ExecX(x.ctx)
	tx.HcmPerEmployment.UpdateOneID(extra.EmploymentID).SetValidUntil(end).ExecX(x.ctx)
	ensure(t, tx.Commit())
	m := formalMove7{formal0037: x, entry: extra.ValidFrom}
	m.grant44(t, x.reader, "handle", "a")
	m.advance7(t, 1)
}

// mergedDetails29 合并次日同一行的两个公司入口各自按原工作定位。
func (x *formal0037) mergedDetails29(t *testing.T) {
	t.Helper()
	x.prepareMergedDay29(t)
	// 按列表签发的两个键分别核对公司与工号。
	q, item := x.mergedRow29(t)
	require.Len(t, item["companies"], 2)
	numbers := map[string]any{}
	for key := range item["companies"].(object) {
		q["key"] = key
		detail := x.reader.call(t, dailyPath61+"detail", q, 200)
		fields := detail["items"].([]any)[0].(object)["fields"].(object)
		numbers[fields["company"].(string)] = fields["staffNo"]
		// 换到另一家公司后，「查看」按新选中的工作定位。
		require.NotEmpty(t, x.openMasked16(t, q, detail["items"].([]any)[0].(object), "identity.number"))
	}
	require.Equal(t, object{"co1": "ST00001", "co2": "NT00001"}, numbers)
}

// mergedRow29 按列表返回的工号挑出合并档案，避免用单个工号筛掉另一家公司。
func (x *formal0037) mergedRow29(t *testing.T) (object, object) {
	t.Helper()
	q := object{"tab": "ACTIVE"}
	p := x.reader.call(t, dailyPath61+"list", q, 200)
	for _, line := range p["items"].([]any) {
		row := line.(object)
		staff := row["fields"].(object)["staffNo"]
		if staff == "ST00001" || staff == "NT00001" {
			q["key"], q["snapshot"] = row["key"], p["snapshot"]
			detail := x.reader.call(t, dailyPath61+"detail", q, 200)
			return q, detail["items"].([]any)[0].(object)
		}
	}
	t.Fatal("在职名册缺少合并后的员工")
	return nil, nil
}

// pairApply29 先核原单，再独立终审，派发回查不能重复生效。
func pairApply29(t *testing.T, x *formal0037, q object) object {
	t.Helper()
	return pairChoice29("TO").apply(t, x, q)
}

// pairChoice29 选用的原证件必须与经办、终审两次核对一致。
type pairChoice29 string

// apply 首次受理重发原请求不得另立一单。
func (choice pairChoice29) apply(t *testing.T, x *formal0037, q object) object {
	t.Helper()
	draft := x.reader.call(t, pairPath29+"open", q, 200)
	require.Equal(t, draft["revisionId"], x.reader.call(t, pairPath29+"open", q, 200)["revisionId"])
	sent := choice.review(t, x.reader, draft, "SUBMIT")
	ap := choice.review(t, x.checker, sent, "APPROVE")
	action := entryAction(ap, "DISPATCH")
	x.reader.call(t, approvalPath+"preview", action, 403)
	out := approvalConfirm(t, x.checker, action)
	recovered := x.checker.call(t, approvalPath+"change", action, 200)
	require.Equal(t, out["execution"], recovered["execution"])
	return out
}

// pairReview29 每位实际人读取各自的逐条清单、核看双方原号码，再明确确认。
func pairReview29(t *testing.T, f *fixture, r object, action string) object {
	t.Helper()
	return pairChoice29("TO").review(t, f, r, action)
}

// review 两人按本次已核准的原号、全部工作和实际归属各自办理。
func (choice pairChoice29) review(t *testing.T, f *fixture, r object, action string) object {
	t.Helper()
	target := object{"caseId": r["caseId"], "revisionId": r["revisionId"]}
	z := f.call(t, pairPath29+"inspect", target, 200)
	require.Equal(t, "AVAILABLE", z["fromUse"])
	require.Equal(t, "AVAILABLE", z["toUse"])
	require.NotEmpty(t, z["items"])
	require.Len(t, z["companies"], 2)
	checkArchives29(t, z)
	q := approvalAction(r, action)
	proof := object{"verified": true, "correct": true}
	body := object{"action": q, "items": z["items"], "basis": z["basis"], "from": proof, "to": proof}
	if z["kind"] == "MERGE" {
		body["selected"] = string(choice)
	}
	// 未读或用一份回执代两份都不成立。
	f.call(t, pairPath29+"review", body, 403)
	pairView29(t, f, target, body)
	return pairConfirm29(t, f, q, body)
}

// pairConfirm29 省略清单、借通用提交入口均拒绝。确认重试只取第一次受理结果。
func pairConfirm29(t *testing.T, f *fixture, q, body object) object {
	t.Helper()
	f.call(t, approvalPath+"preview", q, 400)
	all := body["items"]
	delete(body, "items")
	f.call(t, pairPath29+"review", body, 409)
	body["items"] = all
	pv := f.call(t, pairPath29+"review", body, 200)
	q["requestId"], q["proof"] = rand.Text(), pv["proof"]
	result := f.call(t, pairPath29+"review", body, 200)
	retry := f.call(t, pairPath29+"review", body, 200)
	require.Equal(t, result["revisionId"], retry["revisionId"])
	require.Equal(t, result["version"], retry["version"])
	return result
}

// pairView29 原证件号只判是否取得，失败消息不记录内容。
func pairView29(t *testing.T, f *fixture, target, body object) {
	t.Helper()
	v := f.call(t, pairPath29+"identity", target, 200)
	for _, side := range []string{"from", "to"} {
		if id, _ := v[side+"Identity"].(string); id == "" {
			t.Fatal("缺当前获权原号")
		}
		require.NotEmpty(t, v[side+"Receipt"])
	}
	body["fromReceipt"], body["toReceipt"] = v["fromReceipt"], v["fromReceipt"]
	f.call(t, pairPath29+"review", body, 403)
	body["toReceipt"] = v["toReceipt"]
}

// pairNumbers29 归属变化不改两份工作的工号或永久号主，返聘按当前根逐公司取号。
func pairNumbers29(t *testing.T, x *formal0037, primary, other int64) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	// 第二家公司夹具上级是支撑角色，不计入本案两份工作与启用员工的核对。
	jobs := db.HcmPerEmployment.Query().Where(emp.EmploymentNoNEQ("SUP-CO2")).AllX(ctx)
	require.Len(t, jobs, 3)
	byID := map[int64]int64{}
	for _, j := range jobs {
		byID[j.ID] = j.PersonID
	}
	work := db.HcmPerStaffUse.Query().Where(u.Role("WORK"), u.ReplacedByIsNil()).AllX(ctx)
	require.Len(t, work, 3)
	for _, r := range work {
		require.Equal(t, byID[*r.EmploymentID], r.PersonID)
	}
	// 启用员工另有独立主号，按地位不参与本次处理。
	companies := db.HcmPerStaffUse.Query().Where(u.Role("COMPANY"), u.ReplacedByIsNil(), u.PersonIDIn(primary, other)).AllX(ctx)
	require.Len(t, companies, 2)
	roots := map[string]int64{}
	for _, r := range companies {
		roots[r.CompanyKey] = r.PersonID
	}
	require.Equal(t, map[string]int64{"co1": primary, "co2": other}, roots)
}

// TestPER0029FormalSplit 指定合并的批准修订并逐项反向归还，不能拿建档修订冒充合并。
func TestPER0029FormalSplit(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pairCatalog29})
	a, b := pairPeople29(t, x)
	pairOffice29(t, x)
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成合并", "requestId": rand.Text()}
	applied := pairApply29(t, x, q)
	require.Equal(t, "APPLIED", applied["execution"])
	// 反向申请必须精确指定已生效的那一版合并。
	split := object{"kind": "SPLIT", "fromNumber": b.PersonNo, "toNumber": a.PersonNo, "objectId": "a", "reason": "合成拆回", "requestId": rand.Text(), "mergeRevisionId": "1"}
	x.reader.call(t, pairPath29+"open", split, 409)
	split["mergeRevisionId"] = applied["revisionId"]
	undone := pairApply29(t, x, split)
	require.Equal(t, "APPLIED", undone["execution"])
	p := x.db.Client.HcmPerPerson.GetX(x.ctx, a.ID)
	require.Nil(t, p.CanonicalID)
	require.Equal(t, "ACTIVE", p.State)
	pairNumbers29(t, x, a.ID, b.ID)
}

// TestPER0029FormalSplitRefused 同一合并只能撤一次，方向和原单都不得由申请人自选。
func TestPER0029FormalSplitRefused(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pairCatalog29})
	a, b := pairPeople29(t, x)
	pairOffice29(t, x)
	db, ctx := x.db.Client, x.ctx
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成再拆", "requestId": rand.Text()}
	applied := pairApply29(t, x, q)
	x.refuseReverseSplit29(t, a, b, applied)
	split := object{"kind": "SPLIT", "fromNumber": b.PersonNo, "toNumber": a.PersonNo, "objectId": "a", "reason": "合成首次拆", "requestId": rand.Text(), "mergeRevisionId": applied["revisionId"]}
	undone := pairApply29(t, x, split)
	require.Equal(t, "APPLIED", undone["execution"])
	require.Nil(t, db.HcmPerPerson.GetX(ctx, a.ID).CanonicalID)
	// 已撤销的合并修订不能再次拆回，也不能改用本次拆回单充当合并。
	n := db.HcmPerDocket.Query().CountX(ctx)
	again := object{"kind": "SPLIT", "fromNumber": b.PersonNo, "toNumber": a.PersonNo, "objectId": "a", "reason": "合成重复拆", "requestId": rand.Text(), "mergeRevisionId": applied["revisionId"]}
	x.reader.call(t, pairPath29+"open", again, 409)
	again["requestId"], again["mergeRevisionId"] = rand.Text(), undone["revisionId"]
	x.reader.call(t, pairPath29+"open", again, 409)
	require.Equal(t, n, db.HcmPerDocket.Query().CountX(ctx))
	require.Equal(t, "ACTIVE", db.HcmPerPerson.GetX(ctx, a.ID).State)
	pairNumbers29(t, x, a.ID, b.ID)
}

// refuseReverseSplit29 合并方向反向申请不能成立，保留人才是被并档。
func (x *formal0037) refuseReverseSplit29(t *testing.T, a, b *ent.HcmPerPerson, applied object) {
	t.Helper()
	wrong := object{"kind": "SPLIT", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成反向拆", "requestId": rand.Text(), "mergeRevisionId": applied["revisionId"]}
	n := x.db.Client.HcmPerDocket.Query().CountX(x.ctx)
	x.reader.call(t, pairPath29+"open", wrong, 409)
	require.Equal(t, n, x.db.Client.HcmPerDocket.Query().CountX(x.ctx))
}

// checkArchives29 只有档案号和去向不足以核实双方，还须逐份展示已核的公司、任职、工号与账号影响。
func checkArchives29(t *testing.T, z object) {
	t.Helper()
	for _, side := range []string{"from", "to"} {
		archive, ok := z[side+"Archive"].(map[string]any)
		require.True(t, ok, "缺少逐份核实清单")
		require.NotEmpty(t, archive["name"])
		jobs, ok := archive["jobs"].([]any)
		require.True(t, ok)
		require.Len(t, jobs, 1)
		// 已发工作主号不受合并后返聘工号选择的影响。
		job, ok := jobs[0].(map[string]any)
		require.True(t, ok)
		require.NotEmpty(t, job["staffNumber"])
		require.NotEmpty(t, job["company"])
		require.NotEmpty(t, job["validFrom"])
		require.NotEmpty(t, job["stores"])
		require.NotContains(t, archive, "identity")
	}
}
