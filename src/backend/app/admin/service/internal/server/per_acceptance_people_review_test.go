// P01 同名异人必须凭独立复核分别建档，异常核准不得发号、合并或泄露候选。
package server_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	// 隔离库只用于构造候选和核对正式人事事实。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpercounter"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/pkg/entgo/viewer"
)

// acceptanceP01First 每个场景只创建并生效第一名合成员工。
func acceptanceP01First(t *testing.T) (*approvalEnv, object) {
	t.Helper()
	a := rosterFixture(t)
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	verifyOnboard(t, a)
	return a, spec
}

// acceptanceP01SecondSpec 第二人保留姓名和工号，只更换公司及受控来源。
func acceptanceP01SecondSpec(spec object) object {
	next := maps.Clone(spec)
	next["company"], next["sourceKey"] = "co2", "row-b"
	next["payor"], next["legal"] = "co2", "co2"
	return next
}

// acceptanceP01SecondNumber 第二项批准规则接管企业唯一的永久序列。
func acceptanceP01SecondNumber(t *testing.T, a *approvalEnv, next *ent.HcmPerPolicy) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerPolicy.Query().Where(hcmperpolicy.TenantID(a.book.TenantID),
		hcmperpolicy.Kind("NUMBER"), hcmperpolicy.PolicyKey("people")).OnlyX(ctx)
	counter := db.HcmPerCounter.Query().Where(hcmpercounter.TenantID(a.book.TenantID),
		hcmpercounter.SeriesKey("permanent"), hcmpercounter.PolicyID(old.ID), hcmpercounter.NextValue(8)).OnlyX(ctx)
	// 企业只有这一条永久序列，第二政策接管前仍挂在旧政策且下一号为 8。
	count := db.HcmPerCounter.Query().Where(hcmpercounter.TenantID(a.book.TenantID), hcmpercounter.SeriesKey("permanent")).CountX(ctx)
	if count != 1 || old.ID == next.ID || next.TenantID != a.book.TenantID || next.ApprovalRef == old.ApprovalRef ||
		next.Kind != "NUMBER" || next.PolicyKey != "p01-people-b" {
		t.Fatal("第二编号政策或企业唯一永久序列的装配异常")
	}
	acceptanceP01SwitchNumber(t, a, counter, next)
}

// acceptanceP01SwitchNumber 按旧政策和版本换绑，保留原计数并递增版本。
func acceptanceP01SwitchNumber(t *testing.T, a *approvalEnv, counter *ent.HcmPerCounter, next *ent.HcmPerPolicy) {
	t.Helper()
	version := counter.Version
	affected := a.db.Client.HcmPerCounter.Update().Where(hcmpercounter.ID(counter.ID), hcmpercounter.TenantID(counter.TenantID),
		hcmpercounter.SeriesKey(counter.SeriesKey), hcmpercounter.PolicyID(counter.PolicyID), hcmpercounter.Version(version), hcmpercounter.NextValue(8)).
		SetPolicyID(next.ID).SetVersion(version + 1).SaveX(viewer.NewSystemViewerContext(t.Context()))
	// 恰好一行按旧政策和版本换绑成功，再回读核对原计数和递增版本。
	if affected != 1 {
		t.Fatal("永久序列未按旧政策和版本完成换绑")
	}
	updated := a.db.Client.HcmPerCounter.GetX(viewer.NewSystemViewerContext(t.Context()), counter.ID)
	if updated.PolicyID != next.ID || updated.NextValue != 8 || updated.Version != version+1 {
		t.Fatal("永久序列换绑后政策、原计数或递增版本异常")
	}
}

// acceptanceP01ReviewCandidate 唯一候选人必须属于本企业原账套且尚未归并。
func acceptanceP01ReviewCandidate(t *testing.T, a *approvalEnv) *ent.HcmPerPerson {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	rows := a.db.Client.HcmPerPerson.Query().Where(hcmperperson.TenantID(a.book.TenantID),
		hcmperperson.OriginBookID(a.book.ID), hcmperperson.DisplayName("合成员工")).AllX(ctx)
	if len(rows) != 1 || rows[0].State != "ACTIVE" || rows[0].CanonicalID != nil {
		t.Fatal("同名候选不唯一、已归并或超出办理账套")
	}
	return rows[0]
}

// acceptanceP01Origin 原批准记录与完整原件共同限定复核范围。
func acceptanceP01Origin(t *testing.T, a *approvalEnv) (*ent.HcmPerPolicy, object) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := a.db.Client.HcmPerPolicy.Query().Where(hcmperpolicy.TenantID(a.book.TenantID),
		hcmperpolicy.Kind("APPROVAL"), hcmperpolicy.PolicyKey("row-b")).OnlyX(ctx)
	var spec object
	ensure(t, json.Unmarshal(row.Spec, &spec))
	acceptanceP01SourceFile(t, a, spec)
	return row, spec
}

// acceptanceP01SourceFile 原件保持四个既定字段，不含永久号或历史工号。
func acceptanceP01SourceFile(t *testing.T, a *approvalEnv, spec object) {
	t.Helper()
	sum, ok := spec["fileDigest"].(string)
	raw, err := os.ReadFile(filepath.Join(a.dir, sum+".json"))
	ensure(t, err)
	var row object
	ensure(t, json.Unmarshal(raw, &row))
	want := object{"name": "合成员工", "verified": strings.Repeat("d", 64), "documentType": "test", "external": "0008"}
	if !ok || !maps.Equal(row, want) || fmt.Sprintf("%x", sha256.Sum256(raw)) != sum {
		t.Fatal("第二来源原件、完整摘要或身份字段被改变")
	}
}

// acceptanceP01ReviewSpec 十个平面字段均为字符串并绑定唯一候选版本。
func acceptanceP01ReviewSpec(t *testing.T, a *approvalEnv) object {
	t.Helper()
	origin, source := acceptanceP01Origin(t, a)
	candidate := acceptanceP01ReviewCandidate(t, a)
	return object{
		"bookId": fmt.Sprint(a.book.ID), "store": a.store, "company": "co2",
		"sourceKey": "row-b", "sourceVersion": fmt.Sprint(origin.RevisionNo), "fileDigest": source["fileDigest"].(string),
		"reviewer": "m2", "decision": "DISTINCT", "candidateKey": candidate.PersonKey, "candidateVersion": fmt.Sprint(candidate.Version),
	}
}

// acceptanceP01WriteReview 按约定键登记独立复核，不修改原批准记录。
func acceptanceP01WriteReview(t *testing.T, a *approvalEnv, spec object) *ent.HcmPerPolicy {
	t.Helper()
	return a.policy(t, "APPROVAL", "distinct-row-b", spec)
}

// acceptanceP01DistinctReview 正例同时验证弱候选、复核正文和独立依据。
func acceptanceP01DistinctReview(t *testing.T, a *approvalEnv) {
	t.Helper()
	acceptanceP01NoIdentifiers(t, a)
	origin, _ := acceptanceP01Origin(t, a)
	review := acceptanceP01WriteReview(t, a, acceptanceP01ReviewSpec(t, a))
	acceptanceP01ReviewProof(t, a, origin, review)
}

// acceptanceP01NoIdentifiers 新核验标识和外部键不得命中任何既有归属。
func acceptanceP01NoIdentifiers(t *testing.T, a *approvalEnv) {
	t.Helper()
	verified := hcmperidentifier.And(hcmperidentifier.Kind("VERIFIED"), hcmperidentifier.Namespace("test"),
		hcmperidentifier.ValueKey(strings.Repeat("d", 64)))
	external := hcmperidentifier.And(hcmperidentifier.Kind("EXTERNAL"), hcmperidentifier.Namespace("co2"),
		hcmperidentifier.SourceKey("ext"), hcmperidentifier.ValueKey("0008"))
	rows := a.db.Client.HcmPerIdentifier.Query().Where(hcmperidentifier.TenantID(a.book.TenantID),
		hcmperidentifier.ReplacedByIsNil(), hcmperidentifier.Or(verified, external)).AllX(viewer.NewSystemViewerContext(t.Context()))
	if len(rows) != 0 {
		t.Fatal("同名弱候选意外命中核验标识或外部键")
	}
}

// acceptanceP01ReviewProof 唯一有效复核的版本和批准引用均独立于来源。
func acceptanceP01ReviewProof(t *testing.T, a *approvalEnv, origin, review *ent.HcmPerPolicy) {
	t.Helper()
	want := acceptanceP01ReviewSpec(t, a)
	var got object
	ensure(t, json.Unmarshal(review.Spec, &got))
	_, sum := digestSpec(t, want)
	if !maps.Equal(got, want) || review.Digest != sum || review.ApprovalRef == "" || review.ApprovalRef == origin.ApprovalRef ||
		review.RevisionNo != origin.RevisionNo || review.Kind != "APPROVAL" || review.PolicyKey != "distinct-row-b" {
		t.Fatal("独立复核的字段、摘要、版本或批准引用不合规")
	}
	acceptanceP01OnlyReview(t, a, review.ID)
}

// acceptanceP01OnlyReview 按企业、种类、键和业务日核对唯一有效批准。
func acceptanceP01OnlyReview(t *testing.T, a *approvalEnv, id int64) {
	t.Helper()
	now := time.Now().UTC()
	rows := a.db.Client.HcmPerPolicy.Query().Where(hcmperpolicy.TenantID(a.book.TenantID), hcmperpolicy.Kind("APPROVAL"),
		hcmperpolicy.PolicyKey("distinct-row-b"), hcmperpolicy.ValidFromLTE(now),
		hcmperpolicy.Or(hcmperpolicy.ValidUntilIsNil(), hcmperpolicy.ValidUntilGT(now))).AllX(viewer.NewSystemViewerContext(t.Context()))
	if len(rows) != 1 || rows[0].ID != id {
		t.Fatal("独立复核不是唯一有效批准")
	}
}

// acceptanceP01Pending 第一人已生效，第二张草稿保留经办人送审动作。
func acceptanceP01Pending(t *testing.T) (*approvalEnv, object, string) {
	t.Helper()
	a, spec := acceptanceP01First(t)
	acceptanceP01SecondOrigin(t, a)
	next := acceptanceP01SecondSpec(spec)
	saved := acceptanceP01Entry(t, a, next)
	acceptanceP01Publish(t, a, next["sourceKey"].(string))
	return a, approvalAction(saved, "SUBMIT"), acceptanceP01Facts(t, a)
}

// acceptanceP01Facts 固定第一人、正式事实及下一永久号的完整基线。
func acceptanceP01Facts(t *testing.T, a *approvalEnv) string {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	people := db.HcmPerPerson.Query().Order(ent.Asc(hcmperperson.FieldID)).AllX(ctx)
	counters := db.HcmPerCounter.Query().AllX(ctx)
	if len(people) == 0 || len(counters) != 1 || counters[0].NextValue != 8 {
		t.Fatal("第一人或永久号基线异常")
	}
	// 基线按固定顺序串起人数、各类正式事实、号码归属、身份、版本和序列。
	p := people[0]
	return fmt.Sprintf("%d/%d/%d/%d/%d/%d/%s/%s/%d/%s/%d/%d", len(people), db.HcmPerEmployment.Query().CountX(ctx),
		db.HcmPerSegment.Query().CountX(ctx), db.HcmPerTerm.Query().CountX(ctx), db.HcmPerEffect.Query().CountX(ctx),
		db.HcmPerIdentifier.Query().CountX(ctx), p.PersonKey, p.PersonNo, p.Version, acceptanceP01Canonical(p), counters[0].PolicyID, counters[0].Version)
}

// acceptanceP01Canonical 比较归并目标的值，避免把查询指针地址当作事实。
func acceptanceP01Canonical(p *ent.HcmPerPerson) string {
	if p.CanonicalID == nil {
		return ""
	}
	return fmt.Sprint(*p.CanonicalID)
}

// acceptanceP01Reject 经办人送审预览必须拒绝，且正式事实和号码保持原值。
func acceptanceP01Reject(t *testing.T, a *approvalEnv, q object, before string) {
	t.Helper()
	got := a.reader.call(t, approvalPath+"preview", q, 409)
	acceptanceP01NoLeak(t, a, got)
	if after := acceptanceP01Facts(t, a); after != before {
		t.Fatal("拒绝后发号、新增正式事实或改变原人员")
	}
}

// acceptanceP01NoLeak 冲突响应不得携带候选投影或任何身份原值。
func acceptanceP01NoLeak(t *testing.T, a *approvalEnv, got object) {
	t.Helper()
	if got["reason"] != "PER_CONFLICT" {
		t.Fatal("独立复核拒绝原因不是统一冲突")
	}
	for _, key := range []string{"outcome", "candidates", "candidate", "items", "personKey", "personNo", "staffNo", "maskedName", "maskedNumber"} {
		if _, ok := got[key]; ok {
			t.Fatal("拒绝响应披露候选字段")
		}
	}
	// 合成姓名、号码、人员键和新核验标识也不得出现在错误正文。
	ctx := viewer.NewSystemViewerContext(t.Context())
	p := a.db.Client.HcmPerPerson.Query().Order(ent.Asc(hcmperperson.FieldID)).FirstX(ctx)
	text := fmt.Sprint(got)
	for _, value := range []string{p.PersonKey, p.PersonNo, p.DisplayName, strings.Repeat("d", 64), "0008"} {
		if strings.Contains(text, value) {
			t.Fatal("拒绝响应披露候选身份原值")
		}
	}
}

// TestPERAcceptanceP01DistinctRequired 无独立复核时同名弱候选一律拒绝。
func TestPERAcceptanceP01DistinctRequired(t *testing.T) {
	a, q, before := acceptanceP01Pending(t)
	acceptanceP01Reject(t, a, q, before)
}

// TestPERAcceptanceP01DistinctCandidateVersion 候选人版本不符时不得建档。
func TestPERAcceptanceP01DistinctCandidateVersion(t *testing.T) {
	a, q, before := acceptanceP01Pending(t)
	spec := acceptanceP01ReviewSpec(t, a)
	spec["candidateVersion"] = "0"
	acceptanceP01WriteReview(t, a, spec)
	acceptanceP01Reject(t, a, q, before)
}

// TestPERAcceptanceP01DistinctReviewer 原来源责任人不能兼任独立复核人。
func TestPERAcceptanceP01DistinctReviewer(t *testing.T) {
	a, q, before := acceptanceP01Pending(t)
	_, origin := acceptanceP01Origin(t, a)
	spec := acceptanceP01ReviewSpec(t, a)
	spec["reviewer"] = origin["owner"]
	acceptanceP01WriteReview(t, a, spec)
	acceptanceP01Reject(t, a, q, before)
}

// TestPERAcceptanceP01DistinctStrongEvidence 强证据命中不能被异人复核覆盖。
func TestPERAcceptanceP01DistinctStrongEvidence(t *testing.T) {
	a, q, _ := acceptanceP01Pending(t)
	acceptanceP01StrongHit(t, a)
	acceptanceP01WriteReview(t, a, acceptanceP01ReviewSpec(t, a))
	acceptanceP01Reject(t, a, q, acceptanceP01Facts(t, a))
}

// acceptanceP01StrongHit 给第一人增加第二来源的核验标识，形成强命中。
func acceptanceP01StrongHit(t *testing.T, a *approvalEnv) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	p := acceptanceP01ReviewCandidate(t, a)
	original := a.db.Client.HcmPerIdentifier.Query().Where(hcmperidentifier.TenantID(p.TenantID),
		hcmperidentifier.PersonID(p.ID), hcmperidentifier.Kind("VERIFIED")).OnlyX(ctx)
	a.db.Client.HcmPerIdentifier.Create().SetTenantID(p.TenantID).SetOriginBookID(p.OriginBookID).SetRevisionID(p.RevisionID).SetPersonID(p.ID).
		SetKind("VERIFIED").SetNamespace(original.Namespace).SetSourceKey(original.SourceKey).SetValueKey(strings.Repeat("d", 64)).
		SetProofRef("p01-strong-hit").SetValidFrom(original.ValidFrom).ExecX(ctx)
}

// acceptanceP01ReviewChanges 错误范围、版本、摘要、决策和候选均须拒绝。
func acceptanceP01ReviewChanges() map[string]func(object) {
	// 十项反例各自只改一处，覆盖办理范围、来源行、原件摘要、决策、候选和未知字段。
	return map[string]func(object){
		"办理账套越界":   func(spec object) { spec["bookId"] = "999" },
		"办理门店越界":   func(spec object) { spec["store"] = "S2" },
		"办理公司越界":   func(spec object) { spec["company"] = "co1" },
		"来源行键错误":   func(spec object) { spec["sourceKey"] = "row-a" },
		"来源版本错误":   func(spec object) { spec["sourceVersion"] = "2" },
		"原件摘要错误":   func(spec object) { spec["fileDigest"] = strings.Repeat("0", 64) },
		"复核决策错误":   func(spec object) { spec["decision"] = "SAME" },
		"候选人员错误":   func(spec object) { spec["candidateKey"] = "m1" },
		"候选版本非字符串": func(spec object) { spec["candidateVersion"] = 1 },
		"存在未知字段":   func(spec object) { spec["unexpected"] = "x" },
	}
}

// TestPERAcceptanceP01DistinctReviewBinding 复核必须精确绑定原件和办理范围。
func TestPERAcceptanceP01DistinctReviewBinding(t *testing.T) {
	for name, change := range acceptanceP01ReviewChanges() {
		t.Run(name, func(t *testing.T) {
			a, q, before := acceptanceP01Pending(t)
			spec := acceptanceP01ReviewSpec(t, a)
			change(spec)
			acceptanceP01WriteReview(t, a, spec)
			acceptanceP01Reject(t, a, q, before)
		})
	}
}

// TestPERAcceptanceP01DistinctReviewExpired 过期复核不能恢复建档资格。
func TestPERAcceptanceP01DistinctReviewExpired(t *testing.T) {
	a, q, before := acceptanceP01Pending(t)
	acceptanceP01DistinctReview(t, a)
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.db.Client.HcmPerPolicy.Update().Where(hcmperpolicy.PolicyKey("distinct-row-b")).
		SetValidUntil(time.Now().UTC().Add(-time.Hour)).ExecX(ctx)
	acceptanceP01Reject(t, a, q, before)
}

// TestPERAcceptanceP01DistinctReviewMerged 已归并候选不能凭既有复核分别建档。
func TestPERAcceptanceP01DistinctReviewMerged(t *testing.T) {
	a, q, _ := acceptanceP01Pending(t)
	p := acceptanceP01ReviewCandidate(t, a)
	// 先建立同企业、同账套、不同姓名且不同身份号的有效根人员。
	root := acceptanceP01MergeRoot(t, a, p)
	acceptanceP01DistinctReview(t, a)
	// 独立复核签认后才把唯一同名候选归并到真实根，并回读确认已实际归并。
	p.Update().SetState("MERGED").SetCanonicalID(root.ID).ExecX(viewer.NewSystemViewerContext(t.Context()))
	acceptanceP01MergedProof(t, a, p, root)
	acceptanceP01Reject(t, a, q, acceptanceP01Facts(t, a))
	// 旧复核被拒后，归并指向、永久标识、版本和有效根均不得被改写。
	acceptanceP01MergedProof(t, a, p, root)
}

// acceptanceP01MergeRoot 沿用候选已批准的建档修订，另建不同姓名、人员键和永久号的有效根人员。
func acceptanceP01MergeRoot(t *testing.T, a *approvalEnv, p *ent.HcmPerPerson) *ent.HcmPerPerson {
	t.Helper()
	// 根人员留在同企业同账套，状态有效且不设保留指向。
	return a.db.Client.HcmPerPerson.Create().SetTenantID(p.TenantID).SetOriginBookID(p.OriginBookID).SetRevisionID(p.RevisionID).
		SetPersonKey("p01-merge-root").SetPersonNo("P9008").SetDisplayName("归并保留人员").SetState("ACTIVE").
		SetProofRef("p01-merge-root").SaveX(viewer.NewSystemViewerContext(t.Context()))
}

// acceptanceP01MergedProof 回读确认唯一同名候选已实际归并到根，永久标识、版本和有效根均未被改写。
func acceptanceP01MergedProof(t *testing.T, a *approvalEnv, p, root *ent.HcmPerPerson) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 逐行回读候选和根，不沿用更新前的内存对象。
	merged, kept := a.db.Client.HcmPerPerson.GetX(ctx, p.ID), a.db.Client.HcmPerPerson.GetX(ctx, root.ID)
	// 候选只改状态和保留指向，人员键、永久号及版本保持原值。
	if merged.State != "MERGED" || merged.CanonicalID == nil || *merged.CanonicalID != kept.ID ||
		merged.PersonKey != p.PersonKey || merged.PersonNo != p.PersonNo || merged.Version != p.Version ||
		kept.State != "ACTIVE" || kept.CanonicalID != nil {
		t.Fatal("同名候选未实际归并到有效根人员，或永久标识、版本被改写")
	}
}

// TestPERAcceptanceP01DistinctReviewMultiple 多候选时既有单候选复核立即失效。
func TestPERAcceptanceP01DistinctReviewMultiple(t *testing.T) {
	a, q, _ := acceptanceP01Pending(t)
	acceptanceP01DistinctReview(t, a)
	p := acceptanceP01ReviewCandidate(t, a)
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.db.Client.HcmPerPerson.Create().SetTenantID(p.TenantID).SetOriginBookID(p.OriginBookID).SetRevisionID(p.RevisionID).
		SetPersonKey("p01-second-candidate").SetPersonNo("P9008").SetDisplayName(p.DisplayName).SetState("ACTIVE").SetProofRef("p01-multiple").SaveX(ctx)
	acceptanceP01Reject(t, a, q, acceptanceP01Facts(t, a))
}
