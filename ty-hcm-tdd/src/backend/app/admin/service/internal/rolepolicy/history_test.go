// 未核准的字段限制、历史目录和平台关系均不应通过修改模板恢复。
package rolepolicy

import (
	"errors"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
	"testing"
)

// TestPolicyUnusableRules 隐藏有特殊字段用途的历史允许项，已撤下的角色关联不能被修复。
func TestPolicyUnusableRules(t *testing.T) {
	f := setup(t, "hcm:hr")
	f.apply(f.rules)
	g := f.grant()
	f.tx.HcmGrant.UpdateOneID(g.ID).SetFieldPolicy([]byte(`{"masked":["amount"]}`)).ExecX(f.ctx)
	v := f.read()
	if len(v.Current) != 1 || len(v.Copyable) != 1 || v.Copyable[0].ItemID != "edit" {
		t.Fatal("特殊限制被降级为一般允许")
	}
	// 软删除后，另一动作也不能用作复制来源或恢复目标。
	f.tx.RolePermission.Update().Where(rolepermission.RoleID(f.q.RoleID)).SetDeletedAt(f.q.At).ExecX(f.ctx)
	if len(f.read().Copyable) != 0 {
		t.Fatal("权限撤下后仍可复制")
	}
	if err := Apply(f.ctx, f.tx, f.q, f.rules); !errors.Is(err, roles.ErrForbidden) {
		t.Fatal("误恢复平台投影", err)
	}
	f.apply(nil)
	if f.tx.HcmGrant.Query().Where(hcmgrant.RevokedAtNotNil()).ExistX(f.ctx) {
		t.Fatal("隐藏授权被空模板删除")
	}
}

// TestPolicyPartialApproval 角色有两家门店但目前只可转授一店，按交集复制并保留旧授权。
func TestPolicyPartialApproval(t *testing.T) {
	f := setup(t, "hcm:management")
	f.rules[0].ObjectIDs = []string{"east", "west"}
	f.apply(f.rules[:1])
	// 目录收窄时，只允许复制剩余获权对象。
	f.cat.Items[0].Objects = f.cat.Items[0].Objects[1:]
	f.publish(f.cat)
	got := f.read()
	if len(got.Copyable) != 1 || !slices.Equal(got.Copyable[0].ObjectIDs, []string{"west"}) {
		t.Fatal("越范围复制")
	}
	f.apply(nil)
	if f.grant().RevisionNo != 1 {
		t.Fatal("未获完整核准的事项被空模板覆盖")
	}
	// 目录切换版本不会自动继承旧授权。
	f.cat.Version = "v2"
	f.publish(f.cat)
	if len(f.read().Copyable) != 0 {
		t.Fatal("新目录继承旧授权")
	}
}

// TestPolicyManagerIdentity 独立核准不能跨自然人或借用其他账号的资格。
func TestPolicyManagerIdentity(t *testing.T) {
	f := setup(t, "hcm:employee")
	f.cat.Managers[0].UserID++
	f.publish(f.cat)
	if len(f.read().Catalogs) != 0 {
		t.Fatal("借用他人的转授权")
	}
	// 原号已改绑其他人，旧核准不可继续使用。
	f.cat.Managers[0].UserID = f.q.UserID
	f.publish(f.cat)
	f.tx.HcmPersonBinding.Create().SetUserID(int64(f.q.UserID)).SetBoundAt(f.q.At).SetPersonKey("other-person").SetEvidenceRef("test").ExecX(f.ctx)
	if _, err := Read(f.ctx, f.tx, f.q); !errors.Is(err, roles.ErrForbidden) {
		t.Fatal("换绑后沿用核准", err)
	}
}
