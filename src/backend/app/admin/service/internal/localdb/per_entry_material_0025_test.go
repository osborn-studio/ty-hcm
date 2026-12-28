// 只用隔离企业的临时密钥、单人用途时钟和程序生成的图片，密封与传送走真实仓储。
package localdb

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/roles"
)

// keep25 合成原件在本次夹具内均未到期。
type keep25 struct{}

// Classify 只对本次查询到的用途版本返回可保留。
func (keep25) Classify(_ context.Context, _ *ent.Tx, uses []data.PurgeUse) (map[data.PurgeUse]data.PurgeDecision, error) {
	out := make(map[data.PurgeUse]data.PurgeDecision)
	for _, u := range uses {
		out[u] = data.PurgeKeep
	}
	return out, nil
}

// single25 本夹具每件仅一人，实际读回仍逐项核用途行。
func single25(_ context.Context, _ *ent.Tx, links []data.SecretLink) (map[data.SecretLink]per.PurgeScope, error) {
	out := make(map[data.SecretLink]per.PurgeScope)
	for _, v := range links {
		out[v] = per.PurgeScope{Certificate: true}
	}
	return out, nil
}

// store25 为本案生成独立用途的随机合成密钥。
func (f *entryGuard) store25(t *testing.T, actor roles.Actor) data.SecretRepo {
	t.Helper()
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	var match [32]byte
	rand.Read(match[:])
	var keys []data.SecretKey
	for _, item := range []string{"ASSET", "TEMP", "NAME", "ID", "CARD", "OFFER", "REASON", "PHONE", "PROFILE", "READING"} {
		k := envelope.EnvelopeKeys{Tenant: int64(actor.TenantID), Version: 1, MatchKey: match}
		rand.Read(k.SealKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
		keys = append(keys, data.SecretKey{Item: item, Keys: k})
	}
	// 使用与真实传送一致的受控日志环境。
	ring, err := data.NewSecretKeys(keys)
	clear(keys)
	require.NoError(t, err)
	f.ctx, err = perlog.Begin(f.ctx, "PERSONNEL")
	require.NoError(t, err)
	return data.SecretRepo{Jobs: jobs25(), Session: actor, DB: f.db.Client, Keys: ring, Uses: data.UseGuard{Clock: keep25{}, Scopes: single25}}
}

// materials25 当前测试账号通过本人受限入口取得本修订的填写资格。
func (f *entryGuard) materials25(t *testing.T) data.EntryMaterials {
	t.Helper()
	w := f.activeForm(t)
	w.Truth, w.Submit = 0, false
	return data.EntryMaterials{Store: w.Store, Write: w, Command: f.selfMaterialCommand25("entry-material", w)}
}

// selfMaterialCommand25 本人命令由当前入口账号、成员、绑定和代次共同标识。
func (f entryGuard) selfMaterialCommand25(action string, w data.SelfWrite) int64 {
	e := data.SelfEntry{Row: f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx), Access: f.db.Client.HcmPerEntryAccess.GetX(f.ctx, w.Session.Access)}
	return f.command(action, e.CommandActor())
}

// upload25 首块之前的意图和实际合件指向同一原单本版。
func (f entryGuard) upload25(t *testing.T, m data.EntryMaterials, category string) (data.UploadPlan, []byte) {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 32, 32))))
	raw := buf.Bytes()
	s := m.Write.Session
	plan := data.UploadPlan{Tenant: int64(s.Tenant), Book: s.Book, Case: s.Case, Member: int64(s.Member), Binding: s.Binding, Actor: "registration", Command: m.Command,
		Target: m.UploadTarget(), Category: category, Sequence: 1, Edition: 1, Extension: "png", Size: int64(len(raw)), Digest: fmt.Sprintf("%x", sha256.Sum256(raw))}
	u := m.Upload()
	forged := plan
	forged.Binding++
	_, err := u.Begin(f.ctx, forged)
	require.Error(t, err)
	// 同一份声明不能被改绑账号抢占。
	_, err = u.Begin(f.ctx, plan)
	require.NoError(t, err)
	_, err = u.Receive(f.ctx, data.UploadPart{Plan: plan, Ordinal: 1, Digest: plan.Digest, Size: plan.Size, Content: bytes.NewReader(raw)})
	require.NoError(t, err)
	return plan, raw
}

// TestPER0025SealedEntry 本人只在受限入口保存受控值，归单和识别均绑定新版本。
func TestPER0025SealedEntry(t *testing.T) {
	f := issuedGuard(t)
	m := f.materials25(t)
	values := map[string]string{"name": "合成甲", "identity.kind": "CN_ID", "identity.number": "SYNTHETIC012345"}
	run := func(tx *ent.Tx) error { return m.Save(f.ctx, tx, values) }
	require.NoError(t, f.write(run))
	require.Error(t, f.write(run))
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	require.NotContains(t, string(d.Form), values["identity.number"])
	require.NotContains(t, string(d.Form), values["name"])
	// 换成真实密封的号码标记，旧表单不得借新用途。
	f.marker25(t, m, values)
	m.Write.Target.Version = d.Version
	m.Command = f.selfMaterialCommand25("entry-photo", m.Write)
	plan, raw := f.upload25(t, m, "ID_BOTH")
	_, err := m.Attach(f.ctx, plan, "ID_BOTH")
	require.NoError(t, err)
	f.recognize25(t, m, raw)
	verifyEntryGuard(t, f.db)
}

// marker25 比对入职单密文与独立匹配标记，不用明文摘要或表单摘要查人。
func (f entryGuard) marker25(t *testing.T, m data.EntryMaterials, v map[string]string) {
	t.Helper()
	marker, err := m.Store.Keys.DocumentMarker(v["identity.kind"], []byte(v["identity.number"]))
	require.NoError(t, err)
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		d := tx.HcmPerDocket.Query().OnlyX(f.ctx)
		q, err := m.Store.EntryCandidate(f.ctx, tx, d)
		require.NoError(t, err)
		require.Equal(t, v["name"], q.Name)
		require.Equal(t, v["identity.kind"], q.Document)
		require.Equal(t, marker, q.Marker)
		return nil
	}))
}

// recognize25 实际领取读取后由合成观察结果比对同版密文，禁止本人自核。
func (f entryGuard) recognize25(t *testing.T, m data.EntryMaterials, raw []byte) {
	t.Helper()
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	set, err := data.DocketOriginals(d)
	require.NoError(t, err)
	require.True(t, set.Confirmed)
	j, err := data.CurrentPhoto(d, per.IDName, "", "synthetic")
	require.NoError(t, err)
	r := m.Recognition("synthetic")
	_, err = r.Claim(f.ctx, j)
	require.Error(t, err)
	// 表单版本过时，须重读后才能为本件领取。
	m.Write.Target.Version = d.Version
	r = m.Recognition("synthetic")
	f.compare25(t, r, j, raw)
}

// compare25 不向识别器发送字段原文，采纳阶段才在锁内比对。
func (f entryGuard) compare25(t *testing.T, r data.RecognitionRepo, j per.PhotoRequest, raw []byte) {
	t.Helper()
	lease, err := r.Claim(f.ctx, j)
	require.NoError(t, err)
	body, err := r.Photo(f.ctx, lease)
	require.NoError(t, err)
	require.Equal(t, raw, body)
	clear(body)
	hint, err := r.Finish(f.ctx, lease, per.Observation{Text: "合成甲"})
	require.NoError(t, err)
	require.Equal(t, per.Same, hint.Result)
	// 自动比对只给提示，不写人工核验结论。
	require.Zero(t, f.db.Client.HcmPerReview.Query().CountX(f.ctx))
}

// jobs25 每个隔离企业只注册分块与删除的共用互斥，未核准清扫和退钥。
func jobs25() data.MaterialJobs {
	var mu sync.Mutex
	return data.MaterialJobs{WithParts: func(ctx context.Context, _ int64, run func(context.Context) error) error {
		mu.Lock()
		defer mu.Unlock()
		return run(ctx)
	}}
}
