// 首次办理在员工提交事务内按已核资料冻结全集，写当前代证据而不复制接手事务。
package perstore

import (
	"context"
	"encoding/json"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/flow"
)

// FirstMatch 首次办理由已核姓名证件得到的查重结论。
type FirstMatch struct {
	SetDigest string              // 按当前代、原档、现根、版本、别名、工作和照片重建的候选组摘要。
	Outcome   string              // 无候选、唯一同一人或全部候选
	People    []*ent.HcmPerPerson // 直接命中档案
	Source    string              // 本次核定依据摘要
	Version   int64               // 本次核定版次
}

// FirstNames 首次办理仍停留在当前代，唯一同一人和确实无人都留证且不派空任务。
func (s *Takeover) FirstNames(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand, h FirstMatch) error {
	d := s.Docket
	if tx == nil || cmd == nil || d == nil || h.Source == "" || h.Version <= 0 || len(h.People) > 100 {
		return flow.ErrConflict
	}
	// 冲突和多义命中不允许借本次提交写成可放行的证据。
	if h.Outcome != "NONE" && h.Outcome != "UNIQUE" && h.Outcome != "CANDIDATES" {
		return flow.ErrConflict
	}
	g := &takeoverNames{Source: h.Source, Version: h.Version}
	if err := s.firstFamily(ctx, tx, g, h.People); err != nil {
		return err
	}
	if err := s.bindNames(g, matches{outcome: h.Outcome, people: h.People}); err != nil {
		return err
	}
	return s.saveNameSetAt(ctx, tx, cmd, d.MatchEpoch)
}

// firstFamily 与接手共用归并档、归属和门店判定，只是不读外部核准来源。
func (s *Takeover) firstFamily(ctx context.Context, tx *ent.Tx, g *takeoverNames, people []*ent.HcmPerPerson) error {
	ids, err := s.nameFamily(ctx, tx, g, people)
	if err != nil {
		return err
	}
	// 业务生效日稳定，送审复核与提交时使用同一门店范围。
	day := s.At
	if s.Docket.EffectiveOn != nil {
		day = *s.Docket.EffectiveOn
	}
	set := CandidateScope{Tenant: s.Docket.TenantID, Day: day, People: ids, InProgress: s.InProgress}
	if err := g.dependencies(ctx, tx, set); err != nil {
		return err
	}
	s.Stores = g.Stores
	return nil
}

// RebuildDirectNames 自填和手工来源按本单已核资料重建同名组，不要求外部来源文件摘要。
func (s *Takeover) RebuildDirectNames(ctx context.Context, tx *ent.Tx, h FirstMatch) error {
	d := s.Docket
	if tx == nil || d == nil || h.Source == "" || h.Version <= 0 || len(h.People) > 100 {
		return flow.ErrConflict
	}
	if h.Outcome != "NONE" && h.Outcome != "UNIQUE" && h.Outcome != "CANDIDATES" {
		return flow.ErrConflict
	}
	g := &takeoverNames{Source: h.Source, Version: h.Version}
	if err := s.firstFamily(ctx, tx, g, h.People); err != nil {
		return err
	}
	return s.bindNames(g, matches{outcome: h.Outcome, people: h.People})
}

// FrozenNames 已冻结组摘要及其复核参数，候选行未存版次时以人员集合比对。
type FrozenNames struct {
	Source  string  // 冻结时的原件摘要。
	Version int64   // 冻结时版次，候选行为 0。
	Digest  string  // 冻结组摘要。
	People  []int64 // 冻结组直接候选档案，升序。
}

// LatestDigest 送审时按最新全集重建当前代摘要，只比对不写证据。
func (s *Takeover) LatestDigest(ctx context.Context, tx *ent.Tx, h FirstMatch) (string, error) {
	g := &takeoverNames{Source: h.Source, Version: h.Version}
	if err := s.firstFamily(ctx, tx, g, h.People); err != nil {
		return "", err
	}
	// 只算摘要不落账，缺新经办时用原单当前办理权补齐绑定校验。
	if s.Next.BindingID == 0 {
		s.Next = flow.Actor{BindingID: s.Docket.OwnerBindingID, MemberID: uint32(s.Docket.OwnerMember), PersonKey: s.Docket.SubjectKey}
	}
	if err := s.bindNames(g, matches{outcome: h.Outcome, people: h.People}); err != nil {
		return "", err
	}
	return s.NameBasis, nil
}

// FrozenNames 取本单当前代已冻结的组摘要，候选行和空组证据分开读。
func (s *Takeover) FrozenNames(ctx context.Context, tx *ent.Tx) (FrozenNames, error) {
	if len(s.Names) > 0 {
		return FrozenNames{Source: s.Names[0].BasisDigest, Digest: *s.Names[0].SetDigest, People: s.candidateIDs()}, nil
	}
	d := s.Docket
	row, err := tx.HcmPerEvidence.Query().Where(ev.TenantID(d.TenantID), ev.BookID(d.BookID), ev.RevisionID(d.RevisionID),
		ev.EventKey("NAME_SET"), ev.Edition(d.MatchEpoch)).Only(ctx)
	if err != nil {
		return FrozenNames{}, flow.ErrConflict
	}
	var g takeoverNames
	if json.Unmarshal(row.Basis, &g) != nil || g.Source == "" || g.Version <= 0 {
		return FrozenNames{}, flow.ErrConflict
	}
	return FrozenNames{Source: g.Source, Version: g.Version, Digest: row.Digest}, checkEmptyMembers(g.Members)
}

// checkEmptyMembers 首代没有核查行时只接受真正空组或可信唯一命中。
func checkEmptyMembers(members []nameMember) error {
	if len(members) > 0 {
		return flow.ErrConflict
	}
	return nil
}

// UnassignedChanged 无核对行时比对已核实无人或唯一归属，缺行的人工组不得被刷新覆盖。
func UnassignedChanged(row *ent.HcmPerEvidence, set CandidateSet, outcome string) (bool, error) {
	var g takeoverNames
	if row == nil || row.BookID != set.Book || json.Unmarshal(row.Basis, &g) != nil || g.Source == "" || g.Version <= 0 || len(g.Members) > 0 {
		return false, flow.ErrConflict
	}
	raw, err := json.Marshal(g)
	if err != nil || digest(raw) != row.Digest {
		return false, flow.ErrConflict
	}
	// 唯一命中的直接档案写在关联清单末尾，归并前的同根档案不算直接命中。
	if outcome == "NONE" {
		return len(g.Related) > 0, nil
	}
	if outcome != "UNIQUE" || len(g.Related) == 0 || len(set.Rows) != 1 {
		return true, nil
	}
	last, now := g.Related[len(g.Related)-1], set.Rows[0]
	return last.ID != now.ID || last.Root != now.Owner || last.Version != now.Version, nil
}

// ConfirmNames 送审只读比对冻结组和最新全集，不覆盖也不补写证据。
func (s *Takeover) ConfirmNames(ctx context.Context, tx *ent.Tx, h FirstMatch, frozen FrozenNames) error {
	if frozen.Source == "" || frozen.Digest == "" {
		return flow.ErrConflict
	}
	if frozen.Version > 0 {
		latest, err := s.LatestDigest(ctx, tx, h)
		if err != nil || latest != frozen.Digest {
			return flow.ErrConflict
		}
		return nil
	}
	// 候选行和 NAME_SET 使用不同摘要，组内先比完整依据，再独立核对成员，防止漏行。
	if h.Outcome != "CANDIDATES" || h.SetDigest != frozen.Digest {
		return flow.ErrConflict
	}

	return checkNameIDs(h.People, frozen.People)
}

// checkNameIDs 比对冻结行和当下全集，缺失、重复、多行均拒绝。
func checkNameIDs(people []*ent.HcmPerPerson, expected []int64) error {
	ids := make([]int64, 0, len(people))
	for _, p := range people {
		ids = append(ids, p.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, expected) {
		return flow.ErrConflict
	}
	return nil
}

// candidateIDs 已核候选按档案号升序，供集合比对。
func (s *Takeover) candidateIDs() []int64 {
	ids := make([]int64, 0, len(s.Names))
	for _, r := range s.Names {
		if r.CandidateID != nil {
			ids = append(ids, *r.CandidateID)
		}
	}
	slices.Sort(ids)
	return ids
}
