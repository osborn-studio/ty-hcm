// P51、P74 通过送审、退回和撤回 HTTP 检查真实密封表单随修订换版。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/perlog"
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

// pendingMaterial25 使用真实来源和实际审批人员，原单在提交前已有核准安排和手机密文。
func pendingMaterial25(t *testing.T) (*approvalEnv, *ent.HcmPerDocket, object) {
	t.Helper()
	a := approvalAt(t, originalCatalog0015, "4001")
	onboardFixture(t, a)
	draft := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	installPool0015(t, a.fixture)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	r := db.HcmRevision.Query().OnlyX(ctx)
	ensure(t, issueInput(t, a, r).issue14(ctx, nil))
	// 送审使用当前办理单和受限字段引用，不修改已批准版本。
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	form := revisionForm25(t, db, d)
	d = db.HcmPerDocket.UpdateOne(d).SetForm(form).SetStage("VERIFY").AddVersion(1).SaveX(ctx)
	asset0015(t, a, d)
	return a, d, approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
}

// revisionForm25 原件与字段留存只绑定当前原单的实际登记和公司。
func revisionForm25(t *testing.T, db *ent.Client, d *ent.HcmPerDocket) []byte {
	t.Helper()
	ctx, err := perlog.Begin(viewer.NewSystemViewerContext(t.Context()), "PERSONNEL")
	require.NoError(t, err)
	s := revisionStore25(t, d.TenantID)
	tx, err := db.Tx(ctx)
	require.NoError(t, err)
	cmd := tx.HcmPerInvolvement.Query().OnlyX(ctx).CommandID
	use := data.SecretUse{Tenant: d.TenantID, Book: d.BookID, Case: d.CaseID, Company: d.CompanyKey, Subject: d.SubjectKey, Command: cmd, Scope: "entry/offer"}
	offer, err := s.Write(ctx, tx, data.SecretWrite{Use: use, Item: "OFFER", Plain: []byte("合成安排")})
	require.NoError(t, err)
	// 本人表单形成的独立采用依据须随原单换版，期限不延长。
	use.Scope = fmt.Sprintf("entry/%d/phone", d.RevisionID)
	phone, err := s.Write(ctx, tx, data.SecretWrite{Use: use, Item: "PHONE", Plain: []byte("13800002525")})
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	f := data.FormContent{Revision: d.RevisionID, EntryRefs: data.EntryRefs{Offer: offer.ID}, Fields: map[string]data.FormValue{"phone": {Edition: 1, Ref: phone.ID, Source: "SELF"}}}
	raw, err := json.Marshal(f)
	require.NoError(t, err)
	return raw
}

// revisionStore25 用两份独立随机合成密钥通过正式密封接口写入。
func revisionStore25(t *testing.T, tenant int64) data.SecretRepo {
	t.Helper()
	var match [32]byte
	rand.Read(match[:])
	var keys []data.SecretKey
	for _, item := range []string{"OFFER", "PHONE"} {
		k := envelope.EnvelopeKeys{Tenant: tenant, Version: 1, MatchKey: match}
		rand.Read(k.SealKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
		keys = append(keys, data.SecretKey{Item: item, Keys: k})
	}
	ring, err := data.NewSecretKeys(keys)
	clear(keys)
	require.NoError(t, err)
	return data.SecretRepo{Keys: ring}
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
