// 已提交的姓名证件随新稿重新查重，不得沿用原修订结论。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/perstore"
	"testing"

	"github.com/stretchr/testify/require"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
)

// TestPER0028RevisedNames 正式核验后撤回或退回，空组仍须独立冻结并通过重送查重。
func TestPER0028RevisedNames(t *testing.T) {
	for _, action := range []string{"WITHDRAW", "RETURN"} {
		t.Run(action, func(t *testing.T) { revisedNames28(t, action) })
	}
}

// revisedNames28 退回由独立审批人完成，重送始终归原经办。
func revisedNames28(t *testing.T, action string) {
	x := startFormal0037(t)
	v := x.fillFormal0037(t, formalApplicant0037{})
	old := nameSetEvidence0037(x, v.d)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	q, who := approvalAction(sent, action), v.reader
	if action == "RETURN" {
		v.view(t, v.checker, sent)
		q["reason"], who = "请复核到岗安排", v.checker
	}
	approvalConfirm(t, who, q)
	v.refresh0037(t)
	// 新旧稿均保留独立证据，不能通过跳过核验实现重送。
	require.NotEqual(t, old.RevisionID, v.d.RevisionID)
	require.Equal(t, 1, x.db.Client.HcmPerEvidence.Query().Where(ev.RevisionID(v.d.RevisionID), ev.EventKey("NAME_SET")).CountX(x.ctx))
	require.NotEqual(t, old.ID, nameSetEvidence0037(x, v.d).ID)
	require.Equal(t, old.Digest, x.db.Client.HcmPerEvidence.GetX(x.ctx, old.ID).Digest)
	confirmRevisedNames28(t, v)
}

// confirmRevisedNames28 按送审读取路径重建无候选组并比较本代摘要。
func confirmRevisedNames28(t *testing.T, v *intake0035) {
	tx, err := v.db.Client.Tx(v.ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	op := perstore.Takeover{Docket: v.d, InProgress: data.FirstDockets}
	require.NoError(t, op.ReadNames(v.ctx, tx))
	frozen, err := op.FrozenNames(v.ctx, tx)
	require.NoError(t, err)
	match := perstore.FirstMatch{Outcome: "NONE", Source: frozen.Source, Version: frozen.Version}
	require.NoError(t, op.ConfirmNames(v.ctx, tx, match, frozen))
}
