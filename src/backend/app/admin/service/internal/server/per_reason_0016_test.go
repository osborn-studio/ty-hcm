// 仅在用例内装配合成的企业资料密封设施，不读写任何密钥文件。
package server_test

import (
	"crypto/rand"
	"net/http"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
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

// TestPER0016VaultRequired 未接密封器时不写业务数据。真实无权仍须独立记一条安全事件。
func TestPER0016VaultRequired(t *testing.T) {
	// 已失权经办的接手本可通过，保留原经办与材料。
	t.Run("Takeover", func(t *testing.T) {
		a := unsealedTakeover0016(t, takeoverItems)
		a.revokeEntry0016(t)
		a.rejectUnsealed0016(t, a.officer, a.in, 0)
	})
	// 取消的提出与异常终止均须先密封说明。
	t.Run("Cancel", func(t *testing.T) {
		a := move0017Vault(t, false)
		a.rejectUnsealed0016(t, a.checker, cancel0017(a.ready, "CANCEL"), a.row.ID)
	})
	t.Run("Terminate", func(t *testing.T) {
		a := move0017Vault(t, false)
		a.lock(t)
		blocked := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
		a.rejectUnsealed0016(t, a.officer, endRequest(blocked), a.row.ID)
	})
}

// rejectUnsealed0016 必须先通过真实预览，拒绝发生在命令需要密封说明时。
func (a *approvalEnv) rejectUnsealed0016(t *testing.T, who *fixture, q object, revision int64) {
	t.Helper()
	request := pendingAction(t, who, q)
	before := vaultSnapshot0016(t, a, revision)
	// 无处置权限的经办人不能凭他人签署通过，也不能从错误判断密封器是否可用。
	before = a.deniedOnly0016(t, request, revision, before)
	out := who.call(t, approvalPath+"change", request, 503)
	if out["reason"] != "PER_UNAVAILABLE" {
		t.Fatal("密封器不可用与无权混淆")
	}
	// 业务状态和命令、审计一起回滚。
	if after := vaultSnapshot0016(t, a, revision); after != before {
		t.Fatal("缺少密钥时留下部分写入", q["action"], before, after)
	}
}

// deniedOnly0016 无权时业务数据维持原值，只允许一条不带说明、人员资料或命令的拒绝审计。
func (a *approvalEnv) deniedOnly0016(t *testing.T, request object, revision int64, before vaultWriteSnapshot) vaultWriteSnapshot {
	t.Helper()
	out := a.reader.call(t, approvalPath+"change", request, 403)
	before.events++
	if out["reason"] != "PER_FORBIDDEN" || vaultSnapshot0016(t, a, revision) != before {
		t.Fatal("无权请求的业务数据改变或拒绝事件数不为一", request["action"])
	}
	// 取此隔离库最后新增的唯一事件。固定拒绝码和空详情不得被说明原文替代。
	ctx := viewer.NewSystemViewerContext(t.Context())
	e := a.db.Client.HcmEvent.Query().Order(ent.Desc(hcmevent.FieldID)).FirstX(ctx)
	if e.EventCode != "WF_DENIED" || e.Outcome != "DENIED" || e.CommandID != nil ||
		e.ReasonCode == nil || *e.ReasonCode != "WORKFLOW_FORBIDDEN" || string(e.Details) != "{}" {
		t.Fatal("无权操作没有留下最小安全事件")
	}
	return before
}

// TestPER0017ReasonDependencyHTTP 受阻本身不依赖密封设施，未入职要密封说明。两种拒绝都要留安全事件。
func TestPER0017ReasonDependencyHTTP(t *testing.T) {
	t.Run("Block", func(t *testing.T) {
		a := move0017Vault(t, false)
		a.lock(t)
		q := pendingAction(t, a.officer, entryAction(a.ready, "BLOCK"))
		a.deniedOnly0016(t, q, a.row.ID, vaultSnapshot0016(t, a.approvalEnv, a.row.ID))
	})
	t.Run("NoShow", func(t *testing.T) {
		a := execution0017(t)
		a.spec["arrivalState"] = "CANCELLED"
		authorizeOnboard(t, a.approvalEnv, a.spec)
		a.rejectUnsealed0016(t, a.officer, cancel0017(a.ready, "NO_SHOW"), a.before.ID)
	})
}

// vaultWriteSnapshot 比较命令、事件、决定、密文及当前业务版本。
type vaultWriteSnapshot struct {
	commands, events, secrets, decisions, involvements  int    // 命令、事件、密文、决定和参与记录数。
	evidence, exclusions, files                         int    // 证据、在办限制与附件引用数。
	docketVersion, executionVersion, instructionVersion int64  // 原单、执行和指令版本。
	owner, seatVersion                                  int64  // 现经办及实占版本。
	executionState, claimState                          string // 执行与来源状态。
}

// vaultSnapshot0016 只读取本次隔离库的合成行。
func vaultSnapshot0016(t *testing.T, a *approvalEnv, revision int64) vaultWriteSnapshot {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	s := vaultWriteSnapshot{commands: db.HcmCommand.Query().CountX(ctx), events: db.HcmEvent.Query().CountX(ctx),
		secrets: db.HcmPerSecret.Query().CountX(ctx), decisions: db.HcmPerDecision.Query().CountX(ctx),
		evidence: db.HcmPerEvidence.Query().CountX(ctx), exclusions: db.HcmPerExclusion.Query().Where(hcmperexclusion.ClosedAtIsNil()).CountX(ctx),
		involvements: db.HcmPerInvolvement.Query().CountX(ctx), files: db.HcmFileRef.Query().CountX(ctx)}
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	s.docketVersion, s.owner = d.Version, d.OwnerMember
	// 未送审草稿没有执行或指令。
	if revision == 0 {
		if db.HcmPerClaim.Query().CountX(ctx) > 0 {
			s.claimState = db.HcmPerClaim.Query().OnlyX(ctx).State
		}
		return s
	}
	// 处置还须保留原实占及本单来源。
	s.seatVersion = db.HcmPerSeat.Query().OnlyX(ctx).Version
	s.claimState = db.HcmPerClaim.Query().Where(hcmperclaim.RevisionID(revision)).OnlyX(ctx).State
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(revision)).OnlyX(ctx)
	s.executionVersion, s.executionState = e.Version, e.State
	s.instructionVersion = db.HcmPerInstruction.Query().OnlyX(ctx).Version
	return s
}
