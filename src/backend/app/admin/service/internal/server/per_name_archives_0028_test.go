// 复用正式名单入口核准、建档后，以实际办理产物验证无图原档。
package server_test

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0028OpeningArchive 真实启用记录按人员归属追到原单，不补写原单状态。
func TestPER0028OpeningArchive(t *testing.T) {
	x := startFormal0037(t)
	job := openFirst60(t, x)
	tx, err := x.db.Client.Tx(x.ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	d := tx.HcmPerDocket.Query().OnlyX(x.ctx)
	rows := []perstore.Candidate{{ID: job.PersonID}}
	require.NoError(t, data.MarkNamePhotos(x.ctx, tx, d, rows))
	require.Equal(t, "NEVER", rows[0].Photo)
}

// TestPER0028ArchiveSidesHTTP 分拍旧证件的每面都须展示，少看一面不能出结论。
func TestPER0028ArchiveSidesHTTP(t *testing.T) {
	x := startNameFormal0037(t)
	x.store.Reviewers = directory.DispatchNameReviewers
	a := formalApplicant0037{Name: "同名分拍员工"}
	x.prepareApplicant0037(t, a)
	old := employSides28(t, x)
	x.prepareApplicant0037(t, a)
	v := x.fill0037(t, x.register0037(t))
	task := openSingleNameTask28(t, x)
	require.Equal(t, old, task.CandidateId)
	require.Len(t, task.Originals, 3)
	require.False(t, task.Originals[0].Candidate)
	require.True(t, task.Originals[1].Candidate)
	require.True(t, task.Originals[2].Candidate)
	require.ElementsMatch(t, []string{"ID_FRONT", "ID_BACK"}, []string{task.Originals[1].Category, task.Originals[2].Category})
	// 看完本人和候选一面仍不足以提交。
	viewSides28(t, x, task)
	verifyPhotoFields28(t, v)
	approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
}

// employSides28 开立真实分拍原档，原经办和审批人按件核验并办理到岗。
func employSides28(t *testing.T, x *formal0037) int64 {
	t.Helper()
	v, f := x.selfOpen0035(t, x.register0037(t))
	x.selfBegin0037(t, v, f, v.selfRead0037(t, f))
	photos := map[string][]byte{}
	for _, kind := range []string{"ID_FRONT", "ID_BACK", "BANK_CARD"} {
		photos[kind] = draftImage(t)
		v.selfPhotoBytes37(t, f, kind, photos[kind])
	}
	// 两面各自上传，完整声明后再进入经办核验。
	v.selfDeclare0037(t, f, v.selfRead0037(t, f))
	v.readDraft0037(t)
	verifyPhotoFields28(t, v)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	approveSides28(t, v, sent, photos)
	return x.arrive0037(t, v, approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))).PersonID
}

// approveSides28 审批需要两面内容均与本人原始上传一致。
func approveSides28(t *testing.T, v *intake0035, sent object, photos map[string][]byte) {
	t.Helper()
	set, err := data.DocketOriginals(v.d)
	require.NoError(t, err)
	require.Len(t, set.Files, 2)
	for _, file := range set.Files {
		v.file, v.body = file, photos[file.Category]
		v.view(t, v.checker, sent)
	}
}

// viewSides28 独立核对人按详情中实际定位逐件核看。
func viewSides28(t *testing.T, x *formal0037, task *api.NameTask) {
	t.Helper()
	nameHTTP28(x)
	for i, file := range task.Originals {
		if i == 2 {
			rosterDecision60(t, x, task, 409)
		}
		x.checker.call(t, "enterprise-personnel/names/original", object{"reviewId": fmt.Sprint(task.ReviewId),
			"candidateId": fmt.Sprint(task.CandidateId), "assetId": fmt.Sprint(file.AssetId)}, 200)
	}
	rosterDecision60(t, x, task, 200)
}

// TestPER0028EntryArchiveHTTP 入职本人有新证，已启用旧档无图，必须分别核看。
func TestPER0028EntryArchiveHTTP(t *testing.T) {
	x := openingNameEnv60(t)
	x.prepareApplicant0037(t, formalApplicant0037{Name: "合成上级"})
	old := x.db.Client.HcmPerEmployment.Query().OnlyX(x.ctx)
	marker, err := x.store.Keys.DocumentMarker("CN_ID", []byte("11010519491231002X"))
	require.NoError(t, err)
	x.db.Client.HcmPerIdentifier.Create().SetTenantID(1).SetOriginBookID(old.OriginBookID).SetRevisionID(old.RevisionID).
		SetPersonID(old.PersonID).SetKind("VERIFIED").SetNamespace("CN_ID").SetSourceKey("verify").SetValueKey(marker).
		SetValidFrom(old.ValidFrom).SetProofRef(old.RelationProof).ExecX(x.ctx)
	v := x.fill0037(t, x.register0037(t))
	task := openSingleNameTask28(t, x)
	require.Equal(t, old.PersonID, task.CandidateId)
	verifyEntryArchive28(t, x, task)
	verifyPhotoFields28(t, v)
	approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
}

// verifyEntryArchive28 看过旧档但未看新证、看过新证但旧依据变化时都须停办。
func verifyEntryArchive28(t *testing.T, x *formal0037, task *api.NameTask) {
	require.Len(t, task.Originals, 1)
	require.NotNil(t, task.Roster)
	require.Equal(t, "AVAILABLE", task.Roster.SubjectPhotoState)
	require.Equal(t, "NEVER", task.Roster.CandidatePhotoState)
	require.Equal(t, "REVIEW", task.Roster.Source)
	require.Equal(t, "DIFFERENT", task.Roster.Comparison)
	require.Len(t, task.Roster.History, 1)
	nameHTTP28(x)
	rosterDecision60(t, x, task, 409)
	x.checker.call(t, "enterprise-personnel/names/original", object{"reviewId": fmt.Sprint(task.ReviewId), "candidateId": fmt.Sprint(task.CandidateId), "assetId": fmt.Sprint(task.Originals[0].AssetId)}, 200)
	// 旧依据换版后只剩新证已看，重新打开旧依据后才能签署。
	x.db.Client.HcmPerIdentifier.Update().AddVersion(1).ExecX(x.ctx)
	rosterDecision60(t, x, task, 409)
	reopened := nameTask28(t, x.checker, task.ReviewId)
	rosterDecision60(t, x, reopened, 200)
}

// TestPER0028CopyExpiryHTTP 已派发的副本不能延长候选原证件的读取期限。
func TestPER0028CopyExpiryHTTP(t *testing.T) {
	x := startNameFormal0037(t)
	a := formalApplicant0037{Name: "同名原档截止"}
	job := x.employ0037(t, a)
	x.prepareApplicant0037(t, a)
	x.fill0037(t, x.register0037(t))
	task := openSingleNameTask28(t, x)
	require.Equal(t, job.PersonID, task.CandidateId)
	// 核对任务和副本仍在，原档先到期。
	old := x.db.Client.HcmPerDocket.Query().Where(hcmperdocket.PersonID(job.PersonID), hcmperdocket.Kind("ENTRY")).OnlyX(x.ctx)
	files, err := data.DocketOriginals(old)
	require.NoError(t, err)
	require.Len(t, files.Files, 1)
	use := x.db.Client.HcmPerRetention.Query().Where(hcmperretention.SecretID(files.Files[0].Secret)).OnlyX(x.ctx)
	x.db.Client.HcmPerRetention.UpdateOne(use).SetUseUntil(time.Now().UTC()).AddVersion(1).ExecX(x.ctx)
	out := x.checker.call(t, nameTaskPath, object{"reviewId": fmt.Sprint(task.ReviewId)}, 503)
	require.NotContains(t, out, "originals")
}
