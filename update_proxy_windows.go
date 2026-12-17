package main

import (
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"syscall"
	"unsafe"
)

var (
	winHTTPProxyConfig = syscall.NewLazyDLL("winhttp.dll").NewProc("WinHttpGetIEProxyConfigForCurrentUser")
	windowsGlobalFree  = syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalFree")
	windowsStringLen   = syscall.NewLazyDLL("kernel32.dll").NewProc("lstrlenW")
)

func useWindowsUpdateProxy(client *http.Client) {
	for _, key := range []string{"HTTPS_PROXY", "HTTP_PROXY"} {
		if os.Getenv(key) != "" {
			return
		}
	}
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		return
	}
	var config struct {
		autoDetect            uint32
		script, proxy, bypass uintptr
	}
	if ok, _, _ := winHTTPProxyConfig.Call(uintptr(unsafe.Pointer(&config))); ok == 0 {
		return
	}
	for _, ptr := range []uintptr{config.script, config.proxy, config.bypass} {
		if ptr != 0 {
			defer windowsGlobalFree.Call(ptr)
		}
	}
	proxy := windowsProxyURL(windowsProxyString(config.proxy))
	if proxy == nil {
		return
	}
	bypass := strings.ToLower(windowsProxyString(config.bypass))
	transport.Proxy = func(request *http.Request) (*url.URL, error) {
		host := strings.ToLower(request.URL.Hostname())
		for _, raw := range strings.Split(bypass, ";") {
			pattern := strings.TrimSpace(raw)
			match, _ := path.Match(pattern, host)
			if match || pattern == "<local>" && !strings.Contains(host, ".") {
				return nil, nil
			}
		}
		return proxy, nil
	}
}

func windowsProxyString(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	length, _, _ := windowsStringLen.Call(ptr)
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), length))
}

func windowsProxyURL(config string) *url.URL {
	for _, entry := range strings.Split(config, ";") {
		scheme, value, qualified := strings.Cut(strings.TrimSpace(entry), "=")
		if !qualified {
			value = scheme
		} else if !strings.EqualFold(scheme, "https") {
			continue
		}
		if value == "" {
			continue
		}
		if !strings.Contains(value, "://") {
			value = "http://" + value
		}
		if parsed, err := url.Parse(value); err == nil && parsed.Host != "" {
			return parsed
		}
	}
	return nil
}
