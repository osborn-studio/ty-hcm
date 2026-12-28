// 入职改期正式入口必须从原审批链读到待到岗原单。
package server_test

import (
	"fmt"
	"testing"
	"time"
)

// TestPER0041PreviewHTTP 没有可识别有效期结论时，早到计划也必须先重核证件。
func TestPER0041PreviewHTTP(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	original := x.register0037(t)
	v, _ := x.approve0037(t, original)
	day := original.EffectiveOn.AddDate(0, 0, 1).Format(time.DateOnly)
	q := object{"caseId": fmt.Sprint(original.CaseID), "revisionId": fmt.Sprint(original.RevisionID), "day": day, "requestId": "date-preview-1"}
	out := v.reader.call(t, "enterprise-personnel-reschedule/preview", q, 200)
	if out["action"] != "CHECK_EXPIRY" {
		t.Fatal("缺少有效期结论时不应放行", out)
	}
}
