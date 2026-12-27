// 无档旧册只接受原核对修订的双人结论。号主仍保存不含业务数据的原册凭据键。
package data

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// reviewedRoster 双人结论和名册号主分别核对，重传不得事后补写缺失依据。
func (q RosterClaim) reviewedRoster(ctx context.Context, tx *ent.Tx) (*ent.HcmPerStaffOwner, error) {
	raw, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	check, err := tx.HcmPerReview.Query().Where(r.TenantID(q.TenantID), r.RevisionID(q.RevisionID), r.Kind("OLD_STAFF"), r.ObjectKey(q.Proof),
		r.SourceKey(q.Company), r.State("PASS"), r.Verdict("CONFIRMED"), r.BasisDigest(sumText(raw))).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return nil, orgfacts.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	// 决定对应原操作者和两份独立命令，不能由一个账号代两方签字。
	if !q.signedBy(check) {
		return nil, orgfacts.ErrConflict
	}
	return q.applyRoster(ctx, tx, check)
}

// approved 独立旧号核对必须已决定，核准和原册公司不可变更。
func (q RosterClaim) approved(c *ent.HcmPerReview) bool {
	return c != nil && c.TenantID == q.TenantID && c.RevisionID == q.RevisionID && c.BookID > 0 && c.Kind == "OLD_STAFF" && c.ObjectKey == q.Proof &&
		c.SourceKey != nil && *c.SourceKey == q.Company && c.DecidedAt != nil && c.State == "PASS" && c.Verdict != nil && *c.Verdict == "CONFIRMED"
}

// signedBy 一并核实实际经办、核对及原始证据来源。
func (q RosterClaim) signedBy(c *ent.HcmPerReview) bool {
	if !q.approved(c) {
		return false
	}
	// 核对的两个自然人根还须与原册依据逐字相符。
	return c.ActorKey == q.PreparedBy && c.CheckActorKey != nil && *c.CheckActorKey == q.CheckedBy &&
		independentRosterIDs(c.MemberID, c.CheckMemberID) && independentRosterIDs(c.BindingID, c.CheckBindingID) && independentRosterIDs(c.CommandID, c.CheckCommandID)
}

// independentRosterIDs 两位人员、两个真实绑定和两笔命令逐对回查。
func independentRosterIDs(first int64, second *int64) bool {
	return first > 0 && second != nil && *second > 0 && first != *second
}

// applyRoster 原号首录和双签证据同一事务。已有号主只能复用相同的已签版本。
func (q RosterClaim) applyRoster(ctx context.Context, tx *ent.Tx, c *ent.HcmPerReview) (*ent.HcmPerStaffOwner, error) {
	owner, fresh, err := q.recordOwner(ctx, tx.HcmPerStaffOwner)
	if err != nil {
		return nil, err
	}
	if !fresh {
		if c.ProofID == nil {
			return nil, orgfacts.ErrConflict
		}
		_, err = RosterHistory(ctx, tx, map[int64]*ent.HcmPerStaffOwner{owner.ID: owner}, q.Subject)
		return owner, err
	}
	return owner, q.storeRoster(ctx, tx, c, owner.ID)
}

// storeRoster 以本次签字行版本核对号主依据，认领事务回滚时一并撤销。
func (q RosterClaim) storeRoster(ctx context.Context, tx *ent.Tx, c *ent.HcmPerReview, id int64) error {
	raw, err := json.Marshal(q)
	if err != nil {
		return err
	}
	// 新核对不能挪用别的号主签过的依据。
	if c.ProofID != nil {
		return orgfacts.ErrConflict
	}
	proof, err := tx.HcmPerEvidence.Create().SetTenantID(q.TenantID).SetBookID(c.BookID).SetRevisionID(q.RevisionID).SetCommandID(*c.CheckCommandID).
		SetActorKey(q.CheckedBy).SetMemberID(*c.CheckMemberID).SetBindingID(*c.CheckBindingID).SetEventKey("STAFF_CLAIM").SetEdition(id).
		SetBasis(raw).SetDigest(c.BasisDigest).Save(ctx)
	if err != nil {
		return err
	}
	return tx.HcmPerReview.UpdateOne(c).Where(r.Version(c.Version), r.ProofIDIsNil()).SetProofID(proof.ID).AddVersion(1).Exec(ctx)
}

// RosterHistory 已在当前企业内核清本人归根，批量复核所属原册和签字，不从工号格式推导原期间。
func RosterHistory(ctx context.Context, tx *ent.Tx, owners map[int64]*ent.HcmPerStaffOwner, root string) ([]perstore.StaffWork, error) {
	var tenant int64
	ids := make([]int64, 0, len(owners))
	for id, o := range owners {
		if o == nil || o.ID != id || o.TenantID <= 0 || tenant != 0 && tenant != o.TenantID {
			return nil, orgfacts.ErrConflict
		}
		tenant = o.TenantID
		ids = append(ids, id)
	}
	if tx == nil || len(ids) == 0 || root == "" {
		return nil, orgfacts.ErrMissing
	}
	// 以不可变号主主键和原修订定位，不按凭据键猜测。
	proofs, err := tx.HcmPerEvidence.Query().Where(e.TenantID(tenant), e.EventKey("STAFF_CLAIM"), e.EditionIn(ids...)).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	if len(proofs) != len(ids) {
		return nil, orgfacts.ErrConflict
	}
	return (rosterProofs{proofs, owners, root}).verify(ctx, tx, tenant)
}

// rosterProofs 对应锁内核准的本人及同公司原号。
type rosterProofs struct {
	proofs []*ent.HcmPerEvidence           // 原核对命令写入的依据
	owners map[int64]*ent.HcmPerStaffOwner // 首位认领
	root   string                          // 原键经归属核实后对应的当前根
}

// verify 同一证据恰好关联一个通过的原册核对。
func (b rosterProofs) verify(ctx context.Context, tx *ent.Tx, tenant int64) ([]perstore.StaffWork, error) {
	ids := make([]int64, 0, len(b.proofs))
	for _, p := range b.proofs {
		ids = append(ids, p.ID)
	}
	reviews, err := tx.HcmPerReview.Query().Where(r.TenantID(tenant), r.Kind("OLD_STAFF"), r.ProofIDIn(ids...)).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	// 拒绝复用同一个证据的多次认领。
	checks := map[int64]*ent.HcmPerReview{}
	for _, c := range reviews {
		if c.ProofID == nil || checks[*c.ProofID] != nil {
			return nil, orgfacts.ErrConflict
		}
		checks[*c.ProofID] = c
	}
	return b.confirmed(checks)
}

// confirmed 拒绝缺号、重复号和核对命令被换挂。
func (b rosterProofs) confirmed(checks map[int64]*ent.HcmPerReview) ([]perstore.StaffWork, error) {
	seen := map[int64]bool{}
	var out []perstore.StaffWork
	for _, p := range b.proofs {
		var q RosterClaim
		if seen[p.Edition] || json.Unmarshal(p.Basis, &q) != nil || !q.authentic(p, b.owners[p.Edition], checks[p.ID]) {
			return nil, orgfacts.ErrConflict
		}
		seen[p.Edition] = true
		// 期间仍由共用 StaffLookup 核查重叠、末日和最近一份旧号。
		out = append(out, perstore.StaffWork{TenantID: q.TenantID, Company: q.Company, Root: b.root, OriginalSubject: q.Subject, Number: q.Number, Period: q.Period, Confirmed: true})
	}
	return out, nil
}

// matchesOwner 按原号主的全部身份列回查，禁止换公司、换原主体或换证据键。
func (q RosterClaim) matchesOwner(o *ent.HcmPerStaffOwner) bool {
	return o != nil && o.TenantID == q.TenantID && o.RevisionID == q.RevisionID && o.ProofKey == q.Proof && o.StaffNo == q.Number && o.SubjectKey == q.Subject && o.CompanyKey == q.Company
}

// authentic 已核号主、原始期间、两位核对人以及回查凭据不能单独更换。
func (q RosterClaim) authentic(p *ent.HcmPerEvidence, o *ent.HcmPerStaffOwner, c *ent.HcmPerReview) bool {
	if !q.matchesOwner(o) || !q.valid() || !q.signedBy(c) {
		return false
	}
	raw, err := json.Marshal(q)
	return err == nil && sumText(raw) == p.Digest && p.Digest == c.BasisDigest && p.RevisionID == q.RevisionID && p.BookID == c.BookID &&
		p.CommandID == *c.CheckCommandID && p.MemberID == *c.CheckMemberID && p.BindingID == *c.CheckBindingID && p.ActorKey == q.CheckedBy
}
