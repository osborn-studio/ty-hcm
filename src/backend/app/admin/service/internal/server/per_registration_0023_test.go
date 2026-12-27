// 由实际登录和审批目录授权的草稿发单，核对账号、参与、审计、受理原子性。
package server_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/pkg/entgo/viewer"
)

// registration23 原单来自现有入口，提供已核范围及受控引用。
func registration23(t *testing.T, a *approvalEnv) directory.EntryRegistrationCommand {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.db.Client.OrgUnit.Create().SetID(4001).SetTenantID(1).SetCode("S1").SetName("一店").SetType("DIVISION").ExecX(ctx)
	guardDocket14(t, a.fixture)
	source := source23(t, a)
	input := draftCreate()
	input["sourceKey"] = source
	a.reader.call(t, draftPath+"create", input, 200)
	r := a.db.Client.HcmRevision.Query().OnlyX(ctx)
	k := data.EntryRegistration{AfterVerified: newEmployee23, Case: r.CaseID, Company: "co1", Key: rand.Text(), Subject: "reg-subject", VerifiedRef: "verified",
		BodyDigest: strings.Repeat("a", 64), ScopeDigest: strings.Repeat("b", 64), Login: "joiner", Name: "合成新人"}
	return directory.EntryRegistrationCommand{Source: &api.PersonnelDraftRequest{ObjectId: "a", SourceKey: source, SourceVersion: "1", RequestId: rand.Text()},
		Issue: data.EntryIssue{Registration: k, Store: 4001, Revision: r.ID, Expected: r.Version, Start: "2028-02-29", Mode: "SELF"}, Seal: offer23}
}

// offer23 只在测试中生成已密封资料的合成引用。
func offer23(ctx context.Context, tx *ent.Tx, id int64) (data.EntryRefs, error) {
	cmd, err := tx.HcmPerDelivery.Query().Only(ctx)
	if err != nil {
		return data.EntryRefs{}, err
	}
	row, err := tx.HcmPerSecret.Create().SetTenantID(cmd.TenantID).SetCaseID(id).SetCommandID(cmd.CommandID).SetItem("offer").
		SetUID(rand.Text()).SetCipher([]byte(rand.Text())).SetKeyVersion(1).SetDigest(cmd.PayloadDigest).Save(ctx)
	if err != nil {
		return data.EntryRefs{}, err
	}
	return data.EntryRefs{Offer: row.ID}, nil
}

// TestPER0023Command 使用原申请的授权，重放不再密封，换一个经办或更改摘要均失败。
func TestPER0023Command(t *testing.T) {
	a := rosterFixture(t)
	q := registration23(t, a)
	hr := configActor11(t, a.reader)
	ctx := t.Context()
	id, err := hr.RegisterEntry(ctx, q)
	require.NoError(t, err)
	require.Equal(t, q.Issue.Registration.Case, id)
	again, err := hr.RegisterEntry(ctx, q)
	require.NoError(t, err)
	require.Equal(t, id, again)
	// 另一账号无权取得原结果，同人也不能换内容。
	_, err = configActor11(t, a.checker).RegisterEntry(ctx, q)
	require.Error(t, err)
	q.Issue.Registration.BodyDigest = strings.Repeat("c", 64)
	_, err = hr.RegisterEntry(ctx, q)
	require.Error(t, err)
	checkRegistration23(t, a)
}

// checkRegistration23 同事务建立经办、排他、入口和唯一发单事件。
func checkRegistration23(t *testing.T, a *approvalEnv) {
	t.Helper()
	c, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	checkIssue14(t, c, c.HcmRevision.Query().OnlyX(ctx))
	require.Equal(t, "PENDING", c.HcmPerEntryAccess.Query().OnlyX(ctx).State)
	require.Equal(t, 1, c.HcmPerSecret.Query().CountX(ctx))
	require.Equal(t, 1, c.HcmEvent.Query().Where(hcmevent.EventCode("PER_ENTRY_ISSUE")).CountX(ctx))
}

// source23 为本次经办另建一份独立双人核准的来源，旧政策继续只读。
func source23(t *testing.T, a *approvalEnv) string {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerPolicy.Query().Where(p.Kind("APPROVAL"), p.PolicyKey("row-a")).OnlyX(ctx)
	maker := db.HcmPersonBinding.Query().Where(b.PersonKey("m1")).OnlyIDX(ctx)
	checker := db.HcmPersonBinding.Query().Where(b.PersonKey("m2")).OnlyIDX(ctx)
	var body object
	ensure(t, json.Unmarshal(old.Spec, &body))
	match := db.HcmPerPolicy.Query().Where(p.Kind("MATCH")).OnlyX(ctx)
	body["matchRule"] = confirm23(ctx, db, match, [2]int64{maker, checker})
	old.Spec, old.Digest = digestSpec(t, body)
	return confirm23(ctx, db, old, [2]int64{maker, checker})
}

// confirm23 两项独立核准都绑定实际人员。
func confirm23(ctx context.Context, db *ent.Client, old *ent.HcmPerPolicy, actors [2]int64) string {
	key := "issue-" + rand.Text()
	r := db.HcmPerPolicy.Create().SetTenantID(old.TenantID).SetKind(old.Kind).SetPolicyKey(key).SetRevisionNo(1).
		SetValidFrom(old.ValidFrom).SetApprovalRef(rand.Text()).SetSpec(old.Spec).SetDigest(old.Digest).
		SetState("REQUESTED").SetMakerBindingID(actors[0]).SaveX(ctx)
	db.HcmPerPolicy.UpdateOne(r).SetState("CONFIRMED").SetCheckerBindingID(actors[1]).SetDecisionAt(time.Now()).AddVersion(1).ExecX(ctx)
	return key
}

// TestPER0023Concurrent 发单连点分别从账号和企业锁开始，同一个命令只有一份结果。
func TestPER0023Concurrent(t *testing.T) {
	a := rosterFixture(t)
	q := registration23(t, a)
	hr := configActor11(t, a.reader)
	run := func() error {
		id, err := hr.RegisterEntry(t.Context(), q)
		if err == nil && id != q.Issue.Registration.Case {
			return errors.New("回执与原单不符")
		}
		return err
	}
	// 两次相同提交并发时应读回同一个办理结果。
	done := make(chan error, 2)
	for range 2 {
		go func() { done <- run() }()
	}
	require.NoError(t, <-done)
	require.NoError(t, <-done)
	checkRegistration23(t, a)
	require.Equal(t, 1, a.db.Client.HcmPerChange.Query().CountX(viewer.NewSystemViewerContext(t.Context())))
}

// newEmployee23 仅合成首次发单使用，先确认没有正式档案再走新人分支。
func newEmployee23(ctx context.Context, tx *ent.Tx, v data.VerifiedEntry) error {
	r, err := tx.HcmPerRegistration.Get(ctx, v.ID)
	if err != nil {
		return err
	}
	exists, err := tx.HcmPerPerson.Query().Exist(ctx)
	// 本夹具仅允许这个已核新人。
	if exists || r.Version != v.Version || r.SubjectKey != "reg-subject" {
		return errors.New("合成新人档案不符")
	}
	return err
}
