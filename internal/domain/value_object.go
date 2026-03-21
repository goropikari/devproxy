package domain

import (
	"fmt"
	"strings"
)

// AppName はアプリケーション名を表現する Value Object です
type AppName string

// NewAppName はバリデーションを行い、有効な AppName を返します
func NewAppName(name string) (AppName, error) {
	if name == "" {
		return "", fmt.Errorf("アプリ名は空にできません")
	}
	if strings.Contains(name, ".") {
		return "", fmt.Errorf("アプリ名にドット (.) は使用できません")
	}
	return AppName(name), nil
}

// String は文字列として返します
func (n AppName) String() string {
	return string(n)
}

// TargetName はターゲット名を表現する Value Object です
type TargetName string

// NewTargetName はバリデーションを行い、有効な TargetName を返します
func NewTargetName(name string) (TargetName, error) {
	if name == "" {
		return "", fmt.Errorf("ターゲット名は空にできません")
	}
	if strings.Contains(name, ".") {
		return "", fmt.Errorf("ターゲット名にドット (.) は使用できません")
	}
	return TargetName(name), nil
}

// String は文字列として返します
func (n TargetName) String() string {
	return string(n)
}
