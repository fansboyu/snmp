package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
	"time"
)

func TestHTTPStatusAndRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/ok", http.StatusFound)
			return
		}
		if r.URL.Path == "/unavailable" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	for _, tc := range []struct {
		path, status string
		code         int
	}{
		{"/ok", "success", 200}, {"/unavailable", "failed", 503}, {"/redirect", "failed", 302},
	} {
		u, err := url.Parse(server.URL + tc.path)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		result := runHTTP(ctx, Target{ExpectedStatus: 200}, u, netip.MustParseAddr("127.0.0.1"), Result{Details: map[string]any{}})
		cancel()
		if result.Status != tc.status || result.Details["status_code"] != tc.code {
			t.Fatalf("%s: %+v", tc.path, result)
		}
	}
}

func TestBlockedDestinationIsProbeError(t *testing.T) {
	f := Executor{Allowed: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}}
	for _, address := range []string{"169.254.169.254", "127.0.0.1", "0.0.0.0"} {
		r := f.Run(context.Background(), Target{Kind: "icmp", Address: address, Timeout: 2})
		if r.Status != "probe_error" || r.Reason != errDenied.Error() {
			t.Fatalf("%s: %+v", address, r)
		}
	}
	r := (Executor{}).Run(context.Background(), Target{Kind: "http", Address: "http://192.0.2.20", Timeout: 2})
	if r.Status != "probe_error" || r.Reason != errDenied.Error() {
		t.Fatalf("empty allowlist: %+v", r)
	}
}
