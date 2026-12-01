// Package datadir 定义持久化数据的固定位置。
package datadir

import "path/filepath"

// Root 由桌面宿主通过工作目录指定，升级不改变数据位置。
const Root = "."

// Path 返回数据根下的路径。
func Path(elem ...string) string {
	return filepath.Join(append([]string{Root}, elem...)...)
}
