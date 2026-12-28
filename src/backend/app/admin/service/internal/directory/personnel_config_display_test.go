// 配置核对前的差异与展示不得泄露密钥、证件号和手机号。
package directory

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestPERConfigDisplayMask 展示值时隐藏敏感字段及疑似号码，同时保留业务键。
func TestPERConfigDisplayMask(t *testing.T) {
	raw := []byte(`{"schemaVersion":1,"companyKey":"co1","seriesKey":"staff-no-co1","secretKey":"top-secret",
 "phone":"13800138000","identityNumber":"11010519491231002X","sealKey":"abcdefghijklmnop",
 "basis":"联系 13912345678 或证件 11010519491231002X","nested":{"password":"pw","value":"ok"}}`)
	got, err := sanitizePolicySpec(raw)
	if err != nil {
		t.Fatal(err)
	}
	text, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	assertDisplayMasked(t, string(text))
}

// assertDisplayMasked 核对敏感值不出现且普通业务键仍可见。
func assertDisplayMasked(t *testing.T, text string) {
	t.Helper()
	for _, secret := range []string{"top-secret", "13800138000", "11010519491231002X", "abcdefghijklmnop", "13912345678", "pw"} {
		if strings.Contains(text, secret) {
			t.Fatalf("展示内容泄露敏感值 %s：%s", secret, text)
		}
	}
	for _, keep := range []string{"co1", "staff-no-co1", "schemaVersion"} {
		if !strings.Contains(text, keep) {
			t.Fatalf("业务字段被误隐藏 %s：%s", keep, text)
		}
	}
}

// TestPERConfigDiff 差异只列变更路径，显示前后值时同样脱敏。
func TestPERConfigDiff(t *testing.T) {
	before := []byte(`{"schemaVersion":1,"prefix":"CO","width":5,"phone":"13800138000","steps":[{"step":1,"personKey":"m1"}]}`)
	after := []byte(`{"schemaVersion":1,"prefix":"CO","width":6,"phone":"13900139000","steps":[{"step":1,"personKey":"m2"}]}`)
	diffs, err := policyDiff(before, after)
	if err != nil {
		t.Fatal(err)
	}
	text, err := json.Marshal(diffs)
	if err != nil {
		t.Fatal(err)
	}
	assertDiffResult(t, string(text), diffs)
}

// assertDiffResult 核对差异值脱敏、路径数量和每个路径。
func assertDiffResult(t *testing.T, text string, diffs []PolicyDifference) {
	t.Helper()
	if strings.Contains(text, "13800138000") || strings.Contains(text, "13900139000") || strings.Contains(text, "CO") {
		t.Fatalf("差异泄露敏感值或未变更值：%s", text)
	}
	// 只应列出三个发生变化的位置。
	if len(diffs) != 3 {
		t.Fatalf("差异路径数量不符：%s", text)
	}
	paths := map[string]bool{}
	for _, d := range diffs {
		paths[d.Path] = true
	}
	for _, want := range []string{"width", "phone", "steps[0].personKey"} {
		if !paths[want] {
			t.Fatalf("缺少差异路径 %s：%s", want, text)
		}
	}
}
