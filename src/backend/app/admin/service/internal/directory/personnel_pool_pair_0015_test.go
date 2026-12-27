// 同一审批候选的各授权先分别验必看资料，再按受托、委托两侧配对。
package directory

import (
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// permission15 以一条完整的审批动作授权核实原件，按例子移除其中一项必看权。
func permission15(id int64, missing string) poolGrant {
	at := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	row := scopeproof.Row{BookID: 1, DirectID: id, First: "2026-12-01", Last: "2026-12-31", Until: at.Add(time.Hour)}
	q := policy.Request{Tenant: 1, Book: 1, Member: 7, At: at, Date: "2026-12-20", Actor: "hr", Maker: "maker",
		Menu: "personnel", Objects: []string{"a"}, Action: "approve", Flow: "approve", Node: "approve", State: "APPROVING",
		Fields: map[string]string{"identity.photo": "original"}}
	profile := scopecatalog.Profile{Flow: "approve", Node: "approve", States: []string{"PENDING", "APPROVING"},
		Fields: map[string][]string{"staffNo": {"read"}, "arrivalDate": {"read"}, "name": {"read"},
			"identity.number": {"read"}, "identity.photo": {"original"}, "salary": {"read"}}}
	delete(profile.Fields, missing)
	access := per.FieldAccess{Subject: "employee"}
	authorized := access.AllowsVersion(q, []policy.Grant{approvalGrant(q, profile, row)}, per.InitialFieldMatrix())
	return poolGrant{row: row, original: authorized}
}

// TestPER0015GrantPair 双方首行均不含原件用途，后面的完整行必须胜出。多对完整来源须稳定选中同一对。
func TestPER0015GrantPair(t *testing.T) {
	left := []poolGrant{permission15(1, "identity.photo"), permission15(2, ""), permission15(3, "")}
	right := []poolGrant{permission15(4, "identity.photo"), permission15(5, ""), permission15(6, "")}
	for _, reverse := range []bool{false, true} {
		if reverse {
			slices.Reverse(left)
		}
		for range 2 {
			got, ok := delegatedPair(left, right)
			if !ok || !got.canView() || got.references() != [2]string{"direct:2", "direct:5"} {
				t.Fatal("没有选中双方完整且顺序稳定的原件授权")
			}
			slices.Reverse(right)
		}
	}
}

// TestPER0015GrantFragments 证件原件和工资权分落两行，任一侧都不得借另一行或另一方补齐。
func TestPER0015GrantFragments(t *testing.T) {
	broken := []poolGrant{permission15(1, "identity.photo"), permission15(2, "salary")}
	full := []poolGrant{permission15(3, "")}
	for _, sides := range [][2][]poolGrant{{broken, full}, {full, broken}, {broken, broken}} {
		got, ok := delegatedPair(sides[0], sides[1])
		if !ok || got.canView() {
			t.Fatal("拼接不完整授权或丢失原有退回来源")
		}
	}
	if _, ok := delegatedPair(nil, full); ok {
		t.Fatal("无受托人独立授权仍产生委托来源")
	}
	if _, ok := delegatedPair(full, nil); ok {
		t.Fatal("无委托人独立授权仍产生委托来源")
	}
}
