// 首次同名派发把候选已办成证件复制为本任务独立原件，旧件和其他用途不开放给核对人。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// nameCopyBatch 一次装载整组来源，避免逐候选查询数据库。
type nameCopyBatch struct {
	permitted map[int64][]*ent.HcmPerRetention // 事务内动态核准的源件用途，按密文归集
	openings  map[int64]nameOpening            // 名单办成链
	files     map[int64][]per.Original
	applied   map[int64]*ent.HcmPerDocket // 已核准的原名册
	missing   map[int64]string            // 逐人核实的缺件状态
	assets    map[int64]*ent.HcmPerAsset
	secrets   map[int64]*ent.HcmPerSecret
	uses      []*ent.HcmPerRetention
}

// loadNameCopyBatch 只取候选已办成单中仍有效的证件原件。
func loadNameCopyBatch(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, people []*ent.HcmPerPerson) (*nameCopyBatch, error) {
	docs, openings, err := nameArchives(ctx, tx, row.TenantID, people)
	if err != nil {
		return nil, err
	}
	b := &nameCopyBatch{openings: openings, files: map[int64][]per.Original{}, applied: map[int64]*ent.HcmPerDocket{}, missing: map[int64]string{}}
	b.selectFiles(docs)
	if err = b.lockSources(ctx, tx, row.TenantID); err != nil {
		return nil, err
	}
	return b, b.photoHistory(ctx, tx, row.TenantID)
}

// selectFiles 先按修订选定当前原档，再核验其完整槽位，缺件不得回退。
func (b *nameCopyBatch) selectFiles(docs []*ent.HcmPerDocket) {
	for _, doc := range docs {
		if doc.PersonID == nil {
			continue
		}
		person := *doc.PersonID
		if prev := b.applied[person]; prev == nil || prev.RevisionID < doc.RevisionID {
			b.applied[person] = doc
		}
	}
	// 同一份核准表单的正反面或所有资料页必须一起登记。
	for person, doc := range b.applied {
		set, _ := DocketOriginals(doc)
		b.files[person] = set.Files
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
	var people, cases []int64
	owners := map[int64]*ent.HcmPerDocket{}
	for person, doc := range b.applied {
		people = append(people, person)
		cases = append(cases, doc.CaseID)
		owners[doc.CaseID] = doc
	}
	_, refs := b.sourceIDs()
	if len(people) == 0 {
		return nil
	}
	// 不读证件内容，只取清除凭据和原始归属。
	rows, err := photoStates(ctx, tx.HcmPerSecret.Query().Where(s.TenantID(tenant), s.Item("ASSET"), s.Or(s.PersonIDIn(people...), s.CaseIDIn(cases...), s.IDIn(refs...))))
	if err != nil {
		return err
	}
	copies, err := isolateNameCopies(ctx, tx, owners, rows)
	if err == nil {
		b.classifyMissing(rows, owners, copies)
	}
	return err
}

// photoStates 批量核清除终态与密文载体是否一致，不把证件密文读入核对服务。
func photoStates(ctx context.Context, q *ent.HcmPerSecretQuery) ([]*ent.HcmPerSecret, error) {
	rows, err := q.Clone().Select(s.FieldID, s.FieldTenantID, s.FieldCommandID, s.FieldPersonID, s.FieldCaseID, s.FieldEraseState, s.FieldEraseEpoch, s.FieldPurgedAt).All(ctx)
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
func (b *nameCopyBatch) classifyMissing(rows []*ent.HcmPerSecret, owners map[int64]*ent.HcmPerDocket, copies map[int64]bool) {
	byPerson := map[int64][]*ent.HcmPerSecret{}
	for _, row := range rows {
		if row.PersonID != nil {
			byPerson[*row.PersonID] = append(byPerson[*row.PersonID], row)
		}
		if row.CaseID != nil && !copies[row.ID] && owners[*row.CaseID] != nil {
			person := *owners[*row.CaseID].PersonID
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

// archivePhotoState 有引用但未通过完整槽位核验的原单，不能按无照片处理。
func archivePhotoState(doc *ent.HcmPerDocket, files []per.Original, rows []*ent.HcmPerSecret) string {
	var form struct{ Originals per.OriginalSet }
	if json.Unmarshal(doc.Form, &form) != nil || len(form.Originals.Files) != len(files) {
		return ""
	}
	seen := map[int64]bool{}
	for _, row := range rows {
		if row.EraseState != "PURGED" || row.PurgedAt == nil || row.EraseEpoch <= 0 {
			return ""
		}
		seen[row.ID] = row.CaseID != nil && *row.CaseID == doc.CaseID
	}
	// 每一件都须有原单名下的清除终态。
	for _, file := range files {
		if !seen[file.Secret] {
			return ""
		}
	}
	if len(rows) > 0 {
		return "PURGED"
	}
	return "NEVER"
}

// sourceIDs 只取当前修订的所有原件和密文，不混合其他版本。
func (b *nameCopyBatch) sourceIDs() ([]int64, []int64) {
	var assetIDs, secretIDs []int64
	for _, files := range b.files {
		for _, file := range files {
			assetIDs = append(assetIDs, file.ID)
			secretIDs = append(secretIDs, file.Secret)
		}
	}
	return assetIDs, secretIDs
}

// lockSources 原件、密文和用途一次锁定，后续只在内存逐项复核归属。
func (b *nameCopyBatch) lockSources(ctx context.Context, tx *ent.Tx, tenant int64) error {
	assetIDs, secretIDs := b.sourceIDs()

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

// has 旧件整套核齐后才声明可核看，不能缺一面或少一页。
func (b *nameCopyBatch) has(person int64) bool {
	doc := b.applied[person]
	if doc == nil || doc.PersonID == nil || *doc.PersonID != person || len(b.files[person]) == 0 {
		return false
	}
	for _, file := range b.files[person] {
		if !b.validSource(doc, file) {
			return false
		}
	}
	return true
}

// validSource 复用原件查看的槽位、版次、范围和用途检查，并核对旧件所属原单。
func (b *nameCopyBatch) validSource(doc *ent.HcmPerDocket, file per.Original) bool {
	asset, secret := b.assets[file.ID], b.secrets[file.Secret]
	if asset == nil || secret == nil || secret.Item != "ASSET" || secret.UID != file.UID || secret.CaseID == nil || *secret.CaseID != doc.CaseID {
		return false
	}
	if secret.PersonID != nil && *secret.PersonID != *doc.PersonID {
		return false
	}
	piece := viewPiece{file: file, ref: reference(secret)}
	frame := &viewFrame{grant: per.ViewGrant{Route: per.ViewRoute{Case: doc.CaseID, Book: doc.BookID}}}
	return piece.matchAsset([]*ent.HcmPerAsset{asset}) && piece.matchUse(b.uses, frame)
}

// nameCopyRun 单个候选副本复制的目标、人员和命令定位。
type nameCopyRun struct {
	repo    SecretRepo        // 资料仓储
	target  *ent.HcmPerDocket // 目标原单
	person  *ent.HcmPerPerson // 候选人员
	review  int64             // 核对行
	command int64             // 命令
}

// copy 锁定写入密钥后在同一事务逐件独立密封，任何一件失败则整组回滚。
func (b *nameCopyBatch) copy(ctx context.Context, tx *ent.Tx, in nameCopyRun) error {
	if in.target == nil || in.person == nil || in.person.TenantID != in.target.TenantID || !b.has(in.person.ID) {
		return roles.ErrConflict
	}
	if err := b.permitCopies(ctx, tx, in); err != nil {
		return err
	}
	if in.repo.Keys.guardWriter(ctx, tx, in.target.TenantID, "ASSET") != nil {
		return errSecret
	}
	// 以冻结表单顺序生成每件独立用途。
	files := b.files[in.person.ID]
	for i, file := range files {
		scope := nameCopyScope(in.review, len(files), i)
		input := nameCopyInput{nameCopyRun: in, scope: scope, file: file}
		if err := b.saveCopy(ctx, tx, input); err != nil {
			return err
		}
	}
	return nil
}

// nameCopyScope 单件沿用原有用途，多件同时标明总数与原单顺序以识别缺页。
func nameCopyScope(review int64, count, index int) string {
	if count == 1 {
		return fmt.Sprintf("name/%d", review)
	}
	return fmt.Sprintf("name/%d/%d/%d", review, count, index+1)
}

// nameCopyInput 只携带当前件的受控定位。
type nameCopyInput struct {
	nameCopyRun
	scope string       // 任务、总件数及顺序
	file  per.Original // 原单槽位
}

// saveCopy 每次只解开一件，写完独立副本即清空明文。
func (b *nameCopyBatch) saveCopy(ctx context.Context, tx *ent.Tx, in nameCopyInput) error {
	d, a := in.target, b.assets[in.file.ID]
	use := SecretUse{Tenant: d.TenantID, Book: d.BookID, Case: d.CaseID, Person: in.person.ID, Command: in.command,
		Subject: in.person.PersonKey, Company: d.CompanyKey, Scope: in.scope}
	now := time.Now().UTC()
	if !use.valid(now) {
		return errSecret
	}
	plain, err := in.repo.Keys.verify(b.secrets[in.file.Secret])
	defer clear(plain)
	if err != nil || int64(len(plain)) != a.SizeBytes {
		return errSecret
	}
	// 已锁定本批写入密钥，逐件独立写入密文、用途和资产。
	src := secretOrigin{SecretWrite: SecretWrite{Use: use, Item: "ASSET", Plain: plain}}
	ref, err := in.repo.writeNew(ctx, tx, src, now)
	if err != nil {
		return err
	}
	return tx.HcmPerAsset.Create().SetTenantID(d.TenantID).SetSecretID(ref.ID).SetCategory(a.Category).SetSeq(a.Seq).SetEdition(1).
		SetFieldSet(a.FieldSet).SetFirstAt(a.FirstAt).SetSizeBytes(a.SizeBytes).Exec(ctx)
}
