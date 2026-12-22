package accesscase

import (
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"testing"
)

// TestCutoverMaskedFields 同一核准业务允许备注写入及卡号尾号展示，不能提交卡号或请求原值排序。
func TestCutoverMaskedFields(t *testing.T) {
	c, in := sampleOperation(t, "edit", "masked")
	p := in.Catalog.Items[0].Profile
	p.Fields = map[string][]string{"note": {"write"}, "card": {"masked"}}
	c.Fields = map[string][]string{"note": {"write"}, "card": {"masked"}}
	if !c.Decide(in).Allowed {
		t.Fatal("已核准的备注和尾号组合应允许")
	}
	for _, use := range []string{"write", "raw", "original", "sort", "export"} {
		c.Fields["card"] = []string{use}
		if c.Decide(in).Allowed {
			t.Fatal("尾号查看权限不能用于", use)
		}
	}
}

// TestCutoverBusinessSeparation 同一目录暴露多种事项，成员仅获一份完整授权，不能通过切换对象办理其他业务。
func TestCutoverBusinessSeparation(t *testing.T) {
	c, in := sampleOperation(t, "read", "read")
	var items []scopecatalog.Item
	for _, name := range []string{"recruit", "archive", "report", "payroll", "payment"} {
		item := in.Catalog.Items[0]
		item.Resource, item.ID = name, name+".read"
		if name == "payment" {
			item.ID, item.Action = "payment.execute", "execute"
		}
		items = append(items, item)
	}
	in.Catalog.Items = items
	for _, item := range items[:3] {
		in.Rows[0].ItemID = item.ID
		in.Rows[0].RoleName = "HR 专员"
		if item.Resource == "report" {
			in.Rows[0].DirectID, in.Rows[0].RoleID, in.Rows[0].GrantID = 72, 0, 0
		}
		checkSeparateAccess(t, c, in)
	}
}

// checkSeparateAccess 逐项验证独立准入、企业隔离、工资组隔离与导出限制。
func checkSeparateAccess(t *testing.T, c Case, in Input) {
	t.Helper()
	for _, item := range in.Catalog.Items {
		c.ItemID = item.ID
		if c.Decide(in).Allowed != (item.ID == in.Rows[0].ItemID) {
			t.Fatal("不同事项相互借权", item.ID)
		}
	}
	c.ItemID = in.Rows[0].ItemID
	checkEnterpriseAndExport(t, c, in)
}

// checkEnterpriseAndExport 以已核准的来源为基准，分别改动租户、工资组和用途。
func checkEnterpriseAndExport(t *testing.T, c Case, in Input) {
	t.Helper()
	c.TenantID++
	if c.Decide(in).Allowed {
		t.Fatal("相同角色名称跨客户借权")
	}
	c.TenantID--
	in.Rows[0].Group = "other"
	if c.Decide(in).Allowed {
		t.Fatal("跨工资组读取")
	}
	in.Rows[0].Group = "day"
	c.Fields["wage"] = []string{"export"}
	if c.Decide(in).Allowed {
		t.Fatal("核对推导下载")
	}
	c.Fields["wage"] = []string{"read"}
}
