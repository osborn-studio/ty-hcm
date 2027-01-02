// 逐处核对以库内事实为准。找到原文、没清的暂存或没有期限的副本时一律不放行。
package data

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/purgelog"
	"go-wind-admin/pkg/entgo/viewer"
)

// locateNumber 合成证件号码，只在本测试使用。
const locateNumber = "SYN1234567890"

// locateCase 一件合成证件号码和正式的逐处核对。
type locateCase struct {
	*specialFixture56              // 隔离库
	ledger            *PurgeLedger // 正式记录
	ref               SecretRef    // 被核对的资料
}

// newLocate 先启用记录，再写入一份只挂原单的证件号码。
func newLocate(t *testing.T) *locateCase {
	t.Helper()
	s := locateDB(t, "ID", "CARD", "ASSET", "REASON", "READING")
	dir := filepath.Join(t.TempDir(), "journal")
	require.NoError(t, os.Mkdir(dir, 0700))
	store, err := purgelog.Open(dir)
	require.NoError(t, err)
	_, err = RegisterPurgeLedger(s.ctx, s.db, store, 1)
	require.NoError(t, err)
	s.db.HcmRevision.Create().SetTenantID(1).SetBookID(2).SetCaseID(4).SetRevisionNo(1).SetOwnerMemberID(3).SetOwnerBindingID(9).
		SetFormKey("entry").SetFormVersion("v1").SetPayload([]byte("{}")).SetSubjectKey("subject").SetApprovalState("DRAFT").ExecX(s.ctx)
	// 直接装入同一把合成密钥，不经文件。
	keys := &PersonnelKeys{tenants: map[int64]*SecretKeys{1: s.r.Keys}}
	return &locateCase{specialFixture56: s, ledger: NewPurgeLedger(store, keys), ref: s.write(t, use19(), "ID", locateNumber)}
}

// locateDB 只建业务表，不装外键，便于逐项放入反例。
func locateDB(t *testing.T, items ...string) *specialFixture56 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, os.Getenv("PLAT_TEST_DSN"))
	require.NoError(t, err)
	t.Cleanup(db.Close)
	require.NoError(t, db.Client.Schema.Create(ctx))
	// 资料请求与平台企业共用同一锁行。
	db.Client.HcmTenantGuard.Create().SetID(1).ExecX(ctx)
	db.Client.HcmBook.Create().SetID(2).SetTenantID(1).SetCode("TEST").SetName("合成").SetTimeZone("UTC").ExecX(ctx)
	seedJobs19(t, ctx, db.Client)
	return &specialFixture56{ctx: ctx, db: db.Client, r: repo19(t, db.Client, keys19(items...))}
}

// inspect 在一次事务里核对全部去向，随后回滚。
func (c *locateCase) inspect(t *testing.T) (map[per.PurgeLocation]string, error) {
	t.Helper()
	tx, err := c.db.Tx(c.ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	row := tx.HcmPerSecret.GetX(c.ctx, c.ref.ID)
	q := per.PurgeSubject{Key: per.PurgeKey{Tenant: 1, ID: row.ID, UID: row.UID, Item: row.Item, Epoch: row.EraseEpoch}, Version: row.Version}
	// 每条结论都对应同一件，证据里没有号码。
	found, err := c.ledger.Inspect(c.ctx, tx, q)
	out := map[per.PurgeLocation]string{}
	for _, v := range found {
		require.Equal(t, q, v.Subject)
		require.NotEmpty(t, v.Proof)
		require.NotContains(t, v.Proof, locateNumber)
		out[v.Location] = v.Result
	}
	return out, err
}

// requireBlocked 任何拿不准的情形只返回待处理。
func (c *locateCase) requireBlocked(t *testing.T) {
	t.Helper()
	found, err := c.inspect(t)
	require.ErrorIs(t, err, ErrPurgePending)
	require.Empty(t, found)
}

// TestLocateClear 没有其他去向时十二处都有结论。
func TestLocateClear(t *testing.T) {
	c := newLocate(t)
	found, err := c.inspect(t)
	require.NoError(t, err)
	require.Len(t, found, 12)
	require.Equal(t, "ORIGINAL", found[per.OriginalSecret])
	require.Equal(t, "INDEPENDENT", found[per.RecoveryCopy])
	require.Equal(t, "ABSENT", found[per.WorkingDraft])
	require.Equal(t, "ABSENT", found[per.AuthorizedCopy])
}

// TestLocateBlocks 逐项放入明文、暂存、识别中和没有期限的副本，都不能放行。
func TestLocateBlocks(t *testing.T) {
	for _, cases := range []map[string]func(*testing.T, *locateCase){locateTexts(), locateFiles()} {
		for name, add := range cases {
			t.Run(name, func(t *testing.T) {
				c := newLocate(t)
				add(t, c)
				c.requireBlocked(t)
			})
		}
	}
}

// locateTexts 文字里出现本件号码，含分段书写和小写。
func locateTexts() map[string]func(*testing.T, *locateCase) {
	return map[string]func(*testing.T, *locateCase){
		"草稿原文": func(_ *testing.T, c *locateCase) { c.payload(`{"note":"SYN 1234-567890"}`) },
		"快照原文": func(_ *testing.T, c *locateCase) {
			c.db.HcmRevision.Update().Where(hcmrevision.CaseID(4)).SetSnapshot([]byte(`{"number":"` + locateNumber + `"}`)).ExecX(c.ctx)
		},
		"决定说明": func(_ *testing.T, c *locateCase) {
			c.db.HcmRevision.Update().Where(hcmrevision.CaseID(4)).SetDecisionReason("核对 " + strings.ToLower(locateNumber)).ExecX(c.ctx)
		},
		"人员备注": func(_ *testing.T, c *locateCase) { c.person(locateNumber) },
	}
}

// locateFiles 没清的文件和没有期限的副本，以及密文本身打不开。
func locateFiles() map[string]func(*testing.T, *locateCase) {
	return map[string]func(*testing.T, *locateCase){
		"明文附件":  func(_ *testing.T, c *locateCase) { c.attachment() },
		"没清的分块": func(_ *testing.T, c *locateCase) { c.part("READY") },
		"没清的导入": func(_ *testing.T, c *locateCase) { c.artifact("READY") },
		"没有期限的副本": func(t *testing.T, c *locateCase) {
			other := c.write(t, use19(), "ID", locateNumber)
			c.db.HcmPerRetention.Delete().Where(hcmperretention.SecretID(other.ID)).ExecX(c.ctx)
		},
		"密文打不开": func(_ *testing.T, c *locateCase) {
			c.db.HcmPerSecret.UpdateOneID(c.ref.ID).SetDigest(strings.Repeat("0", 64)).ExecX(c.ctx)
		},
	}
}

// payload 改写原单草稿内容。
func (c *locateCase) payload(text string) {
	c.db.HcmRevision.Update().Where(hcmrevision.CaseID(4)).SetPayload([]byte(text)).ExecX(c.ctx)
}

// person 登记同一主体的合成人员。
func (c *locateCase) person(note string) {
	rev := c.db.HcmRevision.Query().Where(hcmrevision.CaseID(4)).FirstX(c.ctx)
	c.db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(2).SetRevisionID(rev.ID).SetPersonKey("subject").
		SetPersonNo("0007").SetDisplayName("合成甲").SetNote(note).SetState("ACTIVE").SetProofRef("proof").ExecX(c.ctx)
}

// attachment 原单留有旧入口的明文附件。
func (c *locateCase) attachment() {
	rev := c.db.HcmRevision.Query().Where(hcmrevision.CaseID(4)).FirstX(c.ctx)
	c.db.HcmFileRef.Create().SetTenantID(1).SetBookID(2).SetRevisionID(rev.ID).SetSlotKey("PER_png").SetFileID(5).
		SetFileVersion("v1").SetContentDigest(strings.Repeat("c", 64)).SetCoverage([]byte("{}")).ExecX(c.ctx)
}

// part 同一指令留有上传分块。
func (c *locateCase) part(state string) {
	now := time.Now().UTC()
	up := c.db.HcmPerUpload.Create().SetTenantID(1).SetBookID(2).SetMemberID(3).SetBindingID(9).SetActorKey("synthetic").SetCommandID(3).
		SetRootID(1).SetAttempt(1).SetTargetKey("target").SetFirstAt(now).SetDeadline(now.Add(time.Hour)).
		SetExpectedDigest(strings.Repeat("d", 64)).SetState("DONE").SaveX(c.ctx)
	c.db.HcmPerPart.Create().SetTenantID(1).SetBookID(2).SetUploadID(up.ID).SetOrdinal(1).SetObjectKey("part").
		SetDigest(strings.Repeat("e", 64)).SetSizeBytes(3).SetState(state).ExecX(c.ctx)
}

// artifact 原单来自一次导入，批次文件处于指定状态。
func (c *locateCase) artifact(state string) {
	c.db.HcmPerGroup.Create().SetTenantID(1).SetBookID(2).SetBatchID(77).SetGroupKey("group").SetDigest(strings.Repeat("f", 64)).
		SetState("ACCEPTED").SetCaseID(4).ExecX(c.ctx)
	c.db.HcmPerArtifact.Create().SetTenantID(1).SetBookID(2).SetBatchID(77).SetKind("SOURCE").SetFileID(8).SetFileVersion("v1").
		SetDigest(strings.Repeat("f", 64)).SetManifest([]byte("{}")).SetState(state).ExecX(c.ctx)
}

// TestLocateIndependent 已清的暂存放行，有自己期限的副本各自到期清除。
func TestLocateIndependent(t *testing.T) {
	c := newLocate(t)
	c.part("PURGED")
	c.artifact("CLEANED")
	c.person("合成备注")
	c.payload(`{"staffNo":"0007"}`)
	c.write(t, use19(), "ID", locateNumber)
	c.write(t, use19(), "REASON", "合成说明")
	c.write(t, use19(), "READING", `{"Value":"`+locateNumber+`"}`)
	// 普通文字不含号码，不影响放行。
	found, err := c.inspect(t)
	require.NoError(t, err)
	require.Equal(t, "CLEARED", found[per.TemporaryUpload])
	require.Equal(t, "CLEARED", found[per.ImportExport])
	require.Equal(t, "INDEPENDENT", found[per.AuthorizedCopy])
	require.Equal(t, "INDEPENDENT", found[per.RestrictedNote])
	require.Equal(t, "INDEPENDENT", found[per.PhotoReading])
	require.Equal(t, "ABSENT", found[per.FileAttachment])
}

// TestLocateRecognition 照片还在识别时不放行，识别完成且结果有期限时放行。
func TestLocateRecognition(t *testing.T) {
	c := newLocate(t)
	c.ref = c.write(t, use19(), "ASSET", "synthetic-image")
	asset := c.db.HcmPerAsset.Create().SetTenantID(1).SetSecretID(c.ref.ID).SetCategory("ID_FRONT").SetSeq(1).SetEdition(1).
		SetFieldSet([]byte("{}")).SetFirstAt(time.Now().UTC()).SetSizeBytes(3).SaveX(c.ctx)
	job := c.db.HcmPerRecognition.Create().SetTenantID(1).SetAssetID(asset.ID).SetFieldCode("ID").SetEngineVersion("synthetic").
		SetBasisDigest(strings.Repeat("a", 64)).SetState("PROCESSING").SaveX(c.ctx)
	c.requireBlocked(t)
	result := c.write(t, use19(), "READING", `{"Value":"`+locateNumber+`"}`)
	c.db.HcmPerRecognition.UpdateOne(job).SetState("DONE").SetResultSecretID(result.ID).ExecX(c.ctx)
	found, err := c.inspect(t)
	require.NoError(t, err)
	require.Equal(t, "INDEPENDENT", found[per.PhotoReading])
	// 照片仍绑定旧附件时要先迁出。
	c.db.HcmPerAsset.UpdateOne(asset).SetFileRefID(5).ExecX(c.ctx)
	c.requireBlocked(t)
}

// TestLocateNoSearchStore 系统没有搜索和缓存表。以后新增这类表时，必须同时补上核对。
func TestLocateNoSearchStore(t *testing.T) {
	require.NotEmpty(t, migrate.Tables)
	for _, v := range migrate.Tables {
		for _, word := range []string{"search", "cache", "index", "embedding"} {
			require.NotContains(t, v.Name, word)
		}
	}
}

// TestLocateUnknown 版本不符的资料不给任何结论。
func TestLocateUnknown(t *testing.T) {
	c := newLocate(t)
	tx, err := c.db.Tx(c.ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	q := per.PurgeSubject{Key: per.PurgeKey{Tenant: 1, ID: c.ref.ID, UID: c.ref.UID, Item: "ID"}, Version: 99}
	_, err = c.ledger.Inspect(context.WithoutCancel(c.ctx), tx, q)
	require.ErrorIs(t, err, ErrPurgePending)
}
