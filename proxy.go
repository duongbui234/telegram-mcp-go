package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/telegram/dcs"
	"golang.org/x/net/proxy"
)

var invalidProxy = errors.New("invalid proxy configuration")

func resolver(account string) (dcs.Resolver, error) {
	get := func(key string) string { return setting("PROXY_"+key, account) }
	kind, host, port := strings.ToLower(get("TYPE")), get("HOST"), get("PORT")
	user, pass, secret := get("USERNAME"), get("PASSWORD"), get("SECRET")
	if kind+host+port+user+pass+secret+get("RDNS") == "" {
		return nil, nil
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || host == "" {
		return nil, invalidProxy
	}
	addr := net.JoinHostPort(host, port)
	rdns := true
	if v := get("RDNS"); v != "" {
		rdns, err = strconv.ParseBool(v)
		if err != nil {
			return nil, invalidProxy
		}
	}
	if kind == "mtproxy" {
		if secret == "" || user+pass != "" {
			return nil, invalidProxy
		}
		key, err := hex.DecodeString(secret)
		if err != nil {
			key, err = base64.RawURLEncoding.DecodeString(strings.TrimRight(secret, "="))
		}
		if err != nil {
			return nil, invalidProxy
		}
		return dcs.MTProxy(addr, key, dcs.MTProxyOptions{})
	}
	if secret != "" || (pass != "" && user == "") {
		return nil, invalidProxy
	}
	d := &net.Dialer{Timeout: 15 * time.Second}
	var dial dcs.DialFunc
	switch kind {
	case "socks5":
		var auth *proxy.Auth
		if user != "" {
			auth = &proxy.Auth{User: user, Password: pass}
		}
		p, err := proxy.SOCKS5("tcp", addr, auth, d)
		if err != nil {
			return nil, err
		}
		dial = p.(proxy.ContextDialer).DialContext
	case "socks4", "http":
		if kind == "socks4" && pass != "" {
			return nil, invalidProxy
		}
		dial = func(ctx context.Context, network, target string) (net.Conn, error) {
			c, err := d.DialContext(ctx, "tcp", addr)
			if err != nil {
				return nil, err
			}
			stop := context.AfterFunc(ctx, func() { c.Close() })
			defer stop()
			c.SetDeadline(time.Now().Add(15 * time.Second))
			if kind == "http" {
				req := &http.Request{Method: "CONNECT", URL: &url.URL{Opaque: target}, Host: target, Header: make(http.Header)}
				if user != "" {
					req.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(user+":"+pass)))
				}
				if err = req.Write(c); err == nil {
					var res *http.Response
					res, err = http.ReadResponse(bufio.NewReader(io.LimitReader(c, 65536)), req)
					if err == nil && res.StatusCode != 200 {
						err = invalidProxy
					}
				}
			} else {
				err = socks4(c, target, user)
			}
			if err != nil {
				c.Close()
				return nil, err
			}
			c.SetDeadline(time.Time{})
			return c, nil
		}
	default:
		return nil, invalidProxy
	}
	return dcs.Plain(dcs.PlainOptions{Dial: func(ctx context.Context, network, target string) (net.Conn, error) {
		if !rdns {
			tcp, err := net.ResolveTCPAddr(network, target)
			if err != nil {
				return nil, err
			}
			target = tcp.String()
		}
		return dial(ctx, network, target)
	}}), nil
}

func socks4(c net.Conn, target, user string) error {
	host, port, err := net.SplitHostPort(target)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	suffix := ""
	if ip == nil {
		ip = net.IPv4(0, 0, 0, 1)
		suffix = host + "\x00"
	}
	if ip.To4() == nil {
		return invalidProxy
	}
	packet := append([]byte{4, 1, byte(n >> 8), byte(n)}, ip.To4()...)
	if _, err = c.Write(append(packet, user+"\x00"+suffix...)); err != nil {
		return err
	}
	var response [8]byte
	if _, err = io.ReadFull(c, response[:]); err != nil {
		return err
	}
	if response[0] != 0 || response[1] != 90 {
		return invalidProxy
	}
	return nil
}
