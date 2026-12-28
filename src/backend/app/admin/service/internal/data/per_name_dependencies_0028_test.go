// 代录和审批入口都必须区分依赖缺失与真实无候选。
package data

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPER0028ProxyDependencies 代录确认缺少查重依赖时不能继续，审批重读也须明确报错。
func TestPER0028ProxyDependencies(t *testing.T) {
	ctx, c, _ := formFixture(t)
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	d := reviewDocket{row: tx.HcmPerDocket.Query().OnlyX(ctx)}
	m := ProxyMaterials{Review: EntryReviewCommand{Action: "PROXY_SUBMIT", Command: 1}}
	require.ErrorIs(t, m.settleOnSubmit(ctx, tx, d), ErrPERDependency)
	_, ok, err := m.Store.EntryNameMatchFor(ctx, tx, d.row)
	require.ErrorIs(t, err, ErrPERDependency)
	require.False(t, ok)
	// 已有密钥簿，但缺少证件用途，同样不得把查重当成已完成。
	m.Store.Keys, err = NewSecretKeys(keys19("NAME"))
	require.NoError(t, err)
	require.ErrorIs(t, m.settleOnSubmit(ctx, tx, d), ErrPERDependency)
	_, _, err = m.Store.EntryNameMatchFor(ctx, tx, d.row)
	require.ErrorIs(t, err, ErrPERDependency)
	// 命令缺失时即便已有资料密钥也不能跳过留证。
	m.Store.Keys, err = NewSecretKeys(keys19("NAME", "ID"))
	require.NoError(t, err)
	m.Review.Command = 0
	require.ErrorIs(t, m.settleOnSubmit(ctx, tx, d), ErrPERDependency)
	require.NoError(t, tx.Rollback())
}
