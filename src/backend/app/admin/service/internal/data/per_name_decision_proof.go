// 入职继续办理前，整组回读核对凭据、决定命令与当时实际完成的任务来源。
package data

import (
	"context"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	cmd "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// nameDecisionBatch 按核查号归集，禁止同一凭据或同一命令借给另一候选。
type nameDecisionBatch struct {
	rows     map[int64]*ent.HcmPerReview   // 本代待复验的异人结论
	proofs   map[int64]*ent.HcmPerEvidence // 同单证据
	commands map[int64]*ent.HcmCommand     // 同账套决定命令
	sources  map[int64]bool                // 当时核对人已关闭的授权来源
}

// CheckNameEvidence 对同一组只读取三批记录，单项缺失也不得采用旧结论。
func CheckNameEvidence(ctx context.Context, tx *ent.Tx, set perstore.CandidateSet, rows []*ent.HcmPerReview) (bool, error) {
	b := nameDecisionBatch{rows: map[int64]*ent.HcmPerReview{}, proofs: map[int64]*ent.HcmPerEvidence{}, commands: map[int64]*ent.HcmCommand{}, sources: map[int64]bool{}}
	var ids, proofs, commands []int64
	for _, r := range rows {
		if !hasNameReferences(r, set) {
			return false, nil
		}
		b.rows[r.ID] = r
		ids = append(ids, r.ID)
		proofs = append(proofs, *r.ProofID)
		commands = append(commands, *r.CheckCommandID)
	}
	if len(ids) == 0 {
		return true, nil
	}
	// 使用企业、账套和修订过滤，更细的身份与候选在内存逐项核对。
	if err := b.load(ctx, tx, nameProofKeys{set, ids, proofs, commands}); err != nil {
		return false, err
	}
	return b.complete(set), nil
}

// hasNameReferences 历史完成态也必须有可追溯的实际来源、核对人和签署时间。
func hasNameReferences(r *ent.HcmPerReview, s perstore.CandidateSet) bool {
	return r != nil && r.TenantID == s.Tenant && r.BookID == s.Book && r.RevisionID == s.Revision && r.MatchEpoch != nil && *r.MatchEpoch == s.Epoch &&
		int64(r.Generation) == s.Epoch && hasNameDecision(r)
}

// hasNameDecision 身份、来源、原因和命令同时齐全才允许批量验凭。
func hasNameDecision(r *ent.HcmPerReview) bool {
	return r.ProofID != nil && r.CheckCommandID != nil && r.CheckMemberID != nil && r.CheckBindingID != nil &&
		r.CheckActorKey != nil && r.CheckPrincipalKey == nil && r.SourceKey != nil && *r.SourceKey != "" && r.ReasonRef != nil && r.DecidedAt != nil && r.CandidateID != nil
}

// nameProofKeys 当前批次的查证范围。
type nameProofKeys struct {
	set      perstore.CandidateSet // 冻结组
	reviews  []int64               // 核对行
	proofs   []int64               // 凭据
	commands []int64               // 决定命令
}

// load 一次回读同组已关闭的来源，未关闭或别人的来源均不能代签。
func (b nameDecisionBatch) load(ctx context.Context, tx *ent.Tx, k nameProofKeys) error {
	s := k.set
	rows, err := tx.HcmPerTaskPool.Query().Where(pool.TenantID(s.Tenant), pool.BookID(s.Book), pool.ReviewIDIn(k.reviews...), pool.Generation(int32(s.Epoch)), pool.ClosedAtNotNil()).All(ctx)
	if err != nil {
		return err
	}
	for _, p := range rows {
		r := b.rows[*p.ReviewID]
		if r != nil && p.SourceKey == *r.SourceKey && p.BindingID == *r.CheckBindingID && p.MemberID == *r.CheckMemberID && p.ActorKey == *r.CheckActorKey && p.PrincipalKey == nil {
			b.sources[r.ID] = true
		}
	}
	return b.loadRecords(ctx, tx, k)
}

// loadRecords 按凭据和决定命令主键分别读取，命令须是已完成的核对操作。
func (b nameDecisionBatch) loadRecords(ctx context.Context, tx *ent.Tx, k nameProofKeys) error {
	s := k.set
	proofs, err := tx.HcmPerEvidence.Query().Where(ev.TenantID(s.Tenant), ev.BookID(s.Book), ev.RevisionID(s.Revision), ev.Edition(s.Epoch), ev.IDIn(k.proofs...)).All(ctx)
	if err != nil {
		return err
	}
	for _, p := range proofs {
		b.proofs[p.ID] = p
	}
	// 决定命令与首派命令不能互换。
	commands, err := tx.HcmCommand.Query().Where(cmd.TenantID(s.Tenant), cmd.BookID(s.Book), cmd.IDIn(k.commands...), cmd.ActionCode("WF_PER_NAME_CHECK"), cmd.Outcome("COMPLETED")).All(ctx)
	if err != nil {
		return err
	}
	for _, c := range commands {
		b.commands[c.ID] = c
	}
	return nil
}

// complete 每份证据必须绑定核查号、候选版、实际身份和同一次提交。
func (b nameDecisionBatch) complete(s perstore.CandidateSet) bool {
	versions := map[int64]int64{}
	for _, v := range s.Rows {
		versions[v.ID] = v.Version
	}
	for id, r := range b.rows {
		c := b.commands[*r.CheckCommandID]
		if !b.sources[id] || c == nil || c.ObjectKey != fmt.Sprintf("review:%d", id) || c.ResultRef != fmt.Sprint(id) {
			return false
		}
		if !matchesNameSeal(r, b.proofs[*r.ProofID], versions[*r.CandidateID]) {
			return false
		}
	}
	return true
}

// matchesNameSeal 依据原签署结构核对原件证明，拒绝借用别人的展示凭据。
func matchesNameSeal(r *ent.HcmPerReview, p *ent.HcmPerEvidence, version int64) bool {
	if p == nil || p.CommandID != *r.CheckCommandID || p.EventKey != fmt.Sprintf("name/%d/%d", r.ID, p.CommandID) || p.ReasonRef == nil || *p.ReasonRef != *r.ReasonRef {
		return false
	}
	if p.MemberID != *r.CheckMemberID || p.BindingID != *r.CheckBindingID || p.ActorKey != *r.CheckActorKey || p.PrincipalKey != nil {
		return false
	}
	return validNameSeal(r, p, version)
}

// validNameSeal 签署正文须与核对行和实际凭据一致。
func validNameSeal(r *ent.HcmPerReview, p *ent.HcmPerEvidence, version int64) bool {
	var seal nameSeal
	return version > 0 && digestOK(p.Digest) && json.Unmarshal(p.Basis, &seal) == nil &&
		seal.Review == r.ID && seal.Candidate == *r.CandidateID && seal.Version == version && seal.Digest == p.Digest && seal.archiveComplete(r.PhotoState)
}

// archiveComplete 没有旧件的入职结论必须留有双方状态和三项实际依据，旧的单侧凭据不能复用。
func (s nameSeal) archiveComplete(photo *string) bool {
	if photo == nil {
		return false
	}
	if *photo == "AVAILABLE" {
		return s.Roster == nil
	}
	v := s.Roster
	if v == nil || v.CandidateState != *photo || (*photo != "NEVER" && *photo != "PURGED") || v.Sheet <= 0 || v.SheetVersion <= 0 || v.Docket.ID <= 0 {
		return false
	}
	return v.State == "AVAILABLE" && v.Proof.completeArchive()
}

// completeArchive 回读旧档三项依据及实际比对结果，拒绝缺项的历史签署。
func (p NamePhotoProof) completeArchive() bool {
	return p.MissingProof && !p.Available && p.Register && p.Marker && p.History && digestOK(p.Basis) &&
		p.Archive.Docket.ID > 0 && p.Archive.Revision > 0 && len(p.Archive.Identifiers) > 0 && len(p.Archive.Jobs) > 0 && (p.Archive.Comparison == "DIFFERENT" || p.Archive.Comparison == "SAME")
}
