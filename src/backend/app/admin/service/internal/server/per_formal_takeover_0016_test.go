// 切换后的正式待填单接手，不依赖旧草稿或占编批准件。
package server_test

import (
	"bytes"
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// handoverCatalog16 只增加指派动作，不向发单人或接手人默认授权。
func handoverCatalog16(rows []object) []object {
	fields := object{"staffNo": []string{"read"}, "arrivalDate": []string{"read"}}
	profile := object{"flow": "confirm", "node": "takeover", "states": []string{"DRAFT"}, "fields": fields}
	return append(rows, object{"id": "per.takeover", "resource": "personnel", "action": "takeover", "name": "指派经办", "objects": rows[0]["objects"], "profile": profile})
}

// TestPER0016FormalTakeover 空库先经双人核对启用上级。接手后员工仍能填写，新经办能核验并送审。
func TestPER0016FormalTakeover(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: handoverCatalog16})
	next := x.approvalAgent(t, "entry", "verify")
	perDirect(t, x.fixture, x.account, "takeover")
	reasonVault0016(t, x.checker)
	d := x.register0037(t)
	r := x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)
	q := object{"caseId": fmt.Sprint(d.CaseID), "revisionNo": fmt.Sprint(r.RevisionNo), "expectedVersion": fmt.Sprint(r.Version), "action": "TAKEOVER",
		"takeoverMemberId": configActor11(t, next).User.MembershipID, "reason": "经办失去门店范围"}
	// 无事由不能接手。撤权后指派与接手仍为独立身份。
	a := &takeoverSample{x.approvalEnv, x.checker, d, r, q}
	x.checker.call(t, approvalPath+"preview", q, 403)
	a.revokeEntry0016(t)
	approvalConfirm(t, x.checker, q)
	x.checkOwner16(t, a, next)
}

// checkOwner16 回查登记、填写人和修订，再由接手人实际办理。
func (x *formal0037) checkOwner16(t *testing.T, a *takeoverSample, next *fixture) {
	t.Helper()
	d := x.db.Client.HcmPerDocket.GetX(x.ctx, a.docket.ID)
	if d.Stage != "FILL" || d.OwnerMember != int64(a.in["takeoverMemberId"].(uint32)) || d.OwnerEpoch != a.docket.OwnerEpoch+1 || d.FillEpoch != a.docket.FillEpoch+1 {
		t.Fatal("待填写原单未按指派换代")
	}
	if !bytes.Equal(d.Form, a.docket.Form) || d.WriterRef == nil || *d.WriterRef != *a.docket.WriterRef {
		t.Fatal("接手改变了原安排或本人填写资格")
	}
	// 本人尚未填写，接手不能凭空创建同名组或推进查重代次。
	if d.MatchEpoch != a.docket.MatchEpoch {
		t.Fatal("待填接手提前改变同名组")
	}
	a.checkTakeoverReplay(t)
	x.continue16(t, d, next)
}

// continue16 旧经办重新获权也不能从原链接送审。
func (x *formal0037) continue16(t *testing.T, d *ent.HcmPerDocket, next *fixture) {
	t.Helper()
	old := x.reader
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "entry")
	x.reader = next
	x.maker = configActor11(t, next)
	v := x.fill0037(t, d)
	// 同名全集由本人提交冻结，送审只读复核本代证据。
	frozen := nameSetEvidence0037(x, v.d)
	old.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 403)
	if v.submitted0037(t)["state"] != "PENDING" {
		t.Fatal("新经办核验后未能送审")
	}
	if after := nameSetEvidence0037(x, v.d); after.ID != frozen.ID || after.Digest != frozen.Digest {
		t.Fatal("接手后送审覆盖本人提交的同名证据")
	}
	r := x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)
	if r.SubmitterBindingID == nil || *r.SubmitterBindingID != d.OwnerBindingID || r.OwnerBindingID == d.OwnerBindingID {
		t.Fatal("提交绑定或原创建人不符")
	}
}
