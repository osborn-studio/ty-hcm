// 找员工只列本人范围内的在职员工，只给够认人的几项，并标出不能选的原因。
package directory

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Find 按姓名或工号的一部分查找。条件用正文提交，不进入地址和访问日志。
func (p PersonLinks) Find(ctx context.Context, q *api.PersonLinkCandidateQuery) (*api.PersonLinkCandidates, error) {
	var out *api.PersonLinkCandidates
	err := p.run(ctx, roles.AccountOperation{}, func(x *linkSession) error {
		offset, limit, err := linkPage(q.GetPage(), q.GetPageSize())
		kind, ok := linkSource(q.GetSource())
		if err != nil || !ok || utf8.RuneCountInString(q.GetQuery()) > 120 || !utf8.ValidString(q.GetQuery()) {
			return LinkInvalid
		}
		rows, err := x.source(kind)
		if err != nil {
			return err
		}
		// 总数只算看得到且符合条件的人。
		rows = linkMatch(rows, strings.TrimSpace(q.GetQuery()))
		out = &api.PersonLinkCandidates{Total: int64(len(rows))}
		page := rows[min(offset, len(rows)):min(offset+limit, len(rows))]
		out.Items, err = x.candidates(kind, page)
		return err
	})
	return out, err
}

// linkSource 空值按花名册，其他写法拒绝。
func linkSource(s string) (string, bool) {
	if s == "" {
		return linkRoster, true
	}
	return s, s == linkRoster || s == linkList
}

// linkMatch 看不到姓名原文的人不按姓名匹配，避免用查询结果试探姓名。固定按工号、姓名和内部编号排序，分页不重不漏。
func linkMatch(rows []*linkStaff, query string) []*linkStaff {
	rows = slices.DeleteFunc(rows, func(s *linkStaff) bool {
		return !strings.Contains(s.staffNo, query) && (s.name == nil || !strings.Contains(*s.name, query))
	})
	slices.SortFunc(rows, func(a, b *linkStaff) int {
		return cmp.Or(cmp.Compare(a.staffNo, b.staffNo), cmp.Compare(a.shown(), b.shown()), cmp.Compare(a.id, b.id), cmp.Compare(a.key, b.key))
	})
	return rows
}

// shown 看不到姓名时为空。
func (s *linkStaff) shown() string {
	if s.name == nil {
		return ""
	}
	return *s.name
}

// candidates 只为当前页查关联和待核申请。
func (x *linkSession) candidates(kind string, rows []*linkStaff) ([]*api.PersonLinkCandidate, error) {
	owners, err := x.owners(rows)
	if err != nil {
		return nil, err
	}
	waiting, err := x.waiting()
	if err != nil {
		return nil, err
	}
	if err = x.label(rows); err != nil {
		return nil, err
	}
	// 每一行都说明能不能选，不能选的给出原因。
	out := make([]*api.PersonLinkCandidate, 0, len(rows))
	for _, s := range rows {
		blocked := x.staffBlocked(s, owners, waiting)
		out = append(out, &api.PersonLinkCandidate{Ref: x.ref(kind, s), Name: s.shown(), StaffNo: s.staffNo, Store: s.store, Position: s.position,
			Selectable: blocked == "", Blocked: blocked})
	}
	return out, nil
}

// staffBlocked 先看是否已对应，再看待核申请，最后看能不能认准人。
func (x *linkSession) staffBlocked(s *linkStaff, owners map[string][]linkOwner, waiting linkWaiting) string {
	group := x.group(s.key)
	if list := owners[group[0]]; len(list) > 0 {
		// 只要有一个没停用的账号，就按正常账号提示。
		if slices.ContainsFunc(list, func(o linkOwner) bool { return !o.disabled }) {
			return staffLinked
		}
		return staffDisabled
	}
	if waiting.has(s, group) {
		return staffPending
	}
	if s.name == nil {
		return staffHidden
	}
	return ""
}

// ref 选择凭据绑定来源、本人身份代次和账套，换人、换账套、换号或服务重启后都不能再用。
func (x *linkSession) ref(kind string, s *linkStaff) string {
	a := x.Actor
	return rosterSeal("person-link", a.TenantID, a.BookID, a.UserID, a.MembershipID, a.Epoch, kind, s.id, s.key)
}
