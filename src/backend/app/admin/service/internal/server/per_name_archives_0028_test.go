// 复用正式名单入口核准、建档后，以实际办理产物验证无图原档。
package server_test

import (
	"fmt"
	"testing"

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
	v, m := x.beginFill0037(t, x.register0037(t))
	confirmed, photos := m.Write.Confirm, map[string][]byte{}
	m.Write.Confirm = nil
	for _, kind := range []string{"ID_FRONT", "ID_BACK", "BANK_CARD"} {
		photos[kind] = v.photo0037(t, &m, kind)
	}
	m.Write.Confirm = confirmed
	v.sign0037(t, m)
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
