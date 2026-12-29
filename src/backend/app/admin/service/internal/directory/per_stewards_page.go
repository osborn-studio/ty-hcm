// 负责人和历史只投影已核准的成员及此次公司变更，不枚举用户目录。
package directory

import (
	"encoding/json"
	"entgo.io/ent/dialect/sql"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	m "go-wind-admin/app/admin/service/internal/data/ent/membership"
	u "go-wind-admin/app/admin/service/internal/data/ent/user"
	"maps"
	"slices"
	"time"
)

// stewardReceipt 仅解析本公司变更中的成员编号和原因引用。
type stewardReceipt struct {
	Before     []uint32 // 变更前有效成员
	After      []uint32 // 变更后完整成员
	ReasonRef  int64    `json:"reasonRef,string"` // 原因密文引用
	CompanyKey string   // 变更公司
}

// stewardAudit 事件与对应回执不可拆分。
type stewardAudit struct {
	Receipt stewardReceipt // 原始差异
	actor   uint32         // 指定人
	user    uint32         // 当时账号
	event   *ent.HcmEvent  // 原命令及时间
}

// stewardPage 两批查询取审计及原因，一批联查受限成员的实名与组织。
func (s *fieldSession) stewardPage() (*api.StewardList, error) {
	records, err := s.stewardEvents()
	if err != nil {
		return nil, err
	}
	ids, refs := s.auditMembers(records)
	// 历史人员即使已经停用也要能显示原记录。
	people, err := s.memberLabels(ids)
	if err != nil {
		return nil, err
	}
	reasons, err := s.fieldReasons(refs)
	if err != nil {
		return nil, err
	}
	return s.stewardRecords(people, records, reasons)
}

// stewardEvents 只解析当前授权公司的整组指定命令。
func (s *fieldSession) stewardEvents() ([]stewardAudit, error) {
	rows, err := s.fieldEvents("PER_STEWARDS_SET", fieldObject(s.company, 0)).All(s.ctx)
	if err != nil {
		return nil, err
	}
	out := make([]stewardAudit, len(rows))
	for i, row := range rows {
		v := &out[i]
		var binding int64
		if row.CommandID == nil || json.Unmarshal(row.Details, v) != nil || v.Receipt.CompanyKey != s.company {
			return nil, ErrConflict
		}
		// 操作人必须取自原始审计身份。
		if n, err := fmt.Sscanf(row.ActorKey, "u:%d:m:%d:b:%d", &v.user, &v.actor, &binding); err != nil || n != 3 {
			return nil, ErrConflict
		}
		v.event = row
	}
	return out, nil
}

// stewardRecords 只显示实际增加和撤销的人，延续任期不列入。
func (s *fieldSession) stewardRecords(people memberLabels, records []stewardAudit, reasons map[int64]*ent.HcmPerSecret) (*api.StewardList, error) {
	out := s.stewards("")
	s.nomineeLabels(out, people)
	label := s.companyLabel(s.company)
	for _, v := range records {
		reason, err := s.openReason(fmt.Sprint(*v.event.CommandID), reasons[v.Receipt.ReasonRef])
		if err != nil {
			return nil, err
		}
		r := v.Receipt
		item := &api.StewardRecord{CompanyKey: s.company, CompanyName: label, ActorId: v.actor, ActorName: people.actor(v.actor, v.user),
			ChangedAt: v.event.CreatedAt.UTC().Format(time.RFC3339Nano), Reason: reason, Added: people.except(r.After, r.Before), Removed: people.except(r.Before, r.After)}
		out.History = append(out.History, item)
	}
	return out, nil
}

// nomineeLabels 当前组与候选组分开，不提供管理员本人、在任同人及重复自然人。
func (s *fieldSession) nomineeLabels(out *api.StewardList, people memberLabels) {
	seen := map[string]bool{s.people[s.Actor.MembershipID]: true}
	for _, id := range out.MemberIds {
		seen[s.active[id]] = true
		out.Current = append(out.Current, people.member(id))
	}
	for _, id := range slices.Sorted(maps.Keys(s.people)) {
		key := s.people[id]
		if key != "" && !seen[key] {
			out.Candidates = append(out.Candidates, people.member(id))
			seen[key] = true
		}
	}
}

// memberBadge 一次只取本企业成员的公开标识和实名。
type memberBadge struct {
	ID        uint32  // 成员号
	UserID    uint32  `json:"user_id"`     // 当前关联账号
	OrgUnitID *uint32 `json:"org_unit_id"` // 归属组织
	Realname  string  // 账号实名
	store     string  // 当前门店名称
}

// memberLabels 受限成员索引，不回传账号。
type memberLabels map[uint32]memberBadge

// memberLabels 原记录中的停用成员仍可按企业和原成员号定位。
func (s *fieldSession) memberLabels(ids []uint32) (memberLabels, error) {
	var rows []memberBadge
	err := s.Tx.Membership.Query().Where(m.TenantID(s.Actor.TenantID), m.IDIn(ids...)).Select(m.FieldID, m.FieldUserID, m.FieldOrgUnitID).Modify(func(q *sql.Selector) {
		user := sql.Table(u.Table)
		q.Join(user).On(q.C(m.FieldUserID), user.C(u.FieldID)).Where(sql.EQ(user.C(u.FieldTenantID), s.Actor.TenantID)).AppendSelect(user.C(u.FieldRealname))
	}).Scan(s.ctx, &rows)
	if err != nil {
		return nil, err
	}
	// 门店名称采用当期组织树，不回传组织外信息。
	labels := memberLabels{}
	for _, row := range rows {
		if row.OrgUnitID != nil {
			row.store = s.tree[*row.OrgUnitID].Name
		}
		labels[row.ID] = row
	}
	return labels, nil
}

// actor 换账号后不拿新用户姓名表示原办理人。
func (p memberLabels) actor(id, user uint32) string {
	if row := p[id]; row.UserID == user && row.Realname != "" {
		return row.Realname
	}
	return data.MissingName
}

// member 没有门店或姓名时不拿登录名或编号代替。
func (p memberLabels) member(id uint32) *api.StewardMember {
	row := p[id]
	if row.store == "" {
		row.store = data.MissingName
	}
	return &api.StewardMember{MemberId: id, Name: p.actor(id, row.UserID), Store: row.store}
}

// except 仅列本次发生变化的成员。
func (p memberLabels) except(ids, ignore []uint32) []*api.StewardMember {
	var out []*api.StewardMember
	for _, id := range ids {
		if !slices.Contains(ignore, id) {
			out = append(out, p.member(id))
		}
	}
	return out
}

// auditMembers 将合资格人选和历史涉及成员并成一次查询。
func (s *fieldSession) auditMembers(records []stewardAudit) ([]uint32, []int64) {
	ids := slices.Collect(maps.Keys(s.people))
	var refs []int64
	for _, row := range records {
		ids = append(ids, row.actor)
		ids = append(ids, row.Receipt.Before...)
		ids = append(ids, row.Receipt.After...)
		refs = append(refs, row.Receipt.ReasonRef)
	}
	return ids, refs
}
