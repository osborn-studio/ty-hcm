// 同名原件可以在已持交易锁的流程内访问，此路径同样需要重验核查组的经办绑定。
package localdb

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPER0028FormerOwner 原件、池行与旧组摘要均有效时，旧经办下冻结的候选组仍不得用于当前经办。
func TestPER0028FormerOwner(t *testing.T) {
	f := issuedGuard(t)
	q, store, raw := f.originals28(t)
	id := f.copy28(t, store, q, raw)
	// 仅模拟旧分组快照的经办绑定，其他原件、主体、组代与来源不变。
	q.Command.Set.Binding++
	q.Command.Check.Set = q.Command.Set.Digest()
	f.db.Client.HcmPerReview.UpdateOneID(q.Command.Review).SetSetDigest(q.Command.Check.Set).ExecX(f.ctx)
	access := f.nameAccess28(q, store)
	request, err := access.Request(f.ctx, id)
	require.NoError(t, err)
	repo := access.Repo()
	file, err := repo.Start(f.ctx, request)
	clear(file.Bytes)
	require.Error(t, err)
}
