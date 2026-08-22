// Package clock 提供可注入时钟，使业务逻辑与后台作业可以在测试中使用假时钟。
package clock

import (
	"sync"
	"time"
)

// Clock 抽象当前时间的获取。
type Clock interface {
	Now() time.Time
}

// Real 使用系统时钟，生产环境使用。
type Real struct{}

// Now 返回当前 UTC 时间。
func (Real) Now() time.Time { return time.Now().UTC() }

// Fake 是测试用手动时钟，线程安全。
type Fake struct {
	mu  sync.Mutex
	now time.Time
}

// NewFake 创建起始时间为 t 的假时钟。
func NewFake(t time.Time) *Fake { return &Fake{now: t.UTC()} }

// Now 返回假时钟当前时间。
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Set 将假时钟设置为 t。
func (f *Fake) Set(t time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = t.UTC()
}

// Add 使假时钟前进 d。
func (f *Fake) Add(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}
