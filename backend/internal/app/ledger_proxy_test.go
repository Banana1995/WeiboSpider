package app

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSiteProxyProtectsPrivateUpstreams(t *testing.T) {
	_, filename, _, ok := runtime.Caller(0)
	require.True(t, ok)
	path := filepath.Join(filepath.Dir(filename), "../../..", "frontend", "nginx.conf.template")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	config := string(data)
	locations := regexp.MustCompile(`(?ms)^    location ([^\n{]+)\{\n(.*?)^    }`).FindAllStringSubmatch(config, -1)
	require.NotEmpty(t, locations)
	var liquorProxy, ledgerProxy, taxProxy, archiveProxy, platformDenied bool
	for _, location := range locations {
		pattern, body := strings.TrimSpace(location[1]), location[2]
		if strings.Contains(body, "${BACKEND_API_TOKEN}") {
			require.Contains(t, []string{"/api/platform/liquor/", "^~ /api/platform/tax/", "^~ /api/platform/options/", "^~ /api/platform/auth/", "= /_site_owner", "~ ^/api/platform/ledger(?:/|$)"}, pattern, "internal token must only reach reviewed routes")
		}
		switch pattern {
		case "= /mcp":
			// The archive MCP rejects anonymous calls with its own token check.
			require.NotContains(t, body, "auth_request")
			archiveProxy = true
			require.Contains(t, body, "set $archive_upstream value-explore:5053;")
			require.Contains(t, body, "proxy_set_header Authorization $http_authorization;")
		case "^~ /api/platform/tax/":
			taxProxy = true
			require.Contains(t, body, "proxy_pass http://platform:5051;")
			require.Contains(t, body, `proxy_set_header X-Tax-Admin "";`)
			require.Contains(t, body, `proxy_set_header Authorization "Bearer ${BACKEND_API_TOKEN}";`)
			require.Contains(t, body, "proxy_set_header Host $http_host;")
		case "/api/platform/liquor/":
			liquorProxy = true
			require.Contains(t, body, "limit_except GET HEAD { deny all; }")
			require.Contains(t, body, "proxy_pass http://platform:5051;")
			require.Contains(t, body, `proxy_set_header Authorization "Bearer ${BACKEND_API_TOKEN}";`)
		case "~ ^/api/platform/ledger(?:/|$)":
			ledgerProxy = true
			require.Contains(t, body, "proxy_pass http://platform:5051;")
			require.Contains(t, body, `proxy_set_header Authorization "Bearer ${BACKEND_API_TOKEN}";`)
			require.Contains(t, body, "proxy_set_header Host $http_host;")
			require.Contains(t, body, "client_max_body_size 8256k;")
			require.Contains(t, body, "client_body_timeout 15s;")
			require.Contains(t, body, "proxy_connect_timeout 5s;")
			require.Contains(t, body, "proxy_send_timeout 15s;")
			require.Contains(t, body, "proxy_read_timeout 30s;")
			require.NotContains(t, body, "limit_except")
			require.NotContains(t, body, "deny all")
		case "/api/platform/":
			platformDenied = true
			require.Contains(t, body, "default_type application/json;")
			require.Contains(t, body, `add_header Cache-Control "no-store" always;`)
			require.Contains(t, body, `add_header X-Content-Type-Options "nosniff" always;`)
			require.Contains(t, body, `return 404 '{"code":"not_found","message":"route not found"}';`)
			require.NotContains(t, body, "proxy_")
			require.NotContains(t, body, "try_files")
		case "^~ /api/platform/options/":
			require.Contains(t, body, "proxy_pass http://platform:5051;")
			require.Contains(t, body, `proxy_set_header Authorization "Bearer ${BACKEND_API_TOKEN}";`)
			require.Contains(t, body, "proxy_set_header Host $http_host;")
			require.Contains(t, body, "client_max_body_size 64k;")
			require.NotContains(t, body, "auth_basic")
		case "= /weibo/", "/api/", "/static/":
			require.Contains(t, body, "auth_request /_site_owner;")
			require.Contains(t, body, `proxy_set_header Cookie "";`)
		case "= /_site_owner":
			require.Contains(t, body, "internal;")
			require.Contains(t, body, "/api/platform/auth/owner;")
		case "^~ /api/platform/auth/":
			require.Contains(t, body, "access_log off;")
		case "^~ /assets/":
			require.NotContains(t, body, "proxy_")
			require.NotContains(t, body, "${BACKEND_API_TOKEN}")
			require.Contains(t, body, `add_header Cache-Control "public, max-age=31536000, immutable" always;`)
			require.Contains(t, body, "try_files $uri =404;")
		default:
			require.Contains(t, []string{"= /healthz", "/"}, pattern, "review new locations for private API bypasses")
		}
	}
	require.True(t, liquorProxy)
	require.True(t, ledgerProxy)
	require.True(t, taxProxy)
	require.True(t, platformDenied)
	proxies := 9
	if archiveProxy {
		proxies++
	}
	require.Equal(t, proxies, strings.Count(config, "proxy_pass http"))
	require.Equal(t, 6, strings.Count(config, "${BACKEND_API_TOKEN}"))
}

func TestLedgerViteProxyRequiresLocalOptIn(t *testing.T) {
	_, filename, _, ok := runtime.Caller(0)
	require.True(t, ok)
	data, err := os.ReadFile(filepath.Join(filepath.Dir(filename), "../../..", "frontend", "vite.config.ts"))
	require.NoError(t, err)
	paths := regexp.MustCompile(`"(/api/platform[^"]*)":`).FindAllStringSubmatch(string(data), -1)
	require.Len(t, paths, 4)
	require.ElementsMatch(t, []string{"/api/platform/liquor/", "/api/platform/tax/", "/api/platform/options/", "/api/platform/auth/"}, []string{paths[0][1], paths[1][1], paths[2][1], paths[3][1]})
	require.Contains(t, string(data), "...ledger.proxy")
	boundary, err := os.ReadFile(filepath.Join(filepath.Dir(filename), "../../..", "frontend", "dev", "ledger-proxy.ts"))
	require.NoError(t, err)
	require.Contains(t, string(boundary), `env.LEDGER_DEV_PROXY === "true"`)
	require.Contains(t, string(boundary), "req.socket.remoteAddress")
	require.Contains(t, string(boundary), "localHost.test(req.headers.host")
	require.Contains(t, string(boundary), "changeOrigin: false")
}
