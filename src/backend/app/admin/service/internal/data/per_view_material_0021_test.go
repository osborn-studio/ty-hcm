// 只核 0020 形成的单人副本，不猜测额外字段的可见性。
package data

import (
	"context"
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0021Mixed 含未核准字段时，即使人像面本身合规也不能返件。
func TestPER0021Mixed(t *testing.T) {
	f := originals21(t)
	info := []byte(`{"category":"ID_FRONT","extension":"png","extra":"BANK_CARD"}`)
	f.repo.Store.DB.HcmPerAsset.UpdateOneID(f.set.Files[0].ID).SetFieldSet(info).ExecX(f.ctx)
	f.denied(t, f.request(0))
}

// TestPER0021FailureScope 传输失败只能结束同一任务本次传送。
func TestPER0021FailureScope(t *testing.T) {
	f := originals21(t)
	key := f.start(t, 0)
	wrong := key
	wrong.Request.Route.Task++
	if f.repo.Failed(f.ctx, wrong) == nil || f.repo.Returned(f.ctx, key) != nil {
		t.Fatal("跨任务中断别人的传送")
	}
}

// TestPER0021Content 错标格式的密文不能交付，已提交的授准要跟一笔失败。
func TestPER0021Content(t *testing.T) {
	f := originals21(t)
	info := []byte(`{"category":"ID_FRONT","extension":"pdf"}`)
	f.repo.Store.DB.HcmPerAsset.UpdateOneID(f.set.Files[0].ID).SetFieldSet(info).ExecX(f.ctx)
	f.denied(t, f.request(0))
	rows := f.repo.Store.DB.HcmPerViewLog.Query().Order(v.ByID()).AllX(f.ctx)
	if len(rows) != 2 || rows[0].Phase != "GRANTED" || rows[1].Phase != "FAILED" || rows[0].ReadKey != rows[1].ReadKey {
		t.Fatal("验真失败没有留下同件记录")
	}
	f.require(t, false)
}

// TestPER0021Stale 在授权与传输后改变来源，旧键不可回执。
func TestPER0021Stale(t *testing.T) {
	f := originals21(t)
	key := f.start(t, 0)
	if f.repo.Returned(f.ctx, key) != nil {
		t.Fatal("合成件未传完")
	}
	base := f.grant
	for _, change := range changes21() {
		f.grant = base
		change(&f.grant)
		// 即使另获授权，拿旧键配上新任务或新身份也不得回执。
		key.Request = f.request(0)
		if f.repo.Shown(f.ctx, key) == nil {
			t.Fatal("回执跨来源")
		}
	}
	f.require(t, false)
}

// TestPER0021Replaced 一面传送中另一面失效，整套立即停用。
func TestPER0021Replaced(t *testing.T) {
	f := originals21(t)
	key := f.start(t, 0)
	f.repo.Store.DB.HcmPerAsset.UpdateOneID(f.set.Files[1].ID).SetSupersededAt(time.Now().UTC()).ExecX(f.ctx)
	if _, err := f.repo.Continue(f.ctx, key); err == nil || f.repo.Returned(f.ctx, key) == nil {
		t.Fatal("另一面已替换仍然返回")
	}
	f.denied(t, f.request(0))
}

// TestPER0021Pool 实际审批资格丧失时，通用字段授权仍在也不放行。
func TestPER0021Pool(t *testing.T) {
	f := originals21(t)
	key := f.start(t, 1)
	f.repo.Pool = func(context.Context, *ent.Tx, per.ViewGrant) error { return errors.New("synthetic") }
	if _, err := f.repo.Continue(f.ctx, key); err == nil || f.repo.Returned(f.ctx, key) == nil {
		t.Fatal("已离池仍然返回")
	}
	if f.repo.Failed(f.ctx, key) != nil {
		t.Fatal("被撤权未记录中断")
	}
	f.denied(t, f.request(0))
}

// TestPER0021DecisionExpiry 同意事务先核看再办其他事项，跨过来源截止也不能落决定。
func TestPER0021DecisionExpiry(t *testing.T) {
	f := originals21(t)
	f.grant.Until = time.Now().UTC().Add(2 * time.Second)
	f.view(t, 0)
	f.view(t, 1)
	tx, err := f.repo.Store.DB.Tx(f.ctx)
	if err != nil || f.repo.RequireViewed(f.ctx, tx, f.grant.Route) != nil {
		t.Fatal("有效核看未通过")
	}
	// 等到本次绝对截止点，不使用机器所在时区或整日推算。
	<-time.After(time.Until(f.grant.Until))
	if err = tx.Commit(); err == nil {
		t.Fatal("核看已过期仍可提交")
	}
	if tx.Rollback() != nil {
		t.Fatal("被拒事务不能回滚")
	}
}

// TestPER0021Instant 同一绝对截止点由不同服务按不同时区读出，仍是同一份资格。
func TestPER0021Instant(t *testing.T) {
	f := originals21(t)
	f.grant.Until = time.Now().UTC().Add(time.Hour)
	key := f.start(t, 0)
	f.grant.Until = f.grant.Until.In(time.FixedZone("synthetic", 8*3600))
	until, err := f.repo.Continue(f.ctx, key)
	if err != nil || until.IsZero() || until.After(f.grant.Until) {
		t.Fatal("同一截止点误作新来源或丢失截止")
	}
}

// TestPER0021Pending 已授准仍须逐步重判，未决不等清理队列先封读。
func TestPER0021Pending(t *testing.T) {
	f := originals21(t)
	key := f.start(t, 0)
	f.repo.Store.Uses.Clock = clock56(PurgePending)
	if _, err := f.repo.Continue(f.ctx, key); err == nil {
		t.Error("未决原件仍在续传")
	}
	if f.repo.Returned(f.ctx, key) == nil {
		t.Error("未决原件仍可回填完整传输")
	}
	f.denied(t, f.request(1))
}

// TestPER0021UseMissing 已核看后丢失实时用途依赖，也不得签发回执或同意。
func TestPER0021UseMissing(t *testing.T) {
	f := originals21(t)
	f.view(t, 0)
	f.view(t, 1)
	f.require(t, true)
	key := f.start(t, 0)
	if f.repo.Returned(f.ctx, key) != nil {
		t.Fatal("未记入完整传输")
	}
	// 在发出最后一块后丢失依赖。
	f.repo.Store.Uses.Scopes = nil
	if f.repo.Shown(f.ctx, key) == nil {
		t.Error("缺用途判定仍可展示确认")
	}
	f.require(t, false)
	f.denied(t, f.request(0))
}

// TestPER0021Single 核实资料页和明确双面同件各自的完整三阶段凭据。
func TestPER0021Single(t *testing.T) {
	for _, slot := range []string{"ID_BOTH", "ID_INFO"} {
		f := originals21(t)
		f.attach(t, f.upload, slot, "png")
		f.set.Files = f.set.Files[2:]
		f.denied(t, f.request(0))
		if slot == "ID_BOTH" {
			f.set.Confirmed = true
		} else {
			f.set.Document, f.set.Other = "PASSPORT", true
		}
		// 仅有这份原件时，三个阶段齐备才可同意。
		f.require(t, false)
		f.view(t, 0)
		f.require(t, true)
	}
}

// TestPER0021Pages 其他证件至少一份资料页，同一修订提供多份时须逐份核完。
func TestPER0021Pages(t *testing.T) {
	f := originals21(t)
	f.attach(t, f.upload, "ID_INFO", "png")
	f.attach(t, f.upload, "ID_INFO", "jpeg")
	f.set.Files = f.set.Files[2:]
	f.set.Document, f.set.Other = "PASSPORT", true
	f.view(t, 0)
	f.require(t, false)
	f.view(t, 1)
	f.require(t, true)
	// 冻结顺序变动也不能复用旧集合。
	f.set.Files[0], f.set.Files[1] = f.set.Files[1], f.set.Files[0]
	f.require(t, false)
}
