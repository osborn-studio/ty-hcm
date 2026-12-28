// 旧识别核实命令退役后，迟到结果、回滚、撤权和企业凭据仍由逐项 HTTP 入口验证。
package server_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/data/ent/hook"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPER0022Pending 先领取识别任务再人工决定，迟到结果和新领取均无效。
func TestPER0022Pending(t *testing.T) {
	v := setupVerification22(t)
	j := v.job(t, per.IDName)
	repo, err := v.platform.PersonnelRecognitionRepo(v.ctx, "synthetic")
	ensure(t, err)
	lease, err := repo.Claim(v.ctx, j)
	ensure(t, err)
	raw, err := repo.Photo(v.ctx, lease)
	ensure(t, err)
	clear(raw)
	// 人工可在等待结果时先确定本项。
	itemCall36{t: t, o: v.originals21, item: "name", generation: 1, asset: j.Asset, edition: j.Edition, pass: true}.call()
	row := v.db.Client.HcmPerReview.Query().OnlyX(v.ctx)
	if row.PhotoState == nil || *row.PhotoState != "MANUAL" {
		t.Error("未记录人工核实")
	}
	if _, err = repo.Finish(v.ctx, lease, per.Observation{Text: "合成姓名"}); err == nil {
		t.Error("人工结论后仍采纳迟到结果")
	}
	if _, err = repo.Claim(v.ctx, j); err == nil {
		t.Fatal("人工结论后仍可领取")
	}
}

// TestPER0022ReviewDigest 说明凭据缺失或被替换时同请求不得回放。
func TestPER0022ReviewDigest(t *testing.T) {
	o := prepareItem36(t)
	q := itemRequest36(itemTarget36(t, o), "name", 1)
	q["readKey"], q["explanation"] = viewKey36(t, o), "合成说明"
	first := o.reader.call(t, verifyPath+"item/verify", q, 200)
	assertReplay36(t, first, o.reader.call(t, verifyPath+"item/verify", q, 200))
	// 只保留原件凭据不能核实历史说明；另一企业匹配根也不能碰巧复用请求。
	original := o.store.Keys
	o.store.Keys = keys0034(t, "ASSET")
	o.reader.call(t, verifyPath+"item/verify", q, 409)
	o.store.Keys = keys0034(t, "ASSET", "REASON")
	o.reader.call(t, verifyPath+"item/verify", q, 409)
	o.store.Keys = original
	revokeEntry(t, o.fixture, o.readerID(t), o.verifyGrant)
	o.reader.call(t, verifyPath+"item/verify", q, 403)
}

// TestPER0022ReviewRollback 审计故障须整笔撤销核验、说明、命令和事件。
func TestPER0022ReviewRollback(t *testing.T) {
	o := prepareItem36(t)
	q := itemRequest36(itemTarget36(t, o), "name", 1)
	q["readKey"], q["explanation"] = viewKey36(t, o), "合成说明"
	ctx, db := viewer.NewSystemViewerContext(t.Context()), o.db.Client
	secrets, commands, events := db.HcmPerSecret.Query().CountX(ctx), db.HcmCommand.Query().CountX(ctx), db.HcmEvent.Query().CountX(ctx)
	// 仅注入审计写入失败，前面的密封和原单写入走真实事务。
	db.HcmPerChange.Use(func(ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) { return nil, errors.New("合成失败") })
	})
	o.reader.call(t, verifyPath+"item/verify", q, 503)
	if db.HcmPerReview.Query().ExistX(ctx) || db.HcmPerSecret.Query().CountX(ctx) != secrets ||
		db.HcmCommand.Query().CountX(ctx) != commands || db.HcmEvent.Query().CountX(ctx) != events {
		t.Fatal("失败事务残留核验数据")
	}
}

// TestPER0022P54Manual 七项分别勾选，三张实际照片都须可回查，六项不能组成齐套结论。
func TestPER0022P54Manual(t *testing.T) {
	v := start0035(t)
	q := v.form0035(t)
	front, back := v.attach0035(t, "ID_FRONT", 1), v.attach0035(t, "ID_BACK", 1)
	q.Form.Proof = per.OriginalSet{Document: "ID", Files: []per.Original{front, back}}
	ensure(t, v.capture0035(q))
	ensureOffer36(t, v.originals21)
	var required []per.PhotoVersion
	var done []per.PhotoConclusion
	// 每一核实结论必须由 HTTP 正式写入。
	for _, spec := range photoSpec36 {
		j := v.currentJob54(t, spec.field)
		required = append(required, j.PhotoVersion)
		done = append(done, v.confirm54(t, j))
	}
	if per.VerifiedPhotos(required, done[:6]) != "" || per.VerifiedPhotos(required, done) != "已核验" ||
		v.db.Client.HcmPerReview.Query().CountX(v.ctx) != 7 {
		t.Fatal("核验不齐或重复")
	}
}

// currentJob54 取本项当前原件，不能借用另一面的展示凭据。
func (v *intake0035) currentJob54(t *testing.T, field per.PhotoField) per.PhotoRequest {
	t.Helper()
	d := v.db.Client.HcmPerDocket.GetX(v.ctx, v.d.ID)
	j, err := data.CurrentPhoto(d, field, d.EffectiveOn.Format(time.DateOnly), "MANUAL")
	ensure(t, err)
	return j
}

// confirm54 仅改变勾选状态，回读本项原件版本、人工判断、经办人和绑定。
func (v *intake0035) confirm54(t *testing.T, j per.PhotoRequest) per.PhotoConclusion {
	t.Helper()
	item := verifyItemKey37(j.Field)
	q := itemRequest36(itemTarget36(t, v.originals21), item, j.Generation)
	q["readKey"] = viewKeyForAsset36(t, v.originals21, j.Asset, j.Edition)
	holderDefaults36(q, item)
	q["verified"] = false
	v.reader.call(t, verifyPath+"item/verify", q, 400)
	rows := v.db.Client.HcmPerReview.Query().Where(hcmperreview.ObjectKey(item))
	if rows.Clone().ExistX(v.ctx) {
		t.Fatal("未勾核验已写入")
	}
	// 只补人工确认，检查数据库保存的当前依据。
	q["verified"] = true
	v.reader.call(t, verifyPath+"item/verify", q, 200)
	return v.checkDecision54(t, j, rows.OnlyX(v.ctx))
}

// checkDecision54 回读人工决定来源及其本代身份。
func (v *intake0035) checkDecision54(t *testing.T, j per.PhotoRequest, row *ent.HcmPerReview) per.PhotoConclusion {
	t.Helper()
	want := "MANUAL"
	if j.Field == per.IDExpiry {
		want = "CURRENT"
	}
	if row.State != "PASSED" || *row.PhotoState != want || *row.SourceKey != fmt.Sprintf("ASSET/%d/%d", j.Asset, j.Edition) ||
		row.BasisDigest != j.Basis || row.BindingID != v.d.OwnerBindingID || row.MemberID != v.d.OwnerMember {
		t.Fatal("本项依据或经办人错误", j.Field)
	}
	return per.PhotoConclusion{PhotoVersion: j.PhotoVersion, Choice: "PASS"}
}

// TestPER0022LegacyReview 升级前按普通摘要受理的同一请求仍只回读原受理，不改写旧摘要也不重办。
func TestPER0022LegacyReview(t *testing.T) {
	o := prepareItem36(t)
	q := itemRequest36(itemTarget36(t, o), "name", 1)
	q["readKey"], q["explanation"] = viewKey36(t, o), "合成说明"
	legacy := legacyVerifyDigest36(t, o, q)
	// 仅在首次插入时重现旧版命令编码，不回写已提交历史。
	rewritten := false
	o.db.Client.HcmCommand.Use(func(next ent.Mutator) ent.Mutator {
		return hook.HcmCommandFunc(func(ctx context.Context, m *ent.HcmCommandMutation) (ent.Value, error) {
			if !rewritten && m.Op().Is(ent.OpCreate) {
				m.SetRequestDigest(legacy)
				rewritten = true
			}
			return next.Mutate(ctx, m)
		})
	})
	first := o.reader.call(t, verifyPath+"item/verify", q, 200)
	cmd := legacyCommand36(t, o, q)
	if cmd.RequestDigest != legacy {
		t.Fatal("历史命令被改写")
	}
	// 同义重试回读原受理，不新增命令或结论。
	assertReplay36(t, first, o.reader.call(t, verifyPath+"item/verify", q, 200))
	again := legacyCommand36(t, o, q)
	ctx := viewer.NewSystemViewerContext(t.Context())
	if again.ID != cmd.ID || again.RequestDigest != legacy || o.db.Client.HcmPerReview.Query().CountX(ctx) != 1 {
		t.Fatal("同义重试未回原受理或重办")
	}
}

// legacyCommand36 按请求号查本轮唯一命令。
func legacyCommand36(t *testing.T, o *originals21, q object) *ent.HcmCommand {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	rows := o.db.Client.HcmCommand.Query().Where(hcmcommand.RequestKey(q["requestId"].(string))).AllX(ctx)
	if len(rows) != 1 {
		t.Fatal("原命令不唯一")
	}
	return rows[0]
}

// legacyVerifyDigest36 固定升级前 item/verify 的字段顺序和普通摘要编码，不调用当前受理逻辑。
func legacyVerifyDigest36(t *testing.T, o *originals21, q object) string {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	d := o.db.Client.HcmPerDocket.GetX(ctx, o.d.ID)
	target := directory.VerifyTarget{Case: d.CaseID, Revision: d.RevisionID, Version: d.Version, Epoch: d.FillEpoch}
	raw, err := json.Marshal([]any{target.Case, target.Revision, target.Version, target.Epoch, q["item"], q["generation"],
		q["pass"], q["verified"], q["readKey"], q["explanation"], false, false})
	ensure(t, err)
	sum := sha256.Sum256(raw)
	// 原摘要再与动作、页面版本和经办身份一起做外层普通摘要。
	binding := o.db.Client.HcmPersonBinding.GetX(ctx, d.OwnerBindingID)
	actor := flow.Actor{MemberID: uint32(d.OwnerMember), BindingID: d.OwnerBindingID, PersonKey: binding.PersonKey}
	body, err := json.Marshal([]any{"verify", target, hex.EncodeToString(sum[:]), actor})
	ensure(t, err)
	return fmt.Sprintf("%x", sha256.Sum256(body))
}
