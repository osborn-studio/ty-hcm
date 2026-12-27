// 合成资料仅由当前项人工核定，保留说明、操作者和照片依据。
package data

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0022Review 自动读数与录入不一致时不得删掉说明或伪造通过。
func TestPER0022Review(t *testing.T) {
	f := setup22(t)
	l := f.claim(t)
	if _, err := f.repo.Photo(f.ctx, l); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.Finish(f.ctx, l, per.Observation{Text: "合成误读"}); err != nil {
		t.Fatal(err)
	}
	f.verifyMismatch(t, l)
}

// verifyMismatch 异常说明只能按本次实际依据提交。
func (f *scene22) verifyMismatch(t *testing.T, l per.PhotoLease) {
	decision := per.PhotoReview{RequestKey: "review-22", Choice: "PASS", Checked: true}
	if _, err := f.repo.Review(f.ctx, l.Job, decision); err == nil {
		t.Fatal("自动异常免说明通过")
	}
	decision.Reason = "  已对照合成原件，是误读  "
	// 说明和人工结论必须一并落库。
	got, err := f.repo.Review(f.ctx, l.Job, decision)
	if err != nil || got.PhotoVersion != l.Job.PhotoVersion || got.Choice != "PASS" {
		t.Fatal("人工核实失败")
	}
	f.checkReason(t, strings.TrimSpace(decision.Reason))
	decision.RequestKey = "another-review-22"
	if _, err = f.repo.Review(f.ctx, l.Job, decision); err == nil {
		t.Fatal("同代重复结论")
	}
}

// checkReason 说明加密可验读，且核实身份、照片版本和时间均可追溯。
func (f *scene22) checkReason(t *testing.T, reason string) {
	db := f.repo.Store.DB
	row := db.HcmPerReview.Query().OnlyX(f.ctx)
	if row.ReasonRef == nil || row.MemberID != f.target.Member || row.BindingID != f.target.Binding ||
		row.DecidedAt == nil || row.SourceKey == nil || !strings.HasSuffix(*row.SourceKey, "/1") ||
		row.BasisDigest != f.target.Job.Basis || row.Verdict == nil || *row.Verdict != "不一致" {
		t.Fatal("核验依据缺失")
	}
	s := db.HcmPerSecret.GetX(f.ctx, *row.ReasonRef)
	raw, err := f.repo.Store.Keys.verify(s)
	if s.Item != "REASON" || err != nil || !bytes.Contains(raw, []byte(reason)) || bytes.Contains(*s.Cipher, []byte(reason)) {
		t.Fatal("说明未密存")
	}
}

// TestPER0022Pending 识别未完成时经办可先核，不让迟到结果覆盖。
func TestPER0022Pending(t *testing.T) {
	f := setup22(t)
	l := f.claim(t)
	f.read(t, l)
	d := per.PhotoReview{RequestKey: "review-22", Choice: "PASS", Checked: true}
	f.denied = true
	if _, err := f.repo.Review(f.ctx, l.Job, d); err == nil {
		t.Fatal("撤权仍核实")
	}
	// 恢复权限后可在识别未结束时核实。
	f.denied = false
	if _, err := f.repo.Review(f.ctx, l.Job, d); err != nil {
		t.Fatal(err)
	}
	f.afterDecision(t, l)
}

// afterDecision 不再接受旧任务和迟到读数。
func (f *scene22) afterDecision(t *testing.T, l per.PhotoLease) {
	row := f.repo.Store.DB.HcmPerReview.Query().OnlyX(f.ctx)
	if row.PhotoState == nil || *row.PhotoState != "MANUAL" || row.ReasonRef != nil {
		t.Fatal("未保留人工标记")
	}
	if _, err := f.repo.Finish(f.ctx, l, per.Observation{Text: "迟到误读"}); err == nil {
		t.Fatal("已通过仍采纳迟到结果")
	}
	if _, err := f.repo.Claim(f.ctx, l.Job); err == nil {
		t.Fatal("已通过仍可重领")
	}
}

// TestPER0022ExpiredLease 到期重新领取后旧版本失效，当前项仍可人工退回。
func TestPER0022ExpiredLease(t *testing.T) {
	f := setup22(t)
	l := f.claim(t)
	f.repo.Store.DB.HcmPerRecognition.UpdateOneID(l.ID).SetLeaseUntil(time.Now().UTC().Add(-time.Minute)).ExecX(f.ctx)
	if _, err := f.repo.Photo(f.ctx, l); err == nil {
		t.Fatal("领取过期仍能取图")
	}
	if _, err := f.repo.Finish(f.ctx, l, per.Observation{}); err == nil {
		t.Fatal("领取过期仍写回")
	}
	f.afterTimeout(t, l)
}

// afterTimeout 取图和采纳均过期后仍可重领。
func (f *scene22) afterTimeout(t *testing.T, l per.PhotoLease) {
	next := f.claim(t)
	if next.Version <= l.Version {
		t.Fatal("未更新领取版本")
	}
	d := per.PhotoReview{RequestKey: "review-22", Choice: "RETURN", Checked: true, Reason: "请补充清晰的照片"}
	got, err := f.repo.Review(f.ctx, l.Job, d)
	if err != nil || got.Choice != "RETURN" {
		t.Fatal("人工退回失败")
	}
}
