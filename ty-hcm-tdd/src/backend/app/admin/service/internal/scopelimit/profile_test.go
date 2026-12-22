// 单项和批量修订必须持久化同一份业务限制，并且不允许绕过原修订。
package scopelimit

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// approvedProfile 使用两个有区别的字段用途，审批节点和状态均明确。
func approvedProfile() *scopecatalog.Profile {
	return &scopecatalog.Profile{Fields: map[string][]string{"wage": {"masked", "read"}}, States: []string{"checking", "pending"}, Flow: "approve", Node: "manager"}
}

// TestProfileGrant 单项持久化指定人员和工资组，回读核对字段、状态及流程节点。
func TestProfileGrant(t *testing.T) {
	f := setup(t)
	in := f.in
	in.Profile = approvedProfile()
	in.Objects = []Object{{Kind: "PERSON", Key: "p9", Group: "day", Source: "v1"}}
	g := f.apply(in)
	objects, err := Decode(g)
	if err != nil || len(objects) != 1 || objects[0] != in.Objects[0] || !MatchesProfile(g, in.Profile) || MatchesProfile(g, nil) {
		t.Fatal("组织对象或完整字段流程授权未保留", err)
	}
	// 活跃修订不能由旧请求降为无流程或无限制。
	in.At = in.At.Add(time.Minute)
	in.Profile = nil
	f.reject(in, roles.ErrConflict)
}

// TestProfileMismatch 不得将损坏或部分相同的存量限制认作当前核准。
func TestProfileMismatch(t *testing.T) {
	f := setup(t)
	in := f.in
	in.Profile = approvedProfile()
	g := f.apply(in)
	g.StateSet = []byte(`["pending","checking"]`)
	if !MatchesProfile(g, in.Profile) {
		t.Fatal("状态集排列改变授权")
	}
	restricted := approvedProfile()
	restricted.Fields["wage"] = []string{"masked"}
	if MatchesProfile(g, restricted) {
		t.Fatal("用途扩大")
	}
	restricted = approvedProfile()
	restricted.Node = "finance"
	if MatchesProfile(g, restricted) {
		t.Fatal("节点错配")
	}
}

// TestProfileDuplicate 拒绝重复键覆盖原有字段约束。
func TestProfileDuplicate(t *testing.T) {
	f := setup(t)
	in := f.in
	in.Profile = approvedProfile()
	g := f.apply(in)
	g.FieldPolicy = []byte(`{"wage":["raw"],"wage":["masked","read"]}`)
	if MatchesProfile(g, in.Profile) {
		t.Fatal("重复字段被覆盖")
	}
}
