// 已获权行统计测试覆盖去重、摘要与非法输入。
package perroll

import (
	"encoding/hex"
	"strings"
	"testing"
)

const (
	// validDigest 是合法的小写十六进制行摘要。
	validDigest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	// otherDigest 是用于字段变化核对的另一合法摘要。
	otherDigest = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// summaryRows 提供摘要测试使用的两行合成数据。
func summaryRows() []Visible {
	return []Visible{
		{Person: "p1", Job: "j1", Segment: "s1", Kind: "PRIMARY", Share: "a", Digest: validDigest},
		{Person: "p2", Job: "j2", Segment: "s2", Kind: "PART_TIME", Share: "b", Digest: otherDigest},
	}
}

// requireTestDigest 校验总摘要的十六进制形式。
func requireTestDigest(t *testing.T, digest string) {
	t.Helper()
	decoded, err := hex.DecodeString(digest)
	if len(digest) != 64 || len(decoded) != 32 || err != nil || digest != strings.ToLower(digest) {
		t.Fatalf("Digest = %q, want 64 lowercase hexadecimal characters", digest)
	}
}

// TestPERSlicesEmpty 验证无获权行时返回全空统计。
func TestPERSlicesEmpty(t *testing.T) {
	got, err := Count(nil)
	if err != nil {
		t.Fatalf("Count(nil) error = %v", err)
	}
	if got != (Totals{}) {
		t.Fatalf("Count(nil) = %+v, want empty totals", got)
	}
}

// TestPERSlicesCountsDistinct 验证各类身份独立去重且借调不计可计薪。
func TestPERSlicesCountsDistinct(t *testing.T) {
	rows := []Visible{
		{Person: "p1", Job: "j1", Segment: "s1", Kind: "PRIMARY", Share: "a", Digest: validDigest},
		{Person: "p1", Job: "j1", Segment: "s2", Kind: "PART_TIME", Share: "b", Digest: validDigest},
		{Person: "p1", Job: "j2", Segment: "s3", Kind: "SECONDMENT", Share: "c", Digest: validDigest},
		{Person: "p2", Job: "j3", Segment: "s4", Kind: "PART_TIME", Share: "a", Digest: validDigest},
	}
	// 实际统计应分别保留去重数和原始行数。
	got, err := Count(rows)
	want := Totals{People: 2, Jobs: 3, Segments: 4, Payable: 3, Rows: 4}
	requireTestDigest(t, got.Digest)
	want.Digest = got.Digest
	if err != nil || got != want {
		t.Fatalf("Count() = %+v, %v, want %+v", got, err, want)
	}
}

// TestPERSlicesOnlySecondments 验证仅有支援行时仍保留人员、雇佣和段。
func TestPERSlicesOnlySecondments(t *testing.T) {
	rows := []Visible{
		{Person: "p1", Job: "j1", Segment: "s1", Kind: "SECONDMENT", Share: "a", Digest: validDigest},
		{Person: "p1", Job: "j2", Segment: "s2", Kind: "SECONDMENT", Share: "a", Digest: validDigest},
	}
	got, err := Count(rows)
	want := Totals{People: 1, Jobs: 2, Segments: 2, Payable: 0, Rows: 2}
	requireTestDigest(t, got.Digest)
	want.Digest = got.Digest
	if err != nil || got != want {
		t.Fatalf("Count() = %+v, %v, want %+v", got, err, want)
	}
}

// TestPERSlicesDigestOrderIndependent 验证乱序摘要一致且输入未被修改。
func TestPERSlicesDigestOrderIndependent(t *testing.T) {
	rows := summaryRows()
	original := append([]Visible(nil), rows...)
	forward, forwardErr := Count(rows)
	reverse, reverseErr := Count([]Visible{rows[1], rows[0]})
	if forwardErr != nil || reverseErr != nil || forward.Digest != reverse.Digest {
		t.Fatalf("digests = %q, %q, errors = %v, %v", forward.Digest, reverse.Digest, forwardErr, reverseErr)
	}
	requireTestDigest(t, forward.Digest)
	if rows[0] != original[0] || rows[1] != original[1] {
		t.Fatal("Count modified its input")
	}
}

// TestPERSlicesDigestIncludesDuplicates 验证重复行增加行数并改变总摘要。
func TestPERSlicesDigestIncludesDuplicates(t *testing.T) {
	row := summaryRows()[0]
	once, onceErr := Count([]Visible{row})
	twice, twiceErr := Count([]Visible{row, row})
	if onceErr != nil || twiceErr != nil || once.Digest == twice.Digest {
		t.Fatalf("digests = %q, %q, errors = %v, %v", once.Digest, twice.Digest, onceErr, twiceErr)
	}
	if once.Rows != 1 || twice.Rows != 2 {
		t.Fatalf("Rows = %d, %d, want 1, 2", once.Rows, twice.Rows)
	}
}

// TestPERSlicesDigestCoversEveryField 验证任一字段变化都会影响总摘要。
func TestPERSlicesDigestCoversEveryField(t *testing.T) {
	base, err := Count(summaryRows()[:1])
	if err != nil {
		t.Fatal(err)
	}
	// 每次只改变一个字段，排除其他字段差异的干扰。
	for field := 0; field < 6; field++ {
		row := summaryRows()[0]
		changeTestField(&row, field)
		got, countErr := Count([]Visible{row})
		if countErr != nil || got.Digest == base.Digest {
			t.Fatalf("field %d: digest = %q, error = %v", field, got.Digest, countErr)
		}
	}
}

// changeTestField 按字段序号修改一个合成行。
func changeTestField(row *Visible, field int) {
	values := []string{"changed", "changed", "changed", "PART_TIME", "changed", otherDigest}
	setTestField(row, field, values[field])
}

// setTestField 按字段序号设置合成行字段。
func setTestField(row *Visible, field int, value string) {
	switch field {
	case 0:
		row.Person = value
	case 1:
		row.Job = value
	case 2:
		row.Segment = value
	// 后三个序号分别设置任职类型、份额和摘要。
	case 3:
		row.Kind = value
	case 4:
		row.Share = value
	case 5:
		row.Digest = value
	}
}

// requireRejected 验证输入被拒绝、结果为空且错误不含输入内容。
func requireRejected(t *testing.T, rows []Visible) {
	t.Helper()
	got, err := Count(rows)
	if err == nil || got != (Totals{}) {
		t.Fatalf("Count() = %+v, %v, want empty totals and an error", got, err)
	}
	// 逐字段检查错误消息，防止源身份和摘要泄露。
	for _, row := range rows {
		values := [...]string{row.Person, row.Job, row.Segment, row.Kind, row.Share, row.Digest}
		for _, value := range values {
			if value != "" && strings.Contains(err.Error(), value) {
				t.Fatalf("error %q contains input content %q", err, value)
			}
		}
	}
}

// TestPERSlicesRejectsEmptyIdentities 验证人员、雇佣、段及份额身份不能为空。
func TestPERSlicesRejectsEmptyIdentities(t *testing.T) {
	for _, field := range []int{0, 1, 2, 4} {
		row := summaryRows()[0]
		setTestField(&row, field, "")
		requireRejected(t, []Visible{row})
	}
}

// TestPERSlicesRejectsInvalidKinds 验证仅接受三种已定义任职类型。
func TestPERSlicesRejectsInvalidKinds(t *testing.T) {
	for _, kind := range []string{"", "primary", "OTHER"} {
		row := summaryRows()[0]
		row.Kind = kind
		requireRejected(t, []Visible{row})
	}
}

// TestPERSlicesRejectsInvalidDigests 验证行摘要必须为64位小写十六进制。
func TestPERSlicesRejectsInvalidDigests(t *testing.T) {
	invalid := []string{"", strings.Repeat("a", 63), strings.Repeat("a", 65), strings.Repeat("A", 64), strings.Repeat("g", 64)}
	for _, digest := range invalid {
		row := summaryRows()[0]
		row.Digest = digest
		requireRejected(t, []Visible{row})
	}
}

// TestPERSlicesRejectsConflictingOwners 验证同一任职段不能归属不同人员或雇佣。
func TestPERSlicesRejectsConflictingOwners(t *testing.T) {
	for _, field := range []int{0, 1} {
		rows := summaryRows()
		rows[1].Person, rows[1].Job = rows[0].Person, rows[0].Job
		rows[1].Segment = rows[0].Segment
		setTestField(&rows[1], field, "conflicting-owner")
		requireRejected(t, rows)
	}
}
