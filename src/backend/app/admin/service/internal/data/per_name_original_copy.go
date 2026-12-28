// 首次同名派发把候选已办成证件复制为本任务独立原件，旧件和其他用途不开放给核对人。
package data

import (
	"context"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// nameCopyBatch 一次装载整组来源，避免逐候选查询数据库。
type nameCopyBatch struct {
	files   map[int64]per.Original
	docs    map[int64]*ent.HcmPerDocket
	applied map[int64]*ent.HcmPerDocket // 已核准的原名册
	missing map[int64]string            // 逐人核实的缺件状态
	assets  map[int64]*ent.HcmPerAsset
	secrets map[int64]*ent.HcmPerSecret
	uses    []*ent.HcmPerRetention
}

// loadNameCopyBatch 只取候选已办成单中仍有效的证件原件。
func loadNameCopyBatch(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, people []*ent.HcmPerPerson) (*nameCopyBatch, error) {
	ids := make([]int64, 0, len(people))
	for _, person := range people {
		ids = append(ids, person.ID)
	}
	docs, err := tx.HcmPerDocket.Query().Where(d.TenantID(row.TenantID), d.KindIn("ENTRY", "REVIEW"), d.Stage("APPLIED"), d.PersonIDIn(ids...)).Order(ent.Asc(d.FieldRevisionID)).All(ctx)
	if err != nil {
		return nil, err
	}
	b := &nameCopyBatch{files: map[int64]per.Original{}, docs: map[int64]*ent.HcmPerDocket{}, applied: map[int64]*ent.HcmPerDocket{}, missing: map[int64]string{}}
	b.selectFiles(docs)
	if err = b.lockSources(ctx, tx, row.TenantID); err != nil {
		return nil, err
	}
	return b, b.photoHistory(ctx, tx, row.TenantID)
}

// selectFiles 同一候选有多份办成单时只取最新原档，多槽位证件仍保持完整单件。
func (b *nameCopyBatch) selectFiles(docs []*ent.HcmPerDocket) {
	for _, doc := range docs {
		if doc.PersonID != nil {
			b.applied[*doc.PersonID] = doc
		}
		set, err := DocketOriginals(doc)
		if doc.PersonID == nil || err != nil || len(set.Files) != 1 {
			continue
		}
		b.docs[*doc.PersonID] = doc
		b.files[*doc.PersonID] = set.Files[0]
	}
}

// state 候选旧件可用为 AVAILABLE；有旧件依据但已清除为 PURGED；办成单从未收件为 NEVER。
func (b *nameCopyBatch) state(person int64) string {
	if b.has(person) {
		return "AVAILABLE"
	}
	return b.missing[person]
}

// photoHistory 批量重查原单和人员名下的证件密文，禁用、封闭、读取失败均不能推断为已清除。
func (b *nameCopyBatch) photoHistory(ctx context.Context, tx *ent.Tx, tenant int64) error {
	var people, cases, refs []int64
	owners := map[int64]int64{}
	for person, doc := range b.applied {
		people = append(people, person)
		cases = append(cases, doc.CaseID)
		owners[doc.CaseID] = person
		refs = append(refs, b.files[person].Secret)
	}
	if len(people) == 0 {
		return nil
	}
	// 不读证件内容，只取清除凭据和原始归属。
	rows, err := photoStates(ctx, tx.HcmPerSecret.Query().Where(s.TenantID(tenant), s.Item("ASSET"), s.Or(s.PersonIDIn(people...), s.CaseIDIn(cases...), s.IDIn(refs...))))
	if err != nil {
		return err
	}
	b.classifyMissing(rows, owners)
	return nil
}

// photoStates 批量核清除终态与密文载体是否一致，不把证件密文读入核对服务。
func photoStates(ctx context.Context, q *ent.HcmPerSecretQuery) ([]*ent.HcmPerSecret, error) {
	rows, err := q.Clone().Select(s.FieldID, s.FieldPersonID, s.FieldCaseID, s.FieldEraseState, s.FieldEraseEpoch, s.FieldPurgedAt).All(ctx)
	if err != nil {
		return nil, err
	}
	var purged []int64
	for _, r := range rows {
		if r.EraseState == "PURGED" {
			purged = append(purged, r.ID)
		}
	}
	if len(purged) == 0 {
		return rows, nil
	}
	// 仍有密文或对象地址时，清除日期不足以证明已清。
	residual, err := q.Where(s.IDIn(purged...), s.Or(s.CipherNotNil(), s.ObjectKeyNotNil())).Exist(ctx)
	if err != nil || residual {
		return nil, roles.ErrConflict
	}
	return rows, nil
}

// classifyMissing 未收须有已办成的名册，清除须有对应的终态与完成时间。
func (b *nameCopyBatch) classifyMissing(rows []*ent.HcmPerSecret, owners map[int64]int64) {
	byPerson := map[int64][]*ent.HcmPerSecret{}
	for _, row := range rows {
		if row.PersonID != nil {
			byPerson[*row.PersonID] = append(byPerson[*row.PersonID], row)
		}
		if row.CaseID != nil {
			person := owners[*row.CaseID]
			byPerson[person] = append(byPerson[person], row)
		}
	}
	// 模板内有原件引用而密文缺失时不推断为从未收取。
	for person, doc := range b.applied {
		if !b.has(person) {
			b.missing[person] = archivePhotoState(doc, b.files[person], byPerson[person])
		}
	}
}

// archivePhotoState 只有完整清除凭据或明确无照片的核准旧档可使用无照片例外。
func archivePhotoState(doc *ent.HcmPerDocket, file per.Original, rows []*ent.HcmPerSecret) string {
	var form struct {
		Originals per.OriginalSet // 原单登记件
	}
	if json.Unmarshal(doc.Form, &form) != nil || len(form.Originals.Files) > 0 && file.Secret == 0 {
		return ""
	}
	// 每项都必须有清除终态，且原单指向的那一件不可缺失。
	seen := file.Secret == 0
	for _, row := range rows {
		if row.EraseState != "PURGED" || row.PurgedAt == nil || row.EraseEpoch <= 0 {
			return ""
		}
		seen = seen || file.Secret == row.ID
	}
	if !seen {
		return ""
	}
	if len(rows) > 0 {
		return "PURGED"
	}
	return "NEVER"
}

// lockSources 原件、密文和用途一次锁定，后续只在内存逐项复核归属。
func (b *nameCopyBatch) lockSources(ctx context.Context, tx *ent.Tx, tenant int64) error {
	var assetIDs, secretIDs []int64
	for _, file := range b.files {
		assetIDs = append(assetIDs, file.ID)
		secretIDs = append(secretIDs, file.Secret)
	}
	if len(assetIDs) == 0 {
		return nil
	}
	// 先锁仍有效的资产行，再锁密文与用途份额。
	assets, err := tx.HcmPerAsset.Query().Where(a.TenantID(tenant), a.IDIn(assetIDs...), a.SupersededAtIsNil()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	// 密文或用途不可用时本批不能复制，须另核清除凭据。
	secrets, uses, err := lockNameSecrets(ctx, tx, tenant, secretIDs)
	if err != nil {
		return err
	}
	b.assets, b.secrets, b.uses = mapAssets(assets), mapSecrets(secrets), uses
	return nil
}

// lockNameSecrets 已清除、删除中或无密文的来源不能复制到新任务。
func lockNameSecrets(ctx context.Context, tx *ent.Tx, tenant int64, ids []int64) ([]*ent.HcmPerSecret, []*ent.HcmPerRetention, error) {
	secrets, err := tx.HcmPerSecret.Query().Where(s.TenantID(tenant), s.IDIn(ids...), s.EraseState("OPEN"), s.EraseEpoch(0),
		s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).ForUpdate().All(ctx)
	if err != nil {
		return nil, nil, err
	}
	uses, err := tx.HcmPerRetention.Query().Where(u.TenantID(tenant), u.SecretIDIn(ids...), u.State("OPEN")).ForUpdate().All(ctx)
	return secrets, uses, err
}

// mapAssets 按不可变原件号索引本批来源。
func mapAssets(rows []*ent.HcmPerAsset) map[int64]*ent.HcmPerAsset {
	out := make(map[int64]*ent.HcmPerAsset, len(rows))
	for _, row := range rows {
		out[row.ID] = row
	}
	return out
}

// mapSecrets 按密文号索引本批来源。
func mapSecrets(rows []*ent.HcmPerSecret) map[int64]*ent.HcmPerSecret {
	out := make(map[int64]*ent.HcmPerSecret, len(rows))
	for _, row := range rows {
		out[row.ID] = row
	}
	return out
}

// has 只有完整旧件来源才声明候选照片可核看。
func (b *nameCopyBatch) has(person int64) bool {
	file, ok := b.files[person]
	asset, secret := b.assets[file.ID], b.secrets[file.Secret]
	doc := b.docs[person]
	return ok && asset != nil && secret != nil && doc != nil && b.sourceUse(doc, file) != nil
}

// sourceUse 旧件必须仍属于候选、原办成单和登记用途，且未过实际读取期限。
func (b *nameCopyBatch) sourceUse(doc *ent.HcmPerDocket, file per.Original) *ent.HcmPerRetention {
	for _, use := range b.uses {
		if use.SecretID == file.Secret && use.CaseID != nil && *use.CaseID == doc.CaseID && use.ScopeKey == file.Scope && usable(use) {
			return use
		}
	}
	return nil
}

// nameCopyRun 单个候选副本复制的目标、人员和命令定位。
type nameCopyRun struct {
	repo    SecretRepo        // 资料仓储
	target  *ent.HcmPerDocket // 目标原单
	person  *ent.HcmPerPerson // 候选人员
	review  int64             // 核对行
	command int64             // 命令
}

// copy 复制前逐项复核人员、单号、密文和原件对应关系。
func (b *nameCopyBatch) copy(ctx context.Context, tx *ent.Tx, in nameCopyRun) error {
	if !b.has(in.person.ID) || in.target == nil || in.person == nil {
		return roles.ErrConflict
	}
	// 原件、密文、人员、原单和用途必须仍一一对应。
	file, doc := b.files[in.person.ID], b.docs[in.person.ID]
	asset, secret := b.assets[file.ID], b.secrets[file.Secret]
	if asset.SecretID != secret.ID || doc.PersonID == nil || *doc.PersonID != in.person.ID || secret.CaseID == nil || *secret.CaseID != doc.CaseID ||
		secret.UID != file.UID || asset.Category != file.Category {
		return roles.ErrConflict
	}
	plain, err := in.repo.Keys.verify(secret)
	defer clear(plain)
	if err != nil {
		return err
	}
	// 解密后只为本次候选和核对行保存一份独立副本。
	return b.saveCopy(ctx, tx, in.repo, nameCopyInput{target: in.target, person: in.person, doc: doc, asset: asset, file: file,
		plain: plain, review: in.review, command: in.command})
}

// nameCopyInput 一次复制只携带本任务必需的服务端定位。
type nameCopyInput struct {
	target  *ent.HcmPerDocket
	person  *ent.HcmPerPerson
	doc     *ent.HcmPerDocket
	asset   *ent.HcmPerAsset
	file    per.Original
	plain   []byte
	review  int64
	command int64
}

// saveCopy 新用途只覆盖当前候选和当前核对行，版次从独立副本的 1 开始。
func (b *nameCopyBatch) saveCopy(ctx context.Context, tx *ent.Tx, r SecretRepo, in nameCopyInput) error {
	d := in.target
	use := SecretUse{Tenant: d.TenantID, Book: d.BookID, Case: d.CaseID, Person: in.person.ID, Command: in.command,
		Subject: in.person.PersonKey, Company: d.CompanyKey, Scope: fmt.Sprintf("name/%d", in.review)}
	ref, err := r.Write(ctx, tx, SecretWrite{Use: use, Item: "ASSET", Plain: in.plain})
	if err != nil {
		return err
	}
	a := in.asset
	return tx.HcmPerAsset.Create().SetTenantID(d.TenantID).SetSecretID(ref.ID).SetCategory(a.Category).SetSeq(a.Seq).SetEdition(1).
		SetFieldSet(a.FieldSet).SetFirstAt(a.FirstAt).SetSizeBytes(a.SizeBytes).Exec(ctx)
}
