package api

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestCORSMiddleware(t *testing.T) {
	router := SetupRouter(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}})

	tests := []struct {
		name           string
		method         string
		path           string
		origin         string
		host           string
		expectedStatus int
		expectAllow    bool
	}{
		{
			name:           "Valid Preflight from matching appliance host",
			method:         http.MethodOptions,
			path:           "/api/health",
			origin:         "https://192.0.2.13:3800",
			host:           "192.0.2.13:3800",
			expectedStatus: http.StatusNoContent,
			expectAllow:    true,
		},
		{
			name:           "Valid Preflight from localhost dev",
			method:         http.MethodOptions,
			path:           "/api/health",
			origin:         "http://localhost:5173",
			host:           "192.0.2.13:3800",
			expectedStatus: http.StatusNoContent,
			expectAllow:    true,
		},
		{
			name:           "Valid Preflight from 127.0.0.1",
			method:         http.MethodOptions,
			path:           "/api/health",
			origin:         "http://127.0.0.1:3000",
			host:           "192.0.2.13:3800",
			expectedStatus: http.StatusNoContent,
			expectAllow:    true,
		},
		{
			name:           "Blocked Preflight from untrusted third party",
			method:         http.MethodOptions,
			path:           "/api/health",
			origin:         "https://evil.corp",
			host:           "192.0.2.13:3800",
			expectedStatus: http.StatusForbidden,
			expectAllow:    false,
		},
		{
			name:           "GET from matching host includes CORS header",
			method:         http.MethodGet,
			path:           "/api/health",
			origin:         "https://192.0.2.13:3800",
			host:           "192.0.2.13:3800",
			expectedStatus: http.StatusOK,
			expectAllow:    true,
		},
		{
			name:           "GET from untrusted origin does NOT include CORS header",
			method:         http.MethodGet,
			path:           "/api/health",
			origin:         "https://attacker.com",
			host:           "192.0.2.13:3800",
			expectedStatus: http.StatusOK,
			expectAllow:    false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.TLS = &tls.ConnectionState{} // Simulate HTTPS
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}

			router.ServeHTTP(w, req)

			if w.Code != tc.expectedStatus {
				t.Fatalf("expected status %d, got %d", tc.expectedStatus, w.Code)
			}

			allowOrigin := w.Header().Get("Access-Control-Allow-Origin")
			if tc.expectAllow {
				if allowOrigin != tc.origin {
					t.Fatalf("expected Access-Control-Allow-Origin: %s, got: %s", tc.origin, allowOrigin)
				}
			} else {
				if allowOrigin != "" {
					t.Fatalf("expected no Access-Control-Allow-Origin header, but got: %s", allowOrigin)
				}
			}
		})
	}
}
