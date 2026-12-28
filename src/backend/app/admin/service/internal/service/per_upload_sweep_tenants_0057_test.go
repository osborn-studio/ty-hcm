// 同一轮清扫预算不能由排在第一位的企业独占。
package service

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0057SweepTenantBudget 首家企业暂不能取锁，第二家仍能按时清扫，释放后第一家也能完成。
func TestPER0057SweepTenantBudget(t *testing.T) {
	f, first, key := sweepFixture57(t)
	f.keys = sweepTenantKeys57(t)
	second := f.secondSweep57()
	err := perstore.WithMaterialParts(f.ctx, 1, func(ctx context.Context) error {
		limited, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		n, failure := RunDueUploadSweeps(limited, f.db, f.keys, purgeDueAt)
		require.ErrorIs(t, failure, context.DeadlineExceeded)
		require.Equal(t, 1, n)
		require.Equal(t, "EXPIRED", f.db.HcmPerUpload.GetX(ctx, second).State)
		require.Equal(t, "READY", f.part57(first).State)
		return nil
	})
	require.NoError(t, err)
	// 首家不能因上一轮等待超时丢失后续清理机会。
	require.NoError(t, sweepOnce57(f))
	f.assertSwept57(t, first, key)
}

// sweepTenantKeys57 由正式登记器加载两家企业各自的随机合成密钥。
func sweepTenantKeys57(t *testing.T) *data.PersonnelKeys {
	t.Helper()
	rows := make([]dueKeyRow56, 2)
	for i := range rows {
		k := &rows[i]
		k.Item, k.Tenant, k.Version = "TEMP", int64(i+1), 1
		rand.Read(k.SealKey[:])
		rand.Read(k.MatchKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
	}
	// 仅使用本例临时文件，按正式权限要求读取。
	body, err := json.Marshal(rows)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "sweep.json")
	require.NoError(t, os.WriteFile(path, body, 0600))
	keys, err := data.LoadPersonnelKeys(path)
	require.NoError(t, err)
	return keys
}

// secondSweep57 第二家企业一条已到期且尚未写入分块的上传断点。
func (f *dueFixture56) secondSweep57() int64 {
	db, ctx := f.db, f.ctx
	db.Tenant.Create().SetID(2).SetCode("second57").SetName("合成二企").SetStatus("ON").ExecX(ctx)
	db.HcmTenantGuard.Create().SetID(2).ExecX(ctx)
	f.extraSweepJob57(2)
	return db.HcmPerUpload.Create().SetTenantID(2).SetBookID(3).SetMemberID(8).SetBindingID(10).SetActorKey("second").
		SetCommandID(10).SetRootID(2).SetAttempt(1).SetTargetKey("import").SetFirstAt(purgeDueLast).SetDeadline(purgeDueAt).
		SetExpectedDigest(digest56("second")).SetState("RECEIVING").SaveX(ctx).ID
}

// TestPER0057SweepTenantTurn 即使一轮在首家耗尽预算，下次也从另一家开始，各库互不影响。
func TestPER0057SweepTenantTurn(t *testing.T) {
	first, other := new(ent.Client), new(ent.Client)
	require.Zero(t, firstSweepTenant(first, 2))
	require.Equal(t, 1, firstSweepTenant(first, 2))
	require.Zero(t, firstSweepTenant(other, 2))
	require.Zero(t, firstSweepTenant(first, 2))
}

// extraSweepJob57 在指定企业的独立账套中登记原单、核准修订和专用维护作业。
func (f *dueFixture56) extraSweepJob57(tenant int64) {
	db, ctx := f.db, f.ctx
	db.HcmBook.Create().SetID(3).SetTenantID(tenant).SetCode("b3").SetName("合成账套").SetStatus("ACTIVE").SetTimeZone("Asia/Shanghai").ExecX(ctx)
	db.HcmCase.Create().SetID(10).SetTenantID(tenant).SetBookID(3).SetCompanyKey("second").SetBusinessCode("PER").SetObjectKey("sweep").SetCurrentNo(1).ExecX(ctx)
	rev := db.HcmRevision.Create().SetTenantID(tenant).SetBookID(3).SetCaseID(10).SetRevisionNo(1).SetOwnerMemberID(8).
		SetOwnerBindingID(10).SetFormKey("maintenance").SetFormVersion("v1").SetPayload([]byte("{}")).SetSubjectKey("second").
		SetApprovalState("APPROVED").SetUpdatedAt(purgeDueLast).SetDecidedAt(purgeDueLast).SetSubmittedAt(purgeDueLast).
		SetSubmitterBindingID(10).SetAcceptNo("second-sweep").SetFlowRuleID(2).SetSnapshot([]byte("{}")).SaveX(ctx)
	// 由独立的合成维护指令提供对应企业的处理资格。
	db.HcmExecution.Create().SetTenantID(tenant).SetBookID(3).SetRevisionID(rev.ID).SetInitiatorBindingID(10).SetOwnerMemberID(8).
		SetInstructionKey("sweep").SetExecutorKey("second").SetHandlerCode("PER_UPLOAD_SWEEP").SetEffectKey("SWEEP").
		SetInputDigest(digest56("second")).SetDueAt(purgeDueLast).SetState("READY").ExecX(ctx)
}
