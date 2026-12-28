// 说明和报告只在既有库内引用能定位证卡归属或受控上传报告时取得清除资格。
package data

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	secret56 "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
)

// specialFixture56 独立隔离库和真实密钥簿，特殊类别测试共用。
type specialFixture56 struct {
	ctx context.Context // 系统测试上下文
	db  *ent.Client     // 隔离库
	r   SecretRepo      // 已装合成企业密钥
}

// newSpecial56 按需注册本轮密钥用途。
func newSpecial56(t *testing.T, items ...string) *specialFixture56 {
	t.Helper()
	db, ctx := db19(t)
	return &specialFixture56{ctx: ctx, db: db, r: repo19(t, db, keys19(items...))}
}

// write 用真实密钥簿和用途登记一条合成密文。
func (s *specialFixture56) write(t *testing.T, use SecretUse, item, value string) SecretRef {
	t.Helper()
	tx, err := s.r.DB.Tx(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	ref, err := s.r.Write(s.ctx, tx, SecretWrite{Use: use, Item: item, Kind: specialKind56(item), Plain: []byte(value)})
	if err != nil || tx.Commit() != nil {
		t.Fatal("合成特殊密文写入失败", err)
	}
	return ref
}

// specialKind56 只有证件号需要证件种类。
func specialKind56(item string) string {
	if item == "ID" {
		return "PASSPORT"
	}
	return ""
}

// guard 走生产守卫读取一次范围，不提交任何修改。
func (s *specialFixture56) guard(t *testing.T, ref SecretRef) (per.PurgeScope, error) {
	t.Helper()
	tx, err := s.db.Tx(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	return PurgeGuard(s.ctx, tx, per.PurgeKey{Tenant: ref.Tenant, ID: ref.ID, UID: ref.UID, Item: ref.Item, Epoch: 0})
}

// reasonUse 返回一条非人员单的合成说明用途。
func reasonUse56(scope string) SecretUse {
	use := use19()
	use.Case, use.Person, use.Scope = 0, 0, scope
	return use
}

// assertScope 核对指定说明用途是否取得清除资格。
func (s *specialFixture56) assertScope(t *testing.T, ref SecretRef, want bool) {
	t.Helper()

	got, err := s.guard(t, ref)
	if (err == nil) != want || want && !got.Certificate {
		t.Fatal("说明定位结果不符", ref.ID, got, err)
	}
}

// TestPER0056ReasonScope 仅证件更正原因与证卡照片核验说明可取得清除资格。
func TestPER0056ReasonScope(t *testing.T) {
	s := newSpecial56(t, "REASON", "REPORT", "ID")
	ref := s.profileReason56(t)
	s.assertScope(t, ref, true)
	// 同名工作错挂、档案采用命令不一致均不能借期限。
	s.db.HcmPerRetention.Update().Where(u.SecretID(ref.ID)).SetEmploymentID(32).ExecX(s.ctx)
	s.assertScope(t, ref, false)
	s.db.HcmPerRetention.Update().Where(u.SecretID(ref.ID)).SetEmploymentID(31).ExecX(s.ctx)
	s.db.HcmPerProfile.Update().SetCommandID(77).ExecX(s.ctx)
	s.assertScope(t, ref, false)
	// 姓名、手机、代录原因不能借证件期限清除。
	for _, scope := range []string{"profile:31:NAME/reason", "profile:31:PHONE/reason", "entry/proxy"} {
		s.assertScope(t, s.write(t, reasonUse56(scope), "REASON", "synthetic-reason"), false)
	}
}

// TestPER0056RecognitionReasonScope 照片核验说明沿原照片类别判断，非证卡照片不套证件期限。
func TestPER0056RecognitionReasonScope(t *testing.T) {
	s := newSpecial56(t, "REASON", "ID")
	assetRef := s.write(t, use19(), "ID", "synthetic-id")
	asset := s.db.HcmPerAsset.Create().SetTenantID(1).SetSecretID(assetRef.ID).SetCategory("ID_FRONT").SetSeq(1).SetEdition(1).
		SetFieldSet([]byte(`{}`)).SetFirstAt(time.Now().UTC()).SetSizeBytes(2).SaveX(s.ctx)
	rev := s.db.HcmRevision.Query().Order(ent.Asc("id")).FirstX(s.ctx)
	use := reasonUse56("case/4/card")
	reason := s.write(t, use, "REASON", "synthetic-review-reason")
	// 核验说明引用必须回指到本企业证卡照片。
	s.db.HcmPerReview.Create().SetTenantID(1).SetBookID(2).SetMemberID(3).SetBindingID(9).SetActorKey("synthetic").SetCommandID(3).
		SetRevisionID(rev.ID).SetKind("FIELD").SetObjectKey("ID").SetGeneration(1).SetBasisDigest(strings.Repeat("a", 64)).
		SetSourceKey(fmt.Sprintf("ASSET/%d/1", asset.ID)).SetReasonRef(reason.ID).SetState("COMPLETED").ExecX(s.ctx)
	if got, err := s.guard(t, reason); err != nil || !got.Certificate || !got.Covers("REASON") {
		t.Fatal("证卡照片核验说明未定位为可清除", got, err)
	}
	s.rejectChangedReview(t, asset, reason)
}

// rejectChangedReview 照片已换版，旧引用不得继续为说明提供依据。
func (s *specialFixture56) rejectChangedReview(t *testing.T, asset *ent.HcmPerAsset, reason SecretRef) {
	t.Helper()
	asset.Update().SetEdition(2).ExecX(s.ctx)
	if _, err := s.guard(t, reason); err == nil {
		t.Fatal("照片版本不符仍清除说明")
	}
	asset.Update().SetEdition(1).ExecX(s.ctx)
	// 同一说明若指向非证卡类别，不能借照片核验取得原件最短期限。
	asset.Update().SetCategory("OTHER").ExecX(s.ctx)
	if _, err := s.guard(t, reason); err == nil {
		t.Fatal("非证卡照片说明被清除")
	}
}

// reportFixture56 建立一条真实上传尝试和其受控问题报告密文。
func reportFixture56(t *testing.T, scope string) (*specialFixture56, SecretRef) {
	t.Helper()
	s := newSpecial56(t, "REPORT")
	// 先登记真实命令、上传和报告密文，再由调用方核定位。
	cmd := s.db.HcmCommand.Create().SetID(3).SetTenantID(1).SetBookID(2).SetActorKey("synthetic").SetActionCode("PER_UPLOAD").
		SetObjectKey("import").SetRequestKey("upload-report").SetRequestDigest(strings.Repeat("a", 64)).SetTraceID("trace").
		SetOutcome("COMPLETED").SetResultRef("result").SaveX(s.ctx)
	s.db.HcmPerUpload.Create().SetID(cmd.ID).SetTenantID(1).SetBookID(2).SetMemberID(3).SetBindingID(9).SetActorKey("synthetic").
		SetCommandID(cmd.ID).SetRootID(cmd.ID).SetAttempt(1).SetTargetKey("import").SetFirstAt(time.Now().UTC()).
		SetDeadline(time.Now().UTC().Add(time.Hour)).SetExpectedDigest(strings.Repeat("a", 64)).SetState("RECEIVING").SaveX(s.ctx)
	// 命令号即上传号，按数据库精度核对原上传期限。
	upload := s.db.HcmPerUpload.GetX(s.ctx, cmd.ID)
	if scope == "" {
		scope = fmt.Sprintf("import/%d/report", upload.ID)
	}
	use := use19()
	use.Case, use.Person, use.Scope = 0, 0, scope
	use.Subject, use.Due = upload.ActorKey, &upload.Deadline
	return s, s.write(t, use, "REPORT", "synthetic-report")
}

// legacyReport56 还原旧库错挂件，正式写入口已拒绝此类用途，仍要单独验证清除守卫。
func (s *specialFixture56) legacyReport56(t *testing.T, scope string) SecretRef {
	t.Helper()
	tx, err := s.db.Tx(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	// 只模拟来源错挂，密文和用途仍按同一个事务登记。
	w := SecretWrite{Use: reasonUse56(scope), Item: "REPORT", Plain: []byte("synthetic-report")}
	ref, err := s.r.writeNew(s.ctx, tx, secretOrigin{SecretWrite: w}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return ref
}

// TestPER0056ReportScope 预检问题报告须与真实上传及原命令对应才可清除。
func TestPER0056ReportScope(t *testing.T) {
	s, ref := reportFixture56(t, "")
	if got, err := s.guard(t, ref); err != nil || !got.Certificate || !got.Covers("REPORT") {
		t.Fatal("受控上传问题报告未定位为可清除", got, err)
	}
	// 无对应上传记录的伪作用域和普通报告不能套用该资格。
	for _, scope := range []string{"import/999999/report", "upload/report"} {
		// 同命令新伪造报告记录，仍须被上传存在性拒绝。
		other := s.legacyReport56(t, scope)
		if _, err := s.guard(t, other); err == nil {
			t.Fatal("未定位上传报告的说明被清除", scope)
		}
	}
	// 已登记用途仍能按既有检查回到未到期，不因定位规则自身删除。
	if n := s.db.HcmPerRetention.Query().Where(u.SecretID(ref.ID)).CountX(s.ctx); n != 1 {
		t.Fatal("报告用途登记缺失")
	}
}

// TestPER0056ReportDeadline 无人员单的限时报告必须在原上传截止前保留，到期后才可真正擦除。
func TestPER0056ReportDeadline(t *testing.T) {
	f, ref := reportFixture56(t, "")
	deadline := f.db.HcmPerUpload.Query().OnlyX(f.ctx).Deadline
	journal := &batchJournal56{latest: 1}
	repo := PurgeRepo{Store: f.r, Journal: journal, Record: purgeRecordWith(journal), Guard: purgeGuardWith(journal, false)}
	repo.Clock = RetentionRepo{}.At(deadline.Add(-time.Second))
	if k, err := repo.Seal(f.ctx, ref); err != nil || k.Epoch != 0 || f.db.HcmPerRetention.Query().OnlyX(f.ctx).State != "OPEN" {
		t.Fatal("提前清除报告", k, err)
	}
	// 截止由首次上传固定，无需伪造人员、任职或申请。
	repo.Clock = RetentionRepo{}.At(deadline)
	k, err := repo.Seal(f.ctx, ref)
	if err != nil || k.Epoch != 1 {
		t.Fatal("到期报告不能封底", k, err)
	}
	order, err := repo.Prepare(f.ctx, k)
	if err != nil || order.Action != per.PurgeDone || !f.db.HcmPerSecret.Query().Where(secret56.ID(ref.ID), secret56.CipherIsNil(), secret56.EraseState("PURGED")).ExistX(f.ctx) {
		t.Fatal("到期报告未物理清除", err)
	}
}

// TestPER0056ReportMismatch 上传人、命令或截止不一致时不能使用上传期限。
func TestPER0056ReportMismatch(t *testing.T) {
	f, ref := reportFixture56(t, "")
	upload := f.db.HcmPerUpload.Query().OnlyX(f.ctx)
	upload.Update().SetActorKey("another").ExecX(f.ctx)
	if _, err := f.guard(t, ref); err == nil {
		t.Fatal("错上传人仍清除报告")
	}
	upload.Update().SetActorKey(upload.ActorKey).SetDeadline(upload.Deadline.Add(time.Minute)).ExecX(f.ctx)
	if _, err := f.guard(t, ref); err == nil {
		t.Fatal("错截止仍清除报告")
	}
}

// TestPER0056ReasonConflict 用途键与真实工作不符、无采用记录时，不能借用证件期限。
func TestPER0056ReasonConflict(t *testing.T) {
	s := newSpecial56(t, "REASON", "ID")
	use := reasonUse56("profile:32:ID/reason")
	use.Person, use.Employment = 11, 31
	ref := s.write(t, use, "REASON", "synthetic-conflict")
	if _, err := s.guard(t, ref); err == nil {
		t.Fatal("错工作仍认作证件更正")
	}
	s.assertScope(t, s.write(t, reasonUse56("profile:31:ID/reason"), "REASON", "synthetic-reason"), false)
}

// profileReason56 按本人同一修订、同一命令登记独立证件版本及实际工作。
func (s *specialFixture56) profileReason56(t *testing.T) SecretRef {
	t.Helper()
	tx, err := s.db.Tx(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	tx.OrgUnit.Create().SetID(1).SetTenantID(1).SetCode("store").SetName("合成").ExecX(s.ctx)
	tx.HcmCase.Create().SetID(81).SetTenantID(1).SetBookID(2).SetCompanyKey("synthetic").SetBusinessCode("PER").SetObjectKey("identity").ExecX(s.ctx)
	// 把正式工作和已批证件更正关联到同一来源。
	rev := revision55(tx, "APPROVED", 81).SetFormKey("identity").SaveX(s.ctx)
	f := trial56{ctx: s.ctx}
	f.job55(tx, rev.ID, time.Date(2025, 8, 30, 0, 0, 0, 0, time.UTC))
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return s.adoptedID56(t, rev.ID)
}

// adoptedID56 说明与证件值分别密封，采用记录只引用证件值。
func (s *specialFixture56) adoptedID56(t *testing.T, revision int64) SecretRef {
	t.Helper()
	use := reasonUse56("profile:31:ID")
	use.Person, use.Employment = 11, 31
	val := s.write(t, use, "ID", "synthetic-id")
	profile := s.db.HcmPerProfile.Create().SetTenantID(1).SetCommandID(use.Command).SetEdition(1).SetPersonID(11).SetFieldCode("ID").SetSecretID(val.ID).SetRevisionID(revision).SetActiveFrom(time.Now()).SaveX(s.ctx)
	s.db.HcmPerRetention.Update().Where(u.SecretID(val.ID)).SetProfileID(profile.ID).ExecX(s.ctx)
	use.Scope += "/reason"
	return s.write(t, use, "REASON", "synthetic-reason")
}

// TestPER0056UnprovenReason 更正命令查不到采用档案时应待处理，便于经办核查。
func TestPER0056UnprovenReason(t *testing.T) {
	s := newSpecial56(t, "REASON", "ID")
	ref := s.profileReason56(t)
	s.db.HcmPerProfile.Update().SetCommandID(77).ExecX(s.ctx)
	if _, err := s.guard(t, ref); !errors.Is(err, ErrPurgePending) {
		t.Fatal("采用来源未核实却没有标为待处理", err)
	}
}

// TestPER0056LockedPending 外置互斥不能把来源待核吞成普通拒办。
func TestPER0056LockedPending(t *testing.T) {
	f := fixture56(t)
	f.repo.Guard = func(context.Context, *ent.Tx, per.PurgeKey) (per.PurgeScope, error) {
		return per.PurgeScope{}, ErrPurgePending
	}
	f.repo.WithLock = func(ctx context.Context, _ per.PurgeKey, run func(context.Context) error) error {
		return run(ctx)
	}
	if _, err := f.repo.Seal(f.ctx, f.q.Ref); !errors.Is(err, ErrPurgePending) || f.row().EraseEpoch != 0 {
		t.Fatal("锁内核验缺证未保留待处理结论", err)
	}
}
