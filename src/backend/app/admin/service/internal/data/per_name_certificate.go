// 同名证据逐件核对已展示的原件，用核查号、组代和实际意见绑定不可变证据。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"reflect"
)

// NamePacket 只在已锁定业务事务内使用，核看能力由 0021 提供。
type NamePacket struct {
	Repo    ViewRepo      // 0021 的实际核看
	Route   per.ViewRoute // 当前来源
	Command NameCommand   // 整组候选和本项意见
}

// viewed 逐件核对本人新证与本候选件，授权、用途及版次的任一变化都使旧证据失效。
func (p NamePacket) viewed(ctx context.Context, tx *ent.Tx) ([]string, error) {
	files, err := p.Command.NameOriginalSet(ctx, tx, p.Route)
	if err != nil {
		return nil, err
	}
	scopes := make([]string, 0, len(files))
	for _, file := range files {
		req := per.ViewRequest{Route: p.Route, Asset: file.ID, Edition: file.Edition}
		frame, err := p.Repo.current(ctx, tx, req)
		if err != nil || frame.digest != p.Command.Check.Set || len(frame.pieces) != 1 || frame.pieces[0].file != file {
			return nil, roles.ErrConflict
		}
		// 仅完整传送并确认展示才算核看完成。
		seen, err := frame.history(ctx, "")
		if err != nil || !frame.live(ctx) || frame.complete(seen) != nil {
			return nil, roles.ErrConflict
		}
		scopes = append(scopes, frame.scope)
	}
	return scopes, nil
}

// RequireViewed 与同意守卫相同的事务边界，只允许同名用途。
func (p NamePacket) RequireViewed(ctx context.Context, tx *ent.Tx, v per.ViewRoute) error {
	if v != p.Route {
		return roles.ErrConflict
	}
	_, err := p.viewed(ctx, tx)
	return err
}

// expected 已看本人新证和旧档才计算意见依据，拒绝用替代证据标志绕过原件。
func (p NamePacket) expected() NameEvidence {
	k := p.Command
	c, s := k.Check, k.Set
	c.Proof = 0
	c.Viewed, c.Allowed, c.NewID = true, true, true
	c.MissingProof, c.Register, c.Marker, c.History = false, false, false, false
	return NameEvidence{Check: c, Tenant: s.Tenant, Book: s.Book, Revision: s.Revision, Review: k.Review, Generation: k.Generation, Candidate: c.Candidate,
		Version: c.Version, Epoch: s.Epoch, Digest: c.Set}
}

// nameSeal 证据正文只保留不可逆的逐单签署摘要和候选定位，不复写姓名或号码。
type nameSeal struct {
	Review    int64  // 核查
	Candidate int64  // 原档
	Version   int64  // 原档版
	Digest    string // 当前核查的完整依据
}

// seal 按已经闭合的每份展示、实际人和当前意见形成受控证据。
func (p NamePacket) seal(ctx context.Context, tx *ent.Tx) (nameSeal, error) {
	v := p.expected()
	scopes, err := p.viewed(ctx, tx)
	if err != nil {
		return nameSeal{}, err
	}
	raw, err := json.Marshal([]any{p.Route, p.Command.Command, p.Command.Expected, v, scopes})
	if err != nil {
		return nameSeal{}, err
	}
	return nameSeal{v.Review, v.Candidate, v.Version, sumText(raw)}, nil
}

// Stamp 同一已核命令、实际人、修订和原档只能留下对应本次展示的证明。
func (p NamePacket) Stamp(ctx context.Context, tx *ent.Tx) (int64, error) {
	seal, err := p.seal(ctx, tx)
	if err != nil {
		return 0, err
	}
	raw, err := json.Marshal(seal)
	if err != nil {
		return 0, err
	}
	k, v, g := p.Command, p.Route, p.Command.Check.Grant
	// 保存真实身份，证据编号由数据库分配，不能从请求体指定。
	b := tx.HcmPerEvidence.Create().SetTenantID(v.Tenant).SetBookID(v.Book).SetRevisionID(v.Revision).SetCommandID(k.Command).
		SetMemberID(g.Member).SetBindingID(g.Binding).SetActorKey(g.Actor).SetReasonRef(k.Check.Reason).
		SetEdition(int64(v.Generation)).SetEventKey(fmt.Sprintf("name/%d/%d", k.Review, k.Command)).SetBasis(raw).SetDigest(seal.Digest)
	if g.Principal != "" {
		b.SetPrincipalKey(g.Principal)
	}
	row, err := b.Save(ctx)
	if err != nil {
		return 0, err
	}
	return row.ID, nil
}

// ProofFor reviewProofScope 已比对同修订同人，在这里再核对原件版本、候选、完整同名组和意见。
func (p NamePacket) ProofFor(ctx context.Context, tx *ent.Tx, v NameEvidence) error {
	id := v.Proof
	if id <= 0 || id != v.Check.Proof {
		return roles.ErrConflict
	}
	if !p.sameEvidence(v) {
		return roles.ErrConflict
	}
	seal, err := p.seal(ctx, tx)
	if err != nil {
		return err
	}
	// JSONB 读取时可能调整属性顺序，逐字段比对。
	k := p.Command
	row, err := tx.HcmPerEvidence.Query().Where(e.ID(id), e.TenantID(v.Tenant), e.BookID(v.Book), e.RevisionID(v.Revision),
		e.CommandID(k.Command), e.Edition(int64(v.Generation)), e.ReasonRef(k.Check.Reason), e.EventKey(fmt.Sprintf("name/%d/%d", k.Review, k.Command)),
		e.Digest(seal.Digest)).Only(ctx)
	var saved nameSeal
	if err != nil || json.Unmarshal(row.Basis, &saved) != nil || saved != seal {
		return roles.ErrConflict
	}
	return nil
}

// sameEvidence 证据号是留证后才取得的数据库主键，不参与原始意见摘要。
func (p NamePacket) sameEvidence(v NameEvidence) bool {
	v.Proof, v.Check.Proof = 0, 0
	return reflect.DeepEqual(v, p.expected())
}
