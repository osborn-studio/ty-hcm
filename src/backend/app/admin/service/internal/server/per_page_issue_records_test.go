// 发起回执重放不重复生成办理记录，每张入职单都须能回读本次发起。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestPERPage0005BatchRecords 每行按独立入职单读取，不把同批其他人的发起混进来。
func TestPERPage0005BatchRecords(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	sheet := hireSheet58(publishIntake58(t, x, 2, 0), x)
	q, _ := preview58(t, x, sheet)
	first := x.reader.call(t, intakePath57+"confirm", q, 200)
	again := x.reader.call(t, intakePath57+"confirm", q, 200)
	ids := intakeCases58(t, first)
	require.Len(t, ids, 2)
	require.Equal(t, ids, intakeCases58(t, again))
	for _, id := range ids {
		checkIssuedRecord(t, x.reader, id)
	}
}

// TestPERPage0005ManualRecords 手工直接发起及原号回放只展示本单的一次发起。
func TestPERPage0005ManualRecords(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	q := issueBody34(x, "")
	delete(q, "registration")
	first := x.reader.call(t, issuePath, q, 200)
	require.Equal(t, first, x.reader.call(t, issuePath, q, 200))
	checkIssuedRecord(t, x.reader, first["caseId"])
}

// checkIssuedRecord 只展示办理时间、动作和处置人，不公开后台命令。
func checkIssuedRecord(t *testing.T, f *fixture, id any) {
	t.Helper()
	page := f.call(t, verifyPath+"read", object{"caseId": id, "purpose": "DETAIL"}, 200)
	require.Equal(t, "FILL", page["stage"])
	require.Len(t, page["records"], 1)
	row := page["records"].([]any)[0].(object)
	require.Equal(t, "发起入职", row["action"])
	require.NotEmpty(t, row["handler"])
	_, err := time.Parse(time.RFC3339, row["at"].(string))
	require.NoError(t, err)
	require.NotContains(t, row, "commandId")
}
