// 在职名单超过 64 KB 时，从模板、检查到逐人提交都要办得成。
package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/perfile"
)

// openingCrowd 在合格的一人后面加上虚构的人，证件和原工号各不相同。浏览器测试的造数也用它。
func openingCrowd(t *testing.T, first []string, people int) string {
	t.Helper()
	raw, err := perfile.OpeningLayout.Template(nil)
	require.NoError(t, err)
	sheet, err := perfile.ReadWorkbook(raw)
	require.NoError(t, err)
	sheet[0].Rows = append(sheet[0].Rows, first)
	for i := 1; i < people; i++ {
		row := append([]string{}, first...)
		// 姓名、证件号码和原工号按序号变化，随机尾数让文件不会压得太小。
		row[0], row[3], row[4] = fmt.Sprintf("虚构%05d", i), rand.Text()[:12]+fmt.Sprint(i), fmt.Sprintf("%06d", i)
		sheet[0].Rows = append(sheet[0].Rows, row)
	}
	raw, err = perfile.Workbook(sheet)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(raw)
}

// TestOpeningSizeFlow 两千人的名单能检查，合格的人逐个提交，每次都带同一份文件和快照。
func TestOpeningSizeFlow(t *testing.T) {
	x := startFormal0037(t)
	openingGrant60(t, x)
	// 先发布模板和启用日，再造两千人的名单。
	openingFile60(t, x)
	book := openingCrowd(t, openingNameRow60("虚构00000", "0009", "000000000009"), 2000)
	q := object{"objectId": "a", "templateKey": "rule-HISTORY", "requestId": rand.Text(), "content": book}
	require.Greater(t, len(book), 65536)
	first := x.reader.call(t, openingPath60+"preview", q, 200)
	require.EqualValues(t, 2000, first["total"])
	rows := first["eligibleRows"].([]any)
	require.GreaterOrEqual(t, len(rows), 2)
	q["snapshot"] = first["snapshot"]
	// 提交第一个人不会让后面的人重新检查。
	for _, row := range rows[:2] {
		q["firstRow"] = row
		require.Equal(t, "PENDING", x.reader.call(t, openingPath60+"submit", q, 200)["state"])
	}
	// 放宽的只是文件，其余字段加起来仍按普通上限。
	q["snapshot"] = strings.Repeat("a", 70_000)
	x.reader.call(t, openingPath60+"submit", q, 400)
}
