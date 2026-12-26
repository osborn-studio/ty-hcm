// 判定单家公司资料权限负责人的变更资格，不读取账号或授予员工资料访问权。
package directory

import (
	"strings"
	"unicode/utf8"
)

// stewardChange 由调用方核实公司范围、有效绑定和别名归属后提供整组自然人键。
type stewardChange struct {
	before  []string // 变更前的有效负责人
	after   []string // 本次变更后仍有效的完整名单
	actor   string   // 主动操作人的自然人键
	admin   bool     // 已核实本公司系统管理员资格
	reason  string   // 主动指定或撤销的原因
	passive bool     // 仅供可信离职或停用事实使用，不能取自用户请求
}

// stewardDecision 仅说明负责人资格，拒绝时不发布替代名单。
type stewardDecision struct {
	accepted    bool            // 本次变更是否满足资格条件
	editors     map[string]bool // 可参与设置修改的自然人，仍须另验业务授权
	needsBackup bool            // 是否需要提醒系统管理员补足人选
	retainOnly  bool            // 无人可改时只沿用原设置
}

// decideStewardChange 先核对变更资格，再区分剩一人可改和零人只沿用。
func decideStewardChange(c stewardChange) stewardDecision {
	// 两份名单均按自然人去重，身份有疑义时整组拒绝。
	before, after := stewardKeys(c.before), stewardKeys(c.after)
	// 无效名单不能当作全部被动失权。
	if before == nil || after == nil || !c.permitted(before, after) {
		return stewardDecision{}
	}
	// 缺位只触发补人提示，最后一位失权才冻结修改。
	return stewardDecision{
		accepted: true, editors: after,
		needsBackup: len(after) < 2, retainOnly: len(after) == 0,
	}
}

// stewardKeys 保留合法的空集合，用空引用表示名单含无效身份。
func stewardKeys(keys []string) map[string]bool {
	// 建立独立集合，不修改调用方的名单。
	set := make(map[string]bool, len(keys))
	for _, key := range keys {
		// 拒绝不规范的键，避免用空白或截断值绕过同人判断。
		if !matchKey(key) {
			return nil
		}
		// 多个账号只占一个自然人名额。
		set[key] = true
	}
	return set
}

// permitted 区分可信失权事件和管理员主动整组变更。
func (c stewardChange) permitted(before, after map[string]bool) bool {
	// 被动失权只能保留原有负责人，不能借减员新增或替换人选。
	if c.passive {
		// 逐人核对原资格，不能只比较两次人数。
		for key := range after {
			// 新增人选必须经过主动指定。
			if !before[key] {
				return false
			}
		}
		return true
	}
	// 管理员不能新增自己，主动撤销或首次指定均须保留至少两人。
	return c.admin && matchKey(c.actor) && (!after[c.actor] || before[c.actor]) &&
		len(after) >= 2 && utf8.ValidString(c.reason) && orgText(strings.TrimSpace(c.reason))
}
