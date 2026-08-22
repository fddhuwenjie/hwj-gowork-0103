// Package ids 生成时间有序、带业务前缀的实体主键。
// 格式：<前缀>_<毫秒时间戳（36 进制，定宽）>_<随机（36 进制，定宽）>，
// 字典序与创建时间序一致，可用于稳定分页。
package ids

import (
	"crypto/rand"
	"encoding/binary"
	"strings"
	"time"
)

const base36 = "0123456789abcdefghijklmnopqrstuvwxyz"

// encode36 将无符号整数编码为定宽 base36 字符串。
func encode36(v uint64, width int) string {
	buf := make([]byte, width)
	for i := width - 1; i >= 0; i-- {
		buf[i] = base36[v%36]
		v /= 36
	}
	return string(buf)
}

// New 生成带前缀的新 ID。前缀仅允许小写字母与数字。
func New(prefix string) string {
	ms := uint64(time.Now().UTC().UnixMilli())
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		// crypto/rand 不可用时退化为纳秒时间，保证可用性
		binary.BigEndian.PutUint64(rnd[:], uint64(time.Now().UnixNano()))
	}
	return prefix + "_" + encode36(ms, 9) + encode36(binary.BigEndian.Uint64(rnd[:]), 13)
}

// HasPrefix 判断 id 是否属于给定前缀的实体。
func HasPrefix(id, prefix string) bool {
	return strings.HasPrefix(id, prefix+"_")
}
