// 核准脚本中函数体的历史表示为 CRLF。脚本外壳、目录反解格式和其他对象均不转换。
package migrations

import (
	"regexp"
	"strings"
)

// 仅识别随包脚本中的人事函数声明，以实际美元引号确定正文边界，不匹配匿名块。
var perFunctionHeader = regexp.MustCompile(`(?m)^[ \t]*CREATE (?:OR REPLACE )?FUNCTION ((?:check_|keep_)?per_\w+)\([^;]*?\bAS (\$\w*\$)`)

// 只登记随包定义的两种完整字节序列。同名函数在兼容期与目标期可以有不同正文。
var perBodies = registeredPERBodies()

// registeredPERBodies 以全部固定脚本为清单，最终仍由各版本的完整目录指纹核准。
func registeredPERBodies() map[[2]string]string {
	bodies := make(map[[2]string]string)
	for _, ddl := range []string{personDDL, employmentDDL, effectDDL, batchDDL, docketGuardDDL,
		materialGuardDDL, periodGuardDDL, actionGuardDDL, policyGuardDDL, seatGuardDDL, integrityGuardDDL, incrementGuardDDL, releaseGuardDDL, monthGuardDDL, recutGuardDDL, relationReturnDDL, cardOwnerDDL} {
		// 以名称和整个正文匹配，不对未知正文、混排行尾或多余回车做容错。
		mapPERBodies(ddl, func(name, body string) string {
			lf := strings.ReplaceAll(body, "\r\n", "\n")
			crlf := strings.ReplaceAll(lf, "\n", "\r\n")
			bodies[[2]string{name, lf}] = crlf
			bodies[[2]string{name, crlf}] = crlf
			return body
		})
	}
	return bodies
}

// mapPERBodies 仅传入美元引号内部的内容，原样保留声明、界符以及其他 SQL。
func mapPERBodies(ddl string, convert func(string, string) string) string {
	var out strings.Builder
	// 跳过已经处理的正文，避免把注释或字面量当成后续声明。
	find := perFunctionHeader.FindStringSubmatchIndex
	for match := find(ddl); match != nil; match = find(ddl) {
		name, tag := ddl[match[2]:match[3]], ddl[match[4]:match[5]]
		body, tail, ok := strings.Cut(ddl[match[1]:], tag)
		// 不修补损坏的脚本，由数据库拒绝安装。
		if !ok {
			break
		}
		out.WriteString(ddl[:match[1]])
		out.WriteString(convert(name, body))
		out.WriteString(tag)
		ddl = tail
	}
	out.WriteString(ddl)
	return out.String()
}

// perBody 安装和恢复盘点使用同一份精确匹配表。
func perBody(name, body string) string {
	if canonical, ok := perBodies[[2]string{name, body}]; ok {
		return canonical
	}
	return body
}

// perInstallSQL 只在执行固定迁移前处理随包脚本。
func perInstallSQL(ddl string) string {
	return mapPERBodies(ddl, perBody)
}

// perCatalogFunction 只处理 PostgreSQL 17 的函数正文，保留反解生成的 LF 外壳。
func perCatalogFunction(item string) string {
	const open = "\nAS $function$"
	const closeTag = "$function$\n"
	name, _, _ := strings.Cut(item[len("function|"):], "|")
	header, rest, ok := strings.Cut(item, open)
	body, closed := strings.CutSuffix(rest, closeTag)
	// 无法判明边界的定义仍按原始字节核对。
	if !ok || !closed {
		return item
	}
	return header + open + perBody(name, body) + closeTag
}
