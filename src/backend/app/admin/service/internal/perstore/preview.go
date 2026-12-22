// 只读预检与后续事务使用同一核准来源。
package perstore

import (
	"context"
	"encoding/json"
	"log"
	"regexp"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Preview 不写入人员或号码，无法证明可见的命中一律交由独立核验。
func (q Lookup) Preview(ctx context.Context, db *ent.Client) (*api.PersonnelMatchReply, error) {
	s, err := q.loadSource(ctx, db)
	if err != nil {
		return nil, err
	}
	// 已获待核动作后仍须核对确切的跟踪号。
	if q.Trace != "" && q.Trace != s.scope.Tracking {
		return nil, roles.ErrNotFound
	}
	// 在企业内查重，不能先按账套过滤。
	hits, err := s.lookup(ctx, db)
	if err != nil {
		return nil, err
	}
	return s.project(ctx, db, hits)
}

// pending 记录同一个跟踪号，避免输出判定、人数和原始证据。
func pending(trace string) *api.PersonnelMatchReply {

	log.Printf("PER 身份待核 trace=%s", trace)
	return &api.PersonnelMatchReply{Outcome: "PENDING", Result: &api.PersonnelMatchReply_TraceId{TraceId: trace}}
}

// project 先核全部人员可见性，有一个隐藏对象也不返回部分集合。
func (s sourceSnapshot) project(ctx context.Context, db *ent.Client, h matches) (*api.PersonnelMatchReply, error) {
	if len(h.people) == 0 && h.outcome == "NONE" {
		return &api.PersonnelMatchReply{Outcome: "NONE"}, nil
	}
	ok, err := s.visible(ctx, db, h.people)
	if err != nil {
		return nil, err
	}
	if !ok {
		return pending(s.scope.Tracking), nil
	}
	// 按程序核准字段发布掩码，状态不能作为后续写授权。
	list := &api.PersonnelCandidates{}
	for _, p := range h.people {
		label := string([]rune(p.DisplayName)[0]) + "***"
		list.Items = append(list.Items, &api.PersonnelCandidate{MaskedName: label, MaskedNumber: maskedEnd(p.PersonNo), Basis: h.basis(p, s.row.PersonNo)})
	}
	return &api.PersonnelMatchReply{Outcome: h.outcome, Result: &api.PersonnelMatchReply_Candidates{Candidates: list}}, nil
}

// visible 仅允许回读本账套同公司同店的已批准建档依据。后续任职关系不由查重授权外推。
func (s sourceSnapshot) visible(ctx context.Context, db *ent.Client, people []*ent.HcmPerPerson) (bool, error) {
	if len(people) == 0 || len(people) > 100 {
		return false, nil
	}
	ids := make([]int64, 0, len(people))
	for _, p := range people {
		if p.OriginBookID != s.Book || p.State != "ACTIVE" {
			return false, nil
		}
		ids = append(ids, p.RevisionID)
	}
	// 批量核对冻结范围，不能只依赖原账套。
	rows, err := db.HcmRevision.Query().Where(hcmrevision.TenantID(s.Tenant), hcmrevision.BookID(s.Book),
		hcmrevision.ApprovalState("APPROVED"), hcmrevision.FormKey("entry"), hcmrevision.IDIn(ids...)).All(ctx)
	if err != nil || len(rows) != len(ids) {
		return false, err
	}
	return s.sameScope(rows), nil
}

// sameScope 只接受完整可见的来源集合。
func (s sourceSnapshot) sameScope(rows []*ent.HcmRevision) bool {
	for _, rev := range rows {
		var snap map[string]json.RawMessage
		if json.Unmarshal(rev.Snapshot, &snap) != nil || !sameText(snap["store"], s.Store) || !sameText(snap["company"], s.scope.Company) {
			return false
		}
	}
	return true
}

// sameText 不用数字、空值或其他类型代替原文。
func sameText(raw json.RawMessage, want string) bool {
	var got string
	return json.Unmarshal(raw, &got) == nil && got == want
}

// maskedEnd 短号不展示任何原文。
func maskedEnd(value string) string {
	r := []rune(value)
	if len(r) < 4 {
		return "***"
	}
	return "***" + string(r[len(r)-2:])
}

// basis 只给出可见候选的匹配类型，绝不发布证件、工号及外部键。
func (h matches) basis(p *ent.HcmPerPerson, no string) string {
	if p.PersonNo == no {
		return "PERMANENT"
	}
	for _, id := range h.identifiers {
		if id.PersonID == p.ID {
			return id.Kind
		}
	}
	return "NAME"
}

// traceText 跟踪号仅允许核准侧产生的随机引用。
var traceText = regexp.MustCompile("^[A-Z2-7]{26}$")
