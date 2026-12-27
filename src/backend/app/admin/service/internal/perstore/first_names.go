// 首次办理在员工提交事务内按已核资料冻结全集，写当前代证据而不复制接手事务。
package perstore

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
)

// FirstMatch 首次办理由已核姓名证件得到的查重结论。
type FirstMatch struct {
	Outcome string              // 无候选、唯一同一人或全部候选
	People  []*ent.HcmPerPerson // 直接命中档案
	Source  string              // 本次核定依据摘要
	Version int64               // 本次核定版次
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
	day := time.Date(s.At.Year(), s.At.Month(), s.At.Day(), 0, 0, 0, 0, time.UTC)
	set := CandidateScope{Tenant: s.Docket.TenantID, Day: day, People: ids, InProgress: s.InProgress}
	if err := g.dependencies(ctx, tx, set); err != nil {
		return err
	}
	s.Stores = g.Stores
	return nil
}
