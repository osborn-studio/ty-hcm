// 每次请求重新解析工作簿并从独立事务已提交的事件重取前件。
package service

import (
	"context"
	"encoding/json/v2"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perselect"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// reloadHire59 前件只取已经实际落库的登记和回执，不能继续使用上次的预检对象。
func reloadHire59(t *testing.T, db *ent.Client, raw []byte) HirePreview {
	t.Helper()
	events := db.HcmEvent.Query().AllX(viewer.NewSystemViewerContext(t.Context()))
	return previewRawHires(t, raw, func(x HireIndex) {
		checkedHires(x)
		for _, e := range events {
			var r perstore.ImportReceipt
			if err := json.Unmarshal(e.Details, &r); err != nil {
				t.Fatal(err)
			}
			h := perselect.LineHistory{Group: r.Ref.Key, Digest: r.Ref.Digest, State: r.State, Attempt: r.Ref.Attempt, Count: 1}
			x.Index.History[r.Ref.Key] = perselect.PriorLine{Record: h, ID: r.Lines[0].Item}
		}
	})
}

// interrupted59 只在第一人事务实际返回成功之后切断请求。
type interrupted59 struct {
	LockedHires
	stop context.CancelFunc // 取消上层请求，不影响已提交事务。
}

// WithRegistration 在真实企业锁、回执与账号事务提交后取消余下的循环。
func (p interrupted59) WithRegistration(ctx context.Context, k HireKey, run func(HireIssuer) error) error {
	err := p.LockedHires.WithRegistration(ctx, k, run)
	if err == nil {
		p.stop()
	}
	return err
}

// TestPER0059ResumeFresh 用原整批请求和重新预检所得对象继续乙，甲只能读原回执。
func TestPER0059ResumeFresh(t *testing.T) {
	db := database59(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	raw := received59(t)
	p := reloadHire59(t, db, raw)
	sel := directory.ImportSelection{Snapshot: p.Snapshot()}
	short, stop := context.WithCancel(ctx)
	defer stop()
	first, e := p.Confirm(short, p.plan.Basis.First, sel, interrupted59{atomic59(db, false), stop})
	if e != context.Canceled || len(first) != 1 || first[0].State != "FILL" {
		t.Fatal("未在首人提交后中断", first, e)
	}
	count59(t, ctx, db, 1)
	// 重试须经过完整的文件与登记重读，不能对首次预检对象再次调用确认。
	again := reloadHire59(t, db, raw)
	next, e := again.Confirm(ctx, p.plan.Basis.First, sel, atomic59(db, false))
	if e != nil || len(next) != 2 || next[0].State != "ACCEPTED" || next[0].Case != first[0].Case || next[1].State != "FILL" || next[1].Case == first[0].Case {
		t.Fatal("原请求不能逐人续办", e, next)
	}
	count59(t, ctx, db, 2)
}

// received59 同一已签收工作簿只打包一次，后续确认必须重新解析其原始字节。
func received59(t *testing.T) []byte {
	t.Helper()
	raw, err := perfile.Workbook(hireSheet(t))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
