package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bootstrap "github.com/pole-io/pole-server/pkg/console/config"
)

func TestReportClientsConsoleProxy(t *testing.T) {
	const path = "/admin/v1/report/clients?id=sdk-a"
	const payload = `{"code":200000,"amount":1,"size":1,"data":[{"id":"sdk-a"}]}`
	var calls atomic.Int32
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		assert.Equal(t, "token1", r.Header.Get("Authorization"))
		if r.URL.Path == "/auth/v1/user/token" {
			_, _ = w.Write([]byte(`{"code":200000,"data":{"auth_token":"token1","token_enable":true}}`))
			return
		}
		calls.Add(1)
		assert.Equal(t, path, r.URL.RequestURI())
		_, _ = w.Write([]byte(payload))
	}))
	defer backend.Close()
	router := gin.New()
	AdminRouter(router, &bootstrap.Config{
		WebServer:  bootstrap.WebServer{JWT: bootstrap.JWT{SecretKey: "test-key", Expired: 1800}},
		PoleServer: bootstrap.PoleServer{Address: strings.TrimPrefix(backend.URL, "http://")},
	})
	console := httptest.NewServer(router)
	defer console.Close()
	anonymous, err := console.Client().Get(console.URL + path)
	require.NoError(t, err)
	defer anonymous.Body.Close()
	require.Zero(t, calls.Load())
	require.Equal(t, http.StatusUnauthorized, anonymous.StatusCode)

	req, err := http.NewRequest(http.MethodGet, console.URL+path, nil)
	require.NoError(t, err)
	req.AddCookie(newTestJWTCookie(t, "user1", "token1", "test-key"))
	req.Header.Set("X-Pole-User", "user1")
	out, err := console.Client().Do(req)
	require.NoError(t, err)
	defer out.Body.Close()
	require.Equal(t, int32(1), calls.Load())
	require.Equal(t, http.StatusOK, out.StatusCode)
	body, err := io.ReadAll(out.Body)
	require.NoError(t, err)
	require.JSONEq(t, payload, string(body))
}
