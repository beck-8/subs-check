package proxies

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	u "net/url"
	"strings"
	"sync"
	"time"

	"github.com/beck-8/subs-check/config"
	"github.com/beck-8/subs-check/utils"
	"github.com/metacubex/mihomo/common/convert"
	"github.com/metacubex/mihomo/component/resolver"
	"github.com/samber/lo"
	"gopkg.in/yaml.v3"
)

type subEntry struct {
	url    string
	source string
}

// 订阅里再套订阅（聚合订阅/订阅组）时最多跟进 3 层，避免互相引用导致无限展开
const maxNestedSubDepth = 3

var errNoProxies = errors.New("订阅链接没有proxies")

// GetProxies 拉取配置里的所有订阅并解析成 mihomo 节点。
// 订阅响应若是一批订阅链接，会逐层展开后再解析节点。
func GetProxies() ([]map[string]any, error) {

	// 解析本地与远程订阅清单
	subUrls, localNum, remoteNum := resolveSubUrls()
	slog.Info("订阅链接数量", "本地", localNum, "远程", remoteNum, "总计", len(subUrls))

	if len(config.GlobalConfig.NodeType) > 0 {
		slog.Info("只筛选用户设置的协议", "type", config.GlobalConfig.NodeType)
	}

	var wg sync.WaitGroup
	// Subscription-fetch concurrency is decoupled from the alive-check
	// concurrency: most users want dozens of cheap HTTP fetches in parallel
	// even when the alive-check pool is tuned large. Falls back to 20 if
	// the user hasn't set it (zero value).
	subFetchConcurrency := config.GlobalConfig.SubUrlsConcurrent
	if subFetchConcurrency <= 0 {
		subFetchConcurrency = 20
	}
	concurrentLimit := make(chan struct{}, subFetchConcurrency) // 限制并发数

	// 按订阅顺序预分配槽位,每个 goroutine 只写自己的下标,无竞争
	// 这样即便是并发获取,最终合并时仍能保持 subUrls 的顺序(本地在前,远程在后)
	buckets := make([][]map[string]any, len(subUrls))

	// 启动工作协程
	for idx, subUrl := range subUrls {
		wg.Add(1)
		concurrentLimit <- struct{}{} // 获取令牌

		go func(i int, e subEntry) {
			defer wg.Done()
			defer func() { <-concurrentLimit }() // 释放令牌

			buckets[i] = collectSubProxies(e, "", 0, make(map[string]struct{}))
		}(idx, subEntry{url: utils.WarpUrl(subUrl.url), source: subUrl.source})
	}

	// 等待所有工作协程完成
	wg.Wait()

	// 按订阅顺序合并,保证本地订阅在前、远程订阅在后,订阅内节点顺序也保留
	total := 0
	for _, b := range buckets {
		total += len(b)
	}
	mihomoProxies := make([]map[string]any, 0, total)
	for _, b := range buckets {
		mihomoProxies = append(mihomoProxies, b...)
	}

	return mihomoProxies, nil
}

// collectSubProxies 拉取一个订阅并解析出节点。
//
// 有的机场返回的不是节点，而是一批订阅链接（聚合订阅/订阅组），这种响应
// 会在这里展开：逐条拉取子订阅，节点按各自的子订阅链接打上 sub_url；
// 命名用的 sub_tag 优先取子链接自己的 #备注，否则继承外层订阅的备注。
func collectSubProxies(e subEntry, inheritedTag string, depth int, seen map[string]struct{}) []map[string]any {
	seen[e.url] = struct{}{}
	tag := inheritedTag
	if t := urlFragment(e.url); t != "" {
		tag = t
	}

	data, err := GetDateFromSubs(e.url)
	if err != nil {
		slog.Error("获取订阅链接错误跳过", "source", e.source, "url", e.url, "err", err)
		return nil
	}

	if nested := parseSubUrlList(data); len(nested) > 0 {
		return collectNestedSubProxies(e, tag, depth, seen, nested)
	}

	proxyList, err := parseSubProxies(data)
	if err != nil {
		if errors.Is(err, errNoProxies) {
			slog.Error("订阅链接没有proxies", "source", e.source, "url", e.url)
		} else {
			slog.Error("解析proxy错误", "source", e.source, "url", e.url, "err", err)
		}
		return nil
	}
	slog.Debug("获取订阅链接", "source", e.source, "url", e.url, "count", len(proxyList))
	return tagProxies(proxyList, e.url, tag)
}

// collectNestedSubProxies 依次拉取聚合订阅里的子订阅
func collectNestedSubProxies(e subEntry, tag string, depth int, seen map[string]struct{}, nested []string) []map[string]any {
	if depth >= maxNestedSubDepth {
		slog.Warn("嵌套订阅层级过深，已跳过", "source", e.source, "url", e.url, "depth", depth, "count", len(nested))
		return nil
	}

	var out []map[string]any
	for _, link := range nested {
		childURL := utils.WarpUrl(strings.TrimSpace(link))
		if _, ok := seen[childURL]; ok {
			continue
		}
		child := subEntry{url: childURL, source: e.source}
		out = append(out, collectSubProxies(child, tag, depth+1, seen)...)
	}
	slog.Info("展开嵌套订阅", "source", e.source, "url", e.url, "子订阅", len(nested), "节点", len(out))
	return out
}

// parseSubUrlList 判断订阅响应体是不是一批订阅链接，是则返回其中的链接。
// 支持三种写法：逐行明文、base64 编码（和节点订阅一个套路）、YAML/JSON 字符串数组。
// 只要有一行不是 http(s) 链接（例如 ss://、vmess://），就认为这是节点订阅而不是链接清单。
func parseSubUrlList(data []byte) []string {
	if urls, ok := subUrlListLines(data); ok {
		return urls
	}
	if decoded := convert.DecodeBase64(data); !bytes.Equal(decoded, data) {
		if urls, ok := subUrlListLines(decoded); ok {
			return urls
		}
	}
	return nil
}

func subUrlListLines(data []byte) ([]string, bool) {
	var arr []string
	if err := yaml.Unmarshal(data, &arr); err == nil {
		if len(arr) == 0 {
			return nil, false
		}
		for i, s := range arr {
			s = strings.TrimSpace(s)
			if !isSubURL(s) {
				return nil, false
			}
			arr[i] = s
		}
		return arr, true
	}

	var urls []string
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !isSubURL(line) {
			return nil, false
		}
		urls = append(urls, line)
	}
	if scanner.Err() != nil || len(urls) == 0 {
		return nil, false
	}
	return urls, true
}

func isSubURL(s string) bool {
	parsed, err := u.Parse(s)
	if err != nil {
		return false
	}
	return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

func urlFragment(rawURL string) string {
	if parsed, err := u.Parse(rawURL); err == nil {
		return parsed.Fragment
	}
	return ""
}

// parseSubProxies 解析单个订阅的响应体：clash/mihomo 配置或 v2ray/base64 链接列表
func parseSubProxies(data []byte) ([]map[string]any, error) {
	var con map[string]any
	if err := yaml.Unmarshal(data, &con); err != nil {
		return convert.ConvertsV2Ray(data)
	}

	proxyInterface, ok := con["proxies"]
	if !ok || proxyInterface == nil {
		return nil, errNoProxies
	}
	proxyList, ok := proxyInterface.([]any)
	if !ok {
		return nil, errNoProxies
	}

	proxyListParsed := make([]map[string]any, 0, len(proxyList))
	for _, proxy := range proxyList {
		proxyMap, ok := proxy.(map[string]any)
		if !ok {
			continue
		}
		// 虽然支持mihomo支持下划线，但是这里为了规范，还是改成横杠
		// todo: 不知道后边还有没有这类问题
		switch proxyMap["type"] {
		case "hysteria2", "hy2":
			if _, ok := proxyMap["obfs_password"]; ok {
				proxyMap["obfs-password"] = proxyMap["obfs_password"]
				delete(proxyMap, "obfs_password")
			}
		}
		proxyListParsed = append(proxyListParsed, proxyMap)
	}
	return proxyListParsed, nil
}

// tagProxies 过滤未启用的协议，并给每个节点标注订阅来源和备注
func tagProxies(proxies []map[string]any, subURL, tag string) []map[string]any {
	out := make([]map[string]any, 0, len(proxies))
	for _, proxy := range proxies {
		// 只测试指定协议
		if t, ok := proxy["type"].(string); ok {
			if len(config.GlobalConfig.NodeType) > 0 && !lo.Contains(config.GlobalConfig.NodeType, t) {
				continue
			}
		}
		proxy["sub_url"] = subURL
		if tag != "" {
			proxy["sub_tag"] = tag
		}
		out = append(out, proxy)
	}
	return out
}

// from 3k
// resolveSubUrls 合并本地与远程订阅清单并去重
func resolveSubUrls() ([]subEntry, int, int) {
	// 计数
	var localNum, remoteNum int
	localNum = len(config.GlobalConfig.SubUrls)

	entries := make([]subEntry, 0, len(config.GlobalConfig.SubUrls))
	// 本地配置
	for _, u := range config.GlobalConfig.SubUrls {
		entries = append(entries, subEntry{url: u, source: "本地配置"})
	}

	// 远程清单
	if len(config.GlobalConfig.SubUrlsRemote) != 0 {
		for _, d := range config.GlobalConfig.SubUrlsRemote {
			if remote, err := fetchRemoteSubUrls(utils.WarpUrl(d)); err != nil {
				slog.Warn("获取远程订阅清单失败，已忽略", "url", d, "err", err)
			} else {
				remoteNum += len(remote)
				for _, u := range remote {
					entries = append(entries, subEntry{url: u, source: d})
				}
			}
		}
	}

	// 规范化与去重
	seen := make(map[string]struct{}, len(entries))
	out := make([]subEntry, 0, len(entries))
	for _, e := range entries {
		s := strings.TrimSpace(e.url)
		if s == "" || strings.HasPrefix(s, "#") { // 跳过空行与注释
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, subEntry{url: s, source: e.source})
	}
	return out, localNum, remoteNum
}

// fetchRemoteSubUrls 从远程地址读取订阅URL清单
// 支持两种格式：
// 1) 纯文本，按换行分隔，支持以 # 开头的注释与空行
// 2) YAML/JSON 的字符串数组
func fetchRemoteSubUrls(listURL string) ([]string, error) {
	if listURL == "" {
		return nil, errors.New("empty list url")
	}
	data, err := GetDateFromSubs(listURL)
	if err != nil {
		return nil, err
	}

	// 优先尝试解析为字符串数组（YAML/JSON兼容）
	var arr []string
	if err := yaml.Unmarshal(data, &arr); err == nil && len(arr) > 0 {
		return arr, nil
	}

	// 回退为按行解析
	res := make([]string, 0, 16)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		res = append(res, line)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return res, nil
}

// 订阅链接中获取数据
func GetDateFromSubs(subUrl string) ([]byte, error) {
	maxRetries := config.GlobalConfig.SubUrlsReTry
	// 重试间隔
	retryInterval := config.GlobalConfig.SubUrlsRetryInterval
	if retryInterval == 0 {
		retryInterval = 1
	}
	// 超时时间
	timeout := config.GlobalConfig.SubUrlsTimeout
	if timeout == 0 {
		timeout = 10
	}
	var lastErr error

	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
		},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	// Route DNS through the configured mihomo resolver so subscription domains aren't leaked to system DNS.
	// Only when user enabled custom DNS — keeps default behavior unchanged for existing users.
	if config.GlobalConfig.DNS.Enable {
		transport.DialContext = newMihomoDialer(time.Duration(timeout) * time.Second)
	}
	client := &http.Client{
		Timeout:   time.Duration(timeout) * time.Second,
		Transport: transport,
	}

	for i := range maxRetries {
		if i > 0 {
			time.Sleep(time.Duration(retryInterval) * time.Second)
		}

		req, err := http.NewRequest("GET", subUrl, nil)
		if err != nil {
			lastErr = err
			continue
		}

		if config.GlobalConfig.SubUrlsGetUA == "random" {
			req.Header.Set("User-Agent", convert.RandUserAgent())
		} else {
			req.Header.Set("User-Agent", config.GlobalConfig.SubUrlsGetUA)
		}

		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode != 200 {
			resp.Body.Close()
			lastErr = fmt.Errorf("返回状态码: %d", resp.StatusCode)
			continue
		}

		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			lastErr = fmt.Errorf("读取响应数据错误: %w", err)
			continue
		}
		return body, nil
	}

	return nil, fmt.Errorf("重试%d次后失败: %w", maxRetries, lastErr)
}

// newMihomoDialer returns a DialContext that resolves via mihomo's global resolver
// (DoH when configured) then dials the resulting IP directly, avoiding the OS DNS path.
// dialTimeout is shared with the request-level timeout from SubUrlsTimeout.
func newMihomoDialer(dialTimeout time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: dialTimeout}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		// If addr is already an IP, skip resolution.
		if ip := net.ParseIP(host); ip != nil {
			return d.DialContext(ctx, network, addr)
		}
		ips, err := resolver.LookupIP(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("resolve %s: %w", host, err)
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("no ip for %s", host)
		}
		// Try each IP in turn, returning on the first successful connection.
		var dialErr error
		for _, ip := range ips {
			conn, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			dialErr = err
		}
		return nil, fmt.Errorf("dial %s: %w", host, dialErr)
	}
}
