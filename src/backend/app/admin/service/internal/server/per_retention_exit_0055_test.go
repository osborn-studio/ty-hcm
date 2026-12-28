// 在真实离职批准、改期、取消和确认事务前后，经同一受控材料读链核对计期。
package server_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// material55 使用原工作、经办人及归单密文，只合成图片和本例的查看授权。
type material55 struct {
	*originals21                 // 复用材料写入
	request      data.SecretRead // 绑定同一份工作用途和凭据
}

// jobMaterial55 仅在隔离库写入属于当前工作的合成证件材料。
func jobMaterial55(t *testing.T, a *closing0017) *material55 {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	source := &ent.HcmPerDocket{CompanyKey: d.CompanyKey, SubjectKey: d.SubjectKey, BasisDigest: strings.Repeat("b", 64)}
	o := &originals21{approvalEnv: a.approvalEnv, d: source, body: draftImage(t)}
	actor := issueInput(t, a.approvalEnv, a.row).actor
	o.store = store55(t, db, actor)
	// 归单写入期间持有原操作者的企业锁。
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, actor, roles.AccountOperation{}); err != nil {
			return err
		}
		if err := o.save(ctx, tx); err != nil {
			return err
		}
		return tx.HcmPerRetention.Update().Where(u.SecretID(o.file.Secret)).SetEmploymentID(*d.EmploymentID).Exec(ctx)
	}).Err)
	// 仅按资料自身版本定位，不能取新办件替代旧件。
	row := db.HcmPerSecret.GetX(ctx, o.file.Secret)
	ref := data.SecretRef{Tenant: 1, ID: row.ID, Item: row.Item, UID: row.UID, Version: row.Version}
	return &material55{o, data.SecretRead{Ref: ref, Book: 1, Scope: o.file.Scope, User: int64(actor.UserID), Binding: a.row.OwnerBindingID}}
}

// store55 本次验读使用独立随机密钥，计期和范围均查询真实数据库。
func store55(t *testing.T, db *ent.Client, actor roles.Actor) data.SecretRepo {
	key := envelope.EnvelopeKeys{Tenant: 1, Version: 1}
	rand.Read(key.SealKey[:])
	rand.Read(key.MatchKey[:])
	key.SealCheck, key.MatchCheck = key.Checks()
	keys, err := data.NewSecretKeys([]data.SecretKey{{Item: "ASSET", Keys: key}})
	ensure(t, err)
	return data.SecretRepo{DB: db, Session: actor, Keys: keys, Uses: data.RetentionRepo{}.Uses(), Authorize: func(_ context.Context, _ *ent.Tx, q data.SecretRead) (string, error) {
		if q.User != int64(actor.UserID) || q.Purpose != "DETAIL" && q.Purpose != "DOWNLOAD" {
			return "", roles.ErrForbidden
		}
		return strings.Repeat("c", 64), nil
	}}
}

// access55 正常查看和下载均必须实际验读，拒绝时不可交出任何字节。
func (m *material55) access55(t *testing.T, want bool) {
	t.Helper()
	ctx, q := viewer.NewSystemViewerContext(t.Context()), m.request
	q.Purpose = "DETAIL"
	body, err := m.store.Read(ctx, q)
	defer clear(body)
	if (err == nil) != want || want && !bytes.Equal(body, m.body) || !want && len(body) != 0 {
		t.Fatal("工作资料查看与期限不符", want, err)
	}
	q.Purpose = "DOWNLOAD"
	part, err := m.store.DownloadChunk(ctx, q, 0)
	defer clear(part)
	if (err == nil) != want || want && !bytes.Equal(part, m.body[:min(len(m.body), perstore.ChunkSize)]) || !want && len(part) != 0 {
		t.Fatal("工作资料下载与期限不符", want, err)
	}
}

// TestPER0055ApprovedExit 0050 批准未来离职，原用途不得提前封闭。
func TestPER0055ApprovedExit(t *testing.T) {
	a := futureExit52(t)
	m := jobMaterial55(t, a)
	m.access55(t, true)
}

// TestPER0055ConfirmedExit 截止后先拒绝，0051 取得停权回执并实际确认后才起六个月保留。
func TestPER0055ConfirmedExit(t *testing.T) {
	a := confirmEnv51(t, exitCatalog51)
	m := jobMaterial55(t, a)
	m.access55(t, false)
	a.actualCut51(t)
	approvalConfirm(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT"))
	a.assertConfirmed51(t)
	m.access55(t, true)
}
