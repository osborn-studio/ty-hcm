// 代录人从密封录入到实际合件都使用本人的经办命令，不能以填写人的账号上传。
package localdb

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"image"
	"image/png"
	"testing"
)

// TestPER0025ProxyUpload 经办初录证件和卡片后，首传、重拍及失效的旧命令共用同一原单。
func TestPER0025ProxyUpload(t *testing.T) {
	f := guardedEntry(t)
	f.draft.Writable = append(f.draft.Writable, "bank.name", "bank.number", "bank.photo")
	_, err := f.issue()
	require.NoError(t, err)
	m := f.materials25(t)
	s := m.Store
	q := f.proxySubmitted25(t, s)
	q.Action = "PROXY_SAVE"
	// 本人入口已切换到代录，不能冒用本人会话。
	v := map[string]string{"name": "合成甲", "identity.kind": "CN_ID", "identity.number": "11010519491231002X", "bank.name": "合成银行", "bank.number": "0012345678901234"}
	a := data.ProxyMaterials{Store: s, Review: q}
	save := func(tx *ent.Tx) error { return a.Save(f.ctx, tx, v) }
	require.Error(t, f.write(save))
	a.Store.Session = f.actor()
	a.Store.Session.Epoch = 1
	require.NoError(t, f.write(save))
	f.marker25(t, m, v)
	f.proxyPictures25(t, a.Store)
	verifyEntryGuard(t, f.db)
}

// proxyPictures25 证件和卡片的原图均须随真实合件换版，姓名和卡号各自仍可比对。
func (f entryGuard) proxyPictures25(t *testing.T, s data.SecretRepo) {
	t.Helper()
	id := f.replaceProxy25(t, s, "ID_BOTH", 1)
	card := f.replaceProxy25(t, s, "BANK_CARD", 1)
	next := f.replaceProxy25(t, s, "BANK_CARD", 2)
	require.NotEqual(t, card.ID, next.ID)
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	var c data.FormContent
	require.NoError(t, json.Unmarshal(d.Form, &c))
	require.Equal(t, id.ID, c.Originals.Files[0].ID)
	require.Equal(t, next.ID, c.Card.ID)
	require.Equal(t, next.Ref.ID, c.Card.Secret)
	require.Equal(t, next.ID, c.Fields["bank.photo"].Ref)
	// 卡号与姓名比对均使用最新照片，证件原件不受换卡照片的影响。
	for _, key := range []per.PhotoField{per.IDName, per.IDNumber, per.CardBank, per.CardNumber, per.CardHolder} {
		_, err := data.CurrentPhoto(d, key, "", "synthetic")
		require.NoError(t, err)
	}
}

// replaceProxy25 通过正式上传阶段合件，校验旧入口及改动声明不可重用。
func (f entryGuard) replaceProxy25(t *testing.T, s data.SecretRepo, category string, edition int64) data.UploadedAsset {
	t.Helper()
	q := f.review()
	q.Action = "PROXY_SAVE"
	a := data.ProxyMaterials{Store: s, Review: q}
	p, raw := proxyPlan25(t, q, category, edition)
	u := a.Upload()
	f.rejectProxy25(t, u, p)
	// 只有本次命令能够分块和归属，不可改为另一类原件。
	_, err := u.Begin(f.ctx, p)
	require.NoError(t, err)
	_, err = u.Receive(f.ctx, data.UploadPart{Plan: p, Ordinal: 1, Digest: p.Digest, Size: p.Size, Content: bytes.NewReader(raw)})
	require.NoError(t, err)
	_, err = a.Attach(f.ctx, p, "ID_BACK")
	require.Error(t, err)
	x, err := a.Attach(f.ctx, p, category)
	require.NoError(t, err)
	// 归单事务提交时必须同时留下回执，不能等第二笔事务补记。
	row := f.db.Client.HcmCommand.GetX(f.ctx, p.Command)
	require.Equal(t, fmt.Sprintf("asset:%d:%d", x.ID, x.Edition), row.ResultRef)
	_, err = u.Begin(f.ctx, p)
	require.Error(t, err)
	return x
}

// rejectProxy25 上传第一块前就拒绝把经办人替换成本人身份。
func (f entryGuard) rejectProxy25(t *testing.T, u data.UploadRepo, p data.UploadPlan) {
	t.Helper()
	p.Actor = "registration"
	_, err := u.Begin(f.ctx, p)
	require.Error(t, err)
}

// proxyPlan25 每版合成图片单独计算摘要，不与本人传送凭据混用。
func proxyPlan25(t *testing.T, q data.EntryReviewCommand, category string, edition int64) (data.UploadPlan, []byte) {
	t.Helper()
	var buf bytes.Buffer
	p := image.NewRGBA(image.Rect(0, 0, 32, 32))
	p.Pix[3] = byte(edition)
	require.NoError(t, png.Encode(&buf, p))
	raw := buf.Bytes()
	return data.UploadPlan{Tenant: q.Tenant, Book: q.Book, Case: q.Target.Case, Member: q.Member, Binding: q.Binding, Actor: q.Actor, Command: q.Command,
		Target: fmt.Sprintf("entry/%d/%d", q.Target.Case, q.Target.Revision), Category: category, Sequence: 1, Edition: edition, Extension: "png", Size: int64(len(raw)), Digest: fmt.Sprintf("%x", sha256.Sum256(raw))}, raw
}
