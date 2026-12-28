// 姓名更正时本人新证件和旧档名册需分别查看，不能用改名证明代替证件。
package server_test

import (
	"encoding/base64"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
)

// TestPER0028ProfileArchiveHTTP 更正本人独立交证，对方无图时核看旧档后方可签署。
func TestPER0028ProfileArchiveHTTP(t *testing.T) {
	x := startProfileNameFormal26(t)
	job := x.employ0037(t, formalApplicant0037{})
	old := x.db.Client.HcmPerEmployment.Query().Where(e.PersonIDNEQ(job.PersonID)).OnlyX(x.ctx)
	oldArchive28(t, x, old)
	body := draftImage(t)
	in := x.identityInputFor26(t, job.PersonID, "NAME", object{"value": "合成上级", "nameDocument": object{"content": body, "extension": "png", "category": "ID_BOTH"}})
	out := x.reader.call(t, profilePath26+"identity", in, 200)
	task := openSingleNameTask28(t, x)
	require.Equal(t, old.PersonID, task.CandidateId)
	require.Len(t, task.Originals, 1)
	require.False(t, task.Originals[0].Candidate)
	// 原件按本任务请求，不能交付普通改名证明。
	profileNameHTTP26(x)
	rosterDecision60(t, x, task, 409)
	res := x.checker.call(t, "enterprise-personnel/names/original", object{"reviewId": fmt.Sprint(task.ReviewId), "candidateId": fmt.Sprint(task.CandidateId), "assetId": fmt.Sprint(task.Originals[0].AssetId)}, 200)
	require.True(t, base64.StdEncoding.EncodeToString(body) == res["content"])
	require.Equal(t, "DIFFERENT", task.GetRoster().GetComparison())
	require.Len(t, task.GetRoster().GetHistory(), 1)
	rosterDecision60(t, x, task, 200)
	require.Equal(t, "APPROVED", approvalConfirm(t, x.checker, approvalAction(out, "APPROVE"))["state"])
}
