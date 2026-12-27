// 公司旧号认领只在调用方事务内进行，权限、回避和原册证据由上游锁内核定。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// RosterClaim 是经独立 HR 对册的已离职人员历史认领，不可由客户端自证。
type RosterClaim struct {
	TenantID   int64           // 企业
	Company    string          // 原公司键
	Subject    string          // 首位号主的主体键
	Number     string          // 原样工号
	RevisionID int64           // 核对案的冻结修订
	Proof      string          // 原册及核对证据键
	Period     orgfacts.Period // 已核实的原工作起止
	PreparedBy string          // 经办 HR 的自然人根
	CheckedBy  string          // 独立 HR 的自然人根
	Verified   bool            // 已核准本人、旧号及期间
}

// valid 禁止空证据、本人核实及无法还原的原任职期间。
func (q RosterClaim) valid() bool {
	if !q.Verified || q.TenantID < 1 || q.RevisionID < 1 || q.PreparedBy == q.CheckedBy || q.Subject == q.PreparedBy || q.Subject == q.CheckedBy {
		return false
	}
	// 工号和各业务键不做静默替换。
	for _, raw := range []string{q.Company, q.Number, q.Subject, q.Proof, q.PreparedBy, q.CheckedBy} {
		if key, err := per.BusinessKey(raw); err != nil || key != raw {
			return false
		}
	}
	_, _, err := per.BusinessDates(q.Period, false)
	return err == nil
}

// lockStaffTenant 企业锁覆盖尚不存在的号主和序列，外层事务按统一锁序先取该锁。
func lockStaffTenant(ctx context.Context, tx *ent.Tx, tenant int64) error {
	if tx == nil || tenant < 1 {
		return orgfacts.ErrInvalid
	}
	_, err := tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(tenant)).ForUpdate().Only(ctx)
	return err
}

// ClaimRosterOwner 在同一企业内只允许原认领重放，发现异主先退回核对。
func ClaimRosterOwner(ctx context.Context, tx *ent.Tx, q RosterClaim) (*ent.HcmPerStaffOwner, error) {
	if !q.valid() {
		return nil, orgfacts.ErrInvalid
	}
	if err := lockStaffTenant(ctx, tx, q.TenantID); err != nil {
		return nil, err
	}
	return q.claimLocked(ctx, tx)
}

// claimLocked 原册认领先核存量标识，再写首位号主。
func (q RosterClaim) claimLocked(ctx context.Context, tx *ent.Tx) (*ent.HcmPerStaffOwner, error) {
	k := staffIdentity{tenant: q.TenantID, company: q.Company, number: q.Number, owner: q.Subject}
	if err := k.check(ctx, tx); err != nil {
		return nil, err
	}
	owner, err := q.reviewedRoster(ctx, tx)
	if err != nil {
		return nil, err
	}
	// 不影响旧号原主，若抬高了核准下限须立即暂停发放新号。
	if err = freezeAfterClaim(ctx, tx, owner); err != nil {
		return nil, err
	}
	return owner, nil
}

// recordOwner 认领键不含门店和账套。
func (q RosterClaim) recordOwner(ctx context.Context, client *ent.HcmPerStaffOwnerClient) (*ent.HcmPerStaffOwner, bool, error) {
	row, err := client.Query().Where(hcmperstaffowner.TenantID(q.TenantID),
		hcmperstaffowner.CompanyKey(q.Company), hcmperstaffowner.StaffNo(q.Number)).Only(ctx)
	if ent.IsNotFound(err) {
		row, err = client.Create().SetTenantID(q.TenantID).SetCompanyKey(q.Company).SetStaffNo(q.Number).
			SetSubjectKey(q.Subject).SetRevisionID(q.RevisionID).SetProofKey(q.Proof).Save(ctx)
		return row, true, err
	}
	// 已有认领不能随重传更换原主体、凭据或修订。
	if err == nil && (row.SubjectKey != q.Subject || row.RevisionID != q.RevisionID || row.ProofKey != q.Proof) {
		return nil, false, orgfacts.ErrConflict
	}
	return row, false, err
}
