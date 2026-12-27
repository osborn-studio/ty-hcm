// 在合成识别、复制和普通读取中切换同一份受控期限判定。
package data

import (
	"context"
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// clock56 模拟当前所有份额均为指定的受控判定，零值模拟依赖故障。
type clock56 PurgeDecision

// Classify 只对本次实际版本出具结论。
func (c clock56) Classify(_ context.Context, _ *ent.Tx, uses []PurgeUse) (map[PurgeUse]PurgeDecision, error) {
	if c == 0 {
		return nil, errors.New("synthetic-clock")
	}
	out := make(map[PurgeUse]PurgeDecision, len(uses))
	for _, u := range uses {
		out[u] = PurgeDecision(c)
	}
	return out, nil
}

// scope56 测试夹具明确声明每一件均为已核验的独立件。
func scope56(_ context.Context, _ *ent.Tx, links []SecretLink) (map[SecretLink]per.PurgeScope, error) {
	out := make(map[SecretLink]per.PurgeScope, len(links))
	for _, link := range links {
		out[link] = per.PurgeScope{Certificate: true}
	}
	return out, nil
}

// TestPER0056ReadMissing 缺少混件或计期依赖时不能降级查静态日期。
func TestPER0056ReadMissing(t *testing.T) {
	f := fixture56(t)
	f.keep = f.repo.Store.DB.HcmPerRetention.Query().OnlyX(f.ctx).ID
	missing := []SecretRepo{f.repo.Store, f.repo.Store, f.repo.Store, f.repo.Store}
	missing[0].Uses.Clock = nil
	missing[1].Uses.Scopes = nil
	missing[2].Uses.Clock = clock56(0)
	missing[3].Uses.Scopes = func(context.Context, *ent.Tx, []SecretLink) (map[SecretLink]per.PurgeScope, error) {
		return nil, errors.New("synthetic-scope")
	}
	for _, r := range missing {
		denied19(t, f.ctx, r, f.q)
	}
}

// TestPER0056ReadPhoto 待核时不能领取、取图、采纳或签人工核实，恢复当前合法资格才可继续。
func TestPER0056ReadPhoto(t *testing.T) {
	f := setup22(t)
	f.repo.Store.Uses.Clock = clock56(PurgePending)
	if _, err := f.repo.Claim(f.ctx, f.target.Job); err == nil {
		t.Fatal("待核原件仍可领取")
	}
	f.repo.Store.Uses.Clock = clock56(PurgeKeep)
	l := f.claim(t)
	f.repo.Store.Uses.Clock = clock56(PurgePending)
	if b, err := f.repo.Photo(f.ctx, l); err == nil || len(b) != 0 {
		t.Fatal("待核原件仍可取图")
	}
	f.pendingResult56(t, l)
}

// pendingResult56 取得过照片也不永久授予采纳资格。
func (f *scene22) pendingResult56(t *testing.T, l per.PhotoLease) {
	f.repo.Store.Uses.Clock = clock56(PurgeKeep)
	f.read(t, l)
	f.repo.Store.Uses.Clock = clock56(PurgePending)
	if _, err := f.repo.Finish(f.ctx, l, per.Observation{Text: "合成姓名甲"}); err == nil {
		t.Fatal("待核原件仍能采纳")
	}
	d := per.PhotoReview{Checked: true, Choice: "PASS", Reason: "合成材料"}
	if _, err := f.repo.Review(f.ctx, l.Job, d); err == nil {
		t.Fatal("待核原件仍可核实")
	}
}

// TestPER0056ReadCopy 复制必须另核动作和当前合法源用途，不允许跨未决、封闭或未拆清的混件。
func TestPER0056ReadCopy(t *testing.T) {
	f := fixture56(t)
	f.keep = f.repo.Store.DB.HcmPerRetention.Query().OnlyX(f.ctx).ID
	f.copyAllowed(t, f.q, false)
	q := f.q
	q.Purpose = "COPY"
	f.copyAllowed(t, q, true)
	f.pending = f.keep
	f.copyAllowed(t, q, false)
	other := f.second(t)
	other.Purpose = "COPY"
	f.scope.Mixed = true
	f.copyAllowed(t, other, false)
}

// copyAllowed 只测试传入的业务事务内源件资格，不制造新用途。
func (f *trial56) copyAllowed(t *testing.T, q SecretRead, want bool) {
	t.Helper()
	tx, err := f.repo.Store.DB.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := f.repo.Store.GuardCopy(f.ctx, tx, q)
	if tx.Rollback() != nil || (got == nil) != want {
		t.Fatal("复制核权不符")
	}
}
