// 在职名单里抄了遮住后的证件号码，检查时就要指出来，不能带进员工档案。
package server_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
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

// wrongResident 一种填错的居民身份证号码。
type wrongResident struct {
	name   string // 错在哪里
	number string // 名单里写的号码，地区都不存在
}

// wrongResidents 四种常见的填法，除了带星号的，其余都是数字，只看长度和字符发现不了。
func wrongResidents() []wrongResident {
	good := document0037(1)
	// 校验码换成另一个数字，前 17 位不动。
	last := "0"
	if good[17:] == last {
		last = "1"
	}
	return []wrongResident{
		{"带星号", good[:6] + "********" + good[14:]},
		{"只有尾号", good[14:]},
		{"日期不存在", residentNumber("99000020000230001")},
		{"校验码不对", good[:17] + last},
	}
}

// TestOpeningResidentNumber 居民身份证和入职填写用同一份规则。写错的只指出那一行，不回显号码，其他人照常能办。
func TestOpeningResidentNumber(t *testing.T) {
	x := openingWordsEnv(t)
	good := openingNumberRow("居民身份证", document0037(2))
	good[0], good[4] = "没写错的人", "0010"
	for _, kind := range []string{"身份证", "居民身份证"} {
		for _, bad := range wrongResidents() {
			t.Run(kind+bad.name, func(t *testing.T) {
				answer, issues := previewWords(t, x, good, openingNumberRow(kind, bad.number))
				require.Equal(t, []any{float64(2)}, answer["eligibleRows"])
				require.Len(t, issues, 1)
				require.EqualValues(t, 3, issues[0]["row"])
				require.Equal(t, "证件号码不是有效的居民身份证号码", issues[0]["problem"])
				require.Equal(t, "照证件原件填写完整的 18 位号码，核对出生日期和最后一位", issues[0]["fix"])
				// 整份答复里都不能出现填写的号码。
				raw, err := json.Marshal(answer)
				require.NoError(t, err)
				require.NotContains(t, string(raw), bad.number)
			})
		}
	}
}

// TestOpeningNumberDirect 不经检查直接提交，写错的号码也不能受理。
func TestOpeningNumberDirect(t *testing.T) {
	x := openingWordsEnv(t)
	for _, row := range [][]string{openingNumberRow("身份证", wrongResidents()[3].number), openingNumberRow("护照", "E12****78")} {
		q := openingRequest60("rule-HISTORY", openingNameContent60(t, row))
		q["snapshot"] = strings.Repeat("a", 64)
		x.reader.call(t, openingPath60+"submit", q, 400)
	}
	require.Zero(t, x.db.Client.HcmPerGroup.Query().CountX(x.ctx))
}

// residentX 找一个以 X 结尾的虚构号码。
func residentX(t *testing.T) string {
	t.Helper()
	for n := range 99 {
		if number := document0037(n + 1); strings.HasSuffix(number, "X") {
			return number
		}
	}
	t.Fatal("没有找到以 X 结尾的虚构号码")
	return ""
}

// TestOpeningResidentLetter 最后一位写小写 x 也能办，和入职一样按大写保存和比对。
func TestOpeningResidentLetter(t *testing.T) {
	x := openingWordsEnv(t)
	upper := residentX(t)
	lower := strings.ToLower(upper)
	// 同一份里大小写各写一次，就是同一个人重复了。
	_, issues := previewWords(t, x, openingNumberRow("身份证", upper), openingNumberRow("居民身份证", lower))
	require.NotEmpty(t, issues)
	sent := submitOpeningName60(t, x, openingNumberRow("身份证", lower))
	require.Equal(t, upper, openedRow(t, x)["identity.number"])
	// 核对后留下的证件归属按大写计算。
	reviewOpeningName60(t, x, sent, 200)
	want, err := x.store.Keys.DocumentMarker("ID", []byte(upper))
	require.NoError(t, err)
	got := x.db.Client.HcmPerIdentifier.Query().Where(hcmperidentifier.Kind("VERIFIED")).OnlyX(x.ctx)
	require.Equal(t, want, got.ValueKey)
}
