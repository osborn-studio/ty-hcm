// 首派和接手共用逐用途实时判定。核对只准从已办成的证件槽位建立独立副本。
package data

import (
	"context"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// permitCopies 全批先做逐份实时判定，每个人的整套原件获准后才能开始解密。
func (b *nameCopyBatch) permitCopies(ctx context.Context, tx *ent.Tx, in nameCopyRun) error {
	if tx == nil || in.repo.Keys == nil || in.repo.Keys.tenant != in.target.TenantID || in.review <= 0 || in.command <= 0 {
		return errSecret
	}
	if b.permitted == nil {
		if err := b.copyUses(ctx, tx, in.repo.Uses); err != nil {
			return err
		}
	}
	// 本案的每一件都要命中唯一原用途，不能借用其他工作留下的可读份额。
	doc := b.applied[in.person.ID]
	for _, file := range b.files[in.person.ID] {
		read := SecretRead{Ref: reference(b.secrets[file.Secret]), Book: doc.BookID, Scope: file.Scope, Purpose: "COPY", User: int64(in.repo.Session.UserID), Binding: in.target.OwnerBindingID}
		use := soleReadUse(read, b.permitted[file.Secret])
		if !copyUseMatches(doc, use) || !in.copyAllowed(ctx, tx, nameCopySource{doc, read, b.assets[file.ID], b.secrets[file.Secret]}) {
			return errSecret
		}
		targetGuard(tx, use)
	}
	return nil
}

// copyUses 已锁定的整套源密文一次参与计期，不能只查 OPEN 的原单用途中某一份。
func (b *nameCopyBatch) copyUses(ctx context.Context, tx *ent.Tx, guard UseGuard) error {
	var links []SecretLink
	for person, files := range b.files {
		if !b.has(person) {
			continue
		}
		for _, f := range files {
			links = append(links, reference(b.secrets[f.Secret]).Freeze())
		}
	}
	// 混件原文不具备单人复制授权，不能直接重封为某一人的副本。
	rows, err := guard.copyable(ctx, tx, links)
	if err != nil {
		return err
	}
	b.permitted = map[int64][]*ent.HcmPerRetention{}
	for _, u := range rows {
		b.permitted[u.SecretID] = append(b.permitted[u.SecretID], u)
	}
	return nil
}

// copyable 沿用读取端的完整锁内判定，且只接受已确认的单人证件。
func (g UseGuard) copyable(ctx context.Context, tx *ent.Tx, links []SecretLink) ([]*ent.HcmPerRetention, error) {
	scopes := g.Scopes
	if scopes == nil {
		return nil, errSecret
	}
	g.Scopes = func(ctx context.Context, tx *ent.Tx, links []SecretLink) (map[SecretLink]per.PurgeScope, error) {
		facts, err := scopes(ctx, tx, links)
		if err != nil {
			return nil, err
		}
		// 未拆分的混件不能整件带入新任务。
		for _, k := range links {
			if !facts[k].Covers(k.Item) || facts[k].Mixed {
				return nil, errSecret
			}
		}
		return facts, nil
	}
	return g.readable(ctx, tx, links)
}

// copyUseMatches 其他原单、工作或资料使用权不允许带入同名任务。
func copyUseMatches(d *ent.HcmPerDocket, u *ent.HcmPerRetention) bool {
	return u != nil && u.TenantID == d.TenantID && u.CaseID != nil && *u.CaseID == d.CaseID && u.SubjectKey != nil && *u.SubjectKey == d.SubjectKey &&
		u.CompanyKey != nil && *u.CompanyKey == d.CompanyKey && u.EmploymentID == nil && u.ProfileID == nil && usable(u)
}

// nameCopySource 仅限已经核实的原件槽位与受控 COPY 请求。
type nameCopySource struct {
	doc    *ent.HcmPerDocket // 已办成的入职单
	read   SecretRead        // 复制用途
	asset  *ent.HcmPerAsset  // 已核准的实际槽位
	secret *ent.HcmPerSecret // 已锁定密文
}

// copyAllowed 显式复制授权被拒不能回退。系统自动派单只认正式入职证件用途，普通可读或原事限定均不放行。
func (in nameCopyRun) copyAllowed(ctx context.Context, tx *ent.Tx, v nameCopySource) bool {
	d, r := v.doc, v.read
	if d.TenantID != in.target.TenantID || d.Kind != "ENTRY" || d.Stage != "APPLIED" || d.CaseID == in.target.CaseID || d.SubjectKey != in.person.PersonKey {
		return false
	}
	if in.repo.Authorize != nil {
		if r.User <= 0 || r.Binding <= 0 || int64(in.repo.Session.TenantID) != r.Ref.Tenant {
			return false
		}
		digest, err := in.repo.Authorize(ctx, tx, r)
		return err == nil && digestCode.MatchString(digest)
	}
	// 自动派发仅在给新核对行独立封装时适用，不赋予命令发起人阅读权。
	return in.automaticCopy(v)
}

// automaticCopy 只允许服务端在生成新核对行的同一事务中，按原入职单真实槽位建件。
func (in nameCopyRun) automaticCopy(v nameCopySource) bool {
	d, a, r := v.doc, v.asset, v.read
	if in.target.RevisionID <= 0 || in.target.MatchEpoch <= 0 || in.target.OwnerBindingID <= 0 || v.secret.CommandID == nil {
		return false
	}
	if in.target.Kind != "ENTRY" && in.target.Kind != "IDENTITY" && in.target.Kind != "REVIEW" {
		return false
	}
	scope := entryUse(d, *v.secret.CommandID, fmt.Sprintf("identity.photo/%s/%d", a.Category, a.Seq))
	return r.Scope == scope.Scope || r.Scope == issuedUse(d, *v.secret.CommandID, a.Category).Scope
}
