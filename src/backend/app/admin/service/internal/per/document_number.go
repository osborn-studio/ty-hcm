// 居民身份证尾位规范化只适用于境内居民证件，其他类型按各自的号码规则办理。
package per

// ResidentLetter 只识别居民身份证的校验字母，不把护照末尾或其他位置的小写字母当作校验位。
func ResidentLetter[T ~[]byte | ~string](kind string, number T) bool {
	if kind != "CN_ID" || len(number) != 18 || number[17] != 'X' && number[17] != 'x' {
		return false
	}
	for i := 0; i < 17; i++ {
		if number[i] < '0' || number[i] > '9' {
			return false
		}
	}
	return true
}

// DocumentKind 名单里写的证件类型对应的受控类别，页面上没有的写法返回空。
func DocumentKind(name string) string {
	return map[string]string{"身份证": "ID", "居民身份证": "ID", "护照": "PASSPORT", "其他": "OTHER"}[name]
}

// DocumentNumber 正式保存、识别比对与本人填写使用相同的规范化。
func DocumentNumber(kind, number string) string {
	if ResidentLetter(kind, number) && number[17] == 'x' {
		return number[:17] + "X"
	}
	return number
}
