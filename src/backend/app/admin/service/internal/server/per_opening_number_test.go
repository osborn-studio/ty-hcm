// 在职名单里抄了遮住后的证件号码，检查时就要指出来，不能带进员工档案。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// openingNumberRow 一名资料齐全的虚构员工，换成给定的证件类型和号码。
func openingNumberRow(kind, number string) []string {
	row := openingWordRow(2, kind)
	row[3] = number
	return row
}

// TestOpeningMaskedNumber 护照和其他证件抄了带星号或圆点的号码，只指出那一行，同一份里的其他人照常能办。
func TestOpeningMaskedNumber(t *testing.T) {
	x := openingWordsEnv(t)
	good := openingNameRow60("没写错的人", "0010", "WX000010")
	for _, kind := range []string{"护照", "其他"} {
		for _, number := range []string{"E12****78", "****5678", "＊＊＊＊5678", "••••5678"} {
			answer, issues := previewWords(t, x, good, openingNumberRow(kind, number))
			require.Equal(t, []any{float64(2)}, answer["eligibleRows"], kind+number)
			require.Len(t, issues, 1)
			require.EqualValues(t, 3, issues[0]["row"])
			require.Equal(t, "证件号码不是证件上的完整号码", issues[0]["problem"])
			require.Equal(t, "照证件原件填写完整号码，不能带星号或圆点，最多 64 位", issues[0]["fix"])
		}
		// 完整号码照常通过，字母和前面的零都保留。
		answer, issues := previewWords(t, x, openingNumberRow(kind, "E0123456"))
		require.Empty(t, issues)
		require.Equal(t, "ELIGIBLE", answer["state"])
	}
}
