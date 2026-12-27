// 用同一公司的合成自然人键核对负责人变更，不接入账号或资料权限存储。
package directory

import (
	"reflect"
	"strings"
	"testing"
)

// stewardScenario 同时核对变更结果、有效人选以及缺位后的处置。
type stewardScenario struct {
	name   string          // 业务情景
	change stewardChange   // 变更前后的有效名单与变更来源
	want   stewardDecision // 预期资格，拒绝时不发布新名单
}

// TestPER0013StewardEligibility 核对主动整组变更和被动失权的不同门槛。
func TestPER0013StewardEligibility(t *testing.T) {
	// 按变更来源逐项运行，保留每项的独立结果。
	cases := append(stewardAppointments(), stewardRestrictions()...)
	for _, tc := range append(cases, stewardDepartures()...) {
		// 同时比对名单键，防止仅按人数放过替换、失权人或管理员。
		t.Run(tc.name, func(t *testing.T) {
			got := decideStewardChange(tc.change)
			// 被拒、无人可改和仍有人可改须能明确区分。
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("负责人资格得到 %+v，期望 %+v", got, tc.want)
			}
		})
	}
}

// stewardRequest 构造系统管理员有原因的整组指定或撤销。
func stewardRequest(before, after []string) stewardChange {
	// 同一自然人的多个账号已归并为同一个键。
	return stewardChange{before: before, after: after, actor: "admin", admin: true, reason: "人员交接"}
}

// stewardAppointments 覆盖首次指定、主动撤销和缺位后补足。
func stewardAppointments() []stewardScenario {
	// 区分账号数和有效自然人数。
	pair, triple := []string{"a", "b"}, []string{"a", "b", "c"}
	two := stewardDecision{accepted: true, editors: map[string]bool{"a": true, "b": true}}
	boundary := stewardRequest(nil, pair)
	boundary.reason = " " + strings.Repeat("交", 500) + "　"
	// 主动变更以最终整组去重后的人数为准。
	return []stewardScenario{
		{"首次整组指定", stewardRequest(nil, pair), two},
		{"原因去空白后五百字", boundary, two},
		{"同人多账号只计一次", stewardRequest(nil, []string{"a", "b", "a"}), two},
		{"仅一人", stewardRequest(nil, []string{"a"}), stewardDecision{}},
		{"同人无法凑足两人", stewardRequest(nil, []string{"a", "a"}), stewardDecision{}},
		// 主动撤销不能沿用被动失权的例外。
		{"撤后仍有两人", stewardRequest(triple, pair), two},
		{"主动撤至一人", stewardRequest(pair, []string{"a"}), stewardDecision{}},
		{"主动撤空", stewardRequest(pair, nil), stewardDecision{}},
		{"缺位后补足", stewardRequest([]string{"a"}, pair), two},
	}
}

// stewardRestrictions 每次只改变一个资格条件，其他条件保持满足。
func stewardRestrictions() []stewardScenario {
	// 复制整组申请以分别覆盖身份与原因，保持候选人数充足。
	base := stewardRequest(nil, []string{"a", "b"})
	ordinary, self, missing, blank, long := base, base, base, base, base
	ordinary.admin, self.actor, missing.actor = false, "b", ""
	blank.reason, long.reason = "　 ", strings.Repeat("交", 501)
	// 除去本人仍有两位时也不能夹带自任。
	return []stewardScenario{
		{"仅普通身份", ordinary, stewardDecision{}},
		{"管理员换账号自任", self, stewardDecision{}},
		{"整组夹带自任", stewardRequest(nil, []string{"a", "b", "admin"}), stewardDecision{}},
		{"缺操作者自然人键", missing, stewardDecision{}},
		// 无效键不得静默忽略，原因按去空白后的字数校验。
		{"候选人键空白", stewardRequest(nil, []string{"a", "b", " "}), stewardDecision{}},
		{"缺原因", blank, stewardDecision{}},
		{"原因超过五百字", long, stewardDecision{}},
	}
}

// stewardDepartures 被动失权只允许减员，不能借此绕过指定资格。
func stewardDepartures() []stewardScenario {
	// 同人重复时只向实际留下的人保留修改资格。
	pair := []string{"a", "b"}
	one := stewardDecision{accepted: true, editors: map[string]bool{"b": true}, needsBackup: true}
	none := stewardDecision{accepted: true, editors: map[string]bool{}, needsBackup: true, retainOnly: true}
	// 缺位提醒与可否修改原设置分别断言。
	return []stewardScenario{
		{"被动剩一人仍可改", stewardChange{before: pair, after: []string{"b", "b"}, passive: true}, one},
		{"全部停用只沿用", stewardChange{before: pair, passive: true}, none},
		{"被动失权不可换人", stewardChange{before: pair, after: []string{"c"}, passive: true}, stewardDecision{}},
		{"不能借被动失权首次指定", stewardChange{after: pair, passive: true}, stewardDecision{}},
	}
}
