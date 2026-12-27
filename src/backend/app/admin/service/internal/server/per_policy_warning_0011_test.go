// 资格和人数都取真实账户与自然人归并结果，提示只保留固定代码与步骤。
package server_test

import (
	"encoding/json"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/pkg/entgo/viewer"
)

// requireWarnings11 核对固定顺序、完整字段及缺省空提示，不能将姓名、人数或账号写进提示。
func requireWarnings11(t *testing.T, r *directory.PolicyReceipt, expected string) {
	t.Helper()
	raw, err := json.Marshal(r.Warnings)
	ensure(t, err)
	if string(raw) != expected {
		t.Fatal("人数或替补提示与真实资格不符")
	}
}

// TestPER0011RuleReplay 独立复核通过后撤销候选审批权，原配置受理仍回读当时的无替补提示。
func TestPER0011RuleReplay(t *testing.T) {
	a := ruleOffice11(t)
	q := a.routeDecision11(t, object{"mode": "PERSON", "personKey": "m2"})
	checker := configActor11(t, a.checker)
	r, err := checker.ConfigurePolicy(t.Context(), q)
	ensure(t, err)
	const want = `[{"code":"PER_POLICY_NO_BACKUP","step":1}]`
	requireWarnings11(t, r, want)
	a.checkReceipt11(t, q.Request, want)
	// 改变原审批人的现时资格，不收走独立的配置核准权。
	revokePolicy11(t, a, a.grant)
	before := a.policyWrites11(t)
	again, err := checker.ConfigurePolicy(t.Context(), q)
	ensure(t, err)
	requireWarnings11(t, again, want)
	if again.ID != r.ID || a.policyWrites11(t) != before {
		t.Fatal("回读改写受理或原政策")
	}
}

// checkReceipt11 事件中非敏感回执保留原提示，供原号回查，不从最新授权重算。
func (a *approvalEnv) checkReceipt11(t *testing.T, key, want string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	cmd := db.HcmCommand.Query().Where(hcmcommand.RequestKey(key)).OnlyX(ctx)
	ev := db.HcmEvent.Query().Where(hcmevent.CommandID(cmd.ID)).OnlyX(ctx)
	var v struct {
		Receipt []directory.PolicyWarning // 仅有公开的提示码和步骤号。
	}
	ensure(t, json.Unmarshal(ev.Details, &v))
	requireWarnings11(t, &directory.PolicyReceipt{Warnings: v.Receipt}, want)
}

// TestPER0011RoleBackup 同一步两位不同自然人可替补，不应误报缺员。
func TestPER0011RoleBackup(t *testing.T) {
	a := ruleOffice11(t)
	a.approvalAgent(t, "approve")
	role := role0015(t, a)
	q := a.routeDecision11(t, object{"mode": "ROLE", "roleId": role})
	r, err := configActor11(t, a.checker).ConfigurePolicy(t.Context(), q)
	ensure(t, err)
	requireWarnings11(t, r, "null")
}

// TestPER0011PlainReplay 老格式事件的 Receipt 为空，重放只返原号，不补算任何提示。
func TestPER0011PlainReplay(t *testing.T) {
	a := ruleOffice11(t)
	r, err := configActor11(t, a.reader).ConfigurePolicy(t.Context(), configDraft11(t, a))
	ensure(t, err)
	q := policyDecision11(t, a, r.ID, 0)
	checker := configActor11(t, a.checker)
	original, err := checker.ConfigurePolicy(t.Context(), q)
	ensure(t, err)
	a.checkReceipt11(t, q.Request, "null")
	before := a.policyWrites11(t)
	replay, err := checker.ConfigurePolicy(t.Context(), q)
	ensure(t, err)
	if original.ID != replay.ID || replay.Warnings != nil || original.Warnings != nil || before != a.policyWrites11(t) {
		t.Fatal("无提示的旧受理被改写")
	}
}

// TestPER0011AliasBackup 两个有资格的业务账号归并为同一自然人，不构成互为替补。
func TestPER0011AliasBackup(t *testing.T) {
	a := ruleOffice11(t)
	a.approvalAgent(t, "approve")
	role := role0015(t, a)
	a.completeEntry(t, true)
	a.mergeAccounts11(t, "m3", "m2")
	q := a.routeDecision11(t, object{"mode": "ROLE", "roleId": role})
	r, err := configActor11(t, a.checker).ConfigurePolicy(t.Context(), q)
	ensure(t, err)
	requireWarnings11(t, r, `[{"code":"PER_POLICY_NO_BACKUP","step":1}]`)
}

// mergeAccounts11 沿用目录中真实账号的两个历史自然人键，核准归并后仍保留完整绑定。
func (a *approvalEnv) mergeAccounts11(t *testing.T, alias, canonical string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	revision := db.HcmRevision.Query().OnlyIDX(ctx)
	makePerson := func(key string) *ent.HcmPerPersonCreate {
		return db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(revision).
			SetPersonKey(key).SetPersonNo("P-" + key).SetDisplayName("审批人员").SetProofRef("alias")
	}
	root := makePerson(canonical).SetState("ACTIVE").SaveX(ctx)
	makePerson(alias).SetState("MERGED").SetCanonicalID(root.ID).ExecX(ctx)
}
