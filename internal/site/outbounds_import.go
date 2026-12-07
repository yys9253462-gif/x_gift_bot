package site

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxOutboundSubscriptionBytes = 2 << 20

func publicSubscriptionIPs(ctx context.Context, host string) ([]net.IP, error) {
	var ips []net.IP
	if ip := net.ParseIP(host); ip != nil {
		ips = []net.IP{ip}
	} else {
		addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, errors.New("订阅域名解析失败。")
		}
		for _, a := range addrs {
			ips = append(ips, a.IP)
		}
	}
	if len(ips) == 0 {
		return nil, errors.New("订阅域名没有可用地址。")
	}
	for _, ip := range ips {
		addr, err := netip.ParseAddr(ip.String())
		if err != nil || !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
			return nil, errors.New("订阅地址必须解析到公网 IP。")
		}
	}
	return ips, nil
}

func publicSubscriptionURL(ctx context.Context, raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return nil, errors.New("请填写不带账号密码的 HTTP(S) 订阅地址。")
	}
	if u.Port() != "" {
		p, err := strconv.Atoi(u.Port())
		if err != nil || p < 1 || p > 65535 {
			return nil, errors.New("订阅地址端口无效。")
		}
	}
	if _, err = publicSubscriptionIPs(ctx, u.Hostname()); err != nil {
		return nil, err
	}
	return u, nil
}

func fetchOutboundSubscription(ctx context.Context, raw string) (string, error) {
	initial, err := publicSubscriptionURL(ctx, raw)
	if err != nil {
		return "", err
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			ips, err := publicSubscriptionIPs(ctx, host)
			if err != nil {
				return nil, err
			}
			d := net.Dialer{Timeout: 5 * time.Second}
			var last error
			for _, ip := range ips {
				c, e := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if e == nil {
					return c, nil
				}
				last = e
			}
			return nil, last
		},
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
		DisableKeepAlives:     true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 12 * time.Second}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("订阅跳转次数过多。")
		}
		if _, e := publicSubscriptionURL(req.Context(), req.URL.String()); e != nil {
			return e
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, initial.String(), nil)
	if err != nil {
		return "", errors.New("订阅地址无效。")
	}
	req.Header.Set("User-Agent", "XGift-Proxy-Importer/1.0")
	res, err := client.Do(req)
	if err != nil {
		return "", errors.New("读取订阅失败，请检查链接或服务器连接。")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", errors.New("订阅服务器返回 HTTP " + strconv.Itoa(res.StatusCode) + "。")
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxOutboundSubscriptionBytes+1))
	if err != nil {
		return "", errors.New("订阅内容读取失败。")
	}
	if len(body) > maxOutboundSubscriptionBytes {
		return "", errors.New("订阅内容超过 2 MiB。")
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return "", errors.New("订阅内容为空。")
	}
	return string(body), nil
}

func (s *server) importOutboundSubscription(w http.ResponseWriter, r *http.Request) {
	var q struct {
		URL string `json:"url"`
	}
	if !decodeSetup(w, r, &q) {
		return
	}
	content, err := fetchOutboundSubscription(r.Context(), q.URL)
	if err != nil {
		message(w, http.StatusBadRequest, err.Error())
		return
	}
	reply(w, http.StatusOK, map[string]string{"content": content})
}
