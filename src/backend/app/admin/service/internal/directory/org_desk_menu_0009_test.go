// 组织待办的菜单资格只认本人现在有效的组织办理授权，和流程接口认可的动作一致。
package directory

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// deskNow0009 固定判定时刻，不受运行时间影响。
var deskNow0009 = time.Date(2027, 1, 2, 4, 0, 0, 0, time.UTC)

// deskRead0009 目录登记全部组织动作，成员只持有给定的一条授权。
func deskRead0009(action string, change func(*scopeproof.Row)) personnelRead {
	cat := scopecatalog.Catalog{Version: "v1"}
	// 组织和人事的同名动作用不同标识，不能互相借用。
	for _, code := range []string{"create", "update", "move", "merge", "disable", "submit", "withdraw", "approve", "review",
		"return", "recover", "exception_return", "audit", "download", "read", "view"} {
		cat.Items = append(cat.Items, scopecatalog.Item{ID: "org." + code, Resource: "organization", Action: code})
	}
	cat.Items = append(cat.Items, scopecatalog.Item{ID: "per.approve", Resource: "personnel", Action: "approve"})
	row := scopeproof.Row{ItemID: action, ObjectID: "brand", Kind: "COMPANY", Key: "2", Until: deskNow0009.Add(time.Hour)}
	if change != nil {
		change(&row)
	}
	return personnelRead{q: policy.Request{At: deskNow0009}, cat: cat, proof: scopeproof.Inspection{Rows: []scopeproof.Row{row}}}
}

// TestORGDesk0009Actions 能发起、审批或处置才有入口，单有提交、下载和查看不算。
func TestORGDesk0009Actions(t *testing.T) {
	for action, want := range map[string]bool{
		"org.create": true, "org.update": true, "org.move": true, "org.merge": true, "org.disable": true,
		"org.approve": true, "org.review": true, "org.recover": true, "org.exception_return": true, "org.audit": true,
		// 下面这些单独持有时，流程接口不会给出任何单据。
		"org.submit": false, "org.withdraw": false, "org.return": false, "org.download": false,
		"org.read": false, "org.view": false, "per.approve": false, "org.unknown": false,
	} {
		require.Equal(t, want, deskRead0009(action, nil).orgDesk(false), action)
	}
}

// TestORGDesk0009Limits 过期和带工资组限制的授权不能办理组织变更，也就没有入口。
func TestORGDesk0009Limits(t *testing.T) {
	expired := deskRead0009("org.approve", func(r *scopeproof.Row) { r.Until = deskNow0009 })
	require.False(t, expired.orgDesk(false))
	grouped := deskRead0009("org.approve", func(r *scopeproof.Row) { r.Group = "pay1" })
	require.False(t, grouped.orgDesk(false))
}

// TestORGDesk0009Config 能配置审批规则的人，只在账套登记过组织事项时才有入口。
func TestORGDesk0009Config(t *testing.T) {
	r := deskRead0009("per.approve", nil)
	require.False(t, r.orgDesk(false))
	require.True(t, r.orgDesk(true))
	// 没有组织事项时规则页没有内容可配。
	r.cat.Items = r.cat.Items[len(r.cat.Items)-1:]
	require.False(t, r.orgDesk(true))
}
