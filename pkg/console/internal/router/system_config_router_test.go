package router

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v4"
	"github.com/stretchr/testify/require"

	bootstrap "github.com/pole-io/pole-server/pkg/console/config"
	"github.com/pole-io/pole-server/pkg/console/internal/systemsettings"
	"github.com/pole-io/pole-server/pkg/systemconfig"
)

func TestSystemConfigurationRouterCombinesRuntimeSnapshotsWithoutLeakingSecrets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/admin/v1/system/configuration", r.URL.Path)
		require.Equal(t, "api-user", r.Header.Get("X-Pole-User"))
		require.Equal(t, "api-token", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{\"component\":\"pole-server\",\"settings\":[{\"key\":\"server.store.dsn\",\"component\":\"pole-server\",\"domain\":\"storage\",\"label\":\"数据库连接\",\"value_type\":\"secret\",\"apply_mode\":\"BootstrapOnly\",\"sensitivity\":\"secret\",\"owner\":\"pole-server\",\"display_value\":\"已配置\",\"configured\":true,\"redacted\":true,\"source\":{\"kind\":\"environment\",\"reference\":\"env:MYSQL_DSN\"}}]}"))
	}))
	defer backend.Close()

	cfg := &bootstrap.Config{
		WebServer: bootstrap.WebServer{
			CoreURL: "/core/v1", NamingURL: "/naming/v1",
			AuthURL: "/auth/v1", ConfigURL: "/config/v1", MonitorURL: "/api/v1",
			Mode: "release", JWT: bootstrap.JWT{SecretKey: "must-not-leak-console-secret", Expired: 1800},
		},
		PoleServer: bootstrap.PoleServer{Address: strings.TrimPrefix(backend.URL, "http://")},
	}
	cfg.SystemConfigSources = systemconfig.SourceIndex{
		"webServer.jwt.secretKey": {Kind: systemconfig.SourceEnvironment, Reference: "env:CONSOLE_JWT_SECRET"},
	}
	router := NewRouter(cfg, testAssets("<html>system config</html>"))
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/system-config/v1/settings", nil)
	req.Header.Set("X-Pole-User", "api-user")
	req.AddCookie(newSystemConfigTestJWTCookie(t, "api-user", "api-token", "main", cfg.WebServer.JWT.SecretKey))
	router.ServeHTTP(recorder, req)

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), "must-not-leak-console-secret")
	var body struct {
		Code int `json:"code"`
		Data struct {
			Settings []systemconfig.EffectiveSetting `json:"settings"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	require.Equal(t, 200000, body.Code)
	require.Greater(t, len(body.Data.Settings), 2)
	keys := map[string]bool{}
	for _, setting := range body.Data.Settings {
		require.NotEqual(t, "agent", setting.Domain)
		keys[setting.Key] = true
	}
	require.True(t, keys["server.store.dsn"])
	require.True(t, keys["console.web.jwt.secret_key"])
}

func TestUnknownSystemConfigurationRouteReturnsJSON404(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := newSystemConfigTestRouter(t, "127.0.0.1:1", "secret")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/system-config/v1/unknown", nil))
	require.Equal(t, http.StatusNotFound, recorder.Code)
	require.Contains(t, recorder.Header().Get("Content-Type"), "application/json")
	require.NotContains(t, recorder.Body.String(), "<html")
}

func TestSystemConfigurationRouterRejectsAnonymousRequestWith401(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := newSystemConfigTestRouter(t, "127.0.0.1:1", "secret")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/system-config/v1/settings", nil))
	require.Equal(t, http.StatusUnauthorized, recorder.Code)
	require.Contains(t, recorder.Header().Get("Content-Type"), "application/json")
}

func TestSystemConfigurationRouterRejectsNonAdminWith403(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := newSystemConfigTestRouter(t, "127.0.0.1:1", "secret")
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/system-config/v1/settings", nil)
	req.Header.Set("X-Pole-User", "sub-user")
	req.AddCookie(newSystemConfigTestJWTCookie(t, "sub-user", "token", "sub", "secret"))
	router.ServeHTTP(recorder, req)
	require.Equal(t, http.StatusForbidden, recorder.Code)
	require.Contains(t, recorder.Body.String(), "requires admin role")
}

func newSystemConfigTestJWTCookie(t *testing.T, userID, token, role, secret string) *http.Cookie {
	t.Helper()
	now := time.Now()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"UserID": userID,
		"Token":  token,
		"Role":   role,
		"exp":    now.Add(time.Hour).Unix(),
		"nbf":    now.Unix(),
		"iat":    now.Unix(),
	}).SignedString([]byte(secret))
	require.NoError(t, err)
	return &http.Cookie{Name: "jwt", Value: signed}
}

func newSystemConfigTestRouter(t *testing.T, backendURL, secret string) *gin.Engine {
	t.Helper()
	return NewRouter(&bootstrap.Config{
		WebServer: bootstrap.WebServer{
			CoreURL: "/core/v1", NamingURL: "/naming/v1",
			AuthURL: "/auth/v1", ConfigURL: "/config/v1", MonitorURL: "/api/v1",
			JWT: bootstrap.JWT{SecretKey: secret, Expired: 1800},
		},
		PoleServer: bootstrap.PoleServer{Address: strings.TrimPrefix(backendURL, "http://")},
	}, testAssets("<html>system config test</html>"))
}

func TestRetiredConsoleRoutesReturnJSONNotFound(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := newSystemConfigTestRouter(t, "127.0.0.1:1", "secret")
	for _, tc := range []struct{ method, path string }{
		{"GET", "/.well-known/agent-card.json"},
		{"GET", "/ai/agent/v1/runtime"},
		{"POST", "/ai/agent/a2a/v1"},
		{"POST", "/ai/agent/v1/turns"},
		{"POST", "/ai/agent/v1/proposals/config-file"},
		{"POST", "/ai/agent/v1/proposals/123/confirm"},
		{"POST", "/system-config/v1/domains/pole-console/agent/connection-test"},
	} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(tc.method, tc.path, nil))
		require.Equal(t, http.StatusNotFound, recorder.Code, tc.path)
		require.Contains(t, recorder.Header().Get("Content-Type"), "application/json", tc.path)
	}
}

func TestConsoleDomainAccessRequiresRegisteredSettings(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &bootstrap.Config{WebServer: bootstrap.WebServer{JWT: bootstrap.JWT{SecretKey: "secret", Expired: 1800}}}
	repo := systemsettings.NewMemoryRepository()
	manager, err := systemsettings.NewManager(cfg, repo)
	require.NoError(t, err)
	router := gin.New()
	SystemConfigurationRouter(router, cfg, manager)
	ctx := t.Context()
	save := func(expected int64) int64 {
		r, err := repo.SaveSystemConfigDraft(ctx, "pole-console", "agent", expected, []byte(`{"model":"retired-model"}`), 0, "admin")
		require.NoError(t, err)
		return r.ID
	}
	first := save(0)
	_, err = repo.PublishSystemConfigDraft(ctx, "pole-console", "agent", first, "admin")
	require.NoError(t, err)
	pending := save(0)
	call := func(method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/system-config/v1/domains/pole-console/"+path, strings.NewReader(body))
		r.Header.Set("X-Pole-User", "admin")
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(newSystemConfigTestJWTCookie(t, "admin", "token", "main", "secret"))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.Equal(t, status, w.Code, method+" "+path+" "+w.Body.String())
		require.NotContains(t, w.Body.String(), "retired-model")
		return w.Body.String()
	}
	for _, d := range []string{"agent", "AGENT", "%20agent%20", "unknown"} {
		call("GET", d+"/draft", "", 404)
		call("PUT", d+"/draft", `{"values":{}}`, 404)
		call("GET", d+"/releases", "", 404)
		call("POST", d+"/publish", fmt.Sprintf(`{"draftRevision":%d}`, pending), 404)
	}
	draft := call("PUT", "runtime/draft", `{"values":{"console.features":["metrics"]}}`, 200)
	var result struct {
		Data systemsettings.ManagedDomainView `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(draft), &result))
	require.NotNil(t, result.Data.Draft)
	publish := fmt.Sprintf(`{"draftRevision":%d}`, result.Data.Draft.Revision)
	call("POST", "auth/publish", publish, 409)
	call("POST", "runtime/publish", publish, 200)
	call("POST", "runtime/publish", publish, 409)
	require.Contains(t, call("GET", "runtime/releases", "", 200), "metrics")
	require.NotContains(t, call("GET", "auth/releases", "", 200), "metrics")
	record, err := repo.GetSystemConfigDomain(ctx, "pole-console", "agent")
	require.NoError(t, err)
	require.Equal(t, first, record.ActiveRevision.ID)
	require.Equal(t, pending, record.DraftRevision.ID)
}
