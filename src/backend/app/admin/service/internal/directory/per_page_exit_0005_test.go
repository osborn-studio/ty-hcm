// 离职审批前和执行后两批办结事项不重叠。
package directory

import (
	"testing"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPERPage0005ExitTotals 已确认项无需生成跟进件，后补办结应另行累计。
func TestPERPage0005ExitTotals(t *testing.T) {
	a := &approvalTicket{pool: &personnelTaskPool{}}
	a.body.Term = &perstore.TermProof{Items: []perstore.ExitItem{
		{Kind: "CUSTOM", State: "CONFIRMED"}, {Kind: "CUSTOM", State: "PENDING"}, {Kind: "SYSTEM", State: "CONFIRMED"},
	}}
	p := pageTicket{t: a, row: &api.PersonnelPageRow{}, duty: "handle"}
	p.pageHandover(1)
	require.Nil(t, p.row.Handover)
	// 使用同版的字段授权后，系统结算项不计入自填交接。
	a.pool.fields.Matrix = per.FieldMatrix{"handle": {"handover": "read"}}
	p.pageHandover(0)
	require.Equal(t, "1/2", p.row.GetHandover())
	p.pageHandover(1)
	require.Equal(t, "2/2", p.row.GetHandover())
}
