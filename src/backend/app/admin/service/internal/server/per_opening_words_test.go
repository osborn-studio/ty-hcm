// 在职名单某一格写错时只指出那一行，不能让整份名单检查不了。
package server_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/perfile"
)

// openingWordsEnv 按正式配置发布模板、启用日和两项授权，返回可以检查名单的环境。
func openingWordsEnv(t *testing.T) *formal0037 {
	t.Helper()
	x := startFormal0037(t)
	openingGrant60(t, x)
	openingFile60(t, x)
	return x
}

// openingWordRow 一名资料齐全的虚构员工，只把指定的一列改成给定的字。
func openingWordRow(column int, word string) []string {
	row := openingNameRow60("写错字的人", "0011", "WX000011")
	row[column] = word
	return row
}

// previewWords 检查给定的几行，每次都要正常答复，返回答复和全部问题。
func previewWords(t *testing.T, x *formal0037, rows ...[]string) (object, []object) {
	t.Helper()
	answer := x.reader.call(t, openingPath60+"preview", openingRequest60("rule-HISTORY", openingNameContent60(t, rows...)), 200)
	// 没有问题时接口不带这一项。
	list, _ := answer["issues"].([]any)
	out := make([]object, len(list))
	for i, v := range list {
		out[i] = v.(object)
	}
	return answer, out
}

// TestOpeningWrongWords 任何一列写了不认识的字，都只指出那一行，同一份里的其他人照常能办。
func TestOpeningWrongWords(t *testing.T) {
	x := openingWordsEnv(t)
	raw, err := perfile.OpeningLayout.Template(nil)
	require.NoError(t, err)
	sheets, err := perfile.ReadWorkbook(raw)
	require.NoError(t, err)
	// 姓名、号码和开户银行本来就可以是任意文字，不在此列。
	free := []string{"姓名", "证件号码", "原工号", "开户银行"}
	for i, name := range sheets[0].Rows[0] {
		if slices.Contains(free, name) {
			continue
		}
		t.Run(name, func(t *testing.T) {
			bad := openingWordRow(i, "写错了")
			// 名单里只有这一个人时，也要说清是哪一行。
			alone, issues := previewWords(t, x, bad)
			require.Equal(t, "INVALID", alone["state"])
			requireWordIssue(t, issues, 2)
			// 前面多一个没有问题的人，那个人不受影响。
			both, issues := previewWords(t, x, openingNameRow60("没写错的人", "0010", "WX000010"), bad)
			require.Equal(t, []any{float64(2)}, both["eligibleRows"])
			requireWordIssue(t, issues, 3)
		})
	}
}

// requireWordIssue 问题只落在写错的那一行，每条都说明哪里不对和怎么改。
func requireWordIssue(t *testing.T, issues []object, line int) {
	t.Helper()
	require.NotEmpty(t, issues)
	for _, v := range issues {
		require.EqualValues(t, line, v["row"])
		require.NotEmpty(t, v["problem"])
		require.NotEmpty(t, v["fix"])
	}
}

// TestOpeningDocumentWord 证件类型写了页面上没有的字，说明是这一列，并列出能填的三种。
func TestOpeningDocumentWord(t *testing.T) {
	x := openingWordsEnv(t)
	for _, word := range []string{"驾驶证", "passport", "护 照"} {
		_, issues := previewWords(t, x, openingWordRow(2, word))
		require.Len(t, issues, 1)
		require.Equal(t, "证件类型不是可选的类型", issues[0]["problem"])
		require.Equal(t, "填写居民身份证、护照或其他", issues[0]["fix"])
		// 写错的原文不回显。
		require.False(t, strings.Contains(issues[0]["problem"].(string)+issues[0]["fix"].(string), word))
	}
	// 能填的几种写法照常通过。
	for _, word := range []string{"护照", "其他"} {
		answer, issues := previewWords(t, x, openingWordRow(2, word))
		require.Empty(t, issues)
		require.Equal(t, "ELIGIBLE", answer["state"])
	}
}
