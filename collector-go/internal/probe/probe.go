package probe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	probing "github.com/prometheus-community/pro-bing"
)

type Target struct {
	ID                                int64
	Name, Kind, Address               string
	Interval, Timeout, ExpectedStatus int
}

type Result struct {
	Status, Reason string
	Duration       float64
	Details        map[string]any
}

type Executor struct {
	Allowed []netip.Prefix
}

func ParseAllowed(raw string) ([]netip.Prefix, error) {
	var ranges []netip.Prefix
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' }) {
		prefix, err := netip.ParsePrefix(part)
		if err != nil {
			return nil, fmt.Errorf("invalid PROBE_ALLOWED_CIDRS: %w", err)
		}
		ranges = append(ranges, prefix.Masked())
	}
	return ranges, nil
}

var errDenied = errors.New("目标地址不在拨测允许范围")

func (e Executor) resolve(ctx context.Context, host string) (netip.Addr, error) {
	if len(e.Allowed) == 0 {
		return netip.Addr{}, errDenied
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return netip.Addr{}, err
	}
	for _, ip := range addresses {
		ip = ip.Unmap()
		if ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsLoopback() {
			continue
		}
		for _, allowed := range e.Allowed {
			if allowed.Contains(ip) {
				return ip, nil
			}
		}
	}
	return netip.Addr{}, errDenied
}

func (e Executor) Run(parent context.Context, t Target) (r Result) {
	start := time.Now()
	defer func() { r.Duration = float64(time.Since(start)) / float64(time.Millisecond) }()
	ctx, cancel := context.WithTimeout(parent, time.Duration(t.Timeout)*time.Second)
	defer cancel()
	r = Result{Status: "probe_error", Details: map[string]any{}}

	host := t.Address
	var targetURL *url.URL
	if t.Kind == "http" {
		u, err := url.Parse(t.Address)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Hostname() == "" || u.Fragment != "" {
			r.Reason = "无效 HTTP(S) 地址"
			return
		}
		targetURL = u
		host = u.Hostname()
	} else if t.Kind != "icmp" {
		r.Reason = "不支持的协议"
		return
	}
	ip, err := e.resolve(ctx, host)
	if err != nil {
		if !errors.Is(err, errDenied) {
			r.Status = "failed"
			r.Details["phase"] = "dns"
		}
		r.Reason = err.Error()
		return
	}
	if targetURL != nil {
		return runHTTP(ctx, t, targetURL, ip, r)
	}
	return runICMP(ctx, ip, r)
}

func runHTTP(ctx context.Context, t Target, u *url.URL, ip netip.Addr, r Result) Result {
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil || port == "0" {
		r.Reason = "无效目标端口"
		return r
	}
	dialer := net.Dialer{}
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
	}}
	defer transport.CloseIdleConnections()
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		r.Reason = "无效 HTTP 请求"
		return r
	}
	response, err := client.Do(request)
	if err != nil {
		r.Status = "failed"
		r.Reason = "HTTP 连接、TLS 或响应失败"
		r.Details["phase"] = "http_transport"
		return r
	}
	response.Body.Close()
	r.Details["status_code"] = response.StatusCode
	if response.StatusCode != t.ExpectedStatus {
		r.Status = "failed"
		r.Reason = fmt.Sprintf("HTTP %d，预期 %d", response.StatusCode, t.ExpectedStatus)
		return r
	}
	r.Status = "success"
	return r
}

func runICMP(ctx context.Context, ip netip.Addr, r Result) Result {
	pinger, err := probing.NewPinger(ip.String())
	if err != nil {
		r.Reason = err.Error()
		return r
	}
	pinger.Count = 5
	pinger.Interval = 150 * time.Millisecond
	pinger.SetPrivileged(true)
	deadline, _ := ctx.Deadline()
	pinger.Timeout = time.Until(deadline)
	if pinger.Timeout <= 0 {
		r.Reason = "探针执行前已超时"
		return r
	}
	if err := pinger.RunWithContext(ctx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		r.Reason = err.Error()
		return r
	}
	stats := pinger.Statistics()
	r.Details["sent"] = stats.PacketsSent
	r.Details["received"] = stats.PacketsRecv
	if stats.PacketsSent == 0 {
		r.Reason = "探针未发出 ICMP 数据包"
		return r
	}
	r.Details["loss_percent"] = stats.PacketLoss
	if stats.PacketsRecv == 0 {
		r.Status = "failed"
		r.Reason = "未收到 ICMP 回包"
		return r
	}
	r.Details["avg_rtt_ms"] = float64(stats.AvgRtt) / float64(time.Millisecond)
	r.Status = "success"
	return r
}
