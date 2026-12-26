// 仅在用例内装配合成的企业资料密封设施，不读写任何密钥文件。
package server_test

import (
	"crypto/rand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
	"net/http"
	"testing"
)

// reasonVault0016 无密钥文件，随机值只存在于当前测试的内存中。
func reasonVault0016(t *testing.T, f *fixture) {
	t.Helper()
	k := per.EnvelopeKeys{Tenant: 1, Version: 1}
	rand.Read(k.SealKey[:])
	rand.Read(k.MatchKey[:])
	k.SealCheck, k.MatchCheck = k.Checks()
	v, err := per.NewEnvelope(k)
	ensure(t, err)
	next := f.http
	f.http = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(perstore.WithPersonnelVault(r.Context(), v)))
	})
}

// TestPER0016VaultRequired 正式装配未接密钥前，接手和终止均安全拒绝且无写入。
func TestPER0016VaultRequired(t *testing.T) {
	t.Run("Takeover", func(t *testing.T) {
		a := approvalAt(t, takeoverItems, "4001")
		officer := a.approvalAgent(t, "takeover")
		perDirect(t, a.fixture, a.account, "entry")
		onboardFixture(t, a)
		saved := a.completeEntry(t, true)
		db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
		r := db.HcmRevision.Query().OnlyX(ctx)
		d := seedDocket0016(t, a, r)
		next := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.approve")).OnlyX(ctx)
		q := approvalAction(saved, "TAKEOVER")
		q["takeoverMemberId"], q["reason"] = next.MembershipID, "原经办失去门店范围"
		sample := &takeoverSample{approvalEnv: a, officer: officer, docket: d, before: r, in: q}
		sample.revokeEntry0016(t)
		request := pendingAction(t, officer, q)
		before := vaultSnapshot0016(t, a, 0)
		officer.call(t, approvalPath+"change", request, 403)
		if after := vaultSnapshot0016(t, a, 0); after != before {
			t.Fatal("缺少密钥时接手留下部分写入", before, after)
		}
	})
	t.Run("Terminate", func(t *testing.T) {
		a := move0017Vault(t, false)
		a.lock(t)
		blocked := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
		request := pendingAction(t, a.officer, endRequest(blocked))
		before := vaultSnapshot0016(t, a.approvalEnv, a.row.ID)
		a.officer.call(t, approvalPath+"change", request, 403)
		if after := vaultSnapshot0016(t, a.approvalEnv, a.row.ID); after != before {
			t.Fatal("缺少密钥时终止留下部分写入", before, after)
		}
	})
}

// vaultWriteSnapshot 比较命令、事件、决定、密文及当前业务版本。
type vaultWriteSnapshot struct {
	commands, events, secrets, decisions, involvements  int
	docketVersion, executionVersion, instructionVersion int64
	executionState, claimState                          string
}

// vaultSnapshot0016 只读取本次隔离库的合成行。
func vaultSnapshot0016(t *testing.T, a *approvalEnv, revision int64) vaultWriteSnapshot {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	s := vaultWriteSnapshot{commands: db.HcmCommand.Query().CountX(ctx), events: db.HcmEvent.Query().CountX(ctx),
		secrets: db.HcmPerSecret.Query().CountX(ctx), decisions: db.HcmPerDecision.Query().CountX(ctx),
		involvements: db.HcmPerInvolvement.Query().CountX(ctx), docketVersion: db.HcmPerDocket.Query().OnlyX(ctx).Version}
	if revision == 0 {
		if db.HcmPerClaim.Query().CountX(ctx) > 0 {
			s.claimState = db.HcmPerClaim.Query().OnlyX(ctx).State
		}
		return s
	}
	s.claimState = db.HcmPerClaim.Query().Where(hcmperclaim.RevisionID(revision)).OnlyX(ctx).State
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(revision)).OnlyX(ctx)
	s.executionVersion, s.executionState = e.Version, e.State
	s.instructionVersion = db.HcmPerInstruction.Query().OnlyX(ctx).Version
	return s
}
