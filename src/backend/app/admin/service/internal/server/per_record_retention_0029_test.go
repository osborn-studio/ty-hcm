// 只控制合成资料到期结论，撤用和清除走仓储两次重查，原号与工资卡均由正式建档写入。
package server_test

import (
	"context"
	"crypto/rand"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/app/admin/service/internal/per"
)

// expiredPair29 只对已调用的单份合成材料设置 0055 到期结果。
type expiredPair29 struct {
	key     int64            // 实际密文
	stages  []string         // 两次事务的回执
	journal *journalServer56 // 独立连续事件副本，复用正式清除测试的合成提供方
}

// Classify 模拟计期结论，不改任何已建工作、期间或资料行。
func (*expiredPair29) Classify(_ context.Context, _ *ent.Tx, uses []data.PurgeUse) (map[data.PurgeUse]data.PurgeDecision, error) {
	out := map[data.PurgeUse]data.PurgeDecision{}
	for _, u := range uses {
		out[u] = data.PurgeExpired
	}
	return out, nil
}

// guard 仅已指定的实际封存件通过其合成副本清单核对。
func (w *expiredPair29) guard(_ context.Context, _ *ent.Tx, k per.PurgeKey) (per.PurgeScope, error) {
	return per.PurgeScope{Certificate: k.ID == w.key, Verified: true}, nil
}

// record 独立复制本件用途后回读水位和批次，成功才计入先封后清断言。
func (w *expiredPair29) record(ctx context.Context, tx *ent.Tx, e data.PurgeEvent) error {
	latest, err := w.journal.Current(ctx, tx, e.Key.Tenant)
	if err != nil || len(e.Revoked) > 16 {
		return data.ErrPurgePending
	}
	// 本例用途不超过单批，副本不得共享事务内撤用切片。
	e.Part, e.Total, e.Through = 1, 1, latest+1
	e.Revoked = slices.Clone(e.Revoked)
	if _, err = w.journal.Append(ctx, tx, e); err != nil {
		return err
	}
	if err = data.PurgeVerifyRecord(w.journal)(ctx, tx, e); err != nil {
		return err
	}
	w.stages = append(w.stages, e.Stage)
	return nil
}

// expirePair29 同密文所有用途一并核定，仅清除一次。
func expirePair29(t *testing.T, x *formal0037, id int64) {
	t.Helper()
	row := x.db.Client.HcmPerSecret.GetX(x.ctx, id)
	w := &expiredPair29{key: id, journal: newJournalServer56()}
	r := data.PurgeRepo{Store: x.store, Guard: w.guard, Record: w.record, Clock: w, Journal: w.journal, Inventory: w.journal}
	key, err := r.Seal(x.ctx, data.SecretRef{ID: id, Tenant: row.TenantID, Version: row.Version, UID: row.UID, Item: row.Item})
	require.NoError(t, err)
	_, err = r.Prepare(x.ctx, key)
	require.NoError(t, err)
	require.Equal(t, []string{"SEALED", "PURGED"}, w.stages)
	require.Equal(t, "PURGED", x.db.Client.HcmPerSecret.GetX(x.ctx, id).EraseState)
}

// activePair29 从资料主键反查实际在用版本，测试不写入现值或用途。
func activePair29(x *formal0037, id int64, field string) *ent.HcmPerProfile {
	return x.db.Client.HcmPerProfile.Query().Where(p.PersonID(id), p.FieldCode(field), p.ActiveUntilIsNil()).OnlyX(x.ctx)
}

// TestPER0029FormalPurged 清除双方证件后，旧号不可再查，仅核临时出示的号码和逐份证明。
func TestPER0029FormalPurged(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pairCatalog29})
	a, b := pairPeople29(t, x)
	pairOffice29(t, x)
	expirePair29(t, x, *activePair29(x, a.ID, "ID").SecretID)
	expirePair29(t, x, *activePair29(x, b.ID, "ID").SecretID)
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成归属核对", "requestId": rand.Text()}
	draft := x.reader.call(t, pairPath29+"open", q, 200)
	sent := purgedReview29(t, x.reader, draft, "SUBMIT")
	ap := purgedReview29(t, x.checker, sent, "APPROVE")
	got := approvalConfirm(t, x.checker, entryAction(ap, "DISPATCH"))
	require.Equal(t, "APPLIED", got["execution"])
	require.Equal(t, "MERGED", x.db.Client.HcmPerPerson.GetX(x.ctx, a.ID).State)
}

// purgedReview29 原件不可用时不能读旧号，命中一侧标记仍要核实另一侧证明。
func purgedReview29(t *testing.T, f *fixture, r object, action string) object {
	t.Helper()
	target := object{"caseId": r["caseId"], "revisionId": r["revisionId"]}
	z := f.call(t, pairPath29+"inspect", target, 200)
	require.NotEqual(t, "AVAILABLE", z["fromUse"])
	require.NotEqual(t, "AVAILABLE", z["toUse"])
	f.call(t, pairPath29+"identity", target, 403)
	q := approvalAction(r, action)
	a := object{"verified": true, "register": true, "history": true}
	b := object{"verified": true, "register": true, "history": true}
	body := object{"action": q, "items": z["items"], "basis": z["basis"], "from": a, "to": b, "documentKind": "CN_ID", "temporaryNumber": document0037(1), "selected": "RECORD_ONLY"}
	// 经办和终审都必须独立查明未命中的那一份。
	f.call(t, pairPath29+"review", body, 409)
	b["linkProof"] = true
	pv := f.call(t, pairPath29+"review", body, 200)
	q["requestId"], q["proof"] = rand.Text(), pv["proof"]
	return f.call(t, pairPath29+"review", body, 200)
}
