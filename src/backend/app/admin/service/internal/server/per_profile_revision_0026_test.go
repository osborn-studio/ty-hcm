// 资料更正退回和撤回保留原修订、释放占用并按原单开下一稿，不能把退回当批准采用。
package server_test

import (
	"bytes"
	"fmt"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
)

// TestPER0026FormalProfileRevision 退回和撤回各自保留旧稿、释放在办并生成下一稿。
func TestPER0026FormalProfileRevision(t *testing.T) {
	for _, action := range []string{"RETURN", "WITHDRAW"} {
		t.Run(action, func(t *testing.T) { profileRevisionCase26(t, action) })
	}
}

// profileRevisionCase26 由真实身份提交后，用真实审批入口退回或撤回并核对下一稿。
func profileRevisionCase26(t *testing.T, action string) {
	x, out, before := submittedName26(t)
	db := x.db.Client
	old := revision26(t, db, out)
	beforeSnap := append([]byte(nil), old.Snapshot...)
	actor := x.checker
	if action == "WITHDRAW" {
		actor = x.reader
	}
	q := approvalAction(out, action)
	if action == "RETURN" {
		q["reason"] = "请补充证明材料"
	}
	next := approvalConfirm(t, actor, q)
	require.Equal(t, "DRAFT", next["state"])
	require.Equal(t, "2", next["revisionNo"])
	assertProfileRetained26(t, db, x, old, beforeSnap, action)
	require.Equal(t, before.ID, x.current26(t, before.PersonID, "NAME").ID)
	assertProfileNoApprover26(t, db, old.ID)
	assertProfileReopen26(t, x, next)
}

// submittedName26 发起一份正式姓名更正，返回待审回执和原姓名版本。
func submittedName26(t *testing.T) (*formal0037, object, *ent.HcmPerProfile) {
	x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
	profileRule26(t, x)
	one := x.employ0037(t, formalApplicant0037{})
	before := x.current26(t, one.PersonID, "NAME")
	basis := x.basisProfile26(t, one.PersonID, "NAME")
	out := x.reader.call(t, profilePath26+"identity", identityInput26(t, identityCase26{field: "NAME", value: "合成更正姓名"}, basis), 200)
	require.Equal(t, "PENDING", out["state"])
	return x, out, before
}

// revision26 按回执定位实际修订行。
func revision26(t *testing.T, db *ent.Client, out object) *ent.HcmRevision {
	t.Helper()
	id, err := strconv.ParseInt(fmt.Sprint(out["revisionId"]), 10, 64)
	require.NoError(t, err)
	return db.HcmRevision.GetX(t.Context(), id)
}

// assertProfileRetained26 旧修订、原快照、在办释放和无批准证据均须保持。
func assertProfileRetained26(t *testing.T, db *ent.Client, x *formal0037, old *ent.HcmRevision, snap []byte, action string) {
	t.Helper()
	saved := db.HcmRevision.GetX(x.ctx, old.ID)
	state := action + "ED"
	if action == "WITHDRAW" {
		state = "WITHDRAWN"
	}
	require.Equal(t, state, saved.ApprovalState)
	require.True(t, bytes.Equal(snap, saved.Snapshot))
	open := db.HcmPerExclusion.Query().Where(e.CaseID(saved.CaseID), e.ClosedAtIsNil()).CountX(x.ctx)
	require.Zero(t, open)
	next := db.HcmRevision.Query().Where(r.CaseID(saved.CaseID), r.RevisionNo(2)).OnlyX(x.ctx)
	require.Equal(t, "DRAFT", next.ApprovalState)
	require.NotNil(t, next.PreviousID)
	require.Equal(t, old.ID, *next.PreviousID)
	require.Nil(t, next.SubmittedAt)
	require.Nil(t, next.AcceptNo)
	require.Nil(t, next.FlowRuleID)
}

// assertProfileNoApprover26 退回和撤回不得冻结批准人。
func assertProfileNoApprover26(t *testing.T, db *ent.Client, revision int64) {
	t.Helper()
	count := db.HcmPerEvidence.Query().Where(ev.RevisionID(revision), ev.EventKey("PROFILE_APPROVER")).CountX(t.Context())
	require.Zero(t, count)
}

// assertProfileReopen26 下一稿可由原提交人走现有送审入口重新提交。
func assertProfileReopen26(t *testing.T, x *formal0037, next object) {
	sent := approvalConfirm(t, x.reader, approvalAction(next, "SUBMIT"))
	require.Equal(t, "PENDING", sent["state"])
	require.Equal(t, "2", sent["revisionNo"])
	caseID, err := strconv.ParseInt(fmt.Sprint(next["caseId"]), 10, 64)
	require.NoError(t, err)
	open := x.db.Client.HcmPerExclusion.Query().Where(e.CaseID(caseID), e.ClosedAtIsNil()).CountX(x.ctx)
	require.Equal(t, 1, open)
	// 释放后的下一稿也必须能够批准，不能只停在待审。
	approved := approvalConfirm(t, x.checker, approvalAction(sent, "APPROVE"))
	require.Equal(t, "APPROVED", approved["state"])
}
