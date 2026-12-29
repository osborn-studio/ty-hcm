// 浏览器按协议填写默认值和省略默认值必须等价，可选字段仍保留存在性。
package service

import (
	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"google.golang.org/protobuf/proto"
	"testing"
)

// draftExample 原请求与生成的消息都来自测试数据。
type draftExample struct {
	name string        // 用例
	in   proto.Message // 实际服务收到的消息
	raw  string        // HTTP 原文
	ok   bool          // 期望
}

// TestPERPage0005DraftDefaults 覆盖日名册首屏、到岗亲验、嵌套与可选字段。
func TestPERPage0005DraftDefaults(t *testing.T) {
	cases := append(validDefaults(), invalidDefaults()...)
	cases = append(cases, presenceDefaults()...)
	for _, v := range cases {
		t.Run(v.name, func(t *testing.T) {
			require.Equal(t, v.ok, exactDraftBody(v.in, []byte(v.raw)))
		})
	}
}

// validDefaults 非可选的默认值在列表子元素中也允许，真实的可选零值不能被抹掉。
func validDefaults() []draftExample {
	daily := &api.DailyRosterRequest{Tab: "ACTIVE"}
	form := &api.PersonnelExitIssue{Handovers: []*api.ExitHandover{{Completed: proto.Bool(false)}, {Title: "归还"}}}
	return []draftExample{
		{"首屏", daily, `{"tab":"ACTIVE","filters":{},"fields":[],"descending":false,"page":0,"search":""}`, true},
		{"非零", daily, `{"tab":"ACTIVE","size":1}`, false},
		{"亲验", &api.PersonnelArrivalInspect{PersonSeen: true}, `{"personSeen":true,"match":false}`, true},
		{"可选假", form, `{"handovers":[{"title":"","completed":false},{"title":"归还","note":""}]}`, true},
		{"不能省略可选假", form, `{"handovers":[{},{"title":"归还"}]}`, false},
		{"不能补写可选假", &api.ExitHandover{}, `{"completed":false}`, false},
		{"可选空串", &api.PersonnelMoveRequest{Amount: proto.String("")}, `{"amount":""}`, true},
		{"不能补写可选空串", &api.PersonnelMoveRequest{}, `{"amount":""}`, false},
	}
}

// invalidDefaults 未知键、别名、重复、空值、错类型不能作为默认值略过。
func invalidDefaults() []draftExample {
	q := &api.DailyRosterRequest{}
	form := &api.PersonnelExitIssue{Handovers: []*api.ExitHandover{{}}}
	return []draftExample{
		{"未知键", q, `{"extra":false}`, false},
		{"大小写", q, `{"Page":0}`, false},
		{"下划线", q, `{"order_by":""}`, false},
		{"重复", q, `{"page":0,"page":0}`, false},
		{"空值", q, `{"filters":null}`, false},
		// 默认值的 JSON 类型也必须与协议相同。
		{"假数值", q, `{"page":"0"}`, false},
		{"假布尔", q, `{"descending":0}`, false},
		{"假映射", q, `{"filters":[]}`, false},
		{"假列表", q, `{"fields":{}}`, false},
		{"重复子键", form, `{"handovers":[{"title":"","title":""}]}`, false},
		{"空子值", form, `{"handovers":[{"title":null}]}`, false},
		{"未知子键", form, `{"handovers":[{"unknown":""}]}`, false},
	}
}

// presenceDefaults 保留显式可选零、非空集合中的默认元素和空子消息。
func presenceDefaults() []draftExample {
	org := &api.FieldScope{OrgId: proto.Uint32(0)}
	list := &api.DailyRosterRequest{Filters: map[string]string{"store": ""}, Fields: []string{""}}
	form := &api.PersonnelMoveRequest{Target: &api.PersonnelMoveTarget{}}
	return []draftExample{
		{"本人仅声明", &api.MyEntryChange{Truth: true}, `{"truth":true,"mask":[],"values":{}}`, true},
		{"声明映射类型不符", &api.MyEntryChange{Truth: true}, `{"truth":true,"mask":[],"values":[]}`, false},
		{"可选零", org, `{"orgId":0}`, true},
		{"不可省略可选零", org, `{}`, false},
		{"空子消息", form, `{"target":{"company":""}}`, true},
		{"不能省略子消息", form, `{}`, false},
		{"保留集合元素", list, `{"filters":{"store":""},"fields":[""]}`, true},
		{"不能删集合元素", list, `{"filters":{},"fields":[]}`, false},
		{"不能写空元素", list, `{"filters":{"store":null},"fields":[""]}`, false},
	}
}
