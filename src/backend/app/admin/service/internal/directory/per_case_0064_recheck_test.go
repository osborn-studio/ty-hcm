// 对已受理的名册复查状态码。只有仍获权的原对象可以报告版本变化。
package directory

import (
	"errors"
	"slices"
	"testing"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0064Changed 同一工作、同一权限内的原文变动要求重新导出，不按撤权处理。
func TestPER0064Changed(t *testing.T) {
	x, f, file := generatedTrial(t)

	// 变更一个已选字段，查询仍命中原行，旧文件不可取。
	x.grant.Basis.Works[0].Fields["staffNo"] = "9900"
	if got, e := f.Generate(x.now, x.check); !errors.Is(e, roles.ErrConflict) || got != nil {
		t.Errorf("变更后生成 %v", e)
	}
	if raw, e := file.Download(x.now, x.check); !errors.Is(e, roles.ErrConflict) || len(raw) != 0 {
		t.Errorf("变更后下载 %v", e)
	}
	// 后一人失权优先，不能据错误差异推断第一人的资料变化。
	delete(x.grant.Basis.Works[1].Fields, "phone")
	if raw, e := file.Download(x.now, x.check); !errors.Is(e, roles.ErrForbidden) || len(raw) != 0 {
		t.Fatal("混合撤权泄露变更", e)
	}
}

// generatedTrial 在权限和资料未改变时完整生成原件。
func generatedTrial(t *testing.T) (*exportTrial, *FrozenRoster, *DailyFile) {
	t.Helper()
	x := trialExport(t)
	f, e := x.request.Freeze(x.now, x.check)
	if e != nil {
		t.Fatal("冻结", e)
	}
	file, e := f.Generate(x.now, x.check)
	if e != nil {
		t.Fatal("生成", e)
	}
	return x, f, file
}

// TestPER0064OriginalGone 行消失或同值换工作都不能借错误类型探知资料变化。
func TestPER0064OriginalGone(t *testing.T) {
	x := trialExport(t)
	f, e := x.request.Freeze(x.now, x.check)
	if e != nil {
		t.Fatal(e)
	}
	x.grant.Basis.Works[0].Job = "另一工作"
	if got, e := f.Generate(x.now, x.check); !errors.Is(e, roles.ErrForbidden) || got != nil {
		t.Fatal("换工作仍生成", e)
	}
	// 原集合少一人时整份不交付。
	x.grant.Basis.Works = x.grant.Basis.Works[1:]
	if got, e := f.Generate(x.now, x.check); !errors.Is(e, roles.ErrForbidden) || got != nil {
		t.Fatal("缺行仍生成", e)
	}
}

// TestPER0064LegacyField 选择白名单列通过后，仍须走每行的独立字段授权。
func TestPER0064LegacyField(t *testing.T) {
	plan, e := rosterExportSelection([]string{"staffNo", "department"})
	if e != nil {
		t.Fatal("合法列被先行拦截", e)
	}
	line := rosterLine{output: &api.PersonnelRosterItem{StaffNo: "0007", Department: "合成部门"}}
	line.permit.Fields = map[string][]string{"staffNo": {"read"}}
	if got, e := rosterExportRow(&line, plan); !errors.Is(e, roles.ErrForbidden) || got.cells != nil || got.mark != "" {
		t.Fatal("仅有工号权仍能导出部门", e)
	}
	// 对照组只补齐原授权中的部门读取，保持请求和人员行不变。
	line.permit.Fields["department"] = []string{"read"}
	row, e := rosterExportRow(&line, plan)
	if e != nil || !slices.Equal(row.cells, []string{"0007", "合成部门"}) || row.mark == "" {
		t.Fatal("补齐字段后仍受拒", e)
	}
}
