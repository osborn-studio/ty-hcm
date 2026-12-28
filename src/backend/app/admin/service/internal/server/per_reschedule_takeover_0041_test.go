// 待到岗原单接手后，接手人自己提出改期不能审批，仍由另一审批人批准。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
)

// TestPER0041TakeoverSelfApproveHTTP 原经办失权后由另一 HR 接手待到岗原单，接手人提出改期后即使持有审批权也不能批准自己的改期。
func TestPER0041TakeoverSelfApproveHTTP(t *testing.T) {
	x, original, next := takeoverArrival41(t)
	day := original.EffectiveOn.AddDate(0, 0, -1).Format(time.DateOnly)
	docket := x.db.Client.HcmPerDocket.GetX(x.ctx, original.ID)
	out := next.call(t, "enterprise-personnel-reschedule/submit", object{"caseId": fmt.Sprint(docket.CaseID), "revisionId": fmt.Sprint(docket.RevisionID),
		"day": day, "reason": "员工实际到店日变化", "requestId": "date-takeover-self"}, 200)
	item := dateDeskItem41(t, x, out)
	before := x.db.Client.HcmPerDocket.Query().Where(d.Kind("ENTRY_DATE")).OnlyX(x.ctx)
	// 接手人另持审批资格，对自己的改期仍须回避：审批预览不放行，子单停在待审且版本不变。
	next.call(t, approvalPath+"preview", approvalAction(item, "APPROVE"), 403)
	after := x.db.Client.HcmPerDocket.Query().Where(d.Kind("ENTRY_DATE")).OnlyX(x.ctx)
	require.Equal(t, [2]any{before.Stage, before.Version}, [2]any{after.Stage, after.Version})
	// 另一位审批人仍可批准，改期按新日期落实。
	approvalConfirm(t, x.checker, approvalAction(item, "APPROVE"))
	require.Equal(t, data.DateApproved, x.db.Client.HcmPerDocket.GetX(x.ctx, original.ID).Stage)
}

// takeoverArrival41 走正式入口到待到岗，原经办失去入职资格后由另一名 HR 接手。
func takeoverArrival41(t *testing.T) (*formal0037, *ent.HcmPerDocket, *fixture) {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: arrivalTakeoverCatalog41})
	next := x.approvalAgent(t, "entry", "verify", "approve", "return")
	perDirect(t, x.fixture, x.account, "takeover")
	reasonVault0016(t, x.checker)
	first, err := time.Parse(time.DateOnly, x.firstDay)
	ensure(t, err)
	x.prepareApplicant0037(t, formalApplicant0037{Entry: first.AddDate(0, 0, 1).Format(time.DateOnly)})
	original := x.register0037(t)
	approveCurrent0037(t, x, original)
	// 原经办失去入职资格是指派接手的前提，接手后沿用原批准。
	a := &takeoverSample{x.approvalEnv, x.checker, original, x.db.Client.HcmRevision.GetX(x.ctx, original.RevisionID), takeoverAction41(t, x, next, original)}
	a.revokeEntry0016(t)
	approvalConfirm(t, x.checker, a.in)
	require.Equal(t, int64(configActor11(t, next).User.MembershipID), x.db.Client.HcmPerDocket.GetX(x.ctx, original.ID).OwnerMember)
	return x, original, next
}

// arrivalTakeoverCatalog41 只增加指派动作并放行待到岗（已批准）原单，不向发单人或接手人默认授权。
func arrivalTakeoverCatalog41(rows []object) []object {
	fields := object{"staffNo": []string{"read"}, "arrivalDate": []string{"read"}}
	profile := object{"flow": "confirm", "node": "takeover", "states": []string{"DRAFT", "APPROVED"}, "fields": fields}
	return append(rows, object{"id": "per.takeover", "resource": "personnel", "action": "takeover", "name": "指派经办", "objects": rows[0]["objects"], "profile": profile})
}

// takeoverAction41 构造把待到岗原单指派给接手人的请求。
func takeoverAction41(t *testing.T, x *formal0037, next *fixture, original *ent.HcmPerDocket) object {
	t.Helper()
	r := x.db.Client.HcmRevision.GetX(x.ctx, original.RevisionID)
	return object{"caseId": fmt.Sprint(original.CaseID), "revisionNo": fmt.Sprint(r.RevisionNo), "expectedVersion": fmt.Sprint(r.Version), "action": "TAKEOVER",
		"takeoverMemberId": configActor11(t, next).User.MembershipID, "reason": "经办失去门店范围"}
}
