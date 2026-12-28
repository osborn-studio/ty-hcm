// 联测已安装保护下的真实密文、查看记录、识别归属和先封后删。
package localdb

import (
	"bytes"
	"context"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/testdata/purgefixture"
)

// readAndCheck 授权替身放行时，错误用户和绑定仍须被查阅外键挡住。
func (f *materialFixture) readAndCheck(t *testing.T, a data.UploadedAsset, raw []byte) {
	q := data.SecretRead{Ref: a.Ref, Book: 1, Scope: f.use().Scope, User: 32, Binding: 31, Purpose: "DETAIL"}
	if b, err := f.store.Read(f.ctx, q); err == nil || len(b) != 0 {
		t.Fatal("不匹配的查看主体取得了原件")
	}
	q.User = 31
	b, err := f.store.Read(f.ctx, q)
	defer clear(b)
	if err != nil || !bytes.Equal(b, raw) {
		t.Fatal("查看及真实查阅记录未提交")
	}
	// 查阅历史不可更新或删除。
	log := f.db.Client.HcmPerViewLog.Query().OnlyX(f.ctx)
	if f.db.Client.HcmPerViewLog.DeleteOneID(log.ID).Exec(f.ctx) == nil {
		t.Fatal("查阅历史可删除")
	}
}

// recognition 只模拟未接入的真实身份和字段依据。
func (f *materialFixture) recognition(a data.UploadedAsset) (data.RecognitionRepo, per.PhotoRequest) {
	j := per.PhotoRequest{Tenant: 1, Book: 1, Revision: 6, Generation: 1, Engine: "synthetic"}
	j.PhotoVersion = per.PhotoVersion{Field: per.IDName, Asset: a.ID, Edition: a.Edition, Basis: materialDigest([]byte("synthetic-basis"))}
	r := data.RecognitionRepo{Store: f.store, Lease: time.Minute}
	r.Guard = func(context.Context, *ent.Tx, data.RecognitionAccess) (data.RecognitionTarget, error) {
		return data.RecognitionTarget{Job: j, Asset: a, Use: f.use(), User: 31, Member: 31, Binding: 31, Actor: "synthetic",
			Target: per.PhotoTarget{Field: per.IDName, Value: "合成值"}}, nil
	}
	return r, j
}

// recognize 真实领取、取图、密封读数，不启动引擎或代替人工审批。
func (f *materialFixture) recognize(t *testing.T, a data.UploadedAsset, raw []byte) {
	r, j := f.recognition(a)
	l, err := r.Claim(f.ctx, j)
	if err != nil {
		t.Fatal("领取失败", err)
	}
	body, err := r.Photo(f.ctx, l)
	defer clear(body)
	if err != nil || !bytes.Equal(body, raw) {
		t.Fatal("取图失败", err)
	}
	// 读数必须来自实际取图的同一领取版本。
	h, err := r.Finish(f.ctx, l, per.Observation{Text: "合成误读"})
	if err != nil || h.Result != per.Different {
		t.Fatal("识别记录未关联", err)
	}
}

// purge 清除底件不删除历史引用、识别、核实和其他用途的密文。
func (f *materialFixture) purge(t *testing.T, a data.UploadedAsset) {
	journal := &materialJournal{}
	p := data.PurgeRepo{Store: f.store, Clock: f, Journal: journal, Record: journal.record, Inventory: purgefixture.Inventory{}}
	p.Guard = func(context.Context, *ent.Tx, per.PurgeKey) (per.PurgeScope, error) {
		return per.PurgeScope{Certificate: true, Verified: true}, nil
	}
	// 只有已过期的原件可进入封闭和清除。
	f.decision = data.PurgeExpired
	k, err := p.Seal(f.ctx, a.Ref)
	if err != nil || k.Epoch != 1 {
		t.Fatal("封闭失败", err)
	}
	order, err := p.Prepare(f.ctx, k)
	if err != nil || order.Action != per.PurgeDone {
		t.Fatal("清除失败", err)
	}
	f.history(t, a)
}

// materialJournal 只为当前单企业、单线程测试独立保存清除事件。
type materialJournal struct {
	events []data.PurgeEvent // 按连续水位排序，初始水位为一。
}

// Current 按已复制的事件数回读水位。
func (j *materialJournal) Current(context.Context, *ent.Tx, int64) (int64, error) {
	return int64(len(j.events)) + 1, nil
}

// record 本例只有一份原件用途，按单批写入后走正式回读校验。
func (j *materialJournal) record(ctx context.Context, tx *ent.Tx, e data.PurgeEvent) error {
	latest, _ := j.Current(ctx, tx, e.Key.Tenant)
	e.Part, e.Total, e.Through = 1, 1, latest+1
	if _, err := j.Append(ctx, tx, e); err != nil {
		return err
	}
	return data.PurgeVerifyRecord(j)(ctx, tx, e)
}

// Append 副本不能共享清除事务的撤用清单。
func (j *materialJournal) Append(ctx context.Context, tx *ent.Tx, e data.PurgeEvent) (int64, error) {
	latest, _ := j.Current(ctx, tx, e.Key.Tenant)
	if e.Through != latest+1 || len(e.Revoked) > 16 {
		return 0, data.ErrPurgePending
	}
	e.Revoked = slices.Clone(e.Revoked)
	j.events = append(j.events, e)
	return e.Through, nil
}

// Confirm 只回读本件本代的指定版本、阶段和水位。
func (j *materialJournal) Confirm(_ context.Context, _ *ent.Tx, q data.PurgeReceipt) ([]data.PurgeEvent, error) {
	var out []data.PurgeEvent
	for _, e := range j.events {
		if e.Key != q.Key || q.Version != 0 && q.Version != e.Version || q.Stage != "" && q.Stage != e.Stage || q.Through != 0 && q.Through != e.Through {
			continue
		}
		e.Revoked = slices.Clone(e.Revoked)
		out = append(out, e)
	}
	return out, nil
}

// history 不可变的原件和查阅仍能回溯。
func (f *materialFixture) history(t *testing.T, a data.UploadedAsset) {
	db := f.db.Client
	if db.HcmPerViewLog.Query().CountX(f.ctx) != 2 || db.HcmPerAsset.Query().CountX(f.ctx) != 1 ||
		db.HcmPerSecret.GetX(f.ctx, a.Ref.ID).EraseState != "PURGED" {
		t.Fatal("清除后引用断开")
	}
}
