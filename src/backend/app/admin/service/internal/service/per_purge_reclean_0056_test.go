// 恢复旧快照后只能凭库外连续清单复清，命令不得把旧开放时间当作仍可读取。
package service

import (
	"context"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// recleanCase56 已恢复快照和核验通过的合成外部进度。
type recleanCase56 struct {
	f       *dueFixture56
	proof   data.RestoreProof
	journal *journal56
	gate    func(context.Context) error
}

// recleanReady56 造出已恢复快照和核验通过的合成外部进度。
func recleanReady56(t *testing.T) *recleanCase56 {
	t.Helper()
	f := dueFacts56(t)
	f.write56(t)
	original, retention := f.restorable56()
	if _, err := f.runDue56(t); err != nil {
		t.Fatal(err)
	}
	proof := recleanProof56(retention, f.ref.UID)
	journal := newJournal56(proof.Through)
	journal.seed(proof.Seal, proof.Through-1)
	journal.seed(proof.Receipt, proof.Through)
	gate := func(context.Context) error { return nil }
	f.restore56(original, retention)
	return &recleanCase56{f: f, proof: proof, journal: journal, gate: gate}
}

// TestPER0056RecleanCommand 水位不足保持原快照，追平后复清，重复命令只回读原回执。
func TestPER0056RecleanCommand(t *testing.T) {
	c := recleanReady56(t)
	// 库外进度未追平时不得封闭或删除旧快照。
	blocked := PersonnelReclean{DB: c.f.db, Keys: c.f.keys, At: purgeDueAt, Proof: c.proof, Journal: newJournal56(c.proof.Through - 1), Gate: c.gate}
	if err := blocked.Run(c.f.ctx); err == nil || c.f.row56().EraseState != "OPEN" {
		t.Fatal("进度不足仍改动恢复件", err)
	}
	// 进度追平后按原事件复清。
	job := PersonnelReclean{DB: c.f.db, Keys: c.f.keys, At: purgeDueAt, Proof: c.proof, Journal: c.journal, Gate: c.gate}
	if err := job.Run(c.f.ctx); err != nil {
		t.Fatal("复清命令失败", err)
	}
	c.f.assertPurged56(t)
	// 重复命令只回读既有清除回执。
	if err := job.Run(c.f.ctx); err != nil {
		t.Fatal("重复复清未回读原回执", err)
	}
}

// TestPER0056RecleanRejects 无库外进度、无隔离门禁、回执缺失或隔离门禁失败均不得复清。
func TestPER0056RecleanRejects(t *testing.T) {
	base := recleanReady56(t)
	failGate := func(context.Context) error { return data.ErrPurgePending }
	// 每项只缺一种必需凭据，仍必须保持原开放快照。
	cases := []PersonnelReclean{
		{DB: base.f.db, Keys: base.f.keys, At: purgeDueAt, Proof: base.proof, Gate: base.gate},
		{DB: base.f.db, Keys: base.f.keys, At: purgeDueAt, Proof: base.proof, Journal: base.journal},
		{DB: base.f.db, Keys: base.f.keys, At: purgeDueAt, Proof: base.proof, Journal: newJournal56(base.proof.Through), Gate: base.gate},
		{DB: base.f.db, Keys: base.f.keys, At: purgeDueAt, Proof: base.proof, Journal: base.journal, Gate: failGate},
	}
	for i, c := range cases {
		// 单凭据缺失不得清除，原行必须保持 OPEN。
		if err := c.Run(base.f.ctx); err == nil || base.f.row56().EraseState != "OPEN" {
			t.Fatalf("情形 %d 无完整凭据仍复清", i)
		}
	}
}

// restorable56 保存旧快照的载体、版本和用途，仅用于模拟隔离恢复。
func (f *dueFixture56) restorable56() (*ent.HcmPerSecret, *ent.HcmPerRetention) {
	row := f.row56()
	if row.Cipher != nil {
		body := append([]byte(nil), (*row.Cipher)...)
		row.Cipher = &body
	}
	retention := f.db.HcmPerRetention.Query().Where().OnlyX(f.ctx)
	return row, retention
}

// recleanProof56 独立保管方提供同一封闭与清除事件的连续版本。
func recleanProof56(row *ent.HcmPerRetention, uid string) data.RestoreProof {
	key := per.PurgeKey{Tenant: 1, ID: row.SecretID, UID: uid, Item: "ASSET", Epoch: 1}
	use := data.PurgeUse{Tenant: 1, ID: row.ID, Version: row.Version}
	return data.RestoreProof{Through: 9,
		Seal:    data.PurgeEvent{Key: key, Stage: "SEALED", Version: 2, Revoked: []data.PurgeUse{use}},
		Receipt: data.PurgeEvent{Key: key, Stage: "PURGED", Version: 3}}
}

// restore56 将已清件恢复为封闭前快照，保留同一人员和用途身份。
func (f *dueFixture56) restore56(secret *ent.HcmPerSecret, retention *ent.HcmPerRetention) {
	f.db.HcmPerSecret.UpdateOneID(secret.ID).SetVersion(secret.Version).SetEraseState(secret.EraseState).SetEraseEpoch(secret.EraseEpoch).
		SetCipher(*secret.Cipher).ClearPurgedAt().ExecX(f.ctx)
	f.db.HcmPerRetention.UpdateOneID(retention.ID).SetVersion(retention.Version).SetState(retention.State).ClearClosedAt().ExecX(f.ctx)
}
