// 逐类使用原申请表和审批路线，锁期前后的在办和账实共用同一检查。
package server_test

import (
	"github.com/stretchr/testify/require"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"testing"
)

// transfer49 单边锁住调动，已经接收的调店、同岗换组和已预留工号的调入均不得切段。
func transfer49(t *testing.T, kind string) {
	a := beginMoveWithCatalog45(t, formalApplicant0037{}, catalog49)
	q := a.target49(t, kind)
	a.prepare49(t, "transfer")
	before := a.facts49(t)
	q["effectiveOn"] = a.date7(3)
	sent := a.send7(t, movePath44, q)
	if kind == "store" {
		sent = a.transfer7().receive15(t, sent)
	}
	a.held49(t, kind != "group", kind == "company")
	a.terminate49(t, sent, before)
}

// target49 同企业跨店须接收，换组原岗不变，调入另核双方公司对象。
func (a *formalMove7) target49(t *testing.T, kind string) object {
	if kind == "store" {
		a.crossShop44(t)
		a.grant7(t, a.officer, "transfer_terminate", "b")
		q := a.postInput44()
		target := q["target"].(object)
		target["objectId"], target["departmentId"], target["payGroup"] = "b", "4002", "pay3"
		return q
	}
	// 同店调动不经过跨店接收，但调入仍需两家公司叶子。
	a.grant7(t, a.officer, "transfer_execute", "a")
	if kind == "company" {
		a.companyRoute48(t, 1)
		for _, co := range []string{"co1", "co2"} {
			a.grant7(t, a.officer, "transfer_terminate", "org-"+co)
		}
		return a.companyMove48()
	}
	return a.startSwitch47(t, a.job).input47()
}

// held49 提交须实际预留本次应扣的席位和号码，不能靠从未占用通过退额断言。
func (a *formalMove7) held49(t *testing.T, seat, number bool) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	require.Equal(t, map[bool]int{false: 0, true: 1}[seat], db.HcmPerSeat.Query().Where(u.State("HELD")).CountX(ctx))
	require.Equal(t, map[bool]int{false: 0, true: 1}[number], db.HcmPerNumberHold.Query().Where(h.State("RESERVED")).CountX(ctx))
}

// assignment49 结束前先真实生效原段，未结束前保留其工作、原额和自然止日。
func assignment49(t *testing.T, kind string) {
	exempt := kind == "exempt" || kind == "endExempt"
	support := kind == "support" || kind == "endSupport"
	a := setupAssignment49(t, exempt, support)
	path, q := a.assignmentRequest49(t, kind, exempt)
	before := a.facts49(t)
	sent := a.send7(t, path, q)
	if kind == "support" {
		sent = a.transfer7().receive15(t, sent)
	}
	a.held49(t, kind == "add", false)
	a.terminate49(t, sent, before)
}

// setupAssignment49 支援核对两店，免占兼岗先由正式劳务入职取得资格。
func setupAssignment49(t *testing.T, exempt, support bool) *formalMove7 {
	opt := formalApplicant0037{}
	if exempt {
		opt = formalApplicant0037{Relation: "LABOR", Exempt: true, Reason: "核准的短期劳务免占"}
	}
	a := beginMove7(t, opt)
	if support {
		a.receivePolicies45(t)
		a.grant7(t, a.officer, "secondment_terminate", "b")
	} else {
		a.post7(t, 4001, true)
	}
	a.assignment7(t, support)
	a.prepare49(t, "secondment")
	return a
}

// assignmentRequest49 免占兼岗不设止日，支援沿用原岗额度。
func (a *formalMove7) assignmentRequest49(t *testing.T, kind string, exempt bool) (string, object) {
	if kind == "support" {
		q := a.action7(3)
		q["kind"], q["targetObjectId"], q["departmentId"], q["positionKey"], q["payGroup"] = "SECONDMENT", "b", "4002", "post2", "pay2"
		q["parentSegment"], q["lastDay"] = a.segment7("PRIMARY").SegmentNo, a.date7(7)
		return postChange45, q
	}
	if kind == "endSupport" {
		a.createSupport45(t, a.segment7("PRIMARY"))
		return postEnd45, a.end45(a.segment7("SECONDMENT").SegmentNo, a.date7(3))
	}
	// 占编兼岗和无止日免占分别验证新增及提前结束。
	q := a.partInput7(!exempt)
	delete(q, "lastDay")
	if kind == "end" || kind == "endExempt" {
		a.apply7(t, a.send7(t, postChange45, q))
		return postEnd45, a.end45(a.segment7("PART_TIME").SegmentNo, a.date7(3))
	}
	q["effectiveOn"] = a.date7(3)
	return postChange45, q
}
