package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// manifestPathOnHost is used only when the player passes an http(s) URL with
// no path. A bare IP does not use it. The game port speaks the SML handshake.
const manifestPathOnHost = "/server-mod-sync.json"

const manifestMaxBytes = 1 << 20

const gamePort = "7777"

func manifestURL(server string) (string, error) {
	server = strings.TrimSpace(server)
	if server == "" {
		return "", fmt.Errorf("server address is empty")
	}
	if strings.ContainsAny(server, " \t") {
		return "", fmt.Errorf("server address %q contains whitespace", server)
	}
	if strings.Contains(server, "://") {
		u, err := url.Parse(server)
		if err != nil {
			return "", fmt.Errorf("server URL: %w", err)
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return "", fmt.Errorf("server URL must be http or https, not %s", u.Scheme)
		}
		if u.Host == "" {
			return "", fmt.Errorf("server URL is missing a host")
		}
		if u.Path == "" || u.Path == "/" {
			u.Path = manifestPathOnHost
		}
		u.Fragment = ""
		return u.String(), nil
	}
	if strings.Contains(server, "/") {
		return "", fmt.Errorf("server address %q is not an IP, host:port, or http(s) URL", server)
	}
	hostport, err := hostportWithDefault(server, "80")
	if err != nil {
		return "", err
	}
	return "http://" + hostport + manifestPathOnHost, nil
}

func hostportWithDefault(server, port string) (string, error) {
	if strings.HasPrefix(server, "[") {
		if _, _, err := net.SplitHostPort(server); err == nil {
			return server, nil
		}
		host := strings.TrimSuffix(strings.TrimPrefix(server, "["), "]")
		if host == "" || strings.Contains(server, "]") && !strings.HasSuffix(server, "]") {
			return "", fmt.Errorf("server address %q is not a host or host:port", server)
		}
		if net.ParseIP(host) == nil {
			return "", fmt.Errorf("server address %q is not a host or host:port", server)
		}
		return net.JoinHostPort(host, port), nil
	}
	if strings.Count(server, ":") > 1 {
		return "", fmt.Errorf("wrap an IPv6 address in brackets, for example [::1]:8080")
	}
	if host, p, err := net.SplitHostPort(server); err == nil {
		if host == "" || p == "" {
			return "", fmt.Errorf("server address %q is not a host or host:port", server)
		}
		return server, nil
	}
	if server == "" {
		return "", fmt.Errorf("server address is empty")
	}
	return net.JoinHostPort(server, port), nil
}

func fetchManifest(ctx context.Context, server string) ([]manifestMod, string, error) {
	server = strings.TrimSpace(server)
	if strings.Contains(server, "://") {
		resolved, err := manifestURL(server)
		if err != nil {
			return nil, "", err
		}
		mods, err := httpGetManifest(ctx, resolved)
		if err != nil {
			return nil, resolved, err
		}
		return mods, resolved, nil
	}
	addr, err := hostportWithDefault(server, gamePort)
	if err != nil {
		return nil, "", err
	}
	mods, err := queryServerModList(ctx, addr)
	if err != nil {
		return nil, addr, err
	}
	return mods, addr, nil
}

func httpGetManifest(ctx context.Context, rawURL string) ([]manifestMod, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "server-mod-sync")
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("stopped after 5 redirects")
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return fmt.Errorf("redirect to %s is not allowed", req.URL.Scheme)
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, manifestMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", rawURL, err)
	}
	if len(body) > manifestMaxBytes {
		return nil, fmt.Errorf("%s is larger than %d bytes", rawURL, manifestMaxBytes)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: HTTP %s", rawURL, resp.Status)
	}
	mods, err := parseManifest(body)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rawURL, err)
	}
	return mods, nil
}
