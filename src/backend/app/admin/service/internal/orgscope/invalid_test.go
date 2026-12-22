// 企业、时钟、键和版本矛盾时不能默认为可授权对象。
package orgscope

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// TestInvalidInput 读取和收回只接受受控事务上下文。
func TestInvalidInput(t *testing.T) {
	if _, err := Load(t.Context(), nil, Query{}); !errors.Is(err, ErrInvalid) {
		t.Fatal("无效读参数", err)
	}
	if _, err := Close(t.Context(), nil, Change{}); !errors.Is(err, ErrInvalid) {
		t.Fatal("无效写参数", err)
	}
	c := Change{TenantID: 1, At: civil(1)}
	if count, err := Close(t.Context(), &ent.Tx{}, c); err != nil || count != 0 {
		t.Fatal("空变动不应修改授权", err)
	}
	c.IDs = []uint32{0}
	if _, err := Close(t.Context(), &ent.Tx{}, c); !errors.Is(err, ErrInvalid) {
		t.Fatal("允许了空节点", err)
	}
}

// TestVersionMismatch 时间不一致、版本重叠及越界主键均需阻断。
func TestVersionMismatch(t *testing.T) {
	v := sampleView(t, 1, branchRows())
	p := &ent.HcmProvision{RootOrgID: 1, TimeZone: "UTC"}
	rows := branchRows()
	rows[1].EffectiveAt = civil(2)
	if err := v.history(p, civil(1), rows); !errors.Is(err, ErrInvalid) {
		t.Fatal("生效日和时刻矛盾", err)
	}
	rows = branchRows()
	rows[1].OrgID += 1 << 32
	if err := v.history(p, civil(1), rows); !errors.Is(err, ErrInvalid) {
		t.Fatal("越界编号被误认", err)
	}
	// 即使今天尚未发生重叠，预约时段冲突也不能被忽略。
	rows = branchRows()
	late := civil(3)
	rows[1].ValidUntil = &late
	if err := v.history(p, civil(1), rows); !errors.Is(err, ErrInvalid) {
		t.Fatal("版本重叠", err)
	}
	checkLocalZone(t, v, p)
}

// checkLocalZone 本机默认时区不能代替企业时区。
func checkLocalZone(t *testing.T, v *View, p *ent.HcmProvision) {
	t.Helper()
	p.TimeZone = "Local"
	if err := v.history(p, civil(1), branchRows()); !errors.Is(err, ErrInvalid) {
		t.Fatal("隐式服务器时区", err)
	}
}

// TestLegacy 未建版本企业保留独立的旧受控目录，历史启用后本人和工资组仍由原来源核准。
func TestLegacy(t *testing.T) {
	var old *View
	cat := scopecatalog.Catalog{Version: "legacy"}
	if old.Catalog(cat).Version != cat.Version {
		t.Fatal("旧目录被覆盖")
	}
	v := sampleView(t, 1, branchRows())
	if _, ok := v.Until(&ent.HcmMemberScope{TenantID: 1, ScopeKind: "SELF"}, civil(1), civil(6)); !ok {
		t.Fatal("本人范围不参与组织变动")
	}
	end, ok := v.End("1", scopecatalog.Object{Kind: "PAY_GROUP"}, civil(6))
	if !ok || !end.Equal(civil(6)) {
		t.Fatal("工资组被误收回")
	}
	if sameDay(map[string]time.Time{}, "2026-02-30", "UTC", civil(1)) {
		t.Fatal("无效日历日期")
	}
}
