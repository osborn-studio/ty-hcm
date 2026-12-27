// Package perconfig 实现人事配置服务端命令的受控操作，不开放 HTTP。
package perconfig

import "errors"

// ErrInvalid 隐去文件路径、解析原文和底层错误。
var ErrInvalid = errors.New("PER_CONFIG_INVALID_INPUT")
