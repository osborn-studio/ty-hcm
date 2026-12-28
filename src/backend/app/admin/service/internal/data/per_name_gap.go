// 退补仅记录无图依据、当时可核实的事实和原因，不能充当核对人已验读的凭证。
package data

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// supplement 只接明确的待补证意见，内部缺证判定不能将异人意见自动转成退补。
func (k NameCommand) supplement() bool {
	c := k.Check
	photo := candidatePhotoState(k.Set, c.Candidate)
	return c.Verdict == "SUPPLEMENT" && !c.Viewed && !c.NewID && c.MissingProof && c.Reason > 0 && c.Proof > 0 && (photo == "NEVER" || photo == "PURGED")
}

// gapProof 即使无法出示新证，也须复查当前来源、照片状态、期间授权和实际缺件证据。
func (p NamePacket) gapProof(ctx context.Context, tx *ent.Tx) (NamePhotoProof, error) {
	k := p.Command
	if k.CanViewName() != nil || k.currentName(ctx, tx, p.Route) != nil {
		return NamePhotoProof{}, roles.ErrForbidden
	}
	f, err := p.Repo.granted(ctx, tx, p.Route, per.OriginalSet{})
	if err != nil || f.grant.Group != k.Check.Set || !f.live(ctx) {
		return NamePhotoProof{}, roles.ErrForbidden
	}
	f.guardCommit()
	// 只接受有明确未收或清除依据的候选，现有原件无权看仍须转办。
	proof, err := NamePhotoProofFor(ctx, tx, NamePhotoGroup{Set: k.Set, Query: p.Query, At: k.At}, k.Check.Candidate)
	if err != nil || !proof.MissingProof || proof.Available {
		return NamePhotoProof{}, roles.ErrConflict
	}
	proof.history = nil
	return proof, nil
}

// gapSeal 与普通结论同样绑定本代意见、候选、说明和真实来源，单独记缺证事实。
func (p NamePacket) gapSeal(ctx context.Context, tx *ent.Tx, v NameEvidence) (nameSeal, error) {
	proof, err := p.gapProof(ctx, tx)
	if err != nil {
		return nameSeal{}, err
	}
	raw, err := json.Marshal([]any{p.Route, p.Command.Command, p.Command.Expected, v, proof})
	if err != nil {
		return nameSeal{}, err
	}
	return nameSeal{Review: v.Review, Candidate: v.Candidate, Version: v.Version, Digest: sumText(raw), Gap: &proof}, nil
}

// HasNameDocument 退补时未另交证件的，只能复用本修订原先独立提交的本人证件。
func HasNameDocument(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) bool {
	files, err := profileNameDocument(ctx, tx, d)
	return err == nil && len(files) == 1
}
