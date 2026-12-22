// 企业角色模板按原受控目录发布完整事项，不由模板请求传入字段用途。
package rolepolicy

import (
	"errors"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopelimit"
)

// withProfile 修改测试专用核准模板，保留原权限及菜单投影。
func (f *fixture) withProfile() *scopecatalog.Profile {
	value := &scopecatalog.Profile{Fields: map[string][]string{"wage": {"read", "masked"}}, States: []string{"review", "pending"}, Flow: "approve", Node: "finance"}
	f.cat.Items[0].Profile = value
	f.publish(f.cat)
	return value
}

// TestProfilePublished 模板持久化后相同的五维项可以回读及复制。核准范围发生变化后禁止沿用。
func TestProfilePublished(t *testing.T) {
	f := setup(t, "hcm:hr")
	p := f.withProfile()
	f.apply(f.rules[:1])
	g := f.grant()
	if !scopelimit.MatchesProfile(g, p) || g.NodeCode == nil || *g.NodeCode != "finance" || g.FlowAction == nil || *g.FlowAction != "approve" {
		t.Fatal("批量下发丢失流程或用途")
	}
	current := f.read()
	if len(current.Current) != 1 || len(current.Copyable) != 1 {
		t.Fatal("相同业务条件不能回读和复制")
	}
	f.checkStale(t, p, g.ID)
}

// checkStale 限定字段改变时，必须隐藏不再匹配的业务项，也不能经空模板删除。
func (f *fixture) checkStale(t *testing.T, p *scopecatalog.Profile, prior int64) {
	t.Helper()
	p.Fields["wage"] = []string{"raw"}
	f.publish(f.cat)
	stale := f.read()
	if len(stale.Current) != 0 || len(stale.Copyable) != 0 {
		t.Fatal("特殊授权被当作新权限复制")
	}
	if err := Apply(f.ctx, f.tx, f.q, f.rules[:1]); !errors.Is(err, roles.ErrForbidden) {
		t.Fatal("来源错配仍允许扩大上限", err)
	}
	f.apply(nil)
	if f.grant().ID != prior {
		t.Fatal("隐藏授权被空模板覆盖")
	}
}

// TestProfileFingerprint 未发布事项也应冻结本次预览依赖，条件顺序变化不影响摘要。
func TestProfileFingerprint(t *testing.T) {
	f := setup(t, "hcm:employee")
	p := f.withProfile()
	before := f.read().Fingerprint
	slices.Reverse(p.States)
	slices.Reverse(p.Fields["wage"])
	f.publish(f.cat)
	if f.read().Fingerprint != before {
		t.Fatal("同一条件的排列改变模板预览")
	}
	// 原模板版本、对象、菜单和动作均保持不变，只替换节点。
	p.Node = "owner"
	f.publish(f.cat)
	if f.read().Fingerprint == before {
		t.Fatal("同一核准版本下节点变化未失效")
	}
	f.q.ExpectedFingerprint = before
	if err := Apply(f.ctx, f.tx, f.q, f.rules[:1]); !errors.Is(err, roles.ErrConflict) {
		t.Fatal("过时预览仍可通过", err)
	}
}
