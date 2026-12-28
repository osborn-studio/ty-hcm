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
	Outcome string              // 无候选、唯一同一人或全部候选
	People  []*ent.HcmPerPerson // 直接命中档案
	Source  string              // 本次核定依据摘要
	Version int64               // 本次核定版次
	Set     CandidateSet        // 最新候选全集的完整摘要输入
	HasSet  bool                // 是否携带可比较的候选全集摘要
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

// FrozenNames 已冻结组摘要及其复核参数，候选行与空组证据分开保留。
type FrozenNames struct {
	Source    string  // 冻结时的原件摘要。
	Version   int64   // 冻结时版次，候选行缺证据时为零。
	Digest    string  // 冻结的空组或唯一组证据摘要。
	SetDigest string  // 冻结的候选全集摘要，空组为空。
	People    []int64 // 冻结组直接候选档案，升序。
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
	out := FrozenNames{People: s.candidateIDs()}
	if len(s.Names) > 0 {
		out.SetDigest = s.frozenSetDigest()
		if out.SetDigest == "" {
			return FrozenNames{}, flow.ErrConflict
		}
	}
	row, err := tx.HcmPerEvidence.Query().Where(ev.TenantID(s.Docket.TenantID), ev.BookID(s.Docket.BookID),
		ev.RevisionID(s.Docket.RevisionID), ev.EventKey("NAME_SET"), ev.Edition(s.Docket.MatchEpoch)).Only(ctx)
	if ent.IsNotFound(err) {
		// 旧候选行只存摘要和人员时按集合比对，空组没有证据不能放行。
		if len(s.Names) == 0 {
			return FrozenNames{}, flow.ErrConflict
		}
		out.Digest, out.Source = out.SetDigest, s.Names[0].BasisDigest
		return out, nil
	}
	if err != nil {
		return FrozenNames{}, err
	}
	var g takeoverNames
	if json.Unmarshal(row.Basis, &g) != nil || g.Source == "" || g.Version <= 0 {
		return FrozenNames{}, flow.ErrConflict
	}
	out.Source, out.Version, out.Digest = g.Source, g.Version, row.Digest
	if len(s.Names) == 0 {
		out.People = memberIDs(g.Members)
	}
	return out, nil
}

// frozenSetDigest 同组候选行必须持有同一个非空全集摘要。
func (s *Takeover) frozenSetDigest() string {
	out := ""
	for _, r := range s.Names {
		if r == nil || r.SetDigest == nil || *r.SetDigest == "" {
			return ""
		}
		if out != "" && *r.SetDigest != out {
			return ""
		}
		out = *r.SetDigest
	}
	return out
}

// ConfirmNames 按最新全集逐项比对版本、归属、别名、工作范围和照片状态，任何差异都废旧组。
func (s *Takeover) ConfirmNames(ctx context.Context, tx *ent.Tx, h FirstMatch, frozen FrozenNames) error {
	if frozen.Digest == "" && frozen.SetDigest == "" {
		return flow.ErrConflict
	}
	if h.HasSet && frozen.SetDigest != "" && h.Set.Digest() != frozen.SetDigest {
		return flow.ErrConflict
	}
	if frozen.Version > 0 {
		latest, err := s.LatestDigest(ctx, tx, h)
		if err != nil || latest != frozen.Digest {
			return flow.ErrConflict
		}
		return nil
	}
	// 旧候选行没有证据时也按完整候选摘要比对，不只比较编号集合。
	if frozen.SetDigest != "" {
		if !h.HasSet || h.Set.Digest() != frozen.SetDigest {
			return flow.ErrConflict
		}
		return nil
	}
	return confirmPeople(h, frozen)
}

// confirmPeople 无摘要的旧空组只允许最新仍为同一无人或同一人员集合。
func confirmPeople(h FirstMatch, frozen FrozenNames) error {
	ids := make([]int64, 0, len(h.People))
	for _, p := range h.People {
		ids = append(ids, p.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, frozen.People) {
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

// memberIDs 组内候选档案按升序取出，不含只作归属依据的同根人。
func memberIDs(members []nameMember) []int64 {
	ids := make([]int64, 0, len(members))
	for _, m := range members {
		ids = append(ids, m.ID)
	}
	slices.Sort(ids)
	return ids
}
