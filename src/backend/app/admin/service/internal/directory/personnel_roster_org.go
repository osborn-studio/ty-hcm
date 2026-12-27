// 历史授权只按查询期间的组织父链与已启用账套的实际核算期间核对。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmprovision"
	"time"
	// 组织历史路径与有效期。
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"go-wind-admin/app/admin/service/internal/per"
)

// organization 全企业组织版本在一批内重建，不能以当前路径替代。
func (x *rosterSession) organization() error {
	tenant := x.access.q.Tenant
	p, err := x.Tx.HcmProvision.Query().Where(hcmprovision.TenantID(tenant), hcmprovision.State("ACTIVE")).Only(x.ctx)
	if err != nil {
		return err
	}
	rows, err := x.Tx.HcmOrgVersion.Query().Where(hcmorgversion.TenantID(tenant)).Order(ent.Asc(hcmorgversion.FieldID)).All(x.ctx)
	if err != nil {
		return err
	}
	x.org = per.OrgPlan{Tenant: x.Actor.TenantID, Root: uint32(p.RootOrgID), Zone: p.TimeZone}
	for _, row := range rows {
		x.org.Nodes = append(x.org.Nodes, orgactivation.Node(row))
	}
	// 树断链、停用和账套重叠不可伪装为正常空集。
	x.sources = append(x.sources, orgDigest(x.org))
	return orgperiod.Validate(x.org.Nodes, x.org.Root)
}

// books 汇总仅提供名册查阅能力，永远不用于主核算写入。
func (x *rosterSession) books() error {
	tenant := x.access.q.Tenant
	books, err := x.Tx.HcmBook.Query().Where(hcmbook.TenantID(tenant), hcmbook.Status("ENABLED")).All(x.ctx)
	if err != nil {
		return err
	}
	zones := map[int64]string{}
	for _, b := range books {
		zones[b.ID] = b.TimeZone
	}
	// 核对所有有效主核算和获权汇总范围。
	rows, err := x.Tx.HcmBookOrg.Query().Where(hcmbookorg.TenantID(tenant), hcmbookorg.Business("HR"), hcmbookorg.PurposeIn("PRIMARY", "SUMMARY")).
		Order(ent.Asc(hcmbookorg.FieldID)).All(x.ctx)
	if err != nil {
		return err
	}
	x.links = enabledEntryBooks(rows, zones)
	x.sources = append(x.sources, orgDigest(x.links))
	return nil
}

// rosterSpan 数据库存的日期不做服务器所在时区换算。
func rosterSpan(from time.Time, until *time.Time) orgfacts.Period {
	span := orgfacts.Period{From: from.Format(time.DateOnly)}
	if until != nil {
		span.Until = until.Format(time.DateOnly)
	}
	return span
}

// rosterFact 已经核对来源的实际任职或尚未生效原单。
type rosterFact struct {
	employment          int64                    // 核实的工作行号，仅用于按工作追加备注
	oldPerson, oldStaff string                   // 仅用于获权历史号筛选
	assignment          orgfacts.Assignment      // 仅限内部计量，绝不直接回传
	raw                 *api.PersonnelRosterItem // 此对象不能直接发送
	person              *ent.HcmPerPerson        // 未生效为空
	span                orgfacts.Period          // 实际有效期间
	primary             bool                     // 来自当前主核算
	currentOrg          uint32                   // 仍然在职且本段是当前主职时才可单验备注
	org                 uint32                   // 历史工作组织
}

// include 先按各授权的起止切分，再核对本段查询列、核算范围和组织归属。
func (x *rosterSession) include(f rosterFact) error {
	readers, bounds := x.observationReaders(f)
	for i := 1; i < len(bounds); i++ {
		span := orgfacts.Period{From: bounds[i-1], Until: bounds[i]}
		view := readers.covering(span)
		// 不可查的行不比较原文，不进入排序、人数或后续依赖检查。
		if len(view) == 0 || !view.canQuery(x.query) {
			continue
		}
		a := orgfacts.Assignment{TenantID: x.Actor.TenantID, OrgID: f.org, Period: span}
		links, err := x.visibleBooks(a)
		if err != nil {
			return err
		}
		if err = x.intersections(f, view, span, links); err != nil {
			return err
		}
	}
	return nil
}

// visibleBooks 主核算先独立核验，完整覆盖时不使用重复汇总依据。
func (x *rosterSession) visibleBooks(a orgfacts.Assignment) ([]per.PrimaryBook, error) {
	main, summary := x.bookPartitions()

	links, err := per.ExpandBooks(a, x.org, "HR", main)
	if err != nil {
		return nil, err
	}
	// 汇总不能推翻已核准的主核算，也不能获得写权限。
	for _, l := range links {
		if l.BookID == x.Actor.BookID && l.Period == a.Period {
			return links, nil
		}
	}
	other, err := per.ExpandBooks(a, x.org, "HR", summary)
	return append(links, other...), err
}

// intersections 一个历史段仅按可见交集投影。
func (x *rosterSession) intersections(f rosterFact, p rosterProjection, span orgfacts.Period, links []per.PrimaryBook) error {
	var err error
	for _, link := range links {
		if link.BookID != x.Actor.BookID {
			continue
		}
		// 写入必须由同账套主核算支持。
		if part, ok := rosterClip(span, link.Period); ok {
			f.primary = !link.GroupOnly
			if err = x.project(f, p, part); err != nil {
				return err
			}
		}
	}
	return nil
}

// matches 不将工资组授权扩大至全店。
func (p rosterPermit) matches(store, group string) bool {
	return p.Row.Key == store && (p.Row.Group == "" || p.Row.Group == group)
}

// department 仅使用当期父链，门店没有部门时不推测。
func (x *rosterSession) department(org uint32, day string) (string, error) {
	nodes, err := orgperiod.At(x.org.Nodes, x.org.Root, day)
	if err != nil {
		return "", err
	}
	ids, err := orgperiod.Path(nodes, org)
	if err != nil {
		return "", err
	}
	// 只接受真实部门节点。
	for _, id := range ids {
		if nodes[id].Kind == "DEPARTMENT" {
			return fmt.Sprint(id), nil
		}
	}
	return "", nil
}

// bookPartitions 只取当前账套汇总，主核算必须跨账套检查重叠。
func (x *rosterSession) bookPartitions() (main, summary []per.BookLink) {
	for _, l := range x.links {
		if l.Mapping.Purpose == "PRIMARY" {
			main = append(main, l)
		} else if l.Mapping.BookID == x.Actor.BookID {
			summary = append(summary, l)
		}
	}
	return main, summary
}
