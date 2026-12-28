// 交接依据只追加。相同的证明号不能覆盖另一份办理事实。
package data

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// FollowupNote 无业务结论变化的说明，不生成新的交接版或下游投递。
type FollowupNote struct {
	Tenant   int64         // 企业
	Book     int64         // 原账
	Followup int64         // 被说明的原事项
	Actor    FollowupActor // 当前核准的记录身份
	Key      string        // 本次说明凭据号
	Proof    string        // 受控引用
}

// AddFollowupNote 同一事项同说明号重放仅允许原始内容。
func AddFollowupNote(ctx context.Context, tx *ent.Tx, n FollowupNote) error {
	if !n.Actor.valid() || !validFollowupKey(n.Key) || !perstore.FollowupRef(n.Proof) {
		return roles.ErrInvalid
	}
	if err := lockStaffTenant(ctx, tx, n.Tenant); err != nil {
		return err
	}
	f, err := tx.HcmPerFollowup.Query().Where(hcmperfollowup.TenantID(n.Tenant), hcmperfollowup.BookID(n.Book), hcmperfollowup.ID(n.Followup)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	// 纯说明不替代已核结论。
	p := dailyProof{item: f, actor: n.Actor, kind: "NOTE", key: n.Key, basis: map[string]any{"proof": n.Proof}}
	return p.record(ctx, tx)
}

// RegistrationOwners 批量读取每个事项登记证据中的责任人身份，缺项返回零值。
func RegistrationOwners(ctx context.Context, tx *ent.Tx, tenant, book int64, ids []int64) (map[int64]FollowupOwner, error) {
	out := map[int64]FollowupOwner{}
	if tx == nil || len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.HcmPerEvidence.Query().Where(hcmperevidence.TenantID(tenant), hcmperevidence.BookID(book),
		hcmperevidence.FollowupIDIn(ids...), hcmperevidence.ProofKind("REGISTER")).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		owner := FollowupOwner{Member: row.MemberID, Binding: row.BindingID, Key: row.ActorKey}
		if !owner.valid() {
			continue
		}
		// 只取最早登记记录，避免后续版本覆盖原责任身份。
		if prior, ok := out[followupID(row.FollowupID)]; !ok || prior.Binding == 0 {
			out[followupID(row.FollowupID)] = owner
		}
	}
	return out, nil
}

// RegistrationOwner 读取单事项登记时的责任人身份。
func RegistrationOwner(ctx context.Context, tx *ent.Tx, tenant, book, followup int64) (FollowupOwner, error) {
	owners, err := RegistrationOwners(ctx, tx, tenant, book, []int64{followup})
	if err != nil {
		return FollowupOwner{}, err
	}
	return owners[followup], nil
}

// dailyProof 版本归属于具体原事项。受控引用和核实版本写入不可改写的凭据。
type dailyProof struct {
	item  *ent.HcmPerFollowup // 原项
	actor FollowupActor       // 实际核实人
	kind  string              // 关联事项
	key   string              // 证明去重键
	basis map[string]any      // 本次受控依据
}

// record 同一证明只记一次，异义重发拒绝。
func (p dailyProof) record(ctx context.Context, tx *ent.Tx) error {
	raw, err := json.Marshal(p.basis)
	if err != nil {
		return err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	return p.compare(ctx, tx, raw, digest)
}

// compare 同项同类别同键不受命令重试影响。
func (p dailyProof) compare(ctx context.Context, tx *ent.Tx, raw []byte, digest string) error {
	f := p.item
	prev, err := tx.HcmPerEvidence.Query().Where(hcmperevidence.TenantID(f.TenantID), hcmperevidence.BookID(f.BookID),
		hcmperevidence.FollowupID(f.ID), hcmperevidence.ProofKind(p.kind), hcmperevidence.ProofKey(p.key)).Only(ctx)
	if ent.IsNotFound(err) {
		return p.insert(tx, raw, digest).Exec(ctx)
	}
	if err != nil {
		return err
	}
	// 同键异载荷必须退回，不覆盖原证据。
	if prev.Digest != digest {
		return roles.ErrConflict
	}
	return nil
}

// insert 事件键区分各项证明，避免同一修订同日多行误撞。
func (p dailyProof) insert(tx *ent.Tx, raw []byte, digest string) *ent.HcmPerEvidenceCreate {
	f := p.item
	event := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d/%s/%s", f.ID, p.kind, p.key))))
	return p.actor.evidence(tx).SetTenantID(f.TenantID).SetBookID(f.BookID).SetRevisionID(f.RevisionID).
		SetEventKey(event).SetEdition(f.Edition).SetFollowupID(f.ID).SetProofKind(p.kind).SetProofKey(p.key).SetBasis(raw).SetDigest(digest)
}
