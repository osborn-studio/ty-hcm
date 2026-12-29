// 用 0002 已确定的临时引用与密封格式验证无入职日期的待发起草稿。
package server_test

import (
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/directory"
	"testing"
)

// TestPERPage0001Unissued 页面原单还未发起，不应被审批查询误删。
func TestPERPage0001Unissued(t *testing.T) {
	x := startFormal0037(t)
	d := x.register0037(t)
	db, ctx := x.db.Client, x.ctx
	const number = "7320179001"
	subject := directory.EntrySubject(d.TenantID, number)
	cmd := db.HcmPerSecret.Query().Where(s.CaseID(d.CaseID), s.Item("OFFER")).OnlyX(ctx).CommandID
	use := data.SecretUse{Tenant: d.TenantID, Book: d.BookID, Command: *cmd, Case: d.CaseID, Company: d.CompanyKey, Subject: subject, Scope: fmt.Sprintf("ENTRY/%d/PAGE/%d", d.RevisionID, *cmd)}
	// 合成单只保留页面草稿的引用，不给列表明文。
	id := sealDraft1(t, x, use)
	form := fmt.Sprintf(`{"pageNumber":"%s","pageContent":"%d"}`, number, id)
	db.HcmPerDocket.UpdateOne(d).SetSubjectKey(subject).SetStage("DRAFT").SetFillMode("NONE").ClearWriterRef().ClearEffectiveOn().SetForm([]byte(form)).ExecX(ctx)
	row := pageList1(t, x.reader, "entries", object{"tab": "待发起", "keyword": "合成暂存"})
	require.Contains(t, row["actions"], "EDIT")
	require.Contains(t, row["actions"], "DELETE")
	require.NotContains(t, row, "amount")
	require.Equal(t, number, row["draftTarget"].(object)["sourceKey"])
	require.Equal(t, fmt.Sprint(d.RevisionID), row["revisionId"])
}

// sealDraft1 姓名与安排合为一个受控原件，查询不需要工资。
func sealDraft1(t *testing.T, x *formal0037, u data.SecretUse) int64 {
	t.Helper()
	tx, err := x.db.Client.Tx(x.ctx)
	require.NoError(t, err)
	repo := data.SecretRepo{Keys: x.keys.Tenant(u.Tenant)}
	raw := []byte(`{"name":"合成暂存","terms":{"store":"4001","company":"co1","amount":"1234.00"}}`)
	ref, err := repo.Write(x.ctx, tx, data.SecretWrite{Use: u, Item: "OFFER", Plain: raw})
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	return ref.ID
}
