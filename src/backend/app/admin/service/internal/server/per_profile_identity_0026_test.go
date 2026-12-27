// 姓名和证件从真实工作、上传证明与独立审批走到自动采用，不能借旧批准件。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	id "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	res "go-wind-admin/app/admin/service/internal/data/ent/hcmperresolution"
	"go-wind-admin/app/admin/service/internal/roles"
)

// identityCase26 一次只改一个字段，姓名和证件分别建立独立修订。
type identityCase26 struct {
	field string // NAME 或 ID
	kind  string // 证件类型
	value string `json:"-"` // 合成新值
}

// TestPER0026FormalIdentity 两人各覆盖两公司，批准前旧值不变，批准后新值与归属可追溯。
func TestPER0026FormalIdentity(t *testing.T) {
	cases := []identityCase26{{field: "NAME", value: "合成更正姓名"}, {field: "ID", kind: "CN_ID", value: document0037(90)}}
	for _, tc := range cases {
		t.Run(tc.field, func(t *testing.T) {
			x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
			profileRule26(t, x)
			one := x.employ0037(t, formalApplicant0037{})
			x.employ0037(t, formalApplicant0037{Company: "co2", Existing: one.PersonID})
			// 发布资料规则时已授予本人 identity_edit，不再重复直授同一事项。
			before := x.current26(t, one.PersonID, tc.field)
			basis := x.reader.call(t, profilePath26+"basis", object{"personId": fmt.Sprint(one.PersonID), "field": tc.field}, 200)
			in := identityInput26(t, tc, basis)
			out := x.reader.call(t, profilePath26+"identity", in, 200)
			require.Equal(t, "PENDING", out["state"])
			require.Equal(t, before.ID, x.current26(t, one.PersonID, tc.field).ID)
			preview := x.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 200)
			q := approvalAction(preview, "APPROVE")
			q["requestId"], q["proof"] = rand.Text(), preview["proof"]
			x.reader.call(t, approvalPath+"change", q, 403)
			approved := x.checker.call(t, approvalPath+"change", q, 200)
			require.Equal(t, "APPROVED", approved["state"])
			x.assertIdentity26(t, tc, before, out)
		})
	}
}

// identityInput26 证明材料随本次请求上传，不接受现成资产或批准结论。
func identityInput26(t *testing.T, tc identityCase26, basis object) object {
	t.Helper()
	in := object{"personId": basis["personId"], "field": tc.field, "requestId": rand.Text(), "basis": basis["basis"],
		"value": tc.value, "reason": "本人提交资料更正", "proof": draftImage(t), "extension": "png"}
	if tc.kind != "" {
		in["kind"] = tc.kind
		in["expiry"] = "2030-12-31"
	}
	return in
}

// assertIdentity26 回查现值、版本、归属标记及更正明细。
func (x *formal0037) assertIdentity26(t *testing.T, tc identityCase26, before *ent.HcmPerProfile, out object) {
	t.Helper()
	now := x.current26(t, before.PersonID, tc.field)
	require.Equal(t, before.Edition+1, now.Edition)
	require.NotEqual(t, *before.SecretID, *now.SecretID)
	require.NotNil(t, now.RevisionID)
	require.Equal(t, fmt.Sprint(out["revisionId"]), fmt.Sprint(*now.RevisionID))
	if tc.field == "NAME" {
		person := x.db.Client.HcmPerPerson.GetX(x.ctx, before.PersonID)
		require.Equal(t, tc.value, person.DisplayName)
		return
	}
	x.assertDocument26(t, tc, now)
}

// assertDocument26 新证件建立独立标记和 NUMBER 明细，旧 VERIFIED 指向同一更正修订。
func (x *formal0037) assertDocument26(t *testing.T, tc identityCase26, now *ent.HcmPerProfile) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	secret := db.HcmPerSecret.GetX(ctx, *now.SecretID)
	require.NotNil(t, secret.Marker)
	verified := db.HcmPerIdentifier.Query().Where(id.PersonID(now.PersonID), id.Kind("VERIFIED"), id.ReplacedByIsNil()).OnlyX(ctx)
	require.Equal(t, *secret.Marker, verified.ValueKey)
	require.Equal(t, tc.kind, verified.Namespace)
	old := db.HcmPerIdentifier.Query().Where(id.PersonID(now.PersonID), id.Kind("VERIFIED"), id.ReplacedBy(*now.RevisionID)).OnlyX(ctx)
	require.NotNil(t, old.ReplacedBy)
	items := db.HcmPerResolution.Query().Where(res.RevisionID(*now.RevisionID), res.Kind("NUMBER"), res.TargetType("IDENTIFIER")).AllX(ctx)
	require.Len(t, items, 1)
	require.Equal(t, now.PersonID, *items[0].OldPersonID)
	require.Equal(t, now.PersonID, *items[0].NewPersonID)
	person := db.HcmPerPerson.GetX(ctx, now.PersonID)
	result := roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		_, err := data.LockCandidates(ctx, tx, data.CandidateQuery{Tenant: now.TenantID, Name: person.DisplayName, Document: tc.kind, Marker: *secret.Marker})
		return err
	})
	require.NoError(t, result.Err)
}
