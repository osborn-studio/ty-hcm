// PRD P54 真实上传三张合成图，停用识别时七项逐个查验，恢复后重新取图。
package data

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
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

// TestPER0022P54Manual 人像面、国徽面和银行卡照片须分别提示，缺一项均无已核验摘要。
func TestPER0022P54Manual(t *testing.T) {
	f := setup22(t)
	back, card := f.attach54(t, "ID_BACK", 6), f.attach54(t, "BANK_CARD", 7)
	var required []per.PhotoVersion
	var done []per.PhotoConclusion
	for _, field := range []per.PhotoField{per.IDName, per.IDType, per.IDNumber, per.IDExpiry, per.CardBank, per.CardNumber, per.CardHolder} {
		source := "身份证人像面"
		// 资料分属三个原件，不能拿姓名项的核验或照片代替其他六项。
		switch field {
		case per.IDExpiry:
			f.target.Asset, source = back, "身份证国徽面"
		case per.CardBank, per.CardNumber, per.CardHolder:
			f.target.Asset, source = card, "银行卡照片"
		}
		f.target.Job.Field, f.target.Target.Field = field, field
		f.target.Job.Asset, f.target.Job.Edition = f.target.Asset.ID, f.target.Asset.Edition
		required = append(required, f.target.Job.PhotoVersion)
		done = append(done, f.confirm54(t, f.off54(t, source).Job))
	}
	// 六项不能形成完整摘要。
	require.Empty(t, per.VerifiedPhotos(required, done[:6]))
	require.Equal(t, "已核验", per.VerifiedPhotos(required, done))
	require.Equal(t, 7, f.repo.Store.DB.HcmPerReview.Query().CountX(f.ctx))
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

// confirm54 未逐项对照不得通过，回读核验者、原照片版本、结论和人工标识。
func (f *scene22) confirm54(t *testing.T, j per.PhotoRequest) per.PhotoConclusion {
	t.Helper()
	q := per.PhotoReview{RequestKey: "unchecked-" + string(j.Field), Choice: "PASS"}
	if j.Field == per.CardHolder {
		q.Owner = "SELF"
	}
	_, err := f.repo.Review(f.ctx, j, q)
	require.Error(t, err)
	reviews := f.repo.Store.DB.HcmPerReview.Query().Where(hcmperreview.ObjectKey(string(j.Field)))
	require.Zero(t, reviews.Clone().CountX(f.ctx))
	// 补足当前项人工确认后以新请求提交，避免重放未确认的请求。
	q.Checked, q.RequestKey = true, "checked-"+string(j.Field)
	out, err := f.repo.Review(f.ctx, j, q)
	require.NoError(t, err)
	row := reviews.OnlyX(f.ctx)
	require.Equal(t, "PASS", row.State)
	require.Equal(t, "MANUAL", *row.PhotoState)
	require.Equal(t, fmt.Sprintf("ASSET/%d/%d", j.Asset, j.Edition), *row.SourceKey)
	require.Equal(t, j.Basis, row.BasisDigest)
	require.Equal(t, f.target.Binding, row.BindingID)
	require.Equal(t, f.target.Member, row.MemberID)
	return out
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
func SceneP54(t *testing.T,engine string)(RecognitionRepo,per.PhotoRequest,[]byte){
 t.Helper()
 f:=setup22(t)
 f.target.Job.Engine=engine
 return f.repo,f.target.Job,f.image
}
