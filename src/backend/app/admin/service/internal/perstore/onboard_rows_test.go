// 入职事务行的无数据库用例：参数必须在触库前拒绝，失败回执不得泄露部分主键。
package perstore

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/roles"
)

// onboardRowsCase 描述一项合成入职行改动。
type onboardRowsCase struct {
	name   string             // 场景名称
	change func(*OnboardRows) // 对合法合成行的改动
	valid  bool               // 是否应通过触库前校验
}

// validOnboardRows 返回字段完整的合成入职行，工号刻意保留前导零。
func validOnboardRows() OnboardRows {
	return OnboardRows{
		Tenant: 1, Book: 2, Revision: 3, PersonID: 4, EventID: 5, OrgID: 6,
		Day: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), Company: "COMPANY",
		Relation: "EMPLOYEE", Proof: "PROOF", Status: "PROBATION", StaffNo: "0007",
		EmploymentNo: "EMPLOYMENT-1", Segment: "SEGMENT-1", Worksite: "SITE-1", Zone: "Asia/Shanghai",
		Position: "POSITION-1", Share: "SHARE-1", FTE: "1.0", Quota: "QUOTA-1", Occupancy: "OCCUPANCY-1",
		PayGroup: "PAY-GROUP-1", Payor: "PAYOR-1", Currency: "CNY",
	}
}

// checkOnboardRowsReceipt 核对失败回执始终为两个零主键，并检查参数是否被接受。
func checkOnboardRowsReceipt(t *testing.T, tc onboardRowsCase) {
	t.Helper()
	row := validOnboardRows()
	tc.change(&row)
	employment, segment, err := row.Insert(context.Background(), nil)
	// 没有事务时合法行只能得到缺事务错误，非法行必须在触库前以参数错误拒绝。
	if tc.valid && !errors.Is(err, ErrOnboardTransaction) {
		t.Fatalf("合法行缺少事务时应返回 %v，实际 %v", ErrOnboardTransaction, err)
	}
	if !tc.valid && !errors.Is(err, roles.ErrInvalid) {
		t.Fatalf("非法行应返回 %v，实际 %v", roles.ErrInvalid, err)
	}
	if employment != 0 || segment != 0 {
		t.Fatalf("失败回执必须为 (0,0)，实际 (%d,%d)", employment, segment)
	}
}

// TestPEROnboardRowsParameters 覆盖标识、日期、必填键、FTE 和币种的触库前校验。
func TestPEROnboardRowsParameters(t *testing.T) {
	cases := append(onboardIdentityCases(), onboardAssignmentCases()...)
	cases = append(cases, onboardQuantityCases()...)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { checkOnboardRowsReceipt(t, tc) })
	}
}

// onboardIdentityCases 标识范围和办理主体。
func onboardIdentityCases() []onboardRowsCase {
	return []onboardRowsCase{
		{name: "合法行", change: func(*OnboardRows) {}, valid: true},
		{name: "企业为零", change: func(r *OnboardRows) { r.Tenant = 0 }},
		{name: "账套为负", change: func(r *OnboardRows) { r.Book = -1 }},
		{name: "修订为零", change: func(r *OnboardRows) { r.Revision = 0 }},
		{name: "人员为零", change: func(r *OnboardRows) { r.PersonID = 0 }},
		{name: "事件为零", change: func(r *OnboardRows) { r.EventID = 0 }},
		{name: "组织为零", change: func(r *OnboardRows) { r.OrgID = 0 }},
		{name: "组织超出平台范围", change: func(r *OnboardRows) { r.OrgID = 1 << 32 }},
		{name: "日期为零", change: func(r *OnboardRows) { r.Day = time.Time{} }},
	}
}

// onboardAssignmentCases 核准关系和首个岗位。
func onboardAssignmentCases() []onboardRowsCase {
	return []onboardRowsCase{
		{name: "公司为空", change: func(r *OnboardRows) { r.Company = "" }},
		{name: "关系含首尾空白", change: func(r *OnboardRows) { r.Relation = " EMPLOYEE " }},
		{name: "依据为空", change: func(r *OnboardRows) { r.Proof = "" }},
		{name: "工号长度越界", change: func(r *OnboardRows) { r.StaffNo = strings.Repeat("L", 65) }},
		{name: "工号误用指数", change: func(r *OnboardRows) { r.StaffNo = "1E10" }},
		{name: "工号为空", change: func(r *OnboardRows) { r.StaffNo = "" }},
		{name: "雇佣号为空", change: func(r *OnboardRows) { r.EmploymentNo = "" }},
		// 核准首职必须同时指定岗位和工作地。
		{name: "段号为空", change: func(r *OnboardRows) { r.Segment = "" }},
		{name: "工作地为空", change: func(r *OnboardRows) { r.Worksite = "" }},
		{name: "时区为空", change: func(r *OnboardRows) { r.Zone = "" }},
		{name: "岗位为空", change: func(r *OnboardRows) { r.Position = "" }},
	}
}

// onboardQuantityCases 核准占用和金额单位。
func onboardQuantityCases() []onboardRowsCase {
	return []onboardRowsCase{
		{name: "份额为空", change: func(r *OnboardRows) { r.Share = "" }},
		{name: "名额为空", change: func(r *OnboardRows) { r.Quota = "" }},
		{name: "占用为空", change: func(r *OnboardRows) { r.Occupancy = "" }},
		{name: "工资组为空", change: func(r *OnboardRows) { r.PayGroup = "" }},
		{name: "发薪主体为空", change: func(r *OnboardRows) { r.Payor = "" }},
		{name: "FTE为空", change: func(r *OnboardRows) { r.FTE = "" }},
		{name: "FTE为指数", change: func(r *OnboardRows) { r.FTE = "1E0" }},
		// 十进制范围和精度须与数据库约束一致。
		{name: "FTE为负数", change: func(r *OnboardRows) { r.FTE = "-1" }},
		{name: "FTE精度超限", change: func(r *OnboardRows) { r.FTE = "0.000000001" }},
		{name: "FTE有效零值", change: func(r *OnboardRows) { r.FTE = "0" }, valid: true},
		{name: "币种小写", change: func(r *OnboardRows) { r.Currency = "cny" }},
		{name: "币种长度错误", change: func(r *OnboardRows) { r.Currency = "CN" }},
		{name: "键过长", change: func(r *OnboardRows) { r.Position = strings.Repeat("P", 65) }},
	}

}

// TestPEROnboardRowsStatus 只接受首个试用或正式状态，拒绝近似值和未知枚举。
func TestPEROnboardRowsStatus(t *testing.T) {
	for _, tc := range []onboardRowsCase{
		{name: "试用", change: func(r *OnboardRows) { r.Status = "PROBATION" }, valid: true},
		{name: "正式", change: func(r *OnboardRows) { r.Status = "REGULAR" }, valid: true},
		{name: "空状态", change: func(r *OnboardRows) { r.Status = "" }},
		{name: "小写状态", change: func(r *OnboardRows) { r.Status = "regular" }},
		{name: "人员档案状态不可替代任职状态", change: func(r *OnboardRows) { r.Status = "ACTIVE" }},
		{name: "带空白状态", change: func(r *OnboardRows) { r.Status = " REGULAR" }},
	} {
		t.Run(tc.name, func(t *testing.T) { checkOnboardRowsReceipt(t, tc) })
	}
}

// TestPEROnboardRowsStaffLeadingZero 前导零工号是原文编号，校验不得数值化、去零或补空白。
func TestPEROnboardRowsStaffLeadingZero(t *testing.T) {
	for _, staffNo := range []string{"0007", "0", "000000", "0012300"} {
		t.Run(staffNo, func(t *testing.T) {
			checkOnboardRowsReceipt(t, onboardRowsCase{change: func(r *OnboardRows) { r.StaffNo = staffNo }, valid: true})
		})
	}
}

// TestPEROnboardRowsFailureReceipt 无事务和非法参数均不得返回已写雇佣或段的部分成功回执。
func TestPEROnboardRowsFailureReceipt(t *testing.T) {
	checkOnboardRowsReceipt(t, onboardRowsCase{name: "合法但无事务", change: func(*OnboardRows) {}, valid: true})
	checkOnboardRowsReceipt(t, onboardRowsCase{name: "非法且无事务", change: func(r *OnboardRows) { r.EventID = 0 }})
}
