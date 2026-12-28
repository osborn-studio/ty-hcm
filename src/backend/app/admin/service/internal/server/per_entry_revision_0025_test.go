// P51、P74 通过送审、退回和撤回 HTTP 检查真实密封表单随修订换版。
package server_test

import (
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPER0025RevisionHTTP 两条结束原审批的路径都要保留旧版，当前提交重新绑定到新原稿。
func TestPER0025RevisionHTTP(t *testing.T) {
	for _, action := range []string{"WITHDRAW", "RETURN"} {
		t.Run(action, func(t *testing.T) {
			a, d, out := pendingMaterial25(t)
			q, actor := approvalAction(out, action), a.reader
			if action == "RETURN" {
				q["reason"], actor = "核实到岗日期", a.checker
			}
			approvalConfirm(t, actor, q)
			checkRevision25(t, a, d)
		})
	}
}

// pendingMaterial25 通过正式企业的原件仓储发单，送审时可复核核准安排和已签署的受控字段。
func pendingMaterial25(t *testing.T) (*approvalEnv, *ent.HcmPerDocket, object) {
	t.Helper()
	x := startFormal0037(t)
	v := x.fillFormal0037(t, formalApplicant0037{})
	d := x.db.Client.HcmPerDocket.GetX(x.ctx, v.d.ID)
	return v.approvalEnv, d, approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
}

// checkRevision25 旧版单独留证，换版引用同一资料，不复制密文或重置原截止。
func checkRevision25(t *testing.T, a *approvalEnv, d *ent.HcmPerDocket) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	now := db.HcmPerDocket.GetX(ctx, d.ID)
	require.NotEqual(t, d.RevisionID, now.RevisionID)
	var content data.FormContent
	require.NoError(t, json.Unmarshal(now.Form, &content))
	require.Equal(t, now.RevisionID, content.Revision)
	ev := db.HcmPerEvidence.Query().Where(e.RevisionID(d.RevisionID), e.EventKey("ENTRY_REVISE")).OnlyX(ctx)
	require.JSONEq(t, string(d.Form), string(ev.Basis))
	// 核对归单、主体、账套和原密文号均一致，不能仅改内层修订标志。
	id := content.Fields["phone"].Ref
	uses := db.HcmPerRetention.Query().Where(u.SecretID(id), u.SubjectKey(d.SubjectKey), u.BookID(d.BookID), u.CaseID(d.CaseID)).Order(ent.Asc("id")).AllX(ctx)
	require.Len(t, uses, 2)
	require.Equal(t, fmt.Sprintf("entry/%d/phone", d.RevisionID), uses[0].ScopeKey)
	require.Equal(t, fmt.Sprintf("entry/%d/phone", now.RevisionID), uses[1].ScopeKey)
	require.Equal(t, uses[0].DueAt, uses[1].DueAt)
}
