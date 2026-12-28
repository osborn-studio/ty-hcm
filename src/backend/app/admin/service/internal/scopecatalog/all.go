// 全量读取供部署动作覆盖核对使用，校验规则与按企业账套读取完全一致。
package scopecatalog

// LoadAll 读取并校验整个部署目录文件，只返回已经整份核验的目录。
func LoadAll() ([]Catalog, error) {
	catalogs, err := checkedCatalogs()
	// 空目录或任一记录不合法时整份拒绝。
	if err != nil || len(catalogs) == 0 {
		return nil, ErrInvalid
	}
	return catalogs, nil
}
