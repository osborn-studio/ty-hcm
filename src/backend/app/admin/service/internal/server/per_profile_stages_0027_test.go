// 资料证明分阶段上传仅允许原申请的人员、用途和持权经办继续办理。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	dk "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
)

// TestPER0027ProfileStages 完成传输后变更人员、用途或撤销经办权，原件和表单均不能写入。
func TestPER0027ProfileStages(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
	one := x.employ0037(t, formalApplicant0037{})
	two := x.employ0037(t, formalApplicant0037{})
	grant := perDirect(t, x.fixture, x.maker.User.UserID, "identity_edit")
	raw := draftImage(t)
	base := cardUploadBase27(cardUpload27Input{personID: fmt.Sprint(one.PersonID), requestID: rand.Text(), edition: 1, raw: raw})
	delete(base, "basis")
	base["purpose"], base["category"], base["phase"] = "NAME", "PROOF", "BEGIN"
	first := x.reader.call(t, materialPath27, base, 200)
	// 归单前记录本次草稿及原件基线。
	db, ctx := x.db.Client, x.ctx
	draft := db.HcmPerDocket.Query().Where(dk.CaseID(cardID27(t, first["caseId"]))).OnlyX(ctx)
	count := db.HcmPerAsset.Query().CountX(ctx)
	uploadParts27(t, x.reader, base, raw)
	x.rejectChangedUpload27(t, base, two.PersonID)
	x.rejectRevokedUpload27(t, base, raw, grant)
	require.Equal(t, count, db.HcmPerAsset.Query().CountX(ctx))
	require.Equal(t, draft.Form, db.HcmPerDocket.GetX(ctx, draft.ID).Form)
	require.Equal(t, draft.Version, db.HcmPerDocket.GetX(ctx, draft.ID).Version)
}

// rejectChangedUpload27 同一经办即使同时管理两人也不能把分块转到其他人或用途。
func (x *formal0037) rejectChangedUpload27(t *testing.T, base object, person int64) {
	t.Helper()
	bad := clone27(base)
	bad["phase"], bad["personId"] = "ATTACH", fmt.Sprint(person)
	x.reader.call(t, materialPath27, bad, 409)
	bad = clone27(base)
	bad["phase"], bad["purpose"] = "ATTACH", "ID"
	x.reader.call(t, materialPath27, bad, 409)
}

// rejectRevokedUpload27 撤权后重复合法首块或申请合件都要重新核权。
func (x *formal0037) rejectRevokedUpload27(t *testing.T, base object, raw []byte, grant object) {
	t.Helper()
	revokeCardGrant27(t, x, "maker", cardGrants27{maker: grant})
	chunk := raw[:min(len(raw), 40960)]
	part := clone27(base)
	part["phase"], part["ordinal"] = "PART", 1
	part["content"], part["partDigest"] = base64.StdEncoding.EncodeToString(chunk), fmt.Sprintf("%x", sha256.Sum256(chunk))
	x.reader.call(t, materialPath27, part, 403)
	attach := clone27(base)
	attach["phase"] = "ATTACH"
	x.reader.call(t, materialPath27, attach, 403)
}
