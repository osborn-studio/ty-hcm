// 重开资料候选的单元回归。获准用途和绝对截止仍由正式仓储在锁内检查。
package data

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0043CurrentPhoto 仍在职且卡版不变才使用本单对应照片，换卡必须重新提交。
func TestPER0043CurrentPhoto(t *testing.T) {
	for _, changed := range []bool{false, true} {
		secret := int64(77)
		row := &ent.HcmPerProfile{FieldCode: "CARD", Edition: 3, ID: 88, SecretID: &secret}
		value := FormValue{Ref: secret, Edition: row.Edition, Source: "SHARED"}
		photo := FormValue{Ref: 96, Edition: 1, Source: "SELF"}
		m := ReissueMaterials{Shared: true}
		m.original.Fields = map[string]FormValue{"bank.number": value, "bank.name": value, "bank.photo": photo}
		if changed {
			row.Edition++
		}
		// 同一工作范围的合法现值可以继续核验，不能用新卡号拼旧卡面。
		require.NoError(t, m.currentFields([]*ent.HcmPerProfile{row}))
		if changed {
			require.NotContains(t, m.original.Fields, "bank.photo")
			require.True(t, m.Changed)
		} else {
			require.Equal(t, photo.Ref, m.original.Fields["bank.photo"].Ref)
			require.False(t, m.Changed)
		}
	}
}
