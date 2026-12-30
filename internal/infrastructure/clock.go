// Package infrastructure 实现应用所需窄端口，不判断用户业务权限。
package infrastructure

import "time"

// SystemClock 返回本机毫秒时点；锁内复核最终以主库时钟为准，此处只作装配自检。
type SystemClock struct{}

// NowUnixMilli 返回 Unix 毫秒，非业务摘要或幂等键的输入。
func (SystemClock) NowUnixMilli() int64 {
	return time.Now().UnixMilli()
}
