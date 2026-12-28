// 责任人取自本事项不可变的登记与指派记录，原单接手不会改变其他事项。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// FollowupOwners 按登记顺序批量取各事项最后一次明确指派的身份。
func FollowupOwners(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, items []*ent.HcmPerFollowup) (map[int64]FollowupOwner, error) {
	initial := make(map[int64]int64)
	ids := make([]int64, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
		initial[item.ID] = item.OwnerMember
	}
	if len(ids) == 0 {
		return map[int64]FollowupOwner{}, nil
	}
	// 每条证据只适用于自己的事项版本，关闭或人工回执不改变责任。
	rows, err := tx.HcmPerEvidence.Query().Where(ev.TenantID(d.TenantID), ev.BookID(d.BookID), ev.FollowupIDIn(ids...), ev.ProofKindIn("REGISTER", "MANUAL_CHECK")).Order(ent.Asc(ev.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	return indexOwners(rows, initial)
}

// indexOwners 按证据顺序投影当前责任人，忽略与改派无关的人工核对。
func indexOwners(rows []*ent.HcmPerEvidence, initial map[int64]int64) (map[int64]FollowupOwner, error) {
	owners := make(map[int64]FollowupOwner)
	for _, row := range rows {
		id := followupID(row.FollowupID)
		owner, err := recordedOwner(row, initial[id])
		if err != nil {
			return nil, err
		}
		if owner.valid() {
			owners[id] = owner
		}
	}
	return owners, nil
}

// recordedOwner 旧登记仅在经办成员即原责任成员时采用当时的绑定，缺证不从当前身份猜测。
func recordedOwner(row *ent.HcmPerEvidence, member int64) (FollowupOwner, error) {
	var basis struct {
		Action string         `json:"action"` // 核对或指派动作
		Owner  *FollowupOwner `json:"owner"`  // 冻结的责任身份
	}
	if err := json.Unmarshal(row.Basis, &basis); err != nil {
		return FollowupOwner{}, err
	}
	// 改派必须明确指向新身份，其他人工证据不参与判定。
	if *row.ProofKind == "MANUAL_CHECK" {
		if basis.Action == "REASSIGN" && basis.Owner != nil {
			return *basis.Owner, nil
		}
		return FollowupOwner{}, nil
	}
	if basis.Owner == nil {
		basis.Owner = &FollowupOwner{Member: row.MemberID, Binding: row.BindingID, Key: row.ActorKey}
	}
	if basis.Owner.Member != member {
		return FollowupOwner{}, nil
	}
	return *basis.Owner, nil
}

// FollowupAssignment 指派人与接收人分别留证，原登记归属不可覆盖。
type FollowupAssignment struct {
	Previous FollowupOwner // 改派前责任人
	Next     FollowupOwner // 现责任人
	Actor    FollowupActor // 有权经办和命令
	Proof    string        // 本次指派依据
	At       time.Time     // 锁内时刻
}

// Save 沿用已锁原单和事项，按版本推进并在同一事务追加改派证据。
func (a FollowupAssignment) Save(ctx context.Context, tx *ent.Tx, row *ent.HcmPerFollowup) (*ent.HcmPerFollowup, error) {
	if !a.Next.valid() || !a.Actor.valid() || !perstore.FollowupRef(a.Proof) || a.At.IsZero() {
		return nil, roles.ErrInvalid
	}
	if a.Previous == a.Next || row.SupersededAt != nil {
		return nil, roles.ErrConflict
	}
	// 只推进并发版本，不改登记成员、结论、投递或者前件链。
	updated, err := tx.HcmPerFollowup.UpdateOneID(row.ID).Where(f.TenantID(row.TenantID), f.BookID(row.BookID), f.Version(row.Version), f.SupersededAtIsNil()).AddVersion(1).SetUpdatedAt(a.At).Save(ctx)
	if err != nil {
		return nil, err
	}
	proof := dailyProof{item: row, actor: a.Actor, kind: "MANUAL_CHECK", key: fmt.Sprintf("reassign-%d", a.Actor.Command),
		basis: map[string]any{"action": "REASSIGN", "previous": a.Previous, "owner": a.Next, "proof": a.Proof, "version": updated.Version}}
	return updated, proof.record(ctx, tx)
}
