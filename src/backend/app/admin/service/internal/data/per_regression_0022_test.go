// PRD P54 真实上传三张合成图，停用识别时七项逐个查验，恢复后重新取图。
package data

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// attach54 其余两张照片走独立分块、合件和归属，沿用同一修订的资料库。
func (f *scene22) attach54(t *testing.T, category string, command int64) UploadedAsset {
	t.Helper()
	r := UploadRepo{Store: f.repo.Store, Guard: func(context.Context, *ent.Tx, UploadPlan) error { return nil }}
	raw := image20(t)
	p := plan20(raw)
	p.Category, p.Target, p.Command = category, "case-"+category, command
	begin20(t, f.ctx, r, p)
	// 两块都完整收到后才挂到该原件类别。
	_, err := r.Receive(f.ctx, part20(p, 1, raw[:perstore.ChunkSize]))
	require.NoError(t, err)
	_, err = r.Receive(f.ctx, part20(p, 2, raw[perstore.ChunkSize:]))
	require.NoError(t, err)
	a := adopt20()
	a.Use.Command = command
	asset, err := r.Attach(f.ctx, p, a)
	require.NoError(t, err)
	return asset
}

// TestPER0022P54Manual 人像面、国徽面和银行卡照片停用识别时只分别提示人工核对。
func TestPER0022P54Manual(t *testing.T) {
	f := setup22(t)
	id := f.target.Asset
	back, card := f.attach54(t, "ID_BACK", 6), f.attach54(t, "BANK_CARD", 7)
	specs := []struct {
		field  per.PhotoField // 照片字段
		asset  UploadedAsset  // 对应原件
		source string         // 提示来源
	}{
		{per.IDName, id, "身份证人像面"}, {per.IDType, id, "身份证人像面"}, {per.IDNumber, id, "身份证人像面"},
		{per.IDExpiry, back, "身份证国徽面"}, {per.CardBank, card, "银行卡照片"}, {per.CardNumber, card, "银行卡照片"}, {per.CardHolder, card, "银行卡照片"},
	}
	for _, spec := range specs {
		f.target.Asset = spec.asset
		f.target.Job.Field, f.target.Target.Field = spec.field, spec.field
		f.target.Job.Asset, f.target.Job.Edition = spec.asset.ID, spec.asset.Edition
		// 停用识别只提示人工核对，不自动写入人工结论。
		f.off54(t, spec.source)
		require.Zero(t, f.repo.Store.DB.HcmPerReview.Query().CountX(f.ctx))
	}
}

// off54 停用时引擎取不到字节，提示明确给出核对哪张照片，不产生自动读数。
func (f *scene22) off54(t *testing.T, source string) per.PhotoLease {
	t.Helper()
	f.target.Job.Engine = "MANUAL"
	l := f.claim(t)
	raw, err := f.repo.Photo(f.ctx, l)
	require.Error(t, err)
	require.Empty(t, raw)
	hint, err := f.repo.Finish(f.ctx, l, per.Observation{Unavailable: true})
	require.NoError(t, err)
	require.Equal(t, per.NoReading, hint.Result)
	require.Equal(t, f.wantHint54(source), hint.Instruction())
	// 不生成识别取图凭证或密文读数。
	db := f.repo.Store.DB
	require.Zero(t, db.HcmPerViewLog.Query().CountX(f.ctx))
	row := db.HcmPerRecognition.GetX(f.ctx, l.ID)
	require.Equal(t, "MANUAL", row.State)
	require.Nil(t, row.ResultSecretID)
	return l
}

// wantHint54 停用识别时卡主项还须交代是否印名及联系本人，其余项只指明核对哪张照片。
func (f *scene22) wantHint54(source string) string {
	if f.target.Job.Field != per.CardHolder {
		return "请人工核对" + source
	}
	const verify = "，确认卡上是否印有姓名。未印姓名时无需重拍，请联系本人核实并写明核实方式"
	return "请人工核对" + source + verify
}

// TestPER0022P54Resume 开启后本版未人工定案的项目能重新识别，旧领取不得盖掉新判定。
func TestPER0022P54Resume(t *testing.T) {
	f := setup22(t)
	old := f.off54(t, "身份证人像面")
	f.target.Job.Engine = "synthetic-2"
	next := f.claim(t)
	require.Equal(t, old.Job.PhotoVersion, next.Job.PhotoVersion)
	_, err := f.repo.Finish(f.ctx, old, per.Observation{Unavailable: true})
	require.Error(t, err)
	// 本地读数及比对为新一次领取所得，仍不能自动代办人工核准。
	f.read(t, next)
	hint, err := f.repo.Finish(f.ctx, next, per.Observation{Text: "合成误读"})
	require.NoError(t, err)
	require.Equal(t, per.Different, hint.Result)
	db := f.repo.Store.DB
	require.Nil(t, db.HcmPerRecognition.GetX(f.ctx, old.ID).ResultSecretID)
	row := db.HcmPerRecognition.GetX(f.ctx, next.ID)
	require.Equal(t, "DONE", row.State)
	require.NotNil(t, row.ResultSecretID)
	require.Zero(t, db.HcmPerReview.Query().CountX(f.ctx))
	// 唯一取图记录属于恢复之后。

	log := f.repo.Store.DB.HcmPerViewLog.Query().OnlyX(f.ctx)
	require.Equal(t, next.Job.Asset, *log.AssetID)
	require.Equal(t, "RECOGNITION", log.Purpose)
}

// SceneP54 仅测试包取用。让外部集成测试能把真实仓储交给识别服务，避免 data 与 service 循环导入。
func SceneP54(t *testing.T, engine string) (RecognitionRepo, per.PhotoRequest, []byte) {
	t.Helper()
	f := setup22(t)
	f.target.Job.Engine = engine
	return f.repo, f.target.Job, f.image
}
