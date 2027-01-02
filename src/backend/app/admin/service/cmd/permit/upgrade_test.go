// 旧版结构升级不归本命令办理，但说法必须准确，不能让人以为已经装好。
package main

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/migrations"
)

// TestPermitOldGuard 同是 0011，只有指纹等于本版目标时才算装完。
func TestPermitOldGuard(t *testing.T) {
	m := manifest{Kind: kindInventory, Schema: "hrm", Stage: "0011", Target: migrations.PERGuardFingerprint()}
	for fingerprint, want := range map[string]error{m.Target: errDone, syntheticDigest("d"): errOutdated} {
		m.Fingerprint = fingerprint
		_, err := m.next()
		require.ErrorIs(t, err, want)
		// 清点当场就要把同样的话告诉执行人。
		var tip bytes.Buffer
		require.NoError(t, command{out: &bytes.Buffer{}, tip: &tip}.report(m))
		require.Contains(t, tip.String(), want.Error())
	}
	require.NotContains(t, errOutdated.Error(), "不用再签")
}
