package configs

import (
	"context"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winHTTPProxy = windows.NewLazySystemDLL("winhttp.dll").NewProc("WinHttpGetIEProxyConfigForCurrentUser")
	globalFree   = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalFree")
)

// winHTTPUserProxy 同时读取当前用户的手动代理、PAC 与自动发现标志。
type winHTTPUserProxy struct {
	AutoDetect    uint32
	AutoConfigURL *uint16
	Proxy         *uint16
	ProxyBypass   *uint16
}

func readSystemProxy(ctx context.Context) (systemProxy, error) {
	if err := ctx.Err(); err != nil {
		return systemProxy{}, err
	}
	if err := winHTTPProxy.Find(); err != nil {
		return systemProxy{}, errors.New("无法读取 Windows Internet Settings")
	}
	var settings winHTTPUserProxy
	ok, _, callErr := winHTTPProxy.Call(uintptr(unsafe.Pointer(&settings)))
	for _, pointer := range []*uint16{settings.AutoConfigURL, settings.Proxy, settings.ProxyBypass} {
		if pointer != nil {
			defer globalFree.Call(uintptr(unsafe.Pointer(pointer)))
		}
	}
	if ok == 0 {
		if errors.Is(callErr, windows.ERROR_FILE_NOT_FOUND) {
			return systemProxy{}, nil
		}
		return systemProxy{}, fmt.Errorf("读取 Windows Internet Settings 失败: %w", callErr)
	}
	if err := ctx.Err(); err != nil {
		return systemProxy{}, err
	}
	return parseWindowsSystemProxy(
		windows.UTF16PtrToString(settings.Proxy),
		windows.UTF16PtrToString(settings.ProxyBypass),
		settings.AutoDetect != 0 || windows.UTF16PtrToString(settings.AutoConfigURL) != "",
	)
}
