// 核准文件和企业变更分别部署，确认后落库前也需要重查外部版本。
package rolepolicy

import (
	"errors"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
)

// TestPolicyApprovalChanged 已核准目录被替换后，即使申请的对象标识未改变，也禁止使用旧快照提交。
func TestPolicyApprovalChanged(t *testing.T) {
	f := setup(t, "hcm:employee")
	f.q.ExpectedFingerprint = f.read().Fingerprint
	f.cat.Items[0].Objects[0].Key = "another-store"
	f.publish(f.cat)
	if err := Apply(f.ctx, f.tx, f.q, f.rules); !errors.Is(err, roles.ErrConflict) || f.tx.HcmGrant.Query().CountX(f.ctx) != 1 {
		t.Fatal("批准变化后仍沿用旧确认", err)
	}
}

// TestPolicyArchive 归档角色可以回看原业务模板，禁止复制或继续提交。
func TestPolicyArchive(t *testing.T) {
	f := setup(t, "hcm:hr")
	r := f.tx.Role.Create().SetTenantID(f.q.TenantID).SetType("TENANT").SetName("门店主管").SetCode("shop").SetStatus("OFF").SaveX(f.ctx)
	f.q.RoleID = r.ID
	f.tx.HcmRoleProfile.Create().SetID(int64(r.ID)).SetTenantID(int64(f.q.TenantID)).SetKind("CUSTOM").
		SetNameKey("门店主管").SetState("DRAFT").ExecX(f.ctx)
	f.apply(f.rules)
	// 归档后只允许回看。
	f.tx.HcmRoleProfile.UpdateOneID(int64(r.ID)).SetState("ARCHIVED").SetArchivedAt(f.q.At).ExecX(f.ctx)
	v := f.read()
	if len(v.Current) != 2 || len(v.Copyable) != 0 {
		t.Fatal("归档视图丢失历史或允许复制")
	}
	if err := Apply(f.ctx, f.tx, f.q, nil); !errors.Is(err, roles.ErrForbidden) {
		t.Fatal("归档仍可发布", err)
	}
}
