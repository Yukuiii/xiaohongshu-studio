package configs

import (
	"bufio"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// parseMacSystemProxy 只读取顶层设置，不把按接口/域名配置误当全局代理。
func parseMacSystemProxy(output string) (systemProxy, error) {
	invalid := errors.New("无法识别系统代理设置")
	values := make(map[string]string)
	var bypass []string
	scanner := bufio.NewScanner(strings.NewReader(output))
	depth, started, exceptions := 0, false, false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if !started {
			if line != "<dictionary> {" {
				return systemProxy{}, invalid
			}
			started, depth = true, 1
			continue
		}
		previous := depth
		depth += strings.Count(line, "{") - strings.Count(line, "}")
		if previous < 1 || depth < 0 {
			return systemProxy{}, invalid
		}
		if previous == 2 && exceptions {
			if line == "}" {
				exceptions = false
				continue
			}
			key, value, ok := strings.Cut(line, " : ")
			if _, err := strconv.Atoi(key); !ok || err != nil || depth != 2 {
				return systemProxy{}, invalid
			}
			bypass = append(bypass, value)
			continue
		}
		if previous != 1 || line == "}" {
			continue
		}
		key, value, ok := strings.Cut(line, " : ")
		if !ok {
			return systemProxy{}, invalid
		}
		if key == "Scoped" || key == "Supplemental" {
			return systemProxy{}, errors.New("暂不支持按接口或域名选择的系统代理，请指定 XHS_PROXY")
		}
		if key == "ExceptionsList" {
			if value != "<array> {" {
				return systemProxy{}, invalid
			}
			exceptions = true
			continue
		}
		if depth == 1 {
			if _, exists := values[key]; exists {
				return systemProxy{}, invalid
			}
			values[key] = value
		}
	}
	if scanner.Err() != nil || !started || depth != 0 {
		return systemProxy{}, invalid
	}
	flag := func(key string) (bool, error) {
		switch values[key] {
		case "", "0":
			return false, nil
		case "1":
			return true, nil
		default:
			return false, invalid
		}
	}
	result := systemProxy{Bypass: bypass}
	for _, key := range []string{"ProxyAutoConfigEnable", "ProxyAutoDiscoveryEnable"} {
		on, err := flag(key)
		if err != nil {
			return systemProxy{}, err
		}
		result.Automatic = result.Automatic || on
	}
	for _, item := range []struct {
		name   string
		scheme string
		out    *string
	}{
		{"HTTPS", "http", &result.HTTPS},
		{"HTTP", "http", &result.HTTP},
		{"SOCKS", "socks5", &result.SOCKS},
	} {
		on, err := flag(item.name + "Enable")
		if err != nil {
			return systemProxy{}, err
		}
		if !on {
			continue
		}
		host := strings.Trim(values[item.name+"Proxy"], "[]")
		port := values[item.name+"Port"]
		if host == "" || port == "" {
			return systemProxy{}, errors.New("已启用的系统代理缺少主机或端口")
		}
		*item.out = (&url.URL{Scheme: item.scheme, Host: net.JoinHostPort(host, port)}).String()
	}
	return result, nil
}

// parseWindowsSystemProxy 接收原生接口返回的活动设置，不读取陈旧的注册表缓存。
func parseWindowsSystemProxy(server, bypass string, automatic bool) (systemProxy, error) {
	result := systemProxy{Automatic: automatic, Bypass: strings.Split(bypass, ";")}
	server = strings.TrimSpace(server)
	if automatic || server == "" {
		return result, nil
	}
	if !strings.Contains(server, "=") {
		result.HTTPS = systemProxyEndpoint(server, "http")
		return result, nil
	}
	seen := make(map[string]bool)
	for _, part := range strings.Split(server, ";") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		key, value, ok := strings.Cut(part, "=")
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		if !ok || value == "" || seen[key] {
			return systemProxy{}, errors.New("Windows 系统代理配置无效")
		}
		seen[key] = true
		switch key {
		case "https":
			result.HTTPS = systemProxyEndpoint(value, "http")
		case "http":
			result.HTTP = systemProxyEndpoint(value, "http")
		case "socks":
			result.SOCKS = systemProxyEndpoint(value, "socks5")
		case "ftp":
			// 小红书不使用 FTP。
		default:
			return systemProxy{}, errors.New("Windows 系统代理包含不支持的协议")
		}
	}
	return result, nil
}

func systemProxyEndpoint(value, scheme string) string {
	if strings.Contains(value, "://") {
		return value
	}
	return scheme + "://" + value
}
