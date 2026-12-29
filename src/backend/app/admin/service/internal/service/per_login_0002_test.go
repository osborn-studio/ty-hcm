// 入职登录名预查只计经办用户，不缓存被查询的账号。
package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestPERPage0002Limit 同一经办的预查窗口不影响其他经办人。
func TestPERPage0002Limit(t *testing.T) {
	now := time.Now()
	const id = uint32(29999992)
	for range 30 {
		require.True(t, allowLoginCheck(id, now))
	}
	require.False(t, allowLoginCheck(id, now))
	require.True(t, allowLoginCheck(id+1, now))
	require.True(t, allowLoginCheck(id, now.Add(time.Minute)))
}
