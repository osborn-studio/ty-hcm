// 多人合成原件与获准拆出的独立副本用真实密文及 archive_map 关联。
package data

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
)

// splitSource56 同一原件既含离职到期工作，又含另一人办理中的申请。
func splitSource56(t *testing.T) (*trial56, SecretUse) {
	f := overdue55(t)
	f.seedApplication55(t, 5, "DRAFT", "FILL")
	db, ctx := f.repo.Store.DB, f.ctx
	other := f.second(t)
	use := use19()
	use.Subject, use.Case, use.Scope, use.Due = "second", 5, other.Scope, nil
	doc := db.HcmPerDocket.Query().Where(d.CaseID(5)).OnlyX(ctx)
	db.HcmRevision.UpdateOneID(doc.RevisionID).SetSubjectKey(use.Subject).ExecX(ctx)
	doc.Update().SetSubjectKey(use.Subject).ExecX(ctx)
	// 首次没有拆清证据，外部即便误报保全也必须整件拒读。
	db.HcmPerRetention.UpdateOneID(f.keep).SetCaseID(5).SetSubjectKey(use.Subject).ClearDueAt().ExecX(ctx)
	f.scope.Mixed, f.scope.Preserved = true, true
	denied19(t, ctx, f.repo.Store, other)
	f.stillMixed56(t)
	return f, use
}

// stillMixed56 未经保全核验不能擦除，且所有原用途都要封闭。
func (f *trial56) stillMixed56(t *testing.T) {
	t.Helper()
	key, err := f.repo.Seal(f.ctx, f.q.Ref)
	open := f.repo.Store.DB.HcmPerRetention.Query().Where(u.SecretID(f.q.Ref.ID), u.State("OPEN")).ExistX(f.ctx)
	if err != nil || open || key.Epoch != 0 || !f.hasCipher() {
		t.Fatal("保全未核清即撤除或未关闭整件", err)
	}
}

// splitCopy56 已授权的隔离拆件方独立写入合成数据，记录源用途、版号和摘要。
func (f *trial56) splitCopy56(t *testing.T, use SecretUse) SecretRead {
	tx, err := f.repo.Store.DB.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	if err = lockUseJob(f.ctx, tx, 1, f.q.Ref.ID); err != nil {
		t.Fatal(err)
	}
	ref, err := f.repo.Store.Write(f.ctx, tx, SecretWrite{Use: use, Item: "ID", Kind: "PASSPORT", Plain: []byte("synthetic-second")})
	if err != nil {
		t.Fatal(err)
	}
	// 映射与独立密文同时提交。
	f.mapCopy56(tx, ref, use)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	q := f.q
	q.Ref, q.Scope = ref, use.Scope
	return q
}

// mapCopy56 一开始给错原件摘要，必须阻止切换。
func (f *trial56) mapCopy56(tx *ent.Tx, ref SecretRef, use SecretUse) {
	old := tx.HcmPerSecret.GetX(f.ctx, f.q.Ref.ID)
	tx.HcmPerArchiveMap.Create().SetTenantID(1).SetObjectKind("MIXED").SetRowID(old.ID).SetEdition(old.Version).
		SetFieldCode(fmt.Sprintf("ID.%d", f.keep)).SetOriginalDigest(sumText([]byte("wrong"))).SetProofRef("approved-split").
		SetSecretID(ref.ID).SetState("MOVED").SetCommandID(use.Command).ExecX(f.ctx)
}

// TestPER0056Preserve 保全他人的独立用途，错误摘要与损坏副本均不得授权删除。
func TestPER0056Preserve(t *testing.T) {
	f, use := splitSource56(t)
	original := f.row()
	q := f.splitCopy56(t, use)
	f.stillMixed56(t)
	db, ctx := f.repo.Store.DB, f.ctx
	db.HcmPerArchiveMap.Update().SetOriginalDigest(original.Digest).ExecX(ctx)
	f.approved56(q)
	key := f.seal(t)
	// 删前再次检查独立副本，故障只停删。
	copy := db.HcmPerSecret.GetX(ctx, q.Ref.ID)
	copy.Update().SetDigest(sumText([]byte("damaged"))).ExecX(ctx)
	f.paused(t, key)
	copy.Update().SetDigest(copy.Digest).ExecX(ctx)
	f.finishInline(t, key, original)
	body, err := f.repo.Store.Read(ctx, q)
	defer clear(body)
	if err != nil || string(body) != "synthetic-second" {
		t.Fatal("保全副本不可用", err)
	}
}

// TestPER0056PreserveProductionGuard 生产守卫不预置保全标志，只有真实核对副本后才能撤用。
func TestPER0056PreserveProductionGuard(t *testing.T) {
	f, use := splitSource56(t)
	// 使用真实生产守卫和合成连续副本，不从夹具读取保全标志。
	f.scope.Preserved = false
	f.productionGuard56()
	original := f.row()
	if key, err := f.repo.Seal(f.ctx, f.q.Ref); err != nil || key.Epoch != 0 || !f.hasCipher() {
		t.Fatal("无真实副本仍封闭清除", err)
	}
	q := f.splitCopy56(t, use)
	// 错误摘要副本尚未核对通过，即使生产守卫也不得撤用。
	if key, err := f.repo.Seal(f.ctx, f.q.Ref); err != nil || key.Epoch != 0 || !f.hasCipher() {
		t.Fatal("伪造副本仍授权清除", err)
	}
	db, ctx := f.repo.Store.DB, f.ctx
	db.HcmPerArchiveMap.Update().SetOriginalDigest(original.Digest).ExecX(ctx)
	f.approved56(q)
	f.finishInline(t, f.seal(t), original)
	body, err := f.repo.Store.Read(ctx, q)
	defer clear(body)
	if err != nil || string(body) != "synthetic-second" {
		t.Fatal("真实独立副本未保全", err)
	}
}

// productionGuard56 以合成的连续副本装配真实清除守卫。
func (f *trial56) productionGuard56() {
	journal := &batchJournal56{latest: 1}
	row := f.row()
	key := per.PurgeKey{Tenant: 1, ID: row.ID, UID: row.UID, Item: row.Item}
	e := PurgeEvent{Key: key, Version: row.Version, Stage: "MIXED", Part: 1, Total: 1, Through: 1}
	for _, use := range f.repo.Store.DB.HcmPerRetention.Query().Where(u.SecretID(row.ID)).AllX(f.ctx) {
		e.Revoked = append(e.Revoked, PurgeUse{1, use.ID, use.Version - 1})
	}
	journal.events = []PurgeEvent{e}
	f.repo.Guard = purgeGuardWith(journal, false)
	f.repo.Journal = journal
	f.repo.Record = purgeRecordWith(journal)
}

// TestPER0056MissingApproval 只有非空凭证字符串与可读副本，未核准切换时必须保留原件。
func TestPER0056MissingApproval(t *testing.T) {
	f, use := splitSource56(t)
	f.productionGuard56()
	f.splitCopy56(t, use)
	f.repo.Store.DB.HcmPerArchiveMap.Update().SetOriginalDigest(f.row().Digest).ExecX(f.ctx)
	f.stillMixed56(t)
}

// approved56 仅合成用例另行核定拆件目标，生产表没有独立审批摘要及办理引用切换记录。
func (f *trial56) approved56(q SecretRead) {
	target := f.repo.Store.DB.HcmPerSecret.GetX(f.ctx, q.Ref.ID)
	approved := f.row()
	f.repo.verifySplit = func(_ context.Context, _ *ent.Tx, v splitClaim) bool {
		return v.Mapping.ProofRef == "approved-split" && v.Source.UID == approved.UID && v.Mapping.Edition == approved.Version &&
			v.Use.ID == f.keep && v.Use.ScopeKey == q.Scope && v.Target.UID == target.UID && v.Target.Version == target.Version && v.Target.Digest == target.Digest
	}
}

// TestPER0056MixedAllExpired 全部用途明确到期且无暂缓时，不再有需要拆出保留的份额。
func TestPER0056MixedAllExpired(t *testing.T) {
	f, _ := splitSource56(t)
	f.productionGuard56()
	f.repo.Clock = clock56(PurgeExpired)
	original := f.row()
	f.finishInline(t, f.seal(t), original)
}

// checkedSplit56 用独立测试核准方保存源版本及已切换的目标。
func checkedSplit56(t *testing.T) *trial56 {
	f, use := splitSource56(t)
	q := f.splitCopy56(t, use)
	f.repo.Store.DB.HcmPerArchiveMap.Update().SetOriginalDigest(f.row().Digest).ExecX(f.ctx)
	f.approved56(q)
	f.scope.Preserved = false
	return f
}

// TestPER0056MixedExternalRetry 登记意图和回封都升版，拆分依据必须仍取封底前的版本。
func TestPER0056MixedExternalRetry(t *testing.T) {
	f := checkedSplit56(t)
	guard := f.repo.Guard
	f.productionGuard56()
	f.repo.Guard = guard
	key := f.external(t)
	// 同代首次明确拒绝，二次重试须重新核实并完成。
	for _, result := range []per.PurgeResult{per.PurgeRefused, per.PurgeAbsent} {
		order, err := f.repo.Prepare(f.ctx, key)
		if err != nil || f.repo.BeforeSend(f.ctx, order) != nil {
			t.Fatal("外删复核遗失原版本", err)
		}
		if err = f.repo.Confirm(f.ctx, order, result); err != nil {
			t.Fatal(err)
		}
	}
	if f.row().EraseState != "PURGED" {
		t.Fatal("回封后未能重新完成外删")
	}
}

// TestPER0056MixedRestore 独立核准证据仍在时允许从已撤权的旧混件快照复清。
func TestPER0056MixedRestore(t *testing.T) {
	f := checkedSplit56(t)
	f.productionGuard56()
	original := f.row()
	key := f.seal(t)
	f.finishInline(t, key, original)
	journal := f.repo.Journal.(*batchJournal56)
	proof := &RestoreProof{Through: journal.latest, Prior: journal.events[0].Revoked, Seal: journal.events[1], Receipt: journal.events[2]}
	f.row().Update().SetVersion(original.Version).SetEraseState("OPEN").SetEraseEpoch(0).ClearPurgedAt().SetCipher(*original.Cipher).ExecX(f.ctx)
	f.repo.Record = PurgeVerifyRecord(journal)
	if err := f.recovery56(proof, proof.Through).Reclean(f.ctx, key); err != nil || f.hasCipher() {
		t.Fatal("已保全混件不能复清", err)
	}
}
