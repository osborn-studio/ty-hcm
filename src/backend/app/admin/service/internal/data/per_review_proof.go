// 核查引用除账套外，还须与本次修订、实际核查身份和代理一致。
package data

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	evidence "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// reviewProofScope 来自同一命令已复核的核查人和修订，不接受客户端自报身份。
type reviewProofScope struct {
	tenant    int64  // 所属企业
	book      int64  // 办理账套
	revision  int64  // 当前修订
	member    int64  // 实际核查成员
	binding   int64  // 当前绑定
	actor     string // 实际自然人
	principal string // 被代理人
}

// verify 按主键一次锁定相关凭据，逐件用途、当前权限及展示事实由原件服务另验。
func (k reviewProofScope) verify(ctx context.Context, tx *ent.Tx, ids ...int64) error {
	principal := evidence.PrincipalKeyIsNil()
	if k.principal != "" {
		principal = evidence.PrincipalKey(k.principal)
	}
	// 同一份证据可覆盖多个项目，比较去重后的完整集合。
	keys := slices.Clone(ids)
	slices.Sort(keys)
	keys = slices.Compact(keys)
	rows, err := tx.HcmPerEvidence.Query().Where(evidence.TenantID(k.tenant), evidence.BookID(k.book), evidence.RevisionID(k.revision),
		evidence.MemberID(k.member), evidence.BindingID(k.binding), evidence.ActorKey(k.actor), principal, evidence.IDIn(keys...), evidence.EventKeyNotIn("PROXY_SAVE", "PROXY_SUBMIT", "ENTRY_REVISE")).
		Order(ent.Asc(evidence.FieldID)).ForShare().IDs(ctx)
	if err == nil && (len(keys) == 0 || !slices.Equal(keys, rows)) {
		return roles.ErrConflict
	}
	return err
}

// NameEvidence 将 0021 的核看凭据绑定到本次实际候选，不能以同一修订同一核对人替代。
type NameEvidence struct {
	Check      perstore.NameCheck // 已核候选的实际授权、核实意见、证明和展示状态
	Tenant     int64              // 当前企业
	Book       int64              // 办理账套
	Revision   int64              // 业务修订
	Review     int64              // 单一候选的核查号
	Generation int32              // 核查代次
	Candidate  int64              // 核查对应的原档
	Version    int64              // 当时原档版本
	Epoch      int64              // 冻结组代
	Digest     string             // 完整候选摘要
	Proof      int64              // 已核同修订及实际人的证据编号
}

// NameProofCheck 由 0021 在同一事务比对被查看候选及逐件证明，缺少接入时不允许提交。
type NameProofCheck func(context.Context, *ent.Tx, NameEvidence) error

// verifyName 先查本次证据归属，再向受控资料层提供完整候选定位。
func (k reviewProofScope) verifyName(ctx context.Context, tx *ent.Tx, in NameCommand) error {
	c := in.Check
	if err := k.verify(ctx, tx, c.Proof); err != nil {
		return err
	}
	if in.ProofFor == nil {
		return roles.ErrForbidden
	}
	proof := NameEvidence{Check: c, Tenant: k.tenant, Book: k.book, Revision: k.revision, Review: in.Review, Generation: in.Generation,
		Candidate: c.Candidate, Version: c.Version, Epoch: in.Set.Epoch, Digest: c.Set, Proof: c.Proof}
	return in.ProofFor(ctx, tx, proof)
}
