// 查重要认得一个人合并前后的全部标识。
package perstore

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPersonGroup 保留档排在最前，只收同一个人的旧标识。没有标识的不与任何人归为同一人。
func TestPersonGroup(t *testing.T) {
	aliases := map[string]string{"old": "root", "older": "old", "else": "other"}
	for _, key := range []string{"root", "old", "older"} {
		got := PersonGroup(key, aliases)
		require.Equal(t, "root", got[0])
		require.ElementsMatch(t, []string{"root", "old", "older"}, got)
	}
	require.Equal(t, []string{"alone"}, PersonGroup("alone", aliases))
	require.Equal(t, []string{""}, PersonGroup("", aliases))
}
