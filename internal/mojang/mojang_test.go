package mojang

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type rewriteTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (rt *rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = rt.target.Scheme
	clone.URL.Host = rt.target.Host
	return rt.base.RoundTrip(clone)
}

func withTestMojangServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	oldClient := httpClient
	httpClient = &http.Client{Transport: &rewriteTransport{target: target, base: server.Client().Transport}}
	t.Cleanup(func() { httpClient = oldClient })
}

func TestResolveUUIDSuccess(t *testing.T) {
	withTestMojangServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"069a79f444e94726a5befca90e38aaf5","name":"Notch"}`))
	})
	id, err := ResolveUUID("Notch")
	if err != nil {
		t.Fatalf("ResolveUUID: %v", err)
	}
	if id != "069a79f444e94726a5befca90e38aaf5" {
		t.Errorf("id = %q", id)
	}
}

func TestResolveUUIDNotFoundStatuses(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusNoContent} {
		withTestMojangServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
		})
		if _, err := ResolveUUID("Missing"); err == nil || !strings.Contains(err.Error(), "player not found") {
			t.Errorf("status %d err = %v, want player not found", status, err)
		}
	}
}

func TestResolveUUIDRejectsInvalidID(t *testing.T) {
	for _, body := range []string{
		`{"id":"not-a-uuid","name":"Bad"}`,
		`{"id":"069a79f444e94726a5befca90e38aaf5<script>","name":"Bad"}`,
		`{"id":"","name":"Bad"}`,
	} {
		withTestMojangServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(body))
		})
		if _, err := ResolveUUID("Bad"); err == nil || !strings.Contains(err.Error(), "invalid player id") {
			t.Errorf("body %q err = %v, want invalid player id", body, err)
		}
	}
}

func TestResolveUUIDLimitsResponseBody(t *testing.T) {
	withTestMojangServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id":"069a79f444e94726a5befca90e38aaf5","padding":"` + strings.Repeat("a", 70*1024) + `"}`))
	})
	if _, err := ResolveUUID("Notch"); err == nil {
		t.Fatal("expected oversized response body to fail decoding")
	}
}
