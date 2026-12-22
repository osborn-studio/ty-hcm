// 真实访问和单用户模拟使用同一组受控用例、有效行和授权判定。
package accesscase

import (
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// example 只允许东店白班工资尾号以及独立导出用途，测试原值、编辑和其他流程不得混入。
func example() (Case, Input) {
	c := Case{TenantID: 1, BookID: 3, ID: "case-1", Title: "工资核对", Day: "2027-04-10", State: "ready", Maker: "staff-1", Subject: "staff-3", ItemID: "finance.review", ObjectID: "east",
		Flow: "review", Node: "finance", Fields: map[string][]string{"wage": {"masked"}}}
	p := &scopecatalog.Profile{Fields: map[string][]string{"wage": {"masked", "export"}}, States: []string{"ready"}, Flow: "review", Node: "finance"}
	east := scopecatalog.Object{ID: "east", Kind: "STORE", Name: "甲店", Key: "11", Group: "day"}
	item := scopecatalog.Item{ID: c.ItemID, Name: c.Title, Resource: "pay", Action: "review", Objects: []scopecatalog.Object{east}, Profile: p}
	at := time.Date(2027, 4, 15, 18, 30, 0, 0, time.UTC)
	row := scopeproof.Row{BookID: 3, RoleID: 4, GrantID: 41, RoleName: "合成财务", ItemID: item.ID, ObjectID: east.ID, Key: east.Key, Kind: east.Kind, Group: east.Group,
		First: "2027-04-01", Last: "2027-04-10", Until: at.Add(time.Hour)}
	cat := scopecatalog.Catalog{TenantID: 1, BookID: "3", Version: "v1", Items: []scopecatalog.Item{item}}
	return c, Input{Catalog: cat, Rows: []scopeproof.Row{row}, Person: "staff-2", MemberID: 7, At: at}
}

// TestSource 一份完整授权通过，个人直接授权独立呈现，拒绝优先且不泄露原始身份。
func TestSource(t *testing.T) {
	c, in := example()
	out := c.Decide(in)
	if !out.Allowed || out.Reason != policy.ReasonAllowed || out.Origin.GetSource() != "ROLE" || out.Origin.SourceId != 4 {
		t.Fatal("角色来源丢失", out)
	}
	in.Rows[0].RoleID, in.Rows[0].GrantID, in.Rows[0].DirectID = 0, 0, 18
	out = c.Decide(in)
	if !out.Allowed || out.Origin.GetSource() != "DIRECT" || out.Origin.SourceId != 18 {
		t.Fatal("直授来源丢失", out)
	}
	in.Denied = true
	out = c.Decide(in)
	if out.Allowed || out.Reason != policy.ReasonExplicitDeny || out.Origin != nil {
		t.Fatal("独立拒绝未生效", out)
	}
}

// TestNoJoin 每一份授权都必须独立满足账套、完整对象、时间和条件。
func TestNoJoin(t *testing.T) {
	c, in := example()
	a, b := in.Rows[0], in.Rows[0]
	a.Group, b.ItemID = "night", "pay.trial"
	in.Rows = []scopeproof.Row{a, b}
	if c.Decide(in).Allowed {
		t.Fatal("拆分动作与范围拼接通过")
	}
	a.Group, a.BookID = "day", 4
	b.ItemID, b.Until = c.ItemID, in.At
	in.Rows = []scopeproof.Row{a, b}
	if c.Decide(in).Allowed {
		t.Fatal("跨账套或时刻已到期仍允许")
	}
	_, in = example()
	in.Rows[0].First = "2027-04-11"
	if c.Decide(in).Allowed {
		t.Fatal("未到业务日仍允许")
	}
}

// TestFields 多用途必须来自同一个完整事项，不得把核对当下载或把掩码当原值。
func TestFields(t *testing.T) {
	c, in := example()
	for _, uses := range [][]string{{"raw"}, {"write"}, {"masked", "read"}, {"export", "raw"}, {"calculate"}, {"aggregate"}} {
		c.Fields["wage"] = slices.Clone(uses)
		if c.Decide(in).Allowed {
			t.Fatal("未核准字段用途", uses)
		}
	}
	c.Fields["wage"] = []string{"masked", "export"}
	if !c.Decide(in).Allowed {
		t.Fatal("完整的多用途被拒绝")
	}
	checkFileAction(t, c, in)
}

// checkFileAction 核对动作不可借用下载字段。
func checkFileAction(t *testing.T, c Case, in Input) {
	t.Helper()
	c.Filename = "payslip.txt"
	if c.Decide(in).Allowed {
		t.Fatal("核对直接下载")
	}
	c.ItemID, in.Catalog.Items[0].ID, in.Rows[0].ItemID = "export.download", "export.download", "export.download"
	if c.Decide(in).Allowed {
		t.Fatal("未批准的动作仅凭名称获得下载权")
	}
	in.Catalog.Items[0].Action = "download"
	if !c.Decide(in).Allowed {
		t.Fatal("缺失已批准的下载")
	}
}

// TestFlow 禁止自审，提交、复核、批准、状态和节点均需精确对应。
func TestFlow(t *testing.T) {
	c, in := example()
	c.Maker = in.Person
	if out := c.Decide(in); out.Allowed || out.Reason != policy.ReasonSelfReview {
		t.Fatal("经办人自审", out)
	}
	c.Maker = "other"
	for _, flow := range []string{"submit", "approve", "confirm", "return", "withdraw"} {
		c.Flow = flow
		if c.Decide(in).Allowed {
			t.Fatal("不同流程动作拼接", flow)
		}
	}
	c.Flow, c.Node = "review", "owner"
	if c.Decide(in).Allowed {
		t.Fatal("节点不符")
	}
	c.Node, c.State = "finance", "paid"
	if c.Decide(in).Allowed {
		t.Fatal("状态不符")
	}
}

// TestIdentity 本人按业务实际归属核对，不得把经办人视为目标人员。
func TestIdentity(t *testing.T) {
	c, in := example()
	obj := &in.Catalog.Items[0].Objects[0]
	r := &in.Rows[0]
	obj.Kind, r.Kind, obj.Key, r.Key = "SELF", "SELF", "SELF", "SELF"
	if c.Decide(in).Allowed {
		t.Fatal("归属其他人却可见")
	}
	c.Subject = in.Person
	if !c.Decide(in).Allowed {
		t.Fatal("本人访问被拒绝")
	}
	obj.Kind, r.Kind, obj.Key, r.Key = "PERSON", "PERSON", "staff-3", "staff-3"
	if c.Decide(in).Allowed {
		t.Fatal("指定对象与实际归属不匹配")
	}
	c.Subject = "staff-3"
	if !c.Decide(in).Allowed {
		t.Fatal("指定人员不可见")
	}
}
