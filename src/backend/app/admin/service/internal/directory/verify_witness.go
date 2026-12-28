// 当面核对按当前锁内办理稿定位每项的当前原件及版本。
package directory

import (
	"encoding/json"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// WitnessAssets 返回一项当前引用的原件，照片对照取当前比对版本。
func (x *VerifyWork) WitnessAssets(d *ent.HcmPerDocket, item string) ([]per.Original, error) {
	if x == nil || d == nil || d.Kind != "ENTRY" || d.EffectiveOn == nil || item == "" {
		return nil, roles.ErrInvalid
	}
	if field, ok := VerifyPhotoField(item); ok {
		j, err := data.CurrentPhoto(d, field, d.EffectiveOn.Format(time.DateOnly), "MANUAL")
		if err != nil {
			return nil, err
		}
		return []per.Original{{ID: j.Asset, Edition: j.Edition}}, nil
	}
	return witnessPhotoAssets(d, item)
}

// witnessPhotoAssets 整件证件和银行卡按当前办理稿的原件集合取件。
func witnessPhotoAssets(d *ent.HcmPerDocket, item string) ([]per.Original, error) {
	var content struct {
		Originals per.OriginalSet `json:"originals"` // 身份证或他证多面
		Card      per.Original    `json:"card"`      // 整张工资卡
	}
	if json.Unmarshal(d.Form, &content) != nil {
		return nil, roles.ErrConflict
	}
	// 证件按当前多面集合，银行卡只取当前整卡。
	switch item {
	case "identity.photo":
		if len(content.Originals.Files) > 0 {
			return content.Originals.Files, nil
		}
	case "bank.photo":
		if content.Card.ID > 0 && content.Card.Edition > 0 {
			return []per.Original{content.Card}, nil
		}
	}
	return nil, roles.ErrConflict
}
