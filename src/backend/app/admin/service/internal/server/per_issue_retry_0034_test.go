// 已存草稿发单重放须逐项核对本次业务选择。
package server_test

import (
	"crypto/rand"
	"maps"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0034DraftIntent 同一请求号只允许原稿原安排，原稿覆盖的入参也不能静默替换。
func TestPER0034DraftIntent(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	saved := savedDraft23(t, x)
	in := issueBody23("reg-"+rand.Text(), x.person.Login, x.person.Name, x.day)
	in["terms"].(object)["supervisor"] = x.supervisor
	in["draft"] = object{"sourceKey": "row-a", "sourceVersion": "1", "objectId": "a", "revisionId": saved["revisionId"],
		"revisionNo": saved["revisionNo"], "expectedVersion": saved["version"]}
	in["mode"], in["proxyKind"], in["proxyDetail"] = "PROXY", "OTHER", "合成原因"
	got := x.reader.call(t, issuePath, in, 200)
	// 逐项变更，每次只复用最初的受理号和草稿版本。
	checkDraftMutations34(t, x, in, draftMutations34())
	// 所有异义重试均不得污染原回执。
	require.Equal(t, got, x.reader.call(t, issuePath, in, 200))
}

// draftMutations34 覆盖每个安排、登记选择和代录原因。
func draftMutations34() map[string]object {
	return map[string]object{
		"": {"registration": "reg-" + rand.Text(), "login": "alt-" + rand.Text(), "name": "另一个姓名", "mode": "SELF", "proxyKind": "NO_LOGIN", "proxyDetail": "另一原因"},
		"terms": {"company": "co2", "store": "4002", "position": "post2", "start": "2030-01-01", "employment": "PART_TIME",
			"probationEnd": "2030-03-01", "noProbation": false, "supervisor": "other", "seat": "EXEMPT", "exemptReason": "合成免占", "payGroup": "pay1", "amount": "6500"},
	}
}

// checkDraftMutations34 从同一个受理请求逐字段构造重放，互不影响。
func checkDraftMutations34(t *testing.T, x *formal0037, in object, groups map[string]object) {
	for group, fields := range groups {
		for field, value := range fields {
			t.Run(field, func(t *testing.T) {
				q := maps.Clone(in)
				target := q
				// 嵌套消息独立复制，原请求继续用于相同内容重放。
				if group != "" {
					target = maps.Clone(in[group].(object))
					q[group] = target
				}
				target[field] = value
				// 严格协议中布尔默认值由省略字段表达。
				if value == false {
					delete(target, field)
				}
				require.Equal(t, "PER_CONFLICT", x.reader.call(t, issuePath, q, 409)["reason"])
			})
		}
	}
}
