// 验证错误分类和失败时调用方的完整回滚能力。
package scopelimit

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/app/admin/service/internal/roles"
)

// reject 在事务内触发拒绝后由外层回滚，避免将错误操作提交。
func (f fixture) reject(in Input, want error) {
	f.t.Helper()
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	_, result := Apply(f.ctx, tx, in)
	if err = tx.Rollback(); err != nil {
		f.t.Fatal(err)
	}
	if !errors.Is(result, want) {
		f.t.Fatalf("错误类别不符，返回 %v", result)
	}
}

// TestScopeValidation 错误输入必须返回明确的业务错误。
func TestScopeValidation(t *testing.T) {
	f := setup(t)
	bad := f.in
	bad.Until = bad.At
	f.reject(bad, roles.ErrInvalid)
	bad = f.in
	bad.RoleID = 1 << 32
	f.reject(bad, roles.ErrInvalid)
	bad = f.in
	bad.Reason = " "
	f.reject(bad, roles.ErrInvalid)
	if f.db.HcmGrant.Query().ExistX(f.ctx) {
		t.Fatal("错误输入仍有残留")
	}
}

// TestScopeBadObject 缺少核准来源、含平台管理范围和重复选择均拒绝。
func TestScopeBadObject(t *testing.T) {
	f := setup(t)
	bad := f.in
	bad.Objects = []Object{{Kind: "STORE", Key: "东"}}
	f.reject(bad, roles.ErrInvalid)
	bad.Objects = []Object{{Kind: "BOOK", Key: "2", Source: "v1"}}
	f.reject(bad, roles.ErrInvalid)
	bad.Objects = []Object{f.in.Objects[0], f.in.Objects[0]}
	f.reject(bad, roles.ErrInvalid)
}

// TestScopeCorrupt 数据损坏时不能静默略过未识别限制。
func TestScopeCorrupt(t *testing.T) {
	for _, v := range []string{`null`, `[] []`, `[{"kind":"STORE","key":"s1","source":"v1","extra":"限制"}]`, `[{"key":"s1"}]`} {
		if _, err := Decode(&ent.HcmGrant{Ceiling: []byte(v)}); !errors.Is(err, roles.ErrConflict) {
			t.Errorf("未拒绝损坏上限 %s", v)
		}
	}
}

// TestScopeDenyRollback 在撤下旧修订后遭遇拒绝投影时全部回滚。
func TestScopeDenyRollback(t *testing.T) {
	f := setup(t)
	old := f.apply(f.in)
	row := f.scope(old, f.assignment(1), f.in.Objects[0], old.ValidFrom)
	f.db.RolePermission.Update().SetEffect(rolepermission.EffectDeny).ExecX(f.ctx)
	// 不得通过新分配覆盖企业已有的显式拒绝。
	next := f.in
	next.At = next.At.Add(time.Hour)
	next.Objects = next.Objects[1:]
	f.reject(next, roles.ErrConflict)
	f.unchanged(row)
	if f.db.HcmGrant.Query().OnlyX(f.ctx).RevokedAt != nil {
		t.Fatal("失败回滚后旧授权已撤销")
	}
	if *f.db.RolePermission.Query().OnlyX(f.ctx).Effect != rolepermission.EffectDeny {
		t.Fatal("既有拒绝被覆盖")
	}
}

// TestScopeWrongTarget 未来修订和其他用途不能由本次即时变更接管。
func TestScopeWrongTarget(t *testing.T) {
	f := setup(t)
	g := f.apply(f.in)
	bad := f.in
	bad.At = bad.At.Add(-time.Hour)
	f.reject(bad, roles.ErrConflict)
	// 旧行被更改为拒绝后，写入必须拒绝。
	f.db.HcmGrant.UpdateOne(g).SetEffect("DENY").ExecX(f.ctx)
	f.reject(f.in, roles.ErrConflict)
	if f.db.HcmGrant.Query().OnlyX(f.ctx).RevokedAt != nil {
		t.Fatal("覆盖了企业已有拒绝")
	}
}

// TestScopeNilInput 事务与原始事实均不可缺失。
func TestScopeNilInput(t *testing.T) {
	if _, err := Apply(t.Context(), nil, Input{}); !errors.Is(err, roles.ErrInvalid) {
		t.Fatal("缺失事务仍可写入")
	}
	if _, err := Decode(nil); !errors.Is(err, roles.ErrConflict) {
		t.Fatal("缺失原始授权仍能读取")
	}
}
