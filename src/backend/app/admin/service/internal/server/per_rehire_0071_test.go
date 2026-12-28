// P62 复聘首次打开只带入授权且仍然有效的历史值，原照片不能沿用。
package server_test

import (
	"context"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"
)

// TestPER0071Rehire 在本人未填写任何值前检查原资料，重拍两类原件才可声明。
func TestPER0071Rehire(t *testing.T) {
	a, _ := confirmedRehire51(t)
	a.grant52(t, a.maker.User.UserID, "roster")
	a.prepareApplicant0037(t, formalApplicant0037{Existing: a.job.PersonID, Entry: a.today0037()})
	v, f := a.selfOpen0035(t, a.register0037(t))
	view := v.selfRead0037(t, f)
	values, _ := view["values"].(object)
	// 比较首次入职的六项原值，失败只列字段名。
	for key, want := range (formalApplicant0037{}).applicant0037(1).details0037() {
		require.True(t, values[key] == want, "未带出 %s", key)
		require.Contains(t, view["allowed"], key)
	}
	require.NotContains(t, values, "identity.photo")
	require.NotContains(t, values, "bank.photo")
	v.retake51(t, f)
	v.selfDeclare0037(t, f, v.selfRead0037(t, f))
}

// TestPER0071RehireWithoutHistory 没有旧店名册权限时，原值不进入新单。
func TestPER0071RehireWithoutHistory(t *testing.T) {
	a, _ := confirmedRehire51(t)
	a.prepareApplicant0037(t, formalApplicant0037{Existing: a.job.PersonID, Entry: a.today0037()})
	v, f := a.selfOpen0035(t, a.register0037(t))
	view := v.selfRead0037(t, f)
	for key := range (formalApplicant0037{}).applicant0037(1).details0037() {
		require.NotContains(t, view["values"], key)
	}
}

// TestPER0071RehirePurged 旧工作清除完成后，原标记可复核，不能回显或自动复制号码。
func TestPER0071RehirePurged(t *testing.T) {
	a, _ := clearedExit55(t)
	a.grant52(t, a.maker.User.UserID, "roster")
	a.prepareApplicant0037(t, formalApplicant0037{Existing: a.job.PersonID, Entry: a.today0037()})
	a.prior.supplied = document0037(71)
	v, f := a.selfOpen0035(t, a.register0037(t))
	view := v.selfRead0037(t, f)
	require.NotEmpty(t, view["values"])
	for _, key := range []string{"identity.number", "identity.photo", "bank.number", "bank.name", "bank.photo"} {
		require.NotContains(t, view["values"], key)
	}
	// 本人必须自己重填已清项并重新拍照。
	values := (formalApplicant0037{Identity: document0037(71)}).applicant0037(1).details0037()
	for key := range view["values"].(object) {
		delete(values, key)
	}
	v.selfSave0037(t, f, values)
	v.retake51(t, f)
	v.selfDeclare0037(t, f, v.selfRead0037(t, f))
	v.readDraft0037(t)
	v.verifyAllEntries37(t)
	approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
}

// matchQuery71 新填的证件只生成核对标记，仍由原有 LockCandidates 逐位核对本人根。
func (k *known0037) matchQuery71(ctx context.Context, tx *ent.Tx, store data.SecretRepo) (data.CandidateQuery, error) {
	if k.supplied == "" {
		return store.EntryCandidate(ctx, tx, k.source)
	}
	marker, err := store.Keys.DocumentMarker("CN_ID", []byte(k.supplied))
	return data.CandidateQuery{Tenant: k.person.TenantID, Name: k.person.DisplayName, Document: "CN_ID", Marker: marker}, err
}
