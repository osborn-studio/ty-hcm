// 遮住后能露出几位只由号码长度决定，工资不走这里。
package data

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestMaskTail 满八位才给后四位，按字符计算，不会切坏中文或字母。
func TestMaskTail(t *testing.T) {
	for number, want := range map[string]string{
		"": "", "000007": "", "1234567": "", "12345678": "5678",
		"99000020000229001X": "001X", "000012345678": "5678", "护照甲乙丙丁戊己": "丙丁戊己",
	} {
		require.Equal(t, want, maskTail(number), number)
	}
}

// TestOpenCard 受损或缺项的整卡报错，不当作没有登记。
func TestOpenCard(t *testing.T) {
	card, err := openCard([]byte(`{"name":"合成银行","number":"000012345678"}`))
	require.NoError(t, err)
	require.Equal(t, storedCard{Name: "合成银行", Number: "000012345678"}, card)
	for _, raw := range []string{"", "{}", `{"name":"合成银行"}`, `{"number":"000012345678"}`} {
		_, err = openCard([]byte(raw))
		require.Error(t, err, raw)
	}
}
