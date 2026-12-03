package configs

import (
	"context"
	"fmt"
	"os/exec"
)

func readSystemProxy(ctx context.Context) (systemProxy, error) {
	output, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy").Output()
	if err != nil {
		if ctx.Err() != nil {
			return systemProxy{}, ctx.Err()
		}
		return systemProxy{}, fmt.Errorf("查询 macOS 系统代理失败: %w", err)
	}
	return parseMacSystemProxy(string(output))
}
