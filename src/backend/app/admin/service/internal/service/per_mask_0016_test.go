// 遮住的样子只用来看，填回表单或直接发请求都不能当作新号码保存。
package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/roles"
)

// masked16 页面和其他系统常见的遮住写法。
var masked16 = []string{"•••• 001X", "••••••", "********001X", "＊＊＊＊001X", "9900**********001X"}

// TestPERMask16Document 更正证件时，带星号或圆点的号码无论哪种证件都拒绝。
func TestPERMask16Document(t *testing.T) {
	rules := profileRules{}
	require.True(t, rules.DocumentAllowed("PASSPORT", "TEST0001"))
	s := ProfileService{Rules: rules}
	for _, number := range masked16 {
		for _, kind := range []string{"PASSPORT", "OTHER", "CN_ID"} {
			require.False(t, s.validDocument(kind, number), kind+number)
		}
	}
}

// TestPERMask16Card 换工资卡时，带星号或圆点的卡号拒绝，真号码照常接受。
func TestPERMask16Card(t *testing.T) {
	b := CardBasis{Scope: scope27("requestCard"), Name: "合成姓名", Photo: 31, Edition: 1}
	in := CardChange{Number: "0000 1234 5678", Bank: "合成银行", Holder: "合成姓名", Reason: "换卡", Photo: 31, Edition: 1}
	_, err := b.normalize(in)
	require.NoError(t, err)
	for _, number := range masked16 {
		in.Number = number
		_, err = b.normalize(in)
		require.ErrorIs(t, err, roles.ErrInvalid, number)
	}
}
