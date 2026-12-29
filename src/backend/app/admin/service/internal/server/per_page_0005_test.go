// 入职页面在真实授权和隔离合成库中核对返回。
package server_test

import (
	"github.com/stretchr/testify/require"
	org "go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"testing"
)

// TestPERPage0005Scopes 只列实际获权的公司门店组合。
func TestPERPage0005Scopes(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	db, ctx := x.db.Client, x.ctx
	// 合成雇主与门店使用同一个核准目录。
	store := db.HcmOrgVersion.Query().Where(org.OrgID(4001)).OnlyX(ctx)
	db.HcmOrgVersion.Update().Where(org.OrgID(*store.ParentID)).SetCode("co1").SetName("合成公司").ExecX(ctx)
	out := x.reader.call(t, "enterprise-personnel/drafts/posts", object{"scopesOnly": true, "day": x.day}, 200)
	require.Equal(t, []any{object{"company": "co1", "companyName": "合成公司", "store": "4001", "storeName": "一店"}}, out["scopes"])
	require.Empty(t, out["items"])
}

// TestPERPage0005PostNames 姓名和岗位来自当日任职，不能混入别店。
func TestPERPage0005PostNames(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	db, ctx := x.db.Client, x.ctx
	db.HcmPerPerson.Update().SetDisplayName("合成上级").ExecX(ctx)
	db.HcmPerPostVersion.Update().SetReportsTo("post1").ExecX(ctx)
	q := object{"store": "4001", "company": "co1", "day": x.day}
	out := x.reader.call(t, "enterprise-personnel/drafts/posts", q, 200)
	row := out["items"].([]any)[0].(object)
	require.Contains(t, row["organizationPath"], "一店")
	require.Equal(t, "一店", row["departmentName"])
	require.Equal(t, []any{object{"key": x.supervisor, "name": "合成上级", "position": "post1", "positionName": "合成店员"}}, row["managers"])
	q["store"] = "4999"
	require.NotContains(t, x.reader.call(t, "enterprise-personnel/drafts/posts", q, 403), "items")
}
