// 经办补证单独密封，只向下一代获权核对人交付对应候选的依据。
package data

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// NameSupplementWrite 退补任务、候选与实际经办逐一核对后才可落库。
type NameSupplementWrite struct {
	Actor   flow.Actor       // 现任经办
	Command *ent.HcmCommand  // 当前补证受理
	Reviews map[int64]int64  // 候选到原核对行
	Notes   map[int64]string `json:"-"` // 候选对应的依据
}

// Save 整组说明一次密封，凭据只记候选、任务对应关系，永不复制说明。
func (in NameSupplementWrite) Save(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) error {
	body, err := json.Marshal(in.Notes)
	if err != nil {
		return err
	}
	defer clear(body)
	ref, err := perstore.RecordReason(ctx, tx, in.Command, string(body))
	if err != nil {
		return err
	}
	raw, err := json.Marshal(in.Reviews)
	if err != nil {
		return err
	}
	// 只供下一代同一修订打开，不改变相关申请或审批进度。
	a := in.Actor
	return tx.HcmPerEvidence.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).SetCommandID(in.Command.ID).
		SetEventKey("NAME_SUPPLEMENT").SetEdition(d.MatchEpoch + 1).SetMemberID(int64(a.MemberID)).SetBindingID(a.BindingID).SetActorKey(a.PersonKey).
		SetReasonRef(ref).SetBasis(raw).SetDigest(sumText(raw)).Exec(ctx)
}

// nameSupplementRef 打开和签署绑定的补证定位。
type nameSupplementRef struct {
	Evidence int64 // 经办提交的独立证据
	Command  int64 // 本次补证命令
	Note     int64 // 受控说明
	Review   int64 // 前代退补任务
}

// supplementRef 仅在当前代、当前候选已补交时返回，变更依据必须重开详情。
func (p NamePacket) supplementRef(ctx context.Context, tx *ent.Tx) (*nameSupplementRef, error) {
	v := p.Route
	row, err := tx.HcmPerEvidence.Query().Where(e.TenantID(v.Tenant), e.BookID(v.Book), e.RevisionID(v.Revision), e.EventKey("NAME_SUPPLEMENT"), e.Edition(int64(v.Generation))).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	var refs map[int64]int64
	if err != nil || row.ReasonRef == nil || json.Unmarshal(row.Basis, &refs) != nil {
		return nil, roles.ErrConflict
	}
	raw, err := json.Marshal(refs)
	if err != nil || sumText(raw) != row.Digest {
		return nil, roles.ErrConflict
	}
	// 未退补的同组其他人不出示该件。
	review := refs[p.Command.Check.Candidate]
	if review == 0 {
		return nil, nil
	}
	return &nameSupplementRef{row.ID, row.CommandID, *row.ReasonRef, review}, nil
}

// supplementText 只有本候选详情核权成功后才取其对应说明，不把本组其他人的说明带出。
func (p NamePacket) supplementText(ctx context.Context, tx *ent.Tx, ref *nameSupplementRef) (string, error) {
	if ref == nil {
		return "", nil
	}
	d := &ent.HcmPerDocket{TenantID: p.Route.Tenant, BookID: p.Route.Book}
	notes, err := perstore.NameNotes(ctx, tx, d, map[int64]int64{ref.Note: ref.Command})
	if err != nil {
		return "", err
	}
	var basis map[int64]string
	if json.Unmarshal([]byte(notes[ref.Note]), &basis) != nil || basis[p.Command.Check.Candidate] == "" {
		return "", roles.ErrConflict
	}
	return basis[p.Command.Check.Candidate], nil
}
