// 恢复旧快照后只能凭库外连续清单复清，命令不得把旧开放时间当作仍可读取。
package service

import (
	"context"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0056RecleanCommand 水位不足保持原快照，追平后复清，重复命令只回读原回执。
func TestPER0056RecleanCommand(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	original, retention := f.restorable56()
	if _, err := f.runDue56(t); err != nil {
		t.Fatal(err)
	}
	proof := recleanProof56(retention, f.ref.UID)
	journal := newJournal56(proof.Through)
	journal.seed(proof.Seal.Key, proof.Seal.Version, proof.Receipt.Version)
	gate := func(context.Context) error { return nil }
	f.restore56(original, retention)
	// 库外进度未追平时不得封闭或删除旧快照。
	blocked := PersonnelReclean{DB: f.db, Keys: f.keys, At: purgeDueAt, Proof: proof, Journal: journal, Gate: gate}
	blocked.Journal = newJournal56(proof.Through - 1)
	if err := blocked.Run(f.ctx); err == nil || f.row56().EraseState != "OPEN" {
		t.Fatal("进度不足仍改动恢复件", err)
	}
	if err := (PersonnelReclean{DB: f.db, Keys: f.keys, At: purgeDueAt, Proof: proof, Journal: journal, Gate: gate}).Run(f.ctx); err != nil {
		t.Fatal("复清命令失败", err)
	}
	f.assertPurged56(t)
	if err := (PersonnelReclean{DB: f.db, Keys: f.keys, At: purgeDueAt, Proof: proof, Journal: journal, Gate: gate}).Run(f.ctx); err != nil {
		t.Fatal("重复复清未回读原回执", err)
	}
}

// TestPER0056RecleanRejects 无库外进度、无隔离门禁、回执缺失或隔离门禁失败均不得复清。
func TestPER0056RecleanRejects(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	original, retention := f.restorable56()
	if _, err := f.runDue56(t); err != nil {
		t.Fatal(err)
	}
	proof := recleanProof56(retention, f.ref.UID)
	f.restore56(original, retention)
	good := newJournal56(proof.Through)
	good.seed(proof.Seal.Key, proof.Seal.Version, proof.Receipt.Version)
	gate := func(context.Context) error { return nil }
	cases := []PersonnelReclean{
		{DB: f.db, Keys: f.keys, At: purgeDueAt, Proof: proof, Gate: gate},
		{DB: f.db, Keys: f.keys, At: purgeDueAt, Proof: proof, Journal: good},
		{DB: f.db, Keys: f.keys, At: purgeDueAt, Proof: proof, Journal: newJournal56(proof.Through), Gate: gate},
		{DB: f.db, Keys: f.keys, At: purgeDueAt, Proof: proof, Journal: good, Gate: func(context.Context) error { return data.ErrPurgePending }},
	}
	for i, c := range cases {
		if err := c.Run(f.ctx); err == nil || f.row56().EraseState != "OPEN" {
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
