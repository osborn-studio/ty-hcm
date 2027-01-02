// 任务 0016：同一人在两个账套的公司都有工作时，两家公司都能打开详情并点「查看」。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	view "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
)

// openCrossBook16 员工先在第一个账套在册，再补录第二个账套的公司。依次返回两个账套里的同一名经办。
func openCrossBook16(t *testing.T) (*formal0037, *formal0037) {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: detailCatalog5})
	// 查看详情的授权要先有，建第二个账套时才会一起带过去。
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	b := setupCrossBook60(t, x)
	// 公司没有定过资料项范围时，名单和详情都不给看，第二家公司要先定好。
	seedMatrix12(t, x.approvalEnv, "co2")
	person, _ := bookEmployee60(t, b, "co1")
	submitBookSupplement60(t, b, person.ID)
	// 逐层复制后只换登录，第一个账套的登录保持不变。
	match, env, other := *x.matchEnv, *x.approvalEnv, *x
	match.reader = b.makerUI
	env.matchEnv, other.approvalEnv = &match, &env
	return x, &other
}

// viewsIn16 取一个账套里证件号和卡号的查看记录。
func viewsIn16(x *formal0037, book int64) []*ent.HcmPerViewLog {
	return x.db.Client.HcmPerViewLog.Query().Where(view.BookID(book), view.Purpose("DETAIL"), view.FieldCodeIn("ID", "CARD")).AllX(x.ctx)
}

// TestPERMask16CrossBook 资料在第一个账套登记，第二个账套照样能看。记录写明是谁在哪个账套看的，只在登记的账套里记原单号。
func TestPERMask16CrossBook(t *testing.T) {
	first, second := openCrossBook16(t)
	values := map[*formal0037]object{first: {}, second: {}}
	for x, got := range values {
		q, item := detailRow5(t, x, "合成上级")
		for _, key := range []string{"identity.number", "bank.number"} {
			got[key] = x.openMasked16(t, q, item, key)
			require.NotEmpty(t, got[key], key)
		}
	}
	// 两家公司用的是同一份资料。
	require.Equal(t, values[first], values[second])
	book := first.db.Client.HcmBook.Query().AllX(first.ctx)
	require.Len(t, book, 2)
	for _, b := range book {
		rows := viewsIn16(first, b.ID)
		require.Len(t, rows, 2)
		for _, row := range rows {
			// 人员、资料和查看人不管在哪个账套都要记清。
			require.NotNil(t, row.PersonID)
			require.NotZero(t, row.SecretID)
			require.Equal(t, int64(first.maker.User.UserID), row.UserID)
			require.Equal(t, b.ID == first.book.ID, row.CaseID != nil)
		}
	}
}
