package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
)

// TestPER0071LateSame 核对人选同人后不得沿用原批准发号、合并或另建档案。
func TestPER0071LateSame(t *testing.T) {
	x, _ := startNameEnv28(t, nameCatalog28)
	x.employ0037(t, formalApplicant0037{})
	person := formalApplicant0037{Name: "到岗前同名补核"}
	x.prepareApplicant0037(t, person)
	d := x.register0037(t)
	v, ap := x.approve0037(t, d)
	x.employ0037(t, person.applicant0037(3))
	x.platform.Materials = func(int64) data.SecretRepo { return v.store }
	// 后办员工已在册，补核前后均不能执行原单。
	q := entryAction(ap, "DISPATCH")
	x.reader.call(t, approvalPath+"preview", q, 409)
	before := personSnapshots71(t, x)
	reviewLateSame71(t, x)
	x.reader.call(t, approvalPath+"preview", q, 409)
	require.ElementsMatch(t, before, personSnapshots71(t, x))
	require.False(t, x.db.Client.HcmPerStaffOwner.Query().Where(hcmperstaffowner.SubjectKey(d.SubjectKey)).ExistX(x.ctx))
}

// reviewLateSame71 用同一候选和版本先拒绝经办再让独立核对人核看并提交。
func reviewLateSame71(t *testing.T, x *formal0037) {
	task := openSingleNameTask28(t, x)
	require.NotEmpty(t, task.Originals)
	q := object{"reviewId": fmt.Sprint(task.ReviewId), "expected": fmt.Sprint(task.Version), "generation": task.Generation,
		"candidateId": fmt.Sprint(task.CandidateId), "verdict": "SAME", "reason": "已当面核对合成原件，判断为同一人", "requestId": rand.Text()}
	const path = "enterprise-personnel/names/decide"
	x.reader.call(t, path, q, 403)
	for _, file := range task.Originals {
		x.checker.call(t, "enterprise-personnel/names/original", object{"reviewId": q["reviewId"], "candidateId": q["candidateId"], "assetId": fmt.Sprint(file.AssetId)}, 200)
	}
	q["requestId"] = rand.Text()
	x.checker.call(t, path, q, 200)
}

// personSnapshots71 只比较档案全字段，不比较 Ent 客户端和钩子。
func personSnapshots71(t *testing.T, x *formal0037) []string {
	t.Helper()
	var rows []string
	for _, person := range x.db.Client.HcmPerPerson.Query().AllX(x.ctx) {
		b, err := json.Marshal(person)
		require.NoError(t, err)
		rows = append(rows, string(b))
	}
	return rows
}
