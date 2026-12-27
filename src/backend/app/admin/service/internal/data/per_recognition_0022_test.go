// 在隔离模式串接分块、合件、识别领取和逐项核验。
package data

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// scene22 仅用于替代尚未合并的上游授权和字段修订。
type scene22 struct {
	repo   RecognitionRepo   // 真实识别仓储
	ctx    context.Context   // 测试事务
	target RecognitionTarget // 模拟锁内目标
	image  []byte            // 合成像素
	denied bool              // 撤销上游权限
}

// setup22 以 0020 的受控分块和合件建立本次照片。
func setup22(t *testing.T) *scene22 {
	r, ctx, _ := fixture20(t)
	r.Store = repo19(t, r.Store.DB, keys19("TEMP", "ASSET", "READING", "REASON"))
	f := &scene22{ctx: ctx, image: image20(t)}
	p := send20(t, ctx, r, f.image)
	a, err := r.Attach(ctx, p, adopt20())
	if err != nil {
		t.Fatal(err)
	}
	seedRevision22(t, ctx, r.Store.DB)
	// 引擎和字段摘要均为合成配置。
	v := per.PhotoVersion{Field: per.IDName, Asset: a.ID, Edition: a.Edition, Basis: strings.Repeat("b", 64)}
	j := per.PhotoRequest{PhotoVersion: v, Tenant: 1, Book: 2, Revision: 6, Generation: 1, Engine: "synthetic-1"}
	f.target = RecognitionTarget{Job: j, Asset: a, Use: adopt20().Use, User: 7, Member: 3, Binding: 9, Actor: "synthetic",
		Target: per.PhotoTarget{Field: per.IDName, Value: "合成姓名甲"}}
	f.repo = RecognitionRepo{Store: r.Store, Guard: f.guard, Lease: time.Minute}
	return f
}

// guard 实际业务复核由第二批提供，测试可在处理期间换版或撤权。
func (f *scene22) guard(context.Context, *ent.Tx, RecognitionAccess) (RecognitionTarget, error) {
	if f.denied {
		return RecognitionTarget{}, errors.New("拒绝")
	}
	return f.target, nil
}

// claim 领取当前项。
func (f *scene22) claim(t *testing.T) per.PhotoLease {
	t.Helper()
	l, err := f.repo.Claim(f.ctx, f.target.Job)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// TestPER0022Photo 取图须复核权限、版次和用途。查看记录还必须能定位原件。
func TestPER0022Photo(t *testing.T) {
	f := setup22(t)
	l := f.claim(t)
	if _, err := f.repo.Claim(f.ctx, l.Job); err == nil {
		t.Fatal("重复领取")
	}
	// 已领取不代表保有查看权。
	f.denied = true
	if body, err := f.repo.Photo(f.ctx, l); err == nil || len(body) != 0 {
		t.Fatal("撤权仍取图")
	}
	f.denied = false
	f.read(t, l)
	log := f.repo.Store.DB.HcmPerViewLog.Query().OnlyX(f.ctx)
	if log.AssetID == nil || *log.AssetID != l.Job.Asset || log.Purpose != "RECOGNITION" || log.Phase != "GRANTED" {
		t.Fatal("记录不能追溯")
	}
}

// read 取得本次真实查阅记录，确保迟到测试只改变目标版本。
func (f *scene22) read(t *testing.T, l per.PhotoLease) {
	t.Helper()
	image, err := f.repo.Photo(f.ctx, l)
	if err != nil || !bytes.Equal(image, f.image) {
		t.Fatal("取图失败")
	}
}

// TestPER0022Late 新版填写或照片替代后不得采纳旧结果。
func TestPER0022Late(t *testing.T) {
	f := setup22(t)
	l := f.claim(t)
	f.read(t, l)
	f.target.Job.Basis = strings.Repeat("c", 64)
	if _, err := f.repo.Finish(f.ctx, l, per.Observation{Text: "合成旧值"}); err == nil {
		t.Fatal("旧字段结果生效")
	}
	f.afterReplace(t)
}

// afterReplace 再领取新依据后替换原件。
func (f *scene22) afterReplace(t *testing.T) {
	newer := f.claim(t)
	f.read(t, newer)
	db := f.repo.Store.DB
	db.HcmPerAsset.UpdateOneID(newer.Job.Asset).SetSupersededAt(time.Now().UTC()).ExecX(f.ctx)
	if _, err := f.repo.Photo(f.ctx, newer); err == nil {
		t.Fatal("取到被替代照片")
		// 作废读数也不能产生新的密文依赖。
	}
	if _, err := f.repo.Finish(f.ctx, newer, per.Observation{Text: "旧"}); err == nil {
		t.Fatal("换照继续写入")
	}
	if db.HcmPerSecret.Query().CountX(f.ctx) != 1 {
		t.Fatal("无效识别持久化了读数")
	}
}

// TestPER0022Retry 停用后可重领，旧租约不能写，不产生自动审批。
func TestPER0022Retry(t *testing.T) {
	f := setup22(t)
	old := f.claim(t)
	h, err := f.repo.Finish(f.ctx, old, per.Observation{Unavailable: true})
	if err != nil || h.Result != per.NoReading {
		t.Fatal("未转人工")
	}
	// 重新识别换代，旧结果必须拒收。
	l := f.claim(t)
	if l.ID != old.ID || l.Version <= old.Version {
		t.Fatal("领取未换代")
	}
	if _, err = f.repo.Finish(f.ctx, old, per.Observation{Text: "合成迟到读数"}); err == nil {
		t.Fatal("旧领取仍能生效")
	}
	f.retryRead(t, l)
}

// retryRead 仅已重新领取并授权的识别读数可以采纳。
func (f *scene22) retryRead(t *testing.T, l per.PhotoLease) {
	if _, err := f.repo.Photo(f.ctx, l); err != nil {
		t.Fatal(err)
	}
	h, err := f.repo.Finish(f.ctx, l, per.Observation{Text: "合成误读"})
	if err != nil || h.Result != per.Different {
		t.Fatal("错误比对")
	}
	f.verifyReading(t)
}

// verifyReading 持久化只保存结论和密文引用。
func (f *scene22) verifyReading(t *testing.T) {
	db := f.repo.Store.DB
	row := db.HcmPerRecognition.Query().OnlyX(f.ctx)
	if row.ResultSecretID == nil || row.State != "DONE" || row.LeaseUntil != nil || db.HcmPerReview.Query().CountX(f.ctx) != 0 {
		t.Fatal("状态错误或自动形成结论")
	}
	// 读取合成密文验证与原图独立。
	secret := db.HcmPerSecret.GetX(f.ctx, *row.ResultSecretID)
	raw, err := f.repo.Store.Keys.verify(secret)
	if secret.Item != "READING" || err != nil || !bytes.Contains(raw, []byte("合成误读")) || bytes.Contains(*secret.Cipher, []byte("合成误读")) {
		t.Fatal("读数未密封")
	}
	if _, err = f.repo.Claim(f.ctx, f.target.Job); err == nil {
		t.Fatal("重复领已完成任务")
	}
}

// TestPER0022Lock 没有取得企业控制行不得调用识别守卫。
func TestPER0022Lock(t *testing.T) {
	f := setup22(t)
	f.repo.Guard = func(context.Context, *ent.Tx, RecognitionAccess) (RecognitionTarget, error) {
		t.Fatal("识别守卫先于统一锁执行")
		return RecognitionTarget{}, nil
	}
	blocked21(t, f.repo.Store.DB, f.ctx, func(ctx context.Context) error {
		_, err := f.repo.Claim(ctx, f.target.Job)
		return err
	})
}

// TestPER0022WrongAccount 防止回调给出另一人的核验依据。
func TestPER0022WrongAccount(t *testing.T) {
	f := setup22(t)
	f.target.User = 11
	if _, err := f.repo.Claim(f.ctx, f.target.Job); err == nil {
		t.Fatal("另一账号取得本次领取")
	}
}

// seedRevision22 实际锁定识别所关联的原单与修订，不借用后台任务。
func seedRevision22(t *testing.T, ctx context.Context, client *ent.Client) {
	t.Helper()
	db, err := client.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Rollback() }()
	c := db.HcmCase.Create().SetID(4).SetTenantID(1).SetBookID(2).SetCompanyKey("synthetic").SetBusinessCode("PER").SetObjectKey("subject").SaveX(ctx)
	db.HcmRevision.Create().SetID(6).SetTenantID(1).SetBookID(2).SetCaseID(c.ID).SetRevisionNo(c.CurrentNo).SetOwnerMemberID(3).
		SetOwnerBindingID(9).SetFormKey("entry").SetFormVersion("1").SetPayload([]byte("{}")).ExecX(ctx)
	if err = db.Commit(); err != nil {
		t.Fatal(err)
	}
}
