// 联测已安装保护下的真实密文、查看记录、识别归属和先封后删。
package localdb

import (
	"bytes"
	"context"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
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

// recognize 真实领取、取图、密封读数及人工说明，不启动引擎或代替审批。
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
	f.review(t, r, j)
}

// review 有差异必须另写人工核实和说明。
func (f *materialFixture) review(t *testing.T, r data.RecognitionRepo, j per.PhotoRequest) {
	d := per.PhotoReview{RequestKey: "review-22", Checked: true, Choice: "PASS", Reason: "合成说明"}
	if _, err := r.Review(f.ctx, j, d); err != nil || f.db.Client.HcmPerReview.Query().CountX(f.ctx) != 1 {
		t.Fatal("核实写入失败", err)
	}
}

// purge 清除底件不删除历史引用、识别、核实和其他用途的密文。
func (f *materialFixture) purge(t *testing.T, a data.UploadedAsset) {
	p := data.PurgeRepo{Store: f.store, Clock: f}
	p.Guard = func(context.Context, *ent.Tx, per.PurgeKey) (per.PurgeScope, error) {
		return per.PurgeScope{Certificate: true, Verified: true, Locations: per.AllPurgeLocations}, nil
	}
	p.Record = func(context.Context, *ent.Tx, data.PurgeEvent) error { return nil }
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

// history 不可变的原件和查阅仍能回溯。
func (f *materialFixture) history(t *testing.T, a data.UploadedAsset) {
	db := f.db.Client
	if db.HcmPerViewLog.Query().CountX(f.ctx) != 2 || db.HcmPerAsset.Query().CountX(f.ctx) != 1 ||
		db.HcmPerSecret.GetX(f.ctx, a.Ref.ID).EraseState != "PURGED" {
		t.Fatal("清除后引用断开")
	}
}
