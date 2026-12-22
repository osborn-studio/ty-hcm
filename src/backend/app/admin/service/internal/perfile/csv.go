// Package perfile 只接收受控的人员交换表。
package perfile

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

// 限制原始内容和可展开的维度。
const (
	MaxFile = 20 << 20
	MaxRows = 10000
	MaxCols = 100
)

// ErrFormat 固定错误避免复制原始内容。
var ErrFormat = errors.New("文件格式或容量不符合模板要求")

// ReadCSV 每个源记录须对应唯一物理行，禁止静默丢行。
func ReadCSV(data []byte) ([][]string, error) {
	if len(data) > MaxFile || !utf8.Valid(data) {
		return nil, ErrFormat
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if bytes.ContainsAny(data, "\x00\ufeff") {
		return nil, ErrFormat
	}
	if !boundedColumns(data) {
		return nil, ErrFormat
	}
	return records(csv.NewReader(bytes.NewReader(data)))
}

// boundedColumns 在标准库为所有列分配内存之前排除超宽输入。
func boundedColumns(data []byte) bool {
	quoted, cols := false, 1
	for _, b := range data {
		if b == '"' {
			quoted = !quoted
		}

		// 引号内的逗号不增加字段数。
		if b == '\n' && !quoted {
			cols = 1
		}
		if b == ',' && !quoted {
			cols++
		}
		if cols > MaxCols {
			return false
		}
	}
	return !quoted
}

// records 标题另计，达到数据行上限后仍须检查文件是否结束。
func records(r *csv.Reader) ([][]string, error) {
	var rows [][]string
	for {
		row, err := r.Read()
		if err == io.EOF && len(rows) > 0 {
			return rows, nil
		}
		if err != nil || len(rows) > MaxRows || !validRecord(r, row, len(rows)) {
			return nil, ErrFormat
		}
		rows = append(rows, row)
	}
}

// validRecord 保留空字段，拒绝嵌入的行控制符。
func validRecord(r *csv.Reader, row []string, n int) bool {
	if len(row) == 0 || len(row) > MaxCols {
		return false
	}
	if line, _ := r.FieldPos(0); line != n+1 {
		return false
	}
	for _, value := range row {
		if strings.ContainsAny(value, "\r\n") {
			return false
		}
	}
	// 标题必须可以按原名唯一定位。
	if n == 0 {
		_, err := ColumnIndex(row, nil)
		return err == nil
	}
	return true
}

// ColumnIndex 只替换显式映射，并检查目标列是否被覆盖。
func ColumnIndex(header []string, mapping map[string]string) (map[string]int, error) {
	indices := map[string]int{}
	used := 0
	for i, src := range header {
		name := src
		if dst, ok := mapping[src]; ok {
			name = dst
			used++
		}
		if _, ok := indices[name]; ok || strings.TrimSpace(src) == "" || strings.TrimSpace(name) == "" {
			return nil, ErrFormat
		}
		// 物理位置保留原列顺序。
		indices[name] = i
	}
	if used != len(mapping) || len(indices) == 0 || len(indices) > MaxCols {
		return nil, ErrFormat
	}
	return indices, nil
}
