// 对照 6.12 的独立预期，把真实公司和门店版本叠加在平台授权之后。
package per_test

import (
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
)

// TestPER0012MatrixCells 逐格核有效版。删去正在使用的叶子后，原有平台授权仍在也必须拒绝。
func TestPER0012MatrixCells(t *testing.T) {
	for _, row := range fieldRows12 {
		for _, key := range strings.Fields(row.keys) {
			for index, duty := range []string{"handle", "approvalView", "storeView", "arrivalView", "selfView"} {
				t.Run(key+"/"+duty, func(t *testing.T) {
					v := sample12(duty, key, false)
					if key == "entryResult" && duty == "selfView" {
						v.stage("COMPLETED")
					}
					v.checkMatrix12(t, duty, key, row.cells[index] != '-')
					// 修改资格另查对应动作。
					action := row.editAction12(duty, key, index)
					sample12(action, key, true).checkMatrix12(t, duty, key, row.cells[index] == 'w')
				})
			}
		}
	}
}

// editAction12 对每列选择当前步骤实际允许申请的动作。
func (row fieldRow12) editAction12(duty, key string, index int) string {
	action := []string{row.edit, duty, duty, "arrival", "selfFill"}[index]
	if duty == "selfView" && key == "confirmation" {
		action = "selfConfirm"
	}
	if action == "" {
		action = "arrange"
	}
	return action
}

// checkMatrix12 不依赖当前角色默认值倒推预期。允许的写格改为只看后不能继续改。
func (c fieldCase12) checkMatrix12(t *testing.T, duty, key string, want bool) {
	t.Helper()
	m := per.InitialFieldMatrix()
	c.checkVersion12(t, m, want)
	if len(c.access.UpdateMask) > 0 && want {
		m[duty][key] = "read"
		c.checkVersion12(t, m, false)
	}
	m[duty][key] = "none"
	c.checkVersion12(t, m, false)
}

// checkVersion12 一个拒绝或一份资料缺版就结束本次判定，不与另一职责合并。
func (c fieldCase12) checkVersion12(t *testing.T, m per.FieldMatrix, want bool) {
	t.Helper()
	if c.access.AllowsVersion(c.req, []policy.Grant{c.grant}, m) != want {
		t.Errorf("动作 %s 预期 %v", c.req.Action, want)
	}
}

// TestPER0012MatrixEvidence 原件所属资料、历史工资和实际审批必看条件都要受当前矩阵限制。
func TestPER0012MatrixEvidence(t *testing.T) {
	for _, s := range [][4]string{{"handle", "materials", "handle", "name"}, {"handle", "history.salary", "handle", "salary"},
		{"approve", "name", "approvalView", "identity.photo"}, {"checkCard", "name", "handle", "bank.number"}, {"inspect", "name", "arrivalView", "store"}} {
		t.Run(s[0]+"/"+s[1], func(t *testing.T) {
			c := sample12(s[0], s[1], false)
			m := per.InitialFieldMatrix()
			c.checkVersion12(t, m, true)
			c.checkVersion12(t, nil, false)
			m[s[2]][s[3]] = "none"
			c.checkVersion12(t, m, false)
		})
	}
}
