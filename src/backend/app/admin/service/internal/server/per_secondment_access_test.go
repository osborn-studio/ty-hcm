// 借调按原审批单处理，不能沿用入职或一般异动权限。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const loanPath = "enterprise-personnel/secondments/"

// TestPERSecondmentAccess 普通入职经办即使知道门店也不可探测借调单。
func TestPERSecondmentAccess(t *testing.T) {
	a := approvalAt(t, rosterItems, "4001")
	q := object{"axis": "SECONDMENT", "requestId": rand.Text(), "objectId": "a", "sourceKey": "loan-source", "sourceVersion": "1", "effectiveOn": time.Now().UTC().Format(time.DateOnly)}
	raw, err := json.Marshal(q)
	ensure(t, err)
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+loanPath+"create", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+a.reader.token)
	req.Header.Set("Content-Type", "application/json")
	result := httptest.NewRecorder()
	a.reader.http.ServeHTTP(result, req)
	if result.Code != 403 {
		t.Fatal("独立申请权限检查应为 403，实际", result.Code)
	}
}
