//go:build !darwin && !windows

package configs

import "context"

// 非桌面平台仅供离线测试，不探测桌面系统设置。
func readSystemProxy(ctx context.Context) (systemProxy, error) {
	return systemProxy{}, ctx.Err()
}
