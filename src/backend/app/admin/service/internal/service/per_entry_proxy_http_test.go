// 代录正式入口的原件票据、核验状态和资料格式边界。
package service

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0036ProxyAssetRef 上传回执必须同时携带资产编号和版本。
func TestPER0036ProxyAssetRef(t *testing.T) {
	id, edition, err := parseProxyAsset("41:7")
	require.NoError(t, err)
	require.Equal(t, int64(41), id)
	require.Equal(t, int64(7), edition)
	for _, raw := range []string{"", "41", "41:0", "041:7", "41:07", "x:1", "1:1:1"} {
		_, _, err = parseProxyAsset(raw)
		require.Error(t, err, raw)
	}
}

// TestPER0036VerifyStateConversion 核验现况与本人答复使用同一资料版，权限摘要保持稳定。
func TestPER0036VerifyStateConversion(t *testing.T) {
	st := verifyStateFixture()
	st.Owner.Actor = "clerk"
	got := verificationFromState(st, "company:store")
	require.Equal(t, "CHECK", got.Answer.State)
	require.Equal(t, []string{"phone"}, got.Answer.Keys)
	require.Equal(t, "company:store", got.Owner.Authority)
	require.Equal(t, int32(2), got.Results["phone"].Generation)
	require.Equal(t, got.Owner, got.Results["phone"].SeenBy)
}

// TestPER0036EntryProfileRules 手机只接受明确区号和数字，本地未登记的其他证件一律拒绝。
func TestPER0036EntryProfileRules(t *testing.T) {
	rules := entryProfileRules{}
	require.True(t, rules.PhoneAllowed("86", "13800000000"))
	require.False(t, rules.PhoneAllowed("", "13800000000"))
	require.False(t, rules.PhoneAllowed("86", "abc"))
	require.True(t, rules.DocumentAllowed("PASSPORT", "E12345678"))
	require.True(t, rules.DocumentAllowed("OTHER", "E12345678"))
	// 遮住的号码、页面上没有的证件类型，以及要另行校验的居民身份证都不走这条规则。
	require.False(t, rules.DocumentAllowed("PASSPORT", "E1234***8"))
	require.False(t, rules.DocumentAllowed("LIBRARY_CARD", "E12345678"))
	require.False(t, rules.DocumentAllowed("CN_ID", "E12345678"))
}

// TestPER0036ProxyBothSlots 核对按实际文件版本，不可只取最后上传的一面或把字段版当作资产版。
func TestPER0036ProxyBothSlots(t *testing.T) {
	c := data.FormContent{Fields: map[string]data.FormValue{"identity.photo": {Ref: 42, Edition: 7}, "bank.photo": {Ref: 43, Edition: 4}}}
	c.Originals.Files = []per.Original{{ID: 41, Edition: 3, Category: "ID_FRONT"}, {ID: 42, Edition: 2, Category: "ID_BACK"}}
	c.Card = per.Original{ID: 43, Edition: 1, Category: "BANK_CARD"}
	values := photoValues(data.EntryForm{Content: c})
	require.Equal(t, "41:3,42:2", values["identity.photo"])
	require.Equal(t, "43:1", values["bank.photo"])
}
