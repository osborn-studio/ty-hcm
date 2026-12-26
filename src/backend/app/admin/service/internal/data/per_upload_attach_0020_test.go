// 合件以完整样本验证真实结构、独立副本和提交时限。
package data

import (
	"bytes"
	"context"
	"crypto/rand"
	"image"
	"image/png"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// image20 随机像素确保跨块，不读取外部文件或真实照片。
func image20(t *testing.T) []byte {
	pic := image.NewRGBA(image.Rect(0, 0, 140, 110))
	rand.Read(pic.Pix)
	var buf bytes.Buffer
	if err := png.Encode(&buf, pic); err != nil || buf.Len() <= perstore.ChunkSize {
		t.Fatal("合成样本未跨块")
	}
	return buf.Bytes()
}

// send20 末块先到也不得在完整验证前创建原件。
func send20(t *testing.T, ctx context.Context, r UploadRepo, raw []byte) UploadPlan {
	p := plan20(raw)
	begin20(t, ctx, r, p)
	// 两块样本先收末块，验证不完整时拒绝。
	if len(raw) > perstore.ChunkSize {
		if _, err := r.Receive(ctx, part20(p, 2, raw[perstore.ChunkSize:])); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Attach(ctx, p, adopt20()); err == nil {
			t.Fatal("缺少首块仍可归单")
		}
		raw = raw[:perstore.ChunkSize]
	}
	if _, err := r.Receive(ctx, part20(p, 1, raw)); err != nil {
		t.Fatal(err)
	}
	return p
}

// adopt20 合成已获准使用事项，替代调用方业务事务中的挂接动作。
func adopt20() Adoption {
	u := use19()
	u.Command = 5
	return Adoption{Use: u, Bind: func(context.Context, *ent.Tx, UploadedAsset) error { return nil }}
}

// TestPER0020Attach 只有核实的合件才能挂接，正式用途独立于临时件。
func TestPER0020Attach(t *testing.T) {
	r, ctx, now := fixture20(t)
	raw := image20(t)
	p := send20(t, ctx, r, raw)
	asset, err := r.Attach(ctx, p, adopt20())
	if err != nil {
		t.Fatal(err)
	}
	db := r.Store.DB
	row := db.HcmPerAsset.Query().OnlyX(ctx)
	if row.ID != asset.ID || row.SecretID != asset.Ref.ID || !row.FirstAt.Equal(*now) || row.Edition != p.Edition {
		t.Fatal("归属不符")
	}
	verifyCopy20(t, ctx, r, raw)
	// 已受理重试只能查既有进度，不得再建一件。
	*now = now.Add(25 * time.Hour)
	replay20(t, ctx, r, p)
}

// replay20 已受理同一命令只准回查。
func replay20(t *testing.T, ctx context.Context, r UploadRepo, p UploadPlan) {
	if v := begin20(t, ctx, r, p); v.State != "ATTACHED" {
		t.Fatal("受理后未能回查")
	}
	p.Command++
	if _, err := r.Begin(ctx, p); err == nil {
		t.Fatal("换命令重复受理")
	}
}

// verifyCopy20 新件有独立随机身份和加密键，旧分块均已封闭。
func verifyCopy20(t *testing.T, ctx context.Context, r UploadRepo, raw []byte) {
	db := r.Store.DB
	row := db.HcmPerSecret.Query().OnlyX(ctx)
	plain, err := r.Store.Keys.verify(row)
	if err != nil || !bytes.Equal(plain, raw) || row.Item != "ASSET" || bytes.Contains(*row.Cipher, raw) {
		t.Fatal("正式副本未独立密存")
	}
	for _, part := range db.HcmPerPart.Query().AllX(ctx) {
		if part.State != "CLOSED" || part.ObjectKey == row.UID {
			t.Fatal("沿用临时分块")
		}
	}
}

// TestPER0020CommitDeadline 归单最后一步跨到期必须回滚原件、资料和临时授权切换。
func TestPER0020CommitDeadline(t *testing.T) {
	r, ctx, now := fixture20(t)
	p := send20(t, ctx, r, image20(t))
	a := adopt20()
	// 在同事务业务引用即将完成时推进时钟。
	invoked := false
	a.Bind = func(context.Context, *ent.Tx, UploadedAsset) error {
		invoked = true
		*now = now.Add(24 * time.Hour)
		return nil
	}
	// 不能以较早的受理检查代替提交时刻。
	if _, err := r.Attach(ctx, p, a); err == nil || !invoked {
		t.Fatal("未在提交点复核截止")
	}
	db := r.Store.DB
	if db.HcmPerAsset.Query().CountX(ctx) != 0 || db.HcmPerSecret.Query().CountX(ctx) != 0 || db.HcmPerRetention.Query().CountX(ctx) != 0 {
		t.Fatal("到期残留正式资料")
	}
}

// TestPER0020Forgery 伪造图片头即便声明摘要正确也不能生成原件。
func TestPER0020Forgery(t *testing.T) {
	r, ctx, _ := fixture20(t)
	p := send20(t, ctx, r, image20(t)[:24])
	if _, err := r.Attach(ctx, p, adopt20()); err == nil || r.Store.DB.HcmPerAsset.Query().CountX(ctx) != 0 {
		t.Fatal("仅检查了扩展名或前缀")
	}
}
