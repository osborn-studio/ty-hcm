// 原工号待核按获权经历显示公司和门店，不通过内部编码猜名称。
package server_test

import (
	"github.com/stretchr/testify/require"
	org "go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"testing"
)

// TestPERPage0005OldNames 只在已通过核对人许可的行展示目录名称。
func TestPERPage0005OldNames(t *testing.T) {
	x := startFormal0037(t)
	db, ctx := x.db.Client, x.ctx
	store := db.HcmOrgVersion.Query().Where(org.OrgID(4001)).OnlyX(ctx)
	db.HcmOrgVersion.Update().Where(org.OrgID(*store.ParentID)).SetCode("co1").SetName("合成公司").ExecX(ctx)
	z := x.beginOldStaff0030(t)
	z.attach0030(t)
	// 经办人不能自行核对。
	q := object{"name": z.person.Name, "page": 1, "pageSize": 20}
	require.Empty(t, z.reader.call(t, oldStaffPath+"tasks", q, 200)["items"])
	row := z.checker.call(t, oldStaffPath+"tasks", q, 200)["items"].([]any)[0].(object)
	require.Equal(t, "合成公司", row["companyName"])
	require.Equal(t, "一店", row["storeName"])
}
