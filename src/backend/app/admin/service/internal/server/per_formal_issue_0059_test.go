// 正式批量发单只用模板实发的登记号，回读不得再次开户或产生第二份登记。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPER0059FormalIssue 先办理一组，断线后按同一预检继续整批，再重放核对原回执。
func TestPER0059FormalIssue(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	openFirst60(t, x)
	db, ctx := x.db.Client, x.ctx
	before := db.User.Query().CountX(ctx)
	q := uploadIntake57(t, x, hireFile57(t, x))
	p := x.reader.call(t, intakePath57+"preview", q, 200)
	lines := p["lines"].([]any)
	require.Len(t, lines, 2)
	q["snapshot"] = p["snapshot"]
	q["keys"] = []string{lines[0].(object)["key"].(string)}
	x.reader.call(t, intakePath57+"confirm", q, 200)
	require.Equal(t, 1, db.HcmPerEntryAccess.Query().CountX(ctx))
	// 继续同一份原件，已办第一人不得漏回执或重发。
	delete(q, "keys")
	x.reader.call(t, intakePath57+"confirm", q, 200)
	again := x.reader.call(t, intakePath57+"confirm", q, 200)
	checkHireReceipt59(t, x, again, before)
}

// checkHireReceipt59 实查两份不同的本人填写资格和回执，首位上级以外无正式雇佣。
func checkHireReceipt59(t *testing.T, x *formal0037, out object, before int) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	require.Equal(t, before+2, db.User.Query().CountX(ctx))
	require.Equal(t, 2, db.HcmPerEntryAccess.Query().CountX(ctx))
	require.Equal(t, 1, db.HcmPerEmployment.Query().CountX(ctx))
	seen := map[string]bool{}
	for _, item := range out["lines"].([]any) {
		line := item.(object)
		require.Equal(t, "ACCEPTED", line["state"])
		require.NotEmpty(t, line["caseId"])
		seen[line["caseId"].(string)] = true
	}
	require.Len(t, seen, 2)
}
