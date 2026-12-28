// 合成核准档案使用真实上传、挂接和加密，单测只在内存切换修订。
package data

import (
	"context"
	"encoding/json"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/perstore"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// archive28 固定原件归单，修订和表单一起冻结。
func archive28(t *testing.T, set per.OriginalSet, rev int64) *ent.HcmPerDocket {
	raw, err := json.Marshal(map[string]any{"revision": rev, "originals": set})
	require.NoError(t, err)
	id := int64(1)
	return &ent.HcmPerDocket{TenantID: 1, BookID: 2, CaseID: 4, SubjectKey: "subject", CompanyKey: "synthetic", PersonID: &id, RevisionID: rev, Kind: "ENTRY", Stage: "APPLIED", Form: raw}
}

// archiveBatch28 原件和用途均从事务中批量锁定，不给已失效的件补用途。
func archiveBatch28(t *testing.T, f *fixture21, docs ...*ent.HcmPerDocket) (*nameCopyBatch, *ent.Tx) {
	tx, err := f.repo.Store.DB.Tx(context.WithoutCancel(f.ctx))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tx.Rollback()) })
	b, err := loadNameCopyBatch(f.ctx, tx, docs[0], nil)
	require.NoError(t, err)
	b.selectFiles(docs)
	require.NoError(t, b.lockSources(f.ctx, tx, 1))
	require.NoError(t, b.photoHistory(f.ctx, tx, 1))
	return b, tx
}

// archivePages28 多份资料页或明确合拍件分别经上传流程归单。
func archivePages28(t *testing.T, single bool) *fixture21 {
	u, ctx, _ := fixture20(t)
	f := &fixture21{upload: u, ctx: ctx, bodies: map[int64][]byte{}, set: per.OriginalSet{Document: "OTHER", Other: true}}
	f.repo.Store = u.Store
	if single {
		f.set = per.OriginalSet{Document: "ID", Confirmed: true}
		f.attach(t, u, "ID_BOTH", "png")
		return f
	}
	f.attach(t, u, "ID_INFO", "png")
	f.attach(t, u, "ID_INFO", "jpeg")
	return f
}

// TestPER0028ArchiveSlots 合法的正反面和多份资料页都可核看。
func TestPER0028ArchiveSlots(t *testing.T) {
	for _, f := range []*fixture21{originals21(t), archivePages28(t, false)} {
		b, tx := archiveBatch28(t, f, archive28(t, f.set, 6))
		require.Equal(t, "AVAILABLE", b.state(1))
		checkCopies28(t, f, tx, b)
		b.assets[f.set.Files[1].ID].Edition++
		require.Empty(t, b.state(1))
	}
}

// TestPER0028ArchiveLatest 新版缺少反面时不能沿用老版仍可验真的合拍件。
func TestPER0028ArchiveLatest(t *testing.T) {
	f := archivePages28(t, true)
	old := archive28(t, f.set, 5)
	f.set.Confirmed = false
	f.set.Files[0].Category = "ID_FRONT"
	current := archive28(t, f.set, 6)
	b, _ := archiveBatch28(t, f, old, current)
	require.Same(t, current, b.applied[1])
	require.Empty(t, b.state(1))
}

// checkCopies28 从独立副本读回两件，停用任何一份时都不能只展示另一份。
func checkCopies28(t *testing.T, f *fixture21, tx *ent.Tx, b *nameCopyBatch) {
	person := &ent.HcmPerPerson{ID: 1, TenantID: 1, PersonKey: "subject", Version: 1}
	target := &ent.HcmPerDocket{TenantID: 1, BookID: 2, CaseID: 99, OwnerBindingID: 4, CompanyKey: "synthetic"}
	run := nameCopyRun{repo: f.repo.Store, target: target, person: person, review: 900, command: 91}
	require.NoError(t, b.copy(f.ctx, tx, run))
	k := NameCommand{Check: perstore.NameCheck{Candidate: person.ID, Version: person.Version}}
	v := per.ViewRoute{Tenant: 1, Book: 2, Case: 99, Review: 900}
	files, err := k.personNameFiles(f.ctx, tx, v, person.PersonKey)
	require.NoError(t, err)
	require.Len(t, files, len(f.set.Files))
	verifyCopies28(t, f, tx, files)
	// 模拟第二件不再可用，禁止部分回读。
	tx.HcmPerRetention.Update().Where(u.SecretID(files[1].Secret)).SetFromAt(time.Now().Add(-time.Hour)).SetUseUntil(time.Now().Add(-time.Second)).ExecX(f.ctx)
	partial, err := k.personNameFiles(f.ctx, tx, v, person.PersonKey)
	require.Error(t, err)
	require.Empty(t, partial)
}

// verifyCopies28 逐页核验顺序、内容和独立密文。
func verifyCopies28(t *testing.T, f *fixture21, tx *ent.Tx, files []per.Original) {
	rows := mapSecrets(tx.HcmPerSecret.Query().AllX(f.ctx))
	for i, file := range files {
		old := f.set.Files[i]
		require.NotEqual(t, old.ID, file.ID)
		require.NotEqual(t, old.Secret, file.Secret)
		require.NotEqual(t, old.UID, file.UID)
		require.Equal(t, old.Category, file.Category)
		plain, err := f.repo.Store.Keys.verify(rows[file.Secret])
		require.NoError(t, err)
		require.Equal(t, f.bodies[old.ID], plain)
		clear(plain)
	}
}

// TestPER0028ArchivePurge 只有每件都有清除凭据才可认定合法清除。
func TestPER0028ArchivePurge(t *testing.T) {
	f := originals21(t)
	doc := archive28(t, f.set, 6)
	now := time.Now().UTC()
	rows := []*ent.HcmPerSecret{}
	for _, file := range f.set.Files {
		rows = append(rows, &ent.HcmPerSecret{ID: file.Secret, CaseID: &doc.CaseID, EraseEpoch: 1, EraseState: "PURGED", PurgedAt: &now})
	}
	require.Empty(t, archivePhotoState(doc, f.set.Files, rows[:1]))
	require.Equal(t, "PURGED", archivePhotoState(doc, f.set.Files, rows))
	rows[1].CaseID = nil
	require.Empty(t, archivePhotoState(doc, f.set.Files, rows))
}

// deniedPage28 只撤销第二件的当前用途，原始静态日期保持有效。
type deniedPage28 int64

// Classify 锁内重判某一页过期，其他页允许使用。
func (deny deniedPage28) Classify(ctx context.Context, tx *ent.Tx, uses []PurgeUse) (map[PurgeUse]PurgeDecision, error) {
	d, err := clock56(PurgeKeep).Classify(ctx, tx, uses)
	for _, k := range uses {
		if k.ID == int64(deny) {
			d[k] = PurgeExpired
		}
	}
	return d, err
}

// TestPER0028ArchiveCopyGuard 整套授权完成前不解密第一件，也不写入任何副本。
func TestPER0028ArchiveCopyGuard(t *testing.T) {
	for _, mode := range []string{"expired", "denied"} {
		f := archivePages28(t, false)
		b, tx := archiveBatch28(t, f, archive28(t, f.set, 6))
		require.True(t, b.has(1))
		old := tx.HcmPerSecret.Query().CountX(f.ctx)
		uses := tx.HcmPerRetention.Query().CountX(f.ctx)
		run := nameCopyRun{repo: f.repo.Store, target: &ent.HcmPerDocket{TenantID: 1, BookID: 2, CaseID: 99, OwnerBindingID: 4, CompanyKey: "synthetic"}, person: &ent.HcmPerPerson{ID: 1, TenantID: 1, PersonKey: "subject"}, review: 900, command: 91}
		// 分别验证服务端逐份撤权和复制用途被拒。
		if mode == "expired" {
			run.repo.Uses.Clock = deniedPage28(tx.HcmPerRetention.Query().Where(u.SecretID(f.set.Files[1].Secret)).OnlyIDX(f.ctx))
		} else {
			run.repo.Authorize = func(context.Context, *ent.Tx, SecretRead) (string, error) { return "", errSecret }
		}
		require.Error(t, b.copy(f.ctx, tx, run), mode)
		require.Equal(t, old, tx.HcmPerSecret.Query().CountX(f.ctx))
		require.Equal(t, uses, tx.HcmPerRetention.Query().CountX(f.ctx))
	}
}

// TestPER0028CopyPermit 身份或任务不明时即使普通读取可用也不能复制。
func TestPER0028CopyPermit(t *testing.T) {
	f := archivePages28(t, true)
	b, tx := archiveBatch28(t, f, archive28(t, f.set, 6))
	d := &ent.HcmPerDocket{TenantID: 1, BookID: 2, CaseID: 99, CompanyKey: "synthetic"}
	person := &ent.HcmPerPerson{ID: 1, TenantID: 1, PersonKey: "subject"}
	run := nameCopyRun{repo: f.repo.Store, target: d, person: person, review: 900, command: 91}
	run.repo.Session.UserID = 0
	require.Error(t, b.copy(f.ctx, tx, run))
}

// TestPER0028CopyRoutes 同一第二页逐份到期判定，首派和接手均不能产生任何新件。
func TestPER0028CopyRoutes(t *testing.T) {
	f := archivePages28(t, false)
	b, tx := archiveBatch28(t, f, archive28(t, f.set, 6))
	store := f.repo.Store
	store.Uses.Clock = deniedPage28(tx.HcmPerRetention.Query().Where(u.SecretID(f.set.Files[1].Secret)).OnlyIDX(f.ctx))
	count := tx.HcmPerSecret.Query().CountX(f.ctx)
	uses := tx.HcmPerRetention.Query().CountX(f.ctx)
	d := &ent.HcmPerDocket{TenantID: 1, BookID: 2, CaseID: 99, CompanyKey: "synthetic", OwnerBindingID: 4}
	person := &ent.HcmPerPerson{ID: 1, TenantID: 1, PersonKey: "subject"}
	row := &ent.HcmPerReview{ID: 900, CandidateID: &person.ID}
	// 直接检查所有路由返回的错误，避免依赖整笔回滚掩盖第一件先写。
	require.ErrorIs(t, saveReviewPhoto(f.ctx, tx, reviewPhotoInput{store, d, person, row, b, 91}), errSecret)
	input := NameCopyInput{Cmd: &ent.HcmCommand{ID: 91}, Docket: d, Rows: []*ent.HcmPerReview{row}}
	require.ErrorIs(t, store.copyNameRows(f.ctx, tx, input, nameCopyLookup{b, map[int64]*ent.HcmPerPerson{1: person}}), errSecret)
	require.Equal(t, count, tx.HcmPerSecret.Query().CountX(f.ctx))
	require.Equal(t, uses, tx.HcmPerRetention.Query().CountX(f.ctx))
}
