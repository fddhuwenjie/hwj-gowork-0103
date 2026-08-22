package domain

import (
	"regexp"
	"strings"
	"time"

	"airfield/internal/apperr"
)

// codePattern 业务编码允许字母、数字、中划线、下划线。
var codePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// RequireCode 校验业务编码。
func RequireCode(field, v string) error {
	if !codePattern.MatchString(v) {
		return apperr.Validationf("%s 必须由 1-64 位字母、数字、中划线或下划线组成", field)
	}
	return nil
}

// RequireString 校验必填字符串并限制长度。
func RequireString(field, v string, maxLen int) error {
	if strings.TrimSpace(v) == "" {
		return apperr.Validationf("%s 不能为空", field)
	}
	if len([]rune(v)) > maxLen {
		return apperr.Validationf("%s 长度不能超过 %d 字", field, maxLen)
	}
	return nil
}

// OptionalString 校验可选字符串长度。
func OptionalString(field, v string, maxLen int) error {
	if len([]rune(v)) > maxLen {
		return apperr.Validationf("%s 长度不能超过 %d 字", field, maxLen)
	}
	return nil
}

// RequirePositiveInt 校验正整数。
func RequirePositiveInt(field string, v int) error {
	if v <= 0 {
		return apperr.Validationf("%s 必须为正整数", field)
	}
	return nil
}

// RequireNonNegative 校验非负浮点数。
func RequireNonNegative(field string, v float64) error {
	if v < 0 {
		return apperr.Validationf("%s 不能为负数", field)
	}
	return nil
}

// ParseTime 解析 RFC3339 时间字符串。
func ParseTime(field, v string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(v))
	if err != nil {
		return time.Time{}, apperr.Validationf("%s 必须是 RFC3339 时间格式，当前值 %q", field, v)
	}
	return t.UTC(), nil
}

// CheckTimeRange 校验起止时间的先后关系。
func CheckTimeRange(startField string, start time.Time, endField string, end time.Time) error {
	if !start.Before(end) {
		return apperr.Validationf("%s 必须早于 %s", startField, endField)
	}
	return nil
}

// ValidateWeatherLevel 校验天气等级取值（1~5）。
func ValidateWeatherLevel(level int) error {
	if level < 1 || level > 5 {
		return apperr.Validationf("天气等级必须为 1~5，当前值 %d", level)
	}
	return nil
}

// ValidateRuleContent 校验判定规则内容的结构合法性：
// 电压级次严格递增、阈值为正、天气 1~5 级均有系数且 ≥ 1.0。
func ValidateRuleContent(c RuleContent) error {
	if len(c.Levels) == 0 {
		return apperr.Validation("规则至少包含一个电压级次")
	}
	if len(c.Levels) > 8 {
		return apperr.Validation("电压级次数量不能超过 8")
	}
	prev := 0
	for i, l := range c.Levels {
		if l.Voltage <= 0 {
			return apperr.Validationf("第 %d 个级次的电压必须为正整数", i+1)
		}
		if i > 0 && l.Voltage <= prev {
			return apperr.Validationf("电压级次必须严格递增：%d 出现在 %d 之后", l.Voltage, prev)
		}
		if l.MinMohm <= 0 {
			return apperr.Validationf("电压 %dV 的最小绝缘电阻必须为正数", l.Voltage)
		}
		prev = l.Voltage
	}
	for lv := 1; lv <= 5; lv++ {
		key := itoa(lv)
		m, ok := c.WeatherMultiplier[key]
		if !ok {
			return apperr.Validationf("缺少天气等级 %d 的修正系数", lv)
		}
		if m < 1.0 {
			return apperr.Validationf("天气等级 %d 的修正系数不能小于 1.0", lv)
		}
	}
	return nil
}

// itoa 小整数转字符串，避免引入 strconv 的重复封装。
func itoa(v int) string {
	return string(rune('0' + v))
}
