// 在限了内存的容器里，检查一份接近 20 MB 的名单，同时收三张大照片，看后端的内存够不够。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/perfile"
)

// bulkyRoster 一万人的名单，备注里放随机文字，让文件接近 20 MB 的上限。
func bulkyRoster(t *testing.T) string {
	t.Helper()
	raw, err := perfile.OpeningLayout.Template(nil)
	require.NoError(t, err)
	sheet, err := perfile.ReadWorkbook(raw)
	require.NoError(t, err)
	for i := range perfile.MaxRows {
		row := openingNameRow60(fmt.Sprintf("虚构%05d", i), fmt.Sprintf("%06d", i), fmt.Sprintf("%012d", i))
		// 随机文字压不小，文件大小主要由它决定。
		noise := make([]byte, 1900)
		_, _ = rand.Read(noise)
		row[len(row)-1] = base64.StdEncoding.EncodeToString(noise)
		sheet[0].Rows = append(sheet[0].Rows, row)
	}
	raw, err = perfile.Workbook(sheet)
	require.NoError(t, err)
	// 太小就量不出最坏情况。
	require.Greater(t, len(raw), 18<<20)
	return base64.StdEncoding.EncodeToString(raw)
}

// sendRaw 以经办人的身份发一份正文，只返回状态码。
func (f *fixture) sendRaw(path string, body []byte) int {
	q := httptest.NewRequest("POST", "/admin/v1/"+path, bytes.NewReader(body))
	q.Header.Set("Content-Type", "application/json")
	q.Header.Set("Authorization", "Bearer "+f.token)
	w := httptest.NewRecorder()
	f.http.ServeHTTP(w, q)
	return w.Code
}

// TestOpeningMemory 只在演练机器上运行。内存不够时，容器会把整个测试结束掉。
func TestOpeningMemory(t *testing.T) {
	if os.Getenv("PLAT_TEST_MEMORY") != "1" {
		t.Skip("要在限了内存的容器里运行，见 deploy/check/roster.sh")
	}
	x := startFormal0037(t)
	openingGrant60(t, x)
	openingFile60(t, x)
	book, err := json.Marshal(object{"objectId": "a", "templateKey": "rule-HISTORY", "requestId": rand.Text(), "content": bulkyRoster(t)})
	require.NoError(t, err)
	photo := []byte(`{"content":"` + strings.Repeat("A", 27_000_000) + `"}`)
	// 名单先单独办一次，再和三张照片同时办一次。
	require.Equal(t, 200, x.reader.sendRaw(openingPath60+"preview", book))
	reportPeak(t, "单独一份名单")
	var all sync.WaitGroup
	for range 3 {
		all.Go(func() { t.Log("照片的答复", x.reader.sendRaw("enterprise-personnel/drafts/upload", photo)) })
	}
	require.Equal(t, 200, x.reader.sendRaw(openingPath60+"preview", book))
	all.Wait()
	reportPeak(t, "名单加三张照片")
}

// reportPeak 读出容器到现在为止用过的最大内存，里面也包括测试自己造的数据。
func reportPeak(t *testing.T, title string) {
	t.Helper()
	raw, err := os.ReadFile("/sys/fs/cgroup/memory.peak")
	require.NoError(t, err)
	t.Logf("内存峰值 %s %s", title, strings.TrimSpace(string(raw)))
}
