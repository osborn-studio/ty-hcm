// 旧件迁出时已经封读，不能重开用途。只按唯一原映射补发到期清除代次。
package data

import (
	"context"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmperarchivemap"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
)

// archiveSource 核对迁出事务登记的指令、人员和原凭据。原引用与当前账套及摘要必须一致。
const archiveSource = `EXISTS (
 SELECT FROM hcm_per_archive_map m
 JOIN hcm_per_secret s ON (s.tenant_id,s.id,s.item,s.digest,s.command_id)
   =(m.tenant_id,m.secret_id,m.field_code,m.original_digest,m.command_id)
 JOIN hcm_per_person p ON (p.tenant_id,p.id)=(s.tenant_id,s.person_id)
 JOIN hcm_command c ON (c.tenant_id,c.id)=(m.tenant_id,m.command_id)
 WHERE (m.tenant_id,m.secret_id,m.field_code,p.person_key,c.book_id)=
 (hcm_per_retention.tenant_id,hcm_per_retention.secret_id,hcm_per_retention.scope_key,hcm_per_retention.subject_key,hcm_per_retention.book_id)
 AND m.state='MOVED' AND m.proof_ref<>'' AND m.edition>0 AND s.erase_state='SEALED'
 AND s.cipher IS NOT NULL AND s.object_key IS NULL AND s.purged_at IS NULL AND s.erase_epoch IN (0,1)
 AND ((m.object_kind='FILE' AND EXISTS (SELECT FROM hcm_file_ref f
 WHERE (f.tenant_id,f.id,f.book_id,f.content_digest)=(m.tenant_id,m.row_id,c.book_id,m.original_digest)
 AND left(f.slot_key,4)='PER_' AND f.removed_at IS NULL))
 OR (m.object_kind='ARTIFACT' AND EXISTS (SELECT FROM hcm_per_artifact a
 WHERE (a.tenant_id,a.id,a.book_id,a.digest)=(m.tenant_id,m.row_id,c.book_id,m.original_digest)
 AND a.state='ISSUED' AND a.archive_ref IS NOT NULL))))`

// archiveFacts 普通申请或工作不使用迁出期限。只批量读取符合已封闭原用途的编号。
func (f *retentionBatch) archiveFacts(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerRetention) error {
	var ids []int64
	for _, v := range rows {
		if archivedUse(v) {
			ids = append(ids, v.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	found, err := tx.HcmPerRetention.Query().Where(u.TenantID(f.tenant), u.IDIn(ids...), func(q *sql.Selector) { q.Where(sql.ExprP(archiveSource)) }).IDs(ctx)
	if err != nil {
		return err
	}
	// 只允许已有原件映射的这一份，不从同一人的其他档案借用到期事实。
	f.archived = make(map[int64]bool, len(found))
	for _, id := range found {
		f.archived[id] = true
	}
	return nil
}

// archivedUse 原迁出用途从创建时即已封闭，无原单或工作可借用。
func archivedUse(v *ent.HcmPerRetention) bool {
	return v.CaseID == nil && v.EmploymentID == nil && v.ProfileID == nil && v.State == "CLOSED" && v.ClosedAt != nil &&
		v.DueAt != nil && v.FromAt.Before(*v.DueAt) && v.Version == 1
}

// bindArchive 锁定唯一的迁出凭据，不把普通新件或拆件映射视作旧件。
func (p *purgeTxn) bindArchive(ctx context.Context) error {
	if p.row.EraseState != "SEALED" && p.row.EraseState != "PURGED" {
		return nil
	}
	// 仅在资料锁后核实本件，不能按人员或主体批量核销。
	k := p.key
	rows, err := p.HcmPerArchiveMap.Query().Where(m.TenantID(k.Tenant), m.SecretID(k.ID), m.ObjectKindIn("FILE", "ARTIFACT")).ForUpdate().All(ctx)
	if err != nil || len(rows) > 1 {
		return errSecret
	}
	if len(rows) == 0 {
		if k.Epoch == 0 {
			return errSecret
		}
		return nil
	}
	a := rows[0]
	// 已清回执只供恢复重放核对，不能据此创建新代次。
	if !p.matchesArchive(a) {
		return errSecret
	}
	p.archive = a
	return nil
}

// matchesArchive 密文与原件必须属于同一份迁出指令和封存阶段。
func (p *purgeTxn) matchesArchive(a *ent.HcmPerArchiveMap) bool {
	r := p.row
	if r.CommandID == nil || *r.CommandID != a.CommandID || r.PersonID == nil || r.ObjectKey != nil || a.ProofRef == "" ||
		a.FieldCode != r.Item || a.OriginalDigest != r.Digest || !digestCode.MatchString(r.Digest) || a.Edition <= 0 {
		return false
	}
	return a.State == "MOVED" && r.EraseState == "SEALED" && r.EraseEpoch <= 1 ||
		a.State == "CLEARED" && r.EraseState == "PURGED" && r.EraseEpoch == 1
}

// clearArchive 在同一次清除事务内核销已锁映射，任何回执错误都由调用方回滚。
func (p *purgeTxn) clearArchive(ctx context.Context) error {
	if p.archive == nil {
		return nil
	}
	n, err := p.HcmPerArchiveMap.Update().Where(m.ID(p.archive.ID), m.TenantID(p.key.Tenant), m.SecretID(p.key.ID), m.State("MOVED")).SetState("CLEARED").Save(ctx)
	if err != nil || n != 1 {
		return errSecretFault
	}
	return nil
}

// archiveReplay 封闭迁出件没有撤权前一版，不得伪造普通用途撤权或跳过原映射。
func (p *purgeTxn) archiveReplay(rows []*ent.HcmPerRetention, proof RestoreProof) error {
	if len(rows) != 1 || !archivedUse(rows[0]) || rows[0].ScopeKey != p.archive.FieldCode ||
		len(proof.Prior) != 0 || len(proof.Seal.Revoked) != 0 {
		return errSecret
	}
	return nil
}

// archiveDue 隔离回放也在原事务内重核期限、暂缓和清单。
func (p *purgeTxn) archiveDue(ctx context.Context) bool {
	plan, err := p.inspect(ctx)
	return err == nil && plan.ready
}

// archiveDeadline 沿用迁出时登记的原期限，不另起算。
func (f *retentionBatch) archiveDeadline(v *ent.HcmPerRetention) PurgeDecision {
	if v.DueAt.After(f.at) {
		return PurgeKeep
	}
	return PurgeExpired
}
