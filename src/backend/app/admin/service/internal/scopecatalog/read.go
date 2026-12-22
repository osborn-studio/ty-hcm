// 本地目录文件的受限读取和严格 JSON 解码。
package scopecatalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"io"
	"os"
	"unicode/utf8"
)

// maxFileSize 限制目录文件最大为 1MiB，防止无界读取。
const maxFileSize = 1 << 20

// readCatalogs 从环境指定的本地只读文件加载 JSON 数组。
func readCatalogs() ([]Catalog, error) {
	name := os.Getenv("PLAT_SCOPE_CATALOG_FILE")
	// 未配置文件时返回空集合。
	if name == "" {
		return nil, nil
	}
	file, err := os.Open(name)
	// 文件不存在不视为目录配置错误。
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, ErrInvalid
	}
	defer cleanup.Finish(file.Close)
	return decodeFile(file)
}

// decodeFile 限制实际读取字节数，并在解码前核验 UTF8。
func decodeFile(file *os.File) ([]Catalog, error) {
	data, err := io.ReadAll(io.LimitReader(file, maxFileSize+1))
	// 读取失败、超限或非法 UTF8 均不提供部分结果。
	if err != nil || len(data) > maxFileSize || !utf8.Valid(data) {
		return nil, ErrInvalid
	}
	return decodeCatalogs(data)
}

// decodeCatalogs 只接受一个严格字段的 JSON 数组。
func decodeCatalogs(data []byte) ([]Catalog, error) {
	trimmed := bytes.TrimSpace(data)
	// null、对象及其他顶层类型都不符合数组契约。
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, ErrInvalid
	}
	// 标准解码器默认覆盖重复字段，必须先消除该歧义。
	if err := rejectDuplicateFields(trimmed); err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	var catalogs []Catalog
	if err := decoder.Decode(&catalogs); err != nil {
		return nil, ErrInvalid
	}
	// 第二个 JSON 值或非法尾随内容必须拒绝。
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, ErrInvalid
	}
	return catalogs, nil
}
