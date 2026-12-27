// 同一雇主、主账套、月份和工资组内两家门店的工资预览：只见部分门店，或一店整段失去主核算覆盖时，都不得采用整组。
package server_test

import (
	"crypto/rand"
	"fmt"
	// 以下依赖用于回读真实任职段和主核算映射。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/pkg/entgo/viewer"
	"maps"
	"testing"
	"time"
)

// TestPERSlicesGroup 同一雇主、主账套、月份和工资组内的两家门店：只见部分门店，或一店整段失去主核算覆盖时，都不得采用整组。
func TestPERSlicesGroup(t *testing.T) {
	a := setupTransferItems(t, true, payrollTransferItems)
	groupTransfer(t, a)
	q := payrollTransferQuery(a, "pay1")
	// 查阅人只有甲店名册权：只见甲店原段，整组不可采用，也不泄露乙店。
	partial := payrollPreview(t, a.reader, q, 200)
	requireGroupPartial(t, a, partial)
	// 补齐乙店名册权后，只见甲店的旧快照失效；两段同人同雇佣，整组可采用。
	a.transferGrant(t, a.userID, "roster", "b")
	staleGroupSnapshot(t, a, q, partial)
	whole := payrollPreview(t, a.reader, q, 200)
	requireGroupWhole(t, a, whole)
	// 乙店主核算映射截止到调入日当地零点且无后继：整段失去覆盖，只见甲店且整组不可采用。
	cutGroupMapping(t, a)
	staleGroupSnapshot(t, a, q, whole)
	requireGroupPartial(t, a, payrollPreview(t, a.reader, q, 200))
}

// groupTransfer 经真实暂存、提交、独立审批和执行在十六日完成同雇主调店，乙店接收工资组由独立政策定为 pay1。
func groupTransfer(t *testing.T, a *transferEnv) {
	t.Helper()
	a.allowPeriod(t, "", "")
	saved := a.reader.call(t, transferPath+"create", a.groupSource(t, "co1", a.day), 200)
	row := approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	row = a.receive15(t, row)
	review := groupReview(t, a, row)
	out := approvalConfirm(t, a.checker, review)
	got := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	if got["execution"] != "APPLIED" {
		t.Fatal("同工资组调店未实际生效", got["execution"], got["issue"])
	}
	// 两段同人同雇佣同份额并在调入日首尾相接，且都落入同一工资组。
	a.contiguous(t)
	requireGroupPayGroup(t, a)
}

// groupReview 审批预览须能核对前后岗位，乙店接收工资组必须来自独立政策并为 pay1。
func groupReview(t *testing.T, a *transferEnv, row object) object {
	t.Helper()
	review := approvalAction(row, "APPROVE")
	preview := a.checker.call(t, approvalPath+"preview", review, 200)
	from, ok := preview["transferFrom"].(map[string]any)
	dest, yes := preview["transferTo"].(map[string]any)
	// 审批人须同时看到两店依据，接收方工资组取自独立政策而非客户端。
	if !ok || !yes || from["position"] != "post1" || dest["position"] != "post2" || dest["payGroup"] != "pay1" {
		t.Fatal("缺调动前后依据，或乙店接收工资组未按独立政策设为 pay1")
	}
	return review
}

// groupSource 另立转入政策，把乙店接收工资组定为 pay1，岗位、份额、占用和批准件与原调动来源一致。
func (a *transferEnv) groupSource(t *testing.T, to string, at time.Time) object {
	t.Helper()
	key, day := "move-"+rand.Text(), at.Format(time.DateOnly)
	// 只改接收方工资组，其余接收事实沿用已核准的调动目的地。
	target := maps.Clone(a.destination(to))
	target["payGroup"] = "pay1"
	spec := object{"bookId": fmt.Sprint(a.book.ID), "company": "co1", "employmentNo": a.job, "store": a.store, "axis": "TRANSFER",
		"effectiveOn": day, "service": "PER_TRANSFER", "authority": "LOCAL", "owner": "hr-office", "target": target}
	a.policy(t, "APPROVAL", "transfer-"+key, spec)
	// 接收名额、单位与占用仍由独立批准件给出。
	a.policy(t, "APPROVAL", "occ2", object{"bookId": fmt.Sprint(a.book.ID), "company": to, "store": "4002", "sourceKey": key, "sourceVersion": "1",
		"segmentNo": "segment-02", "arrivalDate": day, "quota": "quota2", "unit": "unit2", "share": "share1", "amount": "1", "reserve": true})
	return object{"objectId": "a", "effectiveOn": day, "sourceKey": key, "sourceVersion": "1", "requestId": rand.Text()}
}

// requireGroupPayGroup 回读真实任职段：同一工资组 pay1 内恰有甲乙两店两段，乙店段的工资组只能来自独立转入政策。
func requireGroupPayGroup(t *testing.T, a *transferEnv) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	rows := a.db.Client.HcmPerSegment.Query().Where(hcmpersegment.PayGroup("pay1")).AllX(ctx)
	// 两段总数已由 contiguous 固定为二，同组命中数也须为二。
	if len(rows) != 2 {
		t.Fatal("同一工资组内应恰有甲乙两店两段", len(rows))
	}
}

// groupOldSource 甲店原段的月内片为一日至十五日，段号取自真实原段，工资组仍为 pay1。
func groupOldSource(t *testing.T, a *transferEnv) object {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	segment := a.db.Client.HcmPerSegment.Query().Where(hcmpersegment.OrgID(4001)).OnlyX(ctx)
	first, last := a.day.AddDate(0, 0, -15).Format(time.DateOnly), a.day.AddDate(0, 0, -1).Format(time.DateOnly)
	return object{"segmentNo": segment.SegmentNo, "payGroup": "pay1", "store": "4001", "first": first, "last": last, "monthFirst": first, "monthLast": last}
}

// groupNewSource 乙店片的期望沿用真实调动段及其批准修订，仅把工资组改为独立政策核定的 pay1。
func groupNewSource(t *testing.T, a *transferEnv) object {
	t.Helper()
	source := payrollNewSegmentSource(t, a)
	source["payGroup"] = "pay1"
	return source
}

// groupRows 按门店稳定号分出甲店行和乙店行：原段段号随机，返回顺序不能当作门店依据。
func groupRows(t *testing.T, rows []any) (object, object) {
	t.Helper()
	var first, second object
	for _, value := range rows {
		// 循环只在内存中按门店稳定号归位。
		switch row := value.(object); row["store"] {
		case "4001":
			first = row
		case "4002":
			second = row
		}
	}
	if first == nil || second == nil {
		t.Fatal("两行须分别来自甲店和乙店")
	}
	return first, second
}

// requireGroupCounts 同人同雇佣同份额只计一份：人员、雇佣和计薪份额恒为一，任职段数等于输出行数。
func requireGroupCounts(t *testing.T, reply object, rows int) {
	t.Helper()
	for _, key := range []string{"people", "employments", "payable"} {
		if reply[key] != float64(1) {
			t.Fatal("同人同雇佣同份额被重复统计", key, reply[key])
		}
	}
	// 任职段数、输出行数和可见行数一致，隐藏片不进入任何计数。
	if reply["segments"] != float64(rows) || reply["rows"] != float64(rows) || sizeOf(reply["items"]) != rows {
		t.Fatal("任职段数或输出行数与可见行数不一致", reply["segments"], reply["rows"], sizeOf(reply["items"]))
	}
}

// requireGroupIdentity 两行摘要均为受控格式且互不相同，人员和雇佣取自同一真实档案，均未被标记为不可计薪。
func requireGroupIdentity(t *testing.T, a *transferEnv, rows []any) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	person, job := db.HcmPerPerson.Query().OnlyX(ctx).PersonNo, db.HcmPerEmployment.Query().OnlyX(ctx).EmploymentNo
	for _, value := range rows {
		// 循环只回读已返回的行，两段必须属于同一自然人的同一雇佣。
		row := value.(object)
		requirePayrollRowDigest(t, row)
		if row["personNo"] != person || row["employmentNo"] != job || row["nonPayable"] == true {
			t.Fatal("两段不是同一人员的同一雇佣，或被标记为不可计薪", row["segmentNo"])
		}
	}
	if rows[0].(object)["digest"] == rows[1].(object)["digest"] {
		t.Fatal("两段的行摘要相同，未覆盖各自的门店、期间和来源")
	}
}

// requireGroupPartial 只见甲店一日至十五日一片：乙店片不留行、计数或标识，整组及获权片都不可采用。
func requireGroupPartial(t *testing.T, a *transferEnv, reply object) {
	t.Helper()
	row := oneRoster(t, reply)
	checkPayrollSourceFields(t, row, groupOldSource(t, a))
	requirePayrollRowDigest(t, row)
	// 计数不含乙店片。
	requireGroupCounts(t, reply, 1)
	// 整组不完整时不可采用，获权的甲店片也不得标为可计薪。
	requireCoverageBlocked(t, reply, row)
	requireCoverageControlled(t, reply)
	requireCoverageSnapshot(t, reply)
	requirePayrollNoHiddenTransfer(t, reply)
}

// requireGroupWhole 补齐乙店名册权后恰为两段两行：同人同雇佣同份额，一日至十五日在甲店、十六日至月底在乙店，整组可采用。
func requireGroupWhole(t *testing.T, a *transferEnv, reply object) {
	t.Helper()
	rows, _ := reply["items"].([]any)
	// 资料完整且两店均获权时整组才可采用，且不得携带问题。
	if len(rows) != 2 || reply["eligible"] != true || sizeOf(reply["issues"]) != 0 {
		t.Fatal("同一工资组两店应恰为两行且整组可采用", len(rows), reply["eligible"], reply["issues"])
	}
	first, second := groupRows(t, rows)
	checkPayrollSourceFields(t, first, groupOldSource(t, a))
	checkPayrollSourceFields(t, second, groupNewSource(t, a))
	requireGroupCounts(t, reply, 2)
	requireGroupIdentity(t, a, rows)
	requireCoverageSnapshot(t, reply)
}

// staleGroupSnapshot 可见范围或核算覆盖变化后，携带旧快照的同一请求必须 409，随后清掉快照供重新预览。
func staleGroupSnapshot(t *testing.T, a *transferEnv, q, reply object) {
	t.Helper()
	q["snapshot"] = reply["snapshot"]
	payrollPreview(t, a.reader, q, 409)
	delete(q, "snapshot")
}

// cutGroupMapping 把乙店唯一的 HR 主核算映射截止到调入日当地零点，不设后继，甲店映射保持不动。
func cutGroupMapping(t *testing.T, a *transferEnv) {
	t.Helper()
	own := groupPrimaryMappings(t, a, 4002)
	if len(own) != 1 || own[0].ValidUntil != nil {
		t.Fatal("乙店主核算映射不是本账套唯一且长期的一条", len(own))
	}
	// 截止时刻不含：调入当日起乙店没有任何主核算映射，也不设后继。
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.db.Client.HcmBookOrg.UpdateOne(own[0]).SetValidUntil(coverageLocalDay(t, a.approvalEnv, a.day)).ExecX(ctx)
	requireGroupMappingCut(t, a)
}

// groupPrimaryMappings 读取本账套对指定门店的全部 HR 主核算映射。
func groupPrimaryMappings(t *testing.T, a *transferEnv, org int64) []*ent.HcmBookOrg {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return a.db.Client.HcmBookOrg.Query().Where(hcmbookorg.BookID(a.book.ID), hcmbookorg.Business("HR"), hcmbookorg.Purpose("PRIMARY"), hcmbookorg.OrgID(org)).AllX(ctx)
}

// requireGroupMappingCut 回读映射：乙店唯一映射止于调入日当地零点且无后继，甲店映射仍长期有效。
func requireGroupMappingCut(t *testing.T, a *transferEnv) {
	t.Helper()
	second, first := groupPrimaryMappings(t, a, 4002), groupPrimaryMappings(t, a, 4001)
	day := coverageLocalDay(t, a.approvalEnv, a.day)
	// 乙店唯一映射止于调入日当地零点，且没有后继映射。
	if len(second) != 1 || second[0].ValidUntil == nil || !second[0].ValidUntil.Equal(day) {
		t.Fatal("乙店主核算映射未按当地零点截止，或出现后继映射", len(second))
	}
	// 甲店映射不受影响，另一店不能代替整组。
	if len(first) != 1 || first[0].ValidUntil != nil {
		t.Fatal("甲店主核算映射被改动", len(first))
	}
}
