// Package perroll 提供已获权任职行的统计能力。
package perroll

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
)

// 以下错误仅暴露受控校验原因，不携带输入内容。
var (
	errEmptyIdentity   = errors.New("源身份为空")
	errInvalidKind     = errors.New("任职类型无效")
	errInvalidDigest   = errors.New("行摘要无效")
	errSegmentConflict = errors.New("任职段归属冲突")
)

// Visible 表示上游已核对并获权的一行实际来源数据。
type Visible struct {
	// Person 是实际源人员身份。
	Person string
	// Job 是实际源雇佣身份。
	Job string
	// Segment 是实际源任职段身份。
	Segment string
	// Kind 是任职类型。
	Kind string
	// Share 是实际源计薪份额身份。
	Share string
	// Digest 是64位小写十六进制行摘要。
	Digest string
}

// Totals 汇总已获权行的不同对象及实际行数。
type Totals struct {
	// People 是不同人员数。
	People int
	// Jobs 是不同雇佣数。
	Jobs int
	// Segments 是不同任职段数。
	Segments int
	// Payable 是不同可计薪雇佣与份额组合数。
	Payable int
	// Rows 是实际输入行数。
	Rows int
	// Digest 是覆盖全部行字段的顺序无关总摘要。
	Digest string
}

// accumulator 保存统计过程中的去重集合。
type accumulator struct {
	// 人员源身份集合。
	people map[string]struct{}
	// 雇佣源身份集合。
	jobs map[string]struct{}
	// 任职段源身份集合。
	segments map[string]struct{}
	// 雇佣与可计薪份额组合集合。
	payable map[[2]string]struct{}
}

// newAccumulator 创建空的统计集合。
func newAccumulator() *accumulator {
	return &accumulator{
		people: make(map[string]struct{}), jobs: make(map[string]struct{}),
		segments: make(map[string]struct{}), payable: make(map[[2]string]struct{}),
	}
}

// add 将一行计入对应身份集合。
func (a *accumulator) add(row Visible) {
	a.people[row.Person] = struct{}{}
	a.jobs[row.Job] = struct{}{}
	a.segments[row.Segment] = struct{}{}
	// 借调保留人员、雇佣和段，但不增加可计薪份额。
	if row.Kind != "SECONDMENT" {
		a.payable[[2]string{row.Job, row.Share}] = struct{}{}
	}
}

// totals 将去重集合转换为统计结果。
func (a *accumulator) totals(rows int) Totals {
	return Totals{
		People: len(a.people), Jobs: len(a.jobs), Segments: len(a.segments),
		Payable: len(a.payable), Rows: rows,
	}
}

// appendField 以长度前缀追加字段，避免字段拼接产生歧义。
func appendField(dst []byte, value string) []byte {
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(value)))
	dst = append(dst, size[:]...)
	return append(dst, value...)
}

// encodeRow 按固定字段顺序编码一行的全部字段。
func encodeRow(row Visible) []byte {
	fields := [...]string{row.Person, row.Job, row.Segment, row.Kind, row.Share, row.Digest}
	encoded := make([]byte, 0)
	// 逐字段追加长度和原始字节。
	for _, field := range fields {
		encoded = appendField(encoded, field)
	}
	return encoded
}

// digestRows 计算包含重复次数且与输入顺序无关的总摘要。
func digestRows(rows []Visible) string {
	if len(rows) == 0 {
		return ""
	}
	encoded := make([][]byte, len(rows))
	// 独立编码每行，不改动调用方切片。
	for index, row := range rows {
		encoded[index] = encodeRow(row)
	}
	// 排序行编码副本以消除输入顺序影响。
	sort.Slice(encoded, func(i, j int) bool { return bytes.Compare(encoded[i], encoded[j]) < 0 })
	sum := sha256.Sum256(bytes.Join(encoded, nil))
	return hex.EncodeToString(sum[:])
}

// isRowDigest 校验64位小写十六进制行摘要。
func isRowDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	// 逐字节限制字符范围，排除大写和非十六进制字符。
	for index := 0; index < len(value); index++ {
		char := value[index]
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}

// validateRow 校验一行的身份、任职类型和行摘要。
func validateRow(row Visible) error {
	if strings.TrimSpace(row.Person) == "" || strings.TrimSpace(row.Job) == "" ||
		strings.TrimSpace(row.Segment) == "" || strings.TrimSpace(row.Share) == "" {
		return errEmptyIdentity
	}
	// 任职类型仅接受主职、兼职和借调。
	switch row.Kind {
	case "PRIMARY", "PART_TIME", "SECONDMENT":
	default:
		return errInvalidKind
	}
	if !isRowDigest(row.Digest) {
		return errInvalidDigest
	}
	return nil
}

// segmentOwner 记录任职段唯一允许的人员与雇佣归属。
type segmentOwner struct {
	// 人员源身份。
	person string
	// 雇佣源身份。
	job string
}

// validateRows 预检全部行并拒绝同段冲突归属。
func validateRows(rows []Visible) error {
	owners := make(map[string]segmentOwner)
	// 在统计前逐行校验并登记任职段归属。
	for _, row := range rows {
		if err := validateRow(row); err != nil {
			return err
		}
		owner := segmentOwner{person: row.Person, job: row.Job}
		if previous, exists := owners[row.Segment]; exists && previous != owner {
			return errSegmentConflict
		}
		owners[row.Segment] = owner
	}
	return nil
}

// Count 统计已按可见范围过滤的获权行。
func Count(rows []Visible) (Totals, error) {
	if err := validateRows(rows); err != nil {
		return Totals{}, err
	}
	counts := newAccumulator()
	// 逐行累计实际身份，重复行仍计入实际行数。
	for _, row := range rows {
		counts.add(row)
	}
	totals := counts.totals(len(rows))
	totals.Digest = digestRows(rows)
	return totals, nil
}
