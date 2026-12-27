// 从切换后的空库发布真实合拆规则和双人核准的工作，不使用旧纠错政策。
package server_test

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
)

// pairCatalog29 三种独立资格覆盖门店和雇主，同一步的原号读取也必须在授权范围。
func pairCatalog29(rows []object) []object {
	stores := append([]object{}, rows[0]["objects"].([]object)...)
	for code, id := range map[string]string{"co1": "4051", "co2": "4052"} {
		stores = append(stores, object{"id": "org-" + code, "name": "公司" + code, "kind": "COMPANY", "key": id, "group": ""})
	}
	// 业务动作、步骤和字段目的分别核验。
	for _, action := range []string{"resolve", "resolution_approve", "resolution_execute"} {
		rows = append(rows, object{"id": "per." + action, "resource": "personnel", "action": action, "name": "档案归属" + action,
			"objects": stores, "profile": pairProfile29(action)})
	}
	return rows
}

// pairProfile29 处理方不会因执行权取得查阅两份证件号的资格。
func pairProfile29(action string) object {
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
	if action == "resolution_execute" {
		return object{"fields": fields, "states": []string{"READY", "CHECKING", "BLOCKED"}, "flow": "confirm", "node": "execute"}
	}
	fields["identity.number"] = []string{"read"}
	fields["name"] = []string{"read"}
	if action == "resolve" {
		fields["term"] = []string{"write"}
		return object{"fields": fields, "states": []string{"DRAFT"}, "flow": "submit", "node": "submit"}
	}
	return approvalProfile("approve", fields)
}

// pairOffice29 仅真实许可和双人配置核准可以产生可用规则。
func pairOffice29(t *testing.T, x *formal0037) *transferEnv {
	t.Helper()
	day, err := time.Parse(time.DateOnly, x.day)
	require.NoError(t, err)
	a := &transferEnv{termEnv: &termEnv{approvalEnv: x.approvalEnv, day: day, userID: x.maker.User.UserID}}
	a.companyUnit15(t, 4051, "co1")
	a.companyUnit15(t, 4052, "co2")
	for _, key := range []string{"a", "org-co1", "org-co2"} {
		pairGrant29(t, a, key)
	}
	d := x.routeConfig11(t, "resolution", []object{{"mode": "PERSON", "personKey": "m2", "step": 1, "qualification": "approve"}})
	x.confirmDraft11(t, x.maker, x.checkerHR, d)
	return a
}

// pairGrant29 两名不同自然人分别经办和批准，执行单独授予非经办人。
func pairGrant29(t *testing.T, a *transferEnv, key string) {
	t.Helper()
	a.transferGrant(t, a.userID, "resolve", key)
	a.transferGrant(t, a.account, "resolution_approve", key)
	// 保存最后一家公司的执行授权，供批准后撤权复验。
	a.grant = a.transferGrant(t, a.account, "resolution_execute", key)
}

// TestPER0029FormalOverlap 同公司当前两份在职时，即使原件完整且双方均获权也要拒绝。
func TestPER0029FormalOverlap(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pairCatalog29})
	pairOffice29(t, x)
	d := x.register0037(t)
	v, ap := x.approve0037(t, d)
	x.arrive0037(t, v, ap)
	db, ctx := x.db.Client, x.ctx
	people := db.HcmPerPerson.Query().Where(hcmperperson.State("ACTIVE")).AllX(ctx)
	require.Len(t, people, 2)
	// 必须到达双工作排重，不能在资格、原件或旧发布入口提前被拒。
	q := object{"kind": "MERGE", "fromNumber": people[1].PersonNo, "toNumber": people[0].PersonNo, "objectId": "a", "reason": "合成重复人员", "requestId": rand.Text()}
	n := db.HcmPerDocket.Query().CountX(ctx)
	x.reader.call(t, pairPath29+"open", q, 409)
	require.Equal(t, n, db.HcmPerDocket.Query().CountX(ctx))
	require.Zero(t, db.HcmPerResolution.Query().CountX(ctx))
}

// TestPER0029FormalExecutionLost 批准不能替代执行资格，丢失一家公司权限后不得沿用旧预览。
func TestPER0029FormalExecutionLost(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pairCatalog29})
	a, b := pairPeople29(t, x)
	office := pairOffice29(t, x)
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成撤权", "requestId": rand.Text()}
	draft := x.reader.call(t, pairPath29+"open", q, 200)
	sent := pairReview29(t, x.reader, draft, "SUBMIT")
	approved := pairReview29(t, x.checker, sent, "APPROVE")
	action := entryAction(approved, "DISPATCH")
	pv := x.checker.call(t, approvalPath+"preview", action, 200)
	// 只撤乙公司，不影响甲公司和审批授权。
	revokePolicy11(t, x.approvalEnv, office.grant)
	action["requestId"], action["proof"] = rand.Text(), pv["proof"]
	x.checker.call(t, approvalPath+"change", action, 403)
	require.Zero(t, x.db.Client.HcmPerResolution.Query().CountX(x.ctx))
	require.Nil(t, x.db.Client.HcmPerPerson.GetX(x.ctx, a.ID).CanonicalID)
	pairNumbers29(t, x, a.ID, b.ID)
}
