// 核验命令在当前授权下按原请求回读，不能借另一代或另一请求重做。
package data

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hook"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0022Request 必须由请求带来有效标识，拒绝时不留受理或核验。
func TestPER0022Request(t *testing.T) {
	f := setup22(t)
	db := f.repo.Store.DB
	before := db.HcmCommand.Query().CountX(f.ctx)
	for _, key := range []string{"", "bad key", strings.Repeat("a", 129), "无效"} {
		d := per.PhotoReview{RequestKey: key, Choice: "PASS", Checked: true}
		if _, err := f.repo.Review(f.ctx, f.target.Job, d); err == nil {
			t.Fatal("未拒绝无效请求号")
		}
	}
	if db.HcmCommand.Query().CountX(f.ctx) != before || db.HcmPerReview.Query().ExistX(f.ctx) {
		t.Fatal("无效请求仍受理")
	}
}

// TestPER0022Conflict 同号换结论、说明、人工发现或代次均不允许，失权不能回读。
func TestPER0022Conflict(t *testing.T) {
	f := setup22(t)
	d := per.PhotoReview{RequestKey: "hr-1", Checked: true, Choice: "PASS", Reason: "合成说明"}
	if _, err := f.repo.Review(f.ctx, f.target.Job, d); err != nil {
		t.Fatal(err)
	}
	other := d
	other.Reason += "改"
	f.conflict(t, other)
	other = per.PhotoReview{RequestKey: d.RequestKey, Checked: true, Choice: "RETURN", Reason: d.Reason}
	f.conflict(t, other)
	// 回执仍依赖当前核验资格。
	other.Choice, other.Finding = "PASS", per.Different
	f.conflict(t, other)
	f.denied = true
	if _, err := f.repo.Review(f.ctx, f.target.Job, d); err == nil {
		t.Fatal("失权仍可重放")
	}
	f.denied = false
	f.target.Job.Generation++
	f.conflict(t, d)
}

// conflict 原请求号异义必须命中受理冲突，不能只靠同代已办判断。
func (f *scene22) conflict(t *testing.T, d per.PhotoReview) {
	t.Helper()
	if _, err := f.repo.Review(f.ctx, f.target.Job, d); !errors.Is(err, flow.ErrConflict) {
		t.Fatal("同号异义未返回冲突", err)
	}
}

// TestPER0022ReviewRollback 变更记录失败时，核验、说明、事件和命令均不能残留。
func TestPER0022ReviewRollback(t *testing.T) {
	f := setup22(t)
	db, ctx := f.repo.Store.DB, f.ctx
	secrets := db.HcmPerSecret.Query().CountX(ctx)
	commands := db.HcmCommand.Query().CountX(ctx)
	db.HcmPerChange.Use(func(ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) {
			return nil, errors.New("合成失败")
		})
	})
	d := per.PhotoReview{RequestKey: "rollback", Checked: true, Choice: "RETURN", Reason: "合成说明"}
	if _, err := f.repo.Review(ctx, f.target.Job, d); err == nil {
		t.Fatal("变更失败仍回执")
	}
	// 重新从主库检查整笔事务。
	if db.HcmPerSecret.Query().CountX(ctx) != secrets || db.HcmCommand.Query().CountX(ctx) != commands ||
		db.HcmPerReview.Query().ExistX(ctx) || db.HcmEvent.Query().ExistX(ctx) {
		t.Fatal("失败事务残留办理数据")
	}
}

// TestPER0022ReviewDigest 实际命令必须使用企业凭据，原受理不能按普通摘要回放。
func TestPER0022ReviewDigest(t *testing.T) {
	f := setup22(t)
	d := per.PhotoReview{RequestKey: "review-digest", Checked: true, Choice: "RETURN", Reason: "  合成核实说明　"}
	old := f.legacyDigest22(t, d)
	cmd := f.replayReview22(t, d)
	if cmd.RequestDigest == old || cmd.ResultRef == cmd.ObjectKey {
		t.Error("新命令仍使用旧版普通摘要或缺少版别")
	}
	// 未安装核验说明凭据时禁止降级到普通摘要。
	f.repo.Store.Keys = ring22(t, "ASSET")
	if _, err := f.repo.Review(f.ctx, f.target.Job, d); err == nil {
		t.Error("缺少核验凭据仍可回读新命令")
	}
	// 另一次受控登记使用独立匹配凭据，不能凭相同内容通过。
	f.repo.Store.Keys = ring22(t, "ASSET", "REASON")
	f.conflict(t, d)
}

// ring22 重新装载独立生成的企业凭据，不读取库外真实密钥。
func ring22(t *testing.T, items ...string) *SecretKeys {
	t.Helper()
	rows := keys19(items...)
	defer clear(rows)
	keys, err := NewSecretKeys(rows)
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

// TestPER0022LegacyReview 按旧版实际编码受理后重新核权回读，不能改写旧摘要或重办。
func TestPER0022LegacyReview(t *testing.T) {
	f := setup22(t)
	d := per.PhotoReview{RequestKey: "review-history", Checked: true, Choice: "RETURN", Reason: "合成历史说明"}
	old := f.legacyDigest22(t, d)
	// 仅在插入时重现旧版命令，不回写已提交历史。
	f.repo.Store.DB.HcmCommand.Use(func(next ent.Mutator) ent.Mutator {
		return hook.HcmCommandFunc(func(ctx context.Context, m *ent.HcmCommandMutation) (ent.Value, error) {
			object, _ := m.ObjectKey()
			m.SetResultRef(object)
			m.SetRequestDigest(old)
			return next.Mutate(ctx, m)
		})
	})
	cmd := f.replayReview22(t, d)
	if cmd.RequestDigest != old || cmd.ResultRef != cmd.ObjectKey {
		t.Fatal("历史命令被改写")
	}
}

// legacyDigest22 固定旧版字段顺序和编码，不调用新版受理逻辑。
func (f *scene22) legacyDigest22(t *testing.T, d per.PhotoReview) string {
	t.Helper()
	j := f.target.Job
	raw, err := json.Marshal([]any{j.Revision, j.Generation, j.PhotoVersion, f.target.Binding, f.target.Actor, f.target.Principal,
		d.RequestKey, d.Checked, d.Choice, d.Owner, d.Finding, strings.TrimSpace(d.Reason)})
	if err != nil {
		t.Fatal(err)
	}
	defer clear(raw)
	return sumText(raw)
}

// replayReview22 两版命令同样要求规范化一致、异义冲突且唯一受理。
func (f *scene22) replayReview22(t *testing.T, d per.PhotoReview) *ent.HcmCommand {
	t.Helper()
	db, ctx := f.repo.Store.DB, f.ctx
	first, err := f.repo.Review(ctx, f.target.Job, d)
	if err != nil || first.Choice != d.Choice {
		t.Fatal("首次核验失败", err)
	}
	d.Reason = "　" + strings.TrimSpace(d.Reason) + " "
	again, err := f.repo.Review(ctx, f.target.Job, d)
	if err != nil || again != first {
		t.Fatal("同义重试未回原受理", err)
	}
	// 改说明不能复用原号。
	d.Reason += "变更"
	f.conflict(t, d)
	return db.HcmCommand.GetX(ctx, db.HcmPerReview.Query().OnlyX(ctx).CommandID)
}
