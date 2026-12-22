// 校验核准对象与授权上限不可拆分。
package allocation

import (
	"errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeview"
	"testing"
	"time"
)

// sample 为单一事项建立受控的核准边界。
func sample() (*decision, *api.AllocationInput) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	d := &decision{now: now, zone: time.UTC}
	d.catalog = scopecatalog.Catalog{Version: "v", Items: []scopecatalog.Item{{ID: "read", Objects: []scopecatalog.Object{{ID: "A", Kind: "STORE", Key: "s1", Group: "pay"}}}}}
	d.view.Items = []scopeview.Item{{ID: "read", Usable: true, Until: now.Add(48 * time.Hour), Limit: []string{"A"}, GrantID: 5}}
	return d, &api.AllocationInput{Action: "ASSIGN", UserId: 4, RoleId: 6, GuardVersion: 1, SourceVersion: "v", Reason: "调店", RequestKey: "req", Until: "2026-01-02T00:00:00Z", Choices: []*api.ScopeChoice{{ItemId: "read", ObjectIds: []string{"A"}}}}
}

// TestObject 限制来自服务器，不接受同名换键、过期、重复或越界。
func TestObject(t *testing.T) {
	d, in := sample()
	if err := d.prepare(in); err != nil {
		t.Fatal(err)
	}
	s := d.scopes[0]
	if s.Kind != "STORE" || s.Key != "s1" || s.Group != "pay" || s.Source != "v" || s.GrantID != 5 || s.DateTo.Day() != 1 {
		t.Fatal("核准对象或跨日截止错误")
	}
	for _, bad := range [][]string{{"unknown"}, {"A", "A"}, {""}} {
		d, in = sample()
		in.Choices[0].ObjectIds = bad
		if !errors.Is(d.prepare(in), roles.ErrInvalid) {
			t.Fatal("接受非法范围", bad)
		}
	}
}

// TestChoiceExpiry 覆盖空范围、事项重复、目录停用与撤销夹带输入。
func TestChoiceExpiry(t *testing.T) {
	for _, edit := range []func(*decision, *api.AllocationInput){
		func(d *decision, in *api.AllocationInput) { d.view.Items[0].Limit = nil },
		func(d *decision, in *api.AllocationInput) { d.view.Items[0].Usable = false },
		func(d *decision, in *api.AllocationInput) { in.Choices = append(in.Choices, in.Choices[0]) },
		func(d *decision, in *api.AllocationInput) { in.Until = "2026-01-05T00:00:00Z" },
		func(d *decision, in *api.AllocationInput) { in.Choices[0].DateTo = "2026-02-30" },
		func(d *decision, in *api.AllocationInput) { in.From = "2025-12-31T00:00:00Z" },
		func(d *decision, in *api.AllocationInput) { in.Action = "REVOKE" },
	} {
		d, in := sample()
		edit(d, in)
		if d.prepare(in) == nil {
			t.Fatal("非法条件不应获准")
		}
	}
}
